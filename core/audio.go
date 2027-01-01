package core

import (
	"cmp"
	"encoding/hex"
	"fmt"
	"slices"
	"sync/atomic"
	"time"

	"github.com/nsgo-dev/nsgo/internal/driver"
)

// This file is the core's part of the audio package, which apps use (docs/architecture/audio.md): sounds decoded once and played many times, overlapping, and players of long audio, both commands in the batch of the turn that calls them, whose state the core keeps from the platform's events.

// AudioSource is what a sound or a player plays, as an image's source says what it shows: the core's part of audio.Source, which apps use. URI is an "asset:" path in the app's resources, a file path or file: URL, a data: URL or an http(s) URL; Data, when set, is the bytes of a file, such as one embedded with go:embed, whose format their first bytes say.
type AudioSource struct {
	URI  string
	Data []byte
}

// SoundVoice is how a playback of a sound plays: the core's part of audio.Voice, which apps use. Volume runs from 0 to 4 (driver.MaxSoundVolume), above 1 amplifying the sound where the platform can (Android plays at most 1), and Rate from MinSoundRate to MaxSoundRate, with 0 as 1 for both; Pan runs from -1 (full left) to 1 (full right), with 0 centered. Other values are clamped, and NaN takes the default.
type SoundVoice struct {
	Volume, Rate, Pan float32
	// StartAt schedules this playback on the clock returned by audio.Now. A zero or past time plays as soon as possible.
	StartAt time.Time
	// Loop repeats this playback until its Playback or the sound stops, or the sound closes.
	Loop bool
	// LoopStart and LoopEnd are the part of the sound a looping playback repeats, such as a looping effect up to the padding an AAC or MP3 encoder added after it: the first pass plays from the start to LoopEnd, and each after it from LoopStart. Zero repeats the whole sound; a LoopStart at or past its end loops from its start, and a LoopEnd at or before LoopStart or at or past its end loops at its end.
	LoopStart, LoopEnd time.Duration
	// Offset is how far into the sound the playback starts, in the sound's own time whatever its Rate, such as a cue that skips the silence before its attack: a looping playback starts where its loop would be had it played that far from the start, so an Offset past LoopEnd starts inside the loop. Zero or less starts at the start, and a playback that does not loop and would start at or past the sound's end is already ended and plays nothing.
	Offset time.Duration
	// Muted starts the playback at zero volume, which its Playback's SetVolume can raise.
	Muted bool
	// FadeIn ramps the playback linearly from silence to its volume over this long from its first sample, so a sound that starts on a loud sample does not click. Zero starts it at its volume; a negative time is zero and one longer than driver.MaxSoundFadeIn (5 seconds) is that. Its Playback's SetVolume changes the volume the ramp leads to.
	FadeIn time.Duration
}

// MinSoundRate and MaxSoundRate are the rates a sound's playback plays at, 0.25 to 4, which SoundVoice.Rate and Playback.SetRate are clamped to: the core's part of audio.MinSoundRate and audio.MaxSoundRate, which apps use.
const (
	MinSoundRate = driver.MinSoundRate
	MaxSoundRate = driver.MaxSoundRate
)

// AudioError is why a sound or a player failed, named as NSH's codes, which follow the web's MediaError: the core's part of audio.Error, which apps use. A failure that says more is one wrapped with the platform's words, which errors.Is and errors.As find.
type AudioError string

const (
	// AudioNotAllowed: the current owner's Access refuses AccessAudio, or AccessNetwork for an http(s) source; or, on the web, the browser refused to play before a user gesture.
	AudioNotAllowed AudioError = driver.AudioNotAllowed
	// AudioNetwork: the source could not be fetched.
	AudioNetwork AudioError = driver.AudioNetwork
	// AudioDecode: the source is in a format the platform cannot read.
	AudioDecode AudioError = driver.AudioDecode
	// AudioNotSupported: the source is none the platform plays, such as one with neither a URI nor bytes.
	AudioNotSupported AudioError = driver.AudioNotSupported
	// AudioQuotaExceeded: a sound would exceed an encoded size, duration, sound count, or decoded size limit.
	AudioQuotaExceeded AudioError = driver.AudioQuotaExceeded
	// AudioUnavailable: the platform plays no audio (Env.CanPlayAudio).
	AudioUnavailable AudioError = driver.AudioUnavailable
	// AudioFailed: the platform failed otherwise, such as a player whose output went away.
	AudioFailed AudioError = driver.AudioFailed
	// AudioClosed: the sound was closed before Replace read its new audio.
	AudioClosed AudioError = "closed"
	// AudioSuperseded: a later Replace of the same sound took this one's place.
	AudioSuperseded AudioError = "superseded"
)

func (e AudioError) Error() string { return "nsgo: audio: " + string(e) }

// audioFailure is an AudioError with what happened in words, and the failure under it, such as Access's refusal, an *Error.
type audioFailure struct {
	code    AudioError
	message string
	cause   error
}

func (f *audioFailure) Error() string { return f.code.Error() + ": " + f.message }

func (f *audioFailure) Unwrap() []error {
	if f.cause == nil {
		return []error{f.code}
	}
	return []error{f.code, f.cause}
}

// audioFail is code with message, code alone when message is empty.
func audioFail(code AudioError, message string) error {
	if message == "" {
		return code
	}
	return &audioFailure{code: code, message: message}
}

// AudioPlayerState is where an AudioPlayer is, as the core follows it from the platform's events: the core's part of audio.PlayerState, which apps use.
type AudioPlayerState uint8

const (
	// AudioPlayerIdle: nothing asked of it yet.
	AudioPlayerIdle AudioPlayerState = iota
	// AudioPlayerLoading: loading its source, or waiting for data as it plays.
	AudioPlayerLoading
	// AudioPlayerPlaying: playing.
	AudioPlayerPlaying
	// AudioPlayerPaused: loaded, not playing; paused by the app or by the system, as for a call.
	AudioPlayerPaused
	// AudioPlayerEnded: played to its end; Play starts it over.
	AudioPlayerEnded
	// AudioPlayerFailed: it failed and plays nothing until Play or Preload loads it again.
	AudioPlayerFailed
)

// String returns the state's name: idle, loading, playing, paused, ended or failed.
func (s AudioPlayerState) String() string {
	switch s {
	case AudioPlayerLoading:
		return "loading"
	case AudioPlayerPlaying:
		return "playing"
	case AudioPlayerPaused:
		return "paused"
	case AudioPlayerEnded:
		return "ended"
	case AudioPlayerFailed:
		return "failed"
	}
	return "idle"
}

// AudioPlayerOptions are an AudioPlayer's: the core's part of audio.PlayerOptions, which apps use. Its callbacks run on the engine's goroutine, in a later turn than what caused them.
type AudioPlayerOptions struct {
	// LoopStart is where playback returns when looping is enabled. The first pass starts normally. Zero loops the full track.
	LoopStart time.Duration
	// LoopEnd is where a looping player returns to LoopStart, such as the musical end of a track that its encoder padded. Zero, or a value at or before LoopStart or at or past the track's end, loops at the track's end. A player that does not loop plays to the track's end.
	LoopEnd time.Duration
	// OnLoad runs once the player knows its duration, 0 for a stream without one.
	OnLoad func(duration time.Duration)
	// OnProgress receives the position and the duration every ProgressInterval while the player plays, and once more as it pauses or ends. The position goes back only with a seek or a loop starting over.
	OnProgress func(position, duration time.Duration)
	// ProgressInterval is the time between OnProgress calls: 250 milliseconds when 0, and at least 16, as Video's.
	ProgressInterval time.Duration
	// OnBuffer receives whether playback waits for data.
	OnBuffer func(buffering bool)
	// OnPause runs when the player pauses, with AudioPauseApp for the app's Pause or AudioPauseSystem when the system paused it (an interruption, audio focus loss, lost route, or leaving the foreground).
	OnPause func(reason AudioPauseReason)
	// OnEnd runs each time the player plays to its end; never while it loops.
	OnEnd func()
	// OnError receives why the player failed, an AudioError.
	OnError func(err error)
	// AudioSession is what the player does to other apps' audio while it plays: by default it mixes with them and, on iOS, the Ring/Silent switch silences it; with AudioSessionPlayback or AudioSessionMixWithOthers it plays in silent mode, the first pausing other apps' audio.
	AudioSession AudioSession
}

