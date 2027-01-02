//go:build windows

package windows

import (
	"math"
	"sync/atomic"
	"testing"
	"time"
	"unsafe"

	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/internal/driver"
)

var isWindow = user32.NewProc("IsWindow")

// TestOverlayShowsPastItsWindow opens a menu below a trigger near the
// bottom of a 300 by 200 window: it shows in a popup window of its own
// that reaches below the window, drawn there, and a press on its row there
// goes to the row, which closes it, and its popup with it.
func TestOverlayShowsPastItsWindow(t *testing.T) {
	if testing.Short() {
		t.Skip("opens a window")
	}
	var pressed atomic.Int32
	app := func(cx *core.Scope) core.Node {
		open := core.NewSignal(cx, true)
		var trigger core.Ref
		return core.View{Style: core.Style{Width: core.Pct(100), Height: core.Pct(100), Background: driver.RGB(0xffffff)}, Children: []core.Node{
			core.View{Ref: &trigger, Style: core.Style{Position: core.Absolute, Left: core.Pt(20), Top: core.Pt(150),
				Width: core.Pt(80), Height: core.Pt(30), Background: driver.RGB(0xcccccc)}},
			core.Show{When: open.Get, Then: func(*core.Scope) core.Node {
				return core.Overlay{Anchor: &trigger, Placement: core.PlaceBottom, Align: core.AlignStart, TestID: "menu",
					Style: core.Style{Width: core.Pt(120), Height: core.Pt(150), Background: driver.RGB(0x2244aa)},
					Children: []core.Node{
						core.View{TestID: "row", OnPress: func(core.PressEvent) { pressed.Add(1); open.Set(false) },
							Style: core.Style{Position: core.Absolute, Top: core.Pt(100), Width: core.Pt(120), Height: core.Pt(30),
								Background: driver.RGB(0xaa2244)}},
					}}
			}},
		}}
	}
	hwnd := startApp(t, "nsgo-overlay-past-window", app, 300, 200)
	setForegroundWindow.Call(hwnd)

	var popup uintptr
	var r rect
	var scale float64
	var client rect
	var origin point
	for deadline := time.Now().Add(5 * time.Second); popup == 0; time.Sleep(20 * time.Millisecond) {
		onMain(t, hwnd, func(w *window) {
			if len(w.overlayPopups) == 1 && w.overlayPopups[0].shown {
				p := w.overlayPopups[0]
				popup, r, scale = p.hwnd, p.rect, w.scale
				getClientRect.Call(w.hwnd, uintptr(unsafe.Pointer(&client)))
				clientToScreen.Call(w.hwnd, uintptr(unsafe.Pointer(&origin)))
			}
		})
		if time.Now().After(deadline) {
			onMain(t, hwnd, func(w *window) {
				visible, _, _ := isWindowVisible.Call(w.hwnd)
				t.Fatalf("no popup showed: %d popups, area %v sent %v, window visible %d (an interactive session shows it)",
					len(w.overlayPopups), w.overlayArea, w.overlayAreaSent, visible)
			})
		}
	}
	if bottom := origin.Y + client.Bottom; r.Bottom <= bottom {
		t.Fatalf("the popup %v does not reach below the window's client area, which ends at %d", r, bottom)
	}

	// The menu's own color shows in the popup, past the window's bottom.
	px := func(x, y driver.Points) (int32, int32) {
		return int32(float64(x)*scale) + origin.X - r.Left, int32(float64(y)*scale) + origin.Y - r.Top
	}
	x, y := px(80, 240)
	var got uint32
	for deadline := time.Now().Add(3 * time.Second); ; time.Sleep(50 * time.Millisecond) {
		if pix, w, h, ok := screenPixels(popup); ok && x < w && y < h {
			at := (int(y)*int(w) + int(x)) * 4
			got = uint32(pix[at+2])<<16 | uint32(pix[at+1])<<8 | uint32(pix[at])
			if got == 0x2244aa {
				break
			}
		}
		if time.Now().After(deadline) {
			t.Fatalf("the popup shows #%06x at the menu, want #2244aa", got)
		}
	}

	// A press on the row, below the window, in the popup.
	rx, ry := px(80, 295)
	click(t, popup, rx, ry)
	for deadline := time.Now().Add(3 * time.Second); pressed.Load() == 0; time.Sleep(20 * time.Millisecond) {
		if time.Now().After(deadline) {
			t.Fatal("the row past the window did not take the press")
		}
	}
	for deadline := time.Now().Add(3 * time.Second); ; time.Sleep(20 * time.Millisecond) {
		n := -1
		onMain(t, hwnd, func(w *window) { n = len(w.overlayPopups) })
		if n == 0 {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("the popup stayed after its overlay closed")
		}
	}
	if r, _, _ := isWindow.Call(popup); r != 0 {
		t.Error("the popup window was not destroyed")
	}
}

