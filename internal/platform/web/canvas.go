//go:build js && wasm

package web

import (
	"math"
	"strconv"
	"strings"
	"syscall/js"

	"github.com/nsgo-dev/nsgo/internal/driver"
	"github.com/nsgo-dev/nsgo/internal/platform/canvas2d"
	"github.com/nsgo-dev/nsgo/internal/platform/canvasmesh"
	"github.com/nsgo-dev/nsgo/internal/platform/webstyle"
)

// setDrawing keeps a canvas view's drawing, binds its animated arguments
// and plays it.
func (s *surface) setDrawing(v *view, d *driver.Drawing) {
	v.drawing = d
	s.animator.BindCanvas(v.id, d.Slots)
	s.paint(v)
	if d != nil {
		s.describeNodes(v, d.Nodes)
	}
}

// changedCanvases plays again the canvases whose bound arguments changed,
// clipped to what the change covers where it can be bounded, as macOS,
// iOS and Linux do.
func (s *surface) changedCanvases() {
	s.animator.ChangedCanvases(func(id driver.NodeID) {
		if v := s.view(id); v != nil && v.kind == driver.KindCanvas {
			s.paintChange(v)
		}
	})
}

// paintChange plays v's drawing again after its bound arguments changed:
// only over the area the change covers while the <canvas> keeps the
// pixels of the last play at the same size, the whole drawing otherwise.
func (s *surface) paintChange(v *view) {
	if v.drawing == nil {
		return
	}
	ops := s.animator.CanvasOps(v.id, v.drawing)
	if len(v.canvasLast) != len(ops) || !balanced(ops) {
		s.paint(v)
		return
	}
	w, h := v.canvasSize()
	tile, ratio, sliced := s.canvasPlan(v, w, h)
	if ratio != v.canvasRatio || tile != v.canvasTile || sliced != v.canvasSliced {
		s.paint(v)
		return
	}
	area, ok := driver.CanvasDamage(v.drawing, v.canvasLast, ops)
	if !ok {
		s.paint(v)
		return
	}
	v.canvasLast = append(v.canvasLast[:0], ops...)
	if area.Size.Width <= 0 || area.Size.Height <= 0 {
		return
	}
	clip, reached := damagedPixels(area, tile, ratio, v.inner.Get("width").Int(), v.inner.Get("height").Int())
	if !reached {
		return
	}
	ctx := canvas2d.Context2D(v.inner, canvasContextSpace(v.canvasWide))
	ctx.Call("save")
	ctx.Call("setTransform", 1, 0, 0, 1, 0, 0)
	ctx.Call("beginPath")
	ctx.Call("rect", clip.x, clip.y, clip.w, clip.h)
	ctx.Call("clip")
	// Clear the clip rectangle from the current path so a drawing that fills or strokes before its first BeginPath does not paint it.
	ctx.Call("beginPath")
	ctx.Call("clearRect", clip.x, clip.y, clip.w, clip.h)
	ctx.Call("setTransform", ratio, 0, 0, ratio, -tile.x*ratio, -tile.y*ratio)
	p := s.canvasPlayer(v, ctx, ratio, w, h, tile)
	p.Within(clip.x, clip.y, clip.w, clip.h)
	for i := range ops {
		p.Play(&ops[i])
	}
	for range p.Depth() + 1 {
		ctx.Call("restore")
	}
	p.Done()
	s.canvasImages.endPass()
	s.svgImages.endPass()
	s.requestGlassPaint()
}

// balanced reports whether ops never restore more than they saved, so a
// play wrapped in a save of its own ends with that save's clip.
func balanced(ops []driver.DrawOp) bool {
	depth := 0
	for i := range ops {
		switch ops[i].Kind {
		case driver.DrawSave:
			depth++
		case driver.DrawRestore:
			if depth--; depth < 0 {
				return false
			}
		}
	}
	return true
}

// damagedPixels returns the pixels of a <canvas> of width by height
// showing tile at ratio that a change covering area, in the drawing's
// points, reaches: 2 points wider for anti-aliasing and rounded out to
// whole pixels, as apple.Damaged; false when it reaches none.
func damagedPixels(area driver.Bounds, tile canvasRect, ratio float64, width, height int) (canvasRect, bool) {
	const pad = 2
	x0 := math.Floor((float64(area.Origin.X) - pad - tile.x) * ratio)
	y0 := math.Floor((float64(area.Origin.Y) - pad - tile.y) * ratio)
	x1 := math.Ceil((float64(area.Origin.X+area.Size.Width) + pad - tile.x) * ratio)
	y1 := math.Ceil((float64(area.Origin.Y+area.Size.Height) + pad - tile.y) * ratio)
	x0, y0 = max(x0, 0), max(y0, 0)
	x1, y1 = min(x1, float64(width)), min(y1, float64(height))
	if x1 <= x0 || y1 <= y0 {
		return canvasRect{}, false
	}
	return canvasRect{x0, y0, x1 - x0, y1 - y0}, true
}

// changedNatives hands components the animated props that changed.
func (s *surface) changedNatives() {
	s.animator.ChangedNatives(func(id driver.NodeID, b driver.NativeBinding, num float64, col driver.Color) {
		if v := s.view(id); v != nil {
			driver.SetAnimatedProp(v.component, b, num, col)
		}
	})
}

// canvasRect is a sub-rectangle of a canvas in its drawing's points.
type canvasRect struct {
	x, y, w, h float64
}

func canvasContextSpace(wide bool) driver.ImageColorSpace {
	if wide {
		return driver.ImageColorSpaceDisplayP3
	}
	return driver.ImageColorSpaceSRGB
}

func drawingNeedsWideColor(d *driver.Drawing) bool {
	if d == nil {
		return false
	}
	for i := range d.Ops {
		if d.ImageColorSpace(&d.Ops[i]) == driver.ImageColorSpaceDisplayP3 {
			return true
		}
	}
	return false
}

