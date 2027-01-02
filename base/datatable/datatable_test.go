package datatable_test

import (
	"fmt"
	"math"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"
	"unsafe"

	"github.com/nsgo-dev/nsgo/base"
	"github.com/nsgo-dev/nsgo/base/datatable"
	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/internal/driver"
	"github.com/nsgo-dev/nsgo/nsgotest"
)

func tableColumns(n int) []datatable.Column {
	cols := make([]datatable.Column, n)
	for i := range cols {
		cols[i] = datatable.Column{Key: fmt.Sprint("c", i), Title: fmt.Sprint("Col ", i), Width: 100}
	}
	cols[0].Fixed = true
	cols[1].Sortable = true
	return cols
}

// The grid is the table's only Tab stop; its pointer hit layer is not one.
func TestDataTableIsOneTabStop(t *testing.T) {
	app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
		return core.View{Children: []core.Node{
			datatable.DataTable{
				TestID:   "table",
				Label:    "Quotes",
				Columns:  func() []datatable.Column { return tableColumns(3) },
				RowCount: func() int { return 10 },
				Text:     func(row, col int) string { return fmt.Sprintf("R%dC%d", row, col) },
				Style:    core.Style{Width: core.Pt(300), Height: core.Pt(200)},
			},
			core.View{TestID: "after", Role: core.RoleButton, Label: "After", OnPress: func(core.PressEvent) {}, Style: core.Style{Width: core.Pt(80), Height: core.Pt(30)}},
		}}
	}, nsgotest.Size(400, 400), nsgotest.Environment(core.Environment{OS: core.OSMacOS, Idiom: core.IdiomDesktop}))
	app.Key("tab")
	if !app.Find("id:table").Focused {
		t.Fatal("Tab did not focus the table's grid")
	}
	// Without CellSelect, Tab leaves the table for the next control, and Shift+Tab lands back on the grid, not on the hit layer after it in tree order.
	app.Key("tab")
	if !app.Find("id:after").Focused {
		t.Fatal("Tab from a non-cell-selectable table did not move focus to the next control")
	}
	app.Key("shift+tab")
	if !app.Find("id:table").Focused {
		t.Fatal("Shift+Tab from the next control did not reach the table's grid")
	}
}

func TestDataTableLabelFuncsKeepTheGridAndGroupMounted(t *testing.T) {
	var scope *core.Scope
	app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
		scope = cx
		locale := cx.Env().Locale
		return datatable.DataTable{
			TestID: "quotes",
			LabelFunc: func() string {
				if locale() == "fr" {
					return "Cours"
				}
				return "Quotes"
			},
			Columns: func() []datatable.Column {
				return []datatable.Column{{Key: "bid", Title: "Bid"}, {Key: "ask", Title: "Ask"}}
			},
			Groups: func() [][]datatable.ColumnGroup {
				return [][]datatable.ColumnGroup{{{Span: 2, LabelFunc: func() string {
					if locale() == "fr" {
						return "Prix"
					}
					return "Prices"
				}}}}
			},
			RowCount: func() int { return 2 },
			Text:     func(int, int) string { return "100" },
			Style:    core.Style{Width: core.Pt(320), Height: core.Pt(200)},
		}
	}, nsgotest.Size(400, 300), nsgotest.Environment(core.Environment{OS: core.OSMacOS, Idiom: core.IdiomDesktop}))
	app.Focus("id:quotes")
	grid := app.Find("id:quotes")
	gridID, groupID := grid.ID, app.Find("Prices").ID
	if grid.Props.Label != "Quotes" {
		t.Fatalf("initial grid label = %q, want Quotes", grid.Props.Label)
	}
	app.Post(func() { scope.SetLocale("fr") })
	app.Settle()
	grid = app.Find("id:quotes")
	if grid.ID != gridID || grid.Props.Label != "Cours" || !grid.Focused {
		t.Fatalf("translated grid = %q on %v (focused %t), want Cours on focused %v", grid.Props.Label, grid.ID, grid.Focused, gridID)
	}
	if group := app.Find("Prix"); group.ID != groupID {
		t.Fatalf("translated group = %v, want original text view %v", group.ID, groupID)
	}
}

func TestDataTableMakesOnlyTheCellsInView(t *testing.T) {
	var (
		sel     []datatable.Selection
		sorts   []datatable.Sort
		rows    [2]int
		resized []string
		ref     datatable.Ref
	)
	app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
		return datatable.DataTable{
			TestID:              "table",
			Label:               "Quotes",
			Ref:                 &ref,
			Columns:             func() []datatable.Column { return tableColumns(60) },
			RowCount:            func() int { return 1_000_000 },
			Text:                func(row, col int) string { return fmt.Sprintf("R%dC%d", row, col) },
			Style:               core.Style{Width: core.Pt(400), Height: core.Pt(332)},
			Styles:              datatable.Styles{RowSelected: core.Style{Background: core.RGB(0x0000ff)}},
			OnSelectionChange:   func(s datatable.Selection) { sel = append(sel, s) },
			OnSortChange:        func(s datatable.Sort) { sorts = append(sorts, s) },
			OnVisibleRowsChange: func(s, e int) { rows = [2]int{s, e} },
			OnColumnResize:      func(key string, w core.Points) { resized = append(resized, fmt.Sprint(key, " ", w)) },
		}
	}, nsgotest.Size(400, 400), nsgotest.Environment(core.Environment{OS: core.OSMacOS, Idiom: core.IdiomDesktop}))
	if v := app.Find("id:table"); v.Props.Role != core.RoleGrid || v.Props.Label != "Quotes" {
		t.Fatalf("table role %v label %q, want a grid", v.Props.Role, v.Props.Label)
	}
	app.Press("text:R3C2")
	focused := app.Find("id:table")
	if !focused.Focused || focused.Props.Role != core.RoleGrid || focused.Props.Label != "Quotes" {
		t.Fatalf("focused table = focused %v, role %v, label %q; want the named grid", focused.Focused, focused.Props.Role, focused.Props.Label)
	}
	cells := len(app.Query("role:cell"))
	if cells == 0 || cells > 400 {
		t.Fatalf("%d cells made, want the window's only", cells)
	}
	// 300 points under a 32-point header: rows 0 to 9 in view.
	if rows != [2]int{0, 10} {
		t.Errorf("visible rows %v, want 0 to 10", rows)
	}
	app.Find("text:R0C0")
	app.Press("text:R3C2")
	if len(sel) != 1 || sel[0] != (datatable.Selection{Row: 3, Column: -1}) {
		t.Fatalf("selection %v, want row 3", sel)
	}
	app.Key("down")
	if sel[len(sel)-1].Row != 4 {
		t.Errorf("down selected %v, want row 4", sel[len(sel)-1])
	}
	// Far down a million rows: the rows there show, scaled.
	ref.ScrollToRow(777_777, false)
	app.Settle()
	app.Find("text:R777777C0")
	if rows[0] != 777_777 {
		t.Errorf("visible rows %v after scrolling to 777777", rows)
	}
	app.Press("id:sort:c1")
	app.Press("id:sort:c1")
	if !slices.Equal(sorts, []datatable.Sort{{Key: "c1"}, {Key: "c1"}}) {
		t.Errorf("sorts %v: the app keeps the sort, so each press asks for ascending", sorts)
	}
	app.Drag("id:resize:c1", core.Point{X: 30}, core.Point{X: 60})
	if len(resized) == 0 || resized[len(resized)-1] != "c1 160" {
		t.Errorf("resized %v, want c1 at 160", resized)
	}
	if d := ref.Dump(0, 2); len(d.Rows) != 2 || d.Headers[0] != "Col 0" || d.Rows[1][1] != "R1C1" {
		t.Errorf("dump %+v", d)
	}
}

// TestDataTableOfVeryManyColumnsTakesLittleMemory mounts 100 000 columns
// without styles, whose definitions stay small beside their texts.
func TestDataTableOfVeryManyColumnsTakesLittleMemory(t *testing.T) {
	if size := unsafe.Sizeof(datatable.Column{}); size >= 512 {
		t.Errorf("a Column takes %d bytes", size)
	}
	heap := func() uint64 {
		runtime.GC()
		var m runtime.MemStats
		runtime.ReadMemStats(&m)
		return m.HeapAlloc
	}
	before := heap()
	app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
		cols := tableColumns(100_000)
		return datatable.DataTable{
			Columns:  func() []datatable.Column { return cols },
			RowCount: func() int { return 2 },
			Text:     func(row, col int) string { return fmt.Sprintf("R%dC%d", row, col) },
			Style:    core.Style{Width: core.Pt(400), Height: core.Pt(332)},
		}
	}, nsgotest.Size(400, 400))
	app.Find("text:R1C2")
	if after := heap(); after > before && (after-before)>>20 >= 100 {
		t.Errorf("a table of 100000 columns holds %d MB", (after-before)>>20)
	}
}

