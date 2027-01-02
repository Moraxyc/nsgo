//go:build darwin && !ios

package macos

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/ebitengine/purego/objc"

	"github.com/nsgo-dev/nsgo/internal/driver"
	"github.com/nsgo-dev/nsgo/internal/platform/apple"
	"github.com/nsgo-dev/nsgo/internal/platform/objcblock"
)

// TestWebDialogs answers what a page asks the user, alert, confirm, prompt and a file input, in the sheets they show, and closes the view and the window under them: WebKit raises an exception, which ends the process, for a handler nobody called (#5698).
func TestWebDialogs(t *testing.T) {
	if testing.Short() {
		t.Skip("opens a window")
	}
	if os.Getenv("NSGO_TEST_WEB_PROCESS") != t.Name() {
		cmd := exec.Command(os.Args[0], "-test.run=^"+t.Name()+"$", "-test.v")
		cmd.Env = append(os.Environ(), "NSGO_TEST_WEB_PROCESS="+t.Name(), "HOME="+t.TempDir())
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("%v\n%s", err, out)
		}
		return
	}
	onMain(func() {
		loadAppKit()
		pool := objc.ID(apple.Class("NSAutoreleasePool")).Send(selNew)
		defer pool.Send(sel("drain"))
		nsApp().Send(sel("setActivationPolicy:"), policyRegular)
		nsApp().Send(sel("finishLaunching"))
		testWebDialogAnswers(t)
		testWebDialogsClose(t)
		testWebFileInput(t)
		testWebDialogsUnseen(t)
		testSecureAlertField(t)
		testAlertCaretWaitsForFocus(t)
	})
}

// webDialogPage shows an HTML page in a window of a test's, with what it posts.
func webDialogPage(t *testing.T, state, html, base string) (s *surface, web *apple.Web, posted *[]string, cleanup func()) {
	t.Helper()
	s, _, closeOwner := panelTestOwner(t, state)
	web = apple.NewWeb(s.window.Send(sel("contentView")))
	web.ShowDialog, web.OpenFiles = s.showWebDialog, s.openWebFiles
	loaded := false
	posted = new([]string)
	web.Dispatch = func(e driver.Event) {
		switch e.Kind {
		case driver.EventLoad:
			loaded = true
		case driver.EventMessage:
			*posted = append(*posted, e.Text)
		}
	}
	web.Configure(&driver.WebConfig{Source: driver.WebSource{HTML: html, BaseURL: base}})
	if !panelTestPump(func() bool { return loaded }, 10*time.Second) {
		t.Fatal("the page did not load")
	}
	return s, web, posted, func() {
		web.Close()
		closeOwner()
	}
}

// webAlert waits for the only dialog of s to show as its window's sheet.
func webAlert(t *testing.T, s *surface) shownAlert {
	t.Helper()
	var shown shownAlert
	if !panelTestPump(func() bool {
		for _, a := range s.alerts {
			shown = a
			return a.alert.Send(selWindow).Send(sel("sheetParent")) == s.window
		}
		return false
	}, 5*time.Second) {
		t.Fatal("no dialog shows")
	}
	return shown
}

