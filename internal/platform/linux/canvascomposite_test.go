//go:build linux && !android

package linux

import (
	"fmt"
	"image"
	"image/color"
	"math"
	"testing"

	"github.com/nsgo-dev/nsgo/internal/driver"
	"github.com/nsgo-dev/nsgo/internal/platform/canvastest"
	"github.com/nsgo-dev/nsgo/internal/shader"
)

// TestCompositesKeepPicturesInPlaceInClips draws pictures and gradients over a translucent background with each operator that changes the canvas around a drawing, in a rounded clip and in the rectangle around it, and checks both against the operator's own arithmetic.
func TestCompositesKeepPicturesInPlaceInClips(t *testing.T) {
	if err := openLibs(); err != nil {
		t.Skip(err)
	}
	ensureTestColorFont(t)
	const width, height = 160, 120
	pixels := image.NewRGBA(image.Rect(0, 0, 64, 64))
	for y := range 64 {
		for x := range 64 {
			a := 255 - 2*x
			pixels.Pix[pixels.PixOffset(x, y)+0] = uint8(4 * x * a / 255)
			pixels.Pix[pixels.PixOffset(x, y)+1] = uint8(4 * y * a / 255)
			pixels.Pix[pixels.PixOffset(x, y)+2] = uint8(90 * a / 255)
			pixels.Pix[pixels.PixOffset(x, y)+3] = uint8(a)
		}
	}
	src := driver.ImageSource{Pixels: pixels}
	offscreen := driver.ImageSource{Offscreen: &driver.OffscreenCanvas{ID: 1, Version: 1, Size: driver.Size{Width: 64, Height: 64}, Scale: 1,
		Drawing: driver.NewDrawing(nil).DrawImage(src, 0, 0)}}
	at := func(x, y, u, v driver.Points, c driver.Color) driver.CanvasVertex {
		return driver.CanvasVertex{Position: driver.Point{X: x, Y: y}, TexCoord: driver.Point{X: u, Y: v}, Color: c}
	}
	a, b, c, e := at(20, 10, 0, 0, 0), at(110, 12, 64, 0, driver.RGB(0xffe0ff)), at(112, 100, 64, 64, 0), at(18, 98, 0, 64, 0)
	mesh := []driver.CanvasVertex{a, b, c, a, c, e}
	sprites := []driver.AtlasSprite{{Rect: driver.Bounds{Size: driver.Size{Width: 64, Height: 64}}, Transform: driver.AtlasTransform{A: 1.4, D: 1.3, TX: 20.4, TY: 10}}}
	turned := []driver.AtlasSprite{{Rect: sprites[0].Rect, Transform: driver.AtlasTransform{A: 1.5, B: .3, C: -.3, D: 1.5, TX: 33, TY: 0}}}
	gradient := &driver.CanvasGradient{X1: 20, Y1: 10, X2: 110, Y2: 100, Stops: []driver.GradientStop{{Color: driver.RGB(0xff2000)}, {Offset: 1, Color: driver.RGBA(0x0040ff, .4)}}}
	draws := []struct {
		name string
		// clipsOnly leaves a drawing of several composites out of the arithmetic.
		clipsOnly bool
		draw      func(d *driver.Drawing)
	}{
		{"image", false, func(d *driver.Drawing) { d.DrawImageIn(src, 20, 10, 90, 90) }},
		{"image at its size", false, func(d *driver.Drawing) { d.DrawImage(src, 45, 30) }},
		{"image at a fraction", false, func(d *driver.Drawing) { d.DrawImageIn(src, 20.4, 10.7, 90, 88) }},
		{"part of an image", false, func(d *driver.Drawing) { d.DrawImageFrom(src, 8, 16, 32, 24, 20, 10, 90, 90) }},
		{"faded image", false, func(d *driver.Drawing) { d.SetAlpha(.6).DrawImageIn(src, 20, 10, 90, 90) }},
		{"turned image", false, func(d *driver.Drawing) {
			d.Save().Translate(75, 55).Rotate(.3).DrawImageIn(src, -48, -48, 96, 96).Restore()
		}},
		{"faded turned image", false, func(d *driver.Drawing) {
			d.Save().SetAlpha(.6).Translate(75, 55).Rotate(.3).DrawImageIn(src, -48, -48, 96, 96).Restore()
		}},
		{"offscreen image", false, func(d *driver.Drawing) { d.DrawImageIn(offscreen, 20, 10, 90, 90) }},
		{"mesh", false, func(d *driver.Drawing) { d.DrawVertices(src, mesh) }},
		{"turned mesh", false, func(d *driver.Drawing) {
			d.Save().Translate(75, 55).Rotate(.2).Translate(-65, -55).DrawVertices(src, mesh).Restore()
		}},
		{"atlas", false, func(d *driver.Drawing) { d.DrawAtlas(src, sprites) }},
		{"faded atlas", false, func(d *driver.Drawing) { d.SetAlpha(.6).DrawAtlas(src, sprites) }},
		{"turned atlas", false, func(d *driver.Drawing) { d.DrawAtlas(src, turned) }},
		{"filled gradient", false, func(d *driver.Drawing) { d.SetFillGradient(gradient).BeginPath().RoundRect(20, 10, 95, 95, 9).Fill() }},
		{"stroked gradient", false, func(d *driver.Drawing) {
			d.SetStrokeGradient(gradient).SetLineWidth(80).BeginPath().MoveTo(10, 55).LineTo(130, 55).Stroke()
		}},
		{"color", false, func(d *driver.Drawing) { d.SetFillColor(driver.RGBA(0x4080c0, .7)).FillRect(20, 10, 90, 90) }},
		{"shadowed image", true, func(d *driver.Drawing) {
			d.SetShadow(driver.RGBA(0x000000, .5), 4, 6, 8).DrawImageIn(src, 20, 10, 90, 90)
		}},
		{"color glyph", true, func(d *driver.Drawing) {
			d.FillText("O", 35, 85, driver.Font{Family: testColorFontFamily, Size: 80})
		}},
	}
	// Each channel of the drawing s over the background b, whose alphas are sa and ba.
	operators := []struct {
		op   driver.CompositeOp
		name string
		mix  func(s, sa, b, ba float64) float64
	}{
		{driver.CompositeSourceOver, "source-over", func(s, sa, b, ba float64) float64 { return s + b*(1-sa) }},
		{driver.CompositeCopy, "copy", func(s, sa, b, ba float64) float64 { return s }},
		{driver.CompositeSourceIn, "source-in", func(s, sa, b, ba float64) float64 { return s * ba }},
		{driver.CompositeSourceOut, "source-out", func(s, sa, b, ba float64) float64 { return s * (1 - ba) }},
		{driver.CompositeDestinationIn, "destination-in", func(s, sa, b, ba float64) float64 { return b * sa }},
		{driver.CompositeDestinationAtop, "destination-atop", func(s, sa, b, ba float64) float64 { return b*sa + s*(1-ba) }},
	}
	background := driver.RGBA(0xc0d0e0, .5)
	clips := []struct {
		name string
		clip func(d *driver.Drawing)
	}{
		{"rectangle", func(d *driver.Drawing) { d.BeginPath().Rect(30, 20, 80, 70).Clip() }},
		{"rounded", func(d *driver.Drawing) { d.BeginPath().RoundRect(30, 20, 80, 70, 12).Clip() }},
	}
	for _, scale := range []int{1, 2} {
		play := func(draws ...func(d *driver.Drawing)) *image.RGBA {
			d := driver.NewDrawing(nil)
			for _, draw := range draws {
				draw(d)
			}
			return playMesh(d, width, height, scale, (*canvasPlayer).play)
		}
		fill := func(d *driver.Drawing) { d.SetFillColor(background).FillRect(0, 0, width, height) }
		back := play(fill)
		for _, s := range draws {
			alone := play(s.draw)
			for _, o := range operators {
				t.Run(fmt.Sprintf("%s %s at %dx", s.name, o.name, scale), func(t *testing.T) {
					var got [2]*image.RGBA
					for i, c := range clips {
						got[i] = play(fill, c.clip, func(d *driver.Drawing) { d.SetComposite(o.op) }, s.draw)
						if s.clipsOnly {
							continue
						}
						// Where every drawing covers the canvas.
						most, first := 0.0, image.Point{}
						for y := 38 * scale; y < 72*scale; y++ {
							for x := 50 * scale; x < 95*scale; x++ {
								n := got[i].PixOffset(x, y)
								for ch := range 4 {
									v := func(img *image.RGBA, ch int) float64 { return float64(img.Pix[n+ch]) / 255 }
									want := o.mix(v(alone, ch), v(alone, 3), v(back, ch), v(back, 3))
									if off := math.Abs(v(got[i], ch)-want) * 255; off > most {
										most, first = off, image.Pt(x, y)
									}
								}
							}
						}
						if most > 2.5 {
							t.Errorf("in the %s clip, %v is %.0f levels off", c.name, first, most)
						}
					}
					// The clips differ only at the corners.
					count, most := 0, 0
					for y := range height * scale {
						for x := range width * scale {
							if (x < 43*scale || x >= 97*scale) && (y < 33*scale || y >= 77*scale) {
								continue
							}
							n := got[0].PixOffset(x, y)
							for ch := range 4 {
								if off := int(got[0].Pix[n+ch]) - int(got[1].Pix[n+ch]); off < -2 || off > 2 {
									count, most = count+1, max(most, off, -off)
								}
							}
						}
					}
					if count > 0 {
						t.Errorf("%d channels differ between the clips away from the corners, by up to %d levels", count, most)
					}
				})
			}
		}
	}
}