// TestDataTableContentInsetPadsRowsOutsideTheViewport checks that the top
// and bottom content inset shifts rows, visible ranges, hit testing, drag
// selection, ScrollToRow and load-more, without changing row indexes.
func TestDataTableContentInsetPadsRowsOutsideTheViewport(t *testing.T) {
	var (
		ref       datatable.Ref
		rows      [2]int
		loadMore  int
		presses   []datatable.Press
		selection datatable.Selection
	)
	app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
		return datatable.DataTable{
			TestID:          "table",
			Ref:             &ref,
			NoRowHeader:     true,
			CellSelect:      func() bool { return true },
			CellRangeSelect: true,
			RowHeight:       32,
			ContentInset:    core.Edges{Top: 20, Bottom: 40},
			Columns: func() []datatable.Column {
				return []datatable.Column{{Key: "a", Width: 100}, {Key: "b", Width: 100}, {Key: "c", Width: 100}}
			},
			RowCount:            func() int { return 100 },
			Text:                func(row, col int) string { return fmt.Sprintf("R%dC%d", row, col) },
			Style:               core.Style{Width: core.Pt(300), Height: core.Pt(232)},
			OnRowPress:          func(p datatable.Press) { presses = append(presses, p) },
			OnSelectionChange:   func(s datatable.Selection) { selection = s },
			OnVisibleRowsChange: func(s, e int) { rows = [2]int{s, e} },
			HasMore:             func() bool { return true },
			LoadMoreThreshold:   5,
			OnLoadMore:          func() { loadMore++ },
		}
	}, nsgotest.Size(400, 400), nsgotest.Environment(core.Environment{OS: core.OSMacOS, Idiom: core.IdiomDesktop}))

	rowView := func(text string) *nsgotest.View {
		t.Helper()
		v := app.Find("text:" + text)
		for v != nil && v.Props.Role != core.RoleRow {
			v = v.Parent
		}
		if v == nil {
			t.Fatalf("no row for %s", text)
		}
		return v
	}
	tableY := pageY(app.Find("id:table"))
	if got := pageY(rowView("R0C0")); got != tableY+32+20 {
		t.Errorf("row 0 starts at y=%v, want %v below the table header and inset", got, tableY+32+20)
	}
	if got := pageY(rowView("R1C0")) - pageY(rowView("R0C0")); got != 32 {
		t.Errorf("row 1 starts %v below row 0, want 32", got)
	}
	// The 20-point top inset and 200-point viewport show rows 0 through 5.
	if rows != [2]int{0, 6} {
		t.Fatalf("visible rows %v, want 0 to 6", rows)
	}

	presses = nil
	app.PressAt("id:data-table-hit", driver.Point{X: 50, Y: 10})
	if len(presses) != 0 {
		t.Fatalf("a press in the top inset pressed rows %+v", presses)
	}
	app.PressAt("id:data-table-hit", driver.Point{X: 50, Y: 25})
	if len(presses) != 1 || presses[0].Row != 0 {
		t.Fatalf("a press below the top inset pressed rows %+v, want row 0", presses)
	}

	app.MouseDown("text:R1C0", driver.MouseButtonLeft)
	app.Hover("text:R2C1")
	app.MouseUp("text:R2C1", driver.MouseButtonLeft)
	wantRange := datatable.Selection{Row: 1, Column: 0, Range: datatable.CellRange{StartRow: 1, StartColumn: 0, EndRow: 2, EndColumn: 1}}
	if selection != wantRange {
		t.Fatalf("drag selected %+v, want %+v", selection, wantRange)
	}

	ref.ScrollToRow(10, false)
	app.Settle()
	if rows != [2]int{10, 17} {
		t.Fatalf("visible rows after ScrollToRow(10) = %v, want 10 to 17", rows)
	}
	if got := pageY(rowView("R10C0")); got != tableY+32 {
		t.Errorf("scrolled row 10 starts at y=%v, want %v below the header", got, tableY+32)
	}

	ref.ScrollToRow(96, false)
	app.Settle()
	if rows != [2]int{95, 100} {
		t.Fatalf("visible rows at the bottom = %v, want 95 to 100", rows)
	}
	if loadMore != 1 {
		t.Errorf("bottom of the rows called OnLoadMore %d times, want once", loadMore)
	}
	presses = nil
	app.PressAt("id:data-table-hit", driver.Point{X: 50, Y: 3240})
	if len(presses) != 0 {
		t.Fatalf("a press in the bottom inset pressed rows %+v", presses)
	}
	app.PressAt("id:data-table-hit", driver.Point{X: 50, Y: 3200})
	if len(presses) != 1 || presses[0].Row != 99 {
		t.Fatalf("a press above the bottom inset pressed rows %+v, want row 99", presses)
	}
	if ref.Dump(0, 2).Rows[0][0] != "R0C0" {
		t.Error("content inset changed row indexes")
	}
}

func TestDataTableCellTooltip(t *testing.T) {
	desktop := nsgotest.Environment(core.Environment{OS: core.OSMacOS, Idiom: core.IdiomDesktop})
	texts := []string{"Shared", "Private"}
	tips := []string{"Shared with 3 people", ""}
	table := func(render bool, selected *datatable.Selection) func(cx *core.Scope) core.Node {
		return func(cx *core.Scope) core.Node {
			p := datatable.DataTable{
				Columns:           func() []datatable.Column { return []datatable.Column{{Key: "name", Width: 200}} },
				RowCount:          func() int { return len(texts) },
				Text:              func(row, _ int) string { return texts[row] },
				CellTooltip:       func(row, _ int) string { return tips[row] },
				OnSelectionChange: func(s datatable.Selection) { *selected = s },
				Styles:            datatable.Styles{CellTooltip: core.Style{Padding: core.All(4)}},
				Style:             core.Style{Width: core.Pt(300), Height: core.Pt(200)},
			}
			if render {
				// What RenderCell draws takes no pointer: the table shows the tooltip it is given.
				p.RenderCell = func(_ *core.Scope, cell func() datatable.Cell) core.Node {
					return core.Text{ContentFunc: func() string { return cell().Text + "|" + cell().Tooltip }}
				}
			}
			return p
		}
	}
	for _, render := range []bool{false, true} {
		var selected datatable.Selection
		app := nsgotest.Start(t, table(render, &selected), desktop, nsgotest.Size(400, 300))
		shared, private := "Shared", "Private"
		if render {
			shared, private = "Shared|Shared with 3 people", "Private|"
		}
		// The tooltip waits for the pointer to rest, as a View's does.
		app.Hover(shared)
		app.Advance(300 * time.Millisecond)
		if app.Exists("Shared with 3 people") {
			t.Fatalf("render=%v: the tooltip showed before the pointer rested", render)
		}
		app.Advance(300 * time.Millisecond)
		app.Find("Shared with 3 people")
		// It is the cell's description, and the other cell has none.
		var described []string
		for _, c := range app.QueryMounted("role:cell") {
			if c.Props.Description != "" {
				described = append(described, c.Props.Description)
			}
		}
		if !slices.Equal(described, []string{"Shared with 3 people"}) {
			t.Fatalf("render=%v: cell descriptions = %q", render, described)
		}
		// A press hides it and still selects the cell's row.
		app.Press(shared)
		if app.Exists("Shared with 3 people") {
			t.Fatalf("render=%v: the tooltip stayed after a press", render)
		}
		if selected.Row != 0 {
			t.Fatalf("render=%v: selected = %+v, want row 0", render, selected)
		}
		// A cell without a tooltip shows none, and leaving the table hides it.
		app.Hover(private)
		app.Advance(time.Second)
		if app.Exists("Shared with 3 people") {
			t.Fatalf("render=%v: another cell showed the tooltip", render)
		}
		app.Hover(shared)
		app.Advance(time.Second)
		app.Find("Shared with 3 people")
		app.HoverOut()
		app.Advance(time.Second)
		if app.Exists("Shared with 3 people") {
			t.Fatalf("render=%v: the tooltip stayed after the pointer left", render)
		}
	}
}

func TestDataTableSelectsCellsMovesColumnsAndCopies(t *testing.T) {
	var (
		moves []datatable.ColumnMove
		menus []datatable.ContextMenu
		sel   datatable.Selection
	)
	app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
		return datatable.DataTable{
			TestID:     "table",
			CellSelect: func() bool { return true },
			Columns: func() []datatable.Column {
				return []datatable.Column{{Key: "a", Title: "A"}, {Key: "b", Title: "B"}, {Key: "c", Title: "C"}}
			},
			Groups: func() [][]datatable.ColumnGroup {
				return [][]datatable.ColumnGroup{{{Label: "Both", Span: 2}, {Label: "One"}}}
			},
			RowCount:          func() int { return 5 },
			Text:              func(row, col int) string { return fmt.Sprintf("%c%d", 'a'+col, row) },
			Style:             core.Style{Width: core.Pt(500), Height: core.Pt(300)},
			OnSelectionChange: func(s datatable.Selection) { sel = s },
			OnColumnMove:      func(m datatable.ColumnMove) { moves = append(moves, m) },
			OnContextMenu:     func(m datatable.ContextMenu) { menus = append(menus, m) },
		}
	}, nsgotest.Size(500, 300))
	app.Find("text:Both")
	// Row numbers show with cell selection.
	app.Find("text:5")
	app.Press("text:b2")
	if sel != (datatable.Selection{Row: 2, Column: 1}) {
		t.Fatalf("selection %v, want the cell b2", sel)
	}
	app.Key("right")
	app.Key("mod+c")
	if app.Clipboard != "c2" {
		t.Errorf("copied %q, want c2", app.Clipboard)
	}
	app.Drag("text:A", core.Point{X: 40}, core.Point{X: 160})
	if len(moves) != 1 || moves[0].Key != "a" || !slices.Equal(moves[0].Order, []string{"b", "a", "c"}) {
		t.Errorf("moves %+v, want a after b", moves)
	}
	app.RightClick("text:c4")
	if len(menus) != 1 || menus[0].Row != 4 || menus[0].Column != 2 {
		t.Errorf("menus %+v, want c4's", menus)
	}
}

func TestDataTableSelectsMultipleRowsAndExtendsWithShift(t *testing.T) {
	var (
		ref     datatable.Ref
		other   core.Ref
		changes [][]int
	)
	app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
		return core.View{Children: []core.Node{
			datatable.DataTable{
				TestID:               "table",
				Ref:                  &ref,
				MultiSelect:          true,
				Columns:              func() []datatable.Column { return []datatable.Column{{Key: "name"}} },
				RowCount:             func() int { return 6 },
				Text:                 func(row, _ int) string { return fmt.Sprintf("R%d", row) },
				Style:                core.Style{Width: core.Pt(300), Height: core.Pt(240)},
				OnSelectedRowsChange: func(rows []int) { changes = append(changes, append([]int(nil), rows...)) },
			},
			base.Button{Ref: &other, TestID: "other", Label: "Other", Style: core.Style{Height: core.Pt(40)}},
		}}
	}, nsgotest.Size(300, 300), nsgotest.Environment(core.Environment{OS: core.OSMacOS, Idiom: core.IdiomDesktop}))
	app.Press("text:R1")
	app.PressWith("text:R3", driver.Modifiers{Shift: true})
	if got := ref.SelectedRows(); !slices.Equal(got, []int{1, 2, 3}) {
		t.Fatalf("selected rows %v, want 1 through 3", got)
	}
	if len(changes) != 2 || !slices.Equal(changes[1], []int{1, 2, 3}) {
		t.Fatalf("selection changes %v", changes)
	}
	for _, row := range []int{1, 2, 3} {
		v := app.Find(fmt.Sprintf("text:R%d", row))
		for v != nil && v.Props.Role != core.RoleRow {
			v = v.Parent
		}
		if v == nil || !v.Props.Selected {
			t.Errorf("row %d is not selected to accessibility", row)
		}
	}
	app.Key("shift+down")
	if got := ref.SelectedRows(); !slices.Equal(got, []int{1, 2, 3, 4}) {
		t.Fatalf("shift down selected rows %v, want 1 through 4", got)
	}
	app.PressWith("text:R2", driver.Modifiers{Platform: true})
	if got := ref.SelectedRows(); !slices.Equal(got, []int{1, 3, 4}) {
		t.Fatalf("command click selected rows %v, want row 2 toggled off", got)
	}
	app.Press("id:other")
	other.Focus()
	app.Settle()
	if !app.Find("id:other").Focused {
		t.Fatal("other control did not take focus")
	}
	app.Key("shift+down")
	if got := ref.SelectedRows(); !slices.Equal(got, []int{1, 3, 4}) {
		t.Fatalf("other control changed selected rows to %v", got)
	}
}

