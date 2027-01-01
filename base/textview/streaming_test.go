package textview

import (
	"reflect"
	"strings"
	"testing"
)

func checkRepair(t *testing.T, cases [][2]string) {
	t.Helper()
	for _, c := range cases {
		if got := RepairStreaming(c[0]); got != c[1] {
			t.Errorf("RepairStreaming(%q) = %q, want %q", c[0], got, c[1])
		}
	}
}

func TestRepairEmphasis(t *testing.T) {
	checkRepair(t, [][2]string{
		{"Some **bold", "Some **bold**"},
		{"Some *it", "Some *it*"},
		{"Some __bold", "Some __bold__"},
		{"Some _it", "Some _it_"},
		{"Some ~~gone", "Some ~~gone~~"},
		{"**bold *both", "**bold *both***"},
		{"***both", "***both***"},
		{"**done** and *open", "**done** and *open*"},
		{"**done**", "**done**"},
		{"snake_case_name", "snake_case_name"},
		{"2 * 3 * 4", "2 * 3 * 4"},
		{"- item\n- **bo", "- item\n- **bo**"},
		{"**bold ", "**bold**"},
		{"Text **", "Text"},
		{"Text **bold** *", "Text **bold**"},
		{`escaped \*star`, `escaped \*star`},
		{"Costs $5 and *more", "Costs $5 and *more*"},
	})
}

func TestRepairManyTrailingMarkerRuns(t *testing.T) {
	src := "a" + strings.Repeat(" *", 30_000)
	if got := RepairStreaming(src); got != "a" {
		t.Fatalf("RepairStreaming(30k trailing *) = %q, want %q", got, "a")
	}
	checkRepair(t, [][2]string{
		{"a ** __ ~~ *", "a"},
		{"a **b ** *", "a **b**"},
		{"`a ** *", "`a ** *`"},
	})
}

func TestRepairHalfTypedClosers(t *testing.T) {
	checkRepair(t, [][2]string{
		{"**bold*", "**bold**"},
		{"Some ~~del~", "Some ~~del~~"},
		{"__bold_", "__bold__"},
		{"Formula $$x$", "Formula $$x$$"},
		{"**a ~~b~", "**a ~~b~~**"},
		{"``b`c`", "``b`c``"},
		{"x ```a`` b`", "x ```a`` b```"},
		// A run that closed something stays.
		{"**a *b*", "**a *b***"},
		{"***both**", "***both***"},
		{"*a* b*", "*a* b*"},
	})
}

func TestRepairCode(t *testing.T) {
	checkRepair(t, [][2]string{
		{"Use `cod", "Use `cod`"},
		{"Use `", "Use"},
		{"Use `a*b` and **x", "Use `a*b` and **x**"},
		{"**bold `code", "**bold `code`**"},
		{"``a ` b", "``a ` b``"},
		// In a fence nothing changes: it runs to the end.
		{"```go\na := **b", "```go\na := **b"},
		{"> ```\n> **x", "> ```\n> **x"},
		{"- ~~~\n  *x", "- ~~~\n  *x"},
		// Earlier blocks are complete.
		{"**a\n\nb", "**a\n\nb"},
		{"```\n**x\n```\n**y", "```\n**x\n```\n**y**"},
	})
}

