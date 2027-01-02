//go:build linux && !android

package linux

import (
	"context"
	_ "embed"
	"encoding/base64"
	"encoding/binary"
	"errors"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"sync"
	"syscall"
	"testing"
	"time"
	"unsafe"

	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/internal/driver"
)

// The encoded fixtures contain 1.2 seconds of mono silence at 44.1 kHz.
//
//go:embed testdata/audio/silence.m4a
var silentAAC []byte

//go:embed testdata/audio/silence.mp3
var silentMP3 []byte

func audioTestWAV(duration time.Duration) []byte {
	const rate = 8000
	samples := int(duration.Seconds() * rate)
	data := make([]byte, 44+2*samples)
	copy(data, "RIFF")
	binary.LittleEndian.PutUint32(data[4:], uint32(len(data)-8))
	copy(data[8:], "WAVEfmt ")
	binary.LittleEndian.PutUint32(data[16:], 16)
	binary.LittleEndian.PutUint16(data[20:], 1)
	binary.LittleEndian.PutUint16(data[22:], 1)
	binary.LittleEndian.PutUint32(data[24:], rate)
	binary.LittleEndian.PutUint32(data[28:], 2*rate)
	binary.LittleEndian.PutUint16(data[32:], 2)
	binary.LittleEndian.PutUint16(data[34:], 16)
	copy(data[36:], "data")
	binary.LittleEndian.PutUint32(data[40:], uint32(2*samples))
	return data
}

func audioTestSources(t *testing.T) map[string]core.AudioSource {
	t.Helper()
	mp3 := filepath.Join(t.TempDir(), "silence.mp3")
	if err := os.WriteFile(mp3, silentMP3, 0o600); err != nil {
		t.Fatal(err)
	}
	return map[string]core.AudioSource{
		"WAV bytes":    {Data: audioTestWAV(1200 * time.Millisecond)},
		"AAC data URL": {URI: "data:audio/mp4;base64," + base64.StdEncoding.EncodeToString(silentAAC)},
		"MP3 file":     {URI: mp3},
	}
}

// requireAudio skips t where GStreamer is unavailable, or fails it with NSGO_REQUIRE_AUDIO=1, which CI sets where it installs GStreamer.
func requireAudio(t *testing.T, available bool) {
	t.Helper()
	if available {
		return
	}
	if os.Getenv("NSGO_REQUIRE_AUDIO") == "1" {
		t.Fatal("GStreamer audio is required but unavailable")
	}
	t.Skip("GStreamer audio is unavailable")
}

func audioTestWindow(t *testing.T) (*window, *core.Scope) {
	t.Helper()
	scope := make(chan *core.Scope, 1)
	w := startTestWindow(t, func(cx *core.Scope) core.Node {
		scope <- cx
		return core.View{}
	}, Options{Title: t.Name(), Width: 200, Height: 100})
	cx := awaitAudio(t, scope)
	// The window's environment reports no audio until the app first asks for it (driver.EnvLazyAudio), so ask as an app does.
	playable := make(chan bool, 1)
	cx.Post(func() { playable <- cx.Env().CanPlayAudio() })
	requireAudio(t, awaitAudio(t, playable))
	w.onLoop(t, func() {
		if w.audio != nil {
			t.Error("the idle window opened audio")
		}
	})
	return w, cx
}

func awaitAudio[T any](t *testing.T, ch <-chan T) T {
	t.Helper()
	select {
	case v := <-ch:
		return v
	case <-time.After(7 * time.Second):
		t.Fatal("audio did not report a result")
		var zero T
		return zero
	}
}

func TestLinuxAudioSounds(t *testing.T) {
	w, cx := audioTestWindow(t)
	type result struct {
		sound *core.Sound
		err   error
	}
	loaded := make(chan result, 1)
	load := func(source core.AudioSource) result {
		cx.Post(func() { cx.LoadSound(source, func(s *core.Sound, err error) { loaded <- result{s, err} }) })
		return awaitAudio(t, loaded)
	}
	for name, source := range audioTestSources(t) {
		got := load(source)
		if got.err != nil || got.sound.Duration() < time.Second {
			t.Fatalf("%s: sound=%v error=%v", name, got.sound, got.err)
		}
		w.onLoop(t, func() {
			if w.audio.mixer != nil {
				t.Error("loading a sound opened the output")
			}
		})
		cx.Post(func() {
			got.sound.Play(core.SoundVoice{Volume: 0.3})
			got.sound.Play(core.SoundVoice{Volume: 0.2, Rate: 1.5, Pan: -0.5})
		})
		w.engine.Sync()
		deadline := time.Now().Add(2 * time.Second)
		for {
			count := 0
			w.onLoop(t, func() {
				if m := w.audio.mixer; m != nil {
					count = len(m.voicesSnapshot())
				}
			})
			if count == 2 {
				break
			}
			if time.Now().After(deadline) {
				t.Fatal("two concurrent playbacks did not reach the mixer")
			}
			time.Sleep(10 * time.Millisecond)
		}
		cx.Post(func() { got.sound.Stop(); got.sound.Close() })
		w.engine.Sync()
		w.onLoop(t, func() {
			if len(w.audio.sounds) != 0 || w.audio.mixer == nil || len(w.audio.mixer.voicesSnapshot()) != 0 {
				t.Error("stopping and closing the sound left audio behind")
			}
		})
		// Exercise a fresh output for each format.
		w.onLoop(t, func() {
			if m := w.audio.mixer; m != nil {
				m.close()
				w.audio.mixer = nil
			}
		})
	}
	for _, tt := range []struct {
		data []byte
		want core.AudioError
	}{
		{[]byte("not audio"), core.AudioDecode},
		{audioTestWAV(6 * time.Second), core.AudioQuotaExceeded},
	} {
		if got := load(core.AudioSource{Data: tt.data}); !errors.Is(got.err, tt.want) {
			t.Fatalf("audio error %v, want %v", got.err, tt.want)
		}
	}
	large := filepath.Join(t.TempDir(), "oversized.wav")
	f, err := os.Create(large)
	if err != nil {
		t.Fatal(err)
	}
	err = f.Truncate(driver.MaxSoundBytes + 1)
	f.Close()
	if err != nil {
		t.Fatal(err)
	}
	if got := load(core.AudioSource{URI: large}); !errors.Is(got.err, core.AudioQuotaExceeded) {
		t.Fatalf("oversized sound error %v, want %v", got.err, core.AudioQuotaExceeded)
	}
	set := make(chan error, 1)
	cx.Post(func() { set <- cx.SetSoundLimits(core.SoundLimits{MaxDuration: 10 * time.Second}) })
	if err := awaitAudio(t, set); err != nil {
		t.Fatal(err)
	}
	if got := load(core.AudioSource{Data: audioTestWAV(6 * time.Second)}); got.err != nil || got.sound.Duration() < 6*time.Second-time.Millisecond {
		t.Fatalf("sound within a raised duration limit: sound=%v error=%v", got.sound, got.err)
	}
}