func testWebDialogAnswers(t *testing.T) {
	s, web, posted, cleanup := webDialogPage(t, "visible", "<p>page</p><iframe srcdoc='<p>frame</p>' sandbox='allow-scripts allow-modals'></iframe>", "https://user.example:8443/dir/")
	defer cleanup()
	for _, c := range []struct {
		script, title, message, text string
		button                       int
		typed, want                  string
	}{
		{script: `alert("saved")`, title: "https://user.example:8443", message: "saved", want: "undefined"},
		{script: `confirm("delete?")`, title: "https://user.example:8443", message: "delete?", want: "true"},
		{script: `confirm("delete?")`, title: "https://user.example:8443", message: "delete?", button: 1, want: "false"},
		{script: `prompt("name?", "Ann")`, title: "https://user.example:8443", message: "name?", text: "Ann", want: "Ann"},
		{script: `prompt("name?", "Ann")`, title: "https://user.example:8443", message: "name?", text: "Ann", typed: "Bo", want: "Bo"},
		{script: `prompt("name?", "Ann")`, title: "https://user.example:8443", message: "name?", text: "Ann", button: 1, want: "null"},
		{script: `prompt("name?") === ""`, title: "https://user.example:8443", message: "name?", want: "true"},
		{script: `alert("é".repeat(5000))`, title: "https://user.example:8443", message: strings.Repeat("é", 1000) + "…", want: "undefined"},
	} {
		*posted = nil
		web.Command(driver.WebInjectJavaScript, `window.nsgo.postMessage(String(`+c.script+`))`, nil)
		a := webAlert(t, s)
		title, message := apple.GoString(a.alert.Send(sel("messageText"))), apple.GoString(a.alert.Send(sel("informativeText")))
		if title != c.title || message != c.message {
			t.Errorf("%s shows %q, %q; want %q, %q", c.script, title, message, c.title, c.message)
		}
		if field := a.alert.Send(sel("accessoryView")); strings.HasPrefix(c.script, "prompt") {
			if got := apple.GoString(field.Send(sel("stringValue"))); got != c.text {
				t.Errorf("%s starts with %q, want %q", c.script, got, c.text)
			}
			if c.typed != "" {
				field.Send(sel("setStringValue:"), apple.NSString(c.typed))
			}
		} else if field != 0 {
			t.Errorf("%s has a field", c.script)
		}
		buttons := a.alert.Send(sel("buttons"))
		if n := objc.Send[uint](buttons, sel("count")); c.button > 0 && n < 2 {
			t.Fatalf("%s has %d buttons", c.script, n)
		}
		buttons.Send(sel("objectAtIndex:"), uint(c.button)).Send(sel("performClick:"), objc.ID(0))
		if !panelTestPump(func() bool { return len(*posted) > 0 }, 5*time.Second) || (*posted)[0] != c.want {
			t.Errorf("%s answered %q, want %q", c.script, *posted, c.want)
		}
		if len(s.alerts) != 0 {
			t.Errorf("%s left %d alerts", c.script, len(s.alerts))
		}
	}
	// A frame without an origin is not the page, nor the app.
	web.Command(driver.WebInjectJavaScript, `document.querySelector("iframe").srcdoc = "<script>alert('frame')</"+"script>"`, nil)
	a := webAlert(t, s)
	if title := apple.GoString(a.alert.Send(sel("messageText"))); title != "about:" {
		t.Errorf("a sandboxed frame's alert is titled %q, want about:", title)
	}
	a.alert.Send(sel("buttons")).Send(sel("objectAtIndex:"), uint(0)).Send(sel("performClick:"), objc.ID(0))
}

// testWebDialogsClose closes the view with a dialog open, with another waiting behind the app's own sheet, the surface, and ends the page's content process.
func testWebDialogsClose(t *testing.T) {
	const ask = `window.nsgo.postMessage(String(confirm("leave?")))`
	for _, what := range []string{"view", "behind a sheet", "surface", "process"} {
		func() {
			s, web, _, cleanup := webDialogPage(t, "visible", "<p>page</p>", "")
			defer cleanup()
			if what == "behind a sheet" {
				s.alert(&driver.AlertConfig{ID: 1, Title: "The app's", Actions: []driver.AlertAction{{Label: "Close"}}})
				webAlert(t, s)
			}
			web.Command(driver.WebInjectJavaScript, ask, nil)
			before := len(s.alerts)
			if !panelTestPump(func() bool { return len(s.alerts) == before+1 }, 5*time.Second) {
				t.Fatalf("%s: no dialog shows", what)
			}
			var window objc.ID
			for id, a := range s.alerts {
				if id != 1 {
					window = a.alert.Send(selWindow)
					if title := apple.GoString(a.alert.Send(sel("messageText"))); title != s.name() || title == "" {
						t.Errorf("the app's HTML asks as %q, want %q", title, s.name())
					}
				}
			}
			window.Send(sel("retain"))
			defer window.Send(selRelease)
			switch what {
			case "surface":
				s.closeDialogs()
				web.Close()
			case "process":
				if pid := objc.Send[int32](web.View(), sel("_webProcessIdentifier")); pid > 0 {
					_ = syscall.Kill(int(pid), syscall.SIGKILL)
				}
			default:
				web.Close()
			}
			if !panelTestPump(func() bool { return len(s.alerts) == before && !objc.Send[bool](window, sel("isVisible")) }, 5*time.Second) {
				t.Errorf("%s: %d alerts left, the dialog visible: %v", what, len(s.alerts), objc.Send[bool](window, sel("isVisible")))
			}
			if what == "behind a sheet" {
				s.alerts[1].alert.Send(sel("buttons")).Send(sel("objectAtIndex:"), uint(0)).Send(sel("performClick:"), objc.ID(0))
				panelTestPump(func() bool { return false }, time.Second)
				if sheet := s.window.Send(sel("attachedSheet")); sheet != 0 {
					t.Error("the closed page's dialog showed after the app's sheet")
				}
			}
			// What a lost handler raises comes as WebKit lets go of it.
			panelTestPump(func() bool { return false }, 300*time.Millisecond)
		}()
	}
}

