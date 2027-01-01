//go:build darwin && !ios

package macos

import (
	"strings"
	"testing"

	"github.com/ebitengine/purego/objc"

	"github.com/nsgo-dev/nsgo/internal/driver"
	"github.com/nsgo-dev/nsgo/internal/platform/apple"
)

func TestTextContentLayerUsesRGBA8Format(t *testing.T) {
	onMain(func() {
		loadAppKit()
		pool := objc.ID(apple.Class("NSAutoreleasePool")).Send(selNew)
		defer pool.Send(sel("drain"))
		s := &surface{native: objc.ID(classView).Send(selNew), animator: driver.NewAnimator(nil)}
		defer s.native.Send(selRelease)
		s.env.PixelRatio = 2

		const qc = "/System/Library/Frameworks/QuartzCore.framework/QuartzCore"
		wantID := apple.Global(qc, "kCAContentsFormatRGBA8Uint")
		want := apple.GoString(wantID)
		if want == "" {
			t.Fatal("kCAContentsFormatRGBA8Uint symbol missing")
		}

		// Verify SetContentsFormatRGBA8 switches a layer back from RGBA16Float
		// even on non-XDR displays where CALayer already defaults to RGBA8Uint.
		if f16 := apple.Global(qc, "kCAContentsFormatRGBA16Float"); f16 != 0 {
			probe := objc.ID(apple.Class("CALayer")).Send(selNew)
			defer probe.Send(selRelease)
			apple.Msg(probe, sel("setContentsFormat:"), uintptr(f16))
			if got := apple.GoString(probe.Send(sel("contentsFormat"))); got == want {
				t.Fatalf("probe layer did not accept RGBA16Float, stayed %q", got)
			}
			apple.SetContentsFormatRGBA8(probe)
			if got := apple.GoString(probe.Send(sel("contentsFormat"))); got != want {
				t.Fatalf("SetContentsFormatRGBA8 left contentsFormat = %q, want %q", got, want)
			}
		}

		v := s.create(driver.KindText, 1)
		s.views, s.root = []*view{nil, v}, 1
		defer s.delete(v, false)
		prepared := apple.TextEngine{}.Prepare(&driver.AttributedText{
			Text:  "rgba8 text",
			Style: driver.TextStyle{Font: driver.Font{Size: 14}, Color: driver.RGB(0)},
		})
		size := prepared.Measure(driver.Auto)
		v.layout = prepared.Layout(size).(*apple.Layout)
		prepared.Release()
		v.box = driver.Bounds{Size: size}
		v.frame.Size = size
		v.display()
		if got := apple.GoString(v.contentLayer.Send(sel("contentsFormat"))); got != want {
			t.Fatalf("text contentLayer contentsFormat = %q, want %q", got, want)
		}
	})
}

// A canvas in color keeps 8 bits a channel, whatever Core Animation would choose for its screen, and leaves the choice to it again once an image, which may have more, is drawn. One color alone is left to it from the start: it keeps only the coverage.
func TestCanvasInColorUsesRGBA8Format(t *testing.T) {
	onMain(func() {
		loadAppKit()
		pool := objc.ID(apple.Class("NSAutoreleasePool")).Send(selNew)
		defer pool.Send(sel("drain"))
		const qc = "/System/Library/Frameworks/QuartzCore.framework/QuartzCore"
		eight, automatic := apple.Global(qc, "kCAContentsFormatRGBA8Uint"), apple.Global(qc, "kCAContentsFormatAutomatic")
		if automatic == 0 {
			t.Skip("this system has no kCAContentsFormatAutomatic")
		}
		s := &surface{native: objc.ID(classView).Send(selNew), animator: driver.NewAnimator(nil)}
		defer s.native.Send(selRelease)
		s.env.PixelRatio = 2
		s.EnableCanvas()
		v := s.create(driver.KindCanvas, 1)
		s.views, s.root = []*view{nil, v}, 1
		defer s.delete(v, false)
		v.frame.Size = driver.Size{Width: 20, Height: 20}
		play := func(d *driver.Drawing) string {
			canvases.Load().apply(s, v, d)
			v.contentLayer.Send(sel("displayIfNeeded"))
			if v.contentLayer.Send(sel("contents")) == 0 {
				t.Error("the canvas did not draw")
			}
			return apple.GoString(v.contentLayer.Send(sel("contentsFormat")))
		}
		one := func() *driver.Drawing {
			return driver.NewDrawing(nil).SetFillColor(driver.RGB(0xff0000)).FillRect(0, 0, 20, 20)
		}
		two := func() *driver.Drawing { return one().SetFillColor(driver.RGB(0x00ff00)).FillRect(5, 5, 5, 5) }
		play(one())
		// As AppKit sets it on a layer in a window.
		v.contentLayer.Send(sel("setContentsFormat:"), automatic)
		if got := play(one()); got != apple.GoString(automatic) {
			t.Errorf("one color: %q, want %q", got, apple.GoString(automatic))
		}
		if got := play(two()); got != apple.GoString(eight) {
			t.Errorf("two colors: %q, want %q", got, apple.GoString(eight))
		}
		if got := play(two().DrawImage(driver.ImageSource{Data: []byte("p")}, 0, 0)); got != apple.GoString(automatic) {
			t.Errorf("an image: %q, want %q", got, apple.GoString(automatic))
		}
	})
}

