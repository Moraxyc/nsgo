package datatable

import (
	"math"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/nsgo-dev/nsgo/base/internal/parts"
	"github.com/nsgo-dev/nsgo/base/internal/window"
	"github.com/nsgo-dev/nsgo/core"
)

const (
	// tableColumnWidth, tableMinWidth and tableMaxWidth are a column's
	// width and limits unless it gives its own.
	tableColumnWidth = 120
	tableMinWidth    = 20
	tableMaxWidth    = 1200
	// sortWidth is the room a sortable title keeps for its sort button.
	sortWidth = 20
	// fitRows is the rows around the view a column's fit measures, at most.
	fitRows = 500
	// copyRows, copyCols and copyCells bound how many rows, columns and
	// total cells Copy writes to the clipboard synchronously.
	copyRows  = 100_000
	copyCols  = 10_000
	copyCells = 1_000_000
	// moveSlop is how far a mouse drags a title before moving its column,
	// and touchMoveSlop a finger's: a finger wobbles more in a press, and
	// touch scrolling starts at 10.
	moveSlop      = 4
	touchMoveSlop = 8
	// handleDoublePress is the longest between two presses of a resize
	// handle that fit its column.
	handleDoublePress = 400 * time.Millisecond
	// rowChunk and columnChunk are the rows and columns a scaled table
	// places its rows and columns relative to.
	rowChunk    = 1024
	columnChunk = 256
)

// Align is where a column's cells and title put their content.
type Align uint8

const (
	AlignStartColumn Align = iota
	AlignCenterColumn
	AlignEndColumn
)

// Column is a column of a DataTable.
type Column struct {
	// Key names the column among the others: the name events and the ref
	// use.
	Key string
	// Title is its title's text; Key when empty.
	Title string
	// Width is its width (120 when 0); MinWidth and MaxWidth bound what a
	// drag or a fit makes it (20 and 1200 when 0).
	Width, MinWidth, MaxWidth core.Points
	// FitPadding is room for the app's padding, icons or badges, added to
	// the widest title or cell text when fitting the column.
	FitPadding core.Points
	Align      Align
	// Sortable gives its title a sort button that asks for a sort.
	Sortable bool
	// Fixed keeps it at the left while the other columns scroll under it;
	// fixed columns lead, in their order. With FixedRight too it stays at
	// the right instead, those columns closing the order.
	Fixed, FixedRight bool
	// NoResize and NoMove keep a drag of its edge or title from resizing
	// or moving it; NoSelect keeps it and its cells out of selection (a
	// column of buttons).
	NoResize, NoMove, NoSelect bool
	// CellStyle styles its cells after the Cell part, HeaderStyle its
	// title after the HeaderCell part, and PositiveStyle and NegativeStyle
	// its cells that hold a rise or a fall: a number above or below zero,
	// or a text starting with + or -. Their classes go under them. They are
	// pointers for tables of very many columns: a Style takes 1.5 kB.
	CellClass, HeaderClass       string
	PositiveClass, NegativeClass string
	CellStyle, HeaderStyle       *core.Style
	PositiveStyle, NegativeStyle *core.Style
}

func (c Column) title() string {
	if c.Title != "" {
		return c.Title
	}
	return c.Key
}

func (c Column) spec() columnSpec {
	or := func(v core.Points, d float32) float32 {
		if v == 0 || math.IsNaN(float64(v)) {
			return d
		}
		return float32(v)
	}
	lo := max(or(c.MinWidth, tableMinWidth), 0)
	return columnSpec{width: or(c.Width, tableColumnWidth), min: lo, max: max(or(c.MaxWidth, tableMaxWidth), lo),
		fixed: c.Fixed || c.FixedRight, right: c.FixedRight}
}

// ColumnGroup is a label over Span columns (1 when 0), or over
// Span groups of the level below.
type ColumnGroup struct {
	Label     string
	LabelFunc func() string
	Span      int
}

// Sort is what the data is sorted by: a column's key and the
// direction. The zero value is unsorted.
type Sort struct {
	Key        string
	Descending bool
}

// Selection is what a DataTable selects: a row, a column (its
// index in Columns), or both for a cell; -1 for neither. NoTableSelection
// selects nothing. A Range whose corners differ selects the rectangle of
// cells between them, and Row and Column are then its active cell, which
// keys move from: its start, unless the app names another inside it.
type Selection struct {
	Row, Column int
	Range       CellRange
}

// CellRange is a rectangle of cells from its start to its end corner, both
// in it, by row and by column index in Columns; the columns in it are
// those shown between the corners' columns. The zero value, whose corners
// meet, is no range.
type CellRange struct {
	StartRow, StartColumn, EndRow, EndColumn int
}

// NoTableSelection selects nothing.
var NoTableSelection = Selection{Row: -1, Column: -1}

func (s Selection) sel() tableSel {
	if r := s.Range; r.StartRow != r.EndRow || r.StartColumn != r.EndColumn {
		out := cellRange(r.StartRow, r.StartColumn, r.EndRow, r.EndColumn)
		if s.Row >= 0 && s.Column >= 0 {
			out.row, out.col = s.Row, s.Column
		}
		return out
	}
	switch {
	case s.Row >= 0 && s.Column >= 0:
		return tableSel{kind: selCell, row: s.Row, col: s.Column}
	case s.Row >= 0:
		return tableSel{kind: selRow, row: s.Row}
	case s.Column >= 0:
		return tableSel{kind: selColumn, col: s.Column}
	}
	return tableSel{}
}

func (s tableSel) public() Selection {
	out := NoTableSelection
	if r, ok := s.rowOf(); ok {
		out.Row = r
	}
	if c, ok := s.colOf(); ok {
		out.Column = c
	}
	if s.kind == selRange {
		out.Range = CellRange{StartRow: s.r0, StartColumn: s.c0, EndRow: s.r1, EndColumn: s.c1}
	}
	return out
}

// Press is a press of a row: the row, the column under it (-1 on
// a row number), the clicks in a row and the modifier keys.
type Press struct {
	Row, Column int
	Clicks      int
	Modifiers   core.Modifiers
}

// ContextMenu is where a context menu was asked for: the row and
// column under the pointer (-1 for none: a title has no row, a row number
// no column) and the point in the root view to open the app's Menu at.
type ContextMenu struct {
	Row, Column int
	At          core.Point
}

// ColumnMove is a column the user moved: its key, from and to its
// places as shown, and every column's key in the order shown.
type ColumnMove struct {
	Key      string
	From, To int
	Order    []string
}

// Cell is what RenderCell draws: a cell, its text as the table
// would show it, and whether it, or its row, is selected.
type Cell struct {
	Row, Column int
	Key, Text   string
	Selected    bool
	// Tooltip is what CellTooltip says of the cell, empty without one.
	Tooltip string
}

// HeaderCell is what RenderHeaderCell draws: a column's title,
// its sort and whether the column is selected.
type HeaderCell struct {
	Column     int
	Key, Title string
	Sorted     bool
	Descending bool
	Selected   bool
}

// Dump is the titles and the cells' texts, as shown.
type Dump struct {
	Headers []string
	Rows    [][]string
}

// Styles are the styles of a DataTable's parts, which supply its
// whole look; a state's part merges over the part it follows.
type Styles struct {
	// Header is the header across the table; GroupCell a group label;
	// HeaderCell every title, HeaderContent the row of its label and sort button, and HeaderCellDragging, HeaderCellSorted and HeaderCellSelected the dragged, sorted and selected column's title. A title may take the keyboard (OnSortChange): give HeaderCell a FocusVisible with an outline inside the title, as the header clips.
	Header, GroupCell, HeaderCell, HeaderContent             core.Style
	HeaderCellDragging, HeaderCellSorted, HeaderCellSelected core.Style
	// SortIndicator is a sortable column's sort button; SortAscending and
	// SortDescending its chevrons, whose Selected state is the sorted
	// direction's.
	SortIndicator, SortAscending, SortDescending core.Style
	// ResizeHandle is the line at a column's trailing edge a drag resizes;
	// MoveIndicator the line where a dragged column will drop.
	ResizeHandle, MoveIndicator core.Style
	// Row is every body row; RowOdd the odd ones (Stripe), RowHover the one
	// under the pointer, RowSelected the selected one and RowActive the
	// one a context menu was asked for where cells do not select.
	Row, RowOdd, RowHover, RowSelected, RowActive core.Style
	// Cell is every body cell; CellSelected the selected one, CellActive
	// the one a context menu was asked for, CellColumnSelected those of the
	// selected column.
	Cell, CellSelected, CellActive, CellColumnSelected core.Style
	// RowHeader is a row number's cell and RowHeaderCorner the corner
	// above them; FixedEdge the line at the fixed columns' trailing edge;
	// Empty the box of the Empty node.
	RowHeader, RowHeaderCorner, FixedEdge, Empty core.Style
	// CellTooltip is the box of a cell's tooltip (DataTable.CellTooltip), around its text.
	CellTooltip core.Style
}

// Classes are the Tailwind classes of a DataTable's parts, named
// as Styles names them, each under its part's style; a state's
// part follows the part it follows.
type Classes struct {
	// Root is the table's box, under its Class.
	Root                                                     string
	Header, GroupCell, HeaderCell, HeaderContent             string
	HeaderCellDragging, HeaderCellSorted, HeaderCellSelected string
	SortIndicator, SortAscending, SortDescending             string
	ResizeHandle, MoveIndicator                              string
	Row, RowOdd, RowHover, RowSelected, RowActive            string
	Cell, CellSelected, CellActive, CellColumnSelected       string
	RowHeader, RowHeaderCorner, FixedEdge, Empty             string
	CellTooltip                                              string
}

