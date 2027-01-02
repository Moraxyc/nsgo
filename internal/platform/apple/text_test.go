//go:build darwin

package apple

import (
	"fmt"
	"image"
	"image/png"
	"math"
	"os"
	"runtime"
	"slices"
	"strings"
	"sync"
	"testing"
	"unicode/utf16"
	"unicode/utf8"
	"unsafe"

	"github.com/ebitengine/purego"

	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/internal/driver"
)

func TestFramesetterUnboundedThreshold(t *testing.T) {
	if ctFramesetterCreateWithTypesetter == nil || ctTypesetterCreateWithOptions == nil || unboundedTypesetterOptions == 0 {
		t.Fatal("CoreText unbounded typesetter is unavailable")
	}
	for _, units := range []int{0, 1, coreTextUnboundedThreshold - 1, coreTextUnboundedThreshold} {
		if framesetterTakesUnbounded(units) {
			t.Errorf("framesetterTakesUnbounded(%d) = true, want the default framesetter", units)
		}
	}
	for _, units := range []int{coreTextUnboundedThreshold + 1, coreTextUnboundedThreshold + 2, 20000} {
		if !framesetterTakesUnbounded(units) {
			t.Errorf("framesetterTakesUnbounded(%d) = false, want the unbounded typesetter", units)
		}
	}
}

func repeatedUTF16Prefix(phrase string, n int) string {
	var b strings.Builder
	phraseLen := driver.UTF16Len(phrase)
	for units := 0; units < n; units += phraseLen {
		b.WriteString(phrase)
	}
	return driver.ClipUTF16(b.String(), n)
}

func framesetterFrameAndRanges(fs uintptr, width, height float64) (uintptr, []cfRange) {
	path := rectPath(CGSize{Width: width, Height: height})
	defer cgPathRelease(path)
	frame := ctFramesetterCreateFrame(fs, 0, 0, path, 0)
	lines := ctFrameGetLines(frame)
	n := cfArrayGetCount(lines)
	ranges := make([]cfRange, n)
	for i := range n {
		ranges[i] = ctLineGetStringRange(cfArrayGetValueAtIndex(lines, i))
	}
	return frame, ranges
}

// TestLongParagraphLaysOutWithoutCoreTextLimit checks paragraphs around
// CoreText's 10,240 UTF-16 code unit limit: a 10,240-unit paragraph matches
// the default and unbounded framesetters, while a 10,241-unit paragraph
// matches only the unbounded typesetter instead of
// CTFramesetterCreateWithAttributedString. Which fonts the system falls back to,
// and so whether a mixed paragraph breaks elsewhere past the limit, follows its
// languages: one paragraph that does is enough.
func TestLongParagraphLaysOutWithoutCoreTextLimit(t *testing.T) {
	if runtime.GOOS != "darwin" {
		t.Skip("macOS CoreText regression")
	}
	if ctFramesetterCreateWithTypesetter == nil || ctTypesetterCreateWithOptions == nil || unboundedTypesetterOptions == 0 {
		t.Fatal("CoreText unbounded typesetter is unavailable")
	}
	const width driver.Points = 340
	style := driver.TextStyle{Font: driver.Font{Size: 14}, Color: driver.RGB(0)}
	limited := false
	for _, paragraph := range []struct {
		name   string
		phrase string
	}{
		{"English", "The quick brown fox jumps over the lazy dog while the river winds past the old stone bridge and into the quiet valley beyond the hills. "},
		{"CJK+Latin", "Today we walked through the old city streets 今天天气很好，我们在公园里散步，还顺路去街角书店买了几本新书。 "},
	} {
		for _, units := range []int{coreTextUnboundedThreshold, coreTextUnboundedThreshold + 1} {
			t.Run(fmt.Sprintf("%s/%d", paragraph.name, units), func(t *testing.T) {
				text := repeatedUTF16Prefix(paragraph.phrase, units)
				if got := driver.UTF16Len(text); got != units {
					t.Fatalf("paragraph has %d UTF-16 units, want %d", got, units)
				}
				p := TextEngine{}.Prepare(&driver.AttributedText{Text: text, Style: style}).(*prepared)
				defer p.Release()
				if p.utf16Len != units {
					t.Fatalf("prepared string has %d UTF-16 units, want %d", p.utf16Len, units)
				}
				if got, want := framesetterTakesUnbounded(units), units > coreTextUnboundedThreshold; got != want {
					t.Fatalf("framesetterTakesUnbounded(%d) = %v, want %v", units, got, want)
				}

				unboundedTS := ctTypesetterCreateWithOptions(p.str, unboundedTypesetterOptions)
				if unboundedTS == 0 {
					t.Fatal("CTTypesetterCreateWithAttributedStringAndOptions returned nil")
				}
				unboundedFS := ctFramesetterCreateWithTypesetter(unboundedTS)
				cfRelease(unboundedTS)
				if unboundedFS == 0 {
					t.Fatal("CTFramesetterCreateWithTypesetter returned nil")
				}
				defer Release(unboundedFS)
				defaultFS := ctFramesetterCreate(p.str)
				defer Release(defaultFS)

				wrapWidth := float64(width) + wrapSlack
				refFrame, refRanges := framesetterFrameAndRanges(unboundedFS, wrapWidth, tall)
				defer Release(refFrame)
				_, _, _, refHeight, refWidth := stackFrameLines(refFrame, ctFrameGetLines(refFrame), len(refRanges), tall, p.strut)
				wantSize := driver.Size{Width: withinSlack(refWidth, width), Height: driver.Points(refHeight)}
				size := p.Measure(width)
				if size != wantSize {
					t.Errorf("Measure(%v) = %v, unbounded framesetter gives %v", width, size, wantSize)
				}

				defaultFrame, defaultRanges := framesetterFrameAndRanges(defaultFS, wrapWidth, tall)
				Release(defaultFrame)
				if units == coreTextUnboundedThreshold {
					if !slices.Equal(defaultRanges, refRanges) {
						t.Fatalf("default framesetter disagrees with unbounded at %d UTF-16 units", units)
					}
				} else if slices.Equal(defaultRanges, refRanges) {
					t.Logf("default framesetter still matches unbounded at %d UTF-16 units; this paragraph does not exercise the CoreText limit", units)
				} else {
					limited = true
				}

				l := p.Layout(driver.Size{Width: width, Height: size.Height}).(*Layout)
				defer l.Release()
				if l.frame != 0 {
					t.Fatal("layout should defer making its frame")
				}
				lines := l.TextLines()
				if l.frame == 0 {
					t.Fatal("Layout.laid did not create its frame")
				}
				if len(lines) != len(refRanges) {
					t.Fatalf("TextLines has %d lines, unbounded framesetter has %d", len(lines), len(refRanges))
				}
				for i, line := range lines {
					r := refRanges[i]
					start, end := driver.UTF16Offset(text, r.Location), driver.UTF16Offset(text, r.Location+r.Length)
					if line.Start != start || line.End != end {
						t.Errorf("line %d UTF-8 range [%d,%d), want [%d,%d) from unbounded framesetter", i, line.Start, line.End, start, end)
					}
					start, end = driver.UTF16Units(text, line.Start), driver.UTF16Units(text, line.End)
					if start != r.Location || end != r.Location+r.Length {
						t.Errorf("line %d UTF-16 range [%d,%d), want [%d,%d)", i, start, end, r.Location, r.Location+r.Length)
					}
				}
			})
		}
	}
	if !limited {
		t.Error("no paragraph exercises the CoreText limit")
	}
}

func TestFittedColumnKeepsWrappedTextAboveNextItem(t *testing.T) {
	root := core.NewRoot(core.RootOptions{})
	t.Cleanup(root.Dispose)
	tree := core.NewTree(root, TextEngine{})
	tree.SetEnvironment(core.Environment{PixelRatio: 2})
	tree.Resize(core.Size{Width: 240, Height: 300}, core.Geometry{})

	var text, next core.Ref
	tree.Mount(func(*core.Scope) core.Node {
		return core.View{Style: core.Style{AlignItems: core.AlignEnd}, Children: []core.Node{
			core.View{Style: core.Style{MaxWidth: core.Pt(62.5)}, Children: []core.Node{
				core.View{Children: []core.Node{
					core.Text{Ref: &text, Content: strings.Repeat("A\u3002\u7532\u4e59\uff0c\u4e19\u4e01", 4) + "\u4e0b\uff1f",
						Style: core.Style{Language: "zh-Hans", FontSize: 14.5, LineHeight: 23.2}},
				}},
			}},
			core.View{Ref: &next, Style: core.Style{Width: core.Pt(10), Height: core.Pt(10)}},
		}}
	})
	for _, item := range tree.Commit().Items {
		if item.Kind == driver.ItemText {
			t.Cleanup(item.Text.Layout.(*Layout).Release)
		}
	}
	textBox, textOK := text.Bounds()
	nextBox, nextOK := next.Bounds()
	if !textOK || !nextOK {
		t.Fatal("text and next item should both have bounds")
	}
	if bottom := textBox.Origin.Y + textBox.Size.Height; bottom > nextBox.Origin.Y {
		t.Fatalf("wrapped text ends at %v, next item starts at %v", bottom, nextBox.Origin.Y)
	}
}

func TestAttachmentUsesBaselineOfFallbackText(t *testing.T) {
	descent := func(text string) driver.Points {
		p := TextEngine{}.Prepare(&driver.AttributedText{Text: text, Style: driver.TextStyle{Font: driver.Font{Family: "Menlo", Size: 22}}})
		defer p.Release()
		l := p.Layout(core.Size{Width: 300, Height: 30}).(*Layout)
		defer l.Release()
		return l.TextLines()[0].Descender
	}
	// The font the system falls back to follows its languages, and the one it takes for Japanese is no deeper than Menlo: take a script whose font is.
	fallback := ""
	for _, text := range []string{"漢字", "ไทย", "हिन्दी"} {
		if descent(text) != descent("AB") {
			fallback = text
			break
		}
	}
	if fallback == "" {
		t.Skip("no fallback font here has another descent than Menlo")
	}

	root := core.NewRoot(core.RootOptions{})
	t.Cleanup(root.Dispose)
	tree := core.NewTree(root, TextEngine{})
	tree.Resize(core.Size{Width: 300, Height: 150}, core.Geometry{})

	var outer, inner core.Ref
	tree.Mount(func(*core.Scope) core.Node {
		return core.Text{Ref: &outer, Style: core.Style{FontFamily: "Menlo", FontSize: 22}, Spans: []core.Span{
			{Content: "AB "},
			{Attachment: core.View{Children: []core.Node{
				core.Text{Ref: &inner, Content: fallback},
			}}},
		}}
	})
	var outside, inside *Layout
	for _, it := range tree.Commit().Items {
		if it.Kind != driver.ItemText {
			continue
		}
		l := it.Text.Layout.(*Layout)
		t.Cleanup(l.Release)
		if it.Text.Text == fallback {
			inside = l
		} else {
			outside = l
		}
	}
	if outside == nil || inside == nil {
		t.Fatal("both texts should be mounted")
	}
	_, outerLines, _ := outside.placed()
	_, innerLines, _ := inside.placed()
	outerBox, outerOK := outer.Bounds()
	innerBox, innerOK := inner.Bounds()
	if !outerOK || !innerOK {
		t.Fatal("both texts should have bounds")
	}
	want := float64(outerBox.Origin.Y) + outerLines[0].Y
	got := float64(innerBox.Origin.Y) + innerLines[0].Y
	if got < want-0.01 || got > want+0.01 {
		t.Fatalf("fallback text baseline = %v, surrounding line baseline = %v", got, want)
	}
}

var (
	cgBitmapOnce     sync.Once
	cgDeviceRGB      func() uintptr
	cgBitmapCtxNew   func(data unsafe.Pointer, w, h, bits, row, space uintptr, info uint32) uintptr
	cgDeviceRGBSpace uintptr
)