func TestLinuxAudioMixerOutput(t *testing.T) {
	w, _ := audioTestWindow(t)
	var mixer *soundMixer
	var sink uintptr
	w.onLoop(t, func() {
		mixer = soundMixerTo("appsink name=output max-buffers=4 drop=true")
		if mixer != nil {
			sink = gstBinGetByName(mixer.pipeline, cstr("output"))
		}
	})
	if mixer == nil || sink == 0 {
		t.Fatal("the native mixer did not open its test output")
	}
	defer w.onLoop(t, func() { gstObjectUnref(sink); mixer.close() })

	pcm := make([]byte, soundRate*soundFrameBytes/10)
	for at := 0; at < len(pcm); at += 4 {
		binary.LittleEndian.PutUint32(pcm[at:], math.Float32bits(0.25))
	}
	hear := func(left, right float32) {
		t.Helper()
		deadline := time.Now().Add(3 * time.Second)
		for time.Now().Before(deadline) {
			w.onLoop(t, func() {
				if message := mixer.checkOutput(); message != "" {
					t.Error(message)
				}
				mixer.sweep(time.Now(), 0)
				mixer.startPending()
				mixer.feed(time.Now())
			})
			sample := gstAppSinkTryPullSample(sink, uint64(20*time.Millisecond))
			if sample == 0 {
				continue
			}
			b := gstSampleGetBuffer(sample)
			var data [8]byte
			copied := gstBufferExtract(b, 0, unsafe.Pointer(&data[0]), 8)
			gstMiniObjectUnref(sample)
			l := math.Float32frombits(binary.LittleEndian.Uint32(data[:4]))
			r := math.Float32frombits(binary.LittleEndian.Uint32(data[4:]))
			if copied == 8 && math.Abs(float64(l-left)) < 0.02 && math.Abs(float64(r-right)) < 0.02 {
				return
			}
		}
		t.Fatalf("mixer did not output the expected samples (%f, %f)", left, right)
	}
	for range 3 {
		w.onLoop(t, func() {
			mixer.play(soundPlayback{id: 1, pcm: pcm, volume: 1, rate: 1})
			mixer.play(soundPlayback{id: 2, pcm: pcm, volume: 1, rate: 1})
		})
		hear(0.5, 0.5)
		hear(0, 0)
	}
	// Full pans silence the far channel and leave the near one at its level.
	w.onLoop(t, func() { mixer.play(soundPlayback{id: 1, pcm: pcm, volume: 1, rate: 1, pan: 1}) })
	hear(0, 0.25)
	hear(0, 0)
	w.onLoop(t, func() { mixer.play(soundPlayback{id: 1, pcm: pcm, volume: 1, rate: 1, pan: -1}) })
	hear(0.25, 0)
	hear(0, 0)
	// A volume above 1 amplifies the voice past the sound's own level, as the audiomixer pad's volume runs to 10.
	w.onLoop(t, func() { mixer.play(soundPlayback{id: 1, pcm: pcm, volume: 1.3, rate: 1}) })
	hear(0.325, 0.325)
	hear(0, 0)

	// A looping 100 ms voice still sounds after a second, past what its first fill queued, until its sound stops.
	w.onLoop(t, func() { mixer.play(soundPlayback{id: 3, playback: 200, pcm: pcm, volume: 1, rate: 1, loop: true}) })
	hear(0.25, 0.25)
	for until := time.Now().Add(time.Second); time.Now().Before(until); time.Sleep(20 * time.Millisecond) {
		w.onLoop(t, func() { mixer.feed(time.Now()) })
	}
	hear(0.25, 0.25)
	// A rate change reconnects the looping voice mid-copy, and it keeps repeating.
	w.onLoop(t, func() {
		mixer.control(3, &driver.AudioRequest{Command: driver.AudioPlaybackSet, Playback: 200, Volume: 1, Rate: 2})
		if v := mixer.voicesSnapshot(); len(v) != 1 || !v[0].play.loop || v[0].play.rate != 2 {
			t.Error("a rate change dropped the looping voice")
		}
	})
	for until := time.Now().Add(time.Second); time.Now().Before(until); time.Sleep(20 * time.Millisecond) {
		w.onLoop(t, func() { mixer.feed(time.Now()) })
	}
	hear(0.25, 0.25)
	w.onLoop(t, func() {
		mixer.sweep(time.Now(), 3)
		if len(mixer.voicesSnapshot()) != 0 {
			t.Error("stopping the sound kept its looping voice")
		}
	})
	hear(0, 0)

	// Distinct halves reveal a rate change that restarts the source.
	pcm = make([]byte, 4*soundRate*soundFrameBytes)
	for at := 0; at < len(pcm); at += 4 {
		level := float32(0.125)
		if at >= len(pcm)/2 {
			level = 0.25
		}
		binary.LittleEndian.PutUint32(pcm[at:], math.Float32bits(level))
	}
	var endedMu sync.Mutex
	var ended []uint32
	endedContains := func(pb uint32) bool {
		endedMu.Lock()
		defer endedMu.Unlock()
		return slices.Contains(ended, pb)
	}
	w.onLoop(t, func() {
		mixer.setEnded(func(_, playback uint32) {
			endedMu.Lock()
			ended = append(ended, playback)
			endedMu.Unlock()
		})
		mixer.play(soundPlayback{id: 3, playback: 201, pcm: pcm, volume: 1, rate: 1})
	})
	hear(0.125, 0.125)
	w.onLoop(t, func() {
		mixer.play(soundPlayback{id: 3, playback: 202, pcm: pcm, rate: 1, startAt: time.Now().Add(time.Minute)})
		mixer.control(3, &driver.AudioRequest{Command: driver.AudioPlaybackStop, Playback: 202})
		voices := mixer.voicesSnapshot()
		if !endedContains(202) || !slices.ContainsFunc(voices, func(voice soundVoice) bool {
			return voice.play.id == 3 && voice.play.playback == 201
		}) {
			t.Errorf("stopping a pending playback affected its sibling: ended=%v voices=%d", ended, len(voices))
		}
		mixer.control(3, &driver.AudioRequest{Command: driver.AudioPlaybackSet, Playback: 201, Rate: 1})
	})
	hear(0, 0)
	w.onLoop(t, func() {
		mixer.control(3, &driver.AudioRequest{Command: driver.AudioPlaybackSet, Playback: 201, Volume: 0.5, Rate: 1})
	})
	hear(0.125, 0.125)
	w.onLoop(t, func() {
		mixer.control(3, &driver.AudioRequest{Command: driver.AudioPlaybackSet, Playback: 201, Volume: 0.5, Rate: 2})
	})
	deadline := time.Now().Add(1800 * time.Millisecond)
	finished, restartedFrames := false, 0
	for !finished && time.Now().Before(deadline) {
		w.onLoop(t, func() {
			if message := mixer.checkOutput(); message != "" {
				t.Error(message)
			}
			mixer.sweep(time.Now(), 0)
			mixer.sync()
			finished = endedContains(201)
		})
		sample := gstAppSinkTryPullSample(sink, uint64(20*time.Millisecond))
		if sample == 0 {
			continue
		}
		buffer := gstSampleGetBuffer(sample)
		data := make([]byte, gstBufferGetSize(buffer))
		if len(data) > 0 {
			gstBufferExtract(buffer, 0, unsafe.Pointer(&data[0]), uintptr(len(data)))
		}
		gstMiniObjectUnref(sample)
		for frame := 0; frame+soundFrameBytes <= len(data); frame += soundFrameBytes {
			level := math.Float32frombits(binary.LittleEndian.Uint32(data[frame:]))
			if math.Abs(float64(level-0.0625)) < 0.005 {
				restartedFrames++
			}
		}
	}
	if !finished || restartedFrames > soundRate/20 {
		t.Fatalf("rate change completion=%v, replayed prefix frames=%d", finished, restartedFrames)
	}
	w.onLoop(t, func() {
		for playback := uint32(300); playback < 300+driver.MaxSoundVoices+1; playback++ {
			mixer.play(soundPlayback{id: 4, playback: playback, pcm: pcm, rate: 1})
		}
		if voices := mixer.voicesSnapshot(); !endedContains(300) || len(voices) != driver.MaxSoundVoices {
			t.Error("the oldest playback was not retired at the native limit")
		}
		mixer.sweep(time.Now(), 4)
	})

	// A raised limit keeps more voices, restricted playbacks stay within the default cap among themselves, and a lowered limit stops the oldest.
	const raised = driver.MaxSoundVoices + 8
	w.onLoop(t, func() {
		defer mixer.sweep(time.Now(), 3)
		for range raised {
			mixer.play(soundPlayback{id: 3, pcm: pcm, volume: 0.01, rate: 1, limit: raised})
		}
		if voices := mixer.voicesSnapshot(); len(voices) != raised {
			t.Errorf("voices at a raised limit = %d, want %d", len(voices), raised)
			return
		}
		for range driver.MaxSoundVoices + 1 {
			mixer.play(soundPlayback{id: 3, pcm: pcm, volume: 0.01, rate: 1, limit: raised * 2, restricted: true})
		}
		voices := mixer.voicesSnapshot()
		restricted := 0
		for _, v := range voices {
			if v.play.restricted {
				restricted++
			}
		}
		if restricted != driver.MaxSoundVoices || len(voices) != raised+driver.MaxSoundVoices {
			t.Errorf("restricted voices = %d of %d, want %d of %d", restricted, len(voices), driver.MaxSoundVoices, raised+driver.MaxSoundVoices)
			return
		}
		mixer.play(soundPlayback{id: 3, pcm: pcm, volume: 0.01, rate: 1, limit: 4})
		if voices := mixer.voicesSnapshot(); len(voices) != 4 {
			t.Errorf("voices after lowering the limit = %d, want 4", len(voices))
			return
		}
	})
}

// TestLinuxAudioMixerFadesIn plays a voice of one level with a 10 ms fade-in into the mixer's test output and checks that from its first sample the output rises linearly from silence to that level over 10 ms and then holds it, once, looping a sound shorter than the fade, and looping a region of one.
func TestLinuxAudioMixerFadesIn(t *testing.T) {
	w, _ := audioTestWindow(t)
	const ramp = soundRate / 100 // 10 ms
	for _, tc := range []struct {
		name             string
		frames           int
		loop             bool
		loopFrom, loopTo int
	}{
		{"once", soundRate / 2, false, 0, 0},
		{"looping a shorter sound", soundRate / 250, true, 0, 0},
		// The fade runs through the first pass and around the region, the middle half of the sound, ending inside it.
		{"looping a shorter region", soundRate / 250, true, soundRate / 1000, 3 * soundRate / 1000},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var mixer *soundMixer
			var sink uintptr
			w.onLoop(t, func() {
				mixer = soundMixerTo("appsink name=output")
				if mixer != nil {
					mixer.sync()
					sink = gstBinGetByName(mixer.pipeline, cstr("output"))
				}
			})
			if mixer == nil || sink == 0 {
				t.Fatal("the native mixer did not open its test output")
			}
			defer w.onLoop(t, func() { gstObjectUnref(sink); mixer.close() })
			pcm := make([]byte, tc.frames*soundFrameBytes)
			for at := 0; at < len(pcm); at += 4 {
				binary.LittleEndian.PutUint32(pcm[at:], math.Float32bits(0.25))
			}
			w.onLoop(t, func() {
				mixer.play(soundPlayback{id: 1, pcm: pcm, volume: 1, rate: 1, loop: tc.loop, loopFrom: tc.loopFrom, loopTo: tc.loopTo,
					fade: driver.SoundFadeFrames(10*time.Millisecond, soundRate, 1)})
			})
			// The output's left channel, from the last silent frame before the voice's first sample.
			var left []float32
			onset := -1
			for deadline := time.Now().Add(3 * time.Second); time.Now().Before(deadline) && (onset < 0 || len(left) < onset-1+3*ramp); {
				w.onLoop(t, func() {
					if message := mixer.checkOutput(); message != "" {
						t.Error(message)
					}
					mixer.startPending()
					mixer.feed(time.Now())
				})
				sample := gstAppSinkTryPullSample(sink, uint64(20*time.Millisecond))
				if sample == 0 {
					continue
				}
				buffer := gstSampleGetBuffer(sample)
				data := make([]byte, gstBufferGetSize(buffer))
				if len(data) > 0 {
					gstBufferExtract(buffer, 0, unsafe.Pointer(&data[0]), uintptr(len(data)))
				}
				gstMiniObjectUnref(sample)
				for frame := 0; frame+soundFrameBytes <= len(data); frame += soundFrameBytes {
					left = append(left, math.Float32frombits(binary.LittleEndian.Uint32(data[frame:])))
				}
				if onset < 0 {
					onset = slices.IndexFunc(left, func(v float32) bool { return v != 0 })
				}
			}
			if onset < 1 || len(left) < onset-1+3*ramp {
				t.Fatalf("the voice did not play: %d frames, its first at %d", len(left), onset)
			}
			out := left[onset-1 : onset-1+3*ramp]
			for k, v := range out {
				if want := 0.25 * min(float64(k)/ramp, 1); math.Abs(float64(v)-want) > 0.0025 {
					t.Fatalf("frame %d of the fade = %.4f, want %.4f; frames: %v", k, v, want, out[max(k-4, 0):min(len(out), k+4)])
				}
			}
		})
	}
}

