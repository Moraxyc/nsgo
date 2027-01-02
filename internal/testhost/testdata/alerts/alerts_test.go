package alerts_test

import (
	"fmt"
	"slices"
	"testing"

	_ "github.com/nsgo-dev/nsgo"
	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/desktop"
	"github.com/nsgo-dev/nsgo/nsgotest"
	"github.com/nsgo-dev/nsgo/ui"
)

func TestMain(m *testing.M) { nsgotest.Main(m) }

func requireDesktop(t *testing.T) {
	t.Helper()
	switch nsgotest.Target() {
	case "", "macos", "windows", "linux":
	default:
		t.Skip("requires desktop app windows")
	}
}

func desktopOpts(extra ...nsgotest.Option) []nsgotest.Option {
	opts := []nsgotest.Option{nsgotest.PendingAlerts()}
	if nsgotest.Target() == "" {
		opts = append(opts, nsgotest.Environment(core.Environment{OS: core.OSMacOS, Idiom: core.IdiomDesktop}))
	}
	return append(opts, extra...)
}

func TestSecondaryAlert(t *testing.T) {
	if target := nsgotest.Target(); target != "" && target != "macos" {
		t.Skip("nsgotest.Start opens app windows on macOS")
	}
	var answered bool
	a := nsgotest.Start(t, func(cx *core.Scope) core.Node {
		return ui.Button{Text: "Open", TestID: "open", OnPress: func() {
			desktop.OpenWindow(cx, desktop.WindowOptions{Title: "Second", Width: 400, Height: 240}, func(win *core.Scope) core.Node {
				return ui.Button{Text: "Confirm", TestID: "confirm", OnPress: func() {
					win.ShowAlert(core.AlertConfig{Title: "Confirm", Cancelable: true, Actions: []core.AlertAction{{Label: "Cancel", Role: core.AlertCancel}, {Label: "OK"}}}, func(i int) { answered = i == 0 })
				}}
			})
		}}
	}, nsgotest.Environment(core.Environment{OS: core.OSMacOS, Idiom: core.IdiomDesktop}), nsgotest.PendingAlerts())
	a.Press("id:open")
	a.Surface("title:Second").Press("id:confirm")
	if len(a.Alerts()) != 1 {
		t.Fatal("missing alert")
	}
	a.Answer(0)
	if !answered {
		t.Fatal("missing callback")
	}
}

func TestOldestPendingAlertAcrossTwoWindows(t *testing.T) {
	requireDesktop(t)
	var got []string
	a := nsgotest.StartApp(t, func(cx *core.Scope) {
		cx.SetMainView(func(mainCx *core.Scope) core.Node {
			return ui.Button{Text: "Main Alert", TestID: "main-alert", OnPress: func() {
				mainCx.ShowAlert(core.AlertConfig{
					Title:   "Main Confirm",
					Actions: []core.AlertAction{{Label: "Cancel", Role: core.AlertCancel}, {Label: "OK"}},
				}, func(i int) {
					if i == 1 {
						got = append(got, "main:ok")
					} else {
						got = append(got, "main:other")
					}
				})
			}}
		})
		desktop.OpenWindow(cx, desktop.WindowOptions{Title: "Second", Width: 360, Height: 220}, func(win *core.Scope) core.Node {
			return ui.Button{Text: "Second Alert", TestID: "second-alert", OnPress: func() {
				win.ShowAlert(core.AlertConfig{
					Title:   "Second Confirm",
					Actions: []core.AlertAction{{Label: "Cancel", Role: core.AlertCancel}, {Label: "OK"}},
				}, func(i int) {
					if i == 0 {
						got = append(got, "second:cancel")
					} else {
						got = append(got, "second:other")
					}
				})
			}}
		})
	}, desktopOpts(nsgotest.Size(360, 220))...)

	a.Surface("title:Second").Press("id:second-alert")
	a.Press("id:main-alert")

	alerts := a.Alerts()
	if len(alerts) != 2 {
		t.Fatalf("alerts = %+v, want 2 pending alerts", alerts)
	}
	if alerts[0].ID != alerts[1].ID {
		t.Fatalf("alert IDs = (%d, %d), want reused numeric ID across windows", alerts[0].ID, alerts[1].ID)
	}
	if alerts[0].Title != "Second Confirm" || alerts[1].Title != "Main Confirm" {
		t.Fatalf("alert order = (%q, %q), want (Second Confirm, Main Confirm)", alerts[0].Title, alerts[1].Title)
	}

	a.Answer(0)
	if !slices.Equal(got, []string{"second:cancel"}) {
		t.Fatalf("after first Answer: callbacks = %v, want [second:cancel]", got)
	}
	if len(a.Alerts()) != 1 || a.Alerts()[0].Title != "Main Confirm" {
		t.Fatalf("remaining alerts = %+v, want [Main Confirm]", a.Alerts())
	}

	a.Answer(1)
	if !slices.Equal(got, []string{"second:cancel", "main:ok"}) {
		t.Fatalf("after second Answer: callbacks = %v, want [second:cancel main:ok]", got)
	}
	if len(a.Alerts()) != 0 {
		t.Fatalf("remaining alerts = %+v, want none", a.Alerts())
	}
}

