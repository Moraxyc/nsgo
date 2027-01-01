package datatable

import (
	"math"
	"runtime"
	"slices"
	"strings"
	"testing"

	"github.com/nsgo-dev/nsgo/base/internal/window"
	"github.com/nsgo-dev/nsgo/core"
)

func TestTableAxisScalesHugeContent(t *testing.T) {
	small := tableAxis{10_000, 500}
	if small.scaled() || small.contentOffset(1234) != 1234 || small.scrollPoints(1234.5) != 1234.5 {
		t.Fatal("small content is scaled")
	}
	huge := tableAxis{240_000_000, 600}
	if !huge.scaled() || huge.extent() != maxExtent {
		t.Fatal("huge content is not scaled")
	}
	if end := huge.contentOffset(maxExtent - 600); math.Abs(end-(240_000_000-600)) > 1 {
		t.Fatalf("the scroll view's end is %v, want the content's", end)
	}
	// A million rows of 32 points: scroll points never stop short of a row.
	rows := tableAxis{32_000_000, 540}
	for _, row := range []int{1, 7, 499_999, 500_000, 777_777, 999_983} {
		top := float64(row) * 32
		at := rows.contentOffset(float64(rows.scrollPoints(top)))
		if at < top-1e-6 || at >= top+32 {
			t.Errorf("row %d: scrolled to %v", row, at)
		}
	}
	a := tableAxis{1000, 100}
	for _, c := range [][4]float64{{50, 60, 90, 50}, {50, 20, 40, 20}, {50, 140, 170, 70}, {50, 60, 400, 60}} {
		if got := a.reveal(c[0], c[1], c[2]); got != c[3] {
			t.Errorf("reveal(%v) = %v, want %v", c[:3], got, c[3])
		}
	}
}

func TestTableAxisSlidingWindow(t *testing.T) {
	// Unscaled tables use their exact height with origin 0.
	small := tableAxis{10_000, 500}
	if small.windowExtent() != 10_000 || small.maxOrigin() != 0 {
		t.Fatalf("unscaled window = %v maxOrigin = %v", small.windowExtent(), small.maxOrigin())
	}
	if _, _, ok := small.rebase(0, 9000); ok {
		t.Fatal("unscaled axis should not rebase")
	}

	// Scaled tables (1,000,000 rows of 28 pt = 28,000,000 pt) keep a 1:1 sliding window.
	huge := tableAxis{28_000_000, 600}
	if huge.windowExtent() != windowExtent || huge.maxOrigin() != 27_000_000 {
		t.Fatalf("scaled window = %v maxOrigin = %v", huge.windowExtent(), huge.maxOrigin())
	}
	// Normal scrolling within the safe interior never rebases.
	if _, _, ok := huge.rebase(0, 40); ok {
		t.Fatal("40 pt scroll from top should not rebase")
	}
	// Scrolling past windowExtent - windowMargin shifts the origin while keeping contentAt invariant.
	next, shift, ok := huge.rebase(0, 850_000)
	if !ok || shift <= 0 || huge.contentAt(next, 850_000-shift) != 850_000 {
		t.Fatalf("rebase(0, 850000) = (%v, %v, %v), want invariant content 850000", next, shift, ok)
	}
	// Jumping far away centers the window around target; jumping nearby stays in the window.
	origin, scroll, jumped := huge.jump(0, 14_000_000)
	if !jumped || huge.contentAt(origin, scroll) != 14_000_000 {
		t.Fatalf("jump(0, 14M) = (%v, %v, %v)", origin, scroll, jumped)
	}
	origin2, scroll2, jumped2 := huge.jump(origin, 14_000_200)
	if jumped2 || origin2 != origin || scroll2 != scroll+200 {
		t.Fatalf("nearby jump = (%v, %v, %v), want same origin and +200", origin2, scroll2, jumped2)
	}
	// Near the end, origin pins to maxOrigin so the bottom edge stops and bounces natively.
	endOrigin, endScroll, _ := huge.jump(0, 28_000_000-600)
	if endOrigin != huge.maxOrigin() || endScroll != windowExtent-600 {
		t.Fatalf("end jump = (%v, %v), want (%v, %v)", endOrigin, endScroll, huge.maxOrigin(), windowExtent-600)
	}
}

func spec(w float32, fixed bool) columnSpec {
	return columnSpec{width: w, min: 20, max: 400, fixed: fixed}
}

