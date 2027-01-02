// Package webgl runs KindGPU views over WebGL 2 for the web backend and mini games (docs/architecture/gpu.md): the view's lifecycle (Controller), plain Go and testable anywhere, and the backend that plays its frames on a context it is given (Backend, js/wasm), with no DOM, so a host that has canvases but no document can use it.
package webgl

import (
	"encoding/binary"
	"fmt"
	"math"
	"strings"

	"github.com/nsgo-dev/nsgo/internal/driver"
	"github.com/nsgo-dev/nsgo/internal/shaderir"
	"github.com/nsgo-dev/nsgo/internal/shaderir/glsl"
)

// BackendKind identifies which browser GPU API backs a KindGPU view.
type BackendKind uint8

const (
	BackendNone BackendKind = iota
	BackendWebGPU
	BackendWebGL2
)

func (k BackendKind) String() string {
	switch k {
	case BackendWebGPU:
		return "webgpu"
	case BackendWebGL2:
		return "webgl2"
	default:
		return "none"
	}
}

// --- WebGL 2 constants and descriptor mappings ---

const (
	glNone                  uint32 = 0
	glTexture2D             uint32 = 0x0DE1
	glTexture3D             uint32 = 0x806F
	glTextureCubeMap        uint32 = 0x8513
	glTextureCubeMapPosX    uint32 = 0x8515
	glTexture2DArray        uint32 = 0x8C1A
	glArrayBuffer           uint32 = 0x8892
	glElementArrayBuffer    uint32 = 0x8893
	glUniformBuffer         uint32 = 0x8A11
	glCopyReadBuffer        uint32 = 0x8F36
	glCopyWriteBuffer       uint32 = 0x8F37
	glPixelUnpackBuffer     uint32 = 0x88EC
	glStaticDraw            uint32 = 0x88E4
	glDynamicDraw           uint32 = 0x88E8
	glStreamDraw            uint32 = 0x88E0
	glFramebuffer           uint32 = 0x8D40
	glReadFramebuffer       uint32 = 0x8CA8
	glDrawFramebuffer       uint32 = 0x8CA9
	glRenderbuffer          uint32 = 0x8D41
	glColorAttachment0      uint32 = 0x8CE0
	glDepthAttachment       uint32 = 0x8D00
	glDepthStencilAttach    uint32 = 0x821A
	glColorBufferBit        uint32 = 0x4000
	glDepthBufferBit        uint32 = 0x0100
	glStencilBufferBit      uint32 = 0x0400
	glColorEnum             uint32 = 0x1800
	glDepthStencilEnum      uint32 = 0x84F9
	glInvalidIndex          uint32 = 0xFFFFFFFF
	glTexture0              uint32 = 0x84C0
	glUnpackAlignment       uint32 = 0x0CF5
	glUnpackRowLength       uint32 = 0x0CF2
	glUnpackImageHeight     uint32 = 0x806E
	glUnpackFlipYWebGL      uint32 = 0x9240
	glUnpackPremultWebGL    uint32 = 0x9241
	glTextureMinFilter      uint32 = 0x2801
	glTextureMagFilter      uint32 = 0x2800
	glTextureWrapS          uint32 = 0x2802
	glTextureWrapT          uint32 = 0x2803
	glTextureWrapR          uint32 = 0x8072
	glTextureCompareMode    uint32 = 0x884C
	glTextureCompareFunc    uint32 = 0x884D
	glCompareRefToTexture   uint32 = 0x884E
	glNearest               uint32 = 0x2600
	glLinear                uint32 = 0x2601
	glNearestMipmapNearest  uint32 = 0x2700
	glLinearMipmapNearest   uint32 = 0x2701
	glNearestMipmapLinear   uint32 = 0x2702
	glLinearMipmapLinear    uint32 = 0x2703
	glClampToEdge           uint32 = 0x812F
	glRepeat                uint32 = 0x2901
	glMirroredRepeat        uint32 = 0x8370
	glPoints                uint32 = 0x0000
	glLines                 uint32 = 0x0001
	glLineStrip             uint32 = 0x0003
	glTriangles             uint32 = 0x0004
	glTriangleStrip         uint32 = 0x0005
	glCW                    uint32 = 0x0900
	glCCW                   uint32 = 0x0901
	glFront                 uint32 = 0x0404
	glBack                  uint32 = 0x0405
	glCullFaceEnable        uint32 = 0x0B44
	glDepthTest             uint32 = 0x0B71
	glScissorTest           uint32 = 0x0C11
	glBlendEnable           uint32 = 0x0BE2
	glPolygonOffsetFill     uint32 = 0x8037
	glNever                 uint32 = 0x0200
	glLess                  uint32 = 0x0201
	glEqual                 uint32 = 0x0202
	glLequal                uint32 = 0x0203
	glGreater               uint32 = 0x0204
	glNotequal              uint32 = 0x0205
	glGequal                uint32 = 0x0206
	glAlways                uint32 = 0x0207
	glZero                  uint32 = 0
	glOne                   uint32 = 1
	glSrcColor              uint32 = 0x0300
	glOneMinusSrcColor      uint32 = 0x0301
	glSrcAlpha              uint32 = 0x0302
	glOneMinusSrcAlpha      uint32 = 0x0303
	glDstAlpha              uint32 = 0x0304
	glOneMinusDstAlpha      uint32 = 0x0305
	glDstColor              uint32 = 0x0306
	glOneMinusDstColor      uint32 = 0x0307
	glConstantColor         uint32 = 0x8001
	glOneMinusConstantColor uint32 = 0x8002
	glFuncAdd               uint32 = 0x8006
	glFuncSubtract          uint32 = 0x800A
	glFuncReverseSubtract   uint32 = 0x800B
	glMin                   uint32 = 0x8007
	glMax                   uint32 = 0x8008
	glUnsignedByte          uint32 = 0x1401
	glUnsignedShort         uint32 = 0x1403
	glInt                   uint32 = 0x1404
	glUnsignedInt           uint32 = 0x1405
	glFloat                 uint32 = 0x1406
	glHalfFloat             uint32 = 0x140B
	glUnsignedInt248        uint32 = 0x84FA
	glRed                   uint32 = 0x1903
	glFramebufferComplete   uint32 = 0x8CD5
	glRG                    uint32 = 0x8227
	glRGBA                  uint32 = 0x1908
	glDepthComponent        uint32 = 0x1902
	glR8                    uint32 = 0x8229
	glRG8                   uint32 = 0x822B
	glRGBA8                 uint32 = 0x8058
	glSRGB8Alpha8           uint32 = 0x8C43
	glRGBA16F               uint32 = 0x881A
	glR16F                  uint32 = 0x822D
	glRG16F                 uint32 = 0x822F
	glR16                   uint32 = 0x822A
	glRG16                  uint32 = 0x822C
	glRGBA16                uint32 = 0x805B
	glRGBA32F               uint32 = 0x8814
	glR32F                  uint32 = 0x822E
	glR11FG11FB10F          uint32 = 0x8C3A
	glUnsignedInt10F11F11F  uint32 = 0x8C3B
	glRGB                   uint32 = 0x1907
	glCompressedRGBADXT1    uint32 = 0x83F1
	glCompressedSRGBADXT1   uint32 = 0x8C4D
	glCompressedRGBADXT5    uint32 = 0x83F3
	glCompressedSRGBADXT5   uint32 = 0x8C4F
	glCompressedRGBABPTC    uint32 = 0x8E8C
	glCompressedSRGBABPTC   uint32 = 0x8E8D
	glCompressedRGBBPTCSF   uint32 = 0x8E8E
	glCompressedRGBBPTCUF   uint32 = 0x8E8F
	glCompressedRedRGTC1    uint32 = 0x8DBB
	glCompressedRGRGTC2     uint32 = 0x8DBD
	glCompressedR11EAC      uint32 = 0x9270
	glCompressedRG11EAC     uint32 = 0x9272
	glCompressedRGB8ETC2    uint32 = 0x9274
	glCompressedSRGB8ETC2   uint32 = 0x9275
	glCompressedRGBA8ETC2   uint32 = 0x9278
	glCompressedSRGB8A8ETC2 uint32 = 0x9279
	glCompressedASTC4x4     uint32 = 0x93B0
	glCompressedSRGBAASTC4  uint32 = 0x93D0
	glDepthComponent24      uint32 = 0x81A6
	glDepth24Stencil8       uint32 = 0x88F0
	glDepthComponent32F     uint32 = 0x8CAC
	glVertexShader          uint32 = 0x8B31
	glFragmentShader        uint32 = 0x8B30
	glCompileStatus         uint32 = 0x8B81
	glLinkStatus            uint32 = 0x8B82
	glMaxTextureSize        uint32 = 0x0D33
	glMax3DTextureSize      uint32 = 0x8073
	glMaxUniformBlockSize   uint32 = 0x8A30
	glMaxVertexAttribs      uint32 = 0x8869
	glMaxDrawBuffers        uint32 = 0x8824
	glMaxColorAttachments   uint32 = 0x8CDF
	glUniformBufOffsetAlign uint32 = 0x8A34
	glQueryResult           uint32 = 0x8866
	glQueryResultAvailable  uint32 = 0x8867
	glTimeElapsedEXT        uint32 = 0x88BF
	glGPUDisjointEXT        uint32 = 0x8FBB
)

