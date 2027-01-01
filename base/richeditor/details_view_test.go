package richeditor_test

import (
	"fmt"
	"math"
	"strings"
	"testing"

	"github.com/nsgo-dev/nsgo/base/richeditor"
	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/nsgotest"
)

const foldMarker = "id:rich-editor-details-marker"

func foldHTML(open bool, summary, content string) string {
	tag := "<details>"
	if open {
		tag = "<details open>"
	}
	return tag + "<summary>" + summary + "</summary>" + content + "</details>"
}

func foldSessionOf(t *testing.T, html string) *richeditor.Session {
	t.Helper()
	s, err := richeditor.NewSession(richeditor.SessionConfig{HTML: html,
		Extensions: append(richeditor.StarterKit(richeditor.StarterOptions{NoTrailingNode: true}), richeditor.TableKit(richeditor.TableOptions{}),
			richeditor.Details(), richeditor.Search(richeditor.SearchOptions{}))})
	if err != nil {
		t.Fatal(err)
	}
	return s
}

func foldApp(t *testing.T, html string, more ...func(*richeditor.View)) (*richeditor.Session, *nsgotest.App) {
	t.Helper()
	s := foldSessionOf(t, html)
	app := nsgotest.Start(t, view(s, more...), desktop())
	app.Settle()
	return s, app
}

// posOf is where text starts in the document.
func posOf(t *testing.T, s *richeditor.Session, text string) int {
	t.Helper()
	at := -1
	s.State().Doc.Descendants(func(n *richeditor.Node, pos int, _ *richeditor.Node, _ int) bool {
		if i := strings.Index(n.Text, text); at < 0 && n.IsText() && i >= 0 {
			at = pos + i
		}
		return true
	})
	if at < 0 {
		t.Fatalf("no %q in %s", text, s.State().Doc)
	}
	return at
}

// pageFrame is where v is on the page.
func pageFrame(v *nsgotest.View) core.Bounds {
	return core.Bounds{Origin: pageOrigin(v), Size: v.Frame.Size}
}

func caretAt(app *nsgotest.App, s *richeditor.Session, anchor, head int) {
	app.Post(func() {
		s.Dispatch(s.State().Tr().SetSelection(richeditor.TextSelectionAt(s.State().Doc, anchor, head)))
	})
	app.Settle()
}

func wantHead(t *testing.T, s *richeditor.Session, want int, what string) {
	t.Helper()
	if got := s.State().Selection.Head(); got != want {
		t.Fatalf("%s: head %d, want %d", what, got, want)
	}
}

func TestDetailsViewFolds(t *testing.T) {
	s, app := foldApp(t, foldHTML(true, "first", "<p>shown</p>")+foldHTML(false, "second", "<p>kept</p>"))
	app.Find("text:shown")
	if app.Exists("text:kept") {
		t.Fatal("a closed fold shows its content")
	}
	doc, changes := s.State().Doc, 0
	stop := s.Subscribe(func(*richeditor.State, []*richeditor.Transaction) { changes++ })
	defer stop()
	app.Press(foldMarker + " >> nth=0")
	app.Press(foldMarker + " >> nth=1")
	app.Settle()
	if app.Exists("text:shown") || !app.Exists("text:kept") {
		t.Fatal("the markers did not toggle")
	}
	if s.State().Doc != doc || changes != 0 || richeditor.UndoDepth(s.State()) != 0 {
		t.Fatalf("folding is an edit: %d changes, depth %d", changes, richeditor.UndoDepth(s.State()))
	}
	app.Press(foldMarker + " >> nth=0")
	app.Find("text:shown")
	// An edit leaves the folds as they are.
	at := posOf(t, s, "kept")
	caretAt(app, s, at, at)
	app.Press(foldMarker + " >> nth=0")
	app.Post(func() { s.TypeText("x", nil) })
	app.Settle()
	if app.Exists("text:shown") || !app.Exists("text:xkept") {
		t.Fatal("typing changed the folds")
	}
}

func TestDetailsViewReadOnlyFolds(t *testing.T) {
	s, app := foldApp(t, foldHTML(true, "title", "<p>body</p>"))
	app.Post(func() { s.SetEditable(false) })
	app.Settle()
	app.Press(foldMarker)
	if app.Exists("text:body") {
		t.Fatal("a read-only editor does not fold")
	}
}

func TestDetailsViewNewContentStartsAnew(t *testing.T) {
	s, app := foldApp(t, foldHTML(true, "title", "<p>body</p>"))
	app.Press(foldMarker)
	doc, err := richeditor.ParseHTML(s.State().Schema, foldHTML(true, "title", "<p>other</p>"))
	if err != nil {
		t.Fatal(err)
	}
	app.Post(func() { s.SetContent(doc) })
	app.Settle()
	app.Find("text:other")
}

