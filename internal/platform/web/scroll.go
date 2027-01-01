//go:build js && wasm

package web

import (
	"math"
	"strconv"
	"syscall/js"

	"github.com/nsgo-dev/nsgo/internal/driver"
	"github.com/nsgo-dev/nsgo/internal/platform/webstyle"
)

// Scroll views, as NSH's web backend scrolls them: the browser scrolls,
// CSS scroll snapping stops at the snap points core.ScrollBehavior lists,
// overscroll-behavior turns bounces off, and the content inset is room
// around the content. Touch drags bracket the drag events, and the
// browser's glide or snap after a drag the momentum events; dragging its
// scroll bar, NSGo's own (scrollbar.go), is a drag too. A touch pulling a refreshable view down past its top
// refreshes it, and a spinner, or the app's own indicator, keeps room
// above the content while it refreshes. A zoomable view scales its content element, pinched with two
// fingers or Ctrl and the wheel. DecelerationRate and the keyboard props
// are the browser's, so they do nothing here.

const (
	momentumWait   = 150 // ms after a drag a scroll is its glide
	zoomRasterWait = 120 // ms without a zoom step before canvases replay
	// zoomAttr holds a zoomed scroll content's scale, which canvases inside it multiply into their pixels.
	zoomAttr = "data-nsgo-zoom"
)

const scrollCSS = `@keyframes nsgo-spin { to { transform: rotate(360deg) } }
.nsgo-spinner { position: absolute; left: 50%; width: 22px; height: 22px; margin-left: -11px; box-sizing: border-box;
  border: 2.5px solid rgba(128,128,128,.3); border-top-color: rgba(128,128,128,.9); border-radius: 50%;
  animation: nsgo-spin .8s linear infinite; pointer-events: none; }
.nsgo-snap { position: absolute; width: 1px; height: 1px; pointer-events: none; scroll-snap-align: start; }`

// scrollState is what a scroll view keeps beside its element.
type scrollState struct {
	// edges are the bands of its sides' edge effects.
	edges   [4]edgeBand
	config  driver.ScrollConfig
	spacer  js.Value // sizes what scrolls: the content, zoomed, and insets
	markers []js.Value
	spinner js.Value
	zoom    float64
	// rasterTimer replays the canvases inside once a pinch, wheel or animated zoom rests; zoomFrame and zoomStep are the animated zoom in flight, and zoomRun counts zooms so a replaced animation stops.
	rasterTimer js.Value
	rasterEnd   js.Func
	zoomFrame   js.Value
	zoomStep    js.Func
	zoomRun     uint32
	// pull moves the content down: a touch pulling past the top, or the
	// spinner's room while refreshing.
	pull       float64
	refreshing bool
	// A touch drag and the glide after it.
	touchY, touchAt         float64
	touching, dragging, bar bool
	momentum                bool
	released                float64
	pulling                 bool
	// A two-finger pinch: its distance and zoom as it began, and the
	// content point under its middle.
	pinchDist, pinchZoom float64
	pinchAt              [2]float64
	pinchMid             [2]float64
	// applied counts the core's ItemScrollTo and ItemScrollBy items,
	// reported with each offset; smooth is where a smooth scroll of the
	// core's that the browser runs goes, in scrollLeft and scrollTop, and
	// ease one that runs here (scrollease.go); tracks the sticky cells by
	// ID.
	applied uint32
	// due is set while a move waits to be reported (scrollSoon).
	due bool
	// extent is the spacer's size, what the browser scrolls; quiet is
	// where a scroll of the core's put the view, which shows no bar.
	extent driver.Size
	quiet  *[2]float64
	smooth *[2]float64
	ease   *easing
	tracks map[driver.NodeID]*view
	// glide is the wheel's (wheel.go); driven counts what scrolls the view
	// here, meanwhile the browser's scrollend is not the end, and ownEnd is
	// where such a scroll ended, whose scrollend is not another.
	glide  *glide
	driven int
	ownEnd *[2]float64
	// Cached CSS fading-edge mask properties on v.content so unchanged
	// frames avoid DOM style writes.
	fadeImage, fadeSize, fadePos string
	fadeActive                   bool
}

