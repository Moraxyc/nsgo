//go:build darwin

package apple

import (
	"testing"

	"github.com/nsgo-dev/nsgo/internal/driver"
)

func renderAppleInkBBox(t *testing.T, p driver.PreparedText, size driver.Size) (ink, minX, maxX, minY, maxY int) {
	t.Helper()
	img, _ := renderWith(t, p, size)
	b := img.Bounds()
	w, h := b.Dx(), b.Dy()
	minX, maxX, minY, maxY = w, -1, h, -1
	for py := range h {
		for px := range w {
			// renderWith draws black text on a white canvas.
			o := img.PixOffset(b.Min.X+px, b.Min.Y+py)
			r, g, bl := img.Pix[o], img.Pix[o+1], img.Pix[o+2]
			if r < 235 || g < 235 || bl < 235 {
				ink++
				if px < minX {
					minX = px
				}
				if px > maxX {
					maxX = px
				}
				if py < minY {
					minY = py
				}
				if py > maxY {
					maxY = py
				}
			}
		}
	}
	return
}

func TestVerticalTextCoreTextMeasureLayoutAndDraw(t *testing.T) {
	var eng TextEngine
	baseFont := driver.Font{Size: 20, Weight: 400}

	horiz := eng.Prepare(&driver.AttributedText{
		Text:  "月華渡口",
		Style: driver.TextStyle{Font: baseFont, Color: driver.RGB(0x000000)},
	})
	defer horiz.Release()
	vert := eng.Prepare(&driver.AttributedText{
		Text:  "月華渡口",
		Style: driver.TextStyle{Font: baseFont, Color: driver.RGB(0x000000), WritingMode: driver.WritingModeVerticalRL},
	})
	defer vert.Release()

	hs := horiz.Measure(driver.Auto)
	vs := vert.Measure(driver.Auto)
	t.Logf("月華渡口 horiz=%v vert=%v", hs, vs)
	if !(vs.Height > vs.Width*2) {
		t.Fatalf("vertical Auto size = %v (horiz=%v), expected vertical column much taller than wide", vs, hs)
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

	layout := vert.Layout(driver.Size{Width: wrapped.Width, Height: colHeight}).(*Layout)
	defer layout.Release()
	lines := layout.TextLines()
	t.Logf("wrapped lines = %+v", lines)
	if len(lines) < 2 {
		t.Fatalf("vertical wrapped lines = %d, want >= 2", len(lines))
	}
	if !(lines[0].Bounds.Origin.X > lines[1].Bounds.Origin.X) {
		t.Fatalf("column 0 (%v) should be right of column 1 (%v)", lines[0].Bounds, lines[1].Bounds)
	}

	// MaxLines:1 with EllipsizeTail clamps to 1 column and renders cleanly.
	clamped := eng.Prepare(&driver.AttributedText{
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
	cl := clamped.Layout(driver.Size{Width: cs.Width, Height: colHeight}).(*Layout)
	defer cl.Release()
	if n := len(cl.TextLines()); n != 1 {
		t.Fatalf("clamped MaxLines:1 line count = %d, want 1", n)
	}
	t.Logf("clamped layout: lines=%+v origins=%+v metrics=%+v truncated=%v", cl.TextLines(), cl.origins, cl.metrics, cl.truncated != 0)
	cInk, cx0, cx1, cy0, cy1 := renderAppleInkBBox(t, clamped, driver.Size{Width: cs.Width + 4, Height: colHeight + 4})
	t.Logf("clamped rendered ink=%d bbox=(%d..%d, %d..%d)", cInk, cx0, cx1, cy0, cy1)
	if cInk < 150 {
		t.Fatalf("clamped vertical text drew only %d inked pixels (bbox %d..%d, %d..%d)", cInk, cx0, cx1, cy0, cy1)
	}

	// Mixed string with 「（」「ー」 and Latin letters.
	mixed := eng.Prepare(&driver.AttributedText{
		Text:  "月華（ー）ABC",
		Style: driver.TextStyle{Font: baseFont, Color: driver.RGB(0x000000), WritingMode: driver.WritingModeVerticalRL},
	})
	defer mixed.Release()
	ms := mixed.Measure(driver.Auto)
	ink, minX, maxX, minY, maxY := renderAppleInkBBox(t, mixed, driver.Size{Width: ms.Width + 4, Height: ms.Height + 4})
	t.Logf("mixed ink=%d bbox=(%d..%d, %d..%d) size=%v", ink, minX, maxX, minY, maxY, ms)
	if ink < 50 {
		t.Fatalf("rendered mixed vertical text drew only %d inked pixels", ink)
	}
	if !((maxY - minY + 1) > (maxX-minX+1)*2) {
		t.Fatalf("rendered mixed vertical bbox = %dx%d, expected tall vertical column", maxX-minX+1, maxY-minY+1)
	}

	// Verify ー, （, and I glyph orientations!
	barFont := driver.Font{Size: 32, Weight: 400}
	checkGlyph := func(text string, wantVertTaller bool) {
		t.Helper()
		hp := eng.Prepare(&driver.AttributedText{Text: text, Style: driver.TextStyle{Font: barFont, Color: driver.RGB(0x000000)}})
		defer hp.Release()
		hs := hp.Measure(driver.Auto)
		_, hx0, hx1, hy0, hy1 := renderAppleInkBBox(t, hp, driver.Size{Width: hs.Width + 8, Height: hs.Height + 8})

		vp := eng.Prepare(&driver.AttributedText{Text: text, Style: driver.TextStyle{Font: barFont, Color: driver.RGB(0x000000), WritingMode: driver.WritingModeVerticalRL}})
		defer vp.Release()
		vs := vp.Measure(driver.Auto)
		_, vx0, vx1, vy0, vy1 := renderAppleInkBBox(t, vp, driver.Size{Width: vs.Width + 8, Height: vs.Height + 8})

		hw, hh := hx1-hx0+1, hy1-hy0+1
		vw, vh := vx1-vx0+1, vy1-vy0+1
		t.Logf("%s horiz bbox=%dx%d vert bbox=%dx%d", text, hw, hh, vw, vh)
		if wantVertTaller && !(vh > vw) {
			t.Fatalf("vertical %s bbox = %dx%d, want taller than wide", text, vw, vh)
		}
		if !wantVertTaller && !(vw > vh) {
			t.Fatalf("vertical %s bbox = %dx%d, want wider than tall", text, vw, vh)
		}
	}
	checkGlyph("ー", true)
	checkGlyph("（", false)
	checkGlyph("I", false)
}
