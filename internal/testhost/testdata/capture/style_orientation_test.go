package capture_test

import (
	"context"
	"errors"
	"fmt"
	"image"
	"math"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/internal/exif/exiftest"
	"github.com/nsgo-dev/nsgo/nsgotest"
)

// TestStyleImagesUpright shows a picture stored in each EXIF orientation, in every format, in an Image at its natural size, in one smaller than its file, which decodes at less than its size, and on a canvas: each is upright, and everything that tells its size agrees.
func TestStyleImagesUpright(t *testing.T) {
	target := nsgotest.Target()
	if target == "" || target == "harmonyos" {
		t.Skip("run with nsgo test -target, on a target whose images turn")
	}
	const large = 8 // times the picture's size: decoders shrink it to its view
	size := core.Size{Width: exiftest.Width, Height: exiftest.Height}
	type picture struct {
		name        string
		data, large []byte
		file        core.ImageSource // large, as a file where there are any
	}
	var pictures []picture
	for _, format := range exiftest.Formats {
		webp := strings.HasSuffix(format, "webp")
		if webp && target == "web" {
			continue // Chromium leaves a WebP as it is stored
		}
		for turn := 1; turn <= 8; turn++ {
			p := picture{name: fmt.Sprint(format, "-", turn), data: exiftest.Encode(format, turn)}
			p.large = p.data
			if !webp {
				p.large = exiftest.WithOrientation(exiftest.EncodeStored(format, exiftest.Width*large, exiftest.Height*large, turn), turn)
			}
			p.file = core.ImageSource{Data: p.large}
			if target != "web" {
				path := filepath.Join(t.TempDir(), "image")
				if err := os.WriteFile(path, p.large, 0o600); err != nil {
					t.Fatal(err)
				}
				p.file = core.ImageSource{URI: path}
			}
			pictures = append(pictures, p)
		}
	}
	loaded, sizes, fileSizes := map[string]core.Size{}, map[string]core.Size{}, map[string]core.Size{}
	var ratio float32
	app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
		ratio = cx.Env().PixelRatio()
		row := func(node func(p picture) core.Node) core.Node {
			var nodes []core.Node
			for _, p := range pictures {
				nodes = append(nodes, node(p))
			}
			return core.View{Style: core.Style{Direction: core.Row, Wrap: core.Wrap, AlignItems: core.AlignStart, Gap: 4}, Children: nodes}
		}
		for _, p := range pictures {
			if _, asked := sizes[p.name]; !asked {
				sizes[p.name] = core.Size{}
				ask := func(into map[string]core.Size, src core.ImageSource) {
					cx.ImageSize(src, func(s core.Size, err error) {
						if err != nil {
							t.Errorf("%s: ImageSize: %v", p.name, err)
						}
						into[p.name] = s
					})
				}
				ask(sizes, core.ImageSource{Data: p.data})
				ask(fileSizes, p.file)
			}
		}
		return core.View{Style: core.Style{Width: core.Pct(100), Height: core.Pct(100), Padding: core.All(4), Gap: 4, Background: core.RGB(0xffffff)}, Children: []core.Node{
			row(func(p picture) core.Node {
				return core.Image{TestID: "natural-" + p.name, Source: core.ImageSource{Data: p.data}, ResizeMode: core.Center,
					Style:  core.Style{Width: core.Pt(exiftest.Width), Height: core.Pt(exiftest.Height)},
					OnLoad: func(s core.Size) { loaded[p.name] = s }}
			}),
			row(func(p picture) core.Node {
				return core.Image{TestID: "fitted-" + p.name, Source: p.file, ResizeMode: core.Contain,
					Style: core.Style{Width: core.Pt(20), Height: core.Pt(30)}}
			}),
			core.Canvas{TestID: "canvas", Style: core.Style{Width: core.Pt(8 * 24), Height: core.Pt(4 * 34)}, Draw: func(d *core.Drawing, _ core.Size) {
				for i, p := range pictures {
					d.DrawImage(core.ImageSource{Data: p.data}, float32(i%8*24), float32(i/8*34))
				}
			}},
		}}
	}, nsgotest.Size(220, 440))

	var bad []string
	for deadline := time.Now().Add(15 * time.Second); ; time.Sleep(50 * time.Millisecond) {
		app.Settle()
		bad = nil
		shot := app.Capture()
		check := func(what string, r core.Bounds) {
			px := func(p core.Points) int { return int(math.Round(float64(float32(p) * ratio))) }
			at := image.Rect(px(r.Origin.X), px(r.Origin.Y), px(r.Origin.X+r.Size.Width), px(r.Origin.Y+r.Size.Height)).Add(shot.Bounds().Min)
			if wrong := exiftest.CheckIn(shot, at); wrong != "" {
				bad = append(bad, what+": "+wrong)
			}
		}
		canvas := app.Find("id:canvas").Bounds().Origin
		for i, p := range pictures {
			check(p.name+": a view at its natural size", app.Find("id:natural-"+p.name).Bounds())
			check(p.name+": a smaller view of a file", app.Find("id:fitted-"+p.name).Bounds())
			check(p.name+": a canvas", core.Bounds{Origin: core.Point{X: canvas.X + core.Points(i%8*24), Y: canvas.Y + core.Points(i/8*34)}, Size: size})
		}
		app.Post(func() {
			for _, p := range pictures {
				if loaded[p.name] != size || sizes[p.name] != size {
					bad = append(bad, fmt.Sprintf("%s: OnLoad reports %v and ImageSize %v, want %v", p.name, loaded[p.name], sizes[p.name], size))
				}
				if s := fileSizes[p.name]; s.Width <= 0 || s.Width*exiftest.Height != s.Height*exiftest.Width {
					bad = append(bad, fmt.Sprintf("%s: a file's ImageSize is %v, not upright", p.name, s))
				}
			}
		})
		app.Settle()
		if len(bad) == 0 || time.Now().After(deadline) {
			break
		}
	}
	slices.Sort(bad)
	if len(bad) > 0 {
		t.Error(strings.Join(bad, "\n"))
	}

	for _, p := range pictures {
		w, h, err := core.ProbeImage(context.Background(), p.data)
		if errors.Is(err, core.ErrImageDecodeUnsupported) {
			break
		}
		if err != nil || w != exiftest.Width || h != exiftest.Height {
			t.Errorf("%s: ProbeImage = %d, %d, %v", p.name, w, h, err)
		}
		for _, edge := range []int{0, exiftest.Height * 2} {
			img, err := core.DecodeImage(context.Background(), p.large, core.DecodeImageOptions{MaxEdge: edge})
			if err != nil {
				t.Errorf("%s: DecodeImage: %v", p.name, err)
			} else if wrong := exiftest.Check(img.Image); wrong != "" {
				t.Errorf("%s: DecodeImage at most %d: %s", p.name, edge, wrong)
			}
		}
	}
}
