package gpu_test

import (
	"errors"
	"testing"

	"github.com/nsgo-dev/nsgo/gpu"
)

// TestSoftwareRendererConfig holds a renderer made from a config to every part of it at once, and draws an antialiased edge on it (#5535).
func TestSoftwareRendererConfig(t *testing.T) {
	want := gpu.NewSoftwareRenderer(1, 1, gpu.FormatUndefined).Device().Features()
	want.ExtendedFormats, want.Compute = false, false
	r := gpu.NewSoftwareRendererFromConfig(32, 32, gpu.SoftwareRendererConfig{
		ColorFormat:    gpu.FormatRGBA16Float,
		DepthFormat:    gpu.FormatDepth24Plus,
		SampleCount:    4,
		Features:       &want,
		FramesInFlight: 3,
	})
	defer r.Close()
	dev := r.Device()
	if got := dev.Features(); got.ExtendedFormats || got.Compute || !got.MSAA4x || !got.StorageBuffers {
		t.Errorf("Features() = %+v, want the software renderer's without ExtendedFormats and Compute", got)
	}
	if got := dev.SurfaceFormat(); got != gpu.FormatRGBA16Float {
		t.Errorf("SurfaceFormat() = %v, want RGBA16Float", got)
	}
	if got := dev.SurfaceSampleCount(); got != 4 {
		t.Errorf("SurfaceSampleCount() = %d, want 4", got)
	}
	if got := dev.FramesInFlight(); got != 3 {
		t.Errorf("FramesInFlight() = %d, want 3", got)
	}
	if _, err := dev.CreateTexture(nil, gpu.TextureDesc{Width: 4, Height: 4, Format: gpu.FormatRG11B10Float, Usage: gpu.TextureRenderAttachment}); !errors.Is(err, gpu.ErrUnsupported) {
		t.Errorf("CreateTexture of an extended format = %v, want ErrUnsupported", err)
	}

	mod := gpu.MustCompileWGSL(flatColorWGSL)
	vb, err := dev.CreateBuffer(nil, gpu.BufferDesc{Usage: gpu.UsageVertex, Data: packFloat32s(
		-1, -1, 0.5, 1, 0, 0, 1,
		1, -1, 0.5, 1, 0, 0, 1,
		-1, 0.9, 0.5, 1, 0, 0, 1,
	)})
	if err != nil {
		t.Fatal(err)
	}
	pipe, err := dev.CreatePipeline(nil, gpu.PipelineDesc{
		Vertex:   gpu.ShaderStage{Module: mod, EntryPoint: "vs_main"},
		Fragment: gpu.ShaderStage{Module: mod, EntryPoint: "fs_main"},
		VertexBuffers: []gpu.VertexBufferLayout{{Stride: 7 * 4, Attributes: []gpu.VertexAttribute{
			{Location: 0, Format: gpu.VertexFloat32x3},
			{Location: 1, Offset: 3 * 4, Format: gpu.VertexFloat32x4},
		}}},
		DepthStencil: &gpu.DepthStencilState{Format: gpu.FormatDepth24Plus, DepthWrite: true, DepthCompare: gpu.CompareLess},
		Targets:      []gpu.ColorTargetState{{Format: dev.SurfaceFormat()}},
		SampleCount:  dev.SurfaceSampleCount(),
	})
	if err != nil {
		t.Fatal(err)
	}
	enc := dev.BeginEncoder()
	pass := enc.BeginRenderPass(gpu.RenderPassDesc{})
	pass.ClearColor(rgbaColor(0, 0, 0, 0))
	pass.SetPipeline(pipe)
	pass.SetVertexBuffer(0, vb, 0)
	pass.Draw(3, 0)
	pass.End()
	dev.Submit(enc.Finish())
	if err := r.LastError(); err != nil {
		t.Fatal(err)
	}
	var full, edge int
	for pix := r.Image().Pix; len(pix) > 0; pix = pix[4:] {
		switch pix[0] {
		case 0:
		case 255:
			full++
		default:
			edge++
		}
	}
	if full == 0 || edge < 8 {
		t.Errorf("drew %d full and %d antialiased pixels, want some and at least 8", full, edge)
	}
}

// TestSoftwareRendererConfigDefaults holds the zero config to what NewSoftwareRenderer makes.
func TestSoftwareRendererConfigDefaults(t *testing.T) {
	short := gpu.NewSoftwareRenderer(8, 4, gpu.FormatUndefined).Device()
	zero := gpu.NewSoftwareRendererFromConfig(8, 4, gpu.SoftwareRendererConfig{}).Device()
	if s, z := short.SurfaceFormat(), zero.SurfaceFormat(); s != gpu.FormatRGBA8Unorm || z != s {
		t.Errorf("SurfaceFormat() = %v and %v, want RGBA8Unorm", s, z)
	}
	if s, z := short.SurfaceSampleCount(), zero.SurfaceSampleCount(); s != 1 || z != s {
		t.Errorf("SurfaceSampleCount() = %d and %d, want 1", s, z)
	}
	if s, z := short.FramesInFlight(), zero.FramesInFlight(); s != gpu.DefaultFramesInFlight || z != s {
		t.Errorf("FramesInFlight() = %d and %d, want %d", s, z, gpu.DefaultFramesInFlight)
	}
	if !short.Features().Compute || !zero.Features().Compute || !zero.Features().MSAA4x {
		t.Error("the default features lack compute or 4x MSAA")
	}
}
