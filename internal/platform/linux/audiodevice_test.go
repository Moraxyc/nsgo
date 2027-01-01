//go:build linux && !android

package linux

import (
	"bytes"
	"errors"
	"maps"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/internal/driver"
)

// testOutputs is a PulseAudio server of the test's own with two null sinks, "first", its default, and "second".
type testOutputs struct{ t *testing.T }

func (o testOutputs) pactl(args ...string) string {
	o.t.Helper()
	out, err := exec.Command("pactl", args...).CombinedOutput()
	if err != nil {
		o.t.Fatalf("pactl %v: %s", args, out)
	}
	return string(out)
}

// streams is how many streams play to each sink.
func (o testOutputs) streams() map[string]int {
	names, on := map[string]string{}, map[string]int{}
	for line := range strings.Lines(o.pactl("list", "short", "sinks")) {
		if f := strings.Fields(line); len(f) > 1 {
			names[f[0]] = f[1]
		}
	}
	for line := range strings.Lines(o.pactl("list", "short", "sink-inputs")) {
		if f := strings.Fields(line); len(f) > 1 {
			on[names[f[1]]]++
		}
	}
	return on
}

// await waits until one stream plays, to sink.
func (o testOutputs) await(when, sink string) {
	o.t.Helper()
	want := map[string]int{sink: 1}
	var got map[string]int
	for deadline := time.Now().Add(3 * time.Second); time.Now().Before(deadline); time.Sleep(20 * time.Millisecond) {
		if got = o.streams(); maps.Equal(got, want) {
			return
		}
	}
	o.t.Fatalf("%s: streams on %v, want %v", when, got, want)
}

// choose calls SetAudioOutputDevice.
func (o testOutputs) choose(cx *core.Scope, id string) {
	o.t.Helper()
	done := make(chan error, 1)
	cx.Post(func() { done <- cx.SetAudioOutputDevice(id) })
	if err := awaitAudio(o.t, done); err != nil {
		o.t.Fatalf("SetAudioOutputDevice(%q): %v", id, err)
	}
}

func (o testOutputs) unplugSecond() {
	o.t.Helper()
	for line := range strings.Lines(o.pactl("list", "short", "modules")) {
		if strings.Contains(line, "sink_name=second") {
			o.pactl("unload-module", strings.Fields(line)[0])
		}
	}
}

func startTestOutputs(t *testing.T) testOutputs {
	t.Helper()
	daemon, err := exec.LookPath("pulseaudio")
	if err != nil {
		t.Skip("no PulseAudio server")
	}
	if _, err := exec.LookPath("pactl"); err != nil {
		t.Skip("no pactl")
	}
	dir, err := os.MkdirTemp("", "nsgo-pulse") // t.TempDir's path can be too long for a socket.
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.RemoveAll(dir) })
	socket := filepath.Join(dir, "native")
	server := exec.Command(daemon, "-n", "--daemonize=no", "--exit-idle-time=-1", "--disable-shm", "--no-cpu-limit", "--use-pid-file=no",
		"--load=module-null-sink sink_name=first", "--load=module-null-sink sink_name=second",
		"--load=module-native-protocol-unix auth-anonymous=1 auth-cookie-enabled=0 socket="+socket)
	server.Env = append(os.Environ(), "HOME="+dir, "XDG_RUNTIME_DIR="+dir, "XDG_CONFIG_HOME="+dir)
	if err := server.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { server.Process.Kill(); server.Wait() })
	t.Setenv("PULSE_SERVER", "unix:"+socket)
	// CI names the sink of its own server there, which this one lacks. Setenv restores it afterwards.
	t.Setenv("PULSE_SINK", "")
	os.Unsetenv("PULSE_SINK")
	for deadline := time.Now().Add(10 * time.Second); ; time.Sleep(20 * time.Millisecond) {
		out, err := exec.Command("pactl", "set-default-sink", "first").CombinedOutput()
		if err == nil {
			return testOutputs{t}
		}
		if time.Now().After(deadline) {
			t.Fatalf("PulseAudio did not start: %s", out)
		}
	}
}