// ensureCanvasColorSpace swaps v.inner to a fresh <canvas> element when
// switching between sRGB and Display P3, since a browser locks a <canvas>'s
// 2D context color space on the first getContext("2d") call.
func (s *surface) ensureCanvasColorSpace(v *view, wantWide bool) {
	if v.canvasWide == wantWide || !v.inner.Truthy() {
		return
	}
	parent := v.inner.Get("parentNode")
	if !parent.Truthy() {
		v.canvasWide = wantWide
		return
	}
	fresh := s.doc.Call("createElement", "canvas")
	fresh.Set("className", v.inner.Get("className"))
	fresh.Get("style").Set("cssText", v.inner.Get("style").Get("cssText"))
	parent.Call("replaceChild", fresh, v.inner)
	v.inner = fresh
	v.canvasWide = wantWide
}

func (r canvasRect) contains(o canvasRect) bool {
	if o.w <= 0 || o.h <= 0 {
		return true
	}
	return r.w > 0 && r.h > 0 && o.x >= r.x && o.y >= r.y && o.x+o.w <= r.x+r.w && o.y+o.h <= r.y+r.h
}

// paint plays a canvas view's drawing into its <canvas>, whose pixels follow the pixel ratio, enclosing scroll zooms and style transforms. A canvas whose full bitmap would pass maxZoomPixels or maxZoomSide draws only its visible part (with overscan) positioned inside the view so it stays sharp within the budget. The drawing's origin is inside the border.
func (s *surface) paint(v *view) {
	if v.drawing == nil {
		return
	}
	w, h := v.canvasSize()
	tile, ratio, sliced := s.canvasPlan(v, w, h)
	v.canvasRatio = ratio
	v.canvasTile = tile
	if sliced {
		if s.slicedCanvases == nil {
			s.slicedCanvases = map[*view]bool{}
		}
		s.slicedCanvases[v] = true
		v.canvasSliced = true
		setStyle(v.inner, map[string]string{
			"left":   webstyle.Px(driver.Points(tile.x)),
			"top":    webstyle.Px(driver.Points(tile.y)),
			"width":  webstyle.Px(driver.Points(tile.w)),
			"height": webstyle.Px(driver.Points(tile.h)),
		})
	} else {
		delete(s.slicedCanvases, v)
		if v.canvasSliced {
			v.canvasSliced = false
			setStyle(v.inner, map[string]string{"left": "0", "top": "0", "width": "100%", "height": "100%"})
		}
	}
	pw, ph := int(math.Ceil(tile.w*ratio)), int(math.Ceil(tile.h*ratio))
	s.ensureCanvasColorSpace(v, drawingNeedsWideColor(v.drawing))
	// Setting the size clears the canvas and resets its context.
	v.inner.Set("width", pw)
	v.inner.Set("height", ph)
	if pw > 0 && ph > 0 {
		ctx := canvas2d.Context2D(v.inner, canvasContextSpace(v.canvasWide))
		ops := s.animator.CanvasOps(v.id, v.drawing)
		key := canvasRasterKey{drawing: v.drawing, pw: pw, ph: ph, ratio: ratio, wide: v.canvasWide}
		shared := !sliced && v.drawing.Shareable() && !v.drawing.Shaded()
		if shared && s.canvasRasters == nil {
			s.canvasRasters = driver.NewRasterCache[canvasRasterKey](releaseCanvasRaster)
		}
		if kept, ok := s.canvasRasters.Get(key); shared && ok {
			ctx.Call("drawImage", kept, 0, 0)
		} else {
			// Bracket the full play with save/restore so the context returns to its defaults before any subsequent partial replay.
			ctx.Call("save")
			ctx.Call("setTransform", ratio, 0, 0, ratio, -tile.x*ratio, -tile.y*ratio)
			p := s.canvasPlayer(v, ctx, ratio, w, h, tile)
			waited := false
			if shared {
				s.watchWaits(p, &waited)
			}
			for i := range ops {
				p.Play(&ops[i])
			}
			for range p.Depth() + 1 {
				ctx.Call("restore")
			}
			p.Done()
			if shared && !waited && s.canvasRasters.Seen(key) {
				s.keepCanvasRaster(key, v.inner)
			}
		}
		v.canvasLast = append(v.canvasLast[:0], ops...)
	} else {
		v.canvasLast = v.canvasLast[:0]
	}
	s.canvasImages.endPass()
	s.svgImages.endPass()
	s.setCanvasExact(v)
	s.requestGlassPaint()
}

// A shareable static drawing (driver.Drawing.Shareable) that a second
// canvas shows, or a canvas that shows it again after a remount, at the
// same pixels has its pixels kept in a detached <canvas> of the surface's
// (canvasRasters), which canvases showing it copy rather than play it.
// Memory trims, lost contexts and fonts that load let them go.

// canvasRasterKey names a static drawing's pixels: pw × ph at ratio
// pixels per point, in Display P3 when wide.
type canvasRasterKey struct {
	drawing *driver.Drawing
	pw, ph  int
	ratio   float64
	wide    bool
}

// keepCanvasRaster keeps a copy of the pixels of src, a <canvas> that
// played what key names.
func (s *surface) keepCanvasRaster(key canvasRasterKey, src js.Value) {
	if key.pw*key.ph > driver.MaxCachedRasterEntry {
		return
	}
	kept := s.scratchCanvas(key.pw, key.ph)
	canvas2d.Context2D(kept, canvasContextSpace(key.wide)).Call("drawImage", src, 0, 0)
	if !s.canvasRasters.Put(key, kept, key.pw*key.ph) {
		releaseCanvasRaster(kept)
	}
}

// releaseCanvasRaster lets a kept <canvas>'s pixels go.
func releaseCanvasRaster(c js.Value) {
	c.Set("width", 0)
	c.Set("height", 0)
}

// watchWaits has p set *waited once it draws an image that is still loading, or an offscreen drawing that still waits for one of its own.
func (s *surface) watchWaits(p *canvas2d.Player, waited *bool) {
	if img := p.Image; img != nil {
		p.Image = func(src driver.ImageSource, readable bool) (js.Value, float64, bool) {
			v, density, ok := img(src, readable)
			*waited = *waited || !ok || s.offscreenWaits(src)
			return v, density, ok
		}
	}
	if tex := p.Texture; tex != nil {
		p.Texture = func(src driver.ImageSource) canvasmesh.Texture {
			t := tex(src)
			*waited = *waited || len(t.Pix) == 0 || s.offscreenWaits(src)
			return t
		}
	}
}

