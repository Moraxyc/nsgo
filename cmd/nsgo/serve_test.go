package main

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/nsgo-dev/nsgo/internal/fullmatrix"
)

// startServe serves the web build in dir as nsgo serve does, on a free loopback port, until the test ends.
func startServe(t *testing.T, dir string, headers http.Header) string {
	t.Helper()
	ln, err := listenServe("127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() { done <- serveWeb(ctx, ln, siteHandler(dir, headers), false) }()
	t.Cleanup(func() {
		cancel()
		if err := <-done; err != nil {
			t.Error(err)
		}
	})
	return "http://" + ln.Addr().String()
}

func TestServeRefusesATakenAddress(t *testing.T) {
	busy, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer busy.Close()
	port := strconv.Itoa(busy.Addr().(*net.TCPAddr).Port)
	dir := t.TempDir()
	writeFiles(t, dir, map[string]string{"nsgo.json": `{"wasm":"app.wasm"}`, "index.html": "<!doctype html>"})

	for _, addr := range []string{"127.0.0.1:" + port, ":" + port} {
		t.Run(addr, func(t *testing.T) {
			done := make(chan error, 1)
			go func() { done <- runServeCommand(t.Context(), []string{"-addr", addr, dir}) }()
			select {
			case err = <-done:
			case <-time.After(30 * time.Second):
				t.Fatalf("nsgo serve -addr %s kept serving while port %s was taken", addr, port)
			}
			if err == nil {
				t.Fatalf("nsgo serve -addr %s returned no error while port %s was taken", addr, port)
			}
			if !strings.Contains(err.Error(), addr) {
				t.Errorf("error = %q, want it to name %s", err, addr)
			}
			_, lsofErr := exec.LookPath("lsof")
			if runtime.GOOS == "darwin" || runtime.GOOS == "windows" || runtime.GOOS == "linux" && lsofErr == nil {
				if want := "pid " + strconv.Itoa(os.Getpid()); !strings.Contains(err.Error(), want) {
					t.Errorf("error = %q, want it to name the holder, %s", err, want)
				}
			}
		})
	}
}

func TestServeNeedsAWebBuild(t *testing.T) {
	app := t.TempDir()
	writeFiles(t, app, map[string]string{manifestFileName: "name: app\n"})
	for _, tc := range []struct{ dir, want string }{
		{app, "an app's directory"},
		{t.TempDir(), "holds no web build"},
	} {
		if err := runServeCommand(t.Context(), []string{"-addr", "127.0.0.1:0", tc.dir}); err == nil || !strings.Contains(err.Error(), tc.want) {
			t.Errorf("nsgo serve %s: %v, want an error saying %q", tc.dir, err, tc.want)
		}
	}
	if err := runServeCommand(t.Context(), nil); err == nil {
		t.Error("nsgo serve without a directory returned no error")
	}
}

func TestServeHeaderFlag(t *testing.T) {
	h := headerFlags{}
	for _, line := range []string{"Content-Security-Policy: default-src 'self'", "x-custom:a", "X-Custom: b"} {
		if err := h.Set(line); err != nil {
			t.Fatalf("-header %q: %v", line, err)
		}
	}
	if got := http.Header(h).Get("Content-Security-Policy"); got != "default-src 'self'" {
		t.Errorf("Content-Security-Policy = %q", got)
	}
	if got := http.Header(h).Values("X-Custom"); strings.Join(got, ",") != "a,b" {
		t.Errorf("X-Custom = %q, want both values in order", got)
	}
	for line, want := range map[string]string{
		"X-Custom":                 "not Name: value",
		"X Custom: a":              "not an HTTP header's name",
		": a":                      "not an HTTP header's name",
		"cache-control: no-store":  "Cache-Control is the server's own",
		"Content-Encoding: br":     "Content-Encoding is the server's own",
		"X-Custom: a\x00b":         "not an HTTP header's value",
		"X-Custom: a\r\nX-Other:b": "not an HTTP header's value",
	} {
		if err := h.Set(line); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("-header %q: %v, want an error saying %q", line, err, want)
		}
	}
}

