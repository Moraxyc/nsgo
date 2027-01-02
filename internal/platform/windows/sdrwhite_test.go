//go:build windows

package windows

import (
	"slices"
	"testing"
	"time"

	"github.com/nsgo-dev/nsgo/internal/driver"
)

func TestSDRWhiteScale(t *testing.T) {
	displays := []driver.DisplayInfo{
		{ID: "hdr", HDR: true, SDRWhiteLevel: 200},
		{ID: "nominal", HDR: true, SDRWhiteLevel: 80},
		{ID: "unknown", HDR: true},
		// An SDR display shows 1.0 as its own white, whatever level it reports.
		{ID: "sdr", SDRWhiteLevel: 200},
	}
	for id, want := range map[string]float32{"hdr": 2.5, "nominal": 1, "unknown": 1, "sdr": 1, "gone": 1, "": 1} {
		if got := sdrWhiteScale(displays, id); got != want {
			t.Errorf("sdrWhiteScale on %q = %v, want %v", id, got, want)
		}
	}
}

// sdrWhiteWindow is a window on a display in HDR mode of level nits with one GPU view of cs, and what the view's app was told.
func sdrWhiteWindow(t *testing.T, cs driver.GPUColorSpace, level float32) (*window, *fakeD3D11Ops, *[]*driver.GPUEvent) {
	t.Helper()
	w := &window{hwnd: 100, env: driver.Environment{DisplayID: "a", Displays: []driver.DisplayInfo{{ID: "a", HDR: true, SDRWhiteLevel: level}, {ID: "b"}}}}
	ops := &fakeD3D11Ops{}
	events := &[]*driver.GPUEvent{}
	v := &view{}
	gv := &gpuView{w: w, v: v, wglTried: true}
	gv.ctrl = newD3DGPUController(ops, func(ev *driver.GPUEvent) { *events = append(*events, ev) })
	gv.ctrl.Configure(driver.GPUViewConfig{ColorSpace: cs})
	v.gpuView = gv
	w.gpuViews = map[driver.NodeID]*view{1: v}
	return w, ops, events
}

func TestSDRWhiteScaleEvents(t *testing.T) {
	sets, kills := 0, 0
	oldSet, oldKill := setTimerFn, killTimerFn
	defer func() { setTimerFn, killTimerFn = oldSet, oldKill }()
	setTimerFn = func(_, id, _ uintptr) uintptr {
		if id == sdrWhiteTimer {
			sets++
		}
		return 1
	}
	killTimerFn = func(_, id uintptr) {
		if id == sdrWhiteTimer {
			kills++
		}
	}
	scales := func(events []*driver.GPUEvent) (out []float32) {
		for _, ev := range events {
			if ev.Kind == driver.GPUEventDeviceReady || ev.Kind == driver.GPUEventSDRWhiteScale {
				out = append(out, ev.SDRWhiteScale)
			}
		}
		return out
	}

	w, ops, events := sdrWhiteWindow(t, driver.GPUColorSpaceExtendedLinearSRGB, 200)
	gv := w.gpuViews[1].gpuView
	gv.mountOrResize(10, 10)
	w.updateSDRWhite()
	w.env.Displays[0].SDRWhiteLevel = 480 // the brightness slider
	w.updateSDRWhite()
	w.updateSDRWhite()
	w.env.Displays[0].HDR = false // HDR turned off
	w.updateSDRWhite()
	w.env.Displays[0].HDR = true
	w.updateSDRWhite()
	w.env.DisplayID = "b" // moved to an SDR display
	w.updateSDRWhite()
	w.env.DisplayID = "a"
	w.updateSDRWhite()
	ops.refuseHDR = true // the swapchain of the new size falls back to sRGB
	gv.mountOrResize(20, 20)
	if got, want := scales(*events), []float32{2.5, 6, 1, 6, 1, 6, 1}; !slices.Equal(got, want) {
		t.Errorf("scales told = %v, want %v", got, want)
	}
	if sets != 1 || kills != 1 || w.watchingSDRWhite {
		t.Errorf("timer set %d and killed %d times, still watching %v: want it to run while a swapchain is scRGB", sets, kills, w.watchingSDRWhite)
	}

	for _, cs := range []driver.GPUColorSpace{driver.GPUColorSpaceSRGB, driver.GPUColorSpaceHDR10PQ} {
		sets = 0
		w, _, events := sdrWhiteWindow(t, cs, 200)
		w.gpuViews[1].gpuView.mountOrResize(10, 10)
		w.env.Displays[0].SDRWhiteLevel = 480
		w.updateSDRWhite()
		if got := scales(*events); !slices.Equal(got, []float32{1}) || sets != 0 {
			t.Errorf("%v: scales told = %v with %d timers, want [1] and none", cs, got, sets)
		}
	}
}

func TestSDRWhiteScaleAfterDeviceLoss(t *testing.T) {
	old := setTimerFn
	defer func() { setTimerFn = old }()
	setTimerFn = func(_, _, _ uintptr) uintptr { return 1 }
	w, _, events := sdrWhiteWindow(t, driver.GPUColorSpaceExtendedLinearSRGB, 200)
	ctrl := w.gpuViews[1].gpuView.ctrl
	w.gpuViews[1].gpuView.mountOrResize(10, 10)
	ctrl.NotifyDeviceLost(0x887A0005, "removed")
	w.env.Displays[0].SDRWhiteLevel = 480
	w.updateSDRWhite()
	if last := (*events)[len(*events)-1]; last.Kind != driver.GPUEventDeviceLost {
		t.Fatalf("a lost device reported %v", last.Kind)
	}
	ctrl.Recover()
	if last := (*events)[len(*events)-1]; last.Kind != driver.GPUEventDeviceReady || last.SDRWhiteScale != 6 {
		t.Fatalf("after recovery: kind %v, scale %v, want a ready event of 6", last.Kind, last.SDRWhiteScale)
	}
}

