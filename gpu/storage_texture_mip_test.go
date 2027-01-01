package gpu_test

import (
	"encoding/binary"
	"errors"
	"fmt"
	"testing"

	"github.com/nsgo-dev/nsgo/gpu"
)

const storageMipWGSL = `
@group(0) @binding(0) var dst: texture_storage_2d<rgba8unorm, write>;
@group(0) @binding(1) var<uniform> marker: vec4<u32>;

@compute @workgroup_size(4, 4)
fn fill(@builtin(global_invocation_id) gid: vec3<u32>) {
	let size = textureDimensions(dst);
	if (gid.x < size.x && gid.y < size.y) {
		textureStore(dst, vec2<i32>(gid.xy), vec4<f32>(f32(size.x), f32(size.y), f32(gid.x * 16u + gid.y), f32(marker.x)) / 255.0);
	}
}
`

// A compute pass writes every mip level of a mip chain, and every level of every layer of a 2D-array texture, each through a storage binding of that one subresource, and each level reads back its own size, texel coordinates and marker, on the software GPU and the host's hardware one (#6023).
func TestStorageTextureMipLevels(t *testing.T) {
	const w, h = 16, 8
	mod := gpu.MustCompileWGSL(storageMipWGSL)
	forEachComputeTarget(t, 1, 1, func(t *testing.T, ct computeTarget) {
		dev := ct.dev
		if !dev.Capabilities().Features.StorageTextures {
			t.Skipf("%s has no storage textures", ct.name)
		}
		t.Logf("running on %s (%s)", ct.name, dev.Adapter().Description)
		layout, err := dev.CreateBindGroupLayout(nil, []gpu.BindGroupLayoutEntry{
			{Binding: 0, Visibility: gpu.StageCompute, Type: gpu.BindingStorageTexture},
			{Binding: 1, Visibility: gpu.StageCompute, Type: gpu.BindingUniform},
		})
		if err != nil {
			t.Fatalf("CreateBindGroupLayout: %v", err)
		}
		pipe, err := dev.CreateComputePipeline(nil, gpu.ComputePipelineDesc{Compute: gpu.ShaderStage{Module: mod, EntryPoint: "fill"}, Layouts: []*gpu.BindGroupLayout{layout}})
		if err != nil {
			t.Fatalf("CreateComputePipeline: %v", err)
		}
		chain, err := dev.CreateTexture(nil, gpu.TextureDesc{Width: w, Height: h, MipLevels: gpu.MaxMipLevels(w, h), Format: gpu.FormatRGBA8Unorm, Usage: gpu.TextureStorageBinding | gpu.TextureCopySrc})
		if err != nil {
			t.Fatalf("CreateTexture mip chain: %v", err)
		}
		defer chain.Close()
		array, err := dev.CreateTexture(nil, gpu.TextureDesc{Dimension: gpu.Dim2DArray, Width: w, Height: h, Layers: 3, MipLevels: 3, Format: gpu.FormatRGBA8Unorm, Usage: gpu.TextureStorageBinding | gpu.TextureCopySrc})
		if err != nil {
			t.Fatalf("CreateTexture array: %v", err)
		}
		defer array.Close()

		type subresource struct {
			tex          *gpu.Texture
			name         string
			level, layer uint32
			marker       uint8
		}
		var subs []subresource
		for level := range gpu.MaxMipLevels(w, h) {
			subs = append(subs, subresource{chain, "chain", level, 0, uint8(len(subs) + 1)})
		}
		for layer := range uint32(3) {
			for level := range uint32(3) {
				subs = append(subs, subresource{array, "array", level, layer, uint8(len(subs) + 1)})
			}
		}

		enc := dev.BeginEncoder()
		cp := enc.BeginComputePass()
		cp.SetPipeline(pipe)
		for _, s := range subs {
			markerBuf, err := dev.CreateBuffer(nil, gpu.BufferDesc{Size: 16, Usage: gpu.UsageUniform | gpu.UsageCopyDst})
			if err != nil {
				t.Fatalf("CreateBuffer marker: %v", err)
			}
			marker := make([]byte, 16)
			binary.LittleEndian.PutUint32(marker, uint32(s.marker))
			dev.WriteBuffer(markerBuf, 0, marker)
			group, err := dev.CreateBindGroup(nil, layout, []gpu.BindGroupEntry{{Binding: 0, Texture: s.tex, MipLevel: s.level, ArrayLayer: s.layer}, {Binding: 1, Buffer: markerBuf}})
			if err != nil {
				t.Fatalf("CreateBindGroup %s level %d layer %d: %v", s.name, s.level, s.layer, err)
			}
			cp.SetBindGroup(0, group)
			if err := cp.Dispatch(w/4, h/4, 1); err != nil {
				t.Fatalf("Dispatch %s level %d layer %d: %v", s.name, s.level, s.layer, err)
			}
		}
		cp.End()
		ct.submit(t, enc)

		for _, s := range subs {
			lw, lh := max(uint32(w)>>s.level, 1), max(uint32(h)>>s.level, 1)
			px := ct.readTexture(t, s.tex, gpu.TextureRegion{MipLevel: s.level, ArrayLayer: s.layer, Width: lw, Height: lh})
			if len(px) != int(lw*lh*4) {
				t.Fatalf("%s %s level %d layer %d readback = %d bytes, want %d", ct.name, s.name, s.level, s.layer, len(px), lw*lh*4)
			}
			for y := range lh {
				for x := range lw {
					i := (y*lw + x) * 4
					got := [4]uint8{px[i], px[i+1], px[i+2], px[i+3]}
					if want := [4]uint8{uint8(lw), uint8(lh), uint8(x*16 + y), s.marker}; got != want {
						t.Fatalf("%s %s level %d layer %d texel (%d,%d) = %v, want %v (size, coordinates, marker)", ct.name, s.name, s.level, s.layer, x, y, got, want)
					}
				}
			}
		}
	})
}

