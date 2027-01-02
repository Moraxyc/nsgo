package canvasmesh

import (
	"bytes"
	"image"
	"math"
	"testing"

	"github.com/nsgo-dev/nsgo/internal/driver"
)

// drawn returns dst drawn with op.
func drawn(dst Target, d *driver.Drawing, op *driver.DrawOp, tex Texture) Target {
	dst.Stride = dst.Width * 4
	dst.Pix = make([]byte, dst.Stride*dst.Height)
	Draw(dst, d, op, tex)
	return dst
}

// TestVisibleHoldsTheWholeRastersPixels holds a raster cut to a view to the bytes that part of the whole one has, whichever way the context maps the mesh.
func TestVisibleHoldsTheWholeRastersPixels(t *testing.T) {
	sin, cos := math.Sincos(.3)
	views := []Rect{{0, 0, 60, 50}, {37.5, 20.25, 41, 90}, {-20, 60, 500, 61}, {100, -10, 101, 400}, {-1000, -1000, 1000, 1000}}
	for _, c := range crossArchCases(crossArchSeed) {
		pixels, tex := crossArchTexture()
		d := driver.NewDrawing(nil).SetImageSmoothing(c.smooth).DrawVertices(driver.ImageSource{Pixels: pixels}, c.vertices)
		op := &d.Ops[len(d.Ops)-1]
		for _, m := range []struct {
			name    string
			m       [6]float64
			aligned bool
		}{
			{"scaled", [6]float64{c.scale, 0, 0, c.scale, 3.3, -7.7}, true},
			{"mirrored", [6]float64{-c.scale, 0, 0, c.scale, 101.3, 7.7}, true},
			{"flipped", [6]float64{c.scale, 0, 0, -1.5 * c.scale, .5, 99}, true},
			{"rotated", [6]float64{c.scale * cos, c.scale * sin, -c.scale * sin, c.scale * cos, 20, 0}, false},
			{"skewed", [6]float64{c.scale, 0, .5, 1, 0, 0}, false},
		} {
			whole, aligned := Visible(d, op, tex, m.m, Everywhere())
			if aligned != m.aligned || whole.Left != 0 || whole.Top != 0 {
				t.Fatalf("%s %s: the whole raster is %+v, aligned %v", c.name, m.name, whole, aligned)
			}
			whole = drawn(whole, d, op, tex)
			for _, view := range views {
				part, aligned := Visible(d, op, tex, m.m, view)
				if aligned != m.aligned || part.Width == 0 {
					t.Fatalf("%s %s: Visible(%v) = %dx%d, aligned %v", c.name, m.name, view, part.Width, part.Height, aligned)
				}
				if part.X != whole.X || part.Y != whole.Y || part.ScaleX != whole.ScaleX || part.ScaleY != whole.ScaleY {
					t.Fatalf("%s %s: Visible(%v) is of another grid than the whole raster", c.name, m.name, view)
				}
				if part.Left < 0 || part.Top < 0 || part.Left+part.Width > whole.Width || part.Top+part.Height > whole.Height {
					t.Fatalf("%s %s: Visible(%v) = %+v leaves the whole raster", c.name, m.name, view, part)
				}
				if aligned && (float64(part.Width) > view.X1-view.X0+2 || float64(part.Height) > view.Y1-view.Y0+2) {
					t.Fatalf("%s %s: Visible(%v) = %dx%d, more than shows", c.name, m.name, view, part.Width, part.Height)
				}
				part = drawn(part, d, op, tex)
				for y := range part.Height {
					row := part.Pix[y*part.Stride:][:part.Width*4]
					at := (y+part.Top)*whole.Stride + part.Left*4
					if !bytes.Equal(row, whole.Pix[at:][:len(row)]) {
						t.Fatalf("%s %s: row %d of the part in %v differs from the whole raster's", c.name, m.name, y, view)
					}
				}
			}
		}
	}
}

// TestVisibleCoversTheView holds each pixel of the view inside the op's bounds to lie in the target.
func TestVisibleCoversTheView(t *testing.T) {
	pixels := image.NewRGBA(image.Rect(0, 0, 1, 1))
	tex := RGBA(pixels, driver.Size{})
	d := driver.NewDrawing(nil).DrawVertices(driver.ImageSource{Pixels: pixels}, quad(10, 20, 300, 200, 1, 0))
	op := &d.Ops[0]
	view := Rect{0, 0, 64, 48}
	for angle := .0; angle < 7; angle += .37 {
		sin, cos := math.Sincos(angle)
		m := [6]float64{2 * cos, 2 * sin, -2 * sin, 2 * cos, 40 - 2*(cos*100-sin*90), 30 - 2*(sin*100+cos*90)}
		got, _ := Visible(d, op, tex, m, view)
		if got.Width == 0 || got.Width*got.Height > 200*200 {
			t.Fatalf("angle %v: Visible = %dx%d", angle, got.Width, got.Height)
		}
		for y := view.Y0 + .5; y < view.Y1; y++ {
			for x := view.X0 + .5; x < view.X1; x++ {
				dx, dy := x-m[4], y-m[5]
				px, py := (m[3]*dx-m[2]*dy)/4, (m[0]*dy-m[1]*dx)/4
				if px < 10 || px > 310 || py < 20 || py > 220 {
					continue
				}
				gx, gy := (px-got.X)*got.ScaleX-float64(got.Left), (py-got.Y)*got.ScaleY-float64(got.Top)
				if gx < 0 || gy < 0 || gx > float64(got.Width) || gy > float64(got.Height) {
					t.Fatalf("angle %v: device pixel %v,%v falls beside the target", angle, x, y)
				}
			}
		}
	}
}

