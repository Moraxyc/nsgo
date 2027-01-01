//go:build js && wasm

package web

import (
	"strings"
	"syscall/js"
	"testing"
	"time"

	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/internal/driver"
	"github.com/nsgo-dev/nsgo/internal/engine"
)

// Pressable views keep the arrow, as on the desktops: only Style.Cursor
// names a cursor.
func TestFeelCursorOnlyFromStyle(t *testing.T) {
	press := driver.EventMask(1 << driver.EventPress)
	for _, tc := range []struct {
		name   string
		v      view
		cursor string
	}{
		{"plain", view{}, ""},
		{"pressable", view{events: press}, ""},
		{"long press", view{events: driver.EventMask(1 << driver.EventLongPress)}, ""},
		{"text", view{style: &driver.ViewStyle{Cursor: driver.CursorText}}, "text"},
		{"pressable with a cursor", view{events: press, style: &driver.ViewStyle{Cursor: driver.CursorColResize}}, "col-resize"},
	} {
		css := string(tc.v.feelCSS(nil))
		got := ""
		for d := range strings.SplitSeq(css, ";") {
			if name, value, ok := strings.Cut(d, ":"); ok && name == "cursor" {
				got = value
			}
		}
		if got != tc.cursor {
			t.Errorf("%s: cursor %q, want %q (%s)", tc.name, got, tc.cursor, css)
		}
	}
}

// Run in a browser, which lays out the alert: nsgo test -target web.
func TestAlertButtonsKeepTheArrow(t *testing.T) {
	doc := js.Global().Get("document")
	if !doc.Truthy() {
		t.Skip("no document here: run with nsgo test -target web")
	}
	s := &surface{doc: doc}
	s.env.ReduceMotion = true
	s.showAlert(&driver.AlertConfig{ID: 1, Title: "Title", Actions: []driver.AlertAction{
		{Label: "Cancel", Role: driver.AlertCancel}, {Label: "OK", Role: driver.AlertDefault},
	}})
	a := s.alerts[0]
	defer a.layer.Call("remove")
	for _, b := range a.buttons {
		if c := js.Global().Call("getComputedStyle", b).Get("cursor").String(); c != "default" && c != "auto" {
			t.Errorf("%s: cursor %q", b.Get("textContent").String(), c)
		}
	}
}

type alertTestPlatform struct{ core.ApproxTextEngine }

func (alertTestPlatform) Mount(*driver.MountBatch)  {}
func (alertTestPlatform) RequestFrame()             {}
func (alertTestPlatform) SubmitGPU(driver.GPUFrame) {}

// The second click of a double click that opened a cancelable alert lands on its scrim and leaves it open; a press elsewhere, and a click no pointer made, close it. Run in a browser: nsgo test -target web.
func TestDoubleClickKeepsTheAlertItOpened(t *testing.T) {
	doc := js.Global().Get("document")
	if !doc.Truthy() {
		t.Skip("no document here: run with nsgo test -target web")
	}
	e := engine.Start(alertTestPlatform{}, func(*core.Scope) core.Node { return core.View{} }, engine.Options{})
	defer e.Close()
	for _, tc := range []struct {
		name   string
		x      float64
		detail int
		stays  bool
	}{{"second click", 5, 1, true}, {"press elsewhere", 60, 1, false}, {"click without a pointer", 5, 0, false}} {
		s := &surface{doc: doc, engine: e}
		s.env.ReduceMotion = true
		now := time.Now()
		s.streak.Press(driver.Point{X: 5, Y: 5}, driver.PointerMouse, now, 0)
		s.showAlert(&driver.AlertConfig{ID: 1, Title: "Title", Cancelable: true, Actions: []driver.AlertAction{{Label: "Copy"}}})
		a := s.alerts[0]
		s.streak.Press(driver.Point{X: driver.Points(tc.x), Y: 5}, driver.PointerMouse, now, 0)
		a.layer.Call("dispatchEvent", js.Global().Get("MouseEvent").New("click", map[string]any{"detail": tc.detail}))
		if stays := len(s.alerts) == 1; stays != tc.stays {
			t.Errorf("%s: the alert stays %v, want %v", tc.name, stays, tc.stays)
		} else if stays {
			s.answer(a, -1)
		}
	}
}

