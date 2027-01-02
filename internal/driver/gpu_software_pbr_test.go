package driver

import (
	"bytes"
	"encoding/binary"
	"fmt"
	"math"
	"strings"
	"testing"

	"github.com/nsgo-dev/nsgo/internal/shader/wgsl"
	"github.com/nsgo-dev/nsgo/internal/shaderir"
)

// softPBRWGSL lights a skinned mesh as a game's material pass does: joint matrices and lights from storage buffers, textures with mipmaps, a normal map in a frame from derivatives, GGX lobes and a filtered shadow map.
const softPBRWGSL = `
struct Camera { viewProj: mat4x4<f32>, lightViewProj: mat4x4<f32>, eye: vec4<f32>, sun: vec4<f32>, counts: vec4<u32> }
struct Material { base: vec4<f32>, emissive: vec4<f32>, metallic: f32, roughness: f32, normalScale: f32, cutoff: f32 }
struct Light { pos: vec4<f32>, color: vec4<f32> }
@group(0) @binding(0) var<uniform> camera: Camera;
@group(0) @binding(1) var<storage, read> joints: array<mat4x4<f32>>;
@group(0) @binding(2) var<storage, read> lights: array<Light>;
@group(0) @binding(3) var<uniform> material: Material;
@group(0) @binding(4) var baseTex: texture_2d<f32>;
@group(0) @binding(5) var normalTex: texture_2d<f32>;
@group(0) @binding(6) var samp: sampler;
@group(0) @binding(7) var shadowTex: texture_depth_2d;
@group(0) @binding(8) var shadowSamp: sampler_comparison;

struct VertexIn {
	@location(0) pos: vec3<f32>,
	@location(1) normal: vec3<f32>,
	@location(2) uv: vec2<f32>,
	@location(3) joint: vec4<u32>,
	@location(4) weight: vec4<f32>,
}
struct VertexOut {
	@builtin(position) pos: vec4<f32>,
	@location(0) world: vec3<f32>,
	@location(1) normal: vec3<f32>,
	@location(2) uv: vec2<f32>,
	@location(3) shadow: vec4<f32>,
}

fn skin(in: VertexIn, v: vec4<f32>) -> vec4<f32> {
	return joints[in.joint.x] * v * in.weight.x + joints[in.joint.y] * v * in.weight.y + joints[in.joint.z] * v * in.weight.z + joints[in.joint.w] * v * in.weight.w;
}

@vertex
fn vs_main(in: VertexIn) -> VertexOut {
	var out: VertexOut;
	let world = skin(in, vec4<f32>(in.pos, 1.0));
	out.pos = camera.viewProj * world;
	out.world = world.xyz;
	out.normal = skin(in, vec4<f32>(in.normal, 0.0)).xyz;
	out.uv = in.uv;
	out.shadow = camera.lightViewProj * world;
	return out;
}

@vertex
fn vs_shadow(in: VertexIn) -> @builtin(position) vec4<f32> {
	return camera.lightViewProj * skin(in, vec4<f32>(in.pos, 1.0));
}

struct Surface { albedo: vec3<f32>, normal: vec3<f32>, view: vec3<f32>, f0: vec3<f32>, metallic: f32, alpha: f32, ndotv: f32 }

fn distribution(ndoth: f32, a: f32) -> f32 {
	let a2 = a * a;
	let d = ndoth * ndoth * (a2 - 1.0) + 1.0;
	return a2 / (3.14159265 * d * d);
}
fn visibility(ndotv: f32, ndotl: f32, a: f32) -> f32 {
	let a2 = a * a;
	let v = ndotl * sqrt(ndotv * ndotv * (1.0 - a2) + a2);
	let l = ndotv * sqrt(ndotl * ndotl * (1.0 - a2) + a2);
	return 0.5 / max(v + l, 1e-5);
}
fn fresnel(f0: vec3<f32>, vdoth: f32) -> vec3<f32> {
	return f0 + (vec3<f32>(1.0) - f0) * pow(clamp(1.0 - vdoth, 0.0, 1.0), 5.0);
}
fn shade(s: Surface, toLight: vec3<f32>, radiance: vec3<f32>) -> vec3<f32> {
	let ndotl = dot(s.normal, toLight);
	if (ndotl <= 0.0) { return vec3<f32>(0.0); }
	let h = normalize(toLight + s.view);
	let f = fresnel(s.f0, max(dot(s.view, h), 0.0));
	let spec = f * distribution(max(dot(s.normal, h), 0.0), s.alpha) * visibility(s.ndotv, ndotl, s.alpha);
	let diff = s.albedo * (1.0 - s.metallic) * (vec3<f32>(1.0) - f) / 3.14159265;
	return (diff + spec) * radiance * ndotl;
}
fn shadowAt(p: vec4<f32>, bias: f32) -> f32 {
	let ndc = p.xyz / p.w;
	let uv = vec2<f32>(ndc.x * 0.5 + 0.5, 0.5 - ndc.y * 0.5);
	if (uv.x < 0.0 || uv.x > 1.0 || uv.y < 0.0 || uv.y > 1.0 || ndc.z > 1.0) { return 1.0; }
	let texel = 1.0 / vec2<f32>(textureDimensions(shadowTex));
	var sum = 0.0;
	for (var y = -1; y <= 1; y = y + 1) {
		for (var x = -1; x <= 1; x = x + 1) {
			sum = sum + textureSampleCompareLevel(shadowTex, shadowSamp, uv + vec2<f32>(f32(x), f32(y)) * texel, ndc.z - bias);
		}
	}
	return sum / 9.0;
}
fn mapped(n: vec3<f32>, world: vec3<f32>, uv: vec2<f32>, t: vec3<f32>) -> vec3<f32> {
	let dp1 = dpdx(world);
	let dp2 = dpdy(world);
	let duv1 = dpdx(uv);
	let duv2 = dpdy(uv);
	let p2 = cross(dp2, n);
	let p1 = cross(n, dp1);
	let tangent = p2 * duv1.x + p1 * duv2.x;
	let bitangent = p2 * duv1.y + p1 * duv2.y;
	let inv = inverseSqrt(max(max(dot(tangent, tangent), dot(bitangent, bitangent)), 1e-12));
	return normalize(mat3x3<f32>(tangent * inv, bitangent * inv, n) * t);
}
fn encode(c: vec3<f32>) -> vec3<f32> {
	let x = max(c, vec3<f32>(0.0));
	let mappedColor = clamp((x * (2.51 * x + 0.03)) / (x * (2.43 * x + 0.59) + 0.14), vec3<f32>(0.0), vec3<f32>(1.0));
	return pow(mappedColor, vec3<f32>(1.0 / 2.2));
}

@fragment
fn fs_main(in: VertexOut, @builtin(front_facing) front: bool) -> @location(0) vec4<f32> {
	let base = textureSample(baseTex, samp, in.uv) * material.base;
	let map = textureSample(normalTex, samp, in.uv);
	var n = normalize(in.normal);
	if (!front) { n = -n; }
	n = mapped(n, in.world, in.uv, vec3<f32>((map.xy * 2.0 - 1.0) * material.normalScale, map.z * 2.0 - 1.0));
	if (base.a < material.cutoff) { discard; }
	var s: Surface;
	s.albedo = base.rgb;
	s.normal = n;
	s.view = normalize(camera.eye.xyz - in.world);
	s.metallic = clamp(material.metallic * map.a, 0.0, 1.0);
	s.f0 = mix(vec3<f32>(0.04), base.rgb, s.metallic);
	let rough = clamp(material.roughness, 0.045, 1.0);
	s.alpha = rough * rough;
	s.ndotv = max(dot(n, s.view), 1e-4);
	let sun = normalize(camera.sun.xyz);
	let bias = max(0.002 * (1.0 - dot(n, sun)), 0.0005);
	var color = shade(s, sun, vec3<f32>(camera.sun.w)) * shadowAt(in.shadow, bias);
	for (var i = 0u; i < camera.counts.x; i = i + 1u) {
		let light = lights[i];
		let d = light.pos.xyz - in.world;
		let dist2 = dot(d, d);
		let range = light.pos.w;
		if (dist2 > range * range) { continue; }
		let falloff = clamp(1.0 - dist2 * dist2 / (range * range * range * range), 0.0, 1.0);
		color = color + shade(s, d * inverseSqrt(max(dist2, 1e-6)), light.color.rgb * light.color.w * falloff * falloff / max(dist2, 1e-4));
	}
	let sky = mix(vec3<f32>(0.10, 0.09, 0.08), vec3<f32>(0.22, 0.26, 0.34), n.y * 0.5 + 0.5);
	color = color + sky * (s.albedo * (1.0 - s.metallic) + s.f0 * (1.0 - rough)) + material.emissive.rgb;
	return vec4<f32>(encode(color), base.a);
}
`