// Columns fixed at the right close the order, outside the scrolling ones,
// and move only among themselves.
func TestTableColumnsFixedAtTheRight(t *testing.T) {
	right := columnSpec{width: 50, min: 20, max: 400, fixed: true, right: true}
	c := newTableColumns([]columnSpec{right, spec(100, false), spec(60, true), spec(80, false)})
	if !slices.Equal(c.order, []int{2, 1, 3, 0}) || c.right != 1 || c.rightWidth() != 50 || c.scrollWidth() != 180 {
		t.Fatalf("order %v, right %d %v, scrolling %v", c.order, c.right, c.rightWidth(), c.scrollWidth())
	}
	// A view of 100 between them: the right column at 160 in the view,
	// whatever the scroll.
	for _, x := range [][3]float64{{30, 0, 0}, {70, 0, 1}, {100, 90, 2}, {170, 0, 3}, {170, 500, 3}, {155, 120, -1}} {
		if got := c.displayAt(x[0], x[1], 100); got != int(x[2]) {
			t.Errorf("displayAt(%v, %v) = %d, want %v", x[0], x[1], got, x[2])
		}
	}
	if a, b := c.visible(0, 1000); a != 1 || b != 3 {
		t.Errorf("visible = %d..%d, want the scrolling columns alone", a, b)
	}
	if c.moveTo(3, 1) || c.moveTo(1, 3) || !c.moveTo(1, 2) {
		t.Error("columns moved across the right's edge, or not within the scrolling ones")
	}
}

func TestTableColumns(t *testing.T) {
	c := newTableColumns([]columnSpec{spec(100, false), spec(60, true), spec(80, false), spec(120, false)})
	if !slices.Equal(c.order, []int{1, 0, 2, 3}) || c.fixedWidth() != 60 || c.total() != 360 || c.start(2) != 160 {
		t.Fatalf("order %v, fixed %v, total %v: fixed columns lead", c.order, c.fixedWidth(), c.total())
	}
	for _, x := range [][3]float64{{30, 0, 0}, {30, 90, 0}, {70, 0, 1}, {100, 90, 2}, {400, 0, -1}} {
		if got := c.displayAt(x[0], x[1], 1e9); got != int(x[2]) {
			t.Errorf("displayAt(%v, %v) = %d, want %v", x[0], x[1], got, x[2])
		}
	}
	for _, v := range [][4]float64{{60, 150, 1, 2}, {100, 200, 1, 3}, {0, 1000, 1, 4}, {500, 600, 4, 4}} {
		if a, b := c.visible(v[0], v[1]); a != int(v[2]) || b != int(v[3]) {
			t.Errorf("visible(%v, %v) = %d..%d", v[0], v[1], a, b)
		}
	}
	if !c.setWidth(0, 1000) || c.width(0) != 400 || c.start(2) != 460 || c.setWidth(0, 400) {
		t.Errorf("resizing clamps and moves the columns after it")
	}
	m := newTableColumns([]columnSpec{spec(10, true), spec(10, true), spec(30, false), spec(40, false), spec(50, false)})
	if m.moveTo(0, 3) || !m.moveTo(0, 1) || !m.moveTo(2, 4) || !slices.Equal(m.order, []int{1, 0, 3, 4, 2}) {
		t.Errorf("columns move within their zone: %v", m.order)
	}
	c.moveTo(1, 3)
	before := slices.Clone(c.order)
	next := c.updated([]columnSpec{spec(100, false), spec(60, true), spec(80, false), spec(120, false)}, func(d int) int { return d })
	if !slices.Equal(next.order, before) {
		t.Errorf("an update lost the order the user moved: %v, want %v", next.order, before)
	}
	// The user moved b behind d; what the app adds after a, after b and first goes there.
	moved := newTableColumns([]columnSpec{spec(10, false), spec(20, false), spec(30, false), spec(40, false)})
	moved.moveTo(1, 3)
	old := []int{-1, 0, -1, -1, 1, -1, 2, 3}
	grown := moved.updated(slices.Repeat([]columnSpec{spec(50, false)}, len(old)), func(d int) int { return old[d] })
	if want := []int{0, 1, 2, 3, 6, 7, 4, 5}; !slices.Equal(grown.order, want) {
		t.Errorf("new columns after a move show as %v, want %v", grown.order, want)
	}
	big := newTableColumns(slices.Repeat([]columnSpec{spec(100, false)}, 1_000_000))
	if a, b := big.visible(55_000_050, 55_000_350); a != 550_000 || b != 550_004 {
		t.Errorf("a million columns: visible %d..%d", a, b)
	}
}

func TestTableColumnsIgnoreNaNWidth(t *testing.T) {
	c := newTableColumns([]columnSpec{spec(100, false), spec(80, false), spec(120, false)})
	width, total := c.width(1), c.total()
	if c.setWidth(1, float32(math.NaN())) {
		t.Fatal("setWidth(NaN) reported a change")
	}
	if c.width(1) != width || c.total() != total || math.IsNaN(c.start(2)) {
		t.Fatalf("after setWidth(NaN): width=%v total=%v start(2)=%v, want %v %v", c.width(1), c.total(), c.start(2), width, total)
	}
	nan := core.Points(math.NaN())
	col := Column{Key: "x", Width: nan, MinWidth: nan, MaxWidth: nan}
	s := col.spec()
	if s.width != tableColumnWidth || s.min != tableMinWidth || s.max != tableMaxWidth {
		t.Fatalf("NaN Column.spec() = %+v, want defaults (%v, %v, %v)", s, tableColumnWidth, tableMinWidth, tableMaxWidth)
	}
	if cols := newTableColumns([]columnSpec{s}); math.IsNaN(cols.total()) || cols.width(0) != tableColumnWidth {
		t.Fatalf("NaN column produced width=%v total=%v", cols.width(0), cols.total())
	}
}

