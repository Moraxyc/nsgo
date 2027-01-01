//go:build linux && !android

package linux

import (
	"slices"

	"github.com/nsgo-dev/nsgo/internal/driver"
)

// Blurred views whose content is static across frames (such as moving or
// scaling gradients under core.Blur) rasterize their filtered render node
// once into a GdkTexture via gsk_renderer_render_texture and emit a
// GskTextureNode instead of a live GskBlurNode. Transform-only and
// opacity-only frames then composite the cached texture directly without
// re-running the Gaussian blur every frame — critical on software renderers
// like Mesa llvmpipe/lavapipe and helpful on GPUs too. The cached texture
// invalidates whenever the view's content, descendant subtree, filter chain,
// size, display scale, or renderer changes, and is released on delete,
// ItemTrimMemory, surface teardown, or per-window LRU byte-budget eviction.

// blurCacheEntry holds one view's cached filtered GdkTexture and the metadata
// it was rasterized for.
type blurCacheEntry struct {
	tex      uintptr // GdkTexture*, owned by the cache (gObjectUnref on release)
	bounds   grapheneRect
	width    float32
	height   float32
	scale    float32
	renderer uintptr
	filters  []driver.Filter
	bytes    int
	dirty    bool
}

// disableBlurCacheForTest lets pixel-comparison tests render direct GskBlurNode
// output alongside cached texture output.
var disableBlurCacheForTest bool

// canCacheBlur reports whether v's filtered subtree can safely be rasterized
// to a cached GdkTexture for this snapshot.
func (w *window) canCacheBlur(v *view, e *driver.Effects) bool {
	if disableBlurCacheForTest || !hasBlurFilter(e.Filters) {
		return false
	}
	if w.trayWalk || w.isBackdropAncestor(v) || len(e.BackdropFilters) > 0 {
		return false
	}
	if v.widget == 0 || v.hasDynamicBlurContent() {
		return false
	}
	return true
}

// hasDynamicBlurContent reports whether v or any descendant holds content that
// repaints itself outside NSGo's invalidation paths (hosted GTK widgets,
// shader effects, GL areas, backdrop filters, or leaving children).
func (v *view) hasDynamicBlurContent() bool {
	if v.entry != 0 || v.hint != 0 || v.textView != 0 ||
		v.web != nil || v.video != nil || v.native != nil ||
		v.shader != nil || v.gpu != nil ||
		v.fx != nil || v.fxArea != 0 ||
		v.dying || v.dyingChildren > 0 {
		return true
	}
	if e := v.viewStyle().Effects; e != nil && len(e.BackdropFilters) > 0 {
		return true
	}
	for _, c := range v.children {
		if c.hasDynamicBlurContent() {
			return true
		}
	}
	return false
}

// blurRenderer returns the GskRenderer for v's native window, or 0 when v is
// not attached to a realized native renderer (such as headless Cairo tests).
func (w *window) blurRenderer(v *view) uintptr {
	if v.widget == 0 || gtkWidgetGetNative == nil || gskRenderNodeGetBounds == nil {
		return 0
	}
	if gtkNativeGetRenderer == nil {
		bindEffects()
	}
	if gtkNativeGetRenderer == nil || gskRendererRenderTexture == nil {
		return 0
	}
	native := gtkWidgetGetNative(v.widget)
	if native == 0 {
		return 0
	}
	return gtkNativeGetRenderer(native)
}

