// Package canvasshade lays out the GPU pass of a canvas op that shades
// with a program (driver.DrawShader, or an image op under SetShader), for
// the backends whose canvases draw on the CPU: each renders the pass's
// triangles into a transparent texture of its own, source over, and
// draws the texture into the canvas at the pass's bounds, in the target's
// pixels, under the canvas's clip, alpha and operator.
//
// The program's dst and pos are what the vertices carry rather than the
// pixel's place in the texture: a DrawShader's rectangle in its own
// points, or the point of the image an image op draws, so a rotated or
// scaled op shades its own space. The pass's color is the program's,
// premultiplied, times the vertex's color: a sprite's alpha, a mesh
// vertex's color or a tint.
package canvasshade

import (
	"image"
	"math"
	"slices"

	"github.com/nsgo-dev/nsgo/internal/driver"
	"github.com/nsgo-dev/nsgo/internal/platform/canvasdither"
)

// Affine maps canvas points to the target's pixels, as the web's
// transform(a, b, c, d, e, f): (x, y) to (A*x + C*y + E, B*x + D*y + F).
type Affine struct{ A, B, C, D, E, F float64 }

// Apply maps the point x, y.
func (m Affine) Apply(x, y float64) (float64, float64) {
	return m.A*x + m.C*y + m.E, m.B*x + m.D*y + m.F
}

// Then returns m after n: n maps first.
func (m Affine) Then(n Affine) Affine {
	return Affine{
		A: m.A*n.A + m.C*n.B, B: m.B*n.A + m.D*n.B,
		C: m.A*n.C + m.C*n.D, D: m.B*n.C + m.D*n.D,
		E: m.A*n.E + m.C*n.F + m.E, F: m.B*n.E + m.D*n.F + m.F,
	}
}

// Invert returns the inverse of m, the identity when m has none.
func (m Affine) Invert() Affine {
	det := m.A*m.D - m.B*m.C
	if det == 0 || math.IsNaN(det) || math.IsInf(det, 0) {
		return Affine{A: 1, D: 1}
	}
	return Affine{A: m.D / det, B: -m.B / det, C: -m.C / det, D: m.A / det,
		E: (m.C*m.F - m.D*m.E) / det, F: (m.B*m.E - m.A*m.F) / det}
}

// scale is how many pixels a point covers under m, the square root of its
// area's stretch.
func (m Affine) scale() float64 { return math.Sqrt(math.Abs(m.A*m.D - m.B*m.C)) }

// Image is the size of the image an image op draws, in its points and in
// its pixels.
type Image struct{ W, H, PixelsW, PixelsH float64 }

// Vertex is a corner of a triangle of a pass: X, Y in the pass's pixels
// from its top left corner, what the program's dst and pos interpolate,
// and the premultiplied color its color is multiplied by.
type Vertex struct {
	X, Y       float32
	DstX, DstY float32
	PosX, PosY float32
	R, G, B, A float32
}

// Floats is how many floats Pack writes for a vertex: its position in
// clip space, dst, pos and color.
const Floats = 10

// Pass is what a backend renders for one op.
type Pass struct {
	// Bounds is where the pass's texture goes, in the target's pixels.
	Bounds image.Rectangle
	// Vertices are triangles, three vertices each.
	Vertices []Vertex
	// Size and Scale are what the program's rectSize and pixelScale
	// return.
	Size  [2]float64
	Scale float64
	// Images are what the program reads as image0 on: an image op's
	// image first, then the shader's own.
	Images []driver.ImageSource
	// Shader is the op's.
	Shader *driver.Shader
}

// HasImage reports whether texture slot i has a source to load. An empty
// slot, even between images, stays transparent with a size of zero.
func (p *Pass) HasImage(i int) bool {
	return i < len(p.Images) && !p.Images[i].Empty()
}

// Shades reports whether op shades with a program a backend can run: a
// DrawShader, or an image op with a shader.
func Shades(d *driver.Drawing, op *driver.DrawOp) bool {
	s := driver.PaintShader(op.Shader)
	if s == nil || s.Program == nil || s.Program.IR == nil {
		return false
	}
	switch op.Kind {
	case driver.DrawShader:
		return true
	case driver.DrawImage, driver.DrawAtlas, driver.DrawVertices:
		return d.Image(op) != nil
	}
	return false
}

