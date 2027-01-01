//go:build js && wasm

package web

import (
	"strconv"
	"syscall/js"

	"github.com/nsgo-dev/nsgo/internal/driver"
	"github.com/nsgo-dev/nsgo/internal/platform/scrollbar"
	"github.com/nsgo-dev/nsgo/internal/platform/webstyle"
)

// Scroll bars are NSGo's own, as on macOS and Windows, not the browser's,
// which the page hides: each scroll view and multiline field draws macOS's
// overlay indicator (scrollbar.Bar.Indicator) as its macOS backend does.
// It shows while the user moves the view or the mouse moves along its edge,
// within its GrabWidth, holds IndicatorHold and fades in IndicatorFade. While it shows, a press
// within GrabWidth of the edge and barSlop of the thumb's ends takes the thumb
// and drags it by the pointer's moves; a press elsewhere, or on a faded bar,
// is the content's (#3089). A scroll view's bar lies in a sticky layer pinned to
// its viewport, so it moves with the browser's scrolling in step with the
// compositor; a field's lies over its textarea.

// barSlop is how far past the thumb's ends a press still takes it, as it is
// thinner than a pointer is precise.
const barSlop driver.Points = 4

// barCSS keeps the bars' z-index within their own view, so what covers the
// view covers its bar and takes the presses there.
const barCSS = `.nsgo-scroll { isolation: isolate; }
.nsgo-scroll, .nsgo-no-bar { scrollbar-width: none; }
.nsgo-scroll::-webkit-scrollbar, .nsgo-no-bar::-webkit-scrollbar { display: none; }
.nsgo-bar-pin { position: sticky; top: 0; left: 0; width: 0; height: 0; visibility: visible; z-index: 2147483000; }
.nsgo-bar-field { position: absolute; pointer-events: none; }
.nsgo-bar-thumb { position: absolute; opacity: 0; pointer-events: none; }
.nsgo-bar-grab { position: absolute; pointer-events: none; touch-action: none; cursor: default; }`

// webBar is a view's scroll bar: thumb, what shows, and grab, the box
// around it that takes a press while it shows.
type webBar struct {
	layer, thumb, grab js.Value
	// thumbAt and grabAt are the rectangles placed, so a move that keeps
	// them writes nothing.
	thumbAt, grabAt driver.Bounds
	color           string
	// on is set while it shows; hidden is set once faded or hidden with
	// display: none so it contributes no scrollable overflow; shown is when
	// it last showed, in ms.
	on        bool
	hidden    bool
	shown     float64
	timer     js.Value
	fade      js.Func
	hideTimer js.Value
	hideFn    js.Func
	drag      *barDrag
}

// barDrag is the mouse dragging a thumb: from where the pointer took it
// along the axis and the offset then; the content moves span while the
// thumb travels.
type barDrag struct {
	from, start, span, travel driver.Points
	virtual                   bool
	vStart, vSpan, vAt        float64
}

// barStyle adds barCSS to the page once.
func (s *surface) barStyle() {
	if !s.barCSS {
		s.barCSS = true
		pageStyle(s.doc, "nsgo-bar", barCSS)
	}
}

// onThumb reports whether el is a shown bar's thumb, whose presses are the
// bar's alone.
func onThumb(el js.Value) bool {
	return el.Get("classList").Call("contains", "nsgo-bar-grab").Bool()
}

// barGeometry returns v's bar in its viewport, or false when it has none:
// a scroll view's along its axis, or a multiline field's.
func (s *surface) barGeometry(v *view) (scrollbar.Bar, bool) {
	if sc := v.sc; sc != nil {
		if sc.config.HideIndicator || sc.config.Behavior.NoScroll {
			return scrollbar.Bar{}, false
		}
		b := v.border
		geom := scrollbar.Bar{Horizontal: sc.config.Horizontal, RTL: s.rtl,
			Frame:         driver.Size{Width: v.size.Width - b.Left - b.Right, Height: v.size.Height - b.Top - b.Bottom},
			Content:       sc.extent,
			Offset:        driver.Point{X: driver.Points(v.el.Get("scrollLeft").Float()), Y: driver.Points(v.el.Get("scrollTop").Float())},
			VirtualTotal:  sc.config.VirtualTotal,
			VirtualOrigin: sc.config.VirtualOrigin,
			BarInset:      sc.config.Behavior.BarInset(),
		}
		if v.bar != nil && v.bar.drag != nil && v.bar.drag.virtual {
			geom.VirtualAt, geom.HasVirtualAt = v.bar.drag.vAt, true
		}
		return geom, true
	}
	in := v.input
	if in == nil || in.config == nil || !in.config.Multiline || in.config.HideIndicator || !v.inner.Truthy() {
		return scrollbar.Bar{}, false
	}
	el := v.inner
	frame := driver.Size{Width: driver.Points(el.Get("clientWidth").Float()), Height: driver.Points(el.Get("clientHeight").Float())}
	return scrollbar.Bar{RTL: s.rtl, Frame: frame,
		Content: driver.Size{Width: frame.Width, Height: driver.Points(el.Get("scrollHeight").Float())},
		Offset:  driver.Point{Y: driver.Points(el.Get("scrollTop").Float())},
	}, true
}

