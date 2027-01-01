//go:build linux && !android

package linux

import (
	"image"
	"image/color"
	"math"
	"testing"

	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/internal/driver"
)

// TestCanvasReplaysIntoTheSurface plays a recorded drawing into an image
// surface and reads the pixels back.
func TestCanvasReplaysIntoTheSurface(t *testing.T) {
	if err := openLibs(); err != nil {
		t.Skip(err)
	}
	surface := cairoImageSurfaceCreate(0, 40, 40)
	defer cairoSurfaceDestroy(surface)
	cr := cairoCreate(surface)
	defer cairoDestroy(cr)
	d := &driver.Drawing{}
	d.SetFillColor(driver.RGB(0x00ff00))
	d.FillRect(10, 10, 20, 20)
	(&window{animator: driver.NewAnimator(nil)}).playCanvas(&view{drawing: d}, cr, rect{w: 40, h: 40})
	cairoSurfaceFlush(surface)
	data, stride := cairoImageSurfaceGetData(surface), int(cairoImageSurfaceGetStride(surface))
	if got := pixelAt(data, stride, 20, 20); got[1] != 0xff || got[0] != 0 || got[2] != 0 {
		t.Fatalf("filled pixel = %v, want green", got)
	}
	if got := pixelAt(data, stride, 5, 5); got[3] != 0 {
		t.Fatalf("outside pixel = %v, want transparent", got)
	}
}

// TestImageDrawsItsPixels draws a decoded picture into an image surface.
func TestImageDrawsItsPixels(t *testing.T) {
	if err := openLibs(); err != nil {
		t.Skip(err)
	}
	surface := cairoImageSurfaceCreate(0, 20, 20)
	defer cairoSurfaceDestroy(surface)
	cr := cairoCreate(surface)
	defer cairoDestroy(cr)
	pix := make([]byte, 4*4*4)
	for i := 0; i < len(pix); i += 4 {
		pix[i+2], pix[i+3] = 0xff, 0xff // red and opaque, in premultiplied BGRA
	}
	v := &view{
		image:  &driver.ImageConfig{ResizeMode: driver.Stretch},
		source: imageSlot{pic: &picture{width: 4, height: 4, pix: pix}},
	}
	p := &painter{w: &window{}, cr: cr}
	p.drawImage(v, 0, rect{w: 20, h: 20})
	cairoSurfaceFlush(surface)
	data, stride := cairoImageSurfaceGetData(surface), int(cairoImageSurfaceGetStride(surface))
	if got := pixelAt(data, stride, 10, 10); got[2] != 0xff || got[0] != 0 || got[1] != 0 {
		t.Fatalf("picture pixel = %v, want red", got)
	}
}

// halfClear returns w by h pixels whose left half is transparent and right half c, premultiplied as image.RGBA is, as the core copies them.
func halfClear(w, h int, c color.RGBA) *image.RGBA {
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	for y := range h {
		for x := w / 2; x < w; x++ {
			img.SetRGBA(x, y, c)
		}
	}
	return img
}

// TestPixelsDrawWithTheirAlphaAndSwapInPlace shows an image view's pixels over blue: the transparent half shows the blue, and a new version replaces the frame with none blank in between.
func TestPixelsDrawWithTheirAlphaAndSwapInPlace(t *testing.T) {
	if err := openLibs(); err != nil {
		t.Skip(err)
	}
	surface := cairoImageSurfaceCreate(0, 40, 20)
	defer cairoSurfaceDestroy(surface)
	cr := cairoCreate(surface)
	defer cairoDestroy(cr)
	w := &window{}
	v := &view{}
	draw := func() {
		cairoSetSourceRGBA(cr, 0, 0, 1, 1)
		cairoPaint(cr)
		(&painter{w: w, cr: cr}).drawImage(v, 0, rect{w: 40, h: 20})
		cairoSurfaceFlush(surface)
	}
	red := halfClear(40, 20, color.RGBA{R: 0xff, A: 0xff})
	if w.setImage(v, &driver.ImageConfig{Source: driver.ImageSource{Pixels: red, Version: 1}, ResizeMode: driver.Stretch}) {
		t.Fatal("pixels asked for a load")
	}
	draw()
	data, stride := cairoImageSurfaceGetData(surface), int(cairoImageSurfaceGetStride(surface))
	if got := pixelAt(data, stride, 5, 10); got[0] != 0xff || got[2] != 0 {
		t.Fatalf("transparent half = %v, want the blue under it", got)
	}
	if got := pixelAt(data, stride, 35, 10); got[2] != 0xff || got[0] != 0 {
		t.Fatalf("opaque half = %v, want red", got)
	}
	green := halfClear(40, 20, color.RGBA{G: 0xff, A: 0xff})
	w.setImage(v, &driver.ImageConfig{Source: driver.ImageSource{Pixels: green, Version: 2}, ResizeMode: driver.Stretch})
	if v.source.pic == nil || v.source.load != nil || v.source.fade != 0 {
		t.Fatal("a new version blanked, loaded or faded")
	}
	draw()
	if got := pixelAt(data, stride, 35, 10); got[1] != 0xff || got[2] != 0 {
		t.Fatalf("second frame = %v, want green", got)
	}
}

// TestCanvasDrawsPixelsAtOnce draws pixels on a canvas the first time it plays, with no load to wait for.
func TestCanvasDrawsPixelsAtOnce(t *testing.T) {
	if err := openLibs(); err != nil {
		t.Skip(err)
	}
	surface := cairoImageSurfaceCreate(0, 40, 20)
	defer cairoSurfaceDestroy(surface)
	cr := cairoCreate(surface)
	defer cairoDestroy(cr)
	d := &driver.Drawing{}
	d.DrawImageIn(driver.ImageSource{Pixels: halfClear(4, 2, color.RGBA{R: 0xff, A: 0xff}), Version: 1}, 0, 0, 40, 20)
	(&window{animator: driver.NewAnimator(nil)}).playCanvas(&view{drawing: d}, cr, rect{w: 40, h: 20})
	cairoSurfaceFlush(surface)
	data, stride := cairoImageSurfaceGetData(surface), int(cairoImageSurfaceGetStride(surface))
	if got := pixelAt(data, stride, 27, 10); got[2] != 0xff || got[3] != 0xff {
		t.Fatalf("drawn pixel = %v, want red", got)
	}
	if got := pixelAt(data, stride, 5, 10); got[3] != 0 {
		t.Fatalf("transparent pixel = %v, want transparent", got)
	}
}

// layoutText prepares t with the engine thread's Pango and lays it out at
// width.
func layoutText(t *testing.T, w *window, text *driver.AttributedText, width driver.Points) *textLayout {
	t.Helper()
	p := w.Prepare(text)
	t.Cleanup(p.Release)
	size := p.Measure(width)
	if !width.IsAuto() {
		size.Width = width
	}
	return p.Layout(size).(*textLayout)
}