func TestStreakClicksCountsPressesOfOneTarget(t *testing.T) {
	at := func(row, col int) tableHit { return tableHit{row: row, col: col} }
	r3, r4 := at(3, 0), at(4, 0)
	first := streakClicks(false, tableHit{}, 0, r3, 1)
	if first != 1 {
		t.Fatalf("first click = %d, want 1", first)
	}
	if got := streakClicks(true, r3, first, r4, 2); got != 1 {
		t.Errorf("row 3 then row 4 = %d, want 1", got)
	}
	if got := streakClicks(true, r3, first, at(3, 1), 2); got != 1 {
		t.Errorf("another cell in the same row = %d, want 1", got)
	}
	if got := streakClicks(true, r3, first, r3, 2); got != 2 {
		t.Errorf("same cell twice = %d, want 2", got)
	}
	if got := streakClicks(true, r3, 2, r3, 3); got != 3 {
		t.Errorf("same cell thrice = %d, want 3", got)
	}
	// Row 3, row 4, row 4: the third press is row 4's second.
	if got := streakClicks(true, r4, 1, r4, 3); got != 2 {
		t.Errorf("row 3 -> row 4 -> row 4 = %d, want 2", got)
	}
	// A column title and the body below rows differ; a row header and a cell differ.
	title := tableHit{row: -1, col: 0, header: true}
	if got := streakClicks(true, title, 1, at(-1, 0), 2); got != 1 {
		t.Errorf("title then empty body = %d, want 1", got)
	}
	lead := tableHit{row: 3, col: -1, lead: true}
	if got := streakClicks(true, lead, 1, r3, 2); got != 1 {
		t.Errorf("row header then cell = %d, want 1", got)
	}
	// Non-pointer presses (clicks == 0) return 0 and do not disturb a streak.
	tbl := &dataTable{}
	if got := tbl.clicksOn(r3, 1); got != 1 {
		t.Fatalf("clicksOn(r3, 1) = %d, want 1", got)
	}
	if got := tbl.clicksOn(r4, 0); got != 0 {
		t.Fatalf("clicksOn(r4, 0) = %d, want 0", got)
	}
	if got := tbl.clicksOn(r3, 2); got != 2 {
		t.Fatalf("clicksOn(r3, 2) after non-pointer press = %d, want 2", got)
	}
}

func TestTableNav(t *testing.T) {
	rows := tableNav{sel: selectable{rows: true}, rows: 10, columns: []int{2, 0, 1}, page: 4}
	row := func(r int) tableSel { return tableSel{kind: selRow, row: r} }
	check := func(n tableNav, from tableSel, m tableMove, want tableSel) {
		t.Helper()
		if got, _ := n.step(from, m); got != want {
			t.Errorf("step(%v, %v) = %v, want %v", from, m, got, want)
		}
	}
	check(rows, tableSel{}, moveDown, row(0))
	check(rows, row(3), moveUp, row(2))
	check(rows, row(0), moveUp, row(0))
	check(rows, row(3), movePageDown, row(7))
	check(rows, row(8), movePageDown, row(9))
	check(rows, row(5), moveLast, row(9))
	rows.wrap = true
	check(rows, row(0), moveUp, row(9))
	cols := tableNav{sel: selectable{columns: true}, rows: 10, columns: []int{2, 0, 1}}
	check(cols, tableSel{}, moveRight, tableSel{kind: selColumn, col: 2})
	check(cols, tableSel{kind: selColumn, col: 2}, moveRight, tableSel{kind: selColumn, col: 0})
	cells := tableNav{sel: selectable{cells: true}, rows: 10, columns: []int{2, 0, 1}}
	check(cells, tableSel{}, moveDown, tableSel{kind: selCell, row: 0, col: 2})
	check(cells, tableSel{kind: selCell, row: 3, col: 0}, moveRight, tableSel{kind: selCell, row: 3, col: 1})
	check(cells, tableSel{kind: selCell, row: 3, col: 0}, moveDown, tableSel{kind: selCell, row: 4, col: 0})
}

