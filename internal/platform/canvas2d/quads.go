//go:build js && wasm

package canvas2d

import (
	"math"
	"syscall/js"

	"github.com/nsgo-dev/nsgo/internal/driver"
	"github.com/nsgo-dev/nsgo/internal/platform/canvasmesh"
)

// maxLayerPixels bounds the layer quads are gathered on, 64 MiB, which no canvas a mesh fills passes on a common screen.
const maxLayerPixels = 1 << 24

// tintCost is what making a tinted copy costs beside its pixels, a canvas and a trip to its pixels and back, in pixels a raster draws in the time.
const tintCost = 8 << 10

// layer is the canvas quads are gathered on when what they draw is composited as one image, kept between draws as the raster is. Only canvases made by one page share it, as they do the tints.
var layer js.Value

// quadScratch keeps the sprites of the last mesh between draws.
var quadScratch []driver.AtlasSprite

// quads draws op, a mesh of image src whose bounds show in the canvas's pixels shown under transform m, as images, one for each quad, and reports whether it did. It leaves to the raster what images would show another way: triangles that make no quad of one color, quads that share an edge, whose smoothed edges would let the background through, parts of the image past its edges, an image whose points are not its pixels', unsmoothed ones, whose browser may take the texel beside the raster's, and more new tints than the raster has pixels.
func (p *Player) quads(op *driver.DrawOp, src driver.ImageSource, m [6]float64, known bool, shown canvasmesh.Rect) bool {
	if p.Image == nil || p.NewCanvas == nil || known && shown.Empty() || op.Sampling() == driver.ImageSamplingNearest || driver.ValidImageSize(src.Size) && (src.Pixels == nil ||
		src.Size != driver.Size{Width: driver.Points(src.Pixels.Rect.Dx()), Height: driver.Points(src.Pixels.Rect.Dy())}) {
		return false
	}
	sprites, ok := p.Drawing.VertexQuads(op, quadScratch[:0])
	quadScratch = sprites[:0]
	if !ok || driver.SpritesAbut(sprites, 1/(128*scaleOf(m))) {
		return false
	}
	// The raster blends the quads with one another and then, as one image, with the canvas. Drawn one by one they come to the same only over what is there, unfaded and without a shadow.
	gather := len(sprites) > 1 && !p.drawsOver()
	if gather && (!known || !(shown.X1-shown.X0 <= 1<<15 && shown.Y1-shown.Y0 <= 1<<15 && (shown.X1-shown.X0)*(shown.Y1-shown.Y0) <= maxLayerPixels)) {
		return false
	}
	sh, ok := p.sheetOf(op, src, sprites)
	if !ok {
		// The image loads, and a paint follows once it has, or it has no pixels to tint: the raster finds out as much.
		return false
	}
	pixels := (shown.X1 - shown.X0) * (shown.Y1 - shown.Y0)
	if !known {
		pixels = float64(op.W) * float64(op.H) * p.Ratio * p.Ratio
	}
	w, h := imagePixels(sh.img)
	if w <= 0 || h <= 0 || !p.fits(sh, sprites, float64(w)/sh.kx, float64(h)/sh.ky, pixels) {
		return false
	}
	if !gather {
		p.sprites(p.Ctx, op, sh, sprites)
		return true
	}
	return p.gathered(op, sh, sprites, m, shown, 1)
}

// gathered draws sprites, parts of sh, over each other under alpha on a canvas of its own and draws that as one image where shown, the canvas's pixels under transform m, says, reporting whether it could.
func (p *Player) gathered(op *driver.DrawOp, sh sheet, sprites []driver.AtlasSprite, m [6]float64, shown canvasmesh.Rect, alpha float64) bool {
	x, y := math.Floor(shown.X0), math.Floor(shown.Y0)
	lw, lh := int(math.Ceil(shown.X1)-x), int(math.Ceil(shown.Y1)-y)
	ctx := p.layer(lw, lh)
	if !ctx.Truthy() {
		return false
	}
	ctx.Call("setTransform", m[0], m[1], m[2], m[3], m[4]-x, m[5]-y)
	ctx.Set("globalAlpha", alpha)
	p.sprites(ctx, op, sh, sprites)
	ctx.Set("globalAlpha", 1)
	p.Ctx.Call("save")
	p.Ctx.Call("setTransform", 1, 0, 0, 1, 0, 0)
	p.Ctx.Set("imageSmoothingEnabled", false)
	if alpha != 1 {
		p.Ctx.Set("globalAlpha", 1)
	}
	p.Ctx.Call("drawImage", layer, 0, 0, lw, lh, x, y, lw, lh)
	p.Ctx.Call("restore")
	return true
}

