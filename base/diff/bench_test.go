package diff

import (
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/nsgo-dev/nsgo/base/internal/syntax"
	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/nsgotest"
)

func BenchmarkPair(b *testing.B) {
	old := make([]string, 64)
	newLines := make([]string, 64)
	for i := range old {
		old[i] = fmt.Sprintf("\tif value%d == expected%d { callThing(%d, name) } // note %d", i, i, i, i)
		newLines[i] = fmt.Sprintf("\tif value%d == expected%d { callThing(%d, name2) } // note %d", i, i, i, i)
	}
	b.ReportAllocs()
	for b.Loop() {
		if got := pair(old, newLines, 0, 0); len(got) != 64 {
			b.Fatalf("pairs %d", len(got))
		}
	}
}

func BenchmarkBuildUnifiedFallback20k(b *testing.B) {
	const n = 20_000
	oldLines := make([]string, n)
	newLines := make([]string, n)
	for i := range n {
		oldLines[i] = fmt.Sprintf("old line %d\n", i)
		newLines[i] = fmt.Sprintf("new line %d\n", i)
	}
	h := hunk{
		oldStart: 0, oldEnd: n,
		newStart: 0, newEnd: n,
		pairs: pair(oldLines, newLines, 0, 0),
	}
	cx := core.NewRoot(core.RootOptions{})
	defer cx.Dispose()
	v := &dv{
		cx:        cx,
		unified:   true,
		lh:        20,
		sepH:      20,
		m:         &model{old: oldLines, new: newLines, hunks: []hunk{h}},
		segs:      []segment{{oldAt: 0, newAt: 0, oldLen: n, newLen: n, hunk0: 0, hunk1: 1}},
		expand:    map[int][2]int{},
		collapsed: map[string]bool{},
		rev:       core.NewSignal(cx, 0),
		geo:       core.NewSignal(cx, 0),
		rowSel:    core.NewSignal(cx, noRows),
	}
	b.ReportAllocs()
	b.ResetTimer()
	for b.Loop() {
		v.build()
		if len(v.rows) != 2*n {
			b.Fatalf("rows = %d, want %d", len(v.rows), 2*n)
		}
	}
}

func BenchmarkSpans20kTokens(b *testing.B) {
	const numToks = 20_000
	var sb strings.Builder
	sb.Grow(numToks * 6)
	toks := make([]syntax.Tok, numToks)
	marks := make([][2]int, 0, numToks/4)
	for i := range numToks {
		start := sb.Len()
		sb.WriteString("tok00")
		end := sb.Len()
		sb.WriteByte(' ')
		toks[i] = syntax.Tok{Start: start, End: end, Kind: syntax.Kind(1 + i%int(syntax.Kinds-1))}
		if i%4 == 0 {
			marks = append(marks, [2]int{start + 1, end + 1})
		}
	}
	text := sb.String()
	word := core.Style{FontWeight: core.FontWeightBold}

	b.Run("Full", func(b *testing.B) {
		b.ReportAllocs()
		for b.Loop() {
			got := buildSpans(text, toks, marks, &syntax.Light, word, 0, len(text))
			if len(got) < numToks {
				b.Fatalf("spans = %d", len(got))
			}
		}
	})

	b.Run("WrappedSlice", func(b *testing.B) {
		from := len(text) / 2
		to := from + 80
		b.ReportAllocs()
		for b.Loop() {
			got := buildSpans(text, toks, marks, &syntax.Light, word, from, to)
			if len(got) == 0 {
				b.Fatal("empty wrapped spans")
			}
		}
	})
}

