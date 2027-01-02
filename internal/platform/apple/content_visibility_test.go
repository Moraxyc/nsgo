package apple

import (
	"testing"

	"github.com/nsgo-dev/nsgo/internal/driver"
)

type fakeContentNode struct {
	id          int
	up          *fakeContentNode
	info        ContentNodeInfo
	oversized   bool
	hasLayer    bool
	hasContents bool
	evictions   int
	displays    int
	clipSyncs   int
}

func fakeParent(n *fakeContentNode) (*fakeContentNode, bool) {
	if n == nil || n.up == nil {
		return nil, false
	}
	return n.up, true
}

func fakeInfo(n *fakeContentNode) ContentNodeInfo {
	return n.info
}

func TestVisiblePartScrollNestedClipAndDetachedRoots(t *testing.T) {
	root := &fakeContentNode{
		id:   1,
		info: ContentNodeInfo{Alive: true, Root: true, Frame: driver.Bounds{Size: driver.Size{Width: 390, Height: 844}}},
	}
	scroll := &fakeContentNode{
		id:   2,
		up:   root,
		info: ContentNodeInfo{Alive: true, Scroll: true, Frame: driver.Bounds{Origin: driver.Point{Y: 44}, Size: driver.Size{Width: 390, Height: 700}}},
	}
	item := &fakeContentNode{
		id:   3,
		up:   scroll,
		info: ContentNodeInfo{Alive: true, Frame: driver.Bounds{Origin: driver.Point{Y: 1000}, Size: driver.Size{Width: 390, Height: 100}}},
	}

	// Offscreen below the scroll viewport.
	if _, ok := VisiblePart(item, false, fakeParent, fakeInfo); ok {
		t.Fatal("offscreen item reported visible")
	}

	// Scroll down so item partially enters at the bottom of the viewport.
	scroll.info.ScrollAt.Y = 350 // viewport [350, 1050) overlaps item [1000, 1100) on [0, 50)
	part, ok := VisiblePart(item, false, fakeParent, fakeInfo)
	if !ok {
		t.Fatal("partially visible item reported hidden")
	}
	want := driver.Bounds{Origin: driver.Point{X: 0, Y: 0}, Size: driver.Size{Width: 390, Height: 50}}
	if part != want {
		t.Fatalf("visible part = %+v, want %+v", part, want)
	}

	// Sticky shift brings an otherwise offscreen cell into view.
	scroll.info.ScrollAt.Y = 0
	item.info.Shift.Y = -900 // effective Y = 100 inside [0, 700)
	if _, ok := VisiblePart(item, false, fakeParent, fakeInfo); !ok {
		t.Fatal("sticky-shifted item reported hidden")
	}
	item.info.Shift.Y = 0

	// Clip container hides child only when clipContainers is true.
	clipBox := &fakeContentNode{
		id:   4,
		up:   root,
		info: ContentNodeInfo{Alive: true, Clip: true, Frame: driver.Bounds{Size: driver.Size{Width: 200, Height: 200}}},
	}
	outside := &fakeContentNode{
		id:   5,
		up:   clipBox,
		info: ContentNodeInfo{Alive: true, Frame: driver.Bounds{Origin: driver.Point{X: 250}, Size: driver.Size{Width: 100, Height: 50}}},
	}
	if _, ok := VisiblePart(outside, false, fakeParent, fakeInfo); !ok {
		t.Fatal("non-scroll clip container hid view with clipContainers=false")
	}
	if _, ok := VisiblePart(outside, true, fakeParent, fakeInfo); ok {
		t.Fatal("clip container failed to clip view with clipContainers=true")
	}

	// Detached host root (e.g., iOS modal sheet, headerWrap, accessory, or PiP root)
	// is visible even without an ancestor path to the main surface root.
	sheet := &fakeContentNode{
		id:   6,
		info: ContentNodeInfo{Alive: true, Root: true, Frame: driver.Bounds{Size: driver.Size{Width: 390, Height: 500}}},
	}
	sheetChild := &fakeContentNode{
		id:   7,
		up:   sheet,
		info: ContentNodeInfo{Alive: true, Frame: driver.Bounds{Origin: driver.Point{Y: 20}, Size: driver.Size{Width: 350, Height: 40}}},
	}
	part, ok = VisiblePart(sheetChild, true, fakeParent, fakeInfo)
	if !ok || part != (driver.Bounds{Size: driver.Size{Width: 350, Height: 40}}) {
		t.Fatalf("detached sheet child visible part = (%+v, %v), want full visible", part, ok)
	}

	// Hidden ancestor hides the child; unhiding during a nav slide makes it visible again.
	sheet.info.Hidden = true
	if _, ok := VisiblePart(sheetChild, false, fakeParent, fakeInfo); ok {
		t.Fatal("child of hidden root reported visible")
	}
	sheet.info.Hidden = false
	if _, ok := VisiblePart(sheetChild, false, fakeParent, fakeInfo); !ok {
		t.Fatal("child of unhidden root reported hidden")
	}
}

