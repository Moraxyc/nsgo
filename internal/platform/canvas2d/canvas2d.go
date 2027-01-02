//go:build js && wasm

// Package canvas2d plays NSGo's drawings into a canvas's 2D context over
// syscall/js: a browser's <canvas> on the web, and a WeChat mini
// program's offscreen canvas, which has the same context.
package canvas2d

import (
	"image"
	"math"
	"strings"
	"syscall/js"

	"github.com/nsgo-dev/nsgo/internal/driver"
	"github.com/nsgo-dev/nsgo/internal/platform/canvaslang"
	"github.com/nsgo-dev/nsgo/internal/platform/canvasmesh"
	"github.com/nsgo-dev/nsgo/internal/platform/webstyle"
)

var (
	lineCaps         = map[driver.LineCap]string{driver.CapButt: "butt", driver.CapRound: "round", driver.CapSquare: "square"}
	lineJoins        = map[driver.LineJoin]string{driver.JoinMiter: "miter", driver.JoinRound: "round", driver.JoinBevel: "bevel"}
	canvasImageOp    driver.Service[func(*Player, *driver.DrawOp)]
	canvasAtlasOp    driver.Service[func(*Player, *driver.DrawOp)]
	canvasVerticesOp driver.Service[func(*Player, *driver.DrawOp)]
)

// EnableImages links DrawImage and DrawAtlas canvas image playback.
func EnableImages() {
	canvasImageOp.Enable((*Player).image)
	canvasAtlasOp.Enable((*Player).atlas)
}

// EnableVertices links DrawVertices triangle-mesh rasterization (canvasmesh).
func EnableVertices() {
	canvasVerticesOp.Enable((*Player).vertices)
}

// Player plays a drawing into a 2D context, which draws as NSGo's: the
// context already does what the ops say, so most map one to one.
type Player struct {
	Ctx     js.Value
	Drawing *driver.Drawing
	// Ratio is the canvas's pixels per point, and Size its diagonal in
	// points, which repeating gradients cover.
	Ratio, Size float64
	// OriginX and OriginY shift the drawing space when the <canvas> holds only a visible sub-rectangle of a larger canvas.
	OriginX, OriginY float64
	// Font is the context's font shorthand of a font.
	Font func(driver.Font) string
	// Image returns the loaded image an op draws and its pixels per
	// point without a Size; false while it loads, when the op draws nothing.
	Image func(driver.ImageSource, bool) (img js.Value, density float64, ok bool)
	// NewCanvas creates a scratch canvas for tinting.
	NewCanvas func(width, height int) js.Value
	// Texture supplies a mesh's loaded pixels. MeshCanvas supplies a
	// scratch canvas for native 2D composition.
	Texture    func(driver.ImageSource) canvasmesh.Texture
	MeshCanvas func() js.Value
	// Shade draws an op that shades with a program, a DrawShader or an
	// image op under SetShader, reporting whether it did; nil, or a false
	// report, leaves a DrawShader out and draws an image op plain.
	Shade func(op *driver.DrawOp) bool
	// DitherGradient builds a dithered CanvasPattern for a translucent gradient
	// g under alpha over the canvas pixel rectangle r (with global canvas pixel
	// offset ox, oy for the pattern), given ctx and its transform m (user space
	// to canvas pixels). Returning a falsy value leaves the gradient to the
	// browser.
	DitherGradient func(ctx js.Value, g *driver.CanvasGradient, m [6]float64, alpha float64, r image.Rectangle, ox, oy int) js.Value
	// DitherShadow blurs mask (whose pixels cover canvas pixel rect area) by
	// sigma pixels, colors it with c, dithers it at canvas pixels offset by
	// (ox, oy), and draws the result over out onto ctx (at identity transform
	// with shadow disabled). Returning false leaves the shadow to the browser.
	DitherShadow func(ctx, mask js.Value, area, out image.Rectangle, sigma float64, c driver.Color, ox, oy int) bool
	// ReadShadowMask reports whether DitherShadow reads the mask back on the
	// CPU, so the mask requests a willReadFrequently 2D context.
	ReadShadowMask func() bool

	// st is the current graphics state and saved holds the Save stack.
	st    drawState
	saved []drawState
	// path records the current path's verbs and transforms when dithering is
	// enabled, so dithered shadows can replay the path into a mask canvas.
	path     []pathStep
	ctm      [6]float64
	ctmValid bool
	// atlasSlice overrides Drawing.AtlasSprites(op) while ditheredShadow plays
	// one sprite at a time.
	atlasSlice driver.AtlasSprites
	// reach follows the pixels the ops can reach, for meshes and dithering.
	reach reach
	// tints keeps the tinted copies of offscreen drawings for this play only (tintsOf).
	tints tintCache
	// lang is the language the text ops gave the context.
	lang canvaslang.Lang
}

