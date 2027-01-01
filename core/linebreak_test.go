package core

import (
	"testing"

	"github.com/nsgo-dev/nsgo/internal/driver"
	"github.com/nsgo-dev/nsgo/internal/platform/linebreaktest"
)

func TestApproxTextEngineLineBreaks(t *testing.T) {
	linebreaktest.Check(t, ApproxTextEngine{}, Font{Size: 10})
}

func TestApproxTextEngineLineBreaksFillColumns(t *testing.T) {
	linebreaktest.CheckColumns(t, ApproxTextEngine{}, Font{Size: 10})
}

// TestLineBreakSetsTheNarrowestWidth sizes texts by their content in no room: the widest word where lines break at white space, the widest character where they break anywhere, 6 points each at size 10.
func TestLineBreakSetsTheNarrowestWidth(t *testing.T) {
	const command = "git status --short"
	text := func(id string, s Style, spans ...Span) Text {
		s.FontSize = 10
		return Text{TestID: id, Content: command, Spans: spans, Style: s}
	}
	h := newHost(t, Size{Width: 400, Height: 400}, func(cx *Scope) Node {
		return View{Style: Style{Width: Pt(1), AlignItems: AlignStart, LineBreak: LineBreakSpaces}, Children: []Node{
			text("inherited", Style{}),
			text("anywhere", Style{LineBreak: LineBreakAnywhere}),
			text("undone", Style{LineBreak: LineBreakAuto}),
			text("indented", Style{LineBreak: LineBreakAnywhere, TextIndent: 9}),
			// A span's own is ignored.
			text("span", Style{}, Span{Content: command, Style: Style{LineBreak: LineBreakAnywhere}}),
			View{Style: Style{Width: Pt(66)}, Children: []Node{text("column", Style{})}},
			Input{TestID: "input", Multiline: true},
		}}
	})
	h.commit()
	for _, c := range []struct {
		id            string
		width, height Points
	}{
		{"inherited", 42, 36}, // "--short"
		{"anywhere", 6, 16 * 12},
		{"undone", 36, 0}, // "status", as a hyphen may end a line
		{"indented", 15, 0},
		{"span", 42, 36},
		{"column", 66, 24},
	} {
		got := h.find(c.id).frame.Size
		if got.Width != c.width || c.height != 0 && got.Height != c.height {
			t.Errorf("%s: %v, want %v by %v", c.id, got, c.width, c.height)
		}
	}
	if b := h.find("input").input.config.Style.LineBreak; b != 0 {
		t.Errorf("an input takes the line break %d", b)
	}
	if b := h.find("undone").text.text.Style.LineBreak; b != 0 {
		t.Errorf("LineBreakAuto reaches the engine as %d, want 0", b)
	}
}

// TestApproxTextEngineBreaksAroundAttachments places an attachment in the word it touches.
func TestApproxTextEngineBreaksAroundAttachments(t *testing.T) {
	text := driver.AttributedText{Text: "aaa b\ufffc cc", Style: driver.TextStyle{Font: Font{Size: 10}, LineBreak: LineBreakSpaces},
		Attachments: []driver.TextAttachment{{Offset: 5, Size: Size{Width: 20, Height: 10}}}}
	lines, _, _ := linebreaktest.Lines(t, ApproxTextEngine{}, text, 45)
	if len(lines) != 2 || lines[0] != "aaa" || lines[1] != "b\ufffc cc" {
		t.Errorf("lines %q", lines)
	}
}
