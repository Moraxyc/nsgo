package richeditor_test

import (
	"strings"
	"testing"
	"time"

	"github.com/nsgo-dev/nsgo/base/richeditor"
	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/nsgotest"
)

func TestAllSelectionCommands(t *testing.T) {
	start := func(t *testing.T, md string) (*nsgotest.App, *richeditor.Session) {
		t.Helper()
		s := session(t, md)
		app := nsgotest.Start(t, view(s, func(v *richeditor.View) {
			v.Label = "Editor"
			v.AutoFocus = true
		}), desktop())
		app.Settle()
		app.Key("meta+a")
		app.Settle()
		if _, ok := s.State().Selection.(*richeditor.AllSelection); !ok {
			t.Fatalf("meta+a produced %T, want *AllSelection", s.State().Selection)
		}
		return app, s
	}

	t.Run("paragraph and word navigation", func(t *testing.T) {
		for _, tc := range []struct {
			name       string
			run        func(*nsgotest.App)
			wantAnchor int
			wantHead   int
		}{
			{"Ctrl+A (moveToBeginningOfParagraph:)", func(a *nsgotest.App) { a.TextCommand("role:textbox", "moveToBeginningOfParagraph:") }, 1, 1},
			{"Ctrl+E (moveToEndOfParagraph:)", func(a *nsgotest.App) { a.TextCommand("role:textbox", "moveToEndOfParagraph:") }, 25, 25},
			{"Ctrl+Shift+A (moveToBeginningOfParagraphAndModifySelection:)", func(a *nsgotest.App) { a.TextCommand("role:textbox", "moveToBeginningOfParagraphAndModifySelection:") }, 1, 14},
			{"Ctrl+Shift+E (moveToEndOfParagraphAndModifySelection:)", func(a *nsgotest.App) { a.TextCommand("role:textbox", "moveToEndOfParagraphAndModifySelection:") }, 1, 25},
			{"Opt+Left (moveWordBackward:)", func(a *nsgotest.App) { a.TextCommand("role:textbox", "moveWordBackward:") }, 1, 1},
			{"Opt+Right (moveWordForward:)", func(a *nsgotest.App) { a.TextCommand("role:textbox", "moveWordForward:") }, 25, 25},
			{"Opt+Shift+Left (moveWordBackwardAndModifySelection:)", func(a *nsgotest.App) { a.TextCommand("role:textbox", "moveWordBackwardAndModifySelection:") }, 1, 21},
			{"Shift+Left (moveBackwardAndModifySelection:)", func(a *nsgotest.App) { a.Key("shift+left") }, 1, 24},
		} {
			t.Run(tc.name, func(t *testing.T) {
				app, s := start(t, "hello world\n\nsecond line\n")
				tc.run(app)
				app.Settle()
				sel, ok := s.State().Selection.(*richeditor.TextSelection)
				if !ok {
					t.Fatalf("got %T [%d..%d], want *TextSelection", s.State().Selection, s.State().Selection.From(), s.State().Selection.To())
				}
				if sel.Anchor() != tc.wantAnchor || sel.Head() != tc.wantHead {
					t.Fatalf("selection = [%d..%d], want [%d..%d]", sel.Anchor(), sel.Head(), tc.wantAnchor, tc.wantHead)
				}
			})
		}
	})

	t.Run("paragraph and line kills delete selection and support yank", func(t *testing.T) {
		for _, cmd := range []string{
			"deleteToEndOfParagraph:",
			"deleteToBeginningOfParagraph:",
			"deleteToEndOfLine:",
			"deleteToBeginningOfLine:",
		} {
			t.Run(cmd, func(t *testing.T) {
				app, s := start(t, "hello world\n\nsecond line\n")
				app.TextCommand("role:textbox", cmd)
				app.Settle()
				if got := s.Text(); got != "" {
					t.Fatalf("after %s text = %q, want empty", cmd, got)
				}
				sel, ok := s.State().Selection.(*richeditor.TextSelection)
				if !ok || !sel.Empty() || sel.Head() != 1 {
					t.Fatalf("after %s selection = %T [%d..%d], want collapsed *TextSelection [1..1]", cmd, s.State().Selection, s.State().Selection.From(), s.State().Selection.To())
				}
				app.TextCommand("role:textbox", "yank:")
				app.Settle()
				if got := s.Text(); got != "hello world\n\nsecond line" {
					t.Fatalf("after yank text = %q, want %q", got, "hello world\n\nsecond line")
				}
			})
		}
	})

	t.Run("Enter splits after deleting AllSelection in one undo step", func(t *testing.T) {
		app, s := start(t, "hello world\n\nsecond line\n")
		if !s.Can(richeditor.SplitBlock) {
			t.Fatal("Can(SplitBlock) = false under AllSelection, want true")
		}
		app.Key("enter")
		app.Settle()
		if _, stillAll := s.State().Selection.(*richeditor.AllSelection); stillAll {
			t.Fatal("Enter left AllSelection intact")
		}
		doc := s.State().Doc
		if doc.ChildCount() != 2 || doc.Child(0).TextContent() != "" || doc.Child(1).TextContent() != "" {
			t.Fatalf("Enter under AllSelection produced %s, want two empty paragraphs", doc)
		}
		if got := s.State().Selection.Head(); got != 3 {
			t.Fatalf("Enter head = %d, want 3 (second paragraph)", got)
		}
		var undone bool
		app.Post(func() { undone = s.Run(richeditor.Undo) })
		app.Settle()
		if !undone {
			t.Fatal("Undo failed")
		}
		if got := s.Text(); got != "hello world\n\nsecond line" {
			t.Fatalf("after Undo text = %q, want %q", got, "hello world\n\nsecond line")
		}
		if _, ok := s.State().Selection.(*richeditor.AllSelection); !ok {
			t.Fatalf("after Undo selection = %T, want *AllSelection", s.State().Selection)
		}
		// Commands still work after Undo restores AllSelection.
		app.TextCommand("role:textbox", "moveToEndOfParagraph:")
		app.Settle()
		if sel, ok := s.State().Selection.(*richeditor.TextSelection); !ok || sel.Head() != 25 {
			t.Fatalf("moveToEndOfParagraph after Undo = %T [%d..%d], want [25..25]", s.State().Selection, s.State().Selection.From(), s.State().Selection.To())
		}
	})

	t.Run("Shift+Enter inserts hard break after deleting AllSelection in one undo step", func(t *testing.T) {
		app, s := start(t, "hello world\n\nsecond line\n")
		hb := s.State().Schema.Nodes["hardBreak"]
		if !s.Can(richeditor.InsertHardBreak(hb)) {
			t.Fatal("Can(InsertHardBreak) = false under AllSelection, want true")
		}
		app.Key("shift+enter")
		app.Settle()
		if _, stillAll := s.State().Selection.(*richeditor.AllSelection); stillAll {
			t.Fatal("Shift+Enter left AllSelection intact")
		}
		doc := s.State().Doc
		if doc.ChildCount() != 1 || doc.Child(0).ChildCount() != 1 || doc.Child(0).Child(0).Type.Name != "hardBreak" {
			t.Fatalf("Shift+Enter under AllSelection produced %s, want single paragraph with hardBreak", doc)
		}
		if got := s.State().Selection.Head(); got != 2 {
			t.Fatalf("Shift+Enter head = %d, want 2 (after hardBreak)", got)
		}
		var undone bool
		app.Post(func() { undone = s.Run(richeditor.Undo) })
		app.Settle()
		if !undone || s.Text() != "hello world\n\nsecond line" {
			t.Fatalf("Undo after Shift+Enter left %q", s.Text())
		}
	})

	t.Run("non-text GapCursor and NodeSelection resolve MoveWord and moveParagraphEnd", func(t *testing.T) {
		s := session(t, "one two\n\n---\n\nthree four\n")
		app := nsgotest.Start(t, view(s, func(v *richeditor.View) {
			v.Label = "Editor"
			v.AutoFocus = true
		}), desktop())
		app.Settle()

		// Select the horizontal rule block (NodeSelection at pos 9).
		hrPos := s.State().Doc.Child(0).NodeSize()
		app.Post(func() {
			st := s.State()
			s.Dispatch(st.Tr().SetSelection(richeditor.NodeSelectionAt(st.Doc, hrPos)))
		})
		app.Settle()
		app.TextCommand("role:textbox", "moveWordForward:")
		app.Settle()
		if sel, ok := s.State().Selection.(*richeditor.TextSelection); !ok || sel.HeadPos().Parent().TextContent() != "three four" {
			t.Fatalf("moveWordForward from HR NodeSelection = %T head=%d (%q)", s.State().Selection, s.State().Selection.Head(), s.State().Selection.HeadPos().Parent().TextContent())
		}

		// GapCursor before horizontal rule: Ctrl+K must stay safe (no-op), Ctrl+A lands in previous paragraph.
		app.Post(func() {
			st := s.State()
			s.Dispatch(st.Tr().SetSelection(richeditor.NewGapCursor(st.Doc.Resolve(hrPos))))
		})
		app.Settle()
		beforeDoc := s.State().Doc
		app.TextCommand("role:textbox", "deleteToEndOfParagraph:")
		app.Settle()
		if !s.State().Doc.Eq(beforeDoc) {
			t.Fatalf("deleteToEndOfParagraph on GapCursor modified doc: %s", s.State().Doc)
		}
		app.TextCommand("role:textbox", "moveToBeginningOfParagraph:")
		app.Settle()
		if sel, ok := s.State().Selection.(*richeditor.TextSelection); !ok || sel.Head() != 1 {
			t.Fatalf("moveToBeginningOfParagraph from GapCursor = %T [%d..%d], want [1..1]", s.State().Selection, s.State().Selection.From(), s.State().Selection.To())
		}
	})
}