type drawState struct {
	fill, stroke           *driver.CanvasGradient
	fillColor, strokeColor driver.Color
	width, miter           float64
	cap                    driver.LineCap
	join                   driver.LineJoin
	dash                   []float32
	dashOffset             float64
	alpha                  float64
	composite              driver.CompositeOp
	shadow                 driver.DrawOp
}

type pathStep struct {
	op  driver.DrawOp
	ctm [6]float64
}

func defaultDrawState() drawState {
	return drawState{
		fillColor:   driver.RGB(0),
		strokeColor: driver.RGB(0),
		width:       1,
		miter:       10,
		alpha:       1,
	}
}

// NewPlayer returns a player into ctx, whose canvas has ratio pixels per
// point and a diagonal of size points.
func NewPlayer(ctx js.Value, ratio, size float64) *Player {
	return &Player{Ctx: ctx, Ratio: ratio, Size: size, st: defaultDrawState(), reach: newReach()}
}

// Depth is how many saves the ops played so far left unrestored.
func (p *Player) Depth() int { return len(p.saved) }

func (p *Player) ditherEnabled() bool {
	return p.DitherGradient != nil || p.DitherShadow != nil
}

// Play plays op.
func (p *Player) Play(op *driver.DrawOp) {
	ctx := p.Ctx
	dither := p.ditherEnabled()
	if len(p.Drawing.Vertices) > 0 || dither {
		p.reach.play(ctx, op)
	}
	if op.Dither() && ditherShadowOp != nil && p.DitherShadow != nil && p.hasShadow() &&
		op.Kind.Paints() && op.Kind != driver.DrawClear && !p.clearsAround() &&
		ditherShadowOp(p, op) {
		return
	}
	p.playOp(op)
}

