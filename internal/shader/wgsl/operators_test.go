package wgsl_test

import (
	"fmt"
	"math"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/nsgo-dev/nsgo/internal/shader/wgsl"
	"github.com/nsgo-dev/nsgo/internal/shaderir"
	"github.com/nsgo-dev/nsgo/internal/shaderir/glsl"
	"github.com/nsgo-dev/nsgo/internal/shaderir/hlsl"
	"github.com/nsgo-dev/nsgo/internal/shaderir/msl"
	irwgsl "github.com/nsgo-dev/nsgo/internal/shaderir/wgsl"
)

// operatorSource returns a compute shader whose line 3 is stmt, with numbers i, j and k and bools x, y and z.
func operatorSource(stmt string) string {
	return "@compute @workgroup_size(1) fn main(@builtin(workgroup_id) id: vec3<u32>) {\nlet i = id.x; let j = id.y; let k = id.z; let x = i == 1u; let y = j == 1u; let z = k == 1u;\n" + stmt + "\n}\nfn both(x: bool, y: bool) -> bool { return x == y; }\n"
}

// Two binary operators stand beside each other without parentheses only where WGSL's grammar lets them (#6799). allowed was compared with Chromium's compiler for every pair.
func TestOperatorPairsNeedParentheses(t *testing.T) {
	ops := strings.Fields("|| && | ^ & == != < <= > >= << >> + - * / %")
	arithmetic, relational := strings.Fields("+ - * / %"), strings.Fields("== != < <= > >=")
	allowed := map[string]bool{"|| ||": true, "&& &&": true, "| |": true, "^ ^": true, "& &": true}
	for _, a := range arithmetic {
		for _, b := range arithmetic {
			allowed[a+" "+b] = true
		}
		for _, b := range append([]string{"||", "&&"}, relational...) {
			allowed[a+" "+b], allowed[b+" "+a] = true, true
		}
	}
	for _, a := range append([]string{"||", "&&"}, "<<", ">>") {
		for _, b := range append(relational, "<<", ">>") {
			shiftA, shiftB := a == "<<" || a == ">>", b == "<<" || b == ">>"
			if !shiftA || !shiftB {
				allowed[a+" "+b], allowed[b+" "+a] = true, true
			}
		}
	}
	for _, a := range ops {
		for _, b := range ops {
			_, err := wgsl.CompilePipeline(operatorSource(fmt.Sprintf("_ = 1u %s j %s k;", a, b)))
			mixed := err != nil && strings.Contains(err.Error(), "without parentheses")
			if pair := a + " " + b; mixed == allowed[pair] {
				t.Errorf("1u %s j %s k: allowed = %v, want %v (%v)", a, b, !mixed, allowed[pair], err)
			} else if mixed && (!strings.Contains(err.Error(), a) || !strings.Contains(err.Error(), b)) {
				t.Errorf("1u %s j %s k: the error does not name both: %v", a, b, err)
			}
		}
	}
}