// The slider sends no message, and a window's environment may be slow to follow it, such as one from a cache: the scale comes from the level read anew. The query, which can be slow, runs off the main thread, one at a time.
func TestCheckSDRWhiteSeesTheSlider(t *testing.T) {
	oldQuery, oldSeen, oldWindows, oldSet, oldKill := queryDisplayColor, displayColorSeen, windows, setTimerFn, killTimerFn
	defer func() {
		queryDisplayColor, displayColorSeen, windows, setTimerFn, killTimerFn = oldQuery, oldSeen, oldWindows, oldSet, oldKill
	}()
	setTimerFn = func(_, _, _ uintptr) uintptr { return 1 }
	killTimerFn = func(_, _ uintptr) {}
	windows, displayColorSeen = map[uintptr]*window{}, nil
	levels := make(chan float32)
	queryDisplayColor = func() map[string]displayHDRInfo {
		level := <-levels
		if level < 0 {
			return nil // Windows did not tell
		}
		return map[string]displayHDRInfo{"a": {hdr: true, sdrWhiteLevel: level}, "b": {}}
	}
	// read lets the running query end with level, and runs what it posted to the main thread.
	read := func(w *window, level float32) int {
		t.Helper()
		levels <- level
		for deadline := time.Now().Add(10 * time.Second); displayColorReading.Load(); time.Sleep(time.Millisecond) {
			if time.Now().After(deadline) {
				t.Fatal("the query did not end")
			}
		}
		w.mu.Lock()
		tasks := w.tasks
		w.tasks = nil
		w.mu.Unlock()
		for _, fn := range tasks {
			fn()
		}
		return len(tasks)
	}

	idle := &window{}
	idle.checkSDRWhite()
	if displayColorReading.Load() {
		t.Fatal("a window with no scRGB swapchain read the displays")
	}

	w, _, events := sdrWhiteWindow(t, driver.GPUColorSpaceExtendedLinearSRGB, 200)
	scale := func() float32 {
		for _, ev := range slices.Backward(*events) {
			if ev.Kind == driver.GPUEventDeviceReady || ev.Kind == driver.GPUEventSDRWhiteScale {
				return ev.SDRWhiteScale
			}
		}
		return 0
	}
	w.gpuViews[1].gpuView.mountOrResize(10, 10)
	w.tasks[0]() // the check as the watch starts
	w.tasks = nil
	w.checkSDRWhite() // the query still runs: no second one
	if n := read(w, 200); n != 1 || scale() != 2.5 {
		t.Fatalf("first level: %d tasks, scale %v, want 1 and 2.5", n, scale())
	}
	w.checkSDRWhite()
	if n := read(w, 200); n != 0 {
		t.Errorf("an unchanged level posted %d tasks to the main thread", n)
	}
	w.checkSDRWhite()
	// w.env keeps 200 nits throughout.
	if n := read(w, 480); n != 1 || scale() != 6 {
		t.Errorf("slider moved: %d tasks, scale %v, want 1 and 6", n, scale())
	}
	w.checkSDRWhite()
	if n := read(w, -1); n != 0 || scale() != 6 {
		t.Errorf("a failed read: %d tasks, scale %v, want none and 6", n, scale())
	}
	w.updateSDRWhite()
	if scale() != 6 {
		t.Errorf("an environment of the old level set the scale back to %v", scale())
	}
	w.env.DisplayID = "b"
	w.checkSDRWhite()
	if scale() != 1 {
		t.Errorf("moved to an SDR display: scale %v, want 1 at the next check", scale())
	}
	read(w, 480)
	delete(w.gpuViews, 1)
	w.watchSDRWhite()
	if displayColorSeen != nil || w.watchingSDRWhite {
		t.Errorf("levels %v kept once no window watches", displayColorSeen)
	}
}

// A display that comes between the two calls makes the buffers too small, which is no reason to take the displays for gone.
func TestActiveDisplayPathsAsksAgain(t *testing.T) {
	for _, tc := range []struct {
		name    string
		results []uintptr // of each query
		want    int       // paths, 0 when it fails
		queries int
	}{
		{"steady", []uintptr{0}, 1, 1},
		{"a display came", []uintptr{errorInsufficientBuffer, 0}, 2, 2},
		{"refused", []uintptr{5}, 0, 1},
		{"never settles", slices.Repeat([]uintptr{errorInsufficientBuffer}, 9), 0, 4},
	} {
		queries := 0
		paths, ok := activeDisplayPaths(func(paths, modes *uint32) uintptr {
			*paths, *modes = uint32(queries+1), 2
			return 0
		}, func(numPaths *uint32, paths []displayConfigPathInfo, _ *uint32, _ []displayConfigModeInfo) uintptr {
			if int(*numPaths) != len(paths) {
				t.Errorf("%s: told %d paths with room for %d", tc.name, *numPaths, len(paths))
			}
			queries++
			return tc.results[queries-1]
		})
		if ok != (tc.want > 0) || len(paths) != tc.want || queries != tc.queries {
			t.Errorf("%s: %d paths, %v after %d queries, want %d after %d", tc.name, len(paths), ok, queries, tc.want, tc.queries)
		}
	}
}
