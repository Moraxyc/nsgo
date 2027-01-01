package glgpu

import (
	"encoding/binary"
	"fmt"
	"math"
	"slices"
	"strings"
	"time"

	"github.com/nsgo-dev/nsgo/internal/driver"
	"github.com/nsgo-dev/nsgo/internal/platform/cuda"
	"github.com/nsgo-dev/nsgo/internal/shaderir"
	"github.com/nsgo-dev/nsgo/internal/shaderir/glsl"
)

// OpenGL 3.3 Core / OpenGL ES 3.0 constants used by the Linux GPU backend. Prefixed with gpuGL to stay independent of the build-tagged 2D shader path.
const (
	gpuGLFalse = 0
	gpuGLTrue  = 1

	// Shaders and programs.
	gpuGLFragmentShader = 0x8B30
	gpuGLVertexShader   = 0x8B31
	gpuGLCompileStatus  = 0x8B81
	gpuGLLinkStatus     = 0x8B82
	gpuGLInvalidIndex   = 0xFFFFFFFF

	// Buffers.
	gpuGLArrayBuffer        = 0x8892
	gpuGLElementArrayBuffer = 0x8893
	gpuGLUniformBuffer      = 0x8A11
	gpuGLCopyReadBuffer     = 0x8F36
	gpuGLCopyWriteBuffer    = 0x8F37
	gpuGLDrawIndirectBuffer = 0x8F3F
	gpuGLPixelUnpackBuffer  = 0x88EC
	gpuGLStaticDraw         = 0x88E4
	gpuGLDynamicDraw        = 0x88E8
	gpuGLStreamDraw         = 0x88E0

	// Data types.
	gpuGLByte                = 0x1400
	gpuGLUnsignedByte        = 0x1401
	gpuGLShort               = 0x1402
	gpuGLUnsignedShort       = 0x1403
	gpuGLInt                 = 0x1404
	gpuGLUnsignedInt         = 0x1405
	gpuGLFloat               = 0x1406
	gpuGLHalfFloat           = 0x140B
	gpuGLUnsignedInt248      = 0x84FA
	gpuGLUnsignedInt2101010R = 0x8368

	gpuGLOutOfMemory = 0x0505

	// Textures and pixel storage.
	gpuGLTexture2D            = 0x0DE1
	gpuGLTexture3D            = 0x806F
	gpuGLTextureCubeMap       = 0x8513
	gpuGLTextureCubeMapPosX   = 0x8515
	gpuGLTexture2DArray       = 0x8C1A
	gpuGLTexture0             = 0x84C0
	gpuGLPackRowLength        = 0x0D02
	gpuGLPackAlignment        = 0x0D05
	gpuGLUnpackRowLength      = 0x0CF2
	gpuGLUnpackAlignment      = 0x0CF5
	gpuGLUnpackImageHeight    = 0x806E
	gpuGLTextureBaseLevel     = 0x813C
	gpuGLTextureMaxLevel      = 0x813D
	gpuGLTextureMagFilter     = 0x2800
	gpuGLTextureMinFilter     = 0x2801
	gpuGLTextureWrapS         = 0x2802
	gpuGLTextureWrapT         = 0x2803
	gpuGLTextureWrapR         = 0x8072
	gpuGLTextureCompareMode   = 0x884C
	gpuGLTextureCompareFunc   = 0x884D
	gpuGLCompareRefToTexture  = 0x884E
	gpuGLNone                 = 0
	gpuGLTextureMaxAnisotropy = 0x84FE
	gpuGLNearest              = 0x2600
	gpuGLLinear               = 0x2601
	gpuGLNearestMipmapNearest = 0x2700
	gpuGLLinearMipmapNearest  = 0x2701
	gpuGLNearestMipmapLinear  = 0x2702
	gpuGLLinearMipmapLinear   = 0x2703
	gpuGLRepeat               = 0x2901
	gpuGLClampToEdge          = 0x812F
	gpuGLMirroredRepeat       = 0x8370

	// Pixel and sized internal formats.
	gpuGLRed               = 0x1903
	gpuGLRG                = 0x8227
	gpuGLRGBA              = 0x1908
	gpuGLBGRA              = 0x80E1
	gpuGLDepthComponent    = 0x1902
	gpuGLDepthStencil      = 0x84F9
	gpuGLR8                = 0x8229
	gpuGLRG8               = 0x822B
	gpuGLRGBA8             = 0x8058
	gpuGLRGB10A2           = 0x8059
	gpuGLSRGB8Alpha8       = 0x8C43
	gpuGLRGBA16F           = 0x881A
	gpuGLRGBA32F           = 0x8814
	gpuGLR32F              = 0x822E
	gpuGLR11FG11FB10F      = 0x8C3A
	gpuGLUnsignedInt10F11F = 0x8C3B
	gpuGLRGB               = 0x1907
	gpuGLCompressedDXT1    = 0x83F1
	gpuGLCompressedSDXT1   = 0x8C4D
	gpuGLCompressedDXT5    = 0x83F3
	gpuGLCompressedSDXT5   = 0x8C4F
	gpuGLCompressedBPTC    = 0x8E8C
	gpuGLCompressedSBPTC   = 0x8E8D
	gpuGLCompressedBPTCSF  = 0x8E8E
	gpuGLCompressedBPTCUF  = 0x8E8F
	gpuGLCompressedRGTC1   = 0x8DBB
	gpuGLCompressedRGTC2   = 0x8DBD
	gpuGLCompressedR11EAC  = 0x9270
	gpuGLCompressedRG11EAC = 0x9272
	gpuGLCompressedETC2RGB = 0x9274
	gpuGLCompressedSETC2R  = 0x9275
	gpuGLCompressedETC2A   = 0x9278
	gpuGLCompressedSETC2A  = 0x9279
	gpuGLCompressedASTC4   = 0x93B0
	gpuGLCompressedSASTC4  = 0x93D0
	gpuGLDepthComponent24  = 0x81A6
	gpuGLDepth24Stencil8   = 0x88F0
	gpuGLDepthComponent32F = 0x8CAC

	// Framebuffers and renderbuffers.
	gpuGLFramebuffer         = 0x8D40
	gpuGLRenderbuffer        = 0x8D41
	gpuGLReadFramebuffer     = 0x8CA8
	gpuGLDrawFramebuffer     = 0x8CA9
	gpuGLSampleBuffers       = 0x80A8
	gpuGLSamples             = 0x80A9
	gpuGLFramebufferBinding  = 0x8CA6
	gpuGLColorAttachment0    = 0x8CE0
	gpuGLDepthAttachment     = 0x8D00
	gpuGLStencilAttachment   = 0x8D20
	gpuGLDepthStencilAttach  = 0x821A
	gpuGLFramebufferComplete = 0x8CD5
	gpuGLColorBufferBit      = 0x4000
	gpuGLDepthBufferBit      = 0x0100
	gpuGLStencilBufferBit    = 0x0400

	// Primitives.
	gpuGLPoints        = 0x0000
	gpuGLLines         = 0x0001
	gpuGLLineStrip     = 0x0003
	gpuGLTriangles     = 0x0004
	gpuGLTriangleStrip = 0x0005

	// Rasterizer, depth, stencil, scissor, and blending.
	gpuGLCullFace          = 0x0B44
	gpuGLDepthTest         = 0x0B71
	gpuGLBlend             = 0x0BE2
	gpuGLScissorTest       = 0x0C11
	gpuGLPolygonOffsetFill = 0x8037
	gpuGLFront             = 0x0404
	gpuGLBack              = 0x0405
	gpuGLCW                = 0x0900
	gpuGLCCW               = 0x0901

	// Compare functions.
	gpuGLNever    = 0x0200
	gpuGLLess     = 0x0201
	gpuGLEqual    = 0x0202
	gpuGLLEqual   = 0x0203
	gpuGLGreater  = 0x0204
	gpuGLNotEqual = 0x0205
	gpuGLGEqual   = 0x0206
	gpuGLAlways   = 0x0207

	// Blend factors and equations.
	gpuGLZero                  = 0
	gpuGLOne                   = 1
	gpuGLSrcColor              = 0x0300
	gpuGLOneMinusSrcColor      = 0x0301
	gpuGLSrcAlpha              = 0x0302
	gpuGLOneMinusSrcAlpha      = 0x0303
	gpuGLDstAlpha              = 0x0304
	gpuGLOneMinusDstAlpha      = 0x0305
	gpuGLDstColor              = 0x0306
	gpuGLOneMinusDstColor      = 0x0307
	gpuGLConstantColor         = 0x8001
	gpuGLOneMinusConstantColor = 0x8002
	gpuGLFuncAdd               = 0x8006
	gpuGLMin                   = 0x8007
	gpuGLMax                   = 0x8008
	gpuGLFuncSubtract          = 0x800A
	gpuGLFuncReverseSubtract   = 0x800B

	// Queries.
	gpuGLMaxTextureSize           = 0x0D33
	gpuGLMax3DTextureSize         = 0x8073
	gpuGLMaxSamples               = 0x8D57
	gpuGLMajorVersion             = 0x821B
	gpuGLMinorVersion             = 0x821C
	gpuGLNumExtensions            = 0x821D
	gpuGLExtensions               = 0x1F03
	gpuGLMaxVertexAttribs         = 0x8869
	gpuGLMaxDrawBuffers           = 0x8824
	gpuGLMaxColorAttachments      = 0x8CDF
	gpuGLColor                    = 0x1800
	gpuGLMaxUniformBlockSize      = 0x8A30
	gpuGLUniformBufferOffsetAlign = 0x8A34

	// Timer queries (OpenGL 3.3 Core GL_TIME_ELAPSED / GLES EXT_disjoint_timer_query).
	gpuGLQueryCounterBits     = 0x8864
	gpuGLQueryResult          = 0x8866
	gpuGLQueryResultAvailable = 0x8867
	gpuGLTimeElapsed          = 0x88BF
	gpuGLGPUDisjoint          = 0x8FBB

	// Program binaries (OpenGL 4.1+ / GL_ARB_get_program_binary / OpenGL ES 3.0).
	gpuGLProgramBinaryLength          = 0x8741
	gpuGLNumProgramBinaryFormats      = 0x87FE
	gpuGLProgramBinaryRetrievableHint = 0x8257
)

// glAPI abstracts OpenGL 3.3 Core / OpenGL ES 3.0 entry points so the full GPU command interpreter, resource manager, and state machine are unit-testable on any host while gpu.go wires it directly to libepoxy through purego on Linux.
type glAPI interface {
	// Shaders and programs.
	CreateShader(kind uint32) uint32
	ShaderSource(shader uint32, src string)
	CompileShader(shader uint32)
	GetShaderiv(shader, pname uint32) int32
	GetShaderInfoLog(shader uint32) string
	DeleteShader(shader uint32)
	CreateProgram() uint32
	AttachShader(prog, shader uint32)
	LinkProgram(prog uint32)
	GetProgramiv(prog, pname uint32) int32
	GetProgramInfoLog(prog uint32) string
	DeleteProgram(prog uint32)
	UseProgram(prog uint32)
	GetUniformLocation(prog uint32, name string) int32
	Uniform1i(loc, v int32)
	GetUniformBlockIndex(prog uint32, name string) uint32
	UniformBlockBinding(prog, index, binding uint32)

	// Buffers.
	GenBuffer() uint32
	DeleteBuffer(id uint32)
	BindBuffer(target, id uint32)
	BufferData(target uint32, size int, data []byte, usage uint32)
	BufferSubData(target uint32, offset int, data []byte)
	BindBufferBase(target, index, id uint32)
	BindBufferRange(target, index, id uint32, offset, size int)
	CopyBufferSubData(readTarget, writeTarget uint32, readOffset, writeOffset, size int)

	// Vertex arrays.
	GenVertexArray() uint32
	DeleteVertexArray(id uint32)
	BindVertexArray(id uint32)
	EnableVertexAttribArray(index uint32)
	DisableVertexAttribArray(index uint32)
	VertexAttribPointer(index uint32, size int32, typ uint32, normalized bool, stride int32, offset uintptr)
	VertexAttribIPointer(index uint32, size int32, typ uint32, stride int32, offset uintptr)
	VertexAttribDivisor(index, divisor uint32)

	// Textures.
	GenTexture() uint32
	DeleteTexture(id uint32)
	ActiveTexture(unit uint32)
	BindTexture(target, id uint32)
	PixelStorei(pname uint32, param int32)
	TexImage2D(target uint32, level, internalFormat, width, height, border int32, format, typ uint32, data []byte)
	TexSubImage2D(target uint32, level, x, y, width, height int32, format, typ uint32, data []byte)
	TexSubImage2DOffset(target uint32, level, x, y, width, height int32, format, typ uint32, offset uintptr)
	TexImage3D(target uint32, level, internalFormat, width, height, depth, border int32, format, typ uint32, data []byte)
	TexSubImage3D(target uint32, level, x, y, z, width, height, depth int32, format, typ uint32, data []byte)
	TexSubImage3DOffset(target uint32, level, x, y, z, width, height, depth int32, format, typ uint32, offset uintptr)
	CompressedTexImage2D(target uint32, level int32, internalFormat uint32, width, height, border, imageSize int32, data []byte)
	CompressedTexSubImage2D(target uint32, level, x, y, width, height int32, format uint32, imageSize int32, data []byte)
	CompressedTexImage3D(target uint32, level int32, internalFormat uint32, width, height, depth, border, imageSize int32, data []byte)
	CompressedTexSubImage3D(target uint32, level, x, y, z, width, height, depth int32, format uint32, imageSize int32, data []byte)
	TexParameteri(target, pname uint32, param int32)
	// EGLImageTargetTexture2D is glEGLImageTargetTexture2DOES, binding an EGLImage to the bound texture (gpu_gl_external.go).
	EGLImageTargetTexture2D(target uint32, image uintptr)

	// Samplers.
	GenSampler() uint32
	DeleteSampler(id uint32)
	BindSampler(unit, sampler uint32)
	SamplerParameteri(sampler, pname uint32, param int32)
	SamplerParameterf(sampler, pname uint32, param float32)

	// Framebuffers, renderbuffers, and readback.
	GenFramebuffer() uint32
	DeleteFramebuffer(id uint32)
	BindFramebuffer(target, id uint32)
	FramebufferTexture2D(target, attachment, texTarget, texture uint32, level int32)
	FramebufferTextureLayer(target, attachment, texture uint32, level, layer int32)
	GenRenderbuffer() uint32
	DeleteRenderbuffer(id uint32)
	BindRenderbuffer(target, id uint32)
	RenderbufferStorageMultisample(target uint32, samples int32, internalFormat uint32, width, height int32)
	FramebufferRenderbuffer(target, attachment, renderbufferTarget, renderbuffer uint32)
	DrawBuffers(bufs []uint32)
	CheckFramebufferStatus(target uint32) uint32
	BlitFramebuffer(srcX0, srcY0, srcX1, srcY1, dstX0, dstY0, dstX1, dstY1 int32, mask, filter uint32)
	ReadBuffer(src uint32)
	ReadPixels(x, y, width, height int32, format, typ uint32, dst []byte)

	// State and clears.
	Viewport(x, y, width, height int32)
	DepthRangef(near, far float32)
	Enable(cap uint32)
	Disable(cap uint32)
	Scissor(x, y, width, height int32)
	CullFace(mode uint32)
	FrontFace(mode uint32)
	DepthMask(flag bool)
	DepthFunc(fn uint32)
	PolygonOffset(factor, units float32)
	ColorMask(r, g, b, a bool)
	BlendFuncSeparate(srcRGB, dstRGB, srcAlpha, dstAlpha uint32)
	BlendEquationSeparate(modeRGB, modeAlpha uint32)
	BlendColor(r, g, b, a float32)
	ClearColor(r, g, b, a float32)
	ClearDepthf(d float32)
	ClearStencil(s int32)
	Clear(mask uint32)
	ClearBufferfv(buffer uint32, drawBuffer int32, value *[4]float32)

	// Draw calls.
	DrawArrays(mode uint32, first, count int32)
	DrawArraysInstanced(mode uint32, first, count, instanceCount int32)
	DrawElements(mode uint32, count int32, typ uint32, offset uintptr)
	DrawElementsInstanced(mode uint32, count int32, typ uint32, offset uintptr, instanceCount int32)
	DrawElementsBaseVertex(mode uint32, count int32, typ uint32, offset uintptr, baseVertex int32)
	DrawElementsInstancedBaseVertex(mode uint32, count int32, typ uint32, offset uintptr, instanceCount, baseVertex int32)
	DrawArraysIndirect(mode uint32, offset uintptr)
	DrawElementsIndirect(mode uint32, typ uint32, offset uintptr)

	// Queries.
	GetIntegerv(pname uint32) int32
	GetError() uint32
}

// glImageCopier is optionally implemented by glAPI providers that copy between images without a framebuffer, which OpenGL does from 4.3 on and OpenGL ES from 3.2 on.
type glImageCopier interface {
	SupportsCopyImage() bool
	CopyImageSubData(src, srcTarget uint32, srcLevel, srcX, srcY, srcZ int32, dst, dstTarget uint32, dstLevel, dstX, dstY, dstZ, width, height, depth int32)
}

// glTimerAPI is optionally implemented by glAPI providers that expose OpenGL 3.3 Core GL_TIME_ELAPSED or GLES EXT_disjoint_timer_query.
type glTimerAPI interface {
	SupportsTimerQueries() (supported, hasDisjoint bool)
	GenQuery() uint32
	DeleteQuery(id uint32)
	BeginQuery(target, id uint32)
	EndQuery(target uint32)
	QueryResultAvailable(id uint32) bool
	QueryResultUI64(id uint32) uint64
}

// glProgramBinaryAPI is optionally implemented by glAPI providers that support OpenGL 4.1+ / ARB_get_program_binary / OpenGL ES 3.0 program binaries.
type glProgramBinaryAPI interface {
	SupportsProgramBinary() bool
	ProgramBinaryHint(prog uint32)
	ProgramBinary(prog uint32, binaryFormat uint32, data []byte)
	GetProgramBinary(prog uint32) (binaryFormat uint32, data []byte, ok bool)
}

const glMaxPendingTimingFrames = 16

type glPendingTimingPass struct {
	label     string
	passIndex int
	queryID   driver.GPUID
	glQuery   uint32
}

type glPendingTimingFrame struct {
	passes []glPendingTimingPass
}

type glGPUBuffer struct {
	glID      uint32
	size      uint64
	allocSize uint64
	usage     driver.GPUBufferUsage
	target    uint32
}

type glGPUTexture struct {
	glID        uint32
	isRB        bool // true when backed by a multisampled GL renderbuffer (SampleCount > 1)
	sampleCount int
	target      uint32
	dim         driver.GPUTextureDimension
	format      driver.GPUTextureFormat
	internalFmt uint32
	usage       driver.GPUTextureUsage
	width       uint32
	height      uint32
	depth       uint32
	layers      uint32
	mipLevels   uint32
	// imported marks a texture GPUOpImportTexture opened, which is only sampled; eglImage is the EGLImage an imported DMA-BUF is bound to.
	imported bool
	eglImage uintptr
	// cuda is a CUDA import's registration, which deleteTexture returns to cudaPool with the texture under cudaKey.
	cuda    *cuda.Registration
	cudaKey cuda.Key
}

type glGPUSampler struct {
	glID uint32
	desc driver.GPUSamplerDesc
}

// glSurfaceScratch is an internal top-row-first color target standing in for a
// swapchain color attachment when a pass also binds offscreen attachments.
// Single-sampled passes use a 2D texture so MSAA swapchains can sample it
// directly when flipping rows back to the surface; multisampled passes use a
// renderbuffer matching the pass's offscreen sample count.
type glSurfaceScratch struct {
	glID    uint32
	isRB    bool
	width   int32
	height  int32
	samples int32
	format  driver.GPUTextureFormat
}

type glGPUBindGroup struct {
	layout  driver.GPUID
	entries map[uint32]driver.GPUBindGroupEntry
}

// glUniformBlockSlot and glSamplerPair mirror the GLSL writer's types
// without naming its package, so an app that draws no GPU view links none of
// the writer.
type glUniformBlockSlot struct {
	Group     uint32
	Binding   uint32
	BlockName string
	Slot      uint32
}

type glSamplerPair struct {
	Name           string
	Unit           uint32
	TextureGroup   uint32
	TextureBinding uint32
	SamplerGroup   uint32
	SamplerBinding uint32
	HasSampler     bool
}

