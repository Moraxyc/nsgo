package base

import (
	"strings"
	"testing"

	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/nsgotest"
)

func TestTokenDocOperations(t *testing.T) {
	fileTok := InlineToken{ID: "f1", Label: "main.go", Kind: "file"}

	var doc tokenDoc
	doc.setDraft(TokenDraft{Runs: []TokenRun{
		{Text: "😀"},
		{Token: &fileTok},
		{Text: "ok"},
	}})
	if got := doc.len(); got != 5 { // 2 (emoji) + 1 (token) + 2 ("ok")
		t.Fatalf("doc.len() = %d, want 5", got)
	}
	if got := doc.accessibleText(); got != "😀main.go, fileok" {
		t.Fatalf("accessibleText = %q", got)
	}
	if got := doc.nextPos(0); got != 2 {
		t.Fatalf("nextPos(0) over emoji = %d, want 2", got)
	}
	if got := doc.nextPos(2); got != 3 {
		t.Fatalf("nextPos(2) over token = %d, want 3", got)
	}
	if got := doc.prevPos(3); got != 2 {
		t.Fatalf("prevPos(3) over token = %d, want 2", got)
	}
	if got := doc.prevPos(2); got != 0 {
		t.Fatalf("prevPos(2) over emoji = %d, want 0", got)
	}
	if got := doc.sliceText(0, 5); got != "😀main.gook" {
		t.Fatalf("sliceText = %q", got)
	}
	if got := doc.sliceText(2, 3); got != "main.go" {
		t.Fatalf("sliceText(token) = %q", got)
	}
	caret := doc.replace(2, 2, TokenRun{Text: " "})
	if caret != 3 || doc.draft().Text() != "😀 main.gook" {
		t.Fatalf("after insert before token: caret=%d text=%q", caret, doc.draft().Text())
	}
	caret = doc.replace(3, 4)
	if caret != 3 || doc.draft().Text() != "😀 ok" || len(doc.draft().Tokens()) != 0 {
		t.Fatalf("after deleting token: caret=%d draft=%+v", caret, doc.draft())
	}
}

func TestTokenInputLongDictationNeverResetsSink(t *testing.T) {
	var ed *tokenInput
	var draft *core.Signal[TokenDraft]
	app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
		draft = core.NewSignalFunc(cx, TokenDraft{}, TokenDraft.Equal)
		ed = newTokenInput(cx, TokenInput{
			Value:    draft.Get,
			OnChange: draft.Set,
			Label:    "Message",
			TestID:   "tok",
		})
		return ed.view()
	}, nsgotest.Size(600, 300), nsgotest.Environment(core.Environment{OS: core.OSIOS, Idiom: core.IdiomPhone, Locale: "en-US"}))

	app.Focus("id:tok")
	// Count programmatic sink resets by watching sink signal changes outside
	// user-driven sinkChanged calls.
	longASCII := strings.Repeat("dictated ", 36) // 324 bytes (> 256)
	var prevLen int
	for i := 0; i < len(longASCII); i += 18 {
		chunk := longASCII[i:min(i+18, len(longASCII))]
		app.Type("id:tok", chunk)
		sinkText := app.Find("id:tok").Text
		if len(sinkText) <= prevLen {
			t.Fatalf("sink was reset mid-stream at byte %d: len=%d <= prev=%d", i, len(sinkText), prevLen)
		}
		prevLen = len(sinkText)
	}
	if got := draft.GetUntracked().Text(); got != longASCII {
		t.Fatalf("draft len=%d, want %d", len(got), len(longASCII))
	}
	if got := app.Find("id:tok").Text; got != longASCII {
		t.Fatalf("sink text len=%d, want %d (must stay mirrored without reset)", len(got), len(longASCII))
	}
	if ed.typed != longASCII || ed.sinkText != longASCII {
		t.Fatalf("internal sink mirror drifted: typed=%d sinkText=%d", len(ed.typed), len(ed.sinkText))
	}

	// Arrow navigation within the same text run preserves the sink text.
	app.Key("left")
	if got := app.Find("id:tok").Text; got != longASCII {
		t.Fatalf("arrow key within text run cleared sink: len=%d, want %d", len(got), len(longASCII))
	}
}

