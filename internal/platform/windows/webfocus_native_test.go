//go:build windows

package windows

import (
	"encoding/json"
	"fmt"
	"testing"
	"time"

	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/internal/driver"
)

const webTabFocusPage = `<!doctype html>
<h1>Heading in the page</h1>
<p>Text in the page</p>
<button id="first">First</button>
<button id="second">Second</button>
<script>
document.addEventListener('focusin', (e) => {
	if (e.target && e.target.id) {
		window.nsgo.postMessage('focus:' + e.target.id);
	}
});
</script>`

// sendWebTab sends a trusted Tab (or Shift+Tab) key to the window's WebView2
// via CDP Input.dispatchKeyEvent so the test does not rely on physical focus.
func sendWebTab(t *testing.T, hwnd uintptr, shift bool) {
	t.Helper()
	var mods driver.Modifiers
	if shift {
		mods.Shift = true
	}
	events := webKeyEventsForInput(driver.WebInput{Kind: driver.WebInputKey, Key: "Tab", Modifiers: mods})
	for _, ev := range events {
		params, err := json.Marshal(ev)
		if err != nil {
			t.Fatal(err)
		}
		answer := make(chan error, 1)
		onMain(t, hwnd, func(w *window) {
			for wv := range w.webs {
				wv.devTools("Input.dispatchKeyEvent", string(params), "dispatch Tab", func(_ string, err error) {
					answer <- err
				})
				return
			}
			answer <- fmt.Errorf("no WebView2 browser")
		})
		select {
		case err := <-answer:
			if err != nil {
				t.Fatal(err)
			}
		case <-time.After(10 * time.Second):
			t.Fatal("WebView2 did not acknowledge Tab")
		}
	}
}

func waitWebFocused(t *testing.T, hwnd uintptr, want bool) {
	t.Helper()
	deadline := time.Now().Add(10 * time.Second)
	for time.Now().Before(deadline) {
		var got bool
		onMain(t, hwnd, func(w *window) {
			got = w.focusedWeb() != nil
		})
		if got == want {
			return
		}
		time.Sleep(20 * time.Millisecond)
	}
	t.Fatalf("timed out waiting for web focused=%v", want)
}

