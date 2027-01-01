package web

import (
	"bytes"
	"encoding/binary"
	"strings"
	"testing"
	"time"

	"github.com/nsgo-dev/nsgo/internal/driver"
	"github.com/nsgo-dev/nsgo/internal/platform/webgl"
	"github.com/nsgo-dev/nsgo/internal/shaderir"
)

func TestSelectGPUBackend(t *testing.T) {
	cases := []struct {
		name string
		caps gpuProbeCaps
		want webgl.BackendKind
	}{
		{
			name: "webgpu primary when navigator.gpu, adapter, and device succeed",
			caps: gpuProbeCaps{HasNavigatorGPU: true, WebGPUAdapterOK: true, WebGPUDeviceOK: true, HasWebGL2: true},
			want: webgl.BackendWebGPU,
		},
		{
			name: "webgpu primary even without webgl2",
			caps: gpuProbeCaps{HasNavigatorGPU: true, WebGPUAdapterOK: true, WebGPUDeviceOK: true, HasWebGL2: false},
			want: webgl.BackendWebGPU,
		},
		{
			name: "fallback to webgl2 when navigator.gpu absent",
			caps: gpuProbeCaps{HasNavigatorGPU: false, HasWebGL2: true},
			want: webgl.BackendWebGL2,
		},
		{
			name: "fallback to webgl2 when requestAdapter returns null",
			caps: gpuProbeCaps{HasNavigatorGPU: true, WebGPUAdapterOK: false, WebGPUDeviceOK: false, HasWebGL2: true},
			want: webgl.BackendWebGL2,
		},
		{
			name: "fallback to webgl2 when requestDevice fails",
			caps: gpuProbeCaps{HasNavigatorGPU: true, WebGPUAdapterOK: true, WebGPUDeviceOK: false, HasWebGL2: true},
			want: webgl.BackendWebGL2,
		},
		{
			name: "forced webgl2 skips webgpu even when available",
			caps: gpuProbeCaps{HasNavigatorGPU: true, WebGPUAdapterOK: true, WebGPUDeviceOK: true, HasWebGL2: true, ForceWebGL2: true},
			want: webgl.BackendWebGL2,
		},
		{
			name: "none when neither webgpu nor webgl2 is available",
			caps: gpuProbeCaps{HasNavigatorGPU: false, HasWebGL2: false},
			want: webgl.BackendNone,
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := selectGPUBackend(tc.caps); got != tc.want {
				t.Fatalf("selectGPUBackend(%+v) = %s, want %s", tc.caps, got, tc.want)
			}
		})
	}

	if !gpuEnvSupported(true, false) || !gpuEnvSupported(false, true) || !gpuEnvSupported(true, true) {
		t.Fatal("gpuEnvSupported must be true whenever WebGPU or WebGL 2 is present")
	}
	if gpuEnvSupported(false, false) {
		t.Fatal("gpuEnvSupported must be false when neither WebGPU nor WebGL 2 is present")
	}
}

