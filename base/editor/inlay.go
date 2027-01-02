package editor

import (
	"math"
	"slices"
	"sort"

	"github.com/nsgo-dev/nsgo/core"
)

// An inlay is a decoration's Inlay on its line: text that is not the
// document's, taking columns at a byte of the line. The editor lays its
// text out in columns of the font's 0, so an inlay takes the whole columns
// its width needs and the column arithmetic of carets, selections, presses
// and wrapping stays exact: a caret at its byte stands after the inlays
// before it and before those after it.
type inlay struct {
	at     int
	before bool
	cols   int
	deco   *Decoration
}

// inlayKey is what an inlay's measured width depends on.
type inlayKey struct {
	text, class string
	family      string
	size        core.Points
	weight      core.FontWeight
	italic      bool
}

// inlayFix is the width an inlay's view laid out at, when its classes
// made it other than measured: measured is the width they correct.
type inlayFix struct {
	measured, width float32
}

// inlaysIn is line's inlays in the order they show: by byte, those before
// their place first, each side in the decorations' order. An inlay inside
// a range a decoration hides or replaces does not show.
func (e *ed) inlaysIn(line int) []inlay {
	if !e.hasInlays {
		return nil
	}
	if in, ok := e.inlayCache[line]; ok {
		return in
	}
	r := e.st.r()
	if line < 0 || line >= r.lines() {
		return nil
	}
	l := r.line(line)
	var out []inlay
	var shapes []shape
	read := false
	for i := sort.Search(len(e.marks), func(i int) bool { return e.marks[i].from.line >= line }); i < len(e.marks) && e.marks[i].from.line == line; i++ {
		d := e.marks[i].deco
		if d == nil || d.Inlay == "" {
			continue
		}
		at := min(max(e.marks[i].from.col, 0), len(l))
		if !read {
			shapes, read = e.shapesIn(line), true
		}
		if inShape(shapes, at) {
			continue
		}
		out = append(out, inlay{at: at, before: d.InlaySide == InlayBefore, cols: e.inlayCols(line, d), deco: d})
	}
	sort.SliceStable(out, func(a, b int) bool {
		if out[a].at != out[b].at {
			return out[a].at < out[b].at
		}
		return out[a].before && !out[b].before
	})
	if e.inlayCache == nil {
		e.inlayCache = map[int][]inlay{}
	}
	e.inlayCache[line] = out
	return out
}

// inShape says byte at is strictly inside a shape.
func inShape(shapes []shape, at int) bool {
	for _, s := range shapes {
		if s.from < at && at < s.to {
			return true
		}
	}
	return false
}

// inlayStyle is d's inlay's style on line: the line's font under the
// Inlay part and d's Style.
func (e *ed) inlayStyle(line int, d *Decoration) core.Style {
	font := e.font
	if e.lineMetrics != nil {
		if lm, ok := e.lineMetrics[line]; ok {
			font = lm.font
		}
	}
	return merge(core.Style{FontFamily: font.Family, FontSize: font.Size}, e.styles().Inlay, d.Style)
}

// inlayClass is d's inlay's classes.
func (e *ed) inlayClass(d *Decoration) string { return joinClasses(e.p.Classes.Inlay, d.Class) }

// inlayCols is the columns d's inlay takes on line: its width, which its
// view corrects once laid out when its classes make it other than
// measured.
func (e *ed) inlayCols(line int, d *Decoration) int {
	w := e.inlayWidth(line, d)
	cw := e.lineCharW(line)
	return max(int(math.Ceil(float64(w/cw-0.01))), 1)
}

// inlayWidth is the width d's inlay takes on line, its margins included.
func (e *ed) inlayWidth(line int, d *Decoration) float32 {
	key, measured := e.measureInlay(line, d)
	if fix, ok := e.inlayFixes[key]; ok && fix.measured == measured {
		return fix.width
	}
	return measured
}

// measureInlay is d's inlay's width on line, its text measured in its
// style's font, with its padding, borders and margins.
func (e *ed) measureInlay(line int, d *Decoration) (inlayKey, float32) {
	st := e.inlayStyle(line, d)
	font := core.Font{Family: st.FontFamily, Size: st.FontSize, Weight: st.FontWeight, Italic: st.FontStyle == core.FontStyleItalic}
	key := inlayKey{text: d.Inlay, class: e.inlayClass(d), family: font.Family, size: font.Size, weight: font.Weight, italic: font.Italic}
	tk := key
	tk.class = ""
	w, ok := e.inlayText[tk]
	if !ok {
		w = e.cx.MeasureText(d.Inlay, scaledFont(font, e.metrics.scale)).Width
		if e.inlayText == nil || len(e.inlayText) >= 4096 {
			e.inlayText = map[inlayKey]float32{}
		}
		e.inlayText[tk] = w
	}
	borders := 2 * st.BorderWidth
	if st.Borders != (core.Edges{}) {
		borders = st.Borders.Left + st.Borders.Right
	}
	return key, w + float32(st.Padding.Left+st.Padding.Right+borders+st.Margin.Left+st.Margin.Right)
}

