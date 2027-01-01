package tui

import (
	"slices"
	"strconv"
	"testing"

	"github.com/nsgo-dev/nsgo/internal/driver"
)

func removalRows(n int) (*tree, *driver.MountBatch) {
	tr := newTree(nil)
	root := &view{id: 1}
	tr.views[1] = root
	batch := &driver.MountBatch{Root: 1}
	for id := driver.NodeID(2); id < driver.NodeID(n+2); id++ {
		row := &view{id: id, parent: root}
		tr.views[id] = row
		root.children = append(root.children, row)
		if id%4 == 0 {
			continue
		}
		kind := driver.ItemDelete
		if id%4 == 1 {
			kind = driver.ItemRemove
		}
		batch.Items = append(batch.Items, driver.MountItem{Kind: kind, ID: id})
	}
	return tr, batch
}

func TestBulkDetachKeepsRowOrderAndReinsertions(t *testing.T) {
	tr, batch := removalRows(4096)
	tr.focus, tr.pressed, tr.hovered = tr.views[2], tr.views[2], tr.views[3]
	batch.Items = append(batch.Items,
		driver.MountItem{Kind: driver.ItemInsert, ID: 5, Parent: 1, Before: 8},
		driver.MountItem{Kind: driver.ItemCreate, ID: 2, View: driver.KindView},
		driver.MountItem{Kind: driver.ItemInsert, ID: 2, Parent: 1, Before: 4},
		driver.MountItem{Kind: driver.ItemDelete, ID: 4})
	tr.apply(batch)
	root := tr.views[1]
	if tr.focus != nil || tr.pressed != nil || tr.hovered != nil || tr.views[3] != nil || tr.views[9].parent != nil {
		t.Fatal("deleted rows kept state or removed rows stayed attached")
	}
	if len(root.children) != 1025 || root.children[0] != tr.views[2] || root.children[1] != tr.views[5] {
		t.Fatal("missing or duplicated rows after reinsertion")
	}
	for i, row := range root.children[2:] {
		if row != tr.views[driver.NodeID(8+4*i)] || row.parent != root {
			t.Fatalf("unexpected row at %d: %d", i+2, row.id)
		}
	}
}

func BenchmarkBulkDetach(b *testing.B) {
	for _, n := range []int{1024, 4096, 16384} {
		b.Run(strconv.Itoa(n), func(b *testing.B) {
			for range b.N {
				b.StopTimer()
				tr, batch := removalRows(n)
				b.StartTimer()
				tr.apply(batch)
			}
		})
	}
}

func fixture() (tr *tree, events *[]driver.Event) {
	events = &[]driver.Event{}
	tr = newTree(func(e driver.Event) { *events = append(*events, e) })
	tr.apply(&driver.MountBatch{Root: 1, Items: []driver.MountItem{
		{Kind: driver.ItemCreate, ID: 1, View: driver.KindView}, {Kind: driver.ItemFrame, ID: 1, Frame: driver.Bounds{Size: driver.Size{Width: 320, Height: 160}}},
		{Kind: driver.ItemCreate, ID: 2, View: driver.KindInput}, {Kind: driver.ItemInsert, ID: 2, Parent: 1}, {Kind: driver.ItemFrame, ID: 2, Frame: driver.Bounds{Size: driver.Size{Width: 160, Height: 32}}},
		{Kind: driver.ItemInput, ID: 2, Payload: &driver.InputConfig{Content: driver.Bounds{Size: driver.Size{Width: 160, Height: 32}}}},
		{Kind: driver.ItemCreate, ID: 3, View: driver.KindView}, {Kind: driver.ItemInsert, ID: 3, Parent: 1}, {Kind: driver.ItemFrame, ID: 3, Frame: driver.Bounds{Origin: driver.Point{Y: 48}, Size: driver.Size{Width: 80, Height: 32}}}, {Kind: driver.ItemEvents, ID: 3, Events: 1 << driver.EventPress},
	}})
	return
}

