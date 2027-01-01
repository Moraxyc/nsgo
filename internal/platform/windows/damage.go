//go:build windows

package windows

import (
	"math"
	"slices"
	"unsafe"

	"github.com/nsgo-dev/nsgo/internal/driver"
)

// Partial frames, as NSH's: a frame draws only what changed since the
// back buffer was last drawn, and presents only what changed since the
// last frame.
//
//   - What changed: redrawView queues a view whose drawing changed, with
//     its subtree, and notes where the last frame painted that subtree
//     (view.tree). At the frame, measure walks the paths down to the
//     queued views and records where each draws now, and the queued
//     subtrees' new areas join the old ones. A view taken out of the tree
//     is queued before it leaves; one inserted, after. redrawAll draws
//     the whole window: for what applies to all of it (the environment,
//     the window's chrome, its size) and for any change not tied to a
//     view. A paint the system asks for with nothing queued draws
//     nothing, as DWM keeps what was presented.
//   - What is drawn: the swap chain is FLIP_SEQUENTIAL with two buffers,
//     so its back buffer holds the frame of two presents ago, and a frame
//     draws its own damage and the last frame's. The areas, in pixels,
//     are merged where that costs little until at most maxDamage are
//     left, and each is cleared and drawn clipped to its axis-aligned
//     bounds. A view whose subtree meets none is left out, and so is
//     one whose subtree shows nowhere (outside a clipping ancestor), in
//     every frame.
//   - What is presented: Present1 with the frame's own areas, so DWM
//     composes only those.
//
// Windows with web views, GPU views on a composed window, materials or
// native components' windows, a view turned out of its plane in the way
// of a change, a new or resized swap chain, and the frame after a whole
// one draw the whole window. Transparent windows and panels without
// those extra layers draw and present partial frames just like opaque
// windows.

// backdropArea is a backdrop-reading area in window DIPs recorded by measure:
// write is where the view paints its effect, and read is the target area its
// blur or lens samples.
type backdropArea struct {
	write rectF
	read  rectF
}

// damage is what the next frame draws again.
type damage struct {
	whole bool
	// deferRedraws coalesces redrawPending calls while a MountBatch is being
	// applied so Win32 InvalidateRect (or tray redraw) fires at most once per batch.
	deferRedraws   int
	redrawDeferred bool
	// old are the areas, in the window's points, the queued views and
	// those taken out painted in the last frame, and those redrawArea
	// draws again.
	old    []rectF
	queued []*view
	// backdrops holds the backdrop-reading areas recorded by measure for live
	// views that sample behind themselves with a blur or lens (Liquid Glass,
	// blurred BackdropFilters, scroll edge effects).
	backdrops map[*view][]backdropArea
	// last is what the last frame changed, in pixels, all of it when
	// lastWhole.
	last      []rect
	lastWhole bool
	// prev and prevWhole are last and lastWhole of the frame before it, which a third buffer (swapChain.buffers) has not drawn either.
	prev         []rect
	prevWhole    bool
	threeBuffers bool
}

// noArea is an empty area, which union and meets ignore.
var noArea = rectF{float32(math.Inf(1)), float32(math.Inf(1)), float32(math.Inf(-1)), float32(math.Inf(-1))}

// everywhere marks an area that is not known, such as a subtree drawn
// through effects: a change of it draws the whole window.
var everywhere = rectF{float32(math.Inf(-1)), float32(math.Inf(-1)), float32(math.Inf(1)), float32(math.Inf(1))}

func union(a, b rectF) rectF {
	return rectF{min(a.left, b.left), min(a.top, b.top), max(a.right, b.right), max(a.bottom, b.bottom)}
}

func unknown(r rectF) bool { return math.IsInf(float64(r.left), -1) }

// layeredComposition reports whether the window has composition layers beyond
// its own base swap chain — web views, GPU views, portals or a DWM material —
// or has not yet attached its base visual alone.
func (w *window) layeredComposition() bool {
	if w.backdrop != 0 && w.backdrop != backdropNone {
		return true
	}
	if len(w.webs) > 0 {
		return true
	}
	c := w.composition
	if c == nil {
		return false
	}
	if c.users > 0 || len(w.gpuViews) > 0 {
		return true
	}
	return !w.baseComposed || len(c.order) != 1 || c.order[0] != c.base
}

