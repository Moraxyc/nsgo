package viewtree

import (
	"slices"
	"testing"

	"github.com/nsgo-dev/nsgo/internal/driver"
)

type testNode struct {
	origin, offset driver.Point
	hidden         bool
	transparent    bool
	modal          bool
	events         driver.PointerEvents
	bar            driver.Bounds
	children       []*testNode
}

func (v *testNode) PointerVisibility() (bool, bool) { return v.hidden, v.transparent }
func (v *testNode) PointerModal() bool              { return v.modal }

func (v *testNode) PointerReach(p driver.Point) (driver.Point, bool, bool) {
	local := driver.Point{X: p.X - v.origin.X, Y: p.Y - v.origin.Y}
	size := driver.Size{Width: 100, Height: 100}
	self, children := driver.ReachView(size, &driver.ViewProps{PointerEvents: v.events}, driver.Bounds{}, false, nil, local)
	return local, self, children
}

func (v *testNode) PointerChildren(local driver.Point) (driver.Point, []*testNode) {
	return driver.Point{X: local.X + v.offset.X, Y: local.Y + v.offset.Y}, v.children
}

func (v *testNode) ScrollbarContains(local driver.Point) bool { return v.bar.Contains(local) }

func TestHitSkipsUnmatchedHiddenAndTransparentViews(t *testing.T) {
	back, front := &testNode{}, &testNode{}
	root := &testNode{children: []*testNode{back, front}}
	p := driver.Point{X: 10, Y: 10}
	always := func(*testNode) bool { return true }

	if got := Hit(root, p, func(v *testNode) bool { return v == back }); got != back {
		t.Fatal("unmatched front view blocked the press")
	}
	front.transparent = true
	if got := Hit(root, p, always); got != back {
		t.Fatalf("transparent front view took the hit: got %p, want back %p", got, back)
	}
	front.transparent = false
	front.hidden = true
	if got := Hit(root, p, always); got != back {
		t.Fatal("hidden front view blocked the press")
	}
}

func TestViewsAtUsesFrontmostPointerPath(t *testing.T) {
	back, front := &testNode{}, &testNode{}
	root := &testNode{children: []*testNode{back, front}}
	p := driver.Point{X: 10, Y: 10}
	match := func(v *testNode) bool { return v != front }

	if got, took := ViewsAt(root, p, match, nil); !took || !slices.Equal(got, []*testNode{root}) {
		t.Fatal("unmatched front view did not occlude the back view")
	}
	front.transparent = true
	if got, took := ViewsAt(root, p, match, nil); !took || !slices.Equal(got, []*testNode{root, back}) {
		t.Fatal("transparent front view occluded the back view")
	}
	front.transparent = false
	front.events = driver.PointerEventsBoxNone
	child := &testNode{origin: driver.Point{X: 30, Y: 20}}
	front.children = []*testNode{child}
	if got, took := ViewsAt(root, p, match, nil); !took || !slices.Equal(got, []*testNode{root, back}) {
		t.Fatal("a child outside the point blocked the back view")
	}
	front.offset = driver.Point{X: 30, Y: 20}
	if got, took := ViewsAt(root, p, match, nil); !took || !slices.Equal(got, []*testNode{root, child}) {
		t.Fatal("the path did not follow the scrolled child")
	}
}

func TestViewAtReturnsInnermostMatchOnFrontmostPath(t *testing.T) {
	back, front := &testNode{}, &testNode{}
	root := &testNode{children: []*testNode{back, front}}
	p := driver.Point{X: 10, Y: 10}
	notRoot := func(v *testNode) bool { return v != root }

	if got := ViewAt(root, p, notRoot); got != front {
		t.Fatalf("ViewAt = %p, want the front view %p over the back one", got, front)
	}
	if got := ViewAt(root, p, func(v *testNode) bool { return v == back }); got != nil {
		t.Fatalf("ViewAt = %p, want nil: an unmatched front view takes the pointer", got)
	}
	if got := ViewAt(root, p, func(v *testNode) bool { return v == root || v == back }); got != root {
		t.Fatalf("ViewAt = %p, want root %p, the match on the path to the unmatched front view", got, root)
	}

	front.events = driver.PointerEventsNone
	if got := ViewAt(root, p, notRoot); got != back {
		t.Fatalf("ViewAt through pointer-events none = %p, want back %p", got, back)
	}
	front.events = 0
	front.transparent = true
	if got := ViewAt(root, p, notRoot); got != back {
		t.Fatalf("ViewAt through a transparent view = %p, want back %p", got, back)
	}
	front.transparent = false
	front.hidden = true
	if got := ViewAt(root, p, notRoot); got != back {
		t.Fatalf("ViewAt through a hidden view = %p, want back %p", got, back)
	}
	front.hidden = false

	inner := &testNode{}
	child := &testNode{children: []*testNode{inner}}
	front.children = []*testNode{child}
	if got := ViewAt(root, p, notRoot); got != inner {
		t.Fatalf("ViewAt = %p, want the innermost match %p", got, inner)
	}
	if got := ViewAt(root, p, func(v *testNode) bool { return v == front || v == back }); got != front {
		t.Fatalf("ViewAt = %p, want front %p, the innermost match on the path", got, front)
	}
	if got := ViewAt(root, driver.Point{X: 150, Y: 150}, notRoot); got != nil {
		t.Fatalf("ViewAt outside every view = %p, want nil", got)
	}
}

