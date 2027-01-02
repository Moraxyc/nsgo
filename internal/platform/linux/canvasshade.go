//go:build linux && !android

package linux

import (
	"fmt"
	"runtime"
	"strconv"
	"sync"
	"unsafe"

	"github.com/ebitengine/purego"

	"github.com/nsgo-dev/nsgo/internal/driver"
	"github.com/nsgo-dev/nsgo/internal/logging"
	"github.com/nsgo-dev/nsgo/internal/platform/canvasdither"
	"github.com/nsgo-dev/nsgo/internal/platform/canvasshade"
	"github.com/nsgo-dev/nsgo/internal/shaderir"
	"github.com/nsgo-dev/nsgo/internal/shaderir/glsl"
)

// A canvas op that shades with a program (canvasshade) renders its pass
// with OpenGL 3.3 or OpenGL ES 3.0 into a framebuffer of the pass's size,
// reads the pixels back and paints them into the Cairo context in its
// device pixels, under the clip, the alpha, the operator and the shadow
// the player keeps. Windowed canvases use a display context made through
// GDK so that GDK knows which context is current (restoring the previous
// context after each pass); windowless RenderDrawing calls use a
// dedicated headless EGL context on its own OS-thread-locked goroutine so
// they need no GTK display and can run concurrently.

// shadeCanvas runs a shaded op, set by EnableCanvasShaders: unset leaves
// DrawShader out and draws shaded images plain.
var shadeCanvas driver.Service[func(p *canvasPlayer, op *driver.DrawOp) bool]

// EnableCanvasShaders links the OpenGL path of canvas ops that shade with
// programs.
func EnableCanvasShaders() {
	shadeCanvas.Enable((*canvasPlayer).shade)
}

// EnableCanvasShaders implements driver.CanvasShaderEnabler: it links the
// GL path of canvas ops that shade with programs.
func (*window) EnableCanvasShaders() { EnableCanvasShaders() }

// shaded runs op through its program when it shades with one, reporting
// whether it did; a false report draws an image op plain.
func (p *canvasPlayer) shaded(op *driver.DrawOp) bool {
	fn, ok := shadeCanvas.Get()
	return ok && canvasshade.Shades(p.drawing, op) && fn(p, op)
}

// canvasGLState holds the GL objects owned by one OpenGL context (either
// GDK's display context or the headless EGL worker's context).
type canvasGLState struct {
	es       bool
	vao      uint32
	vbo      uint32
	ubo      uint32
	fbo      uint32
	draw     uint32 // the framebuffer's texture
	w, h     int32  // its size
	programs map[canvasshade.Program]*canvasGLProgram
	textures map[*picture]*canvasGLTexture
	pass     uint64
	starved  bool // the last pass ran out of memory
}

var (
	canvasGLTried bool
	canvasGLCtx   uintptr // the GdkGLContext, 0 without one
	gdkCanvasGL   canvasGLState

	gdkDisplayCreateGLContext func(display uintptr, err *uintptr) uintptr
	gdkGLContextSetAllowedAPI func(ctx uintptr, apis uint32)
	gdkGLContextRealize       func(ctx uintptr, err *uintptr) bool
	gdkGLContextMakeCurrent   func(ctx uintptr)
	gdkGLContextGetCurrent    func() uintptr
	gdkGLContextClearCurrent  func()

	headlessCanvasGLOnce sync.Once
	headlessCanvasGLCh   chan canvasGLJob
)

type canvasGLJob struct {
	prog        canvasshade.Program
	w, h        int32
	vertices    []float32
	vertexCount int
	pass        *canvasshade.Pass
	sources     []*shadeSource
	reply       chan canvasGLReply
}

type canvasGLReply struct {
	rgba []byte
	err  error
}

// More of GL's enumerations.
const (
	glFramebuffer         = 0x8D40
	glColorAttachment0    = 0x8CE0
	glFramebufferComplete = 0x8CD5
	glArrayBuffer         = 0x8892
	glStreamDraw          = 0x88E0
	glFloat               = 0x1406
	glBlend               = 0x0BE2
	glOne                 = 1
	glOneMinusSrcAlpha    = 0x0303
	glPackAlignment       = 0x0D05
	glScissorTest         = 0x0C11
	glDepthTest           = 0x0B71
)