// snapshotBlurred draws v's filtered subtree through a cached GdkTexture when
// possible, falling back to a live filtered render node when no renderer is
// available or the blurred bounds exceed maxBlurCacheEdge.
func (w *window) snapshotBlurred(v *view, s *driver.ViewStyle, e *driver.Effects, width, height float32, snap uintptr) {
	scale := w.displayScale()
	renderer := w.blurRenderer(v)
	if c := w.blurEntries[v]; c != nil && c.tex != 0 && !c.dirty &&
		renderer != 0 && c.renderer == renderer &&
		c.width == width && c.height == height && c.scale == scale &&
		filtersEqual(c.filters, e.Filters) {
		w.blurCache.touch(v)
		gtkSnapshotAppendTexture(snap, c.tex, &c.bounds)
		return
	}

	sub := gtkSnapshotNew()
	filterPops := pushFilters(sub, e.Filters)
	w.snapshotViewBody(v, s, e, width, height, sub)
	for range filterPops {
		gtkSnapshotPop(sub)
	}
	node := gtkSnapshotFreeToNode(sub)
	if node == 0 {
		w.releaseBlurCache(v)
		return
	}
	defer gskRenderNodeUnref(node)

	if renderer == 0 {
		w.releaseBlurCache(v)
		gtkSnapshotAppendNode(snap, node)
		return
	}

	var bounds grapheneRect
	gskRenderNodeGetBounds(node, &bounds)
	px0, py0, pw, ph, dest, ok := blurTextureRect([4]float32{bounds.x, bounds.y, bounds.w, bounds.h}, scale)
	if !ok {
		w.releaseBlurCache(v)
		gtkSnapshotAppendNode(snap, node)
		return
	}

	scaledSnap := gtkSnapshotNew()
	gtkSnapshotTranslate(scaledSnap, &graphenePoint{-px0, -py0})
	gtkSnapshotScale(scaledSnap, scale, scale)
	gtkSnapshotAppendNode(scaledSnap, node)
	scaledNode := gtkSnapshotFreeToNode(scaledSnap)
	if scaledNode == 0 {
		w.releaseBlurCache(v)
		gtkSnapshotAppendNode(snap, node)
		return
	}
	tex := gskRendererRenderTexture(renderer, scaledNode, &grapheneRect{0, 0, pw, ph})
	gskRenderNodeUnref(scaledNode)
	if tex == 0 {
		w.releaseBlurCache(v)
		gtkSnapshotAppendNode(snap, node)
		return
	}

	destRect := grapheneRect{dest[0], dest[1], dest[2], dest[3]}
	byteSize := int(pw) * int(ph) * 4
	w.storeBlurCache(v, &blurCacheEntry{
		tex:      tex,
		bounds:   destRect,
		width:    width,
		height:   height,
		scale:    scale,
		renderer: renderer,
		filters:  slices.Clone(e.Filters),
		bytes:    byteSize,
	})
	gtkSnapshotAppendTexture(snap, tex, &destRect)
}

// storeBlurCache installs entry on v, releasing any previous texture and
// enforcing the window's LRU byte budget.
func (w *window) storeBlurCache(v *view, entry *blurCacheEntry) {
	if old := w.blurEntries[v]; old != nil {
		if old.tex != 0 {
			gObjectUnref(old.tex)
		}
		w.blurCache.remove(v)
	}
	if w.blurEntries == nil {
		w.blurEntries = map[*view]*blurCacheEntry{}
	}
	w.blurEntries[v] = entry
	w.blurCache.put(v, entry.bytes, func() {
		if w.blurEntries[v] == entry {
			if entry.tex != 0 {
				gObjectUnref(entry.tex)
				entry.tex = 0
			}
			delete(w.blurEntries, v)
		}
	})
}

// releaseBlurCache drops v's cached blur texture, if any.
func (w *window) releaseBlurCache(v *view) {
	if v == nil || len(w.blurEntries) == 0 {
		return
	}
	entry := w.blurEntries[v]
	if entry == nil {
		return
	}
	delete(w.blurEntries, v)
	w.blurCache.remove(v)
	if entry.tex != 0 {
		gObjectUnref(entry.tex)
		entry.tex = 0
	}
}

// invalidateBlurCache marks v's cached blur texture and any blurred ancestors
// dirty so their next snapshot re-blurs their updated content.
func (w *window) invalidateBlurCache(v *view) {
	if v == nil || len(w.blurEntries) == 0 {
		return
	}
	if c := w.blurEntries[v]; c != nil {
		c.dirty = true
	}
	w.invalidateAncestorBlurCaches(v)
}

// invalidateAncestorBlurCaches marks every blurred ancestor of v dirty while
// leaving v's own blur cache intact (used when only v's placement, transform,
// or opacity changes).
func (w *window) invalidateAncestorBlurCaches(v *view) {
	if v == nil || len(w.blurEntries) == 0 {
		return
	}
	for p := v.parent; p != nil; p = p.parent {
		if c := w.blurEntries[p]; c != nil {
			c.dirty = true
		}
	}
}

// invalidateBlurCacheForScale releases every cached blur texture in w and
// queues a redraw on each view so it re-rasterizes at the new display scale.
func (w *window) invalidateBlurCacheForScale() {
	if len(w.blurEntries) == 0 {
		return
	}
	views := make([]*view, 0, len(w.blurEntries))
	for v := range w.blurEntries {
		if v != nil && !v.deleted && v.widget != 0 {
			views = append(views, v)
		}
	}
	w.clearBlurCache()
	for _, v := range views {
		gtkWidgetQueueDraw(v.widget)
	}
}

// clearBlurCache releases every cached blur texture owned by w.
func (w *window) clearBlurCache() {
	w.blurCache.clear()
	clear(w.blurEntries)
}
