//go:build windows

package windows

import (
	"context"
	"errors"
	"fmt"
	"runtime"
	"sync"
	"syscall"
	"unsafe"

	"github.com/nsgo-dev/nsgo/internal/driver"
	"github.com/nsgo-dev/nsgo/internal/platform/cuda"
	"github.com/nsgo-dev/nsgo/internal/platform/glgpu"
	"github.com/nsgo-dev/nsgo/internal/platform/imagedecode"
)

// Pure-Go OpenGL 4.3+ Core backend on Windows via WGL (opengl32.dll + gdi32.dll + user32.dll).
//
// Large WGSL compute kernels (such as multi-thousand-line path tracers) hang in Direct3D 11's FXC
// compiler because FXC unconditionally inlines every function call (#4738). Hardware Windows GPU
// drivers (NVIDIA, AMD, Intel) ship modern OpenGL 4.3+ Core ICDs with native optimizing compilers
// and persistent shader caches, sharing the portable OpenGL GPU engine in internal/platform/glgpu.

var (
	opengl32             = syscall.NewLazyDLL("opengl32.dll")
	wglCreateContext     = opengl32.NewProc("wglCreateContext")
	wglDeleteContext     = opengl32.NewProc("wglDeleteContext")
	wglMakeCurrent       = opengl32.NewProc("wglMakeCurrent")
	wglGetProcAddress    = opengl32.NewProc("wglGetProcAddress")
	gdiChoosePixelFormat = gdi32.NewProc("ChoosePixelFormat")
	gdiSetPixelFormat    = gdi32.NewProc("SetPixelFormat")
)

const (
	wglCSOwnDC                  = 0x0020
	wglWSPopup                  = 0x80000000
	wglPFDDrawToWindow          = 0x00000004
	wglPFDSupportOpenGL         = 0x00000020
	wglPFDDoubleBuffer          = 0x00000001
	wglPFDTypeRGBA              = 0
	wglPFDMainPlane             = 0
	wglContextMajorVersionARB   = 0x2091
	wglContextMinorVersionARB   = 0x2092
	wglContextProfileMaskARB    = 0x9126
	wglContextCoreProfileBitARB = 0x00000001
	wglGLInfoLogLength          = 0x8B84
	wglGLBGRA                   = 0x80E1
	wglGLUnsignedByte           = 0x1401
	wglGLPackAlignment          = 0x0D05
	wglGLPackRowLength          = 0x0D02
)

// pixelFormatDescriptor matches Win32 PIXELFORMATDESCRIPTOR (40 bytes).
type pixelFormatDescriptor struct {
	size           uint16
	version        uint16
	flags          uint32
	pixelType      byte
	colorBits      byte
	redBits        byte
	redShift       byte
	greenBits      byte
	greenShift     byte
	blueBits       byte
	blueShift      byte
	alphaBits      byte
	alphaShift     byte
	accumBits      byte
	accumRedBits   byte
	accumGreenBits byte
	accumBlueBits  byte
	accumAlphaBits byte
	depthBits      byte
	stencilBits    byte
	auxBuffers     byte
	layerType      byte
	reserved       byte
	layerMask      uint32
	visibleMask    uint32
	damageMask     uint32
}

var (
	wglClassOnce sync.Once
	wglClassName *uint16
	wglClassInst uintptr
)

func ensureWGLDummyClass() (uintptr, *uint16) {
	wglClassOnce.Do(func() {
		wglClassInst, _, _ = getModuleHandleW.Call(0)
		wglClassName = wide("NsgoWGLContext")
		wc := wndClassEx{
			Size:      uint32(unsafe.Sizeof(wndClassEx{})),
			Style:     wglCSOwnDC,
			WndProc:   defWindowProcW.Addr(),
			Instance:  wglClassInst,
			ClassName: wglClassName,
		}
		registerClassExW.Call(uintptr(unsafe.Pointer(&wc)))
	})
	return wglClassInst, wglClassName
}

// wglGetProc resolves an OpenGL entry point for the current WGL context, falling back to opengl32.dll for OpenGL 1.0/1.1 core symbols.
func wglGetProc(name string) uintptr {
	cname := append([]byte(name), 0)
	r, _, _ := wglGetProcAddress.Call(uintptr(unsafe.Pointer(&cname[0])))
	runtime.KeepAlive(cname)
	// MSDN/Khronos: 0, 1, 2, 3, and -1 are invalid wglGetProcAddress return values.
	if r != 0 && r != 1 && r != 2 && r != 3 && r != ^uintptr(0) {
		return r
	}
	p := opengl32.NewProc(name)
	if p.Find() == nil {
		return p.Addr()
	}
	return 0
}

func cStringFromPtr(ptr uintptr) string {
	if ptr == 0 {
		return ""
	}
	p := *(**byte)(unsafe.Pointer(&ptr))
	const maxLen = 1 << 16
	raw := unsafe.Slice(p, maxLen)
	for i, b := range raw {
		if b == 0 {
			return string(raw[:i])
		}
	}
	return ""
}

func wglSlicePtr(b []byte) uintptr {
	if len(b) == 0 {
		return 0
	}
	return uintptr(unsafe.Pointer(&b[0]))
}

func wglBool(v bool) uintptr {
	if v {
		return 1
	}
	return 0
}

// wglGL binds OpenGL 4.3+ Core entry points for one WGL context and implements glgpu.API, glgpu.ComputeAPI, glgpu.TimerAPI, and glgpu.ProgramBinaryAPI.
type wglGL struct {
	createShader                   uintptr
	shaderSource                   uintptr
	compileShader                  uintptr
	getShaderiv                    uintptr
	getShaderInfoLog               uintptr
	deleteShader                   uintptr
	createProgram                  uintptr
	attachShader                   uintptr
	linkProgram                    uintptr
	getProgramiv                   uintptr
	getProgramInfoLog              uintptr
	deleteProgram                  uintptr
	useProgram                     uintptr
	getUniformLocation             uintptr
	uniform1i                      uintptr
	getUniformBlockIndex           uintptr
	uniformBlockBinding            uintptr
	genBuffers                     uintptr
	deleteBuffers                  uintptr
	bindBuffer                     uintptr
	bufferData                     uintptr
	bufferSubData                  uintptr
	bindBufferBase                 uintptr
	bindBufferRange                uintptr
	copyBufferSubData              uintptr
	genVertexArrays                uintptr
	deleteVertexArrays             uintptr
	bindVertexArray                uintptr
	enableVertexAttribArray        uintptr
	disableVertexAttribArray       uintptr
	vertexAttribPointer            uintptr
	vertexAttribIPointer           uintptr
	vertexAttribDivisor            uintptr
	genTextures                    uintptr
	deleteTextures                 uintptr
	activeTexture                  uintptr
	bindTexture                    uintptr
	pixelStorei                    uintptr
	texImage2D                     uintptr
	texSubImage2D                  uintptr
	texImage3D                     uintptr
	texSubImage3D                  uintptr
	compressedTexImage2D           uintptr
	compressedTexSubImage2D        uintptr
	compressedTexImage3D           uintptr
	compressedTexSubImage3D        uintptr
	copyImageSubData               uintptr
	texParameteri                  uintptr
	genSamplers                    uintptr
	deleteSamplers                 uintptr
	bindSampler                    uintptr
	samplerParameteri              uintptr
	samplerParameterf              uintptr
	genFramebuffers                uintptr
	deleteFramebuffers             uintptr
	bindFramebuffer                uintptr
	framebufferTexture2D           uintptr
	framebufferTextureLayer        uintptr
	genRenderbuffers               uintptr
	deleteRenderbuffers            uintptr
	bindRenderbuffer               uintptr
	renderbufferStorageMultisample uintptr
	framebufferRenderbuffer        uintptr
	drawBuffers                    uintptr
	checkFramebufferStatus         uintptr
	blitFramebuffer                uintptr
	readBuffer                     uintptr
	readPixels                     uintptr
	viewport                       uintptr
	depthRangef                    uintptr
	enable                         uintptr
	disable                        uintptr
	scissor                        uintptr
	cullFace                       uintptr
	frontFace                      uintptr
	depthMask                      uintptr
	depthFunc                      uintptr
	polygonOffset                  uintptr
	colorMask                      uintptr
	blendFuncSeparate              uintptr
	blendEquationSeparate          uintptr
	clearBufferfv                  uintptr
	enablei                        uintptr
	disablei                       uintptr
	colorMaski                     uintptr
	blendFuncSeparatei             uintptr
	blendEquationSeparatei         uintptr
	blendColor                     uintptr
	clearColor                     uintptr
	clearDepthf                    uintptr
	clearStencil                   uintptr
	clear                          uintptr
	drawArrays                     uintptr
	drawArraysInstanced            uintptr
	drawElements                   uintptr
	drawElementsInstanced          uintptr
	drawElementsBaseVertex         uintptr
	drawElementsInstancedBaseVert  uintptr
	drawArraysIndirect             uintptr
	drawElementsIndirect           uintptr
	getIntegerv                    uintptr
	getString                      uintptr
	getStringi                     uintptr
	getError                       uintptr
	finish                         uintptr

	// Timer queries.
	genQueries          uintptr
	deleteQueries       uintptr
	beginQuery          uintptr
	endQuery            uintptr
	getQueryiv          uintptr
	getQueryObjectuiv   uintptr
	getQueryObjectui64v uintptr

	// Program binaries.
	programParameteri uintptr
	getProgramBinary  uintptr
	programBinary     uintptr

	// Compute (OpenGL 4.3 Core).
	dispatchCompute         uintptr
	dispatchComputeIndirect uintptr
	memoryBarrier           uintptr
	bindImageTexture        uintptr
	texStorage2D            uintptr
	texStorage3D            uintptr
	mapBufferRange          uintptr
	unmapBuffer             uintptr
	getIntegeri_v           uintptr
	getInteger64v           uintptr
}