func TestDetailsViewCaretLeavesWhatCloses(t *testing.T) {
	s, app := foldApp(t, foldHTML(true, "out", foldHTML(true, "in", "<p>deep</p>")+"<p>rest</p>")+foldHTML(false, "next", "<p>hidden</p>"))
	at := posOf(t, s, "deep") + 2
	caretAt(app, s, at, at)
	app.Press(foldMarker + " >> nth=1")
	wantHead(t, s, posOf(t, s, "in")+2, "closing the inner fold")
	app.Press(foldMarker + " >> nth=1")
	caretAt(app, s, at, at)
	app.Press(foldMarker + " >> nth=0")
	wantHead(t, s, posOf(t, s, "out")+3, "closing the outer fold")
	if n := len(app.Query(foldMarker)); n != 2 {
		t.Fatalf("%d markers", n)
	}
	// The inner fold was open, and still is.
	app.Press(foldMarker + " >> nth=0")
	app.Find("text:deep")
	// A selection keeps the end that shows.
	caretAt(app, s, posOf(t, s, "out")+1, at)
	app.Press(foldMarker + " >> nth=0")
	if sel := s.State().Selection; sel.Anchor() != posOf(t, s, "out")+1 || sel.Head() != posOf(t, s, "out")+3 {
		t.Fatalf("selection %d-%d", sel.Anchor(), sel.Head())
	}
	// A caret elsewhere stays.
	app.Press(foldMarker + " >> nth=0")
	n := posOf(t, s, "next") + 1
	caretAt(app, s, n, n)
	app.Press(foldMarker + " >> nth=0")
	wantHead(t, s, n, "closing a fold without the caret")
	// The app's own selection goes to the summary too.
	h := posOf(t, s, "hidden") + 3
	caretAt(app, s, h, h)
	wantHead(t, s, posOf(t, s, "next")+4, "a selection set in a closed fold")
}

func TestDetailsViewMovesPastClosedFolds(t *testing.T) {
	s, app := foldApp(t, "<p>one</p>"+foldHTML(false, "title", "<p>hidden</p><p>more</p>")+"<p>two</p>")
	end, after := posOf(t, s, "title")+5, posOf(t, s, "two")
	app.Press("id:rich-editor-content")
	step := func(from int, key string, want int) {
		t.Helper()
		caretAt(app, s, from, from)
		app.Key(key)
		app.Settle()
		wantHead(t, s, want, key)
	}
	step(end, "right", after)
	step(after, "left", end)
	step(end, "alt+right", after)
	step(after, "alt+left", end)
	step(end, "down", after+3)
	caretAt(app, s, after+3, after+3)
	app.Key("up")
	app.Settle()
	if got := s.State().Selection.FromPos().Parent().TextContent(); got != "title" {
		t.Fatalf("up goes to %q", got)
	}
	step(posOf(t, s, "one")+3, "right", posOf(t, s, "title"))
	caretAt(app, s, end, end)
	app.Key("shift+right")
	if sel := s.State().Selection; sel.Anchor() != end || sel.Head() != after {
		t.Fatalf("shift+right selected %d-%d", sel.Anchor(), sel.Head())
	}
	app.Key("shift+left")
	wantHead(t, s, end, "shift+left")
	app.Key("mod+a")
	if text, _ := s.Copy(); !strings.Contains(text, "hidden") {
		t.Fatalf("Select All copies %q", text)
	}
	// Deleting a word does not reach into or over what is hidden.
	doc := s.State().Doc
	for _, c := range []struct {
		at  int
		key string
	}{{end, "alt+delete"}, {after, "alt+backspace"}} {
		caretAt(app, s, c.at, c.at)
		app.Key(c.key)
		app.Settle()
		if !s.State().Doc.Eq(doc) {
			t.Fatalf("%s left %s", c.key, s.State().Doc)
		}
		wantHead(t, s, c.at, c.key)
	}
	// After a last fold there is only the gap.
	s, app = foldApp(t, foldHTML(false, "title", "<p>hidden</p>"))
	app.Press("id:rich-editor-content")
	end = posOf(t, s, "title") + 5
	for _, key := range []string{"right", "down"} {
		step(end, key, s.State().Doc.Content.Size)
	}
	for _, key := range []string{"alt+right", "mod+down"} {
		step(end, key, end)
	}
}

func TestDetailsViewGapCursorSkipsHidden(t *testing.T) {
	s, app := foldApp(t, foldHTML(false, "title", "<hr><p>hidden</p>")+"<hr><p>two</p>")
	app.Press("id:rich-editor-content")
	end := posOf(t, s, "title") + 5
	caretAt(app, s, end, end)
	app.Key("right")
	app.Settle()
	if head := s.State().Selection.Head(); head < s.State().Doc.Child(0).NodeSize() {
		t.Fatalf("right went to %d (%T), inside the fold", head, s.State().Selection)
	}
}

func TestDetailsViewSearchOpensFolds(t *testing.T) {
	s, app := foldApp(t, "<p>x</p>"+foldHTML(false, "out", foldHTML(false, "in", "<p>needle</p>"))+foldHTML(false, "other", "<p>body</p>"))
	app.Post(func() {
		s.Dispatch(richeditor.SetSearchState(s.State().Tr(), richeditor.SearchQuery{Text: "needle"}, nil))
		s.Run(richeditor.FindNext)
	})
	app.Settle()
	app.Find("text:needle")
	if got := selected(s); got != "needle" {
		t.Fatalf("selected %q", got)
	}
	if app.Exists("text:body") {
		t.Fatal("a fold without the match opened")
	}
}

func TestDetailsViewRevealPositionOpensFolds(t *testing.T) {
	var ref richeditor.Ref
	s, app := foldApp(t, foldHTML(false, "out", foldHTML(false, "in", "<p>deep</p>")), func(v *richeditor.View) { v.Ref = &ref })
	app.Post(func() { ref.RevealPosition(posOf(t, s, "deep"), core.ScrollAlignNearest, false) })
	app.Settle()
	app.Find("text:deep")
	app.Press(foldMarker + " >> nth=0")
	// The summary line shows without opening the fold.
	app.Post(func() { ref.RevealPosition(posOf(t, s, "out"), core.ScrollAlignNearest, false) })
	app.Settle()
	if app.Exists("text:deep") {
		t.Fatal("revealing the summary opened the fold")
	}
}

