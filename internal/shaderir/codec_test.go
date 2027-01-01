package shaderir_test

import (
	"encoding/binary"
	"math"
	"slices"
	"testing"

	"github.com/nsgo-dev/nsgo/internal/shader"
	wgslfront "github.com/nsgo-dev/nsgo/internal/shader/wgsl"
	"github.com/nsgo-dev/nsgo/internal/shaderir"
	"github.com/nsgo-dev/nsgo/internal/shaderir/glsl"
	"github.com/nsgo-dev/nsgo/internal/shaderir/hlsl"
	"github.com/nsgo-dev/nsgo/internal/shaderir/msl"
	wgslback "github.com/nsgo-dev/nsgo/internal/shaderir/wgsl"
)

func TestCodecKageFragmentRoundTrip(t *testing.T) {
	src := `package main

var Time float
var Tint vec4
var Weights [3]float
var Flags uint

func accent(x float, n uint) vec3 {
	s := vec3(0)
	for i := 0; i < 3; i++ {
		s += vec3(Weights[i]) * sin(x+float(i)+float(n))
	}
	return s
}

func Fragment(dst vec4, pos vec2) vec4 {
	tex := image0At(dst.xy)
	c := accent(pos.x/20+Time, Flags&uint(3))
	return vec4(c*Tint.rgb+tex.rgb, Tint.a)
}
`
	prog, err := shader.CompileFragment([]byte(src))
	if err != nil {
		t.Fatalf("CompileFragment: %v", err)
	}
	encoded, err := shaderir.MarshalShader(&shaderir.CompiledShader{
		Kind:    shaderir.KindFragmentKage,
		Program: prog,
	})
	if err != nil {
		t.Fatalf("MarshalShader: %v", err)
	}
	decoded, err := shaderir.UnmarshalShader(encoded)
	if err != nil {
		t.Fatalf("UnmarshalShader: %v", err)
	}
	if decoded.Kind != shaderir.KindFragmentKage {
		t.Fatalf("Kind = %v, want %v", decoded.Kind, shaderir.KindFragmentKage)
	}
	if decoded.Program.SourceID != prog.SourceID {
		t.Fatalf("SourceID = %v, want %v", decoded.Program.SourceID, prog.SourceID)
	}
	if decoded.Program.FragmentSource != nil {
		t.Fatalf("FragmentSource should be omitted in precompiled IR, got %d bytes", len(decoded.Program.FragmentSource))
	}
	assertFragmentBackendsEqual(t, prog, decoded.Program)
}

func TestCodecWGSLFragmentRoundTrip(t *testing.T) {
	src := `struct Uniforms {
	tint: vec3f,
	strength: f32,
	palette: array<vec4f, 2>,
}

struct Sample {
	color: vec3f,
	alpha: f32,
}

var<private> bias: f32 = 0.25;

fn make_sample(uv: vec2f) -> Sample {
	let c = sample_content(uv);
	let b = sample_backdrop(uv);
	return Sample(mix(b.rgb, c.rgb, uniforms.strength) * uniforms.tint + vec3f(bias), c.a);
}

fn shade(uv: vec2f) -> vec4f {
	let s = make_sample(uv);
	let pulse = 0.5 + 0.5 * sin(nsh.time + uniforms.palette[1].x);
	return vec4f(s.color * pulse, s.alpha);
}
`
	compiled, err := wgslfront.Compile(src)
	if err != nil {
		t.Fatalf("wgsl.Compile: %v", err)
	}
	uniforms := make([]shaderir.FragmentUniform, len(compiled.Uniforms))
	for i, u := range compiled.Uniforms {
		uniforms[i] = shaderir.FragmentUniform{Name: u.Name, Lanes: u.Lanes, Vec3: u.Vec3}
	}
	encoded, err := shaderir.MarshalShader(&shaderir.CompiledShader{
		Kind:     shaderir.KindFragmentWGSL,
		Program:  compiled.IR,
		Animated: compiled.Animated,
		Inputs:   uint8(compiled.Inputs),
		Uniforms: uniforms,
	})
	if err != nil {
		t.Fatalf("MarshalShader: %v", err)
	}
	decoded, err := shaderir.UnmarshalShader(encoded)
	if err != nil {
		t.Fatalf("UnmarshalShader: %v", err)
	}
	if decoded.Kind != shaderir.KindFragmentWGSL {
		t.Fatalf("Kind = %v, want %v", decoded.Kind, shaderir.KindFragmentWGSL)
	}
	if decoded.Animated != compiled.Animated || decoded.Inputs != uint8(compiled.Inputs) {
		t.Fatalf("metadata = (animated=%v, inputs=%d), want (%v, %d)", decoded.Animated, decoded.Inputs, compiled.Animated, compiled.Inputs)
	}
	if !slices.Equal(decoded.Uniforms, uniforms) {
		t.Fatalf("Uniforms = %+v, want %+v", decoded.Uniforms, uniforms)
	}
	assertFragmentBackendsEqual(t, compiled.IR, decoded.Program)
}