// Run in a browser, which computes the spans' styles: nsgo test -target web.
func TestSpanCursorShowsOverItsCharacters(t *testing.T) {
	doc := js.Global().Get("document")
	if !doc.Truthy() {
		t.Skip("no document here: run with nsgo test -target web")
	}
	s := &surface{doc: doc}
	s.host = doc.Call("createElement", "div")
	doc.Get("body").Call("appendChild", s.host)
	defer s.host.Call("remove")
	style := driver.TextStyle{Font: driver.Font{Size: 16}}
	el := doc.Call("createElement", "div")
	el.Get("style").Call("setProperty", "cursor", "help") // the text's own
	s.Prepare(&driver.AttributedText{Text: "plain link", Style: style, Spans: []driver.TextSpan{
		{Start: 0, End: 6, Style: style},
		{Start: 6, End: 10, Style: style, Cursor: driver.CursorPointer},
	}}).(*preparedText).fill(s, el, false, new(spanClasses))
	s.host.Call("appendChild", el)
	spans := el.Call("querySelectorAll", "span")
	if spans.Length() != 2 {
		t.Fatalf("%d spans, want 2", spans.Length())
	}
	for i, want := range []string{"help", "pointer"} {
		if c := js.Global().Call("getComputedStyle", spans.Index(i)).Get("cursor").String(); c != want {
			t.Errorf("span %d: cursor %q, want %q", i, c, want)
		}
	}
}

// A test's pinned ReduceMotion: false wins over the browser's prefers-reduced-motion, as the page reads the app's pinned environment: the alert fades in. Run in a browser: nsgo test -target web.
func TestPinnedMotionWinsOverTheBrowsers(t *testing.T) {
	doc := js.Global().Get("document")
	if !doc.Truthy() {
		t.Skip("no document here: run with nsgo test -target web")
	}
	for _, pinned := range []bool{false, true} {
		s := &surface{doc: doc, envPin: func(env driver.Environment) driver.Environment { env.ReduceMotion = pinned; return env }}
		s.env.ReduceMotion = true
		s.showAlert(&driver.AlertConfig{ID: 1, Title: "Title", Actions: []driver.AlertAction{{Label: "OK", Role: driver.AlertDefault}}})
		a := s.alerts[0]
		animated := a.layer.Call("getAnimations").Length() > 0
		a.layer.Call("remove")
		if animated == pinned {
			t.Errorf("pinned ReduceMotion %v: the alert animated %v", pinned, animated)
		}
	}
}

// An alert's field starts with its value selected, and a required one
// keeps every action but cancel disabled while it is empty. Run in a
// browser: nsgo test -target web.
func TestAlertFieldRequiresText(t *testing.T) {
	doc := js.Global().Get("document")
	if !doc.Truthy() {
		t.Skip("no document here: run with nsgo test -target web")
	}
	s := &surface{doc: doc}
	s.env.ReduceMotion = true
	s.showAlert(&driver.AlertConfig{ID: 1, Title: "Rename", Input: &driver.AlertInput{Value: "Trip", SelectAll: true, Required: true},
		Actions: []driver.AlertAction{{Label: "Cancel", Role: driver.AlertCancel}, {Label: "Save"}}})
	a := s.alerts[0]
	defer a.layer.Call("remove")
	if !a.input.Equal(doc.Get("activeElement")) || a.input.Get("selectionStart").Int() != 0 || a.input.Get("selectionEnd").Int() != 4 {
		t.Fatal("the field did not take the focus with its text selected")
	}
	disabled := func() (cancel, save bool) {
		return a.buttons[0].Get("disabled").Bool(), a.buttons[1].Get("disabled").Bool()
	}
	if c, sv := disabled(); c || sv {
		t.Fatalf("with text, cancel disabled %v and save %v", c, sv)
	}
	a.input.Set("value", "")
	a.input.Call("dispatchEvent", js.Global().Get("Event").New("input"))
	if c, sv := disabled(); c || !sv {
		t.Fatalf("empty, cancel disabled %v and save %v, want only save", c, sv)
	}
	tab := func() {
		a.layer.Call("dispatchEvent", js.Global().Get("KeyboardEvent").New("keydown", map[string]any{"key": "Tab", "bubbles": true}))
	}
	tab()
	if !a.buttons[0].Equal(doc.Get("activeElement")) {
		t.Fatal("Tab from the field did not reach cancel")
	}
	tab()
	if !a.input.Equal(doc.Get("activeElement")) {
		t.Fatal("Tab from cancel did not pass the disabled save back to the field")
	}
}

