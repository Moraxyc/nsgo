//go:build linux && !android

package linux

import (
	"fmt"
	"image"
	"image/color"
	"math"
	"testing"
	"unsafe"

	"github.com/nsgo-dev/nsgo/internal/driver"
	"github.com/nsgo-dev/nsgo/internal/platform/canvasmesh"
	"github.com/nsgo-dev/nsgo/internal/platform/canvastest"
)

// TestCanvasVerticesSampleOffscreenAndPixels draws a triangle, which takes the rasterizer rather than the image op, from an offscreen drawing and from a pixel buffer, and checks the color each one samples.
func TestCanvasVerticesSampleOffscreenAndPixels(t *testing.T) {
	if err := openLibs(); err != nil {
		t.Skip(err)
	}
	pixels := image.NewRGBA(image.Rect(0, 0, 4, 4))
	for y := range 4 {
		for x := range 4 {
			pixels.SetRGBA(x, y, color.RGBA{B: 255, A: 255})
		}
	}
	offscreen := &driver.OffscreenCanvas{ID: 1, Version: 1, Size: driver.Size{Width: 4, Height: 4}, Scale: 2,
		Drawing: driver.NewDrawing(nil).SetFillColor(driver.RGB(0xff0000)).FillRect(0, 0, 4, 4)}
	for _, tc := range []struct {
		name string
		src  driver.ImageSource
		want color.RGBA
	}{
		{"offscreen", driver.ImageSource{Offscreen: offscreen}, color.RGBA{R: 255, A: 255}},
		{"pixels", driver.ImageSource{Pixels: pixels, Version: 1}, color.RGBA{B: 255, A: 255}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			w := &window{animator: driver.NewAnimator(nil), env: driver.Environment{PixelRatio: 1}}
			vertex := func(x, y, u, v driver.Points) driver.CanvasVertex {
				return driver.CanvasVertex{Position: driver.Point{X: x, Y: y}, TexCoord: driver.Point{X: u, Y: v}}
			}
			d := driver.NewDrawing(nil).DrawVertices(tc.src, []driver.CanvasVertex{
				vertex(0, 0, 0, 0), vertex(32, 0, 4, 0), vertex(0, 32, 0, 4),
			})
			const size = 32
			surface := cairoImageSurfaceCreate(0, size, size)
			defer cairoSurfaceDestroy(surface)
			cr := cairoCreate(surface)
			w.playCanvas(&view{drawing: d}, cr, rect{w: size, h: size})
			cairoDestroy(cr)
			cairoSurfaceFlush(surface)
			data, stride := cairoImageSurfaceGetData(surface), int(cairoImageSurfaceGetStride(surface))
			rows := unsafe.Slice((*byte)(cPointer(data)), stride*size)
			at := func(x, y int) color.RGBA {
				b := rows[y*stride+x*4:]
				return color.RGBA{R: b[2], G: b[1], B: b[0], A: b[3]}
			}
			if got := at(6, 6); got != tc.want {
				t.Errorf("inside the triangle = %v, want %v", got, tc.want)
			}
			if got := at(28, 28); got.A != 0 {
				t.Errorf("outside the triangle = %v, want transparent", got)
			}
		})
	}
}

// playMesh plays d as playCanvas does into w by h points at scale pixels a point, over nothing, with vertices for its meshes.
func playMesh(d *driver.Drawing, w, h, scale int, vertices func(*canvasPlayer, *driver.DrawOp)) *image.RGBA {
	surface := cairoImageSurfaceCreate(0, int32(w*scale), int32(h*scale))
	defer cairoSurfaceDestroy(surface)
	drawMesh(surface, d, w, h, scale, vertices)
	data, stride := cairoImageSurfaceGetData(surface), int(cairoImageSurfaceGetStride(surface))
	return driver.BGRAtoRGBA(unsafe.Slice((*byte)(cPointer(data)), stride*h*scale), w*scale, h*scale, stride)
}

