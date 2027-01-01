package wgsl_test

import (
	"strings"
	"testing"

	"github.com/nsgo-dev/nsgo/internal/shader/wgsl"
)

const uniformityHeader = `
struct Params {
	flag: u32,
	limit: u32,
}
@group(0) @binding(0) var<uniform> u: Params;
@group(0) @binding(1) var<storage, read> ro: array<u32>;
@group(0) @binding(2) var<storage, read_write> rw: array<u32>;
@group(0) @binding(3) var rwTex: texture_storage_2d<r32uint, read_write>;
var<workgroup> wgMem: u32;
var<workgroup> wgAtomic: atomic<u32>;
var<private> priv: u32 = 0u;
`

func computeShader(helpers, body string) string {
	return uniformityHeader + helpers + `
@compute @workgroup_size(8)
fn main(
	@builtin(local_invocation_index) lid: u32,
	@builtin(local_invocation_id) lid3: vec3<u32>,
	@builtin(global_invocation_id) gid: vec3<u32>,
	@builtin(workgroup_id) wg: vec3<u32>,
	@builtin(num_workgroups) nwg: vec3<u32>,
) {
` + body + "\n}\n"
}

func lineOf(src, needle string) int {
	before, _, ok := strings.Cut(src, needle)
	if !ok {
		return -1
	}
	return strings.Count(before, "\n") + 1
}

