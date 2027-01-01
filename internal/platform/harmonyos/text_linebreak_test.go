package harmonyos

import (
	"strings"
	"testing"

	"github.com/nsgo-dev/nsgo/internal/driver"
	"github.com/nsgo-dev/nsgo/internal/platform/linebreaktest"
)

// brokenEngine measures as textEngine does, with a host whose characters are 8 points wide but those that take no room.
type brokenEngine struct{ asked *int }

func (e brokenEngine) raw(text string, _ driver.TextStyle, width driver.Points) driver.Size {
	*e.asked++
	var size driver.Size
	for _, p := range splitParagraphs(text) {
		w := driver.Points(0)
		for _, r := range p {
			if r != '\u0301' && r != '\u200d' && r != '\u2060' {
				w += 8
			}
		}
		lines := driver.Points(1)
		if !width.IsAuto() && width > 0 && w > width+0.01 {
			each := max(int(width/8), 1) // characters to a line
			lines, w = driver.Points((int(w/8)+each-1)/each), width
		}
		size.Width = max(size.Width, w)
		size.Height += 20 * lines
	}
	return size
}

func (e brokenEngine) Prepare(t *driver.AttributedText) driver.PreparedText {
	return brokenPrepared{e, t}
}

type brokenPrepared struct {
	e brokenEngine
	t *driver.AttributedText
}

func (p brokenPrepared) edits(width driver.Points) []lineEdit {
	return lineEdits(p.t.Text, p.t.Style, p.t.MaxLines, width, p.e.raw)
}

func (p brokenPrepared) Measure(width driver.Points) driver.Size {
	return measureLimited(drawnText(brokenText(p.t.Text, p.edits(width))), p.t.Style, p.t.MaxLines, p.t.Ellipsize, width, p.e.raw)
}

func (p brokenPrepared) Layout(size driver.Size) driver.TextLayout {
	return brokenLayout{text: p.t.Text, edits: p.edits(size.Width), maxLines: p.t.MaxLines}
}

func (p brokenPrepared) Release() {}

type brokenLayout struct {
	text     string
	edits    []lineEdit
	maxLines int
}

func (brokenLayout) Retain()  {}
func (brokenLayout) Release() {}

func (l brokenLayout) TextLines() []driver.TextLine {
	var out []driver.TextLine
	start, edits := 0, l.edits
	for i := range len(l.text) + 1 {
		if len(edits) > 0 && edits[0].end == i {
			out = append(out, driver.TextLine{Start: start, End: i})
			start, edits = i, edits[1:]
		}
		if i == len(l.text) || l.text[i] == '\n' {
			out = append(out, driver.TextLine{Start: start, End: i})
			start = i + 1
		}
	}
	if l.maxLines > 0 {
		out = out[:min(len(out), l.maxLines)]
	}
	return out
}

func TestLineBreaks(t *testing.T) {
	// Attachments are not drawn here yet, and take no room (#811).
	linebreaktest.Check(t, brokenEngine{new(int)}, driver.Font{Size: 14}, "attachment", "padding before a span", "padding after a span")
}

func TestLineBreaksFillColumns(t *testing.T) {
	// ArkUI breaks indented texts itself (#6949).
	linebreaktest.CheckColumns(t, brokenEngine{new(int)}, driver.Font{Size: 14}, "indented")
}

// TestLineBreaksAskTheHostSeldom keeps a long text from asking the host for each piece of it.
func TestLineBreaksAskTheHostSeldom(t *testing.T) {
	asked := 0
	seen := map[string]driver.Size{}
	raw := func(text string, style driver.TextStyle, width driver.Points) driver.Size {
		if s, ok := seen[text]; ok {
			return s
		}
		s := brokenEngine{&asked}.raw(text, style, width)
		seen[text] = s
		return s
	}
	text := strings.Repeat("the quick brown fox ", 50)
	edits := lineEdits(text, driver.TextStyle{LineBreak: driver.LineBreakSpaces}, 0, 200, raw)
	if len(edits) < 30 || asked > 2*len(edits) {
		t.Errorf("%d lines took %d measurements", len(edits)+1, asked)
	}
}

func TestBrokenContentMovesSpans(t *testing.T) {
	content := &driver.TextContent{Text: "one  two three", Spans: []driver.TextSpan{{Start: 0, End: 4}, {Start: 4, End: 8}, {Start: 9, End: 14}}}
	drawn := brokenContent(content, []lineEdit{{3, 5}, {8, 9}, {11, 11}})
	if drawn.Text != "one\ntwo\nth\nree" {
		t.Fatalf("drawn %q", drawn.Text)
	}
	for i, want := range []string{"one", "\ntwo", "th\nree"} {
		if sp := drawn.Spans[i]; drawn.Text[sp.Start:sp.End] != want {
			t.Errorf("span %d is %q, want %q", i, drawn.Text[sp.Start:sp.End], want)
		}
	}
	if content.Spans[1].End != 8 {
		t.Error("the app's spans moved")
	}
}
