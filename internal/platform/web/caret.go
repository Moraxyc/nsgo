//go:build js && wasm

package web

import (
	"math"
	"strings"
	"syscall/js"
	"unicode/utf16"
	"unicode/utf8"

	"github.com/nsgo-dev/nsgo/internal/driver"
)

// The caret and pastes of text fields. The caret is found in a hidden
// copy of the field, with its font, box, wrapping and text.

// caretMoved reports where v's caret is, while its field has the focus.
func (s *surface) caretMoved(v *view) {
	el := v.inner
	if !v.events.Has(driver.EventCaretMove) || !el.Equal(s.doc.Get("activeElement")) || el.Get("selectionEnd").IsNull() {
		return
	}
	at := s.fieldCaret(v)
	fr, vr := el.Call("getBoundingClientRect"), v.el.Call("getBoundingClientRect")
	at.Origin.X += driver.Points(fr.Get("left").Float() - vr.Get("left").Float())
	at.Origin.Y += driver.Points(fr.Get("top").Float() - vr.Get("top").Float())
	s.send(v, driver.Event{Kind: driver.EventCaretMove, Point: at.Origin, Size: at.Size})
}

// revealInputCaret scrolls the field itself by only the caret's overflow.
// Measuring through the same mirror as OnCaretMove keeps wrapping, padding,
// font metrics and bidirectional text in agreement with caret reports.
func (s *surface) revealInputCaret(v *view) {
	el := v.inner
	if !el.Equal(s.doc.Get("activeElement")) || el.Get("selectionEnd").IsNull() {
		return
	}
	s.dropGlide(v) // the wheel's next frame would scroll the caret away again
	at := s.fieldCaret(v)
	if el.Get("localName").String() == "textarea" {
		// The caret is as tall as its glyphs. Its whole line is revealed, or the first line would rest short of the field's top.
		line := js.Global().Call("parseFloat", js.Global().Call("getComputedStyle", el).Get("lineHeight")).Float()
		if lead := driver.Points(line) - at.Size.Height; lead > 0 { // not for "normal", which is NaN
			at.Origin.Y -= lead / 2
			at.Size.Height += lead
		}
	}
	left, top := driver.Points(el.Get("clientLeft").Float()), driver.Points(el.Get("clientTop").Float())
	right, bottom := left+driver.Points(el.Get("clientWidth").Float()), top+driver.Points(el.Get("clientHeight").Float())
	dx, dy := driver.Points(0), driver.Points(0)
	if at.Origin.X < left {
		dx = at.Origin.X - left
	} else if end := at.Origin.X + at.Size.Width; end > right {
		dx = end - right
	}
	if at.Origin.Y < top {
		dy = at.Origin.Y - top
	} else if end := at.Origin.Y + at.Size.Height; end > bottom {
		dy = end - bottom
	}
	if dx != 0 {
		el.Set("scrollLeft", el.Get("scrollLeft").Float()+float64(dx))
	}
	if dy != 0 {
		el.Set("scrollTop", el.Get("scrollTop").Float()+float64(dy))
	}
}

