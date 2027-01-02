//go:build windows

package windows

import (
	"fmt"
	"testing"
	"time"

	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/internal/driver"
)

func programmaticFocusApp(title string) func(*core.Scope) core.Node {
	return func(cx *core.Scope) core.Node {
		var button, plain, explicit, field core.Ref
		focused, pressed := core.NewSignal(cx, "ready"), core.NewSignal(cx, 0)
		cx.Effect(func() { cx.SetTitle(fmt.Sprintf("%s|%s|%d", title, focused.Get(), pressed.Get())) })
		cx.OnKeyWith("mod+f", core.KeyOptions{When: core.KeyAlways}, field.Focus)
		cx.OnKeyWith("mod+b", core.KeyOptions{When: core.KeyAlways}, button.Focus)
		cx.OnKeyWith("mod+p", core.KeyOptions{When: core.KeyAlways}, plain.Focus)
		cx.OnKeyWith("mod+v", core.KeyOptions{When: core.KeyAlways}, explicit.Focus)
		cx.OnKeyWith("mod+n", core.KeyOptions{When: core.KeyAlways}, field.Blur)
		cx.OnKeyWith("mod+m", core.KeyOptions{When: core.KeyAlways}, func() { focused.Set(focused.Get() + "-checked") })
		cx.OnKeyWith("mod+q", core.KeyOptions{When: core.KeyAlways}, cx.Quit)
		return core.View{Style: core.Style{Width: core.Pt(200), Height: core.Pt(200)}, Children: []core.Node{
			core.Input{TestID: "field", Ref: &field, Style: core.Style{Height: core.Pt(30)},
				OnFocus: func() { focused.Set("field") }},
			core.View{TestID: "button", Ref: &button, Style: core.Style{Width: core.Pt(100), Height: core.Pt(40),
				Background: core.RGB(0xcc0000), FocusVisible: &core.Style{Background: core.RGB(0x123456)}},
				OnFocus: func() { focused.Set("button") }, OnBlur: func() { focused.Set("blur") },
				OnPress: func(core.PressEvent) { pressed.Update(func(n int) int { return n + 1 }) }},
			core.View{TestID: "explicit", Ref: &explicit, Style: core.Style{Height: core.Pt(30)},
				Focusable: func() bool { return true }, OnFocus: func() { focused.Set("explicit") }},
			core.View{TestID: "plain", Ref: &plain, Style: core.Style{Height: core.Pt(30)}},
			core.View{TestID: "trigger", NoFocus: true, Style: core.Style{Height: core.Pt(30)},
				OnPress: func(core.PressEvent) { button.Focus() }},
		}}
	}
}

func TestRefFocusUsesNativeKeyboardStops(t *testing.T) {
	const title = "nsgo-ref-focus"
	hwnd := startApp(t, title, programmaticFocusApp(title), 200, 200)
	waitForTitle(t, hwnd, title+"|ready|0", 5*time.Second)
	// The platform reports a key binding by its ID, as it does a matched press.
	key := func(w *window, name string) {
		for _, b := range w.keys {
			if b.Key == name {
				w.engine.Dispatch(driver.Event{Kind: driver.EventKey, Count: b.ID})
				return
			}
		}
		t.Errorf("no binding of %s", name)
	}
	onMain(t, hwnd, func(w *window) { key(w, "mod+f") })
	waitForTitle(t, hwnd, title+"|field|0", 5*time.Second)
	onMain(t, hwnd, func(w *window) { key(w, "mod+b") })
	waitForTitle(t, hwnd, title+"|button|0", 5*time.Second)
	onMain(t, hwnd, func(w *window) {
		v := w.focusedView()
		if v == nil || v.viewProps().TestID != "button" || w.focusedField() != nil {
			t.Error("Ref.Focus did not move the surface's keyboard focus to the button")
		}
		// The keymap has Return before the focused button: a binding that yields it to the button leaves it, one that does not takes it.
		keys := w.keys
		w.setKeymap([]driver.KeyBinding{{Key: "enter", Yields: driver.KeyUsePress}}, w.heldKeys, w.heldMouse)
		if w.shortcut(vkReturn, 1) {
			t.Error("a binding that yields Return to a focused button took it")
		}
		w.setKeymap([]driver.KeyBinding{{Key: "enter"}}, w.heldKeys, w.heldMouse)
		if !w.shortcut(vkReturn, 1) {
			t.Error("a binding that does not yield Return left it to the focused button")
		}
		w.setKeymap(keys, w.heldKeys, w.heldMouse)
		for _, key := range []uintptr{vkSpace, vkReturn} {
			postMessageW.Call(hwnd, wmKeyDown, key, 1)
			postMessageW.Call(hwnd, wmKeyDown, key, 1<<30|1)
			postMessageW.Call(hwnd, wmKeyUp, key, 1)
		}
	})
	waitForTitle(t, hwnd, title+"|button|2", 5*time.Second)
	onMain(t, hwnd, func(w *window) {
		if v := w.focusedView(); v == nil || v.viewStyle().Background != driver.RGB(0x123456) {
			t.Error("the focused button did not receive its focus-visible style")
		}
		key(w, "mod+p")
		key(w, "mod+n")
		key(w, "mod+m")
	})
	waitForTitle(t, hwnd, title+"|button-checked|2", 5*time.Second)
	onMain(t, hwnd, func(w *window) { key(w, "mod+v") })
	waitForTitle(t, hwnd, title+"|explicit|2", 5*time.Second)
	onMain(t, hwnd, func(w *window) {
		v := w.focusedView()
		if v == nil || v.viewProps().TestID != "explicit" || !w.tab(false) || w.focusedView() == nil || w.focusedView().viewProps().TestID != "field" {
			t.Error("Tab did not wrap from the explicit stop to the input")
		}
		if !w.tab(true) || w.focusedView() != v {
			t.Error("Shift+Tab did not return to the explicit stop")
		}
	})
}