// DataTable shows rows and columns as a spreadsheet does and scrolls both ways over any number of either, as gpui-component's: only the cells in view and a reach around them exist as views, made once and given other rows and columns as it scrolls. Rows, columns or cells select with the pointer and the keyboard; columns resize with a drag of their edge (a double press fits them), move with a drag of their title, stay at the left when Fixed and ask for a sort. MultiSelect makes rows toggle and extend with the usual modifiers. It has no look of its own: Styles gives every part its padding, colors and borders.
//
// The rows are the app's: Text gives a cell's text, read where the cells
// in view show it, so a change of what it reads updates those cells only;
// OnVisibleRowsChange tells the app which rows to have ready. Sorting is
// the app's too: OnSortChange asks, and Sort shows what the app did.
// Past a few million points of content the scroll range is scaled, so a
// million rows still scroll to every row.
type DataTable struct {
	Columns func() []Column
	// RowCount is how many rows there are; Text the text of a row's cell
	// in a column, by its index in Columns.
	RowCount func() int
	Text     func(row, column int) string
	// Data holds the rows from DataStart, read by the columns' keys, in
	// place of Text: rows outside it show empty until it has them, and
	// RowCount, when nil, is where it ends.
	Data      func() *Rows
	DataStart func() int
	// RowKey names a row whatever its index, unique among the rows, for a table whose rows move or are replaced, as one that sorts live data: presses in a row are one row's only while its key stays (OnDoublePress). Without it a row is its index.
	RowKey func(row int) string
	// RowStyle is a row's own look, after the row's parts, and RowClass
	// its classes, after the row's parts' classes.
	RowClass func(row int) string
	RowStyle func(row int) core.Style
	// RowTree makes the table a tree table, whose rows open and close: it says where each row is in the tree. The app draws it, in RenderCell with a Disclosure, and keeps the rows: RowCount and the cells count those shown now. Rows tell assistive technology their level and whether they are expanded. With a row selected and no cells selecting, Left closes it or goes to its parent and Right opens it or goes to its first child, the other way around right to left; Left and Right then select no column.
	RowTree func(row int) TreeState
	// OnRowToggle is asked to open or close a row, by a press of its Disclosure, a key or assistive technology. The selection is of row indexes, so an app that opens or closes a row above the selected one moves Selection with it.
	OnRowToggle func(row int, expand bool)
	// RowHeight is a body row's height (32 when 0); HeaderHeight a title
	// row's (RowHeight when 0). ContentInset adds space inside the scrolled
	// rows before the first row and after the last one; Top and Bottom
	// apply, and the default zero adds none.
	RowHeight, HeaderHeight core.Points
	ContentInset            core.Edges
	// Groups are labels above the columns, the lowest level first.
	Groups func() [][]ColumnGroup
	Sort   func() Sort
	// What presses and keys select: rows and columns unless NoRowSelect
	// and NoColumnSelect, cells while CellSelect returns true. A press with
	// Shift or the command key held selects a row unless
	// NoSelectOnModifierPress, for an app keeping its own selection of
	// several rows with OnRowPress.
	NoRowSelect, NoColumnSelect bool
	CellSelect                  func() bool
	NoSelectOnModifierPress     bool
	// CellRangeSelect, while cells select, makes a mouse drag across
	// cells, a press with Shift and Shift with the arrows, Page Up/Down,
	// Home and End select a rectangle of cells (Selection.Range): Shift
	// moves the range's end and keeps its start.
	CellRangeSelect bool
	// MultiSelect makes row selection hold several rows, unless NoRowSelect; cells and columns do not select then, and NoSelectOnModifierPress has no effect. SelectedRows is the app's selected rows when set; otherwise the table keeps them. A plain press or arrow key selects one row, a press with the command key (Control off Apple's keys) toggles one, and a press with Shift selects the range from the anchor, the row last pressed or reached without Shift. Shifted arrows, Page Up/Down and Home/End extend that range, only while the table has the keyboard. Escape clears the rows, and with none selected gives up the keyboard. Selection and Ref.Selection then name only the keyboard's row, and OnSelectionChange does not run: OnSelectedRowsChange reports the rows.
	MultiSelect  bool
	SelectedRows func() []int
	// Selection, when set, is the selection; the table keeps its own
	// otherwise.
	Selection func() Selection
	// NoLoopSelection stops the arrow keys at the ends.
	NoLoopSelection bool
	// RowHeader shows a column of row numbers at the left, which selects
	// rows; it shows by default with CellSelect, unless NoRowHeader.
	RowHeader, NoRowHeader bool
	// Stripe gives the odd rows the RowOdd part while it returns true.
	Stripe func() bool
	// NoResizeColumns and NoMoveColumns keep every column from being
	// resized or moved.
	NoResizeColumns, NoMoveColumns bool
	// Loading shows LoadingView over the rows and holds OnLoadMore, which
	// fires once per number of rows as the rows in view come within
	// LoadMoreThreshold (20 when 0) of the last while HasMore.
	Loading           func() bool
	HasMore           func() bool
	LoadMoreThreshold int
	// FontFamily and FontSize (14 when 0) are the cells' font, which
	// fitting a column measures in.
	FontFamily string
	FontSize   core.Points
	// NoScrollbar hides the scroll bars; NoVerticalScrollbar and
	// NoHorizontalScrollbar one of them. NoBounce stops the bounce at the
	// ends.
	NoScrollbar, NoVerticalScrollbar, NoHorizontalScrollbar bool
	NoBounce                                                bool
	// Bar draws the scroll bars, over the app's (Scope.SetScrollbars).
	Bar core.ScrollbarMaker
	// RenderCell and RenderHeaderCell draw the cells and the titles in
	// place of their texts, once per slot, the cell it shows changing as
	// the table scrolls. What they draw takes no pointer, the table hit
	// testing for it, so a ui.Tooltip in a cell never shows: CellTooltip
	// gives a cell its tooltip.
	RenderCell       func(cx *core.Scope, cell func() Cell) core.Node
	RenderHeaderCell func(cx *core.Scope, cell func() HeaderCell) core.Node
	// CellTooltip is a body cell's tooltip, by row and column index as Text: on desktops it shows above the cell once the pointer has rested on the cell for half a second, until the pointer leaves the cell or presses, and it is the cell's accessibility description. Styles.CellTooltip gives it its look; an empty text shows none. RenderCell's cells read it as Cell.Tooltip.
	CellTooltip func(row, column int) string
	// Empty shows when there are no rows; LoadingView while Loading.
	Empty, LoadingView core.Node
	Classes            Classes
	Styles             Styles
	StylesFunc         func() Styles
	// Label is what screen readers call the table, a grid of column
	// headers and cells.
	Label     string
	LabelFunc func() string
	Class     string
	Style     core.Style
	StyleFunc func() core.Style
	Ref       *Ref
	TestID    string
	// OnLayout and Tooltip are its view's, as a core.View's.
	OnLayout func(core.Bounds)
	Tooltip  core.Node

	OnSelectionChange func(Selection)
	// OnSelectedRowsChange receives the rows a user selected in MultiSelect mode, in ascending order. It does not run for app or Ref writes.
	OnSelectedRowsChange func([]int)
	OnRowPress           func(Press)
	// OnDoublePress receives a row, a cell or a title pressed twice: its row and column, -1 for none. Both presses are of one row when they are of one RowKey, wherever the row moved between them, or of one index without RowKey.
	OnDoublePress func(row, column int)
	OnContextMenu func(ContextMenu)
	// OnSortChange receives the next sort of the cycle unsorted, ascending, descending as a sort button is pressed, or Enter or Space on a selected column that is Sortable; the zero value clears it. Where the arrow keys do not reach every sortable column, as with NoColumnSelect, MultiSelect or cells selecting, the sortable titles are one more Tab stop after the grid: Left, Right, Home and End move among them, Enter and Space sort, Down goes to the rows, and Styles.HeaderCell's FocusVisible shows the focused one.
	OnSortChange func(Sort)
	// OnColumnResize receives a column's width at every step of a drag
	// and when a fit sets it.
	OnColumnResize func(key string, width core.Points)
	OnColumnMove   func(ColumnMove)
	// OnVisibleRowsChange and OnVisibleColumnsChange receive the rows and
	// the scrolling columns (display indexes) in view, end excluded.
	OnVisibleRowsChange    func(start, end int)
	OnVisibleColumnsChange func(start, end int)
	OnLoadMore             func()
}

// Ref is a DataTable's methods, bound once it mounts.
type Ref struct{ t *dataTable }

// ScrollToRow scrolls row into view.
func (r *Ref) ScrollToRow(row int, animated bool) {
	if r.t != nil {
		r.t.scrollToRow(row, animated)
	}
}

// ScrollToColumn scrolls the column key into view.
func (r *Ref) ScrollToColumn(key string, animated bool) {
	if r.t != nil {
		r.t.scrollToColumn(key, animated)
	}
}

// Selection returns what is selected.
func (r *Ref) Selection() Selection {
	if r.t == nil {
		return NoTableSelection
	}
	return r.t.st.sel.public()
}

// Select selects s and brings it into view, without OnSelectionChange.
func (r *Ref) Select(s Selection) {
	if r.t != nil {
		r.t.selectPublic(s, false)
	}
}

// SelectedRows returns the rows selected in MultiSelect mode, in ascending order. It returns nil for a table that is not in that mode.
func (r *Ref) SelectedRows() []int {
	if r.t == nil || !r.t.multiRows() {
		return nil
	}
	return r.t.st.selectedRows.slice()
}

// SelectRows selects rows in MultiSelect mode, without OnSelectedRowsChange, and brings the last one into view; Shift extends from it.
func (r *Ref) SelectRows(rows []int) {
	if r.t != nil && r.t.multiRows() {
		r.t.selectRowsPublic(rows)
	}
}

// VisibleRows returns the rows in view, end excluded.
func (r *Ref) VisibleRows() (start, end int) {
	if r.t == nil {
		return 0, 0
	}
	r.t.cx.Untrack(func() { start, end = r.t.visibleRows() })
	return
}

// VisibleColumns returns the scrolling columns in view, as display
// indexes, end excluded.
func (r *Ref) VisibleColumns() (start, end int) {
	if r.t == nil {
		return 0, 0
	}
	r.t.cx.Untrack(func() { start, end = r.t.visibleCols() })
	return
}

// ColumnWidths returns the widths now, in the order of Columns.
func (r *Ref) ColumnWidths() []core.Points {
	if r.t == nil {
		return nil
	}
	out := make([]core.Points, len(r.t.st.columns.widths))
	for i, w := range r.t.st.columns.widths {
		out[i] = core.Points(w)
	}
	return out
}

// SetColumnWidth sets the column key's width, within its limits.
func (r *Ref) SetColumnWidth(key string, width core.Points) {
	if r.t != nil {
		if def := r.t.defOf(key); def >= 0 {
			r.t.setWidth(def, float32(width), false)
		}
	}
}

// FitColumn sets the column key as wide as its widest text and title
// need, among the rows in view and up to 500 more each side, and returns
// the width; false for no such column.
func (r *Ref) FitColumn(key string) (core.Points, bool) {
	if r.t == nil {
		return 0, false
	}
	def := r.t.defOf(key)
	if def < 0 {
		return 0, false
	}
	return core.Points(r.t.fit(def)), true
}

// Dump returns the titles and the texts of rows start to end, as shown.
func (r *Ref) Dump(start, end int) Dump {
	if r.t == nil {
		return Dump{}
	}
	return r.t.dump(start, end)
}

// Copy puts the selection's text on the clipboard: a row's cells with tabs between, a column's with line breaks, a cell's text, a range's rows one per line; in MultiSelect mode the selected rows', one per line.
func (r *Ref) Copy() {
	if r.t != nil {
		r.t.copySelection()
	}
}

