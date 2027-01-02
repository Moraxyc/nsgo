//go:build js && wasm

package web

import (
	"math"
	"slices"
	"syscall/js"

	"github.com/nsgo-dev/nsgo/internal/driver"
)

// Gestures follow pointers on the host. A drag pans the nearest view
// that follows pans once its PanActivation activates it; the pan then
// captures the pointer and takes it from presses. Two touches pinch and
// rotate the nearest view that follows either, and desktop trackpads
// pinch it through Ctrl+wheel (Chrome, Firefox) or gesture events
// (Safari). Touch scrolling stays the browser's: views with gestures
// leave it only the axis their pan never takes (see touchAction), and the
// browser cancelling a pointer to scroll fails an undecided pan.

// velocityWindow is how far back a pointer's velocity is measured, in
// milliseconds; a pause longer than it leaves no velocity.
const velocityWindow = 100

// wheelPinchEnd is how long a trackpad pinch's wheel events pause before
// the pinch ends, in milliseconds.
const wheelPinchEnd = 150

// pointer is a pointer down on the host.
type pointer struct {
	id               int
	kind             driver.PointerKind
	x, y             float64 // where it is, in the page's points
	screenX, screenY float64 // where it is, in desktop screen points
	hasScreen        bool
	startX           float64
	startY           float64
	samples          []sample
	pan              *view   // the view it may pan
	panScrolls       []*view // scroll views strictly inside pan for touch drags
	panState         int     // as PanActivation.Decide: 1 active, -1 failed
	pinch            *view   // the view two touches with it would pinch
	started, now     float64
}

type sample struct{ t, x, y float64 }

// twoFinger is a pinch or rotation of two touches.
type twoFinger struct {
	view                *view
	a, b                *pointer
	dist, angle         float64 // at the start
	lastAngle, rotation float64 // the rotation unwrapped
	scale               float64
	gestureRate
}

// gestureRate follows how fast a pinch's scale and a rotation change.
type gestureRate struct {
	t                       float64
	scale, rotation         float64
	scaleSpeed, rotateSpeed float64
}

func (r *gestureRate) update(t, scale, rotation float64) {
	if dt := t - r.t; dt > 0 && r.t > 0 {
		r.scaleSpeed = (scale - r.scale) / dt * 1000
		r.rotateSpeed = (rotation - r.rotation) / dt * 1000
	}
	r.t, r.scale, r.rotation = t, scale, rotation
}

// wheelPinch is a trackpad pinch from Ctrl+wheel or Safari's gesture
// events.
type wheelPinch struct {
	view     *view
	scale    float64
	rotation float64
	timer    js.Value
	rate     gestureRate
	// at is where the pinch is about, in the view.
	at driver.Point
}

type gestures struct {
	pointers []*pointer
	two      *twoFinger
	wheel    *wheelPinch
	wheelEnd js.Func
	scroll   *wheelLock  // a wheel scroll's view
	answer   *wheelLatch // the answer a touchpad's scroll follows
}

// listenGestures follows the pointers that go down on the host for gestures. Wheel and
// touchmove listeners are not passive, so they can keep the page from
// zooming or scrolling under a gesture.
func (s *surface) listenGestures(ls *listeners) {
	ls.on(s.host, "pointerdown", s.gestureDown)
	// A pointer that went down on the host is followed wherever it goes.
	ls.on(js.Global(), "pointermove", s.gestureMove)
	ls.on(js.Global(), "pointerup", func(e js.Value) { s.gestureUp(e, false) })
	ls.on(js.Global(), "pointercancel", func(e js.Value) { s.gestureUp(e, true) })
	active := map[string]any{"passive": false}
	listen := func(target js.Value, name string, fn func(js.Value)) {
		ls.addOptions(target, name, active, fn)
	}
	listen(s.host, "wheel", func(e js.Value) {
		s.wheelZoom(e)
		s.wheelScroll(e)
	})
	listen(s.host, "touchmove", func(e js.Value) {
		if s.gestures.two != nil || s.panning() {
			e.Call("preventDefault")
		}
	})
	// Safari's trackpad pinches; its touch pinches come as pointers.
	listen(s.host, "gesturestart", func(e js.Value) { s.safariGesture(e, driver.GestureBegan) })
	listen(s.host, "gesturechange", func(e js.Value) { s.safariGesture(e, driver.GestureChanged) })
	listen(s.host, "gestureend", func(e js.Value) { s.safariGesture(e, driver.GestureEnded) })
	s.gestures.wheelEnd = js.FuncOf(func(js.Value, []js.Value) any {
		if w := s.gestures.wheel; w != nil {
			s.gestures.wheel = nil
			s.endWheelPinch(w, driver.GestureEnded)
		}
		return nil
	})
}

