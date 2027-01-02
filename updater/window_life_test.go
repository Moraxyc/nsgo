//go:build !nsgo_steam

package updater_test

import (
	"context"
	"sync/atomic"
	"testing"
	"time"

	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/desktop"
	"github.com/nsgo-dev/nsgo/nsgotest"
	"github.com/nsgo-dev/nsgo/updater"
)

// heldDownload answers every download of app with 400 KB of 1 MB, then holds it until release is closed or the download is cancelled. started counts the downloads and cancelled those cancelled.
func heldDownload(release <-chan struct{}) (download func(context.Context, core.UpdateCheck, func(loaded, total int64)) error, started, cancelled *atomic.Int32) {
	started, cancelled = new(atomic.Int32), new(atomic.Int32)
	return func(ctx context.Context, _ core.UpdateCheck, progress func(loaded, total int64)) error {
		started.Add(1)
		progress(400000, 1000000)
		select {
		case <-release:
			return nil
		case <-ctx.Done():
			cancelled.Add(1)
			return ctx.Err()
		}
	}, started, cancelled
}

// A window an app asks from, such as its settings, may close while it checks or downloads: the update goes on in its own window.
func TestUpdateWindowOutlivesTheWindowThatAsked(t *testing.T) {
	app, root := startWindowApp(t, core.OSLinux, windowManifest())
	app.Update = func(bool) core.UpdateCheck { return windowOffer() }
	release := make(chan struct{})
	app.DownloadUpdate, _, _ = heldDownload(release)
	var asking *core.Scope
	var settings *core.Window
	runOnGraph(app, func() {
		settings = desktop.OpenWindow(root, desktop.WindowOptions{Title: "Settings"}, func(cx *core.Scope) core.Node {
			asking = cx
			return core.View{}
		})
	})
	app.HoldUpdates = true
	checkForUpdates(app, asking)
	runOnGraph(app, settings.Close)
	app.AnswerUpdate(windowOffer())
	win := app.Surface("title:" + windowTitle)
	win.Press("id:updater.button.install")
	app.WaitUntil(5*time.Second, func() bool { return win.Exists("id:updater.progress.message") })
	close(release)
	app.WaitUntil(5*time.Second, func() bool { return win.Exists("id:updater.button.relaunch") })
	win.Press("id:updater.button.relaunch")
	app.WaitUntil(5*time.Second, func() bool { return app.Restarts == 1 })
}

// Cancel, Escape and the window's own close button end the download itself, so the user can install the update later.
func TestUpdateWindowCancelEndsTheDownload(t *testing.T) {
	for name, cancel := range map[string]func(*nsgotest.Surface){
		"button": func(win *nsgotest.Surface) { win.Press("id:updater.button.cancel") },
		"escape": func(win *nsgotest.Surface) { win.Key("escape") },
		"close":  func(win *nsgotest.Surface) { win.Close() },
	} {
		t.Run(name, func(t *testing.T) {
			app, root := startWindowApp(t, core.OSLinux, windowManifest())
			app.Update = func(bool) core.UpdateCheck { return windowOffer() }
			release := make(chan struct{})
			download, started, cancelled := heldDownload(release)
			app.DownloadUpdate = download
			checkForUpdates(app, root)
			win := app.Surface("title:" + windowTitle)
			win.Press("id:updater.button.install")
			app.WaitUntil(5*time.Second, func() bool { return started.Load() == 1 && win.Exists("id:updater.button.cancel") })
			cancel(win)
			app.WaitUntil(5*time.Second, func() bool { return cancelled.Load() == 1 && !root.UpdateActive() })
			if got := updater.Status(root).Phase; got != updater.PhaseIdle || len(app.Alerts()) != 0 {
				t.Fatalf("phase after Cancel = %v with alerts %+v, want idle and none", got, app.Alerts())
			}
			close(release)
			checkForUpdates(app, root)
			win = app.Surface("title:" + windowTitle)
			win.Press("id:updater.button.install")
			app.WaitUntil(5*time.Second, func() bool { return win.Exists("id:updater.button.relaunch") })
			if len(app.Installs) != 1 {
				t.Fatalf("installs = %+v, want the update installed the second time", app.Installs)
			}
		})
	}
}

// A copy with automatic downloads already fetches the update the user chooses to install (#6659): the window shows that download and goes on with it.
func TestUpdateWindowInstallsWhatDownloadsByItself(t *testing.T) {
	state := windowManifest()
	state.AutomaticDownloads = true
	app, root := startWindowApp(t, core.OSLinux, state)
	app.Update = func(bool) core.UpdateCheck { return windowOffer() }
	release := make(chan struct{})
	download, started, _ := heldDownload(release)
	app.DownloadUpdate = download
	checkQuietly(app, root)
	app.WaitUntil(5*time.Second, func() bool { return started.Load() == 1 })
	checkForUpdates(app, root)
	win := app.Surface("title:" + windowTitle)
	win.Press("id:updater.button.install")
	app.WaitUntil(5*time.Second, func() bool { return win.Exists("id:updater.progress.message") })
	close(release)
	app.WaitUntil(5*time.Second, func() bool { return win.Exists("id:updater.button.relaunch") })
	if started.Load() != 1 || len(app.Installs) != 1 {
		t.Fatalf("%d downloads and installs %+v, want the running download installed", started.Load(), app.Installs)
	}
}

