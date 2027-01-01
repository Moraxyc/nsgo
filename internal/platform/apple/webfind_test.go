//go:build darwin && !ios

package apple

import (
	"strings"
	"testing"
	"time"

	"github.com/ebitengine/purego/objc"

	"github.com/nsgo-dev/nsgo/internal/driver"
)

// TestWebFindSelectsMatches searches a page in a window that never shows, through WebKit's private search and its public one, which must select the same matches: forward and past the last, backward, as the text grows, with its case and not at all. Neither may move the window's focus.
func TestWebFindSelectsMatches(t *testing.T) {
	if testing.Short() {
		t.Skip("opens a WebKit view")
	}
	t.Cleanup(holdMainLoop())
	var window, holder, field objc.ID
	var web *Web
	rec := newWebEventRecorder()
	t.Cleanup(func() {
		onMain(func() {
			web.Close()
			field.Send(sel("release"))
			holder.Send(sel("release"))
			window.Send(sel("close"))
			window.Send(sel("release"))
		})
	})
	onMain(func() {
		loadWebKit()
		objc.ID(Class("NSApplication")).Send(sel("sharedApplication"))
		frame := Rect(0, 0, 240, 140)
		window = objc.ID(Class("NSWindow")).Send(sel("alloc")).Send(sel("initWithContentRect:styleMask:backing:defer:"),
			frame, uint(1), uint(2), false)
		window.Send(sel("setReleasedWhenClosed:"), false)
		holder = objc.ID(Class("NSView")).Send(sel("alloc")).Send(sel("initWithFrame:"), frame)
		window.Send(sel("setContentView:"), holder)
		web = NewWeb(holder)
		web.Dispatch = rec.dispatch
		web.Configure(&driver.WebConfig{Source: driver.WebSource{HTML: `<!doctype html><body>Invoice, inventory, invoice, INVOICE</body>`}, Incognito: true})
		field = objc.ID(Class("NSTextView")).Send(sel("alloc")).Send(sel("initWithFrame:"), Rect(0, 0, 40, 20))
		holder.Send(sel("addSubview:"), field)
		window.Send(sel("makeFirstResponder:"), field)
	})
	rec.wait(t, 15*time.Second, "the page's load", hasLoad)

	type search func(driver.WebFind, func(driver.WebFindResult, error))
	for name, run := range map[string]search{"Find": web.Find, "findPublic": web.findPublic} {
		find := func(f driver.WebFind) driver.WebFindResult {
			t.Helper()
			type answer struct {
				found driver.WebFindResult
				err   error
			}
			answers := make(chan answer, 1)
			onMain(func() { run(f, func(found driver.WebFindResult, err error) { answers <- answer{found, err} }) })
			select {
			case got := <-answers:
				if got.err != nil {
					t.Fatalf("%s %+v: %v", name, f, got.err)
				}
				return got.found
			case <-time.After(10 * time.Second):
				t.Fatalf("%s %+v was never answered", name, f)
			}
			return driver.WebFindResult{}
		}
		selected := func() string {
			t.Helper()
			rec.take()
			onMain(func() {
				web.Command(driver.WebInjectJavaScript, `window.nsgo.postMessage("selected " + getSelection().getRangeAt(0).startOffset + " " + getSelection())`, nil)
			})
			var text string
			rec.wait(t, 10*time.Second, "the selection", func(events []driver.Event) bool {
				for _, ev := range events {
					if rest, ok := strings.CutPrefix(ev.Text, "selected "); ok && ev.Kind == driver.EventMessage {
						text = rest
						return true
					}
				}
				return false
			})
			return text
		}
		onMain(func() { web.evaluate("getSelection().collapse(document.body, 0)") })
		for _, step := range []struct {
			find     driver.WebFind
			selected string
			matches  int
		}{
			{driver.WebFind{Text: "in"}, "0 In", 4},
			{driver.WebFind{Text: "invoice"}, "0 Invoice", 3},
			{driver.WebFind{Text: "invoice"}, "20 invoice", 3},
			{driver.WebFind{Text: "invoice"}, "29 INVOICE", 3},
			{driver.WebFind{Text: "invoice"}, "0 Invoice", 3},
			{driver.WebFind{Text: "invoice", Backward: true}, "29 INVOICE", 3},
			{driver.WebFind{Text: "Invoice", MatchCase: true}, "0 Invoice", 1},
		} {
			want := driver.WebFindResult{Found: true}
			if name == "Find" {
				want.Matches = step.matches
			}
			if got := find(step.find); got != want {
				t.Errorf("%s %+v found %+v, want %+v", name, step.find, got, want)
			}
			if got := selected(); got != step.selected {
				t.Errorf("%s %+v selected %q, want %q", name, step.find, got, step.selected)
			}
		}
		if got := find(driver.WebFind{Text: "receipt"}); got != (driver.WebFindResult{}) {
			t.Errorf("%s found %+v of a text the page does not have", name, got)
		}
		onMain(func() {
			if first := window.Send(sel("firstResponder")); first != field {
				t.Errorf("%s moved the window's focus", name)
			}
		})
	}
	onMain(func() {
		web.Find(driver.WebFind{}, func(found driver.WebFindResult, err error) {
			if err != nil || found != (driver.WebFindResult{}) {
				t.Errorf("the end of the search answered %+v, %v", found, err)
			}
		})
	})
}