func initCGBitmap() {
	cgBitmapOnce.Do(func() {
		cg := load("/System/Library/Frameworks/CoreGraphics.framework/CoreGraphics")
		purego.RegisterLibFunc(&cgDeviceRGB, cg, "CGColorSpaceCreateDeviceRGB")
		purego.RegisterLibFunc(&cgBitmapCtxNew, cg, "CGBitmapContextCreate")
		cgDeviceRGBSpace = cgDeviceRGB()
	})
}

// render draws text laid out at size into a white RGBA bitmap, as a
// flipped view's drawing does.
func render(t *testing.T, text *driver.AttributedText, size driver.Size) (*image.RGBA, *Layout) {
	t.Helper()
	p := TextEngine{}.Prepare(text)
	defer p.Release()
	return renderWith(t, p, size)
}

// renderWith is render of a text prepared already.
func renderWith(t *testing.T, p driver.PreparedText, size driver.Size) (*image.RGBA, *Layout) {
	t.Helper()
	initCGBitmap()
	w, h := int(size.Width), int(size.Height)
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	for i := range img.Pix {
		img.Pix[i] = 0xff
	}
	const premultipliedLast = 1
	ctx := cgBitmapCtxNew(unsafe.Pointer(&img.Pix[0]), uintptr(w), uintptr(h), 8, uintptr(img.Stride), cgDeviceRGBSpace, premultipliedLast)
	defer Release(ctx)
	return draw(t, ctx, img, p, size)
}

func draw(t *testing.T, ctx uintptr, img *image.RGBA, p driver.PreparedText, size driver.Size) (*image.RGBA, *Layout) {
	t.Helper()
	w, h := int(size.Width), int(size.Height)
	l := p.Layout(size).(*Layout)
	t.Cleanup(l.Release)
	// The bitmap's rows go top down in memory but its space is y up:
	// flip it as a flipped view's is.
	cgContextTranslateCTM(ctx, 0, float64(h))
	cgContextScaleCTM(ctx, 1, -1)
	l.DrawBackgrounds(ctx, Rect(0, 0, 0, 0))
	l.Draw(ctx, float64(h), Rect(0, 0, float64(w), float64(h)), true)
	if dir := os.Getenv("NSGO_TEXT_PNG"); dir != "" {
		f, err := os.Create(dir + "/" + strings.ReplaceAll(t.Name(), "/", "-") + ".png")
		if err == nil {
			png.Encode(f, img)
			f.Close()
		}
	}
	return img, l
}

// inked counts the pixels in r darker than white, and those that are red.
func inked(img *image.RGBA, r image.Rectangle) (dark, red int) {
	for y := r.Min.Y; y < r.Max.Y; y++ {
		for x := r.Min.X; x < r.Max.X; x++ {
			c := img.RGBAAt(x, y)
			if c.R < 200 || c.G < 200 || c.B < 200 {
				dark++
			}
			if c.R > 180 && c.G < 120 && c.B < 120 {
				red++
			}
		}
	}
	return dark, red
}

func TestTextEllipsizeModes(t *testing.T) {
	text := "Lorem ipsum dolor sit amet, consectetur adipiscing elit, sed do eiusmod tempor"
	for name, mode := range map[string]driver.EllipsizeMode{"tail": driver.EllipsizeTail, "head": driver.EllipsizeHead,
		"middle": driver.EllipsizeMiddle, "clip": driver.EllipsizeClip} {
		t.Run(name, func(t *testing.T) {
			at := driver.AttributedText{Text: text, Style: driver.TextStyle{Font: driver.Font{Size: 14, Weight: 400}, Color: driver.RGB(0)},
				MaxLines: 2, Ellipsize: mode}
			_, l := render(t, &at, driver.Size{Width: 200, Height: 40})
			lines := l.TextLines()
			if len(lines) != 2 {
				t.Fatalf("%d lines, want 2", len(lines))
			}
			if w := lines[1].Bounds.Size.Width; w > 201 {
				t.Errorf("last line %v wide, want within 200", w)
			}
			if lines[1].End != len(text) {
				t.Errorf("last line ends at %d, want the text's end", lines[1].End)
			}
			if lines[0].CapHeight <= 0 || lines[0].XHeight <= 0 || lines[0].Ascender <= 0 {
				t.Errorf("metrics %+v", lines[0])
			}
		})
	}
}

func TestLimitedTextUsesAvailableWidth(t *testing.T) {
	const width driver.Points = 72
	for _, tc := range []struct {
		name, text string
		lines      int
	}{
		{"one line", "Earth Science Weekly", 1},
		{"two lines", "Short line\nA Supercalifragilisticexpialidocious", 2},
	} {
		t.Run(tc.name, func(t *testing.T) {
			p := TextEngine{}.Prepare(&driver.AttributedText{Text: tc.text, MaxLines: tc.lines,
				Style: driver.TextStyle{Font: driver.Font{Size: 13}, Color: driver.RGB(0)}})
			defer p.Release()
			size := p.Measure(width)
			fitted := p.Layout(size).(*Layout)
			defer fitted.Release()
			fixed := p.Layout(driver.Size{Width: width, Height: size.Height}).(*Layout)
			defer fixed.Release()
			got, want := fitted.TextLines(), fixed.TextLines()
			if len(got) != tc.lines || len(want) != tc.lines {
				t.Fatalf("got %d lines at measured size %v and %d at width %v, want %d", len(got), size, len(want), width, tc.lines)
			}
			if g, w := got[tc.lines-1].Bounds.Size.Width, want[tc.lines-1].Bounds.Size.Width; g < w-0.5 {
				t.Errorf("last line is %v points wide in the measured %v-point box, want %v as in the %v-point box", g, size.Width, w, width)
			}
		})
	}
}

func TestLimitedTextKeepsWidthAtHardBreak(t *testing.T) {
	p := TextEngine{}.Prepare(&driver.AttributedText{Text: "Short\nline", MaxLines: 1,
		Style: driver.TextStyle{Font: driver.Font{Size: 13}, Color: driver.RGB(0)}})
	defer p.Release()
	if bounded, intrinsic := p.Measure(200), p.Measure(driver.Auto); bounded != intrinsic {
		t.Errorf("text cut at a hard break measures %v with room to spare, want intrinsic size %v", bounded, intrinsic)
	}
}

func TestLimitedTextAlignsEllipsis(t *testing.T) {
	const width driver.Points = 72
	for _, tc := range []struct {
		name  string
		align driver.TextAlign
		rtl   bool
		flush driver.Points
	}{
		{"center", driver.TextAlignCenter, false, 0.5},
		{"end", driver.TextAlignEnd, false, 1},
		{"RTL start", driver.TextAlignStart, true, 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			at := driver.AttributedText{Text: "Earth Science Weekly", MaxLines: 1, Style: driver.TextStyle{
				Font: driver.Font{Size: 13}, Color: driver.RGB(0), Align: tc.align, RTL: tc.rtl,
			}}
			_, l := render(t, &at, driver.Size{Width: width, Height: 24})
			lines := l.TextLines()
			if len(lines) != 1 {
				t.Fatalf("got %d lines, want 1", len(lines))
			}
			b := lines[0].Bounds
			want := (width - b.Size.Width) * tc.flush
			if b.Size.Width <= 0 || b.Size.Width > width || b.Origin.X < want-0.5 || b.Origin.X > want+0.5 {
				t.Errorf("truncated line at x=%v, width=%v: want x=%v within %v points", b.Origin.X, b.Size.Width, want, width)
			}
		})
	}
}

func TestUnderlineClearsDescenders(t *testing.T) {
	st := driver.TextStyle{Font: driver.Font{Size: 28}, LineHeight: 40, Color: driver.RGB(0), Decoration: driver.TextDecorationUnderline, DecorationColor: driver.RGB(0xff0000)}
	img, _ := render(t, &driver.AttributedText{Text: "gjpqy", Style: st}, driver.Size{Width: 180, Height: 52})
	last, first := -1, img.Rect.Max.Y
	for y := 0; y < img.Rect.Max.Y; y++ {
		d, r := inked(img, image.Rect(0, y, img.Rect.Max.X, y+1))
		if r > 0 {
			first = min(first, y)
		} else if d > 0 {
			last = y
		}
	}
	if first == img.Rect.Max.Y || last < 0 || first <= last+1 {
		t.Fatalf("ink ends at %d, underline starts at %d", last, first)
	}
}

func TestShiftedGlyphBaseline(t *testing.T) {
	st := driver.TextStyle{Font: driver.Font{Size: 24}, LineHeight: 42, Color: driver.RGB(0)}
	raised := st
	raised.BaselineShift = 7
	text := "XX"
	img, _ := render(t, &driver.AttributedText{Text: text, Style: st, Spans: []driver.TextSpan{{Start: 1, End: 2, Style: raised}}}, driver.Size{Width: 120, Height: 64})
	top := func(x0, x1 int) int {
		for y := range 64 {
			if d, _ := inked(img, image.Rect(x0, y, x1, y+1)); d > 0 {
				return y
			}
		}
		return 64
	}
	if got := top(0, 10) - top(21, 31); got < 6 || got > 8 {
		t.Errorf("raised glyph moved %d pixels", got)
	}
}

func TestPaddingWrapsWithText(t *testing.T) {
	const left = "\ufffc\u2060"
	const right = "\u2060\ufffc"
	const prefix = "WW "
	const text = prefix + left + "X" + right
	st := driver.TextStyle{Font: driver.Font{Size: 20}, Color: driver.RGB(0)}
	p := TextEngine{}.Prepare(&driver.AttributedText{
		Text: text, Style: st, Spans: []driver.TextSpan{{Start: len(prefix), End: len(text), Padded: true, Style: st}},
		Attachments: []driver.TextAttachment{
			{Offset: len(prefix), Size: driver.Size{Width: 8}, Spacer: true},
			{Offset: len(text) - len(string(driver.AttachmentRune)), Size: driver.Size{Width: 9}, Spacer: true},
		},
	})
	defer p.Release()
	width := p.Measure(driver.Auto).Width
	for _, cut := range []driver.Points{4, 18} {
		l := p.Layout(driver.Size{Width: width - cut, Height: 120}).(*Layout)
		lines := l.TextLines()
		l.Release()
		if len(lines) != 2 || lines[1].Start != len(prefix) || lines[1].End != len(text) {
			t.Errorf("cut %v separated text from its spacers: %+v", cut, lines)
		}
	}
}

func TestTextDecorationsAndShadow(t *testing.T) {
	red := driver.RGB(0xff0000)
	at := driver.AttributedText{Text: "Wavy", Style: driver.TextStyle{Font: driver.Font{Size: 20, Weight: 400}, Color: driver.RGB(0x000000),
		Decoration: driver.TextDecorationUnderline, DecorationStyle: driver.DecorationWavy, DecorationColor: red}}
	img, _ := render(t, &at, driver.Size{Width: 80, Height: 30})
	if _, r := inked(img, img.Rect); r < 10 {
		t.Errorf("a wavy red underline drew %d red pixels", r)
	}
	zigzag := driver.AttributedText{Text: "Zigzag", Style: driver.TextStyle{Font: driver.Font{Size: 20, Weight: 400}, Color: driver.RGB(0x000000),
		Decoration: driver.TextDecorationUnderline, DecorationStyle: driver.DecorationZigzag, DecorationColor: red, DecorationThickness: 0.7}}
	img, _ = render(t, &zigzag, driver.Size{Width: 90, Height: 30})
	if _, r := inked(img, img.Rect); r < 10 {
		t.Errorf("a sub-1pt zigzag red underline drew %d red pixels", r)
	}
	plain := driver.AttributedText{Text: "Shadow", Style: driver.TextStyle{Font: driver.Font{Size: 20, Weight: 400}, Color: driver.RGB(0xffffff)}}
	img, _ = render(t, &plain, driver.Size{Width: 90, Height: 30})
	if d, _ := inked(img, img.Rect); d != 0 {
		t.Fatalf("white text drew %d dark pixels", d)
	}
	plain.Shadow = driver.TextShadow{Color: driver.RGB(0x000000), Offset: driver.Point{X: 2, Y: 2}}
	img, _ = render(t, &plain, driver.Size{Width: 90, Height: 30})
	if d, _ := inked(img, img.Rect); d < 20 {
		t.Errorf("a black shadow drew %d dark pixels", d)
	}
}

