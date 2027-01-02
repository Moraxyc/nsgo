package websource_test

import (
	"errors"
	"testing"
	"time"

	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/nsgotest"
)

// TestFindInPage finds text in a page that runs no script of its own: forward, on past the last match to the first, backward, as the text grows, with its case and not at all, and reads after each step which match the page has selected.
func TestFindInPage(t *testing.T) {
	const words = "Invoice, inventory, invoice, INVOICE"
	app, page := startPage(t, core.WebHTML(`<!doctype html><meta http-equiv="Content-Security-Policy" content="script-src 'none'"><body>`+words+`</body>`, ""))
	page.loaded(t, app, `"`+words+`"`, false)
	type answer struct {
		found core.WebFindResult
		err   error
	}
	find := func(f core.WebFind) answer {
		t.Helper()
		answers := make(chan answer, 2)
		page.scope.Post(func() {
			page.ref.Find(f, func(found core.WebFindResult, err error) { answers <- answer{found, err} })
		})
		app.WaitUntil(10*time.Second, func() bool { return len(answers) > 0 })
		return <-answers
	}
	if nsgotest.Target() == "android" {
		if got := find(core.WebFind{Text: "in"}); core.ErrorCode(got.err) != core.CodeUnavailable {
			t.Errorf("Android answered %+v, want CodeUnavailable", got)
		}
		return
	}
	selected := func() string {
		t.Helper()
		type reply struct {
			json string
			err  error
		}
		replies := make(chan reply, 1)
		page.scope.Post(func() {
			page.ref.Evaluate(`(() => { const s = getSelection(); return s.rangeCount ? s.getRangeAt(0).startOffset + " " + s.toString() : "" })()`, func(json string, err error) { replies <- reply{json, err} })
		})
		app.WaitUntil(10*time.Second, func() bool { return len(replies) > 0 })
		got := <-replies
		if got.err != nil {
			t.Fatal(got.err)
		}
		return got.json
	}
	for _, step := range []struct {
		find     core.WebFind
		selected string
		matches  int
	}{
		{core.WebFind{Text: "in"}, `"0 In"`, 4},
		{core.WebFind{Text: "inv"}, `"0 Inv"`, 4},
		{core.WebFind{Text: "invoice"}, `"0 Invoice"`, 3},
		{core.WebFind{Text: "invoice"}, `"20 invoice"`, 3},
		{core.WebFind{Text: "invoice"}, `"29 INVOICE"`, 3},
		{core.WebFind{Text: "invoice"}, `"0 Invoice"`, 3},
		{core.WebFind{Text: "invoice", Backward: true}, `"29 INVOICE"`, 3},
		{core.WebFind{Text: "invoice", Backward: true}, `"20 invoice"`, 3},
		{core.WebFind{Text: "INVOICE", MatchCase: true}, `"29 INVOICE"`, 1},
	} {
		got := find(step.find)
		if got.err != nil || !got.found.Found {
			t.Fatalf("%+v answered %+v, want a match", step.find, got)
		}
		if s := selected(); s != step.selected {
			t.Errorf("%+v selected %s, want %s", step.find, s, step.selected)
		}
		// Windows and iOS do not count.
		want := core.WebFindResult{Found: true, Matches: step.matches}
		if target := nsgotest.Target(); target != "macos" && target != "linux" {
			want.Matches = 0
		}
		if got.found != want {
			t.Errorf("%+v answered %+v, want %+v", step.find, got.found, want)
		}
	}
	if got := find(core.WebFind{Text: "receipt"}); got.err != nil || got.found != (core.WebFindResult{}) {
		t.Errorf("a missing text answered %+v, want no match", got)
	}
	if got := find(core.WebFind{}); got.err != nil || got.found != (core.WebFindResult{}) {
		t.Errorf("the end of the search answered %+v", got)
	}
}

// TestFindShowsTheMatch finds texts outside the visible part of a page and of a box with a scroll bar of its own: each is in sight when the search answers, and a match that is in sight already moves nothing.
func TestFindShowsTheMatch(t *testing.T) {
	if nsgotest.Target() == "android" {
		t.Skip("Android's web views find no text")
	}
	const far = `<div style="height:4000px"></div>`
	app, page := startPage(t, core.WebHTML(`<!doctype html><meta name="viewport" content="width=device-width"><body><p>invoice</p><p>inventory</p>`+far+`<p>receipt</p>`+far+
		`<div id="box" style="height:80px;overflow:auto">`+far+`<p>voucher</p>`+far+`</div>`+far+`</body>`, ""))
	page.loaded(t, app, `"invoiceinventoryreceiptvoucher"`, false)
	evaluate := func(script string) string {
		t.Helper()
		type reply struct {
			json string
			err  error
		}
		replies := make(chan reply, 1)
		page.scope.Post(func() {
			page.ref.Evaluate(script, func(json string, err error) { replies <- reply{json, err} })
		})
		app.WaitUntil(10*time.Second, func() bool { return len(replies) > 0 })
		got := <-replies
		if got.err != nil {
			t.Fatal(got.err)
		}
		return got.json
	}
	for _, step := range []struct {
		text     string
		backward bool
		moves    bool
	}{{"receipt", false, true}, {"voucher", false, true}, {"receipt", true, true}, {"invoice", true, true}, {"inventory", false, false}} {
		before := evaluate(`scrollY`)
		answers := make(chan error, 1)
		page.scope.Post(func() {
			page.ref.Find(core.WebFind{Text: step.text, Backward: step.backward}, func(found core.WebFindResult, err error) {
				if err == nil && !found.Found {
					err = errors.New("no match")
				}
				answers <- err
			})
		})
		app.WaitUntil(10*time.Second, func() bool { return len(answers) > 0 })
		if err := <-answers; err != nil {
			t.Fatalf("%s: %v", step.text, err)
		}
		const inSight = `(() => {
	const r = getSelection().getRangeAt(0).getBoundingClientRect(), box = document.getElementById("box")
	const inside = (low, high) => r.height > 0 && r.top >= low - 1 && r.bottom <= high + 1
	const b = box.getBoundingClientRect()
	return getSelection() + " " + (inside(0, innerHeight) && (!box.contains(getSelection().anchorNode) || inside(b.top, b.bottom)))
})()`
		want := `"` + step.text + ` true"`
		app.WaitUntil(10*time.Second, func() bool { return evaluate(inSight) == want })
		if after := evaluate(`scrollY`); (after != before) != step.moves {
			t.Errorf("%s: the page went from %s to %s", step.text, before, after)
		}
	}
}
