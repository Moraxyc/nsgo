package glgpu

import (
	"github.com/nsgo-dev/nsgo/internal/driver"
)

// Public OpenGL constants shared by platform hosts (Linux libepoxy/EGL and Windows WGL).
const (
	GLFalse = gpuGLFalse
	GLTrue  = gpuGLTrue

	GLTexture2D     = gpuGLTexture2D
	GLTextureMinFit = gpuGLTextureMinFilter
	GLTextureMagFit = gpuGLTextureMagFilter
	GLNearest       = gpuGLNearest

	GLRGBA               = gpuGLRGBA
	GLRGB10A2            = gpuGLRGB10A2
	GLUnsignedInt2101010 = gpuGLUnsignedInt2101010R

	GLFramebuffer         = gpuGLFramebuffer
	GLReadFramebuffer     = gpuGLReadFramebuffer
	GLDrawFramebuffer     = gpuGLDrawFramebuffer
	GLFramebufferBinding  = gpuGLFramebufferBinding
	GLColorAttachment0    = gpuGLColorAttachment0
	GLDepthAttachment     = gpuGLDepthAttachment
	GLDepthStencilAttach  = gpuGLDepthStencilAttach
	GLFramebufferComplete = gpuGLFramebufferComplete
	GLColorBufferBit      = gpuGLColorBufferBit

	GLScissorTest = gpuGLScissorTest

	GLMaxTextureSize           = gpuGLMaxTextureSize
	GLMax3DTextureSize         = gpuGLMax3DTextureSize
	GLMaxSamples               = gpuGLMaxSamples
	GLMajorVersion             = gpuGLMajorVersion
	GLMinorVersion             = gpuGLMinorVersion
	GLNumExtensions            = gpuGLNumExtensions
	GLExtensions               = gpuGLExtensions
	GLMaxVertexAttribs         = gpuGLMaxVertexAttribs
	GLMaxUniformBlockSize      = gpuGLMaxUniformBlockSize
	GLUniformBufferOffsetAlign = gpuGLUniformBufferOffsetAlign

	GLQueryCounterBits     = gpuGLQueryCounterBits
	GLQueryResult          = gpuGLQueryResult
	GLQueryResultAvailable = gpuGLQueryResultAvailable
	GLTimeElapsed          = gpuGLTimeElapsed
	GLGPUDisjoint          = gpuGLGPUDisjoint

	GLProgramBinaryLength          = gpuGLProgramBinaryLength
	GLNumProgramBinaryFormats      = gpuGLNumProgramBinaryFormats
	GLProgramBinaryRetrievableHint = gpuGLProgramBinaryRetrievableHint

	GLMapReadBit                     = gpuGLMapReadBit
	GLMaxComputeShaderStorageBlocks  = gpuGLMaxComputeShaderStorageBlocks
	GLMaxCombinedShaderStorageBlocks = gpuGLMaxCombinedShaderStorageBlocks
	GLMaxShaderStorageBlockSize      = gpuGLMaxShaderStorageBlockSize
	GLShaderStorageBufferOffsetAlign = gpuGLShaderStorageBufferOffsetAlign
	GLMaxComputeWorkGroupInvocations = gpuGLMaxComputeWorkGroupInvocations
	GLMaxComputeImageUniforms        = gpuGLMaxComputeImageUniforms
	GLMaxComputeWorkGroupCount       = gpuGLMaxComputeWorkGroupCount
	GLMaxComputeWorkGroupSize        = gpuGLMaxComputeWorkGroupSize
	GLMaxImageUnits                  = gpuGLMaxImageUnits

	GLVendor   = 0x1F00
	GLRenderer = 0x1F01
	GLVersion  = 0x1F02

	DRMFormatR8          = drmFormatR8
	DRMFormatGR88        = drmFormatGR88
	EGLLinuxDMABufTarget = eglLinuxDMABufTarget
)

// API abstracts OpenGL 3.3 Core / OpenGL ES 3.0 entry points for platform hosts.
type API = glAPI

// ComputeAPI is optionally implemented by API providers supporting OpenGL 4.3+ or OpenGL ES 3.1+ compute.
type ComputeAPI = glComputeAPI

// TimerAPI is optionally implemented by API providers supporting GL_TIME_ELAPSED queries.
type TimerAPI = glTimerAPI

// ProgramBinaryAPI is optionally implemented by API providers supporting program binary caching.
type ProgramBinaryAPI = glProgramBinaryAPI

// ExternalImporter is optionally implemented by EGL hosts supporting DMA-BUF texture imports.
type ExternalImporter = glExternalImporter

// CUDAInterop registers textures with CUDA and copies CUDA planes into them for hosts whose context a CUDA device drives.
type CUDAInterop = glCUDAInterop

// Context owns retained OpenGL resources and executes driver.GPUFrame batches.
type Context = glGPUContext

