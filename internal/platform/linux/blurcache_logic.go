package linux

import (
	"math"
	"slices"

	"github.com/nsgo-dev/nsgo/internal/driver"
)

// This file builds on every system so unit tests verify Linux's blurred-view
// texture cache policy, invalidation predicates, pixel-aligned bounds math,
// and bounded LRU byte eviction on any host.

const (
	// maxBlurCacheBytes caps total cached blurred-view GdkTexture memory per
	// window (32 MiB: room for ~45 Aurora-sized blobs at 1x or ~11 at 2x).
	maxBlurCacheBytes = 32 << 20
	// maxBlurCacheEdge caps either pixel side of a single cached blurred-view
	// texture so huge blurred containers fall back to live GskBlurNode.
	maxBlurCacheEdge = 2048
)

// hasBlurFilter reports whether filters contain at least one positive Gaussian
// blur filter. Views with only color matrices or drop shadows keep live GSK
// filter nodes so sharp foreground content stays crisp under scale transforms.
func hasBlurFilter(filters []driver.Filter) bool {
	for _, f := range filters {
		if f.Kind == driver.FilterBlur && f.Amount > 0 {
			return true
		}
	}
	return false
}

// filtersEqual reports whether a and b describe the same filter chain.
func filtersEqual(a, b []driver.Filter) bool {
	return slices.EqualFunc(a, b, driver.Filter.Equal)
}

// blurContentEffectsEqual reports whether a and b have the same effects drawn
// inside pushFilters (ignoring ClipPath and Mask, which apply outside filters).
func blurContentEffectsEqual(a, b *driver.Effects) bool {
	if a == b {
		return true
	}
	var ea, eb driver.Effects
	if a != nil {
		ea = *a
	}
	if b != nil {
		eb = *b
	}
	if ea.BackgroundClipText != eb.BackgroundClipText {
		return false
	}
	if !slices.EqualFunc(ea.Shadows, eb.Shadows, driver.BoxShadow.Equal) {
		return false
	}
	if len(ea.Gradients) != len(eb.Gradients) {
		return false
	}
	for i := range ea.Gradients {
		if !ea.Gradients[i].Equal(&eb.Gradients[i]) {
			return false
		}
	}
	if !filtersEqual(ea.Filters, eb.Filters) {
		return false
	}
	return filtersEqual(ea.BackdropFilters, eb.BackdropFilters)
}

// blurContentStyleChanged reports whether changing a view's style from old to
// next changes anything rendered inside pushFilters. Transform, origin,
// opacity, blend mode, visibility, backface culling, keyframes, cursor,
// clip-path, and mask sit outside pushFilters and do not invalidate a cached
// blurred texture.
func blurContentStyleChanged(old, next *driver.ViewStyle) bool {
	if old == next {
		return false
	}
	return old.Background != next.Background ||
		old.CornerRadius != next.CornerRadius ||
		old.Corners != next.Corners ||
		old.ContinuousCorners != next.ContinuousCorners ||
		old.BorderWidth != next.BorderWidth ||
		old.BorderColor != next.BorderColor ||
		old.Borders != next.Borders ||
		old.BorderColors != next.BorderColors ||
		old.BorderStyle != next.BorderStyle ||
		old.Outline != next.Outline ||
		old.Clip != next.Clip ||
		old.ShadowColor != next.ShadowColor ||
		old.ShadowOffset != next.ShadowOffset ||
		old.ShadowRadius != next.ShadowRadius ||
		old.TintColor != next.TintColor ||
		old.Material != next.Material ||
		old.Glass != next.Glass ||
		!blurContentEffectsEqual(old.Effects, next.Effects)
}

// blurAnimatedContentChanged reports whether changing a view's bound animated
// values from old to next changes anything rendered inside pushFilters.
// Transform channels and opacity apply outside pushFilters and keep the cached
// blurred texture valid.
func blurAnimatedContentChanged(old, next driver.AnimatedValues) bool {
	const contentMask = ^(driver.AnimatedTransformMask | uint16(1<<driver.PropOpacity))
	changedBits := (old.Set ^ next.Set) & contentMask
	if changedBits != 0 {
		return true
	}
	both := old.Set & next.Set & contentMask
	if both == 0 {
		return false
	}
	return old.Background != next.Background ||
		old.BorderColor != next.BorderColor ||
		old.ShadowColor != next.ShadowColor ||
		old.ShadowRadius != next.ShadowRadius ||
		old.ShadowOpacity != next.ShadowOpacity ||
		old.TextColor != next.TextColor
}

