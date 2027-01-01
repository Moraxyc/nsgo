package nsgotest

import (
	"bytes"
	"encoding/json"
	"strings"
	"testing"

	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/internal/automation"
)

// askSecret shows an alert with a secure field that starts with a secret.
func askSecret(cx *core.Scope) core.Node {
	return core.View{TestID: "ask", Style: core.Style{Height: core.Pt(40)}, OnPress: func(core.PressEvent) {
		cx.ShowAlert(core.AlertConfig{Title: "Unlock", Input: &core.AlertInput{Value: "hunter2", Secure: true},
			Actions: []core.AlertAction{{Label: "Unlock"}, {Label: "Forgot"}}}, func(int) { cx.SetTitle("done") })
	}}
}

// TestFailuresHideAnAlertsSecret fails steps with a secret in an alert's field, before and after typing another, and finds neither in what the failure, the dump and the trace print.
func TestFailuresHideAnAlertsSecret(t *testing.T) {
	clean := func(what, s string) {
		t.Helper()
		if strings.Contains(s, "hunter2") || strings.Contains(s, "swordfish") {
			t.Errorf("%s prints the secret:\n%s", what, s)
		}
	}
	var trace bytes.Buffer
	for name, step := range map[string]func(a *App){
		"a missing view":      func(a *App) { a.Press("id:missing") },
		"an unanswered alert": func(a *App) { a.pendingAlerts = false; a.Press("id:ask") },
		"a step after typing": func(a *App) { a.AnswerInput("swordfish", 1); a.Press("id:missing") },
	} {
		var dump string
		failure := fails(t, func(tb testing.TB) {
			a := Start(tb, askSecret, PendingAlerts(), Trace(&trace))
			a.Press("id:ask")
			dump = a.Dump()
			step(a)
		})
		if failure == "" {
			t.Errorf("%s did not fail", name)
		}
		clean(name, failure)
		clean("the dump", dump)
	}
	if !strings.Contains(trace.String(), "alert") {
		t.Fatalf("the trace misses the alert:\n%s", trace.String())
	}
	clean("the trace", trace.String())
}

// TestAutomationHidesAnAlertsSecret lists and snapshots an alert with a secret for an agent driving the app.
func TestAutomationHidesAnAlertsSecret(t *testing.T) {
	app := Start(t, askSecret, PendingAlerts())
	g := newAgent()
	t.Cleanup(g.close)
	g.serve(1, app, "Unlock")
	result(t, g, automation.Press, automation.PressParams{Selector: "id:ask"}, nil)
	var alerts automation.AlertResult
	result(t, g, automation.Alert, automation.AlertParams{}, &alerts)
	var snap automation.SnapshotResult
	result(t, g, automation.Snapshot, automation.SnapshotParams{}, &snap)
	out, _ := json.Marshal([]any{alerts, snap})
	if len(alerts.Alerts) != 1 || strings.Contains(string(out), "hunter2") {
		t.Fatalf("the agent reads %s", out)
	}
}