var (
	_ glgpu.API              = (*wglGL)(nil)
	_ glgpu.ComputeAPI       = (*wglGL)(nil)
	_ glgpu.TimerAPI         = (*wglGL)(nil)
	_ glgpu.ProgramBinaryAPI = (*wglGL)(nil)
)

func loadWGLProcs() (*wglGL, error) {
	g := &wglGL{}
	var missing string
	req := func(dst *uintptr, name string) {
		p := wglGetProc(name)
		if p == 0 && missing == "" {
			missing = name
		}
		*dst = p
	}
	opt := func(dst *uintptr, name string) {
		*dst = wglGetProc(name)
	}

	req(&g.createShader, "glCreateShader")
	req(&g.shaderSource, "glShaderSource")
	req(&g.compileShader, "glCompileShader")
	req(&g.getShaderiv, "glGetShaderiv")
	req(&g.getShaderInfoLog, "glGetShaderInfoLog")
	req(&g.deleteShader, "glDeleteShader")
	req(&g.createProgram, "glCreateProgram")
	req(&g.attachShader, "glAttachShader")
	req(&g.linkProgram, "glLinkProgram")
	req(&g.getProgramiv, "glGetProgramiv")
	req(&g.getProgramInfoLog, "glGetProgramInfoLog")
	req(&g.deleteProgram, "glDeleteProgram")
	req(&g.useProgram, "glUseProgram")
	req(&g.getUniformLocation, "glGetUniformLocation")
	req(&g.uniform1i, "glUniform1i")
	req(&g.getUniformBlockIndex, "glGetUniformBlockIndex")
	req(&g.uniformBlockBinding, "glUniformBlockBinding")

	req(&g.genBuffers, "glGenBuffers")
	req(&g.deleteBuffers, "glDeleteBuffers")
	req(&g.bindBuffer, "glBindBuffer")
	req(&g.bufferData, "glBufferData")
	req(&g.bufferSubData, "glBufferSubData")
	req(&g.bindBufferBase, "glBindBufferBase")
	req(&g.bindBufferRange, "glBindBufferRange")
	req(&g.copyBufferSubData, "glCopyBufferSubData")

	req(&g.genVertexArrays, "glGenVertexArrays")
	req(&g.deleteVertexArrays, "glDeleteVertexArrays")
	req(&g.bindVertexArray, "glBindVertexArray")
	req(&g.enableVertexAttribArray, "glEnableVertexAttribArray")
	req(&g.disableVertexAttribArray, "glDisableVertexAttribArray")
	req(&g.vertexAttribPointer, "glVertexAttribPointer")
	req(&g.vertexAttribIPointer, "glVertexAttribIPointer")
	req(&g.vertexAttribDivisor, "glVertexAttribDivisor")

	req(&g.genTextures, "glGenTextures")
	req(&g.deleteTextures, "glDeleteTextures")
	req(&g.activeTexture, "glActiveTexture")
	req(&g.bindTexture, "glBindTexture")
	req(&g.pixelStorei, "glPixelStorei")
	req(&g.texImage2D, "glTexImage2D")
	req(&g.texSubImage2D, "glTexSubImage2D")
	req(&g.texImage3D, "glTexImage3D")
	req(&g.texSubImage3D, "glTexSubImage3D")
	opt(&g.compressedTexImage2D, "glCompressedTexImage2D")
	opt(&g.compressedTexSubImage2D, "glCompressedTexSubImage2D")
	opt(&g.compressedTexImage3D, "glCompressedTexImage3D")
	opt(&g.compressedTexSubImage3D, "glCompressedTexSubImage3D")
	opt(&g.copyImageSubData, "glCopyImageSubData")
	req(&g.texParameteri, "glTexParameteri")

	req(&g.genSamplers, "glGenSamplers")
	req(&g.deleteSamplers, "glDeleteSamplers")
	req(&g.bindSampler, "glBindSampler")
	req(&g.samplerParameteri, "glSamplerParameteri")
	req(&g.samplerParameterf, "glSamplerParameterf")

	req(&g.genFramebuffers, "glGenFramebuffers")
	req(&g.deleteFramebuffers, "glDeleteFramebuffers")
	req(&g.bindFramebuffer, "glBindFramebuffer")
	req(&g.framebufferTexture2D, "glFramebufferTexture2D")
	req(&g.framebufferTextureLayer, "glFramebufferTextureLayer")
	req(&g.genRenderbuffers, "glGenRenderbuffers")
	req(&g.deleteRenderbuffers, "glDeleteRenderbuffers")
	req(&g.bindRenderbuffer, "glBindRenderbuffer")
	req(&g.renderbufferStorageMultisample, "glRenderbufferStorageMultisample")
	req(&g.framebufferRenderbuffer, "glFramebufferRenderbuffer")
	req(&g.drawBuffers, "glDrawBuffers")
	req(&g.checkFramebufferStatus, "glCheckFramebufferStatus")
	req(&g.blitFramebuffer, "glBlitFramebuffer")
	req(&g.readBuffer, "glReadBuffer")
	req(&g.readPixels, "glReadPixels")

	req(&g.viewport, "glViewport")
	req(&g.depthRangef, "glDepthRangef")
	req(&g.enable, "glEnable")
	req(&g.disable, "glDisable")
	req(&g.scissor, "glScissor")
	req(&g.cullFace, "glCullFace")
	req(&g.frontFace, "glFrontFace")
	req(&g.depthMask, "glDepthMask")
	req(&g.depthFunc, "glDepthFunc")
	req(&g.polygonOffset, "glPolygonOffset")
	req(&g.colorMask, "glColorMask")
	req(&g.blendFuncSeparate, "glBlendFuncSeparate")
	req(&g.blendEquationSeparate, "glBlendEquationSeparate")
	req(&g.clearBufferfv, "glClearBufferfv")
	req(&g.enablei, "glEnablei")
	req(&g.disablei, "glDisablei")
	req(&g.colorMaski, "glColorMaski")
	req(&g.blendFuncSeparatei, "glBlendFuncSeparatei")
	req(&g.blendEquationSeparatei, "glBlendEquationSeparatei")
	req(&g.blendColor, "glBlendColor")
	req(&g.clearColor, "glClearColor")
	req(&g.clearDepthf, "glClearDepthf")
	req(&g.clearStencil, "glClearStencil")
	req(&g.clear, "glClear")

	req(&g.drawArrays, "glDrawArrays")
	req(&g.drawArraysInstanced, "glDrawArraysInstanced")
	req(&g.drawElements, "glDrawElements")
	req(&g.drawElementsInstanced, "glDrawElementsInstanced")
	req(&g.drawElementsBaseVertex, "glDrawElementsBaseVertex")
	req(&g.drawElementsInstancedBaseVert, "glDrawElementsInstancedBaseVertex")
	opt(&g.drawArraysIndirect, "glDrawArraysIndirect")
	opt(&g.drawElementsIndirect, "glDrawElementsIndirect")

	req(&g.getIntegerv, "glGetIntegerv")
	req(&g.getString, "glGetString")
	req(&g.getStringi, "glGetStringi")
	req(&g.getError, "glGetError")
	req(&g.finish, "glFinish")

	opt(&g.genQueries, "glGenQueries")
	opt(&g.deleteQueries, "glDeleteQueries")
	opt(&g.beginQuery, "glBeginQuery")
	opt(&g.endQuery, "glEndQuery")
	opt(&g.getQueryiv, "glGetQueryiv")
	opt(&g.getQueryObjectuiv, "glGetQueryObjectuiv")
	opt(&g.getQueryObjectui64v, "glGetQueryObjectui64v")

	opt(&g.programParameteri, "glProgramParameteri")
	opt(&g.getProgramBinary, "glGetProgramBinary")
	opt(&g.programBinary, "glProgramBinary")

	req(&g.dispatchCompute, "glDispatchCompute")
	req(&g.dispatchComputeIndirect, "glDispatchComputeIndirect")
	req(&g.memoryBarrier, "glMemoryBarrier")
	req(&g.bindImageTexture, "glBindImageTexture")
	req(&g.texStorage2D, "glTexStorage2D")
	req(&g.texStorage3D, "glTexStorage3D")
	req(&g.mapBufferRange, "glMapBufferRange")
	req(&g.unmapBuffer, "glUnmapBuffer")
	req(&g.getIntegeri_v, "glGetIntegeri_v")
	req(&g.getInteger64v, "glGetInteger64v")

	if missing != "" {
		return nil, fmt.Errorf("OpenGL 4.3 missing entry point %s", missing)
	}
	return g, nil
}

