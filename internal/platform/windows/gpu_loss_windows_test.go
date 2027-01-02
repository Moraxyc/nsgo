//go:build windows

package windows

import (
	"context"
	"errors"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/nsgo-dev/nsgo/internal/driver"
	"github.com/nsgo-dev/nsgo/internal/platform/glgpu"
)

// fakeWGLGL is a minimal glgpu.API mock that records clears, fills ReadPixels
// with the cleared color, counts released GL handles, and injects
// GL_OUT_OF_MEMORY (0x0505) on demand.
type fakeWGLGL struct {
	glgpu.API
	oom atomic.Bool

	mu              sync.Mutex
	nextID          uint32
	clearRGBA       [4]byte
	deletedBuffers  int
	deletedTextures int
	deletedFBOs     int
	clearCount      int
}

func (g *fakeWGLGL) GetIntegerv(uint32) int32 { return 0 }
func (g *fakeWGLGL) GetError() uint32 {
	if g.oom.Load() {
		return 0x0505
	}
	return 0
}
func (g *fakeWGLGL) GenBuffer() uint32 {
	g.mu.Lock()
	defer g.mu.Unlock()
	g.nextID++
	return g.nextID
}
func (g *fakeWGLGL) DeleteBuffer(uint32) {
	g.mu.Lock()
	g.deletedBuffers++
	g.mu.Unlock()
}
func (g *fakeWGLGL) BindBuffer(uint32, uint32)              {}
func (g *fakeWGLGL) BufferData(uint32, int, []byte, uint32) {}
func (g *fakeWGLGL) GenTexture() uint32 {
	g.mu.Lock()
	defer g.mu.Unlock()
	g.nextID++
	return g.nextID
}
func (g *fakeWGLGL) DeleteTexture(uint32) {
	g.mu.Lock()
	g.deletedTextures++
	g.mu.Unlock()
}
func (g *fakeWGLGL) BindTexture(uint32, uint32) {}
func (g *fakeWGLGL) TexImage2D(uint32, int32, int32, int32, int32, int32, uint32, uint32, []byte) {
}
func (g *fakeWGLGL) TexParameteri(uint32, uint32, int32) {}
func (g *fakeWGLGL) GenFramebuffer() uint32 {
	g.mu.Lock()
	defer g.mu.Unlock()
	g.nextID++
	return g.nextID
}
func (g *fakeWGLGL) DeleteFramebuffer(uint32) {
	g.mu.Lock()
	g.deletedFBOs++
	g.mu.Unlock()
}
func (g *fakeWGLGL) BindFramebuffer(uint32, uint32)                             {}
func (g *fakeWGLGL) FramebufferTexture2D(uint32, uint32, uint32, uint32, int32) {}
func (g *fakeWGLGL) CheckFramebufferStatus(uint32) uint32                       { return glgpu.GLFramebufferComplete }
func (g *fakeWGLGL) DrawBuffers([]uint32)                                       {}
func (g *fakeWGLGL) BindVertexArray(uint32)                                     {}
func (g *fakeWGLGL) UseProgram(uint32)                                          {}
func (g *fakeWGLGL) Viewport(int32, int32, int32, int32)                        {}
func (g *fakeWGLGL) DepthRangef(float32, float32)                               {}
func (g *fakeWGLGL) Scissor(int32, int32, int32, int32)                         {}
func (g *fakeWGLGL) Enable(uint32)                                              {}
func (g *fakeWGLGL) Disable(uint32)                                             {}
func (g *fakeWGLGL) CullFace(uint32)                                            {}
func (g *fakeWGLGL) FrontFace(uint32)                                           {}
func (g *fakeWGLGL) ColorMask(bool, bool, bool, bool)                           {}
func (g *fakeWGLGL) DepthMask(bool)                                             {}
func (g *fakeWGLGL) DepthFunc(uint32)                                           {}
func (g *fakeWGLGL) PolygonOffset(float32, float32)                             {}
func (g *fakeWGLGL) BlendFuncSeparate(uint32, uint32, uint32, uint32)           {}
func (g *fakeWGLGL) BlendEquationSeparate(uint32, uint32)                       {}
func (g *fakeWGLGL) BlendColor(float32, float32, float32, float32)              {}
func (g *fakeWGLGL) ClearDepthf(float32)                                        {}
func (g *fakeWGLGL) ClearStencil(int32)                                         {}
func (g *fakeWGLGL) ReadBuffer(uint32)                                          {}
func (g *fakeWGLGL) PixelStorei(uint32, int32)                                  {}
func (g *fakeWGLGL) DeleteSampler(uint32)                                       {}
func (g *fakeWGLGL) DeleteVertexArray(uint32)                                   {}
func (g *fakeWGLGL) DeleteProgram(uint32)                                       {}
func (g *fakeWGLGL) DeleteRenderbuffer(uint32)                                  {}
func (g *fakeWGLGL) ClearColor(r, gr, b, a float32) {
	g.mu.Lock()
	g.clearRGBA = [4]byte{byte(r*255 + 0.5), byte(gr*255 + 0.5), byte(b*255 + 0.5), byte(a*255 + 0.5)}
	g.mu.Unlock()
}
func (g *fakeWGLGL) ClearBufferfv(_ uint32, _ int32, v *[4]float32) {
	if v != nil {
		g.ClearColor(v[0], v[1], v[2], v[3])
	}
}
func (g *fakeWGLGL) Clear(uint32) {
	g.mu.Lock()
	g.clearCount++
	g.mu.Unlock()
}
func (g *fakeWGLGL) ReadPixels(_, _, width, height int32, format, _ uint32, dst []byte) {
	g.mu.Lock()
	c := g.clearRGBA
	g.mu.Unlock()
	n := int(width * height)
	for i := range n {
		off := i * 4
		if off+4 > len(dst) {
			break
		}
		if format == wglGLBGRA {
			dst[off], dst[off+1], dst[off+2], dst[off+3] = c[2], c[1], c[0], c[3]
		} else {
			dst[off], dst[off+1], dst[off+2], dst[off+3] = c[0], c[1], c[2], c[3]
		}
	}
}