type glTextureFormatInfo struct {
	InternalFormat uint32
	Format         uint32
	Type           uint32
	BytesPerPixel  uint32
	IsDepth        bool
	HasStencil     bool
	IsCompressed   bool
}

func glFormatInfo(f driver.GPUTextureFormat) glTextureFormatInfo {
	switch f {
	case driver.GPUFormatRGBA8UnormSRGB, driver.GPUFormatBGRA8UnormSRGB:
		return glTextureFormatInfo{glSRGB8Alpha8, glRGBA, glUnsignedByte, 4, false, false, false}
	case driver.GPUFormatRG8Unorm:
		return glTextureFormatInfo{glRG8, glRG, glUnsignedByte, 2, false, false, false}
	case driver.GPUFormatR8Unorm:
		return glTextureFormatInfo{glR8, glRed, glUnsignedByte, 1, false, false, false}
	case driver.GPUFormatRGBA16Float:
		return glTextureFormatInfo{glRGBA16F, glRGBA, glHalfFloat, 8, false, false, false}
	case driver.GPUFormatR16Unorm:
		return glTextureFormatInfo{glR16, glRed, glUnsignedShort, 2, false, false, false}
	case driver.GPUFormatRG16Unorm:
		return glTextureFormatInfo{glRG16, glRG, glUnsignedShort, 4, false, false, false}
	case driver.GPUFormatRGBA16Unorm:
		return glTextureFormatInfo{glRGBA16, glRGBA, glUnsignedShort, 8, false, false, false}
	case driver.GPUFormatR16Float:
		return glTextureFormatInfo{glR16F, glRed, glHalfFloat, 2, false, false, false}
	case driver.GPUFormatRG16Float:
		return glTextureFormatInfo{glRG16F, glRG, glHalfFloat, 4, false, false, false}
	case driver.GPUFormatRGBA32Float:
		return glTextureFormatInfo{glRGBA32F, glRGBA, glFloat, 16, false, false, false}
	case driver.GPUFormatR32Float:
		return glTextureFormatInfo{glR32F, glRed, glFloat, 4, false, false, false}
	case driver.GPUFormatRG11B10Float:
		return glTextureFormatInfo{glR11FG11FB10F, glRGB, glUnsignedInt10F11F11F, 4, false, false, false}
	case driver.GPUFormatBC1RGBAUnorm:
		return glTextureFormatInfo{glCompressedRGBADXT1, 0, 0, 0, false, false, true}
	case driver.GPUFormatBC1RGBAUnormSRGB:
		return glTextureFormatInfo{glCompressedSRGBADXT1, 0, 0, 0, false, false, true}
	case driver.GPUFormatBC3RGBAUnorm:
		return glTextureFormatInfo{glCompressedRGBADXT5, 0, 0, 0, false, false, true}
	case driver.GPUFormatBC3RGBAUnormSRGB:
		return glTextureFormatInfo{glCompressedSRGBADXT5, 0, 0, 0, false, false, true}
	case driver.GPUFormatBC4RUnorm:
		return glTextureFormatInfo{glCompressedRedRGTC1, 0, 0, 0, false, false, true}
	case driver.GPUFormatBC5RGUnorm:
		return glTextureFormatInfo{glCompressedRGRGTC2, 0, 0, 0, false, false, true}
	case driver.GPUFormatBC6HRGBUfloat:
		return glTextureFormatInfo{glCompressedRGBBPTCUF, 0, 0, 0, false, false, true}
	case driver.GPUFormatBC6HRGBFloat:
		return glTextureFormatInfo{glCompressedRGBBPTCSF, 0, 0, 0, false, false, true}
	case driver.GPUFormatBC7RGBAUnorm:
		return glTextureFormatInfo{glCompressedRGBABPTC, 0, 0, 0, false, false, true}
	case driver.GPUFormatBC7RGBAUnormSRGB:
		return glTextureFormatInfo{glCompressedSRGBABPTC, 0, 0, 0, false, false, true}
	case driver.GPUFormatETC2RGB8Unorm:
		return glTextureFormatInfo{glCompressedRGB8ETC2, 0, 0, 0, false, false, true}
	case driver.GPUFormatETC2RGB8UnormSRGB:
		return glTextureFormatInfo{glCompressedSRGB8ETC2, 0, 0, 0, false, false, true}
	case driver.GPUFormatETC2RGBA8Unorm:
		return glTextureFormatInfo{glCompressedRGBA8ETC2, 0, 0, 0, false, false, true}
	case driver.GPUFormatETC2RGBA8UnormSRGB:
		return glTextureFormatInfo{glCompressedSRGB8A8ETC2, 0, 0, 0, false, false, true}
	case driver.GPUFormatEACR11Unorm:
		return glTextureFormatInfo{glCompressedR11EAC, 0, 0, 0, false, false, true}
	case driver.GPUFormatEACRG11Unorm:
		return glTextureFormatInfo{glCompressedRG11EAC, 0, 0, 0, false, false, true}
	case driver.GPUFormatASTC4x4Unorm:
		return glTextureFormatInfo{glCompressedASTC4x4, 0, 0, 0, false, false, true}
	case driver.GPUFormatASTC4x4UnormSRGB:
		return glTextureFormatInfo{glCompressedSRGBAASTC4, 0, 0, 0, false, false, true}
	case driver.GPUFormatDepth24Plus:
		return glTextureFormatInfo{glDepthComponent24, glDepthComponent, glUnsignedInt, 4, true, false, false}
	case driver.GPUFormatDepth24PlusStencil8:
		return glTextureFormatInfo{glDepth24Stencil8, glDepthStencilEnum, glUnsignedInt248, 4, true, true, false}
	case driver.GPUFormatDepth32Float:
		return glTextureFormatInfo{glDepthComponent32F, glDepthComponent, glFloat, 4, true, false, false}
	default:
		// RGBA8Unorm and BGRA8Unorm both map to RGBA8 in WebGL 2.
		return glTextureFormatInfo{glRGBA8, glRGBA, glUnsignedByte, 4, false, false, false}
	}
}