func TestDetailsViewGeometryWithPadding(t *testing.T) {
	s, app := foldApp(t, "<p>one</p>"+foldHTML(true, "title", "<p>body text</p>"+foldHTML(true, "in", "<p>deep text</p>"))+"<p>two</p>", func(v *richeditor.View) {
		v.Styles.Nodes = map[string]core.Style{
			"details":        {Padding: core.All(11), BorderWidth: 3, Gap: 5},
			"detailsSummary": {Padding: core.All(7), BorderWidth: 2},
			"detailsContent": {Padding: core.All(13), BorderWidth: 1, Gap: 9},
		}
		v.Styles.DetailsMarker = core.Style{Width: core.Pt(31), Margin: core.All(4)}
	})
	for _, text := range []string{"title", "body text", "deep text", "two"} {
		pos, frame := posOf(t, s, text), pageFrame(app.Find("text:"+text))
		box, ok := richeditor.CoordsIn(app, s, pos, 1)
		if !ok {
			t.Fatalf("no box at %q", text)
		}
		page, _ := richeditor.PageCoordsIn(app, s, pos, 1)
		inset := 0.0
		if text == "title" {
			inset = 9 // Its own padding and border.
		}
		if math.Abs(page.X-inset-float64(frame.Origin.X)) > 1 || page.Y+page.Height/2 < float64(frame.Origin.Y) || page.Y+page.Height/2 > float64(frame.Origin.Y+frame.Size.Height) {
			t.Fatalf("%q is drawn at %+v, its caret at %+v", text, frame, page)
		}
		last, _ := richeditor.CoordsIn(app, s, pos+3, 1)
		if got, ok := richeditor.PosIn(app, s, last.X, box.Y+box.Height/2); !ok || got != pos+3 {
			t.Fatalf("a press in %q goes to %d, want %d", text, got, pos+3)
		}
		app.Post(func() {
			s.Dispatch(s.State().Tr().SetSelection(richeditor.TextSelectionAt(s.State().Doc, pos, pos+3)))
		})
		app.Settle()
		sel := pageFrame(app.Find("id:rich-editor-selection"))
		if math.Abs(float64(sel.Origin.X)-page.X) > 1 || math.Abs(float64(sel.Size.Width)-(last.X-box.X)) > 1 {
			t.Fatalf("%q is selected at %+v, its text at %+v", text, sel, page)
		}
	}
	// A press beside the content's text stays in it.
	body, _ := richeditor.CoordsIn(app, s, posOf(t, s, "body text"), 1)
	if got, _ := richeditor.PosIn(app, s, body.X-10, body.Y+2); got != posOf(t, s, "body text") {
		t.Fatalf("beside the text: %d", got)
	}
	// What follows a fold moves up when it closes, and its geometry with it.
	before, _ := richeditor.CoordsIn(app, s, posOf(t, s, "two"), 1)
	app.Press(foldMarker + " >> nth=0")
	app.Settle()
	now, _ := richeditor.CoordsIn(app, s, posOf(t, s, "two"), 1)
	if now.Y >= before.Y {
		t.Fatalf("two stays at %v", now.Y)
	}
	if got, _ := richeditor.PosIn(app, s, now.X, now.Y+2); got != posOf(t, s, "two") {
		t.Fatalf("a press on it goes to %d", got)
	}
	if _, ok := richeditor.CoordsIn(app, s, posOf(t, s, "body text"), 1); ok {
		t.Fatal("hidden text has a box")
	}
}

func TestDetailsViewMarkerForScreenReaders(t *testing.T) {
	const html = `<p>one</p><details open><summary>title</summary><p>body</p></details><details open><summary></summary><p>plain</p></details>`
	for _, documents := range []bool{true, false} {
		s, err := richeditor.NewSession(richeditor.SessionConfig{HTML: html, Extensions: append(richeditor.StarterKit(richeditor.StarterOptions{}), richeditor.Details())})
		if err != nil {
			t.Fatal(err)
		}
		app := nsgotest.Start(t, view(s), nsgotest.Environment(core.Environment{OS: core.OSMacOS, Idiom: core.IdiomDesktop, AccessibilityDocuments: documents}))
		app.Settle()
		id := foldMarker
		if documents {
			id = "id:rich-editor-details-button"
		}
		buttons := app.Query(id)
		if len(buttons) != 2 {
			t.Fatalf("documents %v: %d buttons", documents, len(buttons))
		}
		for i, label := range []string{"title", "Details"} {
			p := buttons[i].Props
			if p.Role != core.RoleButton || p.Label != label || !p.Expandable || !p.Expanded {
				t.Fatalf("documents %v: button %+v", documents, p)
			}
		}
		if marker, button := pageFrame(app.Query(foldMarker)[0]), pageFrame(buttons[0]); marker != button {
			t.Fatalf("the marker is at %+v, its button at %+v", marker, button)
		}
		app.AccessibilityAction(id+" >> nth=0", core.ActionActivate)
		app.Settle()
		if app.Exists("text:body") || app.Query(id)[0].Props.Expanded {
			t.Fatalf("documents %v: activating it did not close the fold", documents)
		}
	}
}

