package ui

import (
	"maps"
	"slices"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/nsgo-dev/nsgo/base"
	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/nsgotest"
)

// TestDialog opens a dialog, centered on desktops and a sheet on phones,
// and closes it from its footer; an alert dialog keeps open on its
// backdrop and closes on an action.
func TestDialog(t *testing.T) {
	each(t, func(t *testing.T, e core.Environment) {
		var confirmed bool
		var opts []nsgotest.Option
		if e.Idiom == core.IdiomDesktop {
			opts = append(opts, nsgotest.ManualFrames())
		}
		app, p := start(t, e, func(cx *core.Scope) core.Node {
			open, alert := core.NewSignal(cx, false), core.NewSignal(cx, false)
			return core.View{Style: core.Style{AlignItems: core.AlignStart, Gap: 8}, Children: []core.Node{
				Button{Text: "Rename", TestID: "open", OnPress: func() { open.Set(true) }},
				Button{Text: "Delete", TestID: "open-alert", OnPress: func() { alert.Set(true) }},
				Dialog{TestID: "dialog", Title: "Rename file", Description: "Choose a new name.",
					Open: open.Get, OnOpenChange: func(v bool, _ base.Reason) { open.Set(v) },
					Children: []core.Node{Input{Label: "Name", DefaultValue: "report.pdf"}},
					Footer: []core.Node{Button{Variant: ButtonSecondary, Text: "Cancel", TestID: "cancel", OnPress: func() { open.Set(false) }},
						Button{Variant: ButtonPrimary, Text: "Rename"}}},
				AlertDialog{TestID: "alert", Title: "Delete report.pdf?", Description: "This cannot be undone.",
					Open: alert.Get, OnOpenChange: func(v bool, _ base.Reason) { alert.Set(v) },
					Actions: []AlertAction{{Text: "Cancel", Variant: ButtonSecondary, TestID: "keep"},
						{Text: "Delete", Variant: ButtonDanger, TestID: "confirm", OnPress: func() { confirmed = true }}}},
			}}
		}, opts...)
		app.Press("open")
		d := app.Find("dialog")
		if e.Idiom == core.IdiomDesktop {
			if d.Style.CornerRadius != RadiusDialog {
				t.Fatal("the desktop dialog is not a rounded panel")
			}
			if _, _, _, a := d.Style.BorderColor.Components(); a != 1 || len(d.Style.Effects.Shadows) == 0 {
				t.Fatalf("the desktop dialog's rim %v is not solid over a shadow", d.Style.BorderColor)
			}
		} else if d.Style.Background != p.Surface || d.Style.Corners.BottomLeft != 0 || d.Style.Corners.TopLeft == 0 {
			t.Fatal("the phone dialog is not a sheet from the bottom")
		}
		app.Find("Rename file")
		app.Press("cancel")
		if e.Idiom == core.IdiomDesktop {
			app.Find("Rename file") // it fades out
			app.Advance(200 * time.Millisecond)
		}
		app.WaitForGone("Rename file", time.Second)
		app.Press("open-alert")
		app.Press("confirm")
		app.Advance(200 * time.Millisecond)
		app.WaitForGone("Delete report.pdf?", time.Second)
		if !confirmed {
			t.Fatal("the alert's action did not run")
		}
	})
}

// TestDialogPlacement keeps a short dialog near a third of the spare
// height from the window's top, nearer the middle the taller it is, and
// centers one that fills the window within its inset.
func TestDialogPlacement(t *testing.T) {
	for _, c := range []struct {
		height core.Points
		above  float32
	}{{0, 1.0 / 3}, {360, 1.0/3 + 0.5/6}, {720, 0.5}} {
		app, _ := start(t, desktopEnv, func(*core.Scope) core.Node {
			return Dialog{Open: func() bool { return true }, Bare: true, TestID: "dialog", Style: core.Style{Width: core.Pt(300), Height: core.Pt(c.height)}}
		})
		d := app.Find("dialog")
		spare := 760 - d.Frame.Size.Height
		if got := float32(d.Frame.Origin.Y / spare); got < c.above-0.01 || got > c.above+0.01 {
			t.Errorf("a %v-point dialog has %v of the spare height above it, want %v", c.height, got, c.above)
		}
	}
}

// TestDialogSettles lays an open dialog out no more once it has its place, whatever its height rounds to on a screen of one pixel to a point.
func TestDialogSettles(t *testing.T) {
	for height := core.Points(600); height < 760; height++ {
		laid := 0
		app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
			return SettingsDialog{Open: func() bool { return true }, Label: "Settings", Content: func(func() bool) core.Node {
				return core.View{Style: core.Style{FlexGrow: 1}, OnLayout: func(core.Bounds) { laid++ }}
			}}
		}, nsgotest.Size(1008, height), nsgotest.Environment(core.Environment{OS: core.OSWindows, Idiom: core.IdiomDesktop, PixelRatio: 1, ReduceMotion: true}))
		app.Settle()
		before := laid
		for range 3 {
			app.Post(func() {})
			app.Settle()
		}
		if laid != before {
			t.Errorf("in a window %v high the dialog was laid out %d times more with nothing changed", height, laid-before)
		}
		if before > 4 {
			t.Errorf("in a window %v high the dialog was laid out %d times to open", height, before)
		}
	}
}

func TestDialogTitleActions(t *testing.T) {
	for _, e := range []core.Environment{desktopEnv, phoneEnv} {
		t.Run(string(e.OS), func(t *testing.T) {
			app, _ := start(t, e, func(*core.Scope) core.Node {
				return Dialog{Open: func() bool { return true }, Title: "Edit", TestID: "dialog",
					Leading:  []core.Node{Button{Text: "Cancel", TestID: "cancel"}},
					Trailing: []core.Node{Button{Text: "Done", TestID: "done"}},
					Children: []core.Node{core.Text{Content: "Form"}}}
			})
			title := app.Find("role:header")
			leading, trailing := app.Find("dialog-title-leading"), app.Find("dialog-title-trailing")
			center := func(v *nsgotest.View) core.Points { return v.Frame.Origin.X + v.Frame.Size.Width/2 }
			if got, want := center(title), center(title.Parent); got != want {
				t.Fatalf("title center = %v, title row center = %v", got, want)
			}
			if leading.Frame.Origin.X >= trailing.Frame.Origin.X {
				t.Fatalf("title actions are reversed: leading %v, trailing %v", leading.Frame, trailing.Frame)
			}
			if title.Props.Role != core.RoleHeader {
				t.Fatalf("title role = %v, want header", title.Props.Role)
			}
		})
	}
	// A long title wraps between the actions instead of running under them.
	app, _ := start(t, desktopEnv, func(*core.Scope) core.Node {
		return Dialog{Open: func() bool { return true }, Title: "A title long enough to need more than the room between the actions of this dialog", TestID: "dialog",
			Leading:  []core.Node{Button{Text: "Cancel", TestID: "cancel"}},
			Trailing: []core.Node{Button{Text: "Done", TestID: "done"}},
			Children: []core.Node{core.Text{Content: "Form"}}}
	})
	title, leading, trailing := app.Find("role:header").Frame, app.Find("dialog-title-leading").Frame, app.Find("dialog-title-trailing").Frame
	cancel, done := app.Find("cancel").Frame, app.Find("done").Frame
	if title.Origin.X < leading.Origin.X+leading.Size.Width || title.Origin.X+title.Size.Width > trailing.Origin.X {
		t.Fatalf("title %v overlaps the actions' sides %v and %v", title, leading, trailing)
	}
	if leading.Size.Width < cancel.Size.Width || trailing.Size.Width < done.Size.Width || cancel.Origin.X < 0 || done.Origin.X < 0 {
		t.Fatalf("the actions %v and %v do not fit their sides %v and %v", cancel, done, leading, trailing)
	}
}

