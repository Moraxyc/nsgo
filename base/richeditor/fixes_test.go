package richeditor

import (
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/nsgotest"
)

func testFullSession(t *testing.T, markdown string) *Session {
	t.Helper()
	exts := append(StarterKit(StarterOptions{}), TableKit(TableOptions{}), Mention(MentionOptions{}))
	s, err := NewSession(SessionConfig{Extensions: exts, Markdown: markdown})
	if err != nil {
		t.Fatal(err)
	}
	return s
}

func TestPageMovesCollapseSelectionInTravelDirection(t *testing.T) {
	var parts []string
	for i := range 30 {
		parts = append(parts, fmt.Sprintf("p%02d", i))
	}
	s := testFullSession(t, strings.Join(parts, "\n\n")+"\n")
	var ref Ref
	app := nsgotest.Start(t, func(*core.Scope) core.Node {
		return View{Editor: s, Ref: &ref, AutoFocus: true, Style: core.Style{Width: core.Pt(400), Height: core.Pt(140)}}
	}, nsgotest.Environment(core.Environment{OS: core.OSMacOS, Idiom: core.IdiomDesktop}))
	app.Settle()

	doc := s.State().Doc
	p08 := paragraphStartPos(doc, 8)
	p20 := paragraphStartPos(doc, 20)

	// Forward selection p08..p20: PageUp collapses to From (p08) and pages up past p08.
	app.Post(func() { s.Dispatch(s.State().Tr().SetSelection(TextSelectionAt(doc, p08, p20))) })
	app.Settle()
	app.Key("pageup")
	app.Settle()
	sel := s.State().Selection
	if !sel.Empty() || sel.Head() >= p08 {
		t.Fatalf("forward PageUp: sel = %d..%d, want empty caret above %d", sel.From(), sel.To(), p08)
	}

	// Forward selection p08..p20: PageDown collapses to To (p20) and pages down past p20.
	app.Post(func() { s.Dispatch(s.State().Tr().SetSelection(TextSelectionAt(doc, p08, p20))) })
	app.Settle()
	app.Key("pagedown")
	app.Settle()
	sel = s.State().Selection
	if !sel.Empty() || sel.Head() <= p20 {
		t.Fatalf("forward PageDown: sel = %d..%d, want empty caret below %d", sel.From(), sel.To(), p20)
	}

	// Backward selection p20..p08: PageUp still travels from From (p08), PageDown from To (p20).
	app.Post(func() { s.Dispatch(s.State().Tr().SetSelection(TextSelectionAt(doc, p20, p08))) })
	app.Settle()
	app.Key("pageup")
	app.Settle()
	sel = s.State().Selection
	if !sel.Empty() || sel.Head() >= p08 {
		t.Fatalf("backward PageUp: sel = %d..%d, want empty caret above %d", sel.From(), sel.To(), p08)
	}

	app.Post(func() { s.Dispatch(s.State().Tr().SetSelection(TextSelectionAt(doc, p20, p08))) })
	app.Settle()
	app.Key("pagedown")
	app.Settle()
	sel = s.State().Selection
	if !sel.Empty() || sel.Head() <= p20 {
		t.Fatalf("backward PageDown: sel = %d..%d, want empty caret below %d", sel.From(), sel.To(), p20)
	}

	// Shift+PageDown keeps extending from Head without collapsing Anchor.
	app.Post(func() { s.Dispatch(s.State().Tr().SetSelection(TextSelectionAt(doc, p08, p08))) })
	app.Settle()
	app.Key("shift+pagedown")
	app.Settle()
	sel = s.State().Selection
	if sel.Anchor() != p08 || sel.Head() <= p08 {
		t.Fatalf("shift+pagedown: anchor=%d head=%d, want anchor=%d and head > %d", sel.Anchor(), sel.Head(), p08, p08)
	}

	// AllSelection: PageUp and PageDown collapse to document start and end.
	app.Post(func() { s.Dispatch(s.State().Tr().SetSelection(NewAllSelection(doc))) })
	app.Settle()
	app.Key("pageup")
	app.Settle()
	if sel := s.State().Selection; !sel.Empty() || sel.Head() != SelectionAtStart(doc).Head() {
		t.Fatalf("AllSelection PageUp: sel=%d..%d, want %d", sel.From(), sel.To(), SelectionAtStart(doc).Head())
	}

	app.Post(func() { s.Dispatch(s.State().Tr().SetSelection(NewAllSelection(doc))) })
	app.Settle()
	app.Key("pagedown")
	app.Settle()
	if sel := s.State().Selection; !sel.Empty() || sel.Head() != SelectionAtEnd(doc).Head() {
		t.Fatalf("AllSelection PageDown: sel=%d..%d, want %d", sel.From(), sel.To(), SelectionAtEnd(doc).Head())
	}
}

func TestPageMovesFromCellSelectionUseHeadCellEdges(t *testing.T) {
	s := testFullSession(t, "before paragraph\n\n| a | b |\n| --- | --- |\n| c | d |\n\nafter paragraph\n")
	var ref Ref
	app := nsgotest.Start(t, func(*core.Scope) core.Node {
		return View{Editor: s, Ref: &ref, AutoFocus: true, Style: core.Style{Width: core.Pt(500), Height: core.Pt(600)}}
	}, nsgotest.Environment(core.Environment{OS: core.OSMacOS, Idiom: core.IdiomDesktop}))
	app.Settle()

	doc := s.State().Doc
	beforeEnd := 1 + doc.Child(0).Content.Size
	afterStart := doc.Child(0).NodeSize() + doc.Child(1).NodeSize() + 1

	// Find first and last cell positions inside the table (child 1).
	tablePos := doc.Child(0).NodeSize()
	firstCellPos := tablePos + 2 // table open + row 0 open
	tableNode := doc.Child(1)
	lastRowPos := tablePos + 1 + tableNode.Child(0).NodeSize()
	lastCellPos := lastRowPos + 1 + tableNode.Child(1).Child(0).NodeSize()

	// Head on first cell: PageUp resolves to end of "before paragraph".
	app.Post(func() {
		r := doc.Resolve(firstCellPos)
		s.Dispatch(s.State().Tr().SetSelection(NewCellSelection(r, r)))
	})
	app.Settle()
	app.Key("pageup")
	app.Settle()
	if sel := s.State().Selection; !sel.Empty() || sel.Head() != beforeEnd {
		t.Fatalf("CellSelection(0,0) PageUp: sel=%d..%d, want %d", sel.From(), sel.To(), beforeEnd)
	}

	// Head on last cell: PageDown resolves to start of "after paragraph".
	app.Post(func() {
		anchor := doc.Resolve(firstCellPos)
		head := doc.Resolve(lastCellPos)
		s.Dispatch(s.State().Tr().SetSelection(NewCellSelection(anchor, head)))
	})
	app.Settle()
	app.Key("pagedown")
	app.Settle()
	if sel := s.State().Selection; !sel.Empty() || sel.Head() != afterStart {
		t.Fatalf("CellSelection(0,0->1,1) PageDown: sel=%d..%d, want %d", sel.From(), sel.To(), afterStart)
	}
}

