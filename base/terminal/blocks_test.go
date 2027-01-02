package terminal

import (
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"
)

// feedCommand feeds a shell's prompt number n, its command, which prints lines
// lines, and its exit code, n modulo 256.
func feedCommand(term *Terminal, n, lines int) {
	term.Feed(fmt.Appendf(nil, "%scmd%d\r\n\x1b]133;C\a%s\x1b]133;D;%d\a", promptText(n), n, strings.Repeat("out\r\n", lines), n%256))
}

func promptText(n int) string { return fmt.Sprintf("\x1b]133;A\ap%d$ \x1b]133;B\a", n) }

// checkMarks reports the marks that are not on the row of their own command,
// and returns the commands, "" for one still at its prompt.
func checkMarks(t *testing.T, term *Terminal) []string {
	t.Helper()
	var commands []string
	for _, m := range term.CommandMarks() {
		commands = append(commands, m.Command)
		term.mu.Lock()
		text, _ := term.term.ScreenRowText(m.Row)
		term.mu.Unlock()
		if row := string(text); m.Command != "" && !strings.HasSuffix(strings.TrimSpace(row), " "+m.Command) || !strings.HasPrefix(row, "p") {
			t.Errorf("mark %+v is on row %q", m, row)
		}
		if m.Command != "" && m.Command != fmt.Sprintf("cmd%d", m.ExitCode) {
			t.Errorf("mark %+v has another command's exit code", m)
		}
	}
	return commands
}

func TestCommandMarksAfterErasedPrompts(t *testing.T) {
	term := protocolTerminal(t, Options{})
	term.Resize(40, 8)
	for n := range 3 {
		feedCommand(term, n+1, 4)
	}
	term.Feed([]byte(promptText(4)))
	term.Feed([]byte("\x1b[H\x1b[J" + promptText(4)))
	if got := checkMarks(t, term); !slices.Equal(got, []string{"cmd1", "cmd2", ""}) {
		t.Errorf("after a clear: %q", got)
	}
	// A new prompt on an erased one's row does not bring that back.
	feedCommand(term, 5, 0)
	term.Feed([]byte("\x1b[H\x1b[J"))
	feedCommand(term, 6, 0)
	feedCommand(term, 7, 0)
	if got := checkMarks(t, term); !slices.Equal(got, []string{"cmd1", "cmd2", "cmd6", "cmd7"}) {
		t.Errorf("after prompts on the cleared rows: %q", got)
	}
}

func TestCommandMarksAfterRedrawnPrompt(t *testing.T) {
	term := protocolTerminal(t, Options{})
	term.Resize(40, 8)
	for n := range 3 {
		feedCommand(term, n+1, 2)
	}
	term.Feed([]byte(promptText(4)))
	for range 3 {
		term.Feed([]byte("\r\x1b[J" + promptText(4)))
	}
	if got := checkMarks(t, term); !slices.Equal(got, []string{"cmd1", "cmd2", "cmd3", ""}) {
		t.Errorf("after redraws: %q", got)
	}
}

// TestCommandMarksCostPerPrompt checks that a prompt takes no longer after
// thousands of them, as it did when each looked at every row.
func TestCommandMarksCostPerPrompt(t *testing.T) {
	term := protocolTerminal(t, Options{Scrollback: 100 << 20})
	term.Resize(80, 24)
	n := 0
	batch := func() time.Duration {
		best := time.Hour
		for range 5 {
			start := time.Now()
			for range 40 {
				feedCommand(term, n, 9)
				n++
			}
			best = min(best, time.Since(start))
		}
		return best
	}
	first := batch()
	for n < 2*refBlocks {
		feedCommand(term, n, 9)
		n++
	}
	if last := batch(); last > 10*first {
		t.Errorf("40 commands take %v after %d, %v at first", last, n, first)
	}
	if marks := term.CommandMarks(); len(marks) != n || marks[0].Command != "cmd0" {
		t.Errorf("%d marks after %d commands", len(marks), n)
	}
}

