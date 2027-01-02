//go:build windows

package windows

import (
	"fmt"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"
	"unsafe"

	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/internal/driver"
)

// inputEvents is what the inputs reported.
type inputEvents struct {
	mu  sync.Mutex
	all []string
}

func (l *inputEvents) add(format string, args ...any) {
	l.mu.Lock()
	l.all = append(l.all, fmt.Sprintf(format, args...))
	l.mu.Unlock()
}

func (l *inputEvents) take() string {
	time.Sleep(80 * time.Millisecond)
	l.mu.Lock()
	defer l.mu.Unlock()
	s := strings.Join(l.all, " ")
	l.all = nil
	return s
}

// inputField is the field of the input with TestID id.
func inputField(w *window, id string) *textInput {
	for _, v := range w.views {
		if v != nil && !v.deleted && v.field != nil && v.viewProps().TestID == id {
			return v.field
		}
	}
	return nil
}

// pressInput clicks x, y in the input with TestID id.
func pressInput(w *window, id string, x, y driver.Points) {
	b, _ := w.surfaceBounds(inputField(w, id).v)
	p := driver.Point{X: b.Origin.X + x, Y: b.Origin.Y + y}
	w.fieldDown(p, 1, false)
	w.fieldUp(p)
}

// openInputs opens a window with app's views down it.
func openInputs(t *testing.T, title string, height driver.Points, app func(cx *core.Scope) []core.Node) uintptr {
	t.Helper()
	if testing.Short() {
		t.Skip("opens a window")
	}
	return startApp(t, title, func(cx *core.Scope) core.Node {
		return core.View{Style: core.Style{FlexGrow: 1, Background: driver.RGB(0xffffff)}, Children: app(cx)}
	}, 340, height)
}

// The first click in a field puts the caret where it was pressed, not where the text goes once the field scrolls to its old caret.
func TestFirstClickInAFieldKeepsItsScroll(t *testing.T) {
	hwnd := openInputs(t, "nsgo-first-click", 160, func(cx *core.Scope) []core.Node {
		return []core.Node{
			core.Input{TestID: "lines", Multiline: true, DefaultValue: strings.Repeat("line\n", 30), Style: core.Style{FontSize: 16, Width: driver.Pt(300), Height: driver.Pt(60)}},
			core.Input{TestID: "long", DefaultValue: strings.Repeat("wide words ", 20) + "end", Style: core.Style{FontSize: 16, Width: driver.Pt(300), Height: driver.Pt(30)}},
		}
	})
	onMain(t, hwnd, func(w *window) {
		for _, f := range []struct {
			id   string
			x, y driver.Points
		}{{"lines", 5, 10}, {"long", 5, 15}} {
			in := inputField(w, f.id)
			before := in.re.rangeRects(0, 1)
			pressInput(w, f.id, f.x, f.y)
			s, _ := in.re.getSel()
			if len(before) == 1 && before[0].Origin.X >= 0 && before[0].Origin.Y > -5 && s > 4 {
				t.Errorf("%s: a click on the first characters put the caret at %d", f.id, s)
			}
		}
	})
}

// A click in the selection collapses it, which the field reports.
func TestClickInASelectionReportsTheCaret(t *testing.T) {
	l := &inputEvents{}
	hwnd := openInputs(t, "nsgo-collapse", 80, func(cx *core.Scope) []core.Node {
		return []core.Node{core.Input{TestID: "a", DefaultValue: "hello brave world", Style: core.Style{FontSize: 16, Width: driver.Pt(300), Height: driver.Pt(30)},
			OnSelectionChange: func(r core.TextRange) { l.add("sel(%d-%d)", r.Start, r.End) }}}
	})
	onMain(t, hwnd, func(w *window) { pressInput(w, "a", 60, 15); w.editKey('A', true, false, false) })
	l.take()
	onMain(t, hwnd, func(w *window) {
		pressInput(w, "a", 60, 15)
		if s, e := inputField(w, "a").re.getSel(); s != e {
			t.Errorf("the click left %d..%d selected", s, e)
		}
	})
	if got := l.take(); got != "sel(9-9)" {
		t.Errorf("reported %q, want sel(9-9)", got)
	}
}

// Page Up and Page Down move through a multiline field.
func TestPageKeysMoveThroughAMultilineField(t *testing.T) {
	hwnd := openInputs(t, "nsgo-page", 120, func(cx *core.Scope) []core.Node {
		return []core.Node{core.Input{TestID: "m", Multiline: true, DefaultValue: strings.Repeat("line\n", 30), Style: core.Style{FontSize: 16, Width: driver.Pt(300), Height: driver.Pt(60)}}}
	})
	onMain(t, hwnd, func(w *window) {
		in := inputField(w, "m")
		w.setFocus(in)
		in.selectRange(driver.TextRange{})
		before := in.scroll
		sendMessageW.Call(hwnd, uintptr(wmKeyDown), uintptr(0x22), 1)
		if s, _ := in.re.getSel(); s == 0 && in.scroll == before {
			t.Error("Page Down moved neither the caret nor the scroll")
		}
	})
}

