package gpu_test

import (
	"slices"
	"testing"
	"time"

	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/gpu"
	"github.com/nsgo-dev/nsgo/nsgotest"
)

func TestHDRSwapchainNegotiation(t *testing.T) {
	if nsgotest.Target() != "" {
		t.Skip("checks headless software HDR swapchain negotiation")
	}
	cases := []struct {
		name       string
		reqFormat  gpu.TextureFormat
		reqCS      gpu.ColorSpace
		wantFormat gpu.TextureFormat
		wantCS     gpu.ColorSpace
		wantHDR    bool
	}{
		{
			name:       "default SDR",
			wantFormat: gpu.FormatRGBA8Unorm,
			wantCS:     gpu.ColorSpaceSRGB,
			wantHDR:    false,
		},
		{
			name:       "scRGB extended linear sRGB auto format",
			reqCS:      gpu.ColorSpaceExtendedLinearSRGB,
			wantFormat: gpu.FormatRGBA16Float,
			wantCS:     gpu.ColorSpaceExtendedLinearSRGB,
			wantHDR:    true,
		},
		{
			name:       "HDR10 PQ auto format",
			reqCS:      gpu.ColorSpaceHDR10PQ,
			wantFormat: gpu.FormatRGB10A2Unorm,
			wantCS:     gpu.ColorSpaceHDR10PQ,
			wantHDR:    true,
		},
		{
			name:       "HDR10 PQ explicit float16",
			reqFormat:  gpu.FormatRGBA16Float,
			reqCS:      gpu.ColorSpaceHDR10PQ,
			wantFormat: gpu.FormatRGBA16Float,
			wantCS:     gpu.ColorSpaceHDR10PQ,
			wantHDR:    true,
		},
		{
			name:       "HDR10 HLG auto format",
			reqCS:      gpu.ColorSpaceHDR10HLG,
			wantFormat: gpu.FormatRGB10A2Unorm,
			wantCS:     gpu.ColorSpaceHDR10HLG,
			wantHDR:    true,
		},
		{
			name:       "Display P3",
			reqCS:      gpu.ColorSpaceDisplayP3,
			wantFormat: gpu.FormatRGBA8Unorm,
			wantCS:     gpu.ColorSpaceDisplayP3,
			wantHDR:    false,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			var gotDev *gpu.Device
			var readBytes []byte
			var readErr error
			nsgotest.Start(t, func(cx *core.Scope) core.Node {
				return gpu.View(cx, gpu.ViewProps{
					TestID:      "hdr-view",
					ColorFormat: tc.reqFormat,
					ColorSpace:  tc.reqCS,
					Style:       core.Style{FlexGrow: 1},
					OnReady: func(dev *gpu.Device) {
						gotDev = dev
						enc := dev.BeginEncoder()
						pass := enc.BeginRenderPass(gpu.RenderPassDesc{})
						pass.ClearColor(core.RGB(0x804020))
						pass.End()
						dev.Submit(enc.Finish())
						dev.ReadSurface(func(px []byte, err error) {
							readBytes = px
							readErr = err
						})
					},
				})
			}, nsgotest.Size(16, 16))

			if gotDev == nil {
				t.Fatal("device never became ready")
			}
			if gotDev.SurfaceFormat() != tc.wantFormat {
				t.Fatalf("SurfaceFormat() = %v, want %v", gotDev.SurfaceFormat(), tc.wantFormat)
			}
			if gotDev.SurfaceColorSpace() != tc.wantCS {
				t.Fatalf("SurfaceColorSpace() = %v, want %v", gotDev.SurfaceColorSpace(), tc.wantCS)
			}
			if gotDev.SurfaceColorSpace().IsHDR() != tc.wantHDR {
				t.Fatalf("SurfaceColorSpace().IsHDR() = %v, want %v", gotDev.SurfaceColorSpace().IsHDR(), tc.wantHDR)
			}
			if readErr != nil {
				t.Fatalf("ReadSurface error: %v", readErr)
			}
			wantBytes := 16 * 16 * 4
			if len(readBytes) != wantBytes {
				t.Fatalf("ReadSurface len = %d, want %d", len(readBytes), wantBytes)
			}
		})
	}
}

func TestDisplayInfoHDRReactive(t *testing.T) {
	if nsgotest.Target() != "" {
		t.Skip("checks reactive DisplayInfo HDR updates in headless test host")
	}
	var observed []core.DisplayInfo
	app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
		cx.Effect(func() {
			observed = append(observed, cx.Env().Display())
		})
		return core.View{TestID: "root"}
	}, nsgotest.Environment(core.Environment{
		OS:        core.OSMacOS,
		Idiom:     core.IdiomDesktop,
		DisplayID: "disp-1",
		Displays: []core.DisplayInfo{{
			ID:           "disp-1",
			Main:         true,
			Scale:        2,
			HDR:          false,
			HDRSupported: true,
			HDRHeadroom:  1.0,
		}},
	}))

	if len(observed) != 1 || observed[0].HDR || !observed[0].HDRSupported || observed[0].HDRHeadroom != 1.0 {
		t.Fatalf("initial display = %+v", observed)
	}

	app.SetEnvironment(core.Environment{
		OS:        core.OSMacOS,
		Idiom:     core.IdiomDesktop,
		DisplayID: "disp-1",
		Displays: []core.DisplayInfo{{
			ID:            "disp-1",
			Main:          true,
			Scale:         2,
			HDR:           true,
			HDRSupported:  true,
			HDRHeadroom:   4.0,
			SDRWhiteLevel: 200,
			MaxLuminance:  800,
		}},
	})

	if len(observed) != 2 {
		t.Fatalf("expected reactive update on HDR toggle, got %d observations", len(observed))
	}
	got := observed[1]
	if !got.HDR || !got.HDRSupported || got.HDRHeadroom != 4.0 || got.SDRWhiteLevel != 200 || got.MaxLuminance != 800 {
		t.Fatalf("updated display = %+v", got)
	}
}