func TestLineEdgeResolvesNonTextSelections(t *testing.T) {
	s := testFullSession(t, "first\n\n---\n\nsecond\n")
	var ref Ref
	app := nsgotest.Start(t, func(*core.Scope) core.Node {
		return View{Editor: s, Ref: &ref, AutoFocus: true, Style: core.Style{Width: core.Pt(500), Height: core.Pt(300)}}
	}, nsgotest.Environment(core.Environment{OS: core.OSMacOS, Idiom: core.IdiomDesktop}))
	app.Settle()

	doc := s.State().Doc
	firstStart := 1
	hrPos := doc.Child(0).NodeSize()
	secondEnd := hrPos + doc.Child(1).NodeSize() + 1 + doc.Child(2).Content.Size

	// AllSelection: Home -> first line start, End -> last line end.
	app.Post(func() { s.Dispatch(s.State().Tr().SetSelection(NewAllSelection(doc))) })
	app.Settle()
	app.Key("home")
	app.Settle()
	if sel := s.State().Selection; !sel.Empty() || sel.Head() != firstStart {
		t.Fatalf("AllSelection Home: sel=%d..%d, want %d", sel.From(), sel.To(), firstStart)
	}

	app.Post(func() { s.Dispatch(s.State().Tr().SetSelection(NewAllSelection(doc))) })
	app.Settle()
	app.Key("end")
	app.Settle()
	if sel := s.State().Selection; !sel.Empty() || sel.Head() != secondEnd {
		t.Fatalf("AllSelection End: sel=%d..%d, want %d", sel.From(), sel.To(), secondEnd)
	}

	// Block NodeSelection on horizontalRule: Home -> start of "first", End -> end of "second".
	app.Post(func() { s.Dispatch(s.State().Tr().SetSelection(NodeSelectionAt(doc, hrPos))) })
	app.Settle()
	app.Key("home")
	app.Settle()
	if sel := s.State().Selection; !sel.Empty() || sel.Head() != firstStart {
		t.Fatalf("NodeSelection Home: sel=%d..%d, want %d", sel.From(), sel.To(), firstStart)
	}

	app.Post(func() { s.Dispatch(s.State().Tr().SetSelection(NodeSelectionAt(doc, hrPos))) })
	app.Settle()
	app.Key("end")
	app.Settle()
	if sel := s.State().Selection; !sel.Empty() || sel.Head() != secondEnd {
		t.Fatalf("NodeSelection End: sel=%d..%d, want %d", sel.From(), sel.To(), secondEnd)
	}

	// GapCursor before horizontalRule: Home -> start of "first", End -> end of "second".
	gapDoc, err := ParseMarkdown(s.State().Schema, "---\n\nsecond\n")
	if err != nil {
		t.Fatal(err)
	}
	app.Post(func() {
		s.SetContent(gapDoc)
		cur := s.State().Doc
		s.Dispatch(s.State().Tr().SetSelection(NewGapCursor(cur.Resolve(0))))
	})
	app.Settle()
	gapEnd := s.State().Doc.Child(0).NodeSize() + 1 + s.State().Doc.Child(1).Content.Size
	app.Key("end")
	app.Settle()
	if sel := s.State().Selection; !sel.Empty() || sel.Head() != gapEnd {
		t.Fatalf("GapCursor End: sel=%d..%d, want %d", sel.From(), sel.To(), gapEnd)
	}
}

