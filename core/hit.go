package core

import "time"

// PointerHit is a reference reached by a committed-geometry pointer hit test.
// Position is in that reference's element.
type PointerHit struct {
	Ref      *Ref
	Position Point
}

// HitTest returns the supplied references reached by p in surface points,
// innermost first. Live references must be in one surface; references from a
// different surface than the first live one are ignored. One tree walk follows
// committed transforms, scrolling, clipping, pointer events and stacking;
// disabled subtrees and views below a modal receive nothing. base/dragdrop uses
// the batch form to avoid walking the tree again for every registered target.
// Native animations between commits are not sampled by this query.
func HitTest(p Point, refs ...*Ref) []PointerHit {
	var tree *Tree
	nodes := make(map[*node]*Ref, len(refs))
	for _, r := range refs {
		if !r.placed() || !r.n.alive() {
			continue
		}
		if tree == nil {
			tree = r.t
		}
		if r.t == tree && tree.labelActive(r.n) {
			nodes[r.n] = r
		}
	}
	if tree == nil || tree.view == nil || len(nodes) == 0 {
		return nil
	}
	var hits []PointerHit
	for n := tree.hitLeaf(p); n != nil; n = n.nativeParent() {
		if r := nodes[n]; r != nil {
			hits = append(hits, PointerHit{Ref: r, Position: n.surfacePoint(p)})
		}
	}
	return hits
}

// ScrollAtEdge moves the innermost scroll view or list under surface point p toward the edge that p rests near, by as much as a drag held there for elapsed does, and reports whether one moved. from names the surface, as a reference of HitTest does. base/dragdrop calls it for the frames of a drag, and views with DragValue scroll the same way by themselves.
func ScrollAtEdge(from *Ref, p Point, elapsed time.Duration) bool {
	if !from.placed() || !from.n.alive() || from.t.view == nil {
		return false
	}
	return from.t.dragScroll(p, min(elapsed, time.Second/30))
}

// hitLeaf keeps a disabled foreground view from passing a drag through to a sibling behind it.
func (t *Tree) hitLeaf(p Point) *node {
	leaf := t.hitLeafAt(p)
	for n := leaf; n != nil; n = n.nativeParent() {
		if n.isDisabled() {
			return nil
		}
	}
	return leaf
}

// disabledWithin reports whether n or a view around it is disabled, as a
// disabled view's subtree takes no drop, the way hitLeaf starts no drag in it.
func disabledWithin(n *node) bool {
	for ; n != nil; n = n.nativeParent() {
		if n.isDisabled() {
			return true
		}
	}
	return false
}

// hitLeafAt is the innermost view under p, disabled or not.
func (t *Tree) hitLeafAt(p Point) *node {
	id, _ := hitWith(t.view, p, func(*node) bool { return true })
	return t.node(id)
}

// HitTest reports whether p, in surface points, reaches the element or one of
// its descendants and returns p in its coordinates, using HitTest's committed
// geometry and interaction boundaries.
func (r *Ref) HitTest(p Point) (Point, bool) {
	hits := HitTest(p, r)
	if len(hits) == 0 {
		return Point{}, false
	}
	return hits[0].Position, true
}
