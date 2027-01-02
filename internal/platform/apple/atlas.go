//go:build darwin

package apple

import (
	"math"
	"sync/atomic"

	"github.com/nsgo-dev/nsgo/internal/driver"
)

const (
	maxCropsPerImage = 1024
	maxCropPixels    = 8 << 20
)

// cropPixels counts the pixels of the crops cached, by the main thread's canvas images and by RenderDrawing's, which run on goroutines of their own.
var cropPixels atomic.Int64

// untinted is the tint that leaves an image as it is.
const untinted = driver.Color(0xffffffff)

// cropKey names a cached crop: a part of the image, in its pixels, cut from the image itself or from its copy in a tint.
type cropKey struct {
	rect CGRect
	tint driver.Color
}

func (im *loadedImage) release() {
	for _, crop := range im.crops {
		Release(crop)
	}
	cropPixels.Add(-int64(im.cropPixels))
	im.cropPixels, im.crops = 0, nil
	im.meshPixels = nil
	Release(im.image)
	im.image = 0
	for _, t := range im.tints {
		Release(t.image)
	}
	im.tints = nil
	if im.metal != 0 {
		im.metal.Send(selRelease)
		im.metal = 0
	}
}

// pointsAs is the size in points of src, an image of im's pixels. Sources of other Sizes share a canvas's image.
func (im *loadedImage) pointsAs(src driver.ImageSource) driver.Size {
	if driver.ValidImageSize(src.Size) {
		return src.Size
	}
	return im.points
}

// pixelScales returns the pixels a point of src, an image of im's pixels, has across and down.
func (im *loadedImage) pixelScales(src driver.ImageSource) (kx, ky float64) {
	return src.PixelScales(im.width, im.height, im.width/max(float64(im.points.Width), 1e-9))
}

// pixelRect is b, in an image's points, in its pixels, kx and ky of them a point.
func pixelRect(b driver.Bounds, kx, ky float64) CGRect {
	return Rect(float64(b.Origin.X)*kx, float64(b.Origin.Y)*ky, float64(b.Size.Width)*kx, float64(b.Size.Height)*ky)
}

// cropArea counts the pixels a crop of r holds.
func cropArea(r CGRect) int {
	return int((math.Ceil(r.Origin.X+r.Size.Width) - math.Floor(r.Origin.X)) * (math.Ceil(r.Origin.Y+r.Size.Height) - math.Floor(r.Origin.Y)))
}

// crop returns a retained tile of the part r of the image, in its pixels, in tint, untinted for the image itself, or 0, with temporary true when the caller owns it. The cache shares the lifetime of its decoded source image, and a tint's crops that of the tint (#2814).
func (im *loadedImage) crop(r CGRect, tint driver.Color) (tile uintptr, temporary bool) {
	src := im.image
	if tint != untinted {
		// Looked up at every draw, so the tints of cached crops stay the most recently drawn.
		if src = im.tinted(tint); src == 0 {
			return 0, false
		}
	}
	key := cropKey{r, tint}
	if tile = im.crops[key]; tile != 0 {
		return tile, false
	}
	area := cropArea(r)
	tile = cgImageCreateWithImageInRect(src, r)
	if tile == 0 || len(im.crops) >= maxCropsPerImage || int64(area) > maxCropPixels-cropPixels.Load() {
		return tile, true
	}
	if im.crops == nil {
		im.crops = map[cropKey]uintptr{}
	}
	im.crops[key] = tile
	im.cropPixels += area
	cropPixels.Add(int64(area))
	return tile, false
}

// dropCrops releases the crops cut from the image in tint, as the tint they hold goes.
func (im *loadedImage) dropCrops(tint driver.Color) {
	for key, crop := range im.crops {
		if key.tint != tint {
			continue
		}
		area := cropArea(key.rect)
		Release(crop)
		delete(im.crops, key)
		im.cropPixels -= area
		cropPixels.Add(-int64(area))
	}
}

func (p *player) atlas(op *driver.DrawOp) {
	imgSrc := p.drawing.Image(op)
	sprites := p.atlasSprites(op)
	if imgSrc == nil || len(sprites) == 0 {
		return
	}
	effSrc := *imgSrc
	effSrc.ColorSpace = p.drawing.ImageColorSpace(op)
	if effSrc.Offscreen != nil {
		p.composed(func() { p.atlasImages(op, sprites) })
		return
	}
	var im *loadedImage
	if p.host.image != nil {
		im = p.host.image(effSrc, p.host.Ratio)
		if !im.ready() {
			return
		}
	} else {
		im = canvasImage(effSrc, p.host)
		if !im.ready() {
			p.waited = p.waited || im == nil || !im.failed
			return
		}
	}
	if im.image == 0 && im.metal != 0 {
		p.drawCompressedMetal(op, effSrc, im)
		return
	}
	if p.atlasFast(op, &effSrc, sprites, im) {
		return
	}
	p.composed(func() { p.atlasCG(op, effSrc, sprites, im) })
}

