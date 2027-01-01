//go:build windows

package windows

import (
	"math"
	"slices"
	"strings"
	"testing"
	"unicode/utf16"

	"github.com/nsgo-dev/nsgo/internal/driver"
)

// TestParagraphStartsSkipBreaks checks that the indent goes on the first character of each paragraph, never on a break or an empty paragraph.
func TestParagraphStartsSkipBreaks(t *testing.T) {
	for _, tc := range []struct {
		text string
		want []uint32
	}{
		{"", nil},
		{"one", []uint32{0}},
		{"one\ntwo", []uint32{0, 4}},
		{"one\r\ntwo", []uint32{0, 5}},
		{"\n\nthree", []uint32{2}},
		{"😀\n甲", []uint32{0, 3}},
		{"a\u2029b", []uint32{0, 2}},
	} {
		if got := paragraphStarts(utf16.Encode([]rune(tc.text))); !slices.Equal(got, tc.want) {
			t.Errorf("paragraphStarts(%q) = %v, want %v", tc.text, got, tc.want)
		}
	}
}

// TestTextIndentsEachParagraph checks that DirectWrite lays the first line of each paragraph out past the indent, with its caret there, and that the measured width makes room for it.
func TestTextIndentsEachParagraph(t *testing.T) {
	w := &window{scale: 1}
	const indent = 24
	plain := driver.AttributedText{Text: "One\nTwo", Style: driver.TextStyle{Font: driver.Font{Family: "Segoe UI", Size: 16, Weight: 400}}}
	indented := plain
	indented.Style.Indent = indent
	measure := func(text *driver.AttributedText) driver.Size {
		p := w.Prepare(text)
		defer p.Release()
		return p.Measure(driver.Auto)
	}
	a, b := measure(&plain), measure(&indented)
	if math.Abs(float64(b.Width-a.Width-indent)) > 1 || a.Height != b.Height {
		t.Errorf("indented size %+v, want %+v widened by %d", b, a, indent)
	}
	p := w.Prepare(&indented)
	defer p.Release()
	l := p.Layout(b).(*textLayout)
	defer l.Release()
	for _, offset := range []int{0, 4} {
		r, ok := l.CaretRect(driver.Caret{Offset: offset})
		if !ok || math.Abs(float64(r.Origin.X-indent)) > 1 {
			t.Errorf("caret at %d = %+v (%t), want x %d", offset, r, ok, indent)
		}
	}
}

// TestTextIndentLeavesSpansAndPresses checks that the indent DirectWrite holds in a paragraph's first character's box stays out of its decorations, backgrounds and line bounds, and takes no press.
func TestTextIndentLeavesSpansAndPresses(t *testing.T) {
	w := &window{scale: 1}
	const indent = 24
	style := driver.TextStyle{Font: driver.Font{Family: "Segoe UI", Size: 16, Weight: 400}, Indent: indent}
	span := style
	span.Decoration = driver.TextDecorationUnderline
	text := driver.AttributedText{Text: "One\nTwo", Style: style, Spans: []driver.TextSpan{{Start: 0, End: 3, Style: span, Link: true, Background: driver.TextBackground{Color: 0xff0000ff}}, {Start: 3, End: 7, Style: style}}}
	p := w.Prepare(&text)
	defer p.Release()
	l := p.Layout(p.Measure(driver.Auto)).(*textLayout)
	defer l.Release()
	near := func(got float32) bool { return math.Abs(float64(got-indent)) <= 1 }
	if len(l.decorations) != 1 || !near(l.decorations[0].r.left) {
		t.Errorf("decorations %+v, want one from x %d", l.decorations, indent)
	}
	if len(l.backgrounds) != 1 || !near(l.backgrounds[0].r.left) {
		t.Errorf("backgrounds %+v, want one from x %d", l.backgrounds, indent)
	}
	lines := l.TextLines()
	for i, line := range lines {
		if !near(float32(line.Bounds.Origin.X)) {
			t.Errorf("line %d bounds %+v, want x %d", i, line.Bounds, indent)
		}
	}
	if len(lines) == 0 {
		t.Fatal("no lines")
	}
	y := float32(lines[0].Bounds.Origin.Y + lines[0].Bounds.Size.Height/2)
	if got := l.indexAt(indent/2, y); got != -1 {
		t.Errorf("press in the indent hits %d, want -1", got)
	}
	if got := l.indexAt(indent+2, y); got != 0 {
		t.Errorf("press past the indent hits %d, want 0", got)
	}
}