func TestServeSendsHeadersWithEveryResponse(t *testing.T) {
	dir := t.TempDir()
	wasm := append([]byte("\x00asm\x01\x00\x00\x00"), bytes.Repeat([]byte{0}, 4096)...)
	const module = "app.0123456789.wasm"
	if err := os.WriteFile(filepath.Join(dir, module), wasm, 0o644); err != nil {
		t.Fatal(err)
	}
	copies, err := writeWebWasmCopies(filepath.Join(dir, module), "")
	if err != nil {
		t.Fatal(err)
	}
	if copies.gzipPath == "" {
		t.Fatal("the release wrote no client-decoded copy")
	}
	descriptor, err := json.Marshal(webApp{Release: true, Wasm: module, WasmGzip: copies.gzipPath})
	if err != nil {
		t.Fatal(err)
	}
	writeFiles(t, dir, map[string]string{"nsgo.json": string(descriptor), "index.html": "<!doctype html><title>App</title>"})
	const policy = "default-src 'self'; script-src 'self' 'wasm-unsafe-eval'; frame-ancestors https://portal.example"
	headers := headerFlags{}
	for _, line := range []string{"Content-Security-Policy: " + policy, "Cross-Origin-Opener-Policy: same-origin"} {
		if err := headers.Set(line); err != nil {
			t.Fatal(err)
		}
	}
	base := startServe(t, dir, http.Header(headers))
	client := &http.Client{Transport: &http.Transport{DisableCompression: true}}
	defer client.CloseIdleConnections()

	for _, tc := range []struct {
		name, path, accept, acceptEncoding, ifNoneMatch string
		status                                          int
		encoding, contentType, cacheControl             string
	}{
		{"page", "/", "text/html", "", "", http.StatusOK, "", "text/html; charset=utf-8", "no-cache"},
		{"descriptor", "/nsgo.json", "", "", "", http.StatusOK, "", "application/json", "no-cache"},
		{"route the page answers", "/levels/3", "text/html", "", "", http.StatusOK, "", "text/html; charset=utf-8", "no-cache"},
		{"module in Brotli", "/" + module, "", "br, gzip", "", http.StatusOK, "br", "application/wasm", "public, max-age=31536000, immutable"},
		{"module in gzip", "/" + module, "", "gzip", "", http.StatusOK, "gzip", "application/wasm", "public, max-age=31536000, immutable"},
		{"plain module", "/" + module, "", "identity", "", http.StatusOK, "", "application/wasm", "public, max-age=31536000, immutable"},
		{"client-decoded copy", "/" + copies.gzipPath, "", "br, gzip", "", http.StatusOK, "", "", "public, max-age=31536000, immutable"},
		{"Brotli copy by name", "/" + module + ".br", "", "", "", http.StatusOK, "", "", "public, max-age=31536000, immutable"},
		{"missing file", "/missing.js", "", "", "", http.StatusNotFound, "", "", ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			req, err := http.NewRequest(http.MethodGet, base+tc.path, nil)
			if err != nil {
				t.Fatal(err)
			}
			req.Header.Set("Accept", tc.accept)
			req.Header.Set("Accept-Encoding", tc.acceptEncoding)
			res, err := client.Do(req)
			if err != nil {
				t.Fatal(err)
			}
			body, err := io.ReadAll(res.Body)
			res.Body.Close()
			if err != nil {
				t.Fatal(err)
			}
			if res.StatusCode != tc.status {
				t.Fatalf("status %d, want %d: %s", res.StatusCode, tc.status, body)
			}
			if got := res.Header.Get("Content-Security-Policy"); got != policy {
				t.Errorf("Content-Security-Policy = %q, want %q", got, policy)
			}
			if got := res.Header.Get("Cross-Origin-Opener-Policy"); got != "same-origin" {
				t.Errorf("Cross-Origin-Opener-Policy = %q, want same-origin", got)
			}
			if got := res.Header.Get("Content-Encoding"); got != tc.encoding {
				t.Errorf("Content-Encoding = %q, want %q", got, tc.encoding)
			}
			if got := res.Header.Get("Content-Type"); tc.contentType != "" && got != tc.contentType {
				t.Errorf("Content-Type = %q, want %q", got, tc.contentType)
			}
			if got := res.Header.Get("Cache-Control"); tc.status == http.StatusOK && got != tc.cacheControl {
				t.Errorf("Cache-Control = %q, want %q", got, tc.cacheControl)
			}
			if tc.status != http.StatusOK || res.Header.Get("ETag") == "" && res.Header.Get("Last-Modified") == "" {
				return
			}
			// A revalidation that answers 304 carries them too.
			req.Header.Set("If-Modified-Since", res.Header.Get("Last-Modified"))
			res, err = client.Do(req)
			if err != nil {
				t.Fatal(err)
			}
			res.Body.Close()
			if res.StatusCode != http.StatusNotModified {
				t.Fatalf("revalidation answered %d, want 304", res.StatusCode)
			}
			if got := res.Header.Get("Content-Security-Policy"); got != policy {
				t.Errorf("304's Content-Security-Policy = %q, want %q", got, policy)
			}
		})
	}
}

