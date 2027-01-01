package base_test

import (
	"testing"
	"time"

	"github.com/nsgo-dev/nsgo/base"
	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/nsgotest"
)

// accordionItem is an item whose trigger and panel carry its value.
func accordionItem(value string, disabled func() bool, panel base.AccordionPanel) core.Node {
	panel.Children = []core.Node{core.View{TestID: value + "-inside", Style: core.Style{Height: core.Pt(30)}}}
	panel.TestID = value + "-panel"
	return base.AccordionItem{Value: value, Disabled: disabled, Children: []core.Node{
		base.AccordionHeader{Children: []core.Node{base.AccordionTrigger{TestID: value, Label: value, Style: core.Style{Height: core.Pt(20)}}}},
		panel,
	}}
}

func TestAccordionArrowsMoveBetweenItsTriggers(t *testing.T) {
	app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
		off := func() bool { return true }
		return core.View{Children: []core.Node{
			base.Accordion{Value: func() []string { return nil }, Children: []core.Node{
				accordionItem("a", nil, base.AccordionPanel{}), accordionItem("off", off, base.AccordionPanel{}),
				accordionItem("b", nil, base.AccordionPanel{}), accordionItem("c", nil, base.AccordionPanel{}),
			}},
		}}
	}, nsgotest.Environment(core.Environment{OS: core.OSMacOS, Idiom: core.IdiomDesktop}))
	ids := []string{"a", "off", "b", "c"}
	app.Key("Tab")
	if got := focused(app, ids...); got != "a" {
		t.Fatalf("Tab entered at %q, want a", got)
	}
	app.Key("down")
	if got := focused(app, ids...); got != "b" {
		t.Fatalf("Down reached %q, want b past the disabled trigger", got)
	}
	app.Key("right")
	if got := focused(app, ids...); got != "b" {
		t.Fatalf("Right moved to %q", got)
	}
	app.Key("end")
	if got := focused(app, ids...); got != "c" {
		t.Fatalf("End reached %q, want c", got)
	}
	app.Key("down")
	if got := focused(app, ids...); got != "a" {
		t.Fatalf("Down from the last reached %q, want a around the end", got)
	}
	app.Key("up")
	if got := focused(app, ids...); got != "c" {
		t.Fatalf("Up from the first reached %q, want c around the start", got)
	}
	app.Key("home")
	if got := focused(app, ids...); got != "a" {
		t.Fatalf("Home reached %q, want a", got)
	}
	// Each trigger stays a Tab stop of its own.
	app.Key("Tab")
	if got := focused(app, ids...); got != "b" {
		t.Fatalf("Tab went to %q, want the next trigger", got)
	}
}

func TestAccordionRevealKeepsContentUntilClosed(t *testing.T) {
	var open *core.Signal[bool]
	app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
		open = core.NewSignal(cx, false)
		value := func() []string {
			if open.Get() {
				return []string{"a"}
			}
			return nil
		}
		return core.View{Children: []core.Node{
			base.Accordion{Value: value, Children: []core.Node{
				base.AccordionItem{Value: "a", Children: []core.Node{
					base.AccordionHeader{Children: []core.Node{base.AccordionTrigger{Children: []core.Node{core.Text{Content: "A"}}}}},
					base.AccordionPanel{Reveal: func() bool { return true }, TestID: "panel", Children: []core.Node{
						core.View{TestID: "inside", Style: core.Style{Height: core.Pt(3000)}},
					}},
				}},
			}},
		}}
	})
	open.Set(true)
	app.Settle()
	app.Advance(time.Second)
	open.Set(false)
	app.Settle()
	app.Advance(300 * time.Millisecond)
	if len(app.QueryMounted("id:inside")) != 1 {
		t.Fatal("panel content left before the region closed")
	}
	app.Advance(200 * time.Millisecond)
	if len(app.QueryMounted("id:inside")) != 0 {
		t.Fatal("panel content stayed after the region closed")
	}
}
