package core

import (
	"iter"
	"maps"
	"math"
	"slices"

	"github.com/nsgo-dev/nsgo/internal/driver"
)

// focusStart is where Tab and MoveFocus go on from while nothing has the focus, once the view that had it left the tree: the place it stood at, as browsers' sequential focus navigation starting point. It moves no focus itself.
type focusStart struct {
	parent *node // the view or region left around the place
	after  *node // the last of parent's children before the place, nil at their start
	hosted bool  // the place is among the overlays parent hosts
	// list is the list whose row went, and row the one the place is before now: parent is where its cells are, and after its cell, which may show another row by now.
	list *listNode
	row  int
	// rect is the view that went, from the origin of what the native view around the place scrolls.
	rect Bounds
}

// leaves keeps the place of n, whose view leaves the tree with what is in it while its parent stays: the focus's, where Tab then goes on, or that of the place kept before.
func (t *Tree) leaves(n *node) {
	if f := t.focus; f != nil && (n.states&stateFocusWithin != 0 || t.focusMoved) && n.holds(f) {
		if s := placeOf(n); s.parent != nil {
			s.rect = t.surfaceBoundsUncached(f)
			s.rect.Origin = minus(s.rect.Origin, t.placeOrigin(s.parent))
			t.focusStart, t.focusStarted = s, true
		}
		return
	}
	s := &t.focusStart
	switch {
	case s.parent == nil:
	case n.holds(s.parent):
		at := placeOf(n)
		if at.parent != nil {
			at.rect.Size = s.rect.Size
			from, to := t.placeOrigin(s.parent), t.placeOrigin(at.parent)
			at.rect.Origin = Point{X: s.rect.Origin.X + from.X - to.X, Y: s.rect.Origin.Y + from.Y - to.Y}
		}
		*s = at
	case s.after == n:
		s.after = placeOf(n).after
	}
}

// blurredAt keeps n's place when Return takes the focus off a text field that
// stays in the tree, so Tab and MoveFocus go on after it rather than starting
// over at the window's first control.
func (t *Tree) blurredAt(n *node) {
	if n == nil || n.deleted {
		return
	}
	s := placeOf(n)
	if s.parent == nil {
		return
	}
	s.after = n
	s.rect = t.surfaceBoundsUncached(n)
	s.rect.Origin = minus(s.rect.Origin, t.placeOrigin(s.parent))
	t.focusStart, t.focusStarted, t.changed = s, true, true
}

// placeOf returns the place of n in the tree, without the rect; the zero focusStart for a node out of the tree.
func placeOf(n *node) focusStart {
	kids, s := []*node(nil), focusStart{parent: n.parent}
	if h := n.hoist; h != nil && h.host != nil {
		s.parent, s.hosted = h.host, true
		kids = h.host.hosted
	} else if n.parent != nil {
		kids = n.parent.childrenInTree()
	}
	if s.parent == nil || s.parent.deleted {
		return focusStart{}
	}
	for i := slices.Index(kids, n) - 1; i >= 0; i-- {
		if !kids[i].deleted { // one that goes with n
			s.after = kids[i]
			break
		}
	}
	return s
}

// placeOrigin is the surface's point the frames of what is in n, a view or a region, are from.
func (t *Tree) placeOrigin(n *node) Point {
	if n.kind == 0 {
		n = n.nativeParent()
	}
	if n == nil {
		return Point{}
	}
	at := t.surfaceBoundsUncached(n).Origin
	if n.scroll != nil {
		at = minus(at, t.visibleScrollOffset(n))
	}
	return at
}

func minus(p, q Point) Point { return Point{X: p.X - q.X, Y: p.Y - q.Y} }

// before returns the last view before the place in the tree's order, which Tab goes on after, and the native view the place is in; nil when the place is out of sight.
func (s *focusStart) before() (last, in *node) {
	p, after := s.parent, s.after
	if p == nil {
		return nil, nil
	}
	if s.list != nil {
		p, after = s.list.cells, nil
	}
	in = p
	if in.kind == 0 {
		in = in.nativeParent()
	}
	if s.list != nil {
		if last = s.list.lastShownBefore(s.row); last != nil {
			return last, in
		}
	}
	if s.hosted {
		for i := slices.Index(p.hosted, after); i >= 0; i-- {
			if last = lastShown(p.hosted[i]); last != nil {
				return last, in
			}
		}
		if kids := p.childrenInTree(); len(kids) > 0 {
			after = kids[len(kids)-1]
		}
	}
	for {
		kids := p.childrenInTree()
		for i := slices.Index(kids, after); i >= 0; i-- {
			if c := kids[i]; c.hoist == nil {
				if last = p.lastShownIn(c); last != nil {
					return last, in
				}
			}
		}
		if p.kind != 0 {
			if nodeHiddenForFocus(p) {
				return nil, nil
			}
			return p, in
		}
		n := p
		if p = p.parent; p == nil {
			return nil, nil
		}
		after = nil
		kids = p.childrenInTree()
		if i := slices.Index(kids, n); i > 0 {
			after = kids[i-1]
		}
	}
}

