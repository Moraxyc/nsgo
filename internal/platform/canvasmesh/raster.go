// Package canvasmesh plays triangle meshes for canvas contexts without
// textured vertices. The native player composites the result as one image.
//
// Every product that is added to something goes through an explicit conversion, which rounds it, so arm64 fuses none into a multiply-add and a mesh has the same pixels as on amd64 (#6163). TestMeshMatchesAcrossArchitectures compares them, and internal/moduletest's TestColorMathEmitsNoFusedMultiplyAdd finds a product that lacks one.
package canvasmesh

import (
	"encoding/binary"
	"image"
	"math"
	"math/bits"
	"runtime"
	"sync"
	"sync/atomic"

	"github.com/nsgo-dev/nsgo/internal/driver"
)

// Texture is a read-only premultiplied image, with four bytes per pixel.
type Texture struct {
	Pix                   []byte
	Width, Height, Stride int
	Points                driver.Size
	BGRA                  bool
}

// Target is the zeroed premultiplied pixels Draw draws into, with four bytes per pixel in BGRA order when BGRA is set and RGBA order otherwise. They are the Width by Height pixels from column Left, row Top of a grid whose top left corner is canvas point X, Y and which has ScaleX and ScaleY pixels per point; a part of a grid holds the pixels the whole of it would.
type Target struct {
	Pix                   []byte
	Width, Height, Stride int
	Left, Top             int
	X, Y, ScaleX, ScaleY  float64
	BGRA                  bool
}

// Rect is a rectangle of device pixels, from X0, Y0 to X1, Y1. It is empty unless X0 < X1 and Y0 < Y1.
type Rect struct{ X0, Y0, X1, Y1 float64 }

// Everywhere is the rectangle that leaves nothing out.
func Everywhere() Rect {
	return Rect{math.Inf(-1), math.Inf(-1), math.Inf(1), math.Inf(1)}
}

// Empty reports whether r has no pixels.
func (r Rect) Empty() bool { return !(r.X0 < r.X1 && r.Y0 < r.Y1) }

// Intersect returns the part of r inside o.
func (r Rect) Intersect(o Rect) Rect {
	return Rect{max(r.X0, o.X0), max(r.Y0, o.Y0), min(r.X1, o.X1), min(r.Y1, o.Y1)}
}

// Grow returns r with every edge moved out by n.
func (r Rect) Grow(n float64) Rect { return Rect{r.X0 - n, r.Y0 - n, r.X1 + n, r.Y1 + n} }

const maxSide, maxPixels = 4096, 4 << 20

// maxGrid bounds a grid's side, of which a Target may hold a part, so its columns and rows stay exact.
const maxGrid = 1 << 30

// RGBA uses the pixels of img without copying them.
func RGBA(img *image.RGBA, size driver.Size) Texture {
	if !driver.ValidImageSize(size) {
		size = driver.Size{Width: driver.Points(img.Rect.Dx()), Height: driver.Points(img.Rect.Dy())}
	}
	return Texture{Pix: img.Pix, Width: img.Rect.Dx(), Height: img.Rect.Dy(), Stride: img.Stride, Points: size}
}

// Bounds returns a Target without pixels that spans op's bounds at scale pixels per point, at most 4096 pixels a side and 4M in all. Its Width is zero when op draws nothing.
func Bounds(d *driver.Drawing, op *driver.DrawOp, texture Texture, scale float64) Target {
	w, h := float64(op.W), float64(op.H)
	if len(d.MeshVertices(op)) == 0 || w <= 0 || h <= 0 || math.IsInf(w, 0) || math.IsInf(h, 0) ||
		texture.Width <= 0 || texture.Height <= 0 || texture.Points.Width <= 0 || texture.Points.Height <= 0 {
		return Target{}
	}
	scale = min(scale, maxSide/max(w, h), math.Sqrt(maxPixels/(w*h)))
	if scale <= 0 || math.IsNaN(scale) {
		return Target{}
	}
	pw, ph := int(math.Ceil(w*scale)), int(math.Ceil(h*scale))
	return Target{Width: pw, Height: ph, X: float64(op.X), Y: float64(op.Y), ScaleX: float64(pw) / w, ScaleY: float64(ph) / h}
}

