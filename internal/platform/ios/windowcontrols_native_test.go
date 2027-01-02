//go:build ios && nsgotest

package ios_test

import (
	"fmt"
	"testing"
	"time"

	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/desktop"
	"github.com/nsgo-dev/nsgo/internal/platform/ios"
	"github.com/nsgo-dev/nsgo/nsgotest"
)

// TestSceneControlStyle asks the scene's delegate how iPadOS shows a window's controls: as the system does by default, or in the minimal style the app chose, which tvOS lacks.
func TestSceneControlStyle(t *testing.T) {
	app := nsgotest.Start(t, func(cx *core.Scope) core.Node { return core.Text{TestID: "text", Content: "Text"} })
	app.WaitFor("id:text", 5*time.Second)
	got, automatic, minimal := ios.SceneControlStyleForTest(false)
	if automatic == "" {
		t.Skip("window controls have no style before iOS 26")
	}
	if got != automatic {
		t.Errorf("by default the scene asks for %q, want %q", got, automatic)
	}
	want := minimal
	if want == "" {
		want = automatic
	}
	if got, _, _ := ios.SceneControlStyleForTest(true); got != want {
		t.Errorf("with minimal controls the scene asks for %q, want %q", got, want)
	}
	if minimal == automatic {
		t.Errorf("UIKit describes both styles as %q", minimal)
	}
}

// TestFullScreenHasNoWindowControls reads the area of the window controls in full screen, where only the rounded corners of the display are left.
func TestFullScreenHasNoWindowControls(t *testing.T) {
	app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
		return core.Text{TestID: "area", ContentFunc: func() string { return fmt.Sprintf("controls %+v", desktop.TitleBar(cx)) }}
	})
	if got, want := app.WaitFor("id:area", 5*time.Second).Text, fmt.Sprintf("controls %+v", core.Edges{}); got != want {
		t.Errorf("%s, want %s", got, want)
	}
}