func TestMainWindowAndApplicationAlerts(t *testing.T) {
	requireDesktop(t)
	var mainChoice, appChoice int
	mainChoice, appChoice = -2, -2
	var appScope *core.Scope

	a := nsgotest.StartApp(t, func(cx *core.Scope) {
		appScope = cx
		cx.SetMainView(func(mainCx *core.Scope) core.Node {
			return ui.Button{Text: "Show Main", TestID: "main-alert", OnPress: func() {
				mainCx.ShowAlert(core.AlertConfig{
					Title:   "Main Alert",
					Actions: []core.AlertAction{{Label: "Cancel", Role: core.AlertCancel}, {Label: "Continue"}},
				}, func(i int) { mainChoice = i })
			}}
		})
	}, desktopOpts(nsgotest.Size(360, 220))...)

	a.Press("id:main-alert")
	if len(a.Alerts()) != 1 || a.Alerts()[0].Title != "Main Alert" {
		t.Fatalf("main alerts = %+v, want [Main Alert]", a.Alerts())
	}
	a.Answer(1)
	if mainChoice != 1 {
		t.Fatalf("main alert choice = %d, want 1", mainChoice)
	}

	a.Post(func() {
		appScope.ShowAlert(core.AlertConfig{
			Title:   "App Alert",
			Actions: []core.AlertAction{{Label: "Dismiss", Role: core.AlertCancel}, {Label: "Proceed"}},
		}, func(i int) { appChoice = i })
	})
	a.Settle()
	if len(a.Alerts()) != 1 || a.Alerts()[0].Title != "App Alert" {
		t.Fatalf("app alerts = %+v, want [App Alert]", a.Alerts())
	}
	a.Answer(0)
	if appChoice != 0 {
		t.Fatalf("app alert choice = %d, want 0", appChoice)
	}
}

func TestClosedSecondaryWindowAlertDoesNotCollide(t *testing.T) {
	requireDesktop(t)
	var secondCalled, mainCalled bool
	var secondWin *desktop.Window

	a := nsgotest.StartApp(t, func(cx *core.Scope) {
		cx.SetMainView(func(mainCx *core.Scope) core.Node {
			return ui.Button{Text: "Main Alert", TestID: "main-alert", OnPress: func() {
				mainCx.ShowAlert(core.AlertConfig{
					Title:   "Main Alert",
					Actions: []core.AlertAction{{Label: "OK"}},
				}, func(int) { mainCalled = true })
			}}
		})
		secondWin = desktop.OpenWindow(cx, desktop.WindowOptions{Title: "Second", Width: 360, Height: 220}, func(win *core.Scope) core.Node {
			return ui.Button{Text: "Second Alert", TestID: "second-alert", OnPress: func() {
				win.ShowAlert(core.AlertConfig{
					Title:   "Second Alert",
					Actions: []core.AlertAction{{Label: "OK"}},
				}, func(int) { secondCalled = true })
			}}
		})
	}, desktopOpts(nsgotest.Size(360, 220))...)

	a.Surface("title:Second").Press("id:second-alert")
	a.Press("id:main-alert")
	if len(a.Alerts()) != 2 {
		t.Fatalf("alerts = %+v, want 2", a.Alerts())
	}

	a.Post(secondWin.Close)
	a.Settle()
	if len(a.Alerts()) != 1 || a.Alerts()[0].Title != "Main Alert" {
		t.Fatalf("alerts after closing secondary window = %+v, want [Main Alert]", a.Alerts())
	}

	a.Answer(0)
	if !mainCalled || secondCalled {
		t.Fatalf("callbacks main=%v second=%v, want main=true second=false", mainCalled, secondCalled)
	}
}

