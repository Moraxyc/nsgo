//go:build linux && !android

package linux

import (
	"fmt"
	"testing"
	"time"

	"github.com/ebitengine/purego"

	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/internal/driver"
)

// growTexts are values whose long words, scripts and paragraphs GtkTextView could lay out otherwise than they are measured.
var growTexts = []string{
	"https://example.com/a/very/long/path/that/never/breaks?with=query&and=moreparameters&token=abcdefghijklmnopqrstuvwxyz0123456789",
	"The quick brown fox jumps over the lazy dog, and trailing   spaces wrap too.",
	"中文输入法的多行文本框应该随内容增长，不能隐藏任何文字。「引号」也要正确换行！",
	"テキストが長くなると、フィールドも高くなります。ー々っ",
	"😀😃😄😁😆😅😂🤣👨‍👩‍👧‍👦🇨🇳🇯🇵👍🏽😊😇🙂🙃😉😌😍🥰",
	"Mixed 中文 and English😀 with https://example.com/long/url/without/breaks 以及更多文字 ok",
	"one\n\n中文 two\nhttps://example.com/long/url/without/breaks\n😀\n1\n2\n3\n4\n",
	"مرحبا بالعالم هذا نص طويل يلتف على عدة أسطر hello",
}

// TestGrowingInputFitsItsLines checks that a multiline input without a height is as tall as the lines GtkTextView breaks its value into, with and without a line height and padding (#5943).
func TestGrowingInputFitsItsLines(t *testing.T) {
	if testing.Short() {
		t.Skip("opens a window")
	}
	const title = "nsgo-growing-inputs"
	fields := 0
	app := func(cx *core.Scope) core.Node {
		cx.SetTitle(title)
		var kids []core.Node
		fields = 0
		for i, text := range growTexts {
			for _, lineHeight := range []core.Points{0, 24, 22.4} {
				for width := core.Points(80); width <= 200; width += 5 {
					fields++
					style := core.Style{Width: core.Pt(width), FontSize: 16, LineHeight: lineHeight}
					if fields%2 == 0 {
						style.Padding = core.All(6)
					}
					kids = append(kids, core.View{Style: core.Style{Position: core.Absolute}, Children: []core.Node{
						core.Input{TestID: fmt.Sprintf("%d/%v", i, lineHeight), Multiline: true, DefaultValue: text, Style: style},
					}})
				}
			}
		}
		return core.View{Style: core.Style{Width: core.Pt(320), Height: core.Pt(240)}, Children: kids}
	}
	w := startTestWindow(t, app, Options{Title: title, Width: 320, Height: 240})
	waitForTitle(t, w, title)
	var lineYrange func(tv uintptr, iter *textIter, y, h *int32)
	purego.RegisterLibFunc(&lineYrange, gtkLib, "gtk_text_view_get_line_yrange")
	// The boxes Pango draws for characters no font has are of other heights in the editor, so what the system has no fonts for is left out, as in CI's image.
	var unknownGlyphs func(layout uintptr) int32
	purego.RegisterLibFunc(&unknownGlyphs, pangoLib, "pango_layout_get_unknown_glyphs_count")
	boxes := map[string]bool{}
	w.onLoop(t, func() {
		for _, text := range growTexts {
			l := newLayout(w.measureContext(false), &textSource{text: text, style: driver.TextStyle{Font: driver.Font{Size: 16}}, ui: uiFontFamily()}, driver.Auto)
			boxes[text] = unknownGlyphs(l) > 0
			gObjectUnref(l)
		}
	})
	// GTK lays the lines out in idle callbacks after it has the views' sizes.
	var wrong []string
	for deadline := time.Now().Add(20 * time.Second); ; time.Sleep(100 * time.Millisecond) {
		seen := map[*view]bool{}
		wrong = wrong[:0]
		w.onLoop(t, func() {
			for _, v := range w.entries {
				if v.textView == 0 || seen[v] {
					continue
				}
				seen[v] = true
				if boxes[w.editorText(v)] {
					continue
				}
				var start, end textIter
				var y, h int32
				gtkTextBufferGetBounds(v.buffer, &start, &end)
				lineYrange(v.textView, &end, &y, &h)
				content := v.inputConfig().Content.Size
				if d := float64(content.Height) - float64(y+h); d < 0 || d > 1 {
					wrong = append(wrong, fmt.Sprintf("input %s, %v wide, is %v tall and its editor's lines %d", v.viewProps().TestID, content.Width, content.Height, y+h))
				}
			}
		})
		if len(seen) == fields && len(wrong) == 0 {
			return
		}
		if time.Now().After(deadline) {
			t.Fatalf("%d inputs of %d, %d of another height than their lines: %q", len(seen), fields, len(wrong), wrong[:min(len(wrong), 20)])
		}
	}
}

// TestGrowingInputFitsItsLinesAtFractionalWidths checks that a growing multiline input matches its editor's lines at fractional widths, fractional positions and fractional padding (#6839).
func TestGrowingInputFitsItsLinesAtFractionalWidths(t *testing.T) {
	if testing.Short() {
		t.Skip("opens a window")
	}
	const title = "nsgo-growing-inputs-fractional"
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
	app := func(cx *core.Scope) core.Node {
		cx.SetTitle(title)
		var kids []core.Node
		fields = 0
		for i, text := range growTexts {
			for _, lineHeight := range []core.Points{0, 24, 22.4} {
				for width := core.Points(80); width <= 200; width += 5 {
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
		return core.View{Style: core.Style{Width: core.Pt(320), Height: core.Pt(240)}, Children: kids}
	}
	w := startTestWindow(t, app, Options{Title: title, Width: 320, Height: 240})
	waitForTitle(t, w, title)
	var lineYrange func(tv uintptr, iter *textIter, y, h *int32)
	purego.RegisterLibFunc(&lineYrange, gtkLib, "gtk_text_view_get_line_yrange")
	var unknownGlyphs func(layout uintptr) int32
	purego.RegisterLibFunc(&unknownGlyphs, pangoLib, "pango_layout_get_unknown_glyphs_count")
	boxes := map[string]bool{}
	w.onLoop(t, func() {
		for _, text := range growTexts {
			l := newLayout(w.measureContext(false), &textSource{text: text, style: driver.TextStyle{Font: driver.Font{Size: 16}}, ui: uiFontFamily()}, driver.Auto)
			boxes[text] = unknownGlyphs(l) > 0
			gObjectUnref(l)
		}
	})
	var wrong []string
	for deadline := time.Now().Add(20 * time.Second); ; time.Sleep(100 * time.Millisecond) {
		seen := map[*view]bool{}
		wrong = wrong[:0]
		w.onLoop(t, func() {
			for _, v := range w.entries {
				if v.textView == 0 || seen[v] {
					continue
				}
				seen[v] = true
				if boxes[w.editorText(v)] {
					continue
				}
				var start, end textIter
				var y, h int32
				gtkTextBufferGetBounds(v.buffer, &start, &end)
				lineYrange(v.textView, &end, &y, &h)
				content := v.inputConfig().Content.Size
				if d := float64(content.Height) - float64(y+h); d < 0 || d > 1 {
					wrong = append(wrong, fmt.Sprintf("input %s, %v wide, is %v tall and its editor's lines %d", v.viewProps().TestID, content.Width, content.Height, y+h))
				}
			}
		})
		if len(seen) == fields && len(wrong) == 0 {
			return
		}
		if time.Now().After(deadline) {
			t.Fatalf("%d inputs of %d, %d of another height than their lines: %q", len(seen), fields, len(wrong), wrong[:min(len(wrong), 20)])
		}
	}
}
