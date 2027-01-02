//go:build linux && !android

package linux

import (
	"fmt"
	"image"
	"image/color"
	"math"
	"os"
	"path/filepath"
	"testing"

	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/internal/driver"
	alphaclips "github.com/nsgo-dev/nsgo/internal/platform/videoalpha/clips"
)

// rightHalf is a picture of w by h pixels whose right half alone is opaque.
func rightHalf(w, h int) *image.RGBA {
	m := image.NewRGBA(image.Rect(0, 0, w, h))
	for y := range h {
		for x := w / 2; x < w; x++ {
			m.SetRGBA(x, y, color.RGBA{R: 255, A: 255})
		}
	}
	return m
}

// TestPaintedWindowPictureAlpha shows pictures that take the pointer by their alpha in a painted window: the input region and the hit test leave out their transparent pixels and the space around a fitted picture.
func TestPaintedWindowPictureAlpha(t *testing.T) {
	if testing.Short() {
		t.Skip("opens a window")
	}
	clip := filepath.Join(t.TempDir(), "alpha.webm")
	if err := os.WriteFile(clip, alphaclips.VP9Alpha, 0o600); err != nil {
		t.Fatal(err)
	}
	withVideo := gstFeature("vp9alphadecodebin")
	failed := make(chan error, 1)
	w := startTestWindow(t, func(cx *core.Scope) core.Node {
		cx.Effect(func() { cx.SetTitle("alpha|ready"); cx.SetWindowPointerEvents(core.WindowPointerPainted) })
		picture := func(id string, left driver.Points) core.Image {
			return core.Image{TestID: id, Source: core.ImageSource{Pixels: rightHalf(40, 20)}, ResizeMode: core.Contain,
				HitTestAlpha: 0.5, Style: abs(left, 0, 100, 100, 0), OnPress: func(core.PressEvent) {}}
		}
		turned := picture("turned", 100)
		turned.Style.Transform = core.Transform{Rotate: 90}
		filled := picture("filled", 200)
		filled.Style.Background = core.RGB(0x336699)
		whole := picture("whole", 300)
		whole.HitTestAlpha = 0
		children := []core.Node{picture("image", 0), turned, filled, whole}
		if withVideo {
			children = append(children, core.Video{TestID: "video", Source: clip, Muted: true, Paused: true, HitTestAlpha: 0.5, ResizeMode: core.Contain,
				Style: abs(0, 100, 200, 100, 0), OnError: func(err error) {
					select {
					case failed <- err:
					default:
					}
				}})
		}
		return core.View{Style: core.Style{Width: core.Pct(100), Height: core.Pct(100)}, Children: children}
	}, Options{Title: "alpha|start", Width: 400, Height: 300, NoShadow: true})
	waitForTitle(t, w, "alpha|ready")
	named := func(id string) *view {
		for _, v := range w.views {
			if v != nil && v.viewProps().TestID == id {
				return v
			}
		}
		return nil
	}
	var detail string
	pointerWait(t, "the pictures to show", func() bool {
		select {
		case err := <-failed:
			skipWithoutPlayer(t, err)
			t.Fatal(err)
		default:
		}
		var ready bool
		w.onLoop(t, func() {
			ready = gtkWidgetGetMapped(w.surface) != 0 && w.input.mode == driver.WindowPointerPainted && w.input.set && !w.input.stale && named("image") != nil && named("image").source.pic != nil
			if withVideo {
				v := named("video")
				shown := v != nil && v.video != nil && v.video.firstFrameReady
				detail = fmt.Sprintf("mode %v, pictures %v, video %v", w.input.mode, ready, shown)
				ready = ready && shown
			}
		})
		return ready
	}, func() string { return detail })
	type check struct {
		name string
		at   driver.Point
		want bool
	}
	checks := []check{
		{"image, transparent half", driver.Point{X: 25, Y: 50}, false},
		{"image, opaque half", driver.Point{X: 75, Y: 50}, true},
		{"image, above the picture", driver.Point{X: 75, Y: 10}, false},
		// A quarter turn puts the picture's right half at the bottom.
		{"turned image, transparent half", driver.Point{X: 150, Y: 25}, false},
		{"turned image, opaque half", driver.Point{X: 150, Y: 75}, true},
		{"turned image, beside the picture", driver.Point{X: 110, Y: 75}, false},
		{"image on a background", driver.Point{X: 225, Y: 50}, true},
		{"image that does not ask", driver.Point{X: 325, Y: 50}, true},
	}
	if withVideo {
		// The square clip is fitted in the middle of its view.
		checks = append(checks,
			check{"video, opaque middle", driver.Point{X: 100, Y: 150}, true},
			check{"video, transparent corner", driver.Point{X: 53, Y: 103}, false},
			check{"video, beside the picture", driver.Point{X: 20, Y: 150}, false})
	}
	w.onLoop(t, func() {
		var sx, sy float64
		gtkNativeGetSurfaceTransform(w.win, &sx, &sy)
		var origin graphenePoint
		gtkWidgetComputePoint(w.surface, w.win, &graphenePoint{}, &origin)
		rects := w.paintedRects()
		for _, c := range checks {
			x, y := int32(float64(c.at.X)+float64(origin.x)+sx), int32(float64(c.at.Y)+float64(origin.y)+sy)
			in := false
			for _, r := range rects {
				in = in || x >= r.x && x < r.x+r.width && y >= r.y && y < r.y+r.height
			}
			if in != c.want {
				t.Errorf("%s: in the input region %v, want %v (%v)", c.name, in, c.want, rects)
			}
			self := false
			for _, id := range []string{"image", "turned", "filled", "whole", "video"} {
				if v := named(id); v != nil {
					_, s, _ := v.PointerReach(c.at)
					self = self || s
				}
			}
			if self != c.want {
				t.Errorf("%s: hit %v, want %v", c.name, self, c.want)
			}
		}
		if withVideo {
			if px := named("video").video.player; px != nil && px.alphaPixels(named("video").video.contents).pix == nil {
				t.Error("the clip's frame gave no alpha")
			}
		}
		// Elsewhere the whole view takes the pointer.
		w.input.mode = driver.WindowPointerAuto
		if _, self, _ := named("image").PointerReach(driver.Point{X: 25, Y: 50}); !self {
			t.Error("an ordinary window tests a picture's alpha")
		}
	})
}

