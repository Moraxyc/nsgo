package terminal

import (
	"fmt"
	"math/rand/v2"
	"runtime"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/nsgo-dev/nsgo/base/terminal/internal/vt"
	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/nsgotest"
)

// newTerminal makes a terminal of opts, skipping where none runs.
// foreignKeys reports whether the test runs in a browser whose keyboard is not the Mac's its environment names: a page keeps the system's own keys.
func foreignKeys(app *nsgotest.App, ref *Ref) bool {
	var apple bool
	app.Post(func() { apple = core.Untracked(ref.v.cx, ref.v.cx.Env().AppleKeys) })
	app.Settle()
	return nsgotest.Target() == "web" && !apple
}

func newTerminal(t *testing.T, opts Options) *Terminal {
	t.Helper()
	if runtime.GOOS == "js" && opts.Conn == nil {
		t.Skip("the browser runs remote sessions only")
	}
	if runtime.GOOS == "windows" && opts.Conn == nil {
		t.Skip("runs /bin/sh")
	}
	term, err := New(opts)
	if err != nil {
		if !vt.Supported {
			t.Skip(err)
		}
		t.Fatal(err)
	}
	t.Cleanup(func() { term.Close() })
	return term
}

func TestViewRunsShell(t *testing.T) {
	term := newTerminal(t, Options{Command: []string{"/bin/sh"}, Env: []string{"PS1=$ "}})
	defer func() {
		if t.Failed() {
			t.Logf("terminal output: %q", term.Text())
		}
	}()
	app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
		return View{Terminal: term, Label: "Terminal", AutoFocus: true, Style: core.Style{Width: core.Pct(100), Height: core.Pct(100)}}
	}, nsgotest.Size(640, 400))
	app.WaitUntil(5*time.Second, func() bool { return strings.Contains(term.Text(), "$") })
	if cols, rows := term.Size(); cols < 40 || rows < 10 {
		t.Errorf("the view sized the screen %d×%d", cols, rows)
	}
	app.Type("label:Terminal", "echo hel")
	app.Type("label:Terminal", "lo")
	app.Key("enter")
	app.WaitUntil(5*time.Second, func() bool { return strings.Contains(term.Text(), "\nhello") })

	// Control keys reach the program as their control characters.
	// The child reports that it has the foreground terminal before we
	// interrupt it. A fixed sleep races a busy runner starting the job.
	app.Type("label:Terminal", `sh -c 'printf "\nready\n"; exec sleep 30'`)
	app.Key("enter")
	app.WaitUntil(5*time.Second, func() bool { return strings.Contains(term.Text(), "\nready") })
	app.Key("ctrl+c")
	app.WaitUntil(5*time.Second, func() bool { return strings.Count(term.Text(), "$") >= 3 })
	app.Type("label:Terminal", "echo done")
	app.Key("enter")
	app.WaitUntil(5*time.Second, func() bool { return strings.Contains(term.Text(), "\ndone") })
}

func TestFeedAndExit(t *testing.T) {
	exited := make(chan int, 1)
	term := newTerminal(t, Options{Command: []string{"/bin/sh", "-c", "exit 3"}, OnExit: func(code int) { exited <- code }})
	term.Resize(40, 10)
	select {
	case code := <-exited:
		if code != 3 {
			t.Errorf("exit code %d, want 3", code)
		}
	case <-time.After(10 * time.Second):
		t.Fatal("the program never exited")
	}
	<-term.Done()
	term.Feed([]byte("\r\n\x1b[1mbold\x1b[0m"))
	if text := term.Text(); !strings.Contains(text, "[Process exited with code 3]") || !strings.Contains(text, "bold") {
		t.Errorf("text %q", text)
	}
}

func TestFindURL(t *testing.T) {
	for _, c := range []struct{ text, at, want string }{
		{"  Local   http://localhost:4321/nsgo/  ", "4321", "http://localhost:4321/nsgo/"},
		{"see https://a.b/c.", "a.b", "https://a.b/c"},
		{"(see https://a.b/c_(d)), then", "c_", "https://a.b/c_(d)"},
		{"[docs](https://a.b/c)", "https", "https://a.b/c"},
		{"访问https://a.b/路径，然后", "路径", "https://a.b/路径"},
		{"│ https://a.b│c", "a.b", "https://a.b"},
		{"HTTPS://A.B and mailto:a@b.c", "a@b", "mailto:a@b.c"},
		{"http://[::1]:3000/x", "::1", "http://[::1]:3000/x"},
		{"xhttp://a.b", "a.b", ""},
		{"https://a.b/c.", "b/c.", "https://a.b/c"},
		{"nothing here", "here", ""},
	} {
		start, end, ok := findURL(c.text, strings.Index(c.text, c.at))
		if got := c.text[start:end]; ok != (c.want != "") || got != c.want {
			t.Errorf("findURL(%q, %q) = %q", c.text, c.at, got)
		}
	}
	text := "https://a.b/c."
	if _, _, ok := findURL(text, len(text)-1); ok {
		t.Error("the period after a URL is not in it")
	}
}

