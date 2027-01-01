//go:build ios && nsgotest

package ios

import (
	"strings"
	"testing"

	"github.com/ebitengine/purego/objc"

	"github.com/nsgo-dev/nsgo/internal/driver"
	"github.com/nsgo-dev/nsgo/internal/platform/apple"
)

func TestScrolledOutCanvasReleasesItsContentsAndDrawsAgain(t *testing.T) {
	onMainSync(func() {
		host := objc.ID(apple.Class("UIView")).Send(selNew)
		defer host.Send(selRelease)
		s := &surface{native: host, animator: driver.NewAnimator(nil), accessories: map[driver.NodeID]*view{}}
		s.env.PixelRatio = 3
		s.EnableCanvas()

		scroll := s.create(driver.KindScroll, 1)
		v := s.create(driver.KindCanvas, 2)
		s.views, s.root = []*view{nil, scroll, v}, 1
		defer s.delete(scroll, false)
		defer s.delete(v, false)
		v.up = scroll
		scroll.children().Send(selAddSubview, v.native)
		scroll.frame.Size = driver.Size{Width: 40, Height: 40}
		v.frame = driver.Bounds{Origin: driver.Point{Y: 200}, Size: driver.Size{Width: 20, Height: 20}}

		// Offscreen canvas defers layer allocation and backing store.
		canvases.Load().apply(s, v, driver.NewDrawing(nil).FillRect(0, 0, 20, 20))
		if v.contentLayer != 0 || !s.content.IsStale(v) {
			t.Fatalf("offscreen canvas: contentLayer=%v stale=%v, want 0 and true", v.contentLayer, s.content.IsStale(v))
		}

		// Scroll into view: creates layer, stays synchronous, populates contents.
		scroll.sc.at.Y = 180
		s.revisit()
		layer := v.contentLayer
		if layer == 0 {
			t.Fatal("entering viewport did not create contentLayer")
		}
		if apple.MsgBool(layer, sel("drawsAsynchronously")) {
			t.Fatal("static canvas enabled drawsAsynchronously on first display")
		}
		layer.Send(sel("displayIfNeeded"))
		if layer.Send(sel("contents")) == 0 {
			t.Fatal("visible canvas did not draw")
		}

		// Scroll out of view: evicts backing store and disables bounds-change redraw.
		scroll.sc.at.Y = 0
		s.revisit()
		if layer.Send(sel("contents")) != 0 {
			t.Fatal("offscreen canvas kept its backing store")
		}
		v.frame.Size.Height = 25
		v.sizeContent()
		layer.Send(sel("displayIfNeeded"))
		if layer.Send(sel("contents")) != 0 {
			t.Fatal("resizing redrew an offscreen canvas")
		}

		// Scroll back into view: restores backing store.
		scroll.sc.at.Y = 180
		s.revisit()
		layer.Send(sel("displayIfNeeded"))
		if layer.Send(sel("contents")) == 0 {
			t.Fatal("canvas did not redraw on returning to the viewport")
		}
	})
}

