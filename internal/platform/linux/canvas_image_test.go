//go:build linux && !android

package linux

import (
	"fmt"
	"image"
	"image/color"
	"testing"

	"github.com/nsgo-dev/nsgo/internal/driver"
)

// texelSource is a picture of w by h pixels, each of a color of its own, that shows at size.
func texelSource(w, h int, size driver.Size) driver.ImageSource {
	pixels := image.NewRGBA(image.Rect(0, 0, w, h))
	for y := range h {
		for x := range w {
			pixels.SetRGBA(x, y, texel(x, y))
		}
	}
	return driver.ImageSource{Pixels: pixels, Size: size}
}

func texel(x, y int) color.RGBA {
	return color.RGBA{R: uint8(30 * x), G: uint8(30 * y), B: 200, A: 255}
}

// checkTexels checks that img, of scale pixels a point, shows the cols by rows pixels from column left, row top of a texelSource on in the box at x, y of w by h points.
func checkTexels(t *testing.T, img *image.RGBA, scale, left, top, cols, rows int, x, y, w, h float64) {
	t.Helper()
	for row := range rows {
		for col := range cols {
			px := int((x + w*(float64(col)+.5)/float64(cols)) * float64(scale))
			py := int((y + h*(float64(row)+.5)/float64(rows)) * float64(scale))
			if got, want := img.RGBAAt(px, py), texel(left+col, top+row); got != want {
				t.Errorf("pixel %d,%d is %v, want column %d, row %d of the picture, %v", px, py, got, left+col, top+row, want)
				return
			}
		}
	}
}

// TestImagesFillTheirBoxes draws a picture of 8 by 8 pixels shown at 64 by 24 points, whose pixels are 8 points wide and 3 high.
func TestImagesFillTheirBoxes(t *testing.T) {
	if err := openLibs(); err != nil {
		t.Skip(err)
	}
	size := driver.Size{Width: 64, Height: 24}
	src := texelSource(8, 8, size)
	d := driver.NewDrawing(nil).SetImageSmoothing(false)
	for y := range 8 {
		for x := range 8 {
			c := texel(x, y)
			d.SetFillColor(driver.RGB(uint32(c.R)<<16|uint32(c.G)<<8|uint32(c.B))).FillRect(float32(x), float32(y), 1, 1)
		}
	}
	offscreen := driver.ImageSource{Offscreen: &driver.OffscreenCanvas{ID: 1, Version: 1, Size: driver.Size{Width: 8, Height: 8}, Scale: 1, Drawing: d}, Size: size}
	part := driver.Bounds{Origin: driver.Point{X: 16, Y: 12}, Size: driver.Size{Width: 32, Height: 9}}
	sprite := func(c driver.Color) []driver.AtlasSprite {
		return []driver.AtlasSprite{{Rect: part, Transform: driver.AtlasTransform{A: 2, D: 3, TX: 10, TY: 20}, Color: c}}
	}
	for _, scale := range []int{1, 2} {
		for _, s := range []struct {
			name string
			src  driver.ImageSource
		}{{"pixels", src}, {"offscreen", offscreen}} {
			play := func(draw func(d *driver.Drawing)) *image.RGBA {
				d := driver.NewDrawing(nil).SetImageSmoothing(false)
				draw(d)
				return playMesh(d, 120, 80, scale, (*canvasPlayer).vertices)
			}
			t.Run(fmt.Sprintf("%s at %dx", s.name, scale), func(t *testing.T) {
				t.Run("natural size", func(t *testing.T) {
					img := play(func(d *driver.Drawing) { d.DrawImage(s.src, 10, 20) })
					checkTexels(t, img, scale, 0, 0, 8, 8, 10, 20, 64, 24)
				})
				t.Run("box", func(t *testing.T) {
					img := play(func(d *driver.Drawing) { d.DrawImageIn(s.src, 10, 4, 80, 72) })
					checkTexels(t, img, scale, 0, 0, 8, 8, 10, 4, 80, 72)
				})
				t.Run("part", func(t *testing.T) {
					img := play(func(d *driver.Drawing) { d.DrawImageFrom(s.src, 16, 12, 32, 9, 10, 20, 64, 27) })
					checkTexels(t, img, scale, 2, 4, 4, 3, 10, 20, 64, 27)
				})
				t.Run("atlas", func(t *testing.T) {
					img := play(func(d *driver.Drawing) { d.DrawAtlas(s.src, sprite(0)) })
					checkTexels(t, img, scale, 2, 4, 4, 3, 10, 20, 64, 27)
				})
				t.Run("tinted atlas", func(t *testing.T) {
					img := play(func(d *driver.Drawing) { d.DrawAtlas(s.src, sprite(driver.RGB(0xfeffff))) })
					// The tint keeps the green that tells the rows apart.
					for row := range 3 {
						if got, want := img.RGBAAt(20*scale, (20+9*row+4)*scale).G, texel(0, 4+row).G; got != want {
							t.Errorf("row %d is of green %d, want %d", row, got, want)
						}
					}
				})
			})
		}
	}
}

// TestMeshRowsLieAtTheirVertices draws two stacked quads whose width takes a part of a pixel, so that their raster is wider than they are.
func TestMeshRowsLieAtTheirVertices(t *testing.T) {
	if err := openLibs(); err != nil {
		t.Skip(err)
	}
	const width, half, height = 10.5, 100, 200
	src := texelSource(1, 2, driver.Size{Width: 1, Height: 2})
	var v []driver.CanvasVertex
	for i := range 2 {
		at := func(x, y driver.Points) driver.CanvasVertex {
			// The corners' tints differ so that the quads do not draw as images.
			return driver.CanvasVertex{Position: driver.Point{X: x, Y: y}, TexCoord: driver.Point{X: .5, Y: driver.Points(i) + .5}, Color: driver.RGBA(0xffffff, 1-float32(x)/1000)}
		}
		y := driver.Points(i * half)
		a, b, c, d := at(0, y), at(width, y), at(width, y+half), at(0, y+half)
		v = append(v, a, b, c, a, c, d)
	}
	for _, scale := range []int{1, 2} {
		img := playMesh(driver.NewDrawing(nil).DrawVertices(src, v), 20, height, scale, (*canvasPlayer).vertices)
		for y := range height * scale {
			if y == half*scale-1 || y == half*scale {
				continue // where the resampling may mix the two
			}
			want := texel(0, y/(half*scale)).G
			if got := img.RGBAAt(4*scale, y).G; got < want-min(want, 1) || got > want {
				t.Errorf("at %dx, row %d is of green %d, want %d", scale, y, got, want)
				break
			}
		}
	}
}
