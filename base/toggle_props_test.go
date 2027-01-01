package base_test

import (
	"testing"

	"github.com/nsgo-dev/nsgo/base"
	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/nsgotest"
)

func TestToggleRefAndLabelledBy(t *testing.T) {
	ref, label := &core.Ref{}, &core.Ref{}
	app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
		return core.View{Children: []core.Node{
			base.Toggle{TestID: "toggle", Ref: ref, LabelledBy: []*core.Ref{label},
				Style: core.Style{Width: core.Pt(40), Height: core.Pt(28)}},
			core.Text{Ref: label, Content: "Bold"},
		}}
	}, nsgotest.Environment(core.Environment{OS: core.OSMacOS, Idiom: core.IdiomDesktop}))

	app.Post(func() { ref.Focus() })
	app.Settle()
	toggle := app.Find("id:toggle")
	if !toggle.Focused {
		t.Fatal("Toggle Ref.Focus did not focus the control view")
	}
	if toggle.Props.Label != "Bold" {
		t.Fatalf("Toggle accessible name = %q, want %q", toggle.Props.Label, "Bold")
	}
}
