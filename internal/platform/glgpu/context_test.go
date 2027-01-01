package glgpu

import (
	"bytes"
	"encoding/binary"
	"fmt"
	"math"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/nsgo-dev/nsgo/internal/driver"
	"github.com/nsgo-dev/nsgo/internal/shader/wgsl"
	"github.com/nsgo-dev/nsgo/internal/shaderir"
	"github.com/nsgo-dev/nsgo/internal/shaderir/glsl"
)

type mockAttribCall struct {
	vao        uint32
	vbo        uint32
	index      uint32
	size       int32
	typ        uint32
	normalized bool
	integer    bool
	stride     int32
	offset     uintptr
	divisor    uint32
}

type mockDrawCall struct {
	kind          string
	mode          uint32
	first         int32
	count         int32
	instanceCount int32
	typ           uint32
	offset        uintptr
	baseVertex    int32
	vao           uint32
	ibo           uint32
	indirectBuf   uint32
	prog          uint32
	fbo           uint32
	tex0          uint32
}

type mockUBOBind struct {
	slot   uint32
	buf    uint32
	offset int
	size   int
	ranged bool
}

type mockSamplerBind struct {
	unit    uint32
	target  uint32
	tex     uint32
	sampler uint32
}

type mockTexUpload struct {
	target uint32
	level  int32
	x, y   int32
	z      int32
	w, h   int32
	d      int32
	rowLen int32
	data   []byte
	pboOff uintptr
	isPBO  bool
}

type mockRenderbuffer struct {
	samples        int32
	internalFormat uint32
	width, height  int32
}

type mockBlitCall struct {
	readFBO, drawFBO uint32
	srcX0, srcY0     int32
	srcX1, srcY1     int32
	dstX0, dstY0     int32
	dstX1, dstY1     int32
	mask, filter     uint32
	scissorEnabled   bool
}

type mockGL struct {
	nextID uint32

	liveBuffers       map[uint32][]byte
	liveTextures      map[uint32]uint32   // glID -> target
	liveTextureSizes  map[uint32][2]int32 // glID -> (width, height) of mip 0
	liveRenderbuffers map[uint32]mockRenderbuffer
	liveSamplers      map[uint32]map[uint32]int32
	liveVAOs          map[uint32]bool
	liveShaders       map[uint32]string
	livePrograms      map[uint32]bool
	liveFBOs          map[uint32]bool

	failShaderKind uint32
	failLink       bool
	fboStatus      uint32
	maxSamples     int32

	boundBuffers   map[uint32]uint32
	boundRB        uint32
	boundVAO       uint32
	boundProg      uint32
	boundFBO       uint32
	boundReadFBO   uint32
	boundDrawFBO   uint32
	activeTexUnit  uint32
	boundTextures  map[uint32]uint32 // unit -> glID
	boundSamplers  map[uint32]uint32 // unit -> glID
	unpackRowLen   int32
	enabledCaps    map[uint32]bool
	viewport       [4]int32
	rows           int32  // glsl.RowsUniform
	flip           bool   // the surface blit program's u_flip
	glError        uint32 // what GetError returns next
	noMemory       bool   // whether allocations fail
	depthRange     [2]float32
	scissor        [4]int32
	cullFace       uint32
	frontFace      uint32
	depthMask      bool
	depthFunc      uint32
	polyOffset     [2]float32
	colorMask      [4]bool
	blendFuncs     [4]uint32
	blendOps       [2]uint32
	blendColor     [4]float32
	clearColor     [4]float32
	clearDepth     float32
	clearMasks     []uint32
	drawBufs       []uint32
	fboAttachments map[[2]uint32]uint32 // (fbo, attach) -> texID

	shaderSources      []string
	ubBlockBindings    map[string]uint32
	samplerUniforms    map[string]int32
	attribCalls        []mockAttribCall
	uboBinds           []mockUBOBind
	samplerBinds       []mockSamplerBind
	texUploads         []mockTexUpload
	drawCalls          []mockDrawCall
	copyBufCalls       int
	blitCalls          int
	blitRecords        []mockBlitCall
	blitScissorEnabled []bool
	invalidBlits       []string
	invalidDrawBufs    []string
	execLog            []string
	readPixelsCalls    [][4]int32
	readPixelsFBOs     []uint32
	readPixelsTypes    [][2]uint32 // each ReadPixels call's format and type
	readPixelsSource   []byte
	eglImageTargets    []uintptr
}

func newMockGL() *mockGL {
	return &mockGL{
		liveBuffers:       map[uint32][]byte{},
		liveTextures:      map[uint32]uint32{},
		liveTextureSizes:  map[uint32][2]int32{},
		liveRenderbuffers: map[uint32]mockRenderbuffer{},
		liveSamplers:      map[uint32]map[uint32]int32{},
		liveVAOs:          map[uint32]bool{},
		liveShaders:       map[uint32]string{},
		livePrograms:      map[uint32]bool{},
		liveFBOs:          map[uint32]bool{},
		fboStatus:         gpuGLFramebufferComplete,
		maxSamples:        4,
		boundBuffers:      map[uint32]uint32{},
		boundTextures:     map[uint32]uint32{},
		boundSamplers:     map[uint32]uint32{},
		enabledCaps:       map[uint32]bool{},
		fboAttachments:    map[[2]uint32]uint32{},
		ubBlockBindings:   map[string]uint32{},
		samplerUniforms:   map[string]int32{},
	}
}

func (m *mockGL) alloc() uint32 {
	m.nextID++
	return m.nextID
}

func (m *mockGL) CreateShader(kind uint32) uint32 {
	id := m.alloc()
	m.liveShaders[id] = ""
	if kind == m.failShaderKind {
		m.liveShaders[id] = "FAIL"
	}
	return id
}
func (m *mockGL) ShaderSource(shader uint32, src string) {
	m.shaderSources = append(m.shaderSources, src)
	if m.liveShaders[shader] != "FAIL" {
		m.liveShaders[shader] = src
	}
}
func (m *mockGL) CompileShader(uint32) {}
func (m *mockGL) GetShaderiv(shader, pname uint32) int32 {
	if pname == gpuGLCompileStatus && m.liveShaders[shader] == "FAIL" {
		return 0
	}
	return 1
}
func (m *mockGL) GetShaderInfoLog(uint32) string { return "mock shader error" }
func (m *mockGL) DeleteShader(shader uint32)     { delete(m.liveShaders, shader) }
func (m *mockGL) CreateProgram() uint32 {
	id := m.alloc()
	m.livePrograms[id] = true
	return id
}
func (m *mockGL) AttachShader(uint32, uint32) {}
func (m *mockGL) LinkProgram(uint32)          {}
func (m *mockGL) GetProgramiv(prog, pname uint32) int32 {
	if pname == gpuGLLinkStatus && m.failLink {
		return 0
	}
	return 1
}
func (m *mockGL) GetProgramInfoLog(uint32) string { return "mock link error" }
func (m *mockGL) DeleteProgram(prog uint32)       { delete(m.livePrograms, prog) }
func (m *mockGL) UseProgram(prog uint32)          { m.boundProg = prog }

// mockRowsLoc is where every program of mockGL has glsl.RowsUniform.
const mockRowsLoc = 1000

// mockFlipLoc is where the surface blit program has u_flip.
const mockFlipLoc = 1001

func (m *mockGL) GetUniformLocation(prog uint32, name string) int32 {
	if name == glsl.RowsUniform {
		return mockRowsLoc
	}
	if name == "u_flip" {
		return mockFlipLoc
	}
	// Return deterministic non-negative location for each sampler name.
	m.samplerUniforms[name] = -1
	return int32(len(m.samplerUniforms))
}
func (m *mockGL) Uniform1i(loc, v int32) {
	if loc == mockRowsLoc {
		m.rows = v
		return
	}
	if loc == mockFlipLoc {
		m.flip = v != 0
		return
	}
	for k, cur := range m.samplerUniforms {
		if cur == -1 {
			m.samplerUniforms[k] = v
			return
		}
	}
}
func (m *mockGL) GetUniformBlockIndex(prog uint32, name string) uint32 {
	m.ubBlockBindings[name] = gpuGLInvalidIndex
	return uint32(len(m.ubBlockBindings))
}
func (m *mockGL) UniformBlockBinding(prog, index, binding uint32) {
	for k, cur := range m.ubBlockBindings {
		if cur == gpuGLInvalidIndex {
			m.ubBlockBindings[k] = binding
			return
		}
	}
}

func (m *mockGL) GenBuffer() uint32 {
	id := m.alloc()
	m.liveBuffers[id] = nil
	return id
}
func (m *mockGL) DeleteBuffer(id uint32)       { delete(m.liveBuffers, id) }
func (m *mockGL) BindBuffer(target, id uint32) { m.boundBuffers[target] = id }
func (m *mockGL) BufferData(target uint32, size int, data []byte, usage uint32) {
	m.allocate()
	id := m.boundBuffers[target]
	buf := make([]byte, size)
	copy(buf, data)
	m.liveBuffers[id] = buf
}
func (m *mockGL) BufferSubData(target uint32, offset int, data []byte) {
	id := m.boundBuffers[target]
	copy(m.liveBuffers[id][offset:], data)
}
func (m *mockGL) BindBufferBase(target, index, id uint32) {
	m.uboBinds = append(m.uboBinds, mockUBOBind{slot: index, buf: id, size: len(m.liveBuffers[id])})
}
func (m *mockGL) BindBufferRange(target, index, id uint32, offset, size int) {
	m.uboBinds = append(m.uboBinds, mockUBOBind{slot: index, buf: id, offset: offset, size: size, ranged: true})
}
func (m *mockGL) CopyBufferSubData(readTarget, writeTarget uint32, readOffset, writeOffset, size int) {
	src := m.liveBuffers[m.boundBuffers[readTarget]]
	dst := m.liveBuffers[m.boundBuffers[writeTarget]]
	copy(dst[writeOffset:writeOffset+size], src[readOffset:readOffset+size])
	m.copyBufCalls++
	m.execLog = append(m.execLog, "copyBuf")
}

func (m *mockGL) GenVertexArray() uint32 {
	id := m.alloc()
	m.liveVAOs[id] = true
	return id
}
func (m *mockGL) DeleteVertexArray(id uint32) { delete(m.liveVAOs, id) }
func (m *mockGL) BindVertexArray(id uint32)   { m.boundVAO = id }
func (m *mockGL) EnableVertexAttribArray(uint32) {
}
func (m *mockGL) DisableVertexAttribArray(uint32) {
}
func (m *mockGL) VertexAttribPointer(index uint32, size int32, typ uint32, normalized bool, stride int32, offset uintptr) {
	m.attribCalls = append(m.attribCalls, mockAttribCall{
		vao: m.boundVAO, vbo: m.boundBuffers[gpuGLArrayBuffer],
		index: index, size: size, typ: typ, normalized: normalized, stride: stride, offset: offset,
	})
}
func (m *mockGL) VertexAttribIPointer(index uint32, size int32, typ uint32, stride int32, offset uintptr) {
	m.attribCalls = append(m.attribCalls, mockAttribCall{
		vao: m.boundVAO, vbo: m.boundBuffers[gpuGLArrayBuffer],
		index: index, size: size, typ: typ, integer: true, stride: stride, offset: offset,
	})
}
func (m *mockGL) VertexAttribDivisor(index, divisor uint32) {
	for i := len(m.attribCalls) - 1; i >= 0; i-- {
		if m.attribCalls[i].index == index {
			m.attribCalls[i].divisor = divisor
			return
		}
	}
}

func (m *mockGL) GenTexture() uint32 {
	id := m.alloc()
	m.liveTextures[id] = 0
	return id
}
func (m *mockGL) DeleteTexture(id uint32) {
	delete(m.liveTextures, id)
	delete(m.liveTextureSizes, id)
}
func (m *mockGL) ActiveTexture(unit uint32) { m.activeTexUnit = unit - gpuGLTexture0 }
func (m *mockGL) BindTexture(target, id uint32) {
	m.boundTextures[m.activeTexUnit] = id
	if id != 0 {
		m.liveTextures[id] = target
	}
}
func (m *mockGL) PixelStorei(pname uint32, param int32) {
	if pname == gpuGLUnpackRowLength {
		m.unpackRowLen = param
	}
}
func (m *mockGL) TexImage2D(target uint32, level, internalFormat, width, height, border int32, format, typ uint32, data []byte) {
	m.allocate()
	if level == 0 {
		if id := m.boundTextures[m.activeTexUnit]; id != 0 {
			m.liveTextureSizes[id] = [2]int32{width, height}
		}
	}
}
func (m *mockGL) TexSubImage2D(target uint32, level, x, y, width, height int32, format, typ uint32, data []byte) {
	m.texUploads = append(m.texUploads, mockTexUpload{
		target: target, level: level, x: x, y: y, w: width, h: height, rowLen: m.unpackRowLen,
		data: append([]byte(nil), data...),
	})
}
func (m *mockGL) TexSubImage2DOffset(target uint32, level, x, y, width, height int32, format, typ uint32, offset uintptr) {
	m.texUploads = append(m.texUploads, mockTexUpload{
		target: target, level: level, x: x, y: y, w: width, h: height, rowLen: m.unpackRowLen,
		pboOff: offset, isPBO: true,
	})
}
func (m *mockGL) TexImage3D(target uint32, level, internalFormat, width, height, depth, border int32, format, typ uint32, data []byte) {
}
func (m *mockGL) TexSubImage3D(target uint32, level, x, y, z, width, height, depth int32, format, typ uint32, data []byte) {
	m.texUploads = append(m.texUploads, mockTexUpload{
		target: target, level: level, x: x, y: y, z: z, w: width, h: height, d: depth, rowLen: m.unpackRowLen,
		data: append([]byte(nil), data...),
	})
}
func (m *mockGL) TexSubImage3DOffset(target uint32, level, x, y, z, width, height, depth int32, format, typ uint32, offset uintptr) {
	m.texUploads = append(m.texUploads, mockTexUpload{
		target: target, level: level, x: x, y: y, z: z, w: width, h: height, d: depth, rowLen: m.unpackRowLen,
		pboOff: offset, isPBO: true,
	})
}
func (m *mockGL) CompressedTexImage2D(target uint32, level int32, internalFormat uint32, width, height, border, imageSize int32, data []byte) {
}
func (m *mockGL) CompressedTexSubImage2D(target uint32, level, x, y, width, height int32, format uint32, imageSize int32, data []byte) {
	m.texUploads = append(m.texUploads, mockTexUpload{
		target: target, level: level, x: x, y: y, w: width, h: height,
		data: append([]byte(nil), data...),
	})
}
func (m *mockGL) CompressedTexImage3D(target uint32, level int32, internalFormat uint32, width, height, depth, border, imageSize int32, data []byte) {
}
func (m *mockGL) CompressedTexSubImage3D(target uint32, level, x, y, z, width, height, depth int32, format uint32, imageSize int32, data []byte) {
	m.texUploads = append(m.texUploads, mockTexUpload{
		target: target, level: level, x: x, y: y, z: z, w: width, h: height, d: depth,
		data: append([]byte(nil), data...),
	})
}
func (m *mockGL) TexParameteri(target, pname uint32, param int32) {}
func (m *mockGL) EGLImageTargetTexture2D(target uint32, image uintptr) {
	m.eglImageTargets = append(m.eglImageTargets, image)
}

func (m *mockGL) GenSampler() uint32 {
	id := m.alloc()
	m.liveSamplers[id] = map[uint32]int32{}
	return id
}
func (m *mockGL) DeleteSampler(id uint32) { delete(m.liveSamplers, id) }
func (m *mockGL) BindSampler(unit, sampler uint32) {
	m.boundSamplers[unit] = sampler
	m.samplerBinds = append(m.samplerBinds, mockSamplerBind{
		unit:    unit,
		tex:     m.boundTextures[unit],
		target:  m.liveTextures[m.boundTextures[unit]],
		sampler: sampler,
	})
}
func (m *mockGL) SamplerParameteri(sampler, pname uint32, param int32) {
	if s := m.liveSamplers[sampler]; s != nil {
		s[pname] = param
	}
}
func (m *mockGL) SamplerParameterf(sampler, pname uint32, param float32) {}

func (m *mockGL) GenFramebuffer() uint32 {
	id := m.alloc()
	m.liveFBOs[id] = true
	return id
}
func (m *mockGL) DeleteFramebuffer(id uint32) { delete(m.liveFBOs, id) }
func (m *mockGL) BindFramebuffer(target, id uint32) {
	switch target {
	case gpuGLReadFramebuffer:
		m.boundReadFBO = id
	case gpuGLDrawFramebuffer:
		m.boundDrawFBO = id
	default:
		m.boundFBO = id
		m.boundReadFBO = id
		m.boundDrawFBO = id
	}
}
func (m *mockGL) FramebufferTexture2D(target, attachment, texTarget, texture uint32, level int32) {
	fbo := m.boundFBO
	if target == gpuGLReadFramebuffer {
		fbo = m.boundReadFBO
	} else if target == gpuGLDrawFramebuffer {
		fbo = m.boundDrawFBO
	}
	if attachment == gpuGLDepthStencilAttach && texture == 0 {
		m.fboAttachments[[2]uint32{fbo, gpuGLDepthAttachment}] = 0
		m.fboAttachments[[2]uint32{fbo, gpuGLStencilAttachment}] = 0
	}
	m.fboAttachments[[2]uint32{fbo, attachment}] = texture
}
func (m *mockGL) FramebufferTextureLayer(target, attachment, texture uint32, level, layer int32) {
	m.FramebufferTexture2D(target, attachment, gpuGLTexture2DArray, texture, level)
}
func (m *mockGL) GenRenderbuffer() uint32 {
	id := m.alloc()
	m.liveRenderbuffers[id] = mockRenderbuffer{}
	return id
}
func (m *mockGL) DeleteRenderbuffer(id uint32)       { delete(m.liveRenderbuffers, id) }
func (m *mockGL) BindRenderbuffer(target, id uint32) { m.boundRB = id }
func (m *mockGL) RenderbufferStorageMultisample(target uint32, samples int32, internalFormat uint32, width, height int32) {
	m.allocate()
	if m.boundRB != 0 {
		m.liveRenderbuffers[m.boundRB] = mockRenderbuffer{
			samples:        samples,
			internalFormat: internalFormat,
			width:          width,
			height:         height,
		}
	}
}
func (m *mockGL) FramebufferRenderbuffer(target, attachment, renderbufferTarget, renderbuffer uint32) {
	fbo := m.boundFBO
	if target == gpuGLReadFramebuffer {
		fbo = m.boundReadFBO
	} else if target == gpuGLDrawFramebuffer {
		fbo = m.boundDrawFBO
	}
	m.fboAttachments[[2]uint32{fbo, attachment}] = renderbuffer
}
func (m *mockGL) fboSamples(fbo uint32) int32 {
	if fbo == 0 {
		return 1
	}
	for k, obj := range m.fboAttachments {
		if k[0] != fbo || obj == 0 {
			continue
		}
		if rb, ok := m.liveRenderbuffers[obj]; ok {
			return max(rb.samples, 1)
		}
	}
	return 1
}

