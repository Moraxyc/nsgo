//go:build ios

package ios

import (
	"slices"
	"time"

	"github.com/ebitengine/purego/objc"

	"github.com/nsgo-dev/nsgo/internal/driver"
	"github.com/nsgo-dev/nsgo/internal/platform/apple"
)

// Touches for the views that listen to them: a tracker on the surface
// sees every finger, as the views do, and reports it as core.EventTouch
// without recognizing anything. A scroll view that starts dragging
// cancels them, and the touch responder disables the pans of the scroll
// views around it.

var classTracker objc.Class

// fingers are the touches down, in order, with the ids reported.
type fingers struct {
	geometry     driver.TouchTracker
	root         objc.ID // the view whose NsgoTouchTracker owns down (s.native or a sheet modal's native)
	down         []objc.ID
	ids          []int
	next         int
	touching     bool
	blockView    *view // the touch responder blocking native scroll views, pans and sheet dismissal
	hold         int   // counts the holds waited for, so that a stale one does nothing
	holdFrom     driver.Point
	blocked      []objc.ID // the pan recognizers the responder disabled
	blockedSheet *view     // the presented sheet modal whose swipe dismissal is inhibited while blockView != nil
}

func registerTouches() {
	report := func(phase driver.GesturePhase) func(objc.ID, objc.SEL, objc.ID, objc.ID) {
		return func(self objc.ID, cmd objc.SEL, touches, event objc.ID) {
			apple.Super(self, cmd, touches, event)
			if root := self.Send(sel("view")); root != 0 {
				if v := views[root]; v != nil {
					v.surface.touched(root, phase, touches, event)
				}
			}
			if phase == driver.GestureEnded || phase == driver.GestureCancelled {
				failLifted(self, event)
			}
		}
	}
	no := func(objc.ID, objc.SEL, objc.ID) bool { return false }
	classTracker = register("NsgoTouchTracker", apple.Class("UIGestureRecognizer"), nil, []objc.MethodDef{
		{Cmd: sel("touchesBegan:withEvent:"), Fn: report(driver.GestureBegan)},
		{Cmd: sel("touchesMoved:withEvent:"), Fn: report(driver.GestureChanged)},
		{Cmd: sel("touchesEnded:withEvent:"), Fn: report(driver.GestureEnded)},
		{Cmd: sel("touchesCancelled:withEvent:"), Fn: report(driver.GestureCancelled)},
		// It recognizes nothing, so it holds no other recognizer back.
		{Cmd: sel("canPreventGestureRecognizer:"), Fn: no},
		{Cmd: sel("canBePreventedByGestureRecognizer:"), Fn: no},
	})
}

// failLifted fails the tracker once the last of its fingers lifts, so
// UIKit resets it. Left possible, it keeps tracking the touches' event,
// and iOS 27 then resets none of the recognizers that share a gesture
// subgraph with it: a scroll view's pan stays failed and never scrolls
// again.
func failLifted(tracker, event objc.ID) {
	down := false
	apple.ForEach(event.Send(sel("touchesForGestureRecognizer:"), tracker), func(t objc.ID) {
		if p := objc.Send[int](t, sel("phase")); p != touchEnded && p != touchCancelled {
			down = true
		}
	})
	if !down {
		tracker.Send(selSetState, stateFailed)
	}
}

// UITouchPhase values.
const (
	touchMoved     = 1
	touchEnded     = 3
	touchCancelled = 4
)

// addTracker puts the tracker on the surface.
func (s *surface) addTracker() {
	_ = addTouchTracker(s.native)
}

// addTouchTracker attaches a non-blocking NsgoTouchTracker to native and
// returns it (owned by native's gesture recognizers).
func addTouchTracker(native objc.ID) objc.ID {
	t := objc.ID(classTracker).Send(selAlloc).Send(sel("initWithTarget:action:"), objc.ID(0), objc.SEL(0))
	t.Send(sel("setCancelsTouchesInView:"), false)
	t.Send(sel("setDelaysTouchesEnded:"), false)
	native.Send(sel("addGestureRecognizer:"), t)
	t.Send(selRelease)
	return t
}

