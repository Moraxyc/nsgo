//go:build linux && !android

package linux

import (
	"unsafe"

	"github.com/nsgo-dev/nsgo/internal/driver"
)

// breaksLines reports whether NSGo, not Pango, chooses where the lines of s end. Pango's attributes can forbid breaks but not break beside a letter where its rules do not, nor inside a word that only alone is wider than the line, so addLineBreaks forbids every break but the ones driver.LineBreak chose.
func (s *textSource) breaksLines() bool {
	return s.style.LineBreak != 0 && s.maxLines != 1 && s.text != ""
}

// addLineBreaks keeps l, which wraps between any characters, from breaking inside the lines s takes at width. The attributes hold for that width alone.
func (s *textSource) addLineBreaks(l, attrs uintptr, width driver.Points) {
	limit := s.pangoWidth(width)
	if !s.breaksLines() || limit < 0 {
		return
	}
	if s.advances == nil {
		s.advances, s.tab = lineAdvances(l, s), fromPango(tabStop(l, s))
	}
	for _, line := range driver.WrapText(s.style.LineBreak, s.text, s.advances, fromPango(limit), fromPango(s.indentUnits()), s.tab, 0) {
		if line.Start < line.Content {
			attr := pangoAttrAllowBreaksNew(0)
			setAttributeRange(attr, uint32(line.Start), uint32(line.End))
			pangoAttrListInsert(attrs, attr)
		}
	}
}

// lineAdvances returns how wide each character of s is, by the byte it starts at, with every paragraph on one line of l's context. Letter spacing counts on both sides of each, as when Pango breaks lines.
func lineAdvances(l uintptr, s *textSource) []driver.Points {
	whole := pangoLayoutNew(pangoLayoutGetContext(l))
	defer gObjectUnref(whole)
	attrs := textAttributes(s.text, s)
	pangoLayoutSetAttributes(whole, attrs)
	pangoAttrListUnref(attrs)
	pangoLayoutSetTextStr(whole, s.text)
	pangoLayoutSetAutoDir(whole, false)
	advances, starts := make([]driver.Points, len(s.text)), make([]bool, len(s.text))
	for gi := range lineRuns(pangoLayoutGetLinesReadonly(whole)) {
		if gi.glyphs == nil || gi.glyphs.numGlyphs <= 0 {
			continue
		}
		glyphs := unsafe.Slice(gi.glyphs.glyphs, gi.glyphs.numGlyphs)
		for i, c := range unsafe.Slice(gi.glyphs.logClusters, gi.glyphs.numGlyphs) {
			if at := int(gi.item.offset + c); at >= 0 && at < len(s.text) {
				advances[at] += fromPango(glyphs[i].geometry.width)
				starts[at] = true
			}
		}
	}
	// Pango leaves out the spacing at each line's ends.
	for i := range s.text {
		if startsParagraph(s.text, i) {
			before, _ := letterSpace(s.styleAt(i).LetterSpacing)
			advances[i] += fromPango(before)
		}
		if i+1 == len(s.text) || s.text[i+1] == '\n' {
			_, after := letterSpace(s.styleAt(i).LetterSpacing)
			advances[i] += fromPango(after)
		}
	}
	driver.SpreadAdvances(s.text, advances, starts)
	return advances
}