// AudioInterruptionKind says whether a system audio interruption began or ended: the core's part of audio.InterruptionKind, which apps use.
type AudioInterruptionKind uint8

const (
	// AudioInterruptionBegan: the system interrupted audio (a call, Siri, audio focus loss, or a browser interruption).
	AudioInterruptionBegan AudioInterruptionKind = iota + 1
	// AudioInterruptionEnded: the interruption ended; AudioInterruption.ShouldResume says the system advises resuming playback.
	AudioInterruptionEnded
)

// String returns "began", "ended", or "none".
func (k AudioInterruptionKind) String() string {
	switch k {
	case AudioInterruptionBegan:
		return "began"
	case AudioInterruptionEnded:
		return "ended"
	}
	return "none"
}

// AudioInterruption reports a system audio interruption: the core's part of audio.Interruption, which apps use.
type AudioInterruption struct {
	Kind AudioInterruptionKind
	// ShouldResume is true on AudioInterruptionEnded when the system advises resuming playback.
	ShouldResume bool
}

// AudioRouteChange reports why the system's audio output route changed: the core's part of audio.RouteChange, which apps use.
type AudioRouteChange uint8

const (
	// AudioRouteDeviceUnavailable: the active output device went away (headphones unplugged, Bluetooth disconnected, or Android becoming noisy).
	AudioRouteDeviceUnavailable AudioRouteChange = iota + 1
	// AudioRouteNewDevice: a new audio output device became available or the default output changed.
	AudioRouteNewDevice
)

// String returns "device-unavailable", "new-device", or "none".
func (c AudioRouteChange) String() string {
	switch c {
	case AudioRouteDeviceUnavailable:
		return "device-unavailable"
	case AudioRouteNewDevice:
		return "new-device"
	}
	return "none"
}

// AudioPauseReason says why an AudioPlayer paused: the core's part of audio.PauseReason, which apps use.
type AudioPauseReason uint8

const (
	// AudioPauseApp: the app paused the player.
	AudioPauseApp AudioPauseReason = iota + 1
	// AudioPauseSystem: the system paused the player (an interruption, audio focus loss, lost route, or leaving the foreground).
	AudioPauseSystem
)

// String returns "app", "system", or "none".
func (r AudioPauseReason) String() string {
	switch r {
	case AudioPauseApp:
		return "app"
	case AudioPauseSystem:
		return "system"
	}
	return "none"
}

// audioIDs numbers sounds and players for the whole process, so a late event of one that closed finds no other.
var audioIDs atomic.Uint32

// SoundLimits sets an engine's limits for audio.Sound. A zero field takes the default. The load budgets cover every surface of the engine.
type SoundLimits struct {
	MaxEncodedBytes int64         // 8 MiB for one encoded sound
	MaxDuration     time.Duration // 5 seconds for one decoded sound
	MaxSounds       int           // 64 loaded or loading sources
	MaxDecodedBytes int64         // 16 MiB of decoded sound across sources
	MaxPlaybacks    int           // 32 simultaneous playbacks per native output
}

var defaultSoundLimits = SoundLimits{
	MaxEncodedBytes: driver.MaxSoundBytes,
	MaxDuration:     driver.MaxSoundDuration,
	MaxSounds:       driver.MaxSounds,
	MaxDecodedBytes: driver.MaxDecodedBytes,
	MaxPlaybacks:    driver.MaxSoundVoices,
}

// SetSoundLimits implements audio.SetSoundLimits. Restricted scopes cannot change the engine's limits.
func (cx *Scope) SetSoundLimits(limits SoundLimits) error {
	if accessOf(cx.current()) != nil || accessOf(cx) != nil {
		return audioFail(AudioNotAllowed, "sound limits are set by the Go app")
	}
	if limits.MaxEncodedBytes < 0 || limits.MaxDuration < 0 || limits.MaxSounds < 0 || limits.MaxDecodedBytes < 0 || limits.MaxPlaybacks < 0 {
		return audioFail(AudioNotSupported, "sound limits must be positive or zero for the default")
	}
	limits.MaxEncodedBytes = cmp.Or(limits.MaxEncodedBytes, defaultSoundLimits.MaxEncodedBytes)
	limits.MaxDuration = cmp.Or(limits.MaxDuration, defaultSoundLimits.MaxDuration)
	limits.MaxSounds = cmp.Or(limits.MaxSounds, defaultSoundLimits.MaxSounds)
	limits.MaxDecodedBytes = cmp.Or(limits.MaxDecodedBytes, defaultSoundLimits.MaxDecodedBytes)
	limits.MaxPlaybacks = cmp.Or(limits.MaxPlaybacks, defaultSoundLimits.MaxPlaybacks)
	cx.rt.audioState().limits = limits
	return nil
}

// audioState is an engine's sounds, players and audio event observers.
type audioState struct {
	rt *runtime
	// buffers are the decoded sounds and those decoding that a load of the same surface and source shares: the newest of each source, as a Replace reads a URI again.
	buffers map[soundKey]*soundBuffer
	limits  SoundLimits
	// Restricted scopes retain their own default count and decoded-byte limits within the engine's total budget.
	decoded, restrictedDecoded int64
	restrictedSounds           int
	// sounds and players are what the platform may report of, by ID: sounds holds every buffer, those a Replace retired too.
	sounds  map[uint32]*soundBuffer
	players map[uint32]*AudioPlayer
	// monoTrees tracks which surfaces have been synced with runtime.audioMono.
	monoTrees map[*Tree]bool
	// observed tracks which surfaces have been asked to report system audio events.
	observed map[*Tree]bool
	// allowed reports whether the platform currently allows audio output (false on the web until a trusted gesture).
	allowed *Signal[bool]
	// otherAudio reports whether another app is playing audio the system advises silencing background music for.
	otherAudio *Signal[bool]
	// outputDevicesRev increments when the output device list changes so reactive readers of AudioOutputDevices re-run.
	outputDevicesRev *Signal[uint64]
	// readOutputDevices is installed on first AudioOutputDevices / OnAudioOutputDevicesChange / SetAudioOutputDevice call so apps without output-device queries link no backend device provider.
	readOutputDevices func(*Tree) ([]AudioOutputDevice, error)
	// pushedOutputDevices stores the last backend-pushed device snapshot (used on Android and nsgotest).
	pushedOutputDevices []AudioOutputDevice
	hasPushedDevices    bool
	// lastOutputDevices is the list readers last saw; a change event that leaves it equal wakes no one.
	lastOutputDevices    []AudioOutputDevice
	hasLastOutputDevices bool
	// outputDevice is the preferred output device ID for sounds and players; outputDeviceTrees tracks synced surfaces.
	outputDevice      string
	outputDeviceTrees map[*Tree]string
	// outputSets tracks open pull PCM outputs per owning scope so Close can detach from any goroutine without mutating Scope.cleanups.
	outputSets map[*Scope]*audioOutputSet
	// Listeners for audio system events, owned directly by the scope passed to the registration function.
	interruptions        []*audioInterruptionHandler
	routeChanges         []*audioRouteHandler
	otherAudioHandlers   []*audioOtherHandler
	allowedHandlers      []*audioAllowedHandler
	outputDeviceHandlers []*audioOutputDevicesHandler
}

type audioInterruptionHandler struct {
	owner *Scope
	fn    func(AudioInterruption)
}

type audioRouteHandler struct {
	owner *Scope
	fn    func(AudioRouteChange)
}

