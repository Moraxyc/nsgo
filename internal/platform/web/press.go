//go:build js && wasm

package web

import (
	"math"
	"slices"
	"syscall/js"
	"time"

	"github.com/nsgo-dev/nsgo/internal/driver"
)

// Presses: each pointer down on the host presses the nearest pressable view
// under it on its own, so two fingers press two buttons, and is followed
// wherever it goes until it comes up. The browser's click completes a press,
// as it alone opens links and carries assistive technology's; but Chrome
// sends none once the element that went down is gone, as when the app draws
// the pressed view anew, so then the press completes by itself.

// press is a pointer down on the host.
type press struct {
	pointer int
	view    *view    // the pressable view it landed in, if any
	hit     *view    // the pressable view or text field it landed in, if any
	target  js.Value // the element it landed on
	done    bool     // the pointer went up or the press was canceled
	cancel  bool     // the press was canceled or held as a long press
	up      bool     // the pointer went up, and its click may follow
	sent    bool     // completed without the browser's click
	x, y    float64  // where it came up, in the page's points
	timer   js.Value // the pending long press
	at      driver.Event
}

// pressing is what the surface follows presses with.
type pressing struct {
	downs     []*press // in the order they went down
	longPress js.Func  // takes the pointer's ID
	complete  js.Func  // completes the presses whose click was lost
	frame     js.Func  // looks for a press in an iframe
	// finger is whether the last pointer down on the page was a finger,
	// whose mouse events are the browser's imitation.
	finger bool
	// moving is whether the focus last moved by Tab or by the app, not by
	// a press.
	moving bool
	// held is whether the page's iframes let the pointer through.
	held bool
}

// heldCSS keeps the pointer with the page while it is down on the app: an
// iframe under it would take its moves and its release.
const heldCSS = `.nsgo-pointer-held iframe { pointer-events: none !important; }`

func (s *surface) listenPresses(ls *listeners) {
	pr := &s.pressing
	pr.longPress = js.FuncOf(func(_ js.Value, args []js.Value) any {
		if p := s.pressOf(args[0].Int()); p != nil {
			p.timer = js.Undefined()
			if p.view != nil && !p.done {
				p.cancel = true
				s.pressed(p, driver.EventLongPress)
			}
		}
		return nil
	})
	pr.complete = js.FuncOf(func(js.Value, []js.Value) any {
		s.completePresses()
		return nil
	})
	pr.frame = js.FuncOf(func(js.Value, []js.Value) any {
		s.pressedFrame()
		return nil
	})
	pageStyle(s.doc, "nsgo-pointer-held", heldCSS)
	g := js.Global()
	ls.add(s.doc, "pointerdown", true, func(e js.Value) {
		// The mouse's primary button is a finger too while it is a touch (mouseastouch.go).
		pr.finger = !hovers(e) || isMouseTouch(e) && e.Get("button").Int() == 0
		pr.moving = false
		s.streak.Press(driver.Point{X: driver.Points(e.Get("clientX").Float()), Y: driver.Points(e.Get("clientY").Float())}, pointerKindOf(e.Get("pointerType").String()), time.Now(), 0)
	})
	ls.add(s.doc, "keydown", true, func(e js.Value) { pr.moving = e.Get("key").String() == "Tab" })
	ls.on(s.host, "pointerdown", s.pointerDown)
	ls.on(g, "pointermove", s.pointerMove)
	ls.on(g, "pointerup", s.pointerUp)
	ls.on(g, "pointercancel", s.pointerUp)
	ls.on(s.host, "click", s.click)
	// Captured, as a view may keep a pointer's events from bubbling.
	ls.add(s.host, "pointerdown", true, func(e js.Value) {
		if hovers(e) {
			s.holdPointer(true)
		}
	})
	for _, name := range []string{"pointermove", "pointerup", "pointercancel"} {
		ls.add(g, name, true, func(e js.Value) {
			pr.moving = false
			if pr.held && hovers(e) && (name == "pointercancel" || e.Get("buttons").Int() == 0) {
				s.holdPointer(false)
			}
		})
	}
	// A press in an iframe is its page's: this one only loses the focus to it, which the browser has not moved yet.
	ls.on(g, "blur", func(js.Value) {
		if len(s.outside) > 0 && !pr.moving {
			g.Call("setTimeout", pr.frame, 0)
		}
	})
}

func (s *surface) closePresses() {
	pr := &s.pressing
	for _, p := range pr.downs {
		p.stopLongPress()
	}
	pr.downs = nil
	s.holdPointer(false)
	for _, fn := range []*js.Func{&pr.longPress, &pr.complete, &pr.frame} {
		if !fn.IsUndefined() {
			fn.Release()
			*fn = js.Func{}
		}
	}
}

// holdPointer keeps the pointer from the page's iframes, or lets them have it.
func (s *surface) holdPointer(on bool) {
	if s.pressing.held != on {
		s.pressing.held = on
		if s.doc.Truthy() {
			s.doc.Get("documentElement").Get("classList").Call("toggle", "nsgo-pointer-held", on)
		}
	}
}

