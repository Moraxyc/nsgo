//go:build linux && !android

package linux

import (
	"sync/atomic"
	"testing"
	"time"

	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/gpu"
	"github.com/nsgo-dev/nsgo/internal/driver"
	"github.com/nsgo-dev/nsgo/internal/shader/wgsl"
	"github.com/nsgo-dev/nsgo/internal/testhost"
)

// refuseSamples makes OpenGL refuse multisampled renderbuffers while the returned value is true, with an error other than running out of memory, which loses the device. No context may be drawing as the test starts or ends.
func refuseSamples(t *testing.T) *atomic.Bool {
	t.Helper()
	if !loadGPU() || glRenderbufferStorageMultisample == nil {
		t.Skip("no multisampled renderbuffers here")
	}
	refuse := new(atomic.Bool)
	storage := glRenderbufferStorageMultisample
	glRenderbufferStorageMultisample = func(target uint32, samples int32, internalFormat uint32, width, height int32) {
		if refuse.Load() {
			internalFormat = 0 // no format, so the renderbuffer has no storage
		}
		storage(target, samples, internalFormat, width, height)
	}
	t.Cleanup(func() { glRenderbufferStorageMultisample = storage })
	return refuse
}

// TestLinuxOpenGLReportsTheSamplesItGot checks that the ready event of a device whose surface asks for 4 samples names those it has, and that it draws with them, depth buffer included (#6722).
func TestLinuxOpenGLReportsTheSamplesItGot(t *testing.T) {
	prog, err := wgsl.CompilePipeline(testhost.GPUSurfaceSamplesWGSL)
	if err != nil {
		t.Fatal(err)
	}
	refuse := refuseSamples(t)
	for _, tc := range []struct {
		name    string
		forceES bool
		refuse  bool
		want    int
	}{{"opengl", false, false, 4}, {"opengl refused", false, true, 1}, {"opengles", true, false, 4}, {"opengles refused", true, true, 1}} {
		t.Run(tc.name, func(t *testing.T) {
			refuse.Store(tc.refuse)
			defer refuse.Store(false)
			var events []*driver.GPUEvent
			h, err := newAnyGPUHeadless(driver.GPUViewConfig{SampleCount: 4, DepthFormat: driver.GPUFormatDepth24Plus}, 32, 24, func(ev *driver.GPUEvent) { events = append(events, ev) }, tc.forceES)
			if err != nil {
				t.Skipf("EGL context unavailable: %v", err)
			}
			defer h.Release()
			ready := h.Ready()
			if ready.SurfaceSamples != tc.want {
				t.Fatalf("the surface has %d samples, want %d", ready.SurfaceSamples, tc.want)
			}
			h.Submit(driver.GPUFrame{Ops: []driver.GPUResourceOp{testhost.SurfaceSamplesPipeline(driver.GPUShaderStage{IR: prog.IR}, ready.SurfaceFormat, tc.want)}})
			h.Submit(testhost.SurfaceSamplesFrame(ready.Generation))
			h.Wait()
			if len(events) != 1 || events[0].Kind != driver.GPUEventReadback {
				t.Fatalf("%d events, want the readback alone: %+v", len(events), events)
			}
			if err := testhost.CheckSurfaceSamples(events[0].Pixels, 32, tc.want); err != nil {
				t.Error(err)
			}
		})
	}
}

