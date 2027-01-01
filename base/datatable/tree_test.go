package datatable_test

import (
	"fmt"
	"slices"
	"testing"

	"github.com/nsgo-dev/nsgo/base/datatable"
	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/nsgotest"
)

// treeNode is a row of the test's tree: its name, level and whether rows come under it.
type treeNode struct {
	name   string
	level  int
	folder bool
}

var treeNodes = []treeNode{{"app", 1, true}, {"src", 2, true}, {"main", 3, false}, {"docs", 2, false}, {"readme", 1, false}}

// treeTable is a mounted tree table: what it asked for, and the names of its rows shown.
type treeTable struct {
	app      *nsgotest.App
	ref      datatable.Ref
	shown    *core.Memo[[]int]
	toggles  []string
	presses  int
	selected []int
}

func newTreeTable(t *testing.T, rtl bool, edit func(*datatable.DataTable)) *treeTable {
	tt := &treeTable{}
	tt.app = nsgotest.Start(t, func(cx *core.Scope) core.Node {
		closed := core.NewSignalFunc(cx, map[string]bool{}, func(a, b map[string]bool) bool { return false })
		tt.shown = core.NewMemoFunc(cx, func() []int {
			var out []int
			under := 0
			for i, n := range treeNodes {
				if under > 0 && n.level > under {
					continue
				}
				under = 0
				out = append(out, i)
				if closed.Get()[n.name] {
					under = n.level
				}
			}
			return out
		}, slices.Equal)
		at := func(row int) treeNode { return treeNodes[tt.shown.Get()[row]] }
		p := datatable.DataTable{
			TestID: "table", Label: "Files", Ref: &tt.ref, NoColumnSelect: true,
			Columns: func() []datatable.Column {
				return []datatable.Column{{Key: "name", Width: 200}, {Key: "size", Width: 100}}
			},
			RowCount: func() int { return len(tt.shown.Get()) },
			Text: func(row, col int) string {
				if col == 1 {
					return "1 MB"
				}
				return at(row).name
			},
			RowTree: func(row int) datatable.TreeState {
				n := at(row)
				return datatable.TreeState{Level: n.level, Expandable: n.folder, Expanded: n.folder && !closed.Get()[n.name]}
			},
			OnRowToggle: func(row int, expand bool) {
				name := treeNodes[tt.shown.GetUntracked()[row]].name
				tt.toggles = append(tt.toggles, fmt.Sprint(name, " ", expand))
				next := map[string]bool{name: !expand}
				for k, v := range closed.GetUntracked() {
					if k != name {
						next[k] = v
					}
				}
				closed.Set(next)
			},
			OnRowPress:        func(datatable.Press) { tt.presses++ },
			OnSelectionChange: func(s datatable.Selection) { tt.selected = append(tt.selected, s.Row) },
			RenderCell: func(cx *core.Scope, cell func() datatable.Cell) core.Node {
				first := core.NewMemo(cx, func() bool { return cell().Key == "name" })
				return core.View{Style: core.Style{Direction: core.Row}, Children: []core.Node{
					core.Show{When: first.Get, Then: func(*core.Scope) core.Node {
						return datatable.Disclosure{Style: core.Style{Width: core.Pt(20), Height: core.Pt(20)}, LabelFunc: func() string { return "Contents of " + cell().Text }, TestIDFunc: func() string { return "toggle-" + cell().Text }}
					}},
					core.Text{ContentFunc: func() string { return cell().Text }},
				}}
			},
			Style: core.Style{Width: core.Pt(300), Height: core.Pt(232)},
		}
		if edit != nil {
			edit(&p)
		}
		return p
	}, nsgotest.Size(300, 232), nsgotest.Environment(core.Environment{OS: core.OSMacOS, Idiom: core.IdiomDesktop, RTL: rtl}))
	return tt
}

func (tt *treeTable) want(t *testing.T, what string, selected int, toggles ...string) {
	t.Helper()
	if got := tt.ref.Selection().Row; got != selected || !slices.Equal(tt.toggles, toggles) {
		t.Fatalf("%s: row %d is selected and the toggles are %q, want row %d and %q", what, got, tt.toggles, selected, toggles)
	}
}