type audioOtherHandler struct {
	owner *Scope
	fn    func(bool)
}

type audioAllowedHandler struct {
	owner   *Scope
	fn      func()
	cleanup *cleanup
}

type audioOutputDevicesHandler struct {
	owner *Scope
	fn    func([]AudioOutputDevice)
}

// SetAudioMonoOutput implements audio.SetMonoOutput.
func (cx *Scope) SetAudioMonoOutput(on bool) {
	if cx == nil || cx.rt == nil || cx.denied(serviceAudio, "") {
		return
	}
	cx.rt.audioMono.Store(on)
	st := cx.rt.audioState()
	if t := cx.tree(); t != nil && Untracked(cx, cx.Env().CanPlayAudio) {
		st.sendMono(t, on)
	}
	for t, sent := range st.monoTrees {
		if sent != on {
			st.sendMono(t, on)
		}
	}
}

// AudioMonoOutput implements audio.MonoOutput: it reports whether the engine's audio output is mono.
func (cx *Scope) AudioMonoOutput() bool {
	if cx == nil || cx.rt == nil || cx.denied(serviceAudio, "") {
		return false
	}
	return cx.rt.audioMono.Load()
}

func (st *audioState) syncMono(t *Tree) {
	if t == nil || t.root.Disposed() {
		return
	}
	on := st.rt.audioMono.Load()
	sent, ok := st.monoTrees[t]
	if !ok {
		if st.monoTrees == nil {
			st.monoTrees = map[*Tree]bool{}
		}
		st.monoTrees[t] = false
		t.root.addCleanup(func() { delete(st.monoTrees, t) })
	}
	if on && !sent {
		st.sendMono(t, true)
	}
}

func (st *audioState) sendMono(t *Tree, on bool) {
	if t == nil || t.root.Disposed() {
		return
	}
	if st.monoTrees == nil {
		st.monoTrees = map[*Tree]bool{}
	}
	if _, ok := st.monoTrees[t]; !ok {
		t.root.addCleanup(func() { delete(st.monoTrees, t) })
	}
	enableService(t, driver.AudioEnabler.EnableAudio)
	st.monoTrees[t] = on
	t.sendAudio(0, driver.AudioRequest{Command: driver.AudioSetMono, Mono: on})
}

type soundKey struct {
	tree       *Tree
	source     string
	restricted bool
}

func (rt *runtime) audioState() *audioState {
	if rt.audio == nil {
		allowed := true
		otherAudio := false
		if rt.tree != nil {
			allowed = !rt.tree.reported.AudioRequiresGesture
			otherAudio = rt.tree.reported.OtherAudioPlaying
		}
		rt.audio = &audioState{
			rt:               rt,
			buffers:          map[soundKey]*soundBuffer{},
			sounds:           map[uint32]*soundBuffer{},
			players:          map[uint32]*AudioPlayer{},
			observed:         map[*Tree]bool{},
			limits:           defaultSoundLimits,
			allowed:          NewSignal(rt.root, allowed),
			otherAudio:       NewSignal(rt.root, otherAudio),
			outputDevicesRev: NewSignal(rt.root, uint64(0)),
		}
	}
	return rt.audio
}

func (cx *Scope) observeAudio() {
	t := cx.tree()
	if t == nil || t.root.Disposed() {
		return
	}
	st := cx.rt.audioState()
	if st.observed[t] {
		return
	}
	st.observed[t] = true
	t.root.addCleanup(func() { delete(st.observed, t) })
	enableService(t, driver.AudioEnabler.EnableAudio)
	t.sendAudio(0, driver.AudioRequest{Command: driver.AudioObserve})
}

// OnAudioInterruption is the core's part of audio.OnInterruption, which apps use: fn runs on the engine's goroutine while cx lives when the system interrupts audio or the interruption ends.
func (cx *Scope) OnAudioInterruption(fn func(AudioInterruption)) {
	if fn == nil || cx.Disposed() || cx.denied(serviceAudio, "") {
		return
	}
	cx.observeAudio()
	st := cx.rt.audioState()
	h := &audioInterruptionHandler{owner: cx, fn: fn}
	st.interruptions = append(st.interruptions, h)
	cx.addCleanup(func() {
		st.interruptions = slices.DeleteFunc(st.interruptions, func(e *audioInterruptionHandler) bool { return e == h })
	})
}

// OnAudioRouteChange is the core's part of audio.OnRouteChange, which apps use: fn runs on the engine's goroutine while cx lives when the system's audio output route changes (headphones unplugged or a new device).
func (cx *Scope) OnAudioRouteChange(fn func(AudioRouteChange)) {
	if fn == nil || cx.Disposed() || cx.denied(serviceAudio, "") {
		return
	}
	cx.observeAudio()
	st := cx.rt.audioState()
	h := &audioRouteHandler{owner: cx, fn: fn}
	st.routeChanges = append(st.routeChanges, h)
	cx.addCleanup(func() {
		st.routeChanges = slices.DeleteFunc(st.routeChanges, func(e *audioRouteHandler) bool { return e == h })
	})
}

// OtherAudioPlaying is the core's part of audio.OtherAudioPlaying, which apps use: whether another app is playing audio the system advises silencing secondary music for (iOS secondaryAudioShouldBeSilencedHint, Android AudioManager.isMusicActive), false elsewhere. Reading it tracks the state in the current reactive scope.
func (cx *Scope) OtherAudioPlaying() bool {
	if cx.denied(serviceAudio, "") {
		return false
	}
	Untracked(cx, func() bool {
		cx.Env().resolve(driver.EnvLazyAudio)
		return false
	})
	cx.observeAudio()
	return cx.rt.audioState().otherAudio.Get()
}

// OnOtherAudioChange is the core's part of audio.OnOtherAudioChange, which apps use: fn runs on the engine's goroutine while cx lives whenever OtherAudioPlaying changes.
func (cx *Scope) OnOtherAudioChange(fn func(playing bool)) {
	if fn == nil || cx.Disposed() || cx.denied(serviceAudio, "") {
		return
	}
	Untracked(cx, func() bool {
		cx.Env().resolve(driver.EnvLazyAudio)
		return false
	})
	cx.observeAudio()
	st := cx.rt.audioState()
	h := &audioOtherHandler{owner: cx, fn: fn}
	st.otherAudioHandlers = append(st.otherAudioHandlers, h)
	cx.addCleanup(func() {
		st.otherAudioHandlers = slices.DeleteFunc(st.otherAudioHandlers, func(e *audioOtherHandler) bool { return e == h })
	})
}

// AudioAllowed is the core's part of audio.Allowed, which apps use: true at once outside the web; on the web, false until the first trusted user gesture enables audio output. Reading it tracks the state in the current reactive scope.
func (cx *Scope) AudioAllowed() bool {
	if cx.denied(serviceAudio, "") {
		return false
	}
	cx.observeAudio()
	return cx.rt.audioState().allowed.Get()
}

// OnAudioAllowed is the core's part of audio.OnAllowed, which apps use: fn runs once on the engine's goroutine while cx lives once audio output is allowed (in a later turn when already allowed, or after the first trusted user gesture on the web).
func (cx *Scope) OnAudioAllowed(fn func()) {
	if fn == nil || cx.Disposed() || cx.denied(serviceAudio, "") {
		return
	}
	cx.observeAudio()
	st := cx.rt.audioState()
	if st.allowed.GetUntracked() {
		if cx.rt.post != nil {
			cx.Post(fn)
		}
		return
	}
	h := &audioAllowedHandler{owner: cx, fn: fn}
	st.allowedHandlers = append(st.allowedHandlers, h)
	h.cleanup = cx.addCleanup(func() {
		h.cleanup = nil
		h.fn = nil
		st.allowedHandlers = slices.DeleteFunc(st.allowedHandlers, func(e *audioAllowedHandler) bool { return e == h })
	})
}