type glGPUPipeline struct {
	prog           uint32
	vao            uint32
	rowsLoc        int32 // glsl.RowsUniform's location
	desc           driver.GPUPipelineDesc
	uniformBlocks  []glUniformBlockSlot
	storageBuffers []glStorageBufferSlot
	storageImages  []glStorageImageSlot
	samplerPairs   []glSamplerPair
}

type glGPUError struct {
	code    driver.GPUErrorCode
	message string
}

type glGPUReadback struct {
	id     uint64
	pixels []byte
	errMsg string
}

// glGPUContext owns all retained OpenGL objects and executes driver.GPUFrame batches within one GtkGLArea's GL context.
type glGPUContext struct {
	// outOfMemory is whether OpenGL ran out of memory (ranOutOfMemory), and memoryReported whether a frame said so.
	outOfMemory, memoryReported bool

	gl              glAPI
	compute         glComputeAPI
	indexed         glIndexedBlendAPI // nil when the context has no blend state per draw buffer
	es              bool
	hasBaseVertex   bool
	hasDrawIndirect bool
	generation      uint32
	limits          driver.GPULimits
	features        driver.GPUFeatures
	// importer makes EGLImages of DMA-BUFs; nil where GTK's context is not EGL.
	importer glExternalImporter
	// drawBases adds what vertex_index and instance_index need to each frame.
	drawBases driver.GPUDrawBases
	// cuda copies CUDA planes into textures, nil where no CUDA device drives the context; cudaPool keeps the registered textures closed imports leave.
	cuda             glCUDAInterop
	cudaPool         *cuda.Pool[uint32]
	defaultBlobCache driver.GPUPipelineBlobCache

	buffers          map[driver.GPUID]*glGPUBuffer
	textures         map[driver.GPUID]*glGPUTexture
	samplers         map[driver.GPUID]*glGPUSampler
	layouts          map[driver.GPUID]*driver.GPUBindGroupLayoutDesc
	bindGroups       map[driver.GPUID]*glGPUBindGroup
	pipelines        map[driver.GPUID]*glGPUPipeline
	computePipelines map[driver.GPUID]*glGPUComputePipeline
	computeDirty     bool

	scratchFBO          uint32
	readFBO             uint32
	drawFBO             uint32
	lastOffscreenColors int
	surfaceScratch      []glSurfaceScratch
	surfaceFormat       driver.GPUTextureFormat
	surfaceBlitTex      uint32
	surfaceBlitW        int32
	surfaceBlitH        int32
	surfaceBlitFormat   driver.GPUTextureFormat
	surfaceBlitProg     uint32
	surfaceBlitVAO      uint32
	surfaceBlitFlipLoc  int32

	hasDisjoint      bool
	pendingTimings   []glPendingTimingFrame
	completedTimings [][]driver.GPUPassTiming
}

// glBaseInstanceAPI is optionally implemented by glAPI providers that can tell whether an OpenGL ES context has GL_EXT_base_instance, which gives indirect draws a first instance.
type glBaseInstanceAPI interface {
	SupportsBaseInstance() bool
}

func newGLGPUContext(gl glAPI, es bool, generation uint32, limits driver.GPULimits, features driver.GPUFeatures) *glGPUContext {
	hasIndirect := true
	hasDisjoint := false
	hasIndirectFirstInstance := !es
	var compute glComputeAPI
	var indexed glIndexedBlendAPI
	if gl != nil {
		major := gl.GetIntegerv(gpuGLMajorVersion)
		minor := gl.GetIntegerv(gpuGLMinorVersion)
		if major > 0 {
			if es {
				hasIndirect = major > 3 || (major == 3 && minor >= 1)
			} else {
				hasIndirect = major >= 4
				hasIndirectFirstInstance = major > 4 || (major == 4 && minor >= 2)
			}
		}
		if base, ok := gl.(glBaseInstanceAPI); ok && es {
			hasIndirectFirstInstance = base.SupportsBaseInstance()
		}
		if timer, ok := gl.(glTimerAPI); ok {
			if supported, disjoint := timer.SupportsTimerQueries(); supported {
				features.TimestampQueries = true
				hasDisjoint = disjoint
			}
		}
		if comp, ok := gl.(glComputeAPI); ok {
			limits, features, compute = probeGLComputeFeatures(gl, comp, limits, features)
		}
		limits.MaxColorAttachments, indexed = probeGLColorAttachments(gl)
	}
	return &glGPUContext{
		gl:               gl,
		compute:          compute,
		indexed:          indexed,
		es:               es,
		hasBaseVertex:    !es,
		hasDrawIndirect:  hasIndirect,
		hasDisjoint:      hasDisjoint,
		drawBases:        driver.GPUDrawBases{ES: es, NoIndirectFirstInstance: !hasIndirectFirstInstance},
		generation:       generation,
		limits:           limits,
		features:         features,
		buffers:          map[driver.GPUID]*glGPUBuffer{},
		textures:         map[driver.GPUID]*glGPUTexture{},
		samplers:         map[driver.GPUID]*glGPUSampler{},
		layouts:          map[driver.GPUID]*driver.GPUBindGroupLayoutDesc{},
		bindGroups:       map[driver.GPUID]*glGPUBindGroup{},
		pipelines:        map[driver.GPUID]*glGPUPipeline{},
		computePipelines: map[driver.GPUID]*glGPUComputePipeline{},
		surfaceFormat:    driver.GPUFormatRGBA8Unorm,
	}
}

// glSupportsMSAA4x reports whether gl advertises at least 4 samples for multisampled renderbuffers.
func glSupportsMSAA4x(gl glAPI) bool {
	return gl != nil && gl.GetIntegerv(gpuGLMaxSamples) >= 4
}

// glSwapchainMSAA manages a 4x multisampled color (+ optional depth/stencil)
// renderbuffer framebuffer that swapchain passes render into before resolving
// into a single-sampled framebuffer. It holds the top row first, as textures do
// (glRowsDown), so a pass that brings 4x textures of the app's own attaches
// colorRB beside them and the next pass finds every sample (#6723).
type glSwapchainMSAA struct {
	fbo         uint32 // 0 where OpenGL refused it at this size
	colorRB     uint32
	depthRB     uint32
	width       int32
	height      int32
	samples     int
	colorFormat driver.GPUTextureFormat
	depthFormat driver.GPUTextureFormat
}

func (m *glSwapchainMSAA) reset() {
	*m = glSwapchainMSAA{}
}

func (m *glSwapchainMSAA) release(gl glAPI) {
	if gl == nil {
		m.reset()
		return
	}
	if m.fbo != 0 {
		gl.DeleteFramebuffer(m.fbo)
	}
	if m.colorRB != 0 {
		gl.DeleteRenderbuffer(m.colorRB)
	}
	if m.depthRB != 0 {
		gl.DeleteRenderbuffer(m.depthRB)
	}
	m.reset()
}

func (m *glSwapchainMSAA) ensure(c *glGPUContext, width, height int32, samples int, colorFmt, depthFmt driver.GPUTextureFormat) uint32 {
	gl := c.gl
	if samples <= 1 || width <= 0 || height <= 0 {
		m.release(gl)
		return 0
	}
	if colorFmt == driver.GPUFormatUndefined {
		colorFmt = driver.GPUFormatRGBA8Unorm
	}
	if m.width == width && m.height == height && m.samples == samples && m.colorFormat == colorFmt && m.depthFormat == depthFmt {
		return m.fbo
	}
	m.release(gl)
	m.width, m.height, m.samples, m.colorFormat, m.depthFormat = width, height, samples, colorFmt, depthFmt
	colorInternal, _, _, _, ok := glTextureFormatInfo(colorFmt)
	if !ok {
		return 0
	}
	colorRB := gl.GenRenderbuffer()
	gl.BindRenderbuffer(gpuGLRenderbuffer, colorRB)
	gl.RenderbufferStorageMultisample(gpuGLRenderbuffer, int32(samples), uint32(colorInternal), width, height)

	var depthRB uint32
	if depthFmt.IsDepth() {
		if depthInternal, _, _, _, ok := glTextureFormatInfo(depthFmt); ok {
			depthRB = gl.GenRenderbuffer()
			gl.BindRenderbuffer(gpuGLRenderbuffer, depthRB)
			gl.RenderbufferStorageMultisample(gpuGLRenderbuffer, int32(samples), uint32(depthInternal), width, height)
		}
	}
	gl.BindRenderbuffer(gpuGLRenderbuffer, 0)
	if c.ranOutOfMemory() {
		gl.DeleteRenderbuffer(colorRB)
		if depthRB != 0 {
			gl.DeleteRenderbuffer(depthRB)
		}
		return 0
	}

	fbo := gl.GenFramebuffer()
	gl.BindFramebuffer(gpuGLFramebuffer, fbo)
	gl.FramebufferRenderbuffer(gpuGLFramebuffer, gpuGLColorAttachment0, gpuGLRenderbuffer, colorRB)
	if depthRB != 0 {
		attach := uint32(gpuGLDepthAttachment)
		if depthFmt == driver.GPUFormatDepth24PlusStencil8 {
			attach = gpuGLDepthStencilAttach
		}
		gl.FramebufferRenderbuffer(gpuGLFramebuffer, attach, gpuGLRenderbuffer, depthRB)
	}
	if gl.CheckFramebufferStatus(gpuGLFramebuffer) != gpuGLFramebufferComplete {
		gl.BindFramebuffer(gpuGLFramebuffer, 0)
		gl.DeleteFramebuffer(fbo)
		gl.DeleteRenderbuffer(colorRB)
		if depthRB != 0 {
			gl.DeleteRenderbuffer(depthRB)
		}
		return 0
	}
	m.fbo = fbo
	m.colorRB = colorRB
	m.depthRB = depthRB
	return fbo
}

// resolveTo resolves m into the single-sampled dstFBO, whose bottom row comes first. A multisampled blit cannot turn the rows over in OpenGL ES, so it goes through a texture.
func (m *glSwapchainMSAA) resolveTo(c *glGPUContext, dstFBO uint32, width, height int32) *glGPUError {
	if m.fbo == 0 || width <= 0 || height <= 0 {
		return nil
	}
	if _, err := c.resolveToBlitTex(m.fbo, gpuGLColorAttachment0, width, height); err != nil {
		c.gl.BindFramebuffer(gpuGLFramebuffer, dstFBO)
		return err
	}
	c.gl.BindFramebuffer(gpuGLReadFramebuffer, c.drawFBO)
	c.gl.ReadBuffer(gpuGLColorAttachment0)
	c.gl.BindFramebuffer(gpuGLDrawFramebuffer, dstFBO)
	c.blitSurfaceRows(width, height, width, height, true)
	c.gl.BindFramebuffer(gpuGLFramebuffer, dstFBO)
	return nil
}

// mergeGPULimits combines queried GL driver limits with conservative defaults.
func mergeGPULimits(maxTex, maxUBO, minUBOAlign, maxAttribs int32) driver.GPULimits {
	lim := driver.DefaultGPULimits()
	if maxTex > 0 {
		lim.MaxTextureDimension2D = uint32(maxTex)
	}
	if maxUBO > 0 {
		lim.MaxUniformBufferSize = uint64(maxUBO)
	}
	if minUBOAlign > 0 {
		lim.MinUniformBufferAlignment = uint32(minUBOAlign)
	}
	if maxAttribs > 0 && uint32(maxAttribs) < lim.MaxVertexAttributes {
		lim.MaxVertexAttributes = uint32(maxAttribs)
	}
	return lim
}

// destroyAll deletes every OpenGL object owned by c. Caller must have made the owning GL context current.
func (c *glGPUContext) destroyAll() {
	if c == nil || c.gl == nil {
		return
	}
	for id, b := range c.buffers {
		if b.glID != 0 {
			c.gl.DeleteBuffer(b.glID)
		}
		delete(c.buffers, id)
	}
	for id := range c.textures {
		c.deleteTexture(id)
	}
	if c.cudaPool != nil {
		c.cudaPool.Clear()
	}
	for id, s := range c.samplers {
		if s.glID != 0 {
			c.gl.DeleteSampler(s.glID)
		}
		delete(c.samplers, id)
	}
	for id, p := range c.pipelines {
		if p.vao != 0 {
			c.gl.DeleteVertexArray(p.vao)
		}
		if p.prog != 0 {
			c.gl.DeleteProgram(p.prog)
		}
		delete(c.pipelines, id)
	}
	for id, p := range c.computePipelines {
		if p.prog != 0 {
			c.gl.DeleteProgram(p.prog)
		}
		delete(c.computePipelines, id)
	}
	c.computeDirty = false
	c.drawBases.Lost()
	clear(c.layouts)
	clear(c.bindGroups)
	if c.scratchFBO != 0 {
		c.gl.DeleteFramebuffer(c.scratchFBO)
		c.scratchFBO = 0
	}
	if c.readFBO != 0 {
		c.gl.DeleteFramebuffer(c.readFBO)
		c.readFBO = 0
	}
	if c.drawFBO != 0 {
		c.gl.DeleteFramebuffer(c.drawFBO)
		c.drawFBO = 0
	}
	for i := range c.surfaceScratch {
		if c.surfaceScratch[i].glID == 0 {
			continue
		}
		if c.surfaceScratch[i].isRB {
			c.gl.DeleteRenderbuffer(c.surfaceScratch[i].glID)
		} else {
			c.gl.DeleteTexture(c.surfaceScratch[i].glID)
		}
	}
	c.surfaceScratch = nil
	if c.surfaceBlitTex != 0 {
		c.gl.DeleteTexture(c.surfaceBlitTex)
		c.surfaceBlitTex, c.surfaceBlitW, c.surfaceBlitH, c.surfaceBlitFormat = 0, 0, 0, 0
	}
	if c.surfaceBlitVAO != 0 {
		c.gl.DeleteVertexArray(c.surfaceBlitVAO)
		c.surfaceBlitVAO = 0
	}
	if c.surfaceBlitProg != 0 {
		c.gl.DeleteProgram(c.surfaceBlitProg)
		c.surfaceBlitProg = 0
	}
	if timer, ok := c.gl.(glTimerAPI); ok {
		for _, pf := range c.pendingTimings {
			for _, p := range pf.passes {
				if p.glQuery != 0 {
					timer.DeleteQuery(p.glQuery)
				}
			}
		}
	}
	c.pendingTimings = nil
	c.completedTimings = nil
	c.lastOffscreenColors = 0
}

// drainTimings collects completed pending timing frames (non-blocking unless force is true, used after glFinish) and returns all ready batches in submission order.
func (c *glGPUContext) drainTimings(force bool) [][]driver.GPUPassTiming {
	c.pollTimings(force)
	if len(c.completedTimings) == 0 {
		return nil
	}
	out := c.completedTimings
	c.completedTimings = nil
	return out
}

func (c *glGPUContext) pollTimings(force bool) {
	if c == nil || len(c.pendingTimings) == 0 {
		return
	}
	timer, ok := c.gl.(glTimerAPI)
	if !ok {
		c.pendingTimings = nil
		return
	}
	consumed := 0
	var disjoint bool
	for _, pf := range c.pendingTimings {
		if !force {
			ready := true
			for _, p := range pf.passes {
				if !timer.QueryResultAvailable(p.glQuery) {
					ready = false
					break
				}
			}
			if !ready {
				break
			}
		}
		if c.hasDisjoint && c.gl.GetIntegerv(gpuGLGPUDisjoint) != 0 {
			disjoint = true
		}
		var batch []driver.GPUPassTiming
		if !disjoint {
			batch = make([]driver.GPUPassTiming, 0, len(pf.passes))
		}
		for _, p := range pf.passes {
			if !disjoint {
				ns := min(timer.QueryResultUI64(p.glQuery), math.MaxInt64)
				batch = append(batch, driver.GPUPassTiming{
					Label:     p.label,
					PassIndex: p.passIndex,
					QueryID:   p.queryID,
					Duration:  time.Duration(ns),
				})
			}
			timer.DeleteQuery(p.glQuery)
		}
		consumed++
		if len(batch) > 0 {
			c.completedTimings = append(c.completedTimings, batch)
		}
	}
	if consumed > 0 {
		copy(c.pendingTimings, c.pendingTimings[consumed:])
		c.pendingTimings = c.pendingTimings[:len(c.pendingTimings)-consumed]
	}
}

// executeFrame runs one submitted driver.GPUFrame against the active GL context: non-readback resource ops -> interleaved copy ops and render passes in recorded order -> readbacks.
func (c *glGPUContext) executeFrame(frame driver.GPUFrame, defaultFBO uint32, surfaceW, surfaceH int32) ([]glGPUReadback, []glGPUError) {
	return c.executeFrameResolved(frame, nil, defaultFBO, surfaceW, surfaceH)
}

// executeFrameResolved executes frame with swapchain passes drawing into msaa
// and resolves it into single-sampled resolveFBO before any surface readback
// and at frame end. Without an msaa framebuffer they draw into resolveFBO.
func (c *glGPUContext) executeFrameResolved(frame driver.GPUFrame, msaa *glSwapchainMSAA, resolveFBO uint32, surfaceW, surfaceH int32) ([]glGPUReadback, []glGPUError) {
	drawFBO := resolveFBO
	if msaa != nil && msaa.fbo != 0 {
		drawFBO = msaa.fbo
	} else {
		msaa = nil
	}
	if c.outOfMemory {
		return c.refuseFrame(frame, nil)
	}
	frame, refused := c.drawBases.Lower(frame)
	c.pollTimings(false)
	var (
		readbacks      []glGPUReadback
		errs           []glGPUError
		pendingRead    []driver.GPUResourceOp
		wroteSwapchain bool
	)
	if refused {
		errs = append(errs, glGPUError{code: driver.GPUErrorUnsupported, message: driver.GPUDrawBaseRefused})
	}
	for _, op := range frame.Ops {
		if op.Kind == driver.GPUOpReadTexture || op.Kind == driver.GPUOpReadBuffer {
			pendingRead = append(pendingRead, op)
			continue
		}
		if err := c.applyOp(op); err != nil {
			errs = append(errs, *err)
		}
		if opAllocates(op.Kind) && c.ranOutOfMemory() {
			return c.refuseFrame(frame, errs)
		}
	}
	var (
		timer      glTimerAPI
		timedFrame []glPendingTimingPass
	)
	if c.features.TimestampQueries {
		if t, ok := c.gl.(glTimerAPI); ok {
			timer = t
			if c.hasDisjoint && len(c.pendingTimings) == 0 {
				// Clear sticky disjoint flag before beginning a fresh timed frame.
				_ = c.gl.GetIntegerv(gpuGLGPUDisjoint)
			}
		}
	}
	copyIdx := 0
	for passIdx, pass := range frame.Passes {
		for ; copyIdx < len(frame.Copies) && frame.Copies[copyIdx].PassIndex <= passIdx; copyIdx++ {
			if err := c.execCopy(frame.Copies[copyIdx], drawFBO); err != nil {
				errs = append(errs, *err)
			}
		}
		var q uint32
		if timer != nil && (pass.TimingLabel != "" || pass.TimestampQueryID != 0) {
			q = timer.GenQuery()
			if q != 0 {
				timer.BeginQuery(gpuGLTimeElapsed, q)
			}
		}
		var passErr *glGPUError
		if pass.IsCompute {
			passErr = c.execComputePass(pass)
		} else {
			c.flushComputeBarrier()
			passErr = c.execPass(pass, drawFBO, msaa, surfaceW, surfaceH)
			if !passIsOffscreen(pass) {
				wroteSwapchain = true
			}
		}
		if q != 0 {
			timer.EndQuery(gpuGLTimeElapsed)
			if passErr == nil {
				timedFrame = append(timedFrame, glPendingTimingPass{
					label:     pass.TimingLabel,
					passIndex: passIdx,
					queryID:   pass.TimestampQueryID,
					glQuery:   q,
				})
			} else {
				timer.DeleteQuery(q)
			}
		}
		if passErr != nil {
			errs = append(errs, *passErr)
		}
		if c.ranOutOfMemory() {
			return c.refuseFrame(frame, errs)
		}
	}
	if len(timedFrame) > 0 {
		if len(c.pendingTimings) >= glMaxPendingTimingFrames {
			if timer != nil {
				for _, p := range c.pendingTimings[0].passes {
					timer.DeleteQuery(p.glQuery)
				}
			}
			copy(c.pendingTimings, c.pendingTimings[1:])
			c.pendingTimings[len(c.pendingTimings)-1] = glPendingTimingFrame{passes: timedFrame}
		} else {
			c.pendingTimings = append(c.pendingTimings, glPendingTimingFrame{passes: timedFrame})
		}
	}
	// Each pass answered for itself, copies before it included.
	unchecked := copyIdx < len(frame.Copies) || len(pendingRead) > 0
	for ; copyIdx < len(frame.Copies); copyIdx++ {
		if err := c.execCopy(frame.Copies[copyIdx], drawFBO); err != nil {
			errs = append(errs, *err)
		}
	}
	if msaa != nil && wroteSwapchain {
		if err := msaa.resolveTo(c, resolveFBO, surfaceW, surfaceH); err != nil {
			errs = append(errs, *err)
			if c.ranOutOfMemory() {
				return c.refuseFrame(frame, errs)
			}
		}
	}
	for _, rop := range pendingRead {
		if rop.Kind == driver.GPUOpReadBuffer {
			readbacks = append(readbacks, c.execReadBuffer(rop))
		} else {
			readbacks = append(readbacks, c.execReadback(rop, resolveFBO, surfaceW, surfaceH))
		}
	}
	if unchecked && c.ranOutOfMemory() {
		return c.refuseFrame(frame, errs)
	}
	c.pollTimings(false)
	// Restore clean default framebuffer, VAO/program, and mask/scissor state for GTK.
	c.gl.BindVertexArray(0)
	c.gl.UseProgram(0)
	c.gl.BindFramebuffer(gpuGLFramebuffer, resolveFBO)
	c.gl.Disable(gpuGLScissorTest)
	c.gl.ColorMask(true, true, true, true)
	c.gl.DepthMask(true)
	return readbacks, errs
}

