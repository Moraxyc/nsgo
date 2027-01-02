//go:build linux && !android

package linux

import (
	"strings"
	"testing"
	"time"

	"github.com/nsgo-dev/nsgo/base/diff"
	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/internal/driver"
)

// A diff whose lines take presses on their text still selects it: a click presses its line, and a drag or a double click selects.
func TestDiffLinePressAndSelection(t *testing.T) {
	if testing.Short() {
		t.Skip("opens a window")
	}
	title := "nsgo-diff-press"
	w := startTestWindow(t, func(cx *core.Scope) core.Node {
		lines := core.NewSignal(cx, "")
		cx.Effect(func() { cx.SetTitle(title + "|" + lines.Get()) })
		return diff.DiffView{Unified: true, Selectable: true, NoHighlighting: true,
			OldValue:    func() string { return "" },
			NewValue:    func() string { return "alpha beta gamma\ndelta epsilon zeta\n" },
			OnLinePress: func(l diff.Line) { lines.Update(func(s string) string { return s + string(rune('0'+l.Line)) }) },
			Style:       core.Style{Width: core.Pt(320), Height: core.Pt(200)}}
	}, Options{Title: title, Width: 320, Height: 200})
	waitForTitle(t, w, title+"|")
	var first, second driver.Bounds
	deadline := time.Now().Add(5 * time.Second)
	for second.Size.Width == 0 && time.Now().Before(deadline) {
		w.onLoop(t, func() {
			for _, v := range w.views {
				if v == nil || v.kind != driver.KindText {
					continue
				}
				switch b, _ := w.surfaceBounds(v); {
				case strings.HasPrefix(v.plain, "alpha"):
					first = b
				case strings.HasPrefix(v.plain, "delta"):
					second = b
				}
			}
		})
		time.Sleep(10 * time.Millisecond)
	}
	if second.Size.Width == 0 {
		t.Fatal("the lines did not mount")
	}
	in := func(b driver.Bounds, x driver.Points) driver.Point {
		return driver.Point{X: b.Origin.X + x, Y: b.Origin.Y + b.Size.Height/2}
	}
	click := func(at driver.Point, clicks int) {
		w.pointerDown(at, 1, 0, 0, clicks)
		w.pointerUp(at)
	}
	selected := func() string {
		if w.selecting == nil {
			return ""
		}
		return w.selecting.Model.Text(w.selecting)
	}
	w.onLoop(t, func() { click(in(first, 20), 1) })
	waitForTitle(t, w, title+"|0")
	w.onLoop(t, func() {
		from, to := in(first, 1), in(second, 60)
		w.pointerDown(from, 1, 0, 0, 1)
		dragUpdateCallback(0, float64(to.X-from.X), float64(to.Y-from.Y), w.handle)
		w.pointerUp(to)
		if got := selected(); !strings.HasPrefix(got, "alpha beta gamma\ndelta") {
			t.Errorf("a drag over the text selected %q", got)
		}
		click(in(first, 10), 2)
		if got := selected(); got != "alpha" {
			t.Errorf("a double click selected %q", got)
		}
		click(in(second, 10), 1)
	})
	// A press the drag or the double click made would show between.
	waitForTitle(t, w, title+"|01")
}
