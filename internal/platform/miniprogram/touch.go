package miniprogram

import (
	"math"
	"slices"
	"time"

	"github.com/nsgo-dev/nsgo/internal/driver"
)

// The render layer reports every touch on a view that follows them (op
// e's touchFollow): touchstart, touchmove, touchend and touchcancel, with
// all the fingers down and the ones that changed, in page points. The
// innermost such view reports first; a finger belongs to the view it
// went down on. A drag pans the nearest view that pans once its
// PanActivation activates it, two fingers pinch and rotate it, and views
// that ask for EventTouch get the fingers as they are.

// finger is a touch the render layer reports: its force is the touch
// object's, from 0 to 1, and 0 where the screen senses none.
type finger struct {
	id    int
	page  driver.Point
	force float64
}

// state is f's device: mini programs name none but a finger, whose force
// is its pressure.
func (f finger) state(down bool) driver.PointerState {
	return driver.PointerState{Pointer: driver.PointerTouch, Pressure: driver.SensedPressure(f.force, down)}
}

// velocityWindow is how far back a finger's velocity is measured.
const velocityWindow = 100 * time.Millisecond

type sample struct {
	t    time.Duration
	x, y float64
}

// pointer is a finger down, and what it pans.
type pointer struct {
	id               int
	start, at        driver.Point
	samples          []sample
	view             *view // the view it went down on
	pan              *view // the view it may pan
	panState         int   // as PanActivation.Decide: 1 active, -1 failed
	pinch            *view // what two fingers with it would pinch
	touch            *view // the view that follows its EventTouch path
	reported, ending bool
	// taken says a scroll view took the finger, after which no view hears its touches.
	taken bool
}

type twoFinger struct {
	view        *view
	a, b        *pointer
	dist, angle float64
	lastAngle   float64
	rotation    float64
	scale       float64
}

type touches struct {
	geometry driver.TouchTracker
	touching bool
	pointers []*pointer
	two      *twoFinger
	// event is the touch event being handled: the views it bubbles
	// through report it again.
	event int
}

// forget drops what follows a deleted view.
func (t *touches) forget(v *view) {
	for _, p := range t.pointers {
		for _, w := range []**view{&p.view, &p.pan, &p.pinch, &p.touch} {
			if *w == v {
				*w = nil
			}
		}
	}
	if t.two != nil && t.two.view == v {
		t.two = nil
	}
}

func (t *touches) pointer(id int) *pointer {
	for _, p := range t.pointers {
		if p.id == id {
			return p
		}
	}
	return nil
}

// nearest returns the nearest view holding v, v included, that reports
// one of kinds.
func (m *mounter) nearest(v *view, kinds ...driver.EventKind) *view {
	for ; v != nil; v = v.parent {
		if v.viewProps().PointerEvents == driver.PointerEventsNone {
			continue
		}
		for _, k := range kinds {
			if v.events.Has(k) || k == driver.EventPan && m.animator.PanBound(v.id) {
				return v
			}
		}
		if v.kind == driver.KindModal {
			return nil
		}
	}
	return nil
}