// TestTextIndentsParagraphsThatOpenWithATab holds a tab that opens a paragraph, and the text after it, to where they are past an indent narrower and wider than the tab stops, on every path that lays text out.
func TestTextIndentsParagraphsThatOpenWithATab(t *testing.T) {
	font := driver.Font{Family: "Segoe UI", Size: 16, Weight: 400}
	w := &window{scale: 1}
	stop := func() driver.Points {
		p := w.prepareAlone(&driver.AttributedText{Text: "\ta", Style: driver.TextStyle{Font: font}})
		defer p.Release()
		p.Measure(driver.Auto)
		return p.tab
	}()
	near := func(a, b driver.Points) bool { return math.Abs(float64(a-b)) < 0.6 }
	for name, edit := range map[string]func(*driver.AttributedText){
		"plain":        func(*driver.AttributedText) {},
		"by spaces":    func(a *driver.AttributedText) { a.Style.LineBreak = driver.LineBreakSpaces },
		"anywhere":     func(a *driver.AttributedText) { a.Style.LineBreak = driver.LineBreakAnywhere },
		"spacing":      func(a *driver.AttributedText) { a.Style.LetterSpacing = 1 },
		"justified":    func(a *driver.AttributedText) { a.Style.Align = driver.TextAlignJustify },
		"one line":     func(a *driver.AttributedText) { a.MaxLines = 1 },
		"line height":  func(a *driver.AttributedText) { a.Style.LineHeight = 40 },
		"Korean words": func(a *driver.AttributedText) { a.Style.Font.Language = "ko"; a.Text = "\t한국어 b\n\tc" },
		"right to left": func(a *driver.AttributedText) {
			a.Style.RTL = true
			a.Text = "\tאב\n\tג"
		},
	} {
		for _, stops := range []driver.Points{0.4, 1.3, 2.5} {
			text := driver.AttributedText{Text: "\tab cd\n\tef", Style: driver.TextStyle{Font: font}}
			edit(&text)
			tab := stop
			if text.Style.LetterSpacing > 0 {
				tab += 8 * text.Style.LetterSpacing
			}
			text.Style.Indent = tab * stops
			p := w.prepareAlone(&text)
			size := p.Measure(300)
			l := p.Layout(driver.Size{Width: 300, Height: size.Height}).(*textLayout)
			// Where a tab from the indent goes.
			want := tab * driver.Points(math.Floor(float64(stops))+1)
			lines := l.TextLines()
			for i, line := range lines {
				at := driver.UTF16Len(text.Text[:line.Start])
				boxes := l.RangeRects(at, at+1, nil)
				if len(boxes) != 1 {
					t.Fatalf("%s: the tab has boxes %+v", name, boxes)
				}
				left, right, edge := boxes[0].Origin.X, boxes[0].Origin.X+boxes[0].Size.Width, line.Bounds.Origin.X
				if text.Style.RTL {
					left, right, edge = 300-right, 300-left, 300-line.Bounds.Origin.X-line.Bounds.Size.Width
				}
				if !near(left, text.Style.Indent) || !near(right, want) || !near(edge, text.Style.Indent) {
					t.Errorf("%s, line %d: indented by %.1f the tab is from %.1f to %.1f and the line from %.1f, want the tab to end at %.1f", name, i, text.Style.Indent, left, right, edge, want)
				}
			}
			if n := map[bool]int{true: 1, false: 2}[text.MaxLines == 1]; len(lines) != n || lines[0].Start != 0 || n == 2 && lines[1].Start != strings.Index(text.Text, "\n")+1 {
				t.Errorf("%s: lines %+v", name, lines)
			}
			y := float32(lines[0].Bounds.Origin.Y + lines[0].Bounds.Size.Height/2)
			if !text.Style.RTL {
				if got := l.indexAt(float32(text.Style.Indent)/2, y); got != -1 {
					t.Errorf("%s: a press in the indent hits %d", name, got)
				}
				if got := l.indexAt(float32(want)-1, y); got != 0 {
					t.Errorf("%s: a press on the tab hits %d", name, got)
				}
				if got := l.indexAt(float32(want)+2, y); got != 1 {
					t.Errorf("%s: a press past the tab hits %d", name, got)
				}
			}
			l.Release()
			p.Release()
		}
	}
}