func TestTextJustified(t *testing.T) {
	at := driver.AttributedText{Text: "aa bb cc dd ee ff gg hh ii jj kk ll mm nn oo pp", Style: driver.TextStyle{
		Font: driver.Font{Size: 14, Weight: 400}, Color: driver.RGB(0), Align: driver.TextAlignJustify}}
	_, l := render(t, &at, driver.Size{Width: 120, Height: 80})
	lines := l.TextLines()
	if len(lines) < 2 {
		t.Fatalf("%d lines, want several", len(lines))
	}
	if w := lines[0].Bounds.Size.Width; w < 118 {
		t.Errorf("first line %v wide, want stretched to 120", w)
	}
	if lines[1].Start != lines[0].End {
		t.Errorf("lines %+v do not follow each other", lines[:2])
	}
}

func TestLayoutsHitTestTheirCharacters(t *testing.T) {
	style := driver.TextStyle{Font: driver.Font{Size: 20}, Color: driver.RGB(0), Align: driver.TextAlignStart}
	text := &driver.AttributedText{Text: "abc def\nghi", Style: style}
	p := TextEngine{}.Prepare(text)
	defer p.Release()
	size := p.Measure(driver.Auto)
	l := p.Layout(size).(*Layout)
	defer l.Release()
	lines := l.TextLines()
	if len(lines) != 2 {
		t.Fatalf("%d lines, want 2", len(lines))
	}
	first := lines[0].Bounds
	// Past the first line's end: before its break, on that line.
	if c := l.HitTest(driver.Point{X: first.Size.Width + 50, Y: first.Origin.Y + 2}); c.Offset != 7 {
		t.Fatalf("past the first line: %+v, want 7", c)
	}
	if c := l.HitTest(driver.Point{X: -5, Y: first.Size.Height + 4}); c.Offset != 8 {
		t.Fatalf("the second line's start: %+v, want 8", c)
	}
	a, ok := l.CaretRect(driver.Caret{Offset: 1})
	b, _ := l.CaretRect(driver.Caret{Offset: 2})
	if !ok || a.Origin.X <= 0 || b.Origin.X <= a.Origin.X || a.Size.Height < 20 {
		t.Fatalf("carets %v and %v should step right, line high", a, b)
	}
	if c := l.HitTest(driver.Point{X: (a.Origin.X+b.Origin.X)/2 + 1, Y: 2}); c.Offset != 2 {
		t.Fatalf("right of the middle of b: %+v, want 2", c)
	}
	rects := l.RangeRects(5, 9, nil)
	if len(rects) != 2 || rects[1].Origin.Y <= rects[0].Origin.Y || rects[0].Origin.X+rects[0].Size.Width < first.Size.Width-0.5 {
		t.Fatalf("a range across the break covers %v, want the rest of the first line and the second's start", rects)
	}
	// Mixed directions: the Hebrew is drawn right to left after "ab".
	mixed := TextEngine{}.Prepare(&driver.AttributedText{Text: "ab אבג cd", Style: style})
	defer mixed.Release()
	ml := mixed.Layout(mixed.Measure(driver.Auto)).(*Layout)
	defer ml.Release()
	if r := ml.RangeRects(1, 5, nil); len(r) != 2 {
		t.Fatalf("a range from b into the Hebrew covers %v, want two boxes", r)
	}
	// A run's last character ends where the next run starts.
	bold := style
	bold.Font.Weight = 700
	styled := TextEngine{}.Prepare(&driver.AttributedText{Text: "NSGo runs apps", Style: style,
		Spans: []driver.TextSpan{{Start: 0, End: 4, Style: bold}}})
	defer styled.Release()
	sl := styled.Layout(styled.Measure(driver.Auto)).(*Layout)
	defer sl.Release()
	apps, _ := sl.CaretRect(driver.Caret{Offset: 10})
	if r := sl.RangeRects(10, 14, nil); len(r) != 1 || r[0].Origin.X < apps.Origin.X-0.5 {
		t.Fatalf("the range of apps covers %v, want one box from x %v", r, apps.Origin.X)
	}
	empty := TextEngine{}.Prepare(&driver.AttributedText{Style: style})
	defer empty.Release()
	el := empty.Layout(empty.Measure(driver.Auto)).(*Layout)
	if r, ok := el.CaretRect(driver.Caret{}); !ok || r.Size.Height <= 0 || el.HitTest(driver.Point{X: 5, Y: 5}).Offset != 0 {
		t.Fatalf("an empty text's caret %v %v", r, ok)
	}
	el.Release()
	unread := p.Layout(size).(*Layout)
	unread.Release()
	if c := unread.HitTest(driver.Point{X: 10, Y: 2}); c != (driver.Caret{}) {
		t.Fatalf("a layout released unread answered %+v", c)
	}
}

func caretLayoutFor(t *testing.T, text string, style driver.TextStyle) (*Layout, driver.CaretLayout) {
	t.Helper()
	prepared := TextEngine{}.Prepare(&driver.AttributedText{Text: text, Style: style})
	t.Cleanup(prepared.Release)
	layout := prepared.Layout(prepared.Measure(driver.Auto)).(*Layout)
	t.Cleanup(layout.Release)
	return layout, layout.caretLines()
}

func TestBreaksAtUnicodeLineBreaksAndBounds(t *testing.T) {
	style := driver.TextStyle{Font: driver.Font{Size: 20}, Color: driver.RGB(0)}
	tests := []struct {
		name     string
		text     string
		breaks   []int
		notBreak []int
	}{
		{name: "lf", text: "abc\ndef", breaks: []int{3}, notBreak: []int{0, 1, 2, 4, 5, 6}},
		{name: "crlf", text: "abc\r\ndef", breaks: []int{3, 4}, notBreak: []int{0, 1, 2, 5, 6, 7}},
		{name: "next line", text: "abc\u0085def", breaks: []int{3}, notBreak: []int{4}},
		{name: "vertical tab", text: "abc\vdef", breaks: []int{3}, notBreak: []int{4}},
		{name: "form feed", text: "abc\fdef", breaks: []int{3}, notBreak: []int{4}},
		{name: "line separator", text: "abc\u2028def", breaks: []int{3}, notBreak: []int{4}},
		{name: "paragraph separator", text: "abc\u2029def", breaks: []int{3}, notBreak: []int{4}},
		{name: "multibyte prefix", text: "a😀\u2028def", breaks: []int{3}, notBreak: []int{0, 1, 2, 4, 5, 6}},
	}
	for _, testCase := range tests {
		t.Run(testCase.name, func(t *testing.T) {
			prepared := TextEngine{}.Prepare(&driver.AttributedText{Text: testCase.text, Style: style})
			t.Cleanup(prepared.Release)
			layout := prepared.Layout(prepared.Measure(driver.Auto)).(*Layout)
			t.Cleanup(layout.Release)
			units := len(utf16.Encode([]rune(testCase.text)))
			if got := layout.utf16Units(); got != units {
				t.Fatalf("utf16Units() = %d, want %d", got, units)
			}
			for _, offset := range testCase.breaks {
				if !layout.breaksAt(offset) {
					t.Errorf("breaksAt(%d) = false, want true", offset)
				}
			}
			notBreak := append(slices.Clone(testCase.notBreak), -1, units, units+1)
			for _, offset := range notBreak {
				if layout.breaksAt(offset) {
					t.Errorf("breaksAt(%d) = true, want false", offset)
				}
			}
		})
	}
	t.Run("empty", func(t *testing.T) {
		prepared := TextEngine{}.Prepare(&driver.AttributedText{Style: style})
		t.Cleanup(prepared.Release)
		layout := prepared.Layout(driver.Size{}).(*Layout)
		t.Cleanup(layout.Release)
		for _, offset := range []int{-1, 0, 1} {
			if layout.breaksAt(offset) {
				t.Errorf("breaksAt(%d) = true on an empty layout, want false", offset)
			}
		}
	})
}

func TestCaretLinesStripUnicodeLineBreaks(t *testing.T) {
	style := driver.TextStyle{Font: driver.Font{Size: 20}, Color: driver.RGB(0), Align: driver.TextAlignStart}
	referenceLayout, referenceLines := caretLayoutFor(t, "abc\ndef", style)
	if len(referenceLines) != 2 {
		t.Fatalf("LF reference has %d lines, want 2", len(referenceLines))
	}
	tests := []struct {
		name string
		text string
	}{
		{name: "line separator", text: "abc\u2028def"},
		{name: "paragraph separator", text: "abc\u2029def"},
		{name: "next line", text: "abc\u0085def"},
		{name: "vertical tab", text: "abc\vdef"},
		{name: "form feed", text: "abc\fdef"},
	}
	for _, testCase := range tests {
		t.Run(testCase.name, func(t *testing.T) {
			layout, lines := caretLayoutFor(t, testCase.text, style)
			if len(lines) != 2 {
				t.Fatalf("layout has %d lines, want 2", len(lines))
			}
			if len(lines[0].Clusters) != 3 {
				t.Errorf("line 0 clusters = %+v, want only the three characters before the break", lines[0].Clusters)
			}
			for clusterIndex, cluster := range lines[0].Clusters {
				if cluster.Start != clusterIndex || cluster.End != clusterIndex+1 {
					t.Errorf("line 0 cluster %d = %+v, want offsets %d..%d",
						clusterIndex, cluster, clusterIndex, clusterIndex+1)
				}
			}
			pastLineZero := driver.Point{
				X: lines[0].Box.Origin.X + lines[0].Box.Size.Width + 50,
				Y: lines[0].Box.Origin.Y + lines[0].Box.Size.Height/2,
			}
			if caret := layout.HitTest(pastLineZero); caret.Offset != 3 {
				t.Errorf("hit test past line 0 = %+v, want offset 3 before the break", caret)
			}
			for offset := range 8 {
				gotRect, gotOK := layout.CaretRect(driver.Caret{Offset: offset})
				wantRect, wantOK := referenceLayout.CaretRect(driver.Caret{Offset: offset})
				if gotOK != wantOK || gotRect != wantRect {
					t.Errorf("caret rect at %d = %+v, %v; want LF reference %+v, %v",
						offset, gotRect, gotOK, wantRect, wantOK)
				}
			}
			points := []driver.Point{
				{X: lines[0].Box.Origin.X - 10, Y: lines[0].Box.Origin.Y + lines[0].Box.Size.Height/2},
				{X: lines[0].Box.Origin.X + lines[0].Box.Size.Width/2, Y: lines[0].Box.Origin.Y + lines[0].Box.Size.Height/2},
				pastLineZero,
				{X: lines[1].Box.Origin.X - 10, Y: lines[1].Box.Origin.Y + lines[1].Box.Size.Height/2},
				{X: lines[1].Box.Origin.X + lines[1].Box.Size.Width/2, Y: lines[1].Box.Origin.Y + lines[1].Box.Size.Height/2},
				{X: lines[1].Box.Origin.X + lines[1].Box.Size.Width + 50, Y: lines[1].Box.Origin.Y + lines[1].Box.Size.Height/2},
			}
			for _, point := range points {
				got := layout.HitTest(point)
				want := referenceLayout.HitTest(point)
				if got != want {
					t.Errorf("hit test at %+v = %+v, want LF reference %+v", point, got, want)
				}
			}
		})
	}
}

