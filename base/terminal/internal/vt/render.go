package vt

import (
	"runtime"
	"strconv"
	"unsafe"
)

// RenderState is a GhosttyRenderState: what a frame draws of a terminal,
// copied from it by an update, with the rows that changed since the last
// frame marked dirty.
//
// Like all types in package vt, RenderState is not safe for concurrent use.
type RenderState struct {
	h           uintptr
	rows        uintptr // the row iterator
	cells       uintptr // the cells of the iterator's row
	cellsLoaded bool
	// raw holds the cells of the row read last.
	raw []Cell

	// Reusable FFI out-parameter scratch fields to avoid per-call heap
	// escapes when passing pointers into purego call (go:uintptrescapes).
	scratch struct {
		args       [6]uintptr
		dirty      Dirty
		u16        uint16
		u64        uint64
		b          bool
		rowPrompt  RowPrompt
		rowID      RowID
		rowSel     rowSelection
		cellsView  cellsView
		style      style
		colors     renderColors
		cursor     renderCursor
		cpBuf      codepointBuffer
		codepoints [16]uint32
	}
}

func (r *RenderState) call1(fn, a0 uintptr) uintptr {
	r.scratch.args[0] = a0
	res := callSlice(fn, r.scratch.args[:1])
	runtime.KeepAlive(r)
	return res
}

func (r *RenderState) call2(fn, a0, a1 uintptr) uintptr {
	r.scratch.args[0] = a0
	r.scratch.args[1] = a1
	res := callSlice(fn, r.scratch.args[:2])
	runtime.KeepAlive(r)
	return res
}

func (r *RenderState) call3(fn, a0, a1, a2 uintptr) uintptr {
	r.scratch.args[0] = a0
	r.scratch.args[1] = a1
	r.scratch.args[2] = a2
	res := callSlice(fn, r.scratch.args[:3])
	runtime.KeepAlive(r)
	return res
}

// Render state data (GhosttyRenderStateData and its row and cell kinds).
const (
	rsDataCols        = 1
	rsDataRows        = 2
	rsDataDirty       = 3
	rsDataRowIterator = 4
	rsDataCursor      = 18
	rsDataColors      = 19

	rsDataImageIterator = 22

	rowDataDirty     = 1
	rowDataRaw       = 2
	rowDataCells     = 3
	rowDataSelection = 4
	rowDataCellsRaw  = 5
	rowDataID        = 7

	cellDataStyle        = 2
	cellDataGraphemesLen = 3
	cellDataGraphemesBuf = 4
)

// NewRenderState makes an empty render state.
func NewRenderState() (*RenderState, error) {
	r := &RenderState{}
	if err := result(call(fnRenderStateNew, 0, uintptr(unsafe.Pointer(&r.h)))); err != nil {
		return nil, err
	}
	if err := result(call(fnRowIteratorNew, 0, uintptr(unsafe.Pointer(&r.rows)))); err != nil {
		r.Free()
		return nil, err
	}
	if err := result(call(fnRowCellsNew, 0, uintptr(unsafe.Pointer(&r.cells)))); err != nil {
		r.Free()
		return nil, err
	}
	return r, nil
}

// Free frees the render state.
func (r *RenderState) Free() {
	if r.cells != 0 {
		call(fnRowCellsFree, r.cells)
	}
	if r.rows != 0 {
		call(fnRowIteratorFree, r.rows)
	}
	if r.h != 0 {
		call(fnRenderStateFree, r.h)
	}
	*r = RenderState{}
}

// BeginUpdate copies the terminal's state, the only step that needs the
// terminal; EndUpdate finishes the update without it.
func (r *RenderState) BeginUpdate(t *Terminal) error {
	r.cellsLoaded = false
	return result(r.call2(fnRenderStateBeginUpdate, r.h, t.h))
}

// EndUpdate finishes the update BeginUpdate started.
func (r *RenderState) EndUpdate() { r.call1(fnRenderStateEndUpdate, r.h) }

// Update updates the render state from the terminal in one step.
func (r *RenderState) Update(t *Terminal) error {
	if err := r.BeginUpdate(t); err != nil {
		return err
	}
	r.EndUpdate()
	return nil
}

// Clean marks everything drawn.
func (r *RenderState) Clean() { r.call1(fnRenderStateClean, r.h) }

func (r *RenderState) get(data int, out unsafe.Pointer) bool {
	return ok(r.call3(fnRenderStateGet, r.h, uintptr(data), uintptr(out)))
}

// Dirty is how much of a frame changed.
type Dirty int32

