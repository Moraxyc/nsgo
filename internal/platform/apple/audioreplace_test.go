//go:build darwin && !ios

package apple

import (
	"errors"
	"math"
	"os"
	"path/filepath"
	"sync/atomic"
	"testing"
	"time"
	"unsafe"

	"github.com/ebitengine/purego/objc"

	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/internal/driver"
	"github.com/nsgo-dev/nsgo/internal/engine"
	"github.com/nsgo-dev/nsgo/internal/platform/objcblock"
)

// audioPlatform is a platform that shows nothing and gives a test's Audio what the app asks of its sounds.
type audioPlatform struct {
	TextEngine
	audio *Audio
}

func (p audioPlatform) Mount(b *driver.MountBatch) {
	OnMain(func() {
		for _, it := range b.Items {
			if it.Kind == driver.ItemAudio {
				p.audio.Handle(it.Count, it.Audio())
			}
		}
	})
}
func (audioPlatform) RequestFrame()             {}
func (audioPlatform) SubmitGPU(driver.GPUFrame) {}
func (audioPlatform) EnableAudio()              {}

// TestReplaceIsHeard has a file that changed on disk heard after Sound.Replace, over a loop of the old one that plays on until it is stopped and whose buffer then goes.
func TestReplaceIsHeard(t *testing.T) {
	const rate = 44100
	ta := newTestAudio(t)
	var eng atomic.Pointer[engine.Engine]
	ta.audio.dispatch = func(ev driver.Event) { eng.Load().Dispatch(ev) }
	if reason := ta.outputUnavailable(); reason != "" {
		t.Skip(reason)
	}
	// heard is the level of the mixer's last buffer when it held one level throughout.
	var heard atomic.Uint32
	ta.native(func() {
		mixer := ta.audio.engine.Send(sel("mainMixerNode"))
		tap := objcblock.New(func(_ objc.Block, buffer, _ objc.ID) {
			count := int(objc.Send[uint32](buffer, sel("frameLength")))
			channels := objc.Send[**float32](buffer, sel("floatChannelData"))
			if count == 0 || channels == nil || *channels == nil {
				return
			}
			samples := unsafe.Slice(*channels, count)
			for _, v := range samples {
				if math.Abs(float64(v-samples[0])) > 0.002 {
					return
				}
			}
			heard.Store(math.Float32bits(samples[0]))
		})
		mixer.Send(sel("installTapOnBus:bufferSize:format:block:"), uint(0), uint32(1024), objc.ID(0), tap)
		tap.Release()
	})
	defer ta.native(func() {
		if ta.audio.engine != 0 {
			ta.audio.engine.Send(sel("mainMixerNode")).Send(sel("removeTapOnBus:"), uint(0))
		}
	})
	level := func() float64 { return float64(math.Float32frombits(heard.Load())) }
	hear := func(when string, ok func(float64) bool) float64 {
		t.Helper()
		for deadline := time.Now().Add(5 * time.Second); time.Now().Before(deadline); time.Sleep(10 * time.Millisecond) {
			if v := level(); ok(v) {
				// Held for a while, not passed on the way.
				time.Sleep(150 * time.Millisecond)
				if v := level(); ok(v) {
					return v
				}
			}
		}
		t.Fatalf("%s: heard %v", when, level())
		return 0
	}
	near := func(want float64) func(float64) bool {
		return func(v float64) bool { return math.Abs(v-want) < 0.01 }
	}

	scope := make(chan *core.Scope, 1)
	e := engine.Start(audioPlatform{audio: ta.audio}, func(cx *core.Scope) core.Node {
		scope <- cx
		return core.View{}
	}, engine.Options{Environment: driver.Environment{Audio: true, AudioPlaybackControls: true}})
	eng.Store(e)
	defer e.Close()
	cx := <-scope
	file := filepath.Join(t.TempDir(), "cue.wav")
	write := func(data []byte) {
		t.Helper()
		if err := os.WriteFile(file, data, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	answer := func(what string, ch chan error) error {
		t.Helper()
		select {
		case err := <-ch:
			return err
		case <-time.After(7 * time.Second):
			t.Fatalf("%s did not answer", what)
			return nil
		}
	}

	write(levelWAV(time.Second, rate, 8000))
	var sound *core.Sound
	var old, fresh *core.Playback
	answered := make(chan error, 1)
	cx.Post(func() {
		cx.LoadSound(core.AudioSource{URI: file}, func(s *core.Sound, err error) { sound = s; answered <- err })
	})
	if err := answer("LoadSound", answered); err != nil {
		t.Fatal(err)
	}
	cx.Post(func() { old = sound.Play(core.SoundVoice{Loop: true}) })
	one := hear("the first file", func(v float64) bool { return v > 0.05 })

	replace := func() error {
		cx.Post(func() { sound.Replace(core.AudioSource{URI: file}, func(err error) { answered <- err }) })
		return answer("Replace", answered)
	}
	write([]byte("not audio"))
	if err := replace(); !errors.Is(err, core.AudioDecode) {
		t.Fatalf("replacing with a broken file: %v, want %v", err, core.AudioDecode)
	}
	hear("after a broken file", near(one))
	write(levelWAV(time.Second, rate, 4000))
	if err := replace(); err != nil {
		t.Fatal(err)
	}
	hear("the old loop after the swap", near(one))
	cx.Post(func() { fresh = sound.Play(core.SoundVoice{Loop: true}) })
	hear("both", near(1.5*one))
	sounds := func() (n int) {
		e.Sync()
		onMain(func() { n = len(ta.audio.sounds) })
		return n
	}
	if n := sounds(); n != 2 {
		t.Fatalf("%d sounds decoded while both play, want 2", n)
	}
	cx.Post(func() { old.Stop() })
	hear("the new file alone", near(0.5*one))
	if n := sounds(); n != 1 {
		t.Fatalf("%d sounds decoded after the old loop stopped, want the new one alone", n)
	}
	cx.Post(func() { fresh.Stop() })
	hear("silence", near(0))
	t.Logf("the first file at %.4f", one)
}