func TestCellInputUnicodeSelectionAndStaleValues(t *testing.T) {
	tr, events := fixture()
	v := tr.views[2]
	tr.setFocus(v)
	tr.key("a", "A界é👩‍💻", driver.Modifiers{}, false)
	tr.key("backspace", "", driver.Modifiers{}, false)
	if v.value != "A界é" || v.selection.End != 4 {
		t.Fatalf("emoji deletion: %q %+v", v.value, v.selection)
	}
	tr.key("backspace", "", driver.Modifiers{}, false)
	if v.value != "A界" {
		t.Fatalf("combining cluster deletion: %q", v.value)
	}
	tr.apply(&driver.MountBatch{Root: 1, Items: []driver.MountItem{{Kind: driver.ItemInputValue, ID: 2, Value: "stale", Count: 0}}})
	if v.value != "A界" {
		t.Fatalf("stale value replaced newer edit: %q", v.value)
	}
	tr.key("a", "", driver.Modifiers{Control: true}, false)
	tr.key("x", "x", driver.Modifiers{}, false)
	if v.value != "x" {
		t.Fatalf("replace selection: %q", v.value)
	}
	v.ownInput().MaxLength = 3
	tr.replace(v, "👩‍💻")
	if v.value != "x👩" {
		t.Fatalf("maxLength must preserve runes within UTF16 limit: %q", v.value)
	}
	changes := 0
	for _, e := range *events {
		if e.Kind == driver.EventChangeText {
			changes++
			if e.Count != uint32(changes) {
				t.Fatalf("edit counter: %+v", e)
			}
		}
	}
}

func TestCellFocusKeymapAndDisabledControls(t *testing.T) {
	tr, events := fixture()
	tr.tab(false)
	if tr.focus != tr.views[2] {
		t.Fatal("first Tab did not focus editor")
	}
	tr.keys = []driver.KeyBinding{{Key: "enter", ID: 7, Yields: driver.KeyUsePress}, {Key: "mod+k", ID: 9, InText: true}}
	tr.keyMatcher.SetKeymap(tr.keys)
	tr.key("k", "k", driver.Modifiers{Control: true}, false)
	if last := (*events)[len(*events)-1]; last.Kind != driver.EventKey || last.Count != 9 {
		t.Fatalf("Control mod binding: %+v", last)
	}
	tr.key("tab", "", driver.Modifiers{}, false)
	if tr.focus != tr.views[3] {
		t.Fatal("Tab did not focus button")
	}
	tr.key("enter", "", driver.Modifiers{}, false)
	if last := (*events)[len(*events)-1]; last.Kind != driver.EventPress || last.ID != 3 || last.Pointer != driver.PointerUnknown {
		t.Fatalf("KeyAuto did not yield to button with PointerUnknown: %+v", last)
	}
	tr.keys = append(tr.keys, driver.KeyBinding{Key: "enter", ID: 10})
	tr.keyMatcher.SetKeymap(tr.keys)
	tr.key("enter", "", driver.Modifiers{}, false)
	if last := (*events)[len(*events)-1]; last.Kind != driver.EventKey || last.Count != 10 {
		t.Fatalf("KeyAlways did not win: %+v", last)
	}
	tr.views[3].ownProps().Disabled = true
	tr.tab(false)
	if tr.focus != tr.views[2] {
		t.Fatal("disabled button remained in Tab order")
	}
	tr.views[2].ownInput().Readonly = true
	tr.replace(tr.views[2], "bad")
	if tr.views[2].value != "" {
		t.Fatal("readonly field changed")
	}
	// Multi-stroke sequence works in the TUI backend.
	tr.keys = []driver.KeyBinding{{Key: "ctrl+k ctrl+c", ID: 11, InText: true}}
	tr.keyMatcher.SetKeymap(tr.keys)
	before := len(*events)
	if !tr.key("k", "k", driver.Modifiers{Control: true}, false) || len(*events) != before {
		t.Fatalf("first stroke should be consumed without dispatching: events=%+v", (*events)[before:])
	}
	if !tr.key("c", "c", driver.Modifiers{Control: true}, false) {
		t.Fatal("second stroke not consumed")
	}
	if last := (*events)[len(*events)-1]; last.Kind != driver.EventKey || last.Count != 11 {
		t.Fatalf("second stroke event = %+v, want EventKey 11", last)
	}
}