// Device returns a Target without pixels whose pixels are the device's, for a context that maps canvas point x, y to device pixel x*sx+tx, y*sy+ty, so compositing it copies pixels rather than resampling them. When that takes more pixels than Bounds allows, it returns Bounds at the larger scale and false.
func Device(d *driver.Drawing, op *driver.DrawOp, texture Texture, sx, sy, tx, ty float64) (Target, bool) {
	return Visible(d, op, texture, [6]float64{sx, 0, 0, sy, tx, ty}, Everywhere())
}

// Visible returns a Target without pixels that holds the part of op's bounds that shows in view, device pixels of a context that maps canvas point x, y to m[0]*x+m[2]*y+m[4], m[1]*x+m[3]*y+m[5]. Its Width is zero when nothing shows.
//
// Without rotation or skew its pixels are the device's, as Device's, and it reports true. Otherwise, or when that takes more pixels than Bounds allows, they are those Bounds has at the larger scale, a few more than show for the context to resample from, and drawn finer when only what shows fits.
func Visible(d *driver.Drawing, op *driver.DrawOp, texture Texture, m [6]float64, view Rect) (Target, bool) {
	scale := max(math.Hypot(m[0], m[1]), math.Hypot(m[2], m[3]))
	bounds := Bounds(d, op, texture, scale)
	if bounds.Width == 0 || view.Empty() {
		return Target{}, false
	}
	if m[1] == 0 && m[2] == 0 && m[0] != 0 && m[3] != 0 {
		x := spanOf(float64(op.X), float64(op.W), m[0], m[4], view.X0, view.X1)
		y := spanOf(float64(op.Y), float64(op.H), m[3], m[5], view.Y0, view.Y1)
		if x.size <= 0 || y.size <= 0 {
			return Target{}, false
		}
		if x.whole <= maxGrid && y.whole <= maxGrid && x.size <= maxSide && y.size <= maxSide && x.size*y.size <= maxPixels {
			return Target{Width: int(x.size), Height: int(y.size), Left: int(x.from), Top: int(y.from),
				X: x.origin, Y: y.origin, ScaleX: math.Abs(m[0]), ScaleY: math.Abs(m[3])}, true
		}
	}
	whole := Fit(d, op, texture, m, view)
	if whole.Width == 0 {
		return Target{}, false
	}
	return whole.Part(whole.Pixels(m), view), false
}

// Fit returns a Target without pixels that spans op's bounds as Bounds does at the larger scale of m, a context's transform as Visible takes it, for a context that resamples the whole raster or the Part of it that shows. Where Bounds would have to draw coarser than m but what shows in view fits, it is finer than Bounds allows, for Part to cut. Its Width is zero when nothing of the bounds shows.
func Fit(d *driver.Drawing, op *driver.DrawOp, texture Texture, m [6]float64, view Rect) Target {
	scale := max(math.Hypot(m[0], m[1]), math.Hypot(m[2], m[3]))
	bounds := Bounds(d, op, texture, scale)
	if bounds.Width == 0 || view.Empty() {
		return Target{}
	}
	shown, ok := unmap(m, view.Grow(resampled))
	if !ok {
		return bounds
	}
	w, h := float64(op.W), float64(op.H)
	shown = shown.Intersect(Rect{bounds.X, bounds.Y, bounds.X + w, bounds.Y + h})
	// Boxes that meet in the canvas's points may still lie apart in the device's.
	if shown.Empty() || Map(m, shown).Intersect(view.Grow(resampled)).Empty() {
		return Target{}
	}
	if scale <= min(maxSide/max(w, h), math.Sqrt(maxPixels/float64(w*h))) {
		return bounds
	}
	// The bounds pass the cap, so only what shows has to fit: the largest scale at which its sides and area do.
	sw, sh := shown.X1-shown.X0, shown.Y1-shown.Y0
	// The margins Part adds, with the pixels the edges cut.
	const around = 2*resampled + 2
	b, c := float64(around*(sw+sh)), float64(maxPixels-around*around)
	area := 2 * c / (b + math.Sqrt(float64(b*b)+float64(4*float64(sw*sh)*c)))
	scale = min(scale, (maxSide-around)/max(sw, sh), area, maxGrid/max(w, h))
	if scale <= min(bounds.ScaleX, bounds.ScaleY) {
		return bounds
	}
	gw, gh := math.Ceil(w*scale), math.Ceil(h*scale)
	return Target{Width: int(gw), Height: int(gh), X: bounds.X, Y: bounds.Y, ScaleX: gw / w, ScaleY: gh / h}
}

