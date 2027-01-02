//go:build linux && !android

package linux

import (
	"cmp"
	"context"
	"encoding/binary"
	"fmt"
	"math"
	"runtime"
	"slices"
	"sync"
	"sync/atomic"
	"time"
	"unsafe"

	"github.com/ebitengine/purego"
	"github.com/nsgo-dev/nsgo/internal/driver"
	"github.com/nsgo-dev/nsgo/internal/logging"
	"github.com/nsgo-dev/nsgo/internal/platform/mp3tag"
)

const (
	soundRate               = 48000
	soundFrameBytes         = 2 * 4
	soundCaps               = "audio/x-raw,format=F32LE,layout=interleaved,channels=2,rate=48000"
	gstStateNull            = 1
	gstStatePaused          = 3
	gstStatePlaying         = 4
	gstMessageError         = 1 << 1
	gstClockLost            = 1 << 10
	gstLatency              = 1 << 19
	gstMessageAsyncDone     = 1 << 21
	gstMessageExtended      = 1 << 31
	gstMessageDeviceAdded   = gstMessageExtended + 1
	gstMessageDeviceRemoved = gstMessageExtended + 2
	gstMessageDeviceChanged = gstMessageExtended + 7
	// GStreamer 1.28 starts a device monitor in the background and sends this once it is done.
	gstMessageDeviceMonitorStarted = gstMessageExtended + 9
	// GST_CLOCK_TIME_NONE waits without a limit.
	gstClockTimeNone = 1<<64 - 1
	// GST_BUFFER_FLAG_GAP is GST_MINI_OBJECT_FLAG_LAST << 7, which is (1 << 4) << 7 (gstbuffer.h).
	gstBufferFlagGap = 1 << 11
)

var (
	gstInitCheck              func(uintptr, uintptr, *uintptr) int32
	gstParseLaunch            func(*byte, *uintptr) uintptr
	gstParseBin               func(*byte, int32, *uintptr) uintptr
	gstObjectUnref            func(uintptr)
	gstMiniObjectUnref        func(uintptr)
	gstElementFactoryFind     func(*byte) uintptr
	gstElementSetState        func(uintptr, int32) int32
	gstElementGetState        func(uintptr, *int32, *int32, uint64) int32
	gstElementRunningTime     func(uintptr) uint64
	gstElementSyncState       func(uintptr) int32
	gstElementGetBus          func(uintptr) uintptr
	gstElementGetStaticPad    func(uintptr, *byte) uintptr
	gstElementGetRequestPad   func(uintptr, *byte) uintptr
	gstElementReleasePad      func(uintptr, uintptr)
	gstPadLink                func(uintptr, uintptr) int32
	gstPadUnlink              func(uintptr, uintptr) int32
	gstPadSetOffset           func(uintptr, int64)
	gstPadAddProbe            func(uintptr, uint32, uintptr, uintptr, uintptr) uintptr
	gstBinGetByName           func(uintptr, *byte) uintptr
	gstBinAdd                 func(uintptr, uintptr) int32
	gstBinRemove              func(uintptr, uintptr) int32
	gstBinRecalculateLatency  func(uintptr) int32
	gstBusPopFiltered         func(uintptr, uint32) uintptr
	gstBusTimedPopFiltered    func(uintptr, uint64, uint32) uintptr
	gstMessageParseError      func(uintptr, *uintptr, uintptr)
	gstBufferNewAllocate      func(uintptr, uintptr, uintptr) uintptr
	gstBufferFill             func(uintptr, uintptr, unsafe.Pointer, uintptr) uintptr
	gstBufferGetSize          func(uintptr) uintptr
	gstBufferExtract          func(uintptr, uintptr, unsafe.Pointer, uintptr) uintptr
	gstBufferAppend           func(uintptr, uintptr) uintptr
	gstMiniObjectMakeWritable func(uintptr) uintptr
	gstSampleGetBuffer        func(uintptr) uintptr
	gstBufferGetFlags         func(uintptr) uint32
	gstSampleGetCaps          func(uintptr) uintptr
	gstCapsGetStructure       func(uintptr, uint32) uintptr
	gstStructureGetInt        func(uintptr, *byte, *int32) int32
	gstAppSrcPushBuffer       func(uintptr, uintptr) int32
	gstAppSrcEndOfStream      func(uintptr) int32
	gstAppSinkTryPullSample   func(uintptr, uint64) uintptr
	gstAppSinkTryPullPreroll  func(uintptr, uint64) uintptr
	gstAppSinkIsEOS           func(uintptr) int32
	gstQueryNewLatency        func() uintptr
	gstElementQuery           func(uintptr, uintptr) int32
	gstQueryParseLatency      func(uintptr, *int32, *uint64, *uint64)
	gstElementQueryPosition   func(uintptr, int32, *int64) int32
	gstQueryNewSeeking        func(int32) uintptr
	gstQueryParseSeeking      func(uintptr, *int32, *int32, *int64, *int64)
	gstCapsFromString         func(*byte) uintptr
	gObjectSetPtr             func(uintptr, *byte, uintptr, uintptr)
	gObjectTypeName           func(uintptr) uintptr
	gstDeviceMonitorNew       func() uintptr
	gstDeviceMonitorAddFilter func(uintptr, *byte, uintptr) uint32
	gstDeviceMonitorGetBus    func(uintptr) uintptr
	gstDeviceMonitorStart     func(uintptr) int32
	gstDeviceMonitorStop      func(uintptr)
	gstDeviceMonitorAsync     bool // gst_device_monitor_start returns before the monitor has started
	gstBusAddWatch            func(uintptr, uintptr, uintptr) uint32
	gstErrorFree              func(uintptr)
)

// loadSound initializes GStreamer once, without starting any output.
var (
	loadSoundOnce sync.Once
	loadSoundVal  bool
)

