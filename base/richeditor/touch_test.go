package richeditor_test

import (
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/nsgo-dev/nsgo/base/richeditor"
	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/nsgotest"
)

// phone is os's phone. A target keeps its own OS and idiom, and a desktop has no touch selection, handles or edit menu to test.
func phone(t *testing.T, os core.OS) nsgotest.Option {
	t.Helper()
	richeditor.NeedsPhone(t)
	return nsgotest.Environment(core.Environment{OS: os, Idiom: core.IdiomPhone})
}

func contentPoint(t *testing.T, app *nsgotest.App, s *richeditor.Session, pos int) core.Point {
	t.Helper()
	r, ok := richeditor.PageCoordsIn(app, s, pos, 1)
	if !ok {
		t.Fatalf("no page coords for pos %d", pos)
	}
	content := app.Find("id:rich-editor-content")
	origin := pageOrigin(content)
	return core.Point{
		X: core.Points(r.X) - origin.X,
		Y: core.Points(r.Y+r.Height/2) - origin.Y,
	}
}

func pageOrigin(v *nsgotest.View) core.Point {
	var p core.Point
	for cur := v; cur != nil; cur = cur.Parent {
		p.X += cur.Frame.Origin.X
		p.Y += cur.Frame.Origin.Y
		if cur.Parent != nil {
			p.X -= cur.Parent.Offset.X
			p.Y -= cur.Parent.Offset.Y
		}
	}
	return p
}

func TestTouchTapCaretAndEditMenuToggle(t *testing.T) {
	s := session(t, "hello world\n")
	app := nsgotest.Start(t, view(s), phone(t, core.OSIOS))
	app.Settle()

	// First tap places the caret without handles or edit menu.
	pt := contentPoint(t, app, s, 3)
	app.PressAt("id:rich-editor-content", pt)
	if !s.State().Selection.Empty() || s.State().Selection.Head() != 3 {
		t.Fatalf("selection %+v, want caret at 3", s.State().Selection)
	}
	if app.Exists("id:rich-editor-selection-handle-start") || app.Exists("id:rich-editor-selection-handle-end") {
		t.Fatal("handles showed on caret tap")
	}
	if app.EditMenu != nil {
		t.Fatalf("edit menu opened on first tap: %+v", app.EditMenu)
	}

	// Tap again at the same caret past the double-tap window: opens caret edit menu.
	app.Advance(400 * time.Millisecond)
	app.PressAt("id:rich-editor-content", pt)
	if app.EditMenu == nil {
		t.Fatal("tapping the caret did not open the edit menu")
	}
	// Clipboard is empty so Paste is omitted on iOS; Cut/Copy omitted without selection.
	if got := app.EditMenuItems(); !slices.Equal(got, []string{"Select All"}) {
		t.Fatalf("caret edit menu items = %v, want [Select All]", got)
	}
	app.Clipboard = "inserted"
	if got := app.EditMenuItems(); !slices.Equal(got, []string{"Paste", "Select All"}) {
		t.Fatalf("caret edit menu items with clipboard = %v, want [Paste Select All]", got)
	}

	// Tapping the caret again closes the edit menu.
	app.Advance(400 * time.Millisecond)
	app.PressAt("id:rich-editor-content", pt)
	if app.EditMenu != nil {
		t.Fatalf("second caret tap did not close edit menu: %+v", app.EditMenu)
	}

	// Tapping > 24pt away within 300ms is NOT a double tap: it moves the caret.
	far := contentPoint(t, app, s, 10)
	app.PressAt("id:rich-editor-content", far)
	if !s.State().Selection.Empty() {
		t.Fatalf("far tap within 300ms selected %q instead of moving caret", selected(s))
	}
}

func TestTouchDoubleAndTripleTapSelectWithHandlesAndMenu(t *testing.T) {
	for _, tc := range []struct {
		name      string
		os        core.OS
		selectAll string
	}{
		{"iOS", core.OSIOS, "Select All"},
		{"Android", core.OSAndroid, "Select all"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			richeditor.NeedsOS(t, tc.os)
			s := session(t, "quick brown fox\n\nsecond paragraph\n")
			app := nsgotest.Start(t, view(s), phone(t, tc.os))
			app.Clipboard = "clip"
			app.Settle()

			// Double-tap "brown" (positions 7..12).
			brownPt := contentPoint(t, app, s, 9)
			app.PressAt("id:rich-editor-content", brownPt)
			app.PressAt("id:rich-editor-content", brownPt)

			if got := selected(s); got != "brown" {
				t.Fatalf("double tap selected %q, want brown", got)
			}
			startHandle := app.Find("id:rich-editor-selection-handle-start")
			endHandle := app.Find("id:rich-editor-selection-handle-end")
			if startHandle.Frame.Origin.X >= endHandle.Frame.Origin.X {
				t.Fatalf("start handle %+v not left of end handle %+v", startHandle.Frame, endHandle.Frame)
			}
			if app.EditMenu == nil {
				t.Fatal("double tap did not open edit menu")
			}
			wantItems := []string{"Cut", "Copy", "Paste", tc.selectAll}
			if got := app.EditMenuItems(); !slices.Equal(got, wantItems) {
				t.Fatalf("edit menu items = %v, want %v", got, wantItems)
			}
			// Edit menu bounds must clear the handles' knobs above and below the selection.
			selRect, ok := richeditor.PageCoordsIn(app, s, 7, 1)
			if !ok {
				t.Fatal("no page coords")
			}
			if float64(app.EditMenu.Bounds.Origin.Y) > selRect.Y-15 {
				t.Fatalf("edit menu top %v does not clear start handle above line %v", app.EditMenu.Bounds.Origin.Y, selRect.Y)
			}

			// Triple-tap selects the entire first paragraph.
			app.PressAt("id:rich-editor-content", brownPt)
			if got := selected(s); got != "quick brown fox" {
				t.Fatalf("triple tap selected %q, want %q", got, "quick brown fox")
			}
			if app.EditMenu == nil {
				t.Fatal("triple tap did not open edit menu")
			}
		})
	}
}

