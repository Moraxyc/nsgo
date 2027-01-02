package harmonyos

import (
	"math"
	"slices"
	"time"

	"github.com/nsgo-dev/nsgo/internal/driver"
)

const (
	// longPressDelay is how long a finger rests on a view for a long press, unless its DelayLongPress says otherwise.
	longPressDelay = 500 * time.Millisecond
	// moveSlop is how far a finger moves before it is no long press, and a drag of the scroll views around it.
	moveSlop = 10
	// tapEcho is how long after the last finger lifts a click ArkUI reports is still that finger's, which the touches already pressed with.
	tapEcho = time.Second
	// glideStop is how long before a finger's report the end of a glide it stopped may come.
	glideStop = 50 * time.Millisecond
	// glideSilence is how long a glide lasts without a scroll report. ArkUI reports each frame that scrolls, so six frames at 60 Hz without one mean it rests, though its end was never reported. The reports share an ordered queue with the touches, so a busy engine still hears the last one before the finger that stops it.
	glideSilence = 100 * time.Millisecond
)

// touchInput turns the raw touches the page reports into what the views hear: EventTouch, presses, long presses, presses outside overlays and pulls to refresh. ArkUI's own clicks cannot tell these, as its hit test knows neither the engine's pointer events nor its hit slop, so the target is touchScene's. It is plain Go over the scene, so tests drive it with touches.
type touchInput struct {
	scene *touchScene
	send  func(driver.Event)
	// refresh reports a pull past scroll view id's top.
	refresh func(id driver.NodeID)
	// now is the time of the module's clock, and after runs f once d passed, unless stopped first.
	now   func() time.Duration
	after func(d time.Duration, f func()) (stop func())

	// down are the fingers on the surface, in the order they went down.
	down   []*fingerDown
	lifted time.Duration
	tapped bool
	clicks driver.PointerClickTracker
	press  *pressing
	pull   *pulling
	// blocking is the view that keeps its touches while scroll views scroll, 0 for none: a responder (driver.ItemBlockNative), or one a finger held.
	blocking driver.NodeID
	// holds stop the waits for a finger, down at holdFrom, to rest on a view for its HoldDelay, which is blocking from then on.
	holds    []func()
	holdFrom driver.Point
	// gliding is when each scroll view in a glide last reported, and stopped when each one's last glide ended.
	gliding map[driver.NodeID]time.Duration
	stopped map[driver.NodeID]time.Duration
}

// fingerDown is a finger on the surface: its last report and the view it went down on, nil for none. taken says a scroll view took it, after which the views hear nothing more of it.
type fingerDown struct {
	touch driver.Touch
	leaf  *touchNode
	taken bool
}

// pressing is the press under way.
type pressing struct {
	finger int
	view   *touchNode
	// ev is where it began, which its events carry.
	ev     driver.Event
	moved  bool
	longed bool
	stop   func()
}

// pulling is a finger that may pull a refreshable scroll view past its top.
type pulling struct {
	finger int
	view   *touchNode
	from   driver.Point
}

func newTouchInput(scene *touchScene, send func(driver.Event), refresh func(driver.NodeID)) *touchInput {
	start := time.Now()
	return &touchInput{scene: scene, send: send, refresh: refresh,
		now: func() time.Duration { return time.Since(start) },
		after: func(d time.Duration, f func()) func() {
			t := time.AfterFunc(d, f)
			return func() { t.Stop() }
		},
		gliding: map[driver.NodeID]time.Duration{}, stopped: map[driver.NodeID]time.Duration{}}
}

// touch handles an EventTouch of the page, all its fingers in page points.
func (in *touchInput) touch(ev driver.Event) {
	if ev.Phase == driver.GestureBegan {
		for _, t := range ev.Touches {
			if !t.Changed {
				continue
			}
			in.down = slices.DeleteFunc(in.down, func(f *fingerDown) bool { return f.touch.ID == t.ID })
			leaf := in.scene.leafAt(t.PagePosition)
			in.down = append(in.down, &fingerDown{touch: t, leaf: leaf})
			in.pressOutside(leaf, t.PagePosition)
		}
	}
	for _, t := range ev.Touches {
		if f := in.finger(t.ID); f != nil {
			f.touch = t
		}
	}
	in.forward(ev)
	switch ev.Phase {
	case driver.GestureBegan:
		if len(in.down) != 1 {
			// A second finger is no press and no pull.
			in.cancelPress()
			in.cancelHolds()
			in.pull = nil
			return
		}
		if in.stopsGlide(in.down[0].leaf) {
			// The finger is the scroll view's from the start, as when it begins to drag.
			in.take(func(*fingerDown) bool { return true })
		}
		in.hold(in.down[0])
		in.begin(in.down[0], ev)
	case driver.GestureChanged:
		for _, t := range ev.Touches {
			if t.Changed {
				in.moved(t)
			}
		}
	case driver.GestureEnded, driver.GestureCancelled:
		for _, t := range ev.Touches {
			if t.Changed {
				in.end(t, ev.Phase)
			}
		}
	}
}