// redrawAll has the next frame draw the whole window.
func (w *window) redrawAll() {
	w.damage.whole = true
	w.redrawPending()
}

// redrawPending has a frame draw what was queued.
func (w *window) redrawPending() {
	if !w.swapRetry.armed {
		w.swapRetry.attempts = 0
	}
	if w.damage.deferRedraws > 0 {
		w.damage.redrawDeferred = true
		return
	}
	if w.kind == driver.SurfaceTrayIcon && w.hostWindow != nil {
		w.queueTrayDraw()
		return
	}
	if w.hwnd != 0 {
		invalidateRectFn(w.hwnd)
	}
}

func (w *window) beginBatchRedraw() {
	w.damage.deferRedraws++
}

func (w *window) endBatchRedraw() {
	if w.damage.deferRedraws == 0 {
		return
	}
	w.damage.deferRedraws--
	if w.damage.deferRedraws == 0 && w.damage.redrawDeferred {
		w.damage.redrawDeferred = false
		w.redrawPending()
	}
}

// redrawView has the next frame draw v and its subtree again, where they
// were and where they are then.
func (w *window) redrawView(v *view) {
	d := &w.damage
	if v == nil || d.whole || v.field != nil && v.field == w.alertField() {
		w.redrawAll()
		return
	}
	if !v.queued {
		v.queued = true
		d.queued = append(d.queued, v)
		if !v.tree.empty() {
			d.old = append(d.old, v.tree)
		}
	}
	w.redrawPending()
}

// redrawArea has the next frame draw again area, in v's points, where v
// stays: what a canvas's animated arguments changed. A view not measured
// yet, drawn through effects or queued already is drawn again whole.
func (w *window) redrawArea(v *view, area rectF) {
	d := &w.damage
	t := v.area
	if d.whole || v.queued || v.filtered || t == (rectF{}) || unknown(t) {
		w.redrawView(v)
		return
	}
	if t.empty() {
		// It shows nowhere.
		return
	}
	size := frameOf(v).Size
	area = area.intersect(rectF{0, 0, float32(size.Width), float32(size.Height)})
	if r := mapBounds(v.world, area).intersect(v.seen); !r.empty() {
		d.old = append(d.old, r)
		w.redrawPending()
	}
}

// up returns the view v draws in.
func up(v *view) *view {
	if v.leftFrom != nil {
		return v.leftFrom
	}
	return v.parent
}

// measuring is a walk recording where views draw.
type measuring struct {
	w           *window
	perspective driver.Points
	of          driver.Size
	// inFilter is set while measuring inside one or more flat filtered
	// ancestors: outClip clips the filtered output, and pad is the
	// accumulated window-space expansion of those filters.
	inFilter bool
	outClip  rectF
	pad      rectF
}

func addPad(a, b rectF) rectF {
	return rectF{a.left + b.left, a.top + b.top, a.right + b.right, a.bottom + b.bottom}
}

func expandRect(r, pad rectF) rectF {
	if r.empty() {
		return noArea
	}
	return rectF{r.left + pad.left, r.top + pad.top, r.right + pad.right, r.bottom + pad.bottom}
}

// filterPadding returns how far filters grow a painted rectangle in window
// coordinates under world. Its left and top are <= 0 and right and bottom >= 0.
func filterPadding(world matrix, filters []driver.Filter) rectF {
	_, _, blur, shadows := driver.SplitFilters(filters)
	b := 3 * max(float32(blur), 0)
	var local rectF
	if b > 0 {
		local = rectF{-b, -b, b, b}
	}
	for _, sh := range shadows {
		if !visible(sh.Color) {
			continue
		}
		g := b + 1.5*max(float32(sh.Blur), 0)
		dx, dy := float32(sh.Offset.X), float32(sh.Offset.Y)
		local = rectF{
			left:   min(local.left, dx-g),
			top:    min(local.top, dy-g),
			right:  max(local.right, dx+g),
			bottom: max(local.bottom, dy+g),
		}
	}
	if local == (rectF{}) {
		return rectF{}
	}
	local = rectF{local.left - 1, local.top - 1, local.right + 1, local.bottom + 1}
	lin := matrix{a: world.a, b: world.b, c: world.c, d: world.d}
	return mapBounds(lin, local)
}