// offscreenWaits reports whether src is an offscreen drawing shown without an image that is still loading, so whatever draws it must be drawn again too.
func (s *surface) offscreenWaits(src driver.ImageSource) bool {
	if src.Offscreen == nil {
		return false
	}
	e := s.offscreen[src.Offscreen.ID]
	return e != nil && e.version != src.Offscreen.Version
}

// canvasPlayer returns a player of v's drawing, of w by h points, into
// ctx, whose canvas shows tile at ratio pixels per point.
func (s *surface) canvasPlayer(v *view, ctx js.Value, ratio, w, h float64, tile canvasRect) *canvas2d.Player {
	p := canvas2d.NewPlayer(ctx, ratio, math.Hypot(w, h))
	p.Drawing = v.drawing
	p.OriginX, p.OriginY = tile.x, tile.y
	p.Font = fontCSS
	p.NewCanvas = s.scratchCanvas
	if mkImg, ok := webCanvasImages.Get(); ok {
		p.Image = mkImg(s, v)
	}
	p.MeshCanvas = s.scratchMeshCanvas
	if shade := shadeCanvas; shade != nil {
		p.Shade = func(op *driver.DrawOp) bool { return shade(s, v, p, op) }
	}
	if mkTex, ok := webCanvasTextures.Get(); ok {
		p.Texture = mkTex(s, v)
	}
	s.attachCanvasDither(p)
	return p
}

func (s *surface) canvasImageResolver(v *view) func(driver.ImageSource, bool) (js.Value, float64, bool) {
	return func(src driver.ImageSource, readable bool) (js.Value, float64, bool) {
		im := s.loadCanvasImage(src, v, readable)
		return im.img, im.density, im.loaded
	}
}

func (s *surface) canvasTextureResolver(v *view) func(driver.ImageSource) canvasmesh.Texture {
	return func(src driver.ImageSource) canvasmesh.Texture {
		tex, _ := s.meshTexture(src, v)
		return tex
	}
}

// setCanvasExact draws a canvas inside zoomed scroll contents or an axis-aligned scale transform pixel for pixel while its bitmap is exactly as large as the screen shows it. Chrome composes nested scale transforms with filtering even when they add up to one pixel per pixel, which greys a sharp edge; nearest sampling of a bitmap at that size changes nothing else. During a zoom, under rotation/skew, or past the raster bounds, the bitmap is scaled for the screen and keeps smooth sampling.
func (s *surface) setCanvasExact(v *view) {
	zoom, zoomed := s.canvasZoom(v)
	tw, th := v.canvasTile.w, v.canvasTile.h
	shown := float64(s.env.PixelRatio) * zoom
	exact := zoomed && s.canvasAxisAligned(v) && tw > 0 && th > 0 &&
		math.Abs(v.canvasRatio-shown) < 1e-9 && tw*shown == math.Ceil(tw*shown) && th*shown == math.Ceil(th*shown)
	v.canvasExact = exact
	v.setCanvasRendering()
}

// canvasRendering is the image-rendering v's <canvas> takes: a drawing below the screen's density (driver.Drawing.ResolutionScale) stretches as its Upscale says, and any other is pixelated while its bitmap is exact.
func (v *view) canvasRendering() string {
	if d := v.drawing; d.ResolutionScale() < 1 {
		if d.Smooth() {
			return ""
		}
		return "pixelated"
	}
	if v.canvasExact {
		return "pixelated"
	}
	return ""
}

// setCanvasRendering gives v's <canvas> the image-rendering it takes now.
func (v *view) setCanvasRendering() {
	if r := v.canvasRendering(); r != v.imageRendering {
		v.imageRendering = r
		v.inner.Get("style").Set("imageRendering", r)
	}
}

// smoothCanvases returns the canvases under root to smooth sampling while a zoom changes how the screen shows their bitmaps; the replay after it sets them again.
func (s *surface) smoothCanvases(root js.Value) {
	canvases := root.Call("querySelectorAll", "canvas")
	for i := range canvases.Length() {
		if v := s.viewOf(canvases.Index(i).Get("parentElement")); v != nil && v.canvasExact {
			v.canvasExact = false
			v.setCanvasRendering()
		}
	}
}

// canvasSize is the size in points of a canvas view's <canvas>, inside its border.
func (v *view) canvasSize() (w, h float64) {
	return math.Max(float64(v.size.Width-v.border.Left-v.border.Right), 0), math.Max(float64(v.size.Height-v.border.Top-v.border.Bottom), 0)
}

const (
	// maxRasterZoom bounds how far scroll zoom and style transforms raise a canvas's pixels, as apple.RasterStep does.
	maxRasterZoom = 4
	// maxZoomPixels and maxZoomSide bound the bitmap a canvas replay may make: 64 MB, and within the side every browser accepts, since a larger canvas draws nothing in some browsers.
	maxZoomPixels = 4096 * 4096
	maxZoomSide   = 16384
	// skewAttr marks a view whose transform rotates, skews or tilts out of the plane.
	skewAttr = "data-nsgo-skew"
)

// boundCanvasRatio clamps fullRatio for a w×h point bitmap so its pixels stay within maxZoomPixels and maxZoomSide, never below baseRatio when baseRatio alone fits (or keeping baseRatio when even baseRatio alone exceeds the budget).
func boundCanvasRatio(w, h, baseRatio, fullRatio float64) float64 {
	if fullRatio <= baseRatio || w <= 0 || h <= 0 {
		return baseRatio
	}
	zoom := fullRatio / baseRatio
	zoom = min(zoom, math.Sqrt(maxZoomPixels/(w*h*baseRatio*baseRatio)), maxZoomSide/(max(w, h)*baseRatio))
	zoom = max(zoom, 1)
	return baseRatio * zoom
}

