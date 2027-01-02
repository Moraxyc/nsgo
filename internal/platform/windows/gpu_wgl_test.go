//go:build windows

package windows

import (
	"encoding/binary"
	"errors"
	"slices"
	"sync"
	"sync/atomic"
	"syscall"
	"testing"
	"time"

	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/gpu"
	"github.com/nsgo-dev/nsgo/internal/driver"
	"github.com/nsgo-dev/nsgo/internal/shader/wgsl"
	"github.com/nsgo-dev/nsgo/internal/testhost"
)

// TestWGLComputeCorrectnessAndPipelineCache exercises the Windows WGL OpenGL 4.3+
// hardware compute path end-to-end, covering:
// - consecutive helper calls with integer add/sub immediates (regression for NVIDIA Blackwell CAL bug)
// - dynamically indexed struct array assignments (regression for NVIDIA error C5025)
// - zero-initialized storage buffers without explicit initial data
// - persistent PipelineCache save and warm reload across hardware renderers.
func TestWGLComputeCorrectnessAndPipelineCache(t *testing.T) {
	const src = `
struct Cell {
	i: i32,
	f: f32,
}

struct Entry {
	key: u32,
	val: vec3<f32>,
}

@group(0) @binding(0) var<storage, read_write> out: array<u32>;
@group(0) @binding(1) var<storage, read_write> zeroCheck: array<u32>;

var<private> scratch: array<Entry, 8>;

fn cell(x: f32) -> Cell {
	if (!(abs(x) < 2147483648.0)) {
		return Cell(0, 0.0);
	}
	let f = floor(x);
	return Cell(i32(f), x - f);
}

fn makeEntry(k: u32) -> Entry {
	return Entry(k, vec3<f32>(f32(k), f32(k) * 2.0, 1.0));
}

fn evalCells(p: vec3<f32>, idx: u32) -> u32 {
	let lx = cell(p.x);
	let ly = cell(p.y);
	let lz = cell(p.z);
	scratch[idx & 7u] = makeEntry(u32(lx.i + 1));
	return scratch[idx & 7u].key + u32(ly.i - 1) * 100u + u32(lz.i) * 10000u;
}

@compute @workgroup_size(1)
fn main(@builtin(global_invocation_id) gid: vec3<u32>) {
	let prev = zeroCheck[gid.x];
	zeroCheck[gid.x] = prev + 7u;
	out[gid.x] = evalCells(vec3<f32>(5.3, 7.2, 9.1), gid.x) + prev * 1000000u;
}
`
	mod, err := gpu.CompileWGSL(src)
	if err != nil {
		t.Fatalf("CompileWGSL: %v", err)
	}
	cacheDir := t.TempDir()

	runOnce := func(phase string) {
		r, err := gpu.NewHardwareRenderer(1, 1, gpu.FormatUndefined)
		if errors.Is(err, gpu.ErrUnsupported) {
			t.Skipf("no hardware GPU available: %v", err)
		}
		if err != nil {
			t.Fatalf("%s: NewHardwareRenderer: %v", phase, err)
		}
		defer r.Close()
		dev := r.Device()
		if dev.Adapter().API != gpu.APIOpenGL {
			t.Skipf("host selected %s instead of OpenGL", dev.Adapter().API)
		}
		cache, err := gpu.NewPipelineCache(cacheDir)
		if err != nil {
			t.Fatalf("%s: NewPipelineCache: %v", phase, err)
		}
		dev.SetPipelineCache(cache)

		bgl, err := dev.CreateBindGroupLayout(nil, []gpu.BindGroupLayoutEntry{
			{Binding: 0, Visibility: gpu.StageCompute, Type: gpu.BindingStorage},
			{Binding: 1, Visibility: gpu.StageCompute, Type: gpu.BindingStorage},
		})
		if err != nil {
			t.Fatalf("%s: CreateBindGroupLayout: %v", phase, err)
		}
		pipe, err := dev.CreateComputePipeline(nil, gpu.ComputePipelineDesc{
			Compute: gpu.ShaderStage{Module: mod, EntryPoint: "main"},
			Layouts: []*gpu.BindGroupLayout{bgl},
		})
		if err != nil {
			t.Fatalf("%s: CreateComputePipeline: %v", phase, err)
		}
		outBuf, err := dev.CreateBuffer(nil, gpu.BufferDesc{
			Size:  16,
			Usage: gpu.UsageStorage | gpu.UsageCopySrc,
		})
		if err != nil {
			t.Fatalf("%s: CreateBuffer out: %v", phase, err)
		}
		zeroBuf, err := dev.CreateBuffer(nil, gpu.BufferDesc{
			Size:  16,
			Usage: gpu.UsageStorage | gpu.UsageCopySrc,
		})
		if err != nil {
			t.Fatalf("%s: CreateBuffer zeroCheck: %v", phase, err)
		}
		bg, err := dev.CreateBindGroup(nil, bgl, []gpu.BindGroupEntry{
			{Binding: 0, Buffer: outBuf},
			{Binding: 1, Buffer: zeroBuf},
		})
		if err != nil {
			t.Fatalf("%s: CreateBindGroup: %v", phase, err)
		}
		enc := dev.BeginEncoder()
		pass := enc.BeginComputePass()
		pass.SetPipeline(pipe)
		pass.SetBindGroup(0, bg)
		pass.Dispatch(4, 1, 1)
		pass.End()
		dev.Submit(enc.Finish())

		var outData, zeroData []byte
		var outErr, zeroErr error
		dev.ReadBuffer(outBuf, 0, 16, func(data []byte, err error) {
			outData = append([]byte(nil), data...)
			outErr = err
		})
		dev.ReadBuffer(zeroBuf, 0, 16, func(data []byte, err error) {
			zeroData = append([]byte(nil), data...)
			zeroErr = err
		})
		r.WaitIdle()
		if err := r.LastError(); err != nil {
			t.Fatalf("%s: LastError: %v", phase, err)
		}
		if outErr != nil || zeroErr != nil {
			t.Fatalf("%s: ReadBuffer errors: out=%v zero=%v", phase, outErr, zeroErr)
		}
		// lx.i=5 -> lx.i+1=6; ly.i=7 -> ly.i-1=6; lz.i=9 -> 90606; prev must be 0.
		const want = uint32(90606)
		for i := range 4 {
			got := binary.LittleEndian.Uint32(outData[i*4:])
			if got != want {
				t.Errorf("%s: out[%d] = %d, want %d", phase, i, got, want)
			}
			gotZ := binary.LittleEndian.Uint32(zeroData[i*4:])
			if gotZ != 7 {
				t.Errorf("%s: zeroCheck[%d] = %d, want 7 (uninitialized buffer not zeroed)", phase, i, gotZ)
			}
		}
	}

	runOnce("cold")
	runOnce("warm")
}

