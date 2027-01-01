package diff

import (
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/nsgo-dev/nsgo/base/internal/syntax"
	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/nsgotest"
)

// fitStack is fitted views one below the other in the page's scroll view, with a header between them, or without a page the same views on their own, which make every row.
type fitStack struct {
	app           *nsgotest.App
	height        core.Points // the window's
	refs          []*Ref
	wrap, unified *core.Signal[bool]
}

const fitHeader = 30

// fitTexts are two texts of n lines, some of them long, with a change every 50 lines.
func fitTexts(n int) (string, string) {
	var o, w strings.Builder
	for i := range n {
		line := fmt.Sprintf("line %d", i)
		if i%7 == 3 {
			line += strings.Repeat(" alpha beta", 12)
		}
		o.WriteString(line + "\n")
		if i%50 == 25 {
			line = "changed " + line
		}
		w.WriteString(line + "\n")
	}
	return o.String(), w.String()
}

func startFitStack(t *testing.T, page bool, files []DiffView) *fitStack {
	t.Helper()
	s := &fitStack{height: 400}
	if !page {
		s.height = 100_000 // every row is in view
	}
	for i := range files {
		s.refs = append(s.refs, &Ref{})
		files[i].Ref, files[i].FitContent, files[i].LineHeight, files[i].TestID = s.refs[i], true, 20, fmt.Sprint("file", i)
	}
	s.app = nsgotest.Start(t, func(cx *core.Scope) core.Node {
		s.wrap, s.unified = core.NewSignal(cx, false), core.NewSignal(cx, false)
		var nodes []core.Node
		for _, f := range files {
			f.SoftWrapFunc, f.UnifiedFunc = s.wrap.Get, s.unified.Get
			nodes = append(nodes, core.View{Style: core.Style{Height: core.Pt(fitHeader), FlexShrink: core.NoShrink}}, f)
		}
		if !page {
			return core.View{Children: nodes}
		}
		return core.Scroll{TestID: "page", Style: core.Style{Height: core.Pct(100)}, Children: nodes}
	}, nsgotest.Size(600, s.height))
	s.app.Settle()
	return s
}

// fitRow is a row of a column made: its place in the column and its texts.
type fitRow struct {
	top, height core.Points
	text        string
}

func fitText(v *nsgotest.View) string {
	text := v.Text
	for _, c := range v.Children {
		text += "|" + fitText(c)
	}
	return text
}

// made is the rows made of each column of file i.
func (s *fitStack) made(i int) [][]fitRow {
	var out [][]fitRow
	for _, column := range s.app.Query(fmt.Sprintf("id:file%d >> id:diff-rows", i)) {
		var rows []fitRow
		for _, r := range column.Children {
			rows = append(rows, fitRow{r.Frame.Origin.Y, r.Frame.Size.Height, fitText(r)})
		}
		out = append(out, rows)
	}
	return out
}

func (s *fitStack) count() int {
	n := 0
	for i := range s.refs {
		for _, rows := range s.made(i) {
			n += len(rows)
		}
	}
	return n
}

// check compares s with every, the same views that make every row: each view has the same height, each row made is where and what it is there, those the page shows are all made, and few others.
func (s *fitStack) check(t *testing.T, name string, every *fitStack) {
	t.Helper()
	const viewport = 400
	total := 0
	for i := range s.refs {
		at := s.app.Find(fmt.Sprintf("id:file%d", i)).Bounds()
		if want := every.app.Find(fmt.Sprintf("id:file%d", i)).Bounds(); at.Size != want.Size {
			t.Fatalf("%s: file %d is %v, want %v", name, i, at.Size, want.Size)
		}
		made, all := s.made(i), every.made(i)
		if len(made) != len(all) {
			t.Fatalf("%s: file %d has %d columns, want %d", name, i, len(made), len(all))
		}
		for c := range all {
			want := map[core.Points]fitRow{}
			shown := 0
			for _, r := range all[c] {
				want[r.top] = r
				if top := at.Origin.Y + r.top; top < viewport && top+r.height > 0 {
					shown++
				}
			}
			got := 0
			for _, r := range made[c] {
				if want[r.top] != r {
					t.Fatalf("%s: file %d column %d made %+v, want %+v", name, i, c, r, want[r.top])
				}
				if top := at.Origin.Y + r.top; top < viewport && top+r.height > 0 {
					got++
				}
			}
			if got != shown {
				t.Fatalf("%s: file %d column %d made %d of the %d rows in view", name, i, c, got, shown)
			}
			total = max(total, len(made[c]))
			if far := at.Origin.Y > viewport+viewport || at.Origin.Y+at.Size.Height < -viewport; far && len(made[c]) > 0 {
				t.Fatalf("%s: file %d at %v made %d rows out of view", name, i, at.Origin.Y, len(made[c]))
			}
		}
	}
	// The viewport and half of it each way, in 20 point rows, and a row partly shown at each end.
	if total > 42 {
		t.Fatalf("%s: a column has %d rows", name, total)
	}
}

