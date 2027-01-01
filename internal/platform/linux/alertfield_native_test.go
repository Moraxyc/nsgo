//go:build linux && !android

package linux

import (
	"testing"
	"time"

	"github.com/ebitengine/purego"

	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/internal/driver"
)

// alertAnswer is what a field's alert answered with: the action's index and the field's text as the app reads it.
type alertAnswer struct {
	index int
	text  string
}

// showAlertField shows an alert with in as its field over a new window and gives it the X keyboard.
func showAlertField(t *testing.T, title string, in core.AlertInput) (w *window, x *xtest, answered chan alertAnswer) {
	t.Helper()
	if testing.Short() {
		t.Skip("opens a window")
	}
	answered = make(chan alertAnswer, 1)
	var scope *core.Scope
	w = startTestWindow(t, func(cx *core.Scope) core.Node {
		scope = cx
		cx.SetTitle(title)
		return core.View{}
	}, Options{Title: title, Width: 340, Height: 300})
	waitForTitle(t, w, title)
	x = newXTest(t, w)
	scope.Post(func() {
		scope.ShowAlert(core.AlertConfig{Title: "Rename", Message: "Name the trip", Input: &in,
			Actions: []core.AlertAction{{Label: "Cancel", Role: core.AlertCancel}, {Label: "Copy"}, {Label: "Save"}}},
			func(i int) { answered <- alertAnswer{i, in.Value} })
	})
	waitFrameCondition(t, "the alert shows no field", func() (ok bool) {
		w.onLoop(t, func() { ok = w.alertField != nil && gtkWidgetGetMapped(w.alertField.dialog) != 0 })
		return
	})
	x.focusAlert()
	return w, x, answered
}

// focusAlert gives the alert showing the X keyboard, as a window manager does.
func (x *xtest) focusAlert() {
	x.t.Helper()
	for deadline := time.Now().Add(5 * time.Second); ; {
		active := false
		x.w.onLoop(x.t, func() {
			f := x.w.alertField
			if active = windowActive(f.dialog); !active {
				x.setFocus(x.dpy, x.gdkX11SurfaceXID(gtkNativeGetSurface(f.dialog)), 2, 0)
			}
		})
		x.settle()
		if active {
			return
		}
		if time.Now().After(deadline) {
			x.t.Skip("another window keeps the keyboard")
		}
	}
}

func (x *xtest) alertText() (s string) {
	x.w.onLoop(x.t, func() { s = x.w.alertField.text })
	return s
}

func takeAnswer(t *testing.T, answered chan alertAnswer) alertAnswer {
	t.Helper()
	select {
	case a := <-answered:
		return a
	case <-time.After(5 * time.Second):
		t.Fatal("the alert was not answered")
		return alertAnswer{}
	}
}

// TestAlertFieldTypesAndAnswers types into an alert's field with a real keyboard, without a click first, and answers with Return.
func TestAlertFieldTypesAndAnswers(t *testing.T) {
	w, x, answered := showAlertField(t, "nsgo-alert-field", core.AlertInput{Value: "Trip"})
	x.typeText("ab")
	if got := x.alertText(); got != "Tripab" {
		t.Fatalf("the field holds %q, want what was typed after its text", got)
	}
	x.press('a', xkControl)
	x.press('x', xkControl)
	if got := x.alertText(); got != "" {
		t.Fatalf("Ctrl+X left %q", got)
	}
	x.press('v', xkControl)
	x.press('v', xkControl)
	waitFrameCondition(t, "Ctrl+V pasted nothing", func() bool { return x.alertText() == "TripabTripab" })
	x.press(xkRet)
	if got := takeAnswer(t, answered); got != (alertAnswer{2, "TripabTripab"}) {
		t.Fatalf("Return answered %+v, want Save, the last default action, with the text", got)
	}
	w.onLoop(t, func() {
		if w.alertField != nil {
			t.Error("the answered alert kept its field")
		}
	})
}

