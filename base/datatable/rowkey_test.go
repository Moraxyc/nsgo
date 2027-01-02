package datatable_test

import (
	"fmt"
	"slices"
	"testing"
	"time"

	"github.com/nsgo-dev/nsgo/base/datatable"
	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/internal/driver"
	"github.com/nsgo-dev/nsgo/nsgotest"
)

// A table whose rows move under the pointer counts the presses of one RowKey as one row's, and those of another as another's, whatever their index.
func TestDataTableRowKeyCountsPressesOfOneRow(t *testing.T) {
	type press struct{ row, clicks int }
	for _, keyed := range []bool{true, false} {
		t.Run(fmt.Sprint("RowKey=", keyed), func(t *testing.T) {
			var (
				rows    *core.Signal[[]string]
				presses []press
				doubles []string
			)
			app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
				rows = core.NewSignalFunc(cx, []string{"a", "b", "c"}, slices.Equal)
				p := datatable.DataTable{
					Columns:       func() []datatable.Column { return []datatable.Column{{Key: "name", Width: 200}} },
					RowCount:      func() int { return len(rows.Get()) },
					Text:          func(row, _ int) string { return rows.Get()[row] },
					Style:         core.Style{Width: core.Pt(240), Height: core.Pt(200)},
					OnRowPress:    func(p datatable.Press) { presses = append(presses, press{p.Row, p.Clicks}) },
					OnDoublePress: func(row, _ int) { doubles = append(doubles, rows.GetUntracked()[row]) },
				}
				if keyed {
					p.RowKey = func(row int) string { return rows.Get()[row] }
				}
				return p
			}, nsgotest.Size(300, 260), nsgotest.Environment(core.Environment{OS: core.OSMacOS, Idiom: core.IdiomDesktop}))
			pressTwice := func(y1 core.Points, then []string, y2 core.Points) {
				app.Advance(time.Second)
				presses, doubles = nil, nil
				app.Post(func() { rows.Set([]string{"a", "b", "c"}) })
				app.Settle()
				app.PressAt("id:data-table-hit", driver.Point{X: 50, Y: y1})
				app.Post(func() { rows.Set(then) })
				app.Settle()
				app.PressAt("id:data-table-hit", driver.Point{X: 50, Y: y2})
			}

			pressTwice(16, []string{"a", "b", "c"}, 16)
			if !slices.Equal(presses, []press{{0, 1}, {0, 2}}) || !slices.Equal(doubles, []string{"a"}) {
				t.Errorf("a row at rest: presses %v, double presses %q", presses, doubles)
			}

			// Another row is under the pointer by the second press.
			pressTwice(16, []string{"c", "b", "a"}, 16)
			want, twice := []press{{0, 1}, {0, 2}}, []string{"c"}
			if keyed {
				want, twice = []press{{0, 1}, {0, 1}}, nil
			}
			if !slices.Equal(presses, want) || !slices.Equal(doubles, twice) {
				t.Errorf("another row at the index: presses %v, double presses %q, want %v and %q", presses, doubles, want, twice)
			}

			// The row moves an index down, still under the pointer.
			pressTwice(31, []string{"new", "a", "b", "c"}, 33)
			want, twice = []press{{0, 1}, {1, 1}}, nil
			if keyed {
				want, twice = []press{{0, 1}, {1, 2}}, []string{"a"}
			}
			if !slices.Equal(presses, want) || !slices.Equal(doubles, twice) {
				t.Errorf("the row at another index: presses %v, double presses %q, want %v and %q", presses, doubles, want, twice)
			}
		})
	}
}