const softPBRJoints = 4

// softPBRScene returns a device with the scene of softPBRWGSL and the frame that draws it: a bent, skinned column of 2 x 48 x 64 triangles over a floor, in a shadow pass and a 4x multisampled lit one.
func softPBRScene(tb testing.TB, w, h int) (*GPUSoftwareDevice, GPUFrame) {
	tb.Helper()
	prog, err := wgsl.CompilePipeline(softPBRWGSL)
	if err != nil {
		tb.Fatal(err)
	}
	entry := func(vertex, fragment string) *shaderir.Program {
		ir, err := prog.SelectEntries(vertex, fragment, "")
		if err != nil {
			tb.Fatal(err)
		}
		return ir
	}
	var verts bytes.Buffer
	var index []byte
	vertex := func(pos, normal [3]float32, u, v float32, joint [4]uint32, weight [4]float32) {
		verts.Write(packF32s(pos[0], pos[1], pos[2], normal[0], normal[1], normal[2], u, v))
		_ = binary.Write(&verts, binary.LittleEndian, joint)
		verts.Write(packF32s(weight[:]...))
	}
	const around, along = 48, 64
	for y := range along + 1 {
		t := float32(y) / along
		at := t * (softPBRJoints - 1)
		j := min(int(at), softPBRJoints-2)
		f := at - float32(j)
		for x := range around + 1 {
			sin, cos := math.Sincos(2 * math.Pi * float64(x) / around)
			r := 0.55 + 0.12*float32(math.Sin(float64(t)*9))
			vertex([3]float32{r * float32(cos), 2*t - 1, r * float32(sin)}, [3]float32{float32(cos), 0, float32(sin)}, float32(x)/around*4, t*4,
				[4]uint32{uint32(j), uint32(j + 1), 0, 0}, [4]float32{1 - f, f, 0, 0})
			if y < along && x < around {
				a := uint32(y*(around+1) + x)
				for _, k := range []uint32{a, a + around + 1, a + 1, a + 1, a + around + 1, a + around + 2} {
					index = binary.LittleEndian.AppendUint32(index, k)
				}
			}
		}
	}
	floor := uint32((along + 1) * (around + 1))
	for _, p := range [][2]float32{{-2, -2}, {2, -2}, {2, 2}, {-2, 2}} {
		vertex([3]float32{p[0], -1.05, p[1]}, [3]float32{0, 1, 0}, p[0], p[1], [4]uint32{}, [4]float32{1, 0, 0, 0})
	}
	for _, k := range []uint32{0, 2, 1, 0, 3, 2} {
		index = binary.LittleEndian.AppendUint32(index, floor+k)
	}

	mul := func(a, b [16]float32) (m [16]float32) {
		for c := range 4 {
			for r := range 4 {
				for k := range 4 {
					m[4*c+r] += float32(a[4*k+r] * b[4*c+k])
				}
			}
		}
		return m
	}
	// look turns the scene by yaw and pitch and moves it away by dist.
	look := func(yaw, pitch, dist float64) [16]float32 {
		sy, cy := math.Sincos(yaw)
		sp, cp := math.Sincos(pitch)
		return mul([16]float32{1, 0, 0, 0, 0, float32(cp), float32(sp), 0, 0, float32(-sp), float32(cp), 0, 0, 0, float32(-dist), 1},
			[16]float32{float32(cy), 0, float32(-sy), 0, 0, 1, 0, 0, float32(sy), 0, float32(cy), 0, 0, 0, 0, 1})
	}
	focal, aspect := float32(1.9), float32(w)/float32(h)
	camera := mul([16]float32{focal / aspect, 0, 0, 0, 0, focal, 0, 0, 0, 0, -1.01, -1, 0, 0, -0.505, 0}, look(0.5, 0.35, 3.6))
	light := mul([16]float32{0.45, 0, 0, 0, 0, 0.45, 0, 0, 0, 0, -0.125, 0, 0, 0, 0, 1}, look(-0.7, 0.9, 4))
	var uniforms bytes.Buffer
	uniforms.Write(packF32s(camera[:]...))
	uniforms.Write(packF32s(light[:]...))
	uniforms.Write(packF32s(-1.6, 1.3, 3, 1, 0.6, 1, 0.7, 2.6))
	_ = binary.Write(&uniforms, binary.LittleEndian, [4]uint32{4})
	var joints []float32
	for j := range softPBRJoints {
		s, c := math.Sincos(0.12 * float64(j))
		joints = append(joints, float32(c), float32(s), 0, 0, float32(-s), float32(c), 0, 0, 0, 0, 1, 0, -0.1*float32(j), 0, 0, 1)
	}
	lights := packF32s(
		1.5, 1, 1.5, 4, 1, 0.5, 0.3, 2,
		-1.5, 0.5, 1.5, 4, 0.3, 0.5, 1, 2,
		0, 1.8, -1, 3, 0.8, 1, 0.8, 1.5,
		3, 3, 3, 1, 1, 1, 1, 1)
	material := packF32s(0.9, 0.8, 0.7, 1, 0.02, 0.01, 0, 0, 0.4, 0.45, 0.8, 0.1)

	const size = 64
	var base, normal []byte
	for y := range size {
		for x := range size {
			c := byte(120 + 100*((x/8+y/8)%2))
			base = append(base, c, 200, 255-c/2, 255)
			normal = append(normal, byte(128+50*math.Sin(float64(x)/3)), byte(128+50*math.Cos(float64(y)/4)), 235, byte(x*4))
		}
	}
	const shadowSize = 256
	tex := func(id GPUID, data []byte) []GPUResourceOp {
		desc := GPUTextureDesc{Width: size, Height: size, Format: GPUFormatRGBA8Unorm, MipLevels: 7, Usage: GPUTextureSampled | GPUTextureCopyDst | GPUTextureRenderAttachment}
		return []GPUResourceOp{
			{Kind: GPUOpCreateTexture, ID: id, Texture: &desc},
			{Kind: GPUOpWriteTexture, ID: id, TextureDst: GPUTextureCopy{Texture: id}, Data: data},
			{Kind: GPUOpGenerateMipmaps, ID: id},
		}
	}
	buffer := func(id GPUID, usage GPUBufferUsage, data []byte) GPUResourceOp {
		return GPUResourceOp{Kind: GPUOpCreateBuffer, ID: id, Buffer: &GPUBufferDesc{Size: uint64(len(data)), Usage: usage, Data: data}}
	}
	layout := []GPUVertexBufferLayout{{Stride: 64, Attributes: []GPUVertexAttribute{
		{Location: 0, Format: GPUVertexFloat32x3}, {Location: 1, Format: GPUVertexFloat32x3, Offset: 12}, {Location: 2, Format: GPUVertexFloat32x2, Offset: 24},
		{Location: 3, Format: GPUVertexUint32x4, Offset: 32}, {Location: 4, Format: GPUVertexFloat32x4, Offset: 48},
	}}}
	depth := func(bias int32, slope float32) *GPUDepthStencilState {
		return &GPUDepthStencilState{Format: GPUFormatDepth32Float, DepthWrite: true, DepthCompare: GPUCompareLess, DepthBias: bias, DepthBiasSlopeScale: slope}
	}
	ops := []GPUResourceOp{
		buffer(1, GPUBufferVertex, verts.Bytes()), buffer(2, GPUBufferIndex, index),
		buffer(3, GPUBufferUniform, uniforms.Bytes()), buffer(4, GPUBufferStorage, packF32s(joints...)),
		buffer(5, GPUBufferStorage, lights), buffer(6, GPUBufferUniform, material),
		{Kind: GPUOpCreateTexture, ID: 9, Texture: &GPUTextureDesc{Width: shadowSize, Height: shadowSize, Format: GPUFormatDepth32Float, Usage: GPUTextureSampled | GPUTextureRenderAttachment}},
		{Kind: GPUOpCreateSampler, ID: 10, Sampler: &GPUSamplerDesc{MinFilter: GPUFilterLinear, MagFilter: GPUFilterLinear, MipmapFilter: GPUFilterLinear, AddressU: GPUAddressRepeat, AddressV: GPUAddressRepeat}},
		{Kind: GPUOpCreateSampler, ID: 11, Sampler: &GPUSamplerDesc{MinFilter: GPUFilterLinear, MagFilter: GPUFilterLinear, Compare: GPUCompareLessEqual}},
		{Kind: GPUOpCreateBindGroup, ID: 12, BindGroup: &GPUBindGroupDesc{Entries: []GPUBindGroupEntry{
			{Binding: 0, Buffer: 3}, {Binding: 1, Buffer: 4}, {Binding: 2, Buffer: 5}, {Binding: 3, Buffer: 6},
			{Binding: 4, Texture: 7}, {Binding: 5, Texture: 8}, {Binding: 6, Sampler: 10}, {Binding: 7, Texture: 9}, {Binding: 8, Sampler: 11},
		}}},
		{Kind: GPUOpCreatePipeline, ID: 13, Pipeline: &GPUPipelineDesc{Vertex: GPUShaderStage{IR: entry("vs_shadow", "")}, VertexBuffers: layout, DepthStencil: depth(2, 2)}},
		{Kind: GPUOpCreatePipeline, ID: 14, Pipeline: &GPUPipelineDesc{
			Vertex: GPUShaderStage{IR: entry("vs_main", "")}, Fragment: GPUShaderStage{IR: entry("", "fs_main")}, VertexBuffers: layout,
			DepthStencil: depth(0, 0), Targets: []GPUColorTargetState{{Format: GPUFormatRGBA8Unorm, WriteMask: GPUColorWriteAll}}, SampleCount: 4,
		}},
	}
	ops = append(append(ops, tex(7, base)...), tex(8, normal)...)
	dev := NewGPUSoftwareDevice(w, h, GPUViewConfig{ColorFormat: GPUFormatRGBA8Unorm, DepthFormat: GPUFormatDepth32Float, SampleCount: 4})
	if _, err := dev.Submit(GPUFrame{Ops: ops}); err != nil {
		tb.Fatal(err)
	}
	draw := func(pipeline GPUID) []GPUCommand {
		return []GPUCommand{
			{Kind: GPUCmdSetPipeline, ID: pipeline}, {Kind: GPUCmdSetBindGroup, ID: 12}, {Kind: GPUCmdSetVertexBuffer, ID: 1},
			{Kind: GPUCmdSetIndexBuffer, ID: 2, IndexFormat: GPUIndexUint32}, {Kind: GPUCmdDrawIndexed, U0: uint32(len(index) / 4)},
		}
	}
	return dev, GPUFrame{Passes: []GPUPass{
		{DepthStencil: &GPUDepthStencilAttachment{Texture: 9, DepthLoadOp: GPULoadClear, DepthStoreOp: GPUStoreStore, ClearDepth: 1}, Commands: draw(13)},
		{
			ColorAttachments: []GPUColorAttachment{{LoadOp: GPULoadClear, StoreOp: GPUStoreStore, ClearColor: RGB(0x20242c)}},
			DepthStencil:     &GPUDepthStencilAttachment{DepthLoadOp: GPULoadClear, DepthStoreOp: GPUStoreStore, ClearDepth: 1}, Commands: draw(14),
		},
	}}
}