func TestViewOpensLinks(t *testing.T) {
	term := newTerminal(t, Options{Command: []string{"/bin/sh", "-c", "exit 0"}})
	<-term.Done()
	term.Feed([]byte("\x1b[2J\x1b[H"))
	ref := &Ref{}
	app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
		return View{Terminal: term, Ref: ref, TestID: "terminal", Style: core.Style{Width: core.Pct(100), Height: core.Pct(100)}}
	}, nsgotest.Size(320, 240))
	app.WaitUntil(5*time.Second, func() bool { c, _ := term.Size(); return c > 0 && ref.v.cols > 0 })
	cols := ref.v.cols
	// A URL over two rows, and a program's hyperlink under them.
	url := "https://example.com/" + strings.Repeat("x", cols)
	term.Feed([]byte("\x1b[H" + url + "\r\n\x1b]8;;https://example.org\x1b\\named\x1b]8;;\x1b\\ plain\r\n"))
	app.Settle()

	v := ref.v
	at := func(col, row int) core.Point {
		return core.Point{X: core.Points(v.padX + (float32(col)+0.5)*v.cellW), Y: core.Points(float64(v.padY+(float32(row)+0.5)*v.cellH) + v.scrollY)}
	}
	var mods core.Modifiers
	mods.Control, mods.Platform = true, true
	move := func(col, row int, held core.Modifiers) {
		app.Post(func() { v.mouseMove(core.MouseEvent{Position: at(col, row), Modifiers: held}) })
		app.Settle()
	}
	click := func(col, row int, held core.Modifiers) {
		app.Post(func() {
			e := core.PressEvent{Position: at(col, row), Modifiers: held, Clicks: 1}
			v.pressDown(e)
			v.pressUp(e)
		})
		app.Settle()
	}

	// Hovering shows the link, whichever row of it, without arming it.
	move(1, 1, core.Modifiers{})
	want := []linkSpan{{0, 0, cols - 1}, {1, 0, len(url) - cols - 1}}
	if v.link.url != url || len(v.link.spans) != 2 || v.link.spans[0] != want[0] || v.link.spans[1] != want[1] {
		t.Errorf("hovered %+v", v.link)
	}
	if v.linkOn.GetUntracked() {
		t.Error("a hand without the key")
	}
	// The key alone, with no move, shows the hand.
	move(1, 1, mods)
	if !v.linkOn.GetUntracked() {
		t.Error("no hand with the key")
	}
	move(0, 2, mods)
	if v.link.url != "https://example.org" || len(v.link.spans) != 1 || v.link.spans[0] != (linkSpan{2, 0, 4}) {
		t.Errorf("hyperlink %+v", v.link)
	}
	// Past a link, nothing shows or opens.
	move(7, 2, mods)
	if v.link.url != "" || v.linkOn.GetUntracked() {
		t.Errorf("no link there: %+v", v.link)
	}

	click(1, 0, core.Modifiers{})
	if len(app.OpenedURLs) != 0 {
		t.Errorf("a plain click opened %v", app.OpenedURLs)
	}
	click(1, 0, mods)
	click(2, 2, mods)
	click(7, 2, mods)
	if got := strings.Join(app.OpenedURLs, " "); got != url+" https://example.org" {
		t.Errorf("opened %q", got)
	}
	// A press that leaves the link opens nothing.
	app.Post(func() {
		v.pressDown(core.PressEvent{Position: at(1, 0), Modifiers: mods, Clicks: 1})
		v.pressUp(core.PressEvent{Position: at(7, 2), Modifiers: mods, Clicks: 1})
	})
	app.Settle()
	if len(app.OpenedURLs) != 2 {
		t.Errorf("opened %v", app.OpenedURLs)
	}

	// Leaving the view hides the link.
	move(1, 0, core.Modifiers{})
	app.Post(func() { v.mouseLeave(core.MouseEvent{}) })
	app.Settle()
	if v.link.url != "" {
		t.Errorf("left %+v", v.link)
	}
}

func TestLinkPastViewport(t *testing.T) {
	term := newTerminal(t, Options{Command: []string{"/bin/sh", "-c", "exit 0"}})
	<-term.Done()
	term.Resize(20, 4)
	url := "https://example.com/" + strings.Repeat("x", 25)
	term.Feed([]byte("\x1b[2J\x1b[H" + url + strings.Repeat("\r\nmore", 8)))
	term.mu.Lock()
	defer term.mu.Unlock()
	// The URL's middle row at the top of the viewport.
	y, ok := 0, false
	for r := range term.term.ScrollbackRows() + 4 {
		if text, _ := term.term.ScreenRowText(r); strings.HasPrefix(string(text), "https:") {
			y, ok = r, true
			break
		}
	}
	if !ok {
		t.Fatal("the URL is not in the scrollback")
	}
	term.term.ScrollToRow(y + 1)
	l := linkAt(term.term, 3, 0)
	if l.url != url || len(l.spans) != 2 || l.spans[0] != (linkSpan{0, 0, 19}) || l.spans[1] != (linkSpan{1, 0, 4}) {
		t.Errorf("link %+v", l)
	}
}

