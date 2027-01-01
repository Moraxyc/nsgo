package main

import (
	"crypto/sha1"
	"encoding/base64"
	"flag"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/nsgo-dev/nsgo/internal/fullmatrix"
)

// TestPageServerHelper is the command the tests below give -server: a server that upgrades WebSockets of the page's origin alone.
func TestPageServerHelper(t *testing.T) {
	if os.Getenv("NSGO_PAGE_SERVER_HELPER") != "1" {
		t.Skip("run as a server by the tests below")
	}
	switch flag.Arg(0) {
	case "exit":
		os.Exit(3)
	case "deaf":
		time.Sleep(time.Hour)
	}
	http.ListenAndServe(os.Getenv(testServerAddrEnv), http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Origin") != os.Getenv(testPageOriginEnv) {
			http.Error(w, "another origin", http.StatusForbidden)
			return
		}
		sum := sha1.Sum([]byte(r.Header.Get("Sec-WebSocket-Key") + "258EAFA5-E914-47DA-95CA-C5AB0DC85B11"))
		w.Header().Set("Connection", "Upgrade")
		w.Header().Set("Upgrade", "websocket")
		w.Header().Set("Sec-WebSocket-Accept", base64.StdEncoding.EncodeToString(sum[:]))
		w.WriteHeader(http.StatusSwitchingProtocols)
		conn, _, err := http.NewResponseController(w).Hijack()
		if err == nil {
			time.Sleep(time.Minute)
			conn.Close()
		}
	}))
	os.Exit(1)
}

func pageServerRun(t *testing.T, mode string) string {
	t.Helper()
	t.Setenv("NSGO_PAGE_SERVER_HELPER", "1")
	bin := "'" + os.Args[0] + "'"
	if runtime.GOOS == "windows" {
		bin = `"` + os.Args[0] + `"`
	}
	return bin + " -test.run=^TestPageServerHelper$ -- " + mode
}

func TestTestServerKnowsTheOriginAndStops(t *testing.T) {
	const origin = "http://127.0.0.1:1234"
	s, err := startTestServer(t.Context(), pageServerRun(t, "serve"), []string{testPageOriginEnv + "=" + origin})
	if err != nil {
		t.Fatal(err)
	}
	for from, want := range map[string]int{origin: http.StatusSwitchingProtocols, "http://127.0.0.1:1235": http.StatusForbidden} {
		req, err := http.NewRequest(http.MethodGet, "http://"+s.addr, nil)
		if err != nil {
			t.Fatal(err)
		}
		req.Header.Set("Origin", from)
		req.Header.Set("Connection", "Upgrade")
		req.Header.Set("Upgrade", "websocket")
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		resp.Body.Close()
		if resp.StatusCode != want {
			t.Errorf("a page of %s gets %d, want %d", from, resp.StatusCode, want)
		}
	}
	s.stop()
	if _, port, _ := strings.Cut(s.addr, ":"); listening(port) {
		t.Error("the server still listens after stop")
	}
}

func TestTestServerThatNeverListens(t *testing.T) {
	limit := testServerStart
	testServerStart = 300 * time.Millisecond
	defer func() { testServerStart = limit }()
	if _, err := startTestServer(t.Context(), pageServerRun(t, "deaf"), nil); err == nil || !strings.Contains(err.Error(), "has to listen on the address in NSGO_TEST_SERVER_ADDR") {
		t.Errorf("a command that does not listen gives %v", err)
	}
	testServerStart = limit
	if _, err := startTestServer(t.Context(), pageServerRun(t, "exit"), nil); err == nil || !strings.Contains(err.Error(), "exited before it listened") {
		t.Errorf("a command that exits gives %v", err)
	}
}

func TestServerFlagNeedsTheWeb(t *testing.T) {
	for _, target := range []string{"", "android"} {
		if err := runTests(t.Context(), &project{Dir: t.TempDir()}, testOptions{target: target, server: "true"}); err == nil || !strings.Contains(err.Error(), "-server goes with -target web") {
			t.Errorf("with -target %q, -server gives %v", target, err)
		}
	}
}

func TestWebPageServer(t *testing.T) {
	fullmatrix.Needs(t, "js/wasm")
	if testing.Short() {
		t.Skip("builds and runs a test in a browser")
	}
	if _, err := findBrowser(); err != nil {
		t.Skip(err)
	}
	keyOnNSGo(t, "js/wasm", "internal/testhost/testdata/pageserver")
	p, err := loadForTest(filepath.Join("..", "..", "internal", "testhost", "testdata", "pageserver"), nil)
	if err != nil {
		t.Fatal(err)
	}
	if err := runTests(t.Context(), p, testOptions{target: "web", timeout: time.Minute, server: pageServerRun(t, "serve")}); err != nil {
		t.Fatal(err)
	}
}