func TestIMECompositionOverSelections(t *testing.T) {
	start := func(t *testing.T, md string) (*nsgotest.App, *richeditor.Session, *richeditor.Ref) {
		t.Helper()
		s := session(t, md)
		var ref richeditor.Ref
		app := nsgotest.Start(t, view(s, func(v *richeditor.View) {
			v.Ref = &ref
			v.Label = "Editor"
			v.AutoFocus = true
		}), desktop())
		app.Settle()
		return app, s, &ref
	}

	t.Run("AllSelection compose, commit, and single undo", func(t *testing.T) {
		app, s, _ := start(t, "hello world\n\nsecond line\n")
		app.Key("meta+a")
		app.Settle()

		app.Compose("role:textbox", "fa")
		app.Settle()

		dump := app.Dump()
		if !strings.Contains(dump, "fa") {
			t.Fatalf("preedit missing from rendered view under AllSelection:\n%s", dump)
		}
		if strings.Contains(dump, "hello world") {
			t.Fatalf("original text still rendered alongside preedit under AllSelection:\n%s", dump)
		}
		if app.Exists("id:rich-editor-selection") {
			t.Fatal("selection highlight still visible during composition over AllSelection")
		}
		if !app.Exists("id:rich-editor-caret") {
			t.Fatal("caret hidden during composition over AllSelection")
		}
		sink := app.Find("role:textbox").Bounds()
		caret := app.Find("id:rich-editor-caret").Bounds()
		if sink.Size.Height <= 1 {
			t.Fatalf("sink collapsed to 1pt height under AllSelection: %+v", sink)
		}
		if sink.Origin.X < caret.Origin.X-2 || sink.Origin.X > caret.Origin.X+2 {
			t.Fatalf("sink X=%v not anchored at caret X=%v (sink=%+v caret=%+v)", sink.Origin.X, caret.Origin.X, sink, caret)
		}

		// Updating preedit must not double-delete or abort composition.
		app.Compose("role:textbox", "fa'song")
		app.Settle()
		if !strings.Contains(app.Dump(), "fa'song") {
			t.Fatalf("updated preedit missing:\n%s", app.Dump())
		}

		app.Commit("role:textbox", "发送")
		app.Settle()
		if got := s.Text(); got != "发送" {
			t.Fatalf("after commit text = %q, want %q", got, "发送")
		}
		if got := richeditor.UndoDepth(s.State()); got != 1 {
			t.Fatalf("UndoDepth = %d, want 1 (selection delete + commit must group)", got)
		}
		var undone bool
		app.Post(func() { undone = s.Run(richeditor.Undo) })
		app.Settle()
		if !undone {
			t.Fatal("Undo failed")
		}
		if got := s.Text(); got != "hello world\n\nsecond line" {
			t.Fatalf("after Undo text = %q, want %q", got, "hello world\n\nsecond line")
		}
		if _, ok := s.State().Selection.(*richeditor.AllSelection); !ok {
			t.Fatalf("after Undo selection = %T, want *AllSelection", s.State().Selection)
		}
	})

	t.Run("TextSelection compose, anchor near preedit, preserve marks, commit and undo", func(t *testing.T) {
		app, s, ref := start(t, "keep **hello world** tail\n")
		var fromX core.Points
		app.Post(func() {
			st := s.State()
			// Select "hello world" (positions 6..17).
			s.Dispatch(st.Tr().SetSelection(richeditor.TextSelectionAt(st.Doc, 6, 17)))
		})
		app.Settle()
		app.Post(func() { fromX = ref.PageBounds(s.State().Selection.From()).Origin.X })
		app.Settle()

		app.Compose("role:textbox", "nihao")
		app.Settle()

		dump := app.Dump()
		if !strings.Contains(dump, "nihao") {
			t.Fatalf("preedit missing from rendered view:\n%s", dump)
		}
		if strings.Contains(dump, "hello world") {
			t.Fatalf("selected text still visible alongside preedit:\n%s", dump)
		}
		if app.Exists("id:rich-editor-selection") {
			t.Fatal("selection highlight still visible during composition")
		}
		if !app.Exists("id:rich-editor-caret") {
			t.Fatal("caret hidden during composition over TextSelection")
		}
		sink := app.Find("role:textbox").Bounds()
		caret := app.Find("id:rich-editor-caret").Bounds()
		if sink.Origin.X > fromX+80 {
			t.Fatalf("sink anchored far from preedit: sink=%+v fromX=%v", sink, fromX)
		}
		if sink.Origin.X < caret.Origin.X-2 || sink.Origin.X > caret.Origin.X+2 {
			t.Fatalf("sink X=%v does not match caret X=%v", sink.Origin.X, caret.Origin.X)
		}

		app.Commit("role:textbox", "你好")
		app.Settle()
		if got := s.Markdown(); got != "keep **你好** tail\n" {
			t.Fatalf("after commit markdown = %q, want %q", got, "keep **你好** tail\n")
		}
		if got := richeditor.UndoDepth(s.State()); got != 1 {
			t.Fatalf("UndoDepth = %d, want 1", got)
		}
		var undone bool
		app.Post(func() { undone = s.Run(richeditor.Undo) })
		app.Settle()
		if !undone || s.Markdown() != "keep **hello world** tail\n" {
			t.Fatalf("after Undo markdown = %q", s.Markdown())
		}
	})

	t.Run("cancel composition over selection resyncs sink and keeps undo", func(t *testing.T) {
		app, s, _ := start(t, "hello world\n")
		app.Post(func() {
			st := s.State()
			s.Dispatch(st.Tr().SetSelection(richeditor.TextSelectionAt(st.Doc, 7, 12)))
		})
		app.Settle()

		app.Compose("role:textbox", "ni")
		app.Settle()
		app.Compose("role:textbox", "")
		app.Settle()

		if got := s.Text(); got != "hello " {
			t.Fatalf("after cancelled composition text = %q, want %q", got, "hello ")
		}
		// Sink must be re-synced to the remaining textblock after cancel.
		if got := app.Find("role:textbox").Text; got != "hello " {
			t.Fatalf("sink text after cancelled composition = %q, want %q", got, "hello ")
		}
		var undone bool
		app.Post(func() { undone = s.Run(richeditor.Undo) })
		app.Settle()
		if !undone || s.Text() != "hello world" {
			t.Fatalf("Undo after cancelled composition gave %q, want %q", s.Text(), "hello world")
		}
	})

	t.Run("NodeSelection and CellSelection compose cleanly", func(t *testing.T) {
		app, s, _ := start(t, "a\n\n---\n\nb\n")
		hrPos := s.State().Doc.Child(0).NodeSize()
		app.Post(func() {
			st := s.State()
			s.Dispatch(st.Tr().SetSelection(richeditor.NodeSelectionAt(st.Doc, hrPos)))
		})
		app.Settle()
		app.Compose("role:textbox", "ni")
		app.Settle()
		if !app.Exists("id:rich-editor-caret") {
			t.Fatal("caret hidden during composition over NodeSelection")
		}
		app.Commit("role:textbox", "你")
		app.Settle()
		if got := s.Text(); got != "a你\n\nb" {
			t.Fatalf("NodeSelection commit text = %q, want %q", got, "a你\n\nb")
		}
		if got := richeditor.UndoDepth(s.State()); got != 1 {
			t.Fatalf("NodeSelection UndoDepth = %d, want 1", got)
		}

		// CellSelection
		app2, s2, _ := start(t, "| a | b |\n| --- | --- |\n| c | d |\n")
		app2.Post(func() {
			st := s2.State()
			table := st.Doc.Child(0)
			m := richeditor.TableMapOf(table)
			cells := m.Cells()
			sel := richeditor.NewCellSelection(st.Doc.Resolve(1+cells[0].Pos), st.Doc.Resolve(1+cells[1].Pos))
			s2.Dispatch(st.Tr().SetSelection(sel))
		})
		app2.Settle()
		app2.Compose("role:textbox", "ni")
		app2.Settle()
		if !strings.Contains(app2.Dump(), "ni") || !app2.Exists("id:rich-editor-caret") {
			t.Fatalf("CellSelection preedit or caret missing:\n%s", app2.Dump())
		}
		app2.Commit("role:textbox", "你")
		app2.Settle()
		if !strings.Contains(s2.Text(), "你") || strings.Contains(s2.Text(), "a") || strings.Contains(s2.Text(), "b") {
			t.Fatalf("CellSelection commit text = %q", s2.Text())
		}
		if got := richeditor.UndoDepth(s2.State()); got != 1 {
			t.Fatalf("CellSelection UndoDepth = %d, want 1", got)
		}
	})

	t.Run("ReadOnly does not delete selection on compose", func(t *testing.T) {
		app, s, _ := start(t, "hello world\n")
		app.Key("meta+a")
		app.Settle()
		app.Post(func() { s.SetEditable(false) })
		app.Settle()
		app.Compose("role:textbox", "fa")
		app.Settle()
		if got := s.Text(); got != "hello world" {
			t.Fatalf("ReadOnly editor modified doc on compose: %q", got)
		}
	})
}

