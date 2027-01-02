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

// fullScreenPage asks for full screen on a click, in the page's left half itself and in its right half from a frame that may.
const fullScreenPage = `<!doctype html>
<style>
body { margin: 0; display: flex; }
#own { width: 120px; height: 160px; }
iframe { width: 120px; height: 160px; border: 0; }
</style>
<div id="own"></div>
<iframe allow="fullscreen" srcdoc="<body style='margin:0;height:160px' onclick='document.body.requestFullscreen().catch(e => parent.postMessage(String(e), &quot;*&quot;))'><script>parent.postMessage('frame ready', '*')</script>"></iframe>
<script>
const post = m => window.nsgo.postMessage(m);
own.onclick = () => own.requestFullscreen ? own.requestFullscreen().catch(e => post(String(e))) : post('no requestFullscreen');
addEventListener('message', e => post(e.data));
document.addEventListener('fullscreenchange', () => post('page:' + Boolean(document.fullscreenElement)));
</script>`

// TestWebElementFullScreen puts an element of a page, then one of a frame that may, in full screen by a click, leaves by script, and checks that the app hears both and the view has its size back.
func TestWebElementFullScreen(t *testing.T) {
	target := nsgotest.Target()
	switch target {
	case "macos", "linux", "windows":
	default:
		t.Skip("checks the desktop web views' element full screen")
	}
	var mu sync.Mutex
	var heard []string
	var loadErr error
	record := func(s string) {
		mu.Lock()
		defer mu.Unlock()
		heard = append(heard, s)
	}
	var ref core.Ref
	var scope *core.Scope
	a := nsgotest.Start(t, func(cx *core.Scope) core.Node {
		scope = cx
		return core.View{OnPress: func(core.PressEvent) {}, Children: []core.Node{core.WebView{
			Ref: &ref, Source: core.WebHTML(fullScreenPage, ""), TestID: "page",
			Style:     core.Style{Width: core.Pt(240), Height: core.Pt(160)},
			OnMessage: record,
			OnFullScreenChange: func(full bool) {
				if full {
					record("app:true")
				} else {
					record("app:false")
				}
			},
			OnError: func(err error) {
				mu.Lock()
				defer mu.Unlock()
				loadErr = err
			},
		}}}
	}, nsgotest.Size(240, 160))
	wait := func(timeout time.Duration, want string) {
		t.Helper()
		deadline := time.Now().Add(timeout)
		a.WaitUntil(timeout+5*time.Second, func() bool {
			mu.Lock()
			defer mu.Unlock()
			return slices.Contains(heard, want) || loadErr != nil || time.Now().After(deadline)
		})
		mu.Lock()
		defer mu.Unlock()
		if loadErr != nil {
			t.Fatalf("the page did not load: %v", loadErr)
		}
		if !slices.Contains(heard, want) {
			t.Fatalf("no %q; heard %v", want, heard)
		}
	}
	wait(30*time.Second, "frame ready")
	var supported bool
	a.Post(func() { supported = scope.Env().CanSendInput() })
	a.Settle()
	if !supported {
		t.Skip("this session cannot send trusted input")
	}
	evaluate := func(script string) string {
		t.Helper()
		answered := make(chan string, 1)
		a.Post(func() { ref.Evaluate(script, func(json string, _ error) { answered <- strings.Trim(json, `"`) }) })
		a.WaitUntil(20*time.Second, func() bool { return len(answered) > 0 })
		return <-answered
	}
	if got := evaluate("typeof own.requestFullscreen + ' ' + document.fullscreenEnabled"); target == "macos" && got != "function true" {
		t.Fatalf("the page may not ask for full screen: %s", got)
	}
	if target == "macos" && inVirtualMac() {
		t.Skip("WebKit's own full screen window never opens in a virtual Mac, even in an app without NSGo")
	}
	if evaluate("document.visibilityState") == "hidden" {
		t.Skip("another app's window covers the test's, where WebKit refuses full screen")
	}
	for _, x := range []core.Points{60, 180} {
		mu.Lock()
		heard = nil
		mu.Unlock()
		a.Post(func() { ref.SendInput(core.WebClick(x, 80)) })
		wait(20*time.Second, "app:true")
		// WebKitGTK tells the page only once the window manager answers, and Linux's test display has none.
		if target != "linux" {
			wait(20*time.Second, "page:true")
		}
		a.Post(func() { ref.InjectJavaScript("document.exitFullscreen()") })
		wait(20*time.Second, "app:false")
		if target != "linux" {
			wait(20*time.Second, "page:false")
		}
		for deadline := time.Now().Add(20 * time.Second); ; {
			size := evaluate("innerWidth + 'x' + innerHeight")
			if size == "240x160" {
				break
			} else if time.Now().After(deadline) {
				t.Fatalf("the page is %s after full screen, want 240x160", size)
			}
		}
	}
}
