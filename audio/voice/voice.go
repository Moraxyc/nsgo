// Package voice provides synchronized full-duplex voice I/O with OS-level
// acoustic echo cancellation (AEC), noise suppression (NS), and automatic gain
// control (AGC) on Tier 1 platforms (macOS, iOS, Android, Windows, Linux, and
// the web), returning ErrUnsupported on other targets.
//
// Unlike opening microphone.CaptureFrom and audio.NewOutput separately, a
// voice.Session coordinates capture and playback in one voice-processing graph
// (Apple VoiceProcessingIO, Android VOICE_COMMUNICATION AudioRecord/AudioTrack
// with platform audio effects, Web getUserMedia 3A + AudioWorklet, Windows
// WASAPI communications duplex with optional AEC DSP, and Linux GStreamer
// webrtcechoprobe/webrtcdsp with PulseAudio/ALSA raw-duplex fallback) and
// explicitly reports which OS 3A processors are active in Format.Processing.
//
// Experimental: this package's API may change without a deprecation window
// while full-duplex voice I/O settles across platforms (see api-stability.yaml).
package voice

import (
	"errors"
	"fmt"
	"math"
	"sync"
	"sync/atomic"
	"time"

	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/internal/driver"
)

var (
	// ErrUnsupported reports a target without full-duplex voice I/O support.
	ErrUnsupported = errors.New("voice: full-duplex voice I/O is not supported on this platform")
	// ErrDenied reports that microphone permission was refused by the user or OS.
	ErrDenied = errors.New("voice: microphone access denied")
	// ErrNoUsageDescription reports that the responsible macOS or iOS bundle does not declare NSMicrophoneUsageDescription.
	ErrNoUsageDescription = errors.New("voice: the responsible app has no NSMicrophoneUsageDescription")
	// ErrUnavailable reports that the audio subsystem, device, or visible Android activity is unavailable.
	ErrUnavailable = errors.New("voice: voice session or audio device is unavailable")
	// ErrBusy reports that another voice session or exclusive audio capture is already active.
	ErrBusy = errors.New("voice: voice session is already active or audio device is busy")
	// ErrNoDevice reports an unknown or disconnected input or output device ID.
	ErrNoDevice = errors.New("voice: no audio device with that ID")
	// ErrRouteUnsupported reports a platform without mobile voice-call output route controls.
	ErrRouteUnsupported = errors.New("voice: output route control is unavailable")
	// ErrInvalidConfig reports invalid sample rate, channel count, or frame duration in Config.
	ErrInvalidConfig = errors.New("voice: invalid configuration")
	// ErrClosed reports an operation on a closed Session or disposed scope.
	ErrClosed = errors.New("voice: session is closed")
	// ErrInterrupted reports that the system interrupted the active voice session.
	ErrInterrupted = errors.New("voice: session was interrupted by the system")
)

// OutputRoute selects the preferred voice-call audio output route on mobile platforms (iOS and Android).
type OutputRoute = core.AudioOutputRoute

const (
	// RouteDefault lets the system pick the route (wired headset, Bluetooth headset, or earpiece during a voice call).
	RouteDefault = core.AudioOutputRouteDefault
	// RouteSpeaker routes voice-call audio to the built-in loudspeaker instead of the earpiece. A connected wired, USB or Bluetooth headset goes before it, also one that connects during the call.
	RouteSpeaker = core.AudioOutputRouteSpeaker
	// RouteEarpiece routes voice-call audio to the built-in earpiece/receiver.
	RouteEarpiece = core.AudioOutputRouteEarpiece
	// RouteBluetooth prefers a connected Bluetooth communication headset when available.
	RouteBluetooth = core.AudioOutputRouteBluetooth
)

// RouteChange reports why the active voice audio route changed.
type RouteChange = core.AudioRouteChange

const (
	// RouteDeviceUnavailable reports that the previous audio route went away (for example headphones unplugged or Bluetooth disconnected).
	RouteDeviceUnavailable = core.AudioRouteDeviceUnavailable
	// RouteNewDevice reports that a new audio device became available or the default route changed.
	RouteNewDevice = core.AudioRouteNewDevice
)

// Processing reports which OS-level voice-processing stages (3A) are active on
// an opened Session.
//
// When a platform cannot enable an OS processor (for example Linux without
// GStreamer webrtcdsp, Windows without a Communications AEC APO, or an Android
// handset whose AudioEffect reports isAvailable == false), the corresponding
// field is false while the session still opens in raw full-duplex mode so the
// application can enable software 3A without failing to open audio.
type Processing struct {
	// EchoCancellation reports whether OS acoustic echo cancellation (AEC) is active.
	EchoCancellation bool
	// NoiseSuppression reports whether OS noise suppression (NS) is active.
	NoiseSuppression bool
	// AutoGainControl reports whether OS automatic gain control (AGC) is active.
	AutoGainControl bool
}