// --- glgpu.API implementation ---

func (g *wglGL) CreateShader(kind uint32) uint32 {
	r, _, _ := syscall.SyscallN(g.createShader, uintptr(kind))
	return uint32(r)
}
func (g *wglGL) ShaderSource(shader uint32, src string) {
	b := []byte(src)
	var ptr *byte
	if len(b) > 0 {
		ptr = &b[0]
	}
	n := int32(len(b))
	syscall.SyscallN(g.shaderSource, uintptr(shader), 1, uintptr(unsafe.Pointer(&ptr)), uintptr(unsafe.Pointer(&n)))
	runtime.KeepAlive(b)
}
func (g *wglGL) CompileShader(shader uint32) { syscall.SyscallN(g.compileShader, uintptr(shader)) }
func (g *wglGL) GetShaderiv(shader, pname uint32) int32 {
	var v int32
	syscall.SyscallN(g.getShaderiv, uintptr(shader), uintptr(pname), uintptr(unsafe.Pointer(&v)))
	return v
}
func (g *wglGL) GetShaderInfoLog(shader uint32) string {
	n := g.GetShaderiv(shader, wglGLInfoLogLength)
	if n <= 1 {
		return ""
	}
	buf := make([]byte, n)
	var written int32
	syscall.SyscallN(g.getShaderInfoLog, uintptr(shader), uintptr(n), uintptr(unsafe.Pointer(&written)), uintptr(unsafe.Pointer(&buf[0])))
	if written < 0 || int(written) > len(buf) {
		written = int32(len(buf))
	}
	return string(buf[:written])
}
func (g *wglGL) DeleteShader(shader uint32) { syscall.SyscallN(g.deleteShader, uintptr(shader)) }
func (g *wglGL) CreateProgram() uint32 {
	r, _, _ := syscall.SyscallN(g.createProgram)
	return uint32(r)
}
func (g *wglGL) AttachShader(prog, shader uint32) {
	syscall.SyscallN(g.attachShader, uintptr(prog), uintptr(shader))
}
func (g *wglGL) LinkProgram(prog uint32) { syscall.SyscallN(g.linkProgram, uintptr(prog)) }
func (g *wglGL) GetProgramiv(prog, pname uint32) int32 {
	var v int32
	syscall.SyscallN(g.getProgramiv, uintptr(prog), uintptr(pname), uintptr(unsafe.Pointer(&v)))
	return v
}
func (g *wglGL) GetProgramInfoLog(prog uint32) string {
	n := g.GetProgramiv(prog, wglGLInfoLogLength)
	if n <= 1 {
		return ""
	}
	buf := make([]byte, n)
	var written int32
	syscall.SyscallN(g.getProgramInfoLog, uintptr(prog), uintptr(n), uintptr(unsafe.Pointer(&written)), uintptr(unsafe.Pointer(&buf[0])))
	if written < 0 || int(written) > len(buf) {
		written = int32(len(buf))
	}
	return string(buf[:written])
}
func (g *wglGL) DeleteProgram(prog uint32) { syscall.SyscallN(g.deleteProgram, uintptr(prog)) }
func (g *wglGL) UseProgram(prog uint32)    { syscall.SyscallN(g.useProgram, uintptr(prog)) }
func (g *wglGL) GetUniformLocation(prog uint32, name string) int32 {
	b := append([]byte(name), 0)
	r, _, _ := syscall.SyscallN(g.getUniformLocation, uintptr(prog), uintptr(unsafe.Pointer(&b[0])))
	runtime.KeepAlive(b)
	return int32(r)
}
func (g *wglGL) Uniform1i(loc, v int32) { syscall.SyscallN(g.uniform1i, uintptr(loc), uintptr(v)) }
func (g *wglGL) GetUniformBlockIndex(prog uint32, name string) uint32 {
	b := append([]byte(name), 0)
	r, _, _ := syscall.SyscallN(g.getUniformBlockIndex, uintptr(prog), uintptr(unsafe.Pointer(&b[0])))
	runtime.KeepAlive(b)
	return uint32(r)
}
func (g *wglGL) UniformBlockBinding(prog, index, binding uint32) {
	syscall.SyscallN(g.uniformBlockBinding, uintptr(prog), uintptr(index), uintptr(binding))
}

func (g *wglGL) GenBuffer() uint32 {
	var id uint32
	syscall.SyscallN(g.genBuffers, 1, uintptr(unsafe.Pointer(&id)))
	return id
}
func (g *wglGL) DeleteBuffer(id uint32) {
	syscall.SyscallN(g.deleteBuffers, 1, uintptr(unsafe.Pointer(&id)))
}
func (g *wglGL) BindBuffer(target, id uint32) {
	syscall.SyscallN(g.bindBuffer, uintptr(target), uintptr(id))
}
func (g *wglGL) BufferData(target uint32, size int, data []byte, usage uint32) {
	syscall.SyscallN(g.bufferData, uintptr(target), uintptr(size), wglSlicePtr(data), uintptr(usage))
	runtime.KeepAlive(data)
}
func (g *wglGL) BufferSubData(target uint32, offset int, data []byte) {
	if len(data) == 0 {
		return
	}
	syscall.SyscallN(g.bufferSubData, uintptr(target), uintptr(offset), uintptr(len(data)), wglSlicePtr(data))
	runtime.KeepAlive(data)
}
func (g *wglGL) BindBufferBase(target, index, id uint32) {
	syscall.SyscallN(g.bindBufferBase, uintptr(target), uintptr(index), uintptr(id))
}
func (g *wglGL) BindBufferRange(target, index, id uint32, offset, size int) {
	syscall.SyscallN(g.bindBufferRange, uintptr(target), uintptr(index), uintptr(id), uintptr(offset), uintptr(size))
}
func (g *wglGL) CopyBufferSubData(readTarget, writeTarget uint32, readOffset, writeOffset, size int) {
	syscall.SyscallN(g.copyBufferSubData, uintptr(readTarget), uintptr(writeTarget), uintptr(readOffset), uintptr(writeOffset), uintptr(size))
}

func (g *wglGL) GenVertexArray() uint32 {
	var id uint32
	syscall.SyscallN(g.genVertexArrays, 1, uintptr(unsafe.Pointer(&id)))
	return id
}
func (g *wglGL) DeleteVertexArray(id uint32) {
	syscall.SyscallN(g.deleteVertexArrays, 1, uintptr(unsafe.Pointer(&id)))
}
func (g *wglGL) BindVertexArray(id uint32) { syscall.SyscallN(g.bindVertexArray, uintptr(id)) }
func (g *wglGL) EnableVertexAttribArray(index uint32) {
	syscall.SyscallN(g.enableVertexAttribArray, uintptr(index))
}
func (g *wglGL) DisableVertexAttribArray(index uint32) {
	syscall.SyscallN(g.disableVertexAttribArray, uintptr(index))
}
func (g *wglGL) VertexAttribPointer(index uint32, size int32, typ uint32, normalized bool, stride int32, offset uintptr) {
	syscall.SyscallN(g.vertexAttribPointer, uintptr(index), uintptr(size), uintptr(typ), wglBool(normalized), uintptr(stride), offset)
}
func (g *wglGL) VertexAttribIPointer(index uint32, size int32, typ uint32, stride int32, offset uintptr) {
	syscall.SyscallN(g.vertexAttribIPointer, uintptr(index), uintptr(size), uintptr(typ), uintptr(stride), offset)
}
func (g *wglGL) VertexAttribDivisor(index, divisor uint32) {
	syscall.SyscallN(g.vertexAttribDivisor, uintptr(index), uintptr(divisor))
}

