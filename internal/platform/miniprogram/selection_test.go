package miniprogram

import (
	"encoding/json"
	"math"
	"strings"
	"testing"
	"time"

	"github.com/nsgo-dev/nsgo/internal/driver"
)

func TestSelectionAreaLongPressDragHandlesAndClear(t *testing.T) {
	h := &fakeHost{}
	m := newMounter(h)
	te := NewTextEngine(&approx{})
	at1 := plain("hello world")
	l1 := te.Prepare(at1).Layout(driver.Size{Width: 200, Height: 12})
	at2 := plain("skip me")
	l2 := te.Prepare(at2).Layout(driver.Size{Width: 200, Height: 12})
	at3 := plain("second line")
	l3 := te.Prepare(at3).Layout(driver.Size{Width: 200, Height: 12})

	m.mount(&driver.MountBatch{Root: 1, Items: []driver.MountItem{
		{Kind: driver.ItemCreate, ID: 1, View: driver.KindView},
		{Kind: driver.ItemCreate, ID: 2, View: driver.KindView},
		{Kind: driver.ItemCreate, ID: 3, View: driver.KindText},
		{Kind: driver.ItemCreate, ID: 4, View: driver.KindText},
		{Kind: driver.ItemCreate, ID: 5, View: driver.KindText},
		{Kind: driver.ItemInsert, ID: 2, Parent: 1},
		{Kind: driver.ItemInsert, ID: 3, Parent: 2},
		{Kind: driver.ItemInsert, ID: 4, Parent: 2},
		{Kind: driver.ItemInsert, ID: 5, Parent: 2},
		frame(1, 0, 0, 300, 300),
		frame(2, 10, 20, 250, 120),
		frame(3, 0, 0, 200, 12),
		frame(4, 0, 20, 200, 12),
		frame(5, 0, 40, 200, 12),
		{Kind: driver.ItemViewProps, ID: 2, ViewProps: &driver.ViewProps{SelectionArea: true}},
		{Kind: driver.ItemViewProps, ID: 3, ViewProps: &driver.ViewProps{SelectionColor: driver.RGBA(0xff0000, 0.3)}},
		{Kind: driver.ItemViewProps, ID: 4, ViewProps: &driver.ViewProps{Selectable: driver.SelectableOff}},
		{Kind: driver.ItemViewProps, ID: 5, ViewProps: &driver.ViewProps{SelectionColor: driver.RGBA(0xff0000, 0.3)}},
		{Kind: driver.ItemEvents, ID: 2, Events: 1 << driver.EventSelectionChange},
		{Kind: driver.ItemText, ID: 3, Text: &driver.TextContent{Text: at1.Text, Layout: l1, Content: driver.Bounds{Size: driver.Size{Width: 200, Height: 12}}}},
		{Kind: driver.ItemText, ID: 4, Text: &driver.TextContent{Text: at2.Text, Layout: l2, Content: driver.Bounds{Size: driver.Size{Width: 200, Height: 12}}}},
		{Kind: driver.ItemText, ID: 5, Text: &driver.TextContent{Text: at3.Text, Layout: l3, Content: driver.Bounds{Size: driver.Size{Width: 200, Height: 12}}}},
	}})

	// SelectionArea enables long-press and touch tracking.
	if eOps := h.ops("e"); !strings.Contains(strings.Join(eOps, " "), "[2,12]") {
		t.Fatalf("selection area event bits = %v, want [2,12]", eOps)
	}

	// Long-press on "hello" (view 3 at page 10, 20; "hello" is x=0..25).
	m.press(2, driver.EventLongPress, driver.Point{X: 20, Y: 26})
	if len(h.events) != 1 || h.events[0].Kind != driver.EventSelectionChange || h.events[0].ID != 2 || h.events[0].Text != "hello" {
		t.Fatalf("after long press events = %+v", h.events)
	}
	if len(h.events[0].Ranges) != 1 || h.events[0].Ranges[0] != (driver.SelectedRange{ID: 3, Start: 0, End: 5}) {
		t.Fatalf("ranges = %+v", h.events[0].Ranges)
	}
	hlOps := h.ops("hl")
	if len(hlOps) == 0 || !strings.Contains(hlOps[len(hlOps)-1], `"c":"rgba(255,0,0,0.3`) || !strings.Contains(hlOps[len(hlOps)-1], `"r":[[0,0,25,12]]`) {
		t.Fatalf("hl ops = %v", hlOps)
	}
	shOps := h.ops("sh")
	if len(shOps) == 0 || !strings.Contains(shOps[len(shOps)-1], `"c":"rgba(255,0,0,1)"`) {
		t.Fatalf("sh ops = %v", shOps)
	}

	// Drag into view 5 (at page y=60, skips SelectableOff view 4!). "second" is local x=0..30 (page x=10..40).
	m.touch(2, 10, driver.GestureChanged, []finger{{id: 1, page: driver.Point{X: 25, Y: 66}}}, nil, 50*time.Millisecond)
	m.touch(2, 11, driver.GestureEnded, []finger{{id: 1, page: driver.Point{X: 25, Y: 66}}}, nil, 80*time.Millisecond)
	last := h.events[len(h.events)-1]
	if last.Text != "hello world\nsecond" {
		t.Fatalf("multi-text selection = %q, want %q", last.Text, "hello world\nsecond")
	}
	if len(last.Ranges) != 2 || last.Ranges[0].ID != 3 || last.Ranges[1].ID != 5 {
		t.Fatalf("multi-text ranges = %+v", last.Ranges)
	}

	// Copy writes selected text to the clipboard.
	if copied := m.copySelection(); copied != "hello world\nsecond" || len(h.clipboard) != 1 || h.clipboard[0] != copied {
		t.Fatalf("copySelection = %q, clipboard = %v", copied, h.clipboard)
	}

	// Dragging the end handle back to "hello " trims the selection onto view 3 alone.
	m.selectionHandle(2, 1, driver.GestureBegan, driver.Point{X: 40, Y: 66})
	m.selectionHandle(2, 1, driver.GestureChanged, driver.Point{X: 35, Y: 26})
	m.selectionHandle(2, 1, driver.GestureEnded, driver.Point{X: 35, Y: 26})
	last = h.events[len(h.events)-1]
	if len(last.Ranges) != 1 || last.Ranges[0].ID != 3 {
		t.Fatalf("after handle drag ranges = %+v (text %q)", last.Ranges, last.Text)
	}

	// Select All selects both selectable texts.
	m.selectAllSelection()
	last = h.events[len(h.events)-1]
	if last.Text != "hello world\nsecond line" {
		t.Fatalf("selectAll text = %q", last.Text)
	}

	// Touching outside clears highlights, handles and fires empty EventSelectionChange.
	m.touch(1, 20, driver.GestureBegan, []finger{{id: 2, page: driver.Point{X: 5, Y: 5}}}, nil, 100*time.Millisecond)
	last = h.events[len(h.events)-1]
	if last.Kind != driver.EventSelectionChange || last.Text != "" || len(last.Ranges) != 0 {
		t.Fatalf("after clear event = %+v", last)
	}
	if shOps = h.ops("sh"); shOps[len(shOps)-1] != `[2,null]` {
		t.Fatalf("sh after clear = %v", shOps)
	}

	// ItemClearTextSelection clears an active selection and cancels a selection drag in progress.
	m.press(2, driver.EventLongPress, driver.Point{X: 20, Y: 26})
	m.mount(&driver.MountBatch{Root: 1, Items: []driver.MountItem{{Kind: driver.ItemClearTextSelection}}})
	last = h.events[len(h.events)-1]
	if last.Kind != driver.EventSelectionChange || last.Text != "" || len(last.Ranges) != 0 {
		t.Fatalf("after ItemClearTextSelection event = %+v", last)
	}
	if m.selDragging || m.selecting != nil {
		t.Fatalf("ItemClearTextSelection left selection state active: dragging=%v selecting=%v", m.selDragging, m.selecting)
	}
	if shOps = h.ops("sh"); shOps[len(shOps)-1] != `[2,null]` {
		t.Fatalf("sh after ItemClearTextSelection = %v", shOps)
	}
}

