package base_test

import (
	"testing"
	"time"

	"github.com/nsgo-dev/nsgo/base"
	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/nsgotest"
)

var sheetFocusDesktop = core.Environment{OS: core.OSMacOS, Idiom: core.IdiomDesktop}

// A sheet opening on a desktop takes the keyboard focus to its first enabled control, keeps Tab and Shift+Tab inside its panel, and gives the focus back as it closes.
func TestSheetFocusAndTabStayInside(t *testing.T) {
	for _, c := range []struct {
		name   string
		os     core.OS
		reduce bool
	}{
		{"macOS", core.OSMacOS, false},
		{"Windows", core.OSWindows, false},
		{"Linux", core.OSLinux, false},
		{"web", core.OSWeb, false},
		{"reduced motion", core.OSMacOS, true},
	} {
		t.Run(c.name, func(t *testing.T) {
			var open *core.Signal[bool]
			row := core.Style{Width: core.Pt(120), Height: core.Pt(30)}
			app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
				open = core.NewSignal(cx, false)
				return core.View{Children: []core.Node{
					core.Input{AutoFocus: true, TestID: "outside", Style: row},
					base.Sheet{Open: open.Get, OnOpenChange: func(o bool, _ base.Reason) { open.Set(o) },
						TestID: "sheet", PopupStyle: core.Style{Height: core.Pt(160)},
						Children: []core.Node{
							base.Button{TestID: "first", Label: "First", Style: row, OnPress: func(core.PressEvent) {}},
							base.Button{TestID: "second", Label: "Second", Style: row, OnPress: func(core.PressEvent) {}},
						}},
				}}
			}, nsgotest.Environment(core.Environment{OS: c.os, Idiom: core.IdiomDesktop, ReduceMotion: c.reduce}), nsgotest.Size(500, 500))
			if !app.Find("id:outside").Focused {
				t.Fatal("the page control has no focus to begin with")
			}
			app.Post(func() { open.Set(true) })
			app.Settle()
			if !app.Find("id:first").Focused || app.Find("id:outside").Focused {
				t.Fatalf("opening focused first=%v outside=%v, want first only", app.Find("id:first").Focused, app.Find("id:outside").Focused)
			}
			for _, want := range []string{"id:second", "id:first"} {
				app.Key("tab")
				if !app.Find(want).Focused || app.Find("id:outside").Focused {
					t.Fatalf("Tab focused first=%v second=%v outside=%v, want %s",
						app.Find("id:first").Focused, app.Find("id:second").Focused, app.Find("id:outside").Focused, want)
				}
			}
			for _, want := range []string{"id:second", "id:first"} {
				app.Key("shift+tab")
				if !app.Find(want).Focused || app.Find("id:outside").Focused {
					t.Fatalf("Shift+Tab focused first=%v second=%v outside=%v, want %s",
						app.Find("id:first").Focused, app.Find("id:second").Focused, app.Find("id:outside").Focused, want)
				}
			}
			app.Key("escape")
			app.WaitForGone("id:sheet", time.Second)
			if !app.Find("id:outside").Focused {
				t.Fatal("closing the sheet did not give the focus back to what had it")
			}
		})
	}
}

// A sheet open from its first mount takes the focus to its first control on desktop too.
func TestSheetDefaultOpenFocusesFirst(t *testing.T) {
	row := core.Style{Width: core.Pt(120), Height: core.Pt(30)}
	app := nsgotest.Start(t, func(*core.Scope) core.Node {
		return base.Sheet{DefaultOpen: true, TestID: "sheet", PopupStyle: core.Style{Height: core.Pt(160)},
			Children: []core.Node{base.Button{TestID: "first", Label: "First", Style: row, OnPress: func(core.PressEvent) {}}}}
	}, nsgotest.Environment(sheetFocusDesktop), nsgotest.Size(500, 500))
	app.Settle()
	if !app.Find("id:first").Focused {
		t.Fatal("a sheet open at mount did not take the focus")
	}
}