// TestCompositesKeepShadingInPlaceInClips does the same for an image that a shader draws.
func TestCompositesKeepShadingInPlaceInClips(t *testing.T) {
	(*window)(nil).EnableCanvasShaders()
	if startHeadlessCanvasGL() == nil {
		t.Skip("no headless GL context for canvases")
	}
	ir, err := shader.CompileFragment([]byte(canvastest.TurnShader))
	if err != nil {
		t.Fatal(err)
	}
	pixels := image.NewRGBA(image.Rect(0, 0, 90, 90))
	for y := range 90 {
		for x := range 90 {
			pixels.SetRGBA(x, y, color.RGBA{R: uint8(2 * x), G: uint8(2 * y), B: 90, A: 190})
		}
	}
	for _, op := range []driver.CompositeOp{driver.CompositeSourceIn, driver.CompositeSourceOut, driver.CompositeDestinationIn, driver.CompositeDestinationAtop} {
		var got [2]*image.RGBA
		for i, radius := range []float32{0, 12} {
			d := driver.NewDrawing(nil).SetFillColor(driver.RGBA(0xc0d0e0, .5)).FillRect(0, 0, 160, 120)
			d.BeginPath().RoundRect(30, 20, 80, 70, radius).Clip().SetComposite(op)
			d.SetShader(driver.NewShaderPaint(&driver.Shader{Program: &driver.ShaderProgram{IR: ir}})).DrawImage(driver.ImageSource{Pixels: pixels}, 20, 10)
			if got[i], err = RenderDrawing(d, driver.Size{Width: 160, Height: 120}, 1); err != nil {
				t.Fatal(err)
			}
		}
		for y := 33; y < 77; y++ {
			for x := 43; x < 97; x++ {
				a, b := got[0].RGBAAt(x, y), got[1].RGBAAt(x, y)
				if max(a.R, b.R)-min(a.R, b.R) > 2 || max(a.G, b.G)-min(a.G, b.G) > 2 || max(a.A, b.A)-min(a.A, b.A) > 2 {
					t.Fatalf("with operator %d, pixel %d,%d is %v in the rounded clip and %v in the rectangle", op, x, y, b, a)
				}
			}
		}
	}
}