func TestOperatorErrorsSayWhereAndWhat(t *testing.T) {
	const list = "WGSL reads this < and the > after it as a template list"
	for stmt, want := range map[string]string{
		"_ = x && y || z;":                 "3:12: && and || cannot be mixed without parentheses: add them around the one to evaluate first",
		"_ = x || y && z;":                 "3:12: || and && cannot be mixed",
		"_ = i & 1u == 0u;":                "3:12: & and == cannot be mixed",
		"_ = i + 1u << 2u;":                "3:12: + and << cannot be mixed",
		"_ = i << 1u << 2u;":               "3:13: << cannot follow << without parentheses",
		"_ = i * j + k >> 1u;":             "3:15: + and >> cannot be mixed",
		"_ = both(x, (y && z) || x && y);": "3:27: || and && cannot be mixed",
		"if x && y || z { }":               "3:11: && and || cannot be mixed",
		"_ = i < j > k;":                   "3:11: < and > cannot be mixed",
		"_ = i < j >> k;":                  "3:7: " + list,
		"_ = both(i < j, k > i);":          "3:12: " + list,
		"_ = both(i < j, k >= i) || x;":    "3:12: " + list,
		"_ = both(id.x < j, (k) > i);":     "3:15: " + list,
	} {
		_, err := wgsl.CompilePipeline(operatorSource(stmt))
		if err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%s: error = %v, want %q", stmt, err, want)
		}
	}
	for _, stmt := range []string{
		"_ = (x && y) || z;",
		"_ = x && (y || z);",
		"_ = !x && i + 1u < j * 2u && i == k;",
		"_ = (i & 1u) == 0u;",
		"_ = i & ~j & (1u << k);",
		"_ = (i + 1u) << (2u + k);",
		"_ = 1u < j >> k;",
		"_ = i < (j >> k);",
		"_ = i <= j >> k;",
		"_ = i < j && k > i;",
		"_ = i < j || k > i;",
		"_ = both((i < j), k > i);",
		"_ = both(i < j, (k > i));",
		"_ = both(k > i, i < j);",
		"_ = array<vec2<u32>, 2>(vec2<u32>(i, j), vec2<u32>())[i % 2u].x > j;",
		"for (var a = 0u; a < j; a++) { if a > k { break; } }",
		"var a = i; a <<= j + 1u; a = a >> 1u; a >>= 1u;",
		"var a = array<vec2<u32>, 2>(); a[i].x = 1u; let b: vec2<u32>= a[0]; _ = i > b.x;",
	} {
		if _, err := wgsl.CompilePipeline(operatorSource(stmt)); err != nil {
			t.Errorf("%s: %v", stmt, err)
		}
	}
}

// A loop's start, end and step fit its counter's type, or are errors at their own place.
func TestLoopConstantRange(t *testing.T) {
	for _, c := range []struct {
		loop string
		// at is the constant the error is at, and err what it says: none for a loop that compiles.
		at, err string
	}{
		{"for (var i: i32 = 0; i < 4; i += 5000000000)", "5000000000", "does not fit a i32"},
		{"for (var i = 0; i < 4; i += 99999999999999999999)", "99999999999999999999", "does not fit a i32"},
		{"for (var i: i32 = 0; i < 4; i += 2147483648)", "2147483648", "does not fit a i32"},
		{"for (var i: i32 = 0; i > -4; i -= 2147483648)", "2147483648", "does not fit a i32"},
		{"for (var i: i32 = 2147483648; i < 4; i++)", "2147483648", "does not fit a i32"},
		{"for (var i = 2147483648; i < 4; i++)", "2147483648", "does not fit a i32"},
		{"for (var i: i32 = 0; i < 2147483648; i++)", "2147483648", "does not fit a i32"},
		{"for (var i: u32 = 0; i < 4; i += 4294967296)", "4294967296", "does not fit a u32"},
		{"for (var i: u32 = 4; i > 0; i -= 4294967296)", "4294967296", "does not fit a u32"},
		{"for (var i: u32 = 4; i > 0; i += -1)", "-1", "does not fit a u32"},
		{"for (var i: u32 = 4294967296; i < 4; i++)", "4294967296", "does not fit a u32"},
		{"for (var i: u32 = 0; i < 4294967296; i++)", "4294967296", "does not fit a u32"},
		{"for (var i: i32 = 0; i < 4; i += 1u)", "1u", "cannot use a u32 as a i32"},

		{loop: "for (var i: i32 = -2147483648; i < 2147483647; i += 2147483647)"},
		{loop: "for (var i: i32 = 2147483647; i > -2147483648; i += -2147483648)"},
		{loop: "for (var i: i32 = 2147483647; i > -2147483648; i -= 2147483647)"},
		{loop: "for (var i: i32 = -1; i < 0; i -= -2147483648)"},
		{loop: "for (var i: u32 = 0; i < 4294967295; i += 4294967295)"},
		{loop: "for (var i: u32 = 4294967295; i > 0; i -= 4294967295)"},
		{loop: "for (var i: f32 = 0; i < 4; i += 1)"},
	} {
		_, err := wgsl.Compile("fn shade(uv: vec2f) -> vec4f {\n\tvar s = 0u;\n\t" + c.loop + " { s += u32(i); }\n\treturn vec4f(f32(s));\n}")
		if c.err == "" {
			if err != nil {
				t.Errorf("%s: %v", c.loop, err)
			}
			continue
		}
		at := fmt.Sprintf("3:%d: ", strings.Index(c.loop, c.at)+2)
		if err == nil || !strings.Contains(err.Error(), at) || !strings.Contains(err.Error(), c.err) {
			t.Errorf("%s: %v, want an error at %sit %s", c.loop, err, at, c.err)
		}
	}
}

