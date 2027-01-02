//go:build linux && !android

package linux

import (
	"strings"
	"unicode/utf8"
	"unsafe"

	"github.com/nsgo-dev/nsgo/internal/driver"
)

// pangoAnalysisIsEllipsis is PANGO_ANALYSIS_FLAG_IS_ELLIPSIS.
const pangoAnalysisIsEllipsis = 1 << 1

// alignRuns puts the runs of l on their line's baseline, moved only by the BaselineShift of their style in s, or by none when s is nil.
//
// With HarfBuzz 4 or later, Pango aligns a line's runs on the baseline of its first run's script instead: ideographic for Han, kana and Hangul, hanging for Devanagari. Fonts put that at different heights from the Roman one, so the same letters would stand higher or lower by the line's first character.
//
// A layout Pango lays out again, for a new text, width or context, needs its runs aligned again.
//
// Before 1.50 Pango keeps every run on its line's baseline, and its glyph items end before yOffset.
func alignRuns(l uintptr, s *textSource) {
	if pangoLayoutIterGetRunBaseline == nil || (s != nil && s.style.WritingMode.IsVertical()) {
		return
	}
	want := func(gi *pangoGlyphItem) int32 {
		if s == nil {
			return 0
		}
		if gi.item.analysis.flags&pangoAnalysisIsEllipsis != 0 {
			return toPango(s.style.BaselineShift)
		}
		return toPango(s.styleAt(int(gi.item.offset)).BaselineShift)
	}
	for gi := range lineRuns(pangoLayoutGetLinesReadonly(l)) {
		if gi.yOffset == want(gi) {
			continue
		}
		// Asking for lines to write to has Pango drop the extents it cached for them.
		for gi := range lineRuns(pangoLayoutGetLines(l)) {
			gi.yOffset = want(gi)
		}
		return
	}
}

// lineRuns ranges over the runs of lines, a GSList of PangoLayoutLines whose runs field, a GSList of PangoGlyphItems, follows their layout, start index and length.
func lineRuns(lines uintptr) func(yield func(*pangoGlyphItem) bool) {
	next := func(node uintptr) uintptr { return *(*uintptr)(unsafe.Add(cPointer(node), 8)) }
	return func(yield func(*pangoGlyphItem) bool) {
		for ; lines != 0; lines = next(lines) {
			line := *(*uintptr)(cPointer(lines))
			for run := *(*uintptr)(unsafe.Add(cPointer(line), 16)); run != 0; run = next(run) {
				gi := *(**pangoGlyphItem)(cPointer(run))
				if gi != nil && gi.item != nil && !yield(gi) {
					return
				}
			}
		}
	}
}

// runRise is the rise that brings a run Pango moved off its line's baseline back to it, over the run's bytes and characters.
type runRise struct {
	start, end           int
	startChar, charCount int32
	rise                 int32
}

// runRises returns the rises alignRuns would undo in text wrapped at width in an input's style, for the editors and placeholders whose layouts are GTK's own.
func (w *window) runRises(in *driver.InputConfig, text string, width driver.Points) []runRise {
	// Every script before Devanagari has the Roman baseline.
	if pangoLayoutIterGetRunBaseline == nil || !strings.ContainsFunc(text, func(r rune) bool { return r >= 0x900 }) {
		return nil
	}
	s := textSource{text: text, style: in.Style, ui: uiFontFamily()}
	l := newLayout(w.measureContext(s.style.RTL), &s, width)
	defer gObjectUnref(l)
	pangoLayoutSetWrap(l, pangoWrapWordChar)
	var out []runRise
	for gi := range lineRuns(pangoLayoutGetLinesReadonly(l)) {
		rise := toPango(s.style.BaselineShift) - gi.yOffset
		if rise == 0 {
			continue
		}
		item := gi.item
		// Before Pango 1.54 only byte offsets are available.
		at := int32(-1)
		if pangoItemGetCharOffset != nil {
			at = pangoItemGetCharOffset(item)
		}
		if at < 0 {
			at = int32(utf8.RuneCountInString(text[:item.offset]))
		}
		out = append(out, runRise{int(item.offset), int(item.offset + item.length), at, item.numChars, rise})
	}
	return out
}
