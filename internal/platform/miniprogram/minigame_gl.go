//go:build js && wasm && nsgominigame && !nsgo_noshader

package miniprogram

import (
	"errors"
	"fmt"
	goimage "image"
	"math"
	"strconv"
	"strings"
	"syscall/js"
	"unsafe"

	"github.com/nsgo-dev/nsgo/internal/driver"
	"github.com/nsgo-dev/nsgo/internal/logging"
	"github.com/nsgo-dev/nsgo/internal/platform/canvasshade"
	"github.com/nsgo-dev/nsgo/internal/platform/webgl"
	"github.com/nsgo-dev/nsgo/internal/shaderir"
	"github.com/nsgo-dev/nsgo/internal/shaderir/glsl"
)

// A mini game built with shaders (without nsgo_noshader: nsgo build drops that tag when the app compiles shaders or links package gpu) draws through the screen's WebGL 2 context. A canvas holds one kind of context, so the screen is WebGL's and the views' 2D drawing goes on an offscreen 2D canvas of the screen's size, which WebGL takes as a texture (texImage2D from a canvas, the documented stand-in for wx's wxBindCanvasTexture) and draws over the screen.
//
// A shader view, a GPU view or an effect stands among the views, so the painter walks them once per run of 2D drawing between two such items (screen.go's segments): each walk paints its run onto the 2D canvas, which is drawn onto the screen, then GL draws the item that ends the run at its place, its clip's box and its alpha. A shader view renders its program into a framebuffer of its own, a GPU view runs package webgl's backend with that framebuffer as its swapchain, its 4x one, if it asks for 4 samples, the backend's own, and an effect renders its program over a picture of its children painted on a 2D canvas of their own; each is then drawn onto the screen through its view's transform. A canvas's shaded op (canvasshade) is rendered the same way and read back onto the canvas's 2D context, so it stays under what the drawing draws after it.
//
// Each run's drawing is kept in a texture of its own, so a frame where only GL's pictures changed (a GPU view's frame, a shader's animated lanes) draws the runs and the items again without walking the views or uploading anything.
//
// The friend ranking's shared canvas may be drawn onto the screen canvas only, or taken as a WebGL texture (WeChat's open data guide), never drawn onto an offscreen 2D canvas, so a ranking view is a GL item too: its shared canvas is uploaded each time it is drawn, as it changes on its own, and drawn fitted in its box. The 2D canvases (the layer and the effects' pictures) are marked offscreen, so the 2D path never draws it there.
//
// Transitions, screen and navigation shaders, a picture of the backdrop and the context's loss are not drawn or handled: the views show as they are.

// screenAttributes are the screen context's attributes: premultiplied as the 2D canvas it stands in for, no depth or stencil buffer of its own (a GPU view has its own), and its pixels kept between the frames a game draws nothing new in.
var screenAttributes = map[string]any{"alpha": true, "premultipliedAlpha": true, "antialias": false, "depth": false, "stencil": false, "preserveDrawingBuffer": true}

// screenWebGL draws a mini game's screen through WebGL 2.
type screenWebGL struct {
	gm *game
	gl js.Value
	// layer is the 2D canvas the views are painted on.
	layer         js.Value
	width, height int
	// segments are what the last walk of the views drew, one per run of 2D drawing: the texture its drawing was uploaded to and the GL item that ends it. A frame where only GL's pictures changed (a GPU view's frame, a shader's animated lanes) draws them again (replay) without walking the views or uploading their 2D drawing.
	segments []glSegment
	blit     blitProgram
	views    map[*view]*glView
	// textures are the loaded images shaders read, by ImageSource.Key, and pixels those of images of pixels, by the core's copy, each with the pass that drew it last.
	textures map[any]*passTexture
	pixels   map[*goimage.RGBA]*passTexture
	pass     uint64
	// canvas draws canvases' shaded ops.
	canvas *canvasShading
	// ranking is the texture the friend ranking's shared canvas is uploaded to, undefined until one is drawn.
	ranking js.Value
	// fencesHeld counts the handlers blocking the event loop on the engine, during which GPU frames complete as they are submitted (holdFences).
	fencesHeld int
}

type glTexture struct {
	tex  js.Value
	w, h float64
}

// passTexture is a texture with the pass that read it last, which the pass's end keeps.
type passTexture struct {
	glTexture
	used uint64
}

// glSegment is a run of 2D drawing a walk drew: tex holds its drawing where drew is set, and item is the GL item that ends it, none for the last.
type glSegment struct {
	tex  js.Value
	drew bool
	item glItem
}

// maxImageTextures bounds the loaded images' textures kept past the pass that read them, as the image cache's 64 sources.
const maxImageTextures = 64

// glTarget is a framebuffer drawn into and the texture it holds, w × h pixels, with depth where a GPU view asks for it.
type glTarget struct {
	fbo, tex, depth js.Value
	w, h            int
	format          driver.GPUTextureFormat
}

// glView is a view's WebGL state: a shader view's or an effect's program, the target it renders into and an effect's picture, or a GPU view's device.
type glView struct {
	shader *driver.Shader
	// program is what prog was linked from; prog is nil when it failed.
	program *driver.ShaderProgram
	prog    *glProgram
	target  glTarget
	// picture is the 2D canvas an effect's children are painted on, and pictureTex its texture.
	picture       *jsScreen
	pictureCanvas js.Value
	pictureTex    js.Value
	gpu           *glGPU
}

// glGPU is a GPU view's device: its controller, its backend once it initialized, whether it waits to, and its frames the GPU has yet to finish.
type glGPU struct {
	ctrl    *webgl.Controller
	backend *webgl.Backend
	due     bool
	fences  webgl.FrameFences
}

// glProgram is a shader's program linked for a shader view or an effect, with its uniform block.
type glProgram struct {
	prog, ubo, height js.Value
	offsets           []int
	types             []shaderir.BasicType
	textures          int
	lanes             []float64
	buf               []byte
	bytes             js.Value
}

// blitProgram draws a texture over a box, its corners at a matrix's, at an alpha.
type blitProgram struct {
	prog, vao, matrix, uv, alpha js.Value
}

const blitVertex = `#version 300 es
uniform mat3 uMatrix;
uniform vec4 uUV;
out vec2 vUV;

void main() {
	vec2 at = vec2(float(gl_VertexID & 1), float(gl_VertexID >> 1));
	vUV = mix(uUV.xy, uUV.zw, at);
	gl_Position = vec4((uMatrix * vec3(at, 1.0)).xy, 0.0, 1.0);
}
`

const blitFragment = `#version 300 es
precision mediump float;
uniform sampler2D uTexture;
uniform float uAlpha;
in vec2 vUV;
out vec4 color;

void main() {
	color = texture(uTexture, vUV) * uAlpha;
}
`

// shaderVertex and shaderMain wrap a shader view's program as the web's shader views do (internal/platform/web/shader.go): one triangle over the target, the position counting down from its top.
const shaderVertex = `#version 300 es
void main() {
	vec2 uv = vec2(float((gl_VertexID << 1) & 2), float(gl_VertexID & 2));
	gl_Position = vec4(uv * 2.0 - 1.0, 0.0, 1.0);
}
`