// clearTouchRoot forgets an active touch sequence anchored on root when that
// root view (such as a dismissed sheet modal) leaves the hierarchy.
func (s *surface) clearTouchRoot(root objc.ID) {
	f := &s.fingers
	if f.root != root {
		return
	}
	f.root = 0
	f.down = nil
	f.ids = nil
	f.touching = false
	// The fingers' end is no longer heard: what they held lets go here.
	f.hold++
	if f.blockView != nil {
		s.blockNative(nil)
	}
}

// touched reports the touches of phase that changed, with the others
// down, while a view listens. root is the tracker's view (s.native or a
// presented sheet modal's native view).
func (s *surface) touched(root objc.ID, phase driver.GesturePhase, touches, event objc.ID) {
	f := &s.fingers
	if s.engine == nil {
		return
	}
	if root == 0 {
		root = s.native
	}
	if phase == driver.GestureBegan && len(f.down) == 0 {
		f.root = root
		f.touching = s.listensTouches()
	} else if f.root == 0 {
		f.root = root
	}
	coordRoot := objc.ID(resolveTouchRoot(uintptr(f.root), uintptr(s.native)))
	var changed []objc.ID
	apple.ForEach(touches, func(t objc.ID) {
		changed = append(changed, t)
		if phase == driver.GestureBegan && !slices.Contains(f.down, t) {
			f.down = append(f.down, t)
			f.ids = append(f.ids, f.next)
			f.next++
		}
	})
	// The fingers are followed while nothing is reported too, after a
	// scroll view took them, so the next touch asks again.
	if f.touching {
		var out []driver.Touch
		var at float64
		for i, t := range f.down {
			p := objc.Send[apple.CGPoint](t, selLocationInView, coordRoot)
			at = objc.Send[float64](t, sel("timestamp"))
			c := slices.Contains(changed, t)
			lifted := c && (phase == driver.GestureEnded || phase == driver.GestureCancelled)
			touch := driver.Touch{ID: f.ids[i], PagePosition: driver.Point{X: driver.Points(p.X), Y: driver.Points(p.Y)},
				Changed: c, PointerState: s.touchState(t, !lifted, coordRoot)}
			if c && phase == driver.GestureChanged && event != 0 {
				touch.SetCoalesced(s.coalescedTouches(event, t, coordRoot))
			}
			out = append(out, touch)
		}
		ev := driver.Event{Kind: driver.EventTouch, Phase: phase, Touches: out,
			Time: time.Duration(at * float64(time.Second))}
		s.captureTouches(&ev, coordRoot)
		s.engine.Dispatch(ev)
		if phase == driver.GestureBegan && len(f.down) == 1 && s.brakes(&ev) {
			s.touchesTaken()
		} else {
			s.holdTouches(&ev)
		}
	}
	if phase == driver.GestureEnded || phase == driver.GestureCancelled {
		for _, t := range changed {
			if i := slices.Index(f.down, t); i >= 0 {
				f.down = slices.Delete(f.down, i, i+1)
				f.ids = slices.Delete(f.ids, i, i+1)
			}
		}
		if len(f.down) == 0 {
			f.root = 0
			if f.blockView != nil || len(f.blocked) > 0 || f.blockedSheet != nil {
				s.blockNative(nil)
			}
		}
	}
}

// brakes reports whether the finger of ev landed in a scroll view that glides, which stops it and has the finger from the start, as when it begins to drag. UIKit says it decelerates until then.
func (s *surface) brakes(ev *driver.Event) bool {
	if ev.TouchGeometry == nil {
		return false
	}
	leaf := s.views[ev.TouchGeometry.Targets[ev.Touches[0].ID]]
	if leaf == nil {
		return false
	}
	for n := leaf.native; n != 0; n = n.Send(selSuperview) {
		if v := views[n]; v != nil && v.native == n && v.sc != nil && (objc.Send[bool](n, sel("isDecelerating")) || s.handoffGlide == v.id) {
			return true
		}
	}
	return false
}