// TestWGLRunnerOffscreenPresentAndResize verifies that wglRunner creates a hardware
// OpenGL 4.3+ context, clears and presents BGRA8 pixels via the swapchain callback,
// and handles resize cleanly.
func TestWGLRunnerOffscreenPresentAndResize(t *testing.T) {
	var mu sync.Mutex
	var lastFrame wglSurfaceFrame
	var presentCount int
	cfg := driver.GPUViewConfig{
		ColorFormat:    driver.GPUFormatBGRA8Unorm,
		SampleCount:    1,
		FramesInFlight: 2,
	}
	runner, err := newWGLRunner(cfg, 8, 8, func(*driver.GPUEvent) {}, func(f wglSurfaceFrame) {
		mu.Lock()
		lastFrame = wglSurfaceFrame{
			width:  f.width,
			height: f.height,
			bgra:   append([]byte(nil), f.bgra...),
		}
		presentCount++
		mu.Unlock()
	})
	if err != nil {
		t.Skipf("hardware WGL OpenGL 4.3+ unavailable: %v", err)
	}
	defer runner.Release()

	ev := runner.Ready()
	if ev == nil || ev.Adapter.API != "opengl" {
		t.Fatalf("Ready = %+v, want Adapter.API opengl", ev)
	}

	// Frame 1: clear to solid red (RGBA = 1,0,0,1 -> BGRA = 0,0,255,255).
	runner.Submit(driver.GPUFrame{
		Passes: []driver.GPUPass{{
			ColorAttachments: []driver.GPUColorAttachment{{
				LoadOp:     driver.GPULoadClear,
				StoreOp:    driver.GPUStoreStore,
				ClearColor: driver.RGBA(0xFF0000, 1),
			}},
		}},
		Present: true,
	})
	runner.Wait()

	mu.Lock()
	f1 := lastFrame
	c1 := presentCount
	mu.Unlock()
	if c1 != 1 || f1.width != 8 || f1.height != 8 || len(f1.bgra) != 8*8*4 {
		t.Fatalf("frame 1 present = (count=%d, %dx%d, %d bytes), want (1, 8x8, 256)", c1, f1.width, f1.height, len(f1.bgra))
	}
	if f1.bgra[0] != 0 || f1.bgra[1] != 0 || f1.bgra[2] != 255 || f1.bgra[3] != 255 {
		t.Fatalf("frame 1 BGRA[0] = (%d,%d,%d,%d), want (0,0,255,255)", f1.bgra[0], f1.bgra[1], f1.bgra[2], f1.bgra[3])
	}

	// Resize to 16x12 and clear to solid blue (RGBA = 0,0,1,1 -> BGRA = 255,0,0,255).
	runner.Resize(16, 12)
	runner.Submit(driver.GPUFrame{
		Passes: []driver.GPUPass{{
			ColorAttachments: []driver.GPUColorAttachment{{
				LoadOp:     driver.GPULoadClear,
				StoreOp:    driver.GPUStoreStore,
				ClearColor: driver.RGBA(0x0000FF, 1),
			}},
		}},
		Present: true,
	})
	runner.Wait()

	mu.Lock()
	f2 := lastFrame
	c2 := presentCount
	mu.Unlock()
	if c2 != 2 || f2.width != 16 || f2.height != 12 || len(f2.bgra) != 16*12*4 {
		t.Fatalf("frame 2 present = (count=%d, %dx%d, %d bytes), want (2, 16x12, 768)", c2, f2.width, f2.height, len(f2.bgra))
	}
	if f2.bgra[0] != 255 || f2.bgra[1] != 0 || f2.bgra[2] != 0 || f2.bgra[3] != 255 {
		t.Fatalf("frame 2 BGRA[0] = (%d,%d,%d,%d), want (255,0,0,255)", f2.bgra[0], f2.bgra[1], f2.bgra[2], f2.bgra[3])
	}
}

