package terminal

import (
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/nsgotest"
)

// viewportScene is a terminal with a marker the app keeps on a row of it.
type viewportScene struct {
	*scrollScene
	heard []Viewport
	row   *core.Signal[int]
}

func newViewportScene(t *testing.T, output string) *viewportScene {
	t.Helper()
	s := &viewportScene{scrollScene: &scrollScene{t: t, term: newTerminal(t, Options{Conn: newRecordingConn()}), ref: &Ref{}}}
	s.app = nsgotest.Start(t, func(cx *core.Scope) core.Node {
		s.row = core.NewSignal(cx, 0)
		return core.View{Style: core.Style{Width: core.Pct(100), Height: core.Pct(100)}, Children: []core.Node{
			View{Terminal: s.term, Ref: s.ref, TestID: "term", NoKeyBar: true, Style: core.Style{Width: core.Pct(100), Height: core.Pct(100)},
				OnViewportChange: func(vp Viewport) {
					// Takes the terminal's lock, which must be free.
					s.term.Text()
					if now := s.ref.Viewport(); now != vp {
						t.Errorf("heard %+v while the view shows %+v", vp, now)
					}
					s.heard = append(s.heard, vp)
				}},
			core.View{TestID: "marker", StyleFunc: func() core.Style {
				vp := s.ref.Viewport()
				return core.Style{Position: core.Absolute, Left: core.Pt(0), Width: core.Pt(4), Height: core.Pt(vp.Cell.Height),
					Top: core.Pt(vp.Padding.Y + core.Points(s.row.Get()-vp.Row)*vp.Cell.Height - vp.Offset)}
			}},
		}}
	}, nsgotest.Size(320, 246))
	s.app.WaitUntil(5*time.Second, func() bool { return s.ref.v != nil && s.ref.v.rows > 0 })
	s.feed(output)
	return s
}

// changed runs do and returns what the view shows then, which the callback
// must have heard exactly when it differs from before.
func (s *viewportScene) changed(name string, want bool, do func()) Viewport {
	s.t.Helper()
	before := s.ref.Viewport()
	s.heard = nil
	do()
	s.app.Settle()
	now := s.ref.Viewport()
	if (now != before) != want {
		s.t.Fatalf("%s: the viewport went from %+v to %+v", name, before, now)
	}
	if want != (len(s.heard) > 0) || want && s.heard[len(s.heard)-1] != now {
		s.t.Fatalf("%s: from %+v to %+v the callback heard %+v", name, before, now, s.heard)
	}
	if len(slices.Compact(slices.Clone(s.heard))) != len(s.heard) {
		s.t.Fatalf("%s: the callback heard a viewport twice: %+v", name, s.heard)
	}
	return now
}

func TestViewportChanges(t *testing.T) {
	s := newViewportScene(t, scrollLines(60))
	v := s.ref.v
	cell := core.Size{Width: core.Points(v.cellW), Height: core.Points(v.cellH)}
	end := s.end()
	at := Viewport{Row: end, Cols: v.cols, Rows: v.rows, ContentRows: end + v.rows, EndRow: end + v.rows - 1, Cell: cell, Padding: Padding{X: 6, Y: 4}, Size: core.Size{Width: 320, Height: 246}}
	check := func(name string, got, want Viewport) {
		t.Helper()
		if got != want {
			t.Fatalf("%s: the viewport is %+v, want %+v", name, got, want)
		}
	}
	check("at the end", s.ref.Viewport(), at)
	if len(s.heard) == 0 || s.heard[len(s.heard)-1] != at {
		t.Fatalf("the callback heard %+v, want %+v last", s.heard, at)
	}
	s.changed("drawn again", false, func() { s.app.Post(func() { v.rev.Update(func(n int) int { return n + 1 }) }) })
	at.EndRow++
	check("on the last row", s.changed("on the last row", true, func() { s.feed("last") }), at)
	s.changed("output in place", false, func() { s.feed("\rsame rows") })

	at.Row = 10
	check("scrolled", s.changed("scrolled", true, func() { s.to(10) }), at)
	at.Offset = 5
	between := func() { s.to(10 + 5/float64(cell.Height)) }
	check("between rows", s.changed("between rows", true, between), at)
	if len(s.heard) != 1 {
		t.Fatalf("one scroll within a row was heard %d times", len(s.heard))
	}
	s.changed("scrolled to the same place", false, between)

	at.ContentRows += 2
	at.EndRow++
	check("output below", s.changed("output below", true, func() { s.feed("\r\n\r\n") }), at)

	at.Row, at.Offset = at.ContentRows-at.Rows, 0
	check("back at the end", s.changed("back at the end", true, func() { s.ref.ScrollToBottom() }), at)

	main := at
	at.Row, at.ContentRows, at.EndRow, at.AltScreen = 0, at.Rows, at.Rows, true
	check("alternate screen", s.changed("alternate screen", true, func() { s.feed("\x1b[?1049h") }), at)
	check("main screen", s.changed("main screen", true, func() { s.feed("\x1b[?1049l") }), main)

	bigger := s.changed("font", true, func() { s.ref.Perform(IncreaseFontSize, 4) })
	if bigger.Cell.Height <= cell.Height || bigger.Rows >= main.Rows || bigger.Row+bigger.Rows != bigger.ContentRows {
		t.Fatalf("with a larger font the viewport is %+v", bigger)
	}
	if small := s.changed("resize", true, func() { s.app.Resize(200, 150) }); small.Size != (core.Size{Width: 200, Height: 150}) || small.Cols >= bigger.Cols {
		t.Fatalf("in a smaller window the viewport is %+v", small)
	}
	if got := (&Ref{}).Viewport(); got != (Viewport{}) {
		t.Fatalf("a view not mounted has the viewport %+v", got)
	}
}

