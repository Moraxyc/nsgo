//go:build windows

package windows

import (
	"testing"
	"time"
	"unsafe"

	"github.com/nsgo-dev/nsgo/core"
)

// TestPopupMenuClearsItsButton opens the menu of a button at the bottom of the screen, which goes above the button and not over it (#6976), and of one with room below, under it; both hang from the button's leading corner in either direction. A menu opened at a point stays there.
func TestPopupMenuClearsItsButton(t *testing.T) {
	if testing.Short() {
		t.Skip("opens a window")
	}
	const smCXScreen, smCYScreen = 0, 1
	metrics := user32.NewProc("GetSystemMetrics")
	screenW, _, _ := metrics.Call(smCXScreen)
	screenH, _, _ := metrics.Call(smCYScreen)
	var cx *core.Scope
	hwnd := startApp(t, "nsgo-popup-clear", func(c *core.Scope) core.Node {
		cx = c
		c.SetTitleBar(core.TitleBarHidden, 0)
		return core.View{}
	}, 600, 400)
	var client rect
	getClientRect.Call(hwnd, uintptr(unsafe.Pointer(&client)))
	// The window's bottom edge is the screen's.
	setWindowPos.Call(hwnd, hwndTopmost, (screenW-uintptr(client.Right))/2, screenH-uintptr(client.Bottom), 0, 0, swpNoSize)
	setForegroundWindow.Call(hwnd)
	items := []core.MenuItem{{Label: "Open", OnSelect: func() {}}, {Label: "Paste", OnSelect: func() {}}, {Label: "Print", OnSelect: func() {}}}
	// open returns the menu's rectangle and from's, on the screen.
	open := func(from core.Bounds) (menu, button rect) {
		t.Helper()
		closed := make(chan struct{})
		cx.Post(func() { cx.PopupMenuBelow(items, from, func() { close(closed) }) })
		for deadline := time.Now().Add(5 * time.Second); ; time.Sleep(20 * time.Millisecond) {
			shown := false
			onMain(t, hwnd, func(w *window) {
				if m, _, _ := findWindowExW.Call(0, 0, uintptr(unsafe.Pointer(wide("#32768"))), 0); m != 0 && w.popupTracking {
					getWindowRect.Call(m, uintptr(unsafe.Pointer(&menu)))
					shown = menu.Right > menu.Left
				}
				a := point{w.px(from.Origin.X), w.px(from.Origin.Y)}
				b := point{w.px(from.Origin.X + from.Size.Width), w.px(from.Origin.Y + from.Size.Height)}
				clientToScreen.Call(hwnd, uintptr(unsafe.Pointer(&a)))
				clientToScreen.Call(hwnd, uintptr(unsafe.Pointer(&b)))
				button = rect{a.X, a.Y, b.X, b.Y}
			})
			if shown {
				break
			}
			if time.Now().After(deadline) {
				t.Fatal("no menu showed")
			}
		}
		onMain(t, hwnd, func(*window) { endMenu.Call() })
		select {
		case <-closed:
		case <-time.After(5 * time.Second):
			t.Fatal("the menu did not close")
		}
		return menu, button
	}
	for _, rtl := range []bool{false, true} {
		locale := "en"
		if rtl {
			locale = "ar-XB"
		}
		cx.Post(func() { cx.SetLocale(locale) })
		for deadline := time.Now().Add(5 * time.Second); ; time.Sleep(20 * time.Millisecond) {
			set := false
			if onMain(t, hwnd, func(w *window) { set = w.rtl == rtl }); set {
				break
			}
			if time.Now().After(deadline) {
				t.Fatalf("%s did not reach the window", locale)
			}
		}
		edge := func(r rect) int32 {
			if rtl {
				return r.Right
			}
			return r.Left
		}
		size := core.Size{Width: 100, Height: 32}
		if m, b := open(core.Bounds{Origin: core.Point{X: 250, Y: 40}, Size: size}); m.Top != b.Bottom || edge(m) != edge(b) {
			t.Errorf("rtl %v: the menu is at %v, want it under its button at %v from its leading edge", rtl, m, b)
		}
		if m, b := open(core.Bounds{Origin: core.Point{X: 250, Y: 350}, Size: size}); m.Bottom != b.Top || edge(m) != edge(b) {
			t.Errorf("rtl %v: the menu is at %v, want it above its button at %v from its leading edge", rtl, m, b)
		}
		if m, at := open(core.Bounds{Origin: core.Point{X: 300, Y: 40}}); m.Top != at.Top || edge(m) != at.Left {
			t.Errorf("rtl %v: the menu opened at %v is at %v", rtl, at, m)
		}
	}
}