func newFakeWGLRunner(cfg driver.GPUViewConfig, gen uint32, w, h int, gl *fakeWGLGL, emit func(*driver.GPUEvent), onPresent func(wglSurfaceFrame), onLost func(*wglRunner)) *wglRunner {
	if gen == 0 {
		gen = 1
	}
	if w <= 0 {
		w = 1
	}
	if h <= 0 {
		h = 1
	}
	sctx, scancel := context.WithCancel(context.Background())
	lim := driver.DefaultGPULimits()
	r := &wglRunner{
		work:         make(chan func(), 64),
		done:         make(chan struct{}),
		emit:         emit,
		onPresent:    onPresent,
		onLost:       onLost,
		cfg:          cfg,
		generation:   gen,
		width:        int32(w),
		height:       int32(h),
		sourceCtx:    sctx,
		sourceCancel: scancel,
		gl:           glgpu.NewContext(gl, false, gen, lim, driver.GPUFeatures{}),
		fbo:          1,
		color:        2,
		single:       true,
		ready: &driver.GPUEvent{
			Kind:              driver.GPUEventDeviceReady,
			Generation:        gen,
			Width:             w,
			Height:            h,
			SurfaceFormat:     driver.GPUFormatRGBA8Unorm,
			SurfaceColorSpace: driver.GPUColorSpaceSRGB,
			SurfaceSamples:    1,
			Limits:            lim,
			Adapter: driver.GPUAdapterInfo{
				API:         driver.GPUAPIOpenGL,
				Vendor:      "Mock",
				Description: "Mock WGL GPU",
			},
		},
	}
	go func() {
		defer close(r.done)
		for fn := range r.work {
			fn()
		}
		r.stop()
	}()
	return r
}

func saveWGLRecoveryGlobals(t *testing.T) {
	t.Helper()
	origNew := newWGLViewRunnerFn
	origPost := postGPUMessageFn
	origDispatch := dispatchGPUEventFn
	origTearing := wglAllowsTearingFn
	origAfter := wglRecoverAfterFn
	origNow := deviceLostNowFn
	origInvalidate := invalidateRectFn
	t.Cleanup(func() {
		newWGLViewRunnerFn = origNew
		postGPUMessageFn = origPost
		dispatchGPUEventFn = origDispatch
		wglAllowsTearingFn = origTearing
		wglRecoverAfterFn = origAfter
		deviceLostNowFn = origNow
		invalidateRectFn = origInvalidate
	})
	wglAllowsTearingFn = func() bool { return true }
	invalidateRectFn = func(uintptr) {}
}

func swapClearFrame(viewID driver.NodeID, gen uint32, col driver.Color, onComplete func()) driver.GPUFrame {
	return driver.GPUFrame{
		ViewID:     viewID,
		Generation: gen,
		Present:    true,
		Passes: []driver.GPUPass{{
			ColorAttachments: []driver.GPUColorAttachment{{
				LoadOp:     driver.GPULoadClear,
				StoreOp:    driver.GPUStoreStore,
				ClearColor: col,
			}},
		}},
		OnComplete: onComplete,
	}
}

func waitSignal(t *testing.T, ch <-chan struct{}, what string) {
	t.Helper()
	select {
	case <-ch:
	case <-time.After(3 * time.Second):
		t.Fatalf("timed out waiting for %s", what)
	}
}