type canvasGLProgram struct {
	prog    uint32
	offsets []int
	types   []shaderir.BasicType
	size    int
	count   int
}

type canvasGLTexture struct {
	id   uint32
	used uint64
}

// init makes the objects every pass uses, in the context current.
func (s *canvasGLState) init(es bool) {
	s.es = es
	s.programs = map[canvasshade.Program]*canvasGLProgram{}
	s.textures = map[*picture]*canvasGLTexture{}
	glGenVertexArrays(1, &s.vao)
	glBindVertexArray(s.vao)
	glGenBuffers(1, &s.vbo)
	glBindBuffer(glArrayBuffer, s.vbo)
	const stride = canvasshade.Floats * 4
	for i, n := range [4]int32{2, 2, 2, 4} {
		glEnableVertexAttribArray(uint32(i))
		glVertexAttribPointer(uint32(i), n, glFloat, 0, stride, uintptr([4]int{0, 8, 16, 24}[i]))
	}
	glGenBuffers(1, &s.ubo)
	glGenFramebuffers(1, &s.fbo)
}

// release lets go of what s holds in its context: the next pass starts
// afresh.
func (s *canvasGLState) release() {
	for _, p := range s.programs {
		if p != nil {
			glDeleteProgram(p.prog)
		}
	}
	for _, t := range s.textures {
		glDeleteTextures(1, &t.id)
	}
	glDeleteTextures(1, &s.draw)
	glDeleteFramebuffers(1, &s.fbo)
	glDeleteBuffers(1, &s.ubo)
	glDeleteBuffers(1, &s.vbo)
	glDeleteVertexArrays(1, &s.vao)
	*s = canvasGLState{es: s.es, starved: s.starved}
}

// canvasGL makes the display's context current once it exists, making it
// the first time, and returns a function making the one current before
// current again; nil where there is none.
func canvasGL() func() {
	if !canvasGLTried {
		canvasGLTried = true
		canvasGLCtx = newCanvasGL()
	}
	if canvasGLCtx == 0 {
		return nil
	}
	prev := gdkGLContextGetCurrent()
	gdkGLContextMakeCurrent(canvasGLCtx)
	return func() {
		if prev != 0 {
			gdkGLContextMakeCurrent(prev)
		} else {
			gdkGLContextClearCurrent()
		}
	}
}

// canvasShadersAvailable reports whether the display's canvases can shade (driver.Environment.CanvasShaders): OpenGL 3.3 or ES 3.0 loads and GTK, from 4.6, makes GL contexts for a display, as newCanvasGL needs. A display that refuses the context, which only making one on the main thread shows, still draws shaded images plain.
func canvasShadersAvailable() bool {
	if gtkLib == 0 || !loadGPU() {
		return false
	}
	_, err := purego.Dlsym(gtkLib, "gdk_display_create_gl_context")
	return err == nil
}

func newCanvasGL() uintptr {
	if gtkLib == 0 || gdkDisplayGetDefault == nil || !loadGL() || !loadGPU() {
		return 0
	}
	display := gdkDisplayGetDefault()
	if display == 0 {
		return 0
	}
	if _, err := purego.Dlsym(gtkLib, "gdk_display_create_gl_context"); err != nil {
		return 0 // GTK before 4.6
	}
	reg := purego.RegisterLibFunc
	reg(&gdkDisplayCreateGLContext, gtkLib, "gdk_display_create_gl_context")
	reg(&gdkGLContextSetAllowedAPI, gtkLib, "gdk_gl_context_set_allowed_apis")
	reg(&gdkGLContextRealize, gtkLib, "gdk_gl_context_realize")
	reg(&gdkGLContextMakeCurrent, gtkLib, "gdk_gl_context_make_current")
	reg(&gdkGLContextGetCurrent, gtkLib, "gdk_gl_context_get_current")
	reg(&gdkGLContextClearCurrent, gtkLib, "gdk_gl_context_clear_current")
	var gerr uintptr
	ctx := gdkDisplayCreateGLContext(display, &gerr)
	if ctx == 0 {
		logging.Errorf("nsgo: canvas shader: no GL context: %s", gErrorMessage(gerr))
		return 0
	}
	const both = 1 | 2 // GDK_GL_API_GL | GDK_GL_API_GLES
	gdkGLContextSetAllowedAPI(ctx, both)
	if !gdkGLContextRealize(ctx, &gerr) {
		logging.Errorf("nsgo: canvas shader: GL context: %s", gErrorMessage(gerr))
		gObjectUnref(ctx)
		return 0
	}
	prev := gdkGLContextGetCurrent()
	gdkGLContextMakeCurrent(ctx)
	gdkCanvasGL.init(gdkGLContextGetUseES(ctx) != 0)
	if prev != 0 {
		gdkGLContextMakeCurrent(prev)
	} else {
		gdkGLContextClearCurrent()
	}
	return ctx
}

