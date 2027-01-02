// Package terminaltest checks a desktop backend's pointer input against what a program in a terminal.View receives. The backend's native tests open the window and drive the system's pointer over it.
package terminaltest

import (
	"bytes"
	"fmt"
	"io"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/nsgo-dev/nsgo/base/terminal"
	"github.com/nsgo-dev/nsgo/core"
)

// Width and Height are the size the backend opens the window at.
const (
	Width  core.Points = 480
	Height core.Points = 320
)

// Pointer is the system's pointer over the window, and the keyboard's Shift.
type Pointer struct {
	// Move moves it to a point of the window's content.
	Move func(at core.Point)
	// Button presses or releases a button.
	Button func(button core.MouseButton, down bool)
	// Wheel turns a mouse wheel by one notch: down or right for 1, up or left for -1.
	Wheel func(x, y int)
	Shift func(down bool)
	// Scale is how many device pixels a point has.
	Scale float64
}

// conn is a remote session that keeps what the terminal sends the program.
type conn struct {
	*io.PipeReader
	mu   sync.Mutex
	sent bytes.Buffer
}

func (c *conn) Write(p []byte) (int, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.sent.Write(p)
}

func (c *conn) take() string {
	c.mu.Lock()
	defer c.mu.Unlock()
	s := c.sent.String()
	c.sent.Reset()
	return s
}

// Mouse is a terminal.View and the program it reports the mouse to.
type Mouse struct {
	t     *testing.T
	term  *terminal.Terminal
	conn  *conn
	ref   terminal.Ref
	scope chan *core.Scope
	cx    *core.Scope
	p     Pointer
	// view is the viewport as last read.
	view terminal.Viewport
}

// NewMouse makes the terminal. The test is skipped where the emulator has no build.
func NewMouse(t *testing.T) *Mouse {
	t.Helper()
	r, w := io.Pipe()
	c := &conn{PipeReader: r}
	term, err := terminal.New(terminal.Options{Conn: c})
	if err != nil {
		t.Skip(err)
	}
	t.Cleanup(func() { w.Close(); term.Close() })
	return &Mouse{t: t, term: term, conn: c, scope: make(chan *core.Scope, 1)}
}

// App is the window's content.
func (m *Mouse) App(cx *core.Scope) core.Node {
	select {
	case m.scope <- cx:
	default:
	}
	return terminal.View{Terminal: m.term, Ref: &m.ref, RightClickAction: terminal.RightClickIgnore,
		Style: core.Style{Width: core.Pct(100), Height: core.Pct(100)}}
}

// on runs fn on the engine's goroutine and waits for it.
func (m *Mouse) on(fn func()) {
	m.t.Helper()
	done := make(chan struct{})
	m.cx.Post(func() { defer close(done); fn() })
	select {
	case <-done:
	case <-time.After(10 * time.Second):
		m.t.Fatal("the engine does not answer")
	}
}

// feed shows a program's output and waits for the window to follow it: a mode changes which events the native view listens for.
func (m *Mouse) feed(output string) {
	m.t.Helper()
	m.term.Feed([]byte(output))
	time.Sleep(250 * time.Millisecond)
	m.on(func() { m.view = m.ref.Viewport() })
}

// cell is the middle of a cell of the grid, both counted from 1 as reports do.
func (m *Mouse) cell(col, row int) core.Point {
	return core.Point{
		X: m.view.Padding.X + m.view.Cell.Width*(core.Points(col)-.5),
		Y: m.view.Padding.Y + m.view.Cell.Height*(core.Points(row)-.5),
	}
}

func (m *Mouse) move(col, row int) { m.p.Move(m.cell(col, row)) }

// received waits for the program to have received n bytes at least and then for what should not come.
func (m *Mouse) received(n int) string {
	var got string
	for deadline := time.Now().Add(3 * time.Second); len(got) < n && time.Now().Before(deadline); time.Sleep(10 * time.Millisecond) {
		got += m.conn.take()
	}
	time.Sleep(100 * time.Millisecond)
	return got + m.conn.take()
}

// expect checks what the program received since the last check.
func (m *Mouse) expect(what, want string) {
	m.t.Helper()
	if got := m.received(len(want)); got != want {
		m.t.Errorf("%s: the program received %q, want %q", what, got, want)
	}
}

