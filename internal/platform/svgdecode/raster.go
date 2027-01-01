package svgdecode

import (
	"math"
	"slices"
)

// The rasterizer turns polygons into coverage: for each row of pixels it
// samples subsamples horizontal lines, finds where edges cross each line,
// keeps the spans inside by the nonzero or even-odd rule and adds the
// exact length of each span within each pixel. Coverage is exact across a
// row and sampled down it.
//
// Every product that is added to something goes through an explicit conversion, here and in the player and the stroker, which rounds it, so arm64 fuses none into a multiply-add and a picture has the same pixels as on amd64 (#6163), as far as Go's math functions, whose last bit can differ between architectures, allow. TestRasterMatchesAcrossArchitectures compares them, and internal/moduletest's TestColorMathEmitsNoFusedMultiplyAdd finds a product that lacks one.
const subsamples = 16

// maxRasterWork bounds the edge rows (an edge times the pixel rows it
// spans) and maxRasterPoints the points one drawing may rasterize, so a
// small document cannot ask for minutes of work.
const (
	maxRasterWork   = 1 << 26
	maxRasterPoints = 1 << 24
)

type point struct{ x, y float64 }

func (p point) add(q point) point     { return point{p.x + q.x, p.y + q.y} }
func (p point) sub(q point) point     { return point{p.x - q.x, p.y - q.y} }
func (p point) mul(s float64) point   { return point{float64(p.x * s), float64(p.y * s)} }
func (p point) dot(q point) float64   { return float64(p.x*q.x) + float64(p.y*q.y) }
func (p point) cross(q point) float64 { return float64(p.x*q.y) - float64(p.y*q.x) }
func (p point) length() float64       { return math.Hypot(p.x, p.y) }
func (p point) perp() point           { return point{-p.y, p.x} }
func (p point) finite() bool          { return !math.IsNaN(p.x+p.y) && !math.IsInf(p.x+p.y, 0) }
func (p point) near(q point) bool     { return math.Abs(p.x-q.x) < 1e-9 && math.Abs(p.y-q.y) < 1e-9 }
func (p point) unit() point           { return p.mul(1 / p.length()) }
func lerp(a, b point, t float64) point {
	return point{a.x + float64((b.x-a.x)*t), a.y + float64((b.y-a.y)*t)}
}

// edge is a line of a polygon, top to bottom.
type edge struct {
	x0, y0, y1 float64 // where it starts and the rows it spans
	dxdy       float64
	dir        int32 // +1 where the polygon goes down, -1 up
}

type crossing struct {
	x   float64
	dir int32
}

type activeEdge struct {
	x0, y0, y1 float64
	dxdy       float64
	rowX       float64
	dir        int32
}

type rasterizer struct {
	w, h    int
	edges   []edge
	acc     []float32 // coverage deltas: a row's coverage is their running sum
	cov     []float32
	cross   []crossing
	active  []activeEdge
	work    int
	points  int
	tmp     []point
	polyTmp []point
}

var subsampleOffsets = func() [subsamples]float64 {
	const step = 1.0 / subsamples
	var out [subsamples]float64
	for k := range subsamples {
		out[k] = float64((float64(k) + 0.5) * step)
	}
	return out
}()

func newRasterizer(w, h int) *rasterizer {
	return &rasterizer{w: w, h: h, acc: make([]float32, w+2), cov: make([]float32, w)}
}

func (r *rasterizer) line(a, b point) {
	if a.y == b.y || !a.finite() || !b.finite() {
		return
	}
	dir := int32(1)
	if a.y > b.y {
		a, b, dir = b, a, -1
	}
	// Edges beyond the bottom, the top or the right change no winding a
	// pixel sees.
	if b.y <= 0 || a.y >= float64(r.h) || min(a.x, b.x) >= float64(r.w) {
		return
	}
	r.edges = append(r.edges, edge{x0: a.x, y0: a.y, y1: b.y, dxdy: (b.x - a.x) / (b.y - a.y), dir: dir})
}

// polygon adds a closed polygon.
func (r *rasterizer) polygon(pts []point) {
	n := len(pts)
	if n < 2 {
		return
	}
	r.points += n
	for i := range n {
		r.line(pts[i], pts[(i+1)%n])
	}
}