func (s *surface) closeGestures() {
	g := &s.gestures
	if g.wheel != nil && g.wheel.timer.Truthy() {
		js.Global().Call("clearTimeout", g.wheel.timer)
		g.wheel.timer = js.Undefined()
	}
	g.wheel = nil
	g.pointers = nil
	g.two = nil
	g.scroll = nil
	if !g.wheelEnd.IsUndefined() {
		g.wheelEnd.Release()
		g.wheelEnd = js.Func{}
	}
}

// gestureView returns the nearest view holding el that follows kind.
func (s *surface) gestureView(el js.Value, kinds ...driver.EventKind) *view {
	for ; el.Truthy() && !el.Equal(s.host); el = el.Get("parentElement") {
		if v := s.viewOf(el); v != nil {
			if slices.ContainsFunc(kinds, v.events.Has) {
				return v
			}
		}
	}
	return nil
}

// innerScrolls returns scroll views strictly between el and ancestor host.
func (s *surface) innerScrolls(el js.Value, host *view) []*view {
	var out []*view
	for ; el.Truthy() && !el.Equal(s.host) && !el.Equal(host.el); el = el.Get("parentElement") {
		if v := s.viewOf(el); v != nil && v.kind == driver.KindScroll {
			out = append(out, v)
		}
	}
	return out
}

// scrollTakes reports whether any scroll view in scrolls can scroll for a
// touch drag translated by (dx, dy).
func (s *surface) scrollTakes(scrolls []*view, dx, dy float64) bool {
	if len(scrolls) == 0 {
		return false
	}
	bounds := make([]scrollBounds, 0, len(scrolls))
	for _, v := range scrolls {
		if s.view(v.id) != v || v.sc == nil {
			continue
		}
		el := v.el
		maxX := max(el.Get("scrollWidth").Float()-el.Get("clientWidth").Float(), 0)
		maxY := max(el.Get("scrollHeight").Float()-el.Get("clientHeight").Float(), 0)
		bounds = append(bounds, scrollBounds{
			enabled:    !v.sc.config.Behavior.NoScroll,
			horizontal: v.sc.config.Horizontal,
			zooms:      v.sc.config.Zooms(),
			scrollLeft: el.Get("scrollLeft").Float(),
			scrollTop:  el.Get("scrollTop").Float(),
			maxX:       maxX,
			maxY:       maxY,
		})
	}
	return scrollTakes(bounds, dx, dy)
}

// followsDrag reports whether a drag of the mouse from el is a view's to
// follow, not the browser's to start with what is selected there, as Firefox
// does with a selection over the page that holds no text, and takes the
// pointer away.
func (s *surface) followsDrag(el js.Value) bool {
	v := s.gestureView(el, driver.EventPan, driver.EventTouch)
	return v != nil && !v.area && !editing(el) && s.documentLink(el) == nil
}

func (s *surface) pointerOf(id int) *pointer {
	for _, p := range s.gestures.pointers {
		if p.id == id {
			return p
		}
	}
	return nil
}

// panning reports whether a pointer pans a view.
func (s *surface) panning() bool {
	for _, p := range s.gestures.pointers {
		if p.pan != nil && p.panState == 1 {
			return true
		}
	}
	return false
}

