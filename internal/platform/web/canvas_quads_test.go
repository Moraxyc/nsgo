//go:build js && wasm

package web

import (
	goimage "image"
	"math"
	"slices"
	"syscall/js"
	"testing"

	"github.com/nsgo-dev/nsgo/internal/driver"
)

// spriteQuad is two triangles over the parallelogram m maps the unit square to, showing the image's x0, y0 to x1, y1.
func spriteQuad(m [6]float64, x0, y0, x1, y1 float64, c driver.Color) []driver.CanvasVertex {
	at := func(u, v float64) driver.CanvasVertex {
		return driver.CanvasVertex{Position: driver.Point{X: driver.Points(m[0]*u + m[2]*v + m[4]), Y: driver.Points(m[1]*u + m[3]*v + m[5])},
			TexCoord: driver.Point{X: driver.Points(x0 + u*(x1-x0)), Y: driver.Points(y0 + v*(y1-y0))}, Color: c}
	}
	a, b, c2, d := at(0, 0), at(1, 0), at(1, 1), at(0, 1)
	return []driver.CanvasVertex{a, b, c2, a, c2, d}
}

func turned(x, y, w, h, angle float64) [6]float64 {
	sin, cos := math.Sincos(angle)
	return [6]float64{w * cos, w * sin, -h * sin, h * cos, x - (w*cos-h*sin)/2, y - (w*sin+h*cos)/2}
}

// quadLevels is how far, in levels of 255 a channel, a quad played as an image may lie from the raster more than a pixel inside its edges. Most channels are equal or one apart; the rest is the browser's sampling, which is coarser than the raster's.
const quadLevels = 8

// edgeLevels is how far it may lie, within a pixel of its edges, from the range of the raster's pixels around it. Only quads a few pixels wide pass quadLevels there.
const edgeLevels = 20