// newScroll sets scroll view v up.
func (s *surface) newScroll(v *view) {
	if !s.scrollCSS {
		s.scrollCSS = true
		pageStyle(s.doc, "nsgo-scroll", scrollCSS)
	}
	s.barStyle()
	v.el.Get("classList").Call("add", "nsgo-scroll")
	v.sc = &scrollState{zoom: 1}
	v.sc.spacer = s.element("div")
	// At least the viewport, so the bar's sticky layer spans it.
	setStyle(v.sc.spacer, map[string]string{"pointer-events": "none", "visibility": "hidden", "min-width": "100%", "min-height": "100%"})
	v.el.Call("appendChild", v.sc.spacer)
	setStyle(v.content, map[string]string{"transform-origin": "0 0"})
	v.listeners.on(v.el, "scroll", func(js.Value) { s.scrolled(v) })
	v.listeners.on(v.el, "scrollend", func(js.Value) { s.scrollEnded(v) })
	v.listeners.on(v.el, "touchstart", func(e js.Value) { s.scrollTouchStart(v, e) })
	v.listeners.on(v.el, "touchmove", func(e js.Value) { s.scrollTouchMove(v, e) })
	v.listeners.on(v.el, "touchend", func(e js.Value) { s.scrollTouchEnd(v, e) })
	v.listeners.on(v.el, "touchcancel", func(e js.Value) { s.scrollTouchEnd(v, e) })
	v.listeners.on(v.el, "pointermove", func(e js.Value) { s.hoverBar(v, e) })
	v.listeners.on(v.el, "wheel", func(e js.Value) { s.scrollWheelZoom(v, e) })
	// The user takes over a smooth scroll of the core's.
	for _, kind := range []string{"wheel", "pointerdown", "touchstart", "keydown"} {
		v.listeners.on(v.el, kind, func(js.Value) { v.sc.smooth = nil })
	}
	for _, kind := range []string{"wheel", "touchstart"} {
		v.listeners.on(v.el, kind, func(js.Value) { s.dropEase(v) })
	}
}

func now() float64 { return js.Global().Get("performance").Call("now").Float() }

// configureScroll applies a scroll view's configuration.
func (s *surface) configureScroll(v *view, c *driver.ScrollConfig) {
	sc := v.sc
	oldZoom := sc.zoom
	old := sc.config
	if c.MinZoomScale != old.MinZoomScale || c.MaxZoomScale != old.MaxZoomScale {
		sc.stopZoom()
	}
	sc.config = *c
	b := &c.Behavior
	x, y := "hidden", "auto"
	switch {
	case b.NoScroll:
		y = "hidden"
	case c.Zooms():
		x = "auto"
	case c.Horizontal:
		x, y = y, x
	}
	overscroll := ""
	if b.NoBounces {
		overscroll = "none"
	}
	touch := ""
	if c.Zooms() {
		touch = "pan-x pan-y" // pinches are the view's
	}
	v.css().set(map[string]string{"overflow-x": x, "overflow-y": y,
		"overscroll-behavior": overscroll, "touch-action": touch})
	if !c.Zooms() {
		sc.zoom = 1
	} else {
		sc.zoom = min(max(sc.zoom, float64(c.MinZoomScale)), float64(c.MaxZoomScale))
	}
	s.setRefreshing(v, c.Refreshing && !c.Horizontal)
	v.placeContent()
	if sc.zoom != oldZoom {
		s.rasterAfterZoom(v)
	}
	if c.Zooms() && c.ZoomScale != old.ZoomScale {
		s.zoomCommand(v, &driver.ZoomRequest{Scale: c.ZoomScale}, true)
	}
	s.placeEdges(v)
	if v.bar != nil {
		s.placeBar(v)
	}
}

