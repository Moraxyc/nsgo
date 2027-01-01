//go:build linux && !android && !nsgotui && !nsgoandroidhost

package voice

import (
	"errors"
	"fmt"
	"runtime"
	"slices"
	"strings"
	"structs"
	"sync"
	"sync/atomic"
	"time"
	"unsafe"

	"github.com/ebitengine/purego"

	"github.com/nsgo-dev/nsgo/internal/driver"
	"github.com/nsgo-dev/nsgo/internal/syswait"
)

const (
	paSampleFloat32LE = 5

	paContextReady      = 4
	paContextFailed     = 5
	paContextTerminated = 6

	paStreamReady      = 2
	paStreamFailed     = 3
	paStreamTerminated = 4

	paOperationRunning = 0

	paStreamStartCorked   = 0x0001
	paStreamAdjustLatency = 0x2000
	paSeekRelative        = 0

	paSubMaskSink   = 0x0001
	paSubMaskSource = 0x0002
	paSubMaskServer = 0x0080

	paSubEventFacilityMask = 0x000F
	paSubEventTypeMask     = 0x0030
	paSubEventNew          = 0x0000
	paSubEventChange       = 0x0010
	paSubEventRemove       = 0x0020

	gstStateNull    = 1
	gstStateReady   = 2
	gstStatePaused  = 3
	gstStatePlaying = 4

	gstMessageError = 1 << 1
)

type paSampleSpec struct {
	_        structs.HostLayout
	format   int32
	rate     uint32
	channels uint8
	_        [3]byte
}

type paBufferAttr struct {
	_         structs.HostLayout
	maxlength uint32
	tlength   uint32
	prebuf    uint32
	minreq    uint32
	fragsize  uint32
}

type paDeviceInfoPrefix struct {
	_           structs.HostLayout
	name        *byte
	index       uint32
	description *byte
}

type pulseVoiceOps struct {
	mainloopNew             func() uintptr
	mainloopFree            func(m uintptr)
	mainloopStart           func(m uintptr) int32
	mainloopStop            func(m uintptr)
	mainloopLock            func(m uintptr)
	mainloopUnlock          func(m uintptr)
	mainloopWait            func(m uintptr)
	mainloopSignal          func(m uintptr, waitForAccept int32)
	mainloopGetAPI          func(m uintptr) uintptr
	contextNew              func(api uintptr, name *byte) uintptr
	contextUnref            func(c uintptr)
	contextSetStateCallback func(c, cb, userdata uintptr)
	contextConnect          func(c uintptr, server *byte, flags uint32, api uintptr) int32
	contextDisconnect       func(c uintptr)
	contextGetState         func(c uintptr) int32
	contextSubscribe        func(c uintptr, mask uint32, cb, userdata uintptr) uintptr
	contextSetSubCallback   func(c, cb, userdata uintptr)
	contextGetSourceList    func(c, cb, userdata uintptr) uintptr
	contextGetSinkList      func(c, cb, userdata uintptr) uintptr
	operationUnref          func(op uintptr)
	operationGetState       func(op uintptr) int32
	streamNew               func(c uintptr, name *byte, ss *paSampleSpec, channelMap uintptr) uintptr
	streamUnref             func(s uintptr)
	streamSetStateCallback  func(s, cb, userdata uintptr)
	streamSetReadCallback   func(s, cb, userdata uintptr)
	streamSetWriteCallback  func(s, cb, userdata uintptr)
	streamConnectRecord     func(s uintptr, dev *byte, attr *paBufferAttr, flags uint32) int32
	streamConnectPlayback   func(s uintptr, dev *byte, attr *paBufferAttr, flags uint32, vol, sync uintptr) int32
	streamDisconnect        func(s uintptr) int32
	streamGetState          func(s uintptr) int32
	streamPeek              func(s uintptr, data *unsafe.Pointer, nbytes *uintptr) int32
	streamDrop              func(s uintptr) int32
	streamWritableSize      func(s uintptr) uintptr
	streamWrite             func(s uintptr, data unsafe.Pointer, nbytes uintptr, freeCB uintptr, offset int64, seek int32) int32
	streamCork              func(s uintptr, b int32, cb, userdata uintptr) uintptr

	notifyCB uintptr
	ioCB     uintptr
	listCB   uintptr
	subCB    uintptr
}

var pulseVoice struct {
	once sync.Once
	ok   bool
	ops  pulseVoiceOps
}

type pulseDevEnum struct {
	ml    uintptr
	names []string
	done  bool
}

var (
	pulseEnumNext atomic.Uintptr
	pulseEnums    sync.Map // uintptr -> *pulseDevEnum
	pulseSubNext  atomic.Uintptr
	pulseSubs     sync.Map // uintptr -> *pulseVoiceSession
)

func regSym(lib uintptr, fn any, sym string) (ok bool) {
	defer func() {
		if recover() != nil {
			ok = false
		}
	}()
	purego.RegisterLibFunc(fn, lib, sym)
	return true
}

func cstr(s string) *byte {
	b := make([]byte, len(s)+1)
	copy(b, s)
	return &b[0]
}

func goString(p *byte) string {
	if p == nil {
		return ""
	}
	var n int
	for *(*byte)(unsafe.Add(unsafe.Pointer(p), uintptr(n))) != 0 {
		n++
	}
	return string(unsafe.Slice(p, n))
}