func TestCommandMarksBelowNewPrompt(t *testing.T) {
	term := protocolTerminal(t, Options{})
	term.Resize(40, 12)
	for n := range 4 {
		feedCommand(term, n+1, 1)
	}
	term.Feed([]byte("\x1b[2;1H"))
	feedCommand(term, 5, 0)
	// The line fed after cmd5 made the second prompt's row a part of its own.
	if got := checkMarks(t, term); !slices.Equal(got, []string{"cmd1", "cmd5", "cmd3", "cmd4"}) {
		t.Errorf("after a prompt above others: %q", got)
	}
}

// TestCommandMarksOnMovedRows moves rows of a screen of 12 with six prompts, on
// every other row from the top, below one in the scrollback when there is any.
func TestCommandMarksOnMovedRows(t *testing.T) {
	const bottom, up = "\x1b[12;1H", "\x1b[S"
	// A command drawn where the third prompt was.
	again := "\x1b[5;1H" + promptText(7) + "cmd7\r\n\x1b]133;C\a\x1b]133;D;7\a"
	for _, tc := range []struct {
		name, in string
		// kept are the commands left with a scrollback, and without one.
		kept, without string
	}{
		{"line feeds", bottom + "\n\n\n", "0123456", "3456"},
		{"scroll up", "\x1b[3S", "0123456", "3456"},
		{"scroll up by more than the screen", "\x1b[99S", "0123456", ""},
		{"scroll up by none", "\x1b[0S\x1b[2;3S\x1b[2 S", "0123456", "123456"},
		{"scroll down", "\x1b[3T", "012345", "12345"},
		{"line feeds in the top", "\x1b[1;5r\x1b[5;1H\n\n\n", "0123456", "3456"},
		{"scroll up the top", "\x1b[1;5r\x1b[3S", "0123456", "3456"},
		{"line feeds in the middle", "\x1b[4;8r\x1b[8;1H\n\n", "012456", "12456"},
		{"more line feeds in the middle", "\x1b[4;8r\x1b[8;1H\n\n\n\n\n", "01256", "1256"},
		{"line feeds from a prompt at the top", "\x1b[3;8r\x1b[8;1H\n", "013456", "13456"},
		{"scroll up the middle", "\x1b[4;8r\x1b[2S", "012456", "12456"},
		{"scroll up the bottom", "\x1b[7;12r\x1b[2S", "012356", "12356"},
		{"index", "\x1b[4;8r\x1b[8;1H\x1bD\x1bE", "012456", "12456"},
		{"wrapped lines", "\x1b[4;8r\x1b[8;1H" + strings.Repeat("w", 41), "012456", "12456"},
		{"a repeated character", "\x1b[4;8r\x1b[8;1Hw\x1b[40b", "012456", "12456"},
		{"line feeds outside", "\x1b[4;8r\x1b[12;1H\n\n\x1b[2;1H\n", "0123456", "123456"},
		{"a line feed within a sequence", "\x1b[4;8r\x1b[8;1H\x1b[\n\n1m", "012456", "12456"},
		{"margins that were reset", "\x1b[4;8r\x1b[!p" + bottom + "\n\n", "0123456", "23456"},
		{"margins set on the other screen", "\x1b[?1049h\x1b[4;8r\x1b[?1049l\x1b[8;1H\n\n", "012456", "12456"},
		{"left and right margins", "\x1b[?69h\x1b[1;19s\x1b[4;8r" + up, "01256", "1256"},
		{"margins off", "\x1b[?69h\x1b[1;19s\x1b[?69l" + up, "0123456", "23456"},
		{"reverse index", "\x1b[4;8r\x1b[4;1H\x1bM", "0123456", "123456"},
		{"insert and delete lines", "\x1b[4;1H\x1b[2L\x1b[3M", "012345", "12345"},
		// These scroll the screen away, the second as it ends in a prompt, to
		// rows the library keeps even without a scrollback.
		{"erased and scrolled", "\x1b[22J" + again, "01234567", "1234567"},
		{"erased at a prompt", "\x1b[12;1H" + promptText(8) + "\x1b[2J" + again, "01234567", "1234567"},
		{"erased and scrolled with margins", "\x1b[4;8r\x1b[22J" + again, "01234567", "1234567"},
		{"erased at a prompt with margins", "\x1b[4;8r\x1b[12;1H" + promptText(8) + "\x1b[2J" + again, "01234567", "1234567"},
	} {
		for scrollback, want := range map[int]string{0: tc.kept, -1: tc.without} {
			t.Run(fmt.Sprintf("%s/%d", tc.name, scrollback), func(t *testing.T) {
				term := protocolTerminal(t, Options{Scrollback: scrollback})
				term.Resize(20, 12)
				feedCommand(term, 0, 0)
				if scrollback == 0 {
					term.Feed([]byte(strings.Repeat("\n", 12) + "\x1b[H"))
				} else {
					term.Feed([]byte("\x1b[H\x1b[J"))
				}
				for n := range 6 {
					term.Feed([]byte(promptText(n+1) + fmt.Sprintf("cmd%d\r\n\x1b]133;C\a\x1b]133;D;%d\a", n+1, n+1)))
					if n < 5 {
						term.Feed([]byte("\r\n"))
					}
				}
				term.Feed([]byte(tc.in))
				var got string
				for _, command := range checkMarks(t, term) {
					got += strings.TrimPrefix(command, "cmd")
				}
				if got != want {
					t.Errorf("commands %q are left, want %q", got, want)
				}
			})
		}
	}
}