// ranOutOfMemory reports whether OpenGL ran out of memory at any time so far. What its objects then hold is undefined and NVIDIA's driver crashes drawing with them (#5489), so c draws nothing from there on and its host reports the device lost. Asking costs a call into the driver, about 130 ns on an RTX 5080: it is for allocations and passes, never each draw or buffer write.
func (c *glGPUContext) ranOutOfMemory() bool {
	if c.gl == nil {
		return c.outOfMemory
	}
	// OpenGL keeps one flag for each kind of error, and a lost context may report an error without end.
	for range 8 {
		switch c.gl.GetError() {
		case 0:
			return c.outOfMemory
		case gpuGLOutOfMemory:
			c.outOfMemory = true
		}
	}
	return c.outOfMemory
}

// opAllocates is whether an op of kind takes GPU memory that what follows it draws with.
func opAllocates(kind driver.GPUResourceOpKind) bool {
	switch kind {
	case driver.GPUOpCreateBuffer, driver.GPUOpCreateTexture, driver.GPUOpWriteTexture, driver.GPUOpImportTexture, driver.GPUOpCreatePipeline, driver.GPUOpCreateComputePipeline:
		return true
	}
	return false
}

// refuseFrame fails the readbacks of a frame that OpenGL has no memory for and, once, adds the reason to errs.
func (c *glGPUContext) refuseFrame(frame driver.GPUFrame, errs []glGPUError) ([]glGPUReadback, []glGPUError) {
	const message = "OpenGL ran out of memory"
	if !c.memoryReported {
		c.memoryReported = true
		errs = append(errs, glGPUError{code: driver.GPUErrorOutOfMemory, message: message})
	}
	var readbacks []glGPUReadback
	for _, op := range frame.Ops {
		if op.Kind == driver.GPUOpReadTexture || op.Kind == driver.GPUOpReadBuffer {
			readbacks = append(readbacks, glGPUReadback{id: op.ReadbackID, errMsg: message})
		}
	}
	return readbacks, errs
}

func (c *glGPUContext) applyOp(op driver.GPUResourceOp) *glGPUError {
	switch op.Kind {
	case driver.GPUOpCreateBuffer:
		return c.createBuffer(op.ID, op.Buffer)
	case driver.GPUOpWriteBuffer:
		return c.writeBuffer(op.ID, op.Offset, op.Data)
	case driver.GPUOpDestroyBuffer:
		if b, ok := c.buffers[op.ID]; ok {
			if b.glID != 0 {
				c.gl.DeleteBuffer(b.glID)
			}
			delete(c.buffers, op.ID)
		}
	case driver.GPUOpCreateTexture:
		return c.createTexture(op.ID, op.Texture)
	case driver.GPUOpWriteTexture:
		return c.writeTexture(op.ID, op.TextureDst, op.Data, op.DataLayout)
	case driver.GPUOpImportTexture:
		return c.importTexture(op.ID, op.External)
	case driver.GPUOpDestroyTexture:
		c.deleteTexture(op.ID)
	case driver.GPUOpCreateSampler:
		return c.createSampler(op.ID, op.Sampler)
	case driver.GPUOpDestroySampler:
		if s, ok := c.samplers[op.ID]; ok {
			if s.glID != 0 {
				c.gl.DeleteSampler(s.glID)
			}
			delete(c.samplers, op.ID)
		}
	case driver.GPUOpCreateBindGroupLayout:
		if op.BindGroupLayout != nil {
			cp := *op.BindGroupLayout
			cp.Entries = slices.Clone(op.BindGroupLayout.Entries)
			c.layouts[op.ID] = &cp
		}
	case driver.GPUOpDestroyBindGroupLayout:
		delete(c.layouts, op.ID)
	case driver.GPUOpCreateBindGroup:
		if op.BindGroup != nil {
			entries := make(map[uint32]driver.GPUBindGroupEntry, len(op.BindGroup.Entries))
			for _, e := range op.BindGroup.Entries {
				entries[e.Binding] = e
			}
			c.bindGroups[op.ID] = &glGPUBindGroup{
				layout:  op.BindGroup.Layout,
				entries: entries,
			}
		}
	case driver.GPUOpDestroyBindGroup:
		delete(c.bindGroups, op.ID)
	case driver.GPUOpCreatePipeline:
		return c.createPipeline(op.ID, op.Pipeline)
	case driver.GPUOpDestroyPipeline:
		if p, ok := c.pipelines[op.ID]; ok {
			if p.vao != 0 {
				c.gl.DeleteVertexArray(p.vao)
			}
			if p.prog != 0 {
				c.gl.DeleteProgram(p.prog)
			}
			delete(c.pipelines, op.ID)
		}
	case driver.GPUOpCreateComputePipeline:
		return c.createComputePipeline(op.ID, op.ComputePipeline)
	case driver.GPUOpDestroyComputePipeline:
		if p, ok := c.computePipelines[op.ID]; ok {
			if p.prog != 0 {
				c.gl.DeleteProgram(p.prog)
			}
			delete(c.computePipelines, op.ID)
		}
	}
	return nil
}

var glZeroBytes [64 * 1024]byte

func glBufferTarget(usage driver.GPUBufferUsage) uint32 {
	switch {
	case usage&driver.GPUBufferUniform != 0:
		return gpuGLUniformBuffer
	case usage&driver.GPUBufferIndex != 0:
		return gpuGLElementArrayBuffer
	default:
		return gpuGLArrayBuffer
	}
}

func (c *glGPUContext) createBuffer(id driver.GPUID, desc *driver.GPUBufferDesc) *glGPUError {
	if desc == nil {
		return &glGPUError{code: driver.GPUErrorInvalidDescriptor, message: "nil buffer descriptor"}
	}
	if old, ok := c.buffers[id]; ok && old.glID != 0 {
		c.gl.DeleteBuffer(old.glID)
	}
	glID := c.gl.GenBuffer()
	target := glBufferTarget(desc.Usage)
	usageHint := uint32(gpuGLStaticDraw)
	if desc.Usage&(driver.GPUBufferCopyDst|driver.GPUBufferUniform|driver.GPUBufferStorage) != 0 {
		usageHint = gpuGLDynamicDraw
	}
	c.gl.BindBuffer(target, glID)
	size := int(desc.Size)
	if size == 0 {
		size = len(desc.Data)
	}
	allocSize := size
	// GLSL std140 rounds uniform block sizes up to a multiple of 16 bytes; pad uniform-only buffers so binding a smaller WGSL uniform struct never reads past the GL buffer.
	if desc.Usage&driver.GPUBufferUniform != 0 && desc.Usage&driver.GPUBufferStorage == 0 && allocSize > 0 {
		allocSize = max((allocSize+15)&^15, 16)
	}
	switch {
	case len(desc.Data) == allocSize:
		c.gl.BufferData(target, allocSize, desc.Data, usageHint)
	case allocSize <= len(glZeroBytes) && len(desc.Data) == 0:
		c.gl.BufferData(target, allocSize, glZeroBytes[:allocSize], usageHint)
	case allocSize != size && len(desc.Data) > 0 && allocSize <= len(glZeroBytes):
		padded := make([]byte, allocSize)
		copy(padded, desc.Data)
		c.gl.BufferData(target, allocSize, padded, usageHint)
	default:
		// OpenGL leaves glBufferData(..., NULL) uninitialized, whereas WebGPU/Metal/D3D11
		// guarantee zero-initialized buffers. Zero all unwritten bytes so newly allocated
		// buffers never expose stale VRAM contents.
		c.gl.BufferData(target, allocSize, nil, usageHint)
		off := 0
		if len(desc.Data) > 0 {
			c.gl.BufferSubData(target, 0, desc.Data)
			off = len(desc.Data)
		}
		for off < allocSize {
			n := min(allocSize-off, len(glZeroBytes))
			c.gl.BufferSubData(target, off, glZeroBytes[:n])
			off += n
		}
	}
	c.gl.BindBuffer(target, 0)
	c.buffers[id] = &glGPUBuffer{
		glID:      glID,
		size:      uint64(size),
		allocSize: uint64(allocSize),
		usage:     desc.Usage,
		target:    target,
	}
	return nil
}

func (c *glGPUContext) writeBuffer(id driver.GPUID, offset uint64, data []byte) *glGPUError {
	b, ok := c.buffers[id]
	if !ok {
		return &glGPUError{code: driver.GPUErrorInvalidDescriptor, message: fmt.Sprintf("unknown buffer %d", id)}
	}
	if len(data) == 0 {
		return nil
	}
	if offset+uint64(len(data)) > b.size {
		return &glGPUError{code: driver.GPUErrorInvalidDescriptor, message: fmt.Sprintf("buffer %d write out of range", id)}
	}
	c.flushComputeBarrier()
	c.gl.BindBuffer(b.target, b.glID)
	c.gl.BufferSubData(b.target, int(offset), data)
	c.gl.BindBuffer(b.target, 0)
	return nil
}

func glTextureTarget(dim driver.GPUTextureDimension) uint32 {
	switch dim {
	case driver.GPUDimCube:
		return gpuGLTextureCubeMap
	case driver.GPUDim2DArray:
		return gpuGLTexture2DArray
	case driver.GPUDim3D:
		return gpuGLTexture3D
	default:
		return gpuGLTexture2D
	}
}

func glTextureFormatInfo(f driver.GPUTextureFormat) (internalFmt int32, pixelFmt, pixelType uint32, bgraSwizzle, ok bool) {
	switch f {
	case driver.GPUFormatRGBA8Unorm:
		return gpuGLRGBA8, gpuGLRGBA, gpuGLUnsignedByte, false, true
	case driver.GPUFormatRGBA8UnormSRGB:
		return gpuGLSRGB8Alpha8, gpuGLRGBA, gpuGLUnsignedByte, false, true
	case driver.GPUFormatBGRA8Unorm:
		// Swizzle BGRA->RGBA on upload so OpenGL 3.3 Core and ES 3.0 behave identically.
		return gpuGLRGBA8, gpuGLRGBA, gpuGLUnsignedByte, true, true
	case driver.GPUFormatRG8Unorm:
		return gpuGLRG8, gpuGLRG, gpuGLUnsignedByte, false, true
	case driver.GPUFormatR8Unorm:
		return gpuGLR8, gpuGLRed, gpuGLUnsignedByte, false, true
	case driver.GPUFormatRGBA16Float:
		return gpuGLRGBA16F, gpuGLRGBA, gpuGLHalfFloat, false, true
	case driver.GPUFormatR16Unorm:
		return gpuGLR16, gpuGLRed, gpuGLUnsignedShort, false, true
	case driver.GPUFormatRG16Unorm:
		return gpuGLRG16, gpuGLRG, gpuGLUnsignedShort, false, true
	case driver.GPUFormatRGBA16Unorm:
		return gpuGLRGBA16, gpuGLRGBA, gpuGLUnsignedShort, false, true
	case driver.GPUFormatR16Float:
		return gpuGLR16F, gpuGLRed, gpuGLHalfFloat, false, true
	case driver.GPUFormatRG16Float:
		return gpuGLRG16F, gpuGLRG, gpuGLHalfFloat, false, true
	case driver.GPUFormatBGRA8UnormSRGB:
		return gpuGLSRGB8Alpha8, gpuGLRGBA, gpuGLUnsignedByte, true, true
	case driver.GPUFormatRGBA32Float:
		return gpuGLRGBA32F, gpuGLRGBA, gpuGLFloat, false, true
	case driver.GPUFormatR32Float:
		return gpuGLR32F, gpuGLRed, gpuGLFloat, false, true
	case driver.GPUFormatRG11B10Float:
		return gpuGLR11FG11FB10F, gpuGLRGB, gpuGLUnsignedInt10F11F, false, true
	case driver.GPUFormatRGB10A2Unorm:
		return gpuGLRGB10A2, gpuGLRGBA, gpuGLUnsignedInt2101010R, false, true
	case driver.GPUFormatBC1RGBAUnorm:
		return gpuGLCompressedDXT1, 0, 0, false, true
	case driver.GPUFormatBC1RGBAUnormSRGB:
		return gpuGLCompressedSDXT1, 0, 0, false, true
	case driver.GPUFormatBC3RGBAUnorm:
		return gpuGLCompressedDXT5, 0, 0, false, true
	case driver.GPUFormatBC3RGBAUnormSRGB:
		return gpuGLCompressedSDXT5, 0, 0, false, true
	case driver.GPUFormatBC4RUnorm:
		return gpuGLCompressedRGTC1, 0, 0, false, true
	case driver.GPUFormatBC5RGUnorm:
		return gpuGLCompressedRGTC2, 0, 0, false, true
	case driver.GPUFormatBC6HRGBUfloat:
		return gpuGLCompressedBPTCUF, 0, 0, false, true
	case driver.GPUFormatBC6HRGBFloat:
		return gpuGLCompressedBPTCSF, 0, 0, false, true
	case driver.GPUFormatBC7RGBAUnorm:
		return gpuGLCompressedBPTC, 0, 0, false, true
	case driver.GPUFormatBC7RGBAUnormSRGB:
		return gpuGLCompressedSBPTC, 0, 0, false, true
	case driver.GPUFormatETC2RGB8Unorm:
		return gpuGLCompressedETC2RGB, 0, 0, false, true
	case driver.GPUFormatETC2RGB8UnormSRGB:
		return gpuGLCompressedSETC2R, 0, 0, false, true
	case driver.GPUFormatETC2RGBA8Unorm:
		return gpuGLCompressedETC2A, 0, 0, false, true
	case driver.GPUFormatETC2RGBA8UnormSRGB:
		return gpuGLCompressedSETC2A, 0, 0, false, true
	case driver.GPUFormatEACR11Unorm:
		return gpuGLCompressedR11EAC, 0, 0, false, true
	case driver.GPUFormatEACRG11Unorm:
		return gpuGLCompressedRG11EAC, 0, 0, false, true
	case driver.GPUFormatASTC4x4Unorm:
		return gpuGLCompressedASTC4, 0, 0, false, true
	case driver.GPUFormatASTC4x4UnormSRGB:
		return gpuGLCompressedSASTC4, 0, 0, false, true
	case driver.GPUFormatDepth24Plus:
		return gpuGLDepthComponent24, gpuGLDepthComponent, gpuGLUnsignedInt, false, true
	case driver.GPUFormatDepth24PlusStencil8:
		return gpuGLDepth24Stencil8, gpuGLDepthStencil, gpuGLUnsignedInt248, false, true
	case driver.GPUFormatDepth32Float:
		return gpuGLDepthComponent32F, gpuGLDepthComponent, gpuGLFloat, false, true
	default:
		return 0, 0, 0, false, false
	}
}

func (c *glGPUContext) createTexture(id driver.GPUID, desc *driver.GPUTextureDesc) *glGPUError {
	if desc == nil {
		return &glGPUError{code: driver.GPUErrorInvalidDescriptor, message: "nil texture descriptor"}
	}
	internalFmt, pixelFmt, pixelType, _, ok := glTextureFormatInfo(desc.Format)
	if !ok {
		return &glGPUError{code: driver.GPUErrorInvalidDescriptor, message: fmt.Sprintf("unsupported texture format %d", desc.Format)}
	}
	samples := max(desc.SampleCount, 1)
	if samples > 1 {
		if !c.features.MSAA4x {
			return &glGPUError{code: driver.GPUErrorUnsupported, message: "4x MSAA textures are not supported on this device"}
		}
		if desc.Format.IsCompressed() {
			return &glGPUError{code: driver.GPUErrorInvalidDescriptor, message: "compressed textures cannot be multisampled"}
		}
		c.deleteTexture(id)
		rb := c.gl.GenRenderbuffer()
		c.gl.BindRenderbuffer(gpuGLRenderbuffer, rb)
		c.gl.RenderbufferStorageMultisample(gpuGLRenderbuffer, int32(samples), uint32(internalFmt), int32(desc.Width), int32(desc.Height))
		c.gl.BindRenderbuffer(gpuGLRenderbuffer, 0)
		c.textures[id] = &glGPUTexture{
			glID:        rb,
			isRB:        true,
			sampleCount: samples,
			target:      gpuGLRenderbuffer,
			dim:         desc.Dimension,
			format:      desc.Format,
			width:       desc.Width,
			height:      desc.Height,
			depth:       1,
			layers:      1,
			mipLevels:   1,
		}
		return nil
	}
	c.deleteTexture(id)
	glID := c.gl.GenTexture()
	target := glTextureTarget(desc.Dimension)
	mipLevels := max(desc.MipLevels, 1)
	layers := desc.Layers
	if layers == 0 {
		if desc.Dimension == driver.GPUDimCube {
			layers = 6
		} else {
			layers = 1
		}
	}
	depth := max(desc.Depth, 1)
	c.gl.BindTexture(target, glID)
	c.gl.TexParameteri(target, gpuGLTextureBaseLevel, 0)
	c.gl.TexParameteri(target, gpuGLTextureMaxLevel, int32(mipLevels-1))
	c.gl.TexParameteri(target, gpuGLTextureMinFilter, gpuGLNearest)
	c.gl.TexParameteri(target, gpuGLTextureMagFilter, gpuGLNearest)
	c.gl.TexParameteri(target, gpuGLTextureWrapS, gpuGLClampToEdge)
	c.gl.TexParameteri(target, gpuGLTextureWrapT, gpuGLClampToEdge)
	if desc.Dimension == driver.GPUDimCube || desc.Dimension == driver.GPUDim3D {
		c.gl.TexParameteri(target, gpuGLTextureWrapR, gpuGLClampToEdge)
	}
	compressed := desc.Format.IsCompressed()
	// OpenGL ES 3.1 requires immutable-format textures (glTexStorage2D / glTexStorage3D) for glBindImageTexture.
	storage := desc.Usage&driver.GPUTextureStorage != 0 && !compressed && c.compute != nil
	if storage && (desc.Dimension == driver.GPUDim2D || desc.Dimension == driver.GPUDimCube) {
		c.compute.TexStorage2D(target, int32(mipLevels), uint32(internalFmt), int32(desc.Width), int32(desc.Height))
	} else if storage && desc.Dimension == driver.GPUDim2DArray {
		c.compute.TexStorage3D(gpuGLTexture2DArray, int32(mipLevels), uint32(internalFmt), int32(desc.Width), int32(desc.Height), int32(layers))
	} else if storage && desc.Dimension == driver.GPUDim3D {
		c.compute.TexStorage3D(gpuGLTexture3D, int32(mipLevels), uint32(internalFmt), int32(desc.Width), int32(desc.Height), int32(depth))
	} else {
		for level := range mipLevels {
			w := max(desc.Width>>level, 1)
			h := max(desc.Height>>level, 1)
			if compressed {
				lvlSize := int32(desc.Format.ByteSize(w, h))
				switch desc.Dimension {
				case driver.GPUDimCube:
					for face := range uint32(6) {
						c.gl.CompressedTexImage2D(gpuGLTextureCubeMapPosX+face, int32(level), uint32(internalFmt), int32(w), int32(h), 0, lvlSize, nil)
					}
				case driver.GPUDim2DArray:
					c.gl.CompressedTexImage3D(gpuGLTexture2DArray, int32(level), uint32(internalFmt), int32(w), int32(h), int32(layers), 0, lvlSize*int32(layers), nil)
				default:
					c.gl.CompressedTexImage2D(gpuGLTexture2D, int32(level), uint32(internalFmt), int32(w), int32(h), 0, lvlSize, nil)
				}
				continue
			}
			switch desc.Dimension {
			case driver.GPUDimCube:
				for face := range uint32(6) {
					c.gl.TexImage2D(gpuGLTextureCubeMapPosX+face, int32(level), internalFmt, int32(w), int32(h), 0, pixelFmt, pixelType, nil)
				}
			case driver.GPUDim2DArray:
				c.gl.TexImage3D(gpuGLTexture2DArray, int32(level), internalFmt, int32(w), int32(h), int32(layers), 0, pixelFmt, pixelType, nil)
			case driver.GPUDim3D:
				d := max(depth>>level, 1)
				c.gl.TexImage3D(gpuGLTexture3D, int32(level), internalFmt, int32(w), int32(h), int32(d), 0, pixelFmt, pixelType, nil)
			default:
				c.gl.TexImage2D(gpuGLTexture2D, int32(level), internalFmt, int32(w), int32(h), 0, pixelFmt, pixelType, nil)
			}
		}
	}
	c.gl.BindTexture(target, 0)
	c.textures[id] = &glGPUTexture{
		glID:        glID,
		sampleCount: 1,
		target:      target,
		dim:         desc.Dimension,
		format:      desc.Format,
		internalFmt: uint32(internalFmt),
		usage:       desc.Usage,
		width:       desc.Width,
		height:      desc.Height,
		depth:       depth,
		layers:      layers,
		mipLevels:   mipLevels,
	}
	return nil
}