// convexSlice adds a convex polygon wound clockwise on screen, so that pieces
// added this way fill their union by the nonzero rule.
func (r *rasterizer) convexSlice(pts []point) {
	area := 0.0
	for i := range pts {
		area += pts[i].cross(pts[(i+1)%len(pts)])
	}
	if area < 0 {
		slices.Reverse(pts)
	}
	r.polygon(pts)
}

func (r *rasterizer) convex3(p0, p1, p2 point) {
	pts := [3]point{p0, p1, p2}
	r.convexSlice(pts[:])
}

func (r *rasterizer) convex4(p0, p1, p2, p3 point) {
	pts := [4]point{p0, p1, p2, p3}
	r.convexSlice(pts[:])
}

func sortEdgesByY0(edges []edge) {
	n := len(edges)
	if n <= 1 {
		return
	}
	if n <= 24 {
		for i := 1; i < n; i++ {
			v := edges[i]
			j := i - 1
			for j >= 0 && edges[j].y0 > v.y0 {
				edges[j+1] = edges[j]
				j--
			}
			edges[j+1] = v
		}
		return
	}
	qsortEdgesByY0(edges, 0, n-1)
}

func qsortEdgesByY0(a []edge, lo, hi int) {
	for hi-lo >= 24 {
		mid := lo + (hi-lo)>>1
		if a[mid].y0 < a[lo].y0 {
			a[lo], a[mid] = a[mid], a[lo]
		}
		if a[hi].y0 < a[lo].y0 {
			a[lo], a[hi] = a[hi], a[lo]
		}
		if a[hi].y0 < a[mid].y0 {
			a[mid], a[hi] = a[hi], a[mid]
		}
		pivot := a[mid].y0
		i, j := lo, hi
		for {
			for a[i].y0 < pivot {
				i++
			}
			for a[j].y0 > pivot {
				j--
			}
			if i >= j {
				break
			}
			a[i], a[j] = a[j], a[i]
			i++
			j--
		}
		if j-lo < hi-j {
			qsortEdgesByY0(a, lo, j)
			lo = j + 1
		} else {
			qsortEdgesByY0(a, j+1, hi)
			hi = j
		}
	}
	for i := lo + 1; i <= hi; i++ {
		v := a[i]
		j := i - 1
		for j >= lo && a[j].y0 > v.y0 {
			a[j+1] = a[j]
			j--
		}
		a[j+1] = v
	}
}

func sortCrossings(cross []crossing) {
	n := len(cross)
	if n <= 1 {
		return
	}
	if n == 2 {
		if cross[0].x > cross[1].x {
			cross[0], cross[1] = cross[1], cross[0]
		}
		return
	}
	if n <= 24 {
		for i := 1; i < n; i++ {
			v := cross[i]
			if cross[i-1].x <= v.x {
				continue
			}
			j := i - 1
			for j >= 0 && cross[j].x > v.x {
				cross[j+1] = cross[j]
				j--
			}
			cross[j+1] = v
		}
		return
	}
	// Active edges are kept ordered by midpoint x, so crossings are nearly sorted.
	// Try bounded insertion sort first; fall back to quicksort if heavily inverted.
	shifts := 0
	for i := 1; i < n; i++ {
		v := cross[i]
		if cross[i-1].x <= v.x {
			continue
		}
		j := i - 1
		for j >= 0 && cross[j].x > v.x {
			cross[j+1] = cross[j]
			j--
			shifts++
		}
		cross[j+1] = v
		if shifts > n*2 {
			qsortCrossings(cross, 0, n-1)
			return
		}
	}
}