// TestOverlayPopupShowsBackdropMaterial opens a rounded menu with a
// backdrop material past the bottom of its window: on Windows 11 its popup
// window places the system's blur under it, at its box and corners, while
// the system draws one, and none once it stops, such as with transparency
// effects turned off.
func TestOverlayPopupShowsBackdropMaterial(t *testing.T) {
	if testing.Short() {
		t.Skip("opens a window")
	}
	if !hostBackdrops() {
		t.Skip("the host backdrop brush needs Windows 11")
	}
	var blurs atomic.Bool
	blurs.Store(true)
	materials := popupMaterials
	popupMaterials = func(*window) bool { return blurs.Load() }
	t.Cleanup(func() { popupMaterials = materials })
	app := func(cx *core.Scope) core.Node {
		var trigger core.Ref
		return core.View{Style: core.Style{Width: core.Pct(100), Height: core.Pct(100), Background: driver.RGB(0xffffff)}, Children: []core.Node{
			core.View{Ref: &trigger, Style: core.Style{Position: core.Absolute, Left: core.Pt(20), Top: core.Pt(150),
				Width: core.Pt(80), Height: core.Pt(30), Background: driver.RGB(0xcccccc)}},
			core.Overlay{Anchor: &trigger, Placement: core.PlaceBottom, Align: core.AlignStart, TestID: "menu",
				Style: core.Style{Width: core.Pt(120), Height: core.Pt(150), CornerRadius: 12,
					Background: driver.RGBA(0xffffff, 0.4), BackdropFilters: []core.Filter{core.Blur(24)},
					BackdropMaterial: core.BackdropRegular}},
		}}
	}
	hwnd := startApp(t, "nsgo-overlay-material", app, 300, 200)
	setForegroundWindow.Call(hwnd)
	var placed []backdropPlacement
	var scale float64
	for deadline := time.Now().Add(5 * time.Second); ; time.Sleep(20 * time.Millisecond) {
		onMain(t, hwnd, func(w *window) {
			if len(w.overlayPopups) == 1 && w.overlayPopups[0].backdrop != nil {
				p := w.overlayPopups[0]
				scale, placed = w.scale, nil
				for _, s := range p.backdrop.sprites {
					placed = append(placed, s.applied)
				}
			}
		})
		if len(placed) > 0 {
			break
		}
		if time.Now().After(deadline) {
			onMain(t, hwnd, func(w *window) {
				noBackdrop := len(w.overlayPopups) == 1 && w.overlayPopups[0].noBackdrop
				t.Fatalf("no backdrop placed: %d popups, could not make one %v", len(w.overlayPopups), noBackdrop)
			})
		}
	}
	if len(placed) != 1 {
		t.Fatalf("placed %d backdrops, want 1", len(placed))
	}
	p := placed[0]
	near := func(got, want float32) bool { return math.Abs(float64(got-want)) <= 1 }
	k := float32(scale)
	if !near(p.width, 120*k) || !near(p.height, 150*k) || !near(p.radius, 12*k) || p.alpha != 1 {
		t.Fatalf("placed %+v, want a %vx%v box with corners of %v at full opacity", p, 120*k, 150*k, 12*k)
	}
	room := float32(popupMotionRoom) * k
	if !near(p.left, room) || !near(p.top, room) {
		t.Fatalf("placed at %v,%v, want the popup's motion room %v in", p.left, p.top, room)
	}
	for _, on := range []bool{false, true} {
		blurs.Store(on)
		onMain(t, hwnd, func(w *window) { w.updateEnvironment() })
		for deadline := time.Now().Add(5 * time.Second); ; time.Sleep(20 * time.Millisecond) {
			has := !on
			onMain(t, hwnd, func(w *window) { has = len(w.overlayPopups) == 1 && w.overlayPopups[0].backdrop != nil })
			if has == on {
				break
			}
			if time.Now().After(deadline) {
				t.Fatalf("the open popup's backdrop is there: %v, want %v", has, on)
			}
		}
	}
}

