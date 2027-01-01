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

// sortTable mounts a table with a field before and a button after it, whose columns c1 and c3 to c(n-1) sort, and returns the sorts it asked for.
func sortTable(t *testing.T, columns int, rtl bool, edit func(*datatable.DataTable), setup ...func(*core.Scope)) (*nsgotest.App, *[]string) {
	var sorts []string
	app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
		for _, fn := range setup {
			fn(cx)
		}
		sort := core.NewSignal(cx, datatable.Sort{})
		table := datatable.DataTable{
			TestID: "table", Label: "Quotes",
			Columns: func() []datatable.Column {
				cols := make([]datatable.Column, columns)
				for i := range cols {
					cols[i] = datatable.Column{Key: fmt.Sprint("c", i), Title: fmt.Sprint("Col ", i), Width: 100, Sortable: i == 1 || i > 2}
				}
				return cols
			},
			RowCount: func() int { return 10 },
			Text:     func(row, col int) string { return fmt.Sprintf("R%dC%d", row, col) },
			Sort:     sort.Get,
			OnSortChange: func(s datatable.Sort) {
				sort.Set(s)
				sorts = append(sorts, strings.TrimSpace(s.Key+map[bool]string{true: " descending"}[s.Descending]))
			},
			Style: core.Style{Width: core.Pt(350), Height: core.Pt(200)},
		}
		if edit != nil {
			edit(&table)
		}
		text := core.NewSignal(cx, "")
		return core.View{Children: []core.Node{
			core.Input{TestID: "search", Value: text.Get, OnChange: text.Set, Style: core.Style{Width: core.Pt(100), Height: core.Pt(24)}},
			table,
			core.View{TestID: "after", Role: core.RoleButton, Label: "After", OnPress: func(core.PressEvent) {}, Style: core.Style{Width: core.Pt(80), Height: core.Pt(30)}},
		}}
	}, nsgotest.Size(400, 400), nsgotest.Environment(core.Environment{OS: core.OSMacOS, Idiom: core.IdiomDesktop, RTL: rtl}))
	return app, &sorts
}

// focusedOn is what has the keyboard: a test ID, or the text of the focused title.
func focusedOn(app *nsgotest.App) string {
	for _, id := range []string{"table", "search", "after"} {
		if app.Find("id:" + id).Focused {
			return id
		}
	}
	for _, v := range app.Query("role:columnheader") {
		if v.Focused {
			return textIn(v)
		}
	}
	return ""
}

// textIn is the first text in v.
func textIn(v *nsgotest.View) string {
	if v.Text != "" {
		return v.Text
	}
	for _, c := range v.Children {
		if text := textIn(c); text != "" {
			return text
		}
	}
	return ""
}

func wantFocus(t *testing.T, app *nsgotest.App, keys, want string) {
	t.Helper()
	for k := range strings.FieldsSeq(keys) {
		app.Key(k)
	}
	if got := focusedOn(app); got != want {
		t.Fatalf("after %q the keyboard is on %q, want %q", keys, got, want)
	}
}

func wantSorts(t *testing.T, got *[]string, want ...string) {
	t.Helper()
	if !slices.Equal(*got, want) {
		t.Fatalf("sorts asked for = %q, want %q", *got, want)
	}
}

func TestSortPressKeepsTheKeyboard(t *testing.T) {
	var selected []datatable.Selection
	app, sorts := sortTable(t, 3, false, func(p *datatable.DataTable) {
		p.OnSelectionChange = func(s datatable.Selection) { selected = append(selected, s) }
	})
	wantFocus(t, app, "tab tab down", "table")
	app.Press("id:sort:c1")
	wantFocus(t, app, "down", "table")
	if n := len(selected); n != 2 || selected[1].Row != 1 {
		t.Fatalf("selections = %+v, want rows 0 and 1", selected)
	}
	app.Focus("id:search")
	app.Press("id:sort:c1")
	wantFocus(t, app, "", "search")
	wantSorts(t, sorts, "c1", "c1 descending")
}

func TestSortKeysOnASelectedColumn(t *testing.T) {
	app, sorts := sortTable(t, 3, false, nil)
	// The columns are in reach of the arrow keys, so no title is a Tab stop.
	wantFocus(t, app, "tab tab", "table")
	wantFocus(t, app, "tab", "after")
	wantFocus(t, app, "shift+tab", "table")
	app.Key("enter")
	app.Key("right")
	// Column c0 does not sort.
	app.Key("enter")
	wantSorts(t, sorts)
	app.Key("right")
	app.Key("enter")
	app.Key("space")
	app.Key("enter")
	wantSorts(t, sorts, "c1", "c1 descending", "")
}