// Focus gives the table the keyboard, and Blur takes it back.
func (r *Ref) Focus() {
	if r.t != nil {
		r.t.focusRef.Focus()
		r.t.focused.Set(true)
	}
}

// Blur takes the keyboard from the table.
func (r *Ref) Blur() {
	if r.t != nil {
		if r.t.focusRef.HoldsFocus() {
			r.t.focusRef.Blur()
		}
		r.t.focused.Set(false)
	}
}

// MenuTarget returns what the last context menu was asked for at: a
// cell, a row or a column, as a selection names them; false when no mark
// is shown.
func (r *Ref) MenuTarget() (Selection, bool) {
	if r.t == nil || !r.t.st.active {
		return NoTableSelection, false
	}
	return Selection{Row: r.t.st.activeRow, Column: r.t.st.activeCol}, true
}

// ClearMenuTarget drops the context menu's mark, as the app's menu closes.
func (r *Ref) ClearMenuTarget() {
	if r.t != nil && r.t.st.active {
		r.t.st.active = false
		r.t.bumpData()
	}
}

// tableState is a table's state that is not a signal: bindings follow it
// through the revisions.
type tableState struct {
	columns *tableColumns
	defs    []Column
	// toned is whether each def has styles or classes for rises and falls.
	toned []bool
	sel   tableSel
	// selectedRows is the sorted set in MultiSelect mode. anchorRow is the row a shifted press or key extends from.
	selectedRows rowSelection
	anchorRow    int
	// active marks the row and column (-1 for none) a context menu was
	// asked for.
	active               bool
	activeRow, activeCol int
	digitFont            core.Font
	digit                float32
	reportedRows         [2]int
	reportedCols         [2]int
	reported             bool
	loadMoreAt           int
}

// tableDrag is a title's drag moving its column.
type tableDrag struct {
	from, to int
	moving   bool
}

// tableCellDrag is a mouse drag across cells: on while its button is
// down, from the range's start, at its end, and moved once the end left
// the start, so the press the drag ends in does not select again.
type tableCellDrag struct {
	on, moved bool
	r0, c0    int
	r1, c1    int
}

// tableGeo is what layout and the windows need, read at one moment.
type tableGeo struct {
	// fixed and right are the widths of the columns fixed at the left and
	// at the right.
	rowHeight, header, lead, fixed, right float32
	y, x                                  tableAxis
	// insetTop and insetBottom are the content inset above the first row
	// and below the last.
	insetTop, insetBottom float64
	// cx and cy are the content offsets.
	cx, cy float64
}

type dataTable struct {
	p  DataTable
	cx *core.Scope
	st *tableState
	// layoutRev counts changes of the columns, their widths and order;
	// dataRev of what is drawn over the data (selection, marks); defsRev of
	// the app's columns alone.
	layoutRev, dataRev, defsRev *core.Signal[int]
	// scrollX is how far the columns scrolled from their start, which right
	// to left is the scroll view's right end (nativeX).
	scrollX, scrollY *core.Signal[core.Points]
	// rtl is whether the table lays out right to left.
	rtl              *core.Signal[bool]
	originX, originY *core.Signal[float64]
	viewport         *core.Signal[core.Size]
	hover            *core.Signal[int]
	focused          *core.Signal[bool]
	// tabEdges reports whether Tab ([0]) and Shift+Tab ([1]) have no cell to
	// move to (tableNav.tab), so they are left unbound and focus leaves the
	// table.
	tabEdges *core.Signal[[2]bool]
	// sortAt is the key of the sortable column whose title last had the keyboard and sortTo that of the one whose title is to take it, empty for none (sortkeys.go).
	sortAt   *core.Signal[string]
	sortTo   *core.Signal[string]
	focusRef *core.Ref
	drag     *core.Signal[tableDrag]
	// cellDrag is a mouse drag selecting a range of cells.
	cellDrag tableCellDrag
	// tip is the cell whose tooltip shows, tipAt the cell under the pointer it waits on and tipStop that wait.
	tip     *core.Signal[tableHit]
	tipAt   tableHit
	tipStop func() bool
	// disclosures are the Disclosures mounted, nil without RowTree (tree.go).
	disclosures map[*treeCell]bool
	// sizes is the geometry without the offsets, so what reads only sizes
	// does not run again at each scroll.
	sizes *core.Memo[tableGeo]
	// looks memoizes StylesFunc so cells share one *Styles per change
	// instead of heap-allocating a Styles struct on every cell StyleFunc.
	looks            *core.Memo[*Styles]
	vscroll, hscroll *core.Ref
	stripRef         *core.Ref
	colsWin          *window.Rows
	resizing         int
	resizeFrom       float32
	handleTap        int
	handleTapAt      time.Time
	// lastPress is what the last pointer press of a row, cell or title hit,
	// and its counted clicks: platforms count presses in a row wherever they
	// land, so a press of another target starts over at 1 (clicksOn).
	hasLastPress    bool
	lastPress       tableHit
	lastPressClicks int
	// lastPressKey is the RowKey of lastPress's row as it was pressed.
	lastPressKey string
	// hlead is which of the horizontal strip (true) and the horizontal
	// scroll view moved last.
	hlead tableLead
	// follow moves the body with the scroll views on the main thread
	// (datatable_view.go).
	follow tableFollow
}

func (t *dataTable) dataStart() int {
	if t.p.DataStart == nil {
		return 0
	}
	return max(t.p.DataStart(), 0)
}

func newDataTable(cx *core.Scope, p DataTable) *dataTable {
	t := &dataTable{p: p, cx: cx, st: &tableState{columns: newTableColumns(nil), loadMoreAt: -1, anchorRow: -1},
		layoutRev: core.NewSignal(cx, 0), dataRev: core.NewSignal(cx, 0), defsRev: core.NewSignal(cx, 0),
		scrollX: core.NewSignal(cx, core.Points(0)), scrollY: core.NewSignal(cx, core.Points(0)),
		originX: core.NewSignal(cx, 0.0), originY: core.NewSignal(cx, 0.0),
		viewport: core.NewSignal(cx, core.Size{}), hover: core.NewSignal(cx, -1), tip: core.NewSignal(cx, noHit), tipAt: noHit, focused: core.NewSignal(cx, false), tabEdges: core.NewSignal(cx, [2]bool{true, true}), focusRef: &core.Ref{},
		drag: core.NewSignal(cx, tableDrag{from: -1}), vscroll: &core.Ref{}, hscroll: &core.Ref{},
		stripRef: &core.Ref{}, rtl: core.NewSignal(cx, core.Untracked(cx, cx.Env().RTL)),
		colsWin: window.New(1, 3), resizing: -1, handleTap: -1, sortAt: core.NewSignal(cx, ""), sortTo: core.NewSignal(cx, "")}
	if p.StylesFunc != nil {
		t.looks = core.NewMemoFunc(cx, func() *Styles {
			s := p.StylesFunc()
			return &s
		}, nil)
	}
	if p.RowTree != nil {
		t.disclosures = map[*treeCell]bool{}
	}
	if p.Ref != nil {
		p.Ref.t = t
	}
	t.syncColumns()
	t.sizes = core.NewMemo(cx, t.measureSizes)
	t.syncOrigins()
	t.syncDirection()
	t.follow = newTableFollow(cx, t)
	t.syncSelection()
	t.report()
	return t
}

// styles are the parts' styles, read where they are applied.
func (t *dataTable) styles() *Styles {
	if t.looks != nil {
		return t.looks.Get()
	}
	if t.p.StylesFunc != nil {
		s := t.p.StylesFunc()
		return &s
	}
	return &t.p.Styles
}

func (t *dataTable) bumpLayout() { t.layoutRev.Update(func(r int) int { return r + 1 }) }
func (t *dataTable) bumpData()   { t.dataRev.Update(func(r int) int { return r + 1 }) }

// syncColumns follows the app's columns, keeping the widths a user dragged
// and the order they moved to for the columns that stay.
func (t *dataTable) syncColumns() {
	t.cx.Effect(func() {
		var defs []Column
		if t.p.Columns != nil {
			defs = t.p.Columns()
		}
		t.cx.Untrack(func() {
			st := t.st
			old := st.defs
			index := make(map[string]int, len(old))
			for i, d := range old {
				index[d.Key] = i
			}
			specs := make([]columnSpec, len(defs))
			for i, d := range defs {
				specs[i] = d.spec()
			}
			oldOf := func(def int) int {
				if i, ok := index[defs[def].Key]; ok {
					return i
				}
				return -1
			}
			was := st.columns
			st.columns = was.updated(specs, oldOf)
			// A selected column stays the column of its key, or of its place without one.
			kept := func(c int) int {
				switch {
				case c < 0 || c >= len(old):
					return -1
				case c < len(defs) && defs[c].Key == old[c].Key:
					return c
				case old[c].Key == "":
					return -1
				}
				return slices.IndexFunc(defs, func(d Column) bool { return d.Key == old[c].Key })
			}
			if c, ok := st.sel.colOf(); ok {
				if k := kept(c); k < 0 {
					st.sel = tableSel{}
				} else {
					st.sel.col = k
				}
			}
			if st.sel.kind == selRange {
				if c0, c1 := kept(st.sel.c0), kept(st.sel.c1); c0 < 0 || c1 < 0 {
					st.sel = tableSel{}
				} else {
					st.sel.c0, st.sel.c1 = c0, c1
				}
			}
			st.defs = defs
			st.toned = make([]bool, len(defs))
			for i, c := range defs {
				st.toned[i] = styled(c.PositiveStyle) || styled(c.NegativeStyle) || c.PositiveClass != "" || c.NegativeClass != ""
			}
			t.followColumns(was, kept)
			t.defsRev.Update(func(r int) int { return r + 1 })
			t.bumpLayout()
			t.bumpData()
		})
	})
}

// followColumns has what is under way on a column, a press, a drag or its menu, go on with the column as the app's columns change from those of was, and end with a column that is gone; kept is where a def of was is now, or -1.
func (t *dataTable) followColumns(was *tableColumns, kept func(def int) int) {
	t.resizing, t.handleTap = kept(t.resizing), kept(t.handleTap)
	if d := t.drag.GetUntracked(); d.from >= 0 {
		c := t.st.columns
		if from := kept(was.def(d.from)); from < 0 {
			d = tableDrag{from: -1}
		} else {
			to := kept(was.def(d.to))
			if to < 0 {
				to = from
			}
			d.from = c.displayOf(from)
			lo, hi := c.groupRange(d.from)
			d.to = max(lo, min(c.displayOf(to), hi))
		}
		t.drag.Set(d)
	}
	if d := &t.cellDrag; d.on {
		d.c0, d.c1 = kept(d.c0), kept(d.c1)
		d.on = d.c0 >= 0 && d.c1 >= 0
	}
	if t.hasLastPress && t.lastPress.col >= 0 {
		t.lastPress.col = kept(t.lastPress.col)
		t.hasLastPress = t.lastPress.col >= 0
	}
	if st := t.st; st.active && st.activeCol >= 0 {
		st.activeCol = kept(st.activeCol)
		st.active = st.activeCol >= 0
	}
}

