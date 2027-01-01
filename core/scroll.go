package core

import (
	"time"

	"github.com/nsgo-dev/nsgo/internal/driver"
)

const (
	KeyboardDismissNone KeyboardDismissMode = iota
	// KeyboardDismissOnDrag dismisses it as a drag starts.
	KeyboardDismissOnDrag
	// KeyboardDismissInteractive follows the finger dragging down into
	// it (iOS; on drag elsewhere).
	KeyboardDismissInteractive
)

// ScrollEvent is where a scroll view is: what its scroll, drag and
// momentum events report.
type ScrollEvent struct {
	// Offset is the content's offset, UIKit's contentOffset: negative
	// past the start, as ContentInset allows.
	Offset Point
	// ContentSize is the content's size, zoomed.
	ContentSize Size
	// Size is the scroll view's.
	Size Size
	// ZoomScale is how far the content is zoomed; 1 unzoomed.
	ZoomScale float32
	// Stale says the platform reported Offset before applying a scroll
	// the app asked for (Ref.ScrollTo, ScrollToEnd): the content is on
	// its way elsewhere, and Offset is not where the user moved it.
	Stale bool
	// Programmatic reports whether this scroll event was caused by a
	// programmatic scroll command (Ref.ScrollTo, ScrollToEnd, ScrollBy,
	// ListAlignEnd follow, or measurement anchoring) rather than user input.
	Programmatic bool
}

// ScrollRange maps a scroll view's scroll bar onto a larger logical content
// range [0, Total] while the scroll view itself scrolls 1:1 over a sliding
// window starting at Origin. When Total <= 0, the scroll view uses its own
// content size.
type ScrollRange struct {
	Total  float64
	Origin float64
}

// scrollSpec is what Scroll and List give a scroll view, beside its
// direction and indicator.
type scrollSpec struct {
	behavior        ScrollBehavior
	behaviorFunc    func() ScrollBehavior
	offset          Point // the initial one
	refreshing      func() bool
	onRefresh       func()
	onScroll        func(ScrollEvent)
	throttle        time.Duration
	onDragStart     func(ScrollEvent)
	onDragEnd       func(ScrollEvent)
	onMomentum      func(ScrollEvent)
	onMomentumEnd   func(ScrollEvent)
	onScrollEnd     func(ScrollEvent)
	onLoadMore      func()
	loadingMore     func() bool
	virtualRange    func() ScrollRange
	onVirtualScroll func(float64)
	// Zooming, for Scroll only.
	minZoom, maxZoom, zoom float32
	zoomFunc               func() float32
	noBouncesZoom, noPinch bool
	centerContent          bool
}

// fittedContent returns the content size scroll view n sends under config c.
// Ordinary scroll layout is at least the view's, but platforms scroll content insets
// with it, so content that fits between a vertical view's insets stops at
// them, or the view would scroll with nothing to show.
func (n *node) fittedContent(c *driver.ScrollConfig) Size {
	size := n.scroll.content
	in := c.Behavior.ContentInset
	if c.Horizontal || c.Zooms() {
		return size
	}
	if room := n.frame.Size.Height - in.Top - in.Bottom; room < size.Height {
		size.Height = min(size.Height, max(room, n.contentBottom(), 0))
	}
	return size
}

// showsAllContent reports whether scroll view n under config c has nothing past its edges along its axis, but for what rounding to pixels adds.
func (n *node) showsAllContent(c *driver.ScrollConfig) bool {
	size, in := n.fittedContent(c), c.Behavior.ContentInset
	switch {
	case c.Zooms():
		return false
	case c.Horizontal:
		return size.Width+in.Left+in.Right < n.frame.Size.Width+1
	}
	return size.Height+in.Top+in.Bottom < n.frame.Size.Height+1
}

// visibleScrollOffset replays only the moves the pending commands make at
// once. An animated target is not a position until the platform reports it.
// Zoom and refresh can give the platform different bounds from the layout.
func (t *Tree) visibleScrollOffset(n *node) Point {
	sc := n.scroll
	var clamp func(current, target Point) Point
	if !sc.config.Zooms() && !sc.config.Refreshing {
		clamp = func(current, target Point) Point {
			c := sc.config
			if t.nav != nil {
				c.Behavior.ContentInset.Top += t.nav.headerInset(t, n)
			}
			in := c.Behavior.ContentInset
			content := n.fittedContent(&c)
			in.Bottom += t.keyboardRoom(n)
			if c.Horizontal {
				current.X = min(max(target.X, -in.Left), max(-in.Left, content.Width+in.Right-n.frame.Size.Width))
			} else {
				current.Y = min(max(target.Y, -in.Top), max(-in.Top, content.Height+in.Bottom-n.frame.Size.Height))
			}
			return current
		}
	}
	return sc.ReplayVisible(clamp)
}