// Shift moves a range's end as the key alone moves a cell, never wrapping,
// and an end back at the start is that cell again.
func TestTableNavExtendsCellRanges(t *testing.T) {
	cells := tableNav{sel: selectable{cells: true}, rows: 5, columns: []int{2, 0, 1}, page: 2, wrap: true}
	check := func(from tableSel, m tableMove, want tableSel) {
		t.Helper()
		if got, ok := cells.extend(from, m); !ok || got != want {
			t.Errorf("extend(%v, %v) = %v, %v, want %v", from, m, got, ok, want)
		}
	}
	cell := func(r, c int) tableSel { return tableSel{kind: selCell, row: r, col: c} }
	check(cell(1, 0), moveDown, cellRange(1, 0, 2, 0))
	check(cellRange(1, 0, 2, 0), moveRight, cellRange(1, 0, 2, 1))
	// Back over the start, the range turns the other way.
	check(cellRange(1, 0, 1, 1), moveLeft, cell(1, 0))
	check(cell(1, 0), moveLeft, cellRange(1, 0, 1, 2))
	// The end stops at the edges.
	check(cellRange(1, 0, 4, 1), moveDown, cellRange(1, 0, 4, 1))
	check(cellRange(1, 0, 1, 2), moveLeft, cellRange(1, 0, 1, 2))
	check(cell(1, 0), movePageDown, cellRange(1, 0, 3, 0))
	check(cell(1, 0), moveLast, cellRange(1, 0, 1, 1))
	if got := cellRange(1, 0, 3, 1); got.row != 1 || got.col != 0 {
		t.Errorf("a range's active cell is %d, %d, want its start", got.row, got.col)
	}
	// Without a cell or a range, or where cells do not select, Shift moves as
	// the key alone does.
	if _, ok := cells.extend(tableSel{kind: selRow, row: 1}, moveDown); ok {
		t.Error("extended a row")
	}
	rows := tableNav{sel: selectable{rows: true}, rows: 5, columns: []int{0}}
	if _, ok := rows.extend(cell(1, 0), moveDown); ok {
		t.Error("extended where cells do not select")
	}
	// A range in the display order [2 0 1] from column 2 to 0 holds 2 and 0.
	display := func(def int) int { return slices.Index([]int{2, 0, 1}, def) }
	r := cellRange(1, 2, 3, 0)
	if !r.rangeHas(2, 2, display) || !r.rangeHas(3, 0, display) || r.rangeHas(2, 1, display) || r.rangeHas(4, 0, display) {
		t.Error("the range holds the wrong cells")
	}
	if clampSel(cellRange(1, 0, 6, 1), selectable{cells: true}, 5, 3) != (tableSel{}) {
		t.Error("kept a range past the last row")
	}
}

func TestTableNavTabStepsCellsAndStopsAtEdges(t *testing.T) {
	cell := func(r, c int) tableSel { return tableSel{kind: selCell, row: r, col: c} }
	// Without cell selection, Tab and Shift+Tab do not move.
	rowsOnly := tableNav{sel: selectable{rows: true, columns: true}, rows: 2, columns: []int{0, 1}, wrap: true}
	if _, ok := rowsOnly.tab(tableSel{}, true); ok {
		t.Error("tab moved without cell selection")
	}
	if _, ok := rowsOnly.tab(tableSel{kind: selRow, row: 0}, false); ok {
		t.Error("shift+tab moved without cell selection")
	}
	// Empty table or no selectable columns.
	empty := tableNav{sel: selectable{cells: true}, rows: 0, columns: []int{0}}
	if _, ok := empty.tab(tableSel{}, true); ok {
		t.Error("tab moved on empty table")
	}
	noCols := tableNav{sel: selectable{cells: true}, rows: 2}
	if _, ok := noCols.tab(tableSel{}, true); ok {
		t.Error("tab moved with no selectable columns")
	}
	// wrap: true does not apply to Tab.
	n := tableNav{sel: selectable{cells: true, rows: true, columns: true}, rows: 2, columns: []int{2, 0, 1}, wrap: true}
	if got, ok := n.tab(tableSel{}, true); !ok || got != cell(0, 2) {
		t.Fatalf("tab(none, fwd) = %v, %v, want (0, 2)", got, ok)
	}
	if got, ok := n.tab(tableSel{}, false); !ok || got != cell(1, 1) {
		t.Fatalf("tab(none, back) = %v, %v, want (1, 1)", got, ok)
	}
	// Walk forward from first cell to past the last cell.
	cur := cell(0, 2)
	wantFwd := []tableSel{cell(0, 0), cell(0, 1), cell(1, 2), cell(1, 0), cell(1, 1)}
	for _, want := range wantFwd {
		next, ok := n.tab(cur, true)
		if !ok || next != want {
			t.Fatalf("tab(%v, fwd) = %v, %v, want %v", cur, next, ok, want)
		}
		cur = next
	}
	if _, ok := n.tab(cur, true); ok {
		t.Fatalf("tab(%v, fwd) did not stop at last cell", cur)
	}
	// Walk backward from last cell to before the first cell.
	wantBack := []tableSel{cell(1, 0), cell(1, 2), cell(0, 1), cell(0, 0), cell(0, 2)}
	for _, want := range wantBack {
		next, ok := n.tab(cur, false)
		if !ok || next != want {
			t.Fatalf("tab(%v, back) = %v, %v, want %v", cur, next, ok, want)
		}
		cur = next
	}
	if _, ok := n.tab(cur, false); ok {
		t.Fatalf("tab(%v, back) did not stop at first cell", cur)
	}
	// From a row or column selection.
	if got, ok := n.tab(tableSel{kind: selRow, row: 1}, true); !ok || got != cell(1, 2) {
		t.Errorf("tab(row 1, fwd) = %v, %v", got, ok)
	}
	if got, ok := n.tab(tableSel{kind: selRow, row: 1}, false); !ok || got != cell(1, 1) {
		t.Errorf("tab(row 1, back) = %v, %v", got, ok)
	}
	if _, ok := n.tab(tableSel{kind: selColumn, col: 2}, false); ok {
		t.Error("tab(first col, back) should stop at first cell")
	}
}

