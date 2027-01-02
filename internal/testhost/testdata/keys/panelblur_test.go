package keys_test

import (
	"testing"

	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/nsgotest"
)

// TestBlurWindowHidesAPanel holds BlurWindow to one behavior headless and on every desktop: it hides a HideOnBlur panel, closes a CloseOnBlur one, and leaves one that never takes the focus.
func TestBlurWindowHidesAPanel(t *testing.T) {
	switch nsgotest.Target() {
	case "", "macos", "windows", "linux":
	default:
		t.Skip("panels are the desktops'")
	}
	for _, tc := range []struct {
		name            string
		opts            core.PanelOptions
		visible, closed bool
	}{
		{name: "hide", opts: core.PanelOptions{HideOnBlur: true}},
		{name: "close", opts: core.PanelOptions{CloseOnBlur: true}, closed: true},
		{name: "no activate", opts: core.PanelOptions{HideOnBlur: true, NoActivate: true}, visible: true},
		{name: "plain", visible: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var panel *core.Window
			closed := false
			app := nsgotest.StartApp(t, func(cx *core.Scope) {
				cx.OpenWindow(core.WindowOptions{Title: "main", Width: 200, Height: 120}, func(*core.Scope) core.Node { return core.View{} })
				tc.opts.Width, tc.opts.Height = 120, 80
				panel = cx.OpenPanel(tc.opts, func(*core.Scope) core.Node {
					return core.View{TestID: "panel", Style: core.Style{FlexGrow: 1}}
				})
				panel.OnClose(cx, func() { closed = true })
			}, nsgotest.Environment(core.Environment{OS: core.OSMacOS, Idiom: core.IdiomDesktop}))
			popup := app.Surface("id:panel")
			app.Post(panel.Show)
			app.Settle()
			popup.BlurWindow()
			var visible, gone bool
			app.Post(func() { visible, gone = panel.Visible(), closed })
			app.Settle()
			if visible != tc.visible || gone != tc.closed {
				t.Fatalf("after BlurWindow: visible %v, closed %v; want %v, %v", visible, gone, tc.visible, tc.closed)
			}
			if tc.closed {
				return
			}
			app.Post(panel.Show)
			app.Post(func() { visible = panel.Visible() })
			app.Settle()
			if !visible {
				t.Fatal("the panel did not show again")
			}
		})
	}
}
