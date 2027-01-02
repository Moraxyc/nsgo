package textview

import (
	"reflect"
	"regexp"
	"strings"
	"testing"
)

func TestParseBlocks(t *testing.T) {
	doc := Parse("# Getting started!\n\nSome **bold** and *soft*\ntext with `code`, ~~gone~~ and [a link](https://x.y \"T\").\n\n" +
		"- [x] done\n- [ ] open\n\n3. three\n4. four\n\n```go title=x\nfunc main() {}\n```\n\n---\n\n" +
		"| A | B |\n|:--|--:|\n| 1 | 2 |\n\n> quoted\n\nSee https://nsgo.dev and line<br>break.")
	want := []Block{
		Heading{Level: 1, Content: []Inline{Text{"Getting started!"}}, Anchor: "getting-started"},
		Paragraph{Content: []Inline{
			Text{"Some "}, Strong{[]Inline{Text{"bold"}}}, Text{" and "}, Emphasis{[]Inline{Text{"soft"}}},
			Text{" text with "}, Code{"code"}, Text{", "}, Strikethrough{[]Inline{Text{"gone"}}}, Text{" and "},
			Link{URL: "https://x.y", Title: "T", Content: []Inline{Text{"a link"}}}, Text{"."},
		}},
		List{Items: []ListItem{
			{Task: true, Done: true, Children: []Block{Paragraph{[]Inline{Text{"done"}}}}},
			{Task: true, Children: []Block{Paragraph{[]Inline{Text{"open"}}}}},
		}},
		List{Ordered: true, Start: 3, Items: []ListItem{
			{Children: []Block{Paragraph{[]Inline{Text{"three"}}}}},
			{Children: []Block{Paragraph{[]Inline{Text{"four"}}}}},
		}},
		CodeBlock{Language: "go", Meta: "title=x", Code: "func main() {}"},
		Rule{},
		Table{Align: []ColumnAlign{AlignLeft, AlignRight},
			Head: []TableCell{{Content: []Inline{Text{"A"}}}, {Content: []Inline{Text{"B"}}}},
			Rows: [][]TableCell{{{Content: []Inline{Text{"1"}}}, {Content: []Inline{Text{"2"}}}}}},
		Blockquote{Children: []Block{Paragraph{[]Inline{Text{"quoted"}}}}},
		Paragraph{Content: []Inline{Text{"See "}, Link{URL: "https://nsgo.dev", Content: []Inline{Text{"https://nsgo.dev"}}},
			Text{" and line"}, Break{}, Text{"break."}}},
	}
	for i := range max(len(want), len(doc.Blocks)) {
		if i >= len(want) || i >= len(doc.Blocks) || !reflect.DeepEqual(doc.Blocks[i], want[i]) {
			var got, w any
			if i < len(doc.Blocks) {
				got = doc.Blocks[i]
			}
			if i < len(want) {
				w = want[i]
			}
			t.Errorf("block %d:\n got %#v\nwant %#v", i, got, w)
		}
	}
}

func TestParseEmptyListItemBoundary(t *testing.T) {
	paragraph := func(text string) Block {
		return Paragraph{Content: []Inline{Text{text}}}
	}
	cases := []struct {
		name string
		src  string
		want []Block
	}{
		{
			name: "unordered dash",
			src:  "-\n\n  foo",
			want: []Block{List{Items: []ListItem{{}}}, paragraph("foo")},
		},
		{
			name: "unordered star",
			src:  "*\n\n  foo",
			want: []Block{List{Items: []ListItem{{}}}, paragraph("foo")},
		},
		{
			name: "unordered plus",
			src:  "+\n\n  foo",
			want: []Block{List{Items: []ListItem{{}}}, paragraph("foo")},
		},
		{
			name: "ordered",
			src:  "1.\n\n   bar",
			want: []Block{List{Ordered: true, Start: 1, Items: []ListItem{{}}}, paragraph("bar")},
		},
		{
			name: "empty first item in loose list",
			src:  "-\n\n- b",
			want: []Block{List{Loose: true, Items: []ListItem{
				{},
				{Children: []Block{paragraph("b")}},
			}}},
		},
		{
			name: "indented sibling after empty item",
			src:  "-\n\n  - b",
			want: []Block{List{Loose: true, Items: []ListItem{
				{},
				{Children: []Block{paragraph("b")}},
			}}},
		},
		{
			name: "whitespace-only blank line after empty item",
			src:  "-\n  \n  foo",
			want: []Block{List{Items: []ListItem{{}}}, paragraph("foo")},
		},
		{
			name: "indented code block after empty item",
			src:  "-\n\n    code",
			want: []Block{List{Items: []ListItem{{}}}, CodeBlock{Code: "code"}},
		},
		{
			name: "dash after item content is setext heading",
			src:  "- a\n  -\n\n    foo",
			want: []Block{List{Loose: true, Items: []ListItem{
				{Children: []Block{
					Heading{Level: 2, Content: []Inline{Text{"a"}}, Anchor: "a"},
					paragraph("foo"),
				}},
			}}},
		},
		{
			name: "nested empty item before indented paragraph",
			src:  "- a\n\n  -\n\n    foo",
			want: []Block{List{Loose: true, Items: []ListItem{
				{Children: []Block{
					paragraph("a"),
					List{Items: []ListItem{{}}},
					paragraph("foo"),
				}},
			}}},
		},
		{
			name: "empty item inside blockquote",
			src:  "> -\n>\n>   foo",
			want: []Block{Blockquote{Children: []Block{
				List{Items: []ListItem{{}}},
				paragraph("foo"),
			}}},
		},
		{
			name: "non-breaking space is not blank",
			src:  "- \u00a0\n\n  foo",
			want: []Block{List{Loose: true, Items: []ListItem{
				{Children: []Block{Paragraph{Content: []Inline{}}, paragraph("foo")}},
			}}},
		},
		{
			name: "ideographic space is not blank",
			src:  "- \u3000\n\n  foo",
			want: []Block{List{Loose: true, Items: []ListItem{
				{Children: []Block{Paragraph{Content: []Inline{}}, paragraph("foo")}},
			}}},
		},
		{
			name: "indented content without blank",
			src:  "-\n  foo",
			want: []Block{List{Items: []ListItem{
				{Children: []Block{paragraph("foo")}},
			}}},
		},
		{
			name: "indented paragraphs after content",
			src:  "-\n  foo\n\n  bar",
			want: []Block{List{Loose: true, Items: []ListItem{
				{Children: []Block{paragraph("foo"), paragraph("bar")}},
			}}},
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := Parse(tc.src).Blocks; !reflect.DeepEqual(got, tc.want) {
				t.Fatalf("Parse(%q):\n got: %#v\nwant: %#v", tc.src, got, tc.want)
			}
		})
	}
}

