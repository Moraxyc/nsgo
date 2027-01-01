package gpu_test

import (
	"errors"
	"testing"

	"github.com/nsgo-dev/nsgo/gpu"
)

const storageTexture3DWGSL = `
@group(0) @binding(0) var vol: texture_storage_3d<rgba16float, write>;
@group(0) @binding(1) var<storage, read_write> dims: array<u32, 3>;

@compute @workgroup_size(2, 2, 2)
fn fill(@builtin(global_invocation_id) gid: vec3<u32>) {
	let size = textureDimensions(vol);
	if (gid.x == 0u && gid.y == 0u && gid.z == 0u) {
		dims[0] = size.x;
		dims[1] = size.y;
		dims[2] = size.z;
	}
	if (gid.x < size.x && gid.y < size.y && gid.z < size.z) {
		textureStore(vol, vec3<i32>(gid), vec4<f32>(f32(gid.x), f32(gid.y), f32(gid.z), 1.0));
	}
}
`

const sampleTexture3DWGSL = `
@group(0) @binding(0) var vol: texture_3d<f32>;
@group(0) @binding(1) var<storage, read_write> voxels: array<vec4<f32>>;

@compute @workgroup_size(2, 2, 2)
fn gather(@builtin(global_invocation_id) gid: vec3<u32>) {
	let size = textureDimensions(vol, 0);
	if (gid.x < size.x && gid.y < size.y && gid.z < size.z) {
		voxels[(gid.z * size.y + gid.y) * size.x + gid.x] = textureLoad(vol, vec3<i32>(gid), 0);
	}
}
`

// A compute shader writes a Dim3D texture through texture_storage_3d, and a later pass reads every voxel back through texture_3d without a buffer copy, on the software GPU and the host's hardware one (#5317).
func TestStorageTexture3DComputeToSample(t *testing.T) {
	const w, h, d = 4, 2, 6
	fillMod := gpu.MustCompileWGSL(storageTexture3DWGSL)
	gatherMod := gpu.MustCompileWGSL(sampleTexture3DWGSL)
	forEachComputeTarget(t, 4, 4, func(t *testing.T, ct computeTarget) {
		dev := ct.dev
		if !dev.SupportsTexture3D() || !dev.Capabilities().Features.StorageTextures {
			t.Skipf("%s has no 3D or storage textures", ct.name)
		}
		vol, err := dev.CreateTexture(nil, gpu.TextureDesc{Dimension: gpu.Dim3D, Width: w, Height: h, Depth: d, Format: gpu.FormatRGBA16Float, Usage: gpu.TextureSampled | gpu.TextureStorageBinding})
		if err != nil {
			t.Fatalf("CreateTexture Dim3D storage: %v", err)
		}
		defer vol.Close()
		dimsBuf, err := dev.CreateBuffer(nil, gpu.BufferDesc{Size: 16, Usage: gpu.UsageStorage | gpu.UsageCopySrc})
		if err != nil {
			t.Fatalf("CreateBuffer dims: %v", err)
		}
		voxBuf, err := dev.CreateBuffer(nil, gpu.BufferDesc{Size: w * h * d * 16, Usage: gpu.UsageStorage | gpu.UsageCopySrc})
		if err != nil {
			t.Fatalf("CreateBuffer voxels: %v", err)
		}
		fillLayout, err := dev.CreateBindGroupLayout(nil, []gpu.BindGroupLayoutEntry{
			{Binding: 0, Visibility: gpu.StageCompute, Type: gpu.BindingStorageTexture},
			{Binding: 1, Visibility: gpu.StageCompute, Type: gpu.BindingStorage},
		})
		if err != nil {
			t.Fatalf("CreateBindGroupLayout fill: %v", err)
		}
		fillGroup, err := dev.CreateBindGroup(nil, fillLayout, []gpu.BindGroupEntry{{Binding: 0, Texture: vol}, {Binding: 1, Buffer: dimsBuf}})
		if err != nil {
			t.Fatalf("CreateBindGroup fill: %v", err)
		}
		gatherLayout, err := dev.CreateBindGroupLayout(nil, []gpu.BindGroupLayoutEntry{
			{Binding: 0, Visibility: gpu.StageCompute, Type: gpu.BindingTexture},
			{Binding: 1, Visibility: gpu.StageCompute, Type: gpu.BindingStorage},
		})
		if err != nil {
			t.Fatalf("CreateBindGroupLayout gather: %v", err)
		}
		gatherGroup, err := dev.CreateBindGroup(nil, gatherLayout, []gpu.BindGroupEntry{{Binding: 0, Texture: vol}, {Binding: 1, Buffer: voxBuf}})
		if err != nil {
			t.Fatalf("CreateBindGroup gather: %v", err)
		}
		fill, err := dev.CreateComputePipeline(nil, gpu.ComputePipelineDesc{Compute: gpu.ShaderStage{Module: fillMod, EntryPoint: "fill"}, Layouts: []*gpu.BindGroupLayout{fillLayout}})
		if err != nil {
			t.Fatalf("CreateComputePipeline fill: %v", err)
		}
		gather, err := dev.CreateComputePipeline(nil, gpu.ComputePipelineDesc{Compute: gpu.ShaderStage{Module: gatherMod, EntryPoint: "gather"}, Layouts: []*gpu.BindGroupLayout{gatherLayout}})
		if err != nil {
			t.Fatalf("CreateComputePipeline gather: %v", err)
		}
		enc := dev.BeginEncoder()
		cp := enc.BeginComputePass()
		cp.SetPipeline(fill)
		cp.SetBindGroup(0, fillGroup)
		if err := cp.Dispatch(w/2, h/2, d/2); err != nil {
			t.Fatalf("Dispatch fill: %v", err)
		}
		cp.End()
		cp = enc.BeginComputePass()
		cp.SetPipeline(gather)
		cp.SetBindGroup(0, gatherGroup)
		if err := cp.Dispatch(w/2, h/2, d/2); err != nil {
			t.Fatalf("Dispatch gather: %v", err)
		}
		cp.End()
		ct.submit(t, enc)

		if got := ct.readUint32s(t, dimsBuf, 3); got[0] != w || got[1] != h || got[2] != d {
			t.Errorf("%s textureDimensions(texture_storage_3d) = %v, want [%d %d %d]", ct.name, got, w, h, d)
		}
		raw := ct.readBytes(t, voxBuf, 0, 0)
		if len(raw) != w*h*d*16 {
			t.Fatalf("%s voxel readback = %d bytes, want %d", ct.name, len(raw), w*h*d*16)
		}
		for z := range d {
			for y := range h {
				for x := range w {
					i := ((z*h+y)*w + x) * 16
					got := [4]float32{f32(raw[i:]), f32(raw[i+4:]), f32(raw[i+8:]), f32(raw[i+12:])}
					if want := [4]float32{float32(x), float32(y), float32(z), 1}; got != want {
						t.Fatalf("%s voxel (%d,%d,%d) = %v, want %v", ct.name, x, y, z, got, want)
					}
				}
			}
		}
	})
}

