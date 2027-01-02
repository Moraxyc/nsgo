//go:build linux && !android

package linux

import (
	"unsafe"

	"github.com/nsgo-dev/nsgo/internal/driver"
)

// clipped reports whether what s's line limit leaves out is cut without an ellipsis. Pango lays such a text out whole: its first maxLines lines are the text, and drawing cuts the rest at the box.
func (s *textSource) clipped() bool {
	return s.maxLines > 0 && s.ellipsize == driver.EllipsizeClip
}

// clipsOneLine reports whether s is one clipped line, which runs on past its box unwrapped. Pango aligns lines only in a width it also wraps them at, so lineOffset aligns it.
func (s *textSource) clipsOneLine() bool { return s.maxLines == 1 && s.clipped() }

// ellipsizes reports whether Pango ends s with an ellipsis at its line limit.
func (s *textSource) ellipsizes() bool { return s.maxLines > 0 && !s.clipped() }

// nextLine moves iter from the nth line of s to the next, or reports that s shows none after it.
func (s *textSource) nextLine(iter uintptr, n int) bool {
	return !(s.clipped() && n >= s.maxLines) && pangoLayoutIterNextLine(iter) != 0
}

// clippedSize returns the size, in Pango units, of the lines a clipped text shows in the measuring layout. Like an ellipsized one, it is as wide as limit when its last line wraps on.
func (p *preparedText) clippedSize(limit int32) (w, h int32) {
	iter := pangoLayoutGetIter(p.layout)
	defer pangoLayoutIterFree(iter)
	for n := 1; ; n++ {
		var ink, logical pangoRectangle
		pangoLayoutIterGetLineExtents(iter, &ink, &logical)
		w, h = max(w, logical.Width), logical.Y+logical.Height
		if !p.nextLine(iter, n) {
			break
		}
	}
	if limit < 0 {
		return w, h
	}
	if pangoLayoutIterNextLine(iter) != 0 {
		from := int(*(*int32)(unsafe.Add(cPointer(pangoLayoutIterGetLine(iter)), 8)))
		if pangoContentEnd(p.text, 0, from) == from {
			w = limit
		}
	}
	return min(w, limit), h
}

// shownRange cuts the inline range x0 to x1 of a clipped text at its box.
func (l *textLayout) shownRange(x0, x1 driver.Points) (driver.Points, driver.Points) {
	if !l.clipped() {
		return x0, x1
	}
	limit := l.inlineLimit()
	x0 = min(max(x0, 0), limit)
	return x0, min(max(x1, x0), limit)
}
