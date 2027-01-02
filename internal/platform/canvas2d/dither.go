//go:build js && wasm

package canvas2d

import (
	"image"
	"math"
	"syscall/js"

	"github.com/nsgo-dev/nsgo/internal/driver"
	"github.com/nsgo-dev/nsgo/internal/platform/canvaslang"
	"github.com/nsgo-dev/nsgo/internal/platform/canvasmesh"
	"github.com/nsgo-dev/nsgo/internal/platform/webstyle"
)

// shadowMaskPool and shadowMaskReadPool keep scratch 2D canvases for shadow
// masks so animated shadows avoid allocating per frame while nested offscreen
// draws stay isolated and CPU readback masks keep a willReadFrequently context.
var (
	shadowMaskPool     []js.Value
	shadowMaskReadPool []js.Value
)

// maxShadowMaskPixels bounds the shadow mask bitmap (64 MiB), matching Linux
// and Apple's dithered shadow cap.
const maxShadowMaskPixels = 1 << 24

// maxShadowMaskSide keeps the mask within browser canvas side limits.
const maxShadowMaskSide = 16384

// ShadowBlurPlan returns the downsample factor S (power of 2), the Gaussian
// standard deviation in downsampled cells, the 1D blur radius in cells, and
// the total pixel reach around a clip that the shadow mask must cover.
//
// For sigma < 0.5 (hard shadow), S = 1, radius = 0, reach = 0.
// For 0.5 <= sigma < 12, S = 1 (full-resolution 2-pass separable Gaussian).
// For sigma >= 12, S grows by powers of 2 so sigma/S lies in [6, 12) (capped
// at S = 64), keeping the 1D blur radius <= 42 taps at any sigma while the
// cubic B-spline upsample remains C^2 smooth and variance-compensated.
func ShadowBlurPlan(sigma float64) (scale int, sigmaBlur float64, radius, reach int) {
	const maxSigma = 2000
	if !(sigma >= 0.5) {
		return 1, 0, 0, 0
	}
	if sigma > maxSigma {
		sigma = maxSigma
	}
	scale = 1
	for sigma/float64(scale) >= 12 && scale < 64 {
		scale *= 2
	}
	if scale == 1 {
		sigmaBlur = sigma
		radius = int(math.Ceil(3.5 * sigmaBlur))
		return 1, sigmaBlur, radius, radius
	}
	// Subtract the variance added by the S-wide box downsample ((S^2-1)/12)
	// and the cubic B-spline upsample (S^2/3).
	v := sigma*sigma - float64(5*scale*scale-1)/12.0
	if v < 0.25 {
		v = 0.25
	}
	sigmaBlur = math.Sqrt(v) / float64(scale)
	radius = int(math.Ceil(3.5 * sigmaBlur))
	// Upsampling reads up to 2 cells past the target cell, plus 1 for rounding.
	reach = (radius + 3) * scale
	return scale, sigmaBlur, radius, reach
}

func (p *Player) hasShadow() bool {
	sh := p.st.shadow
	return sh.Color&0xff != 0 && (sh.X != 0 || sh.Y != 0 || sh.R() > 0)
}

func (p *Player) originPixels() (int, int) {
	return int(math.Round(p.OriginX * p.Ratio)), int(math.Round(p.OriginY * p.Ratio))
}

func (p *Player) recordPath(op *driver.DrawOp) {
	if !p.ctmValid {
		m, ok := transformOf(p.Ctx)
		if !ok {
			m = [6]float64{p.Ratio, 0, 0, p.Ratio, -p.OriginX * p.Ratio, -p.OriginY * p.Ratio}
		}
		p.ctm = m
		p.ctmValid = true
	}
	p.path = append(p.path, pathStep{op: *op, ctm: p.ctm})
}