// touch reports a touch event on view id: phase, the changed fingers,
// every finger the layer lists on the surface and the event's time.
// seq numbers the render layer's events, so the views it bubbles through
// add nothing.
func (m *mounter) touch(id driver.NodeID, seq int, phase driver.GesturePhase, changed, all []finger, now time.Duration) {
	t := &m.touches
	if seq == t.event {
		return
	}
	t.event = seq
	if m.clock == nil {
		m.touchNow, m.hasTouchNow = now, true
	}
	if phase == driver.GestureBegan && len(changed) > 0 && m.selecting != nil && !m.selHandleActive && !m.selDragging {
		if !m.selectionContains(changed[0].page) {
			m.clearSelection()
			m.flush()
		}
	}
	if m.selDragging {
		switch phase {
		case driver.GestureChanged:
			if len(changed) > 0 {
				m.selectDrag(changed[0].page)
			}
			return
		case driver.GestureEnded, driver.GestureCancelled:
			m.selDragging = false
		}
	}
	v := m.view(id)
	for _, f := range changed {
		switch phase {
		case driver.GestureBegan:
			if t.pointer(f.id) != nil {
				continue
			}
			target := m.hitTarget(v, f.page, len(changed) > 1)
			m.pressOutside(target, f.page)
			if target == nil {
				continue
			}
			p := &pointer{id: f.id, start: f.page, at: f.page, view: target,
				samples: []sample{{now, float64(f.page.X), float64(f.page.Y)}}}
			if len(t.pointers) == 0 {
				p.pan = m.nearest(target, driver.EventPan)
			}
			p.pinch = m.nearest(target, driver.EventPinch, driver.EventRotation)
			p.touch = m.nearest(target, driver.EventTouch)
			if p.touch != nil {
				t.touching = true
			}
			t.pointers = append(t.pointers, p)
			if len(t.pointers) == 2 && t.two == nil {
				m.startTwoFinger()
			}
		case driver.GestureChanged:
			if p := t.pointer(f.id); p != nil {
				p.at = f.page
				p.samples = append(p.samples, sample{now, float64(f.page.X), float64(f.page.Y)})
				if len(p.samples) > 16 {
					p.samples = p.samples[1:]
				}
			}
		default:
			if p := t.pointer(f.id); p != nil {
				p.at, p.ending = f.page, true
				p.samples = append(p.samples, sample{now, float64(f.page.X), float64(f.page.Y)})
			}
		}
	}
	m.reportTouches(phase, changed, all, now)
	switch phase {
	case driver.GestureChanged:
		if tw := t.two; tw != nil {
			m.moveTwoFinger(tw)
		}
		for _, p := range t.pointers {
			m.movePan(p)
		}
	case driver.GestureEnded, driver.GestureCancelled:
		var kept []*pointer
		for _, p := range t.pointers {
			if !p.ending {
				kept = append(kept, p)
				continue
			}
			if tw := t.two; tw != nil && (tw.a == p || tw.b == p) {
				t.two = nil
				m.sendTwoFinger(tw, phase)
			}
			if p.pan != nil && p.panState == 1 {
				m.send(p.pan, m.panEvent(p, phase))
			}
		}
		t.pointers = kept
		if len(t.pointers) == 0 {
			t.touching = false
			if m.blockNative(nil) {
				// No responder outlives its touches, nor does what a long press kept for one that never claimed.
				m.flush()
			}
		}
	}
}

// reportTouches sends EventTouch with a presentation geometry snapshot for every finger the layer reports on the surface while a view listens to touches.
func (m *mounter) reportTouches(phase driver.GesturePhase, changed, all []finger, now time.Duration) {
	t := &m.touches
	if !t.touching || len(t.pointers) == 0 {
		return
	}
	changedID := map[int]bool{}
	for _, f := range changed {
		changedID[f.id] = true
	}
	// The layer reports every finger on the surface, the mounter follows
	// only those that began on a listening path. Start from the layer's
	// list, and add a changed finger that an end no longer lists.
	down := make([]finger, 0, len(all)+len(changed))
	listed := map[int]bool{}
	for _, p := range t.pointers {
		listed[p.id] = p.taken
	}
	for _, f := range all {
		if !listed[f.id] {
			listed[f.id] = true
			down = append(down, f)
		}
	}
	for _, f := range changed {
		if !listed[f.id] {
			listed[f.id] = true
			down = append(down, f)
		}
	}
	touches := make([]driver.Touch, 0, len(down))
	anyChanged := false
	lifted := phase == driver.GestureEnded || phase == driver.GestureCancelled
	for _, f := range down {
		c := changedID[f.id]
		anyChanged = anyChanged || c
		touches = append(touches, driver.Touch{ID: f.id, Position: f.page, PagePosition: f.page, Changed: c,
			PointerState: f.state(!lifted || !c)})
	}
	if !anyChanged {
		return
	}
	ev := driver.Event{Kind: driver.EventTouch, Phase: phase, Time: now, Touches: touches}
	m.captureTouches(&ev, changedID)
	m.h.dispatch(ev)
}

// cancelTouches ends finger id for the views hearing its touches: a scroll view took it.
func (m *mounter) cancelTouches(id int) {
	t := &m.touches
	p := t.pointer(id)
	if p == nil || p.taken {
		return
	}
	if len(p.samples) > 0 {
		var all []finger
		for _, q := range t.pointers {
			all = append(all, finger{id: q.id, page: q.at})
		}
		m.reportTouches(driver.GestureCancelled, []finger{{id: id, page: p.at}}, all, p.samples[len(p.samples)-1].t)
	}
	p.touch, p.taken = nil, true
	t.touching = slices.ContainsFunc(t.pointers, func(q *pointer) bool { return q.touch != nil })
}

