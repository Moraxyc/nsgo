package press_test

import (
	"strconv"
	"testing"
	"time"

	"github.com/nsgo-dev/nsgo/base"
	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/nsgotest"
)

// The field and the button of a sheet the page opens over a dialog take the focus, and Tab stays on them.
func TestFocusInAPageSheetOverADialog(t *testing.T) {
	focusOverADialog(t, false, func(open func() bool, content []core.Node) core.Node {
		return base.Sheet{Open: open, Children: content}
	})
}

// Those of a Topmost overlay over a dialog do too, and Tab goes on to the dialog.
func TestFocusInATopmostOverlayOverADialog(t *testing.T) {
	focusOverADialog(t, true, func(open func() bool, content []core.Node) core.Node {
		return core.Show{When: open, Then: func(*core.Scope) core.Node {
			return core.Overlay{Topmost: true, Style: core.Style{Top: core.Pt(200)}, Children: content}
		}}
	})
}

// focusOverADialog holds a field and a button in what overlay shows over a dialog to take the focus by a press, Tab and Ref.Focus and to keep it as the app goes on rendering, while the dialog covers the page's field. tabLeaves is whether Tab goes from what overlay shows to the dialog.
func focusOverADialog(t *testing.T, tabLeaves bool, overlay func(open func() bool, content []core.Node) core.Node) {
	target := nsgotest.Target()
	if target == "ios_simulator" || target == "ios" {
		t.Skip("covers the focus the other backends confine to a modal themselves")
	}
	size := core.Style{Width: core.Pt(100), Height: core.Pt(30)}
	var ticks *core.Signal[int]
	var dialog, over *core.Signal[bool]
	var page, field, button core.Ref
	pressed := 0
	app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
		ticks, dialog, over = core.NewSignal(cx, 0), core.NewSignal(cx, false), core.NewSignal(cx, false)
		return core.View{Style: core.Style{FlexGrow: 1}, Children: []core.Node{
			core.Input{TestID: "page", Ref: &page, Style: size},
			core.Text{ContentFunc: func() string { return "Ticks " + strconv.Itoa(ticks.Get()) }},
			base.Dialog{Open: dialog.Get, Children: []core.Node{
				core.View{TestID: "in-dialog", Role: core.RoleButton, Style: size, OnPress: func(core.PressEvent) {}},
			}},
			overlay(over.Get, []core.Node{
				core.Input{TestID: "field", Ref: &field, Style: size},
				core.View{TestID: "button", Ref: &button, Role: core.RoleButton, Style: size, OnPress: func(core.PressEvent) { pressed++ }},
			}),
		}}
	}, nsgotest.Size(400, 300), nsgotest.Environment(core.Environment{Idiom: core.IdiomDesktop, OS: core.OSLinux}))
	for _, open := range []*core.Signal[bool]{dialog, over} {
		app.Post(func() { open.Set(true) })
		app.Advance(time.Second)
	}
	// keeps holds id to have the focus over several batches.
	keeps := func(id, by string) {
		t.Helper()
		for i := range 3 {
			if !app.Find("id:" + id).Focused {
				t.Fatalf("%s: the %s lacks the focus after %d batches\n%s", by, id, i, app.Dump())
			}
			app.Post(func() { ticks.Update(func(n int) int { return n + 1 }) })
			app.Settle()
		}
	}
	app.Press("id:field")
	keeps("field", "a press")
	app.Type("id:field", "ab")
	keeps("field", "typing")
	app.Type("id:field", "c")
	if text := app.Find("id:field").Text; text != "abc" {
		t.Errorf("the field took %q, want abc", text)
	}
	if target == "android" {
		return // The keys tests cover its controls, which only a hardware keyboard focuses.
	}
	app.Post(button.Focus)
	app.Settle()
	keeps("button", "Ref.Focus")
	app.Key("enter")
	if pressed != 1 {
		t.Errorf("Return pressed the button %d times, want 1", pressed)
	}
	app.Post(field.Focus)
	app.Settle()
	keeps("field", "Ref.Focus")
	app.Post(page.Focus)
	app.Settle()
	if app.Find("id:page").Focused {
		t.Error("Ref.Focus reached the page's field under the dialog")
	}
	// Tab goes around the stops above the dialog, and the dialog's with tabLeaves; a browser's goes through its own controls too.
	reached := map[string]bool{}
	for range 8 {
		app.Key("tab")
		for _, id := range []string{"page", "in-dialog", "field", "button"} {
			reached[id] = reached[id] || app.Find("id:"+id).Focused
		}
	}
	if reached["page"] || reached["in-dialog"] != tabLeaves || !reached["field"] || !reached["button"] {
		t.Errorf("Tab reached %v, want the field and the button, the dialog %v and never the page", reached, tabLeaves)
	}
}

