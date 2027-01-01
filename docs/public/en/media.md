---
title: Audio and speech
description: Play sounds and streams, render PCM, record, show what is playing, recognize speech and speak text.
group: Platform features
order: 67
---

For video and the camera, see [Web views, video and camera](web-views.md).

## Audio

`audio.LoadSound` loads a short sound into memory, to play many times at once:

```go
audio.LoadSound(cx, audio.Source{URI: "asset:sounds/click.wav"}, func(click *audio.Sound, err error) {
	if err != nil {
		return
	}
	click.Play(audio.Voice{})                                  // center, full volume, normal rate
	click.Play(audio.Voice{Volume: 0.5, Rate: 1.2, Pan: -0.5}) // overlaps, panned left
})
```

- `audio.Voice` sets each playback's `Volume`, `Rate` and `Pan`, and `Offset` starts it partway into the sound, such as past a cue's leading silence. A `Volume` above 1, up to 4, plays a cue louder than its file, except on Android, which plays at most 1. `FadeIn` ramps it in from silence, so a sound that starts on a loud sample, such as a loop cut at its seam, does not click; 5 to 20 milliseconds is usual, and Android starts it at its volume. `Play` returns an `audio.Playback` handle to adjust settings, `Pause`, `Resume` or `Stop` that playback, and observe `Paused` and `Ended`.
- `audio.SetMonoOutput(cx, true)` mixes sounds, players and `audio.Output` down to mono, summing left and right equally to both channels and ignoring voice pan, and `audio.MonoOutput(cx)` reports whether mono output is on. On Android, a player decodes its source itself while mono is on, so a stream reports no buffering, and a source that decoder cannot open plays in stereo.
- `audio.NewPlayer` streams long audio, with `Play`, `Pause`, `Seek`, `SetVolume`, `SetRate` and `SetMuted`. `PlayerOptions.OnPause` and `Player.PauseReason()` distinguish an app pause (`audio.PauseApp`) from a system pause (`audio.PauseSystem`, such as a phone call or leaving the foreground).
- WAV, AAC and MP3 play on Apple platforms, Windows, Android and the web; Linux uses GStreamer. `cx.Env().CanPlayAudio()` says whether audio works.
- Browsers play only after the user presses something: load ahead, then check `audio.Allowed(cx)` or wait for `audio.OnAllowed(cx, fn)` (true at once outside the web; runs once after the first trusted gesture on the web).

### Interruptions, route changes and other apps' audio

- `audio.OnInterruption(cx, fn)` reports system audio interruptions (`audio.InterruptionBegan` and `audio.InterruptionEnded`, with `ShouldResume`) on iOS, Android and the web.
- `audio.OnRouteChange(cx, fn)` reports output route changes (`audio.DeviceUnavailable` when headphones are unplugged, `audio.NewDevice` when a new output connects or becomes default) on iOS, macOS, Android, Windows and Linux.
- `audio.OtherAudioPlaying(cx)` (reactive) and `audio.OnOtherAudioChange(cx, fn)` report whether another app is playing music on iOS and Android (`false` elsewhere), so a game can mute its soundtrack while keeping sound effects.

### Authenticated and seekable streams