// A zoomed scroll view shows its content from the offset at its scale, so what lies past the viewport's unscaled size can show, and what lies inside it can be out of sight.
func TestVisiblePartInZoomedScroll(t *testing.T) {
	root := &fakeContentNode{info: ContentNodeInfo{Alive: true, Root: true, Frame: driver.Bounds{Size: driver.Size{Width: 400, Height: 800}}}}
	scroll := &fakeContentNode{up: root, info: ContentNodeInfo{Alive: true, Scroll: true, Frame: driver.Bounds{Origin: driver.Point{Y: 100}, Size: driver.Size{Width: 400, Height: 700}}}}
	cell := &fakeContentNode{up: scroll, info: ContentNodeInfo{Alive: true, Frame: driver.Bounds{Origin: driver.Point{X: 500, Y: 20}, Size: driver.Size{Width: 100, Height: 40}}}}
	for _, tc := range []struct {
		name string
		zoom float64
		at   driver.Point
		want driver.Bounds
		ok   bool
	}{
		{name: "unzoomed"},
		{name: "zoomed out", zoom: 0.5, want: driver.Bounds{Size: driver.Size{Width: 100, Height: 40}}, ok: true},
		{name: "zoomed out in part", zoom: 0.75, want: driver.Bounds{Size: driver.Size{Width: 100.0 / 3, Height: 40}}, ok: true},
		{name: "zoomed in at the start", zoom: 2},
		{name: "zoomed in and scrolled", zoom: 2, at: driver.Point{X: 1100, Y: 60}, want: driver.Bounds{Origin: driver.Point{X: 50, Y: 10}, Size: driver.Size{Width: 50, Height: 30}}, ok: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			scroll.info.Zoom, scroll.info.ScrollAt = tc.zoom, tc.at
			near := func(a, b driver.Points) bool { return a-b < 0.01 && b-a < 0.01 }
			for _, clip := range []bool{false, true} {
				got, ok := VisiblePart(cell, clip, fakeParent, fakeInfo)
				if ok != tc.ok || !near(got.Origin.X, tc.want.Origin.X) || !near(got.Origin.Y, tc.want.Origin.Y) ||
					!near(got.Size.Width, tc.want.Size.Width) || !near(got.Size.Height, tc.want.Size.Height) {
					t.Errorf("visible part = (%+v, %v), want (%+v, %v)", got, ok, tc.want, tc.ok)
				}
			}
		})
	}
}

func TestContentTrackerOffscreenEvictionAndReentry(t *testing.T) {
	root := &fakeContentNode{
		id:   1,
		info: ContentNodeInfo{Alive: true, Root: true, Frame: driver.Bounds{Size: driver.Size{Width: 390, Height: 844}}},
	}
	scroll := &fakeContentNode{
		id:   2,
		up:   root,
		info: ContentNodeInfo{Alive: true, Scroll: true, Frame: driver.Bounds{Size: driver.Size{Width: 390, Height: 844}}},
	}
	v := &fakeContentNode{
		id:   3,
		up:   scroll,
		info: ContentNodeInfo{Alive: true, Frame: driver.Bounds{Origin: driver.Point{Y: 2000}, Size: driver.Size{Width: 390, Height: 100}}},
	}

	var tracker ContentTracker[*fakeContentNode]
	canDisplay := func(n *fakeContentNode) bool {
		_, ok := VisiblePart(n, false, fakeParent, fakeInfo)
		return ok
	}
	ops := ContentRevisitOps[*fakeContentNode]{
		Alive:         func(n *fakeContentNode) bool { return n.info.Alive },
		CanDisplay:    canDisplay,
		CanDiscard:    func(n *fakeContentNode) bool { return CanDiscardContent(n, fakeParent, fakeInfo) },
		NeedsClipSync: func(n *fakeContentNode) bool { return tracker.IsClipped(n) || n.oversized },
		Evict: func(n *fakeContentNode) {
			n.hasContents = false
			n.evictions++
		},
		SyncClipped: func(n *fakeContentNode) { n.clipSyncs++ },
		Display: func(n *fakeContentNode) {
			n.hasLayer = true
			n.hasContents = true
			n.displays++
			tracker.MarkDisplayed(n)
		},
	}

	// Initial offscreen redraw defers without creating a layer or backing store.
	if canDisplay(v) {
		t.Fatal("offscreen view canDisplay() = true, want false")
	}
	tracker.Defer(v)
	tracker.Revisit(ops)
	if v.hasLayer || v.hasContents || !tracker.IsStale(v) || tracker.IsDisplayed(v) {
		t.Fatalf("offscreen after revisit: hasLayer=%v hasContents=%v stale=%v displayed=%v",
			v.hasLayer, v.hasContents, tracker.IsStale(v), tracker.IsDisplayed(v))
	}

	// Scroll into viewport: wakes stale, creates layer, populates backing store.
	scroll.info.ScrollAt.Y = 1800
	tracker.Revisit(ops)
	if !v.hasLayer || !v.hasContents || tracker.IsStale(v) || !tracker.IsDisplayed(v) || v.displays != 1 {
		t.Fatalf("entered viewport: hasLayer=%v hasContents=%v stale=%v displayed=%v displays=%d",
			v.hasLayer, v.hasContents, tracker.IsStale(v), tracker.IsDisplayed(v), v.displays)
	}

	// Scroll out of viewport: evicts backing store and re-defers to stale.
	scroll.info.ScrollAt.Y = 0
	tracker.Revisit(ops)
	if v.hasContents || v.evictions != 1 || !tracker.IsStale(v) || tracker.IsDisplayed(v) {
		t.Fatalf("scrolled offscreen: hasContents=%v evictions=%d stale=%v displayed=%v",
			v.hasContents, v.evictions, tracker.IsStale(v), tracker.IsDisplayed(v))
	}

	// Scroll back into viewport: redisplays without leaking stale entries.
	scroll.info.ScrollAt.Y = 1950
	tracker.Revisit(ops)
	if !v.hasContents || v.displays != 2 || tracker.IsStale(v) || !tracker.IsDisplayed(v) {
		t.Fatalf("returned to viewport: hasContents=%v displays=%d stale=%v displayed=%v",
			v.hasContents, v.displays, tracker.IsStale(v), tracker.IsDisplayed(v))
	}

	// Zoomable scroll blocks offscreen eviction while visible flag is not hidden.
	scroll.info.BlocksEvict = true
	scroll.info.ScrollAt.Y = 0
	tracker.Revisit(ops)
	if !v.hasContents || v.evictions != 1 || !tracker.IsDisplayed(v) {
		t.Fatalf("zoomable scroll evicted offscreen backing store: hasContents=%v evictions=%d", v.hasContents, v.evictions)
	}

	// Hiding the view/ancestor still evicts even under a zoomable scroll view.
	scroll.info.Hidden = true
	tracker.Revisit(ops)
	if v.hasContents || v.evictions != 2 || tracker.IsDisplayed(v) {
		t.Fatalf("hidden zoomable scroll kept backing store: hasContents=%v evictions=%d", v.hasContents, v.evictions)
	}
}