func qsortCrossings(a []crossing, lo, hi int) {
	for hi-lo >= 24 {
		mid := lo + (hi-lo)>>1
		if a[mid].x < a[lo].x {
			a[lo], a[mid] = a[mid], a[lo]
		}
		if a[hi].x < a[lo].x {
			a[lo], a[hi] = a[hi], a[lo]
		}
		if a[hi].x < a[mid].x {
			a[mid], a[hi] = a[hi], a[mid]
		}
		pivot := a[mid].x
		i, j := lo, hi
		for {
			for a[i].x < pivot {
				i++
			}
			for a[j].x > pivot {
				j--
			}
			if i >= j {
				break
			}
			a[i], a[j] = a[j], a[i]
			i++
			j--
		}
		if j-lo < hi-j {
			qsortCrossings(a, lo, j)
			lo = j + 1
		} else {
			qsortCrossings(a, j+1, hi)
			hi = j
		}
	}
	for i := lo + 1; i <= hi; i++ {
		v := a[i]
		j := i - 1
		for j >= lo && a[j].x > v.x {
			a[j+1] = a[j]
			j--
		}
		a[j+1] = v
	}
}

func sortActiveByRowX(active []activeEdge) {
	n := len(active)
	if n <= 1 {
		return
	}
	shifts := 0
	for i := 1; i < n; i++ {
		v := active[i]
		if active[i-1].rowX <= v.rowX {
			continue
		}
		j := i - 1
		for j >= 0 && active[j].rowX > v.rowX {
			active[j+1] = active[j]
			j--
			shifts++
		}
		active[j+1] = v
		if shifts > n*2 {
			qsortActiveByRowX(active, 0, n-1)
			return
		}
	}
}

func qsortActiveByRowX(a []activeEdge, lo, hi int) {
	for hi-lo >= 24 {
		mid := lo + (hi-lo)>>1
		if a[mid].rowX < a[lo].rowX {
			a[lo], a[mid] = a[mid], a[lo]
		}
		if a[hi].rowX < a[lo].rowX {
			a[lo], a[hi] = a[hi], a[lo]
		}
		if a[hi].rowX < a[mid].rowX {
			a[mid], a[hi] = a[hi], a[mid]
		}
		pivot := a[mid].rowX
		i, j := lo, hi
		for {
			for a[i].rowX < pivot {
				i++
			}
			for a[j].rowX > pivot {
				j--
			}
			if i >= j {
				break
			}
			a[i], a[j] = a[j], a[i]
			i++
			j--
		}
		if j-lo < hi-j {
			qsortActiveByRowX(a, lo, j)
			lo = j + 1
		} else {
			qsortActiveByRowX(a, j+1, hi)
			hi = j
		}
	}
	for i := lo + 1; i <= hi; i++ {
		v := a[i]
		j := i - 1
		for j >= lo && a[j].rowX > v.rowX {
			a[j+1] = a[j]
			j--
		}
		a[j+1] = v
	}
}