func TestWebView2TabFocus(t *testing.T) {
	if !inWebHistoryProcess(t) {
		return
	}
	t.Setenv("WEBVIEW2_USER_DATA_FOLDER", webView2TestProfile(t))
	loaded := make(chan error, 1)
	messages := make(chan string, 16)
	const title = "NSGo web tab focus"
	hwnd := startApp(t, title, func(cx *core.Scope) core.Node {
		focused := core.NewSignal(cx, "none")
		cx.Effect(func() { cx.SetTitle(title + "|" + focused.Get()) })
		btnStyle := core.Style{
			Width:        core.Pt(120),
			Height:       core.Pt(32),
			Background:   core.RGB(0x222222),
			FocusVisible: &core.Style{Background: core.RGB(0x123456)},
		}
		return core.VStack(core.Style{Width: core.Pct(100), Height: core.Pct(100), Padding: core.All(16), Gap: 8},
			core.View{
				TestID:  "before",
				Style:   btnStyle,
				OnPress: func(core.PressEvent) {},
				OnFocus: func() { focused.Set("before") },
			},
			core.WebView{
				TestID:    "page",
				Source:    core.WebHTML(webTabFocusPage, ""),
				Style:     core.Style{Width: core.Pct(100), Height: core.Pt(140)},
				OnLoad:    func(core.WebNavigation) { loaded <- nil },
				OnError:   func(err error) { loaded <- err },
				OnMessage: func(s string) { messages <- s },
			},
			core.View{
				TestID:  "after",
				Style:   btnStyle,
				OnPress: func(core.PressEvent) {},
				OnFocus: func() { focused.Set("after") },
			},
		)
	}, 420, 320)

	select {
	case err := <-loaded:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(30 * time.Second):
		t.Fatal("web view did not load")
	}

	waitFocused := func(want string) {
		t.Helper()
		waitForTitle(t, hwnd, title+"|"+want, 10*time.Second)
	}
	waitMessage := func(want string) {
		t.Helper()
		deadline := time.After(10 * time.Second)
		for {
			select {
			case got := <-messages:
				if got == want {
					return
				}
				t.Fatalf("page message = %q, want %q", got, want)
			case <-deadline:
				t.Fatalf("timed out waiting for page message %q", want)
			}
		}
	}

	// 1. Tab to Before.
	onMain(t, hwnd, func(w *window) {
		if !w.tab(false) {
			t.Fatal("initial Tab returned false")
		}
	})
	waitFocused("before")

	// 2. Tab from Before into WebView -> first button inside the page.
	onMain(t, hwnd, func(w *window) {
		if !w.tab(false) {
			t.Fatal("Tab from Before returned false")
		}
	})
	waitWebFocused(t, hwnd, true)
	waitMessage("focus:first")

	// Simulate clicking inside the page (pointer modality) before Tabbing out:
	// leaving the page via Tab must switch back to keyboard modality so After
	// receives focus-visible styling.
	onMain(t, hwnd, func(w *window) {
		w.engine.InputModality(driver.ModalityPointer)
	})

	// 3. Tab inside the page -> second button.
	sendWebTab(t, hwnd, false)
	waitMessage("focus:second")

	// 4. Tab out of the page -> After (with focus-visible).
	sendWebTab(t, hwnd, false)
	waitWebFocused(t, hwnd, false)
	waitFocused("after")
	onMain(t, hwnd, func(w *window) {
		v := w.focusedView()
		if v == nil || v.viewProps().TestID != "after" {
			t.Fatalf("focusedView = %v, want after", v)
		}
		if v.viewStyle().Background != driver.RGB(0x123456) {
			t.Errorf("After did not receive focus-visible style after Tab out of WebView: bg=%#x", v.viewStyle().Background)
		}
	})

	// 5. Shift+Tab from After into WebView -> last button inside the page.
	onMain(t, hwnd, func(w *window) {
		if !w.tab(true) {
			t.Fatal("Shift+Tab from After returned false")
		}
	})
	waitWebFocused(t, hwnd, true)
	waitMessage("focus:second")

	// 6. Shift+Tab inside the page -> first button.
	sendWebTab(t, hwnd, true)
	waitMessage("focus:first")

	// 7. Shift+Tab out of the page -> Before.
	sendWebTab(t, hwnd, true)
	waitWebFocused(t, hwnd, false)
	waitFocused("before")
}

func TestWebView2TabFocusEmptyPage(t *testing.T) {
	if !inWebHistoryProcess(t) {
		return
	}
	t.Setenv("WEBVIEW2_USER_DATA_FOLDER", webView2TestProfile(t))
	loaded := make(chan error, 1)
	const title = "NSGo web tab empty"
	hwnd := startApp(t, title, func(cx *core.Scope) core.Node {
		focused := core.NewSignal(cx, "none")
		cx.Effect(func() { cx.SetTitle(title + "|" + focused.Get()) })
		btnStyle := core.Style{Width: core.Pt(120), Height: core.Pt(32)}
		return core.VStack(core.Style{Width: core.Pct(100), Height: core.Pct(100), Padding: core.All(16), Gap: 8},
			core.View{
				TestID:  "before",
				Style:   btnStyle,
				OnPress: func(core.PressEvent) {},
				OnFocus: func() { focused.Set("before") },
			},
			core.WebView{
				TestID:  "empty",
				Source:  core.WebHTML(`<!doctype html><h1>Heading</h1><p>No focusable elements</p>`, ""),
				Style:   core.Style{Width: core.Pct(100), Height: core.Pt(120)},
				OnLoad:  func(core.WebNavigation) { loaded <- nil },
				OnError: func(err error) { loaded <- err },
			},
			core.View{
				TestID:  "after",
				Style:   btnStyle,
				OnPress: func(core.PressEvent) {},
				OnFocus: func() { focused.Set("after") },
			},
		)
	}, 420, 320)

	select {
	case err := <-loaded:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(30 * time.Second):
		t.Fatal("web view did not load")
	}

	onMain(t, hwnd, func(w *window) { w.tab(false) })
	waitForTitle(t, hwnd, title+"|before", 10*time.Second)

	onMain(t, hwnd, func(w *window) { w.tab(false) })
	waitWebFocused(t, hwnd, true)
	sendWebTab(t, hwnd, false)
	waitWebFocused(t, hwnd, false)
	waitForTitle(t, hwnd, title+"|after", 10*time.Second)

	onMain(t, hwnd, func(w *window) { w.tab(true) })
	waitWebFocused(t, hwnd, true)
	sendWebTab(t, hwnd, true)
	waitWebFocused(t, hwnd, false)
	waitForTitle(t, hwnd, title+"|before", 10*time.Second)
}

