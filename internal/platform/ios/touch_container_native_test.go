//go:build ios && nsgotest

package ios

import (
	"testing"

	"github.com/ebitengine/purego/objc"

	"github.com/nsgo-dev/nsgo/internal/driver"
	"github.com/nsgo-dev/nsgo/internal/platform/apple"
)

// Touch handling and scroll helpers must not treat a view's NsgoContainer
// holder as its primary native view (such as sending UIScrollView selectors
// like isDecelerating or panGestureRecognizer to NsgoContainer).
func TestScrollContainerTouchBrakesAndBlock(t *testing.T) {
	onMainSync(func() {
		host := objc.ID(apple.Class("UIView")).Send(selNew)
		defer host.Send(selRelease)
		s := &surface{native: host, animator: driver.NewAnimator(nil), accessories: map[driver.NodeID]*view{}}

		outer := s.create(driver.KindView, 1)
		scroll := s.create(driver.KindScroll, 2)
		leaf := s.create(driver.KindView, 3)
		s.views, s.root = []*view{nil, outer, scroll, leaf}, 1
		defer s.delete(leaf, false)
		defer s.delete(scroll, false)
		defer s.delete(outer, false)

		host.Send(selAddSubview, outer.native)
		outer.native.Send(selAddSubview, scroll.native)

		// Trigger a clip holder (NsgoContainer) on the scroll view, as a
		// bordered or shadowed scroll view does in real apps.
		vs := driver.DefaultViewStyle
		vs.Clip = true
		vs.Borders = driver.Edges{Top: 1}
		if !scroll.holdClip(&vs) || scroll.container == 0 {
			t.Fatal("expected scroll view with border+clip to allocate NsgoContainer")
		}
		if views[scroll.container] != scroll {
			t.Fatal("expected views[scroll.container] to point to scroll host")
		}

		// Mount leaf inside scroll's NsgoContainer so walking superview from
		// leaf hits NsgoContainer before NsgoScrollView.
		scroll.container.Send(selAddSubview, leaf.native)
		if leaf.native.Send(selSuperview) != scroll.container {
			t.Fatalf("leaf superview = %#x, want container %#x", leaf.native.Send(selSuperview), scroll.container)
		}

		ev := driver.Event{
			Kind:    driver.EventTouch,
			Phase:   driver.GestureBegan,
			Touches: []driver.Touch{{ID: 1}},
			TouchGeometry: &driver.TouchGeometry{
				Targets: map[int]driver.NodeID{1: leaf.id},
			},
		}

		// 1. brakes must not send isDecelerating to NsgoContainer.
		if s.brakes(&ev) {
			t.Fatal("brakes() = true at rest, want false")
		}
		s.handoffGlide = scroll.id
		if !s.brakes(&ev) {
			t.Fatal("brakes() = false while handoffGlide is active, want true")
		}
		s.handoffGlide = 0

		// 2. block(outer, leaf.native) must disable scroll.native's pan
		// without sending panGestureRecognizer to NsgoContainer.
		pan := scroll.native.Send(sel("panGestureRecognizer"))
		if pan == 0 {
			t.Fatal("scroll view has no panGestureRecognizer")
		}
		s.block(outer, leaf.native)
		if objc.Send[bool](pan, sel("isEnabled")) {
			t.Fatal("scroll panGestureRecognizer still enabled after block(outer, leaf)")
		}
		s.block(nil, 0)
		if !objc.Send[bool](pan, sel("isEnabled")) {
			t.Fatal("scroll panGestureRecognizer not re-enabled after block(nil, 0)")
		}

		// 3. block(scroll, leaf.native) must stop before scroll.native and
		// not crash on or disable scroll's own pan via scroll.container.
		s.block(scroll, leaf.native)
		if !objc.Send[bool](pan, sel("isEnabled")) {
			t.Fatal("scroll panGestureRecognizer disabled when scroll itself is the responder")
		}
		s.block(nil, 0)

		// 4. scrollView must only recognize the UIScrollView native view, not
		// its NsgoContainer holder (otherwise scrollTapReceives thinks the
		// holder is a nested scroll view and suppresses keyboard dismissal).
		if got := scrollView(scroll.container); got != nil {
			t.Fatalf("scrollView(scroll.container) = %v, want nil", got)
		}
		if got := scrollView(scroll.native); got != scroll {
			t.Fatalf("scrollView(scroll.native) = %v, want %v", got, scroll)
		}

		// 5. handlesTouches up to scroll.native must not match scroll itself
		// via scroll.container.
		scroll.events = 1 << driver.EventPress
		if handlesTouches(leaf.native, scroll.native) {
			t.Fatal("handlesTouches(leaf, scroll.native) = true via scroll.container, want false")
		}
		leaf.events = 1 << driver.EventPress
		if !handlesTouches(leaf.native, scroll.native) {
			t.Fatal("handlesTouches(leaf, scroll.native) = false for pressable leaf, want true")
		}
	})
}