// fieldCaret is the caret's box in the field's viewport, independent of its
// focus and event subscriptions.
func (s *surface) fieldCaret(v *view) driver.Bounds {
	el := v.inner
	cs := js.Global().Call("getComputedStyle", el)
	mirror := s.doc.Call("createElement", "div")
	style := map[string]string{"position": "absolute", "visibility": "hidden", "top": "0", "left": "0",
		"overflow": "hidden", "box-sizing": "border-box", "white-space": "pre", "overflow-wrap": "normal"}
	multiline := el.Get("localName").String() == "textarea"
	if multiline {
		style["white-space"], style["overflow-wrap"] = cs.Call("getPropertyValue", "white-space").String(), "break-word"
	}
	for _, p := range []string{"font-family", "font-size", "font-weight", "font-style", "font-stretch",
		"font-variant", "font-feature-settings", "font-variation-settings", "font-kerning", "letter-spacing", "line-height", "padding-top", "padding-right", "padding-bottom",
		"padding-left", "border-top-width", "border-right-width", "border-bottom-width", "border-left-width",
		"text-indent", "text-transform", "word-spacing", "word-break", "tab-size", "direction", "text-align"} {
		style[p] = cs.Call("getPropertyValue", p).String()
	}
	style["width"] = cs.Call("getPropertyValue", "width").String()
	setStyle(mirror, style)
	setAttr(mirror, "lang", v.input.lang)
	value := el.Get("value").String()
	end := el.Get("selectionEnd").Int()
	if el.Get("selectionDirection").String() == "backward" {
		end = el.Get("selectionStart").Int()
	}
	at := driver.UTF16Offset(value, end)
	before, after := value[:at], value[at:]
	if el.Get("type").String() == "password" {
		before, after = strings.Repeat("•", len([]rune(before))), strings.Repeat("•", len([]rune(after)))
	}
	next := 1
	if after == "" || after[0] == '\n' {
		// A character without width marks where the line ends, which changes nothing before it.
		after = "\u200b" + after
	} else {
		r, _ := utf8.DecodeRuneInString(after)
		next = utf16.RuneLen(r)
	}
	mirror.Set("textContent", before+after)
	s.host.Call("appendChild", mirror)
	defer mirror.Call("remove")
	box := mirror.Call("getBoundingClientRect")
	node, from := mirror.Get("firstChild"), driver.UTF16Len(before)
	rect := func(to int) js.Value {
		r := s.doc.Call("createRange")
		r.Call("setStart", node, from)
		r.Call("setEnd", node, to)
		return r.Call("getBoundingClientRect")
	}
	// The character after the caret says its line, also where the text wraps, and the empty range which side of it the caret is on.
	char, caret := rect(from+next), rect(from)
	left := char.Get("left").Float()
	if caret.Get("height").Float() > 0 && math.Abs(caret.Get("top").Float()-char.Get("top").Float()) < 1 {
		left = caret.Get("left").Float()
	} else if style["direction"] == "rtl" {
		left = char.Get("right").Float()
	}
	scale := 1.0
	if w := mirror.Get("offsetWidth").Float(); w > 0 && box.Get("width").Float() > 0 {
		scale = box.Get("width").Float() / w
	}
	x := (left-box.Get("left").Float())/scale - el.Get("scrollLeft").Float()
	y := (char.Get("top").Float()-box.Get("top").Float())/scale - el.Get("scrollTop").Float()
	h := char.Get("height").Float() / scale
	if !multiline {
		// The browser centers a single line in its field.
		y += (el.Get("offsetHeight").Float() - mirror.Get("offsetHeight").Float()) / 2
	}
	return driver.Bounds{Origin: driver.Point{X: driver.Points(x), Y: driver.Points(y)},
		Size: driver.Size{Width: 2, Height: driver.Points(h)}}
}

// pasted reports what the user pastes into v's field, and keeps its text
// out when the field only reports pastes. Files' bytes are read first, so
// a paste with files comes after the text it inserts.
func (s *surface) pasted(v *view, e js.Value) {
	c := v.input.config
	if c != nil && c.Readonly {
		return
	}
	if c != nil && c.PasteBehavior == driver.PasteReport {
		e.Call("preventDefault")
	}
	if !v.events.Has(driver.EventPaste) {
		return
	}
	data := e.Get("clipboardData")
	if !data.Truthy() {
		return
	}
	p := &driver.PasteEvent{Text: data.Call("getData", "text/plain").String(), HTML: data.Call("getData", "text/html").String()}
	files := data.Get("files")
	n := files.Get("length").Int()
	if n == 0 {
		s.send(v, driver.Event{Kind: driver.EventPaste, Data: p})
		return
	}
	p.Files = make([]driver.PastedFile, n)
	left := n
	for i := range n {
		f := files.Index(i)
		p.Files[i] = driver.PastedFile{Name: f.Get("name").String(), MIME: f.Get("type").String()}
		var then js.Func
		then = js.FuncOf(func(_ js.Value, args []js.Value) any {
			then.Release()
			b := js.Global().Get("Uint8Array").New(args[0])
			p.Files[i].Data = make([]byte, b.Get("length").Int())
			js.CopyBytesToGo(p.Files[i].Data, b)
			if left--; left == 0 {
				s.send(v, driver.Event{Kind: driver.EventPaste, Data: p})
			}
			return nil
		})
		f.Call("arrayBuffer").Call("then", then)
	}
}