func (s *surface) gestureDown(e js.Value) {
	if e.Get("button").Int() != 0 {
		return
	}
	g := &s.gestures
	id := e.Get("pointerId").Int()
	if s.pointerOf(id) != nil {
		return
	}
	target := e.Get("target")
	x, y := e.Get("clientX").Float(), e.Get("clientY").Float()
	now := e.Get("timeStamp").Float()
	p := &pointer{id: id, kind: pointerKindOf(e.Get("pointerType").String()), x: x, y: y, startX: x, startY: y, started: now, now: now,
		samples: []sample{{now, x, y}}}
	p.readScreen(e)
	// A drag in a text field selects; the first pointer alone pans, unless the mouse drags files out.
	if !editing(target) && len(g.pointers) == 0 {
		v := s.gestureView(target, driver.EventPan)
		if v != nil && p.kind == driver.PointerMouse {
			if files := s.gestureView(target, driver.EventDragFilesEnd); files != nil && files.dragsFiles() && v.el.Call("contains", files.el).Bool() {
				v = nil
			}
		}
		if v != nil && (s.touch.blocked == 0 || v.id == s.touch.blocked) {
			p.pan = v
			if p.kind == driver.PointerTouch {
				p.panScrolls = s.innerScrolls(target, v)
			}
		}
	}
	p.pinch = s.gestureView(target, driver.EventPinch, driver.EventRotation)
	g.pointers = append(g.pointers, p)
	if len(g.pointers) == 2 && g.two == nil {
		s.startTwoFinger()
	}
}

func (s *surface) gestureMove(e js.Value) {
	p := s.pointerOf(e.Get("pointerId").Int())
	if p == nil {
		return
	}
	p.x, p.y, p.now = e.Get("clientX").Float(), e.Get("clientY").Float(), e.Get("timeStamp").Float()
	p.readScreen(e)
	p.samples = append(p.samples, sample{p.now, p.x, p.y})
	if len(p.samples) > 16 {
		p.samples = p.samples[1:]
	}
	if t := s.gestures.two; t != nil && (t.a == p || t.b == p) {
		s.moveTwoFinger(t)
	}
	v := p.pan
	if v == nil || p.panState < 0 || s.view(v.id) != v {
		return
	}
	if s.touch.blocked != 0 && v.id != s.touch.blocked {
		if p.panState == 1 {
			s.send(v, s.panEvent(p, driver.GestureCancelled))
		}
		p.pan = nil
		p.panState = -1
		return
	}
	d := driver.Point{X: driver.Points(p.x - p.startX), Y: driver.Points(p.y - p.startY)}
	if p.panState == 0 {
		p.panState = v.panActivation.Decide(d)
		if p.panState > 0 && s.scrollTakes(p.panScrolls, float64(d.X), float64(d.Y)) {
			p.panState = -1
		}
		if p.panState <= 0 {
			return
		}
		// The pan takes the pointer from presses and the page.
		v.el.Call("setPointerCapture", p.id)
		s.takePress(p.id)
		s.send(v, s.panEvent(p, driver.GestureBegan))
		return
	}
	e.Call("preventDefault")
	s.send(v, s.panEvent(p, driver.GestureChanged))
}

// setBlockNative updates the active blocking touch responder (ItemBlockNative),
// cancelling any pending or active pan owned by another view.
func (s *surface) setBlockNative(id driver.NodeID) {
	s.touch.blocked = id
	if id == 0 {
		return
	}
	for _, p := range s.gestures.pointers {
		if p.pan != nil && p.pan.id != id {
			v := p.pan
			active := p.panState == 1
			p.pan = nil
			p.panState = -1
			if active {
				s.send(v, s.panEventFor(v, p, driver.GestureCancelled))
			}
		}
	}
}