// The scroll layer stays between rows while the user scrolls it, which a
// move would stop, and goes to the row of a viewport that moved otherwise.
func TestViewKeepsAScrollGoing(t *testing.T) {
	term := newTerminal(t, Options{Command: []string{"/bin/sh", "-c", "exit 0"}})
	<-term.Done()
	term.Feed([]byte(strings.Repeat("line\r\n", 200)))
	ref := &Ref{}
	app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
		return View{Terminal: term, Ref: ref, TestID: "terminal", Style: core.Style{Width: core.Pct(100), Height: core.Pct(100)}}
	}, nsgotest.Size(320, 240))
	app.WaitUntil(5*time.Second, func() bool { return ref.v.cols > 0 && ref.v.content.GetUntracked() > 400 })
	app.Settle()

	v := ref.v
	viewportRow := func() int {
		term.mu.Lock()
		defer term.mu.Unlock()
		return int(term.term.Scrollbar().Offset)
	}
	cell := core.Points(v.cellH)
	applied := app.Find("id:terminal-scroll").Applied
	at := 10*cell + cell/4
	app.ScrollTo("id:terminal-scroll", core.Point{Y: at})
	app.WaitUntil(5*time.Second, func() bool { return viewportRow() == 10 })
	app.Settle()
	if layer := app.Find("id:terminal-scroll"); layer.Applied != applied || layer.Offset.Y != at {
		t.Errorf("the scroll moved: %d moves since %d, offset %v, want %v", layer.Applied, applied, layer.Offset.Y, at)
	}

	term.mu.Lock()
	term.term.ScrollToRow(20)
	term.mu.Unlock()
	term.redraw()
	app.Settle()
	if y := app.Find("id:terminal-scroll").Offset.Y; y != 20*cell {
		t.Errorf("the layer at %v, want the viewport's %v", y, 20*cell)
	}
}

// A report from before the scroll layer took the row it follows is not
// the user's scroll: the viewport stays at the end of the output.
func TestViewFollowsPastStaleReports(t *testing.T) {
	term := newTerminal(t, Options{Command: []string{"/bin/sh", "-c", "exit 0"}})
	<-term.Done()
	term.Feed([]byte(strings.Repeat("line\r\n", 200)))
	ref := &Ref{}
	app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
		return View{Terminal: term, Ref: ref, TestID: "terminal", Style: core.Style{Width: core.Pct(100), Height: core.Pct(100)}}
	}, nsgotest.Size(320, 240))
	app.WaitUntil(5*time.Second, func() bool { return ref.v.cols > 0 && ref.v.content.GetUntracked() > 400 })
	app.Settle()

	atEnd := func() bool {
		term.mu.Lock()
		defer term.mu.Unlock()
		sb := term.term.Scrollbar()
		return sb.Offset+sb.Len >= sb.Total
	}
	old := app.Find("id:terminal-scroll").Offset
	term.Feed([]byte(strings.Repeat("more\r\n", 50)))
	app.WaitUntil(5*time.Second, func() bool { return app.Find("id:terminal-scroll").Offset.Y > old.Y })
	app.Post(func() { ref.v.scrolled(core.ScrollEvent{Offset: old, Stale: true}) })
	app.Settle()
	if !atEnd() {
		t.Error("a stale report moved the viewport off the end")
	}
	if y := app.Find("id:terminal-scroll").Offset.Y; y <= old.Y {
		t.Errorf("the layer went back to %v", y)
	}
}

// Output that comes faster than frames keeps the viewport at its end.
func TestViewFollowsFastOutput(t *testing.T) {
	term := newTerminal(t, Options{Command: []string{"/bin/sh", "-c", "exit 0"}})
	<-term.Done()
	ref := &Ref{}
	app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
		return View{Terminal: term, Ref: ref, TestID: "terminal", Style: core.Style{Width: core.Pct(100), Height: core.Pct(100)}}
	}, nsgotest.Size(320, 240))
	app.WaitUntil(5*time.Second, func() bool { return ref.v.cols > 0 })
	done := make(chan struct{})
	go func() {
		defer close(done)
		for i := range 400 {
			term.Feed([]byte(strings.Repeat("line\r\n", 1+i%7)))
			time.Sleep(200 * time.Microsecond)
		}
	}()
	app.WaitUntil(10*time.Second, func() bool {
		select {
		case <-done:
			return true
		default:
			return false
		}
	})
	app.Settle()
	term.mu.Lock()
	sb, bottom := term.term.Scrollbar(), term.term.AtBottom()
	term.mu.Unlock()
	if !bottom {
		t.Errorf("the viewport left the end: %+v", sb)
	}
}

// Scrolling back to the end follows the output again.
func TestViewFollowsAgainAtTheEnd(t *testing.T) {
	term := newTerminal(t, Options{Command: []string{"/bin/sh", "-c", "exit 0"}})
	<-term.Done()
	term.Feed([]byte(strings.Repeat("line\r\n", 200)))
	ref := &Ref{}
	app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
		return View{Terminal: term, Ref: ref, TestID: "terminal", Style: core.Style{Width: core.Pct(100), Height: core.Pct(100)}}
	}, nsgotest.Size(320, 240))
	app.WaitUntil(5*time.Second, func() bool { return ref.v.cols > 0 && ref.v.content.GetUntracked() > 400 })
	app.Settle()
	atBottom := func() bool {
		term.mu.Lock()
		defer term.mu.Unlock()
		return term.term.AtBottom()
	}
	app.ScrollTo("id:terminal-scroll", core.Point{Y: 10 * core.Points(ref.v.cellH)})
	app.WaitUntil(5*time.Second, func() bool { return !atBottom() })
	app.ScrollTo("id:terminal-scroll", core.Point{Y: 1e6})
	app.WaitUntil(5*time.Second, atBottom)
	term.Feed([]byte(strings.Repeat("more\r\n", 50)))
	app.Settle()
	if !atBottom() {
		t.Error("the viewport stopped following at the end")
	}
}

type resizingConn struct {
	*recordingConn
	mu    sync.Mutex
	sizes [][2]int
}