// TestLinuxAudioMixerSchedulesStarts measures two voices scheduled 500 ms apart in the mixed output's timestamps.
func TestLinuxAudioMixerSchedulesStarts(t *testing.T) {
	w, _ := audioTestWindow(t)
	var mixer *soundMixer
	var sink uintptr
	w.onLoop(t, func() {
		mixer = soundMixerTo("appsink name=output max-buffers=0")
		if mixer != nil {
			sink = gstBinGetByName(mixer.pipeline, cstr("output"))
		}
	})
	if mixer == nil || sink == 0 {
		t.Fatal("the native mixer did not open its test output")
	}
	defer w.onLoop(t, func() { gstObjectUnref(sink); mixer.close() })
	pcm := make([]byte, soundRate*soundFrameBytes/20)
	for at := 0; at < len(pcm); at += 4 {
		binary.LittleEndian.PutUint32(pcm[at:], math.Float32bits(0.25))
	}
	scheduled := false
	var onsets []time.Duration
	silent := true
	deadline := time.Now().Add(5 * time.Second)
	for len(onsets) < 2 && time.Now().Before(deadline) {
		w.onLoop(t, func() {
			if message := mixer.checkOutput(); message != "" {
				t.Error(message)
			}
			if !scheduled && mixer.playing() {
				scheduled = true
				first := time.Now().Add(300 * time.Millisecond)
				mixer.play(soundPlayback{id: 1, pcm: pcm, volume: 1, rate: 1, startAt: first})
				mixer.play(soundPlayback{id: 2, pcm: pcm, volume: 1, rate: 1, startAt: first.Add(500 * time.Millisecond)})
			}
		})
		sample := gstAppSinkTryPullSample(sink, uint64(20*time.Millisecond))
		if sample == 0 {
			continue
		}
		b := gstSampleGetBuffer(sample)
		pts := (*gstSoundBuffer)(cPointer(b)).pts
		data := make([]byte, gstBufferGetSize(b))
		if len(data) > 0 {
			gstBufferExtract(b, 0, unsafe.Pointer(&data[0]), uintptr(len(data)))
		}
		gstMiniObjectUnref(sample)
		for frame := 0; frame+soundFrameBytes <= len(data); frame += soundFrameBytes {
			loud := math.Float32frombits(binary.LittleEndian.Uint32(data[frame:])) > 0.1
			if loud && silent && scheduled {
				onsets = append(onsets, time.Duration(pts)+time.Duration(frame/soundFrameBytes)*time.Second/soundRate)
			}
			silent = !loud
		}
	}
	if len(onsets) < 2 {
		t.Fatalf("heard %d scheduled starts, want 2", len(onsets))
	}
	if gap := onsets[1] - onsets[0]; gap < 499*time.Millisecond || gap > 501*time.Millisecond {
		t.Fatalf("scheduled starts %v apart in the output, want 500ms within 1ms", gap)
	}
	var latency time.Duration
	w.onLoop(t, func() { latency = mixer.latency() })
	if latency <= 0 {
		t.Fatalf("live mixer latency %v, want a reported latency", latency)
	}
}

func TestLinuxAudioOutputLatencyAnswers(t *testing.T) {
	_, cx := audioTestWindow(t)
	type reading struct {
		latency time.Duration
		known   bool
	}
	got := make(chan reading, 1)
	cx.Post(func() {
		cx.AudioOutputLatency(func(latency time.Duration, known bool) { got <- reading{latency, known} })
	})
	r := awaitAudio(t, got)
	if r.known != (r.latency > 0) {
		t.Fatalf("latency %v known %v", r.latency, r.known)
	}
}

func TestLinuxAudioPlayer(t *testing.T) {
	w, cx := audioTestWindow(t)
	for name, source := range audioTestSources(t) {
		played, ended := make(chan error, 1), make(chan struct{}, 1)
		cx.Post(func() {
			var player *core.AudioPlayer
			player = cx.NewAudioPlayer(source, core.AudioPlayerOptions{OnEnd: func() {
				player.Close()
				ended <- struct{}{}
			}})
			player.Play(func(err error) { played <- err })
		})
		if err := awaitAudio(t, played); err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		awaitAudio(t, ended)
	}
	load, progress := make(chan time.Duration, 1), make(chan time.Duration, 256)
	played, ended := make(chan error, 2), make(chan struct{}, 1)
	var p *core.AudioPlayer
	cx.Post(func() {
		p = cx.NewAudioPlayer(core.AudioSource{Data: audioTestWAV(1200 * time.Millisecond)}, core.AudioPlayerOptions{
			OnLoad: func(d time.Duration) { load <- d }, ProgressInterval: 50 * time.Millisecond,
			OnProgress: func(pos, _ time.Duration) { progress <- pos }, OnEnd: func() { ended <- struct{}{} },
		})
		p.Seek(300 * time.Millisecond)
		p.Preload()
	})
	if d := awaitAudio(t, load); d != 1200*time.Millisecond {
		t.Fatalf("duration %v, want 1.2s", d)
	}
	if pos := awaitAudio(t, progress); pos < 280*time.Millisecond || pos > 320*time.Millisecond {
		t.Fatalf("preloaded position %v, want 300 ms", pos)
	}
	cx.Post(func() {
		p.SetLoop(true)
		p.SetVolume(0.4)
		p.Play(func(err error) { played <- err })
	})
	if err := awaitAudio(t, played); err != nil {
		t.Fatal(err)
	}
	cx.Post(func() { p.SetMuted(true) })
	w.engine.Sync()
	var player *linuxPlayer
	var before time.Duration
	w.onLoop(t, func() {
		for _, pl := range w.audio.players {
			player = pl
		}
		var volume float64
		key := cstr("volume")
		gObjectGet(player.stream, key, &volume, uintptr(0))
		runtime.KeepAlive(key)
		before = player.timestamp()
		if volume != 0 || !player.streamPlaying {
			t.Error("muting the player did not preserve silent playback")
		}
	})
	muteDeadline := time.Now().Add(2 * time.Second)
	for {
		var advanced bool
		w.onLoop(t, func() {
			advanced = player.timestamp() != before
			if !player.streamPlaying {
				t.Error("the muted player paused")
			}
		})
		if advanced {
			break
		}
		if time.Now().After(muteDeadline) {
			t.Fatal("the muted player's timeline stopped")
		}
		time.Sleep(20 * time.Millisecond)
	}
	cx.Post(func() { p.SetMuted(false) })
	w.engine.Sync()
	w.onLoop(t, func() {
		var volume float64
		key := cstr("volume")
		gObjectGet(player.stream, key, &volume, uintptr(0))
		runtime.KeepAlive(key)
		// pulsesink quantizes linear volume through 16-bit cubic pa_volume_t (~1e-5 step).
		if math.Abs(volume-0.4) > 1e-3 || !player.streamPlaying {
			t.Errorf("unmuting did not restore the playing volume: volume=%v playing=%v", volume, player.streamPlaying)
		}
	})
	last := awaitAudio(t, progress)
	deadline := time.After(4 * time.Second)
looped:
	for {
		select {
		case pos := <-progress:
			if pos < last {
				break looped
			}
			last = pos
		case <-ended:
			t.Fatal("a looping player reported completion")
		case <-deadline:
			t.Fatal("the player did not report its next loop")
		}
	}
	cx.Post(p.Pause)
	paused := make(chan bool, 1)
	deadline = time.After(3 * time.Second)
	for {
		cx.Post(func() { paused <- p.State() == core.AudioPlayerPaused })
		if awaitAudio(t, paused) {
			break
		}
		select {
		case <-deadline:
			t.Fatal("the player did not pause")
		case <-time.After(10 * time.Millisecond):
		}
	}
	for len(progress) != 0 {
		<-progress
	}
	cx.Post(func() { p.Seek(100 * time.Millisecond); p.Seek(600 * time.Millisecond) })
	if pos := awaitAudio(t, progress); pos < 580*time.Millisecond || pos > 620*time.Millisecond {
		t.Fatalf("paused position %v, want the latest seek to 600 ms", pos)
	}
	cx.Post(func() { p.SetLoop(false); p.Play(func(err error) { played <- err }) })
	if err := awaitAudio(t, played); err != nil {
		t.Fatal(err)
	}
	awaitAudio(t, ended)
	cx.Post(p.Close)

	bad := make(chan error, 1)
	cx.Post(func() {
		player := cx.NewAudioPlayer(core.AudioSource{Data: []byte("not audio")}, core.AudioPlayerOptions{})
		player.Play(func(err error) { bad <- err })
	})
	if err := awaitAudio(t, bad); !errors.Is(err, core.AudioDecode) {
		t.Fatalf("unsupported player format: %v", err)
	}
}

// A playing player sought to or past its end ends once, as GStreamer's EOS can come in the same pass as the seek's async-done; one sought before its end plays on to it.
func TestLinuxAudioPlayerSeeksToItsEnd(t *testing.T) {
	_, cx := audioTestWindow(t)
	const length = 1200 * time.Millisecond
	for _, to := range []time.Duration{length, length + time.Second, length / 2} {
		played, ended, paused := make(chan error, 1), make(chan struct{}, 4), make(chan struct{}, 4)
		var p *core.AudioPlayer
		cx.Post(func() {
			p = cx.NewAudioPlayer(core.AudioSource{Data: audioTestWAV(length)}, core.AudioPlayerOptions{
				OnEnd: func() { ended <- struct{}{} },
				OnProgress: func(time.Duration, time.Duration) {
					if p.State() == core.AudioPlayerPaused {
						paused <- struct{}{}
					}
				},
			})
			p.SetVolume(0.01)
			p.Play(func(err error) { played <- err })
		})
		if err := awaitAudio(t, played); err != nil {
			t.Fatal(err)
		}
		time.Sleep(200 * time.Millisecond)
		cx.Post(func() { p.Seek(to) })
		select {
		case <-ended:
		case <-paused:
			t.Fatalf("seek to %v: the player paused rather than ended", to)
		case <-time.After(length + 2*time.Second):
			t.Fatalf("seek to %v: the player did not end", to)
		}
		time.Sleep(300 * time.Millisecond)
		if len(ended) != 0 || len(paused) != 0 {
			t.Fatalf("seek to %v: %d more ends and %d pauses", to, len(ended), len(paused))
		}
		cx.Post(p.Close)
	}
}

// A player closed while its seek runs keeps its stream until the seek ends: freed at once, GStreamer's streaming thread may still hold the pipeline's locks and abort the process.
func TestLinuxAudioPlayerClosesWhileSeeking(t *testing.T) {
	w, cx := audioTestWindow(t)
	freed := newFreedStreams()
	for range 20 {
		played := make(chan error, 1)
		var p *core.AudioPlayer
		cx.Post(func() {
			p = cx.NewAudioPlayer(core.AudioSource{Data: audioTestWAV(1200 * time.Millisecond)}, core.AudioPlayerOptions{})
			p.Play(func(err error) { played <- err })
		})
		if err := awaitAudio(t, played); err != nil {
			t.Fatal(err)
		}
		w.onLoop(t, func() {
			for _, p := range w.audioRoot().audio.players {
				freed.watch(p.stream)
			}
		})
		cx.Post(func() {
			p.Seek(600 * time.Millisecond)
			p.Close()
		})
	}
	// The closed streams go once their seeks end.
	freed.await(t)
}