func (st *audioState) deliverInterruption(ev AudioInterruption) {
	if st.rt.tree == nil || ev.Kind == 0 {
		return
	}
	for _, h := range slices.Clone(st.interruptions) {
		if !h.owner.Disposed() {
			st.rt.tree.within(h.owner, func() { h.fn(ev) })
		}
	}
}

func (st *audioState) deliverRouteChange(change AudioRouteChange) {
	if st.rt.tree == nil || change == 0 {
		return
	}
	for _, h := range slices.Clone(st.routeChanges) {
		if !h.owner.Disposed() {
			st.rt.tree.within(h.owner, func() { h.fn(change) })
		}
	}
}

func (st *audioState) setOtherAudio(playing bool) {
	if st.otherAudio.GetUntracked() == playing {
		return
	}
	st.otherAudio.Set(playing)
	st.notifyOtherAudio(playing)
}

func (st *audioState) notifyOtherAudio(playing bool) {
	if st.rt.tree == nil {
		return
	}
	for _, h := range slices.Clone(st.otherAudioHandlers) {
		if !h.owner.Disposed() {
			st.rt.tree.within(h.owner, func() { h.fn(playing) })
		}
	}
}

func (st *audioState) setAllowed(allowed bool) {
	prev := st.allowed.GetUntracked()
	if prev != allowed {
		st.allowed.Set(allowed)
	}
	if !allowed {
		return
	}
	st.notifyAllowed()
}

func (st *audioState) notifyAllowed() {
	if st.rt.tree == nil || len(st.allowedHandlers) == 0 {
		return
	}
	handlers := st.allowedHandlers
	st.allowedHandlers = nil
	for _, h := range handlers {
		if h.cleanup != nil {
			h.cleanup.remove()
			h.cleanup = nil
		}
	}
	for _, h := range handlers {
		fn := h.fn
		h.fn = nil
		if fn != nil && !h.owner.Disposed() {
			st.rt.tree.within(h.owner, fn)
		}
	}
}

// audioEvent hands a platform's report to the sound, player, or audio event listeners it is of.
func (rt *runtime) audioEvent(ev driver.Event) {
	report, _ := ev.Data.(*driver.AudioEvent)
	if report == nil {
		return
	}
	switch report.Phase {
	case driver.AudioInterrupted:
		if st := rt.audio; st != nil {
			st.deliverInterruption(AudioInterruption{
				Kind:         AudioInterruptionKind(report.Interruption.Kind),
				ShouldResume: report.Interruption.ShouldResume,
			})
		}
		return
	case driver.AudioRouteChanged:
		if st := rt.audio; st != nil {
			st.deliverRouteChange(AudioRouteChange(report.RouteChange))
		}
		return
	case driver.AudioOtherAudio:
		rt.audioState().setOtherAudio(report.OtherAudio)
		return
	case driver.AudioAllowed:
		rt.audioState().setAllowed(true)
		return
	case driver.AudioOutputDevicesChanged:
		if st := rt.audio; st != nil {
			st.handleOutputDevicesChanged(report.Devices)
		}
		return
	}
	st := rt.audio
	if st == nil {
		return
	}
	if b := st.sounds[ev.Count]; b != nil {
		b.event(report)
	} else if p := st.players[ev.Count]; p != nil {
		p.event(report)
	}
}

// sendAudio queues r for sound or player id in t's batch.
func (t *Tree) sendAudio(id uint32, r driver.AudioRequest) {
	t.commands = append(t.commands, driver.MountItem{Kind: driver.ItemAudio, Count: id, Payload: &r})
	t.changed = true
}

// AudioOutputLatency implements audio.OutputLatency. An unavailable route returns zero with known false.
func (cx *Scope) AudioOutputLatency(done func(latency time.Duration, known bool)) {
	if done == nil {
		return
	}
	owner := cx.current()
	t := cx.tree()
	if cx.denied(serviceAudio, "") || t == nil || !Untracked(cx, cx.Env().CanPlayAudio) {
		owner.Post(func() { done(0, false) })
		return
	}
	enableService(t, driver.AudioEnabler.EnableAudio)
	t.request(cx, driver.MountItem{Kind: driver.ItemAudio, Payload: &driver.AudioRequest{Command: driver.AudioReadLatency}}, func(ev driver.Event) {
		if !owner.Disposed() {
			if e, _ := ev.Data.(*driver.AudioEvent); e != nil {
				done(e.Latency, e.Latency > 0)
			}
		}
	})
}

// audioRefusal is AudioNotAllowed when the running owner's or cx's Access refuses audio, or src's URI when it is no bytes the app holds, wrapping the refusal.
func audioRefusal(cx *Scope, src *AudioSource) (func(string) error, error) {
	var err error
	var check func(string) error
	if cx.denied(serviceAudio, "") {
		err = AccessDenied(AccessAudio, "")
	} else if len(src.Data) == 0 {
		if a := combinedAccess(cx); a != nil {
			var resolved string
			resolved, err = resolveSourceWithAccess(a, cx.current(), AccessNetwork, src.URI)
			if err == nil {
				src.URI = resolved
				check = imageSourceCheck(a)
			}
		}
	}
	if err == nil {
		return check, nil
	}
	return nil, &audioFailure{code: AudioNotAllowed, message: err.Error(), cause: err}
}

// audioUnplayable is why cx cannot play src at all, before the platform is asked: refused, no audio on the platform, or no source.
func audioUnplayable(cx *Scope, src *AudioSource) (func(string) error, error) {
	check, err := audioRefusal(cx, src)
	if err != nil {
		return nil, err
	}
	if cx.tree() == nil || !Untracked(cx, cx.Env().CanPlayAudio) {
		return nil, AudioUnavailable
	}
	if src.URI == "" && len(src.Data) == 0 {
		return nil, audioFail(AudioNotSupported, "no source")
	}
	return check, nil
}

// soundBuffer is one sound the platform decoded, or decodes, which the Sounds over it share.
type soundBuffer struct {
	rt *runtime
	id uint32
	// read is the ID it was first loaded under, which orders the reads of one URI.
	read            uint32
	key             soundKey
	source          driver.ImageSource
	loaded          bool
	evicted         bool
	reloading       bool
	maxBytes        int64
	maxDecodedBytes int64
	maxDuration     time.Duration
	duration        time.Duration
	bytes           int64
	// open counts the Sounds over it that are not closed, those in retired too.
	open int
	// retired are the Sounds a Replace moved to other audio, which hold this until its playbacks end.
	retired []*Sound
	// waits are the loads waiting for it to decode.
	waits        []*soundWait
	playbacks    map[uint32]*Playback
	pendingPlays []driver.AudioRequest
}

type soundWait struct {
	soundWaitCausal
	owner  *Scope
	done   func(*Sound, error)
	buffer *soundBuffer
	// into is the Sound a Replace waits for, nil for a LoadSound.
	into    *Sound
	cleanup *cleanup
	// gone says its owner was disposed.
	gone bool
}

// Sound is a short sound decoded into memory, played any number of times, overlapping: the core's part of audio.Sound, which apps use. Its methods are called on the engine's goroutine.
type Sound struct {
	owner  *Scope
	buffer *soundBuffer
	// retired are the buffers it was replaced from whose playbacks still run.
	retired []*soundBuffer
	// replacing is the Replace whose audio still loads.
	replacing *soundWait
	cleanup   *cleanup
	closed    bool
}