func TestCellPointerClipsTransformsAndScrolls(t *testing.T) {
	tr, events := fixture()
	tr.mouseDown(driver.Point{X: 8, Y: 56}, driver.Modifiers{})
	tr.mouseUp(driver.Point{X: 8, Y: 56}, driver.Modifiers{})
	if last := (*events)[len(*events)-1]; last.Kind != driver.EventPress || last.ID != 3 || last.Pointer != driver.PointerMouse {
		t.Fatalf("mouse press: %+v", last)
	}
	tr.views[3].ownStyle().Transform.TranslateX = 80
	if got := tr.hit(driver.Point{X: 8, Y: 56}, func(v *view) bool { return v.id == 3 }); got != nil {
		t.Fatal("old transformed position still hits")
	}
	if got := tr.hit(driver.Point{X: 88, Y: 56}, func(v *view) bool { return v.id == 3 }); got == nil {
		t.Fatal("drawn transformed position misses")
	}
	root := tr.views[1]
	root.kind = driver.KindScroll
	root.content = driver.Size{Width: 320, Height: 320}
	root.frame.Size.Height = 80
	tr.wheel(driver.Point{X: 88, Y: 56}, driver.Point{Y: 48}, driver.Modifiers{})
	if root.offset.Y != 48 {
		t.Fatalf("wheel offset: %+v", root.offset)
	}
	if got := tr.hit(driver.Point{X: 88, Y: 8}, func(v *view) bool { return v.id == 3 }); got == nil {
		t.Fatal("scrolled hit missed")
	}
	tr.scrollTo(root, driver.Point{Y: 9999})
	if root.offset.Y != 240 {
		t.Fatal("scroll escaped content bounds")
	}
}

func TestCellPointerDoesNotStealEditorFocus(t *testing.T) {
	tr, _ := fixture()
	tr.setFocus(tr.views[2])
	p := driver.Point{X: 8, Y: 56}
	tr.mouseDown(p, driver.Modifiers{})
	tr.mouseUp(p, driver.Modifiers{})
	if tr.focus != tr.views[2] {
		t.Fatal("button click stole the editor's focus")
	}
	tr.setFocus(tr.views[3])
	tr.mouseDown(p, driver.Modifiers{})
	tr.mouseUp(p, driver.Modifiers{})
	if tr.focus != nil {
		t.Fatal("pointer press retained keyboard control focus")
	}
}

func TestCellMaskedEditorUsesOriginalUTF16AtScrolledCaret(t *testing.T) {
	tr, _ := fixture()
	v := tr.views[2]
	v.ownInput().Masked = true
	v.ownInput().Content.Size = driver.Size{Width: 16, Height: 16}
	v.value = "界👩‍💻x"
	v.selection = driver.TextRange{Start: 7, End: 7}
	tr.setFocus(v)
	l := v.editLayout(v.value, v.inputConfig().Style)
	if len(l.glyphs) != 3 || l.glyphs[1].text != "•" || l.CaretLayout[0].Clusters[1].End != 6 {
		t.Fatalf("masked grapheme geometry: %+v", l)
	}
	g := tr.render(20, 2)
	if v.inputShift != 16 || g.cursorX != 1 || g.at(0, 0).text != "•" {
		t.Fatalf("scrolled password: shift%v cursor%d cells%+v", v.inputShift, g.cursorX, g.cells[:3])
	}
	tr.mouseDown(driver.Point{X: 4, Y: 8}, driver.Modifiers{})
	if v.selection.End != 6 {
		t.Fatalf("password click selected UTF16 offset%d, want6", v.selection.End)
	}
}