func TestSetOutputDeviceMovesWhatPlays(t *testing.T) {
	if testing.Short() {
		t.Skip("opens a window")
	}
	wav := core.AudioSource{Data: audioTestWAV(4 * time.Second)}
	sound := func(v core.SoundVoice) func(*testing.T, *core.Scope) {
		return func(t *testing.T, cx *core.Scope) {
			loaded := make(chan error, 1)
			cx.Post(func() {
				cx.LoadSound(wav, func(s *core.Sound, err error) {
					if err == nil {
						s.Play(v)
					}
					loaded <- err
				})
			})
			if err := awaitAudio(t, loaded); err != nil {
				t.Fatal(err)
			}
		}
	}
	player := func(loop bool) func(*testing.T, *core.Scope) {
		return func(t *testing.T, cx *core.Scope) {
			cx.Post(func() {
				p := cx.NewAudioPlayer(wav, core.AudioPlayerOptions{})
				p.SetLoop(loop)
				p.Play(nil)
			})
		}
	}
	for _, tt := range []struct {
		name  string
		start func(*testing.T, *core.Scope)
		view  func(*testing.T) core.Node
		// stays says the choice leaves it on the default output.
		stays bool
	}{
		{name: "sound", start: sound(core.SoundVoice{})},
		{name: "looping sound", start: sound(core.SoundVoice{Loop: true})},
		{name: "player", start: player(false)},
		{name: "looping player", start: player(true)},
		{name: "output", stays: true, start: func(t *testing.T, cx *core.Scope) {
			opened := make(chan error, 1)
			cx.Post(func() {
				o, err := cx.NewAudioOutput(core.AudioOutputConfig{SampleRate: 48000, Channels: 2, Render: func(b []float32) int { clear(b); return len(b) / 2 }})
				if err == nil {
					err = o.Start()
				}
				opened <- err
			})
			if err := awaitAudio(t, opened); err != nil {
				t.Skipf("ALSA has no output here: %v", err)
			}
		}},
		{name: "video", stays: true, view: func(t *testing.T) core.Node {
			path := filepath.Join(t.TempDir(), "tone.webm")
			if err := os.WriteFile(path, videoRateClip, 0o600); err != nil {
				t.Fatal(err)
			}
			return core.Video{Source: path, Repeat: true, Style: core.Style{Width: core.Pt(120), Height: core.Pt(90)}}
		}},
	} {
		t.Run(tt.name, func(t *testing.T) {
			outputs := startTestOutputs(t)
			var node core.Node = core.View{}
			if tt.view != nil {
				node = tt.view(t)
			}
			scope := make(chan *core.Scope, 1)
			startTestWindow(t, func(cx *core.Scope) core.Node {
				scope <- cx
				return node
			}, Options{Title: t.Name(), Width: 200, Height: 100})
			cx := awaitAudio(t, scope)
			playable := make(chan bool, 1)
			cx.Post(func() { playable <- cx.Env().CanPlayAudio() })
			requireAudio(t, awaitAudio(t, playable))
			if tt.start != nil {
				tt.start(t, cx)
			}
			outputs.await("at first", "first")
			chosen := "second"
			if tt.stays {
				chosen = "first"
			}
			outputs.choose(cx, "second")
			time.Sleep(300 * time.Millisecond)
			outputs.await("with the second output chosen", chosen)
			outputs.choose(cx, "")
			time.Sleep(300 * time.Millisecond)
			outputs.await("back on the default", "first")
		})
	}
}

