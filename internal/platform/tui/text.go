// Package tui draws NSGo's mount protocol into a terminal's cells. Layout
// remains in points: one cell is 8 by 16 points, independent of the font
// configured in the terminal. Components choose their own styles as on
// every other backend.
package tui

import (
	"math"
	"strings"
	"unicode"

	"github.com/clipperhouse/displaywidth"
	"github.com/clipperhouse/uax29/v2/graphemes"
	"github.com/nsgo-dev/nsgo/internal/driver"
)

const cellWidth, cellHeight driver.Points = 8, 16

type textEngine struct{}

type glyph struct {
	text                              string
	start, end, units, unitLen, width int
	x, y                              driver.Points
	style                             driver.TextStyle
	hidden                            bool
}

type preparedText struct {
	text   driver.AttributedText
	glyphs []glyph
}

type textLayout struct {
	driver.CaretLayout
	glyphs []glyph
	lines  []driver.TextLine
	size   driver.Size
}

func isControlRune(r rune) bool {
	return unicode.IsControl(r) || r == '\u2028' || r == '\u2029'
}

// safeText keeps application text from writing terminal control sequences.
// Control characters become spaces so they occupy blank cells rather than
// injecting terminal commands or drawing U+FFFD. Newlines and tabs in text
// content are handled by layout before rendering.
func safeText(s string) string {
	return strings.Map(func(r rune) rune {
		if isControlRune(r) {
			return ' '
		}
		return r
	}, s)
}

func (textEngine) Prepare(t *driver.AttributedText) driver.PreparedText {
	p := &preparedText{text: *t}
	p.text.Spans = append([]driver.TextSpan(nil), t.Spans...)
	it := graphemes.FromString(t.Text)
	units := 0
	for it.Next() {
		value := it.Value()
		unitLen := driver.UTF16Len(value)
		text := value
		if value == "\n" || value == "\r\n" {
			text = "\n"
		} else if value == "\t" {
			text = "\t"
		} else if strings.ContainsFunc(value, isControlRune) {
			text = " "
		}
		g := glyph{text: text, start: it.Start(), end: it.End(), units: units, unitLen: unitLen, style: t.Style}
		for _, span := range t.Spans {
			if g.start >= span.Start && g.start < span.End {
				g.style, g.hidden = span.Style, span.Hidden
				break
			}
		}
		g.width = max(displaywidth.String(g.text), 1)
		p.glyphs = append(p.glyphs, g)
		units += unitLen
	}
	return p
}

func (*preparedText) Release()                     {}
func (*textLayout) Retain()                        {}
func (*textLayout) Release()                       {}
func (l *textLayout) TextLines() []driver.TextLine { return append([]driver.TextLine(nil), l.lines...) }

func (p *preparedText) Measure(width driver.Points) driver.Size   { return p.layout(width).size }
func (p *preparedText) Layout(size driver.Size) driver.TextLayout { return p.layout(size.Width) }

func stripLineBreaks(t driver.AttributedText) (driver.AttributedText, bool) {
	if !strings.ContainsAny(t.Text, "\r\n") {
		return t, false
	}
	var out strings.Builder
	out.Grow(len(t.Text))
	byteMap := make([]int, len(t.Text)+1)
	for i := 0; i < len(t.Text); i++ {
		byteMap[i] = out.Len()
		if t.Text[i] == '\n' || t.Text[i] == '\r' {
			continue
		}
		out.WriteByte(t.Text[i])
	}
	byteMap[len(t.Text)] = out.Len()
	res := t
	res.Text = out.String()
	if len(t.Spans) > 0 {
		res.Spans = make([]driver.TextSpan, 0, len(t.Spans))
		for _, sp := range t.Spans {
			s := byteMap[min(max(sp.Start, 0), len(t.Text))]
			e := byteMap[min(max(sp.End, 0), len(t.Text))]
			if e > s {
				sp.Start, sp.End = s, e
				res.Spans = append(res.Spans, sp)
			}
		}
	}
	return res, true
}

