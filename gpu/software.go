package gpu

import (
	"image"
	"sync"

	"github.com/nsgo-dev/nsgo/internal/driver"
)

// SoftwareRenderer hosts a standalone pure-Go software 3D GPU device for headless unit tests and offscreen rendering without a UI window.
//
// Its pixels are bit-exact for the same inputs on the same GOARCH (and GOAMD64 level) built by the same Go toolchain. Across architectures they can differ, usually by one level in an 8-bit channel in a few pixels near triangle edges, because the Go compiler fuses multiply-adds on arm64 and other FMA targets but not on default amd64; compare goldens across architectures with a small per-channel tolerance, or keep one per architecture.
type SoftwareRenderer struct {
	// Submit can run frame hooks inline, so observers must not take submitMu.
	submitMu sync.Mutex
	soft     *driver.GPUSoftwareDevice
	dev      *Device

	errMu sync.Mutex
	errs  rendererErrors
}

// SoftwareRendererConfig sets up the device NewSoftwareRendererFromConfig makes. Its zero value is NewSoftwareRenderer's device without a depth buffer.
type SoftwareRendererConfig struct {
	// ColorFormat is the swapchain's color format. FormatUndefined means what a View takes: FormatRGBA16Float in ColorSpaceExtendedLinearSRGB, FormatRGB10A2Unorm in ColorSpaceHDR10PQ and ColorSpaceHDR10HLG, and FormatRGBA8Unorm otherwise.
	ColorFormat TextureFormat
	// ColorSpace is the color space Device.SurfaceColorSpace reports; the pixels stay as drawn. ColorSpaceDefault means ColorSpaceSRGB.
	ColorSpace ColorSpace
	// SDRWhiteScale is what Device.SurfaceSDRWhiteScale returns when ColorSpace is ColorSpaceExtendedLinearSRGB, such as 2.5 for a Windows display whose SDR white is 200 nits. Zero means 1.
	SDRWhiteScale float32
	// DepthFormat is the swapchain's depth/stencil format, such as FormatDepth24Plus. FormatUndefined means none.
	DepthFormat TextureFormat
	// SampleCount is 1 (default) or 4 for swapchain MSAA. Any other value, or 4 with Features whose MSAA4x is false, gives 1 with no error, as on a View. Device.SurfaceSampleCount reports the result.
	SampleCount int
	// Features are the device's capabilities, for testing what code does without some of them. Nil means all the software renderer has, compute shaders, storage buffers and storage textures included.
	Features *Features
	// FramesInFlight is the number of ring-buffer slots. Zero means DefaultFramesInFlight (2); other values are clamped to [MinFramesInFlight, MaxFramesInFlight].
	FramesInFlight int
}

// NewSoftwareRenderer creates a pure-Go software 3D GPU renderer with a swapchain of width x height FormatRGBA8Unorm pixels and an optional depthFormat (e.g. FormatDepth24Plus). It is short for NewSoftwareRendererFromConfig, which sets the rest.
func NewSoftwareRenderer(width, height int, depthFormat TextureFormat) *SoftwareRenderer {
	return NewSoftwareRendererFromConfig(width, height, SoftwareRendererConfig{DepthFormat: depthFormat})
}

// NewSoftwareRendererWithFeatures creates a software renderer with features.
//
// Deprecated: Use NewSoftwareRendererFromConfig with Features.
//
//go:fix inline
func NewSoftwareRendererWithFeatures(width, height int, depthFormat TextureFormat, features Features) *SoftwareRenderer {
	return NewSoftwareRendererFromConfig(width, height, SoftwareRendererConfig{DepthFormat: depthFormat, Features: new(features)})
}

// NewSoftwareRendererWithFrames creates a software renderer with framesInFlight ring-buffer slots.
//
// Deprecated: Use NewSoftwareRendererFromConfig with FramesInFlight.
//
//go:fix inline
func NewSoftwareRendererWithFrames(width, height int, depthFormat TextureFormat, framesInFlight int) *SoftwareRenderer {
	return NewSoftwareRendererFromConfig(width, height, SoftwareRendererConfig{DepthFormat: depthFormat, FramesInFlight: framesInFlight})
}

