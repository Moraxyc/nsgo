package web

import (
	"encoding/binary"
	"fmt"
	"math"
	"time"

	"github.com/nsgo-dev/nsgo/internal/driver"
	"github.com/nsgo-dev/nsgo/internal/platform/webgl"
	"github.com/nsgo-dev/nsgo/internal/shaderir/wgsl"
)

// gpuProbeCaps describes browser GPU capabilities probed during initialization.
type gpuProbeCaps struct {
	HasNavigatorGPU bool
	WebGPUAdapterOK bool
	WebGPUDeviceOK  bool
	HasWebGL2       bool
	ForceWebGL2     bool
}

// selectGPUBackend chooses WebGPU when available and initialized, falling back automatically to WebGL 2 when WebGPU is absent, forced off, or fails init.
func selectGPUBackend(caps gpuProbeCaps) webgl.BackendKind {
	if !caps.ForceWebGL2 && caps.HasNavigatorGPU && caps.WebGPUAdapterOK && caps.WebGPUDeviceOK {
		return webgl.BackendWebGPU
	}
	if caps.HasWebGL2 {
		return webgl.BackendWebGL2
	}
	return webgl.BackendNone
}

// gpuEnvSupported reports Env.GPU for the web backend: true whenever either WebGPU or WebGL 2 is available in the browser.
func gpuEnvSupported(hasNavigatorGPU, hasWebGL2 bool) bool {
	return hasNavigatorGPU || hasWebGL2
}

// --- WebGPU constants and descriptor mappings ---

const (
	webgpuBufMapRead      uint32 = 0x0001
	webgpuBufMapWrite     uint32 = 0x0002
	webgpuBufCopySrc      uint32 = 0x0004
	webgpuBufCopyDst      uint32 = 0x0008
	webgpuBufIndex        uint32 = 0x0010
	webgpuBufVertex       uint32 = 0x0020
	webgpuBufUniform      uint32 = 0x0040
	webgpuBufStorage      uint32 = 0x0080
	webgpuBufIndirect     uint32 = 0x0100
	webgpuBufQueryResolve uint32 = 0x0200

	webgpuTexCopySrc          uint32 = 0x01
	webgpuTexCopyDst          uint32 = 0x02
	webgpuTexBinding          uint32 = 0x04
	webgpuTexStorageBinding   uint32 = 0x08
	webgpuTexRenderAttachment uint32 = 0x10

	webgpuStageVertex   uint32 = 0x1
	webgpuStageFragment uint32 = 0x2

	webgpuMapRead uint32 = 0x0001
)

type webgpuTimedPass struct {
	label     string
	passIndex int
	queryID   driver.GPUID
}

// decodeWebGPUTimestamps converts pairs of little-endian uint64 nanosecond timestamps resolved from a WebGPU timestamp GPUQuerySet into driver.GPUPassTiming entries.
func decodeWebGPUTimestamps(raw []byte, passes []webgpuTimedPass) []driver.GPUPassTiming {
	if len(passes) == 0 || len(raw) < len(passes)*16 {
		return nil
	}
	out := make([]driver.GPUPassTiming, len(passes))
	for i, p := range passes {
		start := binary.LittleEndian.Uint64(raw[i*16 : i*16+8])
		end := binary.LittleEndian.Uint64(raw[i*16+8 : i*16+16])
		var dur time.Duration
		if end > start {
			dur = time.Duration(min(end-start, math.MaxInt64))
		}
		out[i] = driver.GPUPassTiming{
			Label:     p.label,
			PassIndex: p.passIndex,
			QueryID:   p.queryID,
			Duration:  dur,
		}
	}
	return out
}

func webgpuBufferUsage(u driver.GPUBufferUsage) uint32 {
	var out uint32
	if u&driver.GPUBufferVertex != 0 {
		out |= webgpuBufVertex
	}
	if u&driver.GPUBufferIndex != 0 {
		out |= webgpuBufIndex
	}
	if u&driver.GPUBufferUniform != 0 {
		out |= webgpuBufUniform
	}
	if u&driver.GPUBufferStorage != 0 {
		out |= webgpuBufStorage
	}
	if u&driver.GPUBufferCopySrc != 0 {
		out |= webgpuBufCopySrc
	}
	if u&driver.GPUBufferCopyDst != 0 {
		out |= webgpuBufCopyDst
	}
	if u&driver.GPUBufferIndirect != 0 {
		out |= webgpuBufIndirect
	}
	// Always include COPY_DST so WriteBuffer works even if a caller omitted UsageCopyDst.
	out |= webgpuBufCopyDst
	return out
}

