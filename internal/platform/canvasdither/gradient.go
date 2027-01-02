package canvasdither

import (
	"image"
	"math"
	"slices"

	"github.com/nsgo-dev/nsgo/internal/driver"
)

type gradientKind uint8

const (
	gradLinear gradientKind = iota
	gradRadial
	gradConic
)

// Gradient draws a canvas gradient's pixels.
type Gradient struct {
	// m maps the target's pixels to the gradient's own space.
	m         [6]float64
	alpha     float64
	spread    driver.GradientSpread
	kind      gradientKind
	allOpaque bool
	spans     []span

	// Linear coefficients directly in target pixel coordinates: t = tx*px + ty*py + t0.
	tx, ty, t0 float64

	// Radial parameters in gradient space.
	x0, y0, r0 float64
	dx, dy, dr float64
	a, invA    float64
	r0r0, r0dr float64
	invDr      float64
	concentric bool

	// Conic parameters in gradient space.
	cx, cy, fromTurn float64
}

// span is the colors between two stops: each channel, straight and from 0 to
// 1, is k[i]*t + b[i], in the order blue, green, red, alpha. It ends before
// t. ka and ba are k[3] and b[3] scaled by alpha*255. When ka == 0 (constant
// alpha across the span), pk and pb hold k[0..2] and b[0..2] premultiplied by ba.
type span struct {
	end        float64
	k, b       [4]float64
	pk, pb     [3]float64
	ka, ba     float64
	constAlpha bool
	opaque     bool
}

// NewGradient returns g under alpha for a target whose pixels m maps to the
// canvas's points: (x, y) to (m[0]*x + m[2]*y + m[4], m[1]*x + m[3]*y + m[5]).
// It returns nil for a gradient that is one color or has no direction, which
// has no steps to hide.
func NewGradient(g *driver.CanvasGradient, m [6]float64, alpha float64) *Gradient {
	f := func(v float32) float64 { return float64(v) }
	var stackStops [16]driver.GradientStop
	var stops []driver.GradientStop
	if len(g.Stops) <= len(stackStops) {
		stops = stackStops[:len(g.Stops)]
		copy(stops, g.Stops)
	} else {
		stops = slices.Clone(g.Stops)
	}
	for i := range stops {
		stops[i].Offset = min(max(stops[i].Offset, 0), 1)
	}
	slices.SortStableFunc(stops, func(a, b driver.GradientStop) int {
		return int(math.Copysign(1, f(a.Offset-b.Offset))) * b2i(a.Offset != b.Offset)
	})
	flat := !slices.ContainsFunc(stops, func(s driver.GradientStop) bool { return s.Color != stops[0].Color })
	if flat || !(alpha > 0) {
		return nil
	}
	if own := g.Matrix(); own != [6]float32{1, 0, 0, 1, 0, 0} {
		a, b, c, d, e, ff := f(own[0]), f(own[1]), f(own[2]), f(own[3]), f(own[4]), f(own[5])
		det := a*d - b*c
		if det == 0 || math.IsNaN(det) {
			return nil
		}
		m = compose([6]float64{d / det, -b / det, -c / det, a / det, (c*ff - d*e) / det, (b*e - a*ff) / det}, m)
	}
	clampedAlpha := min(alpha, 1)
	sp := spans(stops, clampedAlpha)
	allOpaque := true
	for i := range sp {
		if !sp[i].opaque {
			allOpaque = false
			break
		}
	}
	d := &Gradient{m: m, alpha: clampedAlpha, spread: g.Spread, allOpaque: allOpaque, spans: sp}
	switch {
	case g.Conic:
		d.kind = gradConic
		d.spread = driver.SpreadPad
		d.cx, d.cy, d.fromTurn = f(g.X1), f(g.Y1), f(g.Angle)/(2*math.Pi)
	case g.Radial:
		x0, y0, r0 := f(g.X1), f(g.Y1), max(f(g.R1), 0)
		x1, y1, r1 := f(g.X2), f(g.Y2), max(f(g.R2), 0)
		dx, dy, dr := x1-x0, y1-y0, r1-r0
		if dr == 0 && (r0 == 0 || dx == 0 && dy == 0) {
			return nil
		}
		a := dx*dx + dy*dy - dr*dr
		d.kind = gradRadial
		d.x0, d.y0, d.r0 = x0, y0, r0
		d.dx, d.dy, d.dr = dx, dy, dr
		d.a = a
		if a != 0 {
			d.invA = 1 / a
		}
		d.r0r0, d.r0dr = r0*r0, r0*dr
		if dx == 0 && dy == 0 && dr != 0 {
			d.concentric = true
			d.invDr = 1 / dr
		}
	default:
		dx, dy := f(g.X2)-f(g.X1), f(g.Y2)-f(g.Y1)
		l := dx*dx + dy*dy
		if !(l > 0) {
			return nil
		}
		kx, ky, k0 := dx/l, dy/l, -(f(g.X1)*dx+f(g.Y1)*dy)/l
		d.kind = gradLinear
		d.tx = kx*m[0] + ky*m[1]
		d.ty = kx*m[2] + ky*m[3]
		d.t0 = kx*m[4] + ky*m[5] + k0
	}
	return d
}