func TestTokenInputNativeCaretMoveAndBackspaceGating(t *testing.T) {
	fileTok := InlineToken{ID: "f1", Label: "main.go", Kind: "file"}
	var draft *core.Signal[TokenDraft]
	var sel core.TextRange
	app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
		draft = core.NewSignalFunc(cx, TokenDraft{Runs: []TokenRun{
			{Text: "Review "},
			{Token: &fileTok},
			{Text: " please"},
		}}, TokenDraft.Equal)
		return TokenInput{
			Value:             draft.Get,
			OnChange:          draft.Set,
			OnSelectionChange: func(r core.TextRange) { sel = r },
			Label:             "Message",
			TestID:            "tok",
		}
	}, nsgotest.Size(600, 300), nsgotest.Environment(core.Environment{OS: core.OSIOS, Idiom: core.IdiomPhone, Locale: "en-US"}))

	// Accessible value exposes the full draft even before focus.
	if got := app.Find("id:tok").Props.Value.Text; got != "Review main.go, file please" {
		t.Fatalf("unfocused accessible value = %q, want %q", got, "Review main.go, file please")
	}

	app.Focus("id:tok")
	// Caret starts at end of " please" (doc offset 15, sink offset 7).
	if got := app.Find("id:tok").Text; got != " please" {
		t.Fatalf("focused sink text = %q, want %q", got, " please")
	}

	// Native caret move inside " please" (offset 1 -> doc offset 9) moves document caret.
	app.Select("id:tok", 1, 1)
	if sel != (core.TextRange{Start: 9, End: 9}) {
		t.Fatalf("document selection after native caret move = %v, want 9..9", sel)
	}
	app.Type("id:tok", "now ")
	if got := draft.GetUntracked().Text(); got != "Review main.go now please" {
		t.Fatalf("draft after typing at moved caret = %q, want %q", got, "Review main.go now please")
	}

	// Backspace at sink start (immediately after [main.go]) during active IME
	// composition must NOT be forwarded to the document to delete the token.
	app.Select("id:tok", 0, 0)
	if sel != (core.TextRange{Start: 8, End: 8}) {
		t.Fatalf("selection at start of trailing run = %v, want 8..8", sel)
	}
	beforeComp := draft.GetUntracked()
	app.Compose("id:tok", "ni")
	app.KeyPress("id:tok", "Backspace")
	app.Compose("id:tok", "")
	if got := draft.GetUntracked(); !got.Equal(beforeComp) {
		t.Fatalf("Backspace during composition mutated draft: got %q, want %q", got.Text(), beforeComp.Text())
	}

	// Backspace with a non-empty native sink selection deletes only the selection
	// (never forwarded to document deleteBackward on top).
	// Sink holds " now please"; select "now " (1..5).
	app.Select("id:tok", 1, 5)
	app.KeyPress("id:tok", "Backspace")
	if got := draft.GetUntracked().Text(); got != "Review main.go please" {
		t.Fatalf("Backspace with sink selection = %q, want %q", got, "Review main.go please")
	}
	if got := app.Find("id:tok").Props.Value.Text; got != "Review main.go, file please" {
		t.Fatalf("accessible value after edit = %q, want %q", got, "Review main.go, file please")
	}
}

func TestTokenInputClassStylesTheEditor(t *testing.T) {
	app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
		return TokenInput{
			Value:  func() TokenDraft { return TokenDraft{Runs: []TokenRun{{Text: "Hello"}}} },
			Label:  "Message",
			TestID: "tok",
			Class:  "h-20 opacity-50 text-red-500",
		}
	}, nsgotest.Size(600, 300))
	box := app.Find("id:tok").Parent
	if h := box.Frame.Size.Height; h != 80 {
		t.Errorf("the editor is %v tall, want its class's height", h)
	}
	if o := box.Style.Opacity; o != 0.5 {
		t.Errorf("the editor's opacity is %v, want its class's", o)
	}
	if c := app.SpanStyle("text:Hello").Color; c != core.RGB(0xfb2c36) {
		t.Errorf("the text's color is %#x, want its class's", c)
	}
}

func tokenLines(n int) TokenDraft {
	if n == 0 {
		return TokenDraft{}
	}
	return TokenDraft{Runs: []TokenRun{{Text: strings.Repeat("line\n", n-1) + "line"}}}
}

