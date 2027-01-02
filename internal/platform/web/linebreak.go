//go:build js && wasm

package web

import (
	"fmt"
	"slices"
	"syscall/js"
	"unicode/utf16"

	"github.com/nsgo-dev/nsgo/internal/driver"
)

// CSS has no value for either line break an app may ask for: it breaks
// after a hyphen, and word-break: break-all neither before punctuation nor
// between all characters alike in every browser. So the text's element
// breaks nowhere (white-space: pre) but where breakAt says a line ends,
// where a span that may wrap holds the white space the line hangs and a
// <wbr>. The text the DOM holds is the app's own, for a copy, a selection
// and a screen reader.

// plain reports whether the text is its element's one text node.
func (r *richText) plain() bool {
	return len(r.spans) == 0 && len(r.attachments) == 0 && len(r.hangs) == 0
}

// appendLines appends the text from byte start to end to el, with the line breaks in it: those after its first byte, up to its end.
func (r *richText) appendLines(doc, el js.Value, start, end int) {
	i, _ := slices.BinarySearchFunc(r.hangs, start+1, func(h [2]int, at int) int { return h[1] - at })
	for ; i < len(r.hangs); i++ {
		h := r.hangs[i]
		if h[0] >= end && h[1] > end {
			break
		}
		from, to := max(h[0], start), min(h[1], end)
		if from > start {
			el.Call("append", r.text[start:from])
		}
		appendBreak(doc, el, r.text[from:to], h[1] <= end)
		start = to
	}
	if start < end {
		el.Call("append", r.text[start:end])
	}
}

// appendBreak appends the white space a line hangs, and with ends where the line ends.
func appendBreak(doc, el js.Value, space string, ends bool) {
	sp := doc.Call("createElement", "span")
	sp.Get("style").Set("whiteSpace", "pre-wrap")
	if space != "" {
		sp.Call("append", space)
	}
	if ends {
		sp.Call("appendChild", doc.Call("createElement", "wbr"))
	}
	el.Call("appendChild", sp)
}

// breaksAt reports whether a line ends at byte at.
func (r *richText) breaksAt(at int) bool {
	_, ok := slices.BinarySearchFunc(r.hangs, at, func(h [2]int, at int) int { return h[1] - at })
	return ok
}

// breakAt breaks the lines of a text that asks where at width.
func (p *preparedText) breakAt(width driver.Points) {
	if p.lineBreak == 0 {
		return
	}
	var hangs [][2]int
	if !width.IsAuto() {
		if p.advances == nil {
			p.measureCharacters()
		}
		// The page lays out in 1/64 of a point.
		lines := driver.WrapText(p.lineBreak, p.text, p.advances, width+1.0/32, p.indent, p.tab, p.leastTab)
		for _, l := range lines[:len(lines)-1] {
			if !l.Hard {
				hangs = append(hangs, [2]int{l.Content, l.End})
			}
		}
	}
	if !slices.Equal(hangs, p.hangs) {
		p.hangs = hangs
		p.Release() // hold fills the element again
	}
}

// measureCharacters reads how wide each character is, with every paragraph on one line of the measuring element.
func (p *preparedText) measureCharacters() {
	if p.hangs != nil {
		p.hangs = nil
		p.Release()
	}
	m := p.hold()
	p.s.measureCSS.set1("max-width", "none")
	p.s.measureCSS.set1("max-height", "none")
	if p.vertical {
		p.s.measureCSS.set1("height", "max-content")
	} else {
		p.s.measureCSS.set1("height", "auto")
	}
	p.advances = make([]driver.Points, len(p.text))
	r := p.s.doc.Call("createRange")
	at := 0 // the byte offset of the node walked
	tabbed := false
	dim := "width"
	if p.vertical {
		dim = "height"
	}
	var walk func(n js.Value)
	walk = func(n js.Value) {
		switch n.Get("nodeType").Int() {
		case 3: // text
			s := n.Get("data").String()
			i, u := 0, 0
			width := func(from, to int) driver.Points {
				r.Call("setStart", n, from)
				r.Call("setEnd", n, to)
				return driver.Points(r.Call("getBoundingClientRect").Get(dim).Float())
			}
			// Each box is rounded out to 1/64 of a point, so a run's
			// characters add up to more than the run: share its width.
			run, runUnits := 0, 0
			var sum driver.Points
			endRun := func() {
				if sum > 0 {
					scale := width(runUnits, u) / sum
					for k := at + run; k < at+i; k++ {
						p.advances[k] *= scale
					}
				}
				sum = 0
			}
			for _, end := range driver.ClusterEnds(s) {
				units := 0
				for _, c := range s[i:end] {
					units += utf16.RuneLen(c)
				}
				switch s[i] {
				case '\n', '\r', '\t':
					tabbed = tabbed || s[i] == '\t'
					endRun()
					run, runUnits = end, u+units
				default:
					w := width(u, u+units)
					p.advances[at+i] = w
					sum += w
				}
				i, u = end, u+units
			}
			endRun()
			at += len(s)
		case 1: // element
			if n.Call("hasAttribute", "data-attachment").Bool() {
				p.advances[at] = driver.Points(n.Call("getBoundingClientRect").Get("width").Float())
				at += len(string(driver.AttachmentRune))
				return
			}
			for c := n.Get("firstChild"); !c.IsNull(); c = c.Get("nextSibling") {
				walk(c)
			}
		}
	}
	walk(m)
	if !tabbed {
		return
	}
	// A tab stop is as far in as a lone tab reaches.
	tab := p.s.doc.Call("createElement", "div")
	tab.Set("textContent", "\t")
	setStyle(tab, map[string]string{"display": "inline-block", "text-indent": "0"})
	m.Call("appendChild", tab)
	p.tab = driver.Points(tab.Call("getBoundingClientRect").Get("width").Float())
	if p.para.tab == p.tab {
		p.leastTab = p.para.leastTab
		tab.Call("remove")
		return
	}
	// A tab that would be very narrow goes on to the next stop: narrower than half a zero by CSS, than half an untracked space in Chrome (which is default tab-size: 8 divided by 16, even when tab-size is a length).
	setStyle(tab, map[string]string{"width": "0.5ch"})
	zero := driver.Points(tab.Call("getBoundingClientRect").Get("width").Float())
	setStyle(tab, map[string]string{"width": "auto", "tab-size": "8"})
	defaultTab := driver.Points(tab.Call("getBoundingClientRect").Get("width").Float())
	setStyle(tab, map[string]string{"tab-size": ""})
	p.leastTab = 0
	for _, least := range []driver.Points{zero, defaultTab / 16, p.tab / 16} {
		setStyle(tab, map[string]string{"text-indent": fmt.Sprintf("%gpx", p.tab-least*0.95)})
		if driver.Points(tab.Call("getBoundingClientRect").Get("width").Float()) > p.tab*1.5 {
			p.leastTab = least
			break
		}
	}
	p.para.tab, p.para.leastTab = p.tab, p.leastTab
	tab.Call("remove")
}