// A loop's counter hides a constant of its name from the loop's own step, which then is not constant.
func TestLoopStepReadsItsCounter(t *testing.T) {
	prog, err := wgsl.CompilePipeline(`const i = 2;
const n = 3;
@group(0) @binding(0) var<storage, read_write> out: array<u32>;
@compute @workgroup_size(1)
fn cs_main() {
	for (var i = 1; i < 100; i += i) { out[i] = 1u; }
	for (var k = 1; k < 100; k += i + n) { out[k] = 1u; }
}`)
	if err != nil {
		t.Fatal(err)
	}
	var deltas []string
	var walk func(b *shaderir.Block)
	walk = func(b *shaderir.Block) {
		for _, s := range b.Stmts {
			if s.Type == shaderir.For && !s.IsForeverLoop() {
				deltas = append(deltas, s.ForDelta.String())
			}
			for _, b := range s.Blocks {
				walk(b)
			}
		}
	}
	walk(prog.IR.ComputeFunc.Block)
	if want := []string{"5"}; !slices.Equal(deltas, want) {
		t.Errorf("loops of a constant step have the steps %v, want %v", deltas, want)
	}
}

// Every language's pipeline gets a loop's constants as literals its counter's type holds: a u32 steps down by the u32 that wraps to it, and the least i32, whose digits alone no i32 holds, still compiles as WGSL.
func TestPipelineLoopLiterals(t *testing.T) {
	prog, err := wgsl.CompilePipeline(`@group(0) @binding(0) var<storage, read_write> out: array<u32>;
@compute @workgroup_size(1)
fn cs_main() {
	for (var i = 4u; i > 0u; i--) { out[i] = i; }
	for (var i = 4u; i > 0u; i -= 4294967295u) { out[i] = i; }
	for (var i: i32 = -2147483648; i < 2147483647; i += 2147483647) { out[0] = u32(i); }
	for (var i: i32 = 2147483647; i > 0; i += -2147483648) { out[0] = u32(i); }
	for (var i: i32 = -1; i < 0; i -= -2147483648) { out[0] = u32(i); }
}`)
	if err != nil {
		t.Fatal(err)
	}
	written := map[string]string{}
	mslOut, err := msl.CompilePipeline(prog.IR)
	if err != nil {
		t.Fatal(err)
	}
	written["MSL"] = mslOut.Source
	hlslOut, err := hlsl.CompilePipeline(prog.IR)
	if err != nil {
		t.Fatal(err)
	}
	written["HLSL"] = hlslOut.ComputeSource
	glslOut, err := glsl.CompilePipeline(prog.IR, glsl.GLSLVersionES310)
	if err != nil {
		t.Fatal(err)
	}
	written["GLSL"] = glslOut.ComputeSource
	wgslOut, err := irwgsl.CompilePipeline(prog.IR)
	if err != nil {
		t.Fatal(err)
	}
	written["WGSL"] = wgslOut
	if _, err := wgsl.CompilePipeline(wgslOut); err != nil {
		t.Errorf("the WGSL written does not compile: %v\n%s", err, wgslOut)
	}
	for language, source := range written {
		for _, want := range []string{" + 4294967295u) {", " + 1u) {"} {
			if language != "WGSL" {
				want = strings.Replace(want, "+", "+=", 1)
			}
			if !strings.Contains(source, want) {
				t.Errorf("%s has no %q:\n%s", language, want, source)
			}
		}
		for _, number := range regexp.MustCompile(`\b\d+`).FindAllString(source, -1) {
			if v, err := strconv.ParseUint(number, 10, 64); err != nil || v > math.MaxUint32 {
				t.Errorf("%s holds %s, which no 32-bit integer does:\n%s", language, number, source)
			}
		}
	}
}
