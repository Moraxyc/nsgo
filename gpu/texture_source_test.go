package gpu_test

import (
	"bytes"
	"encoding/base64"
	"errors"
	"image"
	"image/color"
	"image/draw"
	"image/jpeg"
	"image/png"
	"net/url"
	"os"
	"path/filepath"
	"runtime"
	"testing"

	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/gpu"
	"github.com/nsgo-dev/nsgo/internal/driver"
	"github.com/nsgo-dev/nsgo/nsgotest"
)

func makeTestPatternNRGBA() *image.NRGBA {
	// 4x4 pattern with opaque, semi-transparent, and zero-alpha-with-RGB pixels.
	img := image.NewNRGBA(image.Rect(0, 0, 4, 4))
	pixels := [16]color.NRGBA{
		{255, 0, 0, 255}, {0, 255, 0, 255}, {0, 0, 255, 255}, {255, 255, 255, 255},
		{200, 100, 50, 128}, {64, 192, 128, 128}, {10, 20, 30, 64}, {240, 120, 60, 192},
		{200, 100, 50, 0}, {12, 34, 56, 0}, {0, 0, 0, 0}, {255, 128, 0, 255},
		{16, 32, 48, 255}, {80, 160, 240, 255}, {128, 128, 128, 255}, {42, 84, 126, 255},
	}
	for i, c := range pixels {
		img.SetNRGBA(i%4, i/4, c)
	}
	return img
}

func encodeTestPNG(t testing.TB, img image.Image) []byte {
	t.Helper()
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		t.Fatalf("png.Encode: %v", err)
	}
	return buf.Bytes()
}

func encodeTestJPEG(t testing.TB, img image.Image) []byte {
	t.Helper()
	var buf bytes.Buffer
	if err := jpeg.Encode(&buf, img, &jpeg.Options{Quality: 95}); err != nil {
		t.Fatalf("jpeg.Encode: %v", err)
	}
	return buf.Bytes()
}

func goPremulRGBA(t testing.TB, pngBytes []byte) *image.RGBA {
	t.Helper()
	m, _, err := image.Decode(bytes.NewReader(pngBytes))
	if err != nil {
		t.Fatalf("image.Decode: %v", err)
	}
	b := m.Bounds()
	out := image.NewRGBA(image.Rect(0, 0, b.Dx(), b.Dy()))
	draw.Draw(out, out.Rect, m, b.Min, draw.Src)
	return out
}

func assertPixelsClose(t testing.TB, label string, got, want []byte, maxDiff int) {
	t.Helper()
	if len(got) != len(want) {
		t.Fatalf("%s: len(got)=%d, want %d", label, len(got), len(want))
	}
	for i := range want {
		d := int(got[i]) - int(want[i])
		if d < 0 {
			d = -d
		}
		if d > maxDiff {
			px := i / 4
			ch := i % 4
			t.Fatalf("%s: pixel %d channel %d = %d, want %d (diff %d > %d); got=%v want=%v",
				label, px, ch, got[i], want[i], d, maxDiff, got[px*4:px*4+4], want[px*4:px*4+4])
		}
	}
}

