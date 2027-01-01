//go:build linux && !android

package linux

import (
	"slices"
	"testing"

	"github.com/nsgo-dev/nsgo/internal/driver"
)

func TestPreeditCaret(t *testing.T) {
	const text = "日😀本" // 1, 2 and 1 UTF-16 units
	for cursor, want := range map[int]int{-1: 0, 0: 0, 1: 1, 2: 3, 3: 4, 9: 4} {
		if got := preeditCaret(text, cursor); got != (driver.TextRange{Start: want, End: want}) {
			t.Errorf("preeditCaret(%q, %d) = %v, want %d", text, cursor, got, want)
		}
	}
}

func TestPreeditClauses(t *testing.T) {
	const text = "日😀本" // 3, 4 and 3 bytes
	at := func(start, end int, c driver.CompositionClause) driver.CompositionClause {
		c.Range = driver.TextRange{Start: start, End: end}
		return c
	}
	thick := driver.CompositionClause{Thick: true}
	end := 1<<31 - 1 // Pango's run past the last attribute
	for name, c := range map[string]struct {
		runs []preeditRun
		want []driver.CompositionClause
	}{
		"no attributes":       {nil, nil},
		"none about the look": {[]preeditRun{{start: 0, end: 10}, {start: 10, end: end}}, nil},
		"one line": {
			[]preeditRun{{start: 0, end: 10, underline: 1, hasUnderline: true}, {start: 10, end: end}},
			[]driver.CompositionClause{at(0, 4, driver.CompositionClause{})},
		},
		"the converted clause's fill": {
			[]preeditRun{
				{start: 0, end: 3, underline: 1, hasUnderline: true},
				{start: 3, end: 7, underline: 1, hasUnderline: true, color: 0x112233ff, background: 0xc8c8f0ff},
				{start: 7, end: end, underline: 1, hasUnderline: true},
			},
			[]driver.CompositionClause{
				at(0, 1, driver.CompositionClause{}),
				at(1, 3, driver.CompositionClause{Color: 0x112233ff, Background: 0xc8c8f0ff}),
				at(3, 4, driver.CompositionClause{}),
			},
		},
		"the bold part of Wayland's": {
			[]preeditRun{{start: 0, end: 3, underline: 1, hasUnderline: true, bold: true}, {start: 3, end: 10, underline: 1, hasUnderline: true}},
			[]driver.CompositionClause{at(0, 1, thick), at(1, 4, driver.CompositionClause{})},
		},
		"double, wavy and no line": {
			[]preeditRun{{start: 0, end: 3, underline: 2, hasUnderline: true}, {start: 3, end: 7, underline: 4, hasUnderline: true, lineColor: 0xff0000ff}, {start: 7, end: 10, hasUnderline: true}},
			[]driver.CompositionClause{
				at(0, 1, thick),
				at(1, 3, driver.CompositionClause{Underline: driver.CompositionUnderlineWavy, LineColor: 0xff0000ff}),
				at(3, 4, driver.CompositionClause{Underline: driver.CompositionUnderlineNone}),
			},
		},
		"the same look joined": {
			[]preeditRun{{start: 0, end: 3, underline: 1, hasUnderline: true}, {start: 3, end: 10, underline: 1, hasUnderline: true}},
			[]driver.CompositionClause{at(0, 4, driver.CompositionClause{})},
		},
	} {
		if got := preeditClauses(text, c.runs); !slices.Equal(got, c.want) || (got == nil) != (c.want == nil) {
			t.Errorf("%s: %+v, want %+v", name, got, c.want)
		}
	}
}