// drawText draws l into a new image surface of size and returns its
// pixels and stride.
func drawText(t *testing.T, l *textLayout, width, height int) (uintptr, int) {
	t.Helper()
	surface := cairoImageSurfaceCreate(0, int32(width), int32(height))
	cr := cairoCreate(surface)
	l.drawBackgrounds(cr, 0, 0)
	l.draw(cr, 0, 0)
	cairoSurfaceFlush(surface)
	t.Cleanup(func() {
		l.Release()
		cairoDestroy(cr)
		cairoSurfaceDestroy(surface)
	})
	return cairoImageSurfaceGetData(surface), int(cairoImageSurfaceGetStride(surface))
}

var textStyle = driver.TextStyle{Font: driver.Font{Size: 16}, Color: driver.RGB(0x000000)}

// TestFontSizesAreLogicalPixels measures a text's size in logical pixels, as a view's: Pango's point sizes would grow it by 96/72 at its default resolution. A 20-point M is under an em wide, so four fit in 80 points where they took about 92, and a line is under 30 points high where it was about 31. The span checks a span's size attribute and the canvas its font description.
func TestFontSizesAreLogicalPixels(t *testing.T) {
	if err := openLibs(); err != nil {
		t.Skip(err)
	}
	w := &window{}
	font := driver.Font{Family: "Sans", Size: 20}
	measure := func(text *driver.AttributedText) driver.Size {
		p := w.Prepare(text)
		defer p.Release()
		return p.Measure(driver.Auto)
	}
	if size := measure(&driver.AttributedText{Text: "MMMM", Style: driver.TextStyle{Font: font, Color: driver.RGB(0)}}); size.Width <= 40 || size.Width > 80 || size.Height > 30 {
		t.Errorf("20-point text measured %v; want it in logical pixels", size)
	}
	small := driver.TextStyle{Font: driver.Font{Family: "Sans", Size: 10}, Color: driver.RGB(0)}
	if size := measure(&driver.AttributedText{Text: "xxMMMM", Style: small, Spans: []driver.TextSpan{{Start: 2, End: 6, Style: driver.TextStyle{Font: font, Color: driver.RGB(0)}}}}); size.Width > 80+20 || size.Height > 30 {
		t.Errorf("a 20-point span measured %v; want it in logical pixels", size)
	}

	surface := cairoImageSurfaceCreate(0, 1, 1)
	cr := cairoCreate(surface)
	defer func() { cairoDestroy(cr); cairoSurfaceDestroy(surface) }()
	p := &canvasPlayer{cr: cr}
	defer p.cleanup()
	l := p.sharedTextLayout("MMMM", font, false)
	var width, height int32
	pangoLayoutGetSize(l, &width, &height)
	if w, h := fromPango(width), fromPango(height); w <= 40 || w > 80 || h > 30 {
		t.Errorf("a canvas's 20-point text measured %vx%v; want it in logical pixels", w, h)
	}
}

func TestFractionalGlyphAdvances(t *testing.T) {
	if err := openLibs(); err != nil {
		t.Skip(err)
	}
	w := &window{}
	defer w.releaseTextContexts()
	surface := cairoImageSurfaceCreate(0, 1, 1)
	cr := cairoCreate(surface)
	defer func() { cairoDestroy(cr); cairoSurfaceDestroy(surface) }()

	// A repeated glyph accumulates the same rounding error at every position.
	hasFractional := false
	for _, size := range []driver.Points{14.5, 14.75, 15} {
		font := driver.Font{Family: "Sans", Size: size}
		text := &driver.AttributedText{Text: "MMMMMMMM", Style: driver.TextStyle{Font: font}}
		l := layoutText(t, w, text, driver.Auto)
		drawText(t, l, 256, 64)
		var width, height int32
		pangoLayoutGetSize(l.layout, &width, &height)
		if got := fromPango(width); got != l.width {
			t.Errorf("at size %v, drew width %v, measured %v", size, got, l.width)
		}

		// Windowed canvas layouts (default branch with nil textContext) must match.
		cp := &canvasPlayer{cr: cr}
		cl := cp.sharedTextLayout("MMMMMMMM", font, false)
		var canvasW, canvasH int32
		pangoLayoutGetSize(cl, &canvasW, &canvasH)
		cp.cleanup()
		if got := fromPango(canvasW); got != l.width {
			t.Errorf("at size %v, canvas width %v, measured %v", size, got, l.width)
		}

		advance := float64(l.width) / 8
		if advance != math.Round(advance) {
			hasFractional = true
		}
	}
	if !hasFractional {
		t.Error("every glyph advance was rounded to a whole logical pixel")
	}
}

func TestGeometricFontOptionsDisableHinting(t *testing.T) {
	if err := openLibs(); err != nil {
		t.Skip(err)
	}
	var getHintStyle, getHintMetrics func(uintptr) int32
	bindSyscall(&getHintStyle, cairoLib, "cairo_font_options_get_hint_style")
	bindSyscall(&getHintMetrics, cairoLib, "cairo_font_options_get_hint_metrics")

	opts := geometricFontOptions()
	const cairoHintStyleNone, cairoHintMetricsOff = 1, 1
	if got := getHintStyle(opts); got != cairoHintStyleNone {
		t.Errorf("geometricFontOptions hint style = %d, want %d (CAIRO_HINT_STYLE_NONE)", got, cairoHintStyleNone)
	}
	if got := getHintMetrics(opts); got != cairoHintMetricsOff {
		t.Errorf("geometricFontOptions hint metrics = %d, want %d (CAIRO_HINT_METRICS_OFF)", got, cairoHintMetricsOff)
	}
}