// TestQuadsMatchTheRaster holds quads played as images to canvasmesh's raster of the same mesh, which a triangle beside the canvas makes the player take. Inside its edges a quad is within quadLevels of the raster, and at them, where the browser smooths what the raster cuts hard, it is within edgeLevels of the range of the raster's pixels around it.
func TestQuadsMatchTheRaster(t *testing.T) {
	s, _ := canvasZoomSurface(t)
	s.EnableCanvasImages()
	s.EnableCanvasVertices()
	src := meshSprite()
	writes := meshWrites(t)
	draws := canvasDraws(t)
	beside := []driver.CanvasVertex{{Position: driver.Point{X: 5000}}, {Position: driver.Point{X: 5010}}, {Position: driver.Point{X: 5000, Y: 10}}}
	quads := func(w, h, crop, step float64, colors ...driver.Color) []driver.CanvasVertex {
		var v []driver.CanvasVertex
		for i := range 12 {
			x, y := 30+step*float64(i%4), 30+step*float64(i/4)
			v = append(v, spriteQuad(turned(x, y, w, h, float64(i)*.37+.1), crop, crop, 16-crop, 16-crop, colors[i%len(colors)])...)
		}
		return v
	}
	orange, faint := driver.RGB(0xff8040), driver.RGBA(0x40a0ff, .4)
	skewed := func() (v []driver.CanvasVertex) {
		for i := range 12 {
			f := float64(i)
			v = append(v, spriteQuad([6]float64{24, 3 + f, 9 - f, 20, 20 + 40*float64(i%4), 15 + 40*float64(i/4)}, 0, 0, 16, 16, 0)...)
		}
		return v
	}
	// The second triangle runs the other way round, and the image lies turned a quarter in it, as packed atlases hold some frames.
	packed := spriteQuad([6]float64{0, 40, -40, 0, 100, 50}, 0, 0, 16, 16, driver.RGB(0xffffff))
	packed[4], packed[5], packed[0].Color = packed[5], packed[4], 0
	for _, tc := range []struct {
		name    string
		v       []driver.CanvasVertex
		setup   func(*driver.Drawing)
		skipped int
		gather  bool
	}{
		{name: "at the image's size", v: quads(8, 8, 0, 40, 0)},
		{name: "double", v: quads(16, 16, 0, 40, 0)},
		{name: "fourfold", v: quads(30, 30, 0, 45, 0)},
		{name: "half", v: quads(4, 4, 0, 40, 0)},
		{name: "quarter", v: quads(2, 2, 0, 40, 0)},
		{name: "part of the image", v: quads(20, 20, 4, 40, 0)},
		{name: "mirrored", v: quads(-16, 16, 0, 40, 0)},
		{name: "upside down", v: quads(16, -16, 0, 40, 0)},
		{name: "skewed", v: skewed()},
		{name: "packed", v: packed},
		{name: "tinted", v: quads(16, 16, 0, 40, orange, 0, faint, driver.RGB(0xffffff))},
		{name: "transparent", v: quads(16, 16, 0, 40, driver.RGBA(0xff0000, 0), 0), skipped: 6},
		{name: "overlapping", v: quads(30, 30, 0, 14, orange, faint, 0)},
		{name: "rotated canvas", v: quads(16, 16, 0, 40, orange, 0), setup: func(d *driver.Drawing) { d.Translate(60, -20).Rotate(.4) }},
		{name: "mirrored canvas", v: quads(16, 16, 0, 40, 0), setup: func(d *driver.Drawing) { d.Translate(190, 10).Scale(-1.1, .9) }},
		{name: "added", v: quads(30, 30, 0, 14, orange, faint, 0), setup: func(d *driver.Drawing) { d.SetComposite(driver.CompositeLighter) }, gather: true},
		{name: "faded", v: quads(30, 30, 0, 14, orange, faint, 0), setup: func(d *driver.Drawing) { d.SetAlpha(.5) }, gather: true},
		{name: "shadowed", v: quads(30, 30, 0, 14, orange, faint, 0), setup: func(d *driver.Drawing) { d.SetShadow(driver.RGBA(0x000000, .5), 30, 20, 0) }, gather: true},
		{name: "cleared around", v: quads(30, 30, 0, 14, orange, 0), setup: func(d *driver.Drawing) { d.SetComposite(driver.CompositeSourceIn) }, gather: true},
		{name: "one faded", v: quads(30, 30, 0, 14, orange)[:6], setup: func(d *driver.Drawing) { d.SetAlpha(.5) }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			play := func(v []driver.CanvasVertex, m [6]float64, setup func(*driver.Drawing)) *goimage.RGBA {
				moved := make([]driver.CanvasVertex, len(v))
				for i, p := range v {
					x, y := float64(p.Position.X), float64(p.Position.Y)
					p.Position = driver.Point{X: driver.Points(m[0]*x + m[2]*y + m[4]), Y: driver.Points(m[1]*x + m[3]*y + m[5])}
					moved[i] = p
				}
				img := playMesh(s, 0, 0, 400, 300, func(d *driver.Drawing) {
					if setup != nil {
						setup(d)
					}
					d.DrawVertices(src, moved)
				})
				// A canvas gives its pixels with straight alpha, which magnifies what lies under little of it.
				for i := 0; i < len(img.Pix); i += 4 {
					for k := range 3 {
						img.Pix[i+k] = uint8((int(img.Pix[i+k])*int(img.Pix[i+3]) + 127) / 255)
					}
				}
				return img
			}
			// The browser would resample the raster of a turned canvas, so its mesh is turned instead.
			m, setup := [6]float64{1, 0, 0, 1, 0, 0}, tc.setup
			switch tc.name {
			case "rotated canvas":
				sin, cos := math.Sincos(.4)
				m, setup = [6]float64{cos, sin, -sin, cos, 60, -20}, nil
			case "mirrored canvas":
				m, setup = [6]float64{-1.1, 0, 0, .9, 190, 10}, nil
			}
			mesh := append(slices.Clone(tc.v), beside...)
			want := play(mesh, m, setup)
			if len(writes()) == 0 {
				t.Fatal("the reference is no raster")
			}
			play(tc.v, [6]float64{1, 0, 0, 1, 0, 0}, tc.setup)
			writes()
			draws()
			got := play(tc.v, [6]float64{1, 0, 0, 1, 0, 0}, tc.setup)
			if n := len(writes()); n != 0 {
				t.Errorf("wrote pixels %d times, want none once the tints are made", n)
			}
			n := len(tc.v)/6 - tc.skipped
			if tc.gather {
				n++
			}
			if d := draws(); d != n {
				t.Errorf("drew %d images, want %d", d, n)
			}

			inside, atEdge := 0, 0
			for y := range 300 {
				for x := range 400 {
					near := math.Inf(1)
					for i := 0; i < len(tc.v); i += 6 {
						q := tc.v[i : i+6]
						loop := [4]driver.Point{q[0].Position, q[1].Position, q[2].Position, q[5].Position}
						if tc.name == "packed" {
							loop[3] = q[4].Position
						}
						for k := range 2 * len(loop) {
							// A shadow has the edges of what casts it.
							px, py := float64(x)/2+.25, float64(y)/2+.25
							if k >= len(loop) {
								if tc.name != "shadowed" {
									break
								}
								px, py = px-30, py-20
							}
							k %= len(loop)
							a, b := loop[k], loop[(k+1)%4]
							near = min(near, segment(px, py,
								m[0]*float64(a.X)+m[2]*float64(a.Y)+m[4], m[1]*float64(a.X)+m[3]*float64(a.Y)+m[5],
								m[0]*float64(b.X)+m[2]*float64(b.Y)+m[4], m[1]*float64(b.X)+m[3]*float64(b.Y)+m[5])*2)
						}
					}
					for k := range 4 {
						at := want.PixOffset(x, y) + k
						lo, hi := int(want.Pix[at]), int(want.Pix[at])
						if near <= 1 {
							for dy := max(y-1, 0); dy <= min(y+1, 299); dy++ {
								for dx := max(x-1, 0); dx <= min(x+1, 399); dx++ {
									v := int(want.Pix[want.PixOffset(dx, dy)+k])
									lo, hi = min(lo, v), max(hi, v)
								}
							}
						}
						off := max(int(got.Pix[at])-hi, lo-int(got.Pix[at]), 0)
						if near <= 1 {
							atEdge = max(atEdge, off)
						} else {
							inside = max(inside, off)
						}
					}
				}
			}
			if inside > quadLevels {
				t.Errorf("up to %d levels from the raster inside the edges, want at most %d", inside, quadLevels)
			}
			if atEdge > edgeLevels {
				t.Errorf("up to %d levels from the raster's pixels around the edges, want at most %d", atEdge, edgeLevels)
			}
		})
	}
}

