//go:build windows

package windows

import (
	"bytes"
	"image"
	"image/png"
	"os"
	"strings"
	"testing"
	"unsafe"

	"github.com/nsgo-dev/nsgo/internal/driver"
	"github.com/nsgo-dev/nsgo/internal/platform/canvastest"
	"github.com/nsgo-dev/nsgo/internal/shader"
)

// playRamp plays d whole or, for one with a static part, from its lists, and
// then again within part, in points, unless it is empty.
func playRamp(t *testing.T, g *gfx, d *driver.Drawing, lists bool, part rectF) *image.RGBA {
	t.Helper()
	w := &window{scale: canvastest.Scale, animator: driver.NewAnimator(nil)}
	w.animator.Apply([]driver.AnimationOp{{Kind: driver.AnimCreateValue, Node: 1, Value: 60}})
	v := &view{id: 1, drawing: d}
	w.animator.BindCanvas(v.id, d.Slots)
	defer v.canvasCache.release()
	return drawImage(t, g, canvastest.RampWidth, canvastest.RampHeight, func(p *painter) {
		draw := func() {
			if lists {
				p.canvas(v, canvastest.RampWidth, canvastest.RampHeight)
			} else {
				p.playCanvas(v, w.animator.CanvasOps(v.id, d), canvastest.RampWidth, canvastest.RampHeight)
			}
		}
		draw()
		if part != (rectF{}) {
			p.pushClipRect(part)
			white := colorF{1, 1, 1, 1}
			p.dc.call(rtClear, uintptr(unsafe.Pointer(&white)))
			draw()
			p.pop()
		}
	}, w)
}

func checkRamp(t *testing.T, g *gfx, r canvastest.Ramp) {
	t.Helper()
	off := playRamp(t, g, r.Drawing(TextEngine{}, false, false), false, rectF{})
	on := playRamp(t, g, r.Drawing(TextEngine{}, true, false), false, rectF{})
	if dir := os.Getenv("NSGO_CANVAS_PNG"); dir != "" {
		for name, img := range map[string]*image.RGBA{"off": off, "on": on} {
			if f, err := os.Create(dir + "/windows-" + strings.ReplaceAll(r.Name, " ", "-") + "-" + name + ".png"); err == nil {
				png.Encode(f, img)
				f.Close()
			}
		}
	}
	for _, f := range r.Check(off, on, canvastest.Scale) {
		t.Errorf("%s: %s", r.Name, f)
	}
	if again := playRamp(t, g, r.Drawing(TextEngine{}, true, false), false, rectF{}); !bytes.Equal(on.Pix, again.Pix) {
		t.Errorf("%s: the same drawing gives other pixels", r.Name)
	}
	d := r.Drawing(TextEngine{}, true, true)
	if whole, lists := playRamp(t, g, d, false, rectF{}), playRamp(t, g, d, true, rectF{}); !bytes.Equal(whole.Pix, lists.Pix) {
		n, at := canvastest.DifferBy(whole, lists, 0)
		t.Errorf("%s: from its lists, %d pixels differ, the first at %v", r.Name, n, at)
	}
	// From a pixel off the pattern's period.
	if part := playRamp(t, g, d, false, rectF{81.5, 46.5, 305.5, 173.5}); !bytes.Equal(playRamp(t, g, d, false, rectF{}).Pix, part.Pix) {
		n, at := canvastest.DifferBy(playRamp(t, g, d, false, rectF{}), part, 0)
		t.Errorf("%s: a part drawn again differs by %d pixels, the first at %v", r.Name, n, at)
	}
}

// TestCanvasDithersShaderPaints draws the shader ramps through Direct3D, played
// whole, in part and from command lists.
func TestCanvasDithersShaderPaints(t *testing.T) {
	g, err := devices()
	if err != nil {
		t.Skip(err)
	}
	(*window)(nil).EnableCanvasShaders()
	ir, err := shader.CompileFragment([]byte(canvastest.RampShader))
	if err != nil {
		t.Fatal(err)
	}
	for _, r := range canvastest.ShaderRamps(&driver.ShaderProgram{IR: ir}) {
		checkRamp(t, g, r)
	}
}

