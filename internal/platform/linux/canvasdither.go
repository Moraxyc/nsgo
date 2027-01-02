//go:build linux && !android

package linux

import (
	"image"
	"math"
	"runtime"
	"sync"
	"unsafe"

	"github.com/ebitengine/purego"

	"github.com/nsgo-dev/nsgo/internal/driver"
	"github.com/nsgo-dev/nsgo/internal/platform/canvasdither"
)

var (
	canvasTargetOnce            sync.Once
	cairoSurfaceGetDeviceScale  func(surface uintptr, x, y *float64)
	cairoSurfaceGetDeviceOffset func(surface uintptr, x, y *float64)
	cairoGetTarget              func(cr uintptr) uintptr
	cairoGetOperator            func(cr uintptr) int32
	cairoClipExtents            cairoExtents
	cairoFillExtents            cairoExtents
	cairoStrokeExtents          cairoExtents
)

// cairoExtents reads the bounds of a context's clip, fill or stroke in user
// space.
type cairoExtents func(cr uintptr, x0, y0, x1, y1 *float64)

// canvasTarget is the surface a canvas plays into, for what draws at its
// pixels.
type canvasTarget struct {
	device cairoMatrix // device space to the surface's pixels
	pixels cairoMatrix // the other way: the matrix for drawing at pixels
	user   cairoMatrix // user space to pixels
	clip   image.Rectangle
}

func targetOf(cr uintptr) canvasTarget {
	canvasTargetOnce.Do(func() {
		reg := purego.RegisterLibFunc
		reg(&cairoSurfaceGetDeviceScale, cairoLib, "cairo_surface_get_device_scale")
		reg(&cairoSurfaceGetDeviceOffset, cairoLib, "cairo_surface_get_device_offset")
		reg(&cairoGetTarget, cairoLib, "cairo_get_target")
		reg(&cairoGetOperator, cairoLib, "cairo_get_operator")
		reg(&cairoClipExtents, cairoLib, "cairo_clip_extents")
		reg(&cairoFillExtents, cairoLib, "cairo_fill_extents")
		reg(&cairoStrokeExtents, cairoLib, "cairo_stroke_extents")
	})
	var ctm cairoMatrix
	cairoGetMatrix(cr, &ctm)
	surface := cairoGetTarget(cr)
	sx, sy, ox, oy := 1.0, 1.0, 0.0, 0.0
	cairoSurfaceGetDeviceScale(surface, &sx, &sy)
	cairoSurfaceGetDeviceOffset(surface, &ox, &oy)
	t := canvasTarget{device: cairoMatrix{xx: sx, yy: sy, x0: ox, y0: oy},
		pixels: cairoMatrix{xx: 1 / sx, yy: 1 / sy, x0: -ox / sx, y0: -oy / sy}}
	t.user = t.device.then(ctm)
	t.clip = t.bounds(cr, &cairoClipExtents)
	return t
}

// bounds returns the pixels cr's extents reach.
func (t *canvasTarget) bounds(cr uintptr, extents *cairoExtents) image.Rectangle {
	var x0, y0, x1, y1 float64
	(*extents)(cr, &x0, &y0, &x1, &y1)
	left, top := math.Inf(1), math.Inf(1)
	right, bottom := math.Inf(-1), math.Inf(-1)
	for _, c := range [4][2]float64{{x0, y0}, {x1, y0}, {x0, y1}, {x1, y1}} {
		x, y := t.user.xx*c[0]+t.user.xy*c[1]+t.user.x0, t.user.yx*c[0]+t.user.yy*c[1]+t.user.y0
		left, top, right, bottom = min(left, x), min(top, y), max(right, x), max(bottom, y)
	}
	return image.Rect(int(math.Floor(left)), int(math.Floor(top)), int(math.Ceil(right)), int(math.Ceil(bottom)))
}