func makeBenchMultiFilePatch(n int) string {
	var b strings.Builder
	b.Grow(n * 1024)
	for i := range n {
		fmt.Fprintf(&b, "diff --git a/pkg/file_%03d.go b/pkg/file_%03d.go\n", i, i)
		fmt.Fprintf(&b, "--- a/pkg/file_%03d.go\n+++ b/pkg/file_%03d.go\n", i, i)
		fmt.Fprintf(&b, "@@ -1,20 +1,22 @@\n")
		fmt.Fprintf(&b, " package pkg%03d\n", i)
		fmt.Fprintf(&b, " \n")
		fmt.Fprintf(&b, " import \"fmt\"\n")
		fmt.Fprintf(&b, " \n")
		fmt.Fprintf(&b, " // Handler%03d processes requests for shard %d.\n", i, i)
		fmt.Fprintf(&b, " type Handler%03d struct {\n", i)
		fmt.Fprintf(&b, " \tName  string\n")
		fmt.Fprintf(&b, " \tLimit int\n")
		fmt.Fprintf(&b, " }\n")
		fmt.Fprintf(&b, " \n")
		fmt.Fprintf(&b, " func (h *Handler%03d) Run(input string, count int) (string, error) {\n", i)
		fmt.Fprintf(&b, " \tif count <= 0 || count > h.Limit {\n")
		fmt.Fprintf(&b, "-\t\treturn \"\", fmt.Errorf(\"invalid count: %%d\", count)\n")
		fmt.Fprintf(&b, "+\t\tif count == 0 {\n")
		fmt.Fprintf(&b, "+\t\t\treturn h.Name, nil\n")
		fmt.Fprintf(&b, "+\t\t}\n")
		fmt.Fprintf(&b, "+\t\treturn \"\", fmt.Errorf(\"count %%d exceeds %%d\", count, h.Limit)\n")
		fmt.Fprintf(&b, " \t}\n")
		fmt.Fprintf(&b, " \ttotal := 0\n")
		fmt.Fprintf(&b, " \tfor idx := range count {\n")
		fmt.Fprintf(&b, "-\t\ttotal += idx + %d\n", i)
		fmt.Fprintf(&b, "+\t\ttotal += idx*2 + %d\n", i+1)
		fmt.Fprintf(&b, " \t}\n")
		fmt.Fprintf(&b, " \treturn fmt.Sprintf(\"%%s:%%s:%%d\", h.Name, input, total), nil\n")
		fmt.Fprintf(&b, " }\n")
	}
	return b.String()
}

func BenchmarkDiffViewMount120Files(b *testing.B) {
	patchText := makeBenchMultiFilePatch(120)
	var show *core.Signal[bool]
	var ref *Ref
	app := nsgotest.Start(b, func(cx *core.Scope) core.Node {
		show = core.NewSignal(cx, false)
		return core.Show{
			When: show.Get,
			Then: func(*core.Scope) core.Node {
				ref = &Ref{}
				return DiffView{
					Ref:        ref,
					Patch:      func() string { return patchText },
					LineHeight: 20,
					Style:      core.Style{Width: core.Pt(800), Height: core.Pt(600)},
				}
			},
		}
	}, nsgotest.Size(800, 600))
	app.Settle()

	b.ReportAllocs()
	b.ResetTimer()
	for range b.N {
		app.Post(func() { show.Set(true) })
		app.Settle()
		app.WaitUntil(10*time.Second, func() bool {
			if ref == nil || ref.v == nil || len(ref.v.segs) == 0 || len(ref.v.hlNew) == 0 {
				return false
			}
			v := ref.v
			return !v.highlightActive() && len(v.hlNew[v.segs[0].newAt]) > 0
		})
		b.StopTimer()
		app.Post(func() { show.Set(false) })
		app.Settle()
		b.StartTimer()
	}
}

func makeBenchSingleFileGo(lines int) (oldText, newText string) {
	var ob, nb strings.Builder
	ob.Grow(lines * 64)
	nb.Grow(lines * 64)
	ob.WriteString("package bench\n\nimport \"fmt\"\n\n")
	nb.WriteString("package bench\n\nimport \"fmt\"\n\n")
	for i := 4; i < lines; i++ {
		if i%20 == 0 {
			fmt.Fprintf(&ob, "func Handler%04d(input string, limit int) (string, error) {\n", i)
			fmt.Fprintf(&nb, "func Handler%04d(input string, limit int) (string, error) {\n", i)
		} else if i%20 == 19 {
			ob.WriteString("}\n")
			nb.WriteString("}\n")
		} else if i%20 == 10 {
			fmt.Fprintf(&ob, "\treturn fmt.Sprintf(\"old:%%s:%%d\", input, limit+%d), nil\n", i)
			fmt.Fprintf(&nb, "\treturn fmt.Sprintf(\"new:%%s:%%d\", input, limit+%d), nil\n", i+1)
		} else {
			fmt.Fprintf(&ob, "\tvalue%d := limit + %d // compute step %d\n", i, i, i)
			fmt.Fprintf(&nb, "\tvalue%d := limit + %d // compute step %d\n", i, i, i)
		}
	}
	return ob.String(), nb.String()
}