func TestLinuxAudioPlayerLoopsFromItsStart(t *testing.T) {
	_, cx := audioTestWindow(t)
	const loopStart = 600 * time.Millisecond
	played, ended := make(chan error, 1), make(chan struct{}, 1)
	progress := make(chan time.Duration, 256)
	var p *core.AudioPlayer
	cx.Post(func() {
		p = cx.NewAudioPlayer(core.AudioSource{Data: audioTestWAV(1200 * time.Millisecond)}, core.AudioPlayerOptions{
			LoopStart: loopStart, ProgressInterval: 50 * time.Millisecond,
			OnProgress: func(pos, _ time.Duration) { progress <- pos }, OnEnd: func() { ended <- struct{}{} },
		})
		p.SetLoop(true)
		p.Play(func(err error) { played <- err })
	})
	defer cx.Post(func() { p.Close() })
	if err := awaitAudio(t, played); err != nil {
		t.Fatal(err)
	}
	var last time.Duration
	intro, laps := false, 0
	deadline := time.After(6 * time.Second)
	for laps < 2 {
		select {
		case pos := <-progress:
			intro = intro || pos > 0 && pos < loopStart-50*time.Millisecond
			if pos < last {
				if !intro {
					t.Fatal("the player looped before playing its intro")
				}
				if pos < loopStart-20*time.Millisecond {
					t.Fatalf("a repeat started at %v, before the loop start %v", pos, loopStart)
				}
				laps++
			}
			last = pos
		case <-ended:
			t.Fatal("a player looping from its start reported completion")
		case <-deadline:
			t.Fatalf("the player repeated %d times before the deadline", laps)
		}
	}
}

// TestLinuxAudioPlayerLoopsAtItsLoopEnd repeats from LoopStart once a pass reaches LoopEnd, before the end of the track, as music an encoder padded loops at its musical end.
func TestLinuxAudioPlayerLoopsAtItsLoopEnd(t *testing.T) {
	_, cx := audioTestWindow(t)
	const loopStart, loopEnd = 200 * time.Millisecond, 700 * time.Millisecond
	played, ended := make(chan error, 1), make(chan struct{}, 1)
	progress := make(chan time.Duration, 256)
	var p *core.AudioPlayer
	cx.Post(func() {
		p = cx.NewAudioPlayer(core.AudioSource{Data: audioTestWAV(1200 * time.Millisecond)}, core.AudioPlayerOptions{
			LoopStart: loopStart, LoopEnd: loopEnd, ProgressInterval: 50 * time.Millisecond,
			OnProgress: func(pos, _ time.Duration) { progress <- pos }, OnEnd: func() { ended <- struct{}{} },
		})
		p.SetLoop(true)
		p.Play(func(err error) { played <- err })
	})
	defer cx.Post(func() { p.Close() })
	if err := awaitAudio(t, played); err != nil {
		t.Fatal(err)
	}
	var last time.Duration
	laps := 0
	deadline := time.After(6 * time.Second)
	for laps < 2 {
		select {
		case pos := <-progress:
			if pos > loopEnd {
				t.Fatalf("the player played on to %v, past its loop end %v", pos, loopEnd)
			}
			if pos < last {
				if pos < loopStart-20*time.Millisecond {
					t.Fatalf("a repeat started at %v, before the loop start %v", pos, loopStart)
				}
				laps++
			}
			last = pos
		case <-ended:
			t.Fatal("a player looping at its loop end reported completion")
		case <-deadline:
			t.Fatalf("the player repeated %d times before the deadline", laps)
		}
	}
}

// audioTestPlayer is the window's only native player.
func audioTestPlayer(t *testing.T, w *window) (p *linuxPlayer) {
	t.Helper()
	w.onLoop(t, func() {
		if w.audio != nil {
			for _, player := range w.audio.players {
				p = player
			}
		}
	})
	if p == nil {
		t.Fatal("the window has no native player")
	}
	return p
}

// awaitLoopsFrom reads progress until the player repeated twice, each repeat starting at loopStart.
func awaitLoopsFrom(t *testing.T, progress <-chan time.Duration, ended <-chan struct{}, loopStart time.Duration) {
	t.Helper()
	var last time.Duration
	laps := 0
	deadline := time.After(8 * time.Second)
	for laps < 2 {
		select {
		case pos := <-progress:
			if pos < last {
				if pos < loopStart-20*time.Millisecond {
					t.Fatalf("a repeat started at %v, before the loop start %v", pos, loopStart)
				}
				laps++
			}
			last = pos
		case <-ended:
			t.Fatal("a looping player reported completion")
		case <-deadline:
			t.Fatalf("the player repeated %d times before the deadline", laps)
		}
	}
}

// TestLinuxAudioPlayerStreamsLongTrack plays a track longer than a looping player decodes whole: its decoder streams it into the mixer and seeks back to the loop start at its end.
func TestLinuxAudioPlayerStreamsLongTrack(t *testing.T) {
	w, cx := audioTestWindow(t)
	loopStart := driver.MaxGaplessLoopDuration
	played, ended := make(chan error, 1), make(chan struct{}, 1)
	progress := make(chan time.Duration, 256)
	var player *core.AudioPlayer
	cx.Post(func() {
		player = cx.NewAudioPlayer(core.AudioSource{Data: audioTestWAV(loopStart + 1200*time.Millisecond)}, core.AudioPlayerOptions{
			LoopStart: loopStart, ProgressInterval: 50 * time.Millisecond,
			OnProgress: func(pos, _ time.Duration) { progress <- pos }, OnEnd: func() { ended <- struct{}{} },
		})
		player.Seek(loopStart + 900*time.Millisecond)
		player.SetLoop(true)
		player.Play(func(err error) { played <- err })
	})
	defer cx.Post(func() { player.Close() })
	if err := awaitAudio(t, played); err != nil {
		t.Fatal(err)
	}
	p := audioTestPlayer(t, w)
	awaitLoopsFrom(t, progress, ended, loopStart)
	w.onLoop(t, func() {
		if _, streamed := p.track.(*trackDecoder); !streamed || p.voice == nil || p.stream != 0 {
			t.Error("a track too long to decode whole did not stream into the mixer")
		}
	})
}

// TestLinuxAudioPlayerLoopsBySeekingWithoutTrack loops a player whose track GStreamer could not read for the mixer: GtkMediaFile plays it and seeks back to the loop start at its end.
func TestLinuxAudioPlayerLoopsBySeekingWithoutTrack(t *testing.T) {
	w, _ := audioTestWindow(t)
	const loopStart = 600 * time.Millisecond
	var p *linuxPlayer
	w.onLoop(t, func() {
		w.audio = &linuxAudio{root: w, sounds: map[uint32]*linuxSound{}, players: map[uint32]*linuxPlayer{}}
		p = &linuxPlayer{owner: w, audio: w.audio, id: 1, source: driver.ImageSource{Data: audioTestWAV(1200 * time.Millisecond)}, volume: 1,
			loop: true, loopStart: loopStart, interval: 20 * time.Millisecond, noTrack: true}
		w.audio.players[1] = p
		p.command(&driver.AudioRequest{Command: driver.AudioResume})
		w.audio.ensureTick()
	})
	defer w.onLoop(t, func() {
		delete(w.audio.players, 1)
		p.close()
	})
	var last time.Duration
	var laps uint32
	for deadline := time.Now().Add(8 * time.Second); laps < 2; time.Sleep(10 * time.Millisecond) {
		var position time.Duration
		var playing, ended bool
		w.onLoop(t, func() { position, laps, playing, ended = p.position, p.laps, p.playing, p.ended })
		if ended {
			t.Fatal("a looping player ended")
		}
		if playing && position < last && position < loopStart-20*time.Millisecond {
			t.Fatalf("a repeat started at %v, before the loop start %v", position, loopStart)
		}
		last = position
		if time.Now().After(deadline) {
			t.Fatalf("the player repeated %d times before the deadline", laps)
		}
	}
	w.onLoop(t, func() {
		if p.track != nil || p.voice != nil || p.stream == 0 {
			t.Error("a player without a track did not loop through GtkMediaFile")
		}
	})
}

// audioPlayerState formats p's native player and mixer state on the GTK thread for failure diagnostics.
func audioPlayerState(t *testing.T, w *window, p *linuxPlayer, old *trackVoice) string {
	t.Helper()
	var state string
	w.onLoop(t, func() {
		voiceDesc := "nil"
		if p.voice != nil {
			voiceDesc = fmt.Sprintf("sameOld=%v gone=%v failed=%v age=%v queued=%v",
				p.voice == old, p.voice.gone.Load(), p.voice.failed.Load(),
				time.Since(p.voice.started).Round(time.Millisecond), trackTime(p.voice.queued))
		}
		mixerDesc := "nil"
		var timer uint32
		var startingSame bool
		if w.audio != nil {
			timer = w.audio.timer
			startingSame = p.starting != nil && p.starting == w.audio.mixer
			if m := w.audio.mixer; m != nil {
				mixerDesc = fmt.Sprintf("playing=%v broken=%v closed=%v busy=%v err=%q",
					m.isPlaying.Load(), m.broken.Load(), m.isClosed(), m.busy.running().Round(time.Millisecond), m.errorMessage())
			}
		}
		state = fmt.Sprintf("wanted=%v playing=%v ended=%v buffering=%v pos=%v dur=%v laps=%d starting=%v(sameMixer=%v) voice={%s} mixer={%s} timer=%d",
			p.wanted, p.playing, p.ended, p.buffering, p.position, p.duration, p.laps,
			p.starting != nil, startingSame, voiceDesc, mixerDesc, timer)
	})
	return state
}

// closeMixerUnder closes the mixer once p's voice has played in it for longer than trackRestartAfter, within which a closed output fails the player, and returns that voice. The mixer's thread is busy meanwhile, as it is while an output stops, so that the player ticks before the voice is gone. With asked, the player has just asked for another voice, which the mixer no longer answers.
func closeMixerUnder(t *testing.T, w *window, p *linuxPlayer, asked bool, progress <-chan time.Duration, failed <-chan error) (old *trackVoice) {
	t.Helper()
	for deadline := time.Now().Add(15 * time.Second); old == nil; time.Sleep(10 * time.Millisecond) {
		for len(progress) > 0 {
			<-progress
		}
		select {
		case err := <-failed:
			t.Fatalf("asked=%v: the player failed before its mixer closed: %v (%s)", asked, err, audioPlayerState(t, w, p, nil))
		default:
		}
		w.onLoop(t, func() {
			// The voice's start moves with the mixer's clock, which falls behind on a busy machine.
			mixer := w.audio.mixer
			if p.voice == nil || mixer == nil || p.voice.mixer != mixer || time.Since(p.voice.started) < trackRestartAfter+100*time.Millisecond {
				return
			}
			busy := make(chan struct{})
			if !mixer.send(func() {
				close(busy)
				time.Sleep(300 * time.Millisecond)
			}) {
				return
			}
			select {
			case <-busy:
			case <-mixer.done:
				return
			}
			old = p.voice
			if asked {
				p.restartTrack()
			}
			mixer.close()
			w.audio.mixer = nil
		})
		if old == nil && time.Now().After(deadline) {
			t.Fatalf("asked=%v: the looping player did not play its decoded track (%s)", asked, audioPlayerState(t, w, p, nil))
		}
	}
	return old
}