func TestDetailsViewScreenReadersSkipWhatIsHidden(t *testing.T) {
	s, app := foldApp(t, "<p>one</p>"+foldHTML(true, "title", "<p>body</p><hr>")+"<p>two</p>", func(v *richeditor.View) { v.AutoFocus = true })
	read := func() (*nsgotest.View, *nsgotest.AccessibilityDocument) {
		field := findView(app.Find("id:rich"), func(v *nsgotest.View) bool { return v.Props.Document != nil })
		return field, field.Props.Document
	}
	at := posOf(t, s, "title") + 5
	caretAt(app, s, at, at)
	field, doc := read()
	if !strings.Contains(doc.Text, "title\nbody") || field.Text != "one\u2029title\u2029body" {
		t.Fatalf("open: reads %q, the sink %q", doc.Text, field.Text)
	}
	app.Press(foldMarker)
	field, doc = read()
	if doc.Text != "one\ntitle\ntwo" {
		t.Fatalf("closed: reads %q", doc.Text)
	}
	if strings.Contains(field.Text, "body") || units(doc.Text, doc.Value.Start, doc.Value.End) != strings.ReplaceAll(field.Text, "\u2029", "\n") {
		t.Fatalf("closed: the sink is %q for %q of the document", field.Text, units(doc.Text, doc.Value.Start, doc.Value.End))
	}
	if got := units(doc.Text, 0, doc.Selection.Start); got != "one\ntitle" {
		t.Fatalf("the caret is after %q", got)
	}
	if two := strings.Index(doc.Text, "two"); len(doc.Pieces(core.TextRange{Start: two, End: two + 3})) != 1 {
		t.Fatal("the text after the fold has no piece")
	}
	// Typing after the fold still lands where the caret is.
	at = posOf(t, s, "two")
	caretAt(app, s, at, at)
	app.Type("role:textbox", "x")
	if got := s.State().Doc.LastChild().TextContent(); got != "xtwo" {
		t.Fatalf("typed %q", got)
	}
}

func TestDetailsViewClosingCommitsAComposition(t *testing.T) {
	s, app := foldApp(t, foldHTML(true, "title", "<p>ab</p>"))
	at := posOf(t, s, "ab") + 1
	app.Press("id:rich-editor-content")
	caretAt(app, s, at, at)
	app.Compose("role:textbox", "你")
	app.Press(foldMarker)
	app.Settle()
	if got := s.State().Doc.Child(0).Child(1).TextContent(); got != "a你b" {
		t.Fatalf("the content holds %q", got)
	}
	wantHead(t, s, posOf(t, s, "title")+5, "after closing")
	app.Type("role:textbox", "x")
	if got := s.State().Doc.Child(0).Child(0).TextContent(); got != "titlex" {
		t.Fatalf("typed after closing: %q", got)
	}
}

func TestDetailsViewUndoAcrossAFold(t *testing.T) {
	s, app := foldApp(t, "<p>one</p>"+foldHTML(true, "title", "<p>body</p>"))
	at := posOf(t, s, "body") + 4
	caretAt(app, s, at, at)
	app.Post(func() { s.TypeText("!", nil) })
	app.Settle()
	app.Press(foldMarker)
	app.Post(func() { s.Run(richeditor.Undo) })
	app.Settle()
	if app.Exists("text:body") || s.State().Doc.Child(1).Child(1).TextContent() != "body" {
		t.Fatalf("undo left %s", s.State().Doc)
	}
	wantHead(t, s, posOf(t, s, "title")+5, "undo in a closed fold")
	app.Post(func() { s.Run(richeditor.Redo) })
	app.Settle()
	if got := s.State().Doc.Child(1).Child(1).TextContent(); got != "body!" {
		t.Fatalf("redo left %q", got)
	}
	// Deleting the fold and undoing brings it back whole.
	doc := s.State().Doc
	app.Post(func() {
		s.Dispatch(s.State().Tr().Delete(doc.Child(0).NodeSize(), doc.Content.Size))
		s.Run(richeditor.Undo)
	})
	app.Settle()
	if !s.State().Doc.Eq(doc) || len(app.Query(foldMarker)) != 1 {
		t.Fatalf("undo left %s", s.State().Doc)
	}
}

func TestDetailsViewDragsFolds(t *testing.T) {
	s, app := foldApp(t, "<p>one</p>"+foldHTML(true, "title", "<p>body</p>")+"<blockquote><p>quote</p></blockquote>"+foldHTML(false, "shut", "<p>hidden</p>")+"<p>last</p>")
	app.Press(foldMarker + " >> nth=0")
	drag := func(from, to string, after bool) {
		t.Helper()
		app.Post(func() {
			start, _ := richeditor.PageCoordsIn(app, s, posOf(t, s, from), 1)
			if !s.DragBlock(posOf(t, s, from), start.X-10, start.Y+2) {
				t.Error("the drag did not start")
				return
			}
			end, _ := richeditor.PageCoordsIn(app, s, posOf(t, s, to), 1)
			y := end.Y + 1
			if after {
				y = end.Y + end.Height - 1
			}
			s.DragTo(end.X, y)
			if !s.EndDrag() {
				t.Error("not dropped")
			}
		})
		app.Settle()
		if err := s.State().Doc.Check(); err != nil {
			t.Fatal(err)
		}
	}
	// Into the quote, from its summary line: whole, and still closed.
	drag("title", "quote", false)
	if got := s.State().Doc.Child(1).TextContent(); got != "titlebodyquote" || app.Exists("text:body") {
		t.Fatalf("dropped as %s", s.State().Doc)
	}
	// Under a closed fold's line is after it, not into it.
	drag("one", "shut", true)
	if got := s.State().Doc.Child(2).TextContent(); got != "one" {
		t.Fatalf("dropped as %s", s.State().Doc)
	}
	// Into an open one.
	app.Press(foldMarker + " >> nth=1")
	drag("last", "hidden", true)
	if got := s.State().Doc.Child(1).Child(1).ChildCount(); got != 2 {
		t.Fatalf("dropped as %s", s.State().Doc)
	}
}