// canvasPlan returns the drawing-point rectangle, raster ratio and whether only a visible slice is drawn for canvas v of size w×h points.
func (s *surface) canvasPlan(v *view, w, h float64) (tile canvasRect, ratio float64, sliced bool) {
	zoom, _ := s.canvasZoom(v)
	base := float64(s.env.PixelRatio)
	if base <= 0 {
		base = 1
	}
	// A drawing's resolution lowers the pixels the zooms then raise, and the browser stretches them to the <canvas>'s box.
	base *= v.drawing.ResolutionScale()
	fullRatio := base * min(max(zoom, 1), maxRasterZoom)
	full := canvasRect{w: w, h: h}
	if w <= 0 || h <= 0 {
		return full, base, false
	}
	fw, fh := math.Ceil(w*fullRatio), math.Ceil(h*fullRatio)
	if fw*fh <= maxZoomPixels && fw <= maxZoomSide && fh <= maxZoomSide {
		return full, fullRatio, false
	}
	// Past the full-canvas bitmap budget: draw only the visible part at full resolution when the canvas is axis-aligned and laid out in the page.
	if s.canvasAxisAligned(v) {
		if vis, ok := s.visibleCanvasRect(v, w, h); ok {
			if vis.w <= 0 || vis.h <= 0 {
				return canvasRect{}, fullRatio, true
			}
			padded := padVisibleTile(vis, w, h, fullRatio)
			if padded.x == 0 && padded.y == 0 && padded.w >= w && padded.h >= h {
				return full, boundCanvasRatio(w, h, base, fullRatio), false
			}
			return padded, boundCanvasRatio(padded.w, padded.h, base, fullRatio), true
		}
	}
	return full, boundCanvasRatio(w, h, base, fullRatio), false
}

// padVisibleTile expands visible rect vis within [0, w]×[0, h] by up to half its extent on each side so small scrolls and pans do not repaint every frame, keeping the padded bitmap well within maxZoomPixels and maxZoomSide.
func padVisibleTile(vis canvasRect, w, h, ratio float64) canvasRect {
	x0, y0, x1, y1 := vis.x, vis.y, vis.x+vis.w, vis.y+vis.h
	const overscanPixels = maxZoomPixels / 2
	// Expand only if the visible area itself leaves headroom for overscan.
	vw, vh := x1-x0, y1-y0
	if vw*vh*ratio*ratio < overscanPixels {
		padX := math.Floor(vw / 2)
		padY := math.Floor(vh / 2)
		nx0 := max(x0-padX, 0)
		ny0 := max(y0-padY, 0)
		nx1 := min(x1+padX, w)
		ny1 := min(y1+padY, h)
		nw, nh := nx1-nx0, ny1-ny0
		if nw*nh*ratio*ratio <= overscanPixels && nw*ratio <= maxZoomSide && nh*ratio <= maxZoomSide {
			x0, y0, x1, y1 = nx0, ny0, nx1, ny1
		}
	}
	return canvasRect{x: x0, y: y0, w: x1 - x0, h: y1 - y0}
}

// visibleCanvasRect returns the visible sub-rectangle of canvas v (whose drawing space is w×h points) in v's drawing points, clipped by the viewport, host and every scroll or clipping ancestor.
func (s *surface) visibleCanvasRect(v *view, w, h float64) (canvasRect, bool) {
	if !v.el.Get("isConnected").Bool() || w <= 0 || h <= 0 {
		return canvasRect{}, false
	}
	s.dom.flush()
	box := v.el.Call("getBoundingClientRect")
	bw, bh := box.Get("width").Float(), box.Get("height").Float()
	totalW, totalH := float64(v.size.Width), float64(v.size.Height)
	if bw <= 0 || bh <= 0 || totalW <= 0 || totalH <= 0 {
		return canvasRect{}, false
	}
	sx, sy := bw/totalW, bh/totalH
	cL := box.Get("left").Float() + float64(v.border.Left)*sx
	cT := box.Get("top").Float() + float64(v.border.Top)*sy
	cR := cL + w*sx
	cB := cT + h*sy
	clipL, clipT, clipR, clipB := cL, cT, cR, cB
	win := js.Global()
	if iw, ih := win.Get("innerWidth").Float(), win.Get("innerHeight").Float(); iw > 0 && ih > 0 {
		clipL = max(clipL, 0)
		clipT = max(clipT, 0)
		clipR = min(clipR, iw)
		clipB = min(clipB, ih)
	}
	if s.host.Truthy() {
		hr := s.host.Call("getBoundingClientRect")
		if hr.Get("width").Float() > 0 && hr.Get("height").Float() > 0 {
			clipL = max(clipL, hr.Get("left").Float())
			clipT = max(clipT, hr.Get("top").Float())
			clipR = min(clipR, hr.Get("right").Float())
			clipB = min(clipB, hr.Get("bottom").Float())
		}
	}
	for el := v.el.Get("parentElement"); el.Truthy() && !el.Equal(s.host); el = el.Get("parentElement") {
		av := s.viewOf(el)
		if av == nil || (av.sc == nil && !av.viewStyle().Clip) {
			continue
		}
		r := el.Call("getBoundingClientRect")
		if r.Get("width").Float() > 0 && r.Get("height").Float() > 0 {
			clipL = max(clipL, r.Get("left").Float())
			clipT = max(clipT, r.Get("top").Float())
			clipR = min(clipR, r.Get("right").Float())
			clipB = min(clipB, r.Get("bottom").Float())
		}
	}
	if clipR <= clipL || clipB <= clipT {
		return canvasRect{}, true
	}
	lx0 := max(math.Floor((clipL-cL)/sx), 0)
	ly0 := max(math.Floor((clipT-cT)/sy), 0)
	lx1 := min(math.Ceil((clipR-cL)/sx), w)
	ly1 := min(math.Ceil((clipB-cT)/sy), h)
	if lx1 <= lx0 || ly1 <= ly0 {
		return canvasRect{}, true
	}
	return canvasRect{x: lx0, y: ly0, w: lx1 - lx0, h: ly1 - ly0}, true
}

