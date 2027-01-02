//go:build darwin && !ios

package macos

import (
	"testing"

	"github.com/ebitengine/purego/objc"

	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/internal/driver"
	"github.com/nsgo-dev/nsgo/internal/engine"
	"github.com/nsgo-dev/nsgo/internal/platform/apple"
)

// The operation a destination took maps to the view's DragOperation, a copy winning over a move when a destination reports both, as Finder's Option-drag does.
func TestDragOperationMapsTheSessionsEnd(t *testing.T) {
	for op, want := range map[uint]int{
		0:                      driver.DragOperationNone,
		nsDragOperationCopy:    driver.DragOperationCopy,
		nsDragOperationLink:    driver.DragOperationLink,
		nsDragOperationMove:    driver.DragOperationMove,
		nsDragOperationGeneric: driver.DragOperationMove,
		nsDragOperationDelete:  driver.DragOperationMove,
		nsDragOperationCopy | nsDragOperationMove:    driver.DragOperationCopy,
		nsDragOperationMove | nsDragOperationLink:    driver.DragOperationMove,
		nsDragOperationGeneric | nsDragOperationLink: driver.DragOperationMove,
	} {
		if got := dragOperation(op); got != want {
			t.Errorf("dragOperation(%b) = %d, want %d", op, got, want)
		}
	}
}

// The source offers Copy and Link, and Move and Generic only when the view lets the files move.
func TestFileDragMaskFollowsDragFilesMove(t *testing.T) {
	const id = objc.ID(0x7f00_0000_2829)
	v := &view{native: id}
	views[id] = v
	defer delete(views, id)
	if got := fileDragMask(id, 0, 0, 0); got != nsDragOperationCopy|nsDragOperationLink {
		t.Errorf("mask %b without DragFilesMove", got)
	}
	v.props = &driver.ViewProps{DragFilesMove: true}
	if got := fileDragMask(id, 0, 0, 0); got != nsDragOperationCopy|nsDragOperationLink|nsDragOperationMove|nsDragOperationGeneric {
		t.Errorf("mask %b with DragFilesMove", got)
	}
}