// Capped reports whether t is no larger than Bounds allows, so that a context can take a picture of its size.
func (t Target) Capped() bool {
	return t.Width <= maxSide && t.Height <= maxSide && t.Width*t.Height <= maxPixels
}

// resampled is how many pixels beside one a context reads to resample it.
const resampled = 2

// Pixels returns the transform that maps t's grid, whose pixels count from its corner, where m maps the canvas's points.
func (t Target) Pixels(m [6]float64) [6]float64 {
	return [6]float64{m[0] / t.ScaleX, m[1] / t.ScaleX, m[2] / t.ScaleY, m[3] / t.ScaleY,
		float64(m[0]*t.X) + float64(m[2]*t.Y) + m[4], float64(m[1]*t.X) + float64(m[3]*t.Y) + m[5]}
}

// Part returns the part of t, a whole grid, that shows in view when a context maps its pixels by m, with those the context resamples the edges from. It holds at least a pixel, the nearest to the view.
func (t Target) Part(m [6]float64, view Rect) Target {
	shown, ok := unmap(m, view.Grow(resampled))
	if !ok {
		return t
	}
	cut := func(lo, hi float64, size int) (int, int) {
		first := min(max(math.Floor(lo)-resampled, 0), float64(size-1))
		last := max(min(math.Ceil(hi)+resampled, float64(size)), first+1)
		return int(first), int(last - first)
	}
	t.Left, t.Width = cut(shown.X0, shown.X1, t.Width)
	t.Top, t.Height = cut(shown.Y0, shown.Y1, t.Height)
	return t
}

// span is a side of the device pixels a side of an op's bounds touches: whole of them from canvas point origin on, of which size from pixel from on show.
type span struct{ origin, whole, from, size float64 }

// spanOf returns the span of size points from lo in a context that maps point x to pixel x*s+t and shows pixels v0 to v1.
func spanOf(lo, size, s, t, v0, v1 float64) span {
	a, b := float64(lo*s)+t, float64((lo+size)*s)+t
	first, last := math.Floor(min(a, b)), math.Ceil(max(a, b))
	from, to := max(first, math.Floor(v0)), min(last, math.Ceil(v1))
	// A flipped side starts at the device's last pixel.
	corner, skip := first, from-first
	if s < 0 {
		corner, skip = last, last-to
	}
	return span{(corner - t) / s, last - first, skip, to - from}
}

// Casting returns r and the pixels whose shadow falls in it, cast x, y away and spread by reach.
func (r Rect) Casting(x, y, reach float64) Rect {
	from := Rect{r.X0 - x, r.Y0 - y, r.X1 - x, r.Y1 - y}.Grow(reach)
	return Rect{min(r.X0, from.X0), min(r.Y0, from.Y0), max(r.X1, from.X1), max(r.Y1, from.Y1)}
}

// Map returns the device pixels around the canvas points of r under m.
func Map(m [6]float64, r Rect) Rect {
	out := Rect{math.Inf(1), math.Inf(1), math.Inf(-1), math.Inf(-1)}
	for _, p := range [4][2]float64{{r.X0, r.Y0}, {r.X1, r.Y0}, {r.X0, r.Y1}, {r.X1, r.Y1}} {
		x, y := float64(m[0]*p[0])+float64(m[2]*p[1])+m[4], float64(m[1]*p[0])+float64(m[3]*p[1])+m[5]
		out = Rect{min(out.X0, x), min(out.Y0, y), max(out.X1, x), max(out.Y1, y)}
	}
	return out
}

