package richeditor

import (
	"math"
	"strings"
	"testing"

	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/nsgotest"
)

func TestCompositionPieces(t *testing.T) {
	t.Run("empty clauses fallback", func(t *testing.T) {
		got := compositionPieces("zhongwen", nil)
		if len(got) != 1 || got[0].text != "zhongwen" || !got[0].composition || got[0].hasClause {
			t.Fatalf("fallback pieces = %+v", got)
		}
	})

	t.Run("multi-clause split with gaps and UTF-16 surrogate pairs", func(t *testing.T) {
		// "😀ab中文" has UTF-16 length 2 + 1 + 1 + 1 + 1 = 6.
		clauses := []core.CompositionClause{
			{Range: core.TextRange{Start: 2, End: 4}, Underline: core.CompositionUnderlineSolid, Thick: true},
			{Range: core.TextRange{Start: 5, End: 6}, Underline: core.CompositionUnderlineDotted},
		}
		got := compositionPieces("😀ab中文", clauses)
		if len(got) != 4 {
			t.Fatalf("got %d pieces, want 4: %+v", len(got), got)
		}
		if got[0].text != "😀" || got[0].hasClause {
			t.Fatalf("piece 0 = %+v, want unstyled emoji gap", got[0])
		}
		if got[1].text != "ab" || !got[1].hasClause || !got[1].clause.Thick {
			t.Fatalf("piece 1 = %+v, want thick clause on 'ab'", got[1])
		}
		if got[2].text != "中" || got[2].hasClause {
			t.Fatalf("piece 2 = %+v, want unstyled gap '中'", got[2])
		}
		if got[3].text != "文" || !got[3].hasClause || got[3].clause.Underline != core.CompositionUnderlineDotted {
			t.Fatalf("piece 3 = %+v, want dotted clause on '文'", got[3])
		}
	})

	t.Run("out-of-range clauses fall back to full composition", func(t *testing.T) {
		got := compositionPieces("ni", []core.CompositionClause{
			{Range: core.TextRange{Start: 5, End: 9}, Thick: true},
		})
		if len(got) != 1 || got[0].text != "ni" || got[0].hasClause {
			t.Fatalf("out-of-range fallback = %+v", got)
		}
	})
}

