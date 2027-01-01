package datatable_test

import (
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/nsgo-dev/nsgo/base/datatable"
	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/nsgotest"
)

// columnsApp is a table whose columns are what a signal holds, with what it reported.
type columnsApp struct {
	*nsgotest.App
	columns *core.Signal[[]datatable.Column]
	sort    *core.Signal[datatable.Sort]
	ref     datatable.Ref
	resized []string
	moves   []datatable.ColumnMove
}

func newColumnsApp(t *testing.T, cols []datatable.Column) *columnsApp {
	a := &columnsApp{}
	data := datatable.NewRows(2)
	for _, key := range []string{"a", "b", "c", "d"} {
		data.Texts(key, []string{key + "0", key + "1"})
	}
	a.App = nsgotest.Start(t, func(cx *core.Scope) core.Node {
		a.columns = core.NewSignalFunc(cx, cols, func(x, y []datatable.Column) bool { return false })
		a.sort = core.NewSignal(cx, datatable.Sort{Key: "b"})
		return datatable.DataTable{
			TestID: "table", Ref: &a.ref, Columns: a.columns.Get, Data: func() *datatable.Rows { return data },
			Sort: a.sort.Get, OnSortChange: a.sort.Set,
			OnColumnResize: func(key string, w core.Points) { a.resized = append(a.resized, fmt.Sprint(key, " ", w)) },
			OnColumnMove:   func(m datatable.ColumnMove) { a.moves = append(a.moves, m) },
			Style:          core.Style{Width: core.Pt(600), Height: core.Pt(200)},
			Styles:         datatable.Styles{HeaderCellSorted: core.Style{Opacity: core.Alpha(0.5)}},
		}
	}, nsgotest.Size(600, 200), nsgotest.Environment(core.Environment{OS: core.OSMacOS, Idiom: core.IdiomDesktop}))
	return a
}

func (a *columnsApp) set(cols ...datatable.Column) {
	a.Post(func() { a.columns.Set(cols) })
	a.Settle()
}

// header says each title from the left: its text, ^ or v when its look and its chevrons say it is sorted, + and = with the keys its sort button and its resize handle are named by, and its sort for assistive technology.
func (a *columnsApp) header(t *testing.T) []string {
	t.Helper()
	views := a.Query("role:columnheader")
	slices.SortFunc(views, func(x, y *nsgotest.View) int { return int(pageX(x) - pageX(y)) })
	var out []string
	for _, v := range views {
		title, tools := "", ""
		up, down := false, false
		var walk func(v *nsgotest.View)
		walk = func(v *nsgotest.View) {
			if v.Text != "" {
				title = v.Text
			}
			if key, ok := strings.CutPrefix(v.Props.TestID, "sort:"); ok {
				tools += "+" + key
				chevrons := v.Children[0].Children
				up, down = chevrons[0].Props.Selected, chevrons[1].Props.Selected
			}
			if key, ok := strings.CutPrefix(v.Props.TestID, "resize:"); ok {
				tools += "=" + key
			}
			for _, c := range v.Children {
				walk(c)
			}
		}
		walk(v)
		if look := v.Style.Opacity == 0.5; look != (up || down) {
			t.Errorf("title %s: sorted look %v, chevrons %v %v", title, look, up, down)
		}
		if up {
			title += "^"
		}
		if down {
			title += "v"
		}
		for _, action := range actionsOf(v) {
			if action.Name == "sort" {
				tools += " " + action.Label
			}
		}
		out = append(out, title+tools)
	}
	return out
}

func TestDataTableHeaderFollowsTheColumns(t *testing.T) {
	col := func(key string, sortable bool) datatable.Column {
		return datatable.Column{Key: key, Title: strings.ToUpper(key), Width: 100, Sortable: sortable}
	}
	a, b, c, d := col("a", true), col("b", true), col("c", false), col("d", true)
	app := newColumnsApp(t, []datatable.Column{a, b, c})
	want := func(when string, titles ...string) {
		t.Helper()
		if got := app.header(t); !slices.Equal(got, titles) {
			t.Fatalf("%s: header %q, want %q", when, got, titles)
		}
	}
	want("at first", "A=a+a Sort by A", "B^=b+b Sort by B", "C=c")
	titleB, titleC := app.Find("B").ID, app.Find("C").ID

	app.set(b, c)
	want("without its first column", "B^=b+b Sort by B", "C=c")
	if app.Find("B").ID != titleB || app.Find("C").ID != titleC {
		t.Error("dropping a column mounted the titles of the others again")
	}
	if !app.Exists("b0") || !app.Exists("c1") || app.Exists("a0") {
		t.Error("the cells do not show the columns' data")
	}
	app.Press("id:sort:b")
	if s := app.sort.GetUntracked(); s != (datatable.Sort{Key: "b", Descending: true}) {
		t.Errorf("sort %+v after pressing B's title, want b descending", s)
	}
	want("sorted again", "Bv=b+b Sort by B", "C=c")
	app.Drag("id:resize:c", core.Point{X: 10}, core.Point{X: 30})
	if len(app.resized) == 0 || app.resized[len(app.resized)-1] != "c 130" {
		t.Errorf("resized %q, want c at 130", app.resized)
	}

	// As many columns as before, others in their places and with other props.
	b.Title, b.NoResize, c.Sortable = "Bee", true, true
	app.set(d, b, c)
	want("with a new first column", "D=d+d Sort by D", "Beev+b Sort by Bee", "C=c+c Sort by C")
	app.Press("id:sort:d")
	want("sorted by the new column", "D^=d+d Sort by D", "Bee+b Sort by Bee", "C=c+c Sort by C")
	app.Press("Bee")
	if s := app.ref.Selection(); s != (datatable.Selection{Row: -1, Column: 1}) {
		t.Errorf("selection %+v after pressing Bee, want column 1", s)
	}

	app.set(c, d)
	want("without the selected column", "D^=d+d Sort by D", "C=c+c Sort by C")
	if s := app.ref.Selection(); s != datatable.NoTableSelection {
		t.Errorf("selection %+v once its column is gone, want none", s)
	}
}

