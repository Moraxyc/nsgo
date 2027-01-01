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