func TestDetailsViewFoldsInListsAndQuotes(t *testing.T) {
	s, app := foldApp(t, "<ul><li><p>item</p>"+foldHTML(false, "a", "<p>in list</p>")+"</li><li><p>next</p></li></ul><blockquote>"+foldHTML(false, "b", "<p>in quote</p>")+"</blockquote><p>end</p>")
	for _, c := range []struct{ line, next string }{{"a", "next"}, {"b", "end"}} {
		at := posOf(t, s, c.line) + 1
		app.Post(func() {
			s.Dispatch(s.State().Tr().SetSelection(richeditor.TextSelectionAt(s.State().Doc, at, at)))
			s.MoveChar(1, false)
		})
		app.Settle()
		wantHead(t, s, posOf(t, s, c.next), "right from "+c.line)
	}
	app.Press(foldMarker + " >> nth=0")
	app.Press(foldMarker + " >> nth=1")
	app.Find("text:in list")
	app.Find("text:in quote")
}

func TestDetailsViewDrawsTheAppsMarker(t *testing.T) {
	_, app := foldApp(t, foldHTML(true, "title", "<p>body</p>"), func(v *richeditor.View) {
		v.DetailsMarker = func(_ *core.Scope, open func() bool) core.Node {
			return core.Text{ContentFunc: func() string {
				if open() {
					return "minus"
				}
				return "plus"
			}}
		}
	})
	app.Find("text:minus")
	app.Press(foldMarker)
	app.Find("text:plus")
}

func TestDetailsViewBoundaryKeys(t *testing.T) {
	const before, after = "<p>one</p>", "<p>two</p>"
	closed, open := before+foldHTML(false, "title", "<p>body</p>")+after, before+foldHTML(true, "title", "<p>body</p>")+after
	for _, c := range []struct {
		name, html, text string
		offset           int
		keys             []string
	}{
		{"end of a closed summary", closed, "title", 5, []string{"delete", "alt+delete"}},
		{"end of an open summary", open, "title", 5, []string{"delete", "alt+delete"}},
		{"start of the body", open, "body", 0, []string{"backspace", "alt+backspace"}},
		{"start of an open summary", open, "title", 0, []string{"backspace"}},
		{"start of a closed summary", closed, "title", 0, []string{"backspace"}},
		// A heading, a list, a quote and a code block have no place in a line.
		{"a summary's block keys", open, "title", 2, []string{"mod+alt+1", "mod+alt+2", "mod+shift+7", "mod+shift+8", "mod+shift+9", "mod+shift+b", "mod+alt+c"}},
	} {
		for _, key := range c.keys {
			t.Run(c.name+" "+key, func(t *testing.T) {
				s, app := foldApp(t, c.html)
				app.Press("id:rich-editor-content")
				at := posOf(t, s, c.text) + c.offset
				caretAt(app, s, at, at)
				doc := s.State().Doc
				app.Key(key)
				app.Settle()
				if !s.State().Doc.Eq(doc) {
					t.Fatalf("left %s", s.State().Doc)
				}
				if c.offset != 2 {
					return
				}
				// The same key changes a paragraph.
				at = posOf(t, s, "two")
				caretAt(app, s, at, at)
				app.Key(key)
				app.Settle()
				if s.State().Doc.Eq(doc) {
					t.Fatalf("%s is bound to nothing", key)
				}
			})
		}
	}
	// macOS's own commands for the same.
	for _, c := range []struct {
		text, command string
		offset        int
	}{{"title", "deleteForward:", 5}, {"title", "deleteWordForward:", 5}, {"title", "deleteToEndOfParagraph:", 5}, {"body", "deleteBackward:", 0}, {"body", "deleteWordBackward:", 0}} {
		t.Run(c.command, func(t *testing.T) {
			s, app := foldApp(t, open)
			app.Press("id:rich-editor-content")
			at := posOf(t, s, c.text) + c.offset
			caretAt(app, s, at, at)
			doc := s.State().Doc
			app.TextCommand("role:textbox", c.command)
			if !s.State().Doc.Eq(doc) {
				t.Fatalf("left %s", s.State().Doc)
			}
		})
	}
	// Beside a closed fold the key selects it, and does not reach into it.
	for _, c := range []struct {
		key, text string
		offset    int
	}{{"backspace", "two", 0}, {"delete", "one", 3}} {
		t.Run(c.key+" beside a closed fold", func(t *testing.T) {
			s, app := foldApp(t, closed)
			app.Press("id:rich-editor-content")
			at := posOf(t, s, c.text) + c.offset
			caretAt(app, s, at, at)
			doc := s.State().Doc
			app.Key(c.key)
			app.Settle()
			sel, ok := s.State().Selection.(*richeditor.NodeSelection)
			if !s.State().Doc.Eq(doc) || !ok || sel.Node.Type.Name != "details" {
				t.Fatalf("selects %T in %s", s.State().Selection, s.State().Doc)
			}
		})
	}
}

// foldLines is a paragraph for each of n rows.
func foldLines(name string, n int) string {
	var b strings.Builder
	for i := range n {
		fmt.Fprintf(&b, "<p>%s%02d</p>", name, i)
	}
	return b.String()
}

