package vt

import (
	"runtime"
	"unsafe"
)

// GridRow is a copy of one row of a terminal, read as a RenderState's rows
// are, for a row its frame does not hold. The zero value is an empty row.
type GridRow struct {
	cells     []Cell
	styles    map[uint16]Style
	graphemes map[int][]rune
	prompt    RowPrompt
	wrap      bool

	// Out-parameters, kept to spare an allocation per cell.
	ref   GridRef
	raw   uint64
	style style
}

// ReadRow copies row y of the viewport into r, or of the rows below it when y
// is past its last, and reports whether there is one.
func (t *Terminal) ReadRow(y int, r *GridRow) bool { return t.readRow(y, r, t.CellAt) }

// ReadScreenRow is ReadRow for a row of the screen and its scrollback, 0 the
// oldest, wherever the viewport is.
func (t *Terminal) ReadScreenRow(y int, r *GridRow) bool { return t.readRow(y, r, t.ScreenCellAt) }

func (t *Terminal) readRow(y int, r *GridRow, cellAt func(x, y int) (GridRef, bool)) bool {
	r.cells, r.prompt, r.wrap = r.cells[:0], NoPrompt, false
	clear(r.styles)
	clear(r.graphemes)
	cols, _ := t.Size()
	var found bool
	if r.ref, found = cellAt(0, y); !found {
		return false
	}
	defer runtime.KeepAlive(r)
	ref, raw := uintptr(unsafe.Pointer(&r.ref)), uintptr(unsafe.Pointer(&r.raw))
	for x := range cols {
		// The cells of a row are next to each other in its page.
		r.ref.x, r.raw = uint16(x), 0
		if !ok(call(fnGridRefCell, ref, raw)) {
			break
		}
		c := cellOf(r.raw)
		r.cells = append(r.cells, c)
		if _, read := r.styles[c.Style]; c.Style != 0 && !read {
			r.style = style{}
			if ok(call(fnGridRefStyle, ref, uintptr(unsafe.Pointer(&r.style)))) {
				if r.styles == nil {
					r.styles = map[uint16]Style{}
				}
				r.styles[c.Style] = r.style.style()
			}
		}
		if c.Grapheme {
			if r.graphemes == nil {
				r.graphemes = map[int][]rune{}
			}
			r.graphemes[x] = graphemesAt(&r.ref)
		}
	}
	r.prompt, r.wrap = t.rowInfo(y, cellAt)
	return true
}

// graphemesAt returns the codepoints of a cell.
func graphemesAt(ref *GridRef) []rune {
	buf := make([]uint32, 16)
	for {
		var n uintptr
		res := call(fnGridRefGraphemes, uintptr(unsafe.Pointer(ref)), uintptr(unsafe.Pointer(&buf[0])), uintptr(len(buf)), uintptr(unsafe.Pointer(&n)))
		if Result(int32(res)) == OutOfSpace && int(n) > len(buf) {
			buf = make([]uint32, n)
			continue
		}
		if !ok(res) {
			return nil
		}
		out := make([]rune, n)
		for i, c := range buf[:n] {
			out[i] = rune(c)
		}
		return out
	}
}

// RowCells returns the cells of the row, valid until the next ReadRow.
func (r *GridRow) RowCells() []Cell { return r.cells }

// CellStyle returns the style of cell x.
func (r *GridRow) CellStyle(x int) Style {
	if x < 0 || x >= len(r.cells) {
		return Style{}
	}
	return r.styles[r.cells[x].Style]
}

// CellGraphemes appends the codepoints of cell x to buf.
func (r *GridRow) CellGraphemes(x int, buf []rune) []rune {
	if x < 0 || x >= len(r.cells) {
		return buf
	}
	if g, ok := r.graphemes[x]; ok {
		return append(buf, g...)
	}
	if c := r.cells[x].Codepoint; c != 0 {
		buf = append(buf, c)
	}
	return buf
}

// RowPrompt returns how the row belongs to a shell's prompt.
func (r *GridRow) RowPrompt() RowPrompt { return r.prompt }

// Wraps reports whether the row soft-wraps into the next.
func (r *GridRow) Wraps() bool { return r.wrap }
