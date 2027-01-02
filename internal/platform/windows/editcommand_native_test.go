//go:build windows

package windows

import (
	"fmt"
	"sync"
	"testing"

	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/internal/driver"
)

// TestInputContextMenuGoesToTheApp has a field with OnContextMenu report the
// menu key and a secondary click, with the edit actions it can take, in
// place of Windows' edit menu, which a field without one keeps, and runs
// Ref's edit actions on it.
func TestInputContextMenuGoesToTheApp(t *testing.T) {
	if testing.Short() {
		t.Skip("opens a window")
	}
	title := "nsgo-input-menu"
	var ref core.Ref
	var scope *core.Scope
	var mu sync.Mutex
	var acts []core.EditAction
	offered := func(i int) core.EditAction {
		mu.Lock()
		defer mu.Unlock()
		return acts[i]
	}
	app := func(cx *core.Scope) core.Node {
		scope = cx
		menus, text := core.NewSignal(cx, 0), core.NewSignal(cx, "Hello world")
		cx.Effect(func() { cx.SetTitle(fmt.Sprintf("%s|%d|%s", title, menus.Get(), text.Get())) })
		return core.View{Style: core.Style{Padding: driver.All(20), Gap: 10, Background: driver.RGB(0xffffff)}, Children: []core.Node{
			core.Input{TestID: "own", Ref: &ref, Style: core.Style{Height: driver.Pt(30)}, DefaultValue: "Hello world",
				OnChange: text.Set,
				OnContextMenu: func(core.ContextMenuEvent) {
					mu.Lock()
					acts = append(acts, ref.EditActions())
					mu.Unlock()
					menus.Update(func(n int) int { return n + 1 })
				}},
			core.Input{TestID: "plain", Style: core.Style{Height: driver.Pt(30)}},
		}}
	}
	rt := startRunThread(t, app, Options{Title: title + "|start", Width: 360, Height: 240})
	hwnd := waitForWindow(t, title+"|0|Hello world", rt.done)
	if hwnd == 0 {
		return
	}
	rt.setHWND(hwnd)
	var own *textInput
	onMain(t, hwnd, func(w *window) {
		for _, v := range w.views {
			if v == nil || v.field == nil {
				continue
			}
			if v.props.TestID == "own" {
				own = v.field
			} else if v.events.Has(driver.EventContextMenu) {
				t.Error("a field without OnContextMenu asks for its menus")
			}
		}
		w.setFocus(own)
		own.selectRange(driver.TextRange{Start: 6, End: 11})
		if !w.fieldContextMenu(nil) {
			t.Error("the menu key found no field")
		}
	})
	waitForText(t, hwnd, title+"|1|Hello world", rt.done)
	if got, want := offered(0)&^core.EditPaste, core.EditCut|core.EditCopy|core.EditSelectAll; got != want {
		t.Errorf("the menu offered %b, want Cut, Copy and Select All with nothing to undo or redo", got)
	}
	scope.Post(ref.Cut)
	waitForText(t, hwnd, title+"|1|Hello ", rt.done)
	scope.Post(ref.Undo)
	waitForText(t, hwnd, title+"|1|Hello world", rt.done)
	onMain(t, hwnd, func(w *window) {
		if got := w.clipboard(); got != "world" {
			t.Errorf("the clipboard holds %q after Cut, want world", got)
		}
		// A secondary click in the field.
		x, y := own.world.apply(5, 5)
		at := driver.Point{X: driver.Points(x), Y: driver.Points(y)}
		if !w.fieldContextMenu(&at) {
			t.Error("the secondary click found no field")
		}
	})
	waitForText(t, hwnd, title+"|2|Hello world", rt.done)
	if got := offered(1); got&(core.EditPaste|core.EditRedo|core.EditSelectAll) != core.EditPaste|core.EditRedo|core.EditSelectAll {
		t.Errorf("after Cut and Undo the menu offered %b, want Paste, Redo and Select All", got)
	}
	scope.Post(ref.SelectAll)
	scope.Post(ref.Paste)
	waitForText(t, hwnd, title+"|2|world", rt.done)
}