func TestCompositionInnerCaretAndClauses(t *testing.T) {
	s, err := NewSession(SessionConfig{
		Extensions: StarterKit(StarterOptions{}),
		Markdown:   "ab",
	})
	if err != nil {
		t.Fatal(err)
	}
	var ref Ref
	app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
		return View{
			Editor:    s,
			Ref:       &ref,
			Label:     "Editor",
			AutoFocus: true,
			Styles: Styles{
				Composition: core.Style{TextDecoration: core.TextDecorationUnderline},
			},
			Style: core.Style{Width: core.Pt(400), Height: core.Pt(200)},
		}
	}, nsgotest.Size(400, 200))
	app.Settle()

	// Place caret at end of "ab" (pos 3).
	app.Post(func() {
		st := s.State()
		s.Dispatch(st.Tr().SetSelection(TextSelectionAt(st.Doc, 3, 3)))
	})
	app.Settle()

	clauses := []core.CompositionClause{
		{Range: core.TextRange{Start: 0, End: 5}, Underline: core.CompositionUnderlineSolid, Thick: true, LineColor: core.RGB(0x0066cc)},
		{Range: core.TextRange{Start: 5, End: 8}, Underline: core.CompositionUnderlineSolid},
	}

	// 1. Start composition with caret at end (8) and two distinct clauses.
	app.Post(func() {
		ref.v.setComposition("zhongwen", core.TextRange{Start: 8, End: 8}, true, clauses)
	})
	app.Settle()

	b := ref.v.textblockAt(3)
	if b == nil {
		t.Fatal("missing textblock at pos 3")
	}
	spans := ref.v.spans(b)
	// Expect 3 spans: "ab", "zhong" (thick 2pt), "wen" (thin 1pt).
	if len(spans) != 3 {
		t.Fatalf("got %d spans, want 3: %+v", len(spans), spans)
	}
	if spans[1].Content != "zhong" || spans[1].Style.TextDecoration != core.TextDecorationUnderline ||
		spans[1].Style.TextDecorationThickness != core.Pt(2) || spans[1].Style.TextDecorationColor != core.RGB(0x0066cc) {
		t.Fatalf("active clause span = %+v", spans[1])
	}
	if spans[2].Content != "wen" || spans[2].Style.TextDecoration != core.TextDecorationUnderline ||
		spans[2].Style.TextDecorationThickness != core.Pt(1) {
		t.Fatalf("inactive clause span = %+v", spans[2])
	}

	caretEnd := app.Find("id:rich-editor-caret").Bounds()
	sinkEnd := app.Find("role:textbox").Bounds()

	// 2. Move in-composition caret left to offset 5 (simulating Left x3).
	app.Post(func() {
		ref.v.setComposition("zhongwen", core.TextRange{Start: 5, End: 5}, true, clauses)
	})
	app.Settle()

	caretMid := app.Find("id:rich-editor-caret").Bounds()
	sinkMid := app.Find("role:textbox").Bounds()
	if !(caretMid.Origin.X < caretEnd.Origin.X) {
		t.Fatalf("caret at offset 5 (X=%v) did not move left of end (X=%v)", caretMid.Origin.X, caretEnd.Origin.X)
	}
	if sinkMid.Origin.X < caretMid.Origin.X-2 || sinkMid.Origin.X > caretMid.Origin.X+2 {
		t.Fatalf("sink X=%v did not follow caret X=%v", sinkMid.Origin.X, caretMid.Origin.X)
	}

	// 3. Move in-composition caret to offset 0 (start of marked text, distinct from unset).
	app.Post(func() {
		ref.v.setComposition("zhongwen", core.TextRange{Start: 0, End: 0}, true, clauses)
	})
	app.Settle()

	caretStart := app.Find("id:rich-editor-caret").Bounds()
	if !(caretStart.Origin.X < caretMid.Origin.X) {
		t.Fatalf("caret at offset 0 (X=%v) did not move left of offset 5 (X=%v)", caretStart.Origin.X, caretMid.Origin.X)
	}

	// 4. When HasSelection is false, caret defaults back to the end of the composition.
	app.Post(func() {
		ref.v.setComposition("zhongwen", core.TextRange{}, false, clauses)
	})
	app.Settle()

	caretUnset := app.Find("id:rich-editor-caret").Bounds()
	if caretUnset.Origin.X != caretEnd.Origin.X {
		t.Fatalf("unset inner selection caret X=%v, want end X=%v (sinkEnd=%v)", caretUnset.Origin.X, caretEnd.Origin.X, sinkEnd.Origin.X)
	}

	// 5. Updating only clauses (same text) rebuilds spans with new underline styles.
	revBefore := b.textRev.GetUntracked()
	switched := []core.CompositionClause{
		{Range: core.TextRange{Start: 0, End: 5}, Underline: core.CompositionUnderlineDotted},
		{Range: core.TextRange{Start: 5, End: 8}, Underline: core.CompositionUnderlineNone, Background: core.RGBA(0x0066cc, 0.2)},
	}
	app.Post(func() {
		ref.v.setComposition("zhongwen", core.TextRange{Start: 5, End: 5}, true, switched)
	})
	app.Settle()
	if b.textRev.GetUntracked() <= revBefore {
		t.Fatal("clause-only update did not rebuild textblock spans")
	}
	spans = ref.v.spans(b)
	if len(spans) != 3 {
		t.Fatalf("switched spans count = %d, want 3", len(spans))
	}
	if spans[1].Style.TextDecorationStyle != core.DecorationDotted || spans[1].Style.TextDecorationThickness != core.Pt(1) {
		t.Fatalf("dotted clause span = %+v", spans[1])
	}
	if spans[2].Style.TextDecoration != core.TextDecorationNone || spans[2].Style.Background != core.RGBA(0x0066cc, 0.2) {
		t.Fatalf("none-underline clause span = %+v", spans[2])
	}

	// 6. Reconcile detects clause-only updates even when composition text is unchanged.
	app.Post(func() {
		ref.v.compClauses = clauses
		ref.v.sync(s.State())
	})
	app.Settle()
	spans = ref.v.spans(b)
	if len(spans) != 3 || spans[1].Style.TextDecorationThickness != core.Pt(2) || spans[2].Style.TextDecorationThickness != core.Pt(1) {
		t.Fatalf("spans after reconcile clause update = %+v", spans)
	}

	// 7. endCompositionForApp clears inner selection and clauses cleanly.
	app.Post(func() {
		ref.v.endCompositionForApp()
	})
	app.Settle()
	if ref.v.compHasSel || len(ref.v.compClauses) != 0 {
		t.Fatalf("after endCompositionForApp: hasSel=%v clauses=%+v", ref.v.compHasSel, ref.v.compClauses)
	}

	// 8. Ending composition via setComposition clears state and restores plain spans.
	app.Post(func() {
		ref.v.setComposition("zhongwen", core.TextRange{Start: 4, End: 4}, true, clauses)
		ref.v.setComposition("", core.TextRange{}, false, nil)
	})
	app.Settle()
	if ref.v.compHasSel || len(ref.v.compClauses) != 0 {
		t.Fatalf("after ending composition: hasSel=%v clauses=%+v", ref.v.compHasSel, ref.v.compClauses)
	}
	spans = ref.v.spans(b)
	if len(spans) != 1 || spans[0].Content != "ab" {
		t.Fatalf("spans after composition end = %+v", spans)
	}
}