// clipRect returns the integer canvas pixel rectangle that this play's current
// clips (and Within) can reach.
func (p *Player) clipRect() (image.Rectangle, bool) {
	c := p.Ctx.Get("canvas")
	if !c.Truthy() {
		return image.Rectangle{}, false
	}
	cw, ch := c.Get("width").Int(), c.Get("height").Int()
	if cw <= 0 || ch <= 0 {
		return image.Rectangle{}, true
	}
	r := p.reach.clip.Intersect(canvasmesh.Rect{X1: float64(cw), Y1: float64(ch)})
	if r.Empty() {
		return image.Rectangle{}, true
	}
	x0 := max(int(math.Floor(r.X0)), 0)
	y0 := max(int(math.Floor(r.Y0)), 0)
	x1 := min(int(math.Ceil(r.X1)), cw)
	y1 := min(int(math.Ceil(r.Y1)), ch)
	if x1 <= x0 || y1 <= y0 {
		return image.Rectangle{}, true
	}
	return image.Rect(x0, y0, x1, y1), true
}

// isTranslucentGradient reports whether g painted under alpha has any
// translucency (either alpha < 1 or any stop with alpha < 255) and at least
// two distinct stop colors.
func isTranslucentGradient(g *driver.CanvasGradient, alpha float64) bool {
	if g == nil || len(g.Stops) == 0 || !(alpha > 0) {
		return false
	}
	first := g.Stops[0].Color
	distinct := false
	translucent := alpha < 1
	for _, s := range g.Stops {
		if s.Color != first {
			distinct = true
		}
		if s.Color&0xff < 0xff {
			translucent = true
		}
	}
	return distinct && translucent
}

// ditherShadowOp and ditherGradientOp are ditheredShadow and ditheredGradient, nil until EnableDither, so an app that never dithers does not link them.
var (
	ditherShadowOp   func(*Player, *driver.DrawOp) bool
	ditherGradientOp func(*Player, *driver.DrawOp, *driver.CanvasGradient, func(), bool) bool
)

// EnableDither lets players with DitherShadow or DitherGradient dither.
func EnableDither() {
	ditherShadowOp, ditherGradientOp = (*Player).ditheredShadow, (*Player).ditheredGradient
}

// ditheredGradient paints draw using a dithered CanvasPattern for translucent
// gradient g, reporting whether it handled the draw.
func (p *Player) ditheredGradient(op *driver.DrawOp, g *driver.CanvasGradient, draw func(), stroke bool) bool {
	if !isTranslucentGradient(g, p.st.alpha) {
		return false
	}
	m, ok := transformOf(p.Ctx)
	if !ok {
		return false
	}
	r, ok := p.clipRect()
	if !ok {
		return false
	}
	if op.Kind == driver.DrawFill || op.Kind == driver.DrawStroke {
		if b, bok := p.pathDeviceBounds(m, stroke); bok {
			r = r.Intersect(b.Inset(-2))
		}
	}
	if r.Empty() {
		if p.clearsAround() {
			return false
		}
		return true
	}
	ox, oy := p.originPixels()
	pat := p.DitherGradient(p.Ctx, g, m, p.st.alpha, r, ox, oy)
	if !pat.Truthy() {
		return false
	}
	ctx := p.Ctx
	ctx.Call("save")
	ctx.Set("globalAlpha", 1)
	ctx.Set("imageSmoothingEnabled", false)
	if stroke {
		ctx.Set("strokeStyle", pat)
	} else {
		ctx.Set("fillStyle", pat)
	}
	draw()
	ctx.Call("restore")
	return true
}