func TestContentTrackerUnclipSubtree(t *testing.T) {
	root := &fakeContentNode{
		id:   1,
		info: ContentNodeInfo{Alive: true, Root: true, Frame: driver.Bounds{Size: driver.Size{Width: 390, Height: 844}}},
	}
	holder := &fakeContentNode{
		id:   2,
		up:   root,
		info: ContentNodeInfo{Alive: true, Frame: driver.Bounds{Size: driver.Size{Width: 390, Height: 844}}},
	}
	clippedChild := &fakeContentNode{
		id:        3,
		up:        holder,
		oversized: true,
		info:      ContentNodeInfo{Alive: true, Frame: driver.Bounds{Size: driver.Size{Width: 390, Height: 6000}}},
	}
	staleChild := &fakeContentNode{
		id:        4,
		up:        holder,
		oversized: true,
		info:      ContentNodeInfo{Alive: true, Frame: driver.Bounds{Size: driver.Size{Width: 390, Height: 6000}}},
	}
	unrelated := &fakeContentNode{
		id:        5,
		up:        root,
		oversized: true,
		info:      ContentNodeInfo{Alive: true, Frame: driver.Bounds{Size: driver.Size{Width: 390, Height: 6000}}},
	}

	var tracker ContentTracker[*fakeContentNode]
	tracker.MarkDisplayed(clippedChild)
	tracker.SetClipped(clippedChild, true)
	tracker.MarkDisplayed(unrelated)
	tracker.SetClipped(unrelated, true)
	tracker.Defer(staleChild)

	// Holder gains a transform: UnclipSubtree syncs clippedChild and wakes staleChild, leaving unrelated alone.
	holder.info.BlocksClip = true
	tracker.UnclipSubtree(
		func(w *fakeContentNode) bool { return HasAncestor(w, holder, fakeParent) },
		func(w *fakeContentNode) {
			w.clipSyncs++
			tracker.SetClipped(w, false)
		},
		func(w *fakeContentNode) bool { return w.info.Alive },
		func(w *fakeContentNode) bool { return true },
		func(w *fakeContentNode) {
			w.displays++
			tracker.MarkDisplayed(w)
		},
	)

	if clippedChild.clipSyncs != 1 || tracker.IsClipped(clippedChild) {
		t.Fatalf("clippedChild after UnclipSubtree: syncs=%d clipped=%v, want 1/false", clippedChild.clipSyncs, tracker.IsClipped(clippedChild))
	}
	if staleChild.displays != 1 || tracker.IsStale(staleChild) || !tracker.IsDisplayed(staleChild) {
		t.Fatalf("staleChild after UnclipSubtree: displays=%d stale=%v displayed=%v, want 1/false/true",
			staleChild.displays, tracker.IsStale(staleChild), tracker.IsDisplayed(staleChild))
	}
	if unrelated.clipSyncs != 0 || !tracker.IsClipped(unrelated) {
		t.Fatalf("unrelated after UnclipSubtree: syncs=%d clipped=%v, want 0/true", unrelated.clipSyncs, tracker.IsClipped(unrelated))
	}
}