func TestTouchResponderBlocksSelection(t *testing.T) {
	h := &fakeHost{}
	m := newMounter(h)
	te := NewTextEngine(&approx{})
	at := plain("hello world")
	l := te.Prepare(at).Layout(driver.Size{Width: 200, Height: 12})
	m.mount(&driver.MountBatch{Root: 1, Items: []driver.MountItem{
		{Kind: driver.ItemCreate, ID: 1, View: driver.KindView},
		{Kind: driver.ItemCreate, ID: 2, View: driver.KindText},
		{Kind: driver.ItemCreate, ID: 3, View: driver.KindView},
		{Kind: driver.ItemInsert, ID: 2, Parent: 1},
		{Kind: driver.ItemInsert, ID: 3, Parent: 1},
		frame(1, 0, 0, 300, 100),
		frame(2, 0, 0, 200, 12),
		frame(3, 200, 0, 100, 100),
		{Kind: driver.ItemViewProps, ID: 1, ViewProps: &driver.ViewProps{SelectionArea: true}},
		{Kind: driver.ItemViewProps, ID: 2, ViewProps: &driver.ViewProps{Selectable: driver.SelectableOn}},
		{Kind: driver.ItemViewProps, ID: 3, ViewProps: &driver.ViewProps{TouchResponder: true}},
		{Kind: driver.ItemText, ID: 2, Text: &driver.TextContent{Text: at.Text, Layout: l, Content: driver.Bounds{Size: driver.Size{Width: 200, Height: 12}}}},
	}})
	if area := m.selectionAreaAt(m.view(1), driver.Point{X: 250, Y: 20}); area != nil {
		t.Fatalf("areaAt over touch responder = %v, want nil", area)
	}
	if area := m.selectionAreaAt(m.view(1), driver.Point{X: 20, Y: 6}); area != m.view(1) {
		t.Fatalf("areaAt over text = %v, want root %v", area, m.view(1))
	}
}