// unmap returns the canvas points around the device pixels of r under m, and false when m or r has none to give.
func unmap(m [6]float64, r Rect) (Rect, bool) {
	det := float64(m[0]*m[3]) - float64(m[1]*m[2])
	out := Rect{math.Inf(1), math.Inf(1), math.Inf(-1), math.Inf(-1)}
	for _, p := range [4][2]float64{{r.X0, r.Y0}, {r.X1, r.Y0}, {r.X0, r.Y1}, {r.X1, r.Y1}} {
		dx, dy := p[0]-m[4], p[1]-m[5]
		x := (float64(m[3]*dx) - float64(m[2]*dy)) / det
		y := (float64(m[0]*dy) - float64(m[1]*dx)) / det
		// Infinities, of a view without edges or a context squashed flat, and what comes of them.
		if math.IsInf(x, 0) || math.IsInf(y, 0) || math.IsNaN(x) || math.IsNaN(y) {
			return Rect{}, false
		}
		out = Rect{min(out.X0, x), min(out.Y0, y), max(out.X1, x), max(out.Y1, y)}
	}
	return out, true
}

// Raster draws op's triangles in its bounds at scale pixels per point.
// Shared edges pass the same half-open coverage rule as GPU triangles,
// so no pixel along the join is drawn twice or left empty.
func Raster(d *driver.Drawing, op *driver.DrawOp, texture Texture, scale float64) *image.RGBA {
	dst := Bounds(d, op, texture, scale)
	if dst.Width == 0 {
		return nil
	}
	out := image.NewRGBA(image.Rect(0, 0, dst.Width, dst.Height))
	dst.Pix, dst.Stride = out.Pix, out.Stride
	Draw(dst, d, op, texture)
	return out
}

// Draw draws op's triangles into dst as Raster does.
func Draw(dst Target, d *driver.Drawing, op *driver.DrawOp, texture Texture) {
	vertices := d.MeshVertices(op)
	if len(vertices) == 0 || dst.Width <= 0 || dst.Height <= 0 || !(dst.ScaleX > 0) || !(dst.ScaleY > 0) ||
		texture.Width <= 0 || texture.Height <= 0 || texture.Points.Width <= 0 || texture.Points.Height <= 0 {
		return
	}
	pw, ph := dst.Width, dst.Height
	s := sampler{Texture: texture, nearest: op.Sampling() == driver.ImageSamplingNearest, swap: texture.BGRA != dst.BGRA}
	sx, sy := dst.ScaleX, dst.ScaleY
	triangles := make([]triangle, 0, len(vertices)/3)
	for i := 0; i+2 < len(vertices); i += 3 {
		var tri [3]vertex
		for j, v := range vertices[i : i+3] {
			r, g, b, a := v.Color.Components()
			if v.Color == 0 {
				r, g, b, a = 1, 1, 1, 1
			}
			if dst.BGRA {
				r, b = b, r
			}
			tri[j] = vertex{
				x:     float64((float64(v.Position.X) - dst.X) * sx),
				y:     float64((float64(v.Position.Y) - dst.Y) * sy),
				u:     float64(v.TexCoord.X)*float64(texture.Width)/float64(texture.Points.Width) - .5,
				v:     float64(v.TexCoord.Y)*float64(texture.Height)/float64(texture.Points.Height) - .5,
				color: [4]float64{r * a, g * a, b * a, a},
			}
		}
		if t, ok := setup(tri, dst); ok {
			triangles = append(triangles, t)
		}
	}
	// Rows are independent, including when triangles overlap, so workers
	// take bands of rows in turn and each band keeps triangle order.
	// Small bands let fast and slow cores finish together.
	const band = 32
	bands := (ph + band - 1) / band
	workers := min(runtime.GOMAXPROCS(0), bands, max(1, pw*ph/(64<<10)))
	if workers == 1 {
		drawRows(dst, &s, triangles, dst.Top, dst.Top+ph)
		return
	}
	var next atomic.Int32
	work := func() {
		for {
			i := int(next.Add(1)) - 1
			if i >= bands {
				return
			}
			drawRows(dst, &s, triangles, dst.Top+i*band, dst.Top+min(ph, (i+1)*band))
		}
	}
	var wg sync.WaitGroup
	for range workers - 1 {
		wg.Go(work)
	}
	work()
	wg.Wait()
}