// TestSetOutputDeviceGoesOnWhereItWas moves a player, a sound and a sound that is paused, and hears each of them go on where it was and end once. It judges that by the position of the player's stream and the frames the sounds have left: a busy machine opens the new output late, and a sink that rendered ahead plays a new stream only after what it has.
func TestSetOutputDeviceGoesOnWhereItWas(t *testing.T) {
	if testing.Short() {
		t.Skip("opens a window")
	}
	const length = 4 * time.Second
	outputs := startTestOutputs(t)
	w, cx := audioTestWindow(t)
	events := make(chan string, 32)
	started := make(chan error, 2)
	var player *core.AudioPlayer
	cx.Post(func() {
		player = cx.NewAudioPlayer(core.AudioSource{Data: audioTestWAV(length)}, core.AudioPlayerOptions{
			OnLoad:  func(time.Duration) { events <- "load" },
			OnEnd:   func() { events <- "player" },
			OnError: func(err error) { events <- err.Error() },
		})
		player.Play(func(err error) { started <- err })
	})
	if err := awaitAudio(t, started); err != nil {
		t.Fatal(err)
	}
	position := func() time.Duration {
		at := make(chan time.Duration, 1)
		cx.Post(func() { at <- player.Position() })
		return awaitAudio(t, at)
	}
	until := func(what string, reached func() bool) {
		t.Helper()
		for deadline := time.Now().Add(10 * time.Second); !reached(); time.Sleep(10 * time.Millisecond) {
			if time.Now().After(deadline) {
				t.Fatalf("no %s after 10 seconds", what)
			}
		}
	}
	until("playing player", func() bool { return position() >= 500*time.Millisecond })

	var paused *core.Playback
	cx.Post(func() {
		cx.LoadSound(core.AudioSource{Data: audioTestWAV(length)}, func(s *core.Sound, err error) {
			if err == nil {
				sound := s.Play(core.SoundVoice{})
				paused = s.Play(core.SoundVoice{})
				for what, p := range map[string]*core.Playback{"sound": sound, "paused": paused} {
					cx.Effect(func() {
						if p.Ended() {
							events <- what
						}
					})
				}
			}
			started <- err
		})
	})
	if err := awaitAudio(t, started); err != nil {
		t.Fatal(err)
	}
	// voices are the playing sound and the paused one of the mixer that plays now, once it has both.
	voices := func() (sound, held soundVoice) {
		t.Helper()
		until("playing and paused sound", func() bool {
			var mixer *soundMixer
			w.onLoop(t, func() { mixer = w.audio.mixer })
			now := mixer.voicesSnapshot()
			if len(now) != 2 || now[0].paused == now[1].paused {
				return false
			}
			sound, held = now[0], now[1]
			if sound.paused {
				sound, held = held, sound
			}
			return true
		})
		return sound, held
	}
	time.Sleep(200 * time.Millisecond)
	cx.Post(func() { paused.Pause() })
	sound, held := voices()

	// heard is where the player's stream is, once one that is not old is ready to play. AudioPlayer.Position does not tell: it never goes back within a lap.
	heard := func(old chan struct{}) (stream chan struct{}, at time.Duration) {
		t.Helper()
		until("player's stream", func() (ready bool) {
			w.onLoop(t, func() {
				for _, p := range w.audio.players {
					ready = p.stream != 0 && p.began != old && p.loaded && !p.pendingSeek && !p.seeking
					stream, at = p.began, p.timestamp()
				}
			})
			return ready
		})
		return stream, at
	}
	old, at := heard(nil)
	chosen := time.Now()
	outputs.choose(cx, "second")
	movedSound, movedHeld := voices()
	moved := time.Now()

	// The frames left are those the old voice had not played when it stopped, which was between chosen and moved.
	left := func(when time.Time) int {
		return len(sound.play.pcm)/soundFrameBytes - int(when.Sub(sound.started).Seconds()*soundRate)
	}
	if got, least, most := len(movedSound.play.pcm)/soundFrameBytes, left(moved), left(chosen); got < least || got > most {
		t.Errorf("the sound went on with %d frames left, want %d to %d", got, least, most)
	}
	if got, want := len(movedHeld.play.pcm), len(held.play.pcm); got != want {
		t.Errorf("the paused sound has %d bytes left, had %d", got, want)
	}
	if _, now := heard(old); now < at {
		t.Errorf("the player went on at %v, and was at %v", now, at)
	}
	cx.Post(func() { paused.Resume() })

	got := map[string]int{}
	for got["player"] == 0 || got["sound"] == 0 || got["paused"] == 0 {
		select {
		case what := <-events:
			got[what]++
			// Nothing was skipped: what the player had left takes its time.
			if rest := length - at; what == "player" && time.Since(chosen) < rest-300*time.Millisecond {
				t.Errorf("the player ended %v after it was at %v of %v", time.Since(chosen), at, length)
			}
		case <-time.After(20 * time.Second):
			t.Fatalf("only these came: %v", got)
		}
	}
	time.Sleep(200 * time.Millisecond)
	for len(events) > 0 {
		got[<-events]++
	}
	if want := map[string]int{"load": 1, "player": 1, "sound": 1, "paused": 1}; !maps.Equal(got, want) {
		t.Errorf("events %v, want %v", got, want)
	}
}

// TestSetOutputDevicePlaysToTheDefaultOnceGone unplugs the chosen output before anything plays.
func TestSetOutputDevicePlaysToTheDefaultOnceGone(t *testing.T) {
	if testing.Short() {
		t.Skip("opens a window")
	}
	outputs := startTestOutputs(t)
	w, cx := audioTestWindow(t)
	outputs.choose(cx, "second")
	outputs.unplugSecond()
	played := make(chan error, 1)
	var player *core.AudioPlayer
	cx.Post(func() {
		player = cx.NewAudioPlayer(core.AudioSource{Data: audioTestWAV(3 * time.Second)}, core.AudioPlayerOptions{})
		player.Play(func(err error) { played <- err })
	})
	if err := awaitAudio(t, played); err != nil {
		t.Fatal(err)
	}
	outputs.await("playing a player", "first")
	cx.Post(player.Close)
	loaded := make(chan *core.Sound, 1)
	cx.Post(func() {
		cx.LoadSound(core.AudioSource{Data: audioTestWAV(time.Second)}, func(s *core.Sound, _ error) { loaded <- s })
	})
	s := awaitAudio(t, loaded)
	if s == nil {
		t.Fatal("the sound did not load")
	}
	// The mixer finds the output gone with the first sound, and plays the next one to the default.
	for deadline := time.Now().Add(5 * time.Second); ; time.Sleep(100 * time.Millisecond) {
		cx.Post(func() { s.Play(core.SoundVoice{}) })
		w.engine.Sync()
		if outputs.streams()["first"] == 1 {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("sounds do not play to the default output")
		}
	}
}

