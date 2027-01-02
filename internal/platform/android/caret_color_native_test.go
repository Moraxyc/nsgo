//go:build android && nsgotest

package android

import (
	"bytes"
	"image"
	"image/color"
	"image/png"
	"testing"
	"time"

	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/internal/testhost"
)

// Android's text editor keeps the drawable it first drew the caret with, so a focused field kept its old caret as the theme changed.
func TestCaretFollowsItsColor(t *testing.T) {
	var caret *core.Signal[core.Color]
	live, err := testhost.Current().Open(func(cx *core.Scope) core.Node {
		caret = core.NewSignal[core.Color](cx, 0)
		return core.View{Style: core.Style{FlexGrow: 1, Background: core.RGB(0xffffff)}, Children: []core.Node{
			core.Input{AutoFocus: true, StyleFunc: func() core.Style {
				return core.Style{Margin: core.All(100), Height: core.Pt(60), FontSize: 40, Background: core.RGB(0xffffff), CaretColor: caret.Get()}
			}},
		}}
	}, testhost.Options{})
	if err != nil {
		t.Fatal(err)
	}
	s := live.(*testSurface)
	// drawn is where the window shows anything but its background below its bars, and in what color. The empty field shows its caret alone, half of the time.
	var missed error
	drawn := func() (image.Rectangle, color.RGBA) {
		t.Helper()
		data, err := s.Screenshot()
		if err != nil {
			missed = err // the window has yet to draw
			return image.Rectangle{}, color.RGBA{}
		}
		img, err := png.Decode(bytes.NewReader(data))
		if err != nil {
			t.Fatal(err)
		}
		size := img.Bounds()
		var at image.Rectangle
		for y := size.Dy() / 12; y < size.Dy()/2; y++ {
			for x := range size.Dx() {
				if r, g, b, _ := img.At(x, y).RGBA(); r>>8 < 250 || g>>8 < 250 || b>>8 < 250 {
					at = at.Union(image.Rect(x, y, x+1, y+1))
				}
			}
		}
		middle := at.Min.Add(at.Max).Div(2)
		return at, color.RGBAModel.Convert(img.At(middle.X, middle.Y)).(color.RGBA)
	}
	// wait returns where the caret shows once it does in a color that want accepts.
	wait := func(what string, want func(color.RGBA) bool) image.Rectangle {
		t.Helper()
		s.Sync()
		var at image.Rectangle
		var got color.RGBA
		for end := time.Now().Add(5 * time.Second); time.Now().Before(end); time.Sleep(20 * time.Millisecond) {
			if now, c := drawn(); !now.Empty() {
				if at, got = now, c; want(got) {
					return at
				}
			}
		}
		t.Fatalf("the caret with %s is %v at %v (last screenshot error: %v)", what, got, at, missed)
		return at
	}

	var own color.RGBA
	// The window may still be fading in at first.
	place := wait("no color", func(c color.RGBA) bool { same := c == own; own = c; return same })
	for _, want := range []color.RGBA{{R: 0x20, G: 0x40, B: 0xe0, A: 255}, {R: 0xe0, G: 0x30, B: 0x20, A: 255}} {
		caret.Set(core.RGB(uint32(want.R)<<16 | uint32(want.G)<<8 | uint32(want.B)))
		wait("a new color", func(c color.RGBA) bool { return nearPixelColor(c, want) })
	}
	caret.Set(0)
	if at := wait("its color taken back", func(c color.RGBA) bool { return nearPixelColor(c, own) }); at != place {
		t.Errorf("the system's caret came back at %v, want %v, where it was", at, place)
	}
}
