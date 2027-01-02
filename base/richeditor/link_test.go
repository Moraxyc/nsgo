package richeditor_test

import (
	"slices"
	"testing"
	"time"
	"unicode/utf16"
	"unicode/utf8"

	"github.com/nsgo-dev/nsgo/base/richeditor"
	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/nsgotest"
)

func linkSession(t *testing.T, markdown string, readOnly bool, opened *[]string) *richeditor.Session {
	t.Helper()
	exts := append(richeditor.StarterKit(richeditor.StarterOptions{
		Link: richeditor.LinkOptions{Open: func(href string) { *opened = append(*opened, href) }},
	}), richeditor.TableKit(richeditor.TableOptions{}), richeditor.Mention(richeditor.MentionOptions{}))
	s, err := richeditor.NewSession(richeditor.SessionConfig{Extensions: exts, Markdown: markdown, ReadOnly: readOnly})
	if err != nil {
		t.Fatal(err)
	}
	return s
}

func startLinkApp(t *testing.T, s *richeditor.Session, paragraph core.Style) *nsgotest.App {
	t.Helper()
	app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
		v := richeditor.View{
			Editor: s,
			Styles: richeditor.Styles{
				Content: core.Style{Padding: core.All(20)},
				Nodes:   map[string]core.Style{"paragraph": paragraph},
			},
			Style: core.Style{Width: core.Pt(500), Height: core.Pt(300)},
		}
		return v
	}, desktop())
	app.Settle()
	return app
}

func unitLen(s string) int {
	n := 0
	for _, r := range s {
		w := max(utf16.RuneLen(r), 1)
		n += w
	}
	return n
}

func firstRune(s string) string {
	_, size := utf8.DecodeRuneInString(s)
	return s[:size]
}

func lastRune(s string) string {
	_, size := utf8.DecodeLastRuneInString(s)
	return s[len(s)-size:]
}

func glyphPoint(t *testing.T, app *nsgotest.App, s *richeditor.Session, from, to int, fraction float64) core.Point {
	t.Helper()
	a, ok := richeditor.CoordsIn(app, s, from, 1)
	if !ok {
		t.Fatalf("no coords at %d", from)
	}
	z, ok := richeditor.CoordsIn(app, s, to, 1)
	if !ok {
		t.Fatalf("no coords at %d", to)
	}
	if a.Y != z.Y {
		t.Fatalf("positions %d and %d are on different lines: %+v and %+v", from, to, a, z)
	}
	return core.Point{X: core.Points(a.X + (z.X-a.X)*fraction), Y: core.Points(a.Y + a.Height/2)}
}

func pressLink(t *testing.T, app *nsgotest.App, pt core.Point, mods core.Modifiers) {
	t.Helper()
	app.Advance(time.Second)
	app.PressAtWith("id:rich-editor-content", pt, mods)
	app.Settle()
}

func expectOpened(t *testing.T, what string, opened []string, want ...string) {
	t.Helper()
	if !slices.Equal(opened, want) {
		t.Errorf("%s opened %v, want %v", what, opened, want)
	}
}

