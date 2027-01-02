//go:build windows

package windows

import (
	"bytes"
	"fmt"
	"math"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"
	"unsafe"

	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/internal/engine"
)

// drawnPicture returns the pixels of what draw draws into a picture of 320 by 240 points, white at first.
func drawnPicture(t *testing.T, w *window, draw func(p *painter)) (pix []byte) {
	t.Helper()
	g, err := devices()
	if err != nil {
		t.Skip(err)
	}
	scale := float32(w.scale)
	pw, ph := uint32(320*scale), uint32(240*scale)
	props := bitmapProperties1{format: dxgiFormatBGRA, alphaMode: d2dAlphaPremultiplied, dpiX: 96 * scale, dpiY: 96 * scale, options: d2dBitmapTarget}
	var target *comObject
	if hr := g.dc.callSize(dcCreateBitmap, pw, ph, 0, 0, uintptr(unsafe.Pointer(&props)), uintptr(unsafe.Pointer(&target))); failed(hr) {
		t.Fatal(hresultError("CreateBitmap", hr))
	}
	defer target.release()
	g.dc.call(dcSetTarget, target.ptr())
	g.dc.callF(rtSetDpi, 0b11, f32(96*scale), f32(96*scale))
	g.dc.call(rtBeginDraw)
	p := newPainter(w, g)
	p.targetWidth, p.targetHeight, p.targetAlpha = pw, ph, true
	p.setTransform(identity)
	white := colorF{1, 1, 1, 1}
	g.dc.call(rtClear, uintptr(unsafe.Pointer(&white)))
	draw(p)
	p.release()
	if hr := g.dc.call(rtEndDraw, 0, 0); failed(hr) {
		t.Fatal(hresultError("EndDraw", hr))
	}
	g.dc.call(dcSetTarget, 0)
	return bitmapPixels(g.dc, target, pw, ph, scale)
}

// fieldPicture draws in at world into a drawnPicture, cut to clip. The painter knows of the clip unless hidden, which has the editor draw all of its lines.
func fieldPicture(t *testing.T, w *window, in *textInput, world matrix, clip rectF, hidden bool) (pix []byte, took time.Duration) {
	t.Helper()
	pix = drawnPicture(t, w, func(p *painter) {
		p.pushClipRect(clip)
		pushed := p.pushed
		if hidden {
			p.pushed = nil
		}
		p.setTransform(world)
		start := time.Now()
		in.draw(p, world)
		took = time.Since(start)
		p.pushed = pushed
	})
	return pix, took
}

// drawnField starts a window with a multiline input of text, height points tall or as tall as its text, and calls fn with it on the window's thread.
func drawnField(t *testing.T, title, text string, height core.Points, fn func(w *window, in *textInput)) {
	t.Helper()
	if testing.Short() {
		t.Skip("opens a window")
	}
	if !richEditAvailable() {
		t.Skip("msftedit.dll windowless RichEdit unavailable on this architecture")
	}
	hwnd := startApp(t, title, func(*core.Scope) core.Node {
		style := core.Style{Width: core.Pt(280), FontSize: 14, Padding: core.All(6)}
		if height > 0 {
			style.Height = core.Pt(height)
		}
		return core.View{Style: core.Style{Width: core.Pt(320), Height: core.Pt(240)}, Children: []core.Node{
			core.View{Style: core.Style{Position: core.Absolute}, Children: []core.Node{
				core.Input{Multiline: true, AutoFocus: true, DefaultValue: text, Style: style},
			}},
		}}
	}, 320, 240)
	var eng *engine.Engine
	onMain(t, hwnd, func(w *window) { eng = w.engine })
	eng.Sync()
	onMain(t, hwnd, func(w *window) {
		w.applyBatches()
		for _, v := range w.views {
			if v != nil && v.field != nil && v.field.ensureRichEdit() != nil {
				fn(w, v.field)
				return
			}
		}
		t.Error("the input has no RichEdit")
	})
}