func TestRowWindowStaysWhileItCovers(t *testing.T) {
	w := window.New(4, 16)
	for _, c := range [][5]int{{100, 140, 1000, 80, 200}, {110, 150, 1000, 80, 200}, {141, 181, 1000, 121, 241},
		{100, 140, 1000, 40, 160}, {0, 40, 1000, 0, 120}, {960, 1000, 1000, 880, 1000}} {
		if a, b := w.Span(c[0], c[1], c[2]); a != c[3] || b != c[4] {
			t.Errorf("rows(%d..%d) = %d..%d, want %d..%d", c[0], c[1], a, b, c[3], c[4])
		}
	}
	// Slots: a window moved by k items gives k slots other items.
	if slotItem(0, 4, 2, 6) != 4 || slotItem(2, 4, 2, 6) != 2 || slotItem(1, 4, 2, 5) != -1 {
		t.Error("slots do not keep their items")
	}
}

func TestRowSelectionOperations(t *testing.T) {
	// Normalize unsorted, duplicate and out-of-bounds rows into coalesced spans.
	sel := normalizeRowSelection([]int{5, 2, -1, 3, 2, 10, 4, 8}, 10)
	if !slices.Equal(sel.spans, []rowSpan{{2, 6}, {8, 9}}) || sel.len() != 5 {
		t.Fatalf("normalized = %+v, want [{2 6} {8 9}] count 5", sel)
	}
	if !slices.Equal(sel.slice(), []int{2, 3, 4, 5, 8}) {
		t.Fatalf("slice = %v", sel.slice())
	}
	for row := -1; row <= 10; row++ {
		want := row >= 2 && row <= 5 || row == 8
		if sel.contains(row) != want {
			t.Fatalf("contains(%d) = %v, want %v", row, !want, want)
		}
	}

	// Fast-path normalization of already non-decreasing in-bounds rows.
	sorted := normalizeRowSelection([]int{0, 1, 1, 2, 5, 6}, 10)
	if !slices.Equal(sorted.spans, []rowSpan{{0, 3}, {5, 7}}) || sorted.len() != 5 {
		t.Fatalf("sorted normalized = %+v", sorted)
	}
	if !sorted.equalRows([]int{0, 1, 2, 5, 6}, 10) {
		t.Fatal("equalRows returned false for matching sorted rows")
	}
	if sorted.equalRows([]int{0, 1, 2, 5, 6}, 6) {
		t.Fatal("equalRows returned true when max row >= limit")
	}
	if sorted.equalRows([]int{0, 1, 3, 5, 6}, 10) {
		t.Fatal("equalRows returned true for mismatched rows")
	}

	// Range selection clamps anchor/row in either direction.
	if got := rangeSelection(5, 2, 10); !slices.Equal(got.spans, []rowSpan{{2, 6}}) || got.len() != 4 {
		t.Fatalf("rangeSelection(5, 2, 10) = %+v", got)
	}
	if got := rangeSelection(50, 2, 10); !slices.Equal(got.spans, []rowSpan{{2, 10}}) || got.len() != 8 {
		t.Fatalf("rangeSelection(50, 2, 10) = %+v", got)
	}
	if got := rangeSelection(50, 60, 10); got.len() != 0 {
		t.Fatalf("out-of-bounds rangeSelection = %+v, want empty", got)
	}

	// Toggle covers split, coalesce, edge shrink/extend, isolated add/remove.
	s := rangeSelection(1, 4, 10) // [1, 5)
	s = s.toggle(2, 10)           // split: [1,2), [3,5)
	if !slices.Equal(s.slice(), []int{1, 3, 4}) || len(s.spans) != 2 {
		t.Fatalf("after split: %+v", s)
	}
	s = s.toggle(2, 10) // coalesce back: [1,5)
	if !slices.Equal(s.spans, []rowSpan{{1, 5}}) || s.len() != 4 {
		t.Fatalf("after coalesce: %+v", s)
	}
	s = s.toggle(0, 10) // mergeNext: [0,5)
	s = s.toggle(5, 10) // mergePrev: [0,6)
	if !slices.Equal(s.spans, []rowSpan{{0, 6}}) || s.len() != 6 {
		t.Fatalf("after edge extends: %+v", s)
	}
	s = s.toggle(0, 10) // shrink front: [1,6)
	s = s.toggle(5, 10) // shrink back: [1,5)
	s = s.toggle(8, 10) // isolated insert: [1,5), [8,9)
	if !slices.Equal(s.spans, []rowSpan{{1, 5}, {8, 9}}) || s.len() != 5 {
		t.Fatalf("after edge shrinks and isolated insert: %+v", s)
	}
	s = s.toggle(8, 10) // isolated remove: [1,5)
	if !slices.Equal(s.spans, []rowSpan{{1, 5}}) || s.len() != 4 {
		t.Fatalf("after isolated remove: %+v", s)
	}

	// Clamp: no-op when growing, exact truncation when shrinking.
	c := normalizeRowSelection([]int{1, 2, 3, 7, 8, 9}, 10)
	if c.clamp(10) || c.clamp(20) {
		t.Fatal("clamp reported change when all selected rows were in bounds")
	}
	if !c.clamp(8) || !slices.Equal(c.spans, []rowSpan{{1, 4}, {7, 8}}) || c.len() != 4 {
		t.Fatalf("clamp(8) = %+v", c)
	}
	if !c.clamp(5) || !slices.Equal(c.spans, []rowSpan{{1, 4}}) || c.len() != 3 {
		t.Fatalf("clamp(5) = %+v", c)
	}
	if !c.clamp(1) || c.len() != 0 || len(c.spans) != 0 {
		t.Fatalf("clamp(1) = %+v, want empty", c)
	}
}

