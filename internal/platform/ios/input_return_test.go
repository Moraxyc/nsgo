//go:build ios && nsgotest

package ios

import (
	"testing"

	"github.com/ebitengine/purego/objc"

	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/nsgotest"
)

// Exercise the software keyboard, rather than delivering EventKey directly: neither UIKit delegate may submit, blur or edit a Return a binding takes.
func TestSoftwareReturnReachesTheKeymapBeforeEditing(t *testing.T) {
	if OnTVForTest() {
		t.Skip("the iPhone and iPad software keyboard")
	}
	checkReturnBinding(t, false, core.SubmitBehaviorDefault)
}

func TestSoftwareReturnNewlineBinding(t *testing.T) {
	checkReturnBinding(t, true, core.SubmitBehaviorDefault)
}

func TestSoftwareReturnSubmitBinding(t *testing.T) {
	checkReturnBinding(t, true, core.SubmitBehaviorBlurAndSubmit)
}

func checkReturnBinding(t *testing.T, multiline bool, submit core.SubmitBehavior) {
	t.Helper()
	if OnTVForTest() {
		t.Skip("the iPhone and iPad software keyboard")
	}

	var bound, submitted, blurred, keys int
	app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
		cx.OnKeyWith("enter", core.KeyOptions{When: core.KeyAlways, Repeat: true}, func() { bound++ })
		// A newer automatic binding must leave Return to the older always binding.
		cx.OnKey("enter", func() { t.Error("automatic binding took an editing key") })
		// The keyboard's own capitalization of the typed text follows the simulator's Auto-Capitalization setting, which these checks are not about.
		return core.Input{
			TestID: "return", Multiline: multiline, SubmitBehavior: submit, AutoCapitalize: core.AutoCapitalizeNone,
			Style:    core.Style{Width: core.Pt(240), Height: core.Pt(100)},
			OnSubmit: func(string) { submitted++ }, OnBlur: func() { blurred++ },
			// Only Return's: those of the typed text can come late.
			OnKeyPress: func(key string) {
				if key == "Enter" {
					keys++
				}
			},
		}
	})
	app.Type("id:return", "draft")
	for want := 1; want <= 2; want++ {
		app.Key("enter")
		if bound != want || submitted != 0 || blurred != 0 || keys != 0 {
			t.Fatalf("Return: binding=%d submit=%d blur=%d field keys=%d; want %d,0,0,0", bound, submitted, blurred, keys, want)
		}
		var text string
		var focused bool
		onMainSync(func() {
			for _, v := range runner.views {
				if v != nil && v.input != nil && v.viewProps().TestID == "return" {
					text = v.input.text()
					focused = objc.Send[bool](v.input.field, sel("isFirstResponder"))
				}
			}
		})
		if text != "draft" || !focused {
			t.Fatalf("Return changed native editor: text=%q focused=%v", text, focused)
		}
	}
}