// pressOf returns pointer id's press while it is down.
func (s *surface) pressOf(id int) *press {
	for _, p := range s.pressing.downs {
		if p.pointer == id && !p.up {
			return p
		}
	}
	return nil
}

// pressed sends kind about p, with where it began.
func (s *surface) pressed(p *press, kind driver.EventKind) {
	ev := p.at
	ev.Kind = kind
	s.send(p.view, ev)
}

func (p *press) stopLongPress() {
	if p.timer.Truthy() {
		js.Global().Call("clearTimeout", p.timer)
		p.timer = js.Undefined()
	}
}

// release tells p's view, once, that the pointer went up.
func (s *surface) release(p *press) {
	p.stopLongPress()
	if !p.done {
		p.done = true
		if p.view != nil {
			s.pressed(p, driver.EventPressUp)
		}
	}
}

// takePress cancels the press of pointer id: its view is told the
// pointer went up, and no press follows.
func (s *surface) takePress(id int) {
	if p := s.pressOf(id); p != nil {
		p.cancel = true
		s.release(p)
	}
}

func (s *surface) pointerDown(e js.Value) {
	defer s.perfWork(false)()
	id := e.Get("pointerId").Int()
	// A click still to come belongs to an earlier press; one whose release the browser never told of ends here.
	s.takePress(id)
	s.pressing.downs = slices.DeleteFunc(s.pressing.downs, func(p *press) bool { return p.up || p.pointer == id })
	el := e.Get("target")
	if s.documentLink(el) != nil && browserLinkClick(e) || e.Get("button").Int() != 0 {
		return
	}
	p := &press{pointer: id, target: el, hit: s.target(el), timer: js.Undefined()}
	s.pressing.downs = append(s.pressing.downs, p)
	v := p.hit
	if v == nil {
		return
	}
	if v.kind == driver.KindInput {
		// The field's padding focuses it, as an input's own would.
		if !el.Equal(v.inner) {
			e.Call("preventDefault")
			v.inner.Call("focus")
		}
		return
	}
	// Control-click is a Mac's secondary click, which the context menu takes.
	if apple && e.Get("ctrlKey").Bool() && s.opensContextMenu(el) {
		p.cancel, p.done = true, true
		return
	}
	p.view = v
	p.at = s.pointer(v, driver.EventPressDown, e)
	p.at.Pointer = pointerKindOf(e.Get("pointerType").String())
	p.at.Count = uint32(s.clicks.down(p.at.Page, v))
	// A long press on a text's span is the span's.
	p.at.Index = s.textIndex(v, e)
	s.pressed(p, driver.EventPressDown)
	if v.events.Has(driver.EventLongPress) {
		delay := longPressDelay
		if d := v.viewProps().DelayLongPress; d > 0 {
			delay = int(d.Milliseconds())
		}
		p.timer = js.Global().Call("setTimeout", s.pressing.longPress, delay, id)
	}
}

// opensContextMenu reports whether a view holding el listens for the context menu.
func (s *surface) opensContextMenu(el js.Value) bool {
	for ; el.Truthy() && !el.Equal(s.host); el = el.Get("parentElement") {
		if v := s.viewOf(el); v != nil && v.events.Has(driver.EventContextMenu) {
			return true
		}
	}
	return false
}

// holdsContextMenu reports whether a view in v listens for the context menu, as a list's rows may, whose menus a key opens while the list has the focus.
func (s *surface) holdsContextMenu(v *view) bool {
	for _, c := range v.children {
		if c.events.Has(driver.EventContextMenu) || s.holdsContextMenu(c) {
			return true
		}
	}
	return false
}

func (s *surface) pointerUp(e js.Value) {
	defer s.perfWork(false)()
	p := s.pressOf(e.Get("pointerId").Int())
	if p == nil {
		return
	}
	s.release(p)
	p.up = true
	if e.Get("type").String() == "pointercancel" {
		// No click follows.
		s.forgetPress(p)
		return
	}
	p.x, p.y = e.Get("clientX").Float(), e.Get("clientY").Float()
	if p.view != nil && !p.cancel {
		// After the click, which comes with the release.
		js.Global().Call("setTimeout", s.pressing.complete, 0)
	}
}

func (s *surface) forgetPress(p *press) {
	s.pressing.downs = slices.DeleteFunc(s.pressing.downs, func(q *press) bool { return q == p })
}

// completePresses completes the presses that came up where they went down and whose click the browser drops, as the element that went down is gone.
func (s *surface) completePresses() {
	for _, p := range s.pressing.downs {
		if !p.up || p.sent || p.cancel || p.view == nil || s.view(p.view.id) != p.view || p.target.Get("isConnected").Bool() {
			continue
		}
		el := s.doc.Call("elementFromPoint", p.x, p.y)
		if s.target(el) != p.view {
			continue
		}
		p.sent = true
		ev := p.at
		ev.Kind = driver.EventPress
		ev.Index = s.textIndexAt(p.view, el, p.x, p.y)
		s.send(p.view, ev)
	}
}

