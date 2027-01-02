//go:build linux && !android

package linux

import (
	"fmt"
	"slices"
	"strings"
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
		cx.OnKeyWith("mod+g", core.KeyOptions{When: core.KeyAlways}, func() {
			field.Focus()
			field.SetSelection(0, 0)
		})
		cx.OnKeyWith("mod+b", core.KeyOptions{When: core.KeyAlways}, button.Focus)
		cx.OnKeyWith("mod+p", core.KeyOptions{When: core.KeyAlways}, plain.Focus)
		cx.OnKeyWith("mod+v", core.KeyOptions{When: core.KeyAlways}, explicit.Focus)
		cx.OnKeyWith("mod+n", core.KeyOptions{When: core.KeyAlways}, field.Blur)
		cx.OnKeyWith("mod+m", core.KeyOptions{When: core.KeyAlways}, func() { focused.Set(focused.Get() + "-checked") })
		cx.OnKeyWith("mod+q", core.KeyOptions{When: core.KeyAlways}, cx.Quit)
		return core.View{Style: core.Style{Width: core.Pt(200), Height: core.Pt(200)}, Children: []core.Node{
			core.Input{TestID: "field", Ref: &field, DefaultValue: "hello", Style: core.Style{Height: core.Pt(30)},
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
	w := startTestWindow(t, programmaticFocusApp(title), Options{Title: title, Width: 200, Height: 200})
	waitForTitle(t, w, title+"|ready|0")
	// The platform reports a key binding by its ID, as it does a matched press.
	key := func(name string) {
		t.Helper()
		w.onLoop(t, func() {
			for _, b := range w.keys {
				if b.Key == name {
					w.engine.Dispatch(driver.Event{Kind: driver.EventKey, Count: b.ID})
					return
				}
			}
			t.Errorf("no binding of %s", name)
		})
	}
	key("mod+f")
	waitForTitle(t, w, title+"|field|0")
	w.onLoop(t, func() {
		v := w.focusedEntry()
		if v == nil {
			t.Error("programmatic focus did not focus the field")
			return
		}
		if start, end := w.selection(v); start != 5 || end != 5 {
			t.Errorf("programmatic focus selection = %d-%d, want 5-5", start, end)
		}
	})
	key("mod+b")
	waitForTitle(t, w, title+"|button|0")
	key("mod+g")
	waitForTitle(t, w, title+"|field|0")
	w.onLoop(t, func() {
		v := w.focusedEntry()
		if v == nil {
			t.Error("programmatic focus did not focus the field")
			return
		}
		if start, end := w.selection(v); start != 0 || end != 0 {
			t.Errorf("focus with SetSelection(0, 0) left %d-%d", start, end)
		}
	})
	key("mod+b")
	waitForTitle(t, w, title+"|button|0")
	var button *view
	w.onLoop(t, func() {
		button = w.focusedView()
		if button == nil || button.viewProps().TestID != "button" || gtkWindowGetFocus(w.toplevel()) != button.widget {
			t.Error("Ref.Focus did not grab the button's GTK widget")
		}
		// A click on empty space or on a view that is no stop leaves a focused control focused, in GTK too, and Return still presses it.
		for _, at := range []driver.Point{{X: 190, Y: 190}, {X: 50, Y: 115}} {
			w.pointerDown(at, 1, 0, 0, 1)
			w.pointerUp(at)
			if w.focusedView() != button || gtkWindowGetFocus(w.toplevel()) != button.widget {
				t.Errorf("a click at %v dropped the focused button", at)
			}
		}
		if !w.controlKey(gdkReturn, 0, false) {
			t.Error("Return did not press the button after the clicks")
		}
		// The keymap has Return before the focused button: a binding that yields it to the button leaves it, one that does not takes it.
		keys := w.keys
		w.setKeymap([]driver.KeyBinding{{Key: "enter", Yields: driver.KeyUsePress}})
		if w.shortcut(0, gdkReturn, 0, false) {
			t.Error("a binding that yields Return to a focused button took it")
		}
		w.setKeymap([]driver.KeyBinding{{Key: "enter"}})
		if !w.shortcut(0, gdkReturn, 0, false) {
			t.Error("a binding that does not yield Return left it to the focused button")
		}
		w.setKeymap(keys)
		for _, key := range []uint32{gdkSpace, gdkReturn} {
			keyPressedCallback(0, key, key, 0, w.handle)
			// Repeated keydowns must not press again.
			keyPressedCallback(0, key, key, 0, w.handle)
			keyReleasedCallback(0, key, key, 0, w.handle)
		}
	})
	waitForTitle(t, w, title+"|button|3")
	w.onLoop(t, func() {
		if button.viewStyle().Background != driver.RGB(0x123456) {
			t.Errorf("focus-visible background = %#x", button.viewStyle().Background)
		}
	})
	key("mod+p")
	key("mod+n")
	key("mod+m")
	waitForTitle(t, w, title+"|button-checked|3")
	key("mod+v")
	waitForTitle(t, w, title+"|explicit|3")
	w.onLoop(t, func() {
		v := w.focusedView()
		if v == nil || v.viewProps().TestID != "explicit" || gtkWindowGetFocus(w.toplevel()) != v.widget {
			t.Error("Ref.Focus did not focus the explicit stop")
		}
		if !w.tab(false) || w.focusedView() == nil || w.focusedView().viewProps().TestID != "field" {
			t.Error("Tab did not wrap to the input")
		}
		if !w.tab(true) || w.focusedView() != v {
			t.Error("Shift+Tab did not return to the explicit stop")
		}
		// A click outside a focused field still blurs it.
		if !w.tab(false) || w.focusedView() == nil || w.focusedView().viewProps().TestID != "field" {
			t.Error("Tab did not focus the input")
			return
		}
		w.pointerDown(driver.Point{X: 190, Y: 190}, 1, 0, 0, 1)
		w.pointerUp(driver.Point{X: 190, Y: 190})
		if w.focusedView() != nil || gtkWindowGetFocus(w.toplevel()) != 0 {
			t.Error("a click on empty space left the input focused")
		}
	})
}

func TestEmbeddedClickKeepsControlFocus(t *testing.T) {
	if testing.Short() {
		t.Skip("opens a window")
	}
	host := startTestWindow(t, func(*core.Scope) core.Node { return core.View{} }, Options{Width: 200, Height: 300})
	var embedded *View
	host.onLoop(t, func() {
		var err error
		embedded, err = NewView(func(*core.Scope) core.Node {
			return core.View{Style: core.Style{Width: core.Pt(160), Height: core.Pt(100)}, Children: []core.Node{
				core.View{TestID: "button", Style: core.Style{Width: core.Pt(60), Height: core.Pt(30)}, OnPress: func(core.PressEvent) {}},
			}}
		}, Options{})
		if err != nil {
			t.Error(err)
			return
		}
		gtkWidgetSetSizeRequest(embedded.Handle(), 160, 100)
		gtkBoxAppend(host.box, embedded.Handle())
	})
	if embedded == nil {
		t.Fatal("the embedded view did not open")
	}
	surface := embedded.Handle()
	t.Cleanup(func() {
		host.onLoop(t, func() {
			embedded.Close()
			gtkWidgetUnparent(surface)
		})
	})
	var button *view
	for deadline := time.Now().Add(5 * time.Second); button == nil; time.Sleep(10 * time.Millisecond) {
		host.onLoop(t, func() {
			for _, v := range embedded.w.views {
				if v != nil && v.viewProps().TestID == "button" && v.widget != 0 {
					button = v
				}
			}
		})
		if button == nil && time.Now().After(deadline) {
			t.Fatal("the embedded app did not mount")
		}
	}
	host.onLoop(t, func() {
		w := embedded.w
		click := func() {
			gesture := gtkGestureClickNew()
			clickPressedCallback(gesture, 1, 150, 90, w.handle)
			gObjectUnref(gesture)
		}
		w.focusView(button)
		if w.focusedView() != button || gtkWindowGetFocus(w.toplevel()) != button.widget {
			t.Error("focusView did not focus the embedded button")
			return
		}
		// The press on empty space leaves the focused control's GTK focus alone instead of moving it to the surface.
		click()
		if w.focusedView() != button || gtkWindowGetFocus(w.toplevel()) != button.widget {
			t.Error("a click on empty space blurred the embedded button")
		}
		// With nothing focused, the press still gives the surface the keys.
		w.focusEntry(nil)
		click()
		if gtkWindowGetFocus(w.toplevel()) != surface {
			t.Error("a click did not focus the embedded surface")
		}
	})
}

// modalFocus is an app with an opener before a field and a dialog the opener's press shows, with a stop that closes it, one that opens a second dialog over it, and an optional field that focuses itself as it mounts.
type modalFocus struct {
	root                                           *core.Scope
	open, nested, autoField, removed, hidden, stop *core.Signal[bool]
	noAutoFocus                                    bool // the dialog opens with nothing focused
}

func (m *modalFocus) app(title string) func(*core.Scope) core.Node {
	return func(cx *core.Scope) core.Node {
		m.root = cx
		m.open, m.nested, m.autoField = core.NewSignal(cx, false), core.NewSignal(cx, false), core.NewSignal(cx, false)
		m.removed, m.hidden, m.stop = core.NewSignal(cx, false), core.NewSignal(cx, false), core.NewSignal(cx, true)
		var opener, field core.Ref
		focused, presses := core.NewSignal(cx, "none"), core.NewSignal(cx, 0)
		cx.Effect(func() { cx.SetTitle(fmt.Sprintf("%s|%s|%d", title, focused.Get(), presses.Get())) })
		cx.OnKeyWith("mod+b", core.KeyOptions{When: core.KeyAlways}, opener.Focus)
		cx.OnKeyWith("mod+f", core.KeyOptions{When: core.KeyAlways}, field.Focus)
		// OnFocus names the view that took the focus, OnBlur the one that lost it.
		heard := func(id string) (func(), func()) {
			return func() { focused.Set(id) }, func() { focused.Set("-" + id) }
		}
		stop := func(id string, press func()) core.Node {
			onFocus, onBlur := heard(id)
			return core.View{TestID: id, Style: core.Style{Width: core.Pt(80), Height: core.Pt(30)},
				OnFocus: onFocus, OnBlur: onBlur, OnPress: func(core.PressEvent) { press() }}
		}
		openerFocus, openerBlur := heard("opener")
		fieldFocus, fieldBlur := heard("field")
		autoFocus, autoBlur := heard("auto")
		return core.View{Style: core.Style{Width: core.Pt(240), Height: core.Pt(240)}, Children: []core.Node{
			core.View{StyleFunc: func() core.Style {
				if m.hidden.Get() {
					return core.Style{Display: core.DisplayNone}
				}
				return core.Style{}
			}, Children: []core.Node{
				core.Show{When: func() bool { return !m.removed.Get() }, Then: func(*core.Scope) core.Node {
					return core.View{TestID: "opener", Ref: &opener, Style: core.Style{Width: core.Pt(120), Height: core.Pt(40)},
						Focusable: m.stop.Get, OnFocus: openerFocus, OnBlur: openerBlur,
						OnPress: func(core.PressEvent) {
							presses.Update(func(n int) int { return n + 1 })
							m.open.Set(true)
						}}
				}},
			}},
			core.Input{TestID: "field", Ref: &field, DefaultValue: "hello", Style: core.Style{Height: core.Pt(30)}, OnFocus: fieldFocus, OnBlur: fieldBlur},
			core.Show{When: m.open.Get, Then: func(*core.Scope) core.Node {
				return core.Modal{NoAutoFocus: m.noAutoFocus, Children: []core.Node{core.View{Style: core.Style{Width: core.Pt(200), Height: core.Pt(140)}, Children: []core.Node{
					stop("close", func() { m.open.Set(false) }),
					stop("inner", func() { m.nested.Set(true) }),
					core.Show{When: m.autoField.Get, Then: func(*core.Scope) core.Node {
						return core.Input{TestID: "auto", AutoFocus: true, Style: core.Style{Height: core.Pt(30)}, OnFocus: autoFocus, OnBlur: autoBlur}
					}},
				}}}}
			}},
			core.Show{When: m.nested.Get, Then: func(*core.Scope) core.Node {
				return core.Modal{Children: []core.Node{stop("close2", func() { m.nested.Set(false) })}}
			}},
		}}
	}
}

func (m *modalFocus) set(s *core.Signal[bool], on bool) { m.root.Post(func() { s.Set(on) }) }

// startModalFocus opens the app and waits for it to show.
func startModalFocus(t *testing.T, name string, noAutoFocus bool) (*window, *modalFocus, func(string)) {
	t.Helper()
	title := "nsgo-modal-focus-" + name
	m := &modalFocus{noAutoFocus: noAutoFocus}
	w := startTestWindow(t, m.app(title), Options{Title: title, Width: 240, Height: 240})
	waitForTitle(t, w, title+"|none|0")
	return w, m, func(want string) { t.Helper(); waitForTitle(t, w, title+"|"+want) }
}

// bound reports a key binding by its ID, as the platform reports a matched press.
func (w *window) bound(t *testing.T, name string) {
	t.Helper()
	w.onLoop(t, func() {
		for _, b := range w.keys {
			if b.Key == name {
				w.engine.Dispatch(driver.Event{Kind: driver.EventKey, Count: b.ID})
				return
			}
		}
		t.Errorf("no binding of %s", name)
	})
}

// pressReturn presses and releases Return on the window's key controller.
func (w *window) pressReturn(t *testing.T) {
	t.Helper()
	w.onLoop(t, func() {
		keyPressedCallback(0, gdkReturn, gdkReturn, 0, w.handle)
		keyReleasedCallback(0, gdkReturn, gdkReturn, 0, w.handle)
	})
}

// focusedID returns the test ID of the view with the keyboard focus, checked against the GTK window's own focus.
func (w *window) focusedID(t *testing.T) string {
	t.Helper()
	var id string
	w.onLoop(t, func() {
		v := w.focusedView()
		if v == nil {
			return
		}
		id = v.viewProps().TestID
		// A field's focus is on the text widget inside its editor.
		for f := gtkWindowGetFocus(w.toplevel()); f != v.widget; f = gtkWidgetGetParent(f) {
			if f == 0 {
				t.Errorf("%s has the focus but not its GTK widget", id)
				return
			}
		}
	})
	return id
}

// coveredIDs returns the test IDs of the views kept to get the focus back.
func (w *window) coveredIDs(t *testing.T) []string {
	t.Helper()
	var ids []string
	w.onLoop(t, func() {
		for _, v := range w.covered {
			ids = append(ids, v.viewProps().TestID)
		}
	})
	return ids
}

// waitForModals waits until n modals show.
func (w *window) waitForModals(t *testing.T, n int) {
	t.Helper()
	deadline := time.Now().Add(10 * time.Second)
	for {
		var got int
		w.onLoop(t, func() {
			var walk func(*view)
			walk = func(v *view) {
				if v.kind == driver.KindModal && !v.deleted {
					got++
				}
				for _, c := range v.children {
					walk(c)
				}
			}
			if r := w.view(w.root); r != nil {
				walk(r)
			}
		})
		if got == n {
			return
		}
		if time.Now().After(deadline) {
			t.Fatalf("%d modals show, want %d", got, n)
		}
		time.Sleep(10 * time.Millisecond)
	}
}

func TestControlFocusReturnsAfterModal(t *testing.T) {
	w, m, want := startModalFocus(t, "control", false)
	w.bound(t, "mod+b")
	want("opener|0")
	// Return presses the focused opener, whose dialog covers it and focuses its own first stop.
	w.pressReturn(t)
	want("close|1")
	if id, covered := w.focusedID(t), w.coveredIDs(t); id != "close" || !slices.Equal(covered, []string{"opener"}) {
		t.Fatalf("under the dialog the focus is on %q and %q are kept, want the dialog's first stop and the opener", id, covered)
	}
	// Return on it closes the dialog.
	w.pressReturn(t)
	want("opener|1")
	if id, covered := w.focusedID(t), w.coveredIDs(t); id != "opener" || len(covered) != 0 {
		t.Fatalf("after the dialog the focus is on %q and %q are kept, want the opener and none", id, covered)
	}
	// Return presses the opener again.
	w.pressReturn(t)
	want("close|2")
	m.set(m.open, false)
	want("opener|2")
}

func TestFocusReturnsThroughNestedModals(t *testing.T) {
	w, m, want := startModalFocus(t, "nested", false)
	w.bound(t, "mod+b")
	want("opener|0")
	w.pressReturn(t)
	want("close|1")
	w.onLoop(t, func() { w.tab(false) })
	want("inner|1")
	w.pressReturn(t)
	want("close2|1")
	if covered := w.coveredIDs(t); !slices.Equal(covered, []string{"opener", "inner"}) {
		t.Fatalf("under two dialogs %q are kept, want the opener and the inner stop", covered)
	}
	w.pressReturn(t)
	want("inner|1")
	m.set(m.open, false)
	want("opener|1")
	if id := w.focusedID(t); id != "opener" {
		t.Fatalf("after both dialogs the focus is on %q", id)
	}
}

func TestFocusReturnsPastAModalThatFocusesItsField(t *testing.T) {
	w, m, want := startModalFocus(t, "autofocus", false)
	w.bound(t, "mod+b")
	want("opener|0")
	m.root.Post(func() { m.autoField.Set(true); m.open.Set(true) })
	want("auto|0")
	if covered := w.coveredIDs(t); !slices.Equal(covered, []string{"opener"}) {
		t.Fatalf("a dialog that focused its field kept %q, want the opener", covered)
	}
	m.set(m.open, false)
	want("opener|0")
}

func TestFieldFocusReturnsAfterModal(t *testing.T) {
	for _, tc := range []struct {
		name, title, focused string
		noAutoFocus          bool
	}{
		{"field", "close|0", "close", false},
		{"field-no-auto-focus", "-field|0", "", true}, // none: keys would reach the covered field
	} {
		t.Run(tc.name, func(t *testing.T) {
			w, m, want := startModalFocus(t, tc.name, tc.noAutoFocus)
			w.bound(t, "mod+f")
			want("field|0")
			m.set(m.open, true)
			want(tc.title)
			if id := w.focusedID(t); id != tc.focused {
				t.Fatalf("under the dialog the focus is on %q, want %q", id, tc.focused)
			}
			m.set(m.open, false)
			want("field|0")
			if id := w.focusedID(t); id != "field" {
				t.Fatalf("after the dialog the focus is on %q", id)
			}
			var focused bool
			var s, e int
			w.onLoop(t, func() {
				if v := w.focusedEntry(); v != nil {
					focused = true
					s, e = w.selection(v)
				}
			})
			if !focused {
				t.Fatal("after the dialog focusedEntry is nil")
			}
			if s != 5 || e != 5 {
				t.Fatalf("after the dialog selection = %d-%d, want 5-5", s, e)
			}
		})
	}
}

func TestCoveredFocusIsForgottenWhenItGoes(t *testing.T) {
	for _, gone := range []string{"removed", "hidden", "no stop"} {
		t.Run(gone, func(t *testing.T) {
			w, m, want := startModalFocus(t, strings.ReplaceAll(gone, " ", "-"), false)
			w.bound(t, "mod+b")
			want("opener|0")
			m.set(m.open, true)
			want("close|0")
			m.root.Post(func() {
				switch gone {
				case "removed":
					m.removed.Set(true)
				case "hidden":
					m.hidden.Set(true)
				default:
					m.stop.Set(false)
				}
			})
			deadline := time.Now().Add(10 * time.Second)
			for len(w.coveredIDs(t)) != 0 {
				if time.Now().After(deadline) {
					t.Fatalf("the %s opener is still kept", gone)
				}
				time.Sleep(10 * time.Millisecond)
			}
			m.root.Post(func() { m.open.Set(false); m.hidden.Set(false); m.stop.Set(true) })
			w.waitForModals(t, 0)
			want("-close|0")
			if id := w.focusedID(t); id != "" {
				t.Fatalf("the %s opener's dialog gave the focus to %q", gone, id)
			}
		})
	}
}

func TestTabTraversesCanvasParts(t *testing.T) {
	const title = "nsgo-canvas-tab"
	w := startTestWindow(t, func(cx *core.Scope) core.Node {
		cx.SetTitle(title + "-ready")
		return core.View{Children: []core.Node{
			core.Input{TestID: "field", Style: core.Style{Height: core.Pt(30)}},
			core.Canvas{Style: core.Style{Width: core.Pt(160), Height: core.Pt(120)}, Draw: func(d *core.Drawing, _ core.Size) {
				for i, part := range []core.CanvasNode{
					{ID: "volume", Role: core.RoleAdjustable},
					{ID: "disabled", Role: core.RoleButton, Disabled: true},
					{ID: "status", Role: core.RoleStatus},
					{ID: "mute", Role: core.RoleCheckbox},
				} {
					part.Bounds = core.Bounds{Origin: core.Point{Y: core.Points(i * 30)}, Size: core.Size{Width: 140, Height: 28}}
					d.Node(part)
				}
			}},
			core.View{TestID: "after", Focusable: func() bool { return true }, Style: core.Style{Height: core.Pt(30)}},
		}}
	}, Options{Title: title, Width: 220, Height: 220})
	waitForTitle(t, w, title+"-ready")
	w.onLoop(t, func() {
		step := func(back bool, want string) {
			t.Helper()
			if !w.tab(back) {
				t.Errorf("Tab backwards=%t was not handled", back)
				return
			}
			got := ""
			if _, p := w.focusedCanvasPart(); p != nil {
				got = p.node.NodeID()
				if gtkWindowGetFocus(w.toplevel()) != p.widget {
					t.Errorf("GTK focus is not on %q", got)
				}
			} else if v := w.focusedView(); v != nil {
				got = v.viewProps().TestID
			}
			if got != want {
				t.Errorf("Tab backwards=%t focused %q, want %q", back, got, want)
			}
		}
		for _, id := range []string{"field", "volume", "mute", "after", "field"} {
			step(false, id)
		}
		for _, id := range []string{"after", "mute", "volume", "field"} {
			step(true, id)
		}
	})
}

func TestTabStopsStayFocusableWithoutInitialMapFocus(t *testing.T) {
	const title = "nsgo-focusable-stops"
	var root *core.Scope
	var disabled, roving, modalOpen *core.Signal[bool]
	w := startTestWindow(t, func(cx *core.Scope) core.Node {
		root = cx
		focused := core.NewSignal(cx, "none")
		disabled = core.NewSignal(cx, false)
		roving = core.NewSignal(cx, true)
		modalOpen = core.NewSignal(cx, false)
		cx.Effect(func() {
			cx.SetTitle(fmt.Sprintf("%s|%s|%v|%v|%v", title, focused.Get(), disabled.Get(), roving.Get(), modalOpen.Get()))
		})
		return core.View{Style: core.Style{Width: core.Pt(220), Height: core.Pt(220)}, Children: []core.Node{
			core.Input{TestID: "field", Style: core.Style{Height: core.Pt(30)},
				OnFocus: func() { focused.Set("field") }},
			core.View{TestID: "button", Disabled: disabled.Get, Style: core.Style{Width: core.Pt(100), Height: core.Pt(30)},
				OnFocus: func() { focused.Set("button") },
				OnPress: func(core.PressEvent) {}},
			core.View{TestID: "explicit", Focusable: roving.Get, Style: core.Style{Width: core.Pt(100), Height: core.Pt(30)},
				OnFocus: func() { focused.Set("explicit") }},
			core.View{TestID: "plain", Style: core.Style{Width: core.Pt(100), Height: core.Pt(30)}},
			core.View{TestID: "nofocus", NoFocus: true, Style: core.Style{Width: core.Pt(100), Height: core.Pt(30)},
				OnPress: func(core.PressEvent) {}},
			core.Show{When: modalOpen.Get, Then: func(*core.Scope) core.Node {
				return core.Modal{Children: []core.Node{
					core.View{TestID: "modal-stop", Style: core.Style{Width: core.Pt(100), Height: core.Pt(30)},
						OnPress: func(core.PressEvent) {}},
				}}
			}},
		}}
	}, Options{Title: title, Width: 220, Height: 220})
	waitForTitle(t, w, title+"|none|false|true|false")

	viewByID := func(id string) *view {
		for _, v := range w.views {
			if v != nil && !v.deleted && v.viewProps().TestID == id {
				return v
			}
		}
		return nil
	}
	checkFocusable := func(stage string, id string, want bool) {
		t.Helper()
		v := viewByID(id)
		if v == nil {
			t.Errorf("%s: missing view %q", stage, id)
			return
		}
		widget := v.widget
		if v.kind == driver.KindInput {
			if gtkWidgetGetFocusable(v.widget) != 0 {
				t.Errorf("%s: input %q outer widget is focusable", stage, id)
			}
			widget = w.inputFocusWidget(v)
		}
		if got := gtkWidgetGetFocusable(widget) != 0; got != want {
			t.Errorf("%s: %q focusable = %v, want %v", stage, id, got, want)
		}
	}

	// Initial map: no widget takes spurious focus, while every active Tab stop is focusable.
	w.onLoop(t, func() {
		if f := gtkWindowGetFocus(w.toplevel()); f != 0 || w.focusedView() != nil {
			t.Errorf("initial window map focused %#x (%v), want none", f, w.focusedView())
		}
		checkFocusable("initial", "field", true)
		checkFocusable("initial", "button", true)
		checkFocusable("initial", "explicit", true)
		checkFocusable("initial", "plain", false)
		checkFocusable("initial", "nofocus", false)

		// Hiding and presenting the window again must not steal initial focus onto a stop.
		gtkWidgetSetVisible(w.win, 0)
		gtkWidgetSetVisible(w.win, 1)
		gtkWindowPresent(w.win)
		if f := gtkWindowGetFocus(w.toplevel()); f != 0 || w.focusedView() != nil {
			t.Errorf("re-presenting window focused %#x (%v), want none", f, w.focusedView())
		}

		// Tabbing across stops keeps every stop focusable after focus moves on.
		if !w.tab(false) || w.focusedView() == nil || w.focusedView().viewProps().TestID != "field" {
			t.Error("first Tab did not focus field")
		}
		checkFocusable("field focused", "button", true)
		checkFocusable("field focused", "explicit", true)

		if !w.tab(false) || w.focusedView() == nil || w.focusedView().viewProps().TestID != "button" {
			t.Error("second Tab did not focus button")
		}
		checkFocusable("button focused", "field", true)
		checkFocusable("button focused", "button", true)
		checkFocusable("button focused", "explicit", true)

		if !w.tab(false) || w.focusedView() == nil || w.focusedView().viewProps().TestID != "explicit" {
			t.Error("third Tab did not focus explicit")
		}
		checkFocusable("explicit focused", "button", true)
		checkFocusable("explicit focused", "explicit", true)
	})

	// Disabling button and clearing roving focusable removes GTK focusable immediately.
	root.Post(func() {
		disabled.Set(true)
		roving.Set(false)
	})
	waitForTitle(t, w, title+"|explicit|true|false|false")
	w.onLoop(t, func() {
		checkFocusable("disabled+roving-off", "field", true)
		checkFocusable("disabled+roving-off", "button", false)
		checkFocusable("disabled+roving-off", "explicit", false)
	})

	// Re-enabling stops and opening a modal restricts focusability to the modal.
	root.Post(func() {
		disabled.Set(false)
		roving.Set(true)
		modalOpen.Set(true)
	})
	waitForTitle(t, w, title+"|explicit|false|true|true")
	w.waitForModals(t, 1)
	w.onLoop(t, func() {
		checkFocusable("modal open", "field", false)
		checkFocusable("modal open", "button", false)
		checkFocusable("modal open", "explicit", false)
		checkFocusable("modal open", "modal-stop", true)
	})

	// Closing the modal restores outer stops as focusable.
	root.Post(func() { modalOpen.Set(false) })
	waitForTitle(t, w, title+"|explicit|false|true|false")
	w.waitForModals(t, 0)
	w.onLoop(t, func() {
		checkFocusable("modal closed", "field", true)
		checkFocusable("modal closed", "button", true)
		checkFocusable("modal closed", "explicit", true)
	})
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
	w := startTestWindow(t, func(cx *core.Scope) core.Node {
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
	}, Options{Title: title, Width: 320, Height: 200})
	waitForTitle(t, w, title+"|true")

	step := func(back bool, want string) {
		t.Helper()
		w.onLoop(t, func() {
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
	waitForTitle(t, w, title+"|false")
	for _, want := range []string{"trigger", "after", "before"} {
		step(false, want)
	}
}