func (m *mockGL) DrawBuffers(bufs []uint32) {
	m.drawBufs = append([]uint32(nil), bufs...)
	if m.boundDrawFBO != 0 {
		for i, b := range bufs {
			if b != gpuGLNone && b != gpuGLColorAttachment0+uint32(i) {
				m.invalidDrawBufs = append(m.invalidDrawBufs, fmt.Sprintf("FBO %d drawBuffers[%d]=%#x", m.boundDrawFBO, i, b))
			}
		}
	}
}
func (m *mockGL) CheckFramebufferStatus(target uint32) uint32 {
	if m.fboStatus != gpuGLFramebufferComplete {
		return m.fboStatus
	}
	fbo := m.boundFBO
	if target == gpuGLReadFramebuffer {
		fbo = m.boundReadFBO
	} else if target == gpuGLDrawFramebuffer {
		fbo = m.boundDrawFBO
	}
	if fbo != 0 {
		var first int32
		for k, obj := range m.fboAttachments {
			if k[0] != fbo || obj == 0 {
				continue
			}
			s := int32(1)
			if rb, ok := m.liveRenderbuffers[obj]; ok {
				s = max(rb.samples, 1)
			}
			if first == 0 {
				first = s
			} else if s != first {
				return 0x8D56 // GL_FRAMEBUFFER_INCOMPLETE_MULTISAMPLE
			}
		}
	}
	return m.fboStatus
}
func (m *mockGL) BlitFramebuffer(srcX0, srcY0, srcX1, srcY1, dstX0, dstY0, dstX1, dstY1 int32, mask, filter uint32) {
	m.blitCalls++
	sc := m.enabledCaps[gpuGLScissorTest]
	m.blitScissorEnabled = append(m.blitScissorEnabled, sc)
	if ds := m.fboSamples(m.boundDrawFBO); ds > 1 {
		m.invalidBlits = append(m.invalidBlits, fmt.Sprintf("blit into MSAA drawFBO %d (%dx)", m.boundDrawFBO, ds))
	}
	if rs := m.fboSamples(m.boundReadFBO); rs > 1 && (srcX0 != dstX0 || srcY0 != dstY0 || srcX1 != dstX1 || srcY1 != dstY1) {
		m.invalidBlits = append(m.invalidBlits, fmt.Sprintf("flipped/scaled blit from MSAA readFBO %d (%dx): (%d,%d,%d,%d)->(%d,%d,%d,%d)", m.boundReadFBO, rs, srcX0, srcY0, srcX1, srcY1, dstX0, dstY0, dstX1, dstY1))
	}
	m.blitRecords = append(m.blitRecords, mockBlitCall{
		readFBO: m.boundReadFBO, drawFBO: m.boundDrawFBO,
		srcX0: srcX0, srcY0: srcY0, srcX1: srcX1, srcY1: srcY1,
		dstX0: dstX0, dstY0: dstY0, dstX1: dstX1, dstY1: dstY1,
		mask: mask, filter: filter, scissorEnabled: sc,
	})
	m.execLog = append(m.execLog, "blit")
}
func (m *mockGL) ReadBuffer(uint32) {}
func (m *mockGL) ReadPixels(x, y, width, height int32, format, typ uint32, dst []byte) {
	m.readPixelsCalls = append(m.readPixelsCalls, [4]int32{x, y, width, height})
	m.readPixelsFBOs = append(m.readPixelsFBOs, m.boundReadFBO)
	m.readPixelsTypes = append(m.readPixelsTypes, [2]uint32{format, typ})
	if len(m.readPixelsSource) >= len(dst) {
		copy(dst, m.readPixelsSource[:len(dst)])
	}
}

func (m *mockGL) Viewport(x, y, width, height int32) { m.viewport = [4]int32{x, y, width, height} }
func (m *mockGL) DepthRangef(near, far float32)      { m.depthRange = [2]float32{near, far} }
func (m *mockGL) Enable(cap uint32)                  { m.enabledCaps[cap] = true }
func (m *mockGL) Disable(cap uint32)                 { m.enabledCaps[cap] = false }
func (m *mockGL) Scissor(x, y, width, height int32)  { m.scissor = [4]int32{x, y, width, height} }
func (m *mockGL) CullFace(mode uint32)               { m.cullFace = mode }
func (m *mockGL) FrontFace(mode uint32)              { m.frontFace = mode }
func (m *mockGL) DepthMask(flag bool)                { m.depthMask = flag }
func (m *mockGL) DepthFunc(fn uint32)                { m.depthFunc = fn }
func (m *mockGL) PolygonOffset(factor, units float32) {
	m.polyOffset = [2]float32{factor, units}
}
func (m *mockGL) ColorMask(r, g, b, a bool) { m.colorMask = [4]bool{r, g, b, a} }
func (m *mockGL) BlendFuncSeparate(srcRGB, dstRGB, srcAlpha, dstAlpha uint32) {
	m.blendFuncs = [4]uint32{srcRGB, dstRGB, srcAlpha, dstAlpha}
}
func (m *mockGL) BlendEquationSeparate(modeRGB, modeAlpha uint32) {
	m.blendOps = [2]uint32{modeRGB, modeAlpha}
}
func (m *mockGL) BlendColor(r, g, b, a float32) { m.blendColor = [4]float32{r, g, b, a} }
func (m *mockGL) ClearColor(r, g, b, a float32) { m.clearColor = [4]float32{r, g, b, a} }
func (m *mockGL) ClearDepthf(d float32)         { m.clearDepth = d }
func (m *mockGL) ClearStencil(int32)            {}
func (m *mockGL) Clear(mask uint32) {
	m.clearMasks = append(m.clearMasks, mask)
	m.execLog = append(m.execLog, "clear")
}

func (m *mockGL) ClearBufferfv(buffer uint32, drawBuffer int32, value *[4]float32) {
	m.execLog = append(m.execLog, fmt.Sprintf("clearBuffer %d %v", drawBuffer, *value))
}

func (m *mockGL) DrawArrays(mode uint32, first, count int32) {
	m.drawCalls = append(m.drawCalls, mockDrawCall{
		kind: "arrays", mode: mode, first: first, count: count,
		vao: m.boundVAO, prog: m.boundProg, fbo: m.boundFBO, tex0: m.boundTextures[0],
	})
}
func (m *mockGL) DrawArraysInstanced(mode uint32, first, count, instanceCount int32) {
	m.drawCalls = append(m.drawCalls, mockDrawCall{
		kind: "arraysInstanced", mode: mode, first: first, count: count, instanceCount: instanceCount,
		vao: m.boundVAO, prog: m.boundProg, fbo: m.boundFBO,
	})
}
func (m *mockGL) DrawElements(mode uint32, count int32, typ uint32, offset uintptr) {
	m.drawCalls = append(m.drawCalls, mockDrawCall{
		kind: "elements", mode: mode, count: count, typ: typ, offset: offset,
		vao: m.boundVAO, ibo: m.boundBuffers[gpuGLElementArrayBuffer], prog: m.boundProg, fbo: m.boundFBO,
	})
}
func (m *mockGL) DrawElementsInstanced(mode uint32, count int32, typ uint32, offset uintptr, instanceCount int32) {
	m.drawCalls = append(m.drawCalls, mockDrawCall{
		kind: "elementsInstanced", mode: mode, count: count, typ: typ, offset: offset, instanceCount: instanceCount,
		vao: m.boundVAO, ibo: m.boundBuffers[gpuGLElementArrayBuffer], prog: m.boundProg, fbo: m.boundFBO,
	})
}
func (m *mockGL) DrawElementsBaseVertex(mode uint32, count int32, typ uint32, offset uintptr, baseVertex int32) {
	m.drawCalls = append(m.drawCalls, mockDrawCall{
		kind: "elementsBaseVertex", mode: mode, count: count, typ: typ, offset: offset, baseVertex: baseVertex,
		vao: m.boundVAO, ibo: m.boundBuffers[gpuGLElementArrayBuffer], prog: m.boundProg, fbo: m.boundFBO,
	})
}
func (m *mockGL) DrawElementsInstancedBaseVertex(mode uint32, count int32, typ uint32, offset uintptr, instanceCount, baseVertex int32) {
	m.drawCalls = append(m.drawCalls, mockDrawCall{
		kind: "elementsInstancedBaseVertex", mode: mode, count: count, typ: typ, offset: offset, instanceCount: instanceCount, baseVertex: baseVertex,
		vao: m.boundVAO, ibo: m.boundBuffers[gpuGLElementArrayBuffer], prog: m.boundProg, fbo: m.boundFBO,
	})
}
func (m *mockGL) DrawArraysIndirect(mode uint32, offset uintptr) {
	m.drawCalls = append(m.drawCalls, mockDrawCall{
		kind: "arraysIndirect", mode: mode, offset: offset,
		vao: m.boundVAO, indirectBuf: m.boundBuffers[gpuGLDrawIndirectBuffer], prog: m.boundProg, fbo: m.boundFBO,
	})
}
func (m *mockGL) DrawElementsIndirect(mode uint32, typ uint32, offset uintptr) {
	m.drawCalls = append(m.drawCalls, mockDrawCall{
		kind: "elementsIndirect", mode: mode, typ: typ, offset: offset,
		vao: m.boundVAO, ibo: m.boundBuffers[gpuGLElementArrayBuffer], indirectBuf: m.boundBuffers[gpuGLDrawIndirectBuffer], prog: m.boundProg, fbo: m.boundFBO,
	})
}

func (m *mockGL) GetIntegerv(pname uint32) int32 {
	switch pname {
	case gpuGLMaxSamples:
		return m.maxSamples
	case gpuGLSampleBuffers:
		if m.fboSamples(m.boundDrawFBO) > 1 {
			return 1
		}
		return 0
	case gpuGLSamples:
		if s := m.fboSamples(m.boundDrawFBO); s > 1 {
			return s
		}
		return 0
	}
	return 0
}

// allocate sets GL_OUT_OF_MEMORY where noMemory has an allocation fail.
func (m *mockGL) allocate() {
	if m.noMemory {
		m.glError = gpuGLOutOfMemory
	}
}

func (m *mockGL) GetError() uint32 {
	e := m.glError
	m.glError = 0
	return e
}

const testTexturedLitWGSL = `
struct Frame {
	mvp: mat4x4<f32>,
	tint: vec4<f32>,
}

@group(0) @binding(0) var<uniform> frame: Frame;
@group(0) @binding(1) var albedoTex: texture_2d<f32>;
@group(0) @binding(2) var albedoSamp: sampler;

struct VertexIn {
	@location(0) pos: vec3<f32>,
	@location(1) uv: vec2<f32>,
}

struct VertexOut {
	@builtin(position) pos: vec4<f32>,
	@location(0) uv: vec2<f32>,
}

@vertex
fn vs_main(in: VertexIn) -> VertexOut {
	var out: VertexOut;
	out.pos = frame.mvp * vec4<f32>(in.pos, 1.0);
	out.uv = in.uv;
	return out;
}

@fragment
fn fs_main(in: VertexOut) -> @location(0) vec4<f32> {
	return textureSample(albedoTex, albedoSamp, in.uv) * frame.tint;
}
`

func compileTestWGSL(t *testing.T, src string) *shaderir.Program {
	t.Helper()
	p, err := wgsl.CompilePipeline(src)
	if err != nil {
		t.Fatalf("wgsl.CompilePipeline: %v", err)
	}
	return p.IR
}

func TestGLGPUUniformBlocksAndCombinedSamplerPairs(t *testing.T) {
	ir := compileTestWGSL(t, testTexturedLitWGSL)

	for _, tc := range []struct {
		name        string
		es          bool
		wantVersion string
	}{
		{"OpenGL330Core", false, "#version 330 core"},
		{"OpenGLES300", true, "#version 300 es"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			gl := newMockGL()
			ctx := newGLGPUContext(gl, tc.es, 1, driver.DefaultGPULimits(), driver.GPUFeatures{Depth32Float: true})

			uboData := make([]byte, 512) // room for dynamic offset 256
			frame := driver.GPUFrame{
				Generation: 1,
				Ops: []driver.GPUResourceOp{
					{Kind: driver.GPUOpCreateBuffer, ID: 1, Buffer: &driver.GPUBufferDesc{Size: 512, Usage: driver.GPUBufferUniform | driver.GPUBufferCopyDst, Data: uboData}},
					{Kind: driver.GPUOpCreateTexture, ID: 2, Texture: &driver.GPUTextureDesc{Width: 4, Height: 4, Format: driver.GPUFormatRGBA8Unorm, Usage: driver.GPUTextureSampled}},
					{Kind: driver.GPUOpCreateSampler, ID: 3, Sampler: &driver.GPUSamplerDesc{MinFilter: driver.GPUFilterLinear, MagFilter: driver.GPUFilterLinear, AddressU: driver.GPUAddressRepeat, AddressV: driver.GPUAddressMirrorRepeat}},
					{Kind: driver.GPUOpCreateBindGroupLayout, ID: 4, BindGroupLayout: &driver.GPUBindGroupLayoutDesc{
						Entries: []driver.GPUBindGroupLayoutEntry{
							{Binding: 0, Visibility: driver.GPUStageAll, Type: driver.GPUBindingUniform, HasDynamicOffset: true},
							{Binding: 1, Visibility: driver.GPUStageFragment, Type: driver.GPUBindingTexture},
							{Binding: 2, Visibility: driver.GPUStageFragment, Type: driver.GPUBindingSampler},
						},
					}},
					{Kind: driver.GPUOpCreateBindGroup, ID: 5, BindGroup: &driver.GPUBindGroupDesc{
						Layout: 4,
						Entries: []driver.GPUBindGroupEntry{
							{Binding: 0, Buffer: 1, Offset: 0, Size: 80},
							{Binding: 1, Texture: 2},
							{Binding: 2, Sampler: 3},
						},
					}},
					{Kind: driver.GPUOpCreateBuffer, ID: 6, Buffer: &driver.GPUBufferDesc{Size: 60, Usage: driver.GPUBufferVertex}},
					{Kind: driver.GPUOpCreatePipeline, ID: 7, Pipeline: &driver.GPUPipelineDesc{
						Vertex:   driver.GPUShaderStage{IR: ir, EntryPoint: "vs_main"},
						Fragment: driver.GPUShaderStage{IR: ir, EntryPoint: "fs_main"},
						Layouts:  []driver.GPUID{4},
						VertexBuffers: []driver.GPUVertexBufferLayout{{
							Stride: 20,
							Attributes: []driver.GPUVertexAttribute{
								{Location: 0, Offset: 0, Format: driver.GPUVertexFloat32x3},
								{Location: 1, Offset: 12, Format: driver.GPUVertexFloat32x2},
							},
						}},
						Targets: []driver.GPUColorTargetState{{Format: driver.GPUFormatRGBA8Unorm}},
					}},
				},
				Passes: []driver.GPUPass{{
					ColorAttachments: []driver.GPUColorAttachment{{LoadOp: driver.GPULoadClear, StoreOp: driver.GPUStoreStore, ClearColor: driver.RGB(0x102030)}},
					Commands: []driver.GPUCommand{
						{Kind: driver.GPUCmdSetPipeline, ID: 7},
						{Kind: driver.GPUCmdSetBindGroup, Slot: 0, ID: 5, DynamicOffsets: []uint32{256}},
						{Kind: driver.GPUCmdSetVertexBuffer, Slot: 0, ID: 6, Offset: 0},
						{Kind: driver.GPUCmdDraw, U0: 3, U1: 0},
					},
				}},
			}

			_, errs := ctx.executeFrame(frame, 42, 320, 240)
			if len(errs) != 0 {
				t.Fatalf("unexpected errors: %+v", errs)
			}

			if len(gl.shaderSources) < 2 || !strings.HasPrefix(gl.shaderSources[0], tc.wantVersion) || !strings.HasPrefix(gl.shaderSources[1], tc.wantVersion) {
				t.Fatalf("shader sources did not start with %q: %+v", tc.wantVersion, gl.shaderSources)
			}
			// Verify clip-space Z remap is present in vertex shader.
			if !strings.Contains(gl.shaderSources[0], "gl_Position = vec4(gl_Position.x, nsgo_rows < 0 ? -gl_Position.y : gl_Position.y, gl_Position.z * 2.0 - gl_Position.w, gl_Position.w);") {
				t.Errorf("vertex shader missing OpenGL clip-space Z remap:\n%s", gl.shaderSources[0])
			}
			// Uniform block UB0 must be bound to slot 0.
			if slot, ok := gl.ubBlockBindings["UB0"]; !ok || slot != 0 {
				t.Errorf("UB0 block binding = (%d, %v), want (0, true)", slot, ok)
			}
			// Synthesized combined sampler uniform must be assigned unit 0.
			if len(gl.samplerUniforms) != 1 {
				t.Fatalf("expected 1 combined sampler uniform, got %+v", gl.samplerUniforms)
			}
			for name, unit := range gl.samplerUniforms {
				if unit != 0 {
					t.Errorf("sampler uniform %q bound to unit %d, want 0", name, unit)
				}
			}
			// UBO bound with dynamic offset 256 and size 80 via glBindBufferRange.
			if len(gl.uboBinds) != 1 || !gl.uboBinds[0].ranged || gl.uboBinds[0].offset != 256 || gl.uboBinds[0].size != 80 {
				t.Errorf("uboBinds = %+v, want ranged offset=256 size=80", gl.uboBinds)
			}
			// Texture + sampler paired on unit 0.
			if len(gl.samplerBinds) != 1 || gl.samplerBinds[0].unit != 0 || gl.samplerBinds[0].tex != ctx.textures[2].glID || gl.samplerBinds[0].sampler != ctx.samplers[3].glID {
				t.Errorf("samplerBinds = %+v, want unit=0 tex=%d samp=%d", gl.samplerBinds, ctx.textures[2].glID, ctx.samplers[3].glID)
			}
			// Sampler parameters configured properly.
			sampParams := gl.liveSamplers[ctx.samplers[3].glID]
			if sampParams[gpuGLTextureWrapS] != gpuGLRepeat || sampParams[gpuGLTextureWrapT] != gpuGLMirroredRepeat {
				t.Errorf("sampler wrap params = %+v", sampParams)
			}
			// Draw executed against GtkGLArea's defaultFBO (42).
			if len(gl.drawCalls) != 1 || gl.drawCalls[0].fbo != 42 || gl.drawCalls[0].count != 3 {
				t.Errorf("drawCalls = %+v", gl.drawCalls)
			}
		})
	}
}

