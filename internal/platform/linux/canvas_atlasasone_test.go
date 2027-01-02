//go:build linux && !android

package linux

import (
	"image"
	"image/draw"
	"testing"

	"github.com/nsgo-dev/nsgo/internal/driver"
	"github.com/nsgo-dev/nsgo/internal/platform/canvastest"
)

// TestCanvasAtlasAsOne draws the shared sample of atlases under the operators that clear around what is drawn, from each kind of source (#7134).
func TestCanvasAtlasAsOne(t *testing.T) {
	if err := openLibs(); err != nil {
		t.Skip(err)
	}
	offscreen := driver.NewDrawing(nil)
	canvastest.DrawAtlasAsOnePicture(offscreen)
	for name, src := range map[string]driver.ImageSource{
		"pixels":     canvastest.AtlasAsOneSource(false),
		"compressed": canvastest.AtlasAsOneSource(true),
		"offscreen":  {Offscreen: &driver.OffscreenCanvas{ID: 1<<40 + 7134, Version: 1, Size: canvastest.AtlasAsOneOffscreen, Scale: 1, Drawing: offscreen}},
	} {
		d := driver.NewDrawing(nil)
		canvastest.DrawAtlasAsOneSample(d, src)
		img, err := RenderDrawing(d, driver.Size{Width: canvastest.AtlasAsOneWidth, Height: canvastest.AtlasAsOneHeight}, canvastest.Scale)
		if err != nil {
			t.Fatal(err)
		}
		over := image.NewRGBA(img.Rect)
		draw.Draw(over, over.Rect, image.White, image.Point{}, draw.Src)
		draw.Draw(over, over.Rect, img, image.Point{}, draw.Over)
		for _, f := range canvastest.CheckAtlasAsOneSample(over, driver.Point{}, canvastest.Scale) {
			t.Errorf("%s: %s", name, f)
		}
	}
}