// WGSL §15.2 rejects barriers under non-uniform control flow at the barrier's
// source position (#6725).
func TestUniformityRefusesNonUniformBarriers(t *testing.T) {
	for _, tc := range []struct {
		name    string
		helpers string
		body    string
		op      string
		want    string
	}{
		{
			name: "if return before workgroupBarrier",
			body: "if (lid == 0u) { return; }\nworkgroupBarrier();",
			op:   "workgroupBarrier",
		},
		{
			name: "if return before storageBarrier",
			body: "if (lid == 0u) { return; }\nstorageBarrier();",
			op:   "storageBarrier",
		},
		{
			name: "inside non-uniform if",
			body: "if (lid == 0u) {\n\tworkgroupBarrier();\n}",
			op:   "workgroupBarrier",
		},
		{
			name: "both branches of non-uniform if",
			body: "if (lid == 0u) {\n\tworkgroupBarrier();\n} else {\n\tstorageBarrier();\n}",
			op:   "workgroupBarrier",
		},
		{
			name: "global_invocation_id branch",
			body: "if (gid.x == 0u) { workgroupBarrier(); }",
			op:   "workgroupBarrier",
		},
		{
			name: "local_invocation_id branch",
			body: "if (lid3.y == 0u) { workgroupBarrier(); }",
			op:   "workgroupBarrier",
		},
		{
			name: "switch on non-uniform selector",
			body: "switch (lid) {\n\tcase 0u: { workgroupBarrier(); }\n\tdefault: {}\n}",
			op:   "workgroupBarrier",
		},
		{
			name: "switch with non-uniform return before barrier",
			body: "switch (lid) {\n\tcase 0u: { return; }\n\tdefault: {}\n}\nworkgroupBarrier();",
			op:   "workgroupBarrier",
		},
		{
			name: "for with non-uniform bound",
			body: "for (var i = 0u; i < lid; i++) {\n\tworkgroupBarrier();\n}",
			op:   "workgroupBarrier",
		},
		{
			name: "for with non-uniform init",
			body: "for (var i = lid; i < 4u; i++) {\n\tworkgroupBarrier();\n}",
			op:   "workgroupBarrier",
		},
		{
			name: "for with non-uniform update",
			body: "for (var i = 0u; i < 4u; i += lid) {\n\tworkgroupBarrier();\n}",
			op:   "workgroupBarrier",
		},
		{
			name: "for with non-uniform break before barrier",
			body: "for (var i = 0u; i < 4u; i++) {\n\tif (lid == i) { break; }\n\tworkgroupBarrier();\n}",
			op:   "workgroupBarrier",
		},
		{
			name: "for with barrier before non-uniform break",
			body: "for (var i = 0u; i < 4u; i++) {\n\tworkgroupBarrier();\n\tif (lid == i) { break; }\n}",
			op:   "workgroupBarrier",
		},
		{
			name: "for with non-uniform continue before barrier",
			body: "for (var i = 0u; i < 4u; i++) {\n\tif (lid == i) { continue; }\n\tworkgroupBarrier();\n}",
			op:   "workgroupBarrier",
		},
		{
			name: "switch continue inside uniform for",
			body: "for (var i = 0u; i < 4u; i++) {\n\tswitch (lid) {\n\t\tcase 0u: { continue; }\n\t\tdefault: {}\n\t}\n\tworkgroupBarrier();\n}",
			op:   "workgroupBarrier",
		},
		{
			name: "while with non-uniform cond",
			body: "var i = 0u;\nwhile (i < lid) {\n\ti += 1u;\n\tworkgroupBarrier();\n}",
			op:   "workgroupBarrier",
		},
		{
			name: "loop with non-uniform break if",
			body: "loop {\n\tworkgroupBarrier();\n\tcontinuing {\n\t\tbreak if (lid == 0u);\n\t}\n}",
			op:   "workgroupBarrier",
		},
		{
			name: "loop with non-uniform return before post-loop barrier",
			body: "loop {\n\tif (lid == 0u) { return; }\n\tbreak;\n}\nworkgroupBarrier();",
			op:   "workgroupBarrier",
		},
		{
			name: "loop variable tainted on later iteration",
			body: "var x = 0u;\nloop {\n\tif (x == 5u) { break; }\n\tworkgroupBarrier();\n\tif (lid == 0u) { x = 5u; }\n}",
			op:   "workgroupBarrier",
		},
		{
			name: "variable written inside non-uniform if",
			body: "var x = 0u;\nif (lid == 0u) { x = 1u; }\nif (x == 1u) { workgroupBarrier(); }",
			op:   "workgroupBarrier",
		},
		{
			name: "branch on read_write storage buffer",
			body: "if (rw[0] == 0u) { workgroupBarrier(); }",
			op:   "workgroupBarrier",
		},
		{
			name: "branch on workgroup variable",
			body: "if (wgMem == 0u) { workgroupBarrier(); }",
			op:   "workgroupBarrier",
		},
		{
			name: "branch on atomicLoad",
			body: "if (atomicLoad(&wgAtomic) == 0u) { workgroupBarrier(); }",
			op:   "workgroupBarrier",
		},
		{
			name: "branch on read-only storage with non-uniform index",
			body: "if (ro[lid] == 0u) { workgroupBarrier(); }",
			op:   "workgroupBarrier",
		},
		{
			name: "branch on read_write storage texture load",
			body: "if (textureLoad(rwTex, vec2<i32>(0, 0)).x == 0u) { workgroupBarrier(); }",
			op:   "workgroupBarrier",
		},
		{
			name:    "short-circuit && with non-uniform lhs",
			helpers: "fn sync_bool() -> bool { workgroupBarrier(); return true; }\n",
			body:    "let ok = (lid == 0u) && sync_bool();",
			op:      "workgroupBarrier",
			want:    "workgroupBarrier must only be called from uniform control flow, and @compute main reaches it through sync_bool",
		},
		{
			name:    "short-circuit || with non-uniform lhs",
			helpers: "fn sync_bool() -> bool { storageBarrier(); return false; }\n",
			body:    "let ok = (lid == 0u) || sync_bool();",
			op:      "storageBarrier",
			want:    "storageBarrier must only be called from uniform control flow, and @compute main reaches it through sync_bool",
		},
		{
			name:    "short-circuit && mutating pointer",
			helpers: "fn write_one(p: ptr<function, u32>) -> bool { *p = 1u; return true; }\n",
			body:    "var x = 0u;\nlet ok = (lid == 0u) && write_one(&x);\nif (x == 1u) { workgroupBarrier(); }",
			op:      "workgroupBarrier",
		},
		{
			name:    "helper called from non-uniform if",
			helpers: "fn sync() {\n\tworkgroupBarrier();\n}\n",
			body:    "if (lid == 0u) { sync(); }",
			op:      "workgroupBarrier",
			want:    "workgroupBarrier must only be called from uniform control flow, and @compute main reaches it through sync",
		},
		{
			name:    "nested helper called from non-uniform if",
			helpers: "fn sync() {\n\tstorageBarrier();\n}\nfn outer() { sync(); }\n",
			body:    "if (lid == 0u) { outer(); }",
			op:      "storageBarrier",
			want:    "storageBarrier must only be called from uniform control flow, and @compute main reaches it through sync",
		},
		{
			name:    "helper with barrier guarded by non-uniform argument",
			helpers: "fn maybe_sync(c: bool) {\n\tif (c) { workgroupBarrier(); }\n}\n",
			body:    "maybe_sync(lid == 0u);",
			op:      "workgroupBarrier",
			want:    "workgroupBarrier must only be called from uniform control flow, and @compute main reaches it through maybe_sync",
		},
		{
			name:    "helper with early return on non-uniform argument",
			helpers: "fn early_sync(x: u32) {\n\tif (x == 0u) { return; }\n\tworkgroupBarrier();\n}\n",
			body:    "early_sync(lid);",
			op:      "workgroupBarrier",
			want:    "workgroupBarrier must only be called from uniform control flow, and @compute main reaches it through early_sync",
		},
		{
			name:    "helper reading non-uniform pointer contents",
			helpers: "fn ptr_sync(p: ptr<function, u32>) {\n\tif (*p == 0u) { workgroupBarrier(); }\n}\n",
			body:    "var v = lid;\nptr_sync(&v);",
			op:      "workgroupBarrier",
			want:    "workgroupBarrier must only be called from uniform control flow, and @compute main reaches it through ptr_sync",
		},
		{
			name:    "helper reading pointer with non-uniform array index",
			helpers: "fn ptr_sync(p: ptr<function, u32>) {\n\tif (*p == 0u) { workgroupBarrier(); }\n}\n",
			body:    "var arr = array<u32, 4>(0u, 1u, 2u, 3u);\nptr_sync(&arr[lid]);",
			op:      "workgroupBarrier",
			want:    "workgroupBarrier must only be called from uniform control flow, and @compute main reaches it through ptr_sync",
		},
		{
			name:    "helper tainting pointer argument",
			helpers: "fn taint(p: ptr<function, u32>, v: u32) { *p = v; }\n",
			body:    "var v = 0u;\ntaint(&v, lid);\nif (v == 0u) { workgroupBarrier(); }",
			op:      "workgroupBarrier",
		},
		{
			name:    "helper tainting private variable",
			helpers: "fn set_priv(v: u32) { priv = v; }\n",
			body:    "set_priv(lid);\nif (priv == 0u) { workgroupBarrier(); }",
			op:      "workgroupBarrier",
		},
		{
			name:    "helper reading private variable tainted by caller",
			helpers: "fn sync_priv() {\n\tif (priv == 0u) { workgroupBarrier(); }\n}\n",
			body:    "priv = lid;\nsync_priv();",
			op:      "workgroupBarrier",
			want:    "workgroupBarrier must only be called from uniform control flow, and @compute main reaches it through sync_priv",
		},
		{
			name:    "helper returning value from non-uniform early return",
			helpers: "fn pick(c: bool) -> u32 {\n\tif (c) { return 1u; }\n\treturn 2u;\n}\n",
			body:    "let r = pick(lid == 0u);\nif (r == 1u) { workgroupBarrier(); }",
			op:      "workgroupBarrier",
		},
		{
			name:    "uncalled helper with unconditional violation",
			helpers: "fn bad() {\n\tif (rw[0] == 0u) { workgroupBarrier(); }\n}\n",
			body:    "rw[lid] = lid;",
			op:      "workgroupBarrier",
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			src := computeShader(tc.helpers, tc.body)
			_, err := wgsl.CompilePipeline(src)
			want := tc.want
			if want == "" {
				want = tc.op + " must only be called from uniform control flow"
			}
			wantCompileError(t, err, lineOf(src, tc.op+"("), want)
		})
	}
}

