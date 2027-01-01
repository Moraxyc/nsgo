package capture_test

import (
	"testing"
	"time"

	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/internal/platform/canvastest"
	"github.com/nsgo-dev/nsgo/nsgotest"
)

// TestNestedOffscreenImage draws an offscreen drawing of an offscreen drawing of an encoded picture, which shows up once the picture has loaded.
func TestNestedOffscreenImage(t *testing.T) {
	switch nsgotest.Target() {
	case "":
		t.Skip("run with nsgo test -target")
	case "android":
		t.Skip("Android's canvases draw no offscreen images yet")
	case "harmonyos":
		t.Skip("HarmonyOS's canvases draw only images from bytes or the app's resources yet")
	}
	const side = 40
	size := core.Size{Width: side, Height: side}
	picture := core.ImageSource{Data: canvastest.RedPNG()}
	var scope *core.Scope
	app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
		scope = cx
		inner := cx.NewOffscreenImage(size, 1, func(d *core.Drawing) { d.DrawImageIn(picture, 0, 0, side, side) })
		outer := cx.NewOffscreenImage(size, 1, func(d *core.Drawing) { d.DrawImageIn(inner.Source(), 0, 0, side, side) })
		return core.Canvas{
			TestID: "nested",
			Style:  core.Style{Width: core.Pt(side), Height: core.Pt(side)},
			Draw:   func(d *core.Drawing, _ core.Size) { d.DrawImageIn(outer.Source(), 0, 0, side, side) },
		}
	}, nsgotest.Size(120, 120))
	var scale float32
	app.Post(func() { scale = scope.Env().PixelRatio() })
	app.Settle()
	origin := app.Find("id:nested").Bounds().Origin
	at := func(v core.Points) int { return int(float32(v+side/2) * scale) }
	for deadline := time.Now().Add(5 * time.Second); ; time.Sleep(10 * time.Millisecond) {
		r, g, b, _ := app.Capture().At(at(origin.X), at(origin.Y)).RGBA()
		if r>>8 > 180 && g>>8 < 90 && b>>8 < 90 {
			return
		}
		if time.Now().After(deadline) {
			t.Fatalf("the picture inside the nested drawings is missing: rgb %d %d %d", r>>8, g>>8, b>>8)
		}
	}
}