func TestVisibleSkipsWhatDoesNotShow(t *testing.T) {
	pixels := image.NewRGBA(image.Rect(0, 0, 1, 1))
	tex := RGBA(pixels, driver.Size{})
	d := driver.NewDrawing(nil).DrawVertices(driver.ImageSource{Pixels: pixels}, quad(1100, 0, 30, 20, 1, 0))
	op := &d.Ops[0]
	for _, m := range [][6]float64{{1, 0, 0, 1, 0, 0}, {-2, 0, 0, 2, 0, 0}, {.8, .6, -.6, .8, 0, 0}, {.6, .8, -.8, .6, 170, 0}} {
		if got, _ := Visible(d, op, tex, m, Rect{0, 0, 800, 600}); got.Width != 0 {
			t.Errorf("%v: Visible = %dx%d for a mesh beside the view", m, got.Width, got.Height)
		}
		if got, _ := Visible(d, op, tex, m, Rect{5, 5, 5, 600}); got.Width != 0 {
			t.Errorf("%v: Visible = %dx%d in an empty view", m, got.Width, got.Height)
		}
	}
}

// TestVisibleKeepsItsScaleOverTheCap holds a mesh whose bounds pass the cap to the context's own pixels where what shows does not, which the whole raster could only draw coarser.
func TestVisibleKeepsItsScaleOverTheCap(t *testing.T) {
	pixels := image.NewRGBA(image.Rect(0, 0, 1, 1))
	tex := RGBA(pixels, driver.Size{})
	view := Rect{0, 0, 1600, 1200}
	for _, size := range []driver.Points{9000, 1e12} {
		d := driver.NewDrawing(nil).DrawVertices(driver.ImageSource{Pixels: pixels}, quad(-100, -100, size, size, 1, 0))
		op := &d.Ops[0]
		for _, m := range [][6]float64{{2, 0, 0, 2, 0, 0}, {1.6, 1.2, -1.2, 1.6, 800, 0}} {
			got, aligned := Visible(d, op, tex, m, view)
			if size == 9000 {
				if want := m[1] == 0; aligned != want || math.Abs(got.ScaleX-2) > .01 || math.Abs(got.ScaleY-2) > .01 {
					t.Errorf("%v points, %v: %v by %v pixels per point, aligned %v, want 2 and %v", size, m, got.ScaleX, got.ScaleY, aligned, want)
				}
			}
			if got.Width <= 0 || got.Height <= 0 || got.Width > maxSide || got.Height > maxSide || got.Width*got.Height > maxPixels {
				t.Errorf("%v points, %v: Visible = %dx%d", size, m, got.Width, got.Height)
			}
			drawn(got, d, op, tex)
		}
	}
	// What shows passes the cap as well: as fine as it allows.
	d := driver.NewDrawing(nil).DrawVertices(driver.ImageSource{Pixels: pixels}, quad(0, 0, 9000, 9000, 1, 0))
	got, aligned := Visible(d, &d.Ops[0], tex, [6]float64{1, 0, 0, 1, 0, 0}, Rect{0, 0, 3000, 3000})
	if n := got.Width * got.Height; aligned || n > maxPixels || n < maxPixels*99/100 {
		t.Errorf("Visible past the cap = %dx%d, aligned %v", got.Width, got.Height, aligned)
	}
}

// TestPartHoldsWhatShows holds a part of a whole raster to the view, whose pixels a context resamples from, and a mesh beside the view to nothing.
func TestPartHoldsWhatShows(t *testing.T) {
	pixels := image.NewRGBA(image.Rect(0, 0, 1, 1))
	tex := RGBA(pixels, driver.Size{})
	d := driver.NewDrawing(nil).DrawVertices(driver.ImageSource{Pixels: pixels}, quad(-100, -100, 1500, 900, 1, 0))
	op := &d.Ops[0]
	m := [6]float64{1.5, 0, 0, 1.5, .3, .7}
	whole := Fit(d, op, tex, m, Rect{100, 50, 300, 200})
	if want := Bounds(d, op, tex, 1.5); whole.Width != want.Width || whole.Height != want.Height || whole.ScaleX != want.ScaleX || !whole.Capped() {
		t.Fatalf("Fit = %+v, want the bounds %+v", whole, want)
	}
	part := whole.Part(whole.Pixels(m), Rect{100, 50, 300, 200})
	if part.Width < 200 || part.Width > 212 || part.Height < 150 || part.Height > 162 || part.Left < 240 || part.Left > 250 || part.Top < 190 || part.Top > 200 {
		t.Errorf("the part of 200x150 pixels that shows is %+v", part)
	}
	// A view past the end keeps the last pixels, which a context may stretch.
	if got := whole.Part(whole.Pixels(m), Rect{9000, 9000, 9100, 9100}); got.Left != whole.Width-1 || got.Top != whole.Height-1 || got.Width != 1 || got.Height != 1 {
		t.Errorf("the part beside the raster is %+v", got)
	}
	if got := Fit(d, op, tex, m, Rect{9000, 9000, 9100, 9100}); got.Width != 0 {
		t.Errorf("Fit = %+v for a mesh beside the view", got)
	}
	// Few pixels, but too many in a row for a native bitmap.
	d = driver.NewDrawing(nil).DrawVertices(driver.ImageSource{Pixels: pixels}, quad(0, 0, 20000, 40, 1, 0))
	if got := Fit(d, &d.Ops[0], tex, [6]float64{2, 0, 0, 2, 0, 0}, Rect{0, 0, 80, 80}); got.Width != 40000 || got.Capped() {
		t.Errorf("Fit = %+v, capped %v, want 40000 pixels a row, not capped", got, got.Capped())
	}
}