// placeContent sizes a scroll view's content. Children are framed from
// the view's origin and the content's size counts the border, but the
// browser scrolls inside the border; the content sits inside the inset,
// zoomed, pulled down and centered as the view says, and the spacer gives
// the browser the extent to scroll.
func (v *view) placeContent() {
	b, sc := v.border, v.sc
	in := sc.config.Behavior.ContentInset
	z := sc.zoom
	w, h := float64(v.scroll.Width)*z, float64(v.scroll.Height)*z
	var ox, oy float64
	if sc.config.CenterContent {
		ox = max((float64(v.size.Width-in.Left-in.Right)-w)/2, 0)
		oy = max((float64(v.size.Height-in.Top-in.Bottom)-h)/2, 0)
	}
	transform, scale := "", ""
	if z != 1 {
		scale = strconv.FormatFloat(z, 'g', -1, 64)
		transform = "scale(" + scale + ")"
	}
	setAttr(v.content, zoomAttr, scale)
	setStyle(v.content, map[string]string{
		"left": webstyle.Px(in.Left - b.Left + driver.Points(ox)), "top": webstyle.Px(in.Top - b.Top + driver.Points(oy+sc.pull)),
		"width": webstyle.Px(v.scroll.Width - b.Right), "height": webstyle.Px(v.scroll.Height - b.Bottom), "transform": transform,
	})
	sc.extent = driver.Size{Width: driver.Points(w+ox) + in.Left + in.Right - b.Left - b.Right, Height: driver.Points(h+oy+sc.pull) + in.Top + in.Bottom - b.Top - b.Bottom}
	setStyle(sc.spacer, map[string]string{"width": webstyle.Px(sc.extent.Width), "height": webstyle.Px(sc.extent.Height)})
	if sc.spinner.Truthy() {
		setStyle(sc.spinner, map[string]string{"top": webstyle.Px((driver.RefreshSpace-22)/2 - b.Top)})
	}
	v.snapMarkers()
	v.updateFadingEdge()
}

// snapMarkers marks the view's snap points for CSS scroll snapping.
func (v *view) snapMarkers() {
	sc := v.sc
	for _, m := range sc.markers {
		m.Call("remove")
	}
	sc.markers = sc.markers[:0]
	b := &sc.config.Behavior
	snap := ""
	viewport, content, lead := v.size.Height, v.scroll.Height+b.ContentInset.Bottom, b.ContentInset.Top
	if sc.config.Horizontal {
		viewport, content, lead = v.size.Width, v.scroll.Width+b.ContentInset.Right, b.ContentInset.Left
	}
	if points := b.SnapPoints(viewport, content); len(points) > 0 && !sc.config.Zooms() {
		snap = "y mandatory"
		if sc.config.Horizontal {
			snap = "x mandatory"
		}
		stop := b.Paging || b.SnapToInterval > 0 || b.DisableIntervalMomentum
		for _, p := range points {
			m := v.el.Get("ownerDocument").Call("createElement", "div")
			m.Set("className", "nsgo-snap")
			at := webstyle.Px(p + lead - v.border.Top)
			style := map[string]string{"top": at, "left": "0"}
			if sc.config.Horizontal {
				style = map[string]string{"left": webstyle.Px(p + lead - v.border.Left), "top": "0"}
			}
			if stop {
				style["scroll-snap-stop"] = "always"
			}
			setStyle(m, style)
			v.el.Call("appendChild", m)
			sc.markers = append(sc.markers, m)
		}
	}
	v.css().set1("scroll-snap-type", snap)
}

// offset returns the view's offset as UIKit's contentOffset: past the
// leading inset, and negative while pulled down.
func (v *view) offset() driver.Point {
	in := v.sc.config.Behavior.ContentInset
	return driver.Point{
		X: driver.Points(v.el.Get("scrollLeft").Float()) - in.Left,
		Y: driver.Points(v.el.Get("scrollTop").Float()-v.sc.pull) - in.Top,
	}
}