// Program is what a backend compiles for a pass: a program, and whether its
// colors are dithered.
type Program struct {
	*driver.ShaderProgram
	Dither bool
}

// ProgramOf returns the program op, which Shades, runs.
func ProgramOf(op *driver.DrawOp) Program {
	return Program{driver.PaintShader(op.Shader).Program, op.Dither()}
}

// maxSide is the longest side of a pass's texture: what every backend's
// GPU takes.
const maxSide = 8192

// Plan lays out op under m, within clip, the target's pixels the canvas
// may change; img is the size of an image op's image. It reports false
// when op shades nothing there.
func Plan(d *driver.Drawing, op *driver.DrawOp, m Affine, clip image.Rectangle, img Image) (Pass, bool) {
	if !Shades(d, op) {
		return Pass{}, false
	}
	return plan(d, op, m, clip, img, driver.PaintShader(op.Shader))
}

// PlanImage lays out a DrawImage, DrawAtlas, or DrawVertices op under m within clip for direct GPU textured rendering (such as GPU-compressed textures) without requiring an active ShaderPaint.
func PlanImage(d *driver.Drawing, op *driver.DrawOp, m Affine, clip image.Rectangle, img Image) (Pass, bool) {
	switch op.Kind {
	case driver.DrawImage, driver.DrawAtlas, driver.DrawVertices:
		if d.Image(op) == nil {
			return Pass{}, false
		}
		return plan(d, op, m, clip, img, nil)
	default:
		return Pass{}, false
	}
}

