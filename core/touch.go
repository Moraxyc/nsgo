package core

import (
	"slices"
	"time"

	"github.com/nsgo-dev/nsgo/internal/driver"
)

// Touches and the touch responder, as NSH's core runs them for Rust
// components (core/touch.rs). The platform reports each finger on the
// surface with EventTouch; the core finds the view under it from the
// frames it laid out and the views around that view that listen, which
// hear the touches from the finger outwards. Then the responder is
// negotiated among them by React Native's rules: captures from the
// outermost in, then from the finger outwards; once there is a
// responder only the views around it are asked, and it may keep the
// touches.

// TouchPhase is what happened to the fingers of a TouchEvent.
type TouchPhase uint8

const (
	// TouchStart is fingers going down (the changed ones).
	TouchStart TouchPhase = iota + 1
	// TouchMove is fingers moving.
	TouchMove
	// TouchEnd is fingers lifting (the changed ones).
	TouchEnd
	// TouchCancel is the system or a native gesture, such as a scroll
	// view, taking the touches.
	TouchCancel
)

// TouchEvent is the fingers on the surface as one of them changes. An
// end or a cancel lists the fingers that lifted too.
type TouchEvent struct {
	Phase TouchPhase
	// Time is since an arbitrary origin.
	Time     time.Duration
	Touches  []Touch
	stopped  *bool
	geometry *driver.TouchGeometry
}

// StopPropagation keeps the views after this one on the path from
// hearing the event or negotiating the touch responder.
func (e TouchEvent) StopPropagation() {
	if e.stopped != nil {
		*e.stopped = true
	}
}

// PanGesture follows the centroid of the fingers down, since the first
// went down or since the responder was granted.
type PanGesture struct {
	// Position is the centroid in the surface, Origin where it was as the
	// gesture began, and Delta how far it moved since.
	Position, Origin, Delta Point
	// Velocity is the centroid's, in points per second, smoothed over a
	// few moves.
	Velocity Point
	// Touches counts the fingers down.
	Touches int

	last     Point
	lastTime time.Duration
	lastN    int
}

// centroid returns the centroid of the fingers down during e and their
// number.
func centroid(e *TouchEvent) (Point, int) {
	lifted := e.Phase == TouchEnd || e.Phase == TouchCancel
	var c Point
	n := 0
	for _, t := range e.Touches {
		if !lifted || !t.Changed {
			c.X += t.PagePosition.X
			c.Y += t.PagePosition.Y
			n++
		}
	}
	d := Points(max(n, 1))
	return Point{X: c.X / d, Y: c.Y / d}, n
}

// beginGesture starts a gesture at the fingers of e.
func beginGesture(e *TouchEvent) PanGesture {
	c, n := centroid(e)
	return PanGesture{Position: c, Origin: c, Touches: n, last: c, lastTime: e.Time, lastN: n}
}

// update follows the fingers to e. A finger going down or lifting moves
// the centroid without moving the gesture.
func (g *PanGesture) update(e *TouchEvent) {
	c, n := centroid(e)
	if e.Time == g.lastTime && n == g.lastN {
		return
	}
	g.Touches = n
	if n == g.lastN {
		dt := float32(max(e.Time-g.lastTime, time.Millisecond).Seconds())
		dx, dy := c.X-g.last.X, c.Y-g.last.Y
		g.Delta.X += dx
		g.Delta.Y += dy
		g.Velocity = Point{X: g.Velocity.X*0.3 + dx/Points(dt)*0.7, Y: g.Velocity.Y*0.3 + dy/Points(dt)*0.7}
		g.Position = Point{X: g.Position.X + dx, Y: g.Position.Y + dy}
	}
	g.last, g.lastTime, g.lastN = c, e.Time, n
}

// ResponderEvent is what a responder or a claim hears: the finger the
// event is about and the gesture.
type ResponderEvent struct {
	// Position is in the view hearing it, PagePosition in the surface.
	Position     Point
	PagePosition Point
	Time         time.Duration
	Gesture      PanGesture
	// PointerState is the finger's device: its kind, pressure, and a
	// pen's tilt and buttons.
	PointerState
	coalesced *[]PointerSample
}

