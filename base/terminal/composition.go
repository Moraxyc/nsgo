package terminal

import (
	"cmp"
	"unicode/utf16"
	"unicode/utf8"

	"github.com/nsgo-dev/nsgo/core"
)

// drawClauses draws what an input method composes at x, y in a cell ch
// tall, styled clause by clause as the input method says: its line under
// each (a dotted one under what is still typed, a thick one under the
// clause converted, as Windows' input methods ask), and its colors over
// those of the cursor, color.
func drawClauses(d *core.Drawing, text string, clauses []core.CompositionClause, x, y, ch, base float32, font core.Font, color core.Color) {
	for _, c := range clauses {
		from, to := utf16Byte(text, c.Range.Start), utf16Byte(text, c.Range.End)
		if from >= to {
			continue
		}
		x0 := x + d.MeasureText(text[:from], font)
		x1 := x + d.MeasureText(text[:to], font)
		if c.Background != 0 {
			d.SetFillColor(c.Background).FillRect(x0, y, x1-x0, ch)
		}
		d.SetFillColor(cmp.Or(c.Color, color)).FillText(text[from:to], x0, y+base, font)
		width := float32(1)
		if c.Thick {
			width = 2
		}
		d.SetFillColor(cmp.Or(c.LineColor, c.Color, color))
		for _, seg := range c.Underline.Segments(x0, x1, width) {
			d.FillRect(seg[0], y+ch-width+seg[2], seg[1]-seg[0], width)
		}
	}
}

// composeCaret is where c's caret or selection is in its text: at the end
// when the input method does not say.
func composeCaret(c core.Composition) core.TextRange {
	if c.HasSelection {
		return c.Selection
	}
	n := 0
	for _, r := range c.Text {
		n += max(utf16.RuneLen(r), 1)
	}
	return core.TextRange{Start: n, End: n}
}

// utf16Byte returns the byte offset in s of its UTF-16 unit units,
// clamped to s.
func utf16Byte(s string, units int) int {
	n := 0
	for i, r := range s {
		if n >= units {
			return i
		}
		if r == utf8.RuneError {
			n++
			continue
		}
		n += utf16.RuneLen(r)
	}
	return len(s)
}
