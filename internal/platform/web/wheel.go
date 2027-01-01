//go:build js && wasm

package web

import (
	"math"
	"syscall/js"

	"github.com/nsgo-dev/nsgo/internal/driver"
)

// Wheels scroll as NSH's do (nsh.js's wheel): the page moves a scroll view
// by the event's delta itself, rather than leaving it to the browser, whose
// step differs with the display's scale (a wheel step moved the DataTable
// twice as far as NSH's at 2x). A scroll goes to the innermost scroll view
// along its axis that can move that way (a vertical wheel scrolls a
// horizontal view when no vertical one can) and stays on it until events
// stop, as Chromium's does: for wheelRestGap while the pointer rests, so
// what a scroll brings under it does not take the scroll over, and for
// wheelLockGap once it moved on. Notches glide.
//
// A multiline input takes a scroll its text can move by as a scroll view
// does, gliding alike, and a scrolling element of an app's native view as
// well, which the browser scrolls, as it is the app's own.
//
// Touchpads depart from NSH's: a scroll that starts small along the view's
// axis is left to the browser, whose scrolling has the system's inertia and
// bounces where the platform has them and runs off the main thread, which
// events the page moves by cannot match. A scroll no view can take goes to
// the browser too, which bounces at the edges only there. It decides as the scroll starts, since browsers let a page
// cancel a scroll's events only from its first. Views that snap are left to
// the browser's CSS snapping.

const (
	wheelLockGap = 200 // ms between the events of one scroll
	wheelRestGap = 500 // the same while the pointer rests
	wheelRest    = 30  // points a resting pointer may stray
	glideSettle  = 200 // ms without input before a glide's scroll ends
	wheelNotch   = 40  // points a notch moves at least; a touchpad starts below it
)

// wheelLock is what a wheel scroll goes to, and when and where its last
// event came.
type wheelLock struct {
	scroller
	t    float64
	x, y float64
	// browser is set when the browser scrolls it (a touchpad's).
	browser bool
}

// holds reports whether an event at t and (x, y) belongs to l's scroll.
func (l *wheelLock) holds(t, x, y float64) bool {
	gap := float64(wheelLockGap)
	if math.Hypot(x-l.x, y-l.y) <= wheelRest {
		gap = wheelRestGap
	}
	return t-l.t <= gap
}

// scroller is an element a wheel can scroll: a scroll view's, a multiline
// input's or, foreign, one of the app's own in native view v.
type scroller struct {
	v          *view
	el         js.Value
	horizontal bool
	foreign    bool
}

// glide moves a scroll view to where the wheel sends it a part of the way
// each frame.
type glide struct {
	el    js.Value
	to    [2]float64 // scrollLeft and scrollTop it goes to
	at    [2]float64 // where it is, unrounded
	last  float64
	frame js.Value // the animation frame requested, or undefined
	timer js.Value // the settle timeout, or undefined
	step  js.Func
	end   js.Func
}

// wheelScroll scrolls the view under a wheel or touchpad event; Ctrl's
// are pinches (wheelZoom).
func (s *surface) wheelScroll(e js.Value) {
	defer s.perfWork(false)()
	if e.Get("defaultPrevented").Bool() {
		return
	}
	unit := 1.0
	switch e.Get("deltaMode").Int() {
	case 1: // lines
		unit = 40
	case 2: // pages
		unit = float64(s.size().Height)
	}
	dx, dy := e.Get("deltaX").Float()*unit, e.Get("deltaY").Float()*unit
	if s.wheelTaken(e, dx, dy) {
		return
	}
	if e.Get("ctrlKey").Bool() {
		return
	}
	if e.Get("shiftKey").Bool() && dx == 0 {
		dx, dy = dy, 0
	}
	t, x, y := now(), e.Get("clientX").Float(), e.Get("clientY").Float()
	g := &s.gestures
	lock := g.scroll
	if lock == nil || !lock.holds(t, x, y) || s.view(lock.v.id) != lock.v || !lock.el.Get("isConnected").Bool() {
		g.scroll = nil
		to, ok := s.wheelTarget(e, dx, dy)
		if !ok || to.v.snaps() {
			return // the page around, or the browser's snapping
		}
		lock = &wheelLock{scroller: to, browser: to.foreign || *to.v.gliding() == nil && to.startsTouchpad(e, dx, dy)}
		g.scroll = lock
	}
	lock.t, lock.x, lock.y = t, x, y
	if lock.browser {
		return
	}
	e.Call("preventDefault")
	if lock.horizontal {
		if dx == 0 {
			dx = dy
		}
		dy = 0
	} else {
		dx = 0
	}
	d := dx + dy
	s.glide(lock.scroller, dx, dy, e.Get("deltaMode").Int() != 0 || math.Abs(d) >= wheelNotch)
}

