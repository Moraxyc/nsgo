package core_test

import (
	"slices"
	"testing"

	"github.com/nsgo-dev/nsgo/base"
	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/nsgotest"
)

func removeRowApp(t *testing.T, keyed bool, itemTestID bool) (*nsgotest.App, *core.Signal[[]string]) {
	t.Helper()
	var items *core.Signal[[]string]
	app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
		items = core.NewSignalFunc(cx, []string{"a", "b", "c", "d"}, slices.Equal[[]string])
		row := func(s string) core.Node {
			button := base.Button{Label: "Remove " + s, Children: []core.Node{core.Text{Content: "×"}},
				OnPress: func(core.PressEvent) {
					items.Update(func(all []string) []string {
						return slices.DeleteFunc(slices.Clone(all), func(x string) bool { return x == s })
					})
				}}
			if itemTestID {
				button.TestID = "remove-" + s
			}
			return core.View{Children: []core.Node{core.Text{Content: s}, button}}
		}
		return core.Dynamic(func(*core.Scope) core.Node {
			if keyed {
				return core.Each(items.Get, func(s string) string { return s }, func(_ *core.Scope, item func() string, _ func() int) core.Node {
					return row(item())
				})
			}
			var rows []core.Node
			for _, s := range items.Get() {
				rows = append(rows, row(s))
			}
			return core.View{Children: rows}
		})
	}, nsgotest.Environment(core.Environment{OS: core.OSMacOS, Idiom: core.IdiomDesktop}))
	return app, items
}

func TestDynamicSecondEnterDoesNotRemoveNextRow(t *testing.T) {
	for _, c := range []struct {
		name       string
		keyed      bool
		itemTestID bool
	}{
		{"Dynamic without test IDs", false, false},
		{"Dynamic with an item test ID", false, true},
		{"keyed Each", true, false},
	} {
		t.Run(c.name, func(t *testing.T) {
			app, items := removeRowApp(t, c.keyed, c.itemTestID)
			app.Key("tab")
			app.Key("tab")
			app.Key("enter")
			app.Key("enter")
			if got := items.GetUntracked(); !slices.Equal(got, []string{"a", "c", "d"}) {
				t.Errorf("two presses of Enter left %v, want [a c d]", got)
			}
		})
	}
}

