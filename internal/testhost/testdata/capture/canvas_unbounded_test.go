package capture_test

import (
	"image/color"
	"testing"
	"time"

	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/internal/platform/canvastest"
	"github.com/nsgo-dev/nsgo/nsgotest"
)

// TestCanvasUnboundedClearsTheClip draws a small shape of each kind with the operators that clear around what is drawn: they clear the whole clip, not only the shape's bounds, and leave what is outside the clip. A window may record a canvas before it paints, which RenderDrawing does not.
func TestCanvasUnboundedClearsTheClip(t *testing.T) {
	target := nsgotest.Target()
	switch target {
	case "":
		t.Skip("run with nsgo test -target")
	case "harmonyos":
		t.Skip("HarmonyOS's canvases were not checked (#7134)")
	}
	const cell, clip, side = 40, 32, 10
	background, red := core.RGB(0x2040e0), core.RGB(0xe62828)
	src := canvastest.AtlasAsOneSource(false)
	shapes := []struct {
		name string
		draw func(d *core.Drawing, x, y float32)
	}{
		{"FillRect", func(d *core.Drawing, x, y float32) { d.FillRect(x, y, side, side) }},
		{"Fill", func(d *core.Drawing, x, y float32) {
			d.BeginPath().Arc(x+side/2, y+side/2, side/2, 0, 7, false).Fill()
		}},
		{"DrawImageFrom", func(d *core.Drawing, x, y float32) { d.DrawImageFrom(src, 0, 0, side, side, x, y, side, side) }},
	}
	// Whether the shape shows red where it is, over the opaque background.
	operators := []struct {
		op  core.CompositeOp
		red bool
	}{{core.CompositeCopy, true}, {core.CompositeSourceIn, true}, {core.CompositeSourceOut, false}, {core.CompositeDestinationIn, false}, {core.CompositeDestinationAtop, false}}
	size := core.Size{Width: cell * core.Points(len(operators)), Height: cell * core.Points(len(shapes))}
	var scope *core.Scope
	app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
		scope = cx
		return core.View{Style: core.Style{Background: core.RGB(0xffffff), Width: core.Pct(100), Height: core.Pct(100)}, Children: []core.Node{core.Canvas{
			TestID: "canvas", Style: core.Style{Width: core.Pt(size.Width), Height: core.Pt(size.Height)},
			Draw: func(d *core.Drawing, _ core.Size) {
				d.SetFillColor(background).FillRect(0, 0, float32(size.Width), float32(size.Height))
				for i, s := range shapes {
					for j, o := range operators {
						x, y := float32(j*cell), float32(i*cell)
						d.Save().BeginPath().Rect(x, y, clip, clip).Clip().SetFillColor(red).SetComposite(o.op)
						s.draw(d, x+2, y+2)
						d.Restore()
					}
				}
			}}}}
	}, nsgotest.Size(size.Width, size.Height))
	var scale float32
	app.Post(func() { scale = scope.Env().PixelRatio() })
	app.Settle()

	like := func(got color.Color, want core.Color) bool {
		r, g, b, _ := got.RGBA()
		wr, wg, wb, _ := want.Components()
		near := func(v uint32, w float64) bool { d := float64(v>>8) - 255*w; return d > -40 && d < 40 }
		return near(r, wr) && near(g, wg) && near(b, wb)
	}
	for deadline := time.Now().Add(5 * time.Second); ; time.Sleep(10 * time.Millisecond) {
		img, origin := app.Capture(), app.Find("id:canvas").Bounds().Origin
		failed := false
		for i, s := range shapes {
			for j, o := range operators {
				inside := background
				if o.red {
					inside = red
				} else if o.op == core.CompositeSourceOut {
					inside = core.RGB(0xffffff)
				}
				for _, spot := range []struct {
					name string
					x, y float32
					want core.Color
				}{{"in the shape", 7, 7, inside}, {"right of the shape", 26, 7, core.RGB(0xffffff)}, {"below the shape", 7, 26, core.RGB(0xffffff)}, {"outside the clip", 36, 7, background}} {
					got := img.At(int((float32(origin.X)+float32(j*cell)+spot.x)*scale), int((float32(origin.Y)+float32(i*cell)+spot.y)*scale))
					if like(got, spot.want) {
						continue
					}
					failed = true
					if time.Now().After(deadline) {
						t.Errorf("%s under %s: %s is %v, want %v", s.name, o.op.Name(), spot.name, got, spot.want)
					}
				}
			}
		}
		if !failed || t.Failed() {
			return
		}
	}
}