func TestAlertFieldPutsTheCaretAfterItsText(t *testing.T) {
	doc := js.Global().Get("document")
	if !doc.Truthy() {
		t.Skip("no document here: run with nsgo test -target web")
	}
	s := &surface{doc: doc}
	s.env.ReduceMotion = true
	s.showAlert(&driver.AlertConfig{ID: 1, Title: "Rename", Input: &driver.AlertInput{Value: "Tr\U0001F600p"},
		Actions: []driver.AlertAction{{Label: "Save"}}})
	a := s.alerts[0]
	defer a.layer.Call("remove")
	if start, end := a.input.Get("selectionStart").Int(), a.input.Get("selectionEnd").Int(); start != 5 || end != 5 {
		t.Fatalf("the caret is at %d to %d, want 5 after the text", start, end)
	}
}

// A view that follows raw touches keeps the page's text selection and long-press callout out, as pressable views and views with gestures do, so a finger held on a game's control surface selects nothing; only pressable views drop the tap highlight, a plain view keeps the page's own, and a selection area that hears touches, as a tooltip's view does, still selects text (#5372).
func TestTouchViewsKeepSelectionAndCalloutOut(t *testing.T) {
	press := driver.EventMask(1 << driver.EventPress)
	touch := driver.EventMask(1 << driver.EventTouch)
	pan := driver.EventMask(1 << driver.EventPan)
	for _, tc := range []struct {
		name                    string
		v                       view
		noSelect, noHighlighted bool
	}{
		{"plain", view{}, false, false},
		{"touch only", view{events: touch}, true, false},
		{"pressable", view{events: press}, true, true},
		{"pan", view{events: pan}, true, false},
		{"touch selection area", view{events: touch, area: true}, false, false},
	} {
		decls := map[string]string{}
		for d := range strings.SplitSeq(string(tc.v.feelCSS(nil)), ";") {
			if name, value, ok := strings.Cut(d, ":"); ok {
				decls[name] = value
			}
		}
		for _, name := range []string{"user-select", "-webkit-user-select", "-webkit-touch-callout"} {
			if got, want := decls[name] == "none", tc.noSelect; got != want {
				t.Errorf("%s: %s none %v, want %v (%v)", tc.name, name, got, want, decls)
			}
		}
		if tc.v.area && decls["user-select"] != "text" {
			t.Errorf("%s: user-select %q, want text (%v)", tc.name, decls["user-select"], decls)
		}
		if got := decls["-webkit-tap-highlight-color"] == "transparent"; got != tc.noHighlighted {
			t.Errorf("%s: tap highlight transparent %v, want %v (%v)", tc.name, got, tc.noHighlighted, decls)
		}
	}
}