func glTextureTarget(d driver.GPUTextureDimension) uint32 {
	switch d {
	case driver.GPUDimCube:
		return glTextureCubeMap
	case driver.GPUDim2DArray:
		return glTexture2DArray
	case driver.GPUDim3D:
		return glTexture3D
	default:
		return glTexture2D
	}
}

func glBufferTarget(u driver.GPUBufferUsage) uint32 {
	switch {
	case u&driver.GPUBufferUniform != 0:
		return glUniformBuffer
	case u&driver.GPUBufferIndex != 0 && u&driver.GPUBufferVertex == 0:
		return glElementArrayBuffer
	default:
		return glArrayBuffer
	}
}

type glVertexAttr struct {
	Components int
	GLType     uint32
	Normalized bool
	Integer    bool
}

func glVertexAttrInfo(f driver.GPUVertexFormat) glVertexAttr {
	switch f {
	case driver.GPUVertexFloat32:
		return glVertexAttr{1, glFloat, false, false}
	case driver.GPUVertexFloat32x2:
		return glVertexAttr{2, glFloat, false, false}
	case driver.GPUVertexFloat32x3:
		return glVertexAttr{3, glFloat, false, false}
	case driver.GPUVertexFloat32x4:
		return glVertexAttr{4, glFloat, false, false}
	case driver.GPUVertexSint32:
		return glVertexAttr{1, glInt, false, true}
	case driver.GPUVertexSint32x2:
		return glVertexAttr{2, glInt, false, true}
	case driver.GPUVertexSint32x3:
		return glVertexAttr{3, glInt, false, true}
	case driver.GPUVertexSint32x4:
		return glVertexAttr{4, glInt, false, true}
	case driver.GPUVertexUint32:
		return glVertexAttr{1, glUnsignedInt, false, true}
	case driver.GPUVertexUint32x2:
		return glVertexAttr{2, glUnsignedInt, false, true}
	case driver.GPUVertexUint32x3:
		return glVertexAttr{3, glUnsignedInt, false, true}
	case driver.GPUVertexUint32x4:
		return glVertexAttr{4, glUnsignedInt, false, true}
	case driver.GPUVertexUnorm8x4:
		return glVertexAttr{4, glUnsignedByte, true, false}
	default:
		return glVertexAttr{4, glFloat, false, false}
	}
}