// TestBareDialogClipsInItsSurface checks that a bare dialog's surface clips its body itself, which the platform does inside its rim (driver.ViewStyle.ClipBox), with no view of its own between them, whatever corners and rim the app's Style gives it.
func TestBareDialogClipsInItsSurface(t *testing.T) {
	for _, style := range []core.Style{{}, {CornerRadius: 20, BorderWidth: 3}, {CornerRadii: core.Corners{TopLeft: 20, TopRight: 20}}} {
		app, _ := start(t, desktopEnv, func(*core.Scope) core.Node {
			return Dialog{Open: func() bool { return true }, Bare: true, Style: style, TestID: "dialog",
				Children: []core.Node{core.Text{Content: "Body", TestID: "body"}}}
		}, nsgotest.ManualFrames())
		dialog := app.Find("dialog")
		if !dialog.Style.Clip {
			t.Fatalf("%+v: the bare dialog's surface does not clip", style)
		}
		for v := app.Find("body").Parent; v != dialog; v = v.Parent {
			if v.Style.Clip {
				t.Fatalf("%+v: a view between the surface and its body clips", style)
			}
		}
	}
}

// TestDialogTextFuncsUpdateInPlace changes a dialog's and an alert dialog's title and description while they are open: the texts shown and what screen readers read follow on the same views, and the field inside keeps its focus and text.
func TestDialogTextFuncsUpdateInPlace(t *testing.T) {
	each(t, func(t *testing.T, e core.Environment) {
		var title, description, alert *core.Signal[string]
		app, _ := start(t, e, func(cx *core.Scope) core.Node {
			title, description = core.NewSignal(cx, "First title"), core.NewSignal(cx, "First description")
			alert = core.NewSignal(cx, "First alert")
			return core.View{Children: []core.Node{
				Dialog{Open: func() bool { return true }, TestID: "dialog", TitleFunc: title.Get, DescriptionFunc: description.Get,
					Children: []core.Node{Input{Label: "Name", TestID: "name"}}},
				AlertDialog{Open: func() bool { return true }, TestID: "alert", TitleFunc: alert.Get, Description: "Static"},
			}}
		})
		dialog, alert0 := app.Find("dialog"), app.Find("alert")
		if p := dialog.Props; p.Label != "First title" || p.Description != "First description" {
			t.Fatalf("dialog reads %q, %q", p.Label, p.Description)
		}
		if p := alert0.Props; p.Label != "First alert" || p.Description != "Static" {
			t.Fatalf("alert dialog reads %q, %q", p.Label, p.Description)
		}
		app.Find("First title")
		app.Type("name", "Ada")
		field := app.Find("name")
		app.Post(func() {
			title.Set("Second title")
			description.Set("Second description")
			alert.Set("Second alert")
		})
		app.Settle()
		app.Find("Second title")
		app.Find("Second description")
		app.Find("Second alert")
		if got := app.Find("dialog"); got.ID != dialog.ID || got.Props.Label != "Second title" || got.Props.Description != "Second description" {
			t.Fatalf("dialog %v reads %q, %q after the change, was %v", got.ID, got.Props.Label, got.Props.Description, dialog.ID)
		}
		if got := app.Find("alert"); got.ID != alert0.ID || got.Props.Label != "Second alert" {
			t.Fatalf("alert dialog %v reads %q after the change, was %v", got.ID, got.Props.Label, alert0.ID)
		}
		if got := app.Find("name"); got.ID != field.ID || got.Text != "Ada" || got.Focused != field.Focused {
			t.Fatalf("the field became %v %q focused %v, was %v %q focused %v", got.ID, got.Text, got.Focused, field.ID, field.Text, field.Focused)
		}
	})
}

// TestDialogClosesOnOneEscapeInItsField closes a dialog on one Escape typed in its focused field, as a cancel, as Escape anywhere else in it does (#3120).
func TestDialogClosesOnOneEscapeInItsField(t *testing.T) {
	var reason atomic.Value
	app, _ := start(t, desktopEnv, func(cx *core.Scope) core.Node {
		open := core.NewSignal(cx, true)
		return Dialog{TestID: "dialog", Title: "Rename file", Open: open.Get,
			OnOpenChange: func(v bool, r base.Reason) { reason.Store(r); open.Set(v) },
			Children:     []core.Node{Input{TestID: "name", Label: "Name", DefaultValue: "report.pdf"}}}
	})
	app.Focus("id:name")
	app.WaitUntil(5*time.Second, func() bool { return app.Find("id:name").Focused })
	app.Key("escape")
	app.WaitForGone("id:dialog", 5*time.Second)
	if r, _ := reason.Load().(base.Reason); r != base.ReasonCancel {
		t.Fatalf("the dialog closed with %v, want %v", r, base.ReasonCancel)
	}
}

// TestDialogOnCancel hears each try to close a dialog in both its forms, before OnOpenChange, and also while it stays open (#5969).
func TestDialogOnCancel(t *testing.T) {
	each(t, func(t *testing.T, e core.Environment) {
		for _, keep := range []bool{false, true} {
			tries := []struct {
				name   string
				try    func(app *nsgotest.App)
				reason base.Reason
			}{
				{"back", func(app *nsgotest.App) { app.Back() }, base.ReasonCancel},
				{"backdrop", func(app *nsgotest.App) { app.PressAt("id:dialog", core.Point{X: 20, Y: -20}) }, base.ReasonBackdropPress},
			}
			if e.Idiom == core.IdiomDesktop {
				tries[0].name, tries[0].try = "escape", func(app *nsgotest.App) { app.Key("escape") }
			} else if !keep { // a sheet its backdrop does not close has no swipe either
				tries = append(tries, struct {
					name   string
					try    func(app *nsgotest.App)
					reason base.Reason
				}{"swipe", func(app *nsgotest.App) { app.Pan("id:dialog", core.Point{Y: 60}, core.Point{Y: 200}) }, base.ReasonSwipe})
			}
			for _, try := range tries {
				t.Run(try.name+map[bool]string{true: ", kept open"}[keep], func(t *testing.T) {
					var log []string
					app, _ := start(t, e, func(cx *core.Scope) core.Node {
						open := core.NewSignal(cx, true)
						return Dialog{TestID: "dialog", Title: "Rename file", Open: open.Get, NoCloseOnEscape: keep, NoCloseOnBackdropPress: keep,
							OnCancel:     func() { log = append(log, "cancel") },
							OnOpenChange: func(v bool, r base.Reason) { log = append(log, r.String()); open.Set(v) },
							Children:     []core.Node{core.Text{Content: "A name everyone sees.", Style: core.Style{Height: core.Pt(200)}}}}
					})
					app.Advance(time.Second)
					try.try(app)
					app.Advance(time.Second)
					want := []string{"cancel", try.reason.String()}
					if keep {
						want = want[:1]
					}
					if !slices.Equal(log, want) || app.Exists("id:dialog") != keep {
						t.Fatalf("log = %q with the dialog there %v, want %q and %v", log, app.Exists("id:dialog"), want, keep)
					}
				})
			}
		}
	})
}