func TestWGLOutOfMemoryRecoversWithNewRunner(t *testing.T) {
	saveWGLRecoveryGlobals(t)

	var (
		mu      sync.Mutex
		events  []*driver.GPUEvent
		runners []*wglRunner
		gls     []*fakeWGLGL
	)
	woke := make(chan struct{}, 16)
	postGPUMessageFn = func(uintptr) uintptr {
		select {
		case woke <- struct{}{}:
		default:
		}
		return 1
	}
	dispatchGPUEventFn = func(_ *window, _ driver.NodeID, ev *driver.GPUEvent) {
		mu.Lock()
		events = append(events, ev)
		mu.Unlock()
	}
	newWGLViewRunnerFn = func(cfg driver.GPUViewConfig, gen uint32, w, h int, emit func(*driver.GPUEvent), onPresent func(wglSurfaceFrame), onLost func(*wglRunner)) (*wglRunner, error) {
		gl := &fakeWGLGL{}
		r := newFakeWGLRunner(cfg, gen, w, h, gl, emit, onPresent, onLost)
		mu.Lock()
		gls = append(gls, gl)
		runners = append(runners, r)
		mu.Unlock()
		return r, nil
	}

	v := &view{id: 1, kind: driver.KindGPU, frame: driver.Bounds{Size: driver.Size{Width: 16, Height: 12}}}
	w := &window{
		hwnd:     0x1234,
		scale:    1,
		views:    []*view{nil, v},
		gpuViews: map[driver.NodeID]*view{},
	}
	gv := w.newGPUView(v)
	v.gpuView = gv
	t.Cleanup(func() { gv.release() })

	if !gv.mountOrResize(16, 12) {
		t.Fatal("mountOrResize returned false")
	}
	if gv.wgl == nil || gv.wglGen != 1 {
		t.Fatalf("initial WGL state: wgl=%v gen=%d, want non-nil gen 1", gv.wgl != nil, gv.wglGen)
	}

	// Render a healthy frame on generation 1.
	done1 := make(chan struct{})
	w.SubmitGPU(swapClearFrame(1, 1, driver.RGBA(0xFF0000, 1), func() { close(done1) }))
	w.processGPUFrames()
	waitSignal(t, done1, "gen 1 frame completion")
	waitSignal(t, woke, "gen 1 present wake")
	w.processGPUFrames()

	// Trigger GL_OUT_OF_MEMORY on generation 1 and queue two frames so we verify
	// both fences complete and recovery starts a fresh WGL runner on generation 2.
	gls[0].oom.Store(true)
	done2 := make(chan struct{})
	done3 := make(chan struct{})
	w.SubmitGPU(swapClearFrame(1, 1, driver.RGBA(0x00FF00, 1), func() { close(done2) }))
	w.SubmitGPU(swapClearFrame(1, 1, driver.RGBA(0x00FF00, 1), func() { close(done3) }))
	w.processGPUFrames()
	waitSignal(t, done2, "OOM frame completion")
	waitSignal(t, done3, "queued post-OOM frame completion")
	waitSignal(t, woke, "WGL lost wake")

	// Queue a stale generation-1 frame right before processing recovery.
	var staleCompleted atomic.Int32
	w.SubmitGPU(swapClearFrame(1, 1, driver.RGBA(0x112233, 1), func() { staleCompleted.Add(1) }))
	w.processGPUFrames()

	if gv.wgl == nil || gv.wgl == runners[0] || gv.wglGen != 2 || gv.wglLost {
		t.Fatalf("post-recovery WGL state: same=%v gen=%d lost=%v, want new runner gen 2", gv.wgl == runners[0], gv.wglGen, gv.wglLost)
	}
	gls[0].mu.Lock()
	delFBO, delTex := gls[0].deletedFBOs, gls[0].deletedTextures
	gls[0].mu.Unlock()
	if delFBO == 0 || delTex == 0 {
		t.Fatalf("lost runner GL resources not released: deletedFBOs=%d deletedTextures=%d", delFBO, delTex)
	}

	// Wait for the stale gen-1 frame routed to gen-2 runner to complete as a no-op.
	gv.wgl.Wait()
	if got := staleCompleted.Load(); got != 1 {
		t.Fatalf("stale gen-1 frame OnComplete = %d, want 1", got)
	}
	gls[1].mu.Lock()
	staleClears := gls[1].clearCount
	gls[1].mu.Unlock()
	if staleClears != 0 {
		t.Fatalf("stale gen-1 frame drew on gen-2 runner (%d clears)", staleClears)
	}

	// Verify strict event order: Ready(1) -> Error(OutOfMemory) -> DeviceLost(1, OOM) -> Ready(2, opengl).
	mu.Lock()
	gotEvents := append([]*driver.GPUEvent(nil), events...)
	mu.Unlock()
	if len(gotEvents) != 4 {
		t.Fatalf("got %d events (%+v), want 4", len(gotEvents), gotEvents)
	}
	if gotEvents[0].Kind != driver.GPUEventDeviceReady || gotEvents[0].Generation != 1 || gotEvents[0].Adapter.API != driver.GPUAPIOpenGL {
		t.Errorf("event[0] = %+v, want Ready gen=1 opengl", gotEvents[0])
	}
	if gotEvents[1].Kind != driver.GPUEventError || gotEvents[1].Generation != 1 || gotEvents[1].ErrorCode != driver.GPUErrorOutOfMemory {
		t.Errorf("event[1] = %+v, want Error gen=1 OutOfMemory", gotEvents[1])
	}
	if gotEvents[2].Kind != driver.GPUEventDeviceLost || gotEvents[2].Generation != 1 || gotEvents[2].LostReason != driver.GPULostOutOfMemory {
		t.Errorf("event[2] = %+v, want DeviceLost gen=1 LostOutOfMemory", gotEvents[2])
	}
	if gotEvents[3].Kind != driver.GPUEventDeviceReady || gotEvents[3].Generation != 2 || gotEvents[3].Adapter.API != driver.GPUAPIOpenGL {
		t.Errorf("event[3] = %+v, want Ready gen=2 opengl", gotEvents[3])
	}

	// Render a new frame on generation 2 and verify it presents blue pixels.
	done4 := make(chan struct{})
	w.SubmitGPU(swapClearFrame(1, 2, driver.RGBA(0x0000FF, 1), func() { close(done4) }))
	w.processGPUFrames()
	waitSignal(t, done4, "gen 2 frame completion")
	gv.wgl.Wait()
	w.processGPUFrames()

	gv.glMu.Lock()
	frame := gv.glFrame
	gv.glMu.Unlock()
	if frame.width != 16 || frame.height != 12 || len(frame.bgra) != 16*12*4 {
		t.Fatalf("gen-2 presented frame = %dx%d (%d bytes), want 16x12 (%d bytes)", frame.width, frame.height, len(frame.bgra), 16*12*4)
	}
	if frame.bgra[0] != 255 || frame.bgra[1] != 0 || frame.bgra[2] != 0 || frame.bgra[3] != 255 {
		t.Fatalf("gen-2 presented BGRA[0] = %v, want [255 0 0 255]", frame.bgra[:4])
	}
}

