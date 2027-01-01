package textview_test

import (
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/nsgo-dev/nsgo/base/textview"
	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/nsgotest"
)

// anchors are the headings as "level anchor".
func anchors(hs []textview.Heading) []string {
	var out []string
	for _, h := range hs {
		out = append(out, fmt.Sprint(h.Level, " ", h.Anchor))
	}
	return out
}

func TestHeadingsListAndReveal(t *testing.T) {
	long := strings.Repeat("A line of the section.\n\n", 40)
	var (
		source   *core.Signal[string]
		headings *textview.Headings
		shown    *core.Signal[bool]
		search   *textview.Search
	)
	app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
		source = core.NewSignal(cx, "# Guide\n\n[go](#%E4%BD%BF%E3%81%84%E6%96%B9)\n\n"+long+"## Set up\n\n"+long+"> ### Quoted\n\n"+long+"## 使い方\n\n"+long+
			"<details><summary>More</summary>\n\n## Hidden\n\n</details>")
		shown = core.NewSignal(cx, true)
		headings = textview.NewHeadings(cx)
		search = textview.NewSearch(cx)
		return core.Scroll{TestID: "scroll", Style: core.Style{Height: core.Pt(300)}, Children: []core.Node{
			core.Show{When: shown.Get, Then: func(cx *core.Scope) core.Node {
				return textview.TextView{MarkdownFunc: source.Get, Headings: headings, Search: search, OnLinkPress: func(e textview.LinkPressEvent) {
					headings.Ref(strings.TrimPrefix(e.URL, "#")).Reveal(core.RevealOptions{Vertical: core.ScrollAlignStart})
				}}
			}},
		}}
	}, nsgotest.Size(400, 300))
	list := func() (out []string) {
		app.Post(func() { out = anchors(headings.All()) })
		app.Settle()
		return out
	}
	want := []string{"1 guide", "2 set-up", "3 quoted", "2 使い方", "2 hidden"}
	if got := list(); !slices.Equal(got, want) {
		t.Fatalf("headings = %q, want %q", got, want)
	}
	// atTop reveals the heading with anchor by open and checks that its text is at the scroll view's top.
	atTop := func(text string, open func()) {
		t.Helper()
		open()
		app.Settle()
		if y := app.Find("text:"+text).WindowFrame().Origin.Y - app.Find("id:scroll").WindowFrame().Origin.Y; y < -1 || y > 1 {
			t.Errorf("%s is %v points below the top", text, y)
		}
	}
	reveal := func(anchor string) func() {
		return func() {
			app.Post(func() { headings.Ref(anchor).Reveal(core.RevealOptions{Vertical: core.ScrollAlignStart}) })
		}
	}
	atTop("Set up", reveal("set-up"))
	atTop("Quoted", reveal("quoted"))
	atTop("Guide", reveal("guide"))
	// The link writes the anchor percent-encoded.
	atTop("使い方", func() { app.Press("text:go") })
	app.Post(func() {
		if headings.Ref("hidden") != nil {
			t.Error("a heading in closed details has a view")
		}
		if headings.Ref("none") != nil {
			t.Error("an anchor of no heading has a view")
		}
		// What is written before a heading keeps its text mounted, which now shows another heading.
		source.Set("# Intro\n\n" + long + "## Set up\n\n" + long)
	})
	app.Settle()
	if got, want := list(), []string{"1 intro", "2 set-up"}; !slices.Equal(got, want) {
		t.Fatalf("headings after the change = %q, want %q", got, want)
	}
	app.Post(func() {
		if headings.Ref("guide") != nil || headings.Ref("quoted") != nil {
			t.Error("a heading that is gone still has a view")
		}
	})
	atTop("Set up", reveal("set-up"))
	atTop("Intro", reveal("intro"))
	app.Post(func() { shown.Set(false) })
	app.Settle()
	if got := list(); got != nil {
		t.Errorf("headings of a view that is gone = %q", got)
	}
}

// An outline lists headings whose blocks no scrolling has built yet, and Reveal reaches them.
func TestHeadingsRevealUnbuiltBlock(t *testing.T) {
	const gap = "A line of the section.\n\n"
	long := strings.Repeat(gap, 90)
	var headings *textview.Headings
	built := 0
	app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
		headings = textview.NewHeadings(cx)
		return core.Scroll{TestID: "scroll", Style: core.Style{Height: core.Pt(300)}, Children: []core.Node{
			textview.TextView{
				Headings: headings,
				Markdown: "# Guide\n\n" + long + "## Set up\n\n" + long + "> ### Quoted\n\n" + long + "## \u4f7f\u3044\u65b9\n\n" + long + "<details><summary>More</summary>\n\n## Hidden\n\n</details>",
			},
		}}
	}, nsgotest.Size(400, 300), nsgotest.ViewPacing())
	app.Settle()
	app.Post(func() {
		for _, h := range headings.All() {
			if headings.Ref(h.Anchor) != nil {
				built++
			}
		}
	})
	app.Settle()
	if built != 1 {
		t.Fatalf("%d headings are built before anything scrolls, want only the first", built)
	}
	reveal := func(anchor string) (found bool) {
		app.Post(func() { found = headings.Reveal(anchor, core.RevealOptions{Vertical: core.ScrollAlignStart}) })
		app.Settle()
		return found
	}
	for _, h := range []struct{ anchor, text string }{{"%E4%BD%BF%E3%81%84%E6%96%B9", "\u4f7f\u3044\u65b9"}, {"set-up", "Set up"}, {"quoted", "Quoted"}, {"guide", "Guide"}} {
		if !reveal(h.anchor) {
			t.Errorf("%s was not found", h.anchor)
		}
		if y := app.Find("text:"+h.text).WindowFrame().Origin.Y - app.Find("id:scroll").WindowFrame().Origin.Y; y < -1 || y > 1 {
			t.Errorf("%s is %v points below the top", h.text, y)
		}
	}
	if reveal("nowhere") {
		t.Error("an unknown anchor was found")
	}
	if !reveal("hidden") || app.Find("id:scroll").Offset.Y != 0 {
		t.Error("a heading in closed details scrolled the document")
	}
}
