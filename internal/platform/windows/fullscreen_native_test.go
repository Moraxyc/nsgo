//go:build windows

package windows

import (
	"testing"
	"time"
	"unsafe"

	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/internal/driver"
)

func TestExplicitFullScreenRestoresWindowFrame(t *testing.T) {
	if testing.Short() {
		t.Skip("opens a window")
	}
	const title = "nsgo-explicit-full-screen"
	rt := startRunThread(t, func(*core.Scope) core.Node { return core.View{} }, Options{Title: title, Width: 320, Height: 220})
	hwnd := waitForWindow(t, title, rt.done)
	rt.setHWND(hwnd)
	onMain(t, hwnd, func(w *window) {
		placements := monitorLayout()
		if len(placements) == 0 {
			t.Error("no monitor for the test window")
			return
		}
		frame := func() rect {
			var r rect
			getWindowRect.Call(hwnd, uintptr(unsafe.Pointer(&r)))
			return r
		}
		before := frame()
		target := placements[len(placements)-1]
		w.setFullScreen(true, target.display.ID)
		if got := frame(); got != target.info.Monitor || !w.chrome.fullScreen {
			t.Errorf("full screen = %v, want monitor %v", got, target.info.Monitor)
		}
		saved := w.chrome.savedPlace
		w.setFullScreen(true, target.display.ID)
		if w.chrome.savedPlace != saved || frame() != target.info.Monitor {
			t.Error("repeated entry changed the saved placement or the window")
		}
		w.setFullScreen(false, "")
		if got := frame(); got != before || w.chrome.fullScreen {
			t.Errorf("restored frame = %v, want %v", got, before)
		}
	})
}

// TestFullScreenCoversItsMonitorAsItChanges sends a full screen window what Windows does as its display's scale changes, or as it moves to a display of another scale, and as the display's resolution changes, also while it is minimized: it goes on covering its monitor, and leaves full screen for the frame it had.
func TestFullScreenCoversItsMonitorAsItChanges(t *testing.T) {
	if testing.Short() {
		t.Skip("opens a window")
	}
	hwnd := startApp(t, "nsgo-full-screen-monitor", func(*core.Scope) core.Node { return core.View{} }, 320, 220)
	frame := func() (r rect) {
		getWindowRect.Call(hwnd, uintptr(unsafe.Pointer(&r)))
		return r
	}
	var before, monitor rect
	onMain(t, hwnd, func(w *window) {
		before = frame()
		w.setFullScreen(true, "")
		monitor = frame()
		dpi := w.scale * 96
		for _, scale := range []float64{1.5, 1} {
			// The rectangle Windows suggests keeps the window's size in points.
			suggested := rect{monitor.Left, monitor.Top, monitor.Left + int32(float64(monitor.Right-monitor.Left)*scale), monitor.Top + int32(float64(monitor.Bottom-monitor.Top)*scale)}
			wndProc(hwnd, wmDPIChanged, uintptr(dpi*scale)|uintptr(dpi*scale)<<16, uintptr(unsafe.Pointer(&suggested)))
			if got := frame(); got != monitor {
				t.Errorf("at a scale of %v times the full screen window is %v, want its monitor %v", scale, got, monitor)
			}
		}
		// The size of the display before it grew to monitor.
		setWindowPos.Call(hwnd, 0, uintptr(monitor.Left), uintptr(monitor.Top), 800, 600, swpNoZOrder|swpNoActivate)
		wndProc(hwnd, wmDisplayChange, 32, 0)
		if got := frame(); got != monitor {
			t.Errorf("at another resolution the full screen window is %v, want its monitor %v", got, monitor)
		}
		setWindowPos.Call(hwnd, 0, uintptr(monitor.Left), uintptr(monitor.Top), 800, 600, swpNoZOrder|swpNoActivate)
		showWindow.Call(hwnd, swMinimize)
		wndProc(hwnd, wmDisplayChange, 32, 0)
		if !isIconicWindow(hwnd) {
			t.Error("a display change restored the minimized window")
		}
		showWindow.Call(hwnd, swRestore)
	})
	for deadline := time.Now().Add(3 * time.Second); frame() != monitor; time.Sleep(20 * time.Millisecond) {
		if time.Now().After(deadline) {
			t.Fatalf("restored after another resolution the full screen window is %v, want its monitor %v", frame(), monitor)
		}
	}
	onMain(t, hwnd, func(w *window) {
		w.setFullScreen(false, "")
		if got := frame(); got != before {
			t.Errorf("left full screen at %v, want %v", got, before)
		}
	})
}