// measure records where root's subtree draws now: all of it, or only
// the paths down to the queued views and their subtrees.
func (w *window) measure(client rect, all bool) {
	root := w.view(w.root)
	if root == nil || w.scale <= 0 {
		return
	}
	k := float32(1 / w.scale)
	window := rectF{0, 0, float32(client.Right) * k, float32(client.Bottom) * k}
	m := measuring{w: w}
	f := frameOf(root)
	m.visit(root, identity, f.Origin.X, f.Origin.Y, window, all, false)
}

func (m *measuring) dropBackdrop(v *view) {
	if len(m.w.damage.backdrops) > 0 {
		delete(m.w.damage.backdrops, v)
	}
}

func (m *measuring) recordBackdrop(v *view, s *driver.ViewStyle, world matrix, size driver.Size, bounds, clip, inner rectF, offscreen bool) {
	if offscreen {
		m.dropBackdrop(v)
		return
	}
	hasGlass := s.Glass != driver.GlassNone
	hasBackdrop := s.Effects != nil && len(s.Effects.BackdropFilters) > 0
	hasEdges := false
	if v.kind == driver.KindScroll {
		for side := range v.scrollConfig().Edges {
			if v.scrollConfig().Edges[side].Band() > 0 {
				hasEdges = true
				break
			}
		}
	}
	if !hasGlass && !hasBackdrop && !hasEdges {
		m.dropBackdrop(v)
		return
	}
	var areas []backdropArea
	w, h := float32(size.Width), float32(size.Height)
	if (hasGlass || hasBackdrop) && w > 0 && h > 0 {
		boxWorld := mapBounds(world, bounds)
		write := boxWorld.intersect(clip)
		if !write.empty() {
			var blur float32
			if hasGlass {
				blur = glassBlur(s.Glass, w, h)
			}
			if hasBackdrop {
				_, _, bfBlur, _ := driver.SplitFilters(s.Effects.BackdropFilters)
				blur = max(blur, max(float32(bfBlur), 0))
			}
			if hasGlass || blur > 0 {
				pad := 3*blur + 2
				base := write
				if hasGlass {
					// Liquid Glass blurs the target into a texture spanning its
					// full box and refracts inward across the bezel.
					base = boxWorld
				}
				read := rectF{base.left - pad, base.top - pad, base.right + pad, base.bottom + pad}
				areas = append(areas, backdropArea{write: write, read: read})
			}
		}
	}
	if hasEdges && !inner.empty() {
		for side := range v.scrollConfig().Edges {
			e := &v.scrollConfig().Edges[side]
			band := e.Band()
			if band <= 0 {
				continue
			}
			r := driver.BandRect(driver.Side(side), size, band)
			bandBox := rectF{float32(r.Origin.X), float32(r.Origin.Y),
				float32(r.Origin.X + r.Size.Width), float32(r.Origin.Y + r.Size.Height)}
			write := mapBounds(world, bandBox).intersect(inner)
			if write.empty() {
				continue
			}
			sigma := float32(driver.HardEdgeBlur)
			if e.Drawn() == driver.EdgeEffectSoft {
				sigma = float32(driver.SoftEdgeBlur)
			}
			pad := 3*sigma + 2
			read := rectF{write.left - pad, write.top - pad, write.right + pad, write.bottom + pad}
			areas = append(areas, backdropArea{write: write, read: read})
		}
	}
	if len(areas) == 0 {
		m.dropBackdrop(v)
		return
	}
	if m.w.damage.backdrops == nil {
		m.w.damage.backdrops = map[*view][]backdropArea{}
	}
	m.w.damage.backdrops[v] = areas
}

