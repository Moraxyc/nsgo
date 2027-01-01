//go:build windows

package windows

import (
	"math"
	"unsafe"

	"github.com/nsgo-dev/nsgo/internal/driver"
)

type atlasRectU struct{ left, top, right, bottom uint32 }

type atlasBatchSprite struct {
	dest   rectF
	source atlasRectU
	tint   colorF
	xform  matrix3x2
}

// atlasColorParts splits a sprite's Color into an opaque RGB tint (0xffffffff
// when white or zero) and an opacity factor in [0, 1].
func atlasColorParts(c driver.Color) (rgbTint driver.Color, alpha float32) {
	if c == 0 {
		return 0xffffffff, 1
	}
	a := c & 0xff
	if a == 0 {
		return 0xffffffff, 0
	}
	return c | 0xff, float32(a) / 255
}

func atlasColorComponents(c driver.Color) (r, g, b, a float32) {
	if c == 0 {
		return 1, 1, 1, 1
	}
	rf, gf, bf, af := c.Components()
	return float32(rf), float32(gf), float32(bf), float32(af)
}

func (c *canvasPlayer) atlas(op *driver.DrawOp) {
	imgSrc := c.drawing.Image(op)
	sprites := c.drawing.AtlasSprites(op)
	if imgSrc == nil || len(sprites) == 0 {
		return
	}
	if imgSrc.Offscreen != nil {
		c.composed(func() { c.atlasImages(op, sprites) })
		return
	}
	effSrc := *imgSrc
	effSrc.ColorSpace = c.drawing.ImageColorSpace(op)
	s := c.p.canvasImage(effSrc)
	if s == nil || s.pic == nil {
		c.waited = c.waited || (s != nil && s.load != nil)
		return
	}
	bitmap := s.bitmapOf(c.p.dc, 0)
	if bitmap == nil {
		return
	}
	kx, ky := s.pixelScales(effSrc)
	if c.batchAtlas(bitmap, sprites, kx, ky, s.pic.width, s.pic.height, op.Sampling()) {
		return
	}
	c.composed(func() { c.atlasParts(op, sprites, s, bitmap, kx, ky) })
}

// atlasParts draws each sprite as a part of bitmap, s's picture, kx and ky of whose pixels make a point.
func (c *canvasPlayer) atlasParts(op *driver.DrawOp, sprites driver.AtlasSprites, s *imageSlot, bitmap *comObject, kx, ky float32) {
	var tintedBitmaps map[driver.Color]*comObject
	defer func() {
		for _, bmp := range tintedBitmaps {
			bmp.release()
		}
	}()
	for _, sprite := range sprites {
		rgbTint, spriteAlpha := atlasColorParts(sprite.Color)
		if spriteAlpha == 0 {
			continue
		}
		bmp := bitmap
		if rgbTint != 0xffffffff {
			if s.canvasTint != nil && s.canvasTintColor == rgbTint && s.canvasTintGeneration == gfxGeneration {
				bmp = s.canvasTint
			} else if cached := tintedBitmaps[rgbTint]; cached != nil {
				bmp = cached
			} else {
				src := s.pic.frames[0].Pix
				pix := make([]byte, len(src))
				driver.TintImagePixels(pix, src, rgbTint, true, true)
				bmp = pictureBitmap(c.p.dc, s.pic, pix, s.src.ColorSpace)
				if bmp == nil {
					continue
				}
				if tintedBitmaps == nil {
					tintedBitmaps = map[driver.Color]*comObject{}
				}
				tintedBitmaps[rgbTint] = bmp
			}
		}
		source, dest := atlasRects(sprite, kx, ky)
		transform := atlasMatrix(sprite.Transform).then(c.st.ctm)
		c.hold(bmp)
		c.paintBitmap(bmp, source, dest, c.st.alpha*spriteAlpha, transform, op.Sampling())
	}
}

// atlasImages draws each sprite as the DrawImageFrom it stands for, for sources the sprite batch does not cover: offscreen drawings.
func (c *canvasPlayer) atlasImages(op *driver.DrawOp, sprites driver.AtlasSprites) {
	ctm, alpha := c.st.ctm, c.st.alpha
	for _, sprite := range sprites {
		rgbTint, spriteAlpha := atlasColorParts(sprite.Color)
		if spriteAlpha == 0 {
			continue
		}
		b := sprite.Rect
		c.st.ctm, c.st.alpha = atlasMatrix(sprite.Transform).then(ctm), alpha*spriteAlpha
		w, h := float32(b.Size.Width), float32(b.Size.Height)
		imgOp := c.drawing.AtlasSpriteImageOp(op, float32(b.Origin.X), float32(b.Origin.Y), w, h, 0, 0, w, h, rgbTint != 0xffffffff, rgbTint)
		c.image(&imgOp)
	}
	c.st.ctm, c.st.alpha = ctm, alpha
}

func atlasMatrix(t driver.AtlasTransform) matrix {
	return matrix{float64(t.A), float64(t.B), float64(t.C), float64(t.D), float64(t.TX), float64(t.TY)}
}

func atlasRects(sprite driver.AtlasSprite, kx, ky float32) (source, dest rectF) {
	r := sprite.Rect
	w, h := float32(r.Size.Width), float32(r.Size.Height)
	return canvasImageCrop(float32(r.Origin.X), float32(r.Origin.Y), w, h, kx, ky), rectF{0, 0, w, h}
}

