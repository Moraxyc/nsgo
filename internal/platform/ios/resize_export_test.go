//go:build ios && nsgotest

package ios

import (
	"github.com/ebitengine/purego/objc"
	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/internal/platform/apple"
)

// WindowGeometryForTest reads the actual UIKit content bounds and safe area.
func WindowGeometryForTest() (size core.Size, safe core.Edges) {
	onMainSync(func() {
		b := objc.Send[apple.CGRect](runner.native, selBounds)
		in := objc.Send[edgeInsets](runner.native, sel("safeAreaInsets"))
		size = core.Size{Width: core.Points(b.Size.Width), Height: core.Points(b.Size.Height)}
		safe = core.Edges{Top: core.Points(in.Top), Right: core.Points(in.Right), Bottom: core.Points(in.Bottom), Left: core.Points(in.Left)}
	})
	return
}

// NotifyKeyboardFrameForTest delivers one controlled keyboard notification, converting its surface-local rectangle to UIKit's screen coordinates. An empty frame hides it. This does not show or move the system keyboard.
func NotifyKeyboardFrameForTest(frame core.Bounds) {
	onMainSync(func() {
		space := runner.window.Send(sel("screen")).Send(sel("coordinateSpace"))
		local := apple.CGRect{Origin: apple.CGPoint{X: float64(frame.Origin.X), Y: float64(frame.Origin.Y)}, Size: apple.CGSize{Width: float64(frame.Size.Width), Height: float64(frame.Size.Height)}}
		screen := objc.Send[apple.CGRect](runner.native, sel("convertRect:toCoordinateSpace:"), local, space)
		value := objc.ID(apple.Class("NSValue")).Send(sel("valueWithCGRect:"), screen)
		info := objc.ID(apple.Class("NSDictionary")).Send(sel("dictionaryWithObject:forKey:"), value, apple.Global(uikitPath, "UIKeyboardFrameEndUserInfoKey"))
		note := objc.ID(apple.Class("NSNotification")).Send(sel("notificationWithName:object:userInfo:"), apple.Global(uikitPath, "UIKeyboardWillChangeFrameNotification"), objc.ID(0), info)
		runner.keyboardChanged(note, false, frame.Size.Width <= 0 || frame.Size.Height <= 0)
	})
}

// ViewBoundsForTest is where UIKit shows view testID in the surface, and whether it is in the window.
func ViewBoundsForTest(testID string) (b core.Bounds, ok bool) {
	onMainSync(func() {
		v := viewForTest(testID)
		if v == nil || v.native.Send(sel("window")) == 0 {
			return
		}
		r := objc.Send[apple.CGRect](runner.native, sel("convertRect:fromView:"), objc.Send[apple.CGRect](v.native, selBounds), v.native)
		b = core.Bounds{Origin: core.Point{X: core.Points(r.Origin.X), Y: core.Points(r.Origin.Y)}, Size: core.Size{Width: core.Points(r.Size.Width), Height: core.Points(r.Size.Height)}}
		ok = true
	})
	return
}

// FocusedFieldForTest is where the focused field and the scroll view that keeps it clear of the keyboard are in the surface, and the room the keyboard takes of that scroll view.
func FocusedFieldForTest() (field, scroll core.Bounds, room core.Points, ok bool) {
	onMainSync(func() {
		in := func(v *view) core.Bounds {
			r := objc.Send[apple.CGRect](runner.native, sel("convertRect:fromView:"), objc.Send[apple.CGRect](v.native, selBounds), v.native)
			return core.Bounds{Origin: core.Point{X: core.Points(r.Origin.X), Y: core.Points(r.Origin.Y)}, Size: core.Size{Width: core.Points(r.Size.Width), Height: core.Points(r.Size.Height)}}
		}
		if v, around := runner.focusedInput(), runner.keyboardScroll; v != nil && around != nil {
			field, scroll, room, ok = in(v), in(around), around.sc.keyboard, true
		}
	})
	return
}
