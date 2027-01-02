//go:build js && wasm && nsgotest

package web

import (
	"math"
	"strings"
	"syscall/js"
	"testing"
	"time"

	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/internal/driver"
)

// wheelPage is a page of 300 by 300 points that scrolls, node at 100 points down it and 1000 more below. scrolled reads how far it and the element field finds scrolled, once both are still.
type wheelPage struct {
	*probe
	page, field js.Value
}

func newWheelPage(t *testing.T, field string, node core.Node) *wheelPage {
	t.Helper()
	p := newProbe(t, func(p *probe, _ *core.Scope) core.Node {
		return stage(core.Scroll{TestID: "page", Style: core.Style{Width: core.Pt(300), Height: core.Pt(300)}, Children: []core.Node{
			core.View{Style: core.Style{Height: core.Pt(100)}},
			node,
			core.View{Style: core.Style{Height: core.Pt(1000)}},
		}})
	})
	w := &wheelPage{probe: p, page: p.s.viewOf(p.find("page")).el, field: p.mount.Call("querySelector", field)}
	if !w.field.Truthy() {
		t.Fatalf("no %s", field)
	}
	return w
}

func (w *wheelPage) offsets() [2]float64 {
	return [2]float64{w.page.Get("scrollTop").Float(), w.field.Get("scrollTop").Float()}
}

// scrolled waits until the page and the field rest and checks where.
func (w *wheelPage) scrolled(what string, page, field float64) {
	w.t.Helper()
	at := w.offsets()
	for still := 0; still < 6; {
		time.Sleep(50 * time.Millisecond)
		if now := w.offsets(); now != at {
			at, still = now, 0
		} else {
			still++
		}
	}
	if math.Abs(at[0]-page) > 1 || math.Abs(at[1]-field) > 1 {
		w.t.Errorf("%s: page %v, field %v, want %v and %v", what, at[0], at[1], page, field)
	}
}

// pause lets the last scroll's hold on its target end.
func pause() { time.Sleep((wheelRestGap + 100) * time.Millisecond) }

func notesInput() core.Input {
	return core.Input{TestID: "notes", Multiline: true, DefaultValue: strings.Repeat("a note\n", 100), Style: core.Style{Height: core.Pt(150)}}
}

// A mouse wheel's notch over a multiline input scrolls its text, and the page once the text is at its end and the scroll there is over (#7083).
func TestWheelScrollsMultilineInput(t *testing.T) {
	w := newWheelPage(t, "textarea", notesInput())
	w.op("wheel", 100, 170, "dy", 100)
	w.scrolled("a notch", 0, 100)
	w.op("wheel", 100, 170, "dy", 100)
	w.scrolled("another", 0, 200)
	end := w.field.Get("scrollHeight").Float() - w.field.Get("clientHeight").Float()
	w.field.Set("scrollTop", end-50)
	pause()
	w.op("wheel", 100, 170, "dy", 100)
	w.op("wheel", 100, 170, "dy", 100)
	w.scrolled("two notches through the end", 0, end)
	pause()
	w.op("wheel", 100, 170, "dy", 60)
	w.scrolled("a new scroll at the end", 60, end)
	pause()
	w.op("wheel", 100, 170, "dy", -100)
	w.scrolled("back up", 60, end-100)
	pause()
	w.op("wheel", 100, 170, "dy", 100, "modifiers", map[string]any{"Shift": true})
	w.scrolled("sideways", 60, end-100)
}

// The notches of one scroll stay on the page as they bring an input under the resting pointer, as in a browser, and a later scroll goes to the input.
func TestWheelKeepsThePageAsAnInputComesUnderIt(t *testing.T) {
	w := newWheelPage(t, "textarea", notesInput())
	for range 3 {
		w.op("wheel", 100, 90, "dy", 40)
		time.Sleep((wheelLockGap + 100) * time.Millisecond)
	}
	w.scrolled("three notches", 120, 0)
	pause()
	w.op("wheel", 100, 90, "dy", 40)
	w.scrolled("a later one", 120, 40)
}

// A pointer that moved from the page onto an input scrolls it without waiting for the resting pointer's longer gap.
func TestWheelFollowsAMovedPointer(t *testing.T) {
	w := newWheelPage(t, "textarea", notesInput())
	w.op("wheel", 100, 20, "dy", 40)
	time.Sleep((wheelLockGap + 50) * time.Millisecond)
	w.op("wheel", 100, 150, "dy", 40)
	w.scrolled("a notch after the move", 40, 40)
}

// A touchpad's scroll over an input stays the browser's.
func TestTouchpadScrollsMultilineInput(t *testing.T) {
	w := newWheelPage(t, "textarea", notesInput())
	w.op("scroll", 100, 170, "dy", 60)
	w.scrolled("a touchpad's scroll", 0, 60)
}