// TestCanvasDithersShadowsAndGradients draws the shadow and gradient ramps
// dithered on Windows, played whole, in part and from command lists.
func TestCanvasDithersShadowsAndGradients(t *testing.T) {
	g, err := devices()
	if err != nil {
		t.Skip(err)
	}
	for _, r := range append(canvastest.ShadowRamps(), canvastest.GradientRamps()...) {
		t.Run(r.Name, func(t *testing.T) {
			checkRamp(t, g, r)
		})
	}
}

// TestCanvasDithersTextShadows casts the shadows of upright, italic, stroked,
// geometric-precision, gradient, emoji and transformed texts under SetDither.
func TestCanvasDithersTextShadows(t *testing.T) {
	g, err := devices()
	if err != nil {
		t.Skip(err)
	}
	const w, h = canvastest.RampWidth, canvastest.RampHeight
	italic := driver.Font{Size: 60, Italic: true}
	red, blue := driver.GradientStop{Color: driver.RGB(0xff0000)}, driver.GradientStop{Offset: 1, Color: driver.RGB(0x0000ff)}
	for _, c := range []struct {
		name string
		draw func(d *driver.Drawing)
	}{
		{"upright", func(d *driver.Drawing) { d.FillText("Hill", 30, 100, driver.Font{Size: 60, Weight: 700}) }},
		{"italic", func(d *driver.Drawing) { d.FillText("Hill", 30, 100, italic) }},
		{"stroked", func(d *driver.Drawing) { d.SetLineWidth(2).StrokeText("Hill", 30, 100, italic) }},
		{"outlines", func(d *driver.Drawing) {
			d.SetTextRendering(driver.TextRenderingGeometricPrecision).FillText("Hill", 30, 100, italic)
		}},
		{"gradient", func(d *driver.Drawing) {
			d.SetFillGradient(driver.CanvasLinear(0, 0, w, 0, red, blue)).FillText("Hill", 30, 100, italic)
		}},
		{"emoji", func(d *driver.Drawing) { d.FillText("😀a", 30, 100, driver.Font{Size: 60}) }},
		{"turned", func(d *driver.Drawing) {
			d.Translate(60, 40).Rotate(0.3).Scale(1.4, 0.9).FillText("Hill", 0, 60, italic)
		}},
	} {
		t.Run(c.name, func(t *testing.T) {
			record := func(dither bool) *driver.Drawing {
				d := driver.NewDrawing(TextEngine{}).SetDither(dither).SetFillColor(driver.RGB(0xffffff)).FillRect(0, 0, w, h)
				c.draw(d.SetShadow(driver.RGBA(0x000000, 0.5), 12, 40, 14).SetFillColor(driver.RGB(0x3366cc)).SetStrokeColor(driver.RGB(0x3366cc)))
				return d
			}
			d := record(true)
			off := playRamp(t, g, record(false), false, rectF{})
			on := playRamp(t, g, d, false, rectF{})
			if bytes.Equal(off.Pix, on.Pix) {
				t.Errorf("%s: dithering changed nothing", c.name)
			}
			if n, at := canvastest.DifferBy(off, on, 10); n > 0 {
				t.Errorf("%s: dithering moved %d pixels by more than 10 levels, the first at %v from %v to %v", c.name, n, at,
					off.RGBAAt(at.X, at.Y), on.RGBAAt(at.X, at.Y))
			}
			if lists := playRamp(t, g, d, true, rectF{}); !bytes.Equal(on.Pix, lists.Pix) {
				n, at := canvastest.DifferBy(on, lists, 0)
				t.Errorf("%s: from its lists, %d pixels differ, the first at %v", c.name, n, at)
			}
			if part := playRamp(t, g, d, false, rectF{81.5, 46.5, 305.5, 173.5}); !bytes.Equal(on.Pix, part.Pix) {
				n, at := canvastest.DifferBy(on, part, 0)
				t.Errorf("%s: a part drawn again differs by %d pixels, the first at %v", c.name, n, at)
			}
		})
	}
}