func TestCopyLimit(t *testing.T) {
	cases := []struct {
		rows, cols         int
		wantRows, wantCols int
	}{
		{1_000_000, 1, copyRows, 1},
		{1, 100_000, 1, copyCols},
		{1_000_000, 5, copyRows, 5},
		{1_000_000, 50, copyCells / 50, 50},
		{500, 100_000, copyCells / copyCols, copyCols},
		{5, 100_000, 5, copyCols},
		{1_000_000, 0, copyRows, 0},
		{0, 100_000, 0, copyCols},
	}
	for _, tc := range cases {
		r, c := copyLimit(tc.rows, tc.cols)
		if r != tc.wantRows || c != tc.wantCols {
			t.Errorf("copyLimit(%d, %d) = (%d, %d), want (%d, %d)", tc.rows, tc.cols, r, c, tc.wantRows, tc.wantCols)
		}
		if r*c > copyCells {
			t.Errorf("copyLimit(%d, %d) = (%d, %d) exceeds copyCells %d", tc.rows, tc.cols, r, c, copyCells)
		}
	}
}

func newTestDataTable(rowCount func() int, selectedRows func() []int, onChange func([]int), colCount int) *dataTable {
	cx := core.NewRoot(core.RootOptions{})
	defs := make([]Column, colCount)
	specs := make([]columnSpec, colCount)
	for i := range colCount {
		defs[i] = Column{Key: "c", Width: 100}
		specs[i] = defs[i].spec()
	}
	t := &dataTable{
		p: DataTable{
			MultiSelect:          true,
			RowCount:             rowCount,
			SelectedRows:         selectedRows,
			OnSelectedRowsChange: onChange,
		},
		cx: cx,
		st: &tableState{
			columns:    newTableColumns(specs),
			defs:       defs,
			loadMoreAt: -1,
			anchorRow:  -1,
		},
		layoutRev: core.NewSignal(cx, 0),
		dataRev:   core.NewSignal(cx, 0),
	}
	t.syncSelection()
	return t
}

func makeDisjointSelection(n int) rowSelection {
	spans := make([]rowSpan, n)
	for i := range n {
		spans[i] = rowSpan{start: i * 2, end: i*2 + 1}
	}
	return rowSelection{spans: spans, count: n}
}