const storageMip3DWGSL = `
@group(0) @binding(0) var dst: texture_storage_3d<rgba8unorm, write>;

@compute @workgroup_size(4, 4, 4)
fn fill(@builtin(global_invocation_id) gid: vec3<u32>) {
	let size = textureDimensions(dst);
	if (gid.x < size.x && gid.y < size.y && gid.z < size.z) {
		textureStore(dst, vec3<i32>(gid), vec4<f32>(f32(size.x), f32(size.y), f32(size.z), f32(gid.z * 64u + gid.y * 8u + gid.x)) / 255.0);
	}
}
`

// A storage binding of a Dim3D texture's mip level writes every depth slice of that level (#6023).
func TestStorageTexture3DMipLevels(t *testing.T) {
	const size, levels = 4, 3
	mod := gpu.MustCompileWGSL(storageMip3DWGSL)
	forEachComputeTarget(t, 1, 1, func(t *testing.T, ct computeTarget) {
		dev := ct.dev
		if !dev.SupportsTexture3D() || !dev.Capabilities().Features.StorageTextures {
			t.Skipf("%s has no 3D or storage textures", ct.name)
		}
		layout, err := dev.CreateBindGroupLayout(nil, []gpu.BindGroupLayoutEntry{{Binding: 0, Visibility: gpu.StageCompute, Type: gpu.BindingStorageTexture}})
		if err != nil {
			t.Fatalf("CreateBindGroupLayout: %v", err)
		}
		pipe, err := dev.CreateComputePipeline(nil, gpu.ComputePipelineDesc{Compute: gpu.ShaderStage{Module: mod, EntryPoint: "fill"}, Layouts: []*gpu.BindGroupLayout{layout}})
		if err != nil {
			t.Fatalf("CreateComputePipeline: %v", err)
		}
		vol, err := dev.CreateTexture(nil, gpu.TextureDesc{Dimension: gpu.Dim3D, Width: size, Height: size, Depth: size, MipLevels: levels, Format: gpu.FormatRGBA8Unorm, Usage: gpu.TextureStorageBinding | gpu.TextureCopySrc})
		if err != nil {
			t.Fatalf("CreateTexture Dim3D: %v", err)
		}
		defer vol.Close()

		enc := dev.BeginEncoder()
		cp := enc.BeginComputePass()
		cp.SetPipeline(pipe)
		for level := range uint32(levels) {
			group, err := dev.CreateBindGroup(nil, layout, []gpu.BindGroupEntry{{Binding: 0, Texture: vol, MipLevel: level}})
			if err != nil {
				t.Fatalf("CreateBindGroup level %d: %v", level, err)
			}
			cp.SetBindGroup(0, group)
			if err := cp.Dispatch(1, 1, 1); err != nil {
				t.Fatalf("Dispatch level %d: %v", level, err)
			}
		}
		cp.End()
		ct.submit(t, enc)

		for level := range uint32(levels) {
			n := uint32(size) >> level
			for z := range n {
				px := ct.readTexture(t, vol, gpu.TextureRegion{MipLevel: level, Z: z, Width: n, Height: n})
				if len(px) != int(n*n*4) {
					t.Fatalf("%s level %d slice %d readback = %d bytes, want %d", ct.name, level, z, len(px), n*n*4)
				}
				for y := range n {
					for x := range n {
						i := (y*n + x) * 4
						got := [4]uint8{px[i], px[i+1], px[i+2], px[i+3]}
						if want := [4]uint8{uint8(n), uint8(n), uint8(n), uint8(z*64 + y*8 + x)}; got != want {
							t.Fatalf("%s level %d voxel (%d,%d,%d) = %v, want %v (size, coordinates)", ct.name, level, x, y, z, got, want)
						}
					}
				}
			}
		}
	})
}

