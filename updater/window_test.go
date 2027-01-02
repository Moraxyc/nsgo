//go:build !nsgo_steam

package updater_test

import (
	"context"
	"errors"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/desktop"
	"github.com/nsgo-dev/nsgo/i18n"
	"github.com/nsgo-dev/nsgo/nsgotest"
	"github.com/nsgo-dev/nsgo/updater"
)

const windowTitle = "Software Update"

func windowOffer() core.UpdateCheck {
	u := signedNewer
	u.Releases = []core.UpdateRelease{{
		Version: "1.1",
		Page:    u.URL,
		Notes:   []core.UpdateNotes{{Text: "# Changes\n\n- Something new"}},
	}}
	return u
}

func windowManifest() core.UpdaterState {
	return core.UpdaterState{Managed: core.UpdaterSelf, AutomaticChecks: true}
}

func startWindowApp(t *testing.T, os core.OS, state core.UpdaterState) (*nsgotest.App, *core.Scope) {
	t.Helper()
	var root *core.Scope
	app := nsgotest.StartApp(t, func(cx *core.Scope) {
		root = cx
		desktop.SetShutdownMode(cx, desktop.ShutdownOnExplicit)
	}, nsgotest.Environment(core.Environment{OS: os}), nsgotest.UpdaterState(state))
	return app, root
}

func runOnGraph(app *nsgotest.App, fn func()) {
	app.Post(fn)
	app.Settle()
}

func checkForUpdates(app *nsgotest.App, root *core.Scope) {
	runOnGraph(app, func() { updater.Check(root) })
}

func checkQuietly(app *nsgotest.App, root *core.Scope) {
	runOnGraph(app, func() { updater.CheckInBackground(root) })
}

func TestUpdateWindowOffersInstallWithNotes(t *testing.T) {
	app, root := startWindowApp(t, core.OSLinux, windowManifest())
	app.Update = func(bool) core.UpdateCheck { return windowOffer() }
	checkQuietly(app, root)
	if len(app.Alerts()) != 0 {
		t.Fatalf("alerts = %+v, want the update window instead", app.Alerts())
	}
	win := app.Surface("title:" + windowTitle)
	texts := strings.Join(win.Texts(), "\n")
	for _, want := range []string{
		"A new version of Hello is available",
		"Hello 1.1 is available. You have 1.0.",
		"Release Notes",
		"Something new",
		"Skip This Version",
		"Remind Me Later",
		"Install Update",
		"Automatically download and install updates in the future",
	} {
		if !strings.Contains(texts, want) {
			t.Errorf("window texts missing %q:\n%s", want, texts)
		}
	}
	if !win.Exists("id:updater.notes.scroll") || !win.Exists("id:updater.automatic") {
		t.Fatalf("window is missing its notes or automatic downloads checkbox")
	}
	if win.Find("id:updater.automatic").Props.Checked {
		t.Fatal("automatic downloads checkbox starts checked")
	}
	win.Press("id:updater.automatic")
	if !win.Find("id:updater.automatic").Props.Checked || !updater.Status(root).AutomaticDownloads {
		t.Fatal("checking automatic downloads did not save the preference")
	}
	win.Press("id:updater.button.remind")
	checkForUpdates(app, root)
	win = app.Surface("title:" + windowTitle)
	if !win.Find("id:updater.automatic").Props.Checked {
		t.Fatal("reopening the window forgot the saved automatic downloads preference")
	}
	win.Press("id:updater.automatic")
	if win.Find("id:updater.automatic").Props.Checked || updater.Status(root).AutomaticDownloads {
		t.Fatal("unchecking automatic downloads did not save the preference")
	}
}

// Only a background check downloads by itself, so an app that checks only when asked offers no automatic downloads (#7617).
func TestUpdateWindowOffersAutomaticDownloadsOnlyWithAutomaticChecks(t *testing.T) {
	for _, checks := range []bool{true, false} {
		state := windowManifest()
		state.AutomaticChecks = checks
		app, root := startWindowApp(t, core.OSLinux, state)
		app.Update = func(bool) core.UpdateCheck { return windowOffer() }
		checkForUpdates(app, root)
		win := app.Surface("title:" + windowTitle)
		if !win.Exists("id:updater.button.install") {
			t.Fatal("the window offers no update")
		}
		if got := win.Exists("id:updater.automatic"); got != checks {
			t.Errorf("automatic checks %v: automatic downloads checkbox shown %v", checks, got)
		}
	}
}

