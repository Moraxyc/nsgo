//go:build windows

package windows

import (
	"testing"
	"time"

	"github.com/nsgo-dev/nsgo/core"
)

// TestCanvasNodeOrientationReachesUIAClients reads a slider drawn on a canvas as Narrator does: its Orientation is the node's, follows a redraw that changes it, and is OrientationType_None without one.
func TestCanvasNodeOrientationReachesUIAClients(t *testing.T) {
	if testing.Short() {
		t.Skip("opens a window")
	}
	const title = "nsgo-canvas-orientation"
	var set func(core.AccessibilityOrientation)
	hwnd := startApp(t, title, func(cx *core.Scope) core.Node {
		orientation := core.NewSignal(cx, core.AccessibilityVertical)
		set = func(o core.AccessibilityOrientation) { cx.Post(func() { orientation.Set(o) }) }
		return core.Canvas{Style: core.Style{Width: core.Pt(100), Height: core.Pt(100)}, Draw: func(d *core.Drawing, size core.Size) {
			d.Node(core.CanvasNode{ID: "gain", Bounds: core.Bounds{Size: size}, Role: core.RoleAdjustable, Label: "Gain", Max: 10, Orientation: orientation.Get()})
		}}
	}, 200, 200)
	c := startTreeClient(t, hwnd)
	for _, step := range []struct {
		orientation core.AccessibilityOrientation
		want        int32
	}{{core.AccessibilityVertical, 2}, {core.AccessibilityHorizontal, 1}, {core.AccessibilityOrientationNone, 0}} {
		set(step.orientation)
		var got any
		for deadline := time.Now().Add(10 * time.Second); ; time.Sleep(50 * time.Millisecond) {
			got = "no slider"
			for _, e := range c.read() {
				c.do(func() {
					if name, _ := clientProperty(e.el, propName); name == "Gain" {
						got, _ = clientProperty(e.el, propOrientation)
					}
				})
			}
			if got == step.want {
				break
			}
			if time.Now().After(deadline) {
				t.Fatalf("orientation %d: the client reads Orientation %v, want %d", step.orientation, got, step.want)
			}
		}
	}
}
