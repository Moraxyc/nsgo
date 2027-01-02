package windows

import (
	"math"

	"github.com/nsgo-dev/nsgo/internal/driver"
)

const (
	// dxgiStatusOccluded is DXGI_STATUS_OCCLUDED, a non-error Present/Present1
	// status indicating the window is occluded and no flip occurred.
	dxgiStatusOccluded uint32 = 0x087A0001
)

// presentedOK reports whether a Present/Present1 HRESULT represents an actual
// swap-chain presentation (succeeded and not DXGI_STATUS_OCCLUDED).
func presentedOK(hr uintptr) bool {
	return int32(hr) >= 0 && uint32(hr) != dxgiStatusOccluded
}

// rect is Win32's RECT: pixel bounds in client coordinates.
type rect struct{ Left, Top, Right, Bottom int32 }

func (r rect) empty() bool { return r.Right <= r.Left || r.Bottom <= r.Top }

func (r rect) intersect(o rect) rect {
	return rect{max(r.Left, o.Left), max(r.Top, o.Top), min(r.Right, o.Right), min(r.Bottom, o.Bottom)}
}

func (r rect) union(o rect) rect {
	return rect{min(r.Left, o.Left), min(r.Top, o.Top), max(r.Right, o.Right), max(r.Bottom, o.Bottom)}
}

func (r rect) area() int64 {
	if r.empty() {
		return 0
	}
	return int64(r.Right-r.Left) * int64(r.Bottom-r.Top)
}

func (r rect) touches(o rect) bool {
	return r.Left <= o.Right && o.Left <= r.Right && r.Top <= o.Bottom && o.Top <= r.Bottom
}

func (r rect) intersects(o rect) bool {
	return r.Left < o.Right && o.Left < r.Right && r.Top < o.Bottom && o.Top < r.Bottom
}

func (r rect) contains(o rect) bool {
	return r.Left <= o.Left && r.Top <= o.Top && r.Right >= o.Right && r.Bottom >= o.Bottom
}

// backdropRegion is one backdrop-reading area in pixel coordinates: write is
// where the view paints its effect, and read is the target area the effect
// samples (write plus its blur halo, or for Liquid Glass the full view box plus
// its blur halo because the lens refracts within the box).
type backdropRegion struct {
	write rect
	read  rect
}

// glassBlur returns the Gaussian blur standard deviation in DIPs for a Liquid
// Glass view of width w and height h.
func glassBlur(kind driver.GlassEffect, w, h float32) float32 {
	if kind == driver.GlassClear {
		return 1
	}
	return min(max(min(w, h)*0.035, 1), 10)
}

// expandBackdropRects grows merged damage rectangles to account for views that
// sample the render target behind them (Liquid Glass, blurred backdrop filters,
// scroll edge effects):
//   - when forDraw is false (changed / Present1 rects), any damage intersecting
//     a region's read rect adds its write rect, since changes behind the view
//     spread across its visible box;
//   - when forDraw is true (drawn back-buffer rects), any damage intersecting a
//     region's write rect adds its read rect, so the pass clears and redraws
//     every pixel the view's blur and lens refraction sample instead of reading
//     stale glass or sibling pixels outside the dirty rectangle.
//
// Expansion iterates with merged to a fixed point because growing or merging
// rectangles can reach neighboring or nested backdrop views.
func expandBackdropRects(rs []rect, regions []backdropRegion, forDraw bool) []rect {
	rs = merged(rs)
	if len(rs) == 0 || len(regions) == 0 {
		return rs
	}
	var stackAdded [32]bool
	var added []bool
	if len(regions) <= len(stackAdded) {
		added = stackAdded[:len(regions)]
	} else {
		added = make([]bool, len(regions))
	}
	for {
		grew := false
		for i, reg := range regions {
			if added[i] {
				continue
			}
			trigger, add := reg.read, reg.write
			if forDraw {
				trigger, add = reg.write, reg.read
			}
			if trigger.empty() || add.empty() {
				added[i] = true
				continue
			}
			hit := false
			for _, r := range rs {
				if r.intersects(trigger) {
					hit = true
					break
				}
			}
			if !hit {
				continue
			}
			added[i] = true
			covered := false
			for _, r := range rs {
				if r.contains(add) {
					covered = true
					break
				}
			}
			if !covered {
				rs = append(rs, add)
				grew = true
			}
		}
		if !grew {
			return rs
		}
		rs = merged(rs)
	}
}

// maxDamage is the most areas a frame draws in.
const maxDamage = 24

