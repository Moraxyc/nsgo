package keys_test

import (
	"testing"

	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/nsgotest"
)

// The keys that ask for a context menu reach the focused view's, or the one around it, on desktops and in desktop browsers, once each and only when nothing took them.
func TestContextMenuKeysOnFocusedViews(t *testing.T) {
	keys := []string{"shift+f10", "contextmenu"}
	switch nsgotest.Target() {
	case "", "linux", "windows", "web":
	case "macos":
		keys = []string{"ctrl+enter"} // which presses a pressable view instead
	default:
		t.Skip("the platform has no such key")
	}
	var menus []core.ContextMenuEvent
	var used int
	focusable := func() bool { return true }
	app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
		row := core.Style{Width: core.Pt(100), Height: core.Pt(30)}
		return core.View{TestID: "around", OnContextMenu: func(e core.ContextMenuEvent) { menus = append(menus, e) }, Children: []core.Node{
			core.View{TestID: "plain", Focusable: focusable, Style: row},
			core.View{TestID: "takes", Focusable: focusable, Style: row, OnKeyDown: func(e core.KeyEvent) bool {
				if e.Key != "f10" && e.Key != "contextmenu" && e.Key != "enter" {
					return false
				}
				used++
				return true
			}},
			core.Input{TestID: "field", Style: row, OnContextMenu: func(e core.ContextMenuEvent) { menus = append(menus, e) }},
		}}
	}, nsgotest.Environment(core.Environment{OS: core.OSLinux, Idiom: core.IdiomDesktop}), nsgotest.Size(300, 200))
	for _, key := range keys {
		menus, used = nil, 0
		app.Focus("id:plain")
		app.Key(key)
		if len(menus) != 1 || !menus[0].Keyboard {
			t.Fatalf("%s asked %+v, want the view around once", key, menus)
		}
		if at := menus[0].PagePosition; at.X != 1 || at.Y != 29 {
			t.Errorf("%s: the menu opens at %v, want the focused view's bottom leading corner", key, at)
		}
		app.Focus("id:takes")
		app.Key(key)
		if len(menus) != 1 || used != 1 {
			t.Errorf("%s: the view that takes it heard it %d times and %d menus opened", key, used, len(menus)-1)
		}
		app.Focus("id:field")
		app.Key(key)
		if len(menus) != 2 || !menus[1].Keyboard || menus[1].PagePosition.Y < 60 || menus[1].PagePosition.Y > 91 {
			t.Errorf("%s in the field asked %+v, want its own menu in it", key, menus[1:])
		}
	}
	app.RightClick("id:plain")
	if e := menus[len(menus)-1]; len(menus) != 3 || e.Keyboard || e.Pointer != core.PointerMouse {
		t.Errorf("a secondary click asked %+v, want the view around, by the mouse", menus[2:])
	}
}
