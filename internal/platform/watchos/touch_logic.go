package watchos

import (
	"math"
	"slices"
	"time"

	"github.com/nsgo-dev/nsgo/internal/driver"
)

// longPressDelay is how long a touch is held to be a long press, unless
// the view's DelayLongPress says else; longPressSlop how far it may move.
const (
	longPressDelay = 500 * time.Millisecond
	longPressSlop  = 8
)

// touchState follows the touch on the surface.
type touchState struct {
	down     bool
	start    driver.Point // on the surface
	pressed  *watchNode   // the view the touch presses, nil once it is no press
	pressAt  driver.Event
	long     int  // numbers long press waits; a later touch drops earlier ones
	consumed bool // a long press fired: the release presses nothing

	pan      *watchNode
	panning  bool
	last     driver.Point
	lastTime float64
	velocity driver.Point
	locked   []*watchNode // the scroll views a pan holds still
}

// watchTouch owns watchOS's touch, press, pan, responder-touch and scroll-lock
// state over a watchTree so the full routing logic runs identically on watchOS
// and in pure-Go unit tests.
type watchTouch struct {
	touch     touchState
	fingers   responderTouches
	blockView *watchNode   // the touch responder blocking scroll views and enclosing pans
	blocked   []*watchNode // the scroll views a touch responder locked
}

// touchEnv supplies the tree and platform hooks watchTouch needs during a turn.
type touchEnv struct {
	tree          *watchTree
	now           func() time.Time
	after         func(time.Duration, func())
	report        func(*watchNode, driver.Event)
	dispatch      func(driver.Event)
	indexAt       func(*watchNode, driver.Point) int
	isField       func(*watchNode) bool
	inputDisabled func(*watchNode) bool
	crown         *crownRouter
}

func (e touchEnv) currentTime() time.Time {
	if e.now != nil {
		return e.now()
	}
	return time.Now()
}

func (e touchEnv) reportEvent(n *watchNode, ev driver.Event) {
	if e.report != nil && n != nil && !n.deleted {
		e.report(n, ev)
	}
}

func (e touchEnv) pressEvent(n *watchNode, kind driver.EventKind, ev driver.Event) {
	ev.Kind = kind
	e.reportEvent(n, ev)
}

func (e touchEnv) dispatchTouch(ev driver.Event, ok bool) {
	if ok && e.dispatch != nil {
		e.dispatch(ev)
	}
}

func pressableNode(n *watchNode) bool {
	m := n.events
	return m.Has(driver.EventPress) || m.Has(driver.EventLongPress) || m.Has(driver.EventPressDown) || m.Has(driver.EventPressUp)
}

// surfaceBounds is where n is on the surface, and whether it is in the
// root's tree.
func (t *watchTree) surfaceBounds(n *watchNode) (driver.Bounds, bool) {
	b, top := t.placedFrame(n), n
	for p := n.parent; p != nil; p = p.parent {
		f := t.placedFrame(p)
		b.Origin.X += f.Origin.X - p.offset.X
		b.Origin.Y += f.Origin.Y - p.offset.Y
		top = p
	}
	return b, top.id == t.root
}

func (t *watchTree) localNode(n *watchNode, at driver.Point, now time.Time) driver.Point {
	if parent := n.parent; parent != nil {
		at = t.localNode(parent, at, now)
		at.X += parent.offset.X
		at.Y += parent.offset.Y
	}
	local, _ := driver.IntoView(t.placedFrame(n), n.pointerMatrixAt(now), at)
	return local
}

func (t *watchTree) listensTouches() bool {
	for _, n := range t.views {
		if n != nil && !n.deleted && n.events.Has(driver.EventTouch) {
			return true
		}
	}
	return false
}

func (e touchEnv) hit(root *watchNode, p driver.Point, match func(*watchNode) bool) *watchNode {
	if root == nil {
		return nil
	}
	return e.tree.hitNode(root, p, e.currentTime(), match)
}

func (e touchEnv) local(n *watchNode, at driver.Point) driver.Point {
	return e.tree.localNode(n, at, e.currentTime())
}

