//go:build linux && !android

package linux

import (
	"sync"
	"testing"
	"time"

	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/internal/driver"
)

// TestInputContextMenuGoesToTheApp has a GtkEntry and a GtkTextView with
// OnContextMenu report the menu key and a secondary click, with the edit
// actions they can take, in place of GTK's menu, which a field without one
// keeps, and runs Ref's edit actions on them.
func TestInputContextMenuGoesToTheApp(t *testing.T) {
	if testing.Short() {
		t.Skip("opens a window")
	}
	const title = "nsgo-linux-input-menu"
	var (
		mu                 sync.Mutex
		acts               = map[string][]core.EditAction{}
		lineText, areaText string
		lineRef, areaRef   core.Ref
		scope              *core.Scope
	)
	menu := func(id string, ref *core.Ref) func(core.ContextMenuEvent) {
		return func(core.ContextMenuEvent) {
			mu.Lock()
			acts[id] = append(acts[id], ref.EditActions())
			mu.Unlock()
		}
	}
	w := startTestWindow(t, func(cx *core.Scope) core.Node {
		scope = cx
		cx.SetTitle(title)
		row := core.Style{Width: driver.Pt(320), Height: driver.Pt(28), FontSize: 14}
		return core.View{Style: core.Style{Width: driver.Pt(360), Height: driver.Pt(300), Padding: driver.All(8), Gap: 6,
			Background: driver.RGB(0xffffff)}, Children: []core.Node{
			core.Input{TestID: "line", Ref: &lineRef, DefaultValue: "Hello world", Style: row, OnContextMenu: menu("line", &lineRef),
				OnChange: func(s string) { mu.Lock(); lineText = s; mu.Unlock() }},
			core.Input{TestID: "area", Ref: &areaRef, DefaultValue: "Lines", Multiline: true, OnContextMenu: menu("area", &areaRef),
				Style:    core.Style{Width: driver.Pt(320), Height: driver.Pt(80), FontSize: 14},
				OnChange: func(s string) { mu.Lock(); areaText = s; mu.Unlock() }},
			core.Input{TestID: "plain", Style: row},
		}}
	}, Options{Title: title, Width: 360, Height: 300})
	waitForTitle(t, w, title)
	field := func(id string) *view {
		for _, v := range w.views {
			if v != nil && v.viewProps().TestID == id && v.entry != 0 {
				return v
			}
		}
		return nil
	}
	waitCond := func(desc string, cond func() bool) {
		t.Helper()
		deadline := time.Now().Add(5 * time.Second)
		for time.Now().Before(deadline) {
			ok := false
			w.onLoop(t, func() { ok = cond() })
			if ok {
				return
			}
			time.Sleep(15 * time.Millisecond)
		}
		t.Fatalf("timed out waiting for %s", desc)
	}
	offered := func(id string) []core.EditAction {
		mu.Lock()
		defer mu.Unlock()
		return acts[id]
	}
	waitCond("the editors", func() bool { return field("line") != nil && field("area") != nil && field("plain") != nil })

	w.onLoop(t, func() {
		if field("plain").events.Has(driver.EventContextMenu) {
			t.Error("a field without OnContextMenu asks for its menus")
		}
		v := field("line")
		w.focusEntry(v)
		w.selectRange(v, driver.TextRange{Start: 6, End: 11})
		if !w.contextMenuKey(gdkMenuKey, 0, false) {
			t.Error("the menu key went to GTK's menu")
		}
	})
	waitCond("the entry's menu", func() bool { return len(offered("line")) == 1 })
	if got := offered("line")[0]; got&(core.EditCut|core.EditCopy|core.EditSelectAll) != core.EditCut|core.EditCopy|core.EditSelectAll {
		t.Errorf("the entry offered %b, want Cut, Copy and Select All", got)
	}
	// history opens the entry's menu again and checks which of Undo and Redo it offers, the text and selection staying as they were.
	history := func(when string, want core.EditAction) {
		t.Helper()
		n := len(offered("line"))
		w.onLoop(t, func() {
			v := field("line")
			text := w.editorText(v)
			start, end := w.selection(v)
			w.contextMenuKey(gdkMenuKey, 0, false)
			if s, e := w.selection(v); w.editorText(v) != text || s != start || e != end {
				t.Errorf("%s: the menu left %q with %d–%d selected, want %q with %d–%d", when, w.editorText(v), s, e, text, start, end)
			}
		})
		waitCond("the entry's menu "+when, func() bool { return len(offered("line")) > n })
		if got := offered("line")[n] & (core.EditUndo | core.EditRedo); got != want {
			t.Errorf("%s: the entry offered Undo and Redo as %b, want %b", when, got, want)
		}
	}
	history("before any edit", 0)
	scope.Post(lineRef.Cut)
	waitCond("the cut", func() bool { mu.Lock(); defer mu.Unlock(); return lineText == "Hello " })
	history("after a cut", core.EditUndo)
	scope.Post(lineRef.Undo)
	waitCond("the undo", func() bool { return w.editorText(field("line")) == "Hello world" })
	history("after its undo", core.EditRedo)
	scope.Post(lineRef.Redo)
	waitCond("the redo", func() bool { return w.editorText(field("line")) == "Hello " })
	scope.Post(lineRef.Undo)
	waitCond("the second undo", func() bool { return w.editorText(field("line")) == "Hello world" })

	w.onLoop(t, func() {
		b, _ := w.surfaceBounds(field("area"))
		at := driver.Point{X: b.Origin.X + 10, Y: b.Origin.Y + 10}
		w.contextMenu(at)
	})
	waitCond("the text view's menu", func() bool { return len(offered("area")) == 1 })
	if got := offered("area")[0]; got&(core.EditSelectAll|core.EditPaste) != core.EditSelectAll|core.EditPaste || got&(core.EditUndo|core.EditCut) != 0 {
		t.Errorf("the text view offered %b, want Paste and Select All, and no Cut or Undo", got)
	}
	scope.Post(func() {
		areaRef.SelectAll()
		areaRef.Paste()
	})
	waitCond("the paste", func() bool { mu.Lock(); defer mu.Unlock(); return areaText == "world" })
	scope.Post(areaRef.Undo)
	waitCond("the text view's undo", func() bool { return w.editorText(field("area")) == "Lines" })
}
