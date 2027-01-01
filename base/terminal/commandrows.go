package terminal

import (
	"slices"

	"github.com/nsgo-dev/nsgo/base/terminal/internal/vt"
	"github.com/nsgo-dev/nsgo/core"
)

// maxCommandRows bounds the rows of a command, for the shells that do not
// report where its output starts (OSC 133;C).
const maxCommandRows = 1024

// CommandRow is a row of a block's prompt and command.
type CommandRow struct {
	// Spans are the row's text in order, a span for each style. Cells
	// nothing was drawn in are in none.
	Spans []CommandSpan
	// Wrapped is set when the line goes on in the next row, for want of
	// columns; otherwise it ends here.
	Wrapped bool
}

// CommandSpan is text of one style in a row.
type CommandSpan struct {
	Text  string // a space for a cell that only has a background
	Col   int    // the first column, from 0
	Cols  int    // how many columns it takes, two for a wide character
	Style CellStyle
}

// CellStyle is how a program styled a cell's text, before a theme.
type CellStyle struct {
	Foreground, Background CellColor
	// UnderlineColor is the text's color when it is the default.
	UnderlineColor CellColor
	Bold, Faint    bool
	Italic, Blink  bool
	Inverse        bool // the foreground and background are swapped
	Invisible      bool // concealed (SGR 8)
	Strikethrough  bool
	Overline       bool
	Underline      UnderlineStyle
}

// CellColor is a color as a program chose it.
type CellColor struct {
	Source ColorSource
	Index  uint8      // of a PaletteColor
	RGB    core.Color // of an RGBColor
}

// ColorSource is where a cell's color comes from.
type ColorSource uint8

const (
	DefaultColor ColorSource = iota // the theme's foreground or background
	PaletteColor                    // one of the palette's 256
	RGBColor
)

// UnderlineStyle is the line under a cell's text.
type UnderlineStyle uint8

const (
	UnderlineNone UnderlineStyle = iota
	UnderlineSingle
	UnderlineDouble
	UnderlineCurly
	UnderlineDotted
	UnderlineDashed
)

// CommandRows returns the rows of a block's prompt and command as they are on
// the screen or in the scrollback, from the one the prompt starts on. They are
// a snapshot, which does not change with the terminal, and leave out what the
// view draws over them, such as the selection and the cursor. Text a program
// concealed (SGR 8) is there, with Invisible set.
//
// It reports false when the terminal no longer has the block or shows the
// alternate screen, and no rows when nothing marked as prompt or input is left
// in it. A shell that does not report where output starts (OSC 133;C) has it
// marked as input, so it is there too, up to 1,024 rows.
func (t *Terminal) CommandRows(id CommandID) ([]CommandRow, bool) {
	t.mu.Lock()
	defer t.mu.Unlock()
	first, block := -1, (*commandBlock)(nil)
	if id != 0 {
		t.commandBlocks(func(b *commandBlock, row int) bool {
			if b.primary && b.mark.ID == id {
				first, block = row, b
			}
			return first < 0
		})
	}
	if first < 0 {
		return nil, false
	}
	// A reflow may have joined the next block's row to its last.
	nextCol, next := 0, -1
	if i := slices.Index(t.marks.blocks, block); i >= 0 && i+1 < len(t.marks.blocks) {
		if x, y, ok := t.term.TrackedCell(t.marks.blocks[i+1].ref); ok && x > 0 {
			nextCol, next = x, y
		}
	}
	var rows []CommandRow
	var row vt.GridRow
	var drawn bool
	for y := first; y < first+maxCommandRows && t.term.ReadScreenRow(y, &row); y++ {
		if y > first && row.RowPrompt() != vt.PromptContinuation {
			break
		}
		end := len(row.RowCells())
		if y == next {
			end = nextCol
		}
		r := CommandRow{Spans: commandSpans(&row, end), Wrapped: row.Wraps() && y != next}
		drawn = drawn || len(r.Spans) > 0
		rows = append(rows, r)
		if y == next {
			break
		}
	}
	if !drawn {
		return nil, true
	}
	return rows, true
}

// commandSpans returns the prompt and input of a row before column limit,
// and the backgrounds filled beside them. Output that starts on
// the row is left out.
func commandSpans(row *vt.GridRow, limit int) []CommandSpan {
	var spans []CommandSpan
	var text []rune
	end := func() {
		if len(text) > 0 {
			spans[len(spans)-1].Text = string(text)
			text = text[:0]
		}
	}
	for x, c := range row.RowCells()[:limit] {
		if c.Wide == vt.SpacerTail || c.Wide == vt.SpacerHead {
			continue
		}
		style := cellStyle(row.CellStyle(x))
		switch {
		case c.HasBackground && c.Palette:
			style.Background = CellColor{Source: PaletteColor, Index: c.Background.R}
		case c.HasBackground:
			style.Background = CellColor{Source: RGBColor, RGB: color(c.Background)}
		}
		if c.Codepoint == 0 && style.Background == (CellColor{}) || c.Codepoint != 0 && c.Semantic == vt.SemanticOutput {
			continue
		}
		cols := 1
		if c.Wide == vt.WideChar {
			cols = 2
		}
		if n := len(spans); n == 0 || spans[n-1].Style != style || spans[n-1].Col+spans[n-1].Cols != x {
			end()
			spans = append(spans, CommandSpan{Col: x, Style: style})
		}
		spans[len(spans)-1].Cols += cols
		if c.Codepoint == 0 {
			text = append(text, ' ')
		} else {
			text = row.CellGraphemes(x, text)
		}
	}
	end()
	return spans
}

func cellStyle(s vt.Style) CellStyle {
	source := func(c vt.Color) CellColor {
		switch c.Kind {
		case 1:
			return CellColor{Source: PaletteColor, Index: c.Index}
		case 2:
			return CellColor{Source: RGBColor, RGB: color(c.RGB)}
		}
		return CellColor{}
	}
	return CellStyle{
		Foreground: source(s.FG), Background: source(s.BG), UnderlineColor: source(s.UnderlineColor),
		Bold: s.Bold, Faint: s.Faint, Italic: s.Italic, Blink: s.Blink, Inverse: s.Inverse,
		Invisible: s.Invisible, Strikethrough: s.Strikethrough, Overline: s.Overline,
		Underline: UnderlineStyle(s.Underline),
	}
}
