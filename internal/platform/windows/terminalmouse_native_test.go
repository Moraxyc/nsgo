//go:build windows

package windows

import (
	"os"
	"testing"
	"time"
	"unsafe"

	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/internal/platform/terminaltest"
)

// TestTerminalMouse posts the system's mouse messages to a window with a terminal.View and checks what its program receives (#5589).
func TestTerminalMouse(t *testing.T) {
	if testing.Short() {
		t.Skip("opens a window")
	}
	m := terminaltest.NewMouse(t)
	hwnd, scale := startTerminalMouse(t, m)
	const shiftKey, left, right, middle, x1, x2 = 0x4, 0x1, 0x2, 0x10, 0x20, 0x40
	messages := map[core.MouseButton]struct{ down, up, held, data uintptr }{
		core.MouseButtonLeft:    {wmLButtonDown, wmLButtonUp, left, 0},
		core.MouseButtonRight:   {wmRButtonDown, wmRButtonUp, right, 0},
		core.MouseButtonMiddle:  {wmMButtonDown, wmMButtonUp, middle, 0},
		core.MouseButtonBack:    {wmXButtonDown, wmXButtonUp, x1, 1},
		core.MouseButtonForward: {wmXButtonDown, wmXButtonUp, x2, xButtonForward},
	}
	var at point
	var keys uintptr
	post := func(message, high uintptr, p point) {
		postMessageW.Call(hwnd, message, high<<16|keys, uintptr(uint32(uint16(p.Y))<<16|uint32(uint16(p.X))))
		time.Sleep(20 * time.Millisecond)
	}
	m.Check(terminaltest.Pointer{
		Move: func(p core.Point) {
			at = point{int32(float64(p.X) * scale), int32(float64(p.Y) * scale)}
			post(wmMouseMove, 0, at)
		},
		Button: func(button core.MouseButton, down bool) {
			b := messages[button]
			if down {
				keys |= b.held
				post(b.down, b.data, at)
				return
			}
			keys &^= b.held
			post(b.up, b.data, at)
		},
		Wheel: func(x, y int) {
			screen := at
			clientToScreen.Call(hwnd, uintptr(unsafe.Pointer(&screen)))
			if y != 0 {
				post(wmMouseWheel, uintptr(uint16(int16(-y*120))), screen)
			} else {
				post(wmMouseHWheel, uintptr(uint16(int16(x*120))), screen)
			}
		},
		Shift: func(down bool) {
			if keys &^= shiftKey; down {
				keys |= shiftKey
			}
		},
		Scale: scale,
	})
}

// TestTerminalMouseFromTheSystem is TestTerminalMouse with the system's own pointer and Shift key, whose input Windows queues and routes itself. It moves the pointer of an interactive desktop session, so it runs only with NSGO_LIVE_POINTER=1.
func TestTerminalMouseFromTheSystem(t *testing.T) {
	if os.Getenv("NSGO_LIVE_POINTER") != "1" {
		t.Skip("set NSGO_LIVE_POINTER=1 in an interactive desktop session")
	}
	m := terminaltest.NewMouse(t)
	hwnd, scale := startTerminalMouse(t, m)
	if !takeForeground(hwnd) {
		t.Fatal("another window keeps the front")
	}
	var before point
	getCursorPos.Call(uintptr(unsafe.Pointer(&before)))
	t.Cleanup(func() { setCursorPos.Call(uintptr(before.X), uintptr(before.Y)) })
	flags := map[core.MouseButton]struct{ down, up, data uintptr }{
		core.MouseButtonLeft:    {0x2, 0x4, 0},
		core.MouseButtonRight:   {0x8, 0x10, 0},
		core.MouseButtonMiddle:  {0x20, 0x40, 0},
		core.MouseButtonBack:    {0x80, 0x100, 1},
		core.MouseButtonForward: {0x80, 0x100, 2},
	}
	send := func(flag, data uintptr) {
		mouseEvent.Call(flag, 0, 0, data, 0)
		time.Sleep(30 * time.Millisecond)
	}
	m.Check(terminaltest.Pointer{
		Move: func(p core.Point) {
			at := point{int32(float64(p.X) * scale), int32(float64(p.Y) * scale)}
			clientToScreen.Call(hwnd, uintptr(unsafe.Pointer(&at)))
			setCursorPos.Call(uintptr(at.X), uintptr(at.Y))
			time.Sleep(30 * time.Millisecond)
		},
		Button: func(button core.MouseButton, down bool) {
			if fg, _, _ := getForegroundWindow.Call(); fg != hwnd {
				t.Fatal("the window left the front before a button was sent")
			}
			b := flags[button]
			if down {
				send(b.down, b.data)
			} else {
				send(b.up, b.data)
			}
		},
		Wheel: func(x, y int) {
			if y != 0 {
				send(0x800, uintptr(uint32(int32(-y*120))))
			} else {
				send(0x1000, uintptr(uint32(int32(x*120))))
			}
		},
		Shift: func(down bool) {
			const vkLShift, scan, keyUp = 0xA0, 0x2A, 0x2
			var flag uintptr
			if !down {
				flag = keyUp
			}
			keybdEvent.Call(vkLShift, scan, flag, 0)
			time.Sleep(30 * time.Millisecond)
		},
		Scale: scale,
	})
}

func startTerminalMouse(t *testing.T, m *terminaltest.Mouse) (hwnd uintptr, scale float64) {
	t.Helper()
	hwnd = startApp(t, "nsgo-terminal-mouse", m.App, terminaltest.Width, terminaltest.Height)
	onMain(t, hwnd, func(w *window) { scale = w.scale })
	return hwnd, scale
}
