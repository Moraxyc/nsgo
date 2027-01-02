// Package audio plays sound: a Sound, a short sound decoded once and played any number of times, overlapping, and a Player of long audio, streamed and decoded as it plays, as NSH's Sound and AudioPlayer. Core does the engine's part, so both belong to the engine and the owner of the scope that made them, and the platform plays them where core.Env.CanPlayAudio says it does; elsewhere they fail with Unavailable.
//
// Both are called on the engine's goroutine, as every scope service is; other goroutines reach them through core.Scope.Post. Their callbacks run on the engine's goroutine too, in a later turn, so they may set signals. A closed sound's or player's callbacks never run.
package audio

import (
	"time"

	"github.com/nsgo-dev/nsgo/core"
)

type (
	// Source is what a sound or a player plays, as an image's source: URI, an "asset:" path in the app's resources, a file path or file: URL, a data: URL or an http(s) URL; or Data, the bytes of a file, such as one embedded with go:embed, named by the format their first bytes say. The platform resolves it as it resolves an image's source and decodes it with its own decoders: ship WAV, AAC (.m4a) or MP3.
	Source = core.AudioSource
	// Sound is a short sound decoded into memory once. Play starts a playback within a frame, as a command in the batch of the turn that calls it, so nothing is opened, fetched or decoded then; playbacks overlap up to the platform and engine limits. Stop stops every playback of its source, Duration is its decoded length, Replace moves it to other audio in place, such as a file that changed, while what plays finishes on the old, and Close frees it, as the owner that loaded it does as it goes.
	Sound = core.Sound
	// Playback is one play of a Sound that Play returns, controlled on its own: SetVolume (0 is silent here), SetRate, SetPan, Pause, Resume and Stop change it while it plays, and Ended and Paused, tracked, follow its state. A backend that cannot address playbacks returns one already ended.
	Playback = core.Playback
	// SoundLimits bounds a sound's encoded bytes and decoded length, the sounds loaded and their decoded bytes, and the playbacks at once; a zero field takes the default limit.
	SoundLimits = core.SoundLimits
	// Voice is how a playback of a Sound plays: Volume from 0 to 4, above 1 amplifying the sound (Android plays at most 1), and Rate from MinSoundRate to MaxSoundRate, with 0 as 1 for both, and Pan from -1 (full left) to 1 (full right), with 0 centered; other values are clamped, and NaN takes the default. Offset starts it that far into the sound, Loop repeats this playback until stopped, from LoopStart once it reaches LoopEnd, Muted starts it at zero volume, and FadeIn ramps it in from silence.
	Voice = core.SoundVoice
	// Player plays long audio, as a Video without a picture. It loads nothing until Play or Preload; Pause, Seek (clamped to the duration), SetVolume, SetRate and SetLoop are commands in the batch, and a seek while paused or before the duration is known applies once the platform can seek, Play starting from there. Position, Duration (0 until loaded) and State are what core kept from the platform's events, so reading them asks no platform. GTK's Linux player plays at 1×. Close stops it and releases the platform's player, as the owner that made it does as it goes, so a window or an embedded view that closes stops its audio.
	Player = core.AudioPlayer
	// PlayerOptions are a Player's callbacks, progress interval, audio session and the positions a loop returns to and starts over at.
	PlayerOptions = core.AudioPlayerOptions
	// PlayerState is where a player is: PlayerIdle to PlayerFailed.
	PlayerState = core.AudioPlayerState
	// PauseReason says why a Player paused: PauseApp for the app's Pause or PauseSystem when the system paused it.
	PauseReason = core.AudioPauseReason
	// InterruptionKind says whether a system audio interruption began or ended.
	InterruptionKind = core.AudioInterruptionKind
	// Interruption reports a system audio interruption to OnInterruption.
	Interruption = core.AudioInterruption
	// RouteChange reports why the system's audio output route changed to OnRouteChange.
	RouteChange = core.AudioRouteChange
	// Error is why a sound or a player failed, named as NSH's codes, which follow the web's MediaError: NotAllowed to Failed, and Closed and Superseded for a Sound.Replace that was given up. A failure that says more wraps one with the platform's words, which errors.Is and errors.As find. A player's arrives through OnError and Play's callback.
	Error = core.AudioError
)

// The errors a sound or a player fails with.
const (
	// NotAllowed: refused by a capability, core.AccessAudio or, for an http(s) source, core.AccessNetwork; or by the web's autoplay policy before a user gesture.
	NotAllowed = core.AudioNotAllowed
	// Network: the source could not be fetched.
	Network = core.AudioNetwork
	// Decode: a format the platform cannot read, which is an error, never silence.
	Decode = core.AudioDecode
	// NotSupported: a source the platform does not play.
	NotSupported = core.AudioNotSupported
	// QuotaExceeded: a sound would exceed a size, duration or count limit.
	QuotaExceeded = core.AudioQuotaExceeded
	// Unavailable: the platform plays no audio (core.Env.CanPlayAudio).
	Unavailable = core.AudioUnavailable
	// Failed: the platform failed otherwise, such as a player whose output went away. An output that fails is silence, not an error, for sounds.
	Failed = core.AudioFailed
	// Closed: the sound was closed before Sound.Replace read its new audio.
	Closed = core.AudioClosed
	// Superseded: a later Sound.Replace of the same sound took this one's place.
	Superseded = core.AudioSuperseded
)

// The rates a Sound's playback plays at, 0.25 to 4, which Voice.Rate and Playback.SetRate are clamped to: the range every backend's voices honour, Apple's being the narrowest. A Player plays at 0.5 to 2.
const (
	MinSoundRate = core.MinSoundRate
	MaxSoundRate = core.MaxSoundRate
)