// ditheredGradient sets g under alpha, dithered, as the source of p's context
// for painting what extents bounds, or anything within the clip when nil. It reports false for a gradient
// without steps.
func (p *canvasPlayer) ditheredGradient(g *driver.CanvasGradient, alpha float64, extents *cairoExtents) bool {
	t := targetOf(p.cr)
	inv, ok := t.user.invert()
	if !ok {
		return false
	}
	d := canvasdither.NewGradient(g, [6]float64{inv.xx, inv.yx, inv.xy, inv.yy, inv.x0, inv.y0}, alpha)
	if d == nil {
		return false
	}
	r := t.clip
	if extents != nil {
		// Cairo's edges are within a pixel of the extents.
		r = r.Intersect(t.bounds(p.cr, extents).Inset(-1))
	}
	if r.Empty() {
		setColorAlpha(p.cr, 0, 0)
		return true
	}
	const formatARGB32 = 0
	surf := cairoImageSurfaceCreate(formatARGB32, int32(r.Dx()), int32(r.Dy()))
	defer cairoSurfaceDestroy(surf) // the source keeps it
	cairoSurfaceFlush(surf)
	data, stride := cairoImageSurfaceGetData(surf), int(cairoImageSurfaceGetStride(surf))
	if data == 0 {
		return false
	}
	d.Draw(unsafe.Slice((*byte)(cPointer(data)), stride*r.Dy()), stride, r)
	cairoSurfaceMarkDirty(surf)
	t.setSource(p.cr, surf, r.Min)
	cairoPatternSetExtend(cairoGetSource(p.cr), 3) // CAIRO_EXTEND_PAD
	return true
}

// setSource sets surf, its pixels on the target's from at on, as cr's source.
func (t *canvasTarget) setSource(cr, surf uintptr, at image.Point) {
	var ctm cairoMatrix
	cairoGetMatrix(cr, &ctm)
	cairoSetMatrix(cr, &t.pixels)
	cairoSetSourceSurface(cr, surf, float64(at.X), float64(at.Y))
	const filterNearest = 3
	cairoPatternSetFilter(cairoGetSource(cr), filterNearest)
	cairoSetMatrix(cr, &ctm)
}

// ditheredShadow draws the shadow sh of what draw paints as shadowed does,
// but blurs its mask in 16 bits and dithers its color. The mask covers what
// can reach the clip, so a part drawn again gets the whole's pixels. It
// reports false when that is too much, and under the copy operator, which
// takes the shadow's place around the shape too.
func (p *canvasPlayer) ditheredShadow(sh *driver.DrawOp, draw func(cr uintptr)) bool {
	const operatorOver, formatARGB32, formatA8 = 2, 0, 2
	t := targetOf(p.cr)
	if p.st.composite == driver.CompositeCopy {
		return false
	}
	operator := cairoGetOperator(p.cr)
	if t.clip.Empty() {
		return true
	}
	// The offset and the blur are in the canvas's points whatever the
	// transform.
	base := t.device.then(p.base)
	x, y := float64(sh.X), float64(sh.Y)
	x, y = base.xx*x+base.xy*y, base.yx*x+base.yy*y
	sigma := float64(sh.R()) / 2 * math.Sqrt(math.Abs(base.xx*base.yy-base.xy*base.yx))
	area := t.clip.Inset(-canvasdither.Reach(sigma))
	if area.Dx()*area.Dy() > 1<<24 {
		return false
	}
	alpha := &image.Alpha{Stride: (area.Dx() + 3) &^ 3, Rect: area}
	alpha.Pix = make([]byte, alpha.Stride*area.Dy())
	surf := cairoImageSurfaceCreateFor(unsafe.Pointer(&alpha.Pix[0]), formatA8, int32(area.Dx()), int32(area.Dy()), int32(alpha.Stride))
	mask := cairoCreate(surf)
	m := cairoMatrix{xx: 1, yy: 1, x0: x - float64(area.Min.X), y0: y - float64(area.Min.Y)}.then(t.user)
	cairoSetMatrix(mask, &m)
	path := cairoCopyPath(p.cr)
	cairoAppendPath(mask, path)
	cairoPathDestroy(path)
	draw(mask)
	cairoDestroy(mask)
	cairoSurfaceFlush(surf)
	pix, at := canvasdither.Shadow(alpha, sigma, sh.Color, t.clip)
	cairoSurfaceDestroy(surf)
	runtime.KeepAlive(alpha)
	if at.Empty() {
		if operator == operatorOver {
			return true
		}
		// Other operators change the clip where the shadow is not, too.
		pix, at = make([]byte, 4), image.Rectangle{Min: t.clip.Min, Max: t.clip.Min.Add(image.Pt(1, 1))}
	}
	surf = cairoImageSurfaceCreateFor(unsafe.Pointer(&pix[0]), formatARGB32, int32(at.Dx()), int32(at.Dy()), int32(4*at.Dx()))
	cairoSave(p.cr)
	t.setSource(p.cr, surf, at.Min)
	cairoPaintWithAlpha(p.cr, 1)
	cairoRestore(p.cr)
	cairoSurfaceDestroy(surf)
	runtime.KeepAlive(pix)
	return true
}
