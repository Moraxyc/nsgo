//go:build js && wasm

package web

import (
	goimage "image"
	"math"
	"slices"
	"syscall/js"

	"github.com/nsgo-dev/nsgo/internal/driver"
	"github.com/nsgo-dev/nsgo/internal/logging"
	"github.com/nsgo-dev/nsgo/internal/platform/canvas2d"
	"github.com/nsgo-dev/nsgo/internal/platform/canvasdither"
)

// maxGLGradientStops is the maximum number of stops handled by the WebGL 2
// gradient dithering shader; gradients with more stops fall back to the CPU
// path in canvasdither.
const maxGLGradientStops = 64

// drawingHasDither reports whether any op in d requests dithering.
func drawingHasDither(d *driver.Drawing) bool {
	if d == nil {
		return false
	}
	for i := range d.Ops {
		if d.Ops[i].Dither() {
			return true
		}
	}
	return false
}

// canvasDitherHost connects dithering once the app dithers (driver.CanvasDitherHost).
type canvasDitherHost struct{}

func init() { driver.CanvasDitherHost = canvasDitherHost{} }

func (canvasDitherHost) EnableCanvasDither() {
	if wireCanvasDither == nil {
		canvas2d.EnableDither()
		wireCanvasDither = (*surface).wireDither
	}
}

// wireCanvasDither is wireDither, nil until the app dithers.
var wireCanvasDither func(*surface, *canvas2d.Player)

// attachCanvasDither wires shadow and translucent gradient dithering on p when
// its drawing contains any op marked with SetDither(true).
func (s *surface) attachCanvasDither(p *canvas2d.Player) {
	if wireCanvasDither != nil && drawingHasDither(p.Drawing) {
		wireCanvasDither(s, p)
	}
}

func (s *surface) wireDither(p *canvas2d.Player) {
	p.DitherGradient = s.ditherGradient
	p.DitherShadow = s.ditherShadow
	p.ReadShadowMask = func() bool { return s.canvasContext().gl.IsNull() }
}

// ditherGL holds lazily created WebGL 2 programs, FBOs and scratch textures
// used by shadow and translucent gradient dithering on canvasGL.
type ditherGL struct {
	baseInited bool
	baseReady  bool
	vao        js.Value
	fbo        js.Value
	maskTex    js.Value
	// ping-pong RG8 textures for downsample and separable blur passes.
	rgTex [2]ditherTex

	gradInited   bool
	gradProg     ditherGradProg
	downInited   bool
	downProg     ditherDownProg
	blurInited   bool
	blurProg     ditherBlurProg
	shadowInited bool
	shadowProg   ditherShadowProg
}

type ditherTex struct {
	tex  js.Value
	w, h int
}

type ditherGradProg struct {
	prog       js.Value
	outSize    js.Value
	origin     js.Value
	dithOrigin js.Value
	kind       js.Value
	spread     js.Value
	alpha      js.Value
	invM0      js.Value
	invM1      js.Value
	geom0      js.Value
	geom1      js.Value
	stopCount  js.Value
	stopColor  js.Value
	stopOffset js.Value
}

type ditherDownProg struct {
	prog      js.Value
	src       js.Value
	srcSize   js.Value
	offset    js.Value
	fromAlpha js.Value
}

type ditherBlurProg struct {
	prog      js.Value
	src       js.Value
	srcSize   js.Value
	offset    js.Value
	dir       js.Value
	fromAlpha js.Value
	radius    js.Value
	inv2Sig2  js.Value
	invSumW   js.Value
}

type ditherShadowProg struct {
	prog         js.Value
	src          js.Value
	srcSize      js.Value
	outSize      js.Value
	dithOrigin   js.Value
	offset       js.Value
	mode         js.Value
	radius       js.Value
	inv2Sig2     js.Value
	invSumW      js.Value
	invScale     js.Value
	shadowPremul js.Value
}

const ditherGLVertex = `#version 300 es
void main() {
	vec2 pos = vec2((gl_VertexID & 1) << 2, (gl_VertexID & 2) << 1) - 1.0;
	gl_Position = vec4(pos, 0.0, 1.0);
}
`

const ditherGLPack16 = `
vec4 pack16(float v) {
	float q = floor(clamp(v, 0.0, 1.0) * 65535.0 + 0.5);
	float hi = floor(q / 256.0);
	float lo = q - hi * 256.0;
	return vec4(hi / 255.0, lo / 255.0, 0.0, 1.0);
}
float unpack16(vec2 rg) {
	return (floor(rg.r * 255.0 + 0.5) * 256.0 + floor(rg.g * 255.0 + 0.5)) / 65535.0;
}
`

const ditherGradientFragHead = `#version 300 es
precision highp float;
precision highp int;
`