// scrollTo scrolls the view so its offset is p; the browser clamps it.
// It stops the wheel's glide.
func (s *surface) scrollTo(v *view, p driver.Point, animated bool) {
	in := v.sc.config.Behavior.ContentInset
	to := [2]float64{float64(p.X + in.Left), float64(p.Y+in.Top) + v.sc.pull}
	v.sc.smooth = nil
	s.dropEase(v)
	s.stopGlide(v, to)
	behavior := "auto"
	if animated && !s.motionReduced() {
		if to = v.within(to); to == v.scrolledTo() {
			s.scrollEvent(v, driver.EventScrollEnd) // there already: the browser would say nothing
			return
		}
		if !v.snaps() {
			s.easeTo(v, to)
			return
		}
		// Snapping views stop at their snap points on each step of a scroll run here.
		behavior, v.sc.smooth = "smooth", &to
	}
	from := v.scrolledTo()
	v.el.Call("scrollTo", map[string]any{"left": to[0], "top": to[1], "behavior": behavior})
	v.quietScroll()
	if behavior == "auto" && v.scrolledTo() == from {
		// There already, as at an end asked past: the browser says nothing, and the core would take it to be where it asked.
		s.scrollSoon(v)
	}
}

// quietScroll marks where a scroll of the core's put v: its scroll event
// there moves the bar but does not show it, as on the native backends.
func (v *view) quietScroll() {
	v.sc.quiet = &[2]float64{v.el.Get("scrollLeft").Float(), v.el.Get("scrollTop").Float()}
}

// scrollBy moves the offset by d: the core keeps the visible content in
// place as rows above it change size. A smooth scroll of the core's in
// flight moves with it, as on the native backends: setting the offset
// would stop it.
func (v *view) scrollBy(d driver.Point) {
	if sm := v.sc.smooth; sm != nil {
		sm[0] += float64(d.X)
		sm[1] += float64(d.Y)
		v.el.Call("scrollTo", map[string]any{"left": sm[0], "top": sm[1], "behavior": "smooth"})
		return
	}
	// So do an eased scroll and the wheel's glide: their next frame would put the offset back.
	if e := v.sc.ease; e != nil {
		for i, by := range [2]float64{float64(d.X), float64(d.Y)} {
			e.from[i], e.to[i], e.at[i] = e.from[i]+by, e.to[i]+by, e.at[i]+by
		}
	}
	if a := v.sc.glide; a != nil {
		a.to[0], a.to[1] = a.to[0]+float64(d.X), a.to[1]+float64(d.Y)
		a.at[0], a.at[1] = a.at[0]+float64(d.X), a.at[1]+float64(d.Y)
	}
	v.el.Set("scrollLeft", v.el.Get("scrollLeft").Float()+float64(d.X))
	v.el.Set("scrollTop", v.el.Get("scrollTop").Float()+float64(d.Y))
	v.quietScroll()
}

// clipOverflow is overflow: clip where the browser has it, which clips
// as hidden does but lets sticky cells inside reach the scroll view
// around, and which focus cannot scroll.
var clipOverflow = func() func() string {
	var value string
	return func() string {
		if value == "" {
			value = "hidden"
			if css := js.Global().Get("CSS"); css.Truthy() && css.Call("supports", "overflow", "clip").Bool() {
				value = "clip"
			}
		}
		return value
	}
}()

// scrollEvent reports kind on scroll view v at its offset and zoom, after
// the move it has waiting (scrollSoon).
func (s *surface) scrollEvent(v *view, kind driver.EventKind) {
	defer s.reportGeometry()
	if v.sc.due && kind != driver.EventScroll {
		v.sc.due = false
		s.scrollEvent(v, driver.EventScroll)
	}
	if kind == driver.EventScrollEnd {
		// At rest: the values that snap as a scroll ends settle.
		s.animator.Settle(v.id)
		if s.animator.Running() {
			s.startTicking()
		}
	}
	e := driver.Event{Kind: kind, Point: v.offset(), Count: v.sc.applied}
	if v.sc.config.Zooms() {
		e.Value = float32(v.sc.zoom)
	}
	s.send(v, e)
}