const shaderMain = `
uniform float nsgoHeight;
out vec4 nsgoColor;

void main() {
	vec2 p = vec2(gl_FragCoord.x, nsgoHeight - gl_FragCoord.y);
	nsgoColor = nsgoShader(vec4(p, gl_FragCoord.z, 1.0), p / U1);
}
`

// maxTarget bounds a shader's target and an effect's picture on each side, in pixels.
const maxTarget = 4096

// openGL takes the screen's WebGL 2 context and reports whether the game draws through it; where the host has none that works the screen stays a 2D canvas and GPU views are unsupported.
func (gm *game) openGL() bool {
	if !gm.screen.Truthy() || !gm.api.Truthy() {
		return false
	}
	// A canvas keeps the first kind of context it gives, so the screen takes WebGL's only once a canvas of its own shows that it works. The runtime tries it before Go starts in a game built with shaders, as its loader paints the screen meanwhile and must take the context Go will draw with (minigame.js webGL2), and Go follows its verdict: true, or why not.
	var err error
	switch verdict := gm.bridge.Get("webgl2"); verdict.Type() {
	case js.TypeBoolean:
		if !verdict.Bool() {
			err = errors.New("the runtime draws the screen in 2D")
		}
	case js.TypeString:
		err = errors.New(verdict.String())
	default:
		err = gm.probeWebGL2()
	}
	if err != nil {
		logging.Errorf("nsgo: the screen draws in 2D, without shader or GPU views: %v", err)
		return false
	}
	gl := gm.screen.Call("getContext", "webgl2", screenAttributes)
	if !gl.Truthy() {
		return false
	}
	sg := &screenWebGL{gm: gm, gl: gl, views: map[*view]*glView{}, textures: map[any]*passTexture{}, pixels: map[*goimage.RGBA]*passTexture{}}
	if !sg.linkBlit() {
		// The probe linked this program, so the screen's context differs from the probe's; it is WebGL's now, and nothing can draw on it.
		logging.Errorf("nsgo: the screen's WebGL 2 context does not link the program that draws on it")
	}
	sg.layer = gm.api.Call("createOffscreenCanvas", map[string]any{"type": "2d", "width": 1, "height": 1})
	// The layer is offscreen, which the friend ranking's shared canvas may not be drawn onto: GL draws the ranking (glRanking).
	gm.canvas = &jsScreen{ctx: sg.layer.Call("getContext", "2d"), api: gm.api, offscreen: true}
	gm.gl = sg
	gm.m.gl = sg.item
	return true
}

// probeWebGL2 tries WebGL 2 on a canvas of its own, which createCanvas makes offscreen after the screen: the host must give it a webgl2 context that says it is WebGL 2 and links the program the screen draws with. A host may answer webgl2 with a context that does neither, as WeChat on iOS outside its high-performance modes is reported to. The probe's context is let go after.
func (gm *game) probeWebGL2() error {
	api := gm.api
	if api.Get("createCanvas").Type() != js.TypeFunction {
		return errors.New("the host makes no canvas to try WebGL 2 on")
	}
	var probeErr error
	err := jsError(func() {
		canvas := api.Call("createCanvas")
		if !canvas.Truthy() {
			probeErr = errors.New("the host made no canvas to try WebGL 2 on")
			return
		}
		canvas.Set("width", 1)
		canvas.Set("height", 1)
		gl := canvas.Call("getContext", "webgl2", screenAttributes)
		if !gl.Truthy() {
			probeErr = errors.New("the host has no WebGL 2")
			return
		}
		defer func() {
			if ext := gl.Call("getExtension", "WEBGL_lose_context"); ext.Truthy() {
				ext.Call("loseContext")
			}
		}()
		if version := gl.Call("getParameter", gl.Get("VERSION")); version.Type() != js.TypeString || !strings.Contains(version.String(), "WebGL 2") {
			probeErr = fmt.Errorf("the host's webgl2 context is %s", version.String())
			return
		}
		probe := &screenWebGL{gm: gm, gl: gl}
		if !probe.linkBlit() {
			probeErr = errors.New("the host's WebGL 2 does not link the program the screen draws with")
			return
		}
		gl.Call("deleteVertexArray", probe.blit.vao)
		gl.Call("deleteProgram", probe.blit.prog)
	})
	if err != nil {
		return err
	}
	return probeErr
}

// invalidateGL has the next frame draw GL's pictures again, over the views' 2D drawing as the screen last painted it.
func (gm *game) invalidateGL() {
	gm.dirty = true
	gm.m.startTicking()
}

// EnableCanvasShaders implements driver.CanvasShaderEnabler: canvases draw their shaded ops through the screen's context.
func (gm *game) EnableCanvasShaders() {
	if gm.gl != nil && gm.shade == nil {
		gm.shade = gm.gl.shadeCanvas
	}
}

// SubmitGPU runs a GPU view's frame on its backend and paints the screen again. The frame completes (gpu.FrameFence) once the GPU has finished it, or at once if no view took it.
func (gm *game) SubmitGPU(frame driver.GPUFrame) {
	complete := frame.OnComplete
	frame.OnComplete = nil
	taken := gm.runGPU(frame)
	switch {
	case complete == nil:
	case taken != nil && gm.gl.fencesHeld == 0:
		taken.fences.Add(gm.gl.gl, complete)
	default:
		complete()
	}
}

// runGPU runs frame on its view's backend and returns the view's device, nil if no view took the frame.
func (gm *game) runGPU(frame driver.GPUFrame) *glGPU {
	if gm.gl == nil {
		return nil
	}
	v := gm.m.view(frame.ViewID)
	g := gm.gl.views[v]
	if v == nil || g == nil || g.gpu == nil || g.gpu.backend == nil || !g.gpu.ctrl.AcceptFrame(frame) {
		return nil
	}
	g.gpu.backend.Submit(frame)
	gm.invalidateGL()
	return g.gpu
}

// holdFences completes every GPU frame still waiting and, until the returned release runs, every frame as it is submitted. A handler that blocks the event loop on the engine holds them: the engine may be waiting in gpu.Device.BeginFrame on a frame's fence, which only the event loop could complete.
func (gm *game) holdFences() (release func()) {
	sg := gm.gl
	if sg == nil {
		return func() {}
	}
	sg.fencesHeld++
	for _, g := range sg.views {
		if g.gpu != nil {
			g.gpu.fences.Finish()
		}
	}
	return func() { sg.fencesHeld-- }
}

// ratio is the screen's pixels per point.
func (gm *game) ratio() float64 {
	if r := float64(gm.env.PixelRatio); r > 0 {
		return r
	}
	return 2
}

// stepGL runs in each frame: it paints again for shader lanes animated nodes moved, and sizes and starts the GPU views.
func (gm *game) stepGL() {
	sg := gm.gl
	if sg == nil {
		return
	}
	gm.m.animator.ChangedShaders(func(driver.NodeID) { gm.invalidateGL() })
	for v, g := range sg.views {
		if g.gpu != nil {
			sg.syncGPU(v, g.gpu)
		}
	}
}

