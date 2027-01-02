package richeditor_test

import (
	"strings"
	"testing"

	"github.com/nsgo-dev/nsgo/base/richeditor"
	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/nsgotest"
)

// The scroll view of the page around an editor puts the keyboard away on taps by default, but the editor's own scroll view, which the finger is on, keeps it: a long press leaves the editor its selection, handles and edit menu as the finger lifts, and a tap never blurs it.
func TestTouchInAPageKeepsTheEditorsFocus(t *testing.T) {
	switch target := nsgotest.Target(); {
	case target == "", target == "android", strings.HasPrefix(target, "ios"):
	default:
		t.Skip("a phone's touch selection and software keyboard")
	}
	s, err := richeditor.NewSession(richeditor.SessionConfig{Extensions: richeditor.StarterKit(richeditor.StarterOptions{}), Markdown: "Selection\n\nBelow\n"})
	if err != nil {
		t.Fatal(err)
	}
	blurs := 0
	app := nsgotest.Start(t, func(*core.Scope) core.Node {
		return core.Scroll{Style: core.Style{FlexGrow: 1}, Children: []core.Node{
			core.View{Style: core.Style{Height: core.Pt(120)}},
			richeditor.View{Editor: s, Label: "Document", OnBlur: func() { blurs++ }, Style: core.Style{Height: core.Pt(200)}},
			core.View{Style: core.Style{Height: core.Pt(1200)}},
		}}
	}, nsgotest.Environment(core.Environment{OS: core.OSIOS, Idiom: core.IdiomPhone}))
	app.LongPressAt("text:Selection", core.Point{X: 20, Y: 8})
	if !app.Find("role:textbox").Focused {
		t.Fatal("the editor lost the focus as the long press lifted")
	}
	app.Find("id:rich-editor-selection-handle-start")
	app.Find("id:rich-editor-selection-handle-end")
	if app.EditMenu == nil {
		t.Fatal("no edit menu")
	}
	app.PressAt("text:Below", core.Point{X: 5, Y: 8})
	if !app.Find("role:textbox").Focused || blurs != 0 {
		t.Fatalf("after a tap: focused %v, %d blurs", app.Find("role:textbox").Focused, blurs)
	}
}