// hold waits for f to rest on each view around it that takes a held touch (driver.ViewProps.HoldDelay). It is no press, so what the finger is on keeps its own.
func (in *touchInput) hold(f *fingerDown) {
	in.cancelHolds()
	in.holdFrom = f.touch.PagePosition
	if p := f.touch.Pointer; f.taken || p == driver.PointerPen || p == driver.PointerMouse {
		return
	}
	for n := f.leaf; n != nil; n = n.parent {
		if delay := n.viewProps().HoldDelay(); delay > 0 {
			in.holds = append(in.holds, in.after(delay, func() {
				if !n.deleted && !f.taken && (in.blocking == 0 || n.inside(in.blocking)) {
					in.blocking = n.id
				}
			}))
		}
	}
}

func (in *touchInput) cancelHolds() {
	for _, stop := range in.holds {
		stop()
	}
	in.holds = nil
}

func (in *touchInput) finger(id int) *fingerDown {
	for _, f := range in.down {
		if f.touch.ID == id {
			return f
		}
	}
	return nil
}

// forward sends the views the touches of ev that no scroll view took.
func (in *touchInput) forward(ev driver.Event) {
	touches := make([]driver.Touch, 0, len(ev.Touches))
	changed := false
	for _, t := range ev.Touches {
		if f := in.finger(t.ID); f != nil && f.taken {
			continue
		}
		changed = changed || t.Changed
		touches = append(touches, t)
	}
	if !changed {
		return
	}
	ev.Touches = touches
	in.scene.captureTouches(&ev)
	in.send(ev)
}

// begin starts the press and the pull a lone finger may make.
func (in *touchInput) begin(f *fingerDown, ev driver.Event) {
	at := f.touch.PagePosition
	in.pull = nil
	for n := f.leaf; n != nil && n.kind != driver.KindModal; n = n.parent {
		if n.kind != driver.KindScroll || n.horizontal {
			continue
		}
		if n.offset.Y > 1 {
			break
		}
		if n.refreshable {
			in.pull = &pulling{finger: f.touch.ID, view: n, from: at}
			break
		}
	}
	in.cancelPress()
	count := uint32(in.clicks.Down(driver.MouseButtonLeft, at, ev.Time))
	if in.stopsGlide(f.leaf) {
		return
	}
	v := in.scene.pressable(f.leaf, at)
	if v == nil {
		return
	}
	local, ok := in.scene.surfacePoint(v, at)
	if !ok {
		return
	}
	p := &pressing{finger: f.touch.ID, view: v,
		ev: driver.Event{ID: v.id, Point: local, Page: at, Count: count, Modifiers: ev.Modifiers}}
	in.press = p
	in.report(p, driver.EventPressDown)
	if v.events.Has(driver.EventLongPress) {
		delay := v.viewProps().DelayLongPress
		if delay <= 0 {
			delay = longPressDelay
		}
		p.stop = in.after(delay, func() {
			if in.press != p || p.moved || p.longed {
				return
			}
			p.longed = true
			if v.viewProps().TouchResponder {
				// A view that may claim the touch as it moves on, as a text's sweep does, has it from here: its claim comes from the engine after the move, by when a scroll view may have taken the finger.
				in.blocking = v.id
			}
			in.report(p, driver.EventLongPress)
		})
	}
}

// stopsGlide reports whether a finger going down on n stopped a scroll view's glide, which is all it does.
func (in *touchInput) stopsGlide(n *touchNode) bool {
	for ; n != nil && n.kind != driver.KindModal; n = n.parent {
		if at, ok := in.gliding[n.id]; ok && in.now()-at < glideSilence {
			return true
		}
		if at, ok := in.stopped[n.id]; ok && in.now()-at < glideStop {
			return true
		}
	}
	return false
}