func prepareTextureUpload(data []byte, format driver.GPUTextureFormat, width, height uint32, layout driver.GPUDataLayout) ([]byte, int32) {
	if layout.Offset >= uint64(len(data)) {
		return nil, 0
	}
	src := data[layout.Offset:]
	bpp := format.BytesPerPixel()
	if bpp == 0 || width == 0 || height == 0 {
		return src, 0
	}
	tightRow := width * bpp
	rowStride := layout.BytesPerRow
	if rowStride == 0 {
		rowStride = tightRow
	}
	needsSwizzle := format.IsBGRA()
	if needsSwizzle || (rowStride != tightRow && rowStride%bpp != 0) {
		out := make([]byte, int(tightRow*height))
		for y := range height {
			sOff := int(y * rowStride)
			if sOff >= len(src) {
				break
			}
			n := min(int(tightRow), len(src)-sOff)
			dOff := int(y * tightRow)
			copy(out[dOff:dOff+n], src[sOff:sOff+n])
			if needsSwizzle {
				for x := 0; x+3 < n; x += 4 {
					out[dOff+x], out[dOff+x+2] = out[dOff+x+2], out[dOff+x]
				}
			}
		}
		return out, 0
	}
	if rowStride != tightRow {
		return src, int32(rowStride / bpp)
	}
	return src, 0
}

func prepareTextureUpload3D(src []byte, format driver.GPUTextureFormat, width, height, depth, rowStride, sliceRows uint32) ([]byte, int32, int32) {
	bpp := format.BytesPerPixel()
	if bpp == 0 || width == 0 || height == 0 || depth == 0 {
		return src, 0, 0
	}
	tightRow := width * bpp
	needsSwizzle := format.IsBGRA()
	if needsSwizzle || (rowStride != tightRow && rowStride%bpp != 0) {
		sliceStride := int(rowStride * sliceRows)
		tightSlice := int(tightRow * height)
		out := make([]byte, tightSlice*int(depth))
		for z := range depth {
			zSrc := int(z) * sliceStride
			zDst := int(z) * tightSlice
			for y := range height {
				sOff := zSrc + int(y*rowStride)
				if sOff >= len(src) {
					break
				}
				n := min(int(tightRow), len(src)-sOff)
				dOff := zDst + int(y*tightRow)
				copy(out[dOff:dOff+n], src[sOff:sOff+n])
				if needsSwizzle {
					for x := 0; x+3 < n; x += 4 {
						out[dOff+x], out[dOff+x+2] = out[dOff+x+2], out[dOff+x]
					}
				}
			}
		}
		return out, 0, 0
	}
	var rowLen, imgHeight int32
	if rowStride != tightRow {
		rowLen = int32(rowStride / bpp)
	}
	if sliceRows != height {
		imgHeight = int32(sliceRows)
	}
	return src, rowLen, imgHeight
}

func (c *glGPUContext) writeTexture(id driver.GPUID, dst driver.GPUTextureCopy, data []byte, layout driver.GPUDataLayout) *glGPUError {
	t, ok := c.textures[id]
	if !ok {
		return &glGPUError{code: driver.GPUErrorInvalidDescriptor, message: fmt.Sprintf("unknown texture %d", id)}
	}
	if t.isRB {
		return &glGPUError{code: driver.GPUErrorInvalidDescriptor, message: fmt.Sprintf("texture %d is multisampled and cannot be written", id)}
	}
	if t.imported {
		return &glGPUError{code: driver.GPUErrorInvalidDescriptor, message: fmt.Sprintf("texture %d is imported and cannot be written", id)}
	}
	internalFmt, pixelFmt, pixelType, _, ok := glTextureFormatInfo(t.format)
	if !ok {
		return &glGPUError{code: driver.GPUErrorInvalidDescriptor, message: fmt.Sprintf("unsupported texture format %d", t.format)}
	}
	mipW := max(t.width>>dst.MipLevel, 1)
	mipH := max(t.height>>dst.MipLevel, 1)
	if dst.OriginX >= mipW || dst.OriginY >= mipH {
		return nil
	}
	if t.format.IsCompressed() {
		if layout.Offset >= uint64(len(data)) {
			return nil
		}
		src := data[layout.Offset:]
		bw, bh := t.format.BlockSize()
		bpb := t.format.BytesPerBlock()
		if bw == 0 || bh == 0 || bpb == 0 {
			return nil
		}
		uploadW := mipW - dst.OriginX
		uploadH := mipH - dst.OriginY
		if layout.RowsPerImage > 0 && layout.RowsPerImage*bh < uploadH {
			uploadH = layout.RowsPerImage * bh
		}
		blocksX := (uploadW + bw - 1) / bw
		bpr := layout.BytesPerRow
		if bpr == 0 {
			bpr = blocksX * bpb
		} else if bpr < blocksX*bpb {
			blocksX = bpr / bpb
			uploadW = min(blocksX*bw, uploadW)
		}
		minRow := blocksX * bpb
		if blocksX == 0 || uint64(len(src)) < uint64(minRow) {
			return nil
		}
		maxBlocksY := (uploadH + bh - 1) / bh
		availBlocksY := min(uint32((uint64(len(src))-uint64(minRow))/uint64(bpr))+1, maxBlocksY)
		if availBlocksY == 0 {
			return nil
		}
		uploadH = min(availBlocksY*bh, uploadH)
		packed, err := driver.PackCompressedBlocks(t.format, uploadW, uploadH, driver.GPUDataLayout{BytesPerRow: bpr}, src)
		if err != nil || len(packed) == 0 {
			return nil
		}
		c.flushComputeBarrier()
		c.gl.BindTexture(t.target, t.glID)
		c.compressedSubImage(t, dst, uploadW, uploadH, uint32(internalFmt), packed)
		c.gl.BindTexture(t.target, 0)
		return nil
	}
	uploadW := mipW - dst.OriginX
	uploadH := mipH - dst.OriginY
	if bpp := t.format.BytesPerPixel(); bpp > 0 && layout.BytesPerRow >= bpp {
		if w := layout.BytesPerRow / bpp; w < uploadW {
			uploadW = w
		}
	}
	if layout.RowsPerImage > 0 && layout.RowsPerImage < uploadH {
		uploadH = layout.RowsPerImage
	}
	if t.dim == driver.GPUDim3D {
		mipD := max(max(t.depth, 1)>>dst.MipLevel, 1)
		if dst.OriginZ >= mipD || layout.Offset >= uint64(len(data)) {
			return nil
		}
		bpp := t.format.BytesPerPixel()
		if bpp == 0 {
			return nil
		}
		src := data[layout.Offset:]
		rowStride := layout.BytesPerRow
		if rowStride == 0 {
			rowStride = uploadW * bpp
		}
		sliceRows := uploadH
		if layout.RowsPerImage > 0 {
			sliceRows = layout.RowsPerImage
		}
		sliceStride := uint64(rowStride) * uint64(max(sliceRows, 1))
		minSlice := uint64(uploadH-1)*uint64(rowStride) + uint64(uploadW*bpp)
		if sliceStride == 0 || uint64(len(src)) < minSlice {
			return nil
		}
		uploadD := min(mipD-dst.OriginZ, uint32((uint64(len(src))-minSlice)/sliceStride)+1)
		if uploadD == 0 {
			return nil
		}
		pixels, rowLen, imgHeight := prepareTextureUpload3D(src, t.format, uploadW, uploadH, uploadD, rowStride, sliceRows)
		if len(pixels) == 0 {
			return nil
		}
		c.flushComputeBarrier()
		c.gl.BindTexture(t.target, t.glID)
		c.gl.PixelStorei(gpuGLUnpackAlignment, 1)
		c.gl.PixelStorei(gpuGLUnpackRowLength, rowLen)
		c.gl.PixelStorei(gpuGLUnpackImageHeight, imgHeight)
		c.gl.TexSubImage3D(gpuGLTexture3D, int32(dst.MipLevel), int32(dst.OriginX), int32(dst.OriginY), int32(dst.OriginZ), int32(uploadW), int32(uploadH), int32(uploadD), pixelFmt, pixelType, pixels)
		if rowLen != 0 {
			c.gl.PixelStorei(gpuGLUnpackRowLength, 0)
		}
		if imgHeight != 0 {
			c.gl.PixelStorei(gpuGLUnpackImageHeight, 0)
		}
		c.gl.BindTexture(t.target, 0)
		return nil
	}
	pixels, rowLen := prepareTextureUpload(data, t.format, uploadW, uploadH, layout)
	if len(pixels) == 0 {
		return nil
	}
	c.flushComputeBarrier()
	c.gl.BindTexture(t.target, t.glID)
	c.gl.PixelStorei(gpuGLUnpackAlignment, 1)
	c.gl.PixelStorei(gpuGLUnpackRowLength, rowLen)
	switch t.dim {
	case driver.GPUDimCube:
		face := dst.ArrayLayer % 6
		c.gl.TexSubImage2D(gpuGLTextureCubeMapPosX+face, int32(dst.MipLevel), int32(dst.OriginX), int32(dst.OriginY), int32(uploadW), int32(uploadH), pixelFmt, pixelType, pixels)
	case driver.GPUDim2DArray:
		c.gl.TexSubImage3D(gpuGLTexture2DArray, int32(dst.MipLevel), int32(dst.OriginX), int32(dst.OriginY), int32(dst.ArrayLayer), int32(uploadW), int32(uploadH), 1, pixelFmt, pixelType, pixels)
	default:
		c.gl.TexSubImage2D(gpuGLTexture2D, int32(dst.MipLevel), int32(dst.OriginX), int32(dst.OriginY), int32(uploadW), int32(uploadH), pixelFmt, pixelType, pixels)
	}
	if rowLen != 0 {
		c.gl.PixelStorei(gpuGLUnpackRowLength, 0)
	}
	c.gl.BindTexture(t.target, 0)
	return nil
}

func gpuGLMinFilterMode(minF, mipF driver.GPUFilterMode) int32 {
	if minF == driver.GPUFilterLinear {
		if mipF == driver.GPUFilterLinear {
			return gpuGLLinearMipmapLinear
		}
		return gpuGLLinearMipmapNearest
	}
	if mipF == driver.GPUFilterLinear {
		return gpuGLNearestMipmapLinear
	}
	return gpuGLNearestMipmapNearest
}

func gpuGLMagFilterMode(magF driver.GPUFilterMode) int32 {
	if magF == driver.GPUFilterLinear {
		return gpuGLLinear
	}
	return gpuGLNearest
}

func glAddressMode(a driver.GPUAddressMode) int32 {
	switch a {
	case driver.GPUAddressRepeat:
		return gpuGLRepeat
	case driver.GPUAddressMirrorRepeat:
		return gpuGLMirroredRepeat
	default:
		return gpuGLClampToEdge
	}
}

func glCompareFunc(f driver.GPUCompareFunc) uint32 {
	switch f {
	case driver.GPUCompareNever:
		return gpuGLNever
	case driver.GPUCompareLess:
		return gpuGLLess
	case driver.GPUCompareEqual:
		return gpuGLEqual
	case driver.GPUCompareLessEqual:
		return gpuGLLEqual
	case driver.GPUCompareGreater:
		return gpuGLGreater
	case driver.GPUCompareNotEqual:
		return gpuGLNotEqual
	case driver.GPUCompareGreaterEqual:
		return gpuGLGEqual
	default:
		return gpuGLAlways
	}
}

func (c *glGPUContext) createSampler(id driver.GPUID, desc *driver.GPUSamplerDesc) *glGPUError {
	if desc == nil {
		return &glGPUError{code: driver.GPUErrorInvalidDescriptor, message: "nil sampler descriptor"}
	}
	if old, ok := c.samplers[id]; ok && old.glID != 0 {
		c.gl.DeleteSampler(old.glID)
	}
	glID := c.gl.GenSampler()
	c.gl.SamplerParameteri(glID, gpuGLTextureMinFilter, gpuGLMinFilterMode(desc.MinFilter, desc.MipmapFilter))
	c.gl.SamplerParameteri(glID, gpuGLTextureMagFilter, gpuGLMagFilterMode(desc.MagFilter))
	c.gl.SamplerParameteri(glID, gpuGLTextureWrapS, glAddressMode(desc.AddressU))
	c.gl.SamplerParameteri(glID, gpuGLTextureWrapT, glAddressMode(desc.AddressV))
	c.gl.SamplerParameteri(glID, gpuGLTextureWrapR, glAddressMode(desc.AddressW))
	if desc.Compare != driver.GPUCompareUndefined {
		c.gl.SamplerParameteri(glID, gpuGLTextureCompareMode, gpuGLCompareRefToTexture)
		c.gl.SamplerParameteri(glID, gpuGLTextureCompareFunc, int32(glCompareFunc(desc.Compare)))
	} else {
		c.gl.SamplerParameteri(glID, gpuGLTextureCompareMode, gpuGLNone)
	}
	if desc.MaxAnisotropy > 1 && c.features.Anisotropy {
		c.gl.SamplerParameterf(glID, gpuGLTextureMaxAnisotropy, float32(desc.MaxAnisotropy))
	}
	c.samplers[id] = &glGPUSampler{glID: glID, desc: *desc}
	return nil
}

// glslCompilePipeline wraps glsl.CompilePipeline so unit tests can count IR translations and assert zero calls on warm CachedArtifacts hits.
var glslCompilePipeline = glsl.CompilePipeline

// compiledGLSLFromArtifacts reconstructs glsl.PipelineSource directly from desc.CachedArtifacts without invoking glsl.CompilePipeline.
func compiledGLSLFromArtifacts(desc *driver.GPUPipelineDesc, version glsl.GLSLVersion) (glsl.PipelineSource, bool) {
	if desc == nil || desc.CachedArtifacts == nil {
		return glsl.PipelineSource{}, false
	}
	// Cached artifacts are translated with default fast math; PreciseMath on GLSL 4.30 needs the precise qualifier.
	if desc.PreciseMath && version == glsl.GLSLVersion430 {
		return glsl.PipelineSource{}, false
	}
	art := desc.CachedArtifacts
	var (
		vsSrc, fsSrc string
		ubs          []driver.GPUPipelineUniformBlock
		sbs          []driver.GPUPipelineStorageBuffer
		sis          []driver.GPUPipelineStorageImage
		sps          []driver.GPUPipelineSamplerPair
		wantHeader   string
	)
	switch version {
	case glsl.GLSLVersionES310:
		vsSrc = art.GLESVertexSource
		fsSrc = art.GLESFragmentSource
		ubs = art.GLESUniformBlocks
		sbs = art.GLESStorageBuffers
		sis = art.GLESStorageImages
		sps = art.GLESSamplerPairs
		wantHeader = "#version 310 es"
	case glsl.GLSLVersionES300:
		vsSrc = art.GLESVertexSource
		fsSrc = art.GLESFragmentSource
		ubs = art.GLESUniformBlocks
		sbs = art.GLESStorageBuffers
		sis = art.GLESStorageImages
		sps = art.GLESSamplerPairs
		wantHeader = "#version 300 es"
	case glsl.GLSLVersion430:
		vsSrc = art.GLSLVertexSource
		fsSrc = art.GLSLFragmentSource
		ubs = art.GLSLUniformBlocks
		sbs = art.GLSLStorageBuffers
		sis = art.GLSLStorageImages
		sps = art.GLSLSamplerPairs
		wantHeader = "#version 430 core"
	default:
		vsSrc = art.GLSLVertexSource
		fsSrc = art.GLSLFragmentSource
		ubs = art.GLSLUniformBlocks
		sbs = art.GLSLStorageBuffers
		sis = art.GLSLStorageImages
		sps = art.GLSLSamplerPairs
		wantHeader = "#version 330 core"
	}
	if vsSrc == "" || !strings.HasPrefix(vsSrc, wantHeader) {
		return glsl.PipelineSource{}, false
	}
	wantFrag := desc.Fragment.IR != nil || (desc.Vertex.IR == nil && fsSrc != "")
	if wantFrag && (fsSrc == "" || !strings.HasPrefix(fsSrc, wantHeader)) {
		return glsl.PipelineSource{}, false
	}
	if (programUsesStorage(desc.Vertex.IR) || programUsesStorage(desc.Fragment.IR)) && len(sbs) == 0 && len(sis) == 0 {
		return glsl.PipelineSource{}, false
	}
	out := glsl.PipelineSource{
		VertexSource: vsSrc,
	}
	if wantFrag {
		out.FragmentSource = fsSrc
	}
	if len(ubs) > 0 {
		out.UniformBlocks = make([]glsl.UniformBlockSlot, len(ubs))
		for i, u := range ubs {
			out.UniformBlocks[i] = glsl.UniformBlockSlot{
				Group:     u.Group,
				Binding:   u.Binding,
				BlockName: u.BlockName,
				Slot:      u.Slot,
			}
		}
	}
	if len(sbs) > 0 {
		out.StorageBuffers = make([]glsl.StorageBufferSlot, len(sbs))
		for i, sb := range sbs {
			out.StorageBuffers[i] = glsl.StorageBufferSlot{
				Group:     sb.Group,
				Binding:   sb.Binding,
				BlockName: sb.BlockName,
				Slot:      sb.Slot,
				ReadOnly:  sb.ReadOnly,
			}
		}
	}
	if len(sis) > 0 {
		out.StorageImages = make([]glsl.StorageImageSlot, len(sis))
		for i, si := range sis {
			out.StorageImages[i] = glsl.StorageImageSlot{
				Group:   si.Group,
				Binding: si.Binding,
				Name:    si.Name,
				Slot:    si.Slot,
				Access:  shaderir.StorageAccess(si.Access),
			}
		}
	}
	if len(sps) > 0 {
		out.SamplerPairs = make([]glsl.SamplerPair, len(sps))
		for i, sp := range sps {
			out.SamplerPairs[i] = glsl.SamplerPair{
				Name:           sp.Name,
				Unit:           sp.Unit,
				TextureGroup:   sp.TextureGroup,
				TextureBinding: sp.TextureBinding,
				SamplerGroup:   sp.SamplerGroup,
				SamplerBinding: sp.SamplerBinding,
				HasSampler:     sp.HasSampler,
				TextureType:    shaderir.BasicType(sp.TextureType),
				Comparison:     sp.Comparison,
			}
		}
	}
	return out, true
}

