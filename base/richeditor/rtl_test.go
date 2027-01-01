package richeditor

import (
	"testing"

	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/nsgotest"
)

func rtlDesktop() nsgotest.Option {
	return nsgotest.Environment(core.Environment{OS: core.OSMacOS, Idiom: core.IdiomDesktop, RTL: true})
}

func rtlPhone() nsgotest.Option {
	return nsgotest.Environment(core.Environment{OS: core.OSIOS, Idiom: core.IdiomPhone, RTL: true})
}

func rtlNear(a, b core.Points) bool {
	d := float64(a - b)
	return d > -0.5 && d < 0.5
}

// TestCaretRightToLeft is the reproduction from #5820.
func TestCaretRightToLeft(t *testing.T) {
	s, err := NewSession(SessionConfig{Extensions: StarterKit(StarterOptions{}), Markdown: "one\n"})
	if err != nil {
		t.Fatal(err)
	}
	app := nsgotest.Start(t, func(*core.Scope) core.Node {
		return View{Editor: s, AutoFocus: true, Style: core.Style{Width: core.Pt(500), Height: core.Pt(300)}}
	}, nsgotest.Size(800, 600), rtlDesktop())
	app.Settle()
	r, ok := CoordsIn(app, s, s.State().Selection.Head(), 1)
	caret := app.Find("id:rich-editor-caret").Frame
	if !ok || caret.Origin.X != core.Points(r.X) {
		t.Fatalf("CoordsAtPos says x = %v, the caret is drawn at %v", r.X, caret)
	}
}

func TestSelectionAndSinkRightToLeft(t *testing.T) {
	s := kitSession(t, SessionConfig{Markdown: "one two three\n"})
	var ref Ref
	app := nsgotest.Start(t, func(*core.Scope) core.Node {
		return View{Editor: s, Ref: &ref, Label: "Doc", AutoFocus: true, Style: core.Style{Width: core.Pt(500), Height: core.Pt(300)}}
	}, rtlDesktop())
	app.Settle()
	// The sink sits at the caret's start, not mirrored across the editor.
	caret, sink := app.Find("id:rich-editor-caret").Bounds(), func() core.Bounds {
		b, ok := ref.v.sinkRef.Bounds()
		if !ok {
			t.Fatal("no sink bounds")
		}
		return b
	}()
	if !rtlNear(core.Points(caret.Origin.X), core.Points(sink.Origin.X)) {
		t.Fatalf("caret at %v, sink at %v", caret.Origin, sink.Origin)
	}
	s.Dispatch(s.State().Tr().SetSelection(TextSelectionAt(s.State().Doc, 5, 8)))
	app.Settle()
	rects := ref.v.selectionRects()
	views := app.Query("id:rich-editor-selection")
	if len(views) == 0 || len(views) != len(rects) {
		t.Fatalf("%d selection views, want %d", len(views), len(rects))
	}
	for i, r := range rects {
		if f := views[i].Frame; !rtlNear(f.Origin.X, core.Points(r.X)) || !rtlNear(f.Origin.Y, core.Points(r.Y)) ||
			!rtlNear(f.Size.Width, core.Points(r.Width)) || !rtlNear(f.Size.Height, core.Points(r.Height)) {
			t.Fatalf("selection %d: rect %+v drawn at %+v", i, r, f)
		}
	}
}

func TestGapCursorRightToLeft(t *testing.T) {
	s := kitSession(t, SessionConfig{Markdown: "| a | b |\n| --- | --- |\n| c | d |\n"})
	var ref Ref
	app := nsgotest.Start(t, func(*core.Scope) core.Node {
		return View{Editor: s, Ref: &ref, AutoFocus: true, Style: core.Style{Width: core.Pt(500), Height: core.Pt(300)}}
	}, rtlDesktop())
	app.Settle()
	s.Dispatch(s.State().Tr().SetSelection(NewGapCursor(s.State().Doc.Resolve(0))))
	app.Settle()
	gap := app.Find("id:rich-editor-gap-cursor").Frame
	r, ok := ref.v.gapBox(0)
	if !ok || gap.Origin.X != core.Points(r.X) {
		t.Fatalf("gap box x = %v, the gap cursor is drawn at %v", r.X, gap)
	}
}

