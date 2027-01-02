//go:build linux && !android

package linux

import (
	"testing"
	"unsafe"

	"github.com/nsgo-dev/nsgo/internal/driver"
)

func renderInkBBox(l *textLayout, w, h int) (ink, minX, maxX, minY, maxY int) {
	headlessPangoMu.Lock()
	defer headlessPangoMu.Unlock()
	surf := cairoImageSurfaceCreate(0, int32(w), int32(h))
	cr := cairoCreate(surf)
	l.draw(cr, 8, 8)
	cairoSurfaceFlush(surf)
	dataPtr := cairoImageSurfaceGetData(surf)
	stride := int(cairoImageSurfaceGetStride(surf))
	minX, maxX, minY, maxY = w, -1, h, -1
	if dataPtr != 0 {
		buf := unsafe.Slice((*byte)(cPointer(dataPtr)), stride*h)
		for py := range h {
			row := buf[py*stride:]
			for px := range w {
				if row[px*4+3] > 20 {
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
	}
	cairoDestroy(cr)
	cairoSurfaceDestroy(surf)
	return
}

func TestVerticalTextPangoMeasureLayoutAndDraw(t *testing.T) {
	if err := openLibs(); err != nil {
		t.Skip(err)
	}
	w := &window{}
	defer w.releaseTextContexts()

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

	// Fixed height wrapping into 2 columns right-to-left.
	colHeight := vs.Height * 0.6
	wrapped := vert.Measure(colHeight)
	t.Logf("月華渡口 wrapped(%v)=%v", colHeight, wrapped)
	if !(wrapped.Width > vs.Width*1.5) {
		t.Fatalf("vertical wrapped size = %v (unwrapped=%v), expected 2 columns wider than 1", wrapped, vs)
	}
	if wrapped.Height > colHeight+2 {
		t.Fatalf("vertical wrapped height = %v, exceeds limit %v", wrapped.Height, colHeight)
	}

	layout := vert.Layout(driver.Size{Width: wrapped.Width, Height: colHeight}).(*textLayout)
	defer layout.Release()
	lines := layout.TextLines()
	if len(lines) < 2 {
		t.Fatalf("vertical wrapped lines = %d, want >= 2 (%+v)", len(lines), lines)
	}
	if !(lines[0].Bounds.Origin.X > lines[1].Bounds.Origin.X) {
		t.Fatalf("column 0 (%v) should be to the right of column 1 (%v)", lines[0].Bounds, lines[1].Bounds)
	}

	// MaxLines limits columns and truncates per column.
	clamped := w.Prepare(&driver.AttributedText{
		Text:      "月華渡口月華渡口",
		Style:     driver.TextStyle{Font: baseFont, Color: driver.RGB(0x000000), WritingMode: driver.WritingModeVerticalRL},
		MaxLines:  1,
		Ellipsize: driver.EllipsizeTail,
	})
	defer clamped.Release()
	cs := clamped.Measure(colHeight)
	if cs.Width > vs.Width*1.25 {
		t.Fatalf("clamped MaxLines:1 width = %v, want ~1 column (%v)", cs.Width, vs.Width)
	}
	cl := clamped.Layout(driver.Size{Width: cs.Width, Height: colHeight}).(*textLayout)
	defer cl.Release()
	if n := len(cl.TextLines()); n != 1 {
		t.Fatalf("clamped MaxLines:1 line count = %d, want 1", n)
	}

	// Render mixed CJK + vertical punctuation （ ー + Latin onto a Cairo surface
	// and verify pixels occupy a vertical column with ink distributed top to bottom.
	mixed := w.Prepare(&driver.AttributedText{
		Text:  "月華（ー）ABC",
		Style: driver.TextStyle{Font: baseFont, Color: driver.RGB(0x000000), WritingMode: driver.WritingModeVerticalRL},
	})
	defer mixed.Release()
	ms := mixed.Measure(driver.Auto)
	ml := mixed.Layout(ms).(*textLayout)
	defer ml.Release()
	ink, minX, maxX, minY, maxY := renderInkBBox(ml, int(ms.Width)+16, int(ms.Height)+16)
	t.Logf("mixed ink=%d bbox=(%d..%d, %d..%d) size=%v", ink, minX, maxX, minY, maxY, ms)
	if ink < 50 {
		t.Fatalf("rendered mixed vertical text drew only %d inked pixels", ink)
	}
	inkW, inkH := maxX-minX+1, maxY-minY+1
	if !(inkH > inkW*2) {
		t.Fatalf("rendered vertical ink bbox = %dx%d (x:%d..%d y:%d..%d), expected tall vertical column", inkW, inkH, minX, maxX, minY, maxY)
	}

	// Verify ー (U+30FC) uses vertical form (taller than wide in vertical-rl, wider than tall in horizontal).
	barFont := driver.Font{Size: 32, Weight: 400}
	hBar := w.Prepare(&driver.AttributedText{Text: "ー", Style: driver.TextStyle{Font: barFont, Color: driver.RGB(0x000000)}})
	defer hBar.Release()
	hsBar := hBar.Measure(driver.Auto)
	hlBar := hBar.Layout(hsBar).(*textLayout)
	defer hlBar.Release()
	_, hx0, hx1, hy0, hy1 := renderInkBBox(hlBar, int(hsBar.Width)+16, int(hsBar.Height)+16)

	vBar := w.Prepare(&driver.AttributedText{Text: "ー", Style: driver.TextStyle{Font: barFont, Color: driver.RGB(0x000000), WritingMode: driver.WritingModeVerticalRL}})
	defer vBar.Release()
	vsBar := vBar.Measure(driver.Auto)
	vlBar := vBar.Layout(vsBar).(*textLayout)
	defer vlBar.Release()
	_, vx0, vx1, vy0, vy1 := renderInkBBox(vlBar, int(vsBar.Width)+16, int(vsBar.Height)+16)

	t.Logf("ー horiz bbox=%dx%d vert bbox=%dx%d", hx1-hx0+1, hy1-hy0+1, vx1-vx0+1, vy1-vy0+1)
	if (hx1 - hx0 + 1) > (hy1 - hy0 + 1) {
		if !((vy1 - vy0 + 1) > (vx1 - vx0 + 1)) {
			t.Fatalf("vertical ー bbox = %dx%d, expected taller than wide (vert form)", vx1-vx0+1, vy1-vy0+1)
		}
	} else {
		t.Logf("skipping ー vert-form assertion: host lacks a CJK glyph for U+30FC (horizontal bbox=%dx%d)", hx1-hx0+1, hy1-hy0+1)
	}

	// Verify （ (U+FF08) uses vertical bracket form (taller than wide horizontally, wider than tall vertically).
	hBr := w.Prepare(&driver.AttributedText{Text: "（", Style: driver.TextStyle{Font: barFont, Color: driver.RGB(0x000000)}})
	defer hBr.Release()
	hsBr := hBr.Measure(driver.Auto)
	hlBr := hBr.Layout(hsBr).(*textLayout)
	defer hlBr.Release()
	_, hbx0, hbx1, hby0, hby1 := renderInkBBox(hlBr, int(hsBr.Width)+16, int(hsBr.Height)+16)

	vBr := w.Prepare(&driver.AttributedText{Text: "（", Style: driver.TextStyle{Font: barFont, Color: driver.RGB(0x000000), WritingMode: driver.WritingModeVerticalRL}})
	defer vBr.Release()
	vsBr := vBr.Measure(driver.Auto)
	vlBr := vBr.Layout(vsBr).(*textLayout)
	defer vlBr.Release()
	_, vbx0, vbx1, vby0, vby1 := renderInkBBox(vlBr, int(vsBr.Width)+16, int(vsBr.Height)+16)
	t.Logf("（ horiz bbox=%dx%d vert bbox=%dx%d", hbx1-hbx0+1, hby1-hby0+1, vbx1-vbx0+1, vby1-vby0+1)
	if (hx1-hx0+1) > (hy1-hy0+1) && (hby1-hby0+1) > (hbx1-hbx0+1) {
		if !((vbx1 - vbx0 + 1) > (vby1 - vby0 + 1)) {
			t.Fatalf("vertical （ bbox = %dx%d, expected wider than tall (vert bracket form)", vbx1-vbx0+1, vby1-vby0+1)
		}
	} else {
		t.Logf("skipping （ vert-form assertion: host lacks a CJK font (horizontal （ bbox=%dx%d)", hbx1-hbx0+1, hby1-hby0+1)
	}

	// Verify Latin "I" rotates 90° clockwise (taller than wide horizontally, wider than tall vertically).
	hLat := w.Prepare(&driver.AttributedText{Text: "I", Style: driver.TextStyle{Font: barFont, Color: driver.RGB(0x000000)}})
	defer hLat.Release()
	hsLat := hLat.Measure(driver.Auto)
	hlLat := hLat.Layout(hsLat).(*textLayout)
	defer hlLat.Release()
	_, hlx0, hlx1, hly0, hly1 := renderInkBBox(hlLat, int(hsLat.Width)+16, int(hsLat.Height)+16)

	vLat := w.Prepare(&driver.AttributedText{Text: "I", Style: driver.TextStyle{Font: barFont, Color: driver.RGB(0x000000), WritingMode: driver.WritingModeVerticalRL}})
	defer vLat.Release()
	vsLat := vLat.Measure(driver.Auto)
	vlLat := vLat.Layout(vsLat).(*textLayout)
	defer vlLat.Release()
	_, vlx0, vlx1, vly0, vly1 := renderInkBBox(vlLat, int(vsLat.Width)+16, int(vsLat.Height)+16)
	t.Logf("I horiz bbox=%dx%d vert bbox=%dx%d", hlx1-hlx0+1, hly1-hly0+1, vlx1-vlx0+1, vly1-vly0+1)
	if !((hly1 - hly0 + 1) > (hlx1 - hlx0 + 1)) {
		t.Fatalf("horizontal I bbox = %dx%d, expected taller than wide", hlx1-hlx0+1, hly1-hly0+1)
	}
	if !((vlx1 - vlx0 + 1) > (vly1 - vly0 + 1)) {
		t.Fatalf("vertical I bbox = %dx%d, expected wider than tall (rotated 90°)", vlx1-vlx0+1, vly1-vly0+1)
	}
}