func TestScrolledOutCanvasReleasesItsContentsAndDrawsAgain(t *testing.T) {
	onMain(func() {
		loadAppKit()
		pool := objc.ID(apple.Class("NSAutoreleasePool")).Send(selNew)
		defer pool.Send(sel("drain"))
		s := &surface{native: objc.ID(classView).Send(selNew), animator: driver.NewAnimator(nil)}
		defer s.native.Send(selRelease)
		s.env.PixelRatio = 2
		s.EnableCanvas()
		scroll := s.create(driver.KindScroll, 1)
		v := s.create(driver.KindCanvas, 2)
		s.views, s.root = []*view{nil, scroll, v}, 1
		defer s.delete(scroll, false)
		defer s.delete(v, false)
		v.up = scroll
		scroll.childHost().Send(selAddSubview, v.native)
		scroll.frame.Size = driver.Size{Width: 40, Height: 40}
		v.frame.Size = driver.Size{Width: 20, Height: 20}
		canvases.Load().apply(s, v, driver.NewDrawing(nil).FillRect(0, 0, 20, 20))
		layer := v.contentLayer
		layer.Send(sel("displayIfNeeded"))
		if layer.Send(sel("contents")) == 0 {
			t.Fatal("the visible canvas did not draw")
		}

		scroll.sc.at.Y = 40
		s.revisit()
		if layer.Send(sel("contents")) != 0 {
			t.Fatal("the offscreen canvas kept its backing store")
		}
		v.frame.Size.Height = 25
		v.sizeContent()
		layer.Send(sel("displayIfNeeded"))
		if layer.Send(sel("contents")) != 0 {
			t.Fatal("resizing redrew an offscreen canvas")
		}

		scroll.sc.at.Y = 0
		s.revisit()
		layer.Send(sel("displayIfNeeded"))
		if layer.Send(sel("contents")) == 0 {
			t.Fatal("the canvas did not redraw on returning to the viewport")
		}
	})
}

func TestZoomableScrollKeepsOffscreenCanvasBackingStore(t *testing.T) {
	onMain(func() {
		loadAppKit()
		pool := objc.ID(apple.Class("NSAutoreleasePool")).Send(selNew)
		defer pool.Send(sel("drain"))
		s := &surface{native: objc.ID(classView).Send(selNew), animator: driver.NewAnimator(nil)}
		defer s.native.Send(selRelease)
		s.env.PixelRatio = 2
		s.EnableCanvas()
		scroll := s.create(driver.KindScroll, 1)
		v := s.create(driver.KindCanvas, 2)
		s.views, s.root = []*view{nil, scroll, v}, 1
		defer s.delete(scroll, false)
		defer s.delete(v, false)
		v.up = scroll
		scroll.childHost().Send(selAddSubview, v.native)
		scroll.frame.Size = driver.Size{Width: 40, Height: 40}
		scroll.sc.config.MinZoomScale = 0.5
		scroll.sc.config.MaxZoomScale = 2
		scroll.sc.zoom = 1
		scroll.sc.at.Y = 50
		v.frame = driver.Bounds{Origin: driver.Point{Y: 50}, Size: driver.Size{Width: 20, Height: 20}}
		canvases.Load().apply(s, v, driver.NewDrawing(nil).FillRect(0, 0, 20, 20))
		layer := v.contentLayer
		layer.Send(sel("displayIfNeeded"))
		if layer.Send(sel("contents")) == 0 {
			t.Fatal("the visible canvas did not draw")
		}

		// Scroll away at 1x, then zoom out to 0.5x so y=50..70 re-enters the 40pt viewport ([0, 80)).
		scroll.sc.at.Y = 0
		s.revisit()
		scroll.sc.zoom = 0.5
		s.revisit()
		layer.Send(sel("displayIfNeeded"))
		if layer.Send(sel("contents")) == 0 {
			t.Fatal("zooming out revealed a canvas whose backing store was discarded at 1x")
		}
	})
}

