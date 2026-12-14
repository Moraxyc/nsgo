//go:build windows

package windows

import (
	"bytes"
	"context"
	"errors"
	"image"
	"image/color"
	"image/gif"
	"image/jpeg"
	"image/png"
	"os"
	"path/filepath"
	"testing"

	"github.com/nsgo-dev/nsgo/internal/driver"
	"github.com/nsgo-dev/nsgo/internal/platform/imagedecode"
)

func TestImageDecodeRequestSize(t *testing.T) {
	tests := []struct {
		name         string
		req          imageDecodeRequest
		w, h         int
		wantW, wantH int
	}{
		{
			name:  "zero-dimensions",
			req:   imageDecodeRequest{limit: 128},
			w:     0,
			h:     100,
			wantW: 0,
			wantH: 0,
		},
		{
			name:  "no-constraints",
			req:   imageDecodeRequest{},
			w:     400,
			h:     200,
			wantW: 400,
			wantH: 200,
		},
		{
			name: "contain-scaled",
			req: imageDecodeRequest{
				mode:  driver.Contain,
				view:  driver.Size{Width: 100, Height: 100},
				scale: 1.5,
			},
			w:     400,
			h:     200,
			wantW: 150,
			wantH: 75,
		},
		{
			name: "never-upscale",
			req: imageDecodeRequest{
				mode:  driver.Contain,
				view:  driver.Size{Width: 400, Height: 400},
				scale: 2,
			},
			w:     100,
			h:     50,
			wantW: 100,
			wantH: 50,
		},
		{
			name: "limit-cap-no-rounding-overshoot",
			req: imageDecodeRequest{
				limit: 29,
			},
			w:     49,
			h:     49,
			wantW: 29,
			wantH: 29,
		},
		{
			name: "nearest-ignores-view-keeps-limit",
			req: imageDecodeRequest{
				mode:    driver.Contain,
				view:    driver.Size{Width: 10, Height: 10},
				scale:   1,
				limit:   100,
				nearest: true,
			},
			w:     400,
			h:     200,
			wantW: 100,
			wantH: 50,
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			gotW, gotH := tc.req.size(tc.w, tc.h)
			if gotW != tc.wantW || gotH != tc.wantH {
				t.Fatalf("size(%d, %d) = %dx%d, want %dx%d", tc.w, tc.h, gotW, gotH, tc.wantW, tc.wantH)
			}
			if tc.req.limit > 0 && max(gotW, gotH) > tc.req.limit {
				t.Fatalf("size(%d, %d) = %dx%d exceeds limit %d", tc.w, tc.h, gotW, gotH, tc.req.limit)
			}
		})
	}
}

func TestNaturalPreservesSourceSize(t *testing.T) {
	scaled := &imageSlot{
		pic: &picture{
			width:  100,
			height: 50,
			size:   driver.Size{Width: 400, Height: 200},
		},
	}
	if got := natural(scaled); got != (driver.Size{Width: 400, Height: 200}) {
		t.Fatalf("natural(scaled) = %+v, want 400x200", got)
	}
	scaled2x := &imageSlot{
		src: driver.ImageSource{URI: "hero@2x.png"},
		pic: &picture{
			width:  100,
			height: 50,
			size:   driver.Size{Width: 400, Height: 200},
		},
	}
	if got := natural(scaled2x); got != (driver.Size{Width: 200, Height: 100}) {
		t.Fatalf("natural(scaled@2x) = %+v, want 200x100", got)
	}
	fallback := &imageSlot{
		pic: &picture{width: 40, height: 20},
	}
	if got := natural(fallback); got != (driver.Size{Width: 40, Height: 20}) {
		t.Fatalf("natural(fallback) = %+v, want 40x20", got)
	}
}