func TestHiddenSinkClipsOverflow(t *testing.T) {
	s := session(t, "qzxvbnm\n\nhello world\n")
	app := nsgotest.Start(t, view(s, func(v *richeditor.View) {
		v.Label = "Editor"
		v.AutoFocus = true
	}), desktop())
	app.Settle()

	sink := app.Find("role:textbox")
	if !sink.Input.HideCaret {
		t.Fatal("expected hidden sink HideCaret=true")
	}
	if !sink.Style.Clip {
		t.Fatal("expected hidden sink Style.Clip=true (Overflow: core.Hidden)")
	}
}

func TestIMECompositionOverTypedSelectionPreservesUndo(t *testing.T) {
	newEmpty := func(t *testing.T, delay time.Duration) *richeditor.Session {
		t.Helper()
		s, err := richeditor.NewSession(richeditor.SessionConfig{
			Extensions: richeditor.StarterKit(richeditor.StarterOptions{
				History: richeditor.HistoryOptions{NewGroupDelay: delay},
			}),
		})
		if err != nil {
			t.Fatal(err)
		}
		return s
	}
	undo := func(app *nsgotest.App, s *richeditor.Session) bool {
		var ok bool
		app.Post(func() { ok = s.Run(richeditor.Undo) })
		app.Settle()
		return ok
	}
	redo := func(app *nsgotest.App, s *richeditor.Session) bool {
		var ok bool
		app.Post(func() { ok = s.Run(richeditor.Redo) })
		app.Settle()
		return ok
	}
	selectAll := func(t *testing.T, app *nsgotest.App, s *richeditor.Session) {
		t.Helper()
		app.Key("meta+a")
		app.Settle()
		if _, ok := s.State().Selection.(*richeditor.AllSelection); !ok {
			t.Fatalf("meta+a produced %T, want *AllSelection", s.State().Selection)
		}
	}
	startRemountable := func(t *testing.T, delay time.Duration) (*nsgotest.App, *richeditor.Session, func()) {
		t.Helper()
		s := newEmpty(t, delay)
		var mounted *core.Signal[bool]
		app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
			mounted = core.NewSignal(cx, true)
			return core.Show{
				When: mounted.Get,
				Then: func(*core.Scope) core.Node {
					return richeditor.View{
						Editor:    s,
						Label:     "Editor",
						AutoFocus: true,
						Style:     core.Style{Width: core.Pt(500), Height: core.Pt(300)},
					}
				},
			}
		}, desktop())
		app.Settle()
		remount := func() {
			app.Post(func() { mounted.Set(false) })
			app.Settle()
			time.Sleep(delay + 25*time.Millisecond)
			app.Post(func() { mounted.Set(true) })
			app.Settle()
		}
		return app, s, remount
	}

	t.Run("typed AllSelection cancel restores draft on Undo", func(t *testing.T) {
		s := newEmpty(t, 0)
		app := nsgotest.Start(t, view(s, func(v *richeditor.View) {
			v.Label = "Editor"
			v.AutoFocus = true
		}), desktop())
		app.Settle()

		app.Type("role:textbox", "你好")
		app.Settle()
		selectAll(t, app, s)
		app.Compose("role:textbox", "ni")
		app.Settle()
		app.Compose("role:textbox", "")
		app.Settle()

		if got := s.Text(); got != "" {
			t.Fatalf("after cancel text = %q, want empty", got)
		}
		if got := richeditor.UndoDepth(s.State()); got != 2 {
			t.Fatalf("after cancel UndoDepth = %d, want 2 (type + selection delete)", got)
		}
		if !undo(app, s) || s.Text() != "你好" {
			t.Fatalf("after Undo text = %q (depth=%d), want %q", s.Text(), richeditor.UndoDepth(s.State()), "你好")
		}
		if _, ok := s.State().Selection.(*richeditor.AllSelection); !ok {
			t.Fatalf("after Undo selection = %T, want *AllSelection", s.State().Selection)
		}
		if !redo(app, s) || s.Text() != "" {
			t.Fatalf("after Redo text = %q, want empty", s.Text())
		}
		if !undo(app, s) || !undo(app, s) || s.Text() != "" || richeditor.UndoDepth(s.State()) != 0 {
			t.Fatalf("after two Undos text = %q depth=%d, want empty depth 0", s.Text(), richeditor.UndoDepth(s.State()))
		}
	})

	t.Run("typed AllSelection commit keeps single-step Undo to prior draft", func(t *testing.T) {
		s := newEmpty(t, 0)
		app := nsgotest.Start(t, view(s, func(v *richeditor.View) {
			v.Label = "Editor"
			v.AutoFocus = true
		}), desktop())
		app.Settle()

		app.Type("role:textbox", "你好")
		app.Settle()
		selectAll(t, app, s)
		app.Compose("role:textbox", "shijie")
		app.Settle()
		app.Commit("role:textbox", "世界")
		app.Settle()

		if got := s.Text(); got != "世界" {
			t.Fatalf("after commit text = %q, want %q", got, "世界")
		}
		if got := richeditor.UndoDepth(s.State()); got != 2 {
			t.Fatalf("after commit UndoDepth = %d, want 2 (type + atomic replacement)", got)
		}
		if !undo(app, s) || s.Text() != "你好" {
			t.Fatalf("first Undo text = %q, want %q", s.Text(), "你好")
		}
		if _, ok := s.State().Selection.(*richeditor.AllSelection); !ok {
			t.Fatalf("first Undo selection = %T, want *AllSelection", s.State().Selection)
		}
		if !redo(app, s) || s.Text() != "世界" {
			t.Fatalf("Redo text = %q, want %q", s.Text(), "世界")
		}
		if !undo(app, s) || !undo(app, s) || s.Text() != "" {
			t.Fatalf("second Undo text = %q, want empty", s.Text())
		}
	})

	t.Run("pasted AllSelection cancel restores draft on Undo", func(t *testing.T) {
		s := newEmpty(t, 0)
		app := nsgotest.Start(t, view(s, func(v *richeditor.View) {
			v.Label = "Editor"
			v.AutoFocus = true
		}), desktop())
		app.Settle()

		app.Post(func() { s.Paste("你好", "") })
		app.Settle()
		selectAll(t, app, s)
		app.Compose("role:textbox", "ni")
		app.Settle()
		app.Compose("role:textbox", "")
		app.Settle()

		if got := richeditor.UndoDepth(s.State()); got != 2 {
			t.Fatalf("after paste+cancel UndoDepth = %d, want 2", got)
		}
		if !undo(app, s) || s.Text() != "你好" {
			t.Fatalf("after Undo text = %q, want %q", s.Text(), "你好")
		}
		if !redo(app, s) || s.Text() != "" {
			t.Fatalf("after Redo text = %q, want empty", s.Text())
		}
	})

	t.Run("typed partial TextSelection cancel and commit preserve prior draft", func(t *testing.T) {
		s := newEmpty(t, 0)
		app := nsgotest.Start(t, view(s, func(v *richeditor.View) {
			v.Label = "Editor"
			v.AutoFocus = true
		}), desktop())
		app.Settle()

		app.Type("role:textbox", "hello world")
		app.Settle()
		app.Post(func() {
			st := s.State()
			s.Dispatch(st.Tr().SetSelection(richeditor.TextSelectionAt(st.Doc, 7, 12)))
		})
		app.Settle()

		app.Compose("role:textbox", "ni")
		app.Settle()
		app.Compose("role:textbox", "")
		app.Settle()

		if got := s.Text(); got != "hello " {
			t.Fatalf("after partial cancel text = %q, want %q", got, "hello ")
		}
		if !undo(app, s) || s.Text() != "hello world" {
			t.Fatalf("after partial cancel Undo text = %q, want %q", s.Text(), "hello world")
		}

		app.Compose("role:textbox", "shijie")
		app.Settle()
		app.Commit("role:textbox", "世界")
		app.Settle()
		if got := s.Text(); got != "hello 世界" {
			t.Fatalf("after partial commit text = %q, want %q", got, "hello 世界")
		}
		if !undo(app, s) || s.Text() != "hello world" {
			t.Fatalf("first Undo after partial commit text = %q, want %q", s.Text(), "hello world")
		}
		if !undo(app, s) || s.Text() != "" {
			t.Fatalf("second Undo after partial commit text = %q, want empty", s.Text())
		}
	})

	t.Run("remounted View selection cancel and commit preserve Undo after NewGroupDelay", func(t *testing.T) {
		const delay = 40 * time.Millisecond
		app, s, remount := startRemountable(t, delay)

		app.Compose("role:textbox", "nihao")
		app.Settle()
		app.Commit("role:textbox", "你好")
		app.Settle()
		if got := s.Text(); got != "你好" || richeditor.UndoDepth(s.State()) != 1 {
			t.Fatalf("initial commit: text=%q depth=%d", got, richeditor.UndoDepth(s.State()))
		}

		remount()
		selectAll(t, app, s)
		app.Compose("role:textbox", "shi")
		app.Settle()
		app.Compose("role:textbox", "")
		app.Settle()
		if got := richeditor.UndoDepth(s.State()); got != 2 {
			t.Fatalf("after remount cancel UndoDepth = %d, want 2", got)
		}
		if !undo(app, s) || s.Text() != "你好" {
			t.Fatalf("after remount cancel Undo text = %q, want %q", s.Text(), "你好")
		}
		if !redo(app, s) || s.Text() != "" {
			t.Fatalf("after remount cancel Redo text = %q, want empty", s.Text())
		}
		if !undo(app, s) || s.Text() != "你好" {
			t.Fatalf("re-undo text = %q, want %q", s.Text(), "你好")
		}

		remount()
		selectAll(t, app, s)
		app.Compose("role:textbox", "shijie")
		app.Settle()
		app.Commit("role:textbox", "世界")
		app.Settle()
		if got := richeditor.UndoDepth(s.State()); got != 2 {
			t.Fatalf("after remount commit UndoDepth = %d, want 2", got)
		}
		if !undo(app, s) || s.Text() != "你好" {
			t.Fatalf("after remount commit Undo text = %q, want %q", s.Text(), "你好")
		}
	})

	t.Run("remounted View IME append after NewGroupDelay does not merge on compID collision", func(t *testing.T) {
		const delay = 40 * time.Millisecond
		app, s, remount := startRemountable(t, delay)

		// First View commits with compID=1 (leaving HistoryState.prevComposition=1).
		app.Compose("role:textbox", "nihao")
		app.Settle()
		app.Commit("role:textbox", "你好")
		app.Settle()
		if got := s.Text(); got != "你好" || richeditor.UndoDepth(s.State()) != 1 {
			t.Fatalf("initial commit: text=%q depth=%d", got, richeditor.UndoDepth(s.State()))
		}

		// Remount after NewGroupDelay without Undo in between: fresh View must not reuse compID=1.
		remount()
		app.Compose("role:textbox", "ma")
		app.Settle()
		app.Commit("role:textbox", "吗")
		app.Settle()
		if got := s.Text(); got != "你好吗" {
			t.Fatalf("after remount append text = %q, want %q", got, "你好吗")
		}
		if got := richeditor.UndoDepth(s.State()); got != 2 {
			t.Fatalf("after remount append UndoDepth = %d, want 2 (compID collided across remount)", got)
		}
		if !undo(app, s) || s.Text() != "你好" {
			t.Fatalf("after remount append Undo text = %q, want %q", s.Text(), "你好")
		}
	})
}

