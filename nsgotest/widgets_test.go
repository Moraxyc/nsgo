package nsgotest_test

import (
	"errors"
	"reflect"
	"testing"
	"time"

	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/icons/lucide"
	"github.com/nsgo-dev/nsgo/nsgotest"
	"github.com/nsgo-dev/nsgo/widget"
)

func TestWidgetTimelines(t *testing.T) {
	wall := time.Date(2026, time.November, 21, 10, 0, 0, 0, time.UTC)
	text := &widget.Text{Content: "Continue reading"}
	image := widget.Image{Data: []byte{1, 2, 3}, DarkData: []byte{4, 5, 6}, AccentedRendering: widget.FullColor}
	symbol := widget.Symbol{Name: "book.fill", SVG: lucide.Book()}
	families := map[widget.Family]widget.View{widget.Small: text}
	familyBG := widget.Image{Data: []byte{7, 8, 9}, DarkData: []byte{10, 11, 12}, Cover: true}
	familyBGs := map[widget.Family]widget.View{widget.Medium: familyBG}
	app := nsgotest.Start(t, func(*core.Scope) core.Node {
		if !widget.Available() {
			t.Error("widget.Available is false")
		}
		err := widget.Update("continue", widget.Entry{
			View:              widget.Row{Children: []widget.View{text, image, symbol}},
			Families:          families,
			FamilyBackgrounds: familyBGs,
		}, widget.Entry{Date: wall.Add(time.Hour), View: widget.Text{Content: "New chapter"}})
		if err != nil {
			t.Error(err)
		}
		return core.View{}
	}, nsgotest.Widgets(true), nsgotest.WallTime(wall))

	text.Content = "changed"
	image.Data[0] = 0
	image.DarkData[0] = 0
	familyBG.Data[0] = 0
	familyBG.DarkData[0] = 0
	delete(families, widget.Small)
	delete(familyBGs, widget.Medium)
	got := app.Widgets()["continue"]
	if len(got) != 2 || !got[0].Date.Equal(wall) || !got[1].Date.Equal(wall.Add(time.Hour)) {
		t.Fatalf("timeline = %+v", got)
	}
	familyText := got[0].Families[widget.Small].(*widget.Text)
	children := got[0].View.(widget.Row).Children
	if children[2] != symbol {
		t.Errorf("published symbol = %+v, want %+v, its SVG included", children[2], symbol)
	}
	gotImg := children[1].(widget.Image)
	gotMedBG := got[0].FamilyBackgrounds[widget.Medium].(widget.Image)
	if familyText.Content != "Continue reading" ||
		children[0].(*widget.Text).Content != "Continue reading" ||
		gotImg.Data[0] != 1 || gotImg.DarkData[0] != 4 || gotImg.AccentedRendering != widget.FullColor ||
		gotMedBG.Data[0] != 7 || gotMedBG.DarkData[0] != 10 {
		t.Fatalf("published views changed with their source: %+v, %+v, %+v", familyText, children, gotMedBG)
	}
	familyText.Content = "changed snapshot"
	gotMedBG.DarkData[0] = 99
	if text := app.Widgets()["continue"][0].Families[widget.Small].(*widget.Text); text.Content != "Continue reading" {
		t.Fatalf("published view changed with a snapshot: %+v", text)
	}
	if bg := app.Widgets()["continue"][0].FamilyBackgrounds[widget.Medium].(widget.Image); bg.DarkData[0] != 10 {
		t.Fatalf("published family background changed with a snapshot: %+v", bg)
	}
	if err := widget.Update("continue"); err != nil {
		t.Fatal(err)
	}
	if entries, ok := app.Widgets()["continue"]; !ok || len(entries) != 0 {
		t.Errorf("cleared timeline = %+v, present = %v", entries, ok)
	}
}