func TestWebGPUDescriptorMappings(t *testing.T) {
	// Formats round-trip.
	formats := []struct {
		f driver.GPUTextureFormat
		s string
	}{
		{driver.GPUFormatRGBA8Unorm, "rgba8unorm"},
		{driver.GPUFormatRGBA8UnormSRGB, "rgba8unorm-srgb"},
		{driver.GPUFormatBGRA8Unorm, "bgra8unorm"},
		{driver.GPUFormatRG8Unorm, "rg8unorm"},
		{driver.GPUFormatR8Unorm, "r8unorm"},
		{driver.GPUFormatRGBA16Float, "rgba16float"},
		{driver.GPUFormatDepth24Plus, "depth24plus"},
		{driver.GPUFormatDepth24PlusStencil8, "depth24plus-stencil8"},
		{driver.GPUFormatDepth32Float, "depth32float"},
		{driver.GPUFormatBC1RGBAUnorm, "bc1-rgba-unorm"},
		{driver.GPUFormatBC1RGBAUnormSRGB, "bc1-rgba-unorm-srgb"},
		{driver.GPUFormatBC3RGBAUnorm, "bc3-rgba-unorm"},
		{driver.GPUFormatBC3RGBAUnormSRGB, "bc3-rgba-unorm-srgb"},
		{driver.GPUFormatBC7RGBAUnorm, "bc7-rgba-unorm"},
		{driver.GPUFormatBC7RGBAUnormSRGB, "bc7-rgba-unorm-srgb"},
		{driver.GPUFormatBC6HRGBUfloat, "bc6h-rgb-ufloat"},
		{driver.GPUFormatBC6HRGBFloat, "bc6h-rgb-float"},
		{driver.GPUFormatBC4RUnorm, "bc4-r-unorm"},
		{driver.GPUFormatBC5RGUnorm, "bc5-rg-unorm"},
		{driver.GPUFormatEACR11Unorm, "eac-r11unorm"},
		{driver.GPUFormatEACRG11Unorm, "eac-rg11unorm"},
		{driver.GPUFormatETC2RGB8Unorm, "etc2-rgb8unorm"},
		{driver.GPUFormatETC2RGB8UnormSRGB, "etc2-rgb8unorm-srgb"},
		{driver.GPUFormatETC2RGBA8Unorm, "etc2-rgba8unorm"},
		{driver.GPUFormatETC2RGBA8UnormSRGB, "etc2-rgba8unorm-srgb"},
		{driver.GPUFormatASTC4x4Unorm, "astc-4x4-unorm"},
		{driver.GPUFormatASTC4x4UnormSRGB, "astc-4x4-unorm-srgb"},
	}
	for _, tc := range formats {
		if got := wgslTextureFormat(tc.f); got != tc.s {
			t.Errorf("wgslTextureFormat(%d) = %q, want %q", tc.f, got, tc.s)
		}
		if got := driverFormatFromWebGPU(tc.s); got != tc.f {
			t.Errorf("driverFormatFromWebGPU(%q) = %d, want %d", tc.s, got, tc.f)
		}
	}

	// Buffer usage always includes COPY_DST for WriteBuffer safety.
	if u := webgpuBufferUsage(driver.GPUBufferVertex | driver.GPUBufferUniform); u != (webgpuBufVertex | webgpuBufUniform | webgpuBufCopyDst) {
		t.Errorf("webgpuBufferUsage = 0x%x, unexpected", u)
	}
	if u := webgpuBufferUsage(driver.GPUBufferIndex | driver.GPUBufferStorage | driver.GPUBufferCopySrc); u != (webgpuBufIndex | webgpuBufStorage | webgpuBufCopySrc | webgpuBufCopyDst) {
		t.Errorf("webgpuBufferUsage storage = 0x%x, unexpected", u)
	}
	if u := webgpuBufferUsage(driver.GPUBufferIndirect); u != (webgpuBufIndirect | webgpuBufCopyDst) {
		t.Errorf("webgpuBufferUsage indirect = 0x%x, want 0x%x", u, webgpuBufIndirect|webgpuBufCopyDst)
	}

	// Single-sample color texture gets COPY_SRC|COPY_DST; MSAA and depth textures do not.
	if u := webgpuTextureUsage(driver.GPUTextureSampled, 1, false); u != (webgpuTexBinding | webgpuTexCopyDst | webgpuTexCopySrc) {
		t.Errorf("single-sample color usage = 0x%x", u)
	}
	if u := webgpuTextureUsage(driver.GPUTextureRenderAttachment, 4, false); u != webgpuTexRenderAttachment {
		t.Errorf("MSAA usage = 0x%x, want 0x%x", u, webgpuTexRenderAttachment)
	}
	if u := webgpuTextureUsage(driver.GPUTextureRenderAttachment, 1, true); u != webgpuTexRenderAttachment {
		t.Errorf("depth usage = 0x%x, want 0x%x", u, webgpuTexRenderAttachment)
	}

	// Vertex formats, topology, cull, blend, compare, lost reason.
	if got := webgpuVertexFormat(driver.GPUVertexFloat32x3); got != "float32x3" {
		t.Errorf("webgpuVertexFormat = %q", got)
	}
	if got := webgpuVertexFormat(driver.GPUVertexUnorm8x4); got != "unorm8x4" {
		t.Errorf("webgpuVertexFormat unorm8x4 = %q", got)
	}
	if got := webgpuVertexStepMode(driver.GPUStepInstance); got != "instance" {
		t.Errorf("webgpuVertexStepMode = %q", got)
	}
	if got := webgpuIndexFormat(driver.GPUIndexUint32); got != "uint32" {
		t.Errorf("webgpuIndexFormat = %q", got)
	}
	if got := webgpuTopology(driver.GPUTopologyLineStrip); got != "line-strip" {
		t.Errorf("webgpuTopology = %q", got)
	}
	if got := webgpuFrontFace(driver.GPUFrontCW); got != "cw" {
		t.Errorf("webgpuFrontFace = %q", got)
	}
	if got := webgpuCullMode(driver.GPUCullBack); got != "back" {
		t.Errorf("webgpuCullMode = %q", got)
	}
	if got := webgpuBlendFactor(driver.GPUBlendOneMinusSrcAlpha); got != "one-minus-src-alpha" {
		t.Errorf("webgpuBlendFactor = %q", got)
	}
	if got := webgpuBlendOp(driver.GPUBlendReverseSubtract); got != "reverse-subtract" {
		t.Errorf("webgpuBlendOp = %q", got)
	}
	if got := webgpuCompareFunc(driver.GPUCompareLessEqual); got != "less-equal" {
		t.Errorf("webgpuCompareFunc = %q", got)
	}
	if got := webgpuLoadOp(driver.GPULoadLoad); got != "load" {
		t.Errorf("webgpuLoadOp = %q", got)
	}
	if got := webgpuStoreOp(driver.GPUStoreDiscard); got != "discard" {
		t.Errorf("webgpuStoreOp = %q", got)
	}
	if got := webgpuVisibility(0); got != (webgpuStageVertex | webgpuStageFragment) {
		t.Errorf("webgpuVisibility(0) = 0x%x", got)
	}
	if got := webgpuLostReason("destroyed"); got != driver.GPULostDestroyed {
		t.Errorf("webgpuLostReason(destroyed) = %d", got)
	}
	if got := webgpuLostReason("unknown"); got != driver.GPULostReset {
		t.Errorf("webgpuLostReason(unknown) = %d", got)
	}
	if got := webgpuReadbackBytesPerRow(10, 4); got != 256 {
		t.Errorf("webgpuReadbackBytesPerRow(10, 4) = %d, want 256", got)
	}
	if got := webgpuReadbackBytesPerRow(65, 4); got != 512 {
		t.Errorf("webgpuReadbackBytesPerRow(65, 4) = %d, want 512", got)
	}
	if got := webgpuTextureDimension(driver.GPUDim3D); got != "3d" {
		t.Errorf("webgpuTextureDimension(3D) = %q, want 3d", got)
	}
	if got := webgpuTextureViewDimension(driver.GPUDim3D); got != "3d" {
		t.Errorf("webgpuTextureViewDimension(3D) = %q, want 3d", got)
	}

	// Strip 256-byte row padding and swizzle BGRA -> RGBA.
	padded := make([]byte, 512)
	// Row 0, pixel 0: B=10, G=20, R=30, A=255
	copy(padded[0:4], []byte{10, 20, 30, 255})
	// Row 1, pixel 0: B=40, G=50, R=60, A=128
	copy(padded[256:260], []byte{40, 50, 60, 128})
	rgba := stripRowPaddingRGBA(padded, 1, 2, 256, true)
	wantRGBA := []byte{30, 20, 10, 255, 60, 50, 40, 128}
	if !bytes.Equal(rgba, wantRGBA) {
		t.Errorf("stripRowPaddingRGBA(BGRA) = %v, want %v", rgba, wantRGBA)
	}
}

