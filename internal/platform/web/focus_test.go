//go:build js && wasm

package web

import (
	"syscall/js"
	"testing"
	"time"

	"github.com/nsgo-dev/nsgo/core"
)

func TestRefFocusUsesNativeKeyboardStops(t *testing.T) {
	doc := js.Global().Get("document")
	if !doc.Truthy() {
		t.Skip("no document here: run with nsgo test -target web")
	}
	mount := doc.Call("createElement", "div")
	mount.Set("id", "nsgo-ref-focus")
	setStyle(mount, map[string]string{"width": "200px", "height": "200px"})
	doc.Get("body").Call("appendChild", mount)
	defer mount.Call("remove")
	var field, button, plain, explicit core.Ref
	var scope *core.Scope
	pressed := 0
	s := open(func(cx *core.Scope) core.Node {
		scope = cx
		row := core.Style{Height: core.Pt(30)}
		return core.View{Children: []core.Node{
			core.Input{TestID: "field", Ref: &field, Style: row},
			core.View{TestID: "button", Ref: &button, Style: row,
				OnPress: func(core.PressEvent) { pressed++ },
				Class:   "focus-visible:bg-[#123456]"},
			core.View{TestID: "plain", Ref: &plain, Style: row},
			core.View{TestID: "explicit", Ref: &explicit, Style: row, Focusable: func() bool { return true }},
		}}
	}, Options{Mount: "#nsgo-ref-focus"}, nil)
	wait := func(what string, ready func() bool) {
		t.Helper()
		deadline := time.Now().Add(5 * time.Second)
		for !ready() {
			if time.Now().After(deadline) {
				t.Fatalf("timed out waiting for %s", what)
			}
			time.Sleep(10 * time.Millisecond)
		}
	}
	find := func(id string) js.Value { return mount.Call("querySelector", "[data-testid="+id+"]") }
	wait("the mounted controls", func() bool { return find("explicit").Truthy() })
	scope.Post(field.Focus)
	wait("the field's focus", func() bool { return find("field").Call("contains", doc.Get("activeElement")).Bool() })
	scope.Post(button.Focus)
	wait("the button's DOM focus and style", func() bool {
		el := find("button")
		return el.Equal(doc.Get("activeElement")) && js.Global().Call("getComputedStyle", el).Get("backgroundColor").String() == "rgb(18, 52, 86)"
	})
	// Pressing the button holds the soft keyboard as it is for the click alone, or Chrome for Android would open it for the focused field.
	scope.Post(field.Focus)
	wait("the field's focus", func() bool { return find("field").Call("contains", doc.Get("activeElement")).Bool() })
	input := doc.Get("activeElement")
	held := func() bool { return input.Call("getAttribute", "virtualkeyboardpolicy").Equal(js.ValueOf("manual")) }
	for range 2 {
		find("button").Call("dispatchEvent", js.Global().Get("MouseEvent").New("mousedown", map[string]any{"bubbles": true, "cancelable": true}))
		if !held() || !input.Equal(doc.Get("activeElement")) {
			t.Fatal("a press beside the focused field may show the soft keyboard")
		}
	}
	wait("the keyboard to follow the field again", func() bool { return !input.Call("hasAttribute", "virtualkeyboardpolicy").Bool() })
	scope.Post(button.Focus)
	wait("the button's focus", func() bool { return find("button").Equal(doc.Get("activeElement")) })
	for _, key := range []string{" ", "Enter"} {
		for _, repeat := range []bool{false, true} {
			event := js.Global().Get("KeyboardEvent").New("keydown", map[string]any{
				"key": key, "repeat": repeat, "bubbles": true, "cancelable": true,
			})
			find("button").Call("dispatchEvent", event)
		}
	}
	wait("one activation per key", func() bool { return pressed == 2 })
	applied := make(chan struct{})
	scope.Post(func() {
		plain.Focus()
		field.Blur()
		scope.Post(func() { close(applied) })
	})
	<-applied
	if !find("button").Equal(doc.Get("activeElement")) {
		t.Fatal("an invalid focus or blur of another view stole the button's focus")
	}
	scope.Post(explicit.Focus)
	wait("the explicit stop's focus", func() bool { return find("explicit").Equal(doc.Get("activeElement")) })
	scope.Post(explicit.Blur)
	wait("the explicit stop's blur", func() bool { return !find("explicit").Equal(doc.Get("activeElement")) })
	// This test owns the surface's engine; browser listeners last until the per-test page closes, as in the backend's other browser tests.
	s.engine.Close()
}

