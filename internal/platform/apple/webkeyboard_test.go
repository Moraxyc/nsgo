//go:build darwin && !ios

package apple

import (
	"testing"

	"github.com/ebitengine/purego/objc"
)

// WebKit on iOS takes the bar over the keyboard from the web view's own inputAccessoryView.
func TestBareKeyboardWebHasNoToolbar(t *testing.T) {
	onMain(func() {
		loadWebKit()
		for _, bare := range []bool{false, true} {
			if got := webViewClass(bare); got != Class("WKWebView") {
				t.Errorf("macOS has no toolbar to hide, but NoKeyboardToolbar %v gives the class %v", bare, got)
			}
		}
		config := objc.ID(Class("WKWebViewConfiguration")).Send(sel("new"))
		defer config.Send(sel("release"))
		web := objc.ID(bareKeyboardWeb()).Send(sel("alloc")).Send(sel("initWithFrame:configuration:"), Rect(0, 0, 100, 100), config)
		defer web.Send(sel("release"))
		if bar := web.Send(sel("inputAccessoryView")); bar != 0 {
			t.Errorf("inputAccessoryView = %v, want none", bar)
		}
	})
}