func BenchmarkDiffViewMountSingleFile1000Lines(b *testing.B) {
	oldText, newText := makeBenchSingleFileGo(1000)
	var show *core.Signal[bool]
	var ref *Ref
	app := nsgotest.Start(b, func(cx *core.Scope) core.Node {
		show = core.NewSignal(cx, false)
		return core.Show{
			When: show.Get,
			Then: func(*core.Scope) core.Node {
				ref = &Ref{}
				return DiffView{
					Ref:        ref,
					OldValue:   func() string { return oldText },
					NewValue:   func() string { return newText },
					Language:   "go",
					ExpandAll:  true,
					LineHeight: 20,
					Style:      core.Style{Width: core.Pt(800), Height: core.Pt(600)},
				}
			},
		}
	}, nsgotest.Size(800, 600))
	app.Settle()

	b.ReportAllocs()
	b.ResetTimer()
	for range b.N {
		app.Post(func() { show.Set(true) })
		app.Settle()
		app.WaitUntil(10*time.Second, func() bool {
			if ref == nil || ref.v == nil || len(ref.v.hlNew) == 0 {
				return false
			}
			v := ref.v
			return !v.highlightActive() && len(v.hlNew[0]) > 0
		})
		b.StopTimer()
		app.Post(func() { show.Set(false) })
		app.Settle()
		b.StartTimer()
	}
}

func makeBenchStyles() Styles {
	return Styles{
		Side:              core.Style{BorderColor: core.RGB(0xdddddd), BorderWidth: 1},
		Gutter:            core.Style{Background: core.RGB(0xf7f7f7), Padding: core.Symmetric(0, 4)},
		LineNumber:        core.Style{Color: core.RGB(0x888888)},
		LineNumberAdded:   core.Style{Color: core.RGB(0x22863a)},
		LineNumberDeleted: core.Style{Color: core.RGB(0xcb2431)},
		Content:           core.Style{Color: core.RGB(0x24292e)},
		Line:              core.Style{MinHeight: core.Pt(20)},
		LineAdded:         core.Style{Background: core.RGB(0xe6ffed)},
		LineDeleted:       core.Style{Background: core.RGB(0xffeef0)},
		Filler:            core.Style{Color: core.RGB(0xcccccc)},
		WordAdded:         core.Style{Background: core.RGB(0xacf2bd), CornerRadius: 2},
		WordDeleted:       core.Style{Background: core.RGB(0xfdb8c0), CornerRadius: 2},
		IndicatorAdded:    core.Style{Color: core.RGB(0x28a745)},
		IndicatorDeleted:  core.Style{Color: core.RGB(0xd73a49)},
		Separator:         core.Style{Background: core.RGB(0xf1f8ff), Color: core.RGB(0x586069)},
		LineSelected:      core.Style{Background: core.RGB(0xdbedff)},
	}
}

func BenchmarkStylesMemoUnchanged(b *testing.B) {
	cx := core.NewRoot(core.RootOptions{})
	defer cx.Dispose()
	tick := core.NewSignal(cx, 0)
	base := makeBenchStyles()
	m := stylesMemo(cx, Styles{}, func() Styles {
		_ = tick.Get()
		return base
	})
	_ = m.Get()

	b.ReportAllocs()
	b.ResetTimer()
	for i := range b.N {
		tick.Set(i + 1)
		if got := m.Get(); got == nil {
			b.Fatal("nil styles")
		}
	}
}

func BenchmarkDiffViewStylesFuncUnchanged(b *testing.B) {
	oldText, newText := makeBenchSingleFileGo(120)
	base := makeBenchStyles()
	var tick *core.Signal[int]
	var ref Ref
	app := nsgotest.Start(b, func(cx *core.Scope) core.Node {
		tick = core.NewSignal(cx, 0)
		return DiffView{
			Ref:        &ref,
			OldValue:   func() string { return oldText },
			NewValue:   func() string { return newText },
			Language:   "go",
			ExpandAll:  true,
			LineHeight: 20,
			StylesFunc: func() Styles {
				_ = tick.Get()
				return base
			},
			Style: core.Style{Width: core.Pt(800), Height: core.Pt(600)},
		}
	}, nsgotest.Size(800, 600))
	app.Settle()
	app.WaitUntil(10*time.Second, func() bool {
		return ref.v != nil && len(ref.v.hlNew) > 0 && !ref.v.highlightActive() && len(ref.v.hlNew[0]) > 0
	})

	b.ReportAllocs()
	b.ResetTimer()
	for i := range b.N {
		app.Post(func() { tick.Set(i + 1) })
		app.Settle()
	}
}