func TestLineEndAndKillStayOnCurrentHardLine(t *testing.T) {
	s := testFullSession(t, "xyb\n")
	var ref Ref
	app := nsgotest.Start(t, func(*core.Scope) core.Node {
		return View{Editor: s, Ref: &ref, AutoFocus: true, Style: core.Style{Width: core.Pt(400), Height: core.Pt(300)}}
	}, nsgotest.Environment(core.Environment{OS: core.OSMacOS, Idiom: core.IdiomDesktop}))
	app.Settle()

	// Build "xy<hardBreak><hardBreak>b" and place caret between the two hard breaks (pos 4).
	app.Post(func() {
		st := s.State()
		s.Dispatch(st.Tr().SetSelection(TextSelectionAt(st.Doc, 3, 3)))
	})
	app.Settle()
	app.Key("shift+enter")
	app.Key("shift+enter")
	app.Key("left")
	app.Settle()
	if got := s.State().Selection.Head(); got != 4 {
		t.Fatalf("initial head = %d, want 4", got)
	}
	line0, _ := CoordsIn(app, s, 1, 1)
	middleBefore, _ := CoordsIn(app, s, 4, 1)
	if middleBefore.Y <= line0.Y {
		t.Fatalf("middle line Y = %.2f, want below line 0 Y %.2f", middleBefore.Y, line0.Y)
	}

	// Cmd+Right (End) on the empty middle line stays on the middle line (Downstream, not snapped to line 0).
	app.Key("mod+right")
	app.Settle()
	if got := s.State().Selection.Head(); got != 4 {
		t.Fatalf("after mod+right head = %d, want 4", got)
	}
	if ref.v.lineUpstream {
		t.Fatal("after mod+right on empty hard-break line, lineUpstream = true, want false")
	}
	middleAfter, _ := CoordsIn(app, s, 4, 1)
	if middleAfter.Y != middleBefore.Y {
		t.Fatalf("after mod+right Y = %.2f, want %.2f", middleAfter.Y, middleBefore.Y)
	}

	// Cmd+Backspace and Cocoa line kills on the empty middle line must keep "xy" and both breaks.
	app.Key("mod+backspace")
	app.TextCommand("role:textbox", "deleteToBeginningOfLine:")
	app.TextCommand("role:textbox", "deleteToEndOfLine:")
	app.Settle()
	if got := s.State().Doc.Child(0).TextContent(); got != "xy\n\nb" {
		t.Fatalf("paragraph after line-end/kill on empty hard line = %q, want %q", got, "xy\n\nb")
	}

	// Soft-wrapped line: End keeps upstream affinity on line 0, and Cmd+Backspace deletes only line 0.
	s2 := testFullSession(t, "aaaaabbbbb\n")
	var ref2 Ref
	app2 := nsgotest.Start(t, func(*core.Scope) core.Node {
		return View{Editor: s2, Ref: &ref2, AutoFocus: true,
			Styles: Styles{Nodes: map[string]core.Style{"paragraph": {Width: core.Pt(62), FontSize: 20}}},
			Style:  core.Style{Width: core.Pt(300), Height: core.Pt(300)}}
	}, nsgotest.Environment(core.Environment{OS: core.OSMacOS, Idiom: core.IdiomDesktop}))
	app2.Settle()

	app2.Post(func() {
		st := s2.State()
		s2.Dispatch(st.Tr().SetSelection(TextSelectionAt(st.Doc, 1, 1)))
	})
	app2.Settle()
	wrapLine0, _ := CoordsIn(app, s2, 1, 1)
	app2.Key("end")
	app2.Settle()
	if !ref2.v.lineUpstream {
		t.Fatal("End on soft-wrapped line 0 did not preserve upstream affinity")
	}
	atEnd, _ := ref2.v.caretAt(s2.State().Selection.Head())
	if atEnd.Y != wrapLine0.Y {
		t.Fatalf("End on soft-wrapped line 0 moved to Y=%.2f, want line 0 Y=%.2f", atEnd.Y, wrapLine0.Y)
	}
	app2.Key("mod+backspace")
	app2.Settle()
	if got := s2.Text(); got != "bbbbb" {
		t.Fatalf("Cmd+Backspace after End on soft-wrapped line 0 left %q, want %q", got, "bbbbb")
	}
}

func TestTrailingMandatoryBreaksAppendCaretFiller(t *testing.T) {
	for _, sep := range []string{"\n", "\r", "\r\n", "\v", "\f", "\u0085", "\u2028", "\u2029"} {
		s := testFullSession(t, "a\n")
		var ref Ref
		app := nsgotest.Start(t, func(*core.Scope) core.Node {
			return View{Editor: s, Ref: &ref, Style: core.Style{Width: core.Pt(400), Height: core.Pt(200)}}
		}, nsgotest.Environment(core.Environment{OS: core.OSMacOS, Idiom: core.IdiomDesktop}))
		app.Settle()

		app.Post(func() {
			st := s.State()
			s.Dispatch(st.Tr().InsertText(sep, 2, 2))
		})
		app.Settle()

		spans := ref.v.spans(ref.v.textblocks[0])
		if len(spans) < 2 || spans[len(spans)-1].Content != "\u200b" {
			t.Fatalf("separator %q: spans = %+v, want trailing zero-width space filler", sep, spans)
		}
	}
}

func TestHeldDeleteOnLongLineKeepsSinkAlive(t *testing.T) {
	for _, env := range []core.Environment{
		{OS: core.OSAndroid, Idiom: core.IdiomPhone},
		{OS: core.OSIOS, Idiom: core.IdiomPhone},
	} {
		t.Run(fmt.Sprintf("%v", env.OS), func(t *testing.T) {
			line := strings.Repeat("a", 180) + "word " + strings.Repeat("b", 20)
			s := testFullSession(t, line+"\n")
			var ref Ref
			app := nsgotest.Start(t, func(*core.Scope) core.Node {
				return View{Editor: s, Ref: &ref, AutoFocus: true, Style: core.Style{Width: core.Pt(400), Height: core.Pt(300)}}
			}, nsgotest.Environment(env))
			app.Post(func() { s.Dispatch(s.State().Tr().SetSelection(SelectionAtEnd(s.State().Doc))) })
			app.Settle()

			cur := line
			// Delete 1 character at a time (past NSH's 128-byte cap): sink text stays synchronized without resetting.
			for range 12 {
				cur = cur[:len(cur)-1]
				app.Post(func() { ref.v.sinkChanged(cur) })
				app.Settle()
				if ref.v.sinkText != cur || ref.v.typed != cur {
					t.Fatalf("char delete left sinkText=%q typed=%q, want %q", ref.v.sinkText, ref.v.typed, cur)
				}
				if got := app.Find("role:textbox").Text; got != cur {
					t.Fatalf("field text = %q, want %q", got, cur)
				}
			}

			// Delete a whole trailing word at once.
			cur = cur[:len(cur)-8]
			app.Post(func() { ref.v.sinkChanged(cur) })
			app.Settle()
			if got := s.Text(); got != cur {
				t.Fatalf("doc after word delete = %q, want %q", got, cur)
			}
			if ref.v.sinkText != cur || ref.v.typed != cur {
				t.Fatalf("word delete left sinkText=%q typed=%q, want %q", ref.v.sinkText, ref.v.typed, cur)
			}
		})
	}
}