// compilePipelineGLSL emits GLSL 3.30/4.30 Core or GLSL ES 3.00/3.10 sources and binding tables from desc, bypassing IR translation whenever desc.CachedArtifacts carries valid sources for version.
func compilePipelineGLSL(desc *driver.GPUPipelineDesc, version glsl.GLSLVersion) (glsl.PipelineSource, error) {
	if compiled, ok := compiledGLSLFromArtifacts(desc, version); ok {
		return compiled, nil
	}
	if desc == nil || desc.Vertex.IR == nil {
		return glsl.PipelineSource{}, fmt.Errorf("pipeline missing vertex shader IR")
	}
	compileOne := func(ir *shaderir.Program) (glsl.PipelineSource, error) {
		if desc.PreciseMath && version == glsl.GLSLVersion430 {
			return glsl.CompilePipelineWithOptions(ir, version, glsl.PipelineOptions{PreciseMath: true})
		}
		return glslCompilePipeline(ir, version)
	}
	if desc.Fragment.IR == nil || desc.Fragment.IR == desc.Vertex.IR {
		return compileOne(desc.Vertex.IR)
	}
	vs, err := compileOne(desc.Vertex.IR)
	if err != nil {
		return glsl.PipelineSource{}, err
	}
	fs, err := compileOne(desc.Fragment.IR)
	if err != nil {
		return glsl.PipelineSource{}, err
	}
	out := glsl.PipelineSource{
		VertexSource:   vs.VertexSource,
		FragmentSource: fs.FragmentSource,
	}
	seenUB := map[string]bool{}
	var nextSlot uint32
	for _, ub := range append(slices.Clone(vs.UniformBlocks), fs.UniformBlocks...) {
		if seenUB[ub.BlockName] {
			continue
		}
		seenUB[ub.BlockName] = true
		ub.Slot = nextSlot
		nextSlot++
		out.UniformBlocks = append(out.UniformBlocks, ub)
	}
	seenSP := map[string]bool{}
	var nextUnit uint32
	for _, sp := range append(slices.Clone(vs.SamplerPairs), fs.SamplerPairs...) {
		if seenSP[sp.Name] {
			continue
		}
		seenSP[sp.Name] = true
		sp.Unit = nextUnit
		nextUnit++
		out.SamplerPairs = append(out.SamplerPairs, sp)
	}
	seenSB := map[string]bool{}
	for _, sb := range append(slices.Clone(vs.StorageBuffers), fs.StorageBuffers...) {
		key := fmt.Sprintf("%d:%d:%s", sb.Group, sb.Binding, sb.BlockName)
		if seenSB[key] {
			continue
		}
		seenSB[key] = true
		out.StorageBuffers = append(out.StorageBuffers, sb)
	}
	seenSI := map[string]bool{}
	for _, si := range append(slices.Clone(vs.StorageImages), fs.StorageImages...) {
		key := fmt.Sprintf("%d:%d:%s", si.Group, si.Binding, si.Name)
		if seenSI[key] {
			continue
		}
		seenSI[key] = true
		out.StorageImages = append(out.StorageImages, si)
	}
	return out, nil
}

func (c *glGPUContext) createPipeline(id driver.GPUID, desc *driver.GPUPipelineDesc) *glGPUError {
	if desc == nil {
		return &glGPUError{code: driver.GPUErrorInvalidDescriptor, message: "nil pipeline descriptor"}
	}
	if desc.SampleCount > 1 && !c.features.MSAA4x {
		return &glGPUError{code: driver.GPUErrorUnsupported, message: "4x MSAA pipelines are not supported on this device"}
	}
	needsComputeGLSL := programUsesStorage(desc.Vertex.IR) || programUsesStorage(desc.Fragment.IR)
	if needsComputeGLSL && (!c.features.StorageBuffers || c.compute == nil) {
		return &glGPUError{code: driver.GPUErrorUnsupported, message: "storage bindings in render pipelines require OpenGL 4.3 or OpenGL ES 3.1"}
	}
	ver := glsl.GLSLVersionDefault
	binBackend := "gl_progbin"
	if c.es {
		ver = glsl.GLSLVersionES300
		binBackend = "gles_progbin"
		if needsComputeGLSL {
			ver = glsl.GLSLVersionES310
			binBackend = "gles310_progbin"
		}
	} else if needsComputeGLSL || (desc.PreciseMath && c.features.Compute) {
		ver = glsl.GLSLVersion430
		binBackend = "gl430_progbin"
	}
	compiled, err := compilePipelineGLSL(desc, ver)
	if err != nil {
		return &glGPUError{code: driver.GPUErrorShaderCompile, message: err.Error()}
	}
	if compiled.VertexSource == "" {
		return &glGPUError{code: driver.GPUErrorShaderCompile, message: "empty vertex shader source"}
	}

	blobCache := desc.BlobCache
	blobKey := desc.CacheKey
	if (blobCache == nil || blobKey == "") && c.defaultBlobCache != nil {
		blobCache = c.defaultBlobCache
		blobKey = sourceBlobCacheKey(binBackend, compiled.VertexSource, compiled.FragmentSource)
	}
	var (
		prog         uint32
		binAPI       glProgramBinaryAPI
		canProgBin   bool
		loadedBinary bool
	)
	if blobCache != nil && blobKey != "" {
		if api, ok := c.gl.(glProgramBinaryAPI); ok && api.SupportsProgramBinary() {
			binAPI = api
			canProgBin = true
			if raw, hit := blobCache.GetBackendBlob(blobKey, binBackend); hit && len(raw) > 4 {
				binFmt := binary.LittleEndian.Uint32(raw[:4])
				cand := c.gl.CreateProgram()
				binAPI.ProgramBinary(cand, binFmt, raw[4:])
				if c.gl.GetProgramiv(cand, gpuGLLinkStatus) != 0 {
					prog = cand
					loadedBinary = true
				} else {
					c.gl.DeleteProgram(cand)
				}
			}
		}
	}

	if prog == 0 {
		fragSrc := compiled.FragmentSource
		if fragSrc == "" {
			// Depth-only pass fallback fragment shader.
			switch ver {
			case glsl.GLSLVersionES310:
				fragSrc = "#version 310 es\nprecision highp float;\nvoid main() {}\n"
			case glsl.GLSLVersionES300:
				fragSrc = "#version 300 es\nprecision highp float;\nvoid main() {}\n"
			case glsl.GLSLVersion430:
				fragSrc = "#version 430 core\nvoid main() {}\n"
			default:
				fragSrc = "#version 330 core\nvoid main() {}\n"
			}
		}

		compileStage := func(kind uint32, src string) (uint32, string) {
			sh := c.gl.CreateShader(kind)
			c.gl.ShaderSource(sh, src)
			c.gl.CompileShader(sh)
			if c.gl.GetShaderiv(sh, gpuGLCompileStatus) == 0 {
				info := c.gl.GetShaderInfoLog(sh)
				c.gl.DeleteShader(sh)
				return 0, info
			}
			return sh, ""
		}

		vs, vsErr := compileStage(gpuGLVertexShader, compiled.VertexSource)
		if vs == 0 {
			return &glGPUError{code: driver.GPUErrorShaderCompile, message: fmt.Sprintf("vertex shader compile failed: %s", vsErr)}
		}
		fs, fsErr := compileStage(gpuGLFragmentShader, fragSrc)
		if fs == 0 {
			c.gl.DeleteShader(vs)
			return &glGPUError{code: driver.GPUErrorShaderCompile, message: fmt.Sprintf("fragment shader compile failed: %s", fsErr)}
		}

		prog = c.gl.CreateProgram()
		if canProgBin {
			binAPI.ProgramBinaryHint(prog)
		}
		c.gl.AttachShader(prog, vs)
		c.gl.AttachShader(prog, fs)
		c.gl.LinkProgram(prog)
		c.gl.DeleteShader(vs)
		c.gl.DeleteShader(fs)
		if c.gl.GetProgramiv(prog, gpuGLLinkStatus) == 0 {
			info := c.gl.GetProgramInfoLog(prog)
			c.gl.DeleteProgram(prog)
			return &glGPUError{code: driver.GPUErrorShaderCompile, message: fmt.Sprintf("program link failed: %s", info)}
		}
		if canProgBin && !loadedBinary {
			if binFmt, data, ok := binAPI.GetProgramBinary(prog); ok && len(data) > 0 {
				payload := make([]byte, 4+len(data))
				binary.LittleEndian.PutUint32(payload[:4], binFmt)
				copy(payload[4:], data)
				_ = blobCache.PutBackendBlob(blobKey, binBackend, payload)
			}
		}
	}

	// Bind uniform block indices to flattened slots and combined sampler uniforms to texture units.
	c.gl.UseProgram(prog)
	for _, ub := range compiled.UniformBlocks {
		if idx := c.gl.GetUniformBlockIndex(prog, ub.BlockName); idx != gpuGLInvalidIndex {
			c.gl.UniformBlockBinding(prog, idx, ub.Slot)
		}
	}
	for _, sp := range compiled.SamplerPairs {
		if loc := c.gl.GetUniformLocation(prog, sp.Name); loc >= 0 {
			c.gl.Uniform1i(loc, int32(sp.Unit))
		}
	}
	c.gl.UseProgram(0)

	if old, exists := c.pipelines[id]; exists {
		if old.vao != 0 {
			c.gl.DeleteVertexArray(old.vao)
		}
		if old.prog != 0 {
			c.gl.DeleteProgram(old.prog)
		}
	}

	vao := c.gl.GenVertexArray()
	blocks := make([]glUniformBlockSlot, len(compiled.UniformBlocks))
	for i, b := range compiled.UniformBlocks {
		blocks[i] = glUniformBlockSlot{b.Group, b.Binding, b.BlockName, b.Slot}
	}
	ssbos := make([]glStorageBufferSlot, len(compiled.StorageBuffers))
	for i, sb := range compiled.StorageBuffers {
		ssbos[i] = glStorageBufferSlot{sb.Group, sb.Binding, sb.BlockName, sb.Slot, sb.ReadOnly}
	}
	imgs := make([]glStorageImageSlot, len(compiled.StorageImages))
	for i, si := range compiled.StorageImages {
		imgs[i] = glStorageImageSlot{si.Group, si.Binding, si.Name, si.Slot, si.Access}
	}
	pairs := make([]glSamplerPair, len(compiled.SamplerPairs))
	for i, sp := range compiled.SamplerPairs {
		pairs[i] = glSamplerPair{sp.Name, sp.Unit, sp.TextureGroup, sp.TextureBinding, sp.SamplerGroup, sp.SamplerBinding, sp.HasSampler}
	}
	c.pipelines[id] = &glGPUPipeline{
		prog:           prog,
		vao:            vao,
		rowsLoc:        c.gl.GetUniformLocation(prog, glsl.RowsUniform),
		desc:           *desc,
		uniformBlocks:  blocks,
		storageBuffers: ssbos,
		storageImages:  imgs,
		samplerPairs:   pairs,
	}
	return nil
}

func (c *glGPUContext) ensureFBO(fbo *uint32) uint32 {
	if *fbo == 0 {
		*fbo = c.gl.GenFramebuffer()
	}
	return *fbo
}

func (c *glGPUContext) attachTextureToFBO(target, attachment uint32, t *glGPUTexture, mipLevel, arrayLayer uint32) {
	if t.isRB {
		// Detach first: NVIDIA's driver calls the framebuffer incomplete when a renderbuffer replaces a texture's level above 0.
		c.gl.FramebufferTexture2D(target, attachment, gpuGLTexture2D, 0, 0)
		c.gl.FramebufferRenderbuffer(target, attachment, gpuGLRenderbuffer, t.glID)
		return
	}
	switch t.dim {
	case driver.GPUDimCube:
		c.gl.FramebufferTexture2D(target, attachment, gpuGLTextureCubeMapPosX+(arrayLayer%6), t.glID, int32(mipLevel))
	case driver.GPUDim2DArray, driver.GPUDim3D:
		c.gl.FramebufferTextureLayer(target, attachment, t.glID, int32(mipLevel), int32(arrayLayer))
	default:
		c.gl.FramebufferTexture2D(target, attachment, gpuGLTexture2D, t.glID, int32(mipLevel))
	}
}

func (c *glGPUContext) execCopy(op driver.GPUCopyOp, defaultFBO uint32) *glGPUError {
	c.flushComputeBarrier()
	switch op.Kind {
	case driver.GPUCopyBufferToBuffer:
		src, okS := c.buffers[op.SrcID]
		dst, okD := c.buffers[op.DstID]
		if !okS || !okD {
			return &glGPUError{code: driver.GPUErrorInvalidDescriptor, message: "copy buffer: unknown buffer"}
		}
		if op.Size == 0 || op.SrcOffset+op.Size > src.size || op.DstOffset+op.Size > dst.size {
			return &glGPUError{code: driver.GPUErrorInvalidDescriptor, message: "copy buffer: range out of bounds"}
		}
		c.gl.BindBuffer(gpuGLCopyReadBuffer, src.glID)
		c.gl.BindBuffer(gpuGLCopyWriteBuffer, dst.glID)
		c.gl.CopyBufferSubData(gpuGLCopyReadBuffer, gpuGLCopyWriteBuffer, int(op.SrcOffset), int(op.DstOffset), int(op.Size))
		c.gl.BindBuffer(gpuGLCopyReadBuffer, 0)
		c.gl.BindBuffer(gpuGLCopyWriteBuffer, 0)

	case driver.GPUCopyBufferToTexture:
		src, okS := c.buffers[op.SrcID]
		dst, okD := c.textures[op.DstID]
		if !okS || !okD {
			return &glGPUError{code: driver.GPUErrorInvalidDescriptor, message: "copy buffer to texture: unknown resource"}
		}
		if dst.isRB {
			return &glGPUError{code: driver.GPUErrorInvalidDescriptor, message: "copy buffer to texture: cannot copy into multisampled texture"}
		}
		_, pixelFmt, pixelType, bgra, ok := glTextureFormatInfo(dst.format)
		if !ok {
			return &glGPUError{code: driver.GPUErrorInvalidDescriptor, message: "copy buffer to texture: unsupported format"}
		}
		if dst.format.IsCompressed() {
			return c.copyBufferToCompressed(src, dst, op)
		}
		srcID, srcOffset := src.glID, uintptr(op.SrcLayout.Offset)
		switch {
		case bgra && !c.es:
			pixelFmt = gpuGLBGRA
		case bgra:
			// OpenGL ES reads no BGRA pixels into an RGBA8 texture, so they are reordered in a buffer of their own.
			swapped, err := c.swapBufferRB(src, dst.format, op)
			if err != nil {
				return err
			}
			defer c.gl.DeleteBuffer(swapped)
			srcID, srcOffset = swapped, 0
		}
		bpp := dst.format.BytesPerPixel()
		var rowLen int32
		if bpp > 0 && op.SrcLayout.BytesPerRow > 0 {
			rowLen = int32(op.SrcLayout.BytesPerRow / bpp)
		}
		c.gl.BindBuffer(gpuGLPixelUnpackBuffer, srcID)
		c.gl.BindTexture(dst.target, dst.glID)
		c.gl.PixelStorei(gpuGLUnpackAlignment, 1)
		c.gl.PixelStorei(gpuGLUnpackRowLength, rowLen)
		switch dst.dim {
		case driver.GPUDimCube:
			// OpenGL ES uploads a cube's faces one by one.
			image := uintptr(max(op.SrcLayout.BytesPerRow, op.Width*bpp)) * uintptr(max(op.SrcLayout.RowsPerImage, op.Height))
			for l := range max(op.Layers, 1) {
				c.gl.TexSubImage2DOffset(gpuGLTextureCubeMapPosX+(op.DstTex.ArrayLayer+l)%6, int32(op.DstTex.MipLevel), int32(op.DstTex.OriginX), int32(op.DstTex.OriginY), int32(op.Width), int32(op.Height), pixelFmt, pixelType, srcOffset+uintptr(l)*image)
			}
		case driver.GPUDim2DArray, driver.GPUDim3D:
			target, z := uint32(gpuGLTexture2DArray), op.DstTex.ArrayLayer
			if dst.dim == driver.GPUDim3D {
				target, z = gpuGLTexture3D, op.DstTex.OriginZ
			}
			imgH := int32(op.SrcLayout.RowsPerImage)
			if imgH != 0 {
				c.gl.PixelStorei(gpuGLUnpackImageHeight, imgH)
			}
			c.gl.TexSubImage3DOffset(target, int32(op.DstTex.MipLevel), int32(op.DstTex.OriginX), int32(op.DstTex.OriginY), int32(z), int32(op.Width), int32(op.Height), int32(max(op.Layers, 1)), pixelFmt, pixelType, srcOffset)
			if imgH != 0 {
				c.gl.PixelStorei(gpuGLUnpackImageHeight, 0)
			}
		default:
			c.gl.TexSubImage2DOffset(gpuGLTexture2D, int32(op.DstTex.MipLevel), int32(op.DstTex.OriginX), int32(op.DstTex.OriginY), int32(op.Width), int32(op.Height), pixelFmt, pixelType, srcOffset)
		}
		if rowLen != 0 {
			c.gl.PixelStorei(gpuGLUnpackRowLength, 0)
		}
		c.gl.BindTexture(dst.target, 0)
		c.gl.BindBuffer(gpuGLPixelUnpackBuffer, 0)

	case driver.GPUCopyTextureToTexture:
		src, okS := c.textures[op.SrcID]
		dst, okD := c.textures[op.DstID]
		if !okS || !okD {
			return &glGPUError{code: driver.GPUErrorInvalidDescriptor, message: "copy texture to texture: unknown texture"}
		}
		if src.format.IsCompressed() || dst.format.IsCompressed() {
			// A framebuffer takes no compressed texture, so a blit cannot copy one.
			copier, ok := c.gl.(glImageCopier)
			if !ok || !copier.SupportsCopyImage() {
				return &glGPUError{code: driver.GPUErrorUnsupported, message: "copy texture to texture: compressed textures need OpenGL 4.3 or OpenGL ES 3.2"}
			}
			copier.CopyImageSubData(src.glID, src.target, int32(op.SrcTex.MipLevel), int32(op.SrcTex.OriginX), int32(op.SrcTex.OriginY), int32(op.SrcTex.ArrayLayer),
				dst.glID, dst.target, int32(op.DstTex.MipLevel), int32(op.DstTex.OriginX), int32(op.DstTex.OriginY), int32(op.DstTex.ArrayLayer),
				int32(op.Width), int32(op.Height), int32(max(op.Layers, 1)))
			return nil
		}
		if src.sampleCount > 1 {
			// OpenGL ES blits into no multisampled framebuffer, and OpenGL blits a whole one as it is.
			if copier, ok := c.gl.(glImageCopier); ok && copier.SupportsCopyImage() {
				copier.CopyImageSubData(src.glID, src.target, 0, 0, 0, 0, dst.glID, dst.target, 0, 0, 0, 0, int32(op.Width), int32(op.Height), 1)
				return nil
			} else if c.es {
				return &glGPUError{code: driver.GPUErrorUnsupported, message: "copy texture to texture: multisampled textures need OpenGL ES 3.2"}
			}
		}
		rFBO := c.ensureFBO(&c.readFBO)
		dFBO := c.ensureFBO(&c.drawFBO)
		c.gl.Disable(gpuGLScissorTest)
		c.gl.BindFramebuffer(gpuGLReadFramebuffer, rFBO)
		c.gl.BindFramebuffer(gpuGLDrawFramebuffer, dFBO)
		attachment, mask := uint32(gpuGLColorAttachment0), uint32(gpuGLColorBufferBit)
		if src.format.IsDepthStencil() {
			attachment, mask = gpuGLDepthAttachment, gpuGLDepthBufferBit
			if src.format.HasStencil() {
				attachment, mask = gpuGLDepthStencilAttach, mask|gpuGLStencilBufferBit
			}
			// What an earlier copy left attached need not fit a depth buffer.
			c.gl.FramebufferTexture2D(gpuGLReadFramebuffer, gpuGLColorAttachment0, gpuGLTexture2D, 0, 0)
			c.gl.FramebufferTexture2D(gpuGLDrawFramebuffer, gpuGLColorAttachment0, gpuGLTexture2D, 0, 0)
			// A framebuffer that names a color attachment it lacks is incomplete before OpenGL 4.1.
			c.gl.ReadBuffer(gpuGLNone)
			c.gl.DrawBuffers([]uint32{gpuGLNone})
			defer func() {
				c.gl.BindFramebuffer(gpuGLReadFramebuffer, rFBO)
				c.gl.BindFramebuffer(gpuGLDrawFramebuffer, dFBO)
				c.gl.FramebufferTexture2D(gpuGLReadFramebuffer, attachment, gpuGLTexture2D, 0, 0)
				c.gl.FramebufferTexture2D(gpuGLDrawFramebuffer, attachment, gpuGLTexture2D, 0, 0)
				c.gl.ReadBuffer(gpuGLColorAttachment0)
				c.gl.DrawBuffers([]uint32{gpuGLColorAttachment0})
				c.gl.BindFramebuffer(gpuGLFramebuffer, defaultFBO)
			}()
		}
		layers := max(op.Layers, 1)
		for l := range layers {
			srcLayer := op.SrcTex.ArrayLayer + l
			if src.dim == driver.GPUDim3D {
				srcLayer = op.SrcTex.OriginZ + l
			}
			dstLayer := op.DstTex.ArrayLayer + l
			if dst.dim == driver.GPUDim3D {
				dstLayer = op.DstTex.OriginZ + l
			}
			c.attachTextureToFBO(gpuGLReadFramebuffer, attachment, src, op.SrcTex.MipLevel, srcLayer)
			c.attachTextureToFBO(gpuGLDrawFramebuffer, attachment, dst, op.DstTex.MipLevel, dstLayer)
			c.gl.BlitFramebuffer(
				int32(op.SrcTex.OriginX), int32(op.SrcTex.OriginY), int32(op.SrcTex.OriginX+op.Width), int32(op.SrcTex.OriginY+op.Height),
				int32(op.DstTex.OriginX), int32(op.DstTex.OriginY), int32(op.DstTex.OriginX+op.Width), int32(op.DstTex.OriginY+op.Height),
				mask, gpuGLNearest,
			)
		}
		c.gl.BindFramebuffer(gpuGLFramebuffer, defaultFBO)
	}
	return nil
}

