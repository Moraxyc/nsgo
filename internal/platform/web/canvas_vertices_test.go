//go:build js && wasm

package web

import (
	goimage "image"
	"image/color"
	"math"
	"syscall/js"
	"testing"

	"github.com/nsgo-dev/nsgo/internal/driver"
)

// meshWrites wraps the 2D contexts' putImageData and returns the sizes, in pixels, of the writes since the last call.
func meshWrites(t *testing.T) func() []int {
	t.Helper()
	rig := js.Global().Get("Function").New(`
		const proto = CanvasRenderingContext2D.prototype, put = proto.putImageData, writes = [];
		proto.putImageData = function (data, x, y, dx, dy, w, h) {
			writes.push((w ?? data.width) * (h ?? data.height));
			return put.apply(this, arguments);
		};
		return { writes, restore() { proto.putImageData = put } };
	`).Invoke()
	t.Cleanup(func() { rig.Call("restore") })
	return func() []int {
		writes := rig.Get("writes")
		out := make([]int, writes.Length())
		for i := range out {
			out[i] = writes.Index(i).Int()
		}
		writes.Set("length", 0)
		return out
	}
}

// meshSprite is a texture with an edge at every texel and translucent corners.
func meshSprite() driver.ImageSource {
	pixels := goimage.NewRGBA(goimage.Rect(0, 0, 16, 16))
	for y := range 16 {
		for x := range 16 {
			pixels.Set(x, y, color.NRGBA{R: uint8(x * 17), G: uint8((x ^ y) * 17), B: uint8(255 - y*17), A: uint8(255 - x*y)})
		}
	}
	return driver.ImageSource{Pixels: pixels}
}

// meshQuad is a quad of the whole sprite, w points wide, around x, y, turned by angle, its corners tinted apart so that no player takes it for an image.
func meshQuad(x, y, w, angle float64) []driver.CanvasVertex {
	sin, cos := math.Sincos(angle)
	at := func(u, v float64, c driver.Color) driver.CanvasVertex {
		dx, dy := (u-.5)*w, (v-.5)*w
		return driver.CanvasVertex{Position: driver.Point{X: driver.Points(x + dx*cos - dy*sin), Y: driver.Points(y + dx*sin + dy*cos)},
			TexCoord: driver.Point{X: driver.Points(u * 16), Y: driver.Points(v * 16)}, Color: c}
	}
	a, b, c, d := at(0, 0, 0), at(1, 0, driver.RGB(0xff8040)), at(1, 1, driver.RGBA(0x40ff80, .5)), at(0, 1, driver.RGB(0x8080ff))
	return []driver.CanvasVertex{a, b, c, a, c, d}
}

// playMesh plays draw into a canvas of w by h pixels at 2 pixels per point, whose top left is pixel x, y of the drawing.
func playMesh(s *surface, x, y, w, h int, draw func(d *driver.Drawing)) *goimage.RGBA {
	d := driver.NewDrawing(nil)
	d.SetFillColor(driver.RGB(0xc0d0e0)).FillRect(0, 0, float32(w)/2, float32(h)/2)
	d.Translate(float32(-x)/2, float32(-y)/2)
	draw(d)
	r := &webDrawingRenderer{s: s}
	canvas := r.playCanvas(d, driver.Size{Width: driver.Points(w) / 2, Height: driver.Points(h) / 2}, 2, w, h)
	img := goimage.NewRGBA(goimage.Rect(0, 0, w, h))
	data := canvas.Call("getContext", "2d").Call("getImageData", 0, 0, w, h).Get("data")
	js.CopyBytesToGo(img.Pix, js.Global().Get("Uint8Array").New(data.Get("buffer")))
	return img
}

// meshPicture is a drawing whose first mesh, cut to what shows, writes at most pixels pixels. apart is how far its pixels may lie from a whole raster's.
type meshPicture struct {
	name          string
	apart, pixels int
	draw          func(*driver.Drawing)
}

