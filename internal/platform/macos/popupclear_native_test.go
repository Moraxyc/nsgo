//go:build darwin && !ios

package macos

import (
	"testing"

	"github.com/ebitengine/purego/objc"

	"github.com/nsgo-dev/nsgo/internal/driver"
	"github.com/nsgo-dev/nsgo/internal/platform/apple"
)

// TestPopupMenuClearsItsButton places the menu of a button with room below it at the button's bottom, and of one at the bottom of the screen above the button, where AppKit would open the menu upward over it (#6976); right to left they lie against its right edge. A menu opened at a point stays there. No menu shows.
func TestPopupMenuClearsItsButton(t *testing.T) {
	onMain(func() {
		loadAppKit()
		pool := objc.ID(apple.Class("NSAutoreleasePool")).Send(selNew)
		defer pool.Send(sel("drain"))
		screens := screenFrames("visibleFrame")
		if len(screens) == 0 {
			t.Skip("no screens")
		}
		s := newSurface(Options{Width: 400, Height: 300}, false)
		s.views = []*view{nil, s.create(driver.KindView, 1)}
		s.root = 1
		w := objc.ID(unconstrainedTestWindow()).Send(selAlloc).Send(sel("initWithContentRect:styleMask:backing:defer:"),
			apple.Rect(screens[0].Origin.X+100, screens[0].Origin.Y, 400, 300), uint(0), uint(2), false)
		w.Send(sel("setReleasedWhenClosed:"), false)
		s.window = w
		w.Send(sel("setContentView:"), s.native)
		defer func() { s.close(); w.Send(sel("close")); w.Send(selRelease) }()

		s.ensureMenuTarget()
		menu := s.submenu("", []driver.MenuEntry{{Label: "Open", ID: 1}, {Label: "Duplicate the selection", ID: 2}, {Label: "Print", ID: 3}})
		defer menu.Send(selRelease)
		size := objc.Send[apple.CGSize](menu, sel("size"))
		if size.Height < 40 {
			t.Fatalf("the menu's size is %v", size)
		}
		at := func(y driver.Points, size driver.Size) apple.CGPoint {
			from := driver.Bounds{Origin: driver.Point{X: 200, Y: y}, Size: size}
			return s.popupAt(menu, driver.Point{X: 200, Y: y + size.Height}, from)
		}
		button := driver.Size{Width: 100, Height: 32}
		if got, want := at(20, button), (apple.CGPoint{X: 200, Y: 52}); got != want {
			t.Errorf("with room below the menu opens at %v, want %v", got, want)
		}
		if got, want := at(250, button), (apple.CGPoint{X: 200, Y: 250 - size.Height}); got != want {
			t.Errorf("at the bottom of the screen the menu opens at %v, want %v", got, want)
		}
		s.rtl = true
		if got, want := at(20, button), (apple.CGPoint{X: 300 - size.Width, Y: 52}); got != want {
			t.Errorf("right to left the menu opens at %v, want %v, against the button's right edge", got, want)
		}
		if got, want := at(290, driver.Size{}), (apple.CGPoint{X: 200, Y: 290}); got != want {
			t.Errorf("a menu opened at a point opens at %v, want %v", got, want)
		}
	})
}
