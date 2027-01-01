//go:build windows

package windows

import (
	"image"
	"math"
	"unsafe"

	"github.com/nsgo-dev/nsgo/internal/driver"
	"github.com/nsgo-dev/nsgo/internal/platform/canvasdither"
)

const maxDitherPixels = 1 << 24

func invertMatrix(m matrix) (matrix, bool) {
	det := m.a*m.d - m.b*m.c
	if det == 0 || math.IsNaN(det) || math.IsInf(det, 0) {
		return matrix{}, false
	}
	return matrix{
		a: m.d / det, b: -m.b / det, c: -m.c / det, d: m.a / det,
		e: (m.c*m.f - m.d*m.e) / det, f: (m.b*m.e - m.a*m.f) / det,
	}, true
}

// rectPixels maps r in canvas points to whole canvas pixels at scale, rounded
// out, or empty when r is empty or not finite.
func rectPixels(r rectF, scale float32) image.Rectangle {
	if r.empty() || !(scale > 0) {
		return image.Rectangle{}
	}
	s := float64(scale)
	l, t, ri, b := float64(r.left)*s, float64(r.top)*s, float64(r.right)*s, float64(r.bottom)*s
	if math.IsNaN(l) || math.IsNaN(t) || math.IsNaN(ri) || math.IsNaN(b) ||
		math.IsInf(l, 0) || math.IsInf(t, 0) || math.IsInf(ri, 0) || math.IsInf(b, 0) {
		return image.Rectangle{}
	}
	return image.Rect(int(math.Floor(l)), int(math.Floor(t)), int(math.Ceil(ri)), int(math.Ceil(b)))
}

// clipPixels returns the canvas pixels that the canvas bounds and active clips
// leave visible.
func (c *canvasPlayer) clipPixels() image.Rectangle {
	scale := c.pixels()
	if !(scale > 0) || c.width <= 0 || c.height <= 0 {
		return image.Rectangle{}
	}
	r := rectF{0, 0, c.width, c.height}
	invWorld, ok := invertMatrix(c.world)
	if !ok {
		return image.Rectangle{}
	}
	for _, q := range c.p.pushed {
		toCanvas := identity
		if q.m != c.world {
			toCanvas = q.m.then(invWorld)
		}
		switch {
		case q.clip:
			r = r.intersect(mapBounds(toCanvas, q.rect))
		case q.mask != nil:
			var b rectF
			t := toCanvas.d2d()
			if !failed(q.mask.call(geometryGetBounds, uintptr(unsafe.Pointer(&t)), uintptr(unsafe.Pointer(&b)))) {
				r = r.intersect(b)
			}
		}
	}
	return rectPixels(r, scale)
}

