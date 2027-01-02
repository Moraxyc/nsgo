package richeditor_test

import (
	"testing"
	"time"

	"github.com/nsgo-dev/nsgo/base"
	"github.com/nsgo-dev/nsgo/base/richeditor"
	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/nsgotest"
)

// A link mark shows where it goes while the pointer rests on its text, in
// an editable document too, whose presses stay the editor's.
func TestLinkMarkShowsWhereItGoes(t *testing.T) {
	var opened []string
	s := linkSession(t, "before [middle](https://middle.test/a/b) after\n", false, &opened)
	app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
		return richeditor.View{Editor: s, Style: core.Style{Width: core.Pt(500), Height: core.Pt(300)},
			Styles:   richeditor.Styles{Content: core.Style{Padding: core.All(20)}, Nodes: map[string]core.Style{"paragraph": {FontSize: 20}}},
			LinkHint: func(h base.LinkHint) core.Node { return core.Text{Content: h.Head + "|" + h.Rest, TestID: "hint"} }}
	}, desktop())
	app.Settle()
	start := 1 + unitLen("before ")
	app.HoverAt("id:rich-editor-content", glyphPoint(t, app, s, start+2, start+3, 0.5))
	app.Advance(600 * time.Millisecond)
	if got := app.Find("id:hint").Text; got != "https://middle.test|/a/b" {
		t.Fatalf("hint %q", got)
	}
	app.HoverAt("id:rich-editor-content", glyphPoint(t, app, s, 2, 3, 0.5)) // "before"
	app.Advance(600 * time.Millisecond)
	if app.Exists("id:hint") {
		t.Fatal("the hint shows off the link")
	}
	// A plain click still places the caret rather than opening the link.
	pressLink(t, app, glyphPoint(t, app, s, start+2, start+3, 0.5), core.Modifiers{})
	expectOpened(t, "a plain click in an editable document", opened)
}