// pointerMove cancels a press, and its pending long press, once the pointer has moved beyond the same eight-point slop the headless and native gesture models use. Listening on the page keeps a drag that leaves the original element from pressing it when it comes back for pointerup/click.
func (s *surface) pointerMove(e js.Value) {
	defer s.perfWork(false)()
	if s.pointerLock.active != nil {
		return
	}
	p := s.pressOf(e.Get("pointerId").Int())
	if p == nil || p.done || p.cancel || p.view == nil {
		return
	}
	at := s.pointer(p.view, driver.EventPressDown, e).Page
	dx, dy := float64(at.X-p.at.Page.X), float64(at.Y-p.at.Page.Y)
	if math.Hypot(dx, dy) <= 8 {
		return
	}
	p.cancel = true
	s.release(p)
}

// clicked takes the press click e completes, or returns nil for a click
// without a pointer, as assistive technology's.
func (s *surface) clicked(e js.Value) *press {
	id := 0
	if v := e.Get("pointerId"); v.Type() == js.TypeNumber {
		id = v.Int()
	}
	if id < 0 || e.Get("detail").Int() == 0 {
		return nil
	}
	// The newest where the click names no pointer, as a browser's whose clicks are mouse events.
	var p *press
	for _, q := range s.pressing.downs {
		if q.up && (p == nil || p.pointer != id) {
			p = q
		}
	}
	if p != nil {
		s.forgetPress(p)
	}
	return p
}

// click completes a press. Clicks also come from assistive technology,
// without a pointer.
func (s *surface) click(e js.Value) {
	defer s.perfWork(false)()
	p := s.clicked(e)
	if link := s.documentLink(e.Get("target")); link != nil {
		if link.disabled {
			e.Call("preventDefault")
			return
		}
		if browserLinkClick(e) {
			return
		}
		e.Call("preventDefault")
	}
	if p != nil && p.sent {
		return
	}
	if s.canvasNodePress(e.Get("target")) {
		return
	}
	v := s.target(e.Get("target"))
	if v == nil || v.kind == driver.KindInput {
		return
	}
	// A pointer's click counts only on the view it went down in.
	if p != nil && (p.view != v || p.cancel) {
		return
	}
	ev := driver.Event{Kind: driver.EventPress}
	if p != nil {
		ev = p.at
		ev.Kind = driver.EventPress
	}
	ev.Index = s.textIndex(v, e)
	s.send(v, ev)
}

// pressedThrough reports whether mouse event e's press landed elsewhere than in v, the text field now under it, as when the press closed what covered v.
func (s *surface) pressedThrough(v *view) bool {
	n := len(s.pressing.downs)
	return v != nil && v.kind == driver.KindInput && n > 0 && s.pressing.downs[n-1].hit != v
}

// setOutside adds v to the views that report presses outside them, or
// takes it out.
func (s *surface) setOutside(v *view, on bool) {
	i := slices.Index(s.outside, v)
	switch {
	case on && i < 0:
		s.outside = append(s.outside, v)
	case !on && i >= 0:
		s.outside = slices.Delete(s.outside, i, i+1)
	}
}

// pressOutside reports a press on the page, the host's or the one around
// it, to each view it lands outside of, before anything handles the press.
func (s *surface) pressOutside(e js.Value) {
	s.pressOutsideAt(e.Get("target"), e.Get("clientX").Float(), e.Get("clientY").Float())
}

func (s *surface) pressOutsideAt(target js.Value, x, y float64) {
	// An alert, a menu or a scanner is over the app, as a window of its own.
	if len(s.outside) == 0 || s.root == nil || s.covered() || s.scanner != nil {
		return
	}
	r := s.host.Call("getBoundingClientRect")
	at := driver.Point{
		X: driver.Points(x - r.Get("left").Float() - s.host.Get("clientLeft").Float()),
		Y: driver.Points(y - r.Get("top").Float() - s.host.Get("clientTop").Float()),
	}
	// The engine handles the events after this returns, so the views
	// reporting cannot change meanwhile.
	for _, v := range s.outside {
		if v.el.Get("isConnected").Bool() && !v.el.Call("contains", target).Bool() {
			s.send(v, driver.Event{Kind: driver.EventPressOutside, Point: at})
		}
	}
}

// pressedFrame reports the press that gave an iframe the focus, at a point
// the iframe shows at, as its page alone knows where.
func (s *surface) pressedFrame() {
	el := s.doc.Get("activeElement")
	if !el.Truthy() || el.Get("tagName").String() != "IFRAME" {
		return
	}
	r := el.Call("getBoundingClientRect")
	const steps = 5
	for i := range steps * steps {
		// The middle first.
		i = (i + steps*steps/2) % (steps * steps)
		x := r.Get("left").Float() + r.Get("width").Float()*(float64(i%steps)+0.5)/steps
		y := r.Get("top").Float() + r.Get("height").Float()*(float64(i/steps)+0.5)/steps
		if s.doc.Call("elementFromPoint", x, y).Equal(el) {
			s.pressOutsideAt(el, x, y)
			return
		}
	}
}