func (c *resizingConn) Resize(cols, rows int) error {
	c.mu.Lock()
	c.sizes = append(c.sizes, [2]int{cols, rows})
	c.mu.Unlock()
	return nil
}

func (c *resizingConn) lastSize() ([2]int, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if len(c.sizes) == 0 {
		return [2]int{}, false
	}
	return c.sizes[len(c.sizes)-1], true
}

func TestExplicitGridSizeOnMountedView(t *testing.T) {
	conn := &resizingConn{recordingConn: newRecordingConn()}
	term := protocolTerminal(t, Options{Conn: conn})
	ref := &Ref{}
	var mu sync.Mutex
	var reported [2]int
	app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
		return View{
			Terminal: term, Ref: ref, TestID: "terminal",
			Cols: 96, Rows: 28,
			OnSizeChange: func(cols, rows int) {
				mu.Lock()
				reported = [2]int{cols, rows}
				mu.Unlock()
			},
			Style: core.Style{Width: core.Pct(100), Height: core.Pct(100)},
		}
	}, nsgotest.Size(320, 200))

	app.WaitUntil(5*time.Second, func() bool {
		c, r := term.Size()
		last, ok := conn.lastSize()
		return c == 96 && r == 28 && ok && last == [2]int{96, 28}
	})
	mu.Lock()
	gotReported := reported
	mu.Unlock()
	if gotReported != [2]int{96, 28} {
		t.Fatalf("OnSizeChange = %v, want [96 28]", gotReported)
	}

	// Resizing the window keeps the explicit grid size intact.
	app.Resize(520, 320)
	app.Settle()
	if c, r := term.Size(); c != 96 || r != 28 {
		t.Fatalf("after window resize: size = %d×%d, want 96×28", c, r)
	}

	// Ref.SetGridSize updates both the mounted view and backing connection.
	app.Post(func() { ref.SetGridSize(64, 18) })
	app.WaitUntil(5*time.Second, func() bool {
		c, r := term.Size()
		last, ok := conn.lastSize()
		return c == 64 && r == 18 && ok && last == [2]int{64, 18}
	})

	// Partial override fixes columns while rows follow the view height automatically.
	app.Post(func() { ref.SetGridSize(103, 0) })
	app.WaitUntil(5*time.Second, func() bool {
		c, r := term.Size()
		last, ok := conn.lastSize()
		return c == 103 && r > 0 && r != 18 && ok && last == [2]int{103, r}
	})
	_, autoRows := term.Size()

	// Returning to (0, 0) restores automatic sizing on both axes.
	app.Post(func() { ref.SetGridSize(0, 0) })
	app.WaitUntil(5*time.Second, func() bool {
		c, r := term.Size()
		last, ok := conn.lastSize()
		return c != 103 && c > 0 && r == autoRows && ok && last == [2]int{c, r}
	})
}

func TestExplicitPTYGridSize(t *testing.T) {
	term := newTerminal(t, Options{Command: []string{"/bin/sh"}, Env: []string{"PS1=$ "}})
	ref := &Ref{}
	app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
		return View{
			Terminal: term, Ref: ref, Label: "Terminal", AutoFocus: true,
			Cols: 73, Rows: 19,
			Style: core.Style{Width: core.Pct(100), Height: core.Pct(100)},
		}
	}, nsgotest.Size(640, 400))
	app.WaitUntil(5*time.Second, func() bool { return strings.Contains(term.Text(), "$") })

	// Verify the backing PTY started at the explicit size (73 cols × 19 rows).
	app.Type("label:Terminal", `echo "S1:$(stty size)"`)
	app.Key("enter")
	app.WaitUntil(5*time.Second, func() bool { return strings.Contains(term.Text(), "S1:19 73") })

	// Window resize must not overwrite the backing PTY's explicit size.
	app.Resize(360, 220)
	app.Settle()
	app.Type("label:Terminal", `echo "S2:$(stty size)"`)
	app.Key("enter")
	app.WaitUntil(5*time.Second, func() bool { return strings.Contains(term.Text(), "S2:19 73") })

	// Updating explicit dimensions resizes the backing PTY.
	app.Post(func() { ref.SetGridSize(91, 27) })
	app.WaitUntil(5*time.Second, func() bool { c, r := term.Size(); return c == 91 && r == 27 })
	app.Type("label:Terminal", `echo "S3:$(stty size)"`)
	app.Key("enter")
	app.WaitUntil(5*time.Second, func() bool { return strings.Contains(term.Text(), "S3:27 91") })

	// Clearing explicit dimensions returns the backing PTY to automatic view sizing.
	app.Post(func() { ref.SetGridSize(0, 0) })
	app.WaitUntil(5*time.Second, func() bool { c, r := term.Size(); return c != 91 && r != 27 })
	autoC, autoR := term.Size()
	wantAuto := fmt.Sprintf("S4:%d %d", autoR, autoC)
	app.Type("label:Terminal", `echo "S4:$(stty size)"`)
	app.Key("enter")
	app.WaitUntil(5*time.Second, func() bool { return strings.Contains(term.Text(), wantAuto) })
}

