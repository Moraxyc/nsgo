package driver

import (
	"math"
	"math/bits"
	"slices"
	"sync"
)

// VertexQuads appends the sprites that draw op as DrawAtlas draws its own, for backends that play images natively and meshes only by rasterizing them. It reports false, with dst as it was, unless op is all quads: each two triangles over a parallelogram, mirrored or not, that show an upright rectangle of the image in one color.
func (d *Drawing) VertexQuads(op *DrawOp, dst []AtlasSprite) ([]AtlasSprite, bool) {
	vertices := d.MeshVertices(op)
	if len(vertices) == 0 || len(vertices)%6 != 0 {
		return dst, false
	}
	start := len(dst)
	dst = slices.Grow(dst, len(vertices)/6)
	for i := 0; i < len(vertices); i += 6 {
		sprite, ok := quadSprite(vertices[i : i+6])
		if !ok {
			return dst[:start], false
		}
		dst = append(dst, sprite)
	}
	return dst, true
}

// quadSlack is how far, in points, a quad's fourth corner may lie from the parallelogram of the others, for corners that were turned and scaled in float32.
const quadSlack = 1. / 128

// quadSprite returns the sprite that draws two triangles, if one does.
func quadSprite(v []CanvasVertex) (AtlasSprite, bool) {
	_ = v[5]
	c0 := v[0].Color
	loX, loY := v[0].TexCoord.X, v[0].TexCoord.Y
	hiX, hiY := loX, loY
	for i := 1; i < 6; i++ {
		p := &v[i]
		if p.Color != c0 && (p.Color != 0 || c0 != 0xffffffff) && (p.Color != 0xffffffff || c0 != 0) {
			return AtlasSprite{}, false
		}
		tx, ty := p.TexCoord.X, p.TexCoord.Y
		if tx < loX {
			loX = tx
		} else if tx > hiX {
			hiX = tx
		}
		if ty < loY {
			loY = ty
		} else if ty > hiY {
			hiY = ty
		}
	}
	if loX < 0 || loY < 0 || loX == hiX || loY == hiY {
		return AtlasSprite{}, false
	}
	// The canvas points of the image rectangle's corners, whose bits tell right from left and bottom from top.
	var at [4]Point
	var seen uint8
	var t0, t1 uint8
	for i := range 6 {
		p := &v[i]
		var corner uint8
		switch p.TexCoord.X {
		case loX:
		case hiX:
			corner |= 1
		default:
			return AtlasSprite{}, false
		}
		switch p.TexCoord.Y {
		case loY:
		case hiY:
			corner |= 2
		default:
			return AtlasSprite{}, false
		}
		bit := uint8(1) << corner
		if seen&bit != 0 && at[corner] != p.Position {
			return AtlasSprite{}, false
		}
		seen |= bit
		if i < 3 {
			t0 |= bit
		} else {
			t1 |= bit
		}
		at[corner] = p.Position
	}
	// Two triangles cover the rectangle when they share a diagonal.
	if common := t0 & t1; seen != 15 || common != 0b1001 && common != 0b0110 {
		return AtlasSprite{}, false
	}
	x0, y0 := float64(at[0].X), float64(at[0].Y)
	ax, ay := float64(at[1].X)-x0, float64(at[1].Y)-y0
	bx, by := float64(at[2].X)-x0, float64(at[2].Y)-y0
	if math.Abs(float64(at[3].X)-x0-ax-bx) > quadSlack || math.Abs(float64(at[3].Y)-y0-ay-by) > quadSlack || ax*by == ay*bx {
		return AtlasSprite{}, false
	}
	invW, invH := 1/(float64(hiX)-float64(loX)), 1/(float64(hiY)-float64(loY))
	return AtlasSprite{
		Rect:      Bounds{Origin: Point{X: loX, Y: loY}, Size: Size{Width: hiX - loX, Height: hiY - loY}},
		Transform: AtlasTransform{A: float32(ax * invW), B: float32(ay * invW), C: float32(bx * invH), D: float32(by * invH), TX: float32(x0), TY: float32(y0)},
		Color:     c0,
	}, true
}

// fewSprites is how many sprites SpritesAbut compares each with each. Particles this few hardly ever lie edge to edge by chance.
const fewSprites = 32

type quadCorners [4][2]float64

type abutScratch struct {
	heads   []int32
	next    []int32
	corners []quadCorners
}

var abutPool = sync.Pool{
	New: func() any { return &abutScratch{} },
}

func cornersOf(s *AtlasSprite) quadCorners {
	t := &s.Transform
	w, h := float64(s.Rect.Size.Width), float64(s.Rect.Size.Height)
	ax, ay, bx, by := float64(t.A)*w, float64(t.B)*w, float64(t.C)*h, float64(t.D)*h
	x, y := float64(t.TX), float64(t.TY)
	return quadCorners{
		{x, y},
		{x + ax, y + ay},
		{x + ax + bx, y + ay + by},
		{x + bx, y + by},
	}
}