// TestCopyReplacesUnderFadedShading draws a shaded image with copy and an alpha over a background and over nothing, which show the same.
func TestCopyReplacesUnderFadedShading(t *testing.T) {
	(*window)(nil).EnableCanvasShaders()
	if startHeadlessCanvasGL() == nil {
		t.Skip("no headless GL context for canvases")
	}
	ir, err := shader.CompileFragment([]byte(canvastest.TurnShader))
	if err != nil {
		t.Fatal(err)
	}
	pixels := image.NewRGBA(image.Rect(0, 0, 40, 40))
	for i := range pixels.Pix {
		pixels.Pix[i] = 180
	}
	var got [2]color.RGBA
	for i, under := range []float32{0, .5} {
		d := driver.NewDrawing(nil).SetFillColor(driver.RGBA(0xc0d0e0, under)).FillRect(0, 0, 60, 60).SetAlpha(.6).SetComposite(driver.CompositeCopy)
		d.SetShader(driver.NewShaderPaint(&driver.Shader{Program: &driver.ShaderProgram{IR: ir}})).DrawImage(driver.ImageSource{Pixels: pixels}, 10, 10)
		img, err := RenderDrawing(d, driver.Size{Width: 60, Height: 60}, 1)
		if err != nil {
			t.Fatal(err)
		}
		got[i] = img.RGBAAt(30, 30)
	}
	if got[0] != got[1] || got[0].A < 100 {
		t.Errorf("the image is %v over a background, want %v as over nothing", got[1], got[0])
	}
}