func TestGLGPUVertexAttributeLayoutFloatIntUnormAndInstancing(t *testing.T) {
	ir := compileTestWGSL(t, testTexturedLitWGSL)

	for _, es := range []bool{false, true} {
		gl := newMockGL()
		ctx := newGLGPUContext(gl, es, 1, driver.DefaultGPULimits(), driver.GPUFeatures{})

		frame := driver.GPUFrame{
			Generation: 1,
			Ops: []driver.GPUResourceOp{
				{Kind: driver.GPUOpCreateBuffer, ID: 10, Buffer: &driver.GPUBufferDesc{Size: 1024, Usage: driver.GPUBufferVertex}},
				{Kind: driver.GPUOpCreateBuffer, ID: 11, Buffer: &driver.GPUBufferDesc{Size: 1024, Usage: driver.GPUBufferVertex}},
				{Kind: driver.GPUOpCreateBuffer, ID: 12, Buffer: &driver.GPUBufferDesc{Size: 256, Usage: driver.GPUBufferIndex}},
				{Kind: driver.GPUOpCreatePipeline, ID: 13, Pipeline: &driver.GPUPipelineDesc{
					Vertex:   driver.GPUShaderStage{IR: ir, EntryPoint: "vs_main"},
					Fragment: driver.GPUShaderStage{IR: ir, EntryPoint: "fs_main"},
					VertexBuffers: []driver.GPUVertexBufferLayout{
						{
							Stride:   36,
							StepMode: driver.GPUStepVertex,
							Attributes: []driver.GPUVertexAttribute{
								{Location: 0, Offset: 0, Format: driver.GPUVertexFloat32x3},
								{Location: 1, Offset: 12, Format: driver.GPUVertexUnorm8x4},
								{Location: 2, Offset: 16, Format: driver.GPUVertexSint32x2},
								{Location: 3, Offset: 24, Format: driver.GPUVertexUint32x3},
							},
						},
						{
							Stride:   16,
							StepMode: driver.GPUStepInstance,
							Attributes: []driver.GPUVertexAttribute{
								{Location: 4, Offset: 0, Format: driver.GPUVertexFloat32x4},
							},
						},
					},
				}},
			},
			Passes: []driver.GPUPass{{
				ColorAttachments: []driver.GPUColorAttachment{{LoadOp: driver.GPULoadLoad}},
				Commands: []driver.GPUCommand{
					{Kind: driver.GPUCmdSetPipeline, ID: 13},
					{Kind: driver.GPUCmdSetVertexBuffer, Slot: 0, ID: 10, Offset: 8},
					{Kind: driver.GPUCmdSetVertexBuffer, Slot: 1, ID: 11, Offset: 32},
					{Kind: driver.GPUCmdSetIndexBuffer, ID: 12, IndexFormat: driver.GPUIndexUint32, Offset: 16},
					// indexCount=6, instanceCount=4, firstIndex=2, firstInstance=3, baseVertex=5
					{Kind: driver.GPUCmdDrawIndexedInstanced, U0: 6, U1: 4, U2: 2, U3: 3, I0: 5},
				},
			}},
		}

		_, errs := ctx.executeFrame(frame, 1, 100, 100)
		if len(errs) != 0 {
			t.Fatalf("es=%v unexpected errs: %+v", es, errs)
		}
		if len(gl.attribCalls) != 5 {
			t.Fatalf("es=%v attribCalls len = %d, want 5", es, len(gl.attribCalls))
		}
		// Base vertex emulation adds baseVertex*stride (5*36=180) only on ES 3.0.
		wantBaseOff := uintptr(8)
		if es {
			wantBaseOff += 5 * 36
		}
		// Location 0: float32x3
		if a := gl.attribCalls[0]; a.index != 0 || a.integer || a.normalized || a.typ != gpuGLFloat || a.size != 3 || a.offset != wantBaseOff || a.divisor != 0 {
			t.Errorf("es=%v loc 0 = %+v", es, a)
		}
		// Location 1: unorm8x4 (normalized float pointer)
		if a := gl.attribCalls[1]; a.index != 1 || a.integer || !a.normalized || a.typ != gpuGLUnsignedByte || a.size != 4 || a.offset != wantBaseOff+12 {
			t.Errorf("es=%v loc 1 = %+v", es, a)
		}
		// Location 2: sint32x2 (integer pointer!)
		if a := gl.attribCalls[2]; a.index != 2 || !a.integer || a.typ != gpuGLInt || a.size != 2 || a.offset != wantBaseOff+16 {
			t.Errorf("es=%v loc 2 = %+v", es, a)
		}
		// Location 3: uint32x3 (integer pointer!)
		if a := gl.attribCalls[3]; a.index != 3 || !a.integer || a.typ != gpuGLUnsignedInt || a.size != 3 || a.offset != wantBaseOff+24 {
			t.Errorf("es=%v loc 3 = %+v", es, a)
		}
		// Location 4: instanced float32x4 with divisor=1 and offset=32 + firstInstance(3)*16 = 80
		if a := gl.attribCalls[4]; a.index != 4 || a.divisor != 1 || a.offset != 32+3*16 {
			t.Errorf("es=%v loc 4 = %+v, want divisor=1 offset=80", es, a)
		}
		// Index byte offset = 16 + firstIndex(2)*4 = 24.
		dc := gl.drawCalls[0]
		if dc.offset != 24 || dc.typ != gpuGLUnsignedInt || dc.instanceCount != 4 {
			t.Errorf("es=%v drawCall = %+v", es, dc)
		}
		if !es && (dc.kind != "elementsInstancedBaseVertex" || dc.baseVertex != 5) {
			t.Errorf("GL 3.3 expected elementsInstancedBaseVertex baseVertex=5, got %+v", dc)
		}
		if es && dc.kind != "elementsInstanced" {
			t.Errorf("GLES 3.0 expected elementsInstanced with emulated baseVertex, got %+v", dc)
		}
	}
}

// TestGLGPUDrawsTexturesTopRowFirst checks the state a pass sets for the same rects and winding in the surface, whose rows go up, and in a texture, whose rows go down as an upload's do (#5488).
func TestGLGPUDrawsTexturesTopRowFirst(t *testing.T) {
	ir := compileTestWGSL(t, testTexturedLitWGSL)
	for _, tc := range []struct {
		name              string
		texture           driver.GPUID
		viewport, scissor [4]int32
		rows              int32
		frontFace         uint32
	}{
		{"surface", 0, [4]int32{10, 70, 100, 60}, [4]int32{12, 86, 50, 40}, 150, gpuGLCW},
		{"texture", 2, [4]int32{10, 20, 100, 60}, [4]int32{12, 24, 50, 40}, -1, gpuGLCCW},
	} {
		t.Run(tc.name, func(t *testing.T) {
			gl := newMockGL()
			ctx := newGLGPUContext(gl, false, 1, driver.DefaultGPULimits(), driver.GPUFeatures{})
			_, errs := ctx.executeFrame(driver.GPUFrame{
				Generation: 1,
				Ops: []driver.GPUResourceOp{
					{Kind: driver.GPUOpCreateTexture, ID: 2, Texture: &driver.GPUTextureDesc{Width: 200, Height: 150, Format: driver.GPUFormatRGBA8Unorm, Usage: driver.GPUTextureRenderAttachment}},
					{Kind: driver.GPUOpCreatePipeline, ID: 1, Pipeline: &driver.GPUPipelineDesc{
						Vertex:    driver.GPUShaderStage{IR: ir},
						Fragment:  driver.GPUShaderStage{IR: ir},
						Primitive: driver.GPUPrimitiveState{FrontFace: driver.GPUFrontCW, CullMode: driver.GPUCullBack},
						Targets:   []driver.GPUColorTargetState{{Format: driver.GPUFormatRGBA8Unorm}},
					}},
				},
				Passes: []driver.GPUPass{{
					ColorAttachments: []driver.GPUColorAttachment{{Texture: tc.texture, LoadOp: driver.GPULoadClear}},
					Commands: []driver.GPUCommand{
						{Kind: driver.GPUCmdSetViewport, F0: 10, F1: 20, F2: 100, F3: 60, F5: 1},
						{Kind: driver.GPUCmdSetScissor, I0: 12, I1: 24, I2: 50, I3: 40},
						{Kind: driver.GPUCmdSetPipeline, ID: 1},
						{Kind: driver.GPUCmdDraw, U0: 3},
					},
				}},
			}, 9, 200, 150)
			if len(errs) != 0 {
				t.Fatalf("errs: %+v", errs)
			}
			if gl.viewport != tc.viewport || gl.scissor != tc.scissor || gl.rows != tc.rows || gl.frontFace != tc.frontFace {
				t.Errorf("viewport %v, scissor %v, rows %d, front face %#x, want %v, %v, %d, %#x", gl.viewport, gl.scissor, gl.rows, gl.frontFace, tc.viewport, tc.scissor, tc.rows, tc.frontFace)
			}
		})
	}
}

func TestGLGPUSurfaceColorWithDepthTextureUsesScratchTarget(t *testing.T) {
	ir := compileTestWGSL(t, testTexturedLitWGSL)
	const (
		surfaceFBO = 42
		surfW      = 12
		surfH      = 8
	)
	for _, tc := range []struct {
		name          string
		loadOp        driver.GPULoadOp
		storeOp       driver.GPUStoreOp
		extraColorTex bool
		surfaceAt1    bool
		wantBlits     int
		wantDrawBufs  []uint32
	}{
		{"clear_store", driver.GPULoadClear, driver.GPUStoreStore, false, false, 1, []uint32{gpuGLColorAttachment0}},
		{"load_store", driver.GPULoadLoad, driver.GPUStoreStore, false, false, 2, []uint32{gpuGLColorAttachment0}},
		{"clear_discard", driver.GPULoadClear, driver.GPUStoreDiscard, false, false, 0, []uint32{gpuGLColorAttachment0}},
		{"mixed_color_attachments", driver.GPULoadClear, driver.GPUStoreStore, true, false, 1, []uint32{gpuGLColorAttachment0, gpuGLColorAttachment0 + 1}},
		{"mixed_surface_at_slot_1", driver.GPULoadLoad, driver.GPUStoreStore, true, true, 2, []uint32{gpuGLColorAttachment0, gpuGLColorAttachment0 + 1}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			gl := newMockGL()
			ctx := newGLGPUContext(gl, true, 1, driver.DefaultGPULimits(), driver.GPUFeatures{})
			ops := []driver.GPUResourceOp{
				{Kind: driver.GPUOpCreateTexture, ID: 2, Texture: &driver.GPUTextureDesc{Width: surfW, Height: surfH, Format: driver.GPUFormatDepth32Float, Usage: driver.GPUTextureRenderAttachment}},
				{Kind: driver.GPUOpCreatePipeline, ID: 1, Pipeline: &driver.GPUPipelineDesc{
					Vertex:       driver.GPUShaderStage{IR: ir},
					Fragment:     driver.GPUShaderStage{IR: ir},
					Primitive:    driver.GPUPrimitiveState{FrontFace: driver.GPUFrontCW, CullMode: driver.GPUCullBack},
					DepthStencil: &driver.GPUDepthStencilState{Format: driver.GPUFormatDepth32Float, DepthWrite: true, DepthCompare: driver.GPUCompareLess},
					Targets:      []driver.GPUColorTargetState{{Format: driver.GPUFormatRGBA8Unorm}},
				}},
			}
			if tc.extraColorTex {
				ops = append(ops[:1], append([]driver.GPUResourceOp{
					{Kind: driver.GPUOpCreateTexture, ID: 3, Texture: &driver.GPUTextureDesc{Width: surfW, Height: surfH, Format: driver.GPUFormatRGBA8Unorm, Usage: driver.GPUTextureRenderAttachment}},
				}, ops[1:]...)...)
			}
			surfCA := driver.GPUColorAttachment{Texture: 0, LoadOp: tc.loadOp, StoreOp: tc.storeOp, ClearColor: driver.RGB(0xff0000)}
			var colors []driver.GPUColorAttachment
			surfSlot := uint32(0)
			if tc.extraColorTex && tc.surfaceAt1 {
				colors = []driver.GPUColorAttachment{
					{Texture: 3, LoadOp: driver.GPULoadClear, StoreOp: driver.GPUStoreStore, ClearColor: driver.RGB(0x0000ff)},
					surfCA,
				}
				surfSlot = 1
			} else if tc.extraColorTex {
				colors = []driver.GPUColorAttachment{
					surfCA,
					{Texture: 3, LoadOp: driver.GPULoadClear, StoreOp: driver.GPUStoreStore, ClearColor: driver.RGB(0x0000ff)},
				}
			} else {
				colors = []driver.GPUColorAttachment{surfCA}
			}
			pass := driver.GPUPass{
				ColorAttachments: colors,
				DepthStencil: &driver.GPUDepthStencilAttachment{
					Texture: 2, DepthLoadOp: driver.GPULoadClear, DepthStoreOp: driver.GPUStoreStore, ClearDepth: 1,
				},
				Commands: []driver.GPUCommand{
					{Kind: driver.GPUCmdSetPipeline, ID: 1},
					{Kind: driver.GPUCmdDraw, U0: 3},
				},
			}
			if passIsOffscreen(pass) {
				t.Fatal("pass with surface color and explicit depth texture classified as offscreen")
			}
			if !frameHasSwapchainPass(driver.GPUFrame{Passes: []driver.GPUPass{pass}}) {
				t.Fatal("pass with surface color and explicit depth texture not counted as swapchain pass")
			}
			_, errs := ctx.executeFrame(driver.GPUFrame{Ops: ops, Passes: []driver.GPUPass{pass}}, surfaceFBO, surfW, surfH)
			if len(errs) != 0 {
				t.Fatalf("executeFrame: %+v", errs)
			}
			if len(gl.invalidBlits) != 0 || len(gl.invalidDrawBufs) != 0 {
				t.Fatalf("invalid GLES3 blits=%v drawBufs=%v", gl.invalidBlits, gl.invalidDrawBufs)
			}
			if len(gl.drawCalls) != 1 {
				t.Fatalf("drawCalls = %d, want 1", len(gl.drawCalls))
			}
			drawFBO := gl.drawCalls[0].fbo
			if drawFBO == 0 || drawFBO == surfaceFBO {
				t.Fatalf("draw targeted FBO %d, want internal scratch FBO", drawFBO)
			}
			if !slices.Equal(gl.drawBufs, tc.wantDrawBufs) {
				t.Errorf("drawBufs = %#x, want %#x", gl.drawBufs, tc.wantDrawBufs)
			}
			// Must render top-row-first (glRowsDown = -1) so explicit depth and MRT textures stay aligned with every other offscreen pass.
			if gl.rows != glRowsDown || gl.frontFace != gpuGLCCW || gl.viewport != [4]int32{0, 0, surfW, surfH} {
				t.Errorf("rows = %d frontFace = %#x viewport = %v, want glRowsDown (%d), CCW (%#x) and [0 0 %d %d]", gl.rows, gl.frontFace, gl.viewport, glRowsDown, gpuGLCCW, surfW, surfH)
			}
			colorTex := gl.fboAttachments[[2]uint32{drawFBO, gpuGLColorAttachment0 + surfSlot}]
			size, ok := gl.liveTextureSizes[colorTex]
			if colorTex == 0 || !ok || size != [2]int32{surfW, surfH} {
				t.Errorf("scratch color attachment = %d size=%v (ok=%v), want live %dx%d 1x texture", colorTex, size, ok, surfW, surfH)
			}
			if tc.extraColorTex {
				otherSlot := uint32(1)
				if tc.surfaceAt1 {
					otherSlot = 0
				}
				if got, want := gl.fboAttachments[[2]uint32{drawFBO, gpuGLColorAttachment0 + otherSlot}], ctx.textures[3].glID; got != want {
					t.Errorf("offscreen color attachment = %d, want texture %d", got, want)
				}
			}
			depth := gl.fboAttachments[[2]uint32{drawFBO, gpuGLDepthAttachment}]
			if depth != ctx.textures[2].glID {
				t.Errorf("depth attachment = %d, want explicit depth texture %d", depth, ctx.textures[2].glID)
			}
			if len(gl.blitRecords) != tc.wantBlits {
				t.Fatalf("blitCalls = %d, want %d (%+v)", len(gl.blitRecords), tc.wantBlits, gl.blitRecords)
			}
			if tc.loadOp == driver.GPULoadLoad {
				b := gl.blitRecords[0]
				if b.readFBO != surfaceFBO || b.drawFBO != drawFBO ||
					b.srcX0 != 0 || b.srcY0 != surfH || b.srcX1 != surfW || b.srcY1 != 0 ||
					b.dstX0 != 0 || b.dstY0 != 0 || b.dstX1 != surfW || b.dstY1 != surfH {
					t.Errorf("load blit = %+v, want Y-flipped surface %d (0,%d,%d,0) -> scratch %d (0,0,%d,%d)", b, surfaceFBO, surfH, surfW, drawFBO, surfW, surfH)
				}
			}
			if tc.storeOp == driver.GPUStoreStore {
				b := gl.blitRecords[len(gl.blitRecords)-1]
				if b.readFBO != drawFBO || b.drawFBO != surfaceFBO || b.mask != gpuGLColorBufferBit ||
					b.srcX0 != 0 || b.srcY0 != surfH || b.srcX1 != surfW || b.srcY1 != 0 ||
					b.dstX0 != 0 || b.dstY0 != 0 || b.dstX1 != surfW || b.dstY1 != surfH {
					t.Errorf("final surface blit = %+v, want Y-flipped scratch %d (0,%d,%d,0) -> surface %d (0,0,%d,%d)", b, drawFBO, surfH, surfW, surfaceFBO, surfW, surfH)
				}
			}
			ctx.destroyAll()
			if len(gl.liveTextures) != 0 || len(gl.liveRenderbuffers) != 0 || len(gl.livePrograms) != 0 || len(gl.liveVAOs) != 0 {
				t.Errorf("leaked GL objects after destroyAll: tex=%d rb=%d prog=%d vao=%d", len(gl.liveTextures), len(gl.liveRenderbuffers), len(gl.livePrograms), len(gl.liveVAOs))
			}
		})
	}
}

// checkSwapchainResolve checks that blits resolve fbo as it lies, then turn its rows over into dst.
func checkSwapchainResolve(t *testing.T, blits []mockBlitCall, fbo, dst uint32, w, h int32) {
	t.Helper()
	if len(blits) != 2 {
		t.Fatalf("%d blits, want a resolve and a flip (%+v)", len(blits), blits)
	}
	if b := blits[0]; b.readFBO != fbo || b.drawFBO == dst || b.srcX1 != w || b.srcY0 != 0 || b.srcY1 != h || b.dstX1 != w || b.dstY0 != 0 || b.dstY1 != h || b.scissorEnabled {
		t.Errorf("resolve blit = %+v, want all of %d unflipped, unscissored", b, fbo)
	}
	if b := blits[1]; b.readFBO != blits[0].drawFBO || b.drawFBO != dst || b.srcX1 != w || b.srcY0 != h || b.srcY1 != 0 || b.dstX1 != w || b.dstY0 != 0 || b.dstY1 != h || b.scissorEnabled {
		t.Errorf("flip blit = %+v, want all of %d flipped into %d, unscissored", b, blits[0].drawFBO, dst)
	}
}