func TestParseAlertsAndFootnotes(t *testing.T) {
	doc := Parse("> [!WARNING]\n> Mind the *gap*.\n\nA claim[^src] and another[^2].\n\n[^src]: The source.\n[^2]: Second.")
	alert := Blockquote{Alert: AlertWarning, Children: []Block{
		Paragraph{[]Inline{Text{"Mind the "}, Emphasis{[]Inline{Text{"gap"}}}, Text{"."}}}}}
	if !reflect.DeepEqual(doc.Blocks[0], alert) {
		t.Errorf("alert = %#v", doc.Blocks[0])
	}
	para := Paragraph{[]Inline{Text{"A claim"}, FootnoteReference{"src", 1}, Text{" and another"}, FootnoteReference{"2", 2}, Text{"."}}}
	if !reflect.DeepEqual(doc.Blocks[1], para) {
		t.Errorf("references = %#v", doc.Blocks[1])
	}
	notes := []Footnote{
		{Label: "src", Index: 1, Children: []Block{Paragraph{[]Inline{Text{"The source."}}}}},
		{Label: "2", Index: 2, Children: []Block{Paragraph{[]Inline{Text{"Second."}}}}},
	}
	if !reflect.DeepEqual(doc.Footnotes, notes) {
		t.Errorf("footnotes = %#v", doc.Footnotes)
	}
}

func TestParseExtensions(t *testing.T) {
	ext := []Extension{
		{Name: "mention", Pattern: regexp.MustCompile(`@(?P<user>\w+)`)},
		{Name: "chart", Language: "chart"},
		{Name: "callout", Container: "note"},
	}
	doc := Parse("Hi @ann, see `@not` and **@bob**.\n\n```chart bar\n1,2\n```\n\n"+
		"::::note[Heads up]{kind=tip .wide #n1}\nInside *note*.\n\n:::note\nNested\n:::\n::::\n\n:::other\ntext", ext...)
	mention := func(u string) Custom {
		return Custom{Name: "mention", Text: "@" + u, Attributes: map[string]string{"1": u, "user": u}}
	}
	want := []Block{
		Paragraph{[]Inline{Text{"Hi "}, mention("ann"), Text{", see "}, Code{"@not"}, Text{" and "},
			Strong{[]Inline{mention("bob")}}, Text{"."}}},
		Custom{Name: "chart", Text: "1,2", Attributes: map[string]string{"meta": "bar"}},
		Custom{Name: "callout", Attributes: map[string]string{"label": "Heads up", "kind": "tip", "class": "wide", "id": "n1"},
			Children: []Block{
				Paragraph{[]Inline{Text{"Inside "}, Emphasis{[]Inline{Text{"note"}}}, Text{"."}}},
				Custom{Name: "callout", Children: []Block{Paragraph{[]Inline{Text{"Nested"}}}}},
			}},
		Paragraph{[]Inline{Text{":::other text"}}},
	}
	if !reflect.DeepEqual(doc.Blocks, want) {
		for i, b := range doc.Blocks {
			t.Logf("block %d: %#v", i, b)
		}
		t.Error("extensions were not read as custom nodes")
	}
}

func TestAnchorsAreUnique(t *testing.T) {
	doc := Parse("# Intro\n## Intro\n## API: `fetch()` & more\n# Intro")
	var got []string
	for _, b := range doc.Blocks {
		got = append(got, b.(Heading).Anchor)
	}
	if want := []string{"intro", "intro-1", "api-fetch--more", "intro-2"}; !reflect.DeepEqual(got, want) {
		t.Errorf("anchors = %q, want %q", got, want)
	}
}

func TestPlainText(t *testing.T) {
	doc := Parse("a **b**\n\n- x\n- y\n\n| h | i |\n|---|---|\n| 1 | 2 |\n\nnote[^1]\n\n[^1]: n")
	if got, want := doc.PlainText(), "a b\n\nx\ny\n\nh\ti\n1\t2\n\nnote[1]\n\nn"; got != want {
		t.Errorf("PlainText = %q, want %q", got, want)
	}
}

func TestStandaloneAutolinksAndType7HTMLBlocks(t *testing.T) {
	autolinkCases := []struct {
		name  string
		src   string
		url   string
		label string
	}{
		{"https", "<https://example.com/issues/582#issuecomment-8461>", "https://example.com/issues/582#issuecomment-8461", "https://example.com/issues/582#issuecomment-8461"},
		{"http", "<http://example.com/path?a=1&b=2>", "http://example.com/path?a=1&b=2", "http://example.com/path?a=1&b=2"},
		{"mailto", "<mailto:user@example.com>", "mailto:user@example.com", "mailto:user@example.com"},
		{"email", "<user@example.com>", "mailto:user@example.com", "user@example.com"},
		{"custom-scheme", "<foo-bar+1.2://host/path>", "foo-bar+1.2://host/path", "foo-bar+1.2://host/path"},
	}
	for _, tc := range autolinkCases {
		for _, noHTML := range []bool{false, true} {
			name := tc.name
			if noHTML {
				name += "/NoHTML"
			}
			t.Run(name, func(t *testing.T) {
				doc := ParseWith("Intro:\n\n"+tc.src, Options{NoHTML: noHTML})
				want := []Block{
					Paragraph{Content: []Inline{Text{"Intro:"}}},
					Paragraph{Content: []Inline{Link{URL: tc.url, Content: []Inline{Text{tc.label}}}}},
				}
				if !reflect.DeepEqual(doc.Blocks, want) {
					t.Errorf("got  %#v\nwant %#v", doc.Blocks, want)
				}
			})
		}
	}

	// Non-tag angle constructs must not start a Type 7 HTML block or scan as
	// inline HTML, so they stay literal text and the next line parses as Markdown.
	for _, invalidTag := range []string{"<foo.bar>", "<foo/bar>", "<a=b>", "</foo:bar>", "</foo.bar>"} {
		for _, noHTML := range []bool{false, true} {
			name := "not-html-block/" + invalidTag
			if noHTML {
				name += "/NoHTML"
			}
			t.Run(name, func(t *testing.T) {
				doc := ParseWith(invalidTag+"\n*em*", Options{NoHTML: noHTML})
				want := []Block{
					Paragraph{Content: []Inline{Text{invalidTag + " "}, Emphasis{[]Inline{Text{"em"}}}}},
				}
				if !reflect.DeepEqual(doc.Blocks, want) {
					t.Errorf("got  %#v\nwant %#v", doc.Blocks, want)
				}
			})
		}
	}

	// Valid Type 6 and Type 7 HTML blocks stay HTML blocks: subsequent lines
	// before a blank line are kept verbatim, and NoHTML renders them literally.
	htmlBlockCases := []string{
		"<div>\n*raw*",
		"<custom-tag>\n*raw*",
		`<custom-tag class="x">` + "\n*raw*",
		"<custom-tag/>\n*raw*",
		"<custom-tag />\n*raw*",
		"</custom-tag>\n*raw*",
	}
	for _, src := range htmlBlockCases {
		t.Run("html-block/"+src, func(t *testing.T) {
			doc := ParseWith(src, Options{NoHTML: true})
			want := []Block{
				Paragraph{Content: []Inline{Text{src}}},
			}
			if !reflect.DeepEqual(doc.Blocks, want) {
				t.Errorf("got  %#v\nwant %#v", doc.Blocks, want)
			}
		})
	}
}