// TestMeasuredSizesKeepTheirFractions checks that Linux measures text in Pango
// units (pango_layout_get_size) rather than whole points, keeping fractions for
// the core to round up to a device pixel, and that a box of the measured width
// rounded up at any scale lays the text out on the line it measured (#1603).
func TestMeasuredSizesKeepTheirFractions(t *testing.T) {
	if err := openLibs(); err != nil {
		t.Skip(err)
	}
	w := &window{}
	defer w.releaseTextContexts()

	plain := driver.TextStyle{Font: driver.Font{Family: "Sans", Size: 13, Weight: 400}, Color: driver.RGB(0)}
	for _, text := range []string{"Hello world", "1810.HK", "-9.27%", "Reaches the system through"} {
		p := w.Prepare(&driver.AttributedText{Text: text, Style: plain}).(*preparedText)
		natural := p.Measure(driver.Auto)
		var pw, ph int32
		pangoLayoutGetSize(p.layout, &pw, &ph)
		want := driver.Size{Width: fromPango(pw), Height: fromPango(ph)}
		if natural != want {
			t.Errorf("%q: Measure(Auto) = %v, want Pango size %v (%dx%d units)", text, natural, want, pw, ph)
		}
		for _, ratio := range []float64{0, 1, 1.25, 1.5, 2, 3} {
			width := natural.Width
			if ratio > 0 {
				width = driver.Points(math.Ceil(float64(natural.Width)*ratio-1e-3) / ratio)
				if width < natural.Width {
					width += driver.Points(1 / ratio)
				}
			}
			l := p.Layout(driver.Size{Width: width, Height: natural.Height}).(*textLayout)
			if len(l.lines) != 1 {
				t.Errorf("%q, %v wide, laid out %d lines at %v (%vx scale)", text, natural.Width, len(l.lines), width, ratio)
			}
			l.Release()
		}
		p.Release()
	}

	// Fractional line height and letter spacing keep their Pango-unit fractions
	// rather than rounding up to whole points, so at 2x scale the core rounds
	// up to a half-point device pixel.
	frac := driver.TextStyle{
		Font:          driver.Font{Family: "Sans", Size: 13, Weight: 400},
		LineHeight:    20.3,
		LetterSpacing: 1.3,
		Color:         driver.RGB(0),
	}
	p := w.Prepare(&driver.AttributedText{Text: "Fractional metrics", Style: frac}).(*preparedText)
	natural := p.Measure(driver.Auto)
	if math.Abs(float64(natural.Height)-20.3) > 0.01 {
		t.Errorf("fractional line height measured %v, want ~20.3", natural.Height)
	}
	if float64(natural.Height) == math.Ceil(float64(natural.Height)) {
		t.Errorf("fractional line height %v rounded to whole point", natural.Height)
	}
	if float64(natural.Width) == math.Ceil(float64(natural.Width)) {
		t.Errorf("fractional letter-spaced width %v rounded to whole point", natural.Width)
	}
	if l := p.Layout(natural).(*textLayout); len(l.lines) != 1 {
		t.Errorf("fractional text laid out %d lines at its own measured width %v, want 1", len(l.lines), natural.Width)
	} else {
		l.Release()
	}
	p.Release()

	// Verify end-to-end with core.Tree at 2x scale: 20.3pt height rounds up to
	// 20.5pt (41 device pixels), not 21pt (42 device pixels).
	root := core.NewRoot(core.RootOptions{})
	t.Cleanup(root.Dispose)
	tree := core.NewTree(root, w)
	tree.Resize(core.Size{Width: 400, Height: 400}, core.Geometry{})
	tree.SetEnvironment(core.Environment{PixelRatio: 2})
	tree.Mount(func(cx *core.Scope) core.Node {
		return core.View{
			Style: core.Style{AlignItems: core.AlignStart},
			Children: []core.Node{
				core.Text{
					Content: "Fractional metrics",
					Style: core.Style{
						FontFamily:    "Sans",
						FontSize:      13,
						LineHeight:    20.3,
						LetterSpacing: 1.3,
					},
				},
			},
		}
	})
	batch := tree.Commit()
	var textID driver.NodeID
	frames := map[driver.NodeID]core.Bounds{}
	for _, it := range batch.Items {
		switch it.Kind {
		case driver.ItemText:
			textID = it.ID
			t.Cleanup(it.Text.Layout.Release)
		case driver.ItemFrame:
			frames[it.ID] = it.Frame
		}
	}
	got, ok := frames[textID]
	if !ok {
		t.Fatal("no frame committed for fractional text node")
	}
	if math.Abs(float64(got.Size.Height)-20.5) > 1e-3 {
		t.Errorf("at 2x scale, 20.3pt line-height text laid out %v tall; want 20.5pt (41 device pixels)", got.Size.Height)
	}
}

// TestLetterSpacingFitsAtItsMeasuredWidth lays letter-spaced texts out at the width they measured, with no limit and within a wider or narrower one, and expects the lines they measured: Pango leaves a line's outer letter spacing out of its width but counts it when it breaks lines (#489).
func TestLetterSpacingFitsAtItsMeasuredWidth(t *testing.T) {
	if err := openLibs(); err != nil {
		t.Skip(err)
	}
	style := func(spacing driver.Points) driver.TextStyle {
		return driver.TextStyle{Font: driver.Font{Family: "Sans", Size: 20}, LetterSpacing: spacing, Color: driver.RGB(0)}
	}
	title := "悦灵辞书 Lexicon"
	for _, c := range []struct {
		name  string
		text  driver.AttributedText
		width driver.Points
	}{
		{"natural", driver.AttributedText{Text: title, Style: style(2)}, driver.Auto},
		{"fractional", driver.AttributedText{Text: title, Style: style(1.3)}, driver.Auto},
		{"wider box", driver.AttributedText{Text: title, Style: style(2)}, 600},
		{"wrapped", driver.AttributedText{Text: "spaced words wrap across several lines here", Style: style(3)}, 120},
		{"spaced first span", driver.AttributedText{Text: title, Style: style(0), Spans: []driver.TextSpan{
			{Start: 0, End: len("悦灵辞书"), Style: style(6)},
		}}, driver.Auto},
		{"spaced last span", driver.AttributedText{Text: title, Style: style(0), Spans: []driver.TextSpan{
			{Start: len(title) - len("Lexicon"), End: len(title), Style: style(4)},
		}}, driver.Auto},
	} {
		t.Run(c.name, func(t *testing.T) {
			w := &window{}
			p := w.Prepare(&c.text)
			defer p.Release()
			at := p.Layout(driver.Size{Width: c.width}).(*textLayout)
			want := len(at.lines)
			size := p.Measure(c.width)
			if !c.width.IsAuto() && size.Width > c.width {
				t.Fatalf("measured %v within %v", size, c.width)
			}
			got := len(p.Layout(size).(*textLayout).lines)
			if got != want {
				t.Fatalf("laid out at its measured %v, %d lines; want %d", size, got, want)
			}
		})
	}
}

// TestSpanBackgroundsBoxEachLine draws a span's background from its
// font's ascent to its descent, a box per line, without its line's
// hanging space.
func TestSpanBackgroundsBoxEachLine(t *testing.T) {
	if err := openLibs(); err != nil {
		t.Skip(err)
	}
	w := &window{}
	text := "a x      x b"
	start, end := 2, 10
	l := layoutText(t, w, &driver.AttributedText{Text: text, Style: textStyle, Spans: []driver.TextSpan{
		{Start: 0, End: start, Style: textStyle},
		{Start: start, End: end, Style: textStyle, Background: driver.TextBackground{Color: driver.RGB(0xff0000), Radius: 4}},
		{Start: end, End: len(text), Style: textStyle},
	}}, driver.Auto)
	if len(l.under) != 1 {
		t.Fatalf("background boxes = %v, want one", l.under)
	}
	font := w.fontExtent(textStyle.Font, uiFontFamily())
	box := l.under[0]
	if !closeTo(box.h, float64(font.Ascent+font.Descent)) || box.r != 4 || box.x <= 0 {
		t.Fatalf("box = %+v, want the font's %v tall, after the first word", box, font)
	}
	data, stride := drawText(t, l, int(l.width)+20, int(l.height)+4)
	// The spaces between the span's words are on its background.
	mid := pixelAt(data, stride, int(box.x+box.w/2), int(box.y+box.h/2))
	if mid[2] != 0xff || mid[1] != 0 || mid[0] != 0 {
		t.Fatalf("background pixel = %v, want red", mid)
	}
	if out := pixelAt(data, stride, int(box.x+box.w)+2, int(box.y+box.h/2)); out[2] == 0xff && out[1] == 0 {
		t.Fatalf("pixel past the span = %v, want no background", out)
	}

	// Wrapped, a span gets a box per line, and the space it ends a line
	// with is not painted.
	text = "aaaa bbbb cccc"
	l = layoutText(t, w, &driver.AttributedText{Text: text, Style: textStyle, Spans: []driver.TextSpan{
		{Start: 0, End: len(text), Style: textStyle, Background: driver.TextBackground{Color: driver.RGB(0x00ff00)}},
	}, MaxLines: 0}, driver.Auto)
	one := l.under[0].w
	l = layoutText(t, w, &driver.AttributedText{Text: text, Style: textStyle, Spans: []driver.TextSpan{
		{Start: 0, End: len(text), Style: textStyle, Background: driver.TextBackground{Color: driver.RGB(0x00ff00)}},
	}}, driver.Points(one*0.45))
	if len(l.under) != 3 {
		t.Fatalf("wrapped boxes = %d, want 3", len(l.under))
	}
	if l.under[1].y <= l.under[0].y || l.under[0].w > one*0.45 {
		t.Fatalf("wrapped boxes = %+v", l.under)
	}
}