func (p *Player) playOp(op *driver.DrawOp) {
	ctx := p.Ctx
	f := func(x float32) float64 { return float64(x) }
	switch op.Kind {
	case driver.DrawSave:
		ctx.Call("save")
		p.saved = append(p.saved, p.st)
	case driver.DrawRestore:
		ctx.Call("restore")
		p.lang.Restored()
		p.ctmValid = false
		if n := len(p.saved); n > 0 {
			p.st = p.saved[n-1]
			p.saved = p.saved[:n-1]
		}
	case driver.DrawTranslate:
		p.ctmValid = false
		ctx.Call("translate", f(op.X), f(op.Y))
	case driver.DrawScale:
		p.ctmValid = false
		ctx.Call("scale", f(op.X), f(op.Y))
	case driver.DrawRotate:
		p.ctmValid = false
		ctx.Call("rotate", f(op.A()))
	case driver.DrawTransform:
		p.ctmValid = false
		ctx.Call("transform", f(op.X1), f(op.Y1), f(op.X2), f(op.Y2), f(op.X), f(op.Y))
	case driver.DrawSetTransform:
		p.ctmValid = false
		r := p.Ratio
		ctx.Call("setTransform", r*f(op.X1), r*f(op.Y1), r*f(op.X2), r*f(op.Y2), r*(f(op.X)-p.OriginX), r*(f(op.Y)-p.OriginY))
	case driver.DrawBeginPath:
		p.path = p.path[:0]
		ctx.Call("beginPath")
	case driver.DrawMoveTo, driver.DrawLineTo, driver.DrawQuadTo, driver.DrawCubicTo,
		driver.DrawArc, driver.DrawRect, driver.DrawRoundRect, driver.DrawEllipse, driver.DrawClosePath:
		if p.ditherEnabled() {
			p.recordPath(op)
		}
		playPathOp(ctx, op)
	case driver.DrawFill:
		p.paintOp(op, p.st.fill, func() { ctx.Call("fill", rule(op.EvenOdd())) }, false)
	case driver.DrawStroke:
		p.paintOp(op, p.st.stroke, func() { ctx.Call("stroke") }, true)
	case driver.DrawClip:
		ctx.Call("clip", rule(op.EvenOdd()))
	case driver.DrawFillColor:
		p.st.fill = nil
		p.st.fillColor = op.Color
		ctx.Set("fillStyle", webstyle.Color(op.Color))
	case driver.DrawStrokeColor:
		p.st.stroke = nil
		p.st.strokeColor = op.Color
		ctx.Set("strokeStyle", webstyle.Color(op.Color))
	case driver.DrawFillGradient:
		if gr := p.Drawing.OpGradient(op); gr != nil {
			if g := p.gradient(gr); g.Truthy() {
				p.st.fill = gr
				ctx.Set("fillStyle", g)
			}
		}
	case driver.DrawStrokeGradient:
		if gr := p.Drawing.OpGradient(op); gr != nil {
			if g := p.gradient(gr); g.Truthy() {
				p.st.stroke = gr
				ctx.Set("strokeStyle", g)
			}
		}
	case driver.DrawLineWidth:
		if w := f(op.W); w > 0 && !math.IsInf(w, 0) && !math.IsNaN(w) {
			p.st.width = w
		}
		ctx.Set("lineWidth", f(op.W))
	case driver.DrawLineCap:
		p.st.cap = op.Cap()
		ctx.Set("lineCap", lineCaps[op.Cap()])
	case driver.DrawLineJoin:
		p.st.join = op.Join()
		ctx.Set("lineJoin", lineJoins[op.Join()])
	case driver.DrawMiterLimit:
		if m := f(op.W); m > 0 && !math.IsInf(m, 0) && !math.IsNaN(m) {
			p.st.miter = m
		}
		ctx.Set("miterLimit", f(op.W))
	case driver.DrawLineDash:
		var dash []any
		if d := p.Drawing.OpDash(op); d != nil {
			p.st.dash = *d
			dash = make([]any, len(*d))
			for i, l := range *d {
				dash[i] = float64(l)
			}
		} else {
			p.st.dash = nil
		}
		ctx.Call("setLineDash", dash)
	case driver.DrawLineDashOffset:
		p.st.dashOffset = f(op.W)
		ctx.Set("lineDashOffset", f(op.W))
	case driver.DrawAlpha:
		if a := f(op.A()); a >= 0 && a <= 1 {
			p.st.alpha = a
		}
		ctx.Set("globalAlpha", f(op.A()))
	case driver.DrawComposite:
		p.st.composite = op.Composite()
		ctx.Set("globalCompositeOperation", op.Composite().Name())
	case driver.DrawShadow:
		p.st.shadow = *op
		// Shadows ignore the transform: their lengths are the canvas's
		// pixels.
		ctx.Set("shadowColor", webstyle.Color(op.Color))
		ctx.Set("shadowOffsetX", f(op.X)*p.Ratio)
		ctx.Set("shadowOffsetY", f(op.Y)*p.Ratio)
		ctx.Set("shadowBlur", f(op.R())*p.Ratio)
	case driver.DrawFillText:
		font := p.Drawing.OpFont(op)
		p.textFont(font)
		x, y := f(op.X+op.X1), f(op.Y+op.Y1)
		p.paintOp(op, p.st.fill, func() { drawText(ctx, "fillText", p.Drawing.OpText(op), font, op.TextRendering(), x, y) }, false)
	case driver.DrawStrokeText:
		font := p.Drawing.OpFont(op)
		p.textFont(font)
		x, y := f(op.X+op.X1), f(op.Y+op.Y1)
		p.paintOp(op, p.st.stroke, func() { drawText(ctx, "strokeText", p.Drawing.OpText(op), font, op.TextRendering(), x, y) }, true)
	case driver.DrawClear:
		ctx.Call("clearRect", f(op.X), f(op.Y), f(op.W), f(op.H))
	case driver.DrawImage:
		if !p.shaded(op) {
			if draw, ok := canvasImageOp.Get(); ok {
				draw(p, op)
			}
		}
	case driver.DrawVertices:
		if !p.shaded(op) {
			if draw, ok := canvasVerticesOp.Get(); ok {
				draw(p, op)
			}
		}
	case driver.DrawAtlas:
		if !p.shaded(op) {
			if draw, ok := canvasAtlasOp.Get(); ok {
				draw(p, op)
			}
		}
	case driver.DrawShader:
		p.shaded(op)
	}
}

