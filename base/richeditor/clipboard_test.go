package richeditor

import (
	"reflect"
	"strings"
	"testing"

	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/nsgotest"
)

// plainHTML is the clipboard's html without the slice it holds.
func plainHTML(t *testing.T, html string) string {
	t.Helper()
	before, rest, ok := strings.Cut(html, " "+sliceAttr+"='")
	if !ok {
		t.Fatalf("no slice in %q", html)
	}
	_, after, _ := strings.Cut(rest, "'")
	return before + after
}

// richDocs are documents whose nodes, marks and attributes HTML of other
// apps' names alone would lose.
func richDocs(t *testing.T) map[string]*Session {
	t.Helper()
	out := map[string]*Session{}
	for name, md := range map[string]string{
		"marks":        "a **bold *both*** `code` ~~gone~~ [link](https://x.dev/?a=1&b='2')\n",
		"spaces":       "two  spaces\n",
		"lists":        "- one\n- two\n  - deep **b**\n\n1. first\n",
		"tasks":        "- [x] done\n- [ ] open\n",
		"table":        "| a | b |\n| --- | --- |\n| c | **d** |\n",
		"code":         "```go\nfunc main() {}\n```\n",
		"quote <&'\">": "> it's <b> & \"q\"\n",
	} {
		out[name] = kitSession(t, SessionConfig{Markdown: md})
	}
	s := kitSession(t, SessionConfig{Markdown: "hi  there\n"})
	s.Dispatch(s.State().Tr().SetSelection(TextSelectionAt(s.State().Doc, 4, 4)))
	s.RunNamed("insertMention", Attrs{"id": "u'1", "label": "Alice & Bob"})
	out["mention"] = s
	return out
}

func TestClipboardKeepsMarksAndMentions(t *testing.T) {
	for name, s := range richDocs(t) {
		t.Run(name, func(t *testing.T) {
			s.Dispatch(s.State().Tr().SetSelection(NewAllSelection(s.State().Doc)))
			text, html := s.Copy()
			for _, wrapped := range []string{html, "<meta charset='utf-8'><html><body><!--StartFragment-->" + html + "<!--EndFragment--></body></html>"} {
				to := kitSession(t, SessionConfig{})
				to.Paste(text, wrapped)
				got, want := NodeJSON(to.State().Doc), NodeJSON(s.State().Doc)
				if !reflect.DeepEqual(got, want) {
					t.Fatalf("pasted %v, want %v", got, want)
				}
			}
			if other := plainHTML(t, html); other != s.HTML() {
				t.Fatalf("the HTML other apps read is %q, want %q", other, s.HTML())
			}
		})
	}
}

// TestClipboardPastesAPartInline copies from the middle of one block into
// the middle of another.
func TestClipboardPastesAPartInline(t *testing.T) {
	s := kitSession(t, SessionConfig{Markdown: "one **two** three\n"})
	s.Dispatch(s.State().Tr().SetSelection(TextSelectionAt(s.State().Doc, 3, 10)))
	text, html := s.Copy()
	to := kitSession(t, SessionConfig{Markdown: "[]\n"})
	to.Dispatch(to.State().Tr().SetSelection(TextSelectionAt(to.State().Doc, 2, 2)))
	to.Paste(text, html)
	if got := to.HTML(); got != "<p>[e <strong>two</strong> t]</p>" {
		t.Fatalf("pasted %q from %q", got, html)
	}
}

// TestClipboardRefusesSlicesThatDoNotFit pastes HTML whose slice another
// editor wrote, or a page made up: the HTML itself is read.
func TestClipboardRefusesSlicesThatDoNotFit(t *testing.T) {
	for name, held := range map[string]string{
		"not JSON":       `{`,
		"empty":          `{"content":[]}`,
		"unknown node":   `{"content":[{"type":"kanban"}]}`,
		"too open":       `{"content":[{"type":"paragraph"}],"openStart":4,"openEnd":4}`,
		"negative":       `{"content":[{"type":"paragraph"}],"openStart":-1}`,
		"open text":      `{"content":[{"type":"text","text":"x"}],"openStart":1,"openEnd":1}`,
		"invalid nested": `{"content":[{"type":"bulletList","content":[{"type":"paragraph"}]}]}`,
	} {
		s := kitSession(t, SessionConfig{})
		s.Paste("plain", "<p "+sliceAttr+"='"+held+"'>from <b>HTML</b></p>")
		if got := s.Markdown(); got != "from **HTML**\n" {
			t.Errorf("%s: pasted %q", name, got)
		}
	}
}