func BenchmarkBuildSpansZeroWord(b *testing.B) {
	text := "\treturn fmt.Sprintf(\"new:%s:%d\", input, limit+10), nil"
	toks := []syntax.Tok{
		{Start: 1, End: 7, Kind: syntax.Keyword},
		{Start: 12, End: 19, Kind: syntax.Title},
		{Start: 20, End: 31, Kind: syntax.String},
		{Start: 46, End: 48, Kind: syntax.Number},
		{Start: 51, End: 54, Kind: syntax.Built},
	}
	marks := [][2]int{{21, 24}, {46, 48}}
	var zero core.Style
	b.ReportAllocs()
	for b.Loop() {
		got := buildSpans(text, toks, marks, &syntax.Light, zero, 0, len(text))
		if len(got) == 0 {
			b.Fatal("empty spans")
		}
	}
}

func BenchmarkDecorationsEqual(b *testing.B) {
	makeDecos := func() []Decoration {
		out := make([]Decoration, 32)
		for i := range out {
			out[i] = Decoration{
				Side:  New,
				File:  "pkg/main.go",
				Range: Range{Start: Position{Line: i, Column: 0}, End: Position{Line: i, Column: 12}},
				Style: core.Style{Color: core.RGB(0x112233)},
			}
		}
		return out
	}
	a, c := makeDecos(), makeDecos()
	b.ReportAllocs()
	for b.Loop() {
		if !decorationsEqual(a, c) {
			b.Fatal("decorations unequal")
		}
	}
}

// BenchmarkFitContentInScroll shows a new file in a fitted view above 30 small ones in the page's scroll view, and scrolls the page through it.
func BenchmarkFitContentInScroll(b *testing.B) {
	_, small := makeBenchSingleFileGo(40)
	none := func() string { return "" }
	for _, lines := range []int{10_000, 50_000} {
		_, text := makeBenchSingleFileGo(lines)
		for _, wrap := range []bool{false, true} {
			name := fmt.Sprintf("lines=%d/wrap=%v", lines, wrap)
			start := func(b *testing.B) (*nsgotest.App, *core.Signal[bool]) {
				var show *core.Signal[bool]
				app := nsgotest.Start(b, func(cx *core.Scope) core.Node {
					show = core.NewSignal(cx, false)
					return core.Show{When: show.Get, Then: func(*core.Scope) core.Node {
						nodes := []core.Node{DiffView{OldValue: none, NewValue: func() string { return text }, Language: "go", FitContent: true, LineHeight: 20, SoftWrapFunc: func() bool { return wrap }, TestID: "big"}}
						for range 30 {
							nodes = append(nodes, DiffView{OldValue: none, NewValue: func() string { return small }, Language: "go", FitContent: true, LineHeight: 20})
						}
						return core.Scroll{TestID: "page", Style: core.Style{Height: core.Pct(100)}, Children: nodes}
					}}
				}, nsgotest.Size(800, 600))
				return app, show
			}
			b.Run("mount/"+name, func(b *testing.B) {
				app, show := start(b)
				rows := 0
				b.ReportAllocs()
				for b.Loop() {
					app.Post(func() { show.Set(true) })
					app.Settle()
					b.StopTimer()
					rows = 0
					for _, column := range app.Query("id:diff-rows") {
						rows += len(column.Children)
					}
					app.Post(func() { show.Set(false) })
					app.Settle()
					b.StartTimer()
				}
				b.ReportMetric(float64(rows), "rows")
			})
			b.Run("scroll/"+name, func(b *testing.B) {
				app, show := start(b)
				app.Post(func() { show.Set(true) })
				app.Settle()
				y := core.Points(0)
				b.ReportAllocs()
				for b.Loop() {
					if y += 120; y > core.Points(lines*15) {
						y = 0
					}
					app.ScrollTo("id:page", core.Point{Y: y})
				}
			})
		}
	}
}