func (g *wglGL) GenTexture() uint32 {
	var id uint32
	syscall.SyscallN(g.genTextures, 1, uintptr(unsafe.Pointer(&id)))
	return id
}
func (g *wglGL) DeleteTexture(id uint32) {
	syscall.SyscallN(g.deleteTextures, 1, uintptr(unsafe.Pointer(&id)))
}
func (g *wglGL) ActiveTexture(unit uint32) { syscall.SyscallN(g.activeTexture, uintptr(unit)) }
func (g *wglGL) BindTexture(target, id uint32) {
	syscall.SyscallN(g.bindTexture, uintptr(target), uintptr(id))
}
func (g *wglGL) PixelStorei(pname uint32, p int32) {
	syscall.SyscallN(g.pixelStorei, uintptr(pname), uintptr(p))
}
func (g *wglGL) TexImage2D(target uint32, level, internalFormat, width, height, border int32, format, typ uint32, data []byte) {
	syscall.SyscallN(g.texImage2D, uintptr(target), uintptr(level), uintptr(internalFormat), uintptr(width), uintptr(height), uintptr(border), uintptr(format), uintptr(typ), wglSlicePtr(data))
	runtime.KeepAlive(data)
}
func (g *wglGL) TexSubImage2D(target uint32, level, x, y, width, height int32, format, typ uint32, data []byte) {
	syscall.SyscallN(g.texSubImage2D, uintptr(target), uintptr(level), uintptr(x), uintptr(y), uintptr(width), uintptr(height), uintptr(format), uintptr(typ), wglSlicePtr(data))
	runtime.KeepAlive(data)
}
func (g *wglGL) TexSubImage2DOffset(target uint32, level, x, y, width, height int32, format, typ uint32, offset uintptr) {
	syscall.SyscallN(g.texSubImage2D, uintptr(target), uintptr(level), uintptr(x), uintptr(y), uintptr(width), uintptr(height), uintptr(format), uintptr(typ), offset)
}
func (g *wglGL) TexImage3D(target uint32, level, internalFormat, width, height, depth, border int32, format, typ uint32, data []byte) {
	syscall.SyscallN(g.texImage3D, uintptr(target), uintptr(level), uintptr(internalFormat), uintptr(width), uintptr(height), uintptr(depth), uintptr(border), uintptr(format), uintptr(typ), wglSlicePtr(data))
	runtime.KeepAlive(data)
}
func (g *wglGL) TexSubImage3D(target uint32, level, x, y, z, width, height, depth int32, format, typ uint32, data []byte) {
	syscall.SyscallN(g.texSubImage3D, uintptr(target), uintptr(level), uintptr(x), uintptr(y), uintptr(z), uintptr(width), uintptr(height), uintptr(depth), uintptr(format), uintptr(typ), wglSlicePtr(data))
	runtime.KeepAlive(data)
}
func (g *wglGL) TexSubImage3DOffset(target uint32, level, x, y, z, width, height, depth int32, format, typ uint32, offset uintptr) {
	syscall.SyscallN(g.texSubImage3D, uintptr(target), uintptr(level), uintptr(x), uintptr(y), uintptr(z), uintptr(width), uintptr(height), uintptr(depth), uintptr(format), uintptr(typ), offset)
}
func (g *wglGL) CompressedTexImage2D(target uint32, level int32, internalFormat uint32, width, height, border, imageSize int32, data []byte) {
	if g.compressedTexImage2D != 0 {
		syscall.SyscallN(g.compressedTexImage2D, uintptr(target), uintptr(level), uintptr(internalFormat), uintptr(width), uintptr(height), uintptr(border), uintptr(imageSize), wglSlicePtr(data))
		runtime.KeepAlive(data)
	}
}
func (g *wglGL) CompressedTexSubImage2D(target uint32, level, x, y, width, height int32, format uint32, imageSize int32, data []byte) {
	if g.compressedTexSubImage2D != 0 {
		syscall.SyscallN(g.compressedTexSubImage2D, uintptr(target), uintptr(level), uintptr(x), uintptr(y), uintptr(width), uintptr(height), uintptr(format), uintptr(imageSize), wglSlicePtr(data))
		runtime.KeepAlive(data)
	}
}
func (g *wglGL) CompressedTexImage3D(target uint32, level int32, internalFormat uint32, width, height, depth, border, imageSize int32, data []byte) {
	if g.compressedTexImage3D != 0 {
		syscall.SyscallN(g.compressedTexImage3D, uintptr(target), uintptr(level), uintptr(internalFormat), uintptr(width), uintptr(height), uintptr(depth), uintptr(border), uintptr(imageSize), wglSlicePtr(data))
		runtime.KeepAlive(data)
	}
}
func (g *wglGL) CompressedTexSubImage3D(target uint32, level, x, y, z, width, height, depth int32, format uint32, imageSize int32, data []byte) {
	if g.compressedTexSubImage3D != 0 {
		syscall.SyscallN(g.compressedTexSubImage3D, uintptr(target), uintptr(level), uintptr(x), uintptr(y), uintptr(z), uintptr(width), uintptr(height), uintptr(depth), uintptr(format), uintptr(imageSize), wglSlicePtr(data))
		runtime.KeepAlive(data)
	}
}

// SupportsCopyImage reports whether the function is there, as it is in every OpenGL 4.3 context, the least a wglGL runs on.
func (g *wglGL) SupportsCopyImage() bool { return g.copyImageSubData != 0 }
func (g *wglGL) CopyImageSubData(src, srcTarget uint32, srcLevel, srcX, srcY, srcZ int32, dst, dstTarget uint32, dstLevel, dstX, dstY, dstZ, width, height, depth int32) {
	syscall.SyscallN(g.copyImageSubData, uintptr(src), uintptr(srcTarget), uintptr(srcLevel), uintptr(srcX), uintptr(srcY), uintptr(srcZ), uintptr(dst), uintptr(dstTarget), uintptr(dstLevel), uintptr(dstX), uintptr(dstY), uintptr(dstZ), uintptr(width), uintptr(height), uintptr(depth))
}
func (g *wglGL) TexParameteri(target, pname uint32, param int32) {
	syscall.SyscallN(g.texParameteri, uintptr(target), uintptr(pname), uintptr(param))
}
func (g *wglGL) EGLImageTargetTexture2D(target uint32, image uintptr) {}

func (g *wglGL) GenSampler() uint32 {
	var id uint32
	syscall.SyscallN(g.genSamplers, 1, uintptr(unsafe.Pointer(&id)))
	return id
}
func (g *wglGL) DeleteSampler(id uint32) {
	syscall.SyscallN(g.deleteSamplers, 1, uintptr(unsafe.Pointer(&id)))
}
func (g *wglGL) BindSampler(unit, sampler uint32) {
	syscall.SyscallN(g.bindSampler, uintptr(unit), uintptr(sampler))
}
func (g *wglGL) SamplerParameteri(sampler, pname uint32, param int32) {
	syscall.SyscallN(g.samplerParameteri, uintptr(sampler), uintptr(pname), uintptr(param))
}
func (g *wglGL) SamplerParameterf(sampler, pname uint32, param float32) {
	callProcF(g.samplerParameterf, 0b100, uintptr(sampler), uintptr(pname), f32(param))
}

func (g *wglGL) GenFramebuffer() uint32 {
	var id uint32
	syscall.SyscallN(g.genFramebuffers, 1, uintptr(unsafe.Pointer(&id)))
	return id
}
func (g *wglGL) DeleteFramebuffer(id uint32) {
	syscall.SyscallN(g.deleteFramebuffers, 1, uintptr(unsafe.Pointer(&id)))
}
func (g *wglGL) BindFramebuffer(target, id uint32) {
	syscall.SyscallN(g.bindFramebuffer, uintptr(target), uintptr(id))
}
func (g *wglGL) FramebufferTexture2D(target, attachment, texTarget, texture uint32, level int32) {
	syscall.SyscallN(g.framebufferTexture2D, uintptr(target), uintptr(attachment), uintptr(texTarget), uintptr(texture), uintptr(level))
}
func (g *wglGL) FramebufferTextureLayer(target, attachment, texture uint32, level, layer int32) {
	syscall.SyscallN(g.framebufferTextureLayer, uintptr(target), uintptr(attachment), uintptr(texture), uintptr(level), uintptr(layer))
}
func (g *wglGL) GenRenderbuffer() uint32 {
	var id uint32
	syscall.SyscallN(g.genRenderbuffers, 1, uintptr(unsafe.Pointer(&id)))
	return id
}
func (g *wglGL) DeleteRenderbuffer(id uint32) {
	syscall.SyscallN(g.deleteRenderbuffers, 1, uintptr(unsafe.Pointer(&id)))
}
func (g *wglGL) BindRenderbuffer(target, id uint32) {
	syscall.SyscallN(g.bindRenderbuffer, uintptr(target), uintptr(id))
}
func (g *wglGL) RenderbufferStorageMultisample(target uint32, samples int32, internalFormat uint32, width, height int32) {
	syscall.SyscallN(g.renderbufferStorageMultisample, uintptr(target), uintptr(samples), uintptr(internalFormat), uintptr(width), uintptr(height))
}
func (g *wglGL) FramebufferRenderbuffer(target, attachment, renderbufferTarget, renderbuffer uint32) {
	syscall.SyscallN(g.framebufferRenderbuffer, uintptr(target), uintptr(attachment), uintptr(renderbufferTarget), uintptr(renderbuffer))
}
func (g *wglGL) DrawBuffers(bufs []uint32) {
	if len(bufs) == 0 {
		syscall.SyscallN(g.drawBuffers, 0, 0)
		return
	}
	syscall.SyscallN(g.drawBuffers, uintptr(len(bufs)), uintptr(unsafe.Pointer(&bufs[0])))
	runtime.KeepAlive(bufs)
}
func (g *wglGL) CheckFramebufferStatus(target uint32) uint32 {
	r, _, _ := syscall.SyscallN(g.checkFramebufferStatus, uintptr(target))
	return uint32(r)
}
func (g *wglGL) BlitFramebuffer(srcX0, srcY0, srcX1, srcY1, dstX0, dstY0, dstX1, dstY1 int32, mask, filter uint32) {
	syscall.SyscallN(g.blitFramebuffer, uintptr(srcX0), uintptr(srcY0), uintptr(srcX1), uintptr(srcY1), uintptr(dstX0), uintptr(dstY0), uintptr(dstX1), uintptr(dstY1), uintptr(mask), uintptr(filter))
}
func (g *wglGL) ReadBuffer(src uint32) { syscall.SyscallN(g.readBuffer, uintptr(src)) }
func (g *wglGL) ReadPixels(x, y, width, height int32, format, typ uint32, dst []byte) {
	if len(dst) == 0 {
		return
	}
	syscall.SyscallN(g.readPixels, uintptr(x), uintptr(y), uintptr(width), uintptr(height), uintptr(format), uintptr(typ), uintptr(unsafe.Pointer(&dst[0])))
	runtime.KeepAlive(dst)
}

