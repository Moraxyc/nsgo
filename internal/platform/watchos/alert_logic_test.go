package watchos

import (
	"testing"

	"github.com/nsgo-dev/nsgo/internal/driver"
)

func TestWatchAlertsNoActionsAndMultipleAlerts(t *testing.T) {
	var (
		alerts watchAlerts
		w      writer
		events []driver.Event
	)
	dispatch := func(ev driver.Event) { events = append(events, ev) }

	// Alert 1 has no actions (nil slice); alert 2 arrives while alert 1 is still pending.
	alerts.show(&w, &driver.AlertConfig{ID: 1, Title: "Saved"})
	alerts.show(&w, &driver.AlertConfig{
		ID:      2,
		Title:   "Delete?",
		Actions: []driver.AlertAction{{Label: "Cancel", Role: driver.AlertCancel}, {Label: "Delete", Role: driver.AlertDestructive}},
	})

	if acts, ok := alerts.actions(1); !ok || len(acts) != 0 {
		t.Fatalf("alert 1 pending = (%v, %v), want empty slice, true", acts, ok)
	}
	if acts, ok := alerts.actions(2); !ok || len(acts) != 2 {
		t.Fatalf("alert 2 pending = (%v, %v), want 2 actions, true", acts, ok)
	}

	// Answering alert 1 with -1 (default OK / dismissal) runs once and ignores duplicate answers.
	if !alerts.answer(1, -1, "", false, dispatch) {
		t.Fatal("answering alert 1 with -1 returned false")
	}
	if alerts.answer(1, -1, "", false, dispatch) {
		t.Fatal("duplicate answer for alert 1 returned true")
	}

	// Alert 2 remains pending and is answered independently with its button index.
	if !alerts.answer(2, 1, "", false, dispatch) {
		t.Fatal("answering alert 2 with 1 returned false")
	}
	if alerts.answer(2, -1, "", false, dispatch) {
		t.Fatal("duplicate answer for alert 2 returned true")
	}

	// Unknown ID is ignored.
	if alerts.answer(999, -1, "", false, dispatch) {
		t.Fatal("unknown alert ID returned true")
	}

	if len(events) != 2 {
		t.Fatalf("got %d events %+v, want 2", len(events), events)
	}
	if events[0].Kind != driver.EventAlert || events[0].Count != 1 || events[0].Index != -1 || events[0].Finished {
		t.Fatalf("events[0] = %+v, want alert 1 index -1 finished=false", events[0])
	}
	if events[1].Kind != driver.EventAlert || events[1].Count != 2 || events[1].Index != 1 || events[1].Finished {
		t.Fatalf("events[1] = %+v, want alert 2 index 1 finished=false", events[1])
	}
}

func TestWatchAlertsInputAndValidation(t *testing.T) {
	var (
		alerts watchAlerts
		w      writer
		events []driver.Event
	)
	dispatch := func(ev driver.Event) { events = append(events, ev) }

	alerts.show(&w, &driver.AlertConfig{
		ID:      10,
		Title:   "Plain",
		Actions: []driver.AlertAction{{Label: "OK"}},
	})
	alerts.show(&w, &driver.AlertConfig{
		ID:    11,
		Title: "Rename",
		Input: &driver.AlertInput{Value: "Trip", Placeholder: "Name", Required: true},
		Actions: []driver.AlertAction{
			{Label: "Cancel", Role: driver.AlertCancel},
			{Label: "Save"},
		},
	})
	alerts.show(&w, &driver.AlertConfig{
		ID:    12,
		Title: "Unlock",
		Input: &driver.AlertInput{Placeholder: "Password", Required: true, Secure: true},
		Actions: []driver.AlertAction{
			{Label: "Cancel", Role: driver.AlertCancel},
			{Label: "Unlock"},
		},
	})

	// Typing into an alert without Input is rejected.
	typed := "hello"
	if _, _, err := alerts.validateAnswer(10, 0, &typed); err == nil {
		t.Fatal("validateAnswer accepted typed text on alert without Input")
	}
	// Answering plain alert with finished=true still drops text and Finished because cfg.Input is nil.
	if !alerts.answer(10, 0, "ignored", true, dispatch) {
		t.Fatal("answer(10) returned false")
	}

	// Required field disables non-cancel actions when empty, while allowing cancel.
	empty := ""
	if _, _, err := alerts.validateAnswer(11, 1, &empty); err == nil {
		t.Fatal("validateAnswer allowed non-cancel action with empty required field")
	}
	if text, shown, err := alerts.validateAnswer(11, 0, &empty); err != nil || !shown || text != "" {
		t.Fatalf("validateAnswer cancel with empty = (%q, %v, %v), want (\"\", true, nil)", text, shown, err)
	}
	// Answer without typed text keeps the starting Value.
	if text, shown, err := alerts.validateAnswer(11, 1, nil); err != nil || !shown || text != "Trip" {
		t.Fatalf("validateAnswer default value = (%q, %v, %v), want (\"Trip\", true, nil)", text, shown, err)
	}
	holiday := "Holiday"
	if text, shown, err := alerts.validateAnswer(11, 1, &holiday); err != nil || !shown || text != "Holiday" {
		t.Fatalf("validateAnswer typed = (%q, %v, %v), want (\"Holiday\", true, nil)", text, shown, err)
	}
	if !alerts.answer(11, 1, "Holiday", true, dispatch) {
		t.Fatal("answer(11) returned false")
	}

	// Required empty secure field rejects Answer(1) until typed, then accepts password.
	if _, _, err := alerts.validateAnswer(12, 1, nil); err == nil {
		t.Fatal("validateAnswer allowed Answer(1) on empty required secure field")
	}
	secret := "hunter2"
	if text, shown, err := alerts.validateAnswer(12, 1, &secret); err != nil || !shown || text != "hunter2" {
		t.Fatalf("validateAnswer secure = (%q, %v, %v), want (\"hunter2\", true, nil)", text, shown, err)
	}
	if !alerts.answer(12, 1, "hunter2", true, dispatch) {
		t.Fatal("answer(12) returned false")
	}

	if len(events) != 3 {
		t.Fatalf("events = %+v, want 3", events)
	}
	if events[0].Count != 10 || events[0].Text != "" || events[0].Finished {
		t.Fatalf("events[0] = %+v, want plain alert with no text/finished", events[0])
	}
	if events[1].Count != 11 || events[1].Index != 1 || events[1].Text != "Holiday" || !events[1].Finished {
		t.Fatalf("events[1] = %+v, want alert 11 Holiday finished=true", events[1])
	}
	if events[2].Count != 12 || events[2].Index != 1 || events[2].Text != "hunter2" || !events[2].Finished {
		t.Fatalf("events[2] = %+v, want alert 12 hunter2 finished=true", events[2])
	}
}