// cullOffset is the offset culling looks at scroll view n's content from: where the core expects the platform to be, kept within the content. A scroll to past either end stops there, and until the platform says so, or where it is already there, the offset asked for would show nothing. Insets need no room here: past the content they show none of it.
func (n *node) cullOffset() Point {
	sc := n.scroll
	off := sc.CullOffset()
	if sc.config.Horizontal {
		off.X = min(max(off.X, 0), max(sc.content.Width-n.frame.Size.Width, 0))
	} else {
		off.Y = min(max(off.Y, 0), max(sc.content.Height-n.frame.Size.Height, 0))
	}
	return off
}

// bindScrollSpec configures scroll view n from s: its ScrollConfig, kept
// up to date, its handlers and its initial offset.
func (t *Tree) bindScrollSpec(cx *Scope, n *node, s scrollSpec) {
	sc := n.scroll
	c := &sc.config
	c.Behavior = s.behavior
	c.Refreshable = s.onRefresh != nil
	c.MinZoomScale = zoomOr(s.minZoom, 1)
	c.MaxZoomScale = max(zoomOr(s.maxZoom, 1), c.MinZoomScale)
	c.ZoomScale = c.ClampZoom(zoomOr(s.zoom, 1))
	c.NoBouncesZoom, c.NoPinchZoom, c.CenterContent = s.noBouncesZoom, s.noPinch, s.centerContent
	sc.zoom = c.ZoomScale
	sc.on = s
	if f := s.behaviorFunc; f != nil {
		cx.renderEffect(func() {
			b := f()
			if !b.Equal(&sc.config.Behavior) {
				sc.config.Behavior = b
				t.touch(n)
			}
		})
	}
	if f := s.refreshing; f != nil {
		cx.renderEffect(func() {
			if r := f(); r != sc.config.Refreshing {
				sc.config.Refreshing = r
				t.touch(n)
			}
		})
	}
	if f := s.loadingMore; f != nil && s.onLoadMore != nil {
		cx.renderEffect(func() {
			if on := f(); on != sc.loadingMore {
				sc.loadingMore = on
				t.touch(n)
			}
		})
	}
	if f := s.zoomFunc; f != nil {
		cx.renderEffect(func() {
			if z := sc.config.ClampZoom(zoomOr(f(), 1)); z != sc.config.ZoomScale {
				sc.config.ZoomScale = z
				t.touch(n)
			}
		})
	}
	if f := s.virtualRange; f != nil {
		cx.renderEffect(func() {
			vr := f()
			if vr.Total < 0 || vr.Total != vr.Total {
				vr.Total = 0
			}
			if vr.Origin < 0 || vr.Origin != vr.Origin {
				vr.Origin = 0
			}
			if vr.Total != sc.config.VirtualTotal || vr.Origin != sc.config.VirtualOrigin {
				sc.config.VirtualTotal, sc.config.VirtualOrigin = vr.Total, vr.Origin
				t.touch(n)
			}
		})
	}
	if s.offset != (Point{}) {
		t.scrollTo(n, s.offset, false)
	}
}

// scrollNearsEnd runs scroll view n's OnLoadMore as the end of its content comes within a viewport of what shows, once for each length of the content until it scrolls away, and not while LoadingMore.
func (t *Tree) scrollNearsEnd(n *node) {
	sc := n.scroll
	if sc.on.onLoadMore == nil || sc.loadingMore || n.hidden || n.table != nil && n.table.laid != n.table.rev {
		return
	}
	at, seen, length := sc.Offset.Y, n.frame.Size.Height, sc.content.Height*Points(sc.zoom)
	if sc.config.Horizontal {
		at, seen, length = sc.Offset.X, n.frame.Size.Width, sc.content.Width*Points(sc.zoom)
	}
	switch {
	case seen <= 0 || length <= 0 || at+seen < length-seen:
		sc.loadedAt = 0
	case sc.loadedAt != length:
		sc.loadedAt = length
		t.after(n, sc.on.onLoadMore)
	}
}

func zoomOr(z, or float32) float32 {
	if z > 0 && z == z {
		return z
	}
	return or
}

// scrollAxisRange returns the offset range [lo, hi] platforms scroll over along
// one axis: from minus the leading inset to the zoomed content plus the
// trailing inset less the viewport, clamped at the leading inset.
func scrollAxisRange(content, viewport, lead, trail Points, zoom float32) (Points, Points) {
	z := Points(zoomOr(zoom, 1))
	lo := -lead
	hi := max(content*z+trail-viewport, lo)
	return lo, hi
}