func TestMDXTagNames(t *testing.T) {
	mdx := Options{MDX: true}
	if got, want := ParseWith(`<svg:rect x="1"/>`, mdx).Blocks, []Block{
		Custom{Name: "svg:rect", Attributes: map[string]string{"x": "1"}},
	}; !reflect.DeepEqual(got, want) {
		t.Errorf("namespace block: got %#v\nwant %#v", got, want)
	}
	if got, want := ParseWith("Intro <Foo.Bar/> text", mdx).Blocks, []Block{
		Paragraph{Content: []Inline{Text{"Intro "}, Custom{Name: "foo.bar"}, Text{" text"}}},
	}; !reflect.DeepEqual(got, want) {
		t.Errorf("member inline: got %#v\nwant %#v", got, want)
	}
	for _, src := range []string{"<https://example.com>", "<mailto:user@example.com>", "<user@example.com>"} {
		doc := ParseWith(src, mdx)
		if len(doc.Blocks) != 1 {
			t.Errorf("%s: got %#v, want one paragraph with a link", src, doc.Blocks)
			continue
		}
		if p, ok := doc.Blocks[0].(Paragraph); !ok || len(p.Content) != 1 {
			t.Errorf("%s: got %#v, want one paragraph with a link", src, doc.Blocks)
		} else if _, ok := p.Content[0].(Link); !ok {
			t.Errorf("%s: got %#v, want a link", src, p.Content[0])
		}
	}
}

func maxBlockNesting(blocks []Block) int {
	best := 0
	for _, b := range blocks {
		d := 0
		switch n := b.(type) {
		case Blockquote:
			d = 1 + maxBlockNesting(n.Children)
		case List:
			for _, it := range n.Items {
				if sub := 1 + maxBlockNesting(it.Children); sub > d {
					d = sub
				}
			}
		case Details:
			d = 1 + maxBlockNesting(n.Children)
		case Custom:
			d = 1 + maxBlockNesting(n.Children)
		}
		best = max(best, d)
	}
	return best
}

func TestMarkdownNestingDepthBound(t *testing.T) {
	t.Run("deep blockquotes", func(t *testing.T) {
		src := strings.Repeat(">", 200000) + " x"
		if len(src) <= 2*incrementalStep {
			t.Fatalf("input too short to exercise incremental path: %d", len(src))
		}
		doc := Parse(src)
		if got := maxBlockNesting(doc.Blocks); got != maxDepth {
			t.Fatalf("incremental nesting depth = %d, want %d", got, maxDepth)
		}
		if plain := doc.PlainText(); !strings.HasSuffix(plain, "> x") {
			t.Fatalf("unexpected plain text tail: %q", plain[max(0, len(plain)-16):])
		}

		whole := parseWhole(src, Options{}, nil)
		if !reflect.DeepEqual(doc, whole) {
			t.Fatal("incremental and whole-document parses disagree on deep blockquotes")
		}

		var stream MarkdownStream
		streamed := stream.Update(src)
		if !reflect.DeepEqual(doc, streamed) {
			t.Fatal("MarkdownStream disagrees with Parse on deep blockquotes")
		}
	})

	t.Run("deep lists", func(t *testing.T) {
		src := strings.Repeat("- ", 100000) + "x"
		if len(src) <= 2*incrementalStep {
			t.Fatalf("input too short to exercise incremental path: %d", len(src))
		}
		doc := Parse(src)
		if got := maxBlockNesting(doc.Blocks); got != maxDepth {
			t.Fatalf("incremental list nesting depth = %d, want %d", got, maxDepth)
		}
		if plain := doc.PlainText(); !strings.HasSuffix(plain, "- x") {
			t.Fatalf("unexpected plain text tail: %q", plain[max(0, len(plain)-16):])
		}

		whole := parseWhole(src, Options{}, nil)
		if !reflect.DeepEqual(doc, whole) {
			t.Fatal("incremental and whole-document parses disagree on deep lists")
		}
	})

	t.Run("deep custom containers", func(t *testing.T) {
		const n = maxDepth + 40
		src := strings.Repeat(":::note\n", n) + "x\n" + strings.Repeat(":::\n", n)
		doc := Parse(src, Extension{Name: "note", Container: "note"})
		if got := maxBlockNesting(doc.Blocks); got != maxDepth {
			t.Fatalf("container nesting depth = %d, want %d", got, maxDepth)
		}
		if !strings.Contains(doc.PlainText(), "x") {
			t.Fatalf("missing inner text: %q", doc.PlainText())
		}
	})

	t.Run("deep HTML blocks in Markdown", func(t *testing.T) {
		const n = maxDepth + 40
		src := strings.Repeat("<details>\n\n", n) + "x\n\n" + strings.Repeat("</details>\n\n", n)
		doc := Parse(src)
		if got := maxBlockNesting(doc.Blocks); got > maxDepth {
			t.Fatalf("HTML-in-Markdown nesting depth = %d, want <= %d", got, maxDepth)
		}
		if !strings.Contains(doc.PlainText(), "x") {
			t.Fatalf("missing inner text: %q", doc.PlainText())
		}
	})

	t.Run("shallow nesting unchanged", func(t *testing.T) {
		if got := maxBlockNesting(Parse(">>>>> hello").Blocks); got != 5 {
			t.Fatalf("blockquote depth = %d, want 5", got)
		}
		if got := maxBlockNesting(Parse("- - - - - hello").Blocks); got != 5 {
			t.Fatalf("list depth = %d, want 5", got)
		}
	})
}

