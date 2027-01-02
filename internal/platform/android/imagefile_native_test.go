//go:build android && nsgotest

package android

import (
	"bytes"
	"image"
	"image/color"
	"image/png"
	"os"
	"path/filepath"
	"sync/atomic"
	"testing"
	"time"

	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/internal/platform/imageload"
	"github.com/nsgo-dev/nsgo/internal/testhost"
)

// A local file's image view and canvas image reach Java as the file's path, and an APK asset's view as the asset's name (resources/imagefile.png, 5 by 7 pixels), which Java decodes itself: the views report the images' pixels, the canvas draws them, and their bytes never enter imageload's cache.
func TestImageFileDecodesInJava(t *testing.T) {
	const w, h = 37, 23
	blue := image.NewRGBA(image.Rect(0, 0, w, h))
	for y := range h {
		for x := range w {
			blue.SetRGBA(x, y, color.RGBA{B: 255, A: 255})
		}
	}
	var encoded bytes.Buffer
	if err := png.Encode(&encoded, blue); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(t.TempDir(), "blue.png")
	if err := os.WriteFile(path, encoded.Bytes(), 0o600); err != nil {
		t.Fatal(err)
	}
	src := core.ImageSource{URI: "file://" + path}
	imageload.Trim()
	var loaded, assetLoaded atomic.Pointer[core.Size]
	var failed atomic.Pointer[string]
	fail := func(err error) { message := err.Error(); failed.Store(&message) }
	window, err := testhost.Current().Open(func(cx *core.Scope) core.Node {
		return core.View{Style: core.Style{Width: core.Pct(100), Height: core.Pct(100)}, Children: []core.Node{
			core.Image{Source: src, Style: core.Style{Width: core.Pt(40), Height: core.Pt(40)},
				OnLoad: func(px core.Size) { loaded.Store(&px) }, OnError: fail},
			core.Image{Source: core.ImageSource{URI: "asset:imagefile.png"}, Style: core.Style{Width: core.Pt(40), Height: core.Pt(40)},
				OnLoad: func(px core.Size) { assetLoaded.Store(&px) }, OnError: fail},
			core.Canvas{Style: core.Style{FlexGrow: 1}, Draw: func(d *core.Drawing, size core.Size) {
				d.DrawImageIn(src, 0, 0, float32(size.Width), float32(size.Height))
			}},
		}}
	}, testhost.Options{})
	if err != nil {
		t.Fatal(err)
	}
	s := window.(*testSurface)
	s.Sync()
	if !s.s.imageFileCap.Load() {
		t.Fatal("the runtime does not advertise capImageFile")
	}
	assetOpensFromTheAPK(t, s.s, "imagefile.png")
	for deadline := time.Now().Add(5 * time.Second); loaded.Load() == nil || assetLoaded.Load() == nil; time.Sleep(10 * time.Millisecond) {
		if m := failed.Load(); m != nil {
			t.Fatalf("OnError: %s", *m)
		}
		if time.Now().After(deadline) {
			t.Fatal("the image views did not load")
		}
	}
	if got := *loaded.Load(); got.Width != w || got.Height != h {
		t.Fatalf("the file's OnLoad = %v, want %dx%d", got, w, h)
	}
	if got := *assetLoaded.Load(); got.Width != 5 || got.Height != 7 {
		t.Fatalf("the asset's OnLoad = %v, want 5x7", got)
	}
	for deadline := time.Now().Add(5 * time.Second); ; time.Sleep(10 * time.Millisecond) {
		data, err := s.Screenshot()
		if err != nil {
			t.Fatal(err)
		}
		shot, err := png.Decode(bytes.NewReader(data))
		if err != nil {
			t.Fatal(err)
		}
		b := shot.Bounds()
		c := color.NRGBAModel.Convert(shot.At(b.Dx()/2, b.Dy()*3/4)).(color.NRGBA)
		if c.R == 0 && c.G == 0 && c.B == 255 {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("canvas pixel %v, want the file's blue", c)
		}
	}
	if n := imageload.CacheSize(); n != 0 {
		t.Fatalf("imageload cached %d bytes of a file Java decodes", n)
	}
	// The reply's pixels follow its header in one array, which ended the app on Android 9 (#7054).
	for name, decode := range map[string]func() (core.DecodedImage, error){
		"file": func() (core.DecodedImage, error) {
			return core.DecodeImageFile(t.Context(), path, core.DecodeImageOptions{})
		},
		"bytes": func() (core.DecodedImage, error) {
			return core.DecodeImage(t.Context(), encoded.Bytes(), core.DecodeImageOptions{})
		},
	} {
		got, err := decode()
		if err != nil {
			t.Fatalf("decoding the %s: %v", name, err)
		}
		if got.Width != w || got.Height != h || !bytes.Equal(got.Image.Pix, blue.Pix) {
			t.Errorf("the decoded %s is %dx%d and does not hold the image's pixels", name, got.Width, got.Height)
		}
	}
}

// assetOpensFromTheAPK checks that the app's process reads ranges of a bundled file in its own APK, and that they are what AssetManager reads.
func assetOpensFromTheAPK(t *testing.T, s *surface, path string) {
	t.Helper()
	want, err := s.readAsset(t.Context(), path)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := imageload.OpenAPKAsset(path); err != nil {
		t.Errorf("OpenAPKAsset(%s): %v", path, err)
	}
	f, err := s.openAsset(t.Context(), path)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	got := make([]byte, 20)
	at := len(want) - len(got)
	if _, err := f.ReadRange(t.Context(), got, int64(at)); err != nil || !bytes.Equal(got, want[at:]) || f.Size() != int64(len(want)) {
		t.Errorf("the last bytes of %s = %x, %v, size %d; want %x, %d", path, got, err, f.Size(), want[at:], len(want))
	}
}
