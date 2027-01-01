//go:build android && nsgotest

package android

import (
	"fmt"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/nsgo-dev/nsgo/base/diff"
	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/nsgotest"
)

// diffPresses is a diff on the device whose lines take presses on their text, and what the app heard of them.
type diffPresses struct {
	*nsgotest.App
	mu    sync.Mutex
	lines []diff.Line
	text  string // the selection's
	y     core.Points
}

func openDiffPresses(t *testing.T, unified, selectable bool) *diffPresses {
	t.Helper()
	d := &diffPresses{}
	patch := "diff --git a/f b/f\n--- a/f\n+++ b/f\n@@ -11,42 +11,42 @@\n top line\n-" + strings.Repeat("old words ", 12) + "\n+" +
		strings.Repeat("new words ", 12) + "\n" + strings.Repeat(" same line\n", 40)
	d.App = nsgotest.Start(t, func(*core.Scope) core.Node {
		return core.View{Style: core.Style{Padding: core.All(20)}, Children: []core.Node{
			core.View{Selectable: selectable, OnTextSelection: func(s core.TextSelection) {
				d.mu.Lock()
				defer d.mu.Unlock()
				d.text = s.Text
			}, Children: []core.Node{diff.DiffView{Patch: func() string { return patch }, Unified: unified, SoftWrap: true, Selectable: selectable,
				OnLinePress: func(l diff.Line) {
					d.mu.Lock()
					defer d.mu.Unlock()
					d.lines = append(d.lines, l)
				},
				OnScroll: func(e core.ScrollEvent) {
					d.mu.Lock()
					defer d.mu.Unlock()
					d.y = e.Offset.Y
				},
				Style: core.Style{Width: core.Pt(300), Height: core.Pt(400)}}}}}}
	})
	d.WaitFor("label:/^12 new/", 10*time.Second)
	return d
}

// heard is the lines pressed since the last call, once a late press would have come.
func (d *diffPresses) heard() []diff.Line {
	time.Sleep(300 * time.Millisecond)
	d.Settle()
	d.mu.Lock()
	defer d.mu.Unlock()
	lines := d.lines
	d.lines = nil
	return lines
}

func (d *diffPresses) selected() string {
	d.mu.Lock()
	defer d.mu.Unlock()
	return d.text
}

// A tap anywhere on a line's text presses the line, on each line it wraps to, and a drag from the text scrolls.
func TestTouchRoutingToADiffsLines(t *testing.T) {
	for _, unified := range []bool{false, true} {
		t.Run(fmt.Sprintf("unified %v", unified), func(t *testing.T) {
			d := openDiffPresses(t, unified, false)
			for _, c := range []struct {
				label string
				line  diff.Line
			}{{"label:/^12 old/", diff.Line{File: "f", Side: diff.Old, Line: 11}}, {"label:/^12 new/", diff.Line{File: "f", Side: diff.New, Line: 11}}} {
				row := d.Find(c.label)
				var texts int
				for _, v := range row.Children {
					if v.Kind == nsgotest.KindText || len(v.Children) > 0 {
						texts++
					}
				}
				if texts < 2 {
					t.Fatalf("%s wraps to %d lines", c.label, texts)
				}
				h := row.Frame.Size.Height / core.Points(texts)
				for k := range 2 {
					d.PressAt(c.label, core.Point{X: 40, Y: h * (core.Points(k) + 0.5)})
					if got := d.heard(); !slices.Equal(got, []diff.Line{c.line}) {
						t.Errorf("a tap on visual line %d of %s pressed %+v, want %+v", k+1, c.label, got, c.line)
					}
				}
			}
			d.DragAt("label:/^12 new/", core.Point{X: 40, Y: 10}, core.Point{Y: -100})
			if got := d.heard(); len(got) != 0 {
				t.Errorf("a drag pressed %+v", got)
			}
			d.WaitUntil(5*time.Second, func() bool {
				d.mu.Lock()
				defer d.mu.Unlock()
				return d.y > 0
			})
		})
	}
}

// A long press on a selectable line's text selects a word and presses nothing. The tap after it clears the selection, as anywhere on Android, and the next presses its line.
func TestLongPressSelectsADiffsLine(t *testing.T) {
	d := openDiffPresses(t, true, true)
	at := core.Point{X: 12, Y: 10}
	d.LongPressAt("label:/^12 new/", at)
	d.WaitUntil(5*time.Second, func() bool { return d.selected() == "new" })
	if got := d.heard(); len(got) != 0 {
		t.Errorf("a long press pressed %+v", got)
	}
	d.PressAt("label:11 top line", at)
	d.WaitUntil(5*time.Second, func() bool { return d.selected() == "" })
	if got := d.heard(); len(got) != 0 {
		t.Errorf("the tap that clears the selection pressed %+v", got)
	}
	d.PressAt("label:11 top line", at)
	if got, want := d.heard(), []diff.Line{{File: "f", Side: diff.New, Line: 10}}; !slices.Equal(got, want) {
		t.Errorf("the next tap pressed %+v, want %+v", got, want)
	}
}
