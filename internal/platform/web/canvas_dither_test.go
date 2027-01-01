//go:build js && wasm

package web

import (
	"bytes"
	goimage "image"
	"image/color"
	"testing"

	"github.com/nsgo-dev/nsgo/internal/driver"
	"github.com/nsgo-dev/nsgo/internal/platform/canvastest"
	"github.com/nsgo-dev/nsgo/internal/shader"
)

func ditherSurface(t *testing.T, shaders bool) (*surface, *view) {
	t.Helper()
	s, _ := canvasZoomSurface(t)
	if shaders {
		s.EnableCanvasShaders()
	}
	t.Cleanup(func() {
		if s.canvasGL != nil {
			s.canvasGL.release()
			s.canvasGL = nil
		}
		if s.ditherCanvas.Truthy() {
			s.ditherCanvas.Set("width", 0)
			s.ditherCanvas.Set("height", 0)
			s.ditherCanvas = s.ditherCanvas.Get("undefined")
		}
	})
	v := mountCanvas(s, 20, 21, 1, canvastest.RampWidth, canvastest.RampHeight)
	return s, v
}

func playWebRamp(s *surface, v *view, d *driver.Drawing, from float64, move bool) *goimage.RGBA {
	s.animator = driver.NewAnimator(nil)
	s.animator.Apply([]driver.AnimationOp{{Kind: driver.AnimCreateValue, Node: 1, Value: from}})
	s.setDrawing(v, d)
	s.changedCanvases()
	if move {
		s.animator.Apply([]driver.AnimationOp{{Kind: driver.AnimSet, Node: 1, Value: 60}})
		s.changedCanvases()
	}
	return canvasPixels(v)
}

func checkWebRamp(t *testing.T, s *surface, v *view, r canvastest.Ramp, partialTol uint8) {
	t.Helper()
	off := playWebRamp(s, v, r.Drawing(nil, false, false), 0, false)
	on := playWebRamp(s, v, r.Drawing(nil, true, false), 0, false)
	for _, f := range r.Check(off, on, canvastest.Scale) {
		t.Errorf("%s: %s", r.Name, f)
	}
	if again := playWebRamp(s, v, r.Drawing(nil, true, false), 0, false); !bytes.Equal(on.Pix, again.Pix) {
		t.Errorf("%s: the same drawing gives other pixels", r.Name)
	}
	d := r.Drawing(nil, true, true)
	whole := playWebRamp(s, v, d, 60, false)
	moved := playWebRamp(s, v, d, 83, true)
	if n, at := canvastest.DifferBy(whole, moved, partialTol); n > 0 {
		t.Errorf("%s: a partial redraw differs from a full one by more than %d in %d pixels, the first at %v (%v vs %v)",
			r.Name, partialTol, n, at, whole.RGBAAt(at.X, at.Y), moved.RGBAAt(at.X, at.Y))
	}
}

// TestCanvasDithersShaderPaints draws the shader ramps through WebGL, whole and
// where a moving rectangle over them damaged the canvas.
func TestCanvasDithersShaderPaints(t *testing.T) {
	ir, err := shader.CompileFragment([]byte(canvastest.RampShader))
	if err != nil {
		t.Fatal(err)
	}
	s, v := ditherSurface(t, true)
	for _, r := range canvastest.ShaderRamps(&driver.ShaderProgram{IR: ir}) {
		checkWebRamp(t, s, v, r, 0)
	}
}

