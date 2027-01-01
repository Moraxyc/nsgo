package terminal

import (
	"fmt"
	"math/rand/v2"
	"reflect"
	"runtime"
	"slices"
	"strings"
	"testing"

	"github.com/nsgo-dev/nsgo/base/terminal/internal/vt"
	"github.com/nsgo-dev/nsgo/core"
)

func palette(i uint8) CellColor { return CellColor{Source: PaletteColor, Index: i} }

func TestCommandRows(t *testing.T) {
	span := func(col int, text string, style CellStyle) CommandSpan {
		return CommandSpan{Text: text, Col: col, Cols: len(text), Style: style}
	}
	row := func(spans ...CommandSpan) CommandRow { return CommandRow{Spans: spans} }
	wrapped := func(spans ...CommandSpan) CommandRow { return CommandRow{Spans: spans, Wrapped: true} }
	plain := CellStyle{}
	const a, b, c = "\x1b]133;A\a", "\x1b]133;B\a", "\r\n\x1b]133;C\aout\r\n\x1b]133;D;0\a"
	for _, tc := range []struct {
		name, in string
		want     []CommandRow
	}{
		{"plain", a + "$ " + b + "ls  -l" + c, []CommandRow{row(span(0, "$ ls  -l", plain))}},
		{"colors by source", a + "\x1b[1;32mhi\x1b[0;38;2;1;2;3;48;5;200mrgb\x1b[0m$ " + b + "\x1b[4:3;58;5;9mls\x1b[0m" + c, []CommandRow{row(
			span(0, "hi", CellStyle{Bold: true, Foreground: palette(2)}),
			span(2, "rgb", CellStyle{Foreground: CellColor{Source: RGBColor, RGB: core.RGB(0x010203)}, Background: palette(200)}),
			span(5, "$ ", plain),
			span(7, "ls", CellStyle{Underline: UnderlineCurly, UnderlineColor: palette(9)}),
		)}},
		{"attributes", a + "\x1b[2;3;5;7;8;9;53mx\x1b[0m" + b + c, []CommandRow{row(
			span(0, "x", CellStyle{Faint: true, Italic: true, Blink: true, Inverse: true, Invisible: true, Strikethrough: true, Overline: true}),
		)}},
		{"filled background", a + "\x1b[44mp\x1b[K\x1b[0m\r\n> " + b + "ls" + c, []CommandRow{
			row(span(0, "p"+strings.Repeat(" ", 19), CellStyle{Background: palette(4)})), row(span(0, "> ls", plain)),
		}},
		{"soft wrap", a + "$ " + b + strings.Repeat("a", 20) + c, []CommandRow{
			wrapped(span(0, "$ "+strings.Repeat("a", 18), plain)), row(span(0, "aa", plain)),
		}},
		{"new lines", a + "$ " + b + "a\r\n  b\r\n\r\nc" + c, []CommandRow{
			row(span(0, "$ a", plain)), row(span(0, "  b", plain)), row(), row(span(0, "c", plain)),
		}},
		{"blank first line", a + "\r\n> " + b + "ls" + c, []CommandRow{row(), row(span(0, "> ls", plain))}},
		{"right prompt", a + "$ \x1b7\x1b[16G\x1b]133;P;k=r\aR\x1b8" + b + "ls" + c, []CommandRow{row(span(0, "$ ls", plain), span(15, "R", plain))}},
		{"output on the row", a + "$ " + b + "ls\x1b]133;C\aout\r\n\x1b]133;D;0\a", []CommandRow{row(span(0, "$ ls", plain))}},
		{"wide", a + "漢$" + b + "e\u0301" + c, []CommandRow{row(CommandSpan{Text: "漢$e\u0301", Cols: 4})}},
		{"overwritten", a + "$ " + b + "\x1b]133;C\a\rout\r\n", nil},
	} {
		t.Run(tc.name, func(t *testing.T) {
			term := protocolTerminal(t, Options{})
			term.Resize(20, 8)
			term.Feed([]byte(tc.in))
			marks := term.CommandMarks()
			if len(marks) != 1 {
				t.Fatalf("marks %+v", marks)
			}
			check := func(where string) {
				t.Helper()
				got, ok := term.CommandRows(marks[0].ID)
				if !ok || !reflect.DeepEqual(got, tc.want) {
					t.Errorf("%s: rows %+v, %v, want %+v", where, got, ok, tc.want)
				}
			}
			check("on the screen")
			term.Feed([]byte(strings.Repeat("more\r\n", 50)))
			term.mu.Lock()
			term.term.ScrollToRow(20)
			before := term.term.Scrollbar()
			term.mu.Unlock()
			check("in the scrollback")
			term.mu.Lock()
			defer term.mu.Unlock()
			if after := term.term.Scrollbar(); after != before {
				t.Errorf("the viewport moved from %+v to %+v", before, after)
			}
		})
	}
}

