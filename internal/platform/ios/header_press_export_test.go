//go:build ios && !tvos && nsgotest

package ios

import (
	"github.com/ebitengine/purego/objc"

	"github.com/nsgo-dev/nsgo/internal/platform/apple"
)

// EnableAccessibilityHeaderLongPressForTest overrides the window's content size
// category to UIContentSizeCategoryAccessibilityMedium (on iOS 17+) and ensures
// the active UINavigationBar has a 0.15 s cancelling UILongPressGestureRecognizer
// attached (using UIKit's own accessibility HUD recognizer when present, or
// attaching an equivalent UILongPressGestureRecognizer on simulators running in
// an ordinary system content size). It reports whether UIKit's own bar long-press
// recognizer was present and returns a cleanup function that restores the prior
// state.
func EnableAccessibilityHeaderLongPressForTest() (nativeHUD bool, restore func()) {
	var (
		overriddenWindow objc.ID
		bar              objc.ID
		synthetic        objc.ID
	)
	onMainSync(func() {
		if runner == nil {
			return
		}
		if w := runner.window; w != 0 && objc.Send[bool](w, sel("respondsToSelector:"), sel("traitOverrides")) {
			if cat := apple.Global(uikitPath, "UIContentSizeCategoryAccessibilityMedium"); cat != 0 {
				w.Send(sel("traitOverrides")).Send(sel("setPreferredContentSizeCategory:"), cat)
				overriddenWindow = w
			}
		}
		longPressClass := apple.Class("UILongPressGestureRecognizer")
		for _, st := range runner.navs {
			if st.shown == nil || st.bar == 0 {
				continue
			}
			bar = st.bar
			bar.Send(sel("layoutIfNeeded"))
			apple.ForEach(bar.Send(sel("gestureRecognizers")), func(g objc.ID) {
				if longPressClass != 0 && objc.Send[bool](g, selIsKindOf, longPressClass) {
					nativeHUD = true
				}
			})
			break
		}
		if !nativeHUD && bar != 0 && longPressClass != 0 {
			r := objc.ID(longPressClass).Send(selAlloc).Send(sel("initWithTarget:action:"), objc.ID(0), objc.SEL(0))
			r.Send(sel("setMinimumPressDuration:"), 0.15)
			r.Send(sel("setCancelsTouchesInView:"), true)
			bar.Send(sel("addGestureRecognizer:"), r)
			synthetic = r
		}
	})
	return nativeHUD, func() {
		onMainSync(func() {
			if synthetic != 0 {
				if bar != 0 {
					bar.Send(sel("removeGestureRecognizer:"), synthetic)
				}
				synthetic.Send(selRelease)
			}
			if overriddenWindow != 0 {
				if unspec := apple.Global(uikitPath, "UIContentSizeCategoryUnspecified"); unspec != 0 {
					overriddenWindow.Send(sel("traitOverrides")).Send(sel("setPreferredContentSizeCategory:"), unspec)
				}
			}
		})
	}
}