func TestAppChangeEndsActiveComposition(t *testing.T) {
	for _, tc := range []struct {
		name       string
		initial    string
		replace    string
		lateCommit bool // The edit reaches the field during reset instead of before it.
	}{
		{"clear_inline_sink", "hello", "", false},
		{"clear_late_commit", "hello", "", true},
		{"replace_inline_sink", "hello", "draft", false},
		{"replace_late_commit", "hello", "draft", true},
		{"replace_empty_late_commit", "", "draft", true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s := testFullSession(t, tc.initial+"\n")
			var ref Ref
			app := nsgotest.Start(t, func(*core.Scope) core.Node {
				return View{Editor: s, Ref: &ref, AutoFocus: true, Style: core.Style{Width: core.Pt(400), Height: core.Pt(300)}}
			}, nsgotest.Environment(core.Environment{OS: core.OSMacOS, Idiom: core.IdiomDesktop}))
			app.Post(func() { s.Dispatch(s.State().Tr().SetSelection(SelectionAtEnd(s.State().Doc))) })
			app.Settle()

			const field = "role:textbox"
			app.Compose(field, "ni")
			if !tc.lateCommit {
				// Simulate platforms where the sink already holds the uncommitted text.
				app.Post(func() { ref.v.sinkChanged(tc.initial + "ni") })
				app.Settle()
			}
			if got := ref.v.composing.GetUntracked(); got != "ni" {
				t.Fatalf("expected active composition %q, got %q", "ni", got)
			}

			// App replaces or clears the document (e.g. Send button).
			app.Post(func() {
				nextDoc, err := ParseMarkdown(s.State().Schema, tc.replace+"\n")
				if err != nil {
					t.Error(err)
					return
				}
				s.SetContent(nextDoc)
				if tc.lateCommit {
					// A platform reports the pending edit before its composition ends. Settle delivers that end through CommitComposition.
					ref.v.sinkChanged(tc.replace + "ni")
				}
			})
			app.Settle()

			if got := ref.v.composing.GetUntracked(); got != "" {
				t.Fatalf("composition did not end on app change: %q", got)
			}
			if got := app.Find(field).Composing; got != "" {
				t.Fatalf("native field still composing after CommitComposition: %q", got)
			}

			if got := s.Text(); got != tc.replace {
				t.Fatalf("late composition leaked into document: got %q, want %q", got, tc.replace)
			}

			// Subsequent clean typing lands on the new content.
			app.Post(func() { s.Dispatch(s.State().Tr().SetSelection(SelectionAtEnd(s.State().Doc))) })
			app.Settle()
			app.Type(field, "X")
			if got := s.Text(); got != tc.replace+"X" {
				t.Fatalf("typing after ended composition gave %q, want %q", got, tc.replace+"X")
			}
		})
	}
}

func TestTypingSameTextAfterCompositionReset(t *testing.T) {
	s := testFullSession(t, "draft\n")
	app := nsgotest.Start(t, func(*core.Scope) core.Node {
		return View{Editor: s, AutoFocus: true, Style: core.Style{Width: core.Pt(400), Height: core.Pt(300)}}
	})
	empty, err := ParseMarkdown(s.State().Schema, "\n")
	if err != nil {
		t.Fatal(err)
	}

	const field = "role:textbox"
	app.Compose(field, "x")
	app.Post(func() { s.SetContent(empty) })
	app.Settle()
	if got := app.Find(field).Composing; got != "" {
		t.Fatalf("still composing %q after reset", got)
	}
	app.Type(field, "x")
	if got := s.Text(); got != "x" {
		t.Fatalf("typing after reset gave %q, want x", got)
	}
}

func TestUpdateStateEndsActiveComposition(t *testing.T) {
	for _, tc := range []struct {
		name       string
		initial    string
		replace    string
		lateCommit bool
	}{
		{"empty_doc_inline_sink", "", "", false},
		{"empty_doc_late_commit", "", "", true},
		{"same_text_at_caret_late_commit", "hello", "hello", true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s := testFullSession(t, tc.initial+"\n")
			var ref Ref
			app := nsgotest.Start(t, func(*core.Scope) core.Node {
				return View{Editor: s, Ref: &ref, AutoFocus: true, Style: core.Style{Width: core.Pt(400), Height: core.Pt(300)}}
			}, nsgotest.Environment(core.Environment{OS: core.OSMacOS, Idiom: core.IdiomDesktop}))
			app.Post(func() { s.Dispatch(s.State().Tr().SetSelection(SelectionAtEnd(s.State().Doc))) })
			app.Settle()

			const field = "role:textbox"
			app.Compose(field, "ni")
			if !tc.lateCommit {
				app.Post(func() { ref.v.sinkChanged(tc.initial + "ni") })
				app.Settle()
			}
			if got := ref.v.composing.GetUntracked(); got != "ni" {
				t.Fatalf("expected active composition %q, got %q", "ni", got)
			}

			// App replaces the entire Session state (e.g. draft reset or switch),
			// notifying subscribers with nil transactions.
			app.Post(func() {
				nextSess := testFullSession(t, tc.replace+"\n")
				nextSess.Dispatch(nextSess.State().Tr().SetSelection(SelectionAtEnd(nextSess.State().Doc)))
				s.UpdateState(nextSess.State())
				if tc.lateCommit {
					ref.v.sinkChanged(tc.replace + "ni")
				}
			})
			app.Settle()

			if got := ref.v.composing.GetUntracked(); got != "" {
				t.Fatalf("composition did not end on UpdateState: %q", got)
			}
			if got := app.Find(field).Composing; got != "" {
				t.Fatalf("native field still composing after UpdateState: %q", got)
			}
			if got := s.Text(); got != tc.replace {
				t.Fatalf("late composition leaked after UpdateState: got %q, want %q", got, tc.replace)
			}
			if !ref.v.focused.GetUntracked() {
				t.Fatal("editor lost focus after UpdateState")
			}

			// Selection and clean typing work on the new state.
			app.Post(func() { s.Dispatch(s.State().Tr().SetSelection(SelectionAtEnd(s.State().Doc))) })
			app.Settle()
			app.Type(field, "X")
			if got := s.Text(); got != tc.replace+"X" {
				t.Fatalf("typing after UpdateState gave %q, want %q", got, tc.replace+"X")
			}
		})
	}
}

func TestAppChangeElsewhereLeavesCompositionActive(t *testing.T) {
	s := testFullSession(t, "first\n\nsecond\n")
	var ref Ref
	app := nsgotest.Start(t, func(*core.Scope) core.Node {
		return View{Editor: s, Ref: &ref, AutoFocus: true, Style: core.Style{Width: core.Pt(400), Height: core.Pt(300)}}
	}, nsgotest.Environment(core.Environment{OS: core.OSMacOS, Idiom: core.IdiomDesktop}))
	app.Post(func() { s.Dispatch(s.State().Tr().SetSelection(SelectionAtEnd(s.State().Doc))) })
	app.Settle()

	const field = "role:textbox"
	app.Compose(field, "ni")
	// Collaborator edits the first paragraph while composing in the second.
	app.Post(func() { s.Dispatch(s.State().Tr().InsertText("!", 1, 1)) })
	app.Settle()

	if got := ref.v.composing.GetUntracked(); got != "ni" {
		t.Fatalf("unrelated block edit ended composition: got %q, want %q", got, "ni")
	}
	app.Commit(field, "你")
	if got := s.Text(); got != "!first\n\nsecond你" {
		t.Fatalf("commit after unrelated edit gave %q, want %q", got, "!first\n\nsecond你")
	}
}

