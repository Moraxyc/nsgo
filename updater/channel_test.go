//go:build !nsgo_steam

package updater_test

import (
	"errors"
	"testing"
	"time"

	"github.com/nsgo-dev/nsgo/base"
	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/nsgotest"
	"github.com/nsgo-dev/nsgo/updater"
)

func channelApp(t *testing.T, state core.UpdaterState, opts ...nsgotest.Option) (*nsgotest.App, *updater.State, core.Storage) {
	seen := new(updater.State)
	var storage core.Storage
	app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
		part := cx.Child()
		part.Run(func() {
			part.ProvideStorage("nsgo.updater", 0)
			storage = part.Storage()
		})
		cx.Effect(func() {
			*seen = updater.Status(cx)
			if c := updater.CapabilityOf(cx); c != seen.Capability {
				t.Errorf("CapabilityOf = %+v, Status().Capability = %+v", c, seen.Capability)
			}
		})
		return core.View{Children: []core.Node{
			base.Button{OnPress: func(core.PressEvent) { updater.SetChannel(cx, "beta") }, Children: []core.Node{core.Text{Content: "beta"}}},
			base.Button{OnPress: func(core.PressEvent) { updater.SetChannel(cx, "") }, Children: []core.Node{core.Text{Content: "default"}}},
			base.Button{OnPress: func(core.PressEvent) { updater.Check(cx) }, Children: []core.Node{core.Text{Content: "check"}}},
			base.Button{OnPress: func(core.PressEvent) { updater.CheckDaily(cx) }, Children: []core.Node{core.Text{Content: "daily"}}},
		}}
	}, append([]nsgotest.Option{nsgotest.UpdaterState(state)}, opts...)...)
	app.Update = func(bool) core.UpdateCheck { return core.UpdateCheck{App: "Hello", Current: "1.0"} }
	return app, seen, storage
}

func TestChannelPersistsAndReachesChecks(t *testing.T) {
	app, seen, storage := channelApp(t, core.UpdaterState{Managed: core.UpdaterSelf, AutomaticChecks: true})
	if seen.Capability.Channels != true {
		t.Errorf("Capability.Channels = %v, want true", seen.Capability.Channels)
	}
	app.Press("text:beta")
	if seen.Channel != "beta" {
		t.Fatalf("Status().Channel = %q, want beta", seen.Channel)
	}
	if v, ok := storage.GetItem("channel"); !ok || v != "beta" {
		t.Fatalf("kept channel %q, %v", v, ok)
	}
	app.Press("text:check")
	app.Press("text:daily")
	if len(app.UpdateRequests) != 2 {
		t.Fatalf("requests %+v, want two", app.UpdateRequests)
	}
	manual, background := app.UpdateRequests[0], app.UpdateRequests[1]
	if manual.Background || manual.Channel != "beta" || manual.RolloutID != 0 {
		t.Errorf("manual check asked %+v, want beta without a rollout ID", manual)
	}
	if !background.Background || background.Channel != "beta" {
		t.Errorf("daily check asked %+v, want beta in the background", background)
	}
	// The rollout ID is the installation's, the same at every check.
	app.Press("text:default")
	later(app, 25*time.Hour)
	app.Press("text:daily")
	if r := app.UpdateRequests[2]; r.Channel != "" || r.RolloutID != background.RolloutID {
		t.Errorf("next daily check asked %+v, want the default stream and rollout ID %d", r, background.RolloutID)
	}
	if seen.Channel != "" {
		t.Errorf("Status().Channel = %q after leaving beta", seen.Channel)
	}
}

func TestChannelSurvivesRestart(t *testing.T) {
	_, seen, _ := channelApp(t, core.UpdaterState{Managed: core.UpdaterSelf},
		nsgotest.Storage(map[string]string{"\x00nsgo.updater\x00channel": "beta", "\x00nsgo.updater\x00rollout-id": "10"}))
	if seen.Channel != "beta" {
		t.Fatalf("restored channel %q", seen.Channel)
	}
}

// A browser or a mini program's host, which keeps its own preferences, has no release channels.
func TestChannelIgnoredWithNativePreferences(t *testing.T) {
	app, seen, storage := channelApp(t, core.UpdaterState{Managed: core.UpdaterSelf, NativePreferences: true}, nsgotest.Environment(core.Environment{OS: core.OSMacOS}))
	if seen.Capability.Channels {
		t.Error("Capability.Channels = true with native preferences")
	}
	app.Press("text:beta")
	if _, ok := storage.GetItem("channel"); ok || seen.Channel != "" {
		t.Errorf("channel %q kept with native preferences", seen.Channel)
	}
}

func TestChannelIgnoredWhereOthersUpdate(t *testing.T) {
	app, seen, _ := channelApp(t, core.UpdaterState{Managed: core.UpdaterStore, Store: "Flatpak"})
	if seen.Capability.Channels != false {
		t.Errorf("Capability.Channels = %v, want false", seen.Capability.Channels)
	}
	app.Press("text:beta")
	if seen.Channel != "" {
		t.Fatalf("a store install reports channel %q", seen.Channel)
	}
}

