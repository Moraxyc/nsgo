package driver

import (
	"errors"
	"time"
)

// ErrAudioOutputUnsupported reports a platform without pull PCM output.
var ErrAudioOutputUnsupported = errors.New("nsgo: audio: PCM output is unavailable")

// ErrAudioNoDevice reports an unknown or unavailable audio output device ID.
var ErrAudioNoDevice = errors.New("nsgo: audio: no output device with that ID")

// ErrAudioRouteUnsupported reports a platform without mobile voice-call output route controls.
var ErrAudioRouteUnsupported = errors.New("nsgo: audio: output route control is unavailable")

// AudioOutputDevice is an audio output device the system can play to.
type AudioOutputDevice struct {
	ID      string
	Name    string
	Default bool
}

// AudioOutputRoute selects the preferred voice-call audio output route on mobile platforms.
type AudioOutputRoute uint8

const (
	// AudioOutputRouteDefault lets the system pick the route (headset, Bluetooth, or earpiece during a voice call).
	AudioOutputRouteDefault AudioOutputRoute = iota
	// AudioOutputRouteSpeaker routes voice-call audio to the built-in loudspeaker.
	AudioOutputRouteSpeaker
	// AudioOutputRouteEarpiece routes voice-call audio to the built-in earpiece/receiver.
	AudioOutputRouteEarpiece
	// AudioOutputRouteBluetooth prefers a connected Bluetooth communication headset when available.
	AudioOutputRouteBluetooth
)

// String returns "default", "speaker", "earpiece", or "bluetooth".
func (r AudioOutputRoute) String() string {
	switch r {
	case AudioOutputRouteSpeaker:
		return "speaker"
	case AudioOutputRouteEarpiece:
		return "earpiece"
	case AudioOutputRouteBluetooth:
		return "bluetooth"
	}
	return "default"
}

// AudioOutputConfig describes the client's interleaved stream.
type AudioOutputConfig struct {
	SampleRate, Channels int
	Latency              time.Duration
	Device               string
	Session              AudioSession
	Render               func([]float32) int
	Interrupt            func(error)
}

// AudioDeviceProvider enumerates audio output devices on platforms that support output device listing.
type AudioDeviceProvider interface {
	AudioOutputDevices() []AudioOutputDevice
}

// AudioDeviceQuery is an AudioDeviceProvider whose system can leave the question unanswered, as Linux's sound server can: beside the last list known it then returns an error, and it reports AudioOutputDevicesChanged once the answer comes.
type AudioDeviceQuery interface {
	QueryAudioOutputDevices() ([]AudioOutputDevice, error)
}

// AudioOutputChooser is a platform that can lack what it takes to play sounds and players to a chosen output, as Linux can: CheckAudioOutputChoice returns why it cannot.
type AudioOutputChooser interface {
	CheckAudioOutputChoice() error
}

// AudioRouteController sets the preferred mobile voice-call audio output route where supported.
type AudioRouteController interface {
	SetAudioOutputRoute(AudioOutputRoute) error
}

// AudioOutputFactory opens a stream for the audio package. It is optional on platforms whose UI and app engine run in the same process.
type AudioOutputFactory interface {
	OpenAudioOutput(AudioOutputConfig) (AudioOutput, error)
}

// AudioOutput is a pull PCM stream owned by the app's scope.
type AudioOutput interface {
	Start() error
	Pause()
	Close()
	Flush() int
	Position() (int64, time.Time)
	Latency() time.Duration
	Underruns() int
}
