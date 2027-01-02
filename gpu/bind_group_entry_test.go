package gpu_test

import (
	"image/color"
	"testing"

	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/gpu"
)

// A rejected bind on a group slot the selected entries never read leaves the draw alone, while a selected entry that reads it still skips its draw (#5533).
func TestRejectedUnreadBindGroupDoesNotSkipSelectedEntryDraw(t *testing.T) {
	const shader = `
struct Params {
	color: vec4<f32>,
}

@group(0) @binding(0) var<uniform> g0: Params;
@group(1) @binding(0) var<uniform> g1: Params;

struct VertexIn {
	@location(0) pos: vec4<f32>,
	@location(1) color: vec4<f32>,
}

struct VertexOut {
	@builtin(position) pos: vec4<f32>,
	@location(0) color: vec4<f32>,
}

@vertex
fn vs_main(in: VertexIn) -> VertexOut {
	var out: VertexOut;
	out.pos = in.pos;
	out.color = in.color + g0.color * 0.0 + g1.color * 0.0;
	return out;
}

@fragment
fn fs_main(in: VertexOut) -> @location(0) vec4<f32> {
	return in.color + g0.color * 0.0 + g1.color * 0.0;
}

@vertex
fn vs_shadow(in: VertexIn) -> VertexOut {
	var out: VertexOut;
	out.pos = in.pos;
	out.color = in.color + g0.color * 0.0;
	return out;
}

@fragment
fn fs_shadow(in: VertexOut) -> @location(0) vec4<f32> {
	return in.color + g0.color * 0.0;
}
`
	mod := gpu.MustCompileWGSL(shader)
	f := newBindGroupFixture(t)
	green := color.RGBA{G: 255, A: 255}
	clear := color.RGBA{A: 255}

	shadowExplicit := f.pipeline(t, mod, "shadow explicit", "vs_shadow", "fs_shadow", f.layouts[:1])
	shadowAuto := f.pipeline(t, mod, "shadow auto", "vs_shadow", "fs_shadow", nil)
	mainExplicit := f.pipeline(t, mod, "main explicit", "vs_main", "fs_main", f.layouts)
	mainAuto := f.pipeline(t, mod, "main auto", "vs_main", "fs_main", nil)
	for _, tc := range []struct {
		name string
		pipe *gpu.Pipeline
		bind func(*gpu.RenderPass)
		want color.RGBA
	}{
		{"shadow explicit without rejected bind", shadowExplicit, func(*gpu.RenderPass) {}, green},
		{"shadow explicit with rejected nil group 1", shadowExplicit, func(p *gpu.RenderPass) { p.SetBindGroup(1, nil) }, green},
		{"shadow explicit with closed group 1", shadowExplicit, func(p *gpu.RenderPass) { p.SetBindGroup(1, f.closedGroup) }, green},
		{"shadow auto with rejected nil group 1", shadowAuto, func(p *gpu.RenderPass) { p.SetBindGroup(1, nil) }, green},
		{"main explicit with bound group 1", mainExplicit, func(p *gpu.RenderPass) { p.SetBindGroup(1, f.groups[1]) }, green},
		{"main explicit with rejected nil group 1", mainExplicit, func(p *gpu.RenderPass) { p.SetBindGroup(1, nil) }, clear},
		{"main explicit with closed group 1", mainExplicit, func(p *gpu.RenderPass) { p.SetBindGroup(1, f.closedGroup) }, clear},
		{"main auto with bound group 1", mainAuto, func(p *gpu.RenderPass) { p.SetBindGroup(1, f.groups[1]) }, green},
		{"main auto with rejected nil group 1", mainAuto, func(p *gpu.RenderPass) { p.SetBindGroup(1, nil) }, clear},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := f.draw(t, tc.pipe, tc.bind); got != tc.want {
				t.Fatalf("pixel = %v, want %v", got, tc.want)
			}
		})
	}
}