func TestSyncSelectionDecoupledFromLayoutRevAndZeroAllocs(t *testing.T) {
	cx := core.NewRoot(core.RootOptions{})
	rows := core.NewSignal(cx, 400_000)
	rowCountCalls := 0
	tbl := &dataTable{
		p: DataTable{
			MultiSelect: true,
			RowCount: func() int {
				rowCountCalls++
				return rows.Get()
			},
		},
		cx: cx,
		st: &tableState{
			columns:    newTableColumns([]columnSpec{spec(100, false), spec(100, false)}),
			defs:       []Column{{Key: "a", Width: 100}, {Key: "b", Width: 100}},
			loadMoreAt: -1,
			anchorRow:  -1,
		},
		layoutRev: core.NewSignal(cx, 0),
		dataRev:   core.NewSignal(cx, 0),
	}
	tbl.syncSelection()
	// Stress the worst case: 200,000 disjoint selected rows (even indexes 0..399,998).
	tbl.st.selectedRows = makeDisjointSelection(200_000)

	// Column resize bumps layoutRev: the MultiSelect clamping effect must not
	// track layoutRev (only clampSel does, 1 RowCount call per bump) and must do 0 allocs.
	rowCountCalls = 0
	w := float32(101)
	allocs := testing.AllocsPerRun(50, func() {
		tbl.setWidth(0, w, false)
		w++
	})
	if allocs != 0 {
		t.Fatalf("column resize with 200k selected rows did %v allocs/op, want 0", allocs)
	}
	// 1 warmup + 50 measured runs = 51 calls from clampSel alone (would be 102 if MultiSelect tracked layoutRev).
	if rowCountCalls != 51 {
		t.Fatalf("RowCount called %d times across 51 column resizes, want 51 (MultiSelect effect must not run on layoutRev)", rowCountCalls)
	}

	// Appending rows with 200k disjoint selected rows is O(1) with 0 allocs.
	nextRows := 400_000
	appendAllocs := testing.AllocsPerRun(50, func() {
		nextRows++
		rows.Set(nextRows)
	})
	if appendAllocs != 0 {
		t.Fatalf("appending rows with 200k selected rows did %v allocs/op, want 0", appendAllocs)
	}
	if tbl.st.selectedRows.len() != 200_000 {
		t.Fatalf("selected count = %d after append, want 200000", tbl.st.selectedRows.len())
	}

	// Shrinking rows truncates in place with 0 allocs.
	shrinkAllocs := testing.AllocsPerRun(1, func() {
		rows.Set(200_000)
	})
	if shrinkAllocs != 0 {
		t.Fatalf("shrinking rows with 200k selected rows did %v allocs, want 0", shrinkAllocs)
	}
	if tbl.st.selectedRows.len() != 100_000 || !tbl.st.selectedRows.contains(199_998) || tbl.st.selectedRows.contains(200_000) {
		t.Fatalf("after shrinking to 200k rows: len=%d, contains(199998)=%v, contains(200000)=%v",
			tbl.st.selectedRows.len(), tbl.st.selectedRows.contains(199_998), tbl.st.selectedRows.contains(200_000))
	}

	// Controlled SelectedRows: appending rows when the app's sorted slice is unchanged does 0 allocs.
	controlledRows := core.NewSignal(cx, 200_000)
	given := make([]int, 200_000)
	for i := range given {
		given[i] = i
	}
	controlled := &dataTable{
		p: DataTable{
			MultiSelect:  true,
			RowCount:     controlledRows.Get,
			SelectedRows: func() []int { return given },
		},
		cx: cx,
		st: &tableState{
			columns:    newTableColumns([]columnSpec{spec(100, false)}),
			defs:       []Column{{Key: "a", Width: 100}},
			loadMoreAt: -1,
			anchorRow:  -1,
		},
		layoutRev: core.NewSignal(cx, 0),
		dataRev:   core.NewSignal(cx, 0),
	}
	controlled.syncSelection()
	if controlled.st.selectedRows.len() != 200_000 {
		t.Fatalf("controlled initial len = %d, want 200000", controlled.st.selectedRows.len())
	}
	n := 200_000
	controlledAppendAllocs := testing.AllocsPerRun(10, func() {
		n++
		controlledRows.Set(n)
	})
	if controlledAppendAllocs != 0 {
		t.Fatalf("controlled append with 200k selected rows did %v allocs/op, want 0", controlledAppendAllocs)
	}
}

func TestShiftRangeSelectionSingleAllocation(t *testing.T) {
	const totalRows = 100_000
	// Measure heap bytes for a Shift+End range selection with OnSelectedRowsChange.
	// Previously this allocated 3 dense slices (rowRange + normalizeRows + callback clone) = 24*N bytes;
	// now it allocates only the single dense slice handed to OnSelectedRowsChange plus one 16-byte span.
	//
	// TotalAlloc counts the whole process, so what another goroutine or the runtime
	// allocates during the call counts too (#5676). That only ever adds bytes, so the
	// smallest of a few measurements, each on a fresh table, is the call's own cost.
	allocBytes := uint64(math.MaxUint64)
	for range 5 {
		var lastReported []int
		tbl := newTestDataTable(func() int { return totalRows }, nil, func(rows []int) {
			lastReported = rows
			// Mutating the callback slice must never corrupt internal state.
			if len(rows) > 0 {
				rows[0] = -999
			}
		}, 2)

		var before, after runtime.MemStats
		runtime.GC()
		runtime.ReadMemStats(&before)
		tbl.setSelectedRows(rangeSelection(0, totalRows-1, totalRows), true)
		runtime.ReadMemStats(&after)

		if len(lastReported) != totalRows {
			t.Fatalf("reported %d rows, want %d", len(lastReported), totalRows)
		}
		if !tbl.st.selectedRows.contains(0) || tbl.st.selectedRows.len() != totalRows {
			t.Fatal("mutating callback slice corrupted internal selection")
		}
		allocBytes = min(allocBytes, after.TotalAlloc-before.TotalAlloc)
	}
	singleSliceBytes := uint64(totalRows * 8)
	if allocBytes > singleSliceBytes+4096 {
		t.Fatalf("Shift-range with callback allocated %d bytes, want <= %d (single dense slice)", allocBytes, singleSliceBytes+4096)
	}

	// Without a callback, Shift-range over 1,000,000 rows does zero dense slice allocations.
	noCB := newTestDataTable(func() int { return 1_000_000 }, nil, nil, 2)
	end := 999_990
	allocs := testing.AllocsPerRun(20, func() {
		end++
		if end >= 1_000_000 {
			end = 999_990
		}
		noCB.setSelectedRows(rangeSelection(0, end, 1_000_000), true)
	})
	if allocs > 2 {
		t.Fatalf("Shift-range without callback did %v allocs/op, want <= 2 (no dense slice)", allocs)
	}
}