func glPrimitiveMode(t driver.GPUPrimitiveTopology) uint32 {
	switch t {
	case driver.GPUTopologyTriangleStrip:
		return glTriangleStrip
	case driver.GPUTopologyLineList:
		return glLines
	case driver.GPUTopologyLineStrip:
		return glLineStrip
	case driver.GPUTopologyPointList:
		return glPoints
	default:
		return glTriangles
	}
}

// glRowsDown is the glsl.RowsUniform of a pass that draws into a texture. Every texture holds its top row first, whether a pass drew it or an upload wrote it; the canvas's framebuffer keeps WebGL's order, bottom row first.
const glRowsDown = -1

// glFrontFace returns the winding of f in a target whose glsl.RowsUniform is rows: mirroring y reverses it.
func glFrontFace(f driver.GPUFrontFace, rows int) uint32 {
	if (f == driver.GPUFrontCW) != (rows == glRowsDown) {
		return glCW
	}
	return glCCW
}

func glCullFace(c driver.GPUCullMode) (enabled bool, face uint32) {
	switch c {
	case driver.GPUCullFront:
		return true, glFront
	case driver.GPUCullBack:
		return true, glBack
	default:
		return false, glBack
	}
}

func glCompareFunc(c driver.GPUCompareFunc) uint32 {
	switch c {
	case driver.GPUCompareNever:
		return glNever
	case driver.GPUCompareLess:
		return glLess
	case driver.GPUCompareEqual:
		return glEqual
	case driver.GPUCompareLessEqual:
		return glLequal
	case driver.GPUCompareGreater:
		return glGreater
	case driver.GPUCompareNotEqual:
		return glNotequal
	case driver.GPUCompareGreaterEqual:
		return glGequal
	case driver.GPUCompareAlways:
		return glAlways
	default:
		return glLess
	}
}

func glBlendFactor(f driver.GPUBlendFactor) uint32 {
	switch f {
	case driver.GPUBlendZero:
		return glZero
	case driver.GPUBlendOne:
		return glOne
	case driver.GPUBlendSrc:
		return glSrcColor
	case driver.GPUBlendOneMinusSrc:
		return glOneMinusSrcColor
	case driver.GPUBlendSrcAlpha:
		return glSrcAlpha
	case driver.GPUBlendOneMinusSrcAlpha:
		return glOneMinusSrcAlpha
	case driver.GPUBlendDst:
		return glDstColor
	case driver.GPUBlendOneMinusDst:
		return glOneMinusDstColor
	case driver.GPUBlendDstAlpha:
		return glDstAlpha
	case driver.GPUBlendOneMinusDstAlpha:
		return glOneMinusDstAlpha
	case driver.GPUBlendConstant:
		return glConstantColor
	case driver.GPUBlendOneMinusConstant:
		return glOneMinusConstantColor
	default:
		return glOne
	}
}

func glBlendEq(op driver.GPUBlendOperation) uint32 {
	switch op {
	case driver.GPUBlendSubtract:
		return glFuncSubtract
	case driver.GPUBlendReverseSubtract:
		return glFuncReverseSubtract
	case driver.GPUBlendMin:
		return glMin
	case driver.GPUBlendMax:
		return glMax
	default:
		return glFuncAdd
	}
}

func glWrapMode(m driver.GPUAddressMode) uint32 {
	switch m {
	case driver.GPUAddressRepeat:
		return glRepeat
	case driver.GPUAddressMirrorRepeat:
		return glMirroredRepeat
	default:
		return glClampToEdge
	}
}

func glMinFilter(minF, mipF driver.GPUFilterMode, hasMips bool) uint32 {
	if !hasMips {
		if minF == driver.GPUFilterLinear {
			return glLinear
		}
		return glNearest
	}
	if minF == driver.GPUFilterLinear {
		if mipF == driver.GPUFilterLinear {
			return glLinearMipmapLinear
		}
		return glLinearMipmapNearest
	}
	if mipF == driver.GPUFilterLinear {
		return glNearestMipmapLinear
	}
	return glNearestMipmapNearest
}

func glMagFilter(magF driver.GPUFilterMode) uint32 {
	if magF == driver.GPUFilterLinear {
		return glLinear
	}
	return glNearest
}

func glIndexType(f driver.GPUIndexFormat) (glType uint32, elemBytes uint64) {
	if f == driver.GPUIndexUint32 {
		return glUnsignedInt, 4
	}
	return glUnsignedShort, 2
}

// glViewportY is the window y of a viewport counted from the top of the target whose glsl.RowsUniform is rows.
func glViewportY(y, height float32, rows int) int {
	if rows == glRowsDown {
		return int(math.Round(float64(y)))
	}
	return rows - int(math.Round(float64(y+height)))
}

// glScissorY is the window y of a scissor counted from the top of the target whose glsl.RowsUniform is rows.
func glScissorY(y, height int32, rows int) int {
	if rows == glRowsDown {
		return int(y)
	}
	return rows - int(y+height)
}

// glFlipRowsRGBA flips an RGBA image vertically in place (converting bottom-up WebGL readPixels output into top-down image.RGBA order).
func glFlipRowsRGBA(pix []byte, width, height int) {
	rowBytes := width * 4
	if rowBytes <= 0 || height <= 1 || len(pix) < rowBytes*height {
		return
	}
	tmp := make([]byte, rowBytes)
	for top, bot := 0, height-1; top < bot; top, bot = top+1, bot-1 {
		topOff := top * rowBytes
		botOff := bot * rowBytes
		copy(tmp, pix[topOff:topOff+rowBytes])
		copy(pix[topOff:topOff+rowBytes], pix[botOff:botOff+rowBytes])
		copy(pix[botOff:botOff+rowBytes], tmp)
	}
}

