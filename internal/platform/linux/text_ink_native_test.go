//go:build linux && !android

package linux

import (
	"fmt"
	"image"
	"math"
	"testing"

	"github.com/ebitengine/purego"

	"github.com/nsgo-dev/nsgo/internal/driver"
)

// inkOutside reports how far, in device pixels, the pixels of img reach past box, in points at scale.
func inkOutside(img *image.RGBA, box grapheneRect, scale float32) int {
	left, top := int(math.Floor(float64(box.x*scale))), int(math.Floor(float64(box.y*scale)))
	right, bottom := int(math.Ceil(float64((box.x+box.w)*scale))), int(math.Ceil(float64((box.y+box.h)*scale)))
	out := 0
	for y := range img.Rect.Dy() {
		for x := range img.Rect.Dx() {
			if img.Pix[img.PixOffset(x, y)+3] > 2 {
				out = max(out, left-x, top-y, x+1-right, y+1-bottom)
			}
		}
	}
	return out
}

// TestTextNodeBoundsCoverInk checks that a text's node is bounded by every pixel its hinted glyphs draw, at whole and fractional scales and baselines: GSK repaints nothing past a node's bounds when the text changes, which left the top row of the old one on screen (#7744).
func TestTextNodeBoundsCoverInk(t *testing.T) {
	if err := openLibs(); err != nil {
		t.Skip(err)
	}
	initGTK(t)
	w := &window{}
	defer w.releaseTextContexts()
	for _, family := range []string{"", "DejaVu Sans", "Ubuntu Sans"} {
		for _, weight := range []driver.FontWeight{400, 600} {
			for _, size := range []driver.Points{13, 14, 15, 17, 20} {
				l := layoutText(t, w, &driver.AttributedText{Text: "All Books kÅjg|", Style: driver.TextStyle{Font: driver.Font{Family: family, Size: size, Weight: weight}, Color: 0x111111ff}}, driver.Auto)
				done := make(chan error, 1)
				testWindowCalls() <- func() {
					defer l.Release()
					for _, scale := range []float32{1, 1.25, 1.5, 2} {
						for _, y := range []driver.Points{20, 20.25, 20.5, 20.75} {
							snap := gtkSnapshotNew()
							l.snapshot(snap, 20, y, scale)
							node := gtkSnapshotFreeToNode(snap)
							var box grapheneRect
							gskRenderNodeGetBounds(node, &box)
							img := renderNodeGSK(node, float64(scale), 480, 120)
							gskRenderNodeUnref(node)
							if img == nil {
								done <- fmt.Errorf("scale %v: nothing rendered", scale)
								return
							}
							if out := inkOutside(img, box, scale); out > 0 {
								done <- fmt.Errorf("y %v at scale %v: ink reaches %d pixels past the node's bounds %v", y, scale, out, box)
								return
							}
						}
					}
					done <- nil
				}
				if err := <-done; err != nil {
					t.Errorf("%q %v pt, weight %d: %v", family, size, weight, err)
				}
			}
		}
	}
}

// TestTextNodesRepaintWhole checks that two texts' nodes never share the clear box under their glyphs, which GSK would take for unchanged and repaint the glyphs' own bounds alone (#7744).
func TestTextNodesRepaintWhole(t *testing.T) {
	if err := openLibs(); err != nil {
		t.Skip(err)
	}
	initGTK(t)
	var child func(node uintptr, i uint32) uintptr
	var color func(node uintptr) uintptr
	var kind func(node uintptr) int32
	purego.RegisterLibFunc(&child, gtkLib, "gsk_container_node_get_child")
	purego.RegisterLibFunc(&color, gtkLib, "gsk_color_node_get_color")
	purego.RegisterLibFunc(&kind, gtkLib, "gsk_render_node_get_node_type")
	const containerNode, colorNode = 1, 3
	w := &window{}
	defer w.releaseTextContexts()
	box := func(text string) (c gdkRGBA) {
		l := layoutText(t, w, &driver.AttributedText{Text: text, Style: textStyle}, driver.Auto)
		done := make(chan bool)
		testWindowCalls() <- func() {
			snap := gtkSnapshotNew()
			l.snapshot(snap, 0, 0, 1)
			gskRenderNodeUnref(gtkSnapshotFreeToNode(snap))
			boxed := kind(l.node) == containerNode && kind(child(l.node, 0)) == colorNode
			if boxed {
				c = *(*gdkRGBA)(cPointer(color(child(l.node, 0))))
			}
			l.Release()
			done <- boxed
		}
		if !<-done {
			t.Fatal("a text's node has no box under its glyphs")
		}
		return c
	}
	first, second := box("All Books"), box("All Books")
	if first.a != 0 || second.a != 0 {
		t.Errorf("boxes %v and %v paint, want clear ones", first, second)
	}
	if first == second {
		t.Errorf("both texts have the box %v, want one each", first)
	}
}