// An alert reports its role and message, focuses its default action, and runs one action however it is answered: Return on the focused default, Return on another action Tab reached, Escape, back or a press. Keys pressed as it goes run nothing more, and it focuses the default again as it opens again.
func TestAlertDialogRoleAndActions(t *testing.T) {
	each(t, func(t *testing.T, e core.Environment) {
		ways := []string{"escape", "back", "press"}
		// nsgotest presses the focused view on Return in a desktop or web environment, as those platforms do; on a phone Return is the default's through base.Sheet (TestReturnRunsTheDefaultActionOnce).
		if e.Idiom == core.IdiomDesktop {
			ways = append(ways, "return", "tab-return")
		}
		for _, how := range ways {
			t.Run(how, func(t *testing.T) {
				var calls []string
				var reason base.Reason
				var open *core.Signal[bool]
				closed := 0
				app, _ := start(t, e, func(cx *core.Scope) core.Node {
					open = core.NewSignal(cx, true)
					return AlertDialog{TestID: "alert", Title: "Delete the note?", Description: "This cannot be undone.",
						Open: open.Get, OnClose: func() { closed++ },
						OnOpenChange: func(v bool, r base.Reason) { calls = append(calls, "change"); reason = r; open.Set(v) },
						Actions: []AlertAction{
							{Text: "Cancel", Role: core.AlertCancel, TestID: "cancel", OnPress: func() { calls = append(calls, "cancel") }},
							{Text: "Delete", Role: core.AlertDestructive, Default: true, TestID: "delete", OnPress: func() { calls = append(calls, "delete") }},
						}}
				})
				alert := app.Find("role:alertdialog")
				if alert.Props.Label != "Delete the note?" || alert.Props.Description != "This cannot be undone." {
					t.Fatalf("alert accessibility = %+v", alert.Props)
				}
				// The default's AutoFocus focuses it on a phone too, for a hardware keyboard, as base.Button's does there.
				if !app.Find("id:delete").Focused {
					t.Fatal("the default action is not focused as the alert opens")
				}
				wantAction, wantReason := "delete", base.ReasonSelect
				switch how {
				case "return":
					app.Key("Return")
				case "tab-return":
					app.Key("Tab")
					if !app.Find("id:cancel").Focused {
						t.Fatal("Tab did not reach the cancel action")
					}
					app.Key("Return")
					wantAction = "cancel"
				case "escape":
					app.Key("Escape")
					wantAction, wantReason = "cancel", base.ReasonCancel
				case "back":
					app.Back()
					wantAction, wantReason = "cancel", base.ReasonCancel
				case "press":
					app.Press("id:delete")
				}
				// Keys pressed while it goes cannot run an action again, even on a focused action.
				app.Key("Return")
				app.Key("Escape")
				app.Key("Return")
				if !slices.Equal(calls, []string{wantAction, "change"}) || reason != wantReason {
					t.Fatalf("calls %v, reason %v; want [%s change], %v", calls, reason, wantAction, wantReason)
				}
				app.Advance(time.Second)
				app.WaitForGone("id:alert", time.Second)
				if closed != 1 {
					t.Fatalf("OnClose ran %d times", closed)
				}
				app.Post(func() { open.Set(true) })
				app.WaitFor("id:delete", time.Second)
				if !app.Find("id:delete").Focused {
					t.Fatal("the default action is not focused as the alert opens again")
				}
			})
		}
	})
}

func TestAlertDialogWithoutActionMarkers(t *testing.T) {
	each(t, func(t *testing.T, e core.Environment) {
		pressed, changed := 0, 0
		var reason base.Reason
		app, _ := start(t, e, func(cx *core.Scope) core.Node {
			open := core.NewSignal(cx, true)
			return AlertDialog{TestID: "alert", Open: open.Get, OnOpenChange: func(v bool, r base.Reason) {
				changed++
				reason = r
				open.Set(v)
			}, Actions: []AlertAction{{Text: "Action", TestID: "action", OnPress: func() { pressed++ }}}}
		})
		if !app.Exists("role:alertdialog") {
			t.Fatal("unmarked alert lost its alert dialog role")
		}
		app.Key("Return")
		if pressed != 0 || changed != 0 {
			t.Fatalf("unmarked action ran on Return: pressed %d, changed %d", pressed, changed)
		}
		app.Key("Escape")
		if pressed != 0 || changed != 1 || reason != base.ReasonCancel {
			t.Fatalf("unmarked cancel: pressed %d, changed %d, reason %v", pressed, changed, reason)
		}
	})
}

// On a touch screen a Dialog is a base.Sheet, which keeps its role and description, runs OnConfirm on a hardware keyboard's Return and reports OnClose once it has gone.
func TestDialogPreservesAlertRoleOnTouch(t *testing.T) {
	var log []string
	app, _ := start(t, phoneEnv, func(cx *core.Scope) core.Node {
		open := core.NewSignal(cx, true)
		return Dialog{Open: open.Get, OnOpenChange: func(v bool, r base.Reason) { log = append(log, r.String()); open.Set(v) },
			OnConfirm: func() { log = append(log, "confirm") }, OnClose: func() { log = append(log, "closed") },
			Role: core.RoleAlertDialog, Title: "Confirm", Description: "Choose an action", TestID: "dialog"}
	})
	if got := app.Find("role:alertdialog").Props.Description; got != "Choose an action" {
		t.Fatalf("sheet description %q", got)
	}
	app.Key("Return")
	app.Advance(time.Second)
	app.WaitForGone("id:dialog", time.Second)
	if want := []string{"confirm", base.ReasonSelect.String(), "closed"}; !slices.Equal(log, want) {
		t.Fatalf("log = %q, want %q", log, want)
	}
}

func TestDialogTouchOptions(t *testing.T) {
	app, _ := start(t, phoneEnv, func(*core.Scope) core.Node {
		return Dialog{Open: func() bool { return true }, Bare: true, NoGrabber: true,
			ContentStyle: core.Style{Padding: core.All(24), Gap: 3}, Title: "Title", TestID: "dialog",
			Children: []core.Node{core.Text{Content: "Body", TestID: "body"}}}
	})
	dialog := app.Find("dialog")
	for _, v := range views(dialog) {
		if v.Frame.Size.Width == 36 && v.Frame.Size.Height == 5 {
			t.Fatal("bare touch dialog kept the default grabber")
		}
	}
	body := app.Find("body")
	if body.Parent == nil || body.Frame.Origin.X != 0 {
		t.Fatalf("bare touch dialog unexpectedly padded content: frame=%+v parent=%+v", body.Frame, body.Parent)
	}

	app, _ = start(t, phoneEnv, func(*core.Scope) core.Node {
		return Dialog{Open: func() bool { return true }, NoGrabber: true,
			ContentStyle: core.Style{Padding: core.All(24), Gap: 3}, Title: "Title", TestID: "dialog",
			Children: []core.Node{core.Text{Content: "Body", TestID: "body"}}}
	})
	body = app.Find("body")
	if in := app.Find("dialog").Bounds(); body.Bounds().Origin.X != in.Origin.X+24 || body.Bounds().Origin.Y < in.Origin.Y+24 {
		t.Fatalf("touch content style = body bounds %+v in %+v, want 24pt inset", body.Bounds(), in)
	}
}

// A default action that closes the alert itself still reports the close, once.
func TestAlertDefaultMayUpdateOpenItself(t *testing.T) {
	each(t, func(t *testing.T, e core.Environment) {
		if e.Idiom != core.IdiomDesktop {
			return // Return presses the focused default only where nsgotest presses focused views (TestAlertDialogRoleAndActions).
		}
		var calls []string
		app, _ := start(t, e, func(cx *core.Scope) core.Node {
			open := core.NewSignal(cx, true)
			return AlertDialog{Open: open.Get, OnOpenChange: func(v bool, r base.Reason) {
				if r != base.ReasonSelect {
					t.Errorf("close reason %v", r)
				}
				calls = append(calls, "change")
				open.Set(v)
			}, Actions: []AlertAction{{Text: "Done", Default: true, OnPress: func() {
				calls = append(calls, "action")
				open.Set(false)
			}}}}
		})
		app.Key("Return")
		app.Key("Return")
		if !slices.Equal(calls, []string{"action", "change"}) {
			t.Fatalf("calls %v", calls)
		}
	})
}