// TestMarkdownUnmatchedBracketsStayLiteral: a run of opens with no
// close stays literal text, and brackets nested in link text still
// match their own closes.
func TestMarkdownUnmatchedBracketsStayLiteral(t *testing.T) {
	src := strings.Repeat("[", 4000)
	if got := Parse(src).PlainText(); got != src {
		t.Fatalf("unmatched brackets plain text = %q..., want %d literal opens", got[:20], len(src))
	}
	doc := Parse("[a [b] c](https://example.com)")
	if got := doc.PlainText(); got != "a [b] c" {
		t.Fatalf("nested bracket link plain text = %q, want %q", got, "a [b] c")
	}
	// A failed backtick run before the opener is literal, and backticks
	// inside math never open a code span over the opener: both links
	// still parse, as they did when each label was scanned on its own.
	if got := Parse("x ``[a](https://example.com)`").PlainText(); got != "x ``a`" {
		t.Fatalf("failed backtick run plain text = %q, want %q", got, "x ``a`")
	}
	if got := Parse("$a`b$ [a](https://example.com) `c`").PlainText(); got != "a`b a c" {
		t.Fatalf("math backtick plain text = %q, want %q", got, "a`b a c")
	}
	// An unmatched backtick run inside a label is literal text, so the
	// label still closes at its bracket (the old per-label scan's
	// retry-by-one could jump it via a suffix run's later closer).
	if got := Parse("x [a `` b](https://example.com)`").PlainText(); got != "x a `` b`" {
		t.Fatalf("unmatched run in label plain text = %q, want %q", got, "x a `` b`")
	}
	// Specials inside spans the tokenizer consumes whole (a footnote
	// label, a link destination, a bare autolink) never open a code
	// span over a later link's opener.
	if got := Parse("[a](https://e.com) [^x`y] [b](https://e.com) `z`\n\n[^x`y]: https://example.com").PlainText(); got != "a [1] b z\n\nhttps://example.com" {
		t.Fatalf("footnote backtick plain text = %q, want %q", got, "a [1] b z\n\nhttps://example.com")
	}
	if got := Parse("[a](https://e.com/`p) [b](https://e.com) `z`").PlainText(); got != "a b z" {
		t.Fatalf("destination backtick plain text = %q, want %q", got, "a b z")
	}
	if got := Parse("[a](https://e.com) https://example.com/`p [b](https://e.com) `z`").PlainText(); got != "a https://example.com/`p b z" {
		t.Fatalf("bare autolink backtick plain text = %q, want %q", got, "a https://example.com/`p b z")
	}
	// A bracket inside inline math in a label does not close the label,
	// as the tokenizer's sequential loop has it.
	if got := Parse("[a $x]y$ b](https://e.com)").PlainText(); got != "a x]y b" {
		t.Fatalf("math bracket in label plain text = %q, want %q", got, "a x]y b")
	}
	// Reference labels are read plain, not inline-tokenized: a ']'
	// inside math in a ref label still ends it (and hits its
	// definition), and what follows a ref label is ordinary text
	// with links of its own.
	if got := Parse("x [a][$x]y$] [b](https://e.com)\n\n[$x]: https://e.com").PlainText(); got != "x ay$] b" {
		t.Fatalf("ref math label plain text = %q, want %q", got, "x ay$] b")
	}
	if got := Parse("x [t][r](p[b](https://e.com))\n\n[r]: https://e.com").PlainText(); got != "x t(pb)" {
		t.Fatalf("after ref label plain text = %q, want %q", got, "x t(pb)")
	}
	// An image whose alt text looks like a footnote reference is an
	// image; an escaped '!' leaves the footnote reference in place.
	if got := Parse("x ![^a](https://e.com)\n\n[^a]: note").PlainText(); got != "x ^a" {
		t.Fatalf("image alt footnote plain text = %q, want %q", got, "x ^a")
	}
	if got := Parse("x \\![^a](https://e.com)\n\n[^a]: note").PlainText(); got != "x ![1](https://e.com)\n\nnote" {
		t.Fatalf("escaped bang footnote plain text = %q, want %q", got, "x ![1](https://e.com)\n\nnote")
	}
	// A bare URL inside a link label must not swallow the label's closing ']'.
	urlDoc := Parse("[visit https://example.com](https://other.com)")
	if got := urlDoc.PlainText(); got != "visit https://example.com" {
		t.Fatalf("bare url in link label plain text = %q, want %q", got, "visit https://example.com")
	}
	if p, ok := urlDoc.Blocks[0].(Paragraph); !ok || len(p.Content) != 1 {
		t.Fatalf("bare url in link label blocks = %#v, want single link", urlDoc.Blocks)
	} else if l, ok := p.Content[0].(Link); !ok || l.URL != "https://other.com" {
		t.Fatalf("bare url in link label inline = %#v, want link to https://other.com", p.Content[0])
	}
	// An escaped backslash or a preceding '!' still leaves '![^a](...)' as an image.
	if got := Parse("x \\\\![^a](https://e.com)\n\n[^a]: note").PlainText(); got != "x \\^a" {
		t.Fatalf("escaped backslash image plain text = %q, want %q", got, "x \\^a")
	}
	if got := Parse("x !![^a](https://e.com)\n\n[^a]: note").PlainText(); got != "x !^a" {
		t.Fatalf("double bang image plain text = %q, want %q", got, "x !^a")
	}
	// Repeated unmatched reference-shaped opens stay linear even with link defs present.
	rep := strings.Repeat("[][", 4000)
	if got := Parse(rep + "\n\n[r]: https://e.com").PlainText(); got != rep {
		t.Fatalf("repeated ref-shaped brackets plain text len = %d, want %d", len(got), len(rep))
	}
}

// TestMarkdownDeepEmphasisBoundsTheWork: deeply nested emphasis parses
// into nested Emphasis (depth == the opener count), and closers that
// match nothing over a deep opener stack stay literal text.
func TestMarkdownDeepEmphasisBoundsTheWork(t *testing.T) {
	const depth = 400
	doc := Parse(strings.Repeat("*a ", depth) + strings.Repeat("b* ", depth))
	if len(doc.Blocks) != 1 {
		t.Fatalf("blocks = %d, want 1", len(doc.Blocks))
	}
	para, ok := doc.Blocks[0].(Paragraph)
	if !ok || len(para.Content) == 0 {
		t.Fatalf("paragraph = %#v, want nested Emphasis", doc.Blocks[0])
	}
	node := para.Content[0]
	for d := range depth {
		em, ok := node.(Emphasis)
		if !ok {
			t.Fatalf("level %d = %#v, want Emphasis", d, node)
		}
		node = nil
		for _, child := range em.Content {
			if _, isEm := child.(Emphasis); isEm {
				node = child
				break
			}
		}
		if d == depth-1 && node != nil {
			t.Fatalf("emphasis nested deeper than %d", depth)
		}
	}
	fields := strings.Fields(doc.PlainText())
	if len(fields) != 2*depth {
		t.Fatalf("plain text fields = %d, want %d", len(fields), 2*depth)
	}
	for i, f := range fields {
		want := "a"
		if i >= depth {
			want = "b"
		}
		if f != want {
			t.Fatalf("field %d = %q, want %q", i, f, want)
		}
	}

	unmatched := Parse(strings.Repeat("*a ", 50) + strings.Repeat("b_ ", 50)).PlainText()
	if strings.Count(unmatched, "*a") != 50 || strings.Count(unmatched, "b_") != 50 {
		t.Fatalf("unmatched closers changed the text: %q", unmatched)
	}

	// A closer that fails and can also open floors later searches at its
	// own token, not past it: the next closer still matches it.
	floored := Parse("a*b*c*")
	para2, ok := floored.Blocks[0].(Paragraph)
	if !ok {
		t.Fatalf("floored = %#v, want a paragraph", floored.Blocks[0])
	}
	var emph *Emphasis
	for i := range para2.Content {
		if em, isEm := para2.Content[i].(Emphasis); isEm {
			emph = &em
			break
		}
	}
	if emph == nil || len(emph.Content) != 1 || emph.Content[0] != (Text{"b"}) || floored.PlainText() != "abc*" {
		t.Fatalf("floored parse = %#v (%q), want emphasis over b and plain text abc*", para2.Content, floored.PlainText())
	}
}

// TestMarkdownManyUnclosedHTMLBlocks: many sibling unclosed HTML blocks
// each render as their own element, unpaired openers included.
func TestMarkdownManyUnclosedHTMLBlocks(t *testing.T) {
	const n = 400
	doc := Parse(strings.Repeat("<details>\n\nx\n\n", n))
	details := 0
	for _, b := range doc.Blocks {
		if _, ok := b.(Details); ok {
			details++
		}
	}
	if details != n {
		t.Fatalf("details blocks = %d, want %d", details, n)
	}
}

