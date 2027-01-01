//go:build darwin

package apple

import (
	"image"
	imagedraw "image/draw"
	"testing"
	"time"

	"github.com/nsgo-dev/nsgo/internal/driver"
	"github.com/nsgo-dev/nsgo/internal/platform/canvastest"
)

// TestCanvasImageSize draws the shared image size sample in a layer and in RenderDrawing, plain and shaded, from each kind of source (#7028).
func TestCanvasImageSize(t *testing.T) {
	const width, height = canvastest.ImageSizeWidth, canvastest.ImageSizeHeight
	paints := map[string]driver.ShaderPaint{"plain": {}}
	if loadMetal() {
		prog := compilePrograms(t, false, canvastest.ImageSizeShader)[0]
		paints["shaded"] = driver.NewShaderPaint(&driver.Shader{Program: prog})
	} else {
		t.Log("no Metal device: not drawing shaded")
	}
	isolatedCanvasImages(t)
	encoded := canvastest.ImageSizeSource(true)
	loaded := make(chan bool, 1)
	canvasImage(encoded, CanvasHost{Ratio: canvastest.Scale, Redraw: func() { loaded <- true }, Owner: t})
	for deadline := time.Now().Add(5 * time.Second); len(loaded) == 0; time.Sleep(time.Millisecond) {
		if time.Now().After(deadline) {
			t.Fatal("the image did not load")
		}
		runMain()
	}
	const id = 1<<40 + 7028
	defer ReleaseOffscreen(id)
	sources := map[string]driver.ImageSource{
		"encoded":    encoded,
		"pixels":     canvastest.ImageSizeSource(false),
		"compressed": canvastest.ImageSizeCompressedSource(),
		"offscreen":  canvastest.ImageSizeOffscreenSource(driver.NewDrawing(TextEngine{}), id),
	}
	for name, src := range sources {
		for paintName, paint := range paints {
			d := driver.NewDrawing(TextEngine{})
			canvastest.DrawImageSizeSample(d, src, paint, width, height)
			for _, atlas := range []string{"", "/scratch atlas", "/CoreGraphics atlas"} {
				t.Run(name+"/"+paintName+atlas, func(t *testing.T) {
					forceAtlasScratch, disableAtlasFast = atlas == "/scratch atlas", atlas == "/CoreGraphics atlas"
					defer func() { forceAtlasScratch, disableAtlasFast = false, false }()
					for _, flipped := range []bool{false, true} {
						img := play(t, "image-size", d, width, height, flipped)
						for _, f := range canvastest.CheckImageSizeSample(img, driver.Point{}, canvastest.Scale) {
							t.Errorf("flipped %v: %s", flipped, f)
						}
					}
				})
			}
			t.Run(name+"/"+paintName+"/RenderDrawing", func(t *testing.T) {
				img, err := RenderDrawing(d, driver.Size{Width: width, Height: height}, canvastest.Scale)
				if err != nil {
					t.Fatal(err)
				}
				over := image.NewRGBA(img.Rect)
				imagedraw.Draw(over, over.Rect, image.White, image.Point{}, imagedraw.Src)
				imagedraw.Draw(over, over.Rect, img, image.Point{}, imagedraw.Over)
				for _, f := range canvastest.CheckImageSizeSample(over, driver.Point{}, canvastest.Scale) {
					t.Error(f)
				}
			})
		}
	}
}