func TestGLGPUSurfaceColorWithDepthTextureMSAA(t *testing.T) {
	ir := compileTestWGSL(t, testTexturedLitWGSL)
	const (
		resolveFBO = 99
		surfW      = 16
		surfH      = 10
	)

	t.Run("msaa4x_swapchain_with_1x_depth", func(t *testing.T) {
		gl := newMockGL()
		ctx := newGLGPUContext(gl, true, 1, driver.DefaultGPULimits(), driver.GPUFeatures{MSAA4x: true, Depth32Float: true})
		var msaa glSwapchainMSAA
		msaaFBO := msaa.ensure(ctx, surfW, surfH, 4, driver.GPUFormatRGBA8Unorm, driver.GPUFormatDepth24Plus)
		if msaaFBO == 0 {
			t.Fatal("msaa.ensure returned 0")
		}

		_, errs := ctx.executeFrameResolved(driver.GPUFrame{
			Ops: []driver.GPUResourceOp{
				{Kind: driver.GPUOpCreateTexture, ID: 2, Texture: &driver.GPUTextureDesc{
					Width: surfW, Height: surfH, SampleCount: 1, Format: driver.GPUFormatDepth32Float, Usage: driver.GPUTextureRenderAttachment,
				}},
				{Kind: driver.GPUOpCreatePipeline, ID: 1, Pipeline: &driver.GPUPipelineDesc{
					Vertex:       driver.GPUShaderStage{IR: ir},
					Fragment:     driver.GPUShaderStage{IR: ir},
					DepthStencil: &driver.GPUDepthStencilState{Format: driver.GPUFormatDepth32Float, DepthWrite: true, DepthCompare: driver.GPUCompareLess},
					Targets:      []driver.GPUColorTargetState{{Format: driver.GPUFormatRGBA8Unorm}},
					SampleCount:  1,
				}},
			},
			Passes: []driver.GPUPass{{
				ColorAttachments: []driver.GPUColorAttachment{{
					Texture: 0, LoadOp: driver.GPULoadLoad, StoreOp: driver.GPUStoreStore,
				}},
				DepthStencil: &driver.GPUDepthStencilAttachment{
					Texture: 2, DepthLoadOp: driver.GPULoadClear, DepthStoreOp: driver.GPUStoreStore, ClearDepth: 1,
				},
				Commands: []driver.GPUCommand{
					{Kind: driver.GPUCmdSetPipeline, ID: 1},
					{Kind: driver.GPUCmdDraw, U0: 3},
				},
			}},
		}, &msaa, resolveFBO, surfW, surfH)
		if len(errs) != 0 {
			t.Fatalf("executeFrameResolved: %+v", errs)
		}
		if len(gl.invalidBlits) != 0 || len(gl.invalidDrawBufs) != 0 {
			t.Fatalf("invalid GLES3 blits=%v drawBufs=%v", gl.invalidBlits, gl.invalidDrawBufs)
		}
		if gl.rows != glRowsDown {
			t.Errorf("rows = %d, want glRowsDown (%d)", gl.rows, glRowsDown)
		}
		// Draw 0: scene triangle into 1x scratchFBO; Draw 1: fullscreen triangle sampling 1x scratch texture into 4x msaaFBO, whose top row is first too.
		if len(gl.drawCalls) != 2 {
			t.Fatalf("drawCalls = %d, want 2 (%+v)", len(gl.drawCalls), gl.drawCalls)
		}
		scratchFBO := gl.drawCalls[0].fbo
		scratchTex := ctx.surfaceScratch[0].glID
		if ctx.surfaceScratch[0].isRB || ctx.surfaceScratch[0].samples != 1 {
			t.Fatalf("surfaceScratch[0] = %+v, want 1x texture matching 1x depth texture", ctx.surfaceScratch[0])
		}
		if gl.drawCalls[1].fbo != msaaFBO || gl.drawCalls[1].tex0 != scratchTex || gl.drawCalls[1].count != 3 || gl.flip {
			t.Errorf("store draw = %+v (flip %v), want unflipped fullscreen triangle sampling scratchTex %d into msaaFBO %d", gl.drawCalls[1], gl.flip, scratchTex, msaaFBO)
		}
		// Blit 0: unflipped MSAA resolve msaaFBO -> drawFBO (blitTex).
		// Blit 1: unflipped 1x blit drawFBO (blitTex) -> 1x scratchFBO.
		// Blits 2 and 3: end-of-frame resolve msaaFBO -> drawFBO (blitTex), then Y-flipped -> resolveFBO.
		if len(gl.blitRecords) != 4 {
			t.Fatalf("blitRecords = %d, want 4 (%+v)", len(gl.blitRecords), gl.blitRecords)
		}
		if b := gl.blitRecords[0]; b.readFBO != msaaFBO || b.srcY0 != 0 || b.srcY1 != surfH || b.dstY0 != 0 || b.dstY1 != surfH {
			t.Errorf("load MSAA resolve blit = %+v, want unflipped (0,0,%d,%d)", b, surfW, surfH)
		}
		if b := gl.blitRecords[1]; b.drawFBO != scratchFBO || b.srcY0 != 0 || b.srcY1 != surfH || b.dstY0 != 0 || b.dstY1 != surfH {
			t.Errorf("load 1x blit = %+v, want unflipped into scratchFBO %d", b, scratchFBO)
		}
		checkSwapchainResolve(t, gl.blitRecords[2:], msaaFBO, resolveFBO, surfW, surfH)

		msaa.release(gl)
		ctx.destroyAll()
		if len(gl.liveTextures) != 0 || len(gl.liveRenderbuffers) != 0 || len(gl.liveFBOs) != 0 || len(gl.livePrograms) != 0 || len(gl.liveVAOs) != 0 {
			t.Errorf("leaked GL objects: tex=%d rb=%d fbo=%d prog=%d vao=%d", len(gl.liveTextures), len(gl.liveRenderbuffers), len(gl.liveFBOs), len(gl.livePrograms), len(gl.liveVAOs))
		}
	})

	t.Run("msaa4x_swapchain_with_4x_depth", func(t *testing.T) {
		gl := newMockGL()
		ctx := newGLGPUContext(gl, true, 1, driver.DefaultGPULimits(), driver.GPUFeatures{MSAA4x: true, Depth32Float: true})
		var msaa glSwapchainMSAA
		msaaFBO := msaa.ensure(ctx, surfW, surfH, 4, driver.GPUFormatRGBA8Unorm, driver.GPUFormatDepth24Plus)
		pass := func(load driver.GPULoadOp) driver.GPUPass {
			return driver.GPUPass{
				ColorAttachments: []driver.GPUColorAttachment{{LoadOp: load, StoreOp: driver.GPUStoreStore}},
				DepthStencil:     &driver.GPUDepthStencilAttachment{Texture: 2, DepthLoadOp: driver.GPULoadClear, ClearDepth: 1},
				Commands:         []driver.GPUCommand{{Kind: driver.GPUCmdSetPipeline, ID: 1}, {Kind: driver.GPUCmdDraw, U0: 3}},
			}
		}
		_, errs := ctx.executeFrameResolved(driver.GPUFrame{
			Ops: []driver.GPUResourceOp{
				{Kind: driver.GPUOpCreateTexture, ID: 2, Texture: &driver.GPUTextureDesc{
					Width: surfW, Height: surfH, SampleCount: 4, Format: driver.GPUFormatDepth32Float, Usage: driver.GPUTextureRenderAttachment,
				}},
				{Kind: driver.GPUOpCreatePipeline, ID: 1, Pipeline: &driver.GPUPipelineDesc{
					Vertex:       driver.GPUShaderStage{IR: ir},
					Fragment:     driver.GPUShaderStage{IR: ir},
					DepthStencil: &driver.GPUDepthStencilState{Format: driver.GPUFormatDepth32Float, DepthWrite: true, DepthCompare: driver.GPUCompareLess},
					Targets:      []driver.GPUColorTargetState{{Format: driver.GPUFormatRGBA8Unorm}},
					SampleCount:  4,
				}},
			},
			Passes: []driver.GPUPass{pass(driver.GPULoadClear), pass(driver.GPULoadLoad)},
		}, &msaa, resolveFBO, surfW, surfH)
		if len(errs) != 0 {
			t.Fatalf("executeFrameResolved: %+v", errs)
		}
		// Both passes draw into the swapchain's own renderbuffer beside the depth texture, so the second finds every sample of the first (#6723).
		if len(gl.drawCalls) != 2 || len(ctx.surfaceScratch) != 0 {
			t.Fatalf("draws %+v with %d scratch targets, want the 2 of the passes and none", gl.drawCalls, len(ctx.surfaceScratch))
		}
		for _, d := range gl.drawCalls {
			if got := gl.fboAttachments[[2]uint32{d.fbo, gpuGLColorAttachment0}]; got != msaa.colorRB {
				t.Errorf("framebuffer %d draws into %d, want colorRB %d", d.fbo, got, msaa.colorRB)
			}
		}
		if gl.rows != glRowsDown {
			t.Errorf("rows = %d, want glRowsDown (%d)", gl.rows, glRowsDown)
		}
		checkSwapchainResolve(t, gl.blitRecords, msaaFBO, resolveFBO, surfW, surfH)
		if len(gl.invalidBlits) != 0 || len(gl.invalidDrawBufs) != 0 {
			t.Errorf("invalid GLES3 blits=%v drawBufs=%v", gl.invalidBlits, gl.invalidDrawBufs)
		}
		msaa.release(gl)
		ctx.destroyAll()
		if len(gl.liveTextures) != 0 || len(gl.liveRenderbuffers) != 0 || len(gl.liveFBOs) != 0 {
			t.Errorf("leaked GL objects: tex=%d rb=%d fbo=%d", len(gl.liveTextures), len(gl.liveRenderbuffers), len(gl.liveFBOs))
		}
	})

	t.Run("1x_swapchain_with_4x_depth", func(t *testing.T) {
		gl := newMockGL()
		ctx := newGLGPUContext(gl, true, 1, driver.DefaultGPULimits(), driver.GPUFeatures{MSAA4x: true, Depth32Float: true})
		_, errs := ctx.executeFrame(driver.GPUFrame{
			Ops: []driver.GPUResourceOp{
				{Kind: driver.GPUOpCreateTexture, ID: 2, Texture: &driver.GPUTextureDesc{
					Width: surfW, Height: surfH, SampleCount: 4, Format: driver.GPUFormatDepth32Float, Usage: driver.GPUTextureRenderAttachment,
				}},
				{Kind: driver.GPUOpCreatePipeline, ID: 1, Pipeline: &driver.GPUPipelineDesc{
					Vertex:       driver.GPUShaderStage{IR: ir},
					Fragment:     driver.GPUShaderStage{IR: ir},
					DepthStencil: &driver.GPUDepthStencilState{Format: driver.GPUFormatDepth32Float, DepthWrite: true, DepthCompare: driver.GPUCompareLess},
					Targets:      []driver.GPUColorTargetState{{Format: driver.GPUFormatRGBA8Unorm}},
					SampleCount:  4,
				}},
			},
			Passes: []driver.GPUPass{{
				ColorAttachments: []driver.GPUColorAttachment{{
					Texture: 0, LoadOp: driver.GPULoadLoad, StoreOp: driver.GPUStoreStore,
				}},
				DepthStencil: &driver.GPUDepthStencilAttachment{
					Texture: 2, DepthLoadOp: driver.GPULoadClear, DepthStoreOp: driver.GPUStoreStore, ClearDepth: 1,
				},
				Commands: []driver.GPUCommand{
					{Kind: driver.GPUCmdSetPipeline, ID: 1},
					{Kind: driver.GPUCmdDraw, U0: 3},
				},
			}},
		}, resolveFBO, surfW, surfH)
		if len(errs) != 0 {
			t.Fatalf("executeFrame: %+v", errs)
		}
		if len(gl.invalidBlits) != 0 || len(gl.invalidDrawBufs) != 0 {
			t.Fatalf("invalid GLES3 blits=%v drawBufs=%v", gl.invalidBlits, gl.invalidDrawBufs)
		}
		if !ctx.surfaceScratch[0].isRB || ctx.surfaceScratch[0].samples != 4 {
			t.Fatalf("surfaceScratch[0] = %+v, want 4x renderbuffer matching 4x depth attachment", ctx.surfaceScratch[0])
		}
		// Blit 0: unflipped copy resolveFBO -> readFBO (blitTex) for shader load into 4x renderbuffer.
		// Blit 1: unflipped MSAA resolve 4x scratchFBO -> drawFBO (blitTex).
		// Blit 2: Y-flipped 1x blit drawFBO (blitTex) -> 1x resolveFBO.
		if len(gl.blitRecords) != 3 {
			t.Fatalf("blitRecords = %d, want 3 (%+v)", len(gl.blitRecords), gl.blitRecords)
		}
		if b := gl.blitRecords[2]; b.drawFBO != resolveFBO || b.srcY0 != surfH || b.srcY1 != 0 || b.dstY0 != 0 || b.dstY1 != surfH {
			t.Errorf("final Y-flip blit = %+v, want flipped into resolveFBO %d", b, resolveFBO)
		}
		ctx.destroyAll()
		if len(gl.liveTextures) != 0 || len(gl.liveRenderbuffers) != 0 || len(gl.liveFBOs) != 0 || len(gl.livePrograms) != 0 || len(gl.liveVAOs) != 0 {
			t.Errorf("leaked GL objects: tex=%d rb=%d fbo=%d prog=%d vao=%d", len(gl.liveTextures), len(gl.liveRenderbuffers), len(gl.liveFBOs), len(gl.livePrograms), len(gl.liveVAOs))
		}
	})
}

func TestGLGPURenderStateDepthCullBlendViewportScissor(t *testing.T) {
	ir := compileTestWGSL(t, testTexturedLitWGSL)
	gl := newMockGL()
	ctx := newGLGPUContext(gl, false, 1, driver.DefaultGPULimits(), driver.GPUFeatures{})

	frame := driver.GPUFrame{
		Generation: 1,
		Ops: []driver.GPUResourceOp{
			{Kind: driver.GPUOpCreatePipeline, ID: 1, Pipeline: &driver.GPUPipelineDesc{
				Vertex:   driver.GPUShaderStage{IR: ir},
				Fragment: driver.GPUShaderStage{IR: ir},
				Primitive: driver.GPUPrimitiveState{
					Topology:  driver.GPUTopologyTriangleStrip,
					FrontFace: driver.GPUFrontCW,
					CullMode:  driver.GPUCullBack,
				},
				DepthStencil: &driver.GPUDepthStencilState{
					Format:              driver.GPUFormatDepth24Plus,
					DepthWrite:          true,
					DepthCompare:        driver.GPUCompareLessEqual,
					DepthBias:           2,
					DepthBiasSlopeScale: 1.5,
				},
				Targets: []driver.GPUColorTargetState{{
					Format:    driver.GPUFormatRGBA8Unorm,
					WriteMask: driver.GPUColorWriteRed | driver.GPUColorWriteBlue,
					Blend: &driver.GPUBlendState{
						Color: driver.GPUBlendComponent{SrcFactor: driver.GPUBlendSrcAlpha, DstFactor: driver.GPUBlendOneMinusSrcAlpha, Operation: driver.GPUBlendAdd},
						Alpha: driver.GPUBlendComponent{SrcFactor: driver.GPUBlendOne, DstFactor: driver.GPUBlendZero, Operation: driver.GPUBlendMax},
					},
				}},
			}},
		},
		Passes: []driver.GPUPass{{
			ColorAttachments: []driver.GPUColorAttachment{{LoadOp: driver.GPULoadClear, ClearColor: driver.RGB(0x010203)}},
			DepthStencil:     &driver.GPUDepthStencilAttachment{DepthLoadOp: driver.GPULoadClear, ClearDepth: 1.0},
			Commands: []driver.GPUCommand{
				{Kind: driver.GPUCmdSetViewport, F0: 10, F1: 20, F2: 100, F3: 60, F4: 0.1, F5: 0.9},
				{Kind: driver.GPUCmdSetScissor, I0: 12, I1: 24, I2: 50, I3: 40},
				{Kind: driver.GPUCmdSetBlendConstant, F0: 0.2, F1: 0.4, F2: 0.6, F3: 0.8},
				{Kind: driver.GPUCmdSetPipeline, ID: 1},
				{Kind: driver.GPUCmdDraw, U0: 4, U1: 0},
			},
		}},
	}

	_, errs := ctx.executeFrame(frame, 9, 200, 150)
	if len(errs) != 0 {
		t.Fatalf("errs: %+v", errs)
	}
	// Viewport Y flipped from top-left (y=20, h=60 in 150px surface -> glY = 150 - 80 = 70).
	if gl.viewport != [4]int32{10, 70, 100, 60} {
		t.Errorf("viewport = %v, want [10 70 100 60]", gl.viewport)
	}
	if gl.depthRange != [2]float32{0.1, 0.9} {
		t.Errorf("depthRange = %v, want [0.1 0.9]", gl.depthRange)
	}
	// Scissor Y flipped (y=24, h=40 in 150px surface -> glY = 150 - 64 = 86).
	if gl.scissor != [4]int32{12, 86, 50, 40} {
		t.Errorf("scissor = %v, want [12 86 50 40]", gl.scissor)
	}
	if gl.frontFace != gpuGLCW || gl.cullFace != gpuGLBack || !gl.enabledCaps[gpuGLCullFace] {
		t.Errorf("cull/frontFace state mismatch: front=%x cull=%x enabled=%v", gl.frontFace, gl.cullFace, gl.enabledCaps[gpuGLCullFace])
	}
	if !gl.enabledCaps[gpuGLDepthTest] || gl.depthFunc != gpuGLLEqual || !gl.enabledCaps[gpuGLPolygonOffsetFill] || gl.polyOffset != [2]float32{1.5, 2} {
		t.Errorf("depth state mismatch: test=%v func=%x poly=%v offset=%v", gl.enabledCaps[gpuGLDepthTest], gl.depthFunc, gl.enabledCaps[gpuGLPolygonOffsetFill], gl.polyOffset)
	}
	if !gl.enabledCaps[gpuGLBlend] || gl.blendFuncs != [4]uint32{gpuGLSrcAlpha, gpuGLOneMinusSrcAlpha, gpuGLOne, gpuGLZero} || gl.blendOps != [2]uint32{gpuGLFuncAdd, gpuGLMax} {
		t.Errorf("blend state mismatch: enabled=%v funcs=%x ops=%x", gl.enabledCaps[gpuGLBlend], gl.blendFuncs, gl.blendOps)
	}
	if gl.blendColor != [4]float32{0.2, 0.4, 0.6, 0.8} {
		t.Errorf("blendColor = %v", gl.blendColor)
	}
	// After executeFrame finishes, clean GTK state is restored: defaultFBO, VAO=0, prog=0, scissor off, masks enabled.
	if gl.boundFBO != 9 || gl.boundVAO != 0 || gl.boundProg != 0 || gl.enabledCaps[gpuGLScissorTest] || gl.colorMask != [4]bool{true, true, true, true} || !gl.depthMask {
		t.Errorf("post-frame state not restored cleanly: fbo=%d vao=%d prog=%d scissor=%v colorMask=%v depthMask=%v", gl.boundFBO, gl.boundVAO, gl.boundProg, gl.enabledCaps[gpuGLScissorTest], gl.colorMask, gl.depthMask)
	}
}