func TestTouchLongPressWordBlankAndSweep(t *testing.T) {
	s := session(t, "quick brown fox\n")
	app := nsgotest.Start(t, view(s), phone(t, core.OSIOS))
	app.Settle()

	// Long press on "brown" selects it, shows handles, and opens menu on lift.
	brownPt := contentPoint(t, app, s, 9)
	app.LongPressAt("id:rich-editor-content", brownPt)
	if got := selected(s); got != "brown" {
		t.Fatalf("long press selected %q, want brown", got)
	}
	app.Find("id:rich-editor-selection-handle-start")
	app.Find("id:rich-editor-selection-handle-end")
	if app.EditMenu == nil {
		t.Fatal("long press did not open edit menu on lift")
	}

	// Long press on blank space far right of the line places caret with no handles.
	blankPt := core.Point{X: 300, Y: brownPt.Y}
	app.LongPressAt("id:rich-editor-content", blankPt)
	if !s.State().Selection.Empty() {
		t.Fatalf("long press on blank space selected %q, want caret", selected(s))
	}
	if app.Exists("id:rich-editor-selection-handle-start") {
		t.Fatal("handles showed on blank-space long press")
	}
	if app.EditMenu == nil {
		t.Fatal("blank-space long press did not open caret edit menu")
	}

	// Long-press and sweep forward from "brown" into "fox" selects whole words "brown fox".
	foxPt := contentPoint(t, app, s, 14)
	f := app.Touch("id:rich-editor-content", brownPt)
	f.Hold(500 * time.Millisecond)
	if got := selected(s); got != "brown" {
		t.Fatalf("hold selected %q, want brown", got)
	}
	// Menu waits until finger lifts.
	if app.EditMenu != nil {
		t.Fatal("edit menu opened before finger lifted")
	}
	f.Move(foxPt)
	if got := selected(s); got != "brown fox" {
		t.Fatalf("forward sweep selected %q, want %q", got, "brown fox")
	}
	// Sweep backward past "brown" into "quick" selects "quick brown".
	quickPt := contentPoint(t, app, s, 3)
	f.Move(quickPt)
	if got := selected(s); got != "quick brown" {
		t.Fatalf("backward sweep selected %q, want %q", got, "quick brown")
	}
	if app.EditMenu != nil {
		t.Fatal("edit menu showed during sweep")
	}
	f.Lift()
	if app.EditMenu == nil {
		t.Fatal("edit menu did not open after sweep lifted")
	}
}