// moved follows a finger's move: far enough, it is no long press, and one along a scroll view around it that has room is a scroll rather than a press.
func (in *touchInput) moved(t driver.Touch) {
	if math.Hypot(float64(t.PagePosition.X-in.holdFrom.X), float64(t.PagePosition.Y-in.holdFrom.Y)) > driver.HoldSlop {
		in.cancelHolds()
	}
	if u := in.pull; u != nil && u.finger == t.ID {
		dx, dy := t.PagePosition.X-u.from.X, t.PagePosition.Y-u.from.Y
		if in.blocking == 0 && !u.view.deleted && !u.view.refreshing && dy >= u.view.refreshAt && dy > max(dx, -dx) {
			in.pull = nil
			in.cancelPress()
			in.refresh(u.view.id)
		}
	}
	p := in.press
	if p == nil || p.finger != t.ID {
		return
	}
	dx, dy := float64(t.PagePosition.X-p.ev.Page.X), float64(t.PagePosition.Y-p.ev.Page.Y)
	if math.Hypot(dx, dy) <= moveSlop {
		return
	}
	p.moved = true
	if f := in.finger(t.ID); in.blocking == 0 && f != nil && f.leaf.scrolls(math.Abs(dx) > math.Abs(dy)) {
		in.cancelPress()
	}
}

func (in *touchInput) end(t driver.Touch, phase driver.GesturePhase) {
	in.down = slices.DeleteFunc(in.down, func(f *fingerDown) bool { return f.touch.ID == t.ID })
	in.lifted, in.tapped = in.now(), true
	in.cancelHolds()
	if len(in.down) == 0 {
		// No responder outlives its touches, nor does what a long press kept for one that never claimed.
		in.blocking = 0
	}
	if in.pull != nil && in.pull.finger == t.ID {
		in.pull = nil
	}
	p := in.press
	if p == nil || p.finger != t.ID {
		return
	}
	in.cancelPress()
	if phase == driver.GestureCancelled || p.longed || p.view.deleted {
		return
	}
	if in.scene.reaches(p.view, t.PagePosition) {
		in.report(p, driver.EventPress)
	}
}

// cancelPress lets the press under way go: its view hears it come up, and nothing more.
func (in *touchInput) cancelPress() {
	p := in.press
	if p == nil {
		return
	}
	in.press = nil
	if p.stop != nil {
		p.stop()
	}
	in.report(p, driver.EventPressUp)
}

// report sends p's view an event it listens for.
func (in *touchInput) report(p *pressing, kind driver.EventKind) {
	if p.view.deleted || !p.view.events.Has(kind) {
		return
	}
	ev := p.ev
	ev.Kind = kind
	in.send(ev)
}

// dragged hears scroll view id start following a finger: the press on it ends, and the views stop hearing the fingers inside it, as on the other platforms, unless a responder blocks that.
func (in *touchInput) dragged(id driver.NodeID) {
	delete(in.gliding, id)
	if in.blocking != 0 {
		return
	}
	in.cancelHolds()
	in.take(func(f *fingerDown) bool { return f.leaf.inside(id) })
}

// take gives a scroll view the fingers that are its: the press of one ends, and the views hear them cancelled.
func (in *touchInput) take(its func(*fingerDown) bool) {
	ev := driver.Event{Kind: driver.EventTouch, Phase: driver.GestureCancelled, Time: in.now()}
	took := false
	for _, f := range in.down {
		if f.taken {
			continue
		}
		t := f.touch
		t.Changed = its(f)
		if t.Changed && in.press != nil && in.press.finger == t.ID {
			in.cancelPress()
		}
		took = took || t.Changed
		ev.Touches = append(ev.Touches, t)
	}
	if !took {
		return
	}
	in.scene.captureTouches(&ev)
	in.send(ev)
	for _, f := range in.down {
		f.taken = f.taken || its(f)
	}
}

// glides hears a glide of scroll view id begin or end.
func (in *touchInput) glides(id driver.NodeID, on bool) {
	if on {
		in.gliding[id] = in.now()
		return
	}
	delete(in.gliding, id)
	in.stopped[id] = in.now()
}

// scrolled hears scroll view id move, which keeps a glide under way. One silent for glideSilence is over: its end was missed, and what moves the view now is something else.
func (in *touchInput) scrolled(id driver.NodeID) {
	at, ok := in.gliding[id]
	if !ok {
		return
	}
	if in.now()-at >= glideSilence {
		delete(in.gliding, id)
		return
	}
	in.gliding[id] = in.now()
}

