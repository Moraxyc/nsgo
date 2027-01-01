package websource_test

import (
	"sync"
	"testing"
	"time"

	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/nsgotest"
)

// An iPhone's web view takes no input from the app, so the platform says so, which lets an app send its page script events instead, and what is sent all the same does no harm.
func TestWebTrustedInputOnIOS(t *testing.T) {
	if nsgotest.Target() != "ios_simulator" {
		t.Skip("checks the web view of iOS")
	}
	var mu sync.Mutex
	var ready bool
	var ref core.Ref
	var scope *core.Scope
	a := nsgotest.Start(t, func(cx *core.Scope) core.Node {
		scope = cx
		return core.WebView{
			Ref: &ref, Source: core.WebHTML(`<!doctype html><button>Press</button><script>window.nsgo.postMessage('ready')</script>`, ""), TestID: "page",
			Style: core.Style{Width: core.Pt(240), Height: core.Pt(240)},
			OnMessage: func(string) {
				mu.Lock()
				defer mu.Unlock()
				ready = true
			},
		}
	})
	a.WaitUntil(30*time.Second, func() bool {
		mu.Lock()
		defer mu.Unlock()
		return ready
	})
	for _, in := range []core.WebInput{core.WebClick(20, 20), core.WebText("a"), core.WebKey("Enter"), core.WebDown(20, 20), core.WebUp(40, 20)} {
		var given bool
		a.Post(func() {
			given = scope.Env().CanSendWebInput(in)
			ref.SendInput(in)
		})
		a.Settle()
		if given {
			t.Errorf("CanSendWebInput(%+v) = true, but the page takes none of it", in)
		}
	}
}