func TestDispatchTransactionUpdateStateComposition(t *testing.T) {
	t.Run("elsewhere_single_apply", func(t *testing.T) {
		s := testFullSession(t, "first\n\nsecond\n")
		s.DispatchTransaction = func(tr *Transaction) {
			next, err := s.State().Apply(tr)
			if err != nil {
				t.Errorf("State.Apply: %v", err)
				return
			}
			s.UpdateState(next)
		}
		var ref Ref
		app := nsgotest.Start(t, func(*core.Scope) core.Node {
			return View{Editor: s, Ref: &ref, AutoFocus: true, Style: core.Style{Width: core.Pt(400), Height: core.Pt(300)}}
		}, nsgotest.Environment(core.Environment{OS: core.OSMacOS, Idiom: core.IdiomDesktop}))
		app.Post(func() { s.Dispatch(s.State().Tr().SetSelection(SelectionAtEnd(s.State().Doc))) })
		app.Settle()

		const field = "role:textbox"
		app.Compose(field, "ni")
		// Remote edit in the first paragraph committed through DispatchTransaction -> State.Apply -> UpdateState.
		app.Post(func() {
			tr := s.State().Tr().InsertText("!", 1, 1)
			tr.Origin = OriginRemote
			s.Dispatch(tr)
		})
		app.Settle()

		if got := ref.v.composing.GetUntracked(); got != "ni" {
			t.Fatalf("unrelated DispatchTransaction/UpdateState edit ended composition: got %q, want %q", got, "ni")
		}
		if got := app.Find(field).Composing; got != "ni" {
			t.Fatalf("native field lost composition on unrelated UpdateState edit: got %q, want %q", got, "ni")
		}
		app.Commit(field, "你")
		if got := s.Text(); got != "!first\n\nsecond你" {
			t.Fatalf("commit after unrelated UpdateState edit gave %q, want %q", got, "!first\n\nsecond你")
		}
	})

	t.Run("elsewhere_batched_apply", func(t *testing.T) {
		s := testFullSession(t, "first\n\nsecond\n")
		var ref Ref
		app := nsgotest.Start(t, func(*core.Scope) core.Node {
			return View{Editor: s, Ref: &ref, AutoFocus: true, Style: core.Style{Width: core.Pt(400), Height: core.Pt(300)}}
		}, nsgotest.Environment(core.Environment{OS: core.OSMacOS, Idiom: core.IdiomDesktop}))
		app.Post(func() { s.Dispatch(s.State().Tr().SetSelection(SelectionAtEnd(s.State().Doc))) })
		app.Settle()

		const field = "role:textbox"
		app.Compose(field, "ni")
		app.Post(func() {
			tr1 := s.State().Tr().InsertText("!", 1, 1)
			tr1.Origin = OriginRemote
			st1, err := s.State().Apply(tr1)
			if err != nil {
				t.Errorf("first State.Apply: %v", err)
				return
			}
			tr2 := st1.Tr().InsertText("?", 2, 2)
			tr2.Origin = OriginRemote
			st2, err := st1.Apply(tr2)
			if err != nil {
				t.Errorf("second State.Apply: %v", err)
				return
			}
			s.UpdateState(st2)
		})
		app.Settle()

		if got := ref.v.composing.GetUntracked(); got != "ni" {
			t.Fatalf("batched unrelated Apply/UpdateState ended composition: got %q, want %q", got, "ni")
		}
		if got := app.Find(field).Composing; got != "ni" {
			t.Fatalf("native field lost composition on batched UpdateState edit: got %q, want %q", got, "ni")
		}
		app.Commit(field, "你")
		if got := s.Text(); got != "!?first\n\nsecond你" {
			t.Fatalf("commit after batched unrelated UpdateState edit gave %q, want %q", got, "!?first\n\nsecond你")
		}
	})

	t.Run("caret_edit_ends_composition", func(t *testing.T) {
		s := testFullSession(t, "first\n\nsecond\n")
		s.DispatchTransaction = func(tr *Transaction) {
			next, err := s.State().Apply(tr)
			if err != nil {
				t.Errorf("State.Apply: %v", err)
				return
			}
			s.UpdateState(next)
		}
		var ref Ref
		app := nsgotest.Start(t, func(*core.Scope) core.Node {
			return View{Editor: s, Ref: &ref, AutoFocus: true, Style: core.Style{Width: core.Pt(400), Height: core.Pt(300)}}
		}, nsgotest.Environment(core.Environment{OS: core.OSMacOS, Idiom: core.IdiomDesktop}))
		app.Post(func() { s.Dispatch(s.State().Tr().SetSelection(SelectionAtEnd(s.State().Doc))) })
		app.Settle()

		const field = "role:textbox"
		app.Compose(field, "ni")
		app.Post(func() {
			end := s.State().Selection.Head()
			tr := s.State().Tr().InsertText("!", end, end)
			tr.Origin = OriginRemote
			s.Dispatch(tr)
			ref.v.sinkChanged("first\u2029second!ni")
		})
		app.Settle()

		if got := ref.v.composing.GetUntracked(); got != "" {
			t.Fatalf("caret edit via DispatchTransaction/UpdateState did not end composition: %q", got)
		}
		if got := app.Find(field).Composing; got != "" {
			t.Fatalf("native field still composing after caret edit via UpdateState: %q", got)
		}
		if got := s.Text(); got != "first\n\nsecond!" {
			t.Fatalf("late composition leaked after caret edit via UpdateState: got %q, want %q", got, "first\n\nsecond!")
		}
	})

	t.Run("earlier_snapshot_rollback_ends_composition", func(t *testing.T) {
		s := testFullSession(t, "first\n\nsecond\n")
		var ref Ref
		app := nsgotest.Start(t, func(*core.Scope) core.Node {
			return View{Editor: s, Ref: &ref, AutoFocus: true, Style: core.Style{Width: core.Pt(400), Height: core.Pt(300)}}
		}, nsgotest.Environment(core.Environment{OS: core.OSMacOS, Idiom: core.IdiomDesktop}))
		var saved *State
		app.Post(func() {
			s.Dispatch(s.State().Tr().SetSelection(SelectionAtEnd(s.State().Doc)))
			saved = s.State()
			s.Dispatch(s.State().Tr().InsertText("!", 1, 1))
		})
		app.Settle()

		const field = "role:textbox"
		app.Compose(field, "ni")
		app.Post(func() {
			s.UpdateState(saved)
			ref.v.sinkChanged("first\u2029secondni")
		})
		app.Settle()

		if got := ref.v.composing.GetUntracked(); got != "" {
			t.Fatalf("rollback UpdateState did not end composition: %q", got)
		}
		if got := app.Find(field).Composing; got != "" {
			t.Fatalf("native field still composing after rollback UpdateState: %q", got)
		}
		if got := s.Text(); got != "first\n\nsecond" {
			t.Fatalf("late composition leaked after rollback UpdateState: got %q, want %q", got, "first\n\nsecond")
		}
	})

	t.Run("independent_higher_seq_state_ends_composition", func(t *testing.T) {
		s := testFullSession(t, "hello\n")
		var ref Ref
		app := nsgotest.Start(t, func(*core.Scope) core.Node {
			return View{Editor: s, Ref: &ref, AutoFocus: true, Style: core.Style{Width: core.Pt(400), Height: core.Pt(300)}}
		}, nsgotest.Environment(core.Environment{OS: core.OSMacOS, Idiom: core.IdiomDesktop}))
		app.Post(func() { s.Dispatch(s.State().Tr().SetSelection(SelectionAtEnd(s.State().Doc))) })
		app.Settle()

		// Build a separate session state with a higher transaction count whose text at the caret still matches.
		other := testFullSession(t, "hello\n")
		other.Dispatch(other.State().Tr().InsertText("x", 1, 1))
		other.Dispatch(other.State().Tr().Delete(1, 2))
		other.Dispatch(other.State().Tr().SetSelection(SelectionAtEnd(other.State().Doc)))

		const field = "role:textbox"
		app.Compose(field, "ni")
		app.Post(func() {
			s.UpdateState(other.State())
			ref.v.sinkChanged("helloni")
		})
		app.Settle()

		if got := ref.v.composing.GetUntracked(); got != "" {
			t.Fatalf("independent higher-seq UpdateState did not end composition: %q", got)
		}
		if got := app.Find(field).Composing; got != "" {
			t.Fatalf("native field still composing after independent UpdateState: %q", got)
		}
		if got := s.Text(); got != "hello" {
			t.Fatalf("late composition leaked after independent UpdateState: got %q, want %q", got, "hello")
		}
	})
}