func fitFiles(notes func() []Annotation) []DiffView {
	var files []DiffView
	for _, n := range []int{300, 5, 200} {
		oldText, newText := fitTexts(n)
		f := DiffView{OldValue: func() string { return oldText }, NewValue: func() string { return newText }, ExpandAll: n == 200}
		if n == 300 && notes != nil {
			f.Annotations = notes
			f.RenderAnnotation = func(_ *core.Scope, a Annotation) core.Node {
				return core.View{TestID: a.ID, Style: core.Style{Height: core.Pt(90)}}
			}
		}
		files = append(files, f)
	}
	return files
}

// Fitted views in one scroll view make only the rows near what it shows, wherever it is scrolled, and are laid out as those that make every row, through a resize, wrapping, unified, an annotation and an expanded gap.
func TestDiffViewFitContentMakesTheRowsInView(t *testing.T) {
	notes := func() []Annotation {
		return []Annotation{{ID: "n1", Side: New, Line: 25}, {ID: "n2", Side: Old, Line: 230}}
	}
	page, every := startFitStack(t, true, fitFiles(notes)), startFitStack(t, false, fitFiles(notes))
	both := func(fn func(s *fitStack)) {
		for _, s := range []*fitStack{page, every} {
			s.app.Post(func() { fn(s) })
			s.app.Settle()
		}
	}
	scrolls := func(name string) {
		t.Helper()
		page.check(t, name, every)
		view := page.app.Find("id:page")
		for y, end := core.Points(0), view.Content.Height-view.Frame.Size.Height; y < end; {
			y = min(y+170, end)
			page.app.ScrollTo("id:page", core.Point{Y: y})
			page.check(t, fmt.Sprintf("%s, scrolled to %v", name, y), every)
		}
		for _, y := range []core.Points{2000, 0} {
			page.app.ScrollTo("id:page", core.Point{Y: y})
			page.app.Settle()
			page.check(t, fmt.Sprintf("%s, jumped to %v", name, y), every)
		}
	}
	scrolls("split")
	page.app.ScrollTo("id:page", core.Point{Y: 700})
	page.app.Settle()
	both(func(s *fitStack) { s.wrap.Set(true) })
	page.check(t, "wrapped in place", every)
	both(func(s *fitStack) { s.refs[0].Expand(1, ExpandEvery, 0) })
	page.check(t, "a gap expanded in place", every)
	scrolls("wrapped")
	for _, s := range []*fitStack{page, every} {
		s.app.Resize(420, s.height)
		s.app.Settle()
	}
	scrolls("narrow")
	page.app.ScrollTo("id:page", core.Point{Y: 1500})
	page.app.Settle()
	both(func(s *fitStack) { s.unified.Set(true) })
	scrolls("unified")
	both(func(s *fitStack) { s.wrap.Set(false) })
	scrolls("unwrapped again")
}