// TestEditorDrawsWhatShowsOfIt checks that a multiline input drawn only where it is visible, as in a scroll view, looks as it does with all of its lines drawn, at any scale, turned or zoomed, with a selection, a caret, underlines and its own scrolling (#6856).
func TestEditorDrawsWhatShowsOfIt(t *testing.T) {
	text := strings.Repeat("The quick brown fox, 中文 and 😀 jump\nمرحبا بالعالم ẤỆ̃Ǟ̈́̀ gjpqy\n\n", 60)
	compare := func(t *testing.T, w *window, in *textInput, what string) {
		t.Helper()
		deep := -float64(in.height) / 2
		for _, at := range []struct {
			name  string
			world matrix
			clip  rectF
		}{
			{"at the top", identity, rectF{0, 0, 320, 240}},
			{"below the top", translation(10, 200), rectF{0, 0, 320, 240}},
			{"cut above and below", translation(10, deep), rectF{20, 33, 260, 150}},
			{"between pixels", translation(10.4, deep+0.3), rectF{20, 33.5, 260, 150.5}},
			{"at the end", translation(0, 200-float64(in.height)), rectF{0, 40, 320, 240}},
			{"in a sliver", translation(0, deep), rectF{0, 100, 320, 101}},
			{"zoomed", scaling(1.7, 1.7).then(translation(-30, 1.7*deep)), rectF{0, 20, 320, 200}},
			{"turned", matrix{a: math.Cos(0.3), b: math.Sin(0.3), c: -math.Sin(0.3), d: math.Cos(0.3), e: 100 + deep*math.Sin(-0.3), f: deep * math.Cos(0.3)}, rectF{0, 20, 320, 200}},
			{"mirrored", matrix{a: 1, d: -1, f: -deep}, rectF{0, 20, 320, 200}},
			{"outside", translation(0, 400), rectF{0, 0, 320, 240}},
		} {
			want, _ := fieldPicture(t, w, in, at.world, at.clip, true)
			got, _ := fieldPicture(t, w, in, at.world, at.clip, false)
			if len(want) == 0 || !bytes.Equal(got, want) {
				t.Errorf("%s, %s: differs from all of it drawn", what, at.name)
			}
			blank := !slices.ContainsFunc(want, func(b byte) bool { return b < 128 })
			if blank != (at.name == "outside") && at.name != "in a sliver" {
				t.Errorf("%s, %s: blank is %v", what, at.name, blank)
			}
		}
	}
	fields := func(t *testing.T, height core.Points) {
		drawnField(t, fmt.Sprintf("nsgo-draws-visible-%v", height), text, height, func(w *window, in *textInput) {
			started := w.scale
			for _, scale := range []float64{1, 1.25, 1.5, 2} {
				w.scale = scale
				w.rescaleEditors()
				what := fmt.Sprintf("%v tall at scale %v", height, scale)
				in.re.setSel(0, 0)
				in.re.setVScroll(0)
				compare(t, w, in, what)
				if height > 0 {
					in.re.setVScroll(777)
					compare(t, w, in, what+", scrolled")
				}
				view := translation(10, -float64(in.height)/2)
				plain, _ := fieldPicture(t, w, in, view, rectF{0, 0, 320, 240}, false)
				in.re.selectAll()
				if height > 0 {
					in.re.setVScroll(777)
				}
				compare(t, w, in, what+", selected")
				if got, _ := fieldPicture(t, w, in, view, rectF{0, 0, 320, 240}, false); hasVisibleDesktop() && in.focused && bytes.Equal(got, plain) {
					t.Errorf("%s: the selection does not show", what)
				}
				half := len([]rune(text)) / 2
				in.re.setSel(half, half)
				focused, active, on := in.focused, in.active, in.caretOn
				in.focused, in.active, in.caretOn = true, true, true
				compare(t, w, in, what+", with a caret")
				in.focused, in.active, in.caretOn = focused, active, on
				// The text's own underline, as RichEdit draws an input method's.
				cf := in.re.cf
				cf.mask, cf.effects = 0x4, 0x4 // CFM_UNDERLINE, CFE_UNDERLINE
				in.re.sendMessage(emSetCharFormat, scfAll, uintptr(unsafe.Pointer(&cf)))
				compare(t, w, in, what+", underlined")
				cf.effects = 0
				in.re.sendMessage(emSetCharFormat, scfAll, uintptr(unsafe.Pointer(&cf)))
			}
			w.scale = started
			w.rescaleEditors()
		})
	}
	t.Run("growing", func(t *testing.T) { fields(t, 0) })
	t.Run("scrolling", func(t *testing.T) { fields(t, 150) })
}