// Full3A returns a Processing value with AEC, NS, and AGC all enabled.
func Full3A() Processing {
	return Processing{
		EchoCancellation: true,
		NoiseSuppression: true,
		AutoGainControl:  true,
	}
}

// Any reports whether at least one OS 3A processor is active.
func (p Processing) Any() bool {
	return p.EchoCancellation || p.NoiseSuppression || p.AutoGainControl
}

// Format describes the negotiated audio stream parameters, active OS 3A
// processing, and platform backend of an opened Session.
type Format struct {
	// SampleRate is the negotiated sample rate in hertz (for example 48000 or 16000).
	SampleRate int
	// Channels is the negotiated channel count per direction (1 for mono, 2 for stereo).
	Channels int
	// FrameSize is the negotiated frames per callback block (for example 960 for 20 ms at 48 kHz).
	FrameSize int
	// Processing reports which OS 3A processors are actually active on this session.
	Processing Processing
	// Backend identifies the active platform voice backend (for example
	// "apple-vpio", "android-voice", "web-worklet", "web-script", "wasapi-aec",
	// "wasapi-raw", "linux-gstreamer-aec", "linux-pulse-raw", "linux-alsa-raw",
	// or "fake").
	Backend string
}

// Stats is a snapshot of real-time frame counters and estimated latency for a Session.
type Stats struct {
	// CaptureFrames is the total number of captured frames delivered to OnCapture.
	CaptureFrames int64
	// RenderFrames is the total number of rendered frames emitted to playback.
	RenderFrames int64
	// CaptureDrops counts capture frames or blocks dropped due to back-pressure.
	CaptureDrops int64
	// RenderUnderruns counts render callbacks that returned fewer frames than requested.
	RenderUnderruns int64
	// Latency is the estimated buffer or round-trip latency, or zero if unknown.
	Latency time.Duration
}

// Config configures a full-duplex voice Session opened by Open.
type Config struct {
	// SampleRate is the preferred sample rate in hertz. Zero defaults to 48000.
	// Backends that require a hardware rate negotiate the closest supported rate
	// and report it in Session.Format().SampleRate.
	SampleRate int
	// Channels is the preferred channel count per direction: 1 (mono, default
	// when 0) or 2 (stereo). Voice processors that require mono negotiate
	// Channels to 1 and report it in Session.Format().Channels.
	Channels int
	// FrameDuration is the preferred callback block duration. Zero defaults to
	// 20 ms (matching standard Opus/WebRTC framing). The negotiated frame count
	// per callback is reported in Session.Format().FrameSize.
	FrameDuration time.Duration
	// InputDevice selects an input device ID from microphone.Devices; empty uses
	// the system default communications input.
	InputDevice string
	// OutputDevice selects an output device ID from audio.OutputDevices; empty
	// uses the system default communications output.
	OutputDevice string
	// Route selects the initial mobile voice-call output route on iOS and Android
	// (default, speaker, earpiece, or bluetooth). On iOS it ends with the session.
	Route OutputRoute

	// DisableEchoCancellation disables OS acoustic echo cancellation (AEC).
	// By default (false), OS AEC is requested where supported.
	DisableEchoCancellation bool
	// DisableNoiseSuppression disables OS noise suppression (NS).
	// By default (false), OS NS is requested where supported.
	DisableNoiseSuppression bool
	// DisableAutoGainControl disables OS automatic gain control (AGC).
	// By default (false), OS AGC is requested where supported.
	DisableAutoGainControl bool

	// OnCapture receives captured interleaved Float32 PCM samples in [-1, 1]
	// after any active OS 3A processing. It runs on a real-time audio or capture
	// thread, never concurrently with itself. Do not block, hold UI locks, or
	// touch reactive signals directly (hop with cx.Post). The slice is only valid
	// for the duration of the callback; copy it if retained.
	OnCapture func(samples []float32)
	// OnRender fills buf with interleaved Float32 PCM playback samples in [-1, 1]
	// and returns the number of frames written. It runs on the audio render
	// thread, never concurrently with itself. Short writes are zero-filled and
	// increment Stats.RenderUnderruns. Nil plays silence.
	OnRender func(buf []float32) int

	// OnInterrupt runs on cx's engine goroutine when the system interrupts the
	// session (for example a phone call, audio focus loss, media services reset,
	// or fatal device disconnect). The session pauses; call Start to resume.
	OnInterrupt func(error)
	// OnRouteChange runs on cx's engine goroutine when the active audio route or
	// device set changes (for example headphones unplugged or Bluetooth headset
	// connected).
	OnRouteChange func(RouteChange)
}

