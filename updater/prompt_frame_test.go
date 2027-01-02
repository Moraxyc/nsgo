//go:build !nsgo_steam

package updater

import (
	"errors"
	"testing"
	"time"

	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/desktop"
	"github.com/nsgo-dev/nsgo/nsgotest"
)

// TestPromptWindowFrameAnimatesWithView checks that a visible update window
// eases its size when the state changes, and snaps when reduced motion asks
// for it.
func TestPromptWindowFrameAnimatesWithView(t *testing.T) {
	for _, reduce := range []bool{false, true} {
		name := "animated"
		if reduce {
			name = "reduced_motion"
		}
		t.Run(name, func(t *testing.T) {
			var (
				root *core.Scope
				p    *prompt
			)
			app := nsgotest.StartApp(t, func(cx *core.Scope) {
				root = cx
				desktop.SetShutdownMode(cx, desktop.ShutdownOnExplicit)
			}, nsgotest.Environment(core.Environment{OS: core.OSMacOS, ReduceMotion: reduce}),
				nsgotest.UpdaterState(core.UpdaterState{Managed: core.UpdaterSelf, AutomaticChecks: true}))
			app.Post(func() { p = openCheckingPrompt(root) })
			app.WaitUntil(3*time.Second, func() bool { return len(app.Surfaces()) > 0 })
			win := app.Surface("title:Software Update")
			app.WaitUntil(3*time.Second, func() bool { return win.Exists("id:updater.progress.bar") })
			before := len(win.Window())

			app.Post(func() { p.pose(errorView(p.msgs, errors.New("network unreachable")), true) })
			app.WaitUntil(3*time.Second, func() bool { return win.Exists("id:updater.detail") })
			resized := false
			for _, r := range win.Window()[before:] {
				if r.Action != nsgotest.WindowSetFrame || (r.Frame.Width == 0 && r.Frame.Height == 0) {
					continue
				}
				resized = true
				if r.Frame.Animated == reduce {
					t.Fatalf("SetFrame Animated = %v, want %v (frame = %+v)", r.Frame.Animated, !reduce, r.Frame)
				}
			}
			if !resized {
				t.Fatalf("no SetFrame after switching checking to error: %+v", win.Window())
			}
		})
	}
}
