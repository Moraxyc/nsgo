package core

import (
	"slices"
	"time"

	"github.com/nsgo-dev/nsgo/internal/driver"
	"github.com/nsgo-dev/nsgo/internal/layout"
)

// What the frames, inserts, deletes and matches of a commit animate on. Emitting them says nothing of it: once the rounds are over, resolveLayoutMotion gives each item its transition, so a backend only plays what an item carries.

// leavingView is the ItemDelete at item of a view n whose native parent the commit keeps: the top of a subtree it deletes.
type leavingView struct {
	item      int
	n, parent *node
}

// reframed is a view whose frame the commit changed, the frame it had before, and whether that is the empty one of a view hidden until now.
type reframed struct {
	n     *node
	was   Bounds
	shown bool
}

// layoutCall is what a Ref.AnimateLayout asks of the next commit: to animate what changes in n and what that pushes or resizes around it.
//
// What it pushes is worked out from the frames alone. When n takes another frame or margin, comes or goes, the views beside it may have moved with it, so all that did are the call's; when that resized their parent, so are the views beside the parent, and on up to a parent that kept its size, which nothing passes. A view resized on the way may have moved what it holds, so that is the call's as well, down to views that kept their size. A view placed absolutely pushes nothing, and only moves with the view its insets are from.
type layoutCall struct {
	n      *node
	a      LayoutAnimation
	ends   []layoutEnd
	margin layout.Rect[float32]

	// group is the index of the last of the calls that move the same views, and update that call's Update.
	group  int
	update *LayoutTransition
	// pushed are the parents, n's first, whose children the call moves.
	pushed []*node
	// top is an absolute view the call resized as the last of them, which moves nothing around it.
	top *node
	// plays says that an item of the commit animates for the call, or for one of its group, and travel is the farthest that one of their frames goes.
	plays  bool
	travel Points
}

// layoutEnd is an OnEnd and the owner it runs under.
type layoutEnd struct {
	owner *Scope
	fn    func()
}

// takes is how long c animates: the longest of its phases, a spring for as far as it moves a view, and 0 when it moves nothing.
func (c *layoutCall) takes() time.Duration {
	if !c.plays {
		return 0
	}
	return (&LayoutAnimation{Create: c.a.Create, Update: c.update, Delete: c.a.Delete}).EndFor(c.travel)
}

// layoutMotion is what resolving a commit's layout animations looks up.
type layoutMotion struct {
	t      *Tree
	frames map[*node]Bounds // the frames before the commit of the views that took others
}

// animateLayout animates the next commit's changes around n with a (Ref.AnimateLayout), in place of an earlier call of n's for that commit, whose OnEnd runs with a's.
func (t *Tree) animateLayout(n *node, a LayoutAnimation) {
	c := layoutCall{n: n, margin: n.roundedLayout().Margin}
	if i := slices.IndexFunc(t.layoutCalls, func(c layoutCall) bool { return c.n == n }); i >= 0 {
		c = t.layoutCalls[i]
		t.layoutCalls = slices.Delete(t.layoutCalls, i, i+1)
	}
	c.a = a
	if a.OnEnd != nil {
		owner := t.rt.owner
		if owner == nil {
			owner = t.root
		}
		c.ends = append(c.ends, layoutEnd{owner, a.OnEnd})
	}
	t.layoutCalls = append(t.layoutCalls, c)
	t.changed = true
}

// layoutCallAround returns the call of n or the nearest view around it, or nil.
func (t *Tree) layoutCallAround(n *node) *layoutCall {
	for ; n != nil && len(t.layoutCalls) > 0; n = n.parent {
		if c := t.layoutCallOn(n); c != nil {
			return c
		}
	}
	return nil
}

// layoutCallOn returns the call of n itself, or nil.
func (t *Tree) layoutCallOn(n *node) *layoutCall {
	for i := range t.layoutCalls {
		if c := &t.layoutCalls[i]; c.n == n {
			return c
		}
	}
	return nil
}

// layoutMotion works out what each of the commit's calls moves, and which of them share an Update.
func (t *Tree) layoutMotion() layoutMotion {
	m := layoutMotion{t: t}
	if len(t.layoutCalls) == 0 {
		return m
	}
	m.frames = make(map[*node]Bounds, len(t.reframed))
	for _, r := range t.reframed {
		if _, ok := m.frames[r.n]; !ok {
			m.frames[r.n] = r.was
		}
	}
	for i := range t.layoutCalls {
		m.push(&t.layoutCalls[i])
	}
	calls := t.layoutCalls
	for i := range calls {
		calls[i].group = i
	}
	// Taken again until no pair changes it, as calls may meet through others.
	for changed := true; changed; {
		changed = false
		for i := range calls {
			for j := range i {
				if a, b := &calls[i], &calls[j]; a.group != b.group && (m.meets(a, b) || m.meets(b, a)) {
					a.group = max(a.group, b.group)
					b.group, changed = a.group, true
				}
			}
		}
	}
	for i := range calls {
		calls[i].update = calls[calls[i].group].a.Update
	}
	return m
}