const ditherGradientFragBody = `
uniform ivec2 uOutSize;
uniform ivec2 uOrigin;
uniform ivec2 uDitherOrigin;
uniform int uKind;
uniform int uSpread;
uniform float uAlpha;
uniform vec4 uInvM0;
uniform vec2 uInvM1;
uniform vec4 uGeom0;
uniform vec4 uGeom1;
uniform int uStopCount;
uniform vec4 uStopColor[64];
uniform float uStopOffset[64];
out vec4 nsgoColor;

void main() {
	int lx = int(gl_FragCoord.x);
	int ly = uOutSize.y - 1 - int(gl_FragCoord.y);
	float px = float(uOrigin.x + lx) + 0.5;
	float py = float(uOrigin.y + ly) + 0.5;
	float t = 0.0;
	if (uKind == 0) {
		t = uGeom0.x * px + uGeom0.y * py + uGeom0.z;
	} else {
		float gx = uInvM0.x * px + uInvM0.z * py + uInvM1.x;
		float gy = uInvM0.y * px + uInvM0.w * py + uInvM1.y;
		vec2 g = vec2(gx, gy) - uGeom0.xy;
		if (uKind == 1) {
			float r0 = uGeom0.z;
			float dr = uGeom0.w;
			vec2 d = uGeom1.xy;
			float aCoeff = uGeom1.z;
			float invA = uGeom1.w;
			if (d.x == 0.0 && d.y == 0.0) {
				t = (length(g) - r0) / dr;
			} else {
				float b = dot(g, d) + r0 * dr;
				float c = dot(g, g) - r0 * r0;
				if (aCoeff == 0.0) {
					if (b == 0.0) {
						nsgoColor = vec4(0.0);
						return;
					}
					t = c / (2.0 * b);
					if (r0 + t * dr < 0.0) {
						nsgoColor = vec4(0.0);
						return;
					}
				} else {
					float disc = b * b - aCoeff * c;
					if (disc < 0.0) {
						nsgoColor = vec4(0.0);
						return;
					}
					float root = sqrt(disc);
					float t1 = (b + root) * invA;
					float t2 = (b - root) * invA;
					if (t1 < t2) {
						float tmp = t1;
						t1 = t2;
						t2 = tmp;
					}
					if (r0 + t1 * dr >= 0.0) {
						t = t1;
					} else if (r0 + t2 * dr >= 0.0) {
						t = t2;
					} else {
						nsgoColor = vec4(0.0);
						return;
					}
				}
			}
		} else {
			if (g.x == 0.0 && g.y == 0.0) {
				t = -uGeom0.z;
			} else {
				t = atan(g.y, g.x) / 6.283185307179586 - uGeom0.z;
			}
			t -= floor(t);
		}
	}
	if (uKind != 2) {
		if (uSpread == 1) {
			t -= floor(t);
		} else if (uSpread == 2) {
			t = mod(abs(t), 2.0);
			if (t > 1.0) {
				t = 2.0 - t;
			}
		}
	}
	vec4 col = uStopColor[uStopCount - 1];
	if (t < uStopOffset[0]) {
		col = uStopColor[0];
	} else {
		for (int i = 1; i < 64; i++) {
			if (i >= uStopCount) {
				break;
			}
			if (t < uStopOffset[i]) {
				float t0 = uStopOffset[i - 1];
				float t1 = uStopOffset[i];
				float f = (t - t0) / (t1 - t0);
				col = mix(uStopColor[i - 1], uStopColor[i], f);
				break;
			}
		}
	}
	float a = clamp(col.a * uAlpha, 0.0, 1.0);
	if (a <= 0.0) {
		nsgoColor = vec4(0.0);
		return;
	}
	vec4 premul = vec4(col.rgb * a, a);
	nsgoColor = nsgoOut(premul, vec4(float(uDitherOrigin.x + lx), float(uDitherOrigin.y + ly), 0.0, 0.0));
}
`

const ditherDownsampleFrag = `#version 300 es
precision highp float;
precision highp int;
` + ditherGLPack16 + `
uniform sampler2D uSrc;
uniform ivec2 uSrcSize;
uniform ivec2 uOffset;
uniform int uFromAlpha;
out vec4 nsgoColor;

float fetchSrc(ivec2 p) {
	if (p.x < 0 || p.y < 0 || p.x >= uSrcSize.x || p.y >= uSrcSize.y) {
		return 0.0;
	}
	vec4 t = texelFetch(uSrc, p, 0);
	return uFromAlpha != 0 ? t.a : unpack16(t.rg);
}

void main() {
	ivec2 b = ivec2(gl_FragCoord.xy) * 2 + uOffset;
	float v = 0.25 * (
		fetchSrc(b) +
		fetchSrc(b + ivec2(1, 0)) +
		fetchSrc(b + ivec2(0, 1)) +
		fetchSrc(b + ivec2(1, 1))
	);
	nsgoColor = pack16(v);
}
`

const ditherBlurFrag = `#version 300 es
precision highp float;
precision highp int;
` + ditherGLPack16 + `
uniform sampler2D uSrc;
uniform ivec2 uSrcSize;
uniform ivec2 uOffset;
uniform ivec2 uDir;
uniform int uFromAlpha;
uniform int uRadius;
uniform float uInv2Sigma2;
uniform float uInvSumW;
out vec4 nsgoColor;

float fetchSrc(ivec2 p) {
	if (p.x < 0 || p.y < 0 || p.x >= uSrcSize.x || p.y >= uSrcSize.y) {
		return 0.0;
	}
	vec4 t = texelFetch(uSrc, p, 0);
	return uFromAlpha != 0 ? t.a : unpack16(t.rg);
}

void main() {
	ivec2 c = ivec2(gl_FragCoord.xy) + uOffset;
	float sum = fetchSrc(c);
	for (int k = 1; k <= 128; k++) {
		if (k > uRadius) {
			break;
		}
		float w = exp(-float(k * k) * uInv2Sigma2);
		sum += w * (fetchSrc(c - uDir * k) + fetchSrc(c + uDir * k));
	}
	nsgoColor = pack16(sum * uInvSumW);
}
`

const ditherShadowFinalFragHead = `#version 300 es
precision highp float;
precision highp int;
` + ditherGLPack16

