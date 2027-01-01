package main

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/nsgo-dev/nsgo/internal/fullmatrix"
)

// TestWebStorageFollowsOtherTabs opens an app in two real tabs of one origin,
// whose storage events and channels the browser itself delivers.
func TestWebStorageFollowsOtherTabs(t *testing.T) {
	fullmatrix.Needs(t, "js/wasm")
	if testing.Short() {
		t.Skip("builds a web app")
	}
	if _, err := findBrowser(); err != nil {
		t.Skip(err)
	}
	keyOnNSGo(t, "js/wasm")
	root, err := filepath.Abs("../..")
	if err != nil {
		t.Fatal(err)
	}
	sum, err := os.ReadFile(filepath.Join(root, "go.sum"))
	if err != nil {
		t.Fatal(err)
	}
	app, site := t.TempDir(), t.TempDir()
	writeFiles(t, app, map[string]string{
		"go.mod":    "module example.com/tabs\n\ngo 1.27.5\n\nrequire github.com/nsgo-dev/nsgo v0.0.0\n\nreplace github.com/nsgo-dev/nsgo => " + root + "\n",
		"go.sum":    string(sum),
		"nsgo.yaml": "name: Tabs\nid: com.example.tabs\n",
		"main.go":   tabsTestApp,
	})
	t.Setenv("GOFLAGS", goFlagsWith("-mod=mod"))
	t.Setenv("GOWORK", "off")
	p, err := load(app)
	if err != nil {
		t.Fatal(err)
	}
	p.Release = true
	if err := buildWeb(t.Context(), p, site, false); err != nil {
		t.Fatal(err)
	}
	files := http.FileServer(http.Dir(site))
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/embed.html" {
			w.Header().Set("Content-Type", "text/html")
			fmt.Fprint(w, tabsTestEmbed)
			return
		}
		files.ServeHTTP(w, r)
	}))
	defer server.Close()
	browser, err := startBrowser(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	defer browser.close()

	for _, storage := range []string{"localstorage", "indexeddb"} {
		t.Run(storage, func(t *testing.T) {
			opts := webPageOptions{url: server.URL + "/embed.html?storage=" + storage, width: 400, height: 300, out: io.Discard}
			a, closeA, err := openWebPage(browser, opts)
			if err != nil {
				t.Fatal(err)
			}
			defer closeA()
			b, closeB := openTabBeside(t, browser, a, opts)
			defer closeB()
			tryEval := func(page *webPage, expression string) (string, error) {
				raw, err := page.call("Runtime.evaluate", map[string]any{"expression": expression, "returnByValue": true, "awaitPromise": true})
				if err != nil {
					return "", err
				}
				var r struct {
					Result           struct{ Value any }
					ExceptionDetails json.RawMessage
				}
				if err := json.Unmarshal(raw, &r); err != nil || r.ExceptionDetails != nil {
					return "", fmt.Errorf("evaluating %s: %s (%v)", expression, raw, err)
				}
				return fmt.Sprint(r.Result.Value), nil
			}
			eval := func(page *webPage, expression string) string {
				t.Helper()
				got, err := tryEval(page, expression)
				if err != nil {
					t.Fatal(err)
				}
				return got
			}
			wait := func(what string, page *webPage, expression, want string) {
				t.Helper()
				deadline := time.Now().Add(10 * time.Second)
				for {
					// A page still navigating may lose the evaluation.
					got, err := tryEval(page, expression)
					if err == nil && got == want {
						return
					}
					if time.Now().After(deadline) {
						t.Fatalf("%s: %s = %q (%v), want %q", what, expression, got, err, want)
					}
					time.Sleep(20 * time.Millisecond)
				}
			}
			// seen is what the last run of an effect reading k got.
			const seen = "String(window.seen)"
			wait("tab A starts", a, seen, "none")
			wait("tab B starts", b, seen, "none")

			eval(a, `act("append", "a")`)
			wait("tab B follows a write", b, seen, "a")
			eval(b, `act("append", "b")`)
			wait("tab A follows a merge", a, seen, "ab")
			wait("tab B keeps its merge", b, seen, "ab")
			eval(a, `act("remove", "")`)
			wait("tab B follows a removal", b, seen, "none")
			eval(b, `act("append", "c")`)
			wait("tab A follows a write after it", a, seen, "c")
			eval(a, `act("clear", "")`)
			wait("tab B follows a clear", b, seen, "none")

			// Writes that cross leave both tabs on the value kept.
			for i := range 20 {
				eval(a, fmt.Sprintf(`void (window.last = act("set", "a%d"))`, i))
				eval(b, fmt.Sprintf(`void (window.last = act("set", "b%d"))`, i))
			}
			// Both tabs have made their last write before they are compared.
			eval(a, "window.last")
			eval(b, "window.last")
			both := func() (string, string) { return eval(a, seen), eval(b, seen) }
			deadline := time.Now().Add(10 * time.Second)
			for {
				va, vb := both()
				if va == vb && (va == "a19" || va == "b19") {
					break
				}
				if time.Now().After(deadline) {
					t.Fatalf("after crossing writes the tabs read %q and %q", va, vb)
				}
				time.Sleep(20 * time.Millisecond)
			}
			// Another tab loads what both read.
			va, _ := both()
			c, closeC := openTabBeside(t, browser, a, opts)
			defer closeC()
			wait("a third tab", c, seen, va)
		})
	}
}