// TestStrikethroughDrawsOnSpansAndTexts draws a line through a whole
// text and through a span.
func TestStrikethroughDrawsOnSpansAndTexts(t *testing.T) {
	if err := openLibs(); err != nil {
		t.Skip(err)
	}
	w := &window{}
	// Ink in the middle of the x height: "u" has none there but its
	// stems, which the line through it adds to.
	ink := func(text *driver.AttributedText) int {
		l := layoutText(t, w, text, driver.Auto)
		data, stride := drawText(t, l, int(l.width)+4, int(l.height)+4)
		font := w.fontExtent(textStyle.Font, uiFontFamily())
		y := int(font.Ascent - font.XHeight/2)
		n := 0
		for x := range int(l.width) {
			for dy := -2; dy <= 2; dy++ {
				if pixelAt(data, stride, x, y+dy)[3] > 0x80 {
					n++
				}
			}
		}
		return n
	}
	struck := textStyle
	struck.Decoration = driver.TextDecorationLineThrough
	plain := ink(&driver.AttributedText{Text: "uuuuuu", Style: textStyle})
	if whole := ink(&driver.AttributedText{Text: "uuuuuu", Style: struck}); whole <= plain {
		t.Errorf("struck text ink = %d, plain %d: no line through it", whole, plain)
	}
	span := ink(&driver.AttributedText{Text: "uuuuuu", Style: textStyle, Spans: []driver.TextSpan{
		{Start: 0, End: 3, Style: textStyle}, {Start: 3, End: 6, Style: struck},
	}})
	if span <= plain {
		t.Errorf("struck span ink = %d, plain %d: no line through it", span, plain)
	}
}

// TestAttachmentsTakeTheirBoxInTheLine gives a placeholder the
// attachment's width and extent, draws nothing for it and reports its
// box.
func TestAttachmentsTakeTheirBoxInTheLine(t *testing.T) {
	if err := openLibs(); err != nil {
		t.Skip(err)
	}
	w := &window{}
	font := w.fontExtent(textStyle.Font, uiFontFamily())
	placeholder := string(driver.AttachmentRune)
	text := "ab " + placeholder + " cd"
	at := driver.TextAttachment{Offset: 3, Size: driver.Size{Width: 30, Height: 40}}
	attributed := func(at driver.TextAttachment, style driver.TextStyle) *driver.AttributedText {
		return &driver.AttributedText{Text: text, Style: style, Attachments: []driver.TextAttachment{at},
			Spans: []driver.TextSpan{{Start: 0, End: 3, Style: style}, {Start: 3, End: 3 + len(placeholder), Style: style},
				{Start: 3 + len(placeholder), End: len(text), Style: style}}}
	}
	plain := layoutText(t, w, &driver.AttributedText{Text: "ab  cd", Style: textStyle}, driver.Auto)
	l := layoutText(t, w, attributed(at, textStyle), driver.Auto)
	box, shown := l.Attachment(0)
	if !shown {
		t.Fatal("the attachment is not shown")
	}
	// On the baseline, 40 tall: the line grows above the font.
	if box.Size != at.Size || box.Origin.Y != 0 || box.Origin.X <= 0 {
		t.Fatalf("attachment box = %v, want 30x40 at the top", box)
	}
	if got, want := l.height, 40+font.Descent; got < want-1 || got > want+1 {
		t.Fatalf("line height = %v, want about %v", got, want)
	}
	if got, want := l.width, plain.width+30; got < want-1 || got > want+1 {
		t.Fatalf("width = %v, want about %v", got, want)
	}
	data, stride := drawText(t, l, int(l.width)+4, int(l.height)+4)
	for y := int(box.Origin.Y); y < int(box.Origin.Y+box.Size.Height); y++ {
		for x := int(box.Origin.X) + 1; x < int(box.Origin.X+box.Size.Width)-1; x++ {
			if pixelAt(data, stride, x, y)[3] != 0 {
				t.Fatalf("the placeholder drew at %d,%d", x, y)
			}
		}
	}

	// Middle: its middle half the x height above the baseline.
	at.Align = driver.VerticalAlignMiddle
	l = layoutText(t, w, attributed(at, textStyle), driver.Auto)
	box, _ = l.Attachment(0)
	baseline := box.Origin.Y + at.Ascent(font)
	if mid := box.Origin.Y + 20; !closeTo(float64(baseline-mid), float64(font.XHeight/2)) {
		t.Fatalf("middle attachment at %v, baseline %v, x height %v", box, baseline, font.XHeight)
	}

	// A fixed line height still grows where an attachment reaches past it.
	fixed := textStyle
	fixed.LineHeight = 20
	at.Align = driver.VerticalAlignBaseline
	l = layoutText(t, w, attributed(at, fixed), driver.Auto)
	if l.height < 40 {
		t.Fatalf("line height = %v with a 40 tall attachment", l.height)
	}
}

// TestAttachmentsPastTheLineLimitAreCut reports an attachment on a line
// the line limit drops as cut off.
func TestAttachmentsPastTheLineLimitAreCut(t *testing.T) {
	if err := openLibs(); err != nil {
		t.Skip(err)
	}
	w := &window{}
	text := "aaaa bbbb cccc " + string(driver.AttachmentRune)
	at := driver.TextAttachment{Offset: len("aaaa bbbb cccc "), Size: driver.Size{Width: 10, Height: 10}}
	one := layoutText(t, w, &driver.AttributedText{Text: "aaaa", Style: textStyle}, driver.Auto).width
	for _, c := range []struct {
		lines int
		shown bool
	}{{0, true}, {2, false}} {
		l := layoutText(t, w, &driver.AttributedText{Text: text, Style: textStyle, MaxLines: c.lines,
			Attachments: []driver.TextAttachment{at}}, one+2)
		box, shown := l.Attachment(0)
		if shown != c.shown {
			t.Errorf("max lines %d: shown = %v, want %v", c.lines, shown, c.shown)
		}
		if shown && box.Origin.Y < l.height/2 {
			t.Errorf("attachment on the last line at %v, text %v tall", box, l.height)
		}
	}

	// A single-line attachment replaced by Pango's ellipsis run (which shares
	// the attachment's byte offset and 3-byte length) must also report cut off.
	ellipText := "You: " + string(driver.AttachmentRune)
	ellipAt := driver.TextAttachment{Offset: len("You: "), Size: driver.Size{Width: 200, Height: 16}}
	ellip := layoutText(t, w, &driver.AttributedText{
		Text:        ellipText,
		Style:       textStyle,
		MaxLines:    1,
		Ellipsize:   driver.EllipsizeTail,
		Attachments: []driver.TextAttachment{ellipAt},
	}, 100)
	if box, shown := ellip.Attachment(0); shown {
		t.Errorf("ellipsized attachment reported shown at %v, want cut off", box)
	}
}