func TestSortKeysOnATitle(t *testing.T) {
	for name, edit := range map[string]func(*datatable.DataTable){
		"no column selects": func(p *datatable.DataTable) { p.NoColumnSelect = true },
		"several rows":      func(p *datatable.DataTable) { p.MultiSelect = true },
		"cells select":      func(p *datatable.DataTable) { p.CellSelect = func() bool { return true } },
	} {
		t.Run(name, func(t *testing.T) {
			app, sorts := sortTable(t, 5, false, edit)
			app.Focus("id:table")
			if name == "cells select" {
				// Tab leaves the grid from the last cell.
				for _, key := range []string{"home", "end", "pagedown", "pagedown"} {
					app.Key(key)
				}
			}
			wantFocus(t, app, "tab", "Col 1")
			wantFocus(t, app, "enter space", "Col 1")
			wantSorts(t, sorts, "c1", "c1 descending")
			// c4 is scrolled to.
			wantFocus(t, app, "right", "Col 3")
			wantFocus(t, app, "right", "Col 4")
			wantFocus(t, app, "right", "Col 1")
			wantFocus(t, app, "left", "Col 4")
			wantFocus(t, app, "home", "Col 1")
			wantFocus(t, app, "end", "Col 4")
			app.Key("enter")
			wantSorts(t, sorts, "c1", "c1 descending", "c4")
			wantFocus(t, app, "tab", "after")
			// The title last focused is the one Tab comes back to.
			wantFocus(t, app, "shift+tab", "Col 4")
			wantFocus(t, app, "down", "table")
		})
	}
}

func TestSortTitlesRightToLeftAndUnlooped(t *testing.T) {
	app, _ := sortTable(t, 5, true, func(p *datatable.DataTable) { p.NoColumnSelect, p.NoLoopSelection = true, true })
	app.Focus("id:table")
	wantFocus(t, app, "tab right", "Col 1")
	wantFocus(t, app, "left", "Col 3")
	wantFocus(t, app, "left left", "Col 4")
}

// A wide table's titles are made as they scroll into view, and the focus follows to the last.
func TestSortTitlesOutOfView(t *testing.T) {
	app, _ := sortTable(t, 60, false, func(p *datatable.DataTable) { p.NoColumnSelect = true })
	app.Focus("id:table")
	wantFocus(t, app, "tab end", "Col 59")
	wantFocus(t, app, "right", "Col 1")
}

func TestTitlesAreNoStopWithoutSorting(t *testing.T) {
	for name, edit := range map[string]func(*datatable.DataTable){
		"no OnSortChange": func(p *datatable.DataTable) { p.OnSortChange = nil },
		"no sortable column": func(p *datatable.DataTable) {
			p.Columns = func() []datatable.Column { return []datatable.Column{{Key: "a"}} }
		},
	} {
		t.Run(name, func(t *testing.T) {
			app, _ := sortTable(t, 3, false, func(p *datatable.DataTable) {
				p.NoColumnSelect = true
				edit(p)
			})
			app.Focus("id:table")
			wantFocus(t, app, "tab", "after")
		})
	}
}

// The focused title keeps the keyboard as another column comes before it, and its keys go on sorting its own column.
func TestSortTitleKeepsTheKeyboardAsColumnsChange(t *testing.T) {
	var more *core.Signal[bool]
	app, sorts := sortTable(t, 3, false, func(p *datatable.DataTable) {
		p.NoColumnSelect = true
		p.Columns = func() []datatable.Column {
			cols := []datatable.Column{{Key: "a", Title: "A", Sortable: true}, {Key: "b", Title: "B", Sortable: true}}
			if more.Get() {
				cols = append([]datatable.Column{{Key: "new", Title: "New", Sortable: true}}, cols...)
			}
			return cols
		}
	}, func(cx *core.Scope) { more = core.NewSignal(cx, false) })
	app.Focus("id:table")
	wantFocus(t, app, "tab right", "B")
	app.Post(func() { more.Set(true) })
	app.Settle()
	wantFocus(t, app, "enter", "B")
	wantSorts(t, sorts, "b")
	wantFocus(t, app, "home", "New")
	wantFocus(t, app, "end", "B")
}
