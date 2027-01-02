package main

import (
	"testing"

	"github.com/nsgo-dev/nsgo/nsgotest"
)

// TestSystemContextMenu opens iOS's own context menu in the ContextMenu playground with its System knob on Auto (ui.SystemAuto) and chooses from it.
func TestSystemContextMenu(t *testing.T) {
	if target := nsgotest.Target(); target != "" && target != "ios_simulator" {
		t.Skip("iOS alone has a system context menu")
	}
	app := startPhone(t)
	openPhone(app, "Menu")
	const trigger = "text:Long-press here >> nth=0"
	const system = "id:controls-ContextMenu >> id:knob-System"
	if got := app.FindMounted(system).NativeProps["selectedIndex"]; got != 1 {
		t.Fatalf("System selection = %v, want Auto", got)
	}
	app.SelectTab(system, 0)
	app.LongPress(trigger)
	if len(app.PopupMenu) > 0 || !app.Exists("role:menuitem Copy") {
		t.Fatalf("with System off the hold opened %+v", app.PopupMenu)
	}
	app.Press("role:menuitem Copy")
	app.SelectTab(system, 1)
	app.LongPress(trigger)
	if len(app.PopupMenu) != 6 || app.Exists("role:menuitem Copy") {
		t.Fatalf("with System on the hold opened %+v", app.PopupMenu)
	}
	app.ChoosePopup("More", "Apple")
	if !app.Exists("text:Menu: Apple") {
		t.Fatal("the item chosen did not run")
	}
}