// TestMaxLinesCountsEveryParagraph caps a text of several paragraphs at
// its line limit in all, not per paragraph as Pango's own limit does.
func TestMaxLinesCountsEveryParagraph(t *testing.T) {
	if err := openLibs(); err != nil {
		t.Skip(err)
	}
	w := &window{}
	one := layoutText(t, w, &driver.AttributedText{Text: "aa", Style: textStyle}, 60).height
	for _, text := range []string{"aa\nbb\ncc\ndd", "aaaa bbbb cccc dddd\nee\nff", "aa\nbbbb cccc dddd eeee\nff"} {
		l := layoutText(t, w, &driver.AttributedText{Text: text, Style: textStyle, MaxLines: 2}, 60)
		if lines := l.TextLines(); len(lines) != 2 {
			t.Errorf("%q: %d lines, want 2", text, len(lines))
		}
		if l.height != 2*one {
			t.Errorf("%q: height %v, want %v", text, l.height, 2*one)
		}
	}
}

// TestTextEllipsizesJustifiesAndReportsLines checks the ellipsis modes,
// clipping, justified lines and the lines OnTextLayout reports.
func TestTextEllipsizesJustifiesAndReportsLines(t *testing.T) {
	if err := openLibs(); err != nil {
		t.Skip(err)
	}
	w := &window{}
	text := "Lorem ipsum dolor sit amet, consectetur adipiscing elit"
	for _, mode := range []driver.EllipsizeMode{driver.EllipsizeTail, driver.EllipsizeHead, driver.EllipsizeMiddle, driver.EllipsizeClip} {
		l := layoutText(t, w, &driver.AttributedText{Text: text, Style: textStyle, MaxLines: 1, Ellipsize: mode}, 120)
		lines := l.TextLines()
		if len(lines) != 1 {
			t.Fatalf("mode %v: %d lines, want 1", mode, len(lines))
		}
		if lines[0].CapHeight <= lines[0].XHeight || lines[0].XHeight <= 0 || lines[0].Ascender <= 0 {
			t.Errorf("mode %v: metrics %+v", mode, lines[0])
		}
		data, stride := drawText(t, l, 160, int(l.height)+2)
		inked := 0
		for x := 122; x < 160; x++ {
			for y := range int(l.height) {
				if pixelAt(data, stride, x, y)[3] > 0x80 {
					inked++
				}
			}
		}
		if inked > 0 {
			t.Errorf("mode %v: %d pixels drawn past the box", mode, inked)
		}
	}
	words := "aa bb cc dd ee ff gg hh ii jj kk ll mm nn oo pp"
	justified := textStyle
	justified.Align = driver.TextAlignJustify
	l := layoutText(t, w, &driver.AttributedText{Text: words, Style: justified}, 120)
	lines := l.TextLines()
	if len(lines) < 2 || lines[1].Start != lines[0].End {
		t.Fatalf("lines = %+v, want several in a row", lines)
	}
	if w := lines[0].Bounds.Size.Width; w < 118 {
		t.Errorf("justified first line %v wide, want stretched to 120", w)
	}
}

func TestTextLayoutsHitTestTheirCharacters(t *testing.T) {
	if err := openLibs(); err != nil {
		t.Skip(err)
	}
	w := &window{}
	l := layoutText(t, w, &driver.AttributedText{Text: "abc def\nghi", Style: textStyle}, 400)
	lines := l.TextLines()
	if len(lines) != 2 {
		t.Fatalf("%d lines, want 2", len(lines))
	}
	first := lines[0].Bounds
	if c := l.HitTest(driver.Point{X: first.Size.Width + 50, Y: first.Origin.Y + 2}); c.Offset != 7 {
		t.Fatalf("past the first line: %+v, want 7", c)
	}
	if c := l.HitTest(driver.Point{X: -5, Y: first.Size.Height + 4}); c.Offset != 8 {
		t.Fatalf("the second line's start: %+v, want 8", c)
	}
	a, ok := l.CaretRect(driver.Caret{Offset: 1})
	b, _ := l.CaretRect(driver.Caret{Offset: 2})
	if !ok || a.Origin.X <= 0 || b.Origin.X <= a.Origin.X {
		t.Fatalf("carets %v and %v should step right", a, b)
	}
	if rects := l.RangeRects(5, 9, nil); len(rects) != 2 || rects[1].Origin.Y <= rects[0].Origin.Y {
		t.Fatalf("a range across the break covers %v", rects)
	}
	mixed := layoutText(t, w, &driver.AttributedText{Text: "ab אבג cd", Style: textStyle}, 400)
	if r := mixed.RangeRects(1, 5, nil); len(r) != 2 {
		t.Fatalf("a range from b into the Hebrew covers %v, want two boxes", r)
	}
}