func TestTerminalSetCursorBlink(t *testing.T) {
	term := protocolTerminal(t, Options{Cursor: CursorBlock, CursorBlink: false})
	cursor := func() vt.Cursor {
		t.Helper()
		term.rsMu.Lock()
		defer term.rsMu.Unlock()
		term.mu.Lock()
		defer term.mu.Unlock()
		term.rs.Update(term.term)
		return term.rs.Cursor()
	}
	check := func(label string, wantStyle vt.CursorStyle, wantBlink bool) {
		t.Helper()
		c := cursor()
		if c.Style != wantStyle || c.Blinking != wantBlink {
			t.Fatalf("%s: cursor style=%d blinking=%v, want style=%d blinking=%v", label, c.Style, c.Blinking, wantStyle, wantBlink)
		}
	}

	check("initial", vt.CursorBlock, false)

	term.SetCursorBlink(true)
	check("after SetCursorBlink(true)", vt.CursorBlock, true)

	// Subsequent SetCursor must preserve the live blink state.
	term.SetCursor(CursorBar)
	check("after SetCursor(CursorBar)", vt.CursorBar, true)

	// Subsequent SetCursorBlink must preserve the live cursor style.
	term.SetCursorBlink(false)
	check("after SetCursorBlink(false)", vt.CursorBar, false)

	// Program overrides and resets via DECSCUSR 0 restore the latest live defaults.
	term.Feed([]byte("\x1b[3 q"))
	check("after program blinking underline", vt.CursorUnderline, true)
	term.Feed([]byte("\x1b[0 q"))
	check("after program reset", vt.CursorBar, false)

	// Live toggle overrides program DEC mode 12 changes as well.
	term.Feed([]byte("\x1b[?12h"))
	check("after DEC mode 12 on", vt.CursorBar, true)
	term.SetCursorBlink(false)
	check("after SetCursorBlink(false) over DEC mode 12", vt.CursorBar, false)

	term.SetCursor(CursorUnderline)
	check("after SetCursor(CursorUnderline)", vt.CursorUnderline, false)

	term.SetCursorBlink(true)
	check("after SetCursorBlink(true) with underline", vt.CursorUnderline, true)

	// Calling setters on a closed terminal must not panic.
	if err := term.Close(); err != nil {
		t.Fatal(err)
	}
	<-term.Done()
	term.SetCursorBlink(false)
	term.SetCursor(CursorBlock)
}

func TestTerminalSetCursorBlinkConcurrent(t *testing.T) {
	term := protocolTerminal(t, Options{Cursor: CursorBlock, CursorBlink: false})
	mirror, err := term.NewMirror()
	if err != nil {
		t.Fatal(err)
	}
	defer mirror.Close()

	var wg sync.WaitGroup
	wg.Add(4)
	go func() {
		defer wg.Done()
		for i := range 100 {
			term.SetCursorBlink(i%2 == 0)
		}
	}()
	go func() {
		defer wg.Done()
		styles := []CursorStyle{CursorBlock, CursorBar, CursorUnderline}
		for i := range 100 {
			term.SetCursor(styles[i%len(styles)])
		}
	}()
	go func() {
		defer wg.Done()
		for range 100 {
			term.Feed([]byte("a\x1b[0 q"))
		}
	}()
	go func() {
		defer wg.Done()
		for range 100 {
			_, _ = mirror.Frame()
		}
	}()
	wg.Wait()
}

func TestTerminalPid(t *testing.T) {
	connTerm := protocolTerminal(t, Options{})
	if got := connTerm.Pid(); got != 0 {
		t.Fatalf("Conn-backed terminal Pid() = %d, want 0", got)
	}

	term := newTerminal(t, Options{Command: []string{"/bin/sh", "-c", "printf 'PID=%d\\n' $$; sleep 5"}})
	if got := term.Pid(); got != 0 {
		t.Fatalf("unlaunched terminal Pid() = %d, want 0", got)
	}
	term.Resize(40, 10)

	deadline := time.Now().Add(5 * time.Second)
	var pid int
	for time.Now().Before(deadline) {
		pid = term.Pid()
		if pid > 0 && strings.Contains(term.Text(), fmt.Sprintf("PID=%d", pid)) {
			break
		}
		time.Sleep(20 * time.Millisecond)
	}
	if pid <= 0 {
		t.Fatalf("launched terminal Pid() = %d, want > 0", pid)
	}
	wantLine := fmt.Sprintf("PID=%d", pid)
	if !strings.Contains(term.Text(), wantLine) {
		t.Fatalf("terminal output %q does not contain %q", term.Text(), wantLine)
	}
}

type slowResizeConn struct {
	*recordingConn
	mu       sync.Mutex
	calls    [][2]int
	active   atomic.Int32
	overlaps atomic.Int32
}

func (c *slowResizeConn) Resize(cols, rows int) error {
	if c.active.Add(1) > 1 {
		c.overlaps.Add(1)
	}
	defer c.active.Add(-1)
	time.Sleep(time.Duration(rand.IntN(5)) * time.Millisecond)
	c.mu.Lock()
	c.calls = append(c.calls, [2]int{cols, rows})
	c.mu.Unlock()
	return nil
}

func (c *slowResizeConn) snapshot() ([][2]int, int32) {
	c.mu.Lock()
	defer c.mu.Unlock()
	return append([][2]int(nil), c.calls...), c.overlaps.Load()
}

type slowResizePixelsConn struct {
	*recordingConn
	mu       sync.Mutex
	calls    [][4]int
	active   atomic.Int32
	overlaps atomic.Int32
}

func (c *slowResizePixelsConn) ResizePixels(cols, rows, cellW, cellH int) error {
	if c.active.Add(1) > 1 {
		c.overlaps.Add(1)
	}
	defer c.active.Add(-1)
	time.Sleep(time.Duration(rand.IntN(5)) * time.Millisecond)
	c.mu.Lock()
	c.calls = append(c.calls, [4]int{cols, rows, cellW, cellH})
	c.mu.Unlock()
	return nil
}