func TestConfiguredWidgets(t *testing.T) {
	wall := time.Date(2026, time.December, 11, 10, 0, 0, 0, time.UTC)
	app := nsgotest.Start(t, func(*core.Scope) core.Node { return core.View{} }, nsgotest.Widgets(true), nsgotest.WallTime(wall))
	options := []widget.Option{{ID: "prod", Title: "Production"}, {ID: "staging"}}
	if err := widget.SetOptions("cluster", "cluster", options...); err != nil {
		t.Fatal(err)
	}
	options[0].Title = "changed"
	if got := app.WidgetOptions("cluster", "cluster"); len(got) != 2 || got[0] != (widget.Option{ID: "prod", Title: "Production"}) {
		t.Errorf("options = %+v", got)
	}
	if _, ok := app.WidgetTimeline("cluster", widget.Configuration{"cluster": "prod"}); ok {
		t.Error("a timeline shows before any was published")
	}
	if err := widget.Update("cluster", widget.Entry{View: widget.Text{Content: "All clusters"}}); err != nil {
		t.Fatal(err)
	}
	if err := widget.UpdateConfigured("cluster", widget.Configuration{"cluster": "prod"}, widget.Entry{View: widget.Text{Content: "prod"}}); err != nil {
		t.Fatal(err)
	}
	shows := func(config widget.Configuration) string {
		t.Helper()
		entries, ok := app.WidgetTimeline("cluster", config)
		if !ok || len(entries) != 1 {
			t.Fatalf("timeline for %v = %+v, %v", config, entries, ok)
		}
		if !entries[0].Date.Equal(wall) {
			t.Errorf("entry date = %v, want the wall time", entries[0].Date)
		}
		return entries[0].View.(widget.Text).Content
	}
	if got := shows(widget.Configuration{"cluster": "prod"}); got != "prod" {
		t.Errorf("prod's widget shows %q", got)
	}
	if got := shows(widget.Configuration{"cluster": "staging"}); got != "All clusters" {
		t.Errorf("staging's widget shows %q, want the kind's timeline", got)
	}
	if got := shows(nil); got != "All clusters" {
		t.Errorf("an unconfigured widget shows %q", got)
	}
	if got := app.Widgets()["cluster"]; len(got) != 1 {
		t.Errorf("a configured timeline replaced the kind's: %+v", got)
	}
	if err := widget.UpdateConfigured("cluster", widget.Configuration{"cluster": "prod"}); err != nil {
		t.Fatal(err)
	}
	if got := shows(widget.Configuration{"cluster": "prod"}); got != "All clusters" {
		t.Errorf("a removed configuration shows %q", got)
	}
	if err := widget.UpdateConfigured("cluster", widget.Configuration{"bad-name": "x"}, widget.Entry{}); err == nil {
		t.Error("UpdateConfigured took a parameter named with a dash")
	}
}

func TestPlacedWidgets(t *testing.T) {
	prod := widget.Placement{Kind: "cluster", Configuration: widget.Configuration{"cluster": "prod", "view": ""}}
	app := nsgotest.Start(t, func(*core.Scope) core.Node { return core.View{} }, nsgotest.PlacedWidgets(prod))
	prod.Configuration["cluster"] = "changed"
	placed := func() []widget.Placement {
		t.Helper()
		got, err := widget.Placements(t.Context())
		if err != nil {
			t.Fatal(err)
		}
		return got
	}
	picked := widget.Placement{Kind: "cluster", Configuration: widget.Configuration{"cluster": "prod"}}
	got := placed()
	if want := []widget.Placement{picked}; !reflect.DeepEqual(got, want) {
		t.Errorf("at the start: %v, want %v", got, want)
	}
	got[0].Configuration["cluster"] = "changed"
	app.SetPlacedWidgets(picked, picked, widget.Placement{Kind: "counter"})
	if got, want := placed(), []widget.Placement{picked, picked, {Kind: "counter"}}; !reflect.DeepEqual(got, want) {
		t.Errorf("after adding widgets: %v, want %v", got, want)
	}
	app.SetPlacedWidgets()
	if got := placed(); len(got) != 0 {
		t.Errorf("after removing every widget: %v", got)
	}
}

func TestPlacedWidgetsUnavailable(t *testing.T) {
	nsgotest.Start(t, func(*core.Scope) core.Node { return core.View{} }, nsgotest.Widgets(false))
	if got, err := widget.Placements(t.Context()); got != nil || !errors.Is(err, widget.ErrNoWidgets) {
		t.Errorf("Placements = %v, %v, want ErrNoWidgets", got, err)
	}
}