func loadSound() bool {
	loadSoundOnce.Do(func() {
		loadSoundVal = func() bool {
			gst, err := purego.Dlopen("libgstreamer-1.0.so.0", purego.RTLD_NOW|purego.RTLD_LOCAL)
			if err != nil {
				return false
			}
			app, err := purego.Dlopen("libgstapp-1.0.so.0", purego.RTLD_NOW|purego.RTLD_LOCAL)
			if err != nil {
				purego.Dlclose(gst)
				return false
			}
			// A video frame decodes without a window, before the backend has opened GLib and GObject.
			glib, err := purego.Dlopen("libglib-2.0.so.0", purego.RTLD_NOW|purego.RTLD_GLOBAL)
			if err != nil {
				purego.Dlclose(app)
				purego.Dlclose(gst)
				return false
			}
			gobject, err := purego.Dlopen("libgobject-2.0.so.0", purego.RTLD_NOW|purego.RTLD_GLOBAL)
			if err != nil {
				purego.Dlclose(app)
				purego.Dlclose(gst)
				return false
			}
			purego.RegisterLibFunc(&gstErrorFree, glib, "g_error_free")
			bind := func(fn any, name string) { purego.RegisterLibFunc(fn, gst, name) }
			bind(&gstInitCheck, "gst_init_check")
			bind(&gstParseLaunch, "gst_parse_launch")
			bind(&gstParseBin, "gst_parse_bin_from_description")
			bind(&gstObjectUnref, "gst_object_unref")
			bind(&gstMiniObjectUnref, "gst_mini_object_unref")
			bind(&gstElementFactoryFind, "gst_element_factory_find")
			bind(&gstElementSetState, "gst_element_set_state")
			bind(&gstElementGetState, "gst_element_get_state")
			bind(&gstElementRunningTime, "gst_element_get_current_running_time")
			bind(&gstElementSyncState, "gst_element_sync_state_with_parent")
			bind(&gstElementGetBus, "gst_element_get_bus")
			bind(&gstElementGetStaticPad, "gst_element_get_static_pad")
			bind(&gstElementGetRequestPad, "gst_element_get_request_pad")
			bind(&gstElementReleasePad, "gst_element_release_request_pad")
			bind(&gstPadLink, "gst_pad_link")
			bind(&gstPadUnlink, "gst_pad_unlink")
			bind(&gstPadSetOffset, "gst_pad_set_offset")
			bind(&gstPadAddProbe, "gst_pad_add_probe")
			bind(&gstBinGetByName, "gst_bin_get_by_name")
			bind(&gstBinAdd, "gst_bin_add")
			bind(&gstBinRemove, "gst_bin_remove")
			bind(&gstBinRecalculateLatency, "gst_bin_recalculate_latency")
			bind(&gstBusPopFiltered, "gst_bus_pop_filtered")
			bind(&gstBusTimedPopFiltered, "gst_bus_timed_pop_filtered")
			bind(&gstMessageParseError, "gst_message_parse_error")
			bind(&gstBufferNewAllocate, "gst_buffer_new_allocate")
			bind(&gstBufferFill, "gst_buffer_fill")
			bind(&gstBufferGetSize, "gst_buffer_get_size")
			bind(&gstBufferExtract, "gst_buffer_extract")
			bind(&gstBufferAppend, "gst_buffer_append")
			bind(&gstMiniObjectMakeWritable, "gst_mini_object_make_writable")
			bind(&gstSampleGetBuffer, "gst_sample_get_buffer")
			bind(&gstBufferGetFlags, "gst_buffer_get_flags")
			bind(&gstSampleGetCaps, "gst_sample_get_caps")
			bind(&gstCapsGetStructure, "gst_caps_get_structure")
			bind(&gstStructureGetInt, "gst_structure_get_int")
			bind(&gstQueryNewLatency, "gst_query_new_latency")
			bind(&gstElementQuery, "gst_element_query")
			bind(&gstQueryParseLatency, "gst_query_parse_latency")
			bind(&gstElementSeekSimple, "gst_element_seek_simple")
			bind(&gstElementQueryDuration, "gst_element_query_duration")
			bind(&gstElementQueryPosition, "gst_element_query_position")
			bind(&gstQueryNewSeeking, "gst_query_new_seeking")
			bind(&gstQueryParseSeeking, "gst_query_parse_seeking")
			bind(&gstCapsFromString, "gst_caps_from_string")
			tryBind := func(fn any, name string) bool {
				sym, err := purego.Dlsym(gst, name)
				if err != nil || sym == 0 {
					return false
				}
				purego.RegisterLibFunc(fn, gst, name)
				return true
			}
			if !(tryBind(&gstDeviceMonitorNew, "gst_device_monitor_new") &&
				tryBind(&gstDeviceMonitorAddFilter, "gst_device_monitor_add_filter") &&
				tryBind(&gstDeviceMonitorGetBus, "gst_device_monitor_get_bus") &&
				tryBind(&gstDeviceMonitorStart, "gst_device_monitor_start") &&
				tryBind(&gstDeviceMonitorStop, "gst_device_monitor_stop") &&
				tryBind(&gstBusAddWatch, "gst_bus_add_watch")) {
				gstDeviceMonitorNew = nil
			}
			started, err := purego.Dlsym(gst, "gst_message_new_device_monitor_started")
			gstDeviceMonitorAsync = err == nil && started != 0
			purego.RegisterLibFunc(&gstAppSrcPushBuffer, app, "gst_app_src_push_buffer")
			purego.RegisterLibFunc(&gstAppSrcEndOfStream, app, "gst_app_src_end_of_stream")
			purego.RegisterLibFunc(&gstAppSinkTryPullSample, app, "gst_app_sink_try_pull_sample")
			purego.RegisterLibFunc(&gstAppSinkTryPullPreroll, app, "gst_app_sink_try_pull_preroll")
			purego.RegisterLibFunc(&gstAppSinkIsEOS, app, "gst_app_sink_is_eos")
			purego.RegisterLibFunc(&gObjectSetProperty, gobject, "g_object_set_property")
			purego.RegisterLibFunc(&gObjectSetPtr, gobject, "g_object_set")
			purego.RegisterLibFunc(&gObjectTypeName, gobject, "g_type_name_from_instance")
			var gerr uintptr
			ok := gstInitCheck(0, 0, &gerr) != 0
			if gerr != 0 {
				gstErrorFree(gerr)
			}
			return ok
		}()
	})
	return loadSoundVal
}