func TestLargeTextAt3xClipsBackingStoreAndFollowsScroll(t *testing.T) {
	onMainSync(func() {
		host := objc.ID(apple.Class("UIView")).Send(selNew)
		defer host.Send(selRelease)
		s := &surface{native: host, animator: driver.NewAnimator(nil), accessories: map[driver.NodeID]*view{}}
		s.env.PixelRatio = 3

		scroll := s.create(driver.KindScroll, 1)
		v := s.create(driver.KindText, 2)
		s.views, s.root = []*view{nil, scroll, v}, 1
		defer s.delete(scroll, false)
		defer s.delete(v, false)
		v.up = scroll
		scroll.children().Send(selAddSubview, v.native)
		scroll.frame.Size = driver.Size{Width: 390, Height: 600}

		text := strings.Repeat("Tall iOS 3x Retina line of text to exceed 4096px height.\n", 320)
		prepared := apple.TextEngine{}.Prepare(&driver.AttributedText{
			Text:  text,
			Style: driver.TextStyle{Font: driver.Font{Size: 16}, Color: driver.RGB(0)},
		})
		size := prepared.Measure(390)
		v.layout = prepared.Layout(size).(*apple.Layout)
		prepared.Release()
		v.box = driver.Bounds{Size: size}
		v.frame.Size = size
		if !apple.NeedsClippedContent(driver.Bounds{Size: size}, 3) {
			t.Fatalf("fixture size %+v did not exceed 3x clipping budget", size)
		}

		v.display()
		layer := v.contentLayer
		layer.Send(sel("displayIfNeeded"))
		if !s.content.IsClipped(v) {
			t.Fatal("oversized 3x text view did not enter clipped mode")
		}
		if layer.Send(sel("contents")) == 0 {
			t.Fatal("clipped 3x text did not draw")
		}
		f0 := objc.Send[apple.CGRect](layer, sel("frame"))
		if f0.Size.Height >= float64(size.Height) || f0.Size.Height > 600+apple.TextContentClipMargin+2 {
			t.Fatalf("initial 3x clipped height = %v (full %v)", f0.Size.Height, size.Height)
		}

		// Scroll past the clip margin: layer shifts to cover the new visible slice.
		scroll.sc.at.Y = 1500
		s.revisit()
		f1 := objc.Send[apple.CGRect](layer, sel("frame"))
		if f1.Origin.Y > 1500 || f1.Origin.Y+f1.Size.Height < 2100 {
			t.Fatalf("scrolled 3x clipped frame %+v does not cover [1500, 2100]", f1)
		}
		layer.Send(sel("displayIfNeeded"))
		if layer.Send(sel("contents")) == 0 {
			t.Fatal("shifted 3x clipped text did not draw")
		}

		// Scroll completely offscreen: backing store is evicted.
		scroll.sc.at.Y = size.Height + 200
		s.revisit()
		if layer.Send(sel("contents")) != 0 {
			t.Fatal("offscreen 3x clipped text kept its backing store")
		}
	})
}

func TestAdaptiveCanvasDrawsAsynchronously(t *testing.T) {
	onMainSync(func() {
		host := objc.ID(apple.Class("UIView")).Send(selNew)
		defer host.Send(selRelease)
		s := &surface{native: host, animator: driver.NewAnimator(nil), accessories: map[driver.NodeID]*view{}}
		s.env.PixelRatio = 3
		s.EnableCanvas()

		v := s.create(driver.KindCanvas, 1)
		s.views, s.root = []*view{nil, v}, 1
		defer s.delete(v, false)
		v.frame.Size = driver.Size{Width: 40, Height: 40}
		canvases.Load().apply(s, v, driver.NewDrawing(nil).FillRect(0, 0, 40, 40))

		layer := v.contentLayer
		for i := range apple.FrequentCanvasPaints - 1 {
			v.display()
			layer.Send(sel("displayIfNeeded"))
			if apple.MsgBool(layer, sel("drawsAsynchronously")) {
				t.Fatalf("paint %d enabled drawsAsynchronously below threshold", i+1)
			}
		}

		// 10th paint within one second flips drawsAsynchronously on.
		v.display()
		layer.Send(sel("displayIfNeeded"))
		if !apple.MsgBool(layer, sel("drawsAsynchronously")) {
			t.Fatal("frequent canvas did not enable drawsAsynchronously at 10 paints/sec")
		}
	})
}

