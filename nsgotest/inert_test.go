package nsgotest

import (
	"strings"
	"testing"

	"github.com/nsgo-dev/nsgo/core"
)

// inertField is a field that lets touches through, as a terminal's does, beside a text and a view of the same name.
func inertField(field core.Input) core.Node {
	field.Label = "Terminal"
	return core.View{Children: []core.Node{
		core.Text{Content: "Terminal"},
		core.View{Label: "Terminal", Style: core.Style{Width: core.Pt(40), Height: core.Pt(40)}},
		core.View{PointerEvents: core.PointerEventsNone, Children: []core.Node{field}},
	}}
}

// Steps that act on a field reach an inert one past views of the same name that hold none.
func TestFieldStepsReachAnInertField(t *testing.T) {
	for _, tt := range []struct {
		name string
		step func(app *App)
		want string
	}{
		{"Type", func(app *App) { app.Type("label:Terminal", "ls") }, "ls"},
		{"Clear", func(app *App) { app.Type("role:textbox", "ls"); app.Clear("label:Terminal") }, ""},
		{"KeyPress", func(app *App) { app.KeyPress("label:Terminal", "a") }, "a"},
		{"Paste", func(app *App) { app.Paste("label:Terminal", core.PasteEvent{Text: "pwd"}) }, "pwd"},
		{"Submit", func(app *App) { app.Submit("label:Terminal") }, "sent"},
		{"Focus", func(app *App) { app.Focus("label:Terminal"); app.Key("x") }, "x"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			var text *core.Signal[string]
			app := Start(t, func(cx *core.Scope) core.Node {
				text = core.NewSignal(cx, "")
				return inertField(core.Input{Value: text.Get, OnChange: text.Set, OnSubmit: func(string) { text.Set("sent") }})
			}, Environment(core.Environment{OS: core.OSLinux, Idiom: core.IdiomDesktop}))
			tt.step(app)
			if got := text.GetUntracked(); got != tt.want {
				t.Errorf("the field holds %q, want %q", got, tt.want)
			}
		})
	}
}

// What a step would act on decides whether a match is in reach: a button is through a label that lets touches through, and a disabled button is still the one the user sees.
func TestReachableTargetsOfAStep(t *testing.T) {
	button := func(label, page core.PointerEvents, disabled bool) core.Node {
		return core.View{PointerEvents: page, Children: []core.Node{
			core.View{Role: core.RoleButton, Disabled: func() bool { return disabled }, OnPress: func(core.PressEvent) {}, Children: []core.Node{core.Text{Content: "Save", PointerEvents: label}}},
		}}
	}
	auto, none := core.PointerEventsAuto, core.PointerEventsNone
	for _, tt := range []struct {
		name          string
		first, second core.Node
		want          string
	}{
		{"two buttons, one with an inert label", button(none, auto, false), button(auto, auto, false), "matches 2 pressable views"},
		{"a disabled button before an inert page", button(auto, auto, true), button(auto, none, false), "is disabled"},
		{"a button before an inert page", button(auto, auto, false), button(auto, none, false), ""},
		{"two buttons on inert pages", button(auto, none, false), button(auto, none, false), "matches 2 pressable views"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			msg := fails(t, func(tb testing.TB) {
				Start(tb, func(*core.Scope) core.Node {
					return core.View{Children: []core.Node{tt.first, tt.second}}
				}).Press("text:Save")
			})
			if (msg == "") != (tt.want == "") || !strings.Contains(msg, tt.want) {
				t.Errorf("the press failed with %q, want %q", msg, tt.want)
			}
		})
	}
}