func TestPangoCaretLinesUnicodeLineBreaks(t *testing.T) {
	if err := openLibs(); err != nil {
		t.Skip(err)
	}
	w := &window{}
	defer w.releaseTextContexts()

	type lineWant struct {
		start, end int
		clusters   [][2]int
	}
	cases := []struct {
		name  string
		text  string
		lines []lineWant
	}{
		{"LF", "ab\ncd", []lineWant{
			{0, 3, [][2]int{{0, 1}, {1, 2}}},
			{3, 5, [][2]int{{3, 4}, {4, 5}}},
		}},
		{"CRLF", "ab\r\ncd", []lineWant{
			{0, 4, [][2]int{{0, 1}, {1, 2}}},
			{4, 6, [][2]int{{4, 5}, {5, 6}}},
		}},
		{"CR", "ab\rcd", []lineWant{
			{0, 3, [][2]int{{0, 1}, {1, 2}}},
			{3, 5, [][2]int{{3, 4}, {4, 5}}},
		}},
		{"U+2028", "ab\u2028cd", []lineWant{
			{0, 3, [][2]int{{0, 1}, {1, 2}}},
			{3, 5, [][2]int{{3, 4}, {4, 5}}},
		}},
		{"U+2029", "ab\u2029cd", []lineWant{
			{0, 3, [][2]int{{0, 1}, {1, 2}}},
			{3, 5, [][2]int{{3, 4}, {4, 5}}},
		}},
		{"NEL inline", "ab\u0085cd", []lineWant{
			{0, 5, [][2]int{{0, 1}, {1, 2}, {2, 3}, {3, 4}, {4, 5}}},
		}},
		{"NEL trailing", "ab\u0085", []lineWant{
			{0, 3, [][2]int{{0, 1}, {1, 2}, {2, 3}}},
		}},
		{"trailing LF", "ab\n", []lineWant{
			{0, 3, [][2]int{{0, 1}, {1, 2}}},
			{3, 3, nil},
		}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			l := layoutText(t, w, &driver.AttributedText{Text: tc.text, Style: textStyle}, driver.Auto)
			got := l.carets.Lines()
			if len(got) != len(tc.lines) {
				t.Fatalf("%q: %d lines, want %d: %+v", tc.text, len(got), len(tc.lines), got)
			}
			for i, want := range tc.lines {
				line := got[i]
				if line.Start != want.start || line.End != want.end {
					t.Errorf("%q line %d: [%d,%d), want [%d,%d)", tc.text, i, line.Start, line.End, want.start, want.end)
				}
				if len(line.Clusters) != len(want.clusters) {
					t.Errorf("%q line %d: %d clusters, want %d: %+v", tc.text, i, len(line.Clusters), len(want.clusters), line.Clusters)
					continue
				}
				for j, cw := range want.clusters {
					c := line.Clusters[j]
					if c.Start != cw[0] || c.End != cw[1] {
						t.Errorf("%q line %d cluster %d: [%d,%d), want [%d,%d)", tc.text, i, j, c.Start, c.End, cw[0], cw[1])
					}
				}
			}
			caretY := func(c driver.Caret) driver.Points {
				box, ok := l.CaretRect(c)
				if !ok {
					t.Fatalf("%q: CaretRect(%+v) found no line", tc.text, c)
				}
				return box.Origin.Y
			}

			// Content ends before the break on line 0.
			if y := caretY(driver.Caret{Offset: 2}); y != got[0].Box.Origin.Y {
				t.Errorf("%q caret before break y = %v, want line 0 at %v", tc.text, y, got[0].Box.Origin.Y)
			}
			past := driver.Point{X: got[0].Box.Origin.X + got[0].Box.Size.Width + 20, Y: got[0].Box.Origin.Y + 2}
			wantHit := driver.Caret{Offset: tc.lines[0].end, Affinity: driver.Upstream}
			if len(tc.lines) > 1 {
				wantHit = driver.Caret{Offset: tc.lines[0].clusters[len(tc.lines[0].clusters)-1][1]}
				// A paragraph break belongs to line 0 without becoming a
				// caret stop; U+2028 does not either.
				if y := caretY(driver.Caret{Offset: tc.lines[0].end, Affinity: driver.Upstream}); y != got[0].Box.Origin.Y {
					t.Errorf("%q upstream caret at line 1 start y = %v, want line 0 at %v", tc.text, y, got[0].Box.Origin.Y)
				}
				if y := caretY(driver.Caret{Offset: tc.lines[0].end, Affinity: driver.Downstream}); y != got[1].Box.Origin.Y {
					t.Errorf("%q downstream caret at line 1 start y = %v, want line 1 at %v", tc.text, y, got[1].Box.Origin.Y)
				}
			}
			if c := l.HitTest(past); c != wantHit {
				t.Errorf("%q: HitTest past line 0 = %+v, want %+v", tc.text, c, wantHit)
			}
		})
	}
}

// TestTextInkDrawsPastItsBox renders text views through GTK's snapshot
// pipeline into a Cairo image surface and checks that decoration lines
// (including thick/offset/wavy ones), text shadows and tinted text draw
// outside the text's layout box unless clipped.
func TestTextInkDrawsPastItsBox(t *testing.T) {
	if err := openLibs(); err != nil {
		t.Skip(err)
	}
	w := &window{}
	render := func(v *view, width, height int, originX, originY float64) (uintptr, int) {
		t.Helper()
		snap := gtkSnapshotNew()
		s := w.styleOf(v)
		sh := newShape(s, float32(v.frame.Size.Width), float32(v.frame.Size.Height))
		if s.Clip {
			sh.pushClip(snap)
		}
		w.snapshotContent(v, s, snap)
		if s.Clip {
			gtkSnapshotPop(snap)
		}
		node := gtkSnapshotFreeToNode(snap)
		if node == 0 {
			t.Fatal("snapshot produced no render node")
		}
		surface := cairoImageSurfaceCreate(0, int32(width), int32(height))
		cr := cairoCreate(surface)
		cairoTranslate(cr, originX, originY)
		gskRenderNodeDraw(node, cr)
		cairoSurfaceFlush(surface)
		t.Cleanup(func() {
			gskRenderNodeUnref(node)
			cairoDestroy(cr)
			cairoSurfaceDestroy(surface)
		})
		return cairoImageSurfaceGetData(surface), int(cairoImageSurfaceGetStride(surface))
	}
	hasPixel := func(data uintptr, stride, x0, y0, x1, y1 int, match func(b, g, r, a byte) bool) bool {
		for y := y0; y < y1; y++ {
			for x := x0; x < x1; x++ {
				p := pixelAt(data, stride, x, y)
				if match(p[0], p[1], p[2], p[3]) {
					return true
				}
			}
		}
		return false
	}

	// 1. Offset red underline reaching far past textOverhang (2pt) below the box.
	underStyle := textStyle
	underStyle.Decoration = driver.TextDecorationUnderline
	underStyle.DecorationColor = driver.RGB(0xff0000)
	underStyle.DecorationThickness = 4
	underStyle.UnderlineOffset = driver.Pt(16)
	lUnder := layoutText(t, w, &driver.AttributedText{Text: "MMMM", Style: underStyle}, driver.Auto)
	t.Cleanup(lUnder.Release)
	vUnder := &view{kind: driver.KindText, frame: driver.Bounds{Size: driver.Size{Width: lUnder.width, Height: lUnder.height}},
		content: driver.Bounds{Size: driver.Size{Width: lUnder.width, Height: lUnder.height}},
		style:   &driver.ViewStyle{Opacity: 1}, text: lUnder}
	data, stride := render(vUnder, 120, 80, 10, 10)
	boxBottom := 10 + int(lUnder.height)
	if !hasPixel(data, stride, 10, boxBottom+4, 10+int(lUnder.width), 78, func(b, g, r, a byte) bool {
		return a > 0x80 && r > 0xb0 && g < 0x40 && b < 0x40
	}) {
		t.Errorf("offset underline drew no red pixels below the text box (height=%v)", lUnder.height)
	}

	// 2. Wavy underline with custom thickness reaching past the box.
	wavyStyle := textStyle
	wavyStyle.Decoration = driver.TextDecorationUnderline
	wavyStyle.DecorationStyle = driver.DecorationWavy
	wavyStyle.DecorationColor = driver.RGB(0x0000ff)
	wavyStyle.DecorationThickness = 3
	wavyStyle.UnderlineOffset = driver.Pt(10)
	lWavy := layoutText(t, w, &driver.AttributedText{Text: "MMMM", Style: wavyStyle}, driver.Auto)
	t.Cleanup(lWavy.Release)
	vWavy := &view{kind: driver.KindText, frame: driver.Bounds{Size: driver.Size{Width: lWavy.width, Height: lWavy.height}},
		content: driver.Bounds{Size: driver.Size{Width: lWavy.width, Height: lWavy.height}},
		style:   &driver.ViewStyle{Opacity: 1}, text: lWavy}
	dataWavy, strideWavy := render(vWavy, 120, 80, 10, 10)
	if !hasPixel(dataWavy, strideWavy, 10, 10+int(lWavy.height)+4, 10+int(lWavy.width), 78, func(b, g, r, a byte) bool {
		return a > 0x80 && b > 0xb0 && r < 0x40 && g < 0x40
	}) {
		t.Errorf("wavy underline drew no blue pixels below the text box (height=%v)", lWavy.height)
	}

	// 3. Green text shadow offset past the text's box.
	lShadow := layoutText(t, w, &driver.AttributedText{
		Text:  "MMMM",
		Style: textStyle,
		Shadow: driver.TextShadow{
			Color:  driver.RGB(0x00cc00),
			Offset: driver.Point{X: 14, Y: 16},
			Radius: 2,
		},
	}, driver.Auto)
	t.Cleanup(lShadow.Release)
	vShadow := &view{kind: driver.KindText, frame: driver.Bounds{Size: driver.Size{Width: lShadow.width, Height: lShadow.height}},
		content: driver.Bounds{Size: driver.Size{Width: lShadow.width, Height: lShadow.height}},
		style:   &driver.ViewStyle{Opacity: 1}, text: lShadow}
	dataShadow, strideShadow := render(vShadow, 140, 80, 10, 10)
	if !hasPixel(dataShadow, strideShadow, 10, 10+int(lShadow.height)+4, 138, 78, func(b, g, r, a byte) bool {
		return a > 0x40 && g > 0x60 && r < 0x40 && b < 0x40
	}) {
		t.Errorf("text shadow drew no green pixels below the text box (height=%v)", lShadow.height)
	}

	// 4. Tinted text with overflowing underline still draws past its box.
	vTinted := *vUnder
	vTinted.animated = &driver.AnimatedValues{Set: 1 << driver.PropTextColor, TextColor: driver.RGB(0x0088ff)}
	dataTinted, strideTinted := render(&vTinted, 120, 80, 10, 10)
	if !hasPixel(dataTinted, strideTinted, 10, boxBottom+4, 10+int(lUnder.width), 78, func(b, g, r, a byte) bool {
		return a > 0x80 && b > 0xb0
	}) {
		t.Errorf("tinted text clipped its overflowing underline below the box (height=%v)", lUnder.height)
	}

	// 5. OverflowHidden clips the overflowing underline and shadow.
	vClipped := *vUnder
	vClipped.ownStyle().Clip = true
	dataClipped, strideClipped := render(&vClipped, 120, 80, 10, 10)
	if hasPixel(dataClipped, strideClipped, 0, boxBottom+2, 120, 80, func(b, g, r, a byte) bool { return a > 0 }) {
		t.Error("OverflowHidden text drew pixels past its box")
	}
}