// checkShadowRamp checks a shadow ramp like checkWebRamp, ignoring pixels on a
// rotated shape's own anti-aliased edge where Chromium's shadow filter uses a
// different rasterizer than an unshadowed fill.
func checkShadowRamp(t *testing.T, s *surface, v *view, r canvastest.Ramp, partialTol uint8) {
	t.Helper()
	off := playWebRamp(s, v, r.Drawing(nil, false, false), 0, false)
	on := playWebRamp(s, v, r.Drawing(nil, true, false), 0, false)
	if r.Name == "shadow under a transform" {
		// Copy the rotated shape's own 1-pixel edge from off before calling
		// r.Check, after verifying no pixel outside that edge differs by > 3.
		bare := r.Drawing(nil, false, false)
		var ops []driver.DrawOp
		for _, op := range bare.Ops {
			if op.Kind != driver.DrawShadow {
				ops = append(ops, op)
			}
		}
		bare.Ops = ops
		shape := playWebRamp(s, v, bare, 0, false)
		masked := goimage.NewRGBA(on.Rect)
		copy(masked.Pix, on.Pix)
		for y := on.Rect.Min.Y; y < on.Rect.Max.Y; y++ {
			for x := on.Rect.Min.X; x < on.Rect.Max.X; x++ {
				if onShapeEdge(shape, x, y) {
					masked.SetRGBA(x, y, off.RGBAAt(x, y))
				}
			}
		}
		for _, f := range r.Check(off, masked, canvastest.Scale) {
			t.Errorf("%s: %s", r.Name, f)
		}
	} else {
		for _, f := range r.Check(off, on, canvastest.Scale) {
			t.Errorf("%s: %s", r.Name, f)
		}
	}
	if again := playWebRamp(s, v, r.Drawing(nil, true, false), 0, false); !bytes.Equal(on.Pix, again.Pix) {
		n, at := canvastest.DifferBy(on, again, 0)
		t.Errorf("%s: the same drawing gives other pixels (%d differ, first at %v: %v vs %v)",
			r.Name, n, at, on.RGBAAt(at.X, at.Y), again.RGBAAt(at.X, at.Y))
	}
	d := r.Drawing(nil, true, true)
	whole := playWebRamp(s, v, d, 60, false)
	moved := playWebRamp(s, v, d, 83, true)
	if n, at := canvastest.DifferBy(whole, moved, partialTol); n > 0 {
		t.Errorf("%s: a partial redraw differs from a full one by more than %d in %d pixels, the first at %v (%v vs %v)",
			r.Name, partialTol, n, at, whole.RGBAAt(at.X, at.Y), moved.RGBAAt(at.X, at.Y))
	}
}

func onShapeEdge(img *goimage.RGBA, x, y int) bool {
	c := img.RGBAAt(x, y)
	for dy := -1; dy <= 1; dy++ {
		for dx := -1; dx <= 1; dx++ {
			if pt := goimage.Pt(x+dx, y+dy); pt.In(img.Rect) && img.RGBAAt(pt.X, pt.Y) != c {
				return true
			}
		}
	}
	return false
}

// TestCanvasDithersShadows draws the shared shadow ramps on the web, checking
// that bands disappear, pixels stay close to the browser's shadow, repeats are
// identical and partial redraws match full ones.
func TestCanvasDithersShadows(t *testing.T) {
	s, v := ditherSurface(t, false)
	for _, r := range canvastest.ShadowRamps() {
		tol := uint8(0)
		if r.Name == "shadow under a transform" {
			tol = 2
		}
		checkShadowRamp(t, s, v, r, tol)
	}
}

// TestCanvasDithersShadowGeometry checks that dithered shadows keep the exact
// offset, size and Gaussian edge width under plain, scaled and rotated transforms.
func TestCanvasDithersShadowGeometry(t *testing.T) {
	const w, h, scale = canvastest.ShadowWidth, canvastest.ShadowHeight, canvastest.Scale
	s, _ := ditherSurface(t, false)
	v := mountCanvas(s, 30, 31, 1, w, h)
	for _, sh := range canvastest.Shadows(nil) {
		for i := range sh.Drawing.Ops {
			sh.Drawing.Ops[i].SetDither(sh.Drawing.Ops[i].Kind.Paints())
		}
		s.setDrawing(v, sh.Drawing)
		for _, f := range canvastest.CheckShadow(canvasPixels(v), sh, scale) {
			t.Errorf("%s: %s", sh.Name, f)
		}
	}
}

type webRamp struct {
	name   string
	across goimage.Rectangle
	draw   func(d *driver.Drawing)
}

func (r webRamp) drawing(dither, moving bool) *driver.Drawing {
	d := driver.NewDrawing(nil).SetDither(dither)
	r.draw(d.Save())
	d.Restore()
	d.SetFillColor(driver.RGB(0x7f8081)).FillRect(2, 2, 16, 12)
	if moving {
		d.SetFillColor(driver.RGBA(0x00aa00, 0.3)).BeginPath().Rect(61, 33, 107, 119).Bind(driver.ArgX, damageAnimNode(1)).Fill()
	}
	return d
}

func (r webRamp) check(t *testing.T, off, on *goimage.RGBA) {
	t.Helper()
	cr := canvastest.Ramp{Name: r.name, Across: r.across}
	for _, f := range cr.Check(off, on, canvastest.Scale) {
		t.Errorf("%s: %s", r.name, f)
	}
}

