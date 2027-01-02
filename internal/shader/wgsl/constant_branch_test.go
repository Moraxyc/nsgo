package wgsl_test

import (
	"fmt"
	"strings"
	"testing"

	"github.com/nsgo-dev/nsgo/internal/shader/wgsl"
	"github.com/nsgo-dev/nsgo/internal/shaderir"
	"github.com/nsgo-dev/nsgo/internal/shaderir/glsl"
	"github.com/nsgo-dev/nsgo/internal/shaderir/hlsl"
	"github.com/nsgo-dev/nsgo/internal/shaderir/msl"
	"github.com/nsgo-dev/nsgo/internal/shaderir/spirv"
	irwgsl "github.com/nsgo-dev/nsgo/internal/shaderir/wgsl"
)

const constantBranchHead = `
const F: bool = false;
const T: bool = true;
@group(0) @binding(0) var<storage, read_write> out: array<f32>;

fn heavy(x: f32) -> f32 {
	return sin(x) * cos(x);
}

fn touch(i: i32) -> bool {
	out[i] += 1.0;
	return out[i] > 0.5;
}
`

func constantBranchIR(t *testing.T, body string) *shaderir.Program {
	t.Helper()
	p, err := wgsl.CompilePipeline(constantBranchHead + "@compute @workgroup_size(1)\nfn main() {\n" + body + "\n}\n")
	if err != nil {
		t.Fatalf("CompilePipeline: %v", err)
	}
	return p.IR
}

// writeAll returns what each language's writer makes of p, the SPIR-V as its words.
func writeAll(t *testing.T, p *shaderir.Program) map[string]string {
	t.Helper()
	out := map[string]string{}
	m, err := msl.CompilePipeline(p)
	if err != nil {
		t.Fatalf("msl: %v", err)
	}
	out["msl"] = m.Source
	h, err := hlsl.CompilePipeline(p)
	if err != nil {
		t.Fatalf("hlsl: %v", err)
	}
	out["hlsl"] = h.ComputeSource
	g, err := glsl.CompilePipeline(p, glsl.GLSLVersion430)
	if err != nil {
		t.Fatalf("glsl: %v", err)
	}
	out["glsl"] = g.ComputeSource
	w, err := irwgsl.CompilePipeline(p)
	if err != nil {
		t.Fatalf("wgsl: %v", err)
	}
	out["wgsl"] = w
	s, err := spirv.CompileCompute(p)
	if err != nil {
		t.Fatalf("spirv: %v", err)
	}
	out["spirv"] = fmt.Sprint(s.Words)
	return out
}

// Every writer must make the same of a shader whose constants rule code out as of the one written without that code (#7785).
func TestPipelineConstantBranchesAreDropped(t *testing.T) {
	for _, tc := range []struct{ name, body, want string }{
		{"if", "out[0] = 1.0; if (F) { out[0] = heavy(out[0]); }", "out[0] = 1.0;"},
		{"not", "out[0] = 1.0; if (!T) { out[0] = heavy(out[0]); }", "out[0] = 1.0;"},
		{"and with a call", "out[0] = 1.0; if (F && heavy(out[0]) > 0.5) { out[1] = 2.0; }", "out[0] = 1.0;"},
		{"or with a call", "if (T || heavy(out[0]) > 0.5) { out[1] = 2.0; } else { out[1] = heavy(1.0); }", "out[1] = 2.0;"},
		{"constant left of a run-time side", "if (T && out[0] > 0.5) { out[1] = 2.0; }", "if (out[0] > 0.5) { out[1] = 2.0; }"},
		{"constant right of a run-time side", "if (out[0] > 0.5 || F) { out[1] = 2.0; }", "if (out[0] > 0.5) { out[1] = 2.0; }"},
		{"run-time left of a deciding constant", "out[0] = 1.0; if (out[0] > 0.5 && F) { out[1] = heavy(1.0); }", "out[0] = 1.0;"},
		{"in an expression", "out[0] = select(1.0, 2.0, out[1] > 0.5 && T);", "out[0] = select(1.0, 2.0, out[1] > 0.5);"},
		{"else if", "if (F) { out[0] = heavy(1.0); } else if (T) { out[0] = 3.0; } else { out[0] = heavy(2.0); }", "out[0] = 3.0;"},
		{"a taken side that returns", "if (T) { out[0] = 1.0; return; } out[0] = heavy(out[0]);", "out[0] = 1.0; return;"},
		{"in a loop", "for (var i = 0; i < 4; i++) { if (F) { out[i] = heavy(1.0); } out[i] = 2.0; }", "for (var i = 0; i < 4; i++) { out[i] = 2.0; }"},
		{"a taken break", "for (var i = 0; i < 4; i++) { out[i] = 1.0; if (T) { break; } out[i] = heavy(2.0); }", "for (var i = 0; i < 4; i++) { out[i] = 1.0; break; }"},
		{"switch", "switch (2) { case 1: { out[0] = heavy(1.0); } case 2: { out[0] = 2.0; } default: { out[0] = heavy(3.0); } }", "out[0] = 2.0;"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ir := constantBranchIR(t, tc.body)
			got, want := writeAll(t, ir), writeAll(t, constantBranchIR(t, tc.want))
			for lang := range want {
				if got[lang] != want[lang] {
					t.Errorf("%s:\n%s\nwant what this writes: %s\n%s", lang, got[lang], tc.want, want[lang])
				}
			}
			if live := ir.WithoutDeadCode(); len(live.Funcs) != 0 {
				t.Errorf("%d functions are left, want none", len(live.Funcs))
			}
		})
	}
}

