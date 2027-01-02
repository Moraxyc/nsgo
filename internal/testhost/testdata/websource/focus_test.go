package websource_test

import (
	"testing"
	"time"

	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/nsgotest"
)

// TestFocusGoesIntoThePage takes the keyboard from a field to the page through the web view's Ref, and back.
func TestFocusGoesIntoThePage(t *testing.T) {
	switch nsgotest.Target() {
	case "macos", "linux", "windows":
	default:
		t.Skip("checks the desktop web views' keyboard focus")
	}
	var page, field core.Ref
	loaded := make(chan struct{}, 1)
	app := nsgotest.Start(t, func(*core.Scope) core.Node {
		return core.View{Children: []core.Node{
			core.Input{Ref: &field, TestID: "field", Style: core.Style{Width: core.Pt(200), Height: core.Pt(30)}},
			core.WebView{
				Ref: &page, TestID: "page", Source: core.WebHTML(`<!doctype html><p>A page</p>`, ""),
				Style: core.Style{Width: core.Pt(240), Height: core.Pt(140)},
				OnLoad: func(core.WebNavigation) {
					select {
					case loaded <- struct{}{}:
					default:
					}
				},
			},
		}}
	}, nsgotest.Size(260, 200))
	app.WaitUntil(30*time.Second, func() bool { return len(loaded) > 0 })
	focused := func(has, not string) {
		t.Helper()
		app.WaitUntil(10*time.Second, func() bool { return app.Find(has).Focused && !app.Find(not).Focused })
	}
	app.Focus("id:field")
	focused("id:field", "id:page")
	app.Post(page.Focus)
	focused("id:page", "id:field")
	app.Post(field.Focus)
	focused("id:field", "id:page")
}