func TestCellPasteReportsBeforeEditingAndHonorsReportOnly(t *testing.T) {
	tr, events := fixture()
	v := tr.views[2]
	v.events |= 1 << driver.EventPaste
	v.ownInput().PasteBehavior = driver.PasteReport
	tr.pasteText(v, "literal pasted shortcut")
	if v.value != "" || len(*events) != 1 || (*events)[0].Kind != driver.EventPaste {
		t.Fatalf("report-only paste: value%q events%+v", v.value, *events)
	}
	v.ownInput().PasteBehavior = driver.PasteInsert
	*events = nil
	tr.pasteText(v, "hello")
	if v.value != "hello" || len(*events) < 2 || (*events)[0].Kind != driver.EventPaste || (*events)[1].Kind != driver.EventChangeText {
		t.Fatalf("paste order: value%q events%+v", v.value, *events)
	}
}

func TestCellRenderWideClippingAndReordering(t *testing.T) {
	tr, _ := fixture()
	root := tr.views[1]
	root.frame.Size = driver.Size{Width: 24, Height: 16}
	root.ownStyle().Clip = true
	text := (textEngine{}).Prepare(&driver.AttributedText{Text: "A界B", Style: driver.TextStyle{Color: 0xffffffff}}).Layout(driver.Size{Width: 80})
	tr.apply(&driver.MountBatch{Root: 1, Items: []driver.MountItem{{Kind: driver.ItemCreate, ID: 4, View: driver.KindText}, {Kind: driver.ItemInsert, ID: 4, Parent: 1}, {Kind: driver.ItemFrame, ID: 4, Frame: driver.Bounds{Size: driver.Size{Width: 80, Height: 16}}}, {Kind: driver.ItemText, ID: 4, Text: &driver.TextContent{Layout: text}}}})
	g := tr.render(5, 1)
	if g.at(0, 0).text != "A" || g.at(1, 0).text != "界" || g.at(2, 0).width != 0 || g.at(3, 0).text != " " {
		t.Fatalf("clipped wide text: %+v", g.cells)
	}
	g.put(2, 0, "x", 1, driver.TextStyle{})
	if g.at(1, 0).text != " " || g.at(2, 0).text != "x" {
		t.Fatalf("overwriting wide continuation left a glyph: %+v", g.cells)
	}
	tr.apply(&driver.MountBatch{Root: 1, Items: []driver.MountItem{{Kind: driver.ItemInsert, ID: 4, Parent: 1, Before: 2}}})
	if root.children[0].id != 4 {
		t.Fatal("insert-before did not reorder mounted children")
	}
	tr.apply(&driver.MountBatch{Root: 1, Items: []driver.MountItem{{Kind: driver.ItemDelete, ID: 4}, {Kind: driver.ItemCreate, ID: 4, View: driver.KindView}}})
	if tr.views[4].text != nil || tr.views[4].parent != nil {
		t.Fatal("recycled node retained text or parent")
	}
}

func TestCellAnimationReadsReportValues(t *testing.T) {
	tr, events := fixture()
	*events = nil
	tr.apply(&driver.MountBatch{Root: 1, Items: []driver.MountItem{{
		Kind: driver.ItemAnimation,
		Payload: []driver.AnimationOp{
			{Kind: driver.AnimCreateValue, Node: 1, Value: 100},
			{Kind: driver.AnimRead, Node: 1, ID: 7},
			{Kind: driver.AnimSet, Node: 1, Value: 40},
			{Kind: driver.AnimRead, Node: 1, ID: 8},
		},
	}}})
	if len(*events) != 2 {
		t.Fatalf("animation read events = %+v, want 2", *events)
	}
	for i, wantID := range []uint32{7, 8} {
		ev := (*events)[i]
		if want := []float32{100, 40}[i]; ev.Kind != driver.EventAnimation || ev.Count != wantID || ev.Value != want {
			t.Fatalf("event[%d] = %+v, want EventAnimation %v for ID %d", i, ev, want, wantID)
		}
	}
}