// MipDim returns the dimension of mip level m for a base texture size, clamped to at least 1 per the WebGPU and WebGL 2 specifications.
func MipDim(base, mip uint32) uint32 {
	if base == 0 {
		return 1
	}
	d := base >> mip
	if d == 0 {
		return 1
	}
	return d
}

// isSwapchainPass reports whether pass targets the default canvas swapchain rather than offscreen render-target textures (including depth-only passes).
func isSwapchainPass(pass driver.GPUPass) bool {
	if pass.IsCompute {
		return false
	}
	if len(pass.ColorAttachments) > 0 {
		for _, ca := range pass.ColorAttachments {
			if ca.Texture == 0 {
				return true
			}
		}
		return false
	}
	return pass.DepthStencil == nil || pass.DepthStencil.Texture == 0
}

// passNeedsSurfaceScratch reports whether pass draws a surface color attachment
// through an internal top-row-first color target because it also binds
// offscreen color or depth attachments, which WebGL cannot attach to the
// default framebuffer.
func passNeedsSurfaceScratch(pass driver.GPUPass) bool {
	if pass.IsCompute || !isSwapchainPass(pass) || len(pass.ColorAttachments) == 0 {
		return false
	}
	if pass.DepthStencil != nil && pass.DepthStencil.Texture != 0 {
		return true
	}
	return len(pass.ColorAttachments) > 1
}

// surfaceScratchSamples returns the sample count an internal surface-color
// target must match so every attachment on passFBO shares one sample count.
func surfaceScratchSamples(pass driver.GPUPass, sampleOf func(driver.GPUID) int) int {
	for _, ca := range pass.ColorAttachments {
		if ca.Texture == 0 {
			continue
		}
		if n := sampleOf(ca.Texture); n > 0 {
			return max(n, 1)
		}
	}
	if pass.DepthStencil != nil && pass.DepthStencil.Texture != 0 {
		if n := sampleOf(pass.DepthStencil.Texture); n > 0 {
			return max(n, 1)
		}
	}
	return 1
}

const webgl2EmptyFragSource = "#version 300 es\nprecision highp float;\nvoid main() {}\n"

// glslCompilePipeline wraps glsl.CompilePipeline so unit tests can count IR translations and assert zero calls on warm CachedArtifacts hits.
var glslCompilePipeline = glsl.CompilePipeline

func compileWebGL2Shaders(vs, fs driver.GPUShaderStage) (glsl.PipelineSource, error) {
	return compileWebGL2ShadersWithCache(vs, fs, nil)
}

