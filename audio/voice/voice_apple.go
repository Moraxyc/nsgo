//go:build darwin && !tvos && !nsgowatch && !nsgotui && !nsgoandroidhost

package voice

import (
	"fmt"
	"structs"
	"sync"
	"sync/atomic"
	"time"
	"unsafe"

	"github.com/ebitengine/purego"

	"github.com/nsgo-dev/nsgo/internal/driver"
	"github.com/nsgo-dev/nsgo/internal/platform/privacy"
)

const (
	auTypeOutput         = 0x61756f75 // 'auou'
	auSubTypeVoiceProcIO = 0x7670696f // 'vpio'
	auManufApple         = 0x6170706c // 'appl'

	auFormatLinearPCM = 0x6c70636d // 'lpcm'
	auFlagFloatPacked = 1 | 8      // kAudioFormatFlagIsFloat | kAudioFormatFlagIsPacked

	auScopeGlobal = 0
	auScopeInput  = 1
	auScopeOutput = 2

	auPropStreamFormat          = 8
	auPropMaxFramesPerSlice     = 14
	auPropSetRenderCallback     = 23
	auPropCurrentDevice         = 2000
	auPropEnableIO              = 2003
	auPropSetInputCallback      = 2005
	auPropVoiceBypassProcessing = 2100
	auPropVoiceEnableAGC        = 2101
	auPropVoiceMuteOutput       = 2104

	auMaxCaptureFrames = 4096
)

type auComponentDesc struct {
	_                                        structs.HostLayout
	kind, subtype, manufacturer, flags, mask uint32
}

type auStreamDesc struct {
	_                                        structs.HostLayout
	rate                                     float64
	format, flags, bytesPacket, framesPacket uint32
	bytesFrame, channels, bits, reserved     uint32
}

type auRenderCallback struct {
	_        structs.HostLayout
	fun, ctx uintptr
}

type auTimestamp struct {
	_          structs.HostLayout
	sampleTime float64
	hostTime   uint64
	rateScalar float64
	wordClock  uint64
	smpte      [24]byte
	flags      uint32
}

type auBufferList struct {
	_      structs.HostLayout
	count  uint32
	_      uint32
	buffer struct {
		channels, bytes uint32
		data            *float32
	}
}

var appleVoiceLib struct {
	once    sync.Once
	ok      bool
	find    func(uintptr, *auComponentDesc) uintptr
	create  func(uintptr, *uintptr) int32
	dispose func(uintptr) int32
	set     func(uintptr, uint32, uint32, uint32, unsafe.Pointer, uint32) int32
	get     func(uintptr, uint32, uint32, uint32, unsafe.Pointer, *uint32) int32
	init    func(uintptr) int32
	uninit  func(uintptr) int32
	reset   func(uintptr, uint32, uint32) int32
	render  func(uintptr, *uint32, *auTimestamp, uint32, uint32, *auBufferList) int32
	start   func(uintptr) int32
	stop    func(uintptr) int32

	renderCB uintptr
	inputCB  uintptr
}

func loadAppleVoice() bool {
	appleVoiceLib.once.Do(func() {
		lib, err := purego.Dlopen("/System/Library/Frameworks/AudioToolbox.framework/AudioToolbox", purego.RTLD_NOW|purego.RTLD_GLOBAL)
		if err != nil {
			return
		}
		purego.RegisterLibFunc(&appleVoiceLib.find, lib, "AudioComponentFindNext")
		purego.RegisterLibFunc(&appleVoiceLib.create, lib, "AudioComponentInstanceNew")
		purego.RegisterLibFunc(&appleVoiceLib.dispose, lib, "AudioComponentInstanceDispose")
		purego.RegisterLibFunc(&appleVoiceLib.set, lib, "AudioUnitSetProperty")
		purego.RegisterLibFunc(&appleVoiceLib.get, lib, "AudioUnitGetProperty")
		purego.RegisterLibFunc(&appleVoiceLib.init, lib, "AudioUnitInitialize")
		purego.RegisterLibFunc(&appleVoiceLib.uninit, lib, "AudioUnitUninitialize")
		purego.RegisterLibFunc(&appleVoiceLib.reset, lib, "AudioUnitReset")
		purego.RegisterLibFunc(&appleVoiceLib.render, lib, "AudioUnitRender")
		purego.RegisterLibFunc(&appleVoiceLib.start, lib, "AudioOutputUnitStart")
		purego.RegisterLibFunc(&appleVoiceLib.stop, lib, "AudioOutputUnitStop")
		appleVoiceLib.renderCB = purego.NewCallback(appleVoiceRenderCB)
		appleVoiceLib.inputCB = purego.NewCallback(appleVoiceInputCB)
		appleVoiceLib.ok = true
	})
	return appleVoiceLib.ok
}