// TestTwoStartAppMultilineInputsDrawConcurrently opens two windows with
// multiline RichEdit inputs at the same time through startApp and drives typing
// and painting on both from separate goroutines. Every startApp window shares
// testThread, as apps' windows do in Run and NewView, so both draw through the
// backend's single-threaded Direct2D device context without crashing (#6857).
func TestTwoStartAppMultilineInputsDrawConcurrently(t *testing.T) {
	if testing.Short() {
		t.Skip("opens windows")
	}
	if !richEditAvailable() {
		t.Skip("msftedit.dll windowless RichEdit unavailable on this architecture")
	}
	text := strings.Repeat("The quick brown fox, 中文 and 😀 jump.\n", 30)
	openField := func(title string, height core.Points) uintptr {
		t.Helper()
		return startApp(t, title, func(*core.Scope) core.Node {
			style := core.Style{Width: core.Pt(280), FontSize: 14, Padding: core.All(6)}
			if height > 0 {
				style.Height = core.Pt(height)
			}
			return core.View{Style: core.Style{Width: core.Pt(320), Height: core.Pt(240)}, Children: []core.Node{
				core.Input{Multiline: true, AutoFocus: true, DefaultValue: text, Style: style},
			}}
		}, 320, 240)
	}
	hwnds := []uintptr{
		openField("nsgo-concurrent-re-growing", 0),
		openField("nsgo-concurrent-re-scrolling", 160),
	}
	threads := make([]uintptr, len(hwnds))
	for i, hwnd := range hwnds {
		var eng *engine.Engine
		onMain(t, hwnd, func(w *window) {
			eng = w.engine
			threads[i], _, _ = getWindowThreadProcessID.Call(w.hwnd, 0)
		})
		eng.Sync()
		onMain(t, hwnd, func(w *window) {
			w.applyBatches()
			for _, v := range w.views {
				if v != nil && v.field != nil && v.field.ensureRichEdit() != nil {
					return
				}
			}
			t.Errorf("window %d input has no RichEdit", i)
		})
	}
	if threads[0] == 0 || threads[0] != threads[1] {
		t.Fatalf("startApp windows run on threads %v, want one shared UI thread", threads)
	}

	const iterations = 60
	deadline := time.Now().Add(4 * time.Second)
	frames := make([]int, len(hwnds))
	var wg sync.WaitGroup
	for idx, hwnd := range hwnds {
		wg.Go(func() {
			for frames[idx] < iterations && time.Now().Before(deadline) {
				ch := uint16('a' + (frames[idx] % 26))
				onMain(t, hwnd, func(w *window) {
					w.fieldChar(ch)
					w.damage.whole = true
					w.frame()
				})
				frames[idx]++
			}
		})
	}
	wg.Wait()

	for idx, hwnd := range hwnds {
		if frames[idx] < 10 {
			t.Errorf("window %d painted only %d frames", idx, frames[idx])
		}
		var gotLen int
		onMain(t, hwnd, func(w *window) {
			for _, v := range w.views {
				if v != nil && v.field != nil && v.field.re != nil {
					gotLen = len(v.field.re.getText())
				}
			}
		})
		if gotLen <= len(text) {
			t.Errorf("window %d RichEdit text length = %d, want > %d after typing", idx, gotLen, len(text))
		}
	}
}

// TestEditorDrawsACompositionInALongText checks that the underline of what an input method composes shows as it does with the whole text drawn (#6856).
func TestEditorDrawsACompositionInALongText(t *testing.T) {
	line := "one line of the text\n"
	drawnField(t, "nsgo-draws-composition", strings.Repeat(line, 200), 0, func(w *window, in *textInput) {
		service := startTSFTestService(t)
		defer service.close()
		w.focusField(in, false)
		at := 100 * len(line)
		in.re.setSel(at, at)
		view := translation(0, 100-float64(in.height)/2)
		before, _ := fieldPicture(t, w, in, view, rectF{0, 0, 320, 240}, false)
		if err := service.compose("nihao"); err != nil {
			t.Fatal(err)
		}
		want, _ := fieldPicture(t, w, in, view, rectF{0, 0, 320, 240}, true)
		got, _ := fieldPicture(t, w, in, view, rectF{0, 0, 320, 240}, false)
		if !bytes.Equal(got, want) {
			t.Error("the composition differs from all of the text drawn")
		}
		if bytes.Equal(got, before) {
			t.Error("the composition does not show")
		}
	})
}

