package keys_test

import (
	"sync/atomic"
	"testing"
	"time"

	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/desktop"
	"github.com/nsgo-dev/nsgo/nsgotest"
)

// TestChooseMenuActsOnTheMainWindow has a second window set a menu of its own, which leaves the main window's as it is where each window has one.
func TestChooseMenuActsOnTheMainWindow(t *testing.T) {
	switch target := nsgotest.Target(); target {
	case "", "windows", "linux":
	default:
		t.Skipf("windows have no menu bars of their own on %s", target)
	}
	var first, second atomic.Int32
	var open func()
	app := nsgotest.StartApp(t, func(cx *core.Scope) {
		cx.SetMainView(func(cx *core.Scope) core.Node {
			desktop.SetApplicationMenu(cx, []desktop.MenuItem{{Label: "File", Items: []desktop.MenuItem{{Label: "New", OnSelect: func() { first.Add(1) }}}}})
			return core.Text{Content: "main", TestID: "main"}
		})
		open = func() {
			desktop.OpenWindow(cx, desktop.WindowOptions{Title: "Other", Width: 320, Height: 200}, func(cx *core.Scope) core.Node {
				desktop.SetApplicationMenu(cx, []desktop.MenuItem{{Label: "Tools", Items: []desktop.MenuItem{{Label: "Run", OnSelect: func() { second.Add(1) }}}}})
				return core.Text{Content: "other", TestID: "other"}
			})
		}
	}, nsgotest.Environment(core.Environment{OS: core.OSLinux, Idiom: core.IdiomDesktop}))
	app.WaitFor("id:main", 5*time.Second)
	app.Post(open)
	app.WaitUntil(5*time.Second, func() bool { return len(app.Surfaces()) == 2 && app.Surface("index:1").Exists("id:other") })
	if len(app.Menu) != 1 || app.Menu[0].Label != "File" {
		t.Errorf("the menu is the other window's: %+v", app.Menu)
	}
	app.ChooseMenu("File", "New")
	if first.Load() != 1 || second.Load() != 0 {
		t.Errorf("the main window's item ran %d times and the other window's %d, want 1 and 0", first.Load(), second.Load())
	}
}