func samplePipelineIR() *shaderir.Program {
	// Struct Uniforms { mvp: mat4 }; @group(0) @binding(0) uniform; @group(0) @binding(1) texture2d; @group(0) @binding(2) sampler
	uStruct := shaderir.Type{
		Main: shaderir.Struct,
		Sub:  []shaderir.Type{{Main: shaderir.Mat4}},
	}
	return &shaderir.Program{
		VertexEntry:   "vs_main",
		FragmentEntry: "fs_main",
		Attributes: []shaderir.Type{
			{Main: shaderir.Vec3},
			{Main: shaderir.Vec2},
		},
		AttributeMeta: []shaderir.StageIO{
			{Location: 0},
			{Location: 1},
		},
		Varyings: []shaderir.Type{
			{Main: shaderir.Vec2},
		},
		VaryingMeta: []shaderir.StageIO{
			{Location: 0},
		},
		Bindings: []shaderir.Binding{
			{Group: 0, Binding: 0, Kind: shaderir.BindingUniformBuffer, Type: uStruct},
			{Group: 0, Binding: 1, Kind: shaderir.BindingTexture, Type: shaderir.Type{Main: shaderir.Texture2D}},
			{Group: 0, Binding: 2, Kind: shaderir.BindingSampler, Type: shaderir.Type{Main: shaderir.Sampler}},
		},
		VertexFunc: shaderir.VertexFunc{
			Block: &shaderir.Block{
				Stmts: []shaderir.Stmt{
					// position = B0.M0 * vec4(a0, 1.0)
					{
						Type: shaderir.Assign,
						Exprs: []shaderir.Expr{
							{Type: shaderir.LocalVariable, Index: 2},
							{
								Type: shaderir.Binary,
								Op:   shaderir.MatrixMul,
								Exprs: []shaderir.Expr{
									{
										Type: shaderir.FieldSelector,
										Exprs: []shaderir.Expr{
											{Type: shaderir.BindingVariable, Index: 0},
											{Type: shaderir.StructMember, Index: 0},
										},
									},
									{
										Type: shaderir.Call,
										Exprs: []shaderir.Expr{
											{Type: shaderir.BuiltinFuncExpr, BuiltinFunc: shaderir.Vec4F},
											{Type: shaderir.LocalVariable, Index: 0},
											{Type: shaderir.NumberExpr, Const: shaderir.MakeFloat64(1.0)},
										},
									},
								},
							},
						},
					},
					// v0 = a1
					{
						Type: shaderir.Assign,
						Exprs: []shaderir.Expr{
							{Type: shaderir.LocalVariable, Index: 3},
							{Type: shaderir.LocalVariable, Index: 1},
						},
					},
				},
			},
		},
		FragmentFunc: shaderir.FragmentFunc{
			Block: &shaderir.Block{
				Stmts: []shaderir.Stmt{
					{
						Type: shaderir.Return,
						Exprs: []shaderir.Expr{
							{
								Type: shaderir.Call,
								Exprs: []shaderir.Expr{
									{Type: shaderir.BuiltinFuncExpr, BuiltinFunc: shaderir.TextureSample},
									{Type: shaderir.BindingVariable, Index: 1},
									{Type: shaderir.BindingVariable, Index: 2},
									{Type: shaderir.LocalVariable, Index: 1},
								},
							},
						},
					},
				},
			},
		},
	}
}

