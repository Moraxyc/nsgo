//go:build js && wasm

// Package pageserver tests, in a browser, a page beside the server nsgo test -server starts (cmd/nsgo TestWebPageServer).
package pageserver

import (
	"os"
	"syscall/js"
	"testing"
)

// The server knows the page's origin before the page loads, and lets its WebSocket in for it.
func TestServerAcceptsThePagesOrigin(t *testing.T) {
	if got, want := os.Getenv("NSGO_TEST_PAGE_ORIGIN"), js.Global().Get("location").Get("origin").String(); got != want {
		t.Fatalf("NSGO_TEST_PAGE_ORIGIN is %q, the page's origin %q", got, want)
	}
	opened := make(chan bool, 2)
	on := func(open bool) js.Func {
		return js.FuncOf(func(js.Value, []js.Value) any { opened <- open; return nil })
	}
	ws := js.Global().Get("WebSocket").New("ws://" + os.Getenv("NSGO_TEST_SERVER_ADDR"))
	ws.Set("onopen", on(true))
	ws.Set("onerror", on(false))
	if !<-opened {
		t.Fatal("the server refused the page's WebSocket")
	}
}