// An input that takes the focus from the app or Tab clears a selection area's selection.
func TestFocusingAnInputClearsTheTextSelection(t *testing.T) {
	hwnd := openInputs(t, "nsgo-area", 100, func(cx *core.Scope) []core.Node {
		return []core.Node{
			core.Input{TestID: "a", Style: core.Style{FontSize: 16, Width: driver.Pt(300), Height: driver.Pt(30)}},
			core.View{Selectable: true,
				Children: []core.Node{core.Text{Content: "alpha beta", Style: core.Style{FontSize: 16}}}},
		}
	})
	for name, focus := range map[string]func(w *window){
		"Ref.Focus": func(w *window) { w.setFocus(inputField(w, "a")) },
		"Tab":       func(w *window) { w.tab(false) },
	} {
		onMain(t, hwnd, func(w *window) {
			w.setFocus(nil)
			w.selectPress(driver.Point{X: 10, Y: 40}, 2, false)
			w.selectUp()
			focus(w)
			if w.textSelection != nil && !w.textSelection.Model.IsEmpty() {
				t.Errorf("%s left %q selected", name, w.textSelection.Model.Text(w.textSelection))
			}
		})
	}
}

// The wheel reaches the empty line after a last line break, where the caret can stand.
func TestWheelReachesTheLastEmptyLine(t *testing.T) {
	for _, value := range []string{strings.Repeat("line\n", 20) + "last", strings.Repeat("line\n", 20)} {
		hwnd := openInputs(t, "nsgo-last-line", 120, func(cx *core.Scope) []core.Node {
			return []core.Node{core.Input{TestID: "lines", Multiline: true, DefaultValue: value, Style: core.Style{FontSize: 16, Width: driver.Pt(300), Height: driver.Pt(70)}}}
		})
		onMain(t, hwnd, func(w *window) {
			in := inputField(w, "lines")
			w.setFocus(in)
			w.editKey(vkEnd, true, false, false)
			caret, _, _ := in.re.vScrollMetrics()
			in.setScroll(0, true)
			for range 100 {
				in.scrollDelta(20)
			}
			wheel, _, _ := in.re.vScrollMetrics()
			if caret-wheel > 10 { // RichEdit shows the caret's line with whole lines above it
				t.Errorf("ends in %q: the wheel stops at %g, %g short of the caret's line", value[len(value)-1:], wheel, caret-wheel)
			}
		})
		postMessageW.Call(hwnd, wmClose, 0, 0)
		time.Sleep(300 * time.Millisecond)
	}
}

// Lines go on the clipboard as Windows apps read them, ended by CR LF, and come back as "\n".
func TestClipboardLinesAreWindowsLines(t *testing.T) {
	hwnd := openInputs(t, "nsgo-lines", 80, func(cx *core.Scope) []core.Node {
		return []core.Node{core.Input{TestID: "from", Multiline: true, DefaultValue: "a\nb", Style: core.Style{Width: driver.Pt(300), Height: driver.Pt(50)}}}
	})
	raw := func(w *window) string {
		if err := w.openClipboard(); err != nil {
			t.Fatalf("open clipboard: %v", err)
		}
		defer closeClipboard.Call()
		h, _, _ := getClipboardData.Call(cfUnicodeText)
		data := globalBytes(h)
		return syscall.UTF16ToString(unsafe.Slice((*uint16)(unsafe.Pointer(&data[0])), len(data)/2))
	}
	onMain(t, hwnd, func(w *window) {
		old := w.clipboard()
		defer w.setClipboard(old)
		w.setFocus(inputField(w, "from"))
		w.editKey('A', true, false, false)
		w.editKey('C', true, false, false)
		if got := raw(w); got != "a\r\nb" {
			t.Errorf("the field copied %q", got)
		}
		w.setClipboard("x\r\ny\nz")
		if got := raw(w); got != "x\r\ny\r\nz" {
			t.Errorf("the app's text went out as %q", got)
		}
		if got := w.clipboard(); got != "x\ny\nz" {
			t.Errorf("it came back as %q", got)
		}
		if err := w.writeClipboardText("p\nq", "<p>p</p><p>q</p>", false); err != nil {
			t.Fatalf("writing text with HTML: %v", err)
		}
		if got := raw(w); got != "p\r\nq" {
			t.Errorf("the text beside HTML went out as %q", got)
		}
		if got := w.clipboard(); got != "p\nq" {
			t.Errorf("the text beside HTML came back as %q", got)
		}
	})
}