func TestUpdateWindowNotesRenderMarkdownAndOpenLinks(t *testing.T) {
	app, root := startWindowApp(t, core.OSLinux, windowManifest())
	offer := windowOffer()
	offer.Releases[0].Notes[0].Text = "## What is new\n\n[Open the guide](https://example.com/guide)\n\n- **Important** item\n\n| Name | Value |\n| --- | --- |\n| One | Two |\n\n`code`"
	app.Update = func(bool) core.UpdateCheck { return offer }
	checkQuietly(app, root)
	win := app.Surface("title:" + windowTitle)
	texts := strings.Join(win.Texts(), "\n")
	for _, want := range []string{"What is new", "Open the guide", "Important item", "One", "Two", "code"} {
		if !strings.Contains(texts, want) {
			t.Errorf("window texts missing %q:\n%s", want, texts)
		}
	}
	win.Press("text:Open the guide")
	app.Settle()
	if got := app.OpenedURLs; len(got) != 1 || got[0] != "https://example.com/guide" {
		t.Fatalf("opened URLs = %q, want the release notes link", got)
	}
}

func TestUpdateWindowDownloadsAndRelaunches(t *testing.T) {
	app, root := startWindowApp(t, core.OSLinux, windowManifest())
	app.Update = func(bool) core.UpdateCheck { return windowOffer() }
	release := make(chan struct{})
	app.DownloadUpdate = func(_ context.Context, _ core.UpdateCheck, progress func(loaded, total int64)) error {
		progress(400000, 1000000)
		<-release
		return nil
	}
	checkForUpdates(app, root)
	win := app.Surface("title:" + windowTitle)
	win.Press("id:updater.button.install")
	// The window opens on the download's start, before the first progress arrives.
	app.WaitUntil(5*time.Second, func() bool {
		return strings.Contains(strings.Join(win.Texts(), "\n"), "400 KB of 1.0 MB")
	})
	texts := strings.Join(win.Texts(), "\n")
	for _, want := range []string{"Downloading update…", "400 KB of 1.0 MB", "Cancel"} {
		if !strings.Contains(texts, want) {
			t.Errorf("downloading texts missing %q:\n%s", want, texts)
		}
	}
	close(release)
	app.WaitUntil(5*time.Second, func() bool { return win.Exists("id:updater.button.relaunch") })
	if app.Restarts != 0 {
		t.Fatalf("installing restarted %d times before Relaunch", app.Restarts)
	}
	texts = strings.Join(win.Texts(), "\n")
	for _, want := range []string{"Ready to Relaunch", "Hello 1.1 is installed", "Relaunch Now", "Later"} {
		if !strings.Contains(texts, want) {
			t.Errorf("ready texts missing %q:\n%s", want, texts)
		}
	}
	if len(app.Installs) != 1 {
		t.Fatalf("installs = %+v, want one package", app.Installs)
	}
	win.Press("id:updater.button.relaunch")
	app.WaitUntil(5*time.Second, func() bool { return app.Restarts == 1 })
	if len(app.Surfaces()) != 0 {
		t.Fatalf("window stayed open after Relaunch: %d surfaces", len(app.Surfaces()))
	}
}