func TestSurfaceSDRWhiteScale(t *testing.T) {
	if nsgotest.Target() != "" {
		t.Skip("simulates the display's SDR white in the headless host")
	}
	type want struct{ first, moved float32 }
	cases := []struct {
		cs   gpu.ColorSpace
		want want
	}{
		{gpu.ColorSpaceExtendedLinearSRGB, want{2.5, 6}},
		// The rest have no scale, whatever the display's SDR white.
		{gpu.ColorSpaceDefault, want{1, 1}},
		{gpu.ColorSpaceDisplayP3, want{1, 1}},
		{gpu.ColorSpaceHDR10PQ, want{1, 1}},
		{gpu.ColorSpaceHDR10HLG, want{1, 1}},
	}
	for _, tc := range cases {
		t.Run(tc.cs.String(), func(t *testing.T) {
			var dev *gpu.Device
			var drawn, told []float32
			app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
				return gpu.View(cx, gpu.ViewProps{
					TestID:                "v",
					ColorSpace:            tc.cs,
					OnDemand:              true,
					Style:                 core.Style{FlexGrow: 1},
					OnReady:               func(d *gpu.Device) { dev = d },
					OnFrame:               func(f *gpu.Frame) { drawn = append(drawn, dev.SurfaceSDRWhiteScale()) },
					OnSDRWhiteScaleChange: func(s float32) { told = append(told, s) },
				})
			}, nsgotest.Size(16, 16), nsgotest.GPUSDRWhiteScale(2.5))
			if got := dev.SurfaceSDRWhiteScale(); got != tc.want.first {
				t.Fatalf("SurfaceSDRWhiteScale() = %v as the device is ready, want %v", got, tc.want.first)
			}
			app.Advance(time.Second)
			frames := len(drawn)
			app.SetGPUSDRWhiteScale("v", 6)
			app.Advance(time.Second)
			app.SetGPUSDRWhiteScale("v", 6) // the same again tells and draws nothing
			app.Advance(time.Second)
			if got := dev.SurfaceSDRWhiteScale(); got != tc.want.moved {
				t.Fatalf("SurfaceSDRWhiteScale() = %v after the display's changed, want %v", got, tc.want.moved)
			}
			if tc.want.first == tc.want.moved {
				if len(told) != 0 || len(drawn) != frames {
					t.Fatalf("a color space without a scale told %v and drew %d frames", told, len(drawn)-frames)
				}
				return
			}
			if !slices.Equal(told, []float32{6}) {
				t.Fatalf("OnSDRWhiteScaleChange got %v, want [6]", told)
			}
			if !slices.Equal(drawn[frames:], []float32{6}) {
				t.Fatalf("frames after the change read %v, want one reading 6", drawn[frames:])
			}
			app.TriggerGPUDeviceLost("v", nsgotest.GPULostReset, "reset")
			app.RestoreGPUDevice("v")
			if got := dev.SurfaceSDRWhiteScale(); got != 6 {
				t.Fatalf("SurfaceSDRWhiteScale() = %v on the restored device, want 6", got)
			}
		})
	}
}

func TestSoftwareRendererSDRWhiteScale(t *testing.T) {
	for _, tc := range []struct {
		cfg    gpu.SoftwareRendererConfig
		want   float32
		format gpu.TextureFormat
	}{
		{gpu.SoftwareRendererConfig{ColorSpace: gpu.ColorSpaceExtendedLinearSRGB, SDRWhiteScale: 2.5}, 2.5, gpu.FormatRGBA16Float},
		{gpu.SoftwareRendererConfig{ColorSpace: gpu.ColorSpaceExtendedLinearSRGB}, 1, gpu.FormatRGBA16Float},
		{gpu.SoftwareRendererConfig{SDRWhiteScale: 2.5}, 1, gpu.FormatRGBA8Unorm},
	} {
		r := gpu.NewSoftwareRendererFromConfig(4, 4, tc.cfg)
		dev := r.Device()
		if got := dev.SurfaceSDRWhiteScale(); got != tc.want || dev.SurfaceFormat() != tc.format {
			t.Errorf("%+v: SurfaceSDRWhiteScale() = %v in %v, want %v in %v", tc.cfg, got, dev.SurfaceFormat(), tc.want, tc.format)
		}
	}
}