On native targets, `stream.Open` from `github.com/nsgo-dev/nsgo/audio/stream` provides an `Input.Source` for `audio.NewPlayer`. Give it an HTTP `URI` with `Headers` or an `OpenReader` that opens a new seekable reader for each request, such as [`cx.OpenAsset`](files.md#bundled-assets) for a bundled file. When using a reader, set `Name` to include the audio extension and let reads observe their context. Close the input after the player closes or cancel its context. On Android enable `android.loopback_cleartext: true`. The web and mini programs return `stream.ErrUnsupported`.

## Looping audio

`audio.Voice.Loop` repeats a sound, and the voice's `LoopStart` and `LoopEnd` repeat only that part of it, such as a looping effect before the silence its AAC or MP3 encoder added. For music with an intro, set `audio.PlayerOptions.LoopStart` and call `SetLoop(true)`: later passes start there. `LoopEnd` ends each pass early, such as at the musical end of AAC or MP3 music, which the encoder pads. Most platforms loop without a gap.

## Audio timing

`audio.Now(cx)` is the audio clock. Where `audio.CanSchedule(cx)` is true (Apple platforms, Linux, the web), `Voice.StartAt` starts a sound at an exact time. `audio.OutputLatency` reports the output's delay.

## Sound limits

By default a sound holds up to 5 seconds and 8 MiB, with 64 sounds and 32 overlapping playbacks. Raise them with `audio.SetSoundLimits` before loading.

## Replacing a sound

`Sound.Replace` moves a loaded sound to other audio, for whoever holds it, such as when a game reloads its assets as their files change:

```go
click.Replace(audio.Source{URI: "/path/to/click.wav"}, func(err error) {
	if err != nil {
		log.Print(err) // the sound keeps the audio it had
	}
})
```

- A file or URL is read again even when it is the one the sound has. The next `Play` after it decodes plays the new audio, and what already plays, loops included, finishes on the old, except where `Play` returns no live handle, which stops it: call `Stop` and `Play` to switch at once.
- `Duration` is the new audio's, and each `Play`'s regions are held to it: an `Offset` past its end plays nothing unless it loops, a `LoopEnd` past it loops at the end, and a `LoopStart` past it loops from the start.
- Only that `Sound` changes, not others loaded from the same source.
- When two replacements overlap, the later wins and the earlier fails with `audio.Superseded`. Closing the sound fails it with `audio.Closed`.
- The old and the new audio count against the [sound limits](#sound-limits) while both are in memory.

## Pull PCM audio and voice-call routing

`audio.NewOutput` plays Float32 samples your app makes, such as from a decoder, synthesizer, or WebRTC voice track. Its `Render` function runs on the audio thread: fill the buffer quickly, without blocking or allocating.

- Set `OutputConfig.Session` to control the platform audio session (`core.AudioSessionDefault`, `core.AudioSessionMixWithOthers`, `core.AudioSessionPlayback` for iOS background playback, or `core.AudioSessionVoiceChat` for bidirectional voice calls with system echo cancellation).
- Set `OutputConfig.Device` to target a specific output from `audio.OutputDevices(cx)` without changing the system default (supported on macOS, Windows, Linux, Android, and browsers with `AudioContext.setSinkId`). `audio.OnOutputDevicesChange(cx, fn)` watches hot-plug changes, and `audio.SetOutputDevice(cx, id)` directs engine sounds and players, those already playing included; videos and outputs without a `Device` stay on the system default.
- On iOS and Android, call `audio.SetOutputRoute(cx, route)` with `audio.OutputRouteDefault`, `audio.OutputRouteSpeaker`, `audio.OutputRouteEarpiece`, or `audio.OutputRouteBluetooth` to switch voice-call output routes. The speaker replaces only the earpiece: a connected headset goes before it. Other targets return `audio.ErrRouteUnsupported`.

`audio/sequence` prepares the current and next stereo PCM tracks for one `audio.Output`. Set `OutputConfig.Render` to `Mixer.Render` and use `Mixer.Set` to choose gapless playback or an equal-power crossfade in frames, at most half of either track (requiring a known current `Source.Frames`; zero turns a crossfade into a gapless join). If the next track stalls during a fade, the outgoing track holds its level. Use `Track.EnteredFrame` (recorded at the end of a crossfade) with `Output.Position()` to update the current track, and pause the output once the last track ends so later renders do not count as underruns. `sequence.WAV` makes a source from a seekable WAV reader using linear resampling without a low-pass filter.

## Choosing a microphone

`microphone.Devices()` lists inputs on macOS, Windows, Linux, Android, and the web, and `RecordOptions.Device` or `microphone.CaptureFrom(device, rate, samples)` records from one (`WatchDevices` hears hot-plug and default changes):

```go
stop := microphone.WatchDevices(func() {
	inputs := microphone.Devices()
	cx.Post(func() { setInputs(inputs) })
})
cx.Cleanup(stop)
```

`microphone.Capture` and `microphone.CaptureFrom` stream 16-bit mono PCM on macOS, iOS, Windows, Linux, Android (bounded head-drop over the runtime bridge), and the web (`getUserMedia` + `AudioWorklet`, with `ScriptProcessorNode` fallback). iOS lists no per-device inputs (input routing is session-wide). `microphone.RecordWAV` buffers several seconds of audio on desktop and iOS to absorb brief disk stalls; if a longer stall forces audio to be dropped, it writes silence of the same length to preserve timing and reports the lost duration through `Recording.Dropped()`.

## Full-duplex voice I/O (Experimental)

For real-time voice calls (WebRTC, LiveKit, VoIP, or voice assistants), package `github.com/nsgo-dev/nsgo/audio/voice` opens a single synchronized full-duplex Float32 PCM stream with OS-level echo cancellation (AEC), noise suppression (NS), and automatic gain control (AGC) on Tier 1 targets (macOS, iOS, Android, Windows, Linux, and the web):

```go
sess, err := voice.Open(cx, voice.Config{
	SampleRate: 48000,
	OnCapture:  func(samples []float32) { /* send uplink PCM */ },
	OnRender:   func(buf []float32) int { /* fill downlink PCM */ return len(buf) },
	OnInterrupt: func(err error) { /* paused by system; call sess.Start() to resume */ },
})
if err == nil {
	defer sess.Close()
	fmt := sess.Format() // negotiated rate/channels/frame size and actual fmt.Processing.{EchoCancellation,NoiseSuppression,AutoGainControl}
	_ = sess.Start()
}
```

- By default `voice.Open` requests OS 3A (`DisableEchoCancellation`, `DisableNoiseSuppression`, and `DisableAutoGainControl` opt out per stage) and reports which stages are actually active in `Session.Format().Processing`. Platforms without OS 3A (for example Linux without GStreamer `webrtcdsp`, Windows without a Communications AEC APO, or handsets whose Android `AudioEffect` reports unavailable) fall back cleanly to raw full-duplex with the corresponding `Format.Processing` flags `false` so apps can enable software 3A.
- `Session.SetMuted(true)` mutes uplink capture while keeping playback and AEC reference converged; `Session.SetOutputRoute(route)` switches mobile call routing on iOS and Android (`voice.ErrRouteUnsupported` elsewhere).
- Non-Tier-1 targets (tvOS, watchOS, terminal, mini programs, mini games, HarmonyOS) return `voice.ErrUnsupported`. Headless tests drive `audio/voice` with `nsgotest.App.EmitVoiceCapture`, `PullVoiceRender`, `SetVoiceProcessing`, `InterruptVoice`, and `ChangeVoiceRoute`.

## Now Playing

`cx.SetNowPlaying` shows the current track in macOS's Control Center, iOS and tvOS Now Playing (Lock Screen and Control Center), Windows's system media controls, Linux's MPRIS desktop media controls, Android's media controls and the browser's Media Session controls, with its title, artwork, position and rate. Register `cx.OnMediaCommand` to handle the controls your app publishes, and call `cx.ClearNowPlaying()` to remove the session. `cx.Env().CanShowNowPlaying()` reports support. On iOS, declare `UIBackgroundModes: [audio]` and hold a `core.AudioSessionPlayback` audio session to keep playback and Lock Screen controls active in the background. On Android, set `android.media_playback: true` in `nsgo.yaml` to keep playback going in the background: while you publish Now Playing, the app keeps running after its activity closes, and its `audio.Player`s can play, resume and start the next track with the app hidden or the screen locked.

## Speech recognition

`cx.StartSpeech` turns speech into text with the system's recognizer, on macOS, iOS, Android, Windows and some browsers. Declare the microphone and speech permissions.

```go
session, err := cx.StartSpeech(core.SpeechOptions{
	Lang:    "en-US",
	Interim: true,
	OnResult: func(text string, final bool) {
		transcript.Set(text)
	},
})
if err == nil {
	defer session.Stop()
}
```

## Speaking text

`cx.Speak` reads text aloud. Another `Speak` or `cx.StopSpeaking` cuts it off.

```go
cx.Speak("Guten Morgen", core.Voice{Lang: "de-DE", Rate: 0.8}, func(stopped bool, err error) {
	speaking.Set(false)
})
```

- `Rate` and `Pitch` run from 0.5 to 2.
- `cx.Voices("ja", ...)` lists installed voices.
- `cx.Env().CanSpeak()` says whether the platform speaks. Mini programs only speak on WeChat, with a [plugin](building/mini-programs.md#good-to-know).

## Video frames

`core.ExtractVideoFrame` decodes a still frame of a local video file with the platform's own decoder. It needs no view and may run on any goroutine; macOS, iOS, tvOS, Windows, Linux and Android decode, and other targets return `core.ErrVideoFrameUnsupported`:

```go
frame, err := core.ExtractVideoFrame(ctx, path, core.VideoFrameOptions{At: time.Second, MaxEdge: 512})
if err == nil {
	thumbnail.Set(frame.Image)
}
```

- `At` is the frame's position, zero or less the first frame and a position past the end the last; `MaxEdge` bounds the image's longer side in pixels, zero keeping the video's size.
- `VideoFrame` carries the upright `Image`, the video's display `Width` and `Height` before `MaxEdge` scaled them, and its `Duration` (0 when unknown).
- A file with no decodable video answers `core.ErrNoVideoFrame`.