func webgpuTextureUsage(u driver.GPUTextureUsage, sampleCount int, isDepth bool) uint32 {
	var out uint32
	if u&driver.GPUTextureSampled != 0 {
		out |= webgpuTexBinding
	}
	if u&driver.GPUTextureRenderAttachment != 0 {
		out |= webgpuTexRenderAttachment
	}
	if u&driver.GPUTextureCopySrc != 0 {
		out |= webgpuTexCopySrc
	}
	if u&driver.GPUTextureCopyDst != 0 {
		out |= webgpuTexCopyDst
	}
	if sampleCount <= 1 && !isDepth {
		// Allow WriteTexture and ReadTexture on single-sample color textures.
		out |= webgpuTexCopyDst | webgpuTexCopySrc
	}
	return out
}

func wgslTextureFormat(f driver.GPUTextureFormat) string {
	switch f {
	case driver.GPUFormatRGBA8Unorm:
		return "rgba8unorm"
	case driver.GPUFormatRGBA8UnormSRGB:
		return "rgba8unorm-srgb"
	case driver.GPUFormatBGRA8Unorm:
		return "bgra8unorm"
	case driver.GPUFormatBGRA8UnormSRGB:
		return "bgra8unorm-srgb"
	case driver.GPUFormatRG8Unorm:
		return "rg8unorm"
	case driver.GPUFormatR8Unorm:
		return "r8unorm"
	case driver.GPUFormatRGBA16Float:
		return "rgba16float"
	case driver.GPUFormatR16Unorm:
		return "r16unorm"
	case driver.GPUFormatRG16Unorm:
		return "rg16unorm"
	case driver.GPUFormatRGBA16Unorm:
		return "rgba16unorm"
	case driver.GPUFormatR16Float:
		return "r16float"
	case driver.GPUFormatRG16Float:
		return "rg16float"
	case driver.GPUFormatRG11B10Float:
		return "rg11b10ufloat"
	case driver.GPUFormatR32Float:
		return "r32float"
	case driver.GPUFormatRGBA32Float:
		return "rgba32float"
	case driver.GPUFormatBC1RGBAUnorm:
		return "bc1-rgba-unorm"
	case driver.GPUFormatBC1RGBAUnormSRGB:
		return "bc1-rgba-unorm-srgb"
	case driver.GPUFormatBC3RGBAUnorm:
		return "bc3-rgba-unorm"
	case driver.GPUFormatBC3RGBAUnormSRGB:
		return "bc3-rgba-unorm-srgb"
	case driver.GPUFormatBC4RUnorm:
		return "bc4-r-unorm"
	case driver.GPUFormatBC5RGUnorm:
		return "bc5-rg-unorm"
	case driver.GPUFormatBC6HRGBUfloat:
		return "bc6h-rgb-ufloat"
	case driver.GPUFormatBC6HRGBFloat:
		return "bc6h-rgb-float"
	case driver.GPUFormatBC7RGBAUnorm:
		return "bc7-rgba-unorm"
	case driver.GPUFormatBC7RGBAUnormSRGB:
		return "bc7-rgba-unorm-srgb"
	case driver.GPUFormatETC2RGB8Unorm:
		return "etc2-rgb8unorm"
	case driver.GPUFormatETC2RGB8UnormSRGB:
		return "etc2-rgb8unorm-srgb"
	case driver.GPUFormatETC2RGBA8Unorm:
		return "etc2-rgba8unorm"
	case driver.GPUFormatETC2RGBA8UnormSRGB:
		return "etc2-rgba8unorm-srgb"
	case driver.GPUFormatEACR11Unorm:
		return "eac-r11unorm"
	case driver.GPUFormatEACRG11Unorm:
		return "eac-rg11unorm"
	case driver.GPUFormatASTC4x4Unorm:
		return "astc-4x4-unorm"
	case driver.GPUFormatASTC4x4UnormSRGB:
		return "astc-4x4-unorm-srgb"
	case driver.GPUFormatDepth24Plus:
		return "depth24plus"
	case driver.GPUFormatDepth24PlusStencil8:
		return "depth24plus-stencil8"
	case driver.GPUFormatDepth32Float:
		return "depth32float"
	default:
		return "rgba8unorm"
	}
}

