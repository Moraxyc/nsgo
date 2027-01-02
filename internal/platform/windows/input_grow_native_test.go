//go:build windows

package windows

import (
	"fmt"
	"testing"
	"time"
	"unsafe"

	"github.com/nsgo-dev/nsgo/core"
)

// growTexts are values an editor breaks elsewhere than DirectWrite does a text.
var growTexts = []string{
	"https://example.com/a/very/long/path/that/never/breaks?with=query&and=moreparameters&token=abcdefghijklmnopqrstuvwxyz0123456789",
	"The quick brown fox jumps over the lazy dog, and trailing   spaces wrap too.",
	"中文输入法的多行文本框应该随内容增长，不能隐藏任何文字。「引号」也要正确换行！",
	"テキストが長くなると、フィールドも高くなります。ー々っ",
	"😀😃😄😁😆😅😂🤣👨‍👩‍👧‍👦🇨🇳🇯🇵👍🏽😊😇🙂🙃😉😌😍🥰",
	"Mixed 中文 and English😀 with https://example.com/long/url/without/breaks 以及更多文字 ok",
	"one\n\n中文 two\nhttps://example.com/long/url/without/breaks\n😀\n",
	"مرحبا بالعالم هذا نص طويل يلتف على عدة أسطر hello",
}

// checkGrown checks that each of w's multiline inputs is as tall as its editor's lines, less than a pixel taller, and that its last line starts inside it.
func checkGrown(t *testing.T, w *window, what string) (fields int) {
	t.Helper()
	for _, v := range w.views {
		if v == nil || v.field == nil {
			continue
		}
		in := v.field
		h := in.ensureRichEdit()
		if h == nil {
			t.Fatal("no RichEdit")
		}
		fields++
		lines, ok := h.contentHeight()
		content := in.config.Content.Size
		if d := float64(float32(content.Height)-lines) * w.scale; !ok || d < -0.01 || d > 0.99 {
			t.Errorf("%s: input %s, %v wide, is %v tall and its editor's lines %v", what, v.viewProps().TestID, content.Width, content.Height, lines)
		}
		count, _ := h.sendMessage(emGetLineCount, 0, 0)
		last, _ := h.sendMessage(emLineIndex, count-1, 0)
		var at point
		h.sendMessage(emPosFromChar, uintptr(unsafe.Pointer(&at)), last)
		if float64(at.Y) >= float64(content.Height)*w.scale {
			t.Errorf("%s: input %s, %v wide, hides its last line: it starts at %d", what, v.viewProps().TestID, content.Width, at.Y)
		}
	}
	return fields
}

// TestGrowingInputFitsItsLines checks that a multiline input without a height is as tall as the lines RichEdit breaks its value into, at any scale (#5943).
func TestGrowingInputFitsItsLines(t *testing.T) {
	if testing.Short() {
		t.Skip("opens a window")
	}
	if !richEditAvailable() {
		t.Skip("msftedit.dll windowless RichEdit unavailable on this architecture")
	}
	fields := 0
	app := func(*core.Scope) core.Node {
		var kids []core.Node
		fields = 0
		for i, text := range growTexts {
			for _, lineHeight := range []core.Points{0, 24} {
				for width := core.Points(80); width <= 200; width += 8 {
					fields++
					kids = append(kids, core.View{Style: core.Style{Position: core.Absolute}, Children: []core.Node{
						core.Input{TestID: fmt.Sprintf("%d/%v", i, lineHeight), Multiline: true, DefaultValue: text,
							Style: core.Style{Width: core.Pt(width), FontSize: 16, LineHeight: lineHeight}},
					}})
				}
			}
		}
		return core.View{Style: core.Style{Width: core.Pt(320), Height: core.Pt(400)}, Children: kids}
	}
	hwnd := startApp(t, "nsgo-growing-inputs", app, 320, 400)
	first, _, _ := getDpiForWindow.Call(hwnd)
	for _, dpi := range []int{int(first), 120, 144, 192, int(first)} {
		onMain(t, hwnd, func(w *window) {
			r := rect{Right: int32(400 * dpi / 96), Bottom: int32(500 * dpi / 96)}
			sendMessage.Call(hwnd, wmDPIChanged, uintptr(dpi|dpi<<16), uintptr(unsafe.Pointer(&r)))
		})
		windows[hwnd].engine.Sync()
		time.Sleep(200 * time.Millisecond)
		onMain(t, hwnd, func(w *window) {
			w.applyBatches()
			if got := checkGrown(t, w, fmt.Sprintf("at %d DPI", dpi)); got != fields {
				t.Errorf("%d inputs, want %d", got, fields)
			}
		})
	}
}