func b2i(b bool) int {
	if b {
		return 1
	}
	return 0
}

// compose returns the matrix that applies n, then m.
func compose(m, n [6]float64) [6]float64 {
	return [6]float64{
		m[0]*n[0] + m[2]*n[1], m[1]*n[0] + m[3]*n[1],
		m[0]*n[2] + m[2]*n[3], m[1]*n[2] + m[3]*n[3],
		m[0]*n[4] + m[2]*n[5] + m[4], m[1]*n[4] + m[3]*n[5] + m[5],
	}
}

func makeSpan(end float64, k, b [4]float64, alpha255 float64) span {
	ka := k[3] * alpha255
	ba := b[3] * alpha255
	s := span{
		end:        end,
		k:          k,
		b:          b,
		ka:         ka,
		ba:         ba,
		constAlpha: ka == 0,
		opaque:     ka == 0 && ba == 255,
	}
	if s.constAlpha {
		s.pk = [3]float64{ba * k[0], ba * k[1], ba * k[2]}
		s.pb = [3]float64{ba * b[0], ba * b[1], ba * b[2]}
	}
	return s
}

// spans returns the colors between stops, which are in order, and past them.
func spans(stops []driver.GradientStop, alpha float64) []span {
	channels := func(c driver.Color) [4]float64 {
		r, g, b, a := c.Components()
		return [4]float64{b, g, r, a}
	}
	alpha255 := alpha * 255
	first, last := stops[0], stops[len(stops)-1]
	fc, lc := channels(first.Color), channels(last.Color)
	out := make([]span, 0, len(stops)+1)
	out = append(out, makeSpan(float64(first.Offset), [4]float64{}, fc, alpha255))
	for i := 1; i < len(stops); i++ {
		t0, t1 := float64(stops[i-1].Offset), float64(stops[i].Offset)
		if t1 <= t0 {
			continue
		}
		var k, b [4]float64
		c0, c1 := channels(stops[i-1].Color), channels(stops[i].Color)
		inv := 1 / (t1 - t0)
		for j := range c0 {
			k[j] = (c1[j] - c0[j]) * inv
			b[j] = c0[j] - k[j]*t0
		}
		out = append(out, makeSpan(t1, k, b, alpha255))
	}
	return append(out, makeSpan(math.Inf(1), [4]float64{}, lc, alpha255))
}

func findSpan(spans []span, t float64) (*span, float64) {
	start := math.Inf(-1)
	for i := range spans {
		s := &spans[i]
		if t < s.end {
			return s, start
		}
		start = s.end
	}
	return &spans[len(spans)-1], start
}

// fastAtan2Turn returns atan2(y, x) / (2*pi) in [-0.5, 0.5] accurate to < 9e-7
// turns using octant reduction and a Padé [7/6] rational approximation on [0, 1].
func fastAtan2Turn(y, x float64) float64 {
	const (
		n0 = 0.15915494309189535
		n1 = 0.2040447988357633
		n2 = 0.06299419425875018
		n3 = 0.00271353083127041
		d1 = 1.6153846153846154
		d2 = 0.7342657342657343
		d3 = 0.08158508158508158
	)
	ax := math.Abs(x)
	ay := math.Abs(y)
	if ax == 0 && ay == 0 {
		return 0
	}
	lo, hi := ay, ax
	swapped := false
	if ay > ax {
		lo, hi = ax, ay
		swapped = true
	}
	z := lo / hi
	u := z * z
	u2 := u * u
	turn := z * ((n0 + n1*u) + u2*(n2+n3*u)) / ((1 + d1*u) + u2*(d2+d3*u))
	if swapped {
		turn = 0.25 - turn
	}
	if x < 0 {
		turn = 0.5 - turn
	}
	if y < 0 {
		turn = -turn
	}
	return turn
}