func TestWGLOutOfMemoryFallsBackToD3D11WhenWGLUnavailable(t *testing.T) {
	saveWGLRecoveryGlobals(t)

	var (
		mu     sync.Mutex
		events []*driver.GPUEvent
		gl1    *fakeWGLGL
		calls  int
	)
	woke := make(chan struct{}, 16)
	postGPUMessageFn = func(uintptr) uintptr {
		select {
		case woke <- struct{}{}:
		default:
		}
		return 1
	}
	dispatchGPUEventFn = func(_ *window, _ driver.NodeID, ev *driver.GPUEvent) {
		mu.Lock()
		events = append(events, ev)
		mu.Unlock()
	}
	newWGLViewRunnerFn = func(cfg driver.GPUViewConfig, gen uint32, w, h int, emit func(*driver.GPUEvent), onPresent func(wglSurfaceFrame), onLost func(*wglRunner)) (*wglRunner, error) {
		calls++
		if calls == 1 {
			gl1 = &fakeWGLGL{}
			return newFakeWGLRunner(cfg, gen, w, h, gl1, emit, onPresent, onLost), nil
		}
		return nil, errors.New("WGL context unavailable after OOM")
	}

	v := &view{id: 1, kind: driver.KindGPU, frame: driver.Bounds{Size: driver.Size{Width: 32, Height: 24}}}
	w := &window{
		hwnd:     0x1234,
		scale:    1,
		views:    []*view{nil, v},
		gpuViews: map[driver.NodeID]*view{},
	}
	fakeD3D := &fakeD3D11Ops{}
	gv := &gpuView{w: w, v: v}
	gv.ctrl = newD3DGPUController(fakeD3D, func(ev *driver.GPUEvent) {
		if !v.deleted {
			dispatchGPUEventFn(w, v.id, ev)
		}
	})
	w.gpuViews[v.id] = v
	v.gpuView = gv
	t.Cleanup(func() { gv.release() })

	if !gv.mountOrResize(32, 24) {
		t.Fatal("mountOrResize returned false")
	}
	gv.presentMode = driver.GPUPresentImmediate
	w.updateGPUPresent()

	gl1.oom.Store(true)
	done1 := make(chan struct{})
	w.SubmitGPU(swapClearFrame(1, 1, driver.RGBA(0xFF0000, 1), func() { close(done1) }))
	w.processGPUFrames()
	waitSignal(t, done1, "OOM frame completion")
	waitSignal(t, woke, "WGL lost wake")

	// Queue a stale gen-1 immediate frame to verify it does not poison D3D11's VSync mode.
	stale := swapClearFrame(1, 1, driver.RGBA(0xFF0000, 1), nil)
	stale.PresentMode = driver.GPUPresentImmediate
	w.SubmitGPU(stale)
	w.processGPUFrames()

	if gv.wgl != nil || gv.wglLost {
		t.Fatalf("after D3D11 fallback: wgl=%v wglLost=%v, want nil and false", gv.wgl != nil, gv.wglLost)
	}
	if gv.presentMode != driver.GPUPresentVSync || w.gpuPresent != driver.GPUPresentVSync {
		t.Fatalf("present mode after D3D11 fallback: view=%d window=%d, want VSync", gv.presentMode, w.gpuPresent)
	}

	mu.Lock()
	gotEvents := append([]*driver.GPUEvent(nil), events...)
	mu.Unlock()
	if len(gotEvents) != 4 {
		t.Fatalf("got %d events (%+v), want 4", len(gotEvents), gotEvents)
	}
	if gotEvents[1].Kind != driver.GPUEventError || gotEvents[1].Generation != 1 || gotEvents[1].ErrorCode != driver.GPUErrorOutOfMemory {
		t.Errorf("event[1] = %+v, want Error gen=1 OutOfMemory", gotEvents[1])
	}
	if gotEvents[2].Kind != driver.GPUEventDeviceLost || gotEvents[2].Generation != 1 || gotEvents[2].LostReason != driver.GPULostOutOfMemory {
		t.Errorf("event[2] = %+v, want DeviceLost gen=1 LostOutOfMemory", gotEvents[2])
	}
	if gotEvents[3].Kind != driver.GPUEventDeviceReady || gotEvents[3].Generation != 2 || gotEvents[3].Adapter.API != driver.GPUAPIDirect3D11 {
		t.Errorf("event[3] = %+v, want Ready gen=2 direct3d11", gotEvents[3])
	}

	// Verify generation-2 rendering executes on Direct3D 11.
	var d3dDone atomic.Int32
	w.SubmitGPU(swapClearFrame(1, 2, driver.RGBA(0x00FF00, 1), func() { d3dDone.Add(1) }))
	w.processGPUFrames()
	if d3dDone.Load() != 1 || fakeD3D.executedPasses != 1 {
		t.Fatalf("gen-2 D3D11 render: done=%d passes=%d, want 1 and 1", d3dDone.Load(), fakeD3D.executedPasses)
	}
}