// TestDataTableMultiSelectKeepsToRowsAndFollowsTheApp holds a multi-row table off Apple's keys with cell selection asked for: Control toggles, cells and titles do not select, the app's rows and Ref.SelectRows show and anchor the selection, the copy has every selected row, and Escape clears the rows before it gives up the keyboard.
func TestDataTableMultiSelectKeepsToRowsAndFollowsTheApp(t *testing.T) {
	var (
		ref     datatable.Ref
		version *core.Signal[int]
		given   = []int{4, 0, 9}
		changes [][]int
	)
	app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
		version = core.NewSignal(cx, 0)
		return datatable.DataTable{
			TestID:      "table",
			Ref:         &ref,
			MultiSelect: true,
			CellSelect:  func() bool { return true },
			Columns: func() []datatable.Column {
				return []datatable.Column{{Key: "a", Title: "A"}, {Key: "b", Title: "B"}}
			},
			RowCount:             func() int { return 6 },
			Text:                 func(row, col int) string { return fmt.Sprintf("%c%d", 'a'+col, row) },
			Style:                core.Style{Width: core.Pt(300), Height: core.Pt(300)},
			SelectedRows:         func() []int { version.Get(); return given },
			OnSelectedRowsChange: func(rows []int) { changes = append(changes, append([]int(nil), rows...)) },
		}
	}, nsgotest.Size(300, 300), nsgotest.Environment(core.Environment{OS: core.OSWindows, Idiom: core.IdiomDesktop}))
	rowSelected := func(text string) bool {
		v := app.Find("text:" + text)
		for v != nil && v.Props.Role != core.RoleRow {
			v = v.Parent
		}
		return v != nil && v.Props.Selected
	}
	if got := ref.SelectedRows(); !slices.Equal(got, []int{0, 4}) {
		t.Fatalf("app's rows %v, want 0 and 4 (9 is past the end)", got)
	}
	if !rowSelected("a0") || !rowSelected("a4") || rowSelected("a2") {
		t.Error("the app's rows are not the ones selected to accessibility")
	}
	if len(app.Query("text:6")) != 0 {
		t.Error("row numbers show though cells do not select in MultiSelect mode")
	}
	given = []int{1}
	version.Set(1)
	app.Settle()
	if got := ref.SelectedRows(); !slices.Equal(got, []int{1}) {
		t.Fatalf("app's new rows %v, want 1", got)
	}
	app.Press("text:b2")
	app.PressWith("text:a3", driver.Modifiers{Control: true})
	if got := ref.SelectedRows(); !slices.Equal(got, []int{2, 3}) {
		t.Fatalf("rows %v after a press and a Control press, want 2 and 3", got)
	}
	if s := ref.Selection(); s != (datatable.Selection{Row: 3, Column: -1}) {
		t.Errorf("selection %v, want the keyboard on row 3, not a cell", s)
	}
	app.Press("text:A")
	if s := ref.Selection(); s.Column >= 0 {
		t.Errorf("a title press selected %v, want no column in MultiSelect mode", s)
	}
	ref.SelectRows([]int{3, 1})
	app.Key("shift+down")
	if got := ref.SelectedRows(); !slices.Equal(got, []int{1, 2}) {
		t.Fatalf("shift down after SelectRows(3, 1) selected %v, want 1 and 2 from the anchor 1", got)
	}
	app.Key("mod+c")
	if app.Clipboard != "a1\tb1\na2\tb2" {
		t.Errorf("copied %q, want rows 1 and 2", app.Clipboard)
	}
	n := len(changes)
	app.Key("escape")
	if got := ref.SelectedRows(); len(got) != 0 || len(changes) != n+1 || len(changes[n]) != 0 {
		t.Fatalf("escape left rows %v, changes %v", got, changes[n:])
	}
	app.Key("escape")
	app.Key("shift+down")
	if got := ref.SelectedRows(); len(got) != 0 {
		t.Errorf("shift down selected %v after Escape gave up the keyboard", got)
	}
}

// TestDataTableReadsTheCellsNearTheView scrolls and ticks a table whose
// texts change: the rows made are those in view and half a viewport
// around, so a scroll reads the rows coming near the view and a tick the
// cells near it.
func TestDataTableReadsTheCellsNearTheView(t *testing.T) {
	var (
		tick  *core.Signal[int]
		reads int
		rows  [2]int
	)
	app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
		tick = core.NewSignal(cx, 0)
		return datatable.DataTable{
			TestID:   "table",
			Columns:  func() []datatable.Column { return tableColumns(60) },
			RowCount: func() int { return 1_000_000 },
			Text: func(row, col int) string {
				reads++
				return fmt.Sprintf("R%dC%d·%d", row, col, tick.Get())
			},
			Style:               core.Style{Width: core.Pt(400), Height: core.Pt(332)},
			OnVisibleRowsChange: func(s, e int) { rows = [2]int{s, e} },
		}
	}, nsgotest.Size(400, 400))
	// 10 rows of 4 or 5 columns in view, one more each way, and 5 rows
	// made each way. Even with a million rows the scroll view moves 1:1
	// in content points: 64 points scroll two 32-point rows.
	app.Scroll("id:data-table-scroll", 600)
	from := rows[0]
	reads = 0
	app.Scroll("id:data-table-scroll", 64)
	if reads == 0 || reads > 3*7 {
		t.Errorf("a scroll of two rows read %d texts, want the rows coming near the view's", reads)
	}
	reads = 0
	tick.Set(1)
	app.Settle()
	if reads == 0 || reads > 22*7 {
		t.Errorf("a tick read %d texts, want those near the view", reads)
	}
	if n := len(app.Query(fmt.Sprintf("text:R%dC1·1", from+40))); n != 0 {
		t.Errorf("row %d, past the rows made, shows %d texts", from+40, n)
	}
	app.Find(fmt.Sprintf("text:R%dC1·1", rows[0]+1))
	app.Scroll("id:data-table-scroll", 3000)
	if rows[0] < 100 {
		t.Fatalf("visible rows %v after scrolling", rows)
	}
	app.Find(fmt.Sprintf("text:R%dC1·1", rows[0]+1))
}

// TestDataTableLargeTableScrollsOneToOneAndRebases checks that a million-row
// table scrolls 1:1 in content points (matching ordinary Scroll and List feel),
// exposes its full virtual range to the scroll bar, rebases seamlessly during
// long scrolls, and resets its window when the row count shrinks.
func TestDataTableLargeTableScrollsOneToOneAndRebases(t *testing.T) {
	var (
		ref   datatable.Ref
		count *core.Signal[int]
	)
	app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
		count = core.NewSignal(cx, 1_000_000)
		return datatable.DataTable{
			TestID:    "table",
			Ref:       &ref,
			RowHeight: 28,
			Columns:   func() []datatable.Column { return tableColumns(5) },
			RowCount:  count.Get,
			Text:      func(row, col int) string { return fmt.Sprintf("R%dC%d", row, col) },
			Style:     core.Style{Width: core.Pt(400), Height: core.Pt(308)},
		}
	}, nsgotest.Size(400, 400), nsgotest.Environment(core.Environment{OS: core.OSMacOS, Idiom: core.IdiomDesktop}))

	sv := app.Find("id:data-table-scroll")
	if sv.Scroll.VirtualTotal != 28_000_000 || sv.Scroll.VirtualOrigin != 0 {
		t.Fatalf("initial virtual range = (%v, %v), want (28M, 0)", sv.Scroll.VirtualTotal, sv.Scroll.VirtualOrigin)
	}
	// One 40-point wheel notch moves 40 content points (~1.4 rows), never ~13 rows.
	app.Scroll("id:data-table-scroll", 40)
	app.Settle()
	if start, _ := ref.VisibleRows(); start != 1 {
		t.Fatalf("after 40 pt scroll: first visible row = %d, want 1", start)
	}
	// Scrolling across the 1:1 window's inner margin (800,000 pt) rebases
	// smoothly without losing the visible row.
	ref.ScrollToRow(28_550, false)
	app.Settle()
	if sv := app.Find("id:data-table-scroll"); sv.Scroll.VirtualOrigin != 0 {
		t.Fatalf("before crossing window margin: VirtualOrigin = %v, want 0", sv.Scroll.VirtualOrigin)
	}
	app.Scroll("id:data-table-scroll", 1000)
	app.Settle()
	wantRow := (28_550*28 + 1000) / 28
	if start, _ := ref.VisibleRows(); start < wantRow-1 || start > wantRow+1 {
		t.Fatalf("after crossing window margin: first visible row = %d, want ~%d", start, wantRow)
	}
	if sv := app.Find("id:data-table-scroll"); sv.Scroll.VirtualOrigin <= 0 {
		t.Fatalf("after crossing window margin: VirtualOrigin = %v, want > 0", sv.Scroll.VirtualOrigin)
	}
	// Jumping far down centers the window and still scrolls 1:1 from there.
	ref.ScrollToRow(499_999, false)
	app.Settle()
	if start, _ := ref.VisibleRows(); start != 499_999 {
		t.Fatalf("after ScrollToRow(499999): first visible row = %d, want 499999", start)
	}
	app.Scroll("id:data-table-scroll", 56)
	app.Settle()
	if start, _ := ref.VisibleRows(); start != 500_001 {
		t.Fatalf("after +56 pt at row 499999: first visible row = %d, want 500001", start)
	}
	// Shrinking below maxExtent clears the virtual range cleanly.
	app.Post(func() { count.Set(100) })
	app.Settle()
	if sv := app.Find("id:data-table-scroll"); sv.Scroll.VirtualTotal != 0 || sv.Scroll.VirtualOrigin != 0 {
		t.Fatalf("after shrinking to 100 rows: virtual range = (%v, %v), want (0, 0)", sv.Scroll.VirtualTotal, sv.Scroll.VirtualOrigin)
	}
	if start, end := ref.VisibleRows(); end > 100 || start >= end {
		t.Fatalf("after shrinking to 100 rows: visible rows = %d..%d", start, end)
	}
}

