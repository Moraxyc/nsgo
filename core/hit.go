package core

import (
	"maps"
	"slices"
	"time"

	"github.com/nsgo-dev/nsgo/internal/driver"
)

// PointerHit is a reference reached by a pointer hit test. Position is in that
// reference's element.
type PointerHit struct {
	Ref      *Ref
	Position Point
}

// HitTest returns the supplied references reached by p in surface points,
// innermost first. Live references must be in one surface; references from a
// different surface than the first live one are ignored. One tree walk follows
// native presentation geometry between commits (transforms, native animations,
// style transitions, layout animations, keyframes, scrolling, sticky offsets,
// clipping, pointer events, opacity and stacking); disabled subtrees and views
// below a modal receive nothing. base/dragdrop uses the batch form to avoid
// walking the tree again for every registered target.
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
	leaf, frame, hasFrame := tree.hitLeafPresented(p)
	for n := leaf; n != nil; n = n.nativeParent() {
		if r := nodes[n]; r != nil {
			hits = append(hits, PointerHit{Ref: r, Position: tree.presentedPoint(n, p, frame, hasFrame)})
		}
	}
	return hits
}

// WatchPresentation observes native presentation geometry on cx's surface until
// the returned stop function runs or cx disposes, running fn under cx whenever
// presented view geometry changes between commits (animations, transitions,
// layout motion or scrolling). fn may be nil to keep presentation snapshots
// fresh for HitTest without a change callback. base/dragdrop uses it while a
// touch or drag is active so moving drop targets hit-test accurately
// mid-animation and native observation stops once the drag ends.
func (cx *Scope) WatchPresentation(fn func()) (stop func()) {
	if cx == nil || cx.Disposed() {
		return func() {}
	}
	t := cx.tree()
	if t == nil || t.Closed() {
		return func() {}
	}
	var cb func()
	if fn != nil {
		cb = func() {
			if !cx.Disposed() {
				cx.Run(fn)
			}
		}
	}
	release := t.acquireGeometryWatch(cb)
	cx.Cleanup(release)
	return release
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
	leaf, _, _ := t.hitLeafPresented(p)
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

// hitLeafPresented returns the innermost non-disabled view under p using native
// presentation geometry when available, or tracked drawn geometry otherwise.
func (t *Tree) hitLeafPresented(p Point) (*node, driver.GeometrySnapshot, bool) {
	leaf, frame, hasFrame := t.hitLeafAtPresented(p)
	for n := leaf; n != nil; n = n.nativeParent() {
		if n.isDisabled() {
			return nil, frame, hasFrame
		}
	}
	return leaf, frame, hasFrame
}

// hitLeafAtPresented is the innermost view under p using presentation geometry,
// disabled or not.
func (t *Tree) hitLeafAtPresented(p Point) (*node, driver.GeometrySnapshot, bool) {
	if t.view == nil {
		return nil, driver.GeometrySnapshot{}, false
	}
	if frame, ok := t.presentationGeometryFrame(); ok {
		id, _ := t.hitPresentedFromFrame(t.view, p, frame)
		return t.node(id), frame, true
	}
	t.stepDevDrawn()
	id, _ := t.hitPresentedDrawn(t.view, p)
	return t.node(id), driver.GeometrySnapshot{}, false
}

func (t *Tree) hitPresentedFromFrame(n *node, p Point, frame driver.GeometrySnapshot) (NodeID, Point) {
	if n.style.Display == DisplayNone || n.style.Visibility == VisibilityHidden || n.hidden ||
		(n.kind != driver.KindModal && n.sent.viewStyle != nil && n.sent.viewStyle.Opacity <= 0) ||
		(n.attach != nil && n.attach.cut) {
		return 0, Point{}
	}
	m, mapped := frame.Matrices[n.id]
	if !mapped {
		// Unclipped zero-size wrappers omit a planar homography on backends
		// that project corners via MatrixFromQuad; their children still carry
		// valid surface matrices.
		if (n.frame.Size.Width <= 0 || n.frame.Size.Height <= 0) && !n.clipsHits() &&
			(n.props == nil || n.props.PointerEvents == PointerEventsAuto || n.props.PointerEvents == PointerEventsBoxNone) {
			for _, kid := range slices.Backward(n.nativeChildren()) {
				if id, at := t.hitPresentedFromFrame(kid, p, frame); id != 0 {
					return id, at
				}
			}
		}
		return 0, Point{}
	}
	local, mapped := m.Unproject(p)
	if !mapped {
		return 0, Point{}
	}
	size := frame.Sizes[n.id]
	self, inside := driver.ReachView(size, n.props, n.sent.overflow, true, n.sent.viewStyle.ClipPath(), local)
	clipX, clipY := n.clips()
	if n.confines {
		clipX, clipY = true, true
	}
	if clipX && (local.X < 0 || local.X >= size.Width) || clipY && (local.Y < 0 || local.Y >= size.Height) {
		inside = false
	}
	if !self && !inside {
		return 0, Point{}
	}
	if inside {
		for _, kid := range slices.Backward(n.nativeChildren()) {
			if id, at := t.hitPresentedFromFrame(kid, p, frame); id != 0 {
				return id, at
			}
		}
	}
	if self {
		return n.id, local
	}
	return 0, Point{}
}

func (t *Tree) hitPresentedDrawn(n *node, p Point) (NodeID, Point) {
	frame := t.drawnFrame(n)
	local, mapped := driver.IntoView(frame, t.drawnPointerMatrix(n, frame), p)
	if !mapped {
		return 0, Point{}
	}
	shown := t.drawnStyle(n)
	if n.style.Display == DisplayNone || n.style.Visibility == VisibilityHidden || n.hidden ||
		(n.kind != driver.KindModal && shown.Opacity <= 0) ||
		(n.attach != nil && n.attach.cut) {
		return 0, Point{}
	}
	self, inside := driver.ReachView(frame.Size, n.props, n.sent.overflow, true, shown.ClipPath(), local)
	clipX, clipY := n.clips()
	if n.confines {
		clipX, clipY = true, true
	}
	if inside {
		if clipX && (local.X < 0 || local.X >= frame.Size.Width) {
			inside = false
		}
		if clipY && (local.Y < 0 || local.Y >= frame.Size.Height) {
			inside = false
		}
	}
	if !self && !inside {
		return 0, Point{}
	}
	at := local
	if n.scroll != nil {
		local.X += n.scroll.Offset.X
		local.Y += n.scroll.Offset.Y
		if z := n.scroll.zoom; z > 0 && z != 1 {
			local.X /= Points(z)
			local.Y /= Points(z)
		}
	}
	if inside {
		for _, kid := range slices.Backward(n.nativeChildren()) {
			if id, in := t.hitPresentedDrawn(kid, local); id != 0 {
				return id, in
			}
		}
	}
	if self {
		return n.id, at
	}
	return 0, Point{}
}

func (t *Tree) drawnSurfacePoint(n *node, p Point) Point {
	if parent := n.nativeParent(); parent != nil {
		p = t.drawnSurfacePoint(parent, p)
		if parent.scroll != nil {
			p.X += parent.scroll.Offset.X
			p.Y += parent.scroll.Offset.Y
			if z := parent.scroll.zoom; z > 0 && z != 1 {
				p.X /= Points(z)
				p.Y /= Points(z)
			}
		}
	}
	f := t.drawnFrame(n)
	local, _ := driver.IntoView(f, t.drawnPointerMatrix(n, f), p)
	return local
}

func (t *Tree) presentedPoint(n *node, p Point, frame driver.GeometrySnapshot, hasFrame bool) Point {
	if hasFrame {
		if m, ok := frame.Matrices[n.id]; ok {
			if local, mapped := m.Unproject(p); mapped {
				return local
			}
		}
		return n.surfacePoint(p)
	}
	return t.drawnSurfacePoint(n, p)
}

func (t *Tree) presentedSize(n *node, frame driver.GeometrySnapshot, hasFrame bool) Size {
	if hasFrame {
		if size, ok := frame.Sizes[n.id]; ok {
			return size
		}
		return n.frame.Size
	}
	return t.drawnFrame(n).Size
}

// ensureDevDrawnMidCommit lazily creates t.devDrawn mid-commit right before
// appending an animation or transition item at index len(t.items), so already
// emitted items in t.items[:synced] are seeded directly while subsequent items
// replay through syncDevDrawn.
func (t *Tree) ensureDevDrawnMidCommit() *devDrawn {
	if t.devSource != nil || t.devDrawn != nil {
		return t.devDrawn
	}
	d := t.ensureDevDrawn()
	if d == nil {
		return nil
	}
	d.synced = len(t.items)
	for i := range t.items {
		if t.items[i].Kind == driver.ItemCreate {
			d.batchCreated[t.items[i].ID] = true
		}
	}
	return d
}

// ensureGeometryObservation starts native geometry feedback if not already
// active, seeding node birth versions so pre-barrier snapshots cannot leak
// geometry onto reused IDs.
func (t *Tree) ensureGeometryObservation() *devGeometryState {
	state := t.devGeometryState()
	if !state.requested {
		state.requested = true
		minBirth := max(uint64(1), state.minBirth)
		if t.rt.committing {
			if uint64(t.commits) > minBirth {
				minBirth = uint64(t.commits)
			}
		} else if state.minBirth > 0 && uint64(t.commits)+1 > minBirth {
			minBirth = uint64(t.commits) + 1
		}
		state.birth = make(map[NodeID]uint64, len(t.nodes))
		for _, n := range t.nodes {
			if n != nil && !n.deleted {
				state.birth[n.id] = minBirth
			}
		}
		state.onSourceChange = func(t *Tree) {
			t.requestDevGeometry()
			t.observeDevGeometry()
		}
		t.requestDevGeometry()
		t.observeDevGeometry()
	}
	return state
}

// acquireGeometryWatch holds a scoped presentation-geometry lease and optional
// change callback on t. When all scoped leases end and no persistent reader
// (DevTools or unscoped HitTest) is active, native observation stops cleanly.
func (t *Tree) acquireGeometryWatch(fn func()) func() {
	if t == nil || t.Closed() {
		return func() {}
	}
	state := t.devGeometryState()
	state.onChange = t.notifyPresentationWatchers
	state.leases++
	var id uint64
	if fn != nil {
		if state.watchers == nil {
			state.watchers = map[uint64]func(){}
		}
		state.nextWatcher++
		id = state.nextWatcher
		state.watchers[id] = fn
	}
	if t.devSource != nil {
		t.ensureGeometryObservation()
	} else if fn != nil {
		t.ensurePresentationTick()
	}
	stopped := false
	return func() {
		if stopped {
			return
		}
		stopped = true
		if id != 0 {
			delete(state.watchers, id)
		}
		if state.leases > 0 {
			state.leases--
		}
		if len(state.watchers) == 0 && state.tickStop != nil {
			state.tickStop()
			state.tickStop = nil
		}
		if state.leases == 0 && !state.persistent && state.requested {
			state.requested = false
			state.pending = false
			state.generation++
			if next := uint64(t.commits) + 1; next > state.minBirth {
				state.minBirth = next
			}
			state.snapshot = driver.GeometrySnapshot{}
			state.birth = nil
			if t.devSource != nil {
				t.devSource(nil)
			}
		}
	}
}

func (t *Tree) notifyPresentationWatchers() {
	state := t.devNative
	if state == nil || len(state.watchers) == 0 || t.Closed() {
		return
	}
	callbacks := make([]func(), 0, len(state.watchers))
	for _, fn := range state.watchers {
		callbacks = append(callbacks, fn)
	}
	for _, fn := range callbacks {
		if t.Closed() {
			return
		}
		fn()
	}
}

// ensurePresentationTick schedules display frames on backends without native
// GeometrySource feedback while a WatchPresentation callback is active and a
// tracked animation is running. When nothing animates, no frames are requested.
func (t *Tree) ensurePresentationTick() {
	if t.devSource != nil || t.Closed() {
		return
	}
	state := t.devNative
	if state == nil || len(state.watchers) == 0 || state.tickStop != nil {
		return
	}
	if t.devDrawn == nil || !t.devDrawn.active(t) {
		return
	}
	state.tickStop = t.root.RequestAnimationFrame(func(at time.Time) {
		state.tickStop = nil
		if t.Closed() || len(state.watchers) == 0 || t.devSource != nil {
			return
		}
		if t.devDrawn != nil && t.devDrawn.step(t, at) {
			t.notifyPresentationWatchers()
		}
		t.ensurePresentationTick()
	})
}

func (t *Tree) nativeGeometryFrame(state *devGeometryState) driver.GeometrySnapshot {
	if state.snapshot.Bounds == nil {
		return t.devCommittedGeometryFrame()
	}
	frame := state.snapshot
	var fallback driver.GeometrySnapshot
	copied := false
	for id, birth := range state.birth {
		n := t.node(id)
		if frame.Version >= birth || n == nil || n.deleted || t.highlights != nil && t.highlights.owns(n) {
			continue
		}
		if !copied {
			fallback = t.devCommittedGeometryFrame()
			frame.Bounds = maps.Clone(frame.Bounds)
			frame.Matrices = maps.Clone(frame.Matrices)
			frame.Sizes = maps.Clone(frame.Sizes)
			copied = true
		}
		frame.Bounds[id], frame.Matrices[id], frame.Sizes[id] = fallback.Bounds[id], fallback.Matrices[id], fallback.Sizes[id]
	}
	return frame
}

// presentationGeometryFrame returns the current native presentation snapshot
// when t has a GeometrySource, or ok=false when t uses devDrawn directly.
func (t *Tree) presentationGeometryFrame() (driver.GeometrySnapshot, bool) {
	if t.devSource == nil {
		return driver.GeometrySnapshot{}, false
	}
	state := t.devGeometryState()
	if state.leases == 0 {
		state.persistent = true
	}
	t.ensureGeometryObservation()
	return t.nativeGeometryFrame(state), true
}

// HitTest reports whether p, in surface points, reaches the element or one of
// its descendants and returns p in its coordinates, using HitTest's
// presentation geometry and interaction boundaries.
func (r *Ref) HitTest(p Point) (Point, bool) {
	hits := HitTest(p, r)
	if len(hits) == 0 {
		return Point{}, false
	}
	return hits[0].Position, true
}
