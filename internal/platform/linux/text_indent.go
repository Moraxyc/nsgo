//go:build linux && !android

package linux

import (
	"math"
	"unsafe"

	"github.com/nsgo-dev/nsgo/internal/driver"
)

// centersIndent reports whether s is centered text with an indent. Pango leaves the indent out of centered text, both where it breaks lines and where it puts them, so applyLayout has it lay such text out from its start edge, which breaks the lines in the room the indent leaves, and lineOffset centers each line.
func (s *textSource) centersIndent() bool {
	return s.style.Indent > 0 && s.style.Align == driver.TextAlignCenter
}

// placesLines reports whether lineOffset, not Pango, places the lines of s.
func (s *textSource) placesLines() bool {
	return s.centersIndent() ||
		s.clipsOneLine() && (s.style.RTL || s.style.Align == driver.TextAlignCenter || s.style.Align == driver.TextAlignEnd)
}

// lineOffset is how far right of where Pango has it the line at iter belongs, in Pango units, in a box width wide: 0 but in a text that placesLines. Everything that takes a position from such a layout adds it.
//
// A line is aligned in the room its indent leaves, as CSS, CoreText and DirectWrite do, so a centered paragraph's first line moves by half the indent away from the start edge. One wider than that room starts at the indent, however it is aligned.
func (s *textSource) lineOffset(iter uintptr, width driver.Points) int32 {
	if !s.placesLines() {
		return 0
	}
	var ink, logical pangoRectangle
	pangoLayoutIterGetLineExtents(iter, &ink, &logical)
	box := logical.Width
	if !width.IsAuto() {
		box = toPango(width)
	}
	var x int32
	if startsParagraph(s.text, int(*(*int32)(unsafe.Add(cPointer(pangoLayoutIterGetLine(iter)), 8)))) {
		x = max(s.indentUnits(), 0)
	}
	room := max(box-x-logical.Width, 0)
	switch s.style.Align {
	case driver.TextAlignCenter:
		x += room / 2
	case driver.TextAlignEnd:
		x += room
	}
	if s.style.RTL {
		x = box - logical.Width - x
	}
	return x - logical.X
}

// indentUnits is the indent in Pango units.
func (s *textSource) indentUnits() int32 {
	return int32(math.Round(float64(s.style.Indent) * pangoScale))
}

// lineOffsetAt is the lineOffset of the line at y in l's PangoLayout, in Pango units.
func (l *textLayout) lineOffsetAt(y int32) int32 {
	if !l.placesLines() {
		return 0
	}
	iter := pangoLayoutGetIter(l.layout)
	defer pangoLayoutIterFree(iter)
	for {
		var ink, logical pangoRectangle
		pangoLayoutIterGetLineExtents(iter, &ink, &logical)
		if y < logical.Y+logical.Height || pangoLayoutIterNextLine(iter) == 0 {
			return l.lineOffset(iter, l.inlineLimit())
		}
	}
}

// drawLines draws the lines of l's PangoLayout into cr, each moved by its lineOffset.
func (l *textLayout) drawLines(cr uintptr, x, y driver.Points) {
	iter := pangoLayoutGetIter(l.layout)
	defer pangoLayoutIterFree(iter)
	for {
		var ink, logical pangoRectangle
		pangoLayoutIterGetLineExtents(iter, &ink, &logical)
		left := fromPango(logical.X + l.lineOffset(iter, l.inlineLimit()))
		cairoMoveTo(cr, float64(x+left), float64(y+fromPango(pangoLayoutIterGetBaseline(iter))))
		pangoCairoShowLayoutLine(cr, pangoLayoutIterGetLine(iter))
		if pangoLayoutIterNextLine(iter) == 0 {
			return
		}
	}
}
