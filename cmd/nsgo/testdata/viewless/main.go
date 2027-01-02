// Command viewless is the app of TestAndroidNativePackagedView/process_services: it uses the system's services while its host shows no view of it. The test writes a file named after one of steps into the app's data directory, and the app answers with a report beside it, a line for each service.
package main

import (
	"context"
	"encoding/binary"
	"fmt"
	"image"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/nsgo-dev/nsgo"
	"github.com/nsgo-dev/nsgo/audio"
	"github.com/nsgo-dev/nsgo/camera"
	"github.com/nsgo-dev/nsgo/cloud"
	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/gameservices"
	"github.com/nsgo-dev/nsgo/microphone"
)

// patience is how long a service gets to answer, longer than any takes.
const patience = 10 * time.Second

func main() { nsgo.Run(app) }

type step struct {
	name string
	// run answers once; it runs on a goroutine of its own, ui on the app's.
	run func(cx *core.Scope, answer func(string))
}

var steps = map[string][]step{
	"ungranted": {
		{"authorize", authorize},
		{"capture", capture},
		{"frames", frames},
		{"ask notifications", ui(func(cx *core.Scope, answer func(string)) {
			cx.RequestNotificationPermission(func(p core.NotificationPermission) { answer(p.String()) })
		})},
		{"notification", notification(core.Notification{ID: "refused", Title: "Refused"})},
		{"camera permission", ui(func(cx *core.Scope, answer func(string)) {
			cx.PermissionStatus(core.PermissionCamera, func(s core.PermissionStatus) { answer(s.String()) })
		})},
		{"ask camera", ui(func(cx *core.Scope, answer func(string)) {
			cx.RequestPermission(core.PermissionCamera, func(s core.PermissionStatus) { answer(s.String()) })
		})},
		{"motion permission", ui(func(cx *core.Scope, answer func(string)) {
			cx.PermissionStatus(core.PermissionMotion, func(s core.PermissionStatus) { answer(s.String()) })
		})},
		{"biometric availability", ui(func(cx *core.Scope, answer func(string)) {
			cx.BiometricAvailability(func(k core.BiometricKind) { answer(fmt.Sprintf("kind %d", k)) })
		})},
		{"biometric auth", ui(func(cx *core.Scope, answer func(string)) {
			cx.AuthenticateBiometric("Unlock", func(r core.BiometricResult) { answer(fmt.Sprintf("result %d", r)) })
		})},
		{"open url", ui(func(cx *core.Scope, answer func(string)) {
			cx.OpenURL("https://example.com", func(opened bool) { answer(fmt.Sprintf("opened %v", opened)) })
		})},
		{"pick images", ui(func(cx *core.Scope, answer func(string)) {
			cx.PickImages(core.PickOptions{}, func(files []core.PickedFile) { answer(fmt.Sprintf("picked %d", len(files))) })
		})},
		{"pick files", ui(func(cx *core.Scope, answer func(string)) {
			cx.PickFiles(core.PickFilesOptions{}, func(_ []core.File, err error) { answer(result(err, "picked")) })
		})},
		{"save file", ui(func(cx *core.Scope, answer func(string)) {
			cx.SaveFile(core.SaveOptions{Name: "a.txt", Data: []byte("hi")}, func(saved bool, _ string, err error) {
				answer(result(err, fmt.Sprintf("saved %v", saved)))
			})
		})},
		{"share", ui(func(cx *core.Scope, answer func(string)) {
			cx.Share(core.ShareOptions{Text: "hi"}, func(shared bool, err error) {
				answer(result(err, fmt.Sprintf("shared %v", shared)))
			})
		})},
	},
	"granted": {
		{"video frame", func(cx *core.Scope, answer func(string)) {
			f, err := core.ExtractVideoFrame(context.Background(), filepath.Join(cx.DataDir(), "clip.mp4"), core.VideoFrameOptions{})
			answer(result(err, fmt.Sprintf("%dx%d", f.Width, f.Height)))
		}},
		{"notification permission", ui(func(cx *core.Scope, answer func(string)) {
			cx.NotificationPermission(func(p core.NotificationPermission) { answer(p.String()) })
		})},
		{"notification", notification(core.Notification{ID: "plain", Title: "Plain Viewless"})},
		{"picture", notification(core.Notification{ID: "picture", Title: "Pictured Viewless", Image: core.ImageSource{Pixels: image.NewRGBA(image.Rect(0, 0, 8, 8))}})},
		{"scheduled", notification(core.Notification{ID: "later", Title: "Later", At: time.Now().Add(time.Hour)})},
		{"now playing", ui(func(cx *core.Scope, answer func(string)) {
			cx.SetNowPlaying(core.NowPlaying{Title: "Viewless Track", Duration: time.Minute, Commands: []core.MediaCommandKind{core.MediaPause}})
			answer("set")
		})},
		{"authorize", authorize},
		{"capture", capture},
		{"cameras", ui(func(cx *core.Scope, answer func(string)) {
			camera.Devices(cx, func(_ []camera.Device, err error) { answer(result(err, "listed")) })
		})},
		{"audio output", output},
		{"audio player", player},
		{"camera permission", ui(func(cx *core.Scope, answer func(string)) {
			cx.PermissionStatus(core.PermissionCamera, func(s core.PermissionStatus) { answer(s.String()) })
		})},
		{"voices", ui(func(cx *core.Scope, answer func(string)) {
			cx.Voices("", func(v []core.VoiceInfo) { answer(fmt.Sprintf("voices %d", len(v))) })
		})},
		{"game services", ui(func(cx *core.Scope, answer func(string)) {
			gameservices.Authenticate(cx, func(_ gameservices.Player, err error) { answer(result(err, "signed in")) })
		})},
		{"cloud", ui(func(cx *core.Scope, answer func(string)) {
			cloud.Get(cx, "key", func(_ []byte, err error) { answer(result(err, "got")) })
		})},
		{"network", ui(func(cx *core.Scope, answer func(string)) {
			answer(fmt.Sprintf("online %v", core.Untracked(cx, cx.Env().Network).Online))
		})},
	},
	"offline": {
		{"network", func(cx *core.Scope, answer func(string)) {
			for range 20 {
				online := make(chan bool, 1)
				cx.Post(func() { online <- core.Untracked(cx, cx.Env().Network).Online })
				if !<-online {
					answer("online false")
					return
				}
				time.Sleep(patience / 25)
			}
			answer("online true")
		}},
	},
}

