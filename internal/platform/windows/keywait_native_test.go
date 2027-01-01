//go:build windows

package windows

import (
	"testing"
	"time"

	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/internal/driver"
)

// TestValueWaitsForTheInputMethodsKey sets a value while TSF's input method has a key and none of its composition shows yet, and checks that the value waits: that it does not take the composition's first letter (#7064), and that it is set once the key turns out to start nothing.
func TestValueWaitsForTheInputMethodsKey(t *testing.T) {
	if testing.Short() {
		t.Skip("opens a window")
	}
	if !richEditAvailable() {
		t.Skip("no RichEdit")
	}
	const key, lParam = 'N', 0x310001
	press := func(w *window, in *textInput) {
		if in.re.tsfKeys == nil {
			t.Fatal("the field does not hear of TSF's keys")
		}
		// As TSF does, which calls it only for keys the message loop takes.
		tsfKeySinkOnKeyTraceDown(in.re.tsfKeys, key, lParam)
		in.setValue("X", in.fs.Count)
		in.setSelection(driver.TextRange{}, in.fs.Count+1)
		if got := in.re.getText(); got != "ab" {
			t.Errorf("with the key at the input method the text is %q, want ab", got)
		}
	}
	for _, test := range []struct {
		name string
		do   func(w *window, in *textInput, service *tsfTestService) error
		// want is the text before and after the composition ends, if one started.
		want, end string
	}{
		{"composition", func(w *window, in *textInput, service *tsfTestService) error {
			press(w, in)
			return service.compose("n")
		}, "abn", "abn"},
		{"composition started, not reported", func(w *window, in *textInput, service *tsfTestService) error {
			err := service.compose("n")
			in.setValue("X", in.fs.Count)
			return err
		}, "abn", "abn"},
		{"selection alone", func(w *window, in *textInput, service *tsfTestService) error {
			tsfKeySinkOnKeyTraceDown(in.re.tsfKeys, key, lParam)
			in.setSelection(driver.TextRange{}, in.fs.Count+1)
			return service.compose("n")
		}, "abn", "abn"},
		{"edited", func(w *window, in *textInput, _ *tsfTestService) error {
			press(w, in)
			in.setSelection(driver.TextRange{}, 0) // without a count, which is of the text it came in
			in.re.typeText(".")                    // as an input method inserts a punctuation mark at once
			if s, e := in.re.getSel(); s != 3 || e != 3 {
				t.Errorf("after the edit the selection is %d to %d, want 3", s, e)
			}
			return nil
		}, "ab.", ""},
		{"released", func(w *window, in *textInput, _ *tsfTestService) error {
			press(w, in)
			tsfKeySinkOnKeyTraceUp(in.re.tsfKeys, key, lParam)
			return nil
		}, "X", ""},
		{"a value after the selection", func(w *window, in *textInput, _ *tsfTestService) error {
			press(w, in)
			in.setValue("XY", in.fs.Count)
			tsfKeySinkOnKeyTraceUp(in.re.tsfKeys, key, lParam)
			if got := in.fs.Selection(); in.re.getText() == "XY" && got.Start == 0 {
				t.Errorf("the selection %v from before the value is selected in it", got)
			}
			return nil
		}, "XY", ""},
		{"left alone", func(w *window, in *textInput, _ *tsfTestService) error {
			press(w, in)
			w.keyArrived(wmKeyDown, key)
			if got := in.re.getText(); got != "X" {
				t.Errorf("as the key types the text is %q, want X", got)
			}
			return nil
		}, "X", ""},
		{"held down", func(w *window, in *textInput, _ *tsfTestService) error {
			press(w, in)
			return nil
		}, "X", ""},
		{"blur", func(w *window, in *textInput, _ *tsfTestService) error {
			press(w, in)
			w.setFocus(nil)
			if got := in.re.getText(); got != "X" {
				t.Errorf("after the blur the text is %q, want X", got)
			}
			return nil
		}, "X", ""},
	} {
		t.Run(test.name, func(t *testing.T) {
			hwnd := startApp(t, "nsgo-key-wait", func(cx *core.Scope) core.Node {
				value := core.NewSignal(cx, "ab")
				return core.Input{Value: value.Get, AutoFocus: true, OnChange: value.Set, Style: core.Style{Width: driver.Pt(300), Height: driver.Pt(30)}}
			}, 320, 80)
			waitForIME(t, hwnd)
			var in *textInput
			var service *tsfTestService
			onMain(t, hwnd, func(w *window) {
				in = w.focusedField()
				service = startTSFTestService(t)
				if err := test.do(w, in, service); err != nil {
					t.Error(err)
				}
			})
			defer onMain(t, hwnd, func(*window) { service.close() })
			// text waits for the field to show want, and the engine to know it.
			text := func(want string, composing bool) {
				t.Helper()
				var got, known string
				var is bool
				for deadline := time.Now().Add(5 * time.Second); time.Now().Before(deadline); time.Sleep(20 * time.Millisecond) {
					onMain(t, hwnd, func(*window) { got, known, is = in.re.getText(), in.fs.Known(), in.fs.Composing() })
					if got == want && is == composing && (composing || known == want) {
						return
					}
				}
				t.Fatalf("the field shows %q, known %q, composing %v; want %q, %v", got, known, is, want, composing)
			}
			text(test.want, test.end != "")
			onMain(t, hwnd, func(*window) {
				if !in.wait.empty() {
					t.Error("what the app set still waits")
				}
			})
			if test.end == "" {
				return
			}
			onMain(t, hwnd, func(*window) {
				if err := service.end(); err != nil {
					t.Error(err)
				}
			})
			text(test.end, false)
		})
	}
}