// scrollInsets returns n's effective content insets, adding any navigation
// header inset on top and the keyboard's room at the bottom.
func (t *Tree) scrollInsets(n *node) Edges {
	in := n.scroll.config.Behavior.ContentInset
	if t.nav != nil {
		in.Top += t.nav.headerInset(t, n)
	}
	in.Bottom += t.keyboardRoom(n)
	return in
}

// scrollBounds returns n's main-axis scroll range [lo, hi], accounting for
// zoom and content insets. Unmeasured content counts as the viewport at scale 1.
func (t *Tree) scrollBounds(n *node) (Points, Points, bool) {
	if n.scroll == nil {
		return 0, 0, false
	}
	return t.scrollBoundsOf(n, n.scroll.content)
}

// scrollBoundsOf is scrollBounds as if n's content had size.
func (t *Tree) scrollBoundsOf(n *node, size Size) (Points, Points, bool) {
	sc := n.scroll
	in := t.scrollInsets(n)
	var lead, trail, viewport, content Points
	if sc.config.Horizontal {
		lead, trail, viewport, content = in.Left, in.Right, n.frame.Size.Width, size.Width
	} else {
		lead, trail, viewport, content = in.Top, in.Bottom, n.frame.Size.Height, size.Height
	}
	if isNaN(viewport) || viewport <= 0 {
		return 0, 0, false
	}
	zoom := sc.zoom
	if size == (Size{}) {
		content, zoom = viewport, 1
	}
	lo, hi := scrollAxisRange(content, viewport, lead, trail, zoom)
	return lo, hi, true
}

// scrollEndOffset returns where ScrollToEnd scrolls n: the end of its zoomed
// content plus its trailing inset, clamped at the negative leading inset, while
// preserving the cross-axis offset.
func (t *Tree) scrollEndOffset(n *node) (Point, bool) {
	sc := n.scroll
	if sc == nil {
		return Point{}, false
	}
	in := t.scrollInsets(n)
	var lead, trail, viewport, content Points
	if sc.config.Horizontal {
		lead, trail, viewport, content = in.Left, in.Right, n.frame.Size.Width, sc.content.Width
	} else {
		lead, trail, viewport, content = in.Top, in.Bottom, n.frame.Size.Height, sc.content.Height
	}
	if isNaN(viewport) {
		return Point{}, false
	}
	_, end := scrollAxisRange(content, viewport, lead, trail, sc.zoom)
	if sc.config.Horizontal {
		return Point{X: end, Y: sc.Offset.Y}, true
	}
	return Point{X: sc.Offset.X, Y: end}, true
}

// reportScroll hands scroll view n's offset p to its OnScroll, at most
// once per its throttle within a scroll phase: an offset that comes sooner
// waits, and the latest one is reported once the throttle has passed since
// the last or before a subscribed drag, momentum or scroll-end boundary on
// the same view.
func (t *Tree) reportScroll(n *node, p Point) {
	sc := n.scroll
	if sc.on.onScroll == nil {
		return
	}
	d := sc.on.throttle
	if d <= 0 {
		sc.reportHandOn = false
		t.within(n.owner, func() { n.h.scroll(p) })
		return
	}
	sc.latest = p
	if sc.waiting {
		return
	}
	clock := n.owner.rt.clock
	now := clock.Now()
	if wait := sc.reported.Add(d).Sub(now); !sc.reported.IsZero() && wait > 0 {
		sc.waiting = true
		// The clock calls on its own goroutine, by when the view may be gone and n.owner cleared.
		owner := n.owner
		sc.waitStop = clock.AfterFunc(wait, func() {
			owner.Post(func() {
				if n.deleted || !sc.waiting {
					return
				}
				sc.waiting = false
				sc.waitStop = nil
				sc.reportHandOn = false
				sc.reported = clock.Now()
				if n.h.scroll != nil && sc.on.onScroll != nil {
					n.h.scroll(sc.latest)
				}
			})
		})
		return
	}
	sc.reportHandOn = false
	sc.reported = now
	t.within(n.owner, func() { n.h.scroll(p) })
}

// stopWaiting cancels the throttled report that waits, if one does.
func (sc *scrollNode) stopWaiting() {
	if sc.waitStop != nil {
		sc.waitStop()
		sc.waitStop = nil
	}
	sc.waiting = false
}