func TestTouchDragHandlesAcrossBlocksAndCrossing(t *testing.T) {
	s := session(t, "alpha beta gamma\n\ndelta epsilon\n")
	app := nsgotest.Start(t, view(s), phone(t, core.OSAndroid))
	app.Settle()

	// Select "beta" via long press.
	betaPt := contentPoint(t, app, s, 9)
	app.LongPressAt("id:rich-editor-content", betaPt)
	if got := selected(s); got != "beta" {
		t.Fatalf("initial selection %q, want beta", got)
	}

	// Drag end handle right into "gamma".
	endPos, _ := richeditor.PageCoordsIn(app, s, s.State().Selection.To(), 1)
	gammaPos, _ := richeditor.PageCoordsIn(app, s, 17, 1) // end of "gamma"
	dx := core.Points(gammaPos.X - endPos.X)
	app.Drag("id:rich-editor-selection-handle-end", core.Point{X: dx, Y: 0})
	if got := selected(s); got != "beta gamma" {
		t.Fatalf("after dragging end handle right: %q, want %q", got, "beta gamma")
	}
	if app.EditMenu == nil {
		t.Fatal("edit menu did not reopen after handle drag")
	}

	// Drag start handle left to the start of "alpha".
	startPos, _ := richeditor.PageCoordsIn(app, s, s.State().Selection.From(), 1)
	alphaPos, _ := richeditor.PageCoordsIn(app, s, 1, 1)
	app.Drag("id:rich-editor-selection-handle-start", core.Point{X: core.Points(alphaPos.X - startPos.X), Y: 0})
	if got := selected(s); got != "alpha beta gamma" {
		t.Fatalf("after dragging start handle left: %q, want %q", got, "alpha beta gamma")
	}

	// Drag end handle down into the second paragraph ("delta epsilon").
	endPos, _ = richeditor.PageCoordsIn(app, s, s.State().Selection.To(), 1)
	deltaEnd, _ := richeditor.PageCoordsIn(app, s, 24, 1) // inside second paragraph after "delta"
	app.Drag("id:rich-editor-selection-handle-end", core.Point{X: core.Points(deltaEnd.X - endPos.X), Y: core.Points(deltaEnd.Y - endPos.Y)})
	got := selected(s)
	if !strings.HasPrefix(got, "alpha beta gamma\n") || !strings.Contains(got, "delta") {
		t.Fatalf("cross-block handle drag selected %q", got)
	}

	// Cross handles: drag start handle past the end handle into "epsilon".
	startPos, _ = richeditor.PageCoordsIn(app, s, s.State().Selection.From(), 1)
	endDoc := s.State().Doc.Content.Size - 1
	epsEnd, _ := richeditor.PageCoordsIn(app, s, endDoc, 1)
	app.Drag("id:rich-editor-selection-handle-start", core.Point{X: core.Points(epsEnd.X - startPos.X), Y: core.Points(epsEnd.Y - startPos.Y)})
	if s.State().Selection.Empty() {
		t.Fatal("crossing handles collapsed selection to empty")
	}
	if !strings.Contains(selected(s), "epsilon") {
		t.Fatalf("crossed handle drag selected %q, want range reaching epsilon", selected(s))
	}
}

func TestTouchDragHandleAcrossInlineLeaf(t *testing.T) {
	s := session(t, "hi there\n")
	if !s.RunNamed("insertMention", richeditor.Attrs{"id": "1", "label": "Alice"}) {
		t.Fatal("insertMention")
	}
	// Document is now: [mention(@Alice)] " hi there"
	app := nsgotest.Start(t, view(s, func(v *richeditor.View) {
		v.NodeViews = map[string]richeditor.NodeView{
			"mention": func(cx *core.Scope, p richeditor.NodeProps) core.Node {
				return core.View{TestID: "mention", Style: core.Style{Width: core.Pt(40), Height: core.Pt(16)},
					Children: []core.Node{core.Text{ContentFunc: func() string { return p.Node().AttrStr("label") }}}}
			},
		}
	}), phone(t, core.OSIOS))
	app.Settle()

	// Long press "hi" (after the mention + space: pos 3..5).
	hiPt := contentPoint(t, app, s, 4)
	app.LongPressAt("id:rich-editor-content", hiPt)
	if got := selected(s); got != "hi" {
		t.Fatalf("long press selected %q, want hi", got)
	}

	// Drag start handle left across the mention inline leaf to pos 1 (start of paragraph).
	startPos, _ := richeditor.PageCoordsIn(app, s, s.State().Selection.From(), 1)
	paraStart, _ := richeditor.PageCoordsIn(app, s, 1, 1)
	app.Drag("id:rich-editor-selection-handle-start", core.Point{X: core.Points(paraStart.X - startPos.X), Y: 0})
	if s.State().Selection.From() != 1 {
		t.Fatalf("selection from = %d, want 1 (covering inline leaf)", s.State().Selection.From())
	}
	if copyText, _ := s.Copy(); !strings.Contains(copyText, "@Alice") || !strings.Contains(copyText, "hi") {
		t.Fatalf("copied text across inline leaf = %q, want @Alice and hi", copyText)
	}

	// Long press directly on the inline leaf view selects it as NodeSelection and opens edit menu.
	app.LongPress("id:mention")
	ns, ok := s.State().Selection.(*richeditor.NodeSelection)
	if !ok || ns.Node.Type.Name != "mention" {
		t.Fatalf("long press on inline leaf selected %T (%+v), want NodeSelection(mention)", s.State().Selection, s.State().Selection)
	}
	if app.EditMenu == nil {
		t.Fatal("long press on inline leaf did not open edit menu")
	}
}

