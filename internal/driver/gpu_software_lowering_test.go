package driver

import (
	"fmt"
	"strings"
	"testing"

	"github.com/nsgo-dev/nsgo/internal/shader/wgsl"
)

// softBuiltinFragments returns a fragment shader for every function and operator, each on varyings that hold random numbers.
func softBuiltinFragments() map[string]string {
	const head = `
struct In {
	@builtin(position) pos: vec4<f32>,
	@location(0) a: vec4<f32>,
	@location(1) b: vec4<f32>,
	@location(2) c: vec4<f32>,
	@location(3) @interpolate(flat) i: vec4<i32>,
	@location(4) @interpolate(flat) j: vec4<i32>,
	@location(5) @interpolate(flat) u: vec4<u32>,
	@location(6) @interpolate(flat) v: vec4<u32>,
}
@fragment
fn fs_main(in: In, @builtin(front_facing) front: bool) -> @location(0) vec4<f32> {
	let a = in.a; let b = in.b; let c = in.c; let i = in.i; let j = in.j; let u = in.u; let v = in.v;
	let m = mat4x4<f32>(a, b, c, a.wzyx);
	let m3 = mat3x3<f32>(a.xyz, b.xyz, c.xyz);
	let m2 = mat2x2<f32>(a.xy, b.xy);
	let m32 = mat3x2<f32>(a.xy, b.xy, c.xy);
	let m23 = mat2x3<f32>(a.xyz, b.xyz);
	return `
	out := map[string]string{}
	add := func(e string) { out[e] = head + e + ";\n}\n" }
	for f := range strings.FieldsSeq("sin cos tan asin acos atan exp exp2 log log2 sinh cosh tanh sqrt inverseSqrt abs sign floor ceil fract trunc round normalize saturate radians degrees") {
		add(f + "(a)")
		add(fmt.Sprintf("vec4<f32>(%s(a.xyz), %s(b.xy).y)", f, f))
	}
	for f := range strings.FieldsSeq("min max pow step atan2 reflect") {
		add(f + "(a, b)")
	}
	for f := range strings.FieldsSeq("clamp mix smoothstep fma faceForward") {
		add(f + "(a, b, c)")
	}
	add("mix(a, b, c.x)")
	add("refract(a, b, c.x)")
	add("vec4<f32>(cross(a.xyz, b.xyz), dot(a, b))")
	add("vec4<f32>(length(a), distance(a.xyz, b.xyz), dot(a.xyz, c.xyz), dot(b.xy, c.xy))")
	add("vec4<f32>(determinant(m), determinant(m3), determinant(m2), f32(front))")
	add("transpose(m) * c")
	for _, e := range []string{"m * b", "b * m", "(m * m) * c", "m[1] + m[3] * a.x", "vec4<f32>(m3 * b.xyz, a.x)", "vec4<f32>(a.xyz * m3, a.x)", "vec4<f32>(m32 * a.xyz, m23[1].xy)", "vec4<f32>(m23 * c.xy, 1.0)", "vec4<f32>((m3 * m3)[2], m2[1].x)", "vec4<f32>((m32 * m23)[1], transpose(m23)[2])", "(m * c.x)[2]", "vec4<f32>(a.wzy.y, b.zyx[v.x % 3u], a.yzw.zx)", "(m + m * c.x)[2] - (m - transpose(m))[1]", "vec4<f32>((m32 + m32)[2], (m23 - m23 * a.x)[1].yz)"} {
		add(e)
	}
	for op := range strings.FieldsSeq("+ - * /") {
		add("a " + op + " b")
		add("a " + op + " b.x")
		add("2.5 " + op + " a")
	}
	add("a * b + c")
	add("-a * b - c * a")
	for op := range strings.FieldsSeq("+ - * / % & | ^") {
		add("bitcast<vec4<f32>>(i " + op + " j) * 0.0 + vec4<f32>(i " + op + " j)")
		add("vec4<f32>(u " + op + " v)")
		if !strings.Contains("&|^", op) {
			add("vec4<f32>(u " + op + " v.x)")
		}
	}
	for op := range strings.FieldsSeq("<< >>") {
		add("vec4<f32>(i " + op + " (v & vec4<u32>(31u)))")
		add("vec4<f32>(u " + op + " (v & vec4<u32>(31u)))")
	}
	for op := range strings.FieldsSeq("< <= > >= == !=") {
		add(fmt.Sprintf("vec4<f32>(f32(a.x %s b.x), f32(i.x %s j.x), f32(u.x %s v.x), select(1.0, 2.0, a.y %s 0.0))", op, op, op, op))
		add(fmt.Sprintf("select(a, b, c %s a)", op))
	}
	for f := range strings.FieldsSeq("min max") {
		add(fmt.Sprintf("vec4<f32>(%s(i, j)) + vec4<f32>(%s(u, v))", f, f))
	}
	add("vec4<f32>(clamp(i, j, i.wzyx)) + vec4<f32>(clamp(u, v, u.wzyx)) + vec4<f32>(abs(i)) + vec4<f32>(sign(j)) + vec4<f32>(~i) + vec4<f32>(~u) + vec4<f32>(-i)")
	add("vec4<f32>(vec4<i32>(a)) + vec4<f32>(vec4<u32>(b)) + vec4<f32>(vec4<i32>(u)) + vec4<f32>(vec4<u32>(i))")
	for f := range strings.FieldsSeq("countOneBits countLeadingZeros countTrailingZeros reverseBits firstLeadingBit firstTrailingBit") {
		add(fmt.Sprintf("vec4<f32>(%s(i)) + vec4<f32>(%s(u))", f, f))
	}
	for f := range strings.FieldsSeq("dpdx dpdy fwidth dpdxCoarse dpdyCoarse fwidthCoarse dpdxFine dpdyFine fwidthFine") {
		add(f + "(a * b)")
	}
	add("select(a, b, (front && a.x > 0.0) || b.x > 0.0)")
	add("vec4<f32>(a[u.x & 3u], m[u.y & 3u][v.x & 3u], f32(all(a < b)), f32(any(a < b)))")
	return out
}