// Coalesced returns the finger's samples merged into this move, oldest
// first, positioned in the view hearing it.
func (e ResponderEvent) Coalesced() []PointerSample { return driver.SamplesOf(e.coalesced) }

// TouchClaim is when a view asks to become the touch responder.
type TouchClaim struct {
	// OnMove claims as a finger moves (onMoveShouldSetResponder) rather
	// than as one goes down (onStartShouldSetResponder).
	OnMove bool
	// Capture asks the view before the views inside it.
	Capture bool
	// Ask decides with the gesture whether to claim; nil claims.
	Ask func(ResponderEvent) bool
	// LetNative lets the scroll views around go on taking the touches;
	// by default a responder stops them.
	LetNative bool
	// KeepPress leaves the press under the finger, and presses on and
	// inside the view, alone. By default a grant cancels them, so a drag
	// does not also fire OnPress. A claim that only holds the page still,
	// such as an on-screen stick, sets it so a tap and a second finger's
	// press still arrive.
	KeepPress bool
	// OnPan claims as the platform activates the view's pan by its
	// PanActivation, deciding on the main thread so the scroll views
	// around share the touch until then. A view with such a claim is the
	// responder exactly while its pan is active: its other claims are not
	// asked.
	OnPan bool
}

// panClaim returns r's claim on its pan, if it has one.
func (r *Responder) panClaim() (TouchClaim, bool) {
	if r != nil {
		for _, c := range r.Claims {
			if c.OnPan {
				return c, true
			}
		}
	}
	return TouchClaim{}, false
}

// Responder makes a view take part in the touch responder, React
// Native's: it claims the touches as its Claims say, and as the
// responder hears where they go.
type Responder struct {
	// Claims are asked in order.
	Claims []TouchClaim
	// Keep refuses to hand the touches to a view that claims them later;
	// OnTerminationRequest, when set, is asked instead each time one does.
	Keep                 bool
	OnTerminationRequest func(ResponderEvent) bool
	// OnGrant: the view became the responder. OnReject: it claimed, but
	// the responder kept the touches.
	OnGrant, OnReject func(ResponderEvent)
	// BlockNative, when set, decides after OnGrant whether the scroll
	// views around stop taking the touches, over the claim's LetNative.
	BlockNative func(ResponderEvent) bool
	// OnStart, OnMove and OnEnd follow the fingers while it is the
	// responder.
	OnStart, OnMove, OnEnd func(ResponderEvent)
	// OnRelease: the last finger lifted. OnTerminate: another view or the
	// system took the touches.
	OnRelease, OnTerminate func(ResponderEvent)
}

// touchState is the touches the views hear and their responder.
type touchState struct {
	// paths are the listening views around each finger down, innermost
	// first.
	paths     map[int][]*node
	responder *node
	gesture   PanGesture
	// blocking is the responder whose scroll views ItemBlockNative last
	// stopped.
	blocking *node
	// last is the last touches, and about the finger they were about,
	// for a pan the platform activates between them.
	last  TouchEvent
	about Touch
	// cancelled is the view whose in-progress press (on it, inside it, or
	// enclosing it) was cancelled by Ref.CancelPress: its trailing release
	// and long-press events are dropped until the next press begins.
	cancelled *node
}

// hearsTouches reports whether n listens to touches.
func (n *node) hearsTouches() bool {
	return n.h.touch != nil || n.h.touchCapture != nil || n.responder != nil || n.tip != nil
}

// alive reports whether n is still mounted.
func (n *node) alive() bool { return n != nil && !n.deleted && !n.owner.Disposed() }

// touchPhase is the TouchPhase of a platform's report.
func touchPhase(p GesturePhase) TouchPhase {
	switch p {
	case GestureBegan:
		return TouchStart
	case GestureChanged:
		return TouchMove
	case GestureEnded:
		return TouchEnd
	}
	return TouchCancel
}