func TestTouchEditMenuActionsAndReadOnly(t *testing.T) {
	s := session(t, "one two three\n")
	app := nsgotest.Start(t, view(s), phone(t, core.OSIOS))
	app.Settle()

	// Select "two" via double tap.
	twoPt := contentPoint(t, app, s, 6)
	app.PressAt("id:rich-editor-content", twoPt)
	app.PressAt("id:rich-editor-content", twoPt)
	if got := selected(s); got != "two" {
		t.Fatalf("selected %q, want two", got)
	}

	// Copy puts "two" in clipboard without changing document.
	app.ChooseEditAction(core.EditCopy)
	if app.Clipboard != "two" || s.Text() != "one two three" {
		t.Fatalf("after Copy: clipboard=%q text=%q", app.Clipboard, s.Text())
	}

	// Tapping inside the touch selection reopens the edit menu.
	app.Advance(400 * time.Millisecond)
	app.PressAt("id:rich-editor-content", twoPt)
	if app.EditMenu == nil {
		t.Fatal("tapping inside touch selection did not reopen edit menu")
	}
	if got := app.EditMenuItems(); !slices.Equal(got, []string{"Cut", "Copy", "Paste", "Select All"}) {
		t.Fatalf("menu items = %v", got)
	}

	// Cut removes "two", puts it in clipboard, drops handles and is one undo step.
	app.ChooseEditAction(core.EditCut)
	if app.Clipboard != "two" || s.Text() != "one  three" {
		t.Fatalf("after Cut: clipboard=%q text=%q", app.Clipboard, s.Text())
	}
	if app.Exists("id:rich-editor-selection-handle-start") {
		t.Fatal("handles stayed after Cut")
	}
	if !richeditor.OnApp(app, func() bool { return s.Run(richeditor.Undo) }) || s.Text() != "one two three" {
		t.Fatalf("undo after Cut left %q", s.Text())
	}

	// Select All via edit menu selects whole document, keeps handles, and omits Select All.
	app.LongPressAt("id:rich-editor-content", twoPt)
	app.ChooseEditAction(core.EditSelectAll)
	if got := selected(s); got != "one two three" {
		t.Fatalf("after Select All: selected %q", got)
	}
	app.Find("id:rich-editor-selection-handle-start")
	app.Find("id:rich-editor-selection-handle-end")
	if app.EditMenu == nil {
		t.Fatal("edit menu did not reopen after Select All")
	}
	if got := app.EditMenuItems(); !slices.Equal(got, []string{"Cut", "Copy", "Paste"}) {
		t.Fatalf("items after Select All = %v, want [Cut Copy Paste]", got)
	}

	// Paste via edit menu replaces the whole selection and is undoable.
	app.Clipboard = "replaced"
	app.ChooseEditAction(core.EditPaste)
	if got := s.Text(); got != "replaced" {
		t.Fatalf("after Paste: text=%q, want replaced", got)
	}
	if app.Exists("id:rich-editor-selection-handle-start") {
		t.Fatal("handles stayed after Paste")
	}

	// Read-only editor: offers Copy and Select All, never Cut or Paste.
	app.Clipboard = "something"
	app.Post(func() {
		s.SetEditable(false)
		s.Dispatch(s.State().Tr().SetSelection(richeditor.TextSelectionAt(s.State().Doc, 1, 1)))
	})
	app.Settle()
	app.LongPressAt("id:rich-editor-content", contentPoint(t, app, s, 3))
	if app.EditMenu == nil {
		t.Fatal("read-only long press did not open edit menu")
	}
	if app.EditMenu.Actions&(core.EditCut|core.EditPaste) != 0 {
		t.Fatalf("read-only edit menu offered Cut/Paste: %d", app.EditMenu.Actions)
	}
	if app.EditMenu.Actions&core.EditCopy == 0 {
		t.Fatalf("read-only edit menu omitted Copy: %d", app.EditMenu.Actions)
	}
}

func TestTouchEditMenuFollowsEditableChanges(t *testing.T) {
	s := session(t, "one two three\n")
	app := nsgotest.Start(t, view(s), phone(t, core.OSIOS))
	app.Settle()
	app.LongPressAt("id:rich-editor-content", contentPoint(t, app, s, 6))
	for _, editable := range []bool{false, true, false} {
		app.Post(func() { s.SetEditable(editable) })
		app.Settle()
		if app.EditMenu == nil {
			t.Fatal("changing editability dismissed the selection menu")
		}
		want := core.EditCopy | core.EditSelectAll
		if editable {
			want |= core.EditCut | core.EditPaste
		}
		if got := app.EditMenu.Actions; got != want {
			t.Fatalf("editable %t: menu offers %d, want %d", editable, got, want)
		}
		if got := selected(s); got != "two" {
			t.Fatalf("editability change lost selection: %q", got)
		}
	}
}

func TestTouchSelectionDropsOnEditProgrammaticMoveAndBlur(t *testing.T) {
	s := session(t, "hello world\n")
	var ref richeditor.Ref
	app := nsgotest.Start(t, view(s, func(v *richeditor.View) { v.Ref = &ref }), phone(t, core.OSIOS))
	app.Settle()

	pt := contentPoint(t, app, s, 3)
	app.LongPressAt("id:rich-editor-content", pt)
	app.Find("id:rich-editor-selection-handle-start")
	if app.EditMenu == nil {
		t.Fatal("expected edit menu")
	}

	// Programmatic selection move drops touch handles and closes menu.
	app.Post(func() {
		s.Dispatch(s.State().Tr().SetSelection(richeditor.TextSelectionAt(s.State().Doc, 8, 8)))
	})
	app.Settle()
	if app.Exists("id:rich-editor-selection-handle-start") {
		t.Fatal("handles stayed after programmatic selection move")
	}
	if app.EditMenu != nil {
		t.Fatal("edit menu stayed after programmatic selection move")
	}

	// Re-select and blur: handles hide and menu closes.
	app.LongPressAt("id:rich-editor-content", pt)
	app.Find("id:rich-editor-selection-handle-start")
	app.Post(func() { ref.Blur() })
	app.Settle()
	if app.Exists("id:rich-editor-selection-handle-start") {
		t.Fatal("handles stayed after blur")
	}
	if app.EditMenu != nil {
		t.Fatal("edit menu stayed after blur")
	}
}