func TestDropCursorRightToLeft(t *testing.T) {
	s := kitSession(t, SessionConfig{Markdown: "one\n\ntwo\n\nthree\n"})
	var ref Ref
	app := nsgotest.Start(t, func(*core.Scope) core.Node {
		return View{Editor: s, Ref: &ref, Style: core.Style{Width: core.Pt(500), Height: core.Pt(300)}}
	}, rtlDesktop())
	app.Settle()
	start, ok := PageCoordsIn(app, s, 2, 1)
	if !ok {
		t.Fatal("no page coordinates")
	}
	app.Post(func() {
		if !s.DragBlock(2, start.X-20, start.Y) {
			t.Error("the drag did not start")
		}
		end := s.State().Doc.Content.Size - 1
		last, _ := PageCoordsIn(app, s, end, 1)
		s.DragTo(last.X-20, last.Y+last.Height-1)
	})
	app.Settle()
	line := ref.v.blockDrag.GetUntracked().drop.GetUntracked().line
	cursor := app.Find("id:rich-editor-drop-cursor").Frame
	if !rtlNear(cursor.Origin.X, core.Points(line.X)) || !rtlNear(cursor.Size.Width, core.Points(line.Width)) {
		t.Fatalf("drop line %+v, the drop cursor is drawn at %v", line, cursor)
	}
}

func TestSelectionHandlesRightToLeft(t *testing.T) {
	s := kitSession(t, SessionConfig{Markdown: "quick brown fox\n"})
	var ref Ref
	app := nsgotest.Start(t, func(*core.Scope) core.Node {
		return View{Editor: s, Ref: &ref, AutoFocus: true, Style: core.Style{Width: core.Pt(500), Height: core.Pt(300)}}
	}, rtlPhone())
	app.Settle()
	r, ok := PageCoordsIn(app, s, 9, 1)
	if !ok {
		t.Fatal("no page coordinates")
	}
	box, ok := ref.v.content.Bounds()
	if !ok {
		t.Fatal("no content bounds")
	}
	pt := core.Point{X: core.Points(r.X) - core.Points(box.Origin.X), Y: core.Points(r.Y+r.Height/2) - core.Points(box.Origin.Y)}
	app.PressAt("id:rich-editor-content", pt)
	app.PressAt("id:rich-editor-content", pt)
	sel := s.State().Selection
	if got := s.State().Doc.TextBetween(sel.From(), sel.To(), "\n", ""); got != "brown" {
		t.Fatalf("double tap selected %q, want brown", got)
	}
	for _, c := range []struct {
		id   string
		edge handleEdge
	}{
		{"rich-editor-selection-handle-start", edgeStart},
		{"rich-editor-selection-handle-end", edgeEnd},
	} {
		handled, ok := ref.v.handleAt(c.edge)
		if !ok {
			t.Fatalf("%s: no handle", c.id)
		}
		frame := app.Find("id:" + c.id).Frame
		if !rtlNear(frame.Origin.X, core.Points(handled.X)) || !rtlNear(frame.Origin.Y, core.Points(handled.Y)) ||
			!rtlNear(frame.Size.Width, core.Points(handled.Width)) || !rtlNear(frame.Size.Height, core.Points(handled.Height)) {
			t.Fatalf("%s: handle box %+v drawn at %+v", c.id, handled, frame)
		}
	}
}