// touched handles EventTouch: the views' OnTouch on the finger's path, the
// negotiation, the responder's events.
func (t *Tree) touched(ev driver.Event) {
	s := &t.touches
	e := TouchEvent{Phase: touchPhase(ev.Phase), Time: ev.Time, Touches: ev.Touches, geometry: ev.TouchGeometry}
	touchDefaults(&e)
	lifted := e.Phase == TouchEnd || e.Phase == TouchCancel
	if e.Phase == TouchStart {
		if s.paths == nil {
			s.paths = map[int][]*node{}
		}
		for _, p := range e.Touches {
			if !p.Changed {
				continue
			}
			delete(s.paths, p.ID)
			path := t.touchPath(p.PagePosition)
			if n := t.node(ev.ID); n != nil {
				// A platform that names the view a finger went down on.
				path = t.pathFrom(n)
			}
			if e.geometry != nil {
				if id, ok := e.geometry.Targets[p.ID]; ok {
					path = t.pathFrom(t.node(id))
				}
			}
			if len(path) > 0 {
				s.paths[p.ID] = path
			}
		}
	}
	down := 0
	for _, p := range e.Touches {
		if !lifted || !p.Changed {
			down++
		}
	}
	if down == 0 {
		s.last, s.about = TouchEvent{}, Touch{}
	}
	if r := s.responder; r != nil && e.Phase == TouchStart && !slices.ContainsFunc(e.Touches, func(p Touch) bool { return !p.Changed }) {
		// Every finger went down just now: the platform lost the end of the
		// touches r holds, and what these do is not r's to finish.
		if t.releaseResponder(); r.alive() && r.responder != nil {
			t.respond(r, r.responder.OnTerminate, e.Touches[0], &e)
		}
	}
	switch {
	case e.Phase == TouchStart && down == 1:
		s.gesture = beginGesture(&e)
	case e.Phase == TouchStart || e.Phase == TouchMove:
		s.gesture.update(&e)
	}
	i := slices.IndexFunc(e.Touches, func(p Touch) bool { return p.Changed })
	if i < 0 {
		return
	}
	about := e.Touches[i]
	if down > 0 {
		s.last, s.about = e, about
	}
	path := s.paths[about.ID]
	defer t.forgetLifted(&e)
	if len(path) == 0 && s.responder == nil {
		return
	}
	if len(path) > 0 && (e.Phase == TouchStart || e.Phase == TouchEnd) && path[0].alive() {
		// A finger going down or lifting is the user's input on the views it is on (mayMoveFocus).
		t.activated = path[0].owner
	}
	// A finger down hides the tooltips of the views it is on.
	if e.Phase == TouchStart {
		for _, n := range path {
			if n.tip != nil && n.alive() {
				t.within(n.owner, n.tip.hide)
			}
		}
	}
	// Capture from the outermost view in, then bubble out. Stopping
	// propagation also bounds responder negotiation to the portion of
	// path already reached (outermost down to stopNode on capture, or
	// leaf up to stopNode on bubble).
	stopped := false
	negotiatePath := path
	hear := func(n *node, f func(TouchEvent)) bool {
		if f != nil && n.alive() && !stopped {
			local := t.localTouches(n, &e)
			local.stopped = &stopped
			t.within(n.owner, func() { f(local) })
			return stopped
		}
		return false
	}
	for i := len(path) - 1; i >= 0 && !stopped; i-- {
		if hear(path[i], path[i].h.touchCapture) {
			negotiatePath = path[i:]
		}
	}
	for i := 0; i < len(path) && !stopped; i++ {
		if hear(path[i], path[i].h.touch) {
			negotiatePath = path[:i+1]
		}
	}
	switch e.Phase {
	case TouchStart:
		t.negotiate(false, negotiatePath, about, &e)
	case TouchMove:
		t.negotiate(true, negotiatePath, about, &e)
	}
	r := s.responder
	if r == nil {
		return
	}
	if !r.alive() || r.responder == nil {
		t.releaseResponder()
		return
	}
	if e.Phase == TouchCancel {
		t.respond(r, r.responder.OnTerminate, about, &e)
		if s.responder == r {
			t.releaseResponder()
		}
		return
	}
	s.gesture.update(&e)
	pick := map[TouchPhase]func(ResponderEvent){TouchStart: r.responder.OnStart, TouchMove: r.responder.OnMove,
		TouchEnd: r.responder.OnEnd}[e.Phase]
	t.respond(r, pick, about, &e)
	if e.Phase == TouchEnd && down == 0 {
		var onRelease func(ResponderEvent)
		if r.alive() && r.responder != nil {
			onRelease = r.responder.OnRelease
		}
		if s.responder == r {
			t.releaseResponder()
		}
		t.respond(r, onRelease, about, &e)
	}
}