// TestLinuxAudioPlayerOutlivesItsMixer closes the mixer under a looping player's decoded track, as an output error does when the system's audio device changes: the track plays on in a new mixer.
func TestLinuxAudioPlayerOutlivesItsMixer(t *testing.T) {
	w, cx := audioTestWindow(t)
	const loopStart = 600 * time.Millisecond
	played, ended, failed := make(chan error, 1), make(chan struct{}, 1), make(chan error, 1)
	progress := make(chan time.Duration, 256)
	var player *core.AudioPlayer
	cx.Post(func() {
		player = cx.NewAudioPlayer(core.AudioSource{Data: audioTestWAV(1200 * time.Millisecond)}, core.AudioPlayerOptions{
			LoopStart: loopStart, ProgressInterval: 50 * time.Millisecond,
			OnProgress: func(pos, _ time.Duration) { progress <- pos }, OnEnd: func() { ended <- struct{}{} },
			OnError: func(err error) { failed <- err },
		})
		player.SetLoop(true)
		player.Play(func(err error) { played <- err })
	})
	defer cx.Post(func() { player.Close() })
	if err := awaitAudio(t, played); err != nil {
		t.Fatal(err)
	}
	p := audioTestPlayer(t, w)
	for _, asked := range []bool{false, true} {
		old := closeMixerUnder(t, w, p, asked, progress, failed)
		// Wait for in-flight pre-close events to reach progress so laps counted before the mixer closed do not count.
		w.engine.Sync()
		for len(progress) > 0 {
			<-progress
		}
		var last time.Duration
		laps, samples := 0, 0
		deadline := time.After(20 * time.Second)
		for laps < 2 {
			select {
			case pos := <-progress:
				samples++
				if pos < last {
					if pos < loopStart-20*time.Millisecond {
						t.Fatalf("asked=%v: a repeat started at %v, before the loop start %v (%s)", asked, pos, loopStart, audioPlayerState(t, w, p, old))
					}
					laps++
				}
				last = pos
			case err := <-failed:
				t.Fatalf("asked=%v: the player failed when its mixer closed: %v (%s)", asked, err, audioPlayerState(t, w, p, old))
			case <-ended:
				t.Fatalf("asked=%v: a looping player reported completion (%s)", asked, audioPlayerState(t, w, p, old))
			case <-deadline:
				var failErr error
				select {
				case failErr = <-failed:
				default:
				}
				t.Fatalf("asked=%v: the player repeated %d times before the deadline (samples=%d last=%v err=%v; %s)",
					asked, laps, samples, last, failErr, audioPlayerState(t, w, p, old))
			}
		}
		select {
		case err := <-failed:
			t.Fatalf("asked=%v: the player failed when its mixer closed: %v (%s)", asked, err, audioPlayerState(t, w, p, old))
		default:
		}
		w.onLoop(t, func() {
			if p.voice == nil || p.voice == old || p.voice.gone.Load() || !p.playing {
				t.Errorf("asked=%v: the player did not play on in a new mixer", asked)
			}
		})
	}
}

// TestLinuxAudioPlayerHandsOverToTrack turns the loop on while GtkMediaFile loads and plays: the track decodes while the stream plays, and takes over at the stream's end.
func TestLinuxAudioPlayerHandsOverToTrack(t *testing.T) {
	w, cx := audioTestWindow(t)
	const loopStart = 600 * time.Millisecond
	played, ended := make(chan error, 1), make(chan struct{}, 1)
	progress := make(chan time.Duration, 256)
	var player *core.AudioPlayer
	cx.Post(func() {
		player = cx.NewAudioPlayer(core.AudioSource{Data: audioTestWAV(1200 * time.Millisecond)}, core.AudioPlayerOptions{
			LoopStart: loopStart, ProgressInterval: 50 * time.Millisecond,
			OnProgress: func(pos, _ time.Duration) { progress <- pos }, OnEnd: func() { ended <- struct{}{} },
		})
		player.Play(func(err error) { played <- err })
		player.SetLoop(true)
	})
	defer cx.Post(func() { player.Close() })
	if err := awaitAudio(t, played); err != nil {
		t.Fatal(err)
	}
	p := audioTestPlayer(t, w)
	var streamed bool
	w.onLoop(t, func() { streamed = p.stream != 0 })
	if !streamed {
		t.Fatal("the player did not start on GtkMediaFile")
	}
	for deadline := time.Now().Add(4 * time.Second); ; {
		var decoded bool
		w.onLoop(t, func() { decoded, streamed = p.track != nil, p.stream != 0 })
		if decoded {
			if !streamed {
				t.Fatal("the decoded track took over before the stream's end")
			}
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("the looping player did not decode its track")
		}
		time.Sleep(10 * time.Millisecond)
	}
	awaitLoopsFrom(t, progress, ended, loopStart)
	w.onLoop(t, func() {
		if p.stream != 0 || p.voice == nil || p.duration != p.track.length() {
			t.Error("the decoded track did not take over the loop")
		}
	})
}

// levelTestWAV is 16-bit mono PCM at 48 kHz holding each level, from -1 to 1, for its duration in turn.
func levelTestWAV(stretches ...struct {
	d     time.Duration
	level float64
}) []byte {
	const rate = 48000
	var samples []int16
	for _, s := range stretches {
		for range int(s.d.Seconds() * rate) {
			samples = append(samples, int16(s.level*32767))
		}
	}
	data := audioTestWAV(0)
	binary.LittleEndian.PutUint32(data[24:], rate)
	binary.LittleEndian.PutUint32(data[28:], 2*rate)
	for _, s := range samples {
		data = binary.LittleEndian.AppendUint16(data, uint16(s))
	}
	binary.LittleEndian.PutUint32(data[4:], uint32(len(data)-8))
	binary.LittleEndian.PutUint32(data[40:], uint32(2*len(samples)))
	return data
}

// TestLinuxAudioPlayerLoopsWithoutGap records a looping player's decoded track in the mixed output: a 300 ms intro at one level, then a 300 ms body at another that repeats from the loop start, with no silence at the repeats and no intro after the first pass.
func TestLinuxAudioPlayerLoopsWithoutGap(t *testing.T) {
	testLoopGap(t, nil, func(p *linuxPlayer) {
		if _, whole := p.track.(pcmTrack); !whole {
			t.Error("the looping player did not decode its track whole")
		}
	})
}

// TestLinuxAudioPlayerStreamsLoopWithoutGap records the same loop from a track over the limit a looping player decodes whole, which its decoder streams.
func TestLinuxAudioPlayerStreamsLoopWithoutGap(t *testing.T) {
	limit := trackDecodeLimit
	trackDecodeLimit = 400 * time.Millisecond
	t.Cleanup(func() { trackDecodeLimit = limit })
	testLoopGap(t, nil, func(p *linuxPlayer) {
		if _, streamed := p.track.(*trackDecoder); !streamed {
			t.Error("the looping player did not stream its track")
		}
	})
}

// testLoopGap records the loop's output; prepare, when set, readies the player on the GTK thread before it plays.
func testLoopGap(t *testing.T, prepare func(p *linuxPlayer, track []byte), check func(p *linuxPlayer)) {
	w, _ := audioTestWindow(t)
	const loopStart = 300 * time.Millisecond
	type stretch = struct {
		d     time.Duration
		level float64
	}
	track := levelTestWAV(stretch{loopStart, 0.5}, stretch{300 * time.Millisecond, 0.25})
	var p *linuxPlayer
	var sink uintptr
	w.onLoop(t, func() {
		mixer := soundMixerTo("appsink name=output max-buffers=0")
		if mixer == nil {
			return
		}
		sink = gstBinGetByName(mixer.pipeline, cstr("output"))
		w.audio = &linuxAudio{root: w, sounds: map[uint32]*linuxSound{}, players: map[uint32]*linuxPlayer{}, mixer: mixer}
		p = &linuxPlayer{owner: w, audio: w.audio, id: 1, source: driver.ImageSource{Data: track}, volume: 1,
			loop: true, loopStart: loopStart, interval: 20 * time.Millisecond}
		w.audio.players[1] = p
		if prepare != nil {
			prepare(p, track)
		}
		p.command(&driver.AudioRequest{Command: driver.AudioResume})
		w.audio.ensureTick()
	})
	if p == nil || sink == 0 {
		t.Fatal("the native mixer did not open its test output")
	}
	defer w.onLoop(t, func() {
		delete(w.audio.players, 1)
		p.close()
		gstObjectUnref(sink)
		if w.audio.mixer != nil {
			w.audio.mixer.close()
			w.audio.mixer = nil
		}
	})

	// Each run is a stretch of contiguous output buffers, from the first sound on.
	var runs [][]float32
	var next uint64
	var recorded int
	data := make([]byte, 0, 4096)
	for deadline := time.Now().Add(8 * time.Second); recorded < 2*soundRate && time.Now().Before(deadline); {
		sample := gstAppSinkTryPullSample(sink, uint64(20*time.Millisecond))
		if sample == 0 {
			continue
		}
		b := gstSampleGetBuffer(sample)
		timing := (*gstSoundBuffer)(cPointer(b))
		data = data[:gstBufferGetSize(b)]
		if len(data) > 0 {
			gstBufferExtract(b, 0, unsafe.Pointer(&data[0]), uintptr(len(data)))
		}
		pts, duration := timing.pts, timing.duration
		gstMiniObjectUnref(sample)
		if len(runs) == 0 || pts != next {
			runs = append(runs, nil)
		}
		next = pts + duration
		for frame := 0; frame+soundFrameBytes <= len(data); frame += soundFrameBytes {
			v := math.Float32frombits(binary.LittleEndian.Uint32(data[frame:]))
			run := &runs[len(runs)-1]
			if len(*run) > 0 || math.Abs(float64(v)) > 0.05 {
				*run = append(*run, v)
				recorded++
			}
		}
	}
	var laps uint32
	w.onLoop(t, func() {
		laps = p.laps
		check(p)
	})

	longest := 0
	introAgain := false
	for _, run := range runs {
		quiet, body := 0, 0
		for _, v := range run {
			level := math.Abs(float64(v))
			switch {
			case level <= 0.05:
				quiet++
				continue
			case level < 0.35:
				body++
			case body > soundRate/100:
				// 10 ms of the body went by, so this is the intro again.
				introAgain = true
			}
			// Silence counts only between sounds, not after the last one.
			longest = max(longest, quiet)
			quiet = 0
		}
	}
	t.Logf("recorded %v of the loop over %d laps, longest silence %v", trackTime(int64(recorded)), laps, trackTime(int64(longest)))
	if recorded < 2*soundRate || laps < 4 {
		t.Fatalf("recorded %v of the loop over %d laps, want 2s and at least 4 laps", trackTime(int64(recorded)), laps)
	}
	if gap := trackTime(int64(longest)); gap >= 5*time.Millisecond {
		t.Fatalf("the loop fell silent for %v, want under 5 ms", gap)
	}
	if introAgain {
		t.Fatal("a repeat played the intro again instead of starting at the loop start")
	}
}

