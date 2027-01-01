//go:build js && wasm

package web

import (
	"syscall/js"
	"testing"
	"time"

	"github.com/nsgo-dev/nsgo/core"
)

// TestKeyShortcutsARIA gives a view's KeyShortcuts as aria-keyshortcuts in ARIA's spelling, "mod" by the browser's platform, follows KeyShortcutsFunc on the same element, and sets none without one.
func TestKeyShortcutsARIA(t *testing.T) {
	doc := js.Global().Get("document")
	if !doc.Truthy() {
		t.Skip("run with nsgo test -target web")
	}
	mount := doc.Call("createElement", "div")
	mount.Set("id", "nsgo-keyshortcuts")
	doc.Get("body").Call("appendChild", mount)
	defer mount.Call("remove")
	var keys *core.Signal[string]
	var scope *core.Scope
	mod := make(chan string, 1)
	s := open(func(cx *core.Scope) core.Node {
		scope, keys = cx, core.NewSignal(cx, "mod+k")
		if core.Untracked(cx, cx.Env().AppleKeys) {
			mod <- "Meta"
		} else {
			mod <- "Control"
		}
		return core.View{Children: []core.Node{
			core.View{TestID: "digit", Role: core.RoleButton, KeyShortcuts: "3"},
			core.View{TestID: "keys", Role: core.RoleButton, KeyShortcuts: "ctrl+shift++ alt+left space"},
			core.View{TestID: "bad", Role: core.RoleButton, KeyShortcuts: "ctrl+"},
			core.View{TestID: "none", Role: core.RoleButton},
			core.View{TestID: "func", Role: core.RoleButton, KeyShortcutsFunc: keys.Get},
		}}
	}, Options{Mount: "#nsgo-keyshortcuts"}, nil)
	defer s.engine.Close()
	find := func(id string) js.Value { return mount.Call("querySelector", "[data-testid="+id+"]") }
	attr := func(id string) string {
		if v := find(id).Call("getAttribute", "aria-keyshortcuts"); v.Truthy() {
			return v.String()
		}
		return ""
	}
	wait := func(what string, done func() bool) {
		t.Helper()
		for deadline := time.Now().Add(5 * time.Second); !done(); time.Sleep(10 * time.Millisecond) {
			if time.Now().After(deadline) {
				t.Fatalf("timed out waiting for %s; the attribute is %q", what, attr("func"))
			}
		}
	}
	wait("the views", func() bool { return find("func").Truthy() })
	command := <-mod
	for id, want := range map[string]string{"digit": "3", "keys": "Control+Shift+Plus Alt+ArrowLeft Space", "func": command + "+K"} {
		if got := attr(id); got != want {
			t.Errorf("%s has aria-keyshortcuts %q, want %q", id, got, want)
		}
	}
	for _, id := range []string{"bad", "none"} {
		if find(id).Call("hasAttribute", "aria-keyshortcuts").Bool() {
			t.Errorf("%s has aria-keyshortcuts %q, want none", id, attr(id))
		}
	}
	el := find("func")
	scope.Post(func() { keys.Set("escape") })
	wait("the shortcut to change", func() bool { return attr("func") == "Escape" })
	scope.Post(func() { keys.Set("") })
	wait("the shortcut to go", func() bool { return !find("func").Call("hasAttribute", "aria-keyshortcuts").Bool() })
	if !find("func").Equal(el) {
		t.Error("KeyShortcutsFunc remade the element")
	}
}