// TestPopupMaterialsNeedAGPU checks that an app on the software renderer
// hears that popups draw no material: DWM draws the host backdrop brush
// solid dark there, which made light menus unreadable (#7766).
func TestPopupMaterialsNeedAGPU(t *testing.T) {
	if testing.Short() {
		t.Skip("opens a window")
	}
	d3d, err := createD3D(d3dDriverHardware)
	if err == nil {
		var desc dxgiAdapterDesc
		err = readD3D11AdapterDesc(d3d, &desc)
		d3d.release()
		if err == nil && !desc.isWARP() {
			t.Skip("the machine has a GPU")
		}
	}
	hwnd := startApp(t, "nsgo-popup-materials", func(*core.Scope) core.Node { return core.View{} }, 300, 200)
	onMain(t, hwnd, func(w *window) {
		if w.env.PopupMaterials {
			t.Error("popups draw a material without a GPU")
		}
		fastEffects.known = false
		start := time.Now()
		effectsFast(hwnd)
		t.Logf("asking the compositor took %v", time.Since(start))
	})
}

// TestOverlayPopupLayeredOnlyWhileCrossing verifies that overlay popup HWNDs
// start non-layered and toggle WS_EX_LAYERED | WS_EX_TRANSPARENT together with
// opaque alpha only while passing the pointer to another thread's window.
func TestOverlayPopupLayeredOnlyWhileCrossing(t *testing.T) {
	if testing.Short() {
		t.Skip("opens a window")
	}
	getLayeredAttrs := user32.NewProc("GetLayeredWindowAttributes")
	app := func(cx *core.Scope) core.Node {
		var trigger core.Ref
		return core.View{Style: core.Style{Width: core.Pct(100), Height: core.Pct(100), Background: driver.RGB(0xffffff)}, Children: []core.Node{
			core.View{Ref: &trigger, Style: core.Style{Position: core.Absolute, Left: core.Pt(20), Top: core.Pt(150),
				Width: core.Pt(80), Height: core.Pt(30), Background: driver.RGB(0xcccccc)}},
			core.Overlay{Anchor: &trigger, Placement: core.PlaceBottom, Align: core.AlignStart,
				Style: core.Style{Width: core.Pt(120), Height: core.Pt(150), Background: driver.RGB(0x2244aa)}},
		}}
	}
	hwnd := startApp(t, "nsgo-overlay-crossing", app, 300, 200)
	setForegroundWindow.Call(hwnd)

	var popup uintptr
	for deadline := time.Now().Add(5 * time.Second); popup == 0; time.Sleep(20 * time.Millisecond) {
		onMain(t, hwnd, func(w *window) {
			if len(w.overlayPopups) == 1 && w.overlayPopups[0].shown {
				popup = w.overlayPopups[0].hwnd
			}
		})
		if time.Now().After(deadline) {
			t.Fatal("overlay popup did not show")
		}
	}

	const both = uintptr(wsExLayered | wsExTransparent)
	onMain(t, hwnd, func(w *window) {
		ex, _, _ := getWindowLongPtrW.Call(popup, gwlExStyle)
		if ex&both != 0 {
			t.Errorf("initial popup exstyle has layered/transparent bits set: %#x", ex)
		}
		setPopupCrossing(popup, true)
		ex, _, _ = getWindowLongPtrW.Call(popup, gwlExStyle)
		if ex&both != both {
			t.Errorf("crossing=true exstyle = %#x, want both WS_EX_LAYERED and WS_EX_TRANSPARENT", ex)
		}
		var alpha byte
		var flags uint32
		r, _, _ := getLayeredAttrs.Call(popup, 0, uintptr(unsafe.Pointer(&alpha)), uintptr(unsafe.Pointer(&flags)))
		if r == 0 || alpha != 255 || flags != lwaAlpha {
			t.Errorf("GetLayeredWindowAttributes = (ok=%d, alpha=%d, flags=%#x), want (nonzero, 255, %#x)", r, alpha, flags, lwaAlpha)
		}
		setPopupCrossing(popup, false)
		ex, _, _ = getWindowLongPtrW.Call(popup, gwlExStyle)
		if ex&both != 0 {
			t.Errorf("crossing=false exstyle = %#x, want layered/transparent cleared", ex)
		}
		if popupOverOtherThread(popup, point{X: -10000, Y: -10000}) {
			t.Error("popupOverOtherThread returned true for a point far outside the popup")
		}
	})
}