// syncSelection follows the app's selection and keeps the selection
// within the rows and columns there are and of a kind the table selects.
func (t *dataTable) syncSelection() {
	if t.p.Selection != nil {
		t.cx.Effect(func() {
			given := t.p.Selection()
			t.cx.Untrack(func() {
				t.st.sel = t.keepActive(given.sel())
				t.bumpData()
			})
		})
	}
	t.cx.Effect(func() {
		rows := t.rowCount()
		t.layoutRev.Get()
		t.cx.Untrack(func() {
			next := t.keepActive(clampSel(t.st.sel, t.selectable(), rows, t.st.columns.len()))
			if next != t.st.sel {
				t.st.sel = next
				t.bumpData()
			}
		})
	})
	if t.p.MultiSelect && t.p.SelectedRows != nil {
		t.cx.Effect(func() {
			raw := t.p.SelectedRows()
			rows := t.rowCount()
			t.cx.Untrack(func() {
				if t.st.selectedRows.equalRows(raw, rows) {
					return
				}
				given := normalizeRowSelection(raw, rows)
				if !given.equal(t.st.selectedRows) {
					t.st.selectedRows = given
					t.bumpData()
				}
			})
		})
	}
	if t.p.MultiSelect {
		t.cx.Effect(func() {
			rows := t.rowCount()
			t.cx.Untrack(func() {
				if t.st.selectedRows.clamp(rows) {
					t.bumpData()
				}
			})
		})
	}
}

// keepActive moves a range's active cell to its start when it lies
// outside the range.
func (t *dataTable) keepActive(s tableSel) tableSel {
	c := t.st.columns
	if s.kind != selRange || !c.hasDef(s.c0) || !c.hasDef(s.c1) {
		return s
	}
	if !c.hasDef(s.col) || !s.rangeHas(s.row, s.col, c.displayOf) {
		s.row, s.col = s.r0, s.c0
	}
	return s
}

// cellMarked reports whether s selects the cell row, def: it is the cell,
// or in the range (tracking the columns' order).
func (t *dataTable) cellMarked(s tableSel, row, def int) bool {
	switch s.kind {
	case selCell:
		return s.row == row && s.col == def
	case selRange:
		t.layoutRev.Get()
		c := t.st.columns
		return c.hasDef(def) && c.hasDef(s.c0) && c.hasDef(s.c1) && s.rangeHas(row, def, c.displayOf)
	}
	return false
}

// rangeColumns are the defs a range holds, in display order.
func (t *dataTable) rangeColumns(s tableSel) []int {
	c := t.st.columns
	if !c.hasDef(s.c0) || !c.hasDef(s.c1) {
		return nil
	}
	d0, d1 := c.displayOf(s.c0), c.displayOf(s.c1)
	return c.order[min(d0, d1) : max(d0, d1)+1]
}

// selectable is what the table selects (tracked).
func (t *dataTable) selectable() selectable {
	if t.multiRows() {
		return selectable{rows: true}
	}
	return selectable{rows: !t.p.NoRowSelect, columns: !t.p.NoColumnSelect, cells: t.cellSelect()}
}

func (t *dataTable) multiRows() bool { return t.p.MultiSelect && !t.p.NoRowSelect }

func (t *dataTable) rowHeaderShown() bool {
	return !t.p.NoRowHeader && (t.p.RowHeader || t.cellSelect())
}

// cellSelect is whether cells select (tracked); they do not in MultiSelect mode, where rows do.
func (t *dataTable) cellSelect() bool {
	return !t.multiRows() && t.p.CellSelect != nil && t.p.CellSelect()
}

func (t *dataTable) rowCount() int {
	if t.p.RowCount == nil && t.p.Data != nil {
		rows := t.p.Data()
		if rows == nil {
			return 0
		}
		return t.dataStart() + rows.Len()
	}
	if t.p.RowCount == nil {
		return 0
	}
	return max(t.p.RowCount(), 0)
}

// cellText is the text of row's cell in column def (tracked).
func (t *dataTable) cellText(row, def int) string {
	if t.p.Data != nil && t.p.Text == nil && def >= 0 && def < len(t.st.defs) {
		if rows := t.p.Data(); rows != nil {
			return rows.Text(row-t.dataStart(), t.st.defs[def].Key)
		}
		return ""
	}
	if t.p.Text == nil || row < 0 || def < 0 || def >= len(t.st.defs) {
		return ""
	}
	return t.p.Text(row, def)
}

// cellSign is +1 for a rise, -1 for a fall and 0 otherwise: the text's
// sign, or the number's.
func cellSign(text string) int {
	// Fast ASCII whitespace trim.
	start, end := 0, len(text)
	for start < end && (text[start] == ' ' || text[start] == '\t' || text[start] == '\n' || text[start] == '\r') {
		start++
	}
	for end > start && (text[end-1] == ' ' || text[end-1] == '\t' || text[end-1] == '\n' || text[end-1] == '\r') {
		end--
	}
	if start == end {
		return 0
	}
	if text[start] >= 0x80 || text[end-1] >= 0x80 {
		text = strings.TrimSpace(text[start:end])
		if text == "" {
			return 0
		}
	} else {
		text = text[start:end]
	}
	switch {
	case text[0] == '+':
		return 1
	case text[0] == '-' || strings.HasPrefix(text, "−"):
		return -1
	}
	c0 := text[0]
	isInf := len(text) >= 3 && (c0 == 'i' || c0 == 'I') && (text[1] == 'n' || text[1] == 'N') && (text[2] == 'f' || text[2] == 'F')
	if !((c0 >= '0' && c0 <= '9') || c0 == '.' || isInf) {
		return 0
	}
	s := strings.TrimSuffix(text, "%")
	if len(s) == 0 {
		return 0
	}
	// Fast zero-alloc check for plain decimal numbers (with optional commas)
	// up to 64 bytes; scientific notation, Inf/Infinity, and very long inputs
	// fall back to strconv.ParseFloat for exact parity.
	if len(s) <= 64 && !isInf {
		sawDigit, sawDot, nonZero, fallback := false, false, false, false
		for i := range len(s) {
			c := s[i]
			switch {
			case c >= '1' && c <= '9':
				sawDigit = true
				nonZero = true
			case c == '0':
				sawDigit = true
			case c == ',':
			case c == '.':
				if sawDot {
					return 0
				}
				sawDot = true
			case c == 'e' || c == 'E':
				fallback = true
			default:
				return 0
			}
			if fallback {
				break
			}
		}
		if !fallback {
			if sawDigit && nonZero {
				return 1
			}
			return 0
		}
	}
	if strings.IndexByte(s, ',') >= 0 {
		s = strings.ReplaceAll(s, ",", "")
	}
	if v, err := strconv.ParseFloat(s, 64); err == nil {
		switch {
		case v > 0:
			return 1
		case v < 0:
			return -1
		}
	}
	return 0
}

func (t *dataTable) title(def int) string {
	if def < 0 || def >= len(t.st.defs) {
		return ""
	}
	return t.st.defs[def].title()
}

func (t *dataTable) defOf(key string) int {
	return slices.IndexFunc(t.st.defs, func(d Column) bool { return d.Key == key })
}

func (t *dataTable) rowHeight() float32 {
	if t.p.RowHeight <= 0 {
		return 32
	}
	return max(float32(t.p.RowHeight), 1)
}

func (t *dataTable) headerRowHeight() float32 {
	if t.p.HeaderHeight <= 0 {
		return t.rowHeight()
	}
	return max(float32(t.p.HeaderHeight), 1)
}

func (t *dataTable) headerLevels() int {
	if t.p.Groups == nil {
		return 1
	}
	return len(t.p.Groups()) + 1
}

func (t *dataTable) font() core.Font {
	size := t.p.FontSize
	if size == 0 {
		size = 14
	}
	return core.Font{Family: t.p.FontFamily, Size: size}
}

// laidOutFont is font at the user's text size (tracked), which the cells' texts are laid out in.
func (t *dataTable) laidOutFont() core.Font {
	font := t.font()
	font.Size *= core.Points(t.cx.Env().FontScale())
	return font
}

// leadWidth is the row numbers' width (tracked): enough for the largest.
func (t *dataTable) leadWidth() float32 {
	if !t.rowHeaderShown() {
		return 0
	}
	digits := len(strconv.Itoa(max(t.rowCount(), 1)))
	font := t.laidOutFont()
	if t.st.digit == 0 || !t.st.digitFont.Equal(font) {
		t.st.digitFont, t.st.digit = font, t.cx.MeasureText("0000000000", font).Width/10
	}
	return max(t.st.digit*float32(digits), 40)
}

// syncOrigins keeps sliding window origins within the table's content
// when rows or columns shrink.
func (t *dataTable) syncOrigins() {
	t.cx.Effect(func() {
		g := t.sizes.Get()
		t.cx.Untrack(func() {
			if o := t.originY.GetUntracked(); o > g.y.maxOrigin() || !g.y.scaled() && o != 0 {
				t.scrollToContentY(g.y.contentAt(o, float64(t.scrollY.GetUntracked())), false)
			}
			if o := t.originX.GetUntracked(); o > g.x.maxOrigin() || !g.x.scaled() && o != 0 {
				t.scrollToContentX(g.x.contentAt(o, float64(t.scrollX.GetUntracked())), false)
			}
		})
	})
}

// syncDirection keeps the horizontal scroll views at the columns' place
// while the table lays out right to left, whose start is their right end:
// that end moves as the columns or the viewport change size.
func (t *dataTable) syncDirection() {
	t.cx.WatchDirection(func() *core.Ref { return t.focusRef }, t.rtl.Set)
	mirrored := false
	t.cx.Effect(func() {
		t.nativeX(0) // follows the direction and the sizes
		if !t.rtl.Get() && !mirrored {
			return
		}
		mirrored = t.rtl.Get()
		t.cx.Untrack(func() { t.showScrollX(float64(t.scrollX.Get()), false) })
	})
}

// nativeX is the offset of the horizontal scroll view that shows the
// columns scrolled by x from their start (tracked), and the reverse: an
// offset counts from the content's left, where right to left the columns
// end.
func (t *dataTable) nativeX(x core.Points) core.Points {
	if !t.rtl.Get() {
		return x
	}
	g := t.sizes.Get()
	return core.Points(math.Max(g.x.windowExtent()-g.x.viewport, 0)) - x
}