// lateLengthTrack is a decoded track that, like a stream GStreamer cannot tell the length of, knows its length only once it played to its end.
type lateLengthTrack struct {
	pcmTrack
	ended bool
}

func (t *lateLengthTrack) frames(from, n int) ([]byte, bool, bool) {
	pcm, end, ok := t.pcmTrack.frames(from, n)
	t.ended = t.ended || end
	return pcm, end, ok
}

func (t *lateLengthTrack) length() time.Duration {
	if t.ended {
		return t.pcmTrack.length()
	}
	return 0
}

// TestLinuxAudioPlayerLoopsTrackOfLateLength loops a track whose length is unknown until its end from the loop start, not from the intro.
func TestLinuxAudioPlayerLoopsTrackOfLateLength(t *testing.T) {
	testLoopGap(t, func(p *linuxPlayer, track []byte) {
		pcm, _, _, message := decodeSound(context.Background(), track, time.Minute, trackDecodedBytes(time.Minute))
		if message != "" {
			t.Fatal(message)
		}
		p.track = &lateLengthTrack{pcmTrack: pcm}
	}, func(p *linuxPlayer) {
		if off := p.duration - 600*time.Millisecond; off > 5*time.Millisecond || off < -5*time.Millisecond {
			t.Errorf("the player reports a duration of %v, want the 600ms the track's end told", p.duration)
		}
	})
}

// TestLinuxAudioPlayerKeepsKnownDuration keeps the duration a player knows when its track cannot tell its own yet.
func TestLinuxAudioPlayerKeepsKnownDuration(t *testing.T) {
	p := &linuxPlayer{duration: 2 * time.Second, track: &lateLengthTrack{pcmTrack: make(pcmTrack, soundFrameBytes)}}
	if d := p.trackDuration(); d != 2*time.Second {
		t.Fatalf("trackDuration = %v, want the known 2s", d)
	}
}

// TestLinuxAudioTrackVoiceFollowsMixerClock moves a track voice's start on the Go clock to where the mixer's running time puts it, so that a voice whose Go clock drifted from the audio device's keeps its lead.
func TestLinuxAudioTrackVoiceFollowsMixerClock(t *testing.T) {
	w, _ := audioTestWindow(t)
	var p *linuxPlayer
	w.onLoop(t, func() {
		mixer := soundMixerTo("fakesink sync=true")
		if mixer == nil {
			return
		}
		w.audio = &linuxAudio{root: w, sounds: map[uint32]*linuxSound{}, players: map[uint32]*linuxPlayer{}, mixer: mixer}
		p = &linuxPlayer{owner: w, audio: w.audio, id: 1, source: driver.ImageSource{Data: audioTestWAV(time.Second)}, volume: 1,
			loop: true, interval: 20 * time.Millisecond}
		pcm, _, _, message := decodeSound(context.Background(), p.source.Data, time.Minute, trackDecodedBytes(time.Minute))
		if message != "" {
			t.Error(message)
			return
		}
		p.track = pcmTrack(pcm)
		w.audio.players[1] = p
		p.command(&driver.AudioRequest{Command: driver.AudioResume})
		w.audio.ensureTick()
	})
	if p == nil {
		t.Fatal("the native mixer did not open its test output")
	}
	defer w.onLoop(t, func() {
		delete(w.audio.players, 1)
		p.close()
		if w.audio.mixer != nil {
			w.audio.mixer.close()
			w.audio.mixer = nil
		}
	})
	// The voice starts on the first tick after the mixer plays, which a busy machine reaches several loop turns after resume.
	const drift = 300 * time.Millisecond
	for deadline, moved := time.Now().Add(4*time.Second), false; !moved; time.Sleep(10 * time.Millisecond) {
		w.onLoop(t, func() {
			if p.voice != nil {
				p.voice.started = p.voice.started.Add(drift)
				moved = true
			}
		})
		if !moved && time.Now().After(deadline) {
			t.Fatal("the player did not start a track voice")
		}
	}
	time.Sleep(200 * time.Millisecond)
	w.onLoop(t, func() {
		running := gstElementRunningTime(w.audio.mixer.pipeline)
		if p.voice == nil || running == math.MaxUint64 {
			t.Fatal("the track voice stopped")
		}
		want := time.Now().Add(p.voice.base - time.Duration(running))
		if off := p.voice.started.Sub(want); off > 50*time.Millisecond || off < -50*time.Millisecond {
			t.Fatalf("the voice's start is %v off the mixer's clock", off)
		}
	})
}

// TestLinuxAudioPlayerStreamsTrackThatDecodesSlowly streams a looping player's track that did not decode whole in time instead of looping it through GtkMediaFile.
func TestLinuxAudioPlayerStreamsTrackThatDecodesSlowly(t *testing.T) {
	deadline := soundDecodeDeadline
	soundDecodeDeadline = 0
	t.Cleanup(func() { soundDecodeDeadline = deadline })
	w, _ := audioTestWindow(t)
	var p *linuxPlayer
	w.onLoop(t, func() {
		w.audio = &linuxAudio{root: w, sounds: map[uint32]*linuxSound{}, players: map[uint32]*linuxPlayer{}}
		p = &linuxPlayer{owner: w, audio: w.audio, id: 1, source: driver.ImageSource{Data: audioTestWAV(time.Second)}, volume: 1, loop: true}
		w.audio.players[1] = p
		p.decodeTrack()
	})
	defer w.onLoop(t, func() {
		delete(w.audio.players, 1)
		p.close()
	})
	for until := time.Now().Add(5 * time.Second); ; time.Sleep(10 * time.Millisecond) {
		var decoding, noTrack bool
		var track trackFrames
		w.onLoop(t, func() { decoding, noTrack, track = p.decoding != nil, p.noTrack, p.track })
		if !decoding {
			if _, streamed := track.(*trackDecoder); !streamed || noTrack {
				t.Fatalf("a track that did not decode in time got %T, noTrack %v, want a streaming decoder", track, noTrack)
			}
			return
		}
		if time.Now().After(until) {
			t.Fatal("the track did not finish decoding")
		}
	}
}

// TestLinuxAudioTrackDecoderDrainsItsBus seeks a streaming decoder back and forth, as a loop does at each repeat, and leaves no messages on its bus.
func TestLinuxAudioTrackDecoderDrainsItsBus(t *testing.T) {
	// The decoder sets its source through GObject functions that only openLibs binds.
	if err := openLibs(); err != nil {
		t.Skip(err)
	}
	requireAudio(t, loadSound())
	path := filepath.Join(t.TempDir(), "track.wav")
	if err := os.WriteFile(path, audioTestWAV(time.Second), 0o600); err != nil {
		t.Fatal(err)
	}
	d, message := openTrackDecoder(trackURI(path))
	if d == nil {
		t.Fatal(message)
	}
	defer d.close()
	for i := range 8 {
		if _, _, ok := d.frames(i%2*soundRate/2, trackPiece); !ok {
			t.Fatal("the decoder failed")
		}
		time.Sleep(20 * time.Millisecond)
	}
	time.Sleep(200 * time.Millisecond)
	if _, _, ok := d.frames(d.at, trackPiece); !ok {
		t.Fatal("the decoder failed")
	}
	if message := gstBusPopFiltered(d.bus, gstMessageAny); message != 0 {
		kind := (*gstMessageHeader)(cPointer(message)).kind
		gstMiniObjectUnref(message)
		t.Fatalf("the decoder left a message of type %#x on its bus", kind)
	}
}

// TestLinuxAudioMixerMonoFromTheStart switches mixers to one channel while they start, as openMixer does for a user who hears everything in mono, and hears a sound that is on the left alone from both sides.
func TestLinuxAudioMixerMonoFromTheStart(t *testing.T) {
	w, _ := audioTestWindow(t)
	pcm := make([]byte, soundRate*soundFrameBytes)
	for at := 0; at < len(pcm); at += soundFrameBytes {
		binary.LittleEndian.PutUint32(pcm[at:], math.Float32bits(0.5))
	}
	for i := range 25 {
		var mixer *soundMixer
		var sink uintptr
		w.onLoop(t, func() {
			if mixer = soundMixerTo("appsink name=output max-buffers=4 drop=true"); mixer != nil {
				mixer.setMono(true)
				sink = gstBinGetByName(mixer.pipeline, cstr("output"))
				mixer.play(soundPlayback{id: 1, playback: 1, pcm: pcm, volume: 1, rate: 1})
			}
		})
		if mixer == nil || sink == 0 {
			t.Fatal("the native mixer did not open its test output")
		}
		var left, right float32
		for deadline := time.Now().Add(3 * time.Second); left < 0.1 && mixer.checkOutput() == "" && time.Now().Before(deadline); {
			mixer.startPending()
			sample := gstAppSinkTryPullSample(sink, uint64(20*time.Millisecond))
			if sample == 0 {
				continue
			}
			var data [8]byte
			gstBufferExtract(gstSampleGetBuffer(sample), 0, unsafe.Pointer(&data[0]), 8)
			gstMiniObjectUnref(sample)
			left, right = math.Float32frombits(binary.LittleEndian.Uint32(data[:4])), math.Float32frombits(binary.LittleEndian.Uint32(data[4:]))
		}
		failure := mixer.checkOutput()
		w.onLoop(t, func() { gstObjectUnref(sink); mixer.close() })
		if failure != "" || left < 0.1 || math.Abs(float64(left-right)) > 0.01 {
			t.Fatalf("mixer %d plays %v on the left and %v on the right, and failed with %q", i, left, right, failure)
		}
	}
}

