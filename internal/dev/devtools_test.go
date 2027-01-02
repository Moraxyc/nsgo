//go:build nsgodev

package dev

import (
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

// TestDevOutSendsAnAnswerAgain fails the first posts at the connection, as a phone does before its user allows the local network.
func TestDevOutSendsAnAnswerAgain(t *testing.T) {
	posts := make(chan string, 8)
	failures := 2
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if failures > 0 {
			failures--
			panic(http.ErrAbortHandler)
		}
		body, _ := io.ReadAll(r.Body)
		posts <- string(body)
	}))
	defer server.Close()
	out := &devOut{server: server.URL, wake: make(chan struct{}, 1), hurry: make(chan struct{}, 1)}
	go out.run()
	out.sendNow(devMessage{Type: "automation", Data: "first"})
	for _, want := range []string{"first", "second"} {
		select {
		case body := <-posts:
			if strings.Count(body, "\n") != 1 || !strings.HasPrefix(body, `{"type":"automation"`) || !strings.Contains(body, want) {
				t.Errorf("posted %q, want the %s answer once", body, want)
			}
		case <-time.After(10 * time.Second):
			t.Fatalf("the %s answer never arrived", want)
		}
		if want == "first" {
			out.sendNow(devMessage{Type: "automation", Data: "second"})
		}
	}
}
