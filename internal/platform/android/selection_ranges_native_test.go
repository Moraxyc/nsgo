//go:build android && nsgotest

package android

import (
	"fmt"
	"math"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/internal/driver"
	"github.com/nsgo-dev/nsgo/internal/testhost"
)

// rangeStage shows a selection area of texts, and what it last reported.
type rangeStage struct {
	t     *testing.T
	s     *testSurface
	scope *core.Scope
	area  core.Ref
	texts []*core.Ref

	mu    sync.Mutex
	last  core.TextSelection
	heard int
}

// rangeText is a text at y in the area, wide points wide. All fits the 320 by 640 points of CI's emulator.
type rangeText struct {
	content string
	y, wide core.Points
	style   core.Style
}

func openRangeStage(t *testing.T, around func(area core.View) core.Node, texts ...rangeText) *rangeStage {
	t.Helper()
	s := &rangeStage{t: t}
	area := core.View{Ref: &s.area, Style: at(10, 100, 300, 200), Selectable: true, OnTextSelection: func(e core.TextSelection) {
		s.mu.Lock()
		s.last = e
		s.heard++
		s.mu.Unlock()
	}}
	for _, text := range texts {
		ref := new(core.Ref)
		s.texts = append(s.texts, ref)
		style := text.style
		style.Position, style.Left, style.Top, style.Width, style.FontSize = core.Absolute, core.Pt(10), core.Pt(text.y), core.Pt(text.wide), 18
		area.Children = append(area.Children, core.Text{Ref: ref, Content: text.content, Style: style})
	}
	surface, err := testhost.Current().Open(func(cx *core.Scope) core.Node {
		s.scope = cx
		var shown core.Node = area
		if around != nil {
			shown = around(area)
		}
		return core.View{Style: core.Style{Width: core.Pct(100), Height: core.Pct(100)}, Children: []core.Node{shown}}
	}, testhost.Options{})
	if err != nil {
		t.Fatal(err)
	}
	s.s = surface.(*testSurface)
	time.Sleep(500 * time.Millisecond)
	s.s.Sync()
	return s
}

func (s *rangeStage) settle() core.TextSelection {
	time.Sleep(300 * time.Millisecond)
	s.s.Sync()
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.last
}

func (s *rangeStage) do(err error) {
	s.t.Helper()
	if err != nil {
		s.t.Fatal(err)
	}
}

// in is the point of the surface at the middle of a character of text i.
func (s *rangeStage) in(i, offset int) driver.Point {
	s.t.Helper()
	boxes := s.texts[i].TextRangeBoxes(offset, offset+1)
	if len(boxes) != 1 {
		s.t.Fatalf("text %d has the boxes %v for its character %d", i, boxes, offset)
	}
	o, b := frame(s.texts[i]).Origin, boxes[0]
	return driver.Point{X: o.X + b.Origin.X + b.Size.Width/2, Y: o.Y + b.Origin.Y + b.Size.Height/2}
}

// before is where the caret stands before a character of text i.
func (s *rangeStage) before(i, offset int) driver.Point {
	s.t.Helper()
	p := s.in(i, offset)
	p.X -= s.texts[i].TextRangeBoxes(offset, offset+1)[0].Size.Width/2 - 1
	return p
}

// hold presses the character long, selecting its word, and drags on to each of path.
func (s *rangeStage) hold(from driver.Point, path ...driver.Point) core.TextSelection {
	s.t.Helper()
	if len(path) == 0 {
		s.do(s.s.Press(from, 900*time.Millisecond, driver.Modifiers{}))
	} else {
		s.do(s.s.HeldDrag(append([]driver.Point{from}, path...), 900*time.Millisecond))
	}
	return s.settle()
}

// dragHandle drags the handle at the end of the selection, or its start, to a point.
func (s *rangeStage) dragHandle(start bool, to driver.Point) core.TextSelection {
	s.t.Helper()
	s.mu.Lock()
	ranges := s.last.Ranges
	s.mu.Unlock()
	if len(ranges) == 0 {
		s.t.Fatal("no handle without a selection")
	}
	r := ranges[len(ranges)-1]
	offset := r.End
	if start {
		r = ranges[0]
		offset = r.Start
	}
	caret, ok := r.Ref.TextCaretBox(offset, !start)
	if !ok {
		s.t.Fatal("no caret")
	}
	o := frame(r.Ref).Origin
	// The handle hangs below its caret, and the finger keeps its distance from the caret's middle.
	at := driver.Point{X: o.X + caret.Origin.X, Y: o.Y + caret.Origin.Y + caret.Size.Height + 8}
	to.Y += caret.Size.Height/2 + 8
	s.do(s.s.Drag([]driver.Point{at, {X: (at.X + to.X) / 2, Y: (at.Y + to.Y) / 2}, to}))
	return s.settle()
}

