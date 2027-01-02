//go:build linux && !android

package linux

import (
	"testing"

	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/internal/platform/terminaltest"
)

// TestTerminalMouse drives the X server's pointer over a terminal.View and checks what its program receives (#5589).
func TestTerminalMouse(t *testing.T) {
	m := terminaltest.NewMouse(t)
	_, mouse := startPointerWindowSized(t, m.App, terminaltest.Width, terminaltest.Height)
	m.Check(terminaltest.Pointer{
		Move: func(at core.Point) { mouse.move(float64(at.X), float64(at.Y)) },
		Button: func(button core.MouseButton, down bool) {
			mouse.button(map[core.MouseButton]uint32{core.MouseButtonLeft: 1, core.MouseButtonMiddle: 2, core.MouseButtonRight: 3, core.MouseButtonBack: 8, core.MouseButtonForward: 9}[button], down)
		},
		// The X protocol's buttons 4 to 7 are the wheel.
		Wheel: func(dx, dy int) {
			switch {
			case dy < 0:
				mouse.click(4)
			case dy > 0:
				mouse.click(5)
			case dx < 0:
				mouse.click(6)
			default:
				mouse.click(7)
			}
		},
		Shift: func(down bool) { mouse.key(xkShift, down) },
		Scale: mouse.scale,
	})
}
