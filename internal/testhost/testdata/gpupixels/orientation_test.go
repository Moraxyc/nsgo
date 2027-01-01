package gpupixels_test

import (
	"bytes"
	"fmt"
	"image"
	"image/color"
	"image/png"
	"testing"
	"time"

	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/gpu"
	"github.com/nsgo-dev/nsgo/internal/exif/exiftest"
	"github.com/nsgo-dev/nsgo/nsgotest"
)

// upright is a picture 3 by 2 pixels, no two alike, with transparent ones.
var upright = [2][3]color.NRGBA{
	{{255, 0, 0, 255}, {200, 100, 50, 128}, {10, 20, 30, 64}},
	{{0, 0, 255, 255}, {64, 192, 128, 192}, {240, 120, 60, 128}},
}

// storedPNG returns the picture as a camera held at an EXIF orientation stores it.
func storedPNG(turn int) []byte {
	w, h := 3, 2
	if turn >= 5 {
		w, h = h, w
	}
	m := image.NewNRGBA(image.Rect(0, 0, w, h))
	for y := range h {
		for x := range w {
			// The picture's row and column that hold stored row y and column x.
			at := [...][2]int{1: {y, x}, {y, w - 1 - x}, {h - 1 - y, w - 1 - x}, {h - 1 - y, x}, {x, y}, {x, h - 1 - y}, {w - 1 - x, h - 1 - y}, {w - 1 - x, y}}[turn]
			m.SetNRGBA(x, y, upright[at[0]][at[1]])
		}
	}
	var b bytes.Buffer
	if err := png.Encode(&b, m); err != nil {
		panic(err)
	}
	return exiftest.WithOrientation(b.Bytes(), turn)
}

// TestTextureFromSourceUpright reads back textures made from a picture with transparency in every EXIF orientation, premultiplied and straight, from bytes and from the app's resources (#7087).
func TestTextureFromSourceUpright(t *testing.T) {
	type loaded struct {
		name string
		mode gpu.AlphaMode
		w, h uint32
		data []byte
		err  error
	}
	sources := map[string]core.ImageSource{}
	if nsgotest.Target() != "" { // headless tests have no resources
		sources["asset 6"] = core.Src("asset:orientation6.png")
	}
	for turn := 1; turn <= 8; turn++ {
		sources[fmt.Sprint("bytes ", turn)] = core.ImageSource{Data: storedPNG(turn)}
	}
	want := 2 * len(sources)
	results := make(chan loaded, want+16)
	var supported bool
	app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
		supported = cx.Env().SupportsGPU()
		return gpu.View(cx, gpu.ViewProps{
			Style: core.Style{Width: core.Pt(50), Height: core.Pt(50)},
			OnReady: func(dev *gpu.Device) {
				t.Logf("%+v", dev.Adapter())
				for name, src := range sources {
					for _, mode := range []gpu.AlphaMode{gpu.AlphaPremultiplied, gpu.AlphaStraight} {
						r := loaded{name: name, mode: mode}
						dev.CreateTextureFromSource(cx, src, gpu.TextureDesc{
							Format: gpu.FormatRGBA8Unorm, AlphaMode: mode,
							Usage: gpu.TextureSampled | gpu.TextureCopySrc | gpu.TextureCopyDst | gpu.TextureRenderAttachment,
						}, func(tex *gpu.Texture, err error) {
							if err != nil {
								r.err = err
								results <- r
								return
							}
							r.w, r.h = tex.Desc().Width, tex.Desc().Height
							dev.ReadTexture(tex, gpu.TextureRegion{Width: r.w, Height: r.h}, func(data []byte, err error) {
								r.data, r.err = bytes.Clone(data), err
								results <- r
							})
						})
					}
				}
			},
			OnFrame: func(f *gpu.Frame) { f.Submit() },
			OnError: func(err gpu.Error) { results <- loaded{name: "view", err: err} },
		})
	}, nsgotest.Size(300, 200), nsgotest.Measure())
	if !supported {
		t.Skip("no GPU device here")
	}
	app.WaitUntil(20*time.Second, func() bool { return len(results) >= want })
	for range want {
		r := <-results
		if r.err != nil || r.w != 3 || r.h != 2 || len(r.data) < 24 {
			t.Errorf("%s, alpha %d: %d×%d, %d bytes, %v", r.name, r.mode, r.w, r.h, len(r.data), r.err)
			continue
		}
		for i := range 6 {
			c := upright[i/3][i%3]
			p := [4]byte{c.R, c.G, c.B, c.A}
			if r.mode == gpu.AlphaPremultiplied {
				q := color.RGBAModel.Convert(c).(color.RGBA)
				p = [4]byte{q.R, q.G, q.B, q.A}
			}
			got := r.data[4*i : 4*i+4]
			for ch := range p {
				if d := int(got[ch]) - int(p[ch]); d < -2 || d > 2 {
					t.Errorf("%s, alpha %d: pixel %d,%d is %v, want %v", r.name, r.mode, i%3, i/3, got, p)
					break
				}
			}
		}
	}
}