func BenchmarkSyncSelectionColumnResize200k(b *testing.B) {
	cx := core.NewRoot(core.RootOptions{})
	rows := core.NewSignal(cx, 400_000)
	tbl := &dataTable{
		p:  DataTable{MultiSelect: true, RowCount: rows.Get},
		cx: cx,
		st: &tableState{
			columns:    newTableColumns([]columnSpec{spec(100, false), spec(100, false)}),
			defs:       []Column{{Key: "a", Width: 100}, {Key: "b", Width: 100}},
			loadMoreAt: -1,
			anchorRow:  -1,
		},
		layoutRev: core.NewSignal(cx, 0),
		dataRev:   core.NewSignal(cx, 0),
	}
	tbl.syncSelection()
	tbl.st.selectedRows = makeDisjointSelection(200_000)

	w := float32(101)
	b.ReportAllocs()
	b.ResetTimer()
	for b.Loop() {
		tbl.setWidth(0, w, false)
		w++
		if w > 390 {
			w = 101
		}
	}
}

func BenchmarkSyncSelectionAppendRow200k(b *testing.B) {
	cx := core.NewRoot(core.RootOptions{})
	n := 400_000
	rows := core.NewSignal(cx, n)
	tbl := &dataTable{
		p:  DataTable{MultiSelect: true, RowCount: rows.Get},
		cx: cx,
		st: &tableState{
			columns:    newTableColumns([]columnSpec{spec(100, false)}),
			defs:       []Column{{Key: "a", Width: 100}},
			loadMoreAt: -1,
			anchorRow:  -1,
		},
		layoutRev: core.NewSignal(cx, 0),
		dataRev:   core.NewSignal(cx, 0),
	}
	tbl.syncSelection()
	tbl.st.selectedRows = makeDisjointSelection(200_000)

	b.ReportAllocs()
	b.ResetTimer()
	for b.Loop() {
		n++
		rows.Set(n)
	}
}

func BenchmarkShiftRangeSelect100kNoCallback(b *testing.B) {
	tbl := newTestDataTable(func() int { return 100_000 }, nil, nil, 2)
	toggle := false
	b.ReportAllocs()
	b.ResetTimer()
	for b.Loop() {
		toggle = !toggle
		if toggle {
			tbl.setSelectedRows(rangeSelection(0, 99_999, 100_000), true)
		} else {
			tbl.setSelectedRows(rangeSelection(0, 99_998, 100_000), true)
		}
	}
}

func BenchmarkShiftRangeSelect100kWithCallback(b *testing.B) {
	var sink []int
	tbl := newTestDataTable(func() int { return 100_000 }, nil, func(rows []int) { sink = rows }, 2)
	toggle := false
	b.ReportAllocs()
	b.ResetTimer()
	for b.Loop() {
		toggle = !toggle
		if toggle {
			tbl.setSelectedRows(rangeSelection(0, 99_999, 100_000), true)
		} else {
			tbl.setSelectedRows(rangeSelection(0, 99_998, 100_000), true)
		}
	}
	_ = sink
}

func BenchmarkCopyMultiSelect1M(b *testing.B) {
	tbl := newTestDataTable(func() int { return 1_000_000 }, nil, nil, 5)
	tbl.p.Text = func(int, int) string { return "x" }
	tbl.st.selectedRows = rangeSelection(0, 999_999, 1_000_000)
	b.ReportAllocs()
	b.ResetTimer()
	for b.Loop() {
		text, ok := tbl.selectionText()
		if !ok || strings.Count(text, "\n")+1 != copyRows {
			b.Fatalf("unexpected copy output: ok=%v", ok)
		}
	}
}

func BenchmarkCopyWideRow100kCols(b *testing.B) {
	tbl := newTestDataTable(func() int { return 10 }, nil, nil, 100_000)
	tbl.p.MultiSelect = false
	tbl.p.Text = func(int, int) string { return "x" }
	tbl.st.sel = tableSel{kind: selRow, row: 0}
	b.ReportAllocs()
	b.ResetTimer()
	for b.Loop() {
		text, ok := tbl.selectionText()
		if !ok || strings.Count(text, "\t")+1 != copyCols {
			b.Fatalf("unexpected copy output: ok=%v", ok)
		}
	}
}

func TestTableGeoFollowYBoundsWithContentInset(t *testing.T) {
	g := tableGeo{
		rowHeight:   32,
		insetTop:    20,
		insetBottom: 40,
		y:           tableAxis{total: 20 + 100*32 + 40, viewport: 200},
	}
	cases := []struct {
		name    string
		rows    [2]int
		originY float64
		want    [2]float64
	}{
		{
			name:    "top window includes top inset",
			rows:    [2]int{0, 10},
			originY: 0,
			want:    [2]float64{0, 20 + 10*32 - 200},
		},
		{
			name:    "scrolled window stops at first made row with top inset",
			rows:    [2]int{20, 35},
			originY: 100,
			want:    [2]float64{20 + 20*32 - 100, 20 + 35*32 - 200 - 100},
		},
		{
			name:    "bottom window includes bottom inset",
			rows:    [2]int{90, 100},
			originY: 0,
			want:    [2]float64{20 + 90*32, 20 + 100*32 + 40 - 200},
		},
	}
	for _, tc := range cases {
		if got := g.followYBounds(tc.rows, 100, tc.originY); got != tc.want {
			t.Errorf("%s: got %v, want %v", tc.name, got, tc.want)
		}
	}
}
