package ui

import (
	"testing"

	"github.com/nsgo-dev/nsgo/base"
	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/icons/lucide"
	"github.com/nsgo-dev/nsgo/nsgotest"
)

// The base controls pass KeyShortcuts and its func on, and ui's forms theirs or the Shortcut they show; a Shortcut that is a sequence, which KeyShortcuts would read as alternatives, is told to none.
func TestControlsTellTheirKeyShortcuts(t *testing.T) {
	if nsgotest.Target() != "" {
		t.Skip("headless props")
	}
	var key *core.Signal[string]
	app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
		key = core.NewSignal(cx, "ctrl+1")
		return core.View{Children: []core.Node{
			base.Button{TestID: "base-button", KeyShortcuts: "a"},
			base.Button{TestID: "base-button-func", KeyShortcutsFunc: key.Get},
			base.Toggle{TestID: "base-toggle", KeyShortcuts: "a"},
			base.Toggle{TestID: "base-toggle-func", KeyShortcutsFunc: key.Get},
			base.Checkbox{TestID: "base-checkbox", KeyShortcuts: "a"},
			base.Checkbox{TestID: "base-checkbox-func", KeyShortcutsFunc: key.Get},
			base.MenuItem{TestID: "base-item", KeyShortcuts: "a"},
			base.MenuItem{TestID: "base-item-func", KeyShortcutsFunc: key.Get},
			Press{TestID: "press", KeyShortcuts: "a"},
			Press{TestID: "press-func", KeyShortcutsFunc: key.Get},
			ToggleButton{Text: "Bold", TestID: "toggle", KeyShortcuts: "a"},
			ToggleButton{Text: "Bold", TestID: "toggle-func", KeyShortcutsFunc: key.Get},
			Checkbox{Text: "Wrap", TestID: "checkbox", KeyShortcuts: "a"},
			Checkbox{Text: "Wrap", TestID: "checkbox-func", KeyShortcutsFunc: key.Get},
			Button{Text: "Send", Shortcut: "a", TestID: "button"},
			Button{Icon: lucide.Plus, Label: "Add", Shortcut: "a", TestID: "button-icon"},
			Button{Text: "Comment", Shortcut: "ctrl+k ctrl+c", TestID: "button-sequence"},
			IconButton{Icon: lucide.Plus, Label: "Add", Shortcut: "a", TestID: "icon"},
			IconButton{Icon: lucide.Plus, Label: "Add", Shortcut: "a", Variant: IconButtonPrimary, TestID: "icon-circle"},
			SidebarButton{Text: "Search", Shortcut: "a", TestID: "sidebar"},
			MenuItem{Text: "Copy", Shortcut: "a", TestID: "item"},
			MenuItem{Text: "Copy", Shortcut: "g g", TestID: "item-sequence"},
			Command{TestID: "command", Label: "Commands", Items: func() []base.CommandItem {
				return []base.CommandItem{{ID: "new", Label: "New file", Shortcut: "a"}, {ID: "top", Label: "Go to top", Shortcut: "g g"}}
			}, Style: core.Style{Height: core.Pt(300)}},
		}}
	}, nsgotest.Environment(core.Environment{OS: core.OSLinux, Idiom: core.IdiomDesktop}), nsgotest.Size(600, 2000))
	check := func(selector, want string) {
		t.Helper()
		if got := app.FindMounted(selector).Props.KeyShortcuts; got != want {
			t.Errorf("%s has KeyShortcuts %q, want %q", selector, got, want)
		}
	}
	for _, id := range []string{"base-button", "base-toggle", "base-checkbox", "base-item", "press", "toggle", "checkbox", "button", "button-icon", "icon", "icon-circle", "sidebar", "item"} {
		check("id:"+id, "a")
	}
	check("role:option New file", "a")
	for _, selector := range []string{"id:button-sequence", "id:item-sequence", "role:option Go to top"} {
		check(selector, "")
	}
	for _, want := range []string{"ctrl+1", "ctrl+2"} {
		key.Set(want)
		app.Settle()
		for _, id := range []string{"base-button", "base-toggle", "base-checkbox", "base-item", "press", "toggle", "checkbox"} {
			check("id:"+id+"-func", want)
		}
	}
}