// TestFocusReturnsPastTheModalsOwnFocus holds a closed modal to give the focus back to the field or view it covered although its own stop took the focus as it came, and modals closed one after another to give back what each covered.
func TestFocusReturnsPastTheModalsOwnFocus(t *testing.T) {
	for _, from := range []string{"field", "button"} {
		t.Run(from, func(t *testing.T) {
			title := "nsgo-modal-focus-" + from
			var root *core.Scope
			var dialog, nested *core.Signal[bool]
			hwnd := startApp(t, title, func(cx *core.Scope) core.Node {
				root, dialog, nested = cx, core.NewSignal(cx, false), core.NewSignal(cx, false)
				var opener core.Ref
				focused := core.NewSignal(cx, "none")
				cx.Effect(func() { cx.SetTitle(title + "|" + focused.Get()) })
				cx.Effect(opener.Focus)
				on := func(id string) func() { return func() { focused.Set(id) } }
				size := core.Style{Width: core.Pt(100), Height: core.Pt(30)}
				first := core.Node(core.Input{Ref: &opener, Style: size, OnFocus: on("opener")})
				if from == "button" {
					first = core.View{Ref: &opener, Style: size, OnPress: func(core.PressEvent) {}, OnFocus: on("opener")}
				}
				return core.View{Children: []core.Node{
					first,
					core.Show{When: dialog.Get, Then: func(cx *core.Scope) core.Node {
						var ok core.Ref
						cx.Effect(ok.Focus)
						return core.Modal{Children: []core.Node{
							core.View{Ref: &ok, Style: size, OnPress: func(core.PressEvent) {}, OnFocus: on("dialog")},
						}}
					}},
					core.Show{When: nested.Get, Then: func(*core.Scope) core.Node {
						return core.Modal{Children: []core.Node{core.Input{AutoFocus: true, Style: size, OnFocus: on("nested")}}}
					}},
				}}
			}, 240, 240)
			for _, step := range []struct {
				set  func()
				want string
			}{
				{func() {}, "opener"},
				{func() { dialog.Set(true) }, "dialog"},
				{func() { nested.Set(true) }, "nested"},
				{func() { nested.Set(false) }, "dialog"},
				{func() { dialog.Set(false) }, "opener"},
			} {
				root.Post(step.set)
				waitForTitle(t, hwnd, title+"|"+step.want, 5*time.Second)
			}
		})
	}
}

// TestPopoverTabOrderFollowsTrigger verifies Tab and Shift+Tab splice a shown
// dialog overlay with ViewProps.TabAfter immediately after its trigger.
func TestPopoverTabOrderFollowsTrigger(t *testing.T) {
	if testing.Short() {
		t.Skip("opens a window")
	}
	const title = "nsgo-popover-tab-order"
	var (
		root *core.Scope
		open *core.Signal[bool]
	)
	hwnd := startApp(t, title, func(cx *core.Scope) core.Node {
		root = cx
		open = core.NewSignal(cx, true)
		var trigger core.Ref
		cx.Effect(func() { cx.SetTitle(fmt.Sprintf("%s|%v", title, open.Get())) })
		btn := core.Style{Width: core.Pt(80), Height: core.Pt(24)}
		return core.View{Style: core.Style{Width: core.Pt(320), Height: core.Pt(200)}, Children: []core.Node{
			core.View{TestID: "before", Role: core.RoleButton, OnPress: func(core.PressEvent) {}, Style: btn},
			core.View{Ref: &trigger, TestID: "trigger", Role: core.RoleButton, OnPress: func(core.PressEvent) {}, Style: btn,
				Children: []core.Node{core.Text{Content: "Open"}}},
			core.Show{When: open.Get, Then: func(*core.Scope) core.Node {
				return core.Overlay{
					Anchor: &trigger, Placement: core.PlaceBottom, Align: core.AlignStart,
					Role: core.RoleDialog, TestID: "popover",
					Style: core.Style{Width: core.Pt(180), Height: core.Pt(100), Background: core.RGB(0xffffff)},
					Children: []core.Node{
						core.View{TestID: "pop-one", Role: core.RoleButton, OnPress: func(core.PressEvent) {}, Style: btn},
						core.Input{TestID: "pop-two", DefaultValue: "hi", Style: btn},
					},
				}
			}},
			core.View{TestID: "after", Role: core.RoleButton, OnPress: func(core.PressEvent) {}, Style: btn},
		}}
	}, 320, 200)
	waitForTitle(t, hwnd, title+"|true", 5*time.Second)

	step := func(back bool, want string) {
		t.Helper()
		onMain(t, hwnd, func(w *window) {
			if !w.tab(back) {
				t.Fatalf("tab(back=%v) returned false, want %s", back, want)
			}
			v := w.focusedView()
			if v == nil || v.viewProps().TestID != want {
				got := "<nil>"
				if v != nil {
					got = v.viewProps().TestID
				}
				t.Fatalf("tab(back=%v) focused %s, want %s", back, got, want)
			}
		})
	}

	for _, want := range []string{"before", "trigger", "pop-one", "pop-two", "after", "before"} {
		step(false, want)
	}
	for _, want := range []string{"after", "pop-two", "pop-one", "trigger", "before"} {
		step(true, want)
	}

	root.Post(func() { open.Set(false) })
	waitForTitle(t, hwnd, title+"|false", 5*time.Second)
	for _, want := range []string{"trigger", "after", "before"} {
		step(false, want)
	}
}