// nativeBy is a move of the columns by d from their start as the scroll
// view's offset has it (untracked).
func (t *dataTable) nativeBy(d core.Points) core.Points {
	if t.rtl.GetUntracked() {
		return -d
	}
	return d
}

// stripX is nativeX for the strip, whose content is scaled.
func (t *dataTable) stripX(x core.Points) core.Points {
	if !t.rtl.Get() {
		return x
	}
	g := t.sizes.Get()
	return core.Points(math.Max(g.x.extent()-g.x.viewport, 0)) - x
}

// showScrollX scrolls the horizontal scroll view, and the strip unless it
// leads, to show the columns scrolled by scroll from their start in the
// window at originX.
func (t *dataTable) showScrollX(scroll float64, animated bool) {
	t.cx.Untrack(func() {
		g := t.sizes.Get()
		t.hscroll.ScrollTo(core.Point{X: t.nativeX(core.Points(scroll))}, animated)
		if t.hlead.take(false) {
			t.stripRef.ScrollTo(core.Point{X: t.stripX(core.Points(g.x.scrollPoints(g.x.contentAt(t.originX.Get(), scroll))))}, false)
		}
	})
}

// inward is x along a width that counts from its left, counted from its
// start (untracked).
func (t *dataTable) inward(x, width core.Points) core.Points {
	if t.rtl.GetUntracked() {
		return width - x
	}
	return x
}

// geo is the sizes and offsets now (tracked).
func (t *dataTable) geo() tableGeo {
	g := t.sizes.Get()
	g.cx = g.x.contentAt(t.originX.Get(), float64(t.scrollX.Get()))
	g.cy = g.y.contentAt(t.originY.Get(), float64(t.scrollY.Get()))
	return g
}

// measureSizes is the geometry without the offsets.
func (t *dataTable) measureSizes() tableGeo {
	t.layoutRev.Get()
	size := t.viewport.Get()
	w, h := max(float32(size.Width), 0), max(float32(size.Height), 0)
	rh := t.rowHeight()
	g := tableGeo{rowHeight: rh, header: t.headerRowHeight() * float32(t.headerLevels()), lead: t.leadWidth(),
		fixed: float32(t.st.columns.fixedWidth()), right: float32(t.st.columns.rightWidth()),
		insetTop: max(float64(t.p.ContentInset.Top), 0), insetBottom: max(float64(t.p.ContentInset.Bottom), 0)}
	g.y = tableAxis{g.insetTop + float64(t.rowCount())*float64(rh) + g.insetBottom, float64(max(h-g.header, 0))}
	g.x = tableAxis{t.st.columns.scrollWidth(), float64(max(w-g.lead-g.fixed-g.right, 0))}
	return g
}

// viewX is where the column at display starts in the table's view, the
// row numbers' column included, from this geometry: the columns fixed at
// the left from its start, the scrolling ones scrolled, those fixed at
// the right after the scrolling ones' view.
func (t *dataTable) viewX(display int, g tableGeo) float32 {
	c := t.st.columns
	at := float32(c.startOf(display))
	switch {
	case display < c.fixed:
		return g.lead + at
	case display < c.scrollEnd() || display == c.scrollEnd() && c.right == 0:
		return g.lead + at - float32(g.cx)
	}
	return g.lead + g.fixed + float32(g.x.viewport) + at - float32(c.startOf(c.scrollEnd()))
}

// visibleRows is the rows in view (tracked).
func (t *dataTable) visibleRows() (int, int) {
	return t.geo().visibleRows(t.rowCount())
}

// visibleRows is the rows whose boxes intersect the body viewport, end
// excluded, counted from the top inset.
func (g tableGeo) visibleRows(rows int) (int, int) {
	rh := float64(g.rowHeight)
	if rows <= 0 || rh <= 0 {
		return 0, 0
	}
	first := min(max(int(math.Floor((g.cy-g.insetTop)/rh)), 0), rows)
	last := min(max(int(math.Ceil((g.cy+g.y.viewport-g.insetTop)/rh)), 0), rows)
	return first, max(last, first)
}

// visibleCols is the display indexes of the scrolling columns in view
// (tracked).
func (t *dataTable) visibleCols() (int, int) {
	g := t.geo()
	from := t.st.columns.fixedWidth() + g.cx
	return t.st.columns.visible(from, from+g.x.viewport)
}

// scrollStart is where the column at display starts from the scrolling
// columns' start.
func (t *dataTable) scrollStart(display int) float64 {
	return t.st.columns.startOf(display) - t.st.columns.fixedWidth()
}

// report tells the app of the rows and columns in view, and of nearing the
// last row.
func (t *dataTable) report() {
	t.cx.Effect(func() {
		rs, re := t.visibleRows()
		cs, ce := t.visibleCols()
		total := t.rowCount()
		loading := t.p.Loading != nil && t.p.Loading()
		hasMore := t.p.HasMore != nil && t.p.HasMore()
		threshold := t.p.LoadMoreThreshold
		if threshold == 0 {
			threshold = 20
		}
		t.cx.Untrack(func() {
			st := t.st
			rowsChanged := !st.reported || st.reportedRows != [2]int{rs, re}
			colsChanged := !st.reported || st.reportedCols != [2]int{cs, ce}
			st.reported, st.reportedRows, st.reportedCols = true, [2]int{rs, re}, [2]int{cs, ce}
			load := hasMore && !loading && total > 0 && re+threshold >= total && st.loadMoreAt != total
			if load {
				st.loadMoreAt = total
			}
			if rowsChanged && t.p.OnVisibleRowsChange != nil {
				t.p.OnVisibleRowsChange(rs, re)
			}
			if colsChanged && t.p.OnVisibleColumnsChange != nil {
				t.p.OnVisibleColumnsChange(cs, ce)
			}
			if load && t.p.OnLoadMore != nil {
				t.p.OnLoadMore()
			}
		})
	})
}

// selection is the selection (tracked through the data revision).
func (t *dataTable) selection() tableSel {
	t.dataRev.Get()
	return t.st.sel
}

func (t *dataTable) colSelectable(def int) bool {
	return def < 0 || def >= len(t.st.defs) || !t.st.defs[def].NoSelect
}

func (t *dataTable) setSelection(next tableSel, report bool) {
	if t.st.sel == next {
		return
	}
	t.st.sel = next
	t.bumpData()
	if report && t.p.OnSelectionChange != nil {
		t.p.OnSelectionChange(next.public())
	}
}

func (t *dataTable) rowSelected(row int) bool {
	if row < 0 {
		return false
	}
	if t.multiRows() {
		t.dataRev.Get()
		return t.st.selectedRows.contains(row)
	}
	return t.selection() == tableSel{kind: selRow, row: row}
}

func (t *dataTable) setSelectedRows(next rowSelection, report bool) {
	if next.equal(t.st.selectedRows) {
		return
	}
	t.st.selectedRows = next
	t.bumpData()
	if report && t.p.OnSelectedRowsChange != nil {
		t.p.OnSelectedRowsChange(next.slice())
	}
}

// selectRowsPublic selects rows for the app: the last of them (in the order given) becomes the anchor and the keyboard's row.
func (t *dataTable) selectRowsPublic(rows []int) {
	t.setSelectedRows(normalizeRowSelection(rows, core.Untracked(t.cx, t.rowCount)), false)
	last := -1
	for _, row := range slices.Backward(rows) {
		if t.st.selectedRows.contains(row) {
			last = row
			break
		}
	}
	t.st.anchorRow = last
	if last < 0 {
		t.setSelection(tableSel{}, false)
		return
	}
	t.setSelection(tableSel{kind: selRow, row: last}, false)
	t.revealRow(last)
}

// secondary reports whether mods hold the command key: Command with Apple's keys, Control otherwise.
func (t *dataTable) secondary(mods core.Modifiers) bool {
	if core.Untracked(t.cx, t.cx.Env().AppleKeys) {
		return mods.Platform
	}
	return mods.Control
}

func (t *dataTable) multiPress(row int, mods core.Modifiers) {
	rows := core.Untracked(t.cx, t.rowCount)
	anchor := t.st.anchorRow
	switch {
	case mods.Shift:
		if anchor < 0 {
			anchor = row
		}
		t.setSelectedRows(rangeSelection(anchor, row, rows), true)
	case t.secondary(mods):
		t.setSelectedRows(t.st.selectedRows.toggle(row, rows), true)
		t.st.anchorRow = row
	default:
		if t.st.selectedRows.count != 1 || t.st.selectedRows.spans[0].start != row {
			t.setSelectedRows(singleRowSelection(row, rows), true)
		}
		t.st.anchorRow = row
	}
	t.setSelection(tableSel{kind: selRow, row: row}, false)
	t.revealRow(row)
}

func (t *dataTable) selectPublic(s Selection, report bool) {
	rows := core.Untracked(t.cx, t.rowCount)
	if t.multiRows() && s.Column < 0 {
		var selected rowSelection
		if s.Row >= 0 && s.Row < rows {
			selected = singleRowSelection(s.Row, rows)
			t.st.anchorRow = s.Row
		} else {
			t.st.anchorRow = -1
		}
		t.setSelectedRows(selected, report)
	}
	t.setSelection(t.keepActive(clampSel(s.sel(), t.selectable(), rows, t.st.columns.len())), report)
	t.revealSelection()
}

func (t *dataTable) selectableColumns() []int {
	var out []int
	for _, def := range t.st.columns.order {
		if t.colSelectable(def) {
			out = append(out, def)
		}
	}
	return out
}

func (t *dataTable) untrackedGeo() tableGeo { return core.Untracked(t.cx, t.geo) }

// nav is what a key moves the selection to now.
func (t *dataTable) nav() tableNav {
	g := t.untrackedGeo()
	return tableNav{sel: core.Untracked(t.cx, t.selectable), rows: core.Untracked(t.cx, t.rowCount), columns: t.selectableColumns(),
		page: max(int(g.y.viewport/float64(g.rowHeight)), 1), wrap: !t.p.NoLoopSelection}
}

// sideways is an arrow key's move among the columns, which right to left
// run the other way.
func (t *dataTable) sideways(m tableMove) tableMove {
	if !t.rtl.GetUntracked() {
		return m
	}
	switch m {
	case moveLeft:
		return moveRight
	case moveRight:
		return moveLeft
	}
	return m
}

// keyMove moves the selection by a key.
func (t *dataTable) keyMove(m tableMove) {
	m = t.sideways(m)
	if t.keyTree(m) {
		return
	}
	if t.multiRows() {
		t.keyMoveRows(m, false)
		return
	}
	if next, ok := t.nav().step(t.st.sel, m); ok {
		t.setSelection(next, true)
		t.revealSelection()
	}
}