func TestCodecPipelineAndVariantsRoundTrip(t *testing.T) {
	src := `struct Uniforms {
	mvp: mat4x4<f32>,
	tint: vec4<f32>,
}

@group(0) @binding(0) var<uniform> u: Uniforms;
@group(0) @binding(1) var tex: texture_2d<f32>;
@group(0) @binding(2) var samp: sampler;

struct VSOut {
	@builtin(position) pos: vec4<f32>,
	@location(0) uv: vec2<f32>,
}

@vertex
fn vs_main(@location(0) pos: vec3<f32>, @location(1) uv: vec2<f32>) -> VSOut {
	var out: VSOut;
	out.pos = u.mvp * vec4<f32>(pos, 1.0);
	out.uv = uv;
	return out;
}

@fragment
fn fs_main(in: VSOut) -> @location(0) vec4<f32> {
	return textureSample(tex, samp, in.uv) * u.tint;
}

@fragment
fn fs_solid(in: VSOut) -> @location(0) vec4<f32> {
	return u.tint;
}
`
	compiled, err := wgslfront.CompilePipeline(src)
	if err != nil {
		t.Fatalf("CompilePipeline: %v", err)
	}
	alt, err := compiled.SelectEntries("vs_main", "fs_solid", "")
	if err != nil {
		t.Fatalf("SelectEntries: %v", err)
	}
	encoded, err := shaderir.MarshalShader(&shaderir.CompiledShader{
		Kind:            shaderir.KindPipeline,
		Program:         compiled.IR,
		VertexEntries:   compiled.VertexEntries,
		FragmentEntries: compiled.FragmentEntries,
		ComputeEntries:  compiled.ComputeEntries,
		Variants: []shaderir.PipelineVariant{
			{Vertex: "vs_main", Fragment: "fs_solid", Program: alt},
		},
	})
	if err != nil {
		t.Fatalf("MarshalShader: %v", err)
	}
	decoded, err := shaderir.UnmarshalShader(encoded)
	if err != nil {
		t.Fatalf("UnmarshalShader: %v", err)
	}
	if !slices.Equal(decoded.VertexEntries, compiled.VertexEntries) ||
		!slices.Equal(decoded.FragmentEntries, compiled.FragmentEntries) ||
		!slices.Equal(decoded.ComputeEntries, compiled.ComputeEntries) {
		t.Fatalf("entries mismatch: got (%v,%v,%v)", decoded.VertexEntries, decoded.FragmentEntries, decoded.ComputeEntries)
	}
	if len(decoded.Variants) != 1 || decoded.Variants[0].Fragment != "fs_solid" {
		t.Fatalf("Variants = %+v, want 1 fs_solid variant", decoded.Variants)
	}
	assertPipelineBackendsEqual(t, compiled.IR, decoded.Program)
	assertPipelineBackendsEqual(t, alt, decoded.Variants[0].Program)
}

