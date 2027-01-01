package datatable

import (
	"fmt"
	"testing"

	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/nsgotest"
)

func buildBenchRows(n int) *Rows {
	names := make([]string, n)
	cats := make([]string, n)
	prices := make([]float64, n)
	deltas := make([]string, n)
	active := make([]bool, n)
	for i := range n {
		names[i] = fmt.Sprintf("Instrument-%05d", i)
		cats[i] = fmt.Sprintf("Sector-%d", i%12)
		prices[i] = float64(100 + (i%500)*2)
		if i%2 == 0 {
			deltas[i] = fmt.Sprintf("+%d.%02d%%", i%10, i%100)
		} else {
			deltas[i] = fmt.Sprintf("-%d.%02d%%", i%10, i%100)
		}
		active[i] = i%3 != 0
	}
	return NewRows(n).
		Texts("name", names).
		Texts("cat", cats).
		Numbers("price", prices).
		Texts("delta", deltas).
		Bools("active", active)
}

func BenchmarkDataTableVirtualizedUpdates5k(b *testing.B) {
	rowsData := buildBenchRows(5000)
	cols := []Column{
		{Key: "name", Title: "Name", Width: 160, Fixed: true, Sortable: true},
		{Key: "cat", Title: "Category", Width: 120, Sortable: true},
		{Key: "price", Title: "Price", Width: 100, Align: AlignEndColumn, Sortable: true},
		{Key: "delta", Title: "Change", Width: 100, Align: AlignEndColumn, Sortable: true,
			PositiveStyle: new(core.Style{Color: core.RGB(0x16a34a)}),
			NegativeStyle: new(core.Style{Color: core.RGB(0xdc2626)})},
		{Key: "active", Title: "Active", Width: 80},
	}
	var sortSig *core.Signal[Sort]
	var countSig *core.Signal[int]
	var ref Ref
	app := nsgotest.Start(b, func(cx *core.Scope) core.Node {
		sortSig = core.NewSignal(cx, Sort{})
		countSig = core.NewSignal(cx, 5000)
		return DataTable{
			Ref:      &ref,
			Columns:  func() []Column { return cols },
			Data:     func() *Rows { return rowsData },
			RowCount: countSig.Get,
			Sort:     sortSig.Get,
			StylesFunc: func() Styles {
				return Styles{
					Header:      core.Style{Background: core.RGB(0xf4f4f5)},
					HeaderCell:  core.Style{Padding: core.Edges{Left: 8, Right: 8, Top: 4, Bottom: 4}},
					Row:         core.Style{Background: core.RGB(0xffffff)},
					RowOdd:      core.Style{Background: core.RGB(0xfafafa)},
					RowSelected: core.Style{Background: core.RGB(0xdbeafe)},
					Cell:        core.Style{Padding: core.Edges{Left: 8, Right: 8, Top: 4, Bottom: 4}},
				}
			},
			Stripe: func() bool { return true },
			Style:  core.Style{Width: core.Pt(600), Height: core.Pt(480)},
		}
	}, nsgotest.Size(600, 480))
	app.Settle()

	b.ReportAllocs()
	b.ResetTimer()
	for i := range b.N {
		app.Post(func() {
			switch i % 4 {
			case 0:
				ref.ScrollToRow((i*37)%4500, false)
			case 1:
				sortSig.Set(Sort{Key: "price", Descending: (i/4)%2 == 1})
			case 2:
				countSig.Set(2500 + (i%5)*500)
			case 3:
				ref.Select(Selection{Row: (i * 19) % 2500, Column: -1})
			}
		})
		app.Settle()
	}
}

func BenchmarkDataTableCellSign(b *testing.B) {
	samples := []string{"+12.34%", "-5.60%", "1,234.56", "0.00", "Instrument-00123", "−4.2%", "42", "   "}
	b.ReportAllocs()
	for b.Loop() {
		sum := 0
		for _, s := range samples {
			sum += cellSign(s)
		}
		if sum == 999 {
			b.Fatal("unreachable")
		}
	}
}

func BenchmarkDataTableColumnUpdateAndLookup(b *testing.B) {
	specs := make([]columnSpec, 60)
	for i := range specs {
		specs[i] = columnSpec{width: 100, min: 40, max: 600, fixed: i < 2}
	}
	cols := newTableColumns(specs)
	oldOf := func(def int) int { return def }

	b.Run("Updated60Cols", func(b *testing.B) {
		b.ReportAllocs()
		for b.Loop() {
			cols = cols.updated(specs, oldOf)
		}
	})
	b.Run("DisplayAtAndVisible", func(b *testing.B) {
		b.ReportAllocs()
		for b.Loop() {
			_ = cols.displayAt(420, 1200, 600)
			_, _ = cols.visible(1200, 1800)
		}
	})
}

func BenchmarkDataTableDumpAndCopy5k(b *testing.B) {
	rowsData := buildBenchRows(5000)
	cx := core.NewRoot(core.RootOptions{})
	defs := []Column{
		{Key: "name", Width: 160},
		{Key: "cat", Width: 120},
		{Key: "price", Width: 100},
		{Key: "delta", Width: 100},
		{Key: "active", Width: 80},
	}
	specs := make([]columnSpec, len(defs))
	for i, d := range defs {
		specs[i] = d.spec()
	}
	tbl := &dataTable{
		p: DataTable{
			Data:        func() *Rows { return rowsData },
			MultiSelect: true,
		},
		cx: cx,
		st: &tableState{
			columns:    newTableColumns(specs),
			defs:       defs,
			loadMoreAt: -1,
			anchorRow:  -1,
		},
		layoutRev: core.NewSignal(cx, 0),
		dataRev:   core.NewSignal(cx, 0),
	}
	tbl.st.selectedRows = rangeSelection(0, 4999, 5000)

	b.Run("Dump5kRows", func(b *testing.B) {
		b.ReportAllocs()
		for b.Loop() {
			d := tbl.dump(0, 5000)
			if len(d.Rows) != 5000 {
				b.Fatalf("rows=%d", len(d.Rows))
			}
		}
	})
	b.Run("SelectionText5kRows", func(b *testing.B) {
		b.ReportAllocs()
		for b.Loop() {
			txt, ok := tbl.selectionText()
			if !ok || len(txt) == 0 {
				b.Fatal("empty selection text")
			}
		}
	})
}
