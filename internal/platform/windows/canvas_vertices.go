//go:build windows

package windows

import (
	"math"
	"unsafe"

	"github.com/nsgo-dev/nsgo/internal/driver"
	"github.com/nsgo-dev/nsgo/internal/platform/canvasmesh"
)

const (
	bitmapMap        = 14
	bitmapUnmap      = 15
	d2dBitmapCPURead = 4
	d2dMapRead       = 1
)

func (c *canvasPlayer) vertices(op *driver.DrawOp) {
	imgSrc := c.drawing.Image(op)
	if imgSrc == nil {
		return
	}
	if draw, ok := c.drawing.ImageRect(op); ok {
		c.image(&draw)
		return
	}
	var texture canvasmesh.Texture
	switch src := *imgSrc; {
	case src.Pixels != nil:
		texture = canvasmesh.RGBA(src.Pixels, src.Size)
	case src.Offscreen != nil:
		e := c.offscreen(src.Offscreen)
		if e == nil || e.bitmap == nil {
			return
		}
		texture = c.p.offscreenTexture(e, src.Offscreen)
		if driver.ValidImageSize(src.Size) {
			texture.Points = src.Size
		}
	default:
		slot := c.p.canvasImage(src)
		if slot == nil || slot.pic == nil || len(slot.pic.frames) == 0 {
			c.waited = c.waited || (slot != nil && slot.load != nil)
			return
		}
		pic := slot.pic
		texture = canvasmesh.Texture{Pix: pic.frames[0].Pix, Width: pic.width, Height: pic.height,
			Stride: pic.width * 4, Points: slot.naturalAt(src.Size), BGRA: true}
	}
	if len(texture.Pix) == 0 {
		return
	}
	view := c.shownPixels()
	k, m := float64(c.p.scale), c.st.ctm.then(c.world)
	ctm := [6]float64{m.a * k, m.b * k, m.c * k, m.d * k, m.e * k, m.f * k}
	whole := canvasmesh.Fit(c.drawing, op, texture, ctm, view)
	if whole.Width == 0 {
		if c.off != nil && c.st.composite.Unbounded() {
			// Nothing to draw, but the operator clears the canvas around it.
			c.paint(func(*comObject, matrix) {})
		}
		return
	}
	part := whole.Part(whole.Pixels(ctm), view)
	part.Stride, part.BGRA = part.Width*4, true
	part.Pix = make([]byte, part.Stride*part.Height)
	canvasmesh.Draw(part, c.drawing, op, texture)
	// A bitmap of the whole raster's size keeps how Direct2D places its pixels, whichever of them it holds, unless that is too much.
	size, at := whole, rectU{uint32(part.Left), uint32(part.Top), uint32(part.Left + part.Width), uint32(part.Top + part.Height)}
	dst := rectF{op.X, op.Y, op.X + op.W, op.Y + op.H}
	if !whole.Capped() {
		size, at = part, rectU{0, 0, uint32(part.Width), uint32(part.Height)}
		x, y := part.X+float64(part.Left)/part.ScaleX, part.Y+float64(part.Top)/part.ScaleY
		dst = rectF{float32(x), float32(y), float32(x + float64(part.Width)/part.ScaleX), float32(y + float64(part.Height)/part.ScaleY)}
	}
	props := bitmapProperties1{format: dxgiFormatBGRA, alphaMode: d2dAlphaPremultiplied, dpiX: 96, dpiY: 96}
	var bmp *comObject
	if failed(c.p.dc.callSize(dcCreateBitmap, uint32(size.Width), uint32(size.Height), 0, 0, uintptr(unsafe.Pointer(&props)), uintptr(unsafe.Pointer(&bmp)))) {
		return
	}
	defer bmp.release()
	if failed(bmp.call(bitmapCopyFromMemory, uintptr(unsafe.Pointer(&at)), uintptr(unsafe.Pointer(&part.Pix[0])), uintptr(part.Stride))) {
		return
	}
	c.paintBitmap(bmp, rectF{0, 0, float32(size.Width), float32(size.Height)}, dst, c.st.alpha, c.st.ctm, op.Sampling())
}

// shownPixels returns the pixels of the player's context where what it draws now shows: those the canvas and the clips leave and, with a shadow, those the shadow falls from.
func (c *canvasPlayer) shownPixels() canvasmesh.Rect {
	// A point more than the canvas, for the edges the clips smooth.
	box := mapBounds(c.world, rectF{-1, -1, c.width + 1, c.height + 1}).intersect(c.p.clipBounds())
	k := float64(c.p.scale)
	r := canvasmesh.Rect{X0: float64(box.left) * k, Y0: float64(box.top) * k, X1: float64(box.right) * k, Y1: float64(box.bottom) * k}
	sh := c.st.shadow
	if !visible(sh.Color) || r.Empty() {
		return r
	}
	// The offset and the blur are in the canvas's points whatever the transform. The blur ends within four of its deviations, half of its size each.
	w, x, y := c.world, float64(sh.X)*k, float64(sh.Y)*k
	scale := k * max(math.Hypot(w.a, w.b), math.Hypot(w.c, w.d))
	return r.Casting(w.a*x+w.c*y, w.b*x+w.d*y, 2*float64(sh.R())*scale+4)
}

// offscreenTexture returns e's pixels, which live on the GPU, copied once per version of off through a bitmap the CPU can read.
func (p *painter) offscreenTexture(e *offscreenEntry, off *driver.OffscreenCanvas) canvasmesh.Texture {
	pw, ph := off.PixelSize()
	if e.meshPixels == nil && pw > 0 && ph > 0 {
		e.meshPixels = bitmapPixels(p.dc, e.bitmap, uint32(pw), uint32(ph), e.scale)
	}
	return canvasmesh.Texture{Pix: e.meshPixels, Width: pw, Height: ph, Stride: pw * 4, Points: e.points, BGRA: true}
}