// startHeadlessCanvasGL lazily starts the OS-thread-locked headless EGL
// worker used by windowless RenderDrawing calls, returning its job channel
// or nil when EGL/OpenGL is unavailable on this host.
func startHeadlessCanvasGL() chan canvasGLJob {
	headlessCanvasGLOnce.Do(func() {
		if !loadEGLHeadless() {
			return
		}
		ch := make(chan canvasGLJob)
		started := make(chan bool, 1)
		go func() {
			runtime.LockOSThread()
			dpy, ctx, _, es := openHeadlessCanvasEGL()
			if dpy == 0 || ctx == 0 {
				runtime.UnlockOSThread()
				started <- false
				return
			}
			var state canvasGLState
			state.init(es)
			started <- true
			for job := range ch {
				rgba, err := state.renderPass(job.prog, job.w, job.h, job.vertices, job.vertexCount, job.pass, job.sources, false)
				job.reply <- canvasGLReply{rgba: rgba, err: err}
			}
		}()
		if <-started {
			headlessCanvasGLCh = ch
		}
	})
	return headlessCanvasGLCh
}

// openHeadlessCanvasEGL creates an offscreen OpenGL 3.3 Core or OpenGL ES 3.0
// EGL context without GTK or a windowing display, allowing software
// rasterizers such as Mesa's llvmpipe so headless tests run on CI.
func openHeadlessCanvasEGL() (dpy, ctx, pbuffer uintptr, es bool) {
	tryDisplay := func(cand uintptr) (uintptr, uintptr, bool) {
		if cand == 0 || eglInitialize(cand, nil, nil) == 0 {
			return 0, 0, false
		}
		choose := func(api uint32, renderable int32) (uintptr, bool) {
			if eglBindAPI(api) == 0 {
				return 0, false
			}
			var (
				config uintptr
				n      int32
			)
			for _, attribs := range [][]int32{
				{eglRenderableType, renderable, eglSurfaceType, eglPbufferBit, eglNone},
				{eglRenderableType, renderable, eglNone},
			} {
				if eglChooseConfig(cand, &attribs[0], &config, 1, &n) != 0 && n >= 1 {
					return config, true
				}
			}
			return 0, false
		}
		var (
			c      uintptr
			useES  bool
			config uintptr
			ok     bool
		)
		if headlessDesktopGL {
			if config, ok = choose(eglOpenGLAPI, eglOpenGLBit); ok {
				c = eglCreateContext(cand, config, 0, &[]int32{eglContextMajorVersion, 3, eglContextMinorVersion, 3, eglContextOpenGLProfile, eglContextOpenGLCoreBit, eglNone}[0])
			}
		}
		if c == 0 && headlessGLES {
			useES = true
			if config, ok = choose(eglOpenGLESAPI, eglOpenGLES3Bit); ok {
				c = eglCreateContext(cand, config, 0, &[]int32{eglContextMajorVersion, 3, eglNone}[0])
			}
		}
		if c == 0 {
			return 0, 0, false
		}
		// EGL_KHR_surfaceless_context needs no surface; a driver without it takes a 1x1 pbuffer.
		if eglMakeCurrent(cand, 0, 0, c) != 0 {
			return c, 0, useES
		}
		pb := eglCreatePbufferSurface(cand, config, &[]int32{eglWidth, 1, eglHeight, 1, eglNone}[0])
		if pb == 0 || eglMakeCurrent(cand, pb, pb, c) == 0 {
			if pb != 0 {
				eglDestroySurface(cand, pb)
			}
			eglDestroyContext(cand, c)
			return 0, 0, false
		}
		return c, pb, useES
	}
	var surfaceless uintptr
	if eglGetPlatformDisplayEXT != nil {
		surfaceless = eglGetPlatformDisplayEXT(eglPlatformSurfacelessMesa, 0, nil)
		if c, pb, useES := tryDisplay(surfaceless); c != 0 {
			return surfaceless, c, pb, useES
		}
	}
	def := eglGetDisplay(0)
	if def != 0 && def != surfaceless {
		if c, pb, useES := tryDisplay(def); c != 0 {
			return def, c, pb, useES
		}
	}
	logging.Errorf("nsgo: canvas shader: headless EGL unavailable (error %#x)", eglHeadlessError())
	return 0, 0, 0, false
}

