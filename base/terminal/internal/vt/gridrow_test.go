package vt

import (
	"slices"
	"testing"
)

// TestReadRowMatchesRenderState checks that a row read on its own, in the
// viewport or just below it, is what a render state showing it reads.
func TestReadRowMatchesRenderState(t *testing.T) {
	loadLib(t)
	term, err := NewTerminal(24, 4, Effects{})
	if err != nil {
		t.Fatal(err)
	}
	defer term.Free()
	term.Write([]byte("\x1b[?2027h"))
	for _, line := range []string{
		"plain", "\x1b[1;31mred\x1b[0m \x1b[4;48;2;1;2;3mspan\x1b[0m", "漢字 e\u0301 👍🏽", "\x1b[44m\x1b[K\x1b[0m",
		"\x1b]133;A\x07prompt", "five", "six", "\x1b[7mlast\x1b[0m",
	} {
		term.Write([]byte("\r\n" + line))
	}
	rs, err := NewRenderState()
	if err != nil {
		t.Fatal(err)
	}
	defer rs.Free()
	sb := term.Scrollbar()
	_, rows := term.Size()
	var row GridRow
	for top := 0; top < int(sb.Total)-rows; top++ {
		term.ScrollToRow(top)
		if !term.ReadRow(rows, &row) {
			t.Fatalf("no row below the viewport at %d", top)
		}
		term.ScrollToRow(top + 1)
		if err := rs.Update(term); err != nil {
			t.Fatal(err)
		}
		rs.Rows()
		for range rows {
			rs.NextRow()
		}
		want := rs.RowCells()
		if !slices.Equal(row.RowCells(), want) || row.RowPrompt() != rs.RowPrompt() {
			t.Fatalf("row %d = %+v (%v), want %+v (%v)", top+rows, row.RowCells(), row.RowPrompt(), want, rs.RowPrompt())
		}
		for x, c := range want {
			if c.Style != 0 && row.CellStyle(x) != rs.CellStyle(x) {
				t.Fatalf("row %d cell %d style = %+v, want %+v", top+rows, x, row.CellStyle(x), rs.CellStyle(x))
			}
			if got, want := row.CellGraphemes(x, nil), rs.CellGraphemes(x, nil); !slices.Equal(got, want) {
				t.Fatalf("row %d cell %d = %q, want %q", top+rows, x, string(got), string(want))
			}
		}
	}
	term.ScrollToBottom()
	if term.ReadRow(rows, &row) {
		t.Fatal("a row below the screen")
	}
}