// blurTextureRect snaps a filtered render node's point bounds (x, y, w, h)
// outward to integer device pixels at scale and returns the pixel origin,
// pixel size, and point-space destination rect to draw the texture at. It
// returns ok=false when the bounds are empty, non-finite, or exceed
// maxBlurCacheEdge pixels on either side.
func blurTextureRect(bounds [4]float32, scale float32) (px0, py0, pw, ph float32, dest [4]float32, ok bool) {
	if scale <= 0 || math.IsNaN(float64(scale)) || math.IsInf(float64(scale), 0) {
		return 0, 0, 0, 0, [4]float32{}, false
	}
	bx, by, bw, bh := float64(bounds[0]), float64(bounds[1]), float64(bounds[2]), float64(bounds[3])
	if bw <= 0 || bh <= 0 ||
		math.IsNaN(bx) || math.IsNaN(by) || math.IsNaN(bw) || math.IsNaN(bh) ||
		math.IsInf(bx, 0) || math.IsInf(by, 0) || math.IsInf(bw, 0) || math.IsInf(bh, 0) {
		return 0, 0, 0, 0, [4]float32{}, false
	}
	s := float64(scale)
	x0 := math.Floor(bx * s)
	y0 := math.Floor(by * s)
	x1 := math.Ceil((bx + bw) * s)
	y1 := math.Ceil((by + bh) * s)
	w := x1 - x0
	h := y1 - y0
	if w <= 0 || h <= 0 || w > maxBlurCacheEdge || h > maxBlurCacheEdge {
		return 0, 0, 0, 0, [4]float32{}, false
	}
	px0, py0, pw, ph = float32(x0), float32(y0), float32(w), float32(h)
	dest = [4]float32{px0 / scale, py0 / scale, pw / scale, ph / scale}
	return px0, py0, pw, ph, dest, true
}

// blurCacheSlot is one tracked entry in blurCachePool.
type blurCacheSlot struct {
	key     any
	bytes   int
	onEvict func()
}

// blurCachePool enforces a per-window LRU byte budget across cached
// blurred-view textures.
type blurCachePool struct {
	limit   int
	bytes   int
	entries []blurCacheSlot
}

func (p *blurCachePool) maxBytes() int {
	if p.limit > 0 {
		return p.limit
	}
	return maxBlurCacheBytes
}

func (p *blurCachePool) len() int {
	return len(p.entries)
}

func (p *blurCachePool) index(key any) int {
	for i := range p.entries {
		if p.entries[i].key == key {
			return i
		}
	}
	return -1
}

// touch moves key to the most-recently-used position.
func (p *blurCachePool) touch(key any) {
	i := p.index(key)
	if i <= 0 {
		return
	}
	e := p.entries[i]
	copy(p.entries[1:i+1], p.entries[0:i])
	p.entries[0] = e
}

// put inserts or updates key at the most-recently-used position and evicts
// least-recently-used entries until bytes fits within the budget (keeping at
// least the newly inserted entry).
func (p *blurCachePool) put(key any, bytes int, onEvict func()) {
	if i := p.index(key); i >= 0 {
		p.bytes -= p.entries[i].bytes
		copy(p.entries[i:], p.entries[i+1:])
		p.entries = p.entries[:len(p.entries)-1]
	}
	p.entries = append(p.entries, blurCacheSlot{})
	copy(p.entries[1:], p.entries[:len(p.entries)-1])
	p.entries[0] = blurCacheSlot{key: key, bytes: bytes, onEvict: onEvict}
	p.bytes += bytes
	limit := p.maxBytes()
	for p.bytes > limit && len(p.entries) > 1 {
		last := p.entries[len(p.entries)-1]
		p.entries = p.entries[:len(p.entries)-1]
		p.bytes -= last.bytes
		if last.onEvict != nil {
			last.onEvict()
		}
	}
}

// remove drops key from the pool without invoking its onEvict callback.
func (p *blurCachePool) remove(key any) {
	i := p.index(key)
	if i < 0 {
		return
	}
	p.bytes -= p.entries[i].bytes
	copy(p.entries[i:], p.entries[i+1:])
	p.entries = p.entries[:len(p.entries)-1]
}

// clear removes every entry and calls each entry's onEvict callback.
func (p *blurCachePool) clear() {
	entries := p.entries
	p.entries = nil
	p.bytes = 0
	for _, e := range entries {
		if e.onEvict != nil {
			e.onEvict()
		}
	}
}