// ditheredShadow draws op's shadow through DitherShadow and then op itself
// without the browser's shadow. It reports false to fall back to the browser's
// shadow when bounds are too large or the callback declines.
func (p *Player) ditheredShadow(op *driver.DrawOp) bool {
	if op.Kind == driver.DrawAtlas && driver.PaintShader(op.Shader) == nil {
		if sprites := p.atlasSprites(op); len(sprites) > 1 {
			// Each sprite casts its shadow on those before it, matching Canvas 2D.
			prev := p.atlasSlice
			defer func() { p.atlasSlice = prev }()
			for i := range sprites {
				p.atlasSlice = sprites[i : i+1]
				if !p.ditheredShadow(op) {
					return false
				}
			}
			return true
		}
	}
	if p.NewCanvas == nil {
		return false
	}
	m, ok := transformOf(p.Ctx)
	if !ok {
		return false
	}
	clip, ok := p.clipRect()
	if !ok {
		return false
	}
	sh := p.st.shadow
	offX, offY := float64(sh.X)*p.Ratio, float64(sh.Y)*p.Ratio
	sigma := max(float64(sh.R()), 0) * p.Ratio / 2
	_, _, _, reach := ShadowBlurPlan(sigma)
	area := clip.Inset(-reach)
	if b, bok := p.opDeviceBounds(op, m); bok {
		shifted := image.Rect(
			int(math.Floor(float64(b.Min.X)+offX))-2,
			int(math.Floor(float64(b.Min.Y)+offY))-2,
			int(math.Ceil(float64(b.Max.X)+offX))+2,
			int(math.Ceil(float64(b.Max.Y)+offY))+2,
		)
		area = area.Intersect(shifted)
	}
	outRect := clip.Intersect(area.Inset(-reach))
	if !clip.Empty() && !area.Empty() && !outRect.Empty() {
		mw, mh := area.Dx(), area.Dy()
		if mw > maxShadowMaskSide || mh > maxShadowMaskSide || mw*mh > maxShadowMaskPixels {
			return false
		}
		readable := p.ReadShadowMask != nil && p.ReadShadowMask()
		maskCanvas, maskCtx := p.acquireShadowMask(mw, mh, readable)
		if !maskCtx.Truthy() {
			return false
		}
		p.renderShadowMask(maskCtx, op, m, area, offX, offY)
		ox, oy := p.originPixels()
		ctx := p.Ctx
		ctx.Call("save")
		ctx.Set("shadowColor", "rgba(0,0,0,0)")
		ctx.Set("shadowOffsetX", 0)
		ctx.Set("shadowOffsetY", 0)
		ctx.Set("shadowBlur", 0)
		ctx.Set("globalAlpha", 1)
		ctx.Set("imageSmoothingEnabled", false)
		ctx.Call("setTransform", 1, 0, 0, 1, 0, 0)
		drawn := p.DitherShadow(ctx, maskCanvas, area, outRect, sigma, sh.Color, ox, oy)
		ctx.Call("restore")
		releaseShadowMask(maskCanvas, readable)
		if !drawn {
			return false
		}
	}
	// Draw the op itself with shadow turned off.
	ctx := p.Ctx
	ctx.Call("save")
	ctx.Set("shadowColor", "rgba(0,0,0,0)")
	ctx.Set("shadowOffsetX", 0)
	ctx.Set("shadowOffsetY", 0)
	ctx.Set("shadowBlur", 0)
	prevShadow := p.st.shadow
	p.st.shadow = driver.DrawOp{}
	p.playOp(op)
	p.st.shadow = prevShadow
	ctx.Call("restore")
	return true
}

func (p *Player) acquireShadowMask(w, h int, readable bool) (js.Value, js.Value) {
	pool := &shadowMaskPool
	if readable {
		pool = &shadowMaskReadPool
	}
	var c js.Value
	if n := len(*pool); n > 0 {
		c = (*pool)[n-1]
		*pool = (*pool)[:n-1]
	} else {
		c = p.NewCanvas(w, h)
		if !c.Truthy() {
			return js.Undefined(), js.Undefined()
		}
	}
	getCtx := func() js.Value {
		if readable {
			return c.Call("getContext", "2d", map[string]any{"willReadFrequently": true})
		}
		return c.Call("getContext", "2d")
	}
	if c.Get("width").Int() != w || c.Get("height").Int() != h {
		// Resizing clears the canvas and resets its 2D context state.
		c.Set("width", w)
		c.Set("height", h)
		return c, getCtx()
	}
	ctx := getCtx()
	if !ctx.Truthy() {
		releaseShadowMask(c, readable)
		return js.Undefined(), js.Undefined()
	}
	ctx.Call("setTransform", 1, 0, 0, 1, 0, 0)
	ctx.Call("clearRect", 0, 0, w, h)
	return c, ctx
}