// compileWebGL2ShadersWithCache resolves WebGL 2 GLSL ES 3.00 sources and binding tables, bypassing glsl.CompilePipeline whenever art carries valid pre-translated GLSL ES 3.00 artifacts.
func compileWebGL2ShadersWithCache(vs, fs driver.GPUShaderStage, art *driver.GPUPipelineArtifacts) (glsl.PipelineSource, error) {
	if art != nil && strings.HasPrefix(art.GLESVertexSource, "#version 300 es") && len(art.GLESStorageBuffers) == 0 && len(art.GLESStorageImages) == 0 {
		wantFrag := fs.IR != nil || (vs.IR == nil && art.GLESFragmentSource != "")
		if !wantFrag || strings.HasPrefix(art.GLESFragmentSource, "#version 300 es") {
			fragSrc := art.GLESFragmentSource
			if !wantFrag || fragSrc == "" {
				fragSrc = webgl2EmptyFragSource
			}
			out := glsl.PipelineSource{
				VertexSource:   art.GLESVertexSource,
				FragmentSource: fragSrc,
			}
			if len(art.GLESUniformBlocks) > 0 {
				out.UniformBlocks = make([]glsl.UniformBlockSlot, len(art.GLESUniformBlocks))
				for i, u := range art.GLESUniformBlocks {
					out.UniformBlocks[i] = glsl.UniformBlockSlot{
						Group:     u.Group,
						Binding:   u.Binding,
						BlockName: u.BlockName,
						Slot:      u.Slot,
					}
				}
			}
			if len(art.GLESSamplerPairs) > 0 {
				out.SamplerPairs = make([]glsl.SamplerPair, len(art.GLESSamplerPairs))
				for i, sp := range art.GLESSamplerPairs {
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
			return out, nil
		}
	}
	if vs.IR == nil {
		return glsl.PipelineSource{}, fmt.Errorf("webgl2: vertex shader IR is nil")
	}
	if fs.IR == nil {
		src, err := glslCompilePipeline(vs.IR, glsl.GLSLVersionES300)
		if err != nil {
			return glsl.PipelineSource{}, err
		}
		if src.FragmentSource == "" {
			src.FragmentSource = webgl2EmptyFragSource
		}
		return src, nil
	}
	if vs.IR == fs.IR {
		src, err := glslCompilePipeline(vs.IR, glsl.GLSLVersionES300)
		if err != nil {
			return glsl.PipelineSource{}, err
		}
		if src.FragmentSource == "" {
			src.FragmentSource = webgl2EmptyFragSource
		}
		return src, nil
	}
	vSrc, err := glslCompilePipeline(vs.IR, glsl.GLSLVersionES300)
	if err != nil {
		return glsl.PipelineSource{}, fmt.Errorf("webgl2 vertex: %w", err)
	}
	fSrc, err := glslCompilePipeline(fs.IR, glsl.GLSLVersionES300)
	if err != nil {
		return glsl.PipelineSource{}, fmt.Errorf("webgl2 fragment: %w", err)
	}
	// Merge uniform block slots and sampler pairs from both stages.
	out := glsl.PipelineSource{
		VertexSource:   vSrc.VertexSource,
		FragmentSource: fSrc.FragmentSource,
	}
	if out.FragmentSource == "" {
		out.FragmentSource = webgl2EmptyFragSource
	}
	seenUB := map[[2]uint32]bool{}
	var nextSlot uint32
	for _, ub := range append(vSrc.UniformBlocks, fSrc.UniformBlocks...) {
		k := [2]uint32{ub.Group, ub.Binding}
		if seenUB[k] {
			continue
		}
		seenUB[k] = true
		ub.Slot = nextSlot
		nextSlot++
		out.UniformBlocks = append(out.UniformBlocks, ub)
	}
	seenSP := map[string]bool{}
	var nextUnit uint32
	for _, sp := range append(vSrc.SamplerPairs, fSrc.SamplerPairs...) {
		if seenSP[sp.Name] {
			continue
		}
		seenSP[sp.Name] = true
		sp.Unit = nextUnit
		nextUnit++
		out.SamplerPairs = append(out.SamplerPairs, sp)
	}
	return out, nil
}

// --- Pure-Go GPU view lifecycle state machine ---

// State is where a GPU view is in its lifecycle.
type State uint8

const (
	StateUninitialized State = iota
	StateInitializing
	StateReady
	StateLost
	StateDestroyed
)

// ResourceCounts are counts of GPU resources by kind.
type ResourceCounts struct {
	Buffers          int
	Textures         int
	Samplers         int
	BindGroupLayouts int
	BindGroups       int
	Pipelines        int
}

// Controller manages the portable lifecycle, pixel sizing, generation tracking, and resource accounting for one mounted KindGPU view.
type Controller struct {
	viewID        driver.NodeID
	Config        driver.GPUViewConfig
	configured    bool
	State         State
	Backend       BackendKind
	Generation    uint32
	surfaceFormat driver.GPUTextureFormat
	limits        driver.GPULimits
	features      driver.GPUFeatures
	adapter       driver.GPUAdapterInfo
	Width         int
	Height        int
	cssWidth      driver.Points
	cssHeight     driver.Points
	pixelRatio    float32

	buffers    map[driver.GPUID]struct{}
	textures   map[driver.GPUID]struct{}
	samplers   map[driver.GPUID]struct{}
	layouts    map[driver.GPUID]struct{}
	bindGroups map[driver.GPUID]struct{}
	pipelines  map[driver.GPUID]struct{}
}

// NewController returns the controller of KindGPU view id, uninitialized.
func NewController(id driver.NodeID) *Controller {
	return &Controller{
		viewID:     id,
		Width:      1,
		Height:     1,
		pixelRatio: 1,
		buffers:    map[driver.GPUID]struct{}{},
		textures:   map[driver.GPUID]struct{}{},
		samplers:   map[driver.GPUID]struct{}{},
		layouts:    map[driver.GPUID]struct{}{},
		bindGroups: map[driver.GPUID]struct{}{},
		pipelines:  map[driver.GPUID]struct{}{},
	}
}

// Configure sets the view's formats and sample count (ItemGPU).
func (c *Controller) Configure(cfg driver.GPUViewConfig) {
	c.Config = cfg
	c.configured = true
}

func gpuPixelDimensions(cssW, cssH driver.Points, pixelRatio float32) (int, int) {
	ratio := float64(pixelRatio)
	if ratio <= 0 || math.IsNaN(ratio) {
		ratio = 1
	}
	w := int(math.Round(float64(cssW) * ratio))
	h := int(math.Round(float64(cssH) * ratio))
	if w <= 0 {
		w = 1
	}
	if h <= 0 {
		h = 1
	}
	return w, h
}

// Resize updates the controller's physical pixel dimensions and returns a GPUEventResize when the view is already ready and the size changed.
func (c *Controller) Resize(cssW, cssH driver.Points, pixelRatio float32) (w, h int, changed bool, ev *driver.GPUEvent) {
	c.cssWidth, c.cssHeight = cssW, cssH
	if pixelRatio > 0 {
		c.pixelRatio = pixelRatio
	}
	nw, nh := gpuPixelDimensions(cssW, cssH, c.pixelRatio)
	if nw == c.Width && nh == c.Height {
		return nw, nh, false, nil
	}
	c.Width, c.Height = nw, nh
	if c.State == StateReady {
		ev = &driver.GPUEvent{
			Kind:       driver.GPUEventResize,
			Generation: c.Generation,
			Width:      nw,
			Height:     nh,
		}
	}
	return nw, nh, true, ev
}

// BeginInit starts initializing the view, reporting false when it is initializing, ready or destroyed.
func (c *Controller) BeginInit() bool {
	if c.State == StateDestroyed || c.State == StateInitializing || c.State == StateReady {
		return false
	}
	c.State = StateInitializing
	return true
}

// Limits returns the device limits recorded when the controller became ready.
func (c *Controller) Limits() driver.GPULimits { return c.limits }

// MarkReady transitions to Ready, bumps the device generation, and returns the GPUEventDeviceReady payload (nil if already destroyed).
func (c *Controller) MarkReady(backend BackendKind, surfaceFmt driver.GPUTextureFormat, limits driver.GPULimits, features driver.GPUFeatures, adapter driver.GPUAdapterInfo) *driver.GPUEvent {
	if c.State == StateDestroyed {
		return nil
	}
	c.clearTrackedResources()
	c.Backend = backend
	c.State = StateReady
	c.Generation++
	if surfaceFmt == driver.GPUFormatUndefined {
		surfaceFmt = driver.GPUFormatRGBA8Unorm
	}
	c.surfaceFormat = surfaceFmt
	c.limits = limits
	c.features = features
	c.adapter = adapter
	c.adapter.API = driver.GPUAPIWebGL2
	if backend == BackendWebGPU {
		c.adapter.API = driver.GPUAPIWebGPU
	}
	return &driver.GPUEvent{
		Kind:          driver.GPUEventDeviceReady,
		Generation:    c.Generation,
		Width:         c.Width,
		Height:        c.Height,
		SurfaceFormat: c.surfaceFormat,
		Limits:        c.limits,
		Features:      c.features,
		Adapter:       c.adapter,
	}
}

// MarkLost transitions to Lost, clears tracked live resources, and returns the GPUEventDeviceLost payload (nil if not currently Ready or already Destroyed).
func (c *Controller) MarkLost(reason driver.GPUDeviceLostReason, message string) *driver.GPUEvent {
	if c.State == StateDestroyed || c.State == StateLost {
		return nil
	}
	gen := c.Generation
	c.State = StateLost
	c.clearTrackedResources()
	return &driver.GPUEvent{
		Kind:       driver.GPUEventDeviceLost,
		Generation: gen,
		LostReason: reason,
		Message:    message,
	}
}

// MakeError returns an error event of the live generation, nil once the view is destroyed.
func (c *Controller) MakeError(code driver.GPUErrorCode, message string) *driver.GPUEvent {
	if c.State == StateDestroyed {
		return nil
	}
	return &driver.GPUEvent{
		Kind:       driver.GPUEventError,
		Generation: c.Generation,
		ErrorCode:  code,
		Message:    message,
	}
}

// AcceptFrame checks whether frame targets the live generation and records resource create/destroy ops for leak accounting.
func (c *Controller) AcceptFrame(frame driver.GPUFrame) bool {
	if c.State != StateReady {
		return false
	}
	if frame.Generation != 0 && frame.Generation != c.Generation {
		return false
	}
	for _, op := range frame.Ops {
		switch op.Kind {
		case driver.GPUOpCreateBuffer:
			c.buffers[op.ID] = struct{}{}
		case driver.GPUOpDestroyBuffer:
			delete(c.buffers, op.ID)
		case driver.GPUOpCreateTexture, driver.GPUOpCreateTextureFromSource:
			c.textures[op.ID] = struct{}{}
		case driver.GPUOpDestroyTexture:
			delete(c.textures, op.ID)
		case driver.GPUOpCreateSampler:
			c.samplers[op.ID] = struct{}{}
		case driver.GPUOpDestroySampler:
			delete(c.samplers, op.ID)
		case driver.GPUOpCreateBindGroupLayout:
			c.layouts[op.ID] = struct{}{}
		case driver.GPUOpDestroyBindGroupLayout:
			delete(c.layouts, op.ID)
		case driver.GPUOpCreateBindGroup:
			c.bindGroups[op.ID] = struct{}{}
		case driver.GPUOpDestroyBindGroup:
			delete(c.bindGroups, op.ID)
		case driver.GPUOpCreatePipeline:
			c.pipelines[op.ID] = struct{}{}
		case driver.GPUOpDestroyPipeline:
			delete(c.pipelines, op.ID)
		}
	}
	return true
}

// ResourceCounts are how many of each resource the app's frames left alive.
func (c *Controller) ResourceCounts() ResourceCounts {
	return ResourceCounts{
		Buffers:          len(c.buffers),
		Textures:         len(c.textures),
		Samplers:         len(c.samplers),
		BindGroupLayouts: len(c.layouts),
		BindGroups:       len(c.bindGroups),
		Pipelines:        len(c.pipelines),
	}
}

func (c *Controller) clearTrackedResources() {
	clear(c.buffers)
	clear(c.textures)
	clear(c.samplers)
	clear(c.layouts)
	clear(c.bindGroups)
	clear(c.pipelines)
}

// Destroy ends the view for good.
func (c *Controller) Destroy() {
	c.State = StateDestroyed
	c.Backend = BackendNone
	c.clearTrackedResources()
}

// resolveDynamicOffsets returns the ordered dynamic offsets for a bind group layout's entries that declare HasDynamicOffset.
func resolveDynamicOffsets(layout []driver.GPUBindGroupLayoutEntry, dynamicOffsets []uint32) map[uint32]uint32 {
	if len(dynamicOffsets) == 0 || len(layout) == 0 {
		return nil
	}
	out := make(map[uint32]uint32, len(dynamicOffsets))
	idx := 0
	for _, le := range layout {
		if le.HasDynamicOffset && idx < len(dynamicOffsets) {
			out[le.Binding] = dynamicOffsets[idx]
			idx++
		}
	}
	return out
}

// gl2Extensions are the extensions of a WebGL 2 context that decide its texture formats.
type gl2Extensions struct {
	colorBufferFloat bool // EXT_color_buffer_float
	floatLinear      bool // OES_texture_float_linear
	floatBlend       bool // EXT_float_blend
	compETC          bool
	compASTC         bool
	compS3TC         bool
	compS3TCSRGB     bool
	compBPTC         bool
	compRGTC         bool
	norm16           bool // EXT_texture_norm16
}

// features is what a context with the extensions e does, and with anisotropic filtering and timer queries where it has those.
func (e gl2Extensions) features(anisotropy, timerQueries bool) driver.GPUFeatures {
	bcAll := e.compS3TC && e.compS3TCSRGB && e.compBPTC
	f := driver.GPUFeatures{
		IndirectFirstInstance:  true, // its arguments are read on the CPU
		StorageBuffers:         false,
		Compute:                false,
		MSAA4x:                 true,
		Depth32Float:           true,
		Anisotropy:             anisotropy,
		TimestampQueries:       timerQueries,
		Texture3D:              true,
		InstanceStepRate:       true,
		TextureCompressionBC:   bcAll,
		TextureCompressionETC2: e.compETC,
		TextureCompressionASTC: e.compASTC,
		FormatUsages:           e.formatUsages(),
	}
	// If only a subset of BC extensions is present (for instance S3TC without BPTC), enumerate the exact supported compressed formats.
	if !(bcAll && e.compRGTC) && (e.compS3TC || e.compS3TCSRGB || e.compBPTC || e.compRGTC) {
		var formats []driver.GPUTextureFormat
		if e.compS3TC {
			formats = append(formats, driver.GPUFormatBC1RGBAUnorm, driver.GPUFormatBC3RGBAUnorm)
		}
		if e.compS3TCSRGB {
			formats = append(formats, driver.GPUFormatBC1RGBAUnormSRGB, driver.GPUFormatBC3RGBAUnormSRGB)
		}
		if e.compRGTC {
			formats = append(formats, driver.GPUFormatBC4RUnorm, driver.GPUFormatBC5RGUnorm)
		}
		if e.compBPTC {
			formats = append(formats, driver.GPUFormatBC6HRGBUfloat, driver.GPUFormatBC6HRGBFloat, driver.GPUFormatBC7RGBAUnorm, driver.GPUFormatBC7RGBAUnormSRGB)
		}
		if e.compETC {
			formats = append(formats,
				driver.GPUFormatETC2RGB8Unorm, driver.GPUFormatETC2RGB8UnormSRGB,
				driver.GPUFormatETC2RGBA8Unorm, driver.GPUFormatETC2RGBA8UnormSRGB,
				driver.GPUFormatEACR11Unorm, driver.GPUFormatEACRG11Unorm,
			)
		}
		if e.compASTC {
			formats = append(formats, driver.GPUFormatASTC4x4Unorm, driver.GPUFormatASTC4x4UnormSRGB)
		}
		f.CompressedFormats = formats
	}
	return f
}

// formatUsages is what the context does with the extended formats. 4x attachments of the float and 16-bit formats are left out, because a context may refuse them.
func (e gl2Extensions) formatUsages() map[driver.GPUTextureFormat]driver.GPUFormatUsage {
	float32 := driver.GPUFormatSampled
	rg11b10 := driver.GPUFormatSampled | driver.GPUFormatFilterable
	if e.floatLinear {
		float32 |= driver.GPUFormatFilterable
	}
	if e.colorBufferFloat {
		rg11b10 |= driver.GPUFormatRenderable | driver.GPUFormatBlendable
		float32 |= driver.GPUFormatRenderable
		if e.floatBlend {
			float32 |= driver.GPUFormatBlendable
		}
	}
	usages := map[driver.GPUTextureFormat]driver.GPUFormatUsage{
		driver.GPUFormatBGRA8UnormSRGB: driver.GPUFormatSampled | driver.GPUFormatFilterable | driver.GPUFormatRenderable | driver.GPUFormatBlendable | driver.GPUFormatMultisampled,
		driver.GPUFormatRG11B10Float:   rg11b10,
		driver.GPUFormatR32Float:       float32,
		driver.GPUFormatRGBA32Float:    float32,
		driver.GPUFormatR16Float:       rg11b10,
		driver.GPUFormatRG16Float:      rg11b10,
	}
	if e.norm16 {
		const all = driver.GPUFormatSampled | driver.GPUFormatFilterable | driver.GPUFormatRenderable | driver.GPUFormatBlendable
		usages[driver.GPUFormatR16Unorm] = all
		usages[driver.GPUFormatRG16Unorm] = all
		usages[driver.GPUFormatRGBA16Unorm] = all
	}
	return usages
}

// ClampLimits fills zero fields with conservative Stage 1 defaults.
func ClampLimits(l driver.GPULimits) driver.GPULimits {
	def := driver.DefaultGPULimits()
	if l.MaxTextureDimension2D == 0 {
		l.MaxTextureDimension2D = def.MaxTextureDimension2D
	}
	if l.MaxTextureDimension3D == 0 {
		l.MaxTextureDimension3D = def.MaxTextureDimension3D
	}
	if l.MaxBufferSize == 0 {
		l.MaxBufferSize = def.MaxBufferSize
	}
	if l.MaxUniformBufferSize == 0 {
		l.MaxUniformBufferSize = def.MaxUniformBufferSize
	}
	if l.MaxBindGroups == 0 {
		l.MaxBindGroups = def.MaxBindGroups
	}
	if l.MaxVertexBuffers == 0 {
		l.MaxVertexBuffers = def.MaxVertexBuffers
	}
	if l.MaxVertexAttributes == 0 {
		l.MaxVertexAttributes = def.MaxVertexAttributes
	}
	if l.MinUniformBufferAlignment == 0 {
		l.MinUniformBufferAlignment = def.MinUniformBufferAlignment
	}
	if l.MaxColorAttachments == 0 {
		l.MaxColorAttachments = def.MaxColorAttachments
	}
	return l
}

// decodeDrawIndirectArgs decodes WebGPU's 16-byte DrawIndirect layout (vertexCount, instanceCount, firstVertex, firstInstance) from data at offset.
func decodeDrawIndirectArgs(data []byte, offset uint64) (vertexCount, instanceCount, firstVertex, firstInstance uint32, ok bool) {
	if offset%4 != 0 || offset > uint64(len(data)) || uint64(len(data))-offset < 16 {
		return 0, 0, 0, 0, false
	}
	b := data[offset : offset+16]
	return binary.LittleEndian.Uint32(b[0:4]),
		binary.LittleEndian.Uint32(b[4:8]),
		binary.LittleEndian.Uint32(b[8:12]),
		binary.LittleEndian.Uint32(b[12:16]),
		true
}

// decodeDrawIndexedIndirectArgs decodes WebGPU's 20-byte DrawIndexedIndirect layout (indexCount, instanceCount, firstIndex, baseVertex, firstInstance) from data at offset.
func decodeDrawIndexedIndirectArgs(data []byte, offset uint64) (indexCount, instanceCount, firstIndex uint32, baseVertex int32, firstInstance uint32, ok bool) {
	if offset%4 != 0 || offset > uint64(len(data)) || uint64(len(data))-offset < 20 {
		return 0, 0, 0, 0, 0, false
	}
	b := data[offset : offset+20]
	return binary.LittleEndian.Uint32(b[0:4]),
		binary.LittleEndian.Uint32(b[4:8]),
		binary.LittleEndian.Uint32(b[8:12]),
		int32(binary.LittleEndian.Uint32(b[12:16])),
		binary.LittleEndian.Uint32(b[16:20]),
		true
}