func TestGLGPUOffscreenFBOAndReadback(t *testing.T) {
	gl := newMockGL()
	// 2x2 RGBA pixels returned by mock glReadPixels (OpenGL bottom-to-top): bottom row = blue (0,0,255,255), top row = red (255,0,0,255)
	gl.readPixelsSource = []byte{
		0, 0, 255, 255, 0, 0, 255, 255,
		255, 0, 0, 255, 255, 0, 0, 255,
	}
	ctx := newGLGPUContext(gl, false, 1, driver.DefaultGPULimits(), driver.GPUFeatures{})

	frame := driver.GPUFrame{
		Generation: 1,
		Ops: []driver.GPUResourceOp{
			{Kind: driver.GPUOpCreateTexture, ID: 1, Texture: &driver.GPUTextureDesc{Width: 2, Height: 2, Format: driver.GPUFormatRGBA8Unorm, Usage: driver.GPUTextureRenderAttachment | driver.GPUTextureSampled}},
			{Kind: driver.GPUOpCreateTexture, ID: 2, Texture: &driver.GPUTextureDesc{Width: 2, Height: 2, Format: driver.GPUFormatDepth24Plus, Usage: driver.GPUTextureRenderAttachment}},
			{Kind: driver.GPUOpCreateTexture, ID: 3, Texture: &driver.GPUTextureDesc{Width: 2, Height: 2, Format: driver.GPUFormatRGBA8Unorm, Usage: driver.GPUTextureSampled | driver.GPUTextureCopyDst}},
			{Kind: driver.GPUOpWriteTexture, ID: 3, Data: make([]byte, 16), TextureDst: driver.GPUTextureCopy{Texture: 3}},
			{Kind: driver.GPUOpReadTexture, ID: 1, ReadbackID: 101, ReadbackRegion: driver.GPUTextureRegion{Width: 2, Height: 2}},
			{Kind: driver.GPUOpReadTexture, ID: 3, ReadbackID: 102, ReadbackRegion: driver.GPUTextureRegion{Width: 2, Height: 2}},
			{Kind: driver.GPUOpReadTexture, ReadbackID: 103, ReadbackSurface: true, ReadbackRegion: driver.GPUTextureRegion{Width: 2, Height: 2}},
		},
		Passes: []driver.GPUPass{{
			ColorAttachments: []driver.GPUColorAttachment{{Texture: 1, LoadOp: driver.GPULoadClear, ClearColor: driver.RGB(0xff0000)}},
			DepthStencil:     &driver.GPUDepthStencilAttachment{Texture: 2, DepthLoadOp: driver.GPULoadClear, ClearDepth: 1.0},
		}},
	}

	rbs, errs := ctx.executeFrame(frame, 77, 2, 2)
	if len(errs) != 0 {
		t.Fatalf("unexpected errs: %+v", errs)
	}
	if len(rbs) != 3 {
		t.Fatalf("readbacks len = %d, want 3", len(rbs))
	}
	// Drawn (ID 1) and uploaded (ID 3) textures both hold their top row first, so neither flips.
	if !bytes.Equal(rbs[0].pixels[:4], []byte{0, 0, 255, 255}) || !bytes.Equal(rbs[0].pixels[8:12], []byte{255, 0, 0, 255}) {
		t.Errorf("rendered texture readback unexpectedly flipped: %v", rbs[0].pixels)
	}
	if !bytes.Equal(rbs[1].pixels[:4], []byte{0, 0, 255, 255}) {
		t.Errorf("uploaded texture readback unexpectedly flipped: %v", rbs[1].pixels)
	}
	// Surface readback (ID 103) reads from defaultFBO with flipY!
	if !bytes.Equal(rbs[2].pixels[:4], []byte{255, 0, 0, 255}) {
		t.Errorf("surface readback not flipped to top-row-first: %v", rbs[2].pixels)
	}
	// Verify FBO attached both color texture 1 and depth texture 2.
	if gl.fboAttachments[[2]uint32{ctx.scratchFBO, gpuGLColorAttachment0}] != ctx.textures[1].glID {
		t.Errorf("scratchFBO color attachment mismatch")
	}
	if gl.fboAttachments[[2]uint32{ctx.scratchFBO, gpuGLDepthAttachment}] != ctx.textures[2].glID {
		t.Errorf("scratchFBO depth attachment mismatch")
	}
}

func TestGLGPUTextureUploadFormatsBGRAPaddingCubeAndArray(t *testing.T) {
	gl := newMockGL()
	ctx := newGLGPUContext(gl, true, 1, driver.DefaultGPULimits(), driver.GPUFeatures{})

	// 2x2 BGRA8Unorm with padded BytesPerRow=12 (8 bytes pixels + 4 bytes padding per row)
	bgraPadded := []byte{
		10, 20, 30, 255, 40, 50, 60, 255, 0, 0, 0, 0,
		70, 80, 90, 255, 100, 110, 120, 255, 0, 0, 0, 0,
	}
	// 2x2 RGBA8Unorm with padded BytesPerRow=16 (4 pixels per row stride -> UNPACK_ROW_LENGTH=4)
	rgbaPadded := make([]byte, 32)

	frame := driver.GPUFrame{
		Ops: []driver.GPUResourceOp{
			{Kind: driver.GPUOpCreateTexture, ID: 1, Texture: &driver.GPUTextureDesc{Width: 2, Height: 2, Format: driver.GPUFormatBGRA8Unorm, Usage: driver.GPUTextureSampled}},
			{Kind: driver.GPUOpWriteTexture, ID: 1, Data: bgraPadded, TextureDst: driver.GPUTextureCopy{Texture: 1}, DataLayout: driver.GPUDataLayout{BytesPerRow: 12, RowsPerImage: 2}},
			{Kind: driver.GPUOpCreateTexture, ID: 2, Texture: &driver.GPUTextureDesc{Width: 2, Height: 2, Format: driver.GPUFormatRGBA8Unorm, Usage: driver.GPUTextureSampled}},
			{Kind: driver.GPUOpWriteTexture, ID: 2, Data: rgbaPadded, TextureDst: driver.GPUTextureCopy{Texture: 2}, DataLayout: driver.GPUDataLayout{BytesPerRow: 16, RowsPerImage: 2}},
			{Kind: driver.GPUOpCreateTexture, ID: 3, Texture: &driver.GPUTextureDesc{Dimension: driver.GPUDimCube, Width: 4, Height: 4, Layers: 6, Format: driver.GPUFormatRGBA8Unorm, Usage: driver.GPUTextureSampled}},
			{Kind: driver.GPUOpWriteTexture, ID: 3, Data: make([]byte, 4*4*4), TextureDst: driver.GPUTextureCopy{Texture: 3, ArrayLayer: 2}},
			{Kind: driver.GPUOpCreateTexture, ID: 4, Texture: &driver.GPUTextureDesc{Dimension: driver.GPUDim2DArray, Width: 4, Height: 4, Layers: 3, Format: driver.GPUFormatRGBA8Unorm, Usage: driver.GPUTextureSampled}},
			{Kind: driver.GPUOpWriteTexture, ID: 4, Data: make([]byte, 4*4*4), TextureDst: driver.GPUTextureCopy{Texture: 4, ArrayLayer: 1}},
			{Kind: driver.GPUOpCreateTexture, ID: 5, Texture: &driver.GPUTextureDesc{Dimension: driver.GPUDim3D, Width: 2, Height: 2, Depth: 4, MipLevels: 2, Format: driver.GPUFormatRGBA8Unorm, Usage: driver.GPUTextureSampled}},
			{Kind: driver.GPUOpWriteTexture, ID: 5, Data: make([]byte, 2*2*2*4), TextureDst: driver.GPUTextureCopy{Texture: 5, OriginZ: 1}, DataLayout: driver.GPUDataLayout{BytesPerRow: 8, RowsPerImage: 2}},
		},
	}

	_, errs := ctx.executeFrame(frame, 1, 16, 16)
	if len(errs) != 0 {
		t.Fatalf("unexpected errs: %+v", errs)
	}
	if len(gl.texUploads) != 5 {
		t.Fatalf("texUploads = %d, want 5", len(gl.texUploads))
	}
	// Upload 0: BGRA swizzled to RGBA and repacked tightly.
	wantSwizzled := []byte{
		30, 20, 10, 255, 60, 50, 40, 255,
		90, 80, 70, 255, 120, 110, 100, 255,
	}
	if !bytes.Equal(gl.texUploads[0].data, wantSwizzled) || gl.texUploads[0].rowLen != 0 {
		t.Errorf("BGRA upload = %v rowLen=%d, want %v rowLen=0", gl.texUploads[0].data, gl.texUploads[0].rowLen, wantSwizzled)
	}
	// Upload 1: RGBA padded row length = 4 pixels.
	if gl.texUploads[1].rowLen != 4 {
		t.Errorf("RGBA padded rowLen = %d, want 4", gl.texUploads[1].rowLen)
	}
	// Upload 2: Cube face +2.
	if gl.texUploads[2].target != gpuGLTextureCubeMapPosX+2 {
		t.Errorf("cube upload target = 0x%x, want 0x%x", gl.texUploads[2].target, gpuGLTextureCubeMapPosX+2)
	}
	// Upload 3: 2D array layer 1.
	if gl.texUploads[3].target != gpuGLTexture2DArray || gl.texUploads[3].z != 1 || gl.texUploads[3].d != 1 {
		t.Errorf("2D array upload = %+v", gl.texUploads[3])
	}
	// Upload 4: 3D volume texture starting at OriginZ=1 with depth 2.
	if gl.texUploads[4].target != gpuGLTexture3D || gl.texUploads[4].z != 1 || gl.texUploads[4].d != 2 {
		t.Errorf("3D upload = %+v, want target=GL_TEXTURE_3D z=1 d=2", gl.texUploads[4])
	}
}

func TestGLGPUCopyOpsErrorHandlingAndDestroyAllCleanup(t *testing.T) {
	ir := compileTestWGSL(t, testTexturedLitWGSL)
	gl := newMockGL()
	ctx := newGLGPUContext(gl, false, 1, driver.DefaultGPULimits(), driver.GPUFeatures{})

	srcData := make([]byte, 16)
	binary.LittleEndian.PutUint32(srcData[0:], math.Float32bits(3.5))

	frame := driver.GPUFrame{
		Ops: []driver.GPUResourceOp{
			{Kind: driver.GPUOpCreateBuffer, ID: 1, Buffer: &driver.GPUBufferDesc{Size: 16, Usage: driver.GPUBufferCopySrc, Data: srcData}},
			{Kind: driver.GPUOpCreateBuffer, ID: 2, Buffer: &driver.GPUBufferDesc{Size: 16, Usage: driver.GPUBufferCopyDst | driver.GPUBufferVertex}},
			{Kind: driver.GPUOpCreateTexture, ID: 3, Texture: &driver.GPUTextureDesc{Width: 2, Height: 2, Format: driver.GPUFormatRGBA8Unorm, Usage: driver.GPUTextureCopyDst | driver.GPUTextureCopySrc}},
			{Kind: driver.GPUOpCreateTexture, ID: 4, Texture: &driver.GPUTextureDesc{Width: 2, Height: 2, Format: driver.GPUFormatRGBA8Unorm, Usage: driver.GPUTextureCopyDst}},
			{Kind: driver.GPUOpCreateSampler, ID: 5, Sampler: &driver.GPUSamplerDesc{Compare: driver.GPUCompareLess}},
			{Kind: driver.GPUOpCreatePipeline, ID: 6, Pipeline: &driver.GPUPipelineDesc{Vertex: driver.GPUShaderStage{IR: ir}, Fragment: driver.GPUShaderStage{IR: ir}}},
		},
		Copies: []driver.GPUCopyOp{
			{Kind: driver.GPUCopyBufferToBuffer, SrcID: 1, DstID: 2, SrcOffset: 0, DstOffset: 0, Size: 16},
			{Kind: driver.GPUCopyBufferToTexture, SrcID: 1, DstID: 3, Width: 2, Height: 2, Layers: 1},
			{Kind: driver.GPUCopyTextureToTexture, SrcID: 3, DstID: 4, Width: 2, Height: 2, Layers: 1},
		},
	}

	_, errs := ctx.executeFrame(frame, 1, 16, 16)
	if len(errs) != 0 {
		t.Fatalf("unexpected errs: %+v", errs)
	}
	if gl.copyBufCalls != 1 || gl.blitCalls != 1 {
		t.Errorf("copyBufCalls=%d blitCalls=%d, want 1, 1", gl.copyBufCalls, gl.blitCalls)
	}
	if !bytes.Equal(gl.liveBuffers[ctx.buffers[2].glID], srcData) {
		t.Errorf("CopyBufferToBuffer data mismatch")
	}

	// Simulate shader compilation failure: must report GPUErrorShaderCompile and leak 0 shaders.
	gl.failShaderKind = gpuGLFragmentShader
	_, errs = ctx.executeFrame(driver.GPUFrame{
		Ops: []driver.GPUResourceOp{
			{Kind: driver.GPUOpCreatePipeline, ID: 7, Pipeline: &driver.GPUPipelineDesc{Vertex: driver.GPUShaderStage{IR: ir}, Fragment: driver.GPUShaderStage{IR: ir}}},
		},
	}, 1, 16, 16)
	if len(errs) != 1 || errs[0].code != driver.GPUErrorShaderCompile {
		t.Fatalf("shader compile fail errs = %+v, want GPUErrorShaderCompile", errs)
	}
	if len(gl.liveShaders) != 0 {
		t.Errorf("leaked shaders after compile failure: %d", len(gl.liveShaders))
	}

	// Simulate GtkGLArea unrealize: destroyAll MUST free every single GL object!
	ctx.destroyAll()
	if len(gl.liveBuffers) != 0 || len(gl.liveTextures) != 0 || len(gl.liveSamplers) != 0 ||
		len(gl.liveVAOs) != 0 || len(gl.livePrograms) != 0 || len(gl.liveFBOs) != 0 {
		t.Errorf("destroyAll leaked GL objects: bufs=%d texs=%d samps=%d vaos=%d progs=%d fbos=%d",
			len(gl.liveBuffers), len(gl.liveTextures), len(gl.liveSamplers),
			len(gl.liveVAOs), len(gl.livePrograms), len(gl.liveFBOs))
	}
}

func TestMergeGPULimitsAndPipelineSeparateModules(t *testing.T) {
	lim := mergeGPULimits(8192, 65536, 256, 16)
	if lim.MaxTextureDimension2D != 8192 || lim.MaxUniformBufferSize != 65536 || lim.MinUniformBufferAlignment != 256 {
		t.Errorf("mergeGPULimits = %+v", lim)
	}
	ir1 := compileTestWGSL(t, testTexturedLitWGSL)
	ir2 := compileTestWGSL(t, testTexturedLitWGSL)
	src, err := compilePipelineGLSL(&driver.GPUPipelineDesc{
		Vertex:   driver.GPUShaderStage{IR: ir1},
		Fragment: driver.GPUShaderStage{IR: ir2},
	}, glsl.GLSLVersionDefault)
	if err != nil {
		t.Fatalf("compilePipelineGLSL separate modules: %v", err)
	}
	if src.VertexSource == "" || src.FragmentSource == "" || len(src.UniformBlocks) != 1 || len(src.SamplerPairs) != 1 {
		t.Errorf("separate module compile result unexpected: ub=%+v sp=%+v", src.UniformBlocks, src.SamplerPairs)
	}
}

func TestGLGPUDestroyOpsDepthOnlyPassAndErrorPaths(t *testing.T) {
	ir := compileTestWGSL(t, testTexturedLitWGSL)
	gl := newMockGL()
	ctx := newGLGPUContext(gl, false, 1, driver.DefaultGPULimits(), driver.GPUFeatures{Depth32Float: true})

	// passIsOffscreen checks.
	if passIsOffscreen(driver.GPUPass{ColorAttachments: []driver.GPUColorAttachment{{LoadOp: driver.GPULoadClear}}}) {
		t.Error("swapchain pass misclassified as offscreen")
	}
	if !passIsOffscreen(driver.GPUPass{DepthStencil: &driver.GPUDepthStencilAttachment{Texture: 2}}) {
		t.Error("depth-only offscreen pass not detected as offscreen")
	}

	// Create every resource kind, run a depth-only offscreen pass, then destroy each resource individually.
	_, errs := ctx.executeFrame(driver.GPUFrame{
		Ops: []driver.GPUResourceOp{
			{Kind: driver.GPUOpCreateBuffer, ID: 1, Buffer: &driver.GPUBufferDesc{Size: 64, Usage: driver.GPUBufferVertex}},
			{Kind: driver.GPUOpCreateTexture, ID: 2, Texture: &driver.GPUTextureDesc{Width: 16, Height: 16, Format: driver.GPUFormatDepth32Float, Usage: driver.GPUTextureRenderAttachment}},
			{Kind: driver.GPUOpCreateSampler, ID: 3, Sampler: &driver.GPUSamplerDesc{Compare: driver.GPUCompareLessEqual}},
			{Kind: driver.GPUOpCreateBindGroupLayout, ID: 4, BindGroupLayout: &driver.GPUBindGroupLayoutDesc{Entries: []driver.GPUBindGroupLayoutEntry{{Binding: 0, Type: driver.GPUBindingSampler}}}},
			{Kind: driver.GPUOpCreateBindGroup, ID: 5, BindGroup: &driver.GPUBindGroupDesc{Layout: 4, Entries: []driver.GPUBindGroupEntry{{Binding: 0, Sampler: 3}}}},
			{Kind: driver.GPUOpCreatePipeline, ID: 6, Pipeline: &driver.GPUPipelineDesc{
				Vertex:       driver.GPUShaderStage{IR: ir, EntryPoint: "vs_main"},
				DepthStencil: &driver.GPUDepthStencilState{Format: driver.GPUFormatDepth32Float, DepthWrite: true, DepthCompare: driver.GPUCompareLess},
			}},
		},
		Passes: []driver.GPUPass{{
			DepthStencil: &driver.GPUDepthStencilAttachment{Texture: 2, DepthLoadOp: driver.GPULoadClear, ClearDepth: 1.0},
			Commands: []driver.GPUCommand{
				{Kind: driver.GPUCmdSetPipeline, ID: 6},
				{Kind: driver.GPUCmdDraw, U0: 3, U1: 0},
			},
		}},
	}, 5, 64, 64)
	if len(errs) != 0 {
		t.Fatalf("depth-only pass errs: %+v", errs)
	}
	if len(gl.drawBufs) != 1 || gl.drawBufs[0] != gpuGLNone {
		t.Errorf("depth-only pass drawBuffers = %v, want [GL_NONE]", gl.drawBufs)
	}

	// Individual destroy ops release GL objects without leaving anything behind.
	_, errs = ctx.executeFrame(driver.GPUFrame{
		Ops: []driver.GPUResourceOp{
			{Kind: driver.GPUOpDestroyBuffer, ID: 1},
			{Kind: driver.GPUOpDestroyTexture, ID: 2},
			{Kind: driver.GPUOpDestroySampler, ID: 3},
			{Kind: driver.GPUOpDestroyBindGroupLayout, ID: 4},
			{Kind: driver.GPUOpDestroyBindGroup, ID: 5},
			{Kind: driver.GPUOpDestroyPipeline, ID: 6},
		},
	}, 5, 64, 64)
	if len(errs) != 0 {
		t.Fatalf("destroy ops errs: %+v", errs)
	}
	if len(gl.liveBuffers) != 0 || len(gl.liveTextures) != 0 || len(gl.liveSamplers) != 0 || len(gl.liveVAOs) != 0 || len(gl.livePrograms) != 0 {
		t.Errorf("individual destroy ops leaked resources: bufs=%d texs=%d samps=%d vaos=%d progs=%d",
			len(gl.liveBuffers), len(gl.liveTextures), len(gl.liveSamplers), len(gl.liveVAOs), len(gl.livePrograms))
	}

	// Program link failure reports GPUErrorShaderCompile and leaks 0 programs/shaders.
	gl.failLink = true
	_, errs = ctx.executeFrame(driver.GPUFrame{
		Ops: []driver.GPUResourceOp{
			{Kind: driver.GPUOpCreatePipeline, ID: 7, Pipeline: &driver.GPUPipelineDesc{Vertex: driver.GPUShaderStage{IR: ir}, Fragment: driver.GPUShaderStage{IR: ir}}},
		},
	}, 5, 64, 64)
	gl.failLink = false
	if len(errs) != 1 || errs[0].code != driver.GPUErrorShaderCompile {
		t.Fatalf("link failure errs = %+v, want GPUErrorShaderCompile", errs)
	}
	if len(gl.livePrograms) != 0 || len(gl.liveShaders) != 0 {
		t.Errorf("leaked program/shader on link failure: progs=%d shaders=%d", len(gl.livePrograms), len(gl.liveShaders))
	}

	// Incomplete offscreen FBO reports GPUErrorFailed and restores defaultFBO.
	gl.fboStatus = 0x8CD6 // GL_FRAMEBUFFER_INCOMPLETE_ATTACHMENT
	_, errs = ctx.executeFrame(driver.GPUFrame{
		Ops: []driver.GPUResourceOp{
			{Kind: driver.GPUOpCreateTexture, ID: 8, Texture: &driver.GPUTextureDesc{Width: 8, Height: 8, Format: driver.GPUFormatRGBA8Unorm, Usage: driver.GPUTextureRenderAttachment}},
		},
		Passes: []driver.GPUPass{{
			ColorAttachments: []driver.GPUColorAttachment{{Texture: 8, LoadOp: driver.GPULoadClear}},
		}},
	}, 5, 64, 64)
	if len(errs) != 1 || errs[0].code != driver.GPUErrorFailed || gl.boundFBO != 5 {
		t.Fatalf("incomplete FBO errs=%+v boundFBO=%d, want GPUErrorFailed and boundFBO=5", errs, gl.boundFBO)
	}
	ctx.destroyAll()
}

