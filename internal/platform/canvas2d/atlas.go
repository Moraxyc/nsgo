//go:build js && wasm

package canvas2d

import (
	"encoding/binary"
	"math"
	"sync"
	"syscall/js"

	"github.com/nsgo-dev/nsgo/internal/driver"
	"github.com/nsgo-dev/nsgo/internal/platform/wasmhost"
)

var (
	atlasOnce sync.Once
	atlasFn   js.Value
)

// atlasPlayer finds the loader's batch helper on first use. Without a loader, the same drawing operations go through syscall/js. It stays a function, not a sync.OnceValue variable, whose initializer would link it into every web, mini program and mini game binary, atlases drawn or not (#4212).
func atlasPlayer() js.Value {
	atlasOnce.Do(func() { atlasFn = wasmhost.Field("drawAtlas") })
	return atlasFn
}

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

func (p *Player) atlasSprites(op *driver.DrawOp) driver.AtlasSprites {
	if p.atlasSlice != nil {
		return p.atlasSlice
	}
	return p.Drawing.AtlasSprites(op)
}

func (p *Player) atlas(op *driver.DrawOp) {
	imgSrc := p.Drawing.Image(op)
	sprites := p.atlasSprites(op)
	if imgSrc == nil || len(sprites) == 0 {
		return
	}
	if sheet, ok := p.sheetOf(op, *imgSrc, sprites); ok && !p.atlasAsOne(op, sheet, sprites) {
		p.sprites(p.Ctx, op, sheet, sprites)
	}
}

// sheet is a loaded image that sprites show parts of.
type sheet struct {
	src driver.ImageSource
	img js.Value
	// kx and ky are the image's pixels a point, across and down.
	kx, ky float64
	// w and h are the image's pixels, read only for sprites that tint it.
	w, h int
}

// sheetOf returns the image op's sprites draw, and false while it loads or when it has no pixels to tint.
func (p *Player) sheetOf(op *driver.DrawOp, src driver.ImageSource, sprites []driver.AtlasSprite) (sheet, bool) {
	hasTint := false
	for _, sprite := range sprites {
		if rgb, a := atlasColorParts(sprite.Color); a != 0 && rgb != 0xffffffff {
			hasTint = true
			break
		}
	}
	src.ColorSpace = p.Drawing.ImageColorSpace(op)
	img, density, ok := p.Image(src, hasTint)
	if !ok {
		p.blank()
		return sheet{}, false
	}
	s := sheet{src: src, img: img, kx: density, ky: density}
	if driver.ValidImageSize(src.Size) {
		w, h := imagePixels(img)
		s.kx, s.ky = src.PixelScales(float64(w), float64(h), density)
	}
	if hasTint {
		if s.w, s.h = imagePixels(img); s.w <= 0 || s.h <= 0 {
			return sheet{}, false
		}
	}
	return s, true
}

// imagePixels returns the size of img, a page's image, which has a natural size, or a canvas or a mini program's image, which has only its own.
func imagePixels(img js.Value) (w, h int) {
	if n := img.Get("naturalWidth"); n.Type() == js.TypeNumber {
		return n.Int(), img.Get("naturalHeight").Int()
	}
	return int(img.Get("width").Float()), int(img.Get("height").Float())
}

