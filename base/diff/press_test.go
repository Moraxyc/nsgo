package diff

import (
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/nsgotest"
)

// pressPatch is a file with an unchanged line, a pair that wraps in a narrow
// view, an empty added line and enough lines after them to scroll.
var pressPatch = "diff --git a/f b/f\n--- a/f\n+++ b/f\n@@ -11,43 +11,44 @@\n top\n-" + strings.Repeat("old ", 40) + "\n+" + strings.Repeat("new ", 40) + "\n+\n" +
	func() string {
		var b strings.Builder
		for i := range 41 {
			fmt.Fprintf(&b, " line%d\n", i)
		}
		return b.String()
	}()

type linePresses struct{ lines, numbers []Line }

func linePressApp(t *testing.T, p DiffView, opts ...nsgotest.Option) (*nsgotest.App, *linePresses, *Ref) {
	t.Helper()
	got, ref := &linePresses{}, &Ref{}
	p.Ref = ref
	if p.Patch == nil {
		p.Patch = func() string { return pressPatch }
	}
	p.TestID = "diff"
	p.Style = core.Style{Width: core.Pt(400), Height: core.Pt(300)}
	p.OnLineNumberPress = func(l Line) { got.numbers = append(got.numbers, l) }
	if p.OnLinePress == nil {
		p.OnLinePress = func(l Line) { got.lines = append(got.lines, l) }
	}
	app := nsgotest.Start(t, func(*core.Scope) core.Node { return p }, append([]nsgotest.Option{nsgotest.Size(400, 300)}, opts...)...)
	return app, got, ref
}

// lineButtons are the views of role button under v, in tree order.
func lineButtons(v *nsgotest.View) (out []*nsgotest.View) {
	if v.Props.Role == core.RoleButton {
		out = append(out, v)
	}
	for _, c := range v.Children {
		out = append(out, lineButtons(c)...)
	}
	return out
}

func TestLinePressNamesTheLine(t *testing.T) {
	for _, unified := range []bool{false, true} {
		for _, wrap := range []bool{false, true} {
			t.Run(fmt.Sprintf("unified %v, wrapped %v", unified, wrap), func(t *testing.T) {
				app, got, ref := linePressApp(t, DiffView{Unified: unified, SoftWrap: wrap})
				want := func(l Line) {
					t.Helper()
					if len(got.lines) != 1 || got.lines[0] != l {
						t.Errorf("pressed %+v, want %+v", got.lines, l)
					}
					got.lines = nil
				}
				if !unified {
					app.Press("label:11 top >> nth=0")
					want(Line{File: "f", Side: Old, Line: 10})
					app.Press("label:11 top >> nth=1")
				} else {
					app.Press("label:11 top")
				}
				want(Line{File: "f", Side: New, Line: 10})
				for _, c := range []struct {
					label string
					line  Line
				}{{"label:/^12 old/", Line{File: "f", Side: Old, Line: 11}}, {"label:/^12 new/", Line{File: "f", Side: New, Line: 11}}} {
					v := app.Find(c.label)
					h := v.Frame.Size.Height
					if wrapped := h > 20; wrapped != wrap {
						t.Fatalf("%s is %v tall", c.label, h)
					}
					for _, y := range []core.Points{2, h / 2, h - 2} {
						app.PressAt(c.label, core.Point{X: 20, Y: y})
						want(c.line)
					}
				}
				// The empty line, past its text.
				app.PressAt("label:/^13$/", core.Point{X: 100, Y: 10})
				want(Line{File: "f", Side: New, Line: 12})
				if _, ok := ref.SelectedLines(); ok || len(got.numbers) != 0 {
					t.Errorf("a press on the text selected lines or pressed numbers %+v", got.numbers)
				}
				app.Press("text:/^11$/ >> nth=0")
				if len(got.numbers) != 1 || len(got.lines) != 0 {
					t.Errorf("a number's press: %+v", got)
				}
			})
		}
	}
}

