package websource_test

import (
	"slices"
	"sync"
	"testing"
	"time"

	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/nsgotest"
)

// TestWebViewLoadsWhileHidden makes a web view under DisplayNone, as the test host does without a Ref.Reload, and checks that the platform loads its page there and runs its scripts, then lays it out as it shows.
func TestWebViewLoadsWhileHidden(t *testing.T) {
	switch nsgotest.Target() {
	case "macos", "ios_simulator", "ios", "linux", "windows", "android":
	default:
		t.Skip("checks the web views that load while hidden")
	}
	var mu sync.Mutex
	var heard []string
	var loadErr error
	var ref core.Ref
	var hidden *core.Signal[bool]
	a := nsgotest.Start(t, func(cx *core.Scope) core.Node {
		hidden = core.NewSignal(cx, true)
		return core.View{
			StyleFunc: func() core.Style {
				if hidden.Get() {
					return core.Style{Display: core.DisplayNone}
				}
				return core.Style{}
			},
			Children: []core.Node{core.WebView{
				Ref: &ref,
				// Without a viewport iOS lays a page out for a desktop's width.
				Source: core.WebHTML(`<meta name="viewport" content="width=device-width"><script>window.nsgo.postMessage('loaded')</script>`, ""),
				Style:  core.Style{Width: core.Pt(240), Height: core.Pt(140)},
				OnMessage: func(message string) {
					mu.Lock()
					defer mu.Unlock()
					heard = append(heard, message)
				},
				OnError: func(err error) {
					mu.Lock()
					defer mu.Unlock()
					loadErr = err
				},
			}},
		}
	}, nsgotest.Size(260, 160))
	a.WaitUntil(30*time.Second, func() bool {
		mu.Lock()
		defer mu.Unlock()
		return len(heard) > 0 || loadErr != nil
	})
	mu.Lock()
	if loadErr != nil || !slices.Equal(heard, []string{"loaded"}) {
		t.Errorf("the hidden page said %v, %v", heard, loadErr)
	}
	mu.Unlock()
	a.Post(func() { hidden.Set(false) })
	type answer struct {
		json string
		err  error
	}
	answers := make(chan answer, 1)
	// The size reaches the page after the view shows.
	for deadline := time.Now().Add(20 * time.Second); ; time.Sleep(50 * time.Millisecond) {
		a.Post(func() {
			ref.Evaluate(`innerWidth`, func(json string, err error) { answers <- answer{json, err} })
		})
		a.WaitUntil(10*time.Second, func() bool { return len(answers) > 0 })
		got := <-answers
		if got.err == nil && got.json == "240" {
			return
		}
		if got.err != nil || time.Now().After(deadline) {
			t.Fatalf("the shown page is %s wide, %v", got.json, got.err)
		}
	}
}

// TestWebViewLoadsInAHiddenLayer loads pages in a layer hidden with VisibilityHidden, as an app keeps the tabs behind the one it shows: each load ends and answers scripts at the view's own size while nothing of it is on screen, and the page paints once its layer shows.
func TestWebViewLoadsInAHiddenLayer(t *testing.T) {
	switch nsgotest.Target() {
	case "macos", "ios_simulator", "ios", "linux", "windows", "android":
	default:
		t.Skip("checks the web views that load while hidden")
	}
	const first, second = `<!doctype html><meta name="viewport" content="width=device-width"><title>First</title><style>html{background:#f00}</style>`, `<!doctype html><meta name="viewport" content="width=device-width"><title>Second</title><style>html{background:#f00}</style>`
	var ref core.Ref
	var hidden *core.Signal[bool]
	// 240 by 144 points are whole pixels at Android's densities, 2.625 (420 dpi) included, where Chromium rounds a page of 140 points up to 141.
	height := "innerHeight"
	if target := nsgotest.Target(); target == "ios" || target == "ios_simulator" {
		// iOS takes what the status bar covers off the page's height, here at the screen's top.
		height = "innerHeight > 0 && innerHeight <= 144 ? 144 : innerHeight"
	}
	loads := make(chan struct{}, 8)
	fails := make(chan error, 8)
	a := nsgotest.Start(t, func(cx *core.Scope) core.Node {
		hidden = core.NewSignal(cx, true)
		return core.View{Style: core.Style{Width: core.Pt(260), Height: core.Pt(160), Background: core.RGB(0x0000ff)}, Children: []core.Node{
			core.View{
				StyleFunc: func() core.Style {
					if hidden.Get() {
						return core.Style{Visibility: core.VisibilityHidden}
					}
					return core.Style{}
				},
				Children: []core.Node{core.WebView{
					Ref: &ref, Source: core.WebHTML(first, ""), Style: core.Style{Width: core.Pt(240), Height: core.Pt(144)},
					OnLoad:  func(core.WebNavigation) { loads <- struct{}{} },
					OnError: func(err error) { fails <- err },
				}},
			},
		}}
	}, nsgotest.Size(260, 160))
	loaded := func(title string) {
		t.Helper()
		a.WaitUntil(30*time.Second, func() bool { return len(loads) > 0 || len(fails) > 0 })
		select {
		case err := <-fails:
			t.Fatalf("%s did not load: %v", title, err)
		case <-loads:
		}
		type answer struct {
			json string
			err  error
		}
		answers := make(chan answer, 1)
		// The size reaches the page on another way than its content, so the page can answer before it has it.
		for deadline := time.Now().Add(10 * time.Second); ; time.Sleep(50 * time.Millisecond) {
			a.Post(func() {
				ref.Evaluate(`[document.title, innerWidth, `+height+`]`, func(json string, err error) { answers <- answer{json, err} })
			})
			a.WaitUntil(10*time.Second, func() bool { return len(answers) > 0 })
			got := <-answers
			if got.err == nil && got.json == `["`+title+`",240,144]` {
				break
			}
			if got.err != nil || time.Now().After(deadline) {
				t.Fatalf("the hidden page %s answered %s, %v", title, got.json, got.err)
			}
		}
	}
	// red reports whether the page is on screen in its color, over the window's blue. It looks near the corner, as a phone captures its whole screen, most of it beside the page.
	red := func() bool {
		img := a.Capture()
		b := img.Bounds()
		r, _, blue, _ := img.At(b.Min.X+b.Dx()/10, b.Min.Y+b.Dx()/10).RGBA()
		return r > 0xd000 && blue < 0x3000
	}
	loaded("First")
	a.Post(func() { ref.Load(core.WebHTML(second, "")) })
	loaded("Second")
	if red() {
		t.Fatal("the hidden page is on screen")
	}
	a.Post(func() { hidden.Set(false) })
	a.WaitUntil(10*time.Second, red)
}
