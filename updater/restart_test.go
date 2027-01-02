//go:build !nsgo_steam

package updater_test

import (
	"testing"
	"time"

	"github.com/nsgo-dev/nsgo/base"
	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/nsgotest"
	"github.com/nsgo-dev/nsgo/updater"
)

// TestUpdateWaitsForQuitRequest checks that the restart into an installed update, which on Windows runs the release's setup or starts the portable executable that replaced the running one, and on macOS swaps in the bundle it staged, waits for OnQuitRequest's handlers, and that one canceling it keeps the app running.
func TestUpdateWaitsForQuitRequest(t *testing.T) {
	windowsSetup := signedNewer
	windowsSetup.Download = "https://example.com/hello-1.1-windows-x64-setup.exe"
	for _, platform := range []struct {
		name  string
		os    core.OS
		opts  []nsgotest.Option
		found core.UpdateCheck
	}{{"linux", core.OSLinux, nil, signedNewer}, {"windows", core.OSWindows, nil, windowsSetup},
		{"macos", core.OSMacOS, []nsgotest.Option{nsgotest.UpdaterState(macManifest)}, signedNewerDMG}} {
		for _, decision := range []string{"cancel", "defer-cancel", "defer-approve"} {
			t.Run(platform.name+"/"+decision, func(t *testing.T) {
				fakeDownload(t)
				var requests int
				var answer func(bool)
				allowUserQuit := false
				app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
					cx.OnQuitRequest(func(q *core.QuitRequest) {
						requests++
						if q.Restart() != !allowUserQuit {
							t.Errorf("restart=%v, allowUserQuit=%v", q.Restart(), allowUserQuit)
						}
						if allowUserQuit {
							return
						}
						if decision == "cancel" {
							q.Cancel()
						} else {
							answer = q.Defer()
						}
					})
					return base.Button{OnPress: func(core.PressEvent) { updater.Check(cx) },
						Children: []core.Node{core.Text{Content: "Check"}}}
				}, append([]nsgotest.Option{nsgotest.Environment(core.Environment{OS: platform.os})}, platform.opts...)...)
				app.Update = func(bool) core.UpdateCheck { return platform.found }
				app.Press("text:Check")
				if platform.name == "macos" {
					win := app.Surface("title:Software Update")
					win.Press("id:updater.button.install")
					app.WaitUntil(5*time.Second, func() bool { return win.Exists("id:updater.button.relaunch") })
					win.Press("id:updater.button.relaunch")
				} else {
					app.Answer(0)
				}
				app.WaitUntil(5*time.Second, func() bool { return requests != 0 || app.Restarts != 0 })
				if requests != 1 || app.Restarts != 0 || app.Quits != 0 {
					t.Fatalf("quit requests=%d, restarts=%d, quits=%d before approval", requests, app.Restarts, app.Quits)
				}
				if decision == "defer-approve" {
					answer(true)
					app.WaitUntil(time.Second, func() bool { return app.Restarts == 1 })
					if app.Quits != 1 {
						t.Fatalf("approved restart quit %d times", app.Quits)
					}
					return
				}
				if answer != nil {
					answer(false)
					app.Settle()
				}
				allowUserQuit = true
				app.RequestQuit(false)
				if requests != 2 || app.Quits != 1 || app.Restarts != 0 {
					t.Fatalf("later user quit: requests=%d, quits=%d, restarts=%d", requests, app.Quits, app.Restarts)
				}
			})
		}
	}
}
