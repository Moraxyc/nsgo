package nsgotest

import (
	"testing"

	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/internal/driver"
)

func TestTabSkipsStyleOnlyGroupsAndActiveViews(t *testing.T) {
	for _, os := range []driver.OS{driver.OSMacOS, driver.OSWindows, driver.OSLinux, driver.OSWeb} {
		t.Run(string(os), func(t *testing.T) {
			var presses int
			a := Start(t, func(*core.Scope) core.Node {
				row := core.Style{Height: core.Pt(30)}
				return core.View{Children: []core.Node{
					core.Input{TestID: "first", Style: row},
					core.View{Class: "group", Style: row},
					core.View{Class: "group/card", Style: row},
					core.View{Style: core.Style{Height: core.Pt(30), Group: "card"}},
					core.View{Class: "active:opacity-50", Style: row},
					core.View{Style: core.Style{Height: core.Pt(30), Active: &core.Style{Opacity: core.Alpha(.5)}}},
					core.View{TestID: "button", Class: "group", Style: row, OnPress: func(core.PressEvent) { presses++ }},
					core.Input{TestID: "last", Style: row},
				}}
			}, Environment(driver.Environment{OS: os}))
			a.Key("Tab")
			a.Key("Tab")
			if !a.Find("id:button").Focused {
				t.Fatalf("Tab stopped on a style-only view\n%s", a.Dump())
			}
			a.Key("Space")
			if presses != 1 {
				t.Fatal("a pressable group no longer activates from the keyboard")
			}
			a.Key("Tab")
			if !a.Find("id:last").Focused {
				t.Fatal("Tab did not reach the next input")
			}
			a.Key("shift+Tab")
			a.Key("shift+Tab")
			if !a.Find("id:first").Focused {
				t.Fatal("reverse Tab stopped on a style-only view")
			}
		})
	}
}

func TestFocusIncludesEveryPressHandler(t *testing.T) {
	for _, env := range []core.Environment{
		{OS: core.OSMacOS}, {OS: core.OSWindows}, {OS: core.OSLinux}, {OS: core.OSWeb},
		{OS: core.OSIOS, Idiom: core.IdiomTV},
	} {
		t.Run(string(env.OS), func(t *testing.T) {
			for _, handler := range []string{"long", "up"} {
				t.Run(handler, func(t *testing.T) {
					presses, own := 0, 0
					app := Start(t, func(*core.Scope) core.Node {
						row := core.Style{Width: core.Pt(100), Height: core.Pt(30)}
						only := core.View{TestID: "only", Style: row}
						note := func(core.PressEvent) { presses++ }
						if handler == "long" {
							only.OnLongPress = func(core.PressEvent) { own++ }
						} else {
							only.OnPressUp = func(core.PressEvent) { own++ }
						}
						return core.View{Children: []core.Node{
							core.View{TestID: "first", Style: row, OnPress: note}, only,
							core.View{TestID: "last", Style: row, OnPress: note},
						}}
					}, Environment(env))
					app.Focus("first")
					app.Key("Tab")
					if !app.Find("only").Focused {
						t.Error("Tab skipped the view's sole press handler")
					}
					app.Focus("last")
					app.Key("Shift+Tab")
					if !app.Find("only").Focused {
						t.Error("Shift+Tab skipped the view's sole press handler")
					}
					app.Focus("first")
					app.Focus("only")
					if !app.Find("only").Focused || presses != 0 || own != 0 {
						t.Fatalf("Focus: focused %v, presses %d, own %d", app.Find("only").Focused, presses, own)
					}
					// Return and Space on the stop send its up event, as the platforms' key handlers do; a long press has no key.
					want := 1
					if handler == "long" {
						want = 0
					}
					for _, key := range []string{"Return", "Space"} {
						own = 0
						app.Key(key)
						if own != want || presses != 0 || !app.Find("only").Focused {
							t.Errorf("%s: own %d (want %d), others %d, focused %v", key, own, want, presses, app.Find("only").Focused)
						}
					}
				})
			}
		})
	}
}

