//go:build js && wasm

package web

import (
	"testing"

	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/internal/driver"
)

func TestVerticalTextWeb(t *testing.T) {
	s, _ := mountTestSurface(t, func(*core.Scope) core.Node {
		return core.View{Style: core.Style{Width: core.Pt(300), Height: core.Pt(300)}}
	})

	baseFont := driver.Font{Size: 20, Weight: 400}
	horiz := s.Prepare(&driver.AttributedText{
		Text:  "月華渡口",
		Style: driver.TextStyle{Font: baseFont, Color: driver.RGB(0x000000)},
	})
	defer horiz.Release()
	vert := s.Prepare(&driver.AttributedText{
		Text:  "月華渡口",
		Style: driver.TextStyle{Font: baseFont, Color: driver.RGB(0x000000), WritingMode: driver.WritingModeVerticalRL},
	})
	defer vert.Release()

	hs := horiz.Measure(driver.Auto)
	vs := vert.Measure(driver.Auto)
	t.Logf("月華渡口 horiz=%v vert=%v", hs, vs)
	if !(vs.Height > vs.Width*2) {
		t.Fatalf("vertical Auto size = %v (horiz=%v), expected vertical column taller than wide", vs, hs)
	}

	colHeight := vs.Height * 0.6
	wrapped := vert.Measure(colHeight)
	t.Logf("月華渡口 wrapped(%v)=%v", colHeight, wrapped)
	if !(wrapped.Width > vs.Width*1.5) {
		t.Fatalf("vertical wrapped size = %v (unwrapped=%v), expected 2 columns", wrapped, vs)
	}
	if wrapped.Height > colHeight+2 {
		t.Fatalf("vertical wrapped height = %v, exceeds limit %v", wrapped.Height, colHeight)
	}

	layout := vert.Layout(driver.Size{Width: wrapped.Width, Height: colHeight}).(*textLayout)
	defer layout.Release()
	lines := layout.TextLines()
	t.Logf("vertical lines = %+v", lines)
	if len(lines) < 2 {
		t.Fatalf("vertical wrapped lines = %d, want >= 2", len(lines))
	}
	if !(lines[0].Bounds.Origin.X > lines[1].Bounds.Origin.X) {
		t.Fatalf("column 0 (%v) should be right of column 1 (%v)", lines[0].Bounds, lines[1].Bounds)
	}

	// MaxLines:1 with EllipsizeTail should clamp to 1 column.
	clamped := s.Prepare(&driver.AttributedText{
		Text:      "月華渡口月華渡口",
		Style:     driver.TextStyle{Font: baseFont, Color: driver.RGB(0x000000), WritingMode: driver.WritingModeVerticalRL},
		MaxLines:  1,
		Ellipsize: driver.EllipsizeTail,
	})
	defer clamped.Release()
	cs := clamped.Measure(colHeight)
	t.Logf("clamped MaxLines:1 size=%v (1 col=%v)", cs, vs)
	if cs.Width > vs.Width*1.25 {
		t.Fatalf("clamped MaxLines:1 width = %v, want ~1 column (%v)", cs.Width, vs.Width)
	}

	// Mixed string with （ ー and Latin.
	mixed := s.Prepare(&driver.AttributedText{
		Text:  "月華（ー）ABC",
		Style: driver.TextStyle{Font: baseFont, Color: driver.RGB(0x000000), WritingMode: driver.WritingModeVerticalRL},
	})
	defer mixed.Release()
	ms := mixed.Measure(driver.Auto)
	t.Logf("mixed size=%v", ms)
	if !(ms.Height > ms.Width*2) {
		t.Fatalf("mixed vertical size = %v, expected tall column", ms)
	}
}