// readCopySource reads the bytes op, a copy to a texture of format, takes from src, and returns how many are from one image to the next.
func (c *glGPUContext) readCopySource(src *glGPUBuffer, format driver.GPUTextureFormat, op driver.GPUCopyOp) ([]byte, uint64, *glGPUError) {
	mapper, ok := c.gl.(glBufferMapper)
	if !ok || op.SrcLayout.Offset >= src.size {
		return nil, 0, &glGPUError{code: driver.GPUErrorInvalidDescriptor, message: "copy buffer to texture: cannot read the buffer"}
	}
	bw, bh := format.BlockSize()
	image := uint64(max(op.SrcLayout.BytesPerRow, (op.Width+bw-1)/bw*format.BytesPerBlock())) * uint64(max(op.SrcLayout.RowsPerImage, (op.Height+bh-1)/bh))
	size := min(image*uint64(max(op.Layers, 1)), src.size-op.SrcLayout.Offset)
	c.gl.BindBuffer(gpuGLCopyReadBuffer, src.glID)
	data, ok := mapper.MapBufferRangeRead(gpuGLCopyReadBuffer, int(op.SrcLayout.Offset), int(size))
	c.gl.BindBuffer(gpuGLCopyReadBuffer, 0)
	if !ok {
		return nil, 0, &glGPUError{code: driver.GPUErrorFailed, message: "copy buffer to texture: OpenGL could not map the buffer"}
	}
	return data, image, nil
}

// copyBufferToCompressed uploads op's blocks through the CPU, as OpenGL ES and WebGL have no row length for compressed pixels.
func (c *glGPUContext) copyBufferToCompressed(src *glGPUBuffer, dst *glGPUTexture, op driver.GPUCopyOp) *glGPUError {
	data, image, glErr := c.readCopySource(src, dst.format, op)
	if glErr != nil {
		return glErr
	}
	internalFmt, _, _, _, _ := glTextureFormatInfo(dst.format)
	c.gl.BindTexture(dst.target, dst.glID)
	defer c.gl.BindTexture(dst.target, 0)
	for l := range max(op.Layers, 1) {
		packed, err := driver.PackCompressedBlocks(dst.format, op.Width, op.Height, driver.GPUDataLayout{Offset: uint64(l) * image, BytesPerRow: op.SrcLayout.BytesPerRow}, data)
		if err != nil {
			return &glGPUError{code: driver.GPUErrorInvalidDescriptor, message: "copy buffer to texture: " + err.Error()}
		}
		c.compressedSubImage(dst, driver.GPUTextureCopy{MipLevel: op.DstTex.MipLevel, ArrayLayer: op.DstTex.ArrayLayer + l, OriginX: op.DstTex.OriginX, OriginY: op.DstTex.OriginY}, op.Width, op.Height, uint32(internalFmt), packed)
	}
	return nil
}

// compressedSubImage uploads w by h texels of packed blocks into one image of t, which is bound.
func (c *glGPUContext) compressedSubImage(t *glGPUTexture, dst driver.GPUTextureCopy, w, h, internalFmt uint32, packed []byte) {
	switch t.dim {
	case driver.GPUDimCube:
		face := gpuGLTextureCubeMapPosX + min(dst.ArrayLayer, 5)
		c.gl.CompressedTexSubImage2D(face, int32(dst.MipLevel), int32(dst.OriginX), int32(dst.OriginY), int32(w), int32(h), internalFmt, int32(len(packed)), packed)
	case driver.GPUDim2DArray:
		c.gl.CompressedTexSubImage3D(gpuGLTexture2DArray, int32(dst.MipLevel), int32(dst.OriginX), int32(dst.OriginY), int32(dst.ArrayLayer), int32(w), int32(h), 1, internalFmt, int32(len(packed)), packed)
	default:
		c.gl.CompressedTexSubImage2D(gpuGLTexture2D, int32(dst.MipLevel), int32(dst.OriginX), int32(dst.OriginY), int32(w), int32(h), internalFmt, int32(len(packed)), packed)
	}
}

// swapBufferRB makes a buffer of the pixels op, a copy to a BGRA texture of format, reads from src, with red and blue swapped.
func (c *glGPUContext) swapBufferRB(src *glGPUBuffer, format driver.GPUTextureFormat, op driver.GPUCopyOp) (uint32, *glGPUError) {
	pixels, _, err := c.readCopySource(src, format, op)
	if err != nil {
		return 0, err
	}
	id := c.gl.GenBuffer()
	c.gl.BindBuffer(gpuGLPixelUnpackBuffer, id)
	c.gl.BufferData(gpuGLPixelUnpackBuffer, len(pixels), driver.GPUSwapRB(pixels), gpuGLStreamDraw)
	c.gl.BindBuffer(gpuGLPixelUnpackBuffer, 0)
	return id, nil
}

type glVertexFormatSpec struct {
	components int32
	glType     uint32
	normalized bool
	integer    bool
}

func glVertexFormatInfo(f driver.GPUVertexFormat) (glVertexFormatSpec, bool) {
	switch f {
	case driver.GPUVertexFloat32:
		return glVertexFormatSpec{1, gpuGLFloat, false, false}, true
	case driver.GPUVertexFloat32x2:
		return glVertexFormatSpec{2, gpuGLFloat, false, false}, true
	case driver.GPUVertexFloat32x3:
		return glVertexFormatSpec{3, gpuGLFloat, false, false}, true
	case driver.GPUVertexFloat32x4:
		return glVertexFormatSpec{4, gpuGLFloat, false, false}, true
	case driver.GPUVertexSint32:
		return glVertexFormatSpec{1, gpuGLInt, false, true}, true
	case driver.GPUVertexSint32x2:
		return glVertexFormatSpec{2, gpuGLInt, false, true}, true
	case driver.GPUVertexSint32x3:
		return glVertexFormatSpec{3, gpuGLInt, false, true}, true
	case driver.GPUVertexSint32x4:
		return glVertexFormatSpec{4, gpuGLInt, false, true}, true
	case driver.GPUVertexUint32:
		return glVertexFormatSpec{1, gpuGLUnsignedInt, false, true}, true
	case driver.GPUVertexUint32x2:
		return glVertexFormatSpec{2, gpuGLUnsignedInt, false, true}, true
	case driver.GPUVertexUint32x3:
		return glVertexFormatSpec{3, gpuGLUnsignedInt, false, true}, true
	case driver.GPUVertexUint32x4:
		return glVertexFormatSpec{4, gpuGLUnsignedInt, false, true}, true
	case driver.GPUVertexUnorm8x4:
		return glVertexFormatSpec{4, gpuGLUnsignedByte, true, false}, true
	default:
		return glVertexFormatSpec{}, false
	}
}

func glPrimitiveTopology(t driver.GPUPrimitiveTopology) uint32 {
	switch t {
	case driver.GPUTopologyTriangleStrip:
		return gpuGLTriangleStrip
	case driver.GPUTopologyLineList:
		return gpuGLLines
	case driver.GPUTopologyLineStrip:
		return gpuGLLineStrip
	case driver.GPUTopologyPointList:
		return gpuGLPoints
	default:
		return gpuGLTriangles
	}
}

func glBlendFactor(f driver.GPUBlendFactor) uint32 {
	switch f {
	case driver.GPUBlendZero:
		return gpuGLZero
	case driver.GPUBlendOne:
		return gpuGLOne
	case driver.GPUBlendSrc:
		return gpuGLSrcColor
	case driver.GPUBlendOneMinusSrc:
		return gpuGLOneMinusSrcColor
	case driver.GPUBlendSrcAlpha:
		return gpuGLSrcAlpha
	case driver.GPUBlendOneMinusSrcAlpha:
		return gpuGLOneMinusSrcAlpha
	case driver.GPUBlendDst:
		return gpuGLDstColor
	case driver.GPUBlendOneMinusDst:
		return gpuGLOneMinusDstColor
	case driver.GPUBlendDstAlpha:
		return gpuGLDstAlpha
	case driver.GPUBlendOneMinusDstAlpha:
		return gpuGLOneMinusDstAlpha
	case driver.GPUBlendConstant:
		return gpuGLConstantColor
	case driver.GPUBlendOneMinusConstant:
		return gpuGLOneMinusConstantColor
	default:
		return gpuGLOne
	}
}

func glBlendOperation(op driver.GPUBlendOperation) uint32 {
	switch op {
	case driver.GPUBlendSubtract:
		return gpuGLFuncSubtract
	case driver.GPUBlendReverseSubtract:
		return gpuGLFuncReverseSubtract
	case driver.GPUBlendMin:
		return gpuGLMin
	case driver.GPUBlendMax:
		return gpuGLMax
	default:
		return gpuGLFuncAdd
	}
}

// glFlipYRect converts a WebGPU top-left rect (y, h) inside a target of height targetH into an OpenGL bottom-left Y coordinate.
func glFlipYRect(y, h, targetH int32) int32 {
	return targetH - (y + h)
}

// glRowsDown is the glsl.RowsUniform of a pass that draws into a texture. Every texture holds its top row first, whether a pass drew it or an upload or a compute pass wrote it, so sampling, texel loads, copies and readbacks need not tell them apart. So does glSwapchainMSAA. The surface's own framebuffer keeps OpenGL's order, bottom row first, as whoever shows it expects.
const glRowsDown = -1

// glWindowY is the window y of a rect (y, h) counted from the top of the target whose glsl.RowsUniform is rows.
func glWindowY(y, h, rows int32) int32 {
	if rows == glRowsDown {
		return y
	}
	return glFlipYRect(y, h, rows)
}

type boundBuffer struct {
	id     driver.GPUID
	offset uint64
}

type glPassState struct {
	pipe           *glGPUPipeline
	bindGroups     map[uint32]driver.GPUID
	dynamicOffsets map[uint32][]uint32
	vertexBuffers  map[uint32]boundBuffer
	indexBuffer    boundBuffer
	indexFormat    driver.GPUIndexFormat
}

func passHasSurfaceColor(pass driver.GPUPass) bool {
	for _, ca := range pass.ColorAttachments {
		if ca.Texture == 0 {
			return true
		}
	}
	return false
}

// passIsOffscreen reports whether pass does not draw to the view's swapchain
// color attachment. A pass with a surface color attachment counts as a
// swapchain pass even when it also binds offscreen color or depth textures;
// execPass renders such a pass through an internal top-row-first color target
// and flips the result onto the surface.
func passIsOffscreen(pass driver.GPUPass) bool {
	if pass.IsCompute {
		return true
	}
	if len(pass.ColorAttachments) > 0 {
		return !passHasSurfaceColor(pass)
	}
	return pass.DepthStencil != nil && pass.DepthStencil.Texture != 0
}

// passNeedsSurfaceScratch reports whether pass draws a surface color attachment
// through an internal color target because it also binds offscreen color or
// depth attachments, which OpenGL cannot attach to the default framebuffer.
func passNeedsSurfaceScratch(pass driver.GPUPass) bool {
	if pass.IsCompute || !passHasSurfaceColor(pass) {
		return false
	}
	if pass.DepthStencil != nil && pass.DepthStencil.Texture != 0 {
		return true
	}
	return len(pass.ColorAttachments) > 1
}

// frameHasSwapchainPass reports whether frame includes any render pass targeting the swapchain framebuffer.
func frameHasSwapchainPass(frame driver.GPUFrame) bool {
	for _, pass := range frame.Passes {
		if !passIsOffscreen(pass) {
			return true
		}
	}
	return false
}

// frameHasSurfaceReadback reports whether frame includes a ReadTexture op targeting the swapchain surface.
func frameHasSurfaceReadback(frame driver.GPUFrame) bool {
	for _, op := range frame.Ops {
		if op.Kind == driver.GPUOpReadTexture && op.ReadbackSurface {
			return true
		}
	}
	return false
}

// frameNeedsSurfacePresent reports whether frame writes to or reads from the
// view's swapchain surface. Resource-only and offscreen-only frames do not
// touch GtkGLArea's presented framebuffer and must not call
// gtk_gl_area_queue_render, because GTK 4 allocates a fresh empty texture for
// defaultFBO on every "render" signal and would wipe the last presented frame.
func frameNeedsSurfacePresent(frame driver.GPUFrame) bool {
	return frameHasSwapchainPass(frame) || frameHasSurfaceReadback(frame)
}

