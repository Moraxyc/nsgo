package ui

import (
	"testing"
	"time"

	"github.com/nsgo-dev/nsgo/base"
	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/internal/driver"
)

// TestPopover opens a popover from its trigger and closes it with Escape.
func TestPopover(t *testing.T) {
	each(t, func(t *testing.T, e core.Environment) {
		app, _ := start(t, e, func(cx *core.Scope) core.Node {
			open := core.NewSignal(cx, false)
			return core.View{Style: core.Style{AlignItems: core.AlignStart}, Children: []core.Node{
				Popover{Open: open.Get, OnOpenChange: func(v bool, _ base.Reason) { open.Set(v) }, TestID: "filters",
					Trigger: Button{Text: "Filters"}, Children: []core.Node{core.Text{Content: "Popover body"}}},
			}}
		})
		app.Press("filters")
		if surface := app.Find("Popover body").Parent; surface.Style.CornerRadius != RadiusCard {
			t.Fatalf("popover radius = %v, want a card's", surface.Style.CornerRadius)
		}
		app.Key("Escape")
		if app.Exists("Popover body") {
			t.Fatal("Escape left the popover open")
		}
	})
}

// TestPopoverDisabledTrigger keeps a disabled trigger's popover closed while its tooltip still shows.
func TestPopoverDisabledTrigger(t *testing.T) {
	app, _ := start(t, desktopEnv, func(cx *core.Scope) core.Node {
		return core.View{Style: core.Style{AlignItems: core.AlignStart, Padding: core.All(40)}, Children: []core.Node{
			Tooltip{Text: "Nothing to ship", TestID: "tip", Trigger: Popover{TestID: "ship",
				Trigger:  Button{Text: "Ship", Disabled: func() bool { return true }},
				Children: []core.Node{core.Text{Content: "Popover body"}}}},
		}}
	})
	if app.Enabled("id:ship") {
		t.Fatal("the disabled trigger takes input")
	}
	app.MouseDown("id:ship", driver.MouseButtonLeft)
	app.MouseUp("id:ship", driver.MouseButtonLeft)
	if app.Exists("Popover body") {
		t.Fatal("a press on the disabled trigger opened the popover")
	}
	app.Hover("id:ship")
	app.Advance(600 * time.Millisecond)
	app.Find("Nothing to ship")
	if app.Exists("Popover body") {
		t.Fatal("hovering the disabled trigger opened the popover")
	}
}

// TestPopoverOnPressVetoesOpening runs OnPress before opening, staying closed while it returns false.
func TestPopoverOnPressVetoesOpening(t *testing.T) {
	each(t, func(t *testing.T, e core.Environment) {
		confirm, presses, shipped := false, 0, 0
		app, _ := start(t, e, func(cx *core.Scope) core.Node {
			return core.View{Style: core.Style{AlignItems: core.AlignStart}, Children: []core.Node{
				Popover{TestID: "ship", Trigger: Button{Text: "Ship"},
					OnPress: func() bool {
						presses++
						if !confirm {
							shipped++
						}
						return confirm
					},
					Children: []core.Node{core.Text{Content: "Push to main?"}}},
			}}
		})
		app.Press("id:ship")
		if app.Exists("Push to main?") || presses != 1 || shipped != 1 {
			t.Fatalf("vetoed press: open = %v, presses = %d, shipped = %d", app.Exists("Push to main?"), presses, shipped)
		}
		confirm = true
		app.Press("id:ship")
		if !app.Exists("Push to main?") || presses != 2 || shipped != 1 {
			t.Fatalf("allowed press: open = %v, presses = %d, shipped = %d", app.Exists("Push to main?"), presses, shipped)
		}
		app.Press("id:ship")
		if app.Exists("Push to main?") || presses != 2 {
			t.Fatalf("closing press: open = %v, presses = %d", app.Exists("Push to main?"), presses)
		}
	})
}

// TestPopoverPopupLabel names the popup dialog independently from its trigger and updates in place with PopupLabelFunc.
func TestPopoverPopupLabel(t *testing.T) {
	each(t, func(t *testing.T, e core.Environment) {
		var popupLabel *core.Signal[string]
		app, _ := start(t, e, func(cx *core.Scope) core.Node {
			popupLabel = core.NewSignal(cx, "Appearance")
			return core.View{Style: core.Style{AlignItems: core.AlignStart}, Children: []core.Node{
				Popover{
					TestID:     "static",
					Label:      "Look",
					PopupLabel: "Look options",
					Trigger:    Button{Text: "Open"},
					Children:   []core.Node{Button{Text: "One", TestID: "one"}},
				},
				Popover{
					TestID:         "dynamic",
					Label:          "Display",
					PopupLabel:     "Ignored",
					PopupLabelFunc: popupLabel.Get,
					Trigger:        Button{Text: "Display"},
					Children:       []core.Node{Button{Text: "Apply", TestID: "apply"}},
				},
			}}
		})

		app.Press("id:static")
		if got := app.Find("id:static").Props.Label; got != "Look" {
			t.Fatalf("static trigger label = %q, want Look", got)
		}
		if got := app.Find("role:dialog Look options").Props.Label; got != "Look options" {
			t.Fatalf("static popup label = %q, want Look options", got)
		}
		app.Key("Escape")

		app.Press("id:dynamic")
		before := app.Find("role:dialog Appearance")
		if e.Idiom == core.IdiomDesktop {
			app.Focus("id:apply")
		}
		app.Post(func() { popupLabel.Set("Apparence") })
		app.Settle()
		after := app.Find("role:dialog Apparence")
		if after.ID != before.ID {
			t.Fatalf("popup remounted on PopupLabelFunc update: %v -> %v", before.ID, after.ID)
		}
		if e.Idiom == core.IdiomDesktop && !app.Find("id:apply").Focused {
			t.Fatal("PopupLabelFunc update lost focus inside the popup")
		}
	})
}