// A file drag takes the mouse's release from the window: when it ends, the view hears the button come up once and the button is no longer held, whether the drag was dropped or cancelled, and a mouse-up the window also delivers for the same press is not reported twice.
func TestFileDragEndReleasesLeftButtonOnce(t *testing.T) {
	onMain(func() {
		loadAppKit()
		for _, tc := range []struct {
			name string
			op   uint
		}{{"dropped", nsDragOperationCopy}, {"cancelled", 0}} {
			pool := objc.ID(apple.Class("NSAutoreleasePool")).Send(selNew)
			var heard []driver.Event
			eng := engine.Start(actionEngine{}, func(*core.Scope) core.Node { return core.View{} }, engine.Options{Event: func(_ uint32, e driver.Event) {
				switch e.Kind {
				case driver.EventMouseDown, driver.EventMouseUp, driver.EventDragFilesEnd:
					heard = append(heard, e)
				}
			}})
			window := objc.ID(classWindow).Send(selAlloc).Send(sel("initWithContentRect:styleMask:backing:defer:"),
				apple.Rect(0, 0, 300, 200), uint(0), uint(2), false)
			window.Send(sel("setReleasedWhenClosed:"), false)
			s := newSurface(Options{Width: 300, Height: 200}, false)
			s.engine = eng
			s.views = make([]*view, 2)
			s.animator = driver.NewAnimator(func(driver.Event) {})
			s.window = window
			window.Send(sel("setContentView:"), s.native)
			button := s.create(driver.KindView, 1)
			s.views[1] = button
			button.native.Send(selSetFrame, apple.Rect(0, 0, 120, 200))
			button.frame, button.framed = driver.Bounds{Size: driver.Size{Width: 120, Height: 200}}, true
			s.native.Send(selAddSubview, button.native)
			button.props = &driver.ViewProps{DragFiles: &[]string{"/tmp/a"}}
			button.setEvents(1<<driver.EventMouseDown | 1<<driver.EventDragFilesEnd)

			on := objc.Send[apple.CGPoint](s.native, sel("convertPoint:toView:"), apple.CGPoint{X: 60, Y: 100}, objc.ID(0))
			if !s.mouseButtonDownAt(driver.MouseButtonLeft, on, driver.Modifiers{}, 1) {
				t.Fatalf("%s: mouse down missed the view", tc.name)
			}
			if _, ok := s.mouseHeld[driver.MouseButtonLeft]; !ok {
				t.Fatalf("%s: mouseHeld did not record the left button", tc.name)
			}
			s.mouseButtonDownAt(driver.MouseButtonRight, on, driver.Modifiers{}, 1)
			if _, ok := s.mouseHeld[driver.MouseButtonRight]; !ok {
				t.Fatalf("%s: mouseHeld did not record the right button", tc.name)
			}
			heard = nil

			// The drag ended at a screen point, with no left mouse-up event from the window.
			screen := objc.Send[apple.CGPoint](window, sel("convertPointToScreen:"), on)
			fileDragEnded(button.native, 0, 0, screen, tc.op)
			eng.Sync()

			if len(heard) != 2 || heard[0].Kind != driver.EventMouseUp || heard[0].ID != button.id ||
				heard[0].Button != driver.MouseButtonLeft || heard[0].Count != 1 ||
				heard[1].Kind != driver.EventDragFilesEnd || heard[1].ID != button.id || heard[1].Index != dragOperation(tc.op) {
				t.Fatalf("%s: heard %+v, want left mouse up then drag end", tc.name, heard)
			}
			if _, ok := s.mouseHeld[driver.MouseButtonLeft]; ok {
				t.Fatalf("%s: the left button stayed held after the drag ended", tc.name)
			}
			if _, ok := s.mouseHeld[driver.MouseButtonRight]; !ok {
				t.Fatalf("%s: ending the drag released the right button too", tc.name)
			}

			// A mouse-up the window also delivers for the same press is not reported again.
			s.mouseButtonUpAt(driver.MouseButtonLeft, on, driver.Modifiers{}, 1)
			eng.Sync()
			if len(heard) != 2 {
				t.Fatalf("%s: the window's mouse-up reported a second time: %+v", tc.name, heard)
			}

			// The right button is still released on its own.
			s.mouseButtonUpAt(driver.MouseButtonRight, on, driver.Modifiers{}, 1)
			eng.Sync()
			if len(heard) != 3 || heard[2].Kind != driver.EventMouseUp || heard[2].Button != driver.MouseButtonRight {
				t.Fatalf("%s: after the drag heard %+v, want the right button up", tc.name, heard)
			}

			// Nor is a mouse-up that comes after the window lost the focus, which reported the button up (#7751).
			heard = nil
			s.mouseButtonDownAt(driver.MouseButtonRight, on, driver.Modifiers{}, 1)
			s.releaseMouseButtons()
			s.mouseButtonUpAt(driver.MouseButtonRight, on, driver.Modifiers{}, 1)
			s.mouseButtonDownAt(driver.MouseButtonRight, on, driver.Modifiers{}, 1)
			s.mouseButtonUpAt(driver.MouseButtonRight, on, driver.Modifiers{}, 1)
			eng.Sync()
			if len(heard) != 4 || heard[1].Kind != driver.EventMouseUp || heard[2].Kind != driver.EventMouseDown || heard[3].Kind != driver.EventMouseUp {
				t.Fatalf("%s: a press across a focus loss and one after heard %+v, want each down and up once", tc.name, heard)
			}

			s.close()
			delete(views, s.native)
			s.native.Send(selRelease)
			window.Send(sel("close"))
			window.Send(selRelease)
			eng.Close()
			pool.Send(sel("drain"))
		}
	})
}