// Done ends a play: the <canvas> its text gave a language takes the one it had again (canvaslang.Lang.Done).
func (p *Player) Done() { p.lang.Done(p.Ctx) }

// textFont gives the context fnt's language, then its font, which the text the op draws and measures takes.
func (p *Player) textFont(fnt driver.Font) {
	p.lang.Font(p.Ctx, p.Font(fnt), p.lang.Set(p.Ctx, fnt.Language))
}

// shaded runs op through its program with Shade, reporting whether it
// did: an image op it did not draws plain.
func (p *Player) shaded(op *driver.DrawOp) bool {
	return p.Shade != nil && driver.PaintShader(op.Shader) != nil && p.Shade(op)
}

func rule(evenOdd bool) string {
	if evenOdd {
		return "evenodd"
	}
	return "nonzero"
}

// paintOp runs draw with g, dithering a translucent gradient when requested,
// and applying g's own transform otherwise.
func (p *Player) paintOp(op *driver.DrawOp, g *driver.CanvasGradient, draw func(), stroke bool) {
	if g != nil && op.Dither() && ditherGradientOp != nil && p.DitherGradient != nil && ditherGradientOp(p, op, g, draw, stroke) {
		return
	}
	p.paint(g, draw, stroke)
}

// paint runs draw with the gradient's own transform added for it, as
// SVG's gradientTransform says; a stroke keeps its line width.
func (p *Player) paint(g *driver.CanvasGradient, draw func(), stroke bool) {
	if g == nil || g.Transform == ([6]float32{}) || !g.Radial && !g.Conic {
		draw()
		return
	}
	m := g.Matrix()
	ctx := p.Ctx
	ctx.Call("save")
	ctx.Call("transform", float64(m[0]), float64(m[1]), float64(m[2]), float64(m[3]), float64(m[4]), float64(m[5]))
	if stroke {
		// The width in the gradient's space that strokes as wide.
		if det := math.Sqrt(math.Abs(float64(m[0]*m[3] - m[1]*m[2]))); det > 0 {
			ctx.Set("lineWidth", p.st.width/det)
		}
	}
	draw()
	ctx.Call("restore")
}

// gradient returns the browser's gradient for g. A linear gradient's own
// transform is folded into its points; the others take it as they paint.
// Repeating linear gradients repeat their stops across the canvas.
func (p *Player) gradient(g *driver.CanvasGradient) js.Value {
	return p.gradientOn(p.Ctx, g)
}

func (p *Player) gradientOn(ctx js.Value, g *driver.CanvasGradient) js.Value {
	if g == nil || len(g.Stops) == 0 {
		return js.Null()
	}
	f := func(x float32) float64 { return float64(x) }
	stops := g.Stops
	var gr js.Value
	switch {
	case g.Conic:
		gr = ctx.Call("createConicGradient", f(g.Angle), f(g.X1), f(g.Y1))
	case g.Radial:
		gr = ctx.Call("createRadialGradient", f(g.X1), f(g.Y1), math.Max(f(g.R1), 0), f(g.X2), f(g.Y2),
			math.Max(f(g.R2), 0))
	default:
		x1, y1, x2, y2 := linearInUserSpace(g)
		if g.Spread != driver.SpreadPad {
			x1, y1, x2, y2, stops = p.repeat(g, x1, y1, x2, y2)
		}
		gr = ctx.Call("createLinearGradient", x1, y1, x2, y2)
	}
	for _, s := range stops {
		gr.Call("addColorStop", math.Min(math.Max(f(s.Offset), 0), 1), webstyle.Color(s.Color))
	}
	return gr
}