// The states of a player.
const (
	// PlayerIdle: nothing asked of it yet.
	PlayerIdle = core.AudioPlayerIdle
	// PlayerLoading: loading its source, or waiting for data as it plays.
	PlayerLoading = core.AudioPlayerLoading
	// PlayerPlaying: playing.
	PlayerPlaying = core.AudioPlayerPlaying
	// PlayerPaused: loaded and not playing, paused by the app or by the system, as for a call.
	PlayerPaused = core.AudioPlayerPaused
	// PlayerEnded: played to its end; Play starts it over.
	PlayerEnded = core.AudioPlayerEnded
	// PlayerFailed: it failed, and plays nothing until Play or Preload loads it again.
	PlayerFailed = core.AudioPlayerFailed
)

// The reasons a player paused.
const (
	// PauseApp: the app paused the player.
	PauseApp = core.AudioPauseApp
	// PauseSystem: the system paused the player (an interruption, audio focus loss, lost route, or leaving the foreground).
	PauseSystem = core.AudioPauseSystem
)

// The phases of a system audio interruption.
const (
	// InterruptionBegan: the system interrupted audio (a call, Siri, audio focus loss, or a browser interruption).
	InterruptionBegan = core.AudioInterruptionBegan
	// InterruptionEnded: the interruption ended; Interruption.ShouldResume says the system recommends resuming playback.
	InterruptionEnded = core.AudioInterruptionEnded
)

// The audio output route changes reported to OnRouteChange.
const (
	// DeviceUnavailable: the active output device went away (headphones unplugged, Bluetooth disconnected, or Android becoming noisy).
	DeviceUnavailable = core.AudioRouteDeviceUnavailable
	// NewDevice: a new output device became available or the default output changed.
	NewDevice = core.AudioRouteNewDevice
)

// OnInterruption calls fn on the engine's goroutine while cx lives when the system interrupts audio (iOS AVAudioSessionInterruptionNotification, Android audio focus loss/regain, or web AudioContext statechange to interrupted) or when the interruption ends.
func OnInterruption(cx *core.Scope, fn func(Interruption)) { cx.OnAudioInterruption(fn) }

// OnRouteChange calls fn on the engine's goroutine while cx lives when the system's audio output route changes (headphones unplugged or a new device), on iOS, macOS, Android, Windows and Linux.
func OnRouteChange(cx *core.Scope, fn func(RouteChange)) { cx.OnAudioRouteChange(fn) }

// OtherAudioPlaying reports whether another app is playing audio the system advises silencing background music for (iOS secondaryAudioShouldBeSilencedHint, Android AudioManager.isMusicActive), false elsewhere. Reading it tracks the state in the current reactive scope.
func OtherAudioPlaying(cx *core.Scope) bool { return cx.OtherAudioPlaying() }

// OnOtherAudioChange calls fn on the engine's goroutine while cx lives whenever OtherAudioPlaying changes.
func OnOtherAudioChange(cx *core.Scope, fn func(playing bool)) { cx.OnOtherAudioChange(fn) }

// Allowed reports whether the platform allows audio output now: true at once outside the web; on the web, false until the first trusted user gesture. Reading it tracks the state in the current reactive scope.
func Allowed(cx *core.Scope) bool { return cx.AudioAllowed() }

// OnAllowed calls fn once on the engine's goroutine while cx lives once audio output is allowed (in a later turn when already allowed, or after the first trusted user gesture on the web).
func OnAllowed(cx *core.Scope, fn func()) { cx.OnAudioAllowed(fn) }

// Now returns the shared clock used by Voice.StartAt. Headless tests use their manual clock.
func Now(cx *core.Scope) time.Time { return cx.Now() }

// CanSchedule reports whether this platform supports a timed sound start.
func CanSchedule(cx *core.Scope) bool { return cx.Env().CanScheduleAudio() }

// OutputLatency reads the current output route's presentation latency. The callback receives zero and false when the platform has no reading.
func OutputLatency(cx *core.Scope, done func(latency time.Duration, known bool)) {
	cx.AudioOutputLatency(done)
}

// SetSoundLimits sets the engine's limits for future sound loads and playbacks. Existing sounds stay loaded and count against the new limits. Restricted scopes keep their default limits.
func SetSoundLimits(cx *core.Scope, limits SoundLimits) error { return cx.SetSoundLimits(limits) }

// SetMonoOutput mixes the engine's audio output down to mono when on is true, summing left and right channels equally to both outputs and ignoring voice pan across sounds, players and audio.Output.
func SetMonoOutput(cx *core.Scope, on bool) { cx.SetAudioMonoOutput(on) }

// MonoOutput reports whether SetMonoOutput has turned the engine's audio output to mono.
func MonoOutput(cx *core.Scope) bool { return cx.AudioMonoOutput() }

// LoadSound has the platform read and decode src into memory once, and calls done with the sound or why not, an Error. A source this engine already holds, the same URI or bytes of the same digest, shares the decoded sound, which goes with the last Sound over it. The sound belongs to cx itself rather than the running owner, so loading with the app's scope from a handler keeps it until cx goes or Close is called.
func LoadSound(cx *core.Scope, src Source, done func(*Sound, error)) { cx.LoadSound(src, done) }

// NewPlayer makes a player of src, which loads nothing until Play or Preload, so making one is free. Play calls back once the platform plays, or with the error. The player belongs to cx itself rather than the running owner, so creating one with the app's scope from a button or row handler keeps it playing after that handler's scope goes, closing only when cx goes or Close is called.
func NewPlayer(cx *core.Scope, src Source, opts PlayerOptions) *Player {
	return cx.NewAudioPlayer(src, opts)
}