const ditherShadowFinalFragBody = `
uniform sampler2D uSrc;
uniform ivec2 uSrcSize;
uniform ivec2 uOutSize;
uniform ivec2 uDitherOrigin;
uniform ivec2 uOffset;
uniform int uMode;
uniform int uRadius;
uniform float uInv2Sigma2;
uniform float uInvSumW;
uniform float uInvScale;
uniform vec4 uShadowPremul;
out vec4 nsgoColor;

float fetchAlpha(ivec2 p) {
	if (p.x < 0 || p.y < 0 || p.x >= uSrcSize.x || p.y >= uSrcSize.y) {
		return 0.0;
	}
	return texelFetch(uSrc, p, 0).a;
}

float fetch16(ivec2 p) {
	if (p.x < 0 || p.y < 0 || p.x >= uSrcSize.x || p.y >= uSrcSize.y) {
		return 0.0;
	}
	return unpack16(texelFetch(uSrc, p, 0).rg);
}

vec4 bsplineWeights(float f) {
	float t = f;
	float t2 = t * t;
	float t3 = t2 * t;
	float om = 1.0 - t;
	float om2 = om * om;
	float om3 = om2 * om;
	return vec4(
		om3,
		3.0 * t3 - 6.0 * t2 + 4.0,
		3.0 * om3 - 6.0 * om2 + 4.0,
		t3
	) / 6.0;
}

void main() {
	int px = int(gl_FragCoord.x);
	int py = uOutSize.y - 1 - int(gl_FragCoord.y);
	int gx = uDitherOrigin.x + px;
	int gy = uDitherOrigin.y + py;
	float cov = 0.0;
	if (uMode == 0) {
		cov = fetchAlpha(ivec2(px, py) + uOffset);
	} else if (uMode == 1) {
		ivec2 c = ivec2(px, py) + uOffset;
		float sum = fetch16(c);
		for (int k = 1; k <= 128; k++) {
			if (k > uRadius) {
				break;
			}
			float w = exp(-float(k * k) * uInv2Sigma2);
			sum += w * (fetch16(c - ivec2(0, k)) + fetch16(c + ivec2(0, k)));
		}
		cov = sum * uInvSumW;
	} else {
		vec2 u = (vec2(float(gx), float(gy)) + 0.5) * uInvScale - 0.5 - vec2(uOffset);
		ivec2 base = ivec2(floor(u));
		vec2 f = u - vec2(base);
		vec4 wx = bsplineWeights(f.x);
		vec4 wy = bsplineWeights(f.y);
		for (int j = 0; j < 4; j++) {
			int sy = base.y + j - 1;
			float row =
				wx.x * fetch16(ivec2(base.x - 1, sy)) +
				wx.y * fetch16(ivec2(base.x, sy)) +
				wx.z * fetch16(ivec2(base.x + 1, sy)) +
				wx.w * fetch16(ivec2(base.x + 2, sy));
			cov += wy[j] * row;
		}
	}
	if (cov <= 0.0) {
		nsgoColor = vec4(0.0);
		return;
	}
	nsgoColor = nsgoOut(uShadowPremul * cov, vec4(float(gx), float(gy), 0.0, 0.0));
}
`

func compileDitherProgram(gl js.Value, fragSrc string) js.Value {
	compile := func(kind, src string) js.Value {
		sh := gl.Call("createShader", gl.Get(kind))
		gl.Call("shaderSource", sh, src)
		gl.Call("compileShader", sh)
		if !gl.Call("getShaderParameter", sh, gl.Get("COMPILE_STATUS")).Truthy() {
			logging.Errorf("nsgo: canvas dither: WebGL: %s", gl.Call("getShaderInfoLog", sh).String())
			gl.Call("deleteShader", sh)
			return js.Null()
		}
		return sh
	}
	vs, fs := compile("VERTEX_SHADER", ditherGLVertex), compile("FRAGMENT_SHADER", fragSrc)
	if vs.IsNull() || fs.IsNull() {
		if !vs.IsNull() {
			gl.Call("deleteShader", vs)
		}
		if !fs.IsNull() {
			gl.Call("deleteShader", fs)
		}
		return js.Null()
	}
	prog := gl.Call("createProgram")
	gl.Call("attachShader", prog, vs)
	gl.Call("attachShader", prog, fs)
	gl.Call("linkProgram", prog)
	gl.Call("deleteShader", vs)
	gl.Call("deleteShader", fs)
	if !gl.Call("getProgramParameter", prog, gl.Get("LINK_STATUS")).Truthy() {
		logging.Errorf("nsgo: canvas dither: WebGL: %s", gl.Call("getProgramInfoLog", prog).String())
		gl.Call("deleteProgram", prog)
		return js.Null()
	}
	return prog
}

func (g *canvasGL) ensureDitherBase() bool {
	d := &g.dither
	if d.baseInited {
		return d.baseReady
	}
	d.baseInited = true
	gl := g.gl
	if gl.IsNull() || gl.IsUndefined() {
		return false
	}
	d.vao = gl.Call("createVertexArray")
	d.fbo = gl.Call("createFramebuffer")
	d.maskTex = gl.Call("createTexture")
	gl.Call("bindTexture", gl.Get("TEXTURE_2D"), d.maskTex)
	nearest(gl)
	for i := range d.rgTex {
		d.rgTex[i].tex = gl.Call("createTexture")
		gl.Call("bindTexture", gl.Get("TEXTURE_2D"), d.rgTex[i].tex)
		nearest(gl)
	}
	gl.Call("bindTexture", gl.Get("TEXTURE_2D"), js.Null())
	d.baseReady = true
	return true
}

func (g *canvasGL) ensureGradProg() bool {
	if !g.ensureDitherBase() {
		return false
	}
	d := &g.dither
	if d.gradInited {
		return d.gradProg.prog.Truthy()
	}
	d.gradInited = true
	gl := g.gl
	gp := compileDitherProgram(gl, ditherGradientFragHead+canvasdither.GLSL(true)+ditherGradientFragBody)
	if gp.IsNull() {
		return false
	}
	loc := func(name string) js.Value { return gl.Call("getUniformLocation", gp, name) }
	d.gradProg = ditherGradProg{
		prog:       gp,
		outSize:    loc("uOutSize"),
		origin:     loc("uOrigin"),
		dithOrigin: loc("uDitherOrigin"),
		kind:       loc("uKind"),
		spread:     loc("uSpread"),
		alpha:      loc("uAlpha"),
		invM0:      loc("uInvM0"),
		invM1:      loc("uInvM1"),
		geom0:      loc("uGeom0"),
		geom1:      loc("uGeom1"),
		stopCount:  loc("uStopCount"),
		stopColor:  loc("uStopColor[0]"),
		stopOffset: loc("uStopOffset[0]"),
	}
	return true
}

