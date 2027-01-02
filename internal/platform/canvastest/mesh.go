package canvastest

import (
	"fmt"
	"image"
	"image/color"
	"math"

	"github.com/nsgo-dev/nsgo/internal/driver"
)

// The mesh pictures' size in points.
const MeshWidth, MeshHeight = 200, 150

// MeshPicture is a drawing whose meshes reach past the canvas on every side, or past a clip inside it.
type MeshPicture struct {
	Name string
	// Resampled reports that the context rotates or skews the meshes, so a player that cuts its raster to what shows may round a pixel apart from one that does not. The others show the same bytes.
	Resampled bool
	Drawing   *driver.Drawing
}

// MeshPictures are drawings to play twice, once with whole rasters.
func MeshPictures(text driver.TextEngine) []MeshPicture {
	src := meshSprite()
	mesh := func(d *driver.Drawing) {
		var v []driver.CanvasVertex
		for i := range 40 {
			f := float64(i)
			v = append(v, meshQuad(100+190*math.Cos(f*2.4)*f/40, 75+170*math.Sin(f*2.4)*f/40, 20+f, f)...)
		}
		d.DrawVertices(src, v)
	}
	composite := func(op driver.CompositeOp) func(*driver.Drawing) {
		return func(d *driver.Drawing) {
			d.Save().BeginPath().Rect(30, 20, 90, 70).Clip().SetComposite(op)
			mesh(d)
			d.Restore()
		}
	}
	// The mesh of a quad beside the canvas, which clears it under some operators.
	beside := func(op driver.CompositeOp) func(*driver.Drawing) {
		return func(d *driver.Drawing) {
			d.Save().BeginPath().Rect(30, 20, 90, 70).Clip().SetComposite(op)
			d.DrawVertices(src, meshQuad(400, 75, 30, .2)).Restore()
		}
	}
	var out []MeshPicture
	for _, p := range []struct {
		name      string
		resampled bool
		draw      func(*driver.Drawing)
	}{
		{"plain", false, mesh},
		{"fraction", false, func(d *driver.Drawing) { d.Translate(.3, .7).Scale(1.1, .9); mesh(d) }},
		{"stretched", false, func(d *driver.Drawing) { d.Translate(-20, 60).Scale(1.37, .23); mesh(d) }},
		{"mirrored", false, func(d *driver.Drawing) { d.Translate(200, 0).Scale(-1, 1); mesh(d) }},
		{"flipped", false, func(d *driver.Drawing) { d.Translate(10.2, 190).Scale(.8, -1.3); mesh(d) }},
		{"nearest", false, func(d *driver.Drawing) { d.SetImageSmoothing(false).Scale(1.1, .9); mesh(d) }},
		{"faded", false, func(d *driver.Drawing) { d.SetAlpha(.4); mesh(d) }},
		{"clipped", false, func(d *driver.Drawing) {
			d.Save().BeginPath().RoundRect(30.3, 20.6, 90, 70, 12).Clip()
			mesh(d)
			d.Restore().Translate(120, 90).Scale(.3, .3)
			mesh(d)
		}},
		{"clipped twice", false, func(d *driver.Drawing) {
			d.Save().BeginPath().Ellipse(100, 75, 80, 40).Clip().BeginPath().Rect(90.5, 0, 60, 90).Clip()
			mesh(d)
			d.Restore()
		}},
		{"rotated clip", false, func(d *driver.Drawing) {
			d.Save().Rotate(.3).BeginPath().Rect(40, 10, 90, 40).Clip().Rotate(-.3)
			mesh(d)
			d.Restore()
		}},
		{"shadow", false, func(d *driver.Drawing) { d.SetShadow(driver.RGBA(0x000000, .6), 90, 75, 6); mesh(d) }},
		{"shadow in a clip", false, func(d *driver.Drawing) {
			d.Save().BeginPath().Rect(60, 40, 50, 50).Clip().SetShadow(driver.RGBA(0x000000, .6), -55, 30, 12)
			mesh(d)
			d.Restore()
		}},
		{"added", false, composite(driver.CompositeLighter)},
		{"in", false, composite(driver.CompositeSourceIn)},
		{"copied", false, composite(driver.CompositeCopy)},
		{"beside", false, beside(driver.CompositeSourceOver)},
		{"beside, in", false, beside(driver.CompositeSourceIn)},
		{"beside, kept in", false, beside(driver.CompositeDestinationIn)},
		{"beside, out", false, beside(driver.CompositeSourceOut)},
		{"beside, atop", false, beside(driver.CompositeDestinationAtop)},
		{"beside, copied", false, beside(driver.CompositeCopy)},
		{"rotated", true, func(d *driver.Drawing) { d.Translate(100, 75).Rotate(.4).Translate(-100, -75); mesh(d) }},
		{"skewed", true, func(d *driver.Drawing) { d.Transform(1, .2, .3, .8, -20, 0); mesh(d) }},
		{"rotated in a clip", true, func(d *driver.Drawing) {
			d.Save().BeginPath().RoundRect(30.3, 20.6, 90, 70, 12).Clip().Rotate(1.2).Translate(0, -90)
			mesh(d)
			d.Restore()
		}},
	} {
		d := driver.NewDrawing(text).SetFillColor(driver.RGB(0xc0d0e0)).FillRect(0, 0, MeshWidth, MeshHeight)
		p.draw(d)
		out = append(out, MeshPicture{p.name, p.resampled, d})
	}
	return out
}