func (m *Mouse) click(button core.MouseButton) {
	m.p.Button(button, true)
	m.p.Button(button, false)
}

// Check drives p over the window and checks what the program receives: buttons, drags and hovers by each tracking mode, the formats, the wheel, the alternate screen's cursor keys and who takes Shift.
func (m *Mouse) Check(p Pointer) {
	m.t.Helper()
	m.p = p
	select {
	case m.cx = <-m.scope:
	case <-time.After(10 * time.Second):
		m.t.Fatal("the terminal did not render")
	}
	for deadline := time.Now().Add(10 * time.Second); m.view.Cols == 0; time.Sleep(20 * time.Millisecond) {
		m.on(func() { m.view = m.ref.Viewport() })
		if time.Now().After(deadline) {
			m.t.Fatal("the terminal has no size")
		}
	}
	for _, c := range []struct {
		name  string
		check func()
	}{
		{"buttons", m.buttons}, {"motion", m.motion}, {"formats", m.formats}, {"wheel", m.wheel},
		{"alternate screen", m.alternate}, {"scrollback", m.scrollback}, {"shift", m.shift},
	} {
		// The modes, the screen and what the program received start over.
		m.feed("\x1bchello world")
		m.move(20, 8)
		m.received(0)
		t := m.t
		t.Run(c.name, func(sub *testing.T) {
			m.t = sub
			defer func() { m.t = t }()
			c.check()
		})
	}
}

func (m *Mouse) buttons() {
	m.move(5, 3)
	m.click(core.MouseButtonLeft)
	m.expect("without a tracking mode", "")
	m.feed("\x1b[?1000h\x1b[?1006h")
	for _, b := range []struct {
		name   string
		button core.MouseButton
		code   int
	}{{"left", core.MouseButtonLeft, 0}, {"middle", core.MouseButtonMiddle, 1}, {"right", core.MouseButtonRight, 2}, {"back", core.MouseButtonBack, 128}, {"forward", core.MouseButtonForward, 129}} {
		m.p.Button(b.button, true)
		m.expect(b.name+" down", fmt.Sprintf("\x1b[<%d;5;3M", b.code))
		m.p.Button(b.button, false)
		m.expect(b.name+" up", fmt.Sprintf("\x1b[<%d;5;3m", b.code))
	}
}

func (m *Mouse) motion() {
	left := core.MouseButtonLeft
	m.feed("\x1b[?1000h\x1b[?1006h")
	m.move(3, 2)
	m.p.Button(left, true)
	m.move(6, 2)
	m.p.Button(left, false)
	m.expect("1000 leaves motion out", "\x1b[<0;3;2M\x1b[<0;6;2m")

	m.feed("\x1b[?1000l\x1b[?1002h")
	m.move(3, 2)
	m.expect("1002 leaves a hover out", "")
	m.p.Button(left, true)
	m.move(4, 2)
	m.move(4, 3)
	m.p.Button(left, false)
	m.expect("1002 reports a drag", "\x1b[<0;3;2M\x1b[<32;4;2M\x1b[<32;4;3M\x1b[<0;4;3m")

	m.feed("\x1b[?1002l\x1b[?1003h")
	m.move(7, 4)
	m.move(8, 4)
	m.expect("1003 reports a hover", "\x1b[<35;7;4M\x1b[<35;8;4M")
}

func (m *Mouse) formats() {
	left := core.MouseButtonLeft
	m.move(5, 3)
	m.feed("\x1b[?9h")
	m.click(left)
	m.expect("X10 reports the press alone", "\x1b[M %#")
	m.feed("\x1b[?9l\x1b[?1000h")
	m.click(left)
	m.expect("the normal format", "\x1b[M %#\x1b[M#%#")
	m.feed("\x1b[?1015h")
	m.click(left)
	m.expect("URxvt's format", "\x1b[32;5;3M\x1b[35;5;3M")
	m.feed("\x1b[?1015l\x1b[?1016h")
	m.click(left)
	got := m.received(1)
	var button, x, y int
	if _, err := fmt.Sscanf(got, "\x1b[<%d;%d;%dM", &button, &x, &y); err != nil {
		m.t.Errorf("SGR pixels: the program received %q: %v", got, err)
		return
	}
	at := m.cell(5, 3)
	wantX, wantY := float64(at.X-m.view.Padding.X)*m.p.Scale, float64(at.Y-m.view.Padding.Y)*m.p.Scale
	if button != 0 || abs(float64(x)-wantX) > 2 || abs(float64(y)-wantY) > 2 {
		m.t.Errorf("SGR pixels: the program received %q, want about %.0f;%.0f", got, wantX, wantY)
	}
}