// Tab reaches the open sheet from the control outside it when it opened without the focus, then stays inside.
func TestSheetTabEntersOpenSheetFromOutside(t *testing.T) {
	row := core.Style{Width: core.Pt(120), Height: core.Pt(30)}
	var open *core.Signal[bool]
	app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
		open = core.NewSignal(cx, false)
		return core.View{Children: []core.Node{
			core.Input{AutoFocus: true, TestID: "outside", Style: row},
			base.Sheet{Open: open.Get, OnOpenChange: func(o bool, _ base.Reason) { open.Set(o) }, NoAutoFocus: true,
				TestID: "sheet", PopupStyle: core.Style{Height: core.Pt(160)}, Children: []core.Node{
					base.Button{TestID: "first", Label: "First", Style: row, OnPress: func(core.PressEvent) {}},
					base.Button{TestID: "second", Label: "Second", Style: row, OnPress: func(core.PressEvent) {}},
				}},
		}}
	}, nsgotest.Environment(sheetFocusDesktop), nsgotest.Size(500, 500))
	app.Post(func() { open.Set(true) })
	app.Settle()
	if !app.Find("id:outside").Focused {
		t.Fatal("NoAutoFocus sheet took the focus as it opened")
	}
	for _, step := range []struct{ key, want string }{{"tab", "id:first"}, {"tab", "id:second"}, {"shift+tab", "id:first"}} {
		app.Key(step.key)
		if !app.Find(step.want).Focused || app.Find("id:outside").Focused {
			t.Fatalf("%s focused first=%v second=%v outside=%v, want %s",
				step.key, app.Find("id:first").Focused, app.Find("id:second").Focused, app.Find("id:outside").Focused, step.want)
		}
	}
	app.Key("escape")
	app.WaitForGone("id:sheet", time.Second)
	if !app.Find("id:outside").Focused {
		t.Fatal("closing the sheet did not give the focus back to what had it")
	}
}

// A sheet skips its opening focus under NoAutoFocus, with an OnConfirm default action, or when the app focuses a control inside as it opens, and phones leave the focus alone.
func TestSheetFocusRules(t *testing.T) {
	row := core.Style{Width: core.Pt(120), Height: core.Pt(30)}
	for _, c := range []struct {
		name  string
		env   core.Environment
		sheet func() base.Sheet
		want  string
	}{
		{"first enabled control", sheetFocusDesktop, func() base.Sheet {
			return base.Sheet{Children: []core.Node{
				base.Button{TestID: "off", Label: "Off", Disabled: func() bool { return true }, Style: row, OnPress: func(core.PressEvent) {}},
				base.Button{TestID: "first", Label: "First", Style: row, OnPress: func(core.PressEvent) {}},
			}}
		}, "id:first"},
		{"NoAutoFocus", sheetFocusDesktop, func() base.Sheet {
			return base.Sheet{NoAutoFocus: true, Children: []core.Node{
				base.Button{TestID: "first", Label: "First", Style: row, OnPress: func(core.PressEvent) {}},
			}}
		}, "id:outside"},
		{"OnConfirm", sheetFocusDesktop, func() base.Sheet {
			return base.Sheet{OnConfirm: func() {}, Children: []core.Node{
				base.Button{TestID: "first", Label: "First", Style: row, OnPress: func(core.PressEvent) {}},
			}}
		}, "id:outside"},
		{"AutoFocus inside", sheetFocusDesktop, func() base.Sheet {
			return base.Sheet{Children: []core.Node{
				base.Button{TestID: "first", Label: "First", Style: row, OnPress: func(core.PressEvent) {}},
				core.Input{AutoFocus: true, TestID: "field", Style: row},
			}}
		}, "id:field"},
		{"app focus inside as it opens", sheetFocusDesktop, func() base.Sheet {
			second := new(core.Ref)
			return base.Sheet{Children: []core.Node{
				base.Button{TestID: "first", Label: "First", Style: row, OnPress: func(core.PressEvent) {}},
				core.Func(func(cx *core.Scope) core.Node {
					cx.Post(second.Focus)
					return base.Button{Ref: second, TestID: "second", Label: "Second", Style: row, OnPress: func(core.PressEvent) {}}
				}),
			}}
		}, "id:second"},
		{"phone", core.Environment{OS: core.OSIOS, Idiom: core.IdiomPhone}, func() base.Sheet {
			return base.Sheet{Children: []core.Node{
				base.Button{TestID: "first", Label: "First", Style: row, OnPress: func(core.PressEvent) {}},
			}}
		}, "id:outside"},
	} {
		t.Run(c.name, func(t *testing.T) {
			var open *core.Signal[bool]
			app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
				open = core.NewSignal(cx, false)
				s := c.sheet()
				s.Open = open.Get
				s.TestID = "sheet"
				s.PopupStyle = core.Style{Height: core.Pt(160)}
				return core.View{Children: []core.Node{
					core.Input{AutoFocus: true, TestID: "outside", Style: row},
					s,
				}}
			}, nsgotest.Environment(c.env), nsgotest.Size(500, 500))
			if !app.Find("id:outside").Focused {
				t.Fatal("the page control has no focus to begin with")
			}
			app.Post(func() { open.Set(true) })
			app.Settle()
			if !app.Find(c.want).Focused {
				t.Fatalf("%s has no focus", c.want)
			}
			for _, id := range []string{"id:first", "id:second"} {
				if id != c.want && app.Exists(id) && app.Find(id).Focused {
					t.Fatalf("%s has the focus, want %s", id, c.want)
				}
			}
		})
	}
}

