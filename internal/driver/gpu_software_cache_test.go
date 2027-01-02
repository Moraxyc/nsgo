package driver

import (
	"bytes"
	"strings"
	"sync"
	"testing"

	"github.com/nsgo-dev/nsgo/internal/shader/wgsl"
	"github.com/nsgo-dev/nsgo/internal/shaderir"
)

// TestSoftwareDevicesShareCompiledStages draws the same shaders, compiled from WGSL for each, on several devices at once: each stage is compiled once and every device draws the same pixels.
func TestSoftwareDevicesShareCompiledStages(t *testing.T) {
	devs := make([]*GPUSoftwareDevice, 6)
	var wg sync.WaitGroup
	for i := range devs {
		dev, frame := softPBRScene(t, 48, 56)
		t.Cleanup(dev.Close)
		devs[i] = dev
		wg.Go(func() {
			for range 2 {
				if _, err := dev.Submit(frame); err != nil {
					t.Error(err)
				}
			}
		})
	}
	wg.Wait()
	for _, id := range []GPUID{13, 14} {
		for _, kind := range []softStageKind{softVertex, softFragment} {
			want := devs[0].pipelines[id].prog.stages[kind].of.Load()
			if devs[0].pipelines[id].combined.FragmentFunc.Block == nil && kind == softFragment {
				continue
			}
			if want == nil || want.st == nil {
				t.Fatalf("pipeline %d has no compiled stage %d", id, kind)
			}
			for i, dev := range devs {
				if got := dev.pipelines[id].prog.stages[kind].of.Load(); got != want {
					t.Errorf("device %d compiled stage %d of pipeline %d again", i, kind, id)
				}
			}
		}
	}
	for i, dev := range devs {
		if !bytes.Equal(dev.colorBuf, devs[0].colorBuf) {
			t.Errorf("device %d drew other pixels", i)
		}
	}
}

// TestSoftwarePipelinesDropDeadCode checks that a pipeline whose constants turn a part of its shader off runs the very stage of one without that part.
func TestSoftwarePipelinesDropDeadCode(t *testing.T) {
	const lit = fullscreenVS + `
const WAVES = false;
@group(0) @binding(0) var<storage, read_write> out: array<f32>;
fn waves(x: f32) -> f32 { return sin(x * 3.0) + dpdx(x); }
@fragment fn fs_main(@builtin(position) pos: vec4<f32>) -> @location(0) vec4<f32> {
	var c = pos.x / 16.0;
	if (WAVES) { c += waves(pos.y); }
	return vec4<f32>(c, c, c, 1.0);
}
@compute @workgroup_size(4) fn cs_main(@builtin(global_invocation_id) id: vec3<u32>) {
	var c = f32(id.x);
	if (WAVES) { c += sin(c * 3.0); }
	out[id.x] = c;
}`
	plain := strings.NewReplacer("	if (WAVES) { c += waves(pos.y); }\n", "", "	if (WAVES) { c += sin(c * 3.0); }\n", "").Replace(lit)
	stages := func(src string) (fragment, compute *softCompiled) {
		t.Helper()
		dev, frame := fullscreenDraw(t, src, 16, 16)
		p, err := wgsl.CompilePipeline(src)
		if err != nil {
			t.Fatal(err)
		}
		frame.Ops = []GPUResourceOp{{Kind: GPUOpCreateComputePipeline, ID: 2, ComputePipeline: &GPUComputePipelineDesc{Compute: GPUShaderStage{IR: p.IR, EntryPoint: "cs_main"}}}}
		if _, err := dev.Submit(frame); err != nil {
			t.Fatal(err)
		}
		draw, comp := dev.pipelines[1], dev.computePipelines[2]
		if draw.prog.derivatives {
			t.Error("derivatives that nothing reaches still make the stage run in quads")
		}
		return draw.prog.compile(draw.combined, softFragment), comp.prog.compile(comp.desc.Compute.IR, softCompute)
	}
	fragment, compute := stages(lit)
	wantFragment, wantCompute := stages(plain)
	if fragment.st == nil || fragment != wantFragment {
		t.Error("the fragment stage is another than without the dead code")
	}
	if compute.st == nil || compute != wantCompute {
		t.Error("the compute stage is another than without the dead code")
	}
}

