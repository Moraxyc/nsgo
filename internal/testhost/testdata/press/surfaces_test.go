package press

import (
	"testing"
	"time"

	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/desktop"
	"github.com/nsgo-dev/nsgo/nsgotest"
)

func TestStepsOnAnAppsOtherWindow(t *testing.T) {
	switch nsgotest.Target() {
	case "", "macos", "windows", "linux":
	default:
		t.Skip("needs an app with desktop windows")
	}

	app := nsgotest.StartApp(t, func(cx *core.Scope) {
		value := core.NewSignal(cx, "Initial")
		desktop.OpenWindow(cx, desktop.WindowOptions{Title: "Settings", Width: 300, Height: 220}, func(cx *core.Scope) core.Node {
			desktop.CurrentWindow(cx).OnClosing(cx, func(q *core.WindowClosing) {
				if value.Get() != "Parsed" {
					q.Cancel()
				}
			})
			cx.OnKey("f2", func() { value.Set("Parsed") })
			return core.View{TestID: "settings-window", Style: core.Style{Gap: 12}, Children: []core.Node{
				core.View{TestID: "save", Role: core.RoleButton, OnPress: func(core.PressEvent) { value.Set("Saved") }, Style: core.Style{Width: core.Pt(80), Height: core.Pt(40)}},
				core.Input{TestID: "name", Style: core.Style{Width: core.Pt(180), Height: core.Pt(32)}, OnChange: value.Set},
			}}
		})
		cx.SetMainView(func(*core.Scope) core.Node {
			return core.Text{TestID: "main-status", ContentFunc: value.Get}
		})
	}, nsgotest.Environment(core.Environment{OS: core.OSMacOS, Idiom: core.IdiomDesktop}))

	settings := app.Surface("title:Settings")
	if app.Surface("id:settings-window") != settings || app.Surface("index:1") != settings {
		t.Fatal("surface selectors did not resolve the same settings window")
	}
	if found := app.Surfaces(); len(found) != 2 || !found[0].Config().Main || found[1] != settings {
		t.Fatalf("surfaces are not main then settings: %v", found)
	}
	if len(app.Query("id:save")) != 0 {
		t.Fatal("the settings button leaked into the main window's model")
	}
	if settings.Close() {
		t.Fatal("OnClosing did not cancel")
	}
	settings.Press("id:save")
	app.Find("text:Saved")
	settings.Type("id:name", "Camera")
	settings.Find("text:Camera")
	app.Find("text:Camera")
	settings.Key("f2")
	app.Find("text:Parsed")
	if nsgotest.Target() != "" {
		settings.Screenshot("test-surfaces/settings")
	}
	if !settings.Close() || len(app.Surfaces()) != 1 {
		t.Fatal("closing settings left its surface in the open list")
	}
}

// TestAppClosesItsOtherWindow has the app ask to close its settings window and a panel, as their close buttons do: OnClosing may refuse, and the app goes on without the window it allows to close. Headless, the model only records the request, which Surface.Close answers.
func TestAppClosesItsOtherWindow(t *testing.T) {
	switch nsgotest.Target() {
	case "", "macos", "windows", "linux":
	default:
		t.Skip("needs an app with desktop windows")
	}

	asked, cleaned, keep := map[string]int{}, map[string]int{}, true
	content := func(name string) func(cx *core.Scope) core.Node {
		return func(cx *core.Scope) core.Node {
			desktop.CurrentWindow(cx).OnClosing(cx, func(q *core.WindowClosing) {
				if asked[name]++; keep {
					q.Cancel()
				}
			})
			cx.Cleanup(func() { cleaned[name]++ })
			return core.View{TestID: "done", Role: core.RoleButton, OnPress: func(core.PressEvent) { desktop.CloseWindow(cx) }, Style: core.Style{Width: core.Pt(80), Height: core.Pt(40)}}
		}
	}
	var settings, tools *desktop.Window
	app := nsgotest.StartApp(t, func(cx *core.Scope) {
		settings = desktop.OpenWindow(cx, desktop.WindowOptions{Title: "Settings", Width: 300, Height: 220}, content("settings"))
		tools = desktop.OpenPanel(cx, desktop.PanelOptions{Key: "tools", Width: 200, Height: 120}, content("tools"))
		tools.Show()
		cx.SetMainView(func(*core.Scope) core.Node { return core.Text{TestID: "main", Content: "Main"} })
	}, nsgotest.Environment(core.Environment{OS: core.OSWindows, Idiom: core.IdiomDesktop}))

	for i, name := range []string{"settings", "tools"} {
		w := []*desktop.Window{settings, tools}[i]
		s := app.Surface("index:1")
		ask := func() {
			s.Press("id:done")
			if nsgotest.Target() == "" {
				if got := s.Window(); len(got) == 0 || got[len(got)-1].Action != nsgotest.WindowClose {
					t.Fatalf("%s sent %+v, want a close request", name, got)
				}
				s.Close()
			}
		}
		keep = true
		ask()
		if asked[name] != 1 || cleaned[name] != 0 || w.Closed() {
			t.Fatalf("%s refused to close: OnClosing ran %d times, cleanups %d, Closed %v", name, asked[name], cleaned[name], w.Closed())
		}
		keep = false
		ask()
		if !w.Closed() && nsgotest.Target() != "" {
			app.WaitUntil(5*time.Second, w.Closed)
		}
		if asked[name] != 2 || cleaned[name] != 1 || !w.Closed() {
			t.Fatalf("%s: OnClosing ran %d times, cleanups %d, Closed %v, want a closed window", name, asked[name], cleaned[name], w.Closed())
		}
	}
	app.Find("id:main")
	if n := len(app.Surfaces()); n != 1 || app.Quits != 0 {
		t.Fatalf("%d windows are left and the app quit %d times, want the main window alone", n, app.Quits)
	}
}