// touchPath returns the views that listen to touches around the view
// under p, in surface points, innermost first.
func (t *Tree) touchPath(p Point) []*node {
	id, _ := hitWith(t.view, p, func(*node) bool { return true })
	return t.pathFrom(t.node(id))
}

// pathFrom is the views from n out that hear touches.
func (t *Tree) pathFrom(n *node) []*node {
	var path []*node
	for ; n != nil; n = n.nativeParent() {
		if n.hearsTouches() {
			path = append(path, n)
		}
	}
	return path
}

// localTouches returns e with its positions in n.
func (t *Tree) localTouches(n *node, e *TouchEvent) TouchEvent {
	local := *e
	local.Touches = slices.Clone(e.Touches)
	for i := range local.Touches {
		p := &local.Touches[i]
		p.Position = touchPosition(n, *p, e)
		p.SetCoalesced(placeSamples(p.Coalesced(), p.Position, p.PagePosition))
	}
	return local
}

// forgetLifted drops the paths of the fingers that lifted in e.
func (t *Tree) forgetLifted(e *TouchEvent) {
	if e.Phase != TouchEnd && e.Phase != TouchCancel {
		return
	}
	for _, p := range e.Touches {
		if p.Changed {
			delete(t.touches.paths, p.ID)
		}
	}
}

// responderEvent returns what n hears about finger about.
func (t *Tree) responderEvent(n *node, about Touch, e *TouchEvent) ResponderEvent {
	at := touchPosition(n, about, e)
	return ResponderEvent{Position: at, PagePosition: about.PagePosition, Time: e.Time, Gesture: t.touches.gesture,
		PointerState: about.PointerState, coalesced: driver.SamplesRef(placeSamples(about.Coalesced(), at, about.PagePosition))}
}

// placeSamples returns samples with their Position in the view where the
// point at page is at: the view's offset from the page is the same.
func placeSamples(samples []PointerSample, at, page Point) []PointerSample {
	if len(samples) == 0 {
		return nil
	}
	out := slices.Clone(samples)
	for i := range out {
		out[i].Position = Point{X: out[i].PagePosition.X + at.X - page.X, Y: out[i].PagePosition.Y + at.Y - page.Y}
	}
	return out
}

// touchDefaults fills what a platform that did not name a touch's device
// leaves out: a finger, at the DOM's default pressure.
func touchDefaults(e *TouchEvent) {
	lifted := e.Phase == TouchEnd || e.Phase == TouchCancel
	for i := range e.Touches {
		p := &e.Touches[i]
		if p.Pointer == PointerUnknown {
			p.Pointer = PointerTouch
			p.Pressure = driver.DefaultPressure(!lifted || !p.Changed)
			// The samples merged into a move were taken down.
			p.SetCoalesced(pressSamples(p.Coalesced(), driver.DefaultPressure(true)))
		}
	}
}

// pressSamples returns samples of a device that senses no pressure at pressure, the default its event reports.
func pressSamples(samples []PointerSample, pressure float32) []PointerSample {
	if len(samples) == 0 {
		return nil
	}
	out := slices.Clone(samples)
	for i := range out {
		out[i].Pressure = pressure
	}
	return out
}

// touchPosition uses the same native presentation snapshot for capture, bubbling, claims and responder callbacks, including a responder outside the changed finger's path. Older reports retain the static-layout fallback.
func touchPosition(n *node, about Touch, e *TouchEvent) Point {
	if e.geometry != nil {
		if points := e.geometry.Positions[n.id]; len(points) == len(e.Touches) {
			for i, p := range e.Touches {
				if p.ID == about.ID {
					return points[i]
				}
			}
		}
	}
	return n.surfacePoint(about.PagePosition)
}

// respond runs fn, one of n's responder handlers, about finger about.
func (t *Tree) respond(n *node, fn func(ResponderEvent), about Touch, e *TouchEvent) {
	if fn != nil && n.alive() {
		ev := t.responderEvent(n, about, e)
		t.within(n.owner, func() { fn(ev) })
	}
}

