package richeditor_test

import (
	"math"
	"strconv"
	"testing"

	"github.com/nsgo-dev/nsgo/base/richeditor"
	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/nsgotest"
)

const taskBox = "id:rich-editor-task-checkbox"

// wantTaskOnLine fails unless item nth's box is centered on its first line,
// before the text along the direction it is read in.
func wantTaskOnLine(t *testing.T, app *nsgotest.App, s *richeditor.Session, text string, nth int, rtl bool) {
	t.Helper()
	box := pageFrame(app.Query(taskBox)[nth])
	line, ok := richeditor.PageCoordsIn(app, s, posOf(t, s, text), 1)
	if !ok {
		t.Fatal("no coordinates")
	}
	middle := float64(box.Origin.Y + box.Size.Height/2)
	if d := middle - (line.Y + line.Height/2); math.Abs(d) > 0.51 {
		t.Fatalf("the box of %q is %v off its line: %+v on %+v", text, d, box, line)
	}
	item := pageFrame(app.Find("text:" + text))
	if left := box.Origin.X+box.Size.Width <= item.Origin.X; left == rtl || rtl && box.Origin.X < item.Origin.X+item.Size.Width {
		t.Fatalf("the box %+v is on the wrong side of %+v", box, item)
	}
}

func TestTaskCheckboxStaysOnItsFirstLine(t *testing.T) {
	box := core.Style{Width: core.Pt(14), Height: core.Pt(14)}
	for _, tc := range []struct {
		name   string
		styles richeditor.Styles
		rtl    bool
	}{
		{name: "default", styles: richeditor.Styles{TaskCheckbox: box}},
		{name: "no size of its own"},
		{name: "large content", styles: richeditor.Styles{TaskCheckbox: box, Content: core.Style{FontSize: 28, LineHeight: 44, Padding: core.All(12)}}},
		{name: "large paragraphs", styles: richeditor.Styles{TaskCheckbox: box,
			Nodes: map[string]core.Style{"paragraph": {FontSize: 24, LineHeight: 40, Margin: core.Edges{Top: 6}}, "taskItem": {Padding: core.Edges{Top: 3}}}}},
		{name: "a large mark", styles: richeditor.Styles{TaskCheckbox: box, Marks: map[string]core.Style{"bold": {FontSize: 40}}}},
		{name: "right to left", styles: richeditor.Styles{TaskCheckbox: box}, rtl: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s := session(t, "- [x] **one** two three four five six seven eight nine ten eleven twelve thirteen fourteen fifteen\n- [ ] second\n")
			if tc.styles.Nodes == nil {
				tc.styles.Nodes = map[string]core.Style{}
			}
			tc.styles.Nodes["taskList"] = core.Style{Padding: core.Edges{Left: 24}}
			app := nsgotest.Start(t, view(s, func(v *richeditor.View) {
				v.Styles = tc.styles
				if tc.rtl {
					v.Style.LayoutDirection = core.DirectionRTL
				}
			}), desktop())
			app.Settle()
			check := func() {
				t.Helper()
				wantTaskOnLine(t, app, s, "one", 0, tc.rtl)
				wantTaskOnLine(t, app, s, "second", 1, tc.rtl)
			}
			check()
			app.Post(func() { s.SetEditable(false) })
			app.Settle()
			check()
		})
	}
}

func TestTaskCheckboxFollowsItsLineAsTheTextChanges(t *testing.T) {
	s := session(t, "- [ ] one\n- [ ] second\n")
	app := nsgotest.Start(t, view(s, func(v *richeditor.View) {
		v.Styles.Marks = map[string]core.Style{"bold": {FontSize: 40}}
		v.Styles.Nodes = map[string]core.Style{"taskList": {Padding: core.Edges{Left: 24}}}
	}), desktop())
	app.Settle()
	at := posOf(t, s, "one")
	caretAt(app, s, at, at+3)
	app.Post(func() { s.RunNamed("toggleBold", nil) })
	app.Settle()
	wantTaskOnLine(t, app, s, "one", 0, false)
	wantTaskOnLine(t, app, s, "second", 1, false)
}

