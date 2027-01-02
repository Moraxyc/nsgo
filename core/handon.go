package core

import (
	"slices"

	"github.com/nsgo-dev/nsgo/internal/driver"
)

// A Dynamic that runs again hands the views it built before on to what it
// builds now: a new node in the place of an old one of the same kind takes
// the old one's ID and what was sent for it, so the platform keeps its
// native view (a scroll view's offset and an input's text, selection and
// focus among it) and only gets what changed,
// as NSH's reconcile_region keeps a region's nodes. The old nodes and their
// bindings still go, so nothing of a run binds against what replaced it.

// handOn hands the native views of old, a region's children before it ran
// again, on to what took their places among its children now. The caller
// discards old, then installs any returned focusStart so Tab goes on from
// the removed view's place among the kept views.
func (t *Tree) handOn(region *node, old []*node) (place focusStart, setPlace, started bool) {
	if len(old) == 0 || len(region.children) == 0 {
		return focusStart{}, false, false
	}
	var pairs [][2]*node
	pairs = t.matchViews(pairs, appendHandOnViews(nil, old), appendHandOnViews(nil, region.children), true)
	if len(pairs) == 0 {
		return focusStart{}, false, false
	}
	handed := make(map[*node]*node, len(pairs))
	for _, p := range pairs {
		handed[p[0]] = p[1]
	}
	keepFocus := t.focus == nil || handed[t.focus] != nil || !inOldRegion(old, t.focus)
	if !keepFocus {
		rect := t.surfaceBoundsUncached(t.focus)
		if s := t.handOnPlace(region, old, handed, t.focus, rect); s.parent != nil {
			place, setPlace, started = s, true, true
		}
	} else if t.focusStart.parent != nil {
		if s, ok := t.handOnFocusStart(region, old, handed, t.focusStart); ok {
			place, setPlace = s, true
		}
	}
	for _, p := range pairs {
		t.takeView(p[0], p[1], keepFocus)
	}
	// Each parent lists the new node where it listed the old one: a kept
	// parent, or the one outside the region, in what it was sent.
	for _, p := range pairs {
		o, n := p[0], p[1]
		sp := n.sent.parent
		if sp == nil {
			continue
		}
		if np, ok := handed[sp]; ok {
			n.sent.parent, sp = np, np
		}
		if i := slices.Index(sp.sent.children, o); i >= 0 {
			sp.sent.children[i] = n
		}
	}
	return place, setPlace, started
}

// matchViews pairs the views of old with those of now that take their
// places, and their children likewise: a view with a TestID takes the
// place of the one with its TestID, any other that of the next one of its
// kind with none, in order. certain reports that every level from the
// region or a TestID match down to old held the same number of views of
// each form without a TestID. A pair that is not certain does not take
// the focus or an uncontrolled input's text, which belong to the item.
func (t *Tree) matchViews(pairs [][2]*node, old, now []*node, certain bool) [][2]*node {
	if len(old) == 0 || len(now) == 0 {
		return pairs
	}
	used := make([]bool, len(old))
	next := 0
	for _, n := range now {
		if n.created || !handsOn(n) {
			continue
		}
		id := n.props.TestID
		at := -1
		for i, o := range old {
			if used[i] || o.props.TestID != id || id == "" && i < next {
				continue
			}
			if sameView(o, n) {
				at = i
				break
			}
			if id != "" {
				break
			}
		}
		if at < 0 {
			continue
		}
		used[at] = true
		if id == "" {
			next = at + 1
		}
		o := old[at]
		pairCertain := id != ""
		if id == "" {
			form := viewFormOf(n)
			pairCertain = certain && handOnFormCount(old, form, true) == handOnFormCount(now, form, false)
		}
		if !pairCertain && t.itemBound(o, n) {
			continue
		}
		// A focused view only hands on to a view that takes focus; otherwise
		// it leaves the tree so OnBlur runs and Tab goes on from its place.
		if t.holdsFocus(o) && !isNodeFocusStop(n) {
			continue
		}
		pairs = append(pairs, [2]*node{o, n})
		pairs = t.matchViews(pairs, appendHandOnViews(nil, o.children), appendHandOnViews(nil, n.children), pairCertain)
	}
	return pairs
}

// holdsFocus reports whether o holds focus state that belongs to the view.
func (t *Tree) holdsFocus(o *node) bool {
	if o == t.focus || o == t.blurredHidden || o == t.focusVisibleOn {
		return true
	}
	if page := t.coveredPage(o); page != nil && page.screen.focus == o {
		return true
	}
	return false
}

// itemBound reports whether the pair carries state that belongs to the
// item: the focus or an uncontrolled input's text.
func (t *Tree) itemBound(o, n *node) bool {
	if t.holdsFocus(o) {
		return true
	}
	return o.input != nil && o.input.valueFn == nil || n.input != nil && n.input.valueFn == nil
}