func TestDiscardedAnimatedCanvasFullRedrawsOnReturn(t *testing.T) {
	onMain(func() {
		loadAppKit()
		pool := objc.ID(apple.Class("NSAutoreleasePool")).Send(selNew)
		defer pool.Send(sel("drain"))
		s := &surface{native: objc.ID(classView).Send(selNew), animator: driver.NewAnimator(nil)}
		defer s.native.Send(selRelease)
		s.env.PixelRatio = 2
		s.EnableCanvas()
		scroll := s.create(driver.KindScroll, 1)
		v := s.create(driver.KindCanvas, 2)
		s.views, s.root = []*view{nil, scroll, v}, 1
		defer s.delete(scroll, false)
		defer s.delete(v, false)
		v.up = scroll
		scroll.childHost().Send(selAddSubview, v.native)
		scroll.frame.Size = driver.Size{Width: 40, Height: 40}
		v.frame.Size = driver.Size{Width: 20, Height: 20}
		canvases.Load().apply(s, v, driver.NewDrawing(nil).FillRect(0, 0, 10, 10))
		layer := v.contentLayer
		layer.Send(sel("displayIfNeeded"))
		if layer.Send(sel("contents")) == 0 || len(v.played) == 0 {
			t.Fatal("the visible canvas did not draw")
		}

		// Scroll offscreen: backing store is discarded and v becomes stale while v.played stays populated.
		scroll.sc.at.Y = 40
		s.revisit()
		if layer.Send(sel("contents")) != 0 || !s.content.IsStale(v) {
			t.Fatalf("offscreen canvas: contents=%v stale=%v, want 0 and true", layer.Send(sel("contents")), s.content.IsStale(v))
		}

		// Scroll back into view and invoke redrawAnimated before revisit() runs:
		// must fall through to a full display, re-enabling needsDisplayOnBoundsChange and re-registering v.
		scroll.sc.at.Y = 0
		v.redrawAnimated()
		if !s.content.IsDisplayed(v) {
			t.Fatal("redrawAnimated did not re-register canvas in displayedContent")
		}
		if !apple.MsgBool(layer, sel("needsDisplayOnBoundsChange")) {
			t.Fatal("redrawAnimated left needsDisplayOnBoundsChange false")
		}
		layer.Send(sel("displayIfNeeded"))
		if layer.Send(sel("contents")) == 0 {
			t.Fatal("redrawAnimated did not restore backing store")
		}
		s.revisit()
		if s.content.IsStale(v) {
			t.Fatal("revisit did not clear stale on visible canvas")
		}
	})
}

func attachOversizedText(t *testing.T, v *view, scale float64) driver.Size {
	t.Helper()
	longLine := strings.Repeat("abcdefghij", 90)
	text := strings.Repeat(longLine+"\n", 45)
	prepared := apple.TextEngine{}.Prepare(&driver.AttributedText{
		Text:  text,
		Style: driver.TextStyle{Font: driver.Font{Family: driver.FontMonospace, Size: 12}, Color: driver.RGB(0)},
	})
	size := prepared.Measure(driver.Auto)
	v.layout = prepared.Layout(size).(*apple.Layout)
	prepared.Release()
	v.box = driver.Bounds{Size: size}
	v.frame.Size = size
	if !apple.NeedsClippedContent(driver.Bounds{Size: size}, scale) {
		t.Fatalf("test fixture size %+v did not exceed clipping threshold at %vx", size, scale)
	}
	return size
}

