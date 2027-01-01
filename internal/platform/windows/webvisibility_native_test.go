//go:build windows

package windows

import (
	"testing"
	"time"

	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/internal/driver"
)

func TestWebView2VisibilityFollowsWindow(t *testing.T) {
	if !inWebHistoryProcess(t) {
		return
	}
	t.Setenv("WEBVIEW2_USER_DATA_FOLDER", webView2TestProfile(t))
	loaded := make(chan error, 1)
	hwnd := startApp(t, "NSGo web visibility", func(*core.Scope) core.Node {
		return core.WebView{
			Source:  core.WebHTML("<p>visible</p>", ""),
			Style:   core.Style{FlexGrow: 1},
			OnLoad:  func(core.WebNavigation) { loaded <- nil },
			OnError: func(err error) { loaded <- err },
		}
	}, 320, 180)
	select {
	case err := <-loaded:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(30 * time.Second):
		t.Fatal("web view did not load")
	}
	const controllerGetIsVisible = 3
	var controller *comObject
	check := func(stage string, want bool) {
		t.Helper()
		onMain(t, hwnd, func(w *window) {
			if len(w.webs) != 1 {
				t.Fatalf("%s: got %d web views, want 1", stage, len(w.webs))
			}
			for wv := range w.webs {
				if wv.controller == nil {
					t.Fatalf("%s: no controller", stage)
				}
				if controller != nil && wv.controller != controller {
					t.Fatalf("%s: controller replaced", stage)
				}
				controller = wv.controller
				if got := controller.getBool(controllerGetIsVisible); got != want {
					t.Errorf("%s: controller IsVisible = %v, want %v", stage, got, want)
				}
			}
		})
	}
	// WM_SHOWWINDOW posts the visibility update. Check it on the next turn.
	command := func(action driver.WindowAction) {
		onMain(t, hwnd, func(w *window) { w.windowCommand(&driver.WindowCommand{Action: action}) })
	}
	check("initial", true)
	command(driver.WindowHide)
	check("hidden", false)
	command(driver.WindowShow)
	check("shown again", true)
	command(driver.WindowMinimize)
	check("minimized", false)
	command(driver.WindowOrderFront)
	check("restored", true)
}