// TestDitheredShadowsKeepTheirSize checks that dithered shadows stay at the
// same offset and Gaussian blur width as undithered ones under transforms.
func TestDitheredShadowsKeepTheirSize(t *testing.T) {
	g, err := devices()
	if err != nil {
		t.Skip(err)
	}
	w := &window{scale: canvastest.Scale, animator: driver.NewAnimator(nil)}
	for _, s := range canvastest.Shadows(TextEngine{}) {
		for i := range s.Drawing.Ops {
			s.Drawing.Ops[i].SetDither(s.Drawing.Ops[i].Kind.Paints())
		}
		img := drawImage(t, g, canvastest.ShadowWidth, canvastest.ShadowHeight, func(p *painter) {
			p.canvas(&view{drawing: s.Drawing}, canvastest.ShadowWidth, canvastest.ShadowHeight)
		}, w)
		for _, f := range canvastest.CheckShadow(img, s, canvastest.Scale) {
			t.Errorf("%s: %s", s.Name, f)
		}
	}
}

// TestDitheredCanvasesKeepTheRest plays the shared samples dithered: what has
// no ramp keeps its pixels, and operators, clips and transforms still hold.
func TestDitheredCanvasesKeepTheRest(t *testing.T) {
	g, err := devices()
	if err != nil {
		t.Skip(err)
	}
	w := &window{scale: canvastest.Scale, animator: driver.NewAnimator(nil)}
	samples := append(canvastest.Samples(w, nil), canvastest.Split(w)...)
	for _, s := range samples {
		t.Run(s.Name, func(t *testing.T) {
			on := *s.Drawing
			on.Ops = append([]driver.DrawOp(nil), on.Ops...)
			for i := range on.Ops {
				on.Ops[i].SetDither(on.Ops[i].Kind.Paints())
			}
			draw := func(d *driver.Drawing) *image.RGBA {
				v := &view{id: 1, drawing: d}
				if len(d.Slots) > 0 {
					w.animator.Apply([]driver.AnimationOp{{Kind: driver.AnimCreateValue, Node: 1, Value: 60}})
					w.animator.BindCanvas(v.id, d.Slots)
				}
				defer v.canvasCache.release()
				return drawImage(t, g, s.Width, s.Height, func(p *painter) {
					p.canvas(v, float32(s.Width), float32(s.Height))
				}, w)
			}
			off, got := draw(s.Drawing), draw(&on)
			if n, at := canvastest.DifferBy(off, got, 10); n > 200 {
				t.Errorf("dithering moved %d pixels by more than 10 levels, the first at %v from %v to %v", n, at, off.RGBAAt(at.X, at.Y), got.RGBAAt(at.X, at.Y))
			}
		})
	}
}

// TestCanvasDitherUnderWorldTranslation verifies that a canvas placed at a
// non-zero offset in a window renders identically via direct play, command
// lists and partial redraws.
func TestCanvasDitherUnderWorldTranslation(t *testing.T) {
	g, err := devices()
	if err != nil {
		t.Skip(err)
	}
	const ox, oy = 13, 27
	const totalW, totalH = canvastest.RampWidth + 32, canvastest.RampHeight + 40
	for _, r := range append(canvastest.ShadowRamps()[:1], canvastest.GradientRamps()[:1]...) {
		t.Run(r.Name, func(t *testing.T) {
			d := r.Drawing(TextEngine{}, true, true)
			render := func(lists bool, part rectF) *image.RGBA {
				w := &window{scale: canvastest.Scale, animator: driver.NewAnimator(nil)}
				w.animator.Apply([]driver.AnimationOp{{Kind: driver.AnimCreateValue, Node: 1, Value: 60}})
				v := &view{id: 1, drawing: d}
				w.animator.BindCanvas(v.id, d.Slots)
				defer v.canvasCache.release()
				return drawImage(t, g, totalW, totalH, func(p *painter) {
					draw := func() {
						p.setTransform(translation(ox, oy))
						p.pushClipRect(rectF{0, 0, canvastest.RampWidth, canvastest.RampHeight})
						if lists {
							p.canvas(v, canvastest.RampWidth, canvastest.RampHeight)
						} else {
							p.playCanvas(v, w.animator.CanvasOps(v.id, d), canvastest.RampWidth, canvastest.RampHeight)
						}
						p.pop()
						p.setTransform(identity)
					}
					draw()
					if part != (rectF{}) {
						p.pushClipRect(part)
						white := colorF{1, 1, 1, 1}
						p.dc.call(rtClear, uintptr(unsafe.Pointer(&white)))
						draw()
						p.pop()
					}
				}, w)
			}
			whole := render(false, rectF{})
			if lists := render(true, rectF{}); !bytes.Equal(whole.Pix, lists.Pix) {
				n, at := canvastest.DifferBy(whole, lists, 0)
				t.Errorf("%s: from its lists, %d pixels differ, the first at %v", r.Name, n, at)
			}
			if part := render(false, rectF{ox + 81.5, oy + 46.5, ox + 305.5, oy + 173.5}); !bytes.Equal(whole.Pix, part.Pix) {
				n, at := canvastest.DifferBy(whole, part, 0)
				t.Errorf("%s: a part drawn again differs by %d pixels, the first at %v", r.Name, n, at)
			}
		})
	}
}