func TestLinkClicksIgnoreSpaceOutsideGlyphs(t *testing.T) {
	for _, tc := range []struct {
		name     string
		readOnly bool
		mods     core.Modifiers
	}{
		{"read-only", true, core.Modifiers{}},
		{"editable Mod-click", false, core.Modifiers{Platform: true}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var opened []string
			s := linkSession(t, "[lead](https://a.test) head\n\nbody [tail](https://b.test)\n", tc.readOnly, &opened)
			app := startLinkApp(t, s, core.Style{FontSize: 20})
			doc := s.State().Doc
			if doc.ChildCount() != 2 {
				t.Fatalf("doc has %d blocks, want 2: %s", doc.ChildCount(), doc)
			}
			p1Start := 1
			leadStart := p1Start
			p2Start := doc.Child(0).NodeSize() + 1
			tailStart := p2Start + unitLen("body ")
			tailEnd := tailStart + unitLen("tail")

			leadC, ok := richeditor.CoordsIn(app, s, leadStart, 1)
			if !ok {
				t.Fatal("no coords for the leading link")
			}
			tailEndC, ok := richeditor.CoordsIn(app, s, tailEnd, 1)
			if !ok {
				t.Fatal("no coords for the trailing link end")
			}

			opened = nil
			pressLink(t, app, core.Point{X: core.Points(leadC.X / 2), Y: core.Points(leadC.Y + leadC.Height/2)}, tc.mods)
			expectOpened(t, "left margin", opened)

			opened = nil
			pressLink(t, app, core.Point{X: core.Points(leadC.X + 2), Y: core.Points(leadC.Y / 2)}, tc.mods)
			expectOpened(t, "above paragraph", opened)

			opened = nil
			pressLink(t, app, core.Point{X: core.Points(tailEndC.X + 80), Y: core.Points(tailEndC.Y + tailEndC.Height/2)}, tc.mods)
			expectOpened(t, "right of trailing link", opened)
			if sel := s.State().Selection; !sel.Empty() || sel.Head() != tailEnd {
				t.Fatalf("right of trailing link selected %d..%d, want caret at %d", sel.From(), sel.To(), tailEnd)
			}

			opened = nil
			pressLink(t, app, core.Point{X: core.Points(tailEndC.X + 2), Y: core.Points(tailEndC.Y + tailEndC.Height + 80)}, tc.mods)
			expectOpened(t, "below paragraph", opened)
			if sel := s.State().Selection; !sel.Empty() || sel.Head() != tailEnd {
				t.Fatalf("below paragraph selected %d..%d, want caret at %d", sel.From(), sel.To(), tailEnd)
			}
		})
	}
}

func TestLinkClicksOnDrawnGlyphs(t *testing.T) {
	const markdown = "before [middle](https://middle.test) after\n\nonly [end](https://end.test)\n"
	for _, tc := range []struct {
		name     string
		readOnly bool
		mods     core.Modifiers
	}{
		{"read-only", true, core.Modifiers{}},
		{"editable Mod-click", false, core.Modifiers{Platform: true}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var opened []string
			s := linkSession(t, markdown, tc.readOnly, &opened)
			app := startLinkApp(t, s, core.Style{FontSize: 20})
			doc := s.State().Doc
			if doc.ChildCount() != 2 {
				t.Fatalf("doc has %d blocks, want 2: %s", doc.ChildCount(), doc)
			}
			midStart := 1 + unitLen("before ")
			midEnd := midStart + unitLen("middle")
			endStart := doc.Child(0).NodeSize() + 1 + unitLen("only ")
			endEnd := endStart + unitLen("end")

			for _, click := range []struct {
				name     string
				from, to int
				fraction float64
				want     string
			}{
				{"mid-paragraph first character", midStart, midStart + 1, 0.25, "https://middle.test"},
				{"mid-paragraph middle character", midStart + 2, midStart + 3, 0.5, "https://middle.test"},
				{"mid-paragraph last character trailing half", midEnd - 1, midEnd, 0.75, "https://middle.test"},
				{"end-of-paragraph first character", endStart, endStart + 1, 0.25, "https://end.test"},
				{"end-of-paragraph middle character", endStart + 1, endStart + 2, 0.5, "https://end.test"},
				{"end-of-paragraph last character trailing half", endEnd - 1, endEnd, 0.75, "https://end.test"},
			} {
				opened = nil
				pressLink(t, app, glyphPoint(t, app, s, click.from, click.to, click.fraction), tc.mods)
				expectOpened(t, click.name, opened, click.want)
			}
		})
	}
}

