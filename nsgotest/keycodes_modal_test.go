package nsgotest

import (
	"fmt"
	"testing"

	"github.com/nsgo-dev/nsgo/base"
	"github.com/nsgo-dev/nsgo/core"
)

// A modal-aware key read reports nothing while a dialog covers the scope's views, treating a key held when it opens as released, while the window-wide read keeps reporting it; keys pressed after the dialog closes read normally (#5826).
func TestKeyCodesDownInIgnoresKeysUnderDialog(t *testing.T) {
	if Target() != "" {
		t.Skip("checks the headless model")
	}
	var open *core.Signal[bool]
	app := Start(t, func(cx *core.Scope) core.Node {
		open = core.NewSignal(cx, false)
		return core.View{Children: []core.Node{
			core.Text{TestID: "keys", ContentFunc: func() string {
				return fmt.Sprintf("%v %v/%v %v/%v", core.KeyCodesDownIn(cx), core.KeyCodeHeldIn(cx, "KeyW"), core.KeyCodesDown(cx), core.KeysDownIn(cx), core.KeysDown(cx))
			}},
			core.Show{When: open.Get, Then: func(*core.Scope) core.Node {
				return base.Dialog{Open: func() bool { return true }, Label: "Paused", Children: []core.Node{core.Text{Content: "Paused"}}}
			}},
		}}
	}, Environment(core.Environment{OS: core.OSMacOS, Idiom: core.IdiomDesktop}))
	show := func(want string) {
		t.Helper()
		if got := app.Find("id:keys").Text; got != want {
			t.Fatalf("held keys = %q, want %q", got, want)
		}
	}
	show("[] false/[] []/[]")
	app.KeyCodeDown("KeyW")
	show("[KeyW] true/[KeyW] [w]/[w]")
	app.Post(func() { open.Set(true) })
	app.Settle()
	show("[] false/[KeyW] []/[w]")
	app.KeyCodeUp("KeyW")
	show("[] false/[] []/[]")
	app.Post(func() { open.Set(false) })
	app.Settle()
	show("[] false/[] []/[]")
	app.KeyCodeDown("KeyA")
	show("[KeyA] false/[KeyA] [a]/[a]")
	app.KeyCodeUp("KeyA")
	show("[] false/[] []/[]")
}