func (s *surface) scrolled(v *view) {
	defer s.perfWork(true)()
	sc := v.sc
	offset := v.offset()
	scrolled := s.animator.Scroll(v.id, offset)
	if s.pulled(v) || scrolled {
		s.applyAnimated()
	}
	s.requestGlassPaint()
	v.updateFadingEdge()
	// The user's moves show the bar; the core's and its smooth scrolls only
	// move it.
	quiet := sc.smooth != nil || sc.ease != nil || sc.quiet != nil && sc.quiet[0] == v.el.Get("scrollLeft").Float() && sc.quiet[1] == v.el.Get("scrollTop").Float()
	sc.quiet = nil
	if !quiet {
		s.showBar(v)
	} else if v.bar != nil {
		s.placeBar(v)
	}
	if sc.touching && !sc.dragging {
		sc.dragging = true
		s.scrollEvent(v, driver.EventScrollDragStart)
	}
	// Still moving after the finger or the bar let go: a glide or a snap.
	if !sc.touching && !sc.bar && !sc.momentum && sc.released > 0 && now()-sc.released < momentumWait {
		sc.momentum = true
		s.scrollEvent(v, driver.EventMomentumStart)
	}
	s.scrollSoon(v)
	if len(s.slicedCanvases) > 0 {
		s.checkSlicedCanvases()
	}
}

// scrollSoon reports v's move in a task of its own after the frame. The
// browser fires scroll events in a frame's rendering steps, so a commit
// the event ran there, applied at once, lengthened the frame past the
// display's: a fast scroll of the ticking DataTable drew every other
// frame. The bound values that follow the offset have already moved
// (scrolled), so what shows keeps up; the commit lands a frame later, as
// a wheel's did from its own events.
func (s *surface) scrollSoon(v *view) {
	if s.closed || v.sc.due {
		return
	}
	v.sc.due = true
	s.scrollsDue = append(s.scrollsDue, v)
	if len(s.scrollsDue) > 1 {
		return
	}
	if s.reportScrolls.IsUndefined() {
		s.reportScrolls = js.FuncOf(func(js.Value, []js.Value) any {
			s.scrollTimer = js.Undefined()
			if s.closed {
				s.scrollsDue = nil
				return nil
			}
			due := s.scrollsDue
			s.scrollsDue = nil
			for _, v := range due {
				if v.sc.due && s.view(v.id) == v {
					v.sc.due = false
					s.scrollEvent(v, driver.EventScroll)
				}
			}
			return nil
		})
	}
	s.scrollTimer = js.Global().Call("setTimeout", s.reportScrolls, 0)
}

func (s *surface) scrollEnded(v *view) {
	sc := v.sc
	sc.smooth = nil
	if sc.touching || sc.bar || sc.driven > 0 {
		return
	}
	own := sc.ownEnd
	sc.ownEnd = nil
	if own != nil && own[0] == v.el.Get("scrollLeft").Float() && own[1] == v.el.Get("scrollTop").Float() {
		return
	}
	sc.released = 0
	if sc.momentum {
		sc.momentum = false
		s.scrollEvent(v, driver.EventMomentumEnd)
	}
	s.scrollEvent(v, driver.EventScrollEnd)
}

func (s *surface) interruptMomentum(v *view) {
	if v.sc.momentum {
		v.sc.momentum = false
		s.scrollEvent(v, driver.EventMomentumEnd)
	}
	v.sc.released = 0
}

func touchDistance(e js.Value) (dist, mx, my float64) {
	t := e.Get("touches")
	a, b := t.Index(0), t.Index(1)
	ax, ay, bx, by := a.Get("clientX").Float(), a.Get("clientY").Float(), b.Get("clientX").Float(), b.Get("clientY").Float()
	return math.Hypot(bx-ax, by-ay), (ax + bx) / 2, (ay + by) / 2
}

