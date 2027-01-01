package tui

import (
	"strings"
	"testing"

	"github.com/nsgo-dev/nsgo/internal/driver"
)

// showField shows alert 9 with in as its field and Cancel, Copy and Save.
func showField(tr *tree, in driver.AlertInput) *grid {
	tr.apply(&driver.MountBatch{Root: 1, Items: []driver.MountItem{{Kind: driver.ItemAlert, Payload: &driver.AlertConfig{
		ID: 9, Title: "Rename", Message: "Name the trip", Input: &in,
		Actions: []driver.AlertAction{{Label: "Cancel", Role: driver.AlertCancel}, {Label: "Copy"}, {Label: "Save"}},
	}}}})
	return tr.render(60, 20)
}

// TestCellAlertFieldTypesAndAnswers types into an alert's field, which has the keyboard as the alert shows, and answers with its text.
func TestCellAlertFieldTypesAndAnswers(t *testing.T) {
	tr, events := fixture()
	tr.setFocus(tr.views[2])
	before := len(*events)
	none, ctrl := driver.Modifiers{}, driver.Modifiers{Control: true}

	g := showField(tr, driver.AlertInput{Value: "Trip"})
	x, y := find(t, g, "Trip")
	if g.cursorX != x+4 || g.cursorY != y || !g.at(x+10, y).underline {
		t.Fatalf("caret at %d,%d, want the end of the field's text at %d,%d:\n%s", g.cursorX, g.cursorY, x+4, y, screenText(g))
	}
	// An input method's text comes at once; Left, Backspace and Space edit too.
	tr.key("旅行", "旅行", none, false)
	tr.key("space", " ", none, false)
	tr.key("left", "", none, false)
	tr.key("backspace", "", none, false)
	if v := tr.alertField().value; v != "Trip旅 " {
		t.Fatalf("the field holds %q", v)
	}
	if g = tr.render(60, 20); g.cursorX != x+6 {
		t.Fatalf("caret at column %d, want %d after a wide character", g.cursorX, x+6)
	}
	// Copy, cut and paste.
	tr.key("a", "", ctrl, false)
	if g = tr.render(60, 20); !g.at(x, y).reverse {
		t.Fatal("the selection does not show")
	}
	tr.key("x", "", ctrl, false)
	if tr.clipboard.Text != "Trip旅 " || tr.alertField().value != "" {
		t.Fatalf("cut left %q in the field and %q on the clipboard", tr.alertField().value, tr.clipboard.Text)
	}
	tr.key("v", "", ctrl, false)
	tr.pasteText(tr.typingIn(), "a\nb")
	if tr.views[2].value != "" || len(*events) != before {
		t.Fatalf("the app heard the alert's typing: %q %+v", tr.views[2].value, (*events)[before:])
	}
	tr.key("enter", "", none, false)
	ev := (*events)[len(*events)-1]
	if ev.Kind != driver.EventAlert || ev.Count != 9 || ev.Index != 2 || ev.Text != "Trip旅 a b" || !ev.Finished {
		t.Fatalf("Enter answered %+v, want Save, the last default action, with the text", ev)
	}
}

// TestCellAlertFieldRequired keeps the actions but the cancel one from being chosen while a required field is empty.
func TestCellAlertFieldRequired(t *testing.T) {
	tr, events := fixture()
	none := driver.Modifiers{}
	g := showField(tr, driver.AlertInput{Value: "Trip", Placeholder: "Trip's name", SelectAll: true, Required: true})
	x, y := find(t, g, "Trip")
	if !g.at(x, y).reverse {
		t.Fatal("SelectAll selected nothing")
	}
	n := len(*events)
	tr.key("backspace", "", none, false)
	g = tr.render(60, 20)
	px, py := find(t, g, "Trip's name")
	if !g.at(px, py).dim || px != x || py != y {
		t.Fatalf("the placeholder does not show dimmed in the field:\n%s", screenText(g))
	}
	sx, sy := find(t, g, "< Save >")
	cx, _ := find(t, g, "< Cancel >")
	if !g.at(sx, sy).dim || g.at(cx, sy).dim {
		t.Fatal("Save is not dimmed, or Cancel is")
	}
	tr.key("enter", "", none, false)
	tr.mouseDown(cellPoint(sx+1, sy), none)
	tr.mouseUp(cellPoint(sx+1, sy), none)
	if len(*events) != n {
		t.Fatalf("an empty required field was answered: %+v", (*events)[n:])
	}
	// Tab passes the disabled buttons by: Cancel, then the field again.
	tr.key("tab", "", none, false)
	if tr.typingIn() != nil {
		t.Fatal("Tab stayed in the field")
	}
	tr.key("tab", "", none, false)
	if tr.typingIn() == nil {
		t.Fatal("Tab did not come back to the field past the disabled buttons")
	}
	// A press in the field puts the caret there.
	tr.key("Holiday", "Holiday", none, false)
	tr.render(60, 20)
	tr.mouseDown(cellPoint(x+2, y), none)
	tr.mouseUp(cellPoint(x+2, y), none)
	if g = tr.render(60, 20); g.cursorX != x+2 && g.cursorX != x+3 {
		t.Fatalf("a press put the caret at column %d, want by %d", g.cursorX, x+2)
	}
	tr.key("escape", "", none, false)
	if ev := (*events)[len(*events)-1]; ev.Index != 0 || ev.Text != "Holiday" || !ev.Finished {
		t.Fatalf("Escape answered %+v, want Cancel with the text", ev)
	}
}

// TestCellAlertFieldKeepsItsRow keeps the field and the buttons apart in a terminal too short for the message, and a long text scrolled to its caret.
func TestCellAlertFieldKeepsItsRow(t *testing.T) {
	tr, _ := fixture()
	showField(tr, driver.AlertInput{Value: strings.Repeat("x", 80) + "end"})
	g := tr.render(40, 6)
	_, y := find(t, g, "xend")
	_, by := find(t, g, "< Save >")
	if y >= by || g.cursorY != y {
		t.Fatalf("the field is on row %d with the caret on %d, want both above the buttons' %d:\n%s", y, g.cursorY, by, screenText(g))
	}
}

// TestCellAlertFieldSecure shows bullets for a secure field's text, which no key copies or cuts, and answers with the text.
func TestCellAlertFieldSecure(t *testing.T) {
	tr, events := fixture()
	none, ctrl := driver.Modifiers{}, driver.Modifiers{Control: true}
	tr.clipboard.Text = "keep"
	g := showField(tr, driver.AlertInput{Value: "hunter", Secure: true})
	find(t, g, "••••••")
	tr.key("2", "2", none, false)
	g = tr.render(60, 20)
	find(t, g, "•••••••")
	if s := screenText(g); strings.Contains(s, "hunter") || strings.Contains(s, "2") {
		t.Fatalf("the secure text shows:\n%s", s)
	}
	tr.key("a", "", ctrl, false)
	tr.key("c", "", ctrl, false)
	tr.key("x", "", ctrl, false)
	if tr.clipboard.Text != "keep" || tr.alertField().value != "hunter2" {
		t.Fatalf("copy and cut left %q on the clipboard and %q in the field", tr.clipboard.Text, tr.alertField().value)
	}
	tr.key("enter", "", none, false)
	if ev := (*events)[len(*events)-1]; ev.Kind != driver.EventAlert || ev.Text != "hunter2" || !ev.Finished {
		t.Fatalf("Enter answered %+v, want the text", ev)
	}
}