func TestLinkClicksOnAdjacentLinks(t *testing.T) {
	for _, link := range []struct {
		name   string
		first  string
		second string
	}{
		{"words", "foo", "bar"},
		{"one character", "a", "b"},
		{"multi-byte", "你", "好"},
		{"emoji", "😀", "😃"},
	} {
		for _, mode := range []struct {
			name     string
			readOnly bool
			mods     core.Modifiers
		}{
			{"read-only", true, core.Modifiers{}},
			{"editable Mod-click", false, core.Modifiers{Platform: true}},
		} {
			t.Run(link.name+"/"+mode.name, func(t *testing.T) {
				var opened []string
				markdown := "[" + link.first + "](https://a.test)[" + link.second + "](https://b.test)\n"
				s := linkSession(t, markdown, mode.readOnly, &opened)
				app := startLinkApp(t, s, core.Style{FontSize: 20})
				firstEnd := 1 + unitLen(link.first)
				secondStart := firstEnd
				secondEnd := secondStart + unitLen(link.second)

				opened = nil
				firstLast := unitLen(lastRune(link.first))
				pressLink(t, app, glyphPoint(t, app, s, firstEnd-firstLast, firstEnd, 0.75), mode.mods)
				expectOpened(t, "trailing half of the first link", opened, "https://a.test")

				opened = nil
				secondFirst := unitLen(firstRune(link.second))
				pressLink(t, app, glyphPoint(t, app, s, secondStart, secondStart+secondFirst, 0.25), mode.mods)
				expectOpened(t, "leading half of the second link", opened, "https://b.test")

				opened = nil
				secondLast := unitLen(lastRune(link.second))
				pressLink(t, app, glyphPoint(t, app, s, secondEnd-secondLast, secondEnd, 0.75), mode.mods)
				expectOpened(t, "trailing half of the second link", opened, "https://b.test")
			})
		}
	}
}

func TestLinkClicksOnWrappedGlyphs(t *testing.T) {
	for _, tc := range []struct {
		name     string
		readOnly bool
		mods     core.Modifiers
	}{
		{"read-only", true, core.Modifiers{}},
		{"editable Mod-click", false, core.Modifiers{Platform: true}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var opened []string
			s := linkSession(t, "[one two](https://wrap.test)\n", tc.readOnly, &opened)
			app := startLinkApp(t, s, core.Style{FontSize: 20, Width: core.Pt(80)})

			line1, ok := richeditor.CoordsIn(app, s, 2, 1)
			if !ok {
				t.Fatal("no coords on line 1")
			}
			line2, ok := richeditor.CoordsIn(app, s, 6, 1)
			if !ok {
				t.Fatal("no coords on line 2")
			}
			if line1.Y >= line2.Y {
				t.Fatalf("link did not wrap: line 1 %+v, line 2 %+v", line1, line2)
			}

			opened = nil
			pressLink(t, app, glyphPoint(t, app, s, 1, 2, 0.5), tc.mods)
			expectOpened(t, "line 1 glyph", opened, "https://wrap.test")

			opened = nil
			pressLink(t, app, glyphPoint(t, app, s, 6, 7, 0.5), tc.mods)
			expectOpened(t, "line 2 glyph", opened, "https://wrap.test")

			opened = nil
			pressLink(t, app, glyphPoint(t, app, s, 7, 8, 0.75), tc.mods)
			expectOpened(t, "line 2 last character trailing half", opened, "https://wrap.test")

			line1End, ok := richeditor.CoordsIn(app, s, 4, 1)
			if !ok {
				t.Fatal("no coords at the end of line 1")
			}
			opened = nil
			pressLink(t, app, core.Point{X: core.Points(line1End.X + 80), Y: core.Points(line1End.Y + line1End.Height/2)}, tc.mods)
			expectOpened(t, "space right of line 1", opened)

			line2End, ok := richeditor.CoordsIn(app, s, 8, 1)
			if !ok {
				t.Fatal("no coords at the end of line 2")
			}
			opened = nil
			pressLink(t, app, core.Point{X: core.Points(line2End.X + 80), Y: core.Points(line2End.Y + line2End.Height/2)}, tc.mods)
			expectOpened(t, "space right of line 2", opened)

			opened = nil
			pressLink(t, app, core.Point{X: core.Points(line2.X + 4), Y: core.Points(line2End.Y + line2End.Height + 80)}, tc.mods)
			expectOpened(t, "space below line 2", opened)
		})
	}
}