// barPoint returns client point x, y in v's viewport, the bar's space.
func (v *view) barPoint(x, y float64) driver.Point {
	if v.sc != nil {
		x, y = clientPoint(v.el, x, y)
		return driver.Point{X: driver.Points(x) - v.border.Left, Y: driver.Points(y) - v.border.Top}
	}
	x, y = clientPoint(v.inner, x, y)
	return driver.Point{X: driver.Points(x), Y: driver.Points(y)}
}

// along returns p's and offset's coordinates along the bar's axis.
func along(geom scrollbar.Bar, p, offset driver.Point) (driver.Points, driver.Points) {
	if geom.Horizontal {
		return p.X, offset.X
	}
	return p.Y, offset.Y
}

// makeBar makes v's bar's elements the first time it shows.
func (s *surface) makeBar(v *view) *webBar {
	if v.bar != nil {
		return v.bar
	}
	s.barStyle()
	b := &webBar{timer: js.Undefined(), hideTimer: js.Undefined()}
	v.bar = b
	b.layer = s.doc.Call("createElement", "div")
	if v.sc != nil {
		b.layer.Set("className", "nsgo-bar-pin")
		v.sc.spacer.Call("appendChild", b.layer)
	} else {
		b.layer.Set("className", "nsgo-bar-field")
		v.el.Call("appendChild", b.layer)
	}
	b.thumb = s.doc.Call("createElement", "div")
	b.thumb.Set("className", "nsgo-bar-thumb")
	b.grab = s.doc.Call("createElement", "div")
	b.grab.Set("className", "nsgo-bar-grab")
	b.layer.Call("appendChild", b.thumb)
	b.layer.Call("appendChild", b.grab)
	v.listeners.on(b.grab, "pointerdown", func(e js.Value) { s.barDown(v, e) })
	v.listeners.on(b.grab, "pointermove", func(e js.Value) { s.barMove(v, e) })
	v.listeners.on(b.grab, "pointerup", func(js.Value) { s.barUp(v) })
	v.listeners.on(b.grab, "pointercancel", func(js.Value) { s.barUp(v) })
	// Nor is the click that ends its press the views' around it.
	v.listeners.on(b.grab, "click", func(e js.Value) { e.Call("stopPropagation") })
	b.fade = js.FuncOf(func(js.Value, []js.Value) any {
		b.timer = js.Undefined()
		if s.view(v.id) == v {
			s.fadeBar(v)
		}
		return nil
	})
	b.hideFn = js.FuncOf(func(js.Value, []js.Value) any {
		b.hideTimer = js.Undefined()
		if s.view(v.id) == v && !b.on {
			s.collapseBar(b)
		}
		return nil
	})
	return b
}

// collapseBar takes a faded or hidden bar's thumb and grab elements out of
// layout so they hold no scrollable overflow when the scroll view shrinks.
func (s *surface) collapseBar(b *webBar) {
	if b.hidden {
		return
	}
	b.hidden = true
	b.thumb.Get("style").Set("display", "none")
	b.grab.Get("style").Set("display", "none")
}