// execPass runs pass, whose surface attachment is msaa when it is not nil, else defaultFBO. defaultFBO is msaa's framebuffer then.
func (c *glGPUContext) execPass(pass driver.GPUPass, defaultFBO uint32, msaa *glSwapchainMSAA, surfaceW, surfaceH int32) *glGPUError {
	targetW, targetH := surfaceW, surfaceH
	isOffscreen := passIsOffscreen(pass)
	surfaceScratch := passNeedsSurfaceScratch(pass)
	renderOffscreen := isOffscreen || surfaceScratch
	var (
		drawBufs    []uint32
		scratchFBO  uint32
		surfaceMSAA = msaa != nil
		passSamples = int32(1)
	)

	if !renderOffscreen {
		c.gl.BindFramebuffer(gpuGLFramebuffer, defaultFBO)
	} else {
		var haveSize, haveSamples bool
		if surfaceScratch {
			if !surfaceMSAA {
				c.gl.BindFramebuffer(gpuGLFramebuffer, defaultFBO)
				surfaceMSAA = c.gl.GetIntegerv(gpuGLSampleBuffers) > 0 || c.gl.GetIntegerv(gpuGLSamples) > 1
			}
			if surfaceW > 0 && surfaceH > 0 {
				targetW, targetH = surfaceW, surfaceH
				haveSize = true
			}
			for _, ca := range pass.ColorAttachments {
				if ca.Texture == 0 {
					continue
				}
				t, ok := c.textures[ca.Texture]
				if !ok {
					c.gl.BindFramebuffer(gpuGLFramebuffer, defaultFBO)
					return &glGPUError{code: driver.GPUErrorInvalidDescriptor, message: fmt.Sprintf("render pass unknown color texture %d", ca.Texture)}
				}
				if !haveSamples {
					passSamples = int32(max(t.sampleCount, 1))
					haveSamples = true
				}
				if !haveSize {
					targetW = int32(max(t.width>>ca.MipLevel, 1))
					targetH = int32(max(t.height>>ca.MipLevel, 1))
					haveSize = true
				}
			}
			if pass.DepthStencil != nil && pass.DepthStencil.Texture != 0 {
				dt, ok := c.textures[pass.DepthStencil.Texture]
				if !ok {
					c.gl.BindFramebuffer(gpuGLFramebuffer, defaultFBO)
					return &glGPUError{code: driver.GPUErrorInvalidDescriptor, message: fmt.Sprintf("render pass unknown depth texture %d", pass.DepthStencil.Texture)}
				}
				if !haveSamples {
					passSamples = int32(max(dt.sampleCount, 1))
					haveSamples = true
				}
				if !haveSize {
					targetW = int32(max(dt.width, 1))
					targetH = int32(max(dt.height, 1))
					haveSize = true
				}
			}
			if msaa != nil && passSamples == int32(msaa.samples) {
				// The other attachments have the samples of msaa.colorRB, which goes beside them.
				surfaceScratch = false
			}
		}

		scratchFBO = c.ensureFBO(&c.scratchFBO)
		c.gl.BindFramebuffer(gpuGLFramebuffer, scratchFBO)
		drawBufs = make([]uint32, 0, len(pass.ColorAttachments))
		firstSize := haveSize
		for i, ca := range pass.ColorAttachments {
			attach := gpuGLColorAttachment0 + uint32(i)
			if ca.Texture == 0 {
				if msaa != nil && !surfaceScratch {
					c.gl.FramebufferRenderbuffer(gpuGLFramebuffer, attach, gpuGLRenderbuffer, msaa.colorRB)
					drawBufs = append(drawBufs, attach)
					continue
				}
				if !surfaceScratch {
					continue
				}
				s, err := c.ensureSurfaceScratch(i, targetW, targetH, passSamples)
				if err != nil {
					c.gl.BindFramebuffer(gpuGLFramebuffer, defaultFBO)
					return err
				}
				if s.isRB {
					c.gl.FramebufferRenderbuffer(gpuGLFramebuffer, attach, gpuGLRenderbuffer, s.glID)
				} else {
					c.gl.FramebufferTexture2D(gpuGLFramebuffer, attach, gpuGLTexture2D, s.glID, 0)
				}
				drawBufs = append(drawBufs, attach)
				continue
			}
			t, ok := c.textures[ca.Texture]
			if !ok {
				c.gl.BindFramebuffer(gpuGLFramebuffer, defaultFBO)
				return &glGPUError{code: driver.GPUErrorInvalidDescriptor, message: fmt.Sprintf("render pass unknown color texture %d", ca.Texture)}
			}
			c.attachTextureToFBO(gpuGLFramebuffer, attach, t, ca.MipLevel, ca.ArrayLayer)
			drawBufs = append(drawBufs, attach)
			if !firstSize {
				targetW = int32(max(t.width>>ca.MipLevel, 1))
				targetH = int32(max(t.height>>ca.MipLevel, 1))
				firstSize = true
			}
		}
		// Unbind any extra color attachments from a previous MRT pass.
		for i := len(drawBufs); i < c.lastOffscreenColors; i++ {
			c.gl.FramebufferTexture2D(gpuGLFramebuffer, gpuGLColorAttachment0+uint32(i), gpuGLTexture2D, 0, 0)
		}
		c.lastOffscreenColors = len(drawBufs)
		if len(drawBufs) > 0 {
			c.gl.DrawBuffers(drawBufs)
		} else {
			c.gl.DrawBuffers([]uint32{gpuGLNone})
		}

		// Detach previous depth/stencil before attaching this pass's depth target.
		c.gl.FramebufferTexture2D(gpuGLFramebuffer, gpuGLDepthStencilAttach, gpuGLTexture2D, 0, 0)
		if pass.DepthStencil != nil && pass.DepthStencil.Texture != 0 {
			dt, ok := c.textures[pass.DepthStencil.Texture]
			if !ok {
				c.gl.BindFramebuffer(gpuGLFramebuffer, defaultFBO)
				return &glGPUError{code: driver.GPUErrorInvalidDescriptor, message: fmt.Sprintf("render pass unknown depth texture %d", pass.DepthStencil.Texture)}
			}
			attach := uint32(gpuGLDepthAttachment)
			if dt.format == driver.GPUFormatDepth24PlusStencil8 {
				attach = gpuGLDepthStencilAttach
			}
			c.attachTextureToFBO(gpuGLFramebuffer, attach, dt, 0, 0)
			if !firstSize {
				targetW = int32(max(dt.width, 1))
				targetH = int32(max(dt.height, 1))
			}
		}
		if status := c.gl.CheckFramebufferStatus(gpuGLFramebuffer); status != gpuGLFramebufferComplete {
			c.gl.BindFramebuffer(gpuGLFramebuffer, defaultFBO)
			return &glGPUError{code: driver.GPUErrorFailed, message: fmt.Sprintf("incomplete offscreen framebuffer: 0x%x", status)}
		}
	}

	rows := targetH
	if renderOffscreen || msaa != nil {
		rows = glRowsDown
	}

	// Default full-target viewport and unclipped clears.
	c.gl.Disable(gpuGLScissorTest)
	c.gl.Viewport(0, 0, targetW, targetH)
	c.gl.DepthRangef(0, 1)
	c.gl.ColorMask(true, true, true, true)
	c.gl.DepthMask(true)

	var clearMask uint32
	if len(pass.ColorAttachments) > 1 {
		c.clearColorAttachments(pass.ColorAttachments, renderOffscreen)
	} else if len(pass.ColorAttachments) > 0 && pass.ColorAttachments[0].LoadOp == driver.GPULoadClear {
		r, g, b, a := pass.ColorAttachments[0].ClearColor.Components()
		c.gl.ClearColor(float32(r), float32(g), float32(b), float32(a))
		clearMask |= gpuGLColorBufferBit
	}
	if pass.DepthStencil != nil {
		if pass.DepthStencil.DepthLoadOp == driver.GPULoadClear {
			c.gl.ClearDepthf(pass.DepthStencil.ClearDepth)
			clearMask |= gpuGLDepthBufferBit
		}
		if pass.DepthStencil.StencilLoadOp == driver.GPULoadClear {
			c.gl.ClearStencil(int32(pass.DepthStencil.ClearStencil))
			clearMask |= gpuGLStencilBufferBit
		}
	}
	if clearMask != 0 {
		c.gl.Clear(clearMask)
	}

	if surfaceScratch {
		srcW, srcH := surfaceW, surfaceH
		if srcW <= 0 || srcH <= 0 {
			srcW, srcH = targetW, targetH
		}
		var loaded bool
		for i, ca := range pass.ColorAttachments {
			if ca.Texture != 0 || ca.LoadOp != driver.GPULoadLoad {
				continue
			}
			loaded = true
			if err := c.loadSurfaceScratch(i, scratchFBO, defaultFBO, surfaceMSAA, msaa != nil, srcW, srcH, targetW, targetH); err != nil {
				c.gl.BindFramebuffer(gpuGLFramebuffer, defaultFBO)
				return err
			}
		}
		if loaded {
			c.gl.BindFramebuffer(gpuGLFramebuffer, scratchFBO)
			if len(drawBufs) > 0 {
				c.gl.DrawBuffers(drawBufs)
			} else {
				c.gl.DrawBuffers([]uint32{gpuGLNone})
			}
			c.gl.Viewport(0, 0, targetW, targetH)
			c.gl.DepthMask(true)
		}
	}

	state := glPassState{
		bindGroups:     map[uint32]driver.GPUID{},
		dynamicOffsets: map[uint32][]uint32{},
		vertexBuffers:  map[uint32]boundBuffer{},
	}

	for _, cmd := range pass.Commands {
		switch cmd.Kind {
		case driver.GPUCmdSetViewport:
			vx, vy, vw, vh := int32(cmd.F0), int32(cmd.F1), int32(cmd.F2), int32(cmd.F3)
			c.gl.Viewport(vx, glWindowY(vy, vh, rows), vw, vh)
			c.gl.DepthRangef(cmd.F4, cmd.F5)

		case driver.GPUCmdSetScissor:
			c.gl.Enable(gpuGLScissorTest)
			c.gl.Scissor(cmd.I0, glWindowY(cmd.I1, cmd.I3, rows), cmd.I2, cmd.I3)

		case driver.GPUCmdSetPipeline:
			p, ok := c.pipelines[cmd.ID]
			if !ok {
				if renderOffscreen {
					c.gl.BindFramebuffer(gpuGLFramebuffer, defaultFBO)
				}
				return &glGPUError{code: driver.GPUErrorInvalidDescriptor, message: fmt.Sprintf("unknown pipeline %d", cmd.ID)}
			}
			state.pipe = p
			c.applyPipelineState(p, rows)

		case driver.GPUCmdSetBindGroup:
			state.bindGroups[cmd.Slot] = cmd.ID
			state.dynamicOffsets[cmd.Slot] = cmd.DynamicOffsets

		case driver.GPUCmdSetVertexBuffer:
			state.vertexBuffers[cmd.Slot] = boundBuffer{id: cmd.ID, offset: cmd.Offset}

		case driver.GPUCmdSetIndexBuffer:
			state.indexBuffer = boundBuffer{id: cmd.ID, offset: cmd.Offset}
			state.indexFormat = cmd.IndexFormat

		case driver.GPUCmdSetBlendConstant:
			c.gl.BlendColor(cmd.F0, cmd.F1, cmd.F2, cmd.F3)

		case driver.GPUCmdSetStencilReference:
			// Reserved for stencil test follow-ups.

		case driver.GPUCmdDraw:
			if state.pipe == nil {
				continue
			}
			c.bindResourcesAndVAO(&state, 0, 0, false)
			mode := glPrimitiveTopology(state.pipe.desc.Primitive.Topology)
			c.gl.DrawArrays(mode, int32(cmd.U1), int32(cmd.U0))

		case driver.GPUCmdDrawIndexed:
			if state.pipe == nil {
				continue
			}
			emulateBase := cmd.I0 != 0 && !c.hasBaseVertex
			c.bindResourcesAndVAO(&state, cmd.I0, 0, true)
			mode := glPrimitiveTopology(state.pipe.desc.Primitive.Topology)
			idxType, idxBytes := glIndexType(state.indexFormat)
			byteOff := uintptr(state.indexBuffer.offset + uint64(cmd.U1)*idxBytes)
			if cmd.I0 == 0 || emulateBase {
				c.gl.DrawElements(mode, int32(cmd.U0), idxType, byteOff)
			} else {
				c.gl.DrawElementsBaseVertex(mode, int32(cmd.U0), idxType, byteOff, cmd.I0)
			}

		case driver.GPUCmdDrawInstanced:
			if state.pipe == nil {
				continue
			}
			c.bindResourcesAndVAO(&state, 0, cmd.U3, false)
			mode := glPrimitiveTopology(state.pipe.desc.Primitive.Topology)
			c.gl.DrawArraysInstanced(mode, int32(cmd.U2), int32(cmd.U0), int32(cmd.U1))

		case driver.GPUCmdDrawIndexedInstanced:
			if state.pipe == nil {
				continue
			}
			emulateBase := cmd.I0 != 0 && !c.hasBaseVertex
			c.bindResourcesAndVAO(&state, cmd.I0, cmd.U3, true)
			mode := glPrimitiveTopology(state.pipe.desc.Primitive.Topology)
			idxType, idxBytes := glIndexType(state.indexFormat)
			byteOff := uintptr(state.indexBuffer.offset + uint64(cmd.U2)*idxBytes)
			if cmd.I0 == 0 || emulateBase {
				c.gl.DrawElementsInstanced(mode, int32(cmd.U0), idxType, byteOff, int32(cmd.U1))
			} else {
				c.gl.DrawElementsInstancedBaseVertex(mode, int32(cmd.U0), idxType, byteOff, int32(cmd.U1), cmd.I0)
			}

		case driver.GPUCmdDrawIndirect:
			if state.pipe == nil {
				continue
			}
			if !c.hasDrawIndirect {
				if renderOffscreen {
					c.gl.BindFramebuffer(gpuGLFramebuffer, defaultFBO)
				}
				return &glGPUError{code: driver.GPUErrorUnsupported, message: "indirect draw requires OpenGL 4.0 or OpenGL ES 3.1"}
			}
			ib, ok := c.buffers[cmd.ID]
			if !ok {
				continue
			}
			c.bindResourcesAndVAO(&state, 0, 0, false)
			mode := glPrimitiveTopology(state.pipe.desc.Primitive.Topology)
			c.gl.BindBuffer(gpuGLDrawIndirectBuffer, ib.glID)
			c.gl.DrawArraysIndirect(mode, uintptr(cmd.Offset))
			c.gl.BindBuffer(gpuGLDrawIndirectBuffer, 0)

		case driver.GPUCmdDrawIndexedIndirect:
			if state.pipe == nil {
				continue
			}
			if !c.hasDrawIndirect {
				if renderOffscreen {
					c.gl.BindFramebuffer(gpuGLFramebuffer, defaultFBO)
				}
				return &glGPUError{code: driver.GPUErrorUnsupported, message: "indirect draw requires OpenGL 4.0 or OpenGL ES 3.1"}
			}
			ib, ok := c.buffers[cmd.ID]
			if !ok {
				continue
			}
			c.bindResourcesAndVAO(&state, 0, 0, true)
			mode := glPrimitiveTopology(state.pipe.desc.Primitive.Topology)
			idxType, _ := glIndexType(state.indexFormat)
			c.gl.BindBuffer(gpuGLDrawIndirectBuffer, ib.glID)
			c.gl.DrawElementsIndirect(mode, idxType, uintptr(cmd.Offset))
			c.gl.BindBuffer(gpuGLDrawIndirectBuffer, 0)
		}
	}

	if renderOffscreen {
		var resolved bool
		for _, ca := range pass.ColorAttachments {
			if ca.Texture == 0 || ca.ResolveTarget == 0 {
				continue
			}
			src, okS := c.textures[ca.Texture]
			dst, okD := c.textures[ca.ResolveTarget]
			if !okS || !okD {
				continue
			}
			if !resolved {
				c.gl.Disable(gpuGLScissorTest)
				resolved = true
			}
			rFBO := c.ensureFBO(&c.readFBO)
			dFBO := c.ensureFBO(&c.drawFBO)
			c.gl.BindFramebuffer(gpuGLReadFramebuffer, rFBO)
			c.attachTextureToFBO(gpuGLReadFramebuffer, gpuGLColorAttachment0, src, ca.MipLevel, ca.ArrayLayer)
			c.gl.ReadBuffer(gpuGLColorAttachment0)
			c.gl.BindFramebuffer(gpuGLDrawFramebuffer, dFBO)
			c.attachTextureToFBO(gpuGLDrawFramebuffer, gpuGLColorAttachment0, dst, 0, 0)
			c.gl.DrawBuffers([]uint32{gpuGLColorAttachment0})
			srcW := int32(max(src.width>>ca.MipLevel, 1))
			srcH := int32(max(src.height>>ca.MipLevel, 1))
			c.gl.BlitFramebuffer(0, 0, srcW, srcH, 0, 0, int32(dst.width), int32(dst.height), gpuGLColorBufferBit, gpuGLNearest)
		}
		if surfaceScratch {
			dstW, dstH := surfaceW, surfaceH
			if dstW <= 0 || dstH <= 0 {
				dstW, dstH = targetW, targetH
			}
			for i, ca := range pass.ColorAttachments {
				if ca.Texture != 0 || ca.StoreOp == driver.GPUStoreDiscard {
					continue
				}
				if err := c.storeSurfaceScratch(i, scratchFBO, defaultFBO, surfaceMSAA, msaa != nil, targetW, targetH, dstW, dstH); err != nil {
					c.gl.BindFramebuffer(gpuGLFramebuffer, defaultFBO)
					return err
				}
			}
		}
		c.gl.BindFramebuffer(gpuGLFramebuffer, defaultFBO)
	}
	return nil
}

// ensureSurfaceScratch returns the reusable top-row-first color target for
// color attachment index, recreating it when size, sample count or surface
// format changes.
func (c *glGPUContext) ensureSurfaceScratch(index int, width, height, samples int32) (glSurfaceScratch, *glGPUError) {
	if width <= 0 || height <= 0 {
		return glSurfaceScratch{}, &glGPUError{code: driver.GPUErrorFailed, message: fmt.Sprintf("surface color target has invalid size %dx%d", width, height)}
	}
	if samples < 1 {
		samples = 1
	}
	isRB := samples > 1
	fmtChoice := c.surfaceFormat
	if fmtChoice == driver.GPUFormatUndefined {
		fmtChoice = driver.GPUFormatRGBA8Unorm
	}
	for len(c.surfaceScratch) <= index {
		c.surfaceScratch = append(c.surfaceScratch, glSurfaceScratch{})
	}
	s := &c.surfaceScratch[index]
	if s.glID != 0 && s.isRB == isRB && s.width == width && s.height == height && s.samples == samples && s.format == fmtChoice {
		return *s, nil
	}
	if s.glID != 0 {
		if s.isRB {
			c.gl.DeleteRenderbuffer(s.glID)
		} else {
			c.gl.DeleteTexture(s.glID)
		}
		*s = glSurfaceScratch{}
	}
	internalFmt, pixelFmt, pixelType, _, ok := glTextureFormatInfo(fmtChoice)
	if !ok {
		internalFmt, pixelFmt, pixelType = gpuGLRGBA8, gpuGLRGBA, gpuGLUnsignedByte
	}
	if isRB {
		rb := c.gl.GenRenderbuffer()
		c.gl.BindRenderbuffer(gpuGLRenderbuffer, rb)
		c.gl.RenderbufferStorageMultisample(gpuGLRenderbuffer, samples, uint32(internalFmt), width, height)
		c.gl.BindRenderbuffer(gpuGLRenderbuffer, 0)
		if c.ranOutOfMemory() {
			c.gl.DeleteRenderbuffer(rb)
			return glSurfaceScratch{}, &glGPUError{code: driver.GPUErrorOutOfMemory, message: "OpenGL ran out of memory"}
		}
		*s = glSurfaceScratch{glID: rb, isRB: true, width: width, height: height, samples: samples, format: fmtChoice}
		return *s, nil
	}
	tex := c.gl.GenTexture()
	c.gl.BindTexture(gpuGLTexture2D, tex)
	c.gl.TexParameteri(gpuGLTexture2D, gpuGLTextureBaseLevel, 0)
	c.gl.TexParameteri(gpuGLTexture2D, gpuGLTextureMaxLevel, 0)
	c.gl.TexParameteri(gpuGLTexture2D, gpuGLTextureMinFilter, gpuGLNearest)
	c.gl.TexParameteri(gpuGLTexture2D, gpuGLTextureMagFilter, gpuGLNearest)
	c.gl.TexParameteri(gpuGLTexture2D, gpuGLTextureWrapS, gpuGLClampToEdge)
	c.gl.TexParameteri(gpuGLTexture2D, gpuGLTextureWrapT, gpuGLClampToEdge)
	c.gl.TexImage2D(gpuGLTexture2D, 0, internalFmt, width, height, 0, pixelFmt, pixelType, nil)
	c.gl.BindTexture(gpuGLTexture2D, 0)
	if c.ranOutOfMemory() {
		c.gl.DeleteTexture(tex)
		return glSurfaceScratch{}, &glGPUError{code: driver.GPUErrorOutOfMemory, message: "OpenGL ran out of memory"}
	}
	*s = glSurfaceScratch{glID: tex, isRB: false, width: width, height: height, samples: 1, format: fmtChoice}
	return *s, nil
}

// ensureSurfaceBlitTex returns a 1x 2D texture of width by height used to
// resolve multisampled buffers before flipping rows between the surface and
// surfaceScratch.
func (c *glGPUContext) ensureSurfaceBlitTex(width, height int32) (uint32, *glGPUError) {
	fmtChoice := c.surfaceFormat
	if fmtChoice == driver.GPUFormatUndefined {
		fmtChoice = driver.GPUFormatRGBA8Unorm
	}
	if c.surfaceBlitTex != 0 && c.surfaceBlitW == width && c.surfaceBlitH == height && c.surfaceBlitFormat == fmtChoice {
		return c.surfaceBlitTex, nil
	}
	if c.surfaceBlitTex != 0 {
		c.gl.DeleteTexture(c.surfaceBlitTex)
		c.surfaceBlitTex, c.surfaceBlitW, c.surfaceBlitH, c.surfaceBlitFormat = 0, 0, 0, 0
	}
	internalFmt, pixelFmt, pixelType, _, ok := glTextureFormatInfo(fmtChoice)
	if !ok {
		internalFmt, pixelFmt, pixelType = gpuGLRGBA8, gpuGLRGBA, gpuGLUnsignedByte
	}
	tex := c.gl.GenTexture()
	c.gl.BindTexture(gpuGLTexture2D, tex)
	c.gl.TexParameteri(gpuGLTexture2D, gpuGLTextureBaseLevel, 0)
	c.gl.TexParameteri(gpuGLTexture2D, gpuGLTextureMaxLevel, 0)
	c.gl.TexParameteri(gpuGLTexture2D, gpuGLTextureMinFilter, gpuGLNearest)
	c.gl.TexParameteri(gpuGLTexture2D, gpuGLTextureMagFilter, gpuGLNearest)
	c.gl.TexParameteri(gpuGLTexture2D, gpuGLTextureWrapS, gpuGLClampToEdge)
	c.gl.TexParameteri(gpuGLTexture2D, gpuGLTextureWrapT, gpuGLClampToEdge)
	c.gl.TexImage2D(gpuGLTexture2D, 0, internalFmt, width, height, 0, pixelFmt, pixelType, nil)
	c.gl.BindTexture(gpuGLTexture2D, 0)
	if c.ranOutOfMemory() {
		c.gl.DeleteTexture(tex)
		return 0, &glGPUError{code: driver.GPUErrorOutOfMemory, message: "OpenGL ran out of memory"}
	}
	c.surfaceBlitTex = tex
	c.surfaceBlitW = width
	c.surfaceBlitH = height
	c.surfaceBlitFormat = fmtChoice
	return tex, nil
}

const (
	glSurfaceBlitVS330 = "#version 330 core\nuniform int u_flip;\nout vec2 v_uv;\nvoid main() {\n\tvec2 c = vec2(float((gl_VertexID << 1) & 2), float(gl_VertexID & 2));\n\tv_uv = vec2(c.x, u_flip != 0 ? 1.0 - c.y : c.y);\n\tgl_Position = vec4(c * 2.0 - 1.0, 0.0, 1.0);\n}\n"
	glSurfaceBlitFS330 = "#version 330 core\nuniform sampler2D u_tex;\nin vec2 v_uv;\nout vec4 o_color;\nvoid main() {\n\to_color = texture(u_tex, v_uv);\n}\n"
	glSurfaceBlitVSES3 = "#version 300 es\nprecision highp float;\nuniform int u_flip;\nout vec2 v_uv;\nvoid main() {\n\tvec2 c = vec2(float((gl_VertexID << 1) & 2), float(gl_VertexID & 2));\n\tv_uv = vec2(c.x, u_flip != 0 ? 1.0 - c.y : c.y);\n\tgl_Position = vec4(c * 2.0 - 1.0, 0.0, 1.0);\n}\n"
	glSurfaceBlitFSES3 = "#version 300 es\nprecision highp float;\nuniform sampler2D u_tex;\nin vec2 v_uv;\nout vec4 o_color;\nvoid main() {\n\to_color = texture(u_tex, v_uv);\n}\n"
)

