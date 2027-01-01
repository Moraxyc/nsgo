package apple

import "github.com/nsgo-dev/nsgo/internal/driver"

// ContentNodeInfo describes one view along an ancestor chain for viewport
// visibility, oversized-text clipping, and offscreen backing-store eviction.
type ContentNodeInfo struct {
	Alive       bool          // still present in the surface's view table
	Root        bool          // surface root or detached host root (sheet, header wrap, accessory, PiP)
	Hidden      bool          // effectively hidden (style.Hidden and not temporarily unhidden for a nav slide)
	Frame       driver.Bounds // placed frame in parent coordinates
	Shift       driver.Point  // sticky cell shift from Frame
	Clip        bool          // non-scroll clipping container (style.Clip)
	Scroll      bool          // scroll view whose viewport clips children
	ScrollAt    driver.Point  // current scroll offset (valid when Scroll is true)
	Zoom        float64       // scale the scroll view shows its content at, 0 as 1 (valid when Scroll is true)
	BlocksClip  bool          // transform, zoomable scroll, or window-independent overlay blocks viewport clipping
	BlocksEvict bool          // transform or zoomable scroll blocks offscreen eviction while not hidden
}

// VisiblePart returns the visible portion of v in v's own point coordinates by
// walking up its ancestor chain through scroll viewports and, when
// clipContainers is true, Clip containers and root bounds. It returns false
// when v or an ancestor is detached, hidden, or clipped completely outside an
// enclosing viewport.
func VisiblePart[V comparable](
	v V,
	clipContainers bool,
	parent func(V) (V, bool),
	info func(V) ContentNodeInfo,
) (driver.Bounds, bool) {
	first := info(v)
	// r is v's placed frame in the space of cur's parent's content, o where
	// v's origin is in it.
	r := first.Frame
	r.Origin.X += first.Shift.X
	r.Origin.Y += first.Shift.Y
	o := r.Origin
	// zoomed is how many of the points of r and o one of v's own takes.
	zoomed := driver.Points(1)
	cur, curInfo := v, first
	for {
		if !curInfo.Alive || curInfo.Hidden {
			return driver.Bounds{}, false
		}
		if curInfo.Root {
			if clipContainers && curInfo.Frame.Size.Width > 0 && curInfo.Frame.Size.Height > 0 {
				x0 := max(r.Origin.X, curInfo.Frame.Origin.X)
				y0 := max(r.Origin.Y, curInfo.Frame.Origin.Y)
				x1 := min(r.Origin.X+r.Size.Width, curInfo.Frame.Origin.X+curInfo.Frame.Size.Width)
				y1 := min(r.Origin.Y+r.Size.Height, curInfo.Frame.Origin.Y+curInfo.Frame.Size.Height)
				if x1 <= x0 || y1 <= y0 {
					return driver.Bounds{}, false
				}
				r = driver.Bounds{
					Origin: driver.Point{X: x0, Y: y0},
					Size:   driver.Size{Width: x1 - x0, Height: y1 - y0},
				}
			}
			r.Origin.X = (r.Origin.X - o.X) / zoomed
			r.Origin.Y = (r.Origin.Y - o.Y) / zoomed
			r.Size.Width /= zoomed
			r.Size.Height /= zoomed
			return r, true
		}
		p, ok := parent(cur)
		if !ok {
			return driver.Bounds{}, false
		}
		pInfo := info(p)
		if pInfo.Scroll {
			if z := driver.Points(pInfo.Zoom); z > 0 && z != 1 {
				r.Origin.X, r.Origin.Y = r.Origin.X*z, r.Origin.Y*z
				r.Size.Width, r.Size.Height = r.Size.Width*z, r.Size.Height*z
				o.X, o.Y = o.X*z, o.Y*z
				zoomed *= z
			}
			// The content shows from the offset, as large as the scroll view.
			at, size := pInfo.ScrollAt, pInfo.Frame.Size
			x0, y0 := max(r.Origin.X, at.X), max(r.Origin.Y, at.Y)
			x1 := min(r.Origin.X+r.Size.Width, at.X+size.Width)
			y1 := min(r.Origin.Y+r.Size.Height, at.Y+size.Height)
			if x1 <= x0 || y1 <= y0 {
				return driver.Bounds{}, false
			}
			r = driver.Bounds{
				Origin: driver.Point{X: x0 - at.X, Y: y0 - at.Y},
				Size:   driver.Size{Width: x1 - x0, Height: y1 - y0},
			}
			o.X -= at.X
			o.Y -= at.Y
		} else if clipContainers && pInfo.Clip && pInfo.Frame.Size.Width > 0 && pInfo.Frame.Size.Height > 0 {
			size := pInfo.Frame.Size
			x0, y0 := max(r.Origin.X, 0), max(r.Origin.Y, 0)
			x1 := min(r.Origin.X+r.Size.Width, size.Width)
			y1 := min(r.Origin.Y+r.Size.Height, size.Height)
			if x1 <= x0 || y1 <= y0 {
				return driver.Bounds{}, false
			}
			r = driver.Bounds{
				Origin: driver.Point{X: x0, Y: y0},
				Size:   driver.Size{Width: x1 - x0, Height: y1 - y0},
			}
		}
		d := driver.Point{X: pInfo.Frame.Origin.X + pInfo.Shift.X, Y: pInfo.Frame.Origin.Y + pInfo.Shift.Y}
		r.Origin.X += d.X
		r.Origin.Y += d.Y
		o.X += d.X
		o.Y += d.Y
		cur, curInfo = p, pInfo
	}
}