// LoadSound has the platform read and decode src into memory once and calls done with the sound or why not, an AudioError: the core's part of audio.LoadSound, which apps use. A source this engine's surface already holds, the same URI or bytes of the same digest, shares its decoded sound. The sound belongs to cx itself rather than the running owner, so loading with the app's scope from a handler keeps it until cx goes or Close is called; done, which runs in a later turn, never runs once cx went.
func (cx *Scope) LoadSound(src AudioSource, done func(*Sound, error)) {
	owner := cx
	if owner.Disposed() {
		return
	}
	fail := func(err error) {
		if done != nil && cx.rt.post != nil {
			owner.Post(func() { done(nil, err) })
		}
	}
	b, err := cx.soundBuffer(src, false)
	if err != nil {
		fail(err)
		return
	}
	if b.ready() {
		s := b.newSound(owner, "")
		if done != nil {
			owner.Post(func() { done(s, nil) })
		}
		return
	}
	w := b.wait(owner, done)
	w.cleanup = owner.addCleanup(func() {
		w.gone = true
		w.done = nil
		w.cleanup = nil
		b.abandoned()
	})
	owner.annotateCleanupSite(w.cleanup, "sound", w.loadSite())
}

// soundBuffer returns the buffer a load of src shares, or a new one the platform is asked to load. With reread it shares none for a URI, whose audio may have changed since it was read.
func (cx *Scope) soundBuffer(src AudioSource, reread bool) (*soundBuffer, error) {
	check, err := audioUnplayable(cx, &src)
	if err != nil {
		return nil, err
	}
	t, st := cx.tree(), cx.rt.audioState()
	// A restricted handler loading with the app's scope, or the app loading with a restricted scope, keeps the default limits.
	restricted := accessOf(cx.current()) != nil || accessOf(cx) != nil
	limits := st.limits
	if restricted {
		limits.MaxEncodedBytes = min(limits.MaxEncodedBytes, driver.MaxSoundBytes)
		limits.MaxDuration = min(limits.MaxDuration, driver.MaxSoundDuration)
		limits.MaxDecodedBytes = min(limits.MaxDecodedBytes, driver.MaxDecodedBytes)
	}
	if int64(len(src.Data)) > limits.MaxEncodedBytes {
		return nil, audioFail(AudioQuotaExceeded, fmt.Sprintf("the sound has %d encoded bytes, above its limit of %d", len(src.Data), limits.MaxEncodedBytes))
	}
	key := soundKey{tree: t, source: "uri:" + src.URI, restricted: restricted}
	if len(src.Data) > 0 {
		sum := driver.Sum256(src.Data)
		key.source, reread = "sha256:"+hex.EncodeToString(sum[:]), false
	}
	if b := st.buffers[key]; b != nil && !reread {
		return b, nil
	}
	if len(st.sounds) >= limits.MaxSounds || restricted && st.restrictedSounds >= driver.MaxSounds {
		return nil, audioFail(AudioQuotaExceeded, "the sound count limit was reached")
	}
	audioSrc := driver.ImageSource{URI: src.URI, Data: src.Data}
	driver.SetImageSourceCheck(&audioSrc, check)
	driver.SetImageSourceReread(&audioSrc, reread)
	id := audioIDs.Add(1)
	b := &soundBuffer{
		rt:              cx.rt,
		id:              id,
		read:            id,
		key:             key,
		source:          audioSrc,
		maxBytes:        limits.MaxEncodedBytes,
		maxDecodedBytes: limits.MaxDecodedBytes,
		maxDuration:     limits.MaxDuration,
	}
	st.sounds[b.id] = b
	if !reread {
		// Loads share a reread source only once it decoded (event), so one that fails leaves them the audio they had.
		st.buffers[key] = b
	}
	if restricted {
		st.restrictedSounds++
	}
	// Each sound and player starts by loading or opening, so the backend links its audio from these alone.
	enableService(t, driver.AudioEnabler.EnableAudio)
	st.syncMono(t)
	st.syncOutputDevice(t)
	t.sendAudio(b.id, driver.AudioRequest{Command: driver.AudioLoad, Source: audioSrc,
		MaxBytes: limits.MaxEncodedBytes, MaxDuration: limits.MaxDuration, MaxDecodedBytes: limits.MaxDecodedBytes})
	return b, nil
}

// ready reports whether the buffer decoded, even if the platform has since let its audio go until the next Play.
func (b *soundBuffer) ready() bool { return b.loaded || b.evicted || b.reloading }

// wait has done called once the buffer decodes or fails.
func (b *soundBuffer) wait(owner *Scope, done func(*Sound, error)) *soundWait {
	w := &soundWait{owner: owner, done: done, buffer: b}
	w.captureSite(b.rt)
	b.waits = append(b.waits, w)
	return w
}

// abandoned drops a load whose loads all went before it decoded.
func (b *soundBuffer) abandoned() {
	if b.ready() {
		return
	}
	for _, w := range b.waits {
		if !w.gone {
			return
		}
	}
	b.drop()
}

// release lets one Sound's hold go: the buffer goes with the last.
func (b *soundBuffer) release() {
	if b.open--; b.open == 0 {
		b.drop()
	}
}

// settle lets go the Sounds that only waited for the buffer's playbacks to end.
func (b *soundBuffer) settle() {
	if len(b.playbacks) > 0 {
		return
	}
	retired := b.retired
	b.retired = nil
	for _, s := range retired {
		s.retired = slices.DeleteFunc(s.retired, func(r *soundBuffer) bool { return r == b })
		b.release()
	}
}

// drop forgets the buffer and has the platform free it.
func (b *soundBuffer) drop() {
	st := b.rt.audioState()
	if st.buffers[b.key] == b {
		delete(st.buffers, b.key)
	}
	if st.sounds[b.id] != b {
		return
	}
	delete(st.sounds, b.id)
	if b.key.restricted {
		st.restrictedSounds--
		st.restrictedDecoded -= b.bytes
	}
	if b.loaded {
		st.decoded -= b.bytes
	}
	for _, w := range b.waits {
		if w.cleanup != nil {
			w.cleanup.remove()
			w.cleanup = nil
		}
	}
	b.waits = nil
	b.source = driver.ImageSource{}
	b.pendingPlays = nil
	b.endPlaybacks()
	if !b.evicted {
		b.key.tree.sendAudio(b.id, driver.AudioRequest{Command: driver.AudioUnload})
	}
}

// trimMemory unloads decoded sound buffers that have no active playbacks,
// keeping open Sound handles intact so a later Play reloads transparently.
func (st *audioState) trimMemory() {
	if st == nil {
		return
	}
	for _, b := range st.sounds {
		if !b.loaded || b.evicted || !b.key.tree.reported.AudioPlaybackControls || len(b.playbacks) > 0 {
			continue
		}
		b.evicted = true
		b.loaded = false
		st.decoded -= b.bytes
		if b.key.restricted {
			st.restrictedDecoded -= b.bytes
		}
		b.bytes = 0
		b.key.tree.sendAudio(b.id, driver.AudioRequest{Command: driver.AudioUnload})
	}
}

// newSound is a Sound over b that owner closes as it goes.
func (b *soundBuffer) newSound(owner *Scope, site string) *Sound {
	s := &Sound{owner: owner, buffer: b}
	b.open++
	s.cleanup = owner.addCleanup(s.Close)
	owner.annotateCleanupSite(s.cleanup, "sound", site)
	return s
}

