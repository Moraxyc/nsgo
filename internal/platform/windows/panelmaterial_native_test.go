//go:build windows

package windows

import (
	"os"
	"strconv"
	"syscall"
	"testing"
	"time"
	"unsafe"

	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/internal/driver"
)

// clickToFront clicks the window's left edge with the system's mouse, since the foreground lock of a desktop no one is using refuses SetForegroundWindow from an app without input.
func clickToFront(t *testing.T, app, hwnd uintptr) {
	t.Helper()
	const leftDown, leftUp = 0x2, 0x4
	var before point
	getCursorPos.Call(uintptr(unsafe.Pointer(&before)))
	at := point{20, 300}
	onMain(t, app, func(*window) { clientToScreen.Call(hwnd, uintptr(unsafe.Pointer(&at))) })
	setCursorPos.Call(uintptr(at.X), uintptr(at.Y))
	mouseEvent.Call(leftDown, 0, 0, 0, 0)
	mouseEvent.Call(leftUp, 0, 0, 0, 0)
	time.Sleep(200 * time.Millisecond)
	setCursorPos.Call(uintptr(before.X), uintptr(before.Y))
	if !takeForeground(hwnd) {
		t.Skip("the window cannot take the foreground here")
	}
}

// TestFramedPanelsShowTheirMaterial opens panels over a magenta window and reads them from the screen: one at an exact frame, set when it opens, before it shows or between two shows, has the live backdrop a panel at the default spot has, on each show, and keeps its frame, also when the focus comes back to it from another window. DWM left them at Acrylic's opaque fallback gray (#6504).
func TestFramedPanelsShowTheirMaterial(t *testing.T) {
	if testing.Short() {
		t.Skip("opens windows")
	}
	if !systemBackdrops() || !compositionAvailable() {
		t.Skip("no system backdrops on this Windows")
	}
	if !sessionActive() {
		t.Skip("reading the screen needs an interactive Windows desktop")
	}
	scopes := make(chan *core.Scope, 1)
	title := "nsgo-native-panel-material-" + strconv.Itoa(os.Getpid())
	app := startAppWith(t, core.AppRoot(func(cx *core.Scope) {
		cx.SetShutdownMode(core.ShutdownOnExplicit)
		cx.OpenWindow(core.WindowOptions{Title: title, Width: 900, Height: 600}, func(*core.Scope) core.Node {
			return core.View{Style: core.Style{FlexGrow: 1, Background: driver.RGB(0xff00ff)}}
		})
		scopes <- cx
	}), Options{Title: title + "-app", Width: 120, Height: 80, Hidden: true})
	root := waitForWindow(t, title, nil)
	cx := <-scopes
	if got, ok := waitForPixel(t, root, 20, 300, 0xff00ff, 5*time.Second); !ok {
		t.Skipf("the screen shows #%06x where the magenta window is", got)
	}
	clickToFront(t, app, root)
	// Panels are placed over the window, whose monitor may have any scale.
	var over driver.WindowFrame
	onMain(t, root, func(w *window) { over = w.windowFrame() })
	frame := core.WindowFrame{X: over.X + 200, Y: over.Y + 150, Width: 420, Height: 300, Move: true}

	type color struct{ r, g, b int }
	near := func(a, b color) bool {
		return max(a.r-b.r, b.r-a.r, a.g-b.g, b.g-a.g, a.b-b.b, b.b-a.b) <= 24
	}
	magenta := func(c color) bool { return min(c.r, c.b)-c.g > 60 }

	// shows opens a panel, shows it twice, then has the focus leave it and come back, and returns the color of its middle once settled each time.
	shows := func(t *testing.T, material core.WindowMaterial, atOpen, beforeShow, betweenShows bool) (colors [3]color) {
		t.Helper()
		opts := core.PanelOptions{Width: 420, Height: 300, Material: material}
		if atOpen {
			opts.Frame = frame
		}
		opened := make(chan *core.Window, 1)
		cx.Post(func() {
			opened <- cx.OpenPanel(opts, func(*core.Scope) core.Node { return core.View{Style: core.Style{FlexGrow: 1}} })
		})
		p := <-opened
		defer func() {
			cx.Post(p.Close)
			for deadline := time.Now().Add(5 * time.Second); ; time.Sleep(20 * time.Millisecond) {
				open := false
				onMain(t, app, func(*window) {
					for _, w := range windows {
						open = open || w.kind == driver.SurfacePanel
					}
				})
				if !open {
					return
				}
				if time.Now().After(deadline) {
					t.Error("the panel did not close")
					return
				}
			}
		}()
		if beforeShow {
			cx.Post(func() { p.SetFrame(frame) })
		}
		for i := range colors {
			if i == 2 {
				if !takeForeground(root) {
					t.Skip("the window cannot take the foreground back")
				}
				time.Sleep(500 * time.Millisecond)
				cx.Post(p.Focus)
			} else {
				cx.Post(func() {
					p.Show()
					p.Focus()
				})
			}
			var hwnd uintptr
			waitPanel := func(visible bool) {
				t.Helper()
				for deadline := time.Now().Add(5 * time.Second); ; time.Sleep(20 * time.Millisecond) {
					done := false
					onMain(t, app, func(*window) {
						for h, w := range windows {
							if w.kind == driver.SurfacePanel && !w.destroying && w.root != 0 {
								shown, _, _ := isWindowVisible.Call(h)
								hwnd, done = h, (shown != 0) == visible
							}
						}
					})
					if done {
						return
					}
					if time.Now().After(deadline) {
						t.Fatalf("the panel's visibility did not become %t", visible)
					}
				}
			}
			waitPanel(true)
			// DWM draws an inactive window's Acrylic opaque.
			if !takeForeground(hwnd) {
				t.Skip("the panel cannot take the foreground here")
			}
			// Past DWM's fade from the fallback color to the live backdrop.
			time.Sleep(1500 * time.Millisecond)
			pix, w, h, ok := screenPixels(hwnd)
			if !ok {
				t.Skip("the screen cannot be read")
			}
			at := (int(h/2)*int(w) + int(w/2)) * 4
			colors[i] = color{int(pix[at+2]), int(pix[at+1]), int(pix[at])}
			if atOpen || beforeShow || betweenShows && i > 0 {
				onMain(t, app, func(*window) {
					placement, ok := placementForFrame(frame)
					if !ok {
						t.Error("the frame is on no monitor")
						return
					}
					x, y := placement.pixel(frame.X, frame.Y)
					want := rect{x, y, x + placement.px(frame.Width), y + placement.px(frame.Height)}
					var got rect
					getWindowRect.Call(hwnd, uintptr(unsafe.Pointer(&got)))
					if got != want {
						t.Errorf("step %d: the panel is at %+v, want %+v", i+1, got, want)
					}
				})
			}
			if i == 0 {
				if betweenShows {
					cx.Post(func() { p.SetFrame(frame) })
				}
				cx.Post(p.Hide)
				waitPanel(false)
			}
		}
		return colors
	}

	for _, m := range []struct {
		name     string
		material core.WindowMaterial
	}{
		{"Popover", core.WindowMaterialPopover},
		{"Mica", core.WindowMaterialMica},
		{"Tabbed", core.WindowMaterialTabbed},
	} {
		t.Run(m.name, func(t *testing.T) {
			bare := shows(t, m.material, false, false, false)
			t.Logf("default spot: %v", bare)
			if m.material == core.WindowMaterialPopover && !magenta(bare[0]) {
				t.Skip("DWM draws no live Acrylic here, as with transparency effects off or on a virtual machine's basic display adapter")
			}
			for i := range bare {
				if !near(bare[i], bare[0]) {
					t.Errorf("default spot, step %d: the panel's middle is %v, want the live backdrop %v", i+1, bare[i], bare[0])
				}
			}
			for _, c := range []struct {
				name                             string
				atOpen, beforeShow, betweenShows bool
			}{
				{"PanelOptions.Frame", true, false, false},
				{"SetFrame before Show", false, true, false},
				{"SetFrame between shows", false, false, true},
			} {
				got := shows(t, m.material, c.atOpen, c.beforeShow, c.betweenShows)
				t.Logf("%s: %v", c.name, got)
				for i := range got {
					if !near(got[i], bare[0]) {
						t.Errorf("%s, step %d: the panel's middle is %v, want the live backdrop %v", c.name, i+1, got[i], bare[0])
					}
				}
			}
		})
	}
}