// meshPictures are drawings whose meshes reach past pixels 0,0 to 400,300 on every side. The player knows none of their clips when whole is set.
func meshPictures(whole bool) []meshPicture {
	src := meshSprite()
	mesh := func(d *driver.Drawing) {
		var v []driver.CanvasVertex
		for i := range 40 {
			f := float64(i)
			v = append(v, meshQuad(100+190*math.Cos(f*2.4)*f/40, 75+170*math.Sin(f*2.4)*f/40, 20+f, f)...)
		}
		d.DrawVertices(src, v)
	}
	// A path of two parts is no box, so the player rasters what such a clip hides as well.
	begin := func(d *driver.Drawing) *driver.Drawing {
		if d.BeginPath(); whole {
			d.MoveTo(0, 0)
		}
		return d
	}
	const all = 400 * 300
	return []meshPicture{
		{"plain", 0, all, mesh},
		{"fraction", 0, all, func(d *driver.Drawing) { d.Translate(.3, .7).Scale(1.1, .9); mesh(d) }},
		{"mirrored", 0, all, func(d *driver.Drawing) { d.Translate(200, 0).Scale(-1, 1); mesh(d) }},
		{"nearest", 0, all, func(d *driver.Drawing) { d.SetImageSmoothing(false); mesh(d) }},
		{"rotated", 14, 2 * all, func(d *driver.Drawing) { d.Translate(100, 75).Rotate(.4).Translate(-100, -75); mesh(d) }},
		{"skewed", 14, 3 * all, func(d *driver.Drawing) { d.Transform(1, .2, .3, .8, -20, 0); mesh(d) }},
		{"clipped", 0, 183 * 143, func(d *driver.Drawing) {
			begin(d.Save()).RoundRect(30.3, 20.6, 90, 70, 12).Clip()
			mesh(d)
			d.Restore().Translate(120, 90).Scale(.3, .3)
			mesh(d)
		}},
		{"rotated clip", 0, 230 * 160, func(d *driver.Drawing) {
			begin(d.Save().Rotate(.3)).Rect(40, 10, 90, 40).Clip().Rotate(-.3)
			mesh(d)
			d.Restore()
		}},
		{"shadow", 0, 3 * all, func(d *driver.Drawing) {
			d.SetShadow(driver.RGBA(0x000000, .6), 90, 75, 6)
			mesh(d)
		}},
	}
}

// hideCanvas keeps the 2D contexts from telling their canvas while f runs, so a player rasters whole meshes.
func hideCanvas(f func()) {
	rig := js.Global().Get("Function").New(`
		const proto = CanvasRenderingContext2D.prototype, own = Object.getOwnPropertyDescriptor(proto, "canvas");
		Object.defineProperty(proto, "canvas", { configurable: true, get() { return null } });
		return () => Object.defineProperty(proto, "canvas", own);
	`).Invoke()
	defer rig.Invoke()
	f()
}

// TestClippedMeshesMatchWholeOnes compares meshes cut to what shows with whole ones. Unrotated ones are the same bytes. Rotated and skewed ones, which the browser resamples, may round up to 14 levels apart at hard edges, the documented bound for GPU rasterization; Chrome 159 reaches 12 even with willReadFrequently.
func TestClippedMeshesMatchWholeOnes(t *testing.T) {
	s, _ := canvasZoomSurface(t)
	s.EnableCanvasImages()
	s.EnableCanvasVertices()
	rig := js.Global().Get("Function").New(`
		const proto = HTMLCanvasElement.prototype, own = proto.getContext;
		proto.getContext = function (kind) { return own.call(this, kind, { willReadFrequently: true }) };
		return () => { proto.getContext = own };
	`).Invoke()
	defer rig.Invoke()
	const w, h = 400, 300
	writes := meshWrites(t)
	reference := meshPictures(true)
	for i, p := range meshPictures(false) {
		t.Run(p.name, func(t *testing.T) {
			var want *goimage.RGBA
			hideCanvas(func() { want = playMesh(s, 0, 0, w, h, reference[i].draw) })
			whole := writes()
			got := playMesh(s, 0, 0, w, h, p.draw)
			cut := writes()
			most := 0
			for i := range got.Pix {
				most = max(most, int(got.Pix[i])-int(want.Pix[i]), int(want.Pix[i])-int(got.Pix[i]))
			}
			if most > p.apart {
				t.Errorf("%s: a mesh cut to the canvas is up to %d levels from a whole one, want at most %d", p.name, most, p.apart)
			}
			if len(cut) != len(whole) || cut[0] >= whole[0] || cut[0] > p.pixels {
				t.Errorf("a cut mesh wrote %v pixels and a whole one %v, want at most %d", cut, whole, p.pixels)
			}
		})
	}
}