// canvasScale is the pixels per point a canvas view draws at: the screen's pixel ratio times enclosing scroll zooms and style transforms, bounded by maxRasterZoom and the bitmap budget, times its drawing's ResolutionScale.
func (s *surface) canvasScale(v *view) float64 {
	w, h := v.canvasSize()
	_, ratio, _ := s.canvasPlan(v, w, h)
	return ratio
}

// canvasZoom is the product of the zooms of the scroll views and scaled style transforms v is in, nested ones included, and whether any of them scales.
func (s *surface) canvasZoom(v *view) (zoom float64, zoomed bool) {
	zoom = 1
	// Only zoomed scroll contents and scaled views carry the attribute, so this visits them alone rather than every ancestor.
	const attr = "[" + zoomAttr + "]"
	for el := v.el.Call("closest", attr); el.Truthy(); {
		if z, err := strconv.ParseFloat(el.Call("getAttribute", zoomAttr).String(), 64); err == nil && z > 0 {
			zoom *= z
			zoomed = true
		}
		parent := el.Get("parentElement")
		if !parent.Truthy() {
			break
		}
		el = parent.Call("closest", attr)
	}
	return zoom, zoomed
}

// canvasAxisAligned reports whether no ancestor (including v) rotates, skews or tilts out of the plane.
func (s *surface) canvasAxisAligned(v *view) bool {
	return !v.el.Call("closest", "["+skewAttr+"]").Truthy()
}

// followTransform updates v's transform zoom and skew attributes from its current style and animated values, replaying canvases inside when its scale changes. Animated and CSS-transitioned transforms debounce replay until the motion rests; static style changes replay at once.
func (s *surface) followTransform(v *view, animated bool) {
	vs := *v.viewStyle()
	if v.animated.Set != 0 {
		vs = v.animated.Apply(vs)
	}
	scale := float64(vs.Transform.RasterScale())
	if scale <= 0 {
		scale = 1
	}
	skewed := !vs.Transform.AxisAligned()
	oldZoom := v.transformZoom
	if oldZoom == 0 {
		oldZoom = 1
	}
	oldSkewed := v.transformSkewed
	if scale == oldZoom && skewed == oldSkewed {
		return
	}
	v.transformZoom = scale
	v.transformSkewed = skewed
	attr := ""
	if scale != 1 {
		attr = strconv.FormatFloat(scale, 'g', -1, 64)
	}
	setAttr(v.el, zoomAttr, attr)
	skewVal := ""
	if skewed {
		skewVal = "1"
	}
	setAttr(v.el, skewAttr, skewVal)
	if !v.el.Get("isConnected").Bool() {
		return
	}
	s.smoothCanvases(v.el)
	tr := v.viewStyle().Transition
	transitioning := !animated && tr.Duration > 0 && (tr.Properties == 0 || tr.Properties&driver.TransitionTransform != 0)
	if animated || transitioning {
		wait := zoomRasterWait
		if transitioning {
			if ms := int((tr.Duration + tr.Delay).Milliseconds()) + 20; ms > wait {
				wait = ms
			}
		}
		s.rasterAfterTransform(v, wait)
		return
	}
	v.stopTransformRaster()
	if ch := canvases.Load(); ch != nil {
		ch.refreshScale(s, v.el)
	}
}

// rasterAfterTransform keeps CSS scaling cheap during a transform animation or transition, then replays canvases inside v once it rests.
func (s *surface) rasterAfterTransform(v *view, waitMs int) {
	if v.rasterEnd.IsUndefined() {
		v.rasterEnd = js.FuncOf(func(js.Value, []js.Value) any {
			v.rasterTimer = js.Undefined()
			if s.view(v.id) == v {
				if ch := canvases.Load(); ch != nil {
					ch.refreshScale(s, v.el)
				}
			}
			return nil
		})
	}
	if v.rasterTimer.Truthy() {
		js.Global().Call("clearTimeout", v.rasterTimer)
	}
	v.rasterTimer = js.Global().Call("setTimeout", v.rasterEnd, waitMs)
}

// stopTransformRaster cancels a waiting transform canvas replay and releases its callback.
func (v *view) stopTransformRaster() {
	if v.rasterTimer.Truthy() {
		js.Global().Call("clearTimeout", v.rasterTimer)
		v.rasterTimer = js.Undefined()
	}
	if !v.rasterEnd.IsUndefined() {
		v.rasterEnd.Release()
		v.rasterEnd = js.Func{}
	}
}

// checkSlicedCanvases repaints any visible-slice canvas whose visible area has moved outside the sub-rectangle currently painted in its <canvas>.
func (s *surface) checkSlicedCanvases() {
	for v := range s.slicedCanvases {
		if s.view(v.id) != v || v.drawing == nil {
			delete(s.slicedCanvases, v)
			continue
		}
		w, h := v.canvasSize()
		vis, ok := s.visibleCanvasRect(v, w, h)
		if !ok {
			continue
		}
		if !v.canvasTile.contains(vis) {
			if ch := canvases.Load(); ch != nil {
				ch.paint(s, v)
			}
		}
	}
}

// refreshCanvasScale replays the drawings under root whose raster scale or visible slice changed. DOM placement is authoritative, including kept content moved to a new scroll view and sticky wrappers around list cells.
func (s *surface) refreshCanvasScale(root js.Value) {
	canvases := root.Call("querySelectorAll", "canvas")
	for i := range canvases.Length() {
		v := s.viewOf(canvases.Index(i).Get("parentElement"))
		if v == nil || v.kind != driver.KindCanvas || v.drawing == nil {
			continue
		}
		w, h := v.canvasSize()
		tile, ratio, sliced := s.canvasPlan(v, w, h)
		if v.canvasRatio != ratio || v.canvasSliced != sliced || (sliced && !v.canvasTile.contains(tile)) {
			s.paint(v)
		} else {
			// A zoom within the raster bounds' cap keeps the bitmap but can bring it back to the screen's size.
			s.setCanvasExact(v)
		}
	}
}

