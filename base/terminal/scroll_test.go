package terminal

import (
	"fmt"
	"image"
	imagecolor "image/color"
	"image/draw"
	"image/png"
	"math"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/internal/driver"
	"github.com/nsgo-dev/nsgo/nsgotest"
)

// scrollScene is a mounted terminal whose scrollback a test scrolls.
type scrollScene struct {
	t    *testing.T
	term *Terminal
	ref  *Ref
	app  *nsgotest.App
	size core.Size
}

func newScrollScene(t *testing.T, output string, cfg func(*View)) *scrollScene {
	t.Helper()
	s := &scrollScene{t: t, term: newTerminal(t, Options{Conn: newRecordingConn()}), ref: &Ref{}, size: core.Size{Width: 320, Height: 246}}
	s.app = nsgotest.Start(t, func(*core.Scope) core.Node {
		v := View{Terminal: s.term, Ref: s.ref, TestID: "term", NoKeyBar: true, Style: core.Style{Width: core.Pct(100), Height: core.Pct(100)}}
		if cfg != nil {
			cfg(&v)
		}
		return v
	}, nsgotest.Size(320, 246))
	s.app.WaitUntil(5*time.Second, func() bool { return s.ref.v != nil && s.ref.v.rows > 0 })
	s.feed(output)
	return s
}

func (s *scrollScene) feed(output string) {
	s.term.Feed([]byte(output))
	s.app.Settle()
}

// to scrolls to an offset in rows, as a touchpad does.
func (s *scrollScene) to(rows float64) {
	s.t.Helper()
	s.app.ScrollTo("id:term-scroll", core.Point{Y: core.Points(rows * float64(s.ref.v.cellH))})
	s.app.Settle()
}

func (s *scrollScene) top() int {
	s.term.mu.Lock()
	defer s.term.mu.Unlock()
	return int(s.term.term.Scrollbar().Offset)
}

func (s *scrollScene) end() int {
	s.term.mu.Lock()
	defer s.term.mu.Unlock()
	sb := s.term.term.Scrollbar()
	return int(sb.Total - sb.Len)
}

func (s *scrollScene) past() (past core.Points) {
	s.app.Post(func() { past = s.ref.v.layer.past.GetUntracked() })
	s.app.Settle()
	return past
}

func (s *scrollScene) pixels() *image.RGBA {
	s.t.Helper()
	img, ok := compositeTerminalPixels(s.t, s.app, s.size, 1)
	if !ok {
		s.t.Skip("no headless renderer")
	}
	return img
}

// between checks that at row and px points past it the view shows the rows of
// the pictures on row and on the next one, moved up by px within the grid's
// edges, and nothing else changed.
func (s *scrollScene) between(row, px int) {
	s.t.Helper()
	v := s.ref.v
	ch := int(v.cellH)
	s.to(float64(row))
	here := s.pixels()
	s.to(float64(row + 1))
	next := s.pixels()
	s.to(float64(row) + float64(px)/float64(ch))
	if got := s.top(); got != row || s.past() != core.Points(px) {
		s.t.Fatalf("%d points past row %d the view is %v past row %d", px, row, s.past(), got)
	}
	got := s.pixels()

	y0, y1 := int(v.padY), int(v.padY)+v.rows*ch
	want := image.NewRGBA(here.Bounds())
	draw.Draw(want, want.Bounds(), here, image.Point{}, draw.Src)
	draw.Draw(want, image.Rect(0, y0, want.Rect.Dx(), y1-px), here, image.Pt(0, y0+px), draw.Src)
	draw.Draw(want, image.Rect(0, y1-px, want.Rect.Dx(), y1), next, image.Pt(0, y1-ch), draw.Src)
	differ, first := 0, image.Point{}
	for y := range want.Rect.Dy() {
		for x := range want.Rect.Dx() {
			if want.RGBAAt(x, y) != got.RGBAAt(x, y) {
				if differ == 0 {
					first = image.Pt(x, y)
				}
				differ++
			}
		}
	}
	if differ > 0 {
		s.t.Errorf("%d points past row %d, %d pixels differ from the rows moved, first at %v: %v, want %v",
			px, row, differ, first, got.RGBAAt(first.X, first.Y), want.RGBAAt(first.X, first.Y))
	}
}