func TestLargeTextClipsBackingStoreAndFollowsScroll(t *testing.T) {
	onMain(func() {
		loadAppKit()
		pool := objc.ID(apple.Class("NSAutoreleasePool")).Send(selNew)
		defer pool.Send(sel("drain"))
		s := &surface{native: objc.ID(classView).Send(selNew), animator: driver.NewAnimator(nil)}
		defer s.native.Send(selRelease)
		s.env.PixelRatio = 2

		scroll := s.create(driver.KindScroll, 1)
		v := s.create(driver.KindText, 2)
		s.views, s.root = []*view{nil, scroll, v}, 1
		defer s.delete(scroll, false)
		defer s.delete(v, false)
		v.up = scroll
		scroll.childHost().Send(selAddSubview, v.native)
		scroll.frame.Size = driver.Size{Width: 680, Height: 320}

		size := attachOversizedText(t, v, 2)

		v.display()
		layer := v.contentLayer
		layer.Send(sel("displayIfNeeded"))
		if !s.content.IsClipped(v) {
			t.Fatal("oversized text view did not enter clippedContent mode")
		}
		if layer.Send(sel("contents")) == 0 {
			t.Fatal("clipped large text did not draw")
		}
		f0 := objc.Send[apple.CGRect](layer, sel("frame"))
		if f0.Size.Width >= float64(size.Width) || f0.Size.Width > 680+apple.TextContentClipMargin+2 {
			t.Fatalf("initial clipped width = %v (full %v)", f0.Size.Width, size.Width)
		}

		// Scroll within the 128pt margin: frame and display stay untouched.
		scroll.sc.at.X = 60
		s.revisit()
		if objc.Send[bool](layer, sel("needsDisplay")) {
			t.Fatal("within-margin scroll dirtied clipped text layer")
		}
		if f1 := objc.Send[apple.CGRect](layer, sel("frame")); f1 != f0 {
			t.Fatalf("within-margin scroll moved frame from %+v to %+v", f0, f1)
		}

		// Scroll past the margin: layer shifts to cover the new visible slice and redraws.
		scroll.sc.at.X = 1000
		s.revisit()
		f2 := objc.Send[apple.CGRect](layer, sel("frame"))
		if f2.Origin.X > 1000 || f2.Origin.X+f2.Size.Width < 1680 {
			t.Fatalf("scrolled clipped frame %+v does not cover [1000, 1680]", f2)
		}
		if !objc.Send[bool](layer, sel("needsDisplay")) {
			t.Fatal("crossing clip margin did not schedule redraw")
		}
		layer.Send(sel("displayIfNeeded"))
		if layer.Send(sel("contents")) == 0 {
			t.Fatal("shifted clipped text did not draw")
		}

		// Scroll offscreen: backing store is discarded.
		scroll.sc.at.Y = size.Height + 200
		s.revisit()
		if layer.Send(sel("contents")) != 0 {
			t.Fatal("offscreen clipped text kept its backing store")
		}

		// Return onscreen at a different horizontal offset: immediately targets new slice.
		scroll.sc.at = driver.Point{X: 2000, Y: 0}
		s.revisit()
		f3 := objc.Send[apple.CGRect](layer, sel("frame"))
		if f3.Origin.X > 2000 || f3.Origin.X+f3.Size.Width < 2680 {
			t.Fatalf("returned clipped frame %+v does not cover [2000, 2680]", f3)
		}
		layer.Send(sel("displayIfNeeded"))
		if layer.Send(sel("contents")) == 0 {
			t.Fatal("returned clipped text did not draw")
		}

		// Enabling zoom on the enclosing scroll view restores the full unclipped frame even at 1x.
		scroll.sc.config.MinZoomScale = 0.5
		scroll.sc.config.MaxZoomScale = 2
		scroll.sc.zoom = 1
		s.revisit()
		if s.content.IsClipped(v) {
			t.Fatal("oversized text under zoomable scroll view remained clipped at 1x")
		}
		f4 := objc.Send[apple.CGRect](layer, sel("frame"))
		if f4.Size.Width < float64(size.Width) || f4.Size.Height < float64(size.Height) {
			t.Fatalf("zoomable scroll frame = %+v, want full %+v", f4, size)
		}
	})
}