// cancelPan cancels any pending or active pointer gestures when the page loses
// focus or hides, reporting GestureCancelled for an active pan so views do not
// keep stale drag state or block future pans when focus returns.
func (s *surface) cancelPan() {
	s.holdPointer(false)
	g := &s.gestures
	ps := g.pointers
	g.pointers = nil
	if t := g.two; t != nil {
		g.two = nil
		s.sendTwoFinger(t, driver.GestureCancelled)
	}
	for _, p := range ps {
		v := p.pan
		active := p.panState == 1
		p.pan = nil
		p.panState = -1
		if v == nil || !active {
			continue
		}
		if v.el.Truthy() && v.el.Get("hasPointerCapture").Type() == js.TypeFunction && v.el.Call("hasPointerCapture", p.id).Bool() {
			safeCall(func() { v.el.Call("releasePointerCapture", p.id) })
		}
		ev := s.panEventFor(v, p, driver.GestureCancelled)
		ev.Velocity = driver.Point{}
		s.send(v, ev)
	}
}

func (s *surface) gestureUp(e js.Value, cancelled bool) {
	g := &s.gestures
	p := s.pointerOf(e.Get("pointerId").Int())
	if p == nil {
		return
	}
	g.pointers = removePointer(g.pointers, p)
	if t := g.two; t != nil && (t.a == p || t.b == p) {
		g.two = nil
		phase := driver.GestureEnded
		if cancelled {
			phase = driver.GestureCancelled
		}
		s.sendTwoFinger(t, phase)
	}
	if p.pan == nil || p.panState != 1 {
		return
	}
	now := e.Get("timeStamp").Float()
	if !cancelled {
		p.readScreen(e)
	}
	p.samples = append(p.samples, sample{now, p.x, p.y})
	phase := driver.GestureEnded
	if cancelled {
		phase = driver.GestureCancelled
	}
	s.send(p.pan, s.panEvent(p, phase))
}

func removePointer(ps []*pointer, p *pointer) []*pointer {
	out := ps[:0]
	for _, q := range ps {
		if q != p {
			out = append(out, q)
		}
	}
	clear(ps[len(out):])
	return out
}

func (p *pointer) readScreen(e js.Value) {
	sx, sy := e.Get("screenX"), e.Get("screenY")
	if sx.Type() == js.TypeNumber && sy.Type() == js.TypeNumber {
		p.screenX, p.screenY, p.hasScreen = sx.Float(), sy.Float(), true
	}
}

func (s *surface) panEvent(p *pointer, phase driver.GesturePhase) driver.Event {
	return s.panEventFor(p.pan, p, phase)
}

func (s *surface) panEventFor(v *view, p *pointer, phase driver.GesturePhase) driver.Event {
	vx, vy := velocity(p.samples)
	var lx, ly float64
	var page driver.Point
	if v != nil && v.el.Truthy() {
		lx, ly = v.localPoint(p.x, p.y)
		page = s.pagePoint(v, p.x, p.y)
	}
	screen := page
	if p.hasScreen {
		screen = driver.Point{X: driver.Points(p.screenX), Y: driver.Points(p.screenY)}
	}
	return driver.Event{Kind: driver.EventPan, Phase: phase,
		Point:    driver.Point{X: driver.Points(p.x - p.startX), Y: driver.Points(p.y - p.startY)},
		Position: driver.Point{X: driver.Points(lx), Y: driver.Points(ly)}, PagePosition: page, ScreenPosition: screen,
		Velocity: driver.Point{X: driver.Points(vx), Y: driver.Points(vy)}, Pointer: p.kind}
}

func pointerKindOf(kind string) driver.PointerKind {
	switch kind {
	case "touch":
		return driver.PointerTouch
	case "pen":
		return driver.PointerPen
	case "mouse":
		return driver.PointerMouse
	default:
		return driver.PointerUnknown
	}
}

// velocity is the movement over the newest samples' last velocityWindow,
// in points per second: events come at uneven intervals, so a pair of
// them is noise.
func velocity(samples []sample) (float64, float64) {
	if len(samples) == 0 {
		return 0, 0
	}
	newest := samples[len(samples)-1]
	oldest := newest
	for i := len(samples) - 2; i >= 0 && newest.t-samples[i].t <= velocityWindow; i-- {
		oldest = samples[i]
	}
	dt := newest.t - oldest.t
	if dt < 1 {
		return 0, 0
	}
	return (newest.x - oldest.x) / dt * 1000, (newest.y - oldest.y) / dt * 1000
}