// canvasImage is an image canvases draw, cached for the surface within its count and byte bounds.
type canvasImage struct {
	img         js.Value
	url         string
	object      bool
	density     float64
	loaded      bool
	failed      bool
	onload      js.Func
	onerror     js.Func
	waiting     map[*view]bool
	texture     canvasmesh.Texture
	readTexture bool
}

// scratchCanvas returns a new <canvas> of width by height pixels.
func (s *surface) scratchCanvas(width, height int) js.Value {
	c := s.doc.Call("createElement", "canvas")
	c.Set("width", width)
	c.Set("height", height)
	return c
}

func (im *canvasImage) releaseListeners() {
	if !im.onload.Value.IsUndefined() {
		im.img.Call("removeEventListener", "load", im.onload)
		im.onload.Release()
		im.onload = js.Func{}
	}
	if !im.onerror.Value.IsUndefined() {
		im.img.Call("removeEventListener", "error", im.onerror)
		im.onerror.Release()
		im.onerror = js.Func{}
	}
}

func (im *canvasImage) release() {
	if im == nil {
		return
	}
	im.releaseListeners()
	releaseTints(im.img)
	stopImage(im.img)
	if im.object && im.url != "" {
		js.Global().Get("URL").Call("revokeObjectURL", im.url)
		im.url, im.object = "", false
	}
	im.waiting = nil
	im.texture = canvasmesh.Texture{}
}

func (s *surface) keepCanvasImage(key string) {
	s.canvasImages.keep(key)
}

func (s *surface) releaseCanvasImage(key string) {
	s.canvasImages.release(key)
	for _, v := range s.views {
		if v != nil && v.gl != nil {
			v.gl.textures.trim()
		}
		if v != nil && v.fx != nil && v.fx.gl != nil {
			v.fx.gl.textures.trim()
		}
	}
}

func (s *surface) setImageCacheLimit(maxBytes int64) {
	s.canvasImages.setLimit(maxBytes)
	for _, v := range s.views {
		if v != nil && v.gl != nil {
			v.gl.textures.setLimit(maxBytes)
		}
		if v != nil && v.fx != nil && v.fx.gl != nil {
			v.fx.gl.textures.setLimit(maxBytes)
		}
	}
}

func (s *surface) trimImageCaches() {
	s.canvasImages.trimAllUnkept()
	for _, v := range s.views {
		if v != nil && v.gl != nil {
			v.gl.textures.trimAllUnkept()
		}
		if v != nil && v.fx != nil && v.fx.gl != nil {
			v.fx.gl.textures.trimAllUnkept()
		}
	}
}

// loadImage returns src's image, loading it the first time, and has v
// draw again once it loads: a canvas plays again, a shader draws.
func (s *surface) loadImage(src driver.ImageSource, v *view) *canvasImage {
	return s.loadCanvasImage(src, v, false)
}

// loadCanvasImage is loadImage for a canvas draw; readable asks for an image whose pixels a tint can read.
func (s *surface) loadCanvasImage(src driver.ImageSource, v *view, readable bool) *canvasImage {
	if src.Offscreen != nil {
		if getOff, ok := webOffscreenCanvas.Get(); ok {
			canvas, density, ok := getOff(s, src.Offscreen, v)
			return &canvasImage{img: canvas, density: density, loaded: ok}
		}
		return &canvasImage{}
	}
	if src.Pixels != nil {
		return s.canvasFrame(src)
	}
	cache := &s.canvasImages
	if driver.IsSVGSource(src) {
		cache = &s.svgImages
		if cache.maxEntries == 0 {
			cache.maxEntries = maxSVGImages
			cache.limit = maxSVGImageBytes
			cache.limitSet = true
		}
	}
	if cache.onEvict == nil {
		cache.onEvict = func(im *canvasImage) { im.release() }
	}
	key := src.Key()
	if comp, cerr := resolveCompressed(src); comp != nil || cerr != nil {
		if im, ok := s.canvasImages.get(key); ok {
			return im
		}
		im := &canvasImage{density: float64(src.Density())}
		var bytes int64
		if cerr == nil {
			bytes = comp.ByteSize()
			if el, rgba, ok := decodeCompressedCanvas(s.doc, comp); ok {
				im.img = el
				im.loaded = true
				im.texture = canvasmesh.RGBA(rgba, driver.Size{})
				im.readTexture = true
			} else {
				im.failed = true
			}
		} else {
			im.failed = true
		}
		s.canvasImages.put(key, im, bytes)
		return im
	}
	// A cross-origin image can draw without CORS. Tinting needs access to its pixels, so the anonymous request has a separate cache entry.
	cors := readable && len(src.Data) == 0 && (strings.HasPrefix(src.URI, "https:") ||
		strings.HasPrefix(src.URI, "http:") || strings.HasPrefix(src.URI, "//"))
	if cors {
		key = "cors:" + key
	}
	im, ok := cache.get(key)
	if !ok {
		url, object := imageURL(src)
		im = &canvasImage{
			img:     js.Global().Get("Image").New(),
			url:     url,
			object:  object,
			density: float64(src.Density()),
			waiting: map[*view]bool{},
		}
		encodedBytes := int64(len(src.Data))
		cache.addPending(key, im, encodedBytes)
		finish := func(loaded bool) {
			im.releaseListeners()
			cur, ok := cache.peek(key)
			if !ok || cur != im {
				return
			}
			im.loaded = loaded
			im.failed = !loaded
			waiting := im.waiting
			im.waiting = nil
			if loaded {
				for w := range waiting {
					switch {
					case s.view(w.id) != w:
					case w.kind == driver.KindShader:
						s.shadeLater(w)
					case w.fx != nil:
						s.startTicking()
					default:
						if ch := canvases.Load(); ch != nil {
							ch.paint(s, w)
						}
					}
				}
			}
			bytes := encodedBytes
			if loaded && bytes == 0 {
				nw := int64(im.img.Get("naturalWidth").Float())
				nh := int64(im.img.Get("naturalHeight").Float())
				if nw > 0 && nh > 0 {
					bytes = nw * nh * 4
				}
			}
			cache.complete(key, bytes)
		}
		im.onload = js.FuncOf(func(js.Value, []js.Value) any { finish(true); return nil })
		im.onerror = js.FuncOf(func(js.Value, []js.Value) any { finish(false); return nil })
		im.img.Call("addEventListener", "load", im.onload)
		im.img.Call("addEventListener", "error", im.onerror)
		if cors {
			im.img.Set("crossOrigin", "anonymous")
		}
		im.img.Set("src", url)
	}
	if !im.loaded && !im.failed && im.waiting != nil {
		im.waiting[v] = true
	}
	return im
}