func (g *wglGL) Viewport(x, y, width, height int32) {
	syscall.SyscallN(g.viewport, uintptr(x), uintptr(y), uintptr(width), uintptr(height))
}
func (g *wglGL) DepthRangef(near, far float32) {
	callProcF(g.depthRangef, 0b11, f32(near), f32(far))
}
func (g *wglGL) Enable(cap uint32)  { syscall.SyscallN(g.enable, uintptr(cap)) }
func (g *wglGL) Disable(cap uint32) { syscall.SyscallN(g.disable, uintptr(cap)) }
func (g *wglGL) Scissor(x, y, width, height int32) {
	syscall.SyscallN(g.scissor, uintptr(x), uintptr(y), uintptr(width), uintptr(height))
}
func (g *wglGL) CullFace(mode uint32)  { syscall.SyscallN(g.cullFace, uintptr(mode)) }
func (g *wglGL) FrontFace(mode uint32) { syscall.SyscallN(g.frontFace, uintptr(mode)) }
func (g *wglGL) DepthMask(flag bool)   { syscall.SyscallN(g.depthMask, wglBool(flag)) }
func (g *wglGL) DepthFunc(fn uint32)   { syscall.SyscallN(g.depthFunc, uintptr(fn)) }
func (g *wglGL) PolygonOffset(factor, units float32) {
	callProcF(g.polygonOffset, 0b11, f32(factor), f32(units))
}
func (g *wglGL) ColorMask(r, gr, b, a bool) {
	syscall.SyscallN(g.colorMask, wglBool(r), wglBool(gr), wglBool(b), wglBool(a))
}
func (g *wglGL) BlendFuncSeparate(srcRGB, dstRGB, srcAlpha, dstAlpha uint32) {
	syscall.SyscallN(g.blendFuncSeparate, uintptr(srcRGB), uintptr(dstRGB), uintptr(srcAlpha), uintptr(dstAlpha))
}
func (g *wglGL) BlendEquationSeparate(modeRGB, modeAlpha uint32) {
	syscall.SyscallN(g.blendEquationSeparate, uintptr(modeRGB), uintptr(modeAlpha))
}
func (g *wglGL) ClearBufferfv(buffer uint32, drawBuffer int32, value *[4]float32) {
	syscall.SyscallN(g.clearBufferfv, uintptr(buffer), uintptr(drawBuffer), uintptr(unsafe.Pointer(value)))
}

// SupportsIndexedBlend is always true: these are OpenGL 4.0, and this backend requires 4.3.
func (g *wglGL) SupportsIndexedBlend() bool { return true }
func (g *wglGL) Enablei(cap, index uint32) {
	syscall.SyscallN(g.enablei, uintptr(cap), uintptr(index))
}
func (g *wglGL) Disablei(cap, index uint32) {
	syscall.SyscallN(g.disablei, uintptr(cap), uintptr(index))
}
func (g *wglGL) ColorMaski(index uint32, r, gr, b, a bool) {
	syscall.SyscallN(g.colorMaski, uintptr(index), wglBool(r), wglBool(gr), wglBool(b), wglBool(a))
}
func (g *wglGL) BlendFuncSeparatei(index, srcRGB, dstRGB, srcAlpha, dstAlpha uint32) {
	syscall.SyscallN(g.blendFuncSeparatei, uintptr(index), uintptr(srcRGB), uintptr(dstRGB), uintptr(srcAlpha), uintptr(dstAlpha))
}
func (g *wglGL) BlendEquationSeparatei(index, modeRGB, modeAlpha uint32) {
	syscall.SyscallN(g.blendEquationSeparatei, uintptr(index), uintptr(modeRGB), uintptr(modeAlpha))
}
func (g *wglGL) BlendColor(r, gr, b, a float32) {
	callProcF(g.blendColor, 0b1111, f32(r), f32(gr), f32(b), f32(a))
}
func (g *wglGL) ClearColor(r, gr, b, a float32) {
	callProcF(g.clearColor, 0b1111, f32(r), f32(gr), f32(b), f32(a))
}
func (g *wglGL) ClearDepthf(d float32) { callProcF(g.clearDepthf, 0b1, f32(d)) }
func (g *wglGL) ClearStencil(s int32)  { syscall.SyscallN(g.clearStencil, uintptr(s)) }
func (g *wglGL) Clear(mask uint32)     { syscall.SyscallN(g.clear, uintptr(mask)) }

func (g *wglGL) DrawArrays(mode uint32, first, count int32) {
	syscall.SyscallN(g.drawArrays, uintptr(mode), uintptr(first), uintptr(count))
}
func (g *wglGL) DrawArraysInstanced(mode uint32, first, count, instanceCount int32) {
	syscall.SyscallN(g.drawArraysInstanced, uintptr(mode), uintptr(first), uintptr(count), uintptr(instanceCount))
}
func (g *wglGL) DrawElements(mode uint32, count int32, typ uint32, offset uintptr) {
	syscall.SyscallN(g.drawElements, uintptr(mode), uintptr(count), uintptr(typ), offset)
}
func (g *wglGL) DrawElementsInstanced(mode uint32, count int32, typ uint32, offset uintptr, instanceCount int32) {
	syscall.SyscallN(g.drawElementsInstanced, uintptr(mode), uintptr(count), uintptr(typ), offset, uintptr(instanceCount))
}
func (g *wglGL) DrawElementsBaseVertex(mode uint32, count int32, typ uint32, offset uintptr, baseVertex int32) {
	syscall.SyscallN(g.drawElementsBaseVertex, uintptr(mode), uintptr(count), uintptr(typ), offset, uintptr(baseVertex))
}
func (g *wglGL) DrawElementsInstancedBaseVertex(mode uint32, count int32, typ uint32, offset uintptr, instanceCount, baseVertex int32) {
	syscall.SyscallN(g.drawElementsInstancedBaseVert, uintptr(mode), uintptr(count), uintptr(typ), offset, uintptr(instanceCount), uintptr(baseVertex))
}
func (g *wglGL) DrawArraysIndirect(mode uint32, offset uintptr) {
	if g.drawArraysIndirect != 0 {
		syscall.SyscallN(g.drawArraysIndirect, uintptr(mode), offset)
	}
}
func (g *wglGL) DrawElementsIndirect(mode uint32, typ uint32, offset uintptr) {
	if g.drawElementsIndirect != 0 {
		syscall.SyscallN(g.drawElementsIndirect, uintptr(mode), uintptr(typ), offset)
	}
}

func (g *wglGL) GetIntegerv(pname uint32) int32 {
	var v int32
	syscall.SyscallN(g.getIntegerv, uintptr(pname), uintptr(unsafe.Pointer(&v)))
	return v
}
func (g *wglGL) GetError() uint32 {
	r, _, _ := syscall.SyscallN(g.getError)
	return uint32(r)
}
func (g *wglGL) Finish() { syscall.SyscallN(g.finish) }

func (g *wglGL) glString(name uint32) string {
	r, _, _ := syscall.SyscallN(g.getString, uintptr(name))
	return cStringFromPtr(r)
}

func (g *wglGL) extensions() map[string]bool {
	exts := map[string]bool{}
	n := g.GetIntegerv(glgpu.GLNumExtensions)
	for i := range n {
		r, _, _ := syscall.SyscallN(g.getStringi, glgpu.GLExtensions, uintptr(uint32(i)))
		if s := cStringFromPtr(r); s != "" {
			exts[s] = true
		}
	}
	return exts
}

