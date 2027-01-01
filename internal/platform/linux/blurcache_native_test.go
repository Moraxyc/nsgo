//go:build linux && !android

package linux

import (
	"fmt"
	"image"
	"sync/atomic"
	"testing"
	"time"

	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/internal/driver"
)

// TestBlurredViewTransformDoesNotReblur verifies that moving, scaling,
// rotating, or fading a blurred view reuses its cached GdkTexture without
// invoking gtk_snapshot_push_blur again, while content, filter, size, display
// scale, and child changes cleanly invalidate and re-blur it.
func TestBlurredViewTransformDoesNotReblur(t *testing.T) {
	if testing.Short() {
		t.Skip("opens a window")
	}
	var blurCalls atomic.Int32
	var post func(func())
	var stepSig *core.Signal[int]
	var bgSig *core.Signal[core.Color]
	var blurSig *core.Signal[core.Points]
	var sizeSig *core.Signal[core.Points]
	var childColorSig *core.Signal[core.Color]
	var opacitySig *core.Signal[float32]
	var transformSig *core.Signal[core.Transform]
	var txVal *core.AnimatedValue
	var scaleVal *core.AnimatedValue

	title := "nsgo-blur-cache"
	app := func(cx *core.Scope) core.Node {
		post = cx.Post
		stepSig = core.NewSignal(cx, 0)
		bgSig = core.NewSignal(cx, core.RGB(0xff5fa2))
		blurSig = core.NewSignal(cx, core.Points(16))
		sizeSig = core.NewSignal(cx, core.Points(120))
		childColorSig = core.NewSignal(cx, core.RGB(0x0088ff))
		opacitySig = core.NewSignal(cx, float32(1))
		transformSig = core.NewSignal(cx, core.Transform{})
		txVal = core.NewAnimatedValue(cx, 0)
		scaleVal = core.NewAnimatedValue(cx, 1)
		cx.Effect(func() {
			cx.SetTitle(fmt.Sprintf("%s|%d", title, stepSig.Get()))
		})
		return core.View{
			Style: core.Style{Width: core.Pt(360), Height: core.Pt(260), Background: core.RGB(0xfff8f3)},
			Children: []core.Node{
				core.View{
					TestID: "blurred-blob",
					StyleFunc: func() core.Style {
						sz := sizeSig.Get()
						return core.Style{
							Width: core.Pt(sz), Height: core.Pt(sz),
							CornerRadius: sz / 2,
							Position:     core.Absolute, Left: core.Pt(40), Top: core.Pt(40),
							Background: bgSig.Get(),
							Opacity:    core.Alpha(opacitySig.Get()),
							Transform:  transformSig.Get(),
							BlendMode:  core.BlendMultiply,
							Filters:    []core.Filter{core.Blur(blurSig.Get())},
							Animated: &core.AnimatedStyle{
								TranslateX: txVal,
								Scale:      scaleVal,
							},
						}
					},
					Children: []core.Node{
						core.View{
							TestID: "inner-dot",
							StyleFunc: func() core.Style {
								return core.Style{
									Width: core.Pt(24), Height: core.Pt(24),
									Background: childColorSig.Get(),
								}
							},
						},
					},
				},
			},
		}
	}

	w := startTestWindow(t, app, Options{Title: title, Width: 360, Height: 260})
	waitForTitle(t, w, title+"|0")

	// Wrap gtkSnapshotPushBlur on the GTK main loop to count live blur pushes.
	var prevPushBlur func(uintptr, float64)
	w.onLoop(t, func() {
		prevPushBlur = gtkSnapshotPushBlur
		gtkSnapshotPushBlur = func(snap uintptr, radius float64) {
			blurCalls.Add(1)
			prevPushBlur(snap, radius)
		}
	})
	t.Cleanup(func() {
		w.onLoop(t, func() {
			if prevPushBlur != nil {
				gtkSnapshotPushBlur = prevPushBlur
			}
		})
	})

	findBlob := func() *view {
		for _, v := range w.views {
			if v != nil && v.viewProps().TestID == "blurred-blob" {
				return v
			}
		}
		return nil
	}

	// Clear any texture populated before our hook and wait for one fresh blur render.
	w.onLoop(t, func() {
		v := findBlob()
		if v == nil {
			t.Fatal("blurred-blob view not found")
		}
		w.clearBlurCache()
		gtkWidgetQueueDraw(v.widget)
	})
	waitBlurCached := func(label string, minCalls int32) {
		t.Helper()
		deadline := time.Now().Add(3 * time.Second)
		for time.Now().Before(deadline) {
			if _, err := captureWindowPixels(t, w); err == nil {
				var ready bool
				w.onLoop(t, func() {
					v := findBlob()
					c := w.blurEntries[v]
					ready = c != nil && c.tex != 0 && !c.dirty
				})
				if ready && blurCalls.Load() >= minCalls {
					return
				}
			}
			time.Sleep(20 * time.Millisecond)
		}
		t.Fatalf("%s: timed out waiting for blur cache render (calls=%d, want >=%d)", label, blurCalls.Load(), minCalls)
	}
	waitBlurCached("initial paint", 1)
	var initialTex uintptr
	w.onLoop(t, func() {
		v := findBlob()
		if v == nil || w.blurEntries[v] == nil || w.blurEntries[v].tex == 0 {
			t.Fatal("expected cached blur texture after initial paint")
		}
		initialTex = w.blurEntries[v].tex
	})
	afterInit := blurCalls.Load()

	// 1. Animated transform-only updates (TranslateX + Scale) must reuse the
	//    cached texture with zero additional gtk_snapshot_push_blur calls.
	for i := 1; i <= 5; i++ {
		tx := driver.Points(i * 15)
		sc := float32(1.0 + float64(i)*0.06)
		w.onLoop(t, func() {
			v := findBlob()
			vals := driver.AnimatedValues{
				Set:        1<<driver.PropTranslateX | 1<<driver.PropScale,
				TranslateX: tx,
				Scale:      sc,
			}
			var prev driver.AnimatedValues
			if v.animated != nil {
				prev = *v.animated
			}
			v.animated = &vals
			inv := classifyAnimatedInvalidation(prev, vals, v.viewStyle().BackfaceHidden)
			if inv != invalidateReposition {
				t.Fatalf("transform-only animated update classified as %v, want invalidateReposition", inv)
			}
			w.invalidate(v, inv)
		})
		if _, err := captureWindowPixels(t, w); err != nil {
			t.Fatalf("capture after animated transform step %d: %v", i, err)
		}
	}
	if got := blurCalls.Load(); got != afterInit {
		t.Fatalf("animated transform-only moves re-blurred %d times (total %d, initial %d)", got-afterInit, got, afterInit)
	}

	// 2. Committed Style.Transform updates (translate, scale, rotate) must also
	//    reuse the cached texture without re-blurring.
	post(func() {
		transformSig.Set(core.Transform{TranslateX: 25, TranslateY: 12, Scale: 1.2, Rotate: 30})
		stepSig.Set(1)
	})
	waitForTitle(t, w, title+"|1")
	if _, err := captureWindowPixels(t, w); err != nil {
		t.Fatalf("capture after Style.Transform change: %v", err)
	}
	if got := blurCalls.Load(); got != afterInit {
		t.Fatalf("Style.Transform change re-blurred %d times", got-afterInit)
	}
	w.onLoop(t, func() {
		v := findBlob()
		if w.blurEntries[v] == nil || w.blurEntries[v].tex != initialTex {
			t.Fatal("transform-only moves replaced the cached blur texture")
		}
	})

	// 3. Opacity-only change sits outside pushFilters and must also reuse the cache.
	post(func() {
		opacitySig.Set(0.6)
		stepSig.Set(2)
	})
	waitForTitle(t, w, title+"|2")
	if _, err := captureWindowPixels(t, w); err != nil {
		t.Fatalf("capture after opacity change: %v", err)
	}
	if got := blurCalls.Load(); got != afterInit {
		t.Fatalf("opacity-only change re-blurred %d times", got-afterInit)
	}

	// 4. Content change (background color) must invalidate and re-blur once.
	beforeContent := blurCalls.Load()
	post(func() {
		bgSig.Set(core.RGB(0x38d9ff))
		stepSig.Set(3)
	})
	waitForTitle(t, w, title+"|3")
	waitBlurCached("content change", beforeContent+1)

	// 5. Filter change (blur radius) must invalidate and re-blur.
	beforeFilter := blurCalls.Load()
	post(func() {
		blurSig.Set(8)
		stepSig.Set(4)
	})
	waitForTitle(t, w, title+"|4")
	waitBlurCached("filter change", beforeFilter+1)

	// 6. Size change must invalidate and re-blur.
	beforeSize := blurCalls.Load()
	post(func() {
		sizeSig.Set(150)
		stepSig.Set(5)
	})
	waitForTitle(t, w, title+"|5")
	waitBlurCached("size change", beforeSize+1)

	// 7. Child content change inside the blurred view must invalidate and re-blur.
	beforeChild := blurCalls.Load()
	post(func() {
		childColorSig.Set(core.RGB(0x00cc44))
		stepSig.Set(6)
	})
	waitForTitle(t, w, title+"|6")
	waitBlurCached("child change", beforeChild+1)

	// 8. Display scale change must invalidate and re-blur at the new scale.
	beforeScale := blurCalls.Load()
	w.onLoop(t, func() {
		w.env.PixelRatio = 2
		w.invalidateBlurCacheForScale()
	})
	waitBlurCached("scale change", beforeScale+1)
	w.onLoop(t, func() {
		v := findBlob()
		if w.blurEntries[v] == nil || w.blurEntries[v].scale != 2 {
			t.Fatalf("expected blur cache scale 2 after PixelRatio change, got %+v", w.blurEntries[v])
		}
	})
}