func releaseShadowMask(c js.Value, readable bool) {
	pool := &shadowMaskPool
	if readable {
		pool = &shadowMaskReadPool
	}
	if len(*pool) < 4 {
		*pool = append(*pool, c)
		return
	}
	c.Set("width", 0)
	c.Set("height", 0)
}

func (p *Player) applyMaskState(ctx js.Value, needFill, needStroke bool) {
	ctx.Set("globalCompositeOperation", "source-over")
	ctx.Set("globalAlpha", p.st.alpha)
	ctx.Set("shadowColor", "rgba(0,0,0,0)")
	ctx.Set("shadowOffsetX", 0)
	ctx.Set("shadowOffsetY", 0)
	ctx.Set("shadowBlur", 0)
	if needFill {
		if p.st.fill != nil {
			if g := p.gradientOn(ctx, p.st.fill); g.Truthy() {
				ctx.Set("fillStyle", g)
			}
		} else {
			ctx.Set("fillStyle", webstyle.Color(p.st.fillColor))
		}
	}
	if needStroke {
		if p.st.stroke != nil {
			if g := p.gradientOn(ctx, p.st.stroke); g.Truthy() {
				ctx.Set("strokeStyle", g)
			}
		} else {
			ctx.Set("strokeStyle", webstyle.Color(p.st.strokeColor))
		}
		ctx.Set("lineWidth", p.st.width)
		ctx.Set("lineCap", lineCaps[p.st.cap])
		ctx.Set("lineJoin", lineJoins[p.st.join])
		ctx.Set("miterLimit", p.st.miter)
		if len(p.st.dash) > 0 {
			dash := make([]any, len(p.st.dash))
			for i, l := range p.st.dash {
				dash[i] = float64(l)
			}
			ctx.Call("setLineDash", dash)
		} else {
			ctx.Call("setLineDash", []any{})
		}
		ctx.Set("lineDashOffset", p.st.dashOffset)
	}
}