// check holds the last report to a text and to the ranges and the end the user moved, and its boxes to those core measures from the texts' layouts, as it does on the platforms that report no geometry.
func (s *rangeStage) check(got core.TextSelection, text, ranges string, atStart bool) {
	s.t.Helper()
	var said []string
	var lines core.Bounds
	origin := frame(&s.area).Origin
	place := func(ref *core.Ref, b core.Bounds) core.Bounds {
		o := frame(ref).Origin
		b.Origin.X += o.X - origin.X
		b.Origin.Y += o.Y - origin.Y
		return b
	}
	for _, r := range got.Ranges {
		for i, ref := range s.texts {
			if ref == r.Ref {
				said = append(said, fmt.Sprintf("%d:%d-%d", i, r.Start, r.End))
			}
		}
		for _, b := range r.Ref.TextRangeBoxes(r.Start, r.End) {
			if b = place(r.Ref, b); lines.Size == (core.Size{}) {
				lines = b
			} else {
				lines = union(lines, b)
			}
		}
	}
	if got.Text != text || strings.Join(said, " ") != ranges {
		s.t.Errorf("selected %q in %q, want %q in %q", got.Text, strings.Join(said, " "), text, ranges)
	}
	if len(got.Ranges) == 0 {
		if got.Ranges != nil || got.Bounds != (core.Bounds{}) || got.FocusBounds != (core.Bounds{}) || got.Markdown != "" || got.HTML != "" {
			s.t.Errorf("reported %+v, want nothing selected", got)
		}
		return
	}
	end := got.Ranges[len(got.Ranges)-1]
	offset := end.End
	if atStart {
		end = got.Ranges[0]
		offset = end.Start
	}
	focus, _ := end.Ref.TextCaretBox(offset, !atStart)
	focus = place(end.Ref, focus)
	if !near(got.Bounds, lines) {
		s.t.Errorf("%q is in %+v, want %+v", got.Text, got.Bounds, lines)
	}
	if !near(got.FocusBounds, focus) {
		s.t.Errorf("%q ends at %+v, want %+v", got.Text, got.FocusBounds, focus)
	}
	// The markup follows the ranges, not the whole texts.
	if plain := strings.ReplaceAll(strings.ReplaceAll(got.Markdown, "\n\n", "\n"), "\\", ""); plain != text {
		s.t.Errorf("%q has the Markdown %q", got.Text, got.Markdown)
	}
	for line := range strings.SplitSeq(text, "\n") {
		if !strings.Contains(got.HTML, line) {
			s.t.Errorf("%q has the HTML %q", got.Text, got.HTML)
		}
	}
}

// frame is where the text or area is in the surface, before transforms.
func frame(ref *core.Ref) core.Bounds {
	b, _ := ref.Bounds()
	return b
}

func near(a, b core.Bounds) bool {
	for _, d := range []core.Points{a.Origin.X - b.Origin.X, a.Origin.Y - b.Origin.Y, a.Size.Width - b.Size.Width, a.Size.Height - b.Size.Height} {
		if math.Abs(float64(d)) > 1 {
			return false
		}
	}
	return true
}

const wrapped = "One two three four five six seven eight nine ten eleven twelve"

func TestLongPressSelectionRangesOneLine(t *testing.T) {
	s := openRangeStage(t, nil, rangeText{content: "One two three", wide: 280})
	got := s.hold(s.in(0, 5))
	s.check(got, "two", "0:4-7", false)
	if whole := frame(s.texts[0]).Size.Width; got.Bounds.Size.Width > whole/4 {
		t.Errorf("a word is %v wide in a text of %v", got.Bounds.Size.Width, whole)
	}
}

