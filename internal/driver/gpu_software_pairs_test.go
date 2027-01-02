package driver

import (
	"fmt"
	"strings"
	"testing"

	"github.com/nsgo-dev/nsgo/internal/shader/wgsl"
)

// pairsScene draws the bottom left corner of the target in draws equal triangles with a fragment stage that runs body over two textures and two samplers: wide is red on its left half and green on its right, blue is all blue, wrap repeats and edge clamps.
func pairsScene(t testing.TB, body string, draws int) (*GPUSoftwareDevice, GPUFrame) {
	t.Helper()
	prog, err := wgsl.CompilePipeline(`
@group(0) @binding(0) var wide: texture_2d<f32>;
@group(0) @binding(1) var blue: texture_2d<f32>;
@group(0) @binding(2) var wrap: sampler;
@group(0) @binding(3) var edge: sampler;
@vertex fn vs_main(@location(0) p: vec2<f32>) -> @builtin(position) vec4<f32> { return vec4<f32>(p, 0.0, 1.0); }
@fragment fn fs_main() -> @location(0) vec4<f32> {
` + body + `
}`)
	if err != nil {
		t.Fatal(err)
	}
	dev := NewGPUSoftwareDevice(16, 16, GPUViewConfig{ColorFormat: GPUFormatRGBA8Unorm})
	t.Cleanup(dev.Close)
	verts := packF32s(-1, -1, -0.5, -1, -1, -0.5)
	texture := func(id GPUID, w uint32, pix ...byte) []GPUResourceOp {
		return []GPUResourceOp{
			{Kind: GPUOpCreateTexture, ID: id, Texture: &GPUTextureDesc{Dimension: GPUDim2D, Width: w, Height: 1, MipLevels: 1, Format: GPUFormatRGBA8Unorm, Usage: GPUTextureSampled | GPUTextureCopyDst}},
			{Kind: GPUOpWriteTexture, TextureDst: GPUTextureCopy{Texture: id}, Data: pix},
		}
	}
	ops := append(texture(2, 2, 255, 0, 0, 255, 0, 255, 0, 255), texture(3, 1, 0, 0, 255, 255)...)
	var entries []GPUBindGroupLayoutEntry
	for i, kind := range []GPUBindingType{GPUBindingTexture, GPUBindingTexture, GPUBindingSampler, GPUBindingSampler} {
		entries = append(entries, GPUBindGroupLayoutEntry{Binding: uint32(i), Visibility: GPUStageFragment, Type: kind})
	}
	ops = append(ops,
		GPUResourceOp{Kind: GPUOpCreateBuffer, ID: 1, Buffer: &GPUBufferDesc{Size: uint64(len(verts)), Usage: GPUBufferVertex, Data: verts}},
		GPUResourceOp{Kind: GPUOpCreateSampler, ID: 4, Sampler: &GPUSamplerDesc{AddressU: GPUAddressRepeat, AddressV: GPUAddressRepeat}},
		GPUResourceOp{Kind: GPUOpCreateSampler, ID: 5, Sampler: &GPUSamplerDesc{AddressU: GPUAddressClampToEdge, AddressV: GPUAddressClampToEdge}},
		GPUResourceOp{Kind: GPUOpCreateBindGroupLayout, ID: 6, BindGroupLayout: &GPUBindGroupLayoutDesc{Entries: entries}},
		GPUResourceOp{Kind: GPUOpCreateBindGroup, ID: 7, BindGroup: &GPUBindGroupDesc{Layout: 6, Entries: []GPUBindGroupEntry{
			{Binding: 0, Texture: 2}, {Binding: 1, Texture: 3}, {Binding: 2, Sampler: 4}, {Binding: 3, Sampler: 5},
		}}},
		GPUResourceOp{Kind: GPUOpCreatePipeline, ID: 8, Pipeline: &GPUPipelineDesc{
			Vertex:        GPUShaderStage{IR: prog.IR, EntryPoint: "vs_main"},
			Fragment:      GPUShaderStage{IR: prog.IR, EntryPoint: "fs_main"},
			Layouts:       []GPUID{6},
			VertexBuffers: []GPUVertexBufferLayout{{Stride: 8, Attributes: []GPUVertexAttribute{{Format: GPUVertexFloat32x2}}}},
			Targets:       []GPUColorTargetState{{Format: GPUFormatRGBA8Unorm, WriteMask: GPUColorWriteAll}},
		}},
	)
	if _, err := dev.Submit(GPUFrame{Ops: ops}); err != nil {
		t.Fatal(err)
	}
	commands := []GPUCommand{{Kind: GPUCmdSetPipeline, ID: 8}, {Kind: GPUCmdSetBindGroup, ID: 7}, {Kind: GPUCmdSetVertexBuffer, ID: 1}}
	for range draws {
		commands = append(commands, GPUCommand{Kind: GPUCmdDraw, U0: 3})
	}
	return dev, GPUFrame{Passes: []GPUPass{{
		ColorAttachments: []GPUColorAttachment{{LoadOp: GPULoadClear, StoreOp: GPUStoreStore}},
		Commands:         commands,
	}}}
}

