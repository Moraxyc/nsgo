//go:build ios

package ios

import (
	"github.com/ebitengine/purego/objc"

	"github.com/nsgo-dev/nsgo/internal/driver"
	"github.com/nsgo-dev/nsgo/internal/platform/apple"
)

// minimalControls is Options.MinimalControls.
var minimalControls bool

// sceneControlStyle answers preferredWindowingControlStyleForScene:, by which
// iPadOS 26 and later place a window's close, minimize and resize controls.
// tvOS asks as well, but has no minimal style.
func sceneControlStyle(objc.ID, objc.SEL, objc.ID) objc.ID {
	style := sel("automaticStyle")
	if minimalControls && !onTV() {
		style = sel("minimalStyle")
	}
	return objc.ID(apple.Class("UISceneWindowingControlStyle")).Send(style)
}

// coveredByControls is how much further than its safe area the window's close, minimize and resize controls reach into view from the left or the right, in a window on iPadOS 26 and later (#7568). UIKit tells it as the safe area that is adapted to the corners, and keeps its own bars clear of the controls by it. The horizontal axis moves content beside the controls, the vertical one below them.
func coveredByControls(view objc.ID) driver.Edges {
	region := objc.ID(objc.GetClass("UIViewLayoutRegion"))
	if region == 0 {
		return driver.Edges{}
	}
	const none, horizontal = 0, 1
	insets := func(axis int) edgeInsets {
		return objc.Send[edgeInsets](view, sel("edgeInsetsForLayoutRegion:"), region.Send(sel("safeAreaLayoutRegionWithCornerAdaptation:"), axis))
	}
	plain, adapted := insets(none), insets(horizontal)
	return controlEdges(driver.Points(adapted.Left-plain.Left), driver.Points(adapted.Right-plain.Right))
}