// --- glgpu.TimerAPI ---

func (g *wglGL) SupportsTimerQueries() (supported, hasDisjoint bool) {
	if g.genQueries == 0 || g.deleteQueries == 0 || g.beginQuery == 0 || g.endQuery == 0 || g.getQueryiv == 0 || g.getQueryObjectuiv == 0 || g.getQueryObjectui64v == 0 {
		return false, false
	}
	var bits int32
	syscall.SyscallN(g.getQueryiv, glgpu.GLTimeElapsed, glgpu.GLQueryCounterBits, uintptr(unsafe.Pointer(&bits)))
	if bits <= 0 {
		return false, false
	}
	return true, g.extensions()["GL_EXT_disjoint_timer_query"]
}
func (g *wglGL) GenQuery() uint32 {
	var id uint32
	syscall.SyscallN(g.genQueries, 1, uintptr(unsafe.Pointer(&id)))
	return id
}
func (g *wglGL) DeleteQuery(id uint32) {
	syscall.SyscallN(g.deleteQueries, 1, uintptr(unsafe.Pointer(&id)))
}
func (g *wglGL) BeginQuery(target, id uint32) {
	syscall.SyscallN(g.beginQuery, uintptr(target), uintptr(id))
}
func (g *wglGL) EndQuery(target uint32) { syscall.SyscallN(g.endQuery, uintptr(target)) }
func (g *wglGL) QueryResultAvailable(id uint32) bool {
	var avail uint32
	syscall.SyscallN(g.getQueryObjectuiv, uintptr(id), glgpu.GLQueryResultAvailable, uintptr(unsafe.Pointer(&avail)))
	return avail != 0
}
func (g *wglGL) QueryResultUI64(id uint32) uint64 {
	var ns uint64
	syscall.SyscallN(g.getQueryObjectui64v, uintptr(id), glgpu.GLQueryResult, uintptr(unsafe.Pointer(&ns)))
	return ns
}

// --- glgpu.ProgramBinaryAPI ---

func (g *wglGL) SupportsProgramBinary() bool {
	if g.getProgramBinary == 0 || g.programBinary == 0 {
		return false
	}
	return g.GetIntegerv(glgpu.GLNumProgramBinaryFormats) > 0
}
func (g *wglGL) ProgramBinaryHint(prog uint32) {
	if g.programParameteri != 0 {
		syscall.SyscallN(g.programParameteri, uintptr(prog), glgpu.GLProgramBinaryRetrievableHint, glgpu.GLTrue)
	}
}
func (g *wglGL) ProgramBinary(prog uint32, binaryFormat uint32, data []byte) {
	if g.programBinary == 0 || len(data) == 0 {
		return
	}
	syscall.SyscallN(g.programBinary, uintptr(prog), uintptr(binaryFormat), uintptr(unsafe.Pointer(&data[0])), uintptr(int32(len(data))))
	runtime.KeepAlive(data)
}
func (g *wglGL) GetProgramBinary(prog uint32) (uint32, []byte, bool) {
	if g.getProgramBinary == 0 {
		return 0, nil, false
	}
	n := g.GetProgramiv(prog, glgpu.GLProgramBinaryLength)
	if n <= 0 {
		return 0, nil, false
	}
	buf := make([]byte, n)
	var written int32
	var binFmt uint32
	syscall.SyscallN(g.getProgramBinary, uintptr(prog), uintptr(n), uintptr(unsafe.Pointer(&written)), uintptr(unsafe.Pointer(&binFmt)), uintptr(unsafe.Pointer(&buf[0])))
	if written <= 0 || int(written) > len(buf) {
		return 0, nil, false
	}
	return binFmt, buf[:written], true
}

// --- glgpu.ComputeAPI ---

func (g *wglGL) SupportsCompute() bool {
	if g.dispatchCompute == 0 || g.dispatchComputeIndirect == 0 || g.memoryBarrier == 0 ||
		g.bindImageTexture == 0 || g.texStorage2D == 0 || g.texStorage3D == 0 || g.mapBufferRange == 0 ||
		g.unmapBuffer == 0 || g.getIntegeri_v == 0 || g.getInteger64v == 0 {
		return false
	}
	major := g.GetIntegerv(glgpu.GLMajorVersion)
	minor := g.GetIntegerv(glgpu.GLMinorVersion)
	if major < 4 || (major == 4 && minor < 3) {
		return false
	}
	return g.GetIntegerv(glgpu.GLMaxComputeShaderStorageBlocks) > 0
}
func (g *wglGL) DispatchCompute(x, y, z uint32) {
	syscall.SyscallN(g.dispatchCompute, uintptr(x), uintptr(y), uintptr(z))
}
func (g *wglGL) DispatchComputeIndirect(offset uintptr) {
	syscall.SyscallN(g.dispatchComputeIndirect, offset)
}
func (g *wglGL) MemoryBarrier(barriers uint32) { syscall.SyscallN(g.memoryBarrier, uintptr(barriers)) }
func (g *wglGL) BindImageTexture(unit, texture uint32, level int32, layered bool, layer int32, access, format uint32) {
	syscall.SyscallN(g.bindImageTexture, uintptr(unit), uintptr(texture), uintptr(level), wglBool(layered), uintptr(layer), uintptr(access), uintptr(format))
}
func (g *wglGL) TexStorage2D(target uint32, levels int32, internalFormat uint32, width, height int32) {
	syscall.SyscallN(g.texStorage2D, uintptr(target), uintptr(levels), uintptr(internalFormat), uintptr(width), uintptr(height))
}
func (g *wglGL) TexStorage3D(target uint32, levels int32, internalFormat uint32, width, height, depth int32) {
	syscall.SyscallN(g.texStorage3D, uintptr(target), uintptr(levels), uintptr(internalFormat), uintptr(width), uintptr(height), uintptr(depth))
}
func (g *wglGL) MapBufferRangeRead(target uint32, offset, length int) ([]byte, bool) {
	if g.mapBufferRange == 0 || g.unmapBuffer == 0 || length <= 0 {
		return nil, false
	}
	r, _, _ := syscall.SyscallN(g.mapBufferRange, uintptr(target), uintptr(offset), uintptr(length), glgpu.GLMapReadBit)
	if r == 0 {
		return nil, false
	}
	p := *(**byte)(unsafe.Pointer(&r))
	out := make([]byte, length)
	copy(out, unsafe.Slice(p, length))
	syscall.SyscallN(g.unmapBuffer, uintptr(target))
	return out, true
}
func (g *wglGL) GetIntegeri_v(target, index uint32) int32 {
	var v int32
	syscall.SyscallN(g.getIntegeri_v, uintptr(target), uintptr(index), uintptr(unsafe.Pointer(&v)))
	return v
}
func (g *wglGL) GetInteger64v(pname uint32) int64 {
	var v int64
	syscall.SyscallN(g.getInteger64v, uintptr(pname), uintptr(unsafe.Pointer(&v)))
	return v
}

// --- WGL OpenGL 4.3+ runner (shared by gpu.NewHardwareRenderer and gpu.View) ---

type wglSurfaceFrame struct {
	width, height uint32
	bgra          []byte // top-down premultiplied/straight BGRA8 pixels for Direct2D compositing
}

// wglRunner owns an OpenGL 4.3+ Core WGL context on a dedicated OS thread and executes driver.GPUFrame batches through glgpu.Context.
type wglRunner struct {
	work         chan func()
	done         chan struct{}
	emit         func(*driver.GPUEvent)
	onPresent    func(wglSurfaceFrame) // optional callback when a windowed gpu.View updates its swapchain
	onLost       func(*wglRunner)      // optional callback when OpenGL runs out of memory so a gpu.View can recover
	ready        *driver.GPUEvent
	sourceCtx    context.Context
	sourceCancel context.CancelFunc
	sourceWG     sync.WaitGroup

	// The fields below belong exclusively to the locked render goroutine.
	hwnd, hdc, hrc    uintptr
	api               *wglGL
	gl                *glgpu.Context
	fbo, color, depth uint32
	msaa              glgpu.SwapchainMSAA
	single            bool // whether the device's surface has 1 sample a pixel, whatever cfg asks for
	cfg               driver.GPUViewConfig
	generation        uint32
	width, height     int32
	lost              bool // whether it reported GPUEventDeviceLost
}

var _ driver.GPUHeadless = (*wglRunner)(nil)

func newWGLRunner(cfg driver.GPUViewConfig, width, height int, emit func(*driver.GPUEvent), onPresent func(wglSurfaceFrame)) (*wglRunner, error) {
	return newWGLRunnerGen(cfg, 1, width, height, emit, onPresent, nil)
}