func soundError(gerr uintptr) string {
	if gerr == 0 {
		return ""
	}
	defer gstErrorFree(gerr)
	return mediaError(goString((*gError)(cPointer(gerr)).message))
}

func soundPipeline(description string) (uintptr, string) {
	if !loadSound() {
		return 0, "GStreamer is unavailable"
	}
	var gerr uintptr
	pipeline := gstParseLaunch(cstr(description), &gerr)
	if gerr != 0 {
		if pipeline != 0 {
			gstObjectUnref(pipeline)
		}
		return 0, soundError(gerr)
	}
	if pipeline == 0 {
		return 0, "GStreamer did not make the audio pipeline"
	}
	return pipeline, ""
}

func soundBusError(bus uintptr) string {
	message := gstBusPopFiltered(bus, gstMessageError)
	if message == 0 {
		return ""
	}
	defer gstMiniObjectUnref(message)
	return gstErrorText(message)
}

func gstErrorText(message uintptr) string {
	var gerr uintptr
	gstMessageParseError(message, &gerr, 0)
	return soundError(gerr)
}

// gstSoundBuffer is the timing prefix of GstBuffer. The public ABI has a
// GstMiniObject (64 bytes on NSGo's Linux targets) and a pool pointer first.
type gstSoundBuffer struct {
	_                  [72]byte
	pts, dts, duration uint64
}

type gstMessageHeader struct {
	_         [64]byte
	kind      uint32
	timestamp uint64
	src       uintptr
}

// pushSound copies b into a native buffer that appsrc takes ownership of.
// A duration of zero leaves encoded bytes unstamped for the decoder.
func pushSound(src uintptr, b []byte, start uint64, duration time.Duration) bool {
	return pushSoundBuffer(src, b, start, duration) && gstAppSrcEndOfStream(src) == 0
}

// pushSoundBuffer queues b on src, stamped from start for duration when duration is not 0, and leaves the stream open.
func pushSoundBuffer(src uintptr, b []byte, start uint64, duration time.Duration) bool {
	size := uintptr(len(b))
	buffer := gstBufferNewAllocate(0, size, 0)
	if buffer == 0 {
		return false
	}
	if duration > 0 {
		timing := (*gstSoundBuffer)(cPointer(buffer))
		timing.pts = start
		timing.duration = uint64(duration)
	}
	if gstBufferFill(buffer, 0, unsafe.Pointer(&b[0]), size) != size {
		gstMiniObjectUnref(buffer)
		return false
	}
	return gstAppSrcPushBuffer(src, buffer) == 0
}

// decodeSound uses a temporary pipeline on a worker, retaining at most limit of the decoded stereo PCM. The app's mixer sees only decoded bytes. A sound whose PCM within limit would exceed maxDecoded bytes reports large and keeps none.
func decodeSound(ctx context.Context, b []byte, limit time.Duration, maxDecoded int64) (pcm []byte, cut, large bool, message string) {
	if len(b) == 0 {
		return nil, false, false, "the source has no audio bytes"
	}
	b = mp3tag.Bytes(b)
	desc := "appsrc name=encoded format=bytes ! decodebin ! audio/x-raw ! audioconvert ! audioresample ! " +
		soundCaps + " ! appsink name=decoded sync=false max-buffers=4"
	pipeline, message := soundPipeline(desc)
	if pipeline == 0 {
		return nil, false, false, message
	}
	defer gstObjectUnref(pipeline)
	defer gstElementSetState(pipeline, gstStateNull)
	src, sink := gstBinGetByName(pipeline, cstr("encoded")), gstBinGetByName(pipeline, cstr("decoded"))
	defer gstObjectUnref(src)
	defer gstObjectUnref(sink)
	bus := gstElementGetBus(pipeline)
	defer gstObjectUnref(bus)
	if !pushSound(src, b, 0, 0) || gstElementSetState(pipeline, gstStatePlaying) == 0 {
		return nil, false, false, "GStreamer could not start decoding the sound"
	}
	maxBytes := int(math.Ceil(limit.Seconds()*soundRate)) * soundFrameBytes
	deadline := time.Now().Add(soundDecodeDeadline)
	for ctx.Err() == nil && time.Now().Before(deadline) {
		sample := gstAppSinkTryPullSample(sink, uint64(50*time.Millisecond))
		if sample != 0 {
			var size int
			if buffer := gstSampleGetBuffer(sample); buffer != 0 {
				size = int(gstBufferGetSize(buffer))
				n := min(size, maxBytes-len(pcm))
				if int64(len(pcm))+int64(n) > maxDecoded {
					gstMiniObjectUnref(sample)
					return nil, false, true, ""
				}
				if n > 0 {
					start := len(pcm)
					pcm = slices.Grow(pcm, n)[:start+n]
					gstBufferExtract(buffer, 0, unsafe.Pointer(&pcm[start]), uintptr(n))
				}
				cut = n < size
			}
			gstMiniObjectUnref(sample)
			if cut {
				return pcm, true, false, ""
			}
			continue
		}
		if message := soundBusError(bus); message != "" {
			return nil, false, false, message
		}
		if gstAppSinkIsEOS(sink) != 0 {
			if len(pcm) == 0 {
				return nil, false, false, "the source has no decodable audio"
			}
			return pcm, false, false, ""
		}
	}
	return nil, false, false, soundDecodeTimeout
}