// TestMarkdownHTMLBlockPairing checks nested, unclosed-outer, crossed,
// mismatched-case, stray-closer, and already-closed block HTML tags,
// plus incremental stream parity across those shapes.
func TestMarkdownHTMLBlockPairing(t *testing.T) {
	check := func(name, source string, want []Block, ext ...Extension) {
		t.Helper()
		t.Run(name, func(t *testing.T) {
			got := Parse(source, ext...).Blocks
			if !reflect.DeepEqual(got, want) {
				t.Fatalf("Parse(%q):\n got: %#v\nwant: %#v", source, got, want)
			}
			checkStreamSteps(t, name, source, Options{}, ext, []int{7})
		})
	}
	para := func(text string) Block { return Paragraph{Content: []Inline{Text{text}}} }

	check("nested same-name",
		"<details>\n\n<details>\n\ninner\n\n</details>\n\nouter\n\n</details>",
		[]Block{
			Details{Children: []Block{
				Details{Children: []Block{para("inner")}},
				para("outer"),
			}},
		},
	)
	check("unclosed outer with closed inner",
		"<details>\n\na\n\n<details>\n\nb\n\n</details>",
		[]Block{
			Details{},
			para("a"),
			Details{Children: []Block{para("b")}},
		},
	)
	check("crossed blocks do not pair past outer closer",
		"<details>\n\n<blockquote>\n\na\n\n</details>\n\n</blockquote>",
		[]Block{
			Details{Children: []Block{
				Blockquote{},
				para("a"),
			}},
		},
	)
	check("case-insensitive tags",
		"<DETAILS>\n\na\n\n</details>\n\n<details>\n\nb\n\n</DETAILS>",
		[]Block{
			Details{Children: []Block{para("a")}},
			Details{Children: []Block{para("b")}},
		},
	)
	check("stray closer before paired block",
		"</details>\n\n<details>\n\na\n\n</details>",
		[]Block{
			Details{Children: []Block{para("a")}},
		},
	)
	check("already-closed before paired block",
		"<details></details>\n\n<details>\n\na\n\n</details>",
		[]Block{
			Details{},
			Details{Children: []Block{para("a")}},
		},
	)
	check("self-closing before paired block",
		"<Callout />\n\n<Callout>\n\na\n\n</Callout>",
		[]Block{
			Custom{Name: "callout"},
			Custom{Name: "callout", Text: "a", Children: []Block{para("a")}},
		},
		Extension{Name: "callout", Tag: "Callout"},
	)
}

// TestFencedCodeInfoTab: a tab separates the info string's first
// word (the language) from its meta, like a space does.
func TestFencedCodeInfoTab(t *testing.T) {
	doc := Parse("```go\tmeta here\nx := 1\n```")
	cb, ok := doc.Blocks[0].(CodeBlock)
	if !ok || cb.Language != "go" || cb.Meta != "meta here" || cb.Code != "x := 1" {
		t.Fatalf("tabbed fence = %#v, want CodeBlock{Language:go Meta:\"meta here\" Code:\"x := 1\"}", doc.Blocks)
	}
	doc = Parse("```chart\tbar\n1,2\n```", Extension{Name: "chart", Language: "chart"})
	c, ok := doc.Blocks[0].(Custom)
	if !ok || c.Name != "chart" || c.Text != "1,2" || c.Attributes["meta"] != "bar" {
		t.Fatalf("tabbed extension fence = %#v, want Custom chart meta=bar", doc.Blocks)
	}
}

