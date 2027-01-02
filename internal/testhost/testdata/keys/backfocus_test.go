package keys_test

import (
	"testing"
	"time"

	"github.com/nsgo-dev/nsgo/base"
	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/nsgotest"
	"github.com/nsgo-dev/nsgo/ui"
)

// TestBackLeavesAFieldThatBindsEscape goes back once from a field that binds Escape while it has the focus, as a command menu's search does: Back leaves the field first, and what it bound is gone by the time Escape comes.
func TestBackLeavesAFieldThatBindsEscape(t *testing.T) {
	if target := nsgotest.Target(); target != "" && target != "linux" {
		t.Skipf("Back leaves the field on Linux, not on %s", target)
	}
	for range 10 {
		var field core.Ref
		var backs, escapes int
		app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
			focused := core.NewSignal(cx, false)
			cx.OnBackPress(func() bool { backs++; return true })
			return core.View{Children: []core.Node{
				core.Input{TestID: "field", Ref: &field, OnFocus: func() { focused.Set(true) }, OnBlur: func() { focused.Set(false) }, Style: core.Style{Width: core.Pt(240), Height: core.Pt(30)}},
				core.Show{When: focused.Get, Then: func(cx *core.Scope) core.Node {
					cx.OnKeyWith("escape", core.KeyOptions{When: core.KeyAlways}, func() { escapes++ })
					return nil
				}},
			}}
		})
		app.Press("id:field")
		app.Back()
		if backs != 1 || escapes != 0 {
			t.Fatalf("one Back went back %d times and ran the field's Escape %d times, want 1 and 0", backs, escapes)
		}
	}
}

// TestBackClosesACommandDialogThatJustOpened goes back as soon as the dialog shows, while its search takes the focus.
func TestBackClosesACommandDialogThatJustOpened(t *testing.T) {
	switch target := nsgotest.Target(); target {
	case "", "linux", "macos", "windows":
	default:
		t.Skipf("tests the desktops, not %s", target)
	}
	app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
		open := core.NewSignal(cx, false)
		cx.OnKeyWith("mod+k", core.KeyOptions{When: core.KeyAlways}, func() { open.Set(true) })
		return core.View{Children: []core.Node{
			core.Text{Content: "main", TestID: "main"},
			ui.CommandDialog{Open: open.Get, OnOpenChange: func(o bool, _ base.Reason) { open.Set(o) }, TestID: "dialog",
				Command: ui.Command{Items: func() []base.CommandItem { return []base.CommandItem{{ID: "one", Label: "One"}} }}},
		}}
	})
	for range 20 {
		app.Key("mod+k")
		app.WaitFor("id:dialog", 5*time.Second)
		app.Back()
		app.WaitForGone("id:dialog", 5*time.Second)
	}
}