func (p *Player) renderShadowMask(maskCtx js.Value, op *driver.DrawOp, m [6]float64, area image.Rectangle, offX, offY float64) {
	dx, dy := offX-float64(area.Min.X), offY-float64(area.Min.Y)
	maskCtx.Call("save")
	defer maskCtx.Call("restore")
	switch op.Kind {
	case driver.DrawFill, driver.DrawStroke:
		stroke := op.Kind == driver.DrawStroke
		p.applyMaskState(maskCtx, !stroke, stroke)
		maskCtx.Call("beginPath")
		var lastCTM [6]float64
		hasLast := false
		for i := range p.path {
			step := &p.path[i]
			if !hasLast || step.ctm != lastCTM {
				c := step.ctm
				maskCtx.Call("setTransform", c[0], c[1], c[2], c[3], c[4]+dx, c[5]+dy)
				lastCTM, hasLast = c, true
			}
			playPathOp(maskCtx, &step.op)
		}
		maskCtx.Call("setTransform", m[0], m[1], m[2], m[3], m[4]+dx, m[5]+dy)
		g := p.st.fill
		if stroke {
			g = p.st.stroke
		}
		if g != nil && g.Transform != ([6]float32{}) && (g.Radial || g.Conic) {
			gm := g.Matrix()
			maskCtx.Call("transform", float64(gm[0]), float64(gm[1]), float64(gm[2]), float64(gm[3]), float64(gm[4]), float64(gm[5]))
			if stroke {
				if det := math.Sqrt(math.Abs(float64(gm[0]*gm[3] - gm[1]*gm[2]))); det > 0 {
					maskCtx.Set("lineWidth", p.st.width/det)
				}
			}
		}
		if stroke {
			maskCtx.Call("stroke")
		} else {
			maskCtx.Call("fill", rule(op.EvenOdd()))
		}
	case driver.DrawFillText, driver.DrawStrokeText:
		stroke := op.Kind == driver.DrawStrokeText
		p.applyMaskState(maskCtx, !stroke, stroke)
		maskCtx.Call("setTransform", m[0], m[1], m[2], m[3], m[4]+dx, m[5]+dy)
		font := p.Drawing.OpFont(op)
		var lang canvaslang.Lang
		lang.Font(maskCtx, p.Font(font), lang.Set(maskCtx, font.Language))
		g := p.st.fill
		method := "fillText"
		if stroke {
			g = p.st.stroke
			method = "strokeText"
		}
		if g != nil && g.Transform != ([6]float32{}) && (g.Radial || g.Conic) {
			gm := g.Matrix()
			maskCtx.Call("transform", float64(gm[0]), float64(gm[1]), float64(gm[2]), float64(gm[3]), float64(gm[4]), float64(gm[5]))
			if stroke {
				if det := math.Sqrt(math.Abs(float64(gm[0]*gm[3] - gm[1]*gm[2]))); det > 0 {
					maskCtx.Set("lineWidth", p.st.width/det)
				}
			}
		}
		x, y := float64(op.X+op.X1), float64(op.Y+op.Y1)
		drawText(maskCtx, method, p.Drawing.OpText(op), font, op.TextRendering(), x, y)
		lang.Done(maskCtx)
	default:
		// DrawImage, DrawVertices, DrawAtlas, DrawShader: temporarily swap p.Ctx
		// to maskCtx with dithering and shadows disabled so closures like p.Shade
		// render directly into the mask canvas.
		p.applyMaskState(maskCtx, false, false)
		maskCtx.Call("setTransform", m[0], m[1], m[2], m[3], m[4]+dx, m[5]+dy)
		origCtx := p.Ctx
		origDG := p.DitherGradient
		origDS := p.DitherShadow
		origReach := p.reach
		origShadow := p.st.shadow
		origLang := p.lang
		p.Ctx = maskCtx
		p.DitherGradient = nil
		p.DitherShadow = nil
		p.reach = newReach()
		p.st.shadow = driver.DrawOp{}
		p.lang = canvaslang.Lang{}
		maskOp := *op
		maskOp.SetDither(false)
		p.playOp(&maskOp)
		p.lang.Done(maskCtx)
		p.Ctx = origCtx
		p.DitherGradient = origDG
		p.DitherShadow = origDS
		p.reach = origReach
		p.st.shadow = origShadow
		p.lang = origLang
	}
}

// opDeviceBounds returns conservative device-space pixel bounds for op when
// simple to compute without measuring text.
func (p *Player) opDeviceBounds(op *driver.DrawOp, m [6]float64) (image.Rectangle, bool) {
	switch op.Kind {
	case driver.DrawFill:
		return p.pathDeviceBounds(m, false)
	case driver.DrawStroke:
		return p.pathDeviceBounds(m, true)
	case driver.DrawImage, driver.DrawShader:
		if op.W > 0 && op.H > 0 {
			r := canvasmesh.Map(m, canvasmesh.Rect{
				X0: float64(op.X), Y0: float64(op.Y),
				X1: float64(op.X + op.W), Y1: float64(op.Y + op.H),
			})
			return rectToImage(r)
		}
	case driver.DrawAtlas:
		if sprites := p.atlasSprites(op); len(sprites) == 1 {
			s := sprites[0]
			t := s.Transform
			sm := [6]float64{float64(t.A), float64(t.B), float64(t.C), float64(t.D), float64(t.TX), float64(t.TY)}
			r := canvasmesh.Map(m, canvasmesh.Map(sm, canvasmesh.Rect{
				X1: float64(s.Rect.Size.Width), Y1: float64(s.Rect.Size.Height),
			}))
			return rectToImage(r)
		}
	}
	return image.Rectangle{}, false
}

