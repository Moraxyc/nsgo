//go:build linux && !android

package linux

import (
	"net"
	"os"
	"path/filepath"
	"sync/atomic"
	"syscall"
	"testing"
	"time"

	"github.com/ebitengine/purego"

	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/internal/driver"
	"github.com/nsgo-dev/nsgo/internal/platform/mp3tag/mp3tagtest"
)

// freedStreams counts GStreamer pipelines as they are finalized.
type freedStreams struct {
	weakRef func(uintptr, uintptr, uintptr)
	notify  uintptr
	left    atomic.Int32
}

func newFreedStreams() *freedStreams {
	f := &freedStreams{}
	purego.RegisterLibFunc(&f.weakRef, gobjectLib, "g_object_weak_ref")
	f.notify = purego.NewCallback(func(_, _ uintptr) { f.left.Add(-1) })
	return f
}

func (f *freedStreams) watch(stream uintptr) {
	if stream != 0 {
		f.left.Add(1)
		f.weakRef(stream, f.notify, 0)
	}
}

func (f *freedStreams) await(t *testing.T) {
	t.Helper()
	for deadline := time.Now().Add(20 * time.Second); f.left.Load() != 0; time.Sleep(10 * time.Millisecond) {
		if time.Now().After(deadline) {
			t.Fatalf("%d closed streams still held", f.left.Load())
		}
	}
}

// hangingOutput makes every PulseAudio connection hang, from a server that accepts it and never answers, as an audio output does that hangs while it opens. The streaming thread opening it holds playbin's locks meanwhile. reached reports a connection that hangs, and release ends them.
func hangingOutput(t *testing.T) (reached func() bool, release func()) {
	t.Helper()
	if !loadSound() || !gstFeature("playbin") || !gstFeature("pulsesink") {
		t.Skip("GStreamer has no PulseAudio output")
	}
	dir, err := os.MkdirTemp("", "nsgo-pulse") // t.TempDir's path can be too long for a socket.
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.RemoveAll(dir) })
	l, err := net.Listen("unix", filepath.Join(dir, "native"))
	if err != nil {
		t.Fatal(err)
	}
	done, hung := make(chan struct{}), make(chan struct{}, 1)
	go func() {
		for {
			c, err := l.Accept()
			if err != nil {
				return
			}
			go func() {
				<-done
				c.Close()
			}()
			select {
			case hung <- struct{}{}:
			default:
			}
		}
	}()
	t.Setenv("PULSE_SERVER", "unix:"+l.Addr().String())
	var released atomic.Bool
	release = func() {
		if !released.Swap(true) {
			l.Close()
			close(done)
		}
	}
	t.Cleanup(release)
	return func() bool {
		select {
		case <-hung:
			time.Sleep(100 * time.Millisecond) // The sink waits for the answer by then.
			return true
		case <-time.After(5 * time.Second):
			return false
		}
	}, release
}

// prompt runs fn on the GTK thread, failing if it waits there for the output.
func prompt(t *testing.T, w *window, release func(), what string, fn func()) {
	t.Helper()
	done := make(chan struct{})
	w.post(func() { fn(); close(done) })
	select {
	case <-done:
	case <-time.After(3 * time.Second):
		t.Errorf("%s waited for the audio output on the GTK thread", what)
		release()
		<-done
	}
}

// TestLinuxAudioPlayerDoesNotWaitForItsOutputToOpen commands, closes and quits with players whose output hangs while it opens. playbin opens it holding its source's lock as it picks an MP3's decoder, and holding playsink's for a WAV, which needs none.
func TestLinuxAudioPlayerDoesNotWaitForItsOutputToOpen(t *testing.T) {
	if testing.Short() {
		t.Skip("opens a window")
	}
	for name, data := range map[string][]byte{"sound.mp3": mp3tagtest.Files[0].Data, "sound.wav": audioTestWAV(time.Second)} {
		for how, quit := range map[string]bool{"closed": false, "quit": true} {
			t.Run(name+" "+how, func(t *testing.T) {
				reached, release := hangingOutput(t)
				path := filepath.Join(t.TempDir(), name)
				if err := os.WriteFile(path, data, 0600); err != nil {
					t.Fatal(err)
				}
				w := startTestWindow(t, func(*core.Scope) core.Node { return core.View{} }, Options{Title: t.Name(), Width: 200, Height: 100})
				freed := newFreedStreams()
				command := func(req driver.AudioRequest) func() {
					return func() { w.audioCommand(1, &req) }
				}
				prompt(t, w, release, "opening", func() {
					command(driver.AudioRequest{Command: driver.AudioOpen, Source: driver.ImageSource{URI: path}, Volume: 1, Rate: 1})()
					command(driver.AudioRequest{Command: driver.AudioResume})()
				})
				if !reached() {
					t.Fatal("the player did not open the PulseAudio output")
				}
				w.onLoop(t, func() { freed.watch(w.audio.players[1].stream) })
				prompt(t, w, release, "setting the volume", command(driver.AudioRequest{Command: driver.AudioSet, Volume: 0.5, Rate: 1}))
				prompt(t, w, release, "seeking", command(driver.AudioRequest{Command: driver.AudioSeek, Position: time.Millisecond}))
				prompt(t, w, release, "choosing an output", command(driver.AudioRequest{Command: driver.AudioSetOutputDevice, Device: "speakers"}))
				prompt(t, w, release, "pausing", command(driver.AudioRequest{Command: driver.AudioPause}))
				if quit {
					prompt(t, w, release, "closing the window's audio", w.closeAudio)
				} else {
					prompt(t, w, release, "closing", command(driver.AudioRequest{Command: driver.AudioClose}))
				}
				if freed.left.Load() == 0 {
					t.Error("the stream was freed while its output still hung, so nothing was tested")
				}
				release()
				freed.await(t)
			})
		}
	}
}