// touchesTaken cancels the touches a scroll view has, as it started dragging with them or they stopped its glide.
func (s *surface) touchesTaken() {
	f := &s.fingers
	if !f.touching || len(f.blocked) > 0 || f.blockedSheet != nil || len(f.down) == 0 {
		return
	}
	root := objc.ID(resolveTouchRoot(uintptr(f.root), uintptr(s.native)))
	var out []driver.Touch
	for i, t := range f.down {
		p := objc.Send[apple.CGPoint](t, selLocationInView, root)
		out = append(out, driver.Touch{ID: f.ids[i], PagePosition: driver.Point{X: driver.Points(p.X), Y: driver.Points(p.Y)},
			Changed: true, PointerState: s.touchState(t, false, root)})
	}
	f.touching = false
	f.hold++
	ev := driver.Event{Kind: driver.EventTouch, Phase: driver.GestureCancelled, Touches: out}
	s.captureTouches(&ev, root)
	s.engine.Dispatch(ev)
}

func (s *surface) captureTouches(e *driver.Event, root objc.ID) {
	root = objc.ID(resolveTouchRoot(uintptr(root), uintptr(s.native)))
	viewOf := func(native objc.ID) *view {
		for ; native != 0; native = native.Send(selSuperview) {
			if v := views[native]; v != nil && v.surface == s {
				return v
			}
			if native == root {
				break
			}
		}
		return nil
	}
	s.fingers.geometry.Capture(e, func(p driver.Point) driver.NodeID {
		native := root.Send(sel("hitTest:withEvent:"), apple.CGPoint{X: float64(p.X), Y: float64(p.Y)}, objc.ID(0))
		if v := viewOf(native); v != nil {
			return v.id
		}
		return 0
	}, func(id driver.NodeID) (driver.NodeID, driver.EventMask) {
		v := s.views[id]
		if v == nil {
			return 0, 0
		}
		var up driver.NodeID
		if v.native != root {
			if p := viewOf(v.native.Send(selSuperview)); p != nil {
				up = p.id
			}
		}
		return up, v.events
	}, func(id driver.NodeID, p driver.Point) (driver.Point, bool) {
		v := s.views[id]
		if v == nil {
			return driver.Point{}, false
		}
		layer, rootLayer := v.native.Send(selLayer), root.Send(selLayer)
		// UIView's conversion reads the model; layer presentations also include a running Core Animation keyframe or layout transition.
		if a, b := layer.Send(sel("presentationLayer")), rootLayer.Send(sel("presentationLayer")); a != 0 && b != 0 {
			layer, rootLayer = a, b
		}
		at := objc.Send[apple.CGPoint](layer, sel("convertPoint:fromLayer:"),
			apple.CGPoint{X: float64(p.X), Y: float64(p.Y)}, rootLayer)
		bounds := objc.Send[apple.CGRect](layer, selBounds)
		return driver.Point{X: driver.Points(at.X - bounds.Origin.X), Y: driver.Points(at.Y - bounds.Origin.Y)}, true
	})
}

// enclosingSheet returns the innermost presented sheet modal containing v.
func (s *surface) enclosingSheet(v *view) *view {
	if v == nil {
		return nil
	}
	for n := v.native; n != 0; n = n.Send(selSuperview) {
		if anc := views[n]; anc != nil && anc.native == n && anc.surface == s && anc.sheet != nil && !anc.sheet.gone {
			return anc
		}
	}
	return nil
}

// unblockSheet restores the swipe-to-dismiss setting of any sheet whose
// dismissal was temporarily inhibited by a touch responder.
func (s *surface) unblockSheet() {
	f := &s.fingers
	m := f.blockedSheet
	f.blockedSheet = nil
	if m != nil && m.sheet != nil && !m.sheet.gone {
		m.sheet.controller.Send(sel("setModalInPresentation:"), sheetModalInPresentation(m.modal.NoCloseOnSwipe, false))
	}
}

