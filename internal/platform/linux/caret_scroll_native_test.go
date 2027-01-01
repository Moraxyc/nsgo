//go:build linux && !android

package linux

import (
	"fmt"
	"math"
	"strings"
	"testing"
	"time"

	"github.com/nsgo-dev/nsgo/core"
)

// TestInputCommandsRevealCaret exercises #5940 through the public Ref commands
// on GTK, including an unfocused field whose viewport must stay put.
func TestInputCommandsRevealCaret(t *testing.T) {
	const title = "nsgo-input-caret-scroll"
	var ref core.Ref
	var root *core.Scope
	w := startTestWindow(t, func(cx *core.Scope) core.Node {
		root = cx
		cx.SetTitle(title)
		return core.Input{Ref: &ref, Multiline: true, DefaultValue: strings.Repeat("line\n", 60),
			Style: core.Style{Width: core.Pt(300), Height: core.Pt(60)}}
	}, Options{Title: title, Width: 300, Height: 60})
	waitForTitle(t, w, title)
	waitSurfaceMapped(t, w)
	var v *view
	w.onLoop(t, func() {
		for _, entry := range w.entries {
			if entry.textView != 0 {
				v = entry
			}
		}
	})
	if v == nil {
		t.Fatal("multiline input did not mount")
	}
	stepID := 0
	step := func(fn func()) {
		t.Helper()
		stepID++
		nextTitle := fmt.Sprintf("%s|%d", title, stepID)
		root.Post(func() { fn(); root.SetTitle(nextTitle) })
		waitForTitle(t, w, nextTitle)
	}
	offset := func() float64 {
		var y float64
		w.onLoop(t, func() { y = gtkAdjustmentGetValue(v.vadj) })
		return y
	}
	waitScroll := func(focused bool) {
		t.Helper()
		last, stable := offset(), time.Now()
		waitFrameCondition(t, "caret scrolling to settle", func() bool {
			var visible bool
			w.onLoop(t, func() {
				var strong, weak gdkRectangle
				gtkTextViewGetCursorLocations(v.textView, 0, &strong, &weak)
				y := gtkAdjustmentGetValue(v.vadj)
				if math.Abs(y-last) > 0.1 {
					last, stable = y, time.Now()
				}
				visible = y > 0 && float64(strong.y) >= y-1 && float64(strong.y+strong.h) <= y+gtkAdjustmentGetPageSize(v.vadj)+1
			})
			return (!focused || visible) && time.Since(stable) >= 100*time.Millisecond
		})
		if !focused {
			if got := offset(); got != 0 {
				t.Errorf("unfocused input scrolled to %v", got)
			}
		}
	}
	for _, focused := range []bool{false, true} {
		t.Run(fmt.Sprintf("focused=%v", focused), func(t *testing.T) {
			step(func() {
				if focused {
					ref.Focus()
				} else {
					ref.Blur()
				}
				ref.ScrollTo(core.Point{}, false)
			})
			w.onLoop(t, func() {
				if got := w.focus == v; got != focused {
					t.Errorf("input focused = %v, want %v", got, focused)
				}
			})
			step(func() { ref.SetSelection(300, 300) })
			waitScroll(focused)
			before := offset()
			step(func() { ref.SetSelection(300, 300) })
			time.Sleep(100 * time.Millisecond)
			if got := offset(); math.Abs(got-before) > 1 {
				t.Errorf("selection already in view scrolled from %v to %v", before, got)
			}
			step(func() { ref.ScrollTo(core.Point{}, false) })
			step(func() { ref.InsertText("X") })
			waitScroll(focused)
			w.onLoop(t, func() {
				if start, end := w.selection(v); start != 301 || end != 301 {
					t.Errorf("InsertText selection = %d..%d, want 301..301", start, end)
				}
			})
			step(func() { ref.SetSelection(0, 0) })
			waitFrameCondition(t, "caret at the start", func() bool { return offset() == 0 })
		})
	}
}
