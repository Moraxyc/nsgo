package wgsl

import (
	"go/constant"
	"go/token"
	"testing"
)

const benchShadeSrc = `
struct Uniforms {
	tint: vec4f,
	radius: f32,
	strength: f32,
}

fn hash21(p: vec2f) -> f32 {
	var q = fract(p * vec2f(123.34, 456.21));
	q += dot(q, q + 45.32);
	return fract(q.x * q.y);
}

fn blur_ring(uv: vec2f, r: f32) -> vec4f {
	let px = r / max(nsh.size, vec2f(1.0));
	var acc = sample_content(uv) * 0.4;
	acc += sample_content(uv + vec2f(px.x, 0.0)) * 0.15;
	acc += sample_content(uv - vec2f(px.x, 0.0)) * 0.15;
	acc += sample_content(uv + vec2f(0.0, px.y)) * 0.15;
	acc += sample_content(uv - vec2f(0.0, px.y)) * 0.15;
	return acc;
}

fn shade(uv: vec2f) -> vec4f {
	let base = blur_ring(uv, uniforms.radius);
	let grain = (hash21(uv * nsh.size + nsh.time) - 0.5) * 0.04;
	let c = mix(base.rgb, uniforms.tint.rgb, uniforms.strength) + vec3f(grain);
	return vec4f(clamp(c, vec3f(0.0), vec3f(1.0)), base.a * uniforms.tint.a);
}
`

const benchPipelineSrc = `
struct Camera {
	view_proj: mat4x4<f32>,
	eye: vec3<f32>,
	time: f32,
}

struct Light {
	pos: vec3<f32>,
	intensity: f32,
	color: vec3<f32>,
	radius: f32,
}

struct Material {
	albedo: vec4<f32>,
	roughness: f32,
	metallic: f32,
	ao: f32,
	_pad: f32,
}

struct VertexIn {
	@location(0) pos: vec3<f32>,
	@location(1) normal: vec3<f32>,
	@location(2) uv: vec2<f32>,
}

struct VertexOut {
	@builtin(position) clip: vec4<f32>,
	@location(0) world_pos: vec3<f32>,
	@location(1) normal: vec3<f32>,
	@location(2) uv: vec2<f32>,
}

@group(0) @binding(0) var<uniform> cam: Camera;
@group(0) @binding(1) var<uniform> mat: Material;
@group(0) @binding(2) var<storage, read> lights: array<Light>;
@group(0) @binding(3) var albedo_tex: texture_2d<f32>;
@group(0) @binding(4) var albedo_samp: sampler;

fn fresnel_schlick(cos_theta: f32, f0: vec3<f32>) -> vec3<f32> {
	let x = clamp(1.0 - cos_theta, 0.0, 1.0);
	let x2 = x * x;
	return f0 + (vec3<f32>(1.0) - f0) * (x2 * x2 * x);
}

fn dist_ggx(n: vec3<f32>, h: vec3<f32>, rough: f32) -> f32 {
	let a = rough * rough;
	let a2 = a * a;
	let ndoth = max(dot(n, h), 0.0);
	let denom = ndoth * ndoth * (a2 - 1.0) + 1.0;
	return a2 / max(3.14159265 * denom * denom, 1e-5);
}

@vertex
fn vs_main(in: VertexIn) -> VertexOut {
	var out: VertexOut;
	out.clip = cam.view_proj * vec4<f32>(in.pos, 1.0);
	out.world_pos = in.pos;
	out.normal = normalize(in.normal);
	out.uv = in.uv;
	return out;
}

@fragment
fn fs_main(in: VertexOut) -> @location(0) vec4<f32> {
	let tex = textureSample(albedo_tex, albedo_samp, in.uv);
	let base_color = tex.rgb * mat.albedo.rgb;
	let n = normalize(in.normal);
	let v = normalize(cam.eye - in.world_pos);
	let f0 = mix(vec3<f32>(0.04), base_color, mat.metallic);
	var lo = vec3<f32>(0.0);
	let count = min(arrayLength(&lights), 8u);
	for (var i = 0u; i < count; i = i + 1u) {
		let l = lights[i];
		let to_l = l.pos - in.world_pos;
		let dist2 = max(dot(to_l, to_l), 0.001);
		let ldir = to_l * inverseSqrt(dist2);
		let h = normalize(v + ldir);
		let ndotl = max(dot(n, ldir), 0.0);
		let f = fresnel_schlick(max(dot(h, v), 0.0), f0);
		let d = dist_ggx(n, h, mat.roughness);
		let atten = l.intensity / dist2;
		lo += (base_color / 3.14159265 + f * d * 0.25) * l.color * atten * ndotl;
	}
	let ambient = base_color * 0.08 * mat.ao;
	let color = ambient + lo;
	return vec4<f32>(color / (color + vec3<f32>(1.0)), tex.a * mat.albedo.a);
}
`

func BenchmarkLexPipeline(b *testing.B) {
	b.ReportAllocs()
	for i := 0; i < b.N; i++ {
		if _, err := lex(benchPipelineSrc); err != nil {
			b.Fatal(err)
		}
	}
}

func BenchmarkParsePipeline(b *testing.B) {
	b.ReportAllocs()
	for i := 0; i < b.N; i++ {
		if _, err := parsePipeline(benchPipelineSrc); err != nil {
			b.Fatal(err)
		}
	}
}

func BenchmarkCompileShade(b *testing.B) {
	b.ReportAllocs()
	for i := 0; i < b.N; i++ {
		if _, err := Compile(benchShadeSrc); err != nil {
			b.Fatal(err)
		}
	}
}

func BenchmarkCompilePipeline(b *testing.B) {
	b.ReportAllocs()
	for i := 0; i < b.N; i++ {
		if _, err := CompilePipeline(benchPipelineSrc); err != nil {
			b.Fatal(err)
		}
	}
}

func TestLiteralFastPathParity(t *testing.T) {
	intCases := []struct {
		text   string
		suffix byte
	}{
		{"0", 0}, {"1", 'u'}, {"42", 'i'}, {"64", 0}, {"65", 0},
		{"0x10", 'u'}, {"0x7fffffff", 'i'}, {"0xffffffff", 'u'},
	}
	for _, tc := range intCases {
		got := literal(lexeme{kind: tInt, text: tc.text, suffix: tc.suffix})
		want := constant.MakeFromLiteral(tc.text, token.INT, 0)
		if !constant.Compare(got.c, token.EQL, want) {
			t.Errorf("int literal(%q, %q) = %v, want %v", tc.text, tc.suffix, got.c, want)
		}
	}
	floatCases := []struct {
		text   string
		suffix byte
	}{
		{"0.0", 0}, {"0.", 'f'}, {".0", 0}, {"0.25", 0}, {".5", 'f'},
		{"0.5", 0}, {"1.0", 'f'}, {"1.", 0}, {"2.0", 0}, {"4.0", 0},
		{"8.0", 0}, {"16.0", 'f'}, {"0.1", 0}, {"3.14159265", 'f'},
	}
	for _, tc := range floatCases {
		got := literal(lexeme{kind: tFloat, text: tc.text, suffix: tc.suffix})
		want := constant.ToFloat(constant.MakeFromLiteral(normalFloat(tc.text), token.FLOAT, 0))
		if !constant.Compare(got.c, token.EQL, want) {
			t.Errorf("float literal(%q, %q) = %v, want %v", tc.text, tc.suffix, got.c, want)
		}
	}
}