// ditheredGradient returns a bitmap brush of g under alpha, dithered on the
// canvas's own pixel grid, for painting within bounds (in canvas points, or
// the clip when nil). brushToView maps the paint call's user space to canvas
// points (identity for paths, the text transform for text). It reports false
// when g has no steps to dither or cannot be drawn this way.
func (c *canvasPlayer) ditheredGradient(g *driver.CanvasGradient, brushToView matrix, alpha float32, bounds *rectF) (*comObject, bool) {
	scale := c.pixels()
	if !(scale > 0) {
		return nil, false
	}
	userToPx := c.st.ctm.then(scaling(float64(scale), float64(scale)))
	pxToUser, ok := invertMatrix(userToPx)
	if !ok {
		return nil, false
	}
	invBrushToView, ok := invertMatrix(brushToView)
	if !ok {
		return nil, false
	}
	d := canvasdither.NewGradient(g, [6]float64{pxToUser.a, pxToUser.b, pxToUser.c, pxToUser.d, pxToUser.e, pxToUser.f}, float64(alpha))
	if d == nil {
		return nil, false
	}
	r := c.clipPixels()
	if sh := c.st.shadow; !r.Empty() && visible(sh.Color) && (sh.X != 0 || sh.Y != 0 || sh.R() != 0) {
		// A shape partly outside the clip can still cast a shadow into it.
		sigma := max(float64(sh.R()), 0) / 2 * float64(scale)
		ox := int(math.Floor(float64(sh.X) * float64(scale)))
		oy := int(math.Floor(float64(sh.Y) * float64(scale)))
		need := r.Inset(-canvasdither.Reach(sigma)).Sub(image.Pt(ox, oy)).Inset(-2)
		r = r.Union(need)
	}
	if bounds != nil {
		// Direct2D's antialiased edges stay within a pixel of the geometry bounds.
		r = r.Intersect(rectPixels(*bounds, scale).Inset(-1))
	}
	if r.Empty() {
		return c.clearTextBrush(), true
	}
	w, h := r.Dx(), r.Dy()
	if uint64(w)*uint64(h) > maxDitherPixels {
		return nil, false
	}
	pix := make([]byte, w*h*4)
	d.Draw(pix, w*4, r)
	props := bitmapProperties1{format: dxgiFormatBGRA, alphaMode: d2dAlphaPremultiplied, dpiX: 96, dpiY: 96}
	var bmp, b *comObject
	if failed(c.p.dc.callSize(dcCreateBitmap, uint32(w), uint32(h), uintptr(unsafe.Pointer(&pix[0])), uintptr(w*4),
		uintptr(unsafe.Pointer(&props)), uintptr(unsafe.Pointer(&bmp)))) || bmp == nil {
		return nil, false
	}
	defer bmp.release()
	bmpToView := matrix{
		a: 1 / float64(scale),
		d: 1 / float64(scale),
		e: float64(r.Min.X) / float64(scale),
		f: float64(r.Min.Y) / float64(scale),
	}
	brushProps := struct {
		opacity   float32
		transform matrix3x2
	}{1, bmpToView.then(invBrushToView).d2d()}
	bitmapProps := struct{ x, y, interpolation uint32 }{d2dExtendClamp, d2dExtendClamp, d2dInterpolationNearest}
	if failed(c.p.dc.call(rtCreateBitmapBrush, bmp.ptr(), uintptr(unsafe.Pointer(&bitmapProps)), uintptr(unsafe.Pointer(&brushProps)),
		uintptr(unsafe.Pointer(&b)))) || b == nil {
		return nil, false
	}
	return b, true
}

// ditheredShadow draws the shadow sh of what list recorded, blurring its alpha
// mask in 16 bits and dithering the color on the canvas's own pixel grid. It
// reports false when the area is too large or Direct2D cannot make the bitmaps,
// so the caller falls back to Direct2D's shadow effect.
func (c *canvasPlayer) ditheredShadow(list *comObject, sh driver.DrawOp) bool {
	scale := c.pixels()
	if !(scale > 0) {
		return false
	}
	clip := c.clipPixels()
	if clip.Empty() {
		return true
	}
	sigma := max(float64(sh.R()), 0) / 2 * float64(scale)
	area := clip.Inset(-canvasdither.Reach(sigma))
	bake := c.p.g.bake
	var bounds rectF
	if !failed(bake.call(dcGetImageLocalBounds, list.ptr(), uintptr(unsafe.Pointer(&bounds)))) {
		if bounds.empty() || math.IsInf(float64(bounds.left), 0) || math.IsInf(float64(bounds.right), 0) ||
			math.IsInf(float64(bounds.top), 0) || math.IsInf(float64(bounds.bottom), 0) {
			return true
		}
		shifted := rectF{bounds.left + sh.X, bounds.top + sh.Y, bounds.right + sh.X, bounds.bottom + sh.Y}
		area = area.Intersect(rectPixels(shifted, scale).Inset(-2))
	}
	if area.Empty() {
		return true
	}
	w, h := area.Dx(), area.Dy()
	if uint64(w)*uint64(h) > maxDitherPixels {
		return false
	}
	mask := c.shadowMask(list, area, sh.X, sh.Y, scale)
	if mask == nil {
		return false
	}
	pix, at := canvasdither.Shadow(mask, sigma, sh.Color, clip)
	if at.Empty() {
		return true
	}
	props := bitmapProperties1{format: dxgiFormatBGRA, alphaMode: d2dAlphaPremultiplied, dpiX: 96, dpiY: 96}
	var bmp *comObject
	if failed(c.p.dc.callSize(dcCreateBitmap, uint32(at.Dx()), uint32(at.Dy()), uintptr(unsafe.Pointer(&pix[0])), uintptr(at.Dx()*4),
		uintptr(unsafe.Pointer(&props)), uintptr(unsafe.Pointer(&bmp)))) || bmp == nil {
		return false
	}
	defer bmp.release()
	c.p.setTransform(c.world)
	dst := rectF{
		float32(at.Min.X) / scale,
		float32(at.Min.Y) / scale,
		float32(at.Max.X) / scale,
		float32(at.Max.Y) / scale,
	}
	c.p.dc.callF(rtDrawBitmap, 0b100, bmp.ptr(), uintptr(unsafe.Pointer(&dst)), f32(1), d2dInterpolationNearest, 0)
	return true
}