// TestDataTableScrollsByDrag scrolls the table's own scroll view, over
// the body, which takes no pointer.
func TestDataTableScrollsByDrag(t *testing.T) {
	var ref datatable.Ref
	app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
		return datatable.DataTable{
			TestID:   "table",
			Ref:      &ref,
			Columns:  func() []datatable.Column { return tableColumns(20) },
			RowCount: func() int { return 10_000 },
			Text:     func(row, col int) string { return fmt.Sprintf("R%dC%d", row, col) },
			Style:    core.Style{Width: core.Pt(400), Height: core.Pt(332)},
		}
	}, nsgotest.Size(400, 400), nsgotest.Environment(core.Environment{OS: core.OSMacOS, Idiom: core.IdiomDesktop}))
	from, _ := ref.VisibleRows()
	app.Scroll("id:data-table-scroll", 120)
	app.Settle()
	if to, _ := ref.VisibleRows(); to <= from {
		t.Fatalf("visible rows %v after scrolling, want past %v", to, from)
	}
}

// TestDataTableHitLayerLiesOverTheBody keeps the scroll views above the
// rows' backgrounds, so a selected row cannot cover the bar.
func TestDataTableHitLayerLiesOverTheBody(t *testing.T) {
	app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
		return datatable.DataTable{TestID: "table",
			Columns: func() []datatable.Column { return tableColumns(3) }, RowCount: func() int { return 100 },
			Text:  func(row, col int) string { return fmt.Sprintf("R%dC%d", row, col) },
			Style: core.Style{Width: core.Pt(400), Height: core.Pt(332)}}
	}, nsgotest.Size(400, 400))
	scroll := app.Find("id:data-table-scroll")
	over := scroll.Parent.Children[slices.Index(scroll.Parent.Children, scroll)+1:]
	cell := app.Find(`text:"R0C0"`)
	for cell.Parent != scroll.Parent {
		cell = cell.Parent
	}
	if slices.Contains(over, cell) || cell == scroll {
		t.Fatal("cells lie over the hit layer")
	}
}

// TestDataTableReadsRowsAColumnAtATime shows typed columns by key from
// DataStart, gaps as nothing, and rises and falls from numbers.
func TestDataTableReadsRowsAColumnAtATime(t *testing.T) {
	rise, fall := core.RGB(0x00ff00), core.RGB(0xff0000)
	rows := datatable.NewRows(3).Texts("name", []string{"Ann", "Bob", "Cy"}).
		Numbers("change", []float64{1.5, -2, math.NaN()}).Bools("open", []bool{true, false})
	app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
		return datatable.DataTable{
			Columns: func() []datatable.Column {
				return []datatable.Column{{Key: "name"}, {Key: "open"}, {Key: "missing"},
					{Key: "change", PositiveStyle: new(core.Style{Color: rise}), NegativeStyle: new(core.Style{Color: fall})}}
			},
			Data: func() *datatable.Rows { return rows }, DataStart: func() int { return 2 },
			Style: core.Style{Width: core.Pt(600), Height: core.Pt(332)}}
	}, nsgotest.Size(600, 400))
	for _, want := range []string{`text:"Ann"`, `text:"true"`, `text:"false"`, `text:"1.5"`, `text:"-2"`} {
		app.Find(want)
	}
	if rows.Len() != 3 || rows.Text(1, "change") != "-2" || rows.Text(2, "change") != "" || rows.Text(2, "open") != "" || rows.Text(9, "name") != "" {
		t.Fatalf("cells read %q %q %q", rows.Text(1, "change"), rows.Text(2, "change"), rows.Text(2, "open"))
	}
	if got := app.Find(`text:"-2"`).TextStyle.Color; got != fall {
		t.Fatalf("a fall's color is %v", got)
	}
}

// pageX is where v starts across the surface, the scroll offsets around
// it applied.
func pageX(v *nsgotest.View) float32 {
	x := float32(0)
	for p := v; p != nil; p = p.Parent {
		x += float32(p.Frame.Origin.X)
		if p.Parent != nil {
			x -= float32(p.Parent.Offset.X)
		}
	}
	return x
}

// A column fixed at the right stays against the table's right edge while
// the others scroll under it, after them in the order.
func TestDataTableColumnFixedAtTheRight(t *testing.T) {
	var ref datatable.Ref
	var pressed []datatable.Selection
	app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
		return datatable.DataTable{
			TestID: "table", Ref: &ref, CellSelect: func() bool { return true }, NoRowHeader: true,
			Columns: func() []datatable.Column {
				cols := tableColumns(20)
				cols[19].FixedRight = true
				return cols
			},
			RowCount:          func() int { return 100 },
			Text:              func(row, col int) string { return fmt.Sprintf("R%dC%d", row, col) },
			Style:             core.Style{Width: core.Pt(400), Height: core.Pt(332)},
			OnSelectionChange: func(s datatable.Selection) { pressed = append(pressed, s) },
		}
	}, nsgotest.Size(400, 400))
	right := pageX(app.Find("text:R0C19").Parent)
	if right != 300 {
		t.Fatalf("the right column starts at %v, want against the right edge (300)", right)
	}
	ref.ScrollToColumn("c15", false)
	app.Settle()
	if x := pageX(app.Find("text:R0C19").Parent); x != right {
		t.Errorf("the right column moved to %v as the others scrolled", x)
	}
	shown := false
	for _, v := range app.Query("text:R0C15") {
		if x := pageX(v.Parent); x >= 100 && x+100 <= 300 {
			shown = true
		}
	}
	if !shown {
		t.Error("column 15 is not between the fixed columns")
	}
	app.Press("text:R2C19")
	if len(pressed) == 0 || pressed[len(pressed)-1] != (datatable.Selection{Row: 2, Column: 19}) {
		t.Errorf("a press on the right column selected %v", pressed)
	}
}

// A sortable column's sort control takes a tap at its center on a phone,
// where the adjacent resize handle's touch slop extends left from the
// trailing edge; the handle itself still resizes from its band, and on a
// non-sortable column from its slop too.
func TestDataTableSortControlTakesATapOnPhones(t *testing.T) {
	var (
		ref     datatable.Ref
		sorts   []datatable.Sort
		sel     []datatable.Selection
		resized []string
	)
	app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
		sort := core.NewSignal(cx, datatable.Sort{Key: "symbol"})
		return datatable.DataTable{
			TestID: "table", Ref: &ref, NoRowHeader: true,
			Columns: func() []datatable.Column {
				return []datatable.Column{
					{Key: "symbol", Title: "Symbol", Width: 96, Sortable: true, Fixed: true},
					{Key: "price", Title: "Price", Width: 96, Sortable: true, Align: datatable.AlignEndColumn},
					{Key: "plain", Title: "Plain", Width: 96},
					{Key: "volume", Title: "Volume", Width: 110, Sortable: true, Align: datatable.AlignEndColumn},
					{Key: "total", Title: "Total", Width: 96, Sortable: true, FixedRight: true},
				}
			},
			RowCount:          func() int { return 20 },
			Text:              func(row, col int) string { return fmt.Sprintf("R%dC%d", row, col) },
			Sort:              sort.Get,
			OnSortChange:      func(s datatable.Sort) { sort.Set(s); sorts = append(sorts, s) },
			OnSelectionChange: func(s datatable.Selection) { sel = append(sel, s) },
			OnColumnResize:    func(key string, w core.Points) { resized = append(resized, fmt.Sprint(key, " ", w)) },
			Style:             core.Style{Width: core.Pt(356), Height: core.Pt(300)},
		}
	}, nsgotest.Size(390, 844), nsgotest.Environment(core.Environment{OS: core.OSIOS, Idiom: core.IdiomPhone}))

	tapCenter := func(selector string) {
		v := app.Find(selector)
		app.PressAt(selector, core.Point{X: v.Frame.Size.Width / 2, Y: v.Frame.Size.Height / 2})
	}

	// Pinned left column: center and trailing edge of the 20pt sort button
	// must sort, not hit the resize handle's touch slop.
	tapCenter("id:sort:symbol")
	if len(sorts) != 1 || sorts[0] != (datatable.Sort{Key: "symbol", Descending: true}) {
		t.Fatalf("after tapping pinned sort button: sorts = %v, want [{symbol true}]", sorts)
	}
	symSort := app.Find("id:sort:symbol")
	app.PressAt("id:sort:symbol", core.Point{X: symSort.Frame.Size.Width - 1, Y: symSort.Frame.Size.Height / 2})
	if len(sorts) != 2 || sorts[1] != (datatable.Sort{}) {
		t.Fatalf("after tapping trailing edge of pinned sort button: sorts = %v, want unsorted", sorts)
	}

	// Scrolling column: center of its sort button must sort too.
	tapCenter("id:sort:price")
	if len(sorts) != 3 || sorts[2] != (datatable.Sort{Key: "price", Descending: false}) {
		t.Fatalf("after tapping scrolling sort button: sorts = %v, want price ascending", sorts)
	}

	// Right-pinned column: center of its sort button must sort.
	tapCenter("id:sort:total")
	if len(sorts) != 4 || sorts[3] != (datatable.Sort{Key: "total", Descending: false}) {
		t.Fatalf("after tapping right-pinned sort button: sorts = %v, want total ascending", sorts)
	}

	// After horizontal scroll, the newly revealed scrolling column's sort button must sort.
	ref.ScrollToColumn("volume", false)
	app.Settle()
	tapCenter("id:sort:volume")
	if len(sorts) != 5 || sorts[4] != (datatable.Sort{Key: "volume", Descending: false}) {
		t.Fatalf("after scrolling and tapping volume sort button: sorts = %v, want volume ascending", sorts)
	}

	// Tapping the title text still hits the header cell and selects the column.
	app.PressAt("text:Symbol", core.Point{X: 10, Y: 8})
	if len(sel) == 0 || sel[len(sel)-1] != (datatable.Selection{Row: -1, Column: 0}) {
		t.Fatalf("tapping header label selected %v, want column 0", sel)
	}

	// On a non-sortable column, a tap inside the resize handle's 10pt touch
	// slop passes through the label to the handle rather than selecting the column.
	selBefore := len(sel)
	plainHeader := app.Find("text:Plain").Parent.Parent
	app.PressAt("id:resize:plain", core.Point{X: -5, Y: plainHeader.Frame.Size.Height / 2})
	if len(sel) != selBefore {
		t.Fatalf("tapping non-sortable resize handle touch slop selected %v", sel[selBefore:])
	}

	// It is named by its column's title.
	if got := app.Find("id:resize:symbol").Props.Label; got != "Resize Symbol" {
		t.Fatalf("the resize handle is named %q, want Resize Symbol", got)
	}

	// The resize handle itself still accepts drags on sortable columns.
	app.Drag("id:resize:symbol", core.Point{X: 20})
	if len(resized) == 0 || resized[len(resized)-1] != "symbol 116" {
		t.Fatalf("dragging sortable column resize handle: resized = %v, want symbol 116", resized)
	}

	// The title cell has the actions of the controls inside it, which VoiceOver on iOS cannot reach.
	header := func(title string) *nsgotest.View { return app.Find("text:" + title + " >> nth=0").Parent.Parent }
	if got := header("Symbol").Props.ActionList(); len(got) != 3 || got[0].Label != app.Find("id:sort:symbol").Props.Label || got[1].Name != core.ActionIncrement || got[2].Name != core.ActionDecrement {
		t.Fatalf("the title cell of a sortable column has the actions %+v", got)
	}
	if got := header("Plain").Props.ActionList(); len(got) != 2 || got[0].Name != core.ActionIncrement {
		t.Fatalf("the title cell of a column that does not sort has the actions %+v", got)
	}
	n := len(sorts)
	app.AccessibilityAction("role:columnheader Symbol", "sort")
	if len(sorts) != n+1 || sorts[n].Key != "symbol" {
		t.Fatalf("the sort action asked for %v", sorts[n:])
	}
	for _, c := range []struct{ action, want string }{{core.ActionIncrement, "symbol 126"}, {core.ActionDecrement, "symbol 116"}} {
		app.AccessibilityAction("role:columnheader Symbol", c.action)
		if got := resized[len(resized)-1]; got != c.want {
			t.Fatalf("%s: the column is %q, want %q", c.action, got, c.want)
		}
	}
}

