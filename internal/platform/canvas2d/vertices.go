//go:build js && wasm

package canvas2d

import (
	"image"
	"math"
	"syscall/js"

	"github.com/nsgo-dev/nsgo/internal/driver"
	"github.com/nsgo-dev/nsgo/internal/platform/canvasmesh"
)

func (p *Player) vertices(op *driver.DrawOp) {
	imgSrc := p.Drawing.Image(op)
	if imgSrc == nil {
		return
	}
	if draw, ok := p.Drawing.ImageRect(op); ok {
		p.image(&draw)
		return
	}
	m, ok := transformOf(p.Ctx)
	view := canvasmesh.Everywhere()
	if ok {
		view = p.view()
	} else {
		// A scale alone, as nothing tells where the pixels land.
		m = [6]float64{p.Ratio, 0, 0, p.Ratio, math.NaN(), math.NaN()}
	}
	// A pixel more, for the edges the browser smooths.
	shown := canvasmesh.Map(m, canvasmesh.Rect{X0: float64(op.X), Y0: float64(op.Y), X1: float64(op.X) + float64(op.W), Y1: float64(op.Y) + float64(op.H)}).Grow(1).Intersect(view)
	if ok && shown.Empty() && !p.clearsAround() {
		return
	}
	if p.quads(op, *imgSrc, m, ok, shown) || p.MeshCanvas == nil || p.Texture == nil {
		return
	}
	tex := p.Texture(*imgSrc)
	if len(tex.Pix) == 0 {
		return
	}
	// Without rotation or skew, the raster's pixels are the canvas's, so compositing it copies them rather than resampling them.
	dst, aligned := canvasmesh.Visible(p.Drawing, op, tex, m, view)
	if dst.Width == 0 {
		if !p.clearsAround() {
			return
		}
		// One pixel of the raster, which does not show, clears as much as all of it.
		if dst = canvasmesh.Bounds(p.Drawing, op, tex, p.Ratio); dst.Width == 0 {
			return
		}
		dst.Width, dst.Height = 1, 1
	}
	c := p.MeshCanvas()
	r := rasterFor(c, dst.Width, dst.Height, aligned)
	if r == nil {
		return
	}
	dst.Pix, dst.Stride = r.pix, r.width*4
	canvasmesh.Draw(dst, p.Drawing, op, tex)
	r.put(dst.Width, dst.Height)
	p.Ctx.Set("imageSmoothingEnabled", !aligned && op.Sampling() != driver.ImageSamplingNearest)
	x, y := dst.X+float64(dst.Left)/dst.ScaleX, dst.Y+float64(dst.Top)/dst.ScaleY
	w, h := float64(dst.Width)/dst.ScaleX, float64(dst.Height)/dst.ScaleY
	if aligned {
		p.Ctx.Call("drawImage", c, 0, 0, dst.Width, dst.Height, x, y, w, h)
		return
	}
	p.Ctx.Call("drawImage", c, x, y, w, h)
}

// raster is the pixels meshes are drawn into on their way to a mesh canvas, kept between draws so that an animation allocates none each frame: an ImageData of width by height pixels, and Go's copy of them.
type raster struct {
	width, height   int
	pix             []byte
	ctx, data, view js.Value
}

// kept is the raster of the last mesh. The pixels it holds are the size of the last mesh's, so one large mesh does not keep its memory once smaller ones follow.
var kept raster

// rasterStep is what a raster's sides are rounded up to, so a mesh whose bounds change a little each frame, as particles' do, keeps its raster.
const rasterStep = 64

// rasterFor returns cleared pixels for a mesh of w by h and sizes canvas for them: exactly, or to the raster's size when loose, for a draw that takes only its part of the canvas. It is nil for a context without ImageData, as some mini program runtimes' are.
func rasterFor(canvas js.Value, w, h int, loose bool) *raster {
	width, height := (w+rasterStep-1)&^(rasterStep-1), (h+rasterStep-1)&^(rasterStep-1)
	cw, ch := w, h
	if loose {
		cw, ch = width, height
	}
	if canvas.Get("width").Int() != cw || canvas.Get("height").Int() != ch {
		canvas.Set("width", cw)
		canvas.Set("height", ch)
	}
	ctx := Context2D(canvas, driver.ImageColorSpaceSRGB)
	if !drawsPixels(ctx) {
		return nil
	}
	if kept.width != width || kept.height != height || !kept.ctx.Equal(ctx) {
		data := createImageDataInSpace(ctx, width, height, driver.ImageColorSpaceSRGB)
		pix := kept.pix
		if n := width * height * 4; cap(pix) >= n && cap(pix) <= 4*n {
			pix = pix[:n]
		} else {
			pix = make([]byte, n)
		}
		kept = raster{width: width, height: height, pix: pix, ctx: ctx, data: data, view: pixelBytes(data.Get("data"))}
	}
	clear(kept.pix[:h*width*4])
	return &kept
}

// put writes the raster's first w by h pixels, premultiplied, to its canvas.
func (r *raster) put(w, h int) {
	pix := r.pix[:h*r.width*4]
	for y := range h {
		row := pix[y*r.width*4:][:w*4]
		straighten(row, row)
	}
	js.CopyBytesToJS(r.view, pix)
	r.ctx.Call("putImageData", r.data, 0, 0, 0, 0, w, h)
}

