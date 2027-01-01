//go:build ios && nsgotest

package ios

import (
	"regexp"

	"github.com/ebitengine/purego/objc"

	"github.com/nsgo-dev/nsgo/internal/platform/apple"
)

var objectAddress = regexp.MustCompile(`0x[0-9a-f]+`)

// SceneControlStyleForTest asks the scene's delegate for its window controls' style, as UIKit does, with Options.MinimalControls set to minimal, and returns it and UIKit's automatic and minimal styles. UIKit makes a new object for each, equal to no other, so they are its descriptions without the address. All are empty before iOS 26, which has no such styles.
func SceneControlStyleForTest(minimal bool) (got, automaticStyle, minimalStyle string) {
	onMainSync(func() {
		class := objc.ID(objc.GetClass("UISceneWindowingControlStyle"))
		if class == 0 {
			return
		}
		describe := func(style objc.ID) string {
			return objectAddress.ReplaceAllString(apple.GoString(style.Send(sel("description"))), "")
		}
		old := minimalControls
		defer func() { minimalControls = old }()
		minimalControls = minimal
		scene := runner.window.Send(sel("windowScene"))
		got = describe(scene.Send(sel("delegate")).Send(sel("preferredWindowingControlStyleForScene:"), scene))
		automaticStyle = describe(class.Send(sel("automaticStyle")))
		if !onTV() {
			minimalStyle = describe(class.Send(sel("minimalStyle")))
		}
	})
	return got, automaticStyle, minimalStyle
}