// TestBlurredViewCacheMatchesDirectBlurPixels checks that rendering a blurred,
// blended, scaled, and rotated gradient view through the blur texture cache
// matches direct GskBlurNode output.
func TestBlurredViewCacheMatchesDirectBlurPixels(t *testing.T) {
	if testing.Short() {
		t.Skip("opens a window")
	}
	title := "nsgo-blur-pixels"
	app := func(cx *core.Scope) core.Node {
		cx.SetTitle(title + "|ready")
		g := core.Gradient{
			Kind: core.GradientRadial, Circle: true,
			Stops: []core.ColorStop{
				{Color: core.RGBA(0xff5fa2, 0.9), At: core.Pct(0)},
				{Color: core.RGBA(0xff5fa2, 0.5), At: core.Pct(40)},
				{Color: core.RGBA(0xff5fa2, 0), At: core.Pct(70)},
			},
		}
		return core.View{
			Style: core.Style{Width: core.Pt(260), Height: core.Pt(200), Overflow: core.Hidden, Background: core.RGB(0xfff8f3)},
			Children: []core.Node{
				core.View{
					TestID: "blob",
					Style: core.Style{
						Width: core.Pt(140), Height: core.Pt(140),
						CornerRadius: 70,
						Position:     core.Absolute, Left: core.Pt(40), Top: core.Pt(20),
						Gradients: []core.Gradient{g},
						BlendMode: core.BlendMultiply,
						Filters:   []core.Filter{core.Blur(20)},
						Transform: core.Transform{TranslateX: 18, TranslateY: 10, Scale: 1.25, Rotate: 25},
					},
				},
			},
		}
	}

	w := startTestWindow(t, app, Options{Title: title, Width: 260, Height: 200})
	waitForTitle(t, w, title+"|ready")

	waitPixels(t, w, "cached blurred gradient painted", func(p pixels) bool {
		c := p.at(120, 100)
		return c[0] != 0xf3 || c[1] != 0xf8 || c[2] != 0xff
	})
	cachedImg, err := captureWindowPixels(t, w)
	if err != nil {
		t.Fatalf("capture cached: %v", err)
	}

	// Render the exact same view with direct GskBlurNode.
	w.onLoop(t, func() {
		disableBlurCacheForTest = true
		w.clearBlurCache()
		for _, v := range w.views {
			if v != nil && v.widget != 0 {
				gtkWidgetQueueDraw(v.widget)
			}
		}
	})
	t.Cleanup(func() {
		w.onLoop(t, func() { disableBlurCacheForTest = false })
	})
	time.Sleep(80 * time.Millisecond)
	directImg, err := captureWindowPixels(t, w)
	if err != nil {
		t.Fatalf("capture direct: %v", err)
	}

	if cachedImg.Bounds() != directImg.Bounds() {
		t.Fatalf("bounds mismatch: cached=%v direct=%v", cachedImg.Bounds(), directImg.Bounds())
	}
	var maxDiff int
	var sumDiff int64
	for i := range cachedImg.Pix {
		d := int(cachedImg.Pix[i]) - int(directImg.Pix[i])
		if d < 0 {
			d = -d
		}
		if d > maxDiff {
			maxDiff = d
		}
		sumDiff += int64(d)
	}
	meanDiff := float64(sumDiff) / float64(len(cachedImg.Pix))
	t.Logf("cached vs direct blur+blend+scale+rotate: maxDiff=%d meanDiff=%.3f", maxDiff, meanDiff)
	// Blurring before scaling 1.25x vs scaling then blurring shifts smooth
	// gradients slightly; keep mean difference tight and max bounded.
	if meanDiff > 3.0 || maxDiff > 16 {
		t.Fatalf("cached blur diverged from direct GskBlurNode: maxDiff=%d meanDiff=%.3f", maxDiff, meanDiff)
	}
}