func (c *glGPUContext) ensureSurfaceBlitProg() (uint32, uint32, *glGPUError) {
	if c.surfaceBlitProg != 0 && c.surfaceBlitVAO != 0 {
		return c.surfaceBlitProg, c.surfaceBlitVAO, nil
	}
	vsSrc, fsSrc := glSurfaceBlitVS330, glSurfaceBlitFS330
	if c.es {
		vsSrc, fsSrc = glSurfaceBlitVSES3, glSurfaceBlitFSES3
	}
	vs := c.gl.CreateShader(gpuGLVertexShader)
	c.gl.ShaderSource(vs, vsSrc)
	c.gl.CompileShader(vs)
	if c.gl.GetShaderiv(vs, gpuGLCompileStatus) == 0 {
		info := c.gl.GetShaderInfoLog(vs)
		c.gl.DeleteShader(vs)
		return 0, 0, &glGPUError{code: driver.GPUErrorShaderCompile, message: "surface blit vertex shader compile failed: " + info}
	}
	fs := c.gl.CreateShader(gpuGLFragmentShader)
	c.gl.ShaderSource(fs, fsSrc)
	c.gl.CompileShader(fs)
	if c.gl.GetShaderiv(fs, gpuGLCompileStatus) == 0 {
		info := c.gl.GetShaderInfoLog(fs)
		c.gl.DeleteShader(vs)
		c.gl.DeleteShader(fs)
		return 0, 0, &glGPUError{code: driver.GPUErrorShaderCompile, message: "surface blit fragment shader compile failed: " + info}
	}
	prog := c.gl.CreateProgram()
	c.gl.AttachShader(prog, vs)
	c.gl.AttachShader(prog, fs)
	c.gl.LinkProgram(prog)
	c.gl.DeleteShader(vs)
	c.gl.DeleteShader(fs)
	if c.gl.GetProgramiv(prog, gpuGLLinkStatus) == 0 {
		info := c.gl.GetProgramInfoLog(prog)
		c.gl.DeleteProgram(prog)
		return 0, 0, &glGPUError{code: driver.GPUErrorShaderCompile, message: "surface blit program link failed: " + info}
	}
	c.gl.UseProgram(prog)
	if loc := c.gl.GetUniformLocation(prog, "u_tex"); loc >= 0 {
		c.gl.Uniform1i(loc, 0)
	}
	c.gl.UseProgram(0)
	vao := c.gl.GenVertexArray()
	c.surfaceBlitFlipLoc = c.gl.GetUniformLocation(prog, "u_flip")
	c.surfaceBlitProg = prog
	c.surfaceBlitVAO = vao
	return prog, vao, nil
}

// drawSurfaceBlit renders 1x texture texID onto dstFBO, upside down if flip,
// bypassing glBlitFramebuffer's restriction against multisampled destinations.
func (c *glGPUContext) drawSurfaceBlit(dstFBO, texID uint32, dstW, dstH int32, flip bool) *glGPUError {
	prog, vao, err := c.ensureSurfaceBlitProg()
	if err != nil {
		return err
	}
	c.gl.BindFramebuffer(gpuGLFramebuffer, dstFBO)
	c.gl.Disable(gpuGLScissorTest)
	c.gl.Disable(gpuGLDepthTest)
	c.gl.Disable(gpuGLCullFace)
	c.gl.Disable(gpuGLBlend)
	c.gl.Disable(gpuGLPolygonOffsetFill)
	c.gl.DepthMask(false)
	c.gl.ColorMask(true, true, true, true)
	c.gl.Viewport(0, 0, dstW, dstH)
	c.gl.UseProgram(prog)
	var flipped int32
	if flip {
		flipped = 1
	}
	c.gl.Uniform1i(c.surfaceBlitFlipLoc, flipped)
	c.gl.BindVertexArray(vao)
	c.gl.ActiveTexture(gpuGLTexture0)
	c.gl.BindSampler(0, 0)
	c.gl.BindTexture(gpuGLTexture2D, texID)
	c.gl.DrawArrays(gpuGLTriangles, 0, 3)
	c.gl.BindTexture(gpuGLTexture2D, 0)
	c.gl.BindVertexArray(0)
	c.gl.UseProgram(0)
	return nil
}

func glSingleAttachmentDrawBuffers(index int) []uint32 {
	bufs := make([]uint32, index+1)
	bufs[index] = gpuGLColorAttachment0 + uint32(index)
	return bufs
}

// resolveToBlitTex copies an attachment of fbo as it lies into the 1x blit texture, which it leaves attached to drawFBO.
func (c *glGPUContext) resolveToBlitTex(fbo, attachment uint32, width, height int32) (uint32, *glGPUError) {
	blitTex, err := c.ensureSurfaceBlitTex(width, height)
	if err != nil {
		return 0, err
	}
	dFBO := c.ensureFBO(&c.drawFBO)
	c.gl.Disable(gpuGLScissorTest)
	c.gl.BindFramebuffer(gpuGLReadFramebuffer, fbo)
	if fbo != 0 {
		c.gl.ReadBuffer(attachment)
	}
	c.gl.BindFramebuffer(gpuGLDrawFramebuffer, dFBO)
	c.gl.FramebufferTexture2D(gpuGLDrawFramebuffer, gpuGLColorAttachment0, gpuGLTexture2D, blitTex, 0)
	c.gl.DrawBuffers([]uint32{gpuGLColorAttachment0})
	c.gl.BlitFramebuffer(0, 0, width, height, 0, 0, width, height, gpuGLColorBufferBit, gpuGLNearest)
	return blitTex, nil
}

// blitSurfaceRows blits a 1x color image to another, upside down if flip.
func (c *glGPUContext) blitSurfaceRows(srcW, srcH, dstW, dstH int32, flip bool) {
	top, bottom := int32(0), srcH
	if flip {
		top, bottom = srcH, 0
	}
	c.gl.BlitFramebuffer(0, top, srcW, bottom, 0, 0, dstW, dstH, gpuGLColorBufferBit, gpuGLNearest)
}

// loadSurfaceScratch copies defaultFBO into surfaceScratch[index], whose top row
// comes first, turning the rows over unless defaultFBO holds them so too
// (topFirst), and obeying GLES 3.0 multisample blit rules.
func (c *glGPUContext) loadSurfaceScratch(index int, scratchFBO, defaultFBO uint32, surfaceMSAA, topFirst bool, srcW, srcH, targetW, targetH int32) *glGPUError {
	s := c.surfaceScratch[index]
	if !surfaceMSAA && !s.isRB {
		c.gl.Disable(gpuGLScissorTest)
		c.gl.BindFramebuffer(gpuGLReadFramebuffer, defaultFBO)
		if defaultFBO != 0 {
			c.gl.ReadBuffer(gpuGLColorAttachment0)
		}
		c.gl.BindFramebuffer(gpuGLDrawFramebuffer, scratchFBO)
		c.gl.DrawBuffers(glSingleAttachmentDrawBuffers(index))
		c.blitSurfaceRows(srcW, srcH, targetW, targetH, !topFirst)
		return nil
	}
	// Resolve or copy defaultFBO as it lies into a 1x texture first.
	blitTex, err := c.resolveToBlitTex(defaultFBO, gpuGLColorAttachment0, srcW, srcH)
	if err != nil {
		return err
	}
	if !s.isRB {
		c.gl.BindFramebuffer(gpuGLReadFramebuffer, c.drawFBO)
		c.gl.ReadBuffer(gpuGLColorAttachment0)
		c.gl.BindFramebuffer(gpuGLDrawFramebuffer, scratchFBO)
		c.gl.DrawBuffers(glSingleAttachmentDrawBuffers(index))
		c.blitSurfaceRows(srcW, srcH, targetW, targetH, !topFirst)
		return nil
	}
	dFBO := c.drawFBO
	c.gl.BindFramebuffer(gpuGLFramebuffer, dFBO)
	c.gl.FramebufferRenderbuffer(gpuGLFramebuffer, gpuGLColorAttachment0, gpuGLRenderbuffer, s.glID)
	c.gl.DrawBuffers([]uint32{gpuGLColorAttachment0})
	err = c.drawSurfaceBlit(dFBO, blitTex, targetW, targetH, !topFirst)
	c.gl.BindFramebuffer(gpuGLFramebuffer, dFBO)
	c.gl.FramebufferRenderbuffer(gpuGLFramebuffer, gpuGLColorAttachment0, gpuGLRenderbuffer, 0)
	return err
}

// storeSurfaceScratch copies surfaceScratch[index] back onto defaultFBO, turning
// the rows over unless defaultFBO holds its top row first too (topFirst).
func (c *glGPUContext) storeSurfaceScratch(index int, scratchFBO, defaultFBO uint32, surfaceMSAA, topFirst bool, targetW, targetH, dstW, dstH int32) *glGPUError {
	s := c.surfaceScratch[index]
	if !s.isRB && !surfaceMSAA {
		c.gl.Disable(gpuGLScissorTest)
		c.gl.BindFramebuffer(gpuGLReadFramebuffer, scratchFBO)
		c.gl.ReadBuffer(gpuGLColorAttachment0 + uint32(index))
		c.gl.BindFramebuffer(gpuGLDrawFramebuffer, defaultFBO)
		c.blitSurfaceRows(targetW, targetH, dstW, dstH, !topFirst)
		return nil
	}
	if !s.isRB {
		return c.drawSurfaceBlit(defaultFBO, s.glID, dstW, dstH, !topFirst)
	}
	// Multisampled scratch target: resolve it as it lies to the 1x blitTex first.
	blitTex, err := c.resolveToBlitTex(scratchFBO, gpuGLColorAttachment0+uint32(index), targetW, targetH)
	if err != nil {
		return err
	}
	if !surfaceMSAA {
		c.gl.BindFramebuffer(gpuGLReadFramebuffer, c.drawFBO)
		c.gl.ReadBuffer(gpuGLColorAttachment0)
		c.gl.BindFramebuffer(gpuGLDrawFramebuffer, defaultFBO)
		c.blitSurfaceRows(targetW, targetH, dstW, dstH, !topFirst)
		return nil
	}
	return c.drawSurfaceBlit(defaultFBO, blitTex, dstW, dstH, !topFirst)
}

func glIndexType(f driver.GPUIndexFormat) (glType uint32, elemBytes uint64) {
	if f == driver.GPUIndexUint32 {
		return gpuGLUnsignedInt, 4
	}
	return gpuGLUnsignedShort, 2
}

// applyPipelineState makes p current in a pass whose target's glsl.RowsUniform is rows.
func (c *glGPUContext) applyPipelineState(p *glGPUPipeline, rows int32) {
	c.gl.UseProgram(p.prog)
	c.gl.Uniform1i(p.rowsLoc, rows)

	// Primitive winding & culling. Mirroring y reverses the winding.
	if (p.desc.Primitive.FrontFace == driver.GPUFrontCW) != (rows == glRowsDown) {
		c.gl.FrontFace(gpuGLCW)
	} else {
		c.gl.FrontFace(gpuGLCCW)
	}
	switch p.desc.Primitive.CullMode {
	case driver.GPUCullFront:
		c.gl.Enable(gpuGLCullFace)
		c.gl.CullFace(gpuGLFront)
	case driver.GPUCullBack:
		c.gl.Enable(gpuGLCullFace)
		c.gl.CullFace(gpuGLBack)
	default:
		c.gl.Disable(gpuGLCullFace)
	}

	// Depth state.
	if ds := p.desc.DepthStencil; ds != nil {
		c.gl.Enable(gpuGLDepthTest)
		c.gl.DepthMask(ds.DepthWrite)
		c.gl.DepthFunc(glCompareFunc(ds.DepthCompare))
		if ds.DepthBias != 0 || ds.DepthBiasSlopeScale != 0 {
			c.gl.Enable(gpuGLPolygonOffsetFill)
			c.gl.PolygonOffset(ds.DepthBiasSlopeScale, float32(ds.DepthBias))
		} else {
			c.gl.Disable(gpuGLPolygonOffsetFill)
		}
	} else {
		c.gl.Disable(gpuGLDepthTest)
		c.gl.DepthMask(false)
		c.gl.Disable(gpuGLPolygonOffsetFill)
	}

	if len(p.desc.Targets) > 1 && c.indexed != nil {
		c.applyColorTargets(p.desc.Targets)
		return
	}

	// Color write mask and blend state of a single target. These calls set every draw buffer, so they also undo applyColorTargets.
	mask := driver.GPUColorWriteAll
	var blend *driver.GPUBlendState
	if len(p.desc.Targets) > 0 {
		if p.desc.Targets[0].WriteMask != 0 {
			mask = p.desc.Targets[0].WriteMask
		}
		blend = p.desc.Targets[0].Blend
	}
	c.gl.ColorMask(
		mask&driver.GPUColorWriteRed != 0,
		mask&driver.GPUColorWriteGreen != 0,
		mask&driver.GPUColorWriteBlue != 0,
		mask&driver.GPUColorWriteAlpha != 0,
	)
	if blend != nil {
		c.gl.Enable(gpuGLBlend)
		c.gl.BlendFuncSeparate(
			glBlendFactor(blend.Color.SrcFactor),
			glBlendFactor(blend.Color.DstFactor),
			glBlendFactor(blend.Alpha.SrcFactor),
			glBlendFactor(blend.Alpha.DstFactor),
		)
		c.gl.BlendEquationSeparate(
			glBlendOperation(blend.Color.Operation),
			glBlendOperation(blend.Alpha.Operation),
		)
	} else {
		c.gl.Disable(gpuGLBlend)
	}
}

func (c *glGPUContext) dynamicOffsetFor(bg *glGPUBindGroup, binding uint32, offsets []uint32) uint64 {
	if bg == nil || len(offsets) == 0 || bg.layout == 0 {
		return 0
	}
	layout, ok := c.layouts[bg.layout]
	if !ok {
		return 0
	}
	// WebGPU orders dynamic offsets by ascending binding number in the layout.
	var dynIdx int
	var hasDyn bool
	for _, le := range layout.Entries {
		if !le.HasDynamicOffset {
			continue
		}
		if le.Binding == binding {
			hasDyn = true
		} else if le.Binding < binding {
			dynIdx++
		}
	}
	if !hasDyn || dynIdx >= len(offsets) {
		return 0
	}
	return uint64(offsets[dynIdx])
}

func (c *glGPUContext) bindResourcesAndVAO(state *glPassState, baseVertex int32, firstInstance uint32, indexed bool) {
	p := state.pipe

	// 1. Bind Uniform Buffer Objects (std140), Storage Buffer Objects (std430), and Storage Images.
	c.bindUniformBlocks(p.uniformBlocks, state.bindGroups, state.dynamicOffsets)
	c.bindStorageBuffers(p.storageBuffers, state.bindGroups, state.dynamicOffsets)
	c.bindStorageImages(p.storageImages, state.bindGroups)

	// 2. Bind synthesized combined sampler2D (texture, sampler) pairs.
	c.bindSamplerPairs(p.samplerPairs, state.bindGroups)

	// 3. Configure pipeline VAO vertex attributes and optional index buffer.
	c.gl.BindVertexArray(p.vao)
	emulateBase := baseVertex != 0 && !c.hasBaseVertex
	for slot, vbLayout := range p.desc.VertexBuffers {
		bound, ok := state.vertexBuffers[uint32(slot)]
		if !ok || bound.id == 0 {
			continue
		}
		buf, ok := c.buffers[bound.id]
		if !ok {
			continue
		}
		c.gl.BindBuffer(gpuGLArrayBuffer, buf.glID)
		var extra int64
		var divisor uint32
		if vbLayout.StepMode == driver.GPUStepInstance {
			divisor = max(vbLayout.StepRate, 1)
			extra = int64(uint64(firstInstance) * vbLayout.Stride)
		} else if emulateBase {
			extra = int64(baseVertex) * int64(vbLayout.Stride)
		}
		for _, attr := range vbLayout.Attributes {
			spec, ok := glVertexFormatInfo(attr.Format)
			if !ok {
				continue
			}
			c.gl.EnableVertexAttribArray(attr.Location)
			signedOff := max(int64(bound.offset+attr.Offset)+extra, 0)
			off := uintptr(signedOff)
			if spec.integer {
				c.gl.VertexAttribIPointer(attr.Location, spec.components, spec.glType, int32(vbLayout.Stride), off)
			} else {
				c.gl.VertexAttribPointer(attr.Location, spec.components, spec.glType, spec.normalized, int32(vbLayout.Stride), off)
			}
			c.gl.VertexAttribDivisor(attr.Location, divisor)
		}
	}
	if indexed && state.indexBuffer.id != 0 {
		if ibuf, ok := c.buffers[state.indexBuffer.id]; ok {
			c.gl.BindBuffer(gpuGLElementArrayBuffer, ibuf.glID)
		}
	}
}

func flipRowsRGBA(pixels []byte, width, height int) {
	stride := width * 4
	if stride <= 0 || height <= 1 || len(pixels) < stride*height {
		return
	}
	tmp := make([]byte, stride)
	for y := range height / 2 {
		top := y * stride
		bot := (height - 1 - y) * stride
		copy(tmp, pixels[top:top+stride])
		copy(pixels[top:top+stride], pixels[bot:bot+stride])
		copy(pixels[bot:bot+stride], tmp)
	}
}

func (c *glGPUContext) execReadback(op driver.GPUResourceOp, defaultFBO uint32, surfaceW, surfaceH int32) glGPUReadback {
	c.flushComputeBarrier()
	reg := op.ReadbackRegion
	var targetW, targetH uint32
	flipY := op.ReadbackSurface

	if op.ReadbackSurface {
		targetW = uint32(max(surfaceW, 0))
		targetH = uint32(max(surfaceH, 0))
		c.gl.BindFramebuffer(gpuGLReadFramebuffer, defaultFBO)
	} else {
		t, ok := c.textures[op.ID]
		if !ok {
			return glGPUReadback{id: op.ReadbackID, errMsg: fmt.Sprintf("unknown texture %d", op.ID)}
		}
		if t.isRB {
			return glGPUReadback{id: op.ReadbackID, errMsg: fmt.Sprintf("texture %d is multisampled; resolve before reading", op.ID)}
		}
		targetW = max(t.width>>reg.MipLevel, 1)
		targetH = max(t.height>>reg.MipLevel, 1)
		rFBO := c.ensureFBO(&c.readFBO)
		c.gl.BindFramebuffer(gpuGLReadFramebuffer, rFBO)
		layer := reg.ArrayLayer
		if t.dim == driver.GPUDim3D {
			layer = reg.Z
		}
		c.attachTextureToFBO(gpuGLReadFramebuffer, gpuGLColorAttachment0, t, reg.MipLevel, layer)
		c.gl.ReadBuffer(gpuGLColorAttachment0)
	}

	if reg.X >= targetW || reg.Y >= targetH {
		c.gl.BindFramebuffer(gpuGLReadFramebuffer, defaultFBO)
		return glGPUReadback{id: op.ReadbackID}
	}
	w := reg.Width
	if w == 0 || reg.X+w > targetW {
		w = targetW - reg.X
	}
	h := reg.Height
	if h == 0 || reg.Y+h > targetH {
		h = targetH - reg.Y
	}
	if w == 0 || h == 0 {
		c.gl.BindFramebuffer(gpuGLReadFramebuffer, defaultFBO)
		return glGPUReadback{id: op.ReadbackID}
	}

	c.gl.PixelStorei(gpuGLPackAlignment, 1)
	c.gl.PixelStorei(gpuGLPackRowLength, 0)
	glY := int32(reg.Y)
	if flipY {
		glY = glFlipYRect(int32(reg.Y), int32(h), int32(targetH))
	}
	// The software GPU's layout: float and 16-bit formats as the format stores them, which OpenGL ES reads back only as RGBA floats or shorts, so they are read so and packed; RGB10A2Unorm packed as GL_UNSIGNED_INT_2_10_10_10_REV stores it, which OpenGL ES also allows; the rest as 8-bit RGBA.
	var format driver.GPUTextureFormat
	if !op.ReadbackSurface {
		format = c.textures[op.ID].format
	}
	var pixels []byte
	switch {
	case format.IsFloat():
		floats := make([]byte, int(w*h*16))
		c.gl.ReadPixels(int32(reg.X), glY, int32(w), int32(h), gpuGLRGBA, gpuGLFloat, floats)
		pixels = driver.PackGPUReadback(format, floats)
	case format.IsUnorm16():
		shorts := make([]byte, int(w*h*8))
		c.gl.ReadPixels(int32(reg.X), glY, int32(w), int32(h), gpuGLRGBA, gpuGLUnsignedShort, shorts)
		pixels = driver.PackGPUReadback(format, shorts)
	case format == driver.GPUFormatRGB10A2Unorm:
		pixels = make([]byte, int(w*h*4))
		c.gl.ReadPixels(int32(reg.X), glY, int32(w), int32(h), gpuGLRGBA, gpuGLUnsignedInt2101010R, pixels)
	default:
		pixels = make([]byte, int(w*h*4))
		c.gl.ReadPixels(int32(reg.X), glY, int32(w), int32(h), gpuGLRGBA, gpuGLUnsignedByte, pixels)
	}
	c.gl.BindFramebuffer(gpuGLReadFramebuffer, defaultFBO)
	if flipY {
		flipRowsRGBA(pixels, int(w), int(h))
	}
	return glGPUReadback{id: op.ReadbackID, pixels: pixels}
}