// paintGL paints the screen through WebGL, one walk of the views per segment; where redraw is false and the screen kept its size, it draws the segments the last walk drew again instead, GL's pictures as they are now. It reports false where the game draws in 2D.
func (gm *game) paintGL(background driver.Color, redraw bool) bool {
	sg := gm.gl
	if sg == nil {
		return false
	}
	width, height := gm.canvas.width, gm.canvas.height
	if !redraw && len(sg.segments) > 0 && sg.width == width && sg.height == height {
		sg.begin(width, height)
		for i := range sg.segments {
			seg := &sg.segments[i]
			if seg.drew {
				sg.blitLayer(seg.tex)
			}
			if seg.item.v != nil {
				sg.draw(seg.item, false)
			}
		}
		gm.painter.animating = false
		gm.painter.waiting = gm.painter.waiting[:0]
		sg.endPass()
		return true
	}
	sg.begin(width, height)
	gm.painter.gl = sg
	animating := false
	var waiting []driver.NodeID
	for segment := 0; ; segment++ {
		gm.painter.segment = segment
		gm.painter.paint(gm.m.viewport, background)
		animating = animating || gm.painter.animating
		waiting = append(waiting, gm.painter.waiting...)
		if segment == len(sg.segments) {
			sg.segments = append(sg.segments, glSegment{tex: js.Undefined()})
		}
		seg := &sg.segments[segment]
		sg.flush(seg)
		seg.item = gm.painter.item
		if seg.item.v == nil {
			for _, rest := range sg.segments[segment+1:] {
				if !rest.tex.IsUndefined() {
					sg.gl.Call("deleteTexture", rest.tex)
				}
			}
			sg.segments = sg.segments[:segment+1]
			break
		}
		sg.draw(seg.item, true)
	}
	gm.painter.animating = animating
	gm.painter.waiting = append(gm.painter.waiting[:0], waiting...)
	sg.endPass()
	return true
}

// item takes the mounter's shader and GPU items, and forgets a view deleted.
func (sg *screenWebGL) item(v *view, it *driver.MountItem) bool {
	switch it.Kind {
	case driver.ItemDelete:
		sg.release(v)
	case driver.ItemShader:
		sh := it.Shader()
		if sh == nil || sh.Program == nil || (sh.Role != driver.ShaderFill && sh.Role != driver.ShaderEffect) {
			// Transitions and screen shaders show the views as they are.
			if g := sg.views[v]; g != nil {
				g.shader = nil
			}
		} else {
			sg.view(v).shader = sh
			sg.gm.m.animator.BindShader(v.id, sh.Nodes)
		}
		sg.gm.invalidate()
	case driver.ItemShaderInput, driver.ItemShaderTransition:
		sg.gm.invalidate()
	case driver.ItemGPU:
		if v.kind != driver.KindGPU || it.GPU() == nil {
			return true
		}
		g := sg.view(v)
		if g.gpu == nil {
			g.gpu = &glGPU{ctrl: webgl.NewController(v.id)}
		}
		g.gpu.ctrl.Configure(*it.GPU())
		if g.gpu.ctrl.State == webgl.StateUninitialized {
			g.gpu.due = true
		}
		sg.gm.m.startTicking()
	default:
		return false
	}
	return true
}

func (sg *screenWebGL) view(v *view) *glView {
	g := sg.views[v]
	if g == nil {
		g = &glView{}
		sg.views[v] = g
	}
	return g
}

// kind is how GL draws v: a shader view's fill or a ready GPU view, an effect over its children, the friend ranking, or not at all, as when its program does not link.
func (sg *screenWebGL) kind(v *view) glKind {
	if v.image != nil && v.image.Source.URI == driver.MiniProgramRankingURI {
		return glRanking
	}
	g := sg.views[v]
	switch {
	case g == nil:
		return glNone
	case g.gpu != nil:
		if g.gpu.backend != nil {
			return glFill
		}
	case g.shader == nil || g.program == g.shader.Program && g.prog == nil:
	case g.shader.Role == driver.ShaderFill && v.kind == driver.KindShader:
		return glFill
	case g.shader.Role == driver.ShaderEffect:
		return glEffect
	}
	return glNone
}

// picture returns the cleared 2D canvas v's effect draws its children from, the box of w × h points and the effect's overflow around it, with the transform from its points to its pixels.
func (sg *screenWebGL) picture(v *view, w, h float64) (screenContext, affine, bool) {
	g := sg.views[v]
	if g == nil || g.shader == nil {
		return nil, affine{}, false
	}
	ov := g.shader.Overflow
	tw, th := w+2*ov, h+2*ov
	ratio := sg.gm.ratio()
	pw, ph := int(math.Min(math.Ceil(tw*ratio), maxTarget)), int(math.Min(math.Ceil(th*ratio), maxTarget))
	if pw <= 0 || ph <= 0 {
		return nil, affine{}, false
	}
	if g.picture == nil {
		g.pictureCanvas = sg.gm.api.Call("createOffscreenCanvas", map[string]any{"type": "2d", "width": pw, "height": ph})
		// The picture is offscreen, which the friend ranking's shared canvas may not be drawn onto: a ranking inside an effect is left out of it.
		g.picture = &jsScreen{ctx: g.pictureCanvas.Call("getContext", "2d"), api: sg.gm.api, offscreen: true}
	}
	if g.picture.width != pw || g.picture.height != ph {
		g.pictureCanvas.Set("width", pw)
		g.pictureCanvas.Set("height", ph)
		g.picture.width, g.picture.height = pw, ph
	}
	ctx := g.picture.ctx
	ctx.Call("setTransform", 1, 0, 0, 1, 0, 0)
	ctx.Call("clearRect", 0, 0, pw, ph)
	sx, sy := float64(pw)/tw, float64(ph)/th
	return g.picture, affine{sx, 0, 0, sy, ov * sx, ov * sy}, true
}

// begin starts a paint of the screen, width × height pixels: the 2D canvas sized to it and the screen cleared.
func (sg *screenWebGL) begin(width, height int) {
	sg.pass++
	if sg.width != width || sg.height != height {
		sg.layer.Set("width", width)
		sg.layer.Set("height", height)
		sg.width, sg.height = width, height
	}
	gl := sg.gl
	gl.Call("bindFramebuffer", gl.Get("FRAMEBUFFER"), js.Null())
	gl.Call("viewport", 0, 0, width, height)
	gl.Call("disable", gl.Get("SCISSOR_TEST"))
	gl.Call("clearColor", 0, 0, 0, 0)
	gl.Call("clear", gl.Get("COLOR_BUFFER_BIT"))
}

// flush draws what the walk painted on the 2D canvas onto the screen, keeping it in seg's texture for frames that draw it again, and clears the canvas for the next.
func (sg *screenWebGL) flush(seg *glSegment) {
	c := sg.gm.canvas
	seg.drew = c.drew
	if !c.drew {
		// A run that drew nothing holds no texture.
		if !seg.tex.IsUndefined() {
			sg.gl.Call("deleteTexture", seg.tex)
			seg.tex = js.Undefined()
		}
		return
	}
	c.drew = false
	if seg.tex.IsUndefined() {
		seg.tex = sg.newTexture(sg.gl.Get("LINEAR"))
	}
	sg.upload(seg.tex, sg.layer, true)
	sg.blitLayer(seg.tex)
	ctx := c.ctx
	ctx.Call("save")
	ctx.Call("setTransform", 1, 0, 0, 1, 0, 0)
	ctx.Call("clearRect", 0, 0, sg.width, sg.height)
	ctx.Call("restore")
}