func TestTableControlsRightToLeft(t *testing.T) {
	s := kitSession(t, SessionConfig{Markdown: "| a | b |\n| --- | --- |\n| c | d |\n"})
	var ref Ref
	app := nsgotest.Start(t, func(*core.Scope) core.Node {
		return View{Editor: s, Ref: &ref, Style: core.Style{Width: core.Pt(500), Height: core.Pt(300)}}
	}, rtlDesktop())
	app.Settle()
	if len(ref.v.tables) != 1 {
		t.Fatalf("%d tables", len(ref.v.tables))
	}
	g, ok := ref.v.geometryOf(ref.v.tables[0])
	if !ok {
		t.Fatal("no table geometry")
	}
	bands := app.Query("id:rich-editor-table-band")
	if len(bands) != len(g.cols)+len(g.rows) {
		t.Fatalf("%d bands, want %d", len(bands), len(g.cols)+len(g.rows))
	}
	for i := range g.cols {
		if f := bands[i].Frame; !rtlNear(f.Origin.X, core.Points(g.cols[i]-bandWidth/2)) || !rtlNear(f.Size.Width, core.Points(bandWidth)) {
			t.Fatalf("column %d band at %+v, want x %v", i, f, g.cols[i]-bandWidth/2)
		}
	}
	for i := range g.rows {
		if f := bands[len(g.cols)+i].Frame; !rtlNear(f.Origin.X, core.Points(g.box.X)) || !rtlNear(f.Size.Width, core.Points(g.box.Width)) {
			t.Fatalf("row %d band at %+v, want x %v", i, f, g.box.X)
		}
	}
	app.Post(func() {
		s.Dispatch(s.State().Tr().SetSelection(TextSelectionAt(s.State().Doc, 4, 4)))
	})
	app.Settle()
	g, ok = ref.v.geometryOf(ref.v.tables[0])
	if !ok {
		t.Fatal("no table geometry after selection")
	}
	grips := app.Query("id:rich-editor-table-grip")
	if len(grips) != len(g.cols)+len(g.rows) {
		t.Fatalf("%d grips, want %d", len(grips), len(g.cols)+len(g.rows))
	}
	for i := range g.cols {
		want := (g.colStart[i] + g.cols[i] - gripLength) / 2
		if f := grips[i].Frame; !rtlNear(f.Origin.X, core.Points(want)) || !rtlNear(f.Size.Width, core.Points(gripLength)) {
			t.Fatalf("column %d grip at %+v, want x %v", i, f, want)
		}
	}
	for i := range g.rows {
		if f := grips[len(g.cols)+i].Frame; !rtlNear(f.Origin.X, core.Points(g.box.X-gripBreadth/2)) || !rtlNear(f.Size.Width, core.Points(gripBreadth)) {
			t.Fatalf("row %d grip at %+v, want x %v", i, f, g.box.X-gripBreadth/2)
		}
	}
}

func TestPlaceholderRightToLeft(t *testing.T) {
	s := kitSession(t, SessionConfig{Markdown: ""})
	var ref Ref
	app := nsgotest.Start(t, func(*core.Scope) core.Node {
		return View{Editor: s, Ref: &ref, Placeholder: "Write…", Style: core.Style{Width: core.Pt(500), Height: core.Pt(300)}}
	}, rtlDesktop())
	app.Settle()
	if len(ref.v.textblocks) == 0 {
		t.Fatal("no textblock")
	}
	r, ok := ref.v.boxOf(ref.v.textblocks[0])
	if !ok {
		t.Fatal("no textblock box")
	}
	ph := app.Find("text:Write…").Frame
	if !rtlNear(ph.Origin.X, core.Points(r.X)) {
		t.Fatalf("placeholder at %v, textblock box starts at %v", ph.Origin.X, r.X)
	}
}

func TestDetailsButtonRightToLeft(t *testing.T) {
	s, err := NewSession(SessionConfig{HTML: "<details open><summary>title</summary><p>body</p></details>",
		Extensions: append(StarterKit(StarterOptions{NoTrailingNode: true}), TableKit(TableOptions{}), Details())})
	if err != nil {
		t.Fatal(err)
	}
	app := nsgotest.Start(t, func(*core.Scope) core.Node {
		return View{Editor: s, Style: core.Style{Width: core.Pt(500), Height: core.Pt(300)}}
	}, nsgotest.Environment(core.Environment{OS: core.OSMacOS, Idiom: core.IdiomDesktop, RTL: true, AccessibilityDocuments: true}))
	app.Settle()
	marker, button := app.Find("id:rich-editor-details-marker").Bounds(), app.Find("id:rich-editor-details-button").Bounds()
	if marker != button {
		t.Fatalf("the readers' button is at %+v, the marker at %+v", button, marker)
	}
}
