//go:build linux && !android

package linux

import (
	"testing"
	"time"
)

func TestTrackVoicePushFailedBlamesOnlyHealthyMixer(t *testing.T) {
	t.Run("closed mixer", func(t *testing.T) {
		m := &soundMixer{closed: true}
		v := &trackVoice{mixer: m}
		v.pushFailedOnThread()
		if v.failed.Load() {
			t.Fatal("pushFailedOnThread blamed the voice for a closed mixer")
		}
	})

	t.Run("broken mixer", func(t *testing.T) {
		m := &soundMixer{}
		m.fail("output lost")
		v := &trackVoice{mixer: m}
		v.pushFailedOnThread()
		if v.failed.Load() {
			t.Fatal("pushFailedOnThread blamed the voice for a broken mixer")
		}
	})

	t.Run("healthy mixer", func(t *testing.T) {
		m := &soundMixer{}
		v := &trackVoice{mixer: m}
		v.pushFailedOnThread()
		if !v.failed.Load() {
			t.Fatal("pushFailedOnThread did not mark voice failed on a healthy mixer")
		}
	})
}

func TestTrackVoiceFillRefusesClosedMixerWithoutFailing(t *testing.T) {
	m := &soundMixer{closed: true}
	now := time.Now()
	v := &trackVoice{mixer: m, started: now}
	track := pcmTrack(make([]byte, soundRate*soundFrameBytes))
	if !v.fill(now, track, true, func() int { return 0 }, func() int { return -1 }) {
		t.Fatal("fill failed the voice when its mixer was closed")
	}
	if v.failed.Load() {
		t.Fatal("fill marked the voice failed when its mixer was closed")
	}
}

func TestTrackVoiceAdvanceClampsBackwardClockSync(t *testing.T) {
	now := time.Now()
	v := &trackVoice{
		started: now.Add(-40 * time.Millisecond),
		pieces: []trackVoicePiece{
			{at: 2400, from: 28800, count: 2400},
		},
		played: 1,
		queued: 4800,
	}
	frame, laps, done := v.advance(now)
	if frame != 28800 || laps != 0 || done {
		t.Fatalf("advance() = (%d, %d, %v), want (28800, 0, false)", frame, laps, done)
	}
}

func TestLinuxPlayerMixerRecoveryPredicates(t *testing.T) {
	healthy := &soundMixer{}
	other := &soundMixer{}
	closed := &soundMixer{closed: true}
	broken := &soundMixer{}
	broken.fail("device unplugged")
	track := pcmTrack(make([]byte, soundRate*soundFrameBytes))

	audio := &linuxAudio{mixer: healthy}
	p := &linuxPlayer{audio: audio, wanted: true, track: track}

	if !p.needsVoiceStart() {
		t.Fatal("needsVoiceStart() = false with nil starting, want true")
	}
	p.starting = healthy
	if p.needsVoiceStart() {
		t.Fatal("needsVoiceStart() = true while waiting on current healthy mixer, want false")
	}
	p.starting = other
	if !p.needsVoiceStart() {
		t.Fatal("needsVoiceStart() = false when starting mixer is no longer current, want true")
	}
	audio.mixer = closed
	p.starting = closed
	if !p.needsVoiceStart() {
		t.Fatal("needsVoiceStart() = false when starting mixer is closed, want true")
	}
	audio.mixer = broken
	p.starting = broken
	if !p.needsVoiceStart() {
		t.Fatal("needsVoiceStart() = false when starting mixer is broken, want true")
	}

	audio.mixer = healthy
	p.voice = &trackVoice{mixer: healthy}
	if p.voiceLost() {
		t.Fatal("voiceLost() = true on healthy current mixer, want false")
	}
	p.voice = &trackVoice{mixer: other}
	if !p.voiceLost() {
		t.Fatal("voiceLost() = false when voice belongs to replaced mixer, want true")
	}
	audio.mixer = closed
	p.voice = &trackVoice{mixer: closed}
	if !p.voiceLost() {
		t.Fatal("voiceLost() = false when current mixer is closed, want true")
	}
	audio.mixer = broken
	p.voice = &trackVoice{mixer: broken}
	if !p.voiceLost() {
		t.Fatal("voiceLost() = false when current mixer is broken, want true")
	}
	audio.mixer = healthy
	v := &trackVoice{mixer: healthy}
	v.gone.Store(true)
	p.voice = v
	if !p.voiceLost() {
		t.Fatal("voiceLost() = false when voice is marked gone, want true")
	}
}
