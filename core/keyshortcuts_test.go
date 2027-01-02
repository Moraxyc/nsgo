package core_test

import (
	"testing"

	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/nsgotest"
)

// A view's KeyShortcuts reach its props normalized, "mod" by the platform's keys, follow their func on the same view, ignore what OnKey binds nothing for, and bind no key.
func TestKeyShortcuts(t *testing.T) {
	if nsgotest.Target() != "" {
		t.Skip("headless props")
	}
	for _, c := range []struct {
		os    core.OS
		apple bool
		mod   string
	}{{core.OSMacOS, true, "meta"}, {core.OSWindows, false, "ctrl"}} {
		var keys *core.Signal[string]
		presses, bound := 0, 0
		app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
			keys = core.NewSignal(cx, "mod+k")
			cx.OnKey("5", func() { bound++ })
			press := func(core.PressEvent) { presses++ }
			return core.View{Children: []core.Node{
				core.View{TestID: "fixed", Role: core.RoleButton, KeyShortcuts: "Mod + Shift + K  F5", OnPress: press},
				core.View{TestID: "func", Role: core.RoleButton, KeyShortcutsFunc: keys.Get, OnPress: press},
				core.View{TestID: "digit", Role: core.RoleButton, KeyShortcuts: "3", OnPress: press},
				core.View{TestID: "bad", Role: core.RoleButton, KeyShortcuts: "3 ctrl+", OnPress: press},
				core.View{TestID: "none", Role: core.RoleButton, OnPress: press},
			}}
		}, nsgotest.Environment(core.Environment{OS: c.os, Idiom: core.IdiomDesktop, AppleKeyboard: c.apple}))
		check := func(id, want string) {
			t.Helper()
			if got := app.FindMounted("id:" + id).Props.KeyShortcuts; got != want {
				t.Errorf("%v: %s has KeyShortcuts %q, want %q", c.os, id, got, want)
			}
		}
		fixed := map[bool]string{true: "shift+meta+k f5", false: "ctrl+shift+k f5"}[c.apple]
		check("fixed", fixed)
		check("func", c.mod+"+k")
		check("digit", "3")
		check("bad", "")
		check("none", "")
		id := app.FindMounted("id:func").ID
		for _, step := range []struct{ set, want string }{{"escape mod+.", "escape " + c.mod + "+."}, {"ctrl+", ""}, {"7", "7"}, {"", ""}} {
			keys.Set(step.set)
			app.Settle()
			check("func", step.want)
		}
		if app.FindMounted("id:func").ID != id {
			t.Error("KeyShortcutsFunc remade the view")
		}
		app.Key("3")
		app.Key("5")
		if presses != 0 || bound != 1 {
			t.Errorf("%v: KeyShortcuts pressed %d buttons, and OnKey ran %d times; want 0 and 1", c.os, presses, bound)
		}
	}
}