// handOnPlace maps the place of n (inside old, before discard) onto the new
// tree using handed. rect is in surface coordinates.
func (t *Tree) handOnPlace(region *node, old []*node, handed map[*node]*node, n *node, rect Bounds) focusStart {
	for child := n; child != nil; child = child.parent {
		if h := child.hoist; h != nil && h.host != nil {
			host := h.host
			if host.deleted {
				return focusStart{}
			}
			s := focusStart{parent: host, hosted: true, rect: rect}
			if np, ok := handed[host]; ok {
				s.parent = np
			}
			for i := slices.Index(host.hosted, child) - 1; i >= 0; i-- {
				if !host.hosted[i].deleted && !inOldRegion(old, host.hosted[i]) {
					s.after = host.hosted[i]
					break
				}
			}
			s.rect.Origin = minus(s.rect.Origin, t.placeOrigin(host))
			return s
		}
		p := child.parent
		if p == nil || p.deleted {
			return focusStart{}
		}
		siblings := p.childrenInTree()
		if p == region {
			siblings = old
		}
		if idx := slices.Index(siblings, child); idx > 0 {
			for i := idx - 1; i >= 0; i-- {
				if vOld, vNew := lastHandedIn(siblings[i], handed); vNew != nil {
					s := focusStart{parent: vNew.parent, after: vNew, rect: rect}
					s.rect.Origin = minus(s.rect.Origin, t.placeOrigin(vOld.parent))
					return s
				}
			}
		}
		if np, ok := handed[p]; ok {
			s := focusStart{parent: np, rect: rect}
			s.rect.Origin = minus(s.rect.Origin, t.placeOrigin(p))
			return s
		}
		if p == region {
			s := focusStart{parent: region, rect: rect}
			s.rect.Origin = minus(s.rect.Origin, t.placeOrigin(region))
			return s
		}
	}
	return focusStart{}
}

// handOnFocusStart maps an existing focusStart inside old (or after one of
// old in region) onto the kept views in handed.
func (t *Tree) handOnFocusStart(region *node, old []*node, handed map[*node]*node, s focusStart) (focusStart, bool) {
	if s.parent == region && s.after != nil {
		if idx := slices.Index(old, s.after); idx >= 0 {
			for i := idx; i >= 0; i-- {
				if _, vNew := lastHandedIn(old[i], handed); vNew != nil {
					return focusStart{parent: vNew.parent, after: vNew, rect: s.rect}, true
				}
			}
			return focusStart{parent: region, rect: s.rect}, true
		}
		return focusStart{}, false
	}
	if !inOldRegion(old, s.parent) {
		return focusStart{}, false
	}
	rect := s.rect
	origin := t.placeOrigin(s.parent)
	rect.Origin = Point{X: rect.Origin.X + origin.X, Y: rect.Origin.Y + origin.Y}
	if s.list == nil {
		if !s.hosted && s.after != nil {
			siblings := s.parent.childrenInTree()
			if idx := slices.Index(siblings, s.after); idx >= 0 {
				for i := idx; i >= 0; i-- {
					if vOld, vNew := lastHandedIn(siblings[i], handed); vNew != nil {
						next := focusStart{parent: vNew.parent, after: vNew, rect: rect}
						next.rect.Origin = minus(next.rect.Origin, t.placeOrigin(vOld.parent))
						return next, true
					}
				}
			}
		}
		if np, ok := handed[s.parent]; ok {
			next := focusStart{parent: np, hosted: s.hosted, rect: rect}
			next.rect.Origin = minus(next.rect.Origin, t.placeOrigin(s.parent))
			return next, true
		}
	}
	next := t.handOnPlace(region, old, handed, s.parent, rect)
	return next, next.parent != nil
}

// lastHandedIn returns the last non-hoisted view in n (in tree order) that
// handed on to a node in the new tree, with its counterpart.
func lastHandedIn(n *node, handed map[*node]*node) (o, nw *node) {
	if n.hoist != nil {
		return nil, nil
	}
	if n.kind != 0 {
		if nw := handed[n]; nw != nil {
			return n, nw
		}
		return nil, nil
	}
	if n.place != nil || n.held != nil {
		return nil, nil
	}
	for _, c := range slices.Backward(n.childrenInTree()) {
		if o, nw := lastHandedIn(c, handed); nw != nil {
			return o, nw
		}
	}
	return nil, nil
}

// inOldRegion reports whether n is one of old or inside one.
func inOldRegion(old []*node, n *node) bool {
	for ; n != nil; n = n.parent {
		if slices.Contains(old, n) {
			return true
		}
	}
	return false
}

// viewForm is what sameView requires of a pair beyond created and handsOn.
type viewForm struct {
	kind                       driver.ViewKind
	text, scroll, image, input bool
	multiline, masked          bool
}