// IsVisible reports whether any portion of v is visible within its enclosing
// scroll viewports and ancestor visibility state.
func IsVisible[V comparable](v V, parent func(V) (V, bool), info func(V) ContentNodeInfo) bool {
	_, ok := VisiblePart(v, false, parent, info)
	return ok
}

// HasAncestor reports whether ancestor is v or any ancestor reached via parent.
func HasAncestor[V comparable](v, ancestor V, parent func(V) (V, bool)) bool {
	for cur, ok := v, true; ok; cur, ok = parent(cur) {
		if cur == ancestor {
			return true
		}
	}
	return false
}

// CanClipContent reports whether v and its ancestors allow viewport-clipped
// text backing stores.
func CanClipContent[V comparable](v V, parent func(V) (V, bool), info func(V) ContentNodeInfo) bool {
	for cur, ok := v, true; ok; cur, ok = parent(cur) {
		ci := info(cur)
		if ci.BlocksClip {
			return false
		}
		if ci.Root {
			return true
		}
	}
	return true
}

// CanDiscardContent reports whether v's offscreen backing store may be evicted.
// Hidden views (or views with a hidden ancestor) may always be evicted; a
// transformed or zoomable ancestor blocks eviction because unscaled layout
// bounds can fall outside the scroll viewport while still visible.
func CanDiscardContent[V comparable](v V, parent func(V) (V, bool), info func(V) ContentNodeInfo) bool {
	for cur, ok := v, true; ok; cur, ok = parent(cur) {
		ci := info(cur)
		if ci.Hidden {
			return true
		}
		if ci.BlocksEvict {
			return false
		}
		if ci.Root {
			return true
		}
	}
	return true
}

// ContentRevisitOps supplies backend-specific actions for ContentTracker.Revisit.
type ContentRevisitOps[V comparable] struct {
	Alive         func(V) bool
	CanDisplay    func(V) bool
	CanDiscard    func(V) bool
	NeedsClipSync func(V) bool
	Evict         func(V)
	SyncClipped   func(V)
	Display       func(V)
}

// ContentTracker tracks content layers with live backing stores, viewport-clipped
// oversized text layers, and views deferred until they become visible.
type ContentTracker[V comparable] struct {
	Displayed map[V]struct{}
	Clipped   map[V]struct{}
	Stale     []V
	staleSet  map[V]struct{}
}

// IsDisplayed reports whether v currently has a live backing store or scheduled display.
func (t *ContentTracker[V]) IsDisplayed(v V) bool {
	_, ok := t.Displayed[v]
	return ok
}

