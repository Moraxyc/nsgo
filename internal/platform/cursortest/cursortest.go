// Package cursortest makes the animated images the backends' tests show as custom cursors.
package cursortest

import (
	"bytes"
	"image"
	"image/color"
	"image/gif"
)

// Colors are the colors Animation's frames fill, in order, over and over.
var Colors = []color.RGBA{{R: 255, A: 255}, {G: 255, A: 255}, {B: 255, A: 255}, {A: 255}}

// Animation returns a GIF of frames of w×h pixels, each of one color of Colors and shown for its delay in hundredths of a second. loops is gif.GIF's LoopCount: 0 plays it for ever, -1 once.
func Animation(w, h, loops int, delays ...int) []byte {
	var palette color.Palette
	for _, c := range Colors {
		palette = append(palette, c)
	}
	g := gif.GIF{LoopCount: loops, Delay: delays}
	for i := range delays {
		m := image.NewPaletted(image.Rect(0, 0, w, h), palette)
		for at := range m.Pix {
			m.Pix[at] = uint8(i % len(Colors))
		}
		g.Image = append(g.Image, m)
	}
	var b bytes.Buffer
	if err := gif.EncodeAll(&b, &g); err != nil {
		panic(err)
	}
	return b.Bytes()
}
