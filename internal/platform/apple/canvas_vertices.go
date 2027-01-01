//go:build darwin

package apple

import (
	"bytes"
	"math"
	"unsafe"

	"github.com/nsgo-dev/nsgo/internal/driver"
	"github.com/nsgo-dev/nsgo/internal/platform/canvasmesh"
)

func (p *player) vertices(op *driver.DrawOp) {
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
	case src.Offscreen != nil && p.host.image == nil:
		img, width, height, points, waited := offscreenImage(src, p.host)
		p.waited = p.waited || waited
		if img == 0 {
			return
		}
		defer Release(img)
		texture = offscreenMeshTexture(src.Offscreen.ID, img, int(width), int(height), points)
	default:
		var im *loadedImage
		if p.host.image != nil {
			im = p.host.image(src, p.host.Ratio)
			if !im.ready() {
				return
			}
		} else {
			im = canvasImage(src, p.host)
			if !im.ready() {
				p.waited = p.waited || im == nil || !im.failed
				return
			}
		}
		if im.image == 0 && im.metal != 0 {
			p.drawCompressedMetal(op, src, im)
			return
		}
		texture = im.meshTexture(src)
	}
	if len(texture.Pix) == 0 {
		return
	}
	// Without rotation or skew, the raster's pixels are the context's, so compositing it copies them rather than resampling them.
	m := cgContextGetCTM(p.ctx)
	ctm, view := [6]float64{m.A, m.B, m.C, m.D, m.X, m.Y}, p.shownPixels(m)
	dst, aligned := canvasmesh.Visible(p.drawing, op, texture, ctm, view)
	if dst.Width == 0 {
		if p.st().composite.Unbounded() {
			// Nothing to draw, but the operator clears the canvas around it.
			p.layered(false, paintShaded, false, func() {})
		}
		return
	}
	sampling := op.Sampling()
	if aligned {
		sampling = driver.ImageSamplingNearest
	}
	x, y, w, h := dst.X+float64(dst.Left)/dst.ScaleX, dst.Y+float64(dst.Top)/dst.ScaleY, dst.Width, dst.Height
	at := 0
	if !aligned {
		// An image of the whole raster's size keeps how Core Graphics resamples its pixels, whichever of them it holds, unless that is too much.
		if whole := canvasmesh.Fit(p.drawing, op, texture, ctm, view); whole.Capped() {
			x, y, w, h = whole.X, whole.Y, whole.Width, whole.Height
			at = (dst.Top*w + dst.Left) * 4
		}
	}
	// Core Animation's backing stores are BGRA, which the raster writes directly.
	pix := make([]byte, w*h*4)
	dst.Pix, dst.Stride, dst.BGRA = pix[at:], w*4, true
	canvasmesh.Draw(dst, p.drawing, op, texture)
	img := bgraImage(pix, w, h)
	if img != 0 {
		defer Release(img)
		p.drawImage(img, x, y, float64(w)/dst.ScaleX, float64(h)/dst.ScaleY, sampling)
	}
}

// shownPixels returns the context's pixels, those ctm maps to, where what it draws now shows: those its clip leaves and, with a shadow, those the shadow falls from.
func (p *player) shownPixels(ctm affine) canvasmesh.Rect {
	box := cgContextGetClipBoundingBox(p.ctx)
	r := canvasmesh.Map([6]float64{ctm.A, ctm.B, ctm.C, ctm.D, ctm.X, ctm.Y},
		canvasmesh.Rect{X0: box.Origin.X, Y0: box.Origin.Y, X1: box.Origin.X + box.Size.Width, Y1: box.Origin.Y + box.Size.Height}).Grow(1)
	st := p.st()
	if !st.shadow || box.Size.Width <= 0 || box.Size.Height <= 0 {
		return r
	}
	// The offset and the blur are in the canvas's points whatever the transform. The blur ends within four of its deviations, half of its size each.
	b, x, y := p.base, st.shadowOffset.Width, st.shadowOffset.Height
	scale := max(math.Hypot(b.A, b.B), math.Hypot(b.C, b.D))
	return r.Casting(b.A*x+b.C*y, b.B*x+b.D*y, 2*st.shadowBlur*scale+4)
}

// bgraImage makes a CGImage of premultiplied BGRA pixels, copying them.
func bgraImage(pix []byte, w, h int) uintptr {
	if w <= 0 || h <= 0 || len(pix) < w*h*4 {
		return 0
	}
	cfData := cfDataCreate(0, &pix[0], w*h*4)
	defer Release(cfData)
	provider := cgDataProviderCreateWithData(cfData)
	defer Release(provider)
	const premultipliedFirst, byteOrder32Little = 2, 2 << 12
	return cgImageCreate(w, h, 8, 32, w*4, srgb, premultipliedFirst|byteOrder32Little, provider, 0, true, 0)
}

func (im *loadedImage) meshTexture(src driver.ImageSource) canvasmesh.Texture {
	w, h := int(im.width), int(im.height)
	if im.meshPixels == nil {
		im.meshPixels = imagePixels(im.image, w, h)
	}
	return canvasmesh.Texture{Pix: im.meshPixels, Width: w, Height: h, Stride: w * 4, Points: im.pointsAs(src), BGRA: true}
}

// offscreenMeshTexture returns the pixels of img, offscreen drawing id's image, read once per cached version.
func offscreenMeshTexture(id uint64, img uintptr, w, h int, points driver.Size) canvasmesh.Texture {
	offscreenMu.Lock()
	e := offscreenCache[id]
	var pix []byte
	if e != nil && e.image == img {
		pix = e.meshPixels
	}
	offscreenMu.Unlock()
	if pix == nil {
		pix = imagePixels(img, w, h)
		offscreenMu.Lock()
		if e != nil && offscreenCache[id] == e && e.image == img {
			e.meshPixels = pix
		}
		offscreenMu.Unlock()
	}
	return canvasmesh.Texture{Pix: pix, Width: w, Height: h, Stride: w * 4, Points: points, BGRA: true}
}

// imagePixels draws img, w by h pixels, into premultiplied BGRA bytes.
func imagePixels(img uintptr, w, h int) []byte {
	if w <= 0 || h <= 0 {
		return nil
	}
	bitmapsLoaded.Do(loadBitmaps)
	const premultipliedFirst, byteOrder32Little = 2, 2 << 12
	ctx := cgBitmapContextCreate(0, uintptr(w), uintptr(h), 8, uintptr(w*4), srgb, premultipliedFirst|byteOrder32Little)
	if ctx == 0 {
		return nil
	}
	defer Release(ctx)
	cgContextDrawImage(ctx, Rect(0, 0, float64(w), float64(h)), img)
	data := cgBitmapContextGetData(ctx)
	if data == 0 {
		return nil
	}
	return bytes.Clone(unsafe.Slice(*(**byte)(unsafe.Pointer(&data)), w*h*4))
}