func TestPastePlainTextUsesStoredMarks(t *testing.T) {
	// 1. Turning bold on at a collapsed caret applies bold to pasted plain text and keeps it active.
	s := testFullSession(t, "hello\n")
	s.Dispatch(s.State().Tr().SetSelection(SelectionAtEnd(s.State().Doc)))
	s.RunNamed("toggleBold", nil)
	s.Paste(" world", "")
	if got := s.Markdown(); got != "hello **world**\n" {
		t.Fatalf("bold stored mark paste = %q, want %q", got, "hello **world**\n")
	}
	if !s.IsActive("bold", nil) {
		t.Fatal("bold should remain active after pasting bold text")
	}

	// 2. Turning bold off inside bold text pastes plain text (explicit empty StoredMarks).
	s2 := testFullSession(t, "**hello**\n")
	s2.Dispatch(s2.State().Tr().SetSelection(SelectionAtEnd(s2.State().Doc)))
	s2.RunNamed("toggleBold", nil)
	s2.Paste(" plain", "")
	if got := s2.Markdown(); got != "**hello** plain\n" {
		t.Fatalf("cleared stored mark paste = %q, want %q", got, "**hello** plain\n")
	}

	// 3. Multi-line plain paste applies stored marks to every pasted paragraph.
	s3 := testFullSession(t, "a\n")
	s3.Dispatch(s3.State().Tr().SetSelection(SelectionAtEnd(s3.State().Doc)))
	s3.RunNamed("toggleItalic", nil)
	s3.Paste("one\ntwo", "")
	if got := s3.Markdown(); got != "a*one*\n\n*two*\n" {
		t.Fatalf("multiline stored mark paste = %q, want %q", got, "a*one*\n\n*two*\n")
	}

	// 4. Without stored marks, paste inherits marks at the selection as before.
	s4 := testFullSession(t, "**hello**\n")
	s4.Dispatch(s4.State().Tr().SetSelection(TextSelectionAt(s4.State().Doc, 4, 4)))
	s4.Paste("X", "")
	if got := s4.Markdown(); got != "**helXlo**\n" {
		t.Fatalf("context mark paste = %q, want %q", got, "**helXlo**\n")
	}

	// 5. HTML paste keeps its own marks over stored marks.
	s5 := testFullSession(t, "hello\n")
	s5.Dispatch(s5.State().Tr().SetSelection(SelectionAtEnd(s5.State().Doc)))
	s5.RunNamed("toggleBold", nil)
	s5.Paste(" plain", "<p> plain</p>")
	if got := s5.Markdown(); got != "hello plain\n" {
		t.Fatalf("HTML paste over stored bold = %q, want %q", got, "hello plain\n")
	}
}