// NewSoftwareRendererWithConfig creates a software renderer with a color format, a depth format and a sample count.
//
// Deprecated: Use NewSoftwareRendererFromConfig with ColorFormat, DepthFormat and SampleCount.
//
//go:fix inline
func NewSoftwareRendererWithConfig(width, height int, colorFormat, depthFormat TextureFormat, sampleCount int) *SoftwareRenderer {
	return NewSoftwareRendererFromConfig(width, height, SoftwareRendererConfig{ColorFormat: colorFormat, DepthFormat: depthFormat, SampleCount: sampleCount})
}

// NewSoftwareRendererFromConfig creates a pure-Go software 3D GPU renderer with a swapchain of width x height pixels set up as cfg says.
func NewSoftwareRendererFromConfig(width, height int, cfg SoftwareRendererConfig) *SoftwareRenderer {
	colorFormat, depthFormat, sampleCount := cfg.ColorFormat, cfg.DepthFormat, cfg.SampleCount
	features := featuresFromDriver(driver.DefaultSoftwareGPUFeatures())
	if cfg.Features != nil {
		features = *cfg.Features
	}
	if colorFormat == FormatUndefined {
		switch cfg.ColorSpace {
		case ColorSpaceExtendedLinearSRGB:
			colorFormat = FormatRGBA16Float
		case ColorSpaceHDR10PQ, ColorSpaceHDR10HLG:
			colorFormat = FormatRGB10A2Unorm
		default:
			colorFormat = FormatRGBA8Unorm
		}
	}
	if sampleCount != 4 || !features.MSAA4x {
		sampleCount = 1
	}
	fif := driver.NormalizeFramesInFlight(cfg.FramesInFlight)
	soft := driver.NewGPUSoftwareDevice(width, height, driver.GPUViewConfig{
		ColorFormat:    driver.GPUTextureFormat(colorFormat),
		DepthFormat:    driver.GPUTextureFormat(depthFormat),
		SampleCount:    sampleCount,
		FramesInFlight: fif,
	})
	usages := driver.DefaultSoftwareGPUFeatures().FormatUsages
	soft.Restrict(driver.GPUFeatures{ExtendedFormats: features.ExtendedFormats, FormatUsages: usages, IndirectFirstInstance: features.IndirectFirstInstance}, driver.DefaultSoftwareGPULimits())
	r := &SoftwareRenderer{soft: soft}
	dev := newDevice(
		nil,
		nil,
		1,
		width,
		height,
		colorFormat,
		cfg.ColorSpace,
		fif,
		limitsFromDriver(driver.DefaultSoftwareGPULimits()),
		features,
		compressedFormatsFromFeatures(features),
		AdapterInfo{API: APISoftware, Vendor: "nsgo", Architecture: "software", Description: "NSGo Software Renderer", Software: true},
	)
	dev.directMapped = true
	dev.formatUsages = usages
	dev.setSDRWhiteScale(cfg.SDRWhiteScale)
	dev.surfaceSamples = sampleCount
	dev.surfaceDepth = depthFormat
	soft.SetReadbackHandler(func(rbs []driver.GPUSoftReadback, err error) {
		r.recordError(err)
		for _, rb := range rbs {
			dev.completeReadback(rb.ID, rb.Pixels, rb.Err)
		}
	})
	soft.SetTextureSourceHandler(func(tss []driver.GPUSoftTextureSource) {
		for _, ts := range tss {
			dev.completeTextureSource(&driver.GPUEvent{
				Kind:       driver.GPUEventTextureSource,
				Generation: 1,
				RequestID:  ts.RequestID,
				TextureID:  ts.TextureID,
				Width:      int(ts.Width),
				Height:     int(ts.Height),
				MipLevels:  ts.MipLevels,
				ErrorCode:  ts.ErrorCode,
				ImageError: ts.ImageError,
				Message:    ts.Message,
			})
		}
	})
	soft.SetPassTimingHandler(func(timings []driver.GPUPassTiming) {
		dev.completePassTimings(timings)
	})
	dev.onError = func(err Error) { r.recordError(err) }
	dev.submitFn = func(frame driver.GPUFrame) {
		r.submitMu.Lock()
		rbs, err := soft.Submit(frame)
		tss := soft.LastTextureSources()
		r.recordError(err)
		r.submitMu.Unlock()
		for _, ts := range tss {
			dev.completeTextureSource(&driver.GPUEvent{
				Kind:       driver.GPUEventTextureSource,
				Generation: 1,
				RequestID:  ts.RequestID,
				TextureID:  ts.TextureID,
				Width:      int(ts.Width),
				Height:     int(ts.Height),
				MipLevels:  ts.MipLevels,
				ErrorCode:  ts.ErrorCode,
				ImageError: ts.ImageError,
				Message:    ts.Message,
			})
		}
		for _, rb := range rbs {
			dev.completeReadback(rb.ID, rb.Pixels, rb.Err)
		}
	}
	r.dev = dev
	return r
}