func prependEllipsis(t driver.AttributedText) driver.AttributedText {
	const ellipsis = "…"
	res := t
	res.Text = ellipsis + t.Text
	if len(t.Spans) > 0 {
		res.Spans = make([]driver.TextSpan, len(t.Spans))
		for i, sp := range t.Spans {
			sp.Start += len(ellipsis)
			sp.End += len(ellipsis)
			res.Spans[i] = sp
		}
	}
	return res
}

func (l *textLayout) appendEmptyLineEllipsis(style driver.TextStyle) {
	if len(l.lines) == 0 || len(l.CaretLayout) == 0 {
		return
	}
	line := &l.lines[len(l.lines)-1]
	caret := &l.CaretLayout[len(l.CaretLayout)-1]
	ex, ey := line.Bounds.Origin.X, line.Bounds.Origin.Y
	l.glyphs = append(l.glyphs, glyph{
		text:  "…",
		start: line.Start,
		end:   line.Start,
		units: caret.Start,
		width: 1,
		x:     ex,
		y:     ey,
		style: style,
	})
	caret.Clusters = append(caret.Clusters, driver.CaretCluster{
		Start: caret.Start,
		End:   caret.Start,
		Left:  ex,
		Right: ex + cellWidth,
	})
	line.Bounds.Size.Width = cellWidth
	caret.Box.Size.Width = cellWidth
	l.size.Width = max(l.size.Width, cellWidth)
}

func (p *preparedText) layout(width driver.Points) *textLayout {
	l, truncated := p.lay(width)
	if !truncated || p.text.Ellipsize != driver.EllipsizeHead && p.text.Ellipsize != driver.EllipsizeMiddle {
		return l
	}
	// The cell engine cuts a head or middle as other engines without
	// their own do: the most characters whose cut still fits its line.
	fits := func(t *driver.AttributedText) bool {
		cut, truncated := (textEngine{}).Prepare(t).(*preparedText).lay(width)
		return !truncated && len(cut.lines) == 1
	}
	cutLine := func(t driver.AttributedText) (driver.AttributedText, bool) {
		rest, stripped := stripLineBreaks(t)
		if rest.Text == "" {
			return driver.AttributedText{}, false
		}
		rest.MaxLines = 1
		if p.text.Ellipsize == driver.EllipsizeHead && stripped {
			cand := prependEllipsis(rest)
			if fits(&cand) {
				return cand, true
			}
		}
		return rest.CutToFit(fits), true
	}
	if p.text.MaxLines <= 1 {
		cut, ok := cutLine(p.text)
		if !ok {
			l.appendEmptyLineEllipsis(p.text.Style)
			return l
		}
		l, _ = (textEngine{}).Prepare(&cut).(*preparedText).lay(width)
		return l
	}
	start := l.lines[p.text.MaxLines-1].Start
	cutRest, ok := cutLine(p.text.Slice(start, len(p.text.Text)))
	if !ok {
		l.appendEmptyLineEllipsis(p.text.Style)
		return l
	}
	out := p.text.Slice(0, start)
	if !strings.HasSuffix(out.Text, "\n") {
		out.Text += "\n"
	}
	shift := len(out.Text)
	out.Text += cutRest.Text
	for _, sp := range cutRest.Spans {
		sp.Start, sp.End = sp.Start+shift, sp.End+shift
		out.Spans = append(out.Spans, sp)
	}
	out.MaxLines, out.Ellipsize = p.text.MaxLines, driver.EllipsizeClip
	l, _ = (textEngine{}).Prepare(&out).(*preparedText).lay(width)
	return l
}