// Per WGSL §15.2, a struct entry-point parameter mixing uniform and non-uniform
// built-ins is treated as non-uniform, while one with only uniform built-ins is
// uniform (#6725).
func TestUniformityComputeStructInput(t *testing.T) {
	mixed := `
struct MixedIn {
	@builtin(workgroup_id) wg: vec3<u32>,
	@builtin(local_invocation_index) lid: u32,
}
@compute @workgroup_size(8)
fn main(in: MixedIn) {
	if (in.wg.x == 0u) {
		workgroupBarrier();
	}
}
`
	_, err := wgsl.CompilePipeline(mixed)
	wantCompileError(t, err, lineOf(mixed, "workgroupBarrier("), "workgroupBarrier must only be called from uniform control flow")

	uniformOnly := `
struct UniformIn {
	@builtin(workgroup_id) wg: vec3<u32>,
	@builtin(num_workgroups) nwg: vec3<u32>,
}
@compute @workgroup_size(8)
fn main(in: UniformIn) {
	if (in.wg.x < in.nwg.x) {
		workgroupBarrier();
	}
}
`
	if _, err := wgsl.CompilePipeline(uniformOnly); err != nil {
		t.Fatalf("uniform-only struct input failed: %v", err)
	}
}

// Valid uniform control flow continues to compile cleanly (#6725).
func TestUniformityAcceptsUniformBarriers(t *testing.T) {
	for _, tc := range []struct {
		name    string
		helpers string
		body    string
	}{
		{
			name: "uniform buffer branch",
			body: "if (u.flag == 0u) { workgroupBarrier(); }",
		},
		{
			name: "uniform buffer early return",
			body: "if (u.flag == 0u) { return; }\nworkgroupBarrier();",
		},
		{
			name: "workgroup_id branch",
			body: "if (wg.x == 0u) { workgroupBarrier(); }",
		},
		{
			name: "num_workgroups branch",
			body: "if (nwg.x > 1u) { storageBarrier(); }",
		},
		{
			name: "read-only storage indexed uniformly",
			body: "if (ro[wg.x] == 0u) { workgroupBarrier(); }",
		},
		{
			name: "arrayLength of read_write storage",
			body: "if (arrayLength(&rw) > 0u) { workgroupBarrier(); }",
		},
		{
			name: "textureDimensions of read_write storage texture",
			body: "if (textureDimensions(rwTex).x > 0u) { workgroupBarrier(); }",
		},
		{
			name: "uniform for loop",
			body: "for (var i = 0u; i < u.limit; i++) {\n\tif (lid < i) { rw[lid] = i; }\n\tworkgroupBarrier();\n}",
		},
		{
			name: "uniform while loop",
			body: "var s = u.limit;\nwhile (s > 0u) {\n\tworkgroupBarrier();\n\ts = s >> 1u;\n}",
		},
		{
			name: "uniform loop with break if",
			body: "var i = 0u;\nloop {\n\tworkgroupBarrier();\n\tcontinuing {\n\t\ti += 1u;\n\t\tbreak if (i >= u.limit);\n\t}\n}",
		},
		{
			name: "reconverging non-uniform if before barrier",
			body: "var v = 0u;\nif (lid < 4u) { v = 1u; }\nworkgroupBarrier();",
		},
		{
			name: "reconverging non-uniform switch with break before barrier",
			body: "var v = 0u;\nswitch (lid) {\n\tcase 0u: { v = 1u; break; }\n\tdefault: { v = 2u; }\n}\nworkgroupBarrier();",
		},
		{
			name: "reconverging non-uniform loop before barrier",
			body: "var acc = 0u;\nfor (var i = 0u; i < lid; i++) { acc += i; }\nrw[lid] = acc;\nworkgroupBarrier();",
		},
		{
			name: "barrier before non-uniform continue in uniform for",
			body: "for (var i = 0u; i < 4u; i++) {\n\tworkgroupBarrier();\n\tif (lid == 0u) { continue; }\n\trw[lid] = i;\n}",
		},
		{
			name: "variable reassigned uniformly",
			body: "var x = lid;\nx = u.flag;\nif (x == 0u) { workgroupBarrier(); }",
		},
		{
			name: "shadowed var in inner block",
			body: "var x = lid;\n{\n\tvar x = u.flag;\n\tif (x == 0u) { workgroupBarrier(); }\n}",
		},
		{
			name:    "select evaluates both sides unconditionally",
			helpers: "fn sync_val(id: u32) -> u32 { workgroupBarrier(); return id; }\n",
			body:    "rw[lid] = select(0u, sync_val(lid), lid == 0u);",
		},
		{
			name:    "short-circuit && with uniform lhs",
			helpers: "fn sync_bool() -> bool { workgroupBarrier(); return true; }\n",
			body:    "let ok = (u.flag == 0u) && sync_bool();",
		},
		{
			name:    "helper with uniform branch and non-uniform other param",
			helpers: "fn sync_with_lid(id: u32, flag: u32) {\n\tif (flag == 0u) { return; }\n\trw[id] = flag;\n\tworkgroupBarrier();\n}\n",
			body:    "sync_with_lid(lid, u.flag);",
		},
		{
			name:    "helper reading uniform pointer contents",
			helpers: "fn ptr_sync(p: ptr<function, u32>) {\n\tif (*p == 0u) { workgroupBarrier(); }\n}\n",
			body:    "var v = u.flag;\nptr_sync(&v);",
		},
		{
			name:    "helper with non-uniform early return reconverges at caller",
			helpers: "fn early(x: u32) {\n\tif (x == 0u) { return; }\n\trw[x] = 1u;\n}\n",
			body:    "early(lid);\nworkgroupBarrier();",
		},
		{
			name: "unreachable barrier after return",
			body: "if (lid == 0u) {\n\treturn;\n\tworkgroupBarrier();\n}",
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			src := computeShader(tc.helpers, tc.body)
			if _, err := wgsl.CompilePipeline(src); err != nil {
				t.Fatalf("CompilePipeline failed for valid shader: %v\n%s", err, src)
			}
		})
	}
}