func TestTabAfterFocusedButtonBecomesPlain(t *testing.T) {
	button := func(name string, press func()) core.Node {
		return base.Button{Label: name, TestID: name, Children: []core.Node{core.Text{Content: name}}, OnPress: func(core.PressEvent) { press() }}
	}
	nop := func() {}
	for _, tc := range []struct {
		name     string
		layout   string // "slot", "wrapped", "group"
		sameID   bool
		replace  string // "plain", "nofocus", "unfocusable", "disabled"
		wantNext string
		wantPrev string
	}{
		{"plain view without TestID", "slot", false, "plain", "cancel", "first"},
		{"plain view with same TestID", "slot", true, "plain", "cancel", "first"},
		{"NoFocus view", "slot", false, "nofocus", "last", "first"},
		{"Focusable false view", "slot", false, "unfocusable", "last", "first"},
		{"disabled button", "slot", false, "disabled", "last", "first"},
		{"wrapped in kept View", "wrapped", false, "plain", "cancel", "first"},
		{"wrapped in Group", "group", false, "plain", "cancel", "first"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			for _, move := range []struct {
				name string
				back bool
				use  func(app *nsgotest.App, cx *core.Scope)
			}{
				{"Tab", false, func(app *nsgotest.App, _ *core.Scope) { app.Key("tab") }},
				{"Shift+Tab", true, func(app *nsgotest.App, _ *core.Scope) { app.Key("shift+tab") }},
				{"MoveFocus Next", false, func(app *nsgotest.App, cx *core.Scope) { core.MoveFocus(cx, core.FocusDirNext, true); app.Settle() }},
				{"MoveFocus Prev", true, func(app *nsgotest.App, cx *core.Scope) { core.MoveFocus(cx, core.FocusDirPrev, true); app.Settle() }},
			} {
				t.Run(move.name, func(t *testing.T) {
					var cx *core.Scope
					var focusOut int
					app := nsgotest.Start(t, func(s *core.Scope) core.Node {
						cx = s
						busy := core.NewSignal(s, false)
						slot := func() core.Node {
							if busy.Get() {
								switch tc.replace {
								case "nofocus":
									return core.View{NoFocus: true, OnPress: func(core.PressEvent) {}, Children: []core.Node{core.Text{Content: "Loading"}}}
								case "unfocusable":
									return core.View{Focusable: func() bool { return false }, OnPress: func(core.PressEvent) {}, Children: []core.Node{core.Text{Content: "Loading"}}}
								case "disabled":
									return base.Button{Label: "load", Disabled: func() bool { return true }, Children: []core.Node{core.Text{Content: "Loading"}}, OnPress: func(core.PressEvent) {}}
								default:
									v := core.View{Children: []core.Node{core.Text{Content: "Loading"}, button("cancel", nop)}}
									if tc.sameID {
										v.TestID = "slot"
									}
									return v
								}
							}
							btn := base.Button{
								Label:    "load",
								Children: []core.Node{core.Text{Content: "load"}},
								OnPress:  func(core.PressEvent) { busy.Set(true) },
							}
							if tc.sameID {
								btn.TestID = "slot"
							}
							return btn
						}
						switch tc.layout {
						case "wrapped":
							return core.View{OnFocusOut: func() { focusOut++ }, Children: []core.Node{
								core.Dynamic(func(*core.Scope) core.Node {
									return core.View{Children: []core.Node{button("first", nop), slot(), button("last", nop)}}
								}),
							}}
						case "group":
							return core.View{OnFocusOut: func() { focusOut++ }, Children: []core.Node{
								core.Dynamic(func(*core.Scope) core.Node {
									return core.Group{button("first", nop), slot(), button("last", nop)}
								}),
							}}
						default:
							return core.View{OnFocusOut: func() { focusOut++ }, Children: []core.Node{
								button("first", nop),
								core.Dynamic(func(*core.Scope) core.Node { return slot() }),
								button("last", nop),
							}}
						}
					}, nsgotest.Environment(core.Environment{OS: core.OSMacOS, Idiom: core.IdiomDesktop}))

					app.Key("tab")
					app.Key("tab")
					app.Key("enter")
					if focusOut != 1 {
						t.Errorf("OnFocusOut ran %d times, want 1", focusOut)
					}
					for _, id := range []string{"first", "cancel", "last"} {
						if v := app.Query("id:" + id); len(v) > 0 && v[0].Focused {
							t.Fatalf("%q unexpectedly held focus before %s", id, move.name)
						}
					}
					move.use(app, cx)
					want := tc.wantNext
					if move.back {
						want = tc.wantPrev
					}
					if !app.Find(want).Focused {
						t.Errorf("%s did not move focus to %q:\n%s", move.name, want, app.Dump())
					}
				})
			}
		})
	}
}

func TestDynamicRerunPreservesExistingFocusStart(t *testing.T) {
	button := func(name string, press func()) core.Node {
		return base.Button{Label: name, TestID: name, Children: []core.Node{core.Text{Content: name}}, OnPress: func(core.PressEvent) { press() }}
	}
	nop := func() {}
	var busy *core.Signal[bool]
	var tick *core.Signal[int]
	app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
		busy = core.NewSignal(cx, false)
		tick = core.NewSignal(cx, 0)
		return core.Dynamic(func(*core.Scope) core.Node {
			_ = tick.Get()
			var mid core.Node
			if busy.Get() {
				mid = core.View{Children: []core.Node{core.Text{Content: "Loading"}, button("cancel", nop)}}
			} else {
				mid = base.Button{Label: "load", Children: []core.Node{core.Text{Content: "load"}}, OnPress: func(core.PressEvent) { busy.Set(true) }}
			}
			return core.View{Children: []core.Node{button("first", nop), mid, button("last", nop)}}
		})
	}, nsgotest.Environment(core.Environment{OS: core.OSMacOS, Idiom: core.IdiomDesktop}))

	app.Key("tab")
	app.Key("tab")
	app.Key("enter")
	// Trigger another Dynamic rerun before Tab is pressed.
	tick.Set(1)
	app.Settle()
	app.Key("tab")
	if !app.Find("cancel").Focused {
		t.Errorf("Tab after follow-up Dynamic rerun did not reach cancel:\n%s", app.Dump())
	}
}
