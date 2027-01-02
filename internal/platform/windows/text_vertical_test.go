//go:build windows

package windows

import (
	"testing"

	"github.com/nsgo-dev/nsgo/internal/driver"
)

func renderWindowsInkBBox(t *testing.T, g *gfx, win *window, l *textLayout, w, h int) (ink, minX, maxX, minY, maxY int) {
	t.Helper()
	img := drawImage(t, g, w, h, func(p *painter) {
		p.fillRounded(rectF{0, 0, float32(w), float32(h)}, 0, driver.RGB(0xffffff))
		l.draw(p, 8, 8)
	}, win)
	b := img.Bounds()
	bw, bh := b.Dx(), b.Dy()
	minX, maxX, minY, maxY = bw, -1, bh, -1
	for py := range bh {
		for px := range bw {
			c := img.RGBAAt(b.Min.X+px, b.Min.Y+py)
			if c.R < 235 || c.G < 235 || c.B < 235 {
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

func TestVerticalTextDirectWriteMeasureLayoutAndDraw(t *testing.T) {
	w := &window{scale: 1, animator: driver.NewAnimator(nil)}
	baseFont := driver.Font{Size: 20, Weight: 400}

	horiz := w.Prepare(&driver.AttributedText{
		Text:  "月華渡口",
		Style: driver.TextStyle{Font: baseFont, Color: driver.RGB(0x000000)},
	})
	defer horiz.Release()
	vert := w.Prepare(&driver.AttributedText{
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

	layout := vert.Layout(driver.Size{Width: wrapped.Width, Height: colHeight}).(*textLayout)
	defer layout.Release()
	lines := layout.TextLines()
	t.Logf("wrapped lines = %+v", lines)
	if len(lines) < 2 {
		t.Fatalf("vertical wrapped lines = %d, want >= 2", len(lines))
	}
	if !(lines[0].Bounds.Origin.X > lines[1].Bounds.Origin.X) {
		t.Fatalf("column 0 (%v) should be right of column 1 (%v)", lines[0].Bounds, lines[1].Bounds)
	}

	// MaxLines:1 with EllipsizeTail clamps to 1 column.
	clamped := w.Prepare(&driver.AttributedText{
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
	cl := clamped.Layout(driver.Size{Width: cs.Width, Height: colHeight}).(*textLayout)
	defer cl.Release()
	if n := len(cl.TextLines()); n != 1 {
		t.Fatalf("clamped MaxLines:1 line count = %d, want 1", n)
	}

	g, err := devices()
	if err != nil {
		t.Skip(err)
	}
	// Mixed string with 「（」「ー」 and Latin letters.
	mixed := w.Prepare(&driver.AttributedText{
		Text:  "月華（ー）ABC",
		Style: driver.TextStyle{Font: baseFont, Color: driver.RGB(0x000000), WritingMode: driver.WritingModeVerticalRL},
	})
	defer mixed.Release()
	ms := mixed.Measure(driver.Auto)
	ml := mixed.Layout(ms).(*textLayout)
	defer ml.Release()
	ink, minX, maxX, minY, maxY := renderWindowsInkBBox(t, g, w, ml, int(ms.Width)+24, int(ms.Height)+24)
	t.Logf("mixed ink=%d bbox=(%d..%d, %d..%d) size=%v", ink, minX, maxX, minY, maxY, ms)
	if ink < 50 {
		t.Fatalf("rendered mixed vertical text drew only %d inked pixels", ink)
	}
	if !((maxY - minY + 1) > (maxX-minX+1)*2) {
		t.Fatalf("rendered mixed vertical bbox = %dx%d, expected tall vertical column", maxX-minX+1, maxY-minY+1)
	}

	barFont := driver.Font{Size: 32, Weight: 400}
	checkGlyph := func(text string, wantVertTaller bool) {
		t.Helper()
		hp := w.Prepare(&driver.AttributedText{Text: text, Style: driver.TextStyle{Font: barFont, Color: driver.RGB(0x000000)}})
		defer hp.Release()
		hs := hp.Measure(driver.Auto)
		hl := hp.Layout(hs).(*textLayout)
		defer hl.Release()
		_, hx0, hx1, hy0, hy1 := renderWindowsInkBBox(t, g, w, hl, int(hs.Width)+24, int(hs.Height)+24)

		vp := w.Prepare(&driver.AttributedText{Text: text, Style: driver.TextStyle{Font: barFont, Color: driver.RGB(0x000000), WritingMode: driver.WritingModeVerticalRL}})
		defer vp.Release()
		vs := vp.Measure(driver.Auto)
		vl := vp.Layout(vs).(*textLayout)
		defer vl.Release()
		_, vx0, vx1, vy0, vy1 := renderWindowsInkBBox(t, g, w, vl, int(vs.Width)+24, int(vs.Height)+24)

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
