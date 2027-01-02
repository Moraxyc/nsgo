package core

import (
	"testing"

	"github.com/nsgo-dev/nsgo/internal/driver"
)

func TestShowAlertEmptyActionsSuppliesLocalizedDismissAndAnswersNegOne(t *testing.T) {
	prev := alertDismissLabelLookup.Load()
	t.Cleanup(func() {
		if prev == nil {
			SetAlertDismissLabelLookup(nil)
		} else {
			SetAlertDismissLabelLookup(*prev)
		}
	})
	SetAlertDismissLabelLookup(func(lang string) string {
		if lang == "zh-Hans" {
			return "好"
		}
		return "OK"
	})

	var cx *Scope
	h := newHost(t, Size{Width: 100, Height: 100}, func(c *Scope) Node { cx = c; return View{} })
	h.tree.SetEnvironment(Environment{Locale: "zh-Hans"})
	h.commit()

	// Empty actions receives a localized dismissal action, sets Cancelable, and
	// maps pressing that synthetic button (index 0) back to -1.
	gotPress := 99
	cx.ShowAlert(AlertConfig{Title: "Saved"}, func(i int) { gotPress = i })
	it := command(h.commit(), driver.ItemAlert)
	if it == nil || it.Alert() == nil {
		t.Fatal("ShowAlert emitted no ItemAlert")
	}
	a := it.Alert()
	if len(a.Actions) != 1 || a.Actions[0].Label != "好" || a.Actions[0].Role != AlertDefault || !a.Cancelable {
		t.Fatalf("empty-actions alert = %+v, want 1 localized dismissal action and Cancelable=true", a)
	}
	h.tree.Dispatch(driver.Event{Kind: driver.EventAlert, Count: a.ID, Index: 0})
	if gotPress != -1 {
		t.Fatalf("pressing synthetic dismissal button called done(%d), want -1", gotPress)
	}

	// Changing locale updates the dismissal button label; dismissing (-1) also calls done(-1).
	cx.SetLocale("en")
	h.commit()
	gotDismiss := 99
	cx.ShowAlert(AlertConfig{Title: "Saved"}, func(i int) { gotDismiss = i })
	it = command(h.commit(), driver.ItemAlert)
	if it == nil || it.Alert() == nil {
		t.Fatal("second ShowAlert emitted no ItemAlert")
	}
	a = it.Alert()
	if len(a.Actions) != 1 || a.Actions[0].Label != "OK" || !a.Cancelable {
		t.Fatalf("en empty-actions alert = %+v, want OK and Cancelable=true", a)
	}
	h.tree.Dispatch(driver.Event{Kind: driver.EventAlert, Count: a.ID, Index: -1})
	if gotDismiss != -1 {
		t.Fatalf("dismissing empty-actions alert called done(%d), want -1", gotDismiss)
	}

	// Explicit actions are kept unchanged and report their chosen index.
	gotExplicit := 99
	cx.ShowAlert(AlertConfig{
		Title:   "Delete?",
		Actions: []AlertAction{{Label: "Cancel", Role: AlertCancel}, {Label: "Delete", Role: AlertDestructive}},
	}, func(i int) { gotExplicit = i })
	it = command(h.commit(), driver.ItemAlert)
	if it == nil || it.Alert() == nil {
		t.Fatal("explicit ShowAlert emitted no ItemAlert")
	}
	a = it.Alert()
	if len(a.Actions) != 2 || a.Actions[0].Label != "Cancel" || a.Actions[1].Label != "Delete" || a.Cancelable {
		t.Fatalf("explicit alert mutated: %+v", a)
	}
	h.tree.Dispatch(driver.Event{Kind: driver.EventAlert, Count: a.ID, Index: 1})
	if gotExplicit != 1 {
		t.Fatalf("explicit action 1 called done(%d), want 1", gotExplicit)
	}
}

func TestShowAlertEmptyActionsWithoutLookupUsesBuiltInLabels(t *testing.T) {
	prev := alertDismissLabelLookup.Load()
	t.Cleanup(func() {
		if prev != nil {
			SetAlertDismissLabelLookup(*prev)
		}
	})
	SetAlertDismissLabelLookup(nil)

	var cx *Scope
	h := newHost(t, Size{Width: 100, Height: 100}, func(c *Scope) Node { cx = c; return View{} })
	for _, tc := range []struct{ locale, want string }{{"zh-CN", "好"}, {"zh-TW", "好"}, {"zh-HK", "好"}, {"zh-Hant", "好"}, {"ja", "OK"}, {"en", "OK"}} {
		h.tree.SetEnvironment(Environment{Locale: tc.locale})
		h.commit()
		cx.ShowAlert(AlertConfig{Title: "Saved"}, func(int) {})
		it := command(h.commit(), driver.ItemAlert)
		if it == nil || it.Alert() == nil {
			t.Fatalf("%s: ShowAlert emitted no ItemAlert", tc.locale)
		}
		if a := it.Alert(); len(a.Actions) != 1 || a.Actions[0].Label != tc.want {
			t.Fatalf("%s: empty-actions alert = %+v, want %q", tc.locale, a, tc.want)
		}
	}
}