func (s *surface) scrollTouchStart(v *view, e js.Value) {
	sc := v.sc
	touches := e.Get("touches").Length()
	if touches == 2 && sc.config.Zooms() && !sc.config.NoPinchZoom {
		sc.stopZoom()
		d, mx, my := touchDistance(e)
		fx, fy := v.localPoint(mx, my)
		sc.pinchDist, sc.pinchZoom = max(d, 1), sc.zoom
		sc.pinchMid = [2]float64{fx, fy}
		sc.pinchAt[0], sc.pinchAt[1] = v.contentPoint(fx, fy)
		return
	}
	if touches != 1 || sc.config.Behavior.NoScroll {
		return
	}
	s.interruptMomentum(v)
	sc.touching = true
	sc.touchY = e.Get("touches").Index(0).Get("clientY").Float()
	sc.pulling = false
}

func (s *surface) scrollTouchMove(v *view, e js.Value) {
	sc := v.sc
	if sc.pinchDist > 0 && e.Get("touches").Length() == 2 {
		e.Call("preventDefault")
		d, _, _ := touchDistance(e)
		scale := v.limitZoom(sc.pinchZoom*d/sc.pinchDist, true)
		s.zoomContent(v, scale, sc.pinchAt[0], sc.pinchAt[1], sc.pinchMid[0], sc.pinchMid[1])
		return
	}
	c := &sc.config
	if !sc.touching || !c.Refreshable || c.Horizontal || sc.refreshing {
		return
	}
	y := e.Get("touches").Index(0).Get("clientY").Float()
	dy := y - sc.touchY
	if !sc.pulling && (dy <= 0 || v.el.Get("scrollTop").Float() > 0.5) {
		sc.touchY = y
		return
	}
	// Past the top, the content follows the finger down, rubber-banded.
	e.Call("preventDefault")
	sc.pulling = true
	dim := max(float64(v.size.Height), 1)
	sc.pull = max((1-1/(dy*0.55/dim+1))*dim, 0)
	if !sc.dragging {
		sc.dragging = true
		s.scrollEvent(v, driver.EventScrollDragStart)
	}
	v.placeContent()
	if s.pulled(v) {
		s.applyAnimated()
	}
	s.scrollEvent(v, driver.EventScroll)
}

// pulled sets the value bound to v's pull to how far its content is
// pulled past its top, the room it keeps while refreshing included, and
// reports whether it changed.
func (s *surface) pulled(v *view) bool {
	if v.sc.config.Horizontal || !s.animator.Pulls(v.id) {
		return false
	}
	pull := max(v.sc.pull-v.el.Get("scrollTop").Float(), 0)
	return s.animator.Pull(v.id, driver.Points(pull))
}

func (s *surface) scrollTouchEnd(v *view, e js.Value) {
	sc := v.sc
	if sc.pinchDist > 0 {
		if e.Get("touches").Length() < 2 {
			sc.pinchDist = 0
			s.zoomEnded(v)
		}
		return
	}
	if !sc.touching || e.Get("touches").Length() > 0 {
		return
	}
	sc.touching = false
	if sc.dragging {
		sc.dragging = false
		s.scrollEvent(v, driver.EventScrollDragEnd)
		sc.released = now()
	}
	if sc.pulling {
		sc.pulling = false
		if sc.pull >= float64(sc.config.Behavior.RefreshThreshold()) && sc.config.Refreshable {
			// Shown right away; the next config says whether the app
			// keeps it.
			s.scrollEvent(v, driver.EventRefresh)
			s.setRefreshing(v, true)
		} else {
			sc.pull = 0
			v.placeContent()
			if s.pulled(v) {
				s.applyAnimated()
			}
			s.scrollEvent(v, driver.EventScroll)
		}
		// The page moved the content, so no scrollend of the browser's comes.
		sc.released = 0
		s.scrollEvent(v, driver.EventScrollEnd)
	}
}