// atlasAsOne draws an atlas under an operator that clears around what is drawn, whose sprites draw over each other first and meet the canvas once, and reports whether it did. Under a shadow each sprite is drawn by itself, as it is where nothing tells which pixels show.
func (p *Player) atlasAsOne(op *driver.DrawOp, sh sheet, sprites []driver.AtlasSprite) bool {
	if len(sprites) < 2 || p.NewCanvas == nil || !p.clearsAround() || p.castsShadow() {
		return false
	}
	m, ok := transformOf(p.Ctx)
	if !ok {
		return false
	}
	bounds := canvasmesh.Rect{X0: math.Inf(1), Y0: math.Inf(1), X1: math.Inf(-1), Y1: math.Inf(-1)}
	for _, s := range sprites {
		t := s.Transform
		r := canvasmesh.Map([6]float64{float64(t.A), float64(t.B), float64(t.C), float64(t.D), float64(t.TX), float64(t.TY)},
			canvasmesh.Rect{X1: float64(s.Rect.Size.Width), Y1: float64(s.Rect.Size.Height)})
		bounds = canvasmesh.Rect{X0: min(bounds.X0, r.X0), Y0: min(bounds.Y0, r.Y0), X1: max(bounds.X1, r.X1), Y1: max(bounds.Y1, r.Y1)}
	}
	// A pixel more, for the edges the browser smooths.
	shown := canvasmesh.Map(m, bounds).Grow(1).Intersect(p.view())
	if shown.Empty() {
		// A pixel that shows nothing clears as much.
		return p.gathered(op, sh, nil, m, canvasmesh.Rect{X1: 1, Y1: 1}, 1)
	}
	if !(shown.X1-shown.X0 <= 1<<15 && shown.Y1-shown.Y0 <= 1<<15 && (shown.X1-shown.X0)*(shown.Y1-shown.Y0) <= maxLayerPixels) {
		return false
	}
	return p.gathered(op, sh, sprites, m, shown, p.Ctx.Get("globalAlpha").Float())
}

// castsShadow reports whether the context draws images with a shadow.
func (p *Player) castsShadow() bool {
	for _, name := range [3]string{"shadowOffsetX", "shadowOffsetY", "shadowBlur"} {
		if !p.Ctx.Get(name).Equal(js.ValueOf(0)) {
			return true
		}
	}
	return false
}

// scaleOf returns the canvas's pixels per point under m, along its longer axis.
func scaleOf(m [6]float64) float64 {
	return max(math.Hypot(m[0], m[1]), math.Hypot(m[2], m[3]))
}

// drawsOver reports whether the context draws images over the canvas as they are.
func (p *Player) drawsOver() bool {
	is := func(name string, want js.Value) bool { return p.Ctx.Get(name).Equal(want) }
	return is("globalCompositeOperation", js.ValueOf("source-over")) && is("globalAlpha", js.ValueOf(1)) && !p.castsShadow()
}

// fits reports whether every sprite lies in sh, w by h points, and the tints of sh they need are kept or cost less to make than a raster of pixels would.
func (p *Player) fits(sh sheet, sprites []driver.AtlasSprite, w, h, pixels float64) bool {
	const slack = 1. / 64
	cache := p.tintsOf(sh.src)
	var colors [maxTints]driver.Color
	n, made := 0, 0
	var last driver.Color
next:
	for _, s := range sprites {
		b := s.Rect
		if float64(b.Origin.X+b.Size.Width) > w+slack || float64(b.Origin.Y+b.Size.Height) > h+slack {
			return false
		}
		rgb, a := atlasColorParts(s.Color)
		if a == 0 || rgb == 0xffffffff || rgb == last {
			continue
		}
		last = rgb
		for _, c := range colors[:n] {
			if c == rgb {
				continue next
			}
		}
		if n == len(colors) {
			return false
		}
		colors[n] = rgb
		n++
		if !cache.get(sh.img, sh.w, sh.h, rgb, sh.src.ColorSpace).Truthy() {
			made++
		}
	}
	size := sh.w * sh.h
	return n*size <= maxTintPixels && float64(made*(size+tintCost)) <= pixels
}

// layer returns the context of the canvas quads are gathered on, its first w by h pixels clear.
func (p *Player) layer(w, h int) js.Value {
	width, height := (w+rasterStep-1)&^(rasterStep-1), (h+rasterStep-1)&^(rasterStep-1)
	if !layer.Truthy() {
		if layer = p.NewCanvas(width, height); !layer.Truthy() {
			return js.Undefined()
		}
	}
	ctx := Context2D(layer, driver.ImageColorSpaceSRGB)
	if !ctx.Truthy() {
		return ctx
	}
	if layer.Get("width").Int() != width || layer.Get("height").Int() != height {
		// Setting the size clears the canvas and resets its context.
		layer.Set("width", width)
		layer.Set("height", height)
		return ctx
	}
	ctx.Call("setTransform", 1, 0, 0, 1, 0, 0)
	ctx.Call("clearRect", 0, 0, width, height)
	return ctx
}