// TestSoftwareStageSharesTexturePairs checks that reads of one texture through one sampler share a pair, and that another texture, another sampler or none at all has its own.
func TestSoftwareStageSharesTexturePairs(t *testing.T) {
	dev, frame := pairsScene(t, `
	let uv = vec2<f32>(1.25, 0.5);
	var c = vec4<f32>(0.0, 0.0, 0.0, 1.0);
	c.x = textureSampleLevel(wide, wrap, uv, 0.0).x * textureSampleLevel(wide, wrap, uv + vec2<f32>(1.0, 0.0), 0.0).x;
	c.y = textureSampleLevel(wide, edge, uv, 0.0).y * textureSampleLevel(wide, edge, uv + vec2<f32>(0.5, 0.0), 0.0).y;
	c.z = textureSampleLevel(blue, wrap, uv, 0.0).z * textureSampleLevel(blue, wrap, uv.yx, 0.0).z;
	return c * textureLoad(wide, vec2<i32>(1, 0), 0).y * f32(textureDimensions(wide).y);`, 1)
	if _, err := dev.Submit(frame); err != nil {
		t.Fatal(err)
	}
	pix := dev.SurfaceImage().Pix
	if got := [4]byte(pix[15*16*4:]); got != [4]byte{255, 255, 255, 255} {
		t.Errorf("the corner is %v, want white: a read used another read's texture or sampler", got)
	}
	st := dev.pipelines[8].prog.stages[softFragment].of.Load().st
	if len(st.pairs) != 4 || len(st.texs) <= len(st.pairs) {
		t.Errorf("%d texture instructions have the pairs %v, want 4 pairs", len(st.texs), st.pairs)
	}
	for i, a := range st.texs {
		if p := st.pairs[a.pair]; p.tex != a.tex || p.samp != a.samp {
			t.Errorf("texture instruction %d reads %d through %d and has the pair %v", i, a.tex, a.samp, p)
		}
	}
}

// BenchmarkGPUSoftwareTextureReads draws 500 triangles of a few pixels with a fragment stage that reads two textures 32 times, where setting up a draw is most of the work.
func BenchmarkGPUSoftwareTextureReads(b *testing.B) {
	var body strings.Builder
	body.WriteString("	var c = vec4<f32>();\n")
	for i := range 16 {
		fmt.Fprintf(&body, "	c += textureSampleLevel(wide, wrap, vec2<f32>(%d.25, 0.5), 0.0) + textureSampleLevel(blue, edge, vec2<f32>(0.5, %d.5), 0.0);\n", i, i)
	}
	dev, frame := pairsScene(b, body.String()+"	return c;", 500)
	for b.Loop() {
		if _, err := dev.Submit(frame); err != nil {
			b.Fatal(err)
		}
	}
}