// keeps reports whether responder r refuses to hand the touches over:
// it Keeps them, or its OnTerminationRequest says no.
func (t *Tree) keeps(r *node, about Touch, e *TouchEvent) bool {
	if r.responder == nil {
		return false
	}
	if r.responder.Keep {
		return true
	}
	ask := r.responder.OnTerminationRequest
	if ask == nil {
		return false
	}
	ev := t.responderEvent(r, about, e)
	allow := true
	t.within(r.owner, func() { allow = ask(ev) })
	return !allow
}

// negotiate asks the views of path whether one claims the touches as they
// start or move: the views around both the finger and the responder, the
// responder left out; captures from the outermost in, then the others
// from the finger outwards.
func (t *Tree) negotiate(move bool, path []*node, about Touch, e *TouchEvent) {
	r := t.touches.responder
	if !r.alive() || r.responder == nil {
		if r != nil {
			t.releaseResponder()
		}
		r = nil
	}
	asked := path
	if r != nil {
		from := 0
		for from < len(path) && !r.within(path[from]) {
			from++
		}
		if from < len(path) && path[from] == r {
			from++
		}
		asked = path[from:]
	}
	var wanting *node
	block, keepPress := false, false
	for i := len(asked) - 1; i >= 0 && wanting == nil; i-- {
		if b, kp, ok := t.claims(asked[i], move, true, about, e); ok {
			wanting, block, keepPress = asked[i], b, kp
		}
	}
	for i := 0; i < len(asked) && wanting == nil; i++ {
		if b, kp, ok := t.claims(asked[i], move, false, about, e); ok {
			wanting, block, keepPress = asked[i], b, kp
		}
	}
	if wanting == nil || wanting == r {
		return
	}
	if r != nil {
		if t.keeps(r, about, e) {
			if wanting.alive() && wanting.responder != nil {
				t.respond(wanting, wanting.responder.OnReject, about, e)
			}
			return
		}
		if r.alive() && r.responder != nil {
			t.respond(r, r.responder.OnTerminate, about, e)
		}
	}
	if !wanting.alive() || wanting.responder == nil {
		return
	}
	t.grant(wanting, block, keepPress, about, e)
}

// panActivated makes n, whose pan the platform activated, the responder
// when it claims on its pan.
func (t *Tree) panActivated(n *node) {
	s := &t.touches
	c, ok := n.responder.panClaim()
	if !ok || !n.alive() || n.props.Disabled || s.responder == n || len(s.last.Touches) == 0 {
		return
	}
	if r := s.responder; r != nil {
		if !r.alive() || r.responder == nil {
			t.releaseResponder()
		} else {
			if t.keeps(r, s.about, &s.last) {
				if n.alive() && n.responder != nil {
					t.respond(n, n.responder.OnReject, s.about, &s.last)
				}
				return
			}
			if r.alive() && r.responder != nil {
				t.respond(r, r.responder.OnTerminate, s.about, &s.last)
			}
		}
	}
	if !n.alive() || n.responder == nil {
		return
	}
	t.grant(n, !c.LetNative, c.KeepPress, s.about, &s.last)
}

// panFinished releases a pan-claim responder when its pan ends or cancels
// before the touches do (or without a trailing EventTouch).
func (t *Tree) panFinished(n *node, phase GesturePhase) {
	s := &t.touches
	if s.responder != n {
		return
	}
	if _, ok := n.responder.panClaim(); !ok && n.responder != nil {
		return
	}
	var fn func(ResponderEvent)
	if n.alive() && n.responder != nil {
		if phase == GestureCancelled {
			fn = n.responder.OnTerminate
		} else {
			fn = n.responder.OnRelease
		}
	}
	about, last := s.about, s.last
	t.releaseResponder()
	t.respond(n, fn, about, &last)
}

// within reports whether n is anc or inside it.
func (n *node) within(anc *node) bool {
	for p := n; p != nil; p = p.nativeParent() {
		if p == anc {
			return true
		}
	}
	return false
}