// soundDecodeTimeout is decodeSound's message for a sound that did not decode within soundDecodeDeadline.
const soundDecodeTimeout = "the sound did not decode in time"

// soundDecodeDeadline is how long decodeSound decodes before it gives up.
var soundDecodeDeadline = 10 * time.Second

func soundDuration(pcm []byte) time.Duration {
	return time.Duration(len(pcm)/soundFrameBytes) * time.Second / soundRate
}

type soundVoice struct {
	play           soundPlayback
	bin, src, pad  uintptr
	started, until time.Time
	// A looping voice keeps its appsrc and pushes copies of play.pcm, counted in copies, from started on; it never ends on its own.
	appsrc    uintptr
	inputRate int
	copies    int64
	// paused holds the voice suspended with its GStreamer bin removed until resumed; remainingDelay preserves a future StartAt paused before onset.
	paused         bool
	remainingDelay time.Duration
}

type soundPlayback struct {
	id, playback      uint32
	pcm               []byte
	volume, rate, pan float32
	// startAt is the Go clock time the voice should start at; zero, or a time sooner than the mixer can reach, starts it at the next mixer block.
	startAt time.Time
	loop    bool
	// loopFrom and loopTo are the frames of pcm a looping playback repeats, after a first copy from skip to loopTo.
	loopFrom, loopTo int
	// skip is how many frames of pcm the first copy of a looping playback leaves out, so that a rate change or resume continues the loop where it was.
	skip int
	// limit is the engine's playback limit, driver.MaxSoundVoices when 0.
	limit          int
	restricted     bool
	paused         bool
	remainingDelay time.Duration
	// fade is how many frames of pcm the playback's FadeIn ramps over, and faded how many of its frames played before pcm, by an earlier voice that a pause or a rate or pan change replaced.
	fade, faded int
}

// fadedPCM is pcm, the frames of the playback from frame from of its voice on, with the part of the playback's fade-in they hold applied to a copy, or pcm itself when they lie past it.
func (p soundPlayback) fadedPCM(pcm []byte, from int) []byte {
	at := p.faded + from
	if at >= p.fade {
		return pcm
	}
	out := slices.Clone(pcm)
	for i := 0; at+i < p.fade && (i+1)*soundFrameBytes <= len(out); i++ {
		gain := float32(at+i) / float32(p.fade)
		for c := range soundFrameBytes / 4 {
			j := i*soundFrameBytes + c*4
			binary.LittleEndian.PutUint32(out[j:], math.Float32bits(math.Float32frombits(binary.LittleEndian.Uint32(out[j:]))*gain))
		}
	}
	return out
}

// soundLoopAhead is how much of a looping voice stays queued past now.
const soundLoopAhead = 500 * time.Millisecond

// copyFrames is how many frames a looping voice plays through the end of copy n of its sound. The first copy runs from play.skip to play.loopTo, and each after it from play.loopFrom to play.loopTo.
func (v *soundVoice) copyFrames(n int64) int64 {
	if n <= 0 {
		return 0
	}
	return int64(v.play.loopTo-v.play.skip) + (n-1)*int64(v.play.loopTo-v.play.loopFrom)
}

// copyEnd is where copy n of a looping voice's sound ends, counted in its input frames so that copies stay sample-contiguous.
func (v *soundVoice) copyEnd(n int64) time.Duration {
	return time.Duration(v.copyFrames(n) * int64(time.Second) / int64(v.inputRate))
}

// fill queues copies of a looping voice's sound until soundLoopAhead past now is queued.
func (v *soundVoice) fill(now time.Time) bool {
	for v.copyEnd(v.copies) < now.Sub(v.started)+soundLoopAhead {
		start, from := v.copyEnd(v.copies), v.play.loopFrom
		if v.copies == 0 {
			from = v.play.skip
		}
		// The voice played copyFrames(copies) of the playback's frames before this copy, so its fade-in goes on from there.
		pcm := v.play.fadedPCM(v.play.pcm[from*soundFrameBytes:v.play.loopTo*soundFrameBytes], int(v.copyFrames(v.copies)))
		if !pushSoundBuffer(v.appsrc, pcm, uint64(start), v.copyEnd(v.copies+1)-start) {
			return false
		}
		v.copies++
	}
	return true
}

// looped is where a looping playback is in pcm once it played frames from skip: on to loopTo, then around loopFrom to loopTo.
func (p soundPlayback) looped(frames int) int {
	return int(driver.AudioLoopAt(float64(p.skip+frames), float64(p.loopFrom), float64(p.loopTo)))
}

// feedOnThread keeps every playing looping voice queued ahead of its playback.
func (m *soundMixer) feedOnThread(now time.Time) {
	for i := range m.voices {
		if m.voices[i].play.loop && !m.voices[i].paused {
			m.voices[i].fill(now)
		}
	}
}

func (p soundPlayback) voices() int { return max(1, cmp.Or(p.limit, driver.MaxSoundVoices)) }

// soundStuckTimeout is how long a single GStreamer operation on the mixer's
// thread may block before the mixer is marked broken and replaced on the next
// play rather than stalling the UI or queueing behind a hung PipeWire call.
const soundStuckTimeout = 2 * time.Second

// mixerBusy tracks when the mixer's thread entered its current GStreamer call,
// if any, so callers on the GTK thread can detect a hung audio server without
// taking a lock or waiting.
type mixerBusy struct {
	since time.Time
	// at is milliseconds since since, plus 1; 0 while idle.
	at atomic.Int64
}

func (b *mixerBusy) enter() {
	b.at.Store(time.Since(b.since).Milliseconds() + 1)
}

func (b *mixerBusy) leave() {
	b.at.Store(0)
}

func (b *mixerBusy) running() time.Duration {
	at := b.at.Load()
	if at == 0 {
		return 0
	}
	elapsed := time.Since(b.since)
	start := time.Duration(at-1) * time.Millisecond
	if elapsed <= start {
		return 0
	}
	return elapsed - start
}