// wrapPulseMainloopLock pins the calling goroutine to its OS thread while it
// holds PulseAudio's pthread_mutex_t, unlocking the OS thread only after
// pa_threaded_mainloop_unlock returns.
func wrapPulseMainloopLock(rawLock, rawUnlock func(uintptr)) (lock, unlock func(uintptr)) {
	lock = func(ml uintptr) {
		runtime.LockOSThread()
		ok := false
		defer func() {
			if !ok {
				runtime.UnlockOSThread()
			}
		}()
		rawLock(ml)
		ok = true
	}
	unlock = func(ml uintptr) {
		defer runtime.UnlockOSThread()
		rawUnlock(ml)
	}
	return lock, unlock
}

func loadPulseVoice() bool {
	pulseVoice.once.Do(func() {
		lib, err := purego.Dlopen("libpulse.so.0", purego.RTLD_NOW|purego.RTLD_LOCAL)
		if err != nil {
			return
		}
		o := &pulseVoice.ops
		var rawLock, rawUnlock func(m uintptr)
		ok := regSym(lib, &o.mainloopNew, "pa_threaded_mainloop_new") &&
			regSym(lib, &o.mainloopFree, "pa_threaded_mainloop_free") &&
			regSym(lib, &o.mainloopStart, "pa_threaded_mainloop_start") &&
			regSym(lib, &o.mainloopStop, "pa_threaded_mainloop_stop") &&
			regSym(lib, &rawLock, "pa_threaded_mainloop_lock") &&
			regSym(lib, &rawUnlock, "pa_threaded_mainloop_unlock") &&
			regSym(lib, &o.mainloopWait, "pa_threaded_mainloop_wait") &&
			regSym(lib, &o.mainloopSignal, "pa_threaded_mainloop_signal") &&
			regSym(lib, &o.mainloopGetAPI, "pa_threaded_mainloop_get_api") &&
			regSym(lib, &o.contextNew, "pa_context_new") &&
			regSym(lib, &o.contextUnref, "pa_context_unref") &&
			regSym(lib, &o.contextSetStateCallback, "pa_context_set_state_callback") &&
			regSym(lib, &o.contextConnect, "pa_context_connect") &&
			regSym(lib, &o.contextDisconnect, "pa_context_disconnect") &&
			regSym(lib, &o.contextGetState, "pa_context_get_state") &&
			regSym(lib, &o.contextSubscribe, "pa_context_subscribe") &&
			regSym(lib, &o.contextSetSubCallback, "pa_context_set_subscribe_callback") &&
			regSym(lib, &o.contextGetSourceList, "pa_context_get_source_info_list") &&
			regSym(lib, &o.contextGetSinkList, "pa_context_get_sink_info_list") &&
			regSym(lib, &o.operationUnref, "pa_operation_unref") &&
			regSym(lib, &o.operationGetState, "pa_operation_get_state") &&
			regSym(lib, &o.streamNew, "pa_stream_new") &&
			regSym(lib, &o.streamUnref, "pa_stream_unref") &&
			regSym(lib, &o.streamSetStateCallback, "pa_stream_set_state_callback") &&
			regSym(lib, &o.streamSetReadCallback, "pa_stream_set_read_callback") &&
			regSym(lib, &o.streamSetWriteCallback, "pa_stream_set_write_callback") &&
			regSym(lib, &o.streamConnectRecord, "pa_stream_connect_record") &&
			regSym(lib, &o.streamConnectPlayback, "pa_stream_connect_playback") &&
			regSym(lib, &o.streamDisconnect, "pa_stream_disconnect") &&
			regSym(lib, &o.streamGetState, "pa_stream_get_state") &&
			regSym(lib, &o.streamPeek, "pa_stream_peek") &&
			regSym(lib, &o.streamDrop, "pa_stream_drop") &&
			regSym(lib, &o.streamWritableSize, "pa_stream_writable_size") &&
			regSym(lib, &o.streamWrite, "pa_stream_write") &&
			regSym(lib, &o.streamCork, "pa_stream_cork")
		if !ok {
			return
		}
		// pa_threaded_mainloop_lock acquires a POSIX pthread_mutex_t owned by the
		// calling OS thread; pin the goroutine until mainloopUnlock releases it.
		o.mainloopLock, o.mainloopUnlock = wrapPulseMainloopLock(rawLock, rawUnlock)
		o.notifyCB = purego.NewCallback(func(_, ml uintptr) {
			pulseVoice.ops.mainloopSignal(ml, 0)
		})
		o.ioCB = purego.NewCallback(func(_, _, ml uintptr) {
			pulseVoice.ops.mainloopSignal(ml, 0)
		})
		o.listCB = purego.NewCallback(func(_ uintptr, info *paDeviceInfoPrefix, eol int32, id uintptr) {
			v, ok := pulseEnums.Load(id)
			if !ok {
				return
			}
			en := v.(*pulseDevEnum)
			if eol != 0 {
				en.done = true
				pulseVoice.ops.mainloopSignal(en.ml, 0)
				return
			}
			if info != nil && info.name != nil {
				en.names = append(en.names, goString(info.name))
			}
		})
		o.subCB = purego.NewCallback(func(_ uintptr, evType uint32, _ uint32, id uintptr) {
			v, ok := pulseSubs.Load(id)
			if !ok {
				return
			}
			s := v.(*pulseVoiceSession)
			if evType&paSubEventTypeMask == paSubEventRemove {
				go s.notifyRouteChange(driver.AudioRouteDeviceUnavailable)
			} else {
				go s.notifyRouteChange(driver.AudioRouteNewDevice)
			}
		})
		pulseVoice.ok = true
	})
	return pulseVoice.ok
}

