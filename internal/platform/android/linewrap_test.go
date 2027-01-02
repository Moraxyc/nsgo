package android

import (
	"math/rand/v2"
	"slices"
	"strings"
	"testing"

	"github.com/nsgo-dev/nsgo/internal/driver"
	"github.com/nsgo-dev/nsgo/internal/testhost"
)

// TestLineWrapMatchesGo holds LineWrap.java, which breaks lines beside StaticLayout, to driver.WrapText on random texts of words, white space, accents, emoji and glue.
func TestLineWrapMatchesGo(t *testing.T) {
	testhost.RequireSource(t)
	pieces := []string{"a", "b-", "/", "(", ")", " ", "  ", "\t", "\n", "\u00a0", "\u200b", "\u3000", "\u2060", "e\u0301", "中", "。", "א", "👨\u200d👩\u200d👧", "\uFFFC", "fi"}
	type line struct {
		start, content, end int
		soft                bool
	}
	type wrapped struct {
		text       string
		b          driver.LineBreak
		limit, ind driver.Points
		want       []line
	}
	r := rand.New(rand.NewPCG(1, 2))
	var cases []wrapped
	var input writer
	const n = 3000
	input.u32(n)
	for range n {
		var sb strings.Builder
		for range r.IntN(24) {
			sb.WriteString(pieces[r.IntN(len(pieces))])
		}
		text := sb.String()
		c := wrapped{text: text, b: driver.LineBreakSpaces + driver.LineBreak(r.IntN(2)), limit: driver.Points(r.IntN(60)), ind: driver.Points(r.IntN(2) * 7)}
		// StaticLayout's tab stops start after the indent, Wrap's before it.
		if strings.Contains(text, "\t") {
			c.ind = 0
		}
		// Every character is 8 wide but those that take no room of their own; fi is a ligature, whose width comes first.
		advances := make([]driver.Points, len(text))
		units := make([]int, len(text)+1) // the UTF-16 offset of each byte
		at := 0
		var wide []driver.Points // by UTF-16 unit
		for i, ch := range text {
			units[i] = at
			w := driver.Points(8)
			if ch == '\u0301' || ch == '\u200d' || ch == '\u200b' || ch == '\u2060' || ch == '\n' || i > 0 && strings.HasSuffix(text[:i], "\u200d") {
				w = 0
			}
			if ch == 'f' {
				w = 10
			}
			if ch == 'i' {
				w = 0
			}
			advances[i] = w
			wide = append(wide, w)
			at++
			if ch > 0xffff {
				wide = append(wide, 0)
				at++
			}
		}
		units[len(text)] = at
		input.str(text)
		input.flags(c.b == driver.LineBreakAnywhere)
		input.points(c.limit)
		input.points(c.ind)
		input.points(24)
		for _, w := range wide {
			input.points(w)
		}
		spread := slices.Clone(advances)
		for i := 0; i+1 < len(text); i++ {
			if text[i:i+2] == "fi" {
				spread[i], spread[i+1] = 5, 5
			}
		}
		cases = append(cases, c)
		for _, l := range driver.WrapText(c.b, text, spread, c.limit, c.ind, 24, 0) {
			cases[len(cases)-1].want = append(cases[len(cases)-1].want, line{units[l.Start], units[l.Content], units[l.End], !l.Hard && l.End < len(text)})
		}
	}
	reply := reader{runJavaAlgorithm(t, "linewrap", "LineWrapCheck", input.buf, "LineWrap", "Protocol")}
	// Android's BreakIterator is ICU's and keeps joined emoji whole. The JDK's does so since Java 20, so an older one leaves those texts out.
	joins := reply.byte() != 0
	failed := 0
	for _, c := range cases {
		var got []line
		for range reply.u32() {
			got = append(got, line{int(reply.u32()), int(reply.u32()), int(reply.u32()), reply.byte() != 0})
		}
		if !joins && strings.Contains(c.text, "\u200d") {
			continue
		}
		if !slices.Equal(got, c.want) {
			t.Errorf("%q, line break %d in %v less %v: lines %v, want %v", c.text, c.b, c.limit, c.ind, got, c.want)
			if failed++; failed > 10 {
				t.FailNow()
			}
		}
	}
}