// setRefreshing shows the spinner, or the app's indicator, and its room
// above the content, or takes them away. Content scrolled past its top
// stays where it is, as on macOS and iOS, the room above it.
func (s *surface) setRefreshing(v *view, on bool) {
	sc := v.sc
	room := float64(sc.config.Behavior.RefreshInset())
	own := sc.config.Behavior.RefreshIndicator > 0
	if on == sc.refreshing && !(on && (sc.pull != room || own == sc.spinner.Truthy())) {
		return
	}
	sc.refreshing = on
	if on && own && sc.spinner.Truthy() {
		sc.spinner.Call("remove")
		sc.spinner = js.Value{}
	}
	if on {
		if !own && !sc.spinner.Truthy() {
			sc.spinner = s.doc.Call("createElement", "div")
			sc.spinner.Set("className", "nsgo-spinner")
			v.el.Call("insertBefore", sc.spinner, v.el.Get("firstChild"))
		}
		by := room - sc.pull
		sc.pull = room
		v.placeContent()
		if v.el.Get("scrollTop").Float() > 0.5 {
			v.scrollBy(driver.Point{Y: driver.Points(by)})
		}
	} else {
		if sc.spinner.Truthy() {
			sc.spinner.Call("remove")
			sc.spinner = js.Value{}
		}
		if v.el.Get("scrollTop").Float() > 0.5 {
			// Before the room goes, while the browser can still scroll as far.
			v.scrollBy(driver.Point{Y: driver.Points(-sc.pull)})
		}
		sc.pull = 0
		v.placeContent()
	}
	if s.pulled(v) {
		s.applyAnimated()
	}
	s.scrollEvent(v, driver.EventScroll)
}

// localPoint returns client point x, y in the view's viewport.
func (v *view) localPoint(x, y float64) (float64, float64) {
	return clientPoint(v.el, x, y)
}

// contentPoint returns the content point (unzoomed) at viewport point
// fx, fy.
func (v *view) contentPoint(fx, fy float64) (float64, float64) {
	in := v.sc.config.Behavior.ContentInset
	z := v.sc.zoom
	return (v.el.Get("scrollLeft").Float() + fx - float64(in.Left)) / z,
		(v.el.Get("scrollTop").Float() + fy - float64(in.Top) - v.sc.pull) / z
}

// limitZoom keeps scale within the view's limits, past them by a rubber
// band while pinching unless NoBouncesZoom.
func (v *view) limitZoom(scale float64, rubber bool) float64 {
	c := &v.sc.config
	lo, hi := float64(c.MinZoomScale), float64(c.MaxZoomScale)
	switch {
	case scale > hi && rubber && !c.NoBouncesZoom:
		return hi * math.Pow(scale/hi, 0.3)
	case scale > hi:
		return hi
	case scale < lo && rubber && !c.NoBouncesZoom:
		return lo * math.Pow(scale/lo, 0.3)
	case scale < lo:
		return lo
	}
	return scale
}

// zoomContent zooms v to scale with content point cx, cy at viewport
// point fx, fy.
func (s *surface) zoomContent(v *view, scale, cx, cy, fx, fy float64) {
	changed := v.sc.zoom != scale
	v.sc.zoom = scale
	v.placeContent()
	in := v.sc.config.Behavior.ContentInset
	v.el.Set("scrollLeft", cx*scale+float64(in.Left)-fx)
	v.el.Set("scrollTop", cy*scale+float64(in.Top)+v.sc.pull-fy)
	s.scrollEvent(v, driver.EventScroll)
	if changed {
		s.smoothCanvases(v.content)
		s.rasterAfterZoom(v)
	}
}

// rasterAfterZoom keeps CSS scaling cheap during the gesture, then replays canvases at the resolution at which the scroll shows them.
func (s *surface) rasterAfterZoom(v *view) {
	sc := v.sc
	if sc.rasterEnd.IsUndefined() {
		sc.rasterEnd = js.FuncOf(func(js.Value, []js.Value) any {
			sc.rasterTimer = js.Undefined()
			if s.view(v.id) == v {
				if ch := canvases.Load(); ch != nil {
					ch.refreshScale(s, v.content)
				}
			}
			return nil
		})
	}
	if sc.rasterTimer.Truthy() {
		js.Global().Call("clearTimeout", sc.rasterTimer)
	}
	sc.rasterTimer = js.Global().Call("setTimeout", sc.rasterEnd, zoomRasterWait)
}