// CreateBindGroup refuses a storage binding's mip level or array layer outside its texture, and either on a binding that is not a storage texture (#6023).
func TestStorageTextureSubresourceValidation(t *testing.T) {
	dev := gpu.NewSoftwareRenderer(4, 4, gpu.FormatUndefined).Device()
	tex, err := dev.CreateTexture(nil, gpu.TextureDesc{Dimension: gpu.Dim2DArray, Width: 8, Height: 8, Layers: 2, MipLevels: 3, Format: gpu.FormatRGBA8Unorm, Usage: gpu.TextureStorageBinding | gpu.TextureSampled})
	if err != nil {
		t.Fatalf("CreateTexture: %v", err)
	}
	defer tex.Close()
	vol, err := dev.CreateTexture(nil, gpu.TextureDesc{Dimension: gpu.Dim3D, Width: 4, Height: 4, Depth: 4, MipLevels: 2, Format: gpu.FormatRGBA16Float, Usage: gpu.TextureStorageBinding})
	if err != nil {
		t.Fatalf("CreateTexture Dim3D: %v", err)
	}
	defer vol.Close()
	storage, err := dev.CreateBindGroupLayout(nil, []gpu.BindGroupLayoutEntry{{Binding: 0, Visibility: gpu.StageCompute, Type: gpu.BindingStorageTexture}})
	if err != nil {
		t.Fatalf("CreateBindGroupLayout storage: %v", err)
	}
	sampled, err := dev.CreateBindGroupLayout(nil, []gpu.BindGroupLayoutEntry{{Binding: 0, Visibility: gpu.StageCompute, Type: gpu.BindingTexture}})
	if err != nil {
		t.Fatalf("CreateBindGroupLayout sampled: %v", err)
	}
	for i, tc := range []struct {
		layout *gpu.BindGroupLayout
		entry  gpu.BindGroupEntry
		want   error
	}{
		{storage, gpu.BindGroupEntry{Texture: tex, MipLevel: 2, ArrayLayer: 1}, nil},
		{storage, gpu.BindGroupEntry{Texture: tex, MipLevel: 3}, gpu.ErrInvalidDescriptor},
		{storage, gpu.BindGroupEntry{Texture: tex, ArrayLayer: 2}, gpu.ErrInvalidDescriptor},
		{storage, gpu.BindGroupEntry{Texture: vol, MipLevel: 1}, nil},
		{storage, gpu.BindGroupEntry{Texture: vol, ArrayLayer: 1}, gpu.ErrInvalidDescriptor},
		{sampled, gpu.BindGroupEntry{Texture: tex, MipLevel: 1}, gpu.ErrInvalidDescriptor},
		{sampled, gpu.BindGroupEntry{Texture: tex, ArrayLayer: 1}, gpu.ErrInvalidDescriptor},
	} {
		t.Run(fmt.Sprint(i), func(t *testing.T) {
			_, err := dev.CreateBindGroup(nil, tc.layout, []gpu.BindGroupEntry{tc.entry})
			if !errors.Is(err, tc.want) || (tc.want == nil && err != nil) {
				t.Fatalf("CreateBindGroup = %v, want %v", err, tc.want)
			}
		})
	}
}

const storageMipChainWGSL = `
@group(0) @binding(0) var src: texture_2d<f32>;
@group(0) @binding(1) var dst: texture_storage_2d<rgba8unorm, write>;
@group(0) @binding(2) var<uniform> level: vec4<u32>;

@compute @workgroup_size(4, 4)
fn down(@builtin(global_invocation_id) gid: vec3<u32>) {
	let size = textureDimensions(dst);
	if (gid.x < size.x && gid.y < size.y) {
		let c = textureLoad(src, vec2<i32>(gid.xy) * 2, i32(level.x) - 1);
		textureStore(dst, vec2<i32>(gid.xy), vec4<f32>(c.r + 1.0 / 255.0, c.g, c.b, 1.0));
	}
}
`