func drawMesh(surface uintptr, d *driver.Drawing, w, h, scale int, vertices func(*canvasPlayer, *driver.DrawOp)) {
	cr := cairoCreate(surface)
	cairoScale(cr, float64(scale), float64(scale))
	cairoRectangle(cr, 0, 0, float64(w), float64(h))
	cairoClip(cr)
	p := &canvasPlayer{w: &window{animator: driver.NewAnimator(nil)}, drawing: d, cr: cr, scale: float64(scale), size: rect{w: float64(w), h: float64(h)},
		st: canvasState{fill: driver.RGB(0x000000), stroke: driver.RGB(0x000000), width: 1, miter: 10, alpha: 1}}
	cairoGetMatrix(cr, &p.base)
	cairoNewPath(cr)
	for i := range d.Ops {
		if op := &d.Ops[i]; op.Kind == driver.DrawVertices {
			vertices(p, op)
		} else {
			p.play(op)
		}
	}
	p.cleanup()
	cairoDestroy(cr)
	cairoSurfaceFlush(surface)
}

// wholeMesh draws op with a raster of its whole bounds.
func wholeMesh(p *canvasPlayer, op *driver.DrawOp) {
	var m cairoMatrix
	cairoGetMatrix(p.cr, &m)
	src := *p.drawing.Image(op)
	var slot imageSlot
	slot.showPixels(driver.ImageSource{Pixels: canvasmesh.Raster(p.drawing, op, canvasmesh.RGBA(src.Pixels, src.Size), max(math.Hypot(m.xx, m.yx), math.Hypot(m.xy, m.yy)))})
	defer slot.reset(driver.ImageSource{})
	p.drawImage(op, slot.surfaceOf(0), slot.pic.width, slot.pic.height, driver.Size{Width: driver.Points(op.W), Height: driver.Points(op.H)})
}

// TestCutMeshesMatchWholeOnes compares meshes cut to what shows with whole ones.
func TestCutMeshesMatchWholeOnes(t *testing.T) {
	if err := openLibs(); err != nil {
		t.Skip(err)
	}
	for _, scale := range []int{1, canvastest.Scale} {
		for _, p := range canvastest.MeshPictures(nil) {
			t.Run(fmt.Sprintf("%s at %dx", p.Name, scale), func(t *testing.T) {
				want := playMesh(p.Drawing, canvastest.MeshWidth, canvastest.MeshHeight, scale, wholeMesh)
				got := playMesh(p.Drawing, canvastest.MeshWidth, canvastest.MeshHeight, scale, (*canvasPlayer).vertices)
				if msg := p.Compare(want, got, 0); msg != "" {
					t.Error(msg)
				}
			})
		}
	}
	for i, d := range canvastest.FineMeshes(nil) {
		img := playMesh(d, canvastest.FineMeshSize, canvastest.FineMeshSize, canvastest.Scale, (*canvasPlayer).vertices)
		if msg := canvastest.CheckFineMesh(img); msg != "" {
			t.Errorf("fine mesh %d: %s", i, msg)
		}
	}
}

// BenchmarkMeshes plays the shared mesh frames with whole rasters and with ones cut to what shows.
func BenchmarkMeshes(b *testing.B) {
	if err := openLibs(); err != nil {
		b.Skip(err)
	}
	const w, h = canvastest.MeshFrameWidth, canvastest.MeshFrameHeight
	for _, f := range canvastest.MeshFrames(nil) {
		for _, scale := range []int{1, canvastest.Scale} {
			for _, v := range []struct {
				name string
				draw func(*canvasPlayer, *driver.DrawOp)
			}{{"whole", wholeMesh}, {"cut", (*canvasPlayer).vertices}} {
				b.Run(fmt.Sprintf("%s/%dx/%s", f.Name, scale, v.name), func(b *testing.B) {
					surface := cairoImageSurfaceCreate(0, int32(w*scale), int32(h*scale))
					defer cairoSurfaceDestroy(surface)
					for frame := 0; b.Loop(); frame++ {
						drawMesh(surface, f.Draw(frame), w, h, scale, v.draw)
					}
				})
			}
		}
	}
}