func driverFormatFromWebGPU(s string) driver.GPUTextureFormat {
	switch s {
	case "bgra8unorm":
		return driver.GPUFormatBGRA8Unorm
	case "rgba8unorm-srgb":
		return driver.GPUFormatRGBA8UnormSRGB
	case "rgba16float":
		return driver.GPUFormatRGBA16Float
	case "rg8unorm":
		return driver.GPUFormatRG8Unorm
	case "r8unorm":
		return driver.GPUFormatR8Unorm
	case "bc1-rgba-unorm":
		return driver.GPUFormatBC1RGBAUnorm
	case "bc1-rgba-unorm-srgb":
		return driver.GPUFormatBC1RGBAUnormSRGB
	case "bc3-rgba-unorm":
		return driver.GPUFormatBC3RGBAUnorm
	case "bc3-rgba-unorm-srgb":
		return driver.GPUFormatBC3RGBAUnormSRGB
	case "bc4-r-unorm":
		return driver.GPUFormatBC4RUnorm
	case "bc5-rg-unorm":
		return driver.GPUFormatBC5RGUnorm
	case "bc6h-rgb-ufloat":
		return driver.GPUFormatBC6HRGBUfloat
	case "bc6h-rgb-float":
		return driver.GPUFormatBC6HRGBFloat
	case "bc7-rgba-unorm":
		return driver.GPUFormatBC7RGBAUnorm
	case "bc7-rgba-unorm-srgb":
		return driver.GPUFormatBC7RGBAUnormSRGB
	case "etc2-rgb8unorm":
		return driver.GPUFormatETC2RGB8Unorm
	case "etc2-rgb8unorm-srgb":
		return driver.GPUFormatETC2RGB8UnormSRGB
	case "etc2-rgba8unorm":
		return driver.GPUFormatETC2RGBA8Unorm
	case "etc2-rgba8unorm-srgb":
		return driver.GPUFormatETC2RGBA8UnormSRGB
	case "eac-r11unorm":
		return driver.GPUFormatEACR11Unorm
	case "eac-rg11unorm":
		return driver.GPUFormatEACRG11Unorm
	case "astc-4x4-unorm":
		return driver.GPUFormatASTC4x4Unorm
	case "astc-4x4-unorm-srgb":
		return driver.GPUFormatASTC4x4UnormSRGB
	case "depth24plus":
		return driver.GPUFormatDepth24Plus
	case "depth24plus-stencil8":
		return driver.GPUFormatDepth24PlusStencil8
	case "depth32float":
		return driver.GPUFormatDepth32Float
	default:
		return driver.GPUFormatRGBA8Unorm
	}
}

func webgpuTextureDimension(d driver.GPUTextureDimension) string {
	if d == driver.GPUDim3D {
		return "3d"
	}
	return "2d"
}

func webgpuTextureViewDimension(d driver.GPUTextureDimension) string {
	switch d {
	case driver.GPUDimCube:
		return "cube"
	case driver.GPUDim2DArray:
		return "2d-array"
	case driver.GPUDim3D:
		return "3d"
	default:
		return "2d"
	}
}

func webgpuFilterMode(m driver.GPUFilterMode) string {
	if m == driver.GPUFilterLinear {
		return "linear"
	}
	return "nearest"
}

func webgpuAddressMode(m driver.GPUAddressMode) string {
	switch m {
	case driver.GPUAddressRepeat:
		return "repeat"
	case driver.GPUAddressMirrorRepeat:
		return "mirror-repeat"
	default:
		return "clamp-to-edge"
	}
}

func webgpuCompareFunc(c driver.GPUCompareFunc) string {
	switch c {
	case driver.GPUCompareNever:
		return "never"
	case driver.GPUCompareLess:
		return "less"
	case driver.GPUCompareEqual:
		return "equal"
	case driver.GPUCompareLessEqual:
		return "less-equal"
	case driver.GPUCompareGreater:
		return "greater"
	case driver.GPUCompareNotEqual:
		return "not-equal"
	case driver.GPUCompareGreaterEqual:
		return "greater-equal"
	case driver.GPUCompareAlways:
		return "always"
	default:
		return "less"
	}
}