// TestUpdateWindowRepeatedCheckKeepsActiveUpdate checks that asking for
// updates again while a download runs, or while the window waits for
// Relaunch, keeps that window instead of replacing it and discarding the
// staged update.
func TestUpdateWindowRepeatedCheckKeepsActiveUpdate(t *testing.T) {
	app, root := startWindowApp(t, core.OSLinux, windowManifest())
	var checks atomic.Int32
	app.Update = func(bool) core.UpdateCheck {
		checks.Add(1)
		return windowOffer()
	}
	release := make(chan struct{})
	app.DownloadUpdate = func(_ context.Context, _ core.UpdateCheck, progress func(loaded, total int64)) error {
		progress(400000, 1000000)
		<-release
		return nil
	}
	checkForUpdates(app, root)
	win := app.Surface("title:" + windowTitle)
	win.Press("id:updater.button.install")
	app.WaitUntil(5*time.Second, func() bool { return win.Exists("id:updater.progress.message") })

	checkForUpdates(app, root)
	checkQuietly(app, root)
	if got := checks.Load(); got != 1 {
		t.Fatalf("checks while downloading = %d, want the active update kept without a new check", got)
	}
	if len(app.Surfaces()) != 1 || !win.Exists("id:updater.progress.message") || !win.Exists("id:updater.button.cancel") {
		t.Fatalf("a repeated check replaced the active downloading window")
	}

	close(release)
	app.WaitUntil(5*time.Second, func() bool { return win.Exists("id:updater.button.relaunch") })
	app.WaitUntil(5*time.Second, func() bool { return !root.UpdateActive() })
	if len(app.Installs) != 1 {
		t.Fatalf("installs = %+v, want the downloaded package installed", app.Installs)
	}

	checkForUpdates(app, root)
	if got := checks.Load(); got != 1 {
		t.Fatalf("checks while waiting for Relaunch = %d, want the Ready window kept", got)
	}
	if len(app.Surfaces()) != 1 || !win.Exists("id:updater.button.relaunch") || !strings.Contains(strings.Join(win.Texts(), "\n"), "Ready to Relaunch") {
		t.Fatalf("a repeated check replaced the Ready to Relaunch window")
	}
}

func TestUpdateWindowCancelDownloadDiscardsStaged(t *testing.T) {
	app, root := startWindowApp(t, core.OSLinux, windowManifest())
	app.Update = func(bool) core.UpdateCheck { return windowOffer() }
	release := make(chan struct{})
	app.DownloadUpdate = func(_ context.Context, _ core.UpdateCheck, progress func(loaded, total int64)) error {
		progress(400000, 1000000)
		<-release
		return nil
	}
	checkForUpdates(app, root)
	win := app.Surface("title:" + windowTitle)
	win.Press("id:updater.button.install")
	app.WaitUntil(5*time.Second, func() bool { return win.Exists("id:updater.button.cancel") })
	win.Press("id:updater.button.cancel")
	app.WaitUntil(5*time.Second, func() bool { return len(app.Surfaces()) == 0 })
	close(release)
	app.WaitUntil(5*time.Second, func() bool { return updater.Status(root).Phase == updater.PhaseIdle && !root.UpdateActive() })
	if len(app.Installs) != 0 || app.Restarts != 0 || len(app.Surfaces()) != 0 {
		t.Fatalf("cancelled download installed %+v, restarted %d, surfaces %d", app.Installs, app.Restarts, len(app.Surfaces()))
	}
}

func TestUpdateWindowSkipRemembersVersion(t *testing.T) {
	app, root := startWindowApp(t, core.OSLinux, windowManifest())
	app.Update = func(bool) core.UpdateCheck { return windowOffer() }
	checkQuietly(app, root)
	win := app.Surface("title:" + windowTitle)
	for _, req := range win.Window() {
		if req.Action == nsgotest.WindowOrderFront {
			t.Fatalf("a background offer took focus: %+v", win.Window())
		}
	}
	if got := updater.Status(root).Skipped; got != "" {
		t.Fatalf("Status says %q is skipped before the user skipped a version", got)
	}
	win.Press("id:updater.button.skip")
	app.WaitUntil(5*time.Second, func() bool { return len(app.Surfaces()) == 0 })
	if got := updater.Status(root).Skipped; got != "1.1" {
		t.Fatalf("Status says %q is skipped, want 1.1", got)
	}
	if len(app.Alerts()) != 0 {
		t.Fatalf("skip showed alerts: %+v", app.Alerts())
	}
	checkQuietly(app, root)
	if len(app.Surfaces()) != 0 || len(app.Alerts()) != 0 {
		t.Fatalf("a skipped version was offered again in the background")
	}
	checkForUpdates(app, root)
	win = app.Surface("title:" + windowTitle)
	if !win.Exists("id:updater.button.install") {
		t.Fatal("a check the user asked for did not offer the skipped version")
	}
	win.Press("id:updater.button.remind")
	app.WaitUntil(5*time.Second, func() bool { return len(app.Surfaces()) == 0 })
	if len(app.Installs) != 0 || app.Restarts != 0 || len(app.OpenedURLs) != 0 {
		t.Fatalf("Remind Me Later installed %+v, restarted %d, opened %v", app.Installs, app.Restarts, app.OpenedURLs)
	}
}