// inlayLaidOut corrects d's inlay's width on line to the width its view
// laid out at, its margins added, when that takes other columns than
// measured.
func (e *ed) inlayLaidOut(line int, d *Decoration, width float32) {
	key, measured := e.measureInlay(line, d)
	st := e.inlayStyle(line, d)
	width += float32(st.Margin.Left + st.Margin.Right)
	cw := e.lineCharW(line)
	cols := func(w float32) int { return max(int(math.Ceil(float64(w/cw-0.01))), 1) }
	if cols(width) == cols(e.inlayWidth(line, d)) {
		return
	}
	if e.inlayFixes == nil {
		e.inlayFixes = map[inlayKey]inlayFix{}
	}
	e.inlayFixes[key] = inlayFix{measured: measured, width: width}
	e.inlaysChanged()
}

// inlayMark is an inlay of the app's: its place, side and look, what
// decides whether new decorations change the text's layout.
type inlayMark struct {
	at          pos
	text, class string
	before      bool
}

// inlayMarks is the marks' inlays.
func (e *ed) inlayMarks() []inlayMark {
	var out []inlayMark
	for i := range e.marks {
		if d := e.marks[i].deco; d != nil && d.Inlay != "" {
			out = append(out, inlayMark{e.marks[i].from, d.Inlay, d.Class, d.InlaySide == InlayBefore})
		}
	}
	return out
}

// inlaysChanged lays the text out again after inlays, or what they
// measure in, changed: soft wrap breaks rows at their columns, and the
// widest line takes them.
func (e *ed) inlaysChanged() {
	e.inlayCache = nil
	e.syncLayout(e.softWrap())
	e.measure()
	e.measureInlays()
	e.textRev.Update(inc)
}

// measureInlays widens the widest line to the lines with inlays, which
// measure skips past measureAll lines.
func (e *ed) measureInlays() {
	if !e.hasInlays || e.st.r().lines() <= measureAll {
		return
	}
	last := -1
	for i := range e.marks {
		m := &e.marks[i]
		if m.deco == nil || m.deco.Inlay == "" || m.from.line == last {
			continue
		}
		last = m.from.line
		cw := e.lineCharW(last)
		cols, px := lineMeasure(e.st.line(last), e.st.tab, cw, e.lineWideW(last))
		in := e.inlaySum(last)
		cols += in
		px += float32(in) * cw
		e.widest = max(e.widest, cols)
		e.widestPx = max(e.widestPx, px)
	}
}

// inlaySum is the columns line's inlays take.
func (e *ed) inlaySum(line int) int {
	n := 0
	for _, in := range e.inlaysIn(line) {
		n += in.cols
	}
	return n
}

// lineCols is the columns line takes: its text's and its inlays'.
func (e *ed) lineCols(line int) int {
	l := e.st.line(line)
	return colAt(l, len(l), e.st.tab) + e.inlaySum(line)
}

// dropDeletedInlays removes the inlays whose place an edit deleted: the
// text on both sides of it went in one change.
func (e *ed) dropDeletedInlays(changes []change) {
	if !e.hasInlays {
		return
	}
	e.marks = slices.DeleteFunc(e.marks, func(m mark) bool {
		if m.deco == nil || m.deco.Inlay == "" {
			return false
		}
		p := m.from
		for _, c := range changes {
			if c.from.less(p) && p.less(c.oldEnd) {
				return true
			}
			p = c.mapPos(p, m.deco.InlaySide == InlayBefore)
		}
		return false
	})
}

// ownsEnd says row shows the inlays at its end: it is its line's last.
func (e *ed) ownsEnd(row int) bool {
	n := e.st.disp.count()
	if row+1 >= n {
		return true
	}
	r := e.st.r()
	d, next := e.st.disp.row(row, r), e.st.disp.row(row+1, r)
	return next.block != nil || next.line != d.line
}

// inlayBox is an inlay drawn in its columns on a row.
type inlayBox struct {
	deco      *Decoration
	gen       uint64
	row, line int
	x, w      float32
}