func TestTaskCheckboxShowsACheckMark(t *testing.T) {
	s := session(t, "- [x] done\n- [ ] open\n")
	app := nsgotest.Start(t, view(s), desktop())
	app.Settle()
	shown := func(nth int) bool {
		box := app.Query(taskBox)[nth]
		mark := box.Children[0]
		if mark.Text != "✓" {
			t.Fatalf("the box holds %+v", mark)
		}
		if box.Style.Background != 0 || box.Style.BorderWidth != 0 {
			t.Fatalf("base's box has a look: %+v", box.Style)
		}
		return mark.Style.Opacity == 1
	}
	if !shown(0) || shown(1) {
		t.Fatalf("marks shown: %v and %v", shown(0), shown(1))
	}
	app.Press(taskBox + " >> nth=1")
	app.Settle()
	if box := app.Query(taskBox)[1]; !shown(1) || !box.Props.Selected || box.Props.Role != core.RoleCheckbox {
		t.Fatal("a press did not check the box")
	}
	app.Post(func() { s.SetEditable(false) })
	app.Settle()
	if box := app.Query(taskBox)[1]; !shown(1) || !box.Props.Disabled {
		t.Fatal("a read-only editor's box takes presses or loses its check")
	}
}

// TestTaskCheckboxIsContentInAReadOnlyEditor keeps the look of a check and
// answers no pointer while the editor is read-only.
func TestTaskCheckboxIsContentInAReadOnlyEditor(t *testing.T) {
	line, fill, over := core.RGB(0x111111), core.RGB(0x222222), core.RGB(0x333333)
	s := session(t, "- [x] done\n- [ ] open\n")
	app := nsgotest.Start(t, view(s, func(v *richeditor.View) {
		v.Styles.Nodes = map[string]core.Style{"taskList": {Padding: core.Edges{Left: 24}}}
		v.Styles.TaskCheckbox = core.Style{Width: core.Pt(16), Height: core.Pt(16), BorderWidth: 1, BorderColor: line,
			Selected: &core.Style{Background: fill}, Hover: &core.Style{BorderColor: over}, Active: &core.Style{BorderColor: over}}
	}), desktop())
	app.Settle()
	look := func(nth int, hover bool) nsgotest.ViewStyle {
		app.Hover("id:rich-editor-content >> text:open")
		if hover {
			app.Hover(taskBox + " >> nth=" + strconv.Itoa(nth))
		}
		app.Settle()
		return app.Query(taskBox)[nth].Style
	}
	if look(1, true).BorderColor != over {
		t.Fatal("an editor's box does not follow the pointer")
	}
	for nth := range 2 {
		app.Post(func() { s.SetEditable(true) })
		app.Settle()
		want := look(nth, false)
		app.Post(func() { s.SetEditable(false) })
		app.Settle()
		for _, hover := range []bool{false, true} {
			got := look(nth, hover)
			if got.Background != want.Background || got.BorderColor != want.BorderColor || got.Opacity != want.Opacity {
				t.Errorf("box %d, hovered %v, looks %+v, want %+v", nth, hover, got, want)
			}
		}
		if box := app.Query(taskBox)[nth]; !box.Props.Disabled || box.Props.Selected != (nth == 0) {
			t.Errorf("box %d is disabled %v, selected %v", nth, box.Props.Disabled, box.Props.Selected)
		}
	}
}

func TestTaskCheckboxIsTheAppsToDraw(t *testing.T) {
	s := session(t, "- [x] done\n- [ ] open\n")
	app := nsgotest.Start(t, view(s, func(v *richeditor.View) {
		v.TaskCheckbox = func(_ *core.Scope, checked func() bool) core.Node {
			return core.Text{ContentFunc: func() string {
				if checked() {
					return "yes"
				}
				return "no"
			}}
		}
	}), desktop())
	app.Settle()
	app.Press(taskBox + " >> nth=1")
	app.Settle()
	if n := len(app.Query("text:yes")); n != 2 || app.Exists("text:✓") {
		t.Fatalf("%d boxes of the app's are checked", n)
	}
}