// An alert whose app keeps Open true still closes once an action ran, and runs no other action as it goes.
func TestAlertClosesItselfOnceAnswered(t *testing.T) {
	each(t, func(t *testing.T, e core.Environment) {
		var calls []string
		app, _ := start(t, e, func(cx *core.Scope) core.Node {
			return AlertDialog{TestID: "alert", Open: func() bool { return true }, Actions: []AlertAction{
				{Text: "Cancel", Role: core.AlertCancel, TestID: "cancel", OnPress: func() { calls = append(calls, "cancel") }},
				{Text: "Delete", Default: true, TestID: "delete", OnPress: func() { calls = append(calls, "delete") }},
			}}
		})
		app.Press("id:delete")
		app.Key("Escape")
		app.Key("Return")
		app.Advance(time.Second)
		app.WaitForGone("id:alert", time.Second)
		if !slices.Equal(calls, []string{"delete"}) {
			t.Fatalf("calls %v, want [delete]", calls)
		}
	})
}

// TestDialogStyleFunc follows appearance and app signals on both panels, keeping the open dialog and its content instead of rebuilding either.
func TestDialogStyleFunc(t *testing.T) {
	for _, form := range []string{"dialog", "bare", "alert"} {
		t.Run(form, func(t *testing.T) {
			each(t, func(t *testing.T, e core.Environment) {
				e.ReduceMotion = true
				var open, custom *core.Signal[bool]
				builds := 0
				static := core.Style{Background: core.RGB(0x123456), BorderWidth: 2}
				app, _ := start(t, e, func(cx *core.Scope) core.Node {
					open, custom = core.NewSignal(cx, true), core.NewSignal(cx, true)
					colors := ColorsOf(cx)
					style := func() core.Style {
						if !custom.Get() {
							return core.Style{}
						}
						return core.Style{Background: colors.Surface(), BorderColor: colors.Text(), BorderWidth: 3}
					}
					content := core.Func(func(*core.Scope) core.Node {
						builds++
						return core.Text{Content: "Kept content", TestID: "content"}
					})
					if form == "alert" {
						return AlertDialog{TestID: "panel", Open: open.Get, Title: "Confirm", Style: static, StyleFunc: style}
					}
					return Dialog{TestID: "panel", Open: open.Get, Bare: form == "bare", Style: static, StyleFunc: style,
						Children: []core.Node{content}}
				})
				check := func(dynamic bool) {
					t.Helper()
					s := app.Find("panel").Style
					background, width := static.Background, static.BorderWidth
					if dynamic {
						palette := core.DefaultTheme().Light
						if e.Dark {
							palette = core.DefaultTheme().Dark
						}
						background, width = palette.Surface, 3
						if s.BorderColor != palette.Text {
							t.Fatalf("border = %v, want %v", s.BorderColor, palette.Text)
						}
					}
					if s.Background != background || s.BorderWidth != width {
						t.Fatalf("panel = background %v, border %v; want %v, %v", s.Background, s.BorderWidth, background, width)
					}
				}
				check(true)
				id := app.Find("panel").ID
				e.Dark = !e.Dark
				app.SetEnvironment(e)
				check(true)
				if app.Find("panel").ID != id || form != "alert" && builds != 1 {
					t.Fatal("restyling rebuilt the dialog or its content")
				}
				app.Post(func() { custom.Set(false) })
				app.Settle()
				check(false)
				app.Post(func() { open.Set(false) })
				app.WaitForGone("panel", time.Second)
				app.Post(func() { custom.Set(true); open.Set(true) })
				app.Settle()
				check(true)
			})
		})
	}
}

// TestDialogBackdrop dims dark desktop dialogs more strongly than light ones, follows appearance changes in place, and lets BackdropStyle and BackdropStyleFunc override the backdrop on both presentations.
func TestDialogBackdrop(t *testing.T) {
	t.Run("default-follows-appearance", func(t *testing.T) {
		e := desktopEnv
		e.ReduceMotion = true
		builds := 0
		app, _ := start(t, e, func(*core.Scope) core.Node {
			return core.View{Children: []core.Node{
				Dialog{TestID: "dialog", Open: func() bool { return true }, Title: "Welcome",
					Children: []core.Node{core.Func(func(*core.Scope) core.Node {
						builds++
						return core.Text{Content: "Body"}
					})}},
				AlertDialog{TestID: "alert", Open: func() bool { return true }, Title: "Confirm"},
			}}
		})
		backdrop := func(id string) *nsgotest.View {
			t.Helper()
			p := app.Find(id).Parent
			if p == nil || len(p.Children) == 0 {
				t.Fatalf("%s has no backdrop sibling", id)
			}
			return p.Children[0]
		}
		dialogID := app.Find("dialog").ID
		bg0 := backdrop("dialog")
		if bg0.Style.Background != Black(0.18) {
			t.Fatalf("light desktop dialog backdrop = %v, want %v", bg0.Style.Background, Black(0.18))
		}
		if got := backdrop("alert").Style.Background; got != Black(0.18) {
			t.Fatalf("light desktop alert backdrop = %v, want %v", got, Black(0.18))
		}

		e.Dark = true
		app.SetEnvironment(e)
		bgDark := backdrop("dialog")
		if bgDark.Style.Background != Black(0.5) {
			t.Fatalf("dark desktop dialog backdrop = %v, want %v", bgDark.Style.Background, Black(0.5))
		}
		if got := backdrop("alert").Style.Background; got != Black(0.5) {
			t.Fatalf("dark desktop alert backdrop = %v, want %v", got, Black(0.5))
		}
		if app.Find("dialog").ID != dialogID || bgDark.ID != bg0.ID || builds != 1 {
			t.Fatalf("appearance change rebuilt the dialog or backdrop: dialog %v->%v backdrop %v->%v builds=%d", dialogID, app.Find("dialog").ID, bg0.ID, bgDark.ID, builds)
		}

		e.Dark = false
		app.SetEnvironment(e)
		if got := backdrop("dialog").Style.Background; got != Black(0.18) {
			t.Fatalf("light desktop dialog backdrop after switch back = %v, want %v", got, Black(0.18))
		}
	})

	t.Run("overrides", func(t *testing.T) {
		each(t, func(t *testing.T, e core.Environment) {
			e.ReduceMotion = true
			var custom *core.Signal[bool]
			builds := 0
			static := core.Style{Background: Black(0.75)}
			app, _ := start(t, e, func(cx *core.Scope) core.Node {
				custom = core.NewSignal(cx, true)
				colors := ColorsOf(cx)
				return Dialog{TestID: "dialog", Open: func() bool { return true }, Title: "Custom",
					BackdropStyle: static,
					BackdropStyleFunc: func() core.Style {
						if !custom.Get() {
							return core.Style{}
						}
						return core.Style{Background: Alpha(colors.Text(), 0.25)}
					},
					Children: []core.Node{core.Func(func(*core.Scope) core.Node {
						builds++
						return core.Text{Content: "Body"}
					})}}
			})
			backdrop := func() *nsgotest.View {
				t.Helper()
				return app.Find("dialog").Parent.Children[0]
			}
			check := func(dynamic bool) {
				t.Helper()
				want := static.Background
				if dynamic {
					palette := core.DefaultTheme().Light
					if e.Dark {
						palette = core.DefaultTheme().Dark
					}
					want = Alpha(palette.Text, 0.25)
				}
				if got := backdrop().Style.Background; got != want {
					t.Fatalf("backdrop = %v, want %v", got, want)
				}
			}
			check(true)
			id, bgID := app.Find("dialog").ID, backdrop().ID
			e.Dark = !e.Dark
			app.SetEnvironment(e)
			check(true)
			if app.Find("dialog").ID != id || backdrop().ID != bgID || builds != 1 {
				t.Fatal("restyle rebuilt the dialog or its backdrop")
			}
			app.Post(func() { custom.Set(false) })
			app.Settle()
			check(false)
		})
	})

	t.Run("keeps-default-scrim-when-background-unset", func(t *testing.T) {
		e := desktopEnv
		e.Dark = true
		e.ReduceMotion = true
		app, _ := start(t, e, func(*core.Scope) core.Node {
			return Dialog{TestID: "dialog", Open: func() bool { return true },
				BackdropStyle: core.Style{BackdropFilters: []core.Filter{core.Blur(4)}},
				Children:      []core.Node{core.Text{Content: "Body"}}}
		})
		bg := app.Find("dialog").Parent.Children[0]
		if bg.Style.Background != Black(0.5) {
			t.Fatalf("backdrop background = %v, want %v", bg.Style.Background, Black(0.5))
		}
		if bg.Style.Effects == nil || len(bg.Style.Effects.BackdropFilters) != 1 {
			t.Fatalf("backdrop filters = %+v, want blur", bg.Style.Effects)
		}
	})

	t.Run("transparent-override", func(t *testing.T) {
		e := desktopEnv
		e.Dark = true
		e.ReduceMotion = true
		app, _ := start(t, e, func(*core.Scope) core.Node {
			return Dialog{TestID: "dialog", Open: func() bool { return true },
				BackdropStyle: core.Style{Background: core.Transparent},
				Children:      []core.Node{core.Text{Content: "Body"}}}
		})
		bg := app.Find("dialog").Parent.Children[0]
		if bg.Style.Background != core.Transparent {
			t.Fatalf("backdrop background = %v, want transparent", bg.Style.Background)
		}
	})
}

