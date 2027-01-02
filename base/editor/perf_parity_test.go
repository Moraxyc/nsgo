package editor

import (
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"
	"unicode"
	"unicode/utf16"

	"github.com/nsgo-dev/nsgo/base/internal/syntax"
	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/nsgotest"
)

func TestSearchMatcherParity(t *testing.T) {
	// Verify that U+017F (ſ) and U+212A (K) are the only non-ASCII runes whose
	// Unicode SimpleFold orbit intersects ASCII.
	for r := rune(0x80); r <= unicode.MaxRune; r++ {
		for f := unicode.SimpleFold(r); f != r; f = unicode.SimpleFold(f) {
			if f < 0x80 && r != '\u017f' && r != '\u212a' {
				t.Fatalf("unexpected non-ASCII rune %U folds to ASCII %U", r, f)
			}
		}
	}

	doc := strings.Join([]string{
		"func handleItem(name string) bool {",
		"\treturn strings.ToLower(name) == \"needle_13\" // NEEDLE_13",
		"a.b a.c a. d (return) return_val _return",
		"Kelvin kelvin ſimple simple needle_99",
		"// 中文注释 — NEEDLE_13 ✓ 中文return中文 (return) a.b",
		"aaaa aab aaaa",
	}, "\n")
	r := newRope(doc)
	queries := []Search{
		{Query: "needle_13"},
		{Query: "needle_13", CaseSensitive: true},
		{Query: "strings.ToLower"},
		{Query: "strings.ToLower", CaseSensitive: true},
		{Query: "return", WholeWord: true},
		{Query: "return", WholeWord: true, CaseSensitive: true},
		{Query: "a.", WholeWord: true},
		{Query: "a."},
		{Query: "kelvin"},
		{Query: "simple"},
		{Query: "aa"},
		{Query: `needle_\d+`, Regex: true},
		{Query: `needle_\d+`, Regex: true, CaseSensitive: true},
		{Query: `a*b`, Regex: true},
		{Query: `foo|return`, Regex: true},
	}
	for _, q := range queries {
		re, err := compile(q)
		if err != nil {
			t.Fatalf("compile(%+v): %v", q, err)
		}
		got := findAll(r, re, nil)
		var want []span
		for line := range r.lines() {
			l := r.line(line)
			for _, m := range re.FindAllStringIndex(l, -1) {
				if m[0] == m[1] {
					continue
				}
				want = append(want, span{pos{line, m[0]}, pos{line, m[1]}})
			}
		}
		if !reflect.DeepEqual(got, want) {
			t.Fatalf("query %+v:\n got=%v\nwant=%v", q, got, want)
		}
	}

	// Non-matching searches allocate zero objects on Unicode lines without
	// foldable K/S runes, and for queries without K/S even when K/ſ appear.
	reMissNoKS, err := compile(Search{Query: "needle_999"})
	if err != nil {
		t.Fatal(err)
	}
	if allocs := testing.AllocsPerRun(50, func() {
		if m := findAll(r, reMissNoKS, nil); len(m) != 0 {
			t.Fatalf("expected 0 matches, got %d", len(m))
		}
	}); allocs != 0 {
		t.Fatalf("non-matching search (no K/S) allocated %.2f times, want 0", allocs)
	}
	rUnicode := newRope("// 中文注释 — 测试 ✓\nfunc item() string { return \"ok\" }\n")
	reMissKS, err := compile(Search{Query: "absent_token"})
	if err != nil {
		t.Fatal(err)
	}
	if allocs := testing.AllocsPerRun(50, func() {
		if m := findAll(rUnicode, reMissKS, nil); len(m) != 0 {
			t.Fatalf("expected 0 matches, got %d", len(m))
		}
	}); allocs != 0 {
		t.Fatalf("non-matching Unicode search allocated %.2f times, want 0", allocs)
	}
}

func TestUTF16ColAndByteColParity(t *testing.T) {
	lines := []string{
		"",
		"hello world",
		"a😀b日本語c🚀",
		"prefix\tmiddle\tend",
	}
	for _, l := range lines {
		for byteOff := 0; byteOff <= len(l); byteOff++ {
			if byteOff < len(l) && !startsRune(l[byteOff]) {
				continue
			}
			want16 := len(utf16.Encode([]rune(l[:byteOff])))
			if got := utf16Col(l, byteOff); got != want16 {
				t.Fatalf("utf16Col(%q, %d) = %d, want %d", l, byteOff, got, want16)
			}
			if gotByte := byteCol(l, want16); gotByte != byteOff {
				t.Fatalf("byteCol(%q, %d) = %d, want %d", l, want16, gotByte, byteOff)
			}
		}
	}
}