func TestCommandIDLifetime(t *testing.T) {
	for _, tc := range []struct {
		name string
		do   func(term *Terminal)
		// left are the prompts left, of four, two in the scrollback.
		left string
	}{
		{"scroll", func(x *Terminal) { x.Feed([]byte(strings.Repeat("more\r\n", 100))) }, "1234"},
		{"narrower", func(x *Terminal) { x.Resize(9, 8) }, "1234"},
		{"wider and back", func(x *Terminal) { x.Resize(80, 8); x.Resize(40, 8) }, "1234"},
		{"fewer rows", func(x *Terminal) { x.Resize(40, 3) }, "1234"},
		{"alternate screen", func(x *Terminal) { x.Feed([]byte("\x1b[?1049h")); x.Resize(20, 8); x.Feed([]byte("\x1b[?1049l")) }, "1234"},
		{"redrawn prompt", func(x *Terminal) { x.Feed([]byte("\r\x1b[J" + promptText(4))) }, "1234"},
		{"screen moved to the scrollback", func(x *Terminal) { x.Feed([]byte("\x1b[H\x1b[2J")) }, "1234"},
		{"screen erased", func(x *Terminal) { x.Feed([]byte("\x1b[H\x1b[J")) }, "12"},
		{"scrollback erased", func(x *Terminal) { x.Feed([]byte("\x1b[3J")) }, "34"},
		{"both erased", func(x *Terminal) { x.Feed([]byte("\x1b[H\x1b[2J\x1b[3J")) }, ""},
		{"ClearScreen", func(x *Terminal) { x.ClearScreen() }, "4"},
		{"reset sequence", func(x *Terminal) { x.Feed([]byte("\x1bc")) }, ""},
		{"Reset", (*Terminal).Reset, ""},
		// The third prompt is on row 4 and the fourth on row 7, the last.
		{"a line deleted above", func(x *Terminal) { x.Feed([]byte("\x1b[H\x1b[M")) }, "1234"},
		{"a line inserted and deleted above", func(x *Terminal) { x.Feed([]byte("\x1b[H\x1b[M\x1bM\x1b[2M\x1b[T")) }, "1234"},
		{"a prompt deleted", func(x *Terminal) { x.Feed([]byte("\x1b[5;1H\x1b[3M")) }, "124"},
		{"scrolled down by a prompt", func(x *Terminal) { x.Feed([]byte("\x1b[H\x1b[3L")) }, "123"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			term := protocolTerminal(t, Options{})
			term.Resize(40, 8)
			for n, lines := range []int{4, 4, 2} {
				feedCommand(term, n+1, lines)
			}
			term.Feed([]byte(promptText(4)))
			ids := map[CommandID]string{}
			for i, m := range term.CommandMarks() {
				ids[m.ID] = fmt.Sprint(i + 1)
			}
			tc.do(term)
			var left string
			for _, m := range term.CommandMarks() {
				left += ids[m.ID]
			}
			if left != tc.left {
				t.Errorf("prompts %q are left, want %q", left, tc.left)
			}
			for id, n := range ids {
				rows, ok := term.CommandRows(id)
				if ok != strings.Contains(tc.left, n) || ok && !strings.HasPrefix(rows[0].Spans[0].Text, "p"+n+"$") {
					t.Errorf("rows of prompt %s: %+v, %v", n, rows, ok)
				}
			}
			// A new prompt takes no ID there was.
			term.Feed([]byte("\r\n" + promptText(5)))
			_, y := term.term.Cursor()
			y += term.term.ScrollbackRows()
			for _, m := range term.CommandMarks() {
				if m.Row == y && ids[m.ID] != "" {
					t.Errorf("a new prompt has the ID of prompt %s", ids[m.ID])
				}
			}
		})
	}
}