// gErrorMessage returns a GError's message, or "".
func gErrorMessage(err uintptr) string {
	if err == 0 {
		return ""
	}
	// GError is a domain (uint32), a code (int32) and a message.
	return goString(*(*uintptr)(unsafe.Add(cPointer(err), 8)))
}

// glCanvasVertexSource passes a pass's vertices on, as canvasshade.Pack
// writes them.
const glCanvasVertexSource = `
layout(location = 0) in vec2 nsgoPosition;
layout(location = 1) in vec2 nsgoDstIn;
layout(location = 2) in vec2 nsgoPosIn;
layout(location = 3) in vec4 nsgoColorIn;
out vec2 nsgoDst;
out vec2 nsgoPos;
out vec4 nsgoTint;

void main() {
	nsgoDst = nsgoDstIn;
	nsgoPos = nsgoPosIn;
	nsgoTint = nsgoColorIn;
	gl_Position = vec4(nsgoPosition, 0.0, 1.0);
}
`

// glCanvasMainSource runs the program's function with what the vertices
// carry, multiplied by their color, as canvasdither.GLSL gives it out.
const glCanvasMainSource = `
in vec2 nsgoDst;
in vec2 nsgoPos;
in vec4 nsgoTint;
out vec4 nsgoColor;

void main() {
	nsgoColor = nsgoOut(nsgoShader(vec4(nsgoDst, 0.0, 1.0), nsgoPos) * nsgoTint, gl_FragCoord);
}
`

// program returns p linked in s's current context, or nil when it does
// not link.
func (s *canvasGLState) program(p canvasshade.Program) *canvasGLProgram {
	if c, ok := s.programs[p]; ok {
		return c
	}
	s.programs[p] = nil
	head := "#version 330 core\n"
	if s.es {
		head = "#version 300 es\nprecision highp float;\nprecision highp int;\n"
	}
	ir := p.IR
	// The vertices put the pass's first row at the framebuffer's bottom,
	// so window y and the pass's y count the same way.
	frag := head + "\n" + glsl.Fragment(ir, "nsgoShader", glsl.Options{Block: "NsgoUniforms"}) +
		canvasdither.GLSL(p.Dither) + glCanvasMainSource
	compile := func(kind uint32, src string) uint32 {
		sh := glCreateShader(kind)
		cs := cstr(src)
		glShaderSource(sh, 1, &cs, nil)
		glCompileShader(sh)
		var ok int32
		glGetShaderiv(sh, glCompileStatus, &ok)
		if ok == 0 {
			buf := make([]byte, 4096)
			var n int32
			glGetShaderInfoLog(sh, int32(len(buf)), &n, &buf[0])
			logging.Errorf("nsgo: canvas shader: GL: %s", buf[:max(n, 0)])
			glDeleteShader(sh)
			return 0
		}
		return sh
	}
	vs, fs := compile(glVertexShader, head+glCanvasVertexSource), compile(glFragmentShader, frag)
	if vs == 0 || fs == 0 {
		return nil
	}
	prog := glCreateProgram()
	glAttachShader(prog, vs)
	glAttachShader(prog, fs)
	glLinkProgram(prog)
	glDeleteShader(vs)
	glDeleteShader(fs)
	var ok int32
	glGetProgramiv(prog, glLinkStatus, &ok)
	if ok == 0 {
		buf := make([]byte, 4096)
		var n int32
		glGetProgramInfoLog(prog, int32(len(buf)), &n, &buf[0])
		logging.Errorf("nsgo: canvas shader: GL: %s", buf[:max(n, 0)])
		glDeleteProgram(prog)
		return nil
	}
	c := &canvasGLProgram{prog: prog, types: ir.LaneTypes(), count: ir.TextureCount}
	c.offsets, c.size = glsl.UniformLanes(ir)
	glUseProgram(prog)
	for i := range c.count {
		glUniform1i(glGetUniformLocation(prog, cstr("T"+strconv.Itoa(i))), int32(i))
	}
	if idx := glGetUniformBlockIdx(prog, cstr("NsgoUniforms")); idx != glInvalidIndex {
		glUniformBlockBind(prog, idx, 0)
	}
	s.programs[p] = c
	return c
}