func TestTreeApplyWindowDestroyInvokesQuit(t *testing.T) {
	tr, _ := fixture()
	quits := 0
	tr.quit = func() { quits++ }

	// Non-destroy window actions and nil payloads must not quit or panic.
	tr.apply(&driver.MountBatch{Root: 1, Items: []driver.MountItem{
		{Kind: driver.ItemWindow},
		{Kind: driver.ItemWindow, Payload: &driver.WindowCommand{Action: driver.WindowClose}},
		{Kind: driver.ItemWindow, Payload: &driver.WindowCommand{Action: driver.WindowMinimize}},
	}})
	if quits != 0 {
		t.Fatalf("non-destroy ItemWindow triggered quit %d times, want 0", quits)
	}

	// WindowDestroy must invoke quit even when the batch has no root, matching
	// engine.destroyed() after a panic.
	tr.apply(&driver.MountBatch{Items: []driver.MountItem{
		{Kind: driver.ItemWindow, Payload: &driver.WindowCommand{Action: driver.WindowDestroy}},
	}})
	if quits != 1 {
		t.Fatalf("WindowDestroy triggered quit %d times, want 1", quits)
	}
}

func TestCellContextMenuHitsInlineLinkAndBubblesOutside(t *testing.T) {
	tr, events := fixture()
	tr.views[1].events |= 1 << driver.EventContextMenu
	at := driver.AttributedText{
		Text:  "see docs now",
		Spans: []driver.TextSpan{{Start: 0, End: 4}, {Start: 4, End: 8, ContextMenu: true}, {Start: 8, End: 12}},
	}
	layout := (textEngine{}).Prepare(&at).Layout(driver.Size{Width: 160, Height: 16})
	tr.apply(&driver.MountBatch{Root: 1, Items: []driver.MountItem{
		{Kind: driver.ItemCreate, ID: 4, View: driver.KindText},
		{Kind: driver.ItemInsert, ID: 4, Parent: 1},
		{Kind: driver.ItemFrame, ID: 4, Frame: driver.Bounds{Origin: driver.Point{X: 0, Y: 0}, Size: driver.Size{Width: 160, Height: 16}}},
		{Kind: driver.ItemEvents, ID: 4, Events: 1 << driver.EventContextMenu},
		{Kind: driver.ItemText, ID: 4, Text: &driver.TextContent{Text: at.Text, Spans: at.Spans, Layout: layout, Content: driver.Bounds{Size: driver.Size{Width: 160, Height: 16}}}},
	}})
	*events = nil
	// "docs" starts at cell 4 (x = 4*8 = 32..64).
	tr.contextMenu(driver.Point{X: 36, Y: 4}, driver.Modifiers{})
	// "see " is cells 0..3 (x = 4): non-link span must bubble to root view (ID 1).
	tr.contextMenu(driver.Point{X: 4, Y: 4}, driver.Modifiers{})
	if len(*events) != 2 {
		t.Fatalf("events = %+v, want 2", *events)
	}
	if (*events)[0].Kind != driver.EventContextMenu || (*events)[0].ID != 4 || (*events)[0].Index != 4 {
		t.Fatalf("link context menu = %+v, want ID=4 Index=4", (*events)[0])
	}
	if (*events)[1].Kind != driver.EventContextMenu || (*events)[1].ID != 1 {
		t.Fatalf("plain text context menu = %+v, want bubbled to ID=1", (*events)[1])
	}
}