func TestCompileWebGPUShaders(t *testing.T) {
	ir := samplePipelineIR()

	// WebGPU shared module compilation.
	wgpu, err := compileWebGPUShaders(
		driver.GPUShaderStage{IR: ir, EntryPoint: "vs_main"},
		driver.GPUShaderStage{IR: ir, EntryPoint: "fs_main"},
	)
	if err != nil {
		t.Fatalf("compileWebGPUShaders: %v", err)
	}
	if !wgpu.SharedModule || wgpu.VertexEntry != "vs_main" || wgpu.FragmentEntry != "fs_main" {
		t.Fatalf("unexpected webgpu compiled metadata: %+v", wgpu)
	}
	for _, want := range []string{"@group(0) @binding(0) var<uniform> B0", "@vertex fn vs_main", "@fragment fn fs_main", "textureSample(B1, B2"} {
		if !strings.Contains(wgpu.VertexWGSL, want) {
			t.Errorf("WGSL missing %q:\n%s", want, wgpu.VertexWGSL)
		}
	}

	if _, err := compileWebGPUShaders(driver.GPUShaderStage{}, driver.GPUShaderStage{}); err == nil {
		t.Error("expected error for nil vertex IR in WebGPU")
	}
}

func TestScissorAndRowPadding(t *testing.T) {
	// Scissor clamping for negative origin/dimensions.
	if x, y, w, h := clampScissorRect(-4, -2, 10, 8); x != 0 || y != 0 || w != 6 || h != 6 {
		t.Errorf("clampScissorRect(-4,-2,10,8) = (%d,%d,%d,%d), want (0,0,6,6)", x, y, w, h)
	}
	if x, y, w, h := clampScissorRect(-20, 5, 10, -3); x != 0 || y != 5 || w != 0 || h != 0 {
		t.Errorf("clampScissorRect(-20,5,10,-3) = (%d,%d,%d,%d), want (0,5,0,0)", x, y, w, h)
	}

	// Generalized stripRowPadding for 1-bpp (R8) and 8-bpp (RGBA16Float).
	r8 := make([]byte, 512)
	r8[0], r8[1] = 11, 22
	r8[256], r8[257] = 33, 44
	if got := stripRowPadding(r8, 2, 2, 1, 256, false); !bytes.Equal(got, []byte{11, 22, 33, 44}) {
		t.Errorf("stripRowPadding R8 = %v", got)
	}
	f16 := make([]byte, 512)
	copy(f16[0:8], []byte{1, 2, 3, 4, 5, 6, 7, 8})
	copy(f16[256:264], []byte{9, 10, 11, 12, 13, 14, 15, 16})
	wantF16 := []byte{1, 2, 3, 4, 5, 6, 7, 8, 9, 10, 11, 12, 13, 14, 15, 16}
	if got := stripRowPadding(f16, 1, 2, 8, 256, false); !bytes.Equal(got, wantF16) {
		t.Errorf("stripRowPadding RGBA16F = %v", got)
	}
}