// The groups an automatic layout requires follow the selected vertex entry, while explicit layouts declare their whole slot count (#5533).
func TestRejectedBindGroupTracksSelectedVertexEntry(t *testing.T) {
	const shader = `
struct Params {
	color: vec4<f32>,
}

@group(0) @binding(0) var<uniform> g0: Params;
@group(1) @binding(0) var<uniform> g1: Params;

struct VertexIn {
	@location(0) pos: vec4<f32>,
	@location(1) color: vec4<f32>,
}

struct VertexOut {
	@builtin(position) pos: vec4<f32>,
	@location(0) color: vec4<f32>,
}

@vertex
fn vs_g0(in: VertexIn) -> VertexOut {
	var out: VertexOut;
	out.pos = in.pos;
	out.color = in.color + g0.color * 0.0;
	return out;
}

@vertex
fn vs_g1(in: VertexIn) -> VertexOut {
	var out: VertexOut;
	out.pos = in.pos;
	out.color = in.color + g1.color * 0.0;
	return out;
}

@fragment
fn fs_main(in: VertexOut) -> @location(0) vec4<f32> {
	return in.color;
}
`
	mod := gpu.MustCompileWGSL(shader)
	f := newBindGroupFixture(t)
	green := color.RGBA{G: 255, A: 255}
	clear := color.RGBA{A: 255}
	g0Only := f.pipeline(t, mod, "vs_g0 explicit one layout", "vs_g0", "fs_main", f.layouts[:1])
	g0BothExplicit := f.pipeline(t, mod, "vs_g0 explicit two layouts", "vs_g0", "fs_main", f.layouts)
	g0Auto := f.pipeline(t, mod, "vs_g0 auto", "vs_g0", "fs_main", nil)
	g1Explicit := f.pipeline(t, mod, "vs_g1 explicit", "vs_g1", "fs_main", f.layouts)
	g1Auto := f.pipeline(t, mod, "vs_g1 auto", "vs_g1", "fs_main", nil)
	for _, tc := range []struct {
		name string
		pipe *gpu.Pipeline
		bind func(*gpu.RenderPass)
		want color.RGBA
	}{
		{"auto vs_g0 ignores rejected group 1", g0Auto, func(p *gpu.RenderPass) { p.SetBindGroup(1, nil) }, green},
		{"auto vs_g1 skips rejected group 1", g1Auto, func(p *gpu.RenderPass) { p.SetBindGroup(1, nil) }, clear},
		{"auto vs_g1 draws with bound group 1", g1Auto, func(p *gpu.RenderPass) { p.SetBindGroup(1, f.groups[1]) }, green},
		{"explicit one layout vs_g0 ignores rejected group 1", g0Only, func(p *gpu.RenderPass) { p.SetBindGroup(1, nil) }, green},
		{"explicit one layout vs_g0 draws with group 1 bound", g0Only, func(p *gpu.RenderPass) { p.SetBindGroup(1, f.groups[1]) }, green},
		{"explicit two layouts vs_g1 skips rejected group 1", g1Explicit, func(p *gpu.RenderPass) { p.SetBindGroup(1, nil) }, clear},
		{"explicit two layouts vs_g1 draws with bound group 1", g1Explicit, func(p *gpu.RenderPass) { p.SetBindGroup(1, f.groups[1]) }, green},
		{"explicit two layouts vs_g0 skips rejected group 1", g0BothExplicit, func(p *gpu.RenderPass) { p.SetBindGroup(1, nil) }, clear},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := f.draw(t, tc.pipe, tc.bind); got != tc.want {
				t.Fatalf("pixel = %v, want %v", got, tc.want)
			}
		})
	}
}

type bindGroupFixture struct {
	sr          *gpu.SoftwareRenderer
	dev         *gpu.Device
	vertices    *gpu.Buffer
	layouts     []*gpu.BindGroupLayout
	groups      []*gpu.BindGroup
	uniforms    []*gpu.Buffer
	closedGroup *gpu.BindGroup
}