// stopRaster cancels a waiting canvas replay and releases its callback, for a scroll view being deleted.
func (sc *scrollState) stopRaster() {
	if sc.rasterTimer.Truthy() {
		js.Global().Call("clearTimeout", sc.rasterTimer)
		sc.rasterTimer = js.Undefined()
	}
	if !sc.rasterEnd.IsUndefined() {
		sc.rasterEnd.Release()
		sc.rasterEnd = js.Func{}
	}
}

// stopZoom cancels the old target before another command or gesture takes over.
func (sc *scrollState) stopZoom() {
	sc.zoomRun++
	if sc.zoomFrame.Truthy() {
		js.Global().Call("cancelAnimationFrame", sc.zoomFrame)
		sc.zoomFrame = js.Undefined()
	}
	if !sc.zoomStep.IsUndefined() {
		sc.zoomStep.Release()
		sc.zoomStep = js.Func{}
	}
}

// zoomEnded springs a pinch back within the limits.
func (s *surface) zoomEnded(v *view) {
	if target := v.limitZoom(v.sc.zoom, false); math.Abs(target-v.sc.zoom) > 1e-3 {
		s.zoomCommand(v, &driver.ZoomRequest{Scale: float32(target)}, true)
	}
}

// zoomCommand zooms v to r.Scale with content point r.Center, or the one
// in the middle now, in the middle of the viewport.
func (s *surface) zoomCommand(v *view, r *driver.ZoomRequest, animated bool) {
	if v.sc == nil || !v.sc.config.Zooms() {
		return
	}
	sc := v.sc
	sc.stopZoom()
	target := v.limitZoom(float64(r.Scale), false)
	fx, fy := float64(v.size.Width)/2, float64(v.size.Height)/2
	px, py := v.contentPoint(fx, fy)
	cx, cy := px, py
	if r.Center != nil {
		cx, cy = float64(r.Center.X), float64(r.Center.Y)
	}
	if !animated {
		s.zoomContent(v, target, cx, cy, fx, fy)
		return
	}
	if target == sc.zoom && cx == px && cy == py {
		// The initial configuration often keeps the current zoom and center.
		s.zoomContent(v, target, cx, cy, fx, fy)
		return
	}
	z0, start := v.sc.zoom, now()
	run := sc.zoomRun
	sc.zoomStep = js.FuncOf(func(_ js.Value, args []js.Value) any {
		sc.zoomFrame = js.Undefined()
		t := min((args[0].Float()-start)/250, 1)
		k := 1 - math.Pow(1-t, 3)
		if s.view(v.id) == v {
			s.zoomContent(v, z0+(target-z0)*k, px+(cx-px)*k, py+(cy-py)*k, fx, fy)
		}
		// A scroll handler can replace this animation while its event runs.
		if sc.zoomRun != run {
			return nil
		}
		if t < 1 && s.view(v.id) == v {
			sc.zoomFrame = js.Global().Call("requestAnimationFrame", sc.zoomStep)
		} else {
			sc.zoomStep.Release()
			sc.zoomStep = js.Func{}
		}
		return nil
	})
	sc.zoomFrame = js.Global().Call("requestAnimationFrame", sc.zoomStep)
}

// scrollWheelZoom zooms a zoomable view with Ctrl and the wheel, as
// browsers send trackpad pinches.
func (s *surface) scrollWheelZoom(v *view, e js.Value) {
	c := &v.sc.config
	if !e.Get("ctrlKey").Bool() || !c.Zooms() || c.NoPinchZoom {
		return
	}
	e.Call("preventDefault")
	e.Call("stopPropagation")
	v.sc.stopZoom()
	fx, fy := v.localPoint(e.Get("clientX").Float(), e.Get("clientY").Float())
	cx, cy := v.contentPoint(fx, fy)
	s.zoomContent(v, v.limitZoom(v.sc.zoom*math.Exp(-e.Get("deltaY").Float()/100), false), cx, cy, fx, fy)
}