// Multi-entry modules check alternative compute entries when SelectEntries is
// called (#6725).
func TestUniformitySelectEntries(t *testing.T) {
	src := `
@compute @workgroup_size(8)
fn good(@builtin(workgroup_id) wg: vec3<u32>) {
	if (wg.x == 0u) {
		workgroupBarrier();
	}
}
@compute @workgroup_size(8)
fn bad(@builtin(local_invocation_index) lid: u32) {
	if (lid == 0u) {
		return;
	}
	workgroupBarrier();
}
`
	prog, err := wgsl.CompilePipeline(src)
	if err != nil {
		t.Fatalf("CompilePipeline(default good): %v", err)
	}
	if _, err := prog.SelectEntries("", "", "good"); err != nil {
		t.Fatalf("SelectEntries(good): %v", err)
	}
	_, err = prog.SelectEntries("", "", "bad")
	wantCompileError(t, err, lineOf(src, "return;\n\t}\n\tworkgroupBarrier(")+2, "workgroupBarrier must only be called from uniform control flow")
}

// Fragment shaders and view shaders share the same uniformity analysis for
// screen-space derivatives and implicit-LOD texture sampling (#6725).
func TestUniformityFragmentDerivativesAndSampling(t *testing.T) {
	const fragHeader = `
struct Params { flag: u32 }
@group(0) @binding(0) var<uniform> u: Params;
@group(0) @binding(1) var tex: texture_2d<f32>;
@group(0) @binding(2) var samp: sampler;
@group(0) @binding(3) var depthTex: texture_depth_2d;
@group(0) @binding(4) var cmpSamp: sampler_comparison;
`
	frag := func(helpers, body string) string {
		return fragHeader + helpers + `
@fragment
fn fs_main(@location(0) uv: vec2<f32>) -> @location(0) vec4<f32> {
` + body + "\n}\n"
	}

	for _, tc := range []struct {
		name    string
		helpers string
		body    string
		op      string
		want    string
	}{
		{
			name: "dpdx in non-uniform if",
			body: "if (uv.x > 0.5) { return vec4<f32>(dpdx(uv.x), 0.0, 0.0, 1.0); }\nreturn vec4<f32>(0.0);",
			op:   "dpdx",
		},
		{
			name: "dpdyFine in non-uniform if",
			body: "if (uv.x > 0.5) { return vec4<f32>(dpdyFine(uv.y), 0.0, 0.0, 1.0); }\nreturn vec4<f32>(0.0);",
			op:   "dpdyFine",
		},
		{
			name: "fwidthCoarse in non-uniform if",
			body: "if (uv.x > 0.5) { return vec4<f32>(fwidthCoarse(uv.x), 0.0, 0.0, 1.0); }\nreturn vec4<f32>(0.0);",
			op:   "fwidthCoarse",
		},
		{
			name: "textureSample in non-uniform if",
			body: "if (uv.x > 0.5) { return textureSample(tex, samp, uv); }\nreturn vec4<f32>(0.0);",
			op:   "textureSample",
		},
		{
			name: "textureSampleBias in non-uniform if",
			body: "if (uv.x > 0.5) { return textureSampleBias(tex, samp, uv, 1.0); }\nreturn vec4<f32>(0.0);",
			op:   "textureSampleBias",
		},
		{
			name: "textureSampleCompare in non-uniform if",
			body: "if (uv.x > 0.5) { return vec4<f32>(textureSampleCompare(depthTex, cmpSamp, uv, 0.5)); }\nreturn vec4<f32>(0.0);",
			op:   "textureSampleCompare",
		},
		{
			name: "dpdx after non-uniform early return",
			body: "if (uv.x > 0.5) { return vec4<f32>(0.0); }\nreturn vec4<f32>(dpdx(uv.x), 0.0, 0.0, 1.0);",
			op:   "dpdx",
		},
		{
			name: "dpdx inside branch on textureSample result",
			body: "let c = textureSample(tex, samp, vec2<f32>(0.5));\nif (c.a > 0.5) { return vec4<f32>(dpdx(uv.x), 0.0, 0.0, 1.0); }\nreturn c;",
			op:   "dpdx",
		},
		{
			name:    "textureSample inside helper called from non-uniform if",
			helpers: "fn sample_it(p: vec2<f32>) -> vec4<f32> {\n\treturn textureSample(tex, samp, p);\n}\n",
			body:    "if (uv.x > 0.5) { return sample_it(uv); }\nreturn vec4<f32>(0.0);",
			op:      "textureSample",
			want:    "textureSample must only be called from uniform control flow, and @fragment fs_main reaches it through sample_it",
		},
	} {
		t.Run("reject/"+tc.name, func(t *testing.T) {
			src := frag(tc.helpers, tc.body)
			_, err := wgsl.CompilePipeline(src)
			want := tc.want
			if want == "" {
				want = tc.op + " must only be called from uniform control flow"
			}
			wantCompileError(t, err, lineOf(src, tc.op+"("), want)
		})
	}

	for _, tc := range []struct {
		name    string
		helpers string
		body    string
	}{
		{
			name: "explicit-LOD textureSampleLevel in non-uniform if",
			body: "if (uv.x > 0.5) { return textureSampleLevel(tex, samp, uv, 0.0); }\nreturn vec4<f32>(0.0);",
		},
		{
			name: "textureSample in uniform if",
			body: "if (u.flag == 0u) { return textureSample(tex, samp, uv); }\nreturn vec4<f32>(0.0);",
		},
		{
			name: "dpdx in uniform if",
			body: "if (u.flag == 0u) { return vec4<f32>(dpdx(uv.x), 0.0, 0.0, 1.0); }\nreturn vec4<f32>(0.0);",
		},
		{
			name: "dpdx after conditional discard (helper invocation demotion)",
			body: "if (uv.x > 0.5) { discard; }\nreturn vec4<f32>(dpdx(uv.x), 0.0, 0.0, 1.0);",
		},
		{
			name:    "dpdx after helper conditional discard",
			helpers: "fn maybe_drop(x: f32) { if (x > 0.5) { discard; } }\n",
			body:    "maybe_drop(uv.x);\nreturn vec4<f32>(dpdx(uv.x), 0.0, 0.0, 1.0);",
		},
	} {
		t.Run("accept/"+tc.name, func(t *testing.T) {
			src := frag(tc.helpers, tc.body)
			if _, err := wgsl.CompilePipeline(src); err != nil {
				t.Fatalf("CompilePipeline failed: %v", err)
			}
		})
	}
}