func webgpuVertexFormat(f driver.GPUVertexFormat) string {
	switch f {
	case driver.GPUVertexFloat32:
		return "float32"
	case driver.GPUVertexFloat32x2:
		return "float32x2"
	case driver.GPUVertexFloat32x3:
		return "float32x3"
	case driver.GPUVertexFloat32x4:
		return "float32x4"
	case driver.GPUVertexSint32:
		return "sint32"
	case driver.GPUVertexSint32x2:
		return "sint32x2"
	case driver.GPUVertexSint32x3:
		return "sint32x3"
	case driver.GPUVertexSint32x4:
		return "sint32x4"
	case driver.GPUVertexUint32:
		return "uint32"
	case driver.GPUVertexUint32x2:
		return "uint32x2"
	case driver.GPUVertexUint32x3:
		return "uint32x3"
	case driver.GPUVertexUint32x4:
		return "uint32x4"
	case driver.GPUVertexUnorm8x4:
		return "unorm8x4"
	default:
		return "float32"
	}
}

func webgpuVertexStepMode(m driver.GPUVertexStepMode) string {
	if m == driver.GPUStepInstance {
		return "instance"
	}
	return "vertex"
}

func webgpuIndexFormat(f driver.GPUIndexFormat) string {
	if f == driver.GPUIndexUint32 {
		return "uint32"
	}
	return "uint16"
}

func webgpuTopology(t driver.GPUPrimitiveTopology) string {
	switch t {
	case driver.GPUTopologyTriangleStrip:
		return "triangle-strip"
	case driver.GPUTopologyLineList:
		return "line-list"
	case driver.GPUTopologyLineStrip:
		return "line-strip"
	case driver.GPUTopologyPointList:
		return "point-list"
	default:
		return "triangle-list"
	}
}

func webgpuFrontFace(f driver.GPUFrontFace) string {
	if f == driver.GPUFrontCW {
		return "cw"
	}
	return "ccw"
}

func webgpuCullMode(c driver.GPUCullMode) string {
	switch c {
	case driver.GPUCullFront:
		return "front"
	case driver.GPUCullBack:
		return "back"
	default:
		return "none"
	}
}

func webgpuBlendFactor(f driver.GPUBlendFactor) string {
	switch f {
	case driver.GPUBlendZero:
		return "zero"
	case driver.GPUBlendOne:
		return "one"
	case driver.GPUBlendSrc:
		return "src"
	case driver.GPUBlendOneMinusSrc:
		return "one-minus-src"
	case driver.GPUBlendSrcAlpha:
		return "src-alpha"
	case driver.GPUBlendOneMinusSrcAlpha:
		return "one-minus-src-alpha"
	case driver.GPUBlendDst:
		return "dst"
	case driver.GPUBlendOneMinusDst:
		return "one-minus-dst"
	case driver.GPUBlendDstAlpha:
		return "dst-alpha"
	case driver.GPUBlendOneMinusDstAlpha:
		return "one-minus-dst-alpha"
	case driver.GPUBlendConstant:
		return "constant"
	case driver.GPUBlendOneMinusConstant:
		return "one-minus-constant"
	default:
		return "one"
	}
}

func webgpuBlendOp(op driver.GPUBlendOperation) string {
	switch op {
	case driver.GPUBlendSubtract:
		return "subtract"
	case driver.GPUBlendReverseSubtract:
		return "reverse-subtract"
	case driver.GPUBlendMin:
		return "min"
	case driver.GPUBlendMax:
		return "max"
	default:
		return "add"
	}
}

func webgpuLoadOp(op driver.GPULoadOp) string {
	if op == driver.GPULoadLoad {
		return "load"
	}
	return "clear"
}

func webgpuStoreOp(op driver.GPUStoreOp) string {
	if op == driver.GPUStoreDiscard {
		return "discard"
	}
	return "store"
}

func webgpuVisibility(v driver.GPUShaderStageFlags) uint32 {
	var out uint32
	if v&driver.GPUStageVertex != 0 {
		out |= webgpuStageVertex
	}
	if v&driver.GPUStageFragment != 0 {
		out |= webgpuStageFragment
	}
	if out == 0 {
		out = webgpuStageVertex | webgpuStageFragment
	}
	return out
}