const (
	appleVoiceSlotBits = 8
	appleVoiceMaxSlots = 1 << appleVoiceSlotBits
	appleVoiceSlotMask = appleVoiceMaxSlots - 1
)

type appleVoiceTable struct {
	mu    sync.Mutex
	next  uint32
	gen   uint64
	slots [appleVoiceMaxSlots]atomic.Pointer[appleVoiceSession]
}

var appleVoiceStreams appleVoiceTable

func (t *appleVoiceTable) register(s *appleVoiceSession) (uintptr, error) {
	t.mu.Lock()
	defer t.mu.Unlock()
	for i := range uint32(appleVoiceMaxSlots) {
		idx := (t.next + i) & appleVoiceSlotMask
		if t.slots[idx].Load() != nil {
			continue
		}
		t.gen++
		tag := uintptr(t.gen) << appleVoiceSlotBits
		if tag == 0 {
			t.gen++
			tag = uintptr(t.gen) << appleVoiceSlotBits
		}
		id := tag | uintptr(idx)
		s.id = id
		t.slots[idx].Store(s)
		t.next = (idx + 1) & appleVoiceSlotMask
		return id, nil
	}
	return 0, ErrBusy
}

func (t *appleVoiceTable) unregister(s *appleVoiceSession) {
	if s == nil || s.id == 0 {
		return
	}
	t.mu.Lock()
	idx := s.id & appleVoiceSlotMask
	if t.slots[idx].Load() == s {
		t.slots[idx].Store(nil)
	}
	t.mu.Unlock()
}

func (t *appleVoiceTable) lookup(id uintptr) *appleVoiceSession {
	if id == 0 {
		return nil
	}
	s := t.slots[id&appleVoiceSlotMask].Load()
	if s == nil || s.id != id {
		return nil
	}
	return s
}

type appleVoiceSession struct {
	id            uintptr
	unit          uintptr
	cfg           Config
	fmt           Format
	onInterrupt   func(error)
	onRouteChange func(driver.AudioRouteChange)

	mu         sync.Mutex
	closed     bool
	active     bool
	releaseSes func()
	// setRoute changes the route of the session held, nil while none is.
	setRoute func(OutputRoute) error
	unwatch  func()
	route    OutputRoute

	running    atomic.Bool
	muted      atomic.Bool
	stats      voiceStats
	captureBuf []float32
	chunker    *frameChunker
}

func platformSupported() bool {
	if isAppleVoiceUnsupported() {
		return false
	}
	return loadAppleVoice()
}

func authorizeApple() error {
	switch privacy.Status(driver.PermissionMicrophone) {
	case driver.PermissionGranted:
		return nil
	case driver.PermissionNotAsked:
	default:
		return ErrDenied
	}
	if err := checkAppleUsageDescription(); err != nil {
		return err
	}
	answer := make(chan int, 1)
	privacy.Request(driver.PermissionMicrophone, func(status int) { answer <- status })
	if <-answer != driver.PermissionGranted {
		return ErrDenied
	}
	return nil
}

