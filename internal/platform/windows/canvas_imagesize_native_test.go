//go:build windows

package windows

import (
	"context"
	"image"
	"image/draw"
	"testing"

	"github.com/nsgo-dev/nsgo/internal/driver"
	"github.com/nsgo-dev/nsgo/internal/platform/canvastest"
)

// TestCanvasImageSize draws the shared image size sample in a window's canvas and in RenderDrawing, plain and shaded, from each kind of source (#7028).
func TestCanvasImageSize(t *testing.T) {
	g, err := devices()
	if err != nil {
		t.Skip(err)
	}
	const width, height = canvastest.ImageSizeWidth, canvastest.ImageSizeHeight
	shaded := driver.NewShaderPaint(&driver.Shader{Program: compileShading(t, canvastest.ImageSizeShader)[0]})
	encoded := canvastest.ImageSizeSource(true)
	for _, name := range []string{"encoded", "pixels", "offscreen"} {
		for paintName, paint := range map[string]driver.ShaderPaint{"plain": {}, "shaded": shaded} {
			w := &window{scale: canvastest.Scale, animator: driver.NewAnimator(nil)}
			src := encoded
			switch name {
			case "encoded":
				// Each window frees its picture when it closes.
				pic, err := decode(context.Background(), src.Data)
				if err != nil {
					t.Fatal(err)
				}
				w.canvasImages = map[string]*imageSlot{src.Key(): {src: src, pic: pic}}
			case "pixels":
				src = canvastest.ImageSizeSource(false)
			case "offscreen":
				src = canvastest.ImageSizeOffscreenSource(driver.NewDrawing(w), 1)
			}
			d := driver.NewDrawing(w)
			canvastest.DrawImageSizeSample(d, src, paint, width, height)
			t.Run(name+"/"+paintName+"/window", func(t *testing.T) {
				img := drawImage(t, g, width, height, func(p *painter) {
					p.canvas(&view{drawing: d}, width, height)
				}, w)
				for _, f := range canvastest.CheckImageSizeSample(img, driver.Point{}, canvastest.Scale) {
					t.Error(f)
				}
			})
			t.Run(name+"/"+paintName+"/RenderDrawing", func(t *testing.T) {
				img, err := RenderDrawing(d, driver.Size{Width: width, Height: height}, canvastest.Scale)
				if err != nil {
					t.Fatal(err)
				}
				over := image.NewRGBA(img.Rect)
				draw.Draw(over, over.Rect, image.White, image.Point{}, draw.Src)
				draw.Draw(over, over.Rect, img, image.Point{}, draw.Over)
				for _, f := range canvastest.CheckImageSizeSample(over, driver.Point{}, canvastest.Scale) {
					t.Error(f)
				}
			})
			w.closeCanvasImages()
			w.closeOffscreen()
		}
	}
}