func makeColumns(n int) []datatable.Column {
	cols := make([]datatable.Column, n)
	for i := range cols {
		k := "c" + strconv.Itoa(i)
		cols[i] = datatable.Column{Key: k, Title: k, Width: 100}
	}
	return cols
}

func TestDataTableCopyCapsMultiSelectWideRowAndColumn(t *testing.T) {
	desktop := nsgotest.Environment(core.Environment{OS: core.OSMacOS, Idiom: core.IdiomDesktop})

	t.Run("MultiSelect1MRowsCellCap", func(t *testing.T) {
		var (
			ref   datatable.Ref
			calls int
		)
		cols := makeColumns(20)
		app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
			return datatable.DataTable{
				TestID:      "table",
				Ref:         &ref,
				MultiSelect: true,
				Columns:     func() []datatable.Column { return cols },
				RowCount:    func() int { return 1_000_000 },
				Text: func(row, col int) string {
					calls++
					return "x"
				},
				Style: core.Style{Width: core.Pt(400), Height: core.Pt(300)},
			}
		}, nsgotest.Size(400, 300), desktop)
		app.Focus("id:table")
		app.Key("down")
		app.Key("shift+end")
		calls = 0
		ref.Copy()
		app.Settle()
		if calls != 1_000_000 {
			t.Fatalf("MultiSelect 1M×20 copy read %d cells, want 1000000 (50000 rows × 20 cols)", calls)
		}
		if lines := strings.Count(app.Clipboard, "\n") + 1; lines != 50_000 {
			t.Fatalf("MultiSelect 1M×20 copied %d lines, want 50000", lines)
		}
	})

	t.Run("MultiSelect1MRowsRowCap", func(t *testing.T) {
		var (
			ref   datatable.Ref
			calls int
		)
		cols := makeColumns(2)
		app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
			return datatable.DataTable{
				TestID:      "table",
				Ref:         &ref,
				MultiSelect: true,
				Columns:     func() []datatable.Column { return cols },
				RowCount:    func() int { return 1_000_000 },
				Text: func(row, col int) string {
					calls++
					return "x"
				},
				Style: core.Style{Width: core.Pt(400), Height: core.Pt(300)},
			}
		}, nsgotest.Size(400, 300), desktop)
		app.Focus("id:table")
		app.Key("down")
		app.Key("shift+end")
		calls = 0
		ref.Copy()
		app.Settle()
		if calls != 200_000 {
			t.Fatalf("MultiSelect 1M×2 copy read %d cells, want 200000 (100000 rows × 2 cols)", calls)
		}
		if lines := strings.Count(app.Clipboard, "\n") + 1; lines != 100_000 {
			t.Fatalf("MultiSelect 1M×2 copied %d lines, want 100000", lines)
		}
	})

	t.Run("SingleRow100kColumnsCap", func(t *testing.T) {
		var (
			ref   datatable.Ref
			calls int
		)
		cols := makeColumns(100_000)
		app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
			return datatable.DataTable{
				TestID:   "table",
				Ref:      &ref,
				Columns:  func() []datatable.Column { return cols },
				RowCount: func() int { return 5 },
				Text: func(row, col int) string {
					calls++
					return "x"
				},
				Style: core.Style{Width: core.Pt(400), Height: core.Pt(300)},
			}
		}, nsgotest.Size(400, 300), desktop)
		ref.Select(datatable.Selection{Row: 0, Column: -1})
		app.Settle()
		calls = 0
		ref.Copy()
		app.Settle()
		if calls != 10_000 {
			t.Fatalf("selRow on 100k columns read %d cells, want 10000", calls)
		}
		if gotCols := strings.Count(app.Clipboard, "\t") + 1; gotCols != 10_000 {
			t.Fatalf("selRow on 100k columns copied %d columns, want 10000", gotCols)
		}
	})

	t.Run("MultiSelectWide100kColumnsCap", func(t *testing.T) {
		var (
			ref   datatable.Ref
			calls int
		)
		cols := makeColumns(100_000)
		app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
			return datatable.DataTable{
				TestID:      "table",
				Ref:         &ref,
				MultiSelect: true,
				Columns:     func() []datatable.Column { return cols },
				RowCount:    func() int { return 200 },
				Text: func(row, col int) string {
					calls++
					return "x"
				},
				Style: core.Style{Width: core.Pt(400), Height: core.Pt(300)},
			}
		}, nsgotest.Size(400, 300), desktop)
		app.Focus("id:table")
		app.Key("down")
		app.Key("shift+end")
		calls = 0
		ref.Copy()
		app.Settle()
		if calls != 1_000_000 {
			t.Fatalf("MultiSelect 200×100k read %d cells, want 1000000 (100 rows × 10000 cols)", calls)
		}
		if lines := strings.Count(app.Clipboard, "\n") + 1; lines != 100 {
			t.Fatalf("MultiSelect 200×100k copied %d lines, want 100", lines)
		}
	})

	t.Run("SingleColumn1MRowsCap", func(t *testing.T) {
		var (
			ref   datatable.Ref
			calls int
		)
		cols := makeColumns(3)
		app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
			return datatable.DataTable{
				TestID:   "table",
				Ref:      &ref,
				Columns:  func() []datatable.Column { return cols },
				RowCount: func() int { return 1_000_000 },
				Text: func(row, col int) string {
					calls++
					return "x"
				},
				Style: core.Style{Width: core.Pt(400), Height: core.Pt(300)},
			}
		}, nsgotest.Size(400, 300), desktop)
		ref.Select(datatable.Selection{Row: -1, Column: 0})
		app.Settle()
		calls = 0
		ref.Copy()
		app.Settle()
		if calls != 100_000 {
			t.Fatalf("selColumn on 1M rows read %d cells, want 100000", calls)
		}
		if lines := strings.Count(app.Clipboard, "\n") + 1; lines != 100_000 {
			t.Fatalf("selColumn on 1M rows copied %d lines, want 100000", lines)
		}
	})
}

func TestDataTableMultiSelectResizeAppendAndShrink(t *testing.T) {
	var (
		ref   datatable.Ref
		count *core.Signal[int]
	)
	app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
		count = core.NewSignal(cx, 200_000)
		return datatable.DataTable{
			TestID:      "table",
			Ref:         &ref,
			MultiSelect: true,
			Columns:     func() []datatable.Column { return tableColumns(5) },
			RowCount:    count.Get,
			Text:        func(row, col int) string { return fmt.Sprintf("R%dC%d", row, col) },
			Style:       core.Style{Width: core.Pt(400), Height: core.Pt(300)},
		}
	}, nsgotest.Size(400, 300), nsgotest.Environment(core.Environment{OS: core.OSMacOS, Idiom: core.IdiomDesktop}))

	app.Press("text:R0C1")
	app.Key("shift+end")
	got := ref.SelectedRows()
	if len(got) != 200_000 || got[0] != 0 || got[len(got)-1] != 199_999 {
		t.Fatalf("after Shift+End: len=%d, want 200000", len(got))
	}

	// Column resize preserves the 200k-row selection.
	ref.SetColumnWidth("c1", 180)
	app.Settle()
	got = ref.SelectedRows()
	if len(got) != 200_000 || got[0] != 0 || got[len(got)-1] != 199_999 {
		t.Fatalf("after column resize: len=%d, want 200000", len(got))
	}

	// Appending rows preserves the 200k-row selection.
	app.Post(func() { count.Set(200_005) })
	app.Settle()
	got = ref.SelectedRows()
	if len(got) != 200_000 || got[0] != 0 || got[len(got)-1] != 199_999 {
		t.Fatalf("after appending rows: len=%d, want 200000", len(got))
	}

	// Shrinking rows clamps the selection cleanly.
	app.Post(func() { count.Set(50_000) })
	app.Settle()
	got = ref.SelectedRows()
	if len(got) != 50_000 || got[0] != 0 || got[len(got)-1] != 49_999 {
		t.Fatalf("after shrinking rows: len=%d, want 50000", len(got))
	}
}