func (c *canvasPlayer) batchAtlas(bitmap *comObject, sprites driver.AtlasSprites, kx, ky float32, width, height int, sampling driver.ImageSampling) bool {
	st := c.st
	sh := st.shadow
	if st.composite != driver.CompositeSourceOver || visible(sh.Color) && (sh.X != 0 || sh.Y != 0 || sh.R() != 0) {
		return false
	}
	dc := c.p.dc.query(&iidD2D1DeviceContext3)
	if dc == nil {
		return false
	}
	defer dc.release()

	spritesForD2D := make([]atlasBatchSprite, 0, len(sprites))
	canvas := st.ctm.then(c.world)
	hasColor := false
	hasTransform := false
	for _, sprite := range sprites {
		r, g, b, sa := atlasColorComponents(sprite.Color)
		if sa == 0 {
			continue
		}
		native, mirrored, ok := nativeAtlasSprite(sprite, canvas, kx, ky, c.p.scale, width, height)
		if !ok {
			return false
		}
		opacity := st.alpha * sa
		native.tint = colorF{r, g, b, opacity}
		hasColor = hasColor || r != 1 || g != 1 || b != 1 || opacity != 1
		hasTransform = hasTransform || mirrored
		spritesForD2D = append(spritesForD2D, native)
	}
	if len(spritesForD2D) == 0 {
		return true
	}
	var batch *comObject
	if failed(dc.call(dcCreateSpriteBatch, uintptr(unsafe.Pointer(&batch)))) || batch == nil {
		return false
	}
	defer batch.release()
	first := &spritesForD2D[0]
	stride := unsafe.Sizeof(*first)
	var tint *colorF
	var tintStride uintptr
	if hasColor {
		tint = &first.tint
		tintStride = stride
	}
	var xform *matrix3x2
	var xformStride uintptr
	if hasTransform {
		xform = &first.xform
		xformStride = stride
	}
	if failed(batch.call(spriteBatchAdd, uintptr(len(spritesForD2D)),
		uintptr(unsafe.Pointer(&first.dest)), uintptr(unsafe.Pointer(&first.source)),
		uintptr(unsafe.Pointer(tint)), uintptr(unsafe.Pointer(xform)),
		stride, stride, tintStride, xformStride)) {
		return false
	}
	c.p.setTransform(identity)
	aa := dc.call(rtGetAntialiasMode)
	dc.call(rtSetAntialiasMode, d2dAntialiasAliased)
	dc.call(dcDrawSpriteBatch, batch.ptr(), 0, uintptr(len(spritesForD2D)), bitmap.ptr(), imageInterpolation(sampling), 0)
	dc.call(rtSetAntialiasMode, aa)
	c.p.setTransform(c.world)
	return true
}

func nativeAtlasSprite(sprite driver.AtlasSprite, canvas matrix, kx, ky, dpiScale float32, width, height int) (atlasBatchSprite, bool, bool) {
	source, dest := atlasRects(sprite, kx, ky)
	if !(source.left >= 0 && source.top >= 0 && source.right <= float32(width) && source.bottom <= float32(height) &&
		source.left < source.right && source.top < source.bottom && integralAtlasRect(source, 1)) {
		return atlasBatchSprite{}, false, false
	}
	transform := atlasMatrix(sprite.Transform).then(canvas)
	if transform.b != 0 || transform.c != 0 || transform.a == 0 || transform.d == 0 {
		return atlasBatchSprite{}, false, false
	}
	m := transform.d2d()
	x0, x1 := m.dx, m.dx+m.m11*dest.right
	if x0 > x1 {
		x0, x1 = x1, x0
	}
	y0, y1 := m.dy, m.dy+m.m22*dest.bottom
	if y0 > y1 {
		y0, y1 = y1, y0
	}
	bounds := rectF{x0, y0, x1, y1}
	if !integralAtlasRect(bounds, dpiScale) || bounds.left >= bounds.right || bounds.top >= bounds.bottom ||
		(bounds.right-bounds.left)*dpiScale > source.right-source.left || (bounds.bottom-bounds.top)*dpiScale > source.bottom-source.top {
		// The batch rasterizer is aliased. Upscaling a crop can also
		// sample neighboring atlas entries differently from DrawBitmap.
		return atlasBatchSprite{}, false, false
	}
	srcRect := atlasRectU{uint32(source.left), uint32(source.top), uint32(source.right), uint32(source.bottom)}
	if m.m11 < 0 || m.m22 < 0 {
		return atlasBatchSprite{dest: dest, source: srcRect, xform: m}, true, true
	}
	return atlasBatchSprite{dest: bounds, source: srcRect, xform: identity.d2d()}, false, true
}

func integralAtlasRect(r rectF, scale float32) bool {
	return atlasPixel(r.left*scale) && atlasPixel(r.top*scale) && atlasPixel(r.right*scale) && atlasPixel(r.bottom*scale)
}

func atlasPixel(v float32) bool {
	f := float64(v)
	return !math.IsInf(f, 0) && f == math.Trunc(f)
}

// atlasListTransform permits replaying a command list containing aliased
// sprites only when the view preserves the recording's device pixel grid.
func atlasListTransform(m matrix, scale float32) bool {
	native := m.d2d()
	return native.m11 == 1 && native.m12 == 0 && native.m21 == 0 && native.m22 == 1 &&
		atlasPixel(native.dx*scale) && atlasPixel(native.dy*scale)
}