// TestEditorTextBoundsCoverInk checks that an editor's text, drawn again in a Text's hinted fonts, is bounded by its ink too, and keeps its node's box until it looks different, so a blinking caret repaints no text (#7744).
func TestEditorTextBoundsCoverInk(t *testing.T) {
	if err := openLibs(); err != nil {
		t.Skip(err)
	}
	initGTK(t)
	if gskRenderReplayNew == nil || pangoFontMapReloadFont == nil {
		t.Skip("GTK cannot replay render nodes")
	}
	var child func(node uintptr, i uint32) uintptr
	var color func(node uintptr) uintptr
	purego.RegisterLibFunc(&child, gtkLib, "gsk_container_node_get_child")
	purego.RegisterLibFunc(&color, gtkLib, "gsk_color_node_get_color")
	w := &window{}
	defer w.releaseTextContexts()
	replay := func(text string, size driver.Points, c driver.Color, scale float32) (box gdkRGBA) {
		t.Helper()
		l := layoutText(t, w, &driver.AttributedText{Text: text, Style: driver.TextStyle{Font: driver.Font{Family: "DejaVu Sans", Size: size, Weight: 600}, Color: c}}, driver.Auto)
		done := make(chan error, 1)
		testWindowCalls() <- func() {
			defer l.Release()
			node, ok := l.buildDirectNode(20, 20, scale)
			if !ok || node == 0 {
				done <- fmt.Errorf("no node")
				return
			}
			defer gskRenderNodeUnref(node)
			got := replayEditor(node, w.measureContext(false), scale)
			defer gskRenderNodeUnref(got)
			if gskRenderNodeGetNodeType(got) != 1 { // GSK_CONTAINER_NODE
				done <- fmt.Errorf("the text has no box under its glyphs")
				return
			}
			box = *(*gdkRGBA)(cPointer(color(child(got, 0))))
			var bounds grapheneRect
			gskRenderNodeGetBounds(got, &bounds)
			if out := inkOutside(renderNodeGSK(got, float64(scale), 480, 120), bounds, scale); out > 0 {
				done <- fmt.Errorf("ink reaches %d pixels past the node's bounds %v", out, bounds)
				return
			}
			done <- nil
		}
		if err := <-done; err != nil {
			t.Errorf("%v pt at scale %v: %v", size, scale, err)
		}
		return box
	}
	for _, size := range []driver.Points{13, 14, 15, 17, 20} {
		for _, scale := range []float32{1, 1.25, 1.5, 2} {
			replay("All Books kÅjg|", size, 0x111111ff, scale)
		}
	}
	first := replay("All Books", 14, 0x111111ff, 1)
	if again := replay("All Books", 14, 0x111111ff, 1); again != first {
		t.Errorf("the same text drawn again has the box %v, want %v", again, first)
	}
	if other := replay("All Bocks", 14, 0x111111ff, 1); other == first {
		t.Errorf("another text has the same box %v", first)
	}
	if other := replay("All Books", 14, 0xff1111ff, 1); other == first {
		t.Errorf("another color has the same box %v", first)
	}
}