// TestDialogCompactFocus checks that a compact ui.Dialog is a sheet and follows base.Sheet's desktop focus rules, including NoAutoFocus.
func TestDialogCompactFocus(t *testing.T) {
	for _, c := range []struct {
		name string
		no   bool
		want string
	}{{"first control", false, "first"}, {"NoAutoFocus", true, "outside"}} {
		t.Run(c.name, func(t *testing.T) {
			var open *core.Signal[bool]
			row := core.Style{Width: core.Pt(120), Height: core.Pt(30)}
			app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
				cx.SetTheme(core.DefaultTheme())
				SetAdapt(cx, Adapt{Compact: CompactOn})
				open = core.NewSignal(cx, false)
				return core.View{Children: []core.Node{
					core.Input{AutoFocus: true, TestID: "outside", Style: row},
					Dialog{Open: open.Get, NoAutoFocus: c.no, NoGrabber: true, Title: "Edit", TestID: "dialog",
						Children: []core.Node{Button{Text: "First", TestID: "first", Style: row}},
						Footer:   []core.Node{Button{Text: "Cancel", TestID: "cancel", OnPress: func() { open.Set(false) }}}},
				}}
			}, nsgotest.Size(500, 700), nsgotest.Environment(core.Environment{OS: core.OSMacOS, Idiom: core.IdiomDesktop, Locale: "en-US"}))
			if !app.Find("id:outside").Focused {
				t.Fatal("the page control has no focus to begin with")
			}
			app.Post(func() { open.Set(true) })
			app.Advance(300 * time.Millisecond)
			if !app.Find("id:" + c.want).Focused {
				t.Fatalf("%s has no focus", c.want)
			}
		})
	}
}

func TestDialogSheetRespondsToKeyboardHeight(t *testing.T) {
	cases := []struct {
		name  string
		env   core.Environment
		adapt Adapt
	}{
		{
			name:  "compact-on-desktop",
			env:   core.Environment{OS: core.OSMacOS, Idiom: core.IdiomDesktop, Locale: "en-US", SafeArea: core.Edges{Top: 47, Bottom: 34}},
			adapt: Adapt{Compact: CompactOn},
		},
		{
			name:  "compact-auto-phone",
			env:   core.Environment{OS: core.OSIOS, Idiom: core.IdiomPhone, Locale: "en-US", SafeArea: core.Edges{Top: 47, Bottom: 34}},
			adapt: Adapt{Touch: TouchAuto, Compact: CompactAuto},
		},
	}

	for _, tc := range cases {
		t.Run(tc.name+"/lifts-avoids-double-safe-area-and-dismisses", func(t *testing.T) {
			var open *core.Signal[bool]
			app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
				cx.SetTheme(core.DefaultTheme())
				SetAdapt(cx, tc.adapt)
				open = core.NewSignal(cx, true)
				return Dialog{
					Open:         open.Get,
					OnOpenChange: func(v bool, _ base.Reason) { open.Set(v) },
					Title:        "Edit note",
					TestID:       "dialog",
					Children:     []core.Node{Input{AutoFocus: true, TestID: "input", Label: "Note"}},
					Footer:       []core.Node{Button{Text: "Cancel", TestID: "cancel", OnPress: func() { open.Set(false) }}},
				}
			}, nsgotest.Size(390, 844), nsgotest.Environment(tc.env), nsgotest.ManualFrames())

			app.Advance(300 * time.Millisecond)
			panel := app.Find("dialog").Bounds()
			cancel := app.Find("cancel").Bounds()
			if got := panel.Origin.Y + panel.Size.Height; got != 844 {
				t.Fatalf("initial sheet bottom = %v, want 844", got)
			}
			// sheetContent pads 16pt + SafeArea.Bottom (34pt) below the footer when keyboard is hidden.
			if below := panel.Origin.Y + panel.Size.Height - (cancel.Origin.Y + cancel.Size.Height); below != 34+16 {
				t.Fatalf("space below footer without keyboard = %v, want %v", below, 34+16)
			}

			e := tc.env
			e.KeyboardHeight = 300
			app.SetEnvironment(e)

			panel = app.Find("dialog").Bounds()
			cancel = app.Find("cancel").Bounds()
			if got := panel.Origin.Y + panel.Size.Height; got != 544 {
				t.Fatalf("raised sheet bottom = %v, want 544", got)
			}
			if below := panel.Origin.Y + panel.Size.Height - (cancel.Origin.Y + cancel.Size.Height); below != 16 {
				t.Fatalf("space below footer with keyboard = %v, want 16 (no SafeArea.Bottom duplication)", below)
			}
			if !app.Find("input").Focused {
				t.Fatal("input inside compact dialog lost focus when keyboard rose")
			}

			app.Press("cancel")
			if app.Find("input").Focused {
				t.Fatal("closing compact dialog did not dismiss keyboard focus")
			}
			app.Advance(250 * time.Millisecond)
			app.WaitForGone("dialog", time.Second)
		})

		t.Run(tc.name+"/constrains-max-height", func(t *testing.T) {
			e := tc.env
			e.KeyboardHeight = 300
			app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
				cx.SetTheme(core.DefaultTheme())
				SetAdapt(cx, tc.adapt)
				return Dialog{
					Open:     func() bool { return true },
					Title:    "Tall dialog",
					TestID:   "dialog",
					Style:    core.Style{Height: core.Pt(600)},
					Children: []core.Node{core.Text{Content: "Body"}},
				}
			}, nsgotest.Size(390, 844), nsgotest.Environment(e))

			f := app.Find("dialog").Frame
			if f.Origin.Y != 47 || f.Size.Height != 497 || f.Origin.Y+f.Size.Height != 544 {
				t.Fatalf("tall compact dialog frame = %+v, want origin.y=47 height=497 bottom=544", f)
			}
		})
	}

	t.Run("command-dialog-compact-height-and-dismiss", func(t *testing.T) {
		e := phoneEnv
		e.SafeArea = core.Edges{Top: 47, Bottom: 34}
		e.KeyboardHeight = 450
		var open *core.Signal[bool]
		app, _ := start(t, e, func(cx *core.Scope) core.Node {
			open = core.NewSignal(cx, true)
			return CommandDialog{
				Open:         open.Get,
				OnOpenChange: func(v bool, _ base.Reason) { open.Set(v) },
				TestID:       "palette",
				Command: Command{
					Items: func() []base.CommandItem {
						return []base.CommandItem{{ID: "a", Label: "Alpha"}}
					},
				},
			}
		}, nsgotest.ManualFrames())
		app.Advance(300 * time.Millisecond)
		f := app.Find("palette").Frame
		// 844 - 47 - 450 = 347 < Command's default 440pt height.
		if f.Origin.Y != 47 || f.Size.Height != 347 || f.Origin.Y+f.Size.Height != 394 {
			t.Fatalf("compact command dialog frame = %+v, want origin.y=47 height=347 bottom=394", f)
		}
		if !app.Find("role:textbox").Focused {
			t.Fatal("command dialog searchbox is not focused")
		}
		app.Key("escape")
		if app.Find("role:textbox").Focused {
			t.Fatal("closing compact command dialog did not dismiss keyboard focus")
		}
		app.Advance(250 * time.Millisecond)
		app.WaitForGone("palette", time.Second)
	})

	t.Run("does-not-dismiss-when-keyboard-hidden", func(t *testing.T) {
		e := phoneEnv
		e.ReduceMotion = true
		var open *core.Signal[bool]
		app, _ := start(t, e, func(cx *core.Scope) core.Node {
			open = core.NewSignal(cx, false)
			return core.View{Children: []core.Node{
				Input{AutoFocus: true, TestID: "outside", Label: "Outside"},
				Dialog{
					Open:         open.Get,
					OnOpenChange: func(v bool, _ base.Reason) { open.Set(v) },
					Title:        "Info",
					TestID:       "dialog",
					Children:     []core.Node{core.Text{Content: "Details"}},
				},
			}}
		})
		if !app.Find("id:outside").Focused {
			t.Fatal("outside input not focused")
		}
		app.Post(func() { open.Set(true) })
		app.WaitFor("id:dialog", time.Second)
		app.Key("escape")
		app.WaitForGone("id:dialog", time.Second)
		if !app.Find("id:outside").Focused {
			t.Fatal("closing compact dialog with KeyboardHeight == 0 unexpectedly dismissed keyboard focus")
		}
	})
}