// merged joins the rectangles of rs that touch, or whose union covers
// little more than they do, then the pairs whose union adds least, until
// at most maxDamage are left.
func merged(rs []rect) []rect {
	n := 0
	for _, r := range rs {
		if !r.empty() {
			rs[n] = r
			n++
		}
	}
	rs = rs[:n]
	for joined := true; joined; {
		joined = false
		for i := 0; i < len(rs); i++ {
			for j := i + 1; j < len(rs); {
				u := rs[i].union(rs[j])
				if rs[i].touches(rs[j]) || u.area() <= rs[i].area()+rs[j].area() {
					rs[i] = u
					rs[j] = rs[len(rs)-1]
					rs = rs[:len(rs)-1]
					joined = true
					// Re-check against remaining rects from i+1 since rs[i] grew.
					j = i + 1
					continue
				}
				j++
			}
		}
	}
	if len(rs) <= maxDamage {
		return rs
	}
	// Maintain each rect's cached area and nearest-merge partner so shrinking from N to
	// maxDamage avoids recomputing all O(N^2) pairs on every merge step.
	var (
		stackAreas   [256]int64
		stackCost    [256]int64
		stackPartner [256]int
		areas        []int64
		bestCost     []int64
		partner      []int
	)
	if len(rs) <= len(stackAreas) {
		areas = stackAreas[:len(rs)]
		bestCost = stackCost[:len(rs)]
		partner = stackPartner[:len(rs)]
	} else {
		areas = make([]int64, len(rs))
		bestCost = make([]int64, len(rs))
		partner = make([]int, len(rs))
	}
	for i := range rs {
		areas[i] = rs[i].area()
		bestCost[i] = math.MaxInt64
		partner[i] = -1
	}
	pairCost := func(i, j int) int64 {
		return rs[i].union(rs[j]).area() - areas[i] - areas[j]
	}
	for i := range rs {
		for j := i + 1; j < len(rs); j++ {
			c := pairCost(i, j)
			if c < bestCost[i] {
				bestCost[i], partner[i] = c, j
			}
			if c < bestCost[j] {
				bestCost[j], partner[j] = c, i
			}
		}
	}
	recompute := func(k, limit int) {
		bc, bp := int64(math.MaxInt64), -1
		rk, ak := rs[k], areas[k]
		for j := range limit {
			if j == k {
				continue
			}
			if c := rk.union(rs[j]).area() - ak - areas[j]; c < bc {
				bc, bp = c, j
			}
		}
		bestCost[k], partner[k] = bc, bp
	}
	for len(rs) > maxDamage {
		bi := 0
		best := bestCost[0]
		for i := 1; i < len(rs); i++ {
			if bestCost[i] < best {
				bi, best = i, bestCost[i]
			}
		}
		bj := partner[bi]
		if bj < bi {
			bi, bj = bj, bi
		}
		rs[bi] = rs[bi].union(rs[bj])
		areas[bi] = rs[bi].area()
		last := len(rs) - 1
		if bj != last {
			rs[bj] = rs[last]
			areas[bj] = areas[last]
			bestCost[bj] = bestCost[last]
			partner[bj] = partner[last]
		}
		rs = rs[:last]
		areas = areas[:last]
		bestCost = bestCost[:last]
		partner = partner[:last]
		for k := range rs {
			if partner[k] == last {
				partner[k] = bj
			}
		}
		recompute(bi, len(rs))
		for k := range rs {
			if k == bi {
				continue
			}
			if partner[k] == bi || partner[k] == bj || partner[k] < 0 {
				recompute(k, len(rs))
			} else if c := pairCost(k, bi); c < bestCost[k] {
				bestCost[k], partner[k] = c, bi
			}
		}
	}
	return rs
}

type innerClipKind uint8

const (
	innerClipPath innerClipKind = iota
	innerClipRect
	innerClipUniformRounded
)

// classifyInnerClip picks the cheapest Direct2D clip for a padding box's
// inner corner radii: an axis-aligned clip for square inner corners, a
// rounded-rectangle geometry for uniform circular corners, else a path.
func classifyInnerClip(inner [4][2]float64, continuous bool) (float32, innerClipKind) {
	if inner[0][0] <= 0 && inner[0][1] <= 0 &&
		inner[1][0] <= 0 && inner[1][1] <= 0 &&
		inner[2][0] <= 0 && inner[2][1] <= 0 &&
		inner[3][0] <= 0 && inner[3][1] <= 0 {
		return 0, innerClipRect
	}
	r := inner[0][0]
	if !continuous && r > 0 &&
		inner[0][1] == r &&
		inner[1][0] == r && inner[1][1] == r &&
		inner[2][0] == r && inner[2][1] == r &&
		inner[3][0] == r && inner[3][1] == r {
		return float32(r), innerClipUniformRounded
	}
	return 0, innerClipPath
}

// formatKey identifies a reusable configured IDWriteTextFormat.
type formatKey struct {
	family   string
	language string
	weight   driver.FontWeight
	italic   bool
	axes     string
	size     float32
	align    driver.TextAlign
	rtl      bool
	vertical bool
	wrap     uint32
	step     float32
	baseline float32
	trim     bool
}