func app(cx *core.Scope) {
	nsgo.SetMainView(cx, func(*core.Scope) core.Node { return core.Text{Content: "viewless"} })
	go func() {
		for {
			for name, list := range steps {
				path := filepath.Join(cx.DataDir(), name)
				if _, err := os.Stat(path); err != nil {
					continue
				}
				os.Remove(path)
				var report strings.Builder
				for _, s := range list {
					fmt.Fprintf(&report, "%s: %s\n", s.name, run(cx, s))
				}
				// Whole at once, for the test to read.
				if os.WriteFile(path+".part", []byte(report.String()), 0o600) == nil {
					os.Rename(path+".part", path+".report")
				}
			}
			time.Sleep(200 * time.Millisecond)
		}
	}()
}

// run answers with how often the service answered where that is not once.
func run(cx *core.Scope, s step) string {
	answers := make(chan string, 8)
	start := time.Now()
	go s.run(cx, func(a string) { answers <- a })
	select {
	case a := <-answers:
		late := time.Since(start) > patience/2
		time.Sleep(200 * time.Millisecond)
		if n := len(answers); n > 0 {
			return fmt.Sprintf("%s, and %d more answers", a, n)
		}
		if late && s.name != "network" {
			return a + ", late"
		}
		return a
	case <-time.After(patience):
		return "no answer"
	}
}

