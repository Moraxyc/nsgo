package capture_test

import (
	"testing"
	"time"

	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/internal/platform/canvastest"
	"github.com/nsgo-dev/nsgo/nsgotest"
)

// TestCanvasAtlasAsOne draws atlases of two sprites with the operators that clear around what is drawn, which their sprites meet as one drawing (#7134).
func TestCanvasAtlasAsOne(t *testing.T) {
	target := nsgotest.Target()
	switch target {
	case "":
		t.Skip("run with nsgo test -target")
	case "harmonyos":
		t.Skip("HarmonyOS's atlases were not checked (#7134)")
	}
	names := []string{"pixels", "compressed", "offscreen"}
	if target == "android" {
		names = names[:2] // its canvases draw no offscreen images yet
	}
	var scope *core.Scope
	app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
		scope = cx
		sources := map[string]core.ImageSource{"pixels": canvastest.AtlasAsOneSource(false), "compressed": canvastest.AtlasAsOneSource(true),
			"offscreen": cx.NewOffscreenImage(canvastest.AtlasAsOneOffscreen, 1, canvastest.DrawAtlasAsOnePicture).Source()}
		var canvases []core.Node
		for _, name := range names {
			canvases = append(canvases, core.Canvas{
				TestID: name,
				Style:  core.Style{Width: core.Pt(canvastest.AtlasAsOneWidth), Height: core.Pt(canvastest.AtlasAsOneHeight)},
				Draw:   func(d *core.Drawing, _ core.Size) { canvastest.DrawAtlasAsOneSample(d, sources[name]) },
			})
		}
		return core.View{Style: core.Style{Background: core.RGB(0xffffff), Width: core.Pct(100), Height: core.Pct(100)}, Children: canvases}
	}, nsgotest.Size(canvastest.AtlasAsOneWidth, 3*canvastest.AtlasAsOneHeight))

	var scale float32
	app.Post(func() { scale = scope.Env().PixelRatio() })
	app.Settle()
	for deadline := time.Now().Add(5 * time.Second); ; time.Sleep(10 * time.Millisecond) {
		var failed []string
		img := app.Capture()
		for _, name := range names {
			for _, f := range canvastest.CheckAtlasAsOneSample(img, app.Find("id:"+name).Bounds().Origin, scale) {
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