// keyExtend moves the end of the cell range by a key with Shift, keeping
// its start, or moves as the key alone does without a cell or a range
// selected.
func (t *dataTable) keyExtend(m tableMove) {
	m = t.sideways(m)
	next, ok := t.nav().extend(t.st.sel, m)
	if !ok {
		t.keyMove(m)
		return
	}
	t.setSelection(next, true)
	// The moving end is the one kept in view.
	_, _, r1, c1, _ := next.corners()
	t.revealRow(r1)
	t.revealColumn(c1)
}

// extendTo is the range from the selection's start (a cell's, or a
// range's) to the cell row, def; that cell alone with neither selected.
func (t *dataTable) extendTo(row, def int) tableSel {
	if r0, c0, _, _, ok := t.st.sel.corners(); ok {
		return cellRange(r0, c0, row, def)
	}
	return tableSel{kind: selCell, row: row, col: def}
}

// rangeDrags reports whether a mouse drag selects a range now.
func (t *dataTable) rangeDrags() bool {
	return t.p.CellRangeSelect && core.Untracked(t.cx, t.cellSelect)
}

// cellDragDown starts a drag selecting cells at a mouse button going
// down on a selectable cell; with Shift it extends the selection's range.
func (t *dataTable) cellDragDown(e core.MouseButtonEvent) {
	t.cellDrag = tableCellDrag{}
	if e.Button != core.MouseButtonLeft || !t.rangeDrags() || t.secondary(e.Modifiers) || !t.selectsOn(e.Modifiers) {
		return
	}
	h := t.hitAt(e.Position)
	if h.row < 0 || h.col < 0 || h.lead || !t.colSelectable(h.col) {
		return
	}
	r0, c0 := h.row, h.col
	if e.Modifiers.Shift {
		if sr, sc, _, _, ok := t.st.sel.corners(); ok {
			r0, c0 = sr, sc
		}
	}
	t.cellDrag = tableCellDrag{on: true, r0: r0, c0: c0, r1: h.row, c1: h.col}
}

// cellDragMove moves a drag's end to the selectable cell under the mouse.
func (t *dataTable) cellDragMove(e core.MouseEvent) {
	d := &t.cellDrag
	if !d.on || e.PressedButton != core.MouseButtonLeft {
		return
	}
	h := t.hitAt(e.Position)
	if h.row < 0 || h.col < 0 || h.lead || !t.colSelectable(h.col) || h.row == d.r1 && h.col == d.c1 {
		return
	}
	d.r1, d.c1, d.moved = h.row, h.col, true
	t.hideTip()
	t.focusRef.Focus()
	t.focused.Set(true)
	t.st.active = false
	t.setSelection(cellRange(d.r0, d.c0, d.r1, d.c1), true)
	t.bumpData()
}

func (t *dataTable) keyMoveRows(m tableMove, extend bool) {
	g := t.untrackedGeo()
	nav := tableNav{sel: selectable{rows: true}, rows: core.Untracked(t.cx, t.rowCount), page: max(int(g.y.viewport/float64(g.rowHeight)), 1), wrap: !t.p.NoLoopSelection}
	from := t.st.sel
	if from.kind != selRow {
		from = tableSel{}
	}
	next, ok := nav.step(from, m)
	if !ok {
		return
	}
	row, ok := next.rowOf()
	if !ok {
		return
	}
	if extend {
		anchor := t.st.anchorRow
		if anchor < 0 {
			anchor = row
		}
		t.setSelectedRows(rangeSelection(anchor, row, nav.rows), true)
		t.setSelection(next, false)
		t.revealRow(row)
		return
	}
	t.keyToRow(row)
}

// keyToRow selects row alone, as a key does, and brings it into view.
func (t *dataTable) keyToRow(row int) {
	next := tableSel{kind: selRow, row: row}
	if t.multiRows() {
		if t.st.selectedRows.count != 1 || t.st.selectedRows.spans[0].start != row {
			t.setSelectedRows(singleRowSelection(row, core.Untracked(t.cx, t.rowCount)), true)
		}
		t.st.anchorRow = row
		t.setSelection(next, false)
	} else {
		t.setSelection(next, true)
	}
	t.revealRow(row)
}

func (t *dataTable) tabNav() tableNav {
	return tableNav{
		sel:     core.Untracked(t.cx, t.selectable),
		rows:    core.Untracked(t.cx, t.rowCount),
		columns: t.selectableColumns(),
		page:    1,
		wrap:    !t.p.NoLoopSelection,
	}
}

func (t *dataTable) tabMove(forward bool) {
	if next, ok := t.tabNav().tab(t.st.sel, forward); ok {
		t.setSelection(next, true)
		t.revealSelection()
	}
}

func (t *dataTable) updateTabEdges() {
	if !t.focused.GetUntracked() {
		return
	}
	nav := t.tabNav()
	from := t.st.sel
	_, canFwd := nav.tab(from, true)
	_, canBack := nav.tab(from, false)
	edges := [2]bool{!canFwd, !canBack}
	if t.tabEdges.GetUntracked() != edges {
		t.tabEdges.Set(edges)
	}
}

// keys binds the table's keys while it has the keyboard.
func (t *dataTable) keys(cx *core.Scope) core.Node {
	// Keep tabEdges up to date whenever rows, columns, selection or
	// CellSelect change while focused, without rebinding Tab unless an edge
	// flips.
	cx.Effect(func() {
		t.cellSelect()
		t.rowCount()
		t.layoutRev.Get()
		t.dataRev.Get()
		cx.Untrack(t.updateTabEdges)
	})
	moves := []struct {
		key    string
		m      tableMove
		repeat bool
	}{{"up", moveUp, true}, {"down", moveDown, true}, {"left", moveLeft, true}, {"right", moveRight, true},
		{"pageup", movePageUp, true}, {"pagedown", movePageDown, true}, {"home", moveFirst, true}, {"end", moveLast, true}}
	for _, k := range moves {
		cx.OnKeyWith(k.key, core.KeyOptions{When: core.KeyNotEditing, Repeat: k.repeat}, func() { t.keyMove(k.m) })
	}
	if t.p.CellRangeSelect && !t.multiRows() {
		for _, k := range []struct {
			key string
			m   tableMove
		}{{"shift+up", moveUp}, {"shift+down", moveDown}, {"shift+left", moveLeft}, {"shift+right", moveRight},
			{"shift+pageup", movePageUp}, {"shift+pagedown", movePageDown}, {"shift+home", moveFirst}, {"shift+end", moveLast}} {
			cx.OnKeyWith(k.key, core.KeyOptions{When: core.KeyNotEditing, Repeat: true}, func() { t.keyExtend(k.m) })
		}
	}
	if t.multiRows() {
		for _, k := range []struct {
			key    string
			m      tableMove
			repeat bool
		}{{"shift+up", moveUp, true}, {"shift+down", moveDown, true}, {"shift+pageup", movePageUp, true}, {"shift+pagedown", movePageDown, true}, {"shift+home", moveFirst, false}, {"shift+end", moveLast, false}} {
			cx.OnKeyWith(k.key, core.KeyOptions{When: core.KeyNotEditing, Repeat: k.repeat}, func() { t.keyMoveRows(k.m, true) })
		}
	}
	// Escape clears the selection, and with nothing selected gives up the
	// keyboard.
	cx.OnKey("escape", func() {
		if t.multiRows() && t.st.selectedRows.len() > 0 {
			t.setSelectedRows(rowSelection{}, true)
			t.st.anchorRow = -1
			t.setSelection(tableSel{}, false)
		} else if t.st.sel.kind == selNone || t.multiRows() {
			if t.focusRef.HoldsFocus() {
				t.focusRef.Blur()
			}
			t.focused.Set(false)
		} else {
			t.setSelection(tableSel{}, true)
		}
	})
	cx.OnKeyWith("mod+c", core.KeyOptions{When: core.KeyNotEditing}, t.copySelection)
	// Tab and Shift+Tab step cells when cells select and stay unbound at the
	// first and last cell (and whenever cells do not select) so focus leaves
	// the table.
	return core.Group{
		core.Show{When: func() bool { return !t.tabEdges.Get()[0] }, Then: func(cx *core.Scope) core.Node {
			cx.OnKeyWith("tab", core.KeyOptions{When: core.KeyNotEditing}, func() { t.tabMove(true) })
			return nil
		}},
		core.Show{When: func() bool { return !t.tabEdges.Get()[1] }, Then: func(cx *core.Scope) core.Node {
			cx.OnKeyWith("shift+tab", core.KeyOptions{When: core.KeyNotEditing}, func() { t.tabMove(false) })
			return nil
		}},
		t.bindSort(),
	}
}

func (t *dataTable) revealSelection() {
	if r, ok := t.st.sel.rowOf(); ok {
		t.revealRow(r)
	}
	if c, ok := t.st.sel.colOf(); ok {
		t.revealColumn(c)
	}
}

func (t *dataTable) scrollToContentY(target float64, animated bool) {
	g := t.untrackedGeo()
	origin := t.originY.GetUntracked()
	nextOrigin, scroll, jumped := g.y.jump(origin, target)
	if jumped {
		animated = false
	}
	if nextOrigin != origin {
		t.cx.Batch(func() {
			t.originY.Set(nextOrigin)
			t.scrollY.Set(core.Points(scroll))
		})
	}
	t.vscroll.ScrollTo(core.Point{Y: core.Points(scroll)}, animated)
}

func (t *dataTable) scrollToContentX(target float64, animated bool) {
	g := t.untrackedGeo()
	origin := t.originX.GetUntracked()
	nextOrigin, scroll, jumped := g.x.jump(origin, target)
	if jumped {
		animated = false
	}
	if nextOrigin != origin {
		t.cx.Batch(func() {
			t.originX.Set(nextOrigin)
			t.scrollX.Set(core.Points(scroll))
		})
	}
	t.showScrollX(scroll, animated)
}

func (t *dataTable) revealRow(row int) {
	g := t.untrackedGeo()
	top := g.insetTop + float64(row)*float64(g.rowHeight)
	if to := g.y.reveal(g.cy, top, top+float64(g.rowHeight)); to != g.cy {
		t.scrollToContentY(to, false)
	}
}

func (t *dataTable) revealColumn(def int) {
	g := t.untrackedGeo()
	c := t.st.columns
	if !c.hasDef(def) {
		return
	}
	display := c.displayOf(def)
	if !c.scrolls(display) {
		return
	}
	start := c.start(display) - c.fixedWidth()
	if to := g.x.reveal(g.cx, start, start+float64(c.displayWidth(display))); to != g.cx {
		t.scrollToContentX(to, false)
	}
}