func TestDetailsViewResizesAnEditorAsTallAsItsDocument(t *testing.T) {
	s := foldSessionOf(t, foldLines("above", 3)+foldHTML(true, "title", foldLines("in", 10))+foldLines("below", 3))
	page := new(core.Ref)
	var sizes []core.Size
	app := nsgotest.Start(t, func(*core.Scope) core.Node {
		return core.Scroll{Ref: page, TestID: "page", Style: core.Style{Height: core.Pt(200), Width: core.Pt(300)}, Children: []core.Node{
			column(300, 100),
			sized(s, "rich", core.Style{}, func(v *richeditor.View) {
				v.OnContentSizeChange = func(size core.Size) { sizes = append(sizes, size) }
			}),
			column(300, 600),
		}}
	}, desktop())
	app.Settle()
	app.Press("text:above00")
	open := pageBox(app, "id:rich").Size.Height
	for _, caret := range []string{"above00", "in05", "below02"} {
		at := posOf(t, s, caret)
		caretAt(app, s, at, at)
		app.Post(func() { page.ScrollTo(core.Point{Y: 90}, false) })
		app.Settle()
		for _, closes := range []bool{true, false} {
			before, marker := app.Find("id:page").Offset, app.Find(foldMarker).Bounds()
			seen := len(sizes)
			app.Press(foldMarker)
			app.Settle()
			height := pageBox(app, "id:rich").Size.Height
			if closes && !near(height, open-200) || !closes && !near(height, open) {
				t.Fatalf("caret in %s, closes %v: the editor is %v tall, open %v", caret, closes, height, open)
			}
			if len(sizes) == seen || !near(sizes[len(sizes)-1].Height, height) {
				t.Fatalf("caret in %s, closes %v: reported %v for %v", caret, closes, sizes[seen:], height)
			}
			if now := app.Find("id:page").Offset; now != before || app.Find(foldMarker).Bounds() != marker {
				t.Fatalf("caret in %s, closes %v: the page went from %v to %v", caret, closes, before, now)
			}
			if button := app.Find("id:rich-editor-details-button").Bounds(); button != app.Find(foldMarker).Bounds() {
				t.Fatalf("the readers' button is at %+v, the marker at %+v", button, app.Find(foldMarker).Bounds())
			}
		}
	}
}

func TestDetailsViewLinesUpWhenScrolled(t *testing.T) {
	s, app := foldApp(t, foldLines("above", 12)+foldHTML(true, "title", foldLines("in", 30))+"<p>last</p>", lineHeight, func(v *richeditor.View) {
		v.Style.Padding = core.All(17)
		v.Styles.Content = core.Style{Padding: core.All(9)}
	})
	caretTo(app, s, posOf(t, s, "in02"))
	offset := app.Find("id:rich-editor-scroll").Offset.Y
	if offset == 0 {
		t.Fatal("the editor did not scroll")
	}
	marker, button := app.Find(foldMarker).Bounds(), app.Find("id:rich-editor-details-button").Bounds()
	if marker != button {
		t.Fatalf("the readers' button is at %+v, the marker at %+v", button, marker)
	}
	at := posOf(t, s, "in01") + 2
	box, _ := richeditor.PageCoordsIn(app, s, at, 1)
	if text := app.Find("text:in01").Bounds(); box.Y < float64(text.Origin.Y) || box.Y+box.Height > float64(text.Origin.Y+text.Size.Height) {
		t.Fatalf("the text is at %+v, its caret at %+v", text, box)
	}
	if got, ok := richeditor.PagePosIn(app, s, box.X, box.Y+box.Height/2); !ok || got != at {
		t.Fatalf("a press goes to %d, want %d", got, at)
	}
	// Opening one leaves the document where it is scrolled.
	app.Press(foldMarker)
	app.Settle()
	before := app.Find(foldMarker).Bounds()
	app.Press(foldMarker)
	app.Settle()
	if now := app.Find(foldMarker).Bounds(); now != before {
		t.Fatalf("opening moved the marker from %+v to %+v", before, now)
	}
}

func TestDetailsViewRevealsOnceOpen(t *testing.T) {
	for _, page := range []bool{false, true} {
		for _, align := range []core.ScrollAlignment{core.ScrollAlignStart, core.ScrollAlignCenter, core.ScrollAlignEnd, core.ScrollAlignNearest} {
			s := foldSessionOf(t, foldLines("above", 3)+foldHTML(false, "out", foldLines("mid", 20)+foldHTML(false, "in", foldLines("deep", 30)))+foldLines("below", 40))
			var ref richeditor.Ref
			look := func(v *richeditor.View) { v.Ref = &ref }
			app := nsgotest.Start(t, func(*core.Scope) core.Node {
				if !page {
					return sized(s, "box", core.Style{Width: core.Pt(300), Height: core.Pt(200)}, look)
				}
				return core.Scroll{TestID: "box", Style: core.Style{Height: core.Pt(200), Width: core.Pt(300)}, Children: []core.Node{sized(s, "rich", core.Style{}, look)}}
			}, desktop())
			app.Settle()
			app.Post(func() { ref.RevealPosition(posOf(t, s, "deep10"), align, false) })
			app.Settle()
			box, line := app.Find("id:box").Bounds(), app.Find("text:deep10").Bounds()
			top := line.Origin.Y - box.Origin.Y
			want := map[core.ScrollAlignment]core.Points{core.ScrollAlignStart: 4, core.ScrollAlignCenter: 90, core.ScrollAlignEnd: 176, core.ScrollAlignNearest: 176}[align]
			if math.Abs(float64(top-want)) > 3 {
				t.Errorf("page %v, align %v: the line is at %v of the box, want %v", page, align, top, want)
			}
		}
	}
}

