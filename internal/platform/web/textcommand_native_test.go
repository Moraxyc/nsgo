//go:build js && wasm && nsgotest

package web

import (
	"slices"
	"syscall/js"
	"testing"

	"github.com/nsgo-dev/nsgo/core"
)

func TestFieldReportsTextCommands(t *testing.T) {
	f := openField(t, func(cx *core.Scope, f *fieldTest, in *core.Input) {
		in.DefaultValue = "abc"
		in.OnTextCommand = func(cmd string) { f.add("cmd:%s", cmd) }
		in.OnChange = func(s string) { f.add("change:%s", s) }
	})
	f.el.Call("setSelectionRange", 3, 3)

	dispatchKey := func(init map[string]any) bool {
		init["bubbles"] = true
		init["cancelable"] = true
		ev := js.Global().Get("KeyboardEvent").New("keydown", init)
		f.el.Call("dispatchEvent", ev)
		return ev.Get("defaultPrevented").Bool()
	}

	if !dispatchKey(map[string]any{"key": "Backspace", "code": "Backspace"}) {
		t.Fatal("Backspace was not prevented on OnTextCommand field")
	}
	if !dispatchKey(map[string]any{"key": "Home", "code": "Home", "ctrlKey": !apple}) {
		t.Fatal("document-start key was not prevented on OnTextCommand field")
	}
	if !dispatchKey(map[string]any{"key": "a", "code": "KeyA", "ctrlKey": !apple, "metaKey": apple}) {
		t.Fatal("select-all key was not prevented on OnTextCommand field")
	}

	// Cancelable beforeinput semantic deletion is intercepted without mutating the field.
	bi := js.Global().Get("InputEvent").New("beforeinput", map[string]any{
		"inputType":  "deleteHardLineForward",
		"bubbles":    true,
		"cancelable": true,
	})
	f.el.Call("dispatchEvent", bi)
	if !bi.Get("defaultPrevented").Bool() {
		t.Fatal("cancelable beforeinput deleteHardLineForward was not prevented")
	}

	// Non-cancelable beforeinput must not report a text command.
	nc := js.Global().Get("InputEvent").New("beforeinput", map[string]any{
		"inputType":  "deleteWordBackward",
		"bubbles":    true,
		"cancelable": false,
	})
	f.el.Call("dispatchEvent", nc)

	// While composing, no text command is reported.
	f.el.Call("dispatchEvent", js.Global().Get("CompositionEvent").New("compositionstart", map[string]any{"data": "ni", "bubbles": true}))
	dispatchKey(map[string]any{"key": "Backspace", "code": "Backspace", "isComposing": true})
	f.el.Call("dispatchEvent", js.Global().Get("CompositionEvent").New("compositionend", map[string]any{"data": "ni", "bubbles": true}))

	want := []string{
		"cmd:deleteBackward:",
		"cmd:moveToBeginningOfDocument:",
		"cmd:selectAll:",
		"cmd:deleteToEndOfParagraph:",
	}
	if got := f.heard(); !slices.Equal(got, want) {
		t.Fatalf("events = %v, want %v", got, want)
	}
	if got := f.value(); got != "abc" {
		t.Fatalf("sink value mutated to %q, want abc", got)
	}
}