func newBindGroupFixture(t *testing.T) *bindGroupFixture {
	t.Helper()
	sr := gpu.NewSoftwareRenderer(8, 8, gpu.FormatUndefined)
	t.Cleanup(func() { sr.Close() })
	dev := sr.Device()
	vertices, err := dev.CreateBuffer(nil, gpu.BufferDesc{Label: "vertices", Usage: gpu.UsageVertex, Data: packFloat32s(
		-1, -1, 0.5, 1, 0, 1, 0, 1,
		1, -1, 0.5, 1, 0, 1, 0, 1,
		1, 1, 0.5, 1, 0, 1, 0, 1,
		-1, -1, 0.5, 1, 0, 1, 0, 1,
		1, 1, 0.5, 1, 0, 1, 0, 1,
		-1, 1, 0.5, 1, 0, 1, 0, 1,
	)})
	if err != nil {
		t.Fatalf("CreateBuffer vertices: %v", err)
	}
	f := &bindGroupFixture{sr: sr, dev: dev, vertices: vertices}
	for i := range 2 {
		layout, err := dev.CreateBindGroupLayout(nil, []gpu.BindGroupLayoutEntry{{
			Binding: 0, Visibility: gpu.StageVertex | gpu.StageFragment, Type: gpu.BindingUniform,
		}})
		if err != nil {
			t.Fatalf("CreateBindGroupLayout %d: %v", i, err)
		}
		uniform, err := dev.CreateBuffer(nil, gpu.BufferDesc{Label: "uniform", Usage: gpu.UsageUniform, Data: packFloat32s(0, 0, 0, 0)})
		if err != nil {
			t.Fatalf("CreateBuffer uniform %d: %v", i, err)
		}
		group, err := dev.CreateBindGroup(nil, layout, []gpu.BindGroupEntry{{Binding: 0, Buffer: uniform}})
		if err != nil {
			t.Fatalf("CreateBindGroup %d: %v", i, err)
		}
		f.layouts = append(f.layouts, layout)
		f.groups = append(f.groups, group)
		f.uniforms = append(f.uniforms, uniform)
	}
	closedGroup, err := dev.CreateBindGroup(nil, f.layouts[1], []gpu.BindGroupEntry{{Binding: 0, Buffer: f.uniforms[1]}})
	if err != nil {
		t.Fatalf("CreateBindGroup closed: %v", err)
	}
	if err := closedGroup.Close(); err != nil {
		t.Fatal(err)
	}
	f.closedGroup = closedGroup
	return f
}

func (f *bindGroupFixture) pipeline(t *testing.T, mod *gpu.ShaderModule, label, vertex, fragment string, layouts []*gpu.BindGroupLayout) *gpu.Pipeline {
	t.Helper()
	pipe, err := f.dev.CreatePipeline(nil, gpu.PipelineDesc{
		Label:    label,
		Vertex:   gpu.ShaderStage{Module: mod, EntryPoint: vertex},
		Fragment: gpu.ShaderStage{Module: mod, EntryPoint: fragment},
		Layouts:  layouts,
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
		t.Fatalf("CreatePipeline %s: %v", label, err)
	}
	return pipe
}

func (f *bindGroupFixture) draw(t *testing.T, pipe *gpu.Pipeline, bind func(*gpu.RenderPass)) color.RGBA {
	t.Helper()
	enc := f.dev.BeginEncoder()
	p := enc.BeginRenderPass(gpu.RenderPassDesc{})
	p.ClearColor(core.RGB(0x000000))
	p.SetPipeline(pipe)
	p.SetVertexBuffer(0, f.vertices, 0)
	p.SetBindGroup(0, f.groups[0])
	bind(p)
	p.Draw(6, 0)
	p.End()
	f.dev.Submit(enc.Finish())
	if err := f.sr.LastError(); err != nil {
		t.Fatalf("SoftwareRenderer error: %v", err)
	}
	return f.sr.Image().RGBAAt(4, 4)
}