// lay lays the text out in cells, ending a tail it cuts with an ellipsis,
// and reports whether its line limit cut it.
func (p *preparedText) lay(width driver.Points) (*textLayout, bool) {
	l := &textLayout{}
	columns := math.MaxInt
	if !width.IsAuto() {
		columns = max(int(width/cellWidth), 1)
	}
	lineHeight := max(cellHeight, driver.Points(math.Ceil(float64(p.text.Style.LineHeight/cellHeight)))*cellHeight)
	indent := indentCells(p.text.Style.Indent)
	// lead is the cells the line starts in by, its paragraph's indent on
	// its first line; x counts them.
	lead := indent
	row, x, first, lastLineFirst, start, startUnits := 0, lead, 0, 0, 0, 0
	finish := func(end, endUnits int, paragraph bool) {
		lastLineFirst = first
		// The indent is on the leading side: the left of a left-to-right
		// line, past its text on the right of a right-to-left one.
		shift := driver.Points(lead) * cellWidth
		if p.text.Style.RTL {
			shift = 0
		}
		if order := visualOrder(p.text.Text, l.glyphs[first:], p.text.Style.RTL); order != nil {
			at := shift
			for _, i := range order {
				g := &l.glyphs[first+i]
				g.x = at
				at += driver.Points(g.width) * cellWidth
			}
		}
		left := driver.Points(0)
		lineWidth := driver.Points(x) * cellWidth
		if !width.IsAuto() {
			switch p.text.Style.Align {
			case driver.TextAlignCenter:
				left = max(0, (width-lineWidth)/2)
			case driver.TextAlignRight:
				left = max(0, width-lineWidth)
			case driver.TextAlignEnd:
				if !p.text.Style.RTL {
					left = max(0, width-lineWidth)
				}
			case driver.TextAlignStart:
				if p.text.Style.RTL {
					left = max(0, width-lineWidth)
				}
			}
		}
		box := driver.Bounds{Origin: driver.Point{X: left, Y: driver.Points(row) * lineHeight}, Size: driver.Size{Width: lineWidth, Height: lineHeight}}
		cl := driver.CaretLine{Start: startUnits, End: endUnits, Box: box}
		for i := first; i < len(l.glyphs); i++ {
			g := &l.glyphs[i]
			g.x += left
			cl.Clusters = append(cl.Clusters, driver.CaretCluster{Start: g.units, End: g.units + driver.UTF16Len(p.text.Text[g.start:g.end]), Left: g.x, Right: g.x + driver.Points(g.width)*cellWidth})
		}
		l.CaretLayout = append(l.CaretLayout, cl)
		l.lines = append(l.lines, driver.TextLine{Text: p.text.Text[start:end], Start: start, End: end, Bounds: box, Ascender: 12, Descender: 4, CapHeight: 12, XHeight: 8})
		l.size.Width = max(l.size.Width, lineWidth)
		l.size.Height += lineHeight
		row++
		lead = 0
		if paragraph {
			lead = indent
		}
		x = lead
		first = len(l.glyphs)
		start = end
		startUnits = endUnits
	}
	broken := p.brokenLines(width.IsAuto(), columns, indent)
	truncated := false
	for _, original := range p.glyphs {
		g := original
		if g.text == "\n" {
			finish(g.end, g.units+driver.UTF16Len(p.text.Text[g.start:g.end]), true)
			if p.text.MaxLines > 0 && row >= p.text.MaxLines {
				truncated = g.end < len(p.text.Text)
				break
			}
			continue
		}
		if g.text == "\t" {
			g.width = 4 - x%4
			g.text = strings.Repeat(" ", g.width)
		}
		wraps, hard := len(l.glyphs) > first && x+g.width > columns, false
		if broken != nil {
			for broken[0].End <= g.start && len(broken) > 1 {
				broken = broken[1:]
			}
			wraps, hard = broken[0].Start == g.start && start < g.start, broken[0].First
			if g.start >= broken[0].Content {
				// White space at a line's end hangs: what the line has no room for takes none.
				g.width = min(g.width, max(columns-x, 0))
				g.text = strings.Repeat(" ", g.width)
			}
		}
		if wraps {
			finish(g.start, g.units, hard)
			if p.text.MaxLines > 0 && row >= p.text.MaxLines {
				truncated = true
				break
			}
		}
		g.x, g.y = driver.Points(x-lead)*cellWidth, driver.Points(row)*lineHeight
		if !p.text.Style.RTL {
			g.x += driver.Points(lead) * cellWidth
		}
		l.glyphs = append(l.glyphs, g)
		x += g.width
	}
	if p.text.MaxLines == 0 || row < p.text.MaxLines {
		finish(len(p.text.Text), driver.UTF16Len(p.text.Text), false)
	} else if truncated && (p.text.Ellipsize == 0 || p.text.Ellipsize == driver.EllipsizeTail) && len(l.lines) > 0 {
		l.dropHung(lastLineFirst)
		if lastLineFirst == len(l.glyphs) {
			l.appendEmptyLineEllipsis(p.text.Style)
			return l, truncated
		}
		last := &l.glyphs[len(l.glyphs)-1]
		line := &l.lines[len(l.lines)-1]
		caret := &l.CaretLayout[len(l.CaretLayout)-1]
		if width.IsAuto() || last.x-line.Bounds.Origin.X+driver.Points(last.width+1)*cellWidth <= width {
			ellipsis := *last
			ellipsis.x += driver.Points(last.width) * cellWidth
			ellipsis.units += driver.UTF16Len(p.text.Text[last.start:last.end])
			ellipsis.start, ellipsis.end = last.end, last.end
			l.glyphs = append(l.glyphs, ellipsis)
			last = &l.glyphs[len(l.glyphs)-1]
			caret.Clusters = append(caret.Clusters, driver.CaretCluster{Start: last.units, End: last.units, Left: last.x, Right: last.x + cellWidth})
		}
		last.text, last.width, last.hidden = "…", 1, false
		line.Bounds.Size.Width = last.x - line.Bounds.Origin.X + cellWidth
		caret.Box.Size.Width = line.Bounds.Size.Width
		if len(caret.Clusters) > 0 {
			caret.Clusters[len(caret.Clusters)-1].Right = last.x + cellWidth
		}
		l.size.Width = 0
		for _, line := range l.lines {
			l.size.Width = max(l.size.Width, line.Bounds.Size.Width)
		}
	}
	return l, truncated
}