// composedEditor is an editor of n one-line paragraphs, 20 points a line, and
// what composes at its caret.
func composedEditor(t *testing.T, n int, style func() core.Style) (*Session, *Ref, View) {
	t.Helper()
	s, err := NewSession(SessionConfig{Extensions: StarterKit(StarterOptions{}), Markdown: strings.Repeat("Row\n\n", n)})
	if err != nil {
		t.Fatal(err)
	}
	ref := new(Ref)
	return s, ref, View{Editor: s, Ref: ref, TestID: "rich", AutoFocus: true, StyleFunc: style,
		Styles: Styles{Nodes: map[string]core.Style{"paragraph": {FontSize: 14, LineHeight: 20}}}}
}

// TestComposingKeepsTheInnerCaretInView composes several lines of text and
// moves the input method's own caret in it, as its arrow keys do.
func TestComposingKeepsTheInnerCaretInView(t *testing.T) {
	long := strings.TrimSpace(strings.Repeat("zhongwen ", 60))
	for _, c := range []struct {
		name, box string
		style     core.Style
		node      func(core.Node) core.Node
	}{
		{"capped", "id:rich", core.Style{Width: core.Pt(300), MaxHeight: core.Pt(60)}, func(n core.Node) core.Node { return n }},
		{"in a page", "id:page", core.Style{}, func(n core.Node) core.Node {
			pad := core.View{Style: core.Style{Height: core.Pt(60)}}
			return core.Scroll{TestID: "page", Style: core.Style{Width: core.Pt(300), Height: core.Pt(120)}, Children: []core.Node{pad, n, pad}}
		}},
	} {
		t.Run(c.name, func(t *testing.T) {
			s, ref, view := composedEditor(t, 2, func() core.Style { return c.style })
			app := nsgotest.Start(t, func(*core.Scope) core.Node {
				return core.View{Style: core.Style{AlignItems: core.AlignStart}, Children: []core.Node{c.node(view)}}
			}, nsgotest.Size(400, 400))
			app.Settle()
			app.Post(func() {
				end := s.State().Doc.Content.Size - 1
				s.Dispatch(s.State().Tr().SetSelection(TextSelectionAt(s.State().Doc, end, end)).ScrollIntoView())
			})
			app.Settle()
			compose := func(text string, at int, clauses ...core.CompositionClause) {
				app.Post(func() { ref.v.setComposition(text, core.TextRange{Start: at, End: at}, true, clauses) })
				app.Settle()
			}
			inView := func(when string) core.Bounds {
				t.Helper()
				box, caret := app.FindMounted(c.box).Bounds(), app.FindMounted("id:rich-editor-caret").Bounds()
				if caret.Origin.Y < box.Origin.Y || caret.Origin.Y+caret.Size.Height > box.Origin.Y+box.Size.Height {
					t.Fatalf("%s: the caret %v is outside %v", when, caret, box)
				}
				if sink := app.FindMounted("role:textbox").Bounds(); math.Abs(float64(sink.Origin.Y-caret.Origin.Y)) > 1 || math.Abs(float64(sink.Origin.X-caret.Origin.X)) > 1 {
					t.Fatalf("%s: the sink is at %v, the caret at %v", when, sink.Origin, caret.Origin)
				}
				return caret
			}
			before := app.FindMounted("id:rich-editor-content").Bounds().Size.Height
			compose(long, len(long))
			inView("at the composition's end")
			tall := app.FindMounted("id:rich-editor-content").Bounds().Size.Height
			if tall < before+120 {
				t.Fatalf("the composition's lines took the content from %v to %v", before, tall)
			}
			if h := app.FindMounted("id:rich").Bounds().Size.Height; c.style.MaxHeight == (core.Length{}) && h != tall {
				t.Fatalf("the editor is %v tall, its content %v", h, tall)
			}
			compose(long, 0)
			inView("at the composition's start")
			compose(long, len(long)/2)
			inView("in the composition's middle")

			// The user looks elsewhere: only a caret that moves comes back.
			scroll := "id:rich-editor-scroll"
			if c.box == "id:page" {
				scroll = "id:page"
			}
			app.ScrollTo(scroll, core.Point{})
			app.Settle()
			compose(long, len(long)/2, core.CompositionClause{Range: core.TextRange{End: len(long)}, Thick: true})
			if at := app.FindMounted(scroll).Offset.Y; at != 0 {
				t.Fatalf("restyled clauses scrolled to %v", at)
			}
			compose(long, len(long)/2+1)
			inView("moved after a scroll")

			compose("", 0)
			inView("cancelled")
			if h := app.FindMounted("id:rich-editor-content").Bounds().Size.Height; h != before {
				t.Fatalf("cancelled, the content is %v tall, want %v", h, before)
			}
		})
	}
}