func TestLongPressSelectionRangesSeveralLines(t *testing.T) {
	s := openRangeStage(t, nil, rangeText{content: wrapped, wide: 160})
	if n := len(s.texts[0].TextRangeBoxes(0, len(wrapped))); n < 3 {
		t.Fatalf("the text has %d lines", n)
	}
	last := strings.Index(wrapped, "ten")
	got := s.hold(s.in(0, 5), s.in(0, last-3), s.in(0, last+1))
	r := got.Ranges
	if len(r) != 1 || r[0].Start != 4 || r[0].End < last || r[0].End > last+3 {
		t.Fatalf("selected %+v", r)
	}
	s.check(got, wrapped[4:r[0].End], fmt.Sprintf("0:4-%d", r[0].End), false)
}

func TestLongPressSelectionRangesRightToLeft(t *testing.T) {
	hebrew := "אחת שתיים שלוש" // 3, 5 and 4 letters
	s := openRangeStage(t, nil, rangeText{content: hebrew, wide: 280, style: core.Style{TextAlign: core.TextAlignRight}}, rangeText{content: "abc אחת def", y: 60, wide: 280})
	got := s.hold(s.in(0, 6))
	s.check(got, "שתיים", "0:4-9", false)
	if got.FocusBounds.Origin.X > got.Bounds.Origin.X+1 {
		t.Errorf("a right-to-left word in %+v ends at %+v, not at its left", got.Bounds, got.FocusBounds)
	}
	s.tap()
	// The selection's end is within the Hebrew word of a left-to-right line, so its box has a gap in it.
	got = s.hold(s.in(1, 1), s.in(1, 5))
	if len(got.Ranges) != 1 || got.Ranges[0].End < 5 || got.Ranges[0].End > 6 {
		t.Fatalf("selected %+v", got.Ranges)
	}
	r := got.Ranges[0]
	s.check(got, string([]rune("abc אחת def")[:r.End]), fmt.Sprintf("1:0-%d", r.End), false)
}

// tap clears the selection with a touch beside the area.
func (s *rangeStage) tap() {
	s.t.Helper()
	s.do(s.s.Press(driver.Point{X: 180, Y: 500}, 0, driver.Modifiers{}))
	s.check(s.settle(), "", "", false)
}

// Two texts of one area, the same words in each, extended by both handles past each other.
func TestLongPressSelectionRangesHandlesAndTexts(t *testing.T) {
	s := openRangeStage(t, nil, rangeText{content: "One two three", wide: 280}, rangeText{content: "One two three", y: 60, wide: 280})
	s.check(s.hold(s.in(1, 5)), "two", "1:4-7", false)
	s.tap()
	s.check(s.hold(s.in(0, 5)), "two", "0:4-7", false)
	s.check(s.dragHandle(false, s.before(1, 4)), "two three\nOne ", "0:4-13 1:0-4", false)
	s.check(s.dragHandle(true, s.before(0, 8)), "three\nOne ", "0:8-13 1:0-4", true)
	// The start dragged past the end becomes it.
	s.check(s.dragHandle(true, s.before(1, 8)), "two ", "1:4-8", false)
	s.tap()
}

func TestLongPressSelectionRangesScrolled(t *testing.T) {
	var scroll core.Ref
	s := openRangeStage(t, func(area core.View) core.Node {
		area.Style = core.Style{Height: core.Pt(900)}
		return core.Scroll{Ref: &scroll, Style: at(0, 100, 320, 300), Children: []core.Node{core.View{Style: core.Style{Height: core.Pt(80)}}, area}}
	}, rangeText{content: "One two three", y: 100, wide: 280}, rangeText{content: wrapped, y: 160, wide: 160})
	s.do(s.s.Scroll(driver.Point{X: 180, Y: 250}, driver.Point{Y: 60}))
	s.settle()
	before := frame(s.texts[0]).Origin.Y
	got := s.hold(s.in(0, 5), s.in(1, 5))
	if len(got.Ranges) != 2 {
		t.Fatalf("selected %+v", got)
	}
	want := fmt.Sprintf("0:4-13 1:0-%d", got.Ranges[1].End)
	s.check(got, "two three\n"+wrapped[:got.Ranges[1].End], want, false)
	// In the area's own coordinates a scroll around it moves nothing, and reports nothing.
	s.mu.Lock()
	heard := s.heard
	s.mu.Unlock()
	s.scroll(&scroll, 40)
	if frame(s.texts[0]).Origin.Y == before {
		t.Fatal("the scroll did not move the text")
	}
	s.check(s.settle(), got.Text, want, false)
	s.mu.Lock()
	if s.heard != heard {
		t.Errorf("a scroll around the area reported %d times", s.heard-heard)
	}
	s.mu.Unlock()
	// The handles went along.
	s.check(s.dragHandle(true, s.before(0, 8)), got.Text[4:], "0:8-13"+want[6:], true)
}