// scratchMeshCanvas returns the canvas meshes raster into and read textures through, made once for the surface.
func (s *surface) scratchMeshCanvas() js.Value {
	if !s.meshCanvas.Truthy() {
		s.meshCanvas = s.doc.Call("createElement", "canvas")
	}
	return s.meshCanvas
}

// meshTexture returns the pixels a mesh samples from src, and false while src loads. Pixels are used as they are; an encoded image's are read once it loads, and an offscreen drawing's once per version.
func (s *surface) meshTexture(src driver.ImageSource, v *view) (canvasmesh.Texture, bool) {
	switch {
	case src.Pixels != nil:
		return canvasmesh.RGBA(src.Pixels, src.Size), true
	case src.Offscreen != nil:
		off := src.Offscreen
		getOff, ok := webOffscreenCanvas.Get()
		if !ok {
			return canvasmesh.Texture{}, false
		}
		canvas, density, ok := getOff(s, off, v)
		e := s.offscreen[off.ID]
		if !ok || e == nil || !e.canvas.Equal(canvas) {
			return canvasmesh.Texture{}, ok
		}
		if !e.readTexture {
			e.texture = canvas2d.ReadTexture(s.scratchMeshCanvas(), canvas, density)
			e.texture.Points = off.Size
			e.readTexture = true
		}
		return sizedTexture(e.texture, src), true
	}
	im := s.loadImage(src, v)
	if im.loaded && !im.readTexture {
		im.texture = canvas2d.ReadTexture(s.scratchMeshCanvas(), im.img, im.density)
		im.readTexture = true
	}
	return sizedTexture(im.texture, src), im.loaded
}

// sizedTexture returns tex, kept for every source of its image, at the size src declares.
func sizedTexture(tex canvasmesh.Texture, src driver.ImageSource) canvasmesh.Texture {
	if driver.ValidImageSize(src.Size) {
		tex.Points = src.Size
	}
	return tex
}

// fontCSS is the CSS font shorthand of fnt.
func fontCSS(fnt driver.Font) string {
	family := cssFamily(fnt.Family)
	style := ""
	if fnt.Italic {
		style = "italic "
	}
	if fnt.Variant&driver.FontSmallCaps != 0 {
		style += "small-caps "
	}
	return style + strconv.Itoa(int(fnt.Weight)) + " " + webstyle.Px(fnt.Size) + " " + family
}

// describeNodes gives a canvas's named parts to assistive technology: an
// element each inside the <canvas>, which browsers expose as its children at
// their bounds and never draw. Existing elements are reconciled in place so
// keyboard/screen-reader focus and ARIA live regions survive redraws.
func (s *surface) describeNodes(v *view, nodes []driver.CanvasNode) {
	prevEls := v.canvasNodeEls
	byID := make(map[string]js.Value, len(prevEls))
	for _, el := range prevEls {
		if id := el.Call("getAttribute", "data-canvas-node-id").String(); id != "" {
			byID[id] = el
		}
	}
	nextEls := make([]js.Value, len(nodes))
	used := make(map[string]bool, len(nodes))
	for i := range nodes {
		n := &nodes[i]
		id := n.NodeID()
		var el js.Value
		if id != "" && !used[id] {
			if existing, ok := byID[id]; ok {
				el = existing
				used[id] = true
			}
		} else if id == "" && i < len(prevEls) && prevEls[i].Call("getAttribute", "data-canvas-node-id").String() == "" {
			el = prevEls[i]
		}
		if !el.Truthy() {
			el = s.doc.Call("createElement", "div")
			el.Call("setAttribute", "data-canvas-node", "")
		}
		applyCanvasNodeAttrs(el, v, n, i)
		nextEls[i] = el
	}
	for _, old := range prevEls {
		kept := false
		for _, cur := range nextEls {
			if cur.Equal(old) {
				kept = true
				break
			}
		}
		if !kept {
			old.Call("remove")
		}
	}
	for i, el := range nextEls {
		cur := v.inner.Get("children").Index(i)
		if !cur.Truthy() {
			v.inner.Call("appendChild", el)
		} else if !cur.Equal(el) {
			v.inner.Call("insertBefore", el, cur)
		}
	}
	v.canvasNodeEls = nextEls
}