func scrollLines(n int) string {
	var b strings.Builder
	for i := range n {
		fmt.Fprintf(&b, "\x1b[3%dm%d line\x1b[0m \x1b[4%dm 漢字 \x1b[0m \x1b[4m── █▄\x1b[0m\r\n", i%7+1, i, i%7+1)
	}
	return b.String()
}

// TestScrollBetweenRows checks everything that moves with the text at offsets
// between two rows (#6563).
func TestScrollBetweenRows(t *testing.T) {
	opaque := *DarkTheme()
	opaque.Selection, opaque.SelectionText = core.RGB(0x3355aa), core.RGB(0xffff00)
	recolored := opaque
	recolored.Selection = core.RGBA(0x3355aa, 0.5)
	theme := func(th *Theme) func(*View) {
		return func(v *View) { v.Theme, v.DarkTheme = th, th }
	}
	selectAll := func(s *scrollScene) {
		s.app.Post(func() { s.ref.SelectAll() })
		s.app.Settle()
	}
	for _, tc := range []struct {
		name   string
		cfg    func(*View)
		output string
		after  func(s *scrollScene)
	}{
		{name: "text"},
		{name: "selection", after: selectAll},
		{name: "opaque-selection", cfg: theme(&opaque), after: selectAll},
		{name: "inline-selection", cfg: func(v *View) { theme(&recolored)(v); v.Transparent = true }, after: selectAll},
		{name: "transparent", cfg: func(v *View) { v.Transparent = true }},
		{name: "matches", after: func(s *scrollScene) {
			s.term.Search("line")
			s.app.WaitUntil(5*time.Second, func() bool { st := s.term.SearchStatus(); return st.Total > 0 && !st.Searching })
			s.app.Settle()
		}},
		{name: "custom-matches", after: func(s *scrollScene) {
			if err := s.term.SearchWith("line", SearchOptions{CaseSensitive: true}); err != nil {
				s.t.Fatal(err)
			}
			s.app.WaitUntil(5*time.Second, func() bool { return s.term.SearchStatus().Total > 0 })
			s.app.Settle()
		}},
		// One image begins on every row a step brings in.
		{name: "images", output: strings.Repeat(kittyImage(7, ",a=T,c=2,r=1", redImage...)+"\r\n", 60)},
		{name: "tall-images", output: strings.Repeat(kittyImage(7, ",a=T,c=4,r=3", redImage...)+"\r\n", 40)},
	} {
		t.Run(tc.name, func(t *testing.T) {
			output := tc.output
			if output == "" {
				output = scrollLines(60)
			}
			s := newScrollScene(t, output, tc.cfg)
			if tc.after != nil {
				tc.after(s)
			}
			s.between(10, 1)
			s.between(10, 7)
			s.between(11, 15)
			// The screen's last row, with the cursor on it.
			s.between(s.end()-1, 5)
		})
	}
}

// TestScrollBetweenRowsEdges checks that the colors above and below the grid
// stay in place as the rows move, and those beside a row move with it.
func TestScrollBetweenRowsEdges(t *testing.T) {
	s := newScrollScene(t, "\x1b[41m"+strings.Repeat("\x1b[K\r\n", 60), func(v *View) {
		v.PaddingColor, v.Padding = PaddingExtendAlways, Padding{X: 10, Y: 10}
	})
	s.between(10, 7)
	s.between(s.end()-1, 7)
}