// visit measures v, placed as painter.draw places it, inside clip;
// nonFlat says an ancestor turns out of its plane (3D transform). Unless
// all, a view neither queued nor above a queued one keeps what it recorded.
func (m *measuring) visit(v *view, parent matrix, x, y driver.Points, clip rectF, all, nonFlat bool) {
	if !all && !v.queued && !v.below {
		return
	}
	all = all || v.queued
	v.queued, v.below = false, false
	if v.viewProps().BeyondWindow && m.w.popupOf(v) != nil {
		// Its popup draws it: nothing of the window.
		v.area, v.tree, v.filtered = noArea, noArea, false
		m.dropBackdrop(v)
		m.forget(v)
		return
	}
	pl, ok := m.w.place(v, parent, x, y, m.perspective, m.of)
	if !ok {
		v.area, v.tree, v.filtered = noArea, noArea, false
		m.dropBackdrop(v)
		m.forget(v)
		return
	}
	s := pl.s
	nonFlat = nonFlat || !pl.flat
	prevInFilter, prevOutClip, prevPad := m.inFilter, m.outClip, m.pad
	if len(pl.filters) > 0 && !nonFlat {
		// Ancestor clips apply to the filter's output, not its recorded input.
		if m.inFilter {
			m.outClip = m.outClip.intersect(expandRect(clip, m.pad))
		} else {
			m.outClip = clip
		}
		clip = infinite
		m.pad = addPad(m.pad, filterPadding(pl.world, pl.filters))
		m.inFilter = true
	}
	size := frameOf(v).Size
	bounds := rectF{0, 0, float32(size.Width), float32(size.Height)}
	v.filtered = m.inFilter
	if nonFlat {
		v.area = everywhere
	} else {
		v.world, v.seen = pl.world, clip
		r := mapBounds(pl.world, viewExtent(v, s, bounds)).intersect(clip)
		if m.inFilter {
			v.area = expandRect(r, m.pad).intersect(m.outClip)
		} else {
			v.area = r
		}
		if v.area.empty() {
			v.area = noArea
		}
	}
	inner := clip
	if s.Clip || v.kind == driver.KindScroll {
		inner = clip.intersect(mapBounds(pl.world, bounds))
		if inner.empty() && !nonFlat {
			m.dropBackdrop(v)
			m.forget(v)
			v.tree = v.area
			m.inFilter, m.outClip, m.pad = prevInFilter, prevOutClip, prevPad
			return
		}
	}
	if m.inFilter && m.outClip.empty() && !nonFlat {
		m.dropBackdrop(v)
		m.forget(v)
		v.tree = noArea
		m.inFilter, m.outClip, m.pad = prevInFilter, prevOutClip, prevPad
		return
	}
	m.recordBackdrop(v, s, pl.world, size, bounds, clip, inner, m.inFilter || nonFlat)
	perspective, of := m.perspective, m.of
	m.perspective, m.of = s.ChildPerspective, size
	tree := v.area
	world := pl.world
	childWorld := world
	z := v.zoomScale()
	if z != 1 {
		childWorld = scaling(z, z).then(translation(-float64(v.offset.X), -float64(v.offset.Y))).then(world)
	}
	for _, l := range v.leaving {
		c := l.v
		if z != 1 {
			m.visit(c, childWorld, c.frame.Origin.X, c.frame.Origin.Y, inner, all, nonFlat)
		} else {
			m.visit(c, world, c.frame.Origin.X-v.offset.X, c.frame.Origin.Y-v.offset.Y, inner, all, nonFlat)
		}
		tree = union(tree, c.tree)
	}
	for _, c := range v.children {
		f := frameOf(c)
		if z != 1 {
			m.visit(c, childWorld, f.Origin.X, f.Origin.Y, inner, all, nonFlat)
		} else {
			m.visit(c, world, f.Origin.X-v.offset.X, f.Origin.Y-v.offset.Y, inner, all, nonFlat)
		}
		tree = union(tree, c.tree)
	}
	m.perspective, m.of = perspective, of
	m.inFilter, m.outClip, m.pad = prevInFilter, prevOutClip, prevPad
	v.tree = tree
}

// forget clears what v's subtree recorded, which draws nothing now.
func (m *measuring) forget(v *view) {
	for _, c := range v.children {
		if !c.queued && !c.below && !c.filtered && c.area == noArea && c.tree == noArea && len(m.w.damage.backdrops[c]) == 0 {
			continue
		}
		c.queued, c.below, c.filtered = false, false, false
		c.area, c.tree = noArea, noArea
		m.dropBackdrop(c)
		m.forget(c)
	}
	for _, l := range v.leaving {
		lv := l.v
		if !lv.queued && !lv.below && !lv.filtered && lv.area == noArea && lv.tree == noArea && len(m.w.damage.backdrops[lv]) == 0 {
			continue
		}
		lv.queued, lv.below, lv.filtered = false, false, false
		lv.area, lv.tree = noArea, noArea
		m.dropBackdrop(lv)
		m.forget(lv)
	}
}