// shadeSource is an image a pass reads: its picture, or the pixels of an
// offscreen drawing, and its size in points.
type shadeSource struct {
	pic    *picture
	pix    []byte // BGRA, premultiplied, for an offscreen drawing
	w, h   int
	points driver.Size
}

// shadeSource returns what src shows, or nil while it loads.
func (p *canvasPlayer) shadeSource(src driver.ImageSource) *shadeSource {
	if src.Offscreen != nil {
		e := p.offscreenSurface(src.Offscreen)
		if e == nil || e.surface == 0 {
			return nil
		}
		cairoSurfaceFlush(e.surface)
		data, stride := cairoImageSurfaceGetData(e.surface), int(cairoImageSurfaceGetStride(e.surface))
		if data == 0 || stride < e.width*4 {
			return nil
		}
		rows := unsafe.Slice((*byte)(cPointer(data)), stride*e.height)
		pix := make([]byte, e.width*e.height*4)
		for y := range e.height {
			copy(pix[y*e.width*4:(y+1)*e.width*4], rows[y*stride:])
		}
		return &shadeSource{pix: pix, w: e.width, h: e.height, points: offscreenPoints(src, e)}
	}
	s := p.canvasImage(src)
	if s == nil || s.pic == nil {
		p.waited = p.waited || (s != nil && s.load != nil)
		return nil
	}
	return &shadeSource{pic: s.pic, w: s.pic.width, h: s.pic.height, points: s.naturalAt(src.Size)}
}

// bindTexture binds src's texture to the active unit, uploading it unless
// cache is true and the picture's texture is kept; a texture made for
// this pass alone goes with done.
func (st *canvasGLState) bindTexture(s *shadeSource, cache bool) (done func()) {
	if cache && s.pic != nil {
		if t := st.textures[s.pic]; t != nil {
			t.used = st.pass
			glBindTexture(glTexture2D, t.id)
			return func() {}
		}
	}
	var rgba []byte
	if s.pic != nil {
		rgba = s.pic.rgbaPix()
	} else {
		// Cairo's premultiplied BGRA, as GL's RGBA wants it.
		rgba = (&picture{pix: s.pix}).rgbaPix()
	}
	var id uint32
	glGenTextures(1, &id)
	glBindTexture(glTexture2D, id)
	glTexImage2D(glTexture2D, 0, glRGBA, int32(s.w), int32(s.h), 0, glRGBA, glUnsignedByte, unsafe.Pointer(&rgba[0]))
	glTexParameteri(glTexture2D, glMinFilter, glNearest)
	glTexParameteri(glTexture2D, glMagFilter, glNearest)
	glTexParameteri(glTexture2D, glWrapS, glClampToEdge)
	glTexParameteri(glTexture2D, glWrapT, glClampToEdge)
	if !cache || s.pic == nil {
		return func() { glDeleteTextures(1, &id) }
	}
	st.textures[s.pic] = &canvasGLTexture{id: id, used: st.pass}
	return func() {}
}

// trimTextures lets go of the textures no pass read for a while, as their
// pictures may be gone.
func (st *canvasGLState) trimTextures() {
	for pic, t := range st.textures {
		if st.pass-t.used > 120 || len(st.textures) > 64 && t.used != st.pass {
			glDeleteTextures(1, &t.id)
			delete(st.textures, pic)
		}
	}
}