func TestCreateTextureFromSourceSoftware(t *testing.T) {
	r := gpu.NewSoftwareRenderer(16, 16, gpu.FormatUndefined)
	defer r.Close()
	dev := r.Device()

	pattern := makeTestPatternNRGBA()
	pngBytes := encodeTestPNG(t, pattern)
	wantPremul := goPremulRGBA(t, pngBytes)

	// 1. Data PNG, default premultiplied FormatRGBA8Unorm.
	var tex *gpu.Texture
	var loadErr error
	dev.CreateTextureFromSource(nil, core.ImageSource{Data: pngBytes}, gpu.TextureDesc{
		Label: "png-premul",
		Usage: gpu.TextureSampled | gpu.TextureCopySrc | gpu.TextureCopyDst,
	}, func(got *gpu.Texture, err error) {
		tex, loadErr = got, err
	})
	if loadErr != nil || tex == nil {
		t.Fatalf("CreateTextureFromSource PNG premul: tex=%v err=%v", tex, loadErr)
	}
	if desc := tex.Desc(); desc.Width != 4 || desc.Height != 4 || desc.MipLevels != 1 || desc.Format != gpu.FormatRGBA8Unorm {
		t.Fatalf("unexpected desc = %+v", desc)
	}
	var read []byte
	dev.ReadTexture(tex, gpu.TextureRegion{}, func(rgba []byte, err error) {
		if err != nil {
			t.Fatalf("ReadTexture: %v", err)
		}
		read = rgba
	})
	assertPixelsClose(t, "software premul RGBA8Unorm", read, wantPremul.Pix, 0)

	// 2. sRGB format + mipmap generation (full chain: 4x4 -> 2x2 -> 1x1).
	var srgbTex *gpu.Texture
	dev.CreateTextureFromSource(nil, core.ImageSource{Data: pngBytes}, gpu.TextureDesc{
		Format:          gpu.FormatRGBA8UnormSRGB,
		Usage:           gpu.TextureSampled | gpu.TextureCopySrc | gpu.TextureCopyDst,
		GenerateMipmaps: true,
	}, func(got *gpu.Texture, err error) {
		if err != nil {
			t.Fatalf("CreateTextureFromSource sRGB+mips: %v", err)
		}
		srgbTex = got
	})
	if desc := srgbTex.Desc(); desc.Format != gpu.FormatRGBA8UnormSRGB || desc.MipLevels != 3 {
		t.Fatalf("sRGB+mips desc = %+v, want FormatRGBA8UnormSRGB MipLevels=3", desc)
	}
	dev.ReadTexture(srgbTex, gpu.TextureRegion{MipLevel: 0}, func(rgba []byte, err error) {
		if err != nil {
			t.Fatalf("ReadTexture sRGB mip 0: %v", err)
		}
		assertPixelsClose(t, "software premul sRGB mip 0", rgba, wantPremul.Pix, 0)
	})
	dev.ReadTexture(srgbTex, gpu.TextureRegion{MipLevel: 2}, func(rgba []byte, err error) {
		if err != nil {
			t.Fatalf("ReadTexture sRGB mip 2: %v", err)
		}
		if len(rgba) != 4 {
			t.Fatalf("mip 2 len = %d, want 4", len(rgba))
		}
	})

	// 3. Straight alpha preserves RGB even where alpha == 0.
	var straightTex *gpu.Texture
	dev.CreateTextureFromSource(nil, core.ImageSource{Data: pngBytes}, gpu.TextureDesc{
		AlphaMode: gpu.AlphaStraight,
		Usage:     gpu.TextureSampled | gpu.TextureCopySrc | gpu.TextureCopyDst,
	}, func(got *gpu.Texture, err error) {
		if err != nil {
			t.Fatalf("CreateTextureFromSource straight: %v", err)
		}
		straightTex = got
	})
	dev.ReadTexture(straightTex, gpu.TextureRegion{}, func(rgba []byte, err error) {
		if err != nil {
			t.Fatalf("ReadTexture straight: %v", err)
		}
		assertPixelsClose(t, "software straight alpha", rgba, pattern.Pix, 0)
	})

	// 4. Data JPEG parity.
	jpgBytes := encodeTestJPEG(t, pattern)
	wantJPG := goPremulRGBA(t, jpgBytes)
	var jpgTex *gpu.Texture
	dev.CreateTextureFromSource(nil, core.ImageSource{Data: jpgBytes}, gpu.TextureDesc{
		Usage: gpu.TextureSampled | gpu.TextureCopySrc | gpu.TextureCopyDst,
	}, func(got *gpu.Texture, err error) {
		if err != nil {
			t.Fatalf("CreateTextureFromSource JPEG: %v", err)
		}
		jpgTex = got
	})
	dev.ReadTexture(jpgTex, gpu.TextureRegion{}, func(rgba []byte, err error) {
		if err != nil {
			t.Fatalf("ReadTexture JPEG: %v", err)
		}
		assertPixelsClose(t, "software JPEG", rgba, wantJPG.Pix, 0)
	})

	// 5. data: URI and file: URI.
	dataURI := "data:image/png;base64," + base64.StdEncoding.EncodeToString(pngBytes)
	var dataTex *gpu.Texture
	dev.CreateTextureFromSource(nil, core.Src(dataURI), gpu.TextureDesc{
		Usage: gpu.TextureSampled | gpu.TextureCopySrc | gpu.TextureCopyDst,
	}, func(got *gpu.Texture, err error) {
		if err != nil {
			t.Fatalf("CreateTextureFromSource data URI: %v", err)
		}
		dataTex = got
	})
	dev.ReadTexture(dataTex, gpu.TextureRegion{}, func(rgba []byte, err error) {
		assertPixelsClose(t, "software data URI", rgba, wantPremul.Pix, 0)
	})

	tmpFile := filepath.Join(t.TempDir(), "tex.png")
	if err := os.WriteFile(tmpFile, pngBytes, 0o600); err != nil {
		t.Fatal(err)
	}
	var fileTex *gpu.Texture
	dev.CreateTextureFromSource(nil, core.Src(driver.CanonicalFileURL(tmpFile, runtime.GOOS == "windows")), gpu.TextureDesc{
		Usage: gpu.TextureSampled | gpu.TextureCopySrc | gpu.TextureCopyDst,
	}, func(got *gpu.Texture, err error) {
		if err != nil {
			t.Fatalf("CreateTextureFromSource file URI: %v", err)
		}
		fileTex = got
	})
	dev.ReadTexture(fileTex, gpu.TextureRegion{}, func(rgba []byte, err error) {
		assertPixelsClose(t, "software file URI", rgba, wantPremul.Pix, 0)
	})

	// A URL naming another host must not open the file of that path here. Windows reads it as a share, which the reserved .invalid host never has.
	local, err := url.Parse(driver.CanonicalFileURL(tmpFile, runtime.GOOS == "windows"))
	if err != nil {
		t.Fatal(err)
	}
	local.Host = "server.invalid"
	dev.CreateTextureFromSource(nil, core.Src(local.String()), gpu.TextureDesc{}, func(got *gpu.Texture, err error) {
		if got != nil || !errors.Is(err, core.ImageNetwork) {
			t.Errorf("CreateTextureFromSource of %s = %v, %v, want ImageNetwork", local, got, err)
		}
	})

	// 6. Pixels source keeps synchronous path and supports mipmap generation.
	var pixTex *gpu.Texture
	dev.CreateTextureFromSource(nil, core.ImageSource{Pixels: wantPremul}, gpu.TextureDesc{
		Usage:           gpu.TextureSampled | gpu.TextureCopySrc | gpu.TextureCopyDst,
		GenerateMipmaps: true,
	}, func(got *gpu.Texture, err error) {
		if err != nil {
			t.Fatalf("CreateTextureFromSource Pixels: %v", err)
		}
		pixTex = got
	})
	if pixTex == nil || pixTex.Desc().MipLevels != 3 {
		t.Fatalf("Pixels texture = %v, want MipLevels=3", pixTex)
	}
	dev.ReadTexture(pixTex, gpu.TextureRegion{}, func(rgba []byte, err error) {
		assertPixelsClose(t, "software Pixels", rgba, wantPremul.Pix, 0)
	})

	// 7. Error classification: missing file -> core.ImageNetwork, corrupt data -> core.ImageDecode.
	var netErr error
	dev.CreateTextureFromSource(nil, core.Src(filepath.Join(t.TempDir(), "missing.png")), gpu.TextureDesc{}, func(got *gpu.Texture, err error) {
		if got != nil {
			t.Fatalf("expected nil texture for missing file")
		}
		netErr = err
	})
	if !errors.Is(netErr, core.ImageNetwork) {
		t.Fatalf("missing file error = %v, want errors.Is(_, core.ImageNetwork)", netErr)
	}

	var decErr error
	dev.CreateTextureFromSource(nil, core.ImageSource{Data: []byte("not-a-valid-image")}, gpu.TextureDesc{}, func(got *gpu.Texture, err error) {
		if got != nil {
			t.Fatalf("expected nil texture for corrupt data")
		}
		decErr = err
	})
	if !errors.Is(decErr, core.ImageDecode) {
		t.Fatalf("corrupt bytes error = %v, want errors.Is(_, core.ImageDecode)", decErr)
	}

	// 8. Validation errors.
	for _, tc := range []struct {
		name string
		src  core.ImageSource
		desc gpu.TextureDesc
	}{
		{"empty source", core.ImageSource{}, gpu.TextureDesc{}},
		{"3D dim", core.ImageSource{Data: pngBytes}, gpu.TextureDesc{Dimension: gpu.Dim3D}},
		{"MSAA", core.ImageSource{Data: pngBytes}, gpu.TextureDesc{SampleCount: 4}},
		{"compressed", core.ImageSource{Data: pngBytes}, gpu.TextureDesc{Format: gpu.FormatBC1RGBAUnorm}},
		{"depth", core.ImageSource{Data: pngBytes}, gpu.TextureDesc{Format: gpu.FormatDepth24Plus}},
	} {
		var gotErr error
		dev.CreateTextureFromSource(nil, tc.src, tc.desc, func(got *gpu.Texture, err error) {
			if got != nil {
				t.Errorf("%s: expected nil texture", tc.name)
			}
			gotErr = err
		})
		if !errors.Is(gotErr, gpu.ErrInvalidDescriptor) {
			t.Errorf("%s: err = %v, want ErrInvalidDescriptor", tc.name, gotErr)
		}
	}
}