func TestDetailsViewSearchScrollsToWhatOpens(t *testing.T) {
	s, app := foldApp(t, foldLines("above", 5)+foldHTML(false, "title", foldLines("in", 30)+"<p>needle</p>")+foldLines("below", 30), lineHeight)
	app.Post(func() {
		s.Dispatch(richeditor.SetSearchState(s.State().Tr(), richeditor.SearchQuery{Text: "needle"}, nil))
		s.Run(richeditor.FindNext)
	})
	app.Settle()
	box, line := app.Find("id:rich").Bounds(), app.Find("text:needle").Bounds()
	if line.Origin.Y < box.Origin.Y || line.Origin.Y+line.Size.Height > box.Origin.Y+box.Size.Height {
		t.Fatalf("the match is at %+v, out of the editor at %+v", line, box)
	}
}

func TestDetailsViewSearchReplacesInFolds(t *testing.T) {
	src := foldHTML(false, "one", "<p>needle a</p>") + "<p>between</p>" + foldHTML(false, "two", foldHTML(false, "in", "<p>needle b</p>")) + foldHTML(false, "needle c", "<p>needle d</p>") + foldHTML(false, "other", "<p>body</p>")
	query := func(app *nsgotest.App, s *richeditor.Session, run string) {
		app.Post(func() {
			// Edits the search follows without reading the document again.
			s.Dispatch(richeditor.SetSearchState(s.State().Tr(), richeditor.SearchQuery{Text: "needle", Replace: "pin"}, nil))
			s.Dispatch(s.State().Tr().InsertText("needle ", posOf(t, s, "between"), posOf(t, s, "between")))
			s.Dispatch(s.State().Tr().SetSelection(richeditor.TextSelectionAt(s.State().Doc, 2, 2)))
			s.RunNamed(run, nil)
		})
		app.Settle()
	}
	s, app := foldApp(t, src)
	query(app, s, "findNext")
	for i, want := range []string{"a", "between", "b", "c", "d"} {
		line := "needle " + want
		if at := posOf(t, s, line); selected(s) != "needle" || s.State().Selection.From() != at || !app.Exists("text:"+line) {
			t.Fatalf("match %d: selected %d-%d %q, want %q at %d", i, s.State().Selection.From(), s.State().Selection.To(), selected(s), line, at)
		}
		app.Post(func() { s.RunNamed("replaceNext", nil) })
		app.Settle()
		if !app.Exists("text:pin " + want) {
			t.Fatalf("match %d: %s", i, s.State().Doc)
		}
	}
	if app.Exists("text:body") {
		t.Fatal("a fold without a match opened")
	}

	// Replacing them all selects none, so opens nothing.
	s, app = foldApp(t, src)
	query(app, s, "replaceAll")
	if got := s.State().Doc.TextContent(); strings.Contains(got, "needle") || strings.Count(got, "pin") != 5 || app.Exists("text:pin a") {
		t.Fatalf("replaced as %s", s.State().Doc)
	}
}

// TestDetailsViewKeepsAPressedNodeThroughAWobble presses nodes in and beside
// folds, and a marker, letting the pointer move a little.
func TestDetailsViewKeepsAPressedNodeThroughAWobble(t *testing.T) {
	for _, at := range []string{"title", "body", "above", "below"} {
		s := foldSessionOf(t, "<p>above</p>"+foldHTML(true, "title", "<p>body</p>")+foldHTML(false, "shut", "<p>hidden</p>")+"<p>below</p>")
		s2, err := richeditor.NewSession(richeditor.SessionConfig{JSON: s.JSON(),
			Extensions: append(richeditor.StarterKit(richeditor.StarterOptions{NoTrailingNode: true}), richeditor.Details(), richeditor.Mention(richeditor.MentionOptions{}))})
		if err != nil {
			t.Fatal(err)
		}
		pos := posOf(t, s2, at)
		s2.Dispatch(s2.State().Tr().SetSelection(richeditor.TextSelectionAt(s2.State().Doc, pos, pos)))
		s2.RunNamed("insertMention", richeditor.Attrs{"id": "1", "label": "Alice"})
		app := nsgotest.Start(t, view(s2, func(v *richeditor.View) {
			v.NodeViews = map[string]richeditor.NodeView{"mention": func(*core.Scope, richeditor.NodeProps) core.Node {
				return core.View{TestID: "node", Style: core.Style{Width: core.Pt(60), Height: core.Pt(16)}}
			}}
		}), desktop())
		app.Settle()
		for _, by := range []core.Point{{X: -2}, {Y: 2}, {X: 12}} {
			app.Drag("id:node", by)
			if sel, ok := s2.State().Selection.(*richeditor.NodeSelection); !ok || sel.Node.Type.Name != "mention" {
				t.Fatalf("in %s, by %v: %T %d-%d", at, by, s2.State().Selection, s2.State().Selection.From(), s2.State().Selection.To())
			}
		}
	}

	s, app := foldApp(t, "<p>above</p>"+foldHTML(true, "title", "<p>body</p>"))
	at := posOf(t, s, "above") + 2
	caretAt(app, s, at, at)
	app.Drag(foldMarker, core.Point{X: 2})
	wantHead(t, s, at, "a press of the marker")
	if app.Exists("text:body") {
		t.Fatal("a wobble kept the marker from closing the fold")
	}
}

