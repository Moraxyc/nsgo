//go:build windows

package windows

import (
	"fmt"
	"testing"
	"time"

	"github.com/nsgo-dev/nsgo/base"
	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/internal/driver"
)

// TestContextMenuKeyOnViews presses the menu key and Shift+F10 through the system's input queue on views with the focus: the nearest view around one that listens opens its menu, once per press, and only when nothing else took the key, for which Windows sends WM_CONTEXTMENU all the same as the menu key comes up (#5752).
func TestContextMenuKeyOnViews(t *testing.T) {
	if testing.Short() {
		t.Skip("opens a window")
	}
	const title = "nsgo-context-menu-key"
	var first, hears, drawn core.Ref
	var scope *core.Scope
	var bound *core.Signal[bool]
	app := func(cx *core.Scope) core.Node {
		scope = cx
		bound = core.NewSignal(cx, false)
		log := core.NewSignal(cx, "")
		add := func(s string) { log.Update(func(v string) string { return v + " " + s }) }
		cx.Effect(func() { cx.SetTitle(title + "|" + log.Get()) })
		row := core.Style{Width: driver.Pt(120), Height: driver.Pt(30)}
		press := func(core.PressEvent) {}
		return core.View{Style: core.Style{Width: driver.Pt(240), Height: driver.Pt(240), Background: driver.RGB(0xffffff)}, Children: []core.Node{
			core.Dynamic(func(cx *core.Scope) core.Node {
				if bound.Get() {
					cx.OnKey("shift+f10", func() { add("binding") })
					cx.OnKey("contextmenu", func() { add("binding") })
				}
				return nil
			}),
			core.View{OnContextMenu: func(e core.ContextMenuEvent) {
				add(fmt.Sprintf("outer(%v,%v,%v)", e.PagePosition.X, e.PagePosition.Y, e.Keyboard))
			}, Children: []core.Node{
				core.View{Ref: &first, OnPress: press, Style: row},
				core.View{Ref: &hears, OnPress: press, Style: row, OnKeyDown: func(e core.KeyEvent) bool {
					if e.Key != "f10" && e.Key != "contextmenu" {
						return false
					}
					add("view")
					return true
				}},
				base.ContextMenu{Trigger: core.View{Ref: &drawn, OnPress: press, Style: row, OnFocus: func() { add("focus") }, OnBlur: func() { add("blur") }},
					Children: []core.Node{
						base.MenuItem{Children: []core.Node{core.Text{Content: "One"}}, OnSelect: func() { add("one") }},
						base.MenuItem{Children: []core.Node{core.Text{Content: "Two"}}, OnSelect: func() { add("two") }},
					}},
			}},
		}}
	}
	hwnd := startApp(t, title, app, 240, 240)
	waitForTitle(t, hwnd, title+"|", 5*time.Second)
	if !takeForeground(hwnd) {
		t.Skip("another window keeps the front")
	}
	want := title + "|"
	step := func(what, reports string, do func()) {
		t.Helper()
		do()
		if reports != "" {
			want += " " + reports
		}
		for deadline := time.Now().Add(2 * time.Second); windowText(hwnd) != want && time.Now().Before(deadline); {
			time.Sleep(10 * time.Millisecond)
		}
		time.Sleep(150 * time.Millisecond) // for one report too many
		if got := windowText(hwnd); got != want {
			t.Fatalf("%s: the window heard %q, want %q", what, got, want)
		}
	}
	focus := func(r *core.Ref) func() { return func() { scope.Post(r.Focus) } }
	keys := func(k ...byte) func() { return func() { sendKeys(t, hwnd, k...) } }
	step("the menu key without a focus", "", keys(vkApps))
	step("focus", "", focus(&first))
	step("the menu key", "outer(1,29,true)", keys(vkApps))
	step("Shift+F10", "outer(1,29,true)", keys(vkShift, vkF10))
	step("Shift+F10 held", "outer(1,29,true)", func() {
		if fg, _, _ := getForegroundWindow.Call(); fg != hwnd {
			t.Fatal("the window left the front before the keys were sent")
		}
		const keyUp = 0x2
		for _, k := range []uintptr{vkShift, vkF10, vkF10, vkF10} {
			scan, _, _ := mapVirtualKeyW.Call(k, 0)
			keybdEvent.Call(k, scan, 0, 0)
		}
		for _, k := range []uintptr{vkF10, vkShift} {
			scan, _, _ := mapVirtualKeyW.Call(k, 0)
			keybdEvent.Call(k, scan, keyUp, 0)
		}
	})
	step("focus the one that takes the keys", "", focus(&hears))
	step("the menu key there", "view", keys(vkApps))
	step("Shift+F10 there", "view", keys(vkShift, vkF10))
	step("focus the first again", "", focus(&first))
	step("the menu key after it was taken", "outer(1,29,true)", keys(vkApps))
	step("bind", "", func() { scope.Post(func() { bound.Set(true) }) })
	step("the menu key bound", "binding", keys(vkApps))
	step("Shift+F10 bound", "binding", keys(vkShift, vkF10))
	step("unbind", "", func() { scope.Post(func() { bound.Set(false) }) })
	step("focus a drawn menu's trigger", "focus", focus(&drawn))
	step("the menu key opens it", "blur", keys(vkApps))
	step("Escape gives the focus back", "focus", keys(vkEscape))
	step("Shift+F10 opens it", "blur", keys(vkShift, vkF10))
	step("Return chooses its first item", "one focus", keys(vkReturn))
}
