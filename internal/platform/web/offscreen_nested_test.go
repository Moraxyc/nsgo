//go:build js && wasm

package web

import (
	"syscall/js"
	"testing"
	"time"

	"github.com/nsgo-dev/nsgo/internal/driver"
	"github.com/nsgo-dev/nsgo/internal/platform/canvastest"
)

// An offscreen drawing of another one is drawn again once the images inside the inner one have loaded.
func TestNestedOffscreenWaitsForInnerImages(t *testing.T) {
	doc := js.Global().Get("document")
	if !doc.Truthy() {
		t.Skip("run with nsgo test -target web")
	}
	s := &surface{doc: doc}
	s.EnableOffscreen()
	v := &view{id: 1}
	size := driver.Size{Width: 4, Height: 4}
	picture := driver.ImageSource{Data: canvastest.RedPNG()}
	source := func(off *driver.OffscreenCanvas) driver.ImageSource {
		return driver.ImageSource{Offscreen: off, Version: off.Version, Size: size}
	}
	off := func(id uint64, src driver.ImageSource) *driver.OffscreenCanvas {
		d := &driver.Drawing{}
		return &driver.OffscreenCanvas{ID: id, Version: 1, Size: size, Drawing: d.DrawImageIn(src, 0, 0, 4, 4)}
	}
	outer := off(3, source(off(2, source(off(1, picture)))))
	red := func() bool {
		canvas, _, ok := s.offscreenCanvas(outer, v)
		if !ok {
			t.Fatal("the offscreen drawing has no canvas")
		}
		px := canvas.Call("getContext", "2d").Call("getImageData", 2, 2, 1, 1).Get("data")
		return px.Index(0).Int() > 200 && px.Index(3).Int() == 255
	}
	if red() {
		t.Fatal("the picture was there before it loaded")
	}
	for deadline := time.Now().Add(10 * time.Second); !s.loadImage(picture, v).loaded; time.Sleep(5 * time.Millisecond) {
		if time.Now().After(deadline) {
			t.Fatal("timed out waiting for the picture")
		}
	}
	if !red() {
		t.Fatal("the outer drawing kept the hole left while the picture loaded")
	}
	if s.offscreenWaits(source(outer)) {
		t.Fatal("the finished drawing would be drawn again on every paint")
	}
}

// An image that masks what is below it masks all of it until it loads, rather than letting the unmasked drawing show.
func TestLoadingImagesMaskEverything(t *testing.T) {
	doc := js.Global().Get("document")
	if !doc.Truthy() {
		t.Skip("run with nsgo test -target web")
	}
	picture := driver.ImageSource{URI: "https://example.invalid/never-loads.png"}
	size := driver.Size{Width: 4, Height: 4}
	sprite := []driver.AtlasSprite{{Rect: driver.Bounds{Size: driver.Size{Width: 2, Height: 2}}, Transform: driver.AtlasTransform{A: 1, D: 1}, Color: 0xffffffff}}
	masks := map[string]func(*driver.Drawing){
		"image": func(d *driver.Drawing) { d.DrawImageIn(picture, 0, 0, 4, 4) },
		"atlas": func(d *driver.Drawing) { d.DrawAtlas(picture, sprite) },
	}
	alphas := map[driver.CompositeOp]int{driver.CompositeDestinationIn: 0, driver.CompositeCopy: 0, driver.CompositeSourceOver: 255, driver.CompositeMultiply: 255}
	for name, draw := range masks {
		for op, want := range alphas {
			s := &surface{doc: doc}
			s.EnableOffscreen()
			d := driver.NewDrawing(nil)
			d.SetFillColor(driver.RGB(0)).FillRect(0, 0, 4, 4).SetComposite(op)
			draw(d)
			canvas, _, ok := s.offscreenCanvas(&driver.OffscreenCanvas{ID: 1, Version: 1, Size: size, Drawing: d}, &view{id: 1})
			if !ok {
				t.Fatal("the offscreen drawing has no canvas")
			}
			if got := canvas.Call("getContext", "2d").Call("getImageData", 2, 2, 1, 1).Get("data").Index(3).Int(); got != want {
				t.Errorf("%s, %s: the fill below has alpha %d while the image loads, want %d", name, op.Name(), got, want)
			}
		}
	}
}