func TestCaretLinesPreserveLFAndCRLF(t *testing.T) {
	style := driver.TextStyle{Font: driver.Font{Size: 20}, Color: driver.RGB(0), Align: driver.TextAlignStart}
	tests := []struct {
		name         string
		text         string
		lineZeroEnd  int
		lineOneStart int
		textEnd      int
	}{
		{name: "lf", text: "abc\ndef", lineZeroEnd: 4, lineOneStart: 4, textEnd: 7},
		{name: "crlf", text: "abc\r\ndef", lineZeroEnd: 5, lineOneStart: 5, textEnd: 8},
	}
	for _, testCase := range tests {
		t.Run(testCase.name, func(t *testing.T) {
			layout, lines := caretLayoutFor(t, testCase.text, style)
			if len(lines) != 2 {
				t.Fatalf("layout has %d lines, want 2", len(lines))
			}
			if lines[0].Start != 0 || lines[0].End != testCase.lineZeroEnd {
				t.Errorf("line 0 range = %d..%d, want 0..%d", lines[0].Start, lines[0].End, testCase.lineZeroEnd)
			}
			if len(lines[0].Clusters) != 3 {
				t.Errorf("line 0 clusters = %+v, want only the three characters before the break", lines[0].Clusters)
			}
			for clusterIndex, cluster := range lines[0].Clusters {
				if cluster.Start != clusterIndex || cluster.End != clusterIndex+1 {
					t.Errorf("line 0 cluster %d = %+v, want offsets %d..%d",
						clusterIndex, cluster, clusterIndex, clusterIndex+1)
				}
			}
			pastLineZero := driver.Point{
				X: lines[0].Box.Origin.X + lines[0].Box.Size.Width + 50,
				Y: lines[0].Box.Origin.Y + lines[0].Box.Size.Height/2,
			}
			if caret := layout.HitTest(pastLineZero); caret != (driver.Caret{Offset: 3}) {
				t.Errorf("hit test past line 0 = %+v, want offset 3", caret)
			}
			if lines[1].Start != testCase.lineOneStart {
				t.Errorf("line 1 starts at %d, want %d", lines[1].Start, testCase.lineOneStart)
			}
			if len(lines[1].Clusters) == 0 {
				t.Fatal("line 1 has no clusters")
			}
			firstCluster := lines[1].Clusters[0]
			lastCluster := lines[1].Clusters[len(lines[1].Clusters)-1]
			if firstCluster.Start != testCase.lineOneStart || lastCluster.End != testCase.textEnd {
				t.Errorf("line 1 clusters span %d..%d, want %d..%d",
					firstCluster.Start, lastCluster.End, testCase.lineOneStart, testCase.textEnd)
			}
			pastLineOne := driver.Point{
				X: lines[1].Box.Origin.X + lines[1].Box.Size.Width + 50,
				Y: lines[1].Box.Origin.Y + lines[1].Box.Size.Height/2,
			}
			if caret := layout.HitTest(pastLineOne); caret.Offset != testCase.textEnd {
				t.Errorf("hit test past line 1 = %+v, want offset %d", caret, testCase.textEnd)
			}
		})
	}
}

func TestHiddenSpansSkipped(t *testing.T) {
	black := driver.RGB(0x000000)
	red := driver.RGB(0xff0000)
	base := driver.TextStyle{Font: driver.Font{Family: "Menlo", Size: 20, Weight: 400}, Color: black}

	// 1. A hidden span keeps its layout advance while skipping glyphs,
	//    decorations, background and shadow, and visible spans around it
	//    stay at the exact same positions.
	text := "AAA   BBB   CCC"
	shown := &driver.AttributedText{
		Text:  text,
		Style: base,
		Spans: []driver.TextSpan{
			{Start: 0, End: 6, Style: base},
			{Start: 6, End: 9, Style: base},
			{Start: 9, End: len(text), Style: base},
		},
	}
	hiddenStyle := base
	hiddenStyle.Decoration = driver.TextDecorationUnderline | driver.TextDecorationLineThrough
	hiddenStyle.DecorationColor = red
	withHidden := &driver.AttributedText{
		Text:  text,
		Style: base,
		Spans: []driver.TextSpan{
			{Start: 0, End: 6, Style: base},
			{Start: 6, End: 9, Style: hiddenStyle, Hidden: true, Background: driver.TextBackground{Color: red}},
			{Start: 9, End: len(text), Style: base},
		},
	}
	ps := TextEngine{}.Prepare(shown)
	defer ps.Release()
	ph := TextEngine{}.Prepare(withHidden)
	defer ph.Release()
	sizeS, sizeH := ps.Measure(driver.Auto), ph.Measure(driver.Auto)
	if sizeS != sizeH {
		t.Fatalf("measured size changed: visible %v, hidden %v", sizeS, sizeH)
	}
	canvas := driver.Size{Width: 240, Height: 40}
	imgS, layS := renderWith(t, ps, canvas)
	imgH, layH := renderWith(t, ph, canvas)
	caretStartS, _ := layS.CaretRect(driver.Caret{Offset: 6})
	caretEndS, _ := layS.CaretRect(driver.Caret{Offset: 9})
	caretEndH, _ := layH.CaretRect(driver.Caret{Offset: 9})
	if caretEndS.Origin.X != caretEndH.Origin.X {
		t.Fatalf("trailing span x = %v, want %v", caretEndH.Origin.X, caretEndS.Origin.X)
	}
	midRect := image.Rect(int(caretStartS.Origin.X)+1, 0, int(caretEndS.Origin.X)-1, int(canvas.Height))
	if d, _ := inked(imgS, midRect); d < 20 {
		t.Fatalf("control visible middle span drew only %d dark pixels", d)
	}
	if d, r := inked(imgH, midRect); d != 0 || r != 0 {
		t.Errorf("hidden middle span drew %d dark and %d red pixels", d, r)
	}
	// Visible left and right spans still draw.
	leftRect := image.Rect(0, 0, int(caretStartS.Origin.X)-2, int(canvas.Height))
	rightRect := image.Rect(int(caretEndS.Origin.X)+2, 0, int(canvas.Width), int(canvas.Height))
	if d, _ := inked(imgH, leftRect); d < 20 {
		t.Errorf("left visible span drew only %d dark pixels", d)
	}
	if d, _ := inked(imgH, rightRect); d < 20 {
		t.Errorf("right visible span drew only %d dark pixels", d)
	}

	// 2. Hidden color emoji, decorations and shadow draw nothing at all.
	allHidden := &driver.AttributedText{
		Text:   "😀 Hide",
		Style:  base,
		Shadow: driver.TextShadow{Color: black, Offset: driver.Point{X: 3, Y: 3}, Radius: 2},
		Spans: []driver.TextSpan{{
			Start: 0, End: len("😀 Hide"), Hidden: true,
			Style: driver.TextStyle{
				Font:            base.Font,
				Color:           black,
				Decoration:      driver.TextDecorationUnderline | driver.TextDecorationLineThrough,
				DecorationStyle: driver.DecorationWavy,
				DecorationColor: red,
			},
			Background: driver.TextBackground{Color: red},
		}},
	}
	imgAll, _ := render(t, allHidden, driver.Size{Width: 160, Height: 48})
	if d, r := inked(imgAll, imgAll.Rect); d != 0 || r != 0 {
		t.Errorf("all-hidden emoji+deco+shadow drew %d dark and %d red pixels", d, r)
	}

	// 3. Visible span keeps its solid underline and shadow alongside a hidden span.
	underlined := base
	underlined.Decoration = driver.TextDecorationUnderline
	underlined.DecorationColor = red
	mixed := &driver.AttributedText{
		Text:   "Show     Hide",
		Style:  base,
		Shadow: driver.TextShadow{Color: black, Offset: driver.Point{X: 2, Y: 2}},
		Spans: []driver.TextSpan{
			{Start: 0, End: 4, Style: underlined},
			{Start: 4, End: 9, Style: base},
			{Start: 9, End: 13, Style: underlined, Hidden: true},
		},
	}
	imgMix, layMix := render(t, mixed, driver.Size{Width: 220, Height: 48})
	showEnd, _ := layMix.CaretRect(driver.Caret{Offset: 4})
	hideStart, _ := layMix.CaretRect(driver.Caret{Offset: 9})
	if _, r := inked(imgMix, image.Rect(0, 0, int(showEnd.Origin.X)+4, 48)); r < 10 {
		t.Errorf("visible span alongside hidden span drew only %d red underline pixels", r)
	}
	if d, r := inked(imgMix, image.Rect(int(hideStart.Origin.X), 0, 220, 48)); d != 0 || r != 0 {
		t.Errorf("hidden span with underline and shadow drew %d dark and %d red pixels", d, r)
	}
}

// TestTextWrapsWhereItMeasures checks that a text measured at a width draws on as many lines as it measured there, where a line of it is a little wider than the box but within the half point Layout wraps past it (#2733).
func TestTextWrapsWhereItMeasures(t *testing.T) {
	base := driver.TextStyle{Font: driver.Font{Size: 16}, Color: driver.RGB(0), LineHeight: 23}
	heavy := base
	heavy.Font.Weight = 900
	// A line with a heavy, backgrounded word, twice: the box is a hair narrower than the line, which Layout fits twice and Measure, without the same slack, fits a character fewer of on each of three lines.
	line := "この俺を差し置いた剣聖の名を目指す者は全て弓矢"
	a, b := len("この俺を"), len("この俺を差し置いた")
	mark := func(at int) driver.TextSpan {
		return driver.TextSpan{Start: at + a, End: at + b, Style: heavy, Background: driver.TextBackground{Color: driver.RGB(0xffd60a), Radius: 3}}
	}
	for _, tc := range []struct {
		name       string
		line, text driver.AttributedText
	}{
		{"framed", driver.AttributedText{Text: line, Style: base, Spans: []driver.TextSpan{mark(0)}},
			driver.AttributedText{Text: line + line, Style: base, Spans: []driver.TextSpan{mark(0), mark(len(line))}}},
		{"one line", driver.AttributedText{Text: "Earth Science Weekly", Style: driver.TextStyle{Font: driver.Font{Size: 13}, Color: driver.RGB(0)}},
			driver.AttributedText{Text: "Earth Science Weekly", Style: driver.TextStyle{Font: driver.Font{Size: 13}, Color: driver.RGB(0)}}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			one := TextEngine{}.Prepare(&tc.line)
			width := one.Measure(driver.Auto).Width - 0.25
			one.Release()
			p := TextEngine{}.Prepare(&tc.text)
			defer p.Release()
			size := p.Measure(width)
			l := p.Layout(driver.Size{Width: width, Height: size.Height}).(*Layout)
			defer l.Release()
			lines := l.TextLines()
			last := lines[len(lines)-1].Bounds
			if bottom := last.Origin.Y + last.Size.Height; bottom < size.Height-1 {
				t.Errorf("measures %v at width %v, draws %d lines ending at %v", size, width, len(lines), bottom)
			}
			if size.Width > width {
				t.Errorf("measures %v wide at width %v", size.Width, width)
			}
		})
	}
}