const (
	Clean Dirty = iota
	Partial
	Full
)

// Dirty reports how much changed since the last Clean.
func (r *RenderState) Dirty() Dirty {
	r.scratch.dirty = 0
	r.get(rsDataDirty, unsafe.Pointer(&r.scratch.dirty))
	return r.scratch.dirty
}

// Size returns the size of the viewport in cells.
func (r *RenderState) Size() (cols, rows int) {
	r.scratch.u16 = 0
	r.get(rsDataCols, unsafe.Pointer(&r.scratch.u16))
	c := int(r.scratch.u16)
	r.scratch.u16 = 0
	r.get(rsDataRows, unsafe.Pointer(&r.scratch.u16))
	return c, int(r.scratch.u16)
}

// Colors are the colors of a frame: those programs set, else the defaults.
type Colors struct {
	Background, Foreground RGB
	// Cursor is the cursor's color when HasCursor is set; it takes the
	// text's otherwise.
	Cursor    RGB
	HasCursor bool
	Palette   [256]RGB
}

// Colors returns the colors of the frame.
func (r *RenderState) Colors() Colors {
	r.scratch.colors = renderColors{size: unsafe.Sizeof(renderColors{})}
	r.get(rsDataColors, unsafe.Pointer(&r.scratch.colors))
	c := &r.scratch.colors
	return Colors{Background: c.background, Foreground: c.foreground, Cursor: c.cursor, HasCursor: c.cursorHasValue, Palette: c.palette}
}

// Cursor is the cursor of a frame.
type Cursor struct {
	// InView reports that the cursor is in the viewport, at column X of
	// row Y; WideTail that it is on the second half of a wide character.
	InView   bool
	X, Y     int
	WideTail bool
	// Visible reports that programs show the cursor, Blinking that it
	// blinks, Password that the program reads a password.
	Visible, Blinking, Password bool
	Style                       CursorStyle
}

// Cursor returns the cursor of the frame.
func (r *RenderState) Cursor() Cursor {
	r.scratch.cursor = renderCursor{size: unsafe.Sizeof(renderCursor{})}
	r.get(rsDataCursor, unsafe.Pointer(&r.scratch.cursor))
	c := &r.scratch.cursor
	return Cursor{
		InView: c.viewportHasValue, X: int(c.viewportX), Y: int(c.viewportY), WideTail: c.wideTail,
		Visible: c.visible, Blinking: c.blinking, Password: c.passwordInput, Style: CursorStyle(c.visualStyle),
	}
}

// Rows starts going through the rows of the frame, top to bottom, with
// NextRow.
func (r *RenderState) Rows() {
	r.cellsLoaded = false
	r.get(rsDataRowIterator, unsafe.Pointer(&r.rows))
}

// NextRow moves to the next row, and reports whether there is one.
func (r *RenderState) NextRow() bool {
	r.cellsLoaded = false
	return cbool(r.call1(fnRowIteratorNext, r.rows))
}

func (r *RenderState) rowGet(data int, out unsafe.Pointer) bool {
	return ok(r.call3(fnRowGet, r.rows, uintptr(data), uintptr(out)))
}

func (r *RenderState) ensureRowCells() {
	if !r.cellsLoaded {
		r.rowGet(rowDataCells, unsafe.Pointer(&r.cells))
		r.cellsLoaded = true
	}
}

// RowDirty reports whether the row changed since the last Clean.
func (r *RenderState) RowDirty() bool {
	r.scratch.b = false
	return r.rowGet(rowDataDirty, unsafe.Pointer(&r.scratch.b)) && r.scratch.b
}

// RowWrapped reports whether the row soft-wraps into the next.
func (r *RenderState) RowWrapped() bool {
	r.scratch.u64 = 0
	if !r.rowGet(rowDataRaw, unsafe.Pointer(&r.scratch.u64)) {
		return false
	}
	r.scratch.b = false
	return ok(r.call3(fnRowData, uintptr(r.scratch.u64), rowDataWrap, uintptr(unsafe.Pointer(&r.scratch.b)))) && r.scratch.b
}

// RowPrompt returns how the row belongs to a shell's prompt.
func (r *RenderState) RowPrompt() RowPrompt {
	r.scratch.u64 = 0
	if !r.rowGet(rowDataRaw, unsafe.Pointer(&r.scratch.u64)) {
		return NoPrompt
	}
	r.scratch.rowPrompt = NoPrompt
	if !ok(r.call3(fnRowData, uintptr(r.scratch.u64), rowDataSemanticPrompt, uintptr(unsafe.Pointer(&r.scratch.rowPrompt)))) {
		return NoPrompt
	}
	return r.scratch.rowPrompt
}