// TestScrollBetweenRowsCursor checks the cursor, and what an input method
// composes at it, on the row partly shown below the viewport.
func TestScrollBetweenRowsCursor(t *testing.T) {
	painted := 0
	s := newScrollScene(t, scrollLines(60)+"prompt", func(v *View) {
		v.AutoFocus = true
		v.CursorPainter = func(d *core.Drawing, c CursorPaint) time.Duration {
			painted++
			d.SetFillColor(core.RGB(0x00ff00)).FillRect(float32(c.Cell.Origin.X), float32(c.Cell.Origin.Y), 4, 4)
			return 0
		}
	})
	v := s.ref.v
	s.between(s.end()-1, 5)
	caret := v.caret.GetUntracked()
	if want := core.Points(v.padY + float32(v.rows)*v.cellH); caret.Origin.Y != want {
		t.Fatalf("the caret is at %v, want the row past the viewport's %v", caret.Origin.Y, want)
	}
	if painted == 0 {
		t.Fatal("the cursor's painter drew nothing")
	}
	s.app.Post(func() { v.composing.Set("ni") })
	s.app.Settle()
	s.between(s.end()-1, 5)
	found := false
	for _, c := range allTerminalCanvases(t, s.app) {
		for i := range c.Ops {
			if op := &c.Ops[i]; op.Kind == driver.DrawFillText && c.Drawing.OpText(op) == "ni" {
				found = true
			}
		}
	}
	if !found {
		t.Fatal("the composition is not drawn on the row past the viewport")
	}
	// The input method's caret, between the two letters: a bar as high as the row.
	s.app.Post(func() {
		v.sinkView().(core.Input).OnCompositionChange(core.Composition{Composing: true, Text: "ni", HasSelection: true, Selection: core.TextRange{Start: 1, End: 1}})
	})
	s.app.Settle()
	s.between(s.end()-1, 5)
	x, y := float32(v.caret.GetUntracked().Origin.X)+v.cellW, float32(caret.Origin.Y)
	found = false
	for _, c := range allTerminalCanvases(t, s.app) {
		for i := range c.Ops {
			op := &c.Ops[i]
			found = found || op.Kind == driver.DrawRect && max(op.X-x, x-op.X, op.Y-y, y-op.Y, op.W-max(1, v.cellW/8), op.H-v.cellH, v.cellH-op.H) < 0.01
		}
	}
	if !found {
		t.Fatal("the composition's caret is not drawn on the row past the viewport")
	}
}

// TestScrollRestsBetweenRows checks that the view stays between rows as the
// scroll left it, output below included, and that whole lines go to a row.
func TestScrollRestsBetweenRows(t *testing.T) {
	s := newScrollScene(t, scrollLines(60), nil)
	scrolls := func() int { return len(s.app.Find("id:term-scroll").Scrolls) }
	before := scrolls()
	s.to(10.25)
	s.feed("more\r\nand more\r\n")
	if scrolls() != before || s.top() != 10 || s.past() != 4 {
		t.Fatalf("after output at 10.25 the view is %v past row %d with %d scrolls of its own", s.past(), s.top(), scrolls()-before)
	}
	notch := func(lines int) func() {
		return func() {
			v := s.ref.v
			// A notch is three lines by default, in the unit of the platform.
			dy := core.Points(-float64(lines) / 3 * wheelNotch(core.Untracked(v.cx, v.cx.Env().OS)))
			if !v.wheel(core.WheelEvent{Delta: core.Point{Y: dy}}) {
				t.Errorf("a notch of %d lines at row %d was declined", lines, s.top())
			}
		}
	}
	for _, tc := range []struct {
		name string
		from float64
		do   func()
		want int
	}{
		{"notch down", 10.25, notch(3), 13},
		{"notch up", 10.25, notch(-3), 7},
		{"notch down from the nearer row below", 10.75, notch(3), 14},
		{"notch up from the nearer row below", 10.75, notch(-3), 8},
		{"notch up at the top", 0.25, notch(-3), 0},
		{"a line down", 10.75, func() { s.ref.ScrollLines(1) }, 12},
		{"a line up", 10.75, func() { s.ref.ScrollLines(-1) }, 10},
		{"a page up", 20.25, func() { s.ref.ScrollPages(-1) }, 20 - s.ref.v.rows},
		{"to the top", 0.5, func() { s.ref.ScrollToTop() }, 0},
		{"to the bottom", 0.5, func() { s.ref.ScrollToBottom() }, s.end()},
	} {
		s.to(tc.from)
		if s.past() == 0 {
			t.Fatalf("%s: the view is on a row at %v", tc.name, tc.from)
		}
		s.app.Post(tc.do)
		s.app.Settle()
		at := s.app.Find("id:term-scroll").Offset.Y
		if want := core.Points(float32(tc.want) * s.ref.v.cellH); s.top() != tc.want || s.past() != 0 || at != want {
			t.Errorf("%s from %v: row %d, %v past it, scrolled to %v; want row %d at %v", tc.name, tc.from, s.top(), s.past(), at, tc.want, want)
		}
	}
	// A selected match on the row partly shown comes whole into view.
	s.term.Search("30 line")
	s.app.WaitUntil(5*time.Second, func() bool { return s.term.SearchStatus().Total == 1 })
	s.to(30.75)
	s.app.Post(s.term.SearchNext)
	s.app.Settle()
	if s.top() != 30 || s.past() != 0 {
		t.Errorf("the selected match on row 30 shows from %v past row %d", s.past(), s.top())
	}
}