func TestHiddenSpansSkipped(t *testing.T) {
	src := textSource{
		text: "Hello world end",
		spans: []driver.TextSpan{
			{Start: 0, End: 6},
			{Start: 6, End: 11, Hidden: true},
			{Start: 11, End: 15},
		},
	}
	if !src.hasHidden() || src.isHidden(5) || !src.isHidden(6) || !src.isHidden(10) || src.isHidden(11) {
		t.Fatalf("hidden span range check failed for %+v", src.spans)
	}
	if err := openLibs(); err != nil {
		t.Skip(err)
	}
	w := &window{}
	red := driver.RGB(0xff0000)
	deco := textStyle
	deco.Decoration = driver.TextDecorationUnderline | driver.TextDecorationLineThrough
	deco.DecorationColor = red
	text := "AAA   BBB   CCC"
	shown := &driver.AttributedText{
		Text:  text,
		Style: textStyle,
		Spans: []driver.TextSpan{
			{Start: 0, End: 6, Style: deco},
			{Start: 6, End: 9, Style: deco},
			{Start: 9, End: len(text), Style: textStyle},
		},
	}
	hidden := &driver.AttributedText{
		Text:  text,
		Style: textStyle,
		Spans: []driver.TextSpan{
			{Start: 0, End: 6, Style: deco},
			{Start: 6, End: 9, Style: deco, Hidden: true, Background: driver.TextBackground{Color: red}},
			{Start: 9, End: len(text), Style: textStyle},
		},
	}
	ls := layoutText(t, w, shown, 400)
	lh := layoutText(t, w, hidden, 400)
	if ls.width != lh.width || ls.height != lh.height {
		t.Fatalf("layout size changed: visible %vx%v, hidden %vx%v", ls.width, ls.height, lh.width, lh.height)
	}
	if len(lh.under) != 0 {
		t.Errorf("hidden span placed %d background boxes", len(lh.under))
	}
	if len(lh.over) != 2 {
		t.Errorf("decorations = %d, want 2 (visible span underline and strikethrough only)", len(lh.over))
	}
	startC, _ := ls.CaretRect(driver.Caret{Offset: 6})
	endC, _ := ls.CaretRect(driver.Caret{Offset: 9})
	endH, _ := lh.CaretRect(driver.Caret{Offset: 9})
	if endC.Origin.X != endH.Origin.X {
		t.Fatalf("trailing span caret x = %v, want %v", endH.Origin.X, endC.Origin.X)
	}
	width, height := int(ls.width)+16, int(ls.height)+8
	data, stride := drawText(t, lh, width, height)
	inkIn := func(x0, x1 int) int {
		n := 0
		for x := max(0, x0); x < min(width, x1); x++ {
			for y := range height {
				if pixelAt(data, stride, x, y)[3] > 0x20 {
					n++
				}
			}
		}
		return n
	}
	if n := inkIn(int(startC.Origin.X)+1, int(endC.Origin.X)-1); n != 0 {
		t.Errorf("hidden middle span drew %d pixels", n)
	}
	if n := inkIn(0, int(startC.Origin.X)-1); n < 20 {
		t.Errorf("left visible span drew only %d pixels", n)
	}
	if n := inkIn(int(endC.Origin.X)+1, width); n < 20 {
		t.Errorf("right visible span drew only %d pixels", n)
	}
}