// MarkDisplayed registers v as displayed and reports whether it was newly added.
func (t *ContentTracker[V]) MarkDisplayed(v V) bool {
	if _, ok := t.Displayed[v]; ok {
		return false
	}
	if t.Displayed == nil {
		t.Displayed = make(map[V]struct{})
	}
	t.Displayed[v] = struct{}{}
	return true
}

// ClearDisplayed removes v from the displayed set.
func (t *ContentTracker[V]) ClearDisplayed(v V) {
	delete(t.Displayed, v)
}

// IsClipped reports whether v currently holds a viewport-clipped text slice.
func (t *ContentTracker[V]) IsClipped(v V) bool {
	_, ok := t.Clipped[v]
	return ok
}

// SetClipped updates whether v is tracked as viewport-clipped.
func (t *ContentTracker[V]) SetClipped(v V, clipped bool) {
	_, had := t.Clipped[v]
	if had == clipped {
		return
	}
	if clipped {
		if t.Clipped == nil {
			t.Clipped = make(map[V]struct{})
		}
		t.Clipped[v] = struct{}{}
	} else {
		delete(t.Clipped, v)
	}
}

// IsStale reports whether v is waiting in Stale to display once visible.
func (t *ContentTracker[V]) IsStale(v V) bool {
	_, ok := t.staleSet[v]
	return ok
}

// Defer marks v stale so Revisit displays it once it enters the viewport.
func (t *ContentTracker[V]) Defer(v V) {
	if _, ok := t.staleSet[v]; ok {
		return
	}
	if t.staleSet == nil {
		t.staleSet = make(map[V]struct{})
	}
	t.staleSet[v] = struct{}{}
	t.Stale = append(t.Stale, v)
}

// Forget removes v from all live tracking sets when its content layer is discarded.
func (t *ContentTracker[V]) Forget(v V) {
	delete(t.Displayed, v)
	delete(t.Clipped, v)
	delete(t.staleSet, v)
}

// Revisit evicts offscreen backing stores, updates viewport-clipped text slices
// as scroll offsets move, and wakes stale views that can now display.
func (t *ContentTracker[V]) Revisit(ops ContentRevisitOps[V]) {
	for v := range t.Displayed {
		if !ops.CanDisplay(v) && ops.CanDiscard(v) {
			ops.Evict(v)
			delete(t.Displayed, v)
			delete(t.Clipped, v)
			t.Defer(v)
			continue
		}
		if ops.NeedsClipSync(v) {
			ops.SyncClipped(v)
		}
	}
	t.WakeStale(ops.Alive, ops.CanDisplay, ops.Display, nil)
}

// UnclipSubtree restores full content layers (and wakes clip-deferred stale
// layers) for all views matching inSubtree once an ancestor gains a transform
// or bound transform animation.
func (t *ContentTracker[V]) UnclipSubtree(
	inSubtree func(V) bool,
	syncClipped func(V),
	alive func(V) bool,
	canDisplay func(V) bool,
	display func(V),
) {
	for w := range t.Clipped {
		if !inSubtree(w) {
			continue
		}
		if _, displayed := t.Displayed[w]; displayed {
			syncClipped(w)
		} else {
			delete(t.Clipped, w)
		}
	}
	t.WakeStale(alive, canDisplay, display, inSubtree)
}

// WakeStale displays stale views that are alive, pass filter (when non-nil),
// and satisfy canDisplay, keeping the remaining waiting views in Stale.
func (t *ContentTracker[V]) WakeStale(
	alive func(V) bool,
	canDisplay func(V) bool,
	display func(V),
	filter func(V) bool,
) {
	if len(t.Stale) == 0 {
		return
	}
	waiting := t.Stale[:0]
	for _, v := range t.Stale {
		if !alive(v) {
			delete(t.staleSet, v)
			continue
		}
		if (filter == nil || filter(v)) && canDisplay(v) {
			delete(t.staleSet, v)
			display(v)
			continue
		}
		waiting = append(waiting, v)
	}
	clear(t.Stale[len(waiting):])
	t.Stale = waiting
}