func TestCommandMarksAfterReset(t *testing.T) {
	for name, reset := range map[string]func(*Terminal){
		"Reset": (*Terminal).Reset,
		"RIS":   func(term *Terminal) { term.Feed([]byte("\x1bc")) },
	} {
		for _, at := range []string{"at the prompt", "running"} {
			t.Run(name+" "+at, func(t *testing.T) {
				var got []CommandMark
				term := protocolTerminal(t, Options{OnCommandMark: func(m CommandMark) { got = append(got, m) }})
				term.Resize(40, 8)
				term.Feed([]byte(promptText(1) + "old"))
				if at == "running" {
					term.Feed([]byte("\r\n\x1b]133;C\a"))
				}
				reset(term)
				got = nil
				term.Feed([]byte("new\r\n\x1b]133;C\aout\r\n\x1b]133;D;3\a"))
				want := []CommandMark{{Kind: CommandOutputStart, Row: 1}, {Kind: CommandEnd, ExitCode: 3, HasExitCode: true, Row: 2}}
				if !slices.Equal(got, want) {
					t.Errorf("marks %+v, want %+v", got, want)
				}
				if marks := term.CommandMarks(); len(marks) != 0 {
					t.Errorf("marks %+v are left", marks)
				}
			})
		}
	}
	// ClearScreen keeps what runs.
	var got []CommandMark
	term := protocolTerminal(t, Options{OnCommandMark: func(m CommandMark) { got = append(got, m) }})
	term.Resize(40, 8)
	term.Feed([]byte(promptText(1) + "run\r\n\x1b]133;C\aout\r\n"))
	term.ClearScreen()
	term.Feed([]byte("\x1b]133;D;0\a"))
	if last := got[len(got)-1]; last.Kind != CommandEnd || last.Command != "run" {
		t.Errorf("the end of a command that ran on after ClearScreen: %+v", last)
	}
}

// TestCommandMarksCostPerMove checks that sequences moving rows take no longer
// on a tall screen, as when each had every row read.
func TestCommandMarksCostPerMove(t *testing.T) {
	flood := []byte("\x1b[1;8r" + strings.Repeat("\x1b[H\x1bM\x1b[H\x1b[M", 100))
	cost := func(rows int) time.Duration {
		term := protocolTerminal(t, Options{})
		term.Resize(20, rows)
		for n := range 3 {
			feedCommand(term, n, 1)
		}
		best := time.Hour
		for range 10 {
			start := time.Now()
			for range 5 {
				term.Feed(flood)
			}
			best = min(best, time.Since(start))
		}
		if got := checkMarks(t, term); len(got) != 3 {
			t.Errorf("commands %q are left", got)
		}
		return best
	}
	if short, tall := cost(10), cost(1000); tall > 10*short {
		t.Errorf("moving rows takes %v on a tall screen, %v on a short one", tall, short)
	} else {
		t.Logf("%v on a tall screen, %v on a short one", tall, short)
	}
}
