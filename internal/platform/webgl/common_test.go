package webgl

import (
	"bytes"
	"encoding/binary"
	"math"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/nsgo-dev/nsgo/internal/driver"
	"github.com/nsgo-dev/nsgo/internal/shaderir"
	"github.com/nsgo-dev/nsgo/internal/shaderir/glsl"
)

func TestDescriptorMappingsAndPixelHelpers(t *testing.T) {
	if fi := glFormatInfo(driver.GPUFormatDepth32Float); !fi.IsDepth || fi.HasStencil || fi.InternalFormat != glDepthComponent32F {
		t.Errorf("glFormatInfo(Depth32Float) = %+v", fi)
	}
	if fi := glFormatInfo(driver.GPUFormatDepth24PlusStencil8); !fi.IsDepth || !fi.HasStencil || fi.InternalFormat != glDepth24Stencil8 {
		t.Errorf("glFormatInfo(Depth24PlusStencil8) = %+v", fi)
	}
	if fi := glFormatInfo(driver.GPUFormatRGBA16Float); fi.IsDepth || fi.InternalFormat != glRGBA16F || fi.Type != glHalfFloat {
		t.Errorf("glFormatInfo(RGBA16Float) = %+v", fi)
	}
	for _, tc := range []struct {
		fm   driver.GPUTextureFormat
		want uint32
	}{
		{driver.GPUFormatBC1RGBAUnorm, glCompressedRGBADXT1},
		{driver.GPUFormatBC1RGBAUnormSRGB, glCompressedSRGBADXT1},
		{driver.GPUFormatBC3RGBAUnorm, glCompressedRGBADXT5},
		{driver.GPUFormatBC3RGBAUnormSRGB, glCompressedSRGBADXT5},
		{driver.GPUFormatBC7RGBAUnorm, glCompressedRGBABPTC},
		{driver.GPUFormatBC7RGBAUnormSRGB, glCompressedSRGBABPTC},
		{driver.GPUFormatBC6HRGBUfloat, glCompressedRGBBPTCUF},
		{driver.GPUFormatBC6HRGBFloat, glCompressedRGBBPTCSF},
		{driver.GPUFormatBC4RUnorm, glCompressedRedRGTC1},
		{driver.GPUFormatBC5RGUnorm, glCompressedRGRGTC2},
		{driver.GPUFormatEACR11Unorm, glCompressedR11EAC},
		{driver.GPUFormatEACRG11Unorm, glCompressedRG11EAC},
		{driver.GPUFormatETC2RGB8Unorm, glCompressedRGB8ETC2},
		{driver.GPUFormatETC2RGB8UnormSRGB, glCompressedSRGB8ETC2},
		{driver.GPUFormatETC2RGBA8Unorm, glCompressedRGBA8ETC2},
		{driver.GPUFormatETC2RGBA8UnormSRGB, glCompressedSRGB8A8ETC2},
		{driver.GPUFormatASTC4x4Unorm, glCompressedASTC4x4},
		{driver.GPUFormatASTC4x4UnormSRGB, glCompressedSRGBAASTC4},
	} {
		fi := glFormatInfo(tc.fm)
		if !fi.IsCompressed || fi.InternalFormat != tc.want {
			t.Errorf("glFormatInfo(%s) = %+v, want compressed internal=0x%x", tc.fm, fi, tc.want)
		}
	}
	if got := glTextureTarget(driver.GPUDimCube); got != glTextureCubeMap {
		t.Errorf("glTextureTarget(Cube) = 0x%x", got)
	}
	if got := glTextureTarget(driver.GPUDim2DArray); got != glTexture2DArray {
		t.Errorf("glTextureTarget(2DArray) = 0x%x", got)
	}
	if got := glTextureTarget(driver.GPUDim3D); got != glTexture3D {
		t.Errorf("glTextureTarget(3D) = 0x%x, want 0x%x", got, glTexture3D)
	}
	if got := glBufferTarget(driver.GPUBufferUniform); got != glUniformBuffer {
		t.Errorf("glBufferTarget(Uniform) = 0x%x", got)
	}
	if got := glBufferTarget(driver.GPUBufferIndex); got != glElementArrayBuffer {
		t.Errorf("glBufferTarget(Index) = 0x%x", got)
	}
	if va := glVertexAttrInfo(driver.GPUVertexUint32x2); !va.Integer || va.Components != 2 || va.GLType != glUnsignedInt {
		t.Errorf("glVertexAttrInfo(Uint32x2) = %+v", va)
	}
	if va := glVertexAttrInfo(driver.GPUVertexUnorm8x4); va.Integer || !va.Normalized || va.Components != 4 {
		t.Errorf("glVertexAttrInfo(Unorm8x4) = %+v", va)
	}
	if enabled, face := glCullFace(driver.GPUCullBack); !enabled || face != glBack {
		t.Errorf("glCullFace(Back) = %v, 0x%x", enabled, face)
	}
	if enabled, _ := glCullFace(driver.GPUCullNone); enabled {
		t.Error("glCullFace(None) should disable culling")
	}
	if got := glMinFilter(driver.GPUFilterLinear, driver.GPUFilterNearest, true); got != glLinearMipmapNearest {
		t.Errorf("glMinFilter = 0x%x", got)
	}
	if got := glMinFilter(driver.GPUFilterLinear, driver.GPUFilterLinear, false); got != glLinear {
		t.Errorf("glMinFilter no mips = 0x%x", got)
	}
	if typ, sz := glIndexType(driver.GPUIndexUint16); typ != glUnsignedShort || sz != 2 {
		t.Errorf("glIndexType(Uint16) = 0x%x, %d", typ, sz)
	}

	// Top-left to bottom-left viewport/scissor Y inversion.
	if y := glViewportY(10, 30, 100); y != 60 {
		t.Errorf("glViewportY(10, 30, 100) = %d, want 60", y)
	}
	if y := glScissorY(0, 100, 100); y != 0 {
		t.Errorf("glScissorY(0, 100, 100) = %d, want 0", y)
	}
	// A pass that draws into a texture mirrors y in the vertex stage, so its rects stay as they are and its winding turns over.
	if y := glViewportY(10, 30, glRowsDown); y != 10 {
		t.Errorf("glViewportY(10, 30, glRowsDown) = %d, want 10", y)
	}
	if y := glScissorY(7, 20, glRowsDown); y != 7 {
		t.Errorf("glScissorY(7, 20, glRowsDown) = %d, want 7", y)
	}
	if ccw, cw := glFrontFace(driver.GPUFrontCCW, 100), glFrontFace(driver.GPUFrontCCW, glRowsDown); ccw != glCCW || cw != glCW {
		t.Errorf("glFrontFace(CCW) = %#x on the canvas and %#x in a texture, want %#x and %#x", ccw, cw, glCCW, glCW)
	}

	// Row flip helper (2x2 RGBA).
	pix := []byte{
		1, 2, 3, 4, 5, 6, 7, 8, // row 0 (bottom)
		9, 10, 11, 12, 13, 14, 15, 16, // row 1 (top)
	}
	glFlipRowsRGBA(pix, 2, 2)
	wantFlipped := []byte{
		9, 10, 11, 12, 13, 14, 15, 16,
		1, 2, 3, 4, 5, 6, 7, 8,
	}
	if !bytes.Equal(pix, wantFlipped) {
		t.Errorf("glFlipRowsRGBA = %v, want %v", pix, wantFlipped)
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

func TestCompileShaders(t *testing.T) {
	ir := samplePipelineIR()

	// WebGL 2 GLSL ES 3.00 compilation with UBO and combined sampler pair table.
	glSrc, err := compileWebGL2Shaders(
		driver.GPUShaderStage{IR: ir, EntryPoint: "vs_main"},
		driver.GPUShaderStage{IR: ir, EntryPoint: "fs_main"},
	)
	if err != nil {
		t.Fatalf("compileWebGL2Shaders: %v", err)
	}
	if !strings.Contains(glSrc.VertexSource, "#version 300 es") {
		t.Errorf("GLSL vertex missing #version 300 es:\n%s", glSrc.VertexSource)
	}
	if !strings.Contains(glSrc.VertexSource, "gl_Position = vec4(gl_Position.x, nsgo_rows < 0 ? -gl_Position.y : gl_Position.y, gl_Position.z * 2.0 - gl_Position.w, gl_Position.w);") {
		t.Errorf("GLSL vertex missing [0,1]->[-1,1] depth remap:\n%s", glSrc.VertexSource)
	}
	if len(glSrc.UniformBlocks) != 1 || glSrc.UniformBlocks[0].BlockName != "UB0" || glSrc.UniformBlocks[0].Group != 0 || glSrc.UniformBlocks[0].Binding != 0 {
		t.Errorf("unexpected UniformBlocks: %+v", glSrc.UniformBlocks)
	}
	if len(glSrc.SamplerPairs) != 1 || glSrc.SamplerPairs[0].TextureBinding != 1 || glSrc.SamplerPairs[0].SamplerBinding != 2 {
		t.Errorf("unexpected SamplerPairs: %+v", glSrc.SamplerPairs)
	}
	if !strings.Contains(glSrc.FragmentSource, "uniform sampler2D "+glSrc.SamplerPairs[0].Name+";") {
		t.Errorf("GLSL fragment missing combined sampler declaration:\n%s", glSrc.FragmentSource)
	}

	// Depth-only pass (nil fragment stage) produces valid empty GLSL ES 3.00 fragment shader.
	depthOnly, err := compileWebGL2Shaders(driver.GPUShaderStage{IR: ir}, driver.GPUShaderStage{})
	if err != nil {
		t.Fatalf("compileWebGL2Shaders depth-only: %v", err)
	}
	if depthOnly.FragmentSource == "" || !strings.Contains(depthOnly.FragmentSource, "#version 300 es") {
		t.Errorf("expected valid empty GLSL ES 3.00 fragment shader, got %q", depthOnly.FragmentSource)
	}

	if _, err := compileWebGL2Shaders(driver.GPUShaderStage{}, driver.GPUShaderStage{}); err == nil {
		t.Error("expected error for nil vertex IR in WebGL 2")
	}
}

func TestGPUViewControllerLifecycle(t *testing.T) {
	c := NewController(42)
	c.Configure(driver.GPUViewConfig{
		ColorFormat: driver.GPUFormatRGBA8Unorm,
		DepthFormat: driver.GPUFormatDepth32Float,
		SampleCount: 1,
	})

	// Resize before ready updates physical pixels without emitting GPUEventResize.
	w, h, changed, ev := c.Resize(200, 100, 2)
	if !changed || w != 400 || h != 200 || ev != nil {
		t.Fatalf("pre-ready resize = (%d,%d,%v,%v), want (400,200,true,nil)", w, h, changed, ev)
	}

	if !c.BeginInit() {
		t.Fatal("first beginInit should succeed")
	}
	if c.BeginInit() {
		t.Fatal("second beginInit while initializing must return false")
	}

	// Mark Ready on WebGPU -> generation 1.
	wantAdapter := driver.GPUAdapterInfo{Vendor: "apple", Architecture: "metal-3", Description: "Apple M3"}
	readyEv := c.MarkReady(BackendWebGPU, driver.GPUFormatBGRA8Unorm, driver.DefaultGPULimits(), driver.GPUFeatures{StorageBuffers: true, Depth32Float: true}, wantAdapter)
	if readyEv == nil || readyEv.Kind != driver.GPUEventDeviceReady || readyEv.Generation != 1 || readyEv.Width != 400 || readyEv.Height != 200 || readyEv.SurfaceFormat != driver.GPUFormatBGRA8Unorm || readyEv.Adapter != withAPI(wantAdapter, driver.GPUAPIWebGPU) {
		t.Fatalf("unexpected ready event: %+v", readyEv)
	}

	// Resize while ready emits GPUEventResize.
	w, h, changed, ev = c.Resize(250, 150, 2)
	if !changed || w != 500 || h != 300 || ev == nil || ev.Kind != driver.GPUEventResize || ev.Generation != 1 {
		t.Fatalf("ready resize = (%d,%d,%v,%+v)", w, h, changed, ev)
	}
	// Identical size is a no-op.
	if _, _, changed, ev := c.Resize(250, 150, 2); changed || ev != nil {
		t.Fatalf("no-op resize should not change or emit event: %v, %+v", changed, ev)
	}

	// Accept frame with matching generation and track all resource types.
	ok := c.AcceptFrame(driver.GPUFrame{
		ViewID:     42,
		Generation: 1,
		Ops: []driver.GPUResourceOp{
			{Kind: driver.GPUOpCreateBuffer, ID: 1},
			{Kind: driver.GPUOpCreateTexture, ID: 2},
			{Kind: driver.GPUOpCreateSampler, ID: 3},
			{Kind: driver.GPUOpCreateBindGroupLayout, ID: 4},
			{Kind: driver.GPUOpCreateBindGroup, ID: 5},
			{Kind: driver.GPUOpCreatePipeline, ID: 6},
		},
	})
	if !ok {
		t.Fatal("expected generation-1 frame to be accepted")
	}
	if cnt := c.ResourceCounts(); cnt != (ResourceCounts{1, 1, 1, 1, 1, 1}) {
		t.Fatalf("resourceCounts = %+v, want all 1s", cnt)
	}

	// Reject stale generation frame.
	if c.AcceptFrame(driver.GPUFrame{ViewID: 42, Generation: 99}) {
		t.Fatal("frame with mismatched generation must be dropped")
	}

	// Destroy individual resources.
	c.AcceptFrame(driver.GPUFrame{
		ViewID:     42,
		Generation: 1,
		Ops: []driver.GPUResourceOp{
			{Kind: driver.GPUOpDestroyBuffer, ID: 1},
			{Kind: driver.GPUOpDestroyPipeline, ID: 6},
		},
	})
	if cnt := c.ResourceCounts(); cnt.Buffers != 0 || cnt.Pipelines != 0 || cnt.Textures != 1 {
		t.Fatalf("unexpected counts after partial destroy: %+v", cnt)
	}

	// Device lost clears tracked resources and emits GPUEventDeviceLost once.
	lostEv := c.MarkLost(driver.GPULostReset, "GPU reset")
	if lostEv == nil || lostEv.Kind != driver.GPUEventDeviceLost || lostEv.Generation != 1 || lostEv.LostReason != driver.GPULostReset {
		t.Fatalf("unexpected lost event: %+v", lostEv)
	}
	if c.MarkLost(driver.GPULostReset, "duplicate") != nil {
		t.Fatal("duplicate markLost must be suppressed")
	}
	if cnt := c.ResourceCounts(); cnt != (ResourceCounts{}) {
		t.Fatalf("device loss must clear tracked resources, got %+v", cnt)
	}
	if c.AcceptFrame(driver.GPUFrame{ViewID: 42, Generation: 1}) {
		t.Fatal("frames must be rejected while device is lost")
	}

	// Restore (e.g. fallback to WebGL 2) bumps generation to 2.
	glAdapter := driver.GPUAdapterInfo{Vendor: "Google Inc.", Description: "ANGLE (Apple, Apple M3)"}
	restoredEv := c.MarkReady(BackendWebGL2, driver.GPUFormatRGBA8Unorm, driver.DefaultGPULimits(), driver.GPUFeatures{Depth32Float: true}, glAdapter)
	if restoredEv == nil || restoredEv.Generation != 2 || restoredEv.SurfaceFormat != driver.GPUFormatRGBA8Unorm || restoredEv.Adapter != withAPI(glAdapter, driver.GPUAPIWebGL2) {
		t.Fatalf("unexpected restored ready event: %+v", restoredEv)
	}
	if c.AcceptFrame(driver.GPUFrame{ViewID: 42, Generation: 1}) {
		t.Fatal("generation-1 frame must be rejected after generation-2 restore")
	}
	if !c.AcceptFrame(driver.GPUFrame{ViewID: 42, Generation: 2, Ops: []driver.GPUResourceOp{{Kind: driver.GPUOpCreateBuffer, ID: 10}}}) {
		t.Fatal("generation-2 frame should be accepted")
	}

	// Unmount / destroy releases everything and suppresses all late async events.
	c.Destroy()
	if cnt := c.ResourceCounts(); cnt != (ResourceCounts{}) {
		t.Fatalf("destroy must clear tracked resources, got %+v", cnt)
	}
	if c.MarkReady(BackendWebGPU, driver.GPUFormatRGBA8Unorm, driver.DefaultGPULimits(), driver.GPUFeatures{}, driver.GPUAdapterInfo{}) != nil {
		t.Fatal("late markReady after destroy must return nil")
	}
	if c.MarkLost(driver.GPULostDestroyed, "late") != nil {
		t.Fatal("late markLost after destroy must return nil")
	}
	if c.MakeError(driver.GPUErrorFailed, "late") != nil {
		t.Fatal("late makeError after destroy must return nil")
	}
	if c.AcceptFrame(driver.GPUFrame{ViewID: 42, Generation: 2}) {
		t.Fatal("frames after destroy must be rejected")
	}
}

func TestResolveDynamicOffsetsAndClampLimits(t *testing.T) {
	layout := []driver.GPUBindGroupLayoutEntry{
		{Binding: 0, Type: driver.GPUBindingUniform, HasDynamicOffset: false},
		{Binding: 1, Type: driver.GPUBindingUniform, HasDynamicOffset: true},
		{Binding: 4, Type: driver.GPUBindingUniform, HasDynamicOffset: true},
	}
	got := resolveDynamicOffsets(layout, []uint32{256, 512})
	if got[1] != 256 || got[4] != 512 || got[0] != 0 {
		t.Fatalf("resolveDynamicOffsets = %v", got)
	}

	lim := ClampLimits(driver.GPULimits{MaxTextureDimension2D: 8192})
	if lim.MaxTextureDimension2D != 8192 || lim.MaxBindGroups == 0 || lim.MinUniformBufferAlignment == 0 {
		t.Fatalf("clampGPULimits = %+v", lim)
	}
}

func TestPassClassificationAndMipDim(t *testing.T) {
	// Swapchain vs offscreen pass classification (including depth-only shadow passes).
	if !isSwapchainPass(driver.GPUPass{}) {
		t.Error("empty pass should target swapchain")
	}
	if !isSwapchainPass(driver.GPUPass{ColorAttachments: []driver.GPUColorAttachment{{Texture: 0}}}) {
		t.Error("color texture 0 should target swapchain")
	}
	if isSwapchainPass(driver.GPUPass{ColorAttachments: []driver.GPUColorAttachment{{Texture: 5}}}) {
		t.Error("non-zero color texture must be offscreen")
	}
	if isSwapchainPass(driver.GPUPass{DepthStencil: &driver.GPUDepthStencilAttachment{Texture: 7}}) {
		t.Error("depth-only pass with non-zero depth texture must be offscreen")
	}
	if !isSwapchainPass(driver.GPUPass{DepthStencil: &driver.GPUDepthStencilAttachment{Texture: 0}}) {
		t.Error("depth-only pass with depth texture 0 should target swapchain")
	}
	if !isSwapchainPass(driver.GPUPass{
		ColorAttachments: []driver.GPUColorAttachment{{Texture: 0}},
		DepthStencil:     &driver.GPUDepthStencilAttachment{Texture: 7},
	}) {
		t.Error("surface color pass with explicit depth texture should count as swapchain pass")
	}
	if !isSwapchainPass(driver.GPUPass{
		ColorAttachments: []driver.GPUColorAttachment{{Texture: 5}, {Texture: 0}},
	}) {
		t.Error("MRT pass including surface color attachment at index > 0 should count as swapchain pass")
	}
	if !passNeedsSurfaceScratch(driver.GPUPass{
		ColorAttachments: []driver.GPUColorAttachment{{Texture: 0}},
		DepthStencil:     &driver.GPUDepthStencilAttachment{Texture: 7},
	}) {
		t.Error("surface color pass with an explicit depth texture should need a scratch color target")
	}
	if !passNeedsSurfaceScratch(driver.GPUPass{
		ColorAttachments: []driver.GPUColorAttachment{{Texture: 5}, {Texture: 0}},
	}) {
		t.Error("MRT pass mixing offscreen and surface color attachments should need a scratch color target")
	}
	if passNeedsSurfaceScratch(driver.GPUPass{ColorAttachments: []driver.GPUColorAttachment{{Texture: 0}}}) {
		t.Error("plain surface pass should not need a scratch color target")
	}
	if passNeedsSurfaceScratch(driver.GPUPass{
		ColorAttachments: []driver.GPUColorAttachment{{Texture: 0}},
		DepthStencil:     &driver.GPUDepthStencilAttachment{Texture: 0},
	}) {
		t.Error("surface pass with implicit depth attachment should not need a scratch color target")
	}
	if passNeedsSurfaceScratch(driver.GPUPass{DepthStencil: &driver.GPUDepthStencilAttachment{Texture: 7}}) {
		t.Error("depth-only pass should not need a scratch color target")
	}
	if passNeedsSurfaceScratch(driver.GPUPass{
		ColorAttachments: []driver.GPUColorAttachment{{Texture: 5}},
		DepthStencil:     &driver.GPUDepthStencilAttachment{Texture: 7},
	}) {
		t.Error("pure offscreen pass should not need a scratch color target")
	}

	// Scratch sample count follows attached offscreen textures rather than the canvas.
	sampleMap := map[driver.GPUID]int{2: 1, 3: 4, 8: 4}
	sampleOf := func(id driver.GPUID) int { return sampleMap[id] }
	if got := surfaceScratchSamples(driver.GPUPass{
		ColorAttachments: []driver.GPUColorAttachment{{Texture: 0}},
		DepthStencil:     &driver.GPUDepthStencilAttachment{Texture: 2},
	}, sampleOf); got != 1 {
		t.Errorf("surfaceScratchSamples(1x depth) = %d, want 1", got)
	}
	if got := surfaceScratchSamples(driver.GPUPass{
		ColorAttachments: []driver.GPUColorAttachment{{Texture: 0}},
		DepthStencil:     &driver.GPUDepthStencilAttachment{Texture: 3},
	}, sampleOf); got != 4 {
		t.Errorf("surfaceScratchSamples(4x depth) = %d, want 4", got)
	}
	if got := surfaceScratchSamples(driver.GPUPass{
		ColorAttachments: []driver.GPUColorAttachment{{Texture: 0}, {Texture: 8}},
	}, sampleOf); got != 4 {
		t.Errorf("surfaceScratchSamples(4x MRT color) = %d, want 4", got)
	}

	// DrawBuffers array for single non-zero attachment index satisfies WebGL 2 ordering.
	if got := glViewportY(2, 4, glRowsDown); got != 2 {
		t.Errorf("glViewportY(rows=glRowsDown) = %d, want 2", got)
	}
	if got := glScissorY(2, 4, glRowsDown); got != 2 {
		t.Errorf("glScissorY(rows=glRowsDown) = %d, want 2", got)
	}
	if got := glFrontFace(driver.GPUFrontCCW, glRowsDown); got != glCW {
		t.Errorf("glFrontFace(CCW, glRowsDown) = %#x, want %#x", got, glCW)
	}

	// Mip dimensions clamp at 1.
	if got := MipDim(128, 0); got != 128 {
		t.Errorf("MipDim(128, 0) = %d, want 128", got)
	}
	if got := MipDim(128, 2); got != 32 {
		t.Errorf("MipDim(128, 2) = %d, want 32", got)
	}
	if got := MipDim(128, 10); got != 1 {
		t.Errorf("MipDim(128, 10) = %d, want 1", got)
	}
}

func TestCompileSeparateStageShaders(t *testing.T) {
	vsIR := samplePipelineIR()
	fsIR := samplePipelineIR()

	// Distinct IR pointers exercise the non-shared-module compilation path.
	glSrc, err := compileWebGL2Shaders(
		driver.GPUShaderStage{IR: vsIR, EntryPoint: "vs_main"},
		driver.GPUShaderStage{IR: fsIR, EntryPoint: "fs_main"},
	)
	if err != nil {
		t.Fatalf("compileWebGL2Shaders separate: %v", err)
	}
	if len(glSrc.UniformBlocks) != 1 || len(glSrc.SamplerPairs) != 1 {
		t.Fatalf("expected deduplicated UB and sampler pair across stages: UBs=%+v SPs=%+v", glSrc.UniformBlocks, glSrc.SamplerPairs)
	}
}

func TestDecodeDrawIndirectArgs(t *testing.T) {
	buf := make([]byte, 40)
	binary.LittleEndian.PutUint32(buf[4:8], 6)
	binary.LittleEndian.PutUint32(buf[8:12], 3)
	binary.LittleEndian.PutUint32(buf[12:16], 2)
	binary.LittleEndian.PutUint32(buf[16:20], 1)
	vc, ic, fv, fi, ok := decodeDrawIndirectArgs(buf, 4)
	if !ok || vc != 6 || ic != 3 || fv != 2 || fi != 1 {
		t.Fatalf("decodeDrawIndirectArgs = (%d,%d,%d,%d,%v), want (6,3,2,1,true)", vc, ic, fv, fi, ok)
	}
	if _, _, _, _, ok := decodeDrawIndirectArgs(buf, 2); ok {
		t.Error("expected misaligned offset to fail")
	}
	if _, _, _, _, ok := decodeDrawIndirectArgs(buf, 28); ok {
		t.Error("expected out-of-bounds offset to fail")
	}
	if _, _, _, _, ok := decodeDrawIndirectArgs(buf, math.MaxUint64-3); ok {
		t.Error("expected uint64 overflow offset to fail")
	}

	idxBuf := make([]byte, 24)
	binary.LittleEndian.PutUint32(idxBuf[4:8], 12)
	binary.LittleEndian.PutUint32(idxBuf[8:12], 4)
	binary.LittleEndian.PutUint32(idxBuf[12:16], 3)
	negBase := int32(-2)
	binary.LittleEndian.PutUint32(idxBuf[16:20], uint32(negBase))
	binary.LittleEndian.PutUint32(idxBuf[20:24], 5)
	cnt, inst, firstIdx, baseVert, firstInst, ok := decodeDrawIndexedIndirectArgs(idxBuf, 4)
	if !ok || cnt != 12 || inst != 4 || firstIdx != 3 || baseVert != -2 || firstInst != 5 {
		t.Fatalf("decodeDrawIndexedIndirectArgs = (%d,%d,%d,%d,%d,%v), want (12,4,3,-2,5,true)", cnt, inst, firstIdx, baseVert, firstInst, ok)
	}
	if _, _, _, _, _, ok := decodeDrawIndexedIndirectArgs(idxBuf, 8); ok {
		t.Error("expected short indexed indirect buffer to fail")
	}
}

// withAPI is a with its API set to api, as MarkReady reports it.
func withAPI(a driver.GPUAdapterInfo, api string) driver.GPUAdapterInfo {
	a.API = api
	return a
}

func TestCompileWebGL2ShadersCachedArtifactsFastPath(t *testing.T) {
	ir := samplePipelineIR()
	var compileCalls int
	orig := glslCompilePipeline
	glslCompilePipeline = func(p *shaderir.Program, ver glsl.GLSLVersion) (glsl.PipelineSource, error) {
		compileCalls++
		return orig(p, ver)
	}
	t.Cleanup(func() { glslCompilePipeline = orig })

	cold, err := compileWebGL2ShadersWithCache(
		driver.GPUShaderStage{IR: ir, EntryPoint: "vs_main"},
		driver.GPUShaderStage{IR: ir, EntryPoint: "fs_main"},
		nil,
	)
	if err != nil {
		t.Fatalf("cold compileWebGL2ShadersWithCache: %v", err)
	}
	if compileCalls != 1 {
		t.Fatalf("cold compileCalls = %d, want 1", compileCalls)
	}

	ubs := make([]driver.GPUPipelineUniformBlock, len(cold.UniformBlocks))
	for i, u := range cold.UniformBlocks {
		ubs[i] = driver.GPUPipelineUniformBlock{Group: u.Group, Binding: u.Binding, BlockName: u.BlockName, Slot: u.Slot}
	}
	sps := make([]driver.GPUPipelineSamplerPair, len(cold.SamplerPairs))
	for i, sp := range cold.SamplerPairs {
		sps[i] = driver.GPUPipelineSamplerPair{
			Name: sp.Name, Unit: sp.Unit,
			TextureGroup: sp.TextureGroup, TextureBinding: sp.TextureBinding,
			SamplerGroup: sp.SamplerGroup, SamplerBinding: sp.SamplerBinding,
			HasSampler: sp.HasSampler, TextureType: int(sp.TextureType), Comparison: sp.Comparison,
		}
	}

	compileCalls = 0
	warm, err := compileWebGL2ShadersWithCache(
		driver.GPUShaderStage{IR: ir, EntryPoint: "vs_main"},
		driver.GPUShaderStage{IR: ir, EntryPoint: "fs_main"},
		&driver.GPUPipelineArtifacts{
			GLESVertexSource:   cold.VertexSource,
			GLESFragmentSource: cold.FragmentSource,
			GLESUniformBlocks:  ubs,
			GLESSamplerPairs:   sps,
		},
	)
	if err != nil {
		t.Fatalf("warm compileWebGL2ShadersWithCache: %v", err)
	}
	if compileCalls != 0 {
		t.Fatalf("warm compileCalls = %d, want 0", compileCalls)
	}
	if warm.VertexSource != cold.VertexSource || warm.FragmentSource != cold.FragmentSource ||
		!slices.Equal(warm.UniformBlocks, cold.UniformBlocks) || !slices.Equal(warm.SamplerPairs, cold.SamplerPairs) {
		t.Fatalf("warm mismatch:\n got  %+v\n want %+v", warm, cold)
	}

	// Depth-only fast path injects fallback empty fragment shader with 0 IR translations.
	compileCalls = 0
	warmDepth, err := compileWebGL2ShadersWithCache(
		driver.GPUShaderStage{IR: ir, EntryPoint: "vs_main"},
		driver.GPUShaderStage{},
		&driver.GPUPipelineArtifacts{
			GLESVertexSource:  cold.VertexSource,
			GLESUniformBlocks: ubs,
		},
	)
	if err != nil {
		t.Fatalf("warm depth compileWebGL2ShadersWithCache: %v", err)
	}
	if compileCalls != 0 || warmDepth.FragmentSource != webgl2EmptyFragSource || warmDepth.VertexSource != cold.VertexSource {
		t.Fatalf("warm depth unexpected result: calls=%d got=%+v", compileCalls, warmDepth)
	}

	// ES 3.10 / storage-buffer artifacts must not be accepted as WebGL 2 ES 3.00 shaders.
	compileCalls = 0
	es31Art := &driver.GPUPipelineArtifacts{
		GLESVertexSource:   strings.Replace(cold.VertexSource, "#version 300 es", "#version 310 es", 1),
		GLESFragmentSource: strings.Replace(cold.FragmentSource, "#version 300 es", "#version 310 es", 1),
		GLESStorageBuffers: []driver.GPUPipelineStorageBuffer{{Group: 0, Binding: 0, BlockName: "SB0", Slot: 0, ReadOnly: true}},
	}
	gotES30, err := compileWebGL2ShadersWithCache(
		driver.GPUShaderStage{IR: ir, EntryPoint: "vs_main"},
		driver.GPUShaderStage{IR: ir, EntryPoint: "fs_main"},
		es31Art,
	)
	if err != nil {
		t.Fatalf("es31 fallback compileWebGL2ShadersWithCache: %v", err)
	}
	if compileCalls != 1 || !strings.HasPrefix(gotES30.VertexSource, "#version 300 es") {
		t.Fatalf("expected ES 3.10 artifact rejection and ES 3.00 recompile, got calls=%d vs=%q", compileCalls, gotES30.VertexSource)
	}
}

// nsgotest.NoGPUCompute shows an app what this backend reports on a context without extensions, but for what OpenGL ES 3.0 lacks.
func TestFeaturesWithoutExtensionsAreTheTestedBaseline(t *testing.T) {
	want := driver.BaselineGLES3GPUFeatures()
	want.IndirectFirstInstance = true // The backend reads the arguments, where OpenGL ES 3.0 cannot.
	if got := (gl2Extensions{}).features(false, false); !reflect.DeepEqual(got, want) {
		t.Errorf("a context without extensions has %+v\nwant %+v; change driver.BaselineGLES3GPUFeatures with the backend", got, want)
	}
	// What the WebGL 2 specification requires.
	got := ClampLimits(driver.GPULimits{MaxTextureDimension2D: 2048, MaxTextureDimension3D: 256, MaxUniformBufferSize: 16384, MaxVertexAttributes: 16, MinUniformBufferAlignment: 256})
	// Package gpu reads the limits the backend leaves zero as the default ones.
	def := reflect.ValueOf(driver.DefaultGPULimits())
	for i, v := 0, reflect.ValueOf(&got).Elem(); i < v.NumField(); i++ {
		if v.Field(i).IsZero() {
			v.Field(i).Set(def.Field(i))
		}
	}
	if want := driver.BaselineGLES3GPULimits(); got != want {
		t.Errorf("limits = %+v\nwant %+v; change driver.BaselineGLES3GPULimits with the backend", got, want)
	}
}

func TestNorm16FormatsNeedTheExtension(t *testing.T) {
	for _, f := range []driver.GPUTextureFormat{driver.GPUFormatR16Unorm, driver.GPUFormatRG16Unorm, driver.GPUFormatRGBA16Unorm} {
		without, with := (gl2Extensions{}).formatUsages(), (gl2Extensions{norm16: true}).formatUsages()
		if want := driver.GPUFormatSampled | driver.GPUFormatFilterable | driver.GPUFormatRenderable | driver.GPUFormatBlendable; without[f] != 0 || with[f] != want {
			t.Errorf("%s = %b without EXT_texture_norm16 and %b with it, want 0 and %b", f, without[f], with[f], want)
		}
	}
}
