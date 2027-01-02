package capture_test

import (
	"testing"
	"time"

	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/internal/platform/canvastest"
	"github.com/nsgo-dev/nsgo/nsgotest"
)

// TestCanvasImageSize draws an image whose Size has another aspect ratio than its pixels, from encoded bytes, a pixel buffer, a compressed texture and an offscreen drawing.
func TestCanvasImageSize(t *testing.T) {
	if nsgotest.Target() == "" {
		t.Skip("run with nsgo test -target")
	}
	checkCanvasImageSize(t, core.ShaderPaint{})
}

// TestCanvasImageSizeShaded does the same through a shader, which reads the image itself.
func TestCanvasImageSizeShaded(t *testing.T) {
	requireCanvasShading(t)
	checkCanvasImageSize(t, core.MustCompileShader(canvastest.ImageSizeShader).Paint(nil))
}

func checkCanvasImageSize(t *testing.T, paint core.ShaderPaint) {
	t.Helper()
	target := nsgotest.Target()
	if target == "harmonyos" {
		t.Skip("HarmonyOS's canvases do not read an image's Size yet (#7028)")
	}
	names := []string{"encoded", "pixels", "compressed", "offscreen"}
	if target == "android" {
		names = names[:3] // its canvases draw no offscreen images yet
	}
	var scope *core.Scope
	app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
		scope = cx
		encoded, pixels, compressed := canvastest.ImageSizeSource(true), canvastest.ImageSizeSource(false), canvastest.ImageSizeCompressedSource()
		offscreen := cx.NewOffscreenImage(canvastest.ImageSizeOffscreen, 1, canvastest.DrawImageSizePicture)
		var canvases []core.Node
		for _, name := range names {
			canvases = append(canvases, core.Canvas{
				TestID: name,
				Style:  core.Style{Width: core.Pt(canvastest.ImageSizeWidth), Height: core.Pt(canvastest.ImageSizeHeight)},
				Draw: func(d *core.Drawing, size core.Size) {
					src := map[string]core.ImageSource{"encoded": encoded, "pixels": pixels, "compressed": compressed, "offscreen": offscreen.Source()}[name]
					canvastest.DrawImageSizeSample(d, src, paint, float32(size.Width), float32(size.Height))
				},
			})
		}
		// Two to a row, which fits the 640 by 480 desktop of a virtual machine with no display device.
		return core.View{Style: core.Style{Background: core.RGB(0xffffff), Width: core.Pct(100), Height: core.Pct(100), Direction: core.Row, Wrap: core.Wrap, AlignContent: core.AlignStart}, Children: canvases}
	}, nsgotest.Size(2*canvastest.ImageSizeWidth, 2*canvastest.ImageSizeHeight))

	var scale float32
	app.Post(func() { scale = scope.Env().PixelRatio() })
	app.Settle()
	for deadline := time.Now().Add(5 * time.Second); ; time.Sleep(10 * time.Millisecond) {
		var failed []string
		img := app.Capture()
		for _, name := range names {
			for _, f := range canvastest.CheckImageSizeSample(img, app.Find("id:"+name).Bounds().Origin, scale) {
				failed = append(failed, name+": "+f)
			}
		}
		if len(failed) == 0 {
			return
		}
		if time.Now().After(deadline) {
			for _, f := range failed {
				t.Error(f)
			}
			return
		}
	}
}