// A FocusScope in a sheet over a dialog keeps Tab, as one does without a dialog.
func TestFocusScopeInAPageSheetOverADialog(t *testing.T) {
	switch nsgotest.Target() {
	case "android", "ios_simulator", "ios":
		t.Skip("a desktop's Tab")
	}
	var over *core.Signal[bool]
	button := func(id string) core.Node {
		return core.View{TestID: id, Role: core.RoleButton, Style: core.Style{Width: core.Pt(100), Height: core.Pt(30)}, OnPress: func(core.PressEvent) {}}
	}
	app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
		over = core.NewSignal(cx, false)
		return core.View{Style: core.Style{FlexGrow: 1}, Children: []core.Node{
			base.Dialog{DefaultOpen: true, Children: []core.Node{button("in-dialog")}},
			base.Sheet{Open: over.Get, Children: []core.Node{button("out"), core.View{FocusScope: true, Children: []core.Node{button("a"), button("b")}}}},
		}}
	}, nsgotest.Size(400, 300), nsgotest.Environment(core.Environment{Idiom: core.IdiomDesktop, OS: core.OSLinux}))
	app.Post(func() { over.Set(true) })
	app.Advance(time.Second)
	app.Focus("id:a")
	for i, want := range []string{"b", "a", "b"} {
		app.Key("tab")
		if !app.Find("id:" + want).Focused {
			t.Fatalf("Tab %d did not reach %s\n%s", i+1, want, app.Dump())
		}
	}
}

// A modal that comes under a Topmost overlay leaves the overlay's field the focus.
func TestAModalLeavesTheFocusAboveIt(t *testing.T) {
	switch nsgotest.Target() {
	case "ios_simulator", "ios":
		t.Skip("covers the focus the other backends confine to a modal themselves")
	}
	var open *core.Signal[bool]
	app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
		open = core.NewSignal(cx, false)
		return core.View{Style: core.Style{FlexGrow: 1}, Children: []core.Node{
			core.Overlay{Topmost: true, Children: []core.Node{
				core.Input{TestID: "field", Style: core.Style{Width: core.Pt(100), Height: core.Pt(30)}},
			}},
			core.Show{When: open.Get, Then: func(*core.Scope) core.Node {
				return core.Modal{NoAutoFocus: true, Children: []core.Node{core.Text{Content: "Modal"}}}
			}},
		}}
	}, nsgotest.Size(400, 300), nsgotest.Environment(core.Environment{Idiom: core.IdiomDesktop, OS: core.OSLinux}))
	app.Type("id:field", "a")
	app.Post(func() { open.Set(true) })
	app.Advance(time.Second)
	if !app.Exists("Modal") || !app.Find("id:field").Focused {
		t.Fatalf("the modal took the focus from the overlay above it\n%s", app.Dump())
	}
	app.Type("id:field", "b")
	if text := app.Find("id:field").Text; text != "ab" {
		t.Errorf("the field took %q, want ab", text)
	}
}