// Draw writes the gradient over r, pixels of the target, dithered, to pix, zero
// so far, as premultiplied BGRA in rows of stride bytes. The pixels do not
// depend on r.
func (g *Gradient) Draw(pix []byte, stride int, r image.Rectangle) {
	w, h := r.Dx(), r.Dy()
	if w <= 0 || h <= 0 {
		return
	}
	switch g.kind {
	case gradLinear:
		g.drawLinear(pix, stride, r, w, h)
	case gradRadial:
		g.drawRadial(pix, stride, r, w, h)
	case gradConic:
		g.drawConic(pix, stride, r, w, h)
	}
}

func (g *Gradient) drawLinear(pix []byte, stride int, r image.Rectangle, w, h int) {
	tx, ty, t0 := g.tx, g.ty, g.t0
	spread := g.spread
	allOpaque := g.allOpaque
	allSpans := g.spans
	minX, minY := r.Min.X, r.Min.Y
	split(h, w*h, func(from, to int) {
		var s *span
		start, end := math.Inf(1), math.Inf(-1)
		if spread == driver.SpreadPad && allOpaque {
			var pk0, pk1, pk2, pb0, pb1, pb2 float64
			for y := from; y < to; y++ {
				tRow := ty*(float64(minY+y)+0.5) + t0
				rises := &pattern[(minY+y)&(Side-1)]
				out := pix[stride*y:][:4*w]
				for x := range w {
					t := tx*(float64(minX+x)+0.5) + tRow
					if t < start || t >= end {
						s, start = findSpan(allSpans, t)
						end = s.end
						pk0, pk1, pk2 = s.pk[0], s.pk[1], s.pk[2]
						pb0, pb1, pb2 = s.pb[0], s.pb[1], s.pb[2]
					}
					up := rises[(minX+x)&(Side-1)]
					o := out[4*x : 4*x+4 : 4*x+4]
					o[0] = byte(min(pk0*t+pb0, 255) + up)
					o[1] = byte(min(pk1*t+pb1, 255) + up)
					o[2] = byte(min(pk2*t+pb2, 255) + up)
					o[3] = 255
				}
			}
			return
		}
		var k0, k1, k2, ka, b0, b1, b2, ba float64
		if spread == driver.SpreadPad {
			for y := from; y < to; y++ {
				tRow := ty*(float64(minY+y)+0.5) + t0
				rises := &pattern[(minY+y)&(Side-1)]
				out := pix[stride*y:][:4*w]
				for x := range w {
					t := tx*(float64(minX+x)+0.5) + tRow
					if t < start || t >= end {
						s, start = findSpan(allSpans, t)
						end = s.end
						k0, k1, k2, ka = s.k[0], s.k[1], s.k[2], s.ka
						b0, b1, b2, ba = s.b[0], s.b[1], s.b[2], s.ba
					}
					up := rises[(minX+x)&(Side-1)]
					a := ka*t + ba
					o := out[4*x : 4*x+4 : 4*x+4]
					o[3] = byte(a + up)
					o[0] = byte(a*min(k0*t+b0, 1) + up)
					o[1] = byte(a*min(k1*t+b1, 1) + up)
					o[2] = byte(a*min(k2*t+b2, 1) + up)
				}
			}
			return
		}
		for y := from; y < to; y++ {
			tRow := ty*(float64(minY+y)+0.5) + t0
			rises := &pattern[(minY+y)&(Side-1)]
			out := pix[stride*y:][:4*w]
			for x := range w {
				t := tx*(float64(minX+x)+0.5) + tRow
				if spread == driver.SpreadRepeat {
					t -= math.Floor(t)
				} else {
					if t = math.Mod(math.Abs(t), 2); t > 1 {
						t = 2 - t
					}
				}
				if t < start || t >= end {
					s, start = findSpan(allSpans, t)
					end = s.end
					k0, k1, k2, ka = s.k[0], s.k[1], s.k[2], s.ka
					b0, b1, b2, ba = s.b[0], s.b[1], s.b[2], s.ba
				}
				up := rises[(minX+x)&(Side-1)]
				a := ka*t + ba
				o := out[4*x : 4*x+4 : 4*x+4]
				o[3] = byte(a + up)
				o[0] = byte(a*min(k0*t+b0, 1) + up)
				o[1] = byte(a*min(k1*t+b1, 1) + up)
				o[2] = byte(a*min(k2*t+b2, 1) + up)
			}
		}
	})
}

