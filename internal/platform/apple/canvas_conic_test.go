//go:build darwin

package apple

import (
	"image"
	"testing"

	"github.com/nsgo-dev/nsgo/internal/driver"
)

// TestCanvasOpaqueConicGradientAlpha checks that opaque conic gradients on a
// canvas come out fully opaque, while translucent stops keep their alpha
// (#5499).
func TestCanvasOpaqueConicGradientAlpha(t *testing.T) {
	render := func(t *testing.T, d *driver.Drawing, size driver.Size, scale float64) *image.RGBA {
		t.Helper()
		img, err := RenderDrawing(d, size, scale)
		if err != nil {
			t.Fatalf("RenderDrawing: %v", err)
		}
		return img
	}
	const w, h = 400, 400
	stops := []driver.GradientStop{
		{Offset: 0, Color: driver.RGB(0xd0d0d0)},
		{Offset: 1, Color: driver.RGB(0xffffff)},
	}
	d := driver.NewDrawing(nil)
	d.SetFillGradient(driver.CanvasConic(0, w/2, h/2, stops...)).FillRect(0, 0, w, h)
	img := render(t, d, driver.Size{Width: w, Height: h}, 2)
	if !img.Opaque() {
		t.Error("opaque conic gradient is not opaque")
	}
	if got := img.RGBAAt(w, h).A; got != 255 {
		t.Errorf("alpha at the center = %d, want 255", got)
	}

	// An opaque conic gradient must cover what was drawn under it.
	const gray = 0x808080
	flat := []driver.GradientStop{
		{Offset: 0, Color: driver.RGB(gray)},
		{Offset: 1, Color: driver.RGB(gray)},
	}
	d = driver.NewDrawing(nil)
	d.SetFillColor(driver.RGB(0x0000ff)).FillRect(0, 0, 32, 32)
	d.SetFillGradient(driver.CanvasConic(0, 16, 16, flat...)).FillRect(0, 0, 32, 32)
	img = render(t, d, driver.Size{Width: 32, Height: 32}, 2)
	for y := range 64 {
		for x := range 64 {
			c := img.RGBAAt(x, y)
			if c.R != c.G || c.G != c.B || c.A != 255 {
				t.Fatalf("pixel (%d, %d) = %+v, want opaque gray", x, y, c)
			}
		}
	}

	// Translucent stops keep their alpha, not forced to opaque.
	translucent := []driver.GradientStop{
		{Offset: 0, Color: driver.RGBA(0xd0d0d0, 0.5)},
		{Offset: 1, Color: driver.RGBA(0xffffff, 0.5)},
	}
	d = driver.NewDrawing(nil)
	d.SetFillGradient(driver.CanvasConic(0, w/2, h/2, translucent...)).FillRect(0, 0, w, h)
	img = render(t, d, driver.Size{Width: w, Height: h}, 2)
	if img.Opaque() {
		t.Error("translucent conic gradient is opaque")
	}
	if a := img.RGBAAt(w, h).A; a < 126 || a > 129 {
		t.Errorf("translucent conic alpha = %d, want about 128", a)
	}

	// Linear and radial opaque gradients stay opaque too.
	d = driver.NewDrawing(nil)
	d.SetFillGradient(driver.CanvasLinear(0, 0, w, 0, stops...)).FillRect(0, 0, w, h)
	if img := render(t, d, driver.Size{Width: w, Height: h}, 2); !img.Opaque() {
		t.Error("opaque linear gradient is not opaque")
	}
	d = driver.NewDrawing(nil)
	d.SetFillGradient(driver.CanvasRadial(w/2, h/2, 0, w/2, h/2, 300, stops...)).FillRect(0, 0, w, h)
	if img := render(t, d, driver.Size{Width: w, Height: h}, 2); !img.Opaque() {
		t.Error("opaque radial gradient is not opaque")
	}
}

// TestCanvasOpaqueConicGradientEdgeCoverage checks that drawing an opaque
// conic gradient twice inside its transparency layer does not double the
// antialiased coverage of a clip edge.
func TestCanvasOpaqueConicGradientEdgeCoverage(t *testing.T) {
	const w, h = 12, 12
	opaque := []driver.GradientStop{
		{Offset: 0, Color: driver.RGB(0x808080)},
		{Offset: 1, Color: driver.RGB(0x808080)},
	}
	conic := driver.NewDrawing(nil)
	conic.SetFillGradient(driver.CanvasConic(0, 6, 6, opaque...)).FillRect(0.5, 0.5, 10, 10)
	solid := driver.NewDrawing(nil)
	solid.SetFillColor(driver.RGB(0x808080)).FillRect(0.5, 0.5, 10, 10)
	got, err := RenderDrawing(conic, driver.Size{Width: w, Height: h}, 1)
	if err != nil {
		t.Fatalf("RenderDrawing conic: %v", err)
	}
	want, err := RenderDrawing(solid, driver.Size{Width: w, Height: h}, 1)
	if err != nil {
		t.Fatalf("RenderDrawing solid: %v", err)
	}
	if c := want.RGBAAt(0, 6); c.A == 0 || c.A == 255 {
		t.Fatalf("solid edge alpha = %d, want a partly covered pixel", c.A)
	}
	for y := range h {
		for x := range w {
			if g, s := got.RGBAAt(x, y).A, want.RGBAAt(x, y).A; g != s {
				t.Fatalf("pixel (%d, %d) alpha = %d, want %d", x, y, g, s)
			}
		}
	}
}