func TestGLGPULitTexturedShaderGLSLCodegen(t *testing.T) {
	const litWGSL = `
struct Uniforms {
	mvp: mat4x4<f32>,
	lightDir: vec4<f32>,
}

@group(0) @binding(0) var<uniform> u: Uniforms;
@group(0) @binding(1) var tex: texture_2d<f32>;
@group(0) @binding(2) var samp: sampler;

struct VertexIn {
	@location(0) pos: vec3<f32>,
	@location(1) normal: vec3<f32>,
	@location(2) uv: vec2<f32>,
	@location(3) tint: vec4<f32>,
}

struct VertexOut {
	@builtin(position) pos: vec4<f32>,
	@location(0) normal: vec3<f32>,
	@location(1) uv: vec2<f32>,
	@location(2) tint: vec4<f32>,
}

@vertex
fn vs_main(in: VertexIn) -> VertexOut {
	var out: VertexOut;
	out.pos = u.mvp * vec4<f32>(in.pos, 1.0);
	out.normal = in.normal;
	out.uv = in.uv;
	out.tint = in.tint;
	return out;
}

@fragment
fn fs_main(in: VertexOut) -> @location(0) vec4<f32> {
	let ndotl = max(dot(normalize(in.normal), normalize(u.lightDir.xyz)), 0.25);
	let base = textureSample(tex, samp, in.uv) * in.tint;
	return vec4<f32>(base.rgb * ndotl, base.a);
}
`
	ir := compileTestWGSL(t, litWGSL)
	for _, ver := range []glsl.GLSLVersion{glsl.GLSLVersionDefault, glsl.GLSLVersionES300} {
		src, err := compilePipelineGLSL(&driver.GPUPipelineDesc{
			Vertex:   driver.GPUShaderStage{IR: ir, EntryPoint: "vs_main"},
			Fragment: driver.GPUShaderStage{IR: ir, EntryPoint: "fs_main"},
		}, ver)
		if err != nil {
			t.Fatalf("version %v compilePipelineGLSL: %v", ver, err)
		}
		if !strings.Contains(src.VertexSource, "gl_Position = vec4(gl_Position.x, nsgo_rows < 0 ? -gl_Position.y : gl_Position.y, gl_Position.z * 2.0 - gl_Position.w, gl_Position.w);") {
			t.Errorf("version %v vertex shader missing Z remap:\n%s", ver, src.VertexSource)
		}
		if !strings.Contains(src.FragmentSource, "texture(") || !strings.Contains(src.FragmentSource, "normalize(") {
			t.Errorf("version %v fragment shader missing expected texture/lighting ops:\n%s", ver, src.FragmentSource)
		}
	}
}

func TestGLGPUContextDrawIndirect(t *testing.T) {
	gl := newMockGL()
	ctx := newGLGPUContext(gl, false, 1, driver.DefaultGPULimits(), driver.GPUFeatures{})
	ir := compileTestWGSL(t, testTexturedLitWGSL)

	_, errs := ctx.executeFrame(driver.GPUFrame{
		Ops: []driver.GPUResourceOp{
			{Kind: driver.GPUOpCreateBuffer, ID: 1, Buffer: &driver.GPUBufferDesc{Size: 64, Usage: driver.GPUBufferVertex}},
			{Kind: driver.GPUOpCreateBuffer, ID: 2, Buffer: &driver.GPUBufferDesc{Size: 32, Usage: driver.GPUBufferIndex}},
			{Kind: driver.GPUOpCreateBuffer, ID: 3, Buffer: &driver.GPUBufferDesc{Size: 64, Usage: driver.GPUBufferIndirect}},
			{Kind: driver.GPUOpCreatePipeline, ID: 4, Pipeline: &driver.GPUPipelineDesc{
				Vertex:   driver.GPUShaderStage{IR: ir, EntryPoint: "vs_main"},
				Fragment: driver.GPUShaderStage{IR: ir, EntryPoint: "fs_main"},
				VertexBuffers: []driver.GPUVertexBufferLayout{{
					Stride: 12,
					Attributes: []driver.GPUVertexAttribute{
						{Location: 0, Offset: 0, Format: driver.GPUVertexFloat32x3},
					},
				}},
			}},
		},
		Passes: []driver.GPUPass{{
			Commands: []driver.GPUCommand{
				{Kind: driver.GPUCmdSetPipeline, ID: 4},
				{Kind: driver.GPUCmdSetVertexBuffer, Slot: 0, ID: 1},
				{Kind: driver.GPUCmdDrawIndirect, ID: 3, Offset: 16},
				{Kind: driver.GPUCmdSetIndexBuffer, ID: 2, IndexFormat: driver.GPUIndexUint32},
				{Kind: driver.GPUCmdDrawIndexedIndirect, ID: 3, Offset: 32},
			},
		}},
	}, 7, 64, 64)
	if len(errs) != 0 {
		t.Fatalf("indirect draw errs: %+v", errs)
	}
	if len(gl.drawCalls) != 2 {
		t.Fatalf("got %d draw calls, want 2", len(gl.drawCalls))
	}
	indGLID := ctx.buffers[3].glID
	if dc := gl.drawCalls[0]; dc.kind != "arraysIndirect" || dc.mode != gpuGLTriangles || dc.offset != 16 || dc.indirectBuf != indGLID {
		t.Errorf("draw 0 = %+v, want arraysIndirect offset=16 indirectBuf=%d", dc, indGLID)
	}
	if dc := gl.drawCalls[1]; dc.kind != "elementsIndirect" || dc.mode != gpuGLTriangles || dc.typ != gpuGLUnsignedInt || dc.offset != 32 || dc.indirectBuf != indGLID || dc.ibo != ctx.buffers[2].glID {
		t.Errorf("draw 1 = %+v, want elementsIndirect offset=32 indirectBuf=%d ibo=%d", dc, indGLID, ctx.buffers[2].glID)
	}
	if gl.boundBuffers[gpuGLDrawIndirectBuffer] != 0 {
		t.Errorf("GL_DRAW_INDIRECT_BUFFER left bound to %d, want 0", gl.boundBuffers[gpuGLDrawIndirectBuffer])
	}

	// Unsupported GL context (GL < 4.0 / ES < 3.1) reports GPUErrorUnsupported without calling indirect draw.
	ctx.hasDrawIndirect = false
	gl.drawCalls = nil
	_, errs = ctx.executeFrame(driver.GPUFrame{
		Passes: []driver.GPUPass{{
			Commands: []driver.GPUCommand{
				{Kind: driver.GPUCmdSetPipeline, ID: 4},
				{Kind: driver.GPUCmdDrawIndirect, ID: 3, Offset: 0},
			},
		}},
	}, 7, 64, 64)
	if len(errs) != 1 || errs[0].code != driver.GPUErrorUnsupported {
		t.Fatalf("unsupported indirect draw errs = %+v, want GPUErrorUnsupported", errs)
	}
	if len(gl.drawCalls) != 0 {
		t.Errorf("unsupported context issued %d draw calls, want 0", len(gl.drawCalls))
	}
}

func TestGLGPUCopyPassInterleavedOrder(t *testing.T) {
	gl := newMockGL()
	ctx := newGLGPUContext(gl, false, 1, driver.DefaultGPULimits(), driver.GPUFeatures{})

	frame := driver.GPUFrame{
		Ops: []driver.GPUResourceOp{
			{Kind: driver.GPUOpCreateBuffer, ID: 1, Buffer: &driver.GPUBufferDesc{Size: 16, Usage: driver.GPUBufferCopySrc, Data: make([]byte, 16)}},
			{Kind: driver.GPUOpCreateBuffer, ID: 2, Buffer: &driver.GPUBufferDesc{Size: 16, Usage: driver.GPUBufferCopyDst}},
			{Kind: driver.GPUOpCreateTexture, ID: 3, Texture: &driver.GPUTextureDesc{Width: 8, Height: 8, Format: driver.GPUFormatRGBA8Unorm, Usage: driver.GPUTextureRenderAttachment | driver.GPUTextureCopySrc}},
			{Kind: driver.GPUOpCreateTexture, ID: 4, Texture: &driver.GPUTextureDesc{Width: 8, Height: 8, Format: driver.GPUFormatRGBA8Unorm, Usage: driver.GPUTextureCopyDst | driver.GPUTextureSampled}},
			{Kind: driver.GPUOpCreateTexture, ID: 5, Texture: &driver.GPUTextureDesc{Width: 8, Height: 8, Format: driver.GPUFormatRGBA8Unorm, Usage: driver.GPUTextureRenderAttachment | driver.GPUTextureCopySrc}},
			{Kind: driver.GPUOpCreateTexture, ID: 6, Texture: &driver.GPUTextureDesc{Width: 8, Height: 8, Format: driver.GPUFormatRGBA8Unorm, Usage: driver.GPUTextureCopyDst}},
		},
		Copies: []driver.GPUCopyOp{
			{Kind: driver.GPUCopyBufferToBuffer, PassIndex: 0, SrcID: 1, DstID: 2, Size: 16},
			{Kind: driver.GPUCopyTextureToTexture, PassIndex: 1, SrcID: 3, DstID: 4, Width: 8, Height: 8, Layers: 1},
			{Kind: driver.GPUCopyTextureToTexture, PassIndex: 2, SrcID: 5, DstID: 6, Width: 8, Height: 8, Layers: 1},
		},
		Passes: []driver.GPUPass{
			{
				ColorAttachments: []driver.GPUColorAttachment{{Texture: 3, LoadOp: driver.GPULoadClear, StoreOp: driver.GPUStoreStore, ClearColor: driver.RGB(0xff0000)}},
				Commands:         []driver.GPUCommand{{Kind: driver.GPUCmdSetScissor, I0: 0, I1: 0, I2: 2, I3: 2}},
			},
			{
				ColorAttachments: []driver.GPUColorAttachment{{Texture: 5, LoadOp: driver.GPULoadClear, StoreOp: driver.GPUStoreStore, ClearColor: driver.RGB(0x00ff00)}},
			},
		},
	}

	_, errs := ctx.executeFrame(frame, 1, 8, 8)
	if len(errs) != 0 {
		t.Fatalf("unexpected errs: %+v", errs)
	}
	wantLog := []string{"copyBuf", "clear", "blit", "clear", "blit"}
	if !slices.Equal(gl.execLog, wantLog) {
		t.Fatalf("execLog = %v, want %v", gl.execLog, wantLog)
	}
	for i, sc := range gl.blitScissorEnabled {
		if sc {
			t.Errorf("blit %d ran with GL_SCISSOR_TEST enabled", i)
		}
	}
}

type mockTimerGL struct {
	*mockGL
	supported  bool
	hasDisj    bool
	disjoint   bool
	available  bool
	nextNS     uint64
	stepNS     uint64
	liveQuery  map[uint32]uint64
	activeQ    uint32
	beginCount int
	endCount   int
}

func newMockTimerGL(supported, hasDisjoint bool) *mockTimerGL {
	return &mockTimerGL{
		mockGL:    newMockGL(),
		supported: supported,
		hasDisj:   hasDisjoint,
		stepNS:    500_000,
		liveQuery: map[uint32]uint64{},
	}
}

func (m *mockTimerGL) GetIntegerv(pname uint32) int32 {
	if pname == gpuGLGPUDisjoint {
		if m.disjoint {
			m.disjoint = false
			return 1
		}
		return 0
	}
	return m.mockGL.GetIntegerv(pname)
}

func (m *mockTimerGL) SupportsTimerQueries() (bool, bool) { return m.supported, m.hasDisj }

func (m *mockTimerGL) GenQuery() uint32 {
	id := m.alloc()
	m.nextNS += m.stepNS
	m.liveQuery[id] = m.nextNS
	return id
}

func (m *mockTimerGL) DeleteQuery(id uint32) { delete(m.liveQuery, id) }

func (m *mockTimerGL) BeginQuery(target, id uint32) {
	if target == gpuGLTimeElapsed {
		m.activeQ = id
		m.beginCount++
	}
}

func (m *mockTimerGL) EndQuery(target uint32) {
	if target == gpuGLTimeElapsed {
		m.activeQ = 0
		m.endCount++
	}
}

func (m *mockTimerGL) QueryResultAvailable(uint32) bool { return m.available }
func (m *mockTimerGL) QueryResultUI64(id uint32) uint64 { return m.liveQuery[id] }

func TestGLGPUTimestampQueries(t *testing.T) {
	// Unsupported GL driver leaves TimestampQueries false.
	unGL := newMockTimerGL(false, false)
	unCtx := newGLGPUContext(unGL, false, 1, driver.DefaultGPULimits(), driver.GPUFeatures{})
	if unCtx.features.TimestampQueries {
		t.Fatal("expected TimestampQueries=false when timer queries unsupported")
	}

	// Supported GL driver with EXT_disjoint_timer_query.
	gl := newMockTimerGL(true, true)
	ctx := newGLGPUContext(gl, true, 1, driver.DefaultGPULimits(), driver.GPUFeatures{})
	if !ctx.features.TimestampQueries {
		t.Fatal("expected TimestampQueries=true when timer queries supported")
	}

	// Frame 1: two timed passes around one untimed pass; results not available yet.
	_, errs := ctx.executeFrame(driver.GPUFrame{
		Passes: []driver.GPUPass{
			{TimingLabel: "light", ColorAttachments: []driver.GPUColorAttachment{{LoadOp: driver.GPULoadClear, StoreOp: driver.GPUStoreStore}}},
			{ColorAttachments: []driver.GPUColorAttachment{{LoadOp: driver.GPULoadLoad, StoreOp: driver.GPUStoreStore}}},
			{TimingLabel: "heavy", TimestampQueryID: 12, ColorAttachments: []driver.GPUColorAttachment{{LoadOp: driver.GPULoadClear, StoreOp: driver.GPUStoreStore}}},
		},
	}, 1, 16, 16)
	if len(errs) != 0 {
		t.Fatalf("unexpected errs: %+v", errs)
	}
	if gl.beginCount != 2 || gl.endCount != 2 || len(gl.liveQuery) != 2 {
		t.Fatalf("queries begin=%d end=%d live=%d, want 2/2/2", gl.beginCount, gl.endCount, len(gl.liveQuery))
	}
	if batches := ctx.drainTimings(false); len(batches) != 0 {
		t.Fatalf("expected 0 batches before available, got %+v", batches)
	}

	// Make results available and drain without blocking.
	gl.available = true
	batches := ctx.drainTimings(false)
	if len(batches) != 1 || len(batches[0]) != 2 {
		t.Fatalf("drainTimings = %+v, want 1 batch of 2 passes", batches)
	}
	if batches[0][0].Label != "light" || batches[0][0].PassIndex != 0 || batches[0][0].Duration != 500*time.Microsecond {
		t.Errorf("batch[0] = %+v, want light@0 500us", batches[0][0])
	}
	if batches[0][1].Label != "heavy" || batches[0][1].PassIndex != 2 || batches[0][1].QueryID != 12 || batches[0][1].Duration != time.Millisecond {
		t.Errorf("batch[1] = %+v, want heavy@2 q=12 1ms", batches[0][1])
	}
	if len(gl.liveQuery) != 0 {
		t.Fatalf("leaked %d GL queries after drain", len(gl.liveQuery))
	}

	// Disjoint frame discards timings and deletes queries.
	gl.available = false
	ctx.executeFrame(driver.GPUFrame{
		Passes: []driver.GPUPass{{TimingLabel: "disjoint-pass", ColorAttachments: []driver.GPUColorAttachment{{LoadOp: driver.GPULoadClear, StoreOp: driver.GPUStoreStore}}}},
	}, 1, 16, 16)
	gl.disjoint = true
	gl.available = true
	if batches := ctx.drainTimings(false); len(batches) != 0 {
		t.Fatalf("disjoint frame returned timings %+v, want empty", batches)
	}
	if len(gl.liveQuery) != 0 {
		t.Fatalf("disjoint frame leaked %d GL queries", len(gl.liveQuery))
	}

	// destroyAll deletes pending uncollected GL queries.
	gl.available = false
	ctx.executeFrame(driver.GPUFrame{
		Passes: []driver.GPUPass{{TimingLabel: "pending", ColorAttachments: []driver.GPUColorAttachment{{LoadOp: driver.GPULoadClear, StoreOp: driver.GPUStoreStore}}}},
	}, 1, 16, 16)
	if len(gl.liveQuery) != 1 {
		t.Fatalf("expected 1 live query before destroyAll, got %d", len(gl.liveQuery))
	}
	ctx.destroyAll()
	if len(gl.liveQuery) != 0 {
		t.Fatalf("destroyAll leaked %d GL queries", len(gl.liveQuery))
	}
}

