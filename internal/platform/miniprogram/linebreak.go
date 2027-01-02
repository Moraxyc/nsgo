package miniprogram

import (
	"strings"
	"unicode/utf8"

	"github.com/nsgo-dev/nsgo/internal/driver"
)

// measureCharacters fills p.advances: each word is as wide as it measures whole, its characters sharing that as their own widths do.
func (p *prepared) measureCharacters() {
	text := p.t.Text
	p.advances = make([]driver.Points, len(text)+1)
	// word is text[from:to], in one style, without white space or attachments.
	word := func(from, to int) {
		if from >= to {
			return
		}
		st := &p.styles[p.styleAt(from)]
		var sum driver.Points
		for _, c := range driver.LineUnits(driver.LineBreakAnywhere, text[from:to]) {
			w := p.e.width(st, text[from+c[0]:from+c[1]])
			p.advances[from+c[0]] = w
			sum += w
		}
		if sum <= 0 {
			return
		}
		scale := p.e.width(st, text[from:to]) / sum
		for i := from; i < to; i++ {
			p.advances[i] *= scale
		}
	}
	from := 0
	for i, r := range text {
		if i > from && p.styleAt(i) != p.styleAt(from) {
			word(from, i)
			from = i
		}
		k, attached := p.attachmentAt[i]
		attached = attached && r == driver.AttachmentRune
		if !attached && !driver.BreakingSpace(r) {
			continue
		}
		word(from, i)
		from = i + utf8.RuneLen(r)
		if attached {
			p.advances[i] = p.t.Attachments[k].Size.Width
		} else if r != '\n' && r != '\r' {
			p.advances[i] = p.e.width(&p.styles[p.styleAt(i)], text[i:from])
		}
	}
	word(from, len(text))
}

// brokenLines breaks the text at maxWidth where its style says its lines may.
func (p *prepared) brokenLines(maxWidth driver.Points) []line {
	text, indent := p.t.Text, max(p.t.Style.Indent, 0)
	if !maxWidth.IsAuto() {
		maxWidth += 0.01
	}
	var out []line
	para := 0
	for _, w := range driver.WrapText(p.t.Style.LineBreak, text, p.advances[:len(text)], maxWidth, indent, 0, 0) {
		for para+1 < len(p.starts) && p.starts[para+1] <= w.Start {
			para++
		}
		ln := line{para: para, start: w.Start, end: w.End}
		if w.First {
			ln.lead = indent
		}
		if w.Hard {
			ln.end = w.Start + len(strings.TrimRight(text[w.Start:w.End], "\r\n\v\f\u0085\u2028\u2029"))
		}
		for i, r := range text[ln.start:ln.end] {
			at, n := ln.start+i, utf8.RuneLen(r)
			style, width := p.styleAt(at), p.advances[at]
			attachment, ok := p.attachmentAt[at]
			if !ok || r != driver.AttachmentRune {
				attachment = -1
			}
			if last := len(ln.segments) - 1; last >= 0 && attachment < 0 && ln.segments[last].attachment < 0 && ln.segments[last].style == style {
				ln.segments[last].end = at + n
				ln.segments[last].width += width
			} else {
				ln.segments = append(ln.segments, segment{start: at, end: at + n, style: style, width: width, attachment: attachment})
			}
			ln.width += width
			if at < w.Content {
				ln.trimmed = ln.width
			}
		}
		out = append(out, ln)
	}
	return out
}
