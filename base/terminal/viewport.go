package terminal

import "github.com/nsgo-dev/nsgo/core"

// Viewport is what a View shows of its terminal and where, for an app that
// aligns content of its own with the rows: a gutter, markers or a scroll
// indicator. Row r of the screen and scrollback has its top at
//
//	Padding.Y + core.Points(r-Row)*Cell.Height - Offset
//
// in the view. The last rows show while Row+Rows is ContentRows.
type Viewport struct {
	// Row is the first row shown, counted as CommandMark.Row from the top of
	// the scrollback. The alternate screen has no scrollback, so it is 0.
	Row int
	// Offset is how far the view is scrolled past Row, less than a cell's
	// height, in points on whole device pixels: the part of Row above the
	// grid, and of a row after the last one within it. It is below 0 above the
	// first row, or any distance below the last, while the platform lets a
	// scroll stretch past an edge.
	Offset core.Points
	// Cols and Rows are the grid's size in cells, as OnSizeChange has it, and
	// ContentRows the rows of the screen and scrollback together.
	Cols, Rows  int
	ContentRows int
	// EndRow is the row after the last one the output reached, counted as
	// Row, where a command block that is still running ends: below the last
	// text and every row above the cursor, and below the cursor's own once
	// something precedes the cursor on it. ContentRows also counts the blank
	// rows the screen has after that. On an empty screen it is the screen's
	// first row, so 0 without a scrollback, and on the alternate screen, which
	// has no command blocks, it is ContentRows.
	EndRow int
	// Cell is the size of a cell, Padding the room left of and above the grid,
	// the default one resolved, and Size the view's own without its key bar.
	Cell    core.Size
	Padding Padding
	Size    core.Size
	// AltScreen reports that the program shows the alternate screen.
	AltScreen bool
}

// Viewport returns what the mounted view shows, as it last drew it. It is a
// signal, so a style that reads it moves in the same frame as the rows; it is
// the zero Viewport before the first drawing and without a terminal.
// What reads it follows only if the view was mounted by then, so put it after
// the View in the tree. View.OnViewportChange hears its changes.
func (r *Ref) Viewport() Viewport {
	if r.v == nil {
		return Viewport{}
	}
	r.v.gone.Get()
	return r.v.viewport.Get()
}

// syncViewport takes what the view shows once the rows are drawn or moved, and
// posts it to OnViewportChange if that is not what it last heard.
func (v *view) syncViewport() {
	l := &v.layer
	if v.cols <= 0 || v.rows <= 0 {
		return
	}
	v.setViewport(Viewport{
		Row: l.top, Offset: l.past.GetUntracked(),
		Cols: v.cols, Rows: v.rows, ContentRows: l.total, EndRow: l.outputEnd,
		Cell:    core.Size{Width: core.Points(v.cellW), Height: core.Points(v.cellH)},
		Padding: Padding{X: core.Points(v.padX), Y: core.Points(v.padY)},
		Size:    v.lastSize, AltScreen: l.alt,
	})
}

// readOutputEnd reads Viewport.EndRow of a frame's snapshot, once readNext did
// its rows; t.mu is held.
func (v *view) readOutputEnd(contentGen uint64) {
	l, term := &v.layer, v.t.term
	if l.outputRead && l.outputGen == contentGen {
		return
	}
	l.outputRead, l.outputGen = true, contentGen
	if l.alt {
		l.outputEnd = l.total
		return
	}
	x, end := term.Cursor()
	if x > 0 {
		end++
	}
	if y, ok := term.LastTextRow(end); ok {
		end = y + 1
	}
	l.outputEnd = term.ScrollbackRows() + end
}

func (v *view) setViewport(to Viewport) {
	if to == v.viewport.GetUntracked() {
		return
	}
	v.viewport.Set(to)
	if v.p.OnViewportChange == nil || v.viewportPosted {
		return
	}
	v.viewportPosted = true
	v.cx.Post(func() {
		v.viewportPosted = false
		if now := v.viewport.GetUntracked(); now != v.viewportReported {
			v.viewportReported = now
			v.p.OnViewportChange(now)
		}
	})
}