// claims reports whether n claims the touches as they start or move,
// asking its claims of that kind in order, whether it stops the scroll
// views around, and whether the press under the finger stays.
func (t *Tree) claims(n *node, move, capture bool, about Touch, e *TouchEvent) (block, keepPress, ok bool) {
	if n.responder == nil || !n.alive() || n.props.Disabled {
		return false, false, false
	}
	if _, gated := n.responder.panClaim(); gated {
		return false, false, false
	}
	for _, c := range n.responder.Claims {
		if c.OnMove != move || c.Capture != capture {
			continue
		}
		claimed := c.Ask == nil
		if !claimed {
			ev := t.responderEvent(n, about, e)
			t.within(n.owner, func() { claimed = c.Ask(ev) })
		}
		if claimed {
			return !c.LetNative, c.KeepPress, true
		}
	}
	return false, false, false
}

// grant makes n the responder; the gesture starts again there. Unless the
// winning claim keeps presses, any pending press on, inside, or enclosing n
// is cancelled so a drag does not also fire OnPress on release, while n
// itself stays pressed for its Active style until the touches end.
func (t *Tree) grant(n *node, block, keepPress bool, about Touch, e *TouchEvent) {
	if !n.alive() || n.responder == nil {
		return
	}
	s := &t.touches
	if s.responder.alive() {
		t.setState(s.responder, statePressed, false)
	}
	if !keepPress {
		t.cancelPress(n)
	}
	s.responder = n
	s.gesture = beginGesture(e)
	t.setState(n, statePressed, true)
	t.respond(n, n.responder.OnGrant, about, e)
	if !n.alive() || n.responder == nil {
		if s.responder == n {
			t.releaseResponder()
		}
		return
	}
	if f := n.responder.BlockNative; f != nil {
		ev := t.responderEvent(n, about, e)
		t.within(n.owner, func() { block = f(ev) })
	}
	if !n.alive() || n.responder == nil {
		if s.responder == n {
			t.releaseResponder()
		}
		return
	}
	if block {
		t.blockNative(n)
	} else {
		t.blockNative(nil)
	}
}

func (t *Tree) releaseResponder() {
	s := &t.touches
	if s.responder.alive() {
		t.setState(s.responder, statePressed, false)
	}
	s.responder = nil
	t.blockNative(nil)
}

// discardTouch clears n from active touch responder, native-blocking and
// per-finger path state when n is discarded.
func (t *Tree) discardTouch(n *node) {
	s := &t.touches
	if s.responder == n {
		t.releaseResponder()
	}
	if s.blocking == n {
		t.blockNative(nil)
	}
	if s.cancelled == n {
		s.cancelled = nil
	}
	if len(s.paths) == 0 {
		return
	}
	for id, path := range s.paths {
		if i := slices.Index(path, n); i >= 0 {
			if len(path) == 1 {
				delete(s.paths, id)
			} else {
				// Copy rather than mutating in place, as touched may be iterating path.
				s.paths[id] = slices.Concat(path[:i:i], path[i+1:])
			}
		}
	}
}

// blockNative stops the scroll views around n from taking the touches,
// or lets them again with nil.
func (t *Tree) blockNative(n *node) {
	if t.touches.blocking == n {
		return
	}
	t.touches.blocking = n
	it := driver.MountItem{Kind: driver.ItemBlockNative}
	if n != nil {
		it.ID = n.id
	}
	t.commands = append(t.commands, it)
	t.changed = true
}

// cancelPress ends an in-progress press on n, inside n, or enclosing n
// without its release: trailing EventPressUp, EventPress and EventLongPress
// for that press are dropped until the next press begins, and active styles
// reset immediately.
func (t *Tree) cancelPress(n *node) {
	if !n.alive() {
		return
	}
	t.touches.cancelled = n
	var clearDown func(*node)
	clearDown = func(cur *node) {
		if cur.states&statePressed != 0 {
			t.setState(cur, statePressed, false)
		}
		for _, c := range cur.children {
			if c.hoist != nil {
				continue
			}
			clearDown(c)
		}
	}
	clearDown(n)
	for p := n.nativeParent(); p != nil; p = p.nativeParent() {
		if p.states&statePressed != 0 {
			t.setState(p, statePressed, false)
		}
	}
}