func newWGLRunnerGen(cfg driver.GPUViewConfig, generation uint32, width, height int, emit func(*driver.GPUEvent), onPresent func(wglSurfaceFrame), onLost func(*wglRunner)) (*wglRunner, error) {
	if err := opengl32.Load(); err != nil {
		return nil, err
	}
	if generation == 0 {
		generation = 1
	}
	if width <= 0 {
		width = 1
	}
	if height <= 0 {
		height = 1
	}
	sctx, scancel := context.WithCancel(context.Background())
	r := &wglRunner{
		work:         make(chan func(), 64),
		done:         make(chan struct{}),
		emit:         emit,
		onPresent:    onPresent,
		onLost:       onLost,
		cfg:          cfg,
		generation:   generation,
		width:        int32(width),
		height:       int32(height),
		sourceCtx:    sctx,
		sourceCancel: scancel,
	}
	started := make(chan error, 1)
	go r.loop(started)
	if err := <-started; err != nil {
		scancel()
		return nil, err
	}
	return r, nil
}

func (r *wglRunner) loop(started chan<- error) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	defer close(r.done)
	if err := r.start(); err != nil {
		r.stop()
		started <- err
		return
	}
	started <- nil
	for fn := range r.work {
		fn()
	}
	r.stop()
}

func (r *wglRunner) start() error {
	inst, className := ensureWGLDummyClass()
	hwnd, _, err := createWindowExW.Call(0, uintptr(unsafe.Pointer(className)), 0, wglWSPopup, 0, 0, 1, 1, 0, 0, inst, 0)
	if hwnd == 0 {
		return fmt.Errorf("WGL dummy window creation failed: %v", err)
	}
	r.hwnd = hwnd
	hdc, _, _ := captureGetDC.Call(hwnd)
	if hdc == 0 {
		return errors.New("WGL GetDC failed")
	}
	r.hdc = hdc

	pfd := pixelFormatDescriptor{
		size:        uint16(unsafe.Sizeof(pixelFormatDescriptor{})),
		version:     1,
		flags:       wglPFDDrawToWindow | wglPFDSupportOpenGL | wglPFDDoubleBuffer,
		pixelType:   wglPFDTypeRGBA,
		colorBits:   32,
		alphaBits:   8,
		depthBits:   24,
		stencilBits: 8,
		layerType:   wglPFDMainPlane,
	}
	pf, _, _ := gdiChoosePixelFormat.Call(hdc, uintptr(unsafe.Pointer(&pfd)))
	if pf == 0 {
		return errors.New("WGL ChoosePixelFormat failed")
	}
	if ok, _, _ := gdiSetPixelFormat.Call(hdc, pf, uintptr(unsafe.Pointer(&pfd))); ok == 0 {
		return errors.New("WGL SetPixelFormat failed")
	}

	bootRC, _, _ := wglCreateContext.Call(hdc)
	if bootRC == 0 {
		return errors.New("WGL bootstrap context creation failed")
	}
	if ok, _, _ := wglMakeCurrent.Call(hdc, bootRC); ok == 0 {
		wglDeleteContext.Call(bootRC)
		return errors.New("WGL bootstrap wglMakeCurrent failed")
	}
	createAttribs := wglGetProc("wglCreateContextAttribsARB")
	if createAttribs == 0 {
		wglMakeCurrent.Call(0, 0)
		wglDeleteContext.Call(bootRC)
		return errors.New("WGL driver lacks wglCreateContextAttribsARB (OpenGL 4.3 Core unavailable)")
	}
	attribs := [...]int32{
		wglContextMajorVersionARB, 4,
		wglContextMinorVersionARB, 3,
		wglContextProfileMaskARB, wglContextCoreProfileBitARB,
		0,
	}
	rc, _, _ := syscall.SyscallN(createAttribs, hdc, 0, uintptr(unsafe.Pointer(&attribs[0])))
	wglMakeCurrent.Call(0, 0)
	wglDeleteContext.Call(bootRC)
	if rc == 0 {
		return errors.New("WGL could not create an OpenGL 4.3 Core context")
	}
	r.hrc = rc
	if ok, _, _ := wglMakeCurrent.Call(hdc, rc); ok == 0 {
		return errors.New("WGL wglMakeCurrent failed for OpenGL 4.3 Core context")
	}

	api, err := loadWGLProcs()
	if err != nil {
		return err
	}
	r.api = api
	renderer := api.glString(glgpu.GLRenderer)
	if renderer == "" || driver.IsSoftwareGPU(renderer) {
		return fmt.Errorf("only %q, a software rasterizer, draws OpenGL", renderer)
	}
	if !api.SupportsCompute() {
		return fmt.Errorf("OpenGL driver %q does not support OpenGL 4.3 compute", renderer)
	}

	lim := glgpu.MergeLimits(
		api.GetIntegerv(glgpu.GLMaxTextureSize),
		api.GetIntegerv(glgpu.GLMaxUniformBlockSize),
		api.GetIntegerv(glgpu.GLUniformBufferOffsetAlign),
		api.GetIntegerv(glgpu.GLMaxVertexAttribs),
	)
	if max3D := api.GetIntegerv(glgpu.GLMax3DTextureSize); max3D > 0 {
		lim.MaxTextureDimension3D = uint32(max3D)
	}
	major := api.GetIntegerv(glgpu.GLMajorVersion)
	minor := api.GetIntegerv(glgpu.GLMinorVersion)
	bc, etc2, astc, compFormats := glgpu.ProbeCompressionFeatures(api.extensions(), major, minor, false)
	feat := driver.GPUFeatures{
		IndirectFirstInstance:  glgpu.IndirectFirstInstance(api.extensions(), major, minor, false),
		MSAA4x:                 glgpu.SupportsMSAA4x(api),
		Depth32Float:           true,
		Texture3D:              true,
		InstanceStepRate:       true,
		TextureCompressionBC:   bc,
		TextureCompressionETC2: etc2,
		TextureCompressionASTC: astc,
		CompressedFormats:      compFormats,
		FormatUsages:           glgpu.FormatUsages(api.extensions(), major, minor, false),
	}
	cu := cuda.ForCurrentGL()
	feat.ImportCUDA = cu != nil
	gen := r.generation
	if gen == 0 {
		gen = 1
	}
	r.gl = glgpu.NewContext(api, false, gen, lim, feat)
	if cu != nil {
		r.gl.SetCUDA(cu)
	}
	vendor := api.glString(glgpu.GLVendor)
	version := api.glString(glgpu.GLVersion)
	if dc := glgpu.NewDefaultDiskProgramCache(vendor, renderer, version); dc != nil {
		r.gl.SetDefaultBlobCache(dc)
	}
	feat = r.gl.Features()
	lim = r.gl.Limits()
	if api.drawArraysIndirect == 0 || api.drawElementsIndirect == 0 {
		r.gl.SetHasDrawIndirect(false)
	}
	if err := r.rebuildSurface(r.width, r.height); err != nil {
		return err
	}
	samples := 4
	if r.msaa.FBO() == 0 {
		r.single, samples = true, 1
	}
	r.ready = &driver.GPUEvent{
		Kind:              driver.GPUEventDeviceReady,
		Generation:        gen,
		Width:             int(r.width),
		Height:            int(r.height),
		SurfaceFormat:     driver.GPUFormatRGBA8Unorm,
		SurfaceColorSpace: driver.GPUColorSpaceSRGB,
		SurfaceSamples:    samples,
		Limits:            lim,
		Features:          feat,
		Adapter: driver.GPUAdapterInfo{
			API:         driver.GPUAPIOpenGL,
			Vendor:      vendor,
			Description: renderer,
		},
	}
	return nil
}

func (r *wglRunner) releaseSurface() {
	if r.gl == nil {
		return
	}
	gl := r.gl.GL()
	r.msaa.Release(gl)
	if r.fbo != 0 {
		gl.DeleteFramebuffer(r.fbo)
		r.fbo = 0
	}
	if r.color != 0 {
		gl.DeleteTexture(r.color)
		r.color = 0
	}
	if r.depth != 0 {
		gl.DeleteTexture(r.depth)
		r.depth = 0
	}
}