// TestWrapSlackDoesNotShiftAlignment checks that wrapSlack preserves line
// wrapping without shifting centered or end-aligned text and inline
// attachments right by 0.25pt / 0.5pt.
func TestWrapSlackDoesNotShiftAlignment(t *testing.T) {
	t.Run("centered-attachment", func(t *testing.T) {
		const boxW, attW, attH driver.Points = 720, 556, 352
		at := &driver.AttributedText{
			Text: string(driver.AttachmentRune),
			Style: driver.TextStyle{
				Font:  driver.Font{Size: 16},
				Color: driver.RGB(0),
				Align: driver.TextAlignCenter,
			},
			Attachments: []driver.TextAttachment{{
				Offset: 0,
				Size:   driver.Size{Width: attW, Height: attH},
			}},
		}
		p := TextEngine{}.Prepare(at)
		defer p.Release()
		size := p.Measure(boxW)
		l := p.Layout(driver.Size{Width: boxW, Height: size.Height}).(*Layout)
		defer l.Release()

		wantX := (boxW - attW) / 2 // 82.0pt, not 82.25pt
		attBox, ok := l.Attachment(0)
		if !ok {
			t.Fatal("attachment not placed")
		}
		if math.Abs(float64(attBox.Origin.X-wantX)) > 1e-3 {
			t.Errorf("Attachment(0).Origin.X = %v, want %v", attBox.Origin.X, wantX)
		}
		lines := l.TextLines()
		if len(lines) != 1 || math.Abs(float64(lines[0].Bounds.Origin.X-wantX)) > 1e-3 {
			t.Errorf("TextLines()[0].Bounds.Origin.X = %+v, want %v", lines, wantX)
		}
		if rects := l.RangeRects(0, 1, nil); len(rects) != 1 || math.Abs(float64(rects[0].Origin.X-wantX)) > 1e-3 {
			t.Errorf("RangeRects(0, 1) = %+v, want Origin.X=%v", rects, wantX)
		}
	})

	t.Run("aligned-text-oneLine-and-frame", func(t *testing.T) {
		defer func() { oneLineFast = true }()
		const boxW driver.Points = 300
		cases := []struct {
			name  string
			align driver.TextAlign
			rtl   bool
			flush float64
		}{
			{"start-ltr", driver.TextAlignStart, false, 0},
			{"center-ltr", driver.TextAlignCenter, false, 0.5},
			{"center-rtl", driver.TextAlignCenter, true, 0.5},
			{"end-ltr", driver.TextAlignEnd, false, 1},
			{"start-rtl", driver.TextAlignStart, true, 1},
			{"end-rtl", driver.TextAlignEnd, true, 0},
		}
		for _, tc := range cases {
			for _, fast := range []bool{false, true} {
				oneLineFast = fast
				at := &driver.AttributedText{
					Text: "Formula 123",
					Style: driver.TextStyle{
						Font:  driver.Font{Size: 16},
						Color: driver.RGB(0),
						Align: tc.align,
						RTL:   tc.rtl,
					},
				}
				p := TextEngine{}.Prepare(at)
				size := p.Measure(boxW)
				l := p.Layout(driver.Size{Width: boxW, Height: size.Height}).(*Layout)
				lines := l.TextLines()
				if len(lines) != 1 {
					l.Release()
					p.Release()
					t.Fatalf("%s fast=%v: got %d lines, want 1", tc.name, fast, len(lines))
				}
				wantX := tc.flush * (float64(boxW) - float64(lines[0].Bounds.Size.Width))
				if math.Abs(float64(lines[0].Bounds.Origin.X)-wantX) > 1e-2 {
					t.Errorf("%s fast=%v: origin.X = %v, want %v (line width %v in box %v)", tc.name, fast, lines[0].Bounds.Origin.X, wantX, lines[0].Bounds.Size.Width, boxW)
				}
				l.Release()
				p.Release()
			}
		}
	})

	t.Run("maxlines-aligned-consistently", func(t *testing.T) {
		const boxW driver.Points = 140
		for _, mode := range []driver.EllipsizeMode{driver.EllipsizeTail, driver.EllipsizeClip} {
			at := &driver.AttributedText{
				Text:      "Short\nEarth Science Weekly Magazine",
				MaxLines:  2,
				Ellipsize: mode,
				Style: driver.TextStyle{
					Font:  driver.Font{Size: 13},
					Color: driver.RGB(0),
					Align: driver.TextAlignCenter,
				},
			}
			p := TextEngine{}.Prepare(at)
			size := p.Measure(boxW)
			l := p.Layout(driver.Size{Width: boxW, Height: size.Height}).(*Layout)
			lines := l.TextLines()
			if len(lines) != 2 {
				l.Release()
				p.Release()
				t.Fatalf("mode=%v: got %d lines, want 2", mode, len(lines))
			}
			want0 := 0.5 * (float64(boxW) - float64(lines[0].Bounds.Size.Width))
			if math.Abs(float64(lines[0].Bounds.Origin.X)-want0) > 1e-2 {
				t.Errorf("mode=%v line 0 origin.X = %v, want %v", mode, lines[0].Bounds.Origin.X, want0)
			}
			l.Release()
			p.Release()
		}
	})

	t.Run("low-lines-tall-frame", func(t *testing.T) {
		const boxW driver.Points = 200
		for _, tc := range []struct {
			name  string
			align driver.TextAlign
			flush float64
		}{
			{"center", driver.TextAlignCenter, 0.5},
			{"end", driver.TextAlignEnd, 1},
		} {
			at := &driver.AttributedText{
				Text: "bg\nbg",
				Style: driver.TextStyle{
					Font:       driver.Font{Size: 24},
					LineHeight: 14,
					Color:      driver.RGB(0),
					Align:      tc.align,
				},
			}
			p := TextEngine{}.Prepare(at)
			size := p.Measure(boxW)
			l := p.Layout(driver.Size{Width: boxW, Height: size.Height}).(*Layout)
			lines := l.TextLines()
			if len(lines) != 2 {
				l.Release()
				p.Release()
				t.Fatalf("%s: got %d lines, want 2", tc.name, len(lines))
			}
			for i, line := range lines {
				wantX := tc.flush * (float64(boxW) - float64(line.Bounds.Size.Width))
				if math.Abs(float64(line.Bounds.Origin.X)-wantX) > 1e-2 {
					t.Errorf("%s line %d origin.X = %v, want %v (line width %v in box %v)", tc.name, i, line.Bounds.Origin.X, wantX, line.Bounds.Size.Width, boxW)
				}
			}
			l.Release()
			p.Release()
		}
	})

	t.Run("centered-wrap-preserved-within-slack", func(t *testing.T) {
		at := &driver.AttributedText{
			Text: "Earth Science Weekly",
			Style: driver.TextStyle{
				Font:  driver.Font{Size: 13},
				Color: driver.RGB(0),
				Align: driver.TextAlignCenter,
			},
		}
		p := TextEngine{}.Prepare(at)
		defer p.Release()
		width := p.Measure(driver.Auto).Width - 0.25
		size := p.Measure(width)
		l := p.Layout(driver.Size{Width: width, Height: size.Height}).(*Layout)
		defer l.Release()
		if lines := l.TextLines(); len(lines) != 1 {
			t.Errorf("centered text within wrapSlack wrapped to %d lines, want 1", len(lines))
		}
	})
}

// TestEmptyLineAfterHangingPunctuation lays out a paragraph whose last character, a CJK full stop, CoreText hangs past the frame's edge, then an empty line: the framesetter takes both breaks into the hanging line unless the empty line holds a character. Below the width the whole text measures, CoreText may wrap the paragraph's end instead of hanging it, as macOS 26.7.1 on x86_64 does. At the paragraph's own width and at the widths around it, the empty line stays a line of its own that the caret reaches, and spans and selections across it keep the text's offsets.
func TestEmptyLineAfterHangingPunctuation(t *testing.T) {
	const first = "今天天气很好，我们在公园里散步，还顺路去街角书店买了几本新书。"
	const second = "晚上回家以后泡了一壶热茶，坐在窗边慢慢翻看。"
	style := driver.TextStyle{Font: driver.Font{Size: 14.5}, LineHeight: 23.2, Color: driver.RGB(0)}
	p := TextEngine{}.Prepare(&driver.AttributedText{Text: first, Style: style})
	fits := p.Measure(driver.Auto).Width
	p.Release()
	units := len(utf16.Encode([]rune(first)))
	for _, sep := range []string{"\n", "\r\n", "\u2029"} {
		sepUnits := len(utf16.Encode([]rune(sep)))
		text := first + sep + sep + second
		p := TextEngine{}.Prepare(&driver.AttributedText{Text: text, Style: style})
		own := p.Measure(driver.Auto).Width
		p.Release()
		for _, extra := range []driver.Points{0, 0.5, 3, 7, 20} {
			p := TextEngine{}.Prepare(&driver.AttributedText{Text: text, Style: style})
			size := p.Measure(fits + extra)
			// A box sized to its content gets no wider than the width it had.
			l := p.Layout(driver.Size{Width: min(size.Width, fits+extra), Height: size.Height}).(*Layout)
			lines := l.TextLines()
			blank := -1
			for i, line := range lines {
				if text[line.Start:line.End] == sep {
					blank = i
				}
			}
			name := fmt.Sprintf("%q at %v+%v points", sep, fits, extra)
			after := len(first) + len(sep) // where the empty line starts
			wraps := blank == 2 && fits+extra < own
			if blank != 1 && !wraps || lines[blank].Start != after || len(lines) != blank+2 || lines[blank+1].Start != after+len(sep) || lines[blank+1].End != len(text) {
				t.Errorf("%s: lines %+v of %d bytes, want the empty line between the paragraphs and the text to its end", name, lines, len(text))
			} else if want := driver.Points(23.2 * float64(len(lines))); size.Height < want-1 {
				t.Errorf("%s: %d lines measure %v points tall, want %v", name, len(lines), size.Height, want)
			} else {
				b := lines[blank].Bounds
				// The empty line's break is at the text's UTF-16 offset past the paragraph and its break.
				if c := l.HitTest(driver.Point{X: b.Origin.X + 40, Y: b.Origin.Y + b.Size.Height/2}); c.Offset != units+sepUnits {
					t.Errorf("%s: a press on the empty line puts the caret at %+v, want offset %d", name, c, units+sepUnits)
				}
				// A selection crossing the empty line covers it and the lines beside it with the text's UTF-16 offsets.
				rects := l.RangeRects(units-1, units+2*sepUnits+1, nil)
				if len(rects) < 3 || rects[len(rects)-1].Origin.Y < lines[blank+1].Bounds.Origin.Y-1 || rects[len(rects)-1].Size.Width <= 0 {
					t.Errorf("%s: selection across the empty line gave rects %+v, want rects covering line %d at y=%v", name, rects, blank+1, lines[blank+1].Bounds.Origin.Y)
				}
			}
			l.Release()
			p.Release()
		}
	}
	// A span crossing the empty line maps its byte offsets past the pad onto the second paragraph.
	text := first + "\n\n" + second
	p = TextEngine{}.Prepare(&driver.AttributedText{
		Text:  text,
		Style: style,
		Spans: []driver.TextSpan{{
			Start:      len(first) - len("。"),
			End:        len(first) + 2 + len("晚"),
			Style:      style,
			Background: driver.TextBackground{Color: driver.RGB(0xeeeeee)},
		}},
	})
	size := p.Measure(fits)
	l := p.Layout(driver.Size{Width: min(size.Width, fits), Height: size.Height}).(*Layout)
	lines := l.TextLines()
	var onSecond bool
	for _, u := range l.under {
		if len(lines) >= 3 && u.rect.Origin.Y >= float64(lines[len(lines)-1].Bounds.Origin.Y)-1 && u.rect.Size.Width > 0 {
			onSecond = true
		}
	}
	if !onSecond {
		t.Errorf("span across the empty line placed no background on the second paragraph (lines=%d, under=%+v)", len(lines), l.under)
	}
	l.Release()
	p.Release()
}