func (g *Gradient) drawRadial(pix []byte, stride int, r image.Rectangle, w, h int) {
	m := g.m
	x0, y0, r0 := g.x0, g.y0, g.r0
	dx, dy, dr := g.dx, g.dy, g.dr
	aCoeff, invA := g.a, g.invA
	r0r0, r0dr := g.r0r0, g.r0dr
	concentric, invDr := g.concentric, g.invDr
	spread := g.spread
	allOpaque := g.allOpaque
	allSpans := g.spans
	minX, minY := r.Min.X, r.Min.Y
	split(h, w*h, func(from, to int) {
		var s *span
		start, end := math.Inf(1), math.Inf(-1)
		if concentric && spread == driver.SpreadPad && allOpaque {
			var pk0, pk1, pk2, pb0, pb1, pb2 float64
			for y := from; y < to; y++ {
				py := float64(minY+y) + 0.5
				ex := m[2]*py + m[4] - x0
				ey := m[3]*py + m[5] - y0
				rises := &pattern[(minY+y)&(Side-1)]
				out := pix[stride*y:][:4*w]
				for x := range w {
					px := float64(minX+x) + 0.5
					gx := m[0]*px + ex
					gy := m[1]*px + ey
					t := (math.Sqrt(gx*gx+gy*gy) - r0) * invDr
					if t < start || t >= end {
						s, start = findSpan(allSpans, t)
						end = s.end
						pk0, pk1, pk2 = s.pk[0], s.pk[1], s.pk[2]
						pb0, pb1, pb2 = s.pb[0], s.pb[1], s.pb[2]
					}
					up := rises[(minX+x)&(Side-1)]
					o := out[4*x : 4*x+4 : 4*x+4]
					o[0] = byte(min(pk0*t+pb0, 255) + up)
					o[1] = byte(min(pk1*t+pb1, 255) + up)
					o[2] = byte(min(pk2*t+pb2, 255) + up)
					o[3] = 255
				}
			}
			return
		}
		var k0, k1, k2, ka, b0, b1, b2, ba float64
		if concentric {
			for y := from; y < to; y++ {
				py := float64(minY+y) + 0.5
				ex := m[2]*py + m[4] - x0
				ey := m[3]*py + m[5] - y0
				rises := &pattern[(minY+y)&(Side-1)]
				out := pix[stride*y:][:4*w]
				for x := range w {
					px := float64(minX+x) + 0.5
					gx := m[0]*px + ex
					gy := m[1]*px + ey
					t := (math.Sqrt(gx*gx+gy*gy) - r0) * invDr
					if spread != driver.SpreadPad {
						if spread == driver.SpreadRepeat {
							t -= math.Floor(t)
						} else {
							if t = math.Mod(math.Abs(t), 2); t > 1 {
								t = 2 - t
							}
						}
					}
					if t < start || t >= end {
						s, start = findSpan(allSpans, t)
						end = s.end
						k0, k1, k2, ka = s.k[0], s.k[1], s.k[2], s.ka
						b0, b1, b2, ba = s.b[0], s.b[1], s.b[2], s.ba
					}
					up := rises[(minX+x)&(Side-1)]
					a := ka*t + ba
					o := out[4*x : 4*x+4 : 4*x+4]
					o[3] = byte(a + up)
					o[0] = byte(a*min(k0*t+b0, 1) + up)
					o[1] = byte(a*min(k1*t+b1, 1) + up)
					o[2] = byte(a*min(k2*t+b2, 1) + up)
				}
			}
			return
		}
		for y := from; y < to; y++ {
			py := float64(minY+y) + 0.5
			ex := m[2]*py + m[4] - x0
			ey := m[3]*py + m[5] - y0
			rises := &pattern[(minY+y)&(Side-1)]
			out := pix[stride*y:][:4*w]
			for x := range w {
				px := float64(minX+x) + 0.5
				gx := m[0]*px + ex
				gy := m[1]*px + ey
				b := gx*dx + gy*dy + r0dr
				c := gx*gx + gy*gy - r0r0
				var t float64
				if aCoeff == 0 {
					if b == 0 {
						continue
					}
					t = c / (2 * b)
					if r0+t*dr < 0 || math.IsNaN(t) {
						continue
					}
				} else {
					disc := b*b - aCoeff*c
					if disc < 0 {
						continue
					}
					root := math.Sqrt(disc)
					t1, t2 := (b+root)*invA, (b-root)*invA
					if t1 < t2 {
						t1, t2 = t2, t1
					}
					if r0+t1*dr >= 0 {
						t = t1
					} else if r0+t2*dr >= 0 {
						t = t2
					} else {
						continue
					}
					if math.IsNaN(t) {
						continue
					}
				}
				if spread != driver.SpreadPad {
					if spread == driver.SpreadRepeat {
						t -= math.Floor(t)
					} else {
						if t = math.Mod(math.Abs(t), 2); t > 1 {
							t = 2 - t
						}
					}
				}
				if t < start || t >= end {
					s, start = findSpan(allSpans, t)
					end = s.end
					k0, k1, k2, ka = s.k[0], s.k[1], s.k[2], s.ka
					b0, b1, b2, ba = s.b[0], s.b[1], s.b[2], s.ba
				}
				up := rises[(minX+x)&(Side-1)]
				a := ka*t + ba
				o := out[4*x : 4*x+4 : 4*x+4]
				o[3] = byte(a + up)
				o[0] = byte(a*min(k0*t+b0, 1) + up)
				o[1] = byte(a*min(k1*t+b1, 1) + up)
				o[2] = byte(a*min(k2*t+b2, 1) + up)
			}
		}
	})
}