func (r *wglRunner) rebuildSurface(w, h int32) error {
	r.releaseSurface()
	r.width, r.height = max(w, 1), max(h, 1)
	gl := r.gl.GL()
	makeTex := func(format driver.GPUTextureFormat) uint32 {
		internalFmt, pixelFmt, pixelType, _, _ := glgpu.TextureFormatInfo(format)
		t := gl.GenTexture()
		gl.BindTexture(glgpu.GLTexture2D, t)
		gl.TexImage2D(glgpu.GLTexture2D, 0, internalFmt, r.width, r.height, 0, pixelFmt, pixelType, nil)
		gl.TexParameteri(glgpu.GLTexture2D, glgpu.GLTextureMinFit, glgpu.GLNearest)
		gl.TexParameteri(glgpu.GLTexture2D, glgpu.GLTextureMagFit, glgpu.GLNearest)
		gl.BindTexture(glgpu.GLTexture2D, 0)
		return t
	}
	outOfMemory := func() error {
		if r.gl.RanOutOfMemory() {
			return fmt.Errorf("OpenGL ran out of memory making the %dx%d surface", r.width, r.height)
		}
		return nil
	}
	if !r.gl.HasMemory() {
		return outOfMemory()
	}
	r.color = makeTex(driver.GPUFormatRGBA8Unorm)
	if err := outOfMemory(); err != nil {
		return err
	}
	r.fbo = gl.GenFramebuffer()
	gl.BindFramebuffer(glgpu.GLFramebuffer, r.fbo)
	gl.FramebufferTexture2D(glgpu.GLFramebuffer, glgpu.GLColorAttachment0, glgpu.GLTexture2D, r.color, 0)
	if depth := r.cfg.DepthFormat; depth.IsDepth() {
		r.depth = makeTex(depth)
		if err := outOfMemory(); err != nil {
			return err
		}
		attach := uint32(glgpu.GLDepthAttachment)
		if depth == driver.GPUFormatDepth24PlusStencil8 {
			attach = glgpu.GLDepthStencilAttach
		}
		gl.FramebufferTexture2D(glgpu.GLFramebuffer, attach, glgpu.GLTexture2D, r.depth, 0)
	}
	if status := gl.CheckFramebufferStatus(glgpu.GLFramebuffer); status != glgpu.GLFramebufferComplete {
		return fmt.Errorf("OpenGL could not make the %dx%d surface (framebuffer status %#x)", r.width, r.height, status)
	}
	if r.cfg.SampleCount == 4 && r.gl.Features().MSAA4x && !r.single {
		r.msaa.Ensure(r.gl, r.width, r.height, 4, driver.GPUFormatRGBA8Unorm, r.cfg.DepthFormat)
		gl.BindFramebuffer(glgpu.GLFramebuffer, r.fbo)
	}
	return outOfMemory()
}

func (r *wglRunner) stop() {
	if r.gl != nil {
		r.releaseSurface()
		r.gl.DestroyAll()
		r.gl = nil
	}
	if r.hrc != 0 {
		wglMakeCurrent.Call(0, 0)
		wglDeleteContext.Call(r.hrc)
		r.hrc = 0
	}
	if r.hdc != 0 && r.hwnd != 0 {
		captureReleaseDC.Call(r.hwnd, r.hdc)
		r.hdc = 0
	}
	if r.hwnd != 0 {
		destroyWindow.Call(r.hwnd)
		r.hwnd = 0
	}
}

func (r *wglRunner) Ready() *driver.GPUEvent { return r.ready }

func (r *wglRunner) Resize(width, height uint32) {
	w, h := int32(max(width, 1)), int32(max(height, 1))
	r.work <- func() {
		if r.lost || (w == r.width && h == r.height) {
			return
		}
		had := r.msaa.FBO() != 0
		if err := r.rebuildSurface(w, h); err != nil {
			r.emit(&driver.GPUEvent{
				Kind:       driver.GPUEventError,
				Generation: r.gl.Generation(),
				ErrorCode:  driver.GPUErrorFailed,
				Message:    err.Error(),
			})
			r.checkMemory()
			return
		}
		r.emit(&driver.GPUEvent{
			Kind:       driver.GPUEventResize,
			Generation: r.gl.Generation(),
			Width:      int(r.width),
			Height:     int(r.height),
		})
		if had && r.msaa.FBO() == 0 {
			r.emit(&driver.GPUEvent{Kind: driver.GPUEventError, Generation: r.gl.Generation(), ErrorCode: driver.GPUErrorOutOfMemory, Message: driver.GPUSamplesLost(int(r.width), int(r.height))})
		}
	}
}

func (r *wglRunner) Submit(frame driver.GPUFrame) {
	frame, sources := imagedecode.SplitTextureSourceOps(frame)
	maxDim := uint32(16384)
	if r.ready != nil && r.ready.Limits.MaxTextureDimension2D > 0 {
		maxDim = r.ready.Limits.MaxTextureDimension2D
	}
	for _, op := range sources {
		imagedecode.RunTextureSource(r.sourceCtx, &r.sourceWG, frame.SurfaceID, frame.ViewID, frame.Generation, op, maxDim, loadImageBytes, func(f driver.GPUFrame) {
			r.work <- func() { r.run(f) }
		}, r.emit)
	}
	if len(sources) > 0 && len(frame.Ops) == 0 && len(frame.Copies) == 0 && len(frame.Passes) == 0 && !frame.Present {
		completeGPUFrame(frame)
		return
	}
	r.work <- func() { r.run(frame) }
}

func (r *wglRunner) run(frame driver.GPUFrame) {
	defer completeGPUFrame(frame)
	if r.lost || (frame.Generation != 0 && frame.Generation != r.gl.Generation()) {
		return
	}
	readbacks, errs := r.gl.ExecuteFrameResolved(frame, &r.msaa, r.fbo, r.width, r.height)
	for _, e := range errs {
		r.emit(&driver.GPUEvent{Kind: driver.GPUEventError, Generation: r.gl.Generation(), ErrorCode: e.Code, Message: e.Message})
	}
	for _, rb := range readbacks {
		r.emit(&driver.GPUEvent{Kind: driver.GPUEventReadback, Generation: r.gl.Generation(), ReadbackID: rb.ID, Pixels: rb.Pixels, Message: rb.ErrMsg})
	}
	for _, batch := range r.gl.DrainTimings(false) {
		r.emit(&driver.GPUEvent{Kind: driver.GPUEventPassTimings, Generation: r.gl.Generation(), PassTimings: batch})
	}
	if r.checkMemory(); r.lost || r.onPresent == nil {
		return
	}
	if glgpu.FrameHasSwapchainPass(frame) {
		// Reading the surface back waits for the GPU.
		r.presentSwapchain()
	} else if frame.Present && frame.PresentMode != driver.GPUPresentVSync {
		// A frame of compute and offscreen passes alone reads nothing back, and nothing else waits for it: no buffer swap, and no display frame paces the loop. Its fence must not complete before the GPU has finished, as that is what bounds an unsynchronized OnFrame loop (#6018).
		if r.api != nil && r.api.finish != 0 {
			r.api.Finish()
		}
	}
}

// checkMemory reports the device lost once OpenGL ran out of memory and notifies
// any owning gpuView so it can tear down this context and recover (#5507).
func (r *wglRunner) checkMemory() {
	if !r.lost && r.gl.RanOutOfMemory() {
		r.lost = true
		r.emit(&driver.GPUEvent{Kind: driver.GPUEventDeviceLost, Generation: r.gl.Generation(), LostReason: driver.GPULostOutOfMemory, Message: "OpenGL ran out of memory"})
		if r.onLost != nil {
			r.onLost(r)
		}
	}
}

// presentSwapchain reads back the resolved swapchain FBO as top-down BGRA8 for Direct2D compositing in a windowed gpu.View.
func (r *wglRunner) presentSwapchain() {
	w, h := int(r.width), int(r.height)
	if w <= 0 || h <= 0 {
		return
	}
	buf := make([]byte, w*h*4)
	gl := r.gl.GL()
	gl.BindFramebuffer(glgpu.GLReadFramebuffer, r.fbo)
	gl.ReadBuffer(glgpu.GLColorAttachment0)
	gl.PixelStorei(wglGLPackAlignment, 1)
	gl.PixelStorei(wglGLPackRowLength, 0)
	gl.ReadPixels(0, 0, r.width, r.height, wglGLBGRA, wglGLUnsignedByte, buf)
	// Flip bottom-up OpenGL framebuffer rows to top-down Direct2D bitmap rows.
	stride := w * 4
	tmp := make([]byte, stride)
	for y := range h / 2 {
		top := y * stride
		bot := (h - 1 - y) * stride
		copy(tmp, buf[top:top+stride])
		copy(buf[top:top+stride], buf[bot:bot+stride])
		copy(buf[bot:bot+stride], tmp)
	}
	r.onPresent(wglSurfaceFrame{width: uint32(w), height: uint32(h), bgra: buf})
}

func (r *wglRunner) Wait() {
	r.sourceWG.Wait()
	done := make(chan struct{})
	r.work <- func() {
		if !r.lost {
			if r.api != nil && r.api.finish != 0 {
				r.api.Finish()
			}
			for _, batch := range r.gl.DrainTimings(true) {
				r.emit(&driver.GPUEvent{Kind: driver.GPUEventPassTimings, Generation: r.gl.Generation(), PassTimings: batch})
			}
		}
		close(done)
	}
	<-done
}

func (r *wglRunner) Release() {
	if r.sourceCancel != nil {
		r.sourceCancel()
	}
	r.sourceWG.Wait()
	if r.work != nil {
		close(r.work)
	}
	if r.done != nil {
		<-r.done
	}
}
