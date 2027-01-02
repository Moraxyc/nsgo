//go:build !nsgo_steam

package updater_test

import (
	"errors"
	"testing"

	"github.com/nsgo-dev/nsgo/base"
	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/desktop"
	"github.com/nsgo-dev/nsgo/nsgotest"
	"github.com/nsgo-dev/nsgo/updater"
)

// checkingApp runs an app with a button for each way to check, whose checks wait for AnswerUpdate, and what its Status and Find say.
type checkingApp struct {
	*nsgotest.App
	seen  updater.State
	found []updater.Update
}

func startChecking(t *testing.T, opts ...nsgotest.Option) *checkingApp {
	t.Helper()
	c := &checkingApp{}
	c.App = nsgotest.Start(t, func(cx *core.Scope) core.Node {
		cx.Effect(func() { c.seen = updater.Status(cx) })
		button := func(label string, press func()) core.Node {
			return base.Button{OnPress: func(core.PressEvent) { press() }, Children: []core.Node{core.Text{Content: label}}}
		}
		found := func(u updater.Update) { c.found = append(c.found, u) }
		return core.View{Children: []core.Node{
			base.Button{Disabled: func() bool { return updater.Status(cx).Checking }, OnPress: func(core.PressEvent) { updater.Check(cx) },
				Children: []core.Node{core.Text{Content: "update"}}},
			button("check", func() { updater.Check(cx) }),
			button("quietly", func() { updater.CheckInBackground(cx) }),
			button("daily", func() { updater.CheckDaily(cx) }),
			button("find", func() { updater.Find(cx, false, found) }),
		}}
	}, opts...)
	c.HoldUpdates = true
	return c
}

func TestCheckingLastsUntilTheAnswer(t *testing.T) {
	for _, press := range []string{"update", "check", "quietly", "daily", "find"} {
		for name, answer := range map[string]core.UpdateCheck{"newest": {}, "newer": newer, "failed": {Err: errors.New("offline")}, "shown": {Shown: true}} {
			t.Run(press+"/"+name, func(t *testing.T) {
				app := startChecking(t)
				if app.seen.Checking {
					t.Fatal("checking before a check")
				}
				app.Press("text:" + press)
				if !app.seen.Checking || len(app.UpdateChecks) != 1 {
					t.Fatalf("checking %v after %d checks, want one running", app.seen.Checking, len(app.UpdateChecks))
				}
				if app.Enabled("role:button update") {
					t.Fatal("the button that follows Checking takes presses during a check")
				}
				app.AnswerUpdate(answer)
				if app.seen.Checking || len(app.UpdateChecks) != 1 {
					t.Fatalf("checking %v after %d checks were answered, want none running", app.seen.Checking, len(app.UpdateChecks))
				}
			})
		}
	}
}

// A user who asks while the daily check runs hears what it finds, though alone it would have said nothing.

// A background check leaves out a release a phased rollout has not brought to this copy, which a user who asks takes at once.

// Each Find hears its own answer, and a Check meanwhile shows one alert.

// The answer to Find goes with the window that asked, which must not leave the app checking for good; Check's goes to the update window, which outlives it.

func TestCheckingEndsWithTheWindowThatAsked(t *testing.T) {
	var app, window *core.Scope
	var settings *desktop.Window
	var seen updater.State
	a := nsgotest.Start(t, func(cx *core.Scope) core.Node {
		app = cx
		cx.Effect(func() { seen = updater.Status(cx) })
		settings = desktop.OpenWindow(cx, desktop.WindowOptions{Width: 200, Height: 100}, func(cx *core.Scope) core.Node {
			window = cx
			return core.Text{Content: "settings"}
		})
		return core.Text{Content: "app"}
	}, nsgotest.Environment(core.Environment{OS: core.OSMacOS, Idiom: core.IdiomDesktop}))
	a.HoldUpdates = true
	updater.Find(window, false, func(updater.Update) { t.Error("a closed window heard an answer") })
	a.Settle()
	if !seen.Checking {
		t.Fatal("not checking")
	}
	settings.Close()
	a.Settle()
	if seen.Checking {
		t.Fatal("still checking once the window closed")
	}
	updater.CheckInBackground(app)
	a.Settle()
	if len(a.UpdateChecks) != 2 || !seen.Checking {
		t.Fatalf("checks %v, checking %v, want another check", a.UpdateChecks, seen.Checking)
	}
}

// A binding that checks does not track the check it starts, which would run it again and again.

func TestCheckInsideAnEffectRunsOnce(t *testing.T) {
	runs := 0
	app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
		cx.Effect(func() { runs++; updater.CheckInBackground(cx) })
		return core.Text{Content: "app"}
	})
	if runs != 1 || len(app.UpdateChecks) != 1 {
		t.Fatalf("effect ran %d times for %d checks, want one each", runs, len(app.UpdateChecks))
	}
}

// Each Find hears its own answer, and Checking lasts until the last one has.
func TestCheckingCoversEveryFind(t *testing.T) {
	app := startChecking(t)
	app.Press("text:find")
	app.Press("text:find")
	app.AnswerUpdate(newer)
	if len(app.found) != 1 || !app.seen.Checking {
		t.Fatalf("found %d, checking %v, want one answered and one running", len(app.found), app.seen.Checking)
	}
	app.AnswerUpdate(newer)
	if len(app.found) != 2 || app.seen.Checking {
		t.Fatalf("found %d, checking %v, want both answered", len(app.found), app.seen.Checking)
	}
}

func TestUpdaterStateStartsChecking(t *testing.T) {
	app := startChecking(t, nsgotest.UpdaterState(core.UpdaterState{Managed: core.UpdaterSelf, Checking: true}))
	if !app.seen.Checking {
		t.Fatal("not checking")
	}
}