func TestCompileSeparateStageShaders(t *testing.T) {
	vsIR := samplePipelineIR()
	fsIR := samplePipelineIR()

	// Distinct IR pointers exercise the non-shared-module compilation path on both backends.
	wgpu, err := compileWebGPUShaders(
		driver.GPUShaderStage{IR: vsIR, EntryPoint: "vs_main"},
		driver.GPUShaderStage{IR: fsIR, EntryPoint: "fs_main"},
	)
	if err != nil {
		t.Fatalf("compileWebGPUShaders separate: %v", err)
	}
	if wgpu.SharedModule || wgpu.VertexWGSL == "" || wgpu.FragmentWGSL == "" {
		t.Fatalf("expected non-shared WGSL modules, got %+v", wgpu)
	}
}

func TestWebGPUFragmentTargets(t *testing.T) {
	// Depth-only pipeline (Targets empty, DepthStencil set) must NOT inject a synthetic surface color target.
	depthOnly := webgpuFragmentTargets(driver.GPUPipelineDesc{
		DepthStencil: &driver.GPUDepthStencilState{
			Format:       driver.GPUFormatDepth32Float,
			DepthWrite:   true,
			DepthCompare: driver.GPUCompareLess,
		},
	}, "bgra8unorm")
	if len(depthOnly) != 0 {
		t.Fatalf("depth-only targets = %v, want empty slice", depthOnly)
	}

	// Pipeline with neither Targets nor DepthStencil falls back to the surface color target.
	fallback := webgpuFragmentTargets(driver.GPUPipelineDesc{}, "bgra8unorm")
	if len(fallback) != 1 {
		t.Fatalf("fallback targets len = %d, want 1", len(fallback))
	}
	if m, _ := fallback[0].(map[string]any); m["format"] != "bgra8unorm" {
		t.Fatalf("fallback target format = %v, want bgra8unorm", m["format"])
	}

	// Explicit color targets are preserved with format and writeMask.
	explicit := webgpuFragmentTargets(driver.GPUPipelineDesc{
		Targets: []driver.GPUColorTargetState{{
			Format:    driver.GPUFormatRGBA8Unorm,
			WriteMask: driver.GPUColorWriteRed | driver.GPUColorWriteAlpha,
		}},
		DepthStencil: &driver.GPUDepthStencilState{Format: driver.GPUFormatDepth24Plus},
	}, "bgra8unorm")
	if len(explicit) != 1 {
		t.Fatalf("explicit targets len = %d, want 1", len(explicit))
	}
	if m, _ := explicit[0].(map[string]any); m["format"] != "rgba8unorm" || m["writeMask"] != int(driver.GPUColorWriteRed|driver.GPUColorWriteAlpha) {
		t.Fatalf("explicit target = %v", m)
	}
}