// TestOverlayPopupActivationDismissal verifies that WM_ACTIVATE(WA_INACTIVE)
// keeps a window's popup open when activating its own popup, dismisses it when
// activating another window or another window's popup, and does not double-fire
// EventPressOutside when WM_ACTIVATEAPP(0) follows WM_ACTIVATE(WA_INACTIVE).
func TestOverlayPopupActivationDismissal(t *testing.T) {
	if testing.Short() {
		t.Skip("opens a window")
	}
	var outside atomic.Int32
	app := func(cx *core.Scope) core.Node {
		var trigger core.Ref
		return core.View{Style: core.Style{Width: core.Pct(100), Height: core.Pct(100), Background: driver.RGB(0xffffff)}, Children: []core.Node{
			core.View{Ref: &trigger, Style: core.Style{Position: core.Absolute, Left: core.Pt(20), Top: core.Pt(150),
				Width: core.Pt(80), Height: core.Pt(30), Background: driver.RGB(0xcccccc)}},
			core.Overlay{Anchor: &trigger, Placement: core.PlaceBottom, Align: core.AlignStart,
				OnPressOutside: func(core.Point) { outside.Add(1) },
				Style:          core.Style{Width: core.Pt(120), Height: core.Pt(150), Background: driver.RGB(0x2244aa)}},
		}}
	}
	hwnd := startApp(t, "nsgo-overlay-activate", app, 300, 200)
	setForegroundWindow.Call(hwnd)

	var popup uintptr
	for deadline := time.Now().Add(5 * time.Second); popup == 0; time.Sleep(20 * time.Millisecond) {
		onMain(t, hwnd, func(w *window) {
			if len(w.overlayPopups) == 1 && w.overlayPopups[0].shown {
				popup = w.overlayPopups[0].hwnd
			}
		})
		if time.Now().After(deadline) {
			t.Fatal("overlay popup did not show")
		}
	}

	// 1. Deactivating toward the window's own popup must NOT fire OnPressOutside.
	outside.Store(0)
	onMain(t, hwnd, func(w *window) {
		wndProc(hwnd, wmActivate, 0, popup)
	})
	time.Sleep(100 * time.Millisecond)
	if got := outside.Load(); got != 0 {
		t.Fatalf("WM_ACTIVATE(WA_INACTIVE, ownPopup) fired OnPressOutside %d times, want 0", got)
	}

	// 2. Deactivating toward another window (or another window's popup HWND) MUST dismiss.
	onMain(t, hwnd, func(w *window) {
		wndProc(hwnd, wmActivate, 0, popup+0x1000)
	})
	for deadline := time.Now().Add(3 * time.Second); outside.Load() == 0; time.Sleep(20 * time.Millisecond) {
		if time.Now().After(deadline) {
			t.Fatal("WM_ACTIVATE(WA_INACTIVE, otherHwnd) did not fire OnPressOutside")
		}
	}
	if got := outside.Load(); got != 1 {
		t.Fatalf("WM_ACTIVATE(WA_INACTIVE, otherHwnd) fired OnPressOutside %d times, want 1", got)
	}

	// 3. App switch sends WM_ACTIVATE(WA_INACTIVE, 0) followed by WM_ACTIVATEAPP(0):
	// top-level window must fire OnPressOutside only once.
	outside.Store(0)
	onMain(t, hwnd, func(w *window) {
		wndProc(hwnd, wmActivate, 0, 0)
		wndProc(hwnd, wmActivateApp, 0, 0)
	})
	for deadline := time.Now().Add(3 * time.Second); outside.Load() == 0; time.Sleep(20 * time.Millisecond) {
		if time.Now().After(deadline) {
			t.Fatal("app switch did not fire OnPressOutside")
		}
	}
	time.Sleep(100 * time.Millisecond)
	if got := outside.Load(); got != 1 {
		t.Fatalf("WM_ACTIVATE + WM_ACTIVATEAPP fired OnPressOutside %d times, want 1", got)
	}
}