func (g *Gradient) drawConic(pix []byte, stride int, r image.Rectangle, w, h int) {
	m := g.m
	cx, cy, fromTurn := g.cx, g.cy, g.fromTurn
	allOpaque := g.allOpaque
	allSpans := g.spans
	minX, minY := r.Min.X, r.Min.Y
	split(h, w*h, func(from, to int) {
		var s *span
		start, end := math.Inf(1), math.Inf(-1)
		if allOpaque {
			var pk0, pk1, pk2, pb0, pb1, pb2 float64
			for y := from; y < to; y++ {
				py := float64(minY+y) + 0.5
				ex := m[2]*py + m[4] - cx
				ey := m[3]*py + m[5] - cy
				rises := &pattern[(minY+y)&(Side-1)]
				out := pix[stride*y:][:4*w]
				for x := range w {
					px := float64(minX+x) + 0.5
					t := fastAtan2Turn(m[1]*px+ey, m[0]*px+ex) - fromTurn
					t -= math.Floor(t)
					if math.IsNaN(t) {
						continue
					}
					if t < start || t >= end {
						s, start = findSpan(allSpans, t)
						end = s.end
						pk0, pk1, pk2 = s.pk[0], s.pk[1], s.pk[2]
						pb0, pb1, pb2 = s.pb[0], s.pb[1], s.pb[2]
					}
					up := rises[(minX+x)&(Side-1)]
					o := out[4*x : 4*x+4 : 4*x+4]
					o[0] = byte(min(pk0*t+pb0, 255) + up)
					o[1] = byte(min(pk1*t+pb1, 255) + up)
					o[2] = byte(min(pk2*t+pb2, 255) + up)
					o[3] = 255
				}
			}
			return
		}
		var k0, k1, k2, ka, b0, b1, b2, ba float64
		for y := from; y < to; y++ {
			py := float64(minY+y) + 0.5
			ex := m[2]*py + m[4] - cx
			ey := m[3]*py + m[5] - cy
			rises := &pattern[(minY+y)&(Side-1)]
			out := pix[stride*y:][:4*w]
			for x := range w {
				px := float64(minX+x) + 0.5
				t := fastAtan2Turn(m[1]*px+ey, m[0]*px+ex) - fromTurn
				t -= math.Floor(t)
				if math.IsNaN(t) {
					continue
				}
				if t < start || t >= end {
					s, start = findSpan(allSpans, t)
					end = s.end
					k0, k1, k2, ka = s.k[0], s.k[1], s.k[2], s.ka
					b0, b1, b2, ba = s.b[0], s.b[1], s.b[2], s.ba
				}
				up := rises[(minX+x)&(Side-1)]
				a := ka*t + ba
				o := out[4*x : 4*x+4 : 4*x+4]
				o[3] = byte(a + up)
				o[0] = byte(a*min(k0*t+b0, 1) + up)
				o[1] = byte(a*min(k1*t+b1, 1) + up)
				o[2] = byte(a*min(k2*t+b2, 1) + up)
			}
		}
	})
}