// fill computes the coverage of the polygons added since the last fill and
// calls span with each row that has any: cov holds the coverage from 0 to
// 1 of pixels x0 on. It reports false when the work is over budget.
func (r *rasterizer) fill(evenOdd bool, span func(y, x0 int, cov []float32)) bool {
	edges := r.edges
	r.edges = r.edges[:0]
	if len(edges) == 0 {
		return true
	}
	if r.points > maxRasterPoints {
		return false
	}
	sortEdgesByY0(edges)
	top, bottom := float64(r.h), 0.0
	fh := float64(r.h)
	for i := range edges {
		e := &edges[i]
		top, bottom = min(top, e.y0), max(bottom, e.y1)
		r.work += int(min(e.y1, fh)-max(e.y0, 0)) + 1
	}
	if r.work > maxRasterWork {
		return false
	}
	const step = 1.0 / subsamples
	const weight = float32(step)
	w := float64(r.w)
	acc := r.acc
	lo, hi := r.w, -1 // the acc indexes this row touched
	next := 0
	active := r.active[:0]
	yStart := max(int(math.Floor(top)), 0)
	yEnd := min(int(math.Ceil(bottom)), r.h)
	for y := yStart; y < yEnd; y++ {
		fy := float64(y)
		fy1 := fy + 1
		fmid := fy + 0.5
		kept := active[:0]
		for i := range active {
			e := &active[i]
			if e.y1 > fy {
				e.rowX = e.x0 + float64((fmid-e.y0)*e.dxdy)
				kept = append(kept, *e)
			}
		}
		active = kept
		for next < len(edges) && edges[next].y0 < fy1 {
			e := edges[next]
			next++
			if e.y1 > fy {
				active = append(active, activeEdge{
					x0:   e.x0,
					y0:   e.y0,
					y1:   e.y1,
					dxdy: e.dxdy,
					rowX: e.x0 + float64((fmid-e.y0)*e.dxdy),
					dir:  e.dir,
				})
			}
		}
		if len(active) == 0 {
			continue
		}
		if len(active) > 2 {
			sortActiveByRowX(active)
		}
		for k := range subsamples {
			sy := fy + subsampleOffsets[k]
			cross := r.cross[:0]
			for i := range active {
				e := &active[i]
				if sy >= e.y0 && sy < e.y1 {
					cross = append(cross, crossing{e.x0 + float64((sy-e.y0)*e.dxdy), e.dir})
				}
			}
			r.cross = cross
			if len(cross) == 0 {
				continue
			}
			sortCrossings(cross)
			var wind int32
			var start float64
			if evenOdd {
				for _, c := range cross {
					was := wind&1 != 0
					wind += c.dir
					is := wind&1 != 0
					if is && !was {
						start = c.x
					} else if was && !is && c.x > start && c.x > 0 && start < w {
						xs := min(max(start, 0), w)
						is0 := int(xs)
						fs0 := float32(xs - float64(is0))
						acc[is0] += float32(weight * (1 - fs0))
						acc[is0+1] += float32(weight * fs0)
						lo, hi = min(lo, is0), max(hi, is0+1)

						xe := min(max(c.x, 0), w)
						ie0 := int(xe)
						fe0 := float32(xe - float64(ie0))
						acc[ie0] += float32((-weight) * (1 - fe0))
						acc[ie0+1] += float32((-weight) * fe0)
						lo, hi = min(lo, ie0), max(hi, ie0+1)
					}
				}
				if wind&1 != 0 && start < w {
					xs := min(max(start, 0), w)
					is0 := int(xs)
					fs0 := float32(xs - float64(is0))
					acc[is0] += float32(weight * (1 - fs0))
					acc[is0+1] += float32(weight * fs0)
					lo, hi = min(lo, is0), max(hi, is0+1)

					ie0 := r.w
					acc[ie0] += -weight
					lo, hi = min(lo, ie0), max(hi, ie0+1)
				}
			} else {
				for _, c := range cross {
					was := wind != 0
					wind += c.dir
					is := wind != 0
					if is && !was {
						start = c.x
					} else if was && !is && c.x > start && c.x > 0 && start < w {
						xs := min(max(start, 0), w)
						is0 := int(xs)
						fs0 := float32(xs - float64(is0))
						acc[is0] += float32(weight * (1 - fs0))
						acc[is0+1] += float32(weight * fs0)
						lo, hi = min(lo, is0), max(hi, is0+1)

						xe := min(max(c.x, 0), w)
						ie0 := int(xe)
						fe0 := float32(xe - float64(ie0))
						acc[ie0] += float32((-weight) * (1 - fe0))
						acc[ie0+1] += float32((-weight) * fe0)
						lo, hi = min(lo, ie0), max(hi, ie0+1)
					}
				}
				if wind != 0 && start < w {
					xs := min(max(start, 0), w)
					is0 := int(xs)
					fs0 := float32(xs - float64(is0))
					acc[is0] += float32(weight * (1 - fs0))
					acc[is0+1] += float32(weight * fs0)
					lo, hi = min(lo, is0), max(hi, is0+1)

					ie0 := r.w
					acc[ie0] += -weight
					lo, hi = min(lo, ie0), max(hi, ie0+1)
				}
			}
		}
		if hi < 0 {
			continue
		}
		end := min(hi, r.w)
		var sum float32
		any := false
		cov := r.cov
		for x := lo; x < end; x++ {
			sum += acc[x]
			c := min(sum, 1)
			if c < 1.0/512 {
				c = 0
			} else {
				any = true
			}
			cov[x] = c
		}
		clear(acc[lo : hi+1])
		if any {
			span(y, lo, cov[lo:end])
		}
		lo, hi = r.w, -1
	}
	r.active = active[:0]
	return true
}