// viewExtent returns what v paints in its own points: its style's shadows
// and outline, plus any text ink reaching past its box when the view does
// not clip.
func viewExtent(v *view, s *driver.ViewStyle, bounds rectF) rectF {
	r := extent(s, bounds)
	if !s.Clip && v.text != nil {
		if ink := v.text.inkBounds(v.content); !ink.empty() {
			r = union(r, rectF{ink.left - 1, ink.top - 1, ink.right + 1, ink.bottom + 1})
		}
	}
	return r
}

// extent is what a view with style s paints of bounds, its own points,
// with its shadows and outline: conservative, as blurs fade out.
func extent(s *driver.ViewStyle, bounds rectF) rectF {
	r := bounds
	grow := func(dx, dy, by float32) {
		r = union(r, rectF{bounds.left + dx - by, bounds.top + dy - by, bounds.right + dx + by,
			bounds.bottom + dy + by})
	}
	if visible(s.ShadowColor) {
		grow(float32(s.ShadowOffset.X), float32(s.ShadowOffset.Y), 2*max(float32(s.ShadowRadius), 0))
	}
	if e := s.Effects; e != nil {
		for _, b := range e.Shadows {
			if !b.Inset {
				grow(float32(b.Offset.X), float32(b.Offset.Y), 1.5*max(float32(b.Blur), 0)+max(float32(b.Spread), 0))
			}
		}
	}
	if o := s.Outline; o.Visible() {
		grow(0, 0, max(float32(o.Offset), 0)+float32(o.Width))
	}
	// Anti-aliasing.
	return rectF{r.left - 1, r.top - 1, r.right + 1, r.bottom + 1}
}

// idle reports whether nothing was queued: a paint the system asked
// for, which DWM needs nothing new for, since it keeps what the flip
// model presented last.
func (d *damage) idle() bool { return !d.whole && len(d.queued) == 0 && len(d.old) == 0 }

// invalidate marks every buffer of the FLIP_SEQUENTIAL swap chain out of sync
// after a failed EndDraw/Present or DXGI_STATUS_OCCLUDED, so the next frames,
// one per buffer, redraw whole before partial frames resume.
func (d *damage) invalidate() {
	d.whole = true
	d.lastWhole = true
	d.last = d.last[:0]
	d.prevWhole = true
	d.prev = d.prev[:0]
}

// frameDamage returns what the frame changes, in pixels inside the
// client area, all of the window when changedAll, and what it draws:
// that and what the last frame changed, and the one before it with three
// buffers, all of it when drawAll. whole says the frame draws all of the
// window anyway.
func (w *window) frameDamage(client rect, whole bool) (changed, drawn []rect, changedAll, drawAll bool) {
	d := &w.damage
	changedAll = whole || d.whole || d.idle()
	// The paths down to the queued views, where they are now, are
	// measured again.
	for _, v := range d.queued {
		for u := up(v); u != nil && !u.below; u = up(u) {
			u.below = true
		}
	}
	if changedAll {
		clear(d.backdrops)
	}
	w.measure(client, changedAll)
	if !changedAll {
		areas := d.old
		for _, v := range d.queued {
			if !v.deleted || v.retired {
				areas = append(areas, v.tree)
			}
		}
		for _, a := range areas {
			if unknown(a) {
				changedAll = true
				break
			}
			if r := pixels(a, w.scale).intersect(client); !r.empty() {
				changed = append(changed, r)
			}
		}
	}
	for _, v := range d.queued {
		v.queued = false
	}
	clear(d.queued)
	d.queued, d.old, d.whole = d.queued[:0], d.old[:0], false
	drawAll = changedAll || d.lastWhole || d.threeBuffers && d.prevWhole
	var stackRegions [32]backdropRegion
	var regions []backdropRegion
	if !changedAll && len(d.backdrops) > 0 && w.scale > 0 {
		regions = stackRegions[:0]
		for v, areas := range d.backdrops {
			if v.deleted && !v.retired {
				delete(d.backdrops, v)
				continue
			}
			for _, a := range areas {
				wr := pixels(a.write, w.scale).intersect(client)
				rd := pixels(a.read, w.scale).intersect(client)
				if !wr.empty() && !rd.empty() {
					regions = append(regions, backdropRegion{write: wr, read: rd})
				}
			}
		}
	}
	if changedAll {
		changed = nil
	} else {
		changed = expandBackdropRects(changed, regions, false)
	}
	if !drawAll {
		drawn = append(slices.Clone(changed), d.last...)
		if d.threeBuffers {
			drawn = append(drawn, d.prev...)
		}
		drawn = expandBackdropRects(drawn, regions, true)
	}
	d.prevWhole, d.lastWhole = d.lastWhole, changedAll
	d.prev, d.last = d.last, append(d.prev[:0], changed...)
	return changed, drawn, changedAll, drawAll
}