func (t *dataTable) scrollToRow(row int, animated bool) {
	g := t.untrackedGeo()
	rows := core.Untracked(t.cx, t.rowCount)
	if rows == 0 {
		return
	}
	top := g.insetTop + float64(min(max(row, 0), rows-1))*float64(g.rowHeight)
	t.scrollToContentY(top, animated)
}

func (t *dataTable) scrollToColumn(key string, animated bool) {
	def := t.defOf(key)
	c := t.st.columns
	if !c.hasDef(def) || !c.scrolls(c.displayOf(def)) {
		return
	}
	start := c.start(c.displayOf(def)) - c.fixedWidth()
	t.scrollToContentX(start, animated)
}

// tableHit is what a press landed on: a row and a column (-1 for none),
// a row number, or a column title.
type tableHit struct {
	row, col int
	lead     bool
	header   bool
}

// streakClicks is the clicks of a press of hit that the platform counted
// clicks (one or more), after the last press: a press of the same target
// continues the streak, another starts over at 1.
func streakClicks(hasLast bool, last tableHit, lastClicks int, hit tableHit, clicks int) int {
	if hasLast && clicks > 1 && last == hit {
		return min(lastClicks+1, clicks)
	}
	return 1
}

// clicksOn returns the click count for a press of hit that the platform
// counted clicks: a streak counts only presses of the same target, so a
// quick press of another row, cell or title is a first press. Presses not
// from a pointer (clicks <= 0) leave the streak alone.
func (t *dataTable) clicksOn(hit tableHit, clicks int) int {
	if clicks <= 0 {
		return 0
	}
	last, key := t.lastPress, ""
	if t.p.RowKey != nil && hit.row >= 0 {
		key = core.Untracked(t.cx, func() string { return t.p.RowKey(hit.row) })
		if last.row >= 0 {
			// The last press's row is where its key is now: here or nowhere.
			last.row = -1
			if key == t.lastPressKey {
				last.row = hit.row
			}
		}
	}
	counted := streakClicks(t.hasLastPress, last, t.lastPressClicks, hit, clicks)
	t.hasLastPress, t.lastPress, t.lastPressClicks, t.lastPressKey = true, hit, counted, key
	return counted
}

// hitAt is what is at p in the hit layer's scrolled content.
func (t *dataTable) hitAt(p core.Point) tableHit {
	g := t.untrackedGeo()
	vx := p.X
	t.cx.Untrack(func() { vx = t.inward(p.X-t.nativeX(t.scrollX.Get()), t.viewport.Get().Width) })
	vy := float64(p.Y - t.scrollY.GetUntracked())
	h := tableHit{row: -1, col: -1}
	if at := math.Floor((g.cy + vy - g.insetTop) / float64(g.rowHeight)); at >= 0 && int(at) < core.Untracked(t.cx, t.rowCount) {
		h.row = int(at)
	}
	if vx < core.Points(g.lead) {
		h.lead = true
		return h
	}
	if d := t.st.columns.displayAt(float64(vx)-float64(g.lead), g.cx, g.x.viewport); d >= 0 {
		h.col = t.st.columns.def(d)
	}
	return h
}

// selectsOn reports whether a press with mods selects a row.
func (t *dataTable) selectsOn(mods core.Modifiers) bool {
	return !t.p.NoSelectOnModifierPress || !(t.secondary(mods) || mods.Shift)
}

// press is a press of hit, as gpui-component's table takes it: a cell when
// cells select (the selected cell again, without row numbers, its row); a
// row when rows select, of a press of its number or of a row whose cells
// do not select.
func (t *dataTable) press(h tableHit, clicks int, mods core.Modifiers) {
	clicks = t.clicksOn(h, clicks)
	t.hideTip()
	t.focusRef.Focus()
	t.focused.Set(true)
	t.st.active = false
	if h.row < 0 {
		t.bumpData()
		return
	}
	a := t.selectable()
	col := -1
	if !h.lead {
		col = h.col
	}
	if t.multiRows() {
		t.multiPress(h.row, mods)
		t.bumpData()
		if t.p.OnRowPress != nil {
			t.p.OnRowPress(Press{Row: h.row, Column: col, Clicks: clicks, Modifiers: mods})
		}
		if clicks == 2 && t.p.OnDoublePress != nil {
			t.p.OnDoublePress(h.row, col)
		}
		return
	}
	var next tableSel
	ok := false
	switch {
	case col >= 0 && a.cells && !t.colSelectable(col):
	case col >= 0 && a.cells && t.p.CellRangeSelect && mods.Shift && !t.secondary(mods) && t.selectsOn(mods):
		next, ok = t.extendTo(h.row, col), true
	case col >= 0 && a.cells:
		again := t.st.sel == tableSel{kind: selCell, row: h.row, col: col}
		if !t.rowHeaderShown() && a.rows && again && clicks != 2 && t.selectsOn(mods) {
			next, ok = tableSel{kind: selRow, row: h.row}, true
		} else {
			next, ok = tableSel{kind: selCell, row: h.row, col: col}, true
		}
	case a.rows && t.selectsOn(mods):
		next, ok = tableSel{kind: selRow, row: h.row}, true
	}
	if ok {
		t.setSelection(next, true)
	}
	t.bumpData()
	if t.p.OnRowPress != nil {
		t.p.OnRowPress(Press{Row: h.row, Column: col, Clicks: clicks, Modifiers: mods})
	}
	if clicks == 2 && t.p.OnDoublePress != nil {
		t.p.OnDoublePress(h.row, col)
	}
}

// contextMenu marks what hit names as the menu's and tells the app.
func (t *dataTable) contextMenu(h tableHit, at core.Point) {
	t.focusRef.Focus()
	t.focused.Set(true)
	col := h.col
	if h.lead {
		col = -1
	}
	// Where rows select and cells do not, the row is the menu's.
	mark := col
	if h.row >= 0 && !core.Untracked(t.cx, t.cellSelect) {
		mark = -1
	}
	t.st.active, t.st.activeRow, t.st.activeCol = true, h.row, mark
	t.bumpData()
	if t.p.OnContextMenu != nil {
		t.p.OnContextMenu(ContextMenu{Row: h.row, Column: col, At: at})
	}
}

func (t *dataTable) hoverAt(p core.Point) {
	h := t.hitAt(p)
	if t.hover.GetUntracked() != h.row {
		t.hover.Set(h.row)
	}
	cell := noHit
	if h.row >= 0 && h.col >= 0 && !h.lead {
		cell = tableHit{row: h.row, col: h.col}
	}
	if cell == t.tipAt {
		return
	}
	t.hideTip()
	t.tipAt = cell
	if cell != noHit && t.p.CellTooltip != nil && t.cx.Env().Desktop() {
		t.tipStop = t.cx.AfterFunc(cellTooltipDelay, func() { t.tipStop = nil; t.tip.Set(cell) })
	}
}

// noHit is no cell.
var noHit = tableHit{row: -1, col: -1}

// cellTooltipDelay is how long the pointer rests on a cell before its tooltip shows, as a View's Tooltip waits.
const cellTooltipDelay = 500 * time.Millisecond

// hideTip hides the cell tooltip that shows or waits to; it shows again only once the pointer moves to another cell.
func (t *dataTable) hideTip() {
	if t.tipStop != nil {
		t.tipStop()
		t.tipStop = nil
	}
	if t.tip.GetUntracked() != noHit {
		t.tip.Set(noHit)
	}
}

// leave is the pointer leaving the table.
func (t *dataTable) leave() {
	t.hover.Set(-1)
	t.hideTip()
	t.tipAt = noHit
}

// headerPress selects the column def when columns select (sorting is the
// sort button's).
func (t *dataTable) headerPress(def, clicks int) {
	clicks = t.clicksOn(tableHit{row: -1, col: def, header: true}, clicks)
	t.focusRef.Focus()
	t.focused.Set(true)
	if core.Untracked(t.cx, t.selectable).columns && t.colSelectable(def) {
		t.setSelection(tableSel{kind: selColumn, col: def}, true)
	}
	if clicks == 2 && t.p.OnDoublePress != nil {
		t.p.OnDoublePress(-1, def)
	}
}

// sortNext asks for the next sort of column def.
func (t *dataTable) sortNext(def int) {
	if def < 0 || def >= len(t.st.defs) || t.p.OnSortChange == nil {
		return
	}
	key := t.st.defs[def].Key
	var current Sort
	if t.p.Sort != nil {
		current = core.Untracked(t.cx, t.p.Sort)
	}
	next := Sort{Key: key}
	if current.Key == key {
		if current.Descending {
			next = Sort{}
		} else {
			next.Descending = true
		}
	}
	t.p.OnSortChange(next)
}

func (t *dataTable) resizable(def int) bool {
	return !t.p.NoResizeColumns && def < len(t.st.defs) && !t.st.defs[def].NoResize
}

func (t *dataTable) movable(def int) bool {
	return !t.p.NoMoveColumns && def < len(t.st.defs) && !t.st.defs[def].NoMove
}

func (t *dataTable) resizeStart(def int) { t.resizing, t.resizeFrom = def, t.st.columns.width(def) }

func (t *dataTable) resizeMove(offset core.Points) {
	if t.resizing < 0 {
		return
	}
	def := t.resizing
	t.setWidth(def, t.resizeFrom+float32(offset), true)
	// The edge being dragged stays in view, the table scrolling as it
	// passes the viewport's end.
	c := t.st.columns
	display := c.displayOf(def)
	if !c.scrolls(display) {
		return
	}
	g := t.untrackedGeo()
	end := c.start(display) - c.fixedWidth() + float64(c.displayWidth(display))
	if end > g.cx+g.x.viewport {
		if to := g.x.reveal(g.cx, end-1, end); to != g.cx {
			t.scrollToContentX(to, false)
		}
	}
}

// resizeEnd ends a drag at offset; a press that did not move the handle,
// twice in a row, fits the column.
func (t *dataTable) resizeEnd(offset core.Points) {
	def := t.resizing
	t.resizing = -1
	if def < 0 {
		return
	}
	if math.Abs(float64(offset)) > moveSlop {
		t.handleTap = -1
		return
	}
	now := t.cx.Now()
	if t.handleTap == def && now.Sub(t.handleTapAt) < handleDoublePress {
		t.handleTap = -1
		t.fit(def)
		return
	}
	t.handleTap, t.handleTapAt = def, now
}

func (t *dataTable) setWidth(def int, w float32, report bool) float32 {
	if def < 0 || def >= len(t.st.defs) {
		return 0
	}
	if t.st.columns.setWidth(def, w) {
		t.bumpLayout()
		if report && t.p.OnColumnResize != nil {
			t.p.OnColumnResize(t.st.defs[def].Key, core.Points(t.st.columns.width(def)))
		}
	}
	return t.st.columns.width(def)
}