// TestScrolledEditorDrawsUnderItsPadding checks that a multiline input shows over its top and bottom padding the lines that scrolling a little brings into its content box, and that drawing them moves nothing and asks for no redraw (#7157).
func TestScrolledEditorDrawsUnderItsPadding(t *testing.T) {
	const height, pad = 120, 6 // drawnField pads by 6
	drawnField(t, "nsgo-draws-under-padding", strings.Repeat("The quick brown fox, 中文 gjpqy\n", 60), height, func(w *window, in *textInput) {
		s := w.scale
		if s != math.Trunc(s) {
			t.Skip("compares whole pixels")
		}
		// at returns the rows from from to to of the input drawn scrolled to y, without its scroll bar.
		at := func(y float32, from, to int) []byte {
			t.Helper()
			in.setScroll(y, false)
			fieldPicture(t, w, in, identity, rectF{0, 0, 320, 240}, false)
			before, caret := in.scroll, in.re.caret
			if in.v.queued = false; before != y {
				t.Fatalf("scrolled to %v, want %v", before, y)
			}
			pix, _ := fieldPicture(t, w, in, identity, rectF{0, 0, 320, 240}, false)
			if pos, _, _ := in.re.vScrollMetrics(); pos != before || in.scroll != before || in.re.caret != caret {
				t.Errorf("drawing at %v moved the scroll offset to %v, %v or the caret from %+v to %+v", before, pos, in.scroll, caret, in.re.caret)
			}
			if in.v.queued {
				t.Errorf("drawing at %v asked for a redraw", before)
			}
			row := 4 * int(320*s)
			var rows []byte
			for line := int(float64(from) * s); line < int(float64(to)*s); line++ {
				rows = append(rows, pix[line*row:line*row+4*int(250*s)]...)
			}
			return rows
		}
		inked := 0
		for y := float32(40); y < 60; y += 3 {
			for _, strip := range []struct {
				name     string
				from, by int
			}{{"top", 0, pad}, {"bottom", height - pad, -pad}} {
				got := at(y, strip.from, strip.from+pad)
				if want := at(y-float32(strip.by), strip.from+strip.by, strip.from+strip.by+pad); !bytes.Equal(got, want) {
					t.Errorf("scrolled to %v, the %s padding differs from its lines in the content box", y, strip.name)
				}
				if slices.ContainsFunc(got, func(b byte) bool { return b < 128 }) {
					inked++
				}
			}
		}
		if inked == 0 {
			t.Error("no text shows over the padding")
		}
	})
}

// TestLongEditorDrawsAsFastAsAShortOne checks that drawing a multiline input takes time with what shows of it, not with its text: 100 kB took a tenth of a second for each frame (#6856).
func TestLongEditorDrawsAsFastAsAShortOne(t *testing.T) {
	drawnField(t, "nsgo-draws-long", strings.Repeat("The quick brown fox jumps over the lazy dog and runs along.\n", 1700), 0, func(w *window, in *textInput) {
		var times []time.Duration
		for range 7 {
			_, took := fieldPicture(t, w, in, translation(0, -float64(in.height)/2), rectF{0, 0, 320, 240}, false)
			times = append(times, took)
		}
		slices.Sort(times)
		if times[3] > 25*time.Millisecond {
			t.Errorf("drawing 240 of %v points takes %v", in.height, times[3])
		}
		t.Logf("drawing 240 of %v points takes %v", in.height, times[3])
	})
}

// TestVisibleLinesKeepToTheClip checks what of an editor is drawn: the lines a clip shows and those beside them, whole where the clip is unbounded, and nothing where it shows none.
func TestVisibleLinesKeepToTheClip(t *testing.T) {
	client := rect{0, 0, 300, 10000}
	for _, c := range []struct {
		name string
		to   matrix
		clip rectF
		want rect
	}{
		{"scrolled", translation(5, -4000), rectF{0, 0, 320, 240}, rect{0, 3970, 300, 4270}},
		{"at the top", identity, rectF{0, 0, 320, 240}, rect{0, 0, 300, 270}},
		{"at another scale", scaling(0.5, 0.5).then(translation(0, -1000)), rectF{0, 0, 320, 100}, rect{0, 1970, 300, 2230}},
		{"mirrored", matrix{a: 1, d: -1, f: 5000}, rectF{0, 0, 320, 240}, rect{0, 4730, 300, 5030}},
		{"unbounded", translation(5, -4000), infinite, client},
		{"above", translation(0, 400), rectF{0, 0, 320, 240}, rect{0, 0, 300, 0}},
		{"beside", translation(400, 0), rectF{0, 0, 320, 240}, rect{}},
		{"flattened", scaling(1, 0), rectF{0, 0, 320, 240}, rect{}},
	} {
		if got := visibleLines(client, c.to, c.clip, 30); got != c.want {
			t.Errorf("%s: %+v, want %+v", c.name, got, c.want)
		}
	}
}