// lastShown returns the last view in n, n itself included, in the tree's order, nil when n shows none.
func lastShown(n *node) *node {
	if nodeHiddenForFocus(n) || n.kind == driver.KindModal {
		return nil
	}
	for _, c := range slices.Backward(n.childrenInTree()) {
		if c.hoist == nil {
			if last := n.lastShownIn(c); last != nil {
				return last
			}
		}
	}
	if n.kind == 0 || !n.created {
		return nil
	}
	return n
}

// childrenInTree returns n's children in the order they read in: a list's empty view and footer come after its rows, though their nodes are made before them.
func (n *node) childrenInTree() []*node {
	ln := n.list
	if ln == nil || ln.extras[extraEmpty] == nil && ln.extras[extraFooter] == nil {
		return n.children
	}
	late := func(c *node) bool { return c == ln.extras[extraEmpty] || c == ln.extras[extraFooter] }
	kids := slices.DeleteFunc(slices.Clone(n.children), late)
	at := slices.Index(kids, ln.stuck) + 1
	for _, x := range []*node{ln.extras[extraEmpty], ln.extras[extraFooter]} {
		if x != nil {
			kids = slices.Insert(kids, at, x)
			at++
		}
	}
	return kids
}

// lastShownIn returns the last view in n's child c, whose rows come in their order when c holds a list's.
func (n *node) lastShownIn(c *node) *node {
	if ln := n.list; ln != nil {
		switch c {
		case ln.cells:
			return ln.lastShownBefore(math.MaxInt)
		case ln.stuck: // its rows are among those of cells
			return nil
		}
	}
	return lastShown(c)
}

// lastShownBefore returns the last view in the rows of ln before row, in their order whichever cells show them, nil when those show none.
func (ln *listNode) lastShownBefore(row int) *node {
	for _, i := range slices.Backward(slices.Sorted(maps.Keys(ln.byIndex))) {
		if i < row {
			if last := lastShown(ln.byIndex[i].node); last != nil {
				return last
			}
		}
	}
	return nil
}

// placeAfter returns the row after the nearest one of rows before row that stays, which to gives the new index of, or none without one.
func placeAfter(row, none int, rows iter.Seq[int], to func(int) (int, bool)) int {
	nearest := -1
	for i := range rows {
		if at, ok := to(i); ok && i < row && i > nearest {
			nearest, none = i, at+1
		}
	}
	return none
}

// dropFocusStart forgets the place, as something takes the focus or the user presses elsewhere.
func (t *Tree) dropFocusStart() {
	if t.focusStart.parent != nil {
		t.focusStart, t.changed = focusStart{}, true
	}
}

// TakeFocusStarted reports whether Tab got a place to go on from since the last call. The next press ends it, so what reports the input modality as it changes reports that press whatever came before it.
func (t *Tree) TakeFocusStarted() bool {
	started := t.focusStarted
	t.focusStarted = false
	return started
}

// sendFocusStart gives a platform whose Tab is its own the place to go on from (ItemFocusStart), as it changes.
func (t *Tree) sendFocusStart() {
	if f, s := t.focus, &t.focusStart; s.parent != nil && f != nil && !(s.after != nil && s.after.holds(f)) && nodeVisibleInHost(f, t.view) {
		// The view with the focus moved in the tree or handed the focus on, rather than left; a list's spared cell still waits for its blur (blurSpared).
		*s = focusStart{}
	}
	if !t.reported.FocusStart {
		return
	}
	var sent [2]NodeID
	if last, in := t.focusStart.before(); last != nil && in != nil {
		sent = [2]NodeID{last.id, in.id}
	}
	if sent != t.focusStartSent {
		t.focusStartSent = sent
		t.items = append(t.items, driver.MountItem{Kind: driver.ItemFocusStart, ID: sent[0], Parent: sent[1]})
	}
}

// focusStartAt returns how many of entries' stops come before the place, or -1 when it is not among entries, as under a modal or outside the scope moved in.
func (t *Tree) focusStartAt(entries []focusEntry) int {
	last, _ := t.focusStart.before()
	if last == nil {
		return -1
	}
	at := 0
	for _, e := range entries {
		if !e.disabled && isNodeFocusStop(e.n) {
			at++
		}
		if e.n == last {
			return at
		}
	}
	return -1
}

// focusFromStart returns the stop in dir from the place, at stops of which come before it, or the nearest in Tab order when none lies further in dir and wrap is false: nothing has the focus, so it stops nowhere.
func (t *Tree) focusFromStart(host *node, stops []focusStop, at int, dir FocusDirection, wrap bool) *node {
	last := len(stops) - 1
	switch dir {
	case FocusDirNext:
		if wrap {
			return stops[at%len(stops)].n
		}
		return stops[min(at, last)].n
	case FocusDirPrev:
		if wrap {
			return stops[(at+last)%len(stops)].n
		}
		return stops[max(at-1, 0)].n
	}
	from, in, to := t.focusStart.rect, t.placeOrigin(t.focusStart.parent), t.surfaceBoundsUncached(host).Origin
	from.Origin = Point{X: from.Origin.X + in.X - to.X, Y: from.Origin.Y + in.Y - to.Y}
	if n := pickDirectionalStop(stops, from, at-1, at, dir, wrap); n != nil {
		return n
	}
	if dir == FocusDirUp || dir == FocusDirLeft {
		return stops[max(at-1, 0)].n
	}
	return stops[min(at, last)].n
}
