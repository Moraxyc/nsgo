//go:build windows

package windows

import (
	"fmt"
	"slices"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/internal/driver"
)

// threadWindows lists the classes of the windows thread owns, hidden and message-only ones too.
func threadWindows(thread uintptr) (classes []string) {
	add := func(hwnd uintptr) { classes = append(classes, windowClassName(hwnd)) }
	enumThreadWindows.Call(thread, syscall.NewCallback(func(hwnd, _ uintptr) uintptr {
		add(hwnd)
		return 1
	}), 0)
	const hwndMessage = ^uintptr(2) // HWND_MESSAGE
	for hwnd := uintptr(0); ; {
		hwnd, _, _ = findWindowExW.Call(hwndMessage, hwnd, 0, 0)
		if hwnd == 0 {
			return classes
		}
		if owner, _, _ := getWindowThreadProcessID.Call(hwnd, 0); owner == thread {
			add(hwnd)
		}
	}
}

// TestMeasuringThreadHasNoWindows checks that measuring values in any script leaves the measuring thread without a window, even a hidden one such as an input method's: the thread reads no messages, so another program's broadcast to one would wait for it.
func TestMeasuringThreadHasNoWindows(t *testing.T) {
	if testing.Short() {
		t.Skip("opens a window")
	}
	if !richEditAvailable() {
		t.Skip("msftedit.dll windowless RichEdit unavailable on this architecture")
	}
	hwnd := startApp(t, "nsgo-measuring-thread", func(*core.Scope) core.Node { return core.View{} }, 200, 100)
	onMain(t, hwnd, func(w *window) {
		thread, _, _ := getCurrentThreadID.Call()
		if got := threadWindows(thread); !slices.Contains(got, windowClassName(hwnd)) {
			t.Errorf("the window's own thread lists %q, without its window", got)
		}
		t.Logf("the window's thread has windows of the classes %q", threadWindows(thread))
		style := driver.TextStyle{Font: driver.Font{Size: 16}}
		for _, language := range []string{"", "zh-Hans", "ja", "ar"} {
			style.Font.Language = language
			for _, text := range append([]string{"", "Latin"}, growTexts...) {
				p := w.PrepareInput(&driver.AttributedText{Text: text, Style: style}, 1.5)
				if size := p.Measure(120); size.Height <= 0 {
					t.Errorf("%q in %q is %v tall", text, language, size.Height)
				}
				p.Release()
			}
		}
	})
	var got []string
	inputMeasurer.do(func() {
		thread, _, _ := getCurrentThreadID.Call()
		got = threadWindows(thread)
	})
	if len(got) != 0 {
		t.Errorf("the measuring thread has windows of the classes %q", got)
	}
}

// TestMeasuringEditorsFollowTheirFields checks that each value in use keeps the RichEdit it was measured in, which a changed value takes over, and that its text is cleared once no field has it.
func TestMeasuringEditorsFollowTheirFields(t *testing.T) {
	if testing.Short() {
		t.Skip("opens a window")
	}
	if !richEditAvailable() {
		t.Skip("msftedit.dll windowless RichEdit unavailable on this architecture")
	}
	hwnd := startApp(t, "nsgo-measuring-editors", func(*core.Scope) core.Node { return core.View{} }, 200, 100)
	var w *window
	onMain(t, hwnd, func(on *window) { w = on })
	measure := func(text string) driver.PreparedText {
		p := w.PrepareInput(&driver.AttributedText{Text: text, Style: driver.TextStyle{Font: driver.Font{Size: 16}}}, 1)
		if p.Measure(120).Height <= 0 {
			t.Fatalf("%q was not measured", text)
		}
		return p
	}
	editors := func() (of map[string]*richEditHost) {
		of = map[string]*richEditHost{}
		inputMeasurer.do(func() {
			for _, e := range inputMeasurer.editors {
				if e.text != "" || e.h.getText() != "" {
					of[e.text] = e.h
				}
			}
		})
		return of
	}
	settle := func(want ...string) {
		t.Helper()
		var got map[string]*richEditHost
		for deadline := time.Now().Add(10 * time.Second); time.Now().Before(deadline); time.Sleep(100 * time.Millisecond) {
			got = editors()
			if len(got) == len(want) && !slices.ContainsFunc(want, func(text string) bool { return got[text] == nil }) {
				return
			}
		}
		t.Fatalf("editors hold %v, want %q", got, want)
	}
	settle()
	first, second := measure("first field"), measure("the other one")
	before := editors()
	// A key, as the core measures it: the old value goes first.
	first.Release()
	first = measure("first fields")
	after := editors()
	if after["first fields"] != before["first field"] || after["the other one"] != before["the other one"] {
		t.Errorf("a key moved the values from %v to %v", before, after)
	}
	first.Release()
	settle("the other one")
	// RichEdit leaves a line break when what replaces the text takes in its last one.
	first = measure("line\n")
	first.Release()
	first = measure("word")
	if got, want := first.Measure(120).Height, second.Measure(200).Height; got != want {
		t.Errorf("a line that replaced two is %v tall, want %v", got, want)
	}
	first.Release()
	settle("the other one")
	// A long value goes into an editor that has its width: laid out without one, each character on a line of its own, this took 11 seconds instead of 0.4.
	start := time.Now()
	long := measure(strings.Repeat("The quick brown fox jumps over 中文 again.\n", 2400))
	if took := time.Since(start); took > 5*time.Second {
		t.Errorf("measuring 100 kB took %v", took)
	}
	long.Release()
	settle("the other one")
	many := []driver.PreparedText{second}
	for i := range 3 * measuringEditors {
		many = append(many, measure(fmt.Sprintf("field %d", i)))
	}
	if got := len(editors()); got != measuringEditors {
		t.Errorf("%d editors for %d fields, want %d", got, len(many), measuringEditors)
	}
	for _, p := range many {
		p.Release()
	}
	settle()
}