func TestCJKFriendlyEmphasisFlanking(t *testing.T) {
	cases := []struct {
		name      string
		src       string
		streaming bool
		want      []Block
	}{
		{
			name: "cjk-colon-inside-bold",
			src:  "**验证：**通过",
			want: []Block{Paragraph{Content: []Inline{Strong{Content: []Inline{Text{"验证："}}}, Text{"通过"}}}},
		},
		{
			name: "cjk-period-inside-bold",
			src:  "**结论。**下一步",
			want: []Block{Paragraph{Content: []Inline{Strong{Content: []Inline{Text{"结论。"}}}, Text{"下一步"}}}},
		},
		{
			name: "cjk-punct-inside-ascii-outside",
			src:  "**验证：**OK",
			want: []Block{Paragraph{Content: []Inline{Strong{Content: []Inline{Text{"验证："}}}, Text{"OK"}}}},
		},
		{
			name: "ascii-punct-inside-cjk-outside",
			src:  "**foo:**通过",
			want: []Block{Paragraph{Content: []Inline{Strong{Content: []Inline{Text{"foo:"}}}, Text{"通过"}}}},
		},
		{
			name: "cjk-parens-around-bold",
			src:  "中文**（重点）**说明",
			want: []Block{Paragraph{Content: []Inline{Text{"中文"}, Strong{Content: []Inline{Text{"（重点）"}}}, Text{"说明"}}}},
		},
		{
			name: "ascii-alnum-before-cjk-parens-bold",
			src:  "v2**（推荐）**说明",
			want: []Block{Paragraph{Content: []Inline{Text{"v2"}, Strong{Content: []Inline{Text{"（推荐）"}}}, Text{"说明"}}}},
		},
		{
			name: "ascii-parens-between-cjk",
			src:  "查看**(重要)**说明",
			want: []Block{Paragraph{Content: []Inline{Text{"查看"}, Strong{Content: []Inline{Text{"(重要)"}}}, Text{"说明"}}}},
		},
		{
			name: "curly-quotes-between-cjk",
			src:  "这是**“重要”**内容",
			want: []Block{Paragraph{Content: []Inline{Text{"这是"}, Strong{Content: []Inline{Text{"“重要”"}}}, Text{"内容"}}}},
		},
		{
			name: "cpp-followed-by-cjk",
			src:  "**C++**语言",
			want: []Block{Paragraph{Content: []Inline{Strong{Content: []Inline{Text{"C++"}}}, Text{"语言"}}}},
		},
		{
			name: "multiple-cjk-bold-runs",
			src:  "**A：**B，**C：**D",
			want: []Block{Paragraph{Content: []Inline{
				Strong{Content: []Inline{Text{"A："}}},
				Text{"B，"},
				Strong{Content: []Inline{Text{"C："}}},
				Text{"D"},
			}}},
		},
		{
			name: "cjk-italic",
			src:  "*验证：*通过",
			want: []Block{Paragraph{Content: []Inline{Emphasis{Content: []Inline{Text{"验证："}}}, Text{"通过"}}}},
		},
		{
			name: "cjk-bold-italic",
			src:  "***验证：***通过",
			want: []Block{Paragraph{Content: []Inline{Emphasis{Content: []Inline{Strong{Content: []Inline{Text{"验证："}}}}}, Text{"通过"}}}},
		},
		{
			name: "cjk-strikethrough",
			src:  "~~验证：~~通过",
			want: []Block{Paragraph{Content: []Inline{Strikethrough{Content: []Inline{Text{"验证："}}}, Text{"通过"}}}},
		},
		{
			name: "cjk-strikethrough-parens",
			src:  "中文~~（旧）~~新",
			want: []Block{Paragraph{Content: []Inline{Text{"中文"}, Strikethrough{Content: []Inline{Text{"（旧）"}}}, Text{"新"}}}},
		},
		{
			name: "japanese-brackets-and-katakana-middle-dot",
			src:  "**「重要」**です、**テスト・**確認",
			want: []Block{Paragraph{Content: []Inline{
				Strong{Content: []Inline{Text{"「重要」"}}},
				Text{"です、"},
				Strong{Content: []Inline{Text{"テスト・"}}},
				Text{"確認"},
			}}},
		},
		{
			name: "korean-hangul",
			src:  "**확인:**통과",
			want: []Block{Paragraph{Content: []Inline{Strong{Content: []Inline{Text{"확인:"}}}, Text{"통과"}}}},
		},
		{
			name: "heading-list-table-link-contexts",
			src:  "# **验证：**标题\n\n- **列表：**项\n\n| 列 |\n|---|\n| **表：**值 |\n\n[**验证：**通过](https://example.com)",
			want: []Block{
				Heading{Level: 1, Anchor: "验证标题", Content: []Inline{Strong{Content: []Inline{Text{"验证："}}}, Text{"标题"}}},
				List{Items: []ListItem{{Children: []Block{Paragraph{Content: []Inline{Strong{Content: []Inline{Text{"列表："}}}, Text{"项"}}}}}}},
				Table{
					Align: []ColumnAlign{AlignNone},
					Head:  []TableCell{{Content: []Inline{Text{"列"}}}},
					Rows:  [][]TableCell{{{Content: []Inline{Strong{Content: []Inline{Text{"表："}}}, Text{"值"}}}}},
				},
				Paragraph{Content: []Inline{Link{URL: "https://example.com", Content: []Inline{Strong{Content: []Inline{Text{"验证："}}}, Text{"通过"}}}}},
			},
		},
		{
			name:      "streaming-cjk-bold",
			src:       "**验证：**通",
			streaming: true,
			want:      []Block{Paragraph{Content: []Inline{Strong{Content: []Inline{Text{"验证："}}}, Text{"通"}}}},
		},
		// Whitespace, underscore, and General Punctuation boundaries that stay literal.
		{
			name: "space-before-closer-stays-literal",
			src:  "**验证： **通过",
			want: []Block{Paragraph{Content: []Inline{Text{"**验证： **通过"}}}},
		},
		{
			name: "space-after-opener-stays-literal",
			src:  "** 验证：**通过",
			want: []Block{Paragraph{Content: []Inline{Text{"** 验证：**通过"}}}},
		},
		{
			name: "ideographic-space-stays-literal",
			src:  "**\u3000验证**",
			want: []Block{Paragraph{Content: []Inline{Text{"**\u3000验证**"}}}},
		},
		{
			name: "cjk-spaced-stars-stay-literal",
			src:  "甲 * 乙 * 丙",
			want: []Block{Paragraph{Content: []Inline{Text{"甲 * 乙 * 丙"}}}},
		},
		{
			name: "underscore-intraword-with-cjk-stays-literal",
			src:  "中文_foo_bar",
			want: []Block{Paragraph{Content: []Inline{Text{"中文_foo_bar"}}}},
		},
		{
			name: "underscore-cjk-punct-intraword-stays-literal",
			src:  "_验证：_通过",
			want: []Block{Paragraph{Content: []Inline{Text{"_验证：_通过"}}}},
		},
		{
			name: "underscore-cjk-parens-intraword-stays-literal",
			src:  "中文_（重点）_说明",
			want: []Block{Paragraph{Content: []Inline{Text{"中文_（重点）_说明"}}}},
		},
		{
			name: "curly-quotes-before-ascii-stays-literal",
			src:  "**“重要”**OK",
			want: []Block{Paragraph{Content: []Inline{Text{"**“重要”**OK"}}}},
		},
		// Pure ASCII / Western CommonMark lock-in cases.
		{
			name: "ascii-colon-inside-no-space-stays-literal",
			src:  "**foo:**bar",
			want: []Block{Paragraph{Content: []Inline{Text{"**foo:**bar"}}}},
		},
		{
			name: "ascii-tilde-colon-inside-no-space-stays-literal",
			src:  "~~foo:~~bar",
			want: []Block{Paragraph{Content: []Inline{Text{"~~foo:~~bar"}}}},
		},
		{
			name: "ascii-parens-italic-stays-literal",
			src:  "a*(b)*c",
			want: []Block{Paragraph{Content: []Inline{Text{"a*(b)*c"}}}},
		},
		{
			name: "ascii-parens-bold-stays-literal",
			src:  "a**(b)**c",
			want: []Block{Paragraph{Content: []Inline{Text{"a**(b)**c"}}}},
		},
		{
			name: "ascii-snake-case-stays-literal",
			src:  "foo_bar_baz",
			want: []Block{Paragraph{Content: []Inline{Text{"foo_bar_baz"}}}},
		},
		{
			name: "ascii-double-underscore-intraword-stays-literal",
			src:  "foo__bar__baz",
			want: []Block{Paragraph{Content: []Inline{Text{"foo__bar__baz"}}}},
		},
		{
			name: "ascii-straight-quotes-intraword-stays-literal",
			src:  `foo**"bar"**baz`,
			want: []Block{Paragraph{Content: []Inline{Text{`foo**"bar"**baz`}}}},
		},
		{
			name: "western-curly-quotes-intraword-stays-literal",
			src:  "foo**“bar”**baz",
			want: []Block{Paragraph{Content: []Inline{Text{"foo**“bar”**baz"}}}},
		},
		{
			name: "ascii-isolated-stars-stay-literal",
			src:  "a * b * c\n\na** **b\n\n**foo **bar",
			want: []Block{
				Paragraph{Content: []Inline{Text{"a * b * c"}}},
				Paragraph{Content: []Inline{Text{"a** **b"}}},
				Paragraph{Content: []Inline{Text{"**foo **bar"}}},
			},
		},
		{
			name: "ascii-colon-inside-with-space-is-bold",
			src:  "**foo:** bar",
			want: []Block{Paragraph{Content: []Inline{Strong{Content: []Inline{Text{"foo:"}}}, Text{" bar"}}}},
		},
		{
			name: "ascii-star-intraword-is-italic",
			src:  "foo*bar*baz",
			want: []Block{Paragraph{Content: []Inline{Text{"foo"}, Emphasis{Content: []Inline{Text{"bar"}}}, Text{"baz"}}}},
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			doc := ParseWith(tc.src, Options{Streaming: tc.streaming})
			if !reflect.DeepEqual(doc.Blocks, tc.want) {
				t.Errorf("ParseWith(%q, streaming=%v)\n got %#v\nwant %#v", tc.src, tc.streaming, doc.Blocks, tc.want)
			}
		})
	}
}