func (c *slowResizePixelsConn) snapshot() ([][4]int, int32) {
	c.mu.Lock()
	defer c.mu.Unlock()
	return append([][4]int(nil), c.calls...), c.overlaps.Load()
}

func TestConnResizeOrder(t *testing.T) {
	t.Run("Resize", func(t *testing.T) {
		conn := &slowResizeConn{recordingConn: newRecordingConn()}
		term := protocolTerminal(t, Options{Conn: conn})
		for i := 1; i <= 200; i++ {
			term.Resize(80+i, 24+i)
		}
		want := [2]int{280, 224}
		deadline := time.Now().Add(5 * time.Second)
		for time.Now().Before(deadline) {
			calls, overlaps := conn.snapshot()
			if overlaps > 0 {
				t.Fatalf("Conn.Resize called concurrently (%d overlaps)", overlaps)
			}
			if len(calls) > 0 && calls[len(calls)-1] == want {
				for i := 1; i < len(calls); i++ {
					if calls[i][0] <= calls[i-1][0] || calls[i][1] <= calls[i-1][1] {
						t.Fatalf("Conn.Resize delivered out of order: %v after %v", calls[i], calls[i-1])
					}
				}
				return
			}
			time.Sleep(5 * time.Millisecond)
		}
		calls, _ := conn.snapshot()
		t.Fatalf("Conn.Resize ended at %v (after %d calls), want %v", calls, len(calls), want)
	})

	t.Run("ResizePixels", func(t *testing.T) {
		conn := &slowResizePixelsConn{recordingConn: newRecordingConn()}
		term := protocolTerminal(t, Options{Conn: conn})
		for i := 1; i <= 200; i++ {
			term.ResizePixels(80+i, 24+i, 8+i%7, 16+i%7)
		}
		want := [4]int{280, 224, 8 + 200%7, 16 + 200%7}
		deadline := time.Now().Add(5 * time.Second)
		for time.Now().Before(deadline) {
			calls, overlaps := conn.snapshot()
			if overlaps > 0 {
				t.Fatalf("Conn.ResizePixels called concurrently (%d overlaps)", overlaps)
			}
			if len(calls) > 0 && calls[len(calls)-1] == want {
				for i := 1; i < len(calls); i++ {
					if calls[i][0] <= calls[i-1][0] || calls[i][1] <= calls[i-1][1] {
						t.Fatalf("Conn.ResizePixels delivered out of order: %v after %v", calls[i], calls[i-1])
					}
				}
				return
			}
			time.Sleep(5 * time.Millisecond)
		}
		calls, _ := conn.snapshot()
		t.Fatalf("Conn.ResizePixels ended at %v (after %d calls), want %v", calls, len(calls), want)
	})
}

type blockingResizeConn struct {
	*recordingConn
	entered  chan struct{}
	release  chan struct{}
	once     sync.Once
	mu       sync.Mutex
	calls    [][4]int
	active   atomic.Int32
	overlaps atomic.Int32
}

func (c *blockingResizeConn) record(s [4]int) {
	if c.active.Add(1) > 1 {
		c.overlaps.Add(1)
	}
	defer c.active.Add(-1)
	c.once.Do(func() {
		close(c.entered)
		<-c.release
	})
	c.mu.Lock()
	c.calls = append(c.calls, s)
	c.mu.Unlock()
}

type blockingResizeOnlyConn struct{ *blockingResizeConn }

func (c *blockingResizeOnlyConn) Resize(cols, rows int) error {
	c.record([4]int{cols, rows, 0, 0})
	return nil
}

type blockingResizePixelsConn struct{ *blockingResizeConn }

func (c *blockingResizePixelsConn) ResizePixels(cols, rows, cellW, cellH int) error {
	c.record([4]int{cols, rows, cellW, cellH})
	return nil
}