// TestF11TogglesTheWindowItWentTo opens two windows and a panel on a hidden root, as nsgo.Run does: F11 takes the window it went to in and out of full screen without a menu, and leaves the other alone; in the panel, the hidden root and a minimized window it goes on to the app, and so does the menu's full screen item.
func TestF11TogglesTheWindowItWentTo(t *testing.T) {
	if testing.Short() {
		t.Skip("opens windows")
	}
	const title = "nsgo-f11-full-screen"
	panels := make(chan *core.Window, 1)
	scopes := make(chan *core.Scope, 1)
	app := core.AppRoot(func(cx *core.Scope) {
		scopes <- cx
		cx.OpenWindow(core.WindowOptions{Title: title + "-first", Width: 240, Height: 160}, func(*core.Scope) core.Node { return core.View{} })
		cx.OpenWindow(core.WindowOptions{Title: title + "-second", Width: 240, Height: 160}, func(*core.Scope) core.Node { return core.View{} })
		panels <- cx.OpenPanel(core.PanelOptions{Width: 120, Height: 80}, func(*core.Scope) core.Node { return core.View{} })
	})
	rt := startRunThread(t, app, Options{Title: title, Width: 240, Height: 160, Hidden: true})
	root := waitForWindow(t, title, rt.done)
	var cx *core.Scope
	select {
	case cx = <-scopes:
	case <-rt.done:
		t.Fatal("the app exited before starting")
	case <-time.After(5 * time.Second):
		t.Fatal("the app did not start")
	}
	// The panel keeps the app running past its root's close.
	rt.setCloser(func() { cx.Post(cx.Quit) })
	first, second := waitForWindow(t, title+"-first", rt.done), waitForWindow(t, title+"-second", rt.done)
	select {
	case <-panels:
	case <-time.After(5 * time.Second):
		t.Fatal("the panel did not open")
	}
	var panel uintptr
	for deadline := time.Now().Add(5 * time.Second); panel == 0; time.Sleep(20 * time.Millisecond) {
		onMain(t, root, func(*window) {
			for hwnd, w := range windows {
				if w.kind == driver.SurfacePanel && !w.destroying {
					panel = hwnd
				}
			}
		})
		if time.Now().After(deadline) {
			t.Fatal("the panel has no window")
		}
	}
	fullScreen := func(hwnd uintptr) (on bool) {
		onMain(t, hwnd, func(w *window) { on = w.chrome.fullScreen })
		return on
	}
	until := func(what string, ok func() bool) {
		t.Helper()
		for deadline := time.Now().Add(3 * time.Second); !ok(); time.Sleep(20 * time.Millisecond) {
			if time.Now().After(deadline) {
				t.Fatalf("%s: first %v, second %v", what, fullScreen(first), fullScreen(second))
			}
		}
	}
	// Through the message loop, as a key press arrives.
	postMessageW.Call(second, wmKeyDown, vkF11, 1)
	until("F11 in the second window", func() bool { return fullScreen(second) && !fullScreen(first) })
	onMain(t, second, func(w *window) {
		if !w.fullScreenKey(vkF11, 1<<30|1) || !w.chrome.fullScreen {
			t.Error("a held F11 was not taken, or toggled the window again")
		}
	})
	postMessageW.Call(second, wmKeyDown, vkF11, 1)
	until("F11 again in the second window", func() bool { return !fullScreen(second) && !fullScreen(first) })
	postMessageW.Call(first, wmKeyDown, vkF11, 1)
	until("F11 in the first window", func() bool { return fullScreen(first) && !fullScreen(second) })
	onMain(t, first, func(w *window) { w.setFullScreen(false, "") })

	// Where F11 goes on to the app.
	f11Menu := map[string]menuRef{"f11": {role: driver.MenuToggleFullScreen}}
	declines := func(name string, hwnd uintptr) {
		t.Helper()
		onMain(t, hwnd, func(w *window) {
			keys := w.chrome.keys
			w.chrome.keys = f11Menu
			defer func() { w.chrome.keys = keys }()
			if w.fullScreenKey(vkF11, 1) {
				t.Errorf("%s: F11 was taken", name)
			}
			if w.menuShortcut("f11") {
				t.Errorf("%s: the menu's full screen item took F11", name)
			}
			w.chooseMenu(menuRef{role: driver.MenuToggleFullScreen})
			if w.chrome.fullScreen {
				t.Errorf("%s: the menu's full screen item put it in full screen", name)
			}
		})
	}
	declines("the panel", panel)
	declines("the hidden root", root)
	showWindow.Call(second, swMinimize)
	until("minimizing the second window", func() bool {
		minimized := false
		onMain(t, second, func(w *window) { minimized = isIconicWindow(w.hwnd) })
		return minimized
	})
	declines("a minimized window", second)
	// A window that can go full screen takes the menu's key and item.
	onMain(t, first, func(w *window) {
		keys := w.chrome.keys
		w.chrome.keys = f11Menu
		defer func() { w.chrome.keys = keys }()
		if !w.menuShortcut("f11") || !w.chrome.fullScreen {
			t.Error("the menu's full screen item did not take the first window to full screen")
		}
		w.chooseMenu(menuRef{role: driver.MenuToggleFullScreen})
		if w.chrome.fullScreen {
			t.Error("the menu's full screen item did not bring the first window back")
		}
	})
	// An item of the app's own with F11, its OnSelect replacing the role's action or for another command, takes the key from the window.
	for name, ref := range map[string]menuRef{
		"a full screen item with OnSelect": {id: 7, role: driver.MenuToggleFullScreen},
		"another command's item":           {id: 8},
		"another role's item":              {role: driver.MenuZoom},
	} {
		onMain(t, first, func(w *window) {
			keys := w.chrome.keys
			w.chrome.keys = map[string]menuRef{"f11": ref}
			defer func() { w.chrome.keys = keys }()
			if w.fullScreenKey(vkF11, 1) || w.chrome.fullScreen {
				t.Errorf("%s: the window took F11", name)
			}
		})
	}
}