// SpritesAbut reports whether two of sprites share part of an edge from its two sides, at most slack points apart, as the tiles of a map do. Drawn one by one with smoothed edges, the background would show between them.
//
// Past fewSprites it takes only sprites that share a corner as well, as some of any tiles do, because upright particles strewn over a canvas soon have two that line up by chance. It also reports true for so many corners in one place that comparing them would take longer than a raster of what little they cover.
func SpritesAbut(sprites []AtlasSprite, slack float64) bool {
	if len(sprites) <= fewSprites {
		var quads [fewSprites]quadSides
		for i := range sprites {
			quads[i] = sidesOf(&sprites[i])
			for j := range i {
				if quads[i].abuts(&quads[j], slack) {
					return true
				}
			}
		}
		return false
	}
	// Corners by the cell of a grid they lie in, chained from a table of hashes.
	invCell := 1.0 / (8 * slack)
	size := 1 << bits.Len(uint(len(sprites)*4))
	mask := uint64(size - 1)

	sc := abutPool.Get().(*abutScratch)
	if cap(sc.heads) < size {
		sc.heads = make([]int32, size)
	} else {
		sc.heads = sc.heads[:size]
		clear(sc.heads)
	}
	needNext := len(sprites) * 4
	if cap(sc.next) < needNext {
		sc.next = make([]int32, 0, needNext)
	} else {
		sc.next = sc.next[:0]
	}
	if cap(sc.corners) < len(sprites) {
		sc.corners = make([]quadCorners, len(sprites))
	} else {
		sc.corners = sc.corners[:len(sprites)]
	}
	defer func() {
		// Don't retain oversized buffers indefinitely.
		if cap(sc.heads) <= 65536 && cap(sc.corners) <= 8192 {
			abutPool.Put(sc)
		}
	}()

	heads := sc.heads
	next := sc.next
	corners := sc.corners
	left := 64 * len(sprites)
	for i := range sprites {
		qc := cornersOf(&sprites[i])
		corners[i] = qc
		var slots [4]int
		var qSides quadSides
		haveSides := false
		for k := range 4 {
			x, y := qc[k][0], qc[k][1]
			cx := math.Floor(x * invCell)
			cy := math.Floor(y * invCell)
			h := uint64(int64(cx))*0x9e3779b97f4a7c15 ^ uint64(int64(cy))*0xc2b2ae3d27d4eb4f
			s := int((h ^ h>>29) & mask)
			slots[k] = s
			// A corner near its cell's edge may meet one in the next.
			x0, x1 := math.Floor((x-slack)*invCell), math.Floor((x+slack)*invCell)
			y0, y1 := math.Floor((y-slack)*invCell), math.Floor((y+slack)*invCell)
			if x0 == x1 && y0 == y1 {
				for n := heads[s]; n > 0; n = next[n-1] {
					if left--; left < 0 {
						return true
					}
					oi := (n - 1) >> 2
					c := corners[oi][(n-1)&3]
					if math.Abs(c[0]-x) <= slack && math.Abs(c[1]-y) <= slack {
						if !haveSides {
							qSides = sidesOf(&sprites[i])
							haveSides = true
						}
						oSides := sidesOf(&sprites[oi])
						if qSides.abuts(&oSides, slack) {
							return true
						}
					}
				}
				continue
			}
			for gy := y0; gy <= y1; gy++ {
				for gx := x0; gx <= x1; gx++ {
					gh := uint64(int64(gx))*0x9e3779b97f4a7c15 ^ uint64(int64(gy))*0xc2b2ae3d27d4eb4f
					for n := heads[int((gh^gh>>29)&mask)]; n > 0; n = next[n-1] {
						if left--; left < 0 {
							return true
						}
						oi := (n - 1) >> 2
						c := corners[oi][(n-1)&3]
						if math.Abs(c[0]-x) <= slack && math.Abs(c[1]-y) <= slack {
							if !haveSides {
								qSides = sidesOf(&sprites[i])
								haveSides = true
							}
							oSides := sidesOf(&sprites[oi])
							if qSides.abuts(&oSides, slack) {
								return true
							}
						}
					}
				}
			}
		}
		for _, at := range slots {
			next = append(next, heads[at])
			heads[at] = int32(len(next))
		}
	}
	sc.next = next
	return false
}

// quadSides are a quad's edges, all running the same way round whether it is mirrored or not, so those two quads share oppose each other.
type quadSides [4]quadSide

// quadSide is an edge: the corner it starts at, its direction and its length.
type quadSide struct{ x, y, dx, dy, long float64 }

func sidesOf(s *AtlasSprite) (q quadSides) {
	t := &s.Transform
	w, h := float64(s.Rect.Size.Width), float64(s.Rect.Size.Height)
	ax, ay, bx, by := float64(t.A)*w, float64(t.B)*w, float64(t.C)*h, float64(t.D)*h
	if ax*by < ay*bx {
		ax, ay, bx, by = bx, by, ax, ay
	}
	x, y := float64(t.TX), float64(t.TY)
	al, bl := math.Sqrt(ax*ax+ay*ay), math.Sqrt(bx*bx+by*by)
	return quadSides{
		{x, y, ax / al, ay / al, al},
		{x + ax, y + ay, bx / bl, by / bl, bl},
		{x + ax + bx, y + ay + by, -ax / al, -ay / al, al},
		{x + bx, y + by, -bx / bl, -by / bl, bl},
	}
}

func (q *quadSides) abuts(o *quadSides, slack float64) bool {
	for i := range q {
		for j := range o {
			if q[i].abuts(&o[j], slack) {
				return true
			}
		}
	}
	return false
}

func (s *quadSide) abuts(o *quadSide, slack float64) bool {
	if s.dx*o.dx+s.dy*o.dy > -.9 {
		return false
	}
	// Along s, o runs back from its start to its end.
	x, y := o.x-s.x, o.y-s.y
	from, apart := s.dx*x+s.dy*y, s.dx*y-s.dy*x
	turn := s.dx*o.dy - s.dy*o.dx
	to := from - o.long
	lo, hi := max(to, 0), min(from, s.long)
	// How far apart they lie at both ends of the part they share.
	return hi-lo > slack && math.Abs(apart+turn*(from-lo)) <= slack && math.Abs(apart+turn*(from-hi)) <= slack
}