// ReadTexture snapshots a native image's premultiplied pixels. Canvas
// security rules may prevent reading an image loaded from another origin.
func ReadTexture(canvas, img js.Value, density float64) (tex canvasmesh.Texture) {
	defer func() {
		if recover() != nil {
			tex = canvasmesh.Texture{}
		}
	}()
	w, h := img.Get("width").Int(), img.Get("height").Int()
	if n := img.Get("naturalWidth"); n.Type() == js.TypeNumber {
		w, h = n.Int(), img.Get("naturalHeight").Int()
	}
	if w <= 0 || h <= 0 || density <= 0 {
		return tex
	}
	canvas.Set("width", w)
	canvas.Set("height", h)
	ctx := canvas.Call("getContext", "2d")
	ctx.Call("drawImage", img, 0, 0, w, h)
	raw := pixelBytes(ctx.Call("getImageData", 0, 0, w, h).Get("data"))
	data := make([]byte, w*h*4)
	js.CopyBytesToGo(data, raw)
	for i := 0; i < len(data); i += 4 {
		a := uint32(data[i+3])
		if a == 255 {
			continue
		}
		if a == 0 {
			data[i], data[i+1], data[i+2] = 0, 0, 0
			continue
		}
		data[i+0] = byte((uint32(data[i+0])*a + 127) / 255)
		data[i+1] = byte((uint32(data[i+1])*a + 127) / 255)
		data[i+2] = byte((uint32(data[i+2])*a + 127) / 255)
	}
	return canvasmesh.Texture{Pix: data, Width: w, Height: h, Stride: w * 4,
		Points: driver.Size{Width: driver.Points(float64(w) / density), Height: driver.Points(float64(h) / density)}}
}

// WritePixels replaces canvas with pix, converting premultiplied RGBA to
// the straight alpha of ImageData. It reports false for a context
// without ImageData, as some mini program runtimes' are.
func WritePixels(canvas js.Value, pix *image.RGBA) bool {
	return WritePixelsInSpace(canvas, pix, driver.ImageColorSpaceSRGB)
}

// WritePixelsInSpace replaces canvas with pix in color space cs.
func WritePixelsInSpace(canvas js.Value, pix *image.RGBA, cs driver.ImageColorSpace) bool {
	w, h := pix.Rect.Dx(), pix.Rect.Dy()
	canvas.Set("width", w)
	canvas.Set("height", h)
	ctx := Context2D(canvas, cs)
	if w == 0 || h == 0 || !drawsPixels(ctx) {
		return false
	}
	straight := make([]byte, w*h*4)
	straighten(straight, pix.Pix)
	data := createImageDataInSpace(ctx, w, h, cs)
	js.CopyBytesToJS(pixelBytes(data.Get("data")), straight)
	ctx.Call("putImageData", data, 0, 0)
	return true
}

// drawsPixels reports whether ctx has ImageData, which some mini program runtimes' contexts lack.
func drawsPixels(ctx js.Value) bool {
	return ctx.Truthy() && ctx.Get("createImageData").Type() == js.TypeFunction && ctx.Get("putImageData").Type() == js.TypeFunction
}

// straighten writes the premultiplied RGBA pixels of src to dst, which may be src, with straight alpha.
func straighten(dst, src []byte) {
	n := min(len(dst), len(src)) &^ 3
	dst, src = dst[:n], src[:n]
	for i := 0; i < n; i += 4 {
		a := uint32(src[i+3])
		dst[i+3] = byte(a)
		if a == 0 {
			dst[i], dst[i+1], dst[i+2] = 0, 0, 0
			continue
		}
		if a == 255 {
			dst[i], dst[i+1], dst[i+2] = src[i], src[i+1], src[i+2]
			continue
		}
		dst[i+0] = byte(min(uint32(src[i+0])*255/a, 255))
		dst[i+1] = byte(min(uint32(src[i+1])*255/a, 255))
		dst[i+2] = byte(min(uint32(src[i+2])*255/a, 255))
	}
}

// Context2D requests a 2D rendering context for canvas in color space cs,
// falling back to the default sRGB context when cs is unsupported.
func Context2D(canvas js.Value, cs driver.ImageColorSpace) js.Value {
	if cs == driver.ImageColorSpaceDisplayP3 {
		if ctx := tryContext2D(canvas, map[string]any{"colorSpace": "display-p3"}); ctx.Truthy() {
			return ctx
		}
	}
	return canvas.Call("getContext", "2d")
}

func tryContext2D(canvas js.Value, opts map[string]any) (ctx js.Value) {
	defer func() {
		if recover() != nil {
			ctx = js.Undefined()
		}
	}()
	return canvas.Call("getContext", "2d", opts)
}

func createImageDataInSpace(ctx js.Value, w, h int, cs driver.ImageColorSpace) (data js.Value) {
	if cs == driver.ImageColorSpaceDisplayP3 {
		func() {
			defer func() { _ = recover() }()
			data = ctx.Call("createImageData", w, h, map[string]any{"colorSpace": "display-p3"})
		}()
		if data.Truthy() {
			return data
		}
	}
	return ctx.Call("createImageData", w, h)
}

// pixelBytes returns a Uint8Array of this realm over the same memory as data, an ImageData's data. syscall/js copies only to and from this realm's Uint8Array or Uint8ClampedArray, and WeChat DevTools' mini game simulator makes its ImageData in another realm, where that check fails and the copy panics. The view shares data's buffer, so bytes copied into it reach the ImageData.
func pixelBytes(data js.Value) js.Value {
	return js.Global().Get("Uint8Array").New(data.Get("buffer"), data.Get("byteOffset"), data.Get("byteLength"))
}