func TestOverlayPanelOversizedTextPastOwnerWindowStaysUnclipped(t *testing.T) {
	onMain(func() {
		loadAppKit()
		pool := objc.ID(apple.Class("NSAutoreleasePool")).Send(selNew)
		defer pool.Send(sel("drain"))
		s := &surface{native: objc.ID(classView).Send(selNew), animator: driver.NewAnimator(nil)}
		defer s.native.Send(selRelease)
		s.env.PixelRatio = 2

		root := s.create(driver.KindView, 1)
		overlay := s.create(driver.KindView, 2)
		v := s.create(driver.KindText, 3)
		s.views, s.root = []*view{nil, root, overlay, v}, 1
		defer s.delete(root, false)
		defer s.delete(overlay, false)
		defer s.delete(v, false)

		overlay.up = root
		v.up = overlay
		root.childHost().Send(selAddSubview, overlay.native)
		overlay.childHost().Send(selAddSubview, v.native)
		root.frame.Size = driver.Size{Width: 300, Height: 200}
		overlay.props = &driver.ViewProps{BeyondWindow: true}

		size := attachOversizedText(t, v, 2)
		overlay.frame = driver.Bounds{Origin: driver.Point{X: 250, Y: 0}, Size: size}

		if !v.canDisplay() {
			t.Fatal("BeyondWindow overlay text extending past owner window reported not displayable")
		}
		v.display()
		layer := v.contentLayer
		layer.Send(sel("displayIfNeeded"))
		if s.content.IsClipped(v) {
			t.Fatal("BeyondWindow overlay text entered clippedContent mode")
		}
		if layer.Send(sel("contents")) == 0 {
			t.Fatal("BeyondWindow overlay text did not draw")
		}
		f0 := objc.Send[apple.CGRect](layer, sel("frame"))
		if f0.Size.Width < float64(size.Width) || f0.Size.Height < float64(size.Height) {
			t.Fatalf("BeyondWindow overlay frame = %+v, want full %+v", f0, size)
		}

		// Move the overlay completely outside the owner window: must stay displayed and unclipped.
		overlay.frame.Origin = driver.Point{X: 400, Y: 250}
		s.revisit()
		if !v.canDisplay() {
			t.Fatal("BeyondWindow overlay text outside owner window stopped being displayable")
		}
		if s.content.IsClipped(v) {
			t.Fatal("BeyondWindow overlay text clipped after moving outside owner window")
		}
		if layer.Send(sel("contents")) == 0 {
			t.Fatal("BeyondWindow overlay text backing store was discarded outside owner window")
		}

		// An adopted overlay panel keeps clipping disabled even if BeyondWindow is cleared before close.
		overlay.props = &driver.ViewProps{}
		prevPanels := overlayPanels
		overlayPanels = append(overlayPanels, &overlayPanel{s: s, v: overlay})
		defer func() { overlayPanels = prevPanels }()
		if v.canClipContent() {
			t.Fatal("adopted overlayPanel text allowed owner-window viewport clipping")
		}
	})
}

