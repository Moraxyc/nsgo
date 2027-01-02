//go:build linux && !android

package linux

import (
	"os"
	"os/exec"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/nsgo-dev/nsgo/core"
)

// TestPressReachesATSPI has another process list and run the actions of a mounted view, as Orca and UI automation do, while the view takes and leaves presses, a context menu and roles, and is disabled by itself and by a view around it (#7809).
func TestPressReachesATSPI(t *testing.T) {
	if want, ok := os.LookupEnv("NSGO_TEST_PRESS_WANT"); ok {
		node, _, _, clear := findAccessTestNode(t)
		defer gObjectUnref(node)
		actions := loadATSPIActions(t)
		for deadline := time.Now().Add(5 * time.Second); ; time.Sleep(20 * time.Millisecond) {
			clear(node)
			names := actions.names(node)
			sorted := slices.Sorted(slices.Values(names))
			if strings.Join(sorted, " ") == want {
				if at := slices.Index(names, "view.press"); at >= 0 {
					actions.run(t, node, at)
				}
				return
			}
			if time.Now().After(deadline) {
				t.Fatalf("the view offers %q, want %q", sorted, want)
			}
		}
	}
	if os.Getenv("NSGO_TEST_ACCESS_PROCESS") != t.Name() {
		bus, err := exec.LookPath("dbus-run-session")
		if err != nil {
			t.Skip("needs dbus-run-session")
		}
		cmd := exec.Command(bus, "--", os.Args[0], "-test.run=^"+t.Name()+"$", "-test.v", "-test.timeout=120s")
		cmd.Env = append(os.Environ(), "NSGO_TEST_ACCESS_PROCESS="+t.Name(), "GTK_A11Y=atspi")
		runAccessibilityProcess(t, cmd)
		return
	}
	type control struct {
		name string
		role core.Role
		// press, menu and activate say what the view listens for, off and around what is disabled, and inside that the presses are of the view around it.
		press, menu, activate, off, around, inside bool
	}
	var state *core.Signal[control]
	var heard *core.Signal[string]
	var scope *core.Scope
	w := startTestWindow(t, func(cx *core.Scope) core.Node {
		scope = cx
		state = core.NewSignal(cx, control{name: "mounted"})
		heard = core.NewSignal(cx, "")
		cx.Effect(func() { cx.SetTitle("access-press|" + state.Get().name + "|" + heard.Get()) })
		say := func(s string) func(core.PressEvent) {
			return func(core.PressEvent) { heard.Set(heard.GetUntracked() + s) }
		}
		return core.Dynamic(func(cx *core.Scope) core.Node {
			c := state.Get()
			v := core.View{Role: c.role, Label: accessTestLabel, Disabled: func() bool { return state.Get().off }, Style: core.Style{Width: core.Pt(100), Height: core.Pt(40)}}
			if c.press {
				v.OnPressDown, v.OnPressUp, v.OnPress = say("down "), say("up "), say("press")
			}
			if c.menu {
				v.OnContextMenu = func(core.ContextMenuEvent) { heard.Set(heard.GetUntracked() + "menu") }
			}
			if c.activate {
				v.AccessibilityActions = []core.AccessibilityAction{{Name: core.ActionActivate}}
				v.OnAccessibilityAction = func(name string) { heard.Set(heard.GetUntracked() + name) }
			}
			around := core.View{Role: core.RoleGroup, Disabled: func() bool { return state.Get().around }, Children: []core.Node{v}}
			if c.inside {
				around.OnPress = say("around")
			}
			return around
		})
	}, Options{Title: "access-press", Width: 150, Height: 150})
	waitForTitle(t, w, "access-press|mounted|")
	const pressed = "down up press"
	for _, step := range []struct {
		control
		want, heard string
	}{
		{control{name: "button", role: core.RoleButton, press: true}, "view.press", pressed},
		{control{name: "disabled", role: core.RoleButton, press: true, off: true}, "", ""},
		{control{name: "enabled", role: core.RoleButton, press: true}, "view.press", pressed},
		{control{name: "in a disabled view", role: core.RoleButton, press: true, around: true}, "", ""},
		{control{name: "in an enabled view", role: core.RoleButton, press: true}, "view.press", pressed},
		{control{name: "no handler", role: core.RoleButton}, "", ""},
		{control{name: "handler again", role: core.RoleButton, press: true}, "view.press", pressed},
		{control{name: "with a menu", role: core.RoleButton, press: true, menu: true}, "menu.popup view.press", pressed},
		{control{name: "a menu alone", role: core.RoleButton, menu: true}, "menu.popup", ""},
		{control{name: "radio button", role: core.RoleRadio, press: true}, "view.press", pressed},
		{control{name: "tab", role: core.RoleTab, press: true}, "view.press", pressed},
		{control{name: "switch", role: core.RoleSwitch, press: true}, "view.press", pressed},
		{control{name: "row", role: core.RoleOption, press: true}, "view.press", pressed},
		{control{name: "no role", press: true}, "view.press", pressed},
		{control{name: "activated instead", role: core.RoleButton, press: true, activate: true}, "view.press", "activate"},
		{control{name: "in a view that takes presses", role: core.RoleGroup, inside: true}, "", ""},
	} {
		scope.Post(func() { heard.Set(""); state.Set(step.control) })
		waitForTitle(t, w, "access-press|"+step.name+"|")
		cmd := exec.Command(os.Args[0], "-test.run=^"+t.Name()+"$", "-test.v", "-test.timeout=20s")
		cmd.Env = append(os.Environ(), "NSGO_TEST_PRESS_WANT="+step.want)
		runAccessibilityProcess(t, cmd)
		waitForTitle(t, w, "access-press|"+step.name+"|"+step.heard)
	}
}
