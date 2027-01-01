//go:build windows

package windows

import (
	"slices"
	"unsafe"

	"github.com/nsgo-dev/nsgo/internal/driver"
)

// DirectWrite wraps at every character (DWRITE_WORD_WRAPPING_CHARACTER),
// and has no value that breaks at white space alone, so breakLines has it
// wrap at characters and ends each line where driver.LineBreak did: the last
// space a line hangs takes trailing spacing wider than the layout, which
// hangs with it, so nothing after it fits. It gives a tab no spacing, so where
// the last is one, an inline object stands for the white space the line hangs
// and has the line end after it. The characters stay the text's.

// forcedBreak is where breakLines ended a line: the unit of the space it widened, and its width without, or the last of the tabs units an inline object stands for.
type forcedBreak struct {
	unit  uint32
	width float32
	tabs  uint32
}

// breaksLines reports whether the text chooses where its lines break.
func (pt *preparedText) breaksLines() bool {
	return pt.style.LineBreak != 0 && pt.maxLines != 1 && len(pt.units) > 0
}

// setMaxWidth has layout wrap at width, ending its lines where the text's style says.
func (pt *preparedText) setMaxWidth(layout *comObject, width float32) {
	if pt.breaksLines() {
		pt.breakLines(layout, width)
	}
	layout.callF(layoutSetMaxWidth, 1, f32(width))
}

func (pt *preparedText) breakLines(layout *comObject, width float32) {
	spacing := layout.query(&iidDWriteTextLayout1)
	if spacing == nil {
		return
	}
	defer spacing.release()
	var starts []uint32
	space := func(unit uint32, trailing float32) {
		var leading float32
		if indent := float32(pt.style.Indent); indent > 0 {
			if starts == nil {
				starts = paragraphStarts(pt.units)
			}
			if _, ok := slices.BinarySearch(starts, unit); ok {
				leading = indent
			}
		}
		if i, ok := slices.BinarySearch(pt.breakable, unit); ok && i < len(pt.breakableWidths) {
			trailing -= pt.breakableWidths[i]
		}
		spacing.callRange(layoutSetCharacterSpacing, 0b111, unit, 1, f32(leading), f32(float32(pt.runAt(unit).style.LetterSpacing)+trailing), f32(0))
	}
	for _, f := range pt.forced {
		if f.tabs > 0 {
			layout.callRange(layoutSetInlineObject, 0, f.unit+1-f.tabs, f.tabs, 0)
			continue
		}
		space(f.unit, 0)
	}
	pt.forced = nil
	if width >= unbounded {
		return
	}
	if pt.advances == nil {
		pt.measureCharacters(layout)
	}
	unit := 0
	for _, line := range driver.WrapText(pt.style.LineBreak, pt.text, pt.advances, driver.Points(width), pt.style.Indent, pt.tab, 0) {
		for unit < len(pt.units) && pt.offsets[unit] < line.End {
			unit++
		}
		if line.Hard || line.End == len(pt.text) || line.End == line.Start {
			continue
		}
		last := uint32(unit - 1)
		if _, ok := slices.BinarySearch(pt.breakable, last); !ok && line.Content == line.End {
			continue
		}
		f := forcedBreak{unit: last}
		if pt.units[last] == '\t' {
			for f.tabs = 1; f.tabs <= last && pt.offsets[last-f.tabs] >= line.Content; f.tabs++ {
				if _, added := slices.BinarySearch(pt.breakable, last-f.tabs); added {
					break // it holds the indent
				}
			}
			font := pt.runAt(last).style.Font
			m, size := metricsOf(font), float32(font.Size)
			o := newInline(inlineMetrics{height: (m.ascent + m.descent) * size, baseline: m.ascent * size})
			o.ends = true
			layout.callRange(layoutSetInlineObject, 0, last+1-f.tabs, f.tabs, o.ptr())
			inlineRelease(o)
			pt.forced = append(pt.forced, f)
			continue
		}
		if line.Content < line.End {
			f.width = float32(pt.advances[pt.offsets[last]])
		}
		pt.forced = append(pt.forced, f)
		space(last, width+1000)
	}
}