// pathDeviceBounds returns conservative device-space pixel bounds of p.path.
func (p *Player) pathDeviceBounds(m [6]float64, stroke bool) (image.Rectangle, bool) {
	if len(p.path) == 0 {
		return image.Rectangle{}, true
	}
	x0, y0 := math.Inf(1), math.Inf(1)
	x1, y1 := math.Inf(-1), math.Inf(-1)
	addPt := func(c [6]float64, ux, uy float64) {
		dx := c[0]*ux + c[2]*uy + c[4]
		dy := c[1]*ux + c[3]*uy + c[5]
		x0, y0 = min(x0, dx), min(y0, dy)
		x1, y1 = max(x1, dx), max(y1, dy)
	}
	addBox := func(c [6]float64, bx0, by0, bx1, by1 float64) {
		addPt(c, bx0, by0)
		addPt(c, bx1, by0)
		addPt(c, bx0, by1)
		addPt(c, bx1, by1)
	}
	f := func(v float32) float64 { return float64(v) }
	for i := range p.path {
		step := &p.path[i]
		op := &step.op
		c := step.ctm
		switch op.Kind {
		case driver.DrawMoveTo, driver.DrawLineTo:
			addPt(c, f(op.X), f(op.Y))
		case driver.DrawQuadTo:
			addPt(c, f(op.X1), f(op.Y1))
			addPt(c, f(op.X), f(op.Y))
		case driver.DrawCubicTo:
			addPt(c, f(op.X1), f(op.Y1))
			addPt(c, f(op.X2), f(op.Y2))
			addPt(c, f(op.X), f(op.Y))
		case driver.DrawArc:
			r := max(f(op.R()), 0)
			cx, cy := f(op.X), f(op.Y)
			addBox(c, cx-r, cy-r, cx+r, cy+r)
		case driver.DrawRect, driver.DrawRoundRect:
			x, y, w, h := f(op.X), f(op.Y), f(op.W), f(op.H)
			addBox(c, min(x, x+w), min(y, y+h), max(x, x+w), max(y, y+h))
		case driver.DrawEllipse:
			cx, cy := f(op.X), f(op.Y)
			rx, ry := max(f(op.R()), 0), max(f(op.RY()), 0)
			addBox(c, cx-rx, cy-ry, cx+rx, cy+ry)
		}
	}
	if math.IsInf(x0, 0) || math.IsNaN(x0) || math.IsNaN(y0) || math.IsNaN(x1) || math.IsNaN(y1) {
		return image.Rectangle{}, false
	}
	if stroke {
		reach := p.st.width / 2 * max(p.st.miter, math.Sqrt2) * scaleOf(m)
		if math.IsNaN(reach) || math.IsInf(reach, 0) {
			return image.Rectangle{}, false
		}
		x0 -= reach
		y0 -= reach
		x1 += reach
		y1 += reach
	}
	return image.Rect(int(math.Floor(x0)), int(math.Floor(y0)), int(math.Ceil(x1)), int(math.Ceil(y1))), true
}

func rectToImage(r canvasmesh.Rect) (image.Rectangle, bool) {
	if math.IsNaN(r.X0) || math.IsNaN(r.Y0) || math.IsNaN(r.X1) || math.IsNaN(r.Y1) ||
		math.IsInf(r.X0, 0) || math.IsInf(r.Y0, 0) || math.IsInf(r.X1, 0) || math.IsInf(r.Y1, 0) {
		return image.Rectangle{}, false
	}
	if r.Empty() {
		return image.Rectangle{}, true
	}
	return image.Rect(int(math.Floor(r.X0)), int(math.Floor(r.Y0)), int(math.Ceil(r.X1)), int(math.Ceil(r.Y1))), true
}