func TestDesktopDoesNotOpenTouchHandlesOrEditMenu(t *testing.T) {
	s := session(t, "one two three\n")
	app := nsgotest.Start(t, view(s), desktop())
	app.Settle()
	app.Press("id:rich-editor-content >> text:one two three")
	app.Press("id:rich-editor-content >> text:one two three")
	if app.Exists("id:rich-editor-selection-handle-start") || app.EditMenu != nil {
		t.Fatalf("desktop double-click showed touch handles or edit menu: %+v", app.EditMenu)
	}
}

func TestTouchTapInsideEditorKeepsFocusWithoutBlur(t *testing.T) {
	richeditor.NeedsPhone(t)
	s := session(t, "hello world\n")
	focuses, blurs := 0, 0
	app := nsgotest.Start(t, view(s, func(v *richeditor.View) {
		v.OnFocus = func() { focuses++ }
		v.OnBlur = func() { blurs++ }
	}), nsgotest.Environment(core.Environment{OS: core.OSIOS, Idiom: core.IdiomTablet}))
	app.Clipboard = "paste-me"
	app.Settle()

	if taps := app.Find("id:rich-editor-scroll").Scroll.Behavior.KeyboardShouldPersistTaps; taps != core.KeyboardTapsAlways {
		t.Fatalf("rich-editor-scroll KeyboardShouldPersistTaps = %v, want KeyboardTapsAlways", taps)
	}

	// First tap focuses the editor and places the caret.
	pt1 := contentPoint(t, app, s, 3)
	app.PressAt("id:rich-editor-content", pt1)
	if !app.Find("role:textbox").Focused || focuses != 1 || blurs != 0 {
		t.Fatalf("after first tap: focused=%v focuses=%d blurs=%d", app.Find("role:textbox").Focused, focuses, blurs)
	}

	// Tapping elsewhere to move the caret must not blur/re-focus the software keyboard.
	pt2 := contentPoint(t, app, s, 9)
	app.Advance(400 * time.Millisecond)
	app.PressAt("id:rich-editor-content", pt2)
	if !app.Find("role:textbox").Focused || focuses != 1 || blurs != 0 {
		t.Fatalf("after caret-move tap: focused=%v focuses=%d blurs=%d", app.Find("role:textbox").Focused, focuses, blurs)
	}
	if !s.State().Selection.Empty() || s.State().Selection.Head() != 9 {
		t.Fatalf("caret = %+v, want 9", s.State().Selection)
	}

	// Tapping the caret again opens the edit menu without dropping focus.
	app.Advance(400 * time.Millisecond)
	app.PressAt("id:rich-editor-content", pt2)
	if !app.Find("role:textbox").Focused || focuses != 1 || blurs != 0 {
		t.Fatalf("after edit-menu tap: focused=%v focuses=%d blurs=%d", app.Find("role:textbox").Focused, focuses, blurs)
	}
	if app.EditMenu == nil {
		t.Fatal("tapping caret on iPad did not open edit menu")
	}
	if got := app.EditMenuItems(); !slices.Contains(got, "Paste") {
		t.Fatalf("edit menu items = %v, want Paste", got)
	}
}

// A long press brings up the keyboard, which arrives after the menu opened on lift: the menu stays and follows the text that the keyboard moved.
func TestTouchEditMenuFollowsTheKeyboard(t *testing.T) {
	s := session(t, "alpha\n")
	env := core.Environment{OS: core.OSAndroid, Idiom: core.IdiomPhone}
	richeditor.NeedsPhone(t)
	editor := view(s)
	app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
		return core.View{Children: []core.Node{
			core.View{StyleFunc: func() core.Style { return core.Style{Height: core.Pt(300 - cx.Env().KeyboardHeight())} }},
			editor(cx)}}
	}, nsgotest.Environment(env))
	app.Settle()
	app.LongPressAt("id:rich-editor-content", contentPoint(t, app, s, 2))
	if app.EditMenu == nil {
		t.Fatal("no edit menu after a long press")
	}
	before, at := app.EditMenu.Bounds, app.Find("id:rich-editor-content").Bounds()
	env.KeyboardHeight = 120
	app.SetEnvironment(env)
	app.Settle()
	if app.EditMenu == nil {
		t.Fatal("the keyboard closed the edit menu")
	}
	moved := app.Find("id:rich-editor-content").Bounds().Origin.Y - at.Origin.Y
	if got := app.EditMenu.Bounds.Origin.Y - before.Origin.Y; moved == 0 || got != moved {
		t.Fatalf("the text moved by %v and the menu by %v", moved, got)
	}
	env.KeyboardHeight = 0
	app.SetEnvironment(env)
	app.Settle()
	if app.EditMenu != nil {
		t.Fatal("the menu stayed as the keyboard left")
	}
}