func TestGLGPUCompressedTextureFormatsAndUpload(t *testing.T) {
	gl := newMockGL()
	ctx := newGLGPUContext(gl, true, 1, driver.DefaultGPULimits(), driver.GPUFeatures{
		TextureCompressionBC:   true,
		TextureCompressionETC2: true,
		TextureCompressionASTC: true,
	})
	for _, tc := range []struct {
		fm   driver.GPUTextureFormat
		want uint32
	}{
		{driver.GPUFormatBC1RGBAUnorm, gpuGLCompressedDXT1},
		{driver.GPUFormatBC1RGBAUnormSRGB, gpuGLCompressedSDXT1},
		{driver.GPUFormatBC3RGBAUnorm, gpuGLCompressedDXT5},
		{driver.GPUFormatBC3RGBAUnormSRGB, gpuGLCompressedSDXT5},
		{driver.GPUFormatBC7RGBAUnorm, gpuGLCompressedBPTC},
		{driver.GPUFormatBC7RGBAUnormSRGB, gpuGLCompressedSBPTC},
		{driver.GPUFormatBC6HRGBUfloat, gpuGLCompressedBPTCUF},
		{driver.GPUFormatBC6HRGBFloat, gpuGLCompressedBPTCSF},
		{driver.GPUFormatBC4RUnorm, gpuGLCompressedRGTC1},
		{driver.GPUFormatBC5RGUnorm, gpuGLCompressedRGTC2},
		{driver.GPUFormatEACR11Unorm, gpuGLCompressedR11EAC},
		{driver.GPUFormatEACRG11Unorm, gpuGLCompressedRG11EAC},
		{driver.GPUFormatETC2RGB8Unorm, gpuGLCompressedETC2RGB},
		{driver.GPUFormatETC2RGB8UnormSRGB, gpuGLCompressedSETC2R},
		{driver.GPUFormatETC2RGBA8Unorm, gpuGLCompressedETC2A},
		{driver.GPUFormatETC2RGBA8UnormSRGB, gpuGLCompressedSETC2A},
		{driver.GPUFormatASTC4x4Unorm, gpuGLCompressedASTC4},
		{driver.GPUFormatASTC4x4UnormSRGB, gpuGLCompressedSASTC4},
	} {
		internalFmt, _, _, _, ok := glTextureFormatInfo(tc.fm)
		if !ok || uint32(internalFmt) != tc.want {
			t.Errorf("glTextureFormatInfo(%s) = (0x%x, %v), want (0x%x, true)", tc.fm, internalFmt, ok, tc.want)
		}
	}

	blocks := make([]byte, 32) // 8x4 ETC2 RGBA8 sRGB = 2 blocks * 16 bytes
	frame := driver.GPUFrame{
		Ops: []driver.GPUResourceOp{
			{Kind: driver.GPUOpCreateTexture, ID: 1, Texture: &driver.GPUTextureDesc{
				Width: 8, Height: 4, Format: driver.GPUFormatETC2RGBA8UnormSRGB, Usage: driver.GPUTextureSampled | driver.GPUTextureCopyDst,
			}},
			{Kind: driver.GPUOpWriteTexture, ID: 1, TextureDst: driver.GPUTextureCopy{Texture: 1}, Data: blocks},
		},
	}
	_, errs := ctx.executeFrame(frame, 1, 16, 16)
	if len(errs) != 0 {
		t.Fatalf("compressed upload errs: %+v", errs)
	}
	if len(gl.texUploads) != 1 || len(gl.texUploads[0].data) != 32 {
		t.Fatalf("expected 1 compressed texUpload of 32 bytes, got %+v", gl.texUploads)
	}
}

// A rendered float or packed texture reads back in the software GPU's layout: RGBA16Float as little-endian half floats, RGB10A2Unorm packed, both top row first (#3606).
func TestGLGPUReadbackFloatAndPackedFormats(t *testing.T) {
	for _, es := range []bool{false, true} {
		gl := newMockGL()
		ctx := newGLGPUContext(gl, es, 1, driver.DefaultGPULimits(), driver.GPUFeatures{})
		rendered := func(id driver.GPUID, format driver.GPUTextureFormat) []driver.GPUResourceOp {
			return []driver.GPUResourceOp{{Kind: driver.GPUOpCreateTexture, ID: id, Texture: &driver.GPUTextureDesc{Width: 1, Height: 2, Format: format, Usage: driver.GPUTextureRenderAttachment | driver.GPUTextureCopySrc}}}
		}
		pass := func(id driver.GPUID) driver.GPUPass {
			return driver.GPUPass{ColorAttachments: []driver.GPUColorAttachment{{Texture: id, LoadOp: driver.GPULoadClear}}}
		}

		// glReadPixels returns a texture's rows as it holds them: the top pixel (-2, 0.25, 0, 0.5), the bottom (0.5, 1, 2.5, 1).
		gl.readPixelsSource = packFloats(-2, 0.25, 0, 0.5, 0.5, 1, 2.5, 1)
		frame := driver.GPUFrame{Generation: 1, Ops: append(rendered(1, driver.GPUFormatRGBA16Float),
			driver.GPUResourceOp{Kind: driver.GPUOpReadTexture, ID: 1, ReadbackID: 1}), Passes: []driver.GPUPass{pass(1)}}
		rbs, errs := ctx.executeFrame(frame, 0, 1, 2)
		if len(errs) != 0 || len(rbs) != 1 {
			t.Fatalf("es=%v RGBA16Float: readbacks %+v, errs %+v", es, rbs, errs)
		}
		want := []byte{0x00, 0xc0, 0x00, 0x34, 0x00, 0x00, 0x00, 0x38, 0x00, 0x38, 0x00, 0x3c, 0x00, 0x41, 0x00, 0x3c}
		if !bytes.Equal(rbs[0].pixels, want) {
			t.Errorf("es=%v RGBA16Float readback = % x, want % x", es, rbs[0].pixels, want)
		}
		if got := gl.readPixelsTypes[len(gl.readPixelsTypes)-1]; got != [2]uint32{gpuGLRGBA, gpuGLFloat} {
			t.Errorf("es=%v RGBA16Float read as %#x, want RGBA FLOAT", es, got)
		}

		// RGB10A2Unorm reads packed, as GL_UNSIGNED_INT_2_10_10_10_REV stores it.
		gl.readPixelsSource = []byte{1, 2, 3, 4, 5, 6, 7, 8}
		frame = driver.GPUFrame{Generation: 1, Ops: append(rendered(2, driver.GPUFormatRGB10A2Unorm),
			driver.GPUResourceOp{Kind: driver.GPUOpReadTexture, ID: 2, ReadbackID: 2}), Passes: []driver.GPUPass{pass(2)}}
		rbs, errs = ctx.executeFrame(frame, 0, 1, 2)
		if len(errs) != 0 || len(rbs) != 1 {
			t.Fatalf("es=%v RGB10A2Unorm: readbacks %+v, errs %+v", es, rbs, errs)
		}
		if want := []byte{1, 2, 3, 4, 5, 6, 7, 8}; !bytes.Equal(rbs[0].pixels, want) {
			t.Errorf("es=%v RGB10A2Unorm readback = %v, want %v", es, rbs[0].pixels, want)
		}
		if got := gl.readPixelsTypes[len(gl.readPixelsTypes)-1]; got != [2]uint32{gpuGLRGBA, gpuGLUnsignedInt2101010R} {
			t.Errorf("es=%v RGB10A2Unorm read as %#x, want RGBA UNSIGNED_INT_2_10_10_10_REV", es, got)
		}
	}
}

// packFloats is vals as little-endian float32s.
func packFloats(vals ...float32) []byte {
	out := make([]byte, 0, len(vals)*4)
	for _, v := range vals {
		out = binary.LittleEndian.AppendUint32(out, math.Float32bits(v))
	}
	return out
}

func TestCompilePipelineGLSLCachedArtifactsFastPath(t *testing.T) {
	const singleWGSL = `
struct UBO { mvp: mat4x4<f32> };
@group(0) @binding(0) var<uniform> ubo: UBO;
@group(0) @binding(1) var tex: texture_2d<f32>;
@group(0) @binding(2) var samp: sampler;

struct VSOut { @builtin(position) pos: vec4<f32>, @location(0) uv: vec2<f32> };
@vertex
fn vs_main(@location(0) p: vec3<f32>, @location(1) uv: vec2<f32>) -> VSOut {
	var out: VSOut;
	out.pos = ubo.mvp * vec4<f32>(p, 1.0);
	out.uv = uv;
	return out;
}
@fragment
fn fs_main(in: VSOut) -> @location(0) vec4<f32> {
	return textureSample(tex, samp, in.uv);
}
`
	prog, err := wgsl.CompilePipeline(singleWGSL)
	if err != nil {
		t.Fatalf("wgsl.CompilePipeline: %v", err)
	}

	var compileCalls int
	orig := glslCompilePipeline
	glslCompilePipeline = func(p *shaderir.Program, ver glsl.GLSLVersion) (glsl.PipelineSource, error) {
		compileCalls++
		return orig(p, ver)
	}
	t.Cleanup(func() { glslCompilePipeline = orig })

	toUBs := func(in []glsl.UniformBlockSlot) []driver.GPUPipelineUniformBlock {
		out := make([]driver.GPUPipelineUniformBlock, len(in))
		for i, u := range in {
			out[i] = driver.GPUPipelineUniformBlock{Group: u.Group, Binding: u.Binding, BlockName: u.BlockName, Slot: u.Slot}
		}
		return out
	}
	toSPs := func(in []glsl.SamplerPair) []driver.GPUPipelineSamplerPair {
		out := make([]driver.GPUPipelineSamplerPair, len(in))
		for i, sp := range in {
			out[i] = driver.GPUPipelineSamplerPair{
				Name: sp.Name, Unit: sp.Unit,
				TextureGroup: sp.TextureGroup, TextureBinding: sp.TextureBinding,
				SamplerGroup: sp.SamplerGroup, SamplerBinding: sp.SamplerBinding,
				HasSampler: sp.HasSampler, TextureType: int(sp.TextureType), Comparison: sp.Comparison,
			}
		}
		return out
	}

	for _, ver := range []glsl.GLSLVersion{glsl.GLSLVersionDefault, glsl.GLSLVersionES300} {
		compileCalls = 0
		cold, err := compilePipelineGLSL(&driver.GPUPipelineDesc{
			Vertex:   driver.GPUShaderStage{IR: prog.IR, EntryPoint: "vs_main"},
			Fragment: driver.GPUShaderStage{IR: prog.IR, EntryPoint: "fs_main"},
		}, ver)
		if err != nil {
			t.Fatalf("cold ver=%v: %v", ver, err)
		}
		if compileCalls != 1 {
			t.Fatalf("cold ver=%v compileCalls = %d, want 1", ver, compileCalls)
		}

		art := &driver.GPUPipelineArtifacts{}
		if ver == glsl.GLSLVersionES300 {
			art.GLESVertexSource = cold.VertexSource
			art.GLESFragmentSource = cold.FragmentSource
			art.GLESUniformBlocks = toUBs(cold.UniformBlocks)
			art.GLESSamplerPairs = toSPs(cold.SamplerPairs)
		} else {
			art.GLSLVertexSource = cold.VertexSource
			art.GLSLFragmentSource = cold.FragmentSource
			art.GLSLUniformBlocks = toUBs(cold.UniformBlocks)
			art.GLSLSamplerPairs = toSPs(cold.SamplerPairs)
		}

		compileCalls = 0
		warm, err := compilePipelineGLSL(&driver.GPUPipelineDesc{
			Vertex:          driver.GPUShaderStage{IR: prog.IR, EntryPoint: "vs_main"},
			Fragment:        driver.GPUShaderStage{IR: prog.IR, EntryPoint: "fs_main"},
			CachedArtifacts: art,
		}, ver)
		if err != nil {
			t.Fatalf("warm ver=%v: %v", ver, err)
		}
		if compileCalls != 0 {
			t.Fatalf("warm ver=%v compileCalls = %d, want 0", ver, compileCalls)
		}
		if warm.VertexSource != cold.VertexSource || warm.FragmentSource != cold.FragmentSource ||
			!slices.Equal(warm.UniformBlocks, cold.UniformBlocks) || !slices.Equal(warm.SamplerPairs, cold.SamplerPairs) {
			t.Fatalf("warm ver=%v mismatch:\n got  %+v\n want %+v", ver, warm, cold)
		}
	}
}

type mockProgramBinaryGL struct {
	*mockGL
	supported     bool
	rejectBinary  bool
	hints         int
	loadedCalls   int
	savedCalls    int
	storedFormat  uint32
	storedPayload []byte
	loadedProgs   map[uint32]bool
}

func (m *mockProgramBinaryGL) SupportsProgramBinary() bool { return m.supported }
func (m *mockProgramBinaryGL) ProgramBinaryHint(uint32)    { m.hints++ }
func (m *mockProgramBinaryGL) ProgramBinary(prog uint32, binaryFormat uint32, data []byte) {
	m.loadedCalls++
	if m.loadedProgs == nil {
		m.loadedProgs = map[uint32]bool{}
	}
	m.loadedProgs[prog] = !m.rejectBinary && binaryFormat == m.storedFormat && bytes.Equal(data, m.storedPayload)
}
func (m *mockProgramBinaryGL) GetProgramiv(prog, pname uint32) int32 {
	if pname == gpuGLLinkStatus {
		if ok, wasBinary := m.loadedProgs[prog]; wasBinary {
			if ok {
				return 1
			}
			return 0
		}
	}
	return m.mockGL.GetProgramiv(prog, pname)
}
func (m *mockProgramBinaryGL) GetProgramBinary(uint32) (uint32, []byte, bool) {
	m.savedCalls++
	return m.storedFormat, slices.Clone(m.storedPayload), true
}

type testGLBlobCache struct {
	blobs map[string][]byte
}

func (c *testGLBlobCache) GetBackendBlob(key, backend string) ([]byte, bool) {
	b, ok := c.blobs[key+"."+backend]
	if !ok {
		return nil, false
	}
	return slices.Clone(b), true
}

func (c *testGLBlobCache) PutBackendBlob(key, backend string, data []byte) error {
	if c.blobs == nil {
		c.blobs = map[string][]byte{}
	}
	c.blobs[key+"."+backend] = slices.Clone(data)
	return nil
}

func TestGLProgramBinaryBlobCache(t *testing.T) {
	const simpleWGSL = `
struct VSOut { @builtin(position) pos: vec4<f32> };
@vertex
fn vs_main(@location(0) p: vec3<f32>) -> VSOut {
	var out: VSOut;
	out.pos = vec4<f32>(p, 1.0);
	return out;
}
@fragment
fn fs_main(in: VSOut) -> @location(0) vec4<f32> {
	return vec4<f32>(1.0, 0.0, 0.0, 1.0);
}
`
	prog, err := wgsl.CompilePipeline(simpleWGSL)
	if err != nil {
		t.Fatalf("wgsl.CompilePipeline: %v", err)
	}
	blobs := &testGLBlobCache{}
	gl := &mockProgramBinaryGL{
		mockGL:        newMockGL(),
		supported:     true,
		storedFormat:  0x1234,
		storedPayload: []byte("GL_BIN_PAYLOAD"),
	}
	ctx := newGLGPUContext(gl, false, 1, driver.DefaultGPULimits(), driver.GPUFeatures{})

	desc := &driver.GPUPipelineDesc{
		Vertex:    driver.GPUShaderStage{IR: prog.IR, EntryPoint: "vs_main"},
		Fragment:  driver.GPUShaderStage{IR: prog.IR, EntryPoint: "fs_main"},
		CacheKey:  "pipe-key-1",
		BlobCache: blobs,
	}

	// Cold create compiles from source, sets retrievable hint, and saves program binary blob.
	if gErr := ctx.createPipeline(1, desc); gErr != nil {
		t.Fatalf("cold createPipeline: %+v", gErr)
	}
	if len(gl.shaderSources) != 2 || gl.hints != 1 || gl.savedCalls != 1 || gl.loadedCalls != 0 {
		t.Fatalf("cold stats: shaders=%d hints=%d saved=%d loaded=%d", len(gl.shaderSources), gl.hints, gl.savedCalls, gl.loadedCalls)
	}

	// Warm create loads program binary directly with zero shader source compilations.
	gl.shaderSources = nil
	if gErr := ctx.createPipeline(2, desc); gErr != nil {
		t.Fatalf("warm createPipeline: %+v", gErr)
	}
	if len(gl.shaderSources) != 0 || gl.loadedCalls != 1 {
		t.Fatalf("warm stats: shaders=%d loaded=%d, want shaders=0 loaded=1", len(gl.shaderSources), gl.loadedCalls)
	}

	// Rejected/stale program binary falls back cleanly to source compilation and refreshes the blob.
	gl.rejectBinary = true
	if gErr := ctx.createPipeline(3, desc); gErr != nil {
		t.Fatalf("fallback createPipeline: %+v", gErr)
	}
	if len(gl.shaderSources) != 2 || gl.loadedCalls != 2 || gl.savedCalls != 2 {
		t.Fatalf("fallback stats: shaders=%d loaded=%d saved=%d", len(gl.shaderSources), gl.loadedCalls, gl.savedCalls)
	}
}

func TestGLSupportsMSAA4xQuery(t *testing.T) {
	gl := newMockGL()
	gl.maxSamples = 4
	if !glSupportsMSAA4x(gl) {
		t.Fatal("glSupportsMSAA4x = false for GL_MAX_SAMPLES=4, want true")
	}
	gl.maxSamples = 8
	if !glSupportsMSAA4x(gl) {
		t.Fatal("glSupportsMSAA4x = false for GL_MAX_SAMPLES=8, want true")
	}
	gl.maxSamples = 2
	if glSupportsMSAA4x(gl) {
		t.Fatal("glSupportsMSAA4x = true for GL_MAX_SAMPLES=2, want false")
	}
	gl.maxSamples = 0
	if glSupportsMSAA4x(gl) {
		t.Fatal("glSupportsMSAA4x = true for GL_MAX_SAMPLES=0, want false")
	}
	if glSupportsMSAA4x(nil) {
		t.Fatal("glSupportsMSAA4x(nil) = true, want false")
	}
}

// TestGLGPUStopsDrawingOutOfMemory checks that a frame whose allocation fails draws nothing, as NVIDIA's driver crashes drawing after one, and that neither does any later frame (#5489).
func TestGLGPUStopsDrawingOutOfMemory(t *testing.T) {
	ir := compileTestWGSL(t, testTexturedLitWGSL)
	pipeline := driver.GPUResourceOp{Kind: driver.GPUOpCreatePipeline, ID: 1, Pipeline: &driver.GPUPipelineDesc{
		Vertex: driver.GPUShaderStage{IR: ir}, Fragment: driver.GPUShaderStage{IR: ir},
		Targets: []driver.GPUColorTargetState{{Format: driver.GPUFormatRGBA8Unorm}},
	}}
	pass := driver.GPUPass{
		ColorAttachments: []driver.GPUColorAttachment{{LoadOp: driver.GPULoadClear}},
		Commands:         []driver.GPUCommand{{Kind: driver.GPUCmdSetPipeline, ID: 1}, {Kind: driver.GPUCmdDraw, U0: 3}},
	}
	read := driver.GPUResourceOp{Kind: driver.GPUOpReadTexture, ReadbackSurface: true, ReadbackID: 7}
	for name, op := range map[string]driver.GPUResourceOp{
		"buffer":               {Kind: driver.GPUOpCreateBuffer, ID: 2, Buffer: &driver.GPUBufferDesc{Size: 64, Usage: driver.GPUBufferUniform}},
		"texture":              {Kind: driver.GPUOpCreateTexture, ID: 2, Texture: &driver.GPUTextureDesc{Width: 8, Height: 8, Format: driver.GPUFormatRGBA8Unorm, Usage: driver.GPUTextureSampled}},
		"multisampled texture": {Kind: driver.GPUOpCreateTexture, ID: 2, Texture: &driver.GPUTextureDesc{Width: 8, Height: 8, SampleCount: 4, Format: driver.GPUFormatRGBA8Unorm, Usage: driver.GPUTextureRenderAttachment}},
	} {
		t.Run(name, func(t *testing.T) {
			gl := newMockGL()
			ctx := newGLGPUContext(gl, false, 1, driver.DefaultGPULimits(), driver.GPUFeatures{MSAA4x: true})
			if _, errs := ctx.executeFrame(driver.GPUFrame{Generation: 1, Ops: []driver.GPUResourceOp{pipeline}, Passes: []driver.GPUPass{pass}}, 9, 8, 8); len(errs) != 0 || len(gl.drawCalls) != 1 {
				t.Fatalf("with memory: %d draws, errors %+v", len(gl.drawCalls), errs)
			}
			gl.noMemory = true
			frame := driver.GPUFrame{Generation: 1, Ops: []driver.GPUResourceOp{op, read}, Passes: []driver.GPUPass{pass}}
			readbacks, errs := ctx.executeFrame(frame, 9, 8, 8)
			if len(errs) != 1 || errs[0].code != driver.GPUErrorOutOfMemory {
				t.Errorf("errors = %+v, want one GPUErrorOutOfMemory", errs)
			}
			if len(readbacks) != 1 || readbacks[0].id != 7 || readbacks[0].errMsg == "" {
				t.Errorf("readbacks = %+v, want 7 failed", readbacks)
			}
			gl.noMemory = false
			readbacks, errs = ctx.executeFrame(driver.GPUFrame{Generation: 1, Ops: []driver.GPUResourceOp{read}, Passes: []driver.GPUPass{pass}}, 9, 8, 8)
			if len(errs) != 0 || len(readbacks) != 1 || readbacks[0].errMsg == "" {
				t.Errorf("next frame: readbacks %+v, errors %+v, want 7 failed and the error said once", readbacks, errs)
			}
			if len(gl.drawCalls) != 1 || !ctx.RanOutOfMemory() {
				t.Errorf("%d draws, RanOutOfMemory %v, want nothing drawn since memory ran out", len(gl.drawCalls), ctx.RanOutOfMemory())
			}
			ctx.destroyAll()
		})
	}
}