func platformOpen(cfg Config, onInterrupt func(error), onRouteChange func(driver.AudioRouteChange)) (voiceBackend, error) {
	if isAppleVoiceUnsupported() {
		return nil, ErrUnsupported
	}
	if !loadAppleVoice() {
		return nil, ErrUnsupported
	}
	if err := authorizeApple(); err != nil {
		return nil, err
	}

	comp := appleVoiceLib.find(0, &auComponentDesc{
		kind:         auTypeOutput,
		subtype:      auSubTypeVoiceProcIO,
		manufacturer: auManufApple,
	})
	if comp == 0 {
		return nil, ErrUnavailable
	}

	s := &appleVoiceSession{
		cfg:           cfg,
		onInterrupt:   onInterrupt,
		onRouteChange: onRouteChange,
		route:         cfg.Route,
	}
	if status := appleVoiceLib.create(comp, &s.unit); status != 0 || s.unit == 0 {
		return nil, fmt.Errorf("%w: AudioComponentInstanceNew OSStatus %d", ErrUnavailable, status)
	}

	if _, err := appleVoiceStreams.register(s); err != nil {
		appleVoiceLib.dispose(s.unit)
		return nil, err
	}

	if err := s.configure(); err != nil {
		s.Close()
		return nil, err
	}

	s.unwatch = watchAppleRoute(s)
	return s, nil
}

func (s *appleVoiceSession) configure() error {
	// Enable input on bus 1 (microphone) and output on bus 0 (speaker).
	enable := uint32(1)
	if st := appleVoiceLib.set(s.unit, auPropEnableIO, auScopeInput, 1, unsafe.Pointer(&enable), 4); st != 0 {
		return fmt.Errorf("%w: enable VPIO input OSStatus %d", ErrUnavailable, st)
	}
	if st := appleVoiceLib.set(s.unit, auPropEnableIO, auScopeOutput, 0, unsafe.Pointer(&enable), 4); st != 0 {
		return fmt.Errorf("%w: enable VPIO output OSStatus %d", ErrUnavailable, st)
	}

	if err := selectAppleDevices(s.unit, s.cfg.InputDevice, s.cfg.OutputDevice); err != nil {
		return err
	}

	// Negotiate sample rate and channels across both buses.
	type candidate struct {
		rate, channels int
	}
	candidates := []candidate{{s.cfg.SampleRate, s.cfg.Channels}}
	if s.cfg.Channels != 1 {
		candidates = append(candidates, candidate{s.cfg.SampleRate, 1})
	}
	for _, r := range []int{48000, 44100, 16000} {
		if r != s.cfg.SampleRate {
			candidates = append(candidates, candidate{r, 1})
		}
	}

	var negotiated candidate
	var formatOK bool
	var lastStatus int32
	for _, cand := range candidates {
		stride := uint32(cand.channels * 4)
		desc := auStreamDesc{
			rate:         float64(cand.rate),
			format:       auFormatLinearPCM,
			flags:        auFlagFloatPacked,
			bytesPacket:  stride,
			framesPacket: 1,
			bytesFrame:   stride,
			channels:     uint32(cand.channels),
			bits:         32,
		}
		stOut := appleVoiceLib.set(s.unit, auPropStreamFormat, auScopeInput, 0, unsafe.Pointer(&desc), uint32(unsafe.Sizeof(desc)))
		stIn := appleVoiceLib.set(s.unit, auPropStreamFormat, auScopeOutput, 1, unsafe.Pointer(&desc), uint32(unsafe.Sizeof(desc)))
		if stOut == 0 && stIn == 0 {
			negotiated = cand
			formatOK = true
			break
		}
		if stOut != 0 {
			lastStatus = stOut
		} else {
			lastStatus = stIn
		}
	}
	if !formatOK {
		return fmt.Errorf("%w: configure VPIO stream format OSStatus %d", ErrUnavailable, lastStatus)
	}

	// Configure maximum frames per slice so our preallocated capture buffer always fits.
	maxFrames := uint32(auMaxCaptureFrames)
	_ = appleVoiceLib.set(s.unit, auPropMaxFramesPerSlice, auScopeGlobal, 0, unsafe.Pointer(&maxFrames), 4)

	// Configure OS 3A (AEC/NS via bypass flag, AGC via dedicated property).
	req := s.cfg.requestedProcessing()
	bypass := uint32(0)
	if !req.EchoCancellation && !req.NoiseSuppression {
		bypass = 1
	}
	_ = appleVoiceLib.set(s.unit, auPropVoiceBypassProcessing, auScopeGlobal, 0, unsafe.Pointer(&bypass), 4)

	agc := uint32(0)
	if req.AutoGainControl {
		agc = 1
	}
	_ = appleVoiceLib.set(s.unit, auPropVoiceEnableAGC, auScopeGlobal, 0, unsafe.Pointer(&agc), 4)

	// Register output render callback and input capture callback.
	renderCB := auRenderCallback{fun: appleVoiceLib.renderCB, ctx: s.id}
	if st := appleVoiceLib.set(s.unit, auPropSetRenderCallback, auScopeInput, 0, unsafe.Pointer(&renderCB), uint32(unsafe.Sizeof(renderCB))); st != 0 {
		return fmt.Errorf("%w: set VPIO render callback OSStatus %d", ErrUnavailable, st)
	}
	inputCB := auRenderCallback{fun: appleVoiceLib.inputCB, ctx: s.id}
	if st := appleVoiceLib.set(s.unit, auPropSetInputCallback, auScopeGlobal, 1, unsafe.Pointer(&inputCB), uint32(unsafe.Sizeof(inputCB))); st != 0 {
		return fmt.Errorf("%w: set VPIO input callback OSStatus %d", ErrUnavailable, st)
	}

	if st := appleVoiceLib.init(s.unit); st != 0 {
		return fmt.Errorf("%w: AudioUnitInitialize OSStatus %d", ErrUnavailable, st)
	}

	// Query actual negotiated processing state after initialization.
	actualBypass := bypass
	sz := uint32(4)
	_ = appleVoiceLib.get(s.unit, auPropVoiceBypassProcessing, auScopeGlobal, 0, unsafe.Pointer(&actualBypass), &sz)

	actualAGC := agc
	sz = 4
	_ = appleVoiceLib.get(s.unit, auPropVoiceEnableAGC, auScopeGlobal, 0, unsafe.Pointer(&actualAGC), &sz)

	procActive := actualBypass == 0
	frameSize := frameSizeFor(negotiated.rate, s.cfg.FrameDuration)
	bufFrames := max(auMaxCaptureFrames, frameSize*2)
	s.captureBuf = make([]float32, bufFrames*negotiated.channels)
	s.chunker = newFrameChunker(frameSize, negotiated.channels)
	s.fmt = Format{
		SampleRate: negotiated.rate,
		Channels:   negotiated.channels,
		FrameSize:  frameSize,
		Processing: Processing{
			EchoCancellation: procActive,
			NoiseSuppression: procActive,
			AutoGainControl:  procActive && actualAGC != 0,
		},
		Backend: "apple-vpio",
	}
	s.stats.latencyNanos.Store(int64(time.Duration(frameSize) * time.Second / time.Duration(negotiated.rate)))
	return nil
}

