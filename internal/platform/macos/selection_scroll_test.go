//go:build darwin && !ios

package macos

import (
	"testing"
	"time"

	"github.com/nsgo-dev/nsgo/internal/driver"
	"github.com/nsgo-dev/nsgo/internal/platform/apple"
)

// TestSelectionAutoscrollLeavesTheTrackpadAlone has a selection drag wait for the trackpad's scroll and the spring back past an edge, then pass on to the view around, as the inner one is at its end.
func TestSelectionAutoscrollLeavesTheTrackpadAlone(t *testing.T) {
	onMain(func() {
		s, cleanup := newScrollFollowTestSurface(t, 300, 300, nil)
		defer cleanup()
		style := driver.DefaultViewStyle
		cfg := driver.ScrollConfig{ZoomScale: 1}
		size := func(h driver.Points) driver.Bounds {
			return driver.Bounds{Size: driver.Size{Width: 300, Height: h}}
		}
		s.apply(&driver.MountBatch{Root: 1, Items: []driver.MountItem{
			{Kind: driver.ItemCreate, ID: 1, View: driver.KindView},
			{Kind: driver.ItemFrame, ID: 1, Frame: size(300)},
			{Kind: driver.ItemViewStyle, ID: 1, ViewStyle: &style},
			{Kind: driver.ItemCreate, ID: 2, View: driver.KindScroll},
			{Kind: driver.ItemInsert, ID: 2, Parent: 1},
			{Kind: driver.ItemFrame, ID: 2, Frame: size(200)},
			{Kind: driver.ItemViewStyle, ID: 2, ViewStyle: &style},
			{Kind: driver.ItemScrollConfig, ID: 2, Payload: &cfg},
			{Kind: driver.ItemScrollContent, ID: 2, Size: driver.Size{Width: 300, Height: 900}},
			{Kind: driver.ItemCreate, ID: 3, View: driver.KindScroll},
			{Kind: driver.ItemInsert, ID: 3, Parent: 2},
			{Kind: driver.ItemFrame, ID: 3, Frame: size(100)},
			{Kind: driver.ItemViewStyle, ID: 3, ViewStyle: &style},
			{Kind: driver.ItemScrollConfig, ID: 3, Payload: &cfg},
			{Kind: driver.ItemScrollContent, ID: 3, Size: driver.Size{Width: 300, Height: 400}},
		}})
		s.stopTicking()
		outer, inner := s.views[2], s.views[3]
		// 50 points past the outer view's edge, 150 past the inner's.
		at := s.views[1].outOfView(apple.CGPoint{X: 50, Y: 250})
		sl := &selection{area: s.views[1], down: true, dragging: true, at: at, scroll: inner}
		s.selecting = sl
		const frame = time.Second / 60
		near := func(a, b driver.Points) bool { return abs(a-b) < 0.01 }
		if !s.autoscrollSelection(frame) || !near(inner.pos(), 40) || outer.pos() != 0 {
			t.Errorf("a frame moved the inner view to %v and the outer to %v, want 40 and 0", inner.pos(), outer.pos())
		}

		// A trackpad pulls the inner view past its end, holds it there and lets go.
		s.wheels.chain = []*view{inner, outer}
		now := mediaTime()
		pull := func(phase uint, dy driver.Points) {
			now += frame
			s.gestureEvent(0, phase, 0, dy, now)
			s.tickScrolls(now)
			s.stopTicking()
		}
		pull(phaseBegan, 0)
		for range 20 {
			pull(phaseChanged, 40)
		}
		for range 6 {
			now += frame
			s.tickScrolls(now)
		}
		held := inner.pos()
		if held <= 301 {
			t.Fatalf("the trackpad pulled the inner view to %v, not past its end at 300", held)
		}
		if !s.autoscrollSelection(frame) || inner.pos() != held || outer.pos() != 0 {
			t.Errorf("a frame moved the stretched view from %v to %v and the outer to %v", held, inner.pos(), outer.pos())
		}
		pull(phaseEnded, 0)
		back := inner.pos()
		for i := 0; inner.sc.phase.kind != atRest || inner.sc.resampled.Active(); i++ {
			if i == 600 {
				t.Fatalf("the inner view never came to rest: phase %v at %v", inner.sc.phase.kind, inner.pos())
			}
			s.autoscrollSelection(frame)
			if inner.pos() > back+0.01 || outer.pos() != 0 {
				t.Fatalf("springing back, the inner view went from %v to %v and the outer to %v", back, inner.pos(), outer.pos())
			}
			back = inner.pos()
			now += frame
			s.tickScrolls(now)
		}
		if !near(inner.pos(), 300) {
			t.Errorf("the inner view sprang back to %v, want 300", inner.pos())
		}
		if !s.autoscrollSelection(frame) || !near(inner.pos(), 300) || !near(outer.pos(), 20) {
			t.Errorf("with the inner view at its end a frame moved it to %v and the outer to %v, want 300 and 20", inner.pos(), outer.pos())
		}
		outer.moveTo(0)
		outer.commit()

		// Inside the views nothing scrolls, up to their very edge.
		inner.moveTo(0)
		sl.at = s.views[1].outOfView(apple.CGPoint{X: 50, Y: 79})
		if s.autoscrollSelection(frame) {
			t.Error("a drag inside the inner view scrolled")
		}
		s.selecting = nil
	})
}