func TestBareCtrlCCopiesFieldSelectionBeforeAppShortcut(t *testing.T) {
	tr, events := fixture()
	v := tr.views[2]
	tr.setFocus(v)
	tr.keys = []driver.KeyBinding{
		{Key: "ctrl+c", ID: 42, InText: true},
		{Key: "ctrl+shift+c", ID: 43, InText: true},
	}
	tr.keyMatcher.SetKeymap(tr.keys)
	tr.key("a", "hello", driver.Modifiers{}, false)
	*events = nil

	// 1. Collapsed selection: bare Ctrl+C reaches the app shortcut.
	if !tr.key("c", "", driver.Modifiers{Control: true}, false) {
		t.Fatal("bare Ctrl+C with empty selection was not handled by shortcut")
	}
	if len(*events) != 1 || (*events)[0].Kind != driver.EventKey || (*events)[0].Count != 42 {
		t.Fatalf("empty selection bare Ctrl+C events = %+v, want EventKey 42", *events)
	}

	// 2. Non-empty selection: bare Ctrl+C copies before app shortcut.
	tr.key("a", "", driver.Modifiers{Control: true}, false) // select all
	*events = nil
	if !tr.key("c", "", driver.Modifiers{Control: true}, false) {
		t.Fatal("bare Ctrl+C with selection was not consumed")
	}
	if tr.clipboard.Text != "hello" {
		t.Fatalf("clipboard = %q, want hello", tr.clipboard.Text)
	}
	if len(*events) != 0 {
		t.Fatalf("bare Ctrl+C with selection fired app shortcut: %+v", *events)
	}

	// 3. Explicit Ctrl+Shift+C still checks app shortcuts first.
	if !tr.key("c", "", driver.Modifiers{Control: true, Shift: true}, false) {
		t.Fatal("Ctrl+Shift+C was not handled by shortcut")
	}
	if len(*events) != 1 || (*events)[0].Kind != driver.EventKey || (*events)[0].Count != 43 {
		t.Fatalf("Ctrl+Shift+C events = %+v, want EventKey 43", *events)
	}

	// 4. Masked input with selection consumes bare Ctrl+C without leaking secret or firing shortcut.
	tr.clipboard.Text = "keep"
	v.ownInput().Masked = true
	*events = nil
	if !tr.key("c", "", driver.Modifiers{Control: true}, false) {
		t.Fatal("masked bare Ctrl+C was not consumed")
	}
	if tr.clipboard.Text != "keep" || len(*events) != 0 {
		t.Fatalf("masked bare Ctrl+C leaked clipboard=%q events=%+v", tr.clipboard.Text, *events)
	}

	// 5. Without an app shortcut, empty selection bare Ctrl+C returns false and preserves clipboard.
	v.ownInput().Masked = false
	tr.keys = nil
	tr.keyMatcher.SetKeymap(nil)
	tr.selection(v, 5, 5)
	if tr.key("c", "", driver.Modifiers{Control: true}, false) {
		t.Fatal("unbound bare Ctrl+C with empty selection should return false to allow exit")
	}
	if tr.clipboard.Text != "keep" {
		t.Fatalf("empty selection Ctrl+C clobbered clipboard: %q", tr.clipboard.Text)
	}
}

func TestControlCharacterInInputDrawsOneBlankCellWithExactCaretAndSelection(t *testing.T) {
	tr, _ := fixture()
	v := tr.views[2]
	tr.setFocus(v)
	tr.pasteText(v, "a\x1bb")
	if v.value != "a\x1bb" || v.selection != (driver.TextRange{Start: 3, End: 3}) {
		t.Fatalf("pasted value=%q sel=%+v", v.value, v.selection)
	}
	g := tr.render(20, 4)
	if g.at(0, 0).text != "a" || g.at(1, 0).text != " " || g.at(2, 0).text != "b" {
		t.Fatalf("input cells = [%q, %q, %q], want [a, ' ', b]", g.at(0, 0).text, g.at(1, 0).text, g.at(2, 0).text)
	}
	if g.cursorX != 3 || g.cursorY != 0 {
		t.Fatalf("cursor = (%d, %d), want (3, 0)", g.cursorX, g.cursorY)
	}
	// Clicking cell 2 ("b") places the caret at UTF-16 offset 2.
	tr.mouseDown(cellPoint(2, 0), driver.Modifiers{})
	if v.selection != (driver.TextRange{Start: 2, End: 2}) {
		t.Fatalf("click after control char selected %+v, want 2..2", v.selection)
	}
	// Masked input still shows bullets for control characters.
	v.ownInput().Masked = true
	g = tr.render(20, 4)
	if g.at(0, 0).text != "•" || g.at(1, 0).text != "•" || g.at(2, 0).text != "•" {
		t.Fatalf("masked input cells = [%q, %q, %q]", g.at(0, 0).text, g.at(1, 0).text, g.at(2, 0).text)
	}
}