// testWebFileInput opens each kind of file input's panel, and gives the page the files chosen: the panel, which another process draws, is answered in its stead.
func testWebFileInput(t *testing.T) {
	s, web, posted, cleanup := webDialogPage(t, "visible", `<input type="file"><input type="file" multiple><input type="file" webkitdirectory>
<script>for (const i of document.querySelectorAll("input")) i.oncancel = () => window.nsgo.postMessage("cancel")</script>`, "")
	defer cleanup()
	file := filepath.Join(t.TempDir(), "chosen.txt")
	if err := os.WriteFile(file, []byte("chosen"), 0o600); err != nil {
		t.Fatal(err)
	}
	open := web.OpenFiles
	web.OpenFiles = func(_, _ bool, answer func(objc.ID)) func() {
		url := objc.ID(apple.Class("NSURL")).Send(sel("fileURLWithPath:"), apple.NSString(file))
		answer(objc.ID(apple.Class("NSArray")).Send(sel("arrayWithObject:"), url))
		return func() {}
	}
	web.Command(driver.WebInjectJavaScript, `{ const i = document.querySelector("input"); i.onchange = async () => window.nsgo.postMessage(i.files[0].name + ":" + await i.files[0].text()); i.click() }`, nil)
	if !panelTestPump(func() bool { return len(*posted) > 0 }, 5*time.Second) || (*posted)[0] != "chosen.txt:chosen" {
		t.Errorf("the page got %q, want the file chosen", *posted)
	}
	web.OpenFiles = open
	for i, want := range []struct{ multiple, directories bool }{{}, {multiple: true}, {directories: true}} {
		*posted = nil
		web.Command(driver.WebInjectJavaScript, `document.querySelectorAll("input")[`+string(rune('0'+i))+`].click()`, nil)
		var panel objc.ID
		if !panelTestPump(func() bool {
			for p := range s.filePanels {
				panel = p
			}
			return panel != 0 && objc.Send[bool](panel, sel("isVisible"))
		}, 5*time.Second) {
			t.Fatalf("input %d opened no panel", i)
		}
		if got := objc.Send[bool](panel, sel("allowsMultipleSelection")); !want.directories && got != want.multiple {
			t.Errorf("input %d chooses several: %v", i, got)
		}
		if got := objc.Send[bool](panel, sel("canChooseDirectories")); got != want.directories {
			t.Errorf("input %d chooses folders: %v", i, got)
		}
		if i == 2 {
			break // cleanup closes the view under it
		}
		panel.Send(sel("cancel:"), objc.ID(0))
		if !panelTestPump(func() bool { return len(s.filePanels) == 0 && len(*posted) > 0 }, 5*time.Second) || (*posted)[0] != "cancel" {
			t.Fatalf("input %d heard %q after its panel closed, want cancel", i, *posted)
		}
	}
	web.Close()
	if !panelTestPump(func() bool { return len(s.filePanels) == 0 }, 5*time.Second) {
		t.Error("the closed page's panel stayed")
	}
}

// testWebDialogsUnseen asks in windows the user cannot see: the page goes on as if they canceled.
func testWebDialogsUnseen(t *testing.T) {
	for _, state := range []string{"hidden", "minimized"} {
		func() {
			s, web, posted, cleanup := webDialogPage(t, state, "<p>page</p>", "")
			defer cleanup()
			web.Command(driver.WebInjectJavaScript, `alert("x"); window.nsgo.postMessage(String(confirm("y")) + String(prompt("z", "z")))`, nil)
			if !panelTestPump(func() bool { return len(*posted) > 0 }, 5*time.Second) || (*posted)[0] != "falsenull" {
				t.Errorf("%s: the page heard %q, want falsenull", state, *posted)
			}
			if len(s.alerts) != 0 {
				t.Errorf("%s: %d dialogs show", state, len(s.alerts))
			}
		}()
	}
}