// One compute pass makes each level of a mip chain from the previous one, reading it through a sampled binding of the texture whose next level a storage binding writes (#6023).
func TestStorageTextureMipChainReadsPreviousLevel(t *testing.T) {
	const size = 8
	mod := gpu.MustCompileWGSL(storageMipChainWGSL)
	forEachComputeTarget(t, 1, 1, func(t *testing.T, ct computeTarget) {
		dev := ct.dev
		if !dev.Capabilities().Features.StorageTextures {
			t.Skipf("%s has no storage textures", ct.name)
		}
		layout, err := dev.CreateBindGroupLayout(nil, []gpu.BindGroupLayoutEntry{
			{Binding: 0, Visibility: gpu.StageCompute, Type: gpu.BindingTexture},
			{Binding: 1, Visibility: gpu.StageCompute, Type: gpu.BindingStorageTexture},
			{Binding: 2, Visibility: gpu.StageCompute, Type: gpu.BindingUniform},
		})
		if err != nil {
			t.Fatalf("CreateBindGroupLayout: %v", err)
		}
		pipe, err := dev.CreateComputePipeline(nil, gpu.ComputePipelineDesc{Compute: gpu.ShaderStage{Module: mod, EntryPoint: "down"}, Layouts: []*gpu.BindGroupLayout{layout}})
		if err != nil {
			t.Fatalf("CreateComputePipeline: %v", err)
		}
		levels := gpu.MaxMipLevels(size, size)
		tex, err := dev.CreateTexture(nil, gpu.TextureDesc{Width: size, Height: size, MipLevels: levels, Format: gpu.FormatRGBA8Unorm, Usage: gpu.TextureStorageBinding | gpu.TextureSampled | gpu.TextureCopyDst | gpu.TextureCopySrc})
		if err != nil {
			t.Fatalf("CreateTexture: %v", err)
		}
		defer tex.Close()
		base := make([]byte, size*size*4)
		for y := range size {
			for x := range size {
				copy(base[(y*size+x)*4:], []byte{10, byte(x*16 + y), 7, 255})
			}
		}
		dev.WriteTexture(tex, gpu.TextureCopy{Texture: tex}, base, gpu.DataLayout{BytesPerRow: size * 4, RowsPerImage: size})

		enc := dev.BeginEncoder()
		cp := enc.BeginComputePass()
		cp.SetPipeline(pipe)
		for level := uint32(1); level < levels; level++ {
			data := make([]byte, 16)
			binary.LittleEndian.PutUint32(data, level)
			buf, err := dev.CreateBuffer(nil, gpu.BufferDesc{Usage: gpu.UsageUniform, Data: data})
			if err != nil {
				t.Fatalf("CreateBuffer: %v", err)
			}
			group, err := dev.CreateBindGroup(nil, layout, []gpu.BindGroupEntry{{Binding: 0, Texture: tex}, {Binding: 1, Texture: tex, MipLevel: level}, {Binding: 2, Buffer: buf}})
			if err != nil {
				t.Fatalf("CreateBindGroup level %d: %v", level, err)
			}
			cp.SetBindGroup(0, group)
			if err := cp.Dispatch(size/4, size/4, 1); err != nil {
				t.Fatalf("Dispatch level %d: %v", level, err)
			}
		}
		cp.End()
		ct.submit(t, enc)

		for level := range levels {
			n := uint32(size) >> level
			px := ct.readTexture(t, tex, gpu.TextureRegion{MipLevel: level, Width: n, Height: n})
			if len(px) != int(n*n*4) {
				t.Fatalf("%s level %d readback = %d bytes, want %d", ct.name, level, len(px), n*n*4)
			}
			for i := range n * n {
				x, y := i%n, i/n
				if got, want := [4]byte(px[i*4:]), [4]byte{byte(10 + level), byte(x<<level*16 + y<<level), 7, 255}; got != want {
					t.Fatalf("%s level %d texel (%d,%d) = %v, want %v", ct.name, level, x, y, got, want)
				}
			}
		}
	})
}

const storageLayersWGSL = `
@group(0) @binding(0) var a: texture_storage_2d<rgba8unorm, write>;
@group(0) @binding(1) var b: texture_storage_2d<rgba8unorm, write>;

@compute @workgroup_size(4, 4)
fn fill(@builtin(global_invocation_id) gid: vec3<u32>) {
	let at = vec2<i32>(gid.xy);
	textureStore(a, at, vec4<f32>(f32(gid.x), f32(gid.y), 1.0, 255.0) / 255.0);
	textureStore(b, at, vec4<f32>(f32(gid.x), f32(gid.y), 2.0, 255.0) / 255.0);
}
`