// A taller page shows more rows, which its own resize makes.
func TestDiffViewFitContentFollowsThePagesHeight(t *testing.T) {
	oldText, newText := fitTexts(500)
	s := startFitStack(t, true, []DiffView{{OldValue: func() string { return oldText }, NewValue: func() string { return newText }, ExpandAll: true}})
	before := s.count()
	s.app.Resize(600, 1000)
	s.app.Settle()
	rows := s.made(0)[0]
	if last := rows[len(rows)-1]; s.count() <= before || last.top+fitHeader < 1000 {
		t.Fatalf("%d rows to %v on the taller page, %d before", s.count(), last.top, before)
	}
}

// What stands above the view moves it in its scroll view, with no scroll and no change of its own.
func TestDiffViewFitContentFollowsWhatMovesIt(t *testing.T) {
	oldText, newText := fitTexts(500)
	var above *core.Signal[core.Points]
	ref := &Ref{}
	app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
		above = core.NewSignal(cx, core.Points(5000))
		return core.Scroll{Style: core.Style{Height: core.Pt(400)}, Children: []core.Node{
			core.View{StyleFunc: func() core.Style { return core.Style{Height: core.Pt(above.Get()), FlexShrink: core.NoShrink} }},
			DiffView{Ref: ref, FitContent: true, LineHeight: 20, ExpandAll: true, OldValue: func() string { return oldText }, NewValue: func() string { return newText }},
		}}
	}, nsgotest.Size(600, 400))
	app.Settle()
	if app.Exists("text:line 0 >> nth=0") {
		t.Fatal("rows of a view far below the page are made")
	}
	above.Set(0)
	app.Settle()
	app.Find("text:line 0 >> nth=0")
	if app.Exists("text:line 100 >> nth=0") {
		t.Fatal("row 100 is made too")
	}
}

// In a list's row, the list scrolls the view.
func TestDiffViewFitContentInAList(t *testing.T) {
	oldText, newText := fitTexts(500)
	app := nsgotest.Start(t, func(*core.Scope) core.Node {
		return core.List{TestID: "page", Style: core.Style{Height: core.Pt(400)}, Count: func() int { return 3 }, EstimatedSize: 200,
			Row: func(_ *core.Scope, r core.ListRow) core.Node {
				return DiffView{TestID: fmt.Sprint("file", r.Index()), FitContent: true, LineHeight: 20, ExpandAll: true, OldValue: func() string { return oldText }, NewValue: func() string { return newText }}
			}}
	}, nsgotest.Size(600, 400))
	app.Settle()
	for _, y := range []core.Points{0, 4000, 9900, 10100} {
		app.ScrollTo("id:page", core.Point{Y: y})
		app.Settle()
		shown := 0
		for _, column := range app.Query("id:diff-rows") {
			if len(column.Children) > 42 {
				t.Fatalf("at %v a column has %d rows", y, len(column.Children))
			}
			for _, r := range column.Children {
				if b := r.Bounds(); b.Origin.Y < 400 && b.Origin.Y+b.Size.Height > 0 {
					shown++
				}
			}
		}
		if shown < 40 {
			t.Fatalf("at %v the list shows %d rows' halves", y, shown)
		}
	}
}

// The changes and lines gone to are revealed however far their rows are from those made, which are there with the scroll.
func TestDiffViewFitContentRevealsARowNotMade(t *testing.T) {
	oldText, newText := fitTexts(3000)
	s := startFitStack(t, true, []DiffView{{}, {OldValue: func() string { return oldText }, NewValue: func() string { return newText }, ExpandAll: true}})
	ref := s.refs[1]
	at := func(line int) {
		t.Helper()
		shown := s.app.Find(fmt.Sprintf("id:file1 >> id:diff-rows >> text:changed line %d", line)).Bounds()
		if shown.Origin.Y < 0 || shown.Origin.Y+shown.Size.Height > 400 {
			t.Fatalf("line %d is at %v", line, shown)
		}
		if n := s.count(); n > 84 {
			t.Fatalf("%d rows are made", n)
		}
	}
	ref.GoToHunk(40)
	s.app.Settle()
	at(2025)
	if i, ok := ref.NextHunk(); !ok || i != 41 {
		t.Fatalf("the next change is %d", i)
	}
	s.app.Settle()
	at(2075)
	if i, ok := ref.PreviousHunk(); !ok || i != 40 {
		t.Fatalf("the previous change is %d", i)
	}
	s.app.Settle()
	at(2025)
	ref.RevealLine(Line{Side: New, Line: 125}, RevealOptions{Vertical: core.ScrollAlignCenter})
	s.app.Settle()
	at(125)
	ref.SetScrollOffset(core.Points(ref.v.rowTop(1025)))
	s.app.Settle()
	at(1025)
	if b := ref.HunkBounds(); len(b) != 60 || b[59].Bounds.Origin.Y != core.Points(ref.v.rowTop(ref.v.hunkRow[59])) {
		t.Fatalf("%d changes have boxes", len(b))
	}
}