func drawRows(dst Target, s *sampler, triangles []triangle, ymin, ymax int) {
	for i := range triangles {
		if t := &triangles[i]; t.y0 < ymax && t.y1 > ymin {
			t.draw(dst, s, max(t.y0, ymin), min(t.y1, ymax))
		}
	}
}

type vertex struct {
	x, y, u, v float64
	color      [4]float64
}

type edge struct {
	x, y, stepX, stepY float64
	includeTie         bool
}

func edgeOf(a, b vertex) edge {
	dx, dy := b.x-a.x, b.y-a.y
	return edge{a.x, a.y, -dy, dx, dy < 0 || dy == 0 && dx > 0}
}

func (e edge) at(x, y float64) float64 {
	return float64(e.stepX*(x-e.x)) + float64(e.stepY*(y-e.y))
}

func (e edge) covers(value float64) bool {
	return value > 0 || value == 0 && e.includeTie
}

// clipRow intersects [start, end) with this edge at pixel centers.
func (e edge) clipRow(y float64, start, end int) (int, int) {
	if e.stepX == 0 {
		if !e.covers(e.at(0, y)) {
			return start, start
		}
		return start, end
	}
	boundary := e.x - .5 - e.stepY*(y-e.y)/e.stepX
	// Clamp before converting to int: a nearly horizontal edge can
	// intersect the row far beyond the allocation's bounds.
	x := int(math.Floor(min(max(boundary, float64(start-1)), float64(end))))
	if e.stepX > 0 {
		start = max(start, x)
		for start < end && !e.covers(e.at(float64(start)+.5, y)) {
			start++
		}
		return start, end
	}
	end = min(end, x+2)
	for start < end && !e.covers(e.at(float64(end)-.5, y)) {
		end--
	}
	return start, end
}

// triangle is a triangle ready to draw: wound clockwise in pixels, with
// the rows and columns of the target's grid it may cover and its attributes' steps along x.
type triangle struct {
	a, b, c    vertex
	e0, e1, e2 edge
	invArea    float64
	y0, y1     int
	x0, x1     int
	du, dv     float64
	dc         [4]float64
	tinted     bool
	wide       bool
}

func setup(tri [3]vertex, dst Target) (triangle, bool) {
	a, b, c := tri[0], tri[1], tri[2]
	y0 := max(int(math.Floor(min(a.y, b.y, c.y))), dst.Top)
	y1 := min(int(math.Ceil(max(a.y, b.y, c.y))), dst.Top+dst.Height)
	if y0 >= y1 {
		return triangle{}, false
	}
	area := edgeOf(a, b).at(c.x, c.y)
	if area == 0 || math.IsNaN(area) {
		return triangle{}, false
	}
	if area < 0 {
		b, c = c, b
		area = -area
	}
	t := triangle{a: a, b: b, c: c, e0: edgeOf(b, c), e1: edgeOf(c, a), e2: edgeOf(a, b), invArea: 1 / area, y0: y0, y1: y1,
		x0: max(int(math.Floor(min(a.x, b.x, c.x))), 0), x1: min(int(math.Ceil(max(a.x, b.x, c.x))), dst.Left+dst.Width)}
	// A triangle wholly left or right of the target has no columns, and clipRow cannot make an empty interval from crossed bounds. Its first column may lie left of the target, as rows step from it whichever part of the grid the target holds.
	if t.x0 >= t.x1 || t.x1 <= dst.Left {
		return triangle{}, false
	}
	// Texel coordinates inside a triangle lie between its vertices' values, so bounding those keeps every value draw steps along a row within int64 at the fixed scale.
	for _, x := range [...]float64{a.u, b.u, c.u, a.v, b.v, c.v} {
		t.wide = t.wide || math.Abs(x) > maxTexel
	}
	alongX := func(a, b, c float64) float64 {
		return float64((float64(t.e0.stepX*a) + float64(t.e1.stepX*b) + float64(t.e2.stepX*c)) * t.invArea)
	}
	t.du, t.dv = alongX(a.u, b.u, c.u), alongX(a.v, b.v, c.v)
	white := [4]float64{1, 1, 1, 1}
	t.tinted = a.color != white || b.color != white || c.color != white
	if t.tinted {
		for i := range t.dc {
			t.dc[i] = alongX(a.color[i], b.color[i], c.color[i])
		}
	}
	return t, true
}