func TestStandaloneSelectableTextAndBatchRefresh(t *testing.T) {
	h := &fakeHost{}
	m := newMounter(h)
	te := NewTextEngine(&approx{})
	at := plain("copy this")
	l := te.Prepare(at).Layout(driver.Size{Width: 100, Height: 12})

	m.mount(&driver.MountBatch{Root: 1, Items: []driver.MountItem{
		{Kind: driver.ItemCreate, ID: 1, View: driver.KindView},
		{Kind: driver.ItemCreate, ID: 2, View: driver.KindText},
		{Kind: driver.ItemInsert, ID: 2, Parent: 1},
		frame(1, 0, 0, 200, 100),
		frame(2, 0, 0, 100, 12),
		{Kind: driver.ItemViewProps, ID: 2, ViewProps: &driver.ViewProps{Selectable: driver.SelectableOn}},
		{Kind: driver.ItemEvents, ID: 2, Events: 1 << driver.EventSelectionChange},
		{Kind: driver.ItemText, ID: 2, Text: &driver.TextContent{Text: at.Text, Layout: l, Content: driver.Bounds{Size: driver.Size{Width: 100, Height: 12}}}},
	}})

	m.press(2, driver.EventLongPress, driver.Point{X: 10, Y: 6})
	if len(h.events) != 1 || h.events[0].ID != 2 || h.events[0].Text != "copy" {
		t.Fatalf("standalone selectable text = %+v", h.events)
	}

	// Deleting the selectable text clears the selection cleanly.
	m.mount(&driver.MountBatch{Items: []driver.MountItem{{Kind: driver.ItemDelete, ID: 2}}})
	if m.selecting != nil {
		t.Fatal("selection remained after deleting area")
	}
}

func TestSelectionTintsAnOpaqueColorAndKeepsATransparentOnesHandles(t *testing.T) {
	for _, c := range []struct {
		color      driver.Color
		hl, handle string
	}{
		{driver.RGB(0x00ff00), `"c":"rgba(0,255,0,0.3`, `"c":"rgba(0,255,0,1)"`},
		{driver.Color(0x00ff0000), `"c":"rgba(0,255,0,0)"`, `"c":"rgba(0,255,0,0)"`},
	} {
		h := &fakeHost{}
		m := newMounter(h)
		at := plain("hello world")
		l := NewTextEngine(&approx{}).Prepare(at).Layout(driver.Size{Width: 200, Height: 12})
		m.mount(&driver.MountBatch{Root: 1, Items: []driver.MountItem{
			{Kind: driver.ItemCreate, ID: 1, View: driver.KindView},
			{Kind: driver.ItemCreate, ID: 2, View: driver.KindView},
			{Kind: driver.ItemCreate, ID: 3, View: driver.KindText},
			{Kind: driver.ItemInsert, ID: 2, Parent: 1},
			{Kind: driver.ItemInsert, ID: 3, Parent: 2},
			frame(1, 0, 0, 300, 300),
			frame(2, 10, 20, 250, 120),
			frame(3, 0, 0, 200, 12),
			{Kind: driver.ItemViewProps, ID: 2, ViewProps: &driver.ViewProps{SelectionArea: true}},
			{Kind: driver.ItemViewProps, ID: 3, ViewProps: &driver.ViewProps{SelectionColor: c.color}},
			{Kind: driver.ItemText, ID: 3, Text: &driver.TextContent{Text: at.Text, Layout: l, Content: driver.Bounds{Size: driver.Size{Width: 200, Height: 12}}}},
		}})
		m.press(2, driver.EventLongPress, driver.Point{X: 20, Y: 26})
		if hl := h.ops("hl"); len(hl) == 0 || !strings.Contains(hl[len(hl)-1], c.hl) {
			t.Errorf("%08x: hl ops = %v, want %s", uint32(c.color), hl, c.hl)
		}
		if sh := h.ops("sh"); len(sh) == 0 || !strings.Contains(sh[len(sh)-1], c.handle) {
			t.Errorf("%08x: sh ops = %v, want %s", uint32(c.color), sh, c.handle)
		}
	}
}

type shPayload struct {
	C string    `json:"c"`
	S []float64 `json:"s"`
	E []float64 `json:"e"`
}

func lastSH(t *testing.T, h *fakeHost) (driver.NodeID, shPayload) {
	t.Helper()
	ops := h.ops("sh")
	if len(ops) == 0 {
		t.Fatal("no sh op emitted")
	}
	var raw [2]json.RawMessage
	if err := json.Unmarshal([]byte(ops[len(ops)-1]), &raw); err != nil {
		t.Fatalf("unmarshal sh op %s: %v", ops[len(ops)-1], err)
	}
	var id driver.NodeID
	if err := json.Unmarshal(raw[0], &id); err != nil {
		t.Fatalf("unmarshal sh id %s: %v", raw[0], err)
	}
	var p shPayload
	if err := json.Unmarshal(raw[1], &p); err != nil {
		t.Fatalf("unmarshal sh payload %s: %v", raw[1], err)
	}
	return id, p
}

func assertNearSlice(t *testing.T, name string, got, want []float64, tol float64) {
	t.Helper()
	if len(got) != len(want) {
		t.Fatalf("%s = %v, want %v", name, got, want)
	}
	for i := range got {
		if math.Abs(got[i]-want[i]) > tol {
			t.Fatalf("%s[%d] = %v, want %v (full got=%v want=%v)", name, i, got[i], want[i], got, want)
		}
	}
}