// testSecureAlertField shows an app's alert with a secure field, whose text AppKit shows as bullets, does not copy or cut, and does not tell assistive technology.
func testSecureAlertField(t *testing.T) {
	s, events, closeOwner := panelTestOwner(t, "visible")
	defer closeOwner()
	board := objc.ID(apple.Class("NSPasteboard")).Send(sel("generalPasteboard"))
	for _, secure := range []bool{true, false} {
		s.alert(&driver.AlertConfig{ID: 1, Title: "Unlock", Input: &driver.AlertInput{Value: "hunter2", Secure: secure}, Actions: []driver.AlertAction{{Label: "Unlock"}}})
		a := webAlert(t, s)
		field := a.alert.Send(sel("accessoryView"))
		if got := objc.Send[bool](field, sel("isKindOfClass:"), apple.Class("NSSecureTextField")); got != secure {
			t.Errorf("secure %v: an NSSecureTextField is %v", secure, got)
		}
		var editor objc.ID
		if !panelTestPump(func() bool {
			editor = field.Send(sel("currentEditor"))
			return editor != 0 && objc.Send[apple.NSRange](editor, sel("selectedRange")) == apple.NSRange{Location: 7}
		}, 5*time.Second) {
			t.Fatalf("secure %v: the caret is not after the text: the field has an editor: %v, which selects %+v", secure, editor != 0, objc.Send[apple.NSRange](editor, sel("selectedRange")))
		}
		if secure {
			editor.Send(sel("selectAll:"), objc.ID(0))
			for _, action := range []string{"copy:", "cut:"} {
				item := objc.ID(apple.Class("NSMenuItem")).Send(selAlloc).Send(sel("initWithTitle:action:keyEquivalent:"), apple.NSString(action), sel(action), apple.NSString(""))
				if objc.Send[bool](editor, sel("validateMenuItem:"), item) {
					t.Errorf("AppKit offers %s for the secure text", action)
				}
				item.Send(selRelease)
			}
			before := objc.Send[int](board, sel("changeCount"))
			editor.Send(sel("copy:"), objc.ID(0))
			if objc.Send[int](board, sel("changeCount")) != before {
				t.Error("the secure text reached the pasteboard")
			}
			if got := apple.GoString(field.Send(sel("cell")).Send(sel("accessibilityValue"))); strings.Contains(got, "hunter2") {
				t.Errorf("assistive technology reads %q", got)
			}
		}
		a.alert.Send(sel("buttons")).Send(sel("objectAtIndex:"), uint(0)).Send(sel("performClick:"), objc.ID(0))
		if !panelTestPump(func() bool { return len(events) > 0 }, 5*time.Second) {
			t.Fatal("the alert was not answered")
		}
		if ev := <-events; ev.Text != "hunter2" || !ev.Finished {
			t.Errorf("secure %v: answered %+v, want the text", secure, ev)
		}
	}
}

// testAlertCaretWaitsForFocus places the caret of alerts whose field takes the focus only later, as in a sheet of an inactive app on macOS 26 (#7371): it waits for the field's editor, and an alert answered before that leaves nothing waiting.
func testAlertCaretWaitsForFocus(t *testing.T) {
	s, _, closeOwner := panelTestOwner(t, "visible")
	defer closeOwner()
	for _, c := range []struct {
		name     string
		in       driver.AlertInput
		answered bool
		want     apple.NSRange
	}{
		{"a secure field", driver.AlertInput{Value: "hunter2", Secure: true}, false, apple.NSRange{Location: 7}},
		{"a required field", driver.AlertInput{Value: "hunter2", Required: true}, false, apple.NSRange{Location: 7}},
		{"a field to be selected", driver.AlertInput{Value: "hunter2", SelectAll: true}, false, apple.NSRange{Length: 7}},
		{"an answered alert", driver.AlertInput{Value: "hunter2"}, true, apple.NSRange{Length: 7}},
	} {
		alert := objc.ID(apple.Class("NSAlert")).Send(selNew)
		alert.Send(sel("addButtonWithTitle:"), apple.NSString("Unlock"))
		field, placeCaret, stop := alertField(alert, &driver.AlertConfig{Input: &c.in, Actions: []driver.AlertAction{{Label: "Unlock"}}}, []int{0})
		placeCaret()
		turns := 0
		panelTestPump(func() bool { turns++; return turns > 5 }, 5*time.Second)
		if field.Send(sel("currentEditor")) != 0 {
			t.Fatalf("%s: the field has the focus before the alert shows", c.name)
		}
		if c.answered {
			stop()
		}
		done := objcblock.New(func(objc.Block, int) {})
		alert.Send(sel("beginSheetModalForWindow:completionHandler:"), s.window, done)
		done.Release()
		selected := func() apple.NSRange {
			return objc.Send[apple.NSRange](field.Send(sel("currentEditor")), sel("selectedRange"))
		}
		panelTestPump(func() bool { return field.Send(sel("currentEditor")) != 0 && selected() == c.want }, 5*time.Second)
		turns = 0
		panelTestPump(func() bool { turns++; return turns > 5 }, 5*time.Second)
		if got := selected(); got != c.want {
			t.Errorf("%s: selects %d characters from %d on, want %d from %d on", c.name, got.Length, got.Location, c.want.Length, c.want.Location)
		}
		stop()
		s.window.Send(sel("endSheet:"), alert.Send(selWindow))
		if !panelTestPump(func() bool { return s.window.Send(sel("attachedSheet")) == 0 }, 5*time.Second) {
			t.Fatalf("%s: the sheet does not close", c.name)
		}
		alert.Send(selRelease)
	}
}