// fixed is the scale of texel coordinates stepped as integers along a row:
// 32 fractional bits keep a row of 4096 steps within a millionth of a texel.
const fixed = 1 << 32

// maxTexel bounds the texel coordinates draw steps as fixed-point integers: between two covered pixels of a row they change by at most twice this, which times fixed stays below 2^63.
const maxTexel = 1 << 29

func (t *triangle) draw(dst Target, s *sampler, y0, y1 int) {
	if t.wide {
		t.drawWide(dst, s, y0, y1)
		return
	}
	a, b, c := t.a, t.b, t.c
	maxU, maxV := int64(s.Width-1)*fixed, int64(s.Height-1)*fixed
	// A row of one pixel never adds the step, which a sliver can make arbitrarily large, so the clamp only keeps its conversion defined.
	du := int64(math.Round(min(max(t.du, -2*maxTexel), 2*maxTexel) * fixed))
	dv := int64(math.Round(min(max(t.dv, -2*maxTexel), 2*maxTexel) * fixed))
	for y := y0; y < y1; y++ {
		yf := float64(y) + .5
		start, end := t.e0.clipRow(yf, t.x0, t.x1)
		start, end = t.e1.clipRow(yf, start, end)
		start, end = t.e2.clipRow(yf, start, end)
		skip := max(dst.Left-start, 0)
		if start+skip >= end {
			continue
		}
		xf := float64(start) + .5
		p, q, r := t.e0.at(xf, yf)*t.invArea, t.e1.at(xf, yf)*t.invArea, t.e2.at(xf, yf)*t.invArea
		u := int64(math.Round((float64(p*a.u) + float64(q*b.u) + float64(r*c.u)) * fixed))
		v := int64(math.Round((float64(p*a.v) + float64(q*b.v) + float64(r*c.v)) * fixed))
		u, v = u+du*int64(skip), v+dv*int64(skip)
		at := (y - dst.Top) * dst.Stride
		row := dst.Pix[at+(start+skip-dst.Left)*4 : at+(end-dst.Left)*4]
		if !t.tinted {
			if !s.nearest && !s.swap && len(row) >= 4 {
				const maxSafeStep = int64(1) << 48
				n := len(row) / 4
				if u >= 0 && u < maxU && v >= 0 && v < maxV &&
					du > -maxSafeStep && du < maxSafeStep && dv > -maxSafeStep && dv < maxSafeStep {
					uEnd := u + du*int64(n-1)
					vEnd := v + dv*int64(n-1)
					if uEnd >= 0 && uEnd < maxU && vEnd >= 0 && vEnd < maxV {
						pix := s.Pix
						stride := s.Stride
						for i := 0; i < len(row); i += 4 {
							x, y := int(u>>32), int(v>>32)
							fx, fy := uint32(u>>24)&255, uint32(v>>24)&255
							off := y*stride + x*4
							top := pix[off : off+8 : off+8]
							bot := pix[off+stride : off+stride+8 : off+stride+8]
							c := mixPixels(
								mixPixels(binary.LittleEndian.Uint32(top), binary.LittleEndian.Uint32(top[4:]), fx),
								mixPixels(binary.LittleEndian.Uint32(bot), binary.LittleEndian.Uint32(bot[4:]), fx), fy)
							blendPixel(row[i:i+4:i+4], c)
							u, v = u+du, v+dv
						}
						continue
					}
				}
			}
			for i := 0; i < len(row); i += 4 {
				blendPixel(row[i:i+4:i+4], s.sample(min(max(u, 0), maxU), min(max(v, 0), maxV)))
				u, v = u+du, v+dv
			}
			continue
		}
		var tint [4]float64
		for k := range tint {
			tint[k] = float64(p*a.color[k]) + float64(q*b.color[k]) + float64(r*c.color[k])
		}
		t.skipTint(&tint, skip)
		if !s.nearest && !s.swap && len(row) >= 4 {
			const maxSafeStep = int64(1) << 48
			n := len(row) / 4
			if u >= 0 && u < maxU && v >= 0 && v < maxV &&
				du > -maxSafeStep && du < maxSafeStep && dv > -maxSafeStep && dv < maxSafeStep {
				uEnd := u + du*int64(n-1)
				vEnd := v + dv*int64(n-1)
				if uEnd >= 0 && uEnd < maxU && vEnd >= 0 && vEnd < maxV {
					pix := s.Pix
					stride := s.Stride
					dc0, dc1, dc2, dc3 := t.dc[0], t.dc[1], t.dc[2], t.dc[3]
					for i := 0; i < len(row); i += 4 {
						x, y := int(u>>32), int(v>>32)
						fx, fy := uint32(u>>24)&255, uint32(v>>24)&255
						off := y*stride + x*4
						top := pix[off : off+8 : off+8]
						bot := pix[off+stride : off+stride+8 : off+stride+8]
						col := mixPixels(
							mixPixels(binary.LittleEndian.Uint32(top), binary.LittleEndian.Uint32(top[4:]), fx),
							mixPixels(binary.LittleEndian.Uint32(bot), binary.LittleEndian.Uint32(bot[4:]), fx), fy)
						px := tintPixel(col, tint)
						blendPixel(row[i:i+4:i+4], px)
						u, v = u+du, v+dv
						tint[0] += dc0
						tint[1] += dc1
						tint[2] += dc2
						tint[3] += dc3
					}
					continue
				}
			}
		}
		for i := 0; i < len(row); i += 4 {
			px := tintPixel(s.sample(min(max(u, 0), maxU), min(max(v, 0), maxV)), tint)
			blendPixel(row[i:i+4:i+4], px)
			u, v = u+du, v+dv
			for k := range tint {
				tint[k] += t.dc[k]
			}
		}
	}
}