func playPathOp(ctx js.Value, op *driver.DrawOp) {
	f := func(x float32) float64 { return float64(x) }
	switch op.Kind {
	case driver.DrawMoveTo:
		ctx.Call("moveTo", f(op.X), f(op.Y))
	case driver.DrawLineTo:
		ctx.Call("lineTo", f(op.X), f(op.Y))
	case driver.DrawQuadTo:
		ctx.Call("quadraticCurveTo", f(op.X1), f(op.Y1), f(op.X), f(op.Y))
	case driver.DrawCubicTo:
		ctx.Call("bezierCurveTo", f(op.X1), f(op.Y1), f(op.X2), f(op.Y2), f(op.X), f(op.Y))
	case driver.DrawArc:
		ctx.Call("arc", f(op.X), f(op.Y), math.Max(f(op.R()), 0), f(op.A0()), f(op.A1()), op.CCW())
	case driver.DrawRect:
		ctx.Call("rect", f(op.X), f(op.Y), f(op.W), f(op.H))
	case driver.DrawRoundRect:
		// arcTo rather than roundRect, which older browsers lack.
		x, y, w, h := f(op.X), f(op.Y), f(op.W), f(op.H)
		r := math.Max(math.Min(f(op.R()), math.Min(math.Abs(w), math.Abs(h))/2), 0)
		ctx.Call("moveTo", x+r, y)
		ctx.Call("arcTo", x+w, y, x+w, y+h, r)
		ctx.Call("arcTo", x+w, y+h, x, y+h, r)
		ctx.Call("arcTo", x, y+h, x, y, r)
		ctx.Call("arcTo", x, y, x+w, y, r)
		ctx.Call("closePath")
	case driver.DrawEllipse:
		x, y := f(op.X), f(op.Y)
		ctx.Call("moveTo", x+math.Max(f(op.R()), 0), y)
		ctx.Call("ellipse", x, y, math.Max(f(op.R()), 0), math.Max(f(op.RY()), 0), 0, 0, 2*math.Pi)
		ctx.Call("closePath")
	case driver.DrawClosePath:
		ctx.Call("closePath")
	}
}

// linearInUserSpace returns the points of the linear gradient that paints
// as g does through its transform: its start mapped, and its end along the
// direction of growing offsets, at the length that reaches offset 1.
func linearInUserSpace(g *driver.CanvasGradient) (x1, y1, x2, y2 float64) {
	m := g.Matrix()
	a, b, c, d, e, f := float64(m[0]), float64(m[1]), float64(m[2]), float64(m[3]), float64(m[4]), float64(m[5])
	gx1, gy1, gx2, gy2 := float64(g.X1), float64(g.Y1), float64(g.X2), float64(g.Y2)
	vx, vy := gx2-gx1, gy2-gy1
	l2 := vx*vx + vy*vy
	x1, y1 = a*gx1+c*gy1+e, b*gx1+d*gy1+f
	det := a*d - b*c
	if l2 == 0 || det == 0 {
		return x1, y1, a*gx2 + c*gy2 + e, b*gx2 + d*gy2 + f
	}
	// The offset grows along w = M⁻ᵀ v / |v|².
	wx := (d*vx - b*vy) / det / l2
	wy := (-c*vx + a*vy) / det / l2
	w2 := wx*wx + wy*wy
	return x1, y1, x1 + wx/w2, y1 + wy/w2
}

