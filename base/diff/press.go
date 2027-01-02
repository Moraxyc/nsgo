package diff

import (
	"strconv"
	"strings"

	"github.com/nsgo-dev/nsgo/core"
)

// Presses on the lines' text (OnLinePress). A press target per line would be a Tab stop per line, so the lines of a column are one stop, as a list's rows are: the line the focus was on last while its row is made, else the first in view, and Up and Down move the focus between them. A fitted view keeps the stop's row made, as the user reaches it from the views around it.

// lineStop is the line of a column Tab reaches.
type lineStop struct {
	// at is the line the focus or a press was on last, Line -1 for none.
	at *core.Signal[Line]
	// row is the row of the stop, -1 for none.
	row *core.Memo[int]
	// refs are the column's made rows.
	refs map[int]*core.Ref
}

func (v *dv) newLineStop(col int) *lineStop {
	l := &lineStop{at: core.NewSignal(v.cx, Line{Line: -1}), refs: map[int]*core.Ref{}}
	l.row = core.NewMemo(v.cx, func() int {
		v.rev.Get()
		v.geo.Get()
		side := col
		if v.unifiedSig.Get() {
			side = -1
		}
		first, end := v.windowRows()
		fit := v.p.FitContent
		if at := l.at.Get(); at.Line >= 0 {
			if i := v.rowOfLine(at.Side, at.Line); i >= 0 && (fit || i >= first && i < end) && v.hasText(i, side) {
				return i
			}
		}
		if fit {
			if len(v.rows) == 0 || v.viewport.Get().Width <= 0 {
				return -1
			}
			y, _, _ := v.shown()
			from := v.rowAt(max(y, 0))
			if i := v.nextLine(from-1, 1, side); i >= 0 {
				return i
			}
			return v.nextLine(from, -1, side)
		}
		if end == 0 {
			return -1
		}
		if i := v.nextLine(v.rowAt(float32(v.scrollY.Get()))-1, 1, side); i >= 0 && i < end {
			return i
		}
		return -1
	})
	return l
}

// lineStop is the stop of column side, unified's in the new side's.
func (v *dv) lineStop(side int) *lineStop {
	if side == int(Old) {
		return v.lines[Old]
	}
	return v.lines[New]
}

// selectable reports whether the user selects the rows' text.
func (v *dv) selectable() bool { return v.p.Selectable || v.p.RenderRegionActions != nil }

// hasText reports whether row i shows a line in column side.
func (v *dv) hasText(i, side int) bool {
	r := v.rows[i]
	if r.kind == rowSeparator || r.kind == rowFile {
		return false
	}
	_, line := r.pieceSide(side)
	return line >= 0
}

// nextLine is the nearest row from i by steps of by that shows a line in
// column side, -1 for none.
func (v *dv) nextLine(i, by, side int) int {
	for i += by; i >= 0 && i < len(v.rows); i += by {
		if v.hasText(i, side) {
			return i
		}
	}
	return -1
}

// pressableLine has view, the text of row r at index i in column side, take
// presses for OnLinePress. An empty half of a row takes none.
func (v *dv) pressableLine(cx *core.Scope, view *core.View, i int, r row, side int) {
	sd, line := r.pieceSide(side)
	if v.p.OnLinePress == nil || line < 0 {
		return
	}
	stop := v.lineStop(side)
	ref := &core.Ref{}
	stop.refs[i] = ref
	cx.Cleanup(func() {
		if stop.refs[i] == ref {
			delete(stop.refs, i)
		}
	})
	file, at := v.fileLine(sd, line)
	view.Ref = ref
	view.Role = core.RoleButton
	// The number tells lines of the same text apart, and names empty ones.
	view.Label = strings.TrimSpace(strconv.Itoa(v.number(sd, line)) + " " + strings.TrimSpace(v.lineText(sd == Old, line)))
	view.OnPress = func(ev core.PressEvent) {
		if v.selectable() && ev.Pointer != 0 && ev.Pointer != core.PointerTouch && (ev.Clicks > 1 || ev.Modifiers.Shift) {
			// The click selected a word or extended the selection, which
			// browsers still report as a press.
			return
		}
		stop.at.Set(Line{Side: sd, Line: line})
		v.p.OnLinePress(Line{File: file, Side: sd, Line: at})
	}
	view.Focusable = func() bool { return stop.row.Get() == i }
	view.OnFocus = func() { stop.at.Set(Line{Side: sd, Line: line}) }
	view.OnKeyDown = func(e core.KeyEvent) bool {
		if e.Modifiers != (core.Modifiers{}) {
			return false
		}
		switch e.Key {
		case "up":
			return v.focusLine(-1, side)
		case "down":
			return v.focusLine(1, side)
		}
		return false
	}
}

// focusLine moves the focus from column side's stop to the next line by
// steps of by, reporting whether there is one.
func (v *dv) focusLine(by, side int) bool {
	stop := v.lineStop(side)
	from := stop.row.GetUntracked()
	if from < 0 {
		return false
	}
	i := v.nextLine(from, by, side)
	if i < 0 {
		return false
	}
	sd, line := v.rows[i].pieceSide(side)
	stop.at.Set(Line{Side: sd, Line: line})
	focus := func() {
		if ref := stop.refs[i]; ref != nil {
			ref.Focus()
			ref.Reveal(core.RevealOptions{Vertical: core.ScrollAlignNearest})
		}
	}
	if stop.refs[i] != nil {
		focus()
		return true
	}
	// Past more empty halves than the rows made reach: it is made once
	// scrolled to.
	v.goTo(i, -1)
	v.cx.Post(focus)
	return true
}