func (g *canvasGL) ensureDownProg() bool {
	if !g.ensureDitherBase() {
		return false
	}
	d := &g.dither
	if d.downInited {
		return d.downProg.prog.Truthy()
	}
	d.downInited = true
	gl := g.gl
	dp := compileDitherProgram(gl, ditherDownsampleFrag)
	if dp.IsNull() {
		return false
	}
	loc := func(name string) js.Value { return gl.Call("getUniformLocation", dp, name) }
	d.downProg = ditherDownProg{
		prog:      dp,
		src:       loc("uSrc"),
		srcSize:   loc("uSrcSize"),
		offset:    loc("uOffset"),
		fromAlpha: loc("uFromAlpha"),
	}
	return true
}

func (g *canvasGL) ensureBlurProg() bool {
	if !g.ensureDitherBase() {
		return false
	}
	d := &g.dither
	if d.blurInited {
		return d.blurProg.prog.Truthy()
	}
	d.blurInited = true
	gl := g.gl
	bp := compileDitherProgram(gl, ditherBlurFrag)
	if bp.IsNull() {
		return false
	}
	loc := func(name string) js.Value { return gl.Call("getUniformLocation", bp, name) }
	d.blurProg = ditherBlurProg{
		prog:      bp,
		src:       loc("uSrc"),
		srcSize:   loc("uSrcSize"),
		offset:    loc("uOffset"),
		dir:       loc("uDir"),
		fromAlpha: loc("uFromAlpha"),
		radius:    loc("uRadius"),
		inv2Sig2:  loc("uInv2Sigma2"),
		invSumW:   loc("uInvSumW"),
	}
	return true
}

func (g *canvasGL) ensureShadowProg() bool {
	if !g.ensureDitherBase() {
		return false
	}
	d := &g.dither
	if d.shadowInited {
		return d.shadowProg.prog.Truthy()
	}
	d.shadowInited = true
	gl := g.gl
	sp := compileDitherProgram(gl, ditherShadowFinalFragHead+canvasdither.GLSL(true)+ditherShadowFinalFragBody)
	if sp.IsNull() {
		return false
	}
	loc := func(name string) js.Value { return gl.Call("getUniformLocation", sp, name) }
	d.shadowProg = ditherShadowProg{
		prog:         sp,
		src:          loc("uSrc"),
		srcSize:      loc("uSrcSize"),
		outSize:      loc("uOutSize"),
		dithOrigin:   loc("uDitherOrigin"),
		offset:       loc("uOffset"),
		mode:         loc("uMode"),
		radius:       loc("uRadius"),
		inv2Sig2:     loc("uInv2Sigma2"),
		invSumW:      loc("uInvSumW"),
		invScale:     loc("uInvScale"),
		shadowPremul: loc("uShadowPremul"),
	}
	return true
}

func (d *ditherGL) release(gl js.Value) {
	if !d.baseReady || gl.IsNull() || gl.IsUndefined() {
		return
	}
	for _, p := range []js.Value{d.gradProg.prog, d.downProg.prog, d.blurProg.prog, d.shadowProg.prog} {
		if p.Truthy() {
			gl.Call("deleteProgram", p)
		}
	}
	if d.maskTex.Truthy() {
		gl.Call("deleteTexture", d.maskTex)
	}
	for i := range d.rgTex {
		if d.rgTex[i].tex.Truthy() {
			gl.Call("deleteTexture", d.rgTex[i].tex)
		}
	}
	if d.fbo.Truthy() {
		gl.Call("deleteFramebuffer", d.fbo)
	}
	if d.vao.Truthy() {
		gl.Call("deleteVertexArray", d.vao)
	}
	*d = ditherGL{}
}

func (g *canvasGL) ensureRGTexture(slot, w, h int) js.Value {
	t := &g.dither.rgTex[slot]
	gl := g.gl
	if t.w < w || t.h < h {
		nw, nh := max(t.w, w), max(t.h, h)
		gl.Call("bindTexture", gl.Get("TEXTURE_2D"), t.tex)
		gl.Call("texImage2D", gl.Get("TEXTURE_2D"), 0, gl.Get("RG8"), nw, nh, 0, gl.Get("RG"), gl.Get("UNSIGNED_BYTE"), js.Null())
		t.w, t.h = nw, nh
	}
	return t.tex
}

func (g *canvasGL) ensureCanvasSize(w, h int) (cw, ch int) {
	cw, ch = g.canvas.Get("width").Int(), g.canvas.Get("height").Int()
	if cw < w || ch < h {
		cw, ch = max(cw, w), max(ch, h)
		g.canvas.Set("width", cw)
		g.canvas.Set("height", ch)
	}
	return cw, ch
}

// ditherGradient builds a dithered CanvasPattern for translucent gradient gr
// under alpha over canvas pixel rect r (with global pixel offset ox, oy).
func (s *surface) ditherGradient(ctx js.Value, gr *driver.CanvasGradient, m [6]float64, alpha float64, r goimage.Rectangle, ox, oy int) js.Value {
	invCtx, ok := invertAffine(m)
	if !ok {
		return js.Undefined()
	}
	w, h := r.Dx(), r.Dy()
	if w <= 0 || h <= 0 {
		return js.Undefined()
	}
	if len(gr.Stops) <= maxGLGradientStops {
		if pat := s.ditherGradientGL(ctx, gr, invCtx, alpha, r, ox, oy); pat.Truthy() {
			return pat
		}
	}
	return s.ditherGradientCPU(ctx, gr, invCtx, alpha, r, ox, oy)
}