// repeat stretches a repeating or reflecting linear gradient over enough
// periods on each side to cover the canvas, its stops copied into each.
func (p *Player) repeat(g *driver.CanvasGradient, x1, y1, x2, y2 float64) (float64, float64, float64, float64, []driver.GradientStop) {
	period := math.Hypot(x2-x1, y2-y1)
	if period <= 0 {
		return x1, y1, x2, y2, g.Stops
	}
	n := int(min(math.Ceil(p.Size/period)+1, 32))
	total := 2*n + 1
	stops := make([]driver.GradientStop, 0, total*len(g.Stops))
	for k := -n; k <= n; k++ {
		flip := g.Spread == driver.SpreadReflect && k%2 != 0
		for i := range g.Stops {
			s := g.Stops[i]
			if flip {
				s = g.Stops[len(g.Stops)-1-i]
				s.Offset = 1 - s.Offset
			}
			s.Offset = (float32(k+n) + s.Offset) / float32(total)
			stops = append(stops, s)
		}
	}
	dx, dy := x2-x1, y2-y1
	return x1 - float64(n)*dx, y1 - float64(n)*dy, x2 + float64(n)*dx, y2 + float64(n)*dy, stops
}

// blank draws an image that has not loaded as a transparent one: the operators that clear the canvas around what is drawn clear all of it within the clip. Skipped instead, destination-in would leave the unmasked drawing below it to show until the image loads.
func (p *Player) blank() {
	if !p.st.composite.Unbounded() {
		return
	}
	side := p.Size * p.Ratio
	p.Ctx.Call("save")
	p.Ctx.Call("setTransform", 1, 0, 0, 1, 0, 0)
	p.Ctx.Call("clearRect", 0, 0, side, side)
	p.Ctx.Call("restore")
}

// image draws op's image once it has loaded.
func (p *Player) image(op *driver.DrawOp) {
	imgSrc := p.Drawing.Image(op)
	if imgSrc == nil {
		return
	}
	effSrc := *imgSrc
	effSrc.ColorSpace = p.Drawing.ImageColorSpace(op)
	tinted := op.Tinted() && op.Color != 0xffffffff
	img, density, ok := p.Image(effSrc, tinted)
	if !ok {
		p.blank()
		return
	}
	f := func(x float32) float64 { return float64(x) }
	// A page's images have natural sizes; a mini program's canvas images
	// only their own.
	nw, nh := img.Get("width").Float(), img.Get("height").Float()
	if n := img.Get("naturalWidth"); n.Type() == js.TypeNumber {
		nw, nh = n.Float(), img.Get("naturalHeight").Float()
	}
	if nw <= 0 || nh <= 0 {
		return
	}
	if tinted {
		img = p.tintedImage(p.tintsOf(effSrc), img, int(nw), int(nh), op.Color, effSrc.ColorSpace)
		if !img.Truthy() {
			return
		}
	}
	kx, ky := effSrc.PixelScales(nw, nh, density)
	w, h := f(op.W), f(op.H)
	if w == 0 && h == 0 {
		w, h = nw/kx, nh/ky
	}
	p.Ctx.Set("imageSmoothingEnabled", op.Sampling() != driver.ImageSamplingNearest)
	if op.X2 == 0 && op.Y2 == 0 {
		p.Ctx.Call("drawImage", img, f(op.X), f(op.Y), w, h)
		return
	}
	p.Ctx.Call("drawImage", img, f(op.X1)*kx, f(op.Y1)*ky, f(op.X2)*kx, f(op.Y2)*ky, f(op.X), f(op.Y), w, h)
}