// TestLinuxGPUViewLosesItsSamples opens windows whose view of 4 samples OpenGL refuses them, at once or at a new size: the view draws with 1, SurfaceSampleCount naming what the first frame has, and a new size that loses them says so once (#6722).
func TestLinuxGPUViewLosesItsSamples(t *testing.T) {
	if testing.Short() {
		t.Skip("opens a window")
	}
	mod := gpu.MustCompileWGSL(testhost.GPUSurfaceSamplesWGSL)
	refuse := refuseSamples(t)
	for _, tc := range []struct {
		name   string
		refuse bool
		counts int // what SurfaceSampleCount reports
	}{{"refused", true, 1}, {"lost", false, 4}} {
		t.Run(tc.name, func(t *testing.T) {
			refuse.Store(tc.refuse)
			defer refuse.Store(false)
			type frame struct {
				width, height int
				rgba          []byte
			}
			var read atomic.Pointer[frame]
			var lost atomic.Int32
			var height *core.Signal[core.Points]
			var post func(func())
			title := "nsgo-native-samples-" + tc.name
			w := startTestWindow(t, func(cx *core.Scope) core.Node {
				cx.SetTitle(title)
				post = cx.Post
				height = core.NewSignal(cx, core.Points(100))
				var pipe *gpu.Pipeline
				return core.View{Children: []core.Node{gpu.View(cx, gpu.ViewProps{
					StyleFunc:   func() core.Style { return core.Style{Width: core.Pt(200), Height: core.Pt(height.Get())} },
					SampleCount: 4,
					DepthFormat: gpu.FormatDepth24Plus,
					OnError: func(err gpu.Error) {
						if err.Code != gpu.ErrOutOfMemory {
							t.Errorf("OnError: %v", err)
						}
						lost.Add(1)
					},
					OnReady: func(dev *gpu.Device) {
						if got := dev.SurfaceSampleCount(); got != tc.counts {
							t.Errorf("SurfaceSampleCount() = %d, want %d", got, tc.counts)
						}
						var err error
						if pipe, err = dev.CreatePipeline(cx, gpu.PipelineDesc{
							Vertex:       gpu.ShaderStage{Module: mod, EntryPoint: "vs_main"},
							Fragment:     gpu.ShaderStage{Module: mod, EntryPoint: "fs_main"},
							DepthStencil: &gpu.DepthStencilState{Format: gpu.FormatDepth24Plus, DepthWrite: true, DepthCompare: gpu.CompareLess},
							Targets:      []gpu.ColorTargetState{{Format: dev.SurfaceFormat()}},
							SampleCount:  dev.SurfaceSampleCount(),
						}); err != nil {
							t.Error(err)
						}
					},
					OnFrame: func(f *gpu.Frame) {
						for i, load := range []gpu.LoadOp{gpu.LoadClear, gpu.LoadLoad} {
							pass := f.BeginRenderPass(gpu.RenderPassDesc{
								ColorAttachments: []gpu.ColorAttachment{{LoadOp: load, ClearColor: core.RGB(0)}},
								DepthStencil:     &gpu.DepthStencilAttachment{DepthLoadOp: load, ClearDepth: 1},
							})
							pass.SetPipeline(pipe)
							pass.Draw(3, uint32(i*3))
							pass.End()
						}
						width, height := f.Size()
						f.Submit()
						f.Device().ReadSurface(func(rgba []byte, err error) {
							if err == nil && len(rgba) == width*height*4 {
								read.Store(&frame{width, height, rgba})
							}
						})
					},
				})}}
			}, Options{Title: title, Width: 200, Height: 200})
			waitForTitle(t, w, title)
			// shows waits for a frame height pixels high of samples samples.
			shows := func(height, samples int) {
				t.Helper()
				for deadline := time.Now().Add(10 * time.Second); ; time.Sleep(20 * time.Millisecond) {
					f := read.Load()
					if f != nil && f.height == height {
						if err := testhost.CheckSurfaceSamples(f.rgba, f.width, samples); err != nil {
							t.Error(err)
						}
						return
					}
					if time.Now().After(deadline) {
						t.Fatalf("no frame %d pixels high", height)
					}
				}
			}
			resize := func(h int) { post(func() { height.Set(core.Points(h)) }) }
			shows(100, tc.counts)
			refuse.Store(true)
			resize(120)
			shows(120, 1)
			resize(130)
			shows(130, 1)
			want := int32(0)
			if tc.counts == 4 {
				want = 1
			}
			if got := lost.Load(); got != want {
				t.Errorf("the view reported the loss %d times, want %d", got, want)
			}
			refuse.Store(false)
			resize(140)
			shows(140, tc.counts)
		})
	}
}