func tokenInputScroll(v *nsgotest.View) *nsgotest.View {
	for _, c := range v.Children {
		if c.Kind == nsgotest.KindScroll {
			return c
		}
		if found := tokenInputScroll(c); found != nil {
			return found
		}
	}
	return nil
}

func TestTokenInputGrowsBetweenMinAndMaxHeight(t *testing.T) {
	var draft *core.Signal[TokenDraft]
	app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
		draft = core.NewSignalFunc(cx, TokenDraft{}, TokenDraft.Equal)
		return core.View{Style: core.Style{Width: core.Pt(200)}, Children: []core.Node{
			TokenInput{Value: draft.Get, OnChange: draft.Set, Label: "Message", TestID: "tok",
				Style: core.Style{MinHeight: core.Pt(40), MaxHeight: core.Pt(100), LineHeight: 20}},
		}}
	})
	root := func() *nsgotest.View { return app.FindMounted("id:tok").Parent }
	check := func(name string, want, wantContent core.Points) {
		t.Helper()
		if got := root().Frame.Size.Height; got != want {
			t.Fatalf("%s: root height = %v, want %v", name, got, want)
		}
		scroll := tokenInputScroll(root())
		if scroll == nil {
			t.Fatalf("%s: no scroll view", name)
		}
		if got := scroll.Frame.Size.Height; got != want {
			t.Fatalf("%s: scroll height = %v, want %v", name, got, want)
		}
		if got := scroll.Content.Height; got != wantContent {
			t.Fatalf("%s: scroll content height = %v, want %v", name, got, wantContent)
		}
	}
	for _, tc := range []struct {
		name          string
		lines         int
		want, content core.Points
	}{
		{"empty", 0, 40, 40},
		{"two lines", 2, 40, 40},
		{"three lines", 3, 60, 60},
		{"at max", 5, 100, 100},
		{"past max", 8, 100, 160},
		{"empty again", 0, 40, 40},
	} {
		draft.Set(tokenLines(tc.lines))
		app.Settle()
		check(tc.name, tc.want, tc.content)
	}

	var runs []TokenRun
	for i := range 12 {
		if i > 0 {
			runs = append(runs, TokenRun{Text: " "})
		}
		runs = append(runs, TokenRun{Token: &InlineToken{ID: "file", Label: "main.go"}})
	}
	draft.Set(TokenDraft{Runs: runs})
	app.Settle()
	h := root().Frame.Size.Height
	if h <= 40 || h > 100 {
		t.Fatalf("wrapped tokens: root height = %v, want between MinHeight 40 and MaxHeight 100", h)
	}
	if got := tokenInputScroll(root()).Content.Height; got != h {
		t.Fatalf("wrapped tokens: scroll content height = %v, want root height %v", got, h)
	}
}

func TestTokenInputKeepsFixedHeightAndFlexGrow(t *testing.T) {
	for _, tc := range []struct {
		name string
		flex bool
	}{
		{"height", false},
		{"flex grow", true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var draft *core.Signal[TokenDraft]
			app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
				draft = core.NewSignalFunc(cx, TokenDraft{}, TokenDraft.Equal)
				style := core.Style{MinHeight: core.Pt(40), LineHeight: 20}
				parent := core.Style{Width: core.Pt(200)}
				if tc.flex {
					style.FlexGrow = 1
					parent.Height = core.Pt(150)
				} else {
					style.Height = core.Pt(80)
				}
				return core.View{Style: parent, Children: []core.Node{
					TokenInput{Value: draft.Get, OnChange: draft.Set, Label: "Message", TestID: "tok", Style: style},
				}}
			})
			root := func() *nsgotest.View { return app.FindMounted("id:tok").Parent }
			want := core.Points(80)
			if tc.flex {
				want = 150
			}
			for _, n := range []int{0, 3, 8} {
				draft.Set(tokenLines(n))
				app.Settle()
				if got := root().Frame.Size.Height; got != want {
					t.Fatalf("%d lines: root height = %v, want %v", n, got, want)
				}
				scroll := tokenInputScroll(root())
				if scroll == nil || scroll.Frame.Size.Height != want {
					t.Fatalf("%d lines: scroll = %+v, want a %v high viewport", n, scroll, want)
				}
			}
		})
	}
}
