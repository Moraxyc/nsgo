package headless_test

import (
	"encoding/binary"
	"errors"
	"runtime"
	"testing"

	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/gpu"
)

// adapterWGSL fills the target with a color computed from the pixel, so that a constant cannot pass for it.
const adapterWGSL = `
@vertex fn vs(@builtin(vertex_index) i: u32) -> @builtin(position) vec4<f32> {
	let x = f32(i & 1u) * 4.0 - 1.0;
	let y = f32(i >> 1u) * 4.0 - 1.0;
	return vec4<f32>(x, y, 0.0, 1.0);
}
@fragment fn fs(@builtin(position) p: vec4<f32>) -> @location(0) vec4<f32> {
	let cell = floor(p.xy);
	return vec4<f32>(cell.x * 16.0 / 255.0, cell.y * 32.0 / 255.0, fract(cell.x * 0.5) * 2.0, 1.0);
}
`

// adapters are the choices the tests below make a renderer with.
var adapters = []struct {
	name   string
	choice gpu.AdapterChoice
}{{"hardware", gpu.AdapterHardware}, {"hardware first", gpu.AdapterHardwareFirst}, {"software", gpu.AdapterSoftware}}

// checkAdapter skips the test where the machine lacks the adapter asked for, and fails it when the renderer has another. The kinds of adapter it finds go to found.
func checkAdapter(t *testing.T, choice gpu.AdapterChoice, r *gpu.HardwareRenderer, err error, found map[gpu.AdapterChoice]bool) {
	t.Helper()
	if errors.Is(err, gpu.ErrUnsupported) {
		if choice == gpu.AdapterHardwareFirst && (found[gpu.AdapterHardware] || found[gpu.AdapterSoftware]) {
			t.Fatalf("no adapter beside those found before: %v", err)
		}
		if choice != gpu.AdapterHardware && runtime.GOOS == "windows" {
			t.Fatalf("Windows always has WARP: %v", err)
		}
		t.Skip(err)
	}
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(r.Close)
	a := r.Device().Adapter()
	t.Logf("%+v", a)
	want := choice == gpu.AdapterSoftware || choice == gpu.AdapterHardwareFirst && !found[gpu.AdapterHardware]
	if a.Software != want {
		t.Fatalf("Adapter() = %+v, want Software %v", a, want)
	}
	found[choice] = true
}

// TestAdaptersDraw draws with a translated shader on every adapter the machine has and reads the pixels back (#5360).
func TestAdaptersDraw(t *testing.T) {
	found := map[gpu.AdapterChoice]bool{}
	for _, tc := range adapters {
		t.Run(tc.name, func(t *testing.T) {
			r, err := gpu.NewHardwareRendererFromConfig(8, 4, gpu.HardwareRendererConfig{DepthFormat: gpu.FormatDepth24Plus, Adapter: tc.choice})
			checkAdapter(t, tc.choice, r, err, found)
			dev := r.Device()
			mod := gpu.MustCompileWGSL(adapterWGSL)
			pipe, err := dev.CreatePipeline(nil, gpu.PipelineDesc{
				Vertex:       gpu.ShaderStage{Module: mod, EntryPoint: "vs"},
				Fragment:     gpu.ShaderStage{Module: mod, EntryPoint: "fs"},
				DepthStencil: &gpu.DepthStencilState{Format: gpu.FormatDepth24Plus, DepthWrite: true, DepthCompare: gpu.CompareLess},
				Targets:      []gpu.ColorTargetState{{Format: dev.SurfaceFormat()}},
			})
			if err != nil {
				t.Fatal(err)
			}
			enc := dev.BeginEncoder()
			p := enc.BeginRenderPass(gpu.RenderPassDesc{})
			p.ClearColor(core.RGB(0x336699))
			p.ClearDepth(1)
			p.SetPipeline(pipe)
			p.Draw(3, 0)
			p.End()
			dev.Submit(enc.Finish())
			img, err := r.Image()
			if err != nil {
				t.Fatal(err)
			}
			if err := r.LastError(); err != nil {
				t.Fatal(err)
			}
			for y := range 4 {
				for x := range 8 {
					got := img.RGBAAt(x, y)
					if want := [4]uint8{uint8(x * 16), uint8(y * 32), uint8(x % 2 * 255), 255}; [4]uint8{got.R, got.G, got.B, got.A} != want {
						t.Fatalf("pixel (%d, %d) = %v, want %v", x, y, got, want)
					}
				}
			}
		})
	}
}

// TestAdaptersCompute runs a translated compute shader on every adapter the machine has and reads its buffer back (#5360).
func TestAdaptersCompute(t *testing.T) {
	found := map[gpu.AdapterChoice]bool{}
	for _, tc := range adapters {
		t.Run(tc.name, func(t *testing.T) {
			r, err := gpu.NewComputeRendererFromConfig(gpu.ComputeRendererConfig{Adapter: tc.choice})
			checkAdapter(t, tc.choice, r, err, found)
			dev := r.Device()
			layout, err := dev.CreateBindGroupLayout(nil, []gpu.BindGroupLayoutEntry{{Binding: 0, Visibility: gpu.StageCompute, Type: gpu.BindingStorage}})
			if err != nil {
				t.Fatal(err)
			}
			pipe, err := dev.CreateComputePipeline(nil, gpu.ComputePipelineDesc{
				Compute: gpu.ShaderStage{EntryPoint: "main", Module: gpu.MustCompileWGSL(`
@group(0) @binding(0) var<storage, read_write> data: array<u32>;
@compute @workgroup_size(4) fn main(@builtin(global_invocation_id) id: vec3<u32>) { data[id.x] = id.x * id.x + 7u; }
`)},
				Layouts: []*gpu.BindGroupLayout{layout},
			})
			if err != nil {
				t.Fatal(err)
			}
			buf, err := dev.CreateBuffer(nil, gpu.BufferDesc{Size: 16 * 4, Usage: gpu.UsageStorage | gpu.UsageCopySrc})
			if err != nil {
				t.Fatal(err)
			}
			group, err := dev.CreateBindGroup(nil, layout, []gpu.BindGroupEntry{{Binding: 0, Buffer: buf}})
			if err != nil {
				t.Fatal(err)
			}
			enc := dev.BeginEncoder()
			p := enc.BeginComputePass()
			p.SetPipeline(pipe)
			p.SetBindGroup(0, group)
			if err := p.Dispatch(4, 1, 1); err != nil {
				t.Fatal(err)
			}
			p.End()
			dev.Submit(enc.Finish())
			var data []byte
			dev.ReadBuffer(buf, 0, 16*4, func(b []byte, e error) { data, err = b, e })
			r.WaitIdle()
			if err := errors.Join(err, r.LastError()); err != nil {
				t.Fatal(err)
			}
			if len(data) != 16*4 {
				t.Fatalf("read %d bytes, want 64", len(data))
			}
			for i := range uint32(16) {
				if got := binary.LittleEndian.Uint32(data[i*4:]); got != i*i+7 {
					t.Fatalf("data[%d] = %d, want %d", i, got, i*i+7)
				}
			}
		})
	}
}