func TestShorterBoxKeepsTheInnerCaretInView(t *testing.T) {
	var height *core.Signal[core.Points]
	s, ref, view := composedEditor(t, 1, func() core.Style { return core.Style{Width: core.Pt(300), Height: core.Pt(height.Get())} })
	app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
		height = core.NewSignal(cx, core.Points(400))
		return view
	}, nsgotest.Size(400, 400))
	app.Settle()
	long := strings.TrimSpace(strings.Repeat("zhongwen ", 60))
	at := len(long) / 2
	app.Post(func() {
		s.Dispatch(s.State().Tr().SetSelection(TextSelectionAt(s.State().Doc, 1, 1)))
		ref.v.setComposition(long, core.TextRange{Start: at, End: at}, true, nil)
	})
	app.Settle()
	caret := app.FindMounted("id:rich-editor-caret").Bounds()
	if caret.Origin.Y < 80 {
		t.Fatalf("the inner caret %v is not low enough to be covered", caret)
	}
	app.Post(func() { height.Set(60) })
	app.Settle()
	caret = app.FindMounted("id:rich-editor-caret").Bounds()
	if caret.Origin.Y < 0 || caret.Origin.Y+caret.Size.Height > 60 {
		t.Fatalf("the inner caret %v is outside the shorter box", caret)
	}
}

func TestCompositionReplacesMarkedRange(t *testing.T) {
	for _, tc := range []struct {
		name, prefix, old, suffix, commit string
	}{
		{"reconvert", "前缀", "字", "", "词"},
		{"drop", "前缀", "字", "", ""},
		{"surrogate pair", "😀", "🙂", "尾", "好"},
		{"repeated", "文", "文", "文", "文字"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			original := tc.prefix + tc.old + tc.suffix
			s, err := NewSession(SessionConfig{Extensions: StarterKit(StarterOptions{}), Markdown: original})
			if err != nil {
				t.Fatal(err)
			}
			var comp core.Composition
			var ref Ref
			app := nsgotest.Start(t, func(*core.Scope) core.Node {
				return View{Editor: s, Ref: &ref, AutoFocus: true, Style: core.Style{Width: core.Pt(400), Height: core.Pt(120)},
					OnCompositionChange: func(c core.Composition) { comp = c }}
			}, nsgotest.Environment(core.Environment{OS: core.OSMacOS, Idiom: core.IdiomDesktop}))
			r := core.TextRange{Start: utf16Len(tc.prefix), End: utf16Len(tc.prefix + tc.old)}
			app.Post(func() {
				st := s.State()
				s.Dispatch(st.Tr().SetSelection(TextSelectionAt(st.Doc, 1+r.End, 1+r.End)))
			})
			app.Settle()
			id := app.Find("role:textbox").ID
			before := s.State()
			change := func(count uint32, text string) {
				app.Report(nsgotest.Event{ID: id, Kind: nsgotest.EventChangeText, Count: count, Text: tc.prefix + text + tc.suffix})
			}
			var caretX core.Points
			for i, marked := range []string{"w", "we"} {
				app.Report(nsgotest.Event{ID: id, Kind: nsgotest.EventCompositionChange, Text: marked, CompositionReplacement: r,
					HasCompositionSelection: true, CompositionSelection: core.TextRange{Start: 1, End: 1}})
				change(uint32(i+1), marked)
				if got := strings.Join(app.Texts(), ""); got != tc.prefix+marked+tc.suffix || s.State() != before {
					t.Fatalf("preedit %q, document %q", got, s.Text())
				}
				if comp.Replacement == nil || *comp.Replacement != r {
					t.Fatalf("replacement %v, want %v", comp.Replacement, r)
				}
				*comp.Replacement = core.TextRange{}
				x := app.Find("id:rich-editor-caret").Bounds().Origin.X
				if i == 0 {
					caretX = x
				} else if x != caretX {
					t.Fatalf("fixed inner caret moved from %v to %v", caretX, x)
				}
				b := ref.v.textblockAt(1)
				if b.textOf(r.End) != r.Start+len(marked) || b.docOf(r.Start+len(marked)) != r.End {
					t.Fatal("replacement end does not map to the suffix")
				}
			}
			change(3, tc.commit)
			app.Report(nsgotest.Event{ID: id, Kind: nsgotest.EventCompositionChange, Finished: true})
			want := tc.prefix + tc.commit + tc.suffix
			if comp.Composing || comp.Replacement != nil || s.Text() != want || s.State().Selection.Head() != 1+utf16Len(tc.prefix+tc.commit) {
				t.Fatalf("commit %q at %d, composition %+v", s.Text(), s.State().Selection.Head(), comp)
			}
			app.Post(func() {
				if !s.Run(Undo) || !s.State().Doc.Eq(before.Doc) || !s.State().Selection.Eq(before.Selection) {
					t.Error("undo did not restore original text and caret")
				}
				if !s.Run(Redo) || s.Text() != want {
					t.Error("redo did not restore commit")
				}
			})
			app.Settle()
			app.Compose("role:textbox", "x")
			if comp.Replacement != nil || strings.Join(app.Texts(), "") != tc.prefix+tc.commit+"x"+tc.suffix {
				t.Fatal("next composition reused replacement")
			}
		})
	}
}