func (c Config) requestedProcessing() Processing {
	return Processing{
		EchoCancellation: !c.DisableEchoCancellation,
		NoiseSuppression: !c.DisableNoiseSuppression,
		AutoGainControl:  !c.DisableAutoGainControl,
	}
}

type voiceBackend interface {
	Start() error
	Pause()
	Close()
	Format() Format
	SetMuted(bool)
	Muted() bool
	SetOutputRoute(OutputRoute) error
	Stats() Stats
}

type testHost = driver.VoiceTest[Config, Format, Stats, OutputRoute]

// Session is an open, scope-owned full-duplex voice I/O stream. Open returns a
// paused session; call Start to begin streaming. Disposing the *core.Scope
// passed to Open closes the session automatically.
type Session struct {
	backend    voiceBackend
	cx         *core.Scope
	closed     atomic.Bool
	closeOnce  sync.Once
	remove     func()
	detachOnce sync.Once
}

const (
	defaultSampleRate    = 48000
	defaultChannels      = 1
	defaultFrameDuration = 20 * time.Millisecond
	minFrameSize         = 64
	maxFrameDuration     = 200 * time.Millisecond
)

func normalizeConfig(c Config) (Config, error) {
	if c.SampleRate < 0 {
		return Config{}, fmt.Errorf("%w: sample rate must be non-negative", ErrInvalidConfig)
	}
	if c.SampleRate == 0 {
		c.SampleRate = defaultSampleRate
	}
	if c.SampleRate < 8000 || c.SampleRate > 192000 {
		return Config{}, fmt.Errorf("%w: sample rate %d outside [8000, 192000]", ErrInvalidConfig, c.SampleRate)
	}
	if c.Channels < 0 || c.Channels > 2 {
		return Config{}, fmt.Errorf("%w: channels must be 1 or 2", ErrInvalidConfig)
	}
	if c.Channels == 0 {
		c.Channels = defaultChannels
	}
	if c.FrameDuration < 0 || c.FrameDuration > maxFrameDuration {
		return Config{}, fmt.Errorf("%w: frame duration must be between 0 and %s", ErrInvalidConfig, maxFrameDuration)
	}
	if c.FrameDuration == 0 {
		c.FrameDuration = defaultFrameDuration
	}
	if c.Route > RouteBluetooth {
		return Config{}, fmt.Errorf("%w: unknown output route %d", ErrInvalidConfig, c.Route)
	}
	return c, nil
}

func frameSizeFor(rate int, dur time.Duration) int {
	if rate <= 0 {
		rate = defaultSampleRate
	}
	if dur <= 0 {
		dur = defaultFrameDuration
	}
	n := int(math.Round(float64(rate) * dur.Seconds()))
	if n < minFrameSize {
		return minFrameSize
	}
	return n
}

// Supported reports whether full-duplex voice I/O is supported on this target
// (or in the headless nsgotest environment bound to cx).
func Supported(cx *core.Scope) bool {
	if h := boundHost(cx); h != nil {
		if h.Supported != nil {
			return h.Supported()
		}
		return true
	}
	return platformSupported()
}

