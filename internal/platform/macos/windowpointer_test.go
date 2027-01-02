//go:build darwin && !ios

package macos

import (
	"testing"

	"github.com/ebitengine/purego/objc"

	"github.com/nsgo-dev/nsgo/internal/driver"
	"github.com/nsgo-dev/nsgo/internal/platform/apple"
)

// TestPaintedHitLeavesTheSurfaceOut checks that a painted window lets the
// pointer through where the hit test answers the surface's own view, which has
// no kind or style, and takes it over a filled view.
func TestPaintedHitLeavesTheSurfaceOut(t *testing.T) {
	onMain(func() {
		loadAppKit()
		s := &surface{native: objc.ID(classView).Send(selNew)}
		views[s.native] = &view{surface: s}
		child := func(style *driver.ViewStyle) objc.ID {
			n := objc.ID(classView).Send(selNew)
			views[n] = &view{kind: driver.KindView, native: n, surface: s, style: style}
			s.native.Send(selAddSubview, n)
			return n
		}
		filled := child(&driver.ViewStyle{Opacity: 1, Background: driver.RGB(0xcc6600)})
		clear := child(&driver.ViewStyle{Opacity: 1})
		defer func() {
			for _, n := range []objc.ID{filled, clear, s.native} {
				apple.Msg(n, selRemoveFromSuperview)
				delete(views, n)
				n.Send(selRelease)
			}
		}()
		if !s.paintedHit(filled) {
			t.Error("a filled view lets the pointer through")
		}
		if s.paintedHit(clear) {
			t.Error("a view that draws nothing takes the pointer")
		}
		if s.paintedHit(s.native) {
			t.Error("the surface's own view takes the pointer where nothing draws")
		}
	})
}

// TestDragsWindowSkipsContentContainer checks that a window-drag container
// holding its children in a clip/effect content holder remains draggable when
// dragging on a non-interactive descendant inside that holder.
func TestDragsWindowSkipsContentContainer(t *testing.T) {
	onMain(func() {
		loadAppKit()
		s := &surface{native: objc.ID(classView).Send(selNew)}
		views[s.native] = &view{surface: s}
		barNative := objc.ID(classView).Send(selNew)
		barContent := objc.ID(classView).Send(selNew)
		childNative := objc.ID(classView).Send(selNew)
		bar := &view{kind: driver.KindView, native: barNative, content: barContent, surface: s, windowDrag: driver.WindowDragOn}
		child := &view{kind: driver.KindView, native: childNative, content: childNative, surface: s, up: bar}
		views[barNative] = bar
		views[barContent] = bar
		views[childNative] = child
		s.native.Send(selAddSubview, barNative)
		barNative.Send(selAddSubview, barContent)
		barContent.Send(selAddSubview, childNative)
		defer func() {
			for _, n := range []objc.ID{childNative, barContent, barNative, s.native} {
				apple.Msg(n, selRemoveFromSuperview)
				delete(views, n)
				n.Send(selRelease)
			}
		}()
		if !dragsWindow(childNative, s.native) {
			t.Fatal("dragsWindow returned false for non-interactive child inside a WindowDragOn view's content holder")
		}
	})
}