// Making the text read-only drops its keyboard, which leaves after the menu took the new state: the menu stays with what read-only text offers and follows the text.
func TestTouchEditMenuStaysAsReadOnlyDropsTheKeyboard(t *testing.T) {
	s := session(t, "alpha beta\n")
	env := core.Environment{OS: core.OSIOS, Idiom: core.IdiomPhone, KeyboardHeight: 120}
	richeditor.NeedsPhone(t)
	editor := view(s)
	app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
		return core.View{Children: []core.Node{
			core.View{StyleFunc: func() core.Style { return core.Style{Height: core.Pt(300 - cx.Env().KeyboardHeight())} }},
			editor(cx)}}
	}, nsgotest.Environment(env))
	app.Settle()
	app.LongPressAt("id:rich-editor-content", contentPoint(t, app, s, 2))
	if app.EditMenu == nil {
		t.Fatal("no edit menu after a long press")
	}
	before, at := app.EditMenu.Bounds, app.Find("id:rich-editor-content").Bounds()
	app.Post(func() { s.SetEditable(false) })
	app.Settle()
	env.KeyboardHeight = 0
	app.SetEnvironment(env)
	app.Settle()
	if app.EditMenu == nil {
		t.Fatal("the keyboard leaving a read-only text closed the edit menu")
	}
	if got, want := app.EditMenu.Actions, core.EditCopy|core.EditSelectAll; got != want {
		t.Fatalf("the menu offers %d, want %d", got, want)
	}
	moved := app.Find("id:rich-editor-content").Bounds().Origin.Y - at.Origin.Y
	if got := app.EditMenu.Bounds.Origin.Y - before.Origin.Y; moved == 0 || got != moved {
		t.Fatalf("the text moved by %v and the menu by %v", moved, got)
	}
}

func TestTouchLongPressKeepsItsWordWhileTheContentMovesUnderIt(t *testing.T) {
	s := session(t, "alpha\n\nbravo\n\ncharlie\n\ndelta\n\necho\n\nfoxtrot\n")
	var page core.Ref
	editor := view(s)
	app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
		// The page around the editor scrolls, as when a keyboard the press brings up moves it.
		return core.Scroll{Ref: &page, Style: core.Style{Height: core.Pt(320)}, Children: []core.Node{
			editor(cx), core.View{Style: core.Style{Height: core.Pt(400)}}}}
	}, phone(t, core.OSAndroid))
	app.Settle()

	at := contentPoint(t, app, s, 9)
	finger := app.Touch("id:rich-editor-content", at)
	finger.Hold(500 * time.Millisecond)
	if got := selected(s); got != "bravo" {
		t.Fatalf("hold selected %q, want bravo", got)
	}
	app.Post(func() { page.ScrollTo(core.Point{Y: 60}, false) })
	app.Settle()
	// The finger stays where it pressed: its small moves sweep nothing.
	finger.Move(core.Point{X: at.X + 2, Y: at.Y + 1})
	if got := selected(s); got != "bravo" {
		t.Fatalf("content moving under a still finger selected %q, want bravo", got)
	}
	finger.Lift()
	if got := selected(s); got != "bravo" {
		t.Fatalf("lift selected %q, want bravo", got)
	}
}

// confinedApp runs check on each phone with an editor in a confined view, which a Focus of the app's without the user's input does not reach. A phone target shows one app a test, so each check is a test of its own.
func confinedApp(t *testing.T, check func(t *testing.T, app *nsgotest.App, s *richeditor.Session)) {
	for name, os := range map[string]core.OS{"iOS": core.OSIOS, "Android": core.OSAndroid} {
		t.Run(name, func(t *testing.T) {
			richeditor.NeedsOS(t, os)
			s := session(t, "quick brown fox\n")
			var ref richeditor.Ref
			app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
				return core.View{Style: core.Style{Width: core.Pt(500), Height: core.Pt(300)}, Children: []core.Node{
					core.Func(func(cx *core.Scope) core.Node {
						cx.Confine()
						return richeditor.View{Editor: s, Ref: &ref, TestID: "rich", Label: "Doc",
							Style: core.Style{Width: core.Pt(500), Height: core.Pt(300)}}
					}),
				}}
			}, phone(t, os))
			app.Settle()
			app.Post(func() { ref.Focus() })
			app.Settle()
			if app.Find("role:textbox").Focused {
				t.Fatal("programmatic Focus focused a confined editor without user activation")
			}
			check(t, app, s)
		})
	}
}

func TestTouchConfinedEditorFocusesOnTap(t *testing.T) {
	confinedApp(t, func(t *testing.T, app *nsgotest.App, s *richeditor.Session) {
		app.PressAt("id:rich-editor-content", contentPoint(t, app, s, 9))
		if !app.Find("role:textbox").Focused {
			t.Fatal("first tap did not focus confined editor")
		}
		if !s.State().Selection.Empty() || s.State().Selection.Head() != 9 {
			t.Fatalf("selection %+v, want caret at 9", s.State().Selection)
		}
	})
}