// TestMeshesThatAreNoQuadsRaster holds what images would show another way to the raster.
func TestMeshesThatAreNoQuadsRaster(t *testing.T) {
	s, _ := canvasZoomSurface(t)
	s.EnableCanvasImages()
	s.EnableCanvasVertices()
	src := meshSprite()
	writes := meshWrites(t)
	upright := func(x, y, w, h float64) [6]float64 { return [6]float64{w, 0, 0, h, x, y} }
	one := spriteQuad(turned(50, 50, 20, 20, .3), 0, 0, 16, 16, 0)
	edit := func(f func([]driver.CanvasVertex)) []driver.CanvasVertex {
		v := slices.Clone(one)
		f(v)
		return v
	}
	var tiles, tints []driver.CanvasVertex
	for i := range 6 {
		tiles = append(tiles, spriteQuad(turned(50+20*math.Cos(.3)*float64(i), 50+20*math.Sin(.3)*float64(i), 20, 20, .3), 0, 0, 16, 16, 0)...)
	}
	for i := range 65 {
		tints = append(tints, spriteQuad(turned(20+float64(i%13)*14, 20+float64(i/13)*14, 8, 8, float64(i)), 0, 0, 16, 16, driver.RGB(uint32(i+1)))...)
	}
	sized := src
	sized.Size = driver.Size{Width: 8, Height: 8}
	for _, tc := range []struct {
		name  string
		src   driver.ImageSource
		v     []driver.CanvasVertex
		sharp bool
	}{
		{name: "tiles that share edges", v: tiles},
		{name: "tiles of two sizes", v: append(spriteQuad(upright(20, 20.3, 40, 40), 0, 0, 16, 16, 0), spriteQuad(upright(60, 30.3, 20, 20), 0, 0, 16, 16, 0)...)},
		{name: "a color for each corner", v: edit(func(v []driver.CanvasVertex) { v[1].Color = driver.RGB(0xff0000) })},
		{name: "perspective", v: edit(func(v []driver.CanvasVertex) { v[2].Position.X += 4; v[4].Position.X += 4 })},
		{name: "turned in the image", v: edit(func(v []driver.CanvasVertex) { v[1].TexCoord.Y = 3 })},
		{name: "past the image", v: spriteQuad(turned(50, 50, 20, 20, .3), 0, 0, 20, 16, 0)},
		{name: "a texel's line", v: spriteQuad(turned(50, 50, 20, 20, .3), 4, 0, 4, 16, 0)},
		{name: "two halves of one side", v: edit(func(v []driver.CanvasVertex) { v[5] = v[1]; v[3], v[4] = v[0], v[2] })},
		{name: "one triangle", v: one[:3]},
		{name: "many tints", v: tints},
		{name: "sized pixels", src: sized, v: spriteQuad(turned(50, 50, 20, 20, .3), 0, 0, 8, 8, 0)},
		{name: "unsmoothed", v: one, sharp: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if tc.src.Pixels == nil {
				tc.src = src
			}
			play := func() []int {
				playMesh(s, 0, 0, 400, 300, func(d *driver.Drawing) { d.SetImageSmoothing(!tc.sharp).DrawVertices(tc.src, tc.v) })
				return writes()
			}
			play()
			if got := play(); len(got) != 1 {
				t.Errorf("wrote pixels %d times, want the raster's once", len(got))
			}
		})
	}
}

