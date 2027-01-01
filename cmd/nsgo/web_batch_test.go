package main

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/nsgo-dev/nsgo/internal/fullmatrix"
)

// TestWebBatchesUnderStrictCSP exercises a real packaged app, then reuses
// its Wasm to test two embedded surfaces and a host without the loader.
func TestWebBatchesUnderStrictCSP(t *testing.T) {
	fullmatrix.Needs(t, "js/wasm")
	if testing.Short() {
		t.Skip("builds an app for the web")
	}
	if _, err := findBrowser(); err != nil {
		t.Skip(err)
	}
	ctx, cancel := context.WithTimeout(t.Context(), 4*time.Minute)
	defer cancel()
	keyOnNSGo(t, "js/wasm", "cmd/nsgo/testdata/web-batches")
	p, err := load("testdata/web-batches")
	if err != nil {
		t.Fatal(err)
	}
	p.Release = true
	dir := t.TempDir()
	if err := buildWeb(ctx, p, dir, false); err != nil {
		t.Fatal(err)
	}
	writeFiles(t, dir, map[string]string{"test-host.html": `<!doctype html>
<div id="left" style="width:200px;height:100px"></div>
<div id="right" style="width:200px;height:100px"></div>
<script type="module" src="test-host.js"></script>`, "test-host.js": `
const config = await (await fetch("nsgo.json")).json();
if (new URLSearchParams(location.search).has("bare")) {
  await import("./" + config.exec);
  const go = new Go();
  const { instance } = await WebAssembly.instantiateStreaming(fetch(config.wasm), go.importObject);
  go.run(instance);
} else {
  const { mount } = await import("./" + config.loader);
  const module = WebAssembly.compileStreaming(fetch(config.wasm));
  window.players = await Promise.all(["left", "right"].map((id) =>
    mount(document.getElementById(id), "nsgo.json", { config, module })));
}
`})
	files := http.FileServer(http.Dir(dir))
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Security-Policy", strictPolicy)
		files.ServeHTTP(w, r)
	}))
	defer srv.Close()
	b, err := startBrowser(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer b.close()

	t.Run("packaged", func(t *testing.T) {
		pg := openStrictCSPPage(t, b, srv.URL+"/index.html")
		checkWebBatchDrawing(t, pg)
		checkNoCSPEval(t, pg)
		if got := evalStrictCSP(t, pg, `__nsgoProbe.apply > 0 && __nsgoProbe.atlas > 0`); got != true {
			t.Fatalf("drawing bypassed the packaged batch helpers: %v", evalStrictCSP(t, pg, `JSON.stringify(__nsgoProbe)`))
		}
	})
	t.Run("embedded", func(t *testing.T) {
		pg := openStrictCSPPage(t, b, srv.URL+"/test-host.html")
		waitStrictCSP(t, pg, `window.players?.length === 2 &&
  document.querySelector('#left [data-testid="batch-label"]')?.textContent === 'Atlas batch' &&
  document.querySelector('#right [data-testid="batch-label"]')?.textContent === 'Atlas batch'`)
		evalStrictCSP(t, pg, `players[0].hostEvent("rename", "Left surface only")`)
		waitStrictCSP(t, pg, `document.querySelector('#left [data-testid="batch-label"]')?.textContent === 'Left surface only'`)
		if got := evalStrictCSP(t, pg, `document.querySelector('#right [data-testid="batch-label"]').textContent`); got != "Atlas batch" {
			t.Fatalf("the left surface's update changed the right surface's text to %q", got)
		}
		checkNoCSPEval(t, pg)
	})
	t.Run("loaderless", func(t *testing.T) {
		pg := openStrictCSPPage(t, b, srv.URL+"/test-host.html?bare")
		checkWebBatchDrawing(t, pg)
		checkNoCSPEval(t, pg)
	})
}