func plan(d *driver.Drawing, op *driver.DrawOp, m Affine, clip image.Rectangle, img Image, shader *driver.Shader) (Pass, bool) {
	p := Pass{Shader: shader}
	var pts []Vertex // X, Y already mapped by m into target pixels
	x0, y0 := math.Inf(1), math.Inf(1)
	x1, y1 := math.Inf(-1), math.Inf(-1)
	addQuad := func(
		cx00, cy00, cx10, cy10, cx01, cy01, cx11, cy11 float64,
		u0, v0, u1, v1 float64,
		dx0, dy0, dx1, dy1 float64,
		c [4]float32,
	) {
		mx00, my00 := m.Apply(cx00, cy00)
		mx10, my10 := m.Apply(cx10, cy10)
		mx01, my01 := m.Apply(cx01, cy01)
		mx11, my11 := m.Apply(cx11, cy11)
		x0 = min(x0, mx00, mx10, mx01, mx11)
		y0 = min(y0, my00, my10, my01, my11)
		x1 = max(x1, mx00, mx10, mx01, mx11)
		y1 = max(y1, my00, my10, my01, my11)
		fu0, fv0, fu1, fv1 := float32(u0), float32(v0), float32(u1), float32(v1)
		fdx0, fdy0, fdx1, fdy1 := float32(dx0), float32(dy0), float32(dx1), float32(dy1)
		v00 := Vertex{X: float32(mx00), Y: float32(my00), DstX: fdx0, DstY: fdy0, PosX: fu0, PosY: fv0, R: c[0], G: c[1], B: c[2], A: c[3]}
		v10 := Vertex{X: float32(mx10), Y: float32(my10), DstX: fdx1, DstY: fdy0, PosX: fu1, PosY: fv0, R: c[0], G: c[1], B: c[2], A: c[3]}
		v01 := Vertex{X: float32(mx01), Y: float32(my01), DstX: fdx0, DstY: fdy1, PosX: fu0, PosY: fv1, R: c[0], G: c[1], B: c[2], A: c[3]}
		v11 := Vertex{X: float32(mx11), Y: float32(my11), DstX: fdx1, DstY: fdy1, PosX: fu1, PosY: fv1, R: c[0], G: c[1], B: c[2], A: c[3]}
		pts = append(pts, v00, v10, v01, v10, v11, v01)
	}
	white := [4]float32{1, 1, 1, 1}
	f := func(v float32) float64 { return float64(v) }
	if op.Kind == driver.DrawShader {
		p.Images = p.Shader.Images
		w, h := f(op.W), f(op.H)
		p.Size, p.Scale = [2]float64{w, h}, m.scale()
		x, y := f(op.X), f(op.Y)
		pts = make([]Vertex, 0, 6)
		addQuad(x, y, x+w, y, x, y+h, x+w, y+h, 0, 0, w, h, 0, 0, w*p.Scale, h*p.Scale, white)
	} else {
		src := d.Image(op)
		if src == nil || img.W <= 0 || img.H <= 0 || img.PixelsW <= 0 || img.PixelsH <= 0 {
			return Pass{}, false
		}
		if p.Shader != nil {
			p.Images = append([]driver.ImageSource{*src}, p.Shader.Images...)
		} else {
			p.Images = []driver.ImageSource{*src}
		}
		p.Size, p.Scale = [2]float64{img.W, img.H}, img.PixelsW/img.W
		kx, ky := img.PixelsW/img.W, img.PixelsH/img.H
		switch op.Kind {
		case driver.DrawImage:
			sx, sy, sw, sh := f(op.X1), f(op.Y1), f(op.X2), f(op.Y2)
			if sw == 0 && sh == 0 {
				sx, sy, sw, sh = 0, 0, img.W, img.H
			}
			w, h := f(op.W), f(op.H)
			if w == 0 && h == 0 {
				w, h = img.W, img.H
			}
			if sw == 0 || sh == 0 {
				return Pass{}, false
			}
			x, y := f(op.X), f(op.Y)
			c := white
			if op.Tinted() {
				c = premultiplied(op.Color)
			}
			pts = make([]Vertex, 0, 6)
			u1, v1 := sx+sw, sy+sh
			addQuad(x, y, x+w, y, x, y+h, x+w, y+h, sx, sy, u1, v1, sx*kx, sy*ky, u1*kx, v1*ky, c)
		case driver.DrawAtlas:
			sprites := d.AtlasSprites(op)
			if len(sprites) == 0 {
				return Pass{}, false
			}
			pts = make([]Vertex, 0, 6*len(sprites))
			for i := range sprites {
				s := &sprites[i]
				if s.Color != 0 && s.Color&0xff == 0 {
					continue
				}
				r, t := s.Rect, s.Transform
				ox, oy := float64(r.Origin.X), float64(r.Origin.Y)
				sw, sh := float64(r.Size.Width), float64(r.Size.Height)
				a, b, cc, dd, tx, ty := f(t.A), f(t.B), f(t.C), f(t.D), f(t.TX), f(t.TY)
				c := white
				if s.Color != 0 {
					c = premultiplied(s.Color)
				}
				u1, v1 := ox+sw, oy+sh
				addQuad(
					tx, ty,
					a*sw+tx, b*sw+ty,
					cc*sh+tx, dd*sh+ty,
					a*sw+cc*sh+tx, b*sw+dd*sh+ty,
					ox, oy, u1, v1,
					ox*kx, oy*ky, u1*kx, v1*ky,
					c,
				)
			}
		case driver.DrawVertices:
			vertices := d.MeshVertices(op)
			if len(vertices) == 0 {
				return Pass{}, false
			}
			pts = make([]Vertex, 0, len(vertices))
			for i := range vertices {
				v := &vertices[i]
				u, w := float64(v.TexCoord.X), float64(v.TexCoord.Y)
				c := white
				if v.Color != 0 {
					c = premultiplied(v.Color)
				}
				mx, my := m.Apply(float64(v.Position.X), float64(v.Position.Y))
				x0, y0, x1, y1 = min(x0, mx), min(y0, my), max(x1, mx), max(y1, my)
				pts = append(pts, Vertex{X: float32(mx), Y: float32(my), DstX: float32(u * kx), DstY: float32(w * ky),
					PosX: float32(u), PosY: float32(w), R: c[0], G: c[1], B: c[2], A: c[3]})
			}
		}
	}
	if len(pts) < 3 {
		return Pass{}, false
	}
	if math.IsNaN(x0+y0+x1+y1) || math.IsInf(x0+y0+x1+y1, 0) {
		return Pass{}, false
	}
	b := image.Rect(int(math.Floor(x0)), int(math.Floor(y0)), int(math.Ceil(x1)), int(math.Ceil(y1))).Intersect(clip)
	if b.Empty() {
		return Pass{}, false
	}
	if op.Dither() && shader != nil {
		// The program's stage reads the pattern at the pass's own pixels,
		// from its top or, as WebGL does, its bottom.
		b = canvasdither.Align(b)
	}
	if b.Dx() > maxSide {
		b.Max.X = b.Min.X + maxSide
	}
	if b.Dy() > maxSide {
		b.Max.Y = b.Min.Y + maxSide
	}
	minX, minY := float32(b.Min.X), float32(b.Min.Y)
	for i := range pts {
		pts[i].X -= minX
		pts[i].Y -= minY
	}
	p.Bounds, p.Vertices = b, pts
	return p, true
}