// event takes the platform's answer to the buffer's load.
func (b *soundBuffer) event(e *driver.AudioEvent) {
	if e.Phase == driver.AudioPlaybackEnded {
		if p := b.playbacks[e.Playback]; p != nil {
			p.finish()
		}
		return
	}
	if b.loaded || b.evicted {
		return
	}
	if b.reloading {
		b.eventReload(e)
		return
	}
	st := b.rt.audioState()
	var err error
	switch e.Phase {
	case driver.AudioLoaded:
		switch {
		case e.Cut || e.Duration > b.maxDuration:
			err = audioFail(AudioQuotaExceeded, fmt.Sprintf("the sound exceeds its duration limit of %s", b.maxDuration))
		case e.Bytes < 0 || e.Bytes > st.limits.MaxDecodedBytes-st.decoded ||
			b.key.restricted && e.Bytes > driver.MaxDecodedBytes-st.restrictedDecoded:
			err = audioFail(AudioQuotaExceeded, "the decoded sound size limit would be exceeded")
		}
	case driver.AudioFailure:
		err = audioFail(AudioError(e.Error), e.Message)
		if e.Error == "" {
			err = audioFail(AudioFailed, e.Message)
		}
	default:
		return
	}
	waits := b.waits
	for _, w := range waits {
		if w.cleanup != nil {
			w.cleanup.remove()
			w.cleanup = nil
		}
	}
	if err != nil {
		b.drop()
		for _, w := range waits {
			w.settled()
			done := w.done
			w.done = nil
			if !w.gone && !w.owner.closing() && done != nil {
				b.key.tree.within(w.owner, func() { done(nil, err) })
			}
		}
		return
	}
	b.loaded, b.duration, b.bytes, b.waits = true, e.Duration, e.Bytes, nil
	// Read once, it comes back after memory pressure (Play) from the caches, as any sound does.
	driver.SetImageSourceReread(&b.source, false)
	if cur := st.buffers[b.key]; cur == nil || cur.read < b.read {
		st.buffers[b.key] = b
	}
	st.decoded += e.Bytes
	if b.key.restricted {
		st.restrictedDecoded += e.Bytes
	}
	// Held through the callbacks: one that closes its Sound leaves the buffer to those after it.
	b.open++
	for _, w := range waits {
		w.settled()
		done := w.done
		w.done = nil
		if w.gone || w.owner.closing() {
			continue
		}
		s := w.into
		if s != nil {
			s.swap(b)
		} else {
			s = b.newSound(w.owner, w.loadSite())
		}
		if done != nil {
			b.key.tree.within(w.owner, func() { done(s, nil) })
		}
	}
	b.release()
}

// settled says the platform answered a Replace, so nothing cancels it any more.
func (w *soundWait) settled() {
	if w.into != nil && w.into.replacing == w {
		w.into.replacing = nil
	}
}

func (b *soundBuffer) eventReload(e *driver.AudioEvent) {
	st := b.rt.audioState()
	var failed bool
	switch e.Phase {
	case driver.AudioLoaded:
		if e.Cut || e.Duration > b.maxDuration ||
			e.Bytes < 0 || e.Bytes > st.limits.MaxDecodedBytes-st.decoded ||
			b.key.restricted && e.Bytes > driver.MaxDecodedBytes-st.restrictedDecoded {
			failed = true
			b.key.tree.sendAudio(b.id, driver.AudioRequest{Command: driver.AudioUnload})
		}
	case driver.AudioFailure:
		failed = true
	default:
		return
	}
	b.reloading = false
	pending := b.pendingPlays
	b.pendingPlays = nil
	if failed {
		b.evicted = true
		b.endPlaybacks()
		return
	}
	b.loaded, b.duration, b.bytes = true, e.Duration, e.Bytes
	st.decoded += e.Bytes
	if b.key.restricted {
		st.restrictedDecoded += e.Bytes
	}
	if b.open == 0 {
		b.drop()
		return
	}
	for _, req := range pending {
		if req.Playback != 0 {
			p := b.playbacks[req.Playback]
			if p == nil {
				continue
			}
			req.Volume, req.Rate, req.Pan = p.volume, p.rate, p.pan
		}
		b.key.tree.sendAudio(b.id, req)
	}
}

// Play starts a playback of the sound, over those playing, within a frame: it is a command in the batch of the turn that calls it. It returns the playback, to change, stop or watch alone; one of a closed sound, one that does not loop and starts at or past the sound's end (SoundVoice.Offset), or one on a backend that cannot address playbacks, is already ended. A playback that cannot be heard, the device muted or one the backend drops at its limit, is no error.
func (s *Sound) Play(v SoundVoice) *Playback {
	p := &Playback{}
	if s == nil || s.closed {
		return p
	}
	b := s.buffer
	if !v.Loop && v.Offset > 0 && v.Offset >= b.duration {
		return p
	}
	volume, rate, pan := soundVolume(v.Volume), soundRate(v.Rate), audioPan(v.Pan)
	if v.Muted {
		volume = 0
	}
	b.key.tree.root.Env().resolve(driver.EnvLazyAudio)
	if b.key.tree.reported.AudioPlaybackControls {
		*p = Playback{sound: b, by: s, id: audioIDs.Add(1), ended: NewSignal(b.rt.root, false), paused: NewSignal(b.rt.root, false), volume: volume, rate: rate, pan: pan}
		if b.playbacks == nil {
			b.playbacks = map[uint32]*Playback{}
		}
		b.playbacks[p.id] = p
	}
	req := driver.AudioRequest{Command: driver.AudioPlay, Playback: p.id, Volume: volume, Rate: rate, Pan: pan, StartAt: v.StartAt, Loop: v.Loop, LoopStart: v.LoopStart, LoopEnd: v.LoopEnd, Position: max(0, v.Offset),
		FadeIn: min(max(v.FadeIn, 0), driver.MaxSoundFadeIn), MaxPlaybacks: b.rt.audioState().limits.MaxPlaybacks, Restricted: b.key.restricted}
	if b.evicted || b.reloading {
		if b.evicted {
			st := b.rt.audioState()
			delete(st.sounds, b.id)
			b.id = audioIDs.Add(1)
			st.sounds[b.id] = b
			b.evicted = false
			b.reloading = true
			b.key.tree.sendAudio(b.id, driver.AudioRequest{
				Command:         driver.AudioLoad,
				Source:          b.source,
				MaxBytes:        b.maxBytes,
				MaxDuration:     b.maxDuration,
				MaxDecodedBytes: b.maxDecodedBytes,
			})
		}
		b.pendingPlays = append(b.pendingPlays, req)
		return p
	}
	b.key.tree.sendAudio(b.id, req)
	return p
}

// Replace has the platform read and decode src and moves the sound to it, for whoever holds the sound, such as an app that reloads its assets while it runs: the core's part of audio.Sound.Replace. It reads a URI again even when it is the one the sound has, and bytes this engine's surface already holds share their decoded sound. Until src decoded the sound plays what it had; then Play and Duration take the new audio, a Voice's Offset, LoopStart and LoopEnd held to its length as to any sound's, and done, when not nil, runs with nil in a later turn. Playbacks already running, looping or paused ones included, play the old audio on until they end or are stopped, by their Playback, Stop or Close; where Play returns no handle to them (Env.AudioPlaybackControls), they stop as the sound moves. Other Sounds of the same source keep the old audio.
//
// When src cannot be read the sound keeps the audio it had and done receives why, an AudioError: as LoadSound's, AudioSuperseded once another Replace is called before this one decoded, or AudioClosed when the sound closes. done runs once, and never once the sound's owner went. While both are held, the old audio and the new count against SoundLimits, which can refuse the new.
func (s *Sound) Replace(src AudioSource, done func(error)) {
	if s == nil {
		return
	}
	if s.closed {
		s.replied(done, audioFail(AudioClosed, "the sound is closed"))
		return
	}
	s.cancelReplace(audioFail(AudioSuperseded, "a later Replace took this one's place"))
	b, err := s.owner.soundBuffer(src, true)
	if err != nil {
		s.replied(done, err)
		return
	}
	if b.ready() {
		s.swap(b)
		s.replied(done, nil)
		return
	}
	s.replacing = b.wait(s.owner, func(_ *Sound, err error) {
		if done != nil {
			done(err)
		}
	})
	s.replacing.into = s
}

// replied calls a Replace's done with err in a later turn.
func (s *Sound) replied(done func(error), err error) {
	if done != nil && s.owner.rt.post != nil {
		s.owner.Post(func() { done(err) })
	}
}

// cancelReplace ends the Replace whose audio still loads with err.
func (s *Sound) cancelReplace(err error) {
	w := s.replacing
	if w == nil {
		return
	}
	s.replacing = nil
	done := w.done
	w.gone, w.done = true, nil
	w.buffer.abandoned()
	s.replied(func(err error) { done(nil, err) }, err)
}