func viewFormOf(n *node) viewForm {
	f := viewForm{kind: n.kind, text: n.text != nil, scroll: n.scroll != nil, image: n.image != nil, input: n.input != nil}
	if i := n.input; i != nil {
		f.multiline, f.masked = i.config.Multiline, i.config.Masked
	}
	return f
}

// handOnFormCount counts the views of form without a TestID that may take
// a view's place from old or now.
func handOnFormCount(list []*node, form viewForm, old bool) int {
	count := 0
	for _, n := range list {
		if n.props.TestID != "" || n.created != old || !handsOn(n) || viewFormOf(n) != form {
			continue
		}
		count++
	}
	return count
}

// appendHandOnViews is appendNative stopping at Holder place and root regions:
// handsOn checks x.place and x.held, which only sit on kind == 0 region nodes,
// so recursing through them would hand a Holder's views to a new Dynamic run.
func appendHandOnViews(out, children []*node) []*node {
	for _, c := range children {
		switch {
		case c.kind == 0:
			if c.place != nil || c.held != nil {
				continue
			}
			out = appendHandOnViews(out, c.children)
		case (c.nodeExtra == &zeroExtra || (c.hoist == nil && c.attach == nil && c.accessory == nil && c.pip == nil)) && !c.headerView && !c.inputBar:
			out = append(out, c)
		}
	}
	return out
}

// sameView reports whether n may take o's view.
func sameView(o, n *node) bool {
	return o.created && handsOn(o) && viewFormOf(o) == viewFormOf(n)
}

// handsOn reports whether n's view may pass from one node to another: a
// plain view, a text, an image, a scroll view or an input, not one whose
// platform state the new node would build again, as a list's, a hosted
// view's, an animated one's or one placed elsewhere (docs/architecture/core.md
// says why each is made again).
func handsOn(n *node) bool {
	if n.kind == 0 || n.deleted || n.hasFlag(flagElement) || n.headerView || n.inputBar || n.isStack ||
		n.style.Animated != nil || (n.text != nil && n.text.attachments > 0) {
		return false
	}
	x := n.nodeExtra
	if x == &zeroExtra {
		return true
	}
	return x.anim == nil && x.match == "" && x.follow == nil && x.hoist == nil && len(x.hosted) == 0 &&
		x.attach == nil && x.screen == nil && x.list == nil && x.canvas == nil && x.gpu == nil && x.shader == nil &&
		x.fx == nil && x.web == nil && x.video == nil && x.native == nil && x.table == nil && x.accessory == nil && x.pip == nil &&
		x.place == nil && x.held == nil && x.elemState == nil && x.selection == nil && x.edgeBar == nil &&
		x.cursorPixels == nil && x.drop == nil
}

// takeView has n take o's view: its ID and what was sent for it. o goes
// with its region's other old nodes, its view staying.
func (t *Tree) takeView(o, n *node, keepFocus bool) {
	id := n.id
	t.nodes[id] = nil
	t.free = append(t.free, id)
	n.id = o.id
	t.nodes[n.id] = n
	// What mounting n asked of its view goes to the one it takes, but
	// where a scroll view starts: the kept one has started.
	kept := t.commands[:0]
	for _, it := range t.commands {
		if it.ID == id {
			if n.scroll != nil && (it.Kind == driver.ItemScrollTo || it.Kind == driver.ItemScrollBy) {
				continue
			}
			it.ID = n.id
		}
		kept = append(kept, it)
	}
	clear(t.commands[len(kept):])
	t.commands = kept
	n.created = true
	n.sent = o.sent
	n.sent.children = slices.Clone(o.sent.children)
	for _, c := range n.sent.children {
		if c.sent.parent == o {
			c.sent.parent = n
		}
	}
	// Its frame goes again, a frame no view has, so its OnLayout hears it.
	n.sent.frame = Bounds{Size: Size{Width: -1}}
	if o.hasFlag(flagSentVSOwned) {
		n.flags |= flagSentVSOwned
	}
	n.transformed = o.transformed
	t.takeBound(id, o, n)
	if o.scroll != nil && n.scroll != nil {
		t.takeScroll(o, n)
	}
	if oi, ni := o.input, n.input; oi != nil && ni != nil {
		t.takeInput(n, oi, ni)
		t.markResolve(n) // a multiline field measures its value
	}
	takeViewMenu(o, n)
	t.takeFocus(o, n, keepFocus)
	if o.states&stateHovered != 0 {
		// The pointer stays over the view, whose platform reports no
		// second enter: n is hovered until the leave.
		t.setState(n, stateHovered, true)
	}
	o.flags |= flagHandedOn
	n.childrenDirty = true
	t.mark(n)
}