func TestHiddenScreenReleasesItsContentsAndDrawsAgain(t *testing.T) {
	onMainSync(func() {
		host := objc.ID(apple.Class("UIView")).Send(selNew)
		defer host.Send(selRelease)
		s := &surface{native: host, animator: driver.NewAnimator(nil), accessories: map[driver.NodeID]*view{}}
		s.env.PixelRatio = 3
		s.EnableCanvas()

		root := s.create(driver.KindView, 1)
		screen := s.create(driver.KindView, 2)
		v := s.create(driver.KindCanvas, 3)
		s.views, s.root = []*view{nil, root, screen, v}, 1
		defer s.delete(root, false)
		defer s.delete(screen, false)
		defer s.delete(v, false)
		screen.up, v.up = root, screen
		root.children().Send(selAddSubview, screen.native)
		screen.children().Send(selAddSubview, v.native)
		root.frame.Size = driver.Size{Width: 40, Height: 40}
		screen.frame.Size = driver.Size{Width: 40, Height: 40}
		v.frame.Size = driver.Size{Width: 20, Height: 20}

		canvases.Load().apply(s, v, driver.NewDrawing(nil).FillRect(0, 0, 20, 20))
		layer := v.contentLayer
		if layer == 0 {
			t.Fatal("visible canvas has no contentLayer")
		}
		layer.Send(sel("displayIfNeeded"))
		if layer.Send(sel("contents")) == 0 {
			t.Fatal("visible canvas did not draw")
		}

		// Its screen hides, as a covered screen of a stack does.
		screen.style = &driver.ViewStyle{Hidden: true}
		s.revisit()
		if layer.Send(sel("contents")) != 0 {
			t.Fatal("canvas on a hidden screen kept its backing store")
		}
		canvases.Load().apply(s, v, driver.NewDrawing(nil).FillRect(0, 0, 10, 10))
		layer.Send(sel("displayIfNeeded"))
		if layer.Send(sel("contents")) != 0 {
			t.Fatal("a new drawing redrew a canvas on a hidden screen")
		}

		// The screen shows again.
		screen.style = nil
		s.revisit()
		layer.Send(sel("displayIfNeeded"))
		if layer.Send(sel("contents")) == 0 {
			t.Fatal("canvas did not redraw once its screen showed")
		}
	})
}

// The keyboard comes up before the app lays out for it. A scroll view that has moved above it since, as in a sheet, keeps none of the room it took, nor the place it scrolled to for it.
func TestScrollGivesTheKeyboardsRoomBack(t *testing.T) {
	onMainSync(func() {
		window := objc.ID(apple.Class("UIWindow")).Send(selAlloc).Send(sel("initWithFrame:"), apple.Rect(0, 0, 400, 800))
		defer window.Send(selRelease)
		s := &surface{native: window, animator: driver.NewAnimator(nil), accessories: map[driver.NodeID]*view{}}
		v := s.create(driver.KindScroll, 1)
		s.views, s.root = []*view{nil, v}, 1
		defer s.delete(v, false)
		window.Send(selAddSubview, v.native)
		v.configureScroll(&driver.ScrollConfig{})
		v.setContent(driver.Size{Width: 400, Height: 500})
		place := func(y, height float64, want driver.Points) {
			t.Helper()
			v.native.Send(selSetFrame, apple.Rect(0, y, 400, height))
			s.pullBackResizedScrolls()
			if v.sc.keyboard != want {
				t.Fatalf("at %v the keyboard takes %v of the scroll view, want %v", y, v.sc.keyboard, want)
			}
		}

		s.keyboardState, s.keyboardScroll = keyboardState{phase: keyboardShown, inset: 300}, v
		place(300, 500, 300)
		v.native.Send(sel("setContentOffset:"), apple.CGPoint{Y: 200})
		place(150, 500, 150)
		place(0, 500, 0)
		if at := objc.Send[apple.CGPoint](v.native, selContentOffset); at != (apple.CGPoint{}) {
			t.Errorf("the scroll view stays at %+v with room for all of its content", at)
		}
	})
}