// TestBlurredViewCacheFreedOnDeleteAndTrimMemory verifies that removing blur,
// trimming memory, or deleting a blurred view releases its cached texture.
func TestBlurredViewCacheFreedOnDeleteAndTrimMemory(t *testing.T) {
	if testing.Short() {
		t.Skip("opens a window")
	}
	var post func(func())
	var showSig *core.Signal[bool]
	var blurOnSig *core.Signal[bool]
	var stepSig *core.Signal[int]
	title := "nsgo-blur-free"
	app := func(cx *core.Scope) core.Node {
		post = cx.Post
		showSig = core.NewSignal(cx, true)
		blurOnSig = core.NewSignal(cx, true)
		stepSig = core.NewSignal(cx, 0)
		cx.Effect(func() {
			cx.SetTitle(fmt.Sprintf("%s|%d", title, stepSig.Get()))
		})
		return core.View{
			Style: core.Style{Width: core.Pt(200), Height: core.Pt(200), Background: core.RGB(0xffffff)},
			Children: []core.Node{
				core.Dynamic(func(*core.Scope) core.Node {
					if !showSig.Get() {
						return nil
					}
					st := core.Style{Width: core.Pt(100), Height: core.Pt(100), Background: core.RGB(0xff0088)}
					if blurOnSig.Get() {
						st.Filters = []core.Filter{core.Blur(12)}
					}
					return core.View{TestID: "temp-blur", Style: st}
				}),
			},
		}
	}

	w := startTestWindow(t, app, Options{Title: title, Width: 200, Height: 200})
	waitForTitle(t, w, title+"|0")
	waitPixels(t, w, "blurred box visible", func(p pixels) bool {
		c := p.at(50, 50)
		return c[0] < 240 || c[1] < 240 || c[2] < 240
	})
	w.onLoop(t, func() {
		if w.blurCache.len() != 1 || w.blurCache.bytes <= 0 {
			t.Fatalf("expected 1 cached blur entry, got len=%d bytes=%d", w.blurCache.len(), w.blurCache.bytes)
		}
		// ItemTrimMemory must clear the cache.
		w.clearBlurCache()
		if w.blurCache.len() != 0 || w.blurCache.bytes != 0 {
			t.Fatalf("after clearBlurCache: len=%d bytes=%d", w.blurCache.len(), w.blurCache.bytes)
		}
		for _, v := range w.views {
			if v != nil && v.viewProps().TestID == "temp-blur" {
				gtkWidgetQueueDraw(v.widget)
			}
		}
	})
	if _, err := captureWindowPixels(t, w); err != nil {
		t.Fatalf("capture after repopulate: %v", err)
	}
	w.onLoop(t, func() {
		if w.blurCache.len() != 1 {
			t.Fatalf("expected repopulated blur cache len=1, got %d", w.blurCache.len())
		}
	})

	// Removing the blur filter must release the texture.
	post(func() {
		blurOnSig.Set(false)
		stepSig.Set(1)
	})
	waitForTitle(t, w, title+"|1")
	if _, err := captureWindowPixels(t, w); err != nil {
		t.Fatalf("capture after removing blur: %v", err)
	}
	w.onLoop(t, func() {
		if w.blurCache.len() != 0 || w.blurCache.bytes != 0 {
			t.Fatalf("after removing blur filter: len=%d bytes=%d", w.blurCache.len(), w.blurCache.bytes)
		}
	})

	// Re-enabling blur and then deleting the view must release the texture.
	post(func() {
		blurOnSig.Set(true)
		stepSig.Set(2)
	})
	waitForTitle(t, w, title+"|2")
	if _, err := captureWindowPixels(t, w); err != nil {
		t.Fatalf("capture after re-enabling blur: %v", err)
	}
	w.onLoop(t, func() {
		if w.blurCache.len() != 1 {
			t.Fatalf("expected blur cache len=1 after re-enable, got %d", w.blurCache.len())
		}
	})
	post(func() {
		showSig.Set(false)
		stepSig.Set(3)
	})
	waitForTitle(t, w, title+"|3")
	w.onLoop(t, func() {
		if w.blurCache.len() != 0 || w.blurCache.bytes != 0 {
			t.Fatalf("after deleting blurred view: len=%d bytes=%d", w.blurCache.len(), w.blurCache.bytes)
		}
	})
}

func captureWindowPixels(t *testing.T, w *window) (*image.RGBA, error) {
	t.Helper()
	deadline := time.Now().Add(2 * time.Second)
	var lastErr error
	for time.Now().Before(deadline) {
		var img *image.RGBA
		w.onLoop(t, func() {
			img, lastErr = w.capturePixels(0)
		})
		if lastErr == nil && img != nil {
			return img, nil
		}
		time.Sleep(20 * time.Millisecond)
	}
	return nil, lastErr
}