// sprites draws sprites, parts of sh, into ctx through its transform, one image each in the order given.
func (p *Player) sprites(ctx js.Value, op *driver.DrawOp, sh sheet, sprites []driver.AtlasSprite) {
	img := sh.img
	var tintIdx map[driver.Color]uint32
	var tintedImgs []js.Value
	resolveTint := func(rgb driver.Color) (uint32, bool) {
		if rgb == 0xffffffff {
			return 0, true
		}
		if idx, found := tintIdx[rgb]; found {
			return idx, idx != ^uint32(0)
		}
		if tintIdx == nil {
			tintIdx = map[driver.Color]uint32{}
		}
		tinted := p.tintedImage(p.tintsOf(sh.src), img, sh.w, sh.h, rgb, sh.src.ColorSpace)
		if !tinted.Truthy() {
			tintIdx[rgb] = ^uint32(0)
			return 0, false
		}
		tintedImgs = append(tintedImgs, tinted)
		idx := uint32(len(tintedImgs))
		tintIdx[rgb] = idx
		return idx, true
	}

	ctx.Set("imageSmoothingEnabled", op.Sampling() != driver.ImageSamplingNearest)
	if draw := atlasPlayer(); draw.Type() == js.TypeFunction {
		data := make([]byte, 0, len(sprites)*48)
		for _, sprite := range sprites {
			rgb, spriteAlpha := atlasColorParts(sprite.Color)
			if spriteAlpha == 0 {
				continue
			}
			idx, ok := resolveTint(rgb)
			if !ok {
				continue
			}
			b, t := sprite.Rect, sprite.Transform
			off := len(data)
			data = data[:off+48]
			slot := data[off : off+48]
			binary.LittleEndian.PutUint32(slot[0:4], math.Float32bits(float32(b.Origin.X)))
			binary.LittleEndian.PutUint32(slot[4:8], math.Float32bits(float32(b.Origin.Y)))
			binary.LittleEndian.PutUint32(slot[8:12], math.Float32bits(float32(b.Size.Width)))
			binary.LittleEndian.PutUint32(slot[12:16], math.Float32bits(float32(b.Size.Height)))
			binary.LittleEndian.PutUint32(slot[16:20], math.Float32bits(t.A))
			binary.LittleEndian.PutUint32(slot[20:24], math.Float32bits(t.B))
			binary.LittleEndian.PutUint32(slot[24:28], math.Float32bits(t.C))
			binary.LittleEndian.PutUint32(slot[28:32], math.Float32bits(t.D))
			binary.LittleEndian.PutUint32(slot[32:36], math.Float32bits(t.TX))
			binary.LittleEndian.PutUint32(slot[36:40], math.Float32bits(t.TY))
			binary.LittleEndian.PutUint32(slot[40:44], math.Float32bits(spriteAlpha))
			binary.LittleEndian.PutUint32(slot[44:48], idx)
		}
		if len(data) == 0 {
			return
		}
		packet := js.Global().Get("Uint8Array").New(len(data))
		js.CopyBytesToJS(packet, data)
		tintsJS := js.Undefined()
		if len(tintedImgs) > 0 {
			tintsJS = js.Global().Get("Array").New(len(tintedImgs))
			for i, v := range tintedImgs {
				tintsJS.SetIndex(i, v)
			}
		}
		draw.Invoke(ctx, img, packet, sh.kx, tintsJS, sh.ky)
		return
	}
	alpha := ctx.Get("globalAlpha").Float()
	for _, sprite := range sprites {
		rgb, spriteAlpha := atlasColorParts(sprite.Color)
		if spriteAlpha == 0 {
			continue
		}
		idx, ok := resolveTint(rgb)
		if !ok {
			continue
		}
		src := img
		if idx > 0 {
			src = tintedImgs[idx-1]
		}
		b, t := sprite.Rect, sprite.Transform
		w, h := float64(b.Size.Width), float64(b.Size.Height)
		x, y := float64(b.Origin.X)*sh.kx, float64(b.Origin.Y)*sh.ky
		ctx.Set("globalAlpha", alpha*float64(spriteAlpha))
		if t.B == 0 && t.C == 0 && t.A > 0 && t.D > 0 {
			ctx.Call("drawImage", src, x, y, w*sh.kx, h*sh.ky, t.TX, t.TY, w*float64(t.A), h*float64(t.D))
			continue
		}
		ctx.Call("save")
		ctx.Call("transform", t.A, t.B, t.C, t.D, t.TX, t.TY)
		ctx.Call("drawImage", src, x, y, w*sh.kx, h*sh.ky, 0, 0, w, h)
		ctx.Call("restore")
	}
	ctx.Set("globalAlpha", alpha)
}