func TestGLSwapchainMSAA4xRunsOutOfMemory(t *testing.T) {
	gl := newMockGL()
	gl.noMemory = true
	ctx := newGLGPUContext(gl, true, 1, driver.DefaultGPULimits(), driver.GPUFeatures{MSAA4x: true})
	if ctx.HasMemory() {
		t.Error("HasMemory is true where no buffer can be made")
	}
	var msaa glSwapchainMSAA
	if fbo := msaa.ensure(ctx, 64, 48, 4, driver.GPUFormatRGBA8Unorm, driver.GPUFormatDepth24Plus); fbo != 0 || !ctx.RanOutOfMemory() {
		t.Errorf("framebuffer %d, RanOutOfMemory %v, want none", fbo, ctx.RanOutOfMemory())
	}
	if len(gl.liveRenderbuffers) != 0 || len(gl.liveFBOs) != 0 {
		t.Errorf("%d renderbuffers and %d framebuffers leaked", len(gl.liveRenderbuffers), len(gl.liveFBOs))
	}
}

func TestGLSwapchainMSAA4xResolveAndReadback(t *testing.T) {
	gl := newMockGL()
	ctx := newGLGPUContext(gl, true, 1, driver.DefaultGPULimits(), driver.GPUFeatures{
		MSAA4x:       true,
		Depth32Float: true,
	})
	var msaa glSwapchainMSAA
	fbo := msaa.ensure(ctx, 64, 48, 4, driver.GPUFormatRGBA8Unorm, driver.GPUFormatDepth24Plus)
	if fbo == 0 {
		t.Fatal("msaa.ensure returned 0")
	}
	colorRB, ok := gl.liveRenderbuffers[msaa.colorRB]
	if !ok || colorRB.samples != 4 || colorRB.internalFormat != gpuGLRGBA8 || colorRB.width != 64 || colorRB.height != 48 {
		t.Fatalf("colorRB = %+v (ok=%v), want 4x RGBA8 64x48", colorRB, ok)
	}
	depthRB, ok := gl.liveRenderbuffers[msaa.depthRB]
	if !ok || depthRB.samples != 4 || depthRB.internalFormat != gpuGLDepthComponent24 || depthRB.width != 64 || depthRB.height != 48 {
		t.Fatalf("depthRB = %+v (ok=%v), want 4x DEPTH24 64x48", depthRB, ok)
	}
	// Calling ensure with unchanged dimensions reuses the FBO without reallocating.
	if again := msaa.ensure(ctx, 64, 48, 4, driver.GPUFormatRGBA8Unorm, driver.GPUFormatDepth24Plus); again != fbo {
		t.Fatalf("ensure reused FBO = %d, want %d", again, fbo)
	}

	// Execute a swapchain pass with a scissor enabled and a ReadSurface op:
	// the pass must render into msaa.fbo, resolve to defaultFBO (99) with
	// scissor disabled, and ReadPixels must read from single-sampled defaultFBO (99).
	const defaultFBO = 99
	gl.readPixelsSource = make([]byte, 4*4*4)
	rbs, errs := ctx.executeFrameResolved(driver.GPUFrame{
		Ops: []driver.GPUResourceOp{{
			Kind:            driver.GPUOpReadTexture,
			ReadbackID:      7,
			ReadbackSurface: true,
			ReadbackRegion:  driver.GPUTextureRegion{Width: 4, Height: 4},
		}},
		Passes: []driver.GPUPass{{
			ColorAttachments: []driver.GPUColorAttachment{{
				LoadOp:     driver.GPULoadClear,
				StoreOp:    driver.GPUStoreStore,
				ClearColor: driver.RGB(0x112233),
			}},
			DepthStencil: &driver.GPUDepthStencilAttachment{
				DepthLoadOp:  driver.GPULoadClear,
				DepthStoreOp: driver.GPUStoreDiscard,
				ClearDepth:   1.0,
			},
			Commands: []driver.GPUCommand{{
				Kind: driver.GPUCmdSetScissor, I0: 2, I1: 2, I2: 10, I3: 10,
			}},
		}},
	}, &msaa, defaultFBO, 64, 48)
	if len(errs) != 0 {
		t.Fatalf("unexpected errors: %+v", errs)
	}
	checkSwapchainResolve(t, gl.blitRecords, fbo, defaultFBO, 64, 48)
	if len(rbs) != 1 || rbs[0].errMsg != "" {
		t.Fatalf("readbacks = %+v, want 1 clean readback", rbs)
	}
	if len(gl.readPixelsFBOs) != 1 || gl.readPixelsFBOs[0] != defaultFBO {
		t.Fatalf("readPixelsFBOs = %v, want [%d]", gl.readPixelsFBOs, defaultFBO)
	}

	// Resizing recreates the FBO and deletes the previous FBO & renderbuffers.
	resized := msaa.ensure(ctx, 128, 96, 4, driver.GPUFormatRGBA8Unorm, driver.GPUFormatDepth24PlusStencil8)
	if resized == 0 || resized == fbo {
		t.Fatalf("resized FBO = %d, want fresh FBO != %d", resized, fbo)
	}
	if gl.liveFBOs[fbo] {
		t.Fatalf("old MSAA FBO %d leaked after resize", fbo)
	}
	if len(gl.liveRenderbuffers) != 2 {
		t.Fatalf("liveRenderbuffers = %d, want 2 after resize", len(gl.liveRenderbuffers))
	}

	// Incomplete FBO cleans up without leaking objects.
	gl.fboStatus = 0x8CD6 // GL_FRAMEBUFFER_INCOMPLETE_ATTACHMENT
	if bad := msaa.ensure(ctx, 256, 256, 4, driver.GPUFormatRGBA8Unorm, driver.GPUFormatDepth24Plus); bad != 0 {
		t.Fatalf("incomplete FBO returned %d, want 0", bad)
	}
	if len(gl.liveFBOs) != 1 || !gl.liveFBOs[ctx.drawFBO] || len(gl.liveRenderbuffers) != 0 { // The context keeps the framebuffer it resolves through.
		t.Fatalf("incomplete FBO leaked resources: fbos=%d rbs=%d", len(gl.liveFBOs), len(gl.liveRenderbuffers))
	}

	msaa.release(gl)
	ctx.destroyAll()
}

func TestGLOffscreenMSAA4xRenderTargetAndResolve(t *testing.T) {
	gl := newMockGL()
	ctx := newGLGPUContext(gl, true, 1, driver.DefaultGPULimits(), driver.GPUFeatures{
		MSAA4x:       true,
		Depth32Float: true,
	})

	_, errs := ctx.executeFrame(driver.GPUFrame{
		Ops: []driver.GPUResourceOp{
			{
				Kind: driver.GPUOpCreateTexture,
				ID:   1,
				Texture: &driver.GPUTextureDesc{
					Dimension:   driver.GPUDim2D,
					Width:       32,
					Height:      24,
					SampleCount: 4,
					Format:      driver.GPUFormatRGBA8Unorm,
					Usage:       driver.GPUTextureRenderAttachment,
				},
			},
			{
				Kind: driver.GPUOpCreateTexture,
				ID:   2,
				Texture: &driver.GPUTextureDesc{
					Dimension:   driver.GPUDim2D,
					Width:       32,
					Height:      24,
					SampleCount: 1,
					Format:      driver.GPUFormatRGBA8Unorm,
					Usage:       driver.GPUTextureRenderAttachment | driver.GPUTextureSampled | driver.GPUTextureCopySrc,
				},
			},
			{
				Kind: driver.GPUOpCreateTexture,
				ID:   3,
				Texture: &driver.GPUTextureDesc{
					Dimension:   driver.GPUDim2D,
					Width:       32,
					Height:      24,
					SampleCount: 4,
					Format:      driver.GPUFormatDepth24Plus,
					Usage:       driver.GPUTextureRenderAttachment,
				},
			},
		},
		Passes: []driver.GPUPass{{
			ColorAttachments: []driver.GPUColorAttachment{{
				Texture:       1,
				ResolveTarget: 2,
				LoadOp:        driver.GPULoadClear,
				StoreOp:       driver.GPUStoreStore,
				ClearColor:    driver.RGB(0x4488cc),
			}},
			DepthStencil: &driver.GPUDepthStencilAttachment{
				Texture:      3,
				DepthLoadOp:  driver.GPULoadClear,
				DepthStoreOp: driver.GPUStoreDiscard,
				ClearDepth:   1.0,
			},
			Commands: []driver.GPUCommand{{
				Kind: driver.GPUCmdSetScissor, I0: 1, I1: 1, I2: 8, I3: 8,
			}},
		}},
	}, 0, 64, 64)
	if len(errs) != 0 {
		t.Fatalf("unexpected errors: %+v", errs)
	}

	msaaColor := ctx.textures[1]
	resolveTex := ctx.textures[2]
	msaaDepth := ctx.textures[3]
	if !msaaColor.isRB || msaaColor.sampleCount != 4 || !msaaDepth.isRB || msaaDepth.sampleCount != 4 {
		t.Fatalf("expected MSAA color and depth to use 4x renderbuffers: color=%+v depth=%+v", msaaColor, msaaDepth)
	}
	if resolveTex.isRB {
		t.Fatalf("expected resolve texture to be a single-sampled texture: %+v", resolveTex)
	}
	if len(gl.liveRenderbuffers) != 2 || len(gl.liveTextures) != 1 {
		t.Fatalf("liveRenderbuffers=%d liveTextures=%d, want 2 and 1", len(gl.liveRenderbuffers), len(gl.liveTextures))
	}
	if len(gl.blitRecords) != 1 {
		t.Fatalf("blitCalls = %d, want 1 resolve blit", len(gl.blitRecords))
	}
	bl := gl.blitRecords[0]
	if bl.srcX1 != 32 || bl.srcY1 != 24 || bl.dstX1 != 32 || bl.dstY1 != 24 || bl.mask != gpuGLColorBufferBit || bl.filter != gpuGLNearest || bl.scissorEnabled {
		t.Fatalf("offscreen resolve blit = %+v, want 32x24 color nearest scissor=false", bl)
	}

	// Standalone ResolveTexture pass (LoadLoad, no draws) also performs a resolve blit.
	_, errs = ctx.executeFrame(driver.GPUFrame{
		Passes: []driver.GPUPass{{
			ColorAttachments: []driver.GPUColorAttachment{{
				Texture:       1,
				ResolveTarget: 2,
				LoadOp:        driver.GPULoadLoad,
				StoreOp:       driver.GPUStoreStore,
			}},
		}},
	}, 0, 64, 64)
	if len(errs) != 0 {
		t.Fatalf("standalone resolve errors: %+v", errs)
	}
	if len(gl.blitRecords) != 2 {
		t.Fatalf("blitCalls after standalone resolve = %d, want 2", len(gl.blitRecords))
	}

	// Direct readback of a multisampled texture reports an error rather than issuing invalid glReadPixels.
	rbs, _ := ctx.executeFrame(driver.GPUFrame{
		Ops: []driver.GPUResourceOp{{
			Kind:           driver.GPUOpReadTexture,
			ID:             1,
			ReadbackID:     9,
			ReadbackRegion: driver.GPUTextureRegion{Width: 4, Height: 4},
		}},
	}, 0, 64, 64)
	if len(rbs) != 1 || rbs[0].errMsg == "" {
		t.Fatalf("expected readback error on MSAA renderbuffer, got %+v", rbs)
	}

	// destroyAll deletes all MSAA renderbuffers and textures cleanly.
	ctx.destroyAll()
	if len(gl.liveRenderbuffers) != 0 || len(gl.liveTextures) != 0 || len(gl.liveFBOs) != 0 {
		t.Fatalf("destroyAll leaked objects: rbs=%d texs=%d fbos=%d", len(gl.liveRenderbuffers), len(gl.liveTextures), len(gl.liveFBOs))
	}
}

func TestGLUnsupportedMSAA4xRejected(t *testing.T) {
	gl := newMockGL()
	gl.maxSamples = 1
	ctx := newGLGPUContext(gl, true, 1, driver.DefaultGPULimits(), driver.GPUFeatures{MSAA4x: false})

	_, errs := ctx.executeFrame(driver.GPUFrame{
		Ops: []driver.GPUResourceOp{
			{
				Kind: driver.GPUOpCreateTexture,
				ID:   1,
				Texture: &driver.GPUTextureDesc{
					Dimension:   driver.GPUDim2D,
					Width:       16,
					Height:      16,
					SampleCount: 4,
					Format:      driver.GPUFormatRGBA8Unorm,
					Usage:       driver.GPUTextureRenderAttachment,
				},
			},
			{
				Kind: driver.GPUOpCreatePipeline,
				ID:   2,
				Pipeline: &driver.GPUPipelineDesc{
					SampleCount: 4,
				},
			},
		},
	}, 0, 32, 32)
	if len(errs) != 2 {
		t.Fatalf("expected 2 unsupported errors, got %+v", errs)
	}
	for i, e := range errs {
		if e.code != driver.GPUErrorUnsupported {
			t.Errorf("err[%d].code = %v, want GPUErrorUnsupported", i, e.code)
		}
	}
	if len(gl.liveRenderbuffers) != 0 {
		t.Fatalf("expected 0 renderbuffers allocated when MSAA4x is unsupported, got %d", len(gl.liveRenderbuffers))
	}
}

func TestGLFrameNeedsSurfacePresent(t *testing.T) {
	cases := []struct {
		name          string
		frame         driver.GPUFrame
		wantSwapchain bool
		wantSurfRead  bool
		wantNeedsPres bool
	}{
		{
			name:  "empty_ops_only",
			frame: driver.GPUFrame{Ops: []driver.GPUResourceOp{{Kind: driver.GPUOpWriteBuffer, ID: 1}}},
		},
		{
			name: "offscreen_pass_and_offscreen_read",
			frame: driver.GPUFrame{
				Ops: []driver.GPUResourceOp{{Kind: driver.GPUOpReadTexture, ID: 2, ReadbackSurface: false}},
				Passes: []driver.GPUPass{{
					ColorAttachments: []driver.GPUColorAttachment{{Texture: 2}},
				}},
			},
		},
		{
			name:          "swapchain_pass",
			frame:         driver.GPUFrame{Passes: []driver.GPUPass{{ColorAttachments: []driver.GPUColorAttachment{{}}}}},
			wantSwapchain: true,
			wantNeedsPres: true,
		},
		{
			name:          "surface_readback_only",
			frame:         driver.GPUFrame{Ops: []driver.GPUResourceOp{{Kind: driver.GPUOpReadTexture, ReadbackSurface: true}}},
			wantSurfRead:  true,
			wantNeedsPres: true,
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := frameHasSwapchainPass(tc.frame); got != tc.wantSwapchain {
				t.Errorf("frameHasSwapchainPass = %v, want %v", got, tc.wantSwapchain)
			}
			if got := frameHasSurfaceReadback(tc.frame); got != tc.wantSurfRead {
				t.Errorf("frameHasSurfaceReadback = %v, want %v", got, tc.wantSurfRead)
			}
			if got := frameNeedsSurfacePresent(tc.frame); got != tc.wantNeedsPres {
				t.Errorf("frameNeedsSurfacePresent = %v, want %v", got, tc.wantNeedsPres)
			}
		})
	}
}

func TestGLSwapchainMSAA4xPartialPassStillResolves(t *testing.T) {
	gl := newMockGL()
	ctx := newGLGPUContext(gl, true, 1, driver.DefaultGPULimits(), driver.GPUFeatures{MSAA4x: true})
	var msaa glSwapchainMSAA
	fbo := msaa.ensure(ctx, 32, 32, 4, driver.GPUFormatRGBA8Unorm, driver.GPUFormatUndefined)
	if fbo == 0 {
		t.Fatal("msaa.ensure returned 0")
	}
	defer msaa.release(gl)
	defer ctx.destroyAll()

	// A swapchain pass that clears then errors on an unknown pipeline still wrote
	// to the MSAA FBO and must resolve it into defaultFBO so presentation stays in sync.
	const defaultFBO = 77
	_, errs := ctx.executeFrameResolved(driver.GPUFrame{
		Passes: []driver.GPUPass{{
			ColorAttachments: []driver.GPUColorAttachment{{
				LoadOp:     driver.GPULoadClear,
				StoreOp:    driver.GPUStoreStore,
				ClearColor: driver.RGB(0x00ff00),
			}},
			Commands: []driver.GPUCommand{{
				Kind: driver.GPUCmdSetPipeline,
				ID:   999,
			}},
		}},
	}, &msaa, defaultFBO, 32, 32)
	if len(errs) != 1 {
		t.Fatalf("expected 1 unknown-pipeline error, got %+v", errs)
	}
	checkSwapchainResolve(t, gl.blitRecords, fbo, defaultFBO, 32, 32)
}

// TestSwapchainMSAARefused checks that a framebuffer OpenGL refuses is not asked for again until the size changes, and that one it makes later draws (#6722).
func TestSwapchainMSAARefused(t *testing.T) {
	gl := newMockGL()
	ctx := newGLGPUContext(gl, true, 1, driver.DefaultGPULimits(), driver.GPUFeatures{MSAA4x: true})
	var msaa SwapchainMSAA
	ensure := func(w, h int32) bool {
		return msaa.Ensure(ctx, w, h, 4, driver.GPUFormatRGBA8Unorm, driver.GPUFormatDepth24Plus)
	}
	gl.fboStatus = 0x8CD6 // GL_FRAMEBUFFER_INCOMPLETE_ATTACHMENT
	if ensure(16, 10) || msaa.FBO() != 0 {
		t.Fatal("a refused framebuffer is ready")
	}
	gl.fboStatus = gpuGLFramebufferComplete
	if ensure(16, 10) {
		t.Error("the framebuffer was tried again at the size it was refused at")
	}
	if !ensure(20, 10) || msaa.FBO() == 0 {
		t.Error("the framebuffer was not made at a new size")
	}
}