// cellSelected reports whether the cell showing text is selected to
// accessibility.
func cellSelected(t *testing.T, app *nsgotest.App, text string) bool {
	t.Helper()
	v := app.Find("text:" + text)
	for v != nil && v.Props.Role != core.RoleCell {
		v = v.Parent
	}
	if v == nil {
		t.Fatalf("no cell shows %s", text)
	}
	return v.Props.Selected
}

// TestDataTableSelectsCellRanges selects a rectangle of cells with Shift
// and a press, Shift and the arrows and a mouse drag, marks each of its
// cells, copies them and collapses it with a plain arrow; the app's range
// shows, with its active cell kept inside it.
func TestDataTableSelectsCellRanges(t *testing.T) {
	var (
		ref     datatable.Ref
		changes []datatable.Selection
	)
	given := datatable.NoTableSelection
	var app *nsgotest.App
	var setGiven func(datatable.Selection)
	app = nsgotest.Start(t, func(cx *core.Scope) core.Node {
		sel := core.NewSignal(cx, given)
		setGiven = sel.Set
		return datatable.DataTable{
			TestID:          "table",
			Ref:             &ref,
			CellSelect:      func() bool { return true },
			CellRangeSelect: true,
			Selection:       sel.Get,
			Columns: func() []datatable.Column {
				return []datatable.Column{{Key: "a", Title: "A"}, {Key: "b", Title: "B"}, {Key: "c", Title: "C"}, {Key: "d", Title: "D"}}
			},
			RowCount:          func() int { return 6 },
			Text:              func(row, col int) string { return fmt.Sprintf("%c%d", 'a'+col, row) },
			Style:             core.Style{Width: core.Pt(500), Height: core.Pt(300)},
			OnSelectionChange: func(s datatable.Selection) { changes = append(changes, s) },
		}
	}, nsgotest.Size(500, 300), nsgotest.Environment(core.Environment{OS: core.OSMacOS, Idiom: core.IdiomDesktop}))
	last := func() datatable.Selection {
		t.Helper()
		if len(changes) == 0 {
			t.Fatal("no selection change")
		}
		return changes[len(changes)-1]
	}
	rng := func(r0, c0, r1, c1 int) datatable.Selection {
		return datatable.Selection{Row: r0, Column: c0, Range: datatable.CellRange{StartRow: r0, StartColumn: c0, EndRow: r1, EndColumn: c1}}
	}
	app.Press("text:b1")
	app.PressWith("text:c3", driver.Modifiers{Shift: true})
	if got := last(); got != rng(1, 1, 3, 2) {
		t.Fatalf("Shift-press selected %+v, want b1 to c3", got)
	}
	for _, c := range []string{"b1", "c1", "b2", "c3"} {
		if !cellSelected(t, app, c) {
			t.Errorf("%s is not selected in the range", c)
		}
	}
	for _, c := range []string{"a1", "d1", "b0", "b4"} {
		if cellSelected(t, app, c) {
			t.Errorf("%s outside the range is selected", c)
		}
	}
	app.Key("mod+c")
	if want := "b1\tc1\nb2\tc2\nb3\tc3"; app.Clipboard != want {
		t.Errorf("copied %q, want %q", app.Clipboard, want)
	}
	app.Key("shift+right")
	app.Key("shift+up")
	if got := ref.Selection(); got != rng(1, 1, 2, 3) {
		t.Fatalf("Shift with arrows selected %+v, want b1 to d2", got)
	}
	// Back over its start, the range becomes the start's cell.
	app.Key("shift+up")
	app.Key("shift+left")
	app.Key("shift+left")
	if got := ref.Selection(); got != (datatable.Selection{Row: 1, Column: 1}) {
		t.Fatalf("selection %+v, want the cell b1", got)
	}
	// A plain arrow leaves a range for a cell next to its active one.
	app.Key("shift+down")
	app.Key("down")
	if got := ref.Selection(); got != (datatable.Selection{Row: 2, Column: 1}) {
		t.Fatalf("a plain arrow selected %+v, want b2", got)
	}
	// A mouse drag selects from the cell it starts on to the one under it,
	// and the press it ends in keeps the range.
	app.MouseDown("text:a0", driver.MouseButtonLeft)
	app.Hover("text:a1")
	app.Hover("text:b2")
	app.MouseUp("text:b2", driver.MouseButtonLeft)
	app.PressAt("id:data-table-hit", driver.Point{X: 220, Y: 80})
	if got := last(); got != rng(0, 0, 2, 1) {
		t.Fatalf("a drag selected %+v, want a0 to b2", got)
	}
	if !cellSelected(t, app, "a2") || cellSelected(t, app, "c2") {
		t.Error("the dragged range marks the wrong cells")
	}
	app.Key("mod+c")
	if want := "a0\tb0\na1\tb1\na2\tb2"; app.Clipboard != want {
		t.Errorf("copied %q, want %q", app.Clipboard, want)
	}
	// The app's range shows; an active cell outside it is its start.
	n := len(changes)
	setGiven(datatable.Selection{Row: 5, Column: 0, Range: datatable.CellRange{StartRow: 4, StartColumn: 3, EndRow: 3, EndColumn: 2}})
	app.Settle()
	if got := ref.Selection(); got != (datatable.Selection{Row: 4, Column: 3, Range: datatable.CellRange{StartRow: 4, StartColumn: 3, EndRow: 3, EndColumn: 2}}) {
		t.Fatalf("the app's range is %+v", got)
	}
	if !cellSelected(t, app, "c3") || !cellSelected(t, app, "d4") || cellSelected(t, app, "b3") {
		t.Error("the app's range marks the wrong cells")
	}
	if len(changes) != n {
		t.Error("the app's selection was reported back")
	}
	ref.Select(rng(0, 3, 0, 0))
	app.Key("mod+c")
	if want := "a0\tb0\tc0\td0"; app.Clipboard != want {
		t.Errorf("copied %q, want %q", app.Clipboard, want)
	}
}

func TestDataTableDoublePressCountsOnlySameTarget(t *testing.T) {
	var (
		presses []datatable.Press
		doubles [][2]int
	)
	app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
		return datatable.DataTable{
			TestID:      "table",
			NoRowHeader: true,
			RowHeight:   32,
			Columns: func() []datatable.Column {
				return []datatable.Column{
					{Key: "a", Title: "A", Width: 100},
					{Key: "b", Title: "B", Width: 100},
				}
			},
			RowCount:      func() int { return 4 },
			Text:          func(row, col int) string { return fmt.Sprintf("%c%d", 'a'+col, row) },
			Style:         core.Style{Width: core.Pt(240), Height: core.Pt(200)},
			OnRowPress:    func(p datatable.Press) { presses = append(presses, p) },
			OnDoublePress: func(row, col int) { doubles = append(doubles, [2]int{row, col}) },
		}
	}, nsgotest.Size(300, 260), nsgotest.Environment(core.Environment{OS: core.OSMacOS, Idiom: core.IdiomDesktop}))

	// Quickly pressing row 0 then adjacent row 1 within the platform click
	// distance must restart at Clicks=1 and not fire OnDoublePress.
	app.PressAt("id:data-table-hit", driver.Point{X: 50, Y: 31})
	app.PressAt("id:data-table-hit", driver.Point{X: 50, Y: 33})
	if len(presses) != 2 || presses[0].Row != 0 || presses[0].Clicks != 1 || presses[1].Row != 1 || presses[1].Clicks != 1 {
		t.Fatalf("cross-row presses = %+v, want row 0 (1) then row 1 (1)", presses)
	}
	if len(doubles) != 0 {
		t.Fatalf("cross-row quick press fired OnDoublePress: %v", doubles)
	}
	// A third quick press on row 1 is row 1's second click and fires OnDoublePress.
	app.PressAt("id:data-table-hit", driver.Point{X: 50, Y: 33})
	if len(presses) != 3 || presses[2].Row != 1 || presses[2].Column != 0 || presses[2].Clicks != 2 {
		t.Fatalf("second press on row 1 = %+v, want clicks=2", presses)
	}
	if !slices.Equal(doubles, [][2]int{{1, 0}}) {
		t.Fatalf("doubles = %v, want [[1 0]]", doubles)
	}
	// Quickly pressing across a column boundary on the same row restarts at 1.
	app.Advance(time.Second)
	presses, doubles = nil, nil
	app.PressAt("id:data-table-hit", driver.Point{X: 99, Y: 16})
	app.PressAt("id:data-table-hit", driver.Point{X: 101, Y: 16})
	if len(presses) != 2 || presses[0].Column != 0 || presses[0].Clicks != 1 || presses[1].Column != 1 || presses[1].Clicks != 1 {
		t.Fatalf("cross-column presses = %+v, want col 0 (1) then col 1 (1)", presses)
	}
	if len(doubles) != 0 {
		t.Fatalf("cross-column quick press fired OnDoublePress: %v", doubles)
	}
	// Double-pressing a column header still reports (-1, def).
	app.Advance(time.Second)
	app.DoublePress("text:B")
	if !slices.Equal(doubles, [][2]int{{-1, 1}}) {
		t.Fatalf("header double press = %v, want [[-1 1]]", doubles)
	}
}