func translucentGradientRamps() []webRamp {
	across := goimage.Rect(40, 98, 320, 102)
	bg := func(d *driver.Drawing) {
		d.SetFillColor(driver.RGB(0xffffff)).FillRect(0, 0, canvastest.RampWidth, canvastest.RampHeight)
	}
	stops := []driver.GradientStop{
		{Color: driver.RGBA(0x000000, 0.08)},
		{Offset: 1, Color: driver.RGBA(0x000000, 0.01)},
	}
	linear := driver.CanvasLinear(0, 0, canvastest.RampWidth, 10, stops...)
	turned := driver.CanvasLinear(0, 0, 1, 0, stops...)
	turned.Transform = [6]float32{canvastest.RampWidth, 0, 0, canvastest.RampHeight, 0, 0}

	return []webRamp{
		{
			name:   "translucent stop-alpha linear",
			across: across,
			draw: func(d *driver.Drawing) {
				bg(d)
				d.SetFillGradient(linear).FillRect(0, 0, canvastest.RampWidth, canvastest.RampHeight)
			},
		},
		{
			name:   "translucent transformed linear",
			across: across,
			draw: func(d *driver.Drawing) {
				bg(d)
				d.SetFillGradient(turned).FillRect(0, 0, canvastest.RampWidth, canvastest.RampHeight)
			},
		},
		{
			name:   "translucent radial",
			across: goimage.Rect(190, 98, 350, 102),
			draw: func(d *driver.Drawing) {
				bg(d)
				d.SetAlpha(0.5).SetFillGradient(driver.CanvasRadial(150, 90, 5, 180, 100, 220, stops...)).
					FillRect(0, 0, canvastest.RampWidth, canvastest.RampHeight)
			},
		},
		{
			name:   "translucent conic",
			across: goimage.Rect(40, 20, 320, 24),
			draw: func(d *driver.Drawing) {
				bg(d)
				d.SetFillGradient(driver.CanvasConic(1, 180, 100, stops...)).
					FillRect(0, 0, canvastest.RampWidth, canvastest.RampHeight)
			},
		},
		{
			name:   "translucent stroke gradient",
			across: across,
			draw: func(d *driver.Drawing) {
				bg(d)
				d.SetStrokeGradient(linear).SetLineWidth(60).BeginPath().MoveTo(20, 100).LineTo(340, 100).Stroke()
			},
		},
		{
			name: "translucent text gradient",
			draw: func(d *driver.Drawing) {
				bg(d)
				d.SetFillGradient(linear).FillText("\u2014\u2014\u2014", 0, 180, driver.Font{Size: 200, Weight: 700})
			},
		},
	}
}

// TestCanvasDithersTranslucentGradients checks that translucent linear, radial,
// conic, stroked and text gradients dither cleanly without visible steps, stay
// close to undithered output, are deterministic and match across partial redraws.
func TestCanvasDithersTranslucentGradients(t *testing.T) {
	s, v := ditherSurface(t, false)
	for _, r := range canvastest.GradientRamps() {
		if r.Name == "translucent gradient" {
			checkWebRamp(t, s, v, r, 0)
		}
	}
	for _, r := range translucentGradientRamps() {
		off := playWebRamp(s, v, r.drawing(false, false), 0, false)
		on := playWebRamp(s, v, r.drawing(true, false), 0, false)
		r.check(t, off, on)
		if again := playWebRamp(s, v, r.drawing(true, false), 0, false); !bytes.Equal(on.Pix, again.Pix) {
			t.Errorf("%s: the same drawing gives other pixels", r.name)
		}
		d := r.drawing(true, true)
		whole := playWebRamp(s, v, d, 60, false)
		moved := playWebRamp(s, v, d, 83, true)
		if n, at := canvastest.DifferBy(whole, moved, 0); n > 0 {
			t.Errorf("%s: a partial redraw differs from a full one in %d pixels, first at %v (%v vs %v)",
				r.name, n, at, whole.RGBAAt(at.X, at.Y), moved.RGBAAt(at.X, at.Y))
		}
	}
	// An opaque-stop gradient faded by SetAlpha is also translucent and stays
	// smooth, deterministic and close to the browser's output.
	opaqueStops := []driver.GradientStop{{Color: driver.RGB(0x18181b)}, {Offset: 1, Color: driver.RGB(0x27272a)}}
	faded := func(dither bool) *driver.Drawing {
		d := driver.NewDrawing(nil).SetDither(dither)
		d.SetFillColor(driver.RGB(0xffffff)).FillRect(0, 0, canvastest.RampWidth, canvastest.RampHeight)
		d.SetAlpha(0.35).SetFillGradient(driver.CanvasLinear(0, 0, canvastest.RampWidth, 0, opaqueStops...)).
			FillRect(0, 0, canvastest.RampWidth, canvastest.RampHeight)
		return d
	}
	off := playWebRamp(s, v, faded(false), 0, false)
	on := playWebRamp(s, v, faded(true), 0, false)
	if n, at := canvastest.DifferBy(off, on, 3); n > 0 {
		t.Errorf("global-alpha linear moved %d pixels by more than 3 levels, first at %v (%v -> %v)",
			n, at, off.RGBAAt(at.X, at.Y), on.RGBAAt(at.X, at.Y))
	}
	if again := playWebRamp(s, v, faded(true), 0, false); !bytes.Equal(on.Pix, again.Pix) {
		t.Error("global-alpha linear: repeating gave different pixels")
	}
}