func TestTouchConfinedEditorFocusesOnLongPress(t *testing.T) {
	confinedApp(t, func(t *testing.T, app *nsgotest.App, s *richeditor.Session) {
		app.LongPressAt("id:rich-editor-content", contentPoint(t, app, s, 9))
		if !app.Find("role:textbox").Focused {
			t.Fatal("first long press did not focus confined editor")
		}
		if got := selected(s); got != "brown" {
			t.Fatalf("long press selected %q, want brown", got)
		}
		if app.EditMenu == nil {
			t.Fatal("long press did not open edit menu")
		}
	})
}

func TestTouchConfinedEditorFocusesOnLongPressOfBlankSpace(t *testing.T) {
	confinedApp(t, func(t *testing.T, app *nsgotest.App, s *richeditor.Session) {
		app.LongPressAt("id:rich-editor-content", core.Point{X: 300, Y: contentPoint(t, app, s, 9).Y})
		if !app.Find("role:textbox").Focused {
			t.Fatal("blank-space long press did not focus confined editor")
		}
		if !s.State().Selection.Empty() {
			t.Fatalf("blank-space long press selected %q, want caret", selected(s))
		}
	})
}

func TestTouchBubbleMenuAboveLeavesTheHandlesFree(t *testing.T) {
	bubbleMenuLeavesTheHandlesFree(t, core.PlaceTop)
}

func TestTouchBubbleMenuBelowLeavesTheHandlesFree(t *testing.T) {
	bubbleMenuLeavesTheHandlesFree(t, core.PlaceBottom)
}

func bubbleMenuLeavesTheHandlesFree(t *testing.T, place core.Placement) {
	s := session(t, "above\n\nquick brown fox\n\nbelow\n")
	app := nsgotest.Start(t, func(*core.Scope) core.Node {
		return core.View{Style: core.Style{Padding: core.All(80)}, Children: []core.Node{richeditor.View{Editor: s, BubbleMenuPlacement: place, BubbleMenu: func() core.Node {
			return core.View{Style: core.Style{Width: core.Pt(60), Height: core.Pt(20)}}
		}}}}
	}, phone(t, core.OSIOS))
	app.Settle()
	at := contentPoint(t, app, s, 15)
	app.PressAt("id:rich-editor-content", at)
	app.PressAt("id:rich-editor-content", at)
	app.Settle()
	line, ok := richeditor.PageCoordsIn(app, s, 15, 1)
	if !ok || !app.Exists("id:rich-editor-selection-handle-start") {
		t.Fatal("no touch selection")
	}
	menu := app.Find("id:rich-editor-bubble-menu")
	top := float64(pageOrigin(menu).Y)
	if bottom := top + float64(menu.Frame.Size.Height); bottom > line.Y-10 && top < line.Y+line.Height+10 {
		t.Errorf("the menu at %v to %v covers a handle of the line at %v", top, bottom, line)
	}
}

func TestTouchHandleDragShowsAndHidesTextLoupe(t *testing.T) {
	s := session(t, "alpha beta gamma delta\n")
	app := nsgotest.Start(t, func(*core.Scope) core.Node {
		return core.View{Style: core.Style{Padding: core.All(40)}, Children: []core.Node{
			richeditor.View{Editor: s, Style: core.Style{Width: core.Pt(320), Height: core.Pt(160), FontSize: 16}},
		}}
	}, phone(t, core.OSIOS))
	app.Settle()

	at := contentPoint(t, app, s, 8) // inside "beta"
	app.LongPressAt("id:rich-editor-content", at)
	app.Settle()
	if app.TextLoupe != nil {
		t.Fatalf("loupe visible before handle drag: %+v", app.TextLoupe)
	}

	handle := app.Find("id:rich-editor-selection-handle-end")
	down := core.Point{
		X: handle.Frame.Size.Width / 2,
		Y: handle.Frame.Size.Height - 4,
	}
	f := app.Touch("id:rich-editor-selection-handle-end", down)
	if app.TextLoupe == nil {
		t.Fatal("touch down on rich editor end handle did not show TextLoupe")
	}
	if app.TextLoupe.Caret.Size.Height <= 0 {
		t.Fatalf("loupe caret has zero height: %+v", app.TextLoupe.Caret)
	}
	startX := app.TextLoupe.Caret.Origin.X

	endPos, ok1 := richeditor.PageCoordsIn(app, s, 11, 1)
	targetPos, ok2 := richeditor.PageCoordsIn(app, s, 17, 1)
	if !ok1 || !ok2 {
		t.Fatal("missing coordinates for rich editor handle drag")
	}
	f.Move(core.Point{X: down.X + core.Points(targetPos.X-endPos.X), Y: down.Y})
	if app.TextLoupe == nil {
		t.Fatal("loupe disappeared during rich editor handle drag")
	}
	if app.TextLoupe.Caret.Origin.X <= startX {
		t.Fatalf("loupe caret X did not advance: before=%v after=%v", startX, app.TextLoupe.Caret.Origin.X)
	}

	f.Lift()
	if app.TextLoupe != nil {
		t.Fatalf("loupe stayed open after releasing rich editor handle: %+v", app.TextLoupe)
	}
}