// Ref.Focus goes through mount commands, unlike the Focus test step, which uses Tab. This catches a model that promises focus the native command handler cannot give.
func TestRefFocusMatchesThePlatformsKeyboardStops(t *testing.T) {
	for _, env := range []driver.Environment{
		{OS: driver.OSMacOS}, {OS: driver.OSWindows}, {OS: driver.OSLinux},
		{OS: driver.OSWeb}, {OS: driver.OSIOS}, {OS: driver.OSAndroid},
		{OS: driver.OSIOS, Idiom: driver.IdiomTV},
	} {
		name := string(env.OS)
		if env.Idiom == driver.IdiomTV {
			name += "/tv"
		}
		t.Run(name, func(t *testing.T) {
			var field, button, plain, explicit, blocked, hidden, disabled core.Ref
			pressed := 0
			app := func(cx *core.Scope) core.Node {
				row := core.Style{Width: core.Pt(120), Height: core.Pt(25)}
				return core.View{Children: []core.Node{
					core.Input{TestID: "field", Ref: &field, Style: row},
					core.View{TestID: "button", Ref: &button, Style: row, OnPress: func(core.PressEvent) { pressed++ },
						Class: "focus-visible:bg-[#123456]"},
					core.View{TestID: "plain", Ref: &plain, Style: row},
					core.View{TestID: "explicit", Ref: &explicit, Style: row, Focusable: func() bool { return true }},
					core.View{TestID: "blocked", Ref: &blocked, Style: row, NoFocus: true, OnPress: func(core.PressEvent) { pressed++ }},
					core.View{Style: core.Style{Visibility: core.VisibilityHidden}, Children: []core.Node{
						core.View{Ref: &hidden, Style: row, Focusable: func() bool { return true }},
					}},
					core.View{Ref: &disabled, Style: row, Disabled: func() bool { return true },
						OnPress: func(core.PressEvent) { pressed++ }},
				}}
			}
			a := Start(t, app, Environment(env))
			field.Focus()
			a.Settle()
			if !a.Find("id:field").Focused {
				t.Fatal("Ref.Focus did not focus the input")
			}
			button.Focus()
			a.Settle()
			if !env.FocusesViews() {
				if a.Find("id:button").Focused || !a.Find("id:field").Focused {
					t.Fatal("a touch platform moved focus from the input to an ordinary view")
				}
				return
			}
			if !a.Find("id:button").Focused || a.Find("id:field").Focused {
				t.Fatal("Ref.Focus did not move focus from the input to the button")
			}
			a.Key("Space")
			a.Key("Return")
			if pressed != 2 || a.Find("id:button").Style.Background != driver.RGB(0x123456) {
				t.Fatalf("focused button: presses %d, focus style %#x", pressed, a.Find("id:button").Style.Background)
			}
			plain.Focus()
			blocked.Focus()
			hidden.Focus()
			disabled.Focus()
			field.Blur()
			a.Settle()
			if !a.Find("id:button").Focused {
				t.Fatal("an invalid focus or blur of another view stole the button's focus")
			}
			explicit.Focus()
			a.Settle()
			if !a.Find("id:explicit").Focused || a.Find("id:button").Focused {
				t.Fatal("a Focusable view without a press handler did not take focus")
			}
			explicit.Blur()
			a.Settle()
			if a.Find("id:explicit").Focused {
				t.Fatal("Ref.Blur left its view focused")
			}
		})
	}
}