// pixels returns the whole pixels covering r, in points at scale.
func pixels(r rectF, scale float64) rect {
	return rect{int32(math.Floor(float64(r.left) * scale)), int32(math.Floor(float64(r.top) * scale)),
		int32(math.Ceil(float64(r.right) * scale)), int32(math.Ceil(float64(r.bottom) * scale))}
}

// skips reports whether the pass leaves v and its subtree out: they show
// nowhere, or meet none of the areas a partial frame draws.
func (p *painter) skips(v *view) bool {
	if p.popup != nil {
		// A popup's pass draws its overlay whole, which the window's
		// measure leaves out.
		return false
	}
	t := v.tree
	if t == (rectF{}) || unknown(t) {
		// Not measured yet, or drawn through effects.
		return false
	}
	if t.empty() {
		return true
	}
	if p.areas == nil {
		return false
	}
	for _, a := range p.areas {
		if !a.intersect(t).empty() {
			return false
		}
	}
	return true
}

// paintsOwn reports whether the pass paints v's own decoration and
// content: unless what v paints of its own (v.area: its box, shadows,
// outline and text ink) meets none of a partial frame's areas, as NSH's
// own_paint_needed. Its children, clips and layers are drawn regardless,
// and so is what has effects beyond its pixels: what is hosted at its own
// rectangles (web views, native components, fields, videos), shaders and
// GPU views, and a view under a backdrop effect.
func (p *painter) paintsOwn(v *view) bool {
	t := v.area
	if p.areas == nil || t == (rectF{}) || unknown(t) {
		return true
	}
	switch v.kind {
	case driver.KindView, driver.KindText, driver.KindImage, driver.KindCanvas, driver.KindScroll:
	default:
		return true
	}
	if p.w.effectOn(v) != nil {
		return true
	}
	for _, a := range p.areas {
		if !a.intersect(t).empty() {
			return true
		}
	}
	return false
}

// drawAreas clears each disjoint pixel area in areas to clear and runs draw
// clipped to it with an axis-aligned clip. Drawing each damage rectangle under
// its own hardware scissor clip avoids allocating an offscreen PushLayer
// spanning distant rects, preserves ClearType text antialiasing, and avoids
// nesting a multi-rect geometric mask layer around view clips and box shadows.
// With no areas, as when all a frame changes lies outside the window, draw is
// not called.
func (p *painter) drawAreas(areas []rect, clear colorF, draw func()) {
	if len(areas) == 0 {
		// Non-nil even when empty: nil areas mean a whole frame.
		p.areas = p.areas[:0]
		if p.areas == nil {
			p.areas = []rectF{}
		}
		return
	}
	scale := p.scale
	if scale <= 0 {
		scale = 1
	}
	var one [1]rectF
	for _, a := range areas {
		if a.empty() {
			continue
		}
		r := rectF{
			float32(a.Left) / scale,
			float32(a.Top) / scale,
			float32(a.Right) / scale,
			float32(a.Bottom) / scale,
		}
		one[0] = r
		p.areas = one[:]
		p.setTransform(identity)
		p.pushClipRect(r)
		p.dc.call(rtClear, uintptr(unsafe.Pointer(&clear)))
		draw()
		p.pop()
	}
	p.areas = nil
}
