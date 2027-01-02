//go:build windows

package windows

import (
	"fmt"
	"image"
	"math"
	"testing"
	"unsafe"

	"github.com/nsgo-dev/nsgo/internal/driver"
	"github.com/nsgo-dev/nsgo/internal/platform/canvasmesh"
	"github.com/nsgo-dev/nsgo/internal/platform/canvastest"
)

// playMesh plays d into w by h points at scale pixels a point, with vertices for its meshes.
func playMesh(t *testing.T, g *gfx, d *driver.Drawing, w, h int, scale float32, vertices func(*canvasPlayer, *driver.DrawOp)) *image.RGBA {
	t.Helper()
	useVertices(vertices)
	win := &window{scale: float64(scale), animator: driver.NewAnimator(nil)}
	defer win.closeCanvasImages()
	v := &view{drawing: d}
	defer v.canvasCache.release()
	return drawImageAtScale(t, g, w, h, scale, func(p *painter) { p.canvas(v, float32(w), float32(h)) }, win)
}

// useVertices makes players draw meshes with vertices.
func useVertices(vertices func(*canvasPlayer, *driver.DrawOp)) {
	winCanvasVerticesOp = driver.Service[func(*canvasPlayer, *driver.DrawOp)]{}
	winCanvasVerticesOp.Enable(vertices)
}

// wholeMesh draws op with a raster of its whole bounds.
func wholeMesh(c *canvasPlayer, op *driver.DrawOp) {
	m := c.st.ctm.then(c.world)
	src := *c.drawing.Image(op)
	raster := driver.ImageSource{Pixels: canvasmesh.Raster(c.drawing, op, canvasmesh.RGBA(src.Pixels, src.Size),
		float64(c.p.scale)*max(math.Hypot(m.a, m.b), math.Hypot(m.c, m.d)))}
	var slot imageSlot
	slot.showPixels(raster)
	defer slot.reset(driver.ImageSource{})
	c.drawImage(op, &slot, raster)
}

// TestCutMeshesMatchWholeOnes compares meshes cut to what shows with whole ones.
func TestCutMeshesMatchWholeOnes(t *testing.T) {
	g, err := devices()
	if err != nil {
		t.Skip(err)
	}
	defer useVertices((*canvasPlayer).vertices)
	for _, scale := range []float32{1, 1.5, canvastest.Scale} {
		for _, p := range canvastest.MeshPictures(nil) {
			t.Run(fmt.Sprintf("%s at %vx", p.Name, scale), func(t *testing.T) {
				want := playMesh(t, g, p.Drawing, canvastest.MeshWidth, canvastest.MeshHeight, scale, wholeMesh)
				got := playMesh(t, g, p.Drawing, canvastest.MeshWidth, canvastest.MeshHeight, scale, (*canvasPlayer).vertices)
				if msg := p.Compare(want, got, 0); msg != "" {
					t.Error(msg)
				}
			})
		}
	}
	for i, d := range canvastest.FineMeshes(nil) {
		img := playMesh(t, g, d, canvastest.FineMeshSize, canvastest.FineMeshSize, canvastest.Scale, (*canvasPlayer).vertices)
		if msg := canvastest.CheckFineMesh(img); msg != "" {
			t.Errorf("fine mesh %d: %s", i, msg)
		}
	}
}

// BenchmarkMeshes plays the shared mesh frames with whole rasters and with ones cut to what shows.
func BenchmarkMeshes(b *testing.B) {
	g, err := devices()
	if err != nil {
		b.Skip(err)
	}
	defer useVertices((*canvasPlayer).vertices)
	const w, h = canvastest.MeshFrameWidth, canvastest.MeshFrameHeight
	for _, f := range canvastest.MeshFrames(nil) {
		for _, scale := range []uint32{1, canvastest.Scale} {
			for _, v := range []struct {
				name string
				draw func(*canvasPlayer, *driver.DrawOp)
			}{{"whole", wholeMesh}, {"cut", (*canvasPlayer).vertices}} {
				b.Run(fmt.Sprintf("%s/%dx/%s", f.Name, scale, v.name), func(b *testing.B) {
					useVertices(v.draw)
					dpi := 96 * float32(scale)
					props := bitmapProperties1{format: dxgiFormatBGRA, alphaMode: d2dAlphaPremultiplied, dpiX: dpi, dpiY: dpi, options: d2dBitmapTarget}
					var target *comObject
					if failed(g.dc.callSize(dcCreateBitmap, w*scale, h*scale, 0, 0, uintptr(unsafe.Pointer(&props)), uintptr(unsafe.Pointer(&target)))) {
						b.Fatal("no target bitmap")
					}
					defer target.release()
					props.options = d2dBitmapCPURead | d2dBitmapCannotDraw
					var pixel *comObject
					if failed(g.dc.callSize(dcCreateBitmap, 1, 1, 0, 0, uintptr(unsafe.Pointer(&props)), uintptr(unsafe.Pointer(&pixel)))) {
						b.Fatal("no readable bitmap")
					}
					defer pixel.release()
					win := &window{scale: float64(scale), animator: driver.NewAnimator(nil)}
					defer win.closeCanvasImages()
					for frame := 0; b.Loop(); frame++ {
						g.dc.call(dcSetTarget, target.ptr())
						g.dc.callF(rtSetDpi, 0b11, f32(dpi), f32(dpi))
						g.dc.call(rtBeginDraw)
						p := newPainter(win, g)
						p.setTransform(identity)
						view := &view{drawing: f.Draw(frame)}
						p.canvas(view, w, h)
						view.canvasCache.release()
						p.release()
						if hr := g.dc.call(rtEndDraw, 0, 0); failed(hr) {
							b.Fatal(hresultError("EndDraw", hr))
						}
						g.dc.call(dcSetTarget, 0)
						// Reading a pixel waits for the frame, as presenting one does, so that frames do not pile up on the GPU.
						var mapped struct {
							pitch uint32
							bits  *byte
						}
						from := rectU{0, 0, 1, 1}
						pixel.call(bitmapCopyFromBitmap, 0, target.ptr(), uintptr(unsafe.Pointer(&from)))
						if failed(pixel.call(bitmapMap, d2dMapRead, uintptr(unsafe.Pointer(&mapped)))) {
							b.Fatal("cannot map the pixel")
						}
						pixel.call(bitmapUnmap)
					}
				})
			}
		}
	}
}