type denyAllAccess struct{}

func (denyAllAccess) Allows(core.AccessRequest) bool { return false }
func (denyAllAccess) WebHosts() []string             { return nil }

func TestCreateTextureFromSourceViewAndAccess(t *testing.T) {
	pngBytes := encodeTestPNG(t, makeTestPatternNRGBA())
	var (
		loaded   *gpu.Texture
		denied   error
		gotError error
	)
	app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
		return gpu.View(cx, gpu.ViewProps{
			TestID:          "gpu",
			Style:           core.Style{Width: core.Pt(32), Height: core.Pt(32)},
			RetainResources: true,
			OnReady: func(dev *gpu.Device) {
				dev.CreateTextureFromSource(cx, core.ImageSource{Data: pngBytes}, gpu.TextureDesc{
					Format:          gpu.FormatRGBA8UnormSRGB,
					GenerateMipmaps: true,
					Retained:        true,
				}, func(tex *gpu.Texture, err error) {
					loaded, gotError = tex, err
				})
				restricted := cx.Child()
				restricted.ProvideAccess(denyAllAccess{})
				dev.CreateTextureFromSource(restricted, core.Src("https://blocked.example/a.png"), gpu.TextureDesc{}, func(_ *gpu.Texture, err error) {
					denied = err
				})
			},
		})
	}, nsgotest.Size(32, 32))
	if gotError != nil || loaded == nil {
		t.Fatalf("View CreateTextureFromSource: tex=%v err=%v", loaded, gotError)
	}
	if loaded.Desc().Width != 4 || loaded.Desc().Height != 4 || loaded.Desc().MipLevels != 3 {
		t.Fatalf("loaded desc = %+v, want 4x4 mips=3", loaded.Desc())
	}
	if core.ErrorCode(denied) != core.CodeAccessDenied {
		t.Fatalf("denied error = %v (code=%q), want CodeAccessDenied", denied, core.ErrorCode(denied))
	}

	// Device loss & restore should recreate retained source texture automatically.
	app.TriggerGPUDeviceLostWithReason("id:gpu", nsgotest.GPULostReset, "reset")
	if loaded.Valid() {
		t.Fatal("expected texture invalid while device lost")
	}
	app.RestoreGPUDevice("id:gpu")
	if !loaded.Valid() {
		t.Fatal("expected retained texture restored after device restore")
	}
}