// TestVideoVolumeDoesNotWaitForItsOutputToOpen changes the volume of a video whose audio output hangs while it opens, then closes it.
func TestVideoVolumeDoesNotWaitForItsOutputToOpen(t *testing.T) {
	if testing.Short() {
		t.Skip("opens a window")
	}
	reached, release := hangingOutput(t)
	path := filepath.Join(t.TempDir(), "volume.webm")
	if err := os.WriteFile(path, videoRateClip, 0600); err != nil {
		t.Fatal(err)
	}
	w := startTestWindow(t, func(*core.Scope) core.Node {
		return core.Video{Source: path, Style: core.Style{Width: core.Pt(240), Height: core.Pt(180)}}
	}, Options{Title: t.Name(), Width: 300, Height: 240})
	if !reached() {
		t.Skip("GStreamer did not play the video's sound through PulseAudio")
	}
	var v *view
	prompt(t, w, release, "opening", func() {
		for _, candidate := range w.views {
			if candidate != nil && candidate.video != nil {
				v = candidate
			}
		}
	})
	if v == nil || v.video.player == nil {
		t.Skip("the video does not play through GstPlay")
	}
	play := v.video.player.play
	prompt(t, w, release, "changing the volume", func() {
		c := v.video.config
		c.Muted, c.Volume = true, 0.25
		w.configureVideo(v, &c)
		c.Volume = 0.5
		w.configureVideo(v, &c)
	})
	release()
	// The change made while the output hung is set once it no longer does.
	deadline := time.Now().Add(10 * time.Second)
	for {
		var muted int32
		var volume float64
		gObjectGet(play, cstr("mute"), &muted, uintptr(0))
		gObjectGet(play, cstr("volume"), &volume, uintptr(0))
		if muted != 0 && volume > 0.12 && volume < 0.13 {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("the video has mute %d and volume %g, want 1 and 0.125", muted, volume)
		}
		time.Sleep(10 * time.Millisecond)
	}
	prompt(t, w, release, "closing", func() { w.closeVideo(v) })
}

// TestLinuxAudioPlayerIsSilentOnceClosed closes a playing player, whose stream is paused, which stops its output, when close returns, and is freed after it.
func TestLinuxAudioPlayerIsSilentOnceClosed(t *testing.T) {
	w, cx := audioTestWindow(t)
	freed := newFreedStreams()
	played := make(chan error, 1)
	cx.Post(func() {
		p := cx.NewAudioPlayer(core.AudioSource{Data: audioTestWAV(1200 * time.Millisecond)}, core.AudioPlayerOptions{})
		p.Play(func(err error) { played <- err })
	})
	if err := awaitAudio(t, played); err != nil {
		t.Fatal(err)
	}
	setState := gstElementSetState
	var paused, torndown atomic.Uintptr
	var gtkThread int
	w.onLoop(t, func() {
		gtkThread = syscall.Gettid()
		gstElementSetState = func(e uintptr, state int32) int32 {
			ret := setState(e, state)
			if state == gstStatePaused {
				paused.Store(e)
			} else if syscall.Gettid() == gtkThread {
				torndown.Store(e)
			}
			return ret
		}
		players := w.audioRoot().audio.players
		if len(players) != 1 {
			t.Errorf("%d players are open, want 1", len(players))
		}
		for id, p := range players {
			stream := p.stream
			freed.watch(stream)
			w.audioCommand(id, &driver.AudioRequest{Command: driver.AudioClose})
			if paused.Load() != stream {
				t.Error("the player closed without pausing its stream")
			}
			if p.stream != 0 || p.bus != 0 {
				t.Error("the closed player still reads its stream's bus")
			}
		}
	})
	freed.await(t)
	w.onLoop(t, func() { gstElementSetState = setState })
	if torndown.Load() != 0 {
		t.Error("the stream was torn down on the GTK thread")
	}
}

// TestOutputWatchDoesNotWaitForTheServer watches the output devices, as a read of audio.OutputDevices does, while the sound server hangs.
func TestOutputWatchDoesNotWaitForTheServer(t *testing.T) {
	if testing.Short() {
		t.Skip("opens a window")
	}
	reached, release := hangingOutput(t)
	if gstDeviceMonitorNew == nil {
		t.Skip("GStreamer has no device monitor")
	}
	w := startTestWindow(t, func(*core.Scope) core.Node { return core.View{} }, Options{Title: t.Name(), Width: 200, Height: 100})
	prompt(t, w, release, "watching the outputs", func() { w.audioCommand(0, &driver.AudioRequest{Command: driver.AudioObserve}) })
	if !reached() {
		t.Skip("no device provider asks PulseAudio")
	}
	freed := newFreedStreams()
	w.onLoop(t, func() { freed.watch(w.audio.deviceMonitor) })
	pop := gstBusTimedPopFiltered
	var pops atomic.Int32
	w.onLoop(t, func() {
		gstBusTimedPopFiltered = func(bus uintptr, timeout uint64, types uint32) uintptr {
			pops.Add(1)
			return pop(bus, timeout, types)
		}
	})
	prompt(t, w, release, "ending the watch", w.closeAudio)
	time.Sleep(500 * time.Millisecond)
	if n := pops.Load(); n > 3 {
		t.Errorf("ending the watch looked for messages %d times while the server hung", n)
	}
	release()
	freed.await(t)
	w.onLoop(t, func() { gstBusTimedPopFiltered = pop })
}