func TestSingleLineSpliceSnapshotIsolation(t *testing.T) {
	var sb strings.Builder
	for i := range 1200 {
		if i > 0 {
			sb.WriteByte('\n')
		}
		sb.WriteString("line")
	}
	r := newRope(sb.String())
	snap := r.snapshot()
	r.splice(600, 601, []string{"edited"})
	if snap.line(600) != "line" {
		t.Fatalf("snapshot mutated: got %q, want %q", snap.line(600), "line")
	}
	if r.line(600) != "edited" {
		t.Fatalf("rope not updated: got %q, want %q", r.line(600), "edited")
	}
}

func TestRowSpansFastPathWithTabsAndFold(t *testing.T) {
	doc := "func f() {\n\tif true {\n\t\treturn 42\n\t}\n}\n"
	ref := &Ref{}
	app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
		return Editor{
			Ref:          ref,
			DefaultValue: doc,
			Language:     "go",
			Style:        core.Style{Width: core.Pt(400), Height: core.Pt(200)},
		}
	})
	app.Settle()
	var fullText string
	app.Post(func() {
		e := ref.e
		r := e.st.r()
		lines := make([]string, r.lines())
		for i := range lines {
			lines[i] = r.line(i)
		}
		e.hl.take(0, syntax.LexLines(e.hl.lexer, lines))
		spans := e.rowSpans(2)
		var full strings.Builder
		for _, sp := range spans {
			full.WriteString(sp.Content)
		}
		fullText = full.String()
	})
	app.Settle()
	if fullText != "        return 42" {
		t.Fatalf("rowSpans(2) = %q, want %q", fullText, "        return 42")
	}
	// Fold line 0 and ensure fold placeholder is emitted.
	ref.Fold(0)
	app.Settle()
	var fspans []core.Span
	app.Post(func() {
		fspans = ref.e.rowSpans(0)
	})
	app.Settle()
	if len(fspans) == 0 || fspans[len(fspans)-1].Content != " ⋯ " {
		t.Fatalf("folded rowSpans(0) = %+v, want trailing fold placeholder", fspans)
	}
}

func TestLiveFindHighlightPoolingAndBufferReuse(t *testing.T) {
	doc := buildGoFile(2500)
	matchColor := core.RGBA(0xfbbf24, 0.25)
	curColor := core.RGBA(0xfbbf24, 0.55)
	altMatchColor := core.RGBA(0x38bdf8, 0.3)

	var q *core.Signal[Search]
	var altTheme *core.Signal[bool]
	ref := &Ref{}
	app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
		q = core.NewSignal(cx, Search{})
		altTheme = core.NewSignal(cx, false)
		return Editor{
			Ref:            ref,
			DefaultValue:   doc,
			Search:         q.Get,
			NoHighlighting: true,
			StylesFunc: func() Styles {
				bg := matchColor
				if altTheme.Get() {
					bg = altMatchColor
				}
				return Styles{
					SearchMatch:        core.Style{Background: bg},
					CurrentSearchMatch: core.Style{Background: curColor},
				}
			},
			Style: core.Style{Width: core.Pt(600), Height: core.Pt(360)},
		}
	}, nsgotest.Size(600, 360))
	app.Settle()

	queries := []string{"e", "re", "return", "needle_13", "zzz_no_match", "return", ""}
	for _, term := range queries {
		app.Post(func() { q.Set(Search{Query: term}) })
		app.Settle()
		if term != "" {
			app.WaitUntil(5*time.Second, func() bool {
				return ref.e != nil && ref.e.searchComplete
			})
			app.Settle()
		}
		var wantMatches []span
		if term != "" {
			re, err := compile(Search{Query: term})
			if err != nil {
				t.Fatal(err)
			}
			wantMatches = findAll(ref.e.st.r(), re, nil)
		}
		if !slices.Equal(ref.e.matches, wantMatches) {
			t.Fatalf("query %q: matches len=%d, want %d", term, len(ref.e.matches), len(wantMatches))
		}
		wantRects := len(ref.e.matchRects())
		gotViews := len(findViewsByBg(app.Find("id:editor-text"), matchColor))
		if gotViews != wantRects {
			t.Fatalf("query %q: mounted visible match views=%d, want %d", term, gotViews, wantRects)
		}
	}

	// Verify theme update invalidates cached merged CurrentSearchMatch style.
	app.Post(func() { q.Set(Search{Query: "return"}) })
	app.Settle()
	app.WaitUntil(5*time.Second, func() bool { return ref.e.searchComplete })
	app.Settle()
	app.Post(func() { altTheme.Set(true) })
	app.Settle()
	if got := len(findViewsByBg(app.Find("id:editor-text"), altMatchColor)); got == 0 {
		t.Fatal("expected updated theme match color on pooled highlight views")
	}
	if got := len(findViewsByBg(app.Find("id:editor-text"), matchColor)); got != 0 {
		t.Fatalf("expected 0 stale match color views after theme update, got %d", got)
	}
}
