//go:build js && wasm

package web

import (
	"fmt"
	"syscall/js"
	"testing"
	"time"

	"github.com/nsgo-dev/nsgo/gpu"
	"github.com/nsgo-dev/nsgo/internal/driver"
	"github.com/nsgo-dev/nsgo/internal/platform/gputest"
	"github.com/nsgo-dev/nsgo/internal/platform/webgl"
)

// onEachGPUBackend runs test on WebGPU and on WebGL 2, in a subtest named for each. nsgo test -target web gives this package's browser a WebGPU adapter, as its tests link gputest, so one without fails rather than skips: skipping, or drawing on WebGL 2 instead, hid that nothing tested the WebGPU backend (#6701).
func onEachGPUBackend(t *testing.T, test func(t *testing.T, backend webgl.BackendKind)) {
	t.Helper()
	requireDocument(t)
	for _, backend := range []webgl.BackendKind{webgl.BackendWebGPU, webgl.BackendWebGL2} {
		t.Run(backend.String(), func(t *testing.T) { test(t, backend) })
	}
}

func requireDocument(t *testing.T) {
	t.Helper()
	if !js.Global().Get("document").Truthy() {
		t.Skip("no document here: run with nsgo test -target web")
	}
}

// testGPU is a GPU view on the page whose device is ready.
type testGPU struct {
	s     *surface
	v     *view
	ready *driver.GPUEvent
	// events receives what the view reports after ready.
	events chan *driver.GPUEvent
}

// newTestGPU makes a view of 16 by 16 points on a surface of its own, on backend.
func newTestGPU(t *testing.T, backend webgl.BackendKind) *testGPU {
	t.Helper()
	requireDocument(t)
	s := &surface{doc: js.Global().Get("document")}
	s.env.PixelRatio = 1
	return newTestGPUOn(t, s, 2, backend)
}

// newTestGPUOn makes GPU view id on s, on backend.
func newTestGPUOn(t *testing.T, s *surface, id driver.NodeID, backend webgl.BackendKind) *testGPU {
	t.Helper()
	g, err := openTestGPU(s, id, backend, driver.GPUViewConfig{ColorFormat: driver.GPUFormatRGBA8Unorm, SampleCount: 1}, 16, 16)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		g.close()
		// A lost device completes its frames too, and WebGPU reports an invalid frame only as an event.
		for len(g.events) > 0 {
			if ev := <-g.events; gpuFailed(ev) {
				t.Errorf("GPU event %d nothing waited for: %s", ev.Kind, ev.Message)
			}
		}
	})
	t.Logf("%s on %+v", backend, g.ready.Adapter)
	return g
}

// openTestGPU makes GPU view id on s, on backend, or on the one the view picks for BackendNone.
func openTestGPU(s *surface, id driver.NodeID, backend webgl.BackendKind, cfg driver.GPUViewConfig, width, height int) (*testGPU, error) {
	v := s.create(id, driver.KindGPU)
	v.size = driver.Size{Width: driver.Points(width), Height: driver.Points(height)}
	s.doc.Get("body").Call("appendChild", v.el)
	g := &testGPU{s: s, v: v, events: make(chan *driver.GPUEvent, 1024)}
	v.gpu.onEvent = func(ev *driver.GPUEvent) { g.events <- ev }
	s.configureGPU(v, cfg)
	prev := gpuForceWebGL2
	gpuForceWebGL2 = backend == webgl.BackendWebGL2
	s.initPendingGPUs()
	gpuForceWebGL2 = prev
	select {
	case g.ready = <-g.events:
	case <-time.After(10 * time.Second):
		g.close()
		return nil, fmt.Errorf("the view made no %s device in 10 seconds", backend)
	}
	if g.ready.Kind != driver.GPUEventDeviceReady {
		defer g.close()
		return nil, fmt.Errorf("the view made no %s device: %s", backend, g.ready.Message)
	}
	if got := v.gpu.ctrl.Backend; backend != webgl.BackendNone && got != backend {
		defer g.close()
		return nil, fmt.Errorf("the view fell back to %s: the browser gives no %s device", got, backend)
	}
	return g, nil
}

