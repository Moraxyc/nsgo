package websource_test

import (
	"io"
	"net/http"
	"net/http/httptest"
	"slices"
	"testing"
	"time"

	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/nsgotest"
)

func TestWebViewTracksSameDocumentNavigation(t *testing.T) {
	switch nsgotest.Target() {
	case "macos", "ios", "ios_simulator", "android":
	default:
		t.Skip("checks WKWebView's and android.webkit's navigation state")
	}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "text/html")
		_, _ = io.WriteString(w, `<!doctype html><body>page</body>`)
	}))
	defer server.Close()
	app, page := startPage(t, core.WebSrc(server.URL+"/"))
	wait := func(timeout time.Duration, matched func(webEvent) bool) {
		t.Helper()
		// A timeout shows whether WebKit started the navigation at all.
		defer func() {
			if t.Failed() {
				page.mu.Lock()
				defer page.mu.Unlock()
				t.Logf("events so far: %+v", page.events)
			}
		}()
		app.WaitUntil(timeout, func() bool {
			page.mu.Lock()
			defer page.mu.Unlock()
			return len(page.errors) != 0 || slices.ContainsFunc(page.events, matched)
		})
		page.mu.Lock()
		defer page.mu.Unlock()
		if len(page.errors) != 0 {
			t.Fatalf("page errors: %v", page.errors)
		}
	}
	// The first page is the process's first WebKit load, which also launches WebKit's web content and network processes and on a freshly booted simulator takes about twice a warm load; it gets the 15 s the package's other first loads have (#4397).
	wait(15*time.Second, func(e webEvent) bool { return e.kind == "load" })
	app.Settle()
	page.mu.Lock()
	initial := slices.Clone(page.events)
	page.events = nil
	page.mu.Unlock()
	var states []bool
	for _, e := range initial {
		if e.kind == "navigation" {
			states = append(states, e.nav.Loading)
		}
	}
	if !slices.Equal(states, []bool{true, false}) {
		t.Fatalf("the full load reported navigation states %v, want [true false]: %+v", states, initial)
	}

	for _, step := range []struct {
		script, path, title string
		back, forward       bool
	}{
		{`document.title = 'Initial'`, "/", "Initial", false, false},
		{`history.pushState({}, '', '/pushed')`, "/pushed", "Initial", true, false},
		{`history.replaceState({}, '', '/replaced')`, "/replaced", "Initial", true, false},
		{`location.hash = 'part'`, "/replaced#part", "Initial", true, false},
		{`history.back()`, "/replaced", "Initial", true, true},
		{`history.back()`, "/", "Initial", false, true},
		{`history.forward()`, "/replaced", "Initial", true, true},
		{`document.title = 'New title'`, "/replaced", "New title", true, true},
	} {
		t.Log(step.script)
		if nsgotest.Target() == "android" {
			// Chromium counts no history a page made without the user touching it, so its own back button would skip it.
			app.DragAt("id:page", core.Point{X: 20, Y: 20})
		}
		page.scope.Post(func() { page.ref.InjectJavaScript(step.script) })
		want := core.WebNavigation{URL: server.URL + step.path, Title: step.title, CanGoBack: step.back, CanGoForward: step.forward}
		wait(5*time.Second, func(e webEvent) bool { return e.kind == "navigation" && e.nav == want })
		page.mu.Lock()
		events := slices.Clone(page.events)
		page.events = nil
		page.mu.Unlock()
		for _, e := range events {
			// android.webkit finishes a page again when only its fragment changes.
			if e.kind == "load" && nsgotest.Target() == "android" {
				continue
			}
			if e.kind != "navigation" || e.nav.Loading {
				t.Fatalf("%s started a full load: %+v", step.script, events)
			}
		}
	}
}