func (m *mounter) captureTouches(e *driver.Event, changedID map[int]bool) {
	m.touches.geometry.Capture(e, func(p driver.Point) driver.NodeID {
		for _, q := range m.touches.pointers {
			if changedID[q.id] && q.at == p && q.view != nil {
				return q.view.id
			}
		}
		if h := m.hitAt(p); h != nil {
			return h.id
		}
		return 0
	}, func(id driver.NodeID) (driver.NodeID, driver.EventMask) {
		v := m.view(id)
		if v == nil {
			return 0, 0
		}
		var up driver.NodeID
		if v.parent != nil {
			up = v.parent.id
		}
		return up, v.events
	}, func(id driver.NodeID, p driver.Point) (driver.Point, bool) {
		v := m.view(id)
		if v == nil {
			return driver.Point{}, false
		}
		return m.surfacePoint(v, p)
	})
}

func (m *mounter) shownFrame(v *view) driver.Bounds {
	f := v.displayFrame()
	f.Origin.X += v.shift.X
	f.Origin.Y += v.shift.Y
	return f
}

func (m *mounter) shownStyle(v *view) driver.ViewStyle {
	st := *v.viewStyle()
	if v.trans != nil {
		var done bool
		st, done = v.trans.At(m.currentTime())
		if done {
			v.trans = nil
		}
	}
	if v.animated.Set != 0 {
		return v.animated.Apply(st)
	}
	return st
}

func scaleAroundCenter(size driver.Size, s float64) driver.Matrix3D {
	cx, cy := float64(size.Width)/2, float64(size.Height)/2
	return driver.Translate3D(cx, cy, 0).
		Mul(driver.Matrix3D{s, 0, 0, 0, 0, s, 0, 0, 0, 0, 1, 0, 0, 0, 0, 1}).
		Mul(driver.Translate3D(-cx, -cy, 0))
}

// keyframeMatrix returns the active render-layer keyframe transform (op ka) for v at now, and false when none moves v.
func (m *mounter) keyframeMatrix(v *view, size driver.Size, now time.Duration) (driver.Matrix3D, bool) {
	if m.reduce {
		return driver.Matrix3D{}, false
	}
	if v.kind == driver.KindModal && v.modal == driver.ModalSlide {
		if pr, ok := m.presenting[v.id]; ok && pr.started && pr.dur > 0 && now < pr.end {
			t := min(max(1-float64(pr.end-now)/float64(pr.dur), 0), 1)
			e := (driver.Curve{X1: 0.2, Y1: 0.8, X2: 0.2, Y2: 1}).At(t)
			if dy := (1 - e) * float64(size.Height); dy != 0 {
				return driver.Translate3D(0, dy, 0), true
			}
		}
		return driver.Matrix3D{}, false
	}
	if v.appearDur > 0 {
		if v.appearScale && now < v.appearStart+v.appearDur {
			t := min(max(float64(now-v.appearStart)/float64(v.appearDur), 0), 1)
			if s := driver.EaseOut.At(t); s != 1 {
				return scaleAroundCenter(size, s), true
			}
		}
		return driver.Matrix3D{}, false
	}
	a := v.viewStyle().Animation
	if !a.Active() {
		return driver.Matrix3D{}, false
	}
	k, _ := a.At(now - v.animationStart)
	if k.Scale == 1 && k.Rotate == 0 && k.TranslateX == 0 && k.TranslateY == 0 {
		return driver.Matrix3D{}, false
	}
	if k.Scale == 0 {
		tx := float64(k.TranslateX) * float64(size.Width)
		ty := float64(k.TranslateY) * float64(size.Height)
		return driver.Translate3D(tx, ty, 0).Mul(scaleAroundCenter(size, 0)), true
	}
	return k.Matrix(size), true
}

func (m *mounter) pointerMatrix(v *view) driver.Matrix3D {
	st := m.shownStyle(v)
	f := m.shownFrame(v)
	mat := st.Matrix(f.Size)
	if km, ok := m.keyframeMatrix(v, f.Size, m.currentTime()); ok {
		mat = km.Mul(mat)
	}
	if p := v.parent; p != nil && v.kind != driver.KindModal {
		at := f.Origin
		if p.kind == driver.KindScroll {
			at.X -= p.offset.X
			at.Y -= p.offset.Y
		}
		mat = driver.ChildPerspective(m.shownStyle(p).ChildPerspective, p.displayFrame().Size, at).Mul(mat)
	}
	return mat
}

func (m *mounter) surfacePoint(v *view, p driver.Point) (driver.Point, bool) {
	if v.parent != nil && v.kind != driver.KindModal {
		var ok bool
		p, ok = m.surfacePoint(v.parent, p)
		if !ok {
			return driver.Point{}, false
		}
		if v.parent.kind == driver.KindScroll {
			p.X += v.parent.offset.X
			p.Y += v.parent.offset.Y
		}
	}
	return driver.IntoView(m.shownFrame(v), m.pointerMatrix(v), p)
}

