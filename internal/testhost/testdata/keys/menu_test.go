package keys_test

import (
	"sync/atomic"
	"testing"
	"time"

	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/desktop"
	"github.com/nsgo-dev/nsgo/nsgotest"
)

func menuTarget(t *testing.T) {
	switch target := nsgotest.Target(); target {
	case "", "macos", "windows", "linux":
	default:
		t.Skipf("%s has no menu bar", target)
	}
}

// TestChooseMenuRunsEveryKindOfItem chooses a plain item, a checkable one, and a radio one that is checked and one that is not, each of which runs what it does.
func TestChooseMenuRunsEveryKindOfItem(t *testing.T) {
	menuTarget(t)
	var ran [4]atomic.Int32
	app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
		count := func(i int) func() { return func() { ran[i].Add(1) } }
		desktop.SetApplicationMenu(cx, []desktop.MenuItem{{Label: "Go", Items: []desktop.MenuItem{
			{Label: "Plain", OnSelect: count(0)},
			{Label: "Check", Checkable: true, OnSelect: count(1)},
			{Label: "Here", Radio: true, Checked: true, OnSelect: count(2)},
			{Label: "There", Radio: true, OnSelect: count(3)},
		}}})
		return core.Text{Content: "main", TestID: "main"}
	}, nsgotest.Environment(core.Environment{OS: core.OSLinux, Idiom: core.IdiomDesktop}))
	for i, label := range []string{"Plain", "Check", "Here", "There"} {
		app.ChooseMenu("Go", label)
		if n := ran[i].Load(); n != 1 {
			t.Errorf("%s ran %d times, want 1", label, n)
		}
	}
}

// TestChoosePopupRunsARadioItem is TestChooseMenuRunsEveryKindOfItem for a context menu.
func TestChoosePopupRunsARadioItem(t *testing.T) {
	menuTarget(t)
	var ran [2]atomic.Int32
	var open func()
	app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
		open = func() {
			desktop.PopupMenu(cx, []desktop.MenuItem{
				{Label: "Here", Radio: true, Checked: true, OnSelect: func() { ran[0].Add(1) }},
				{Label: "There", Radio: true, OnSelect: func() { ran[1].Add(1) }},
			}, core.Point{X: 20, Y: 20}, nil)
		}
		return core.Text{Content: "main", TestID: "main"}
	}, nsgotest.Environment(core.Environment{OS: core.OSLinux, Idiom: core.IdiomDesktop}))
	for i, label := range []string{"Here", "There"} {
		app.Post(open)
		app.WaitUntil(5*time.Second, func() bool { return len(app.PopupMenu) == 2 })
		app.ChoosePopup(label)
		if n := ran[i].Load(); n != 1 {
			t.Errorf("%s ran %d times, want 1", label, n)
		}
	}
}