// The rows a text selection holds stay as the page scrolls on from them, and go with it.
func TestDiffViewFitContentKeepsTheSelectedRows(t *testing.T) {
	oldText, newText := fitTexts(1000)
	s := startFitStack(t, true, []DiffView{{OldValue: func() string { return oldText }, NewValue: func() string { return newText }, ExpandAll: true, Selectable: true}})
	const column = "id:diff-rows >> nth=1"
	s.app.SelectText(column, core.Bounds{Origin: core.Point{Y: 41}, Size: core.Size{Width: 100, Height: 38}})
	s.app.ScrollTo("id:page", core.Point{Y: 10_000})
	s.app.Settle()
	rows := s.made(0)[1]
	if !strings.Contains(rows[0].text, "line 2") || rows[0].top != 40 || rows[1].top != 60 || rows[2].top < 9000 {
		t.Fatalf("the rows start with %+v", rows[:3])
	}
	s.app.SelectText(column, core.Bounds{})
	s.app.Settle()
	if rows := s.made(0)[1]; rows[0].top < 9000 {
		t.Fatalf("without a selection the rows start with %+v", rows[0])
	}
}

// Tab reaches a line of each view, and the line focused keeps the focus out of view.
func TestDiffViewFitContentKeepsTheTabStop(t *testing.T) {
	oldText, newText := fitTexts(1000)
	file := func() DiffView {
		return DiffView{OldValue: func() string { return oldText }, NewValue: func() string { return newText }, ExpandAll: true, OnLinePress: func(Line) {}}
	}
	s := startFitStack(t, true, []DiffView{file(), file()})
	s.unified.Set(true)
	s.app.Settle()
	// The second view is far out of sight: its stop alone is made.
	if rows := s.made(1)[0]; len(rows) != 1 || rows[0].top != 0 {
		t.Fatalf("the view out of sight has %+v", rows)
	}
	s.app.Press("label:/^3 line 2$/ >> nth=0")
	s.app.ScrollTo("id:page", core.Point{Y: 10_000})
	s.app.Settle()
	if rows := s.made(0)[0]; rows[0].top != 40 || rows[1].top < 9000 {
		t.Fatalf("the rows start with %+v", rows[:2])
	}
}

// Only the lines in view and near it are highlighted in a scroll view.
func TestDiffViewFitContentHighlightsNearTheView(t *testing.T) {
	oldText, newText := makeBenchSingleFileGo(3000)
	s := startFitStack(t, true, []DiffView{{OldValue: func() string { return oldText }, NewValue: func() string { return newText }, Language: "go", ExpandAll: true}})
	v := s.refs[0].v
	lit := func(line int) bool { return len(v.hlNew[line]) > 0 }
	s.app.WaitUntil(5e9, func() bool { return !v.highlightActive() && lit(5) })
	if slices.ContainsFunc(v.hlNew[500:], func(toks []syntax.Tok) bool { return len(toks) > 0 }) {
		t.Fatal("lines far below the page are highlighted")
	}
	s.app.ScrollTo("id:page", core.Point{Y: 20 * 2000})
	s.app.WaitUntil(5e9, func() bool { return !v.highlightActive() && lit(2005) })
	if slices.ContainsFunc(v.hlNew[600:1500], func(toks []syntax.Tok) bool { return len(toks) > 0 }) {
		t.Fatal("lines the page jumped past are highlighted")
	}
}
