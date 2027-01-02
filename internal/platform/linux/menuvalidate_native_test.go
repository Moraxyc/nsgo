//go:build linux && !android

package linux

import (
	"fmt"
	"testing"
	"time"

	"github.com/ebitengine/purego"

	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/internal/driver"
)

// gActionGetEnabled reads the state of a menu item's action.
func gActionGetEnabled(action uintptr) int32 {
	var enabled func(uintptr) int32
	purego.RegisterLibFunc(&enabled, gioLib, "g_action_get_enabled")
	return enabled(action)
}

// barMenu returns the i-th menu of the window's bar, as GTK's popover.
func barMenu(w *window, i int) uintptr {
	item := gtkWidgetGetFirstChild(w.menuBar)
	for ; i > 0 && item != 0; i-- {
		item = gtkWidgetGetNextSibling(item)
	}
	for child := gtkWidgetGetFirstChild(item); child != 0; child = gtkWidgetGetNextSibling(child) {
		if gTypeIsA(child, gtkPopoverGetType()) != 0 {
			return child
		}
	}
	return 0
}

// TestMenuBarValidatesEditingRoles opens the bar's Edit menu over each kind of editor, over a view with key bindings and over nothing that edits, and checks which roles GTK's actions enable, that a chosen one reaches the editor the menu took the focus from, and that the editor has the focus again (#5656, #5484).
func TestMenuBarValidatesEditingRoles(t *testing.T) {
	if testing.Short() {
		t.Skip("opens a window")
	}
	const title = "nsgo-menu-validate"
	const (
		undo = iota
		redo
		cut
		copied
		paste
		pasteMatch
		del
		all
		ownUndo
		off
	)
	names := []string{"undo", "redo", "cut", "copy", "paste", "paste and match", "delete", "select all", "undo with OnSelect", "disabled copy"}
	var scope *core.Scope
	var field, area, readonly, masked, canvas core.Ref
	app := func(cx *core.Scope) core.Node {
		scope = cx
		own, undone, redone, bound := core.NewSignal(cx, 0), core.NewSignal(cx, 0), core.NewSignal(cx, 0), core.NewSignal(cx, false)
		bump := func(s *core.Signal[int]) func() { return func() { s.Update(func(n int) int { return n + 1 }) } }
		cx.SetApplicationMenu([]core.MenuItem{{Label: "File", Items: []core.MenuItem{{Label: "New"}}}, {Label: "Edit", Items: []core.MenuItem{
			{Role: core.MenuUndo}, {Role: core.MenuRedo}, {Separator: true}, {Role: core.MenuCut}, {Role: core.MenuCopy}, {Role: core.MenuPaste},
			{Role: core.MenuPasteAndMatchStyle}, {Role: core.MenuDelete}, {Role: core.MenuSelectAll},
			{Label: "Own", Items: []core.MenuItem{{Role: core.MenuUndo, OnSelect: bump(own)}, {Role: core.MenuCopy, Disabled: true}}},
		}}})
		cx.Effect(func() { cx.SetTitle(fmt.Sprintf("%s|%d|%d|%d", title, own.Get(), undone.Get(), redone.Get())) })
		size := core.Style{Width: core.Pt(180), Height: core.Pt(30)}
		return core.View{Children: []core.Node{
			core.Input{TestID: "field", Ref: &field, DefaultValue: "hello", Style: size},
			core.Input{TestID: "area", Ref: &area, DefaultValue: "hello", Multiline: true, Style: size},
			core.Input{TestID: "readonly", Ref: &readonly, DefaultValue: "locked", Readonly: true, Style: size},
			core.Input{TestID: "masked", Ref: &masked, DefaultValue: "secret", Masked: true, Style: size},
			core.View{Ref: &canvas, Style: size, Focusable: func() bool { return true }, OnFocus: func() { bound.Set(true) }},
			core.Show{When: bound.Get, Then: func(cx *core.Scope) core.Node {
				cx.OnKey("mod+z", bump(undone))
				cx.OnKey("mod+shift+z", bump(redone))
				return core.View{}
			}},
		}}
	}
	w := startTestWindow(t, app, Options{Title: title, Width: 240, Height: 220})
	waitForTitle(t, w, title+"|0|0|0")

	leaves := func() (out []*gtkMenuNode) {
		eachGTKMenuLeaf(w.menuTree[1:], func(n *gtkMenuNode) { out = append(out, n) })
		return out
	}
	open := func() { gtkPopoverPopup(barMenu(w, 1)) }
	// check opens the menu and compares the enabled roles with want.
	check := func(what string, want ...int) {
		t.Helper()
		w.onLoop(t, func() {
			// Again each time, as a Wayland compositor takes the clipboard back from a window without input.
			w.setClipboard("clip")
			open()
			enabled := map[int]bool{}
			for _, i := range want {
				enabled[i] = true
			}
			for i, n := range leaves() {
				if got := gActionGetEnabled(n.action) != 0; got != enabled[i] {
					t.Errorf("%s: %s enabled = %v, want %v", what, names[i], got, enabled[i])
				}
			}
		})
	}
	// choose activates an item of the open menu and closes it, as a click does.
	choose := func(i int) {
		w.onLoop(t, func() {
			gActionActivate(leaves()[i].action, 0)
			gtkPopoverPopdown(barMenu(w, 1))
		})
	}
	dismiss := func() { w.onLoop(t, func() { gtkPopoverPopdown(barMenu(w, 1)) }) }
	input := func(id string) *view {
		for _, v := range w.entries {
			if v.kind == driver.KindInput && v.viewProps().TestID == id {
				return v
			}
		}
		t.Fatalf("no field %s", id)
		return nil
	}

	check("nothing focused", ownUndo)
	choose(ownUndo)
	waitForTitle(t, w, title+"|1|0|0")

	focus := func(id string, start, end int32) *view {
		t.Helper()
		var v *view
		w.onLoop(t, func() {
			v = input(id)
			w.focusEntry(v)
		})
		waitForFocusOrSkip(t, w, id+" focused", func() bool { return w.focus == v })
		w.onLoop(t, func() {
			if v.buffer == 0 {
				gtkEditableSelectRegion(v.entry, start, end)
			}
		})
		return v
	}
	text := func(v *view, want string) {
		t.Helper()
		waitForFocusOrSkip(t, w, "the editor focused again after the menu", func() bool { return w.focus == v })
		w.onLoop(t, func() {
			if got := w.editorText(v); got != want {
				t.Errorf("text = %q, want %q", got, want)
			}
		})
	}

	for _, id := range []string{"field", "area"} {
		v := focus(id, 5, 5)
		check(id+" untouched", all, paste, pasteMatch)
		dismiss()
		text(v, "hello")
		w.onLoop(t, func() { gSignalEmitByName(editorWidget(v), cstr("insert-at-cursor"), cstr("!")) })
		// The menu left the caret at the end, with nothing selected.
		const edited = "hello!"
		check(id+" edited", undo, all, ownUndo, paste, pasteMatch)
		// Asking for the history changed nothing.
		w.onLoop(t, func() {
			if got := w.editorText(v); got != edited {
				t.Errorf("%s: validating left %q, want %q", id, got, edited)
			}
		})
		choose(undo)
		text(v, "hello")
		check(id+" undone", redo, all, paste, pasteMatch)
		choose(redo)
		text(v, edited)
		check(id+" redone", undo, all, ownUndo, paste, pasteMatch)
		choose(all)
		text(v, edited)
		check(id+" selected", undo, cut, copied, paste, pasteMatch, del, all, ownUndo)
		choose(del)
		text(v, "")
	}

	focus("readonly", 0, 3)
	check("readonly selected", copied, all)
	dismiss()
	focus("masked", 0, 3)
	check("masked selected", paste, pasteMatch, del, all)
	dismiss()

	// A binding of the focused view takes the roles that have no OnSelect.
	scope.Post(canvas.Focus)
	for deadline := time.Now().Add(5 * time.Second); ; time.Sleep(10 * time.Millisecond) {
		var ready bool
		w.onLoop(t, func() { ready = len(w.keys) == 2 && w.focus == nil })
		if ready {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("the view's key bindings did not come")
		}
	}
	check("bound view", undo, redo, ownUndo)
	choose(undo)
	waitForTitle(t, w, title+"|1|1|0")
	check("bound view again", undo, redo, ownUndo)
	choose(redo)
	waitForTitle(t, w, title+"|1|1|1")
	check("own item over a binding", undo, redo, ownUndo)
	choose(ownUndo)
	waitForTitle(t, w, title+"|2|1|1")
}