// placeBar moves v's bar to where v is scrolled, shown or faded, and takes
// it away when there is nothing to scroll; it reports whether there is a
// bar.
func (s *surface) placeBar(v *view) bool {
	geom, ok := s.barGeometry(v)
	var thumb driver.Bounds
	if ok {
		thumb, _, ok = geom.Indicator()
	}
	if !ok {
		s.hideBar(v)
		return false
	}
	b := s.makeBar(v)
	if v.sc == nil {
		el := v.inner
		setStyle(b.layer, map[string]string{
			"left": webstyle.Px(driver.Points(el.Get("offsetLeft").Float())), "top": webstyle.Px(driver.Points(el.Get("offsetTop").Float())),
			"width": webstyle.Px(geom.Frame.Width), "height": webstyle.Px(geom.Frame.Height),
		})
	}
	// The grab box: GrabWidth across from the edge, the thumb and barSlop
	// each way along it, within the viewport, less the bar's inset.
	f, across, in := geom.Frame, geom.GrabWidth(), geom.BarInset
	var grab driver.Bounds
	if geom.Horizontal {
		x := max(thumb.Origin.X-barSlop, in.Left)
		grab = driver.Bounds{Origin: driver.Point{X: x, Y: f.Height - in.Bottom - across},
			Size: driver.Size{Width: min(thumb.Origin.X+thumb.Size.Width+barSlop, f.Width-in.Right) - x, Height: across}}
	} else {
		y := max(thumb.Origin.Y-barSlop, in.Top)
		grab = driver.Bounds{Origin: driver.Point{X: f.Width - in.Right - across, Y: y},
			Size: driver.Size{Width: across, Height: min(thumb.Origin.Y+thumb.Size.Height+barSlop, f.Height-in.Bottom) - y}}
		if geom.RTL {
			grab.Origin.X = in.Left
		}
	}
	if b.hidden && !b.on {
		return true
	}
	if grab != b.grabAt {
		if b.grabAt == (driver.Bounds{}) {
			b.grab.Get("style").Set("display", "")
		}
		b.grabAt = grab
		setStyle(b.grab, boundsStyle(grab))
	}
	if thumb != b.thumbAt {
		if b.thumbAt == (driver.Bounds{}) {
			b.thumb.Get("style").Set("display", "")
		}
		b.thumbAt = thumb
		style := boundsStyle(thumb)
		style["border-radius"] = webstyle.Px(min(thumb.Size.Width, thumb.Size.Height) / 2)
		setStyle(b.thumb, style)
	}
	return true
}

func boundsStyle(r driver.Bounds) map[string]string {
	return map[string]string{"left": webstyle.Px(r.Origin.X), "top": webstyle.Px(r.Origin.Y),
		"width": webstyle.Px(r.Size.Width), "height": webstyle.Px(r.Size.Height)}
}

// showBar shows v's bar now and fades it once v stops moving and the
// pointer leaves its edge, as macOS's does: IndicatorHold at full, then
// IndicatorFade to nothing. A held thumb stays until it is let go.
func (s *surface) showBar(v *view) {
	if b := v.bar; b != nil {
		if b.hideTimer.Truthy() {
			js.Global().Call("clearTimeout", b.hideTimer)
			b.hideTimer = js.Undefined()
		}
		if b.hidden {
			b.hidden = false
			b.thumb.Get("style").Set("display", "")
			b.grab.Get("style").Set("display", "")
		}
	}
	if !s.placeBar(v) {
		return
	}
	b := v.bar
	b.shown = now()
	color := "rgba(0,0,0,0.45)"
	if s.shownDark() {
		color = "rgba(255,255,255,0.55)"
	}
	if color != b.color {
		b.color = color
		setStyle(b.thumb, map[string]string{"background": color})
	}
	if !b.on {
		b.on = true
		setStyle(b.thumb, map[string]string{"transition": "none", "opacity": "1"})
		b.grab.Get("style").Set("pointerEvents", "auto")
	}
	if !b.timer.Truthy() {
		b.timer = js.Global().Call("setTimeout", b.fade, scrollbar.IndicatorHold.Milliseconds())
	}
}

// fadeBar fades v's bar once it has been still for IndicatorHold.
func (s *surface) fadeBar(v *view) {
	b := v.bar
	if !b.on {
		return
	}
	hold := float64(scrollbar.IndicatorHold.Milliseconds())
	if wait := hold - (now() - b.shown); b.drag != nil || wait > 0 {
		if b.drag != nil {
			wait = hold
		}
		b.timer = js.Global().Call("setTimeout", b.fade, max(wait, 1))
		return
	}
	b.on = false
	setStyle(b.thumb, map[string]string{
		"transition": "opacity " + strconv.FormatInt(scrollbar.IndicatorFade.Milliseconds(), 10) + "ms linear", "opacity": "0"})
	// A fading bar leaves presses to the content beneath.
	b.grab.Get("style").Set("pointerEvents", "none")
	if b.hideTimer.Truthy() {
		js.Global().Call("clearTimeout", b.hideTimer)
	}
	b.hideTimer = js.Global().Call("setTimeout", b.hideFn, scrollbar.IndicatorFade.Milliseconds())
}

// hideBar takes v's bar away at once, for a view with nothing to scroll or
// no indicator.
func (s *surface) hideBar(v *view) {
	b := v.bar
	if b == nil {
		return
	}
	if b.hideTimer.Truthy() {
		js.Global().Call("clearTimeout", b.hideTimer)
		b.hideTimer = js.Undefined()
	}
	if b.on {
		b.on = false
		setStyle(b.thumb, map[string]string{"transition": "none", "opacity": "0"})
		b.grab.Get("style").Set("pointerEvents", "none")
	}
	b.thumbAt = driver.Bounds{}
	b.grabAt = driver.Bounds{}
	s.collapseBar(b)
}