func TestCompositionReplacesAcrossMarksInSinkWindow(t *testing.T) {
	s, err := NewSession(SessionConfig{Extensions: StarterKit(StarterOptions{}), Markdown: "one\n\n😀**甲乙**丙丁"})
	if err != nil {
		t.Fatal(err)
	}
	app := nsgotest.Start(t, func(*core.Scope) core.Node {
		return View{Editor: s, AutoFocus: true, Style: core.Style{Width: core.Pt(400), Height: core.Pt(120)}}
	})
	app.Post(func() {
		st := s.State()
		s.Dispatch(st.Tr().SetSelection(SelectionAtEnd(st.Doc)))
	})
	app.Settle()
	id := app.Find("role:textbox").ID
	before := s.State()
	// The previous paragraph and separator occupy four field units.
	app.Report(nsgotest.Event{ID: id, Kind: nsgotest.EventCompositionChange, Text: "bing", CompositionReplacement: core.TextRange{Start: 7, End: 9},
		Clauses: []core.CompositionClause{{Range: core.TextRange{End: 2}, Thick: true}}})
	if got := strings.Join(app.Texts(), ""); got != "one😀甲bing丁" {
		t.Fatalf("visible preedit %q", got)
	}
	app.Report(nsgotest.Event{ID: id, Kind: nsgotest.EventChangeText, Count: 1, Text: "one" + sinkBreak + "😀甲冰丁"})
	app.Report(nsgotest.Event{ID: id, Kind: nsgotest.EventCompositionChange, Finished: true})
	if s.Text() != "one\n\n😀甲冰丁" || s.State().Selection.Head() != SelectionAtEnd(s.State().Doc).Head()-1 {
		t.Fatalf("commit %q at %d", s.Text(), s.State().Selection.Head())
	}
	app.Post(func() {
		if !s.Run(Undo) || !s.State().Doc.Eq(before.Doc) || !s.State().Selection.Eq(before.Selection) {
			t.Error("undo did not restore the marks and caret")
		}
	})
	app.Settle()
}