func TestRepairMath(t *testing.T) {
	checkRepair(t, [][2]string{
		{"Formula $$x^2", "Formula $$x^2$$"},
		{"Formula $${a+b}", "Formula $${a+b}$$"},
		{"Inline $x^2", "Inline $x^2$"},
		{"公式$x^2", "公式$x^2$"},
		{"Costs $5 and more", "Costs $5 and more"},
		{"$$\nx^2", "$$\nx^2"},
		{"> $$\n> x **y", "> $$\n> x **y"},
		{"$$\nx\n$$\nSo $y", "$$\nx\n$$\nSo $y$"},
		{"Text $", "Text $"},
		{"**bold $x", "**bold $x$**"},
		// Single-dollar template interpolations and word-attached dollars stay literal.
		{"Use ${task().id} here", "Use ${task().id} here"},
		{"`testID={`task-progress-${task().id}`}` and `ui.Progress`", "`testID={`task-progress-${task().id}`}` and `ui.Progress`"},
		{"Check foo$bar in code", "Check foo$bar in code"},
		// An unclosed `$` before a code span must not close across the code span.
		{"Set $HOME and `nsgo check`", "Set $HOME and `nsgo check`"},
		{"Set $HOME and `nsgo", "Set $HOME and `nsgo`"},
		{"**bold $HOME and `code`", "**bold $HOME and `code`**"},
		// Already closed math before a code span stays intact.
		{"Value $x^2$ and `code`", "Value $x^2$ and `code`"},
		{"Set $HOME and `code` and $x^2", "Set $HOME and `code` and $x^2$"},
		// Explicitly closed `${...}$` or word-attached `$...$` followed by punctuation or CJK stays closed.
		{"Use ${a+b}$.", "Use ${a+b}$."},
		{"Use ${a+b}$, and more", "Use ${a+b}$, and more"},
		{"公式${a+b}$的", "公式${a+b}$的"},
		{"Check foo$(a+1)$.", "Check foo$(a+1)$."},
		{"Set $HOME and ${a+b}$.", "Set $HOME and ${a+b}$."},
	})

	// Explicit closed `${...}$` still parses as math even though streaming does
	// not speculatively close `${...`, including before punctuation.
	doc := ParseWith("Use ${a+b}$ here", Options{Streaming: true})
	want := []Block{Paragraph{Content: []Inline{Text{"Use "}, Math{TeX: "{a+b}"}, Text{" here"}}}}
	if !reflect.DeepEqual(doc.Blocks, want) {
		t.Errorf("ParseWith(closed ${a+b}$) = %#v, want %#v", doc.Blocks, want)
	}
	docPunct := ParseWith("Use ${a+b}$.", Options{Streaming: true})
	wantPunct := []Block{Paragraph{Content: []Inline{Text{"Use "}, Math{TeX: "{a+b}"}, Text{"."}}}}
	if !reflect.DeepEqual(docPunct.Blocks, wantPunct) {
		t.Errorf("ParseWith(closed ${a+b}$.) = %#v, want %#v", docPunct.Blocks, wantPunct)
	}
	if !isTableLineClean("| ${a+b}$. | ok |") {
		t.Errorf("isTableLineClean(| ${a+b}$. | ok |) = false, want true")
	}

	// Regression: nested backticks with `${...}` and subsequent code spans must
	// not swallow the rest of the paragraph into an inline Math node.
	nested := "原因在于 `ProgressBar.TestID` 是静态 `string` 字段，而我们在 JSX 里写了 `testID={`task-progress-${task().id}`}`（之前 `ui.Progress` 也写了 `accessibilityLabel={task().name}`）；`nsgo-tsx` 看到静态字段读取了响应式 `task()`。"
	streamDoc := ParseWith(nested, Options{Streaming: true})
	plainDoc := ParseWith(nested, Options{Streaming: false})
	if !reflect.DeepEqual(streamDoc, plainDoc) {
		t.Errorf("streaming parse diverged from non-streaming:\n got %#v\nwant %#v", streamDoc, plainDoc)
	}
}