func TestShowAlertSendsItsFieldAndWritesBackTheText(t *testing.T) {
	var cx *Scope
	h := newHost(t, Size{Width: 100, Height: 100}, func(c *Scope) Node { cx = c; return View{} })
	h.commit()

	in := &AlertInput{Value: "Trip", Placeholder: "Name", SelectAll: true, Required: true, Secure: true}
	var got string
	cx.ShowAlert(AlertConfig{Title: "Rename", Input: in, Actions: []AlertAction{{Label: "Cancel", Role: AlertCancel}, {Label: "Save"}}},
		func(int) { got = in.Value })
	it := command(h.commit(), driver.ItemAlert)
	if it == nil || it.Alert() == nil || it.Alert().Input == nil {
		t.Fatal("ShowAlert sent no field")
	}
	sent := it.Alert().Input
	if sent == in || *sent != (AlertInput{Value: "Trip", Placeholder: "Name", SelectAll: true, Required: true, Secure: true}) {
		t.Fatalf("the platform got %+v (shared %v), want a copy of the app's field", *sent, sent == in)
	}
	h.tree.Dispatch(driver.Event{Kind: driver.EventAlert, Count: it.Alert().ID, Index: 1, Text: "Holiday", Finished: true})
	if got != "Holiday" || sent.Value != "Trip" {
		t.Fatalf("done read %q and the platform's copy holds %q, want Holiday and Trip", got, sent.Value)
	}
}

func TestShowAlertKeepsTheStartingTextWhereNoFieldShowed(t *testing.T) {
	var cx *Scope
	h := newHost(t, Size{Width: 100, Height: 100}, func(c *Scope) Node { cx = c; return View{} })
	h.commit()

	in := &AlertInput{Value: "Trip", Required: true}
	got := "unset"
	cx.ShowAlert(AlertConfig{Title: "Rename", Input: in, Actions: []AlertAction{{Label: "Cancel", Role: AlertCancel}, {Label: "Save"}}},
		func(int) { got = in.Value })
	it := command(h.commit(), driver.ItemAlert)
	if it == nil || it.Alert() == nil {
		t.Fatal("ShowAlert emitted no ItemAlert")
	}
	// A platform without the field answers without its text, as HarmonyOS does.
	h.tree.Dispatch(driver.Event{Kind: driver.EventAlert, Count: it.Alert().ID, Index: 1})
	if got != "Trip" {
		t.Fatalf("done read %q, want the starting Trip", got)
	}
}

func TestShowAlertRefusesAFieldInAnActionSheet(t *testing.T) {
	var cx *Scope
	h := newHost(t, Size{Width: 100, Height: 100}, func(c *Scope) Node { cx = c; return View{} })
	h.commit()
	defer func() {
		if recover() == nil {
			t.Fatal("an action sheet with a field did not panic")
		}
	}()
	cx.ShowAlert(AlertConfig{Sheet: true, Input: &AlertInput{}, Actions: []AlertAction{{Label: "Share"}}}, nil)
}

func TestShowAlertCarriesTheAppsFontScale(t *testing.T) {
	var cx *Scope
	h := newHost(t, Size{Width: 100, Height: 100}, func(c *Scope) Node { cx = c; return View{} })
	h.tree.SetEnvironment(Environment{FontScale: 1.25})
	h.commit()

	cx.ShowAlert(AlertConfig{Title: "Saved"}, func(int) {})
	if it := command(h.commit(), driver.ItemAlert); it == nil || it.Alert().FontScale != 1.25 {
		t.Fatalf("an alert under the system's 1.25 got %+v", it)
	}
	// The app's scale, set in the same commit after the alert, wins.
	cx.ShowAlert(AlertConfig{Title: "Saved"}, func(int) {})
	cx.SetFontScale(2)
	if it := command(h.commit(), driver.ItemAlert); it == nil || it.Alert().FontScale != 2 {
		t.Fatalf("an alert shown in the commit that set the scale to 2 got %+v", it)
	}
	cx.SetFontScale(0)
	cx.ShowAlert(AlertConfig{Title: "Saved", Sheet: true, Actions: []AlertAction{{Label: "One"}}}, func(int) {})
	if it := command(h.commit(), driver.ItemAlert); it == nil || it.Alert().FontScale != 1.25 {
		t.Fatalf("an action sheet after the app's scale was cleared got %+v", it)
	}
}
