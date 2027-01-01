//go:build linux && !android

package linux

import (
	"math"
	"unsafe"

	"github.com/nsgo-dev/nsgo/internal/driver"
	"github.com/nsgo-dev/nsgo/internal/platform/canvasmesh"
)

func (p *canvasPlayer) vertices(op *driver.DrawOp) {
	imgSrc := p.drawing.Image(op)
	if imgSrc == nil {
		return
	}
	if draw, ok := p.drawing.ImageRect(op); ok {
		p.image(&draw)
		return
	}
	var texture canvasmesh.Texture
	switch src := *imgSrc; {
	case src.Pixels != nil:
		texture = canvasmesh.RGBA(src.Pixels, src.Size)
	case src.Offscreen != nil:
		e := p.offscreenSurface(src.Offscreen)
		if e == nil || e.surface == 0 {
			return
		}
		data, stride := cairoImageSurfaceGetData(e.surface), int(cairoImageSurfaceGetStride(e.surface))
		if data == 0 || stride < e.width*4 {
			return
		}
		texture = canvasmesh.Texture{Pix: unsafe.Slice((*byte)(cPointer(data)), stride*e.height), Width: e.width, Height: e.height,
			Stride: stride, Points: offscreenPoints(src, e), BGRA: true}
	default:
		slot := p.canvasImage(src)
		if slot == nil || slot.pic == nil {
			p.waited = p.waited || (slot != nil && slot.load != nil)
			return
		}
		pic := slot.pic
		texture = canvasmesh.Texture{Pix: pic.pix, Width: pic.width, Height: pic.height,
			Stride: pic.width * 4, Points: slot.naturalAt(src.Size), BGRA: !pic.rgba}
	}
	var m cairoMatrix
	cairoGetMatrix(p.cr, &m)
	view := p.shownPixels(&m)
	ctm := [6]float64{m.xx, m.yx, m.xy, m.yy, m.x0, m.y0}
	whole := canvasmesh.Fit(p.drawing, op, texture, ctm, view)
	if whole.Width == 0 {
		p.composed(func() {}) // which clears under copy
		return
	}
	part := whole.Part(whole.Pixels(ctm), view)
	// Cairo places a scaled picture's pixels in fixed point from its corner, so the surface keeps the whole raster's corner and stays empty up to the part, unless that is too much.
	left, top := 0, 0
	if !whole.Capped() {
		left, top = part.Left, part.Top
	}
	const formatARGB32 = 0
	surf := cairoImageSurfaceCreate(formatARGB32, int32(part.Left+part.Width-left), int32(part.Top+part.Height-top))
	defer cairoSurfaceDestroy(surf)
	data, stride := cairoImageSurfaceGetData(surf), int(cairoImageSurfaceGetStride(surf))
	if data == 0 {
		return
	}
	rows := unsafe.Slice((*byte)(cPointer(data)), stride*(part.Top+part.Height-top))
	part.Pix, part.Stride, part.BGRA = rows[(part.Top-top)*stride+(part.Left-left)*4:], stride, true
	canvasmesh.Draw(part, p.drawing, op, texture)
	cairoSurfaceMarkDirty(surf)
	p.drawImagePart(op, surf, whole.Width, whole.Height, driver.Size{Width: driver.Points(op.W), Height: driver.Points(op.H)}, left, top)
}

// shownPixels returns the pixels, in the space ctm maps to, where what the context draws now shows: those its clip leaves and, with a shadow, those the shadow falls from.
func (p *canvasPlayer) shownPixels(ctm *cairoMatrix) canvasmesh.Rect {
	targetOf(p.cr) // loads cairoClipExtents
	device := cairoMatrix{xx: 1, yy: 1}
	cairoSetMatrix(p.cr, &device)
	var r canvasmesh.Rect
	cairoClipExtents(p.cr, &r.X0, &r.Y0, &r.X1, &r.Y1)
	cairoSetMatrix(p.cr, ctm)
	sh := p.st.shadow
	if sh.Color&0xff == 0 || r.Empty() {
		return r
	}
	// The offset and the blur are in the canvas's points whatever the transform. The blur ends within four of its deviations, half of its size each, and the mask it is made from may have as few as a pixel a point.
	b, x, y := p.base, float64(sh.X), float64(sh.Y)
	scale := max(math.Hypot(b.xx, b.yx), math.Hypot(b.xy, b.yy))
	return r.Casting(b.xx*x+b.xy*y, b.yx*x+b.yy*y, (2*float64(sh.R())+3)*scale+4)
}
