package textview

import (
	"reflect"
	"strings"
	"testing"
	"unicode/utf16"

	"github.com/nsgo-dev/nsgo/core"
)

func TestTablePrefixFastPathParity(t *testing.T) {
	cases := []string{
		"| A | B | C |\n| --- | ---: | :---: |\n| **bold** | `code` | 100 |\n| *em* | plain | 200 |\n| ~~del~~ | $x+1$ | 300 |\n\nAfter table.\n",
		"| Col 1 | Col 2 |\n| --- | --- |\n| [link](https://example.com) | <span>hi</span> |\n| \\(a+b\\) | plain |\n",
		"| H1 | H2 |\n| --- | --- |\n| *unclosed | cell |\n| still *closed* | ok |\n",
		"| K | V |\n| --- | --- |\n| a | **b** |\n| c | `d` |\n",
	}
	for ci, doc := range cases {
		for _, streaming := range []bool{false, true} {
			opts := Options{Streaming: streaming}
			stream := NewMarkdownStream(opts)
			for pos := 1; pos <= len(doc); pos++ {
				prefix := doc[:pos]
				got := stream.Update(prefix)
				want := parseWhole(prefix, opts, nil)
				if !reflect.DeepEqual(got, want) {
					t.Fatalf("case %d streaming=%v pos=%d prefix=%q:\n got=%#v\nwant=%#v", ci, streaming, pos, prefix, got, want)
				}
			}
		}
	}
}

func TestFinderASCIIAndUnicodeParity(t *testing.T) {
	texts := []string{
		"Streaming streaming STREAMING stream_ing (streaming).",
		"aaaa aab aaaa",
		"Kelvin kelvin KELVIN ſimple simple",
		"😀 hello 😀 world 日本語 hello",
		"a.b a.c a. d",
		"",
	}
	queries := []string{"streaming", "aa", "kelvin", "simple", "hello", "a.", "missing"}
	optsList := []FindOptions{
		{},
		{CaseSensitive: true},
		{WholeWord: true},
		{CaseSensitive: true, WholeWord: true},
	}

	refFind := func(f *finder, text string) []textRange {
		var out []textRange
		runes := []rune(text)
		units := make([]int, len(runes)+1)
		for i, c := range runes {
			units[i+1] = units[i] + runeUnits(c)
		}
		m := len(f.query)
		for i, k := 0, 0; i < len(runes); i++ {
			c := f.fold(runes[i])
			for k > 0 && c != f.query[k] {
				k = f.fail[k-1]
			}
			if c == f.query[k] {
				k++
			}
			if k < m {
				continue
			}
			start, end := i+1-m, i+1
			if !f.opts.WholeWord || f.wholeWord(runes, start, end) {
				out = append(out, textRange{units[start], units[end]})
				if len(out) == maxMatches {
					return out
				}
				k = 0
				continue
			}
			k = f.fail[k-1]
		}
		return out
	}

	for _, text := range texts {
		for _, q := range queries {
			for _, opts := range optsList {
				f := newFinder(q, opts)
				got := f.find(text)
				want := refFind(f, text)
				if !reflect.DeepEqual(got, want) {
					t.Fatalf("find(%q, %q, %+v) = %v, want %v", text, q, opts, got, want)
				}
			}
		}
	}

	// Verify monotonic searchSpans slicing on mixed ASCII + CJK + emoji with many matches.
	var r renderer
	r.tv.Classes = Classes{PartSearch: "s", PartSearchSelected: "sel"}
	mixed := "😀 foo 日本 foo bar foo 😀 foo"
	spans := []core.Span{{Content: mixed}}
	ranges := newFinder("foo", FindOptions{}).find(mixed)
	out := r.searchSpans(spans, ranges, 2)
	var rebuilt strings.Builder
	hits := 0
	selectedHits := 0
	for _, sp := range out {
		rebuilt.WriteString(sp.Content)
		if strings.Contains(sp.Class, "s") {
			hits++
		}
		if strings.Contains(sp.Class, "sel") {
			selectedHits++
		}
	}
	if rebuilt.String() != mixed || hits != 4 || selectedHits != 1 {
		t.Fatalf("searchSpans rebuilt=%q hits=%d selectedHits=%d", rebuilt.String(), hits, selectedHits)
	}
}

func TestUTF16LenParity(t *testing.T) {
	samples := []string{
		"",
		"plain ascii 12345",
		"héllo wörld",
		"日本語テスト",
		"a😀b🚀c",
		"prefix " + strings.Repeat("x", 100) + "😀",
	}
	for _, s := range samples {
		want := len(utf16.Encode([]rune(s)))
		if got := utf16StringLen(s); got != want {
			t.Errorf("utf16StringLen(%q) = %d, want %d", s, got, want)
		}
		if got := unitLen(s); got != want {
			t.Errorf("unitLen(%q) = %d, want %d", s, got, want)
		}
	}
}

func TestCountInlineSpansAndInlineStylesParity(t *testing.T) {
	doc := Parse("Hello **bold *nested* text**, `code()`, [link **inside**](https://example.com), ~~strike~~, and plain tail.")
	if len(doc.Blocks) != 1 {
		t.Fatalf("expected 1 block, got %d", len(doc.Blocks))
	}
	p, ok := doc.Blocks[0].(Paragraph)
	if !ok {
		t.Fatalf("expected Paragraph, got %T", doc.Blocks[0])
	}
	root := core.NewRoot(core.RootOptions{})
	defer root.Dispose()
	r := &renderer{
		cx: root,
		tv: TextView{
			StyleOf: func(part Part) core.Style {
				switch part {
				case PartStrong:
					return core.Style{FontWeight: core.FontWeightBold}
				case PartEmphasis:
					return core.Style{FontStyle: core.FontStyleItalic}
				case PartCode:
					return core.Style{FontFamily: core.FontMonospace}
				case PartLink:
					return core.Style{Color: core.ColorAccent}
				case PartStrikethrough:
					return core.Style{TextDecoration: core.TextDecorationLineThrough}
				}
				return core.Style{}
			},
		},
	}
	counted := countInlineSpans(p.Content)
	spans := r.spans(make([]core.Span, 0, counted), p.Content, inlineContext{}, nil)
	if len(spans) != counted {
		t.Fatalf("countInlineSpans=%d, actual spans=%d", counted, len(spans))
	}
	// Plain top-level span should have nil StyleFunc; nested bold+italic should merge both.
	if spans[0].StyleFunc != nil {
		t.Fatal("expected nil StyleFunc for plain top-level Text span")
	}
	foundNested := false
	for _, sp := range spans {
		if sp.Content == "nested" && sp.StyleFunc != nil {
			st := sp.StyleFunc()
			if st.FontWeight == core.FontWeightBold && st.FontStyle == core.FontStyleItalic {
				foundNested = true
			}
		}
	}
	if !foundNested {
		t.Fatal("expected nested bold+italic span to merge both part styles")
	}
}