func TestIOSDocumentHistory(t *testing.T) {
	s := session(t, "")
	empty := s.State()
	var scope *core.Scope
	app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
		scope = cx
		return richeditor.View{Editor: s, AutoFocus: true, Label: "Editor"}
	}, nsgotest.Environment(core.Environment{OS: core.OSIOS, Idiom: core.IdiomTablet}), nsgotest.InlineComposition())
	check := func(text string, anchor, head, undo, redo int) {
		t.Helper()
		app.Settle()
		st := s.State()
		if s.Text() != text || st.Selection.Anchor() != anchor || st.Selection.Head() != head ||
			richeditor.UndoDepth(st) != undo || richeditor.RedoDepth(st) != redo {
			t.Fatalf("got %q at %d:%d with history %d/%d, want %q at %d:%d with history %d/%d",
				s.Text(), st.Selection.Anchor(), st.Selection.Head(), richeditor.UndoDepth(st), richeditor.RedoDepth(st),
				text, anchor, head, undo, redo)
		}
	}
	const field = "role:textbox"
	app.Type(field, "前🙂新后")
	app.Post(func() {
		st := s.State()
		s.Dispatch(st.Tr().SetSelection(richeditor.TextSelectionAt(st.Doc, 4, 5)))
	})
	app.Settle()
	app.Compose(field, "pin")
	app.Commit(field, "拼")
	check("前🙂拼后", 5, 5, 2, 0)
	undo := func() { core.FocusedRef(scope).Undo() }
	redo := func() { core.FocusedRef(scope).Redo() }
	app.Post(undo)
	check("前🙂新后", 4, 5, 1, 1)
	app.Key("meta+shift+z")
	check("前🙂拼后", 5, 5, 2, 0)
	app.Key("meta+z")
	check("前🙂新后", 4, 5, 1, 1)
	app.Post(redo)
	check("前🙂拼后", 5, 5, 2, 0)
	app.Post(func() { s.SetEditable(false) })
	app.Settle()
	app.Post(undo)
	check("前🙂拼后", 5, 5, 2, 0)
	app.Post(func() { s.SetEditable(true); s.UpdateState(empty) })
	app.Settle()
	app.Post(undo)
	check("", 1, 1, 0, 0)
}