func TestCompositionReplacementSurvivesSelectionMove(t *testing.T) {
	for _, tc := range []struct {
		name, end           string
		remote, updateState bool
	}{
		{"click and commit", "订", false, false},
		{"click and clear", "", false, false},
		{"click then edit earlier paragraph", "订", true, false},
		{"click then update state", "订", true, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			prefix, window := "", ""
			if tc.remote {
				prefix, window = "one\n\n", "one"+sinkBreak
			}
			s, err := NewSession(SessionConfig{Extensions: StarterKit(StarterOptions{}), Markdown: prefix + "甲乙丙丁"})
			if err != nil {
				t.Fatal(err)
			}
			app := nsgotest.Start(t, func(*core.Scope) core.Node {
				return View{Editor: s, AutoFocus: true, Style: core.Style{Width: core.Pt(400), Height: core.Pt(120)}}
			}, nsgotest.Environment(core.Environment{OS: core.OSMacOS, Idiom: core.IdiomDesktop, Pointer: core.PointerFine}))
			app.Post(func() { s.Dispatch(s.State().Tr().SetSelection(SelectionAtEnd(s.State().Doc))) })
			app.Settle()
			id := app.Find("role:textbox").ID
			offset := utf16Len(window) + 3
			r := core.TextRange{Start: offset, End: offset + 1}
			app.Report(nsgotest.Event{ID: id, Kind: nsgotest.EventCompositionChange, Text: "ding", CompositionReplacement: r})
			app.Report(nsgotest.Event{ID: id, Kind: nsgotest.EventChangeText, Count: 1, Text: window + "甲乙丙ding"})
			pos := s.State().Selection.Head() - 2
			c, ok := s.CoordsAtPos(pos, 1)
			if !ok {
				t.Fatal("missing click position")
			}
			app.PressAt("id:rich-editor-content", core.Point{X: core.Points(c.X), Y: core.Points(c.Y + c.Height/2)})
			if s.State().Selection.Head() != pos {
				t.Fatal("click did not move the caret")
			}
			if tc.remote {
				app.Post(func() {
					tr := s.State().Tr().InsertText("!", 1, 1)
					tr.Origin = OriginRemote
					if tc.updateState {
						next, err := s.State().Apply(tr)
						if err != nil {
							t.Error(err)
							return
						}
						s.UpdateState(next)
					} else {
						s.Dispatch(tr)
					}
				})
				app.Settle()
				prefix = "!" + prefix
			}
			if got := strings.Join(app.Texts(), ""); got != strings.ReplaceAll(prefix, "\n", "")+"甲乙丙ding" {
				t.Errorf("preedit moved: %q", got)
			}
			if tc.updateState {
				// The marked block still owns the next update after a selection
				// moves into another paragraph without a pointer event.
				app.Post(func() {
					st := s.State()
					s.Dispatch(st.Tr().SetSelection(TextSelectionAt(st.Doc, 1, 3)))
				})
				app.Settle()
				app.Report(nsgotest.Event{ID: id, Kind: nsgotest.EventCompositionChange, Text: "din", CompositionReplacement: r})
				app.Report(nsgotest.Event{ID: id, Kind: nsgotest.EventChangeText, Count: 2, Text: window + "甲乙丙din"})
				if got := strings.Join(app.Texts(), ""); got != "!one甲乙丙din" {
					t.Errorf("updated preedit moved: %q", got)
				}
			}
			before := s.State()
			app.Report(nsgotest.Event{ID: id, Kind: nsgotest.EventChangeText, Count: 3, Text: window + "甲乙丙" + tc.end})
			app.Report(nsgotest.Event{ID: id, Kind: nsgotest.EventCompositionChange, Finished: true})
			want := prefix + "甲乙丙" + tc.end
			if got := s.Text(); got != want {
				t.Errorf("ended with %q, want %q", got, want)
			}
			app.Post(func() {
				if !s.Run(Undo) || !s.State().Doc.Eq(before.Doc) || !s.State().Selection.Eq(before.Selection) {
					t.Error("undo did not restore the text and moved caret")
				}
				if !s.Run(Redo) || s.Text() != want {
					t.Error("redo changed the wrong text")
				}
			})
			app.Settle()
		})
	}
}

func TestCompositionReplacementInPastedCells(t *testing.T) {
	for _, tc := range []struct {
		name, final       string
		mapped, overwrite bool
	}{
		{"paste then late commit", "订", false, false},
		{"paste then late clear", "", false, false},
		{"overwrite then late commit", "订", false, true},
		{"overwrite then late clear", "", false, true},
		{"mapped edit in second cell", "订", true, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			doc := abcd(tableSchema(t))
			s := tableSession(t, doc, cells(doc, 0, 0, 0, 1))
			s.Paste("丁", "")
			doc = s.State().Doc
			first, second := cellPos(doc, 0, 0)+2, cellPos(doc, 0, 1)+2
			if doc.Resolve(first).Parent() != doc.Resolve(second).Parent() {
				t.Fatal("paste did not share the paragraph between cells")
			}
			s.Dispatch(s.State().Tr().SetSelection(TextSelectionAt(doc, first+1, first+1)))
			if !tc.mapped {
				s.DispatchTransaction = func(tr *Transaction) {
					next, err := s.State().Apply(tr)
					if err != nil {
						t.Error(err)
						return
					}
					s.UpdateState(next)
				}
			}
			var active bool
			app := nsgotest.Start(t, func(*core.Scope) core.Node {
				return View{Editor: s, AutoFocus: true, Style: core.Style{Width: core.Pt(640), Height: core.Pt(360)},
					OnCompositionChange: func(c core.Composition) { active = c.Composing }}
			}, nsgotest.Environment(core.Environment{OS: core.OSMacOS, Idiom: core.IdiomDesktop}))
			app.Settle()
			id := app.Find("role:textbox").ID
			app.Report(nsgotest.Event{ID: id, Kind: nsgotest.EventCompositionChange, Text: "ding", CompositionReplacement: core.TextRange{End: 1}})
			app.Report(nsgotest.Event{ID: id, Kind: nsgotest.EventChangeText, Count: 1, Text: "ding" + sinkBreak + "丁"})
			if !active || !strings.HasPrefix(strings.Join(app.Texts(), ""), "ding丁") {
				t.Fatal("expected preedit in the first cell")
			}
			var visible string
			var want []string
			switch {
			case tc.mapped:
				app.Post(func() { s.Dispatch(s.State().Tr().InsertText("新", second, second+1)) })
				visible, want = "ding新", []string{"订", "新", "c"}
			case tc.overwrite:
				app.Post(func() { s.Dispatch(s.State().Tr().InsertText("新", first, first+1)) })
				visible, want = "新丁", []string{"新", "丁", "c"}
			default:
				app.Paste("role:textbox", core.PasteEvent{Text: "新"})
				visible, want = "丁新丁", []string{"丁新", "丁", "c"}
			}
			app.Settle()
			if active != tc.mapped || !strings.HasPrefix(strings.Join(app.Texts(), ""), visible) {
				t.Errorf("after edit: composing=%v, visible=%v", active, app.Texts())
			}
			app.Report(nsgotest.Event{ID: id, Kind: nsgotest.EventChangeText, Count: 2, Text: tc.final + sinkBreak + "丁"})
			app.Report(nsgotest.Event{ID: id, Kind: nsgotest.EventCompositionChange, Finished: true})
			wantGrid(t, s.State(), want, []string{"d", "e", "f"}, []string{"g", "h", "i"})
		})
	}
}