// renderPass runs one canvas shader pass in st's current GL context and
// returns its w by h premultiplied RGBA pixels: none when it cannot, with
// an error when OpenGL ran out of memory, which leaves st empty.
func (st *canvasGLState) renderPass(progDef canvasshade.Program, w, h int32, vertices []float32, vertexCount int, pass *canvasshade.Pass, sources []*shadeSource, cacheTextures bool) (rgba []byte, err error) {
	if w <= 0 || h <= 0 || len(vertices) == 0 || vertexCount == 0 {
		return nil, nil
	}
	if st.vao == 0 {
		st.init(st.es)
	}
	outOfMemory := func() bool {
		st.starved = glRanOutOfMemory()
		if st.starved {
			glBindFramebuffer(glFramebuffer, 0)
			st.release()
		}
		return st.starved
	}
	prog := st.program(progDef)
	if prog == nil {
		if outOfMemory() {
			return nil, errGLOutOfMemory
		}
		return nil, nil
	}
	st.pass++
	sizes := make([][2]float64, prog.count)
	for i := range prog.count {
		glActiveTexture(glTexture0 + uint32(i))
		var src *shadeSource
		if i < len(sources) {
			src = sources[i]
		}
		if src == nil || src.w <= 0 || src.h <= 0 {
			glBindTexture(glTexture2D, 0)
			continue
		}
		defer st.bindTexture(src, cacheTextures)()
		sizes[i] = [2]float64{float64(src.w), float64(src.h)}
	}
	lanes := pass.Lanes(prog.count, func(i int) (float64, float64) { return sizes[i][0], sizes[i][1] })
	buf := make([]byte, max(prog.size, 16))
	shaderir.PutLanes(buf, prog.offsets, prog.types, lanes, 4)

	// Everything the pass allocates comes first, so that one question
	// answers for all of it before anything is attached or drawn.
	glBindBuffer(glUniformBuffer, st.ubo)
	glBufferData(glUniformBuffer, len(buf), unsafe.Pointer(&buf[0]), glDynamicDraw)
	glBindBuffer(glArrayBuffer, st.vbo)
	glBufferData(glArrayBuffer, len(vertices)*4, unsafe.Pointer(&vertices[0]), glStreamDraw)
	grown := st.draw == 0 || st.w < w || st.h < h
	if grown {
		if st.draw != 0 {
			glDeleteTextures(1, &st.draw)
		}
		st.w, st.h = max(st.w, w), max(st.h, h)
		glActiveTexture(glTexture0 + uint32(prog.count))
		glGenTextures(1, &st.draw)
		glBindTexture(glTexture2D, st.draw)
		glTexImage2D(glTexture2D, 0, glRGBA, st.w, st.h, 0, glRGBA, glUnsignedByte, nil)
		glTexParameteri(glTexture2D, glMinFilter, glNearest)
		glTexParameteri(glTexture2D, glMagFilter, glNearest)
	}
	if outOfMemory() {
		return nil, errGLOutOfMemory
	}
	glBindFramebuffer(glFramebuffer, st.fbo)
	if grown {
		glFramebufferTexture2D(glFramebuffer, glColorAttachment0, glTexture2D, st.draw, 0)
	}
	if glCheckFramebufferStatus(glFramebuffer) != glFramebufferComplete {
		glBindFramebuffer(glFramebuffer, 0)
		return nil, nil
	}
	glViewport(0, 0, w, h)
	glDisable(glScissorTest)
	glDisable(glDepthTest)
	glClearColor(0, 0, 0, 0)
	glClear(glColorBuffer)
	glEnable(glBlend)
	glBlendFuncSeparate(glOne, glOneMinusSrcAlpha, glOne, glOneMinusSrcAlpha)
	glUseProgram(prog.prog)
	glBindBufferBase(glUniformBuffer, 0, st.ubo)
	glBindVertexArray(st.vao)
	glDrawArrays(glTriangles, 0, int32(vertexCount))
	glPixelStorei(glPackAlignment, 4)
	rgba = make([]byte, int(w)*int(h)*4)
	glReadPixels(0, 0, w, h, glRGBA, glUnsignedByte, unsafe.Pointer(&rgba[0]))
	// A driver may take memory only as it draws.
	if outOfMemory() {
		return nil, errGLOutOfMemory
	}
	glBindFramebuffer(glFramebuffer, 0)
	if cacheTextures {
		st.trimTextures()
	}
	return rgba, nil
}

