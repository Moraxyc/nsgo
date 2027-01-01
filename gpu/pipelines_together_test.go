package gpu_test

import (
	"errors"
	"fmt"
	"testing"

	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/gpu"
)

// TestPipelinesOfOneFrame draws a stripe with each of many pipelines that are all new in the frame, which backends may compile together: each stripe has the color of its own pipeline, with and without a depth attachment.
func TestPipelinesOfOneFrame(t *testing.T) {
	const n, size = 12, 48
	for _, depth := range []gpu.TextureFormat{gpu.FormatUndefined, gpu.FormatDepth24Plus} {
		r, err := gpu.NewHardwareRenderer(size, size, depth)
		if errors.Is(err, gpu.ErrUnsupported) {
			t.Skip(err)
		}
		if err != nil {
			t.Fatal(err)
		}
		dev := r.Device()
		enc := dev.BeginEncoder()
		pass := enc.BeginRenderPass(gpu.RenderPassDesc{})
		pass.ClearColor(core.RGB(0))
		for i := range n {
			left, right := float32(i)/n*2-1, float32(i+1)/n*2-1
			mod, err := gpu.CompileWGSL(fmt.Sprintf(`
@vertex fn vs(@builtin(vertex_index) i: u32) -> @builtin(position) vec4<f32> {
	let x = select(%f, %f, (i & 1u) == 1u);
	let y = select(-1.0, 1.0, i >= 2u);
	return vec4<f32>(x, y, 0.5, 1.0);
}
@fragment fn fs() -> @location(0) vec4<f32> { return vec4<f32>(%f, 1.0, 0.0, 1.0); }
`, left, right, float32(i)/n))
			if err != nil {
				t.Fatal(err)
			}
			pipe, err := dev.CreatePipeline(nil, gpu.PipelineDesc{
				Vertex: gpu.ShaderStage{Module: mod, EntryPoint: "vs"}, Fragment: gpu.ShaderStage{Module: mod, EntryPoint: "fs"},
				Primitive: gpu.PrimitiveState{Topology: gpu.TopologyTriangleStrip}, Targets: []gpu.ColorTargetState{{Format: dev.SurfaceFormat()}},
			})
			if err != nil {
				t.Fatal(err)
			}
			pass.SetPipeline(pipe)
			pass.Draw(4, 1)
		}
		pass.End()
		dev.Submit(enc.Finish())
		r.WaitIdle()
		if err := r.LastError(); err != nil {
			t.Fatal(err)
		}
		img, err := r.Image()
		if err != nil {
			t.Fatal(err)
		}
		for i := range n {
			c := img.RGBAAt(i*size/n+size/n/2, size/2)
			if want := i * 255 / n; int(c.R) < want-3 || int(c.R) > want+3 || c.G < 250 {
				t.Errorf("depth %v: stripe %d is %v, want red %d and full green", depth, i, c, want)
			}
		}
		r.Close()
	}
}