// GStreamer webrtcechoprobe + webrtcdsp bindings (optional OS 3A path on Linux).
var gstVoice struct {
	once           sync.Once
	ok             bool
	hasWebRTC3A    bool
	hasPulse       bool
	initCheck      func(argc, argv, gerr uintptr) int32
	findFactory    func(name *byte) uintptr
	parseLaunch    func(desc *byte, gerr *uintptr) uintptr
	binGetByName   func(bin uintptr, name *byte) uintptr
	elemGetBus     func(elem uintptr) uintptr
	busPopFiltered func(bus uintptr, types uint32) uintptr
	setState       func(elem uintptr, state int32) int32
	getState       func(elem uintptr, state, pending *int32, timeout uint64) int32
	objectUnref    func(obj uintptr)
	miniObjUnref   func(obj uintptr)
	bufNewAlloc    func(allocator uintptr, size uintptr, params uintptr) uintptr
	bufFill        func(buf uintptr, offset uintptr, src unsafe.Pointer, size uintptr) uintptr
	bufGetSize     func(buf uintptr) uintptr
	bufExtract     func(buf uintptr, offset uintptr, dest unsafe.Pointer, size uintptr) uintptr
	sampleGetBuf   func(sample uintptr) uintptr
	appSrcPushBuf  func(appsrc, buf uintptr) int32
	appSinkTryPull func(appsink uintptr, timeout uint64) uintptr
	errorFree      func(gerr uintptr)
}

func loadGstVoice() bool {
	gstVoice.once.Do(func() {
		gstLib, err := purego.Dlopen("libgstreamer-1.0.so.0", purego.RTLD_NOW|purego.RTLD_GLOBAL)
		if err != nil {
			return
		}
		appLib, err := purego.Dlopen("libgstapp-1.0.so.0", purego.RTLD_NOW|purego.RTLD_GLOBAL)
		if err != nil {
			return
		}
		glibLib, err := purego.Dlopen("libglib-2.0.so.0", purego.RTLD_NOW|purego.RTLD_GLOBAL)
		if err != nil {
			return
		}
		ok := regSym(gstLib, &gstVoice.initCheck, "gst_init_check") &&
			regSym(gstLib, &gstVoice.findFactory, "gst_element_factory_find") &&
			regSym(gstLib, &gstVoice.parseLaunch, "gst_parse_launch") &&
			regSym(gstLib, &gstVoice.binGetByName, "gst_bin_get_by_name") &&
			regSym(gstLib, &gstVoice.elemGetBus, "gst_element_get_bus") &&
			regSym(gstLib, &gstVoice.busPopFiltered, "gst_bus_pop_filtered") &&
			regSym(gstLib, &gstVoice.setState, "gst_element_set_state") &&
			regSym(gstLib, &gstVoice.getState, "gst_element_get_state") &&
			regSym(gstLib, &gstVoice.objectUnref, "gst_object_unref") &&
			regSym(gstLib, &gstVoice.miniObjUnref, "gst_mini_object_unref") &&
			regSym(gstLib, &gstVoice.bufNewAlloc, "gst_buffer_new_allocate") &&
			regSym(gstLib, &gstVoice.bufFill, "gst_buffer_fill") &&
			regSym(gstLib, &gstVoice.bufGetSize, "gst_buffer_get_size") &&
			regSym(gstLib, &gstVoice.bufExtract, "gst_buffer_extract") &&
			regSym(gstLib, &gstVoice.sampleGetBuf, "gst_sample_get_buffer") &&
			regSym(appLib, &gstVoice.appSrcPushBuf, "gst_app_src_push_buffer") &&
			regSym(appLib, &gstVoice.appSinkTryPull, "gst_app_sink_try_pull_sample") &&
			regSym(glibLib, &gstVoice.errorFree, "g_error_free")
		if !ok {
			return
		}
		if gstVoice.initCheck(0, 0, 0) == 0 {
			return
		}
		gstVoice.ok = true
		dsp := gstVoice.findFactory(cstr("webrtcdsp"))
		probe := gstVoice.findFactory(cstr("webrtcechoprobe"))
		if dsp != 0 {
			gstVoice.objectUnref(dsp)
		}
		if probe != 0 {
			gstVoice.objectUnref(probe)
		}
		gstVoice.hasWebRTC3A = dsp != 0 && probe != 0

		psrc := gstVoice.findFactory(cstr("pulsesrc"))
		psink := gstVoice.findFactory(cstr("pulsesink"))
		if psrc != 0 {
			gstVoice.objectUnref(psrc)
		}
		if psink != 0 {
			gstVoice.objectUnref(psink)
		}
		gstVoice.hasPulse = psrc != 0 && psink != 0
	})
	return gstVoice.ok
}

func platformSupported() bool {
	return loadPulseVoice() || loadGstVoice()
}