func TestWGLOutOfMemoryDuringResizeTriggersRecovery(t *testing.T) {
	saveWGLRecoveryGlobals(t)

	var (
		mu     sync.Mutex
		events []*driver.GPUEvent
		gls    []*fakeWGLGL
	)
	woke := make(chan struct{}, 16)
	postGPUMessageFn = func(uintptr) uintptr {
		select {
		case woke <- struct{}{}:
		default:
		}
		return 1
	}
	dispatchGPUEventFn = func(_ *window, _ driver.NodeID, ev *driver.GPUEvent) {
		mu.Lock()
		events = append(events, ev)
		mu.Unlock()
	}
	newWGLViewRunnerFn = func(cfg driver.GPUViewConfig, gen uint32, w, h int, emit func(*driver.GPUEvent), onPresent func(wglSurfaceFrame), onLost func(*wglRunner)) (*wglRunner, error) {
		gl := &fakeWGLGL{}
		mu.Lock()
		gls = append(gls, gl)
		mu.Unlock()
		return newFakeWGLRunner(cfg, gen, w, h, gl, emit, onPresent, onLost), nil
	}

	v := &view{id: 1, kind: driver.KindGPU, frame: driver.Bounds{Size: driver.Size{Width: 64, Height: 48}}}
	w := &window{
		hwnd:     0x1234,
		scale:    1,
		views:    []*view{nil, v},
		gpuViews: map[driver.NodeID]*view{},
	}
	gv := w.newGPUView(v)
	v.gpuView = gv
	t.Cleanup(func() { gv.release() })

	if !gv.mountOrResize(64, 48) {
		t.Fatal("mountOrResize returned false")
	}
	gls[0].oom.Store(true)
	v.frame.Size = driver.Size{Width: 120, Height: 80}
	gv.mountOrResize(120, 80)

	waitSignal(t, woke, "resize OOM wake")
	w.processGPUFrames()

	if gv.wgl == nil || gv.wglGen != 2 {
		t.Fatalf("post-resize-OOM state: wgl=%v gen=%d, want gen 2", gv.wgl != nil, gv.wglGen)
	}
	mu.Lock()
	gotEvents := append([]*driver.GPUEvent(nil), events...)
	mu.Unlock()
	var lostIdx, ready2Idx = -1, -1
	for i, ev := range gotEvents {
		if ev.Kind == driver.GPUEventDeviceLost && ev.Generation == 1 && ev.LostReason == driver.GPULostOutOfMemory {
			lostIdx = i
		}
		if ev.Kind == driver.GPUEventDeviceReady && ev.Generation == 2 {
			ready2Idx = i
			if ev.Width != 120 || ev.Height != 80 {
				t.Errorf("recovered Ready size = %dx%d, want 120x80", ev.Width, ev.Height)
			}
		}
	}
	if lostIdx < 0 || ready2Idx <= lostIdx {
		t.Fatalf("unexpected resize OOM event sequence: %+v", gotEvents)
	}
}