// scrollers are the scroll views from v down that the user can scroll.
func scrollers(v *nsgotest.View) []*nsgotest.View {
	return slices.DeleteFunc(views(v), func(v *nsgotest.View) bool { return v.Kind != nsgotest.KindScroll || v.Scroll.Behavior.NoScroll })
}

// inside reports whether v shows whole within box.
func inside(box core.Bounds, v *nsgotest.View) bool {
	b := v.Bounds()
	return b.Origin.X >= box.Origin.X && b.Origin.Y >= box.Origin.Y &&
		b.Origin.X+b.Size.Width <= box.Origin.X+box.Size.Width && b.Origin.Y+b.Size.Height <= box.Origin.Y+box.Size.Height
}

// TestDialogTallContentScrolls opens dialogs taller than the window on every presentation: the title and the footer stay inside the panel and what is between them scrolls there, in reach of its last row and of the keyboard's focus (#5958).
func TestDialogTallContentScrolls(t *testing.T) {
	each(t, func(t *testing.T, e core.Environment) {
		e.ReduceMotion = true
		window := core.Points(760)
		if e.Idiom != core.IdiomDesktop {
			window = 844
		}
		rows := func(last core.Node) []core.Node {
			var out []core.Node
			for i := range 40 {
				out = append(out, FormRow{Title: "Row " + strconv.Itoa(i)})
			}
			return append(out, last)
		}
		for _, c := range []struct {
			name   string
			dialog Dialog
		}{
			{"rows", Dialog{Children: rows(Input{Label: "Last", TestID: "last"})}},
			{"message", Dialog{Description: strings.Repeat("A long message to read. ", 400), Children: []core.Node{Input{Label: "Last", TestID: "last"}}}},
			{"growing", Dialog{Children: []core.Node{core.View{Style: core.Style{FlexGrow: 1}, Children: rows(Input{Label: "Last", TestID: "last"})}}}},
		} {
			t.Run(c.name, func(t *testing.T) {
				confirmed := false
				d := c.dialog
				d.TestID, d.Title, d.Open = "dialog", "Title", func() bool { return true }
				d.Footer = []core.Node{Button{Text: "OK", TestID: "ok", OnPress: func() { confirmed = true }}}
				app, _ := start(t, e, func(*core.Scope) core.Node { return d })
				panel := app.Find("dialog")
				box := panel.Bounds()
				if box.Origin.Y < 0 || box.Origin.Y+box.Size.Height > window {
					t.Fatalf("the panel %v leaves the window", box)
				}
				title, ok := app.Find("role:header"), app.Find("id:ok")
				if !inside(box, title) || !inside(box, ok) {
					t.Fatalf("title %v and OK %v are not inside the panel %v", title.Bounds(), ok.Bounds(), box)
				}
				all := scrollers(panel)
				if len(all) != 1 {
					t.Fatalf("%d scroll views, want 1", len(all))
				}
				view := all[0].Bounds()
				if view.Origin.X != box.Origin.X+panel.Style.BorderWidth || view.Size.Width != box.Size.Width-2*panel.Style.BorderWidth {
					t.Fatalf("the scroll view %v is not as wide as the panel %v", view, box)
				}
				if title := title.Bounds(); view.Origin.Y < title.Origin.Y+title.Size.Height || view.Origin.Y+view.Size.Height > ok.Bounds().Origin.Y {
					t.Fatalf("the scroll view %v is not between the title %v and OK %v", view, title, ok.Bounds())
				}
				if last := app.Find("id:last"); inside(view, last) {
					t.Fatalf("the last row %v already shows in %v", last.Bounds(), view)
				}
				if e.Idiom == core.IdiomDesktop {
					for range 3 {
						if app.Key("Tab"); app.Find("id:last").Focused {
							break
						}
					}
				} else {
					app.ScrollIntoView("id:last")
				}
				app.Settle()
				if last := app.Find("id:last"); !inside(view, last) {
					t.Fatalf("the last row %v does not show in %v once reached", last.Bounds(), view)
				}
				if app.Find("role:header").Bounds() != title.Bounds() || app.Find("id:ok").Bounds() != ok.Bounds() {
					t.Fatal("scrolling moved the title or OK")
				}
				app.Press("id:ok")
				if !confirmed {
					t.Fatal("OK did not take its press")
				}
			})
		}
	})
}

// TestAlertDialogLongMessageScrolls keeps an alert's actions in reach under a message taller than the window.
func TestAlertDialogLongMessageScrolls(t *testing.T) {
	each(t, func(t *testing.T, e core.Environment) {
		app, _ := start(t, e, func(*core.Scope) core.Node {
			return AlertDialog{TestID: "alert", Open: func() bool { return true }, Title: "Failed", Description: strings.Repeat("What went wrong. ", 600),
				Actions: []AlertAction{{Text: "Close", TestID: "close"}}}
		})
		app.FastForward(time.Second)
		alert := app.Find("alert")
		if !inside(alert.Bounds(), app.Find("id:close")) || len(scrollers(alert)) != 1 {
			t.Fatalf("close %v in the alert %v with %d scroll views", app.Find("id:close").Bounds(), alert.Bounds(), len(scrollers(alert)))
		}
	})
}