func TestFocusScopeTabNavigationNestedAndModals(t *testing.T) {
	for _, os := range []driver.OS{driver.OSMacOS, driver.OSWindows, driver.OSLinux, driver.OSWeb} {
		t.Run(string(os), func(t *testing.T) {
			var showModal *core.Signal[bool]
			var hud, o1, i1, i2, o2, footer, mOuter, ms1, ms2 core.Ref
			hudTaps := 0

			app := Start(t, func(cx *core.Scope) core.Node {
				showModal = core.NewSignal(cx, false)
				row := core.Style{Width: core.Pt(120), Height: core.Pt(30)}
				btn := func(id string, ref *core.Ref, onPress func()) core.Node {
					return core.View{
						TestID:  id,
						Ref:     ref,
						Style:   row,
						OnPress: func(core.PressEvent) { onPress() },
					}
				}
				noop := func() {}
				return core.View{Style: core.Style{Direction: core.Column, Gap: 4}, Children: []core.Node{
					btn("hud", &hud, func() { hudTaps++ }),
					core.View{TestID: "outer", FocusScope: true, Style: core.Style{Direction: core.Column, Gap: 4}, Children: []core.Node{
						btn("o1", &o1, noop),
						core.View{TestID: "inner", FocusScope: true, Style: core.Style{Direction: core.Column, Gap: 4}, Children: []core.Node{
							btn("i1", &i1, noop),
							btn("i2", &i2, noop),
						}},
						btn("o2", &o2, noop),
					}},
					btn("footer", &footer, noop),
					core.Show{
						When: showModal.Get,
						Then: func(*core.Scope) core.Node {
							return core.Modal{
								Children: []core.Node{
									core.View{Style: core.Style{Direction: core.Column, Gap: 4}, Children: []core.Node{
										btn("mOuter", &mOuter, noop),
										core.View{TestID: "modal-scope", FocusScope: true, Style: core.Style{Direction: core.Column, Gap: 4}, Children: []core.Node{
											btn("ms1", &ms1, noop),
											btn("ms2", &ms2, noop),
										}},
									}},
								},
							}
						},
					},
				}}
			}, Environment(driver.Environment{OS: os}))

			// Focus inside inner scope: Tab and Shift+Tab wrap strictly inside inner.
			app.Post(func() { i1.Focus() })
			app.Settle()
			if !app.Find("id:i1").Focused {
				t.Fatal("i1 did not take focus")
			}
			app.Key("Tab")
			if !app.Find("id:i2").Focused {
				t.Fatal("Tab inside inner scope did not move to i2")
			}
			app.Key("Tab")
			if !app.Find("id:i1").Focused {
				t.Fatal("Tab inside inner scope did not wrap to i1")
			}
			app.Key("Shift+Tab")
			if !app.Find("id:i2").Focused {
				t.Fatal("Shift+Tab inside inner scope did not wrap to i2")
			}

			// Non-modal FocusScope must not block pointer input outside.
			app.Press("id:hud")
			if hudTaps != 1 {
				t.Fatalf("hudTaps = %d, want 1 while focus is in non-modal FocusScope", hudTaps)
			}

			// Focus inside outer scope (outside inner): Tab wraps inside outer.
			app.Post(func() { o2.Focus() })
			app.Settle()
			app.Key("Tab")
			if !app.Find("id:o1").Focused {
				t.Fatal("Tab from o2 did not wrap to o1 inside outer scope")
			}
			app.Key("Shift+Tab")
			if !app.Find("id:o2").Focused {
				t.Fatal("Shift+Tab from o1 did not wrap to o2 inside outer scope")
			}

			// Focus outside every scope behaves identically to today.
			app.Post(func() { footer.Focus() })
			app.Settle()
			app.Key("Tab")
			if !app.Find("id:hud").Focused {
				t.Fatal("Tab from unscoped footer did not wrap to hud")
			}
			app.Key("Shift+Tab")
			if !app.Find("id:footer").Focused {
				t.Fatal("Shift+Tab from unscoped hud did not wrap to footer")
			}

			// Modal over scopes takes precedence, and a scope inside the modal confines within the modal.
			app.Post(func() { i1.Focus() })
			app.Settle()
			app.Post(func() { showModal.Set(true) })
			app.Settle()
			app.Key("Tab")
			if !app.Find("id:mOuter").Focused {
				t.Fatalf("Tab with modal open over outer scope did not focus mOuter\n%s", app.Dump())
			}
			app.Key("Tab")
			if !app.Find("id:ms1").Focused {
				t.Fatal("Tab from mOuter did not enter modal-scope ms1")
			}
			app.Key("Tab")
			if !app.Find("id:ms2").Focused {
				t.Fatal("Tab inside modal-scope did not move to ms2")
			}
			app.Key("Tab")
			if !app.Find("id:ms1").Focused {
				t.Fatal("Tab inside modal-scope did not wrap to ms1")
			}
		})
	}
}