// holdTouches waits, as a lone finger goes down, for it to rest on each view around it that takes a held touch (driver.ViewProps.HoldDelay), and gives up as it moves, lifts or is joined. It is no press, so what the finger is on keeps its own.
func (s *surface) holdTouches(ev *driver.Event) {
	f := &s.fingers
	first := ev.Touches[0]
	d := driver.Point{X: first.PagePosition.X - f.holdFrom.X, Y: first.PagePosition.Y - f.holdFrom.Y}
	if ev.Phase == driver.GestureChanged && d.X*d.X+d.Y*d.Y <= driver.HoldSlop*driver.HoldSlop {
		return
	}
	f.hold++
	if ev.Phase != driver.GestureBegan || len(ev.Touches) != 1 || first.Pointer != driver.PointerTouch || ev.TouchGeometry == nil {
		return
	}
	f.holdFrom = first.PagePosition
	seq, leaf := f.hold, s.views[ev.TouchGeometry.Targets[first.ID]]
	if leaf == nil {
		return
	}
	for n := leaf.native; n != 0; n = n.Send(selSuperview) {
		v := views[n]
		if v == nil || v.native != n || v.surface != s {
			continue
		}
		if delay := v.viewProps().HoldDelay(); delay > 0 {
			time.AfterFunc(delay, func() {
				apple.OnMain(func() {
					if f.hold == seq && !s.closed && !s.ending && s.views[v.id] == v && (f.blockView == nil || v.inside(f.blockView)) {
						from := v.native
						if s.views[leaf.id] == leaf {
							from = leaf.native
						}
						s.block(v, from)
					}
				})
			})
		}
	}
}

// inside reports whether v is o or inside it.
func (v *view) inside(o *view) bool {
	return objc.Send[bool](v.native, sel("isDescendantOfView:"), o.native)
}

// keepsFrom reports whether the view that has the touch keeps it from v's pan.
func (f *fingers) keepsFrom(v *view) bool {
	return f.blockView != nil && f.blockView != v
}

// blockNative disables the pans of the scroll views, ancestor pan recognizers
// and enclosing sheet swipe dismissal around v, the touch responder, or
// enables them again with nil.
func (s *surface) blockNative(v *view) {
	if v == nil {
		s.block(nil, 0)
	} else if s.fingers.blockView != v { // one that held the finger has it already
		s.block(v, v.native)
	}
}

