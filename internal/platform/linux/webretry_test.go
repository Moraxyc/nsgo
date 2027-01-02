//go:build linux && !android

package linux

import (
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/internal/driver"
)

// TestWebLoadsAgainAfterWebKitsOwnFailure fails the app's page as WebKit does on a busy machine, which a test cannot make it do: with GIO's cancelled error, and by refusing a certificate the app has accepted. Each time the page loads again and the app hears of one load and no error, until webSrcTries loads have failed.
func TestWebLoadsAgainAfterWebKitsOwnFailure(t *testing.T) {
	if testing.Short() {
		t.Skip("opens a window")
	}
	if os.Getenv("NSGO_TEST_WEBKIT_PROCESS") != t.Name() {
		cmd := exec.CommandContext(t.Context(), os.Args[0], "-test.run=^"+t.Name()+"$", "-test.v")
		cmd.Env = isolatedWebEnv(t, t.TempDir(), "NSGO_TEST_WEBKIT_PROCESS="+t.Name())
		out, err := cmd.CombinedOutput()
		if err != nil {
			t.Fatalf("%v\n%s", err, out)
		}
		if strings.Contains(string(out), "--- SKIP") {
			t.Skipf("%s", out)
		}
		return
	}
	if err := openWebKit(); err != nil {
		t.Skip(err)
	}
	var requests atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/page" {
			http.NotFound(w, r)
			return
		}
		requests.Add(1)
		w.Header().Set("Content-Type", "text/html")
		w.Header().Set("Cache-Control", "no-store")
		io.WriteString(w, "<!doctype html><p>Page</p>")
	}))
	t.Cleanup(server.Close)
	events := make(chan string, 16)
	w := startTestWindow(t, func(*core.Scope) core.Node {
		return core.WebView{Source: core.WebSrc(server.URL + "/page"),
			Style:       core.Style{Width: core.Pt(200), Height: core.Pt(100)},
			OnLoadStart: func(core.WebNavigation) { events <- "start" },
			OnLoad:      func(core.WebNavigation) { events <- "load" },
			OnError:     func(err error) { events <- "error" }}
	}, Options{Title: "Web retry", Width: 200, Height: 100})
	expect := func(what string, want ...string) {
		t.Helper()
		for _, event := range want {
			select {
			case got := <-events:
				if got != event {
					t.Fatalf("%s: the app heard %q, want %q", what, got, event)
				}
			case <-time.After(15 * time.Second):
				t.Fatalf("%s: the app did not hear %q", what, event)
			}
		}
	}
	// fail ends the given try at loading the page with an error of domain and code.
	fail := func(try int, domain func() uint32, code int32, refused []byte) {
		t.Helper()
		w.onLoop(t, func() {
			for _, v := range w.views {
				if v == nil || v.web == nil || v.web.widget == 0 {
					continue
				}
				page := v.web.widget
				webTrusts[webkitWebViewGetNetworkSession(page)] = driver.WebTrusted{"127.0.0.1": []byte("accepted")}
				v.web.failed, v.web.ownNavigation, v.web.srcTry, v.web.refusedCert = false, true, try, refused
				gerr := gErrorNewLiteral(domain(), code, cstr("failed"))
				webLoadFailedCallback(page, 0, webkitWebViewGetURI(page), gerr, w.handle)
				gErrorFree(gerr)
				return
			}
			t.Error("no WebKitGTK view")
		})
	}
	expect("the page", "start", "load")
	fail(1, gIOErrorQuark, gIOCancelled, nil)
	expect("a load WebKit cancelled", "load")
	fail(webSrcTries-1, webkitNetworkErrorQuark, webkitNetworkFailed, []byte("accepted"))
	expect("an accepted certificate refused", "load")
	if n := requests.Load(); n != 3 {
		t.Fatalf("the server had %d requests, want 3", n)
	}
	fail(1, webkitNetworkErrorQuark, webkitNetworkFailed, []byte("another"))
	expect("another certificate refused", "error")
	fail(webSrcTries, gIOErrorQuark, gIOCancelled, nil)
	expect("the last try", "error")
	if n := requests.Load(); n != 3 {
		t.Fatalf("the server had %d requests after the last try, want 3", n)
	}
}