func TestUniformityViewShaderDerivatives(t *testing.T) {
	bad := `
fn shade(uv: vec2f) -> vec4f {
	if (uv.x > 0.5) {
		return vec4f(fwidth(uv.x), 0.0, 0.0, 1.0);
	}
	return vec4f(0.0, 0.0, 0.0, 1.0);
}
`
	_, err := wgsl.Compile(bad)
	wantCompileError(t, err, lineOf(bad, "fwidth("), "fwidth must only be called from uniform control flow")

	badHelper := `
fn edge(x: f32) -> f32 {
	return fwidth(x);
}
fn shade(uv: vec2f) -> vec4f {
	if (uv.x > 0.5) {
		return vec4f(edge(uv.x), 0.0, 0.0, 1.0);
	}
	return vec4f(0.0, 0.0, 0.0, 1.0);
}
`
	_, err = wgsl.Compile(badHelper)
	wantCompileError(t, err, lineOf(badHelper, "fwidth("), "fwidth must only be called from uniform control flow, and shade reaches it through edge")

	for name, src := range map[string]string{
		"uniform branch": `
struct Uniforms { flag: f32 }
fn shade(uv: vec2f) -> vec4f {
	if (uniforms.flag > 0.0) {
		return vec4f(fwidth(uv.x), 0.0, 0.0, 1.0);
	}
	return vec4f(0.0, 0.0, 0.0, 1.0);
}
`,
		"nsh.time branch": `
fn shade(uv: vec2f) -> vec4f {
	if (nsh.time > 1.0) {
		return vec4f(dpdx(uv.x), 0.0, 0.0, 1.0);
	}
	return vec4f(0.0, 0.0, 0.0, 1.0);
}
`,
		"sample_content in non-uniform branch": `
fn shade(uv: vec2f) -> vec4f {
	if (uv.x > 0.5) {
		return sample_content(uv);
	}
	return vec4f(0.0, 0.0, 0.0, 1.0);
}
`,
	} {
		t.Run("accept/"+name, func(t *testing.T) {
			if _, err := wgsl.Compile(src); err != nil {
				t.Fatalf("Compile(%s): %v", name, err)
			}
		})
	}
}