// A platform whose own updater shows what it finds leaves no window of NSGo's behind.
func TestUpdateWindowClosesForThePlatformsUpdater(t *testing.T) {
	app, root := startWindowApp(t, core.OSLinux, windowManifest())
	app.Update = func(bool) core.UpdateCheck { return core.UpdateCheck{Shown: true} }
	checkForUpdates(app, root)
	if n := len(app.Surfaces()); n != 0 {
		t.Fatalf("%d windows left beside the platform's updater, want none", n)
	}
}

// Enter presses the button with the focus, not the default one.
func TestUpdateWindowEnterPressesTheFocusedButton(t *testing.T) {
	app, root := startWindowApp(t, core.OSLinux, windowManifest())
	app.Update = func(bool) core.UpdateCheck { return windowOffer() }
	checkForUpdates(app, root)
	win := app.Surface("title:" + windowTitle)
	win.Focus("id:updater.button.remind")
	win.Key("enter")
	app.WaitUntil(5*time.Second, func() bool { return len(app.Surfaces()) == 0 })
	if root.UpdateActive() || len(app.Installs) != 0 {
		t.Fatalf("Enter on Remind Me Later installed %+v", app.Installs)
	}
}

// Two apps in one process, as in parallel tests, have a window each.
func TestUpdateWindowIsTheAppsOwn(t *testing.T) {
	release := make(chan struct{}) // never closed: the test's end cancels the download
	busy, busyRoot := startWindowApp(t, core.OSLinux, windowManifest())
	busy.Update = func(bool) core.UpdateCheck { return windowOffer() }
	busy.DownloadUpdate, _, _ = heldDownload(release)
	checkForUpdates(busy, busyRoot)
	win := busy.Surface("title:" + windowTitle)
	win.Press("id:updater.button.install")
	busy.WaitUntil(5*time.Second, func() bool { return win.Exists("id:updater.progress.message") })

	other, otherRoot := startWindowApp(t, core.OSLinux, windowManifest())
	other.Update = func(bool) core.UpdateCheck { return windowOffer() }
	checkForUpdates(other, otherRoot)
	if n := len(other.Surfaces()); n != 1 {
		t.Fatalf("%d windows in the second app while the first downloads, want its offer", n)
	}
}

// A list item's blocks stand below each other, a nested list under its item's text.
func TestUpdateWindowNestsLists(t *testing.T) {
	app, root := startWindowApp(t, core.OSLinux, windowManifest())
	offer := windowOffer()
	offer.Releases[0].Notes[0].Text = "- Outer item\n  - Inner item"
	app.Update = func(bool) core.UpdateCheck { return offer }
	checkForUpdates(app, root)
	win := app.Surface("title:" + windowTitle)
	outer, inner := win.FindMounted("text:Outer item").WindowFrame(), win.FindMounted("text:Inner item").WindowFrame()
	if inner.Origin.Y < outer.Origin.Y+outer.Size.Height || inner.Origin.X <= outer.Origin.X {
		t.Fatalf("inner item at %+v beside the outer at %+v, want it indented below", inner, outer)
	}
}

// An app's own Download leaves the user's choice to the window, which goes on once it ended.
func TestUpdateWindowGoesOnAfterTheAppsDownload(t *testing.T) {
	app, root := startWindowApp(t, core.OSLinux, windowManifest())
	app.Update = func(bool) core.UpdateCheck { return windowOffer() }
	release := make(chan struct{})
	download, started, _ := heldDownload(release)
	app.DownloadUpdate = download
	runOnGraph(app, func() {
		updater.Find(root, true, func(u updater.Update) { updater.Download(root, u, nil) })
	})
	app.WaitUntil(5*time.Second, func() bool { return started.Load() == 1 })
	checkForUpdates(app, root)
	win := app.Surface("title:" + windowTitle)
	win.Press("id:updater.button.install")
	close(release)
	app.WaitUntil(5*time.Second, func() bool { return win.Exists("id:updater.button.relaunch") })
	if started.Load() != 1 {
		t.Fatalf("%d downloads, want the app's own used", started.Load())
	}
}

// An update installed and left for later is not offered or downloaded again: a check in the background says nothing, and one the user asks for offers the restart.
func TestUpdateWindowRemembersWhatItInstalled(t *testing.T) {
	state := windowManifest()
	state.AutomaticDownloads = true
	app, root := startWindowApp(t, core.OSLinux, state)
	app.Update = func(bool) core.UpdateCheck { return windowOffer() }
	release := make(chan struct{})
	close(release)
	download, started, _ := heldDownload(release)
	app.DownloadUpdate = download
	checkForUpdates(app, root)
	win := app.Surface("title:" + windowTitle)
	win.Press("id:updater.button.install")
	app.WaitUntil(5*time.Second, func() bool { return win.Exists("id:updater.button.later") })
	win.Press("id:updater.button.later")
	checkQuietly(app, root)
	if len(app.Surfaces()) != 0 || root.UpdateActive() || started.Load() != 1 {
		t.Fatalf("a background check offered or downloaded the installed update again: %d windows, %d downloads", len(app.Surfaces()), started.Load())
	}
	checkForUpdates(app, root)
	win = app.Surface("title:" + windowTitle)
	win.Press("id:updater.button.relaunch")
	app.WaitUntil(5*time.Second, func() bool { return app.Restarts == 1 })
}
