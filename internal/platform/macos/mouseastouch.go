//go:build darwin && !ios

package macos

import (
	"time"

	"github.com/ebitengine/purego/objc"

	"github.com/nsgo-dev/nsgo/internal/driver"
	"github.com/nsgo-dev/nsgo/internal/platform/apple"
	"github.com/nsgo-dev/nsgo/internal/platform/scrollbar"
)

// The mouse as a touchscreen's finger (driver.ItemMouseAsTouch). While mouseAsTouch, the left button's press is a touch's finger (finger.Fingers.TouchDown under mouseTouchKey) rather than the mouse's finger 0, and reports no left mouse button; a drag that moves past scrollbar.TouchSlop along a scroll view under it drags that view as a trackpad gesture does, taking the press, and let go it glides, snaps or springs back; it selects no text and pans as a touch; and the mouse hovers nothing. The other buttons, the wheel and trackpads stay the mouse's. Every surface shares the setting, which the main thread alone touches.
var mouseAsTouch bool

// mouseTouchKey is the touch key the left button's finger is known by while it is a touch.
const mouseTouchKey = ^uintptr(0)

// touchDrag is the left button's touch that may drag a scroll view: the views under it that scroll, innermost first, where it went down in the surface, and the view that took it with its drag and where the touch last moved it.
type touchDrag struct {
	scrolls []*view
	down    driver.Point
	start   time.Time
	taken   *view
	drag    *scrollbar.TouchDrag
	at      driver.Point
}

// setMouseAsTouch turns the mouse into a touch, or back, on every surface, ending the touch the left button holds and the hovers the mouse made.
func setMouseAsTouch(on bool) {
	if mouseAsTouch == on {
		return
	}
	mouseAsTouch = on
	for s := range surfaces {
		s.endMouseTouch(0)
		if !on {
			continue
		}
		for _, v := range s.views {
			if v == nil || !v.over {
				continue
			}
			v.over = false
			if v.viewStyle().Interaction != nil && !v.disabled {
				v.restyleWith(true)
			}
			v.mouse(driver.EventMouseLeave, 0)
		}
	}
}

// surfacePoint is event's location in the surface's points.
func (s *surface) surfacePoint(event objc.ID) driver.Point {
	p := objc.Send[apple.CGPoint](s.native, selConvertPoint, eventLocation(event), objc.ID(0))
	return driver.Point{X: driver.Points(p.X), Y: driver.Points(p.Y)}
}

// mouseTouchDown starts the left button's touch at event's location, when the mouse is a touch, following it for the scroll views under it.
func (s *surface) mouseTouchDown(event objc.ID) {
	s.mouseTouch = mouseAsTouch
	s.touchDrag = nil
	if s.mouseTouch {
		s.touchDrag = &touchDrag{scrolls: s.scrollsAt(event), down: s.surfacePoint(event), start: time.Now()}
	}
}

// mouseTouchDragged follows the left button's touch to event's location; it reports whether a scroll view has the touch, which takes the drag from the views.
func (s *surface) mouseTouchDragged(event objc.ID) bool {
	d := s.touchDrag
	if !s.mouseTouch || d == nil {
		return false
	}
	at, now := s.surfacePoint(event), time.Now()
	if d.taken == nil {
		for _, v := range d.scrolls {
			if !s.alive(v) || v.sc.config.Behavior.NoScroll || v.zooms() {
				continue
			}
			drag, state := scrollbar.NewTouchDrag(d.down, d.start), v.touchView()
			if !drag.Claims(&state, at) {
				continue
			}
			// The content moves against the finger.
			var ask driver.Point
			scrollbar.SetAlong(&v.sc.config, &ask, scrollbar.Along(&v.sc.config, d.down)-scrollbar.Along(&v.sc.config, at))
			if !v.canScroll(ask.X, ask.Y) && !v.canBounce(ask.X, ask.Y) {
				continue
			}
			d.taken, d.drag, d.at = v, drag, at
			s.takeMouseTouch(event)
			v.wheelBegin()
			break
		}
		if d.taken == nil {
			return false
		}
	}
	v := d.taken
	if !s.alive(v) {
		return true
	}
	state := v.touchView()
	d.drag.Move(&state, at, now)
	// wheelBy stretches the view past its edges itself.
	by := scrollbar.Along(state.Config, d.at) - scrollbar.Along(state.Config, at)
	d.at = at
	v.wheelBy(by, by, mediaTime())
	return true
}