func TestSetOutputDeviceFailsWithoutPulseSink(t *testing.T) {
	lacks := errors.New("no pulsesink")
	_, root := startAudioDevices(t, time.Minute, func() ([]driver.AudioOutputDevice, error) {
		return []driver.AudioOutputDevice{{ID: "speakers"}}, nil
	}, func(*core.Scope) {}, func(p *audioPlatform) { p.choice = lacks })
	set := make(chan error, 2)
	root.Post(func() {
		set <- root.SetAudioOutputDevice("speakers")
		set <- root.SetAudioOutputDevice("")
	})
	if err := awaitAudio(t, set); !errors.Is(err, lacks) {
		t.Errorf("choosing an output = %v, want %v", err, lacks)
	}
	if err := awaitAudio(t, set); err != nil {
		t.Errorf("choosing the default = %v", err)
	}
}

// TestSetOutputDeviceOutlastsABrokenSource plays a source that fails to load for a reason of its own, which must not cost the player the chosen output.
func TestSetOutputDeviceOutlastsABrokenSource(t *testing.T) {
	if testing.Short() {
		t.Skip("opens a window")
	}
	wav := audioTestWAV(3 * time.Second)
	for name, broken := range map[string]func(request int32, told bool) bool{
		"one request": func(request int32, _ bool) bool { return request == 1 },
		"one play":    func(_ int32, told bool) bool { return !told },
	} {
		t.Run(name, func(t *testing.T) {
			var requests atomic.Int32
			var told atomic.Bool
			server := httptest.NewServer(http.HandlerFunc(func(rw http.ResponseWriter, r *http.Request) {
				if broken(requests.Add(1), told.Load()) {
					http.Error(rw, "broken", http.StatusNotFound)
					return
				}
				http.ServeContent(rw, r, "sound.wav", time.Time{}, bytes.NewReader(wav))
			}))
			t.Cleanup(server.Close)
			outputs := startTestOutputs(t)
			_, cx := audioTestWindow(t)
			outputs.choose(cx, "second")
			played := make(chan error, 1)
			var player *core.AudioPlayer
			cx.Post(func() {
				player = cx.NewAudioPlayer(core.AudioSource{URI: server.URL + "/sound.wav"}, core.AudioPlayerOptions{})
				player.Play(func(err error) { played <- err })
			})
			if err := awaitAudio(t, played); !errors.Is(err, core.AudioNetwork) {
				t.Errorf("playing the broken source = %v, want %v", err, core.AudioNetwork)
			}
			told.Store(true)
			cx.Post(func() { player.Play(func(err error) { played <- err }) })
			if err := awaitAudio(t, played); err != nil {
				t.Fatal(err)
			}
			outputs.await("once the source works", "second")
		})
	}
}

// TestUnpluggedOutputGoesOnOnTheDefault unplugs the chosen output while players play there, which the sound server moves.
func TestUnpluggedOutputGoesOnOnTheDefault(t *testing.T) {
	if testing.Short() {
		t.Skip("opens a window")
	}
	for name, loop := range map[string]bool{"player": false, "looping player": true} {
		t.Run(name, func(t *testing.T) {
			outputs := startTestOutputs(t)
			_, cx := audioTestWindow(t)
			outputs.choose(cx, "second")
			failed := make(chan error, 1)
			var player *core.AudioPlayer
			cx.Post(func() {
				player = cx.NewAudioPlayer(core.AudioSource{Data: audioTestWAV(4 * time.Second)}, core.AudioPlayerOptions{OnError: func(err error) { failed <- err }})
				player.SetLoop(loop)
				player.Play(nil)
			})
			reach := func(when string, position time.Duration) {
				t.Helper()
				at := make(chan time.Duration, 1)
				for deadline := time.Now().Add(6 * time.Second); ; time.Sleep(20 * time.Millisecond) {
					cx.Post(func() { at <- player.Position() })
					got := awaitAudio(t, at)
					if got >= position {
						return
					}
					select {
					case err := <-failed:
						t.Fatalf("%s: %v", when, err)
					default:
					}
					if time.Now().After(deadline) {
						t.Fatalf("%s: the player is at %v, want %v", when, got, position)
					}
				}
			}
			reach("on the chosen output", 500*time.Millisecond)
			outputs.await("on the chosen output", "second")
			outputs.unplugSecond()
			outputs.await("once unplugged", "first")
			reach("once unplugged", 2*time.Second)
		})
	}
}