// SwapchainMSAA manages a multisampled swapchain framebuffer and resolves it to a single-sampled FBO.
type SwapchainMSAA = glSwapchainMSAA

// Readback is the result of a texture or buffer readback executed in a frame.
type Readback struct {
	ID     uint64
	Pixels []byte
	ErrMsg string
}

// Error is a GPU error reported during frame execution.
type Error struct {
	Code    driver.GPUErrorCode
	Message string
}

// NewContext creates a new OpenGL GPU context over gl.
func NewContext(gl API, es bool, generation uint32, limits driver.GPULimits, features driver.GPUFeatures) *Context {
	return newGLGPUContext(gl, es, generation, limits, features)
}

func (c *glGPUContext) GL() API                                            { return c.gl }
func (c *glGPUContext) Generation() uint32                                 { return c.generation }
func (c *glGPUContext) Limits() driver.GPULimits                           { return c.limits }
func (c *glGPUContext) Features() driver.GPUFeatures                       { return c.features }
func (c *glGPUContext) SetHasDrawIndirect(v bool)                          { c.hasDrawIndirect = v }
func (c *glGPUContext) SetImporter(imp ExternalImporter)                   { c.importer = imp }
func (c *glGPUContext) SetCUDA(cu CUDAInterop)                             { c.cuda = cu }
func (c *glGPUContext) SetDefaultBlobCache(bc driver.GPUPipelineBlobCache) { c.defaultBlobCache = bc }

// SetSurfaceFormat sets the swapchain color format used for internal surface-color targets.
func (c *glGPUContext) SetSurfaceFormat(f driver.GPUTextureFormat) {
	if f != driver.GPUFormatUndefined {
		c.surfaceFormat = f
	}
}

// ImportedTextureCount reports how many currently live textures GPUOpImportTexture opened.
func (c *glGPUContext) ImportedTextureCount() int {
	n := 0
	for _, t := range c.textures {
		if t.imported {
			n++
		}
	}
	return n
}

func (c *glGPUContext) ExecuteFrame(frame driver.GPUFrame, defaultFBO uint32, surfaceW, surfaceH int32) ([]Readback, []Error) {
	return c.ExecuteFrameResolved(frame, nil, defaultFBO, surfaceW, surfaceH)
}

// ExecuteFrameResolved executes frame, drawing the swapchain's passes into msaa and resolving it into resolveFBO. They draw into resolveFBO while msaa has no framebuffer.
func (c *glGPUContext) ExecuteFrameResolved(frame driver.GPUFrame, msaa *SwapchainMSAA, resolveFBO uint32, surfaceW, surfaceH int32) ([]Readback, []Error) {
	rbs, errs := c.executeFrameResolved(frame, msaa, resolveFBO, surfaceW, surfaceH)
	var outRB []Readback
	if len(rbs) > 0 {
		outRB = make([]Readback, len(rbs))
		for i, rb := range rbs {
			outRB[i] = Readback{ID: rb.id, Pixels: rb.pixels, ErrMsg: rb.errMsg}
		}
	}
	var outErr []Error
	if len(errs) > 0 {
		outErr = make([]Error, len(errs))
		for i, e := range errs {
			outErr[i] = Error{Code: e.code, Message: e.message}
		}
	}
	return outRB, outErr
}

// RanOutOfMemory reports whether OpenGL ran out of memory at any time so far, in a frame or in what the host allocated itself. c draws nothing from there on, so the host reports the device lost.
func (c *glGPUContext) RanOutOfMemory() bool { return c.ranOutOfMemory() }

// HasMemory reports whether OpenGL has memory left, by filling a small buffer. A host asks before making a new context's first framebuffer: without any, NVIDIA's driver reports no error for a texture and crashes attaching it (#5489).
func (c *glGPUContext) HasMemory() bool {
	buf := c.gl.GenBuffer()
	c.gl.BindBuffer(gpuGLArrayBuffer, buf)
	c.gl.BufferData(gpuGLArrayBuffer, len(glZeroBytes), glZeroBytes[:], gpuGLStaticDraw)
	c.gl.BindBuffer(gpuGLArrayBuffer, 0)
	c.gl.DeleteBuffer(buf)
	return !c.ranOutOfMemory()
}

func (c *glGPUContext) DrainTimings(force bool) [][]driver.GPUPassTiming {
	return c.drainTimings(force)
}

func (c *glGPUContext) DestroyAll() {
	c.destroyAll()
}

func (m *glSwapchainMSAA) FBO() uint32    { return m.fbo }
func (m *glSwapchainMSAA) Reset()         { m.reset() }
func (m *glSwapchainMSAA) Release(gl API) { m.release(gl) }

