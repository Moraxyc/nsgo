//go:build windows

package windows

import (
	"testing"
	"time"
	"unsafe"

	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/internal/driver"
	"github.com/nsgo-dev/nsgo/internal/engine"
)

// TestOpenerMenuShortcutsNative presses the shortcuts of the app surface's menu in windows without a menu, the second opened from the first: an item with OnSelect runs once in the app, an editing role looks at the focused window's field, F11 follows an item that takes it, and Close closes the focused window alone.
func TestOpenerMenuShortcutsNative(t *testing.T) {
	if testing.Short() {
		t.Skip("opens windows")
	}
	const vkF7, vkF8, vkF9 = 0x76, 0x77, 0x78
	chosen := make(chan string, 8)
	app := core.AppRoot(func(cx *core.Scope) {
		cx.SetShutdownMode(core.ShutdownOnExplicit)
		cx.SetApplicationMenu([]core.MenuItem{{Label: "Tools", Items: []core.MenuItem{
			{Label: "Run", Shortcut: "f8", OnSelect: func() { chosen <- "run" }},
			{Label: "Present", Shortcut: "f11", OnSelect: func() { chosen <- "present" }},
			{Label: "Select All", Role: core.MenuSelectAll, Shortcut: "f7", OnSelect: func() { chosen <- "select all" }},
			{Label: "Close", Role: core.MenuClose, Shortcut: "f9"},
		}}})
		cx.OpenWindow(core.WindowOptions{Title: "nsgo-opener-menu-child", Width: 220, Height: 120}, func(cx *core.Scope) core.Node {
			cx.OpenWindow(core.WindowOptions{Title: "nsgo-opener-menu-grandchild", Width: 220, Height: 120}, func(*core.Scope) core.Node {
				return core.Input{Value: func() string { return "hello" }, AutoFocus: true, Style: core.Style{Width: core.Pt(200), Height: core.Pt(30)}}
			})
			return core.View{}
		})
	})
	startAppWith(t, app, Options{Title: "nsgo-opener-menu", Width: 220, Height: 120, Hidden: true})
	find := func(title string) uintptr {
		for deadline := time.Now().Add(5 * time.Second); ; time.Sleep(10 * time.Millisecond) {
			if h, _, _ := findWindowW.Call(0, uintptr(unsafe.Pointer(wide(title)))); h != 0 {
				waitForMount(t, h)
				return h
			}
			if time.Now().After(deadline) {
				t.Fatalf("no window titled %q", title)
			}
		}
	}
	child, grandchild := find("nsgo-opener-menu-child"), find("nsgo-opener-menu-grandchild")
	expect := func(what, want string) {
		t.Helper()
		select {
		case got := <-chosen:
			if got != want {
				t.Fatalf("%s chose %q, want %q", what, got, want)
			}
		case <-time.After(5 * time.Second):
			t.Fatalf("%s chose nothing, want %q", what, want)
		}
	}
	for _, h := range []uintptr{child, grandchild} {
		postMessageW.Call(h, wmKeyDown, vkF8, 1)
		expect("F8", "run")
		postMessageW.Call(h, wmKeyDown, vkF11, 1)
		expect("F11", "present")
	}

	// With no field to edit, the item's own action runs; the focused window's field keeps an editing shortcut (menuShortcut).
	postMessageW.Call(child, wmKeyDown, vkF7, 1)
	expect("F7", "select all")
	postMessageW.Call(grandchild, wmKeyDown, vkF7, 1)

	postMessageW.Call(grandchild, wmKeyDown, vkF9, 1)
	for deadline := time.Now().Add(5 * time.Second); ; time.Sleep(10 * time.Millisecond) {
		if ok, _, _ := winIsWindow.Call(grandchild); ok == 0 {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("Close did not close the focused window")
		}
	}
	if ok, _, _ := winIsWindow.Call(child); ok == 0 {
		t.Fatal("Close closed another window")
	}
	select {
	case got := <-chosen:
		t.Fatalf("%q ran as well", got)
	default:
	}
}

// TestOpenerMenuShortcuts checks which menu a shortcut is looked up in: the window's own first, then the app's own surface's until that closes, with the item reported to the engine of the window it came from.
func TestOpenerMenuShortcuts(t *testing.T) {
	start := func(events *[]driver.Event) *engine.Engine {
		eng := engine.Start(noopPlatform{}, func(*core.Scope) core.Node { return core.View{} }, engine.Options{
			Event: func(_ uint32, ev driver.Event) { *events = append(*events, ev) },
		})
		t.Cleanup(eng.Close)
		return eng
	}
	var openerEvents, childEvents []driver.Event
	opener := &window{engine: start(&openerEvents), chrome: chrome{keys: map[string]menuRef{
		"f8": {id: 42}, "f9": {id: 43}, "mod+r": {id: 44, notInText: true}, "f11": {role: driver.MenuToggleFullScreen}}}}
	child := &window{hostWindow: opener, engine: start(&childEvents), chrome: chrome{keys: map[string]menuRef{"f9": {id: 7}}}}

	const vkF8 = 0x77
	if !child.shortcutTakes(vkF8, 0) || !child.shortcut(vkF8, 0) {
		t.Fatal("the child did not take its opener's F8")
	}
	if len(openerEvents) != 1 || openerEvents[0].Kind != driver.EventMenu || openerEvents[0].Count != 42 || len(childEvents) != 0 {
		t.Fatalf("F8 told the opener %+v and the child %+v, want item 42 at the opener alone", openerEvents, childEvents)
	}
	if !child.menuShortcut("f9") || len(openerEvents) != 1 || len(childEvents) != 1 || childEvents[0].Count != 7 {
		t.Fatalf("F9 told the opener %+v and the child %+v, want the child's own item 7", openerEvents, childEvents)
	}
	if child.menuShortcut("f11") {
		t.Fatal("a window that cannot go full screen took the opener's F11")
	}
	child.focus = &textInput{}
	if child.menuShortcut("mod+r") {
		t.Fatal("the opener's menu took the focused field's key")
	}
	child.focus = nil

	opener.destroying = true
	if child.shortcutTakes(vkF8, 0) || child.menuShortcut("f8") {
		t.Fatal("a closing opener's shortcut was taken")
	}
	if !child.menuShortcut("f9") {
		t.Fatal("the child lost its own shortcut with its opener")
	}
}