// A frame that does not have keyboard focus takes it on a press, without focusing the view.
func TestPressFocusesAnEmbeddedPage(t *testing.T) {
	doc := js.Global().Get("document")
	if !doc.Truthy() {
		t.Skip("no document here: run with nsgo test -target web")
	}
	mount := doc.Call("createElement", "div")
	mount.Set("id", "nsgo-press-frame")
	setStyle(mount, map[string]string{"width": "200px", "height": "200px"})
	doc.Get("body").Call("appendChild", mount)
	defer mount.Call("remove")
	s := open(func(cx *core.Scope) core.Node {
		return core.View{TestID: "pad", Style: core.Style{Height: core.Pt(30)}, OnPress: func(core.PressEvent) {}}
	}, Options{Mount: "#nsgo-press-frame"}, nil)
	defer s.engine.Close()
	find := func() js.Value { return mount.Call("querySelector", "[data-testid=pad]") }
	for end := time.Now().Add(5 * time.Second); !find().Truthy(); time.Sleep(10 * time.Millisecond) {
		if time.Now().After(end) {
			t.Fatal("the view did not mount")
		}
	}

	focused, taken := false, 0
	has := js.FuncOf(func(js.Value, []js.Value) any { return focused })
	defer has.Release()
	take := js.FuncOf(func(js.Value, []js.Value) any { taken++; return nil })
	defer take.Release()
	win, focus := js.Global(), js.Global().Get("focus")
	doc.Set("hasFocus", has)
	defer js.Global().Get("Reflect").Call("deleteProperty", doc, "hasFocus")
	win.Set("focus", take)
	defer win.Set("focus", focus)
	press := func() js.Value {
		e := win.Get("MouseEvent").New("mousedown", map[string]any{"bubbles": true, "cancelable": true})
		find().Call("dispatchEvent", e)
		return e
	}
	active := doc.Get("activeElement")
	if e := press(); !e.Get("defaultPrevented").Bool() || taken != 1 {
		t.Fatalf("a press in an unfocused page: prevented %v, window.focus called %d times, want 1", e.Get("defaultPrevented").Bool(), taken)
	}
	if !doc.Get("activeElement").Equal(active) {
		t.Fatal("the press focused an element")
	}
	focused = true
	if press(); taken != 1 {
		t.Fatalf("a press in a focused page called window.focus")
	}
}

// In an iframe the browser refuses the focus, a view the app focused has it once the page around gives the iframe the keyboard, each time it does, unless the app or the user moved the focus on.
func TestFocusReturnsWithTheKeyboard(t *testing.T) {
	doc := requireBrowserDoc(t)
	win, object := js.Global(), js.Global().Get("Object")
	focused := false
	fn := func(f func() any) js.Func {
		fn := js.FuncOf(func(js.Value, []js.Value) any { return f() })
		t.Cleanup(fn.Release)
		return fn
	}
	stub := func(on js.Value, name string, value any) {
		was := object.Call("getOwnPropertyDescriptor", on, name)
		object.Call("defineProperty", on, name, map[string]any{"value": value, "configurable": true})
		t.Cleanup(func() {
			if was.Truthy() {
				object.Call("defineProperty", on, name, was)
			} else {
				win.Get("Reflect").Call("deleteProperty", on, name)
			}
		})
	}
	stub(win, "parent", object.New())
	stub(win.Get("navigator"), "userActivation", map[string]any{"isActive": false})
	stub(doc, "hasFocus", fn(func() any { return focused }))
	stub(doc, "featurePolicy", map[string]any{
		"features":      fn(func() any { return []any{"focus-without-user-activation"} }),
		"allowsFeature": fn(func() any { return false }),
	})

	var pad core.Ref
	var scope *core.Scope
	stop := func(id string, ref *core.Ref) core.Node {
		return core.View{TestID: id, Ref: ref, Style: core.Style{Height: core.Pt(30)}, Focusable: func() bool { return true }}
	}
	s, mount := mountTestSurface(t, func(cx *core.Scope) core.Node {
		scope = cx
		return core.View{Children: []core.Node{stop("pad", &pad), stop("other", nil)}}
	})
	s.engine.Sync()
	find := func(id string) js.Value { return mount.Call("querySelector", "[data-testid="+id+"]") }
	do := func(f func()) {
		done := make(chan struct{})
		scope.Post(func() { f(); scope.Post(func() { close(done) }) })
		<-done
		time.Sleep(30 * time.Millisecond)
	}
	event := func(name string) { win.Call("dispatchEvent", win.Get("Event").New(name)) }
	// take takes the keyboard from the page and its elements, and give gives it back, as the page around does.
	take := func() {
		focused = false
		doc.Get("activeElement").Call("blur")
		event("blur")
		time.Sleep(30 * time.Millisecond)
	}
	give := func() {
		focused = true
		event("focus")
		time.Sleep(30 * time.Millisecond)
	}
	check := func(step string, want js.Value) {
		t.Helper()
		if got := doc.Get("activeElement"); !got.Equal(want) {
			t.Fatalf("%s: %s has the focus, want %s", step, got.Get("outerHTML").String(), want.Get("outerHTML").String())
		}
	}
	body := doc.Get("body")

	do(pad.Focus)
	check("without the keyboard", body)
	give()
	check("given the keyboard", find("pad"))
	take()
	check("the keyboard taken", body)
	give()
	check("given the keyboard again", find("pad"))
	do(pad.Blur)
	take()
	give()
	check("blurred by the app", body)
	take()
	do(pad.Focus)
	do(pad.Blur)
	give()
	check("focused and blurred by the app without the keyboard", body)
	do(pad.Focus)
	find("pad").Call("blur")
	doc.Call("dispatchEvent", win.Get("KeyboardEvent").New("keydown", map[string]any{"key": "a"}))
	check("a key right after a click blurred it", body)
	time.Sleep(30 * time.Millisecond)
	take()
	give()
	check("blurred by a click", body)
	take()
	do(pad.Focus)
	focused = true
	event("focus")
	find("other").Call("focus")
	time.Sleep(30 * time.Millisecond)
	check("another view clicked", find("other"))
}