// pressCancelled reports whether n's in-progress press was cancelled by
// cancelPress: n is the cancelled view, inside it, or enclosing it.
func (t *Tree) pressCancelled(n *node) bool {
	c := t.touches.cancelled
	return c != nil && n != nil && (n.within(c) || c.within(n))
}

// dropCancelledPress drops the release and long-press events of a press
// cancelled by cancelPress, and clears the cancellation once a new touch
// sequence, press, or keyboard input begins, or the cancelled press ends
// after the responder has let go.
func (t *Tree) dropCancelledPress(ev driver.Event) bool {
	if t.touches.cancelled == nil {
		return false
	}
	switch ev.Kind {
	case driver.EventTouch:
		if ev.Phase == driver.GestureBegan && len(ev.Touches) > 0 &&
			!slices.ContainsFunc(ev.Touches, func(p Touch) bool { return !p.Changed }) {
			t.touches.cancelled = nil
		}
		return false
	case driver.EventPressDown:
		if t.touches.responder != nil {
			return t.pressCancelled(t.node(ev.ID))
		}
		t.touches.cancelled = nil
		return false
	case driver.EventInputModality:
		if ev.Count == driver.ModalityKeyboard {
			t.touches.cancelled = nil
		}
		return false
	case driver.EventPress, driver.EventPressUp, driver.EventLongPress:
		n := t.node(ev.ID)
		if !t.pressCancelled(n) {
			return false
		}
		if n.states&statePressed != 0 {
			t.setState(n, statePressed, false)
		}
		if ev.Kind == driver.EventPress && t.touches.responder == nil {
			t.touches.cancelled = nil
		}
		return true
	default:
		return false
	}
}

// Gestures the platform recognizes on a view and reports as they happen:
// drags (pans), pinches and rotations. Moves are merged per engine turn,
// so a handler sees the latest state, never a backlog.

// PanEvent is a drag: its translation since it began and its velocity,
// in points and points per second.
type PanEvent struct {
	Phase       GesturePhase
	Translation Point
	Velocity    Point
	// Position is the finger's point in the view, PagePosition is that point
	// in the view's page, and ScreenPosition is that point in desktop screen
	// coordinates (the primary screen's top left, y growing down, matching
	// desktop.Frame and desktop.SetWindowFrame). On single-window and Wayland
	// surfaces without a desktop position, ScreenPosition equals PagePosition.
	// All three are reported for every phase.
	Position, PagePosition, ScreenPosition Point
	// Values are the PanValues as the pan begins and ends: a drag may grab
	// them mid animation, which a snap after it starts from.
	Values Point
	// Pointer is the kind of pointing device that started the pan (mouse,
	// touch, pen, or touchpad); zero when the platform did not report it.
	Pointer PointerKind
}

// GestureEvent is a pinch or a rotation: its amount since it began and
// how fast that changes per second. A pinch's amount is its scale, 1 when
// it begins; a rotation's is an angle in radians, clockwise.
type GestureEvent struct {
	Phase    GesturePhase
	Value    float32
	Velocity float32
	// Position is the gesture's center in the view, where the fingers
	// are or the pointer over a touchpad is; a rotation's is the origin.
	Position Point
}

// WheelEvent is a turn of the mouse wheel or a scroll on a touchpad over a
// view (View.OnWheel). Delta is how far it moves the content, positive
// right and down: a wheel's notch counts its lines at 40 points on macOS,
// iOS and the web, 33 on Windows and Linux, as browsers scroll about 100
// points a notch.
type WheelEvent struct {
	// Position is the pointer's place in the view.
	Position  Point
	Delta     Point
	Modifiers Modifiers
	// Touchpad marks a touch surface's scroll, a Magic Mouse's included:
	// what a canvas pans by where a wheel's notches zoom it.
	Touchpad bool
	// Phase is a touchpad's gesture: GestureBegan as the fingers start,
	// GestureChanged as they move, GestureEnded as they lift. Where the
	// system carries the content on after them, as macOS and the web do,
	// its momentum reports more GestureChanged and a GestureEnded of its
	// own. A wheel's notches are GestureChanged.
	Phase GesturePhase
	// Velocity, on GestureEnded, is how fast the fingers moved the content
	// as they lifted, in points a second, where the platform's momentum
	// does not follow them; the view carries it on itself (Decay).
	Velocity Point
}