func TestWGLOutOfMemoryBackoffAndTransientRetry(t *testing.T) {
	saveWGLRecoveryGlobals(t)

	now := time.Unix(1000, 0)
	deviceLostNowFn = func() time.Time { return now }

	var (
		mu       sync.Mutex
		events   []*driver.GPUEvent
		gls      []*fakeWGLGL
		failWGL  bool
		delays   []time.Duration
		timerCbs []func()
	)
	woke := make(chan struct{}, 16)
	postGPUMessageFn = func(uintptr) uintptr {
		select {
		case woke <- struct{}{}:
		default:
		}
		return 1
	}
	dispatchGPUEventFn = func(_ *window, _ driver.NodeID, ev *driver.GPUEvent) {
		mu.Lock()
		events = append(events, ev)
		mu.Unlock()
	}
	wglRecoverAfterFn = func(d time.Duration, fn func()) *time.Timer {
		mu.Lock()
		delays = append(delays, d)
		timerCbs = append(timerCbs, fn)
		mu.Unlock()
		return time.NewTimer(time.Hour)
	}
	newWGLViewRunnerFn = func(cfg driver.GPUViewConfig, gen uint32, w, h int, emit func(*driver.GPUEvent), onPresent func(wglSurfaceFrame), onLost func(*wglRunner)) (*wglRunner, error) {
		if failWGL {
			return nil, errors.New("VRAM still exhausted")
		}
		gl := &fakeWGLGL{}
		mu.Lock()
		gls = append(gls, gl)
		mu.Unlock()
		return newFakeWGLRunner(cfg, gen, w, h, gl, emit, onPresent, onLost), nil
	}

	v := &view{id: 1, kind: driver.KindGPU, frame: driver.Bounds{Size: driver.Size{Width: 32, Height: 32}}}
	w := &window{
		hwnd:     0x1234,
		scale:    1,
		views:    []*view{nil, v},
		gpuViews: map[driver.NodeID]*view{},
	}
	fakeD3D := &fakeD3D11Ops{}
	gv := &gpuView{w: w, v: v}
	gv.ctrl = newD3DGPUController(fakeD3D, func(ev *driver.GPUEvent) {
		if !v.deleted {
			dispatchGPUEventFn(w, v.id, ev)
		}
	})
	w.gpuViews[v.id] = v
	v.gpuView = gv
	t.Cleanup(func() { gv.release() })

	gv.mountOrResize(32, 32)

	// Loss #1 at t=0 recovers immediately (delay == 0) to generation 2.
	gls[0].oom.Store(true)
	done := make(chan struct{})
	w.SubmitGPU(swapClearFrame(1, 1, driver.RGBA(0xFF0000, 1), func() { close(done) }))
	w.processGPUFrames()
	waitSignal(t, done, "loss 1 completion")
	waitSignal(t, woke, "loss 1 wake")
	w.processGPUFrames()
	if gv.wgl == nil || gv.wglGen != 2 || len(delays) != 0 {
		t.Fatalf("after loss 1: wgl=%v gen=%d delays=%v, want gen 2 immediate", gv.wgl != nil, gv.wglGen, delays)
	}

	// Loss #2 at t+10ms (without any successful present) tears down old runner
	// immediately and arms a 50ms backoff timer instead of tight-spinning.
	now = now.Add(10 * time.Millisecond)
	gls[1].oom.Store(true)
	done = make(chan struct{})
	w.SubmitGPU(swapClearFrame(1, 2, driver.RGBA(0xFF0000, 1), func() { close(done) }))
	w.processGPUFrames()
	waitSignal(t, done, "loss 2 completion")
	waitSignal(t, woke, "loss 2 wake")
	w.processGPUFrames()
	if gv.wgl != nil || !gv.wglLost {
		t.Fatalf("during backoff: wgl=%v wglLost=%v, want nil and true", gv.wgl != nil, gv.wglLost)
	}
	if len(delays) != 1 || delays[0] != deviceLostBaseDelay {
		t.Fatalf("backoff delays = %v, want [%v]", delays, deviceLostBaseDelay)
	}

	// While awaiting backoff, queued frames complete without touching D3D11 and
	// window-wide notifyGPUDeviceLost leaves gv.ctrl untouched.
	var dropped atomic.Int32
	w.SubmitGPU(swapClearFrame(1, 2, driver.RGBA(0x00FF00, 1), func() { dropped.Add(1) }))
	w.processGPUFrames()
	if dropped.Load() != 1 || fakeD3D.executedPasses != 0 {
		t.Fatalf("while wglLost: dropped=%d d3dPasses=%d, want 1 and 0", dropped.Load(), fakeD3D.executedPasses)
	}
	w.notifyGPUDeviceLost(dxgiHRErrDeviceRemoved, "d3d reset")
	if gv.ctrl.lost {
		t.Fatal("notifyGPUDeviceLost marked ctrl.lost while wglLost was pending")
	}

	// When both WGL and D3D11 fail transiently (E_OUTOFMEMORY), stay wglLost and
	// back off further (100ms).
	now = now.Add(deviceLostBaseDelay)
	failWGL = true
	fakeD3D.failNextCreateHR = winHRErrOutOfMemory
	timerCbs[0]()
	w.processGPUFrames()
	if gv.wgl != nil || !gv.wglLost || len(delays) != 2 || delays[1] != 2*deviceLostBaseDelay {
		t.Fatalf("after double transient failure: wgl=%v wglLost=%v delays=%v, want nil/true/[50ms 100ms]", gv.wgl != nil, gv.wglLost, delays)
	}

	// Once memory frees up, the next retry restores WGL at generation 3.
	now = now.Add(2 * deviceLostBaseDelay)
	failWGL = false
	fakeD3D.failNextCreateHR = 0
	timerCbs[1]()
	w.processGPUFrames()
	if gv.wgl == nil || gv.wglLost || gv.wglGen != 3 {
		t.Fatalf("after retry success: wgl=%v wglLost=%v gen=%d, want non-nil/false/3", gv.wgl != nil, gv.wglLost, gv.wglGen)
	}
}