// The half of a split row without a line, and a line without OnLinePress, take no press.
func TestLinePressLeavesTheRestAlone(t *testing.T) {
	app, _, ref := linePressApp(t, DiffView{})
	olds, news := 0, 0
	first, end := ref.v.windowRows()
	for _, r := range ref.v.rows[first:end] {
		if r.lineOf(Old) >= 0 {
			olds++
		}
		if r.lineOf(New) >= 0 {
			news++
		}
	}
	if got := len(lineButtons(app.Find("id:diff"))); got != olds+news+1 { // and the hunk's header
		t.Errorf("%d buttons, want %d lines and a header", got, olds+news)
	}

	plain := nsgotest.Start(t, func(*core.Scope) core.Node {
		return DiffView{Patch: func() string { return pressPatch }, Selectable: true, Style: core.Style{Width: core.Pt(400), Height: core.Pt(300)}}
	}, nsgotest.Size(400, 300))
	for v := plain.Find("text:line1 >> nth=0"); v != nil; v = v.Parent {
		if v.Events.Pressable() || v.Props.Focusable || v.Kind == nsgotest.KindText && v.Props.Selectable != core.SelectableAuto {
			t.Errorf("without OnLinePress a line's view has events %v, props %+v", v.Events, v.Props)
		}
	}
}

// A drag over the text scrolls the diff, down it or along long lines, and presses nothing.
func TestLinePressIsNoDrag(t *testing.T) {
	app, got, ref := linePressApp(t, DiffView{Unified: true}, nsgotest.Environment(core.Environment{OS: core.OSIOS, Idiom: core.IdiomPhone}))
	app.DragAt("label:19 line5", core.Point{X: 50, Y: 10}, core.Point{Y: -120})
	if y := ref.v.scrollY.GetUntracked(); y <= 0 || len(got.lines) != 0 {
		t.Errorf("a drag up scrolled to %v and pressed %+v", y, got.lines)
	}
	app.ScrollTo("id:diff", core.Point{})
	app.DragAt("label:/^12 new/", core.Point{X: 200, Y: 10}, core.Point{X: -100})
	if ref.v.scrollX <= 0 || len(got.lines) != 0 {
		t.Errorf("a drag sideways scrolled to %v and pressed %+v", ref.v.scrollX, got.lines)
	}
}

// The clicks that select a word or extend the selection press nothing where the text is selectable.
func TestLinePressLeavesSelecting(t *testing.T) {
	for _, selectable := range []bool{false, true} {
		app, got, _ := linePressApp(t, DiffView{Unified: true, Selectable: selectable},
			nsgotest.Environment(core.Environment{OS: core.OSWeb, Idiom: core.IdiomDesktop}))
		app.DoublePress("label:19 line5")
		app.PressWith("label:25 line11", core.Modifiers{Shift: true})
		want := 3
		if selectable {
			want = 1
			if s := app.Find("text:line5").Props.Selectable; s != core.SelectableOn {
				t.Errorf("a pressable line's text is %v", s)
			}
		}
		if len(got.lines) != want {
			t.Errorf("selectable %v: %d presses, want %d", selectable, len(got.lines), want)
		}
	}
}

// The app's controls over a line and its annotation under it keep their presses.
func TestLinePressLeavesTheAppsControls(t *testing.T) {
	var heard []string
	button := func(name string) core.Node {
		return core.View{Role: core.RoleButton, Label: name, Style: core.Style{Width: core.Pt(40), Height: core.Pt(16)},
			OnPress: func(core.PressEvent) { heard = append(heard, name) }}
	}
	app, got, _ := linePressApp(t, DiffView{
		Unified:           true,
		RenderHunkActions: func(*core.Scope, Hunk) core.Node { return button("revert") },
		Annotations:       func() []Annotation { return []Annotation{{ID: "note", File: "f", Side: New, Line: 10}} },
		RenderAnnotation: func(*core.Scope, Annotation) core.Node {
			return core.View{TestID: "note", Style: core.Style{Height: core.Pt(60)}, Children: []core.Node{button("reply")}}
		},
	})
	app.Press("label:revert")
	app.Press("label:reply")
	if !slices.Equal(heard, []string{"revert", "reply"}) || len(got.lines) != 0 {
		t.Errorf("heard %v and lines %+v", heard, got.lines)
	}
}