// TestScrollBetweenRowsHits checks that the cell under a point is the one drawn
// there, the row past the viewport included.
func TestScrollBetweenRowsHits(t *testing.T) {
	s := newScrollScene(t, strings.Repeat("http://a.example/x\r\n", 60), nil)
	v := s.ref.v
	s.to(10.25)
	at := func(y float32) core.Point {
		return core.Point{X: core.Points(v.padX + v.cellW/2), Y: core.Points(float64(y) + v.scrollY)}
	}
	bottom := v.padY + float32(v.rows)*v.cellH
	for _, tc := range []struct {
		y    float32
		want int
	}{{0, 0}, {v.padY + 1, 0}, {v.padY + 11, 0}, {v.padY + 13, 1}, {bottom - 5, v.rows - 1}, {bottom - 3, v.rows}, {bottom + 3, v.rows}} {
		if _, row, _, _ := v.cellAt(at(tc.y)); row != tc.want {
			t.Errorf("the point %v down is on row %d, want %d", tc.y, row, tc.want)
		}
	}
	s.app.Post(func() { v.mouseMove(core.MouseEvent{Position: at(bottom - 2)}) })
	s.app.Settle()
	if _, _, ok := v.link.cells(v.rows); !ok {
		t.Errorf("the link on the row past the viewport is not found: %+v", v.link)
	}
	// Without another event, the pointer is over the row before it now.
	s.to(10.05)
	if _, _, ok := v.link.cells(v.rows - 1); !ok {
		t.Errorf("the link under the still pointer is not the row's: %+v", v.link)
	}
	s.to(10.25)
	s.app.Post(func() {
		v.pressDown(core.PressEvent{Position: at(bottom - 2), Clicks: 2})
		v.pressUp(core.PressEvent{Position: at(bottom - 2)})
		v.pressDown(core.PressEvent{Position: at(bottom - 2), Clicks: 2})
		v.pressUp(core.PressEvent{Position: at(bottom - 2)})
	})
	s.app.Settle()
	if len(v.selSpans) != 1 || v.selSpans[0].y != v.rows {
		t.Errorf("a double press on the row past the viewport selected %+v", v.selSpans)
	}
}

// TestScrollAlternateScreen checks that the alternate screen has no place
// between rows.
func TestScrollAlternateScreen(t *testing.T) {
	s := newScrollScene(t, scrollLines(60), nil)
	s.to(10.25)
	s.feed("\x1b[?1049h\x1b[Hfull screen")
	if s.past() != 0 || s.ref.v.layer.hasNext {
		t.Fatalf("the alternate screen is %v past a row", s.past())
	}
	s.app.ScrollTo("id:term-scroll", core.Point{Y: -9})
	s.app.Settle()
	if s.past() != 0 {
		t.Fatalf("the alternate screen moved by %v", s.past())
	}
}

// TestScrollStretchesPastEdges checks that the rows follow a rubber band past
// the scrollback's ends, and output there does not take the band's place.
func TestScrollStretchesPastEdges(t *testing.T) {
	s := newScrollScene(t, scrollLines(60), nil)
	s.app.ScrollTo("id:term-scroll", core.Point{Y: -9})
	s.app.Settle()
	if s.top() != 0 || s.past() != -9 {
		t.Fatalf("9 points above the top the rows are at %v past row %d", s.past(), s.top())
	}
	end := s.end()
	s.app.ScrollTo("id:term-scroll", core.Point{Y: core.Points(float32(end)*s.ref.v.cellH + 9)})
	s.app.Settle()
	if s.top() != end || s.past() != 9 {
		t.Fatalf("9 points below the end %d the rows are at %v past row %d", end, s.past(), s.top())
	}
	s.feed("\x1b[3J")
	if s.past() != 0 || s.app.Find("id:term-scroll").Offset.Y != 0 {
		t.Fatalf("with the scrollback cleared the rows are at %v past the top", s.past())
	}
}