// startsTouchpad reports whether a scroll of (dx, dy) starting on sc is a
// touchpad's the browser can do: small, in pixels and along sc's axis. Mice
// that send small deltas, as macOS's do, are the system's to scroll too.
func (sc scroller) startsTouchpad(e js.Value, dx, dy float64) bool {
	return e.Get("deltaMode").Int() == 0 && max(math.Abs(dx), math.Abs(dy)) < wheelNotch &&
		sc.horizontal == (math.Abs(dx) > math.Abs(dy))
}

// wheelTarget is the scroller under event e that a scroll of (dx, dy)
// moves, and whether there is one.
func (s *surface) wheelTarget(e js.Value, dx, dy float64) (scroller, bool) {
	horizontal := math.Abs(dx) > math.Abs(dy)
	d := dy
	if horizontal {
		d = dx
	}
	var chain []scroller
	var plain []js.Value // elements inside the next view that are no views
	path := e.Call("composedPath")
	for i := range path.Length() {
		el := path.Index(i)
		if el.Equal(s.host) {
			break
		}
		v := s.viewOf(el)
		if v == nil {
			plain = append(plain, el)
			continue
		}
		switch {
		case v.component != nil:
			for _, el := range plain {
				if scrollsItself(el, horizontal) {
					chain = append(chain, scroller{v: v, el: el, horizontal: horizontal, foreign: true})
				}
			}
		case v.kind == driver.KindInput && v.editsLines():
			chain = append(chain, scroller{v: v, el: v.inner})
		case v.kind == driver.KindScroll && !v.sc.config.Behavior.NoScroll:
			chain = append(chain, scroller{v: v, el: v.el, horizontal: v.sc.config.Horizontal})
		}
		plain = plain[:0]
	}
	for _, sc := range chain {
		if sc.horizontal == horizontal && sc.canScroll(d) {
			return sc, true
		}
	}
	if !horizontal {
		for _, sc := range chain {
			if sc.horizontal && sc.canScroll(dy) {
				return sc, true
			}
		}
	}
	return scroller{}, false
}

// editsLines reports whether input v shows a text of several lines the user scrolls, not the hidden one an editor types through.
func (v *view) editsLines() bool {
	return v.inner.Get("localName").String() == "textarea" && !inputShowsNothing(v.input.config) && v.inner.Get("value").String() != ""
}

// scrollsItself reports whether el, an element of the app's own, lets the user scroll it along the axis.
func scrollsItself(el js.Value, horizontal bool) bool {
	if el.Get("nodeType").Int() != 1 { // a shadow root
		return false
	}
	prop := "overflowY"
	if horizontal {
		prop = "overflowX"
	}
	switch js.Global().Call("getComputedStyle", el).Get(prop).String() {
	case "auto", "scroll":
		return true
	}
	return false
}

// canScroll reports whether sc can move by d along its axis.
func (sc scroller) canScroll(d float64) bool {
	pos, size, seen := "scrollTop", "scrollHeight", "clientHeight"
	if sc.horizontal {
		pos, size, seen = "scrollLeft", "scrollWidth", "clientWidth"
	}
	at := sc.el.Get(pos).Float()
	end := sc.el.Get(size).Float() - sc.el.Get(seen).Float()
	return d < 0 && at > 0.5 || d > 0 && at < end-0.5
}

// snaps reports whether v is a scroll view that stops at snap points.
func (v *view) snaps() bool { return v.sc != nil && len(v.sc.markers) > 0 }

// gliding is where v, a scroll view or an input, keeps its glide.
func (v *view) gliding() **glide {
	if v.input != nil {
		return &v.input.glide
	}
	return &v.sc.glide
}