// TestSoftStageCacheTellsStagesApart checks that programs share a stage exactly when nothing that the compiler reads for it differs.
func TestSoftStageCacheTellsStagesApart(t *testing.T) {
	const src = `
struct U { a: vec4<f32>, b: array<vec4<f32>, 4> }
@group(0) @binding(0) var<uniform> u: U;
@group(0) @binding(1) var tex: texture_2d<f32>;
@group(0) @binding(2) var samp: sampler;
@group(0) @binding(4) var<storage, read_write> notes: array<f32>;
var<private> seen: f32 = 2.0;
struct V { @builtin(position) pos: vec4<f32>, @location(0) uv: vec2<f32> }
fn half(x: f32) -> f32 { seen += 1.0; return x * 0.5; }
fn place(p: vec3<f32>) -> vec4<f32> { return u.a * vec4<f32>(p, 1.0); }
@vertex fn vs_main(@location(0) p: vec3<f32>) -> V { return V(place(p), p.xy); }
@fragment fn fs_main(v: V) -> @location(0) vec4<f32> {
	var c = textureSample(tex, samp, v.uv);
	for (var i = 0; i < 4; i++) { c += u.b[i] * half(v.uv.x); }
	return c * seen;
}`
	c := softStageCache{stages: map[[32]byte]*softCompiled{}, max: 1 << 20}
	get := func(src string, kind softStageKind) *softCompiled {
		t.Helper()
		p, err := wgsl.CompilePipeline(src)
		if err != nil {
			t.Fatal(err)
		}
		return c.get(stageIR(p.IR, kind), newSoftProgram(p.IR), kind)
	}
	vertex, fragment := get(src, softVertex), get(src, softFragment)
	if vertex == fragment {
		t.Error("a program's stages are one")
	}
	for _, change := range []struct {
		old, new         string
		vertex, fragment bool
	}{
		{"x * 0.5", "x * 0.5", true, true},
		{"fs_main", "shade", true, true},
		{"x * 0.5", "x * 0.25", true, false},
		{"x * 0.5", "x + 0.5", true, false},
		{"i < 4", "i < 3", true, false},
		{"i < 4", "i <= 4", true, false},
		{"v.uv);", "v.uv.yx);", true, false},
		{"@location(0) uv", "@location(0) @interpolate(linear) uv", true, false},
		{"textureSample(tex, samp, v.uv)", "textureSampleLevel(tex, samp, v.uv, 1.0)", false, false},
		{"(p, 1.0)", "(p, 2.0)", false, true},
		{"@location(0) p: vec3<f32>", "@location(0) p: vec3<f32>, @location(1) q: f32", false, true},
		{"array<vec4<f32>, 4>", "array<vec4<f32>, 5>", false, false},
		{"a: vec4<f32>, b: array<vec4<f32>, 4>", "b: array<vec4<f32>, 4>, a: vec4<f32>", false, false},
		{"seen: f32 = 2.0", "seen: f32 = 3.0", false, false},
		{"@binding(1)", "@binding(3)", false, false},
		{"return c * seen", "notes[0] = 1.0; return c * seen", true, false},
	} {
		if !strings.Contains(src, change.old) {
			t.Fatalf("%q is not in the source", change.old)
		}
		changed := strings.Replace(src, change.old, change.new, 1)
		if got := get(changed, softVertex) == vertex; got != change.vertex {
			t.Errorf("with %q for %q, the vertex stage is shared: %v, want %v", change.new, change.old, got, change.vertex)
		}
		if got := get(changed, softFragment) == fragment; got != change.fragment {
			t.Errorf("with %q for %q, the fragment stage is shared: %v, want %v", change.new, change.old, got, change.fragment)
		}
	}
}

// TestSoftStageCacheIsBounded fills a small cache: it drops what no pipeline asked for the longest.
func TestSoftStageCacheIsBounded(t *testing.T) {
	c := softStageCache{stages: map[[32]byte]*softCompiled{}, max: 10 << 10}
	stage := func(i int) *softCompiled {
		return c.get(&shaderir.Program{ComputeFunc: shaderir.ComputeFunc{WorkgroupSize: [3]uint32{uint32(i)}}}, &softProgram{}, softCompute)
	}
	first := stage(0)
	for i := 1; i < 9; i++ {
		stage(i)
	}
	if stage(0) != first {
		t.Fatal("dropped a stage that fits")
	}
	second := stage(1)
	c.add(second, &softStage{code: make([]softIns, 100), lanes: softLanes})
	for i := 9; i < 12; i++ {
		stage(i)
	}
	if c.bytes > c.max || len(c.stages) > 10 {
		t.Errorf("keeps %d bytes of %d stages, over %d", c.bytes, len(c.stages), c.max)
	}
	if stage(0) != first || stage(1) != second {
		t.Error("dropped the stages asked for last")
	}
	// A new stage stays when it has to make room for itself, and so does one that grows, though others were asked for later.
	for i := 12; i < 24; i++ {
		if got := stage(i); stage(i) != got {
			t.Fatalf("dropped new stage %d with %d of %d bytes in use", i, c.bytes, c.max)
		}
	}
	old := stage(23)
	stage(24)
	c.add(old, &softStage{code: make([]softIns, 100)})
	if c.stages[old.key] != old {
		t.Error("dropped the stage that grew")
	}
	second = stage(25)
	kept := len(c.stages) - 1
	// A stage too large for the cache leaves it, alone, and no longer counts.
	c.add(second, &softStage{code: make([]softIns, 1000)})
	c.add(second, &softStage{code: make([]softIns, 1000)})
	if len(c.stages) != kept {
		t.Errorf("keeps %d stages beside one too large, want %d", len(c.stages), kept)
	}
	sum := 0
	for _, s := range c.stages {
		sum += s.bytes
	}
	if c.bytes > c.max || c.bytes != sum {
		t.Errorf("counts %d bytes, holds %d of at most %d", c.bytes, sum, c.max)
	}
}
