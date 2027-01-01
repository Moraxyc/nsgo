//go:build linux && !android

package linux

import (
	"testing"
	"time"

	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/internal/driver"
)

// TestLinuxAudioMixerStaysOpenWhenIdle keeps the mixer between plays, as NSH's does (sound.rs:345-365, closed only with the engine at :493-498): closing it runs on the GTK thread, and PipeWire need not answer there.
func TestLinuxAudioMixerStaysOpenWhenIdle(t *testing.T) {
	requireAudio(t, loadSound())
	w := startTestWindow(t, func(*core.Scope) core.Node { return core.View{} }, Options{Title: t.Name(), Width: 200, Height: 100})
	var mixer *soundMixer
	w.onLoop(t, func() {
		mixer = soundMixerTo("fakesink sync=true")
		if mixer == nil {
			return
		}
		w.audio = &linuxAudio{root: w, sounds: map[uint32]*linuxSound{}, players: map[uint32]*linuxPlayer{}, mixer: mixer}
		w.audio.ensureTick()
	})
	if mixer == nil {
		t.Fatal("the native mixer did not open its test output")
	}
	defer w.onLoop(t, func() {
		if w.audio != nil && w.audio.mixer != nil {
			w.audio.mixer.close()
			w.audio.mixer = nil
		}
	})

	time.Sleep(2500 * time.Millisecond)
	w.onLoop(t, func() {
		if w.audio.mixer != mixer {
			t.Fatal("the mixer closed while idle")
		}
		if w.audio.timer != 0 {
			t.Fatal("the idle audio tick did not stop")
		}
	})

	// Decoded PCM as decodeSound leaves it, 100 ms of 48 kHz stereo float32: a WAV here would need wavparse, which a bare GStreamer install does not always have.
	pcm := make([]byte, 4800*2*4)
	w.onLoop(t, func() {
		w.audio.sounds[1] = &linuxSound{owner: w, pcm: pcm}
		w.audio.play(1, &driver.AudioRequest{Playback: 1, Volume: 1, Rate: 1})
		if w.audio.mixer != mixer {
			t.Fatal("the play opened a new mixer")
		}
		if v := mixer.voicesSnapshot(); len(v) != 1 {
			t.Fatalf("the play left %d voices on the open mixer, want 1", len(v))
		}
	})
}

// TestLinuxAudioSilenceBetweenPlaysIsNotAGap ports NSH's the_silence_between_plays_is_not_a_gap (sound.rs:816-825): an audio sink drops a gap rather than writing it, which loses its place in the output and cuts the first milliseconds of the next play.
func TestLinuxAudioSilenceBetweenPlaysIsNotAGap(t *testing.T) {
	requireAudio(t, loadSound())
	mixer := soundMixerTo("appsink name=output max-buffers=0")
	if mixer == nil {
		t.Fatal("the native mixer did not open its test output")
	}
	defer mixer.close()
	mixer.sync()
	sink := gstBinGetByName(mixer.pipeline, cstr("output"))
	if sink == 0 {
		t.Fatal("the mixer has no test output")
	}
	defer gstObjectUnref(sink)
	// Under live aggregation, audiomixer may emit a startup timeout gap buffer before audiotestsrc delivers its first 10 ms chunk; steady-state idle buffers must never carry the gap flag.
	const wantConsecutive = 3
	consecutive := 0
	for i := 0; i < 6 && consecutive < wantConsecutive; i++ {
		sample := gstAppSinkTryPullSample(sink, uint64(250*time.Millisecond))
		if sample == 0 {
			t.Fatal("the mixer produced no sample")
		}
		buffer := gstSampleGetBuffer(sample)
		if buffer == 0 {
			gstMiniObjectUnref(sample)
			t.Fatal("the mixer's sample holds no buffer")
		}
		isGap := gstBufferGetFlags(buffer)&gstBufferFlagGap != 0
		gstMiniObjectUnref(sample)
		if isGap {
			if i >= 2 {
				t.Fatal("the silence between plays is a gap, which a sink drops and which cuts the start of the next play")
			}
			consecutive = 0
			continue
		}
		consecutive++
	}
	if consecutive < wantConsecutive {
		t.Fatal("the silence between plays is a gap, which a sink drops and which cuts the start of the next play")
	}
}

// TestLinuxAudioMixerOutlivesALateSource holds the source's first buffer back past the mixer's timeouts, as a busy machine can: the mixer plays silence and goes on, where it would end its stream and leave the app without sound.
func TestLinuxAudioMixerOutlivesALateSource(t *testing.T) {
	requireAudio(t, loadSound())
	pipeline, message := soundPipeline(soundMixerDesc("appsrc is-live=true format=time", "appsink name=output sync=false"))
	if pipeline == 0 {
		t.Fatalf("the mixer's pipeline did not open: %v", message)
	}
	defer gstObjectUnref(pipeline)
	defer gstElementSetState(pipeline, gstStateNull)
	sink := gstBinGetByName(pipeline, cstr("output"))
	if sink == 0 {
		t.Fatal("the mixer has no test output")
	}
	defer gstObjectUnref(sink)
	if gstElementSetState(pipeline, gstStatePlaying) == gstStateChangeFail {
		t.Fatal("the mixer did not start")
	}
	for i := range 5 {
		sample := gstAppSinkTryPullSample(sink, uint64(5*time.Second))
		if sample == 0 {
			t.Fatalf("the mixer gave %d buffers of silence and no more; its stream ended: %v", i, gstAppSinkIsEOS(sink) != 0)
		}
		gstMiniObjectUnref(sample)
	}
}