// TestDetailsViewDragPastAClosedFold drags a selection over a closed fold: it
// ends outside it, whichever way it goes.
func TestDetailsViewDragPastAClosedFold(t *testing.T) {
	s, app := foldApp(t, "<p>above</p>"+foldHTML(false, "title", "<p>one</p><p>two</p>")+"<p>below</p>")
	from, to := posOf(t, s, "above")+2, posOf(t, s, "below")+2
	for _, back := range []bool{false, true} {
		a, b := from, to
		if back {
			a, b = to, from
		}
		start, _ := richeditor.CoordsIn(app, s, a, 1)
		end, _ := richeditor.CoordsIn(app, s, b, 1)
		app.DragAt("id:rich-editor-content", core.Point{X: core.Points(start.X), Y: core.Points(start.Y + start.Height/2)}, core.Point{X: core.Points(end.X - start.X), Y: core.Points(end.Y - start.Y)})
		app.Settle()
		if sel := s.State().Selection; sel.Anchor() != a || sel.Head() != b {
			t.Fatalf("back %v: selected %d-%d, want %d-%d", back, sel.Anchor(), sel.Head(), a, b)
		}
		if app.Exists("text:one") {
			t.Fatal("the drag opened the fold")
		}
	}
}

// TestDetailsViewCoordsSides asks for both sides of a soft line break in a
// scrolled editor's fold, and for what it hides once closed.
func TestDetailsViewCoordsSides(t *testing.T) {
	var ref richeditor.Ref
	s, app := foldApp(t, foldLines("above", 12)+foldHTML(true, "title", "<p>aaaaabbbbb</p><hr><hr>")+foldLines("below", 12), func(v *richeditor.View) {
		v.Ref = &ref
		v.Style = core.Style{Width: core.Pt(120), Height: core.Pt(120), Padding: core.All(9)}
		v.Styles.Nodes = map[string]core.Style{"paragraph": {Width: core.Pt(62), FontSize: 20}}
	})
	at := posOf(t, s, "aaaaabbbbb") + 5
	app.Press("id:rich-editor-content")
	caretTo(app, s, at-1)
	if app.Find("id:rich-editor-scroll").Offset.Y == 0 {
		t.Fatal("the editor did not scroll")
	}
	for _, key := range []string{"right", "end"} {
		if key == "end" {
			caretTo(app, s, at-1)
		}
		app.Key(key)
		app.Settle()
		wantHead(t, s, at, key)
		first, _ := richeditor.CoordsIn(app, s, at-1, 1)
		before, ok1 := richeditor.CoordsIn(app, s, at, -1)
		after, ok2 := richeditor.CoordsIn(app, s, at, 1)
		if !ok1 || !ok2 || before.Y != first.Y || before.X <= first.X || after.Y <= first.Y || after.X >= first.X {
			t.Fatalf("%s: before %+v, after %+v, inside the line %+v", key, before, after, first)
		}
		content := app.Find("id:rich-editor-content").Bounds().Origin
		for side, box := range map[int]richeditor.Rect2{-1: before, 1: after} {
			page, _ := richeditor.PageCoordsIn(app, s, at, side)
			if math.Abs(page.X-box.X-float64(content.X)) > 0.01 || math.Abs(page.Y-box.Y-float64(content.Y)) > 0.01 {
				t.Fatalf("%s: side %d is at %+v on the page, %+v in the content at %+v", key, side, page, box, content)
			}
		}
		// The caret, and what an app places by it, keeps the side it is on.
		want := after
		if key == "end" {
			want = before
		}
		if got := ref.PageBounds(at); math.Abs(float64(got.Origin.Y-content.Y)-want.Y) > 0.01 {
			t.Fatalf("%s: PageBounds is %+v, the caret %+v in the content at %+v", key, got, want, content)
		}
	}

	app.Press(foldMarker)
	app.Settle()
	fold := posOf(t, s, "title") - 2
	body := fold + 1 + s.State().Doc.NodeAt(fold).Child(0).NodeSize()
	for pos := body + 1; pos < fold+s.State().Doc.NodeAt(fold).NodeSize()-1; pos++ {
		for _, side := range []int{-1, 0, 1} {
			if box, ok := richeditor.CoordsIn(app, s, pos, side); ok {
				t.Errorf("hidden %d, side %d has the box %+v", pos, side, box)
			}
			if box, ok := richeditor.PageCoordsIn(app, s, pos, side); ok {
				t.Errorf("hidden %d, side %d has the page box %+v", pos, side, box)
			}
		}
		if box := ref.PageBounds(pos); box != (core.Bounds{}) {
			t.Errorf("hidden %d has the bounds %+v", pos, box)
		}
	}
}

// TestCoordsFollowTheCompositionsCaret asks for the position an input method
// composes at: its caret in the text, on either side, revealed as it goes.
func TestCoordsFollowTheCompositionsCaret(t *testing.T) {
	var ref richeditor.Ref
	s, app := foldApp(t, foldLines("above", 12)+"<p>ab</p>"+foldLines("below", 12), lineHeight, func(v *richeditor.View) { v.Ref = &ref })
	at := posOf(t, s, "ab") + 1
	app.Press("id:rich-editor-content")
	caretTo(app, s, at)
	plain, _ := richeditor.CoordsIn(app, s, at, 1)
	app.Compose("role:textbox", "nihao")
	app.Settle()
	for _, side := range []int{-1, 1} {
		box, ok := richeditor.CoordsIn(app, s, at, side)
		if !ok || box.X <= plain.X || box.Y != plain.Y {
			t.Fatalf("side %d: %+v while composing, %+v before", side, box, plain)
		}
		page, _ := richeditor.PageCoordsIn(app, s, at, side)
		if got := ref.PageBounds(at); math.Abs(float64(got.Origin.X)-page.X) > 0.01 || math.Abs(float64(got.Origin.Y)-page.Y) > 0.01 {
			t.Fatalf("side %d: %+v on the page, PageBounds %+v", side, page, got)
		}
	}
}
