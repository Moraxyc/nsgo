package gpu

import (
	"errors"
	"testing"

	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/internal/driver"
)

const testViewMSAAWGSL = `
struct VSOut {
	@builtin(position) pos: vec4<f32>,
}

@vertex
fn vs_main(@builtin(vertex_index) idx: u32) -> VSOut {
	var out: VSOut;
	out.pos = vec4<f32>(0.0, 0.0, 0.0, 1.0);
	return out;
}

@fragment
fn fs_main(in: VSOut) -> @location(0) vec4<f32> {
	return vec4<f32>(1.0, 0.0, 0.0, 1.0);
}
`

func TestViewSampleCountFallbackWithoutMSAA4x(t *testing.T) {
	mod := MustCompileWGSL(testViewMSAAWGSL)

	for _, tc := range []struct {
		name        string
		reqSamples  int
		msaa4x      bool
		surface     int // GPUEvent.SurfaceSamples
		wantSamples int
	}{
		{name: "4x_without_msaa_falls_back_to_1", reqSamples: 4, msaa4x: false, wantSamples: 1},
		{name: "4x_with_msaa_stays_4", reqSamples: 4, msaa4x: true, wantSamples: 4},
		{name: "4x_on_a_surface_of_4_stays_4", reqSamples: 4, msaa4x: true, surface: 4, wantSamples: 4},
		{name: "4x_on_a_surface_of_1_gives_1", reqSamples: 4, msaa4x: true, surface: 1, wantSamples: 1},
		{name: "1x_without_msaa_stays_1", reqSamples: 1, msaa4x: false, wantSamples: 1},
		{name: "0_defaults_to_1", reqSamples: 0, msaa4x: true, wantSamples: 1},
		{name: "2x_with_msaa_gives_1", reqSamples: 2, msaa4x: true, wantSamples: 1},
		{name: "8x_with_msaa_gives_1", reqSamples: 8, msaa4x: true, wantSamples: 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var (
				readyDev  *Device
				gotErrors []Error
			)
			cx := core.NewRoot(core.RootOptions{})
			defer cx.Dispose()
			tree := core.NewTree(cx, nil)
			tree.SetEnvironment(core.Environment{GPU: true})

			node := View(cx, ViewProps{
				SampleCount: tc.reqSamples,
				DepthFormat: FormatDepth24Plus,
				OnReady: func(dev *Device) {
					readyDev = dev
				},
				OnError: func(err Error) {
					gotErrors = append(gotErrors, err)
				},
			})
			gv, ok := node.(core.GPUView)
			if !ok {
				t.Fatalf("View returned %T, want core.GPUView", node)
			}
			gv.OnEvent(&driver.GPUEvent{
				Kind:              driver.GPUEventDeviceReady,
				Generation:        1,
				Width:             64,
				Height:            64,
				SurfaceFormat:     driver.GPUFormatRGBA8Unorm,
				SurfaceColorSpace: driver.GPUColorSpaceSRGB,
				SurfaceSamples:    tc.surface,
				Limits:            driver.DefaultGPULimits(),
				Features: driver.GPUFeatures{
					MSAA4x:       tc.msaa4x,
					Depth32Float: true,
				},
			})
			if readyDev == nil {
				t.Fatal("OnReady did not fire")
			}
			if got := readyDev.SurfaceSampleCount(); got != tc.wantSamples {
				t.Fatalf("SurfaceSampleCount() = %d, want %d", got, tc.wantSamples)
			}

			if !tc.msaa4x {
				if _, err := readyDev.CreatePipeline(cx, PipelineDesc{
					Vertex:      ShaderStage{Module: mod, EntryPoint: "vs_main"},
					Fragment:    ShaderStage{Module: mod, EntryPoint: "fs_main"},
					Targets:     []ColorTargetState{{Format: readyDev.SurfaceFormat()}},
					SampleCount: 4,
				}); !errors.Is(err, ErrUnsupported) {
					t.Fatalf("CreatePipeline(SampleCount: 4) without MSAA4x = %v, want ErrUnsupported", err)
				}
			}

			pipe, err := readyDev.CreatePipeline(cx, PipelineDesc{
				Label:    "swapchain-pipe",
				Vertex:   ShaderStage{Module: mod, EntryPoint: "vs_main"},
				Fragment: ShaderStage{Module: mod, EntryPoint: "fs_main"},
				DepthStencil: &DepthStencilState{
					Format:       FormatDepth24Plus,
					DepthWrite:   true,
					DepthCompare: CompareLess,
				},
				Targets:     []ColorTargetState{{Format: readyDev.SurfaceFormat()}},
				SampleCount: readyDev.SurfaceSampleCount(),
			})
			if err != nil {
				t.Fatalf("CreatePipeline(SampleCount: %d) failed: %v", tc.wantSamples, err)
			}

			var submitted []driver.GPUFrame
			readyDev.submitFn = func(f driver.GPUFrame) {
				submitted = append(submitted, f)
				if f.OnComplete != nil {
					f.OnComplete()
				}
			}
			enc := readyDev.BeginEncoder()
			pass := enc.BeginRenderPass(RenderPassDesc{})
			pass.SetPipeline(pipe)
			pass.Draw(3, 0)
			pass.End()
			readyDev.Submit(enc.Finish())

			if len(gotErrors) != 0 {
				t.Fatalf("unexpected OnError after swapchain draw: %+v", gotErrors)
			}
			var drew bool
			for _, f := range submitted {
				for _, p := range f.Passes {
					for _, cmd := range p.Commands {
						if cmd.Kind == driver.GPUCmdDraw {
							drew = true
						}
					}
				}
			}
			if !drew {
				t.Fatal("expected swapchain render pass to record GPUCmdDraw")
			}
		})
	}
}

