//go:build js && wasm

package web

import (
	"math"
	"strings"
	"syscall/js"
	"testing"

	"github.com/nsgo-dev/nsgo/internal/driver"
)

// TestInputCommandsRevealCaret covers #5940 without subscribing to caret
// events: command scrolling must work independently of OnCaretMove.
func TestInputCommandsRevealCaret(t *testing.T) {
	doc := js.Global().Get("document")
	if !doc.Truthy() {
		t.Skip("requires a browser DOM")
	}
	for _, focused := range []bool{false, true} {
		name := "unfocused"
		if focused {
			name = "focused"
		}
		t.Run(name, func(t *testing.T) {
			el := doc.Call("createElement", "textarea")
			setStyle(el, map[string]string{"width": "300px", "height": "60px", "font": "14px monospace",
				"line-height": "20px", "padding": "0", "border": "0", "box-sizing": "border-box"})
			doc.Get("body").Call("appendChild", el)
			defer el.Call("remove")
			el.Set("value", strings.Repeat("line\n", 60))
			s := &surface{doc: doc, host: doc.Get("body")}
			v := &view{el: el, inner: el, input: &webInput{}}
			v.input.fs.Config.Multiline = true
			if focused {
				el.Call("focus", map[string]any{"preventScroll": true})
			}
			el.Set("scrollTop", 0)
			checkScroll := func(command string) {
				t.Helper()
				got := el.Get("scrollTop").Float()
				if !focused {
					if got != 0 {
						t.Errorf("%s scrolled an unfocused input to %v", command, got)
					}
					return
				}
				if got <= 0 {
					t.Errorf("%s left the caret offscreen", command)
				}
				at := s.fieldCaret(v)
				if at.Origin.Y < -1 || float64(at.Origin.Y+at.Size.Height) > el.Get("clientHeight").Float()+1 {
					t.Errorf("%s left caret %v outside the viewport", command, at)
				}
			}
			s.selectInput(v, driver.TextRange{Start: 300, End: 300})
			checkScroll("SetSelection")
			before := el.Get("scrollTop").Float()
			s.selectInput(v, driver.TextRange{Start: 300, End: 300})
			if got := el.Get("scrollTop").Float(); math.Abs(got-before) > 1 {
				t.Errorf("selection already in view scrolled from %v to %v", before, got)
			}
			el.Set("scrollTop", 0)
			s.insertInput(v, "X")
			checkScroll("InsertText")
			if got := el.Get("value").String(); got != strings.Repeat("line\n", 60)+"X" {
				t.Errorf("InsertText left %q", got)
			}
			if got := el.Get("selectionEnd").Int(); got != 301 {
				t.Errorf("InsertText caret = %d, want 301", got)
			}
			el.Set("scrollTop", 0)
			v.input.fs.Config.Readonly = true
			s.insertInput(v, "ignored")
			if got := el.Get("scrollTop").Float(); got != 0 {
				t.Errorf("rejected InsertText scrolled to %v", got)
			}
			v.input.fs.Config.Readonly = false
			s.selectInput(v, driver.TextRange{Start: 0, End: 10000})
			checkScroll("SetSelection range")
			s.selectInput(v, driver.TextRange{})
			if got := el.Get("scrollTop").Float(); got != 0 {
				t.Errorf("SetSelection at start left scrollTop = %v", got)
			}
		})
	}
}