func TestPressAndTapOnCaretKeepStoredMarks(t *testing.T) {
	// Desktop: press past line end (same caret pos) and secondaryPress keep stored marks;
	// pressing a different position clears them.
	t.Run("desktop", func(t *testing.T) {
		s := testFullSession(t, "hello\n")
		var ref Ref
		app := nsgotest.Start(t, func(*core.Scope) core.Node {
			return View{Editor: s, Ref: &ref, AutoFocus: true, Style: core.Style{Width: core.Pt(400), Height: core.Pt(200)}}
		}, nsgotest.Environment(core.Environment{OS: core.OSMacOS, Idiom: core.IdiomDesktop}))
		app.Settle()

		app.Key("end")
		app.Key("mod+b")
		app.Settle()

		endCoords, ok := CoordsIn(app, s, 6, 1)
		if !ok {
			t.Fatal("missing coords at pos 6")
		}
		pastEnd := core.Point{X: core.Points(endCoords.X + 40), Y: core.Points(endCoords.Y + endCoords.Height/2)}
		app.Post(func() { ref.v.pressDown(pastEnd, 1, core.Modifiers{}) })
		app.Settle()
		if !s.IsActive("bold", nil) {
			t.Fatal("press on caret dropped stored bold mark")
		}

		// Secondary click on the caret also keeps stored marks.
		app.Post(func() { ref.v.secondaryPress(pastEnd) })
		app.Settle()
		if !s.IsActive("bold", nil) {
			t.Fatal("secondary press on caret dropped stored bold mark")
		}

		app.Type("role:textbox", "Z")
		if got := s.Markdown(); got != "hello**Z**\n" {
			t.Fatalf("typed after press on caret = %q, want %q", got, "hello**Z**\n")
		}

		// Turning bold off and clicking on caret keeps explicit empty StoredMarks.
		app.Key("mod+b")
		app.Settle()
		endCoords, _ = CoordsIn(app, s, 7, 1)
		pastEnd = core.Point{X: core.Points(endCoords.X + 40), Y: core.Points(endCoords.Y + endCoords.Height/2)}
		app.Post(func() { ref.v.pressDown(pastEnd, 1, core.Modifiers{}) })
		app.Settle()
		app.Type("role:textbox", "q")
		if got := s.Markdown(); got != "hello**Z**q\n" {
			t.Fatalf("typed after press with cleared stored bold = %q, want %q", got, "hello**Z**q\n")
		}

		// Clicking a different position still clears stored marks.
		app.Key("mod+b")
		app.Settle()
		startCoords, _ := CoordsIn(app, s, 1, 1)
		app.Post(func() {
			ref.v.pressDown(core.Point{X: core.Points(startCoords.X), Y: core.Points(startCoords.Y + startCoords.Height/2)}, 1, core.Modifiers{})
		})
		app.Settle()
		if s.IsActive("bold", nil) {
			t.Fatal("press at a different position should clear stored marks")
		}
	})

	// Touch (iOS): tap on caret (opens edit menu) and long press on blank space at caret keep stored marks,
	// and pasting plain text after that tap keeps bold.
	t.Run("touch", func(t *testing.T) {
		s := testFullSession(t, "hello\n")
		var ref Ref
		app := nsgotest.Start(t, func(*core.Scope) core.Node {
			return View{Editor: s, Ref: &ref, AutoFocus: true, Style: core.Style{Width: core.Pt(400), Height: core.Pt(200)}}
		}, nsgotest.Environment(core.Environment{OS: core.OSIOS, Idiom: core.IdiomPhone}))
		app.Post(func() { s.Dispatch(s.State().Tr().SetSelection(SelectionAtEnd(s.State().Doc))) })
		app.Settle()

		app.Post(func() { s.RunNamed("toggleBold", nil) })
		app.Settle()

		endCoords, _ := CoordsIn(app, s, 6, 1)
		pastEnd := core.Point{X: core.Points(endCoords.X + 40), Y: core.Points(endCoords.Y + endCoords.Height/2)}
		app.Post(func() { ref.v.tap(pastEnd, pastEnd, core.Modifiers{}, 1) })
		app.Settle()
		if !s.IsActive("bold", nil) {
			t.Fatal("tap on caret dropped stored bold mark")
		}

		// Long press on blank space at the caret also preserves stored marks.
		app.Post(func() { ref.v.longPress(pastEnd, pastEnd) })
		app.Settle()
		if !s.IsActive("bold", nil) {
			t.Fatal("long press on blank space at caret dropped stored bold mark")
		}

		app.Post(func() { s.Paste("Pasted", "") })
		app.Settle()
		if got := s.Markdown(); got != "hello**Pasted**\n" {
			t.Fatalf("paste after tap on caret = %q, want %q", got, "hello**Pasted**\n")
		}
	})
}

func TestTableCellLineEndStaysInCell(t *testing.T) {
	s := testFullSession(t, "| left | right |\n| --- | --- |\n| c1 | c2 |\n")
	var ref Ref
	app := nsgotest.Start(t, func(*core.Scope) core.Node {
		return View{Editor: s, Ref: &ref, AutoFocus: true, Style: core.Style{Width: core.Pt(400), Height: core.Pt(200)}}
	}, nsgotest.Environment(core.Environment{OS: core.OSMacOS, Idiom: core.IdiomDesktop}))
	app.Settle()

	// Find paragraph "left" and put caret at its start.
	var leftStart, leftEnd int
	for _, b := range ref.v.textblocks {
		if b.nowNode.TextContent() == "left" {
			leftStart = b.pos + 1
			leftEnd = leftStart + b.nowNode.Content.Size
			break
		}
	}
	if leftStart == 0 {
		t.Fatal("missing left cell")
	}
	app.Post(func() { s.Dispatch(s.State().Tr().SetSelection(TextSelectionAt(s.State().Doc, leftStart, leftStart))) })
	app.Settle()

	app.Key("end")
	app.Settle()
	if got := s.State().Selection.Head(); got != leftEnd {
		t.Fatalf("End in left table cell landed at %d (%q), want %d", got, s.State().Selection.HeadPos().Parent().TextContent(), leftEnd)
	}
}