// startTwoFinger begins a pinch and a rotation of the two pointers down,
// on the view the first would pinch, else the second's.
func (s *surface) startTwoFinger() {
	a, b := s.gestures.pointers[0], s.gestures.pointers[1]
	v := a.pinch
	if v == nil {
		v = b.pinch
	}
	if v == nil {
		return
	}
	s.takePress(a.id)
	s.takePress(b.id)
	t := &twoFinger{view: v, a: a, b: b, scale: 1,
		dist:  math.Max(1, math.Hypot(b.x-a.x, b.y-a.y)),
		angle: math.Atan2(b.y-a.y, b.x-a.x)}
	t.lastAngle = t.angle
	t.gestureRate.update(math.Max(a.now, b.now), 1, 0)
	s.gestures.two = t
	s.sendTwoFinger(t, driver.GestureBegan)
}

func (s *surface) moveTwoFinger(t *twoFinger) {
	a, b := t.a, t.b
	t.scale = math.Hypot(b.x-a.x, b.y-a.y) / t.dist
	// Screen angles grow clockwise; a turn past half a circle goes on.
	angle := math.Atan2(b.y-a.y, b.x-a.x)
	d := math.Remainder(angle-t.lastAngle, 2*math.Pi)
	t.lastAngle = angle
	t.rotation += d
	t.gestureRate.update(math.Max(a.now, b.now), t.scale, t.rotation)
	s.sendTwoFinger(t, driver.GestureChanged)
}

func (s *surface) sendTwoFinger(t *twoFinger, phase driver.GesturePhase) {
	s.sendPinch(t.view, phase, t.scale, t.rotation, &t.gestureRate, (t.a.x+t.b.x)/2, (t.a.y+t.b.y)/2)
}

// sendPinch reports a pinch's scale and a rotation's angle to v, each if
// v follows it, the pinch about client point x, y.
func (s *surface) sendPinch(v *view, phase driver.GesturePhase, scale, rotation float64, r *gestureRate, x, y float64) {
	px, py := v.localPoint(x, y)
	s.send(v, driver.Event{Kind: driver.EventPinch, Phase: phase, Value: float32(scale),
		Velocity: driver.Point{X: driver.Points(r.scaleSpeed)}, Point: driver.Point{X: driver.Points(px), Y: driver.Points(py)}})
	s.send(v, driver.Event{Kind: driver.EventRotation, Phase: phase, Value: float32(rotation),
		Velocity: driver.Point{X: driver.Points(r.rotateSpeed)}})
}

// wheelZoom pinches the view under the pointer with Ctrl+wheel, which is
// how Chrome and Firefox report trackpad pinches, instead of zooming the
// page. The pinch ends when the wheel pauses.
func (s *surface) wheelZoom(e js.Value) {
	if !e.Get("ctrlKey").Bool() {
		return
	}
	g := &s.gestures
	w := g.wheel
	if w == nil || s.view(w.view.id) != w.view {
		v := s.gestureView(e.Get("target"), driver.EventPinch)
		if v == nil {
			return
		}
		px, py := v.localPoint(e.Get("clientX").Float(), e.Get("clientY").Float())
		w = &wheelPinch{view: v, scale: 1, at: driver.Point{X: driver.Points(px), Y: driver.Points(py)}}
		g.wheel = w
		w.rate.update(e.Get("timeStamp").Float(), 1, 0)
		s.send(v, driver.Event{Kind: driver.EventPinch, Phase: driver.GestureBegan, Value: 1, Point: w.at})
	}
	e.Call("preventDefault")
	dy := e.Get("deltaY").Float()
	switch e.Get("deltaMode").Int() {
	case 1: // lines
		dy *= 16
	case 2: // pages
		dy *= 400
	}
	w.scale *= math.Exp(-dy / 100)
	w.rate.update(e.Get("timeStamp").Float(), w.scale, 0)
	px, py := w.view.localPoint(e.Get("clientX").Float(), e.Get("clientY").Float())
	w.at = driver.Point{X: driver.Points(px), Y: driver.Points(py)}
	s.send(w.view, driver.Event{Kind: driver.EventPinch, Phase: driver.GestureChanged, Value: float32(w.scale),
		Velocity: driver.Point{X: driver.Points(w.rate.scaleSpeed)}, Point: w.at})
	if w.timer.Truthy() {
		js.Global().Call("clearTimeout", w.timer)
	}
	w.timer = js.Global().Call("setTimeout", g.wheelEnd, wheelPinchEnd)
}