func TestSelectionTransformsInsideAndAroundArea(t *testing.T) {
	te := NewTextEngine(&approx{})
	at1 := plain("alpha beta gamma")
	l1 := te.Prepare(at1).Layout(driver.Size{Width: 160, Height: 12})
	at2 := plain("delta epsilon")
	l2 := te.Prepare(at2).Layout(driver.Size{Width: 160, Height: 12})
	// With approx (5pt/char, 12pt line):
	// Line 1 (y=0..12):  "alpha" x=0..25, "beta" x=30..50, "gamma" x=55..80
	// Line 2 (y=20..32): "delta" x=0..25, "epsilon" x=30..65

	for _, tc := range []struct {
		name      string
		areaStyle *driver.ViewStyle
		wrapStyle *driver.ViewStyle
		// Expected sh handle tuples [x, y, h(, deg)] in area's padding box after selecting "beta" (x=30..50, y=0..12).
		wantStart []float64
		wantEnd   []float64
	}{
		{
			name:      "translated inside area",
			wrapStyle: &driver.ViewStyle{Opacity: 1, Transform: driver.Transform{TranslateX: 60, TranslateY: 30}},
			wantStart: []float64{130, 70, 12},
			wantEnd:   []float64{150, 70, 12},
		},
		{
			name:      "scaled inside area",
			wrapStyle: &driver.ViewStyle{Opacity: 1, Transform: driver.Transform{Scale: 2}},
			// wrapper frame in area: (40, 40, 160, 40), center (120, 60) in area.
			// local (30, 0) -> (-50, -20)*2 + (120, 60) = (20, 20); (30, 12) -> (20, 44).
			wantStart: []float64{20, 20, 24},
			wantEnd:   []float64{60, 20, 24},
		},
		{
			name:      "rotated 90 inside area",
			wrapStyle: &driver.ViewStyle{Opacity: 1, Transform: driver.Transform{Rotate: 90}},
			// wrapper frame in area: (40, 40, 160, 40), center (120, 60) in area.
			// local (30, 0) -> (-50, -20) rot90 -> (20, -50) + (120, 60) = (140, 10)
			// local (30, 12) -> (-50, -8) rot90 -> (8, -50) + (120, 60) = (128, 10)
			// mid = (134, 10), h = 12 -> y = 10 - 6 = 4, deg = 90.
			wantStart: []float64{134, 4, 12, 90},
			wantEnd:   []float64{134, 24, 12, 90},
		},
		{
			name:      "rotated 30 inside area",
			wrapStyle: &driver.ViewStyle{Opacity: 1, Transform: driver.Transform{Rotate: 30}},
			// Checked dynamically below when nil; verified via outOfViewTo.
		},
		{
			name:      "scaled area keeps handles in area padding box",
			areaStyle: &driver.ViewStyle{Opacity: 1, Transform: driver.Transform{Scale: 2}},
			// Handles live inside area, so CSS applies area's Scale(2) once:
			// local to area is wrapper(40,40) + text(0,0) + beta(30..50, 0..12).
			wantStart: []float64{70, 40, 12},
			wantEnd:   []float64{90, 40, 12},
		},
		{
			name:      "rotated 90 area keeps unrotated handles in area padding box",
			areaStyle: &driver.ViewStyle{Opacity: 1, Transform: driver.Transform{Rotate: 90}},
			wantStart: []float64{70, 40, 12},
			wantEnd:   []float64{90, 40, 12},
		},
		{
			name:      "scaled area with rotated child combines both",
			areaStyle: &driver.ViewStyle{Opacity: 1, Transform: driver.Transform{Scale: 1.5}},
			wrapStyle: &driver.ViewStyle{Opacity: 1, Transform: driver.Transform{Rotate: 90}},
			wantStart: []float64{134, 4, 12, 90},
			wantEnd:   []float64{134, 24, 12, 90},
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			h := &fakeHost{}
			m := newMounter(h)
			items := []driver.MountItem{
				{Kind: driver.ItemCreate, ID: 1, View: driver.KindView},
				{Kind: driver.ItemCreate, ID: 2, View: driver.KindView},
				{Kind: driver.ItemCreate, ID: 3, View: driver.KindView},
				{Kind: driver.ItemCreate, ID: 4, View: driver.KindText},
				{Kind: driver.ItemCreate, ID: 5, View: driver.KindText},
				{Kind: driver.ItemInsert, ID: 2, Parent: 1},
				{Kind: driver.ItemInsert, ID: 3, Parent: 2},
				{Kind: driver.ItemInsert, ID: 4, Parent: 3},
				{Kind: driver.ItemInsert, ID: 5, Parent: 3},
				frame(1, 0, 0, 500, 500),
				frame(2, 50, 50, 240, 140),
				frame(3, 40, 40, 160, 40),
				frame(4, 0, 0, 160, 12),
				frame(5, 0, 20, 160, 12),
				{Kind: driver.ItemViewProps, ID: 2, ViewProps: &driver.ViewProps{SelectionArea: true}},
				{Kind: driver.ItemEvents, ID: 2, Events: 1 << driver.EventSelectionChange},
				{Kind: driver.ItemText, ID: 4, Text: &driver.TextContent{Text: at1.Text, Layout: l1, Content: driver.Bounds{Size: driver.Size{Width: 160, Height: 12}}}},
				{Kind: driver.ItemText, ID: 5, Text: &driver.TextContent{Text: at2.Text, Layout: l2, Content: driver.Bounds{Size: driver.Size{Width: 160, Height: 12}}}},
			}
			if tc.areaStyle != nil {
				items = append(items, driver.MountItem{Kind: driver.ItemViewStyle, ID: 2, ViewStyle: tc.areaStyle})
			}
			if tc.wrapStyle != nil {
				items = append(items, driver.MountItem{Kind: driver.ItemViewStyle, ID: 3, ViewStyle: tc.wrapStyle})
			}
			m.mount(&driver.MountBatch{Root: 1, Items: items})

			// Helper: map a text's local point to page coordinates where it is drawn.
			drawn := func(id driver.NodeID, x, y driver.Points) driver.Point {
				return m.outOfView(m.view(id), driver.Point{X: x, Y: y})
			}

			// 1. Long-press on drawn "beta" (center at local x=40, y=6 of text 4).
			betaPage := drawn(4, 40, 6)
			m.press(2, driver.EventLongPress, betaPage)
			if len(h.events) == 0 || h.events[len(h.events)-1].Text != "beta" {
				t.Fatalf("long press at drawn beta %v selected %+v, want %q", betaPage, h.events, "beta")
			}
			if m.selecting == nil || len(m.selecting.Texts) != 2 || m.selecting.Texts[0].Plane == nil {
				t.Fatalf("selecting texts missing Plane: %+v", m.selecting)
			}

			// 2. Verify CaretBounds agrees with drawn page caret box.
			startPos, endPos, ok := m.selecting.Model.Bounds()
			if !ok {
				t.Fatal("selection missing bounds")
			}
			cbStart, ok := m.selecting.CaretBounds(startPos)
			if !ok {
				t.Fatal("CaretBounds(start) returned false")
			}
			wantTop := drawn(4, 30, 0)
			wantBot := drawn(4, 30, 12)
			wantBox, _ := driver.PointBounds([4]driver.Point{wantTop, wantTop, wantBot, wantBot})
			if !nearPoint(cbStart.Origin, wantBox.Origin) || math.Abs(float64(cbStart.Size.Width-wantBox.Size.Width)) > 0.05 || math.Abs(float64(cbStart.Size.Height-wantBox.Size.Height)) > 0.05 {
				t.Fatalf("CaretBounds(start) = %+v, want %+v", cbStart, wantBox)
			}
			_ = endPos

			// 3. Verify emitted sh handle op matches drawn caret in area's padding box.
			areaID, sh := lastSH(t, h)
			if areaID != 2 {
				t.Fatalf("sh area ID = %d, want 2", areaID)
			}
			if tc.wantStart != nil {
				assertNearSlice(t, "sh.s", sh.S, tc.wantStart, 0.05)
				assertNearSlice(t, "sh.e", sh.E, tc.wantEnd, 0.05)
			} else {
				// Rotated 30°: verify handle angle is 30° and height is 12.
				if len(sh.S) != 4 || math.Abs(sh.S[2]-12) > 0.05 || math.Abs(sh.S[3]-30) > 0.05 {
					t.Fatalf("rotated 30 sh.s = %v, want height 12 angle 30", sh.S)
				}
			}

			// 4. selectionContains is true at drawn "beta" and false outside drawn text.
			if !m.selectionContains(betaPage) {
				t.Fatalf("selectionContains(%v) = false, want true", betaPage)
			}
			if m.selectionContains(driver.Point{X: 1, Y: 1}) {
				t.Fatal("selectionContains((1,1)) = true, want false")
			}

			// 5. Drag (Follow) into drawn "epsilon" on text 5 (local x=45, y=6).
			epsPage := drawn(5, 45, 6)
			m.touch(2, 10, driver.GestureChanged, []finger{{id: 1, page: epsPage}}, nil, 50*time.Millisecond)
			m.touch(2, 11, driver.GestureEnded, []finger{{id: 1, page: epsPage}}, nil, 80*time.Millisecond)
			last := h.events[len(h.events)-1]
			if last.Text != "beta gamma\ndelta epsilon" {
				t.Fatalf("drag to drawn epsilon selected %q, want %q", last.Text, "beta gamma\ndelta epsilon")
			}

			// 6. Drag the end handle from drawn end of "epsilon" (local x=65, y=6 of text 5)
			//    back to drawn end of "gamma" (local x=80, y=6 of text 4).
			endBefore := drawn(5, 65, 6)
			endTarget := drawn(4, 80, 6)
			m.selectionHandle(2, 1, driver.GestureBegan, endBefore)
			m.selectionHandle(2, 1, driver.GestureChanged, endTarget)
			m.selectionHandle(2, 1, driver.GestureEnded, endTarget)
			last = h.events[len(h.events)-1]
			if last.Text != "beta gamma" {
				t.Fatalf("after end handle drag selected %q, want %q", last.Text, "beta gamma")
			}

			// 7. Drag the start handle from drawn start of "beta" (local x=30, y=6)
			//    left to drawn start of "alpha" (local x=0, y=6).
			startBefore := drawn(4, 30, 6)
			startTarget := drawn(4, 0, 6)
			m.selectionHandle(2, 0, driver.GestureBegan, startBefore)
			m.selectionHandle(2, 0, driver.GestureChanged, startTarget)
			m.selectionHandle(2, 0, driver.GestureEnded, startTarget)
			last = h.events[len(h.events)-1]
			if last.Text != "alpha beta gamma" {
				t.Fatalf("after start handle drag selected %q, want %q", last.Text, "alpha beta gamma")
			}

			// 8. Tapping on drawn selection keeps it; tapping outside clears it.
			m.touch(2, 20, driver.GestureBegan, []finger{{id: 2, page: betaPage}}, nil, 100*time.Millisecond)
			if m.selecting == nil {
				t.Fatal("touch inside drawn selection cleared it")
			}
			m.touch(1, 21, driver.GestureBegan, []finger{{id: 3, page: driver.Point{X: 1, Y: 1}}}, nil, 120*time.Millisecond)
			if m.selecting != nil {
				t.Fatal("touch outside drawn selection did not clear it")
			}
		})
	}
}

