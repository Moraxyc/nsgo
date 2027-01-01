//go:build linux && !android

package linux

import (
	"encoding/binary"
	"image/color"
	"math"
	"math/rand/v2"
	"slices"
	"testing"
	"time"

	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/gpu"
	"github.com/nsgo-dev/nsgo/internal/driver"
)

// testLinuxGLHost is headlessHost, on OpenGL ES alone with forceES.
type testLinuxGLHost struct{ forceES bool }

func (h testLinuxGLHost) NewGPUHeadless(cfg driver.GPUViewConfig, width, height int, software bool, emit func(*driver.GPUEvent)) (driver.GPUHeadless, error) {
	return newGPUHeadless(cfg, width, height, emit, headlessOptions{software: software, forceES: h.forceES})
}

// newAnyGPUHeadless makes a device on the machine's GPU, or on Mesa's software rasterizer where it has none.
func newAnyGPUHeadless(cfg driver.GPUViewConfig, width, height int, emit func(*driver.GPUEvent), forceES bool) (*headlessGPU, error) {
	h, err := newGPUHeadless(cfg, width, height, emit, headlessOptions{forceES: forceES})
	if err != nil {
		return newGPUHeadless(cfg, width, height, emit, headlessOptions{software: true, forceES: forceES})
	}
	return h, nil
}

func newTestGLRenderer(t *testing.T, width, height int, forceES bool) *gpu.HardwareRenderer {
	t.Helper()
	prev := driver.GPUHeadlessHost
	driver.GPUHeadlessHost = testLinuxGLHost{forceES}
	r, err := gpu.NewHardwareRendererFromConfig(width, height, gpu.HardwareRendererConfig{Adapter: gpu.AdapterHardwareFirst})
	driver.GPUHeadlessHost = prev
	if err != nil {
		t.Skipf("EGL context unavailable (forceES=%v): %v", forceES, err)
	}
	t.Cleanup(r.Close)
	return r
}

// newTestGLComputeRenderer is newTestGLRenderer on a context that runs compute passes.
func newTestGLComputeRenderer(t *testing.T, width, height int, forceES bool) *gpu.HardwareRenderer {
	t.Helper()
	r := newTestGLRenderer(t, width, height, forceES)
	if !r.Device().SupportsCompute() {
		t.Skipf("%s (%s) does not support compute", r.Device().Adapter().API, r.Device().Adapter().Description)
	}
	return r
}

func readGLBytes(t *testing.T, dev *gpu.Device, wait func(), buf *gpu.Buffer, offset, size uint64) []byte {
	t.Helper()
	var (
		raw  []byte
		err  error
		done bool
	)
	dev.ReadBuffer(buf, offset, size, func(data []byte, e error) { raw, err, done = data, e, true })
	wait()
	if !done {
		t.Fatal("ReadBuffer: no callback")
	}
	if err != nil {
		t.Fatalf("ReadBuffer: %v", err)
	}
	return raw
}

func readGLU32(t *testing.T, dev *gpu.Device, wait func(), buf *gpu.Buffer, count int) []uint32 {
	t.Helper()
	raw := readGLBytes(t, dev, wait, buf, 0, uint64(count*4))
	out := make([]uint32, count)
	for i := range out {
		out[i] = binary.LittleEndian.Uint32(raw[i*4:])
	}
	return out
}

func packGLUint32s(vals ...uint32) []byte {
	b := make([]byte, len(vals)*4)
	for i, v := range vals {
		binary.LittleEndian.PutUint32(b[i*4:], v)
	}
	return b
}

func packGLInt32s(vals ...int32) []byte {
	b := make([]byte, len(vals)*4)
	for i, v := range vals {
		binary.LittleEndian.PutUint32(b[i*4:], uint32(v))
	}
	return b
}