const placedSubclassID = 0x4E535056 // NSPV

// placements counts the times SetWindowPos gave a subclassed panel both a position and a size, on the window thread.
var placements int

var placedSubclass = syscall.NewCallback(func(hwnd, message, wParam, lParam, _, _ uintptr) uintptr {
	const wmWindowPosChanging = 0x46
	if message == wmWindowPosChanging && lParam != 0 {
		if pos := *(**windowPos)(unsafe.Pointer(&lParam)); pos.Flags&(swpNoMove|swpNoSize) == 0 {
			placements++
		}
	}
	result, _, _ := defSubclassProc.Call(hwnd, message, wParam, lParam)
	return result
})

// openPlacedPanel opens an activatable Acrylic panel with an odd-sized frame, whose placements are counted, and an ordinary window of the same app.
func openPlacedPanel(t *testing.T) (panel *window, other uintptr) {
	t.Helper()
	if !systemBackdrops() || !compositionAvailable() {
		t.Skip("no system backdrops on this Windows")
	}
	scopes := make(chan *core.Scope, 1)
	root, panel, test := openNativePanel(t, core.PanelOptions{Width: 160, Height: 100, Material: core.WindowMaterialPopover}, func(cx *core.Scope) core.Node {
		scopes <- cx
		return core.View{}
	})
	cx := <-scopes
	cx.Post(func() {
		cx.OpenWindow(core.WindowOptions{Title: "nsgo-native-other", Width: 200, Height: 120}, func(*core.Scope) core.Node { return core.View{} })
	})
	for deadline := time.Now().Add(5 * time.Second); other == 0; time.Sleep(10 * time.Millisecond) {
		onMain(t, root, func(*window) {
			for _, w := range test.windows {
				if shown, _, _ := isWindowVisible.Call(w.hwnd); w.kind == driver.SurfaceWindow && shown != 0 {
					other = w.hwnd
				}
			}
		})
		if time.Now().After(deadline) {
			t.Fatal("the other window did not show")
		}
	}
	onMain(t, panel.hwnd, func(*window) {
		panel.windowCommand(&driver.WindowCommand{Action: driver.WindowSetFrame, Frame: driver.WindowFrame{X: 41, Y: 53, Width: 171, Height: 113, Move: true}})
		if ok, _, err := setWindowSubclass.Call(panel.hwnd, placedSubclass, placedSubclassID, 0); ok == 0 {
			t.Errorf("SetWindowSubclass: %v", err)
		}
	})
	t.Cleanup(func() {
		onMain(t, panel.hwnd, func(*window) { removeWindowSubclass.Call(panel.hwnd, placedSubclass, placedSubclassID) })
	})
	return panel, other
}

