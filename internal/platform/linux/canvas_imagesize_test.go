//go:build linux && !android

package linux

import (
	"image"
	"image/draw"
	"testing"

	"github.com/nsgo-dev/nsgo/internal/driver"
	"github.com/nsgo-dev/nsgo/internal/platform/canvastest"
	"github.com/nsgo-dev/nsgo/internal/shader"
)

// TestCanvasImageSize draws the shared image size sample in a window's canvas, whose cache holds a picture once for both sizes the sample shows it at, and in RenderDrawing, from each kind of source (#7028).
func TestCanvasImageSize(t *testing.T) {
	if err := openLibs(); err != nil {
		t.Skip(err)
	}
	checkCanvasImageSize(t, driver.ShaderPaint{})
}

// TestCanvasImageSizeShaded does the same through a shader, which reads the image itself.
func TestCanvasImageSizeShaded(t *testing.T) {
	shadingPrograms(t) // skips without OpenGL
	ir, err := shader.CompileFragment([]byte(canvastest.ImageSizeShader))
	if err != nil {
		t.Fatal(err)
	}
	EnableCanvasShaders()
	checkCanvasImageSize(t, driver.NewShaderPaint(&driver.Shader{Program: &driver.ShaderProgram{IR: ir}}))
}

// checkCanvasImageSize runs no subtests, as the thread that called it holds the GL context.
func checkCanvasImageSize(t *testing.T, paint driver.ShaderPaint) {
	t.Helper()
	const width, height = canvastest.ImageSizeWidth, canvastest.ImageSizeHeight
	encoded, compressed := canvastest.ImageSizeSource(true), canvastest.ImageSizeCompressedSource()
	encodedPicture, err := decode(t.Context(), encoded.Data)
	if err != nil {
		t.Fatal(err)
	}
	compressedPicture, err := decodeCompressedPicture(compressed.Compressed)
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct {
		name string
		src  driver.ImageSource
		pic  *picture // what the window's cache has loaded
	}{
		{"encoded", encoded, encodedPicture},
		{"pixels", canvastest.ImageSizeSource(false), nil},
		{"compressed", compressed, compressedPicture},
		{"offscreen", canvastest.ImageSizeOffscreenSource(driver.NewDrawing(nil), 1), nil},
	} {
		w := &window{animator: driver.NewAnimator(nil), env: driver.Environment{PixelRatio: canvastest.Scale}}
		if c.pic != nil {
			s := &imageSlot{src: c.src}
			s.setPicture(c.pic)
			w.canvasImages = canvasImages{c.src.Key(): s}
		}
		d := driver.NewDrawing(nil)
		canvastest.DrawImageSizeSample(d, c.src, paint, width, height)
		rendered, err := RenderDrawing(d, driver.Size{Width: width, Height: height}, canvastest.Scale)
		if err != nil {
			t.Fatal(err)
		}
		for where, img := range map[string]*image.RGBA{"window": playImage(w, d, width, height), "RenderDrawing": rendered} {
			over := image.NewRGBA(img.Rect)
			draw.Draw(over, over.Rect, image.White, image.Point{}, draw.Src)
			draw.Draw(over, over.Rect, img, image.Point{}, draw.Over)
			for _, f := range canvastest.CheckImageSizeSample(over, driver.Point{}, canvastest.Scale) {
				t.Errorf("%s in %s: %s", c.name, where, f)
			}
		}
		w.closeCanvasImages()
	}
}