// TestScrollBetweenRowsNative checks on a screen that the rows move as one with
// what is on them, in whole pixels, and stay within the grid.
func TestScrollBetweenRowsNative(t *testing.T) {
	s := newScrollScene(t, "\x1b[?25l"+scrollLines(60), func(v *View) { v.HideIndicator = true })
	v := s.ref.v
	// ScrollTo of the app's is headless; the scroll view's own is reported
	// back by the platform, as a touchpad's scroll is.
	capture := func(rows float64) *image.NRGBA {
		y := core.Points(rows * float64(v.cellH))
		s.app.Post(func() { v.scrollRef.ScrollTo(core.Point{Y: y}, false) })
		for range 50 {
			s.app.Advance(100 * time.Millisecond)
			if math.Abs(float64(core.Points(s.top())*core.Points(v.cellH)+s.past()-y)) < 1 {
				break
			}
		}
		img := s.app.Capture()
		out := image.NewNRGBA(image.Rect(0, 0, img.Bounds().Dx(), img.Bounds().Dy()))
		draw.Draw(out, out.Rect, img, img.Bounds().Min, draw.Src)
		return out
	}
	s.app.Post(func() { s.ref.SelectAll() })
	s.app.Settle()
	here, next := capture(10), capture(11)
	scale := float64(here.Rect.Dx()) / float64(s.app.Find("id:term").Bounds().Size.Width)
	const past = 6
	got := capture(10 + past/float64(v.cellH))
	if s.top() != 10 || s.past() == 0 {
		t.Fatalf("the view is %v past row %d", s.past(), s.top())
	}
	if name := os.Getenv("NSGO_SCROLL_PNG"); name != "" {
		for suffix, img := range map[string]image.Image{"here": here, "next": next, "between": got} {
			f, err := os.Create(name + "-" + suffix + ".png")
			if err != nil {
				t.Fatal(err)
			}
			if err := png.Encode(f, img); err != nil {
				t.Fatal(err)
			}
			f.Close()
		}
	}
	// Leave out the pixels where the grid's edges and the rows meet, which a
	// fractional scale blends.
	moved := int(math.Round(float64(s.past()) * scale))
	y0, y1 := int(math.Ceil(float64(v.padY)*scale))+1, int(float64(v.padY+float32(v.rows)*v.cellH)*scale)-1
	step := int(math.Round(float64(v.cellH) * scale))
	differ, still, n := 0, 0, 0
	for y := y0; y < y1; y++ {
		for x := range here.Rect.Dx() {
			want := here.NRGBAAt(x, min(y+moved, here.Rect.Dy()-1))
			if y+moved >= y1 {
				if y+moved < y1+3 {
					continue
				}
				want = next.NRGBAAt(x, y+moved-step)
			}
			n++
			at := got.NRGBAAt(x, y)
			if far(at, want) {
				differ++
			}
			if far(at, here.NRGBAAt(x, y)) {
				still++
			}
		}
	}
	t.Logf("scale %v, %d pixels up: %d of %d pixels differ from the rows moved, %d from the rows before", scale, moved, differ, n, still)
	if differ > n/200 || still < n/50 {
		t.Errorf("%d of %d pixels differ from the rows moved up by %d, %d from the rows before", differ, n, moved, still)
	}
	for y := range here.Rect.Dy() {
		if y >= y0-3 && y < y1+3 {
			continue
		}
		for x := range here.Rect.Dx() {
			if far(got.NRGBAAt(x, y), here.NRGBAAt(x, y)) {
				t.Fatalf("the rows show outside the grid at %d,%d", x, y)
			}
		}
	}
}

// TestTouchpadRestsBetweenRows scrolls with a touchpad, the platform's own on a
// target: the rows come to rest where the fingers leave them.
func TestTouchpadRestsBetweenRows(t *testing.T) {
	s := newScrollScene(t, scrollLines(60), nil)
	end, ch := s.end(), core.Points(s.ref.v.cellH)
	s.app.TouchpadScroll("id:term", core.Point{}, core.Point{Y: 2*ch + 5})
	s.app.Advance(500 * time.Millisecond)
	// A platform's gesture may come a point short.
	y, at := s.app.Find("id:term-scroll").Offset.Y, core.Points(s.top())*ch+s.past()
	if s.top() != end-3 || s.past() == 0 || math.Abs(float64(at-y)) > 0.5 || math.Abs(float64(core.Points(end)*ch-2*ch-5-y)) > 1 {
		t.Fatalf("scrolled 2 rows and 5 points above the end %d to %v, the rows are at %v past row %d of %v points", end, y, s.past(), s.top(), ch)
	}
}

func far(a, b imagecolor.NRGBA) bool {
	d := func(a, b uint8) bool { return max(a, b)-min(a, b) > 24 }
	return d(a.R, b.R) || d(a.G, b.G) || d(a.B, b.B)
}