func TestConnResizeBlockedCoalescesWithoutStalling(t *testing.T) {
	for _, pixels := range []bool{false, true} {
		name := "Resize"
		if pixels {
			name = "ResizePixels"
		}
		t.Run(name, func(t *testing.T) {
			base := &blockingResizeConn{
				recordingConn: newRecordingConn(),
				entered:       make(chan struct{}),
				release:       make(chan struct{}),
			}
			var conn *blockingResizeConn = base
			var optConn interface {
				Read([]byte) (int, error)
				Write([]byte) (int, error)
				Close() error
			}
			if pixels {
				optConn = &blockingResizePixelsConn{base}
			} else {
				optConn = &blockingResizeOnlyConn{base}
			}
			term := protocolTerminal(t, Options{Conn: optConn})

			if pixels {
				term.ResizePixels(90, 30, 9, 18)
			} else {
				term.Resize(90, 30)
			}
			select {
			case <-conn.entered:
			case <-time.After(2 * time.Second):
				t.Fatal("first resize never reached Conn")
			}

			// While the first resize is blocked, subsequent resizes, output, input
			// and state reads must not block.
			done := make(chan struct{})
			go func() {
				defer close(done)
				for i := 1; i <= 50; i++ {
					if pixels {
						term.ResizePixels(90+i, 30+i, 10, 20)
					} else {
						term.Resize(90+i, 30+i)
					}
				}
				term.Feed([]byte("live"))
				if !term.Send([]byte("x")) {
					t.Error("Send refused while resize blocked")
				}
				if c, r := term.Size(); c != 140 || r != 80 {
					t.Errorf("Size() = %d×%d, want 140×80", c, r)
				}
			}()
			select {
			case <-done:
			case <-time.After(2 * time.Second):
				close(conn.release)
				t.Fatal("blocked Conn resize stalled Terminal operations")
			}
			if !strings.Contains(term.Text(), "live") {
				t.Fatalf("Feed output missing while resize blocked: %q", term.Text())
			}

			// Releasing the first resize delivers only the coalesced newest size.
			close(conn.release)
			deadline := time.Now().Add(2 * time.Second)
			wantSecond := [4]int{140, 80, 0, 0}
			if pixels {
				wantSecond = [4]int{140, 80, 10, 20}
			}
			for time.Now().Before(deadline) {
				conn.mu.Lock()
				n := len(conn.calls)
				var last [4]int
				if n > 0 {
					last = conn.calls[n-1]
				}
				conn.mu.Unlock()
				if n == 2 && last == wantSecond {
					break
				}
				time.Sleep(5 * time.Millisecond)
			}
			conn.mu.Lock()
			calls := append([][4]int(nil), conn.calls...)
			conn.mu.Unlock()
			if conn.overlaps.Load() != 0 {
				t.Fatalf("resize calls overlapped (%d)", conn.overlaps.Load())
			}
			if len(calls) != 2 || calls[1] != wantSecond {
				t.Fatalf("calls = %v, want 2 calls ending in %v", calls, wantSecond)
			}

			// Closing stops the resize sender; further Resize calls do not reach Conn.
			if err := term.Close(); err != nil {
				t.Fatal(err)
			}
			<-term.Done()
			if pixels {
				term.ResizePixels(200, 100, 12, 24)
			} else {
				term.Resize(200, 100)
			}
			time.Sleep(20 * time.Millisecond)
			conn.mu.Lock()
			afterClose := len(conn.calls)
			conn.mu.Unlock()
			if afterClose != 2 {
				t.Fatalf("calls after Close = %d, want 2", afterClose)
			}
		})
	}
}

func TestConnViewResizeOrder(t *testing.T) {
	for _, resizeByConn := range []bool{false, true} {
		for _, pixels := range []bool{false, true} {
			name := fmt.Sprintf("resizeByConn=%t/pixels=%t", resizeByConn, pixels)
			t.Run(name, func(t *testing.T) {
				var term *Terminal
				var lastColsRows func() (cols, rows, cellW, cellH int, overlaps int32, ok bool)
				var callCount func() int
				if pixels {
					conn := &slowResizePixelsConn{recordingConn: newRecordingConn()}
					term = protocolTerminal(t, Options{Conn: conn, ResizeByConn: resizeByConn})
					lastColsRows = func() (int, int, int, int, int32, bool) {
						calls, ov := conn.snapshot()
						if len(calls) == 0 {
							return 0, 0, 0, 0, ov, false
						}
						last := calls[len(calls)-1]
						return last[0], last[1], last[2], last[3], ov, true
					}
					callCount = func() int {
						calls, _ := conn.snapshot()
						return len(calls)
					}
				} else {
					conn := &slowResizeConn{recordingConn: newRecordingConn()}
					term = protocolTerminal(t, Options{Conn: conn, ResizeByConn: resizeByConn})
					lastColsRows = func() (int, int, int, int, int32, bool) {
						calls, ov := conn.snapshot()
						if len(calls) == 0 {
							return 0, 0, 0, 0, ov, false
						}
						last := calls[len(calls)-1]
						return last[0], last[1], 0, 0, ov, true
					}
					callCount = func() int {
						calls, _ := conn.snapshot()
						return len(calls)
					}
				}

				// With ResizeByConn, direct Terminal.Resize/ResizePixels come from
				// Conn's reader and must not echo back to Conn.
				if resizeByConn {
					term.Resize(60, 20)
					term.ResizePixels(61, 21, 9, 18)
					time.Sleep(20 * time.Millisecond)
					if n := callCount(); n != 0 {
						t.Fatalf("ResizeByConn echoed %d direct resizes back to Conn", n)
					}
				}

				ref := &Ref{}
				app := nsgotest.Start(t, func(*core.Scope) core.Node {
					return View{
						Terminal: term, Ref: ref, TestID: "term",
						Cols: 50, Rows: 15,
						Style: core.Style{Width: core.Pct(100), Height: core.Pct(100)},
					}
				}, nsgotest.Size(320, 200))

				app.WaitUntil(5*time.Second, func() bool {
					c, r, _, _, ov, ok := lastColsRows()
					return ok && ov == 0 && c == 50 && r == 15
				})

				// Drive a burst of view resizes directly through viewResize as a
				// drag/zoom burst does, then verify the final size wins without overlap.
				term.mu.Lock()
				for i := 1; i <= 100; i++ {
					term.viewResize(gridSize{50 + i, 15 + i, 8 + i%5, 16 + i%5})
				}
				term.mu.Unlock()

				wantCW, wantCH := 8+100%5, 16+100%5
				app.WaitUntil(5*time.Second, func() bool {
					c, r, cw, ch, ov, ok := lastColsRows()
					if !ok || ov != 0 {
						return false
					}
					if pixels {
						return c == 150 && r == 115 && cw == wantCW && ch == wantCH
					}
					return c == 150 && r == 115
				})
				_, _, _, _, ov, _ := lastColsRows()
				if ov != 0 {
					t.Fatalf("concurrent Conn resize calls: %d overlaps", ov)
				}
			})
		}
	}
}