// The menu key opens an input's menu at its caret, or at the edge its caret was scrolled past.
func TestInputMenuKeyOpensInTheField(t *testing.T) {
	var mu sync.Mutex
	var at []driver.Point
	hwnd := openInputs(t, "nsgo-menu-key", 120, func(cx *core.Scope) []core.Node {
		return []core.Node{core.Input{TestID: "lines", Multiline: true, DefaultValue: strings.Repeat("line\n", 30) + "end",
			Style:         core.Style{FontSize: 16, Width: driver.Pt(300), Height: driver.Pt(80)},
			OnContextMenu: func(e core.ContextMenuEvent) { mu.Lock(); at = append(at, e.PagePosition); mu.Unlock() }}}
	})
	key := func(prepare func(w *window, in *textInput)) (driver.Point, string) {
		t.Helper()
		var diag string
		onMain(t, hwnd, func(w *window) {
			in := inputField(w, "lines")
			prepare(w, in)
			sendMessage.Call(hwnd, wmContextMenu, hwnd, contextFromKey)
			if in.re != nil {
				s, e := in.re.getSel()
				pos, _, _ := in.re.vScrollMetrics()
				diag = fmt.Sprintf("sel=%d..%d scroll=%g caret=%+v inactive=%v", s, e, pos, in.re.caret, w.inactive)
			}
		})
		windows[hwnd].engine.Sync()
		mu.Lock()
		defer mu.Unlock()
		if len(at) == 0 {
			t.Fatal("no menu")
		}
		p := at[len(at)-1]
		at = nil
		return p, diag
	}
	if p, d := key(func(w *window, _ *textInput) { pressInput(w, "lines", 20, 30) }); p.X < 5 || p.X > 30 || p.Y < 25 || p.Y > 60 {
		t.Errorf("the caret on the second line: the menu is at %v (%s)", p, d)
	}
	// As before the first paint, which the key can come ahead of.
	if p, d := key(func(_ *window, in *textInput) { in.world, in.drawn = matrix{}, false }); p.X < 5 || p.X > 30 || p.Y < 25 || p.Y > 60 {
		t.Errorf("the field not drawn yet: the menu is at %v, want it at the caret on the second line (%s)", p, d)
	}
	for _, tc := range []struct {
		name     string
		inactive bool
	}{
		{"active", false},
		{"inactive", true},
		{"active again", false},
	} {
		if p, d := key(func(w *window, in *textInput) {
			if tc.inactive != w.inactive {
				w.windowFocus(!tc.inactive)
			}
			w.editKey(vkEnd, true, false, false)
			in.setScroll(0, true)
		}); p.X < 0 || p.X > 300 || p.Y < 60 || p.Y > 80 {
			t.Errorf("%s, the caret scrolled out below: the menu is at %v, want the field's bottom edge (%s)", tc.name, p, d)
		}
		if p, d := key(func(w *window, in *textInput) {
			pressInput(w, "lines", 5, 5)
			in.setScroll(1e5, true)
		}); p.X < 0 || p.X > 300 || p.Y < 0 || p.Y > 10 {
			t.Errorf("%s, the caret scrolled out above: the menu is at %v, want the field's top edge (%s)", tc.name, p, d)
		}
	}
}

// A window whose scale changes, as on its way to another monitor, scales an input's text as any other: Direct2D draws RichEdit's at the scale the process started with.
func TestInputTextFollowsTheWindowsScale(t *testing.T) {
	const line = "wide illicit words"
	hwnd := openInputs(t, "nsgo-rescale", 200, func(cx *core.Scope) []core.Node {
		return []core.Node{
			core.Input{DefaultValue: line, Style: core.Style{FontSize: 15, Width: driver.Pt(300), Height: driver.Pt(30)}},
			core.Input{Multiline: true, DefaultValue: line, Style: core.Style{FontSize: 15, Width: driver.Pt(300), Height: driver.Pt(30)}},
			core.Text{Content: line, Style: core.Style{FontSize: 15}},
		}
	})
	check := func(dpi int) {
		t.Helper()
		pix, wd, ht, ok := clientPixels(hwnd)
		if !ok {
			t.Fatal("no pixels")
		}
		var ends [3]int
		for y := range int(ht) {
			row := y * 96 / dpi / 30
			if row > 2 {
				break
			}
			for x := range int(wd) {
				if pix[(y*int(wd)+x)*4+1] < 128 {
					ends[row] = max(ends[row], x)
				}
			}
		}
		for i, what := range []string{"one line", "several lines"} {
			if d := float64(ends[i]) / float64(ends[2]); d < 0.95 || d > 1.05 {
				t.Errorf("at %d DPI an input of %s ends at %d, the same text at %d", dpi, what, ends[i], ends[2])
			}
		}
	}
	first, _, _ := getDpiForWindow.Call(hwnd)
	check(int(first))
	for _, dpi := range []int{144, 192, int(first)} {
		onMain(t, hwnd, func(w *window) {
			var r rect
			getWindowRect.Call(hwnd, uintptr(unsafe.Pointer(&r)))
			r.Right, r.Bottom = r.Left+int32(400*dpi/96), r.Top+int32(260*dpi/96)
			sendMessage.Call(hwnd, wmDPIChanged, uintptr(dpi|dpi<<16), uintptr(unsafe.Pointer(&r)))
			w.redrawAll()
		})
		time.Sleep(300 * time.Millisecond)
		check(dpi)
	}
}