// glide moves to by (dx, dy), gliding there when smooth or while it already
// glides, and ends its scroll once no more input comes for glideSettle.
func (s *surface) glide(to scroller, dx, dy float64, smooth bool) {
	v, el := to.v, to.el
	a := *v.gliding()
	if a == nil {
		a = &glide{el: el, to: [2]float64{el.Get("scrollLeft").Float(), el.Get("scrollTop").Float()}}
		*v.gliding() = a
		if v.sc != nil {
			v.sc.driven++
		}
		a.step = js.FuncOf(func(_ js.Value, args []js.Value) any {
			s.glideFrame(v, a, args[0].Float())
			return nil
		})
		a.end = js.FuncOf(func(js.Value, []js.Value) any {
			a.timer = js.Undefined()
			s.settleGlide(v, a)
			return nil
		})
	}
	a.to[0] = min(max(a.to[0]+dx, 0), el.Get("scrollWidth").Float()-el.Get("clientWidth").Float())
	a.to[1] = min(max(a.to[1]+dy, 0), el.Get("scrollHeight").Float()-el.Get("clientHeight").Float())
	switch {
	case a.frame.Truthy():
	case !smooth:
		el.Set("scrollLeft", a.to[0])
		el.Set("scrollTop", a.to[1])
	default:
		a.last = now()
		// Where the glide is: browsers round the offsets they are given.
		a.at = [2]float64{el.Get("scrollLeft").Float(), el.Get("scrollTop").Float()}
		a.frame = js.Global().Call("requestAnimationFrame", a.step)
	}
	if a.timer.Truthy() {
		js.Global().Call("clearTimeout", a.timer)
	}
	a.timer = js.Global().Call("setTimeout", a.end, glideSettle)
}

// glideFrame moves a glide a quarter of the way left each 60 Hz frame.
func (s *surface) glideFrame(v *view, a *glide, t float64) {
	k := 1 - math.Pow(0.75, (t-a.last)/16.7)
	a.last = t
	x, y := a.at[0]+(a.to[0]-a.at[0])*k, a.at[1]+(a.to[1]-a.at[1])*k
	done := math.Abs(a.to[0]-x) < 0.5 && math.Abs(a.to[1]-y) < 0.5
	if done {
		x, y = a.to[0], a.to[1]
	}
	a.at = [2]float64{x, y}
	a.el.Set("scrollLeft", x)
	a.el.Set("scrollTop", y)
	a.frame = js.Undefined()
	if !done {
		a.frame = js.Global().Call("requestAnimationFrame", a.step)
		return
	}
	s.settleGlide(v, a)
}

// settleGlide ends v's scroll once its glide is still and no input
// comes.
func (s *surface) settleGlide(v *view, a *glide) {
	if a.frame.Truthy() || a.timer.Truthy() || *v.gliding() != a {
		return
	}
	s.dropGlide(v)
	if v.sc != nil {
		s.ownEnd(v)
	}
}

// dropGlide stops v's glide where it is.
func (s *surface) dropGlide(v *view) {
	a := *v.gliding()
	if a == nil {
		return
	}
	if a.frame.Truthy() {
		js.Global().Call("cancelAnimationFrame", a.frame)
	}
	if a.timer.Truthy() {
		js.Global().Call("clearTimeout", a.timer)
	}
	a.step.Release()
	a.end.Release()
	*v.gliding() = nil
	if v.sc != nil {
		v.sc.driven--
	}
}

// stopGlide stops v's glide for a scroll command of the core's to
// offset to, as the native backends interrupt theirs: left running, its
// next frame would put the offset back. The browser's scrollend after
// the command's scroll ends the scroll; a command that leaves the view
// where it is moves nothing, so its end is sent here.
func (s *surface) stopGlide(v *view, to [2]float64) {
	if v.sc.glide == nil {
		return
	}
	s.dropGlide(v)
	stays := func(to, at, end float64) bool { return min(max(to, 0), end) == at }
	if stays(to[0], v.el.Get("scrollLeft").Float(), v.el.Get("scrollWidth").Float()-v.el.Get("clientWidth").Float()) &&
		stays(to[1], v.el.Get("scrollTop").Float(), v.el.Get("scrollHeight").Float()-v.el.Get("clientHeight").Float()) {
		s.ownEnd(v)
	}
}