func TestWebView2TabFocusScopeAndWrap(t *testing.T) {
	if !inWebHistoryProcess(t) {
		return
	}
	t.Setenv("WEBVIEW2_USER_DATA_FOLDER", webView2TestProfile(t))
	loaded := make(chan error, 1)
	messages := make(chan string, 16)
	const title = "NSGo web tab scope"
	hwnd := startApp(t, title, func(cx *core.Scope) core.Node {
		focused := core.NewSignal(cx, "none")
		cx.Effect(func() { cx.SetTitle(title + "|" + focused.Get()) })
		btnStyle := core.Style{Width: core.Pt(120), Height: core.Pt(32)}
		return core.VStack(core.Style{Width: core.Pct(100), Height: core.Pct(100), Padding: core.All(16), Gap: 8},
			core.View{
				TestID:  "outside",
				Style:   btnStyle,
				OnPress: func(core.PressEvent) {},
				OnFocus: func() { focused.Set("outside") },
			},
			core.View{
				TestID:     "scope",
				FocusScope: true,
				Style:      core.Style{Width: core.Pct(100), Height: core.Pt(200)},
				Children: []core.Node{
					core.WebView{
						TestID:    "page",
						Source:    core.WebHTML(webTabFocusPage, ""),
						Style:     core.Style{Width: core.Pct(100), Height: core.Pt(140)},
						OnLoad:    func(core.WebNavigation) { loaded <- nil },
						OnError:   func(err error) { loaded <- err },
						OnMessage: func(s string) { messages <- s },
					},
				},
			},
		)
	}, 420, 320)

	select {
	case err := <-loaded:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(30 * time.Second):
		t.Fatal("web view did not load")
	}

	waitMessage := func(want string) {
		t.Helper()
		select {
		case got := <-messages:
			if got != want {
				t.Fatalf("page message = %q, want %q", got, want)
			}
		case <-time.After(5 * time.Second):
			t.Fatalf("timed out waiting for page message %q", want)
		}
	}

	// Tab to outside, then into WebView inside scope.
	onMain(t, hwnd, func(w *window) { w.tab(false) })
	waitForTitle(t, hwnd, title+"|outside", 10*time.Second)

	onMain(t, hwnd, func(w *window) { w.tab(false) })
	waitWebFocused(t, hwnd, true)
	waitMessage("focus:first")

	// Tab to second, then Tab again: because WebView is the ONLY stop inside FocusScope,
	// it must wrap back to first inside the WebView instead of escaping to outside!
	sendWebTab(t, hwnd, false)
	waitMessage("focus:second")
	sendWebTab(t, hwnd, false)
	waitMessage("focus:first")
	waitWebFocused(t, hwnd, true)

	// Shift+Tab wraps back to second without escaping to outside.
	sendWebTab(t, hwnd, true)
	waitMessage("focus:second")
	waitWebFocused(t, hwnd, true)
	onMain(t, hwnd, func(w *window) {
		if w.focusedView() != nil {
			t.Fatalf("focus escaped FocusScope to %v", w.focusedView())
		}
	})
}