// measureCharacters reads how wide each character is, letter spacing included, from layout with no width limit.
func (pt *preparedText) measureCharacters(layout *comObject) {
	pt.advances = make([]driver.Points, len(pt.text))
	clusterStarts := make([]bool, len(pt.text))
	unit := 0
	for _, c := range pt.clusters(layout) {
		if unit >= len(pt.units) {
			break
		}
		at := pt.offsets[unit]
		pt.advances[at] += driver.Points(c.width)
		clusterStarts[at] = true
		unit += int(c.length)
	}
	if pt.style.Indent > 0 {
		// The indent is the first character's leading spacing.
		for _, start := range paragraphStarts(pt.units) {
			at := pt.offsets[start]
			pt.advances[at] = max(pt.advances[at]-pt.style.Indent, 0)
		}
	}
	driver.SpreadAdvances(pt.text, pt.advances, clusterStarts)
}

// layoutWidth is the width of the lines m measured. The spaces a line hangs count but where breakLines widened them.
func (pt *preparedText) layoutWidth(m textMetrics) float32 {
	if len(pt.forced) > 0 {
		return m.width
	}
	return m.widthWithTrailing
}

// endBefore returns where line b ends for what is measured or drawn along it: before its line break, and before the spaces it hangs when breakLines widened the last.
func endBefore(forced []forcedBreak, b lineBox) uint32 {
	end := b.end - b.newline
	if end > b.start {
		if _, ok := forcedAt(forced, end-1); ok {
			return end - b.trailing
		}
	}
	return end
}

func forcedAt(forced []forcedBreak, unit uint32) (forcedBreak, bool) {
	i, ok := slices.BinarySearchFunc(forced, unit, func(f forcedBreak, u uint32) int { return int(f.unit) - int(u) })
	if !ok {
		return forcedBreak{}, false
	}
	return forced[i], true
}

func (pt *preparedText) shownEnd(b lineBox) uint32 { return endBefore(pt.forced, b) }

func (l *textLayout) shownEnd(b lineBox) uint32 { return endBefore(l.forced, b) }

// unforce returns the left edge and width of the character m hit, without the spacing breakLines gave it.
func (l *textLayout) unforce(m hitTestMetrics) (left, width float32) {
	f, ok := forcedAt(l.forced, m.position)
	if !ok || f.tabs > 0 || m.width <= f.width {
		return m.left, m.width
	}
	if m.bidiLevel&1 != 0 {
		return m.left + m.width - f.width, f.width
	}
	return m.left, f.width
}

// clusters returns the clusters of layout with no width limit.
func (pt *preparedText) clusters(layout *comObject) []clusterMetrics {
	layout.callF(layoutSetMaxWidth, 1, f32(unbounded))
	clusters := make([]clusterMetrics, len(pt.units))
	var count uint32
	layout.call(layoutGetClusterMetrics, uintptr(unsafe.Pointer(&clusters[0])), uintptr(len(clusters)), uintptr(unsafe.Pointer(&count)))
	return clusters[:min(int(count), len(clusters))]
}

// collapseBreakable takes the width of the spaces encodeBreakable and openTabs added out of layout, with as much negative spacing, and gives those that open a paragraph its indent.
func (pt *preparedText) collapseBreakable(layout *comObject) {
	if len(pt.breakable) == 0 {
		return
	}
	spacing := layout.query(&iidDWriteTextLayout1)
	if spacing == nil {
		return
	}
	defer spacing.release()
	leading := make([]float32, len(pt.breakable))
	if indent := float32(pt.style.Indent); indent > 0 {
		for _, start := range paragraphStarts(pt.units) {
			if i, ok := slices.BinarySearch(pt.breakable, start); ok {
				leading[i] = indent
			}
		}
	}
	if pt.breakableWidths == nil {
		pt.breakableWidths = make([]float32, len(pt.breakable))
		unit := uint32(0)
		for _, c := range pt.clusters(layout) {
			if i, ok := slices.BinarySearch(pt.breakable, unit); ok {
				pt.breakableWidths[i] = c.width
			}
			unit += uint32(c.length)
		}
	}
	for i, unit := range pt.breakable {
		spacing.callRange(layoutSetCharacterSpacing, 0b111, unit, 1, f32(leading[i]), f32(float32(pt.runAt(unit).style.LetterSpacing)-pt.breakableWidths[i]), f32(0))
	}
}