// takeBound rewrites animated value bindings queued under n's temporary
// ID onto the kept view's ID, and unbinds any old bindings n dropped.
func (t *Tree) takeBound(oldID NodeID, o, n *node) {
	if n.bound != nil {
		kept := t.anim.ops[:0]
		for _, op := range t.anim.ops {
			if op.View == oldID {
				continue
			}
			kept = append(kept, op)
		}
		clear(t.anim.ops[len(kept):])
		t.anim.ops = kept
	}
	if o.bound == nil && n.bound == nil {
		return
	}
	var want boundValues
	if n.bound != nil {
		want = *n.bound
	}
	if o.bound != nil {
		cp := *o.bound
		n.ownExtra().bound = &cp
	} else if n.nodeExtra != &zeroExtra {
		n.nodeExtra.bound = nil
	}
	t.rebind(n, want)
}

// takeScroll has scroll view n take what scroll view o's native view holds,
// seeds fresh OffsetValues from its preserved offset, and tells n's OnScroll
// where the view stands once this commit's layout has run.
func (t *Tree) takeScroll(o, n *node) {
	os, ns := o.scroll, n.scroll
	ns.sent, ns.sentContent, ns.sentFitted = os.sent, os.sentContent, os.sentFitted
	ns.Tracker, ns.zoom, ns.latest, ns.reported = os.Tracker, os.zoom, os.latest, os.reported
	ns.dragging, ns.animating, ns.programmatic = os.dragging, os.animating, os.programmatic
	if n.bound != nil && n.bound.scroll != (AnimatedXY{}) {
		var ob AnimatedXY
		if o.bound != nil {
			ob = o.bound.scroll
		}
		if x := n.bound.scroll.X; x != nil && ob.X != x && ns.Offset.X != 0 {
			x.Set(float64(ns.Offset.X))
		}
		if y := n.bound.scroll.Y; y != nil && ob.Y != y && ns.Offset.Y != 0 {
			y.Set(float64(ns.Offset.Y))
		}
	}
	if ns.on.onScroll != nil && (ns.Offset != (Point{}) || ns.on.offset != (Point{}) || ns.zoom != ns.config.ZoomScale) {
		ns.reportHandOn = true
		t.after(n, func() { t.reportHandedOnScroll(n) })
	}
}

func (t *Tree) reportHandedOnScroll(n *node) {
	sc := n.scroll
	if sc == nil || !sc.reportHandOn || n.h.scroll == nil || sc.on.onScroll == nil {
		return
	}
	sc.reportHandOn = false
	sc.stopWaiting()
	p := t.visibleScrollOffset(n)
	if sc.on.throttle > 0 {
		sc.latest = p
		sc.reported = n.owner.rt.clock.Now()
	}
	e := n.scrollEvent(p)
	e.Stale = false
	sc.on.onScroll(e)
}

// takeInput has field ni take what field oi's view holds: what was sent
// for it, and the text the user typed into an uncontrolled field, which
// the view keeps with its selection. A controlled field shows its value.
func (t *Tree) takeInput(n *node, oi, ni *inputNode) {
	ni.sent, ni.shown, ni.count, ni.edits, ni.composing, ni.composed = oi.sent, oi.shown, oi.count, oi.edits, oi.composing, oi.composed
	if ni.valueFn == nil {
		ni.value = oi.value
	}
	ni.scroll, ni.platformScroll = oi.scroll, oi.platformScroll
	ni.reported, ni.reportedOK = oi.reported, oi.reportedOK
	if ni.config.Multiline && ni.onScroll != nil && ni.scroll.Offset != (Point{}) {
		ni.reportHandOn = true
		t.after(n, func() { t.reportHandedOnInputScroll(n) })
	}
}

func (t *Tree) reportHandedOnInputScroll(n *node) {
	in := n.input
	if in == nil || !in.reportHandOn || !in.config.Multiline || in.onScroll == nil {
		return
	}
	in.reportHandOn = false
	e := t.inputScrollEvent(n, in.scroll.Offset)
	e.Stale = false
	in.onScroll(e)
}

// takeFocus has n take o's place in the focus: the platform's focus
// stays on the view n took, so n is focused, focus-visible and within
// the focus as o was, and neither hears a blur, a focus or a focus
// crossing.
func (t *Tree) takeFocus(o, n *node, keepFocus bool) {
	if !keepFocus {
		return
	}
	if t.focus == o {
		t.focus = n
		t.setState(n, stateFocused, true)
	}
	if t.blurredHidden == o {
		t.blurredHidden = n
	}
	if page := t.coveredPage(n); page != nil && page.screen.focus == o {
		page.screen.focus = n
	}
	if t.focusVisibleOn == o {
		t.focusVisibleOn = n
		t.setState(n, stateFocusVisible, true)
	}
	if i := slices.Index(t.focusChain, o); i >= 0 {
		t.focusChain[i] = n
		t.setState(n, stateFocusWithin, true)
	}
}