// swap moves the sound to b. The buffer it had goes with its last Sound and the playbacks still running on it.
func (s *Sound) swap(b *soundBuffer) {
	old := s.buffer
	if old == b {
		return
	}
	s.buffer = b
	b.open++
	if len(old.playbacks) > 0 && !slices.Contains(s.retired, old) {
		old.retired = append(old.retired, s)
		s.retired = append(s.retired, old)
		return
	}
	old.release()
}

// Stop stops every playback of the sound's source, and those it started before a Replace.
func (s *Sound) Stop() {
	if !s.closed {
		s.buffer.pendingPlays = nil
		if !s.buffer.evicted {
			s.buffer.key.tree.sendAudio(s.buffer.id, driver.AudioRequest{Command: driver.AudioStop})
		}
		s.buffer.endPlaybacks()
		for _, b := range slices.Clone(s.retired) {
			for _, p := range b.playbacks {
				// Other Sounds may still play that source; what a closed one left is nobody else's to stop.
				if p.by == s || p.by.closed {
					p.Stop()
				}
			}
		}
	}
}

func (b *soundBuffer) endPlaybacks() {
	for _, p := range b.playbacks {
		p.finish()
	}
}

// Duration returns how long the sound plays, the new audio once Replace moved it.
func (s *Sound) Duration() time.Duration { return s.buffer.duration }

// Close lets the sound go, and what it played before a Replace: decoded audio goes with the last Sound over it. Calling it again does nothing.
func (s *Sound) Close() {
	if s.closed {
		return
	}
	s.closed = true
	if s.cleanup != nil {
		s.cleanup.remove()
		s.cleanup = nil
	}
	s.cancelReplace(audioFail(AudioClosed, "the sound was closed"))
	retired := s.retired
	s.retired = nil
	for _, b := range retired {
		b.retired = slices.DeleteFunc(b.retired, func(r *Sound) bool { return r == s })
		b.release()
	}
	s.buffer.release()
}

// audioVolume is a player's v from 0 to 1, 1 for 0 or NaN.
func audioVolume(v float32) float32 {
	if v == 0 || v != v {
		return 1
	}
	return min(max(v, 0), 1)
}

// soundVolume is a sound playback's v from 0 to driver.MaxSoundVolume, 1 for 0 or NaN.
func soundVolume(v float32) float32 {
	if v == 0 || v != v {
		return 1
	}
	return min(max(v, 0), driver.MaxSoundVolume)
}

// soundRate is a sound playback's r from MinSoundRate to MaxSoundRate, 1 for 0 or NaN.
func soundRate(r float32) float32 {
	if r == 0 || r != r {
		return 1
	}
	return min(max(r, MinSoundRate), MaxSoundRate)
}

// audioRate is a player's r from 0.5 to 2, 1 for 0 or NaN.
func audioRate(r float32) float32 {
	if r == 0 || r != r {
		return 1
	}
	return min(max(r, 0.5), 2)
}

// audioPan is p from -1 (full left) to 1 (full right), 0 (center) for NaN or -0.
func audioPan(p float32) float32 {
	if p == 0 || p != p {
		return 0
	}
	return min(max(p, -1), 1)
}

// AudioPlayer plays long audio, streamed and decoded as it plays: the core's part of audio.Player, which apps use. Its methods are called on the engine's goroutine, and all but the getters are commands in the batch of the turn that calls them.
type AudioPlayer struct {
	rt    *runtime
	tree  *Tree
	owner *Scope
	id    uint32
	src   AudioSource
	check func(string) error
	opts  AudioPlayerOptions
	// refused is why the owner's Access refuses it, nil when it does not.
	refused error
	// opened says the platform has it; wanted that Play asked for it to play, with no Pause since; playing that the platform said it plays, and has not paused, ended or failed since.
	opened, wanted, playing, closed bool
	// sought says Seek moved it after it ended.
	sought             bool
	state              AudioPlayerState
	pauseReason        AudioPauseReason
	position, duration time.Duration
	volume, rate       float32
	loop, muted        bool
	// seeks counts the AudioSeeks sent; seen and laps are the Seeks and Laps of the report the position came from last.
	seeks, seen, laps uint32
	plays             []func(error)
	cleanup           *cleanup
}

// NewAudioPlayer makes a player of src, loading nothing until Play or Preload: the core's part of audio.NewPlayer, which apps use. The player belongs to cx itself rather than the running owner, so creating one with the app's scope from a button or row handler keeps it playing after that handler's scope goes, closing only when cx goes or Close is called.
func (cx *Scope) NewAudioPlayer(src AudioSource, opts AudioPlayerOptions) *AudioPlayer {
	owner := cx
	opts.ProgressInterval = videoInterval(opts.ProgressInterval)
	check, refused := audioRefusal(cx, &src)
	p := &AudioPlayer{rt: cx.rt, tree: cx.tree(), owner: owner, id: audioIDs.Add(1), src: src, check: check, opts: opts, refused: refused, volume: 1, rate: 1}
	p.cleanup = owner.addCleanup(p.Close)
	owner.annotateCleanup(p.cleanup, "audio-player")
	return p
}

// unplayable is why the player cannot play at all, before the platform is asked.
func (p *AudioPlayer) unplayable() error {
	if p.refused != nil {
		return p.refused
	}
	if p.tree == nil || !Untracked(p.owner, p.owner.Env().CanPlayAudio) {
		return AudioUnavailable
	}
	if p.src.URI == "" && len(p.src.Data) == 0 {
		return audioFail(AudioNotSupported, "no source")
	}
	return nil
}

// failNow fails the player with err, as the platform would, in a later turn.
func (p *AudioPlayer) failNow(err error, done func(error)) {
	p.state, p.wanted, p.playing = AudioPlayerFailed, false, false
	if p.rt.post == nil {
		return
	}
	p.owner.Post(func() {
		if p.closed {
			return
		}
		if p.opts.OnError != nil {
			p.opts.OnError(err)
		}
		if done != nil && !p.closed {
			done(err)
		}
	})
}

// open has the platform make the player, with what it was given so far.
func (p *AudioPlayer) open() {
	if p.opened {
		return
	}
	p.opened = true
	p.rt.audioState().players[p.id] = p
	audioSrc := driver.ImageSource{URI: p.src.URI, Data: p.src.Data}
	driver.SetImageSourceCheck(&audioSrc, p.check)
	enableService(p.tree, driver.AudioEnabler.EnableAudio)
	p.rt.audioState().syncMono(p.tree)
	p.rt.audioState().syncOutputDevice(p.tree)
	p.tree.sendAudio(p.id, driver.AudioRequest{Command: driver.AudioOpen, Source: audioSrc,
		Volume: p.effectiveVolume(), Rate: p.rate, Loop: p.loop, LoopStart: max(0, p.opts.LoopStart), LoopEnd: max(0, p.opts.LoopEnd), Session: p.opts.AudioSession, ProgressInterval: p.opts.ProgressInterval,
		Position: p.position})
}

func (p *AudioPlayer) send(c driver.AudioCommand) {
	p.tree.sendAudio(p.id, driver.AudioRequest{Command: c})
}

// Play plays the player from where it is, loading it first if needed, and calls done, when not nil, once it plays or with why it cannot, an AudioError. Where the platform plays no audio it fails at once with AudioUnavailable, without asking it.
func (p *AudioPlayer) Play(done func(error)) {
	if p.closed {
		return
	}
	if err := p.unplayable(); err != nil {
		p.failNow(err, done)
		return
	}
	// Playing and not paused since, it plays on; after a Pause the platform has not answered yet, it is asked to play again.
	if p.state == AudioPlayerPlaying && p.wanted {
		if done != nil {
			p.owner.Post(func() {
				if !p.closed {
					done(nil)
				}
			})
		}
		return
	}
	if done != nil {
		p.plays = append(p.plays, done)
	}
	switch p.state {
	case AudioPlayerIdle, AudioPlayerFailed:
		p.state = AudioPlayerLoading
	case AudioPlayerEnded:
		if !p.sought {
			p.position = 0
		}
	}
	p.wanted, p.sought = true, false
	p.open()
	p.send(driver.AudioResume)
}