// block is blockNative; from is the native view the finger is on, in v, whose scroll views up to v are stopped too, or v's own.
func (s *surface) block(v *view, from objc.ID) {
	f := &s.fingers
	for _, pan := range f.blocked {
		pan.Send(sel("setEnabled:"), true)
		pan.Send(selRelease)
	}
	f.blocked = nil
	f.blockView = v
	nextSheet := s.enclosingSheet(v)
	restorePrev, blockNext := sheetSwipeBlock(f.blockedSheet, nextSheet)
	if restorePrev {
		s.unblockSheet()
	}
	if blockNext {
		nextSheet.sheet.controller.Send(sel("setModalInPresentation:"), sheetModalInPresentation(nextSheet.modal.NoCloseOnSwipe, true))
		f.blockedSheet = nextSheet
	}
	if v == nil {
		return
	}
	panClass := apple.Class("UIPanGestureRecognizer")
	disablePan := func(pan objc.ID) {
		if pan == 0 || !objc.Send[bool](pan, sel("isEnabled")) || slices.Contains(f.blocked, pan) {
			return
		}
		pan.Send(sel("setEnabled:"), false)
		f.blocked = append(f.blocked, pan.Send(sel("retain")))
	}
	for n := from; n != 0 && n != v.native; n = n.Send(selSuperview) {
		// Not a text view's own, which selects its text.
		if in := views[n]; in != nil && in.native == n && in.sc != nil {
			disablePan(n.Send(sel("panGestureRecognizer")))
		}
	}
	for n := v.native.Send(selSuperview); n != 0; n = n.Send(selSuperview) {
		if objc.Send[bool](n, sel("isKindOfClass:"), apple.Class("UIScrollView")) {
			disablePan(n.Send(sel("panGestureRecognizer")))
		}
		if anc := views[n]; anc != nil && anc.native == n && anc.pan != 0 {
			disablePan(anc.pan)
		}
	}
	if nextSheet != nil {
		// Disable UIKit's sheet pull-to-dismiss pan recognizers attached to the
		// presentation container views above the modal view so the sheet neither
		// rubber-bands nor dismisses when the finger lifts.
		for n := nextSheet.native.Send(selSuperview); n != 0 && n != s.window; n = n.Send(selSuperview) {
			if grs := n.Send(sel("gestureRecognizers")); grs != 0 {
				apple.ForEach(grs, func(g objc.ID) {
					if objc.Send[bool](g, sel("isKindOfClass:"), panClass) {
						disablePan(g)
					}
				})
			}
		}
	}
	for r, g := range gates {
		if g != nil && g.view != nil && g.view.surface == s && f.keepsFrom(g.view) && g.finger != 0 {
			switch objc.Send[int](r, selState) {
			case statePossible:
				r.Send(selSetState, stateFailed)
			case stateBegan, stateChanged:
				r.Send(selSetState, stateCancelled)
			}
		}
	}
}

// listensTouches reports whether a view listens to touches.
func (s *surface) listensTouches() bool {
	for _, v := range s.views {
		if v != nil && v.events.Has(driver.EventTouch) {
			return true
		}
	}
	return false
}

// touchState is UITouch t's device: its type, its force as pressure, and
// an Apple Pencil's tilt from its altitude and azimuth. Pencils have no
// eraser end or barrel button UIKit reports as either.
func (s *surface) touchState(t objc.ID, down bool, root objc.ID) driver.PointerState {
	root = objc.ID(resolveTouchRoot(uintptr(root), uintptr(s.native)))
	st := driver.PointerState{Pointer: touchPointerKind(objc.Send[int](t, selType))}
	st.Pressure = touchPressure(objc.Send[float64](t, sel("force")), objc.Send[float64](t, sel("maximumPossibleForce")), down)
	if st.Pointer == driver.PointerPen {
		st.TiltX, st.TiltY = driver.TiltFromAngles(objc.Send[float64](t, sel("altitudeAngle")),
			objc.Send[float64](t, sel("azimuthAngleInView:"), root))
	}
	return st
}

// touchPressure is a UITouch's force out of its maximum, from 0 to 1; a
// screen that senses no force reports the DOM's default.
func touchPressure(force, maxForce float64, down bool) float32 {
	if !down {
		return 0
	}
	if maxForce <= 0 {
		return driver.DefaultPressure(true)
	}
	return float32(min(max(force/maxForce, 0), 1))
}

// coalescedTouches is what UIKit merged into t's move (the event's
// coalescedTouchesForTouch:, without the last, which is t).
func (s *surface) coalescedTouches(event, t, root objc.ID) []driver.PointerSample {
	root = objc.ID(resolveTouchRoot(uintptr(root), uintptr(s.native)))
	list := event.Send(sel("coalescedTouchesForTouch:"), t)
	if list == 0 {
		return nil
	}
	n := objc.Send[int](list, sel("count")) - 1
	if n <= 0 {
		return nil
	}
	out := make([]driver.PointerSample, n)
	for i := range n {
		c := list.Send(sel("objectAtIndex:"), i)
		p := objc.Send[apple.CGPoint](c, selLocationInView, root)
		out[i] = s.touchState(c, true, root).Sample(driver.Point{X: driver.Points(p.X), Y: driver.Points(p.Y)},
			time.Duration(objc.Send[float64](c, sel("timestamp"))*float64(time.Second)))
	}
	return out
}