// Each column is one Tab stop; Up and Down move along its lines, past what has none, and Return presses.
func TestLinePressFromTheKeyboard(t *testing.T) {
	env := nsgotest.Environment(core.Environment{OS: core.OSLinux, Idiom: core.IdiomDesktop})
	stops := func(app *nsgotest.App) (labels []string) {
		for _, v := range lineButtons(app.Find("id:diff")) {
			if v.Props.Focusable && !v.Props.NoFocus {
				labels = append(labels, v.Props.Label)
			}
		}
		return labels
	}
	app, got, ref := linePressApp(t, DiffView{}, env)
	if s := stops(app); !slices.Equal(s, []string{"11 top", "11 top"}) {
		t.Fatalf("stops %q, want the first line of each side", s)
	}
	app.Focus("label:11 top >> nth=0")
	app.Key("down")
	app.Key("down")
	// The old side has no line beside the empty added one.
	app.Key("enter")
	if want := (Line{File: "f", Side: Old, Line: 12}); len(got.lines) != 1 || got.lines[0] != want {
		t.Fatalf("pressed %+v, want %+v", got.lines, want)
	}
	app.Key("up")
	if v := app.Find("label:/^12 old/"); !v.Focused {
		t.Error("up did not focus the line above")
	}
	for range 30 {
		app.Key("down")
	}
	got.lines = nil
	app.Key("enter")
	if want := (Line{File: "f", Side: Old, Line: 41}); len(got.lines) != 1 || got.lines[0] != want {
		t.Fatalf("after 30 lines pressed %+v, want %+v", got.lines, want)
	}
	if y := ref.v.scrollY.GetUntracked(); y <= 0 {
		t.Error("the focus left the view")
	}
}

// A line past more empty halves than the rows made reach takes the focus once made.
func TestLineFocusCrossesALongGap(t *testing.T) {
	patch := "diff --git a/f b/f\n--- a/f\n+++ b/f\n@@ -1,2 +1,82 @@\n top\n" + strings.Repeat("+new\n", 80) + " end\n"
	app, got, _ := linePressApp(t, DiffView{Patch: func() string { return patch }},
		nsgotest.Environment(core.Environment{OS: core.OSLinux, Idiom: core.IdiomDesktop}))
	app.Focus("label:1 top >> nth=0")
	app.Key("down")
	app.Key("enter")
	if want := (Line{File: "f", Side: Old, Line: 1}); len(got.lines) != 1 || got.lines[0] != want {
		t.Fatalf("pressed %+v, want %+v", got.lines, want)
	}
}

// Rows made anew under the focus, as an annotation the press adds does, keep it on their line.
func TestLineFocusOutlivesNewRows(t *testing.T) {
	var notes *core.Signal[[]Annotation]
	app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
		notes = core.NewSignalFunc(cx, []Annotation(nil), slices.Equal)
		return DiffView{Patch: func() string { return pressPatch }, Unified: true, Annotations: notes.Get,
			RenderAnnotation: func(*core.Scope, Annotation) core.Node { return core.View{Style: core.Style{Height: core.Pt(40)}} },
			OnLinePress:      func(l Line) { notes.Set([]Annotation{{ID: "a", File: l.File, Side: l.Side, Line: l.Line}}) },
			Style:            core.Style{Width: core.Pt(400), Height: core.Pt(300)}}
	}, nsgotest.Size(400, 300), nsgotest.Environment(core.Environment{OS: core.OSLinux, Idiom: core.IdiomDesktop}))
	app.Focus("label:11 top")
	app.Key("enter")
	if len(notes.GetUntracked()) != 1 {
		t.Fatal("no press")
	}
	app.Key("down")
	if v := app.Find("label:/^12 old/"); !v.Focused {
		t.Error("the focus did not go on from the line pressed")
	}
}