func TestBoundTransformAnimationUnclipsOversizedText(t *testing.T) {
	onMain(func() {
		loadAppKit()
		pool := objc.ID(apple.Class("NSAutoreleasePool")).Send(selNew)
		defer pool.Send(sel("drain"))
		s := &surface{native: objc.ID(classView).Send(selNew), animator: driver.NewAnimator(nil)}
		defer s.native.Send(selRelease)
		s.env.PixelRatio = 2

		scroll := s.create(driver.KindScroll, 1)
		holder := s.create(driver.KindView, 2)
		v := s.create(driver.KindText, 3)
		clipBox := s.create(driver.KindView, 4)
		slider := s.create(driver.KindView, 5)
		v2 := s.create(driver.KindText, 6)
		s.views, s.root = []*view{nil, scroll, holder, v, clipBox, slider, v2}, 1
		defer s.delete(scroll, false)
		defer s.delete(holder, false)
		defer s.delete(v, false)
		defer s.delete(clipBox, false)
		defer s.delete(slider, false)
		defer s.delete(v2, false)

		holder.up = scroll
		v.up = holder
		scroll.childHost().Send(selAddSubview, holder.native)
		holder.childHost().Send(selAddSubview, v.native)
		scroll.frame.Size = driver.Size{Width: 680, Height: 320}

		size := attachOversizedText(t, v, 2)
		holder.frame.Size = size

		v.display()
		layer := v.contentLayer
		layer.Send(sel("displayIfNeeded"))
		if !s.content.IsClipped(v) {
			t.Fatal("initial untransformed oversized text did not clip")
		}

		// Bind TranslateX starting at 0: applyAnimated alone (without revisit) must unclip the subtree.
		s.animator.Apply([]driver.AnimationOp{
			{Kind: driver.AnimCreateValue, Node: 10, Value: 0},
			{Kind: driver.AnimBind, View: holder.id, Prop: driver.PropTranslateX, Node: 10},
		})
		apple.WithoutAnimation(s.applyAnimated)
		if holder.transformed {
			t.Fatal("zero-valued TranslateX binding unexpectedly set transformed")
		}
		if s.content.IsClipped(v) {
			t.Fatal("oversized text stayed clipped after ancestor bound TranslateX at 0")
		}
		f1 := objc.Send[apple.CGRect](layer, sel("frame"))
		if f1.Size.Width < float64(size.Width) || f1.Size.Height < float64(size.Height) {
			t.Fatalf("unclipped frame after binding TranslateX(0) = %+v, want full %+v", f1, size)
		}
		if !objc.Send[bool](layer, sel("needsDisplay")) {
			t.Fatal("unclipping on TranslateX binding did not schedule redraw")
		}
		layer.Send(sel("displayIfNeeded"))
		if layer.Send(sel("contents")) == 0 {
			t.Fatal("unclipped text did not draw after TranslateX binding")
		}

		// Unbinding while still untransformed allows clipping again; re-binding with a non-zero
		// transform value unclips immediately via applyAnimated without revisit.
		s.animator.Apply([]driver.AnimationOp{
			{Kind: driver.AnimBind, View: holder.id, Prop: driver.PropTranslateX, Node: 0},
		})
		apple.WithoutAnimation(s.applyAnimated)
		s.revisit()
		if !s.content.IsClipped(v) {
			t.Fatal("unbound untransformed oversized text did not re-clip on revisit")
		}
		layer.Send(sel("displayIfNeeded"))

		s.animator.Apply([]driver.AnimationOp{
			{Kind: driver.AnimSet, Node: 10, Value: -600},
			{Kind: driver.AnimBind, View: holder.id, Prop: driver.PropTranslateX, Node: 10},
		})
		apple.WithoutAnimation(s.applyAnimated)
		if !holder.transformed || s.content.IsClipped(v) {
			t.Fatalf("after TranslateX(-600): transformed=%v clipped=%v, want true/false", holder.transformed, s.content.IsClipped(v))
		}
		f2 := objc.Send[apple.CGRect](layer, sel("frame"))
		if f2.Size.Width < float64(size.Width) || f2.Size.Height < float64(size.Height) {
			t.Fatalf("unclipped frame after TranslateX(-600) = %+v, want full %+v", f2, size)
		}
		layer.Send(sel("displayIfNeeded"))
		if layer.Send(sel("contents")) == 0 {
			t.Fatal("unclipped text did not draw after TranslateX(-600)")
		}

		// Oversized text deferred to surface.stale because a clipping ancestor hid its unshifted frame
		// must wake and render unclipped as soon as a bound TranslateX starts on an ancestor.
		clipBox.up = scroll
		slider.up = clipBox
		v2.up = slider
		scroll.childHost().Send(selAddSubview, clipBox.native)
		clipBox.childHost().Send(selAddSubview, slider.native)
		slider.childHost().Send(selAddSubview, v2.native)
		clipBox.style = &driver.ViewStyle{Clip: true}
		clipBox.frame = driver.Bounds{Size: driver.Size{Width: 200, Height: 200}}
		size2 := attachOversizedText(t, v2, 2)
		slider.frame = driver.Bounds{Origin: driver.Point{X: 300, Y: 0}, Size: size2}

		v2.redraw()
		if !s.content.IsStale(v2) || v2.contentLayer != 0 {
			t.Fatalf("clip-hidden oversized text: stale=%v contentLayer=%v, want true/0", s.content.IsStale(v2), v2.contentLayer)
		}
		s.animator.Apply([]driver.AnimationOp{
			{Kind: driver.AnimCreateValue, Node: 11, Value: -300},
			{Kind: driver.AnimBind, View: slider.id, Prop: driver.PropTranslateX, Node: 11},
		})
		apple.WithoutAnimation(s.applyAnimated)
		if s.content.IsStale(v2) || v2.contentLayer == 0 || s.content.IsClipped(v2) {
			t.Fatalf("stale oversized text after TranslateX(-300): stale=%v layer=%v clipped=%v", s.content.IsStale(v2), v2.contentLayer, s.content.IsClipped(v2))
		}
		v2.contentLayer.Send(sel("displayIfNeeded"))
		if v2.contentLayer.Send(sel("contents")) == 0 {
			t.Fatal("woken oversized text did not draw")
		}
	})
}