// openTabBeside opens a page in the browser context of page, so the two share
// their origin's storage.
func openTabBeside(t *testing.T, b *cdp, page *webPage, opts webPageOptions) (*webPage, func()) {
	t.Helper()
	raw, err := page.call("Target.getTargetInfo", map[string]any{})
	if err != nil {
		t.Fatal(err)
	}
	var info struct {
		TargetInfo struct{ BrowserContextID string }
	}
	if err := json.Unmarshal(raw, &info); err != nil {
		t.Fatal(err)
	}
	raw, err = b.call("", "Target.createTarget", map[string]any{"url": "about:blank", "browserContextId": info.TargetInfo.BrowserContextID})
	if err != nil {
		t.Fatal(err)
	}
	var target struct{ TargetID string }
	if err := json.Unmarshal(raw, &target); err != nil {
		t.Fatal(err)
	}
	tab, closeTab, err := attachWebPage(b, target.TargetID, opts, func() {
		b.call("", "Target.closeTarget", map[string]any{"targetId": target.TargetID})
	})
	if err != nil {
		t.Fatal(err)
	}
	return tab, closeTab
}

const tabsTestEmbed = `<!doctype html><div id="app" style="height: 200px"></div>
<script type="module">
const url = new URL("/nsgo.json", location.href);
const config = await (await fetch(url)).json();
if (new URL(location.href).searchParams.get("storage") === "indexeddb") config.storage = "indexeddb";
const { mount } = await import(new URL(config.loader, url));
await mount(document.querySelector("#app"), url, {config});
</script>`

const tabsTestApp = `package main

import (
	"syscall/js"

	"github.com/nsgo-dev/nsgo"
	"github.com/nsgo-dev/nsgo/core"
)

func main() { nsgo.Run(app) }

func app(cx *core.Scope) core.Node {
	s, g := cx.Storage(), js.Global()
	g.Set("act", js.FuncOf(func(_ js.Value, args []js.Value) any {
		op, v := args[0].String(), args[1].String()
		done := g.Get("Promise").Call("withResolvers")
		cx.Post(func() {
			defer done.Call("resolve", "done")
			switch op {
			case "append":
				old, _ := s.GetItem("k")
				s.SetItem("k", old+v)
			case "set":
				s.SetItem("k", v)
			case "remove":
				s.RemoveItem("k")
			case "clear":
				s.Clear()
			}
		})
		return done.Get("promise")
	}))
	cx.Effect(func() {
		v, ok := s.GetItem("k")
		if err := s.Err(); err != nil {
			v = err.Error()
		} else if !ok {
			v = "none"
		}
		g.Set("seen", v)
	})
	return core.Text{Content: "tabs"}
}
`