// fit sets column def as wide as its widest text and title need.
func (t *dataTable) fit(def int) float32 {
	if def < 0 || def >= len(t.st.defs) {
		return 0
	}
	font := t.laidOutFont()
	rows := core.Untracked(t.cx, t.rowCount)
	var vs, ve int
	t.cx.Untrack(func() { vs, ve = t.visibleRows() })
	column := t.st.defs[def]
	widest := t.cx.MeasureText(column.title(), font).Width
	if column.Sortable {
		widest += sortWidth
	}
	if t.resizable(def) {
		widest += float32(parts.HandleBand)
	}
	t.cx.Untrack(func() {
		for row := max(vs-fitRows, 0); row < min(ve+fitRows, rows); row++ {
			if text := t.cellText(row, def); text != "" {
				widest = max(widest, t.cx.MeasureText(text, font).Width)
			}
		}
	})
	pad := float32(0)
	if column.FitPadding > 0 {
		pad = float32(column.FitPadding)
	}
	return t.setWidth(def, float32(math.Ceil(float64(widest+pad))), true)
}

func (t *dataTable) moveStart(display int) {
	t.drag.Set(tableDrag{from: display, to: display})
}

// moveTo has a title's drag at x from the start of the table's viewport,
// travelled points from where it went down.
func (t *dataTable) moveTo(x, travelled float32) {
	d := t.drag.GetUntracked()
	if d.from < 0 {
		return
	}
	g := t.untrackedGeo()
	c := t.st.columns
	tx := float64(x - g.lead)
	var at int
	if tx < float64(g.fixed) {
		at = c.displayAt(math.Max(tx, 0), 0, g.x.viewport)
	} else {
		at = c.displayAt(tx, g.cx, g.x.viewport)
	}
	lo, hi := c.groupRange(d.from)
	if at < 0 {
		if tx < 0 {
			at = lo
		} else {
			at = hi
		}
	}
	next := tableDrag{from: d.from, to: max(lo, min(at, hi)), moving: d.moving || math.Abs(float64(travelled)) > moveSlop}
	if next != d {
		t.drag.Set(next)
	}
}

func (t *dataTable) moveEnd(drop bool) {
	d := t.drag.GetUntracked()
	t.drag.Set(tableDrag{from: -1})
	if !drop || d.from < 0 || !d.moving || d.from == d.to {
		return
	}
	c := t.st.columns
	key := t.st.defs[c.def(d.from)].Key
	if !c.moveTo(d.from, d.to) {
		return
	}
	order := make([]string, c.len())
	for i, def := range c.order {
		order[i] = t.st.defs[def].Key
	}
	t.bumpLayout()
	if t.p.OnColumnMove != nil {
		t.p.OnColumnMove(ColumnMove{Key: key, From: d.from, To: d.to, Order: order})
	}
}

// dump is the titles and the texts of rows start to end (all for end < 0).
func (t *dataTable) dump(start, end int) Dump {
	rows := core.Untracked(t.cx, t.rowCount)
	if end < 0 || end > rows {
		end = rows
	}
	start = max(start, 0)
	var out Dump
	t.cx.Untrack(func() {
		order := t.st.columns.order
		nCols := len(order)
		out.Headers = make([]string, nCols)
		for i, def := range order {
			out.Headers[i] = t.title(def)
		}
		if start >= end {
			return
		}
		nRows := end - start
		out.Rows = make([][]string, nRows)
		flat := make([]string, nRows*nCols)
		if t.p.Data != nil && t.p.Text == nil {
			data := t.p.Data()
			if data == nil {
				for i := range nRows {
					out.Rows[i] = flat[i*nCols : (i+1)*nCols : (i+1)*nCols]
				}
				return
			}
			ds := t.dataStart()
			dataLen := data.len
			cols := make([]rowColumn, nCols)
			var numColBuf [16]int
			numColIdx := numColBuf[:0]
			for j, def := range order {
				if def >= 0 && def < len(t.st.defs) {
					cols[j] = data.columns[t.st.defs[def].Key]
					if len(cols[j].numbers) > 0 {
						numColIdx = append(numColIdx, j)
					}
				}
			}
			if len(numColIdx) == 0 {
				for i := range nRows {
					row := start + i
					cells := flat[i*nCols : (i+1)*nCols : (i+1)*nCols]
					dr := row - ds
					if dr >= 0 && dr < dataLen {
						for j := range nCols {
							cells[j] = cols[j].text(dr)
						}
					}
					out.Rows[i] = cells
				}
				return
			}
			numLens := make([]uint16, 0, nRows*len(numColIdx))
			var numBuf strings.Builder
			numBuf.Grow(nRows * len(numColIdx) * 8)
			var scratch [64]byte
			for i := range nRows {
				row := start + i
				baseIdx := i * nCols
				cells := flat[baseIdx : baseIdx+nCols : baseIdx+nCols]
				dr := row - ds
				if dr >= 0 && dr < dataLen {
					for j := range nCols {
						c := cols[j]
						switch {
						case dr < len(c.texts):
							cells[j] = c.texts[dr]
						case dr < len(c.numbers):
							if n := c.numbers[dr]; !math.IsNaN(n) {
								pStart := numBuf.Len()
								if n >= -1e15 && n <= 1e15 && n == math.Trunc(n) && !(n == 0 && math.Signbit(n)) {
									numBuf.Write(strconv.AppendInt(scratch[:0], int64(n), 10))
								} else {
									numBuf.Write(strconv.AppendFloat(scratch[:0], n, 'f', -1, 64))
								}
								numLens = append(numLens, uint16(numBuf.Len()-pStart))
							}
						case dr < len(c.bools):
							cells[j] = strconv.FormatBool(c.bools[dr])
						}
					}
				}
				out.Rows[i] = cells
			}
			if len(numLens) > 0 {
				formatted := numBuf.String()
				pos := 0
				k := 0
				for i := range nRows {
					dr := start + i - ds
					if dr < 0 || dr >= dataLen {
						continue
					}
					baseIdx := i * nCols
					for _, j := range numColIdx {
						c := cols[j]
						if dr >= len(c.texts) && dr < len(c.numbers) && !math.IsNaN(c.numbers[dr]) {
							l := int(numLens[k])
							flat[baseIdx+j] = formatted[pos : pos+l]
							pos += l
							k++
						}
					}
				}
			}
			return
		}
		textFn := t.p.Text
		nDefs := len(t.st.defs)
		for i := range nRows {
			row := start + i
			cells := flat[i*nCols : (i+1)*nCols : (i+1)*nCols]
			if textFn != nil {
				for j, def := range order {
					if def >= 0 && def < nDefs {
						cells[j] = textFn(row, def)
					}
				}
			}
			out.Rows[i] = cells
		}
	})
	return out
}

// selectionText is the selection's text: a row's cells with tabs, a
// column's with line breaks, a cell's, a range's rows with line breaks
// and their cells with tabs.
func (t *dataTable) selectionText() (string, bool) {
	s := t.st.sel
	hasMulti := t.multiRows() && t.st.selectedRows.len() > 0
	var b strings.Builder
	t.cx.Untrack(func() {
		useData := t.p.Data != nil && t.p.Text == nil
		var data *Rows
		var ds, dataLen int
		if useData {
			data = t.p.Data()
			if data != nil {
				ds = t.dataStart()
				dataLen = data.len
			}
		}
		textFn := t.p.Text
		nDefs := len(t.st.defs)
		var numBuf [64]byte

		resolveCols := func(cols []int) []rowColumn {
			if data == nil {
				return nil
			}
			out := make([]rowColumn, len(cols))
			for j, def := range cols {
				if def >= 0 && def < nDefs {
					out[j] = data.columns[t.st.defs[def].Key]
				}
			}
			return out
		}

		writeRow := func(row int, cols []int, rcols []rowColumn) {
			if useData {
				dr := row - ds
				valid := data != nil && dr >= 0 && dr < dataLen
				for j := range cols {
					if j > 0 {
						b.WriteByte('\t')
					}
					if valid {
						rcols[j].writeTo(&b, dr, numBuf[:0])
					}
				}
				return
			}
			for j, def := range cols {
				if j > 0 {
					b.WriteByte('\t')
				}
				if textFn != nil && row >= 0 && def >= 0 && def < nDefs {
					b.WriteString(textFn(row, def))
				}
			}
		}

		switch {
		case hasMulti:
			nRows, nCols := copyLimit(t.st.selectedRows.len(), len(t.st.columns.order))
			cols := t.st.columns.order[:nCols]
			rcols := resolveCols(cols)
			b.Grow(nRows * max(nCols*2, 1))
			remaining := nRows
			first := true
			for _, sp := range t.st.selectedRows.spans {
				take := min(sp.end-sp.start, remaining)
				for row := sp.start; row < sp.start+take; row++ {
					if !first {
						b.WriteByte('\n')
					}
					first = false
					writeRow(row, cols, rcols)
				}
				remaining -= take
				if remaining == 0 {
					break
				}
			}
		case s.kind == selCell:
			b.WriteString(t.cellText(s.row, s.col))
		case s.kind == selRange:
			cols := t.rangeColumns(s)
			nRows, nCols := copyLimit(max(s.r0, s.r1)-min(s.r0, s.r1)+1, len(cols))
			cols = cols[:nCols]
			rcols := resolveCols(cols)
			b.Grow(nRows * max(nCols*2, 1))
			baseRow := min(s.r0, s.r1)
			for i := range nRows {
				if i > 0 {
					b.WriteByte('\n')
				}
				writeRow(baseRow+i, cols, rcols)
			}
		case s.kind == selRow:
			_, nCols := copyLimit(1, len(t.st.columns.order))
			cols := t.st.columns.order[:nCols]
			rcols := resolveCols(cols)
			b.Grow(nCols * 2)
			writeRow(s.row, cols, rcols)
		case s.kind == selColumn:
			nRows, _ := copyLimit(t.rowCount(), 1)
			b.Grow(nRows * 2)
			if useData {
				var col rowColumn
				if data != nil && s.col >= 0 && s.col < nDefs {
					col = data.columns[t.st.defs[s.col].Key]
				}
				for row := range nRows {
					if row > 0 {
						b.WriteByte('\n')
					}
					dr := row - ds
					if data != nil && dr >= 0 && dr < dataLen {
						col.writeTo(&b, dr, numBuf[:0])
					}
				}
			} else {
				for row := range nRows {
					if row > 0 {
						b.WriteByte('\n')
					}
					if textFn != nil && s.col >= 0 && s.col < nDefs {
						b.WriteString(textFn(row, s.col))
					}
				}
			}
		}
	})
	return b.String(), hasMulti || s.kind != selNone
}

func (t *dataTable) copySelection() {
	if text, ok := t.selectionText(); ok {
		t.cx.SetClipboard(text)
	}
}
