package capture_test

import (
	"image"
	"testing"

	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/icons/lucide"
	"github.com/nsgo-dev/nsgo/nsgotest"
)

// TestSVGIconsRenderAcrossTargets verifies that core.Icon (Lucide),
// core.SVGView (multi-color flag), and Drawing.DrawSVGIn (mixed currentColor +
// fixed fill) render the expected colors and geometry on every target,
// including browser-native SVG rendering on web.
func TestSVGIconsRenderAcrossTargets(t *testing.T) {
	if nsgotest.Target() == "" {
		t.Skip("run with nsgo test -target")
	}
	flag := core.MustParseSVG([]byte(`<svg viewBox="0 0 30 20">
		<rect x="0" y="0" width="10" height="20" fill="#0055a4"/>
		<rect x="10" y="0" width="10" height="20" fill="#ffffff"/>
		<rect x="20" y="0" width="10" height="20" fill="#ef4135"/>
	</svg>`))
	badge := core.MustParseSVG([]byte(`<svg viewBox="0 0 24 24">
		<rect x="0" y="0" width="12" height="24" fill="currentColor"/>
		<rect x="12" y="0" width="12" height="24" fill="#2244cc"/>
	</svg>`))

	const width, height = 240, 120
	var scope *core.Scope
	var ratio float64
	app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
		scope = cx
		ratio = float64(cx.Env().PixelRatio())
		return core.View{
			Style: core.Style{
				Width:      core.Pt(width),
				Height:     core.Pt(height),
				Background: core.RGB(0xf8fafc),
				Direction:  core.Row,
				AlignItems: core.AlignCenter,
				Padding:    core.All(16),
				Gap:        16,
			},
			Children: []core.Node{
				core.Icon{
					TestID: "lucide",
					SVG:    lucide.Search(),
					Style:  core.Style{Width: core.Pt(48), Height: core.Pt(48), Color: core.RGB(0x10b981)},
				},
				core.SVGView{
					TestID: "flag",
					SVG:    flag,
					Style:  core.Style{Width: core.Pt(60), Height: core.Pt(40)},
				},
				core.Canvas{
					TestID: "canvas",
					Style:  core.Style{Width: core.Pt(48), Height: core.Pt(48)},
					Draw: func(d *core.Drawing, size core.Size) {
						d.SetFillColor(core.RGB(0xf97316)).DrawSVGIn(badge, 0, 0, float32(size.Width), float32(size.Height))
					},
				},
			},
		}
	}, nsgotest.Size(width, height))

	app.Settle()
	img := app.Capture()
	// A phone's capture is its whole screen, larger than the size asked for, so the pixels are found by the density.
	sample := func(x, y core.Points) (r, g, b uint8) {
		p := image.Pt(img.Bounds().Min.X+int(float64(x)*ratio+0.5), img.Bounds().Min.Y+int(float64(y)*ratio+0.5))
		cr, cg, cb, _ := img.At(p.X, p.Y).RGBA()
		return uint8(cr >> 8), uint8(cg >> 8), uint8(cb >> 8)
	}
	near := func(name string, x, y core.Points, wr, wg, wb uint8, tol int) {
		t.Helper()
		r, g, b := sample(x, y)
		abs := func(a, b uint8) int {
			if a > b {
				return int(a - b)
			}
			return int(b - a)
		}
		if abs(r, wr) > tol || abs(g, wg) > tol || abs(b, wb) > tol {
			t.Errorf("%s at (%g,%g) = (%d,%d,%d), want ~(%d,%d,%d)", name, x, y, r, g, b, wr, wg, wb)
		}
	}

	// Lucide Search icon: circle cx=11 cy=11 r=8 stroke-width=2 in 24x24 -> 48x48 (2pt per unit).
	// Top of circle ring is at (11, 3) -> (22, 6) inside the icon; center (22, 22) is background.
	lb := app.Find("id:lucide").Bounds()
	near("lucide stroke top", lb.Origin.X+22, lb.Origin.Y+6, 0x10, 0xb9, 0x81, 20)
	near("lucide hollow center", lb.Origin.X+22, lb.Origin.Y+22, 0xf8, 0xfa, 0xfc, 12)

	// Multi-color flag SVGView: blue, white, red vertical stripes.
	fb := app.Find("id:flag").Bounds()
	near("flag blue", fb.Origin.X+10, fb.Origin.Y+20, 0x00, 0x55, 0xa4, 12)
	near("flag white", fb.Origin.X+30, fb.Origin.Y+20, 0xff, 0xff, 0xff, 12)
	near("flag red", fb.Origin.X+50, fb.Origin.Y+20, 0xef, 0x41, 0x35, 12)

	// Canvas DrawSVGIn: left half orange (currentColor from SetFillColor), right half blue.
	cb := app.Find("id:canvas").Bounds()
	near("canvas currentColor half", cb.Origin.X+12, cb.Origin.Y+24, 0xf9, 0x73, 0x16, 12)
	near("canvas fixed half", cb.Origin.X+36, cb.Origin.Y+24, 0x22, 0x44, 0xcc, 12)

	if nsgotest.Target() == "android" {
		return // It renders no drawings off the screen.
	}
	// Also verify Scope.RenderDrawing with DrawSVGIn works end-to-end.
	done := make(chan image.Image, 1)
	var renderErr error
	app.Post(func() {
		d := core.NewDrawing(nil)
		d.SetFillColor(core.RGB(0xf97316)).DrawSVGIn(badge, 0, 0, 48, 48)
		scope.RenderDrawing(d, core.Size{Width: 48, Height: 48}, 1, func(out image.Image, err error) {
			renderErr = err
			done <- out
		})
	})
	app.Settle()
	rendered := <-done
	if renderErr != nil {
		t.Fatalf("RenderDrawing(DrawSVGIn): %v", renderErr)
	}
	if rendered == nil || rendered.Bounds().Dx() != 48 || rendered.Bounds().Dy() != 48 {
		t.Fatalf("RenderDrawing bounds = %v, want 48x48", rendered)
	}
	lR, lG, lB, lA := rendered.At(12, 24).RGBA()
	rR, rG, rB, rA := rendered.At(36, 24).RGBA()
	if lR>>8 < 235 || lG>>8 < 100 || lG>>8 > 130 || lB>>8 > 40 || lA>>8 < 250 {
		t.Errorf("RenderDrawing left half = (%d,%d,%d,%d), want orange #f97316", lR>>8, lG>>8, lB>>8, lA>>8)
	}
	if rR>>8 > 50 || rG>>8 < 55 || rG>>8 > 85 || rB>>8 < 190 || rA>>8 < 250 {
		t.Errorf("RenderDrawing right half = (%d,%d,%d,%d), want blue #2244cc", rR>>8, rG>>8, rB>>8, rA>>8)
	}
}