func TestEllipsisStyle(t *testing.T) {
	const lead, body, end = "Tag ", "a long description with more words than fit", " End"
	base := driver.TextStyle{Font: driver.Font{Size: 16}, Color: driver.RGB(0)}
	label := driver.TextStyle{Font: driver.Font{Size: 16, Weight: 700}, Color: driver.RGB(0xff0000)}
	detail := driver.TextStyle{Font: driver.Font{Size: 16, Weight: 400}, Color: driver.RGB(0x777777)}
	for _, tc := range []struct {
		name   string
		mode   driver.EllipsizeMode
		hidden bool
		want   driver.TextStyle
	}{
		{"tail", driver.EllipsizeTail, false, detail},
		{"middle", driver.EllipsizeMiddle, false, detail},
		{"head", driver.EllipsizeHead, false, label},
		{"hidden", driver.EllipsizeTail, true, base},
	} {
		t.Run(tc.name, func(t *testing.T) {
			at := &driver.AttributedText{
				Text: lead + body + end, Style: base, MaxLines: 1, Ellipsize: tc.mode,
				Spans: []driver.TextSpan{
					{End: len(lead), Style: label},
					{Start: len(lead), End: len(lead + body), Style: detail, Hidden: tc.hidden},
					{Start: len(lead + body), End: len(lead + body + end), Style: label},
				},
			}
			img, l := render(t, at, driver.Size{Width: 160, Height: 28})
			if l.truncated == 0 {
				t.Fatal("missing truncated line")
			}
			ensureAtlas()
			want := spanAttributes(tc.want)
			defer Release(want)
			runs := ctLineGetGlyphRuns(l.truncated)
			for i := range cfArrayGetCount(runs) {
				run := cfArrayGetValueAtIndex(runs, i)
				attrs := ctRunGetAttributes(run)
				if cfDictionaryGetValue(attrs, attrTruncToken) == 0 {
					continue
				}
				if !cfEqual(cfDictionaryGetValue(attrs, attrColor), cfDictionaryGetValue(want, attrColor)) {
					t.Errorf("ellipsis color does not match %v", tc.want.Color)
				}
				if !cfEqual(cfDictionaryGetValue(attrs, attrFont), cfDictionaryGetValue(want, attrFont)) {
					t.Errorf("ellipsis font does not match weight %v", tc.want.Font.Weight)
				}
				if tc.mode == driver.EllipsizeTail {
					if dark, red := inked(img, image.Rect(120, 0, 160, 28)); dark == 0 || red != 0 {
						t.Errorf("tail has %d inked pixels, %d red, want visible ink without the label's red", dark, red)
					}
				}
				return
			}
			t.Fatal("missing ellipsis")
		})
	}
}

func TestTruncatedLineDecorations(t *testing.T) {
	red := driver.RGB(0xff0000)
	black := driver.RGB(0x000000)
	base := driver.TextStyle{Font: driver.Font{Size: 11.5}, Color: black}
	text := "…Issue 查看](https://git.example.org/nice/workspace/src"
	niceAt := strings.Index(text, "nice")
	niceEnd := niceAt + len("nice")

	// Measure where "nice" starts on the untruncated single line so we can verify
	// that tail truncation never flips a straddling span back onto [0, x0].
	full := TextEngine{}.Prepare(&driver.AttributedText{Text: text, Style: base})
	fullLayout := full.Layout(full.Measure(driver.Auto)).(*Layout)
	niceStartCaret, ok := fullLayout.CaretRect(driver.Caret{Offset: len(utf16.Encode([]rune(text[:niceAt])))})
	if !ok {
		t.Fatal("failed to locate 'nice' on untruncated line")
	}
	niceEndCaret, ok := fullLayout.CaretRect(driver.Caret{Offset: len(utf16.Encode([]rune(text[:niceEnd])))})
	if !ok {
		t.Fatal("failed to locate end of 'nice' on untruncated line")
	}
	niceX0 := float64(niceStartCaret.Origin.X)
	niceX1 := float64(niceEndCaret.Origin.X)
	fullLayout.Release()
	full.Release()

	t.Run("tail straddling span highlights only kept prefix", func(t *testing.T) {
		// Pick a width that keeps "ni" and drops "ce…" right inside "nice".
		w := driver.Points(niceX0 + 20)
		at := &driver.AttributedText{
			Text: text, Style: base, MaxLines: 1, Ellipsize: driver.EllipsizeTail,
			Spans: []driver.TextSpan{{
				Start: niceAt, End: niceEnd,
				Style:      base,
				Background: driver.TextBackground{Color: red},
			}},
		}
		img, l := render(t, at, driver.Size{Width: w, Height: 20})
		if len(l.under) != 1 {
			t.Fatalf("got %d background boxes %+v, want 1", len(l.under), l.under)
		}
		box := l.under[0].rect
		if box.Origin.X < niceX0-1 || box.Origin.X > niceX0+1 {
			t.Fatalf("straddling background starts at x=%.2f (width=%.2f), want ~%.2f (must not flip to x=0)", box.Origin.X, box.Size.Width, niceX0)
		}
		if box.Size.Width <= 0 || box.Origin.X+box.Size.Width >= float64(w) {
			t.Fatalf("straddling background width=%.2f at x=%.2f exceeds line width %v", box.Size.Width, box.Origin.X, w)
		}
		if _, r := inked(img, image.Rect(0, 0, int(niceX0)-2, 20)); r != 0 {
			t.Errorf("prefix before 'nice' painted %d red pixels, want 0", r)
		}
		if _, r := inked(img, image.Rect(int(box.Origin.X), 0, int(box.Origin.X+box.Size.Width), 20)); r < 10 {
			t.Errorf("visible prefix of 'nice' painted only %d red pixels", r)
		}
	})

	t.Run("tail span ending at cutoff keeps its own box", func(t *testing.T) {
		// Keep all of "nice" while truncating the suffix immediately after it.
		w := driver.Points(niceX1 + 12)
		at := &driver.AttributedText{
			Text: text, Style: base, MaxLines: 1, Ellipsize: driver.EllipsizeTail,
			Spans: []driver.TextSpan{{
				Start: niceAt, End: niceEnd,
				Style:      base,
				Background: driver.TextBackground{Color: red},
			}},
		}
		img, l := render(t, at, driver.Size{Width: w, Height: 20})
		if len(l.under) != 1 {
			t.Fatalf("got %d background boxes %+v, want 1", len(l.under), l.under)
		}
		box := l.under[0].rect
		if box.Origin.X < niceX0-1 || box.Size.Width < (niceX1-niceX0)-2 {
			t.Fatalf("box = %+v, want [%.2f, %.2f]", box, niceX0, niceX1)
		}
		if _, r := inked(img, image.Rect(0, 0, int(niceX0)-2, 20)); r != 0 {
			t.Errorf("prefix before 'nice' painted %d red pixels, want 0", r)
		}
	})

	t.Run("tail span completely truncated draws nothing", func(t *testing.T) {
		w := driver.Points(niceX0 - 25)
		strike := base
		strike.Decoration = driver.TextDecorationLineThrough
		strike.DecorationColor = red
		at := &driver.AttributedText{
			Text: text, Style: base, MaxLines: 1, Ellipsize: driver.EllipsizeTail,
			Spans: []driver.TextSpan{{
				Start: niceAt, End: niceEnd,
				Style:      strike,
				Background: driver.TextBackground{Color: red},
			}},
		}
		img, l := render(t, at, driver.Size{Width: w, Height: 20})
		if len(l.under) != 0 || len(l.over) != 0 {
			t.Fatalf("fully truncated span produced under=%+v over=%+v, want none", l.under, l.over)
		}
		if _, r := inked(img, img.Rect); r != 0 {
			t.Errorf("fully truncated span painted %d red pixels, want 0", r)
		}
	})

	t.Run("head truncation skips omitted prefix and ellipsis", func(t *testing.T) {
		// Span completely inside omitted head must draw nothing.
		atDropped := &driver.AttributedText{
			Text: text, Style: base, MaxLines: 1, Ellipsize: driver.EllipsizeHead,
			Spans: []driver.TextSpan{{
				Start: 0, End: len("…Issue"),
				Style:      base,
				Background: driver.TextBackground{Color: red},
			}},
		}
		img, l := render(t, atDropped, driver.Size{Width: 140, Height: 20})
		if len(l.under) != 0 {
			t.Fatalf("omitted head span produced under=%+v, want none", l.under)
		}
		if _, r := inked(img, img.Rect); r != 0 {
			t.Errorf("omitted head span painted %d red pixels, want 0", r)
		}
		// Span straddling the head cutoff must paint only to the right of the ellipsis token.
		atStraddle := &driver.AttributedText{
			Text: text, Style: base, MaxLines: 1, Ellipsize: driver.EllipsizeHead,
			Spans: []driver.TextSpan{{
				Start: 0, End: niceEnd,
				Style:      base,
				Background: driver.TextBackground{Color: red},
			}},
		}
		_, ls := render(t, atStraddle, driver.Size{Width: 155, Height: 20})
		if len(ls.under) != 1 || ls.under[0].rect.Origin.X < 4 || ls.under[0].rect.Size.Width <= 0 {
			t.Fatalf("head-straddling span under=%+v, want one box starting after the ellipsis", ls.under)
		}
	})

	t.Run("middle truncation splits straddling span around ellipsis and drops omitted middle", func(t *testing.T) {
		atOmitted := &driver.AttributedText{
			Text: text, Style: base, MaxLines: 1, Ellipsize: driver.EllipsizeMiddle,
			Spans: []driver.TextSpan{{
				Start: niceAt, End: niceEnd,
				Style:      base,
				Background: driver.TextBackground{Color: red},
			}},
		}
		img, lo := render(t, atOmitted, driver.Size{Width: 155, Height: 20})
		if len(lo.under) != 0 {
			t.Fatalf("omitted middle span produced under=%+v, want none", lo.under)
		}
		if _, r := inked(img, img.Rect); r != 0 {
			t.Errorf("omitted middle span painted %d red pixels, want 0", r)
		}
		atAcross := &driver.AttributedText{
			Text: text, Style: base, MaxLines: 1, Ellipsize: driver.EllipsizeMiddle,
			Spans: []driver.TextSpan{{
				Start: len("…"), End: len(text),
				Style:      base,
				Background: driver.TextBackground{Color: red},
			}},
		}
		_, la := render(t, atAcross, driver.Size{Width: 155, Height: 20})
		if len(la.under) != 2 {
			t.Fatalf("span spanning middle ellipsis produced %d boxes %+v, want 2 (left and right of ellipsis)", len(la.under), la.under)
		}
		gap := la.under[1].rect.Origin.X - (la.under[0].rect.Origin.X + la.under[0].rect.Size.Width)
		if gap < 4 {
			t.Fatalf("middle ellipsis gap=%.2f between %+v and %+v, want unhighlighted ellipsis gap", gap, la.under[0].rect, la.under[1].rect)
		}
	})

	t.Run("clip mode clamps background to clip width", func(t *testing.T) {
		w := driver.Points(niceX0 + 8)
		at := &driver.AttributedText{
			Text: text, Style: base, MaxLines: 1, Ellipsize: driver.EllipsizeClip,
			Spans: []driver.TextSpan{{
				Start: niceAt, End: niceEnd,
				Style:      base,
				Background: driver.TextBackground{Color: red},
			}},
		}
		_, lc := render(t, at, driver.Size{Width: w, Height: 20})
		if len(lc.under) != 1 {
			t.Fatalf("clipped span produced %d boxes %+v, want 1", len(lc.under), lc.under)
		}
		if right := lc.under[0].rect.Origin.X + lc.under[0].rect.Size.Width; right > float64(w)+0.01 {
			t.Fatalf("clipped box right=%.2f exceeds clip width %v", right, w)
		}
	})

	t.Run("multiline truncated last line keeps non-zero base offset", func(t *testing.T) {
		twoLine := "First line\n" + text
		secondNice := strings.Index(twoLine, "nice")
		w := driver.Points(niceX0 + 20)
		at := &driver.AttributedText{
			Text: twoLine, Style: base, MaxLines: 2, Ellipsize: driver.EllipsizeTail,
			Spans: []driver.TextSpan{{
				Start: secondNice, End: secondNice + len("nice"),
				Style:      base,
				Background: driver.TextBackground{Color: red},
			}},
		}
		_, l2 := render(t, at, driver.Size{Width: w, Height: 40})
		if len(l2.under) != 1 || l2.under[0].rect.Origin.X < niceX0-1 {
			t.Fatalf("second-line straddling span produced under=%+v, want x>=%.2f", l2.under, niceX0-1)
		}
	})
}

