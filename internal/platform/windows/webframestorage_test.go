//go:build windows

package windows

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"strings"
	"testing"
	"time"

	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/internal/driver"
)

// TestWebFrameStorageSurvivesRestarts runs an app twice whose page and its frames, one on another port of the page's host and one on another host, each count their loads in localStorage and IndexedDB: a named DataStore keeps the frames' counts as it keeps the page's, which on macOS it does not (#5700). Each run is a process of its own, as WebView2 keeps one environment per profile and thread.
func TestWebFrameStorageSurvivesRestarts(t *testing.T) {
	if testing.Short() {
		t.Skip("opens a window")
	}
	if _, err := findWebView2(); err != nil {
		t.Skip(err)
	}
	if os.Getenv("NSGO_TEST_WEBVIEW2_PROCESS") == t.Name() {
		frameStorageApp(t)
		return
	}
	// A document posts its counts to the page, or the page all three to the app, once they are stored.
	const count = `<!doctype html><script>
const loads = Number(localStorage.getItem('loads') || 0) + 1;
localStorage.setItem('loads', loads);
const counted = new Promise((resolve, reject) => {
	const open = indexedDB.open('nsgo', 1);
	open.onupgradeneeded = () => open.result.createObjectStore('s');
	open.onerror = () => reject(open.error);
	open.onsuccess = () => {
		const tx = open.result.transaction('s', 'readwrite'), s = tx.objectStore('s'), get = s.get('loads');
		let n;
		get.onsuccess = () => { n = (get.result || 0) + 1; s.put(n, 'loads'); };
		tx.oncomplete = () => resolve(loads + '/' + n);
	};
}).catch(e => loads + '/' + e.name);
`
	mux := http.NewServeMux()
	page := func(path, script string) {
		mux.HandleFunc(path, func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Content-Type", "text/html")
			fmt.Fprint(w, count+script)
		})
	}
	server, other := httptest.NewServer(mux), httptest.NewServer(mux)
	defer server.Close()
	defer other.Close()
	page("/frame", `counted.then(c => parent.postMessage(location.hostname + ' ' + c, '*'));</script>`)
	page("/page", `const got = [counted.then(c => 'page ' + c)];
for (const src of ['`+other.URL+`/frame', '`+strings.Replace(server.URL, "127.0.0.1", "localhost", 1)+`/frame']) {
	got.push(new Promise(resolve => addEventListener('message', e => { if (e.origin === new URL(src).origin) resolve(e.data); })));
	const frame = document.createElement('iframe');
	frame.src = src;
	document.documentElement.append(frame);
}
Promise.all(got).then(c => window.nsgo.postMessage(c.join(', ')));</script>`)

	dir := profileDir(t)
	for _, loads := range []string{"1/1", "2/2"} {
		cmd := exec.Command(os.Args[0], "-test.run=^"+t.Name()+"$", "-test.v")
		cmd.Env = append(os.Environ(), "NSGO_TEST_WEBVIEW2_PROCESS="+t.Name(), "NSGO_TEST_SERVER="+server.URL, "APPDATA="+dir, "LOCALAPPDATA="+dir)
		out, err := cmd.CombinedOutput()
		if err != nil {
			t.Fatalf("%v\n%s", err, out)
		}
		if strings.Contains(string(out), "--- SKIP") {
			t.Skipf("%s", out)
		}
		if want := fmt.Sprintf("counts: page %[1]s, 127.0.0.1 %[1]s, localhost %[1]s\n", loads); !strings.Contains(string(out), want) {
			t.Fatalf("got\n%s\nwant %s", out, want)
		}
	}
}

// frameStorageApp is a run of TestWebFrameStorageSurvivesRestarts's app: it logs the counts its page posts.
func frameStorageApp(t *testing.T) {
	title := "nsgo-web-frame-storage"
	app := func(cx *core.Scope) core.Node {
		return core.WebView{Source: core.WebSrc(os.Getenv("NSGO_TEST_SERVER") + "/page"), DataStore: "frames",
			Style: core.Style{Width: driver.Pt(300), Height: driver.Pt(200)},
			OnMessage: func(m string) {
				t.Logf("counts: %s", m)
				// No event tells when the engine has written localStorage.
				cx.AfterFunc(2*time.Second, func() { cx.SetTitle(title + "|done") })
			}}
	}
	rt := startRunThread(t, app, Options{Title: title, Width: 320, Height: 240})
	hwnd := waitForWindow(t, title, rt.done)
	if hwnd == 0 {
		return
	}
	rt.setHWND(hwnd)
	// The first start of the browser process can take a while.
	deadline := time.Now().Add(30 * time.Second)
	for got := windowText(hwnd); got != title+"|done"; got = windowText(hwnd) {
		if time.Now().After(deadline) {
			t.Fatalf("window title = %q, want %q", got, title+"|done")
		}
		time.Sleep(20 * time.Millisecond)
	}
}