func TestCompileWebGPUVoidFragmentShader(t *testing.T) {
	ir := samplePipelineIR()
	ir.FragmentVoid = true
	ir.FragmentEntry = "fs_shadow"
	ir.FragmentFunc = shaderir.FragmentFunc{
		Block: &shaderir.Block{
			Stmts: []shaderir.Stmt{{Type: shaderir.Discard}},
		},
	}
	wgpu, err := compileWebGPUShaders(
		driver.GPUShaderStage{IR: ir, EntryPoint: "vs_main"},
		driver.GPUShaderStage{IR: ir, EntryPoint: "fs_shadow"},
	)
	if err != nil {
		t.Fatalf("compileWebGPUShaders void fragment: %v", err)
	}
	if !strings.Contains(wgpu.FragmentWGSL, "@fragment fn fs_shadow(") || strings.Contains(wgpu.FragmentWGSL, "-> @location(0)") {
		t.Errorf("unexpected void-fragment WGSL:\n%s", wgpu.FragmentWGSL)
	}
}

func TestDecodeWebGPUTimestamps(t *testing.T) {
	raw := make([]byte, 32)
	binary.LittleEndian.PutUint64(raw[0:8], 10_000)
	binary.LittleEndian.PutUint64(raw[8:16], 160_000)
	binary.LittleEndian.PutUint64(raw[16:24], 500_000)
	binary.LittleEndian.PutUint64(raw[24:32], 400_000) // backwards clamps to 0

	passes := []webgpuTimedPass{
		{label: "pass-a", passIndex: 0, queryID: 0},
		{label: "pass-b", passIndex: 2, queryID: 55},
	}
	got := decodeWebGPUTimestamps(raw, passes)
	if len(got) != 2 {
		t.Fatalf("decodeWebGPUTimestamps len = %d, want 2", len(got))
	}
	if got[0].Label != "pass-a" || got[0].PassIndex != 0 || got[0].QueryID != 0 || got[0].Duration != 150*time.Microsecond {
		t.Errorf("got[0] = %+v, want pass-a@0 150us", got[0])
	}
	if got[1].Label != "pass-b" || got[1].PassIndex != 2 || got[1].QueryID != 55 || got[1].Duration != 0 {
		t.Errorf("got[1] = %+v, want pass-b@2 q=55 0", got[1])
	}
	if short := decodeWebGPUTimestamps(raw[:16], passes); short != nil {
		t.Errorf("truncated buffer decoded %+v, want nil", short)
	}
}