func (e touchEnv) touchHit(p driver.Point) driver.NodeID {
	if root := e.tree.node(e.tree.root); root != nil {
		if n := e.hit(root, p, func(*watchNode) bool { return true }); n != nil {
			return n.id
		}
	}
	return 0
}

func (e touchEnv) touchParent(id driver.NodeID) (driver.NodeID, driver.EventMask) {
	n := e.tree.node(id)
	if n == nil || n.deleted {
		return 0, 0
	}
	var up driver.NodeID
	if n.parent != nil {
		up = n.parent.id
	}
	return up, n.events
}

func (e touchEnv) touchLocal(id driver.NodeID, p driver.Point) (driver.Point, bool) {
	n := e.tree.node(id)
	if n == nil || n.deleted {
		return driver.Point{}, false
	}
	return e.local(n, p), true
}

func (wt *watchTouch) down(e touchEnv, at driver.Point, ts float64) {
	wt.unlockScrolls(e.tree)
	if wt.blockView != nil || len(wt.blocked) > 0 {
		wt.blockNative(e, nil)
	}
	g := &wt.touch
	*g = touchState{down: true, start: at, last: at, lastTime: ts, long: g.long + 1}
	root := e.tree.node(e.tree.root)
	if root == nil {
		return
	}
	wt.pressOutside(e, root, at)
	if e.crown != nil {
		isDisabled := func(n *watchNode) bool {
			return e.inputDisabled != nil && e.inputDisabled(n)
		}
		if cv := e.hit(root, at, func(n *watchNode) bool {
			return crownKindOf(n, isDisabled(n)) != crownNone
		}); cv != nil {
			e.crown.setFocus(cv.id)
		} else if e.hit(root, at, func(n *watchNode) bool {
			return n.kind == driver.KindScroll || (e.isField != nil && e.isField(n)) || pressableNode(n)
		}) != nil {
			e.crown.clearAllFocus()
		}
	}
	if n := e.hit(root, at, pressableNode); n != nil {
		g.pressed = n
		g.pressAt = driver.Event{Count: 1, Page: at, Point: e.local(n, at), Index: -1, Pointer: driver.PointerTouch}
		if e.indexAt != nil {
			g.pressAt.Index = e.indexAt(n, g.pressAt.Point)
		}
		e.pressEvent(n, driver.EventPressDown, g.pressAt)
		wt.waitLongPress(e, n)
	}
	g.pan = e.hit(root, at, func(n *watchNode) bool { return n.events.Has(driver.EventPan) })
	e.dispatchTouch(wt.fingers.down(e.tree.listensTouches(), at, ts, e.touchHit, e.touchParent, e.touchLocal))
}

func (wt *watchTouch) move(e touchEnv, at driver.Point, ts float64) {
	g := &wt.touch
	if !g.down {
		return
	}
	e.dispatchTouch(wt.fingers.move(at, ts, e.touchHit, e.touchParent, e.touchLocal))
	d := driver.Point{X: at.X - g.start.X, Y: at.Y - g.start.Y}
	if math.Hypot(float64(d.X), float64(d.Y)) > longPressSlop {
		g.long++
	}
	if p := g.pan; p != nil && !p.deleted {
		if wt.blockView != nil && wt.blockView != p {
			if g.panning {
				d := driver.Point{X: at.X - g.start.X, Y: at.Y - g.start.Y}
				e.reportEvent(p, driver.Event{Kind: driver.EventPan, Phase: driver.GestureCancelled, Point: d, Position: e.local(p, at), PagePosition: at, ScreenPosition: at, Pointer: driver.PointerTouch})
			}
			g.pan, g.panning = nil, false
		}
	}
	if p := g.pan; p != nil && !p.deleted {
		if !g.panning {
			switch p.viewProps().PanActivation.Decide(d) {
			case 1:
				g.panning = true
				wt.cancelPress(e)
				wt.lockScrolls(e.tree, p)
				e.reportEvent(p, driver.Event{Kind: driver.EventPan, Phase: driver.GestureBegan, Point: d, Position: e.local(p, at), PagePosition: at, ScreenPosition: at, Pointer: driver.PointerTouch})
			case -1:
				g.pan = nil
			}
		}
		if g.panning {
			if dt := ts - g.lastTime; dt > 0 {
				inst := driver.Point{X: (at.X - g.last.X) / driver.Points(dt), Y: (at.Y - g.last.Y) / driver.Points(dt)}
				// Smoothed, so one uneven sample does not throw a flick.
				g.velocity = driver.Point{X: inst.X*0.7 + g.velocity.X*0.3, Y: inst.Y*0.7 + g.velocity.Y*0.3}
			}
			e.reportEvent(p, driver.Event{Kind: driver.EventPan, Phase: driver.GestureChanged, Point: d, Position: e.local(p, at), PagePosition: at, ScreenPosition: at, Velocity: g.velocity, Pointer: driver.PointerTouch})
		}
	}
	g.last, g.lastTime = at, ts
}

