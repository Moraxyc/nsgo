//go:build !nsgo_steam && !nsgo_noupdates && ((darwin && !ios) || windows || (linux && !android))

package updater

import (
	"bytes"
	"errors"
	"image"
	"image/png"
	"slices"
	"testing"
	"time"

	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/desktop"
	"github.com/nsgo-dev/nsgo/internal/driver"
	"github.com/nsgo-dev/nsgo/nsgotest"
)

// startIconApp starts an app whose platform answers icon for its packaged icon, and returns a function that opens the update window.
func startIconApp(t *testing.T, icon func() []byte) (app *nsgotest.App, open func() (*prompt, *nsgotest.Surface)) {
	t.Helper()
	was := driver.PackagedIcon
	driver.PackagedIcon = icon
	t.Cleanup(func() { driver.PackagedIcon = was })
	var root *core.Scope
	app = nsgotest.StartApp(t, func(cx *core.Scope) {
		root = cx
		desktop.SetShutdownMode(cx, desktop.ShutdownOnExplicit)
	}, nsgotest.Environment(core.Environment{OS: core.OSMacOS}), nsgotest.UpdaterState(core.UpdaterState{Managed: core.UpdaterSelf}))
	return app, func() (p *prompt, win *nsgotest.Surface) {
		t.Helper()
		app.Post(func() { p = openCheckingPrompt(root) })
		app.WaitUntil(3*time.Second, func() bool { return len(app.Surfaces()) > 0 })
		win = app.Surface("title:Software Update")
		app.WaitUntil(3*time.Second, func() bool { return win.Exists("id:updater.icon") })
		return p, win
	}
}

// showsLetter reports whether the window shows the first letter of the app's name.
func showsLetter(win *nsgotest.Surface) bool { return slices.Contains(win.Texts(), appInitial()) }

// The update window shows the icon the app was packaged with, read once, and nothing in its place until then (#7689).
func TestPromptShowsThePackagedIcon(t *testing.T) {
	var icon bytes.Buffer
	if err := png.Encode(&icon, image.NewNRGBA(image.Rect(0, 0, 128, 128))); err != nil {
		t.Fatal(err)
	}
	reads, release := 0, make(chan struct{})
	app, open := startIconApp(t, func() []byte {
		reads++
		<-release
		return icon.Bytes()
	})
	_, win := open()
	if showsLetter(win) || win.Exists("id:updater.icon.image") {
		t.Errorf("before the icon is read the window shows %q, want its place empty", win.Texts())
	}
	close(release)
	app.WaitUntil(3*time.Second, func() bool { return win.Exists("id:updater.icon.image") })
	if showsLetter(win) {
		t.Errorf("the window shows the letter beside the icon: %q", win.Texts())
	}

	p, win := open()
	if !win.Exists("id:updater.icon.image") || reads != 1 {
		t.Errorf("the icon was read %d times, want once, and at once in the next window", reads)
	}
	// As when the icon does not decode.
	app.Post(func() { p.iconFailed(errors.New("no image")) })
	app.WaitUntil(3*time.Second, func() bool { return showsLetter(win) })
	if win.Exists("id:updater.icon.image") {
		t.Error("the icon that failed stays beside the letter")
	}
}

func TestPromptShowsALetterWithoutAnIcon(t *testing.T) {
	for name, icon := range map[string]func() []byte{"none": func() []byte { return nil }, "unsupported": nil} {
		t.Run(name, func(t *testing.T) {
			app, open := startIconApp(t, icon)
			_, win := open()
			app.WaitUntil(3*time.Second, func() bool { return showsLetter(win) })
			if win.Exists("id:updater.icon.image") {
				t.Error("want the letter alone")
			}
		})
	}
}