func TestCJKAndUnicodeBareAutolinks(t *testing.T) {
	bareLink := func(u string) Link {
		return Link{URL: u, Content: []Inline{Text{u}}}
	}
	cases := []struct {
		name string
		src  string
		want []Block
	}{
		// Repro cases from #5215.
		{
			name: "list-bold-fullwidth-colon",
			src:  "- **GitHub Release**：https://github.com/rxliuli/instagram-exporter/releases/tag/v0.0.38",
			want: []Block{List{Items: []ListItem{{Children: []Block{Paragraph{Content: []Inline{
				Strong{Content: []Inline{Text{"GitHub Release"}}},
				Text{"："},
				bareLink("https://github.com/rxliuli/instagram-exporter/releases/tag/v0.0.38"),
			}}}}}}},
		},
		{
			name: "fullwidth-parens-around-url",
			src:  "链接（https://example.com/path）结束",
			want: []Block{Paragraph{Content: []Inline{
				Text{"链接（"},
				bareLink("https://example.com/path"),
				Text{"）结束"},
			}}},
		},
		{
			name: "ascii-colon-before-url",
			src:  "URL:https://example.com/path",
			want: []Block{Paragraph{Content: []Inline{
				Text{"URL:"},
				bareLink("https://example.com/path"),
			}}},
		},
		{
			name: "trailing-cjk-period",
			src:  "见 https://example.com/path。",
			want: []Block{Paragraph{Content: []Inline{
				Text{"见 "},
				bareLink("https://example.com/path"),
				Text{"。"},
			}}},
		},
		{
			name: "trailing-cjk-comma-and-prose",
			src:  "见 https://example.com/path，继续",
			want: []Block{Paragraph{Content: []Inline{
				Text{"见 "},
				bareLink("https://example.com/path"),
				Text{"，继续"},
			}}},
		},
		// Direct CJK text boundaries (Han, Hiragana, Katakana, Hangul).
		{
			name: "han-before-url",
			src:  "访问https://example.com/path",
			want: []Block{Paragraph{Content: []Inline{
				Text{"访问"},
				bareLink("https://example.com/path"),
			}}},
		},
		{
			name: "hiragana-before-url",
			src:  "こちらhttps://example.com/jp",
			want: []Block{Paragraph{Content: []Inline{
				Text{"こちら"},
				bareLink("https://example.com/jp"),
			}}},
		},
		{
			name: "katakana-before-url",
			src:  "リンクhttps://example.com/jp",
			want: []Block{Paragraph{Content: []Inline{
				Text{"リンク"},
				bareLink("https://example.com/jp"),
			}}},
		},
		{
			name: "hangul-before-url",
			src:  "링크https://example.com/kr",
			want: []Block{Paragraph{Content: []Inline{
				Text{"링크"},
				bareLink("https://example.com/kr"),
			}}},
		},
		// CJK brackets, punctuation, multiple links, www., and emphasis.
		{
			name: "cjk-lenticular-brackets",
			src:  "【https://example.com/path】",
			want: []Block{Paragraph{Content: []Inline{
				Text{"【"},
				bareLink("https://example.com/path"),
				Text{"】"},
			}}},
		},
		{
			name: "japanese-corner-brackets",
			src:  "「https://ja.wikipedia.org/wiki/東京」を参照",
			want: []Block{Paragraph{Content: []Inline{
				Text{"「"},
				bareLink("https://ja.wikipedia.org/wiki/東京"),
				Text{"」を参照"},
			}}},
		},
		{
			name: "multiple-urls-with-cjk-punctuation",
			src:  "参见https://a.com/1，https://b.com/2。",
			want: []Block{Paragraph{Content: []Inline{
				Text{"参见"},
				bareLink("https://a.com/1"),
				Text{"，"},
				bareLink("https://b.com/2"),
				Text{"。"},
			}}},
		},
		{
			name: "ideographic-comma-between-urls",
			src:  "https://a.com、https://b.com",
			want: []Block{Paragraph{Content: []Inline{
				bareLink("https://a.com"),
				Text{"、"},
				bareLink("https://b.com"),
			}}},
		},
		{
			name: "trailing-fullwidth-open-paren",
			src:  "详见 https://example.com/path（需登录）",
			want: []Block{Paragraph{Content: []Inline{
				Text{"详见 "},
				bareLink("https://example.com/path"),
				Text{"（需登录）"},
			}}},
		},
		{
			name: "www-between-fullwidth-colon-and-period",
			src:  "网址：www.example.com/path。",
			want: []Block{Paragraph{Content: []Inline{
				Text{"网址："},
				Link{URL: "http://www.example.com/path", Content: []Inline{Text{"www.example.com/path"}}},
				Text{"。"},
			}}},
		},
		{
			name: "bold-url-before-fullwidth-colon",
			src:  "**https://example.com**：说明",
			want: []Block{Paragraph{Content: []Inline{
				Strong{Content: []Inline{bareLink("https://example.com")}},
				Text{"：说明"},
			}}},
		},
		// Unicode spaces, quotes, and ASCII brackets.
		{
			name: "ideographic-spaces",
			src:  "见\u3000https://example.com/path\u3000继续",
			want: []Block{Paragraph{Content: []Inline{
				Text{"见\u3000"},
				bareLink("https://example.com/path"),
				Text{"\u3000继续"},
			}}},
		},
		{
			name: "nbsp-spaces",
			src:  "见\u00a0https://example.com/path\u00a0next",
			want: []Block{Paragraph{Content: []Inline{
				Text{"见\u00a0"},
				bareLink("https://example.com/path"),
				Text{"\u00a0next"},
			}}},
		},
		{
			name: "curly-quotes",
			src:  "“https://example.com/path”",
			want: []Block{Paragraph{Content: []Inline{
				Text{"“"},
				bareLink("https://example.com/path"),
				Text{"”"},
			}}},
		},
		{
			name: "guillemets",
			src:  "«https://example.com/path»",
			want: []Block{Paragraph{Content: []Inline{
				Text{"«"},
				bareLink("https://example.com/path"),
				Text{"»"},
			}}},
		},
		{
			name: "ascii-square-brackets",
			src:  "[https://example.com/path]",
			want: []Block{Paragraph{Content: []Inline{
				Text{"["},
				bareLink("https://example.com/path"),
				Text{"]"},
			}}},
		},
		{
			name: "ascii-curly-braces",
			src:  "{https://example.com/path}",
			want: []Block{Paragraph{Content: []Inline{
				Text{"{"},
				bareLink("https://example.com/path"),
				Text{"}"},
			}}},
		},
		{
			name: "balanced-brackets-inside-ascii-brackets",
			src:  "see [https://example.com/api?a[0]=1]",
			want: []Block{Paragraph{Content: []Inline{
				Text{"see ["},
				bareLink("https://example.com/api?a[0]=1"),
				Text{"]"},
			}}},
		},
		{
			name: "balanced-braces-in-url",
			src:  "https://example.com/users/{id}",
			want: []Block{Paragraph{Content: []Inline{
				bareLink("https://example.com/users/{id}"),
			}}},
		},
		// Valid Unicode IRIs and balanced ASCII parentheses.
		{
			name: "iri-han-path-with-cjk-period",
			src:  "查看 https://zh.wikipedia.org/wiki/北京。",
			want: []Block{Paragraph{Content: []Inline{
				Text{"查看 "},
				bareLink("https://zh.wikipedia.org/wiki/北京"),
				Text{"。"},
			}}},
		},
		{
			name: "iri-with-balanced-ascii-parens-inside-cjk-parens",
			src:  "链接（https://zh.wikipedia.org/wiki/北京_(消歧义)）结束",
			want: []Block{Paragraph{Content: []Inline{
				Text{"链接（"},
				bareLink("https://zh.wikipedia.org/wiki/北京_(消歧义)"),
				Text{"）结束"},
			}}},
		},
		{
			name: "iri-hangul-path-after-colon",
			src:  "링크:https://ko.wikipedia.org/wiki/서울。",
			want: []Block{Paragraph{Content: []Inline{
				Text{"링크:"},
				bareLink("https://ko.wikipedia.org/wiki/서울"),
				Text{"。"},
			}}},
		},
		{
			name: "iri-idn-host",
			src:  "https://中文.测试/路径，继续",
			want: []Block{Paragraph{Content: []Inline{
				bareLink("https://中文.测试/路径"),
				Text{"，继续"},
			}}},
		},
		{
			name: "balanced-ascii-parens-wrapped-in-ascii-parens",
			src:  "(https://en.wikipedia.org/wiki/Go_(programming_language))",
			want: []Block{Paragraph{Content: []Inline{
				Text{"("},
				bareLink("https://en.wikipedia.org/wiki/Go_(programming_language)"),
				Text{")"},
			}}},
		},
		{
			name: "ascii-trailing-punct-before-fullwidth-paren",
			src:  "（https://example.com/path.）",
			want: []Block{Paragraph{Content: []Inline{
				Text{"（"},
				bareLink("https://example.com/path"),
				Text{".）"},
			}}},
		},
		// Non-boundaries and invalid URLs stay literal.
		{
			name: "ascii-letter-not-boundary",
			src:  "foohttps://example.com",
			want: []Block{Paragraph{Content: []Inline{Text{"foohttps://example.com"}}}},
		},
		{
			name: "ascii-letter-before-www-not-boundary",
			src:  "mywww.example.com",
			want: []Block{Paragraph{Content: []Inline{Text{"mywww.example.com"}}}},
		},
		{
			name: "ascii-slash-not-boundary",
			src:  "a/https://example.com",
			want: []Block{Paragraph{Content: []Inline{Text{"a/https://example.com"}}}},
		},
		{
			name: "ascii-equals-not-boundary",
			src:  "a=https://example.com",
			want: []Block{Paragraph{Content: []Inline{Text{"a=https://example.com"}}}},
		},
		{
			name: "empty-host-before-cjk-period",
			src:  "见 https://。",
			want: []Block{Paragraph{Content: []Inline{Text{"见 https://。"}}}},
		},
		{
			name: "dotless-host-before-cjk-period",
			src:  "见 https://example。",
			want: []Block{Paragraph{Content: []Inline{Text{"见 https://example。"}}}},
		},
		{
			name: "dot-only-in-path-not-host",
			src:  "见 https://example/index.html。",
			want: []Block{Paragraph{Content: []Inline{Text{"见 https://example/index.html。"}}}},
		},
		{
			name: "localhost-with-port-and-path-after-fullwidth-colon",
			src:  "**打开画板**：http://localhost:27319/artboard/c4FKxE1dkoo8Z9G0kF3Xn",
			want: []Block{Paragraph{Content: []Inline{
				Strong{Content: []Inline{Text{"打开画板"}}},
				Text{"："},
				bareLink("http://localhost:27319/artboard/c4FKxE1dkoo8Z9G0kF3Xn"),
			}}},
		},
		{
			name: "localhost-bare-before-cjk-period",
			src:  "见 https://localhost。",
			want: []Block{Paragraph{Content: []Inline{
				Text{"见 "},
				bareLink("https://localhost"),
				Text{"。"},
			}}},
		},
		{
			name: "localhost-uppercase-with-port",
			src:  "http://LOCALHOST:3000/api/v1",
			want: []Block{Paragraph{Content: []Inline{
				bareLink("http://LOCALHOST:3000/api/v1"),
			}}},
		},
		{
			name: "ipv6-loopback-with-port-and-path",
			src:  "Open http://[::1]:27319/artboard/c4FKxE1dkoo8Z9G0kF3Xn now",
			want: []Block{Paragraph{Content: []Inline{
				Text{"Open "},
				bareLink("http://[::1]:27319/artboard/c4FKxE1dkoo8Z9G0kF3Xn"),
				Text{" now"},
			}}},
		},
		{
			name: "ipv6-loopback-wrapped-in-brackets",
			src:  "[http://[::1]]",
			want: []Block{Paragraph{Content: []Inline{
				Text{"["},
				bareLink("http://[::1]"),
				Text{"]"},
			}}},
		},
		{
			name: "single-label-host-with-port",
			src:  "Dashboard: http://devbox:8080/status.",
			want: []Block{Paragraph{Content: []Inline{
				Text{"Dashboard: "},
				bareLink("http://devbox:8080/status"),
				Text{"."},
			}}},
		},
		{
			name: "localhost-with-userinfo-and-port",
			src:  "http://admin:secret@localhost:8080/panel",
			want: []Block{Paragraph{Content: []Inline{
				bareLink("http://admin:secret@localhost:8080/panel"),
			}}},
		},
		{
			name: "invalid-port-rejected",
			src:  "http://localhost:99999/test http://localhost:abc/test http://:3000/test",
			want: []Block{Paragraph{Content: []Inline{Text{"http://localhost:99999/test http://localhost:abc/test http://:3000/test"}}}},
		},
		{
			name: "malformed-ipv6-rejected",
			src:  "http://[::1 http://[not-ipv6]:8080 http://[127.0.0.1]:8080",
			want: []Block{Paragraph{Content: []Inline{Text{"http://[::1 http://[not-ipv6]:8080 http://[127.0.0.1]:8080"}}}},
		},
		{
			name: "www-dotless-host-rejected",
			src:  "www.localhost www.foo/bar.html",
			want: []Block{Paragraph{Content: []Inline{Text{"www.localhost www.foo/bar.html"}}}},
		},
		{
			name: "empty-host-after-colon",
			src:  "URL:https://",
			want: []Block{Paragraph{Content: []Inline{Text{"URL:https://"}}}},
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			doc := ParseWith(tc.src, Options{})
			if !reflect.DeepEqual(doc.Blocks, tc.want) {
				t.Errorf("ParseWith(%q)\n got %#v\nwant %#v", tc.src, doc.Blocks, tc.want)
			}
		})
	}

	// CJK bare autolink with a backtick stays aligned between bracketMatches and tokenizeInlines.
	if got := Parse("[a](https://e.com)链接：https://example.com/`p [b](https://e.com) `z`").PlainText(); got != "a链接：https://example.com/`p b z" {
		t.Fatalf("cjk bare autolink backtick plain text = %q, want %q", got, "a链接：https://example.com/`p b z")
	}
}