// blitLayer draws tex, a run of 2D drawing of the screen's size, over the screen.
func (sg *screenWebGL) blitLayer(tex js.Value) {
	sg.blitTexture(tex, affine{1, 0, 0, 1, 0, 0}, float64(sg.width), float64(sg.height), false,
		[4]float64{0, 0, float64(sg.width), float64(sg.height)}, 1)
}

// draw draws it, the item that ended a walk, onto the screen; fresh is set when the walk just painted an effect's picture, which is uploaded then.
func (sg *screenWebGL) draw(it glItem, fresh bool) {
	if it.kind == glRanking {
		sg.drawRanking(it)
		return
	}
	g := sg.views[it.v]
	if g == nil {
		return
	}
	w, h := float64(it.size.Width), float64(it.size.Height)
	switch {
	case g.gpu != nil && g.gpu.backend != nil:
		sg.blitTexture(g.target.tex, it.mat, w, h, true, it.clip, it.alpha)
	case it.kind == glFill:
		if sg.render(it.v, g, w, h, func(i int) (glTexture, bool) { return sg.shaderImage(it.v, g, i) }) {
			sg.blitTexture(g.target.tex, it.mat, w, h, true, it.clip, it.alpha)
		}
	case it.kind == glEffect:
		if g.picture == nil {
			return
		}
		if g.pictureTex.IsUndefined() {
			g.pictureTex = sg.newTexture(sg.gl.Get("NEAREST"))
			fresh = true
		}
		if fresh {
			sg.upload(g.pictureTex, g.pictureCanvas, true)
		}
		ov := g.shader.Overflow
		tw, th := w+2*ov, h+2*ov
		pic := glTexture{tex: g.pictureTex, w: float64(g.picture.width), h: float64(g.picture.height)}
		if sg.render(it.v, g, tw, th, func(i int) (glTexture, bool) {
			if slot := g.shader.PictureSlot(i); slot >= 0 {
				return pic, slot == 0
			}
			return sg.shaderImage(it.v, g, i)
		}) {
			sg.blitTexture(g.target.tex, it.mat.times(affine{1, 0, 0, 1, -ov, -ov}), tw, th, true, it.clip, it.alpha)
		}
	}
}

// drawRanking uploads the friend ranking's shared canvas and draws it fitted in its box, as the 2D path draws an image: its resize mode and position, its sampling, untinted. It keeps the screen painting while the ranking shows (sharedShown), as the open data context redraws it on its own.
func (sg *screenWebGL) drawRanking(it glItem) {
	img := sg.gm.sharedCanvas()
	if !img.Truthy() || it.v.image == nil {
		return
	}
	pw, ph := img.Get("width").Float(), img.Get("height").Float()
	if pw <= 0 || ph <= 0 {
		return
	}
	sg.gm.sharedShown = true
	ratio := sg.gm.ratio()
	c := it.v.image
	fit := c.ResizeMode.Fit(driver.Size{Width: driver.Points(pw / ratio), Height: driver.Points(ph / ratio)}, it.size, c.Position)
	if fit.Size.Width <= 0 || fit.Size.Height <= 0 {
		return
	}
	gl := sg.gl
	filter := gl.Get("LINEAR")
	if c.Sampling == driver.ImageSamplingNearest {
		filter = gl.Get("NEAREST")
	}
	if sg.ranking.IsUndefined() {
		sg.ranking = sg.newTexture(filter)
	}
	sg.upload(sg.ranking, img, true)
	gl.Call("texParameteri", gl.Get("TEXTURE_2D"), gl.Get("TEXTURE_MIN_FILTER"), filter)
	gl.Call("texParameteri", gl.Get("TEXTURE_2D"), gl.Get("TEXTURE_MAG_FILTER"), filter)
	m := it.mat.times(affine{1, 0, 0, 1, float64(fit.Origin.X), float64(fit.Origin.Y)})
	sg.blitTexture(sg.ranking, m, float64(fit.Size.Width), float64(fit.Size.Height), false, it.clip, it.alpha)
}

// endPass lets the textures of pixels no pass read since the one before go, as each version is a copy of its own, and, past maxImageTextures, those of the loaded images this pass did not read.
func (sg *screenWebGL) endPass() {
	for px, t := range sg.pixels {
		if t.used+1 < sg.pass {
			sg.gl.Call("deleteTexture", t.tex)
			delete(sg.pixels, px)
		}
	}
	if len(sg.textures) > maxImageTextures {
		for key, t := range sg.textures {
			if t.used != sg.pass {
				sg.gl.Call("deleteTexture", t.tex)
				delete(sg.textures, key)
			}
		}
	}
}

// release forgets v's state and deletes what it made in the context.
func (sg *screenWebGL) release(v *view) {
	g := sg.views[v]
	if g == nil {
		return
	}
	delete(sg.views, v)
	gl := sg.gl
	if g.gpu != nil {
		if g.gpu.backend != nil {
			g.gpu.backend.Destroy()
		}
		g.gpu.ctrl.Destroy()
		// Completing a frame runs the app's callbacks, which may take mu.
		sg.gm.afterUnlock(g.gpu.fences.Finish)
	}
	sg.deleteTarget(&g.target)
	if g.prog != nil {
		gl.Call("deleteProgram", g.prog.prog)
		gl.Call("deleteBuffer", g.prog.ubo)
	}
	if !g.pictureTex.IsUndefined() {
		gl.Call("deleteTexture", g.pictureTex)
	}
}

// syncGPU sizes GPU view v's swapchain to its content box, telling the app of a new size, and starts its device once the view is configured.
func (sg *screenWebGL) syncGPU(v *view, g *glGPU) {
	c := g.ctrl
	if c.State == webgl.StateDestroyed || !v.framed {
		return
	}
	emit := func(ev *driver.GPUEvent) {
		if ev != nil && sg.gm.m.view(v.id) == v {
			sg.gm.dispatch(driver.Event{Kind: driver.EventGPU, ID: v.id, Data: ev})
		}
	}
	b := v.border()
	w := max(v.frame.Size.Width-b.Left-b.Right, 0)
	h := max(v.frame.Size.Height-b.Top-b.Bottom, 0)
	pw, ph, changed, ev := c.Resize(w, h, float32(sg.gm.ratio()))
	target := &sg.views[v].target
	if changed && g.backend != nil {
		sg.size(target, pw, ph, c.Config.DepthFormat)
		g.backend.Resize(pw, ph)
		sg.gm.invalidate()
	}
	emit(ev)
	if g.due {
		g.due = false
		if c.BeginInit() {
			sg.size(target, pw, ph, c.Config.DepthFormat)
			g.backend = webgl.New(sg.gl, c, emit, webgl.Options{Target: target.fbo, Shared: true})
			emit(g.backend.MarkReady())
			sg.gm.invalidate()
		}
	}
}

