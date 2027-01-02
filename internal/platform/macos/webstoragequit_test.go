//go:build darwin && !ios

package macos

import (
	"crypto/rand"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"strings"
	"testing"
	"time"

	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/internal/engine"
)

// TestWebStorageWrittenBeforeQuitIsKept runs an app whose page, in the default store and in a named one, puts a value in localStorage and quits at once, by Quit and by closing its last window, and checks that the next run finds it: WebKit writes it half a second later, and launchd kills its network process with the app (#6963).
func TestWebStorageWrittenBeforeQuitIsKept(t *testing.T) {
	if os.Getenv("NSGO_TEST_STORAGE_QUIT") != "" {
		storageQuitApp(t)
		return
	}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html")
		q := r.URL.Query()
		fmt.Fprintf(w, `<!doctype html><script>const was = localStorage.getItem('v'); localStorage.setItem('v', %q); window.nsgo.postMessage(%q + ' was ' + was + ';');</script>`, q.Get("v"), q.Get("store"))
	}))
	defer server.Close()
	store, was := "nsgo-test-quit-"+rand.Text(), ""
	for _, quit := range []string{"quit", "quit", "quit", "close", "delete"} {
		val := rand.Text()
		cmd := exec.Command(os.Args[0], "-test.run=^"+t.Name()+"$", "-test.v")
		cmd.Env = append(os.Environ(), "NSGO_TEST_STORAGE_QUIT="+quit, "NSGO_TEST_SERVER="+server.URL, "NSGO_TEST_STORE="+store, "NSGO_TEST_VALUE="+val)
		out, err := cmd.CombinedOutput()
		if err != nil {
			t.Fatalf("%s: %v\n%s", quit, err, out)
		}
		for _, name := range []string{"default", "named"} {
			if want := name + " was " + was + ";"; was != "" && !strings.Contains(string(out), want) {
				t.Errorf("the run after an app that ended at once: want %q in\n%s", want, out)
			}
		}
		was = val
	}
}

// storageQuitApp is a run of TestWebStorageWrittenBeforeQuitIsKept's app, which ends as NSGO_TEST_STORAGE_QUIT says once both pages stored their value; the last deletes the named store.
func storageQuitApp(t *testing.T) {
	quit, store := os.Getenv("NSGO_TEST_STORAGE_QUIT"), os.Getenv("NSGO_TEST_STORE")
	var window *core.Window
	app := func(cx *core.Scope) core.Node {
		shown, stored := core.NewSignal(cx, true), 0
		heard := func(m string) {
			t.Log(m)
			if stored++; stored < 2 {
				return
			}
			switch quit {
			case "quit":
				cx.Quit()
			case "close":
				window.Close()
			default:
				shown.Set(false)
				cx.Post(func() {
					cx.DeleteWebsiteDataStore(store, func(err error) {
						if err != nil {
							t.Errorf("DeleteWebsiteDataStore: %v", err)
						}
						cx.Quit()
					})
				})
			}
		}
		page := func(name, store string) core.Node {
			return core.WebView{Source: core.WebSrc(os.Getenv("NSGO_TEST_SERVER") + "/?store=" + name + "&v=" + os.Getenv("NSGO_TEST_VALUE")), DataStore: store,
				Style: core.Style{Width: core.Pt(100), Height: core.Pt(100)}, OnMessage: heard}
		}
		return core.Show{When: shown.Get, Then: func(*core.Scope) core.Node {
			return core.View{Children: []core.Node{page("default", ""), page("named", store)}}
		}}
	}
	watchdog := time.AfterFunc(45*time.Second, func() { panic("storageQuitApp timed out") })
	defer watchdog.Stop()
	root := engine.App(app)
	if quit == "close" {
		root = core.AppRoot(func(cx *core.Scope) {
			window = cx.OpenWindow(core.WindowOptions{Title: "Web storage", Width: 200, Height: 240}, app)
		})
	}
	onMain(func() { Run(root, Options{Title: "Web storage", Width: 200, Height: 240}) })
}