// Typing stops a glide under way, so the text stays where the browser scrolls it to show the caret.
func TestWheelGlideLeavesInputToTheCaret(t *testing.T) {
	w := newWheelPage(t, "textarea", notesInput())
	w.field.Call("focus")
	w.field.Call("setSelectionRange", 0, 0)
	w.field.Set("scrollTop", 0)
	w.op("wheel", 100, 170, "dy", 600)
	for deadline := time.Now().Add(5 * time.Second); w.field.Get("scrollTop").Float() < 60 && time.Now().Before(deadline); {
		time.Sleep(5 * time.Millisecond)
	}
	w.op("type", 0, 0, "text", "x")
	w.scrolled("typing at the start during a glide", 0, 0)
}

// So does the app moving the selection, which shows the caret as well.
func TestWheelGlideLeavesInputToTheAppsSelection(t *testing.T) {
	w := newWheelPage(t, "textarea", notesInput())
	w.field.Call("focus")
	w.field.Call("setSelectionRange", 0, 0)
	w.field.Set("scrollTop", 0)
	w.op("wheel", 100, 170, "dy", 600)
	for deadline := time.Now().Add(5 * time.Second); w.field.Get("scrollTop").Float() < 60 && time.Now().Before(deadline); {
		time.Sleep(5 * time.Millisecond)
	}
	w.s.selectInput(w.s.viewOf(w.field.Get("parentElement")), driver.TextRange{})
	if at := w.field.Get("scrollTop").Float(); at > 20 {
		t.Fatalf("the caret's line did not show: the text is at %v", at)
	}
	shown := w.field.Get("scrollTop").Float()
	w.scrolled("a selection at the start during a glide", 0, shown)
}

// OnWheel takes a notch before the input inside its view, which scrolls when it declines.
func TestOnWheelTakesNotchesBeforeInput(t *testing.T) {
	takes, heard := true, 0
	w := newWheelPage(t, "textarea", core.View{OnWheel: func(core.WheelEvent) bool { heard++; return takes }, Children: []core.Node{notesInput()}})
	w.op("wheel", 100, 170, "dy", 100)
	w.scrolled("taken", 0, 0)
	takes = false
	w.op("wheel", 100, 170, "dy", 100)
	w.scrolled("declined", 0, 100)
	if heard != 2 {
		t.Errorf("OnWheel heard %d notches, want 2", heard)
	}
}

// domComponent is a native view of the app's own elements.
type domComponent struct{ el js.Value }

func (c domComponent) View() any         { return c.el }
func (domComponent) SetProp(string, any) {}
func (domComponent) Command(string, any) {}
func (domComponent) Close()              {}

// A scrolling element of a native view takes a notch before the page, in a shadow root as well, and the page once it is at its end.
func TestWheelScrollsInsideNativeView(t *testing.T) {
	for _, shadow := range []bool{false, true} {
		doc := js.Global().Get("document")
		if !doc.Truthy() {
			t.Skip("requires the browser test host: run with nsgo test -target web")
		}
		el, box, tall := doc.Call("createElement", "div"), doc.Call("createElement", "div"), doc.Call("createElement", "div")
		box.Set("className", "list")
		setStyle(box, map[string]string{"overflow": "auto", "height": "150px"})
		setStyle(tall, map[string]string{"height": "250px"})
		box.Call("appendChild", tall)
		if shadow {
			el.Call("attachShadow", map[string]any{"mode": "open"}).Call("appendChild", box)
		} else {
			el.Call("appendChild", box)
		}
		probeComponents = driver.NativeComponents{"list": func(*driver.NativeContext) driver.NativeComponent { return domComponent{el} }}
		t.Cleanup(func() { probeComponents = nil })
		t.Run(map[bool]string{false: "element", true: "shadow root"}[shadow], func(t *testing.T) {
			w := newWheelPage(t, "[data-testid=list]", core.Native{TestID: "list", Component: "list", Style: core.Style{Height: core.Pt(150)}})
			w.field = box
			w.op("wheel", 100, 170, "dy", 60)
			w.scrolled("a notch", 0, 60)
			w.op("wheel", 100, 170, "dy", 60)
			w.scrolled("another", 0, 100)
			pause()
			w.op("wheel", 100, 170, "dy", 60)
			w.scrolled("a new scroll at the end", 60, 100)
		})
	}
}

// A sideways notch over a single-line input whose text overflows scrolls the view around it, as in a browser.
func TestSidewaysWheelPassesSingleLineInput(t *testing.T) {
	p := newProbe(t, func(*probe, *core.Scope) core.Node {
		return stage(core.Scroll{TestID: "row", Horizontal: true, Style: core.Style{Width: core.Pt(300), Height: core.Pt(100)}, Children: []core.Node{
			core.Input{TestID: "name", DefaultValue: strings.Repeat("a long name ", 40), Style: core.Style{Width: core.Pt(200), Height: core.Pt(40)}},
			core.View{Style: core.Style{Width: core.Pt(1000), Height: core.Pt(40)}},
		}})
	})
	row, field := p.s.viewOf(p.find("row")).el, p.mount.Call("querySelector", "input")
	p.op("wheel", 100, 20, "dy", 60, "modifiers", map[string]any{"Shift": true})
	time.Sleep(800 * time.Millisecond)
	if x, in := row.Get("scrollLeft").Float(), field.Get("scrollLeft").Float(); x != 60 || in != 0 {
		t.Errorf("row %v, input %v, want 60 and 0", x, in)
	}
}