// outOfViewTo maps a point of v's viewport into stop's viewport, or into page
// coordinates when stop is nil: surfacePoint's inverse. It reports false when
// perspective projects the point at or behind the viewer.
func (m *mounter) outOfViewTo(v, stop *view, p driver.Point) (driver.Point, bool) {
	for ; v != nil && v != stop; v = v.parent {
		f := m.shownFrame(v)
		mat := m.pointerMatrix(v)
		if mat != driver.Identity3D {
			w := mat[3]*float64(p.X) + mat[7]*float64(p.Y) + mat[15]
			if w <= 1e-12 || math.IsNaN(w) || math.IsInf(w, 0) {
				return driver.Point{}, false
			}
			x, y := mat.Apply(float64(p.X), float64(p.Y))
			p = driver.Point{X: driver.Points(x), Y: driver.Points(y)}
		}
		p.X += f.Origin.X
		p.Y += f.Origin.Y
		if v.kind == driver.KindModal {
			break
		}
		if o := v.parent; o != nil && o.kind == driver.KindScroll {
			p.X -= o.offset.X
			p.Y -= o.offset.Y
		}
	}
	return p, true
}

// outOfView maps a point of v's viewport into page coordinates: surfacePoint's
// inverse, returning infinity when the point shows nowhere.
func (m *mounter) outOfView(v *view, p driver.Point) driver.Point {
	if q, ok := m.outOfViewTo(v, nil, p); ok {
		return q
	}
	inf := driver.Points(math.Inf(1))
	return driver.Point{X: inf, Y: inf}
}

// drawnAway reports whether v is drawn elsewhere in its parent than its frame
// and sticky shift put it: transformed, animating or under parent perspective.
func (m *mounter) drawnAway(v *view) bool {
	return m.pointerMatrix(v) != driver.Identity3D
}

func (m *mounter) hasTransformedDescendant(v *view) bool {
	return m.hasTransformedDescendantAt(v, m.currentTime())
}

func (m *mounter) hasTransformedDescendantAt(v *view, now time.Duration) bool {
	for _, c := range v.children {
		if c == nil || c.kind == driver.KindModal {
			continue
		}
		st := m.shownStyle(c)
		if st.Hidden {
			continue
		}
		if _, kf := m.keyframeMatrix(c, c.displayFrame().Size, now); kf || st.Transform != (driver.Transform{}) || c.shift != (driver.Point{}) {
			return true
		}
		if !st.Clip && c.kind != driver.KindScroll && m.hasTransformedDescendantAt(c, now) {
			return true
		}
	}
	return false
}

func (m *mounter) hitView(v *view, p driver.Point) *view {
	if v == nil {
		return nil
	}
	st := m.shownStyle(v)
	if st.Hidden || (v.kind != driver.KindModal && st.Opacity <= 0) {
		return nil
	}
	f := m.shownFrame(v)
	local, ok := driver.IntoView(f, m.pointerMatrix(v), p)
	if !ok {
		return nil
	}
	area, transformed := v.overflow, v.transformedKids
	if st.Clip || v.kind == driver.KindScroll {
		area, transformed = driver.Bounds{}, false
	} else if !transformed {
		transformed = m.hasTransformedDescendant(v)
	}
	self, children := driver.ReachView(f.Size, v.viewProps(), area, transformed, st.ClipPath(), local)
	if children {
		childPoint := local
		if v.kind == driver.KindScroll {
			childPoint.X += v.offset.X
			childPoint.Y += v.offset.Y
		}
		for _, c := range slices.Backward(v.children) {
			if c.kind == driver.KindModal {
				continue
			}
			if h := m.hitView(c, childPoint); h != nil {
				return h
			}
		}
	}
	if self {
		return v
	}
	return nil
}

func (m *mounter) hitAt(p driver.Point) *view {
	for _, v := range slices.Backward(m.modals) {
		if h := m.hitView(v, p); h != nil {
			return h
		}
	}
	return m.hitView(m.view(m.root), p)
}

func (m *mounter) hitIn(v *view, p driver.Point) *view {
	if v == nil {
		return nil
	}
	inParent := p
	if v.parent != nil && v.kind != driver.KindModal {
		var ok bool
		inParent, ok = m.surfacePoint(v.parent, p)
		if !ok {
			return nil
		}
		if v.parent.kind == driver.KindScroll {
			inParent.X += v.parent.offset.X
			inParent.Y += v.parent.offset.Y
		}
	}
	return m.hitView(v, inParent)
}