func TestLinuxAudioMixerPauseResumeAndMono(t *testing.T) {
	w, _ := audioTestWindow(t)
	var mixer *soundMixer
	var sink uintptr
	ended := make(chan uint32, 16)
	w.onLoop(t, func() {
		mixer = soundMixerTo("appsink name=output max-buffers=4 drop=true")
		if mixer != nil {
			mixer.setEnded(func(_, playback uint32) { ended <- playback })
			sink = gstBinGetByName(mixer.pipeline, cstr("output"))
		}
	})
	if mixer == nil || sink == 0 {
		t.Fatal("the native mixer did not open its test output")
	}
	defer w.onLoop(t, func() { gstObjectUnref(sink); mixer.close() })

	// Left-only stereo PCM (L=0.5, R=0.0) panned fully left must measure equal in both channels with mono on.
	pcm := make([]byte, soundRate*soundFrameBytes/2) // 500ms
	for at := 0; at < len(pcm); at += soundFrameBytes {
		binary.LittleEndian.PutUint32(pcm[at:], math.Float32bits(0.5))
	}
	w.onLoop(t, func() {
		mixer.setMono(true)
		mixer.play(soundPlayback{id: 1, playback: 1, pcm: pcm, volume: 1, rate: 1, pan: -1})
	})
	heardMono := false
	for deadline := time.Now().Add(3 * time.Second); time.Now().Before(deadline); {
		w.onLoop(t, func() {
			mixer.sweep(time.Now(), 0)
			mixer.startPending()
			mixer.feed(time.Now())
		})
		sample := gstAppSinkTryPullSample(sink, uint64(20*time.Millisecond))
		if sample == 0 {
			continue
		}
		b := gstSampleGetBuffer(sample)
		var data [8]byte
		copied := gstBufferExtract(b, 0, unsafe.Pointer(&data[0]), 8)
		gstMiniObjectUnref(sample)
		l := math.Float32frombits(binary.LittleEndian.Uint32(data[:4]))
		r := math.Float32frombits(binary.LittleEndian.Uint32(data[4:]))
		if copied == 8 && l > 0.1 && math.Abs(float64(l-r)) < 0.01 {
			heardMono = true
			break
		}
	}
	if !heardMono {
		t.Fatal("mono mixer did not output equal left and right samples for a left-only panned sound")
	}

	// Pause a 500ms voice, hold past its duration, verify it did not end, then resume and wait for end.
	longPCM := make([]byte, soundRate*soundFrameBytes/2)
	for at := 0; at < len(longPCM); at += soundFrameBytes {
		binary.LittleEndian.PutUint32(longPCM[at:], math.Float32bits(0.25))
		binary.LittleEndian.PutUint32(longPCM[at+4:], math.Float32bits(0.25))
	}
	w.onLoop(t, func() {
		mixer.play(soundPlayback{id: 2, playback: 10, pcm: longPCM, volume: 1, rate: 1})
		mixer.startPending()
		mixer.control(2, &driver.AudioRequest{Command: driver.AudioPlaybackPause, Playback: 10})
	})
	for deadline := time.Now().Add(700 * time.Millisecond); time.Now().Before(deadline); {
		w.onLoop(t, func() {
			mixer.sweep(time.Now(), 0)
			mixer.feed(time.Now())
		})
		select {
		case pb := <-ended:
			if pb == 10 {
				t.Fatal("paused Linux voice ended while paused")
			}
		default:
		}
		time.Sleep(20 * time.Millisecond)
	}
	w.onLoop(t, func() {
		mixer.control(2, &driver.AudioRequest{Command: driver.AudioPlaybackResume, Playback: 10})
	})
	resumedEnded := false
	for deadline := time.Now().Add(3 * time.Second); time.Now().Before(deadline); {
		w.onLoop(t, func() {
			mixer.sweep(time.Now(), 0)
			mixer.feed(time.Now())
		})
		select {
		case pb := <-ended:
			if pb == 10 {
				resumedEnded = true
			}
		default:
		}
		if resumedEnded {
			break
		}
		time.Sleep(20 * time.Millisecond)
	}
	if !resumedEnded {
		t.Fatal("resumed Linux voice did not finish")
	}
}

// TestLinuxAudioSoundLoopsARegion records a looping sound playback in the mixed output: a 100 ms intro at one level, a 200 ms body at another and 100 ms of silence after it, the padding an encoder leaves, looped from 100 to 300 ms. The output plays the intro once, then the body over and over, with no silence at the repeats, and a pause resumes inside the loop.
func TestLinuxAudioSoundLoopsARegion(t *testing.T) {
	w, _ := audioTestWindow(t)
	const loopStart, loopEnd = 100 * time.Millisecond, 300 * time.Millisecond
	pcm := make([]byte, 4*soundRate/10*soundFrameBytes)
	for frame := range len(pcm) / soundFrameBytes {
		level := float32(0)
		switch {
		case frame < soundRate/10:
			level = 0.5
		case frame < 3*soundRate/10:
			level = 0.25
		}
		binary.LittleEndian.PutUint32(pcm[frame*soundFrameBytes:], math.Float32bits(level))
		binary.LittleEndian.PutUint32(pcm[frame*soundFrameBytes+4:], math.Float32bits(level))
	}
	var sink uintptr
	w.onLoop(t, func() {
		mixer := soundMixerTo("appsink name=output max-buffers=0")
		if mixer == nil {
			return
		}
		sink = gstBinGetByName(mixer.pipeline, cstr("output"))
		w.audio = &linuxAudio{root: w, sounds: map[uint32]*linuxSound{1: {owner: w, pcm: pcm}}, players: map[uint32]*linuxPlayer{}, mixer: mixer}
		w.audio.play(1, &driver.AudioRequest{Command: driver.AudioPlay, Playback: 1, Volume: 1, Rate: 1, Loop: true, LoopStart: loopStart, LoopEnd: loopEnd})
	})
	if sink == 0 {
		t.Fatal("the native mixer did not open its test output")
	}
	defer w.onLoop(t, func() {
		gstObjectUnref(sink)
		if w.audio.mixer != nil {
			w.audio.mixer.close()
			w.audio.mixer = nil
		}
	})

	// Each run is a stretch of contiguous output buffers, from the first sound on.
	var runs [][]float32
	var next uint64
	recorded := 0
	data := make([]byte, 0, 4096)
	for deadline := time.Now().Add(8 * time.Second); recorded < 2*soundRate && time.Now().Before(deadline); {
		sample := gstAppSinkTryPullSample(sink, uint64(20*time.Millisecond))
		if sample == 0 {
			continue
		}
		b := gstSampleGetBuffer(sample)
		timing := (*gstSoundBuffer)(cPointer(b))
		data = data[:gstBufferGetSize(b)]
		if len(data) > 0 {
			gstBufferExtract(b, 0, unsafe.Pointer(&data[0]), uintptr(len(data)))
		}
		pts, duration := timing.pts, timing.duration
		gstMiniObjectUnref(sample)
		if len(runs) == 0 || pts != next {
			runs = append(runs, nil)
		}
		next = pts + duration
		for frame := 0; frame+soundFrameBytes <= len(data); frame += soundFrameBytes {
			run := &runs[len(runs)-1]
			if v := math.Float32frombits(binary.LittleEndian.Uint32(data[frame:])); recorded > 0 || math.Abs(float64(v)) > 0.05 {
				*run = append(*run, v)
				recorded++
			}
		}
	}
	if recorded < 2*soundRate {
		t.Fatalf("recorded %v of the loop, want 2 s", trackTime(int64(recorded)))
	}
	longest, introAgain, played := 0, false, 0
	for _, run := range runs {
		quiet := 0
		for _, v := range run {
			played++
			level := math.Abs(float64(v))
			switch {
			case level <= 0.05:
				quiet++
				longest = max(longest, quiet)
				continue
			case level > 0.35 && played > soundRate/10+soundRate/100:
				// 10 ms past the intro, so this is the intro again.
				introAgain = true
			}
			quiet = 0
		}
	}
	t.Logf("recorded %v of the loop in %d runs, longest silence %v", trackTime(int64(recorded)), len(runs), trackTime(int64(longest)))
	if gap := trackTime(int64(longest)); gap >= 5*time.Millisecond {
		t.Fatalf("the loop fell silent for %v, want under 5 ms", gap)
	}
	if introAgain {
		t.Fatal("a repeat played the intro again instead of starting at the loop start")
	}

	w.onLoop(t, func() {
		w.audio.mixer.control(1, &driver.AudioRequest{Command: driver.AudioPlaybackPause, Playback: 1})
		if v := w.audio.mixer.voicesSnapshot(); len(v) != 1 || !v[0].paused {
			t.Error("the looping voice did not pause")
		} else if skip := v[0].play.skip; skip < soundRate/10 || skip >= 3*soundRate/10 {
			t.Errorf("the voice paused at frame %d, want inside its loop of %d to %d", skip, soundRate/10, 3*soundRate/10)
		}
	})
}

func TestLinuxAudioPlayerRetainsAudioFilterAndTogglesMono(t *testing.T) {
	if err := openLibs(); err != nil {
		t.Skip(err)
	}
	requireAudio(t, loadSound())
	path := filepath.Join(t.TempDir(), "track.wav")
	if err := os.WriteFile(path, audioTestWAV(600*time.Millisecond), 0o600); err != nil {
		t.Fatal(err)
	}
	w := startTestWindow(t, func(*core.Scope) core.Node { return core.View{} }, Options{Title: t.Name(), Width: 200, Height: 100})
	var p *linuxPlayer
	w.onLoop(t, func() {
		a := &linuxAudio{root: w, sounds: map[uint32]*linuxSound{}, players: map[uint32]*linuxPlayer{}}
		p = &linuxPlayer{owner: w, audio: a, id: 1, volume: 1}
		p.openFile(path)
	})
	defer w.onLoop(t, func() {
		if p != nil {
			p.close()
		}
	})

	readFilterChannels := func() int32 {
		var ch int32
		w.onLoop(t, func() {
			if p.stream == 0 || p.monoFilter == 0 {
				t.Fatalf("stream=%#x monoFilter=%#x, want non-zero", p.stream, p.monoFilter)
			}
			var filter uintptr
			key := cstr("audio-filter")
			gObjectGet(p.stream, key, &filter, uintptr(0))
			runtime.KeepAlive(key)
			if filter == 0 {
				t.Fatal("playbin audio-filter property is nil")
			}
			defer gstObjectUnref(filter)

			mono := gstBinGetByName(filter, cstr("mono"))
			if mono == 0 {
				t.Fatal("playbin audio-filter lost its mono capsfilter child")
			}
			defer gstObjectUnref(mono)
			if mono != p.monoFilter {
				t.Fatalf("mono capsfilter = %#x, want %#x", mono, p.monoFilter)
			}

			var caps uintptr
			capsKey := cstr("caps")
			gObjectGet(p.monoFilter, capsKey, &caps, uintptr(0))
			runtime.KeepAlive(capsKey)
			if caps == 0 {
				t.Fatal("mono capsfilter has nil caps")
			}
			defer gstMiniObjectUnref(caps)
			st := gstCapsGetStructure(caps, 0)
			if st == 0 || gstStructureGetInt(st, cstr("channels"), &ch) == 0 {
				t.Fatal("mono capsfilter caps missing channels field")
			}
		})
		return ch
	}

	if got := readFilterChannels(); got != 2 {
		t.Fatalf("initial audio-filter channels = %d, want 2", got)
	}
	w.onLoop(t, func() { p.setMono(true) })
	if got := readFilterChannels(); got != 1 {
		t.Fatalf("mono audio-filter channels = %d, want 1", got)
	}
	w.onLoop(t, func() { p.setMono(false) })
	if got := readFilterChannels(); got != 2 {
		t.Fatalf("restored audio-filter channels = %d, want 2", got)
	}
}