func TestUpdateWindowStatusViews(t *testing.T) {
	for _, tc := range []struct {
		name  string
		found core.UpdateCheck
		want  []string
		press string
	}{
		{"up to date", core.UpdateCheck{App: "Hello", Current: "1.0"}, []string{"You’re up to date", "Hello 1.0 is the newest version available.", "OK"}, "id:updater.button.ok"},
		{"error", core.UpdateCheck{Err: errors.New("offline")}, []string{"Can’t check for updates", "Something went wrong while checking for updates. Try again later.", "offline", "OK"}, "id:updater.button.ok"},
		{"unavailable", core.UpdateCheck{App: "Hello", Current: "1.0", Managed: core.UpdaterDevelopment}, []string{"Updates Unavailable", "This is a development build. It does not update itself.", "OK"}, "id:updater.button.ok"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			app, root := startWindowApp(t, core.OSLinux, windowManifest())
			app.Update = func(bool) core.UpdateCheck { return tc.found }
			checkForUpdates(app, root)
			win := app.Surface("title:" + windowTitle)
			texts := strings.Join(win.Texts(), "\n")
			for _, want := range tc.want {
				if !strings.Contains(texts, want) {
					t.Errorf("texts missing %q:\n%s", want, texts)
				}
			}
			win.Press(tc.press)
			app.WaitUntil(5*time.Second, func() bool { return len(app.Surfaces()) == 0 })
			if len(app.Alerts()) != 0 || app.Restarts != 0 {
				t.Fatalf("status view showed alerts %+v or restarted %d", app.Alerts(), app.Restarts)
			}
		})
	}
}

func TestUpdateWindowReadyFromPreparedUpdate(t *testing.T) {
	app, root := startWindowApp(t, core.OSLinux, windowManifest())
	app.Update = func(bool) core.UpdateCheck { return core.UpdateCheck{App: "Hello", Current: "1.0", Restart: true} }
	checkForUpdates(app, root)
	win := app.Surface("title:" + windowTitle)
	texts := strings.Join(win.Texts(), "\n")
	for _, want := range []string{"Ready to Relaunch", "A new build of Hello is ready. Restart to use it.", "Later", "Relaunch Now"} {
		if !strings.Contains(texts, want) {
			t.Errorf("ready texts missing %q:\n%s", want, texts)
		}
	}
	win.Press("id:updater.button.later")
	app.WaitUntil(5*time.Second, func() bool { return len(app.Surfaces()) == 0 })
	if app.Restarts != 0 {
		t.Fatal("Later restarted the app")
	}
	checkForUpdates(app, root)
	win = app.Surface("title:" + windowTitle)
	win.Press("id:updater.button.relaunch")
	app.WaitUntil(5*time.Second, func() bool { return app.Restarts == 1 })
}

func TestUpdateWindowInstallFailureOpensPage(t *testing.T) {
	for _, tc := range []struct {
		name     string
		download func(context.Context, core.UpdateCheck, func(int64, int64)) error
		install  func(string) error
	}{
		{"download", func(context.Context, core.UpdateCheck, func(int64, int64)) error {
			return errors.New("connection lost")
		}, nil},
		{"install", nil, func(string) error { return errors.New("verify failed") }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			app, root := startWindowApp(t, core.OSLinux, windowManifest())
			app.Update = func(bool) core.UpdateCheck { return windowOffer() }
			app.DownloadUpdate = tc.download
			app.InstallPackage = tc.install
			checkForUpdates(app, root)
			win := app.Surface("title:" + windowTitle)
			win.Press("id:updater.button.install")
			app.WaitUntil(5*time.Second, func() bool { return win.Exists("id:updater.button.open") })
			texts := strings.Join(win.Texts(), "\n")
			for _, want := range []string{"Can’t install the update", "Hello 1.1 couldn’t be downloaded or installed. You can get it from its page instead.", "Later", "Open Page"} {
				if !strings.Contains(texts, want) {
					t.Errorf("install error texts missing %q:\n%s", want, texts)
				}
			}
			win.Press("id:updater.button.open")
			app.WaitUntil(5*time.Second, func() bool { return len(app.OpenedURLs) == 1 })
			if app.OpenedURLs[0] != signedNewer.URL || app.Restarts != 0 || len(app.Surfaces()) != 0 {
				t.Fatalf("opened %v, restarted %d, surfaces %d", app.OpenedURLs, app.Restarts, len(app.Surfaces()))
			}
		})
	}
}

