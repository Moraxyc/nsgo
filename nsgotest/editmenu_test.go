package nsgotest_test

import (
	"slices"
	"testing"
	"time"

	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/nsgotest"
)

func TestEditMenuModelAndActions(t *testing.T) {
	for _, tc := range []struct {
		name      string
		os        core.OS
		selectAll string
	}{
		{"iOS", core.OSIOS, "Select All"},
		{"Android", core.OSAndroid, "Select all"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var ref core.Ref
			var got []core.EditAction
			var pasted []core.PasteEvent
			app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
				return core.Input{
					Ref:           &ref,
					TestID:        "sink",
					PasteBehavior: core.PasteReport,
					OnEditAction:  func(a core.EditAction) { got = append(got, a) },
					OnPaste:       func(p core.PasteEvent) { pasted = append(pasted, p) },
				}
			}, nsgotest.Environment(core.Environment{OS: tc.os, Idiom: core.IdiomPhone}))

			bounds := core.Bounds{Origin: core.Point{X: 20, Y: 40}, Size: core.Size{Width: 80, Height: 22}}
			app.Post(func() {
				ref.Focus()
				ref.OpenEditMenu(bounds, core.EditCut|core.EditCopy|core.EditPaste|core.EditSelectAll)
			})
			app.Settle()

			if app.EditMenu == nil || app.EditMenu.Bounds != bounds {
				t.Fatalf("EditMenu = %+v", app.EditMenu)
			}
			// Empty clipboard omits Paste.
			if items := app.EditMenuItems(); !slices.Equal(items, []string{"Cut", "Copy", tc.selectAll}) {
				t.Fatalf("items without clipboard = %v", items)
			}
			app.Clipboard = "hello"
			if items := app.EditMenuItems(); !slices.Equal(items, []string{"Cut", "Copy", "Paste", tc.selectAll}) {
				t.Fatalf("items with clipboard = %v", items)
			}

			app.ChooseEditAction(core.EditCopy)
			if app.EditMenu != nil {
				t.Fatal("menu stayed open after choosing Copy")
			}
			if !slices.Equal(got, []core.EditAction{core.EditCopy}) {
				t.Fatalf("got actions = %v", got)
			}

			// Re-open and choose Paste -> runs OnPaste.
			app.Post(func() { ref.OpenEditMenu(bounds, core.EditPaste) })
			app.Settle()
			app.ChooseEditAction(core.EditPaste)
			if len(pasted) != 1 || pasted[0].Text != "hello" {
				t.Fatalf("pasted = %+v", pasted)
			}

			// Blur clears open edit menu.
			app.Post(func() { ref.OpenEditMenu(bounds, core.EditSelectAll) })
			app.Settle()
			if app.EditMenu == nil {
				t.Fatal("menu did not reopen")
			}
			app.Post(func() { ref.Blur() })
			app.Settle()
			if app.EditMenu != nil {
				t.Fatal("blur did not clear EditMenu")
			}
		})
	}
}

func TestDocumentHistoryActions(t *testing.T) {
	var ref core.Ref
	var available *core.Signal[core.EditAction]
	var readOnly *core.Signal[bool]
	var got []core.EditAction
	a := nsgotest.Start(t, func(cx *core.Scope) core.Node {
		available = core.NewSignal(cx, core.EditUndo|core.EditRedo)
		readOnly = core.NewSignal(cx, false)
		return core.Group{
			core.Input{TestID: "editor", Ref: &ref, IOS: core.IOSInputProps{HistoryActions: available.Get}, ReadonlyFunc: readOnly.Get,
				OnEditAction: func(act core.EditAction) { got = append(got, act) }},
			core.Input{TestID: "other"},
		}
	}, nsgotest.Environment(core.Environment{OS: core.OSIOS, Idiom: core.IdiomTablet}))
	run := func(f func()) {
		a.Post(f)
		a.Settle()
	}
	a.Focus("editor")
	run(ref.Undo)
	run(ref.Redo)
	run(func() { available.Set(core.EditRedo) })
	run(ref.Undo)
	run(ref.Redo)
	run(func() { available.Set(0) })
	run(ref.Redo)
	run(func() { available.Set(core.EditUndo); readOnly.Set(true) })
	run(ref.Undo)
	run(func() { readOnly.Set(false) })
	a.Focus("other")
	run(ref.Undo)
	if !slices.Equal(got, []core.EditAction{core.EditUndo, core.EditRedo, core.EditRedo}) {
		t.Fatalf("history actions = %v", got)
	}
}