// TestDialogKeepsOneScroller leaves content that scrolls itself to do so in the room left, however deep it sits, with nothing else to scroll around it.
func TestDialogKeepsOneScroller(t *testing.T) {
	text := func(i int) core.Node {
		return core.View{Style: core.Style{Height: core.Pt(30)}, Children: []core.Node{core.Text{Content: "Row " + strconv.Itoa(i)}}}
	}
	var rows []core.Node
	for i := range 100 {
		rows = append(rows, text(i))
	}
	scroll := core.Scroll{TestID: "own", Children: rows}
	list := core.List{TestID: "own", Count: func() int { return 100 }, EstimatedSize: 30, Row: func(_ *core.Scope, r core.ListRow) core.Node { return text(0) }}
	each(t, func(t *testing.T, e core.Environment) {
		for name, children := range map[string][]core.Node{
			"scroll":  {scroll},
			"list":    {list},
			"growing": {core.Scroll{TestID: "own", Style: FillRest, Children: rows}},
			"wrapped": {Input{Label: "Search"}, core.View{Style: core.Style{Gap: 8}, Children: []core.Node{core.Text{Content: "Results"}, scroll}}},
		} {
			t.Run(name, func(t *testing.T) {
				app, _ := start(t, e, func(*core.Scope) core.Node {
					return Dialog{TestID: "dialog", Title: "Title", Open: func() bool { return true }, Children: children, Footer: []core.Node{Button{Text: "OK", TestID: "ok"}}}
				})
				app.FastForward(time.Second)
				panel, own := app.Find("dialog"), app.Find("id:own")
				all := scrollers(panel)
				if len(all) != 1 || all[0].ID != own.ID {
					t.Fatalf("%d scroll views, want the content's own alone", len(all))
				}
				if own.Frame.Size.Height >= own.Content.Height || own.Frame.Size.Height < 100 {
					t.Fatalf("the content's scroll view is %v tall over %v", own.Frame.Size.Height, own.Content.Height)
				}
				if ok := app.Find("id:ok"); !inside(panel.Bounds(), own) || !inside(panel.Bounds(), ok) {
					t.Fatalf("content %v and OK %v are not inside the panel %v", own.Bounds(), ok.Bounds(), panel.Bounds())
				}
			})
		}
	})
}

// TestDialogThatFitsKeepsItsLayout lays dialogs that fit out beside Bare ones whose content is arranged as a dialog's is without its scroll view: every part stands at the same place, and nothing scrolls.
func TestDialogThatFitsKeepsItsLayout(t *testing.T) {
	box := func(id string, s core.Style) core.Node { return core.View{TestID: id, Style: s} }
	hidden := core.Show{When: func() bool { return false }, Then: func(*core.Scope) core.Node { return box("hidden", core.Style{Height: core.Pt(50)}) }}
	field := Input{TestID: "a", Label: "Name"}
	short, wide := box("b", core.Style{Height: core.Pt(40)}), core.View{Style: core.Style{Direction: core.Row}, Children: []core.Node{box("b", core.Style{Width: core.Pct(50), Height: core.Pt(25)})}}
	tall := core.Style{Height: core.Pt(500)}
	footer := []core.Node{Button{Text: "Cancel", TestID: "cancel"}, Button{Text: "OK", TestID: "ok"}}
	for name, d := range map[string]Dialog{
		"form":              {Title: "Title", Description: "Description", Children: []core.Node{field, short}, Footer: footer},
		"no description":    {Title: "Title", Children: []core.Node{field, short}, Footer: footer},
		"no title":          {Description: "Description", Children: []core.Node{field, wide}, Footer: footer},
		"children only":     {Children: []core.Node{field, short}},
		"no footer":         {Title: "Title", Children: []core.Node{field, short}},
		"no head":           {Children: []core.Node{field, wide}, Footer: footer},
		"no children":       {Title: "Title", Description: "Description", Footer: footer},
		"title alone":       {Title: "Title", Footer: footer},
		"hidden children":   {Title: "Title", Children: []core.Node{hidden}, Footer: footer},
		"hidden, no footer": {Title: "Title", Children: []core.Node{hidden}},
		"hidden, described": {Title: "Title", Description: "Description", Children: []core.Node{hidden}, Footer: footer},
		"tall":              {Title: "Title", Children: []core.Node{field, short}, Footer: footer, Style: tall, ContentStyle: tall},
		"tall, growing":     {Title: "Title", Children: []core.Node{field, box("b", core.Style{FlexGrow: 1})}, Footer: footer, Style: tall, ContentStyle: tall},
		"tall, growing two": {Children: []core.Node{box("a", core.Style{FlexGrow: 1}), box("b", core.Style{FlexGrow: 2, FlexBasis: core.Pt(0)})}, Footer: footer, Style: tall, ContentStyle: tall},
		"tall, spacer":      {Title: "Title", Children: []core.Node{field, core.Spacer(), short}, Footer: footer, Style: tall, ContentStyle: tall},
		"tall, percentage":  {Children: []core.Node{box("b", core.Style{Height: core.Pct(100)})}, Style: tall, ContentStyle: tall},
		"at least":          {Title: "Title", Children: []core.Node{short}, Footer: footer, Style: core.Style{MinHeight: core.Pt(300)}, ContentStyle: core.Style{MinHeight: core.Pt(300)}},
		"padding and gap":   {Title: "Title", Children: []core.Node{field, short}, Style: core.Style{Padding: core.Edges{Top: 5, Right: 7, Bottom: 9, Left: 30}, Gap: 3}, ContentStyle: core.Style{Padding: core.Edges{Top: 5, Right: 7, Bottom: 9, Left: 30}, Gap: 3}},
		"row gap":           {Title: "Title", Children: []core.Node{field, short}, Footer: footer, Style: core.Style{RowGap: 30}, ContentStyle: core.Style{RowGap: 30}},
		"centered":          {Title: "Title", Description: "Description", Children: []core.Node{box("b", core.Style{Width: core.Pt(60), Height: core.Pt(20)})}, Footer: footer, Style: core.Style{AlignItems: core.AlignCenter}, ContentStyle: core.Style{AlignItems: core.AlignCenter}},
		"row":               {Children: []core.Node{box("a", core.Style{Width: core.Pt(80), Height: core.Pt(200)}), box("b", core.Style{FlexGrow: 1})}, Style: core.Style{Direction: core.Row}, ContentStyle: core.Style{Direction: core.Row}},
		"absolute":          {Children: []core.Node{short, box("a", core.Style{Position: core.Absolute, Top: core.Pt(4), Right: core.Pt(4), Width: core.Pt(20), Height: core.Pt(20)})}},
	} {
		t.Run(name, func(t *testing.T) {
			each(t, func(t *testing.T, e core.Environment) {
				e.ReduceMotion = true
				e.SafeArea = core.Edges{Bottom: 34}
				compact := e.Idiom != core.IdiomDesktop
				d.Open, d.TestID = func() bool { return true }, "dialog"
				plain := Dialog{Open: d.Open, TestID: d.TestID, Bare: true, Style: core.Style{Width: core.Pt(440), Padding: core.All(20), Gap: 12}.Merge(d.Style)}
				var body, head []core.Node
				if d.Title != "" {
					head = append(head, core.Text{Content: d.Title, Role: core.RoleHeader, Style: TypeTitle})
				}
				if d.Description != "" {
					head = append(head, core.Text{Content: d.Description, Style: TypeBody})
				}
				if len(head) > 0 {
					body = append(body, core.View{Style: core.Style{Gap: 4}, Children: head})
				}
				body = append(body, d.Children...)
				if len(d.Footer) > 0 {
					s := core.Style{Direction: core.Row, Wrap: core.Wrap, JustifyContent: core.JustifyEnd, Gap: 8, Margin: core.Edges{Top: 8}}
					if compact {
						s = core.Style{Direction: core.ColumnReverse, Gap: 8, Margin: core.Edges{Top: 8}}
					}
					body = append(body, core.View{Style: s, Children: d.Footer})
				}
				plain.Children = body
				if compact {
					d.NoGrabber = true
					d.Style = core.Style{}
					plain.Style = core.Style{}
					plain.Children = []core.Node{core.View{Style: core.Style{Padding: core.All(16), PaddingEnv: core.EnvEdges{Bottom: core.EnvSafeArea}, Gap: 12, FlexShrink: core.Shrink(1)}.Merge(d.ContentStyle), Children: body}}
				}
				measure := func(d Dialog) (map[string]core.Bounds, *nsgotest.App) {
					app, _ := start(t, e, func(*core.Scope) core.Node { return d })
					at := map[string]core.Bounds{}
					for _, id := range []string{"id:dialog", "role:header", "text:Description", "id:a", "id:b", "id:cancel", "id:ok"} {
						if app.Exists(id) {
							at[id] = app.Find(id).Bounds()
						}
					}
					return at, app
				}
				want, _ := measure(plain)
				got, app := measure(d)
				if !maps.Equal(got, want) {
					t.Fatalf("laid out as\n%v, want\n%v", got, want)
				}
				if n := len(scrollers(app.Find("dialog"))); n != 0 {
					t.Fatalf("%d scroll views the user can scroll, want none", n)
				}
			})
		})
	}
}

