package nsgotest_test

import (
	"bytes"
	"strings"
	"testing"

	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/nsgotest"
)

// TestAnswerInputOnTheDesktops types into an alert's field in the environments whose platforms show one, and keeps what it typed out of the trace, as it may be a secret.
func TestAnswerInputOnTheDesktops(t *testing.T) {
	for _, env := range []core.Environment{
		{OS: core.OSMacOS, Idiom: core.IdiomDesktop},
		{OS: core.OSWindows, Idiom: core.IdiomDesktop},
		{OS: core.OSLinux, Idiom: core.IdiomDesktop},
		{OS: core.OSIOS, Idiom: core.IdiomWatch},
	} {
		var trace bytes.Buffer
		got := ""
		a := nsgotest.Start(t, func(cx *core.Scope) core.Node {
			return core.View{TestID: "ask", Style: core.Style{Height: core.Pt(40)}, OnPress: func(core.PressEvent) {
				in := &core.AlertInput{Required: true}
				cx.ShowAlert(core.AlertConfig{Title: "Key", Input: in, Actions: []core.AlertAction{{Label: "Cancel", Role: core.AlertCancel}, {Label: "Unlock"}}},
					func(int) { got = in.Value; cx.SetTitle("done") })
			}}
		}, nsgotest.PendingAlerts(), nsgotest.Trace(&trace), nsgotest.Environment(env))
		a.Press("id:ask")
		a.AnswerInput("hunter2", 1)
		if got != "hunter2" {
			t.Errorf("%+v: done read %q, want the typed text", env, got)
		}
		if s := trace.String(); !strings.Contains(s, "answerInput(1)") || strings.Contains(s, "hunter2") {
			t.Errorf("%+v: the trace names the step with its text, or not at all:\n%s", env, s)
		}
	}
}