// clicked hears a click ArkUI reported on view id. One a finger made was pressed with its touches; the others are a screen reader's activation, which presses the view at its origin.
func (in *touchInput) clicked(id driver.NodeID) {
	if len(in.down) > 0 || in.tapped && in.now()-in.lifted < tapEcho {
		return
	}
	n := in.scene.nodes[id]
	for n != nil && !n.events.Has(driver.EventPress) {
		if n.kind == driver.KindModal {
			return
		}
		n = n.parent
	}
	if n == nil {
		return
	}
	in.send(driver.Event{Kind: driver.EventPress, ID: n.id, Page: in.scene.pagePoint(n, driver.Point{}), Count: 1})
}

// forget drops what follows view id, which was deleted.
func (in *touchInput) forget(id driver.NodeID) {
	delete(in.gliding, id)
	delete(in.stopped, id)
	if in.blocking == id {
		in.blocking = 0
	}
}

// pressOutside reports a finger going down at to each shown view listening for presses outside it that holds neither the point nor hit.
func (in *touchInput) pressOutside(hit *touchNode, at driver.Point) {
	var ids []driver.NodeID
	for id, n := range in.scene.nodes {
		if !n.events.Has(driver.EventPressOutside) || hit.inside(id) || !in.scene.shown(n) {
			continue
		}
		if p, ok := in.scene.surfacePoint(n, at); ok && (driver.Bounds{Size: n.frame.Size}).Contains(p) {
			st := in.scene.shownStyle(n)
			if cp := st.ClipPath(); cp == nil || cp.Contains(n.frame.Size, p) {
				continue
			}
		}
		ids = append(ids, id)
	}
	slices.Sort(ids)
	for _, id := range ids {
		in.send(driver.Event{Kind: driver.EventPressOutside, ID: id, Point: at})
	}
}

// inside reports whether n is view id or in it.
func (n *touchNode) inside(id driver.NodeID) bool {
	for ; n != nil; n = n.parent {
		if n.id == id {
			return true
		}
	}
	return false
}

// scrolls reports whether a scroll view around n, n included, has room to scroll along an axis.
func (n *touchNode) scrolls(horizontal bool) bool {
	for ; n != nil && n.kind != driver.KindModal; n = n.parent {
		if n.kind != driver.KindScroll || n.zoom <= 1 && n.horizontal != horizontal {
			continue
		}
		if n.zoom > 1 || horizontal && n.content.Width > n.frame.Size.Width ||
			!horizontal && (n.refreshable || n.content.Height > n.frame.Size.Height) {
			return true
		}
	}
	return false
}

// shown reports whether n is in the tree with nothing around it hidden.
func (s *touchScene) shown(n *touchNode) bool {
	for ; n != nil; n = n.parent {
		if s.shownStyle(n).Hidden {
			return false
		}
		if n.id == s.root {
			return true
		}
	}
	return false
}

// leafAt is the view a finger at the page point p goes down on, nil for none.
func (s *touchScene) leafAt(p driver.Point) *touchNode {
	root := s.nodes[s.root]
	if root == nil {
		return nil
	}
	return s.hit(root, p)
}

// pressable is the view a press on n at the page point p goes to: the nearest that takes presses, n included, within the modal it is in. Native content, such as a text field's or a web page's, takes its own touches, and so does a screen's system header, drawn over the screen's content.
func (s *touchScene) pressable(n *touchNode, p driver.Point) *touchNode {
	if n != nil && n.native {
		return nil
	}
	var found *touchNode
	for ; n != nil; n = n.parent {
		if found == nil && n.events.Pressable() {
			found = n
		}
		if n.header > 0 {
			if at, ok := s.surfacePoint(n, p); ok && at.Y >= 0 && at.Y < n.header {
				return nil
			}
		}
		if n.kind == driver.KindModal {
			break
		}
	}
	return found
}

// pagePoint is where the point p in n is on the page.
func (s *touchScene) pagePoint(n *touchNode, p driver.Point) driver.Point {
	for ; n != nil; n = n.parent {
		f := n.shownFrame()
		p.X += f.Origin.X
		p.Y += f.Origin.Y
		if q := n.parent; q != nil && q.kind == driver.KindScroll {
			if q.zoom > 0 {
				p.X *= driver.Points(q.zoom)
				p.Y *= driver.Points(q.zoom)
			}
			p.X -= q.offset.X
			p.Y -= q.offset.Y
		}
	}
	return p
}