func (wt *watchTouch) up(e touchEnv, at driver.Point, ts float64, cancelled bool) {
	g := &wt.touch
	if !g.down {
		return
	}
	g.down = false
	g.long++
	if p := g.pan; p != nil && g.panning && !p.deleted {
		phase, velocity := driver.GestureEnded, g.velocity
		if cancelled {
			phase = driver.GestureCancelled
		}
		// A drag that stopped before the finger lifted is no flick.
		if ts-g.lastTime > 0.05 {
			velocity = driver.Point{}
		}
		d := driver.Point{X: at.X - g.start.X, Y: at.Y - g.start.Y}
		e.reportEvent(p, driver.Event{Kind: driver.EventPan, Phase: phase, Point: d, Position: e.local(p, at), PagePosition: at, ScreenPosition: at, Velocity: velocity, Pointer: driver.PointerTouch})
	}
	wt.unlockScrolls(e.tree)
	e.dispatchTouch(wt.fingers.up(at, ts, cancelled, e.touchHit, e.touchParent, e.touchLocal))
	if wt.blockView != nil || len(wt.blocked) > 0 {
		// No responder outlives its touches, nor does what a long press kept for one that never claimed.
		wt.blockNative(e, nil)
	}
	n := g.pressed
	g.pressed, g.pan, g.panning = nil, nil, false
	if n == nil || n.deleted {
		return
	}
	e.pressEvent(n, driver.EventPressUp, g.pressAt)
	if cancelled || g.consumed {
		return
	}
	if p := e.local(n, at); n.within(p) {
		ev := g.pressAt
		ev.Point = p
		if e.indexAt != nil {
			ev.Index = e.indexAt(n, p)
		}
		e.pressEvent(n, driver.EventPress, ev)
	}
}

// touchesTaken cancels the active EventTouch when a native scroll view starts dragging without a responder blocking it.
func (wt *watchTouch) touchesTaken(e touchEnv) {
	if len(wt.blocked) > 0 {
		return
	}
	e.dispatchTouch(wt.fingers.cancel(e.touchHit, e.touchParent, e.touchLocal))
}

// cancelPress ends the press the touch began, as a scroll or a pan takes
// the touch: the view hears it go up, and no press.
func (wt *watchTouch) cancelPress(e touchEnv) {
	g := &wt.touch
	g.long++
	if n := g.pressed; n != nil {
		g.pressed = nil
		if !n.deleted {
			e.pressEvent(n, driver.EventPressUp, g.pressAt)
		}
	}
	if !g.panning {
		g.pan = nil
	}
}

// waitLongPress fires n's long press once the touch is held still long
// enough.
func (wt *watchTouch) waitLongPress(e touchEnv, n *watchNode) {
	if !n.events.Has(driver.EventLongPress) || e.after == nil {
		return
	}
	delay := longPressDelay
	if d := n.viewProps().DelayLongPress; d > 0 {
		delay = d
	}
	seq := wt.touch.long
	e.after(delay, func() {
		g := &wt.touch
		if g.long != seq || g.pressed != n || n.deleted {
			return
		}
		g.consumed = true
		if n.viewProps().TouchResponder && !n.viewProps().Disabled {
			// A view that may claim the touch as it moves on, as a text's sweep does,
			// has it from here: its claim comes from the engine after the move, by
			// when a scroll view may have taken the finger.
			wt.blockNative(e, n)
		}
		e.pressEvent(n, driver.EventLongPress, g.pressAt)
	})
}