func TestCreateTextureFromSourceHardware(t *testing.T) {
	r, err := gpu.NewHardwareRenderer(16, 16, gpu.FormatUndefined)
	if errors.Is(err, gpu.ErrUnsupported) {
		t.Skipf("no hardware GPU renderer available: %v", err)
	}
	if err != nil {
		t.Fatalf("NewHardwareRenderer: %v", err)
	}
	defer r.Close()
	dev := r.Device()

	pattern := makeTestPatternNRGBA()
	pngBytes := encodeTestPNG(t, pattern)
	wantPremul := goPremulRGBA(t, pngBytes)

	// 1. Premultiplied sRGB (FormatRGBA8Unorm & FormatRGBA8UnormSRGB) + mipmaps on real hardware GPU.
	var premulTex, srgbTex, straightTex *gpu.Texture
	var premulErr, srgbErr, straightErr error
	dev.CreateTextureFromSource(nil, core.ImageSource{Data: pngBytes}, gpu.TextureDesc{
		Format:          gpu.FormatRGBA8Unorm,
		Usage:           gpu.TextureSampled | gpu.TextureCopySrc | gpu.TextureCopyDst,
		GenerateMipmaps: true,
	}, func(tex *gpu.Texture, err error) {
		premulTex, premulErr = tex, err
	})
	dev.CreateTextureFromSource(nil, core.ImageSource{Data: pngBytes}, gpu.TextureDesc{
		Format:          gpu.FormatRGBA8UnormSRGB,
		Usage:           gpu.TextureSampled | gpu.TextureCopySrc | gpu.TextureCopyDst,
		GenerateMipmaps: true,
	}, func(tex *gpu.Texture, err error) {
		srgbTex, srgbErr = tex, err
	})
	dev.CreateTextureFromSource(nil, core.ImageSource{Data: pngBytes}, gpu.TextureDesc{
		Format:    gpu.FormatRGBA8Unorm,
		AlphaMode: gpu.AlphaStraight,
		Usage:     gpu.TextureSampled | gpu.TextureCopySrc | gpu.TextureCopyDst,
	}, func(tex *gpu.Texture, err error) {
		straightTex, straightErr = tex, err
	})
	r.WaitIdle()

	if premulErr != nil || premulTex == nil {
		t.Fatalf("hardware premul: tex=%v err=%v", premulTex, premulErr)
	}
	if srgbErr != nil || srgbTex == nil {
		t.Fatalf("hardware sRGB: tex=%v err=%v", srgbTex, srgbErr)
	}
	if straightErr != nil || straightTex == nil {
		t.Fatalf("hardware straight: tex=%v err=%v", straightTex, straightErr)
	}
	if premulTex.Desc().Width != 4 || premulTex.Desc().Height != 4 || premulTex.Desc().MipLevels != 3 {
		t.Fatalf("hardware premul desc = %+v, want 4x4 mips=3", premulTex.Desc())
	}
	if srgbTex.Desc().Format != gpu.FormatRGBA8UnormSRGB || srgbTex.Desc().MipLevels != 3 {
		t.Fatalf("hardware sRGB desc = %+v", srgbTex.Desc())
	}

	var premulPix, srgbPix, straightPix, mip2Pix []byte
	dev.ReadTexture(premulTex, gpu.TextureRegion{}, func(rgba []byte, err error) {
		if err != nil {
			t.Errorf("ReadTexture premul: %v", err)
		}
		premulPix = rgba
	})
	dev.ReadTexture(srgbTex, gpu.TextureRegion{}, func(rgba []byte, err error) {
		if err != nil {
			t.Errorf("ReadTexture sRGB: %v", err)
		}
		srgbPix = rgba
	})
	dev.ReadTexture(straightTex, gpu.TextureRegion{}, func(rgba []byte, err error) {
		if err != nil {
			t.Errorf("ReadTexture straight: %v", err)
		}
		straightPix = rgba
	})
	dev.ReadTexture(premulTex, gpu.TextureRegion{MipLevel: 2}, func(rgba []byte, err error) {
		if err != nil {
			t.Errorf("ReadTexture mip 2: %v", err)
		}
		mip2Pix = rgba
	})
	r.WaitIdle()

	// Allow +-1 LSB tolerance across platform premultiplication rounding (Go floor vs CG round).
	assertPixelsClose(t, "hardware premul RGBA8Unorm", premulPix, wantPremul.Pix, 1)
	assertPixelsClose(t, "hardware premul RGBA8UnormSRGB", srgbPix, wantPremul.Pix, 1)
	assertPixelsClose(t, "hardware straight alpha", straightPix, pattern.Pix, 0)
	if len(mip2Pix) != 4 || (mip2Pix[0] == 0 && mip2Pix[1] == 0 && mip2Pix[2] == 0 && mip2Pix[3] == 0) {
		t.Fatalf("hardware mip 2 pixel = %v, want non-zero downsampled pixel", mip2Pix)
	}

	// 2. Hardware error classification: missing file -> ImageNetwork, corrupt PNG -> ImageDecode.
	var netErr, decErr error
	dev.CreateTextureFromSource(nil, core.Src(filepath.Join(t.TempDir(), "absent.png")), gpu.TextureDesc{}, func(_ *gpu.Texture, err error) {
		netErr = err
	})
	dev.CreateTextureFromSource(nil, core.ImageSource{Data: []byte("corrupt-png")}, gpu.TextureDesc{}, func(_ *gpu.Texture, err error) {
		decErr = err
	})
	r.WaitIdle()
	if !errors.Is(netErr, core.ImageNetwork) {
		t.Fatalf("hardware missing file err = %v, want core.ImageNetwork", netErr)
	}
	if !errors.Is(decErr, core.ImageDecode) {
		t.Fatalf("hardware corrupt bytes err = %v, want core.ImageDecode", decErr)
	}
}