func checkWebBatchDrawing(t *testing.T, pg *webPage) {
	t.Helper()
	// An opaque red sprite at half drawing alpha, a rotated blue crop at
	// half sprite alpha, and a green rectangle with drawing alpha restored.
	waitStrictCSP(t, pg, `(() => {
  const label = document.querySelector('[data-testid="batch-label"]');
  const dest = document.querySelector('[data-testid="atlas"] canvas');
  const scale = devicePixelRatio;
  if (label?.textContent !== 'Atlas batch' || label.getBoundingClientRect().width <= 0 || !dest || dest.width !== 48 * scale) return false;
  const ctx = dest.getContext('2d');
  const at = (x) => Array.from(ctx.getImageData(x * scale, 6 * scale, 1, 1).data).join();
  return at(6) === '255,0,0,128' && at(18) === '0,0,255,64' && at(30) === '0,255,0,128';
})()`)
}

// Install before any app scripts run. Counting completed calls through
// the real helpers distinguishes batching from a correct-looking fallback.
const strictCSPProbe = `(() => {
const probe = window.__nsgoProbe = { violations: [], apply: 0, atlas: 0 };
document.addEventListener("securitypolicyviolation", (event) => {
  if (event.blockedURI === "eval" || event.blockedURI === "wasm-eval") {
    probe.violations.push(event.blockedURI + ": " + event.sourceFile);
  }
});
function observe(obj, key, count) {
  const original = obj?.[key];
  if (typeof original !== "function") return;
  obj[key] = function (...args) {
    const result = original.apply(this, args);
    count(result);
    return result;
  };
}
let goClass;
Object.defineProperty(window, "Go", {
  configurable: true,
  get() { return goClass; },
  set(value) {
    goClass = value;
    const run = value.prototype.run;
    value.prototype.run = function (...args) {
      const loader = window[this.env.NSGO_WASM];
      observe(loader, "newDOM", (dom) => observe(dom, "apply", () => ++probe.apply));
      observe(loader, "drawAtlas", () => ++probe.atlas);
      return run.apply(this, args);
    };
  },
});
})()`

func openStrictCSPPage(t *testing.T, b *cdp, url string) *webPage {
	t.Helper()
	pg, closePage, err := openWebPage(b, webPageOptions{url: "about:blank", width: 800, height: 600})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(closePage)
	if _, err := pg.call("Page.addScriptToEvaluateOnNewDocument", map[string]any{"source": strictCSPProbe}); err != nil {
		t.Fatal(err)
	}
	if _, err := pg.call("Page.navigate", map[string]any{"url": url}); err != nil {
		t.Fatal(err)
	}
	return pg
}

func evalStrictCSP(t *testing.T, pg *webPage, expr string) any {
	t.Helper()
	raw, err := pg.call("Runtime.evaluate", map[string]any{
		"expression": expr, "returnByValue": true, "awaitPromise": true, "allowUnsafeEvalBlockedByCSP": false,
	})
	if err != nil {
		t.Fatal(err)
	}
	var v struct {
		Result           struct{ Value any }
		ExceptionDetails json.RawMessage
	}
	if err := json.Unmarshal(raw, &v); err != nil {
		t.Fatal(err)
	}
	if v.ExceptionDetails != nil {
		t.Fatalf("evaluating %s: %s", expr, v.ExceptionDetails)
	}
	return v.Result.Value
}

func waitStrictCSP(t *testing.T, pg *webPage, expr string) {
	t.Helper()
	for deadline := time.Now().Add(30 * time.Second); time.Now().Before(deadline); time.Sleep(50 * time.Millisecond) {
		if evalStrictCSP(t, pg, expr) == true {
			return
		}
	}
	checkNoCSPEval(t, pg)
	t.Fatalf("the page never satisfied %s; it shows %q", expr, evalStrictCSP(t, pg, "document.body?.innerText ?? ''"))
}

func checkNoCSPEval(t *testing.T, pg *webPage) {
	t.Helper()
	if got := evalStrictCSP(t, pg, `(() => {
  const violations = __nsgoProbe.violations;
  return new Promise(resolve => setTimeout(() => resolve(violations.join('\n')), 0));
})()`); got != "" {
		t.Fatalf("the page violated script-src: %v", got)
	}
}