func ui(fn func(cx *core.Scope, answer func(string))) func(*core.Scope, func(string)) {
	return func(cx *core.Scope, answer func(string)) { cx.Post(func() { fn(cx, answer) }) }
}

func result(err error, ok string) string {
	if err != nil {
		return "error: " + err.Error()
	}
	return ok
}

func notification(n core.Notification) func(*core.Scope, func(string)) {
	return ui(func(cx *core.Scope, answer func(string)) {
		if err := cx.ShowNotification(n, func(shown bool) { answer(fmt.Sprintf("shown %v", shown)) }); err != nil {
			answer("error: " + err.Error())
		}
	})
}

func authorize(_ *core.Scope, answer func(string)) {
	answer(result(microphone.Authorize(), "authorized"))
}

func capture(_ *core.Scope, answer func(string)) {
	s, err := microphone.Capture(16000, func([]int16) {})
	if err != nil {
		answer(result(err, ""))
		return
	}
	s.Stop()
	answer("captured")
}

func frames(cx *core.Scope, answer func(string)) {
	cx.Post(func() {
		camera.Frames(cx, camera.Options{}, func(camera.Frame) {}, func(err error) { answer(result(err, "ended")) })
	})
}

// output plays silence until the device has heard some of it.
func output(cx *core.Scope, answer func(string)) {
	opened := make(chan *audio.Output, 1)
	cx.Post(func() {
		o, err := audio.NewOutput(cx, audio.OutputConfig{SampleRate: 48000, Channels: 2, Render: func(buf []float32) int {
			clear(buf)
			return len(buf) / 2
		}})
		if err == nil {
			err = o.Start()
		}
		if err != nil {
			answer(result(err, ""))
			return
		}
		opened <- o
	})
	o := <-opened
	for {
		if n, _ := o.Position(); n > 0 {
			o.Close()
			answer("played")
			return
		}
		time.Sleep(50 * time.Millisecond)
	}
}

// player plays a short silent WAV through audio.Player without an attached view.
func player(cx *core.Scope, answer func(string)) {
	done := make(chan string, 1)
	finish := func(s string) {
		select {
		case done <- s:
		default:
		}
	}
	var p *audio.Player
	cx.Post(func() {
		p = audio.NewPlayer(cx, audio.Source{Data: silentWAV(300 * time.Millisecond)}, audio.PlayerOptions{
			ProgressInterval: 50 * time.Millisecond,
			OnProgress: func(pos, _ time.Duration) {
				if pos > 0 {
					finish("played")
				}
			},
			OnEnd:   func() { finish("played") },
			OnError: func(err error) { finish(result(err, "played")) },
		})
		p.Play(func(err error) {
			if err != nil {
				finish(result(err, "played"))
			}
		})
	})
	res := <-done
	cx.Post(func() {
		if p != nil {
			p.Close()
		}
	})
	answer(res)
}

func silentWAV(d time.Duration) []byte {
	const rate = 16000
	samples := int(d * rate / time.Second)
	dataSize := samples * 2
	buf := make([]byte, 44+dataSize)
	copy(buf[0:4], "RIFF")
	binary.LittleEndian.PutUint32(buf[4:8], uint32(36+dataSize))
	copy(buf[8:12], "WAVE")
	copy(buf[12:16], "fmt ")
	binary.LittleEndian.PutUint32(buf[16:20], 16)
	binary.LittleEndian.PutUint16(buf[20:22], 1)
	binary.LittleEndian.PutUint16(buf[22:24], 1)
	binary.LittleEndian.PutUint32(buf[24:28], rate)
	binary.LittleEndian.PutUint32(buf[28:32], rate*2)
	binary.LittleEndian.PutUint16(buf[32:34], 2)
	binary.LittleEndian.PutUint16(buf[34:36], 16)
	copy(buf[36:40], "data")
	binary.LittleEndian.PutUint32(buf[40:44], uint32(dataSize))
	return buf
}
