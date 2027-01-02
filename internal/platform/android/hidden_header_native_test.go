//go:build android && nsgotest

package android

import (
	"sync/atomic"
	"testing"
	"time"

	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/internal/testhost"
)

// A page whose header is hidden starts at the window's top edge, so it keeps the status bar's inset; one below an opaque header has none left.
func TestHiddenHeaderKeepsSafeArea(t *testing.T) {
	var hidden *core.Signal[bool]
	var window, page atomic.Pointer[core.Edges]
	surface, err := testhost.Current().Open(func(cx *core.Scope) core.Node {
		hidden = core.NewSignal(cx, true)
		cx.Effect(func() { safe := cx.Env().SafeArea(); window.Store(&safe) })
		return core.Stack{Style: core.Style{FlexGrow: 1}, Children: []core.Node{core.Dynamic(func(*core.Scope) core.Node {
			return core.Screen{Title: "Page", HeaderHidden: hidden.Get(), Children: []core.Node{core.Dynamic(func(cx *core.Scope) core.Node {
				safe := core.Insets(cx)
				page.Store(&safe)
				return core.View{Style: core.Style{FlexGrow: 1}}
			})}}
		})}}
	}, testhost.Options{})
	if err != nil {
		t.Fatal(err)
	}
	s := surface.(*testSurface)
	s.Sync()
	if window.Load().Top == 0 {
		t.Skip("the device's window has no status bar inset")
	}
	for _, hide := range []bool{true, false, true} {
		hidden.Set(hide)
		s.Sync()
		want := core.Points(0)
		if hide {
			want = window.Load().Top
		}
		for end := time.Now().Add(5 * time.Second); page.Load().Top != want && time.Now().Before(end); time.Sleep(20 * time.Millisecond) {
		}
		// The host reports the page's insets after its layout, so a wrong value may follow the right one.
		time.Sleep(200 * time.Millisecond)
		s.Sync()
		if got := page.Load().Top; got != want {
			t.Errorf("HeaderHidden %v: the page's top inset = %v, want %v", hide, got, want)
		}
	}
}