// A scroll view that starts zoomed out shows its content at that scale, in the middle, as large as the scale makes it: with a larger content size a drag would move it rather than the pages around it.
func TestScrollStartsAtItsZoomScale(t *testing.T) {
	onMainSync(func() {
		window := objc.ID(apple.Class("UIWindow")).Send(selAlloc).Send(sel("initWithFrame:"), apple.Rect(0, 0, 400, 800))
		defer window.Send(selRelease)
		s := &surface{native: window, animator: driver.NewAnimator(nil), accessories: map[driver.NodeID]*view{}}
		v := s.create(driver.KindScroll, 1)
		s.views, s.root = []*view{nil, v}, 1
		defer s.delete(v, false)
		window.Send(selAddSubview, v.native)

		v.configureScroll(&driver.ScrollConfig{MinZoomScale: 0.25, MaxZoomScale: 3, ZoomScale: 0.25, CenterContent: true})
		v.setContent(driver.Size{Width: 1600, Height: 2400})
		v.frame.Size = driver.Size{Width: 400, Height: 800}
		v.native.Send(selSetFrame, apple.Rect(0, 0, 400, 800))
		s.pullBackResizedScrolls()

		if z := objc.Send[float64](v.native, selZoomScale); z != 0.25 {
			t.Fatalf("zoom scale = %v, want 0.25", z)
		}
		if size := objc.Send[apple.CGSize](v.native, sel("contentSize")); size != (apple.CGSize{Width: 400, Height: 600}) {
			t.Errorf("content size = %+v, want 400 by 600", size)
		}
		if at := objc.Send[apple.CGPoint](v.sc.zoom, sel("center")); at != (apple.CGPoint{X: 200, Y: 400}) {
			t.Errorf("content is centered on %+v, want the middle of the view", at)
		}

		// The turned screen fits the content at another scale, with other limits.
		v.configureScroll(&driver.ScrollConfig{MinZoomScale: 0.125, MaxZoomScale: 3, ZoomScale: 0.125, CenterContent: true})
		v.frame.Size = driver.Size{Width: 800, Height: 300}
		v.native.Send(selSetFrame, apple.Rect(0, 0, 800, 300))
		s.resizedScrolls = append(s.resizedScrolls, v)
		s.pullBackResizedScrolls()
		if size := objc.Send[apple.CGSize](v.native, sel("contentSize")); size != (apple.CGSize{Width: 200, Height: 300}) {
			t.Errorf("content size after a rotation = %+v, want 200 by 300", size)
		}
		if at := objc.Send[apple.CGPoint](v.sc.zoom, sel("center")); at != (apple.CGPoint{X: 400, Y: 150}) {
			t.Errorf("content is centered on %+v after a rotation, want the middle of the view", at)
		}
	})
}

func TestZoomableScrollKeepsOffscreenCanvasBackingStore(t *testing.T) {
	onMainSync(func() {
		host := objc.ID(apple.Class("UIView")).Send(selNew)
		defer host.Send(selRelease)
		s := &surface{native: host, animator: driver.NewAnimator(nil), accessories: map[driver.NodeID]*view{}}
		s.env.PixelRatio = 3
		s.EnableCanvas()

		scroll := s.create(driver.KindScroll, 1)
		v := s.create(driver.KindCanvas, 2)
		s.views, s.root = []*view{nil, scroll, v}, 1
		defer s.delete(scroll, false)
		defer s.delete(v, false)
		v.up = scroll
		scroll.children().Send(selAddSubview, v.native)
		scroll.frame.Size = driver.Size{Width: 40, Height: 40}
		scroll.sc.config.MinZoomScale = 0.5
		scroll.sc.config.MaxZoomScale = 2
		scroll.sc.at.Y = 50
		v.frame = driver.Bounds{Origin: driver.Point{Y: 50}, Size: driver.Size{Width: 20, Height: 20}}

		canvases.Load().apply(s, v, driver.NewDrawing(nil).FillRect(0, 0, 20, 20))
		layer := v.contentLayer
		layer.Send(sel("displayIfNeeded"))
		if layer.Send(sel("contents")) == 0 {
			t.Fatal("visible canvas did not draw")
		}

		// Zooming out can bring it back beyond its unscaled bounds.
		scroll.sc.at.Y = 0
		s.revisit()
		if layer.Send(sel("contents")) == 0 {
			t.Fatal("canvas in a zoomable scroll view lost its backing store")
		}
	})
}