func TestWrapPulseMainloopLockPinsOSThread(t *testing.T) {
	var mu sync.Mutex
	var ownerTID int
	lock, unlock := wrapPulseMainloopLock(
		func(ml uintptr) {
			if ml != 0x42 {
				t.Errorf("lock ml = %#x, want 0x42", ml)
			}
			mu.Lock()
			ownerTID = syscall.Gettid()
		},
		func(ml uintptr) {
			if ml != 0x42 {
				t.Errorf("unlock ml = %#x, want 0x42", ml)
			}
			if got := syscall.Gettid(); got != ownerTID {
				t.Errorf("rawUnlock ran on TID %d, want lock owner TID %d", got, ownerTID)
			}
			ownerTID = 0
			mu.Unlock()
		},
	)

	stopChurn := make(chan struct{})
	var churnWG sync.WaitGroup
	for range 4 {
		churnWG.Go(func() {
			for {
				select {
				case <-stopChurn:
					return
				default:
					runtime.LockOSThread()
					runtime.Gosched()
					runtime.UnlockOSThread()
				}
			}
		})
	}
	defer func() {
		close(stopChurn)
		churnWG.Wait()
	}()

	var wg sync.WaitGroup
	for range 8 {
		wg.Go(func() {
			for range 16 {
				lock(0x42)
				runtime.Gosched()
				time.Sleep(100 * time.Microsecond)
				unlock(0x42)
			}
		})
	}
	wg.Wait()

	panicLock, _ := wrapPulseMainloopLock(
		func(uintptr) { panic("boom") },
		func(uintptr) {},
	)
	func() {
		defer func() {
			if r := recover(); r != "boom" {
				t.Fatalf("recover = %v, want boom", r)
			}
		}()
		panicLock(0x42)
	}()
}

// TestLinuxAudioSoundStartsAtItsOffset queues playbacks of a 400 ms sound at their offsets in the mixer: one 150 ms in queues the 250 ms after it, a looping one over 100 to 300 ms that starts 350 ms in starts its first copy 150 ms in, inside its loop, and one at the end that does not loop queues nothing.
func TestLinuxAudioSoundStartsAtItsOffset(t *testing.T) {
	w, _ := audioTestWindow(t)
	const total = 4 * soundRate / 10
	pcm := make([]byte, total*soundFrameBytes)
	queued := map[uint32]soundPlayback{}
	opened := false
	w.onLoop(t, func() {
		mixer := soundMixerTo("fakesink sync=true")
		if mixer == nil {
			return
		}
		opened = true
		defer mixer.close()
		w.audio = &linuxAudio{root: w, sounds: map[uint32]*linuxSound{1: {owner: w, pcm: pcm}}, players: map[uint32]*linuxPlayer{}, mixer: mixer}
		w.audio.play(1, &driver.AudioRequest{Command: driver.AudioPlay, Playback: 1, Volume: 0, Rate: 1, Position: 150 * time.Millisecond})
		w.audio.play(1, &driver.AudioRequest{Command: driver.AudioPlay, Playback: 2, Volume: 0, Rate: 1, Loop: true, LoopStart: 100 * time.Millisecond, LoopEnd: 300 * time.Millisecond, Position: 350 * time.Millisecond})
		w.audio.play(1, &driver.AudioRequest{Command: driver.AudioPlay, Playback: 3, Volume: 0, Rate: 1, Position: 400 * time.Millisecond})
		mixer.send(func() {
			for _, p := range mixer.pending {
				queued[p.playback] = p
			}
			for _, v := range mixer.voices {
				queued[v.play.playback] = v.play
			}
		})
		mixer.sync()
		w.audio.mixer = nil
	})
	if !opened {
		t.Fatal("the native mixer did not open its test output")
	}
	if p, ok := queued[1]; !ok || len(p.pcm) != (total-15*soundRate/100)*soundFrameBytes {
		t.Errorf("the playback 150 ms in queued %d frames (%v), want the %d after its offset", len(p.pcm)/soundFrameBytes, ok, total-15*soundRate/100)
	}
	if p, ok := queued[2]; !ok || p.skip != 15*soundRate/100 || p.loopFrom != soundRate/10 || p.loopTo != 3*soundRate/10 {
		t.Errorf("the looping playback 350 ms in starts at frame %d and loops %d to %d (%v), want %d, inside %d to %d", p.skip, p.loopFrom, p.loopTo, ok, 15*soundRate/100, soundRate/10, 3*soundRate/10)
	}
	if _, ok := queued[3]; ok {
		t.Error("the playback at the end of its sound was queued")
	}
}

// A file that changed on disk is heard after Replace, over a loop of the old one that plays on until it is stopped.
func TestLinuxAudioReplaceIsHeard(t *testing.T) {
	w, cx := audioTestWindow(t)
	level := func(v float64) []byte {
		return levelTestWAV(struct {
			d     time.Duration
			level float64
		}{time.Second, v})
	}
	file := filepath.Join(t.TempDir(), "cue.wav")
	write := func(data []byte) {
		t.Helper()
		if err := os.WriteFile(file, data, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	var sink uintptr
	w.onLoop(t, func() {
		mixer := soundMixerTo("appsink name=output max-buffers=4 drop=true")
		if mixer == nil {
			return
		}
		sink = gstBinGetByName(mixer.pipeline, cstr("output"))
		w.audio = &linuxAudio{root: w, sounds: map[uint32]*linuxSound{}, players: map[uint32]*linuxPlayer{}, mixer: mixer}
	})
	if sink == 0 {
		t.Fatal("the native mixer did not open its test output")
	}
	defer w.onLoop(t, func() {
		gstObjectUnref(sink)
		if w.audio.mixer != nil {
			w.audio.mixer.close()
			w.audio.mixer = nil
		}
	})
	hear := func(when string, want float64) {
		t.Helper()
		heard := float32(math.NaN())
		for deadline := time.Now().Add(5 * time.Second); time.Now().Before(deadline); {
			sample := gstAppSinkTryPullSample(sink, uint64(20*time.Millisecond))
			if sample == 0 {
				continue
			}
			var data [4]byte
			copied := gstBufferExtract(gstSampleGetBuffer(sample), 0, unsafe.Pointer(&data[0]), 4)
			gstMiniObjectUnref(sample)
			if copied == 4 {
				heard = math.Float32frombits(binary.LittleEndian.Uint32(data[:]))
				if math.Abs(float64(heard)-want) < 0.01 {
					return
				}
			}
		}
		t.Fatalf("%s: heard %v, want %v", when, heard, want)
	}

	write(level(0.25))
	loaded := make(chan *core.Sound, 1)
	cx.Post(func() {
		cx.LoadSound(core.AudioSource{URI: file}, func(s *core.Sound, err error) {
			if err != nil {
				t.Error(err)
			}
			loaded <- s
		})
	})
	sound := awaitAudio(t, loaded)
	if sound == nil {
		return
	}
	var old, fresh *core.Playback
	cx.Post(func() { old = sound.Play(core.SoundVoice{Loop: true}) })
	hear("the first file", 0.25)

	replaced := make(chan error, 1)
	replace := func() error {
		cx.Post(func() { sound.Replace(core.AudioSource{URI: file}, func(err error) { replaced <- err }) })
		return awaitAudio(t, replaced)
	}
	write([]byte("not audio"))
	if err := replace(); !errors.Is(err, core.AudioDecode) {
		t.Fatalf("replacing with a broken file: %v, want %v", err, core.AudioDecode)
	}
	hear("after a broken file", 0.25)
	write(level(0.125))
	if err := replace(); err != nil {
		t.Fatal(err)
	}
	hear("the old loop after the swap", 0.25)
	cx.Post(func() { fresh = sound.Play(core.SoundVoice{Loop: true}) })
	hear("both", 0.375)
	cx.Post(func() { old.Stop() })
	hear("the new file alone", 0.125)
	w.engine.Sync()
	w.onLoop(t, func() {
		if n := len(w.audio.sounds); n != 1 {
			t.Errorf("%d sounds decoded after the old loop stopped, want the new one alone", n)
		}
	})
	cx.Post(func() { fresh.Stop() })
	hear("silence", 0)
}

// A hundred replacements under a playing sound leave the platform one decoded sound.
func TestLinuxAudioReplaceFreesWhatItReplaced(t *testing.T) {
	w, cx := audioTestWindow(t)
	type held struct {
		sounds, voices int
		pcm            int
	}
	measure := func() (h held) {
		w.engine.Sync()
		w.onLoop(t, func() {
			h.sounds = len(w.audio.sounds)
			for _, s := range w.audio.sounds {
				h.pcm += len(s.pcm)
			}
			if w.audio.mixer != nil {
				h.voices = len(w.audio.mixer.voicesSnapshot())
			}
		})
		return h
	}
	file := filepath.Join(t.TempDir(), "cue.wav")
	write := func() {
		t.Helper()
		if err := os.WriteFile(file, audioTestWAV(4*time.Second), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	write()
	loaded := make(chan *core.Sound, 1)
	cx.Post(func() { cx.LoadSound(core.AudioSource{URI: file}, func(s *core.Sound, _ error) { loaded <- s }) })
	sound := awaitAudio(t, loaded)
	if sound == nil {
		t.Fatal("the sound did not load")
	}
	before := measure()
	rss := residentBytes(t)
	var during held
	var peak int64
	var loop *core.Playback
	replaced := make(chan error, 1)
	for i := range 100 {
		write()
		cx.Post(func() {
			previous := loop
			loop = sound.Play(core.SoundVoice{Loop: true, Muted: true})
			if previous != nil {
				previous.Stop()
			}
			sound.Replace(core.AudioSource{URI: file}, func(err error) { replaced <- err })
		})
		if err := awaitAudio(t, replaced); err != nil {
			t.Fatalf("replacement %d: %v", i, err)
		}
		h := measure()
		during.sounds, during.pcm, during.voices = max(during.sounds, h.sounds), max(during.pcm, h.pcm), max(during.voices, h.voices)
		peak = max(peak, residentBytes(t))
	}
	cx.Post(func() { loop.Stop() })
	after := measure()
	runtime.GC()
	t.Logf("decoded before %+v, during %+v, after %+v; resident %d MiB before, %d peak, %d after", before, during, after, rss>>20, peak>>20, residentBytes(t)>>20)
	if before.sounds != 1 || after != before {
		t.Fatalf("after 100 replacements the platform holds %+v, want %+v", after, before)
	}
	if during.sounds > 2 || during.pcm > 2*before.pcm {
		t.Fatalf("during the replacements the platform held %+v, want at most the old sound and the new", during)
	}
}

// residentBytes is the memory the process has resident.
func residentBytes(t *testing.T) int64 {
	t.Helper()
	b, err := os.ReadFile("/proc/self/statm")
	if err != nil {
		t.Fatal(err)
	}
	var size, resident int64
	if _, err := fmt.Sscan(string(b), &size, &resident); err != nil {
		t.Fatal(err)
	}
	return resident * int64(os.Getpagesize())
}