func TestDisclosureIsFoundByItsRow(t *testing.T) {
	tt := newTreeTable(t, false, nil)
	tt.app.Press("id:toggle-src")
	tt.want(t, "pressing src's disclosure", -1, "src false")
	tt.app.Press("id:toggle-app")
	tt.want(t, "pressing app's disclosure", -1, "src false", "app false")
	if tt.app.Exists("id:toggle-src") || !tt.app.Exists("id:toggle-readme") {
		t.Error("a disclosure kept the ID of the row it was in")
	}
}

func TestDisclosurePressTogglesWithoutSelecting(t *testing.T) {
	tt := newTreeTable(t, false, nil)
	app := tt.app
	// The disclosure is the first 20 points of the first column, centered in rows of 32.
	disclosure := func(row int) core.Point { return core.Point{X: 10, Y: core.Points(row*32 + 16)} }
	app.PressAt("id:data-table-hit", core.Point{X: 100, Y: 16})
	tt.want(t, "a press beside a disclosure", 0)
	app.PressAt("id:data-table-hit", disclosure(1))
	tt.want(t, "a press on a disclosure", 0, "src false")
	app.PressAt("id:data-table-hit", disclosure(1))
	tt.want(t, "another one", 0, "src false", "src true")
	if tt.presses != 1 || len(tt.selected) != 1 {
		t.Fatalf("%d row presses and selections %v, want those of the press beside the disclosure", tt.presses, tt.selected)
	}
	// A row that does not expand is pressed where its disclosure would be.
	app.PressAt("id:data-table-hit", disclosure(2))
	tt.want(t, "a press on a leaf's place", 2, "src false", "src true")
}

func TestDisclosurePressTakesTheKeyboard(t *testing.T) {
	tt := newTreeTable(t, false, nil)
	if tt.app.Find("id:table").Focused {
		t.Fatal("the table starts with the keyboard")
	}
	tt.app.PressAt("id:data-table-hit", core.Point{X: 10, Y: 16})
	if !tt.app.Find("id:table").Focused {
		t.Fatal("a press on a disclosure did not give the table the keyboard")
	}
	tt.want(t, "the press", -1, "app false")
}

func TestTreeTableAccessibility(t *testing.T) {
	tt := newTreeTable(t, false, nil)
	app := tt.app
	if role := app.Find("id:table").Props.Role; role != core.RoleTreeGrid {
		t.Fatalf("the grid's role is %v, want a tree grid", role)
	}
	row := func(name string) *nsgotest.View {
		v := app.Find("text:" + name)
		for v != nil && v.Props.Role != core.RoleRow {
			v = v.Parent
		}
		return v
	}
	for _, n := range treeNodes {
		p := row(n.name).Props
		if p.Level != n.level || p.Expandable != n.folder || p.Expanded != n.folder {
			t.Errorf("row %s has level %d, expandable %v, expanded %v", n.name, p.Level, p.Expandable, p.Expanded)
		}
		if has := p.HasAction(core.ActionCollapse); has != n.folder || p.HasAction(core.ActionExpand) {
			t.Errorf("row %s offers collapse %v, want %v", n.name, has, n.folder)
		}
	}
	app.AccessibilityAction("role:row src", core.ActionCollapse)
	if p := row("src").Props; p.Expanded || !p.HasAction(core.ActionExpand) {
		t.Errorf("the collapsed row has expanded %v and actions %v", p.Expanded, p.Actions)
	}
	app.AccessibilityAction("role:row src", core.ActionExpand)
	// The named disclosure is a button of its own.
	app.Press("role:button Contents of src")
	tt.want(t, "assistive technology", -1, "src false", "src true", "src false")
	for name, folder := range map[string]bool{"src": true, "docs": false} {
		if hidden := app.Find("role:button Contents of " + name).Props.ElementsHidden; hidden == folder {
			t.Errorf("the disclosure of %s is hidden from assistive technology: %v", name, hidden)
		}
	}
}