func applyCanvasNodeAttrs(el js.Value, v *view, n *driver.CanvasNode, index int) {
	flag := func(on bool) string {
		if on {
			return "true"
		}
		return ""
	}
	setAttr(el, "role", roles[n.Role])
	setAttr(el, "aria-label", n.Label)
	setAttr(el, "aria-description", n.Hint)
	setAttr(el, "data-testid", n.TestID)
	setAttr(el, "data-canvas-node-id", n.NodeID())
	selected := flag(n.Selected)
	if n.Role == driver.RoleTab || n.Role == driver.RoleOption {
		selected = strconv.FormatBool(n.Selected)
	}
	setAttr(el, "aria-selected", selected)
	setAttr(el, "aria-disabled", flag(n.Disabled))
	expanded := ""
	if n.Expanded != driver.ExpandedUnset {
		expanded = strconv.FormatBool(n.Expanded == driver.ExpandedTrue)
	}
	setAttr(el, "aria-expanded", expanded)
	checked := ""
	switch {
	case n.Checked == driver.CheckedMixed:
		checked = "mixed"
	case n.Checked == driver.CheckedTrue:
		checked = "true"
	case n.Checked == driver.CheckedFalse || n.IsCheckable():
		checked = "false"
	}
	setAttr(el, "aria-checked", checked)
	setAttr(el, "aria-busy", flag(n.Busy))
	var lo, hi, now string
	if n.HasRange() {
		f := func(x float32) string { return strconv.FormatFloat(float64(x), 'g', -1, 32) }
		lo, hi, now = f(n.Min), f(n.Max), f(n.Value)
	}
	setAttr(el, "aria-valuemin", lo)
	setAttr(el, "aria-valuemax", hi)
	setAttr(el, "aria-valuenow", now)
	setAttr(el, "aria-valuetext", n.ValueText)
	setAttr(el, "aria-live", liveRegions[n.Live])
	setAttr(el, "aria-orientation", orientations[n.Orientation])
	text := n.Label
	if n.Live != driver.LiveRegionNone {
		text = n.LiveText()
	}
	if el.Get("textContent").String() != text {
		el.Set("textContent", text)
	}
	tabIndex := ""
	if !n.Disabled && (n.EffectiveActions() != 0 || (v.events.Has(driver.EventPress) && n.Role == driver.RoleButton)) {
		tabIndex = "0"
	} else if el.Call("getAttribute", "tabindex").String() == "-1" {
		tabIndex = "-1"
	}
	setAttr(el, "tabindex", tabIndex)
	el.Set("nsgoNodeIdx", index)
	el.Set("nsgoCenter", []any{float64(n.Bounds.Origin.X + n.Bounds.Size.Width/2),
		float64(n.Bounds.Origin.Y + n.Bounds.Size.Height/2)})
	setStyle(el, map[string]string{"position": "absolute", "left": webstyle.Px(n.Bounds.Origin.X),
		"top": webstyle.Px(n.Bounds.Origin.Y), "width": webstyle.Px(n.Bounds.Size.Width), "height": webstyle.Px(n.Bounds.Size.Height)})
}

func (s *surface) canvasNodeOf(el js.Value) (*view, *driver.CanvasNode) {
	if !el.Truthy() || !el.Call("hasAttribute", "data-canvas-node").Bool() {
		return nil, nil
	}
	parent := el.Get("parentElement")
	if !parent.Truthy() {
		return nil, nil
	}
	owner := parent.Get("parentElement")
	cv := s.viewOf(owner)
	if cv == nil || cv.drawing == nil {
		return nil, nil
	}
	idx := el.Get("nsgoNodeIdx")
	if idx.IsUndefined() {
		return cv, nil
	}
	i := idx.Int()
	if i < 0 || i >= len(cv.drawing.Nodes) {
		return cv, nil
	}
	return cv, &cv.drawing.Nodes[i]
}

// canvasNodePress activates the canvas node el stands for: via
// OnAccessibilityAction when the canvas handles it, or by pressing at its
// center as a pointer there would.
func (s *surface) canvasNodePress(el js.Value) bool {
	if !el.Truthy() || el.Get("nsgoCenter").IsUndefined() {
		return false
	}
	if cv, n := s.canvasNodeOf(el); cv != nil && n != nil {
		if n.Disabled {
			return true
		}
		if cv.events.Has(driver.EventAccessibilityAction) && n.HasAction(driver.ActionActivate) {
			s.send(cv, driver.Event{
				Kind:       driver.EventAccessibilityAction,
				Text:       driver.ActionActivate,
				CanvasNode: n.NodeID(),
			})
			return true
		}
	}
	center := el.Get("nsgoCenter")
	owner := el.Get("parentElement").Get("parentElement")
	box := owner.Call("getBoundingClientRect")
	x := box.Get("left").Float() + center.Index(0).Float()
	y := box.Get("top").Float() + center.Index(1).Float()
	if cv := s.viewOf(owner); cv != nil && cv.size.Width > 0 && cv.size.Height > 0 {
		sx := box.Get("width").Float() / float64(cv.size.Width)
		sy := box.Get("height").Float() / float64(cv.size.Height)
		x = box.Get("left").Float() + (float64(cv.border.Left)+center.Index(0).Float())*sx
		y = box.Get("top").Float() + (float64(cv.border.Top)+center.Index(1).Float())*sy
	}
	v := s.target(s.doc.Call("elementFromPoint", x, y))
	if v == nil {
		return true
	}
	at := v.el.Call("getBoundingClientRect")
	host := s.host.Call("getBoundingClientRect")
	ev := driver.Event{Count: 1,
		Point: driver.Point{X: driver.Points(x - at.Get("left").Float()), Y: driver.Points(y - at.Get("top").Float())},
		Page:  driver.Point{X: driver.Points(x - host.Get("left").Float()), Y: driver.Points(y - host.Get("top").Float())}}
	for _, k := range []driver.EventKind{driver.EventPressDown, driver.EventPressUp, driver.EventPress} {
		ev.Kind = k
		s.send(v, ev)
	}
	return true
}

// canvasNodeKeyDown handles keyboard actions on a focused canvas node element.
func (s *surface) canvasNodeKeyDown(e, el js.Value) bool {
	cv, n := s.canvasNodeOf(el)
	if cv == nil || n == nil {
		return false
	}
	if n.Disabled || composingKey(e) {
		return true
	}
	if keyModifiers(e).HoldsShortcut(false) {
		return false // a shortcut of the app or the browser
	}
	var action string
	switch e.Get("key").String() {
	case "ArrowUp", "ArrowRight":
		action = driver.ActionIncrement
	case "ArrowDown", "ArrowLeft":
		action = driver.ActionDecrement
	case "Enter", " ":
		action = driver.ActionActivate
	case "Escape":
		action = driver.ActionDismiss
	case "PageUp", "PageDown":
		action = driver.ActionScroll
	}
	if action != "" && cv.events.Has(driver.EventAccessibilityAction) && n.HasAction(action) {
		e.Call("preventDefault")
		e.Call("stopPropagation")
		s.send(cv, driver.Event{
			Kind:       driver.EventAccessibilityAction,
			Text:       action,
			CanvasNode: n.NodeID(),
		})
		return true
	}
	if action == driver.ActionActivate && !e.Get("repeat").Bool() {
		e.Call("preventDefault")
		s.canvasNodePress(el)
		return true
	}
	return false
}