// TestPopupMenuValidatesEditingRoles shows a context menu of editing roles over a selected field, whose Copy alone is enabled in a read-only one, also while the window is inactive (#6936).
func TestPopupMenuValidatesEditingRoles(t *testing.T) {
	if testing.Short() {
		t.Skip("opens a window")
	}
	w := startTestWindow(t, func(cx *core.Scope) core.Node {
		return core.Input{DefaultValue: "locked", Readonly: true, Style: core.Style{Width: core.Pt(180), Height: core.Pt(30)}}
	}, Options{Title: "nsgo-popup-validate", Width: 240, Height: 120})
	entries := []driver.MenuEntry{{Role: driver.MenuCopy}, {Role: driver.MenuCut}, {Role: driver.MenuCut, ID: 7}}
	var input *view
	enabled := func(inactive bool) map[menuRef]bool {
		got := map[menuRef]bool{}
		w.onLoop(t, func() {
			if inactive {
				// The server moving the focus away leaves the input the window's focus widget.
				entryFocusLeaveCallback(input.entry, w.handle)
				if w.focus != nil {
					t.Error("the input kept the focus")
				}
			}
			w.popupMenu(entries, driver.Point{X: 10, Y: 10}, driver.Bounds{}, 3)
			for action, ref := range w.popupRefs {
				got[ref] = gActionGetEnabled(action) != 0
			}
			gtkPopoverPopdown(w.popover)
		})
		return got
	}
	copyRole, cutRole, ownCut := menuRef{role: driver.MenuCopy}, menuRef{role: driver.MenuCut}, menuRef{role: driver.MenuCut, id: 7}
	if got := enabled(false); got[copyRole] || got[cutRole] || !got[ownCut] {
		t.Errorf("with nothing focused: %v, want the item with an ID alone", got)
	}
	// The window may open before its first frame mounts the input.
	for deadline := time.Now().Add(10 * time.Second); input == nil; time.Sleep(10 * time.Millisecond) {
		if time.Now().After(deadline) {
			t.Fatal("the input was not mounted")
		}
		w.onLoop(t, func() {
			for _, v := range w.entries {
				input = v
			}
		})
	}
	w.onLoop(t, func() {
		w.focusEntry(input)
		gtkEditableSelectRegion(input.entry, 0, 3)
	})
	waitForFocusOrSkip(t, w, "the input focused", func() bool { return w.focus != nil })
	if got := enabled(false); !got[copyRole] || got[cutRole] || got[ownCut] {
		t.Errorf("over a read-only selection: %v, want Copy alone", got)
	}
	if got := enabled(true); !got[copyRole] || got[cutRole] || got[ownCut] {
		t.Errorf("over a read-only selection in an inactive window: %v, want Copy alone", got)
	}
	waitForFocusOrSkip(t, w, "the input focused again after the menu", func() bool { return w.focus != nil })
}