func TestSoftwareRendererSurfaceSampleCount(t *testing.T) {
	for _, tc := range []struct {
		name string
		r    *SoftwareRenderer
		want int
	}{
		{name: "default", r: NewSoftwareRenderer(8, 8, FormatUndefined), want: 1},
		{name: "config_4x", r: NewSoftwareRendererFromConfig(8, 8, SoftwareRendererConfig{SampleCount: 4}), want: 4},
		{name: "config_2x_gives_1", r: NewSoftwareRendererFromConfig(8, 8, SoftwareRendererConfig{SampleCount: 2}), want: 1},
		{name: "config_0_gives_1", r: NewSoftwareRendererFromConfig(8, 8, SoftwareRendererConfig{SampleCount: 0}), want: 1},
		{name: "4x_without_msaa4x_falls_back_to_1", r: NewSoftwareRendererFromConfig(8, 8, SoftwareRendererConfig{SampleCount: 4, Features: &Features{}}), want: 1},
		{name: "4x_with_msaa4x", r: NewSoftwareRendererFromConfig(8, 8, SoftwareRendererConfig{SampleCount: 4, Features: &Features{MSAA4x: true}}), want: 4},
	} {
		t.Run(tc.name, func(t *testing.T) {
			defer tc.r.Close()
			if got := tc.r.Device().SurfaceSampleCount(); got != tc.want {
				t.Fatalf("SurfaceSampleCount() = %d, want %d", got, tc.want)
			}
		})
	}
}

// A device whose creator never resolved a sample count, as tests build them, reports 1 rather than 0.
func TestSurfaceSampleCountDefaultsToOne(t *testing.T) {
	d := newDevice(nil, nil, 1, 8, 8, FormatRGBA8Unorm, ColorSpaceDefault, 2, Limits{}, Features{}, nil, AdapterInfo{})
	if got := d.SurfaceSampleCount(); got != 1 {
		t.Fatalf("SurfaceSampleCount() = %d, want 1", got)
	}
}