func TestStorageTexture3DValidation(t *testing.T) {
	dev := gpu.NewSoftwareRenderer(4, 4, gpu.FormatUndefined).Device()
	for _, tc := range []struct {
		name string
		desc gpu.TextureDesc
		want error
	}{
		{"storage", gpu.TextureDesc{Dimension: gpu.Dim3D, Width: 4, Height: 4, Depth: 4, Format: gpu.FormatRGBA16Float, Usage: gpu.TextureSampled | gpu.TextureStorageBinding}, nil},
		{"compressed", gpu.TextureDesc{Dimension: gpu.Dim3D, Width: 4, Height: 4, Depth: 4, Format: gpu.FormatBC7RGBAUnorm, Usage: gpu.TextureSampled | gpu.TextureStorageBinding}, gpu.ErrInvalidDescriptor},
		{"depth", gpu.TextureDesc{Dimension: gpu.Dim3D, Width: 4, Height: 4, Depth: 4, Format: gpu.FormatDepth32Float, Usage: gpu.TextureStorageBinding}, gpu.ErrInvalidDescriptor},
	} {
		t.Run(tc.name, func(t *testing.T) {
			tex, err := dev.CreateTexture(nil, tc.desc)
			if !errors.Is(err, tc.want) || (tc.want == nil && err != nil) {
				t.Fatalf("CreateTexture = %v, want %v", err, tc.want)
			}
			if tex != nil {
				tex.Close()
			}
		})
	}
	noStorage := gpu.NewSoftwareRendererFromConfig(4, 4, gpu.SoftwareRendererConfig{Features: &gpu.Features{Texture3D: true, Compute: true}}).Device()
	if _, err := noStorage.CreateTexture(nil, gpu.TextureDesc{Dimension: gpu.Dim3D, Width: 4, Height: 4, Depth: 4, Format: gpu.FormatRGBA16Float, Usage: gpu.TextureStorageBinding}); !errors.Is(err, gpu.ErrUnsupported) {
		t.Fatalf("CreateTexture without StorageTextures = %v, want ErrUnsupported", err)
	}
}

// TestWGSLStorageTexture3DValidation rejects 2D coordinates on a texture_storage_3d and 3D ones on a texture_storage_2d.
func TestWGSLStorageTexture3DValidation(t *testing.T) {
	for _, src := range []string{
		`@group(0) @binding(0) var v: texture_storage_3d<rgba16float, write>;
@compute @workgroup_size(1) fn main() { textureStore(v, vec2<i32>(0, 0), vec4<f32>(1.0)); }`,
		`@group(0) @binding(0) var v: texture_storage_2d<rgba16float, write>;
@compute @workgroup_size(1) fn main() { textureStore(v, vec3<i32>(0, 0, 0), vec4<f32>(1.0)); }`,
	} {
		if _, err := gpu.CompileWGSL(src); !errors.Is(err, gpu.ErrShaderCompile) {
			t.Errorf("CompileWGSL(%q) = %v, want ErrShaderCompile", src, err)
		}
	}
}
