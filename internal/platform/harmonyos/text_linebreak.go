package harmonyos

import (
	"slices"
	"strings"

	"github.com/nsgo-dev/nsgo/internal/driver"
)

// ArkUI's Text has no setting for the lines a line break asks for: its
// word breaks keep a full stop off a line's start and break inside Chinese
// words. So the copy of the text it measures and draws, which nobody can
// select, ends each line with a newline, and a screen reader is given the
// app's own text (mounter.speak).

// lineEdit is the white space a line hangs, from byte start to end of the text, empty where the line ends inside a word. A newline stands for it in the text drawn.
type lineEdit struct{ start, end int }

// lineEdits returns where text's lines end in width when its style chooses that, up to the last line a limit leaves, which ArkUI cuts. Nothing ends the others: a text with none breaks as ArkUI breaks it, as does an indented one, whose every line the newline would indent.
func lineEdits(text string, style driver.TextStyle, maxLines int, width driver.Points, raw rawMeasurer) []lineEdit {
	if style.LineBreak == 0 || style.Indent > 0 || maxLines == 1 || width.IsAuto() || width <= 0 || text == "" {
		return nil
	}
	own := func(s string) driver.Points { return raw(drawnText(s), style, driver.Auto).Width }
	width += 0.01
	if own(text) <= width {
		return nil
	}
	// Asking the host takes milliseconds. Its characters' widths, asked
	// once each, say what fits but near the width, where the piece itself
	// is measured, kerning and all.
	sums := make([]driver.Points, len(text)+1)
	at := 0
	for _, end := range driver.ClusterEnds(text) {
		s := text[at:end]
		var w driver.Points
		switch {
		case s == "\n" || s == "\r" || s == "\r\n":
		case strings.TrimSpace(s) == "":
			w = own("0"+s+"0") - own("00") // alone, it may be trimmed
		default:
			w = own(s)
		}
		for i := at; i < end; i++ {
			sums[i+1] = sums[at] + w
		}
		at = end
	}
	lines := driver.WrapLines(style.LineBreak, text, func(start, end int, _ bool) bool {
		w := sums[end] - sums[start]
		if w < width*0.9 || w > width*1.1 {
			return w < width
		}
		return own(text[start:end]) <= width
	})
	if maxLines > 0 && len(lines) > maxLines {
		lines = lines[:maxLines]
	}
	var edits []lineEdit
	for _, l := range lines[:len(lines)-1] {
		if !l.Hard {
			edits = append(edits, lineEdit{l.Content, l.End})
		}
	}
	return edits
}

// brokenText is text with a newline for each edit.
func brokenText(text string, edits []lineEdit) string {
	if len(edits) == 0 {
		return text
	}
	var b strings.Builder
	at := 0
	for _, e := range edits {
		b.WriteString(text[at:e.start])
		b.WriteByte('\n')
		at = e.end
	}
	b.WriteString(text[at:])
	return b.String()
}

// brokenOffset is where byte at of a text is in its brokenText.
func brokenOffset(at int, edits []lineEdit) int {
	shift := 0
	for _, e := range edits {
		if at < e.end {
			at = min(at, e.start)
			break
		}
		shift += 1 - (e.end - e.start)
	}
	return at + shift
}

// brokenContent is t as it is drawn, with a newline for each edit in its text and its spans' ranges moved along.
func brokenContent(t *driver.TextContent, edits []lineEdit) *driver.TextContent {
	if len(edits) == 0 {
		return t
	}
	drawn := *t
	drawn.Text = brokenText(t.Text, edits)
	drawn.Spans = slices.Clone(t.Spans)
	for i := range drawn.Spans {
		sp := &drawn.Spans[i]
		sp.Start, sp.End = brokenOffset(sp.Start, edits), brokenOffset(sp.End, edits)
	}
	return &drawn
}