// soundMixer keeps one live GStreamer pipeline per engine on its own dedicated
// OS thread. Pipeline startup, voice add/remove, feeding, bus checks, latency
// queries, and teardown all run on that thread so a slow or hung PipeWire
// server never stalls GTK's main loop.
type soundMixer struct {
	// GStreamer pipeline state owned exclusively by the mixer's OS thread once
	// run starts (pipeline itself is read-only until teardown).
	pipeline, mixer, bus, monoFilter uintptr
	mono                             bool
	voices                           []soundVoice
	pending                          []soundPlayback
	// tracks are the voices of players' decoded tracks, which the voice limit does not count.
	tracks []*trackVoice
	// knownLatency is the last live latency the pipeline answered.
	knownLatency time.Duration
	ended        func(uint32, uint32)

	// Command queue and lifecycle shared between the GTK thread and the mixer's OS thread.
	mu           sync.Mutex
	queue        []func()
	closed       bool
	wake         chan struct{}
	done         chan struct{}
	busy         mixerBusy
	stuckTimeout time.Duration
	broken       atomic.Bool
	errMu        sync.Mutex
	errMsg       string

	// Atomic snapshots updated by the mixer thread so the GTK thread never calls GStreamer.
	isPlaying   atomic.Bool
	latencyNs   atomic.Int64
	activeCount atomic.Int32
	queuedCount atomic.Int32
	clockMu     sync.Mutex
	clockRun    uint64
	clockAt     time.Time
}

func monoCapsString(mono bool) string {
	if mono {
		return "audio/x-raw,channels=1"
	}
	return "audio/x-raw,channels=2"
}

// monoFilterDesc is the part of a pipeline that setCapsFilterMono switches between one channel and two. The filter still takes the channels from before the switch until the converter ahead of it follows: with the default mode, a switch while the pipeline starts or while a buffer is on its way ends the pipeline with "The stream is in the wrong format".
func monoFilterDesc(mono bool) string {
	return "audioconvert ! capsfilter name=mono caps-change-mode=delayed caps=\"" + monoCapsString(mono) + "\" ! audioconvert"
}

func setCapsFilterMono(filter uintptr, mono bool) {
	if filter == 0 || gstCapsFromString == nil {
		return
	}
	caps := gstCapsFromString(cstr(monoCapsString(mono)))
	if caps == 0 {
		return
	}
	gObjectSetPtr(filter, cstr("caps"), caps, 0)
	gstMiniObjectUnref(caps)
}

// newSoundMixer opens a mixer that plays to the output device, or to the default one with "".
func newSoundMixer(device string, ended func(uint32, uint32)) *soundMixer {
	if device != "" {
		return soundMixerToWithEnded(deviceSink(device), ended)
	}
	var output string
	for _, name := range []string{"autoaudiosink", "pipewiresink", "pulsesink", "alsasink"} {
		if factory := gstElementFactoryFind(cstr(name)); factory != 0 {
			gstObjectUnref(factory)
			output = name
			break
		}
	}
	if output == "" {
		return nil
	}
	return soundMixerToWithEnded(output, ended)
}

// soundMixerTo builds the mixer's pipeline into output and starts its worker
// thread. Its silence is a sine of no frequency, zeros, rather than the
// `silence` wave: that one's buffers are gaps, which an audio sink drops
// rather than writes, so it loses its place in the output and cuts the first
// milliseconds of the next play.
func soundMixerTo(output string) *soundMixer {
	return soundMixerToWithEnded(output, nil)
}

// soundMixerDesc describes the mixer's pipeline, which plays the silence of source until voices join it.
//
// Do not set audiomixer's ignore-inactive-pads: with it a timeout before the source's first buffer, which a busy machine can bring, finds no pad it counts, so the mixer ends its stream and the app stays silent from its first sound on, with no error. force-live avoids that too but starts the timeouts before the latency is known, which puts gaps in the first silence. Without either, a pad that has no buffer yet is waited for until the block's deadline, as every pad of a live mixer is.
func soundMixerDesc(source, output string) string {
	return source + " ! " + soundCaps +
		" ! audiomixer name=mixer ! " + monoFilterDesc(false) + " ! " +
		soundCaps + " ! audioconvert ! audioresample ! " + output
}

func soundMixerToWithEnded(output string, ended func(uint32, uint32)) *soundMixer {
	pipeline, message := soundPipeline(soundMixerDesc("audiotestsrc is-live=true wave=sine freq=0 samplesperbuffer=480", output))
	if pipeline == 0 {
		logging.Errorf("nsgo: sound output: %v", message)
		return nil
	}
	m := &soundMixer{
		pipeline:     pipeline,
		mixer:        gstBinGetByName(pipeline, cstr("mixer")),
		bus:          gstElementGetBus(pipeline),
		monoFilter:   gstBinGetByName(pipeline, cstr("mono")),
		ended:        ended,
		wake:         make(chan struct{}, 1),
		done:         make(chan struct{}),
		busy:         mixerBusy{since: time.Now()},
		stuckTimeout: soundStuckTimeout,
		clockRun:     math.MaxUint64,
	}
	go m.run()
	return m
}