func terminalSink(t *testing.T, app *nsgotest.App) *nsgotest.View {
	t.Helper()
	var find func(*nsgotest.View) *nsgotest.View
	find = func(v *nsgotest.View) *nsgotest.View {
		if v.Kind == nsgotest.KindInput {
			return v
		}
		for _, child := range v.Children {
			if got := find(child); got != nil {
				return got
			}
		}
		return nil
	}
	if got := find(app.Find("id:term")); got != nil {
		return got
	}
	t.Fatal("terminal input sink missing")
	return nil
}

func TestViewLabelAndLabelFunc(t *testing.T) {
	t.Run("static Label", func(t *testing.T) {
		term := protocolTerminal(t, Options{Conn: newRecordingConn()})
		app := nsgotest.Start(t, func(*core.Scope) core.Node {
			return View{
				Terminal: term, Label: "Shell", TestID: "term", AutoFocus: true,
				Style: core.Style{Width: core.Pct(100), Height: core.Pct(100)},
			}
		}, nsgotest.Size(320, 200))
		sink := terminalSink(t, app)
		if sink.Props.Label != "Shell" || !sink.Focused {
			t.Fatalf("static sink = label:%q focused:%v, want Shell focused", sink.Props.Label, sink.Focused)
		}
	})

	t.Run("reactive LabelFunc", func(t *testing.T) {
		term := protocolTerminal(t, Options{Conn: newRecordingConn()})
		var label *core.Signal[string]
		app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
			label = core.NewSignal(cx, "Initial shell")
			return View{
				Terminal: term, LabelFunc: label.Get, TestID: "term", AutoFocus: true,
				Style: core.Style{Width: core.Pct(100), Height: core.Pct(100)},
			}
		}, nsgotest.Size(320, 200))
		before := terminalSink(t, app)
		if before.Props.Label != "Initial shell" || !before.Focused {
			t.Fatalf("initial sink = label:%q focused:%v, want Initial shell focused", before.Props.Label, before.Focused)
		}

		for _, next := range []string{"/tmp/project", "", "vim main.go"} {
			app.Post(func() { label.Set(next) })
			app.Settle()
			after := terminalSink(t, app)
			if after.ID != before.ID || !after.Focused || after.Props.Label != next {
				t.Fatalf("sink after update to %q = id:%v (was %v) label:%q focused:%v", next, after.ID, before.ID, after.Props.Label, after.Focused)
			}
		}
	})

	t.Run("Label and LabelFunc rejected by replacing-twin check", func(t *testing.T) {
		term := protocolTerminal(t, Options{Conn: newRecordingConn()})
		var caught string
		app := nsgotest.Start(t, func(*core.Scope) core.Node {
			return core.Catch{
				Try: func(*core.Scope) core.Node {
					return View{
						Terminal:  term,
						Label:     "Static",
						LabelFunc: func() string { return "Dynamic" },
						TestID:    "term",
						Style:     core.Style{Width: core.Pct(100), Height: core.Pct(100)},
					}
				},
				Fallback: func(_ *core.Scope, err error, _ func()) core.Node {
					caught = err.Error()
					return nil
				},
			}
		}, nsgotest.Size(320, 200))
		app.Settle()
		if !strings.Contains(caught, "terminal.View sets both Label and LabelFunc") {
			t.Fatalf("caught %q, want replacing-twin panic for Label and LabelFunc", caught)
		}
	})
}

func TestViewLabelFuncFollowsOSC2Title(t *testing.T) {
	var scope *core.Scope
	var title *core.Signal[string]
	var term *Terminal
	app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
		scope = cx
		title = core.NewSignal(cx, "")
		term = protocolTerminal(t, Options{
			Conn: newRecordingConn(),
			OnTitle: func(s string) {
				scope.Post(func() { title.Set(s) })
			},
		})
		return View{
			Terminal:  term,
			TestID:    "term",
			AutoFocus: true,
			LabelFunc: func() string {
				if s := title.Get(); s != "" {
					return s
				}
				return "Terminal"
			},
			Style: core.Style{Width: core.Pct(100), Height: core.Pct(100)},
		}
	}, nsgotest.Size(320, 200))

	before := terminalSink(t, app)
	if before.Props.Label != "Terminal" || !before.Focused {
		t.Fatalf("initial sink = label:%q focused:%v, want Terminal focused", before.Props.Label, before.Focused)
	}

	term.Feed([]byte("\x1b]2;build — zsh\x07"))
	app.WaitUntil(5*time.Second, func() bool {
		return terminalSink(t, app).Props.Label == "build — zsh"
	})
	mid := terminalSink(t, app)
	if mid.ID != before.ID || !mid.Focused {
		t.Fatalf("sink after first OSC 2 = id:%v (was %v) focused:%v", mid.ID, before.ID, mid.Focused)
	}

	term.Feed([]byte("\x1b]2;vim main.go\x1b\\"))
	app.WaitUntil(5*time.Second, func() bool {
		return terminalSink(t, app).Props.Label == "vim main.go"
	})
	after := terminalSink(t, app)
	if after.ID != before.ID || !after.Focused {
		t.Fatalf("sink after second OSC 2 = id:%v (was %v) focused:%v", after.ID, before.ID, after.Focused)
	}
}