func TestSelectionScaledInScrolledViewAndScrollUpdatesHandles(t *testing.T) {
	h := &fakeHost{}
	m := newMounter(h)
	te := NewTextEngine(&approx{})
	at := plain("alpha beta gamma")
	l := te.Prepare(at).Layout(driver.Size{Width: 160, Height: 12})

	m.mount(&driver.MountBatch{Root: 1, Items: []driver.MountItem{
		{Kind: driver.ItemCreate, ID: 1, View: driver.KindView},
		{Kind: driver.ItemCreate, ID: 2, View: driver.KindView},
		{Kind: driver.ItemCreate, ID: 3, View: driver.KindScroll},
		{Kind: driver.ItemCreate, ID: 4, View: driver.KindView},
		{Kind: driver.ItemCreate, ID: 5, View: driver.KindText},
		{Kind: driver.ItemInsert, ID: 2, Parent: 1},
		{Kind: driver.ItemInsert, ID: 3, Parent: 2},
		{Kind: driver.ItemInsert, ID: 4, Parent: 3},
		{Kind: driver.ItemInsert, ID: 5, Parent: 4},
		frame(1, 0, 0, 400, 400),
		frame(2, 20, 20, 360, 200),
		frame(3, 0, 0, 360, 200),
		frame(4, 100, 200, 160, 20),
		frame(5, 0, 0, 160, 12),
		{Kind: driver.ItemViewProps, ID: 2, ViewProps: &driver.ViewProps{SelectionArea: true}},
		{Kind: driver.ItemViewStyle, ID: 4, ViewStyle: &driver.ViewStyle{Opacity: 1, Transform: driver.Transform{Scale: 1.5}}},
		{Kind: driver.ItemEvents, ID: 2, Events: 1 << driver.EventSelectionChange},
		{Kind: driver.ItemText, ID: 5, Text: &driver.TextContent{Text: at.Text, Layout: l, Content: driver.Bounds{Size: driver.Size{Width: 160, Height: 12}}}},
	}})

	// Scroll down by 120pt so the scaled wrapper sits inside the viewport.
	m.scrolled(3, driver.Point{Y: 120})

	// Long-press on drawn "gamma" (local x=65, y=6 of text 5).
	gammaPage := m.outOfView(m.view(5), driver.Point{X: 65, Y: 6})
	m.press(2, driver.EventLongPress, gammaPage)
	if len(h.events) == 0 || h.events[len(h.events)-1].Text != "gamma" {
		t.Fatalf("long press in scrolled+scaled view = %+v, want gamma", h.events)
	}
	_, shBefore := lastSH(t, h)
	if math.Abs(shBefore.S[2]-18) > 0.05 {
		t.Fatalf("scaled handle height = %v, want 18", shBefore.S[2])
	}

	// Scrolling by another 30pt moves the rendered handles up by 30pt in area coordinates.
	m.scrolled(3, driver.Point{Y: 150})
	_, shAfter := lastSH(t, h)
	if math.Abs((shBefore.S[1]-shAfter.S[1])-30) > 0.05 {
		t.Fatalf("scroll did not move start handle by 30pt: before=%v after=%v", shBefore.S, shAfter.S)
	}
	if math.Abs((shBefore.E[1]-shAfter.E[1])-30) > 0.05 {
		t.Fatalf("scroll did not move end handle by 30pt: before=%v after=%v", shBefore.E, shAfter.E)
	}

	// Dragging the start handle after scrolling still maps to the scrolled+scaled plane.
	startNow := m.outOfView(m.view(5), driver.Point{X: 55, Y: 6})
	betaStart := m.outOfView(m.view(5), driver.Point{X: 30, Y: 6})
	m.selectionHandle(2, 0, driver.GestureBegan, startNow)
	m.selectionHandle(2, 0, driver.GestureChanged, betaStart)
	m.selectionHandle(2, 0, driver.GestureEnded, betaStart)
	if got := h.events[len(h.events)-1].Text; got != "beta gamma" {
		t.Fatalf("after scroll handle drag selected %q, want %q", got, "beta gamma")
	}
}