// ownEnd ends a scroll driven here; the browser's scrollend that may
// follow at the same offset is not another.
func (s *surface) ownEnd(v *view) {
	v.sc.ownEnd = &[2]float64{v.el.Get("scrollLeft").Float(), v.el.Get("scrollTop").Float()}
	s.scrollEvent(v, driver.EventScrollEnd)
}

// wheelTaken sends a wheel or touchpad event of (dx, dy) to the view with OnWheel under it, unless a scroll view inside it is, and reports whether one took it. Browsers give scrolls no device or phases: one of pixels smaller than a notch is a touchpad's, whose momentum the browser sends on where the system has it. The views with OnWheel are asked from the innermost out, and one that declines passes the event on, as though it had no OnWheel, so the scroll views around it or the browser take it; once the browser scrolls for a sequence its events cannot be cancelled, and no view is asked for them. A touchpad's scroll follows its first event's answer while its events keep coming over the same view (wheelLatch).
func (s *surface) wheelTaken(e js.Value, dx, dy float64) bool {
	precise := e.Get("deltaMode").Int() == 0 && max(math.Abs(dx), math.Abs(dy)) < wheelNotch
	var under []*view
	for el := e.Get("target"); el.Truthy() && !el.Equal(s.host); el = el.Get("parentElement") {
		v := s.viewOf(el)
		if v == nil {
			continue
		}
		if v.kind == driver.KindScroll {
			break
		}
		if driver.TakesWheel(v.events, v.viewProps(), precise) {
			under = append(under, v)
		}
	}
	var first *view
	if len(under) > 0 {
		first = under[0]
	}
	g := &s.gestures
	if !precise {
		g.answer = nil
	} else if l := g.answer; l != nil && l.under == first && now()-l.t <= wheelLockGap {
		l.t = now()
		v := l.v
		if v == nil || s.view(v.id) != v {
			l.v = nil
			return false
		}
		if !e.Get("cancelable").Bool() {
			return false
		}
		e.Call("preventDefault")
		s.send(v, s.wheelEvent(v, e, dx, dy, precise))
		return true
	}
	var taker *view
	undecided := false
	if e.Get("cancelable").Bool() {
		for _, v := range under {
			if !v.viewProps().WheelActivation.Matches(precise, dx, dy) {
				if precise && dx == 0 && dy == 0 {
					undecided = true
					break
				}
				continue
			}
			if s.wheelAnswer(s.wheelEvent(v, e, dx, dy, precise)) {
				e.Call("preventDefault")
				taker = v
				break
			}
		}
	}
	if precise && !undecided {
		g.answer = &wheelLatch{under: first, v: taker, t: now()}
	}
	return taker != nil
}

// wheelLatch is the answer a touchpad's scroll follows: its first event asks the views with OnWheel, and the rest of it and its momentum, which come while the pointer stays over the same view, go to the view that took that event unasked, or to the scroll views around and the browser when none did, as native scroll views latch a gesture; so they are not waited on and the engine adds them up.
type wheelLatch struct {
	under *view   // the innermost view with OnWheel under the scroll's first event
	v     *view   // the view that took the scroll, nil when none did
	t     float64 // when its last event came
}

// wheelEvent is the EventWheel a wheel or touchpad event e of (dx, dy) makes over v.
func (s *surface) wheelEvent(v *view, e js.Value, dx, dy float64, precise bool) driver.Event {
	ev := s.pointer(v, driver.EventWheel, e)
	ev.ID = v.id
	ev.Phase = driver.GestureChanged
	ev.Delta = driver.Point{X: driver.Points(-dx), Y: driver.Points(-dy)}
	ev.Precise = precise
	return ev
}

// wheelAnswer reports wheel event ev and waits for its view's OnWheel answer, which the browser needs in this callback, and reports whether the view used it. While the engine waits for IndexedDB, which answers only once this callback returns, the view takes it.
func (s *surface) wheelAnswer(ev driver.Event) bool {
	var waiting <-chan struct{}
	if s.indexedStorage != nil {
		waiting = s.indexedStorage.waiting()
	}
	// Likewise the engine may be waiting on a GPU frame's fence, which only the event loop completes.
	if gpus.Load() != nil {
		defer s.holdGPUWaits()()
	}
	select {
	case used := <-s.engine.DispatchWheelAsync(ev):
		return used
	case <-waiting:
		return true
	}
}