// run owns the mixer's GStreamer pipeline on a dedicated OS thread until the
// mixer is closed or its output fails.
func (m *soundMixer) run() {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	defer close(m.done)

	m.busy.enter()
	started := gstElementSetState(m.pipeline, gstStatePlaying) != 0
	m.busy.leave()
	if !started {
		m.fail("GStreamer could not start the audio output")
		m.teardown()
		return
	}
	if m.isClosed() {
		m.teardown()
		return
	}

	m.busy.enter()
	m.tickOnThread(time.Now())
	m.busy.leave()

	ticker := time.NewTicker(16 * time.Millisecond)
	defer ticker.Stop()
	ticking := true

	for {
		wantTick := !m.isPlaying.Load() || len(m.voices) > 0 || len(m.pending) > 0 || len(m.tracks) > 0
		if wantTick && !ticking {
			ticker.Reset(16 * time.Millisecond)
			ticking = true
		} else if !wantTick && ticking {
			ticker.Stop()
			ticking = false
		}

		var tickC <-chan time.Time
		if ticking {
			tickC = ticker.C
		}

		select {
		case <-m.wake:
			if !m.drainCommands() {
				m.teardown()
				return
			}
			if m.broken.Load() {
				m.teardown()
				return
			}
		case now := <-tickC:
			m.busy.enter()
			m.tickOnThread(now)
			m.busy.leave()
			if m.broken.Load() || m.isClosed() {
				m.teardown()
				return
			}
		}
	}
}

func (m *soundMixer) isClosed() bool {
	if m == nil {
		return true
	}
	m.mu.Lock()
	closed := m.closed
	m.mu.Unlock()
	return closed
}

// drainCommands executes all currently queued commands on the mixer's thread,
// returning false once the mixer has been closed.
func (m *soundMixer) drainCommands() bool {
	for {
		m.mu.Lock()
		if m.closed {
			m.queue = nil
			m.queuedCount.Store(0)
			m.mu.Unlock()
			return false
		}
		if len(m.queue) == 0 {
			m.mu.Unlock()
			return true
		}
		fn := m.queue[0]
		m.queue[0] = nil
		m.queue = m.queue[1:]
		if len(m.queue) == 0 {
			m.queue = m.queue[:0]
		}
		m.mu.Unlock()

		m.busy.enter()
		fn()
		m.updateSnapshotsOnThread()
		m.busy.leave()
		m.queuedCount.Add(-1)
		if m.broken.Load() {
			return false
		}
	}
}

// send enqueues fn onto the mixer's OS thread without ever blocking the caller.
func (m *soundMixer) send(fn func()) bool {
	if m == nil || m.isBroken() {
		return false
	}
	m.mu.Lock()
	if m.closed {
		m.mu.Unlock()
		return false
	}
	m.queue = append(m.queue, fn)
	m.queuedCount.Add(1)
	m.mu.Unlock()
	select {
	case m.wake <- struct{}{}:
	default:
	}
	return true
}

// sync waits for all previously queued commands to finish on the mixer's thread.
// Only tests call sync; production callers on the GTK thread never wait.
func (m *soundMixer) sync() {
	if m == nil || m.isBroken() {
		return
	}
	done := make(chan struct{})
	if !m.send(func() { close(done) }) {
		return
	}
	select {
	case <-done:
	case <-m.done:
	}
}

// voicesSnapshot returns a copy of the mixer's current voices from its thread.
// Only tests call voicesSnapshot.
func (m *soundMixer) voicesSnapshot() []soundVoice {
	if m == nil || m.isBroken() {
		return nil
	}
	ch := make(chan []soundVoice, 1)
	if !m.send(func() { ch <- slices.Clone(m.voices) }) {
		return nil
	}
	select {
	case v := <-ch:
		return v
	case <-m.done:
		return nil
	}
}

func (m *soundMixer) fail(message string) {
	m.errMu.Lock()
	if m.errMsg == "" {
		m.errMsg = message
	}
	m.errMu.Unlock()
	m.broken.Store(true)
}

func (m *soundMixer) errorMessage() string {
	m.errMu.Lock()
	msg := m.errMsg
	m.errMu.Unlock()
	return msg
}

// isBroken reports whether the mixer's output failed or its thread has been
// stuck inside a GStreamer call longer than stuckTimeout. Never blocks.
func (m *soundMixer) isBroken() bool {
	if m == nil {
		return true
	}
	timeout := m.stuckTimeout
	if timeout <= 0 {
		timeout = soundStuckTimeout
	}
	if m.busy.running() > timeout {
		if !m.broken.Swap(true) {
			m.errMu.Lock()
			if m.errMsg == "" {
				m.errMsg = "the sound output stopped responding"
			}
			m.errMu.Unlock()
			logging.Errorf("nsgo: sound output stopped responding")
		}
		return true
	}
	return m.broken.Load()
}

// hasWork reports whether the mixer has active voices, pending starts, tracks,
// or queued commands. Never blocks.
func (m *soundMixer) hasWork() bool {
	if m == nil || m.isBroken() {
		return false
	}
	return m.activeCount.Load() > 0 || m.queuedCount.Load() > 0
}

func (m *soundMixer) updateSnapshotsOnThread() {
	if !m.isPlaying.Load() && m.playingOnThread() {
		m.isPlaying.Store(true)
	}
	if m.isPlaying.Load() {
		if m.knownLatency == 0 {
			if d := m.queryLatencyOnThread(); d > 0 {
				m.knownLatency = d
				m.latencyNs.Store(int64(d))
			}
		}
		if running := gstElementRunningTime(m.pipeline); running != math.MaxUint64 {
			at := time.Now()
			m.clockMu.Lock()
			m.clockRun = running
			m.clockAt = at
			m.clockMu.Unlock()
		}
	}
	m.activeCount.Store(int32(len(m.voices) + len(m.pending) + len(m.tracks)))
}

func (m *soundMixer) clockSample() (uint64, time.Time) {
	m.clockMu.Lock()
	r, at := m.clockRun, m.clockAt
	m.clockMu.Unlock()
	return r, at
}

func (m *soundMixer) tickOnThread(now time.Time) {
	if msg := m.checkOutputOnThread(); msg != "" {
		m.fail(msg)
		return
	}
	m.sweepOnThread(now, 0)
	m.startPendingOnThread()
	m.feedOnThread(now)
	m.updateSnapshotsOnThread()
}

func (m *soundMixer) setEnded(fn func(uint32, uint32)) {
	m.send(func() { m.ended = fn })
}