func TestWICScaledDecodeAndAdditionalFormats(t *testing.T) {
	// 1. PNG scaled decode via WIC byte stream preserves intrinsic size and premultiplied BGRA.
	src := image.NewNRGBA(image.Rect(0, 0, 80, 40))
	for i := 0; i < len(src.Pix); i += 4 {
		src.Pix[i], src.Pix[i+1], src.Pix[i+2], src.Pix[i+3] = 255, 0, 0, 128
	}
	var pngBuf bytes.Buffer
	if err := png.Encode(&pngBuf, src); err != nil {
		t.Fatal(err)
	}
	req := imageDecodeRequest{mode: driver.Contain, view: driver.Size{Width: 20, Height: 20}, scale: 1}
	pic, err := decodeRequestedImage(t.Context(), pngBuf.Bytes(), req)
	if err != nil {
		t.Fatalf("decodeRequestedImage(png scaled): %v", err)
	}
	defer pic.free()
	if pic.native == nil || pic.width != 20 || pic.height != 10 {
		t.Fatalf("scaled png = %dx%d native=%v, want 20x10 native", pic.width, pic.height, pic.native != nil)
	}
	if pic.size != (driver.Size{Width: 80, Height: 40}) {
		t.Fatalf("scaled png intrinsic size = %+v, want 80x40", pic.size)
	}
	if got := pic.frames[0].Pix[:4]; got[0] != 0 || got[1] != 0 || got[2] < 126 || got[2] > 129 || got[3] != 128 {
		t.Fatalf("scaled png pixel = %v, want premultiplied BGRA ~0,0,128,128", got)
	}

	// 2. JPEG scaled with MaxPixels cap.
	var jpgBuf bytes.Buffer
	if err := jpeg.Encode(&jpgBuf, src, &jpeg.Options{Quality: 90}); err != nil {
		t.Fatal(err)
	}
	jpgPic, err := decodeRequestedImage(t.Context(), jpgBuf.Bytes(), imageDecodeRequest{limit: 24})
	if err != nil {
		t.Fatalf("decodeRequestedImage(jpg limit): %v", err)
	}
	defer jpgPic.free()
	if jpgPic.native == nil || jpgPic.width != 24 || jpgPic.height != 12 || jpgPic.size != (driver.Size{Width: 80, Height: 40}) {
		t.Fatalf("limited jpg = %dx%d size=%+v native=%v, want 24x12 size=80x40 native", jpgPic.width, jpgPic.height, jpgPic.size, jpgPic.native != nil)
	}

	// 3. NSGO_WIC=0 (imagedecode fallback) scales down to MaxPixels instead of failing with ErrTooLarge.
	t.Setenv("NSGO_WIC", "0")
	fallbackPic, err := decodeRequestedImage(t.Context(), pngBuf.Bytes(), imageDecodeRequest{limit: 20})
	if err != nil {
		t.Fatalf("decodeRequestedImage(NSGO_WIC=0 limit): %v", err)
	}
	if fallbackPic.native != nil || fallbackPic.width != 20 || fallbackPic.height != 10 || fallbackPic.size != (driver.Size{Width: 80, Height: 40}) {
		t.Fatalf("fallback limited png = %dx%d size=%+v native=%v, want 20x10 size=80x40 go-heap", fallbackPic.width, fallbackPic.height, fallbackPic.size, fallbackPic.native != nil)
	}
	t.Setenv("NSGO_WIC", "")

	// 4. Canceled context returns context.Canceled instead of falling back to imagedecode.
	canceled, cancel := context.WithCancel(t.Context())
	cancel()
	if _, err := decodeRequestedImage(canceled, pngBuf.Bytes(), imageDecodeRequest{}); !errors.Is(err, context.Canceled) {
		t.Fatalf("decodeRequestedImage(canceled) err = %v, want context.Canceled", err)
	}

	// 5. Additional WIC bitmap formats (BMP, TIFF, ICO) decode and report first-frame size.
	for _, tc := range []struct {
		file         string
		wantW, wantH int
	}{
		{"red-4x2.bmp", 4, 2},
		{"red-green.tiff", 4, 2},
		{"blue-green.ico", 16, 16},
	} {
		raw, err := os.ReadFile(filepath.Join("testdata", tc.file))
		if err != nil {
			t.Fatalf("read %s: %v", tc.file, err)
		}
		sz, err := wicImageSize(raw)
		if err != nil || int(sz.Width) != tc.wantW || int(sz.Height) != tc.wantH {
			t.Fatalf("wicImageSize(%s) = %+v, %v; want %dx%d", tc.file, sz, err, tc.wantW, tc.wantH)
		}
		p, err := decodeRequestedImage(t.Context(), raw, imageDecodeRequest{})
		if err != nil {
			t.Fatalf("decodeRequestedImage(%s): %v", tc.file, err)
		}
		if p.native == nil || p.width != tc.wantW || p.height != tc.wantH {
			p.free()
			t.Fatalf("%s decoded %dx%d native=%v, want %dx%d native", tc.file, p.width, p.height, p.native != nil, tc.wantW, tc.wantH)
		}
		p.free()
	}

	// 6. Animated GIF decodes scaled frames through WIC and honors still=true.
	pal := color.Palette{color.Black, color.RGBA{255, 0, 0, 255}}
	g := &gif.GIF{LoopCount: 1}
	for i := range 3 {
		f := image.NewPaletted(image.Rect(0, 0, 40, 20), pal)
		for j := range f.Pix {
			f.Pix[j] = uint8(i % 2)
		}
		g.Image = append(g.Image, f)
		g.Delay = append(g.Delay, 15)
	}
	var gifBuf bytes.Buffer
	if err := gif.EncodeAll(&gifBuf, g); err != nil {
		t.Fatal(err)
	}
	animPic, err := decodeRequestedImage(t.Context(), gifBuf.Bytes(), imageDecodeRequest{limit: 20})
	if err != nil {
		t.Fatalf("decodeRequestedImage(gif scaled): %v", err)
	}
	defer animPic.free()
	if animPic.native == nil || len(animPic.frames) != 3 || animPic.plays != 2 || animPic.width != 20 || animPic.height != 10 {
		t.Fatalf("scaled gif = %dx%d frames=%d plays=%d native=%v, want 20x10 frames=3 plays=2 native",
			animPic.width, animPic.height, len(animPic.frames), animPic.plays, animPic.native != nil)
	}
	if animPic.size != (driver.Size{Width: 40, Height: 20}) {
		t.Fatalf("scaled gif intrinsic size = %+v, want 40x20", animPic.size)
	}
	stillGif, err := decodeRequestedImage(t.Context(), gifBuf.Bytes(), imageDecodeRequest{limit: 20, still: true})
	if err != nil {
		t.Fatalf("decodeRequestedImage(gif still): %v", err)
	}
	defer stillGif.free()
	if stillGif.native == nil || len(stillGif.frames) != 1 || stillGif.plays != 0 || stillGif.width != 20 || stillGif.height != 10 {
		t.Fatalf("still gif = %dx%d frames=%d plays=%d native=%v, want 20x10 frames=1 plays=0 native",
			stillGif.width, stillGif.height, len(stillGif.frames), stillGif.plays, stillGif.native != nil)
	}
}