func TestTreeTableKeys(t *testing.T) {
	for _, c := range []struct {
		name      string
		rtl       bool
		edit      func(*datatable.DataTable)
		open, out string
	}{
		{"left to right", false, nil, "right", "left"},
		{"right to left", true, nil, "left", "right"},
		{"several rows", false, func(p *datatable.DataTable) { p.MultiSelect = true }, "right", "left"},
		{"columns selecting", false, func(p *datatable.DataTable) { p.NoColumnSelect = false }, "right", "left"},
	} {
		t.Run(c.name, func(t *testing.T) {
			tt := newTreeTable(t, c.rtl, c.edit)
			app := tt.app
			row := func(want int, toggles ...string) {
				t.Helper()
				got := tt.ref.Selection().Row
				if rows := tt.ref.SelectedRows(); len(rows) == 1 {
					got = rows[0]
				}
				if got != want || !slices.Equal(tt.toggles, toggles) {
					t.Fatalf("row %d is selected and the toggles are %q, want row %d and %q", got, tt.toggles, want, toggles)
				}
			}
			app.Focus("id:table")
			app.Key("down")
			row(0)
			// Into the open folders, to the first leaf, where it stays.
			for range 4 {
				app.Key(c.open)
			}
			row(2)
			// A leaf goes to its parent, which closes, then to its own.
			app.Key(c.out)
			row(1)
			app.Key(c.out)
			row(1, "src false")
			app.Key(c.out)
			row(0, "src false")
			// From the second child, past its sibling.
			app.Key("down")
			app.Key("down")
			row(2, "src false")
			app.Key(c.out)
			row(0, "src false")
			app.Key(c.out)
			row(0, "src false", "app false")
			// A closed root stays.
			app.Key(c.out)
			row(0, "src false", "app false")
			app.Key(c.open)
			row(0, "src false", "app false", "app true")
		})
	}
}

func TestTreeTableWithCellsSelectingMovesByCells(t *testing.T) {
	tt := newTreeTable(t, false, func(p *datatable.DataTable) {
		p.CellSelect, p.NoRowHeader = func() bool { return true }, true
	})
	tt.app.Focus("id:table")
	tt.app.Key("down")
	tt.app.Key("right")
	if s := tt.ref.Selection(); s.Row != 0 || s.Column != 1 || len(tt.toggles) != 0 {
		t.Fatalf("selection = %+v and toggles %q, want the next cell", s, tt.toggles)
	}
}

func TestRowsOutsideATreeSayNothingOfOne(t *testing.T) {
	app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
		return datatable.DataTable{TestID: "table", Columns: func() []datatable.Column { return tableColumns(2) }, RowCount: func() int { return 3 },
			Text: func(row, col int) string { return fmt.Sprintf("R%dC%d", row, col) }, Style: core.Style{Width: core.Pt(300), Height: core.Pt(200)}}
	}, nsgotest.Size(300, 200))
	if role := app.Find("id:table").Props.Role; role != core.RoleGrid {
		t.Errorf("the grid's role is %v", role)
	}
	for _, v := range app.Query("role:row") {
		if v.Props.Level != 0 || v.Props.Expandable || v.Props.Actions != nil {
			t.Fatalf("a row has level %d, expandable %v and actions %v", v.Props.Level, v.Props.Expandable, v.Props.Actions)
		}
	}
}

// The desktops' horizontal scroll bar lies over the last row in view: a press on it is not one of the disclosure under it.
func TestScrollBarOverADisclosureKeepsItsPresses(t *testing.T) {
	outside := 0
	toggles := 0
	var ref datatable.Ref
	app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
		return core.View{OnPress: func(core.PressEvent) { outside++ }, Children: []core.Node{datatable.DataTable{
			TestID: "table", Ref: &ref, Columns: func() []datatable.Column { return tableColumns(5) }, RowCount: func() int { return 2 },
			RowTree:     func(int) datatable.TreeState { return datatable.TreeState{Level: 1, Expandable: true} },
			OnRowToggle: func(int, bool) { toggles++ },
			RenderCell: func(*core.Scope, func() datatable.Cell) core.Node {
				return datatable.Disclosure{Style: core.Style{Width: core.Pt(20), Height: core.Pt(32)}}
			},
			Style: core.Style{Width: core.Pt(300), Height: core.Pt(32 * 3)},
		}}}
	}, nsgotest.Size(300, 200), nsgotest.Environment(core.Environment{OS: core.OSMacOS, Idiom: core.IdiomDesktop}))
	app.PressAt("id:table", core.Point{X: 10, Y: 32*3 - 6})
	if toggles != 0 || ref.Selection() != datatable.NoTableSelection || outside != 1 {
		t.Fatalf("a press on the scroll bar toggled %d times and selected %+v, reaching the view around the table %d times", toggles, ref.Selection(), outside)
	}
	app.PressAt("id:table", core.Point{X: 10, Y: 32*2 + 8})
	if toggles != 1 {
		t.Fatalf("a press on the disclosure over the bar toggled %d times, want once", toggles)
	}
}