func TestDrawDirectMatchesDrawTopDown(t *testing.T) {
	cases := []struct {
		name   string
		text   string
		align  driver.TextAlign
		viewW  float64
		viewH  float64
		layerH float64
		ox, oy float64
	}{
		{"left-exact", "Row 42", driver.TextAlignStart, 120, 20, 20, 0, 0},
		{"right-halfpoint", "+12.34%", driver.TextAlignEnd, 80, 15.5, 16, 0, 0},
		{"center-offset", "Streaming · tick 7", driver.TextAlignCenter, 220, 22.5, 26, -2, -1},
		{"cjk-singleline", "你好 · 世界", driver.TextAlignStart, 160, 20, 20, 0, 0},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			at := &driver.AttributedText{
				Text: tc.text,
				Style: driver.TextStyle{
					Font:  driver.Font{Size: 13},
					Color: driver.RGB(0x111111),
					Align: tc.align,
				},
			}
			prep := TextEngine{}.Prepare(at)
			defer prep.Release()
			l := prep.Layout(driver.Size{Width: driver.Points(tc.viewW), Height: driver.Points(tc.viewH)}).(*Layout)
			defer l.Release()

			initCGBitmap()
			pw, ph := int(tc.viewW-tc.ox)+4, int(tc.layerH)
			box := Rect(0, 0, tc.viewW, tc.viewH)
			render := func(direct bool) []byte {
				img := image.NewRGBA(image.Rect(0, 0, pw, ph))
				ctx := cgBitmapCtxNew(unsafe.Pointer(&img.Pix[0]), uintptr(pw), uintptr(ph), 8, uintptr(img.Stride), cgDeviceRGBSpace, 1)
				if ctx == 0 {
					t.Fatal("CGBitmapContextCreate failed")
				}
				defer Release(ctx)
				if direct {
					if !l.DrawDirect(ctx, tc.layerH, tc.ox, tc.oy, box) {
						t.Fatalf("DrawDirect returned false: oneLine=%v frame=%x str=%x shown=%d trunc=%x", prep.(*prepared).oneLine, l.frame, l.str, l.shown, l.truncated)
					}
				} else {
					DrawTopDown(ctx, tc.layerH, true, func(baseUp bool) {
						if tc.ox != 0 || tc.oy != 0 {
							TranslateCTM(ctx, -tc.ox, -tc.oy)
						}
						l.Draw(ctx, tc.viewH, box, baseUp)
					})
				}
				return img.Pix
			}
			got := render(true)
			want := render(false)
			for i := range got {
				if got[i] != want[i] {
					t.Fatalf("pixel byte %d = %d, want %d", i, got[i], want[i])
				}
			}
		})
	}
}

func TestUTF16OffsetsValidAndInvalidUTF8(t *testing.T) {
	cases := []struct {
		name        string
		text        string
		wantLaid    string
		wantToUTF16 []int
		wantToUTF8  []int
		wantPads    []int
	}{
		{
			name:        "empty",
			text:        "",
			wantLaid:    "",
			wantToUTF16: []int{0},
			wantToUTF8:  []int{0},
		},
		{
			name:        "ascii",
			text:        "abc",
			wantLaid:    "abc",
			wantToUTF16: []int{0, 1, 2, 3},
			wantToUTF8:  []int{0, 1, 2, 3},
		},
		{
			name:        "cjk",
			text:        "测试",
			wantLaid:    "测试",
			wantToUTF16: []int{0, 0, 0, 1, 1, 1, 2},
			wantToUTF8:  []int{0, 3, 6},
		},
		{
			name:        "surrogate pair emoji",
			text:        "a😀b",
			wantLaid:    "a😀b",
			wantToUTF16: []int{0, 1, 1, 1, 1, 3, 4},
			wantToUTF8:  []int{0, 1, 1, 5, 6},
		},
		{
			name:        "valid replacement rune",
			text:        "\xef\xbf\xbd",
			wantLaid:    "\uFFFD",
			wantToUTF16: []int{0, 0, 0, 1},
			wantToUTF8:  []int{0, 3},
		},
		{
			name:        "empty line",
			text:        "a\n\nb",
			wantLaid:    "a\n\u200b\nb",
			wantToUTF16: []int{0, 1, 3, 4, 5},
			wantToUTF8:  []int{0, 1, 2, 2, 3, 4},
			wantPads:    []int{2},
		},
		{
			name:        "single trailing invalid byte",
			text:        "\xe4",
			wantLaid:    "\uFFFD",
			wantToUTF16: []int{0, 1},
			wantToUTF8:  []int{0, 1},
		},
		{
			name:        "two trailing invalid bytes",
			text:        "\xe4\xb8",
			wantLaid:    "\uFFFD\uFFFD",
			wantToUTF16: []int{0, 1, 2},
			wantToUTF8:  []int{0, 1, 2},
		},
		{
			name:        "truncated cjk",
			text:        "测试"[:4],
			wantLaid:    "测\uFFFD",
			wantToUTF16: []int{0, 0, 0, 1, 2},
			wantToUTF8:  []int{0, 3, 4},
		},
		{
			name:        "truncated 4-byte emoji",
			text:        "😀"[:3],
			wantLaid:    "\uFFFD\uFFFD\uFFFD",
			wantToUTF16: []int{0, 1, 2, 3},
			wantToUTF8:  []int{0, 1, 2, 3},
		},
		{
			name:        "lone continuation byte in middle",
			text:        "a\x80b",
			wantLaid:    "a\uFFFDb",
			wantToUTF16: []int{0, 1, 2, 3},
			wantToUTF8:  []int{0, 1, 2, 3},
		},
		{
			name:        "overlong encoding",
			text:        "\xc0\xaf",
			wantLaid:    "\uFFFD\uFFFD",
			wantToUTF16: []int{0, 1, 2},
			wantToUTF8:  []int{0, 1, 2},
		},
		{
			name:        "surrogate half in utf8",
			text:        "\xed\xa0\x80",
			wantLaid:    "\uFFFD\uFFFD\uFFFD",
			wantToUTF16: []int{0, 1, 2, 3},
			wantToUTF8:  []int{0, 1, 2, 3},
		},
		{
			name:        "empty line before trailing invalid byte",
			text:        "\n\n\xe4",
			wantLaid:    "\n\u200b\n\uFFFD",
			wantToUTF16: []int{0, 2, 3, 4},
			wantToUTF8:  []int{0, 1, 1, 2, 3},
			wantPads:    []int{1},
		},
		{
			name:        "invalid byte before empty line",
			text:        "\xe4\n\n",
			wantLaid:    "\uFFFD\n\u200b\n",
			wantToUTF16: []int{0, 1, 3, 4},
			wantToUTF8:  []int{0, 1, 2, 2, 3},
			wantPads:    []int{2},
		},
	}

	style := driver.TextStyle{Font: driver.Font{Size: 14}, Color: driver.RGB(0)}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			laid, toUTF16, toUTF8, pads := utf16Offsets(tc.text)
			if !utf8.ValidString(laid) {
				t.Fatalf("laid %q is not valid UTF-8", laid)
			}
			if laid != tc.wantLaid {
				t.Errorf("laid = %q, want %q", laid, tc.wantLaid)
			}
			if !slices.Equal(toUTF16, tc.wantToUTF16) {
				t.Errorf("toUTF16 = %v, want %v", toUTF16, tc.wantToUTF16)
			}
			if !slices.Equal(toUTF8, tc.wantToUTF8) {
				t.Errorf("toUTF8 = %v, want %v", toUTF8, tc.wantToUTF8)
			}
			if !slices.Equal(pads, tc.wantPads) {
				t.Errorf("pads = %v, want %v", pads, tc.wantPads)
			}
			wantUnits := len(utf16.Encode([]rune(laid)))
			if got := toUTF16[len(tc.text)]; got != wantUnits {
				t.Errorf("toUTF16[end] = %d, want %d UTF-16 units", got, wantUnits)
			}
			if len(toUTF8) != wantUnits+1 || toUTF8[wantUnits] != len(tc.text) {
				t.Errorf("toUTF8 = %v (len %d), want len %d ending at %d", toUTF8, len(toUTF8), wantUnits+1, len(tc.text))
			}

			// Verify Prepare/Measure/Layout succeeds end-to-end through CoreText.
			p := TextEngine{}.Prepare(&driver.AttributedText{Text: tc.text, Style: style})
			defer p.Release()
			sz := p.Measure(driver.Auto)
			l := p.Layout(sz).(*Layout)
			defer l.Release()
		})
	}
}

// TestAntialiasedTextDrawsWithoutFontSmoothing draws a text into a context
// that smooths fonts: an antialiased text leaves out the smoothing that
// darkens the stems, so it inks less, and an antialiased span only its own
// glyphs.
func TestAntialiasedTextDrawsWithoutFontSmoothing(t *testing.T) {
	if runtime.GOOS != "darwin" {
		t.Skip("only macOS smooths fonts")
	}
	initCGBitmap()
	var allows func(ctx uintptr, allow bool)
	purego.RegisterLibFunc(&allows, load("/System/Library/Frameworks/CoreGraphics.framework/CoreGraphics"), "CGContextSetAllowsFontSmoothing")
	const w, h = 420, 40
	ink := func(text *driver.AttributedText) (left, right int) {
		t.Helper()
		img := image.NewRGBA(image.Rect(0, 0, w, h))
		for i := range img.Pix {
			img.Pix[i] = 0xff
		}
		const premultipliedLast = 1
		ctx := cgBitmapCtxNew(unsafe.Pointer(&img.Pix[0]), w, h, 8, uintptr(img.Stride), cgDeviceRGBSpace, premultipliedLast)
		defer Release(ctx)
		allows(ctx, true)
		cgContextSetShouldSmoothFonts(ctx, true)
		p := TextEngine{}.Prepare(text)
		defer p.Release()
		draw(t, ctx, img, p, driver.Size{Width: w, Height: h})
		for y := range h {
			for x := range w {
				if x < w/2 {
					left += 255 - int(img.RGBAAt(x, y).R)
				} else {
					right += 255 - int(img.RGBAAt(x, y).R)
				}
			}
		}
		return left, right
	}
	const half, gap = "Hamburgefonstiv", "                "
	style := driver.TextStyle{Font: driver.Font{Size: 20, Weight: driver.FontWeightNormal}, Color: 0x000000ff, Align: driver.TextAlignStart}
	plain := style
	plain.Antialiased = true
	l, r := ink(&driver.AttributedText{Text: half + gap + half, Style: style})
	pl, pr := ink(&driver.AttributedText{Text: half + gap + half, Style: plain})
	if pl >= l || pr >= r {
		t.Fatalf("antialiased ink %d, %d, want less than the smoothed %d, %d", pl, pr, l, r)
	}
	// A span's own: the smoothed half draws as it does alone.
	start := len(half + gap)
	ml, mr := ink(&driver.AttributedText{Text: half + gap + half, Style: style,
		Spans: []driver.TextSpan{{Start: 0, End: start, Style: style}, {Start: start, End: 2*start - 1, Style: plain}}})
	if ml != l || mr >= r {
		t.Errorf("a half antialiased text inks %d, %d, want %d and less than %d", ml, mr, l, r)
	}
}