// Ensure readies m at width × height and reports whether it has a framebuffer. Where OpenGL refuses it, it tries again only once an argument changes.
func (m *glSwapchainMSAA) Ensure(c *Context, width, height int32, samples int, colorFmt, depthFmt driver.GPUTextureFormat) bool {
	return m.ensure(c, width, height, samples, colorFmt, depthFmt) != 0
}

// ResolveTo resolves m into dstFBO again, as a host does whose framebuffer lost the last frame. Context.RanOutOfMemory says whether it could.
func (m *glSwapchainMSAA) ResolveTo(c *Context, dstFBO uint32, width, height int32) {
	_ = m.resolveTo(c, dstFBO, width, height)
}

// MergeLimits combines driver-queried GL limits with NSGo defaults.
func MergeLimits(maxTex, maxUBO, minUBOAlign, maxAttribs int32) driver.GPULimits {
	return mergeGPULimits(maxTex, maxUBO, minUBOAlign, maxAttribs)
}

// TextureFormatInfo maps a driver texture format to its OpenGL internal format, pixel format, and pixel type.
func TextureFormatInfo(f driver.GPUTextureFormat) (internalFmt int32, pixelFmt, pixelType uint32, bgraSwizzle, ok bool) {
	return glTextureFormatInfo(f)
}

// SupportsMSAA4x reports whether gl advertises at least 4 MSAA samples.
func SupportsMSAA4x(gl API) bool {
	return glSupportsMSAA4x(gl)
}

// FrameHasSwapchainPass reports whether any pass in frame targets the swapchain.
func FrameHasSwapchainPass(frame driver.GPUFrame) bool {
	return frameHasSwapchainPass(frame)
}

// FrameHasSurfaceReadback reports whether any op in frame reads back the surface.
func FrameHasSurfaceReadback(frame driver.GPUFrame) bool {
	return frameHasSurfaceReadback(frame)
}

// FrameNeedsSurfacePresent reports whether frame must run on the swapchain surface.
func FrameNeedsSurfacePresent(frame driver.GPUFrame) bool {
	return frameNeedsSurfacePresent(frame)
}

// ProbeCompressionFeatures determines BC, ETC2, and ASTC texture compression support from GL version and extensions.
func ProbeCompressionFeatures(exts map[string]bool, major, minor int32, es bool) (bc, etc2, astc bool, formats []driver.GPUTextureFormat) {
	if es {
		etc2 = true // Core in GLES 3.0.
		astc = (major > 3 || (major == 3 && minor >= 2)) || exts["GL_KHR_texture_compression_astc_ldr"]
	} else {
		etc2 = (major > 4 || (major == 4 && minor >= 3)) || exts["GL_ARB_ES3_compatibility"]
		astc = exts["GL_KHR_texture_compression_astc_ldr"]
	}
	hasS3TC := exts["GL_EXT_texture_compression_s3tc"]
	hasS3TCSRGB := exts["GL_EXT_texture_compression_s3tc_srgb"] || exts["GL_EXT_texture_sRGB"]
	hasBPTC := (!es && (major > 4 || (major == 4 && minor >= 2))) || exts["GL_ARB_texture_compression_bptc"] || exts["GL_EXT_texture_compression_bptc"]
	hasRGTC := !es || exts["GL_EXT_texture_compression_rgtc"] // Core in OpenGL 3.0.
	bc = hasS3TC && hasS3TCSRGB && hasBPTC
	if !(bc && hasRGTC) && (hasS3TC || hasBPTC || hasRGTC) {
		if hasS3TC {
			formats = append(formats, driver.GPUFormatBC1RGBAUnorm, driver.GPUFormatBC3RGBAUnorm)
			if hasS3TCSRGB {
				formats = append(formats, driver.GPUFormatBC1RGBAUnormSRGB, driver.GPUFormatBC3RGBAUnormSRGB)
			}
		}
		if hasRGTC {
			formats = append(formats, driver.GPUFormatBC4RUnorm, driver.GPUFormatBC5RGUnorm)
		}
		if hasBPTC {
			formats = append(formats, driver.GPUFormatBC6HRGBUfloat, driver.GPUFormatBC6HRGBFloat, driver.GPUFormatBC7RGBAUnorm, driver.GPUFormatBC7RGBAUnormSRGB)
		}
		if etc2 {
			formats = append(formats,
				driver.GPUFormatETC2RGB8Unorm, driver.GPUFormatETC2RGB8UnormSRGB,
				driver.GPUFormatETC2RGBA8Unorm, driver.GPUFormatETC2RGBA8UnormSRGB,
				driver.GPUFormatEACR11Unorm, driver.GPUFormatEACRG11Unorm,
			)
		}
		if astc {
			formats = append(formats, driver.GPUFormatASTC4x4Unorm, driver.GPUFormatASTC4x4UnormSRGB)
		}
	}
	return bc, etc2, astc, formats
}