// TestFramedPanelsArePlacedOnEachShow shows and fronts a panel at an exact frame: SetWindowPos places it each time, which live system backdrops need (#6504), and leaves its frame as it was.
func TestFramedPanelsArePlacedOnEachShow(t *testing.T) {
	panel, _ := openPlacedPanel(t)
	onMain(t, panel.hwnd, func(*window) {
		before := nativePanelRect(t, panel)
		for _, action := range []driver.WindowAction{driver.WindowShow, driver.WindowShow, driver.WindowOrderFront} {
			panel.windowCommand(&driver.WindowCommand{Action: driver.WindowHide})
			placements = 0
			panel.windowCommand(&driver.WindowCommand{Action: action})
			if placements == 0 {
				t.Errorf("window action %d: SetWindowPos did not place the panel", action)
			}
			if got := nativePanelRect(t, panel); got != before {
				t.Errorf("window action %d: the panel moved from %+v to %+v", action, before, got)
			}
		}
	})
}

// TestPanelsArePlacedOnEachActivation takes the focus from a panel that keeps showing and gives it back: SetWindowPos places the panel once each time, where and as large as it was at any scale, and leaves alone what is active, a drag by hand and a frame in motion.
func TestPanelsArePlacedOnEachActivation(t *testing.T) {
	panel, other := openPlacedPanel(t)
	setActive, getActive := user32.NewProc("SetActiveWindow"), user32.NewProc("GetActiveWindow")
	var before rect
	// activate activates hwnds in order and returns how many times the panel was placed once that is over.
	activate := func(hwnds ...uintptr) (placed int) {
		t.Helper()
		onMain(t, panel.hwnd, func(*window) {
			placements = 0
			for _, hwnd := range hwnds {
				setActive.Call(hwnd)
			}
		})
		// Twice, for what the first round may have posted.
		onMain(t, panel.hwnd, func(*window) {})
		onMain(t, panel.hwnd, func(*window) {
			placed = placements
			if got, _, _ := getActive.Call(); got != hwnds[len(hwnds)-1] {
				t.Errorf("window %#x is active, want %#x", got, hwnds[len(hwnds)-1])
			}
			if got := nativePanelRect(t, panel); got != before {
				t.Errorf("the panel moved from %+v to %+v", before, got)
			}
		})
		return placed
	}
	onMain(t, panel.hwnd, func(*window) { before = nativePanelRect(t, panel) })
	activate(other)
	for i := range 3 {
		if got := activate(panel.hwnd); got != 1 {
			t.Errorf("activation %d placed the panel %d times, want once", i+1, got)
		}
		if got := activate(other); got != 0 {
			t.Errorf("deactivation %d placed the panel %d times", i+1, got)
		}
	}
	activate(panel.hwnd, other) // The placement of an activation already over takes nothing back.

	var scale float64
	onMain(t, panel.hwnd, func(*window) { scale, panel.scale = panel.scale, 1.5 })
	if got := activate(panel.hwnd); got != 1 {
		t.Errorf("at 150%% activation placed the panel %d times, want once", got)
	}
	onMain(t, panel.hwnd, func(*window) { panel.scale = scale })
	activate(other)

	onMain(t, panel.hwnd, func(*window) { panel.sizeMoving = true })
	if got := activate(panel.hwnd); got != 0 {
		t.Errorf("activation placed a panel the user drags %d times", got)
	}
	onMain(t, panel.hwnd, func(*window) { panel.sizeMoving = false })
	activate(other)

	onMain(t, panel.hwnd, func(*window) {
		panel.windowCommand(&driver.WindowCommand{Action: driver.WindowSetFrame, Frame: driver.WindowFrame{Width: 271, Height: 163, Animated: true}})
		if !panel.panelMotion.Active() {
			t.Error("the panel is not in motion")
		}
		setActive.Call(panel.hwnd)
	})
	var got rect
	for deadline := time.Now().Add(5 * time.Second); got.Right-got.Left != panel.px(271) || got.Bottom-got.Top != panel.px(163); time.Sleep(10 * time.Millisecond) {
		if time.Now().After(deadline) {
			t.Fatalf("activated in motion, the panel stopped at %+v, want 271 by 163 points", got)
		}
		onMain(t, panel.hwnd, func(*window) { got = nativePanelRect(t, panel) })
	}
}