func (s *surface) ditherGradientGL(ctx js.Value, gr *driver.CanvasGradient, invCtx [6]float64, alpha float64, r goimage.Rectangle, ox, oy int) js.Value {
	g := s.canvasContext()
	if !g.ensureGradProg() {
		return js.Undefined()
	}
	var stackStops [16]driver.GradientStop
	var stops []driver.GradientStop
	if len(gr.Stops) <= len(stackStops) {
		stops = stackStops[:len(gr.Stops)]
		copy(stops, gr.Stops)
	} else {
		stops = slices.Clone(gr.Stops)
	}
	for i := range stops {
		stops[i].Offset = min(max(stops[i].Offset, 0), 1)
	}
	slices.SortStableFunc(stops, func(a, b driver.GradientStop) int {
		if a.Offset < b.Offset {
			return -1
		}
		if a.Offset > b.Offset {
			return 1
		}
		return 0
	})
	// Fold gr.Matrix()⁻¹ into invM (maps canvas pixels -> gradient space).
	invM := invCtx
	if own := gr.Matrix(); own != [6]float32{1, 0, 0, 1, 0, 0} {
		invOwn, ok := invertAffine([6]float64{float64(own[0]), float64(own[1]), float64(own[2]), float64(own[3]), float64(own[4]), float64(own[5])})
		if !ok {
			return js.Undefined()
		}
		invM = composeAffine(invOwn, invM)
	}
	var kind int
	var g0, g1 [4]float64
	f := func(v float32) float64 { return float64(v) }
	switch {
	case gr.Conic:
		kind = 2
		g0 = [4]float64{f(gr.X1), f(gr.Y1), f(gr.Angle) / (2 * math.Pi), 0}
	case gr.Radial:
		kind = 1
		x0, y0, r0 := f(gr.X1), f(gr.Y1), max(f(gr.R1), 0)
		x1, y1, r1 := f(gr.X2), f(gr.Y2), max(f(gr.R2), 0)
		dx, dy, dr := x1-x0, y1-y0, r1-r0
		if dr == 0 && (r0 == 0 || dx == 0 && dy == 0) {
			return js.Undefined()
		}
		a := dx*dx + dy*dy - dr*dr
		invA := 0.0
		if a != 0 {
			invA = 1 / a
		}
		g0 = [4]float64{x0, y0, r0, dr}
		g1 = [4]float64{dx, dy, a, invA}
	default:
		kind = 0
		dx, dy := f(gr.X2)-f(gr.X1), f(gr.Y2)-f(gr.Y1)
		l := dx*dx + dy*dy
		if !(l > 0) {
			return js.Undefined()
		}
		kx, ky, k0 := dx/l, dy/l, -(f(gr.X1)*dx+f(gr.Y1)*dy)/l
		g0 = [4]float64{
			kx*invM[0] + ky*invM[1],
			kx*invM[2] + ky*invM[3],
			kx*invM[4] + ky*invM[5] + k0,
			0,
		}
	}

	w, h := r.Dx(), r.Dy()
	_, ch := g.ensureCanvasSize(w, h)
	gl := g.gl
	p := &g.dither.gradProg

	colors := make([]any, len(stops)*4)
	offsets := make([]any, len(stops))
	for i, st := range stops {
		cr, cg, cb, ca := st.Color.Components()
		colors[4*i+0] = cr
		colors[4*i+1] = cg
		colors[4*i+2] = cb
		colors[4*i+3] = ca
		offsets[i] = float64(st.Offset)
	}

	gl.Call("bindFramebuffer", gl.Get("FRAMEBUFFER"), js.Null())
	gl.Call("bindVertexArray", g.dither.vao)
	gl.Call("disable", gl.Get("BLEND"))
	gl.Call("disable", gl.Get("SCISSOR_TEST"))
	gl.Call("viewport", 0, 0, w, h)
	gl.Call("useProgram", p.prog)
	gl.Call("uniform2i", p.outSize, w, h)
	gl.Call("uniform2i", p.origin, r.Min.X, r.Min.Y)
	gl.Call("uniform2i", p.dithOrigin, r.Min.X+ox, r.Min.Y+oy)
	gl.Call("uniform1i", p.kind, kind)
	gl.Call("uniform1i", p.spread, int(gr.Spread))
	gl.Call("uniform1f", p.alpha, min(alpha, 1))
	gl.Call("uniform4f", p.invM0, invM[0], invM[1], invM[2], invM[3])
	gl.Call("uniform2f", p.invM1, invM[4], invM[5])
	gl.Call("uniform4f", p.geom0, g0[0], g0[1], g0[2], g0[3])
	gl.Call("uniform4f", p.geom1, g1[0], g1[1], g1[2], g1[3])
	gl.Call("uniform1i", p.stopCount, len(stops))
	gl.Call("uniform4fv", p.stopColor, colors)
	gl.Call("uniform1fv", p.stopOffset, offsets)
	gl.Call("drawArrays", gl.Get("TRIANGLES"), 0, 3)
	gl.Call("bindVertexArray", js.Null())

	pat := ctx.Call("createPattern", g.canvas, "no-repeat")
	if !pat.Truthy() {
		return js.Undefined()
	}
	// Pattern pixel (0, ch-h) lands at canvas pixel (r.Min.X, r.Min.Y).
	patM := composeAffine(invCtx, [6]float64{1, 0, 0, 1, float64(r.Min.X), float64(r.Min.Y - (ch - h))})
	pat.Call("setTransform", map[string]any{
		"a": patM[0], "b": patM[1], "c": patM[2], "d": patM[3], "e": patM[4], "f": patM[5],
	})
	return pat
}

func (s *surface) ditherGradientCPU(ctx js.Value, gr *driver.CanvasGradient, invCtx [6]float64, alpha float64, r goimage.Rectangle, ox, oy int) js.Value {
	// Shift invCtx so canvasdither evaluates at global pixel coordinates (x+ox, y+oy).
	shifted := composeAffine(invCtx, [6]float64{1, 0, 0, 1, float64(-ox), float64(-oy)})
	dg := canvasdither.NewGradient(gr, shifted, alpha)
	if dg == nil {
		return js.Undefined()
	}
	w, h := r.Dx(), r.Dy()
	pix := make([]byte, 4*w*h)
	dg.Draw(pix, 4*w, r.Add(goimage.Pt(ox, oy)))
	scratch := s.scratchDitherCanvas(w, h)
	if !writePremulBGRA(scratch, pix, w, h) {
		return js.Undefined()
	}
	pat := ctx.Call("createPattern", scratch, "no-repeat")
	if !pat.Truthy() {
		return js.Undefined()
	}
	patM := composeAffine(invCtx, [6]float64{1, 0, 0, 1, float64(r.Min.X), float64(r.Min.Y)})
	pat.Call("setTransform", map[string]any{
		"a": patM[0], "b": patM[1], "c": patM[2], "d": patM[3], "e": patM[4], "f": patM[5],
	})
	return pat
}

