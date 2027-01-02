package core

import (
	"testing"

	"github.com/nsgo-dev/nsgo/internal/driver"
)

func TestApproxTextEngineVerticalRL(t *testing.T) {
	eng := ApproxTextEngine{}
	horiz := eng.Prepare(&driver.AttributedText{
		Text:  "月華渡口",
		Style: driver.TextStyle{Font: Font{Size: 20}},
	})
	defer horiz.Release()
	vert := eng.Prepare(&driver.AttributedText{
		Text:  "月華渡口",
		Style: driver.TextStyle{Font: Font{Size: 20}, WritingMode: WritingModeVerticalRL},
	})
	defer vert.Release()

	hs := horiz.Measure(Auto)
	vs := vert.Measure(Auto)
	if vs.Width != hs.Height || vs.Height != hs.Width {
		t.Fatalf("vertical Auto size = %v, want swapped horizontal %v", vs, Size{Width: hs.Height, Height: hs.Width})
	}

	// Fixed height fitting 2 characters wraps into 2 columns stacked right to left.
	colHeight := vs.Height / 2
	wrapped := vert.Measure(colHeight)
	if wrapped.Width != hs.Height*2 || wrapped.Height != colHeight {
		t.Fatalf("vertical wrapped size = %v, want (%v, %v)", wrapped, hs.Height*2, colHeight)
	}

	layout := vert.Layout(wrapped).(*ApproxLayout)
	defer layout.Release()
	lines := layout.TextLines()
	if len(lines) != 2 {
		t.Fatalf("wrapped columns = %d, want 2 (%+v)", len(lines), lines)
	}
	if layout.Lines[0] != "月華" || layout.Lines[1] != "渡口" {
		t.Fatalf("column texts = %q, want [月華 渡口]", layout.Lines)
	}
	// Column 0 is rightmost; column 1 is to its left.
	if !(lines[0].Bounds.Origin.X > lines[1].Bounds.Origin.X) {
		t.Fatalf("expected column 0 (%v) right of column 1 (%v)", lines[0].Bounds, lines[1].Bounds)
	}
	if lines[0].Bounds.Origin.X != hs.Height || lines[1].Bounds.Origin.X != 0 {
		t.Fatalf("column origins X = (%v, %v), want (%v, 0)", lines[0].Bounds.Origin.X, lines[1].Bounds.Origin.X, hs.Height)
	}

	// MaxLines limits columns, not horizontal lines.
	limited := eng.Prepare(&driver.AttributedText{
		Text:     "月華渡口",
		Style:    driver.TextStyle{Font: Font{Size: 20}, WritingMode: WritingModeVerticalRL},
		MaxLines: 1,
	})
	defer limited.Release()
	ls := limited.Measure(colHeight)
	if ls.Width != hs.Height || ls.Height != colHeight {
		t.Fatalf("vertical MaxLines:1 size = %v, want (%v, %v)", ls, hs.Height, colHeight)
	}
}

func TestVerticalTextFlexLayoutAndNonInheritance(t *testing.T) {
	var reported []TextLine
	h := newHost(t, Size{Width: 400, Height: 300}, func(cx *Scope) Node {
		return View{
			Style: Style{Direction: Row, AlignItems: AlignStart, Gap: 12},
			Children: []Node{
				Text{
					TestID:      "heading",
					Content:     "月華渡口",
					WritingMode: WritingModeVerticalRL,
					Style:       Style{FontSize: 20},
				},
				Text{
					TestID:      "wrapped",
					Content:     "月華渡口",
					WritingMode: WritingModeVerticalRL,
					Style:       Style{FontSize: 20, Height: Pt(25)},
					OnTextLayout: func(lines []TextLine) {
						reported = append([]TextLine(nil), lines...)
					},
				},
				Text{
					TestID:      "clamped",
					Content:     "月華渡口",
					WritingMode: WritingModeVerticalRL,
					MaxLines:    1,
					Style:       Style{FontSize: 20, Height: Pt(25)},
				},
				Text{
					TestID:  "sibling",
					Content: "月華渡口",
					Style:   Style{FontSize: 20},
				},
			},
		}
	})
	h.commit()

	heading := h.find("heading").frame
	wrapped := h.find("wrapped").frame
	clamped := h.find("clamped").frame
	sibling := h.find("sibling").frame

	if heading.Size.Width != sibling.Size.Height || heading.Size.Height != sibling.Size.Width {
		t.Fatalf("heading frame = %v, sibling frame = %v; want swapped dimensions", heading.Size, sibling.Size)
	}
	if wrapped.Size.Width != heading.Size.Width*2 {
		t.Fatalf("wrapped width = %v, want 2 columns (%v)", wrapped.Size.Width, heading.Size.Width*2)
	}
	if clamped.Size.Width != heading.Size.Width {
		t.Fatalf("clamped width = %v, want 1 column (%v)", clamped.Size.Width, heading.Size.Width)
	}
	if len(reported) != 2 || reported[0].Text != "月華" || reported[1].Text != "渡口" {
		t.Fatalf("OnTextLayout = %+v, want 2 columns [月華, 渡口]", reported)
	}
	if !(reported[0].Bounds.Origin.X > reported[1].Bounds.Origin.X) {
		t.Fatalf("OnTextLayout column 0 X=%v not right of column 1 X=%v", reported[0].Bounds.Origin.X, reported[1].Bounds.Origin.X)
	}
	// WritingMode must not leak to sibling text.
	if h.find("sibling").text.text.Style.WritingMode != WritingModeHorizontal {
		t.Fatalf("sibling WritingMode = %v, want horizontal", h.find("sibling").text.text.Style.WritingMode)
	}
}