// A release served by nsgo serve under a strict policy runs as the dev server runs the same build.
func TestServedWebBuildRunsAsTheDevServerRunsIt(t *testing.T) {
	fullmatrix.Needs(t, "js/wasm")
	if testing.Short() {
		t.Skip("builds a published web app")
	}
	if _, err := findBrowser(); err != nil {
		t.Skip(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Minute)
	defer cancel()
	keyOnNSGo(t, "js/wasm", "internal/testhost/testdata/site")
	p, err := load("../../internal/testhost/testdata/site")
	if err != nil {
		t.Fatal(err)
	}
	p.Release = true
	dir := t.TempDir()
	if err := buildWeb(ctx, p, dir, false); err != nil {
		t.Fatal(err)
	}
	const policy = "default-src 'self'; script-src 'self' 'wasm-unsafe-eval'; style-src 'self'"
	served := startServe(t, dir, http.Header{"Content-Security-Policy": {policy}})
	dev, err := startDevServer("127.0.0.1", 0, true)
	if err != nil {
		t.Fatal(err)
	}
	defer dev.close()
	dev.setHeaders(map[string]string{"Content-Security-Policy": policy})
	dev.serve(dir)

	b, err := startBrowser(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer b.close()
	run := func(url string) string {
		t.Helper()
		var console strings.Builder
		page, closePage, err := openWebPage(b, webPageOptions{url: "about:blank", width: 640, height: 480, out: &console})
		if err != nil {
			t.Fatal(err)
		}
		defer closePage()
		if _, err := page.call("Page.addScriptToEvaluateOnNewDocument", map[string]any{"source": `
			globalThis.violations = [];
			document.addEventListener("securitypolicyviolation", event => violations.push(event.effectiveDirective + ": " + event.blockedURI));
		`}); err != nil {
			t.Fatal(err)
		}
		if _, err := page.call("Page.navigate", map[string]any{"url": url}); err != nil {
			t.Fatal(err)
		}
		eval := func(expression string) any {
			raw, err := page.call("Runtime.evaluate", map[string]any{"expression": expression, "returnByValue": true})
			if err != nil {
				return nil
			}
			var result struct{ Result struct{ Value any } }
			if err := json.Unmarshal(raw, &result); err != nil {
				t.Fatal(err)
			}
			return result.Result.Value
		}
		const ran = `document.title === "Site" && document.querySelector('[data-testid="heading"]')?.textContent === "Site heading" && !!document.querySelector('a[data-testid="article"]')`
		for deadline := time.Now().Add(60 * time.Second); eval(ran) != true; time.Sleep(50 * time.Millisecond) {
			if time.Now().After(deadline) {
				t.Fatalf("%s: the app did not run; body=%q console=%s", url, eval("document.body.innerText"), console.String())
			}
		}
		if got := eval(`violations.join("\n")`); got != "" {
			t.Errorf("%s: the page broke its policy: %q", url, got)
		}
		got, _ := eval(`[document.title, document.body.innerText, getComputedStyle(document.querySelector('[data-testid="heading"]')).fontSize].join(" | ")`).(string)
		return got
	}
	fromServe, fromDev := run(served+"/"), run(dev.url()+"/")
	if fromServe != fromDev {
		t.Errorf("nsgo serve's page = %q, the dev server's = %q", fromServe, fromDev)
	}
}