func TestRepairTeX(t *testing.T) {
	checkRepair(t, [][2]string{
		{`Euler \(e^{i`, `Euler \(e^{i\)`},
		{`Display \[x^2`, `Display \[x^2\]`},
		{"\\[\nx = 1\n+ 2", "\\[\nx = 1\n+ 2\n\\]"},
		{`Opened \(`, "Opened"},
		// Half-arrived closer: odd trailing backslash is the closer starting.
		{`Note\[1\`, `Note\[1\]`},
		{`Euler \(e^{i\`, `Euler \(e^{i\)`},
		{`Opened \(\`, "Opened"},
		// Even trailing backslashes are TeX's line break.
		{`\[a \\`, `\[a \\\]`},
		{`Done \(x\) and **b`, `Done \(x\) and **b**`},
		// Inside a formula, markers are TeX's.
		{`\(a*b`, `\(a*b\)`},
		{`\(a_1\) x`, `\(a_1\) x`},
		{"`\\(` code", "`\\(` code"},
	})
}

func TestRepairLinksAndTags(t *testing.T) {
	checkRepair(t, [][2]string{
		{"See [the docs](https://exa", "See the docs"},
		{"See [the docs", "See the docs"},
		// Closed at the end, where `(` may arrive next: show as its text.
		{"See [the docs]", "See the docs"},
		{"See [the docs] now", "See [the docs] now"},
		{"See [a](b) [c]", "See [a](b) c"},
		{"An image ![alt]", "An image"},
		{"`[x]`", "`[x]`"},
		// Footnote reference and alert marker stay intact.
		{"Note[^1]", "Note[^1]"},
		{"> [!NOTE]", "> [!NOTE]"},
		{"See [a](b) and [c](d", "See [a](b) and c"},
		{"An image ![alt](http://x", "An image"},
		{"An image ![al", "An image"},
		{"Note[^1", "Note"},
		{"[", ""},
		{"Some <di", "Some"},
		{`Some <a href="x`, "Some"},
		{"a < b", "a < b"},
		{"Visit <https://exa", "Visit"},
		{"<b>x</b>", "<b>x</b>"},
		{"`[x`", "`[x`"},
	})
}

func TestRepairTables(t *testing.T) {
	checkRepair(t, [][2]string{
		{"| a | b |\n| -", "| a | b |\n| --- | --- |"},
		{"| a | b |\n|:-", "| a | b |\n| :--- | --- |"},
		{"| a | b |\n| --- | --: |", "| a | b |\n| --- | ---: |"},
		{"| a | b |\n|", "| a | b |"},
		{"| a | b |\n| --- | --- |\n| 1 |", "| a | b |\n| --- | --- |\n| 1 |"},
		// A line of - not yet ended is held: a rule, an item or text later.
		{"Title\n---", "Title"},
		{"Title\n---\n", "Title\n---\n"},
	})
}

func TestRepairTableHeaderTrailingEscapedPipe(t *testing.T) {
	for _, header := range []string{
		`Left | Right\|`,
		`| Left | Right\|`,
		`Left | Right|`,
		`Left | Right\\|`,
	} {
		want := Parse(header + "\n| --- | --- |")
		got := ParseWith(header+"\n| --", Options{Streaming: true})
		if !reflect.DeepEqual(got, want) {
			t.Errorf("header %q:\n got %#v\nwant %#v", header, got, want)
		}
	}
	if got := cells(`\|`); !reflect.DeepEqual(got, []string{`\|`}) {
		t.Errorf(`cells("\|") = %#v`, got)
	}
}

func TestRepairNeverPanics(t *testing.T) {
	for _, in := range []string{
		"", "*", "**", "***", "_", "`", "``", "$", "$$", "~~", "[", "![", "<", "](", `\`,
		"| \n-", "中文**粗", "**中文", "é*", "\n\n\n", "> ", "1. ", "- [", "a\\", "`\\",
	} {
		RepairStreaming(in)
	}
	checkRepair(t, [][2]string{{"中文**粗", "中文**粗**"}})
}

func FuzzRepairStreaming(f *testing.F) {
	for _, s := range []string{"**a `b", "[x](y", "| a |\n| -", "```\n*x"} {
		f.Add(s)
	}
	f.Fuzz(func(t *testing.T, s string) { RepairStreaming(s) })
}

// A repaired reply parses as the finished one does.
func TestRepairParsesAsFinished(t *testing.T) {
	for _, c := range [][2]string{
		{"Some **bold", "Some **bold**"},
		{"See [the docs](https://exa", "See the docs"},
		{"| a | b |\n| -", "| a | b |\n| --- | --- |"},
		{"Inline $x^2", "Inline $x^2$"},
		{"Formula $$x^2", "Formula $$x^2$$"},
		{"So \\(x", "So $x$"},
	} {
		got, want := Parse(RepairStreaming(c[0])), Parse(c[1])
		if !equal(got, want) {
			t.Errorf("Parse(RepairStreaming(%q)) = %#v, want %#v", c[0], got, want)
		}
	}
}

// No prefix of a reply streamed word by word shows its markers as text,
// except a table's header before its delimiter row, which no one can tell
// from text yet.
func TestRepairEveryPrefix(t *testing.T) {
	reply := "Some **bold words**, *emphasis*, `inline code` and a [link](https://nsgo.dev).\n\n" +
		"- An item with ~~struck words~~\n\n| Name | Value |\n|---|--:|\n| a | 1 |\n\nDone."
	words := strings.SplitAfter(reply, " ")
	for i := range words {
		prefix := strings.Join(words[:i+1], "")
		text := Parse(RepairStreaming(prefix)).PlainText()
		if strings.ContainsAny(text, "*`[]~") {
			t.Errorf("%q shows %q", prefix, text)
		}
	}
}

// A last line whose meaning the next characters decide is held back
// until it ends.
func TestRepairHoldsUndecidedLines(t *testing.T) {
	checkRepair(t, [][2]string{
		{"para\n\n-", "para\n\n"},
		{"- one\n-", "- one"},
		{"- one\n- ", "- one"},
		{"1. one\n2.", "1. one"},
		{"1. one\n2", "1. one"},
		{"> -", ""},
		{"- **one\n-", "- **one**"},
		{"Title\n--", "Title"},
		{"Title\n==", "Title"},
		{"Text\n- **", "Text"},
		// Unfinished task boxes on a list item line.
		{"- one\n- [", "- one"},
		{"- one\n- [x", "- one"},
		{"- one\n- [X]", "- one"},
		{"- one\n- [ ]", "- one"},
		{"- one\n- [x] ", "- one"},
		{"1. one\n2. [x]", "1. one"},
		{"> - [x", ""},
		{"- [x] **", ""},
		{"- one\n- [x] t", "- one\n- [x] t"},
		{"- [x]\n", "- [x]\n"},
		// Not a task box: an item's link or a paragraph's brackets.
		{"- [link", "- link"},
		{"[x", "x"},
		// Ended, it is what it is.
		{"para\n\n-\n", "para\n\n-\n"},
		{"Title\n--\n", "Title\n--\n"},
		// Text that only starts with digits shows.
		{"2026 was", "2026 was"},
		{"- item", "- item"},
	})
}

func TestRepairHoldsFences(t *testing.T) {
	checkRepair(t, [][2]string{
		{"```pyth", ""},
		{"Intro **bold\n```py", "Intro **bold**"},
		{"Look:\n```pyth", "Look:"},
		{"Look:\n```", "Look:"},
		{"- ```", ""},
		{"```go\nx := 1\n``", "```go\nx := 1"},
		{"````\nx\n```", "````\nx"},
		{"~~~\nx\n~", "~~~\nx"},
		{"```go\nx := 1\n", "```go\nx := 1\n"},
		{"```go\nx := 1\n```", "```go\nx := 1\n```"},
	})
}

func TestRepairManyCodeSpansLinear(t *testing.T) {
	spans := strings.Repeat("`a` x ", 2_000)
	if got := RepairStreaming(spans); got != spans {
		t.Fatal("complete spans were modified")
	}
	if got := RepairStreaming(spans + "**b"); got != spans+"**b**" {
		t.Fatal("open bold after 2000 code spans was not closed")
	}
	if got := RepairStreaming(spans + "[c](htt"); got != spans+"c" {
		t.Fatal("open link after 2000 code spans was not repaired")
	}
}

func TestRepairLeavesStarsInsideWords(t *testing.T) {
	checkRepair(t, [][2]string{
		{"a*b", "a*b"},
		{"x*y and *more", "x*y and *more*"},
	})
}

func TestRepairHoldsHeadingMarkers(t *testing.T) {
	checkRepair(t, [][2]string{
		// A heading's markers alone: no empty heading until its text arrives.
		{"para\n\n#", "para\n\n"},
		{"para\n\n###", "para\n\n"},
		{"para\n\n### ", "para\n\n"},
		{"para\n\n###\t", "para\n\n"},
		{"para\n\n######", "para\n\n"},
		{"para\n#", "para"},
		{"> - ##", ""},
		{"### **", ""},
		{"```\ncode\n```\n###", "```\ncode\n```\n"},
		{"### T", "### T"},
		{"#######", "#######"},
		{"#tag", "#tag"},
		// Ended, the line means what it says.
		{"- one\n-\n", "- one\n-\n"},
		{"#\n", "#\n"},
		// A line that had ended before a held one stays.
		{"Title\n---\n#", "Title\n---"},
		{"---\n#", "---"},
		{"#\n#", "#"},
		{"#\n**", "#"},
		{"- one\n-\n-", "- one\n-"},
		{"[a\n- **", "a"},
		{"[a\n### **", "a"},
		{"#\n```py", "#"},
		{"Title\n---\n```py", "Title\n---"},
		// Indented code: its hashes are no heading's markers.
		{"    #", "    #"},
		{"    x\n    ###", "    x\n    ###"},
		{"\t###", "\t###"},
		{"   ###", ""},
	})
}

func TestStreamedHeadingMarkersNeverFlashEmptyHeadings(t *testing.T) {
	for _, tc := range []struct {
		source string
		level  int
	}{
		{"Intro\n\n### Title", 3},
		{"```\ncode\n```\n## Title", 2},
	} {
		stream := NewMarkdownStream(Options{Streaming: true})
		for i := 1; i <= len(tc.source); i++ {
			prefix := tc.source[:i]
			for _, doc := range []Document{
				ParseWith(prefix, Options{Streaming: true}),
				stream.Update(prefix),
			} {
				type h struct {
					level int
					n     int
				}
				var got []h
				for _, b := range doc.Blocks {
					if hd, ok := b.(Heading); ok {
						got = append(got, h{hd.Level, len(hd.Content)})
					}
				}
				var want []h
				if strings.Contains(prefix, "# T") {
					want = []h{{tc.level, 1}}
				}
				if !reflect.DeepEqual(got, want) {
					t.Fatalf("prefix %q: headings = %+v, want %+v", prefix, got, want)
				}
			}
		}
	}
	// Finished, CommonMark as written.
	doc := Parse("###")
	if len(doc.Blocks) != 1 {
		t.Fatalf("Parse(\"###\") blocks = %#v, want 1 heading", doc.Blocks)
	}
	if hd, ok := doc.Blocks[0].(Heading); !ok || hd.Level != 3 || len(hd.Content) != 0 {
		t.Fatalf("Parse(\"###\") = %#v, want empty level-3 heading", doc.Blocks[0])
	}
}

func TestTableGridTracksAndRowCache(t *testing.T) {
	tr := formatTableTracks([]float64{22, 2}, 10)
	// Column 0: content=22 -> floor=min(24, clamp(11,8,14))=11em=110px, share=24fr.
	// Column 1: content=2  -> floor=min(4, 8)=4em=40px, share=4fr.
	wantTracks := "minmax(110.00px, 24.00fr) minmax(40.00px, 4.00fr)"
	wantShrink := "minmax(0px, 24.00fr) minmax(0px, 4.00fr)"
	if tr.tracks != wantTracks || tr.shrink != wantShrink || tr.total != 150 {
		t.Fatalf("formatTableTracks = %+v, want tracks %q shrink %q total 150", tr, wantTracks, wantShrink)
	}
	for _, tc := range []struct {
		content, want float64
	}{
		{2, 4},
		{12, 8},
		{22, 11},
		{60, 14},
		{120, 14},
	} {
		if got := columnFloorEm(tc.content); got != tc.want {
			t.Errorf("columnFloorEm(%v) = %v, want %v", tc.content, got, tc.want)
		}
	}

	// tableRowCache reuses settled prefix rows, restores maxima on tail shrink
	// or truncation, and matches full tableGridTracks on every step.
	var cache tableRowCache
	tbl := Table{
		Head: []TableCell{{Content: []Inline{Text{Text: "Name"}}}, {Content: []Inline{Text{Text: "Notes"}}}},
		Rows: [][]TableCell{
			{{Content: []Inline{Text{Text: "alpha"}}}, {Content: []Inline{Text{Text: "short"}}}},
			{{Content: []Inline{Text{Text: "beta"}}}, {Content: []Inline{Text{Text: "a much wider cell than before"}}}},
		},
	}
	checkMatches := func(step string) {
		t.Helper()
		got := formatTableTracks(cache.update(tbl), 14)
		want := tableGridTracks(tbl, 14)
		if got != want {
			t.Fatalf("%s: cached tracks = %+v, want %+v", step, got, want)
		}
	}
	checkMatches("initial")
	firstRowPtr := &cache.rows[1].cells[0]
	// Narrowing the last row restores row 1's maxima without rescanning row 1.
	tbl.Rows[1] = []TableCell{{Content: []Inline{Text{Text: "beta"}}}, {Content: []Inline{Text{Text: "tiny"}}}}
	checkMatches("narrowed tail")
	if &cache.rows[1].cells[0] != firstRowPtr {
		t.Fatal("row 1 cache entry was not reused")
	}
	// Truncating back to the header restores header widths.
	tbl.Rows = nil
	checkMatches("truncated")
	if len(cache.rows) != 1 {
		t.Fatalf("cached rows after truncate = %d, want 1", len(cache.rows))
	}
}
