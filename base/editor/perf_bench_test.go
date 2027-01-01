package editor

import (
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/nsgo-dev/nsgo/base/internal/syntax"
	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/nsgotest"
)

func buildGoFile(lines int) string {
	var sb strings.Builder
	sb.Grow(lines * 64)
	sb.WriteString("package demo\n\nimport \"strings\"\n\n")
	for i := range lines {
		switch i % 6 {
		case 0:
			fmt.Fprintf(&sb, "// handleItem%d processes an incoming record and validates its fields.\n", i)
		case 1:
			fmt.Fprintf(&sb, "func handleItem%d(name string, count int) (string, bool) {\n", i)
		case 2:
			fmt.Fprintf(&sb, "\tif count <= 0 || strings.TrimSpace(name) == \"\" {\n")
		case 3:
			fmt.Fprintf(&sb, "\t\treturn \"\", false // invalid needle_%d input\n", i%50)
		case 4:
			fmt.Fprintf(&sb, "\t}\n")
		case 5:
			fmt.Fprintf(&sb, "\treturn strings.ToLower(name) + \"_ok\", true\n}\n")
		}
	}
	return sb.String()
}

func BenchmarkEditorWrapLayout5kLines(b *testing.B) {
	r := newRope(buildGoFile(5000))
	b.ReportAllocs()
	for b.Loop() {
		d := layoutWith(r, nil, nil, 60, 4, nil, nil, 2)
		if d.count() < 5000 {
			b.Fatal("unexpected row count")
		}
	}
}

func BenchmarkEditorSearch5kLines(b *testing.B) {
	r := newRope(buildGoFile(5000))

	cases := []struct {
		name string
		q    Search
	}{
		{"LiteralCaseInsensitive", Search{Query: "needle_13"}},
		{"LiteralCaseSensitive", Search{Query: "strings.ToLower", CaseSensitive: true}},
		{"WholeWord", Search{Query: "return", WholeWord: true}},
		{"Regex", Search{Query: `needle_\d+`, Regex: true}},
	}
	for _, tc := range cases {
		b.Run(tc.name, func(b *testing.B) {
			re, err := compile(tc.q)
			if err != nil {
				b.Fatal(err)
			}
			b.ReportAllocs()
			for b.Loop() {
				m := findAll(r, re, nil)
				if len(m) == 0 {
					b.Fatal("expected matches")
				}
			}
		})
	}
}

func BenchmarkEditorSearch5kLinesUnicode(b *testing.B) {
	var sb strings.Builder
	sb.Grow(5000 * 72)
	for i := range 5000 {
		switch i % 4 {
		case 0:
			fmt.Fprintf(&sb, "// 行 %d — 处理记录并校验字段\n", i)
		case 1:
			fmt.Fprintf(&sb, "func item%d(name string) string { return name } // 状态 ✓\n", i)
		case 2:
			fmt.Fprintf(&sb, "\t// note: needle_%d — 匹配测试\n", i%50)
		case 3:
			fmt.Fprintf(&sb, "\treturn \"ok — %d\"\n", i)
		}
	}
	r := newRope(sb.String())
	re, err := compile(Search{Query: "needle_14"})
	if err != nil {
		b.Fatal(err)
	}
	b.ReportAllocs()
	for b.Loop() {
		m := findAll(r, re, nil)
		if len(m) == 0 {
			b.Fatal("expected matches")
		}
	}
}

func BenchmarkEditorRowSpansHighlighted(b *testing.B) {
	doc := buildGoFile(2000)
	ref := &Ref{}
	app := nsgotest.Start(b, func(cx *core.Scope) core.Node {
		return Editor{
			Ref:          ref,
			DefaultValue: doc,
			Language:     "go",
			Style:        core.Style{Width: core.Pt(600), Height: core.Pt(400)},
		}
	})
	app.Settle()
	e := ref.e
	// Populate highlighter synchronously for deterministic measurement.
	r := e.st.r()
	lines := make([]string, 200)
	for i := range lines {
		lines[i] = r.line(i)
	}
	e.hl.take(0, syntax.LexLines(e.hl.lexer, lines))

	b.ReportAllocs()
	b.ResetTimer()
	for b.Loop() {
		for row := range 40 {
			sp := e.rowSpans(row)
			if len(sp) == 0 {
				b.Fatal("expected spans")
			}
		}
	}
}

func BenchmarkEditorTypingAndUndoRedo5kLines(b *testing.B) {
	doc := buildGoFile(5000)
	ref := &Ref{}
	app := nsgotest.Start(b, func(cx *core.Scope) core.Node {
		return Editor{
			Ref:            ref,
			DefaultValue:   doc,
			Language:       "go",
			SoftWrap:       true,
			NoHighlighting: true,
			Style:          core.Style{Width: core.Pt(500), Height: core.Pt(400)},
		}
	})
	app.Settle()
	ref.SetSelections([]Selection{{Anchor: Position{2500, 10}, Head: Position{2500, 10}}})
	app.Settle()
	e := ref.e

	b.Run("TypeDeleteBurst", func(b *testing.B) {
		b.ReportAllocs()
		for b.Loop() {
			for range 8 {
				e.typeText("a")
			}
			for range 8 {
				e.run(DeleteBackward)
			}
		}
	})
	b.Run("UndoRedoCycle", func(b *testing.B) {
		b.ReportAllocs()
		for b.Loop() {
			e.typeText("hello")
			e.st.buf.open = false
			e.typeText(" world")
			e.run(Undo)
			e.run(Undo)
			e.run(Redo)
			e.run(Redo)
			e.run(Undo)
			e.run(Undo)
		}
	})
}

func BenchmarkEditorLiveFind5kLines(b *testing.B) {
	doc := buildGoFile(5000)
	queries := []string{"e", "re", "ret", "retu", "retur", "return", "needle", "needle_1", "needle_13", ""}
	styles := Styles{
		SearchMatch:        core.Style{Background: core.RGBA(0xfbbf24, 0.25)},
		CurrentSearchMatch: core.Style{Background: core.RGBA(0xfbbf24, 0.55)},
	}
	var q *core.Signal[Search]
	ref := &Ref{}
	app := nsgotest.Start(b, func(cx *core.Scope) core.Node {
		q = core.NewSignal(cx, Search{})
		return Editor{
			Ref:            ref,
			DefaultValue:   doc,
			Search:         q.Get,
			Styles:         styles,
			NoHighlighting: true,
			Style:          core.Style{Width: core.Pt(600), Height: core.Pt(480)},
		}
	}, nsgotest.Size(600, 480))
	app.Settle()

	b.ReportAllocs()
	b.ResetTimer()
	for i := range b.N {
		term := queries[i%len(queries)]
		app.Post(func() { q.Set(Search{Query: term}) })
		app.Settle()
		if term != "" {
			app.WaitUntil(5*time.Second, func() bool {
				return ref.e != nil && ref.e.searchComplete
			})
			app.Settle()
		}
	}
}