func (m *soundMixer) setMono(on bool) {
	m.send(func() { m.setMonoOnThread(on) })
}

func (m *soundMixer) setMonoOnThread(on bool) {
	if m.mono == on {
		return
	}
	m.mono = on
	setCapsFilterMono(m.monoFilter, on)
	for i, v := range slices.Backward(m.voices) {
		if !v.paused && v.play.pan != 0 {
			m.reconnectVoice(i, v.play.rate)
		}
	}
}

func (m *soundMixer) play(play soundPlayback) {
	if !m.send(func() { m.playOnThread(play) }) {
		if play.playback != 0 && m.ended != nil {
			m.ended(play.id, play.playback)
		}
	}
}

func (m *soundMixer) playOnThread(play soundPlayback) {
	// A loop with no region in its pcm repeats all of it.
	if total := len(play.pcm) / soundFrameBytes; play.loopTo <= play.loopFrom || play.loopTo > total {
		play.loopFrom, play.loopTo = 0, total
	}
	for len(m.pending) >= play.voices() {
		evict := max(slices.IndexFunc(m.pending, func(p soundPlayback) bool { return !p.paused }), 0)
		m.endPlayback(m.pending[evict])
		m.pending = slices.Delete(m.pending, evict, evict+1)
	}
	m.pending = append(m.pending, play)
	m.startPendingOnThread()
}

// playing reports whether the output pipeline reached PLAYING, which starts its
// clock and configures its latency. Never blocks.
func (m *soundMixer) playing() bool {
	return m != nil && !m.isBroken() && m.isPlaying.Load()
}

func (m *soundMixer) playingOnThread() bool {
	var state int32
	gstElementGetState(m.pipeline, &state, nil, 0)
	return state == gstStatePlaying
}

// latency is the pipeline's live latency: how long after a voice's running time
// its first sample reaches the output device. Zero when GStreamer has not
// reported one. Never blocks.
func (m *soundMixer) latency() time.Duration {
	if m == nil {
		return 0
	}
	return time.Duration(m.latencyNs.Load())
}

func (m *soundMixer) queryLatencyOnThread() time.Duration {
	query := gstQueryNewLatency()
	if query == 0 {
		return 0
	}
	defer gstMiniObjectUnref(query)
	var live int32
	var least, most uint64
	if gstElementQuery(m.pipeline, query) == 0 {
		return 0
	}
	gstQueryParseLatency(query, &live, &least, &most)
	if live == 0 || least == math.MaxUint64 || least > math.MaxInt64 {
		return 0
	}
	return time.Duration(least)
}

func (m *soundMixer) startPending() {
	m.send(func() { m.startPendingOnThread() })
}

func (m *soundMixer) startPendingOnThread() {
	if len(m.pending) == 0 || !m.playingOnThread() {
		return
	}
	m.isPlaying.Store(true)
	if m.knownLatency == 0 {
		if d := m.queryLatencyOnThread(); d > 0 {
			m.knownLatency = d
			m.latencyNs.Store(int64(d))
		}
	}
	for _, voice := range m.pending {
		m.startVoice(voice)
	}
	clear(m.pending)
	m.pending = m.pending[:0]
}

// checkOutput reports the mixer's failure message when its output failed or
// stopped responding. Never blocks.
func (m *soundMixer) checkOutput() string {
	if m == nil || !m.isBroken() {
		return ""
	}
	if msg := m.errorMessage(); msg != "" {
		return msg
	}
	return "the sound output failed"
}

func (m *soundMixer) checkOutputOnThread() string {
	latencyChanged := false
	for {
		message := gstBusPopFiltered(m.bus, gstMessageError|gstClockLost|gstLatency)
		if message == 0 {
			break
		}
		kind := (*gstMessageHeader)(cPointer(message)).kind
		var failure string
		switch kind {
		case gstMessageError:
			failure = gstErrorText(message)
		case gstClockLost:
			failure = "the output lost its audio clock"
		case gstLatency:
			latencyChanged = true
		}
		gstMiniObjectUnref(message)
		if failure != "" {
			return failure
		}
	}
	if latencyChanged {
		gstBinRecalculateLatency(m.pipeline)
	}
	return ""
}

func (m *soundMixer) startVoice(play soundPlayback) {
	m.sweepOnThread(time.Now(), 0)
	if play.restricted {
		oldestPlaying, oldestPaused, n := -1, -1, 0
		for i, v := range m.voices {
			if v.play.restricted {
				if v.paused {
					if oldestPaused < 0 {
						oldestPaused = i
					}
				} else if oldestPlaying < 0 {
					oldestPlaying = i
				}
				n++
			}
		}
		if n >= driver.MaxSoundVoices {
			evict := oldestPlaying
			if evict < 0 {
				evict = oldestPaused
			}
			m.finishVoice(m.voices[evict])
			m.voices = slices.Delete(m.voices, evict, evict+1)
		}
	}
	// A limit lowered while voices play stops the oldest playing voice (or oldest paused voice if all are paused) until the new playback fits.
	for len(m.voices) >= play.voices() {
		evict := max(slices.IndexFunc(m.voices, func(v soundVoice) bool { return !v.paused }), 0)
		m.finishVoice(m.voices[evict])
		m.voices = slices.Delete(m.voices, evict, evict+1)
	}
	if play.paused {
		m.voices = append(m.voices, soundVoice{play: play, paused: true, remainingDelay: play.remainingDelay})
		return
	}
	voice, ok := m.prepareVoice(play)
	if !ok {
		m.endPlayback(play)
		return
	}
	m.voices = append(m.voices, voice)
}

