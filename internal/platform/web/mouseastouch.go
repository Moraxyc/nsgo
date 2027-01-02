//go:build js && wasm

package web

import (
	"slices"
	"syscall/js"
	"time"

	"github.com/nsgo-dev/nsgo/internal/driver"
	"github.com/nsgo-dev/nsgo/internal/platform/scrollbar"
)

// The mouse as a touchscreen's finger (driver.ItemMouseAsTouch). While mouseAsTouch, the mouse's primary button pans as a touch and its drag that moves past scrollbar.TouchSlop along a scroll view under it scrolls that view, as a finger's does, gliding on by its deceleration once let go; the mouse hovers nothing. Its presses are fingers already, as every pointer's are (touch.go). The other buttons and the wheel stay the mouse's. The page has one surface's worth of input at a time, so the setting is the page's.
var mouseAsTouch bool

// mouseDrag is the mouse's touch that may drag a scroll view: the views under it that scroll, innermost first, where it went down, and the view that took it with where that view was then.
type mouseDrag struct {
	pointer      int
	scrolls      []*view
	downX, downY float64
	taken        *view
	from         [2]float64
	speed        scrollbar.Velocity
	start        time.Time
}

// setMouseAsTouch turns the mouse into a touch, or back.
func setMouseAsTouch(on bool) {
	mouseAsTouch = on
}

// isMouseTouch reports whether pointer event e is the mouse's while it is a touch.
func isMouseTouch(e js.Value) bool {
	return mouseAsTouch && e.Get("pointerType").String() == "mouse"
}

// hoversMouse reports whether pointer event e may hover: not the mouse's while it is a touch.
func hoversMouse(e js.Value) bool { return !isMouseTouch(e) }

// pointerKindOfEvent is the kind of pointing device pointer event e came from: a touch for the mouse while it is one.
func pointerKindOfEvent(e js.Value) driver.PointerKind {
	if isMouseTouch(e) {
		return driver.PointerTouch
	}
	return pointerKindOf(e.Get("pointerType").String())
}

// listenMouseTouch follows the mouse's touch for the scroll views it drags, before the views below hear its moves.
func (s *surface) listenMouseTouch(ls *listeners) {
	for _, name := range []string{"pointerdown", "pointermove", "pointerup", "pointercancel"} {
		ls.add(s.host, name, true, s.mouseTouch)
	}
}

// mouseTouch follows pointer event e of the mouse's touch.
func (s *surface) mouseTouch(e js.Value) {
	id := e.Get("pointerId").Int()
	// A drag begun as a touch ends as one, though the mouse became a mouse again meanwhile.
	if held := s.mouseDrag != nil && s.mouseDrag.pointer == id; !held && !isMouseTouch(e) {
		return
	}
	x, y := e.Get("clientX").Float(), e.Get("clientY").Float()
	switch e.Get("type").String() {
	case "pointerdown":
		if e.Get("button").Int() != 0 {
			return
		}
		d := &mouseDrag{pointer: id, downX: x, downY: y, start: time.Now()}
		for el := e.Get("target"); el.Truthy() && !el.Equal(s.host); el = el.Get("parentElement") {
			if editing(el) {
				return
			}
			if v := s.viewOf(el); v != nil && v.kind == driver.KindScroll && v.sc != nil && !v.sc.config.Behavior.NoScroll && v.sc.zoom == 1 {
				// A finger catches a glide.
				s.dropGlide(v)
				d.scrolls = append(d.scrolls, v)
			}
		}
		s.mouseDrag = d
		d.speed.Add(0, driver.Point{X: driver.Points(x), Y: driver.Points(y)})
	case "pointermove":
		d := s.mouseDrag
		if d == nil || d.pointer != id {
			return
		}
		d.speed.Add(time.Since(d.start), driver.Point{X: driver.Points(x), Y: driver.Points(y)})
		if d.taken == nil && !s.takeMouseDrag(d, x, y) {
			return
		}
		e.Call("preventDefault")
		e.Call("stopPropagation")
		v := d.taken
		if v.sc.config.Horizontal {
			v.el.Set("scrollLeft", d.from[0]-(x-d.downX))
		} else {
			v.el.Set("scrollTop", d.from[1]-(y-d.downY))
		}
	default:
		d := s.mouseDrag
		if d == nil || d.pointer != id {
			return
		}
		s.mouseDrag = nil
		v := d.taken
		if v == nil {
			return
		}
		e.Call("stopPropagation")
		if e.Get("type").String() == "pointercancel" || s.motionReduced() {
			s.scrollEvent(v, driver.EventScrollDragEnd)
			return
		}
		// The content glides on against the finger, as far as the view's deceleration carries it.
		vx, vy := d.speed.Speed()
		speed := -float64(vy)
		if v.sc.config.Horizontal {
			speed = -float64(vx)
		}
		far := float64(driver.Projected(0, float32(speed), v.sc.config.Behavior.Deceleration()))
		s.scrollEvent(v, driver.EventScrollDragEnd)
		to := scroller{v: v, el: v.el, horizontal: v.sc.config.Horizontal}
		if v.sc.config.Horizontal {
			s.glide(to, far, 0, true)
		} else {
			s.glide(to, 0, far, true)
		}
	}
}

// takeMouseDrag gives the mouse's touch, now at (x, y), to the innermost scroll view under it that moves along the drag, once the drag passes the slop, and reports whether one took it: the touch's finger is cancelled and the views hear no more of it.
func (s *surface) takeMouseDrag(d *mouseDrag, x, y float64) bool {
	dx, dy := x-d.downX, y-d.downY
	for _, v := range d.scrolls {
		along, across := dy, dx
		if v.sc.config.Horizontal {
			along, across = dx, dy
		}
		if abs(along) < float64(scrollbar.TouchSlop) || abs(along) < abs(across) || !(scroller{v: v, el: v.el, horizontal: v.sc.config.Horizontal}.canScroll(-along)) {
			continue
		}
		d.taken = v
		d.downX, d.downY = x, y
		d.from = [2]float64{v.el.Get("scrollLeft").Float(), v.el.Get("scrollTop").Float()}
		s.cancelFinger(d.pointer)
		s.takePress(d.pointer)
		s.scrollEvent(v, driver.EventScrollDragStart)
		return true
	}
	return false
}

// cancelFinger reports the finger of pointer id taken away, as the browser takes a pointer it scrolls with.
func (s *surface) cancelFinger(id int) {
	f := &s.touch
	i := slices.IndexFunc(f.down, func(t driver.Touch) bool { return t.ID == id })
	if i < 0 {
		return
	}
	touches := slices.Clone(f.down)
	touches[i].Changed = true
	f.down = slices.Delete(f.down, i, i+1)
	ev := driver.Event{Kind: driver.EventTouch, Phase: driver.GestureCancelled, Touches: touches,
		Time: time.Duration(js.Global().Get("performance").Call("now").Float() * float64(time.Millisecond))}
	s.captureTouches(&ev)
	s.engine.Dispatch(ev)
}

func abs(f float64) float64 {
	if f < 0 {
		return -f
	}
	return f
}
