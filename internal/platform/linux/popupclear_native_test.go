//go:build linux && !android

package linux

import (
	"testing"
	"time"

	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/internal/driver"
)

// popoverFrame returns where the box of the open popover menu, without its shadow, is in the root's points.
func (w *window) popoverFrame() driver.Bounds {
	native := gtkWidgetGetNative(w.surface)
	contents := gtkWidgetGetFirstChild(w.popover)
	for contents != 0 && goString(gtkWidgetGetCSSName(contents)) != "contents" {
		contents = gtkWidgetGetNextSibling(contents)
	}
	var root, menu grapheneRect
	gtkWidgetComputeBounds(w.surface, native, &root)
	gtkWidgetComputeBounds(contents, w.popover, &menu)
	var wx, wy, px, py float64
	gtkNativeGetSurfaceTransform(native, &wx, &wy)
	gtkNativeGetSurfaceTransform(w.popover, &px, &py)
	popup := gtkNativeGetSurface(w.popover)
	return driver.Bounds{
		Origin: driver.Point{
			X: driver.Points(float32(gdkPopupGetPositionX(popup)) + float32(px-wx) + menu.x - root.x),
			Y: driver.Points(float32(gdkPopupGetPositionY(popup)) + float32(py-wy) + menu.y - root.y),
		},
		Size: driver.Size{Width: driver.Points(menu.w), Height: driver.Points(menu.h)},
	}
}

// TestPopupMenuClearsItsButton opens a button's menu where it fits below the button, which leaves it where a menu at the button's bottom left corner opens, and at the bottom of the screen, where it opens above the button and not over it (#6976).
func TestPopupMenuClearsItsButton(t *testing.T) {
	if testing.Short() {
		t.Skip("opens a window")
	}
	bindOverlayPopups()
	scopes := make(chan *core.Scope, 1)
	w := startTestWindow(t, func(cx *core.Scope) core.Node {
		scopes <- cx
		return core.View{}
	}, Options{Title: "nsgo-popup-clear", Width: 500, Height: 400})
	cx := <-scopes
	items := []core.MenuItem{{Label: "Open", OnSelect: func() {}}, {Label: "Paste", OnSelect: func() {}}, {Label: "Duplicate the selection", OnSelect: func() {}}, {Label: "Print", OnSelect: func() {}}}
	// open returns where the menu settles.
	open := func(from core.Bounds) (f driver.Bounds) {
		t.Helper()
		cx.Post(func() { cx.PopupMenuBelow(items, from, nil) })
		for deadline, same := time.Now().Add(5*time.Second), 0; same < 5; time.Sleep(30 * time.Millisecond) {
			last := f
			w.onLoop(t, func() {
				if w.popover != 0 && gtkNativeGetSurface(w.popover) != 0 {
					f = w.popoverFrame()
				}
			})
			if same++; f != last || f.Size.Height == 0 {
				same = 0
			}
			if time.Now().After(deadline) {
				t.Fatal("no menu settled")
			}
		}
		w.onLoop(t, func() { gtkPopoverPopdown(w.popover) })
		for deadline := time.Now().Add(5 * time.Second); ; time.Sleep(10 * time.Millisecond) {
			closed := false
			if w.onLoop(t, func() { closed = w.popover == 0 }); closed {
				return f
			}
			if time.Now().After(deadline) {
				t.Fatal("the menu did not close")
			}
		}
	}
	button := core.Bounds{Origin: core.Point{X: 200, Y: 20}, Size: core.Size{Width: 100, Height: 32}}
	corner := core.Bounds{Origin: core.Point{X: 200, Y: 52}}
	if got, want := open(button), open(corner); got != want {
		t.Errorf("a button's menu opened below at %v, want %v, as one at its corner", got, want)
	}

	// The lowest a button can be: from here a menu at its corner opens upward.
	for button.Origin.Y += 40; ; button.Origin.Y += 40 {
		if button.Origin.Y > 5000 {
			t.Skip("the system lets a menu go below the screen")
		}
		corner.Origin.Y = button.Origin.Y + button.Size.Height
		if open(corner).Origin.Y < corner.Origin.Y {
			break
		}
	}
	f := open(button)
	if gap := button.Origin.Y - f.Origin.Y - f.Size.Height; gap < 0 || gap > 1 {
		t.Errorf("the menu at %v ends %v points above its button at %v, want just above it", f, gap, button)
	}
}