// shadowMask rasterizes list, offset by (ox, oy) canvas points, into the alpha
// channel over canvas pixels area.
func (c *canvasPlayer) shadowMask(list *comObject, area image.Rectangle, ox, oy, scale float32) *image.Alpha {
	w, h := uint32(area.Dx()), uint32(area.Dy())
	bake := c.p.g.bake
	props := bitmapProperties1{
		format:    dxgiFormatBGRA,
		alphaMode: d2dAlphaPremultiplied,
		dpiX:      96 * scale,
		dpiY:      96 * scale,
		options:   d2dBitmapTarget,
	}
	var target, readable *comObject
	if failed(bake.callSize(dcCreateBitmap, w, h, 0, 0, uintptr(unsafe.Pointer(&props)), uintptr(unsafe.Pointer(&target)))) || target == nil {
		return nil
	}
	defer target.release()
	props.options = d2dBitmapCPURead | d2dBitmapCannotDraw
	if failed(bake.callSize(dcCreateBitmap, w, h, 0, 0, uintptr(unsafe.Pointer(&props)), uintptr(unsafe.Pointer(&readable)))) || readable == nil {
		return nil
	}
	defer readable.release()
	bake.call(dcSetTarget, target.ptr())
	bake.callF(rtSetDpi, 0b11, f32(96*scale), f32(96*scale))
	setTextRenderingParams(bake, c.p.windowHWND(), scale)
	bake.call(rtBeginDraw)
	clearCol := colorF{}
	bake.call(rtClear, uintptr(unsafe.Pointer(&clearCol)))
	t := translation(float64(ox)-float64(area.Min.X)/float64(scale), float64(oy)-float64(area.Min.Y)/float64(scale)).d2d()
	bake.call(rtSetTransform, uintptr(unsafe.Pointer(&t)))
	bake.call(dcDrawImage, list.ptr(), 0, 0, d2dInterpolationLinear, 0)
	hr := bake.call(rtEndDraw, 0, 0)
	bake.call(dcSetTarget, 0)
	if failed(hr) {
		return nil
	}
	if failed(readable.call(bitmapCopyFromBitmap, 0, target.ptr(), 0)) {
		return nil
	}
	var mapped struct {
		pitch uint32
		bits  *byte
	}
	if failed(readable.call(bitmapMap, d2dMapRead, uintptr(unsafe.Pointer(&mapped)))) {
		return nil
	}
	defer readable.call(bitmapUnmap)
	if mapped.bits == nil || mapped.pitch < w*4 {
		return nil
	}
	mask := image.NewAlpha(area)
	rows := unsafe.Slice(mapped.bits, int(mapped.pitch)*int(h))
	iw, ih, pitch := int(w), int(h), int(mapped.pitch)
	for y := range ih {
		src := rows[y*pitch:]
		dst := mask.Pix[y*iw : (y+1)*iw]
		for x := range iw {
			dst[x] = src[x*4+3]
		}
	}
	return mask
}