func TestCodecComputePipelineRoundTrip(t *testing.T) {
	src := `@group(0) @binding(0) var<storage, read_write> data: array<f32>;

@compute @workgroup_size(64, 1, 1)
fn main(@builtin(global_invocation_id) id: vec3<u32>) {
	let i = id.x;
	data[i] = data[i] * 2.0 + 1.0;
}
`
	compiled, err := wgslfront.CompilePipeline(src)
	if err != nil {
		t.Fatalf("CompilePipeline: %v", err)
	}
	data, err := shaderir.MarshalShader(&shaderir.CompiledShader{
		Kind:           shaderir.KindPipeline,
		Program:        compiled.IR,
		ComputeEntries: compiled.ComputeEntries,
	})
	if err != nil {
		t.Fatalf("MarshalShader: %v", err)
	}
	decoded, err := shaderir.UnmarshalShader(data)
	if err != nil {
		t.Fatalf("UnmarshalShader: %v", err)
	}
	if decoded.Program.ComputeFunc.WorkgroupSize != [3]uint32{64, 1, 1} {
		t.Fatalf("WorkgroupSize = %v, want [64 1 1]", decoded.Program.ComputeFunc.WorkgroupSize)
	}
	assertPipelineBackendsEqual(t, compiled.IR, decoded.Program)
}

func TestCodecConstantKinds(t *testing.T) {
	prog := &shaderir.Program{
		FragmentFunc: shaderir.FragmentFunc{
			Block: &shaderir.Block{
				Stmts: []shaderir.Stmt{
					{
						Type: shaderir.ExprStmt,
						Exprs: []shaderir.Expr{
							{Type: shaderir.NumberExpr, Const: shaderir.MakeBool(true)},
							{Type: shaderir.NumberExpr, Const: shaderir.MakeInt64(-42)},
							{Type: shaderir.NumberExpr, Const: shaderir.MakeUint64(math.MaxUint64), Unsigned: true},
							{Type: shaderir.NumberExpr, Const: shaderir.MakeFloat64(3.141592653589793)},
						},
					},
				},
			},
		},
	}
	data, err := shaderir.MarshalProgram(prog)
	if err != nil {
		t.Fatalf("MarshalProgram: %v", err)
	}
	got, err := shaderir.UnmarshalProgram(data)
	if err != nil {
		t.Fatalf("UnmarshalProgram: %v", err)
	}
	exprs := got.FragmentFunc.Block.Stmts[0].Exprs
	if !exprs[0].Const.Bool() {
		t.Errorf("bool const = %v", exprs[0].Const)
	}
	if v, ok := exprs[1].Const.Int64(); !ok || v != -42 {
		t.Errorf("int64 const = (%d, %v)", v, ok)
	}
	if v, ok := exprs[2].Const.Uint64(); !ok || v != math.MaxUint64 || !exprs[2].Unsigned {
		t.Errorf("uint64 const = (%d, %v, unsigned=%v)", v, ok, exprs[2].Unsigned)
	}
	if f := exprs[3].Const.Float64(); f != 3.141592653589793 {
		t.Errorf("float const = %v", f)
	}
}