// TestViewportAlignsMarks keeps a marker on a command mark's row as the
// scrollback scrolls, rests between rows and stretches.
func TestViewportAlignsMarks(t *testing.T) {
	s := newViewportScene(t, strings.Repeat("line\r\n", 40)+"\x1b]133;A\x07$ \x1b]133;B\x07"+strings.Repeat("\r\nmore", 40))
	marks := s.term.CommandMarks()
	if len(marks) == 0 {
		t.Fatal("no command mark")
	}
	ch := core.Points(s.ref.v.cellH)
	for _, at := range []struct {
		row  int
		rows float64
	}{{marks[0].Row, 30}, {marks[0].Row, 30.5}, {marks[0].Row, 38.25}, {marks[0].Row, 40}, {2, 0}, {2, -0.5}, {2, 0.5}} {
		s.app.Post(func() { s.row.Set(at.row) })
		s.to(at.rows)
		got := s.app.Find("id:marker").Bounds().Origin.Y
		if want := 4 + core.Points(at.row)*ch - core.Points(at.rows)*ch; got != want {
			t.Errorf("scrolled %v rows, the marker of row %d is at %v, want %v", at.rows, at.row, got, want)
		}
	}
}

// TestViewportEndRow checks where the output is said to end.
func TestViewportEndRow(t *testing.T) {
	s := newViewportScene(t, "")
	end := func(name string, want int) {
		t.Helper()
		s.app.Settle()
		if got := s.ref.Viewport(); got.EndRow != want {
			t.Fatalf("%s: the output ends at row %d, want %d, in %+v", name, got.EndRow, want, got)
		}
	}
	end("empty", 0)
	for _, step := range []struct {
		name, output string
		want         int
	}{
		{"text", "one", 1},
		{"line feed", "\r\n", 1},
		{"blank lines", "\n\n", 3},
		{"progress", "a\r\nb\r\nc", 6},
		{"cursor moved up", "\x1b[2A\r", 6},
		{"redrawn", "A\r\nB\r\nC\r\n", 6},
		{"cursor above blank rows", "\x1b[2H", 6},
		{"cursor past a gap", "\x1b[9;1H  ", 9},
		{"erased below", "\x1b[4;1H\x1b[J", 3},
		{"erased", "\x1b[H\x1b[2J", 0},
		{"a background", "\x1b[5;1H\x1b[41m\x1b[K\x1b[m\x1b[H", 0},
		{"reset", "x\x1bc", 0},
	} {
		s.feed(step.output)
		end(step.name, step.want)
	}
	s.changed("output in a screen that is not full", true, func() { s.feed("line\r\n") })
	s.changed("output on the same row", true, func() { s.feed("l") })
	s.changed("more of it", false, func() { s.feed("ine") })

	s.feed("\x1b[?2026h\r\n\n\nheld")
	end("held by a synchronized update", 2)
	s.feed("\x1b[?2026l")
	end("the update ended", 5)

	s.feed("\x1bc" + scrollLines(60))
	last := s.ref.Viewport().ContentRows - 1
	end("with a scrollback", last)
	s.to(10)
	s.feed("below\r\nmore")
	end("output below the viewport", last+2)

	s.feed("\x1b[?1049h")
	end("alternate screen", s.ref.v.rows)
	s.feed("\x1b[?1049l")
	end("main screen", last+2)
	s.feed("\x1b[H\x1b[J")
	end("an empty screen below a scrollback", s.ref.Viewport().ContentRows-s.ref.v.rows)
	s.feed("\x1b[3J")
	end("the scrollback erased", 0)

	s.feed(scrollLines(30) + "$ ")
	if !s.term.ClearScreen() {
		t.Fatal("the screen was not cleared")
	}
	end("ClearScreen", 1)
	s.term.Reset()
	end("Reset", 0)

	s.feed(strings.Repeat("x", s.ref.v.cols+1) + "\r\n")
	end("a wrapped line", 2)
	s.app.Resize(640, 246)
	end("a wider view", 1)
	s.feed("\x1b[?1049h")
	s.app.Resize(160, 246)
	s.app.Settle()
	s.feed("\x1b[?1049l")
	end("a narrower one while the alternate screen showed", 3)
}

// TestViewportRemount keeps following as another theme builds the view again.
func TestViewportRemount(t *testing.T) {
	term := newTerminal(t, Options{Conn: newRecordingConn()})
	ref := &Ref{}
	var theme *core.Signal[*Theme]
	var read Viewport
	app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
		theme = core.NewSignal(cx, LightTheme())
		fill := core.Style{Width: core.Pct(100), Height: core.Pct(100)}
		return core.View{Style: fill, Children: []core.Node{
			core.Dynamic(func(cx *core.Scope) core.Node {
				return View{Terminal: term, Ref: ref, Theme: theme.Get(), NoKeyBar: true, Style: fill}
			}),
			core.View{StyleFunc: func() core.Style {
				read = ref.Viewport()
				return core.Style{Position: core.Absolute}
			}},
		}}
	}, nsgotest.Size(320, 246))
	app.Settle()
	app.Post(func() { theme.Set(DarkTheme()) })
	app.Settle()
	term.Feed([]byte("one\r\ntwo\r\n"))
	app.Settle()
	if read.EndRow != 2 || read != ref.Viewport() {
		t.Errorf("after another theme %+v was read, not %+v", read, ref.Viewport())
	}
}