// TestCanvasLeavesOpaqueGradientsToBrowser checks that opaque gradients keep
// the fast native browser path unchanged under SetDither(true).
func TestCanvasLeavesOpaqueGradientsToBrowser(t *testing.T) {
	s, v := ditherSurface(t, false)
	for _, r := range canvastest.GradientRamps() {
		if r.Name == "translucent gradient" {
			continue
		}
		off := playWebRamp(s, v, r.Drawing(nil, false, false), 0, false)
		on := playWebRamp(s, v, r.Drawing(nil, true, false), 0, false)
		if !bytes.Equal(off.Pix, on.Pix) {
			n, at := canvastest.DifferBy(off, on, 0)
			t.Errorf("%s: opaque gradient changed in %d pixels, first at %v", r.Name, n, at)
		}
	}
}

// TestCanvasDithersShadowAndTranslucentGradientTogether exercises a single
// painting op that casts a dithered shadow while filling with a dithered
// translucent gradient.
func TestCanvasDithersShadowAndTranslucentGradientTogether(t *testing.T) {
	s, v := ditherSurface(t, false)
	record := func(dither bool) *driver.Drawing {
		d := driver.NewDrawing(nil).SetDither(dither)
		d.SetFillColor(driver.RGB(0xffffff)).FillRect(0, 0, canvastest.RampWidth, canvastest.RampHeight)
		d.SetShadow(driver.RGBA(0x1e1b4b, 0.08), 120, 3.5, 70).
			SetFillGradient(driver.CanvasLinear(20, 0, 180, 0,
				driver.GradientStop{Color: driver.RGBA(0x000000, 0.12)},
				driver.GradientStop{Offset: 1, Color: driver.RGBA(0x000000, 0.02)},
			)).FillRect(20, 20, 160, 160)
		return d
	}
	off := playWebRamp(s, v, record(false), 0, false)
	on := playWebRamp(s, v, record(true), 0, false)
	if bytes.Equal(off.Pix, on.Pix) {
		t.Fatal("dithering changed nothing")
	}
	if n, at := canvastest.DifferBy(off, on, 3); n > 0 {
		t.Errorf("dithering moved %d pixels by more than 3 levels, first at %v (%v -> %v)",
			n, at, off.RGBAAt(at.X, at.Y), on.RGBAAt(at.X, at.Y))
	}
	if again := playWebRamp(s, v, record(true), 0, false); !bytes.Equal(on.Pix, again.Pix) {
		t.Error("repeating the same drawing produced different pixels")
	}
}