// ditherShadow blurs maskCanvas (covering canvas pixels area) by sigma pixels,
// colors it with c, dithers at global canvas pixels (offset by ox, oy), and
// draws the result over out onto ctx.
func (s *surface) ditherShadow(ctx, maskCanvas js.Value, area, out goimage.Rectangle, sigma float64, c driver.Color, ox, oy int) bool {
	if s.ditherShadowGL(ctx, maskCanvas, area, out, sigma, c, ox, oy) {
		return true
	}
	return s.ditherShadowCPU(ctx, maskCanvas, area, out, sigma, c, ox, oy)
}

func gaussianInvSumW(radius int, inv2Sig2 float64) float64 {
	sum := 1.0
	for k := 1; k <= radius; k++ {
		sum += 2 * math.Exp(-float64(k*k)*inv2Sig2)
	}
	return 1 / sum
}

func (s *surface) ditherShadowGL(ctx, maskCanvas js.Value, area, out goimage.Rectangle, sigma float64, c driver.Color, ox, oy int) bool {
	g := s.canvasContext()
	scale, sigmaBlur, radius, _ := canvas2d.ShadowBlurPlan(sigma)
	if !g.ensureShadowProg() {
		return false
	}
	if radius > 0 && !g.ensureBlurProg() {
		return false
	}
	if scale > 1 && !g.ensureDownProg() {
		return false
	}
	gl := g.gl
	mw, mh := area.Dx(), area.Dy()
	outW, outH := out.Dx(), out.Dy()
	if mw <= 0 || mh <= 0 || outW <= 0 || outH <= 0 {
		return true
	}
	cr, cg, cb, ca := c.Components()
	pr, pg, pb, pa := cr*ca, cg*ca, cb*ca, ca

	// Upload the 2D mask canvas directly to maskTex on the GPU (no getImageData).
	gl.Call("activeTexture", gl.Get("TEXTURE0"))
	gl.Call("bindTexture", gl.Get("TEXTURE_2D"), g.dither.maskTex)
	gl.Call("pixelStorei", gl.Get("UNPACK_PREMULTIPLY_ALPHA_WEBGL"), false)
	gl.Call("pixelStorei", gl.Get("UNPACK_FLIP_Y_WEBGL"), false)
	gl.Call("texImage2D", gl.Get("TEXTURE_2D"), 0, gl.Get("RGBA"), gl.Get("RGBA"), gl.Get("UNSIGNED_BYTE"), maskCanvas)

	gl.Call("bindVertexArray", g.dither.vao)
	gl.Call("disable", gl.Get("BLEND"))
	gl.Call("disable", gl.Get("SCISSOR_TEST"))

	_, ch := g.ensureCanvasSize(outW, outH)

	switch {
	case radius == 0:
		// Hard shadow (sigma < 0.5): direct single pass from maskTex to g.canvas.
		gl.Call("bindFramebuffer", gl.Get("FRAMEBUFFER"), js.Null())
		gl.Call("bindTexture", gl.Get("TEXTURE_2D"), g.dither.maskTex)
		gl.Call("viewport", 0, 0, outW, outH)
		sp := &g.dither.shadowProg
		gl.Call("useProgram", sp.prog)
		gl.Call("uniform1i", sp.src, 0)
		gl.Call("uniform2i", sp.srcSize, mw, mh)
		gl.Call("uniform2i", sp.outSize, outW, outH)
		gl.Call("uniform2i", sp.dithOrigin, out.Min.X+ox, out.Min.Y+oy)
		gl.Call("uniform2i", sp.offset, out.Min.X-area.Min.X, out.Min.Y-area.Min.Y)
		gl.Call("uniform1i", sp.mode, 0)
		gl.Call("uniform4f", sp.shadowPremul, pr, pg, pb, pa)
		gl.Call("drawArrays", gl.Get("TRIANGLES"), 0, 3)

	case scale == 1:
		// Small/medium sigma (< 12): full-res H-blur into RG8, then fused V-blur + dither to g.canvas.
		inv2Sig2 := 0.5 / (sigmaBlur * sigmaBlur)
		invSumW := gaussianInvSumW(radius, inv2Sig2)
		tmpTex := g.ensureRGTexture(0, outW, mh)
		gl.Call("bindFramebuffer", gl.Get("FRAMEBUFFER"), g.dither.fbo)
		gl.Call("framebufferTexture2D", gl.Get("FRAMEBUFFER"), gl.Get("COLOR_ATTACHMENT0"), gl.Get("TEXTURE_2D"), tmpTex, 0)
		gl.Call("bindTexture", gl.Get("TEXTURE_2D"), g.dither.maskTex)
		gl.Call("viewport", 0, 0, outW, mh)
		bp := &g.dither.blurProg
		gl.Call("useProgram", bp.prog)
		gl.Call("uniform1i", bp.src, 0)
		gl.Call("uniform2i", bp.srcSize, mw, mh)
		gl.Call("uniform2i", bp.offset, out.Min.X-area.Min.X, 0)
		gl.Call("uniform2i", bp.dir, 1, 0)
		gl.Call("uniform1i", bp.fromAlpha, 1)
		gl.Call("uniform1i", bp.radius, radius)
		gl.Call("uniform1f", bp.inv2Sig2, inv2Sig2)
		gl.Call("uniform1f", bp.invSumW, invSumW)
		gl.Call("drawArrays", gl.Get("TRIANGLES"), 0, 3)

		gl.Call("bindFramebuffer", gl.Get("FRAMEBUFFER"), js.Null())
		gl.Call("bindTexture", gl.Get("TEXTURE_2D"), tmpTex)
		gl.Call("viewport", 0, 0, outW, outH)
		sp := &g.dither.shadowProg
		gl.Call("useProgram", sp.prog)
		gl.Call("uniform1i", sp.src, 0)
		gl.Call("uniform2i", sp.srcSize, outW, mh)
		gl.Call("uniform2i", sp.outSize, outW, outH)
		gl.Call("uniform2i", sp.dithOrigin, out.Min.X+ox, out.Min.Y+oy)
		gl.Call("uniform2i", sp.offset, 0, out.Min.Y-area.Min.Y)
		gl.Call("uniform1i", sp.mode, 1)
		gl.Call("uniform1i", sp.radius, radius)
		gl.Call("uniform1f", sp.inv2Sig2, inv2Sig2)
		gl.Call("uniform1f", sp.invSumW, invSumW)
		gl.Call("uniform4f", sp.shadowPremul, pr, pg, pb, pa)
		gl.Call("drawArrays", gl.Get("TRIANGLES"), 0, 3)

	default:
		// Large sigma (>= 12): globally aligned 2x pyramid downsample, 2-pass
		// Gaussian blur at scale S, then C^2 cubic B-spline upsample + dither.
		gxMin := floorDiv(area.Min.X+ox, scale)
		gyMin := floorDiv(area.Min.Y+oy, scale)
		gxMax := ceilDiv(area.Max.X+ox, scale)
		gyMax := ceilDiv(area.Max.Y+oy, scale)
		gw, gh := gxMax-gxMin, gyMax-gyMin
		if gw <= 0 || gh <= 0 {
			gl.Call("bindVertexArray", js.Null())
			return true
		}

		// Step 1: repeated 2x box downsamples from maskTex -> RG8 pyramid.
		gl.Call("bindFramebuffer", gl.Get("FRAMEBUFFER"), g.dither.fbo)
		dp := &g.dither.downProg
		gl.Call("useProgram", dp.prog)
		gl.Call("uniform1i", dp.src, 0)

		srcTex := g.dither.maskTex
		srcW, srcH := mw, mh
		curSlot := 0
		for step := scale / 2; step >= 1; step /= 2 {
			dstW, dstH := gw*step, gh*step
			dstTex := g.ensureRGTexture(curSlot, dstW, dstH)
			gl.Call("framebufferTexture2D", gl.Get("FRAMEBUFFER"), gl.Get("COLOR_ATTACHMENT0"), gl.Get("TEXTURE_2D"), dstTex, 0)
			gl.Call("bindTexture", gl.Get("TEXTURE_2D"), srcTex)
			gl.Call("viewport", 0, 0, dstW, dstH)
			gl.Call("uniform2i", dp.srcSize, srcW, srcH)
			if step == scale/2 {
				gl.Call("uniform2i", dp.offset, gxMin*scale-(area.Min.X+ox), gyMin*scale-(area.Min.Y+oy))
				gl.Call("uniform1i", dp.fromAlpha, 1)
			} else {
				gl.Call("uniform2i", dp.offset, 0, 0)
				gl.Call("uniform1i", dp.fromAlpha, 0)
			}
			gl.Call("drawArrays", gl.Get("TRIANGLES"), 0, 3)
			srcTex = dstTex
			srcW, srcH = dstW, dstH
			curSlot ^= 1
		}

		// Step 2: H-blur and V-blur on the downsampled grid covering out's B-spline support.
		outGxMin := floorDiv(out.Min.X+ox, scale) - 2
		outGyMin := floorDiv(out.Min.Y+oy, scale) - 2
		outGxMax := floorDiv(out.Max.X-1+ox, scale) + 3
		outGyMax := floorDiv(out.Max.Y-1+oy, scale) + 3
		bw, bh := outGxMax-outGxMin, outGyMax-outGyMin

		inv2Sig2 := 0.5 / (sigmaBlur * sigmaBlur)
		invSumW := gaussianInvSumW(radius, inv2Sig2)
		bp := &g.dither.blurProg
		gl.Call("useProgram", bp.prog)
		gl.Call("uniform1i", bp.src, 0)
		gl.Call("uniform1i", bp.fromAlpha, 0)
		gl.Call("uniform1i", bp.radius, radius)
		gl.Call("uniform1f", bp.inv2Sig2, inv2Sig2)
		gl.Call("uniform1f", bp.invSumW, invSumW)

		hTex := g.ensureRGTexture(curSlot, bw, gh)
		gl.Call("framebufferTexture2D", gl.Get("FRAMEBUFFER"), gl.Get("COLOR_ATTACHMENT0"), gl.Get("TEXTURE_2D"), hTex, 0)
		gl.Call("bindTexture", gl.Get("TEXTURE_2D"), srcTex)
		gl.Call("viewport", 0, 0, bw, gh)
		gl.Call("uniform2i", bp.srcSize, gw, gh)
		gl.Call("uniform2i", bp.offset, outGxMin-gxMin, 0)
		gl.Call("uniform2i", bp.dir, 1, 0)
		gl.Call("drawArrays", gl.Get("TRIANGLES"), 0, 3)

		curSlot ^= 1
		vTex := g.ensureRGTexture(curSlot, bw, bh)
		gl.Call("framebufferTexture2D", gl.Get("FRAMEBUFFER"), gl.Get("COLOR_ATTACHMENT0"), gl.Get("TEXTURE_2D"), vTex, 0)
		gl.Call("bindTexture", gl.Get("TEXTURE_2D"), hTex)
		gl.Call("viewport", 0, 0, bw, bh)
		gl.Call("uniform2i", bp.srcSize, bw, gh)
		gl.Call("uniform2i", bp.offset, 0, outGyMin-gyMin)
		gl.Call("uniform2i", bp.dir, 0, 1)
		gl.Call("drawArrays", gl.Get("TRIANGLES"), 0, 3)

		// Step 3: full-res cubic B-spline upsample + shadow color + Bayer dither.
		gl.Call("bindFramebuffer", gl.Get("FRAMEBUFFER"), js.Null())
		gl.Call("bindTexture", gl.Get("TEXTURE_2D"), vTex)
		gl.Call("viewport", 0, 0, outW, outH)
		sp := &g.dither.shadowProg
		gl.Call("useProgram", sp.prog)
		gl.Call("uniform1i", sp.src, 0)
		gl.Call("uniform2i", sp.srcSize, bw, bh)
		gl.Call("uniform2i", sp.outSize, outW, outH)
		gl.Call("uniform2i", sp.dithOrigin, out.Min.X+ox, out.Min.Y+oy)
		gl.Call("uniform2i", sp.offset, outGxMin, outGyMin)
		gl.Call("uniform1i", sp.mode, 2)
		gl.Call("uniform1f", sp.invScale, 1.0/float64(scale))
		gl.Call("uniform4f", sp.shadowPremul, pr, pg, pb, pa)
		gl.Call("drawArrays", gl.Get("TRIANGLES"), 0, 3)
	}

	gl.Call("bindFramebuffer", gl.Get("FRAMEBUFFER"), js.Null())
	gl.Call("bindTexture", gl.Get("TEXTURE_2D"), js.Null())
	gl.Call("bindVertexArray", js.Null())

	ctx.Call("drawImage", g.canvas, 0, ch-outH, outW, outH, out.Min.X, out.Min.Y, outW, outH)
	return true
}