func TestLinkClicksPreserveCaretAndWordSelection(t *testing.T) {
	var opened []string
	s := linkSession(t, "alpha\n", false, &opened)
	app := startLinkApp(t, s, core.Style{FontSize: 20})
	end := 1 + unitLen("alpha")
	endC, ok := richeditor.CoordsIn(app, s, end, 1)
	if !ok {
		t.Fatal("no coords at paragraph end")
	}
	pressLink(t, app, core.Point{X: core.Points(endC.X + 100), Y: core.Points(endC.Y + endC.Height/2)}, core.Modifiers{})
	if sel := s.State().Selection; !sel.Empty() || sel.Head() != end {
		t.Fatalf("blank space selected %d..%d, want caret at %d", sel.From(), sel.To(), end)
	}

	opened = nil
	s = linkSession(t, "[link words](https://a.test) tail\n", false, &opened)
	app = startLinkApp(t, s, core.Style{FontSize: 20})
	wordPoint := glyphPoint(t, app, s, 7, 8, 0.5)
	app.Advance(time.Second)
	app.PressAt("id:rich-editor-content", wordPoint)
	app.PressAt("id:rich-editor-content", wordPoint)
	app.Settle()
	if got := selected(s); got != "words" {
		t.Fatalf("double-click selected %q, want words", got)
	}
	expectOpened(t, "double-click in a link", opened)
}

func TestClickReportsCaretAndGlyphPositions(t *testing.T) {
	var recorded []richeditor.Click
	extensions := append(richeditor.StarterKit(richeditor.StarterOptions{
		Link: richeditor.LinkOptions{NoOpenOnClick: true},
	}), richeditor.Extension{
		Name: "click-recorder",
		Plugins: func(*richeditor.Schema) []*richeditor.Plugin {
			return []*richeditor.Plugin{{
				Key: "click-recorder",
				HandleClick: func(_ *richeditor.Session, c richeditor.Click) bool {
					recorded = append(recorded, c)
					return true
				},
			}}
		},
	})
	s, err := richeditor.NewSession(richeditor.SessionConfig{Extensions: extensions, Markdown: "[foo](https://a.test)[😀](https://b.test)\n"})
	if err != nil {
		t.Fatal(err)
	}
	app := startLinkApp(t, s, core.Style{FontSize: 20})
	first, ok := richeditor.CoordsIn(app, s, 1, 1)
	if !ok {
		t.Fatal("no coords at the start of the paragraph")
	}
	end, ok := richeditor.CoordsIn(app, s, 6, 1)
	if !ok {
		t.Fatal("no coords at the end of the paragraph")
	}

	for _, tc := range []struct {
		name string
		pt   core.Point
		want richeditor.Click
	}{
		{
			"left margin",
			core.Point{X: core.Points(first.X / 2), Y: core.Points(first.Y + first.Height/2)},
			richeditor.Click{Pos: 1, Over: -1, Clicks: 1, Mod: true},
		},
		{
			"trailing half of the first link",
			glyphPoint(t, app, s, 3, 4, 0.75),
			richeditor.Click{Pos: 4, Over: 3, Clicks: 1, Mod: true},
		},
		{
			"leading half of the emoji",
			glyphPoint(t, app, s, 4, 6, 0.25),
			richeditor.Click{Pos: 4, Over: 4, Clicks: 1, Mod: true},
		},
		{
			"trailing half of the emoji",
			glyphPoint(t, app, s, 4, 6, 0.75),
			richeditor.Click{Pos: 6, Over: 4, Clicks: 1, Mod: true},
		},
		{
			"right of the paragraph",
			core.Point{X: core.Points(end.X + 80), Y: core.Points(end.Y + end.Height/2)},
			richeditor.Click{Pos: 6, Over: -1, Clicks: 1, Mod: true},
		},
	} {
		recorded = nil
		app.Advance(time.Second)
		app.PressAtWith("id:rich-editor-content", tc.pt, core.Modifiers{Platform: true})
		app.Settle()
		if len(recorded) != 1 || recorded[0] != tc.want {
			t.Errorf("%s recorded %+v, want %+v", tc.name, recorded, tc.want)
		}
	}
}