// RowID returns the identity of the row, which it keeps as it scrolls.
func (r *RenderState) RowID() RowID {
	r.scratch.rowID = RowID{}
	r.rowGet(rowDataID, unsafe.Pointer(&r.scratch.rowID))
	return r.scratch.rowID
}

// RowSelection returns the selected columns of the row, from start to end
// inclusive.
func (r *RenderState) RowSelection() (start, end int, ok bool) {
	r.scratch.rowSel = rowSelection{size: unsafe.Sizeof(rowSelection{})}
	if !r.rowGet(rowDataSelection, unsafe.Pointer(&r.scratch.rowSel)) {
		return 0, 0, false
	}
	return int(r.scratch.rowSel.startX), int(r.scratch.rowSel.endX), true
}

// Wide is how wide a cell's character is.
type Wide uint8

const (
	Narrow Wide = iota
	// WideChar takes this cell and the next, a SpacerTail.
	WideChar
	SpacerTail
	// SpacerHead ends a soft-wrapped row before a wide character that did
	// not fit.
	SpacerHead
)

// Semantic is what OSC 133 marks a cell as part of.
type Semantic uint8

const (
	SemanticOutput Semantic = iota // also of a cell nothing marked
	SemanticInput
	SemanticPromptText
)

// Cell is a cell of a row.
type Cell struct {
	// Codepoint is the first character, 0 for none. Grapheme reports a
	// cluster; CellGraphemes returns the whole cluster, Codepoint included.
	Codepoint rune
	Grapheme  bool
	// Style identifies the cell's style (CellStyle) among the row's
	// cells: 0 is the default.
	Style     uint16
	Wide      Wide
	Hyperlink bool
	Semantic  Semantic
	// Background is the color of a cell without text whose background
	// a program filled, when HasBackground; Palette tells that it is
	// the palette's color of index Background.R.
	Background    RGB
	HasBackground bool
	Palette       bool
}

// RowCells returns the cells of the row, valid until the next update.
func (r *RenderState) RowCells() []Cell {
	r.scratch.cellsView = cellsView{}
	if !r.rowGet(rowDataCellsRaw, unsafe.Pointer(&r.scratch.cellsView)) || r.scratch.cellsView.ptr == 0 {
		return nil
	}
	raw := foreignSlice[uint64](r.scratch.cellsView.ptr, r.scratch.cellsView.len)
	n := len(raw)
	if cap(r.raw) < n {
		r.raw = make([]Cell, n)
	} else {
		r.raw = r.raw[:n]
	}
	dst := r.raw
	for i, c := range raw {
		dst[i] = cellOf(c)
	}
	return dst
}

// cellOf unpacks a GhosttyCell.
func cellOf(c uint64) Cell {
	var out Cell
	tag := cell.tag.of(c)
	switch tag {
	case 0, 1: // a codepoint, of a grapheme cluster for 1
		out.Codepoint = rune(cell.codepoint.of(c))
		out.Grapheme = tag == 1
	case 2:
		out.HasBackground, out.Palette = true, true
		out.Background.R = uint8(cell.paletteIndex.of(c))
	case 3:
		out.HasBackground = true
		out.Background = RGB{uint8(cell.r.of(c)), uint8(cell.g.of(c)), uint8(cell.b.of(c))}
	}
	out.Style = uint16(cell.styleID.of(c))
	out.Wide = Wide(cell.wide.of(c))
	out.Hyperlink = cell.hyperlink.of(c) != 0
	out.Semantic = Semantic(cell.semantic.of(c))
	return out
}

// Color is the color of a style: none (the default), an index of the
// palette, or an RGB color.
type Color struct {
	Kind  uint8 // 0 none, 1 palette, 2 RGB
	Index uint8
	RGB   RGB
}

func (c styleColor) color() Color {
	switch c.tag {
	case colorPalette:
		return Color{Kind: 1, Index: c.value[0]}
	case colorRGB:
		return Color{Kind: 2, RGB: RGB{c.value[0], c.value[1], c.value[2]}}
	}
	return Color{}
}

// Underline styles.
const (
	UnderlineNone = iota
	UnderlineSingle
	UnderlineDouble
	UnderlineCurly
	UnderlineDotted
	UnderlineDashed
)

// Style is how a cell's text shows.
type Style struct {
	FG, BG, UnderlineColor                                                  Color
	Bold, Italic, Faint, Blink, Inverse, Invisible, Strikethrough, Overline bool
	Underline                                                               int
}