func TestBarAtUsesLocalCoordinatesAndRespectsOcclusion(t *testing.T) {
	back := &testNode{
		origin: driver.Point{X: 20, Y: 40},
		bar: driver.Bounds{
			Origin: driver.Point{X: 6},
			Size:   driver.Size{Width: 4, Height: 100},
		},
	}
	front := &testNode{}
	root := &testNode{
		origin:   driver.Point{X: 12, Y: 21},
		offset:   driver.Point{X: 20, Y: 40},
		children: []*testNode{back, front},
	}
	p := driver.Point{X: 20, Y: 41}
	local := driver.Point{X: 8, Y: 20}

	if got, at := BarAt(root, p); got != nil || at != p {
		t.Fatalf("occluded scrollbar hit = (%p, %v), want no hit at %v", got, at, p)
	}
	root.bar = back.bar
	if got, at := BarAt(root, p); got != root || at != local {
		t.Fatalf("outer scrollbar hit = (%p, %v), want root at %v", got, at, local)
	}
	front.events = driver.PointerEventsNone
	if got, at := BarAt(root, p); got != back || at != local {
		t.Fatalf("inner scrollbar hit = (%p, %v), want back at %v", got, at, local)
	}
}

func TestHitStopsAtModalBoundary(t *testing.T) {
	behind := &testNode{}
	popupBtn := &testNode{origin: driver.Point{X: 20, Y: 20}}
	modal := &testNode{modal: true, children: []*testNode{popupBtn}}
	root := &testNode{children: []*testNode{behind, modal}}

	// Matching a view inside the modal still succeeds.
	if got := Hit(root, driver.Point{X: 30, Y: 30}, func(v *testNode) bool { return v == popupBtn || v == behind }); got != popupBtn {
		t.Fatalf("hit inside modal = %p, want popupBtn %p", got, popupBtn)
	}

	// Unmatched event over the modal/backdrop must not leak through to views behind it.
	if got := Hit(root, driver.Point{X: 10, Y: 10}, func(v *testNode) bool { return v == behind }); got != nil {
		t.Fatalf("unmatched event over modal leaked through to %p, want nil", got)
	}

	// Hidden modal does not block.
	modal.hidden = true
	if got := Hit(root, driver.Point{X: 10, Y: 10}, func(v *testNode) bool { return v == behind }); got != behind {
		t.Fatalf("hidden modal blocked behind view: got %p, want %p", got, behind)
	}
}

func TestScrollsAtFollowsScrollTarget(t *testing.T) {
	outer := &testNode{}
	target := &testNode{}
	inner := &testNode{}
	overlay := &testNode{children: []*testNode{inner}}
	root := &testNode{children: []*testNode{outer, overlay}}
	outer.children = []*testNode{target}

	parents := map[*testNode]*testNode{
		outer:   root,
		overlay: root,
		target:  outer,
		inner:   overlay,
	}
	scrolls := map[*testNode]bool{
		outer:  true,
		target: true,
		inner:  true,
	}
	targets := map[*testNode]*testNode{
		overlay: target,
	}
	isScroll := func(v *testNode) bool { return scrolls[v] }
	getTarget := func(v *testNode) (*testNode, bool) {
		n, ok := targets[v]
		return n, ok && n != nil
	}
	getParent := func(v *testNode) (*testNode, bool) {
		p, ok := parents[v]
		return p, ok && p != nil
	}

	p := driver.Point{X: 10, Y: 10}
	// Inner scroll view stays ahead (innermost) of the redirected target and its outer scroll ancestor.
	got := ScrollsAt(root, p, isScroll, getTarget, getParent, nil)
	if !slices.Equal(got, []*testNode{outer, target, inner}) {
		t.Fatalf("ScrollsAt with inner scroll = %v, want [outer target inner]", got)
	}

	// Over the overlay itself (no inner scroll), scrolls redirect to target and its outer scroll ancestor.
	overlay.children = nil
	got = ScrollsAt(root, p, isScroll, getTarget, getParent, nil)
	if !slices.Equal(got, []*testNode{outer, target}) {
		t.Fatalf("ScrollsAt over overlay = %v, want [outer target]", got)
	}

	// Cycle protection: redirecting back to overlay terminates without looping and still walks target's scroll ancestor.
	targets[target] = overlay
	scrolls[target] = false
	got = ScrollsAt(root, p, isScroll, getTarget, getParent, nil)
	if !slices.Equal(got, []*testNode{outer}) {
		t.Fatalf("ScrollsAt with cycle = %v, want [outer]", got)
	}
}

func buildBenchTree(depth, breadth int) *testNode {
	n := &testNode{}
	if depth == 0 {
		return n
	}
	n.children = make([]*testNode, breadth)
	for i := range breadth {
		n.children[i] = buildBenchTree(depth-1, breadth)
	}
	return n
}

func BenchmarkViewAt(b *testing.B) {
	root := buildBenchTree(6, 4)
	p := driver.Point{X: 10, Y: 10}
	always := func(*testNode) bool { return true }
	b.ReportAllocs()
	for b.Loop() {
		_ = ViewAt(root, p, always)
	}
}

func BenchmarkScrollsAt(b *testing.B) {
	root := buildBenchTree(6, 4)
	p := driver.Point{X: 10, Y: 10}
	isScroll := func(n *testNode) bool { return len(n.children) > 0 }
	noTarget := func(*testNode) (*testNode, bool) { return nil, false }
	noParent := func(*testNode) (*testNode, bool) { return nil, false }
	buf := make([]*testNode, 0, 8)
	b.ReportAllocs()
	for b.Loop() {
		buf = ScrollsAt(root, p, isScroll, noTarget, noParent, buf[:0])
	}
}