// Compare returns how got, m drawn by a player that cuts its rasters to what shows, differs from want, drawn with whole ones, or "". Resampled pixels may lie apart levels apart.
func (m *MeshPicture) Compare(want, got *image.RGBA, apart int) string {
	if !m.Resampled {
		apart = 0
	}
	most, count, first := 0, 0, 0
	for i := range want.Pix {
		if d := max(int(got.Pix[i])-int(want.Pix[i]), int(want.Pix[i])-int(got.Pix[i])); d > 0 {
			if count == 0 {
				first = i
			}
			most, count = max(most, d), count+1
		}
	}
	if most <= apart {
		return ""
	}
	at := want.Rect.Min.Add(image.Pt(first%want.Stride/4, first/want.Stride))
	return fmt.Sprintf("%d channels differ from the whole raster's, by up to %d levels, the first at %v", count, most, at)
}

// FineMeshes are drawings of meshes whose whole rasters would pass canvasmesh's cap, by their pixels or by one side alone, and that show black and white stripes of a point each where they are as fine as the canvas (CheckFineMesh).
func FineMeshes(text driver.TextEngine) []*driver.Drawing {
	return []*driver.Drawing{fineMesh(text, 9000, 9000), fineMesh(text, 20000, FineMeshSize)}
}

func fineMesh(text driver.TextEngine, width, height float64) *driver.Drawing {
	stripes := image.NewRGBA(image.Rect(0, 0, 2, 1))
	stripes.Set(0, 0, color.Black)
	stripes.Set(1, 0, color.White)
	src := driver.ImageSource{Pixels: stripes}
	var v []driver.CanvasVertex
	at := func(x, y, u float64) driver.CanvasVertex {
		return driver.CanvasVertex{Position: driver.Point{X: driver.Points(x), Y: driver.Points(y)}, TexCoord: driver.Point{X: driver.Points(u)}}
	}
	quad := func(x, w, h float64) {
		a, b, c, d := at(x, 0, 0), at(x+w, 0, 2), at(x+w, h, 2), at(x, h, 0)
		v = append(v, a, b, c, a, c, d)
	}
	for i := range FineMeshSize / 2 {
		quad(float64(2*i), 2, FineMeshSize)
	}
	quad(FineMeshSize, width, height)
	return driver.NewDrawing(text).SetImageSmoothing(false).DrawVertices(src, v)
}

// FineMeshSize is the size of the fine meshes' canvas in points, a side.
const FineMeshSize = 40

// CheckFineMesh returns what is wrong with a capture of one of FineMeshes at Scale.
func CheckFineMesh(img *image.RGBA) string {
	for y := range FineMeshSize * Scale {
		for x := range FineMeshSize * Scale {
			want := color.RGBA{A: 255}
			if x/Scale%2 == 1 {
				want = color.RGBA{R: 255, G: 255, B: 255, A: 255}
			}
			if got := img.RGBAAt(img.Rect.Min.X+x, img.Rect.Min.Y+y); got != want {
				return fmt.Sprintf("pixel %d,%d is %v, want %v", x, y, got, want)
			}
		}
	}
	return ""
}

// meshSprite is a texture with an edge at every texel and translucent corners.
func meshSprite() driver.ImageSource {
	pixels := image.NewRGBA(image.Rect(0, 0, 16, 16))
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

// MeshFrame is a drawing of meshes that changes every frame, to time a player with on a canvas of MeshFrameWidth by MeshFrameHeight points.
type MeshFrame struct {
	Name string
	Draw func(frame int) *driver.Drawing
}

// The mesh frames' size in points.
const MeshFrameWidth, MeshFrameHeight = 800, 600

// MeshFrames are two quads far apart in one mesh, of which one shows, and a particle emitter of 300 quads that reaches past the canvas, plain and added.
func MeshFrames(text driver.TextEngine) []MeshFrame {
	src := meshSprite()
	quad := func(x, y, w, angle float64, c driver.Color) []driver.CanvasVertex {
		v := meshQuad(x, y, w, angle)
		for i := range v {
			v[i].Color = c
		}
		return v
	}
	const w, h, n = MeshFrameWidth, MeshFrameHeight, 300
	frame := func(op driver.CompositeOp, v []driver.CanvasVertex) *driver.Drawing {
		return driver.NewDrawing(text).SetFillColor(driver.RGB(0x203040)).FillRect(0, 0, w, h).SetComposite(op).DrawVertices(src, v)
	}
	emitter := func(frame int) []driver.CanvasVertex {
		v := make([]driver.CanvasVertex, 0, n*6)
		for i := range n {
			f := float64(i)
			age := math.Mod(f/n+float64(frame)/90, 1)
			far := age * (.3 + .4*math.Mod(f*.618, 1)) * w
			c := driver.RGBA([]uint32{0xffffff, 0xffc040, 0xff6020}[i%3], float32(1-age))
			v = append(v, quad(w/2+far*math.Cos(f*2.4), h/2+far*math.Sin(f*2.4), 16*(.5+age), f+4*age, c)...)
		}
		return v
	}
	return []MeshFrame{
		{"two quads", func(f int) *driver.Drawing {
			angle := .3 + .05*float64(f)
			return frame(driver.CompositeSourceOver, append(quad(20, 20, 16, angle, 0), quad(2000, 1200, 16, angle, 0)...))
		}},
		{"emitter", func(f int) *driver.Drawing { return frame(driver.CompositeSourceOver, emitter(f)) }},
		{"emitter added", func(f int) *driver.Drawing { return frame(driver.CompositeLighter, emitter(f)) }},
	}
}