// TestCommandRowsAfterJoin joins a prompt to a wrapped row that was moved right
// above it: a wider screen draws both prompts on one row.
func TestCommandRowsAfterJoin(t *testing.T) {
	term := protocolTerminal(t, Options{})
	term.Resize(20, 8)
	const b, c = "\x1b]133;B\a", "\r\n\x1b]133;C\a"
	term.Feed([]byte("\x1b]133;A;redraw=0\ap1$ " + b + strings.Repeat("a", 30) + c + "\x1b]133;D;0\a\x1b]133;A;redraw=0\ap2$ " + b + "bb"))
	term.Feed([]byte("\x1b[2;8r\x1b[8;1H\n")) // the end of the first command goes
	marks := term.CommandMarks()
	term.Resize(40, 8)
	if joined := term.CommandMarks(); len(marks) != 2 || !slices.Equal(joined, marks[:1]) {
		t.Fatalf("marks %+v, then %+v", marks, joined)
	}
	rows, ok := term.CommandRows(marks[0].ID)
	if want := "p1$ " + strings.Repeat("a", 16); !ok || len(rows) != 1 || rows[0].Wrapped || rows[0].Spans[0].Text != want {
		t.Errorf("rows %+v, %v, want %q", rows, ok, want)
	}
	if rows, ok := term.CommandRows(marks[1].ID); ok {
		t.Errorf("rows %+v of a prompt that starts no row", rows)
	}
	// Its right prompt is not a new one, and takes no mark.
	for _, right := range []string{"\x1b[1;30H\x1b]133;P;k=r\aR", "\x1b[1;1H\x1b]133;A;k=r\a"} {
		term.Feed([]byte(right))
		if got := term.CommandMarks(); !slices.Equal(got, marks[:1]) {
			t.Errorf("marks %+v after %q on the joined row, want %+v", got, right, marks[:1])
		}
	}
	// The second drawn again at the start of the row takes it over.
	term.Feed([]byte("\x1b[1;1H\x1b[J\x1b]133;A;redraw=0\ap2$ " + b))
	if drawn := term.CommandMarks(); len(drawn) != 1 || drawn[0].ID != marks[1].ID {
		t.Errorf("marks %+v after a prompt on the joined row", drawn)
	}
}

// TestCommandIDAfterResizeRedraw resizes as a shell sees it: the prompt is
// cleared for it to draw again.
func TestCommandIDAfterResizeRedraw(t *testing.T) {
	term := protocolTerminal(t, Options{})
	term.Resize(40, 8)
	term.Reset()
	feedCommand(term, 1, 2)
	term.Feed([]byte(promptText(2)))
	before := term.CommandMarks()
	term.Resize(20, 8)
	term.Feed([]byte("\r\x1b[J" + promptText(2)))
	if after := term.CommandMarks(); !slices.Equal(after, before) {
		t.Errorf("marks %+v, want %+v", after, before)
	}
}

func TestCommandIDInCallbacks(t *testing.T) {
	var got []CommandMark
	var term *Terminal
	var drawn []string // the prompt and command as output starts
	term = protocolTerminal(t, Options{OnCommandMark: func(m CommandMark) {
		got = append(got, m)
		if rows, ok := term.CommandRows(m.ID); ok && m.Kind == CommandOutputStart {
			drawn = append(drawn, rows[0].Spans[0].Text)
		}
	}})
	term.Feed([]byte("\x1b]133;C\aout\r\n\x1b]133;D;1\a"))
	feedCommand(term, 1, 1)
	feedCommand(term, 2, 1)
	var ids []CommandID
	for _, m := range got {
		ids = append(ids, m.ID)
	}
	if want := []CommandID{0, 0, 1, 1, 1, 1, 2, 2, 2, 2}; !slices.Equal(ids, want) {
		t.Errorf("IDs %v, want %v", ids, want)
	}
	if want := []string{"p1$ cmd1", "p2$ cmd2"}; !slices.Equal(drawn, want) {
		t.Errorf("rows as output starts: %q, want %q", drawn, want)
	}
	if rows, ok := term.CommandRows(0); ok {
		t.Errorf("rows of no block: %+v", rows)
	}
}