// moved reports whether n took another frame in this commit, and resized whether of another size.
func (m *layoutMotion) moved(n *node) (moved, resized bool) {
	was, ok := m.frames[n]
	return ok && was != n.frame, ok && was.Size != n.frame.Size
}

// push finds the parents whose children c moves.
func (m *layoutMotion) push(c *layoutCall) {
	c.pushed, c.top, c.plays, c.travel = c.pushed[:0], nil, false, 0
	n, t := c.n, m.t
	p := n.nativeParent()
	if n.deleted {
		p = nil
		for _, l := range t.leaving {
			if l.n == n {
				p = l.parent
			}
		}
	} else if moved, _ := m.moved(n); !moved && c.margin == n.roundedLayout().Margin && !t.comes(n) {
		return
	}
	for ; p != nil && n.pushes(); n, p = p, p.nativeParent() {
		c.pushed = append(c.pushed, p)
		if _, resized := m.moved(p); !resized {
			return
		}
	}
	if n != c.n {
		c.top = n
	}
}

// comes reports whether the commit creates n's view.
func (t *Tree) comes(n *node) bool {
	return slices.ContainsFunc(t.items, func(it driver.MountItem) bool { return it.Kind == driver.ItemCreate && it.ID == n.id })
}

// pushes reports whether n takes room from the views beside it.
func (n *node) pushes() bool { return n.inFlow() && !n.isRoot && n.style.Position != Absolute }

// pushes reports whether c moves what p holds.
func (m *layoutMotion) pushes(c *layoutCall, p *node) bool {
	for p != nil {
		if slices.Contains(c.pushed, p) {
			return true
		}
		if _, resized := m.moved(p); !resized {
			return false
		}
		p = m.placer(p)
	}
	return false
}

// placer returns the view whose layout moves n as what it holds is pushed: its parent or, for an absolute view, the one its insets are from, when that was resized. It is nil when nothing pushes n.
func (m *layoutMotion) placer(n *node) *node {
	if !n.inFlow() {
		return nil
	}
	p := n.nativeParent()
	if n.style.Position != Absolute {
		return p
	}
	for ; p != nil && p.style.Position == Static && !p.isRoot; p = p.nativeParent() {
		if moved, _ := m.moved(p); moved {
			return m.placer(p) // n's frame makes up for the move
		}
	}
	if p != nil {
		if _, resized := m.moved(p); resized {
			return p
		}
	}
	return nil
}

// meets reports whether b moves views that a moves too, or a's own.
func (m *layoutMotion) meets(a, b *layoutCall) bool {
	if moved, _ := m.moved(a.n); moved && m.pushes(b, m.placer(a.n)) {
		return true
	}
	return slices.ContainsFunc(a.pushed, func(p *node) bool { return m.pushes(b, p) })
}

// maxLeads is how many views placed by another are followed to a call, as an overlay may open from one in another overlay.
const maxLeads = 8

// callOf returns the call that moves n, which took another frame, or nil: of the views from n up, the first that has a call or that one moves. A view placed by another one, as an overlay by its anchor, moves with that.
func (m *layoutMotion) callOf(n *node, leads int) *layoutCall {
	calls := m.t.layoutCalls
	if len(calls) == 0 {
		return nil
	}
	placer := m.placer(n)
	for x := n; x != nil; x = x.parent {
		if c := m.t.layoutCallOn(x); c != nil {
			return c
		}
		if x != n && x != placer {
			continue
		}
		for i := len(calls) - 1; i >= 0; i-- {
			if c := &calls[i]; x == n && c.top == n || x == placer && slices.Contains(c.pushed, x) {
				return c
			}
		}
		if x == placer {
			if _, resized := m.moved(x); resized {
				placer = m.placer(x)
			} else {
				placer = nil
			}
		}
	}
	if leads == maxLeads {
		return nil
	}
	for x := n.ledBy(); x != nil; x = x.nativeParent() {
		if moved, _ := m.moved(x); moved {
			if c := m.callOf(x, leads+1); c != nil {
				return c
			}
		}
	}
	return nil
}

// ledBy returns the view that places n from outside its parent: an overlay's anchor, what a follower follows, or nil.
func (n *node) ledBy() *node {
	var r *Ref
	if h := n.hoist; h != nil && h.overlay != nil {
		r = h.overlay.Anchor
	} else if n.follow != nil {
		r = n.follow.target
	}
	if r == nil || r.n == nil || r.n.deleted {
		return nil
	}
	return r.n
}

