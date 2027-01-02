package shaderir_test

import (
	"testing"

	"github.com/nsgo-dev/nsgo/internal/shader/wgsl"
	"github.com/nsgo-dev/nsgo/internal/shaderir"
)

func depthSamplerFlag(t *testing.T, ir *shaderir.Program, flags []bool, group, binding uint32) bool {
	t.Helper()
	for i, bd := range ir.Bindings {
		if bd.Group == group && bd.Binding == binding {
			return flags[i]
		}
	}
	t.Fatalf("binding %d:%d not found in %+v", group, binding, ir.Bindings)
	return false
}

func TestDepthSamplers(t *testing.T) {
	cases := []struct {
		name string
		src  string
		want map[[2]uint32]bool
	}{
		{
			name: "samplers passed through helper parameters",
			src: `
@group(0) @binding(0) var depthTex: texture_depth_2d;
@group(0) @binding(1) var colorTex: texture_2d<f32>;
@group(0) @binding(2) var depthSamp: sampler;
@group(0) @binding(3) var colorSamp: sampler;
@group(0) @binding(4) var shadowSamp: sampler_comparison;

fn sample_depth(tex: texture_depth_2d, s: sampler, uv: vec2<f32>) -> f32 {
	return textureSample(tex, s, uv);
}

fn sample_depth_again(tex: texture_depth_2d, s: sampler, uv: vec2<f32>) -> f32 {
	return sample_depth(tex, s, uv);
}

fn sample_color(tex: texture_2d<f32>, s: sampler, uv: vec2<f32>) -> vec4<f32> {
	return textureSample(tex, s, uv);
}

fn compare_depth(tex: texture_depth_2d, s: sampler_comparison, uv: vec2<f32>, ref: f32) -> f32 {
	return textureSampleCompare(tex, s, uv, ref);
}

@fragment
fn fs_main(@location(0) uv: vec2<f32>) -> @location(0) vec4<f32> {
	let a = sample_depth_again(depthTex, depthSamp, uv);
	let b = sample_color(colorTex, colorSamp, uv);
	let c = compare_depth(depthTex, shadowSamp, uv, 0.5);
	return vec4<f32>(a, b.r, c, 1.0);
}
`,
			want: map[[2]uint32]bool{
				{0, 2}: true,
				{0, 3}: false,
				{0, 4}: false,
			},
		},
		{
			name: "one sampler used with depth and color textures",
			src: `
@group(0) @binding(0) var depthTex: texture_depth_2d;
@group(0) @binding(1) var colorTex: texture_2d<f32>;
@group(0) @binding(2) var samp: sampler;

@fragment
fn fs_main(@location(0) uv: vec2<f32>) -> @location(0) vec4<f32> {
	let a = textureSample(depthTex, samp, uv);
	let b = textureSample(colorTex, samp, uv);
	return vec4<f32>(a, b.rgb);
}
`,
			want: map[[2]uint32]bool{
				{0, 2}: true,
			},
		},
		{
			name: "depth texture only loaded and color texture sampled",
			src: `
@group(0) @binding(0) var depthTex: texture_depth_2d;
@group(0) @binding(1) var colorTex: texture_2d<f32>;
@group(0) @binding(2) var samp: sampler;

@fragment
fn fs_main(@location(0) uv: vec2<f32>) -> @location(0) vec4<f32> {
	let a = textureLoad(depthTex, vec2<i32>(0, 0), 0);
	let b = textureSample(colorTex, samp, uv);
	return vec4<f32>(a, b.rgb);
}
`,
			want: map[[2]uint32]bool{
				{0, 2}: false,
			},
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			prog, err := wgsl.CompilePipeline(tc.src)
			if err != nil {
				t.Fatalf("CompilePipeline: %v", err)
			}
			flags := prog.IR.DepthSamplers()
			for at, want := range tc.want {
				if got := depthSamplerFlag(t, prog.IR, flags, at[0], at[1]); got != want {
					t.Errorf("DepthSamplers at %d:%d = %v, want %v", at[0], at[1], got, want)
				}
			}
		})
	}
}