// Open opens a paused full-duplex voice Session bound to cx. Call Start to
// begin synchronized capture and playback. Disposing cx closes the session
// automatically.
//
// Call Open with a non-nil cx on cx's graph goroutine, for example from an
// event handler or inside Scope.Post. A call from another goroutine panics in
// builds that check ownership. With a nil cx, Open touches no graph and may
// run on any goroutine.
//
// On macOS, iOS, Android, and the web, Open ensures microphone permission is
// granted (requesting it if needed and returning ErrDenied or
// ErrNoUsageDescription when refused). Request core.PermissionMicrophone ahead
// of time to avoid stalling UI updates while an OS permission sheet is visible.
//
// Open returns once the devices are open, which can take seconds with a
// Bluetooth headset. On Linux it returns ErrUnavailable if that takes longer
// than 8 seconds.
func Open(cx *core.Scope, cfg Config) (*Session, error) {
	if driver.ScopeCheckGraph != nil {
		driver.ScopeCheckGraph(cx)
	}
	if cx != nil && cx.Disposed() {
		return nil, ErrClosed
	}
	norm, err := normalizeConfig(cfg)
	if err != nil {
		return nil, err
	}

	s := &Session{cx: cx}
	onInterrupt := func(cause error) {
		if cause == nil {
			cause = ErrInterrupted
		}
		if norm.OnInterrupt == nil || s.closed.Load() {
			return
		}
		deliver(cx, func() {
			if !s.closed.Load() {
				norm.OnInterrupt(cause)
			}
		})
	}
	onRouteChange := func(change driver.AudioRouteChange) {
		if norm.OnRouteChange == nil || s.closed.Load() {
			return
		}
		rc := RouteChange(change)
		deliver(cx, func() {
			if !s.closed.Load() {
				norm.OnRouteChange(rc)
			}
		})
	}

	var backend voiceBackend
	if h := boundHost(cx); h != nil {
		if h.Open == nil {
			return nil, ErrUnsupported
		}
		backend, err = h.Open(norm, onInterrupt, onRouteChange)
	} else {
		if !platformSupported() {
			return nil, ErrUnsupported
		}
		backend, err = platformOpen(norm, onInterrupt, onRouteChange)
	}
	if err != nil {
		return nil, err
	}
	s.backend = backend
	if cx != nil && cx.Disposed() {
		s.Close()
		return nil, ErrClosed
	}
	s.remove = attachCleanup(cx, s.Close)
	if s.closed.Load() {
		return nil, ErrClosed
	}
	return s, nil
}

// Start begins or resumes synchronized capture and playback.
func (s *Session) Start() error {
	if s == nil || s.closed.Load() {
		return ErrClosed
	}
	return s.backend.Start()
}

// Pause suspends capture and playback without releasing the session.
// Call Start to resume.
func (s *Session) Pause() {
	if s == nil || s.closed.Load() {
		return
	}
	s.backend.Pause()
}

// Close stops capture and playback and releases all native audio resources.
// Calling Close again has no effect.
func (s *Session) Close() {
	if s == nil {
		return
	}
	s.closeOnce.Do(func() {
		s.closed.Store(true)
		s.detach()
		if s.backend != nil {
			s.backend.Close()
		}
	})
}

// Format returns the negotiated sample rate, channel count, frame size, active
// OS 3A processing flags, and backend identifier.
func (s *Session) Format() Format {
	if s == nil || s.backend == nil {
		return Format{}
	}
	return s.backend.Format()
}

// SetMuted mutes or unmutes microphone capture while keeping playback and any
// OS AEC reference running so echo cancellation remains converged.
func (s *Session) SetMuted(muted bool) {
	if s == nil || s.closed.Load() {
		return
	}
	s.backend.SetMuted(muted)
}

// Muted reports whether microphone capture is currently muted.
func (s *Session) Muted() bool {
	if s == nil || s.backend == nil {
		return false
	}
	return s.backend.Muted()
}

// SetOutputRoute switches the mobile voice-call output route (default, speaker,
// earpiece, or Bluetooth) on iOS and Android, returning ErrRouteUnsupported on
// desktop and web targets.
func (s *Session) SetOutputRoute(route OutputRoute) error {
	if s == nil || s.closed.Load() {
		return ErrClosed
	}
	if route > RouteBluetooth {
		return fmt.Errorf("%w: unknown output route %d", ErrInvalidConfig, route)
	}
	return s.backend.SetOutputRoute(route)
}

// Stats returns a snapshot of real-time counters and estimated latency.
func (s *Session) Stats() Stats {
	if s == nil || s.backend == nil {
		return Stats{}
	}
	return s.backend.Stats()
}

func (s *Session) detach() {
	s.detachOnce.Do(func() {
		if s.remove != nil {
			deliver(s.cx, s.remove)
		}
	})
}

func boundHost(cx *core.Scope) *testHost {
	if cx == nil {
		return nil
	}
	root, _, _ := core.FrameState(cx)
	if root == nil {
		return nil
	}
	return driver.VoiceFor[*testHost](root)
}

func deliver(cx *core.Scope, fn func()) {
	if fn == nil {
		return
	}
	if cx == nil {
		fn()
		return
	}
	cx.Post(fn)
}

func attachCleanup(cx *core.Scope, fn func()) func() {
	if cx == nil || fn == nil {
		return nil
	}
	if driver.ScopeCleanup != nil {
		return driver.ScopeCleanup(cx, fn)
	}
	cx.Cleanup(fn)
	return nil
}