// composed runs draw, which draws an atlas sprite by sprite. Under an operator that clears around what is drawn, the sprites draw over each other in a transparency layer, which meets the canvas once. Under a shadow each sprite meets the canvas by itself.
func (p *player) composed(draw func()) {
	st := p.st()
	composite := st.composite
	if !composite.Unbounded() || st.shadow {
		draw()
		return
	}
	cgContextSaveGState(p.ctx)
	cgContextSetAlpha(p.ctx, 1)
	p.beginUnbounded()
	cgContextSaveGState(p.ctx)
	cgContextSetBlendMode(p.ctx, 0)
	cgContextSetAlpha(p.ctx, st.alpha)
	st.composite = driver.CompositeSourceOver
	draw()
	st.composite = composite
	cgContextRestoreGState(p.ctx)
	p.draw(true, func() { cgContextEndTransparency(p.ctx) })
	cgContextRestoreGState(p.ctx)
}

// atlasColorParts splits a sprite's Color into an opaque RGB tint (untinted
// when white or zero) and an opacity factor in [0, 1].
func atlasColorParts(c driver.Color) (rgbTint driver.Color, alpha float64) {
	if c == 0 {
		return untinted, 1
	}
	a := c & 0xff
	if a == 0 {
		return untinted, 0
	}
	return c | 0xff, float64(a) / 255
}

func (p *player) atlasCG(op *driver.DrawOp, src driver.ImageSource, sprites driver.AtlasSprites, im *loadedImage) {
	st := p.st()
	kx, ky := im.pixelScales(src)
	flat := !st.shadow && !st.composite.Unbounded()
	for _, sprite := range sprites {
		t := sprite.Transform
		flat = flat && t.B == 0 && t.C == 0 && t.A > 0 && t.D > 0
	}
	ctx := p.ctx
	if flat {
		// Flip the coordinate system once. Axis-aligned sprites can all be
		// drawn in it without changing the transform between them.
		cgContextSaveGState(ctx)
		cgContextScaleCTM(ctx, 1, -1)
		setImageSampling(ctx, op.Sampling())
		alpha := st.alpha
		p.draw(p.shares(paintShaded), func() {
			for _, sprite := range sprites {
				rgbTint, spriteAlpha := atlasColorParts(sprite.Color)
				if spriteAlpha == 0 {
					continue
				}
				tile, temporary := im.crop(pixelRect(sprite.Rect, kx, ky), rgbTint)
				if tile == 0 {
					continue
				}
				if next := st.alpha * spriteAlpha; next != alpha {
					alpha = next
					cgContextSetAlpha(ctx, alpha)
				}
				t := sprite.Transform
				w, h := float64(sprite.Rect.Size.Width)*float64(t.A), float64(sprite.Rect.Size.Height)*float64(t.D)
				cgContextDrawImage(ctx, Rect(float64(t.TX), -float64(t.TY)-h, w, h), tile)
				if temporary {
					Release(tile)
				}
			}
		})
		cgContextRestoreGState(ctx)
		return
	}
	for _, sprite := range sprites {
		rgbTint, spriteAlpha := atlasColorParts(sprite.Color)
		if spriteAlpha == 0 {
			continue
		}
		tile, temporary := im.crop(pixelRect(sprite.Rect, kx, ky), rgbTint)
		if tile == 0 {
			continue
		}
		w, h := float64(sprite.Rect.Size.Width), float64(sprite.Rect.Size.Height)
		t := sprite.Transform
		ta, tb, tc, td := float64(t.A), float64(t.B), float64(t.C), float64(t.D)
		cgContextSaveGState(ctx)
		cgContextSetAlpha(ctx, st.alpha*spriteAlpha)
		p.layered(false, paintShaded, false, func() {
			setImageSampling(ctx, op.Sampling())
			// Local sprite transform followed by the image's vertical flip.
			cgContextConcatCTM(ctx, affine{A: ta, B: tb, C: -tc, D: -td, X: float64(t.TX) + tc*h, Y: float64(t.TY) + td*h})
			cgContextDrawImage(ctx, Rect(0, 0, w, h), tile)
		})
		cgContextRestoreGState(ctx)
		if temporary {
			Release(tile)
		}
	}
}

// atlasImages draws each sprite as the DrawImageFrom it stands for, for sources the crop cache does not cover: offscreen drawings.
func (p *player) atlasImages(op *driver.DrawOp, sprites driver.AtlasSprites) {
	ctx, alpha := p.ctx, p.st().alpha
	for _, sprite := range sprites {
		rgbTint, spriteAlpha := atlasColorParts(sprite.Color)
		if spriteAlpha == 0 {
			continue
		}
		t, b := sprite.Transform, sprite.Rect
		cgContextSaveGState(ctx)
		cgContextConcatCTM(ctx, affine{A: float64(t.A), B: float64(t.B), C: float64(t.C), D: float64(t.D), X: float64(t.TX), Y: float64(t.TY)})
		cgContextSetAlpha(ctx, alpha*spriteAlpha)
		w, h := float32(b.Size.Width), float32(b.Size.Height)
		imgOp := p.drawing.AtlasSpriteImageOp(op, float32(b.Origin.X), float32(b.Origin.Y), w, h, 0, 0, w, h, rgbTint != untinted, rgbTint)
		p.image(&imgOp)
		cgContextRestoreGState(ctx)
	}
}