func (s *surface) ditherShadowCPU(ctx, maskCanvas js.Value, area, out goimage.Rectangle, sigma float64, c driver.Color, ox, oy int) bool {
	maskCtx := maskCanvas.Call("getContext", "2d")
	if !maskCtx.Truthy() || maskCtx.Get("getImageData").Type() != js.TypeFunction {
		return false
	}
	mw, mh := area.Dx(), area.Dy()
	raw := maskCtx.Call("getImageData", 0, 0, mw, mh).Get("data")
	rgba := make([]byte, 4*mw*mh)
	js.CopyBytesToGo(rgba, js.Global().Get("Uint8Array").New(raw.Get("buffer"), raw.Get("byteOffset"), raw.Get("byteLength")))

	shift := goimage.Pt(ox, oy)
	mask := goimage.NewAlpha(area.Add(shift))
	for i := range mask.Pix {
		mask.Pix[i] = rgba[4*i+3]
	}
	pix, at := canvasdither.Shadow(mask, sigma, c, out.Add(shift))
	if at.Empty() {
		return true
	}
	at = at.Sub(shift)
	w, h := at.Dx(), at.Dy()
	scratch := s.scratchDitherCanvas(w, h)
	if !writePremulBGRA(scratch, pix, w, h) {
		return false
	}
	ctx.Call("drawImage", scratch, 0, 0, w, h, at.Min.X, at.Min.Y, w, h)
	return true
}