// AppendSGR appends the SGR sequence that sets the style from none to dst.
func (s Style) AppendSGR(dst []byte) []byte {
	dst = append(dst, "\x1b[0"...)
	if s.Bold {
		dst = append(dst, ";1"...)
	}
	if s.Faint {
		dst = append(dst, ";2"...)
	}
	if s.Italic {
		dst = append(dst, ";3"...)
	}
	switch s.Underline {
	case UnderlineNone:
	case UnderlineSingle:
		dst = append(dst, ";4"...)
	default:
		dst = append(dst, ";4:"...)
		dst = strconv.AppendInt(dst, int64(s.Underline), 10)
	}
	if s.Blink {
		dst = append(dst, ";5"...)
	}
	if s.Inverse {
		dst = append(dst, ";7"...)
	}
	if s.Invisible {
		dst = append(dst, ";8"...)
	}
	if s.Strikethrough {
		dst = append(dst, ";9"...)
	}
	if s.Overline {
		dst = append(dst, ";53"...)
	}
	dst = appendSGRColor(dst, ";38", s.FG)
	dst = appendSGRColor(dst, ";48", s.BG)
	dst = appendSGRColor(dst, ";58", s.UnderlineColor)
	return append(dst, 'm')
}

func appendSGRColor(dst []byte, prefix string, c Color) []byte {
	switch c.Kind {
	case 1:
		dst = append(dst, prefix...)
		dst = append(dst, ":5:"...)
		dst = strconv.AppendInt(dst, int64(c.Index), 10)
	case 2:
		dst = append(dst, prefix...)
		dst = append(dst, ":2::"...)
		dst = strconv.AppendInt(dst, int64(c.RGB.R), 10)
		dst = append(dst, ':')
		dst = strconv.AppendInt(dst, int64(c.RGB.G), 10)
		dst = append(dst, ':')
		dst = strconv.AppendInt(dst, int64(c.RGB.B), 10)
	}
	return dst
}

// SGR returns the SGR sequence that sets the style from none.
func (s Style) SGR() string {
	if s == (Style{}) {
		return "\x1b[0m"
	}
	var buf [96]byte
	return string(s.AppendSGR(buf[:0]))
}

// CellStyle returns the style of cell x of the row RowCells read.
func (r *RenderState) CellStyle(x int) Style {
	r.ensureRowCells()
	r.scratch.style = style{}
	if ok(r.call2(fnRowCellsSelect, r.cells, uintptr(x))) {
		r.call3(fnRowCellsGet, r.cells, cellDataStyle, uintptr(unsafe.Pointer(&r.scratch.style)))
	}
	return r.scratch.style.style()
}

// style converts the library's style.
func (s style) style() Style {
	return Style{
		FG: s.fg.color(), BG: s.bg.color(), UnderlineColor: s.underlineColor.color(),
		Bold:          s.flags&styleFlagBold != 0,
		Italic:        s.flags&styleFlagItalic != 0,
		Faint:         s.flags&styleFlagFaint != 0,
		Blink:         s.flags&styleFlagBlink != 0,
		Inverse:       s.flags&styleFlagInverse != 0,
		Invisible:     s.flags&styleFlagInvisible != 0,
		Strikethrough: s.flags&styleFlagStrikethrough != 0,
		Overline:      s.flags&styleFlagOverline != 0,
		Underline:     int((s.flags & styleUnderlineMask) >> styleUnderlineShift),
	}
}

// CellGraphemes appends the codepoints of cell x of the row RowCells read
// to buf.
func (r *RenderState) CellGraphemes(x int, buf []rune) []rune {
	r.ensureRowCells()
	if !ok(r.call2(fnRowCellsSelect, r.cells, uintptr(x))) {
		return buf
	}
	cps := r.scratch.codepoints[:]
	for {
		r.scratch.cpBuf = codepointBuffer{ptr: &cps[0], cap: uintptr(len(cps))}
		res := Result(int32(r.call3(fnRowCellsGet, r.cells, cellDataGraphemesBuf, uintptr(unsafe.Pointer(&r.scratch.cpBuf)))))
		runtime.KeepAlive(cps)
		if res == OutOfSpace && int(r.scratch.cpBuf.len) > len(cps) {
			cps = make([]uint32, r.scratch.cpBuf.len)
			continue
		}
		if res != success || r.scratch.cpBuf.len == 0 {
			return buf
		}
		for _, c := range cps[:r.scratch.cpBuf.len] {
			buf = append(buf, rune(c))
		}
		return buf
	}
}