// TestGrowingInputFitsItsLinesAtFractionalWidths checks that a multiline input without a height matches its editor's lines at fractional widths, fractional positions and fractional padding across scales (#6839).
func TestGrowingInputFitsItsLinesAtFractionalWidths(t *testing.T) {
	if testing.Short() {
		t.Skip("opens a window")
	}
	if !richEditAvailable() {
		t.Skip("msftedit.dll windowless RichEdit unavailable on this architecture")
	}
	type placement struct {
		fracWidth core.Points
		left      core.Points
		pad       core.Points
	}
	placements := []placement{
		{fracWidth: 0.5, left: 0, pad: 0},
		{fracWidth: 0.7, left: 0, pad: 6},
		{fracWidth: 0.3, left: 0.4, pad: 0},
		{fracWidth: 0.7, left: 0.6, pad: 6.4},
	}
	fields := 0
	app := func(*core.Scope) core.Node {
		var kids []core.Node
		fields = 0
		for i, text := range growTexts {
			for _, lineHeight := range []core.Points{0, 24} {
				for width := core.Points(80); width <= 200; width += 8 {
					p := placements[fields%len(placements)]
					fields++
					style := core.Style{Width: core.Pt(width + p.fracWidth), FontSize: 16, LineHeight: lineHeight}
					if p.pad > 0 {
						style.Padding = core.All(p.pad)
					}
					kids = append(kids, core.View{Style: core.Style{Position: core.Absolute, Left: core.Pt(p.left)}, Children: []core.Node{
						core.Input{TestID: fmt.Sprintf("%d/%v/%v+%v", i, lineHeight, width+p.fracWidth, p.left), Multiline: true, DefaultValue: text, Style: style},
					}})
				}
			}
			// Two FlexGrow inputs sharing an odd width (161 -> 80.5 each) round to 81 and 80.
			fields += 2
			kids = append(kids, core.View{Style: core.Style{Position: core.Absolute, Direction: core.Row, Width: core.Pt(161), AlignItems: core.AlignStart}, Children: []core.Node{
				core.Input{TestID: fmt.Sprintf("%d/flex-a", i), Multiline: true, DefaultValue: text, Style: core.Style{FlexGrow: 1, FontSize: 16}},
				core.Input{TestID: fmt.Sprintf("%d/flex-b", i), Multiline: true, DefaultValue: text, Style: core.Style{FlexGrow: 1, FontSize: 16}},
			}})
		}
		return core.View{Style: core.Style{Width: core.Pt(320), Height: core.Pt(400)}, Children: kids}
	}
	hwnd := startApp(t, "nsgo-growing-inputs-fractional", app, 320, 400)
	first, _, _ := getDpiForWindow.Call(hwnd)
	for _, dpi := range []int{int(first), 120, 144, 192, int(first)} {
		onMain(t, hwnd, func(w *window) {
			r := rect{Right: int32(400 * dpi / 96), Bottom: int32(500 * dpi / 96)}
			sendMessage.Call(hwnd, wmDPIChanged, uintptr(dpi|dpi<<16), uintptr(unsafe.Pointer(&r)))
		})
		windows[hwnd].engine.Sync()
		time.Sleep(200 * time.Millisecond)
		onMain(t, hwnd, func(w *window) {
			w.applyBatches()
			if got := checkGrown(t, w, fmt.Sprintf("at %d DPI", dpi)); got != fields {
				t.Errorf("%d inputs, want %d", got, fields)
			}
		})
	}
}

// TestGrowingInputFollowsTyping checks that the input stays as tall as its editor's lines as the user types, which binds fonts to the characters another way than setting the text does (#5943).
func TestGrowingInputFollowsTyping(t *testing.T) {
	if testing.Short() {
		t.Skip("opens a window")
	}
	if !richEditAvailable() {
		t.Skip("msftedit.dll windowless RichEdit unavailable on this architecture")
	}
	app := func(*core.Scope) core.Node {
		return core.View{Style: core.Style{Width: core.Pt(320), Height: core.Pt(400), AlignItems: core.AlignStart}, Children: []core.Node{
			core.Input{TestID: "typed", Multiline: true, AutoFocus: true, Style: core.Style{Width: core.Pt(114), FontSize: 16}},
		}}
	}
	hwnd := startApp(t, "nsgo-growing-typed", app, 320, 400)
	windows[hwnd].engine.Sync()
	for _, text := range growTexts {
		for i, part := range []string{text[:0], text} {
			onMain(t, hwnd, func(w *window) {
				w.applyBatches()
				in := w.focusedField()
				if in == nil || in.ensureRichEdit() == nil {
					t.Error("the input has no focused RichEdit")
					return
				}
				if i == 0 {
					in.selectAll()
				}
				in.re.typeText(part)
			})
			windows[hwnd].engine.Sync()
		}
		onMain(t, hwnd, func(w *window) {
			w.applyBatches()
			checkGrown(t, w, fmt.Sprintf("after typing %q", text))
			w.focusedField().selectAll()
		})
	}
}