// size makes t a framebuffer of w × h pixels, with a depth buffer of format when it is one.
func (sg *screenWebGL) size(t *glTarget, w, h int, format driver.GPUTextureFormat) {
	gl := sg.gl
	if t.fbo.Truthy() && t.w == w && t.h == h && t.format == format {
		return
	}
	if !t.fbo.Truthy() {
		t.fbo = gl.Call("createFramebuffer")
		t.tex = sg.newTexture(gl.Get("LINEAR"))
	}
	t.w, t.h, t.format = w, h, format
	fb := gl.Get("FRAMEBUFFER")
	gl.Call("bindTexture", gl.Get("TEXTURE_2D"), t.tex)
	gl.Call("texImage2D", gl.Get("TEXTURE_2D"), 0, gl.Get("RGBA8"), w, h, 0, gl.Get("RGBA"), gl.Get("UNSIGNED_BYTE"), js.Null())
	gl.Call("bindFramebuffer", fb, t.fbo)
	gl.Call("framebufferTexture2D", fb, gl.Get("COLOR_ATTACHMENT0"), gl.Get("TEXTURE_2D"), t.tex, 0)
	var storage, attachment string
	switch format {
	case driver.GPUFormatDepth24Plus:
		storage, attachment = "DEPTH_COMPONENT24", "DEPTH_ATTACHMENT"
	case driver.GPUFormatDepth24PlusStencil8:
		storage, attachment = "DEPTH24_STENCIL8", "DEPTH_STENCIL_ATTACHMENT"
	case driver.GPUFormatDepth32Float:
		storage, attachment = "DEPTH_COMPONENT32F", "DEPTH_ATTACHMENT"
	}
	if storage != "" {
		if !t.depth.Truthy() {
			t.depth = gl.Call("createRenderbuffer")
		}
		gl.Call("bindRenderbuffer", gl.Get("RENDERBUFFER"), t.depth)
		gl.Call("renderbufferStorage", gl.Get("RENDERBUFFER"), gl.Get(storage), w, h)
		gl.Call("framebufferRenderbuffer", fb, gl.Get(attachment), gl.Get("RENDERBUFFER"), t.depth)
		gl.Call("bindRenderbuffer", gl.Get("RENDERBUFFER"), js.Null())
	}
	gl.Call("bindFramebuffer", fb, js.Null())
}

func (sg *screenWebGL) deleteTarget(t *glTarget) {
	gl := sg.gl
	if t.fbo.Truthy() {
		gl.Call("deleteFramebuffer", t.fbo)
		gl.Call("deleteTexture", t.tex)
	}
	if t.depth.Truthy() {
		gl.Call("deleteRenderbuffer", t.depth)
	}
	*t = glTarget{}
}

// newTexture makes a texture filtered by filter, clamped at its edges.
func (sg *screenWebGL) newTexture(filter js.Value) js.Value {
	gl := sg.gl
	tex := gl.Call("createTexture")
	gl.Call("bindTexture", gl.Get("TEXTURE_2D"), tex)
	gl.Call("texParameteri", gl.Get("TEXTURE_2D"), gl.Get("TEXTURE_MIN_FILTER"), filter)
	gl.Call("texParameteri", gl.Get("TEXTURE_2D"), gl.Get("TEXTURE_MAG_FILTER"), filter)
	gl.Call("texParameteri", gl.Get("TEXTURE_2D"), gl.Get("TEXTURE_WRAP_S"), gl.Get("CLAMP_TO_EDGE"))
	gl.Call("texParameteri", gl.Get("TEXTURE_2D"), gl.Get("TEXTURE_WRAP_T"), gl.Get("CLAMP_TO_EDGE"))
	return tex
}

// unpack sets how pixels go into textures, which a GPU view's backend changes too: from a source's top row, premultiplied by WebGL or not, from no buffer.
func (sg *screenWebGL) unpack(premultiply bool) {
	gl := sg.gl
	gl.Call("bindBuffer", gl.Get("PIXEL_UNPACK_BUFFER"), js.Null())
	gl.Call("pixelStorei", gl.Get("UNPACK_FLIP_Y_WEBGL"), false)
	gl.Call("pixelStorei", gl.Get("UNPACK_PREMULTIPLY_ALPHA_WEBGL"), premultiply)
	gl.Call("pixelStorei", gl.Get("UNPACK_ALIGNMENT"), 4)
	for _, name := range []string{"UNPACK_ROW_LENGTH", "UNPACK_IMAGE_HEIGHT", "UNPACK_SKIP_ROWS", "UNPACK_SKIP_PIXELS", "UNPACK_SKIP_IMAGES"} {
		gl.Call("pixelStorei", gl.Get(name), 0)
	}
}

// upload writes canvas, a 2D canvas or an image, into tex.
func (sg *screenWebGL) upload(tex, canvas js.Value, premultiply bool) {
	gl := sg.gl
	gl.Call("activeTexture", gl.Get("TEXTURE0"))
	gl.Call("bindTexture", gl.Get("TEXTURE_2D"), tex)
	sg.unpack(premultiply)
	gl.Call("texImage2D", gl.Get("TEXTURE_2D"), 0, gl.Get("RGBA"), gl.Get("RGBA"), gl.Get("UNSIGNED_BYTE"), canvas)
}

// state sets what the screen's own drawing relies on, which a GPU view's backend leaves as its pipeline had it.
func (sg *screenWebGL) state(blend bool) {
	gl := sg.gl
	for _, name := range []string{"DEPTH_TEST", "CULL_FACE", "STENCIL_TEST", "SCISSOR_TEST", "POLYGON_OFFSET_FILL", "SAMPLE_ALPHA_TO_COVERAGE", "RASTERIZER_DISCARD"} {
		gl.Call("disable", gl.Get(name))
	}
	gl.Call("colorMask", true, true, true, true)
	if blend {
		gl.Call("enable", gl.Get("BLEND"))
		gl.Call("blendEquation", gl.Get("FUNC_ADD"))
		gl.Call("blendFunc", gl.Get("ONE"), gl.Get("ONE_MINUS_SRC_ALPHA"))
	} else {
		gl.Call("disable", gl.Get("BLEND"))
	}
}

// blitTexture draws tex over the box of w × h points at the pixels' transform m, at alpha, within the clip's box of pixels; flip takes the texture's first row as its bottom, as a framebuffer's.
func (sg *screenWebGL) blitTexture(tex js.Value, m affine, w, h float64, flip bool, clip [4]float64, alpha float64) {
	gl := sg.gl
	if sg.blit.prog.IsUndefined() || alpha <= 0 {
		return
	}
	sw, sh := float64(sg.width), float64(sg.height)
	x0, y0 := math.Max(math.Floor(clip[0]), 0), math.Max(math.Floor(clip[1]), 0)
	x1, y1 := math.Min(math.Ceil(clip[2]), sw), math.Min(math.Ceil(clip[3]), sh)
	if x1 <= x0 || y1 <= y0 {
		return
	}
	gl.Call("bindFramebuffer", gl.Get("FRAMEBUFFER"), js.Null())
	gl.Call("viewport", 0, 0, sg.width, sg.height)
	sg.state(true)
	gl.Call("enable", gl.Get("SCISSOR_TEST"))
	gl.Call("scissor", x0, sh-y1, x1-x0, y1-y0)
	gl.Call("useProgram", sg.blit.prog)
	gl.Call("bindVertexArray", sg.blit.vao)
	gl.Call("activeTexture", gl.Get("TEXTURE0"))
	gl.Call("bindSampler", 0, js.Null())
	gl.Call("bindTexture", gl.Get("TEXTURE_2D"), tex)
	// The unit square's corners go to the box's at m, then to clip space, its y up.
	a, b, c, d, e, f := m[0]*w, m[1]*w, m[2]*h, m[3]*h, m[4], m[5]
	gl.Call("uniformMatrix3fv", sg.blit.matrix, false, []any{2 * a / sw, -2 * b / sh, 0, 2 * c / sw, -2 * d / sh, 0, 2*e/sw - 1, 1 - 2*f/sh, 1})
	if flip {
		gl.Call("uniform4f", sg.blit.uv, 0, 1, 1, 0)
	} else {
		gl.Call("uniform4f", sg.blit.uv, 0, 0, 1, 1)
	}
	gl.Call("uniform1f", sg.blit.alpha, math.Min(alpha, 1))
	gl.Call("drawArrays", gl.Get("TRIANGLE_STRIP"), 0, 4)
	gl.Call("disable", gl.Get("SCISSOR_TEST"))
	gl.Call("bindVertexArray", js.Null())
}