// TestAlertTextField types into an alert's field where the platform shows
// one and reads the text back as the alert closes.
func TestAlertTextField(t *testing.T) {
	switch nsgotest.Target() {
	case "", "macos", "windows", "linux", "tui", "web", "android", "ios_simulator", "tvos_simulator", "watchos_simulator":
	default:
		t.Skip("the platform's alert shows no text field")
	}
	var got []string
	a := nsgotest.Start(t, func(cx *core.Scope) core.Node {
		return ui.Button{Text: "Rename", TestID: "rename", OnPress: func() {
			input := &core.AlertInput{Value: "Trip", Placeholder: "Name", SelectAll: true}
			cx.ShowAlert(core.AlertConfig{Title: "Rename", Input: input,
				Actions: []core.AlertAction{{Label: "Cancel", Role: core.AlertCancel}, {Label: "Save"}}},
				func(i int) { got = append(got, input.Value) })
		}}
	}, desktopOpts()...)
	a.Press("id:rename")
	if alerts := a.Alerts(); len(alerts) != 1 || alerts[0].Input == nil {
		t.Fatalf("alerts %+v, want one with a field", alerts)
	}
	a.AnswerInput("Holiday", 1)
	a.Press("id:rename")
	a.Answer(0)
	if !slices.Equal(got, []string{"Holiday", "Trip"}) {
		t.Fatalf("the field held %q, want the typed text, then the starting text", got)
	}
}

// TestSecureAlertTextField reads a password back from an alert's secure field.
func TestSecureAlertTextField(t *testing.T) {
	switch nsgotest.Target() {
	case "", "macos", "windows", "linux", "tui", "web", "android", "ios_simulator", "tvos_simulator", "watchos_simulator":
	default:
		t.Skip("the platform's alert shows no secure text field")
	}
	got := ""
	a := nsgotest.Start(t, func(cx *core.Scope) core.Node {
		return ui.Button{Text: "Unlock", TestID: "unlock", OnPress: func() {
			input := &core.AlertInput{Placeholder: "Password", Required: true, Secure: true}
			cx.ShowAlert(core.AlertConfig{Title: "Unlock", Input: input,
				Actions: []core.AlertAction{{Label: "Cancel", Role: core.AlertCancel}, {Label: "Unlock"}}},
				func(int) { got = input.Value })
		}}
	}, desktopOpts()...)
	a.Press("id:unlock")
	a.AnswerInput("hunter2", 1)
	if got != "hunter2" {
		t.Fatalf("the app read %q, want what was typed", got)
	}
}

// TestAlertTextFieldWithManyActions reads a required field's text back from an alert of more than three actions, which Android lists.
func TestAlertTextFieldWithManyActions(t *testing.T) {
	switch nsgotest.Target() {
	case "", "macos", "windows", "linux", "tui", "web", "android", "ios_simulator", "tvos_simulator", "watchos_simulator":
	default:
		t.Skip("the platform's alert shows no text field")
	}
	var got []string
	a := nsgotest.Start(t, func(cx *core.Scope) core.Node {
		return ui.Button{Text: "Rename", TestID: "rename", OnPress: func() {
			input := &core.AlertInput{Value: "Trip", Required: true}
			cx.ShowAlert(core.AlertConfig{Title: "Rename", Message: "Name the trip", Input: input,
				Actions: []core.AlertAction{{Label: "Cancel", Role: core.AlertCancel}, {Label: "Copy"}, {Label: "Move"}, {Label: "Save"}}},
				func(i int) { got = append(got, fmt.Sprintf("%d %s", i, input.Value)) })
		}}
	}, desktopOpts()...)
	a.Press("id:rename")
	a.AnswerInput("Holiday", 3)
	a.Press("id:rename")
	a.AnswerInput("", 0)
	if !slices.Equal(got, []string{"3 Holiday", "0 "}) {
		t.Fatalf("answers %q, want Save with Holiday, then Cancel with the field emptied", got)
	}
}

// TestAlertTextFieldOnWatch answers a headless watch's alert, typing into its field and leaving the starting text when answered without typing.
func TestAlertTextFieldOnWatch(t *testing.T) {
	if nsgotest.Target() != "" {
		t.Skip("headless only: it sets the environment")
	}
	var got []string
	a := nsgotest.Start(t, func(cx *core.Scope) core.Node {
		return ui.Button{Text: "Rename", TestID: "rename", OnPress: func() {
			input := &core.AlertInput{Value: "Trip", Required: true}
			cx.ShowAlert(core.AlertConfig{Title: "Rename", Input: input,
				Actions: []core.AlertAction{{Label: "Cancel", Role: core.AlertCancel}, {Label: "Save"}}},
				func(int) { got = append(got, input.Value) })
		}}
	}, nsgotest.PendingAlerts(), nsgotest.Environment(core.Environment{OS: core.OSIOS, Idiom: core.IdiomWatch}))
	a.Press("id:rename")
	a.AnswerInput("Holiday", 1)
	a.Press("id:rename")
	a.Answer(0)
	if !slices.Equal(got, []string{"Holiday", "Trip"}) {
		t.Fatalf("done read %q, want Holiday then the starting Trip", got)
	}
}