func TestBulkDeleteMixedModalsAndViewsCompactsCoversOnce(t *testing.T) {
	tr := newTree(nil)
	init := []driver.MountItem{
		{Kind: driver.ItemCreate, ID: 1, View: driver.KindView},
		{Kind: driver.ItemCreate, ID: 2, View: driver.KindModal},
		{Kind: driver.ItemInsert, ID: 2, Parent: 1},
		{Kind: driver.ItemCreate, ID: 3, View: driver.KindModal},
		{Kind: driver.ItemInsert, ID: 3, Parent: 1},
		{Kind: driver.ItemCreate, ID: 4, View: driver.KindModal},
		{Kind: driver.ItemInsert, ID: 4, Parent: 1},
	}
	for id := driver.NodeID(10); id < 210; id++ {
		init = append(init,
			driver.MountItem{Kind: driver.ItemCreate, ID: id, View: driver.KindView},
			driver.MountItem{Kind: driver.ItemInsert, ID: id, Parent: 1},
		)
	}
	tr.apply(&driver.MountBatch{Root: 1, Items: init})
	if len(tr.covers) != 3 {
		t.Fatalf("initial covers = %d, want 3", len(tr.covers))
	}

	// Delete 2 of the 3 modals plus 200 ordinary views in one batch.
	del := make([]driver.MountItem, 0, 202)
	del = append(del,
		driver.MountItem{Kind: driver.ItemDelete, ID: 2},
		driver.MountItem{Kind: driver.ItemDelete, ID: 4},
	)
	for id := driver.NodeID(10); id < 210; id++ {
		del = append(del, driver.MountItem{Kind: driver.ItemDelete, ID: id})
	}
	tr.apply(&driver.MountBatch{Root: 1, Items: del})
	if len(tr.covers) != 1 || tr.covers[0].modal.id != 3 {
		t.Fatalf("remaining covers = %v, want only modal 3", tr.covers)
	}
	if len(tr.views[1].children) != 1 || tr.views[1].children[0].id != 3 {
		t.Fatalf("remaining root children = %v, want only modal 3", tr.views[1].children)
	}
}

func TestTypingFocusesTheFieldTheKeymapNames(t *testing.T) {
	tr, events := fixture()
	field := tr.views[2]
	tr.key("a", "a", driver.Modifiers{}, false)
	if tr.focus != nil {
		t.Fatal("typing focused a field that the keymap does not name")
	}
	name := driver.MountItem{Kind: driver.ItemKeymap, Field: 2, Payload: []driver.KeyBinding{{Key: "j", ID: 7}}}
	tr.apply(&driver.MountBatch{Root: 1, Items: []driver.MountItem{name}})
	tr.key("j", "j", driver.Modifiers{}, false)
	tr.key("space", " ", driver.Modifiers{}, false)
	tr.key("down", "", driver.Modifiers{}, false)
	tr.key("k", "", driver.Modifiers{Control: true}, false)
	if tr.focus != nil || !slices.ContainsFunc(*events, func(e driver.Event) bool { return e.Kind == driver.EventKey && e.Count == 7 }) {
		t.Fatalf("a binding, Space, an arrow or a shortcut focused the field: %+v", *events)
	}
	tr.setFocus(tr.views[3])
	tr.key("a", "a", driver.Modifiers{}, false)
	if tr.focus != tr.views[3] || field.value != "" {
		t.Fatal("typing took the focus from a view that has it")
	}
	tr.setFocus(nil)
	tr.key("你好", "你好", driver.Modifiers{}, false)
	tr.key("j", "j", driver.Modifiers{}, false)
	if tr.focus != field || field.value != "你好j" {
		t.Fatalf("typed %q with the focus on %+v, want the whole text in the field", field.value, tr.focus)
	}
}