// The browser computes the same: an OnTouch-only view and the text in it select nothing, and a plain view and its text keep the page's selection (#5372). Run in a browser: nsgo test -target web.
func TestTouchOnlyViewComputesNoSelection(t *testing.T) {
	s, mount := mountTestApp(t, "nsgo-touch-select", 200, 200, func(*core.Scope) core.Node {
		return core.View{Style: core.Style{Width: core.Pt(200), Height: core.Pt(200), Direction: core.Column}, Children: []core.Node{
			core.View{TestID: "touch", Style: core.Style{Width: core.Pct(100), Height: core.Pt(100)}, OnTouch: func(core.TouchEvent) {},
				Children: []core.Node{core.Text{Content: "HOLD ANYWHERE"}}},
			core.View{TestID: "plain", Style: core.Style{Width: core.Pct(100), Height: core.Pt(100)},
				Children: []core.Node{core.Text{Content: "SELECT ME"}}},
		}}
	})
	touchView, plainView := waitViewByTestID(t, s, mount, "touch"), waitViewByTestID(t, s, mount, "plain")
	s.engine.Sync()
	selects := func(el js.Value) (string, string) {
		cs := js.Global().Call("getComputedStyle", el)
		return cs.Get("userSelect").String(), cs.Call("getPropertyValue", "-webkit-user-select").String()
	}
	textOf := func(v *view) js.Value {
		text := v.el.Call("querySelector", "*")
		if !text.Truthy() {
			t.Fatalf("view %q has no text element", v.viewProps().TestID)
		}
		return text
	}
	for _, el := range []js.Value{touchView.el, textOf(touchView)} {
		if us, wus := selects(el); us != "none" || wus != "none" {
			t.Errorf("OnTouch view: user-select %q, -webkit-user-select %q, want none", us, wus)
		}
	}
	for _, el := range []js.Value{plainView.el, textOf(plainView)} {
		if us, _ := selects(el); us == "none" {
			t.Errorf("plain view: user-select %q, want the page's own", us)
		}
	}
}

// Touch responder views keep the browser from selecting text behind them.
func TestTouchResponderFeelsUnselectable(t *testing.T) {
	for _, tc := range []struct {
		name string
		v    view
		want string
	}{
		{"plain", view{}, ""},
		{"touch responder", view{touchResponder: true}, "none"},
		{"touch responder in an area", view{touchResponder: true, area: true}, "none"},
		{"selection area", view{area: true}, "text"},
	} {
		css := string(tc.v.feelCSSWith(nil, nil))
		got := ""
		for d := range strings.SplitSeq(css, ";") {
			if name, value, ok := strings.Cut(d, ":"); ok && name == "user-select" {
				got = value
			}
		}
		if got != tc.want {
			t.Errorf("%s: user-select %q, want %q (%s)", tc.name, got, tc.want, css)
		}
	}
}

// TestSecureAlertFieldIsAPassword has the browser hide a secure field's text, keep it from copy and cut and from assistive technology, all of which it does for a password.
func TestSecureAlertFieldIsAPassword(t *testing.T) {
	doc := js.Global().Get("document")
	if !doc.Truthy() {
		t.Skip("no document here: run with nsgo test -target web")
	}
	s := &surface{doc: doc}
	s.env.ReduceMotion = true
	for _, secure := range []bool{true, false} {
		s.showAlert(&driver.AlertConfig{ID: 1, Title: "Unlock", Input: &driver.AlertInput{Value: "hunter2", Secure: secure},
			Actions: []driver.AlertAction{{Label: "Unlock"}}})
		a := s.alerts[len(s.alerts)-1]
		defer a.layer.Call("remove")
		want := map[bool]string{true: "password", false: "text"}[secure]
		if got := a.input.Get("type").String(); got != want {
			t.Errorf("secure %v: the field is a %q input, want %q", secure, got, want)
		}
		if start := a.input.Get("selectionStart").Int(); start != 7 || a.input.Get("value").String() != "hunter2" {
			t.Errorf("secure %v: the caret is at %d, want after the text", secure, start)
		}
		// execCommand reports whether the browser would copy the selection.
		a.input.Call("select")
		if copied := doc.Call("execCommand", "copy").Bool(); secure && copied {
			t.Error("the browser copied the secure text")
		}
	}
}