func abs(v float64) float64 { return max(v, -v) }

func (m *Mouse) wheel() {
	m.feed("\x1b[?1000h\x1b[?1006h")
	m.move(5, 3)
	for _, w := range []struct {
		name string
		x, y int
		code int
	}{{"down", 0, 1, 65}, {"up", 0, -1, 64}, {"right", 1, 0, 67}, {"left", -1, 0, 66}} {
		m.p.Wheel(w.x, w.y)
		m.expect("a notch "+w.name, strings.Repeat(fmt.Sprintf("\x1b[<%d;5;3M", w.code), 3))
	}
	m.feed("\x1b[?1000l\x1b[?9h")
	m.p.Wheel(0, 1)
	m.expect("X10 leaves the wheel out", "")
}

func (m *Mouse) alternate() {
	m.feed("\x1b[?1049h\x1b[?1007h")
	m.move(5, 3)
	m.p.Wheel(0, 1)
	m.expect("a notch down", strings.Repeat("\x1b[B", 3))
	m.p.Wheel(0, -1)
	m.expect("a notch up", strings.Repeat("\x1b[A", 3))
	m.feed("\x1b[?1h")
	m.p.Wheel(0, 1)
	m.expect("a notch with application cursor keys", strings.Repeat("\x1bOB", 3))
	m.feed("\x1b[?1000h\x1b[?1006h")
	m.p.Wheel(0, 1)
	m.expect("a notch the program tracks", strings.Repeat("\x1b[<65;5;3M", 3))
	m.feed("\x1b[?1000l\x1b[?1007l")
	m.p.Wheel(0, 1)
	m.expect("a notch without alternate scroll", "")
}

func (m *Mouse) scrollback() {
	m.feed(strings.Repeat("line\r\n", 200))
	m.move(5, 3)
	end := m.view.Row
	rows := func() int {
		time.Sleep(200 * time.Millisecond)
		m.on(func() { m.view = m.ref.Viewport() })
		return m.view.Row
	}
	m.p.Wheel(0, -1)
	if got := rows(); got != end-3 {
		m.t.Errorf("a notch up moved the scrollback from row %d to %d, want 3 rows", end, got)
	}
	m.p.Wheel(0, 1)
	if got := rows(); got != end {
		m.t.Errorf("a notch down moved the scrollback to row %d, want %d", got, end)
	}
	m.expect("the scrollback's notches", "")
}

// shift drags over "hello world" with Shift held: the view selects it until the program asks for Shift (XTSHIFTESCAPE), and again once it declines it.
func (m *Mouse) shift() {
	m.feed("\x1b[?1002h\x1b[?1006h")
	for _, c := range []struct{ name, output, sent, selected string }{
		{"by default", "", "", "ello"},
		{"once asked for", "\x1b[>1s", "\x1b[<4;2;1M\x1b[<36;4;1M\x1b[<36;6;1M\x1b[<4;6;1m", ""},
		{"once declined", "\x1b[>0s", "", "ello"},
	} {
		m.feed(c.output)
		m.move(2, 1)
		time.Sleep(600 * time.Millisecond) // past a double click
		m.p.Shift(true)
		m.p.Button(core.MouseButtonLeft, true)
		m.move(4, 1)
		m.move(6, 1)
		m.p.Button(core.MouseButtonLeft, false)
		m.p.Shift(false)
		m.expect("a Shift+drag "+c.name, c.sent)
		var selected string
		m.on(func() { selected = m.ref.SelectedText(); m.ref.ClearSelection() })
		if !strings.HasPrefix(selected, c.selected) || (c.selected == "") != (selected == "") {
			m.t.Errorf("a Shift+drag %s selected %q, want %q", c.name, selected, c.selected)
		}
	}
}