// softFlowShaders are shaders whose invocations take different paths.
var softFlowShaders = map[string]string{
	"loops and early returns": `
struct Node { at: vec2<f32>, next: u32, list: array<f32, 3> }
@group(0) @binding(0) var<storage, read> nodes: array<Node>;
var<private> visited: i32;
fn find(p: vec2<f32>, limit: i32) -> Node {
	var n = nodes[0];
	for (var i = 0; i < limit; i++) {
		visited++;
		if (distance(n.at, p) < 1.0) { return n; }
		if (n.next > 6u) { break; }
		n = nodes[n.next];
		if (n.at.x < -3.0) { continue; }
		n.list[u32(i) % 3u] += f32(i);
	}
	n.list[2] = -1.0;
	return n;
}
@fragment
fn fs_main(@location(0) p: vec2<f32>, @location(1) @interpolate(flat) n: i32) -> @location(0) vec4<f32> {
	var r = find(p, clamp(n, 0, 9));
	var sum = 0.0;
	var k = 0;
	while (k < n && k < 20) {
		k++;
		if (k % 2 == 0) { continue; }
		for (var j = k; j > 0; j -= 2) { sum += r.list[j % 3] * p.x; if (sum > 9.0) { break; } }
	}
	loop { k--; if (k < -2) { break; } continuing { sum -= 0.25; } }
	if (sum < -20.0) { discard; }
	switch (k & 3) { case 0: { sum += 1.0; } case 1, 2: { sum *= 2.0; } default: { sum = -sum; } }
	return vec4<f32>(r.at, sum, f32(visited));
}`,
	"pointers and swaps": `
struct S { a: vec3<f32>, m: mat3x3<f32>, v: array<vec2<f32>, 4> }
fn swap(x: ptr<function, f32>, y: ptr<function, f32>) { let t = *x; *x = *y; *y = t; }
fn turn(s: ptr<function, S>, k: i32) { (*s).a = (*s).m * (*s).a; if (k > 2) { return; } (*s).v[k & 3].y = (*s).a.x; (*s).m[1].z = 4.0; }
@fragment
fn fs_main(@location(0) p: vec4<f32>, @location(1) @interpolate(flat) n: i32) -> @location(0) vec4<f32> {
	var x = p.x; var y = p.y; var z = p.z;
	for (var i = 0; i < 5; i++) {
		if (x > y) { swap(&x, &y); }
		let t = z; z = y; y = t;
		if (i == (n & 7)) { break; }
	}
	var s: S;
	s.a = p.xyz; s.m = mat3x3<f32>(p.xyz, p.yzw, p.zwx);
	for (var k = 0; k < 4; k++) { turn(&s, k + (n & 1)); s.v[3 - k].x = s.a.z + f32(k); }
	var last = s;
	s.a = vec3<f32>(0.0);
	return vec4<f32>(x + s.a.x, last.a.y + last.v[n & 3].x, last.v[1].y, z + last.m[n & 1].z);
}`,
	"derivatives beside discarded fragments": `
@group(0) @binding(0) var tex: texture_2d<f32>;
@group(0) @binding(1) var samp: sampler;
@fragment
fn fs_main(@location(0) p: vec4<f32>) -> @location(0) vec4<f32> {
	let first = textureSample(tex, samp, p.xy);
	let d = vec2<f32>(dpdx(p.z), dpdyCoarse(p.w));
	if (p.x < -1.0) { discard; }
	var c = first;
	if (p.y > 0.5) { c = textureSampleLevel(tex, samp, p.yx, p.z); } else { c *= textureSampleGrad(tex, samp, p.zw, p.xy, p.wz); }
	return c + vec4<f32>(d, fwidth(p.xy));
}`,
	"derivatives on paths that the draw picks": `
struct Grid { size: vec2<f32>, lines: u32, style: i32, scales: array<vec4<f32>, 4> }
@group(0) @binding(0) var tex: texture_2d<f32>;
@group(0) @binding(1) var samp: sampler;
@group(0) @binding(2) var<uniform> grid: Grid;
fn line(p: vec2<f32>, size: f32, style: i32) -> f32 {
	if (size < 0.25) { return p.x; }
	let w = fwidth(p * size);
	if (style > 4) { return w.y; }
	return dpdx(w.y * p.x) + w.x;
}
@fragment
fn fs_main(@builtin(position) pos: vec4<f32>, @location(0) p: vec4<f32>, @builtin(front_facing) front: bool) -> @location(0) vec4<f32> {
	var c = vec4<f32>(0.0, 0.0, pos.x, select(0.0, 1.0, front));
	var size = grid.size.x;
	if (grid.style > 0) { size = grid.size.y; }
	if (size > 0.0) {
		c.x = line(p.xy, size, grid.style);
		_ = dpdy(p.y);
	} else if (grid.size.x > -1.0) {
		c.y = dpdyFine(p.x);
	}
	if (p.w > 1.5) { discard; }
	for (var i = 0u; i < grid.lines % 9u; i++) {
		let scale = grid.scales[i & 3u];
		c.x += dpdx(p.z * f32(i));
		if (scale.x < 0.0) { continue; }
		c += textureSample(tex, samp, p.xy * scale.yz) * line(p.zw, scale.w, grid.style);
		if (scale.y > 2.0) { break; }
	}
	if (p.x > c.x) { c.x = p.y; }
	if (grid.style < -3) { return c; }
	return c + vec4<f32>(dpdxCoarse(c.xy), textureSampleBias(tex, samp, p.yz, p.x).xy);
}`,
	"storage writes": `
struct Cell { count: atomic<u32>, low: atomic<i32>, data: vec3<f32>, flags: vec2<u32> }
@group(0) @binding(0) var<storage, read_write> cells: array<Cell>;
@group(0) @binding(1) var<storage, read_write> out: array<vec4<f32>, 12>;
var<workgroup> tally: array<u32, 4>;
@compute @workgroup_size(4, 3)
fn main(@builtin(global_invocation_id) id: vec3<u32>, @builtin(local_invocation_index) at: u32, @builtin(num_workgroups) n: vec3<u32>) {
	let old = atomicAdd(&cells[at % 9u].count, id.x + 1u);
	let low = atomicMin(&cells[at % 7u].low, i32(id.y) - 3);
	let swap = atomicCompareExchangeWeak(&cells[old % 7u].count, old, 5u);
	tally[at & 3u] += n.x;
	cells[at % 5u].data.y = f32(old) * 0.5;
	cells[at % 5u].data.z += f32(low);
	cells[at % 5u].data.x += f32(tally[3]);
	cells[id.y].flags[at & 1u] |= select(old, swap.old_value, swap.exchanged);
	if (at > 9u) { return; }
	out[at] = vec4<f32>(cells[at % 5u].data, f32(arrayLength(&cells)));
	for (var i = 0u; i < at; i++) { out[i % 12u].w += out[(i + at) % 12u].x; }
}`,
}

// TestCompiledLanguageMatchesTreeWalker compares every builtin function and operator, and shaders whose invocations part, on random inputs.
func TestCompiledLanguageMatchesTreeWalker(t *testing.T) {
	check := func(name, src string, seeds int) {
		p, err := wgsl.CompilePipeline(src)
		if err != nil {
			t.Errorf("%s: %v", name, err)
			return
		}
		for _, why := range compareSoftStages(t, name, p.IR, seeds) {
			t.Errorf("%s: left to the tree walker: %s", name, why)
		}
	}
	for name, src := range softBuiltinFragments() {
		check(name, src, 12)
	}
	for name, src := range softFlowShaders {
		check(name, src, 60)
	}
}