func TestWGLOutOfMemoryD3D11DeviceRemovedDuringFallback(t *testing.T) {
	saveDeviceLostGlobals(t)
	saveWGLRecoveryGlobals(t)

	var (
		mu             sync.Mutex
		events         []*driver.GPUEvent
		gl1            *fakeWGLGL
		wglCalls       int
		deviceLostHits int
	)
	deviceLostFn = func() { deviceLostHits++ }
	woke := make(chan struct{}, 16)
	postGPUMessageFn = func(uintptr) uintptr {
		select {
		case woke <- struct{}{}:
		default:
		}
		return 1
	}
	dispatchGPUEventFn = func(_ *window, _ driver.NodeID, ev *driver.GPUEvent) {
		mu.Lock()
		events = append(events, ev)
		mu.Unlock()
	}
	newWGLViewRunnerFn = func(cfg driver.GPUViewConfig, gen uint32, w, h int, emit func(*driver.GPUEvent), onPresent func(wglSurfaceFrame), onLost func(*wglRunner)) (*wglRunner, error) {
		wglCalls++
		if wglCalls == 1 {
			gl1 = &fakeWGLGL{}
			return newFakeWGLRunner(cfg, gen, w, h, gl1, emit, onPresent, onLost), nil
		}
		return nil, errors.New("WGL failed")
	}

	v := &view{id: 1, kind: driver.KindGPU, frame: driver.Bounds{Size: driver.Size{Width: 80, Height: 60}}}
	w := &window{
		hwnd:     0x1234,
		scale:    1,
		views:    []*view{nil, v},
		gpuViews: map[driver.NodeID]*view{},
	}
	fakeD3D := &fakeD3D11Ops{failNextCreateHR: dxgiHRErrDeviceRemoved}
	gv := &gpuView{w: w, v: v}
	gv.ctrl = newD3DGPUController(fakeD3D, func(ev *driver.GPUEvent) {
		if !v.deleted {
			dispatchGPUEventFn(w, v.id, ev)
		}
	})
	w.gpuViews[v.id] = v
	v.gpuView = gv
	t.Cleanup(func() { gv.release() })

	gv.mountOrResize(80, 60)
	gl1.oom.Store(true)
	done := make(chan struct{})
	w.SubmitGPU(swapClearFrame(1, 1, driver.RGBA(0xFF0000, 1), func() { close(done) }))
	w.processGPUFrames()
	waitSignal(t, done, "OOM frame completion")
	waitSignal(t, woke, "WGL lost wake")
	w.processGPUFrames()

	if !gv.ctrl.lost || gv.wglLost {
		t.Fatalf("post-fallback device-removed state: ctrl.lost=%v wglLost=%v, want true and false", gv.ctrl.lost, gv.wglLost)
	}
	if gv.ctrl.pw != 80 || gv.ctrl.ph != 60 {
		t.Fatalf("ctrl recovery size = %dx%d, want 80x60", gv.ctrl.pw, gv.ctrl.ph)
	}
	if deviceLostHits != 1 {
		t.Fatalf("window deviceLostFn calls = %d, want 1", deviceLostHits)
	}
	// Only the single WGL GPUEventDeviceLost should have been emitted (no duplicate from D3D11).
	mu.Lock()
	lostCount := 0
	for _, ev := range events {
		if ev.Kind == driver.GPUEventDeviceLost {
			lostCount++
		}
	}
	mu.Unlock()
	if lostCount != 1 {
		t.Fatalf("GPUEventDeviceLost count = %d, want 1 (%+v)", lostCount, events)
	}
}