// openWait bounds how long a session may take to open, checking its devices included. It is what an output gets (OpenWait in internal/platform/pcmoutput), as both ends can be the same sleeping Bluetooth headset.
const openWait = 8 * time.Second

// platformOpen opens the session, or fails with ErrUnavailable once openWait has passed or the app is to end. A session that opens after that is closed at once.
func platformOpen(cfg Config, onInterrupt func(error), onRouteChange func(driver.AudioRouteChange)) (voiceBackend, error) {
	return openWithin(openWait, syswait.Quitting(), func() (voiceBackend, error) { return openLinux(cfg, onInterrupt, onRouteChange) })
}

func openWithin(limit time.Duration, quitting <-chan struct{}, open func() (voiceBackend, error)) (voiceBackend, error) {
	s, err := syswait.Within("the sound server", limit, quitting, open, func(s voiceBackend, err error) {
		if err == nil {
			s.Close()
		}
	})
	if errors.Is(err, syswait.ErrNoAnswer) || errors.Is(err, syswait.ErrQuitting) {
		err = fmt.Errorf("%w: %w", ErrUnavailable, err)
	}
	return s, err
}

func openLinux(cfg Config, onInterrupt func(error), onRouteChange func(driver.AudioRouteChange)) (voiceBackend, error) {
	// Validate explicit input/output device names against PulseAudio when set.
	if (cfg.InputDevice != "" || cfg.OutputDevice != "") && loadPulseVoice() {
		if err := validatePulseDevices(cfg.InputDevice, cfg.OutputDevice); err != nil {
			return nil, err
		}
	} else if cfg.InputDevice != "" || cfg.OutputDevice != "" {
		return nil, ErrNoDevice
	}

	// Prefer GStreamer webrtcechoprobe + webrtcdsp when OS 3A is requested and
	// both plugins are installed. If opening fails, fall back cleanly to raw
	// PulseAudio duplex and report Processing{} rather than failing to open audio.
	if cfg.requestedProcessing().Any() && loadGstVoice() && gstVoice.hasWebRTC3A {
		if s, err := openGstVoiceSession(cfg, onInterrupt, onRouteChange); err == nil {
			return s, nil
		}
	}

	if loadPulseVoice() {
		return openPulseVoiceSession(cfg, onInterrupt, onRouteChange)
	}
	return nil, ErrUnavailable
}

func validatePulseDevices(inputDev, outputDev string) error {
	o := &pulseVoice.ops
	ml := o.mainloopNew()
	if ml == 0 {
		return ErrUnavailable
	}
	defer o.mainloopFree(ml)
	ctx := o.contextNew(o.mainloopGetAPI(ml), cstr("nsgo-voice-probe"))
	if ctx == 0 {
		return ErrUnavailable
	}
	defer o.contextUnref(ctx)
	o.contextSetStateCallback(ctx, o.notifyCB, ml)
	if o.contextConnect(ctx, nil, 0, 0) < 0 {
		return ErrUnavailable
	}
	if o.mainloopStart(ml) < 0 {
		return ErrUnavailable
	}
	defer o.mainloopStop(ml)

	o.mainloopLock(ml)
	defer o.mainloopUnlock(ml)
	for {
		st := o.contextGetState(ctx)
		if st == paContextReady {
			break
		}
		if st == paContextFailed || st == paContextTerminated {
			return ErrUnavailable
		}
		o.mainloopWait(ml)
	}
	defer o.contextDisconnect(ctx)

	query := func(listFn func(uintptr, uintptr, uintptr) uintptr) []string {
		en := &pulseDevEnum{ml: ml}
		id := pulseEnumNext.Add(1)
		pulseEnums.Store(id, en)
		defer pulseEnums.Delete(id)
		op := listFn(ctx, o.listCB, id)
		if op == 0 {
			return nil
		}
		for !en.done {
			st := o.contextGetState(ctx)
			if st == paContextFailed || st == paContextTerminated {
				break
			}
			o.mainloopWait(ml)
		}
		o.operationUnref(op)
		return en.names
	}

	if inputDev != "" {
		if !slices.Contains(query(o.contextGetSourceList), inputDev) {
			return fmt.Errorf("%w: input %q", ErrNoDevice, inputDev)
		}
	}
	if outputDev != "" {
		if !slices.Contains(query(o.contextGetSinkList), outputDev) {
			return fmt.Errorf("%w: output %q", ErrNoDevice, outputDev)
		}
	}
	return nil
}

// --- GStreamer webrtcechoprobe + webrtcdsp session ---

type gstVoiceSession struct {
	cfg           Config
	fmt           Format
	onInterrupt   func(error)
	onRouteChange func(driver.AudioRouteChange)

	pipeline uintptr
	bus      uintptr
	appsrc   uintptr
	appsink  uintptr

	mu     sync.Mutex
	closed bool
	active bool
	muted  atomic.Bool
	stopCh chan struct{}
	wg     sync.WaitGroup
	stats  voiceStats
}