// Device returns the gpu.Device backed by this software rasterizer.
func (r *SoftwareRenderer) Device() *Device { return r.dev }

// SetPipelined enables or disables background GPU-worker execution on the
// software renderer so CPU frame N+1 ring-buffer writes overlap with GPU
// frame N rasterization, synchronized by FrameFence. By default, readback and
// texture-source callbacks run inline. In pipelined mode call WaitIdle to
// receive them. Disabling pipelining also delivers outstanding results.
func (r *SoftwareRenderer) SetPipelined(enabled bool) {
	r.soft.SetPipelined(enabled)
}

// SetFrameHooks installs optional callbacks invoked on the GPU execution thread
// immediately before render passes execute and immediately after each frame
// finishes (before signaling the frame's FrameFence).
// Both hooks may call FrameCount, Image, PassTimings and LastError.
func (r *SoftwareRenderer) SetFrameHooks(beforePass, afterFrame func(frameIndex uint64, frameSlot int)) {
	var bHook, aHook func(driver.GPUFrame)
	if beforePass != nil {
		bHook = func(f driver.GPUFrame) { beforePass(f.FrameIndex, f.FrameSlot) }
	}
	if afterFrame != nil {
		aHook = func(f driver.GPUFrame) { afterFrame(f.FrameIndex, f.FrameSlot) }
	}
	r.soft.SetFrameHooks(bHook, aHook)
}

// WaitIdle waits for queued frames, then runs their readback and texture-source
// callbacks on the calling goroutine. Callbacks may call WaitIdle or Close.
// A readback submitted by a callback needs its own wait.
func (r *SoftwareRenderer) WaitIdle() {
	r.soft.WaitIdle()
}

// Close stops the worker and delivers outstanding results on the caller.
func (r *SoftwareRenderer) Close() {
	r.soft.Close()
}

// Resize updates the software swapchain size in pixels.
func (r *SoftwareRenderer) Resize(width, height int) {
	r.submitMu.Lock()
	r.soft.Resize(width, height)
	w, h := r.soft.Size()
	r.submitMu.Unlock()
	r.dev.width, r.dev.height = w, h
}

// Image returns an independent RGBA snapshot of the rendered swapchain surface.
func (r *SoftwareRenderer) Image() *image.RGBA {
	return r.soft.SurfaceImage()
}

// FrameCount returns how many GPU frames have been submitted. The renderer keeps only this count, not the submitted frames.
func (r *SoftwareRenderer) FrameCount() int {
	return int(r.soft.FrameCount())
}

// PassTimings returns an independent copy of the per-pass timings measured during the most recently completed frame.
func (r *SoftwareRenderer) PassTimings() []PassTiming {
	return r.dev.LastPassTimings()
}

// DebugEvents returns the most recent debug labels, groups, and markers observed by the software renderer, oldest first (empty in release builds where labels are stripped). It keeps the last 4096 events, so a long render does not grow memory with its frame count.
func (r *SoftwareRenderer) DebugEvents() []DebugEvent {
	raw := r.soft.DebugEvents()
	if len(raw) == 0 {
		return nil
	}
	out := make([]DebugEvent, len(raw))
	for i, ev := range raw {
		out[i] = DebugEvent{Kind: ev.Kind, Label: ev.Label, Depth: ev.Depth}
	}
	return out
}

// ResourceLabel returns the debug label received by the software renderer for resource id (always empty in release builds).
func (r *SoftwareRenderer) ResourceLabel(id uint64) string {
	return r.soft.ResourceLabel(driver.GPUID(id))
}

func (r *SoftwareRenderer) recordError(err error) {
	if err != nil {
		r.errMu.Lock()
		r.errs.add(err)
		r.errMu.Unlock()
	}
}

// LastError returns the last error reported by the software device: an execution error, or a validation error found while recording, such as a pipeline RenderPass.SetPipeline refused. When another error came first, it returns both joined, the first first, as HardwareRenderer.LastError does.
func (r *SoftwareRenderer) LastError() error {
	r.errMu.Lock()
	err := r.errs.get()
	r.errMu.Unlock()
	if err != nil {
		return err
	}
	return r.soft.LastError()
}