func TestTouchLongPressAndSweepShowsTextLoupe(t *testing.T) {
	s := session(t, "alpha beta gamma delta\n")
	app := nsgotest.Start(t, func(*core.Scope) core.Node {
		return core.View{Style: core.Style{Padding: core.All(40)}, Children: []core.Node{
			richeditor.View{Editor: s, Style: core.Style{Width: core.Pt(320), Height: core.Pt(160), FontSize: 16}},
		}}
	}, phone(t, core.OSIOS))
	app.Settle()

	atBeta := contentPoint(t, app, s, 8)
	atGamma := contentPoint(t, app, s, 14)
	atAlpha := contentPoint(t, app, s, 2)

	// Long-press on "beta" without lifting immediately presents the loupe.
	f := app.Touch("id:rich-editor-content", atBeta)
	f.Hold(600 * time.Millisecond)
	if app.TextLoupe == nil {
		t.Fatal("long-press without lifting did not immediately show TextLoupe in rich editor")
	}
	initialX := app.TextLoupe.Caret.Origin.X

	// Sweeping forward into "gamma" moves the loupe rightward.
	f.Move(atGamma)
	if app.TextLoupe == nil {
		t.Fatal("loupe disappeared while sweeping forward in rich editor")
	}
	if app.TextLoupe.Caret.Origin.X <= initialX {
		t.Fatalf("forward sweep did not advance loupe caret X: initial=%v after=%v", initialX, app.TextLoupe.Caret.Origin.X)
	}

	// Sweeping backward into "alpha" tracks the start edge leftward.
	f.Move(atAlpha)
	if app.TextLoupe == nil {
		t.Fatal("loupe disappeared while sweeping backward in rich editor")
	}
	if app.TextLoupe.Caret.Origin.X >= initialX {
		t.Fatalf("backward sweep did not move loupe caret X leftward: initial=%v after=%v", initialX, app.TextLoupe.Caret.Origin.X)
	}

	f.Lift()
	if app.TextLoupe != nil {
		t.Fatalf("loupe stayed open after releasing rich editor long-press sweep: %+v", app.TextLoupe)
	}
}

// Around a short word the handles overlap, the end's on top: a finger takes the one whose middle is nearer.
func TestTouchStartHandleOfAShortWord(t *testing.T) { dragHandleOfAShortWord(t, "start") }

func TestTouchEndHandleOfAShortWord(t *testing.T) { dragHandleOfAShortWord(t, "end") }

func dragHandleOfAShortWord(t *testing.T, edge string) {
	s := session(t, "one hi two\n")
	app := nsgotest.Start(t, view(s), phone(t, core.OSIOS))
	app.Settle()
	app.LongPressAt("id:rich-editor-content", contentPoint(t, app, s, 6))
	if got := selected(s); got != "hi" {
		t.Fatalf("long press selected %q, want hi", got)
	}
	top := app.Find("id:rich-editor-selection-handle-end")
	at := pageOrigin(app.Find("id:rich-editor-selection-handle-" + edge))
	at.X += top.Frame.Size.Width/2 - pageOrigin(top).X
	at.Y += top.Frame.Size.Height/2 - pageOrigin(top).Y
	to, want := core.Points(-60), "one hi"
	if edge == "end" {
		to, want = 60, "hi two"
	}
	finger := app.Touch("id:rich-editor-selection-handle-end", at)
	finger.Move(core.Point{X: at.X + to, Y: at.Y})
	finger.Lift()
	if got := selected(s); got != want {
		t.Errorf("the finger on the %s dragged to %q, want %q", edge, got, want)
	}
}

// The handles a double tap brings up cover a short word: the third tap, which lands on one, still selects the paragraph, and a later one reopens the edit menu.
func TestTouchTapOnAHandleIsATapOfTheText(t *testing.T) {
	s := session(t, "one hi two\n")
	app := nsgotest.Start(t, view(s), phone(t, core.OSAndroid))
	app.Settle()
	at := contentPoint(t, app, s, 6)
	app.PressAt("id:rich-editor-content", at)
	app.PressAt("id:rich-editor-content", at)
	if got := selected(s); got != "hi" {
		t.Fatalf("double tap selected %q, want hi", got)
	}
	handle := "id:rich-editor-selection-handle-start"
	size := app.Find(handle).Frame.Size
	middle := core.Point{X: size.Width / 2, Y: size.Height / 2}
	app.Touch(handle, middle).Lift()
	if got := selected(s); got != "one hi two" {
		t.Fatalf("triple tap ending on a handle selected %q, want the paragraph", got)
	}
	app.CloseEditMenu()
	app.Advance(time.Second)
	app.Touch(handle, middle).Lift()
	if got := selected(s); got != "one hi two" || app.EditMenu == nil {
		t.Fatalf("a tap on a handle left %q selected, its menu open: %v", got, app.EditMenu != nil)
	}
}