func TestSelectionAnimatedAndCollapsedTextPlanes(t *testing.T) {
	h := &fakeHost{}
	m := newMounter(h)
	clock := time.Duration(0)
	m.clock = func() time.Duration { return clock }
	te := NewTextEngine(&approx{})
	at1 := plain("alpha beta")
	l1 := te.Prepare(at1).Layout(driver.Size{Width: 100, Height: 12})
	at2 := plain("hidden word")
	l2 := te.Prepare(at2).Layout(driver.Size{Width: 100, Height: 12})

	m.mount(&driver.MountBatch{Root: 1, Items: []driver.MountItem{
		{Kind: driver.ItemCreate, ID: 1, View: driver.KindView},
		{Kind: driver.ItemCreate, ID: 2, View: driver.KindView},
		{Kind: driver.ItemCreate, ID: 3, View: driver.KindText},
		{Kind: driver.ItemCreate, ID: 4, View: driver.KindText},
		{Kind: driver.ItemInsert, ID: 2, Parent: 1},
		{Kind: driver.ItemInsert, ID: 3, Parent: 2},
		{Kind: driver.ItemInsert, ID: 4, Parent: 2},
		frame(1, 0, 0, 400, 200),
		frame(2, 10, 10, 380, 180),
		frame(3, 0, 0, 100, 12),
		frame(4, 0, 0, 100, 12),
		{Kind: driver.ItemViewProps, ID: 2, ViewProps: &driver.ViewProps{SelectionArea: true}},
		// Text 3 shifts by keyframe TranslateX: 0 -> 100pt over 200ms.
		{Kind: driver.ItemViewStyle, ID: 3, ViewStyle: &driver.ViewStyle{
			Opacity: 1,
			Animation: driver.KeyframeAnimation{
				Keyframes: driver.CustomKeyframes(
					driver.KeyframeStep{Offset: 0, TranslateX: 0},
					driver.KeyframeStep{Offset: 1, TranslateX: 1.0},
				),
				Duration:   200 * time.Millisecond,
				Iterations: 1,
				Fill:       driver.FillForwards,
			},
		}},
		// Text 4 is collapsed (Scale 0) at the same layout position and must not capture hits.
		{Kind: driver.ItemViewStyle, ID: 4, ViewStyle: &driver.ViewStyle{
			Opacity:   1,
			Transform: driver.Transform{Scale: 0, ScaleX: 0, ScaleY: 0},
			Animation: driver.KeyframeAnimation{
				Keyframes: driver.CustomKeyframes(
					driver.KeyframeStep{Offset: 0, Scale: 0},
					driver.KeyframeStep{Offset: 1, Scale: 0},
				),
				Duration:   200 * time.Millisecond,
				Iterations: 1,
				Fill:       driver.FillBoth,
			},
		}},
		{Kind: driver.ItemEvents, ID: 2, Events: 1 << driver.EventSelectionChange},
		{Kind: driver.ItemText, ID: 3, Text: &driver.TextContent{Text: at1.Text, Layout: l1, Content: driver.Bounds{Size: driver.Size{Width: 100, Height: 12}}}},
		{Kind: driver.ItemText, ID: 4, Text: &driver.TextContent{Text: at2.Text, Layout: l2, Content: driver.Bounds{Size: driver.Size{Width: 100, Height: 12}}}},
	}})

	// At t=100ms, text 3 is shifted +50pt in X: "beta" (local x=30..50) is drawn at page x=10+50+30..10+50+50 = 90..110.
	clock = 100 * time.Millisecond
	m.press(2, driver.EventLongPress, driver.Point{X: 100, Y: 16})
	if len(h.events) == 0 || h.events[len(h.events)-1].Text != "beta" {
		t.Fatalf("mid-animation long press selected %+v, want beta", h.events)
	}
	_, sh1 := lastSH(t, h)
	assertNearSlice(t, "sh.s at 100ms", sh1.S, []float64{80, 0, 12}, 0.5)

	// At t=200ms, text 3 reaches +100pt; ticking updates the handle position in area coordinates.
	clock = 200 * time.Millisecond
	m.tick(clock)
	_, sh2 := lastSH(t, h)
	assertNearSlice(t, "sh.s at 200ms", sh2.S, []float64{130, 0, 12}, 0.5)
}

