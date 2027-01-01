package ui_test

import (
	"testing"

	"github.com/nsgo-dev/nsgo/base"
	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/nsgotest"
	"github.com/nsgo-dev/nsgo/ui"
)

// TestFormFieldGivesTheInputRoom has a title too long for the row, as large text makes it: the input stands on a line below it, and the title breaks within the row.
func TestFormFieldGivesTheInputRoom(t *testing.T) {
	const title = "Folder of the app"
	for _, c := range []struct {
		scale float32
		below bool
	}{{1, false}, {3, true}} {
		app := nsgotest.Start(t, func(*core.Scope) core.Node {
			return core.View{Style: core.Style{Width: core.Pt(360)}, Children: []core.Node{ui.FormSection{Children: []core.Node{
				ui.FormField{Title: title[:len("Folder")], TestID: "short", Input: base.Input{TestID: "short-input"}},
				ui.FormField{Title: title, TestID: "field", Input: base.Input{TestID: "input"}},
			}}}}
		}, nsgotest.Environment(core.Environment{FontScale: c.scale}))
		row := app.Find("id:field").Frame.Size
		text, input := app.Find("text:"+title).Frame, app.Find("id:input").Frame
		if below := input.Origin.Y >= text.Origin.Y+text.Size.Height; below != c.below {
			t.Errorf("at %v the input at %v is below the title at %v: %v", c.scale, input, text, below)
		}
		if input.Size.Width < row.Width*0.4 || text.Origin.X+text.Size.Width > row.Width || input.Origin.X+input.Size.Width > row.Width {
			t.Errorf("at %v the title takes %v and the input %v of %v", c.scale, text, input, row)
		}
		if got := app.Find("id:short-input").Frame; got.Origin.Y > 20 || got.Size.Width < row.Width/2 {
			t.Errorf("at %v the input beside a short title is at %v", c.scale, got)
		}
	}
}
