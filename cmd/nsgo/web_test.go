package main

import (
	"context"
	"encoding/json"
	"fmt"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/nsgo-dev/nsgo/internal/fullmatrix"
)

// hostPage embeds examples/embedded through the loader, playing its host.
const hostPage = `<!doctype html>
<html><body style="margin:0">
<div id="app" style="width:400px;height:500px"></div>
<script type="module">
const config = await (await fetch("nsgo.json")).json();
const { mount } = await import("./" + config.loader);
const compiled = WebAssembly.compileStreaming(fetch(config.wasm));
window.posts = [];
window.mountApp = () => mount(document.getElementById("app"), "nsgo.json", {
  config,
  module: compiled,
  params: { user: "Ada" },
  appearance: "dark",
  host: {
    call(name) {
      if (name === "time") return Promise.resolve("12:00");
      throw new Error("no host function " + name);
    },
    post(name, args) { window.posts.push([name, args]); },
    openURL(url) { return url.startsWith("https://example.com/"); },
  },
});
window.player = await window.mountApp();
</script>
</body></html>
`

// TestWebHostChannel runs examples/embedded in a headless browser, in its
// own page with nsgo.yaml's host module and in another page's element
// with that page's host: parameters, events, calls, posts, URLs, the
// page's settings and a module the page compiled.
func TestWebHostChannel(t *testing.T) {
	fullmatrix.Needs(t, "js/wasm")
	if testing.Short() {
		t.Skip("builds an app for the web")
	}
	if _, err := findBrowser(); err != nil {
		t.Skip(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Minute)
	defer cancel()
	keyOnNSGo(t, "js/wasm")
	p, err := load("../../examples/embedded")
	if err != nil {
		t.Fatal(err)
	}
	p.Release = true
	dir := t.TempDir()
	if err := buildWeb(ctx, p, dir, false); err != nil {
		t.Fatal(err)
	}
	var app webApp
	data, _ := os.ReadFile(filepath.Join(dir, "nsgo.json"))
	if err := json.Unmarshal(data, &app); err != nil || !hashed.MatchString("/"+app.Loader) || !hashed.MatchString("/"+app.Host) {
		t.Fatalf("nsgo.json = %s", data)
	}
	module := filepath.Join(dir, app.Wasm)
	info, err := os.Stat(module)
	if err != nil {
		t.Fatal(err)
	}
	if app.WasmSize != info.Size() {
		t.Fatalf("wasmSize = %d, want %d", app.WasmSize, info.Size())
	}
	for _, encoding := range wasmEncodings {
		sidecar, err := os.Stat(module + encoding.extension)
		if err != nil {
			t.Fatal(err)
		}
		if sidecar.Size() >= app.WasmSize {
			t.Errorf("%s is larger than the original module", encoding.extension)
		}
	}
	os.WriteFile(filepath.Join(dir, "host.html"), []byte(hostPage), 0o644)
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	srv := &http.Server{Handler: webFiles(dir)}
	go srv.Serve(ln)
	defer srv.Close()
	b, err := startBrowser(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer b.close()

	open := func(page string) *webPage {
		raw, err := b.call("", "Target.createTarget", map[string]any{"url": "about:blank"})
		if err != nil {
			t.Fatal(err)
		}
		var target struct{ TargetID string }
		json.Unmarshal(raw, &target)
		raw, err = b.call("", "Target.attachToTarget", map[string]any{"targetId": target.TargetID, "flatten": true})
		if err != nil {
			t.Fatal(err)
		}
		var attached struct{ SessionID string }
		json.Unmarshal(raw, &attached)
		pg := &webPage{b: b, session: attached.SessionID}
		// The browser's window size is in device pixels. At the test's scale it can leave the order button below the viewport; mouse input cannot reach it even though innerText includes its label.
		if _, err := pg.call("Emulation.setDeviceMetricsOverride", map[string]any{
			"width": 800, "height": 600, "deviceScaleFactor": webTestScale, "mobile": false,
		}); err != nil {
			t.Fatal(err)
		}
		if _, err := pg.call("Page.navigate", map[string]any{"url": fmt.Sprintf("http://%s/%s", ln.Addr(), page)}); err != nil {
			t.Fatal(err)
		}
		return pg
	}
	eval := func(pg *webPage, expr string) any {
		raw, err := pg.call("Runtime.evaluate", map[string]any{"expression": expr, "returnByValue": true, "awaitPromise": true})
		if err != nil {
			t.Fatal(err)
		}
		var res struct {
			Result struct{ Value any }
		}
		json.Unmarshal(raw, &res)
		return res.Result.Value
	}
	waitText := func(pg *webPage, text string) {
		t.Helper()
		for deadline := time.Now().Add(30 * time.Second); time.Now().Before(deadline); time.Sleep(100 * time.Millisecond) {
			if eval(pg, fmt.Sprintf("document.body.innerText.includes(%q)", text)) == true {
				return
			}
		}
		t.Fatalf("the page never showed %q; it shows %q", text, eval(pg, "document.body.innerText"))
	}
	press := func(pg *webPage, id string) {
		t.Helper()
		at, _ := eval(pg, fmt.Sprintf(`(() => { const r = document.querySelector('[data-testid=%q]').getBoundingClientRect();
			return [r.x + r.width / 2, r.y + r.height / 2]; })()`, id)).([]any)
		if len(at) != 2 {
			t.Fatalf("no %s to press", id)
		}
		x, y := at[0].(float64), at[1].(float64)
		for _, kind := range []string{"mousePressed", "mouseReleased"} {
			if err := pg.mouse(kind, x, y, "left", 1, 1); err != nil {
				t.Fatal(err)
			}
		}
	}

	own := open("index.html")
	waitText(own, "1 messages · Hello from the page")
	press(own, "ask")
	waitText(own, "The host says")
	press(own, "open")
	waitText(own, "opened: true")

	pg := open("host.html")
	waitText(pg, "Hello, Ada")
	eval(pg, `player.hostEvent("message", { text: "Order filled" })`)
	waitText(pg, "1 messages · Order filled")
	press(pg, "ask")
	waitText(pg, "The host says 12:00")
	press(pg, "tell")
	for deadline := time.Now().Add(10 * time.Second); eval(pg, "JSON.stringify(posts)") != `[["tapped",{"count":1}]]`; time.Sleep(100 * time.Millisecond) {
		if time.Now().After(deadline) {
			t.Fatalf("posts = %v", eval(pg, "JSON.stringify(posts)"))
		}
	}
	if eval(pg, `(() => { try { player.hostEvent("x", { n: 1n }); return false } catch { return true } })()`) != true {
		t.Fatal("a payload that is not JSON did not throw")
	}
	scheme := `document.getElementById("app").style.colorScheme`
	if got := eval(pg, scheme); got != "dark" {
		t.Fatalf("the element's color scheme = %v, want the host's dark", got)
	}
	eval(pg, `player.setAppearance("light")`)
	if got := eval(pg, scheme); got != "light" {
		t.Fatalf("after setAppearance, the element's color scheme = %v, want light", got)
	}

	// Unmount and remount repeatedly in the browser, checking zero leaked globals,
	// iframes, mount attributes, DOM children, or post-unmount side effects.
	checkClean := func(cycle int) {
		t.Helper()
		eval(pg, `player.unmount(); player.unmount();`)
		if got := eval(pg, `JSON.stringify(Object.keys(globalThis).filter(k => /^nsgo(Host|Wasm|Realm)\d+$/.test(k)))`); got != "[]" {
			t.Fatalf("cycle %d: leftover nsgo* globals after unmount: %v", cycle, got)
		}
		if got := eval(pg, `document.querySelectorAll("iframe").length`); got != float64(0) {
			t.Fatalf("cycle %d: leftover iframes after unmount: %v", cycle, got)
		}
		if got := eval(pg, `document.getElementById("app").dataset.nsgoMount === undefined`); got != true {
			t.Fatalf("cycle %d: data-nsgo-mount remained after unmount", cycle)
		}
		if got := eval(pg, `document.getElementById("app").childElementCount`); got != float64(0) {
			t.Fatalf("cycle %d: mount element still had %v children after unmount", cycle, got)
		}
		eval(pg, `player.hostEvent("message", { text: "after" }); player.setAppearance("dark"); window.dispatchEvent(new Event("resize"));`)
		if got := eval(pg, `document.getElementById("app").childElementCount`); got != float64(0) {
			t.Fatalf("cycle %d: post-unmount calls rendered children: %v", cycle, got)
		}
	}
	checkClean(0)
	for cycle := 1; cycle <= 3; cycle++ {
		eval(pg, `(async () => { window.player = await window.mountApp(); })()`)
		waitText(pg, "Hello, Ada")
		checkClean(cycle)
	}
}

// strictPolicy is a hardened page's: no 'unsafe-eval', and none of the
// page's own scripts inline. The style the app sets on elements is inline.
const strictPolicy = "default-src 'self'; script-src 'self' 'wasm-unsafe-eval'; " +
	"style-src 'self' 'unsafe-inline'; img-src 'self' data: blob:; connect-src 'self'"

// TestWebDevClientKeepsItsToken runs examples/hello built by nsgo dev -devtools for the web in a headless browser, opened at the address nsgo dev prints: the page takes the run's token out of its address, and the app's Go, which starts after, still answers DevTools, as it does after a reload, whose address has no token at all.
func TestWebDevClientKeepsItsToken(t *testing.T) {
	fullmatrix.Needs(t, "js/wasm")
	if testing.Short() {
		t.Skip("builds an app for the web")
	}
	if _, err := findBrowser(); err != nil {
		t.Skip(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 4*time.Minute)
	defer cancel()
	keyOnNSGo(t, "js/wasm")
	p, err := load("../../examples/hello")
	if err != nil {
		t.Fatal(err)
	}
	p.prepareDev(devOptions{devtools: true})
	dir := t.TempDir()
	if err := buildWeb(ctx, p, dir, true); err != nil {
		t.Fatal(err)
	}
	s, err := startDevServer("", 0, false)
	if err != nil {
		t.Fatal(err)
	}
	defer s.close()
	s.serve(dir)
	pages := events(t, s.url()+"/_nsgo/devtools/stream?nsgo-token="+s.token)
	if got := next(t, pages); got != `{"type":"connected"}` {
		t.Fatalf("the page's first event = %q", got)
	}
	// answered asks the app for its surfaces, as a DevTools page does, until it answers.
	answered := func() {
		t.Helper()
		for deadline := time.Now().Add(90 * time.Second); time.Now().Before(deadline); {
			resp := request(t, s, "POST", "/_nsgo/devtools/command", "application/json", `{"op":"surfaces"}`, s.token)
			resp.Body.Close()
			for wait := time.After(time.Second); ; {
				select {
				case got := <-pages:
					if strings.Contains(got, `"type":"surfaces"`) {
						return
					}
					continue
				case <-wait:
				}
				break
			}
		}
		t.Fatal("the app never answered DevTools")
	}

	b, err := startBrowser(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer b.close()
	raw, err := b.call("", "Target.createTarget", map[string]any{"url": "about:blank"})
	if err != nil {
		t.Fatal(err)
	}
	var target struct{ TargetID string }
	json.Unmarshal(raw, &target)
	raw, err = b.call("", "Target.attachToTarget", map[string]any{"targetId": target.TargetID, "flatten": true})
	if err != nil {
		t.Fatal(err)
	}
	var attached struct{ SessionID string }
	json.Unmarshal(raw, &attached)
	pg := &webPage{b: b, session: attached.SessionID}
	// Navigate after attaching so the app starts before waiting for its DevTools connection.
	if _, err := pg.call("Page.navigate", map[string]any{"url": s.pageURL(s.urlAt("localhost"), "/")}); err != nil {
		t.Fatal(err)
	}
	answered()
	if _, err := pg.call("Page.reload", map[string]any{}); err != nil {
		t.Fatal(err)
	}
	// The app before the reload has gone once its page has; what answers is the reloaded one.
	time.Sleep(time.Second)
	for len(pages) > 0 {
		<-pages
	}
	answered()
	raw, err = pg.call("Runtime.evaluate", map[string]any{"expression": "location.href", "returnByValue": true})
	if err != nil {
		t.Fatal(err)
	}
	var href struct{ Result struct{ Value string } }
	json.Unmarshal(raw, &href)
	if strings.Contains(href.Result.Value, s.token) {
		t.Errorf("the page's address %s carries the run's token", href.Result.Value)
	}
}