// Preload has the platform load the player without playing it, so that Play starts at once.
func (p *AudioPlayer) Preload() {
	if p.closed {
		return
	}
	if err := p.unplayable(); err != nil {
		p.failNow(err, nil)
		return
	}
	if p.state != AudioPlayerIdle && p.state != AudioPlayerFailed {
		return
	}
	p.state = AudioPlayerLoading
	p.open()
	p.send(driver.AudioPreload)
}

// Pause pauses the player.
func (p *AudioPlayer) Pause() {
	if p.closed {
		return
	}
	p.wanted = false
	if p.opened {
		p.send(driver.AudioPause)
	}
}

// Seek moves the player to position, clamped to its duration once it is known. Paused, or before it loaded, it applies once the platform can seek, and Play starts from there.
func (p *AudioPlayer) Seek(position time.Duration) {
	if p.closed {
		return
	}
	position = max(position, 0)
	if p.duration > 0 {
		position = min(position, p.duration)
	}
	p.position = position
	if p.state == AudioPlayerEnded {
		p.sought = true
	}
	if p.opened {
		p.seeks++
		p.tree.sendAudio(p.id, driver.AudioRequest{Command: driver.AudioSeek, Position: position})
	}
}

// SetVolume sets the volume, from 0 to 1; 0 is 1, as Video's, and other values are clamped.
func (p *AudioPlayer) SetVolume(v float32) { p.set(audioVolume(v), p.rate, p.loop, p.muted) }

// SetMuted silences or restores the player without changing its volume or playback state.
func (p *AudioPlayer) SetMuted(muted bool) { p.set(p.volume, p.rate, p.loop, muted) }

// SetRate sets the playback speed, from 0.5 to 2; 0 is 1, as Video's, and other values are clamped.
func (p *AudioPlayer) SetRate(r float32) { p.set(p.volume, audioRate(r), p.loop, p.muted) }

// SetLoop repeats playback from the configured LoopStart at LoopEnd or the end, with no OnEnd.
func (p *AudioPlayer) SetLoop(loop bool) { p.set(p.volume, p.rate, loop, p.muted) }

func (p *AudioPlayer) effectiveVolume() float32 {
	if p.muted {
		return 0
	}
	return p.volume
}

func (p *AudioPlayer) set(volume, rate float32, loop, muted bool) {
	if p.closed || volume == p.volume && rate == p.rate && loop == p.loop && muted == p.muted {
		return
	}
	p.volume, p.rate, p.loop, p.muted = volume, rate, loop, muted
	if p.opened {
		p.tree.sendAudio(p.id, driver.AudioRequest{Command: driver.AudioSet, Volume: p.effectiveVolume(), Rate: rate, Loop: loop})
	}
}

// Position returns where the player is, as its last report or seek said.
func (p *AudioPlayer) Position() time.Duration { return p.position }

// Duration returns how long the player plays, 0 until it loaded and for a stream without one.
func (p *AudioPlayer) Duration() time.Duration { return p.duration }

// State returns where the player is.
func (p *AudioPlayer) State() AudioPlayerState { return p.state }

// PauseReason returns why the player paused while in AudioPlayerPaused: AudioPauseApp for the app's Pause, AudioPauseSystem when paused by the system, or zero otherwise (including after Preload).
func (p *AudioPlayer) PauseReason() AudioPauseReason { return p.pauseReason }

// Close stops the player and releases the platform's; its callbacks, Play's among them, never run after it. Calling it again does nothing.
func (p *AudioPlayer) Close() {
	if p.closed {
		return
	}
	p.closed, p.wanted, p.plays = true, false, nil
	if p.cleanup != nil {
		p.cleanup.remove()
		p.cleanup = nil
	}
	if p.opened {
		delete(p.rt.audioState().players, p.id)
		p.send(driver.AudioClose)
	}
	p.src = AudioSource{}
	p.check = nil
	p.opts = AudioPlayerOptions{}
	p.refused = nil
}

// call runs fn under the player's owner while it is open.
func (p *AudioPlayer) call(fn func()) {
	if !p.closed {
		p.tree.within(p.owner, fn)
	}
}

// take takes the position of a report, unless it goes back without a seek or a loop starting over since the last, and reports whether the report came after the last seek.
func (p *AudioPlayer) take(e *driver.AudioEvent) bool {
	if e.Seeks < p.seeks {
		return false
	}
	if e.Duration > 0 {
		p.duration = e.Duration
	}
	fresh := e.Seeks != p.seen || e.Laps != p.laps
	p.seen, p.laps = e.Seeks, e.Laps
	if fresh || e.Position > p.position {
		p.position = e.Position
	}
	if p.duration > 0 {
		p.position = min(p.position, p.duration)
	}
	return true
}

// progressed calls OnProgress with where the player is.
func (p *AudioPlayer) progressed() {
	if f := p.opts.OnProgress; f != nil {
		position, duration := p.position, p.duration
		p.call(func() { f(position, duration) })
	}
}

// event takes a platform's report of the player.
func (p *AudioPlayer) event(e *driver.AudioEvent) {
	if p.closed {
		return
	}
	switch e.Phase {
	case driver.AudioOpened:
		p.duration = e.Duration
		if p.duration > 0 {
			p.position = min(p.position, p.duration)
		}
		if p.state == AudioPlayerLoading && !p.wanted {
			p.state = AudioPlayerPaused
		}
		if f := p.opts.OnLoad; f != nil {
			p.call(func() { f(e.Duration) })
		}
	case driver.AudioPlaying:
		p.state, p.playing, p.pauseReason = AudioPlayerPlaying, true, 0
		plays := p.plays
		p.plays = nil
		for _, done := range plays {
			p.call(func() { done(nil) })
		}
	case driver.AudioPaused:
		if p.state == AudioPlayerEnded || p.state == AudioPlayerFailed {
			return
		}
		reason := AudioPauseReason(e.PauseReason)
		if reason == 0 {
			if p.wanted {
				reason = AudioPauseSystem
			} else {
				reason = AudioPauseApp
			}
		}
		p.state, p.wanted, p.playing, p.pauseReason = AudioPlayerPaused, false, false, reason
		p.take(e)
		p.progressed()
		if f := p.opts.OnPause; f != nil {
			p.call(func() { f(reason) })
		}
	case driver.AudioProgress:
		if p.take(e) {
			p.progressed()
		}
	case driver.AudioBuffer:
		switch {
		case e.Buffering && p.state == AudioPlayerPlaying:
			p.state = AudioPlayerLoading
		case !e.Buffering && p.state == AudioPlayerLoading && p.playing:
			p.state = AudioPlayerPlaying
		}
		if f := p.opts.OnBuffer; f != nil {
			p.call(func() { f(e.Buffering) })
		}
	case driver.AudioEnded:
		p.state, p.wanted, p.playing, p.sought, p.pauseReason = AudioPlayerEnded, false, false, false, 0
		if p.duration > 0 {
			p.position = p.duration
		}
		p.progressed()
		if f := p.opts.OnEnd; f != nil {
			p.call(f)
		}
	case driver.AudioFailure:
		p.state, p.wanted, p.playing, p.pauseReason = AudioPlayerFailed, false, false, 0
		code := AudioError(e.Error)
		if code == "" {
			code = AudioFailed
		}
		err := audioFail(code, e.Message)
		plays := p.plays
		p.plays = nil
		if f := p.opts.OnError; f != nil {
			p.call(func() { f(err) })
		}
		for _, done := range plays {
			p.call(func() { done(err) })
		}
	}
}