func TestWindowsSubmitGPUAfterCloseAlwaysCompletes(t *testing.T) {
	t.Run("closed_window_with_hwnd", func(t *testing.T) {
		w := &window{
			hwnd:      0x1234,
			gpuClosed: true,
		}
		var completed atomic.Int32
		w.SubmitGPU(driver.GPUFrame{
			ViewID:     1,
			Generation: 1,
			Present:    true,
			OnComplete: func() { completed.Add(1) },
		})
		if got := completed.Load(); got != 1 {
			t.Fatalf("SubmitGPU after gpuClosed invoked OnComplete %d times, want 1", got)
		}
		w.gpuMu.Lock()
		queued := len(w.gpuQueue)
		w.gpuMu.Unlock()
		if queued != 0 {
			t.Fatalf("SubmitGPU after gpuClosed queued %d frames, want 0", queued)
		}
	})

	t.Run("zero_hwnd", func(t *testing.T) {
		w := &window{hwnd: 0}
		var completed atomic.Int32
		w.SubmitGPU(driver.GPUFrame{
			ViewID:     1,
			Generation: 1,
			Present:    true,
			OnComplete: func() { completed.Add(1) },
		})
		if got := completed.Load(); got != 1 {
			t.Fatalf("SubmitGPU with hwnd==0 invoked OnComplete %d times, want 1", got)
		}
	})

	t.Run("releaseAllGPUViews_drains_queued_and_closes", func(t *testing.T) {
		var counts [3]atomic.Int32
		w := &window{
			hwnd: 0x5678,
			gpuQueue: []driver.GPUFrame{
				{ViewID: 1, Generation: 1, OnComplete: func() { counts[0].Add(1) }},
				{ViewID: 1, Generation: 1, OnComplete: func() { counts[1].Add(1) }},
			},
		}
		w.releaseAllGPUViews()
		// Late submission after releaseAllGPUViews must complete immediately.
		w.SubmitGPU(driver.GPUFrame{
			ViewID:     1,
			Generation: 1,
			Present:    true,
			OnComplete: func() { counts[2].Add(1) },
		})
		for i := range counts {
			if got := counts[i].Load(); got != 1 {
				t.Fatalf("frame[%d].OnComplete called %d times, want 1", i, got)
			}
		}
		w.gpuMu.Lock()
		closed, queued := w.gpuClosed, len(w.gpuQueue)
		w.gpuMu.Unlock()
		if !closed || queued != 0 {
			t.Fatalf("post-releaseAllGPUViews state: closed=%v queued=%d, want true and 0", closed, queued)
		}
	})

	t.Run("closed_texture_source_only_frame", func(t *testing.T) {
		w := &window{
			hwnd:      0x9999,
			gpuClosed: true,
		}
		var completed atomic.Int32
		w.SubmitGPU(driver.GPUFrame{
			ViewID:     1,
			Generation: 1,
			Ops: []driver.GPUResourceOp{{
				Kind:          driver.GPUOpCreateTextureFromSource,
				ID:            10,
				TextureSource: &driver.GPUTextureSourceDesc{RequestID: 1},
			}},
			OnComplete: func() { completed.Add(1) },
		})
		if got := completed.Load(); got != 1 {
			t.Fatalf("closed texture-source-only SubmitGPU invoked OnComplete %d times, want 1", got)
		}
	})
}