// skipTint steps tint over n pixels left of the target: one by one, as draw steps those it draws, so a target that holds a part of a grid has the whole one's pixels, or at once over more than a whole one may have.
func (t *triangle) skipTint(tint *[4]float64, n int) {
	if n > maxSide {
		for k := range tint {
			tint[k] += float64(t.dc[k] * float64(n))
		}
		return
	}
	for range n {
		for k := range tint {
			tint[k] += t.dc[k]
		}
	}
}

// drawWide draws a triangle whose texel coordinates are too large for draw's fixed-point steps, interpolating and clamping each pixel's in floating point so every architecture samples the same edge texel.
func (t *triangle) drawWide(dst Target, s *sampler, y0, y1 int) {
	a, b, c := t.a, t.b, t.c
	maxU, maxV := float64(s.Width-1), float64(s.Height-1)
	for y := y0; y < y1; y++ {
		yf := float64(y) + .5
		start, end := t.e0.clipRow(yf, t.x0, t.x1)
		start, end = t.e1.clipRow(yf, start, end)
		start, end = t.e2.clipRow(yf, start, end)
		for x := max(start, dst.Left); x < end; x++ {
			xf := float64(x) + .5
			p, q, r := t.e0.at(xf, yf)*t.invArea, t.e1.at(xf, yf)*t.invArea, t.e2.at(xf, yf)*t.invArea
			u := min(max(float64(p*a.u)+float64(q*b.u)+float64(r*c.u), 0), maxU)
			v := min(max(float64(p*a.v)+float64(q*b.v)+float64(r*c.v), 0), maxV)
			px := s.sample(int64(math.Round(u*fixed)), int64(math.Round(v*fixed)))
			if t.tinted {
				var tint [4]float64
				for k := range tint {
					tint[k] = float64(p*a.color[k]) + float64(q*b.color[k]) + float64(r*c.color[k])
				}
				px = tintPixel(px, tint)
			}
			i := (y-dst.Top)*dst.Stride + (x-dst.Left)*4
			blendPixel(dst.Pix[i:i+4:i+4], px)
		}
	}
}