// TestHTMLKeepsMentions reads a mention as WriteHTML writes it, and as an
// editor of another schema pastes it.
func TestHTMLKeepsMentions(t *testing.T) {
	s := richDocs(t)["mention"]
	html := s.HTML()
	doc, err := ParseHTML(s.State().Schema, html)
	if err != nil {
		t.Fatal(err)
	}
	m := doc.Child(0).Child(1)
	if m.Type.Name != "mention" || m.AttrStr("id") != "u'1" || m.AttrStr("label") != "Alice & Bob" {
		t.Fatalf("read %s from %q", doc, html)
	}
}

// TestEveryCopyWritesHTMLBesideText copies by the keys, the edit menu and
// the right-click menu.
func TestEveryCopyWritesHTMLBesideText(t *testing.T) { writesHTMLBesideText(t, false) }

// TestEveryCutWritesHTMLBesideText cuts by them. A phone target shows one app a test, so it is one of its own.
func TestEveryCutWritesHTMLBesideText(t *testing.T) { writesHTMLBesideText(t, true) }

func writesHTMLBesideText(t *testing.T, cut bool) {
	mac := core.Environment{OS: core.OSMacOS, Idiom: core.IdiomDesktop}
	phone := core.Environment{OS: core.OSIOS, Idiom: core.IdiomPhone}
	for name, tc := range map[string]struct {
		env   core.Environment
		cut   bool
		press func(app *nsgotest.App, s *Session)
	}{
		"copy key": {mac, false, func(app *nsgotest.App, _ *Session) { app.Key("mod+c") }},
		"cut key":  {mac, true, func(app *nsgotest.App, _ *Session) { app.Key("mod+x") }},
		"right-click menu's copy": {mac, false, func(app *nsgotest.App, s *Session) {
			r, _ := CoordsIn(app, s, 4, 1)
			app.RightClickAt("id:rich-editor-content", core.Point{X: core.Points(r.X), Y: core.Points(r.Y + r.Height/2)})
			app.ChoosePopup("Copy")
		}},
		"right-click menu's cut": {mac, true, func(app *nsgotest.App, s *Session) {
			r, _ := CoordsIn(app, s, 4, 1)
			app.RightClickAt("id:rich-editor-content", core.Point{X: core.Points(r.X), Y: core.Points(r.Y + r.Height/2)})
			app.ChoosePopup("Cut")
		}},
		"edit menu's copy": {phone, false, func(app *nsgotest.App, _ *Session) {
			app.LongPress("id:rich-editor-content")
			app.ChooseEditAction(core.EditSelectAll)
			app.ChooseEditAction(core.EditCopy)
		}},
		"edit menu's cut": {phone, true, func(app *nsgotest.App, _ *Session) {
			app.LongPress("id:rich-editor-content")
			app.ChooseEditAction(core.EditSelectAll)
			app.ChooseEditAction(core.EditCut)
		}},
	} {
		if tc.cut != cut {
			continue
		}
		t.Run(name, func(t *testing.T) {
			if tc.env.Idiom == core.IdiomPhone {
				NeedsPhone(t)
			} else {
				NeedsDesktop(t)
			}
			s := testFullSession(t, "one **two**\n")
			app := nsgotest.Start(t, func(*core.Scope) core.Node {
				return View{Editor: s, AutoFocus: true, Style: core.Style{Width: core.Pt(400), Height: core.Pt(300)}}
			}, nsgotest.Environment(tc.env))
			app.Settle()
			app.Post(func() { s.Dispatch(s.State().Tr().SetSelection(TextSelectionAt(s.State().Doc, 1, 8))) })
			app.Settle()
			tc.press(app, s)
			app.Settle()
			if app.Clipboard != "one two" {
				t.Fatalf("text %q", app.Clipboard)
			}
			var html string
			for _, rep := range app.ClipboardItems[0].Representations {
				if rep.Type == "public.html" {
					html = string(rep.Data)
				}
			}
			if got := plainHTML(t, html); got != "<p>one <strong>two</strong></p>" {
				t.Fatalf("html %q", got)
			}
			if got := s.Text(); (got == "") != tc.cut {
				t.Fatalf("the document holds %q", got)
			}
		})
	}
}