// linkBlit links the program blitTexture draws with.
func (sg *screenWebGL) linkBlit() bool {
	gl := sg.gl
	prog := sg.linkProgram("screen", blitVertex, blitFragment, nil)
	if prog.IsNull() {
		return false
	}
	gl.Call("useProgram", prog)
	gl.Call("uniform1i", gl.Call("getUniformLocation", prog, "uTexture"), 0)
	sg.blit = blitProgram{prog: prog, vao: gl.Call("createVertexArray"),
		matrix: gl.Call("getUniformLocation", prog, "uMatrix"), uv: gl.Call("getUniformLocation", prog, "uUV"),
		alpha: gl.Call("getUniformLocation", prog, "uAlpha")}
	return true
}

// linkProgram compiles and links a program of vertex and fragment, its attributes bound in order, logging why under what when it fails; null then.
func (sg *screenWebGL) linkProgram(what, vertex, fragment string, attributes []string) js.Value {
	gl := sg.gl
	compile := func(kind, src string) js.Value {
		sh := gl.Call("createShader", gl.Get(kind))
		gl.Call("shaderSource", sh, src)
		gl.Call("compileShader", sh)
		if !gl.Call("getShaderParameter", sh, gl.Get("COMPILE_STATUS")).Truthy() {
			logging.Errorf("nsgo: %s: WebGL: %s", what, gl.Call("getShaderInfoLog", sh).String())
			gl.Call("deleteShader", sh)
			return js.Null()
		}
		return sh
	}
	vs, fs := compile("VERTEX_SHADER", vertex), compile("FRAGMENT_SHADER", fragment)
	if vs.IsNull() || fs.IsNull() {
		return js.Null()
	}
	prog := gl.Call("createProgram")
	gl.Call("attachShader", prog, vs)
	gl.Call("attachShader", prog, fs)
	for i, name := range attributes {
		gl.Call("bindAttribLocation", prog, i, name)
	}
	gl.Call("linkProgram", prog)
	gl.Call("deleteShader", vs)
	gl.Call("deleteShader", fs)
	if !gl.Call("getProgramParameter", prog, gl.Get("LINK_STATUS")).Truthy() {
		logging.Errorf("nsgo: %s: WebGL: %s", what, gl.Call("getProgramInfoLog", prog).String())
		gl.Call("deleteProgram", prog)
		return js.Null()
	}
	return prog
}

// link translates p for a shader view or an effect and links it; nil when it fails.
func (sg *screenWebGL) link(p *driver.ShaderProgram) *glProgram {
	gl := sg.gl
	ir := p.IR
	src := "#version 300 es\nprecision highp float;\nprecision highp int;\n\n" +
		glsl.Fragment(ir, "nsgoShader", glsl.Options{FlipY: "true", Block: "NsgoUniforms"}) + shaderMain
	prog := sg.linkProgram("shader", shaderVertex, src, nil)
	if prog.IsNull() {
		return nil
	}
	gp := &glProgram{prog: prog, height: gl.Call("getUniformLocation", prog, "nsgoHeight"), textures: ir.TextureCount}
	gl.Call("useProgram", prog)
	for i := range ir.TextureCount {
		gl.Call("uniform1i", gl.Call("getUniformLocation", prog, "T"+strconv.Itoa(i)), i)
	}
	var size int
	gp.offsets, size = glsl.UniformLanes(ir)
	gp.types = ir.LaneTypes()
	gp.buf = make([]byte, size)
	gp.bytes = js.Global().Get("Uint8Array").New(size)
	gl.Call("uniformBlockBinding", prog, gl.Call("getUniformBlockIndex", prog, "NsgoUniforms"), 0)
	gp.ubo = gl.Call("createBuffer")
	gl.Call("bindBuffer", gl.Get("UNIFORM_BUFFER"), gp.ubo)
	gl.Call("bufferData", gl.Get("UNIFORM_BUFFER"), size, gl.Get("DYNAMIC_DRAW"))
	return gp
}

// render draws g's shader over w × h points into g's target, its animated lanes v's, with the textures textures gives; it reports whether it drew.
func (sg *screenWebGL) render(v *view, g *glView, w, h float64, textures func(i int) (glTexture, bool)) bool {
	sh := g.shader
	if sh == nil {
		return false
	}
	if g.program != sh.Program {
		if g.prog != nil {
			sg.gl.Call("deleteProgram", g.prog.prog)
			sg.gl.Call("deleteBuffer", g.prog.ubo)
		}
		g.program, g.prog = sh.Program, sg.link(sh.Program)
		if g.prog == nil {
			// kind no longer draws v through GL, which the next walk splits its runs by.
			sg.gm.invalidate()
		}
	}
	p := g.prog
	if p == nil {
		return false
	}
	// A fill's RenderScale draws fewer pixels, which the blit stretches.
	ratio := sh.Ratio(sg.gm.ratio())
	pw, ph := int(math.Min(math.Ceil(w*ratio), maxTarget)), int(math.Min(math.Ceil(h*ratio), maxTarget))
	if pw <= 0 || ph <= 0 {
		return false
	}
	sg.size(&g.target, pw, ph, driver.GPUFormatUndefined)
	gl := sg.gl
	bridge := 3 + 2*p.textures
	p.lanes = append(p.lanes[:0], make([]float64, bridge+len(sh.Lanes))...)
	copy(p.lanes[bridge:], sh.Lanes)
	sg.gm.m.animator.ShaderLanes(v.id, p.lanes[bridge:])
	p.lanes[0], p.lanes[1], p.lanes[2] = w, h, ratio
	for i := range p.textures {
		gl.Call("activeTexture", gl.Get("TEXTURE0").Int()+i)
		gl.Call("bindSampler", i, js.Null())
		t, ok := textures(i)
		if !ok {
			// What is not loaded reads as transparent: no texture.
			gl.Call("bindTexture", gl.Get("TEXTURE_2D"), js.Null())
			continue
		}
		gl.Call("bindTexture", gl.Get("TEXTURE_2D"), t.tex)
		p.lanes[3+2*i], p.lanes[4+2*i] = t.w, t.h
	}
	clear(p.buf)
	shaderir.PutLanes(p.buf, p.offsets, p.types, p.lanes, 4)
	js.CopyBytesToJS(p.bytes, p.buf)
	gl.Call("bindFramebuffer", gl.Get("FRAMEBUFFER"), g.target.fbo)
	gl.Call("viewport", 0, 0, pw, ph)
	sg.state(false)
	gl.Call("useProgram", p.prog)
	gl.Call("uniform1f", p.height, ph)
	gl.Call("bindBufferBase", gl.Get("UNIFORM_BUFFER"), 0, p.ubo)
	gl.Call("bufferSubData", gl.Get("UNIFORM_BUFFER"), 0, p.bytes)
	gl.Call("bindVertexArray", sg.blit.vao)
	gl.Call("clearColor", 0, 0, 0, 0)
	gl.Call("clear", gl.Get("COLOR_BUFFER_BIT"))
	gl.Call("drawArrays", gl.Get("TRIANGLES"), 0, 3)
	gl.Call("bindVertexArray", js.Null())
	gl.Call("bindFramebuffer", gl.Get("FRAMEBUFFER"), js.Null())
	return true
}