func TestDecorationZigzagAndWavyRendering(t *testing.T) {
	if err := openLibs(); err != nil {
		t.Skip(err)
	}
	red := driver.RGB(0xff0000)

	// Render a single decorationLine into an offscreen Cairo surface and inspect pixels.
	renderLine := func(d decorationLine, width, height int) (uintptr, int) {
		surf := cairoImageSurfaceCreate(cairoFormatARGB32, int32(width), int32(height))
		t.Cleanup(func() { cairoSurfaceDestroy(surf) })
		cr := cairoCreate(surf)
		t.Cleanup(func() { cairoDestroy(cr) })
		d.draw(cr, 0, 0)
		cairoSurfaceFlush(surf)
		return cairoImageSurfaceGetData(surf), int(cairoImageSurfaceGetStride(surf))
	}

	// 1. Sub-1pt zigzag (0.7pt) draws visibly above and below its centerline (mid=15.35) and does not overshoot x1.
	data, stride := renderLine(decorationLine{x: 10, y: 15, w: 30, t: 0.7, color: red, style: driver.DecorationZigzag}, 60, 32)
	above, below, pastEnd := 0, 0, 0
	for x := range 60 {
		for y := range 32 {
			if pixelAt(data, stride, x, y)[3] <= 0x10 {
				continue
			}
			if x >= 10 && x <= 40 {
				if y < 15 {
					above++
				}
				if y >= 16 {
					below++
				}
			}
			if x >= 42 {
				pastEnd++
			}
		}
	}
	if above == 0 || below == 0 {
		t.Errorf("sub-1pt zigzag pixels above=%d below=%d, want non-zero on both sides of centerline", above, below)
	}
	if pastEnd != 0 {
		t.Errorf("sub-1pt zigzag overshot x1=40 with %d inked pixels at x>=42", pastEnd)
	}

	// 2. Partial wavy trailing segment (< step/2 = 1.5pt for t=1) does not overshoot x1.
	wData, wStride := renderLine(decorationLine{x: 10, y: 15, w: 1.2, t: 1, color: red, style: driver.DecorationWavy}, 40, 32)
	wInked, wPast := 0, 0
	for x := range 40 {
		for y := range 32 {
			if pixelAt(wData, wStride, x, y)[3] <= 0x10 {
				continue
			}
			if x >= 9 && x <= 12 {
				wInked++
			}
			if x >= 13 {
				wPast++
			}
		}
	}
	if wInked == 0 {
		t.Error("narrow partial wavy segment drew no pixels")
	}
	if wPast != 0 {
		t.Errorf("narrow partial wavy segment overshot x1=11.2 with %d pixels at x>=13", wPast)
	}

	// 3. Full text layout with DecorationZigzag and sub-1pt DecorationThickness draws red pixels.
	w := &window{}
	st := textStyle
	st.Decoration = driver.TextDecorationUnderline
	st.DecorationStyle = driver.DecorationZigzag
	st.DecorationColor = red
	st.DecorationThickness = 0.7
	l := layoutText(t, w, &driver.AttributedText{Text: "diagnostic", Style: st}, driver.Auto)
	t.Cleanup(l.Release)
	if len(l.over) == 0 || l.over[0].style != driver.DecorationZigzag || math.Abs(l.over[0].t-0.7) > 1e-6 {
		t.Fatalf("zigzag layout over = %+v, want DecorationZigzag with t≈0.7", l.over)
	}
	ptr, str := drawText(t, l, int(l.width)+16, int(l.height)+16)
	redPixels := 0
	for y := range int(l.height) + 16 {
		for x := range int(l.width) + 16 {
			p := pixelAt(ptr, str, x, y)
			if p[3] > 0x20 && p[2] > 0x60 && p[0] < 0x30 {
				redPixels++
			}
		}
	}
	if redPixels < 10 {
		t.Errorf("zigzag text underline drew only %d red pixels", redPixels)
	}
}

func TestBackgroundClipTextRender(t *testing.T) {
	if err := openLibs(); err != nil {
		t.Skip(err)
	}
	w := &window{}
	renderView := func(v *view, width, height int) (uintptr, int) {
		t.Helper()
		snap := gtkSnapshotNew()
		w.snapshotView(v, snap)
		node := gtkSnapshotFreeToNode(snap)
		surface := cairoImageSurfaceCreate(0, int32(width), int32(height))
		cr := cairoCreate(surface)
		if node != 0 {
			gskRenderNodeDraw(node, cr)
		}
		cairoSurfaceFlush(surface)
		t.Cleanup(func() {
			if node != 0 {
				gskRenderNodeUnref(node)
			}
			cairoDestroy(cr)
			cairoSurfaceDestroy(surface)
		})
		return cairoImageSurfaceGetData(surface), int(cairoImageSurfaceGetStride(surface))
	}

	textStyle := driver.TextStyle{
		Font:  driver.Font{Family: "sans-serif", Size: 32, Weight: 700},
		Color: 0, // transparent text so only clipped background shows
	}
	l := layoutText(t, w, &driver.AttributedText{Text: "MMMMMM", Style: textStyle}, driver.Auto)
	t.Cleanup(l.Release)
	vw := int(math.Ceil(float64(l.width))) + 20
	vh := int(math.Ceil(float64(l.height))) + 20

	t.Run("linear_gradient", func(t *testing.T) {
		v := &view{
			kind:    driver.KindText,
			frame:   driver.Bounds{Size: driver.Size{Width: driver.Points(vw), Height: driver.Points(vh)}},
			content: driver.Bounds{Origin: driver.Point{X: 10, Y: 10}, Size: driver.Size{Width: l.width, Height: l.height}},
			style: &driver.ViewStyle{
				Opacity: 1,
				Effects: &driver.Effects{
					BackgroundClipText: true,
					Gradients: []driver.GradientPaint{{
						Kind: driver.GradientLinear,
						X0:   0, Y0: 0.5, X1: 1, Y1: 0.5,
						Stops: []driver.GradientStop{
							{Offset: 0, Color: driver.RGB(0xff0000)},
							{Offset: 1, Color: driver.RGB(0x0000ff)},
						},
					}},
				},
			},
			text: l,
		}
		data, stride := renderView(v, vw, vh)
		if p := pixelAt(data, stride, 1, 1); p[3] != 0 {
			t.Fatalf("padding corner alpha = %d, want 0", p[3])
		}
		left, right := -1, -1
		for x := range vw {
			for y := range vh {
				if pixelAt(data, stride, x, y)[3] > 128 {
					if left < 0 {
						left = x
					}
					right = x
				}
			}
		}
		if left < 0 || right <= left {
			t.Fatalf("glyph bounds = %d..%d, want non-empty", left, right)
		}
		var leftRed, rightBlue bool
		for y := range vh {
			pL := pixelAt(data, stride, left+2, y)
			if pL[3] > 128 && pL[2] > 2*pL[0] {
				leftRed = true
			}
			pR := pixelAt(data, stride, right-2, y)
			if pR[3] > 128 && pR[0] > 2*pR[2] {
				rightBlue = true
			}
		}
		if !leftRed || !rightBlue {
			t.Fatalf("linear gradient clipped text: leftRed=%v rightBlue=%v", leftRed, rightBlue)
		}
	})

	t.Run("non_text_view_paints_nothing", func(t *testing.T) {
		v := &view{
			kind:  driver.KindView,
			frame: driver.Bounds{Size: driver.Size{Width: 80, Height: 40}},
			style: &driver.ViewStyle{
				Opacity:    1,
				Background: driver.RGB(0xff0000),
				Effects: &driver.Effects{
					BackgroundClipText: true,
					Gradients: []driver.GradientPaint{{
						Kind: driver.GradientLinear,
						X1:   1,
						Stops: []driver.GradientStop{
							{Offset: 0, Color: driver.RGB(0x00ff00)},
							{Offset: 1, Color: driver.RGB(0x0000ff)},
						},
					}},
				},
			},
		}
		data, stride := renderView(v, 80, 40)
		for y := range 40 {
			for x := range 80 {
				if a := pixelAt(data, stride, x, y)[3]; a != 0 {
					t.Fatalf("non-text view painted alpha=%d at (%d,%d), want 0", a, x, y)
				}
			}
		}
	})
}