// stop cancels the bar's fade and releases its callback, for a view being
// deleted.
func (b *webBar) stop() {
	if b.timer.Truthy() {
		js.Global().Call("clearTimeout", b.timer)
		b.timer = js.Undefined()
	}
	if b.hideTimer.Truthy() {
		js.Global().Call("clearTimeout", b.hideTimer)
		b.hideTimer = js.Undefined()
	}
	if !b.fade.IsUndefined() {
		b.fade.Release()
		b.fade = js.Func{}
	}
	if !b.hideFn.IsUndefined() {
		b.hideFn.Release()
		b.hideFn = js.Func{}
	}
}

// hoverBar shows v's bar while the mouse moves along its edge, within its
// GrabWidth, as macOS's does.
func (s *surface) hoverBar(v *view, e js.Value) {
	if e.Get("pointerType").String() != "mouse" || v.bar != nil && v.bar.drag != nil {
		return
	}
	geom, ok := s.barGeometry(v)
	if !ok {
		return
	}
	if _, _, ok := geom.Indicator(); !ok {
		return
	}
	if geom.OnEdge(v.barPoint(e.Get("clientX").Float(), e.Get("clientY").Float())) {
		s.showBar(v)
	}
}

// barDown starts the mouse dragging v's thumb.
func (s *surface) barDown(v *view, e js.Value) {
	b := v.bar
	geom, ok := s.barGeometry(v)
	if e.Get("button").Int() != 0 || !ok {
		return
	}
	_, travel, ok := geom.Indicator()
	if !ok {
		return
	}
	// The press is the bar's, not the views' under it.
	e.Call("preventDefault")
	e.Call("stopPropagation")
	at, start := along(geom, v.barPoint(e.Get("clientX").Float(), e.Get("clientY").Float()), geom.Offset)
	if geom.VirtualTotal > 0 {
		frame := float64(geom.Frame.Height)
		if geom.Horizontal {
			frame = float64(geom.Frame.Width)
		}
		vSpan := max(geom.VirtualTotal-frame, 0)
		vStart := min(max(geom.VirtualOrigin+float64(start), 0), vSpan)
		b.drag = &barDrag{from: at, travel: travel, virtual: true, vStart: vStart, vSpan: vSpan, vAt: vStart}
	} else {
		_, span := along(geom, driver.Point{}, driver.Point{X: geom.Content.Width - geom.Frame.Width, Y: geom.Content.Height - geom.Frame.Height})
		b.drag = &barDrag{from: at, start: start, span: span, travel: travel}
	}
	b.grab.Call("setPointerCapture", e.Get("pointerId"))
	if sc := v.sc; sc != nil {
		sc.smooth = nil
		s.dropEase(v)
		s.dropGlide(v)
		s.interruptMomentum(v)
		sc.bar = true
		s.scrollEvent(v, driver.EventScrollDragStart)
	} else if v.input != nil {
		s.dropGlide(v)
	}
	s.showBar(v)
}

// barMove follows the thumb dragged: the content moves the other way, so
// the thumb follows the pointer.
func (s *surface) barMove(v *view, e js.Value) {
	b := v.bar
	d := b.drag
	if d == nil {
		return
	}
	geom, ok := s.barGeometry(v)
	if !ok || d.travel <= 0 {
		return
	}
	at, _ := along(geom, v.barPoint(e.Get("clientX").Float(), e.Get("clientY").Float()), driver.Point{})
	if d.virtual {
		target := min(max(d.vStart+float64(at-d.from)*d.vSpan/float64(d.travel), 0), d.vSpan)
		d.vAt = target
		s.showBar(v)
		if v.sc != nil {
			s.engine.Dispatch(driver.Event{Kind: driver.EventVirtualScroll, ID: v.id, VirtualOffset: target, Count: v.sc.applied})
		}
		return
	}
	to := float64(min(max(d.start+(at-d.from)*d.span/d.travel, 0), d.span))
	switch {
	case v.sc == nil:
		v.inner.Set("scrollTop", to)
	case geom.Horizontal:
		v.el.Set("scrollLeft", to)
	default:
		v.el.Set("scrollTop", to)
	}
	s.showBar(v)
}

// barUp lets the thumb go: it fades from now, and the scroll ends where it
// was dragged.
func (s *surface) barUp(v *view) {
	b := v.bar
	if b.drag == nil {
		return
	}
	b.drag = nil
	b.shown = now()
	s.placeBar(v)
	if sc := v.sc; sc != nil && s.view(v.id) == v {
		sc.bar = false
		s.scrollEvent(v, driver.EventScrollDragEnd)
		s.ownEnd(v)
	}
}
