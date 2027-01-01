//go:build linux && !android

package linux

import (
	"fmt"
	"image"
	"image/color"
	"math"
	"strings"
	"testing"

	"github.com/nsgo-dev/nsgo/internal/driver"
)

// TestClearingOperatorsDrawAsOne draws each kind of source over a background with the operators that clear around what is drawn, whole and faded: the clip then holds what the operator makes of the background and all that the drawing leaves on an empty canvas, and nothing around it changes.
func TestClearingOperatorsDrawAsOne(t *testing.T) {
	if err := openLibs(); err != nil {
		t.Skip(err)
	}
	ensureTestColorFont(t)
	const width, height = 200, 120
	pixels := image.NewRGBA(image.Rect(0, 0, 64, 64))
	for y := range 64 {
		for x := range 64 {
			pixels.SetRGBA(x, y, color.RGBA{R: uint8(3 * x), G: uint8(3 * y), B: 90, A: 200})
		}
	}
	src := driver.ImageSource{Pixels: pixels}
	offscreen := func(id uint64, d *driver.Drawing) driver.ImageSource {
		return driver.ImageSource{Offscreen: &driver.OffscreenCanvas{ID: id, Version: 1, Size: driver.Size{Width: 64, Height: 64}, Scale: 1, Drawing: d}}
	}
	inner := offscreen(1, driver.NewDrawing(nil).DrawImage(src, 0, 0))
	nested := offscreen(2, driver.NewDrawing(nil).SetAlpha(.8).DrawImage(inner, 0, 0))
	// ETC2 blocks of one color.
	var blocks []byte
	for i := range 16 * 16 {
		blocks = append(blocks, byte(i%16)<<4, byte(i/16)<<4, 0x80, 2, 0, 0, 0, 0)
	}
	compressed := driver.ImageSource{Compressed: &driver.CompressedImage{Format: driver.CompressedETC2RGB8Unorm, Width: 64, Height: 64, Data: blocks, Premultiplied: true}}
	at := func(x, y, u, v driver.Points) driver.CanvasVertex {
		return driver.CanvasVertex{Position: driver.Point{X: x, Y: y}, TexCoord: driver.Point{X: u, Y: v}}
	}
	// sprites is a sprite at 20, 10 and one in color at x, y.
	sprites := func(x, y float32, color driver.Color) []driver.AtlasSprite {
		r := driver.Bounds{Size: driver.Size{Width: 64, Height: 64}}
		return []driver.AtlasSprite{{Rect: r, Transform: driver.AtlasTransform{A: 1, D: 1, TX: 20, TY: 10}}, {Rect: r, Transform: driver.AtlasTransform{A: 1, D: 1, TX: x, TY: y}, Color: color}}
	}
	gradient := &driver.CanvasGradient{X1: 20, Y1: 10, X2: 150, Y2: 100, Stops: []driver.GradientStop{{Color: driver.RGB(0xff2000)}, {Offset: 1, Color: driver.RGBA(0x0040ff, .8)}}}
	big := driver.Font{Family: testColorFontFamily, Size: 80}
	draws := []struct {
		name string
		draw func(d *driver.Drawing)
	}{
		{"fill", func(d *driver.Drawing) { d.SetFillColor(driver.RGB(0x4080c0)).FillRect(20, 10, 90, 90) }},
		{"gradient fill", func(d *driver.Drawing) { d.SetFillGradient(gradient).FillRect(20, 10, 90, 90) }},
		{"stroke", func(d *driver.Drawing) {
			d.SetStrokeColor(driver.RGB(0x4080c0)).SetLineWidth(30).BeginPath().MoveTo(10, 55).LineTo(130, 55).Stroke()
		}},
		{"gradient stroke", func(d *driver.Drawing) {
			d.SetStrokeGradient(gradient).SetLineWidth(30).BeginPath().MoveTo(10, 55).LineTo(130, 55).Stroke()
		}},
		{"text", func(d *driver.Drawing) { d.SetFillColor(driver.RGB(0x4080c0)).FillText("HI", 20, 85, big) }},
		{"gradient text", func(d *driver.Drawing) { d.SetFillGradient(gradient).FillText("HI", 20, 85, big) }},
		{"stroked text", func(d *driver.Drawing) {
			d.SetStrokeColor(driver.RGB(0x4080c0)).SetLineWidth(8).StrokeText("HI", 20, 85, big)
		}},
		{"gradient stroked text", func(d *driver.Drawing) {
			d.SetStrokeGradient(gradient).SetLineWidth(8).StrokeText("HI", 20, 85, big)
		}},
		{"stroked color glyph", func(d *driver.Drawing) {
			d.SetStrokeColor(driver.RGB(0x4080c0)).SetLineWidth(8).StrokeText("O", 20, 85, big)
		}},
		{"color glyph", func(d *driver.Drawing) { d.FillText("O", 20, 85, big) }},
		{"color glyph beside text", func(d *driver.Drawing) { d.SetFillColor(driver.RGB(0x4080c0)).FillText("IOI", 20, 85, big) }},
		{"two color glyphs", func(d *driver.Drawing) { d.SetFillColor(driver.RGB(0x4080c0)).FillText("OO", 20, 85, big) }},
		{"color glyph under a gradient", func(d *driver.Drawing) { d.SetFillGradient(gradient).FillText("IOI", 20, 85, big) }},
		{"precise color glyph", func(d *driver.Drawing) {
			d.SetTextRendering(driver.TextRenderingGeometricPrecision).SetFillColor(driver.RGB(0x4080c0)).FillText("IOI", 20, 85, big)
		}},
		{"turned color glyph", func(d *driver.Drawing) {
			d.Save().Translate(80, 60).Rotate(.3).FillText("O", -30, 30, big).Restore()
		}},
		{"image", func(d *driver.Drawing) { d.DrawImage(src, 20, 10) }},
		{"compressed image", func(d *driver.Drawing) { d.DrawImage(compressed, 20, 10) }},
		{"offscreen image", func(d *driver.Drawing) { d.DrawImage(inner, 20, 10) }},
		{"nested offscreen image", func(d *driver.Drawing) { d.DrawImage(nested, 20, 10) }},
		{"offscreen atlas", func(d *driver.Drawing) {
			d.DrawAtlas(inner, []driver.AtlasSprite{{Rect: driver.Bounds{Size: driver.Size{Width: 64, Height: 64}}, Transform: driver.AtlasTransform{A: 1, D: 1, TX: 20, TY: 10}}})
		}},
		{"faded sprite", func(d *driver.Drawing) {
			r := driver.Bounds{Size: driver.Size{Width: 64, Height: 64}}
			d.DrawAtlas(src, []driver.AtlasSprite{{Rect: r, Transform: driver.AtlasTransform{A: 1, D: 1, TX: 20, TY: 10}, Color: 0xffffff80}})
		}},
		{"fill with a shadow", func(d *driver.Drawing) {
			d.SetShadow(driver.RGBA(0x800000, .7), 8, 6, 10).SetFillColor(driver.RGBA(0x4080c0, .6)).FillRect(20, 10, 90, 70)
		}},
		{"image with a shadow", func(d *driver.Drawing) {
			d.SetShadow(driver.RGBA(0x800000, .7), 8, 6, 10).DrawImage(src, 20, 10)
		}},
		{"sprites apart", func(d *driver.Drawing) { d.DrawAtlas(src, sprites(100, 10, 0)) }},
		{"offscreen sprites apart", func(d *driver.Drawing) { d.DrawAtlas(inner, sprites(100, 10, 0)) }},
		{"sprites over each other", func(d *driver.Drawing) { d.DrawAtlas(src, sprites(50, 30, 0x80ff8099)) }},
		{"offscreen sprites over each other", func(d *driver.Drawing) { d.DrawAtlas(inner, sprites(50, 30, 0x80ff8099)) }},
		{"triangle", func(d *driver.Drawing) {
			d.DrawVertices(src, []driver.CanvasVertex{at(20, 10, 0, 0), at(120, 10, 64, 0), at(20, 100, 0, 64)})
		}},
	}
	play := func(t *testing.T, ops ...func(d *driver.Drawing)) *image.RGBA {
		t.Helper()
		d := driver.NewDrawing(nil)
		for _, op := range ops {
			op(d)
		}
		img, err := RenderDrawing(d, driver.Size{Width: width, Height: height}, 1)
		if err != nil {
			t.Fatal(err)
		}
		return img
	}
	fill := func(d *driver.Drawing) {
		d.SetFillColor(driver.RGBA(0xc0d0e0, .6)).FillRect(0, 0, width, height).SetFillColor(driver.RGB(0))
	}
	clips := []struct {
		name string
		clip func(d *driver.Drawing)
	}{
		{"rectangle", func(d *driver.Drawing) { d.BeginPath().Rect(10, 5, 180, 110).Clip() }},
		{"rounded", func(d *driver.Drawing) { d.BeginPath().RoundRect(10, 5, 180, 110, 12).Clip() }},
	}
	// mix is a channel of the drawing s over the background b, whose alphas are sa and ba.
	operators := []struct {
		op   driver.CompositeOp
		name string
		mix  func(s, sa, b, ba float64) float64
	}{
		{driver.CompositeCopy, "copy", func(s, sa, b, ba float64) float64 { return s }},
		{driver.CompositeSourceIn, "source-in", func(s, sa, b, ba float64) float64 { return s * ba }},
		{driver.CompositeSourceOut, "source-out", func(s, sa, b, ba float64) float64 { return s * (1 - ba) }},
		{driver.CompositeDestinationIn, "destination-in", func(s, sa, b, ba float64) float64 { return b * sa }},
		{driver.CompositeDestinationAtop, "destination-atop", func(s, sa, b, ba float64) float64 { return b*sa + s*(1-ba) }},
	}
	// The pixels every clip holds whole, and those none does.
	inside, outside := image.Rect(14, 9, 186, 111), image.Rect(10, 5, 190, 115)
	for _, s := range draws {
		for _, alpha := range []float32{1, .5} {
			fade := func(d *driver.Drawing) { d.SetAlpha(alpha) }
			alone, back := play(t, fade, s.draw), play(t, fill)
			for _, o := range operators {
				if o.op != driver.CompositeCopy && strings.HasSuffix(s.name, "shadow") {
					continue // Cairo mixes the shadow by itself
				}
				for _, c := range clips {
					t.Run(fmt.Sprintf("%s, %s, alpha %v, %s clip", s.name, o.name, alpha, c.name), func(t *testing.T) {
						got := play(t, fill, c.clip, func(d *driver.Drawing) { d.SetComposite(o.op) }, fade, s.draw)
						near := 2.5
						if s.name == "stroked text" || s.name == "stroked color glyph" {
							near = 20 // one color, whose edges Cairo smooths another way in a rounded clip
						}
						drawn, wrong, first := 0, 0, ""
						for y := range height {
							for x := range width {
								n := got.PixOffset(x, y)
								v, under, over := got.Pix[n:n+4], back.Pix[n:n+4], alone.Pix[n:n+4]
								var want [4]float64
								for ch := range want {
									want[ch] = float64(under[ch])
								}
								if at := image.Pt(x, y); at.In(inside) {
									if over[3] > 0 {
										drawn++
									}
									for ch := range want {
										want[ch] = 255 * o.mix(float64(over[ch])/255, float64(over[3])/255, float64(under[ch])/255, float64(under[3])/255)
									}
								} else if at.In(outside) {
									continue
								}
								for ch := range want {
									if math.Abs(float64(v[ch])-want[ch]) > near {
										if wrong++; first == "" {
											first = fmt.Sprintf("pixel %d,%d is %v, want %.0f", x, y, v, want)
										}
										break
									}
								}
							}
						}
						if wrong > 0 {
							t.Errorf("%d pixels are wrong, the first: %s", wrong, first)
						}
						if drawn < 400 {
							t.Errorf("it drew only %d pixels", drawn)
						}
					})
				}
			}
		}
	}
}