func (m *mounter) hitTarget(v *view, p driver.Point, multi bool) *view {
	if v != nil {
		if h := m.hitIn(v, p); h != nil {
			return h
		}
	}
	if v == nil || multi {
		if h := m.hitAt(p); h != nil {
			return h
		}
	}
	return v
}

// movePan decides a finger's pan and moves it.
func (m *mounter) movePan(p *pointer) {
	v := p.pan
	if v == nil || p.panState < 0 || m.view(v.id) != v || m.touches.two != nil {
		return
	}
	if m.blocking != nil && v != m.blocking {
		if p.panState == 1 {
			m.send(v, m.panEvent(p, driver.GestureCancelled))
		}
		p.pan, p.panState = nil, -1
		return
	}
	d := driver.Point{X: p.at.X - p.start.X, Y: p.at.Y - p.start.Y}
	if p.panState == 0 {
		p.panState = v.viewProps().PanActivation.Decide(d)
		if p.panState <= 0 {
			return
		}
		m.send(v, m.panEvent(p, driver.GestureBegan))
		return
	}
	m.send(v, m.panEvent(p, driver.GestureChanged))
}

func (m *mounter) panEvent(p *pointer, phase driver.GesturePhase) driver.Event {
	vx, vy := velocity(p.samples)
	ev := m.pointer(p.pan, driver.EventPan, p.at)
	ev.Phase = phase
	ev.Position = ev.Point
	ev.Point = driver.Point{X: p.at.X - p.start.X, Y: p.at.Y - p.start.Y}
	ev.PagePosition = p.at
	ev.ScreenPosition = p.at
	ev.Velocity = driver.Point{X: driver.Points(vx), Y: driver.Points(vy)}
	ev.Pointer = driver.PointerTouch
	return ev
}

// velocity is the movement over the newest samples' last velocityWindow,
// in points per second.
func velocity(samples []sample) (float64, float64) {
	if len(samples) == 0 {
		return 0, 0
	}
	newest := samples[len(samples)-1]
	oldest := newest
	for i := len(samples) - 2; i >= 0 && newest.t-samples[i].t <= velocityWindow; i-- {
		oldest = samples[i]
	}
	dt := (newest.t - oldest.t).Seconds()
	if dt <= 0.001 {
		return 0, 0
	}
	return (newest.x - oldest.x) / dt, (newest.y - oldest.y) / dt
}

// startTwoFinger begins a pinch and a rotation of the two fingers down,
// on the view the first would pinch, else the second's.
func (m *mounter) startTwoFinger() {
	a, b := m.touches.pointers[0], m.touches.pointers[1]
	v := a.pinch
	if v == nil {
		v = b.pinch
	}
	if v == nil {
		return
	}
	for _, p := range []*pointer{a, b} {
		if p.pan != nil && p.panState == 1 {
			m.send(p.pan, m.panEvent(p, driver.GestureCancelled))
		}
		p.panState = -1
	}
	dx, dy := float64(b.at.X-a.at.X), float64(b.at.Y-a.at.Y)
	tw := &twoFinger{view: v, a: a, b: b, scale: 1, dist: math.Max(1, math.Hypot(dx, dy)), angle: math.Atan2(dy, dx)}
	tw.lastAngle = tw.angle
	m.touches.two = tw
	m.sendTwoFinger(tw, driver.GestureBegan)
}

func (m *mounter) moveTwoFinger(tw *twoFinger) {
	dx, dy := float64(tw.b.at.X-tw.a.at.X), float64(tw.b.at.Y-tw.a.at.Y)
	tw.scale = math.Hypot(dx, dy) / tw.dist
	angle := math.Atan2(dy, dx)
	tw.rotation += math.Remainder(angle-tw.lastAngle, 2*math.Pi)
	tw.lastAngle = angle
	m.sendTwoFinger(tw, driver.GestureChanged)
}

func (m *mounter) sendTwoFinger(tw *twoFinger, phase driver.GesturePhase) {
	center := driver.Point{X: (tw.a.at.X + tw.b.at.X) / 2, Y: (tw.a.at.Y + tw.b.at.Y) / 2}
	pinch := m.pointer(tw.view, driver.EventPinch, center)
	pinch.Phase, pinch.Value = phase, float32(tw.scale)
	m.send(tw.view, pinch)
	rotation := m.pointer(tw.view, driver.EventRotation, center)
	rotation.Phase, rotation.Value = phase, float32(tw.rotation)
	m.send(tw.view, rotation)
}