// shaderImage is the texture of image i a shader view's program reads, false while it loads or where there is none.
func (sg *screenWebGL) shaderImage(v *view, g *glView, i int) (glTexture, bool) {
	if i >= len(g.shader.Images) || g.shader.Images[i].Empty() {
		return glTexture{}, false
	}
	t, _, ok := sg.texture(g.shader.Images[i], v.id)
	return t, ok
}

// texture returns src's texture and its pixels a point, false while it loads, which draws view id again once it has.
func (sg *screenWebGL) texture(src driver.ImageSource, id driver.NodeID) (glTexture, float64, bool) {
	gl := sg.gl
	if px := src.Pixels; px != nil {
		const density = 1.0
		if t := sg.pixels[px]; t != nil {
			t.used = sg.pass
			return t.glTexture, density, true
		}
		w, h := px.Rect.Dx(), px.Rect.Dy()
		if w <= 0 || h <= 0 {
			return glTexture{}, 0, false
		}
		n := 4 * w * h
		bytes := js.Global().Get("Uint8Array").New(n)
		js.CopyBytesToJS(bytes, px.Pix[:n])
		t := glTexture{tex: sg.newTexture(gl.Get("NEAREST")), w: float64(w), h: float64(h)}
		// The core's copy is premultiplied already.
		sg.unpack(false)
		gl.Call("texImage2D", gl.Get("TEXTURE_2D"), 0, gl.Get("RGBA"), w, h, 0, gl.Get("RGBA"), gl.Get("UNSIGNED_BYTE"), bytes)
		sg.pixels[px] = &passTexture{glTexture: t, used: sg.pass}
		return t, density, true
	}
	if src.Offscreen != nil {
		// Mini programs draw no offscreen drawings yet.
		return glTexture{}, 0, false
	}
	density := float64(src.Density())
	if density <= 0 {
		density = 1
	}
	key := src.Key()
	if t := sg.textures[key]; t != nil {
		t.used = sg.pass
		return t.glTexture, density, true
	}
	im := sg.gm.canvasImage(src, id)
	if !im.loaded {
		return glTexture{}, 0, false
	}
	w, h := im.img.Get("width").Float(), im.img.Get("height").Float()
	if w <= 0 || h <= 0 {
		return glTexture{}, 0, false
	}
	t := glTexture{tex: sg.newTexture(gl.Get("NEAREST")), w: w, h: h}
	// Programs read premultiplied colors, the image's top row first.
	sg.upload(t.tex, im.img, true)
	// The pass's end lets go of images past maxImageTextures, never one this pass reads: a draw binds its images one after another.
	sg.textures[key] = &passTexture{glTexture: t, used: sg.pass}
	return t, density, true
}

// canvasShading is what canvases' shaded ops render with: the programs linked so far, by the program (one that failed kept, its prog null), the vertices' buffer and array, the target the pass renders into and the 2D canvas its pixels are put on.
type canvasShading struct {
	programs     map[*driver.ShaderProgram]*canvasProgram
	vao, vbo     js.Value
	vbytes       js.Value
	target       glTarget
	pixels       []byte
	canvas, ctx  js.Value
	cw, ch       int
	readback     js.Value
	readbackSize int
}

type canvasProgram struct {
	prog     js.Value
	ubo      js.Value
	offsets  []int
	types    []shaderir.BasicType
	textures int
	buf      []byte
	bytes    js.Value
}

// canvasVertex and canvasMain are the web's canvas shader stages (internal/platform/web/canvasshade.go).
const canvasVertex = `#version 300 es
in vec2 aPos;
in vec2 aDst;
in vec2 aUV;
in vec4 aColor;
out vec2 vDst;
out vec2 vUV;
out vec4 vColor;

void main() {
	vDst = aDst;
	vUV = aUV;
	vColor = aColor;
	gl_Position = vec4(aPos, 0.0, 1.0);
}
`

const canvasMain = `
in vec2 vDst;
in vec2 vUV;
in vec4 vColor;
out vec4 nsgoColor;

void main() {
	nsgoColor = nsgoShader(vec4(vDst, 0.0, 1.0), vUV) * vColor;
}
`