// inlayList is the inlays of the rows made, in order.
func (e *ed) inlayList() []inlayBox {
	e.textRev.Get()
	e.marksRev.Get()
	e.geoRev.Get()
	e.imeRev.Get()
	if !e.hasInlays {
		return nil
	}
	s, end := e.windowRows()
	r := e.st.r()
	var out []inlayBox
	for row := s; row < end; row++ {
		d := e.st.disp.row(row, r)
		if d.block != nil || !e.st.disp.visibleLine(d.line) {
			continue
		}
		in := e.inlaysIn(d.line)
		if len(in) == 0 {
			continue
		}
		l := r.line(d.line)
		rowEnd := min(d.end, len(l))
		start := min(max(d.start, 0), rowEnd)
		shapes := e.shapesIn(d.line)
		cw := e.lineCharW(d.line)
		rc := e.rowCompOn(row, d, l)
		ascii := rowIsRenderedASCIIComp(l, start, rowEnd, shapes, rc)
		base := colOfComp(l, shapes, in, rc, 0, e.st.tab, start, edgeStart)
		owns := e.ownsEnd(row)
		at, col := -1, 0
		passedComp := false
		var curX float32
		for _, x := range in {
			if x.at < start || x.at > rowEnd || x.at == rowEnd && !owns {
				continue
			}
			w := float32(x.cols) * cw
			if ascii {
				if x.at != at {
					at, col = x.at, colOfComp(l, shapes, in, rc, 0, e.st.tab, x.at, edgeStart)
					passedComp = false
				}
				if rc.text != "" && x.at == rc.at && !x.before && !passedComp {
					cCols, _, _ := compPrefixMetrics(rc.text, col, e.st.tab, 0, 0, math.MaxInt)
					col += cCols
					passedComp = true
				}
				out = append(out, inlayBox{deco: x.deco, gen: e.marksGen, row: row, line: d.line, x: pad + float32(col-base)*cw, w: w})
				col += x.cols
				continue
			}
			if x.at != at {
				at = x.at
				passedComp = false
				curX = e.rowXAt(row, d, l, shapes, in, x.at, edgeStart)
			}
			if rc.text != "" && x.at == rc.at && !x.before && !passedComp {
				curX = e.compOffsetX(row, d, l, shapes, in, rc, utf16Len(rc.text))
				passedComp = true
			}
			out = append(out, inlayBox{deco: x.deco, gen: e.marksGen, row: row, line: d.line, x: curX, w: w})
			curX += w
		}
	}
	return out
}

// inlayLayer draws the rows' inlays over their columns, each centered in
// them; a press there falls through to the text, which places the caret
// at the inlay's place.
func (e *ed) inlayLayer() core.Node {
	list := core.NewMemoFunc(e.cx, e.inlayList, slices.Equal[[]inlayBox])
	item := func(i int) (inlayBox, bool) {
		all := list.Get()
		if i >= len(all) {
			return inlayBox{}, false
		}
		return all[i], true
	}
	return core.Each(func() []int {
		out := make([]int, len(list.Get()))
		for i := range out {
			out[i] = i
		}
		return out
	}, func(i int) int { return i }, func(cx *core.Scope, i func() int, _ func() int) core.Node {
		return core.View{
			PointerEvents: core.PointerEventsNone,
			StyleFunc: func() core.Style {
				b, ok := item(i())
				if !ok {
					return core.Style{Display: core.DisplayNone}
				}
				return merge(at(b.x, e.rowTop(b.row), b.w, e.rowHeight(b.row)),
					core.Style{Direction: core.Row, AlignItems: core.AlignCenter, JustifyContent: core.JustifyCenter})
			},
			Children: []core.Node{core.Text{
				ImportantForAccessibility: core.ImportantNo,
				MaxLines:                  1,
				ContentFunc: func() string {
					b, _ := item(i())
					if b.deco == nil {
						return ""
					}
					return b.deco.Inlay
				},
				ClassFunc: func() string {
					b, _ := item(i())
					if b.deco == nil {
						return ""
					}
					return e.inlayClass(b.deco)
				},
				StyleFunc: func() core.Style {
					b, _ := item(i())
					if b.deco == nil {
						return core.Style{}
					}
					return merge(core.Style{FlexShrink: core.NoShrink, WhiteSpace: core.WhiteSpaceNoWrap}, e.inlayStyle(b.line, b.deco))
				},
				OnLayout: func(bounds core.Bounds) {
					var b inlayBox
					cx.Untrack(func() { b, _ = item(i()) })
					if b.deco != nil && bounds.Size.Width > 0 {
						e.inlayLaidOut(b.line, b.deco, float32(bounds.Size.Width))
					}
				},
			}},
		}
	})
}