func TestCodecRejectsMalformedInput(t *testing.T) {
	valid, err := shaderir.MarshalProgram(&shaderir.Program{})
	if err != nil {
		t.Fatal(err)
	}
	badInputs := [][]byte{
		nil,
		{},
		[]byte("NSIR"),
		[]byte("BAD!\x01\x01"),
		[]byte("NSIR\x99\x01"),
		[]byte("NSIR\x01\x99"),
		valid[:len(valid)-1],
		append(slices.Clone(valid), 0x00),
	}
	for i, in := range badInputs {
		if _, err := shaderir.UnmarshalShader(in); err == nil {
			t.Errorf("case %d: expected error for malformed input %x", i, in)
		}
	}

	// Non-finite float bits must fail cleanly.
	prog := &shaderir.Program{
		FragmentFunc: shaderir.FragmentFunc{
			Block: &shaderir.Block{
				Stmts: []shaderir.Stmt{
					{
						Type:  shaderir.ExprStmt,
						Exprs: []shaderir.Expr{{Type: shaderir.NumberExpr, Const: shaderir.MakeFloat64(1.5)}},
					},
				},
			},
		},
	}
	raw, err := shaderir.MarshalProgram(prog)
	if err != nil {
		t.Fatal(err)
	}
	needle := binary.LittleEndian.AppendUint64(nil, math.Float64bits(1.5))
	idx := -1
	for i := 0; i+len(needle) <= len(raw); i++ {
		if slices.Equal(raw[i:i+len(needle)], needle) {
			idx = i
			break
		}
	}
	if idx < 0 {
		t.Fatal("could not locate encoded float bytes")
	}
	nanCopy := slices.Clone(raw)
	binary.LittleEndian.PutUint64(nanCopy[idx:], math.Float64bits(math.NaN()))
	if _, err := shaderir.UnmarshalProgram(nanCopy); err == nil {
		t.Error("expected error decoding NaN float constant")
	}

	// Structurally invalid programs must fail cleanly on decode.
	for _, tc := range []struct {
		name string
		prog *shaderir.Program
	}{
		{
			name: "array missing element type",
			prog: &shaderir.Program{
				UniformNames: []string{"U"},
				Uniforms:     []shaderir.Type{{Main: shaderir.Array, Length: 4}},
			},
		},
		{
			name: "array negative length",
			prog: &shaderir.Program{
				UniformNames: []string{"U"},
				Uniforms:     []shaderir.Type{{Main: shaderir.Array, Length: -1, Sub: []shaderir.Type{{Main: shaderir.Float}}}},
			},
		},
		{
			name: "mismatched uniform names and types",
			prog: &shaderir.Program{
				UniformNames: []string{"U1", "U2"},
				Uniforms:     []shaderir.Type{{Main: shaderir.Float}},
			},
		},
		{
			name: "negative texture count",
			prog: &shaderir.Program{TextureCount: -1},
		},
		{
			name: "ptr function missing pointee type",
			prog: &shaderir.Program{
				Funcs: []shaderir.Func{{
					Index:    0,
					InParams: []shaderir.Type{{Main: shaderir.PtrFunction}},
				}},
			},
		},
		{
			name: "ptr private missing pointee type",
			prog: &shaderir.Program{
				Funcs: []shaderir.Func{{
					Index:    0,
					InParams: []shaderir.Type{{Main: shaderir.PtrPrivate}},
				}},
			},
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			b, err := shaderir.MarshalProgram(tc.prog)
			if err != nil {
				t.Fatalf("MarshalProgram: %v", err)
			}
			if _, err := shaderir.UnmarshalProgram(b); err == nil {
				t.Fatalf("expected UnmarshalProgram error for %s", tc.name)
			}
		})
	}
}

func assertFragmentBackendsEqual(t *testing.T, want, got *shaderir.Program) {
	t.Helper()
	opts := glsl.Options{FlipY: "true", Block: "NsgoUniforms"}
	if a, b := glsl.Fragment(want, "nsgoShader", opts), glsl.Fragment(got, "nsgoShader", opts); a != b {
		t.Errorf("GLSL mismatch:\nwant:\n%s\ngot:\n%s", a, b)
	}
	if a, b := msl.Fragment(want, "nsgoShader"), msl.Fragment(got, "nsgoShader"); a != b {
		t.Errorf("MSL mismatch:\nwant:\n%s\ngot:\n%s", a, b)
	}
	if a, b := hlsl.Fragment(want, "nsgoShader", 0, 0), hlsl.Fragment(got, "nsgoShader", 0, 0); a != b {
		t.Errorf("HLSL mismatch:\nwant:\n%s\ngot:\n%s", a, b)
	}
	wo, ws := glsl.UniformLanes(want)
	goff, gs := glsl.UniformLanes(got)
	if ws != gs || !slices.Equal(wo, goff) {
		t.Errorf("GLSL UniformLanes mismatch: want (%v,%d), got (%v,%d)", wo, ws, goff, gs)
	}
	if !slices.Equal(want.LaneTypes(), got.LaneTypes()) {
		t.Errorf("LaneTypes mismatch: want %v, got %v", want.LaneTypes(), got.LaneTypes())
	}
}

