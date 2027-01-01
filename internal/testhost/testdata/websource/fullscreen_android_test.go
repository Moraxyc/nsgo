package websource_test

import (
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/nsgotest"
)

// ownFullScreenPage and framedFullScreenPage put their whole page in full screen by a tap, the second from a frame that may.
const (
	ownFullScreenPage = `<!doctype html><body style="margin:0;height:100vh">
<script>
const post = m => window.nsgo.postMessage(m);
document.body.onclick = () => document.body.requestFullscreen().catch(e => post(String(e)));
document.addEventListener('fullscreenchange', () => post('page:' + Boolean(document.fullscreenElement)));
onload = () => post('ready');
</script>`
	framedFullScreenPage = `<!doctype html><body style="margin:0">
<script>
const post = m => window.nsgo.postMessage(m);
addEventListener('message', e => post(e.data));
document.addEventListener('fullscreenchange', () => post('page:' + Boolean(document.fullscreenElement)));
</script>
<iframe allow="fullscreen" style="display:block;border:0;width:100vw;height:100vh" srcdoc="<body style='margin:0;height:100vh' onclick='document.body.requestFullscreen().catch(e => parent.postMessage(String(e), &quot;*&quot;))'><script>onload = () => parent.postMessage('ready', '*')</script>"></iframe>`
)

func TestWebElementFullScreenOnAndroid(t *testing.T) { androidFullScreen(t, ownFullScreenPage) }

func TestWebFrameFullScreenOnAndroid(t *testing.T) { androidFullScreen(t, framedFullScreenPage) }

// androidFullScreen checks that html's script, Back, a hidden view and a removed one each end its full screen, that the app and a page still there hear so, and that Back reaches the app only afterwards.
func androidFullScreen(t *testing.T, html string) {
	t.Helper()
	if nsgotest.Target() != "android" {
		t.Skip("checks the system WebView's element full screen")
	}
	var mu sync.Mutex
	var heard []string
	record := func(s string) {
		mu.Lock()
		defer mu.Unlock()
		heard = append(heard, s)
	}
	var ref core.Ref
	var hidden, removed *core.Signal[bool]
	a := nsgotest.Start(t, func(cx *core.Scope) core.Node {
		hidden, removed = core.NewSignal(cx, false), core.NewSignal(cx, false)
		cx.OnBackPress(func() bool { record("app:back"); return true })
		page := func(*core.Scope) core.Node {
			return core.WebView{
				Ref: &ref, Source: core.WebHTML(html, ""), TestID: "page",
				Style:     core.Style{Width: core.Pt(240), Height: core.Pt(160)},
				OnMessage: record,
				OnFullScreenChange: func(full bool) {
					if full {
						record("app:true")
					} else {
						record("app:false")
					}
				},
			}
		}
		return core.View{StyleFunc: func() core.Style {
			if hidden.Get() {
				return core.Style{Display: core.DisplayNone}
			}
			return core.Style{}
		}, Children: []core.Node{core.Show{When: func() bool { return !removed.Get() }, Then: page}}}
	})
	wait := func(want ...string) {
		t.Helper()
		deadline := time.Now().Add(20 * time.Second)
		all := func() bool {
			mu.Lock()
			defer mu.Unlock()
			return !slices.ContainsFunc(want, func(s string) bool { return !slices.Contains(heard, s) })
		}
		a.WaitUntil(25*time.Second, func() bool { return all() || time.Now().After(deadline) })
		if !all() {
			mu.Lock()
			defer mu.Unlock()
			t.Fatalf("heard %v, want %v", heard, want)
		}
	}
	clear := func() {
		mu.Lock()
		defer mu.Unlock()
		heard = nil
	}
	enter := func() {
		t.Helper()
		clear()
		a.Drag("id:page")
		wait("app:true", "page:true")
		clear()
	}
	size := func() string {
		answered := make(chan string, 1)
		a.Post(func() {
			ref.Evaluate("innerWidth + 'x' + innerHeight", func(json string, _ error) { answered <- strings.Trim(json, `"`) })
		})
		a.WaitUntil(20*time.Second, func() bool { return len(answered) > 0 })
		return <-answered
	}
	restored := func() {
		t.Helper()
		for deadline := time.Now().Add(20 * time.Second); size() != "240x160"; {
			if time.Now().After(deadline) {
				t.Fatalf("the page is %s after full screen, want 240x160", size())
			}
		}
	}
	wait("ready")
	restored()

	enter()
	a.Post(func() { ref.InjectJavaScript("document.exitFullscreen()") })
	wait("app:false", "page:false")
	restored()

	enter()
	a.Back()
	wait("app:false", "page:false")
	mu.Lock()
	if slices.Contains(heard, "app:back") {
		t.Errorf("the app heard the Back that left full screen: %v", heard)
	}
	mu.Unlock()
	restored()
	a.Back()
	wait("app:back")

	enter()
	a.Post(func() { hidden.Set(true) })
	wait("app:false", "page:false")
	a.Post(func() { hidden.Set(false) })
	a.Settle()
	restored()

	enter()
	a.Post(func() { removed.Set(true) })
	a.Settle()
	a.Back()
	wait("app:back")
}