func quoteGstProp(s string) string {
	return `"` + strings.ReplaceAll(strings.ReplaceAll(s, `\`, `\\`), `"`, `\"`) + `"`
}

func gstWebRTCRate(rate int) int {
	switch {
	case rate >= 40000:
		return 48000
	case rate >= 24000:
		return 32000
	case rate >= 12000:
		return 16000
	default:
		return 8000
	}
}

func gstVoicePipelineDesc(cfg Config, hasPulse bool) string {
	req := cfg.requestedProcessing()
	srcElem := "autoaudiosrc"
	if cfg.InputDevice != "" {
		srcElem = "pulsesrc buffer-time=40000 latency-time=10000 device=" + quoteGstProp(cfg.InputDevice)
	} else if hasPulse {
		srcElem = "pulsesrc buffer-time=40000 latency-time=10000"
	}
	sinkElem := "autoaudiosink"
	if cfg.OutputDevice != "" {
		sinkElem = "pulsesink buffer-time=40000 latency-time=10000 device=" + quoteGstProp(cfg.OutputDevice)
	} else if hasPulse {
		sinkElem = "pulsesink buffer-time=40000 latency-time=10000"
	}
	appCaps := fmt.Sprintf("audio/x-raw,format=F32LE,layout=interleaved,rate=%d,channels=%d", cfg.SampleRate, cfg.Channels)
	dspCaps := fmt.Sprintf("audio/x-raw,format=S16LE,layout=interleaved,rate=%d,channels=%d", gstWebRTCRate(cfg.SampleRate), cfg.Channels)
	return fmt.Sprintf(
		`appsrc name=nsgo_src is-live=true format=time do-timestamp=true caps="%s" ! audioconvert ! audioresample ! %s ! webrtcechoprobe name=nsgo_probe ! audioconvert ! audioresample ! %s  %s ! audioconvert ! audioresample ! %s ! webrtcdsp probe=nsgo_probe echo-cancel=%t noise-suppression=%t noise-suppression-level=high gain-control=%t ! audioconvert ! audioresample ! %s ! appsink name=nsgo_sink emit-signals=false sync=false max-buffers=8 drop=true`,
		appCaps, dspCaps, sinkElem, srcElem, dspCaps,
		req.EchoCancellation, req.NoiseSuppression, req.AutoGainControl,
		appCaps,
	)
}

func openGstVoiceSession(cfg Config, onInterrupt func(error), onRouteChange func(driver.AudioRouteChange)) (voiceBackend, error) {
	req := cfg.requestedProcessing()
	desc := gstVoicePipelineDesc(cfg, gstVoice.hasPulse)

	var gerr uintptr
	pipe := gstVoice.parseLaunch(cstr(desc), &gerr)
	if gerr != 0 {
		gstVoice.errorFree(gerr)
		if pipe != 0 {
			gstVoice.setState(pipe, gstStateNull)
			gstVoice.objectUnref(pipe)
		}
		return nil, fmt.Errorf("%w: GStreamer webrtcdsp pipeline unavailable", ErrUnavailable)
	}
	if pipe == 0 {
		return nil, fmt.Errorf("%w: GStreamer webrtcdsp pipeline unavailable", ErrUnavailable)
	}
	appsrc := gstVoice.binGetByName(pipe, cstr("nsgo_src"))
	appsink := gstVoice.binGetByName(pipe, cstr("nsgo_sink"))
	bus := gstVoice.elemGetBus(pipe)
	if appsrc == 0 || appsink == 0 {
		if bus != 0 {
			gstVoice.objectUnref(bus)
		}
		if appsrc != 0 {
			gstVoice.objectUnref(appsrc)
		}
		if appsink != 0 {
			gstVoice.objectUnref(appsink)
		}
		gstVoice.setState(pipe, gstStateNull)
		gstVoice.objectUnref(pipe)
		return nil, fmt.Errorf("%w: GStreamer voice endpoints missing", ErrUnavailable)
	}

	if gstVoice.setState(pipe, gstStateReady) == 0 {
		if bus != 0 {
			gstVoice.objectUnref(bus)
		}
		gstVoice.objectUnref(appsrc)
		gstVoice.objectUnref(appsink)
		gstVoice.setState(pipe, gstStateNull)
		gstVoice.objectUnref(pipe)
		return nil, fmt.Errorf("%w: GStreamer voice pipeline failed READY", ErrUnavailable)
	}

	frameSize := frameSizeFor(cfg.SampleRate, cfg.FrameDuration)
	s := &gstVoiceSession{
		cfg:           cfg,
		onInterrupt:   onInterrupt,
		onRouteChange: onRouteChange,
		pipeline:      pipe,
		bus:           bus,
		appsrc:        appsrc,
		appsink:       appsink,
		fmt: Format{
			SampleRate: cfg.SampleRate,
			Channels:   cfg.Channels,
			FrameSize:  frameSize,
			Processing: req,
			Backend:    "linux-gstreamer-aec",
		},
	}
	s.stats.latencyNanos.Store(int64(time.Duration(frameSize) * time.Second / time.Duration(cfg.SampleRate)))
	return s, nil
}

func (s *gstVoiceSession) Start() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.closed {
		return ErrClosed
	}
	if s.active {
		return nil
	}
	if gstVoice.setState(s.pipeline, gstStatePlaying) == 0 {
		return fmt.Errorf("%w: GStreamer pipeline failed PLAYING", ErrUnavailable)
	}
	stopCh := make(chan struct{})
	s.stopCh = stopCh
	s.active = true
	s.wg.Add(2)
	go s.renderLoop(stopCh)
	go s.captureLoop(stopCh)
	return nil
}

func (s *gstVoiceSession) renderLoop(stopCh <-chan struct{}) {
	defer s.wg.Done()
	frames := s.fmt.FrameSize
	ch := s.fmt.Channels
	pcm := make([]float32, frames*ch)
	raw := make([]byte, len(pcm)*4)
	interval := time.Duration(frames) * time.Second / time.Duration(s.fmt.SampleRate)
	if interval <= 0 {
		interval = 20 * time.Millisecond
	}
	ticker := time.NewTicker(interval)
	defer ticker.Stop()

	for {
		select {
		case <-stopCh:
			return
		case <-ticker.C:
			renderInto(s.cfg.OnRender, pcm, frames, ch, &s.stats)
			encodeFloat32LE(raw, pcm)
			buf := gstVoice.bufNewAlloc(0, uintptr(len(raw)), 0)
			if buf == 0 {
				continue
			}
			gstVoice.bufFill(buf, 0, unsafe.Pointer(&raw[0]), uintptr(len(raw)))
			runtime.KeepAlive(raw)
			if gstVoice.appSrcPushBuf(s.appsrc, buf) != 0 {
				// Pipeline stopped or errored.
				return
			}
		}
	}
}

func (s *gstVoiceSession) captureLoop(stopCh <-chan struct{}) {
	defer s.wg.Done()
	ch := s.fmt.Channels
	chunker := newFrameChunker(s.fmt.FrameSize, ch)
	var raw []byte
	var pcm []float32
	const pullTimeout = uint64(50 * time.Millisecond)

	for {
		select {
		case <-stopCh:
			return
		default:
		}
		sample := gstVoice.appSinkTryPull(s.appsink, pullTimeout)
		if sample == 0 {
			if s.bus != 0 {
				if msg := gstVoice.busPopFiltered(s.bus, gstMessageError); msg != 0 {
					gstVoice.miniObjUnref(msg)
					if s.onInterrupt != nil {
						go s.onInterrupt(fmt.Errorf("%w: GStreamer voice pipeline error", ErrUnavailable))
					}
					return
				}
			}
			continue
		}
		buf := gstVoice.sampleGetBuf(sample)
		if buf != 0 {
			sz := int(gstVoice.bufGetSize(buf))
			if sz >= 4 {
				if cap(raw) < sz {
					raw = make([]byte, sz)
				} else {
					raw = raw[:sz]
				}
				copied := int(gstVoice.bufExtract(buf, 0, unsafe.Pointer(&raw[0]), uintptr(sz)))
				n := copied / 4
				if cap(pcm) < n {
					pcm = make([]float32, n)
				} else {
					pcm = pcm[:n]
				}
				decodeFloat32LE(pcm, raw[:copied])
				muted := s.muted.Load()
				chunker.push(pcm, func(block []float32) {
					deliverCapture(s.cfg.OnCapture, block, len(block)/ch, ch, muted, &s.stats)
				})
			}
		}
		gstVoice.miniObjUnref(sample)
	}
}

func (s *gstVoiceSession) Pause() {
	s.mu.Lock()
	defer s.mu.Unlock()
	if !s.active {
		return
	}
	stopCh := s.stopCh
	s.stopCh = nil
	s.active = false
	close(stopCh)
	s.wg.Wait()
	if !s.closed && s.pipeline != 0 {
		gstVoice.setState(s.pipeline, gstStatePaused)
	}
}

func (s *gstVoiceSession) Close() {
	s.mu.Lock()
	if s.closed {
		s.mu.Unlock()
		return
	}
	s.closed = true
	if s.active {
		s.active = false
		if s.stopCh != nil {
			close(s.stopCh)
			s.stopCh = nil
		}
	}
	s.wg.Wait()
	pipe, bus, src, sink := s.pipeline, s.bus, s.appsrc, s.appsink
	s.pipeline, s.bus, s.appsrc, s.appsink = 0, 0, 0, 0
	s.mu.Unlock()

	if pipe != 0 {
		gstVoice.setState(pipe, gstStateNull)
	}
	if bus != 0 {
		gstVoice.objectUnref(bus)
	}
	if src != 0 {
		gstVoice.objectUnref(src)
	}
	if sink != 0 {
		gstVoice.objectUnref(sink)
	}
	if pipe != 0 {
		gstVoice.objectUnref(pipe)
	}
}

func (s *gstVoiceSession) Format() Format                   { return s.fmt }
func (s *gstVoiceSession) SetMuted(muted bool)              { s.muted.Store(muted) }
func (s *gstVoiceSession) Muted() bool                      { return s.muted.Load() }
func (s *gstVoiceSession) SetOutputRoute(OutputRoute) error { return ErrRouteUnsupported }
func (s *gstVoiceSession) Stats() Stats                     { return s.stats.snapshot() }

// --- PulseAudio / pipewire-pulse raw duplex session ---

type pulseVoiceSession struct {
	cfg           Config
	fmt           Format
	onInterrupt   func(error)
	onRouteChange func(driver.AudioRouteChange)

	ml    uintptr
	ctx   uintptr
	rec   uintptr
	play  uintptr
	subID uintptr

	mu     sync.Mutex
	closed bool
	active atomic.Bool
	muted  atomic.Bool
	stopCh chan struct{}
	done   chan struct{}
	stats  voiceStats
}

func openPulseVoiceSession(cfg Config, onInterrupt func(error), onRouteChange func(driver.AudioRouteChange)) (voiceBackend, error) {
	o := &pulseVoice.ops
	ml := o.mainloopNew()
	if ml == 0 {
		return nil, ErrUnavailable
	}
	ctx := o.contextNew(o.mainloopGetAPI(ml), cstr("nsgo-voice"))
	if ctx == 0 {
		o.mainloopFree(ml)
		return nil, ErrUnavailable
	}
	o.contextSetStateCallback(ctx, o.notifyCB, ml)
	if o.contextConnect(ctx, nil, 0, 0) < 0 {
		o.contextUnref(ctx)
		o.mainloopFree(ml)
		return nil, ErrUnavailable
	}
	if o.mainloopStart(ml) < 0 {
		o.contextDisconnect(ctx)
		o.contextUnref(ctx)
		o.mainloopFree(ml)
		return nil, ErrUnavailable
	}

	cleanup := func(rec, play uintptr) {
		o.mainloopLock(ml)
		if rec != 0 {
			o.streamDisconnect(rec)
			o.streamUnref(rec)
		}
		if play != 0 {
			o.streamDisconnect(play)
			o.streamUnref(play)
		}
		o.contextDisconnect(ctx)
		o.mainloopUnlock(ml)
		o.mainloopStop(ml)
		o.contextUnref(ctx)
		o.mainloopFree(ml)
	}

	o.mainloopLock(ml)
	for {
		st := o.contextGetState(ctx)
		if st == paContextReady {
			break
		}
		if st == paContextFailed || st == paContextTerminated {
			o.mainloopUnlock(ml)
			cleanup(0, 0)
			return nil, ErrUnavailable
		}
		o.mainloopWait(ml)
	}

	ss := paSampleSpec{
		format:   paSampleFloat32LE,
		rate:     uint32(cfg.SampleRate),
		channels: uint8(cfg.Channels),
	}
	frameSize := frameSizeFor(cfg.SampleRate, cfg.FrameDuration)
	blockBytes := uint32(frameSize * cfg.Channels * 4)
	attr := paBufferAttr{
		maxlength: blockBytes * 4,
		tlength:   blockBytes * 2,
		prebuf:    ^uint32(0),
		minreq:    blockBytes,
		fragsize:  blockBytes,
	}

	rec := o.streamNew(ctx, cstr("nsgo-voice-capture"), &ss, 0)
	play := o.streamNew(ctx, cstr("nsgo-voice-playback"), &ss, 0)
	if rec == 0 || play == 0 {
		o.mainloopUnlock(ml)
		cleanup(rec, play)
		return nil, ErrUnavailable
	}

	o.streamSetStateCallback(rec, o.notifyCB, ml)
	o.streamSetReadCallback(rec, o.ioCB, ml)
	o.streamSetStateCallback(play, o.notifyCB, ml)
	o.streamSetWriteCallback(play, o.ioCB, ml)

	var inDev, outDev *byte
	if cfg.InputDevice != "" {
		inDev = cstr(cfg.InputDevice)
	}
	if cfg.OutputDevice != "" {
		outDev = cstr(cfg.OutputDevice)
	}
	flags := uint32(paStreamStartCorked | paStreamAdjustLatency)
	if o.streamConnectRecord(rec, inDev, &attr, flags) < 0 || o.streamConnectPlayback(play, outDev, &attr, flags, 0, 0) < 0 {
		o.mainloopUnlock(ml)
		cleanup(rec, play)
		return nil, ErrUnavailable
	}

	for {
		rs := o.streamGetState(rec)
		ps := o.streamGetState(play)
		if rs == paStreamReady && ps == paStreamReady {
			break
		}
		if rs == paStreamFailed || rs == paStreamTerminated || ps == paStreamFailed || ps == paStreamTerminated {
			o.mainloopUnlock(ml)
			cleanup(rec, play)
			return nil, ErrUnavailable
		}
		o.mainloopWait(ml)
	}

	s := &pulseVoiceSession{
		cfg:           cfg,
		onInterrupt:   onInterrupt,
		onRouteChange: onRouteChange,
		ml:            ml,
		ctx:           ctx,
		rec:           rec,
		play:          play,
		stopCh:        make(chan struct{}),
		done:          make(chan struct{}),
		fmt: Format{
			SampleRate: cfg.SampleRate,
			Channels:   cfg.Channels,
			FrameSize:  frameSize,
			// Raw duplex fallback: explicitly report OS 3A as inactive.
			Processing: Processing{},
			Backend:    "linux-pulse-raw",
		},
	}
	s.subID = pulseSubNext.Add(1)
	pulseSubs.Store(s.subID, s)
	o.contextSetSubCallback(ctx, o.subCB, s.subID)
	if op := o.contextSubscribe(ctx, paSubMaskSink|paSubMaskSource|paSubMaskServer, 0, 0); op != 0 {
		o.operationUnref(op)
	}
	o.mainloopUnlock(ml)

	s.stats.latencyNanos.Store(int64(time.Duration(frameSize*2) * time.Second / time.Duration(cfg.SampleRate)))
	go s.pumpLoop()
	return s, nil
}

func (s *pulseVoiceSession) pumpLoop() {
	defer close(s.done)
	o := &pulseVoice.ops
	ch := s.fmt.Channels
	chunker := newFrameChunker(s.fmt.FrameSize, ch)
	renderBuf := make([]float32, s.fmt.FrameSize*ch)
	var capScratch []float32

	for {
		select {
		case <-s.stopCh:
			return
		default:
		}

		o.mainloopLock(s.ml)
		stCtx := o.contextGetState(s.ctx)
		stRec := o.streamGetState(s.rec)
		stPlay := o.streamGetState(s.play)
		if stCtx != paContextReady || stRec != paStreamReady || stPlay != paStreamReady {
			o.mainloopUnlock(s.ml)
			wasActive := s.active.Swap(false)
			if wasActive && s.onInterrupt != nil {
				go s.onInterrupt(ErrInterrupted)
			}
			return
		}

		didWork := false
		if s.active.Load() {
			// Feed playback if writable.
			if writable := int(o.streamWritableSize(s.play)); writable >= ch*4 {
				frames := min(writable/(ch*4), s.fmt.FrameSize)
				if frames > 0 {
					didWork = true
					o.mainloopUnlock(s.ml)
					renderInto(s.cfg.OnRender, renderBuf, frames, ch, &s.stats)
					o.mainloopLock(s.ml)
					if s.active.Load() && o.streamGetState(s.play) == paStreamReady {
						nbytes := uintptr(frames * ch * 4)
						o.streamWrite(s.play, unsafe.Pointer(&renderBuf[0]), nbytes, 0, 0, paSeekRelative)
					}
				}
			}
			// Drain captured audio.
			var ptr unsafe.Pointer
			var nbytes uintptr
			if o.streamPeek(s.rec, &ptr, &nbytes) == 0 && nbytes > 0 {
				didWork = true
				n := int(nbytes) / 4
				if cap(capScratch) < n {
					capScratch = make([]float32, n)
				} else {
					capScratch = capScratch[:n]
				}
				if ptr != nil && n > 0 {
					copy(capScratch, unsafe.Slice((*float32)(ptr), n))
				} else {
					clear(capScratch)
				}
				o.streamDrop(s.rec)
				o.mainloopUnlock(s.ml)
				muted := s.muted.Load()
				chunker.push(capScratch, func(block []float32) {
					deliverCapture(s.cfg.OnCapture, block, len(block)/ch, ch, muted, &s.stats)
				})
				continue
			}
		}

		if !didWork {
			select {
			case <-s.stopCh:
				o.mainloopUnlock(s.ml)
				return
			default:
			}
			o.mainloopWait(s.ml)
		}
		o.mainloopUnlock(s.ml)
	}
}

func (s *pulseVoiceSession) setCorked(corked int32) {
	o := &pulseVoice.ops
	o.mainloopLock(s.ml)
	defer o.mainloopUnlock(s.ml)
	if op := o.streamCork(s.play, corked, 0, 0); op != 0 {
		o.operationUnref(op)
	}
	if op := o.streamCork(s.rec, corked, 0, 0); op != 0 {
		o.operationUnref(op)
	}
	o.mainloopSignal(s.ml, 0)
}

func (s *pulseVoiceSession) Start() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.closed {
		return ErrClosed
	}
	select {
	case <-s.done:
		return ErrUnavailable
	default:
	}
	if s.active.Swap(true) {
		return nil
	}
	s.setCorked(0)
	return nil
}

func (s *pulseVoiceSession) Pause() {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.closed || !s.active.Swap(false) {
		return
	}
	s.setCorked(1)
}

func (s *pulseVoiceSession) Close() {
	s.mu.Lock()
	if s.closed {
		s.mu.Unlock()
		return
	}
	s.closed = true
	s.active.Store(false)
	close(s.stopCh)
	o := &pulseVoice.ops
	o.mainloopLock(s.ml)
	o.mainloopSignal(s.ml, 0)
	o.mainloopUnlock(s.ml)
	s.mu.Unlock()

	<-s.done

	pulseSubs.Delete(s.subID)
	o.mainloopLock(s.ml)
	o.contextSetSubCallback(s.ctx, 0, 0)
	o.streamDisconnect(s.rec)
	o.streamUnref(s.rec)
	o.streamDisconnect(s.play)
	o.streamUnref(s.play)
	o.contextDisconnect(s.ctx)
	o.mainloopUnlock(s.ml)
	o.mainloopStop(s.ml)
	o.contextUnref(s.ctx)
	o.mainloopFree(s.ml)
}

func (s *pulseVoiceSession) Format() Format                   { return s.fmt }
func (s *pulseVoiceSession) SetMuted(muted bool)              { s.muted.Store(muted) }
func (s *pulseVoiceSession) Muted() bool                      { return s.muted.Load() }
func (s *pulseVoiceSession) SetOutputRoute(OutputRoute) error { return ErrRouteUnsupported }
func (s *pulseVoiceSession) Stats() Stats                     { return s.stats.snapshot() }

func (s *pulseVoiceSession) notifyRouteChange(change driver.AudioRouteChange) {
	if s.onRouteChange != nil {
		s.onRouteChange(change)
	}
}