// tintedImage returns img multiplied by tint in a canvas of its own, which the caller draws through the player's current transform, clip and composition state, and keeps the copy in cache for the draws after it.
func (p *Player) tintedImage(cache *tintCache, img js.Value, w, h int, tint driver.Color, cs driver.ImageColorSpace) (canvas js.Value) {
	if kept := cache.get(img, w, h, tint, cs); kept.Truthy() {
		return kept
	}
	// A browser raises a JS exception if a source denies pixel access.
	defer func() {
		if problem := recover(); problem != nil {
			if _, ok := problem.(js.Error); !ok {
				panic(problem)
			}
			canvas = js.Undefined()
		}
	}()
	scratch := p.NewCanvas(w, h)
	opts := map[string]any{"willReadFrequently": true}
	if cs == driver.ImageColorSpaceDisplayP3 {
		opts["colorSpace"] = "display-p3"
	}
	ctx := scratch.Call("getContext", "2d", opts)
	if !ctx.Truthy() && cs == driver.ImageColorSpaceDisplayP3 {
		ctx = scratch.Call("getContext", "2d", map[string]any{"willReadFrequently": true})
	}
	if !ctx.Truthy() || ctx.Get("getImageData").Type() != js.TypeFunction || ctx.Get("putImageData").Type() != js.TypeFunction {
		return js.Undefined()
	}
	ctx.Call("drawImage", img, 0, 0, w, h)
	data := ctx.Call("getImageData", 0, 0, w, h)
	buf := pixelBytes(data.Get("data"))
	pixels := make([]byte, buf.Length())
	js.CopyBytesToGo(pixels, buf)
	driver.TintImagePixels(pixels, pixels, tint, false, false)
	js.CopyBytesToJS(buf, pixels)
	ctx.Call("putImageData", data, 0, 0)
	cache.put(img, scratch, w, h, tint, cs)
	return scratch
}

// textShear is the shear shearText gives the device transform: four
// times the 1/4096 under which Skia counts a transform axis-aligned and
// rounds glyphs to whole pixels down, as Chrome does even with
// textRendering set, while the ends of a run 500 pixels wide move under
// a quarter pixel off its baseline.
const textShear = 1.0 / 1024

// shearText shears the context's y by x around the middle of text drawn
// at x, so that browsers place its glyphs at fractional pixels on both
// axes: Safari has no textRendering, Chrome's still rounds the baseline,
// and mini programs' canvases may ignore it, but none snaps glyphs under
// a transform that turns the baseline.
func shearText(ctx js.Value, text string, x float64) {
	scale := 1.0
	if ctx.Get("getTransform").Type() == js.TypeFunction {
		m := ctx.Call("getTransform")
		scale = math.Sqrt(math.Abs(m.Get("a").Float()*m.Get("d").Float() - m.Get("b").Float()*m.Get("c").Float()))
	}
	if scale == 0 || math.IsNaN(scale) {
		return
	}
	mid := x
	if m := ctx.Call("measureText", text); m.Get("actualBoundingBoxRight").Type() == js.TypeNumber {
		mid += (m.Get("actualBoundingBoxRight").Float() - m.Get("actualBoundingBoxLeft").Float()) / 2
	}
	e := textShear / scale
	ctx.Call("transform", 1, e, 0, 1, 0, -e*mid)
}

// drawText draws op's text at x, y with ctx's method. A canvas has no
// font-variant-numeric, so tabular figures are drawn one by one, each
// centered in the widest figure's advance, which is the width a font's
// tabular figures share.
func hasTabularNums(f driver.Font) bool {
	if v, ok := f.Features["tnum"]; ok {
		return v != 0
	}
	return f.Variant&driver.FontTabularNums != 0
}

func drawText(ctx js.Value, method string, text string, font driver.Font, rendering driver.TextRendering, x, y float64) {
	if rendering == driver.TextRenderingGeometricPrecision {
		ctx.Set("textRendering", "geometricPrecision")
		ctx.Call("save")
		shearText(ctx, text, x)
		defer func() {
			ctx.Call("restore")
			ctx.Set("textRendering", "auto")
		}()
	}
	if !hasTabularNums(font) || !strings.ContainsAny(text, "0123456789") {
		ctx.Call(method, text, x, y)
		return
	}
	var cell float64
	for d := '0'; d <= '9'; d++ {
		cell = max(cell, ctx.Call("measureText", string(d)).Get("width").Float())
	}
	rest := text
	for rest != "" {
		i := strings.IndexAny(rest, "0123456789")
		if i != 0 {
			run := rest
			if i > 0 {
				run = rest[:i]
			}
			ctx.Call(method, run, x, y)
			x += ctx.Call("measureText", run).Get("width").Float()
			rest = rest[len(run):]
			continue
		}
		w := ctx.Call("measureText", rest[:1]).Get("width").Float()
		ctx.Call(method, rest[:1], x+(cell-w)/2, y)
		x, rest = x+cell, rest[1:]
	}
}