func tintPixel(pixel uint32, tint [4]float64) uint32 {
	var out uint32
	for k := range tint {
		channel := pixel >> (8 * k) & 255
		// Rounded before the add, so arm64 cannot fuse the two and the channel matches amd64's (#6079).
		tinted := uint32(float64(float64(channel)*min(max(tint[k], 0), 1)) + .5)
		out |= tinted << (8 * k)
	}
	return out
}

func blendPixel(dst []byte, pixel uint32) {
	alpha := pixel >> 24
	if alpha == 255 || dst[3] == 0 {
		binary.LittleEndian.PutUint32(dst, pixel)
	} else if alpha > 0 {
		remain := 255 - alpha
		dst[0] = byte(pixel) + byte((uint32(dst[0])*remain+127)/255)
		dst[1] = byte(pixel>>8) + byte((uint32(dst[1])*remain+127)/255)
		dst[2] = byte(pixel>>16) + byte((uint32(dst[2])*remain+127)/255)
		dst[3] = byte(alpha) + byte((uint32(dst[3])*remain+127)/255)
	}
}

// sampler reads a texture for one Draw: nearest samples the closest texel
// rather than blending four, as the op's ImageSamplingNearest asks, and
// swap exchanges red and blue for a target in the other byte order.
type sampler struct {
	Texture
	nearest, swap bool
}

// sample reads the texture at u, v, texel coordinates scaled by fixed and
// clamped to its pixels.
func (s *sampler) sample(u, v int64) uint32 {
	var color uint32
	if s.nearest {
		// u and v are at texel centers, so the closest texel is the rounded one.
		i := int((v+fixed/2)>>32)*s.Stride + int((u+fixed/2)>>32)*4
		color = binary.LittleEndian.Uint32(s.Pix[i : i+4])
	} else {
		x, y := int(u>>32), int(v>>32)
		fx, fy := uint32(u>>24)&255, uint32(v>>24)&255
		i := y*s.Stride + x*4
		right, down := 4, s.Stride
		if x == s.Width-1 {
			right = 0
		}
		if y == s.Height-1 {
			down = 0
		}
		top, bottom := s.Pix[i:i+right+4], s.Pix[i+down:i+down+right+4]
		color = mixPixels(
			mixPixels(binary.LittleEndian.Uint32(top), binary.LittleEndian.Uint32(top[right:]), fx),
			mixPixels(binary.LittleEndian.Uint32(bottom), binary.LittleEndian.Uint32(bottom[right:]), fx), fy)
	}
	if s.swap {
		color = color&0xff00ff00 | bits.RotateLeft32(color&0x000000ff, 16) | color>>16&0xff
	}
	return color
}

// mixPixels interpolates two premultiplied RGBA values. Two color
// channels fit side by side in 16-bit lanes while calculating each mix.
func mixPixels(a, b, f uint32) uint32 {
	const lane = 0x00ff00ff
	lo := ((a&lane)*(256-f) + (b&lane)*f + 0x00800080) >> 8 & lane
	hi := (((a>>8)&lane)*(256-f) + ((b>>8)&lane)*f + 0x00800080) >> 8 & lane
	return lo | hi<<8
}
