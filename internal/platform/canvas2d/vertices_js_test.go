//go:build js && wasm

package canvas2d

import (
	"image"
	"syscall/js"
	"testing"

	"github.com/nsgo-dev/nsgo/internal/driver"
	"github.com/nsgo-dev/nsgo/internal/platform/canvasmesh"
)

// meshRig is a context and a mesh canvas that log what a player asks of them: "make" and "put" for the mesh canvas's ImageData, "size" for its sides set and "draw" for the context's drawImage.
type meshRig struct{ ctx, canvas, log js.Value }

// newMeshRig returns a rig whose context tells its transform when transforms is set, as some mini programs' do not.
func newMeshRig(transforms bool) meshRig {
	rig := js.Global().Get("Function").New("transforms", `
		const log = [], saved = [];
		let m = [1, 0, 0, 1, 0, 0];
		const ctx = {
			shadowOffsetX: 0, shadowOffsetY: 0, shadowBlur: 0, globalCompositeOperation: "source-over",
			save() { saved.push(m) }, restore() { m = saved.pop() ?? m },
			beginPath() {}, rect() {}, clip() {},
			translate(x, y) { m = [...m.slice(0, 4), m[4] + x, m[5] + y] },
			drawImage() { log.push("draw") },
		};
		if (transforms) ctx.getTransform = () => ({ a: m[0], b: m[1], c: m[2], d: m[3], e: m[4], f: m[5] });
		const mesh = {
			createImageData(w, h) { log.push("make " + w + "x" + h); return { data: new Uint8ClampedArray(w * h * 4) } },
			putImageData(d, x, y, dx, dy, w, h) { log.push("put " + w + "x" + h) },
		};
		const canvas = {
			getContext() { return mesh },
			set width(v) { log.push("size"); this.w = v }, get width() { return this.w ?? 0 },
			set height(v) { this.h = v }, get height() { return this.h ?? 0 },
		};
		return { ctx, canvas, log };
	`).Invoke(transforms)
	return meshRig{rig.Get("ctx"), rig.Get("canvas"), rig.Get("log")}
}

// play plays draw into 100 by 80 pixels and returns the log.
func (r meshRig) play(draw func(d *driver.Drawing)) string {
	r.log.Set("length", 0)
	d := driver.NewDrawing(nil)
	draw(d)
	p := NewPlayer(r.ctx, 1, 100)
	p.Within(0, 0, 100, 80)
	p.Drawing = d
	p.MeshCanvas = func() js.Value { return r.canvas }
	p.Texture = func(src driver.ImageSource) canvasmesh.Texture { return canvasmesh.RGBA(src.Pixels, src.Size) }
	for i := range d.Ops {
		p.Play(&d.Ops[i])
	}
	return r.log.Call("join", ", ").String()
}

// triangle draws half of a square of side points at x, y.
func triangle(d *driver.Drawing, x, y, side driver.Points) {
	d.DrawVertices(driver.ImageSource{Pixels: image.NewRGBA(image.Rect(0, 0, 1, 1))}, []driver.CanvasVertex{
		{Position: driver.Point{X: x, Y: y}}, {Position: driver.Point{X: x + side, Y: y}}, {Position: driver.Point{X: x, Y: y + side}},
	})
}

func TestMeshRasterLastsAcrossFrames(t *testing.T) {
	r := newMeshRig(true)
	frame := func(side driver.Points) string {
		return r.play(func(d *driver.Drawing) { triangle(d, 5, 5, side) })
	}
	if got, want := frame(40), "size, make 64x64, put 40x40, draw"; got != want {
		t.Errorf("the first frame did %q, want %q", got, want)
	}
	// A mesh that changes its size a little, as particles do, keeps the raster and its canvas.
	for _, side := range []driver.Points{41, 38} {
		if got := frame(side); got != "put 41x41, draw" && got != "put 38x38, draw" {
			t.Errorf("a frame of %v points did %q, want one write and one draw", side, got)
		}
	}
}

func TestMeshKeepsToTheClip(t *testing.T) {
	big := func(d *driver.Drawing) { triangle(d, -50, -50, 1000) }
	clip := func(d *driver.Drawing) *driver.Drawing { return d.BeginPath().Rect(10, 10, 20, 10).Clip() }
	for _, tc := range []struct {
		name       string
		transforms bool
		draw       func(*driver.Drawing)
		want       string
	}{
		{"canvas", true, big, "put 100x80, draw"},
		{"clip", true, func(d *driver.Drawing) { clip(d); big(d) }, "put 22x12, draw"},
		{"clip under another transform", true, func(d *driver.Drawing) { d.BeginPath().Rect(0, 0, 20, 10).Translate(9, 0).Clip(); big(d) }, "put 100x80, draw"},
		{"moved clip", true, func(d *driver.Drawing) { d.Translate(90, 0); clip(d); big(d) }, "put 1x12, draw"},
		{"restored clip", true, func(d *driver.Drawing) { clip(d.Save()).Restore(); big(d) }, "put 100x80, draw"},
		{"restore past the play's saves", true, func(d *driver.Drawing) { clip(d).Restore(); big(d) }, "put 100x80, draw"},
		{"disjoint clips", true, func(d *driver.Drawing) { clip(d).BeginPath().Rect(60, 10, 20, 10).Clip(); big(d) }, ""},
		{"beside the canvas", true, func(d *driver.Drawing) { triangle(d, 101, 0, 50) }, ""},
		{"no getTransform", false, func(d *driver.Drawing) { triangle(d, 80, 0, 50) }, "put 50x50, draw"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			r := newMeshRig(tc.transforms)
			got := r.play(tc.draw)
			// Sizing the canvas and making the ImageData come first.
			if i := len(got) - len(tc.want); i < 0 || got[i:] != tc.want || tc.want == "" && got != "" {
				t.Errorf("the player did %q, want %q", got, tc.want)
			}
		})
	}
}
