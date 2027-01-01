package audio

import "github.com/nsgo-dev/nsgo/core"

// Output is a scope-owned stream of PCM samples pulled by an audio device.
type Output = core.AudioOutput

// OutputConfig describes the sample rate, channels, optional output device, audio session and callback for a PCM stream.
type OutputConfig = core.AudioOutputConfig

// OutputDevice is an audio output device the system can play to.
type OutputDevice = core.AudioOutputDevice

// OutputRoute selects the preferred voice-call audio output route on mobile platforms (iOS and Android).
type OutputRoute = core.AudioOutputRoute

const (
	// OutputRouteDefault lets the system pick the route (wired headset, Bluetooth headset, or earpiece during a voice call).
	OutputRouteDefault = core.AudioOutputRouteDefault
	// OutputRouteSpeaker routes voice-call audio to the built-in loudspeaker instead of the earpiece. A connected wired, USB or Bluetooth headset goes before it, also one that connects during the call.
	OutputRouteSpeaker = core.AudioOutputRouteSpeaker
	// OutputRouteEarpiece routes voice-call audio to the built-in earpiece/receiver.
	OutputRouteEarpiece = core.AudioOutputRouteEarpiece
	// OutputRouteBluetooth prefers a connected Bluetooth communication headset when available.
	OutputRouteBluetooth = core.AudioOutputRouteBluetooth
)

// ErrUnsupported reports a target without pull PCM output.
var ErrUnsupported = core.ErrAudioOutputUnsupported

// ErrNoDevice reports an unknown or unavailable audio output device ID.
var ErrNoDevice = core.ErrAudioNoDevice

// ErrRouteUnsupported reports a target without mobile voice-call output route controls.
var ErrRouteUnsupported = core.ErrAudioRouteUnsupported

// NewOutput opens a paused stream on macOS, iOS, Android, Windows, Linux and the web. Start begins pulling samples. Other targets return ErrUnsupported.
//
// It returns once the device is open, and nothing else runs on the engine's goroutine until then. That usually takes some milliseconds, but a sleeping or Bluetooth output can take seconds. On Linux, macOS, iOS and Windows it waits 8 seconds at most, finding the Device included, then returns an error that says the output did not answer.
func NewOutput(cx *core.Scope, opts OutputConfig) (*Output, error) {
	return cx.NewAudioOutput(opts)
}

// OutputDevices lists the available audio output devices on platforms that support output device enumeration (macOS, Windows, Linux, Android and the web), returning nil elsewhere. Reading it inside a reactive scope tracks hot-plug changes.
//
// On Linux it waits 3 seconds at most for a sound server that does not answer, then returns the devices it listed last, none if there was no list yet. Reactive readers and OnOutputDevicesChange hear of the devices once the server answers.
func OutputDevices(cx *core.Scope) []OutputDevice {
	return cx.AudioOutputDevices()
}

// OnOutputDevicesChange calls fn on the engine's goroutine while cx lives whenever the system's output devices or default output change.
func OnOutputDevicesChange(cx *core.Scope, fn func([]OutputDevice)) {
	cx.OnAudioOutputDevicesChange(fn)
}

// SetOutputDevice selects the preferred output device ID for the engine's sounds and players ("" resets to the system default). Unknown IDs fail with ErrNoDevice. Sounds and players that already play move to it. Videos stay on the system default, as does NewOutput without a Device.
//
// On Linux it changes nothing and returns another error if the sound server does not list its devices within 3 seconds, or if GStreamer lacks the pulsesink element.
func SetOutputDevice(cx *core.Scope, deviceID string) error {
	return cx.SetAudioOutputDevice(deviceID)
}

// SetOutputRoute selects the preferred mobile voice-call output route (default, speaker, earpiece, or Bluetooth) on iOS and Android, returning ErrRouteUnsupported elsewhere.
func SetOutputRoute(cx *core.Scope, route OutputRoute) error {
	return cx.SetAudioOutputRoute(route)
}