func TestChannelIgnoredInAppStoreBuilds(t *testing.T) {
	for _, os := range []core.OS{core.OSIOS, core.OSMacOS} {
		app, seen, storage := channelApp(t, core.UpdaterState{Managed: core.UpdaterPage, AutomaticChecks: true}, nsgotest.Environment(core.Environment{OS: os}))
		if seen.Capability.Channels {
			t.Errorf("%s App Store build reports release channels", os)
		}
		app.Press("text:beta")
		if seen.Channel != "" {
			t.Errorf("%s App Store build reports channel %q", os, seen.Channel)
		}
		if _, ok := storage.GetItem("channel"); ok {
			t.Errorf("%s App Store build kept a channel", os)
		}
		app.Press("text:daily")
		if len(app.UpdateRequests) != 1 || app.UpdateRequests[0].Channel != "" || app.UpdateRequests[0].RolloutID != 0 {
			t.Errorf("%s App Store build asked %+v, want the default stream without a rollout ID", os, app.UpdateRequests)
		}
	}
}

func TestChannelRefusesNamesBuildRefuses(t *testing.T) {
	seen := new(updater.State)
	names := []string{"beta.1_rc-2", "../beta", "beta/1", "-beta", "beta 1", "bêta"}
	app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
		cx.Effect(func() { *seen = updater.Status(cx) })
		var buttons []core.Node
		for _, name := range names {
			buttons = append(buttons, base.Button{OnPress: func(core.PressEvent) { updater.SetChannel(cx, name) }, Children: []core.Node{core.Text{Content: "set " + name}}})
		}
		return core.View{Children: buttons}
	}, nsgotest.UpdaterState(core.UpdaterState{Managed: core.UpdaterSelf}))
	app.Press("text:set " + names[0])
	if seen.Channel != names[0] {
		t.Fatalf("Status().Channel = %q, want %q", seen.Channel, names[0])
	}
	for _, name := range names[1:] {
		app.Press("text:set " + name)
		if seen.Channel != names[0] {
			t.Errorf("SetChannel(%q) changed the channel to %q", name, seen.Channel)
		}
	}
}

func TestDailyChecksFollowTheConfiguredInterval(t *testing.T) {
	app, _, _ := channelApp(t, core.UpdaterState{Managed: core.UpdaterSelf, AutomaticChecks: true, CheckInterval: 6 * time.Hour})
	app.Press("text:daily")
	later(app, 5*time.Hour)
	app.Press("text:daily")
	if len(app.UpdateChecks) != 1 {
		t.Fatalf("checks %v within the interval, want one", app.UpdateChecks)
	}
	later(app, time.Hour)
	app.Press("text:daily")
	if len(app.UpdateChecks) != 2 {
		t.Fatalf("checks %v after six hours, want two", app.UpdateChecks)
	}
}

func TestAFailedCheckWaitsForAnIntervalBelowAnHour(t *testing.T) {
	app, _, _ := channelApp(t, core.UpdaterState{Managed: core.UpdaterSelf, AutomaticChecks: true, CheckInterval: 10 * time.Minute})
	app.Update = func(bool) core.UpdateCheck { return core.UpdateCheck{Err: errors.New("offline")} }
	app.Press("text:daily")
	later(app, 9*time.Minute)
	app.Press("text:daily")
	if len(app.UpdateChecks) != 1 {
		t.Fatalf("checks %v within the interval after a failed one, want one", app.UpdateChecks)
	}
	later(app, time.Minute)
	app.Press("text:daily")
	if len(app.UpdateChecks) != 2 {
		t.Fatalf("checks %v ten minutes after a failed one, want two", app.UpdateChecks)
	}
}

func TestChannelSwitchClearsAvailableAndNotes(t *testing.T) {
	t.Run("scheduler path", func(t *testing.T) {
		app, seen, _ := channelApp(t, core.UpdaterState{Managed: core.UpdaterSelf, AutomaticChecks: true})
		app.Press("text:beta")
		app.Update = func(bool) core.UpdateCheck {
			return withNotes(core.UpdateCheck{Managed: core.UpdaterSelf, App: "Hello", Current: "1.0", Version: "2.0-beta1"}, "Beta notes")
		}
		app.Press("text:daily")
		if seen.Channel != "beta" || seen.Available.Version != "2.0-beta1" || seen.Available.Notes.Markdown != "Beta notes" {
			t.Fatalf("after beta check = %+v, want beta / 2.0-beta1 / Beta notes", *seen)
		}

		// Setting the same channel again leaves the releases found unchanged.
		app.Press("text:beta")
		if seen.Channel != "beta" || seen.Available.Version != "2.0-beta1" || seen.Available.Notes.Markdown != "Beta notes" {
			t.Fatalf("after re-selecting beta = %+v, want unchanged the releases found", *seen)
		}

		// Switching to the default channel clears the releases found until a check on the new channel reports.
		app.Press("text:default")
		if seen.Channel != "" || seen.Available.Version != "" || seen.Available.Notes.Markdown != "" {
			t.Fatalf("after switching to default = %+v, want Channel=\"\" with empty the releases found", *seen)
		}

		// Next check on the new channel refills the releases found.
		app.Update = func(bool) core.UpdateCheck {
			return withNotes(core.UpdateCheck{Managed: core.UpdaterSelf, App: "Hello", Current: "1.0", Version: "1.5"}, "Stable notes")
		}
		app.Press("text:check")
		if seen.Channel != "" || seen.Available.Version != "1.5" || seen.Available.Notes.Markdown != "Stable notes" {
			t.Fatalf("after default check = %+v, want default / 1.5 / Stable notes", *seen)
		}
	})
}