// Fade takes the alpha a dithered op draws with into its pass and returns what
// is left for the player to draw the pass with: a pass faded after it was
// dithered would be rounded again, to steps. Sprites and triangles, which may
// overlap, still fade as one image.
func (p *Pass) Fade(op *driver.DrawOp, alpha float64) float64 {
	if !op.Dither() || op.Kind != driver.DrawShader && op.Kind != driver.DrawImage {
		return alpha
	}
	p.FadeEach(alpha)
	return 1
}

// FadeEach fades each of the pass's sprites or triangles by alpha, which then show through each other.
func (p *Pass) FadeEach(alpha float64) {
	a := float32(alpha)
	for i := range p.Vertices {
		v := &p.Vertices[i]
		v.R, v.G, v.B, v.A = v.R*a, v.G*a, v.B*a, v.A*a
	}
}

// premultiplied returns c's components from 0 to 1, premultiplied.
func premultiplied(c driver.Color) [4]float32 {
	r, g, b, a := c.Components()
	return [4]float32{float32(r * a), float32(g * a), float32(b * a), float32(a)}
}

// Pack appends the pass's vertices to buf as Floats floats each: the
// position in clip space, y up as Metal, Direct3D and OpenGL take it, or
// down when flipY is set, for a texture OpenGL reads bottom row first;
// then dst, pos and the color.
func (p *Pass) Pack(buf []float32, flipY bool) []float32 {
	n := len(p.Vertices)
	if n == 0 {
		return buf
	}
	start := len(buf)
	buf = slices.Grow(buf, n*Floats)
	buf = buf[:start+n*Floats]
	dst := buf[start:]
	invW := float32(2) / float32(p.Bounds.Dx())
	invH := float32(2) / float32(p.Bounds.Dy())
	if flipY {
		for i := range p.Vertices {
			v := &p.Vertices[i]
			o := dst[:Floats]
			_ = o[Floats-1]
			o[0] = v.X*invW - 1
			o[1] = v.Y*invH - 1
			o[2] = v.DstX
			o[3] = v.DstY
			o[4] = v.PosX
			o[5] = v.PosY
			o[6] = v.R
			o[7] = v.G
			o[8] = v.B
			o[9] = v.A
			dst = dst[Floats:]
		}
	} else {
		for i := range p.Vertices {
			v := &p.Vertices[i]
			o := dst[:Floats]
			_ = o[Floats-1]
			o[0] = v.X*invW - 1
			o[1] = 1 - v.Y*invH
			o[2] = v.DstX
			o[3] = v.DstY
			o[4] = v.PosX
			o[5] = v.PosY
			o[6] = v.R
			o[7] = v.G
			o[8] = v.B
			o[9] = v.A
			dst = dst[Floats:]
		}
	}
	return buf
}

// Lanes returns the lanes of the program's uniforms: the bridge's, which
// are rectSize, pixelScale and the size in pixels of each of the textures
// images the program reads (size), then the shader's own.
func (p *Pass) Lanes(textures int, size func(i int) (w, h float64)) []float64 {
	lanes := make([]float64, 3+2*textures, 3+2*textures+len(p.Shader.Lanes))
	lanes[0], lanes[1], lanes[2] = p.Size[0], p.Size[1], p.Scale
	for i := range textures {
		lanes[3+2*i], lanes[4+2*i] = size(i)
	}
	return append(lanes, p.Shader.Lanes...)
}