// Columns without a key are named by their places alone.
func TestDataTableHeaderFollowsColumnsWithoutKeys(t *testing.T) {
	app := newColumnsApp(t, []datatable.Column{{Title: "One"}, {Title: "Two"}, {Title: "Three"}})
	app.Press("Three")
	app.set(datatable.Column{Title: "Uno"}, datatable.Column{Title: "Dos"}, datatable.Column{Title: "Tres"})
	if got := app.header(t); !slices.Equal(got, []string{"Uno=", "Dos=", "Tres="}) {
		t.Fatalf("header %q", got)
	}
	if s := app.ref.Selection(); s.Column != 2 {
		t.Errorf("selection %+v, want the third column still", s)
	}
}

// A drag of a title or of its edge goes on with its column as another one goes, and ends with its own.
func TestDataTableColumnDragsFollowTheColumns(t *testing.T) {
	cols := func(keys string) []datatable.Column {
		var out []datatable.Column
		for _, k := range keys {
			out = append(out, datatable.Column{Key: string(k), Title: strings.ToUpper(string(k)), Width: 100})
		}
		return out
	}
	app := newColumnsApp(t, cols("abcd"))
	mouse := core.PointerState{Pointer: core.PointerMouse}
	drag := app.TouchWith("C", core.Point{X: 20, Y: 10}, mouse)
	drag.Move(core.Point{X: 60, Y: 10})
	drag.Move(core.Point{X: 130, Y: 10})
	app.set(cols("bcd")...)
	drag.Lift()
	app.Settle()
	if len(app.moves) != 1 || app.moves[0].Key != "c" || !slices.Equal(app.moves[0].Order, []string{"b", "d", "c"}) {
		t.Fatalf("moves %+v, want c after d", app.moves)
	}

	drag = app.TouchWith("id:resize:c", core.Point{X: 1, Y: 10}, mouse)
	drag.Move(core.Point{X: 20, Y: 10})
	drag.Move(core.Point{X: 30, Y: 10})
	app.Settle()
	app.set(cols("d")...)
	drag.Move(core.Point{X: 40, Y: 10})
	drag.Lift()
	app.Settle()
	if len(app.resized) == 0 {
		t.Error("a drag of c's edge did not resize it")
	}
	for _, r := range app.resized {
		if !strings.HasPrefix(r, "c ") {
			t.Errorf("a drag of c's edge resized %s", r)
		}
	}
}

func actionsOf(v *nsgotest.View) []core.AccessibilityAction {
	if v.Props.Actions == nil {
		return nil
	}
	return *v.Props.Actions
}

// TestDataTableNewColumnsShowWhereTheAppHasThem adds columns among those there are: each shows after the column before it in Columns, also once a user moved one.
func TestDataTableNewColumnsShowWhereTheAppHasThem(t *testing.T) {
	col := func(key string) datatable.Column { return datatable.Column{Key: key, Title: key, Width: 80} }
	left := func(key string) datatable.Column { c := col(key); c.Fixed = true; return c }
	right := func(key string) datatable.Column { c := left(key); c.FixedRight = true; return c }
	var title func(v *nsgotest.View) string
	title = func(v *nsgotest.View) string {
		text := v.Text
		for _, c := range v.Children {
			text += title(c)
		}
		return text
	}
	shown := func(a *columnsApp) string {
		views := a.Query("role:columnheader")
		slices.SortFunc(views, func(x, y *nsgotest.View) int { return int(pageX(x) - pageX(y)) })
		var keys []string
		for _, v := range views {
			keys = append(keys, title(v))
		}
		return strings.Join(keys, " ")
	}
	a := newColumnsApp(t, []datatable.Column{col("a"), col("d")})
	for _, step := range []struct {
		columns []datatable.Column
		want    string
	}{
		{[]datatable.Column{col("a"), col("b"), col("c"), col("d")}, "a b c d"},
		{[]datatable.Column{col("a"), col("d")}, "a d"},
		{[]datatable.Column{col("a"), col("b"), col("d")}, "a b d"},
		{[]datatable.Column{col("c"), col("a"), col("b"), col("d")}, "c a b d"},
		{[]datatable.Column{left("b"), col("a"), right("d")}, "b a d"},
		{[]datatable.Column{left("c"), left("b"), col("a"), right("d")}, "c b a d"},
	} {
		a.set(step.columns...)
		if got := shown(a); got != step.want {
			t.Errorf("the columns show as %q, want %q", got, step.want)
		}
	}
}