func (s *surface) scratchDitherCanvas(w, h int) js.Value {
	if !s.ditherCanvas.Truthy() {
		s.ditherCanvas = s.doc.Call("createElement", "canvas")
	}
	if s.ditherCanvas.Get("width").Int() != w || s.ditherCanvas.Get("height").Int() != h {
		s.ditherCanvas.Set("width", w)
		s.ditherCanvas.Set("height", h)
	}
	return s.ditherCanvas
}

// writePremulBGRA converts premultiplied BGRA bytes from canvasdither to
// straight RGBA ImageData on canvas.
func writePremulBGRA(canvas js.Value, bgra []byte, w, h int) bool {
	ctx := canvas.Call("getContext", "2d")
	if !ctx.Truthy() || ctx.Get("createImageData").Type() != js.TypeFunction || ctx.Get("putImageData").Type() != js.TypeFunction {
		return false
	}
	n := 4 * w * h
	straight := make([]byte, n)
	for i := 0; i < n; i += 4 {
		a := uint32(bgra[i+3])
		straight[i+3] = byte(a)
		if a == 0 {
			continue
		}
		if a == 255 {
			straight[i+0] = bgra[i+2]
			straight[i+1] = bgra[i+1]
			straight[i+2] = bgra[i+0]
			continue
		}
		straight[i+0] = byte(min((uint32(bgra[i+2])*255+a/2)/a, 255))
		straight[i+1] = byte(min((uint32(bgra[i+1])*255+a/2)/a, 255))
		straight[i+2] = byte(min((uint32(bgra[i+0])*255+a/2)/a, 255))
	}
	data := ctx.Call("createImageData", w, h)
	buf := data.Get("data")
	js.CopyBytesToJS(js.Global().Get("Uint8Array").New(buf.Get("buffer"), buf.Get("byteOffset"), buf.Get("byteLength")), straight)
	ctx.Call("putImageData", data, 0, 0)
	return true
}

func invertAffine(m [6]float64) ([6]float64, bool) {
	det := m[0]*m[3] - m[1]*m[2]
	if det == 0 || math.IsNaN(det) || math.IsInf(det, 0) {
		return [6]float64{}, false
	}
	inv := 1 / det
	return [6]float64{
		m[3] * inv,
		-m[1] * inv,
		-m[2] * inv,
		m[0] * inv,
		(m[2]*m[5] - m[3]*m[4]) * inv,
		(m[1]*m[4] - m[0]*m[5]) * inv,
	}, true
}

func composeAffine(m, n [6]float64) [6]float64 {
	return [6]float64{
		m[0]*n[0] + m[2]*n[1], m[1]*n[0] + m[3]*n[1],
		m[0]*n[2] + m[2]*n[3], m[1]*n[2] + m[3]*n[3],
		m[0]*n[4] + m[2]*n[5] + m[4], m[1]*n[4] + m[3]*n[5] + m[5],
	}
}

func floorDiv(a, b int) int {
	q := a / b
	if a < 0 && a%b != 0 {
		q--
	}
	return q
}

func ceilDiv(a, b int) int {
	return -floorDiv(-a, b)
}