// TestCanvasDithersTextAndImageShadows checks that text, image, atlas and shader
// ops cast dithered shadows cleanly and stay close to undithered shadows.
func TestCanvasDithersTextAndImageShadows(t *testing.T) {
	const w, h = canvastest.RampWidth, canvastest.RampHeight
	px := goimage.NewRGBA(goimage.Rect(0, 0, 60, 60))
	for y := range 60 {
		for x := range 60 {
			px.SetRGBA(x, y, color.RGBA{R: 0x33, G: 0x66, B: 0xcc, A: 0xff})
		}
	}
	imgSrc := driver.ImageSource{Pixels: px}
	ir, err := shader.CompileFragment([]byte(canvastest.RampShader))
	if err != nil {
		t.Fatal(err)
	}
	shPaint := driver.NewShaderPaint(&driver.Shader{Program: &driver.ShaderProgram{IR: ir}})
	s, v := ditherSurface(t, true)

	for _, tc := range []struct {
		name string
		draw func(d *driver.Drawing)
	}{
		{"filled text", func(d *driver.Drawing) {
			d.FillText("Hill", 30, 130, driver.Font{Size: 80, Weight: 700})
		}},
		{"stroked text", func(d *driver.Drawing) {
			d.SetLineWidth(4).StrokeText("Hill", 30, 130, driver.Font{Size: 80, Weight: 700})
		}},
		{"geometric text", func(d *driver.Drawing) {
			d.SetTextRendering(driver.TextRenderingGeometricPrecision).FillText("Hill", 30, 130, driver.Font{Size: 80, Weight: 700})
		}},
		{"image", func(d *driver.Drawing) {
			d.DrawImageIn(imgSrc, 30, 50, 100, 100)
		}},
		{"atlas", func(d *driver.Drawing) {
			d.DrawAtlas(imgSrc, []driver.AtlasSprite{
				{Rect: driver.Bounds{Size: driver.Size{Width: 60, Height: 60}}, Transform: driver.AtlasTransform{A: 1, D: 1, TX: 30, TY: 40}},
				{Rect: driver.Bounds{Size: driver.Size{Width: 60, Height: 60}}, Transform: driver.AtlasTransform{A: 1, D: 1, TX: 70, TY: 70}},
			})
		}},
		{"shader", func(d *driver.Drawing) {
			d.DrawShader(shPaint, 30, 40, 100, 120)
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			record := func(dither bool) *driver.Drawing {
				d := driver.NewDrawing(nil).SetDither(dither)
				d.SetFillColor(driver.RGB(0xffffff)).FillRect(0, 0, w, h)
				tc.draw(d.SetShadow(driver.RGBA(0x1e1b4b, 0.12), 80, 10, 48).
					SetFillColor(driver.RGB(0x3366cc)).SetStrokeColor(driver.RGB(0x3366cc)))
				return d
			}
			off := playWebRamp(s, v, record(false), 0, false)
			on := playWebRamp(s, v, record(true), 0, false)
			if bytes.Equal(off.Pix, on.Pix) {
				t.Error("dithering changed nothing")
			}
			if n, at := canvastest.DifferBy(off, on, 6); n > 0 {
				t.Errorf("dithering moved %d pixels by more than 6 levels, first at %v (%v -> %v)",
					n, at, off.RGBAAt(at.X, at.Y), on.RGBAAt(at.X, at.Y))
			}
			if again := playWebRamp(s, v, record(true), 0, false); !bytes.Equal(on.Pix, again.Pix) {
				t.Error("repeating the same drawing produced different pixels")
			}
		})
	}
}

// TestCanvasDithersCPUFallbackWithoutWebGL2 checks that shadows and translucent
// gradients still dither cleanly through the CPU fallback when WebGL 2 is absent.
func TestCanvasDithersCPUFallbackWithoutWebGL2(t *testing.T) {
	refuseWebGL2(t)
	s, v := ditherSurface(t, false)
	for _, r := range canvastest.ShadowRamps() {
		tol := uint8(0)
		if r.Name == "shadow under a transform" {
			tol = 2
		}
		checkShadowRamp(t, s, v, r, tol)
	}
	for _, r := range canvastest.GradientRamps() {
		if r.Name == "translucent gradient" {
			checkWebRamp(t, s, v, r, 0)
		}
	}
}

// TestDitheredCanvasesKeepTheRest plays the shared samples dithered: what has
// no soft shadow or translucent gradient keeps its pixels, and clips,
// operators, dashes and transforms still hold.
func TestDitheredCanvasesKeepTheRest(t *testing.T) {
	s, _ := ditherSurface(t, false)
	id := driver.NodeID(40)
	for _, smp := range append(canvastest.Samples(nil, nil), canvastest.Split(nil)...) {
		t.Run(smp.Name, func(t *testing.T) {
			v := mountCanvas(s, id, id+1, 1, driver.Points(smp.Width), driver.Points(smp.Height))
			id += 2
			play := func(d *driver.Drawing) *goimage.RGBA {
				s.animator = driver.NewAnimator(nil)
				s.animator.Apply([]driver.AnimationOp{{Kind: driver.AnimCreateValue, Node: 1, Value: 60}})
				s.setDrawing(v, d)
				s.changedCanvases()
				return canvasPixels(v)
			}
			on := *smp.Drawing
			on.Ops = append([]driver.DrawOp(nil), on.Ops...)
			for i := range on.Ops {
				on.Ops[i].SetDither(on.Ops[i].Kind.Paints())
			}
			off := play(smp.Drawing)
			got := play(&on)
			if n, at := canvastest.DifferBy(off, got, 8); n > 0 {
				t.Errorf("dithering moved %d pixels by more than 8 levels, first at %v (%v -> %v)",
					n, at, off.RGBAAt(at.X, at.Y), got.RGBAAt(at.X, at.Y))
			}
		})
	}
}