func TestStandaloneSelectableTransformedText(t *testing.T) {
	h := &fakeHost{}
	m := newMounter(h)
	te := NewTextEngine(&approx{})
	at := plain("copy this")
	l := te.Prepare(at).Layout(driver.Size{Width: 100, Height: 12})

	m.mount(&driver.MountBatch{Root: 1, Items: []driver.MountItem{
		{Kind: driver.ItemCreate, ID: 1, View: driver.KindView},
		{Kind: driver.ItemCreate, ID: 2, View: driver.KindText},
		{Kind: driver.ItemInsert, ID: 2, Parent: 1},
		frame(1, 0, 0, 300, 300),
		frame(2, 50, 50, 100, 12),
		{Kind: driver.ItemViewProps, ID: 2, ViewProps: &driver.ViewProps{Selectable: driver.SelectableOn}},
		{Kind: driver.ItemViewStyle, ID: 2, ViewStyle: &driver.ViewStyle{Opacity: 1, Transform: driver.Transform{Scale: 2, TranslateX: 30}}},
		{Kind: driver.ItemEvents, ID: 2, Events: 1 << driver.EventSelectionChange},
		{Kind: driver.ItemText, ID: 2, Text: &driver.TextContent{Text: at.Text, Layout: l, Content: driver.Bounds{Size: driver.Size{Width: 100, Height: 12}}}},
	}})

	// Long-press on drawn "this" (local x=35, y=6 of text 2).
	thisPage := m.outOfView(m.view(2), driver.Point{X: 35, Y: 6})
	m.press(2, driver.EventLongPress, thisPage)
	if len(h.events) != 1 || h.events[0].ID != 2 || h.events[0].Text != "this" {
		t.Fatalf("standalone transformed text = %+v, want this", h.events)
	}
	// Handles live on view 2 itself, so they stay in view 2's padding box (x=25..45, y=0, h=12).
	_, sh := lastSH(t, h)
	assertNearSlice(t, "standalone sh.s", sh.S, []float64{25, 0, 12}, 0.05)
	assertNearSlice(t, "standalone sh.e", sh.E, []float64{45, 0, 12}, 0.05)
}