// resolveLayoutMotion sets what the items of this commit animate on as their Payload. DevTools has it run after each round too, so it works out every item anew.
//
// A frame lands at once when its view is new, a modal or in a list's cell that now shows another row, whose old frame was that row's, and when DisplayNone hides the view or hid it until this commit, as a hidden view's frame is empty. Else it moves on the view's own transition (TransitionLayout, FollowTransition), else on the Update of the call that moves it (layoutCall), and else goes on with the motion the view may be in (driver.LayoutContinue), so what moves together stays together, unless the surface got another size. Within a view with a call, the top view of each subtree the commit adds appears on Create, that of each it deletes leaves on Delete, and a match moves on Update; modals do none of it. Reduced motion lands everything.
func (t *Tree) resolveLayoutMotion() {
	ongoing := t.commitStart.Before(t.layoutWas) && !t.resized
	if !ongoing && len(t.layoutCalls) == 0 && len(t.transits) == 0 && !t.followersMove() || t.root.Env().reduce.GetUntracked() {
		return
	}
	m := t.layoutMotion()
	play := func(c *layoutCall, tr *LayoutTransition) *LayoutTransition {
		c.plays = c.plays || tr != nil
		return tr
	}
	var created map[NodeID]bool
	var shown map[*node]bool // hidden until now
	for _, r := range t.reframed {
		if r.shown {
			if shown == nil {
				shown = map[*node]bool{}
			}
			shown[r.n] = true
		}
	}
	var replaced []NodeID // by a match, so hidden already
	hasTransition := false
	leaving := t.leaving
	for i := range t.items {
		it := &t.items[i]
		var tr *LayoutTransition
		switch it.Kind {
		case driver.ItemCreate:
			if created == nil {
				created = map[NodeID]bool{}
			}
			created[it.ID] = true
			continue
		case driver.ItemInsert:
			if created[it.ID] && !created[it.Parent] {
				if n := t.node(it.ID); n != nil && n.kind != driver.KindModal {
					if c := t.layoutCallAround(n); c != nil {
						tr = play(c, c.a.Create)
					}
				}
			}
		case driver.ItemDelete:
			if len(leaving) > 0 && leaving[0].item == i {
				if !created[it.ID] && !slices.Contains(replaced, it.ID) {
					c := t.layoutCallAround(leaving[0].n)
					if c == nil {
						c = t.layoutCallAround(leaving[0].parent)
					}
					if c != nil {
						tr = play(c, c.a.Delete)
					}
				}
				leaving = leaving[1:]
			}
			delete(created, it.ID)
		case driver.ItemMatch:
			if c := t.layoutCallAround(t.node(it.ID)); c != nil {
				tr = play(c, c.update)
				t.noteLayoutMotion(tr)
				replaced = append(replaced, it.Before)
			}
		case driver.ItemFrame:
			n := t.node(it.ID)
			if created[it.ID] || n == nil || n.kind == driver.KindModal || n.hidden || shown[n] || t.showsAnotherRow(n) {
				break
			}
			if tr = n.ownFrameTransition(); tr == nil {
				if c := m.callOf(n, 0); c != nil {
					tr = play(c, c.update)
					c.travel = max(c.travel, frameTravel(m.frames[n], n.frame))
				}
			}
			if tr != nil {
				t.noteLayoutMotion(tr)
			} else if ongoing {
				it.Payload = driver.LayoutContinue{}
				continue
			}
		default:
			continue
		}
		it.Payload = nil
		if tr != nil {
			it.Payload = tr
			hasTransition = true
		}
	}
	if hasTransition && t.devSource == nil && t.devDrawn == nil {
		if d := t.ensureDevDrawn(); d != nil {
			for id := range created {
				delete(d.views, id)
			}
			restored := make(map[NodeID]bool, len(t.reframed))
			for _, r := range t.reframed {
				if r.n != nil && !restored[r.n.id] {
					restored[r.n.id] = true
					if v := d.views[r.n.id]; v != nil {
						v.laid = r.was
					}
				}
			}
			d.synced = 0
		}
	}
	for i := range t.layoutCalls {
		c := &t.layoutCalls[i]
		for _, o := range t.layoutCalls {
			if o.group == c.group {
				c.plays, c.travel = c.plays || o.plays, max(c.travel, o.travel)
			}
		}
	}
}

// ownFrameTransition returns the transition that n itself has for its new frame, or nil.
func (n *node) ownFrameTransition() *LayoutTransition {
	if f := n.follow; f != nil && f.moved != nil {
		return f.moved
	}
	if n.transit {
		return n.style.Transition.Layout()
	}
	return nil
}

// followersMove reports whether a follower goes to another view on its FollowTransition in this commit.
func (t *Tree) followersMove() bool {
	for _, n := range t.followers {
		if n.follow.moved != nil {
			return true
		}
	}
	return false
}

// showsAnotherRow reports whether n is in a List cell that this commit gave another row.
func (t *Tree) showsAnotherRow(n *node) bool {
	for ; n != nil; n = n.parent {
		if n.reusedIn == t.commits {
			return true
		}
	}
	return false
}

// layoutMotionSlack is how much later than its own time a layout animation may be over, as the platform starts it when its batch arrives and again after a stalled first frame.
const layoutMotionSlack = 250 * time.Millisecond

// noteLayoutMotion records that a view may move on tr from this commit on.
func (t *Tree) noteLayoutMotion(tr *LayoutTransition) {
	if tr == nil {
		return
	}
	end := tr.End()
	if tr.Curve == LayoutSpring {
		// End is for a move of one point: a long one, or one that begins fast, takes up to about twice as long to settle.
		end *= 2
	}
	if until := t.commitStart.Add(end + layoutMotionSlack); until.After(t.layoutUntil) {
		t.layoutUntil = until
	}
}