func TestViewOnCompositionChange(t *testing.T) {
	t.Run("start update offset-zero commit and doc ordering", func(t *testing.T) {
		s, err := NewSession(SessionConfig{Extensions: StarterKit(StarterOptions{})})
		if err != nil {
			t.Fatal(err)
		}
		type record struct {
			comp    core.Composition
			docText string
		}
		var got []record
		app := nsgotest.Start(t, func(*core.Scope) core.Node {
			return View{
				Editor:    s,
				TestID:    "rich",
				AutoFocus: true,
				OnCompositionChange: func(c core.Composition) {
					got = append(got, record{comp: c, docText: s.State().Doc.TextContent()})
				},
				Style: core.Style{Width: core.Pt(400), Height: core.Pt(120)},
			}
		}, nsgotest.Size(400, 200))
		app.Settle()

		sink := app.Find("role:textbox")
		clauses := []core.CompositionClause{
			{Range: core.TextRange{Start: 0, End: 5}, Underline: core.CompositionUnderlineSolid, Thick: true},
			{Range: core.TextRange{Start: 5, End: 8}, Underline: core.CompositionUnderlineSolid},
		}
		app.Report(nsgotest.Event{
			Kind:                    nsgotest.EventCompositionChange,
			ID:                      sink.ID,
			Text:                    "zhongwen",
			CompositionSelection:    core.TextRange{Start: 8, End: 8},
			HasCompositionSelection: true,
			Clauses:                 clauses,
		})
		app.Report(nsgotest.Event{
			Kind:                    nsgotest.EventCompositionChange,
			ID:                      sink.ID,
			Text:                    "zhongwen",
			CompositionSelection:    core.TextRange{Start: 0, End: 0},
			HasCompositionSelection: true,
			Clauses:                 clauses,
		})
		app.Type("role:textbox", "中文")
		app.Report(nsgotest.Event{
			Kind:     nsgotest.EventCompositionChange,
			ID:       sink.ID,
			Finished: true,
		})
		// Duplicate finished event when idle must not fire again.
		app.Report(nsgotest.Event{
			Kind:     nsgotest.EventCompositionChange,
			ID:       sink.ID,
			Finished: true,
		})

		if len(got) != 3 {
			t.Fatalf("got %d composition callbacks, want 3: %+v", len(got), got)
		}
		if !got[0].comp.Composing || got[0].comp.Text != "zhongwen" || !got[0].comp.HasSelection || got[0].comp.Selection != (core.TextRange{Start: 8, End: 8}) || len(got[0].comp.Clauses) != 2 {
			t.Fatalf("start callback = %+v", got[0])
		}
		if !got[1].comp.Composing || got[1].comp.Text != "zhongwen" || !got[1].comp.HasSelection || got[1].comp.Selection != (core.TextRange{Start: 0, End: 0}) {
			t.Fatalf("offset-0 callback = %+v", got[1])
		}
		if got[2].comp.Composing || got[2].comp.Text != "" || got[2].docText != "中文" {
			t.Fatalf("commit callback = %+v, want Composing=false with committed docText", got[2])
		}
	})

	t.Run("selection replacement cancel app reset blur unmount and reentry", func(t *testing.T) {
		s, err := NewSession(SessionConfig{Extensions: StarterKit(StarterOptions{}), Markdown: "hello world"})
		if err != nil {
			t.Fatal(err)
		}
		var (
			ref          Ref
			mounted      *core.Signal[bool]
			reenterReset bool
			events       []core.Composition
			docOnStart   string
		)
		app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
			mounted = core.NewSignal(cx, true)
			return core.Show{
				When: mounted.Get,
				Then: func(*core.Scope) core.Node {
					return View{
						Editor:    s,
						Ref:       &ref,
						TestID:    "rich",
						AutoFocus: true,
						OnCompositionChange: func(c core.Composition) {
							events = append(events, c)
							if c.Composing && docOnStart == "" {
								docOnStart = s.State().Doc.TextContent()
							}
							if reenterReset && c.Composing {
								reenterReset = false
								s.SetContent(s.State().Schema.TopNode.Create(nil, FragmentFrom(s.State().Schema.Nodes["paragraph"].Create(nil, nil, nil)), nil))
							}
						},
						Style: core.Style{Width: core.Pt(400), Height: core.Pt(120)},
					}
				},
			}
		}, nsgotest.Size(400, 200))
		app.Settle()

		// 1. Selection replacement + cancel.
		app.Post(func() { s.Run(SelectAll) })
		app.Settle()
		app.Compose("role:textbox", "ni")
		app.Compose("role:textbox", "")
		if len(events) != 2 || !events[0].Composing || events[0].Text != "ni" || events[1].Composing {
			t.Fatalf("selection replace + cancel events = %+v", events)
		}
		if docOnStart != "" {
			t.Fatalf("doc during start callback = %q, want empty after selection deletion", docOnStart)
		}

		// 2. App-triggered doc change (SetContent and empty-to-empty UpdateState) ends composition once;
		// late platform finish does not duplicate.
		events = nil
		app.Post(func() {
			st := s.State()
			s.Dispatch(st.Tr().InsertText("abc", 1, 1))
		})
		app.Settle()
		app.Compose("role:textbox", "zhong")
		app.Post(func() {
			s.SetContent(s.State().Schema.TopNode.Create(nil, FragmentFrom(s.State().Schema.Nodes["paragraph"].Create(nil, nil, nil)), nil))
		})
		app.Settle()
		app.Compose("role:textbox", "")
		if len(events) != 2 || !events[0].Composing || events[1].Composing {
			t.Fatalf("app reset events = %+v, want [start, end]", events)
		}

		events = nil
		app.Compose("role:textbox", "emptyreset")
		app.Post(func() {
			st := s.State()
			doc := st.Schema.TopNode.Create(nil, FragmentFrom(st.Schema.Nodes["paragraph"].Create(nil, nil, nil)), nil)
			fresh, err := NewState(StateConfig{Schema: st.Schema, Doc: doc, Selection: SelectionAtEnd(doc), Plugins: st.Plugins})
			if err != nil {
				t.Error(err)
				return
			}
			s.UpdateState(fresh)
		})
		app.Settle()
		if len(events) != 2 || !events[0].Composing || events[1].Composing {
			t.Fatalf("empty-to-empty UpdateState events = %+v, want [start, end]", events)
		}

		// 3. Direct blur without EventCompositionChange(Finished) notifies end once, and late finish does not duplicate.
		events = nil
		sink := app.Find("role:textbox")
		app.Compose("role:textbox", "blur")
		app.Report(nsgotest.Event{Kind: nsgotest.EventBlur, ID: sink.ID})
		app.Report(nsgotest.Event{Kind: nsgotest.EventCompositionChange, ID: sink.ID, Finished: true})
		if len(events) != 2 || !events[0].Composing || events[1].Composing {
			t.Fatalf("direct blur events = %+v, want [start, end]", events)
		}

		// 4. Re-entrant doc replacement inside start callback ends cleanly without recursion.
		events = nil
		app.Post(func() {
			ref.Focus()
			st := s.State()
			s.Dispatch(st.Tr().InsertText("xy", 1, 1))
		})
		app.Settle()
		reenterReset = true
		app.Compose("role:textbox", "re")
		if len(events) != 2 || !events[0].Composing || events[1].Composing {
			t.Fatalf("reentrant reset events = %+v, want [start, end]", events)
		}

		// 5. Unmount mid-composition notifies end once.
		events = nil
		app.Compose("role:textbox", "unmount")
		app.Post(func() { mounted.Set(false) })
		app.Settle()
		if len(events) != 2 || !events[0].Composing || events[1].Composing {
			t.Fatalf("unmount events = %+v, want [start, end]", events)
		}
	})
}