func TestLongPressAtAndFingerHold(t *testing.T) {
	var events []string
	var lastAt core.Point
	app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
		return core.View{
			TestID:      "pad",
			Style:       core.Style{Width: core.Pt(200), Height: core.Pt(100)},
			OnPressDown: func(core.PressEvent) { events = append(events, "down") },
			OnLongPress: func(e core.PressEvent) { events = append(events, "long"); lastAt = e.Position },
			OnPressUp:   func(core.PressEvent) { events = append(events, "up") },
			OnPress:     func(core.PressEvent) { events = append(events, "press") },
		}
	}, nsgotest.Environment(core.Environment{OS: core.OSIOS, Idiom: core.IdiomPhone}))

	app.LongPressAt("id:pad", core.Point{X: 45, Y: 30})
	if !slices.Equal(events, []string{"down", "long", "up"}) || lastAt != (core.Point{X: 45, Y: 30}) {
		t.Fatalf("LongPressAt events=%v at=%v", events, lastAt)
	}

	events = nil
	f := app.Touch("id:pad", core.Point{X: 80, Y: 20})
	f.Hold(500 * time.Millisecond)
	if !slices.Equal(events, []string{"down", "long"}) {
		t.Fatalf("Finger.Hold events=%v, want [down long]", events)
	}
	f.Lift()
	if !slices.Equal(events, []string{"down", "long", "up"}) {
		t.Fatalf("after Lift events=%v, want [down long up] without duplicate long or press", events)
	}
}

func TestTextLoupeModel(t *testing.T) {
	var ref core.Ref
	var show, hidden *core.Signal[bool]
	app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
		show = core.NewSignal(cx, true)
		hidden = core.NewSignal(cx, false)
		return core.Show{When: show.Get, Then: func(*core.Scope) core.Node {
			return core.View{
				Ref:    &ref,
				TestID: "box",
				StyleFunc: func() core.Style {
					if hidden.Get() {
						return core.Style{Display: core.DisplayNone}
					}
					return core.Style{Width: core.Pt(200), Height: core.Pt(100)}
				},
			}
		}}
	}, nsgotest.Environment(core.Environment{OS: core.OSIOS, Idiom: core.IdiomPhone}))

	caret := core.Bounds{Origin: core.Point{X: 40, Y: 20}, Size: core.Size{Width: 2, Height: 18}}
	app.Post(func() { ref.ShowTextLoupe(core.Point{X: 40, Y: 36}, caret) })
	app.Settle()
	if app.TextLoupe == nil || app.TextLoupe.Point != (core.Point{X: 40, Y: 36}) || app.TextLoupe.Caret != caret {
		t.Fatalf("TextLoupe = %+v", app.TextLoupe)
	}

	nextCaret := core.Bounds{Origin: core.Point{X: 72, Y: 20}, Size: core.Size{Width: 2, Height: 18}}
	app.Post(func() { ref.ShowTextLoupe(core.Point{X: 72, Y: 36}, nextCaret) })
	app.Settle()
	if app.TextLoupe == nil || app.TextLoupe.Point != (core.Point{X: 72, Y: 36}) || app.TextLoupe.Caret != nextCaret {
		t.Fatalf("updated TextLoupe = %+v", app.TextLoupe)
	}

	app.Post(func() { ref.HideTextLoupe() })
	app.Settle()
	if app.TextLoupe != nil {
		t.Fatalf("TextLoupe stayed open after HideTextLoupe: %+v", app.TextLoupe)
	}

	// Hiding the view clears an open loupe.
	app.Post(func() { ref.ShowTextLoupe(core.Point{X: 40, Y: 36}, caret) })
	app.Settle()
	if app.TextLoupe == nil {
		t.Fatal("TextLoupe did not reopen")
	}
	app.Post(func() { hidden.Set(true) })
	app.Settle()
	if app.TextLoupe != nil {
		t.Fatalf("hiding view did not clear TextLoupe: %+v", app.TextLoupe)
	}

	// Unmounting the view clears an open loupe.
	app.Post(func() { hidden.Set(false) })
	app.Settle()
	app.Post(func() { ref.ShowTextLoupe(core.Point{X: 40, Y: 36}, caret) })
	app.Settle()
	if app.TextLoupe == nil {
		t.Fatal("TextLoupe did not reopen after showing view")
	}
	app.Post(func() { show.Set(false) })
	app.Settle()
	if app.TextLoupe != nil {
		t.Fatalf("unmounting view did not clear TextLoupe: %+v", app.TextLoupe)
	}
}