// BenchmarkGPUSoftwarePBR draws a 240x280 tile of softPBRScene on one worker, so that its time is processor time, with compiled shaders and with the tree walker.
func BenchmarkGPUSoftwarePBR(b *testing.B) {
	for _, tree := range []bool{false, true} {
		b.Run(fmt.Sprintf("walkTree=%v", tree), func(b *testing.B) {
			dev, frame := softPBRScene(b, 240, 280)
			dev.rasterWorkers, dev.vertexWorkers, dev.walkTree = 1, 1, tree
			b.ReportAllocs()
			for b.Loop() {
				if _, err := dev.Submit(frame); err != nil {
					b.Fatal(err)
				}
			}
		})
	}
}

// TestCompiledShadersDrawTheSame draws softPBRScene both ways, on one worker and on several, and compares every sample of color and depth.
func TestCompiledShadersDrawTheSame(t *testing.T) {
	render := func(tree bool, workers int) *GPUSoftwareDevice {
		dev, frame := softPBRScene(t, 72, 84)
		t.Cleanup(dev.Close)
		dev.walkTree, dev.rasterWorkers, dev.vertexWorkers = tree, workers, workers
		if _, err := dev.Submit(frame); err != nil {
			t.Fatal(err)
		}
		for _, kind := range []softStageKind{softVertex, softFragment} {
			if st, why := dev.pipelines[14].prog.stage(dev.pipelines[14].combined, kind); !tree && st == nil {
				t.Fatalf("left to the tree walker: %q", why)
			}
		}
		return dev
	}
	want := render(true, 1)
	lit := 0
	for i := 0; i < len(want.colorBuf); i += 4 {
		if want.colorBuf[i] > 0x40 {
			lit++
		}
	}
	if lit < 1000 {
		t.Fatalf("only %d pixels are lit", lit)
	}
	for _, workers := range []int{1, 3} {
		got := render(false, workers)
		if !bytes.Equal(want.colorBuf, got.colorBuf) {
			t.Errorf("%d workers: the pixels differ", workers)
		}
		for i, v := range want.swapColor {
			if !sameSoftFloat(v, got.swapColor[i]) {
				t.Fatalf("%d workers: color %d is %v, the tree walker's %v", workers, i, got.swapColor[i], v)
			}
		}
		for i, v := range want.depthBuf {
			if !sameSoftFloat(v, got.depthBuf[i]) {
				t.Fatalf("%d workers: depth %d is %v, the tree walker's %v", workers, i, got.depthBuf[i], v)
			}
		}
		for i, v := range want.textures[9].depth {
			if !sameSoftFloat(v, got.textures[9].depth[i]) {
				t.Fatalf("%d workers: shadow %d is %v, the tree walker's %v", workers, i, got.textures[9].depth[i], v)
			}
		}
	}
}

