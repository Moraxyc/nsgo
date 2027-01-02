//go:build darwin && !ios

package macos

import (
	"crypto/rand"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/nsgo-dev/nsgo/core"
)

// TestWebFrameStorageEndsWithTheApp runs an app twice whose page and its frames, one on another port of the page's host and one on another host, each count their loads in localStorage and IndexedDB: the DataStore keeps the page's counts and loses the frames', as WebView.DataStore says (#5700). Once WebKit keeps them, the documentation can drop that.
func TestWebFrameStorageEndsWithTheApp(t *testing.T) {
	if os.Getenv("NSGO_TEST_FRAMES_PROCESS") != "" {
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

	store := "nsgo-test-frames-" + rand.Text()
	for run := 1; run <= 2; run++ {
		cmd := exec.Command(os.Args[0], "-test.run=^"+t.Name()+"$", "-test.v")
		cmd.Env = append(os.Environ(), "NSGO_TEST_FRAMES_PROCESS="+strconv.Itoa(run), "NSGO_TEST_SERVER="+server.URL, "NSGO_TEST_STORE="+store)
		out, err := cmd.CombinedOutput()
		if err != nil {
			t.Fatalf("%v\n%s", err, out)
		}
		if want := fmt.Sprintf("counts: page %[1]d/%[1]d, 127.0.0.1 1/1, localhost 1/1\n", run); !strings.Contains(string(out), want) {
			t.Errorf("got\n%s\nwant %s", out, want)
		}
	}
}

// frameStorageApp is a run of TestWebFrameStorageEndsWithTheApp's app: it logs the counts its page posts, and the second deletes the named store.
func frameStorageApp(t *testing.T) {
	store := os.Getenv("NSGO_TEST_STORE")
	app := func(cx *core.Scope) core.Node {
		counted := core.NewSignal(cx, false)
		return core.Show{When: func() bool { return !counted.Get() }, Then: func(*core.Scope) core.Node {
			return core.WebView{Source: core.WebSrc(os.Getenv("NSGO_TEST_SERVER") + "/page"), DataStore: store,
				Style: core.Style{Width: core.Pt(300), Height: core.Pt(200)},
				OnMessage: func(m string) {
					t.Logf("counts: %s", m)
					if os.Getenv("NSGO_TEST_FRAMES_PROCESS") == "1" {
						cx.Quit()
						return
					}
					counted.Set(true)
					cx.Post(func() {
						cx.DeleteWebsiteDataStore(store, func(err error) {
							if err != nil {
								t.Errorf("DeleteWebsiteDataStore: %v", err)
							}
							cx.Quit()
						})
					})
				}}
		}}
	}
	watchdog := time.AfterFunc(45*time.Second, func() { panic("frameStorageApp timed out") })
	defer watchdog.Stop()
	onMain(func() { Run(app, Options{Title: "Web frame storage", Width: 320, Height: 240}) })
}