// One dispatch writes two layers of a 2D-array texture, or two faces of a cube, each through a storage binding of its own (#6023).
func TestStorageTextureLayersInOneDispatch(t *testing.T) {
	const size = 4
	mod := gpu.MustCompileWGSL(storageLayersWGSL)
	forEachComputeTarget(t, 1, 1, func(t *testing.T, ct computeTarget) {
		dev := ct.dev
		if !dev.Capabilities().Features.StorageTextures {
			t.Skipf("%s has no storage textures", ct.name)
		}
		layout, err := dev.CreateBindGroupLayout(nil, []gpu.BindGroupLayoutEntry{
			{Binding: 0, Visibility: gpu.StageCompute, Type: gpu.BindingStorageTexture},
			{Binding: 1, Visibility: gpu.StageCompute, Type: gpu.BindingStorageTexture},
		})
		if err != nil {
			t.Fatalf("CreateBindGroupLayout: %v", err)
		}
		pipe, err := dev.CreateComputePipeline(nil, gpu.ComputePipelineDesc{Compute: gpu.ShaderStage{Module: mod, EntryPoint: "fill"}, Layouts: []*gpu.BindGroupLayout{layout}})
		if err != nil {
			t.Fatalf("CreateComputePipeline: %v", err)
		}
		for _, tc := range []struct {
			name   string
			dim    gpu.TextureDimension
			layers uint32
		}{{"array", gpu.Dim2DArray, 2}, {"cube", gpu.DimCube, 6}} {
			t.Run(tc.name, func(t *testing.T) {
				tex, err := dev.CreateTexture(nil, gpu.TextureDesc{Dimension: tc.dim, Width: size, Height: size, Layers: tc.layers, Format: gpu.FormatRGBA8Unorm, Usage: gpu.TextureStorageBinding | gpu.TextureCopySrc})
				if err != nil {
					t.Fatalf("CreateTexture: %v", err)
				}
				defer tex.Close()
				group, err := dev.CreateBindGroup(nil, layout, []gpu.BindGroupEntry{{Binding: 0, Texture: tex}, {Binding: 1, Texture: tex, ArrayLayer: 1}})
				if err != nil {
					t.Fatalf("CreateBindGroup: %v", err)
				}
				enc := dev.BeginEncoder()
				cp := enc.BeginComputePass()
				cp.SetPipeline(pipe)
				cp.SetBindGroup(0, group)
				if err := cp.Dispatch(1, 1, 1); err != nil {
					t.Fatalf("Dispatch: %v", err)
				}
				cp.End()
				ct.submit(t, enc)
				for layer := range uint32(2) {
					px := ct.readTexture(t, tex, gpu.TextureRegion{ArrayLayer: layer, Width: size, Height: size})
					if len(px) != size*size*4 {
						t.Fatalf("%s layer %d readback = %d bytes, want %d", ct.name, layer, len(px), size*size*4)
					}
					for i := range size * size {
						if got, want := [4]byte(px[i*4:]), [4]byte{byte(i % size), byte(i / size), byte(layer + 1), 255}; got != want {
							t.Fatalf("%s layer %d texel (%d,%d) = %v, want %v", ct.name, layer, i%size, i/size, got, want)
						}
					}
				}
			})
		}
	})
}

// TestStorageSubresourcesUnsupported checks that a device without StorageSubresources, such as an Android view whose OpenGL driver writes the wrong mip level, binds level 0 of layer 0 and refuses any other.
func TestStorageSubresourcesUnsupported(t *testing.T) {
	dev := gpu.NewSoftwareRendererFromConfig(4, 4, gpu.SoftwareRendererConfig{Features: &gpu.Features{Compute: true, StorageTextures: true}}).Device()
	layout, err := dev.CreateBindGroupLayout(nil, []gpu.BindGroupLayoutEntry{{Binding: 0, Visibility: gpu.StageCompute, Type: gpu.BindingStorageTexture}})
	if err != nil {
		t.Fatal(err)
	}
	tex, err := dev.CreateTexture(nil, gpu.TextureDesc{Dimension: gpu.Dim2DArray, Width: 4, Height: 4, Layers: 2, MipLevels: 2, Format: gpu.FormatRGBA8Unorm, Usage: gpu.TextureStorageBinding})
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range []gpu.BindGroupEntry{{Texture: tex}, {Texture: tex, MipLevel: 1}, {Texture: tex, ArrayLayer: 1}} {
		_, err := dev.CreateBindGroup(nil, layout, []gpu.BindGroupEntry{e})
		if base := e.MipLevel == 0 && e.ArrayLayer == 0; base && err != nil || !base && !errors.Is(err, gpu.ErrUnsupported) {
			t.Errorf("CreateBindGroup of level %d, layer %d = %v", e.MipLevel, e.ArrayLayer, err)
		}
	}
}