func TestRegionRects(t *testing.T) {
	area := cairoRectInt{10, 20, 64, 64}
	points := func(hit func(x, y float64) bool) func(x, y, step float64, hits []bool) {
		return func(x, y, step float64, hits []bool) {
			for i := range hits {
				hits[i] = hit(x+float64(i)*step, y)
			}
		}
	}
	half, _ := regionRects(area, 1, 8, points(func(x, _ float64) bool { return x > 32 }), nil)
	if want := (cairoRectInt{42, 20, 32, 64}); len(half) != 1 || half[0] != want {
		t.Errorf("a half gives %v; want %v", half, want)
	}
	// Dots on a grid of 8, which the centers of cells of 8 all miss.
	dots, _ := regionRects(area, 1, 8, points(func(x, y float64) bool { return int(x)%8 == 1 && int(y)%8 == 1 }), nil)
	if len(dots) != 1 || dots[0] != area {
		t.Errorf("a field of dots gives %v, want all of %v", dots, area)
	}
	// Only a corner is noisy: the rest stays out.
	corner, _ := regionRects(area, 1, 8, points(func(x, y float64) bool { return x < 16 && y < 16 && (int(x)+int(y))%2 == 0 }), nil)
	if want := (cairoRectInt{10, 20, 16, 16}); len(corner) != 1 || corner[0] != want {
		t.Errorf("a noisy corner gives %v, want %v", corner, want)
	}
	v := &view{style: &driver.ViewStyle{Opacity: 1}, frame: driver.Bounds{Size: driver.Size{Width: 200, Height: 200}}}
	px := image.NewRGBA(image.Rect(0, 0, 200, 200))
	for i := 0; i < len(px.Pix); i += 8 {
		px.Pix[i+3] = 255
	}
	a := pictureAlpha{width: 200, height: 200, pix: px.Pix, at: 3, step: 4, row: 800, fit: v.frame, min: 128}
	if n := len(v.alphaRects(&a, cairoRectInt{0, 0, 200, 200}, 0, 0)); n > maxAlphaRects {
		t.Errorf("a noisy picture gives %d rectangles, want at most %d", n, maxAlphaRects)
	}
}

// BenchmarkAlphaRects samples a 1920 by 1080 frame, an opaque ellipse or a field of dots that needs coarser cells: what each new frame of a playing video costs the GTK thread, and what a frame of the window without one does.
func BenchmarkAlphaRects(b *testing.B) {
	const w, h = 1920, 1080
	for _, picture := range []struct {
		name string
		hit  func(x, y float64) bool
	}{
		{"ellipse", func(x, y float64) bool { return math.Hypot((x-w/2)/(w/2), (y-h/2)/(h/2)) < 1 }},
		{"dots", func(x, y float64) bool { return math.Hypot(math.Mod(x, 24)-12, math.Mod(y, 24)-12) < 7 }},
	} {
		px := image.NewRGBA(image.Rect(0, 0, w, h))
		for y := range h {
			for x := range w {
				if picture.hit(float64(x), float64(y)) {
					px.Pix[px.PixOffset(x, y)+3] = 255
				}
			}
		}
		b.Run(picture.name, func(b *testing.B) { benchmarkAlphaRects(b, px) })
	}
}

func benchmarkAlphaRects(b *testing.B, px *image.RGBA) {
	w, h := px.Rect.Dx(), px.Rect.Dy()
	for _, size := range []struct {
		name string
		w, h driver.Points
	}{{"320x180", 320, 180}, {"640x360", 640, 360}, {"1920x1080", 1920, 1080}} {
		v := &view{style: &driver.ViewStyle{Opacity: 1}, frame: driver.Bounds{Size: driver.Size{Width: size.w, Height: size.h}}}
		a := pictureAlpha{width: w, height: h, pix: px.Pix, at: 3, step: 4, row: 4 * w, fit: v.frame, min: 128}
		area := cairoRectInt{0, 0, int32(size.w), int32(size.h)}
		b.Run(size.name+"/new-frame", func(b *testing.B) {
			b.ReportAllocs()
			for b.Loop() {
				a.contents++
				v.alphaRects(&a, area, 0, 0)
			}
		})
		b.Run(size.name+"/same-frame", func(b *testing.B) {
			b.ReportAllocs()
			for b.Loop() {
				v.alphaRects(&a, area, 0, 0)
			}
		})
		b.Run(size.name+"/hit", func(b *testing.B) {
			for b.Loop() {
				a.hit(driver.Point{X: size.w / 2, Y: size.h / 2})
			}
		})
	}
}