func webgpuLostReason(reason string) driver.GPUDeviceLostReason {
	switch reason {
	case "destroyed":
		return driver.GPULostDestroyed
	default:
		return driver.GPULostReset
	}
}

func alignUp(v, align uint64) uint64 {
	if align <= 1 {
		return v
	}
	return (v + align - 1) &^ (align - 1)
}

func webgpuReadbackBytesPerRow(width, bytesPerPixel uint32) uint32 {
	raw := width * bytesPerPixel
	return uint32(alignUp(uint64(raw), 256))
}

// stripRowPadding copies width*height pixels of bytesPerPixel bytes out of a padded WebGPU readback buffer (bytesPerRow aligned to 256) into a tightly packed byte slice, swizzling BGRA -> RGBA when swizzleBGRA is true and bytesPerPixel == 4.
func stripRowPadding(src []byte, width, height, bytesPerPixel, bytesPerRow int, swizzleBGRA bool) []byte {
	if width <= 0 || height <= 0 || bytesPerPixel <= 0 {
		return nil
	}
	dstRow := width * bytesPerPixel
	out := make([]byte, dstRow*height)
	for y := range height {
		sOff := y * bytesPerRow
		dOff := y * dstRow
		if sOff+dstRow > len(src) {
			break
		}
		copy(out[dOff:dOff+dstRow], src[sOff:sOff+dstRow])
		if swizzleBGRA && bytesPerPixel == 4 {
			for x := 0; x < dstRow; x += 4 {
				out[dOff+x], out[dOff+x+2] = out[dOff+x+2], out[dOff+x]
			}
		}
	}
	return out
}

// stripRowPaddingRGBA is stripRowPadding specialized for 4-byte RGBA/BGRA formats.
func stripRowPaddingRGBA(src []byte, width, height, bytesPerRow int, swizzleBGRA bool) []byte {
	return stripRowPadding(src, width, height, 4, bytesPerRow, swizzleBGRA)
}

// clampScissorRect clamps signed scissor coordinates to non-negative unsigned values required by WebGPU's setScissorRect.
func clampScissorRect(x, y, w, h int32) (uint32, uint32, uint32, uint32) {
	if x < 0 {
		w += x
		x = 0
	}
	if y < 0 {
		h += y
		y = 0
	}
	if w < 0 {
		w = 0
	}
	if h < 0 {
		h = 0
	}
	return uint32(x), uint32(y), uint32(w), uint32(h)
}

// --- Shader pipeline compilation helpers ---

type compiledWebGPUShaders struct {
	VertexWGSL    string
	VertexEntry   string
	FragmentWGSL  string
	FragmentEntry string
	SharedModule  bool
}

// wgslCompilePipeline wraps wgsl.CompilePipeline so unit tests can count IR translations and assert zero calls on warm CachedArtifacts hits.
var wgslCompilePipeline = wgsl.CompilePipeline

func compileWebGPUShaders(vs, fs driver.GPUShaderStage) (compiledWebGPUShaders, error) {
	return compileWebGPUShadersWithCache(vs, fs, nil)
}

