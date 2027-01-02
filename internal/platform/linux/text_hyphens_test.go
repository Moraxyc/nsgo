//go:build linux && !android

package linux

import (
	"maps"
	"reflect"
	"slices"
	"strings"
	"testing"
	"unsafe"

	"github.com/ebitengine/purego"

	"github.com/nsgo-dev/nsgo/internal/driver"
)

// shownGlyphs counts the glyphs of each of l's lines that draw something.
func shownGlyphs(l uintptr) (lines []int) {
	iter := pangoLayoutGetIter(l)
	defer pangoLayoutIterFree(iter)
	at := uintptr(0)
	for more := true; more; more = pangoLayoutIterNextRun(iter) != 0 {
		if line := pangoLayoutIterGetLine(iter); line != at {
			at, lines = line, append(lines, 0)
		}
		if run := pangoLayoutIterGetRun(iter); run != 0 {
			gs := (*pangoGlyphItem)(cPointer(run)).glyphs
			for _, g := range unsafe.Slice(gs.glyphs, gs.numGlyphs) {
				if g.glyph != pangoGlyphEmpty {
					lines[len(lines)-1]++
				}
			}
		}
	}
	return lines
}

// A word broken because it is wider than its box gets no hyphen its text does not have, measured and drawn alike, and a soft hyphen still shows where a line breaks after it.
func TestBrokenWordsGetNoHyphen(t *testing.T) {
	w := baselineTestWindow(t)
	st := driver.TextStyle{Font: driver.Font{Size: 14}}
	for _, c := range []struct {
		name, text string
		width      driver.Points
		hyphens    int // drawn in all
		first      int // glyphs of the first line, where the test knows them
	}{
		{"letters", strings.Repeat("abcdeghk", 8), 90, 0, 0},
		{"letters and digits", strings.Repeat("aed1db5b", 8), 90, 0, 0},
		{"Cyrillic", strings.Repeat("абвгд", 8), 90, 0, 0},
		{"soft hyphen", "extra\u00adordinary", 70, 1, 6},
		{"soft hyphen in a line", "extra\u00adordinary", 400, 0, 13},
		{"after a soft hyphen", "extra\u00ad" + strings.Repeat("abcdeghk", 8), 90, 1, 6},
	} {
		for _, lang := range []string{"", "en"} {
			s := &textSource{text: c.text, style: st, ui: uiFontFamily()}
			s.style.Font.Language = lang
			if !fontsDraw(w, s.style, c.text) {
				t.Logf("no font draws %q", c.text)
				continue
			}
			for _, drawn := range []bool{false, true} {
				l := pangoLayoutNew(w.measureContext(false))
				applyLayout(l, s, c.width, drawn)
				lines := shownGlyphs(l)
				gObjectUnref(l)
				total := 0
				for _, n := range lines {
					total += n
				}
				if want := len([]rune(strings.ReplaceAll(c.text, "\u00ad", ""))) + c.hyphens; total != want {
					t.Errorf("%s, language %q, drawn %v: lines of %v glyphs, %d in all, want %d", c.name, lang, drawn, lines, total, want)
				}
				if c.width < 400 && len(lines) < 2 {
					t.Errorf("%s: %d lines, want the word broken", c.name, len(lines))
				}
				if c.first > 0 && lines[0] != c.first {
					t.Errorf("%s: the first line has %d glyphs, want %d", c.name, lines[0], c.first)
				}
			}
		}
	}
}

// brokenLines returns text with a line break wherever Pango breaks it at width.
func brokenLines(w *window, s *textSource, width driver.Points) string {
	l := newLayout(w.measureContext(false), s, width)
	defer gObjectUnref(l)
	iter := pangoLayoutGetIter(l)
	defer pangoLayoutIterFree(iter)
	var lines []string
	for more := true; more; more = pangoLayoutIterNextLine(iter) != 0 {
		line := cPointer(pangoLayoutIterGetLine(iter))
		from, n := *(*int32)(unsafe.Add(line, 8)), *(*int32)(unsafe.Add(line, 12))
		lines = append(lines, s.text[from:from+n])
	}
	return strings.Join(lines, "\n")
}