func TestDataTableIgnoresNaNColumnWidth(t *testing.T) {
	var (
		ref     datatable.Ref
		resized []string
	)
	app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
		return datatable.DataTable{
			TestID: "table",
			Ref:    &ref,
			Columns: func() []datatable.Column {
				return []datatable.Column{
					{Key: "a", Title: "A", Width: core.Points(math.NaN())},
					{Key: "b", Title: "B", Width: 90},
				}
			},
			RowCount:       func() int { return 2 },
			Text:           func(row, col int) string { return fmt.Sprintf("%d:%d", row, col) },
			Style:          core.Style{Width: core.Pt(300), Height: core.Pt(160)},
			OnColumnResize: func(key string, w core.Points) { resized = append(resized, fmt.Sprint(key, " ", w)) },
		}
	}, nsgotest.Size(320, 200))

	widths := ref.ColumnWidths()
	if len(widths) != 2 || widths[0] != 120 || widths[1] != 90 {
		t.Fatalf("initial widths with NaN = %v, want [120 90]", widths)
	}
	ref.SetColumnWidth("b", core.Points(math.NaN()))
	app.Settle()
	if got := ref.ColumnWidths(); !slices.Equal(got, widths) || len(resized) != 0 {
		t.Fatalf("after SetColumnWidth(NaN): widths=%v resized=%v, want unchanged %v", got, resized, widths)
	}
}

func TestDataTableTabStepsCellsAndLeavesAtEdges(t *testing.T) {
	var (
		sel  datatable.Selection
		next int
	)
	app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
		return core.View{Children: []core.Node{
			datatable.DataTable{
				TestID:     "table",
				CellSelect: func() bool { return true },
				Columns: func() []datatable.Column {
					return []datatable.Column{{Key: "symbol", Title: "Symbol"}, {Key: "last", Title: "Last"}}
				},
				RowCount:          func() int { return 2 },
				Text:              func(row, col int) string { return fmt.Sprintf("r%dc%d", row, col) },
				Style:             core.Style{Width: core.Pt(320), Height: core.Pt(140)},
				OnSelectionChange: func(s datatable.Selection) { sel = s },
			},
			core.View{
				TestID:    "next",
				Role:      core.RoleButton,
				Label:     "Next",
				Focusable: func() bool { return true },
				OnPress:   func(core.PressEvent) {},
				OnFocus:   func() { next++ },
				Style:     core.Style{Width: core.Pt(80), Height: core.Pt(30)},
			},
		}}
	}, nsgotest.Size(400, 260), nsgotest.Environment(core.Environment{OS: core.OSLinux, Idiom: core.IdiomDesktop}))

	// Forward Tab steps along the row, onto the next row, then leaves after the last cell.
	app.Press("text:r0c0")
	if sel != (datatable.Selection{Row: 0, Column: 0}) || next != 0 {
		t.Fatalf("after press: sel=%+v next=%d", sel, next)
	}
	for _, want := range []datatable.Selection{{Row: 0, Column: 1}, {Row: 1, Column: 0}, {Row: 1, Column: 1}} {
		app.Key("tab")
		if sel != want || next != 0 {
			t.Fatalf("after tab: sel=%+v next=%d, want %+v", sel, next, want)
		}
	}
	app.Key("tab")
	if next != 1 || !app.Find("id:next").Focused {
		t.Fatalf("Tab past last cell did not leave table: next=%d focused=%v", next, app.Find("id:next").Focused)
	}

	// Backward Shift+Tab steps back across rows and leaves before the first cell.
	app.Press("text:r1c1")
	for _, want := range []datatable.Selection{{Row: 1, Column: 0}, {Row: 0, Column: 1}, {Row: 0, Column: 0}} {
		app.Key("shift+tab")
		if sel != want || next != 1 {
			t.Fatalf("after shift+tab: sel=%+v next=%d, want %+v", sel, next, want)
		}
	}
	app.Key("shift+tab")
	if next != 2 || !app.Find("id:next").Focused {
		t.Fatalf("Shift+Tab before first cell did not leave table: next=%d focused=%v", next, app.Find("id:next").Focused)
	}

	// Escape clears selection, then releases focus so Shift+Tab moves without re-entering.
	app.Press("text:r0c0")
	app.Key("escape")
	app.Key("escape")
	if app.Find("id:table").Focused {
		t.Fatal("second Escape did not blur the table")
	}
}

func TestDataTableTabEdgesRecomputeWhenRowsOrColumnsChange(t *testing.T) {
	var (
		rowCount   *core.Signal[int]
		colMode    *core.Signal[int]
		cellSelect *core.Signal[bool]
		sel        datatable.Selection
		next       int
	)
	app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
		rowCount = core.NewSignal(cx, 2)
		colMode = core.NewSignal(cx, 0)
		cellSelect = core.NewSignal(cx, true)
		return core.View{Children: []core.Node{
			datatable.DataTable{
				TestID:     "table",
				CellSelect: cellSelect.Get,
				Columns: func() []datatable.Column {
					id := datatable.Column{Key: "id", Title: "ID", NoSelect: colMode.Get() != 3}
					switch colMode.Get() {
					case 1:
						// Append a selectable trailing column.
						return []datatable.Column{id, {Key: "symbol", Title: "Symbol"}, {Key: "last", Title: "Last"}, {Key: "change", Title: "Change"}}
					case 2:
						// Make the trailing column non-selectable.
						return []datatable.Column{id, {Key: "symbol", Title: "Symbol"}, {Key: "last", Title: "Last"}, {Key: "change", Title: "Change", NoSelect: true}}
					default:
						return []datatable.Column{id, {Key: "symbol", Title: "Symbol"}, {Key: "last", Title: "Last"}}
					}
				},
				RowCount: rowCount.Get,
				Text: func(row, col int) string {
					return fmt.Sprintf("R%dC%d", row, col)
				},
				Style:             core.Style{Width: core.Pt(520), Height: core.Pt(160)},
				OnSelectionChange: func(s datatable.Selection) { sel = s },
			},
			core.View{
				TestID:    "next",
				Role:      core.RoleButton,
				Label:     "Next",
				Focusable: func() bool { return true },
				OnPress:   func(core.PressEvent) {},
				OnFocus:   func() { next++ },
				Style:     core.Style{Width: core.Pt(80), Height: core.Pt(30)},
			},
		}}
	}, nsgotest.Size(560, 260), nsgotest.Environment(core.Environment{OS: core.OSLinux, Idiom: core.IdiomDesktop}))

	// Columns are [id (NoSelect), symbol (1), last (2)]; focus last cell (1, 2).
	app.Press("text:R1C2")
	if sel != (datatable.Selection{Row: 1, Column: 2}) {
		t.Fatalf("sel = %+v, want (1, 2)", sel)
	}
	// Growing rows re-binds Tab to reach the new row.
	app.Post(func() { rowCount.Set(3) })
	app.Settle()
	app.Key("tab")
	if sel != (datatable.Selection{Row: 2, Column: 1}) || next != 0 {
		t.Fatalf("after growing rows and Tab: sel=%+v next=%d, want (2, 1)", sel, next)
	}
	// Stepping back to (1, 2) and shrinking rows back to 2 unbinds Tab so focus leaves.
	app.Key("shift+tab")
	app.Post(func() { rowCount.Set(2) })
	app.Settle()
	app.Key("tab")
	if next != 1 {
		t.Fatalf("after shrinking rows and Tab: next=%d, want 1", next)
	}

	// Re-focus last cell (1, 2), append a selectable column (3): Tab enters column 3.
	app.Press("text:R1C2")
	app.Post(func() { colMode.Set(1) })
	app.Settle()
	app.Key("tab")
	if sel != (datatable.Selection{Row: 1, Column: 3}) || next != 1 {
		t.Fatalf("after appending column and Tab: sel=%+v next=%d, want (1, 3)", sel, next)
	}
	// Step back to (1, 2) and make trailing column NoSelect: Tab leaves.
	app.Key("shift+tab")
	app.Post(func() { colMode.Set(2) })
	app.Settle()
	app.Key("tab")
	if next != 2 {
		t.Fatalf("after marking trailing column NoSelect and Tab: next=%d, want 2", next)
	}

	// Restore default columns, focus first selectable cell (0, 1), then make leading
	// column id (0) selectable: Shift+Tab enters column 0 instead of leaving.
	app.Post(func() { colMode.Set(0) })
	app.Settle()
	app.Press("text:R0C1")
	app.Post(func() { colMode.Set(3) })
	app.Settle()
	app.Key("shift+tab")
	if sel != (datatable.Selection{Row: 0, Column: 0}) || next != 2 {
		t.Fatalf("after enabling leading column and Shift+Tab: sel=%+v next=%d, want (0, 0)", sel, next)
	}
	// Move back to column 1 (Symbol) and mark leading column NoSelect again: Shift+Tab leaves.
	app.Key("tab")
	app.Post(func() { colMode.Set(0) })
	app.Settle()
	app.Key("shift+tab")
	if next != 3 {
		t.Fatalf("after disabling leading column and Shift+Tab: next=%d, want 3", next)
	}

	// Shrinking RowCount to 0 while focused unbinds Tab so focus leaves.
	app.Press("text:R0C1")
	app.Post(func() { rowCount.Set(0) })
	app.Settle()
	app.Key("tab")
	if next != 4 {
		t.Fatalf("after shrinking rows to 0 and Tab: next=%d, want 4", next)
	}

	// Turning CellSelect off while focused on (0, 1) unbinds Tab so focus leaves.
	app.Post(func() { rowCount.Set(2) })
	app.Settle()
	app.Press("text:R0C1")
	app.Post(func() { cellSelect.Set(false) })
	app.Settle()
	app.Key("tab")
	if next != 5 {
		t.Fatalf("after disabling CellSelect and Tab: next=%d, want 5", next)
	}
}