// TestAlertFieldRequired keeps every action but the cancel one disabled while a required field is empty.
func TestAlertFieldRequired(t *testing.T) {
	w, x, answered := showAlertField(t, "nsgo-alert-required", core.AlertInput{Value: "Trip", Placeholder: "Trip's name", SelectAll: true, Required: true})
	var button func(dialog uintptr, response int32) uintptr
	purego.RegisterLibFunc(&button, gtkLib, "gtk_dialog_get_widget_for_response")
	var sensitive func(uintptr) int32
	purego.RegisterLibFunc(&sensitive, gtkLib, "gtk_widget_is_sensitive")
	enabled := func() (on [3]bool) {
		w.onLoop(t, func() {
			for i := range on {
				on[i] = sensitive(button(w.alertField.dialog, int32(i))) != 0
			}
		})
		return
	}
	if on := enabled(); on != [3]bool{true, true, true} {
		t.Fatalf("enabled with text: %v", on)
	}
	x.press(xkBack) // the selected text goes
	if got, on := x.alertText(), enabled(); got != "" || on != [3]bool{true, false, false} {
		t.Fatalf("with %q in the field, enabled: %v, want Cancel alone", got, on)
	}
	x.press(xkRet)
	select {
	case a := <-answered:
		t.Fatalf("Return answered %+v while the field was empty", a)
	case <-time.After(300 * time.Millisecond):
	}
	x.typeText("b")
	if on := enabled(); on != [3]bool{true, true, true} {
		t.Fatalf("enabled once typed: %v", on)
	}
	x.press(xkEsc)
	if got := takeAnswer(t, answered); got != (alertAnswer{0, "b"}) {
		t.Fatalf("Escape answered %+v, want Cancel with the text", got)
	}
}

// TestAlertFieldIsNamed reads the field's accessible name: its placeholder, else the alert's title.
func TestAlertFieldIsNamed(t *testing.T) {
	if testing.Short() {
		t.Skip("opens a window")
	}
	w := startTestWindow(t, func(*core.Scope) core.Node { return core.View{} }, Options{Title: "nsgo-alert-named", Width: 300, Height: 200})
	var check func(accessible uintptr, property int32, value *byte) uintptr
	purego.RegisterLibFunc(&check, gtkLib, "gtk_test_accessible_check_property")
	for _, tc := range []struct{ placeholder, want string }{{"Trip's name", "Trip's name"}, {"", "Rename"}} {
		w.onLoop(t, func() {
			w.showAlert(&driver.AlertConfig{ID: 1, Title: "Rename", Cancelable: true, Actions: []driver.AlertAction{{Label: "Save"}},
				Input: &driver.AlertInput{Placeholder: tc.placeholder}})
			if w.alertField == nil {
				t.Error("the alert shows no field")
				return
			}
			if bad := check(w.alertField.entry, accEnums.propLabel, cstr(tc.want)); bad != 0 {
				t.Errorf("the field is named %s, want %q", goString(bad), tc.want)
			}
			gtkWindowClose(w.alertField.dialog)
		})
		waitFrameCondition(t, "the alert stayed open", func() (gone bool) {
			w.onLoop(t, func() { gone = !w.alerting })
			return
		})
	}
}

// TestAlertFieldComposesWithIBus types Chinese into an alert's field through a real input method (needsIBus).
func TestAlertFieldComposesWithIBus(t *testing.T) {
	needsIBus(t)
	_, x, answered := showAlertField(t, "nsgo-alert-ibus", core.AlertInput{Required: true})
	x.press('a')
	time.Sleep(200 * time.Millisecond)
	x.press(' ')
	waitFrameCondition(t, "the input method committed nothing", func() bool { return x.alertText() == "日" })
	x.press(xkRet)
	if got := takeAnswer(t, answered); got != (alertAnswer{2, "日"}) {
		t.Fatalf("Return answered %+v, want Save with 日", got)
	}
}

// TestAlertFieldSecure hides a secure field's text on the screen and from AT-SPI, and keeps it off the clipboard.
func TestAlertFieldSecure(t *testing.T) {
	w, x, answered := showAlertField(t, "nsgo-alert-secure", core.AlertInput{Value: "hunter", Secure: true})
	var visible func(uintptr) int32
	purego.RegisterLibFunc(&visible, gtkLib, "gtk_entry_get_visibility")
	var purpose func(uintptr) int32
	purego.RegisterLibFunc(&purpose, gtkLib, "gtk_entry_get_input_purpose")
	var hints func(uintptr) int32
	purego.RegisterLibFunc(&hints, gtkLib, "gtk_entry_get_input_hints")
	w.onLoop(t, func() {
		e := w.alertField.entry
		if v, p, h := visible(e), purpose(e), hints(e); v != 0 || p != purposePassword || h != hintNoSpellcheck {
			t.Errorf("visible %d, purpose %d, hints %d; want a hidden password without spelling", v, p, h)
		}
		w.setClipboard("keep")
	})
	x.typeText("b")
	x.press('a', xkControl)
	x.press('c', xkControl)
	x.press('x', xkControl)
	if got := x.alertText(); got != "hunterb" {
		t.Errorf("Ctrl+X left %q", got)
	}
	x.press(xkEnd)
	x.press('v', xkControl)
	waitFrameCondition(t, "the clipboard no longer holds what was there before", func() bool { return x.alertText() == "hunterbkeep" })
	x.press(xkRet)
	if got := takeAnswer(t, answered); got != (alertAnswer{2, "hunterbkeep"}) {
		t.Fatalf("Return answered %+v, want Save with the text", got)
	}
}