// TestCanvasDitherToggleKeepsUnditheredUnchanged verifies that SetDither(false)
// and Restore keep shadows and gradients identical to a drawing that never
// enabled dithering.
func TestCanvasDitherToggleKeepsUnditheredUnchanged(t *testing.T) {
	g, err := devices()
	if err != nil {
		t.Skip(err)
	}
	stops := []driver.GradientStop{{Color: driver.RGB(0x18181b)}, {Offset: 1, Color: driver.RGB(0x27272a)}}
	drawOff := func(d *driver.Drawing) {
		d.SetFillColor(driver.RGB(0xffffff)).FillRect(0, 0, canvastest.RampWidth, canvastest.RampHeight)
		d.SetFillGradient(driver.CanvasLinear(0, 0, canvastest.RampWidth, 10, stops...)).FillRect(0, 0, canvastest.RampWidth, 90)
		d.SetShadow(driver.RGBA(0x1e1b4b, 0.08), 60, 4, 50).SetFillColor(driver.RGB(0x3366cc)).FillRect(20, 110, 100, 60)
	}
	plain := driver.NewDrawing(TextEngine{})
	drawOff(plain)
	toggled := driver.NewDrawing(TextEngine{})
	toggled.Save().SetDither(true).Restore()
	toggled.SetDither(true).SetDither(false)
	drawOff(toggled)
	gotPlain := playRamp(t, g, plain, false, rectF{})
	gotToggled := playRamp(t, g, toggled, false, rectF{})
	if !bytes.Equal(gotPlain.Pix, gotToggled.Pix) {
		n, at := canvastest.DifferBy(gotPlain, gotToggled, 0)
		t.Errorf("SetDither(false) differed from plain drawing by %d pixels, first at %v", n, at)
	}
}

// TestRenderDrawingDithersShadowsAndGradients verifies that windowless
// RenderDrawing dithers shadows and gradients under SetDither(true).
func TestRenderDrawingDithersShadowsAndGradients(t *testing.T) {
	size := driver.Size{Width: canvastest.RampWidth, Height: canvastest.RampHeight}
	for _, r := range append(canvastest.ShadowRamps()[:1], canvastest.GradientRamps()[:1]...) {
		t.Run(r.Name, func(t *testing.T) {
			off, err := RenderDrawing(r.Drawing(TextEngine{}, false, false), size, canvastest.Scale)
			if err != nil {
				t.Skip(err)
			}
			on, err := RenderDrawing(r.Drawing(TextEngine{}, true, false), size, canvastest.Scale)
			if err != nil {
				t.Fatal(err)
			}
			for _, f := range r.Check(off, on, canvastest.Scale) {
				t.Errorf("%s: %s", r.Name, f)
			}
		})
	}
}