func TestPipelineConstantBranchesKeepEffects(t *testing.T) {
	for _, tc := range []struct {
		name, body string
		touches    bool
	}{
		{"a && false", "if (touch(0) && F) { out[1] = heavy(1.0); }", true},
		{"a || true", "if (touch(0) || T) { out[1] = 1.0; } else { out[1] = heavy(1.0); }", true},
		{"a && true", "if (touch(0) && T) { out[1] = 1.0; }", true},
		{"true && a", "if (T && touch(0)) { out[1] = 1.0; }", true},
		{"false || a", "let hit = F || touch(0); if (hit) { out[1] = 1.0; }", true},
		{"false && a", "if (F && touch(0)) { out[1] = heavy(1.0); }", false},
		{"true || a", "if (T || touch(0)) { out[1] = 1.0; }", false},
		{"b && false && a", "if (out[0] > 0.5 && F && touch(0)) { out[1] = 1.0; }", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			live := constantBranchIR(t, tc.body).WithoutDeadCode()
			want := 0
			if tc.touches {
				want = 1
			}
			if len(live.Funcs) != want {
				t.Errorf("%d functions are left, want %d", len(live.Funcs), want)
			}
			writeAll(t, live)
		})
	}
}

// The checker is as strict about a side that never runs as about any other, and a run-time operand makes no constant expression.
func TestPipelineConstantBranchesAreChecked(t *testing.T) {
	entry := func(body string) string {
		return constantBranchHead + "@compute @workgroup_size(1)\nfn main() {\n\tlet x = out[0] > 0.5;\n\t" + body + "\n}\n"
	}
	for _, body := range []string{
		"if (F) { out[0] = nothing(1.0); }",
		"if (F) { out[0] = 1u; }",
		"if (F && heavy(1u) > 0.5) { out[1] = 2.0; }",
		"if (F && heavy(1.0)) { out[1] = 2.0; }",
		"const_assert !(F && x);",
		"const_assert T || x;",
		"const_assert T || touch(0);",
	} {
		if _, err := wgsl.CompilePipeline(entry(body)); err == nil {
			t.Errorf("%s compiles, want an error", body)
		}
	}
}

// A pipeline without declared layouts gets them from the bindings its entry points name, and its bind groups hold those of dead code too, so the WGSL for the browser still names them.
func TestPipelineWGSLNamesDeadBindings(t *testing.T) {
	p, err := wgsl.CompilePipeline(`
const F: bool = false;
@group(0) @binding(0) var<uniform> tint: vec4<f32>;
@group(0) @binding(1) var tex: texture_2d<f32>;
@group(0) @binding(2) var samp: sampler;
@group(0) @binding(3) var<uniform> unused: vec4<f32>;

fn textured(uv: vec2<f32>) -> vec4<f32> {
	return textureSampleLevel(tex, samp, uv, 0.0) * tint;
}

@vertex
fn vs_main(@location(0) pos: vec2<f32>) -> @builtin(position) vec4<f32> {
	return vec4<f32>(pos, 0.0, 1.0);
}

@fragment
fn fs_main(@builtin(position) pos: vec4<f32>) -> @location(0) vec4<f32> {
	if (F) {
		return textured(pos.xy);
	}
	return vec4<f32>(1.0);
}
`)
	if err != nil {
		t.Fatalf("CompilePipeline: %v", err)
	}
	src, err := irwgsl.CompilePipeline(p.IR)
	if err != nil {
		t.Fatalf("wgsl: %v", err)
	}
	vertex, fragment, _ := strings.Cut(src, "@fragment")
	for _, want := range []string{"_ = &B0;", "_ = B1;", "_ = B2;"} {
		if !strings.Contains(fragment, want) {
			t.Errorf("the fragment entry point has no %q:\n%s", want, src)
		}
		if strings.Contains(vertex, want) {
			t.Errorf("the vertex entry point, which never named it, has %q:\n%s", want, src)
		}
	}
	if strings.Contains(src, "_ = &B3;") {
		t.Errorf("a binding nothing names is named:\n%s", src)
	}
	if strings.Contains(src, "textureSampleLevel") {
		t.Errorf("the dead branch's function is left:\n%s", src)
	}
	if _, err := wgsl.CompilePipeline(src); err != nil {
		t.Errorf("the WGSL written does not compile: %v\n%s", err, src)
	}
}

// WGSL rejects a loop that nothing ends, so one that only dead code ended keeps a break.
func TestPipelineConstantLoopKeepsAnEnd(t *testing.T) {
	ir := constantBranchIR(t, "if (out[0] > 0.5) { loop { out[0] += 1.0; if (F) { break; } } }")
	src, err := irwgsl.CompilePipeline(ir)
	if err != nil {
		t.Fatalf("wgsl: %v", err)
	}
	if !strings.Contains(src, "break;") {
		t.Errorf("the loop has no end:\n%s", src)
	}
	src, err = irwgsl.CompilePipeline(constantBranchIR(t, "while (true) { out[0] += 1.0; if (out[0] > 3.0) { return; } }"))
	if err != nil {
		t.Fatalf("wgsl: %v", err)
	}
	if strings.Contains(src, "break;") {
		t.Errorf("a loop that a return ends has a break that never runs:\n%s", src)
	}
}