// gpuFailed reports whether ev says that the device failed or went.
func gpuFailed(ev *driver.GPUEvent) bool {
	return ev.Kind == driver.GPUEventError || ev.Kind == driver.GPUEventDeviceLost
}

func (g *testGPU) close() {
	g.v.gpu.release()
	g.v.el.Call("remove")
}

// submit runs f on the view's device.
func (g *testGPU) submit(f driver.GPUFrame) {
	f.ViewID, f.Generation = g.v.id, g.ready.Generation
	g.s.SubmitGPU(f)
}

// next returns the next event of kind, failing t if the device fails first.
func (g *testGPU) next(t *testing.T, kind driver.GPUEventKind) *driver.GPUEvent {
	t.Helper()
	for timeout := time.After(10 * time.Second); ; {
		select {
		case ev := <-g.events:
			if ev.Kind == kind {
				return ev
			}
			if gpuFailed(ev) {
				t.Fatalf("GPU event %d: %s", ev.Kind, ev.Message)
			}
		case <-timeout:
			t.Fatalf("timed out waiting for GPU event %d", kind)
		}
	}
}

// readbacks returns the events up to the nth readback, or to the device's failure.
func (g *testGPU) readbacks(t *testing.T, n int) []*driver.GPUEvent {
	t.Helper()
	var got []*driver.GPUEvent
	for timeout := time.After(10 * time.Second); n > 0; {
		select {
		case ev := <-g.events:
			got = append(got, ev)
			if gpuFailed(ev) {
				return got
			}
			if ev.Kind == driver.GPUEventReadback {
				n--
			}
		case <-timeout:
			t.Fatalf("timed out waiting for %d more readbacks", n)
		}
	}
	return got
}

// headlessViews makes headless devices of GPU views on the page, all on one backend, as the web has no other.
type headlessViews webgl.BackendKind

type headlessView struct {
	*testGPU
	emit  func(*driver.GPUEvent)
	reads int // readbacks submitted and not yet answered
}

func (h headlessViews) NewGPUHeadless(cfg driver.GPUViewConfig, width, height int, _ bool, emit func(*driver.GPUEvent)) (driver.GPUHeadless, error) {
	s := &surface{doc: js.Global().Get("document")}
	s.env.PixelRatio = 1
	g, err := openTestGPU(s, 2, webgl.BackendKind(h), cfg, width, height)
	if err != nil {
		return nil, err
	}
	return &headlessView{testGPU: g, emit: emit}, nil
}

func (h *headlessView) Ready() *driver.GPUEvent { return h.ready }

func (h *headlessView) Submit(f driver.GPUFrame) {
	for _, op := range f.Ops {
		if op.Kind == driver.GPUOpReadTexture {
			h.reads++
		}
	}
	h.submit(f)
}

// Wait hands on what the device reports until it has answered every readback, for 10 seconds at most.
func (h *headlessView) Wait() {
	for timeout := time.After(10 * time.Second); h.reads > 0 || len(h.events) > 0; {
		select {
		case ev := <-h.events:
			switch ev.Kind {
			case driver.GPUEventReadback:
				h.reads--
			case driver.GPUEventDeviceLost:
				h.reads = 0
			}
			h.emit(ev)
		case <-timeout:
			h.reads = 0
			return
		}
	}
}

func (h *headlessView) Release() { h.close() }

// newTestRenderer makes a renderer on backend for gputest's checks.
func newTestRenderer(t *testing.T, backend webgl.BackendKind) *gpu.HardwareRenderer {
	t.Helper()
	defer func(prev any) { driver.GPUHeadlessHost = prev }(driver.GPUHeadlessHost)
	driver.GPUHeadlessHost = headlessViews(backend)
	r, err := gpu.NewHardwareRenderer(gputest.Width, gputest.Height, gpu.FormatUndefined)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(r.Close)
	if a := r.Device().Adapter(); !a.Software && driver.IsSoftwareGPU(a.Vendor+a.Architecture+a.Description) {
		t.Errorf("Adapter() = %+v, want Software", a)
	} else {
		t.Logf("%+v", a)
	}
	t.Logf("%s on %+v", backend, r.Device().Adapter())
	return r
}