// TestLinuxOpenGLComputeParity runs the compute suite on real Linux OpenGL 4.3 and OpenGL ES 3.1 contexts (including Mesa llvmpipe) and checks results against the software GPU device.
func TestLinuxOpenGLComputeParity(t *testing.T) {
	for _, tc := range []struct {
		name    string
		forceES bool
		wantAPI gpu.GraphicsAPI
	}{
		{"opengl", false, gpu.APIOpenGL},
		{"opengles", true, gpu.APIOpenGLES},
	} {
		t.Run(tc.name, func(t *testing.T) {
			r := newTestGLComputeRenderer(t, 32, 32, tc.forceES)
			dev := r.Device()
			t.Logf("running compute on %s (%s / %s), limits=%+v", dev.Adapter().API, dev.Adapter().Vendor, dev.Adapter().Description, dev.Limits())
			if tc.forceES && dev.Adapter().API != gpu.APIOpenGLES {
				t.Fatalf("Adapter.API = %q, want %q", dev.Adapter().API, gpu.APIOpenGLES)
			}
			if !dev.Capabilities().Features.Compute || !dev.Capabilities().Features.StorageBuffers || !dev.Capabilities().Features.StorageTextures {
				t.Fatalf("unexpected features: %+v", dev.Capabilities().Features)
			}

			t.Run("workgroup_reduction_and_atomics", func(t *testing.T) {
				const reduceWGSL = `
@group(0) @binding(0) var<storage, read> input: array<u32>;
@group(0) @binding(1) var<storage, read_write> total: array<atomic<u32>>;

var<workgroup> partial: array<u32, 256>;

@compute @workgroup_size(256)
fn reduce(@builtin(global_invocation_id) gid: vec3<u32>, @builtin(local_invocation_index) lidx: u32) {
	var v = 0u;
	if (gid.x < arrayLength(&input)) {
		v = input[gid.x];
	}
	partial[lidx] = v;
	workgroupBarrier();
	for (var s = 128u; s > 0u; s = s >> 1u) {
		if (lidx < s) {
			partial[lidx] = partial[lidx] + partial[lidx + s];
		}
		workgroupBarrier();
	}
	if (lidx == 0u) {
		atomicAdd(&total[0], partial[0]);
	}
}
`
				const n = 1<<14 + 37
				vals := make([]uint32, n)
				var want uint32
				for i := range vals {
					vals[i] = uint32(i*7919) % 1000
					want += vals[i]
				}
				inBuf, err := dev.CreateBuffer(nil, gpu.BufferDesc{Usage: gpu.UsageStorage, Data: packGLUint32s(vals...)})
				if err != nil {
					t.Fatal(err)
				}
				totBuf, err := dev.CreateBuffer(nil, gpu.BufferDesc{Usage: gpu.UsageStorage | gpu.UsageCopySrc | gpu.UsageCopyDst, Size: 4})
				if err != nil {
					t.Fatal(err)
				}
				bgl, err := dev.CreateBindGroupLayout(nil, []gpu.BindGroupLayoutEntry{
					{Binding: 0, Visibility: gpu.StageCompute, Type: gpu.BindingTypeReadOnlyStorageBuffer},
					{Binding: 1, Visibility: gpu.StageCompute, Type: gpu.BindingTypeStorageBuffer},
				})
				if err != nil {
					t.Fatal(err)
				}
				bg, err := dev.CreateBindGroup(nil, bgl, []gpu.BindGroupEntry{{Binding: 0, Buffer: inBuf}, {Binding: 1, Buffer: totBuf}})
				if err != nil {
					t.Fatal(err)
				}
				pipe, err := dev.CreateComputePipeline(nil, gpu.ComputePipelineDesc{
					Compute: gpu.ShaderStage{Module: gpu.MustCompileWGSL(reduceWGSL), EntryPoint: "reduce"},
					Layouts: []*gpu.BindGroupLayout{bgl},
				})
				if err != nil {
					t.Fatal(err)
				}
				for range 2 {
					dev.WriteBuffer(totBuf, 0, make([]byte, 4))
					enc := dev.BeginEncoder()
					cp := enc.BeginComputePass()
					cp.SetPipeline(pipe)
					cp.SetBindGroup(0, bg)
					if err := cp.Dispatch(uint32((n+255)/256), 1, 1); err != nil {
						t.Fatal(err)
					}
					cp.End()
					dev.Submit(enc.Finish())
					r.WaitIdle()
					if err := r.LastError(); err != nil {
						t.Fatalf("device error: %v", err)
					}
					if got := readGLU32(t, dev, r.WaitIdle, totBuf, 1)[0]; got != want {
						t.Fatalf("sum = %d, want %d", got, want)
					}
				}
			})

			t.Run("workgroup_zeroing_and_all_atomics", func(t *testing.T) {
				const wgSrc = `
struct BoolPair {
	a: bool,
	b: bool,
}

@group(0) @binding(0) var<storage, read_write> out: array<u32>;
@group(0) @binding(1) var<storage, read_write> wgSums: array<u32>;
@group(0) @binding(2) var<storage, read_write> wgMins: array<i32>;

var<workgroup> pad: bool;
var<workgroup> flags: array<bool, 8>;
var<workgroup> pair: BoolPair;
var<workgroup> wgCount: atomic<u32>;
var<workgroup> wgMin: atomic<i32>;

@compute @workgroup_size(8)
fn check(@builtin(workgroup_id) wid: vec3<u32>, @builtin(local_invocation_index) lidx: u32) {
	var bad = 0u;
	if (pad || flags[lidx] || pair.a || pair.b) {
		bad = 1u;
	}
	if (lidx == 0u) {
		atomicStore(&wgMin, 1000i);
	}
	workgroupBarrier();
	if ((lidx & 1u) == 0u) {
		flags[lidx] = true;
	}
	if (lidx == 0u) {
		pad = true;
		pair.b = true;
	}
	_ = atomicAdd(&wgCount, lidx + 1u);
	let v = i32(wid.x * 10u) - i32(lidx);
	_ = atomicMin(&wgMin, v);
	workgroupBarrier();
	if (wid.x == 0u) {
		var res = bad * 100u;
		if (flags[lidx]) { res = res + 1u; }
		if (pad) { res = res + 2u; }
		if (pair.a) { res = res + 4u; }
		if (pair.b) { res = res + 8u; }
		out[lidx] = res;
	}
	if (lidx == 0u) {
		wgSums[wid.x] = atomicLoad(&wgCount);
		wgMins[wid.x] = atomicLoad(&wgMin);
	}
}
`
				outBuf, _ := dev.CreateBuffer(nil, gpu.BufferDesc{Usage: gpu.UsageStorage | gpu.UsageCopySrc, Data: packGLUint32s(make([]uint32, 8)...)})
				sumsBuf, _ := dev.CreateBuffer(nil, gpu.BufferDesc{Usage: gpu.UsageStorage | gpu.UsageCopySrc, Data: packGLUint32s(0, 0, 0)})
				minsBuf, _ := dev.CreateBuffer(nil, gpu.BufferDesc{Usage: gpu.UsageStorage | gpu.UsageCopySrc, Data: packGLInt32s(0, 0, 0)})
				bgl, _ := dev.CreateBindGroupLayout(nil, []gpu.BindGroupLayoutEntry{
					{Binding: 0, Visibility: gpu.StageCompute, Type: gpu.BindingTypeStorageBuffer},
					{Binding: 1, Visibility: gpu.StageCompute, Type: gpu.BindingTypeStorageBuffer},
					{Binding: 2, Visibility: gpu.StageCompute, Type: gpu.BindingTypeStorageBuffer},
				})
				bg, _ := dev.CreateBindGroup(nil, bgl, []gpu.BindGroupEntry{
					{Binding: 0, Buffer: outBuf},
					{Binding: 1, Buffer: sumsBuf},
					{Binding: 2, Buffer: minsBuf},
				})
				pipe, err := dev.CreateComputePipeline(nil, gpu.ComputePipelineDesc{
					Compute: gpu.ShaderStage{Module: gpu.MustCompileWGSL(wgSrc), EntryPoint: "check"},
					Layouts: []*gpu.BindGroupLayout{bgl},
				})
				if err != nil {
					t.Fatal(err)
				}
				wantOut := []uint32{11, 10, 11, 10, 11, 10, 11, 10}
				wantSums := []uint32{36, 36, 36}
				wantMins := []int32{-7, 3, 13}
				for pass := range 2 {
					enc := dev.BeginEncoder()
					cp := enc.BeginComputePass()
					cp.SetPipeline(pipe)
					cp.SetBindGroup(0, bg)
					if err := cp.Dispatch(3, 1, 1); err != nil {
						t.Fatal(err)
					}
					cp.End()
					dev.Submit(enc.Finish())
					r.WaitIdle()
					if err := r.LastError(); err != nil {
						t.Fatalf("pass %d error: %v", pass, err)
					}
					if got := readGLU32(t, dev, r.WaitIdle, outBuf, 8); !slices.Equal(got, wantOut) {
						t.Errorf("pass %d out = %v, want %v", pass, got, wantOut)
					}
					if got := readGLU32(t, dev, r.WaitIdle, sumsBuf, 3); !slices.Equal(got, wantSums) {
						t.Errorf("pass %d sums = %v, want %v", pass, got, wantSums)
					}
					rawMins := readGLU32(t, dev, r.WaitIdle, minsBuf, 3)
					gotMins := []int32{int32(rawMins[0]), int32(rawMins[1]), int32(rawMins[2])}
					if !slices.Equal(gotMins, wantMins) {
						t.Errorf("pass %d mins = %v, want %v", pass, gotMins, wantMins)
					}
				}
			})

			t.Run("storage_buffer_storage_texture_indirect_and_render_pass", func(t *testing.T) {
				const stepWGSL = `
struct StepParams {
	dt: f32,
	gain: f32,
}
struct Vertex {
	pos: vec4<f32>,
	color: vec4<f32>,
}
@group(0) @binding(0) var<uniform> params: StepParams;
@group(0) @binding(1) var<storage, read> vel: array<vec4<f32>>;
@group(0) @binding(2) var<storage, read_write> verts: array<Vertex>;

@compute @workgroup_size(4, 1, 1)
fn step_main(@builtin(global_invocation_id) gid: vec3<u32>) {
	let idx = gid.x;
	if (idx < arrayLength(&verts)) {
		let v = verts[idx];
		var next: Vertex;
		next.pos = v.pos + vel[idx] * params.dt;
		next.color = vec4<f32>(v.color.x, params.gain, v.color.z, 1.0);
		verts[idx] = next;
	}
}
`
				const texWGSL = `
@group(0) @binding(0) var outTex: texture_storage_2d<rgba8unorm, write>;

@compute @workgroup_size(2, 2, 1)
fn fill_tex(@builtin(global_invocation_id) gid: vec3<u32>) {
	let r = f32(gid.x) / 3.0;
	let g = f32(gid.y) / 3.0;
	textureStore(outTex, vec2<i32>(i32(gid.x), i32(gid.y)), vec4<f32>(r, g, 1.0, 1.0));
}
`
				const drawWGSL = `
struct VertexIn {
	@location(0) pos: vec4<f32>,
	@location(1) color: vec4<f32>,
}
struct VertexOut {
	@builtin(position) pos: vec4<f32>,
	@location(0) color: vec4<f32>,
}
@vertex fn vs_main(in: VertexIn) -> VertexOut {
	var out: VertexOut;
	out.pos = in.pos;
	out.color = in.color;
	return out;
}
@fragment fn fs_main(in: VertexOut) -> @location(0) vec4<f32> {
	return in.color;
}
`
				initVerts := packF32(
					-2, -1, 0.5, 1, 0, 0, 0, 1,
					0, -1, 0.5, 1, 0, 0, 0, 1,
					0, 1, 0.5, 1, 0, 0, 0, 1,
					-2, -1, 0.5, 1, 0, 0, 0, 1,
					0, 1, 0.5, 1, 0, 0, 0, 1,
					-2, 1, 0.5, 1, 0, 0, 0, 1,
				)
				vels := packF32(
					1, 0, 0, 0,
					1, 0, 0, 0,
					1, 0, 0, 0,
					1, 0, 0, 0,
					1, 0, 0, 0,
					1, 0, 0, 0,
				)
				paramsBuf, _ := dev.CreateBuffer(nil, gpu.BufferDesc{Usage: gpu.UsageUniform, Data: packF32(1.0, 1.0)})
				velBuf, _ := dev.CreateBuffer(nil, gpu.BufferDesc{Usage: gpu.UsageStorage, Data: vels})
				vertBuf, _ := dev.CreateBuffer(nil, gpu.BufferDesc{Usage: gpu.UsageStorage | gpu.UsageVertex | gpu.UsageCopySrc | gpu.UsageCopyDst, Data: initVerts})
				indBuf, _ := dev.CreateBuffer(nil, gpu.BufferDesc{Usage: gpu.UsageIndirect, Data: packGLUint32s(2, 1, 1)})
				cBGL, _ := dev.CreateBindGroupLayout(nil, []gpu.BindGroupLayoutEntry{
					{Binding: 0, Visibility: gpu.StageCompute, Type: gpu.BindingUniform},
					{Binding: 1, Visibility: gpu.StageCompute, Type: gpu.BindingTypeReadOnlyStorageBuffer},
					{Binding: 2, Visibility: gpu.StageCompute, Type: gpu.BindingTypeStorageBuffer},
				})
				cBG, _ := dev.CreateBindGroup(nil, cBGL, []gpu.BindGroupEntry{
					{Binding: 0, Buffer: paramsBuf},
					{Binding: 1, Buffer: velBuf},
					{Binding: 2, Buffer: vertBuf},
				})
				cPipe, err := dev.CreateComputePipeline(nil, gpu.ComputePipelineDesc{
					Compute: gpu.ShaderStage{Module: gpu.MustCompileWGSL(stepWGSL), EntryPoint: "step_main"},
					Layouts: []*gpu.BindGroupLayout{cBGL},
				})
				if err != nil {
					t.Fatal(err)
				}
				storageTex, err := dev.CreateTexture(nil, gpu.TextureDesc{
					Width: 4, Height: 4, Format: gpu.FormatRGBA8Unorm, Usage: gpu.TextureStorageBinding | gpu.TextureCopySrc,
				})
				if err != nil {
					t.Fatal(err)
				}
				tBGL, _ := dev.CreateBindGroupLayout(nil, []gpu.BindGroupLayoutEntry{
					{Binding: 0, Visibility: gpu.StageCompute, Type: gpu.BindingTypeStorageTexture},
				})
				tBG, _ := dev.CreateBindGroup(nil, tBGL, []gpu.BindGroupEntry{{Binding: 0, Texture: storageTex}})
				tPipe, err := dev.CreateComputePipeline(nil, gpu.ComputePipelineDesc{
					Compute: gpu.ShaderStage{Module: gpu.MustCompileWGSL(texWGSL), EntryPoint: "fill_tex"},
					Layouts: []*gpu.BindGroupLayout{tBGL},
				})
				if err != nil {
					t.Fatal(err)
				}
				rMod := gpu.MustCompileWGSL(drawWGSL)
				rPipe, err := dev.CreatePipeline(nil, gpu.PipelineDesc{
					Vertex:   gpu.ShaderStage{Module: rMod, EntryPoint: "vs_main"},
					Fragment: gpu.ShaderStage{Module: rMod, EntryPoint: "fs_main"},
					VertexBuffers: []gpu.VertexBufferLayout{{
						Stride: 8 * 4,
						Attributes: []gpu.VertexAttribute{
							{Location: 0, Offset: 0, Format: gpu.VertexFloat32x4},
							{Location: 1, Offset: 4 * 4, Format: gpu.VertexFloat32x4},
						},
					}},
					Targets: []gpu.ColorTargetState{{Format: gpu.FormatRGBA8Unorm}},
				})
				if err != nil {
					t.Fatal(err)
				}

				enc := dev.BeginEncoder()
				cp := enc.BeginComputePass()
				cp.SetPipeline(cPipe)
				cp.SetBindGroup(0, cBG)
				if err := cp.DispatchIndirect(indBuf, 0); err != nil {
					t.Fatal(err)
				}
				cp.SetPipeline(tPipe)
				cp.SetBindGroup(0, tBG)
				if err := cp.Dispatch(2, 2, 1); err != nil {
					t.Fatal(err)
				}
				cp.End()

				rp := enc.BeginRenderPass(gpu.RenderPassDesc{})
				rp.ClearColor(core.RGB(0x000000))
				rp.SetPipeline(rPipe)
				rp.SetVertexBuffer(0, vertBuf, 0)
				rp.Draw(6, 0)
				rp.End()

				dev.Submit(enc.Finish())
				r.WaitIdle()
				if err := r.LastError(); err != nil {
					t.Fatalf("device error: %v", err)
				}

				img, err := r.Image()
				if err != nil {
					t.Fatal(err)
				}
				if got := img.RGBAAt(16, 16); got != (color.RGBA{0, 255, 0, 255}) {
					t.Errorf("center pixel = %+v, want green", got)
				}
				if got := img.RGBAAt(28, 16); got != (color.RGBA{0, 255, 0, 255}) {
					t.Errorf("right pixel = %+v, want green", got)
				}

				var texBytes []byte
				var texErr error
				dev.ReadTexture(storageTex, gpu.TextureRegion{Width: 4, Height: 4}, func(rgba []byte, err error) {
					texBytes, texErr = rgba, err
				})
				r.WaitIdle()
				if texErr != nil || len(texBytes) != 64 {
					t.Fatalf("ReadTexture: len=%d err=%v", len(texBytes), texErr)
				}
				p33 := (3*4 + 3) * 4
				if texBytes[p33] != 255 || texBytes[p33+1] != 255 || texBytes[p33+2] != 255 || texBytes[p33+3] != 255 {
					t.Errorf("storageTex(3,3) = %v, want [255 255 255 255]", texBytes[p33:p33+4])
				}
				if texBytes[0] != 0 || texBytes[1] != 0 || texBytes[2] != 255 || texBytes[3] != 255 {
					t.Errorf("storageTex(0,0) = %v, want [0 0 255 255]", texBytes[:4])
				}
			})

			// Each mip level of each layer of a 2D-array texture is written through a storage binding of that one subresource (#6023).
			t.Run("storage_texture_mip_levels", func(t *testing.T) {
				const mipWGSL = `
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
				const w, h, layers = 8, 4, 2
				levels := gpu.MaxMipLevels(w, h)
				tex, err := dev.CreateTexture(nil, gpu.TextureDesc{Dimension: gpu.Dim2DArray, Width: w, Height: h, Layers: layers, MipLevels: levels, Format: gpu.FormatRGBA8Unorm, Usage: gpu.TextureStorageBinding | gpu.TextureCopySrc})
				if err != nil {
					t.Fatal(err)
				}
				defer tex.Close()
				layout, err := dev.CreateBindGroupLayout(nil, []gpu.BindGroupLayoutEntry{
					{Binding: 0, Visibility: gpu.StageCompute, Type: gpu.BindingStorageTexture},
					{Binding: 1, Visibility: gpu.StageCompute, Type: gpu.BindingUniform},
				})
				if err != nil {
					t.Fatal(err)
				}
				pipe, err := dev.CreateComputePipeline(nil, gpu.ComputePipelineDesc{
					Compute: gpu.ShaderStage{Module: gpu.MustCompileWGSL(mipWGSL), EntryPoint: "fill"},
					Layouts: []*gpu.BindGroupLayout{layout},
				})
				if err != nil {
					t.Fatal(err)
				}
				marker := func(layer, level uint32) uint32 { return layer*levels + level + 1 }
				enc := dev.BeginEncoder()
				cp := enc.BeginComputePass()
				cp.SetPipeline(pipe)
				for layer := range uint32(layers) {
					for level := range levels {
						buf, err := dev.CreateBuffer(nil, gpu.BufferDesc{Usage: gpu.UsageUniform, Data: packGLUint32s(marker(layer, level), 0, 0, 0)})
						if err != nil {
							t.Fatal(err)
						}
						group, err := dev.CreateBindGroup(nil, layout, []gpu.BindGroupEntry{{Binding: 0, Texture: tex, MipLevel: level, ArrayLayer: layer}, {Binding: 1, Buffer: buf}})
						if err != nil {
							t.Fatal(err)
						}
						cp.SetBindGroup(0, group)
						if err := cp.Dispatch(w/4, h/4, 1); err != nil {
							t.Fatal(err)
						}
					}
				}
				cp.End()
				dev.Submit(enc.Finish())
				r.WaitIdle()
				if err := r.LastError(); err != nil {
					t.Fatalf("device error: %v", err)
				}
				for layer := range uint32(layers) {
					for level := range levels {
						lw, lh := max(uint32(w)>>level, 1), max(uint32(h)>>level, 1)
						var px []byte
						var readErr error
						dev.ReadTexture(tex, gpu.TextureRegion{MipLevel: level, ArrayLayer: layer, Width: lw, Height: lh}, func(rgba []byte, err error) { px, readErr = rgba, err })
						r.WaitIdle()
						if readErr != nil || len(px) != int(lw*lh*4) {
							t.Fatalf("ReadTexture level %d layer %d: len=%d err=%v", level, layer, len(px), readErr)
						}
						for i := range lw * lh {
							x, y := i%lw, i/lw
							if got, want := [4]byte(px[i*4:]), [4]byte{byte(lw), byte(lh), byte(x*16 + y), byte(marker(layer, level))}; got != want {
								t.Fatalf("level %d layer %d texel (%d,%d) = %v, want %v (size, coordinates, marker)", level, layer, x, y, got, want)
							}
						}
					}
				}
			})

			t.Run("atomic_indirect_draw", func(t *testing.T) {
				const countWGSL = `
@group(0) @binding(0) var<storage, read_write> args: array<atomic<u32>>;
@group(0) @binding(1) var<storage, read_write> slots: array<u32>;

@compute @workgroup_size(8)
fn count(@builtin(global_invocation_id) gid: vec3<u32>) {
	if ((gid.x & 1u) == 0u) {
		let slot = atomicAdd(&args[1], 1u);
		slots[slot] = gid.x + 2u;
	}
}
`
				const drawWGSL = `
@group(0) @binding(0) var<storage, read> slots: array<u32>;

struct VSOut {
	@builtin(position) pos: vec4<f32>,
	@location(0) @interpolate(flat) id: u32,
}

@vertex fn vs_main(@builtin(vertex_index) vid: u32, @builtin(instance_index) iid: u32) -> VSOut {
	var p = vec2<f32>(-1.0, -1.0);
	if (vid == 1u) { p = vec2<f32>(3.0, -1.0); }
	if (vid == 2u) { p = vec2<f32>(-1.0, 3.0); }
	var out: VSOut;
	out.pos = vec4<f32>(p, 0.0, 1.0);
	out.id = slots[iid];
	return out;
}

@fragment fn fs_main(in: VSOut) -> @location(0) vec4<f32> {
	return vec4<f32>(f32(in.id) / 255.0, 1.0, 0.0, 1.0);
}
`
				argsBuf, _ := dev.CreateBuffer(nil, gpu.BufferDesc{Usage: gpu.UsageStorage | gpu.UsageIndirect | gpu.UsageCopySrc, Data: packGLUint32s(3, 0, 0, 0)})
				slotsBuf, _ := dev.CreateBuffer(nil, gpu.BufferDesc{Usage: gpu.UsageStorage | gpu.UsageCopySrc, Data: packGLUint32s(make([]uint32, 16)...)})
				cBGL, _ := dev.CreateBindGroupLayout(nil, []gpu.BindGroupLayoutEntry{
					{Binding: 0, Visibility: gpu.StageCompute, Type: gpu.BindingTypeStorageBuffer},
					{Binding: 1, Visibility: gpu.StageCompute, Type: gpu.BindingTypeStorageBuffer},
				})
				cBG, _ := dev.CreateBindGroup(nil, cBGL, []gpu.BindGroupEntry{{Binding: 0, Buffer: argsBuf}, {Binding: 1, Buffer: slotsBuf}})
				cPipe, err := dev.CreateComputePipeline(nil, gpu.ComputePipelineDesc{
					Compute: gpu.ShaderStage{Module: gpu.MustCompileWGSL(countWGSL), EntryPoint: "count"},
					Layouts: []*gpu.BindGroupLayout{cBGL},
				})
				if err != nil {
					t.Fatal(err)
				}
				rBGL, _ := dev.CreateBindGroupLayout(nil, []gpu.BindGroupLayoutEntry{
					{Binding: 0, Visibility: gpu.StageVertex, Type: gpu.BindingTypeReadOnlyStorageBuffer},
				})
				rBG, _ := dev.CreateBindGroup(nil, rBGL, []gpu.BindGroupEntry{{Binding: 0, Buffer: slotsBuf}})
				rMod := gpu.MustCompileWGSL(drawWGSL)
				rPipe, err := dev.CreatePipeline(nil, gpu.PipelineDesc{
					Vertex:   gpu.ShaderStage{Module: rMod, EntryPoint: "vs_main"},
					Fragment: gpu.ShaderStage{Module: rMod, EntryPoint: "fs_main"},
					Layouts:  []*gpu.BindGroupLayout{rBGL},
					Targets:  []gpu.ColorTargetState{{Format: gpu.FormatRGBA8Unorm}},
				})
				if err != nil {
					t.Fatal(err)
				}
				enc := dev.BeginEncoder()
				cp := enc.BeginComputePass()
				cp.SetPipeline(cPipe)
				cp.SetBindGroup(0, cBG)
				if err := cp.Dispatch(2, 1, 1); err != nil {
					t.Fatal(err)
				}
				cp.End()
				rp := enc.BeginRenderPass(gpu.RenderPassDesc{ColorAttachments: []gpu.ColorAttachment{{LoadOp: gpu.LoadClear, StoreOp: gpu.StoreStore}}})
				rp.SetPipeline(rPipe)
				rp.SetBindGroup(0, rBG)
				rp.DrawIndirect(argsBuf, 0)
				rp.End()
				dev.Submit(enc.Finish())
				r.WaitIdle()
				if err := r.LastError(); err != nil {
					t.Fatalf("device error: %v", err)
				}
				gotArgs := readGLU32(t, dev, r.WaitIdle, argsBuf, 4)
				if gotArgs[0] != 3 || gotArgs[1] != 8 || gotArgs[2] != 0 || gotArgs[3] != 0 {
					t.Fatalf("indirect args = %v, want [3 8 0 0]", gotArgs)
				}
				gotSlots := readGLU32(t, dev, r.WaitIdle, slotsBuf, 8)
				sorted := slices.Clone(gotSlots)
				slices.Sort(sorted)
				if want := []uint32{2, 4, 6, 8, 10, 12, 14, 16}; !slices.Equal(sorted, want) {
					t.Errorf("sorted slots = %v, want %v", sorted, want)
				}
				img, err := r.Image()
				if err != nil {
					t.Fatal(err)
				}
				wantR := byte(gotSlots[7])
				if got := img.RGBAAt(0, 0); got != (color.RGBA{wantR, 255, 0, 255}) {
					t.Errorf("rendered pixel = %+v, want {%d 255 0 255}", got, wantR)
				}
			})

			t.Run("ray_triangle_matches_software", func(t *testing.T) {
				const rayWGSL = `
struct Ray { origin: vec4<f32>, dir: vec4<f32>, }
struct Hit { t: f32, tri: i32, u: f32, v: f32, }
@group(0) @binding(0) var<storage, read> rays: array<Ray>;
@group(0) @binding(1) var<storage, read> verts: array<vec4<f32>>;
@group(0) @binding(2) var<storage, read_write> hits: array<Hit>;

@compute @workgroup_size(64)
fn intersect(@builtin(global_invocation_id) gid: vec3<u32>) {
	let i = gid.x;
	if (i >= arrayLength(&rays)) { return; }
	let ray = rays[i];
	var best = Hit(1e30, -1, 0.0, 0.0);
	let count = arrayLength(&verts) / 3u;
	for (var k = 0u; k < count; k = k + 1u) {
		let v0 = verts[k * 3u].xyz;
		let e1 = verts[k * 3u + 1u].xyz - v0;
		let e2 = verts[k * 3u + 2u].xyz - v0;
		let p = cross(ray.dir.xyz, e2);
		let det = dot(e1, p);
		if (abs(det) < 1e-8) { continue; }
		let inv = 1.0 / det;
		let s = ray.origin.xyz - v0;
		let u = dot(s, p) * inv;
		if (u < 0.0 || u > 1.0) { continue; }
		let q = cross(s, e1);
		let v = dot(ray.dir.xyz, q) * inv;
		if (v < 0.0 || u + v > 1.0) { continue; }
		let t = dot(e2, q) * inv;
		if (t > 1e-4 && t < best.t) {
			best = Hit(t, i32(k), u, v);
		}
	}
	hits[i] = best;
}
`
				const side, triangles = 32, 48
				rng := rand.New(rand.NewPCG(1, 2))
				var rays []float32
				for y := range side {
					for x := range side {
						ox := (float32(x)+0.5)/float32(side)*2 - 1
						oy := (float32(y)+0.5)/float32(side)*2 - 1
						rays = append(rays, ox, oy, 1, 1, 0.05*ox, 0.05*oy, -1, 0)
					}
				}
				var verts []float32
				for range triangles {
					cx, cy, cz := rng.Float32()*2-1, rng.Float32()*2-1, -rng.Float32()*4
					for range 3 {
						verts = append(verts, cx+rng.Float32()*0.4-0.2, cy+rng.Float32()*0.4-0.2, cz+rng.Float32()*0.2-0.1, 1)
					}
				}
				runOn := func(d *gpu.Device, wait func(), lastErr func() error) []byte {
					rb, _ := d.CreateBuffer(nil, gpu.BufferDesc{Usage: gpu.UsageStorage, Data: packF32(rays...)})
					vb, _ := d.CreateBuffer(nil, gpu.BufferDesc{Usage: gpu.UsageStorage, Data: packF32(verts...)})
					hb, _ := d.CreateBuffer(nil, gpu.BufferDesc{Usage: gpu.UsageStorage | gpu.UsageCopySrc, Size: uint64(side * side * 16)})
					bgl, _ := d.CreateBindGroupLayout(nil, []gpu.BindGroupLayoutEntry{
						{Binding: 0, Visibility: gpu.StageCompute, Type: gpu.BindingTypeReadOnlyStorageBuffer},
						{Binding: 1, Visibility: gpu.StageCompute, Type: gpu.BindingTypeReadOnlyStorageBuffer},
						{Binding: 2, Visibility: gpu.StageCompute, Type: gpu.BindingTypeStorageBuffer},
					})
					bg, _ := d.CreateBindGroup(nil, bgl, []gpu.BindGroupEntry{{Binding: 0, Buffer: rb}, {Binding: 1, Buffer: vb}, {Binding: 2, Buffer: hb}})
					pipe, err := d.CreateComputePipeline(nil, gpu.ComputePipelineDesc{
						Compute: gpu.ShaderStage{Module: gpu.MustCompileWGSL(rayWGSL), EntryPoint: "intersect"},
						Layouts: []*gpu.BindGroupLayout{bgl},
					})
					if err != nil {
						t.Fatal(err)
					}
					enc := d.BeginEncoder()
					cp := enc.BeginComputePass()
					cp.SetPipeline(pipe)
					cp.SetBindGroup(0, bg)
					if err := cp.Dispatch(uint32((side*side+63)/64), 1, 1); err != nil {
						t.Fatal(err)
					}
					cp.End()
					d.Submit(enc.Finish())
					wait()
					if err := lastErr(); err != nil {
						t.Fatalf("device error: %v", err)
					}
					return readGLBytes(t, d, wait, hb, 0, uint64(side*side*16))
				}

				sr := gpu.NewSoftwareRenderer(1, 1, gpu.FormatUndefined)
				defer sr.Close()
				wantRaw := runOn(sr.Device(), sr.WaitIdle, sr.LastError)
				gotRaw := runOn(dev, r.WaitIdle, r.LastError)
				near := func(a, b float32) bool { return math.Abs(float64(a-b)) <= 1e-4*max(1, math.Abs(float64(b))) }
				for i := range side * side {
					wb := wantRaw[i*16:]
					gb := gotRaw[i*16:]
					wt, wtri, wu, wv := math.Float32frombits(binary.LittleEndian.Uint32(wb)), int32(binary.LittleEndian.Uint32(wb[4:])), math.Float32frombits(binary.LittleEndian.Uint32(wb[8:])), math.Float32frombits(binary.LittleEndian.Uint32(wb[12:]))
					gt, gtri, gu, gv := math.Float32frombits(binary.LittleEndian.Uint32(gb)), int32(binary.LittleEndian.Uint32(gb[4:])), math.Float32frombits(binary.LittleEndian.Uint32(gb[8:])), math.Float32frombits(binary.LittleEndian.Uint32(gb[12:]))
					if gtri != wtri || (wtri >= 0 && (!near(gt, wt) || !near(gu, wu) || !near(gv, wv))) {
						t.Errorf("ray %d: GL hit=(%v,%d,%v,%v), software=(%v,%d,%v,%v)", i, gt, gtri, gu, gv, wt, wtri, wu, wv)
					}
				}
			})

			t.Run("readbuffer_unaligned_ranges_and_dynamic_offsets", func(t *testing.T) {
				const src = `
struct Dyn { add: u32, }
@group(0) @binding(0) var<uniform> u: Dyn;
@group(0) @binding(1) var<storage, read_write> data: array<u32>;

@compute @workgroup_size(4)
fn bump(@builtin(global_invocation_id) gid: vec3<u32>) {
	data[gid.x] = data[gid.x] + u.add;
}
`
				align := uint64(dev.Limits().MinUniformBufferAlignment)
				uData := make([]byte, align*2)
				binary.LittleEndian.PutUint32(uData[0:], 0x01010101)
				binary.LittleEndian.PutUint32(uData[align:], 0x02020202)
				uBuf, _ := dev.CreateBuffer(nil, gpu.BufferDesc{Usage: gpu.UsageUniform, Data: uData})
				initial := make([]byte, 16)
				for i := range initial {
					initial[i] = byte(i)
				}
				buf, _ := dev.CreateBuffer(nil, gpu.BufferDesc{Usage: gpu.UsageStorage | gpu.UsageCopySrc | gpu.UsageCopyDst, Size: 18, Data: initial})
				bgl, _ := dev.CreateBindGroupLayout(nil, []gpu.BindGroupLayoutEntry{
					{Binding: 0, Visibility: gpu.StageCompute, Type: gpu.BindingUniform, HasDynamicOffset: true},
					{Binding: 1, Visibility: gpu.StageCompute, Type: gpu.BindingTypeStorageBuffer},
				})
				bg, _ := dev.CreateBindGroup(nil, bgl, []gpu.BindGroupEntry{
					{Binding: 0, Buffer: uBuf, Size: 16},
					{Binding: 1, Buffer: buf, Size: 16},
				})
				pipe, err := dev.CreateComputePipeline(nil, gpu.ComputePipelineDesc{
					Compute: gpu.ShaderStage{Module: gpu.MustCompileWGSL(src), EntryPoint: "bump"},
					Layouts: []*gpu.BindGroupLayout{bgl},
				})
				if err != nil {
					t.Fatal(err)
				}
				dispatchWith := func(dynOff uint32) {
					enc := dev.BeginEncoder()
					cp := enc.BeginComputePass()
					cp.SetPipeline(pipe)
					cp.SetBindGroup(0, bg, dynOff)
					if err := cp.Dispatch(1, 1, 1); err != nil {
						t.Fatal(err)
					}
					cp.End()
					dev.Submit(enc.Finish())
				}
				// Dispatch with offset 0 (+1 per byte) then offset align (+2 per byte), then CPU write tail bytes 16..17.
				dispatchWith(0)
				dispatchWith(uint32(align))
				dev.WriteBuffer(buf, 16, []byte{0xAA, 0xBB})
				want := slices.Clone(initial)
				for i := range want {
					want[i] += 3
				}
				want = append(want, 0xAA, 0xBB)
				for _, rng := range []struct{ offset, size uint64 }{{0, 0}, {1, 6}, {3, 1}, {5, 13}, {17, 1}, {2, 0}} {
					n := rng.size
					if n == 0 {
						n = uint64(len(want)) - rng.offset
					}
					if got := readGLBytes(t, dev, r.WaitIdle, buf, rng.offset, rng.size); !slices.Equal(got, want[rng.offset:rng.offset+n]) {
						t.Errorf("ReadBuffer(%d, %d) = %v, want %v", rng.offset, rng.size, got, want[rng.offset:rng.offset+n])
					}
				}
			})

			t.Run("all_atomic_builtins_u32_and_i32", func(t *testing.T) {
				const src = `
struct Indirect {
	vertexCount: u32,
	instanceCount: atomic<u32>,
}

@group(0) @binding(0) var<storage, read_write> ua: array<atomic<u32>>;
@group(0) @binding(1) var<storage, read_write> ia: array<atomic<i32>>;
@group(0) @binding(2) var<storage, read_write> ind: Indirect;
@group(0) @binding(3) var<storage, read_write> ulog: array<u32>;
@group(0) @binding(4) var<storage, read_write> ilog: array<i32>;

@compute @workgroup_size(1)
fn run() {
	atomicStore(&ua[0], 10u);
	ulog[0] = atomicLoad(&ua[0]);
	ulog[1] = atomicAdd(&ua[0], 5u);
	ulog[2] = atomicSub(&ua[0], 20u);
	ulog[3] = atomicLoad(&ua[0]);
	atomicStore(&ua[1], 5u);
	ulog[4] = atomicMax(&ua[1], 0x80000001u);
	ulog[5] = atomicMin(&ua[1], 0x80000005u);
	ulog[6] = atomicLoad(&ua[1]);
	atomicStore(&ua[2], 0xF0u);
	ulog[7] = atomicAnd(&ua[2], 0x3Cu);
	ulog[8] = atomicOr(&ua[2], 0x05u);
	ulog[9] = atomicXor(&ua[2], 0xFFu);
	ulog[10] = atomicExchange(&ua[2], 77u);
	ulog[11] = atomicLoad(&ua[2]);
	let casFail = atomicCompareExchangeWeak(&ua[2], 12u, 99u);
	ulog[12] = casFail.old_value;
	if (casFail.exchanged) { ulog[13] = 1u; } else { ulog[13] = 0u; }
	let casOk = atomicCompareExchangeWeak(&ua[2], 77u, 99u);
	ulog[14] = casOk.old_value;
	if (casOk.exchanged) { ulog[15] = 1u; } else { ulog[15] = 0u; }
	ulog[16] = atomicLoad(&ua[2]);
	var idx = 3u;
	let p = &ua[idx];
	idx = 0u;
	atomicStore(p, 100u);
	_ = atomicAdd(p, 23u);
	atomicAdd(&ind.instanceCount, 4u);
	let _ = atomicAdd(&ind.instanceCount, 6u);
	ulog[17] = atomicLoad(&ua[3]);
	ulog[18] = atomicLoad(&ind.instanceCount);

	atomicStore(&ia[0], -10i);
	ilog[0] = atomicLoad(&ia[0]);
	ilog[1] = atomicAdd(&ia[0], 3i);
	ilog[2] = atomicSub(&ia[0], 5i);
	ilog[3] = atomicMax(&ia[0], -20i);
	ilog[4] = atomicMax(&ia[0], -2i);
	ilog[5] = atomicMin(&ia[0], 5i);
	ilog[6] = atomicMin(&ia[0], -30i);
	ilog[7] = atomicLoad(&ia[0]);
	atomicStore(&ia[1], 0x0Fi);
	ilog[8] = atomicAnd(&ia[1], 0x06i);
	ilog[9] = atomicOr(&ia[1], 0x10i);
	ilog[10] = atomicXor(&ia[1], 0x03i);
	ilog[11] = atomicExchange(&ia[1], -8i);
	let icasFail = atomicCompareExchangeWeak(&ia[1], 0i, 1i);
	ilog[12] = icasFail.old_value;
	if (icasFail.exchanged) { ilog[13] = 1i; } else { ilog[13] = 0i; }
	let icasOk = atomicCompareExchangeWeak(&ia[1], -8i, 42i);
	ilog[14] = icasOk.old_value;
	if (icasOk.exchanged) { ilog[15] = 1i; } else { ilog[15] = 0i; }
	ilog[16] = atomicLoad(&ia[1]);
}
`
				mkBuf := func(n int) *gpu.Buffer {
					b, err := dev.CreateBuffer(nil, gpu.BufferDesc{Usage: gpu.UsageStorage | gpu.UsageCopySrc, Data: packGLUint32s(make([]uint32, n)...)})
					if err != nil {
						t.Fatal(err)
					}
					return b
				}
				ua, ia, ind, ulog, ilog := mkBuf(4), mkBuf(4), mkBuf(2), mkBuf(19), mkBuf(17)
				bgl, _ := dev.CreateBindGroupLayout(nil, []gpu.BindGroupLayoutEntry{
					{Binding: 0, Visibility: gpu.StageCompute, Type: gpu.BindingTypeStorageBuffer},
					{Binding: 1, Visibility: gpu.StageCompute, Type: gpu.BindingTypeStorageBuffer},
					{Binding: 2, Visibility: gpu.StageCompute, Type: gpu.BindingTypeStorageBuffer},
					{Binding: 3, Visibility: gpu.StageCompute, Type: gpu.BindingTypeStorageBuffer},
					{Binding: 4, Visibility: gpu.StageCompute, Type: gpu.BindingTypeStorageBuffer},
				})
				bg, _ := dev.CreateBindGroup(nil, bgl, []gpu.BindGroupEntry{
					{Binding: 0, Buffer: ua}, {Binding: 1, Buffer: ia}, {Binding: 2, Buffer: ind},
					{Binding: 3, Buffer: ulog}, {Binding: 4, Buffer: ilog},
				})
				pipe, err := dev.CreateComputePipeline(nil, gpu.ComputePipelineDesc{
					Compute: gpu.ShaderStage{Module: gpu.MustCompileWGSL(src), EntryPoint: "run"},
					Layouts: []*gpu.BindGroupLayout{bgl},
				})
				if err != nil {
					t.Fatal(err)
				}
				enc := dev.BeginEncoder()
				cp := enc.BeginComputePass()
				cp.SetPipeline(pipe)
				cp.SetBindGroup(0, bg)
				if err := cp.Dispatch(1, 1, 1); err != nil {
					t.Fatal(err)
				}
				cp.End()
				dev.Submit(enc.Finish())
				r.WaitIdle()
				if err := r.LastError(); err != nil {
					t.Fatalf("device error: %v", err)
				}
				wantU := []uint32{
					10, 10, 15, 0xFFFFFFFB, 5, 0x80000001, 0x80000001,
					0xF0, 0x30, 0x35, 0xCA, 77, 77, 0, 77, 1, 99, 123, 10,
				}
				if gotU := readGLU32(t, dev, r.WaitIdle, ulog, 19); !slices.Equal(gotU, wantU) {
					t.Errorf("ulog = %v, want %v", gotU, wantU)
				}
				wantI := []int32{
					-10, -10, -7, -12, -12, -2, -2, -30,
					15, 6, 22, 21, -8, 0, -8, 1, 42,
				}
				rawI := readGLU32(t, dev, r.WaitIdle, ilog, 17)
				gotI := make([]int32, len(rawI))
				for i, v := range rawI {
					gotI[i] = int32(v)
				}
				if !slices.Equal(gotI, wantI) {
					t.Errorf("ilog = %v, want %v", gotI, wantI)
				}
			})

			t.Run("sampled_texture_in_compute", func(t *testing.T) {
				const src = `
@group(0) @binding(0) var srcTex: texture_2d<f32>;
@group(0) @binding(1) var samp: sampler;
@group(0) @binding(2) var<storage, read_write> out: array<vec4<f32>>;

@compute @workgroup_size(1)
fn sample_it() {
	out[0] = textureSampleLevel(srcTex, samp, vec2<f32>(0.5, 0.5), 0.0);
}
`
				tex, err := dev.CreateTexture(nil, gpu.TextureDesc{Width: 2, Height: 2, Format: gpu.FormatRGBA8Unorm, Usage: gpu.TextureSampled | gpu.TextureCopyDst})
				if err != nil {
					t.Fatal(err)
				}
				dev.WriteTexture(tex, gpu.TextureCopy{}, []byte{
					0x40, 0x80, 0xC0, 0xFF, 0x40, 0x80, 0xC0, 0xFF,
					0x40, 0x80, 0xC0, 0xFF, 0x40, 0x80, 0xC0, 0xFF,
				}, gpu.DataLayout{BytesPerRow: 8, RowsPerImage: 2})
				samp, _ := dev.CreateSampler(nil, gpu.SamplerDesc{MinFilter: gpu.FilterNearest, MagFilter: gpu.FilterNearest})
				outBuf, _ := dev.CreateBuffer(nil, gpu.BufferDesc{Usage: gpu.UsageStorage | gpu.UsageCopySrc, Size: 16})
				bgl, _ := dev.CreateBindGroupLayout(nil, []gpu.BindGroupLayoutEntry{
					{Binding: 0, Visibility: gpu.StageCompute, Type: gpu.BindingTexture},
					{Binding: 1, Visibility: gpu.StageCompute, Type: gpu.BindingSampler},
					{Binding: 2, Visibility: gpu.StageCompute, Type: gpu.BindingTypeStorageBuffer},
				})
				bg, _ := dev.CreateBindGroup(nil, bgl, []gpu.BindGroupEntry{
					{Binding: 0, Texture: tex}, {Binding: 1, Sampler: samp}, {Binding: 2, Buffer: outBuf},
				})
				pipe, err := dev.CreateComputePipeline(nil, gpu.ComputePipelineDesc{
					Compute: gpu.ShaderStage{Module: gpu.MustCompileWGSL(src), EntryPoint: "sample_it"},
					Layouts: []*gpu.BindGroupLayout{bgl},
				})
				if err != nil {
					t.Fatal(err)
				}
				enc := dev.BeginEncoder()
				cp := enc.BeginComputePass()
				cp.SetPipeline(pipe)
				cp.SetBindGroup(0, bg)
				if err := cp.Dispatch(1, 1, 1); err != nil {
					t.Fatal(err)
				}
				cp.End()
				dev.Submit(enc.Finish())
				r.WaitIdle()
				if err := r.LastError(); err != nil {
					t.Fatalf("device error: %v", err)
				}
				raw := readGLBytes(t, dev, r.WaitIdle, outBuf, 0, 16)
				want := [4]float32{float32(0x40) / 255, float32(0x80) / 255, float32(0xC0) / 255, 1}
				for i, w := range want {
					got := math.Float32frombits(binary.LittleEndian.Uint32(raw[i*4:]))
					if math.Abs(float64(got-w)) > 1e-2 {
						t.Errorf("channel %d = %v, want %v", i, got, w)
					}
				}
			})

			t.Run("render_pipeline_storage_buffer_with_pipeline_cache", func(t *testing.T) {
				const storageRenderWGSL = `
@group(0) @binding(0) var<storage, read> palette: array<vec4<f32>>;

@vertex
fn vs_main(@builtin(vertex_index) vid: u32) -> @builtin(position) vec4<f32> {
	var pos = array<vec2<f32>, 3>(
		vec2<f32>(-1.0, -1.0),
		vec2<f32>(3.0, -1.0),
		vec2<f32>(-1.0, 3.0),
	);
	return vec4<f32>(pos[vid], 0.0, 1.0);
}

@fragment
fn fs_main() -> @location(0) vec4<f32> {
	return palette[0];
}
`
				cacheDir := t.TempDir()
				mod := gpu.MustCompileWGSL(storageRenderWGSL)

				renderWithCache := func(t *testing.T, renderer *gpu.HardwareRenderer, cache *gpu.PipelineCache, wantHits, wantComps uint64, rgba [4]float32) color.RGBA {
					t.Helper()
					d := renderer.Device()
					d.SetPipelineCache(cache)
					t.Cleanup(func() { d.SetPipelineCache(nil) })

					buf, err := d.CreateBuffer(nil, gpu.BufferDesc{
						Usage: gpu.UsageStorage,
						Data:  packF32(rgba[0], rgba[1], rgba[2], rgba[3]),
					})
					if err != nil {
						t.Fatalf("CreateBuffer: %v", err)
					}
					bgl, err := d.CreateBindGroupLayout(nil, []gpu.BindGroupLayoutEntry{
						{Binding: 0, Visibility: gpu.StageFragment, Type: gpu.BindingTypeReadOnlyStorageBuffer},
					})
					if err != nil {
						t.Fatalf("CreateBindGroupLayout: %v", err)
					}
					bg, err := d.CreateBindGroup(nil, bgl, []gpu.BindGroupEntry{{Binding: 0, Buffer: buf}})
					if err != nil {
						t.Fatalf("CreateBindGroup: %v", err)
					}
					pipe, err := d.CreatePipeline(nil, gpu.PipelineDesc{
						Label:    "storage-render-cached",
						Vertex:   gpu.ShaderStage{Module: mod, EntryPoint: "vs_main"},
						Fragment: gpu.ShaderStage{Module: mod, EntryPoint: "fs_main"},
						Layouts:  []*gpu.BindGroupLayout{bgl},
						Targets:  []gpu.ColorTargetState{{Format: d.SurfaceFormat()}},
					})
					if err != nil {
						t.Fatalf("CreatePipeline with PipelineCache: %v", err)
					}
					if st := cache.CacheStats(); st.Hits != wantHits || st.Compilations != wantComps {
						t.Fatalf("cache stats = %+v, want Hits=%d Compilations=%d", st, wantHits, wantComps)
					}

					enc := d.BeginEncoder()
					rp := enc.BeginRenderPass(gpu.RenderPassDesc{})
					rp.ClearColor(core.RGB(0x000000))
					rp.SetPipeline(pipe)
					rp.SetBindGroup(0, bg)
					rp.Draw(3, 0)
					rp.End()
					d.Submit(enc.Finish())
					renderer.WaitIdle()
					if err := renderer.LastError(); err != nil {
						t.Fatalf("device error: %v", err)
					}
					img, err := renderer.Image()
					if err != nil {
						t.Fatalf("Image: %v", err)
					}
					return img.RGBAAt(16, 16)
				}

				// Launch 1: cold compile populates GLSL 4.30 / GLES 3.10 artifacts and storage slots on disk.
				cache1, err := gpu.NewPipelineCache(cacheDir)
				if err != nil {
					t.Fatalf("NewPipelineCache 1: %v", err)
				}
				got1 := renderWithCache(t, r, cache1, 0, 1, [4]float32{0.2, 0.8, 0.4, 1.0})
				if got1.R < 45 || got1.R > 57 || got1.G < 198 || got1.G > 210 || got1.B < 96 || got1.B > 108 || got1.A != 255 {
					t.Fatalf("cold cached storage render pixel = %+v, want ~(51, 204, 102, 255)", got1)
				}

				// Launch 2: warm disk-reloaded cache hits cached GLSL 4.30 / GLES 3.10 artifacts and binds SSBO properly.
				cache2, err := gpu.NewPipelineCache(cacheDir)
				if err != nil {
					t.Fatalf("NewPipelineCache 2: %v", err)
				}
				r2 := newTestGLRenderer(t, 32, 32, tc.forceES)
				got2 := renderWithCache(t, r2, cache2, 1, 0, [4]float32{0.8, 0.2, 0.6, 1.0})
				if got2.R < 198 || got2.R > 210 || got2.G < 45 || got2.G > 57 || got2.B < 147 || got2.B > 159 || got2.A != 255 {
					t.Fatalf("warm cached storage render pixel = %+v, want ~(204, 51, 153, 255)", got2)
				}
			})
		})
	}
}

// TestLinuxGPUViewCompute opens a real GTK 4 window with a GtkGLArea-backed gpu.View, verifies compute capability reporting on OpenGL 4.3+ / ES 3.1+, dispatches a compute pass writing a storage buffer, reads it back via Device.ReadBuffer, and renders the compute-generated triangle onto the view.
func TestLinuxGPUViewCompute(t *testing.T) {
	if testing.Short() {
		t.Skip("opens a window")
	}
	const compWGSL = `
@group(0) @binding(0) var<storage, read_write> verts: array<vec4<f32>>;

@compute @workgroup_size(3)
fn fill(@builtin(global_invocation_id) gid: vec3<u32>) {
	if (gid.x == 0u) { verts[0] = vec4<f32>(-1.0, -1.0, 0.0, 1.0); }
	if (gid.x == 1u) { verts[1] = vec4<f32>( 3.0, -1.0, 0.0, 1.0); }
	if (gid.x == 2u) { verts[2] = vec4<f32>(-1.0,  3.0, 0.0, 1.0); }
}
`
	const drawWGSL = `
@vertex fn vs_main(@location(0) pos: vec4<f32>) -> @builtin(position) vec4<f32> {
	return pos;
}
@fragment fn fs_main() -> @location(0) vec4<f32> {
	return vec4<f32>(0.0, 1.0, 0.0, 1.0);
}
`
	cMod := gpu.MustCompileWGSL(compWGSL)
	rMod := gpu.MustCompileWGSL(drawWGSL)

	var (
		gpuSupported = make(chan bool, 1)
		compReady    = make(chan bool, 1)
		readback     = make(chan bool, 1)
	)
	title := "nsgo-native-gpu-compute"
	app := func(cx *core.Scope) core.Node {
		cx.SetTitle(title)
		supported := cx.Env().SupportsGPU()
		select {
		case gpuSupported <- supported:
		default:
		}
		if !supported {
			return core.View{Style: core.Style{Width: driver.Pt(120), Height: driver.Pt(120)}}
		}
		var (
			vb       *gpu.Buffer
			cBG      *gpu.BindGroup
			cPipe    *gpu.ComputePipeline
			rPipe    *gpu.Pipeline
			readSent bool
		)
		return core.View{
			Style: core.Style{Width: driver.Pt(120), Height: driver.Pt(120), Background: driver.RGB(0x000000)},
			Children: []core.Node{
				gpu.View(cx, gpu.ViewProps{
					Style: core.Style{Width: driver.Pt(120), Height: driver.Pt(120)},
					OnError: func(err gpu.Error) {
						t.Errorf("gpu.View OnError: %v", err)
					},
					OnReady: func(dev *gpu.Device) {
						ok := dev.SupportsCompute()
						select {
						case compReady <- ok:
						default:
						}
						if !ok {
							return
						}
						var err error
						vb, err = dev.CreateBuffer(cx, gpu.BufferDesc{
							Usage: gpu.UsageStorage | gpu.UsageVertex | gpu.UsageCopySrc,
							Size:  3 * 16,
						})
						if err != nil {
							t.Errorf("CreateBuffer: %v", err)
							return
						}
						bgl, err := dev.CreateBindGroupLayout(cx, []gpu.BindGroupLayoutEntry{
							{Binding: 0, Visibility: gpu.StageCompute, Type: gpu.BindingTypeStorageBuffer},
						})
						if err != nil {
							t.Errorf("CreateBindGroupLayout: %v", err)
							return
						}
						cBG, err = dev.CreateBindGroup(cx, bgl, []gpu.BindGroupEntry{{Binding: 0, Buffer: vb}})
						if err != nil {
							t.Errorf("CreateBindGroup: %v", err)
							return
						}
						cPipe, err = dev.CreateComputePipeline(cx, gpu.ComputePipelineDesc{
							Compute: gpu.ShaderStage{Module: cMod, EntryPoint: "fill"},
							Layouts: []*gpu.BindGroupLayout{bgl},
						})
						if err != nil {
							t.Errorf("CreateComputePipeline: %v", err)
							return
						}
						rPipe, err = dev.CreatePipeline(cx, gpu.PipelineDesc{
							Vertex:   gpu.ShaderStage{Module: rMod, EntryPoint: "vs_main"},
							Fragment: gpu.ShaderStage{Module: rMod, EntryPoint: "fs_main"},
							VertexBuffers: []gpu.VertexBufferLayout{{
								Stride:     16,
								Attributes: []gpu.VertexAttribute{{Location: 0, Offset: 0, Format: gpu.VertexFloat32x4}},
							}},
							Targets: []gpu.ColorTargetState{{Format: dev.SurfaceFormat()}},
						})
						if err != nil {
							t.Errorf("CreatePipeline: %v", err)
						}
					},
					OnFrame: func(frame *gpu.Frame) {
						if cPipe == nil || rPipe == nil {
							return
						}
						cp := frame.BeginComputePass()
						cp.SetPipeline(cPipe)
						cp.SetBindGroup(0, cBG)
						if err := cp.Dispatch(1, 1, 1); err != nil {
							t.Errorf("Dispatch: %v", err)
						}
						cp.End()

						rp := frame.BeginRenderPass(gpu.RenderPassDesc{})
						rp.ClearColor(core.RGB(0x000000))
						rp.SetPipeline(rPipe)
						rp.SetVertexBuffer(0, vb, 0)
						rp.Draw(3, 0)
						rp.End()
						frame.Submit()

						if !readSent {
							readSent = true
							frame.Device().ReadBuffer(vb, 0, 48, func(data []byte, err error) {
								if err != nil || len(data) != 48 {
									readback <- false
									return
								}
								v1x := math.Float32frombits(binary.LittleEndian.Uint32(data[16:20]))
								if math.Abs(float64(v1x-3.0)) > 1e-5 {
									readback <- false
									return
								}
								readback <- true
							})
						}
					},
				}),
			},
		}
	}

	w := startTestWindow(t, app, Options{Title: title, Width: 120, Height: 120})
	waitForTitle(t, w, title)
	if !<-gpuSupported {
		t.Skip("OpenGL 3.3 / ES 3.0 unavailable in this Linux environment")
	}
	if !<-compReady {
		t.Skip("GtkGLArea context lacks OpenGL 4.3 / ES 3.1 compute")
	}

	select {
	case ok := <-readback:
		if !ok {
			t.Fatal("GtkGLArea ReadBuffer did not return the computed vertex")
		}
	case <-time.After(10 * time.Second):
		t.Fatal("no first compute frame readback")
	}

	waitPixels(t, w, "green compute-generated fullscreen triangle in GtkGLArea", func(p pixels) bool {
		c := p.at(60, 60)
		return c[1] > 0xe0 && c[0] < 0x20 && c[2] < 0x20
	})
}