// nodeGlyphs returns the glyphs of each line of text a GskRenderNode draws, top to bottom, as the renderer is given them: pixels differ by the renderer and by where in a pixel a glyph falls.
func nodeGlyphs(t *testing.T, node uintptr) (lines [][]uint32) {
	var kind, count func(uintptr) uint32
	var child func(uintptr, uint32) uintptr
	var transform, transformed, clipped, rounded, opaque, debugged func(uintptr) uintptr
	var translate func(transform uintptr, x, y *float32)
	var offset func(uintptr) *[2]float32
	var glyphs func(uintptr, *uint32) *pangoGlyphInfo
	for name, f := range map[string]any{
		"gsk_render_node_get_node_type": &kind, "gsk_container_node_get_n_children": &count, "gsk_container_node_get_child": &child,
		"gsk_transform_node_get_transform": &transform, "gsk_transform_node_get_child": &transformed, "gsk_transform_to_translate": &translate,
		"gsk_clip_node_get_child": &clipped, "gsk_rounded_clip_node_get_child": &rounded, "gsk_opacity_node_get_child": &opaque, "gsk_debug_node_get_child": &debugged,
		"gsk_text_node_get_offset": &offset, "gsk_text_node_get_glyphs": &glyphs,
	} {
		purego.RegisterLibFunc(f, gtkLib, name)
	}
	at := map[float32][]uint32{} // by baseline
	var walk func(node uintptr, y float32)
	walk = func(node uintptr, y float32) {
		switch kind(node) { // GskRenderNodeType
		case 1:
			for i := range count(node) {
				walk(child(node, i), y)
			}
		case 13:
			var dx, dy float32
			translate(transform(node), &dx, &dy)
			walk(transformed(node), y+dy)
		case 14:
			walk(opaque(node), y)
		case 17:
			walk(clipped(node), y)
		case 18:
			walk(rounded(node), y)
		case 22:
			y += offset(node)[1]
			var n uint32
			first := glyphs(node, &n)
			for _, g := range unsafe.Slice(first, n) {
				if g.glyph != pangoGlyphEmpty {
					at[y] = append(at[y], g.glyph)
				}
			}
		case 24:
			walk(debugged(node), y)
		case 3: // the caret or a background
		default:
			t.Errorf("render node type %d", kind(node))
		}
	}
	walk(node, 0)
	for _, y := range slices.Sorted(maps.Keys(at)) {
		lines = append(lines, at[y])
	}
	return lines
}

// A multiline input breaks a long word as a text does: it draws the glyphs the same letters on lines of their own draw.
func TestMultilineInputBreaksWordsWithoutHyphens(t *testing.T) {
	w, mount, shoot := resetWindow(t)
	style := driver.TextStyle{Font: driver.Font{Size: 14}, Color: driver.RGB(0)}
	word := strings.Repeat("abcdeghk", 8)
	var broken string
	w.onLoop(t, func() {
		broken = brokenLines(w, &textSource{text: word, style: style, ui: uiFontFamily()}, 200)
	})
	first, _, ok := strings.Cut(broken, "\n")
	if !ok {
		t.Fatalf("%q is not broken at 200 points", word)
	}
	id := driver.NodeID(1000)
	draw := func(value string) (lines [][]uint32) {
		t.Helper()
		in := driver.InputConfig{Style: style, Multiline: true, Content: driver.Bounds{Size: driver.Size{Width: 200, Height: 100}}}
		id++
		mount(resetItems(w, id, driver.KindInput, driver.MountItem{Kind: driver.ItemInput, Payload: &in})...)
		mount(driver.MountItem{Kind: driver.ItemInputValue, ID: id, Value: value, Count: 1})
		shoot()
		w.onLoop(t, func() {
			view := w.view(id).textView
			paintable, snap := gtkWidgetPaintableNew(view), gtkSnapshotNew()
			gdkPaintableSnapshot(paintable, snap, float64(gtkWidgetGetWidth(view)), float64(gtkWidgetGetHeight(view)))
			node := gtkSnapshotFreeToNode(snap)
			gObjectUnref(paintable)
			if node == 0 {
				t.Errorf("%q draws nothing", value)
				return
			}
			lines = nodeGlyphs(t, node)
			gskRenderNodeUnref(node)
		})
		mount(driver.MountItem{Kind: driver.ItemDelete, ID: id})
		return lines
	}
	lines := draw(broken)
	for i, line := range strings.Split(broken, "\n") {
		if i >= len(lines) || len(lines[i]) != len(line) {
			t.Fatalf("%q draws the glyphs %v", broken, lines)
		}
	}
	if got := draw(word); !reflect.DeepEqual(got, lines) {
		t.Errorf("a broken word draws the glyphs %v, its letters on lines of their own %v", got, lines)
	}
	// Pango takes the font's hyphen, else its hyphen-minus.
	soft, hyphen, minus := draw("extra\u00ad"+first), draw("extra\u2010\n"+first), draw("extra-\n"+first)
	if !reflect.DeepEqual(soft, hyphen) && !reflect.DeepEqual(soft, minus) {
		t.Errorf("a soft hyphen where a line breaks draws the glyphs %v, want a hyphen's, %v or %v", soft, hyphen, minus)
	}
}