// touchView is what the left button's touch on v moves it by.
func (v *view) touchView() scrollbar.TouchView {
	return scrollbar.TouchView{Config: &v.sc.config, Offset: v.sc.at, Frame: v.frame.Size, Content: v.sc.content, Zoom: v.sc.zoom, Refreshing: v.sc.refreshing}
}

// takeMouseTouch gives the left button's touch to the scroll view that drags: its finger is cancelled, and the press and the pan it began end.
func (s *surface) takeMouseTouch(event objc.ID) {
	s.touch(event, func(s *surface, p driver.Point) (driver.Event, bool) {
		return s.mouse.TouchCancel(mouseTouchKey, p)
	})
	for _, v := range s.views {
		if v == nil || !v.pressing.Swap(false) {
			continue
		}
		if v.viewStyle().Interaction != nil && !v.disabled {
			v.restyleWith(true)
		}
		v.longFired.Store(true)
		v.pressed(driver.EventPressUp)
	}
	s.pan = nil
}

// mouseTouchUp lets the left button's touch go; it reports whether a scroll view had it, which then glides, snaps or springs back, so the release goes to no view.
func (s *surface) mouseTouchUp() bool {
	d := s.touchDrag
	s.mouseTouch, s.touchDrag = false, nil
	if d == nil || d.taken == nil {
		return false
	}
	if s.alive(d.taken) {
		velocity := d.drag.Velocity(time.Now())
		d.taken.touchRelease(float32(scrollbar.Along(&d.taken.sc.config, velocity)))
	}
	return true
}

// endMouseTouch ends the left button's touch, cancelling its finger with event, or with none.
func (s *surface) endMouseTouch(event objc.ID) {
	if !s.mouseTouch {
		return
	}
	if d := s.touchDrag; d != nil && d.taken != nil && s.alive(d.taken) {
		d.taken.touchRelease(0)
	}
	s.mouseTouch, s.touchDrag = false, nil
	if p, down := s.mouse.TouchAt(mouseTouchKey); down {
		if ev, ok := s.mouse.TouchCancel(mouseTouchKey, p); ok {
			s.engine.Dispatch(ev)
		}
	}
}

// fingerDown, fingerMove and fingerUp report the left button at p as the mouse's finger 0, or as a touch's finger while it is a touch.
func (s *surface) fingerDown(p driver.Point) (driver.Event, bool) {
	if s.mouseTouch {
		return s.mouse.TouchDown(mouseTouchKey, s.listensTouches(), p)
	}
	return s.mouse.Down(s.listensTouches(), p)
}

func (s *surface) fingerMove(p driver.Point) (driver.Event, bool) {
	if _, down := s.mouse.TouchAt(mouseTouchKey); down {
		return s.mouse.TouchMove(mouseTouchKey, p)
	}
	return s.mouse.Move(p)
}

func (s *surface) fingerUp(p driver.Point) (driver.Event, bool) {
	if _, down := s.mouse.TouchAt(mouseTouchKey); down {
		return s.mouse.TouchUp(mouseTouchKey, p)
	}
	return s.mouse.Up(p)
}

// pointerKind is the kind of pointing device the left button's drag is: a touch while the mouse is one.
func (s *surface) pointerKind() driver.PointerKind {
	if s.mouseTouch {
		return driver.PointerTouch
	}
	return driver.PointerMouse
}

// touchRelease lets a touch's drag of the view go at velocity, in points per millisecond along its axis: past an edge it springs back, a snapping view snaps, and otherwise it glides on by its deceleration.
func (v *view) touchRelease(velocity float32) {
	s := v.sc
	if s.phase.kind != wheeling {
		return
	}
	s.phase = scrollPhase{}
	v.emit(driver.EventScrollDragEnd)
	v.pulledToRefresh()
	pos := v.goal()
	lo, hi := v.limits()
	b := &s.config.Behavior
	if pos < lo-0.5 || pos > hi+0.5 || b.Snaps() || velocity == 0 {
		v.release(velocity, 0)
		return
	}
	to := min(max(driver.Projected(pos, velocity, b.Deceleration()), lo), hi)
	d := scrollbar.SnapDuration(to-pos, velocity)
	if d > 0 {
		v.emit(driver.EventMomentumStart)
	}
	v.animateTo(to, d, d > 0, true)
	s.phase.user = s.phase.kind == easing
}