// TestMenuBarBlendsWithTheTitleBar paints the bar below a default title bar and finds the content's color across it with labels that read on it, whatever the appearance, and the theme's with TitleBarSystem (#5656).
func TestMenuBarBlendsWithTheTitleBar(t *testing.T) {
	if testing.Short() {
		t.Skip("opens a window")
	}
	dark, light := driver.RGB(0x1e2030), driver.RGB(0xf3e9d2)
	w := startTestWindow(t, func(cx *core.Scope) core.Node {
		cx.SetAppearance(core.AppearanceLight)
		cx.SetApplicationMenu([]core.MenuItem{{Label: "File", Items: []core.MenuItem{{Label: "New"}}}, {Label: "Edit", Items: []core.MenuItem{{Label: "Find"}}}})
		return core.View{Style: core.Style{Width: core.Pct(100), Height: core.Pct(100), Background: dark}}
	}, Options{Title: "nsgo-menubar-blend", Width: 320, Height: 160})
	// look counts the bar's pixels of bg, those far lighter and those far darker, and the rows wholly of bg at its right end.
	type look struct{ total, bg, light, dark int }
	read := func(bg driver.Color) (l look) {
		width, height := int(gtkWidgetGetWidth(w.menuBar)), int(gtkWidgetGetHeight(w.menuBar))
		if width <= 0 || height <= 0 {
			return l
		}
		if full := int(gtkWidgetGetWidth(w.box)); width != full {
			t.Errorf("the menu bar is %d wide in a window of %d", width, full)
		}
		paintable := gtkWidgetPaintableNew(w.menuBar)
		defer gObjectUnref(paintable)
		snap := gtkSnapshotNew()
		gdkPaintableSnapshot(paintable, snap, float64(width), float64(height))
		node := gtkSnapshotFreeToNode(snap)
		if node == 0 {
			return l
		}
		defer gskRenderNodeUnref(node)
		pixels, stride := renderNodePixels(t, node, width, height)
		luma := func(b, g, r byte) int { return (int(b)*7 + int(g)*72 + int(r)*21) / 100 }
		base := luma(byte(bg>>8), byte(bg>>16), byte(bg>>24))
		for y := range height {
			for x := range width {
				p := pixels[y*stride+x*4:]
				l.total++
				switch lum := luma(p[0], p[1], p[2]); {
				case p[0] == byte(bg>>8) && p[1] == byte(bg>>16) && p[2] == byte(bg>>24):
					l.bg++
				case lum > base+110:
					l.light++
				case lum < base-110:
					l.dark++
				}
			}
		}
		return l
	}
	wait := func(what string, bg driver.Color, ok func(look) bool) {
		t.Helper()
		for deadline := time.Now().Add(5 * time.Second); ; time.Sleep(20 * time.Millisecond) {
			var l look
			w.onLoop(t, func() { l = read(bg) })
			if l.total > 0 && ok(l) {
				return
			}
			if time.Now().After(deadline) {
				t.Fatalf("%s: %+v", what, l)
			}
		}
	}
	wait("dark content under a light appearance", dark, func(l look) bool { return l.bg > l.total*8/10 && l.light > 15 && l.dark == 0 })
	w.onLoop(t, func() {
		w.windowCommand(&driver.WindowCommand{Action: driver.WindowSetBackground, Color: light})
	})
	wait("light content", light, func(l look) bool { return l.bg > l.total*8/10 && l.dark > 15 })
	w.onLoop(t, func() {
		w.windowCommand(&driver.WindowCommand{Action: driver.WindowSetTitleBar, TitleBar: driver.TitleBarSystem})
	})
	wait("the system's title bar", light, func(l look) bool { return l.bg == 0 })
}