// TestWGLRunnerReportsTheSamplesItGot checks that the ready event names the samples a surface of 4 draws with, and that one OpenGL refuses them at a new size says so and draws single sampled, depth buffer included, until a size it can have (#6722).
func TestWGLRunnerReportsTheSamplesItGot(t *testing.T) {
	prog, err := wgsl.CompilePipeline(testhost.GPUSurfaceSamplesWGSL)
	if err != nil {
		t.Fatal(err)
	}
	var events []*driver.GPUEvent
	r, err := newWGLRunner(driver.GPUViewConfig{SampleCount: 4, DepthFormat: driver.GPUFormatDepth24Plus}, 32, 24, func(ev *driver.GPUEvent) { events = append(events, ev) }, nil)
	if err != nil {
		t.Skipf("hardware WGL OpenGL 4.3+ unavailable: %v", err)
	}
	defer r.Release()
	ready := r.Ready()
	if ready.SurfaceSamples != 4 {
		t.Fatalf("the surface has %d samples, want 4", ready.SurfaceSamples)
	}
	r.Submit(driver.GPUFrame{Ops: []driver.GPUResourceOp{testhost.SurfaceSamplesPipeline(driver.GPUShaderStage{IR: prog.IR}, ready.SurfaceFormat, 4)}})
	draw := func(width, samples int, before ...driver.GPUEventKind) {
		t.Helper()
		r.Submit(testhost.SurfaceSamplesFrame(ready.Generation))
		r.Wait()
		var kinds []driver.GPUEventKind
		for _, ev := range events {
			kinds = append(kinds, ev.Kind)
		}
		if want := append(before, driver.GPUEventReadback); !slices.Equal(kinds, want) {
			t.Fatalf("event kinds %v, want %v", kinds, want)
		}
		if err := testhost.CheckSurfaceSamples(events[len(events)-1].Pixels, width, samples); err != nil {
			t.Error(err)
		}
		events = nil
	}
	draw(32, 4)
	var storage uintptr
	r.work <- func() {
		storage = r.api.renderbufferStorageMultisample
		// Giving the renderbuffer no storage leaves its framebuffer incomplete.
		r.api.renderbufferStorageMultisample = syscall.NewCallback(func(_, _, _, _, _ uintptr) uintptr { return 0 })
	}
	r.Resize(40, 28)
	draw(40, 1, driver.GPUEventResize, driver.GPUEventError)
	r.work <- func() { r.api.renderbufferStorageMultisample = storage }
	r.Resize(48, 28)
	draw(48, 4, driver.GPUEventResize)
}

