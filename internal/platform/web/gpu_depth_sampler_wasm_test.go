//go:build js && wasm

package web

import (
	"testing"

	"github.com/nsgo-dev/nsgo/internal/driver"
	"github.com/nsgo-dev/nsgo/internal/platform/webgl"
	"github.com/nsgo-dev/nsgo/internal/shader/wgsl"
)

const depthSamplerWGSL = `
@group(0) @binding(0) var depthTex: texture_depth_2d;
@group(1) @binding(0) var depthSamp: sampler;

struct VertexOut {
	@builtin(position) pos: vec4<f32>,
	@location(0) uv: vec2<f32>,
}

fn sample_depth(tex: texture_depth_2d, s: sampler, uv: vec2<f32>) -> f32 {
	return textureSample(tex, s, uv);
}

@vertex
fn vs_main(@location(0) pos: vec2<f32>) -> VertexOut {
	var out: VertexOut;
	out.pos = vec4<f32>(pos, 0.0, 1.0);
	out.uv = pos * vec2<f32>(0.5, -0.5) + vec2<f32>(0.5, 0.5);
	return out;
}

@fragment
fn fs_main(in: VertexOut) -> @location(0) vec4<f32> {
	let d = sample_depth(depthTex, depthSamp, in.uv);
	return vec4<f32>(d, d, d, 1.0);
}
`

// TestWebGPUSamplesDepthTextureWithNonFilteringSampler draws a depth texture cleared to 0.25 through a sampler in another bind group.
func TestWebGPUSamplesDepthTextureWithNonFilteringSampler(t *testing.T) {
	prog, err := wgsl.CompilePipeline(depthSamplerWGSL)
	if err != nil {
		t.Fatalf("CompilePipeline: %v", err)
	}
	g := newTestGPU(t, webgl.BackendWebGPU)
	g.submit(driver.GPUFrame{
		Ops: []driver.GPUResourceOp{
			{
				Kind: driver.GPUOpCreateBuffer,
				ID:   1,
				Buffer: &driver.GPUBufferDesc{
					Size:  uint64(len(packF32(-1, -1, 3, -1, -1, 3))),
					Usage: driver.GPUBufferVertex,
					Data:  packF32(-1, -1, 3, -1, -1, 3),
				},
			},
			{
				Kind: driver.GPUOpCreateTexture,
				ID:   2,
				Texture: &driver.GPUTextureDesc{
					Dimension: driver.GPUDim2D,
					Width:     4,
					Height:    4,
					Format:    driver.GPUFormatDepth32Float,
					Usage:     driver.GPUTextureRenderAttachment | driver.GPUTextureSampled,
				},
			},
			{
				Kind: driver.GPUOpCreateTexture,
				ID:   3,
				Texture: &driver.GPUTextureDesc{
					Dimension: driver.GPUDim2D,
					Width:     4,
					Height:    4,
					Format:    driver.GPUFormatRGBA8Unorm,
					Usage:     driver.GPUTextureRenderAttachment | driver.GPUTextureCopySrc,
				},
			},
			{
				Kind: driver.GPUOpCreateSampler,
				ID:   4,
				Sampler: &driver.GPUSamplerDesc{
					MinFilter: driver.GPUFilterNearest,
					MagFilter: driver.GPUFilterNearest,
				},
			},
			{
				Kind: driver.GPUOpCreateBindGroupLayout,
				ID:   5,
				BindGroupLayout: &driver.GPUBindGroupLayoutDesc{
					Entries: []driver.GPUBindGroupLayoutEntry{
						{Binding: 0, Visibility: driver.GPUStageFragment, Type: driver.GPUBindingTexture},
					},
				},
			},
			{
				Kind: driver.GPUOpCreateBindGroupLayout,
				ID:   6,
				BindGroupLayout: &driver.GPUBindGroupLayoutDesc{
					Entries: []driver.GPUBindGroupLayoutEntry{
						{Binding: 0, Visibility: driver.GPUStageFragment, Type: driver.GPUBindingSampler},
					},
				},
			},
			{
				Kind: driver.GPUOpCreateBindGroup,
				ID:   7,
				BindGroup: &driver.GPUBindGroupDesc{
					Layout: 5,
					Entries: []driver.GPUBindGroupEntry{
						{Binding: 0, Texture: 2},
					},
				},
			},
			{
				Kind: driver.GPUOpCreateBindGroup,
				ID:   8,
				BindGroup: &driver.GPUBindGroupDesc{
					Layout: 6,
					Entries: []driver.GPUBindGroupEntry{
						{Binding: 0, Sampler: 4},
					},
				},
			},
			{
				Kind: driver.GPUOpCreatePipeline,
				ID:   9,
				Pipeline: &driver.GPUPipelineDesc{
					Vertex:   driver.GPUShaderStage{IR: prog.IR, EntryPoint: "vs_main"},
					Fragment: driver.GPUShaderStage{IR: prog.IR, EntryPoint: "fs_main"},
					Layouts:  []driver.GPUID{5, 6},
					VertexBuffers: []driver.GPUVertexBufferLayout{{
						Stride: 8,
						Attributes: []driver.GPUVertexAttribute{
							{Location: 0, Offset: 0, Format: driver.GPUVertexFloat32x2},
						},
					}},
					Targets: []driver.GPUColorTargetState{{Format: driver.GPUFormatRGBA8Unorm}},
				},
			},
			{
				Kind:       driver.GPUOpReadTexture,
				ID:         3,
				ReadbackID: 301,
			},
		},
		Passes: []driver.GPUPass{
			{
				ColorAttachments: []driver.GPUColorAttachment{{
					Texture:    3,
					LoadOp:     driver.GPULoadClear,
					StoreOp:    driver.GPUStoreStore,
					ClearColor: driver.RGBA(0x0000ff, 1),
				}},
				DepthStencil: &driver.GPUDepthStencilAttachment{
					Texture:      2,
					DepthLoadOp:  driver.GPULoadClear,
					DepthStoreOp: driver.GPUStoreStore,
					ClearDepth:   0.25,
				},
			},
			{
				ColorAttachments: []driver.GPUColorAttachment{{
					Texture:    3,
					LoadOp:     driver.GPULoadClear,
					StoreOp:    driver.GPUStoreStore,
					ClearColor: driver.RGBA(0x0000ff, 1),
				}},
				Commands: []driver.GPUCommand{
					{Kind: driver.GPUCmdSetPipeline, ID: 9},
					{Kind: driver.GPUCmdSetBindGroup, Slot: 0, ID: 7},
					{Kind: driver.GPUCmdSetBindGroup, Slot: 1, ID: 8},
					{Kind: driver.GPUCmdSetVertexBuffer, Slot: 0, ID: 1},
					{Kind: driver.GPUCmdDraw, U0: 3, U1: 0},
				},
			},
		},
	})
	ev := g.next(t, driver.GPUEventReadback)
	if ev.Message != "" || len(ev.Pixels) != 4*4*4 {
		t.Fatalf("read back %d bytes (%s), want %d", len(ev.Pixels), ev.Message, 4*4*4)
	}
	if got := [4]byte(ev.Pixels[(2*4+2)*4:]); got != [4]byte{0x40, 0x40, 0x40, 0xff} {
		t.Fatalf("center pixel = %v, want [64 64 64 255]", got)
	}
}