func TestSelectionScrollInsideScaledAreaAndModalInScroll(t *testing.T) {
	te := NewTextEngine(&approx{})
	at := plain("alpha beta gamma")
	l := te.Prepare(at).Layout(driver.Size{Width: 160, Height: 12})

	t.Run("scrolled child inside scaled area", func(t *testing.T) {
		h := &fakeHost{}
		m := newMounter(h)
		m.mount(&driver.MountBatch{Root: 1, Items: []driver.MountItem{
			{Kind: driver.ItemCreate, ID: 1, View: driver.KindView},
			{Kind: driver.ItemCreate, ID: 2, View: driver.KindView},
			{Kind: driver.ItemCreate, ID: 3, View: driver.KindScroll},
			{Kind: driver.ItemCreate, ID: 4, View: driver.KindText},
			{Kind: driver.ItemInsert, ID: 2, Parent: 1},
			{Kind: driver.ItemInsert, ID: 3, Parent: 2},
			{Kind: driver.ItemInsert, ID: 4, Parent: 3},
			frame(1, 0, 0, 500, 500),
			frame(2, 50, 50, 200, 100),
			frame(3, 0, 0, 200, 100),
			frame(4, 10, 80, 160, 12),
			{Kind: driver.ItemViewProps, ID: 2, ViewProps: &driver.ViewProps{SelectionArea: true}},
			{Kind: driver.ItemViewStyle, ID: 2, ViewStyle: &driver.ViewStyle{Opacity: 1, Transform: driver.Transform{Scale: 2}}},
			{Kind: driver.ItemEvents, ID: 2, Events: 1 << driver.EventSelectionChange},
			{Kind: driver.ItemText, ID: 4, Text: &driver.TextContent{Text: at.Text, Layout: l, Content: driver.Bounds{Size: driver.Size{Width: 160, Height: 12}}}},
		}})

		m.scrolled(3, driver.Point{Y: 60})
		// Drawn center of "beta" (local x=40, y=6 of text 4).
		betaPage := m.outOfView(m.view(4), driver.Point{X: 40, Y: 6})
		m.press(2, driver.EventLongPress, betaPage)
		if len(h.events) == 0 || h.events[len(h.events)-1].Text != "beta" {
			t.Fatalf("long press in scroll inside scaled area = %+v, want beta", h.events)
		}
		// In area's padding box (before area's Scale(2)): text is at (10, 80-60) = (10, 20), "beta" is x=30..50 -> (40..60, 20, h=12).
		_, sh := lastSH(t, h)
		assertNearSlice(t, "sh.s", sh.S, []float64{40, 20, 12}, 0.05)
		assertNearSlice(t, "sh.e", sh.E, []float64{60, 20, 12}, 0.05)

		// Dragging the end handle to drawn end of "gamma" (local x=80, y=6).
		endBefore := m.outOfView(m.view(4), driver.Point{X: 50, Y: 6})
		endTarget := m.outOfView(m.view(4), driver.Point{X: 80, Y: 6})
		m.selectionHandle(2, 1, driver.GestureBegan, endBefore)
		m.selectionHandle(2, 1, driver.GestureChanged, endTarget)
		m.selectionHandle(2, 1, driver.GestureEnded, endTarget)
		if got := h.events[len(h.events)-1].Text; got != "beta gamma" {
			t.Fatalf("after handle drag selected %q, want %q", got, "beta gamma")
		}
	})

	t.Run("modal inside scrolled parent ignores outer scroll", func(t *testing.T) {
		h := &fakeHost{}
		m := newMounter(h)
		m.mount(&driver.MountBatch{Root: 1, Items: []driver.MountItem{
			{Kind: driver.ItemCreate, ID: 1, View: driver.KindScroll},
			{Kind: driver.ItemCreate, ID: 2, View: driver.KindModal},
			{Kind: driver.ItemCreate, ID: 3, View: driver.KindView},
			{Kind: driver.ItemCreate, ID: 4, View: driver.KindText},
			{Kind: driver.ItemInsert, ID: 2, Parent: 1},
			{Kind: driver.ItemInsert, ID: 3, Parent: 2},
			{Kind: driver.ItemInsert, ID: 4, Parent: 3},
			frame(1, 0, 0, 400, 400),
			frame(2, 20, 30, 300, 200),
			frame(3, 10, 10, 200, 100),
			frame(4, 0, 0, 160, 12),
			{Kind: driver.ItemViewProps, ID: 3, ViewProps: &driver.ViewProps{SelectionArea: true}},
			{Kind: driver.ItemViewStyle, ID: 2, ViewStyle: &driver.ViewStyle{Opacity: 1, Transform: driver.Transform{TranslateX: 40}}},
			{Kind: driver.ItemEvents, ID: 3, Events: 1 << driver.EventSelectionChange},
			{Kind: driver.ItemText, ID: 4, Text: &driver.TextContent{Text: at.Text, Layout: l, Content: driver.Bounds{Size: driver.Size{Width: 160, Height: 12}}}},
		}})

		m.scrolled(1, driver.Point{Y: 200})
		// Modal is at page (20+40, 30) = (60, 30), area at (70, 40), unaffected by scroll 1's Y=200.
		betaPage := driver.Point{X: 70 + 40, Y: 40 + 6}
		m.press(3, driver.EventLongPress, betaPage)
		if len(h.events) == 0 || h.events[len(h.events)-1].Text != "beta" {
			t.Fatalf("modal long press = %+v, want beta", h.events)
		}
		_, sh := lastSH(t, h)
		assertNearSlice(t, "modal sh.s", sh.S, []float64{30, 0, 12}, 0.05)
		assertNearSlice(t, "modal sh.e", sh.E, []float64{50, 0, 12}, 0.05)
	})
}