// TestGPUViewWGLOutOfMemoryRecoversInWindow verifies end-to-end inside a real
// Win32 window and core engine that a WGL gpu.View reporting LostOutOfMemory
// tears down the lost context, triggers OnDeviceLost, recreates a new device
// (either a fresh WGL runner or a Direct3D 11 fallback), invokes OnReady and
// OnDeviceRestored again with a bumped generation, and resumes rendering (#5507).
func TestGPUViewWGLOutOfMemoryRecoversInWindow(t *testing.T) {
	if testing.Short() {
		t.Skip("opens a window")
	}

	t.Run("recreate_wgl", func(t *testing.T) {
		origNew := newWGLViewRunnerFn
		t.Cleanup(func() { newWGLViewRunnerFn = origNew })

		var (
			mu       sync.Mutex
			gls      []*fakeWGLGL
			readyCh  = make(chan *gpu.Device, 4)
			restored = make(chan *gpu.Device, 4)
			lostCh   = make(chan gpu.DeviceLostEvent, 4)
			gen2Draw = make(chan struct{}, 1)
			oomSent  atomic.Bool
			frames1  atomic.Int32
		)
		newWGLViewRunnerFn = func(cfg driver.GPUViewConfig, gen uint32, w, h int, emit func(*driver.GPUEvent), onPresent func(wglSurfaceFrame), onLost func(*wglRunner)) (*wglRunner, error) {
			gl := &fakeWGLGL{}
			mu.Lock()
			gls = append(gls, gl)
			mu.Unlock()
			return newFakeWGLRunner(cfg, gen, w, h, gl, emit, onPresent, onLost), nil
		}

		app := func(cx *core.Scope) core.Node {
			return gpu.View(cx, gpu.ViewProps{
				Style: core.Style{Width: driver.Pt(96), Height: driver.Pt(64)},
				OnReady: func(dev *gpu.Device) {
					select {
					case readyCh <- dev:
					default:
					}
				},
				OnDeviceRestored: func(dev *gpu.Device) {
					select {
					case restored <- dev:
					default:
					}
				},
				OnDeviceLost: func(ev gpu.DeviceLostEvent) {
					select {
					case lostCh <- ev:
					default:
					}
				},
				OnFrame: func(f *gpu.Frame) {
					pass := f.BeginRenderPass(gpu.RenderPassDesc{})
					pass.ClearColor(core.RGB(0x20a040))
					pass.End()
					f.Submit()
					if f.Device().Generation() == 1 {
						frames1.Add(1)
						if oomSent.CompareAndSwap(false, true) {
							mu.Lock()
							if len(gls) > 0 {
								gls[0].oom.Store(true)
							}
							mu.Unlock()
						}
					} else if f.Device().Generation() >= 2 {
						select {
						case gen2Draw <- struct{}{}:
						default:
						}
					}
				},
			})
		}

		hwnd := startAppWith(t, app, Options{Title: "nsgo-wgl-oom-recreate", Width: 160, Height: 120})

		var dev1 *gpu.Device
		select {
		case dev1 = <-readyCh:
		case <-time.After(10 * time.Second):
			t.Fatal("timed out waiting for initial OnReady")
		}
		if dev1.Generation() != 1 || dev1.Adapter().API != gpu.APIOpenGL {
			t.Fatalf("initial device = gen %d API %v, want gen 1 opengl", dev1.Generation(), dev1.Adapter().API)
		}

		select {
		case lost := <-lostCh:
			if lost.Reason != gpu.LostOutOfMemory {
				t.Fatalf("OnDeviceLost reason = %v, want LostOutOfMemory", lost.Reason)
			}
		case <-time.After(10 * time.Second):
			var clears int
			var life driver.Lifecycle
			var wglLost bool
			mu.Lock()
			if len(gls) > 0 {
				gls[0].mu.Lock()
				clears = gls[0].clearCount
				gls[0].mu.Unlock()
			}
			mu.Unlock()
			onMain(t, hwnd, func(w *window) {
				life = w.env.Lifecycle
				for _, v := range w.gpuViews {
					if v != nil && v.gpuView != nil {
						wglLost = v.gpuView.wglLost
					}
				}
			})
			t.Fatalf("timed out waiting for OnDeviceLost (frames1=%d oomSent=%v clears=%d life=%v wglLost=%v)", frames1.Load(), oomSent.Load(), clears, life, wglLost)
		}

		var dev2 *gpu.Device
		select {
		case dev2 = <-readyCh:
		case <-time.After(10 * time.Second):
			t.Fatal("timed out waiting for recovered OnReady")
		}
		if dev2.Generation() != 2 || dev2.Adapter().API != gpu.APIOpenGL {
			t.Fatalf("recovered device = gen %d API %v, want gen 2 opengl", dev2.Generation(), dev2.Adapter().API)
		}

		select {
		case rdev := <-restored:
			if rdev.Generation() != 2 {
				t.Fatalf("OnDeviceRestored gen = %d, want 2", rdev.Generation())
			}
		case <-time.After(10 * time.Second):
			t.Fatal("timed out waiting for OnDeviceRestored")
		}

		select {
		case <-gen2Draw:
		case <-time.After(10 * time.Second):
			t.Fatal("timed out waiting for gen-2 OnFrame after recovery")
		}
	})

	t.Run("fallback_d3d11", func(t *testing.T) {
		if !gpuAvailable() {
			t.Skip("Direct3D 11 unavailable")
		}
		origNew := newWGLViewRunnerFn
		t.Cleanup(func() { newWGLViewRunnerFn = origNew })

		var (
			mu       sync.Mutex
			gl1      *fakeWGLGL
			calls    int
			readyCh  = make(chan *gpu.Device, 4)
			lostCh   = make(chan gpu.DeviceLostEvent, 4)
			pixelsCh = make(chan []byte, 1)
			oomSent  atomic.Bool
			readSent atomic.Bool
		)
		newWGLViewRunnerFn = func(cfg driver.GPUViewConfig, gen uint32, w, h int, emit func(*driver.GPUEvent), onPresent func(wglSurfaceFrame), onLost func(*wglRunner)) (*wglRunner, error) {
			mu.Lock()
			calls++
			c := calls
			mu.Unlock()
			if c == 1 {
				gl := &fakeWGLGL{}
				mu.Lock()
				gl1 = gl
				mu.Unlock()
				return newFakeWGLRunner(cfg, gen, w, h, gl, emit, onPresent, onLost), nil
			}
			return nil, errors.New("simulated WGL unavailable after OOM")
		}

		app := func(cx *core.Scope) core.Node {
			return gpu.View(cx, gpu.ViewProps{
				Style: core.Style{Width: driver.Pt(64), Height: driver.Pt(48)},
				OnReady: func(dev *gpu.Device) {
					select {
					case readyCh <- dev:
					default:
					}
				},
				OnDeviceLost: func(ev gpu.DeviceLostEvent) {
					select {
					case lostCh <- ev:
					default:
					}
				},
				OnFrame: func(f *gpu.Frame) {
					pass := f.BeginRenderPass(gpu.RenderPassDesc{})
					pass.ClearColor(core.RGB(0x00FF00))
					pass.End()
					f.Submit()
					if f.Device().Generation() == 1 && oomSent.CompareAndSwap(false, true) {
						mu.Lock()
						if gl1 != nil {
							gl1.oom.Store(true)
						}
						mu.Unlock()
					} else if f.Device().Generation() >= 2 && readSent.CompareAndSwap(false, true) {
						f.Device().ReadSurface(func(rgba []byte, err error) {
							if err != nil {
								return
							}
							select {
							case pixelsCh <- append([]byte(nil), rgba...):
							default:
							}
						})
					}
				},
			})
		}

		_ = startAppWith(t, app, Options{Title: "nsgo-wgl-oom-d3d11-fallback", Width: 160, Height: 120})

		select {
		case dev1 := <-readyCh:
			if dev1.Generation() != 1 || dev1.Adapter().API != gpu.APIOpenGL {
				t.Fatalf("initial device = gen %d API %v, want gen 1 opengl", dev1.Generation(), dev1.Adapter().API)
			}
		case <-time.After(10 * time.Second):
			t.Fatal("timed out waiting for initial OnReady")
		}

		select {
		case lost := <-lostCh:
			if lost.Reason != gpu.LostOutOfMemory {
				t.Fatalf("OnDeviceLost reason = %v, want LostOutOfMemory", lost.Reason)
			}
		case <-time.After(10 * time.Second):
			t.Fatal("timed out waiting for OnDeviceLost")
		}

		select {
		case dev2 := <-readyCh:
			if dev2.Generation() != 2 || dev2.Adapter().API != gpu.APIDirect3D11 {
				t.Fatalf("fallback device = gen %d API %v, want gen 2 direct3d11", dev2.Generation(), dev2.Adapter().API)
			}
		case <-time.After(10 * time.Second):
			t.Fatal("timed out waiting for D3D11 fallback OnReady")
		}

		select {
		case px := <-pixelsCh:
			if len(px) < 4 || px[0] != 0 || px[1] != 255 || px[2] != 0 || px[3] != 255 {
				t.Fatalf("fallback D3D11 ReadSurface pixel[0] = %v, want [0 255 0 255]", px[:min(4, len(px))])
			}
		case <-time.After(10 * time.Second):
			t.Fatal("timed out waiting for D3D11 fallback ReadSurface")
		}
	})

	t.Run("hardware_wgl", func(t *testing.T) {
		var (
			readyCh  = make(chan *gpu.Device, 4)
			lostCh   = make(chan gpu.DeviceLostEvent, 4)
			pixelsCh = make(chan []byte, 1)
			readSent atomic.Bool
		)
		app := func(cx *core.Scope) core.Node {
			return gpu.View(cx, gpu.ViewProps{
				Style: core.Style{Width: driver.Pt(64), Height: driver.Pt(48)},
				OnReady: func(dev *gpu.Device) {
					select {
					case readyCh <- dev:
					default:
					}
				},
				OnDeviceLost: func(ev gpu.DeviceLostEvent) {
					select {
					case lostCh <- ev:
					default:
					}
				},
				OnFrame: func(f *gpu.Frame) {
					pass := f.BeginRenderPass(gpu.RenderPassDesc{})
					pass.ClearColor(core.RGB(0x00FF00))
					pass.End()
					f.Submit()
					if f.Device().Generation() >= 2 && readSent.CompareAndSwap(false, true) {
						f.Device().ReadSurface(func(rgba []byte, err error) {
							if err != nil {
								return
							}
							select {
							case pixelsCh <- append([]byte(nil), rgba...):
							default:
							}
						})
					}
				},
			})
		}

		hwnd := startAppWith(t, app, Options{Title: "nsgo-wgl-oom-hardware", Width: 160, Height: 120})

		var dev1 *gpu.Device
		select {
		case dev1 = <-readyCh:
		case <-time.After(10 * time.Second):
			t.Skip("GPU view never became ready")
		}
		if dev1.Adapter().API != gpu.APIOpenGL {
			t.Skipf("host selected %v instead of hardware WGL OpenGL 4.3+", dev1.Adapter().API)
		}

		// Inject GL_OUT_OF_MEMORY (0x0505) on the live hardware WGL runner's render thread.
		var injected bool
		onMain(t, hwnd, func(w *window) {
			for _, v := range w.gpuViews {
				if v != nil && v.gpuView != nil && v.gpuView.wgl != nil {
					r := v.gpuView.wgl
					r.work <- func() {
						r.api.getError = syscall.NewCallback(func() uintptr { return 0x0505 })
					}
					injected = true
					break
				}
			}
		})
		if !injected {
			t.Fatal("could not locate live WGL runner to inject GL_OUT_OF_MEMORY")
		}

		select {
		case lost := <-lostCh:
			if lost.Reason != gpu.LostOutOfMemory {
				t.Fatalf("OnDeviceLost reason = %v, want LostOutOfMemory", lost.Reason)
			}
		case <-time.After(10 * time.Second):
			t.Fatal("timed out waiting for hardware WGL OnDeviceLost")
		}

		select {
		case dev2 := <-readyCh:
			if dev2.Generation() <= dev1.Generation() {
				t.Fatalf("recovered gen = %d, want > %d", dev2.Generation(), dev1.Generation())
			}
		case <-time.After(10 * time.Second):
			t.Fatal("timed out waiting for hardware WGL recovered OnReady")
		}

		select {
		case px := <-pixelsCh:
			if len(px) < 4 || px[0] != 0 || px[1] != 255 || px[2] != 0 || px[3] != 255 {
				t.Fatalf("recovered hardware WGL ReadSurface pixel[0] = %v, want [0 255 0 255]", px[:min(4, len(px))])
			}
		case <-time.After(10 * time.Second):
			t.Fatal("timed out waiting for recovered hardware WGL ReadSurface")
		}
	})
}