func TestMarkdownExclamationBeforeLinkRoundTrips(t *testing.T) {
	for _, md := range []string{
		"Wow\\![docs](/d)\n",
		"**Wow\\![docs](/d)**\n",
		"a\\\\\\![docs](/d)\n",
	} {
		s := testFullSession(t, md)
		if got := s.Markdown(); got != md {
			t.Errorf("round trip %q -> %q", md, got)
		}
		// Ensure it parsed as a link mark, never an image node.
		hasLink, hasImage := false, false
		s.State().Doc.Descendants(func(n *Node, _ int, _ *Node, _ int) bool {
			if n.Type.Name == "image" || n.Type.Name == "inlineImage" {
				hasImage = true
			}
			for _, m := range n.Marks {
				if m.Type.Name == "link" && m.Attrs["href"] == "/d" {
					hasLink = true
				}
			}
			return true
		})
		if !hasLink || hasImage {
			t.Errorf("%q: hasLink=%v hasImage=%v", md, hasLink, hasImage)
		}
	}

	// Programmatic doc with text ending in "!" followed by a link escapes the "!".
	s := testFullSession(t, "")
	sc := s.State().Schema
	linkMark := sc.Marks["link"].Create(Attrs{"href": "/d"})
	doc := sc.Node("doc", nil, sc.Node("paragraph", nil, sc.Text("Wow!"), sc.Text("docs", linkMark)))
	if got := WriteMarkdown(doc); got != "Wow\\![docs](/d)\n" {
		t.Fatalf("WriteMarkdown = %q, want %q", got, "Wow\\![docs](/d)\n")
	}
}

func TestMarkdownListItemsFollowSchema(t *testing.T) {
	// Default schema (`paragraph block*`): non-paragraph-first items fill a leading empty paragraph.
	defaultSchema := testFullSession(t, "").State().Schema
	for _, tc := range []struct {
		md       string
		secondTy string
	}{
		{"- > quoted\n", "blockquote"},
		{"- ```go\n  x := 1\n  ```\n", "codeBlock"},
		{"- - nested\n", "bulletList"},
		{"- # heading\n", "heading"},
		{"- ***\n", "horizontalRule"},
	} {
		doc, err := ParseMarkdown(defaultSchema, tc.md)
		if err != nil {
			t.Fatalf("ParseMarkdown(%q) error: %v", tc.md, err)
		}
		item := doc.Child(0).Child(0)
		if item.ChildCount() != 2 || item.Child(0).Type.Name != "paragraph" || item.Child(1).Type.Name != tc.secondTy {
			t.Fatalf("default schema %q: got %s, want [paragraph, %s]", tc.md, item, tc.secondTy)
		}
	}

	// Custom schema allowing `block+` directly in listItem keeps the first block as written.
	makeSchemaWithListItemContent := func(content string) *Schema {
		t.Helper()
		built, err := Build(StarterKit(StarterOptions{})...)
		if err != nil {
			t.Fatal(err)
		}
		spec := built.Schema.Spec
		spec.Nodes = slices.Clone(spec.Nodes)
		for i := range spec.Nodes {
			if spec.Nodes[i].Name == "listItem" {
				spec.Nodes[i].Content = content
			}
		}
		sc, err := NewSchema(spec)
		if err != nil {
			t.Fatal(err)
		}
		return sc
	}

	blockSchema := makeSchemaWithListItemContent("block+")
	for _, tc := range []struct {
		md      string
		firstTy string
	}{
		{"- > quoted\n", "blockquote"},
		{"- ```go\n  x := 1\n  ```\n", "codeBlock"},
		{"-\n", "paragraph"},
	} {
		doc, err := ParseMarkdown(blockSchema, tc.md)
		if err != nil {
			t.Fatalf("block+ schema ParseMarkdown(%q) error: %v", tc.md, err)
		}
		item := doc.Child(0).Child(0)
		if item.ChildCount() != 1 || item.Child(0).Type.Name != tc.firstTy {
			t.Fatalf("block+ schema %q: got %s, want single %s", tc.md, item, tc.firstTy)
		}
	}

	// Custom strict schema (`paragraph+`) rejects unfillable non-paragraph list items.
	strictSchema := makeSchemaWithListItemContent("paragraph+")
	if _, err := ParseMarkdown(strictSchema, "- > quoted\n"); err == nil {
		t.Fatal("strict paragraph+ schema accepted blockquote inside listItem, want error")
	}
	if _, err := ParseMarkdown(strictSchema, "- plain\n"); err != nil {
		t.Fatalf("strict paragraph+ schema rejected plain item: %v", err)
	}
}

// TestCoordsAtPosPicksASideOfASoftBreak asks for both places of a position
// on a soft line break, whichever of them the caret is at, and for the one
// place of the others.
func TestCoordsAtPosPicksASideOfASoftBreak(t *testing.T) {
	s := testFullSession(t, "aaaaabbbbb\n")
	var ref Ref
	app := nsgotest.Start(t, func(*core.Scope) core.Node {
		return View{Editor: s, Ref: &ref, AutoFocus: true,
			Styles: Styles{Nodes: map[string]core.Style{"paragraph": {Width: core.Pt(62), FontSize: 20}}},
			Style:  core.Style{Width: core.Pt(300), Height: core.Pt(300)}}
	}, nsgotest.Environment(core.Environment{OS: core.OSMacOS, Idiom: core.IdiomDesktop}))
	app.Post(func() { s.Dispatch(s.State().Tr().SetSelection(TextSelectionAt(s.State().Doc, 1, 1))) })
	app.Settle()
	for _, where := range []string{"at the start", "at the soft break"} {
		first, _ := CoordsIn(app, s, 5, 1)
		before, ok1 := CoordsIn(app, s, 6, -1)
		after, ok2 := CoordsIn(app, s, 6, 1)
		zero, _ := CoordsIn(app, s, 6, 0)
		if !ok1 || !ok2 || before.Y != first.Y || before.X <= first.X || after.Y <= first.Y || after.X >= first.X || zero != after {
			t.Fatalf("caret %s: before %+v, after %+v, zero %+v, inside line 1 %+v", where, before, after, zero, first)
		}
		pageBefore, _ := PageCoordsIn(app, s, 6, -1)
		pageAfter, _ := PageCoordsIn(app, s, 6, 1)
		if pageAfter.Y-pageBefore.Y != after.Y-before.Y || pageBefore.X-pageAfter.X != before.X-after.X {
			t.Fatalf("caret %s: page before %+v, after %+v", where, pageBefore, pageAfter)
		}
		if other, _ := CoordsIn(app, s, 5, -1); other != first {
			t.Fatalf("caret %s: inside a line %+v, want %+v", where, other, first)
		}
		app.Key("end")
		app.Settle()
	}
	if !ref.v.lineUpstream {
		t.Fatal("End left the soft break's line")
	}
}