func TestCellTextDecorationStylesAndColors(t *testing.T) {
	styles := []driver.TextDecorationStyle{
		0,
		driver.DecorationSolid,
		driver.DecorationDouble,
		driver.DecorationDotted,
		driver.DecorationDashed,
		driver.DecorationWavy,
		driver.DecorationZigzag,
	}

	tr := newTree(nil)
	base := driver.TextStyle{Color: driver.RGB(0xe2e8f0)}
	var spans []driver.TextSpan
	text := ""
	for i, style := range styles {
		start := len(text)
		text += "a "
		st := base
		st.Decoration = driver.TextDecorationUnderline
		st.DecorationStyle = style
		if i == len(styles)-1 {
			st.Decoration |= driver.TextDecorationLineThrough
			st.DecorationColor = driver.RGB(0xf43f5e)
		}
		spans = append(spans, driver.TextSpan{Start: start, End: start + 1, Style: st})
	}
	at := &driver.AttributedText{Text: text, Style: base, Spans: spans}
	layout := (textEngine{}).Prepare(at).Layout(driver.Size{Width: 320, Height: 16})
	tr.apply(&driver.MountBatch{Root: 1, Items: []driver.MountItem{
		{Kind: driver.ItemCreate, ID: 1, View: driver.KindText},
		{Kind: driver.ItemFrame, ID: 1, Frame: driver.Bounds{Size: driver.Size{Width: 320, Height: 16}}},
		{Kind: driver.ItemText, ID: 1, Text: &driver.TextContent{
			Text:    text,
			Style:   base,
			Spans:   spans,
			Layout:  layout,
			Content: driver.Bounds{Size: driver.Size{Width: 320, Height: 16}},
		}},
	}})
	g := tr.render(40, 1)
	for i, wantStyle := range styles {
		c := g.at(i*2, 0)
		if !c.underline || c.underlineStyle != wantStyle {
			t.Errorf("case %d: underline=%v style=%v, want true/%v", i, c.underline, c.underlineStyle, wantStyle)
		}
		if i == len(styles)-1 {
			if !c.strike || c.underlineColor != driver.RGB(0xf43f5e) {
				t.Errorf("zigzag cell strike=%v underlineColor=%#x", c.strike, c.underlineColor)
			}
		} else if c.underlineColor != 0 {
			t.Errorf("case %d default underlineColor=%#x, want 0", i, c.underlineColor)
		}
		gap := g.at(i*2+1, 0)
		if gap.underline || gap.underlineStyle != 0 || gap.underlineColor != 0 {
			t.Errorf("gap after case %d kept underline: %+v", i, *gap)
		}
	}
}

func TestInputSaysWhatItShowed(t *testing.T) {
	tr, events := fixture()
	v := tr.views[2]
	tr.setFocus(v)
	set := func(text string, count uint32, at int) {
		tr.apply(&driver.MountBatch{Root: 1, Items: []driver.MountItem{
			{Kind: driver.ItemInputValue, ID: 2, Value: text, Count: count},
			{Kind: driver.ItemSelection, ID: 2, Selection: driver.TextRange{Start: at, End: at}, Count: count + 1},
		}})
	}
	tr.key("a", "a", driver.Modifiers{}, false)
	tr.key("b", "b", driver.Modifiers{}, false)
	set("", 1, 0) // too late, and its selection with it
	tr.key("c", "c", driver.Modifiers{}, false)
	set("x", 3, 0)
	tr.key("d", "d", driver.Modifiers{}, false)
	var shown []string
	for _, ev := range *events {
		if ev.Kind == driver.EventChangeText {
			shown = append(shown, *ev.Shown)
		}
	}
	if want := []string{"", "a", "ab", "x"}; !slices.Equal(shown, want) || v.value != "dx" {
		t.Fatalf("shown %q and left %q, want %q and dx", shown, v.value, want)
	}
}