func TestDataTableHeaderDragCancelsEnclosingPress(t *testing.T) {
	outerPresses := 0
	sorts := 0
	app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
		return core.View{
			TestID:  "wrap",
			Style:   core.Style{Width: core.Pt(400), Height: core.Pt(200)},
			OnPress: func(core.PressEvent) { outerPresses++ },
			Children: []core.Node{
				datatable.DataTable{
					TestID: "table",
					Columns: func() []datatable.Column {
						return []datatable.Column{
							{Key: "a", Title: "ColA", Width: 100, Sortable: true},
							{Key: "b", Title: "ColB", Width: 100, Sortable: true},
							{Key: "c", Title: "ColC", Width: 100, Sortable: true},
						}
					},
					RowCount:     func() int { return 3 },
					Text:         func(row, col int) string { return fmt.Sprintf("R%dC%d", row, col) },
					OnSortChange: func(datatable.Sort) { sorts++ },
					Style:        core.Style{Width: core.Pt(350), Height: core.Pt(160)},
				},
			},
		}
	}, nsgotest.Size(400, 200), nsgotest.Environment(core.Environment{OS: core.OSMacOS, Idiom: core.IdiomDesktop}))

	// Dragging a movable column header out past moveSlop and back must not fire OnSort or enclosing OnPress.
	hdr := app.Find("text:ColA")
	mid := core.Point{X: hdr.Frame.Size.Width / 2, Y: hdr.Frame.Size.Height / 2}
	f := app.Touch("text:ColA", mid)
	f.Move(core.Point{X: mid.X + 20, Y: mid.Y})
	f.Move(mid)
	f.Lift()
	if outerPresses != 0 || sorts != 0 {
		t.Fatalf("header drag leaked presses: outerPresses=%d sorts=%d, want 0/0", outerPresses, sorts)
	}
}

// TestFitColumnAtFontScale gives a fitted column and the row numbers the width their text takes at the user's text size.
func TestFitColumnAtFontScale(t *testing.T) {
	const text = "a cell with quite some text in it"
	for _, scale := range []float32{0.8, 1, 2} {
		ref := &datatable.Ref{}
		var measured float32
		nsgotest.Start(t, func(cx *core.Scope) core.Node {
			measured = cx.MeasureText(text, core.Font{Size: 14 * core.Points(scale)}).Width
			return datatable.DataTable{Ref: ref, Columns: func() []datatable.Column { return tableColumns(3) }, RowCount: func() int { return 10 },
				Text: func(row, col int) string { return text }, Style: core.Style{Width: core.Pt(900), Height: core.Pt(400)}}
		}, nsgotest.Environment(core.Environment{OS: core.OSMacOS, Idiom: core.IdiomDesktop, FontScale: scale}))
		if got, ok := ref.FitColumn("c2"); !ok || float32(got) < measured || float32(got) > measured+20 {
			t.Errorf("at %v the column is %v wide, want room for %v", scale, got, measured)
		}
	}
}

// The title of an end-aligned column lines up with its cells whatever the
// resizable header adds to keep clear of the resize handle: the cell's own
// padding counts first, and only what it lacks of the handle's band is a margin.
func TestDataTableResizableTitleAlignsWithCells(t *testing.T) {
	left := func(app *nsgotest.App, selector string) float32 {
		return pageX(app.Find(selector))
	}
	right := func(app *nsgotest.App, selector string) float32 {
		v := app.Find(selector)
		return pageX(v) + float32(v.Frame.Size.Width)
	}
	table := func(dir core.LayoutDirection, cellStyle core.Style) core.Node {
		return core.View{
			Style: core.Style{LayoutDirection: dir},
			Children: []core.Node{datatable.DataTable{
				TestID: "table", NoRowHeader: true,
				Columns: func() []datatable.Column {
					return []datatable.Column{
						{Key: "price", Title: "Price", Width: 120, Align: datatable.AlignEndColumn},
						{Key: "fixed", Title: "Fixed", Width: 120, Align: datatable.AlignEndColumn, NoResize: true},
					}
				},
				RowCount: func() int { return 1 },
				Text:     func(row, col int) string { return []string{"99.99", "42"}[col] },
				Styles:   datatable.Styles{HeaderCell: cellStyle, Cell: cellStyle},
				Style:    core.Style{Width: core.Pt(240), Height: core.Pt(120)},
			}},
		}
	}

	app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
		return table(core.DirectionLTR, core.Style{Padding: core.Symmetric(0, 10)})
	}, nsgotest.Size(320, 200))
	for col, text := range []string{"Price", "Fixed"} {
		t.Run(text, func(t *testing.T) {
			if title, cell := right(app, "text:"+text), right(app, "text:"+[]string{"99.99", "42"}[col]); title != cell {
				t.Errorf("title ends at %v, cells at %v; want the same edge", title, cell)
			}
		})
	}

	app = nsgotest.Start(t, func(cx *core.Scope) core.Node {
		return table(core.DirectionLTR, core.Style{Padding: core.Symmetric(0, 1)})
	}, nsgotest.Size(320, 200))
	header := app.Find("text:Price").Parent.Parent
	if gap := pageX(header) + float32(header.Frame.Size.Width) - right(app, "text:Price"); gap < 3 {
		t.Errorf("with 1pt of padding the title ends %v before the header's edge, want at least the handle band (3)", gap)
	}

	for _, tc := range []struct {
		name  string
		style core.Style
	}{
		{"rtl logical", core.Style{Padding: core.Symmetric(0, 10)}},
		{"rtl physical", core.Style{Padding: core.Edges{Left: 10, Right: 10}, PhysicalEdges: core.PhysicalEdges{Padding: core.SideLeft | core.SideRight}}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			rtlApp := nsgotest.Start(t, func(cx *core.Scope) core.Node {
				return table(core.DirectionRTL, tc.style)
			}, nsgotest.Size(320, 200))
			for col, text := range []string{"Price", "Fixed"} {
				if title, cell := left(rtlApp, "text:"+text), left(rtlApp, "text:"+[]string{"99.99", "42"}[col]); title != cell {
					t.Errorf("%s: title ends at %v, cells at %v; want the same edge", text, title, cell)
				}
			}
		})
	}

	rtlTight := nsgotest.Start(t, func(cx *core.Scope) core.Node {
		return table(core.DirectionRTL, core.Style{Padding: core.Symmetric(0, 1)})
	}, nsgotest.Size(320, 200))
	rtlHeader := rtlTight.Find("text:Price").Parent.Parent
	if gap := left(rtlTight, "text:Price") - pageX(rtlHeader); gap < 3 {
		t.Errorf("RTL with 1pt of padding the title ends %v after the header's trailing edge, want at least the handle band (3)", gap)
	}
}

// The key that opens context menus opens the selected row's or cell's, at it (#5752).
func TestContextMenuKeyNamesTheSelection(t *testing.T) {
	for _, cells := range []bool{false, true} {
		var menus []datatable.ContextMenu
		app := nsgotest.Start(t, func(*core.Scope) core.Node {
			return datatable.DataTable{TestID: "table", Style: core.Style{Height: core.Pt(200)}, CellSelect: func() bool { return cells },
				Columns:       func() []datatable.Column { return []datatable.Column{{Key: "a", Title: "A"}, {Key: "b", Title: "B"}} },
				RowCount:      func() int { return 5 },
				Text:          func(row, col int) string { return fmt.Sprintf("%c%d", 'a'+col, row) },
				OnContextMenu: func(m datatable.ContextMenu) { menus = append(menus, m) },
			}
		}, nsgotest.Size(400, 300), nsgotest.Environment(core.Environment{OS: core.OSWindows, Idiom: core.IdiomDesktop}))
		app.Press("text:b2")
		app.Key("shift+f10")
		want := -1
		if cells {
			want = 1
		}
		cell := app.Find("text:b2").Bounds()
		if len(menus) != 1 || menus[0].Row != 2 || menus[0].Column != want || menus[0].At.Y < cell.Origin.Y {
			t.Errorf("cells %v: the key asked %+v, want row 2 and column %d", cells, menus, want)
		}
	}
}

func TestDataTableInDynamic(t *testing.T) {
	var item *core.Signal[string]
	var rev *core.Signal[int]
	app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
		item = core.NewSignal(cx, "a")
		rev = core.NewSignal(cx, 0)
		return core.Dynamic(func(*core.Scope) core.Node {
			cur := item.Get()
			rev.Get()
			return datatable.DataTable{
				Columns:  func() []datatable.Column { return []datatable.Column{{Key: "a", Title: "A", Width: 200}} },
				RowCount: func() int { return 500 },
				Text:     func(row, _ int) string { return fmt.Sprintf("%s-%03d", cur, row) },
				Style:    core.Style{Width: core.Pt(300), Height: core.Pt(200)},
			}
		})
	}, nsgotest.Size(400, 400))
	scroll := app.Find("id:data-table-scroll")
	scrollID := scroll.ID
	app.Scroll("id:data-table-scroll", 3000)
	app.Settle()

	visibleRow := func(prefix string) string {
		var shown []string
		for i := range 500 {
			s := fmt.Sprintf("%03d", i)
			if app.Exists(fmt.Sprintf("text:%s-%s", prefix, s)) {
				shown = append(shown, s)
			}
		}
		if len(shown) == 0 {
			return ""
		}
		return shown[len(shown)/2]
	}
	beforeRow := visibleRow("a")
	if beforeRow == "" || beforeRow == "000" {
		t.Fatalf("scrolled table shows row %q, want a scrolled row past 000", beforeRow)
	}

	// Switching items hands the scroll view on and must lay out rows in view, not row 0.
	app.Post(func() { item.Set("b") })
	app.Settle()
	afterSwitch := app.Find("id:data-table-scroll")
	if afterSwitch.ID != scrollID {
		t.Fatalf("scroll view ID changed %d -> %d", scrollID, afterSwitch.ID)
	}
	if y := afterSwitch.Offset.Y; y != 0 && app.Exists("text:b-000") {
		t.Fatalf("after switching item: the view is at %v, but the table lays out its first rows", y)
	}
	if !app.Exists("text:b-" + beforeRow) {
		t.Fatalf("after switching item: expected row b-%s in view at offset %v", beforeRow, afterSwitch.Offset.Y)
	}

	// Rerunning the Dynamic for the same item must keep laying out rows in view.
	app.Post(func() { rev.Set(1) })
	app.Settle()
	afterSame := app.Find("id:data-table-scroll")
	if afterSame.ID != scrollID {
		t.Fatalf("same-item rerun: scroll view ID changed %d -> %d", scrollID, afterSame.ID)
	}
	if y := afterSame.Offset.Y; y != 0 && app.Exists("text:b-000") {
		t.Fatalf("after same-item rerun: the view is at %v, but the table lays out its first rows", y)
	}
	if !app.Exists("text:b-" + beforeRow) {
		t.Fatalf("after same-item rerun: expected row b-%s in view at offset %v", beforeRow, afterSame.Offset.Y)
	}
}