// TestEditMenuRoutesToFocusedControlBindings verifies that opening the GTK Edit
// menu while a non-input focusable view (such as a canvas or custom editor)
// holds focus neither blurs it nor drops its OnFocus/OnBlur-scoped bindings,
// enables Undo/Redo/Cut/Copy/Paste/Select All, and invokes each key binding (#5484).
func TestEditMenuRoutesToFocusedControlBindings(t *testing.T) {
	if testing.Short() {
		t.Skip("opens a window")
	}
	const title = "nsgo-edit-menu-bindings"
	var (
		scope  *core.Scope
		canvas core.Ref
		blurs  *core.Signal[int]
	)
	app := func(cx *core.Scope) core.Node {
		scope = cx
		bound := core.NewSignal(cx, false)
		blurs = core.NewSignal(cx, 0)
		counts := make([]*core.Signal[int], 6)
		for i := range counts {
			counts[i] = core.NewSignal(cx, 0)
		}
		bump := func(s *core.Signal[int]) func() {
			return func() { s.Update(func(n int) int { return n + 1 }) }
		}
		cx.SetApplicationMenu([]core.MenuItem{{Label: "Edit", Items: []core.MenuItem{
			{Role: core.MenuUndo},
			{Role: core.MenuRedo},
			{Role: core.MenuCut},
			{Role: core.MenuCopy},
			{Role: core.MenuPaste},
			{Role: core.MenuSelectAll},
		}}})
		cx.Effect(func() {
			cx.SetTitle(fmt.Sprintf("%s|%d,%d,%d,%d,%d,%d|b=%d",
				title, counts[0].Get(), counts[1].Get(), counts[2].Get(), counts[3].Get(), counts[4].Get(), counts[5].Get(), blurs.Get()))
		})
		return core.View{Children: []core.Node{
			core.View{
				Ref:       &canvas,
				TestID:    "canvas",
				Style:     core.Style{Width: core.Pt(180), Height: core.Pt(40)},
				Focusable: func() bool { return true },
				OnFocus:   func() { bound.Set(true) },
				OnBlur: func() {
					bound.Set(false)
					blurs.Update(func(n int) int { return n + 1 })
				},
			},
			core.Show{When: bound.Get, Then: func(cx *core.Scope) core.Node {
				cx.OnKey("mod+z", bump(counts[0]))
				cx.OnKey("mod+shift+z", bump(counts[1]))
				cx.OnKey("mod+x", bump(counts[2]))
				cx.OnKey("mod+c", bump(counts[3]))
				cx.OnKey("mod+v", bump(counts[4]))
				cx.OnKey("mod+a", bump(counts[5]))
				return core.View{}
			}},
		}}
	}
	w := startTestWindow(t, app, Options{Title: title, Width: 240, Height: 140})
	waitForTitle(t, w, title+"|0,0,0,0,0,0|b=0")

	leaves := func() (out []*gtkMenuNode) {
		eachGTKMenuLeaf(w.menuTree, func(n *gtkMenuNode) { out = append(out, n) })
		return out
	}

	// Focus canvas and wait until all 6 bindings mount.
	scope.Post(canvas.Focus)
	for deadline := time.Now().Add(5 * time.Second); ; time.Sleep(10 * time.Millisecond) {
		var ready bool
		w.onLoop(t, func() { ready = len(w.keys) == 6 && w.controlFocus != nil && w.focus == nil })
		if ready {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("canvas focus and key bindings did not mount")
		}
	}

	roleNames := []string{"undo", "redo", "cut", "copy", "paste", "select all"}
	wantCounts := [6]int{}
	for i, name := range roleNames {
		w.onLoop(t, func() {
			gtkPopoverPopup(barMenu(w, 0))
			items := leaves()
			if len(items) != 6 {
				t.Fatalf("Edit menu leaf count = %d, want 6", len(items))
			}
			for j, n := range items {
				if gActionGetEnabled(n.action) == 0 {
					t.Errorf("before %s: %s disabled, want enabled", name, roleNames[j])
				}
			}
			if w.controlFocus == nil {
				t.Errorf("opening Edit menu before %s cleared controlFocus", name)
			}
			gActionActivate(items[i].action, 0)
			gtkPopoverPopdown(barMenu(w, 0))
		})
		wantCounts[i]++
		wantTitle := fmt.Sprintf("%s|%d,%d,%d,%d,%d,%d|b=0",
			title, wantCounts[0], wantCounts[1], wantCounts[2], wantCounts[3], wantCounts[4], wantCounts[5])
		waitForTitle(t, w, wantTitle)
	}

	// Blurring the canvas unmounts its bindings and disables all 6 Edit menu items.
	scope.Post(canvas.Blur)
	waitForTitle(t, w, title+"|1,1,1,1,1,1|b=1")
	for deadline := time.Now().Add(5 * time.Second); ; time.Sleep(10 * time.Millisecond) {
		var done bool
		w.onLoop(t, func() { done = len(w.keys) == 0 && w.controlFocus == nil })
		if done {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("canvas blur did not unmount key bindings")
		}
	}
	w.onLoop(t, func() {
		gtkPopoverPopup(barMenu(w, 0))
		for j, n := range leaves() {
			if gActionGetEnabled(n.action) != 0 {
				t.Errorf("after blur: %s enabled, want disabled", roleNames[j])
			}
		}
		gtkPopoverPopdown(barMenu(w, 0))
	})
}