func appleVoiceRenderCB(id uintptr, _ *uint32, _ *auTimestamp, _, frames uint32, output *auBufferList) int32 {
	s := appleVoiceStreams.lookup(id)
	if s == nil || output == nil || output.count == 0 || output.buffer.data == nil {
		return -50
	}
	ch := s.fmt.Channels
	samples := int(frames) * ch
	if samples > int(output.buffer.bytes)/4 {
		return -50
	}
	buf := unsafe.Slice(output.buffer.data, samples)
	if !s.running.Load() {
		clear(buf)
		return 0
	}
	renderInto(s.cfg.OnRender, buf, int(frames), ch, &s.stats)
	if s.fmt.SampleRate > 0 {
		s.stats.latencyNanos.Store(int64(time.Duration(frames) * time.Second / time.Duration(s.fmt.SampleRate)))
	}
	return 0
}

func appleVoiceInputCB(id uintptr, actionFlags *uint32, stamp *auTimestamp, busNumber, frames uint32, _ uintptr) int32 {
	s := appleVoiceStreams.lookup(id)
	if s == nil || !s.running.Load() || frames == 0 {
		return 0
	}
	ch := s.fmt.Channels
	need := int(frames) * ch
	if need > len(s.captureBuf) {
		s.stats.captureDrops.Add(int64(frames))
		return 0
	}
	var abl auBufferList
	abl.count = 1
	abl.buffer.channels = uint32(ch)
	abl.buffer.bytes = uint32(need * 4)
	abl.buffer.data = &s.captureBuf[0]
	if st := appleVoiceLib.render(s.unit, actionFlags, stamp, busNumber, frames, &abl); st != 0 {
		return st
	}
	muted := s.muted.Load()
	s.chunker.push(s.captureBuf[:need], func(block []float32) {
		deliverCapture(s.cfg.OnCapture, block, len(block)/ch, ch, muted, &s.stats)
	})
	return 0
}