// emitter returns frame's vertices of n particles thrown from the middle of w by h points: turning, growing and fading quads of 16 points in three tints, some past the edges, as nsgo-game's emitters send them.
func emitter(n, frame int, w, h float64) []driver.CanvasVertex {
	v := make([]driver.CanvasVertex, 0, n*6)
	for i := range n {
		f := float64(i)
		age := math.Mod(f/float64(n)+float64(frame)/90, 1)
		far := age * (.3 + .4*math.Mod(f*.618, 1)) * w
		size := 16 * (.5 + age)
		c := driver.RGBA([]uint32{0xffffff, 0xffc040, 0xff6020}[i%3], float32(1-age))
		v = append(v, spriteQuad(turned(w/2+far*math.Cos(f*2.4), h/2+far*math.Sin(f*2.4), size, size, f+4*age), 0, 0, 16, 16, c)...)
	}
	return v
}

// TestEmitterWritesNoPixels plays an emitter's frames, over the canvas and added to it, which take no raster once its tints are made.
func TestEmitterWritesNoPixels(t *testing.T) {
	s, _ := canvasZoomSurface(t)
	s.EnableCanvasImages()
	s.EnableCanvasVertices()
	src := meshSprite()
	writes := meshWrites(t)
	for _, mode := range []driver.CompositeOp{driver.CompositeSourceOver, driver.CompositeLighter} {
		for frame := range 8 {
			playMesh(s, 0, 0, 800, 600, func(d *driver.Drawing) {
				d.SetComposite(mode).DrawVertices(src, emitter(300, frame, 400, 300))
			})
			if n := len(writes()); frame > 0 && n > 0 {
				t.Errorf("%v: frame %d wrote pixels %d times", mode, frame, n)
			}
		}
	}
}

// segment returns the distance from x, y to the segment from ax, ay to bx, by.
func segment(x, y, ax, ay, bx, by float64) float64 {
	dx, dy := bx-ax, by-ay
	u := min(max(((x-ax)*dx+(y-ay)*dy)/(dx*dx+dy*dy), 0), 1)
	return math.Hypot(x-ax-u*dx, y-ay-u*dy)
}

// canvasDraws wraps the 2D contexts' drawImage and returns how often it ran since the last call.
func canvasDraws(t *testing.T) func() int {
	t.Helper()
	rig := js.Global().Get("Function").New(`
		const proto = CanvasRenderingContext2D.prototype, draw = proto.drawImage, rig = { n: 0, restore() { proto.drawImage = draw } };
		proto.drawImage = function () { rig.n++; return draw.apply(this, arguments) };
		return rig;
	`).Invoke()
	t.Cleanup(func() { rig.Call("restore") })
	return func() int {
		n := rig.Get("n").Int()
		rig.Set("n", 0)
		return n
	}
}