func (m *soundMixer) prepareVoice(play soundPlayback) (soundVoice, bool) {
	// Changing the input caps' sample rate gives the same pitch shift as
	// Apple's varispeed, and GStreamer resamples it back to the mixer rate.
	inputRate := int(math.Round(float64(play.rate) * soundRate))
	input := fmt.Sprintf("audio/x-raw,format=F32LE,layout=interleaved,channels=2,rate=%d", inputRate)
	desc := "appsrc name=voice is-live=true format=time min-latency=0 max-latency=0 caps=\"" + input +
		"\" ! audioresample ! capsfilter caps=\"" + soundCaps + "\""
	if !m.mono && play.pan != 0 {
		// The simple method is a balance: it attenuates the side away from the pan and leaves the other untouched, as driver.AudioPanGains does. audiopanorama is in gst-plugins-good, so a centered voice does not need it.
		desc += fmt.Sprintf(" ! audiopanorama method=simple panorama=%g", play.pan)
	}
	var gerr uintptr
	bin := gstParseBin(cstr(desc), 1, &gerr)
	if gerr != 0 || bin == 0 {
		if bin != 0 {
			gstObjectUnref(bin)
		}
		logging.Errorf("nsgo: sound voice: %v", soundError(gerr))
		return soundVoice{}, false
	}
	if gstBinAdd(m.pipeline, bin) == 0 {
		gstObjectUnref(bin)
		return soundVoice{}, false
	}
	voice := soundVoice{play: play, bin: bin, src: gstElementGetStaticPad(bin, cstr("src")),
		pad: gstElementGetRequestPad(m.mixer, cstr("sink_%u"))}
	start := gstElementRunningTime(m.pipeline)
	now := time.Now()
	// The voice's segment begins at zero. Its pad shifts that segment ahead of the mixer's block already being aggregated, or to the running time that matches startAt on the Go clock; the pipeline clock and the Go clock advance together over a voice's delay.
	lead := 20 * time.Millisecond
	if delay := play.startAt.Sub(now); delay > lead {
		lead = delay
	}
	if voice.src == 0 || voice.pad == 0 || start == math.MaxUint64 {
		m.remove(voice)
		return soundVoice{}, false
	}
	setSoundVolume(voice.pad, play.volume)
	gstPadSetOffset(voice.src, int64(start)+int64(lead))
	if gstPadLink(voice.src, voice.pad) != 0 || gstElementSyncState(bin) == 0 {
		m.remove(voice)
		return soundVoice{}, false
	}
	src := gstBinGetByName(bin, cstr("voice"))
	if play.loop {
		voice.appsrc, voice.inputRate, voice.started = src, inputRate, now.Add(lead)
		if !voice.fill(voice.started) {
			m.remove(voice)
			return soundVoice{}, false
		}
		return voice, true
	}
	defer gstObjectUnref(src)
	duration := time.Duration(float64(soundDuration(play.pcm)) / float64(play.rate))
	if !pushSound(src, play.fadedPCM(play.pcm, 0), 0, duration) {
		m.remove(voice)
		return soundVoice{}, false
	}
	// The mixer's reported latency includes the device's queued output.
	latency := m.knownLatency
	if latency <= 0 {
		latency = 500 * time.Millisecond
	}
	voice.started = now.Add(lead)
	voice.until = voice.started.Add(duration + latency)
	return voice, true
}

func (m *soundMixer) sweep(now time.Time, stop uint32) {
	m.send(func() { m.sweepOnThread(now, stop) })
}

func (m *soundMixer) feed(now time.Time) {
	m.send(func() { m.feedOnThread(now) })
}

func (m *soundMixer) sweepOnThread(now time.Time, stop uint32) {
	if stop != 0 {
		m.pending = slices.DeleteFunc(m.pending, func(play soundPlayback) bool {
			if play.id != stop {
				return false
			}
			m.endPlayback(play)
			return true
		})
	}
	m.voices = slices.DeleteFunc(m.voices, func(voice soundVoice) bool {
		if voice.play.id != stop && (voice.paused || voice.play.loop || voice.until.After(now)) {
			return false
		}
		m.finishVoice(voice)
		return true
	})
}

func (m *soundMixer) remove(voice soundVoice) {
	if voice.bin == 0 {
		return
	}
	gstElementSetState(voice.bin, gstStateNull)
	if voice.src != 0 && voice.pad != 0 {
		gstPadUnlink(voice.src, voice.pad)
	}
	if voice.src != 0 {
		gstObjectUnref(voice.src)
	}
	if voice.pad != 0 {
		gstElementReleasePad(m.mixer, voice.pad)
		gstObjectUnref(voice.pad)
	}
	if voice.appsrc != 0 {
		gstObjectUnref(voice.appsrc)
	}
	gstBinRemove(m.pipeline, voice.bin)
}

// close signals the mixer's OS thread to tear down the pipeline and exit.
// Returns immediately without waiting for GStreamer or PipeWire.
func (m *soundMixer) close() {
	if m == nil {
		return
	}
	m.mu.Lock()
	already := m.closed
	m.closed = true
	m.mu.Unlock()
	if already {
		return
	}
	select {
	case m.wake <- struct{}{}:
	default:
	}
}

func (m *soundMixer) teardown() {
	m.isPlaying.Store(false)
	m.activeCount.Store(0)
	if m.pipeline != 0 {
		gstElementSetState(m.pipeline, gstStateNull)
	}
	for _, voice := range m.voices {
		m.finishVoice(voice)
	}
	for _, play := range m.pending {
		m.endPlayback(play)
	}
	m.voices, m.pending = nil, nil
	for len(m.tracks) > 0 {
		m.removeTrackOnThread(m.tracks[0])
	}
	if m.monoFilter != 0 {
		gstObjectUnref(m.monoFilter)
		m.monoFilter = 0
	}
	if m.bus != 0 {
		gstObjectUnref(m.bus)
		m.bus = 0
	}
	if m.mixer != 0 {
		gstObjectUnref(m.mixer)
		m.mixer = 0
	}
	if m.pipeline != 0 {
		gstObjectUnref(m.pipeline)
		m.pipeline = 0
	}
}
