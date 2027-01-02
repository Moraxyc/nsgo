//go:build darwin

package apple

import (
	"math"
	"slices"
	"strings"

	"github.com/nsgo-dev/nsgo/internal/driver"
)

// CoreText's line break modes break at characters or at words, neither as
// driver.LineBreak says, so a text that chooses where its lines break has
// its lines typeset one by one from the ranges driver.WrapText gives, then
// stacked as a frame stacks them.

// breaksLines reports whether p's lines are its own rather than a frame's.
func (p *prepared) breaksLines() bool {
	return p.style.LineBreak != 0 && p.maxLines != 1 && p.utf16Len > 0
}

// setLines are a text's lines set in a width: a tall frame's, or own, those p made.
type setLines struct {
	frame, arr uintptr
	own        []uintptr
	x          []float64 // where own start
	n          int
}

// setIn sets p in a frame width wide, or in lines of its own no wider than limit.
func (p *prepared) setIn(width, limit float64) *setLines {
	if p.breaksLines() {
		return p.ownLines(limit)
	}
	frame := p.frame(CGSize{Width: width, Height: tall})
	arr := ctFrameGetLines(frame)
	return &setLines{frame: frame, arr: arr, n: cfArrayGetCount(arr)}
}

func (s *setLines) release() {
	Release(s.frame)
	for _, line := range s.own {
		Release(line)
	}
}

func (s *setLines) at(i int) uintptr {
	if s.frame == 0 {
		return s.own[i]
	}
	return cfArrayGetValueAtIndex(s.arr, i)
}

// stack is stackFrameLines of the first n lines, in a tall frame.
func (s *setLines) stack(n int, strut strutSpec) (origins []CGPoint, metrics []lineMetrics, height, width float64) {
	if s.frame != 0 {
		origins, metrics, _, height, width = stackFrameLines(s.frame, s.arr, n, tall, strut)
		return origins, metrics, height, width
	}
	origins, metrics = make([]CGPoint, n), make([]lineMetrics, n)
	y := 0.0
	for i, line := range s.own[:n] {
		var w float64
		metrics[i], w = ownMetrics(line, strut)
		width = max(width, w-ctLineTrailingWhitespace(line))
		if i > 0 {
			// A frame rounds the descent and the leading apart.
			m := metrics[i-1]
			if !m.clamped {
				y += math.Round(m.descent) + math.Round(m.leading)
			} else {
				y += m.belowStep()
			}
		}
		y += metrics[i].aboveStep()
		origins[i] = CGPoint{X: s.x[i], Y: y}
	}
	return origins, metrics, framedHeight(y + metrics[n-1].descent), width
}

// ownMetrics is lineMetricsFor for a line no frame set, which its paragraph's line height has not changed yet.
func ownMetrics(line uintptr, s strutSpec) (lineMetrics, float64) {
	m, width, _ := lineMetricsFor(line, s)
	if s.minLineHeight == 0 && s.maxLineHeight == 0 {
		return m, width
	}
	a, d, l, ok := rawLineBounds(line)
	if !ok {
		return m, width
	}
	a, d, clamped := applyLineHeight(max(a, s.ascent), max(d, s.descent), s.minLineHeight, s.maxLineHeight)
	return lineMetrics{ascent: a, descent: d, leading: max(l, s.leading), clamped: clamped}, width
}

// ownLines breaks p into lines no wider than width where its style says.
func (p *prepared) ownLines(width float64) *setLines {
	if p.advances == nil {
		p.measureCharacters()
	}
	flush := flushOf(p.style)
	broken := driver.WrapText(p.style.LineBreak, p.text, p.advances, driver.Points(width), p.style.Indent, p.tab, 0)
	out := &setLines{own: make([]uintptr, 0, len(broken)), x: make([]float64, 0, len(broken))}
	for i, b := range broken {
		r := p.laidRange(b)
		if r.Length == 0 {
			continue // a frame has no line after the last break either
		}
		room, lead := width, 0.0
		if p.style.Indent > 0 && p.startsParagraph(r.Location) {
			lead = float64(p.style.Indent)
			room = max(room-lead, 0)
		}
		line := ctTypesetterCreateLine(p.ts, r.Location, r.Length, lead)
		var x float64
		if p.style.Align == driver.TextAlignJustify && !b.Hard && i+1 < len(broken) {
			if justified := ctLineCreateJustified(line, 1, room); justified != 0 {
				Release(line)
				line = justified
			}
		}
		if width < unbounded {
			x = ctLinePenOffsetForFlush(line, flush, room)
		}
		if !p.style.RTL {
			x += lead
		}
		out.own, out.x = append(out.own, line), append(out.x, x)
	}
	out.n = len(out.own)
	return out
}

// laidRange is where line b is in the string CoreText lays out: the pad of an empty line belongs to it, not to the line before.
func (p *prepared) laidRange(b driver.WrappedLine) cfRange {
	at := func(i int) int {
		n := p.toUTF16[i]
		if n > 0 && i < len(p.text) {
			if _, ok := slices.BinarySearch(p.pads, n-1); ok {
				n--
			}
		}
		return n
	}
	start := at(b.Start)
	return cfRange{Location: start, Length: at(b.End) - start}
}

// measureCharacters makes p's typesetter and reads how wide each character is, with every paragraph on one line.
func (p *prepared) measureCharacters() {
	p.ensureOffsets()
	if framesetterTakesUnbounded(p.utf16Len) {
		p.ts = ctTypesetterCreateWithOptions(p.str, unboundedTypesetterOptions)
	}
	if p.ts == 0 {
		p.ts = ctTypesetterCreate(p.str)
	}
	p.advances = make([]driver.Points, len(p.text))
	starts := make([]bool, len(p.text))
	for _, b := range driver.WrapText(p.style.LineBreak, p.text, nil, driver.Auto, 0, 0, 0) {
		r := p.laidRange(b)
		if r.Length == 0 {
			continue
		}
		line := ctTypesetterCreateLine(p.ts, r.Location, r.Length, 0)
		for _, c := range lineClusters(line, ctLineGetStringRange(line), 0, 0) {
			if at := p.toUTF8[c.Start]; at < len(p.text) && c.Right > c.Left {
				p.advances[at] += c.Right - c.Left
				starts[at] = true
			}
		}
		Release(line)
	}
	driver.SpreadAdvances(p.text, p.advances, starts)
	if strings.IndexByte(p.text, '\t') >= 0 {
		p.tab = driver.Points(tabInterval(attrsKey{st: driver.TextStyleKeyOf(p.style), paragraph: true, tabs: true}, p.style))
	}
}