// listensPhase reports whether the app subscribed to scroll phase-boundary
// event kind on this scroll view.
func (sc *scrollNode) listensPhase(kind driver.EventKind) bool {
	switch kind {
	case driver.EventScrollDragStart:
		return sc.on.onDragStart != nil
	case driver.EventScrollDragEnd:
		return sc.on.onDragEnd != nil
	case driver.EventMomentumStart:
		return sc.on.onMomentum != nil
	case driver.EventMomentumEnd:
		return sc.on.onMomentumEnd != nil
	case driver.EventScrollEnd:
		return sc.on.onScrollEnd != nil
	}
	return false
}

// flushPendingScrollForPhase delivers a scroll view's pending throttled
// OnScroll before a subscribed drag, momentum or scroll-end callback on the
// same view so movement never crosses a phase boundary or gets overwritten by
// the next phase. Other views keep their pending updates, and unsubscribed
// boundaries do not flush early.
func (t *Tree) flushPendingScrollForPhase(n *node, kind driver.EventKind) {
	sc := n.scroll
	if !sc.waiting || !sc.listensPhase(kind) || sc.on.onScroll == nil || n.h.scroll == nil {
		return
	}
	sc.stopWaiting()
	sc.reportHandOn = false
	sc.reported = n.owner.rt.clock.Now()
	p := sc.latest
	t.within(n.owner, func() { n.h.scroll(p) })
}

// scrollEvent is where scroll view n is, with its offset at p.
func (n *node) scrollEvent(p Point) ScrollEvent {
	sc := n.scroll
	return ScrollEvent{Offset: p, ZoomScale: sc.zoom, Size: n.frame.Size, Stale: !sc.settled(), Programmatic: sc.programmatic,
		ContentSize: Size{Width: sc.content.Width * Points(sc.zoom), Height: sc.content.Height * Points(sc.zoom)}}
}

// dispatchScroll handles scroll view n's scroll events.
func (t *Tree) dispatchScroll(n *node, ev driver.Event) {
	sc := n.scroll
	if ev.Kind != driver.EventRefresh && ev.Value > 0 {
		sc.zoom = ev.Value
	}
	call := func(fn func(ScrollEvent)) {
		if fn != nil {
			e := n.scrollEvent(ev.Point)
			t.within(n.owner, func() { fn(e) })
		}
	}
	if ln := n.list; ln != nil && ln.st.watchesScrollOwnership() {
		ln.st.scrollLifecycle(ev.Kind, n.owner.rt.clock.Now())
	}
	switch ev.Kind {
	case driver.EventScrollDragStart:
		sc.dragging = true
		sc.animating = false
		sc.programmatic = false
		if ln := n.list; ln != nil && !ln.st.parent {
			ln.st.cancelFollowAnim()
		}
		call(sc.on.onDragStart)
	case driver.EventScrollDragEnd:
		sc.dragging = false
		call(sc.on.onDragEnd)
	case driver.EventMomentumStart:
		sc.animating = false
		sc.programmatic = false
		call(sc.on.onMomentum)
	case driver.EventMomentumEnd:
		sc.animating = false
		sc.programmatic = false
		call(sc.on.onMomentumEnd)
	case driver.EventScrollEnd:
		sc.dragging = false
		if ln := n.list; ln != nil && !ln.st.parent && sc.settled() && ln.st.ownership != ownershipDragging {
			ln.st.endFollowAnim()
		}
		call(sc.on.onScrollEnd)
		sc.animating = false
		sc.programmatic = false
	case driver.EventVirtualScroll:
		if fn := sc.on.onVirtualScroll; fn != nil {
			t.within(n.owner, func() { fn(ev.VirtualOffset) })
		}
	case driver.EventRefresh:
		// The platform shows its spinner as the pull ends; the next
		// config tells it whether the app keeps it.
		sc.resend = true
		t.mark(n)
		if sc.on.onRefresh != nil {
			t.within(n.owner, sc.on.onRefresh)
		}
	}
}

func (sc *scrollNode) events() driver.EventMask {
	var m driver.EventMask
	bit := func(k driver.EventKind, on bool) {
		if on {
			m |= 1 << k
		}
	}
	// Every scroll view reports its offset, so the core's hit tests and
	// touches find what shows under a point, as NSH's core keeps them.
	bit(driver.EventScroll, true)
	bit(driver.EventScrollDragStart, sc.on.onDragStart != nil)
	bit(driver.EventScrollDragEnd, sc.on.onDragEnd != nil)
	bit(driver.EventMomentumStart, sc.on.onMomentum != nil)
	bit(driver.EventMomentumEnd, sc.on.onMomentumEnd != nil)
	bit(driver.EventScrollEnd, sc.on.onScrollEnd != nil)
	bit(driver.EventRefresh, sc.on.onRefresh != nil)
	return m
}