// TestMeshesRasterOnlyWhatShows is #5829's case: a mesh spread past the canvas uploads what shows of it, and one that has left it uploads nothing.
func TestMeshesRasterOnlyWhatShows(t *testing.T) {
	s, _ := canvasZoomSurface(t)
	s.EnableCanvasImages()
	s.EnableCanvasVertices()
	writes := meshWrites(t)
	src := meshSprite()
	pair := append(meshQuad(20, 20, 16, .3), meshQuad(2000, 1200, 16, .3)...)
	const w, h = 800, 600
	play := func(draw func(*driver.Drawing)) (*goimage.RGBA, int) {
		img := playMesh(s, 0, 0, w, h, draw)
		n := 0
		for _, pixels := range writes() {
			n += pixels
		}
		return img, n
	}
	for _, tc := range []struct {
		name string
		most int
		draw func(*driver.Drawing)
	}{
		{"spread", w * h, func(d *driver.Drawing) { d.DrawVertices(src, pair) }},
		{"clipped", 102 * 82, func(d *driver.Drawing) {
			d.Save().BeginPath().Rect(10, 10, 50, 40).Clip().DrawVertices(src, pair).Restore()
		}},
		{"beside", 0, func(d *driver.Drawing) { d.Translate(-3000, 0).DrawVertices(src, pair) }},
		{"beside, rotated", 0, func(d *driver.Drawing) { d.Translate(450, 0).Rotate(-.5).DrawVertices(src, pair) }},
		{"beside the clip", 0, func(d *driver.Drawing) {
			d.BeginPath().Rect(10, 10, 50, 40).Clip().Translate(100, 0).DrawVertices(src, pair)
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			_, n := play(tc.draw)
			if n > tc.most || tc.most > 0 && n == 0 {
				t.Errorf("wrote %d pixels, want at most %d", n, tc.most)
			}
		})
	}
	// Such a mode clears the canvas wherever the image does not show, so a mesh beside it empties it.
	for name, v := range map[string][]driver.CanvasVertex{
		"a mesh": pair,
		"quads":  append(spriteQuad(turned(20, 20, 16, 16, .3), 0, 0, 16, 16, 0), spriteQuad(turned(60, 20, 16, 16, .3), 0, 0, 16, 16, 0)...),
	} {
		img, _ := play(func(d *driver.Drawing) {
			d.SetComposite(driver.CompositeSourceIn).Translate(-3000, 0).DrawVertices(src, v)
		})
		if c := img.RGBAAt(300, 300); c != (color.RGBA{}) {
			t.Errorf("source-in of %s beside the canvas left %v, want it cleared", name, c)
		}
	}
}

// TestPartialRedrawsRasterTheirPart redraws a corner of a canvas under a mesh that covers it.
func TestPartialRedrawsRasterTheirPart(t *testing.T) {
	s, _ := canvasZoomSurface(t)
	s.EnableCanvasImages()
	s.EnableCanvasVertices()
	v := mountCanvas(s, 6, 7, 1, 200, 150)
	src := meshSprite()
	drawing := func(width float32) *driver.Drawing {
		d := driver.NewDrawing(nil)
		d.SetFillColor(driver.RGB(0xff0000)).FillRect(20, 20, width, 10)
		return d.DrawVertices(src, meshQuad(100, 75, 260, .3))
	}
	s.mount(&driver.MountBatch{Items: []driver.MountItem{{Kind: driver.ItemCanvas, ID: 7, Drawing: drawing(20)}}})
	waitCanvasBitmap(t, v, 400, 300)
	writes := meshWrites(t)
	v.drawing = drawing(30)
	s.paintChange(v)
	if got := writes(); len(got) != 1 || got[0] > 68*28 {
		t.Errorf("a partial redraw wrote %v pixels, want one mesh of at most %d", got, 68*28)
	}
	got := canvasPixels(v)
	s.paint(v)
	want := canvasPixels(v)
	for y := 48; y < 52; y++ {
		for x := 48; x < 92; x++ {
			if got.RGBAAt(x, y) != want.RGBAAt(x, y) {
				t.Fatalf("pixel %d,%d = %v after a partial redraw, want %v", x, y, got.RGBAAt(x, y), want.RGBAAt(x, y))
			}
		}
	}
}