// shadeCanvas draws drawing's shaded op on ctx: it renders the pass with WebGL, reads its pixels back and puts them on ctx at the pass's bounds, under the context's clip, alpha and operator. It reports false where it cannot, and the op draws plain.
func (sg *screenWebGL) shadeCanvas(ctx js.Value, drawing *driver.Drawing, op *driver.DrawOp) bool {
	if !canvasshade.Shades(drawing, op) || ctx.Get("getTransform").Type() != js.TypeFunction {
		return false
	}
	gl := sg.gl
	cs := sg.canvasShading()
	sh := driver.PaintShader(op.Shader)
	prog := cs.programs[sh.Program]
	if prog == nil {
		prog = sg.linkCanvas(sh.Program)
		cs.programs[sh.Program] = prog
	}
	if prog.prog.IsNull() {
		return false
	}
	var size canvasshade.Image
	var first glTexture
	if op.Kind != driver.DrawShader {
		imgSrc := drawing.Image(op)
		if imgSrc == nil {
			return false
		}
		t, density, ok := sg.texture(*imgSrc, 0)
		if !ok {
			return true
		}
		first = t
		kx, ky := imgSrc.PixelScales(t.w, t.h, density)
		size = canvasshade.Image{W: t.w / kx, H: t.h / ky, PixelsW: t.w, PixelsH: t.h}
	}
	m := ctx.Call("getTransform")
	at := canvasshade.Affine{A: m.Get("a").Float(), B: m.Get("b").Float(), C: m.Get("c").Float(),
		D: m.Get("d").Float(), E: m.Get("e").Float(), F: m.Get("f").Float()}
	clip := goimage.Rect(0, 0, sg.width, sg.height)
	if target := ctx.Get("canvas"); target.Truthy() && target.Get("width").Type() == js.TypeNumber {
		clip = goimage.Rect(0, 0, target.Get("width").Int(), target.Get("height").Int())
	}
	pass, ok := canvasshade.Plan(drawing, op, at, clip, size)
	if !ok {
		return true
	}
	textures := make([]glTexture, prog.textures)
	for i := range textures {
		switch {
		case i == 0 && op.Kind != driver.DrawShader:
			textures[i] = first
		case pass.HasImage(i):
			if t, _, ok := sg.texture(pass.Images[i], 0); ok {
				textures[i] = t
			}
		}
	}
	w, h := pass.Bounds.Dx(), pass.Bounds.Dy()
	if w <= 0 || h <= 0 {
		return true
	}
	if cs.target.w < w || cs.target.h < h {
		sg.size(&cs.target, max(cs.target.w, w), max(cs.target.h, h), driver.GPUFormatUndefined)
	}
	lanes := pass.Lanes(prog.textures, func(i int) (float64, float64) { return textures[i].w, textures[i].h })
	clear(prog.buf)
	shaderir.PutLanes(prog.buf, prog.offsets, prog.types, lanes, 4)
	js.CopyBytesToJS(prog.bytes, prog.buf)
	verts := pass.Pack(nil, false)
	raw := unsafe.Slice((*byte)(unsafe.Pointer(unsafe.SliceData(verts))), len(verts)*4)
	if cs.vbytes.IsUndefined() || cs.vbytes.Length() < len(raw) {
		cs.vbytes = js.Global().Get("Uint8Array").New(max(len(raw), 4096))
	}
	js.CopyBytesToJS(cs.vbytes, raw)

	gl.Call("bindFramebuffer", gl.Get("FRAMEBUFFER"), cs.target.fbo)
	gl.Call("viewport", 0, 0, w, h)
	sg.state(true)
	gl.Call("clearColor", 0, 0, 0, 0)
	gl.Call("clear", gl.Get("COLOR_BUFFER_BIT"))
	gl.Call("useProgram", prog.prog)
	gl.Call("bindVertexArray", cs.vao)
	gl.Call("bindBuffer", gl.Get("ARRAY_BUFFER"), cs.vbo)
	gl.Call("bufferData", gl.Get("ARRAY_BUFFER"), cs.vbytes, gl.Get("STREAM_DRAW"), 0, len(raw))
	const stride = canvasshade.Floats * 4
	for i, n := range [4]int{2, 2, 2, 4} {
		gl.Call("enableVertexAttribArray", i)
		gl.Call("vertexAttribPointer", i, n, gl.Get("FLOAT"), false, stride, 8*i)
	}
	gl.Call("bindBufferBase", gl.Get("UNIFORM_BUFFER"), 0, prog.ubo)
	gl.Call("bufferData", gl.Get("UNIFORM_BUFFER"), prog.bytes, gl.Get("DYNAMIC_DRAW"))
	for i, t := range textures {
		gl.Call("activeTexture", gl.Get("TEXTURE0").Int()+i)
		gl.Call("bindSampler", i, js.Null())
		if t.tex.IsUndefined() {
			gl.Call("bindTexture", gl.Get("TEXTURE_2D"), js.Null())
		} else {
			gl.Call("bindTexture", gl.Get("TEXTURE_2D"), t.tex)
		}
	}
	gl.Call("drawArrays", gl.Get("TRIANGLES"), 0, len(pass.Vertices))
	gl.Call("bindVertexArray", js.Null())

	// The pass's pixels come back premultiplied, its bottom row first; a 2D context takes them straight, top row first.
	n := 4 * w * h
	if cs.readbackSize < n {
		cs.readback = js.Global().Get("Uint8Array").New(n)
		cs.readbackSize = n
	}
	rb := cs.readback.Call("subarray", 0, n)
	gl.Call("readPixels", 0, 0, w, h, gl.Get("RGBA"), gl.Get("UNSIGNED_BYTE"), rb)
	gl.Call("bindFramebuffer", gl.Get("FRAMEBUFFER"), js.Null())
	if cap(cs.pixels) < n {
		cs.pixels = make([]byte, n)
	}
	px := cs.pixels[:n]
	js.CopyBytesToGo(px, rb)
	straighten(px, w, h)
	if cs.cw < w || cs.ch < h {
		cs.cw, cs.ch = max(cs.cw, w), max(cs.ch, h)
		cs.canvas.Set("width", cs.cw)
		cs.canvas.Set("height", cs.ch)
	}
	data := cs.ctx.Call("createImageData", w, h)
	js.CopyBytesToJS(data.Get("data"), px)
	cs.ctx.Call("putImageData", data, 0, 0)
	ctx.Call("save")
	ctx.Call("setTransform", 1, 0, 0, 1, 0, 0)
	ctx.Set("imageSmoothingEnabled", false)
	ctx.Call("drawImage", cs.canvas, 0, 0, w, h, pass.Bounds.Min.X, pass.Bounds.Min.Y, w, h)
	ctx.Call("restore")
	return true
}

// straighten turns premultiplied RGBA rows, bottom row first, into straight ones, top row first.
func straighten(px []byte, w, h int) {
	row := 4 * w
	for top, bottom := 0, h-1; top < bottom; top, bottom = top+1, bottom-1 {
		a, b := px[top*row:(top+1)*row], px[bottom*row:(bottom+1)*row]
		for i := range a {
			a[i], b[i] = b[i], a[i]
		}
	}
	for i := 0; i+3 < len(px); i += 4 {
		switch a := px[i+3]; a {
		case 0:
			px[i], px[i+1], px[i+2] = 0, 0, 0
		case 255:
		default:
			for k := range 3 {
				px[i+k] = byte(min(255, (int(px[i+k])*255+int(a)/2)/int(a)))
			}
		}
	}
}

func (sg *screenWebGL) canvasShading() *canvasShading {
	if sg.canvas == nil {
		gl := sg.gl
		canvas := sg.gm.api.Call("createOffscreenCanvas", map[string]any{"type": "2d", "width": 1, "height": 1})
		sg.canvas = &canvasShading{programs: map[*driver.ShaderProgram]*canvasProgram{}, vao: gl.Call("createVertexArray"),
			vbo: gl.Call("createBuffer"), canvas: canvas, ctx: canvas.Call("getContext", "2d"), cw: 1, ch: 1}
	}
	return sg.canvas
}

// linkCanvas translates p for canvas passes and links it; one that fails has a null prog.
func (sg *screenWebGL) linkCanvas(p *driver.ShaderProgram) *canvasProgram {
	gl := sg.gl
	cp := &canvasProgram{prog: js.Null()}
	ir := p.IR
	src := "#version 300 es\nprecision highp float;\nprecision highp int;\n\n" +
		glsl.Fragment(ir, "nsgoShader", glsl.Options{FlipY: "true", Block: "NsgoUniforms"}) + canvasMain
	prog := sg.linkProgram("canvas shader", canvasVertex, src, []string{"aPos", "aDst", "aUV", "aColor"})
	if prog.IsNull() {
		return cp
	}
	gl.Call("useProgram", prog)
	for i := range ir.TextureCount {
		gl.Call("uniform1i", gl.Call("getUniformLocation", prog, "T"+strconv.Itoa(i)), i)
	}
	gl.Call("uniformBlockBinding", prog, gl.Call("getUniformBlockIndex", prog, "NsgoUniforms"), 0)
	var size int
	cp.offsets, size = glsl.UniformLanes(ir)
	cp.types = ir.LaneTypes()
	cp.textures = ir.TextureCount
	cp.buf = make([]byte, size)
	cp.bytes = js.Global().Get("Uint8Array").New(size)
	cp.ubo = gl.Call("createBuffer")
	cp.prog = prog
	return cp
}