func TestCompileWebGPUShadersCachedArtifactsFastPath(t *testing.T) {
	ir := samplePipelineIR()
	var compileCalls int
	orig := wgslCompilePipeline
	wgslCompilePipeline = func(p *shaderir.Program) (string, error) {
		compileCalls++
		return orig(p)
	}
	t.Cleanup(func() { wgslCompilePipeline = orig })

	// 1. Single shared module.
	cold, err := compileWebGPUShadersWithCache(
		driver.GPUShaderStage{IR: ir, EntryPoint: "vs_main"},
		driver.GPUShaderStage{IR: ir, EntryPoint: "fs_main"},
		nil,
	)
	if err != nil {
		t.Fatalf("cold single compileWebGPUShadersWithCache: %v", err)
	}
	if compileCalls != 1 {
		t.Fatalf("cold single compileCalls = %d, want 1", compileCalls)
	}

	compileCalls = 0
	warm, err := compileWebGPUShadersWithCache(
		driver.GPUShaderStage{IR: ir, EntryPoint: "vs_main"},
		driver.GPUShaderStage{IR: ir, EntryPoint: "fs_main"},
		&driver.GPUPipelineArtifacts{WGSLSource: cold.VertexWGSL},
	)
	if err != nil {
		t.Fatalf("warm single compileWebGPUShadersWithCache: %v", err)
	}
	if compileCalls != 0 {
		t.Fatalf("warm single compileCalls = %d, want 0", compileCalls)
	}
	if warm != cold {
		t.Fatalf("warm single mismatch:\n got  %+v\n want %+v", warm, cold)
	}

	// 2. Separate VS/FS modules.
	vsIR := samplePipelineIR()
	fsIR := samplePipelineIR()
	compileCalls = 0
	coldSep, err := compileWebGPUShadersWithCache(
		driver.GPUShaderStage{IR: vsIR, EntryPoint: "vs_main"},
		driver.GPUShaderStage{IR: fsIR, EntryPoint: "fs_main"},
		nil,
	)
	if err != nil {
		t.Fatalf("cold sep compileWebGPUShadersWithCache: %v", err)
	}
	if compileCalls != 2 {
		t.Fatalf("cold sep compileCalls = %d, want 2", compileCalls)
	}
	compileCalls = 0
	warmSep, err := compileWebGPUShadersWithCache(
		driver.GPUShaderStage{IR: vsIR, EntryPoint: "vs_main"},
		driver.GPUShaderStage{IR: fsIR, EntryPoint: "fs_main"},
		&driver.GPUPipelineArtifacts{
			WGSLSource:         coldSep.VertexWGSL,
			WGSLFragmentSource: coldSep.FragmentWGSL,
		},
	)
	if err != nil {
		t.Fatalf("warm sep compileWebGPUShadersWithCache: %v", err)
	}
	if compileCalls != 0 {
		t.Fatalf("warm sep compileCalls = %d, want 0", compileCalls)
	}
	if warmSep != coldSep {
		t.Fatalf("warm sep mismatch:\n got  %+v\n want %+v", warmSep, coldSep)
	}

	// 3. Depth-only pipeline.
	compileCalls = 0
	warmDepth, err := compileWebGPUShadersWithCache(
		driver.GPUShaderStage{IR: ir, EntryPoint: "vs_main"},
		driver.GPUShaderStage{},
		&driver.GPUPipelineArtifacts{WGSLSource: cold.VertexWGSL},
	)
	if err != nil {
		t.Fatalf("warm depth compileWebGPUShadersWithCache: %v", err)
	}
	if compileCalls != 0 || warmDepth.FragmentWGSL != "" || warmDepth.VertexWGSL != cold.VertexWGSL {
		t.Fatalf("warm depth unexpected result: calls=%d got=%+v", compileCalls, warmDepth)
	}
}