func TestFocusedRefAndHoldsFocusAgreeInSameStep(t *testing.T) {
	var scope *core.Scope
	var panel, a, b core.Ref
	var sameStepOK bool

	app := Start(t, func(cx *core.Scope) core.Node {
		scope = cx
		row := core.Style{Width: core.Pt(100), Height: core.Pt(30)}
		return core.View{TestID: "panel", Ref: &panel, FocusScope: true, Style: core.Style{Direction: core.Column, Gap: 4}, Children: []core.Node{
			core.View{TestID: "a", Ref: &a, Style: row, OnPress: func(core.PressEvent) {}},
			core.View{TestID: "b", Ref: &b, Style: row, OnPress: func(core.PressEvent) {}},
		}}
	}, Environment(driver.Environment{OS: driver.OSMacOS}))

	app.Post(func() {
		a.Focus()
		f1 := core.FocusedRef(scope)
		if f1 == nil || *f1 != a || !a.HoldsFocus() || !panel.HoldsFocus() || b.HoldsFocus() {
			return
		}
		if !core.MoveFocus(scope, core.FocusDirNext, true) {
			return
		}
		f2 := core.FocusedRef(scope)
		if f2 == nil || *f2 != b || !b.HoldsFocus() || !panel.HoldsFocus() || a.HoldsFocus() {
			return
		}
		sameStepOK = true
	})
	app.Settle()
	if !sameStepOK {
		t.Fatal("FocusedRef and HoldsFocus disagreed in the same step after Ref.Focus / MoveFocus")
	}
	if !app.Find("id:b").Focused {
		t.Fatal("settled focus did not land on b")
	}
}

func TestShortcutKeepsTheInputModality(t *testing.T) {
	for _, os := range []driver.OS{driver.OSMacOS, driver.OSWindows, driver.OSLinux, driver.OSWeb} {
		t.Run(string(os), func(t *testing.T) {
			var button core.Ref
			a := Start(t, func(*core.Scope) core.Node {
				row := core.Style{Width: core.Pt(120), Height: core.Pt(30)}
				return core.View{Children: []core.Node{
					core.View{TestID: "other", Style: row, OnPress: func(core.PressEvent) {}},
					core.View{TestID: "button", Ref: &button, Style: row, OnPress: func(core.PressEvent) {},
						Class: "focus:bg-[#111111] focus-visible:bg-[#123456]"},
				}}
			}, Environment(driver.Environment{OS: os, Idiom: driver.IdiomDesktop}))
			bg := func() core.Color { return a.Find("id:button").Style.Background }
			a.Press("id:other")
			button.Focus()
			a.Settle()
			if bg() != driver.RGB(0x111111) {
				t.Fatalf("focus after a click = %#x, want focus: alone", bg())
			}
			for _, chord := range []string{"mod+k", "ctrl+k", "alt+k", "ctrl+shift+k"} {
				a.Key(chord)
				if bg() != driver.RGB(0x111111) {
					t.Fatalf("%s showed the focus (%#x): a shortcut keeps the pointer's modality", chord, bg())
				}
			}
			a.Key("shift+k")
			if bg() != driver.RGB(0x123456) {
				t.Fatalf("Shift+K = %#x, want the focus to show", bg())
			}
		})
	}
}

// A press after MoveFocus, as for a gamepad's D-pad, is the pointer's again, also when the input before the move was a press.
func TestPressAfterMoveFocusIsThePointers(t *testing.T) {
	var scope *core.Scope
	var byKey []bool
	a := Start(t, func(cx *core.Scope) core.Node {
		scope = cx
		return core.View{TestID: "button", Style: core.Style{Width: core.Pt(120), Height: core.Pt(30)},
			OnPress: func(e core.PressEvent) { byKey = append(byKey, e.Keyboard) }}
	}, Environment(driver.Environment{OS: driver.OSLinux, Idiom: driver.IdiomDesktop}))
	a.Press("id:button")
	a.Post(func() {
		if !core.MoveFocus(scope, core.FocusDirNext, true) {
			t.Error("MoveFocus moved nothing")
		}
	})
	a.Settle()
	a.Press("id:button")
	if len(byKey) != 2 || byKey[0] || byKey[1] {
		t.Fatalf("the presses were the keyboard's: %v, want two false", byKey)
	}
}