// TestCommandBlocksMatchTheirPrompts runs random sessions and compares every ID
// and row with a plain model: each prompt says its number, and the model reads
// every row of the terminal for them. Every prompt the terminal has must have
// the ID it was given, whatever moved its row, and no other row may have one.
func TestCommandBlocksMatchTheirPrompts(t *testing.T) {
	seeds := uint64(6)
	for seed := range seeds {
		t.Run(fmt.Sprint(seed), func(t *testing.T) {
			if runtime.GOOS == "js" && seed%6 >= 4 {
				t.Skip("takes minutes in a browser")
			}
			r := rand.New(rand.NewPCG(seed, 7))
			var ids []CommandID // of each prompt number
			long := seed%6 >= 4 // thousands of prompts at once, not cleared until late
			scrollback := []int{20_000, 400_000, -1, 20_000, 50 << 20, 50 << 20}[seed%6]
			moves := seed%6 != 0 && seed%6 != 4 // sequences move rows, and output may go over a prompt
			term := protocolTerminal(t, Options{Scrollback: scrollback, OnCommandMark: func(m CommandMark) {
				if m.Kind == CommandPromptStart {
					ids = append(ids, m.ID)
				}
			}})
			cols, rows := 40, 12
			term.Resize(cols, rows)
			var log []string
			note := func(format string, args ...any) { log = append(log, fmt.Sprintf(format, args...)) }
			waiting, longest := false, 0
			prompt := func(n int) {
				// A resize leaves the prompt as it is, for no shell draws it again.
				s := fmt.Sprintf("\x1b]133;A;redraw=0\ap%d$ ", n)
				if n%5 == 0 {
					s += "\r\n> "
				}
				term.Feed([]byte(s + "\x1b]133;B\a"))
				waiting = true
			}
			command := func() {
				if !waiting {
					prompt(len(ids))
				}
				term.Feed([]byte(strings.Repeat("c", r.IntN(60)+1) + "\r\n\x1b]133;C\a" + strings.Repeat(strings.Repeat("o", r.IntN(50))+"\r\n", r.IntN(4)) + "\x1b]133;D;0\a"))
				waiting = false
				prompt(len(ids))
			}
			check := func() {
				t.Helper()
				fail := func(format string, args ...any) {
					t.Helper()
					t.Fatalf("%s\n%s", fmt.Sprintf(format, args...), strings.Join(log[max(0, len(log)-12):], "\n"))
				}
				const overwritten = -1
				var want [][2]int // the row and the number of each prompt there is
				term.mu.Lock()
				_, h := term.term.Size()
				for y := range term.term.ScrollbackRows() + h {
					if p, _ := term.term.ScreenRowInfo(y); p == vt.PromptStart {
						text, _ := term.term.ScreenRowText(y)
						n := overwritten
						if _, err := fmt.Sscanf(string(text), "p%d$", &n); err != nil {
							n = overwritten
						}
						want = append(want, [2]int{y, n})
					}
				}
				term.mu.Unlock()
				marks := term.CommandMarks()
				number := map[CommandID]int{}
				for n, id := range ids {
					number[id] = n
				}
				longest = max(longest, len(marks))
				own := marks[:0:0] // the marks on a prompt that is still drawn
				for _, w := range want {
					i := slices.IndexFunc(marks, func(m CommandMark) bool { return m.Row == w[0] })
					switch {
					case i >= 0 && w[1] != overwritten:
						own = append(own, marks[i])
						if n, known := number[marks[i].ID]; !known || n != w[1] {
							fail("mark %+v is prompt %d's, on prompt %d's row", marks[i], n, w[1])
						}
					case w[1] != overwritten || !moves:
						// Those before the newest refBlocks may end when rows were moved.
						if i < 0 && (!moves || len(want) <= refBlocks) {
							fail("prompt %d on row %d has no mark", w[1], w[0])
						}
					}
					if i >= 0 {
						marks = slices.Delete(marks, i, i+1)
					}
				}
				if len(marks) > 0 {
					fail("marks on rows of no prompt: %+v", marks)
				}
				if marks = own; len(marks) == 0 {
					return
				}
				m := marks[r.IntN(len(marks))]
				rows, ok := term.CommandRows(m.ID)
				if prefix := fmt.Sprintf("p%d$", number[m.ID]); !ok || len(rows) == 0 || len(rows[0].Spans) == 0 || !strings.HasPrefix(rows[0].Spans[0].Text, prefix) {
					t.Fatalf("rows of prompt %s: %+v, %v", prefix, rows, ok)
				}
			}
			if long {
				for range refBlocks {
					command()
				}
			}
			const steps = 200
			for step := range steps {
				clears := !long || step > steps*3/4
				switch op := r.IntN(24); op {
				default:
					k := r.IntN(20) + 1
					note("%d commands", k)
					for range k {
						command()
					}
				case 0, 1:
					cols = r.IntN(70) + 10
					note("%d columns", cols)
					term.Resize(cols, rows)
				case 2:
					rows = r.IntN(30) + 2
					note("%d rows", rows)
					term.Resize(cols, rows)
				case 3:
					note("redraw")
					term.mu.Lock()
					_, y := term.term.Cursor()
					y += term.term.ScrollbackRows()
					term.mu.Unlock()
					marks := term.CommandMarks()
					// Fewer rows may leave the cursor below its prompt.
					if n := len(ids) - 1; waiting && n%5 != 0 && len(marks) > 0 && marks[len(marks)-1].Row == y {
						term.Feed([]byte("\r\x1b[J"))
						ids = ids[:n] // it must be given the same ID again
						last := term.marks.lastID
						prompt(n)
						if term.marks.lastID != last {
							t.Fatal("a redrawn prompt has a new ID")
						}
					}
				case 4:
					note("erase")
					term.Feed([]byte("\x1b[H\x1b[J"))
					prompt(len(ids))
				case 5:
					clear := []string{"\x1b[H\x1b[2J", "\x1b[2J", "\x1b[H\x1b[22J", "\x1b[22J"}[r.IntN(4)]
					note("clear %q", clear)
					term.Feed([]byte(clear))
					prompt(len(ids))
				case 6:
					if clears && r.IntN(4) == 0 {
						note("erase the scrollback")
						term.Feed([]byte("\x1b[3J"))
					}
				case 7:
					if clears && r.IntN(4) == 0 {
						note("ClearScreen")
						term.ClearScreen()
						waiting = false
						term.Feed([]byte("\r\n"))
					}
				case 8:
					note("alternate screen")
					term.Feed([]byte("\x1b[?1049h" + strings.Repeat("alt\r\n", 40)))
					if r.IntN(2) == 0 {
						cols = r.IntN(70) + 10
						term.Resize(cols, rows)
					}
					term.Feed([]byte("\x1b[?1049l"))
				case 9:
					if clears && r.IntN(4) == 0 {
						note("reset")
						term.Feed([]byte("\x1bc"))
						prompt(len(ids))
					}
				case 10, 11, 12, 13:
					if !moves {
						break
					}
					top, bottom := 1, rows
					if r.IntN(3) > 0 {
						top = r.IntN(rows-1) + 1
						bottom = top + 1 + r.IntN(rows-top)
					}
					row := r.IntN(rows) + 1
					if r.IntN(2) == 0 {
						row = bottom
					}
					seq := fmt.Sprintf("\x1b7\x1b[%d;%dr\x1b[%d;1H", top, bottom, row)
					for range r.IntN(4) + 1 {
						k := r.IntN(5) + 1
						seq += []string{
							fmt.Sprintf("\x1b[%dL", k), fmt.Sprintf("\x1b[%dM", k), fmt.Sprintf("\x1b[%dS", k), fmt.Sprintf("\x1b[%d;T", k),
							strings.Repeat("\n", k), strings.Repeat("\x1bM", k), strings.Repeat("\x1bD", k), "\x1b[\n1m",
							"\x1b[H", fmt.Sprintf("\x1b[%d;1H", bottom), strings.Repeat("w", r.IntN(3*cols)), fmt.Sprintf("w\x1b[%db", r.IntN(2*cols)),
							"\x1b[2J", "\x1b[22J",
						}[r.IntN(14)]
					}
					if r.IntN(4) > 0 {
						seq += "\x1b[r" // else what follows scrolls within the margins
					}
					note("%q", seq)
					// Split anywhere, as a program's output may come.
					cut := r.IntN(len(seq))
					term.Feed([]byte(seq[:cut]))
					term.Feed([]byte(seq[cut:] + "\x1b8\r\n"))
					waiting = false
				}
				if step%7 == 0 {
					check()
				}
			}
			check()
			t.Logf("%d prompts, up to %d at once", len(ids), longest)
		})
	}
}