// scroll has the app scroll by some points, as a finger's scroll clears a selection first.
func (s *rangeStage) scroll(ref *core.Ref, by core.Points) {
	s.scope.Post(func() { ref.ScrollBy(core.Point{Y: by}) })
	s.settle()
}

// A scroll inside the area moves the texts in it, and what is selected with them.
func TestLongPressSelectionRangesScrollInside(t *testing.T) {
	var scroll core.Ref
	s := openRangeStage(t, func(area core.View) core.Node {
		texts := area.Children
		area.Children = []core.Node{core.Scroll{Ref: &scroll, Style: core.Style{Height: core.Pt(200)}, Children: []core.Node{core.View{Style: core.Style{Height: core.Pt(900)}, Children: texts}}}}
		return area
	}, rangeText{content: "One two three", y: 120, wide: 280})
	got := s.hold(s.in(0, 5))
	s.check(got, "two", "0:4-7", false)
	s.scroll(&scroll, 50)
	moved := s.settle()
	if d := got.Bounds.Origin.Y - moved.Bounds.Origin.Y; d < 49 || d > 51 {
		t.Errorf("the scroll moved the selection from %+v to %+v", got.Bounds, moved.Bounds)
	}
	s.check(moved, "two", "0:4-7", false)
}

// A zoomed text's selection is as large in the area as it shows there.
func TestLongPressSelectionRangesInATransform(t *testing.T) {
	s := openRangeStage(t, func(area core.View) core.Node {
		style := at(70, 50, 160, 40)
		style.Transform = core.Transform{Scale: 2}
		area.Children = []core.Node{core.View{Style: style, Children: area.Children}}
		return area
	}, rangeText{content: "One two", wide: 150})
	// The middle of the scaled view stays where it is, 160, 170.
	plain := s.in(0, 1)
	got := s.hold(driver.Point{X: 160 + (plain.X-160)*2, Y: 170 + (plain.Y-170)*2})
	if len(got.Ranges) != 1 || got.Text != "One" {
		t.Fatalf("selected %+v", got)
	}
	word := s.texts[0].TextRangeBoxes(0, 3)[0]
	if w, h := got.Bounds.Size.Width/word.Size.Width, got.Bounds.Size.Height/word.Size.Height; math.Abs(float64(w-2)) > 0.05 || math.Abs(float64(h-2)) > 0.05 {
		t.Errorf("the word is %v in the area and %v in the text, want twice that", got.Bounds.Size, word.Size)
	}
	if end := got.Bounds.Origin.X + got.Bounds.Size.Width; math.Abs(float64(got.FocusBounds.Origin.X-end)) > 1 {
		t.Errorf("the word in %+v ends at %+v", got.Bounds, got.FocusBounds)
	}
}

// The app clears the selection as a tap does, and one a finger still drags.
func TestLongPressSelectionClearedByTheApp(t *testing.T) {
	s := openRangeStage(t, nil, rangeText{content: "One two three", wide: 280})
	clear := func() { s.scope.Post(s.scope.ClearTextSelection) }
	s.check(s.hold(s.in(0, 5)), "two", "0:4-7", false)
	clear()
	s.check(s.settle(), "", "", false)
	s.check(s.hold(s.in(0, 9)), "three", "0:8-13", false)
	s.tap()
	// Held on the word for as long as the app takes to clear it.
	done := make(chan error, 1)
	go func() { done <- s.s.Press(s.in(0, 5), 1500*time.Millisecond, driver.Modifiers{}) }()
	time.Sleep(time.Second)
	s.mu.Lock()
	held := s.last.Text
	s.mu.Unlock()
	clear()
	s.do(<-done)
	if held != "two" {
		t.Errorf("held %q, want the word", held)
	}
	s.check(s.settle(), "", "", false)
	s.check(s.hold(s.in(0, 1)), "One", "0:0-3", false)
}