func TestUpdateWindowReusesItsWindow(t *testing.T) {
	app, root := startWindowApp(t, core.OSLinux, windowManifest())
	app.Update = func(bool) core.UpdateCheck { return windowOffer() }
	checkForUpdates(app, root)
	if len(app.Surfaces()) != 1 {
		t.Fatalf("surfaces after offer = %d, want 1", len(app.Surfaces()))
	}
	app.Update = func(bool) core.UpdateCheck { return core.UpdateCheck{App: "Hello", Current: "1.0"} }
	checkForUpdates(app, root)
	if len(app.Surfaces()) != 1 {
		t.Fatalf("surfaces after second check = %d, want the same window", len(app.Surfaces()))
	}
	win := app.Surface("title:" + windowTitle)
	if !strings.Contains(strings.Join(win.Texts(), "\n"), "You’re up to date") {
		t.Fatalf("reused window texts = %v", win.Texts())
	}
	win.Press("id:updater.button.ok")
	app.WaitUntil(5*time.Second, func() bool { return len(app.Surfaces()) == 0 })
}

func TestUpdateWindowLocalized(t *testing.T) {
	i18n.SetApp(i18n.NewCatalog("en", "ja", "zh-Hans", "zh-Hant"))
	defer i18n.SetApp(nil)
	var root *core.Scope
	app := nsgotest.StartApp(t, func(cx *core.Scope) {
		root = cx
		desktop.SetShutdownMode(cx, desktop.ShutdownOnExplicit)
	}, nsgotest.Environment(core.Environment{OS: core.OSLinux, Locale: "zh-Hans"}), nsgotest.UpdaterState(windowManifest()))
	app.Update = func(bool) core.UpdateCheck { return windowOffer() }
	checkForUpdates(app, root)
	win := app.Surface("title:软件更新")
	texts := strings.Join(win.Texts(), "\n")
	for _, want := range []string{"Hello 有新版本可用", "Hello 1.1 现已推出，你的版本是 1.0。", "更新说明", "跳过这个版本", "稍后提醒我", "安装更新"} {
		if !strings.Contains(texts, want) {
			t.Errorf("localized texts missing %q:\n%s", want, texts)
		}
	}
}
func TestUpdateWindowKeys(t *testing.T) {
	app, root := startWindowApp(t, core.OSLinux, windowManifest())
	app.Update = func(bool) core.UpdateCheck { return windowOffer() }
	checkQuietly(app, root)
	win := app.Surface("title:" + windowTitle)
	win.Key("escape")
	app.WaitUntil(5*time.Second, func() bool { return len(app.Surfaces()) == 0 })
	if len(app.Installs) != 0 || app.Restarts != 0 || len(app.OpenedURLs) != 0 {
		t.Fatalf("Escape installed %+v, restarted %d, opened %v", app.Installs, app.Restarts, app.OpenedURLs)
	}
	checkQuietly(app, root)
	win = app.Surface("title:" + windowTitle)
	win.Key("enter")
	app.WaitUntil(5*time.Second, func() bool { return win.Exists("id:updater.button.relaunch") })
	if len(app.Installs) != 1 || app.Restarts != 0 {
		t.Fatalf("Enter installed %+v, restarted %d", app.Installs, app.Restarts)
	}
	win.Key("enter")
	app.WaitUntil(5*time.Second, func() bool { return app.Restarts == 1 })
	if len(app.Surfaces()) != 0 {
		t.Fatalf("surfaces after Relaunch = %d", len(app.Surfaces()))
	}
}