func TestAnimationBitmapCacheLifecycle(t *testing.T) {
	g, err := newGfx()
	if err != nil {
		t.Skip(err)
	}
	defer g.release()

	makeFrames := func(n, w, h int) []imagedecode.Frame {
		frames := make([]imagedecode.Frame, n)
		for i := range frames {
			pix := make([]byte, w*h*4)
			for j := 0; j < len(pix); j += 4 {
				pix[j+2] = byte(50 * (i + 1))
				pix[j+3] = 255
			}
			frames[i] = imagedecode.Frame{Pix: pix}
		}
		return frames
	}

	slot := &imageSlot{
		pic:     &picture{width: 16, height: 16, frames: makeFrames(3, 16, 16), plays: 0},
		playing: true,
	}
	b0 := slot.animationBitmap(g, g.dc, 0)
	if b0 == nil || slot.animation == nil {
		t.Fatal("expected cached animation bitmap for frame 0")
	}
	wantBytes := 3 * 16 * 16 * 4
	if g.animationBytes != wantBytes {
		t.Fatalf("g.animationBytes = %d, want %d", g.animationBytes, wantBytes)
	}
	if again := slot.animationBitmap(g, g.dc, 0); again != b0 {
		t.Fatal("expected cache hit for frame 0")
	}
	slot.frame = 1
	b1 := slot.animationBitmap(g, g.dc, 0)
	if b1 == nil || b1 == b0 {
		t.Fatal("expected distinct cached bitmap for frame 1")
	}
	// Tinting releases the animation cache and falls back to single-frame tinting.
	if tinted := slot.animationBitmap(g, g.dc, 0xff0000ff); tinted != nil || slot.animation != nil || g.animationBytes != 0 {
		t.Fatalf("tinted animationBitmap = %v cache=%v bytes=%d, want nil/nil/0", tinted, slot.animation, g.animationBytes)
	}

	// Re-cache and verify gfx.release cleans up all tracked slots.
	slot.frame = 0
	if slot.animationBitmap(g, g.dc, 0) == nil || slot.animation == nil {
		t.Fatal("expected animation bitmap after untinting")
	}
	g.release()
	if slot.animation != nil || g.animationBytes != 0 || len(g.animatedImages) != 0 {
		t.Fatalf("after gfx.release: cache=%v bytes=%d tracked=%d, want nil/0/0", slot.animation, g.animationBytes, len(g.animatedImages))
	}
}
