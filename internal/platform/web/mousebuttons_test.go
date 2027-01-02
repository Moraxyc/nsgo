//go:build js && wasm

package web

import (
	"slices"
	"sync"
	"syscall/js"
	"testing"
	"time"

	"github.com/nsgo-dev/nsgo/core"
)

// TestAReleaseAfterAFocusLossIsNotHeardAgain holds a button as the page loses the focus, which reports it up: the release that comes later is not a second one, and the next press is heard whole (#7751).
func TestAReleaseAfterAFocusLossIsNotHeardAgain(t *testing.T) {
	doc := js.Global().Get("document")
	if !doc.Truthy() {
		t.Skip("no document here: run with nsgo test -target web")
	}
	mount := doc.Call("createElement", "div")
	mount.Set("id", "nsgo-mouse-up")
	setStyle(mount, map[string]string{"width": "200px", "height": "200px"})
	doc.Get("body").Call("appendChild", mount)
	defer mount.Call("remove")
	var mu sync.Mutex
	var log []string
	mark := func(s string) {
		mu.Lock()
		defer mu.Unlock()
		log = append(log, s)
	}
	open(func(*core.Scope) core.Node {
		return core.View{TestID: "pad", Style: core.Style{Width: core.Pt(100), Height: core.Pt(40)},
			OnMouseDown: func(e core.MouseButtonEvent) { mark("down:" + e.Button.String()) },
			OnMouseUp:   func(e core.MouseButtonEvent) { mark("up:" + e.Button.String()) }}
	}, Options{Mount: "#nsgo-mouse-up"}, nil)
	pad := func() js.Value { return mount.Call("querySelector", "[data-testid=pad]") }
	wait := func(ready func() bool) bool {
		for deadline := time.Now().Add(5 * time.Second); !ready(); time.Sleep(10 * time.Millisecond) {
			if time.Now().After(deadline) {
				return false
			}
		}
		return true
	}
	if !wait(func() bool { return pad().Truthy() }) {
		t.Fatal("the pad was not mounted")
	}
	button := func(kind string, dom int) {
		pad().Call("dispatchEvent", js.Global().Get("MouseEvent").New(kind, map[string]any{
			"button": dom, "detail": 1, "clientX": 20, "clientY": 20, "bubbles": true, "cancelable": true,
		}))
	}
	// The DOM numbers the left button 0 and the forward one 4.
	for _, b := range []struct {
		dom  int
		name string
	}{{0, core.MouseButtonLeft.String()}, {4, core.MouseButtonForward.String()}} {
		mu.Lock()
		log = nil
		mu.Unlock()
		button("mousedown", b.dom)
		js.Global().Call("dispatchEvent", js.Global().Get("Event").New("blur"))
		button("mouseup", b.dom)
		button("mousedown", b.dom)
		button("mouseup", b.dom)
		want := []string{"down:" + b.name, "up:" + b.name, "down:" + b.name, "up:" + b.name}
		ok := wait(func() bool {
			mu.Lock()
			defer mu.Unlock()
			return len(log) >= len(want)
		})
		mu.Lock()
		if !ok || !slices.Equal(log, want) {
			t.Errorf("across a focus loss: heard %v, want %v", log, want)
		}
		mu.Unlock()
	}
}