// compileWebGPUShadersWithCache resolves WebGPU WGSL sources, bypassing wgsl.CompilePipeline whenever art carries valid pre-translated WGSL sources.
func compileWebGPUShadersWithCache(vs, fs driver.GPUShaderStage, art *driver.GPUPipelineArtifacts) (compiledWebGPUShaders, error) {
	if art != nil && art.WGSLSource != "" {
		vsEntry := "vs_main"
		if vs.IR != nil && vs.IR.VertexEntry != "" {
			vsEntry = vs.IR.VertexEntry
		} else if vs.EntryPoint != "" {
			vsEntry = vs.EntryPoint
		}
		wantFrag := fs.IR != nil || (vs.IR == nil && (fs.EntryPoint != "" || art.WGSLFragmentSource != ""))
		if !wantFrag {
			return compiledWebGPUShaders{
				VertexWGSL:  art.WGSLSource,
				VertexEntry: vsEntry,
			}, nil
		}
		fsEntry := "fs_main"
		if fs.IR != nil && fs.IR.FragmentEntry != "" {
			fsEntry = fs.IR.FragmentEntry
		} else if fs.EntryPoint != "" {
			fsEntry = fs.EntryPoint
		}
		if art.WGSLFragmentSource != "" {
			return compiledWebGPUShaders{
				VertexWGSL:    art.WGSLSource,
				VertexEntry:   vsEntry,
				FragmentWGSL:  art.WGSLFragmentSource,
				FragmentEntry: fsEntry,
				SharedModule:  false,
			}, nil
		}
		if vs.IR == nil || fs.IR == nil || vs.IR == fs.IR {
			return compiledWebGPUShaders{
				VertexWGSL:    art.WGSLSource,
				VertexEntry:   vsEntry,
				FragmentWGSL:  art.WGSLSource,
				FragmentEntry: fsEntry,
				SharedModule:  true,
			}, nil
		}
	}
	if vs.IR == nil {
		return compiledWebGPUShaders{}, fmt.Errorf("webgpu: vertex shader IR is nil")
	}
	vsEntry := vs.IR.VertexEntry
	if vsEntry == "" {
		vsEntry = "vs_main"
	}
	if fs.IR == nil {
		code, err := wgslCompilePipeline(vs.IR)
		if err != nil {
			return compiledWebGPUShaders{}, err
		}
		return compiledWebGPUShaders{
			VertexWGSL:  code,
			VertexEntry: vsEntry,
		}, nil
	}
	fsEntry := fs.IR.FragmentEntry
	if fsEntry == "" {
		fsEntry = "fs_main"
	}
	if vs.IR == fs.IR {
		code, err := wgslCompilePipeline(vs.IR)
		if err != nil {
			return compiledWebGPUShaders{}, err
		}
		return compiledWebGPUShaders{
			VertexWGSL:    code,
			VertexEntry:   vsEntry,
			FragmentWGSL:  code,
			FragmentEntry: fsEntry,
			SharedModule:  true,
		}, nil
	}
	vsCode, err := wgslCompilePipeline(vs.IR)
	if err != nil {
		return compiledWebGPUShaders{}, fmt.Errorf("webgpu vertex: %w", err)
	}
	fsCode, err := wgslCompilePipeline(fs.IR)
	if err != nil {
		return compiledWebGPUShaders{}, fmt.Errorf("webgpu fragment: %w", err)
	}
	return compiledWebGPUShaders{
		VertexWGSL:    vsCode,
		VertexEntry:   vsEntry,
		FragmentWGSL:  fsCode,
		FragmentEntry: fsEntry,
		SharedModule:  false,
	}, nil
}

// webgpuFragmentTargets builds the WebGPU fragment.targets array for a render pipeline. Depth-only pipelines (no color targets and a depth/stencil state) emit an empty targets array so void alpha-discard fragment shaders bind cleanly without a synthetic surface color attachment.
func webgpuFragmentTargets(desc driver.GPUPipelineDesc, surfaceFormatStr string) []any {
	if len(desc.Targets) == 0 {
		if desc.DepthStencil != nil {
			return []any{}
		}
		return []any{map[string]any{
			"format":    surfaceFormatStr,
			"writeMask": int(driver.GPUColorWriteAll),
		}}
	}
	targets := make([]any, 0, len(desc.Targets))
	for _, t := range desc.Targets {
		fmtStr := surfaceFormatStr
		if t.Format != driver.GPUFormatUndefined {
			fmtStr = wgslTextureFormat(t.Format)
		}
		mask := t.WriteMask
		if mask == 0 {
			mask = driver.GPUColorWriteAll
		}
		// GPUColorWriteNone is a bit outside the channel mask; keep only the channel bits so it disables all writes.
		mask &= driver.GPUColorWriteAll
		tObj := map[string]any{
			"format":    fmtStr,
			"writeMask": int(mask),
		}
		if t.Blend != nil {
			tObj["blend"] = map[string]any{
				"color": map[string]any{
					"srcFactor": webgpuBlendFactor(t.Blend.Color.SrcFactor),
					"dstFactor": webgpuBlendFactor(t.Blend.Color.DstFactor),
					"operation": webgpuBlendOp(t.Blend.Color.Operation),
				},
				"alpha": map[string]any{
					"srcFactor": webgpuBlendFactor(t.Blend.Alpha.SrcFactor),
					"dstFactor": webgpuBlendFactor(t.Blend.Alpha.DstFactor),
					"operation": webgpuBlendOp(t.Blend.Alpha.Operation),
				},
			}
		}
		targets = append(targets, tObj)
	}
	return targets
}