// TestDialogEmptyDescription lays a dialog out as one without a description while its DescriptionFunc gives nothing, and as one with that text while it gives some, though it stays open between the two.
func TestDialogEmptyDescription(t *testing.T) {
	short := core.View{TestID: "b", Style: core.Style{Height: core.Pt(40)}}
	hidden := core.Show{When: func() bool { return false }, Then: func(*core.Scope) core.Node { return short }}
	footer := []core.Node{Button{Text: "Cancel", TestID: "cancel"}, Button{Text: "OK", TestID: "ok"}}
	for name, d := range map[string]Dialog{
		"form":            {Title: "Title", Children: []core.Node{short}, Footer: footer},
		"no children":     {Title: "Title", Footer: footer},
		"hidden children": {Title: "Title", Children: []core.Node{hidden}, Footer: footer},
		"no footer":       {Title: "Title", Children: []core.Node{short}},
		"no title":        {Children: []core.Node{short}, Footer: footer},
		"centered":        {Title: "Title", Children: []core.Node{short}, Footer: footer, Style: core.Style{AlignItems: core.AlignCenter}, ContentStyle: core.Style{AlignItems: core.AlignCenter}},
		"bare":            {Bare: true, Title: "Title", Children: []core.Node{short}, Footer: footer, Style: core.Style{Gap: 12}},
	} {
		t.Run(name, func(t *testing.T) {
			each(t, func(t *testing.T, e core.Environment) {
				e.ReduceMotion = true
				d.Open, d.TestID = func() bool { return true }, "dialog"
				at := func(app *nsgotest.App) map[string]core.Bounds {
					m := map[string]core.Bounds{}
					for _, id := range []string{"id:dialog", "role:header", "text:Description", "id:b", "id:cancel", "id:ok"} {
						if app.Exists(id) {
							m[id] = app.Find(id).Bounds()
						}
					}
					return m
				}
				of := func(text string) map[string]core.Bounds {
					d := d
					d.Description = text
					app, _ := start(t, e, func(*core.Scope) core.Node { return d })
					return at(app)
				}
				var text *core.Signal[string]
				app, _ := start(t, e, func(cx *core.Scope) core.Node {
					text = core.NewSignal(cx, "")
					d := d
					d.DescriptionFunc = text.Get
					return d
				})
				for _, words := range []string{"", "Description", ""} {
					app.Post(func() { text.Set(words) })
					app.Settle()
					if got, want := at(app), of(words); !maps.Equal(got, want) {
						t.Fatalf("with %q laid out as\n%v, want\n%v", words, got, want)
					}
				}
			})
		})
	}
}

// TestBareDialogAddsNoScroll leaves the content of a Bare dialog, however tall, to the app.
func TestBareDialogAddsNoScroll(t *testing.T) {
	each(t, func(t *testing.T, e core.Environment) {
		app, _ := start(t, e, func(*core.Scope) core.Node {
			return Dialog{TestID: "dialog", Bare: true, Title: "Title", Open: func() bool { return true }, Children: []core.Node{core.View{Style: core.Style{Height: core.Pt(2000)}}}}
		})
		if slices.ContainsFunc(views(app.Find("dialog")), func(v *nsgotest.View) bool { return v.Kind == nsgotest.KindScroll }) {
			t.Fatal("a Bare dialog scrolls its content")
		}
	})
}

// TestDialogFollowsItsContent scrolls once the content of an open dialog outgrows the window, and not before or after.
func TestDialogFollowsItsContent(t *testing.T) {
	each(t, func(t *testing.T, e core.Environment) {
		e.ReduceMotion = true
		var height *core.Signal[core.Points]
		app, _ := start(t, e, func(cx *core.Scope) core.Node {
			height = core.NewSignal(cx, core.Points(100))
			return Dialog{TestID: "dialog", Title: "Title", Open: func() bool { return true },
				Children: []core.Node{core.View{TestID: "body", StyleFunc: func() core.Style { return core.Style{Height: core.Pt(height.Get())} }}}, Footer: []core.Node{Button{Text: "OK", TestID: "ok"}}}
		})
		id, before := app.Find("id:body").ID, app.Find("dialog").Bounds()
		for _, c := range []struct {
			height core.Points
			scroll int
		}{{2000, 1}, {100, 0}} {
			app.Post(func() { height.Set(c.height) })
			app.Settle()
			panel := app.Find("dialog")
			if n := len(scrollers(panel)); n != c.scroll || !inside(panel.Bounds(), app.Find("id:ok")) {
				t.Fatalf("%v points of content: %d scroll views, OK %v in %v", c.height, n, app.Find("id:ok").Bounds(), panel.Bounds())
			}
		}
		if got := app.Find("dialog").Bounds(); got != before || app.Find("id:body").ID != id {
			t.Fatalf("the dialog is %v again, was %v", got, before)
		}
	})
}

// TestDialogsBusyAndTestIDFunc checks that each dialog passes Busy and TestIDFunc to its surface in both its forms, where they change while it is open.
func TestDialogsBusyAndTestIDFunc(t *testing.T) {
	open := func() bool { return true }
	for name, dialog := range map[string]func(busy func() bool, id func() string) core.Node{
		"Dialog": func(busy func() bool, id func() string) core.Node {
			return Dialog{Open: open, Title: "Buy", Busy: busy, TestIDFunc: id}
		},
		"AlertDialog": func(busy func() bool, id func() string) core.Node {
			return AlertDialog{Open: open, Title: "Buy", Busy: busy, TestIDFunc: id}
		},
		"CommandDialog": func(busy func() bool, id func() string) core.Node {
			return CommandDialog{Open: open, Busy: busy, TestIDFunc: id, Command: Command{Items: func() []base.CommandItem { return nil }}}
		},
		"SettingsDialog": func(busy func() bool, id func() string) core.Node {
			return SettingsDialog{Open: open, Label: "Settings", Busy: busy, TestIDFunc: id, Content: func(func() bool) core.Node { return core.Text{Content: "Content"} }}
		},
	} {
		t.Run(name, func(t *testing.T) {
			each(t, func(t *testing.T, e core.Environment) {
				var busy *core.Signal[bool]
				app, _ := start(t, e, func(cx *core.Scope) core.Node {
					busy = core.NewSignal(cx, false)
					return dialog(busy.Get, func() string {
						if busy.Get() {
							return "busy"
						}
						return "ready"
					})
				})
				app.Settle()
				ready := app.Find("id:ready")
				if ready.Props.Busy || ready.Props.Role != core.RoleDialog && ready.Props.Role != core.RoleAlertDialog {
					t.Fatalf("as it opens: busy %v, role %v", ready.Props.Busy, ready.Props.Role)
				}
				app.Post(func() { busy.Set(true) })
				app.Settle()
				if got := app.Find("id:busy"); got.ID != ready.ID || !got.Props.Busy {
					t.Fatalf("once busy: view %v (was %v), busy %v", got.ID, ready.ID, got.Props.Busy)
				}
			})
		})
	}
}