// pressOutside tells the views that listen for presses outside them and
// do not hold at.
func (wt *watchTouch) pressOutside(e touchEnv, root *watchNode, at driver.Point) {
	var walk func(n *watchNode)
	walk = func(n *watchNode) {
		if n.events.Has(driver.EventPressOutside) {
			if b, ok := e.tree.surfaceBounds(n); ok && !b.Contains(at) {
				e.reportEvent(n, driver.Event{Kind: driver.EventPressOutside, Point: at})
			}
		}
		for _, c := range n.children {
			walk(c)
		}
	}
	walk(root)
}

// lockScrolls holds the scroll views around n still while its pan runs.
func (wt *watchTouch) lockScrolls(t *watchTree, n *watchNode) {
	for p := n.parent; p != nil; p = p.parent {
		if p.kind == driver.KindScroll && !slices.Contains(wt.touch.locked, p) {
			was := slices.Contains(wt.blocked, p)
			wt.touch.locked = append(wt.touch.locked, p)
			if !was {
				t.w.op(opLock, p.hostID)
				t.w.flag(true)
			}
		}
	}
}

func (wt *watchTouch) unlockScrolls(t *watchTree) {
	for _, p := range wt.touch.locked {
		if !p.deleted && !slices.Contains(wt.blocked, p) {
			t.w.op(opLock, p.hostID)
			t.w.flag(false)
		}
	}
	wt.touch.locked = nil
}

// blockNative locks the scroll views around n and cancels any other view's pan
// while n holds the touch responder, or unlocks them when n is nil.
func (wt *watchTouch) blockNative(e touchEnv, n *watchNode) {
	prev := wt.blocked
	wt.blocked = nil
	wt.blockView = n
	if n != nil && !n.deleted {
		if p := wt.touch.pan; p != nil && p != n {
			if wt.touch.panning && !p.deleted {
				d := driver.Point{X: wt.touch.last.X - wt.touch.start.X, Y: wt.touch.last.Y - wt.touch.start.Y}
				e.reportEvent(p, driver.Event{Kind: driver.EventPan, Phase: driver.GestureCancelled, Point: d, Position: e.local(p, wt.touch.last), PagePosition: wt.touch.last, ScreenPosition: wt.touch.last})
			}
			wt.touch.pan, wt.touch.panning = nil, false
		}
		for p := n.parent; p != nil; p = p.parent {
			if p.kind == driver.KindScroll && !slices.Contains(wt.blocked, p) {
				wt.blocked = append(wt.blocked, p)
				if !slices.Contains(prev, p) && !slices.Contains(wt.touch.locked, p) {
					e.tree.w.op(opLock, p.hostID)
					e.tree.w.flag(true)
				}
			}
		}
	}
	for _, p := range prev {
		if !p.deleted && !slices.Contains(wt.blocked, p) && !slices.Contains(wt.touch.locked, p) {
			e.tree.w.op(opLock, p.hostID)
			e.tree.w.flag(false)
		}
	}
}

func (wt *watchTouch) forget(t *watchTree, n *watchNode) {
	if wt.touch.pressed == n {
		wt.touch.pressed = nil
	}
	if wt.touch.pan == n {
		wt.touch.pan, wt.touch.panning = nil, false
	}
	wt.touch.locked = dropNode(wt.touch.locked, n)
	wt.blocked = dropNode(wt.blocked, n)
	if wt.blockView == n {
		wt.blockNative(touchEnv{tree: t}, nil)
	}
}

func dropNode(list []*watchNode, n *watchNode) []*watchNode {
	if i := slices.Index(list, n); i >= 0 {
		return slices.Delete(list, i, i+1)
	}
	return list
}