// TestCompiledShadersAllocateNothing checks that a draw's allocations do not grow with what it shades.
func TestCompiledShadersAllocateNothing(t *testing.T) {
	for _, n := range []int{24, 96} {
		dev, frame := softPBRScene(t, n, n)
		dev.rasterWorkers, dev.vertexWorkers = 1, 1
		allocs := testing.AllocsPerRun(5, func() {
			if _, err := dev.Submit(frame); err != nil {
				t.Fatal(err)
			}
		})
		if allocs > 100 {
			t.Errorf("drawing 2 x 6144 triangles on %dx%d pixels allocated %v times", n, n, allocs)
		}
	}
}

// BenchmarkGPUSoftwareCompile lowers softPBRWGSL's stages, as its first draw does, with more and more lights written out one by one. Its time per instruction shows whether the compiler keeps pace with large shaders.
func BenchmarkGPUSoftwareCompile(b *testing.B) {
	for _, lights := range []int{0, 16, 64, 256} {
		b.Run(fmt.Sprintf("lights=%d", lights), func(b *testing.B) {
			p := softPBRProgram(b, lights)
			sp := newSoftProgram(p)
			size := 0
			b.ReportAllocs()
			for b.Loop() {
				vert, whyVert := compileSoftStage(p, sp, softVertex)
				frag, whyFrag := compileSoftStage(p, sp, softFragment)
				if vert == nil || frag == nil {
					b.Fatalf("left to the tree walker: %q, %q", whyVert, whyFrag)
				}
				size = len(vert.code) + len(frag.code)
			}
			b.ReportMetric(float64(size), "instructions")
			b.ReportMetric(float64(b.Elapsed().Nanoseconds())/float64(b.N)/float64(size), "ns/instruction")
		})
	}
}

// softPBRProgram returns softPBRWGSL with lights more in its source.
func softPBRProgram(tb testing.TB, lights int) *shaderir.Program {
	tb.Helper()
	var more strings.Builder
	for i := range lights {
		fmt.Fprintf(&more, "\tcolor += shade(s, normalize(lights[%d].pos.xyz - in.world), lights[%d].color.rgb);\n", i, i)
	}
	const before = "\tlet sky = "
	if strings.Count(softPBRWGSL, before) != 1 {
		tb.Fatal("found no place for the lights")
	}
	p, err := wgsl.CompilePipeline(strings.Replace(softPBRWGSL, before, more.String()+before, 1))
	if err != nil {
		tb.Fatal(err)
	}
	ir, err := p.SelectEntries("vs_main", "fs_main", "")
	if err != nil {
		tb.Fatal(err)
	}
	return ir
}