func TestLiveActivityRecords(t *testing.T) {
	wall := time.Date(2026, time.November, 21, 10, 0, 0, 0, time.UTC)
	app := nsgotest.Start(t, func(*core.Scope) core.Node { return core.View{} },
		nsgotest.LiveActivities(true), nsgotest.WallTime(wall))
	if !widget.ActivitiesEnabled() {
		t.Fatal("Live Activities are disabled")
	}
	actions := []widget.ActivityAction{{ID: "help", Title: "Help"}}
	started, err := widget.StartActivity("delivery", widget.ActivityContent{Title: "Ordered", Actions: actions}, widget.ActivityOptions{Push: true})
	if err != nil {
		t.Fatal(err)
	}
	actions[0].Title = "changed"
	running := widget.Activities()
	if len(running) != 1 || running[0].ID() != started.ID() || running[0].Kind() != "delivery" {
		t.Fatalf("running activities = %+v", running)
	}
	app.Advance(time.Minute)
	if err := running[0].Update(widget.ActivityContent{Title: "Sent"}); err != nil {
		t.Fatal(err)
	}
	if err := started.Alert(widget.ActivityContent{Title: "Arrived"}, "Delivery", "At the door"); err != nil {
		t.Fatal(err)
	}
	final := &widget.ActivityContent{Title: "Received"}
	if err := started.End(final, widget.DismissNow); err != nil {
		t.Fatal(err)
	}
	final.Title = "changed"
	if got := widget.Activities(); len(got) != 0 {
		t.Fatalf("running activities after end = %+v", got)
	}
	if err := started.Update(widget.ActivityContent{Title: "Sent"}); !errors.Is(err, widget.ErrActivityEnded) {
		t.Errorf("update after end = %v, want ErrActivityEnded", err)
	}

	records := app.LiveActivities()
	if len(records) != 1 || records[0].Activity != started || !records[0].Options.Push {
		t.Fatalf("activity records = %+v", records)
	}
	record := records[0]
	changes := record.Changes
	if len(changes) != 3 || !changes[0].At.Equal(wall) || changes[0].Content.Title != "Ordered" ||
		changes[0].Content.Actions[0].Title != "Help" || changes[1].Content.Title != "Sent" ||
		!changes[2].At.Equal(wall.Add(time.Minute)) || !changes[2].Alert || changes[2].AlertTitle != "Delivery" ||
		changes[2].AlertBody != "At the door" || changes[2].Content.Title != "Arrived" {
		t.Fatalf("activity changes = %+v", changes)
	}
	if record.End == nil || record.End.Final == nil || record.End.Final.Title != "Received" || record.End.Dismissal != widget.DismissNow {
		t.Errorf("activity end = %+v", record.End)
	}
}

func TestUnavailableWidgetServices(t *testing.T) {
	for range 2 {
		t.Run("services disabled", func(t *testing.T) {
			app := nsgotest.Start(t, func(*core.Scope) core.Node { return core.View{} },
				nsgotest.Widgets(false), nsgotest.LiveActivities(false))
			if widget.Available() || widget.ActivitiesEnabled() {
				t.Fatal("widget service reports available")
			}
			if err := widget.Update("counter", widget.Entry{View: widget.Text{Content: "One"}}); !errors.Is(err, widget.ErrNoWidgets) {
				t.Errorf("update = %v, want ErrNoWidgets", err)
			}
			if err := widget.SetOptions("counter", "step", widget.Option{ID: "1"}); !errors.Is(err, widget.ErrNoWidgets) {
				t.Errorf("options = %v, want ErrNoWidgets", err)
			}
			if _, err := widget.StartActivity("counter", widget.ActivityContent{Title: "One"}); !errors.Is(err, widget.ErrActivitiesDisabled) {
				t.Errorf("start = %v, want ErrActivitiesDisabled", err)
			}
			if len(app.Widgets()) != 0 || len(app.LiveActivities()) != 0 {
				t.Error("unavailable services recorded a change")
			}
		})
	}
}