func TestCJKToLatinSelectionAndCaretContinuity(t *testing.T) {
	cases := []struct {
		name  string
		text  string
		style driver.TextStyle
	}{
		{
			name:  "mixed CJK Latin 14.5pt default",
			text:  "测试demo样本bug",
			style: driver.TextStyle{Font: driver.Font{Size: 14.5, Weight: 400}, Color: driver.RGB(0)},
		},
		{
			name:  "mixed CJK Latin 14.5pt lh22",
			text:  "测试demo样本bug",
			style: driver.TextStyle{Font: driver.Font{Size: 14.5, Weight: 400}, LineHeight: 22, Color: driver.RGB(0)},
		},
		{
			name:  "mixed CJK Latin 14.5pt bold",
			text:  "测试demo样本bug",
			style: driver.TextStyle{Font: driver.Font{Size: 14.5, Weight: 700}, Color: driver.RGB(0)},
		},
		{
			name:  "mixed CJK Latin 24pt",
			text:  "测试demo样本bug",
			style: driver.TextStyle{Font: driver.Font{Size: 24, Weight: 400}, Color: driver.RGB(0)},
		},
		{
			name:  "mixed CJK Latin zh-Hans",
			text:  "测试demo样本bug",
			style: driver.TextStyle{Font: driver.Font{Size: 14.5, Weight: 400, Language: "zh-Hans"}, Color: driver.RGB(0)},
		},
		{
			name:  "mixed Japanese Latin ja",
			text:  "テストdemoサンプルbug",
			style: driver.TextStyle{Font: driver.Font{Size: 14.5, Weight: 400, Language: "ja"}, Color: driver.RGB(0)},
		},
		{
			name:  "CJK digits",
			text:  "版本123测试",
			style: driver.TextStyle{Font: driver.Font{Size: 14.5, Weight: 400}, Color: driver.RGB(0)},
		},
		{
			name:  "CJK ascii punctuation",
			text:  "测试(demo)测试",
			style: driver.TextStyle{Font: driver.Font{Size: 14.5, Weight: 400}, Color: driver.RGB(0)},
		},
		{
			name:  "Latin to CJK",
			text:  "demo测试",
			style: driver.TextStyle{Font: driver.Font{Size: 14.5, Weight: 400}, Color: driver.RGB(0)},
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			l, lines := caretLayoutFor(t, tc.text, tc.style)
			if len(lines) != 1 {
				t.Fatalf("got %d lines, want 1", len(lines))
			}
			units := l.utf16Units()
			rects := l.RangeRects(0, units, nil)
			if len(rects) != 1 {
				t.Fatalf("RangeRects(0, %d) returned %d rects %+v, want 1 continuous rect", units, len(rects), rects)
			}
			for off := 1; off < units; off++ {
				up, okUp := l.CaretRect(driver.Caret{Offset: off, Affinity: driver.Upstream})
				down, okDown := l.CaretRect(driver.Caret{Offset: off, Affinity: driver.Downstream})
				if !okUp || !okDown {
					t.Fatalf("offset %d: CaretRect ok=(%v, %v), want both true", off, okUp, okDown)
				}
				if diff := up.Origin.X - down.Origin.X; diff < -0.001 || diff > 0.001 {
					t.Errorf("offset %d: CaretRect(Upstream).X=%v != CaretRect(Downstream).X=%v (diff=%v)",
						off, up.Origin.X, down.Origin.X, diff)
				}
				left := l.RangeRects(0, off, nil)
				right := l.RangeRects(off, units, nil)
				if len(left) != 1 || len(right) != 1 {
					t.Fatalf("offset %d: split ranges gave left=%+v right=%+v, want 1 rect each", off, left, right)
				}
				leftEnd := left[0].Origin.X + left[0].Size.Width
				if gap := right[0].Origin.X - leftEnd; gap < -0.001 || gap > 0.001 {
					t.Errorf("offset %d: gap %v between [0,%d) end %v and [%d,%d) start %v",
						off, gap, off, leftEnd, off, units, right[0].Origin.X)
				}
			}
		})
	}

	t.Run("BiDi CJK and Hebrew preserves split and full merge", func(t *testing.T) {
		style := driver.TextStyle{Font: driver.Font{Size: 14.5, Weight: 400}, Color: driver.RGB(0)}
		l, _ := caretLayoutFor(t, "测试אבגdemo", style)
		units := l.utf16Units()
		if got := l.RangeRects(0, units, nil); len(got) != 1 {
			t.Fatalf("full BiDi range = %+v, want 1 continuous rect", got)
		}
		// Selecting through the first Hebrew character leaves the remaining
		// Hebrew characters visually between "测试" and that character, so
		// RangeRects must stay split into 2 boxes.
		if got := l.RangeRects(0, 3, nil); len(got) != 2 {
			t.Fatalf("partial BiDi range [0,3) = %+v, want 2 boxes", got)
		}
	})

	t.Run("ellipsized CJK to Latin keeps continuous highlight and background without bridging middle ellipsis", func(t *testing.T) {
		style := driver.TextStyle{Font: driver.Font{Size: 14.5, Weight: 400}, Color: driver.RGB(0)}
		red := driver.RGB(0xff0000)
		text := "测试demo样本bug"
		pFull := TextEngine{}.Prepare(&driver.AttributedText{Text: text, Style: style})
		fullW := pFull.Measure(driver.Auto).Width
		pFull.Release()

		// Tail truncation keeping "测试demo…": selection and span background stay 1 box.
		atTail := &driver.AttributedText{
			Text: text, Style: style, MaxLines: 1, Ellipsize: driver.EllipsizeTail,
			Spans: []driver.TextSpan{{
				Start: 0, End: len(text), Style: style,
				Background: driver.TextBackground{Color: red},
			}},
		}
		_, lt := render(t, atTail, driver.Size{Width: fullW * 0.72, Height: 24})
		if rects := lt.RangeRects(0, lt.utf16Units(), nil); len(rects) != 1 {
			t.Fatalf("tail-ellipsized CJK+Latin RangeRects = %+v, want 1 continuous box", rects)
		}
		if len(lt.under) != 1 {
			t.Fatalf("tail-ellipsized CJK+Latin background boxes = %+v, want 1 continuous box", lt.under)
		}
		up, _ := lt.CaretRect(driver.Caret{Offset: 2, Affinity: driver.Upstream})
		down, _ := lt.CaretRect(driver.Caret{Offset: 2, Affinity: driver.Downstream})
		if diff := up.Origin.X - down.Origin.X; diff < -0.001 || diff > 0.001 {
			t.Errorf("tail-ellipsized offset 2: Upstream.X=%v != Downstream.X=%v", up.Origin.X, down.Origin.X)
		}

		// Middle truncation leaves an ellipsis between prefix and suffix:
		// individual clusters before and after the ellipsis must not stretch across it.
		atMid := &driver.AttributedText{
			Text: text, Style: style, MaxLines: 1, Ellipsize: driver.EllipsizeMiddle,
			Spans: []driver.TextSpan{{
				Start: 0, End: len(text), Style: style,
				Background: driver.TextBackground{Color: red},
			}},
		}
		_, lm := render(t, atMid, driver.Size{Width: fullW * 0.6, Height: 24})
		if len(lm.under) != 2 {
			t.Fatalf("middle-ellipsized background boxes = %+v, want 2 around ellipsis", lm.under)
		}
		lines := lm.caretLines()
		if len(lines) != 1 || len(lines[0].Clusters) < 2 {
			t.Fatalf("middle-ellipsized caret lines = %+v, want 1 line with kept prefix and suffix", lines)
		}
		foundGap := false
		for k := 1; k < len(lines[0].Clusters); k++ {
			prev, cur := lines[0].Clusters[k-1], lines[0].Clusters[k]
			if cur.Start > prev.End {
				foundGap = true
				if cur.Left-prev.Right < 4 {
					t.Errorf("middle ellipsis gap between clusters %+v and %+v collapsed to %v", prev, cur, cur.Left-prev.Right)
				}
			}
		}
		if !foundGap {
			t.Fatalf("middle-ellipsized clusters %+v missing omitted offset range", lines[0].Clusters)
		}
	})
}

func TestCloseInterRunGap(t *testing.T) {
	// LTR consecutive runs close positive gap onto following run's leading edge.
	prev := []driver.CaretCluster{{Start: 0, End: 1, Left: 0, Right: 14.5}, {Start: 1, End: 2, Left: 14.5, Right: 29}}
	cur := []driver.CaretCluster{{Start: 2, End: 3, Left: 30.8125, Right: 39.5}}
	closeInterRunGap(prev, cfRange{Location: 0, Length: 2}, cur, cfRange{Location: 2, Length: 1})
	if cur[0].Left != 29 || prev[1].Right != 29 {
		t.Fatalf("LTR gap close: prev=%+v cur=%+v, want cur[0].Left=29", prev, cur)
	}

	// RTL consecutive runs (prev is visually left with higher offsets) close
	// positive gap onto following (visually left) run's leading (Right) edge.
	rtlPrev := []driver.CaretCluster{{Start: 2, End: 3, Left: 0, Right: 10, RTL: true}}
	rtlCur := []driver.CaretCluster{{Start: 1, End: 2, Left: 12, Right: 22, RTL: true}}
	closeInterRunGap(rtlPrev, cfRange{Location: 2, Length: 1}, rtlCur, cfRange{Location: 1, Length: 1})
	if rtlPrev[0].Right != 12 || rtlCur[0].Left != 12 {
		t.Fatalf("RTL gap close: prev=%+v cur=%+v, want rtlPrev[0].Right=12", rtlPrev, rtlCur)
	}

	// Non-consecutive runs (e.g. middle ellipsis) and direction changes stay untouched.
	gapPrev := []driver.CaretCluster{{Start: 0, End: 1, Left: 0, Right: 14.5}}
	gapCur := []driver.CaretCluster{{Start: 8, End: 9, Left: 30, Right: 39}}
	closeInterRunGap(gapPrev, cfRange{Location: 0, Length: 1}, gapCur, cfRange{Location: 8, Length: 1})
	if gapCur[0].Left != 30 {
		t.Fatalf("non-consecutive runs bridged: cur=%+v", gapCur)
	}

	bidiPrev := []driver.CaretCluster{{Start: 0, End: 2, Left: 0, Right: 29, RTL: false}}
	bidiCur := []driver.CaretCluster{{Start: 2, End: 4, Left: 31, Right: 50, RTL: true}}
	closeInterRunGap(bidiPrev, cfRange{Location: 0, Length: 2}, bidiCur, cfRange{Location: 2, Length: 2})
	if bidiCur[0].Left != 31 || bidiPrev[0].Right != 29 {
		t.Fatalf("BiDi boundary bridged: prev=%+v cur=%+v", bidiPrev, bidiCur)
	}
}

func TestPrepareBatchMatchesSequentialPrepare(t *testing.T) {
	eng := TextEngine{}
	texts := make([]*driver.AttributedText, 64)
	for i := range texts {
		texts[i] = &driver.AttributedText{
			Text: fmt.Sprintf("CoreText concurrent batch item #%02d — hello world", i),
			Style: driver.TextStyle{
				Font: driver.Font{Size: driver.Points(12 + i%5)},
			},
		}
	}
	batch := eng.PrepareBatch(texts)
	if len(batch) != len(texts) {
		t.Fatalf("PrepareBatch len = %d, want %d", len(batch), len(texts))
	}
	for i, pt := range batch {
		seq := eng.Prepare(texts[i])
		gotM := pt.Measure(200)
		wantM := seq.Measure(200)
		if gotM != wantM {
			t.Fatalf("item %d Measure(200) = %v, want %v", i, gotM, wantM)
		}
		gotL := pt.Layout(gotM)
		wantL := seq.Layout(wantM)
		if gotL == nil || wantL == nil {
			t.Fatalf("item %d Layout nil: got=%v want=%v", i, gotL, wantL)
		}
		// Verify Retained shared layout releases cleanly.
		if sl, ok := gotL.(driver.SharedTextLayout); ok {
			sl.Retain()
			sl.Release()
		}
		gotL.Release()
		wantL.Release()
		pt.Release()
		seq.Release()
	}
}