// BenchmarkCanvasDither plays a page-sized gradient and a large card's shadow
// with dithering off and on.
func BenchmarkCanvasDither(b *testing.B) {
	g, err := devices()
	if err != nil {
		b.Skip(err)
	}
	stops := []driver.GradientStop{{Color: driver.RGB(0x18181b)}, {Offset: 1, Color: driver.RGB(0x27272a)}}
	fill := func(g *driver.CanvasGradient) func(d *driver.Drawing) {
		return func(d *driver.Drawing) { d.SetFillGradient(g).FillRect(0, 0, 960, 540) }
	}
	for _, c := range []struct {
		name string
		draw func(d *driver.Drawing)
	}{
		{"linear", fill(driver.CanvasLinear(0, 0, 960, 540, stops...))},
		{"radial", fill(driver.CanvasRadial(480, 270, 0, 480, 270, 500, stops...))},
		{"conic", fill(driver.CanvasConic(0, 480, 270, stops...))},
		{"shadow", func(d *driver.Drawing) {
			d.SetShadow(driver.RGBA(0x000000, 0.2), 0, 8, 24).FillRect(320, 170, 320, 200)
		}},
		{"wide-shadow", func(d *driver.Drawing) {
			d.SetShadow(driver.RGBA(0x000000, 0.2), 0, 20, 80).FillRect(180, 120, 600, 300)
		}},
	} {
		for _, dither := range []bool{false, true} {
			name := c.name + "/off"
			if dither {
				name = c.name + "/on"
			}
			b.Run(name, func(b *testing.B) {
				const scale = 2
				const width, height = 960, 540
				pw, ph := uint32(width*scale), uint32(height*scale)
				props := bitmapProperties1{format: dxgiFormatBGRA, alphaMode: d2dAlphaPremultiplied, dpiX: 96 * scale,
					dpiY: 96 * scale, options: d2dBitmapTarget}
				var target, syncBmp *comObject
				if failed(g.dc.callSize(dcCreateBitmap, pw, ph, 0, 0, uintptr(unsafe.Pointer(&props)), uintptr(unsafe.Pointer(&target)))) {
					b.Fatal("no target bitmap")
				}
				defer target.release()
				syncProps := bitmapProperties1{format: dxgiFormatBGRA, alphaMode: d2dAlphaPremultiplied, dpiX: 96 * scale,
					dpiY: 96 * scale, options: d2dBitmapCPURead | d2dBitmapCannotDraw}
				if failed(g.dc.callSize(dcCreateBitmap, 1, 1, 0, 0, uintptr(unsafe.Pointer(&syncProps)), uintptr(unsafe.Pointer(&syncBmp)))) {
					b.Fatal("no sync bitmap")
				}
				defer syncBmp.release()
				w := &window{scale: scale, animator: driver.NewAnimator(nil)}
				d := driver.NewDrawing(nil).SetDither(dither)
				c.draw(d)
				v := &view{drawing: d}
				g.dc.call(dcSetTarget, target.ptr())
				g.dc.callF(rtSetDpi, 0b11, f32(96*scale), f32(96*scale))
				for b.Loop() {
					g.dc.call(rtBeginDraw)
					p := newPainter(w, g)
					p.setTransform(identity)
					p.playCanvas(v, d.Ops, width, height)
					p.release()
					if hr := g.dc.call(rtEndDraw, 0, 0); failed(hr) {
						b.Fatal(hresultError("EndDraw", hr))
					}
				}
				b.StopTimer()
				g.dc.call(dcSetTarget, 0)
				// Drain queued GPU/WARP work so asynchronous frames from this
				// sub-benchmark do not stall the next sub-benchmark's readback.
				one := rectU{0, 0, 1, 1}
				syncBmp.call(bitmapCopyFromBitmap, 0, target.ptr(), uintptr(unsafe.Pointer(&one)))
				var mapped struct {
					pitch uint32
					bits  *byte
				}
				if !failed(syncBmp.call(bitmapMap, d2dMapRead, uintptr(unsafe.Pointer(&mapped)))) {
					syncBmp.call(bitmapUnmap)
				}
			})
		}
	}
}