// Closing a sheet, by a controlled close, a press on its backdrop or under reduced motion, gives the focus back to what had it.
func TestSheetCloseRestoresFocus(t *testing.T) {
	row := core.Style{Width: core.Pt(120), Height: core.Pt(30)}
	for _, c := range []struct {
		name   string
		close  func(*nsgotest.App, *core.Signal[bool])
		reduce bool
	}{
		{"controlled", func(app *nsgotest.App, open *core.Signal[bool]) {
			app.Post(func() { open.Set(false) })
			app.Settle()
		}, false},
		{"controlled without motion", func(app *nsgotest.App, open *core.Signal[bool]) {
			app.Post(func() { open.Set(false) })
			app.Settle()
		}, true},
		{"backdrop", func(app *nsgotest.App, _ *core.Signal[bool]) {
			app.PressAt("id:sheet", core.Point{X: 10, Y: -100})
		}, false},
	} {
		t.Run(c.name, func(t *testing.T) {
			var open *core.Signal[bool]
			app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
				open = core.NewSignal(cx, false)
				return core.View{Children: []core.Node{
					core.Input{AutoFocus: true, TestID: "outside", Style: row},
					base.Sheet{Open: open.Get, OnOpenChange: func(o bool, _ base.Reason) { open.Set(o) },
						TestID: "sheet", PopupStyle: core.Style{Height: core.Pt(160)},
						Children: []core.Node{
							base.Button{TestID: "first", Label: "First", Style: row, OnPress: func(core.PressEvent) {}},
						}},
				}}
			}, nsgotest.Environment(core.Environment{OS: core.OSMacOS, Idiom: core.IdiomDesktop, ReduceMotion: c.reduce}), nsgotest.Size(500, 500))
			app.Post(func() { open.Set(true) })
			app.Settle()
			if !app.Find("id:first").Focused {
				t.Fatal("the sheet did not take the focus")
			}
			app.Advance(300 * time.Millisecond)
			c.close(app, open)
			app.WaitForGone("id:sheet", time.Second)
			if !app.Find("id:outside").Focused {
				t.Fatal("closing the sheet did not give the focus back to what had it")
			}
		})
	}
}

// The focus an opening sheet takes is the app's move, as a dialog's: after a press it does not show, and the presses that follow are the pointer's.
func TestSheetFocusIsNotTheKeyboards(t *testing.T) {
	row := core.Style{Width: core.Pt(120), Height: core.Pt(30)}
	for _, c := range []struct {
		name  string
		popup func(open func() bool, content core.Node) core.Node
	}{
		{"dialog", func(open func() bool, content core.Node) core.Node {
			return base.Dialog{Open: open, Children: []core.Node{content}}
		}},
		{"sheet", func(open func() bool, content core.Node) core.Node {
			return base.Sheet{Open: open, Children: []core.Node{content}}
		}},
	} {
		for _, key := range []bool{false, true} {
			var byKey []bool
			app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
				open := core.NewSignal(cx, false)
				first := row
				first.FocusVisible = &core.Style{BorderWidth: 3}
				return core.View{Style: core.Style{FlexGrow: 1}, Children: []core.Node{
					core.View{TestID: "open", Role: core.RoleButton, Style: row, OnPress: func(core.PressEvent) { open.Set(true) }},
					c.popup(open.Get, core.View{TestID: "first", Role: core.RoleButton, Style: first,
						OnPress: func(e core.PressEvent) { byKey = append(byKey, e.Keyboard) }}),
				}}
			}, nsgotest.Environment(core.Environment{OS: core.OSLinux, Idiom: core.IdiomDesktop}), nsgotest.Size(500, 500))
			if key {
				app.Key("tab")
				app.Key("enter")
			} else {
				app.Press("id:open")
			}
			app.Advance(time.Second)
			if v := app.Find("id:first"); !v.Focused || v.Style.BorderWidth > 0 != key {
				t.Errorf("%s opened by a key %v: focused %v, focus shows %v", c.name, key, v.Focused, v.Style.BorderWidth > 0)
			}
			app.Press("id:first")
			if len(byKey) != 1 || byKey[0] {
				t.Errorf("%s opened by a key %v: a click pressed by the keyboard: %v, want one false", c.name, key, byKey)
			}
		}
	}
}