func (s *surface) endWheelPinch(w *wheelPinch, phase driver.GesturePhase) {
	s.send(w.view, driver.Event{Kind: driver.EventPinch, Phase: phase, Value: float32(w.scale),
		Velocity: driver.Point{X: driver.Points(w.rate.scaleSpeed)}, Point: w.at})
}

// safariGesture follows Safari's gesture events, its trackpad's pinches
// and rotations (its rotation in degrees, clockwise). Its touch gestures
// are left to the pointers.
func (s *surface) safariGesture(e js.Value, phase driver.GesturePhase) {
	g := &s.gestures
	if len(g.pointers) > 0 {
		if g.two != nil {
			e.Call("preventDefault")
		}
		return
	}
	w := g.wheel
	if phase == driver.GestureBegan {
		if w != nil && w.timer.Truthy() {
			// A Ctrl+wheel pinch is still open.
			js.Global().Call("clearTimeout", w.timer)
			g.wheel = nil
			s.endWheelPinch(w, driver.GestureEnded)
		}
		v := s.gestureView(e.Get("target"), driver.EventPinch, driver.EventRotation)
		if v == nil {
			return
		}
		w = &wheelPinch{view: v}
		g.wheel = w
	}
	if w == nil || s.view(w.view.id) != w.view {
		return
	}
	e.Call("preventDefault")
	w.scale = e.Get("scale").Float()
	w.rotation = e.Get("rotation").Float() * math.Pi / 180
	if phase == driver.GestureBegan {
		w.scale, w.rotation = 1, 0
	}
	w.rate.update(e.Get("timeStamp").Float(), w.scale, w.rotation)
	if phase == driver.GestureEnded {
		g.wheel = nil
	}
	s.sendPinch(w.view, phase, w.scale, w.rotation, &w.rate, e.Get("clientX").Float(), e.Get("clientY").Float())
}

// touchAction is what touches on a view with gestures or touch handlers leave
// to the browser: nothing on views that pinch, rotate, handle touches or pan
// freely; a pan activated along one axis only leaves scrolling along the other,
// so a scroll view can still take the drag while the pan is undecided. Scroll
// views keep their own touch-action from configureScroll.
func (v *view) touchAction() string {
	if v.kind == driver.KindScroll {
		return ""
	}
	m := v.events
	if m.Has(driver.EventPinch) || m.Has(driver.EventRotation) {
		return "none"
	}
	if m.Has(driver.EventPan) {
		a := v.panActivation
		switch {
		case a.ActiveOffsetX != 0 && a.ActiveOffsetY == 0:
			return "pan-y"
		case a.ActiveOffsetY != 0 && a.ActiveOffsetX == 0:
			return "pan-x"
		}
		return "none"
	}
	if v.takesTouches() {
		return "none"
	}
	return ""
}

// takesTouches reports whether v handles touches rather than only watching
// them.
func (v *view) takesTouches() bool {
	return v.events.Has(driver.EventTouch) && !v.viewProps().TouchPassive
}

// hasGestures reports whether v follows a pan, pinch or rotation.
func (v *view) hasGestures() bool {
	m := v.events
	return m.Has(driver.EventPan) || m.Has(driver.EventPinch) || m.Has(driver.EventRotation)
}

// safeCall invokes fn and recovers any js.Error thrown by browser APIs (such as drawElementImage on an element awaiting its first layout).
func safeCall(fn func()) {
	defer func() { _ = recover() }()
	fn()
}
