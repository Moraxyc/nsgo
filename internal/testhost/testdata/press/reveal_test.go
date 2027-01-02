package press_test

import (
	"strings"
	"testing"

	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/nsgotest"
)

// notesForm is a form of 300 by 400 points whose notes, an input of several lines with more text than it shows, cover the middle, with a name field 800 points below. A gesture over the notes scrolls their text first.
func notesForm(t *testing.T, typed func(string)) *nsgotest.App {
	if target := nsgotest.Target(); target == "tvos_simulator" || target == "watchos_simulator" {
		t.Skipf("%s has no input of several lines that scrolls", target)
	}
	return nsgotest.Start(t, func(cx *core.Scope) core.Node {
		notes := core.NewSignal(cx, strings.Repeat("a note\n", 300))
		return core.Scroll{TestID: "form", Style: core.Style{Width: core.Pt(300), Height: core.Pt(400)}, Children: []core.Node{
			core.View{Style: core.Style{Height: core.Pt(140)}},
			core.Input{TestID: "notes", Multiline: true, Value: notes.Get, OnChange: notes.Set, Style: core.Style{Height: core.Pt(130)}},
			core.View{Style: core.Style{Height: core.Pt(800)}},
			core.Input{TestID: "name", OnChange: typed, Style: core.Style{Height: core.Pt(30)}},
		}}
	}, nsgotest.Size(300, 400))
}

// ScrollIntoView reaches a field below an input of several lines that covers the viewport's middle (#5177).
func TestScrollIntoViewPastMultilineInput(t *testing.T) {
	app := notesForm(t, nil)
	app.ScrollIntoView("id:name")
	form := app.Find("id:form")
	if f := app.Find("id:name").WindowFrame(); f.Origin.Y < 0 || f.Origin.Y+f.Size.Height > form.Frame.Size.Height+1 {
		t.Errorf("the field is at %+v with the form at %v, want it in view", f, form.Offset)
	}
}

// So does a step that needs the field on screen (#5177).
func TestTypePastMultilineInput(t *testing.T) {
	var typed string
	app := notesForm(t, func(text string) { typed = text })
	app.Type("id:name", "Ada")
	if typed != "Ada" {
		t.Errorf("the field heard %q, want Ada", typed)
	}
}