func (s *appleVoiceSession) Start() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.closed {
		return ErrClosed
	}
	if s.active {
		return nil
	}
	if s.releaseSes == nil {
		rel, setRoute, err := holdAppleSession(s.cfg.FrameDuration, s.route)
		if err != nil {
			return fmt.Errorf("%w: %v", ErrUnavailable, err)
		}
		s.releaseSes, s.setRoute = rel, setRoute
	}
	s.chunker.reset()
	s.running.Store(true)
	if st := appleVoiceLib.start(s.unit); st != 0 {
		s.running.Store(false)
		s.releaseSessionLocked()
		return fmt.Errorf("%w: AudioOutputUnitStart OSStatus %d", ErrUnavailable, st)
	}
	s.active = true
	return nil
}

func (s *appleVoiceSession) Pause() {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.stopLocked()
	s.releaseSessionLocked()
}

func (s *appleVoiceSession) stopLocked() {
	if !s.active {
		return
	}
	s.running.Store(false)
	appleVoiceLib.stop(s.unit)
	appleVoiceLib.reset(s.unit, auScopeGlobal, 0)
	s.chunker.reset()
	s.active = false
}

func (s *appleVoiceSession) releaseSessionLocked() {
	if s.releaseSes != nil {
		s.releaseSes()
		s.releaseSes, s.setRoute = nil, nil
	}
}

func (s *appleVoiceSession) Close() {
	s.mu.Lock()
	if s.closed {
		s.mu.Unlock()
		return
	}
	s.closed = true
	s.stopLocked()
	s.releaseSessionLocked()
	unwatch := s.unwatch
	s.unwatch = nil
	unit := s.unit
	s.unit = 0
	s.mu.Unlock()

	if unwatch != nil {
		unwatch()
	}
	if unit != 0 {
		appleVoiceLib.uninit(unit)
		appleVoiceLib.dispose(unit)
	}
	appleVoiceStreams.unregister(s)
}

func (s *appleVoiceSession) Format() Format { return s.fmt }

func (s *appleVoiceSession) SetMuted(muted bool) {
	s.muted.Store(muted)
	s.mu.Lock()
	defer s.mu.Unlock()
	if !s.closed && s.unit != 0 {
		var flag uint32
		if muted {
			flag = 1
		}
		_ = appleVoiceLib.set(s.unit, auPropVoiceMuteOutput, auScopeGlobal, 0, unsafe.Pointer(&flag), 4)
	}
}

func (s *appleVoiceSession) Muted() bool { return s.muted.Load() }

func (s *appleVoiceSession) SetOutputRoute(route OutputRoute) error {
	s.mu.Lock()
	if s.closed {
		s.mu.Unlock()
		return ErrClosed
	}
	if appleRouteUnsupported() {
		s.mu.Unlock()
		return ErrRouteUnsupported
	}
	s.route = route
	setRoute := s.setRoute
	s.mu.Unlock()
	if setRoute == nil {
		// Start gives the session the route.
		return nil
	}
	return setRoute(route)
}

func (s *appleVoiceSession) Stats() Stats { return s.stats.snapshot() }

func (s *appleVoiceSession) interrupt(err error) {
	s.mu.Lock()
	wasActive := s.active
	s.stopLocked()
	s.releaseSessionLocked()
	s.mu.Unlock()
	if wasActive && s.onInterrupt != nil {
		s.onInterrupt(err)
	}
}

func (s *appleVoiceSession) notifyRouteChange(change driver.AudioRouteChange) {
	if s.onRouteChange != nil {
		s.onRouteChange(change)
	}
}