func (p *canvasPlayer) shade(op *driver.DrawOp) bool {
	var headlessCh chan canvasGLJob
	if p.w != nil {
		restore := canvasGL()
		if restore == nil {
			return false
		}
		defer restore()
	} else {
		headlessCh = startHeadlessCanvasGL()
		if headlessCh == nil {
			return false
		}
	}
	var first *shadeSource
	var size canvasshade.Image
	if op.Kind != driver.DrawShader {
		imgSrc := p.drawing.Image(op)
		if imgSrc == nil {
			return false
		}
		if first = p.shadeSource(*imgSrc); first == nil {
			return true
		}
		size = canvasshade.Image{W: float64(first.points.Width), H: float64(first.points.Height),
			PixelsW: float64(first.w), PixelsH: float64(first.h)}
	}
	cr := p.cr
	target := targetOf(cr)
	m := canvasshade.Affine{A: target.user.xx, B: target.user.yx, C: target.user.xy, D: target.user.yy, E: target.user.x0, F: target.user.y0}
	pass, ok := canvasshade.Plan(p.drawing, op, m, target.clip, size)
	if !ok {
		return true
	}
	w, h := int32(pass.Bounds.Dx()), int32(pass.Bounds.Dy())
	prog := canvasshade.ProgramOf(op)
	texCount := prog.IR.TextureCount
	sources := make([]*shadeSource, texCount)
	for i := range texCount {
		src := first
		if i > 0 || first == nil {
			src = nil
			if pass.HasImage(i) {
				src = p.shadeSource(pass.Images[i])
			}
		}
		sources[i] = src
	}
	alpha := pass.Fade(op, p.st.alpha)
	vertices := pass.Pack(nil, true)
	var (
		rgba []byte
		err  error
	)
	if p.w != nil {
		starved := gdkCanvasGL.starved
		rgba, err = gdkCanvasGL.renderPass(prog, w, h, vertices, len(pass.Vertices), &pass, sources, true)
		if err != nil && !starved {
			logging.Errorf("nsgo: canvas shader: %v", err)
		}
	} else {
		reply := make(chan canvasGLReply, 1)
		headlessCh <- canvasGLJob{
			prog:        prog,
			w:           w,
			h:           h,
			vertices:    vertices,
			vertexCount: len(pass.Vertices),
			pass:        &pass,
			sources:     sources,
			reply:       reply,
		}
		res := <-reply
		rgba, err = res.rgba, res.err
		if err != nil && p.fail != nil {
			p.fail(fmt.Errorf("linux: canvas shader: %w", err))
		}
	}
	if rgba == nil {
		return false
	}

	// The framebuffer's first row is the pass's top; Cairo's surface is
	// BGRA and its own memory, which a recording context may keep.
	const formatARGB32 = 0
	surf := cairoImageSurfaceCreate(formatARGB32, w, h)
	defer cairoSurfaceDestroy(surf)
	cairoSurfaceFlush(surf)
	data, stride := cairoImageSurfaceGetData(surf), int(cairoImageSurfaceGetStride(surf))
	if data == 0 {
		return true
	}
	rows := unsafe.Slice((*byte)(cPointer(data)), stride*int(h))
	for y := range int(h) {
		from, to := rgba[y*int(w)*4:(y+1)*int(w)*4], rows[y*stride:]
		for i := 0; i+3 < len(from); i += 4 {
			to[i], to[i+1], to[i+2], to[i+3] = from[i+2], from[i+1], from[i], from[i+3]
		}
	}
	cairoSurfaceMarkDirty(surf)
	bx, by := float64(pass.Bounds.Min.X), float64(pass.Bounds.Min.Y)
	saved := cairoCopyPath(cr)
	cairoSave(cr)
	cairoSetMatrix(cr, &target.pixels)
	cairoNewPath(cr)
	cairoRectangle(cr, bx, by, float64(w), float64(h))
	p.shadowed(func(cr uintptr) {
		cairoSave(cr)
		cairoClip(cr)
		cairoSetSourceSurface(cr, surf, bx, by)
		const cairoFilterNearest = 3
		cairoPatternSetFilter(cairoGetSource(cr), cairoFilterNearest)
		p.paintClipped(cr, alpha)
		cairoRestore(cr)
	})
	cairoRestore(cr)
	cairoNewPath(cr)
	cairoAppendPath(cr, saved)
	cairoPathDestroy(saved)
	return true
}
