package vt

import (
	"bytes"
	"fmt"
	"unsafe"
)

// RowMove is how output moves rows of the screen, counted from its top.
type RowMove struct {
	// Top and Bottom are the first and the last row it moves.
	Top, Bottom int
	// By is how many rows down, up when negative; those moved past Top or
	// Bottom are lost. 0 is up by as many as the output scrolls, maybe none.
	By int
	// Scrollback is set when the rows go up into the scrollback, none of them
	// lost, and the ones below Bottom stay where they are on the screen.
	Scrollback bool
	// Partial is set when only some columns move.
	Partial bool
}

// scrollMargins are the rows and columns that scroll.
type scrollMargins struct {
	top, bottom, left, right int
	cols, rows               int // the size of the screen
}

func (m *scrollMargins) wide() bool  { return m.left == 0 && m.right == m.cols-1 }
func (m *scrollMargins) whole() bool { return m.top == 0 && m.bottom == m.rows-1 && m.wide() }

// resetMargins takes the margins for those of the whole screen, as the library
// does when it is resized or reset.
func (t *Terminal) resetMargins() {
	cols, rows := t.Size()
	t.margins, t.marginsStale = scrollMargins{bottom: rows - 1, right: cols - 1, cols: cols, rows: rows}, false
}

// readMargins reads the margins, for which the library answers only the
// program's own request (DECRQSS). Its parser must be between sequences.
func (t *Terminal) readMargins() {
	t.resetMargins()
	var reply []byte
	gather, deferred := t.reply, t.deferred
	t.reply, t.deferred = &reply, nil
	t.vtWrite([]byte("\x1bP$qr\x1b\\\x1bP$qs\x1b\\"))
	t.reply, t.deferred = gather, deferred
	m := &t.margins
	for part := range bytes.SplitSeq(reply, []byte("\x1b\\")) {
		var first, last int
		var kind rune
		if _, err := fmt.Sscanf(string(part), "\x1bP1$r%d;%d%c", &first, &last, &kind); err != nil {
			continue
		}
		switch kind {
		case 'r':
			m.top, m.bottom = first-1, last-1
		case 's':
			m.left, m.right = first-1, last-1
		}
	}
}

// losesRows reports whether output that scrolls may do so without the rows
// going to the scrollback, or with rows below that stay. What it scrolls on
// the whole screen into the scrollback, TrackedRefs follow.
func (t *Terminal) losesRows() bool {
	return t.tracked > 0 && t.effects.MoveRows != nil && (t.noScrollback || !t.margins.whole())
}

// scroll runs write, the output of p or, when p is nil, any other that may
// scroll, telling the embedder when it does without TrackedRefs following.
func (t *Terminal) scroll(p []byte, write func()) {
	if !t.losesRows() || t.AltScreen() {
		write()
		return
	}
	m := &t.margins
	_, y := t.Cursor()
	// Below the margins nothing scrolls. No byte takes more than one cell,
	// and a wide character wraps a cell early.
	lines := bytes.Count(p, []byte("\n")) + bytes.Count(p, []byte("\v")) + bytes.Count(p, []byte("\f")) + len(p)/max(m.right-m.left, 1) + 1
	if y > m.bottom || p != nil && y+lines <= m.bottom {
		write()
		return
	}
	t.effects.MoveRows(RowMove{Top: m.top, Bottom: m.bottom, Scrollback: m.top == 0 && m.wide() && !t.noScrollback, Partial: !m.wide()}, write)
}

// rowMove returns what the sequence that final, its last byte, ends does to the
// rows of the screen: IL, DL, SU, SD or, in an escape sequence, RI.
func (t *Terminal) rowMove(final byte) (RowMove, bool) {
	m := &t.margins
	x, y := t.Cursor()
	in := y >= m.top && y <= m.bottom && x >= m.left && x <= m.right
	r := RowMove{Top: m.top, Bottom: m.bottom, Partial: !m.wide()}
	n := 1
	if t.scanFinal == scanCSI {
		n = min(t.csiCountParam(), m.rows)
	} else {
		if final != 'M' || y != m.top {
			return r, false
		}
		final = 'T' // RI scrolls down only from the top
	}
	if n == 0 || (final == 'L' || final == 'M' || t.scanFinal != scanCSI) && !in {
		return r, false
	}
	switch final {
	case 'L':
		r.Top, r.By = y, n
	case 'M':
		r.Top, r.By = y, -n
	case 'S':
		r.By = -n
		r.Scrollback = m.top == 0 && !r.Partial && !t.noScrollback
	case 'T':
		r.By = n
	}
	return r, true
}

// csiCountParam returns the only number of the CSI sequence that just ended, 1
// without one, and 0 for a sequence the library ignores.
func (t *Terminal) csiCountParam() int {
	switch t.csiState {
	case csiStart:
		return 1
	case csiNumber, csiNumberEnd:
		return t.csiParam
	}
	return 0
}

// TrackedRef is a GhosttyTrackedGridRef to the first cell of a row, which it
// follows as the row scrolls, is reflowed or moves into the scrollback. It
// belongs to the screen active when it was made, and does not follow what
// Effects.MoveRows tells of.
type TrackedRef uintptr

// TrackRow returns a reference to row y of the active screen and its
// scrollback, 0 when it cannot. UntrackRow frees it.
func (t *Terminal) TrackRow(y int) TrackedRef { return t.track(pointScreen, y) }

// TrackScreenRow is TrackRow with the row counted from the top of the screen,
// which takes no longer when the scrollback is long.
func (t *Terminal) TrackScreenRow(y int) TrackedRef { return t.track(pointActive, y) }

func (t *Terminal) track(tag int32, y int) TrackedRef {
	t.scratch.tracked = 0
	if terminalGridRefTrack(t.h, point{tag: tag, y: uint32(max(y, 0))}, &t.scratch.tracked) != 0 {
		return 0
	}
	t.tracked++
	return TrackedRef(t.scratch.tracked)
}

// TrackedRow returns the row r is at now, among those of its screen and the
// scrollback, and whether the terminal still has it. Its screen must be the
// active one.
func (t *Terminal) TrackedRow(r TrackedRef) (int, bool) {
	_, y, ok := t.TrackedCell(r)
	return y, ok
}

// TrackedCell is TrackedRow with the column, past 0 when a reflow joined the
// row to the one above.
func (t *Terminal) TrackedCell(r TrackedRef) (x, y int, found bool) {
	return t.trackedCell(r, pointScreen)
}

// TrackedScreenCell is TrackedCell with the row counted as TrackScreenRow does,
// and false for one in the scrollback.
func (t *Terminal) TrackedScreenCell(r TrackedRef) (x, y int, found bool) {
	return t.trackedCell(r, pointActive)
}

func (t *Terminal) trackedCell(r TrackedRef, tag uintptr) (x, y int, found bool) {
	if r == 0 {
		return 0, 0, false
	}
	at := &t.scratch.trackedAt
	at.x, at.y = 0, 0
	res := call(fnTrackedGridRefPoint, uintptr(r), tag, uintptr(unsafe.Pointer(at)))
	return int(at.x), int(at.y), ok(res)
}

// UntrackRow frees the reference.
func (t *Terminal) UntrackRow(r TrackedRef) {
	if r != 0 {
		call(fnTrackedGridRefFree, uintptr(r))
		t.tracked--
	}
}