// brokenLines returns the lines a text that chooses where they break takes in columns, or nil when it breaks at any cell.
func (p *preparedText) brokenLines(whole bool, columns, indent int) []driver.WrappedLine {
	if p.text.Style.LineBreak == 0 || p.text.Text == "" {
		return nil
	}
	advances := make([]driver.Points, len(p.text.Text))
	for _, g := range p.glyphs {
		advances[g.start] = driver.Points(g.width)
	}
	limit := driver.Points(columns)
	if whole {
		limit = driver.Auto
	}
	return driver.WrapText(p.text.Style.LineBreak, p.text.Text, advances, limit, driver.Points(indent), 4, 0)
}

// dropHung drops from the last line, whose glyphs start at first, the white space it had no room for, so an ellipsis goes after what shows.
func (l *textLayout) dropHung(first int) {
	for len(l.glyphs) > first && l.glyphs[len(l.glyphs)-1].width == 0 {
		l.glyphs = l.glyphs[:len(l.glyphs)-1]
		caret := &l.CaretLayout[len(l.CaretLayout)-1]
		caret.Clusters = caret.Clusters[:len(caret.Clusters)-1]
	}
}

// indentCells is a paragraph's first-line indent in whole cells, at
// least one for any indent at all.
func indentCells(indent driver.Points) int {
	if indent <= 0 {
		return 0
	}
	return max(int(math.Round(float64(indent/cellWidth))), 1)
}

// indexAt returns the byte offset of the visible glyph covering p in the
// text's content coordinates, or -1 outside all glyphs.
func (l *textLayout) indexAt(p driver.Point) int {
	if l == nil {
		return -1
	}
	for _, line := range l.lines {
		if p.Y < line.Bounds.Origin.Y || p.Y >= line.Bounds.Origin.Y+line.Bounds.Size.Height {
			continue
		}
		for _, g := range l.glyphs {
			if g.hidden || g.y != line.Bounds.Origin.Y {
				continue
			}
			if p.X >= g.x && p.X < g.x+driver.Points(g.width)*cellWidth {
				return g.start
			}
		}
		return -1
	}
	return -1
}