func assertPipelineBackendsEqual(t *testing.T, want, got *shaderir.Program) {
	t.Helper()
	glVer := glsl.GLSLVersionES300
	if want.ComputeFunc.Block != nil {
		glVer = glsl.GLSLVersion430
	}
	wGL, err := glsl.CompilePipeline(want, glVer)
	if err != nil {
		t.Fatalf("glsl want: %v", err)
	}
	gGL, err := glsl.CompilePipeline(got, glVer)
	if err != nil {
		t.Fatalf("glsl got: %v", err)
	}
	if wGL.VertexSource != gGL.VertexSource || wGL.FragmentSource != gGL.FragmentSource || wGL.ComputeSource != gGL.ComputeSource {
		t.Errorf("GLES pipeline mismatch")
	}
	wMSL, err := msl.CompilePipeline(want)
	if err != nil {
		t.Fatalf("msl want: %v", err)
	}
	gMSL, err := msl.CompilePipeline(got)
	if err != nil {
		t.Fatalf("msl got: %v", err)
	}
	if wMSL.Source != gMSL.Source {
		t.Errorf("MSL pipeline mismatch")
	}
	wHLSL, err := hlsl.CompilePipeline(want)
	if err != nil {
		t.Fatalf("hlsl want: %v", err)
	}
	gHLSL, err := hlsl.CompilePipeline(got)
	if err != nil {
		t.Fatalf("hlsl got: %v", err)
	}
	if wHLSL.VertexSource != gHLSL.VertexSource || wHLSL.PixelSource != gHLSL.PixelSource || wHLSL.ComputeSource != gHLSL.ComputeSource {
		t.Errorf("HLSL pipeline mismatch")
	}
	wWGSL, err := wgslback.CompilePipeline(want)
	if err != nil {
		t.Fatalf("wgsl want: %v", err)
	}
	gWGSL, err := wgslback.CompilePipeline(got)
	if err != nil {
		t.Fatalf("wgsl got: %v", err)
	}
	if wWGSL != gWGSL {
		t.Errorf("WGSL pipeline mismatch")
	}
}

func TestCodecArrayReturnRoundTrip(t *testing.T) {
	const fragSrc = `
struct Pair { a: f32, b: f32 }
fn pair(x: f32) -> array<f32, 2> { return array<f32, 2>(x, x * 2.0); }
fn items(x: f32) -> array<Pair, 2> { return array<Pair, 2>(Pair(x, 1.0), Pair(2.0, x)); }
fn shade(uv: vec2f) -> vec4f {
	let p = pair(uv.x);
	let it = items(uv.y)[1];
	return vec4f(p[0], p[1], it.a, it.b);
}
`
	fp, err := wgslfront.Compile(fragSrc)
	if err != nil {
		t.Fatalf("wgsl.Compile: %v", err)
	}
	fb, err := shaderir.MarshalProgram(fp.IR)
	if err != nil {
		t.Fatalf("MarshalProgram(frag): %v", err)
	}
	fgot, err := shaderir.UnmarshalProgram(fb)
	if err != nil {
		t.Fatalf("UnmarshalProgram(frag): %v", err)
	}
	assertFragmentBackendsEqual(t, fp.IR, fgot)

	const compSrc = `
struct Item { a: f32, b: vec4<f32> }
@group(0) @binding(0) var<storage, read_write> data: array<f32>;
fn pair(x: f32) -> array<f32, 2> { return array<f32, 2>(x, x * 2.0); }
fn grid(x: f32) -> array<array<f32, 2>, 2> { return array<array<f32, 2>, 2>(pair(x), pair(x + 1.0)); }
fn items(x: f32) -> array<Item, 2> { return array<Item, 2>(Item(x, vec4<f32>(1.0)), Item(x + 2.0, vec4<f32>(2.0))); }
@compute @workgroup_size(1)
fn run(@builtin(global_invocation_id) id: vec3<u32>) {
	let p = pair(data[id.x]);
	let g = grid(data[id.x]);
	data[id.x] = p[0] + p[1] + g[1][0] + items(data[id.x])[1].a;
}
`
	cp, err := wgslfront.CompilePipeline(compSrc)
	if err != nil {
		t.Fatalf("wgsl.CompilePipeline: %v", err)
	}
	cb, err := shaderir.MarshalProgram(cp.IR)
	if err != nil {
		t.Fatalf("MarshalProgram(compute): %v", err)
	}
	cgot, err := shaderir.UnmarshalProgram(cb)
	if err != nil {
		t.Fatalf("UnmarshalProgram(compute): %v", err)
	}
	assertPipelineBackendsEqual(t, cp.IR, cgot)
}
