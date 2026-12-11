//go:build linux && !android

package linux

import (
	"bytes"
	"fmt"
	"image"
	"image/color"
	"image/gif"
	"image/jpeg"
	"image/png"
	"os"
	"path/filepath"
	"runtime"
	"runtime/metrics"
	"strings"
	"testing"
	"time"

	"github.com/nsgo-dev/nsgo/internal/driver"
	"github.com/nsgo-dev/nsgo/internal/platform/imagedecode"
	"github.com/nsgo-dev/nsgo/internal/platform/imageload"
)

// needGlycin skips a test without glycin, or fails it where
// NSGO_TEST_GLYCIN=1 says the machine has it, as CI's Ubuntu 26.04 does.
func needGlycin(t *testing.T) {
	t.Helper()
	if glycinAvailable() {
		return
	}
	if os.Getenv("NSGO_TEST_GLYCIN") == "1" {
		t.Fatal("NSGO_TEST_GLYCIN=1, but glycin or its loaders are not installed")
	}
	t.Skip("glycin or its loaders are not installed")
}

func encodedPNG(t *testing.T, w, h int, c color.NRGBA) []byte {
	t.Helper()
	m := image.NewNRGBA(image.Rect(0, 0, w, h))
	for i := 0; i < len(m.Pix); i += 4 {
		m.Pix[i], m.Pix[i+1], m.Pix[i+2], m.Pix[i+3] = c.R, c.G, c.B, c.A
	}
	var b bytes.Buffer
	if err := png.Encode(&b, m); err != nil {
		t.Fatal(err)
	}
	return b.Bytes()
}

func TestGlycinDecodesPremultipliedBGRAOutsideTheHeap(t *testing.T) {
	needGlycin(t)
	pic, err := glycinDecode(encodedPNG(t, 6, 4, color.NRGBA{255, 0, 0, 128}), decodeRequest{})
	if err != nil {
		t.Fatal(err)
	}
	defer pic.free()
	if pic.width != 6 || pic.height != 4 || pic.reduced() || pic.nat() == nil || pic.frames != nil {
		t.Fatalf("picture = %d×%d reduced %v native %v frames %d", pic.width, pic.height, pic.reduced(), pic.nat() != nil, len(pic.frames))
	}
	// Red at half alpha, premultiplied, blue first.
	if got := pic.pix[:4]; got[0] != 0 || got[1] != 0 || got[2] < 126 || got[2] > 129 || got[3] != 128 {
		t.Fatalf("first pixel = %v, want BGRA 0 0 128 128", got)
	}
}

func TestGlycinDecodesAtTheViewsSize(t *testing.T) {
	needGlycin(t)
	m := image.NewRGBA(image.Rect(0, 0, 800, 600))
	for i := range m.Pix {
		m.Pix[i] = 200
	}
	var jb bytes.Buffer
	if err := jpeg.Encode(&jb, m, nil); err != nil {
		t.Fatal(err)
	}
	r := decodeRequest{view: driver.Size{Width: 100, Height: 75}, ratio: 2, mode: driver.Cover}
	for name, data := range map[string][]byte{"PNG": encodedPNG(t, 800, 600, color.NRGBA{1, 2, 3, 255}), "JPEG": jb.Bytes()} {
		pic, err := decodeImage(t.Context(), data, r)
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		sw, sh := pic.sourceSize()
		t.Logf("%s: 800×600 for a 200×150 pixel view decodes at %d×%d", name, pic.width, pic.height)
		if sw != 800 || sh != 600 {
			t.Errorf("%s: source size = %d×%d, want 800×600", name, sw, sh)
		}
		if pic.width != 200 || pic.height != 150 || pic.nat() == nil {
			t.Errorf("%s: decoded %d×%d native %v, want the view's 200×150 pixels outside the heap", name, pic.width, pic.height, pic.nat() != nil)
		}
		pic.free()
	}
}

func TestGlycinDecodesAnimations(t *testing.T) {
	needGlycin(t)
	pal := color.Palette{color.Black, color.White}
	g := &gif.GIF{LoopCount: 2}
	for i := range 3 {
		f := image.NewPaletted(image.Rect(0, 0, 4, 4), pal)
		f.Pix[0] = uint8(i % 2)
		g.Image = append(g.Image, f)
		g.Delay = append(g.Delay, 20)
	}
	var b bytes.Buffer
	if err := gif.EncodeAll(&b, g); err != nil {
		t.Fatal(err)
	}
	pic, err := decodeImage(t.Context(), b.Bytes(), decodeRequest{})
	if err != nil {
		t.Fatal(err)
	}
	defer pic.free()
	if pic.nat() == nil {
		t.Fatal("glycin did not decode the GIF")
	}
	if len(pic.frames) != 3 || pic.plays != 3 {
		t.Fatalf("frames = %d, plays = %d; want 3 and 3", len(pic.frames), pic.plays)
	}
	for i, f := range pic.frames {
		if f.Delay != 200*time.Millisecond {
			t.Errorf("frame %d delay = %v, want 200ms", i, f.Delay)
		}
	}
	still, err := decodeImage(t.Context(), b.Bytes(), decodeRequest{still: true})
	if err != nil {
		t.Fatal(err)
	}
	defer still.free()
	if still.frames != nil {
		t.Errorf("a still request decoded %d frames", len(still.frames))
	}

	webp, err := os.ReadFile("../imagedecode/testdata/animated-8x8.webp")
	if err != nil {
		t.Fatal(err)
	}
	want, err := imagedecode.Decode(webp, imagedecode.Options{Layout: imagedecode.BGRA})
	if err != nil {
		t.Fatal(err)
	}
	wp, err := decodeImage(t.Context(), webp, decodeRequest{})
	if err != nil {
		t.Fatal(err)
	}
	defer wp.free()
	if wp.nat() == nil || len(wp.frames) != len(want.Frames) || wp.plays != want.Plays {
		t.Fatalf("WebP: native %v, %d frames playing %d; want %d frames playing %d",
			wp.nat() != nil, len(wp.frames), wp.plays, len(want.Frames), want.Plays)
	}
	for i := range wp.frames {
		if wp.frames[i].Delay != want.Frames[i].Delay {
			t.Errorf("WebP frame %d delay = %v, want %v", i, wp.frames[i].Delay, want.Frames[i].Delay)
		}
	}
}

func TestDecodeFallsBackWithoutGlycin(t *testing.T) {
	needGlycin(t)
	saved := glycinMimes
	glycinMimes = nil
	defer func() { glycinMimes = saved }()
	pic, err := decodeImage(t.Context(), encodedPNG(t, 3, 2, color.NRGBA{0, 0, 255, 255}), decodeRequest{})
	if err != nil {
		t.Fatal(err)
	}
	if pic.nat() != nil || pic.width != 3 || pic.height != 2 {
		t.Fatalf("fallback picture = %d×%d native %v", pic.width, pic.height, pic.nat() != nil)
	}
}

func TestDecodeSize(t *testing.T) {
	for _, tc := range []struct {
		name   string
		r      decodeRequest
		w, h   int
		ww, wh int
	}{
		{"no view", decodeRequest{}, 800, 600, 800, 600},
		{"cover", decodeRequest{view: driver.Size{Width: 100, Height: 100}, ratio: 2, mode: driver.Cover}, 800, 600, 267, 200},
		{"contain", decodeRequest{view: driver.Size{Width: 100, Height: 100}, ratio: 2, mode: driver.Contain}, 800, 600, 200, 150},
		{"larger view", decodeRequest{view: driver.Size{Width: 1000, Height: 1000}, ratio: 1}, 800, 600, 800, 600},
		{"limit", decodeRequest{limit: 100}, 800, 600, 100, 75},
		{"center", decodeRequest{view: driver.Size{Width: 10, Height: 10}, ratio: 1, mode: driver.Center, density: 2}, 800, 600, 400, 300},
	} {
		if w, h := tc.r.decodeSize(tc.w, tc.h); w != tc.ww || h != tc.wh {
			t.Errorf("%s: decodeSize(%d, %d) = %d×%d, want %d×%d", tc.name, tc.w, tc.h, w, h, tc.ww, tc.wh)
		}
	}
}

func TestPlays(t *testing.T) {
	for _, loops := range []int{0, -1, 3} {
		pal := color.Palette{color.Black, color.White}
		g := &gif.GIF{LoopCount: loops}
		for range 2 {
			g.Image = append(g.Image, image.NewPaletted(image.Rect(0, 0, 2, 2), pal))
			g.Delay = append(g.Delay, 10)
		}
		var b bytes.Buffer
		if err := gif.EncodeAll(&b, g); err != nil {
			t.Fatal(err)
		}
		img, err := imagedecode.Decode(b.Bytes(), imagedecode.Options{})
		if err != nil {
			t.Fatal(err)
		}
		if got := imagedecode.Plays(b.Bytes()); got != img.Plays {
			t.Errorf("LoopCount %d: Plays = %d, Decode reports %d", loops, got, img.Plays)
		}
	}
}

// TestGlycinShrinksAnAnimationsFramesWithinItsBudget decodes a sticker's
// animation, whose whole frames would be over imagedecode's frame budget,
// with glycin at the size its view shows it.
func TestGlycinShrinksAnAnimationsFramesWithinItsBudget(t *testing.T) {
	needGlycin(t)
	pal := color.Palette{color.Black, color.White}
	g := &gif.GIF{}
	for i := range 60 {
		f := image.NewPaletted(image.Rect(0, 0, 512, 512), pal)
		f.Pix[i] = 1
		g.Image = append(g.Image, f)
		g.Delay = append(g.Delay, 4)
	}
	var b bytes.Buffer
	if err := gif.EncodeAll(&b, g); err != nil {
		t.Fatal(err)
	}
	if 60*512*512*4 <= imagedecode.MaxAnimationBytes {
		t.Fatal("the animation fits the budget whole")
	}
	pic, err := decodeImage(t.Context(), b.Bytes(), decodeRequest{view: driver.Size{Width: 80, Height: 80}, ratio: 2})
	if err != nil {
		t.Fatal(err)
	}
	defer pic.free()
	if pic.nat() == nil || len(pic.frames) != 60 || pic.width != 160 || pic.height != 160 {
		t.Fatalf("decoded native %v, %d frames of %d×%d; want glycin's 60 frames of 160×160",
			pic.nat() != nil, len(pic.frames), pic.width, pic.height)
	}
}

// TestGlycinDecodingLeavesTheGoHeapAlone decodes a large photo and a long
// animation again and again, as a feed or a chat of stickers does, and
// checks their pixels never reach Go's heap: decoded in Go, they filled
// it and made the collector run to keep up with every decode, stealing
// time from the main thread. The same decodes through imagedecode show
// the measure sees pixels when they are on the heap.
func TestGlycinDecodingLeavesTheGoHeapAlone(t *testing.T) {
	needGlycin(t)
	photo := encodedPNG(t, 2000, 1500, color.NRGBA{40, 80, 120, 255})
	pal := color.Palette{color.Black, color.White}
	anim := &gif.GIF{}
	for i := range 24 {
		f := image.NewPaletted(image.Rect(0, 0, 480, 480), pal)
		f.Pix[i] = 1
		anim.Image = append(anim.Image, f)
		anim.Delay = append(anim.Delay, 4)
	}
	var b bytes.Buffer
	if err := gif.EncodeAll(&b, anim); err != nil {
		t.Fatal(err)
	}
	sources := [][]byte{photo, b.Bytes()}
	const rounds = 4

	// decodeAll returns the bytes Go's heap allocated and the collections
	// it ran while decoding every source rounds times, and the bytes of
	// the pixels decoded.
	decodeAll := func(wantNative bool) (allocated, cycles, pixels uint64) {
		t.Helper()
		samples := []metrics.Sample{{Name: "/gc/heap/allocs:bytes"}, {Name: "/gc/cycles/total:gc-cycles"}}
		read := func() (uint64, uint64) {
			metrics.Read(samples)
			return samples[0].Value.Uint64(), samples[1].Value.Uint64()
		}
		runtime.GC()
		allocs0, cycles0 := read()
		for range rounds {
			for _, data := range sources {
				pic, err := decodeImage(t.Context(), data, decodeRequest{})
				if err != nil {
					t.Fatal(err)
				}
				if (pic.nat() != nil) != wantNative {
					t.Fatalf("decoded %d×%d native %v, want %v", pic.width, pic.height, pic.nat() != nil, wantNative)
				}
				n := len(pic.frames)
				if n == 0 {
					n = 1
				}
				pixels += uint64(n * len(pic.pix))
				pic.free()
			}
		}
		allocs1, cycles1 := read()
		return allocs1 - allocs0, cycles1 - cycles0, pixels
	}

	// The first decode starts glycin's loaders and reads their formats.
	if pic, err := decodeImage(t.Context(), photo, decodeRequest{}); err != nil {
		t.Fatal(err)
	} else {
		pic.free()
	}
	allocated, cycles, pixels := decodeAll(true)
	t.Logf("glycin: %d MiB of pixels, %d KiB on Go's heap, %d collections", pixels>>20, allocated>>10, cycles)
	if allocated > pixels/64 {
		t.Errorf("decoding %d MiB of pixels with glycin allocated %d KiB on Go's heap, want under %d KiB",
			pixels>>20, allocated>>10, pixels/64>>10)
	}

	saved := glycinMimes
	glycinMimes = nil
	defer func() { glycinMimes = saved }()
	allocated, cycles, pixels = decodeAll(false)
	t.Logf("imagedecode: %d MiB of pixels, %d MiB on Go's heap, %d collections", pixels>>20, allocated>>20, cycles)
	if allocated < pixels {
		t.Fatalf("imagedecode's %d MiB of pixels allocated only %d MiB on Go's heap: the measure misses the heap", pixels>>20, allocated>>20)
	}
}

func makeNoisyImage(w, h int, seed uint64) *image.NRGBA {
	m := image.NewNRGBA(image.Rect(0, 0, w, h))
	x := seed | 1
	for i := 0; i < len(m.Pix); i += 4 {
		x ^= x << 13
		x ^= x >> 7
		x ^= x << 17
		m.Pix[i] = byte(x)
		m.Pix[i+1] = byte(x >> 8)
		m.Pix[i+2] = byte(x >> 16)
		m.Pix[i+3] = 255
	}
	return m
}

// TestGlycinLocalFileDecodingLeavesTheGoHeapAlone verifies that loading
// multiple multi-megabyte local PNG and JPEG files via file:// URIs hands the
// path directly to glycin via gly_loader_new (GFile) so neither encoded file
// bytes nor decoded pixels enter Go's heap or imageload's LRU cache.
func TestGlycinLocalFileDecodingLeavesTheGoHeapAlone(t *testing.T) {
	needGlycin(t)
	imageload.Trim()
	t.Cleanup(imageload.Trim)

	dir := t.TempDir()
	type fileSpec struct {
		uri  string
		path string
		size int64
		w, h int
	}
	var files []fileSpec
	var setBytes uint64
	for i := range 4 {
		p := filepath.Join(dir, fmt.Sprintf("avatar-%d.png", i))
		f, err := os.Create(p)
		if err != nil {
			t.Fatal(err)
		}
		enc := png.Encoder{CompressionLevel: png.BestSpeed}
		if err := enc.Encode(f, makeNoisyImage(768, 768, uint64(i+1)*0x9e3779b97f4a7c15)); err != nil {
			f.Close()
			t.Fatal(err)
		}
		if err := f.Close(); err != nil {
			t.Fatal(err)
		}
		info, err := os.Stat(p)
		if err != nil {
			t.Fatal(err)
		}
		files = append(files, fileSpec{uri: driver.CanonicalFileURL(p, false), path: p, size: info.Size(), w: 768, h: 768})
		setBytes += uint64(info.Size())
	}
	for i := range 2 {
		p := filepath.Join(dir, fmt.Sprintf("photo-%d.jpg", i))
		f, err := os.Create(p)
		if err != nil {
			t.Fatal(err)
		}
		if err := jpeg.Encode(f, makeNoisyImage(1200, 900, uint64(i+101)*0xbf58476d1ce4e5b9), &jpeg.Options{Quality: 95}); err != nil {
			f.Close()
			t.Fatal(err)
		}
		if err := f.Close(); err != nil {
			t.Fatal(err)
		}
		info, err := os.Stat(p)
		if err != nil {
			t.Fatal(err)
		}
		files = append(files, fileSpec{uri: driver.CanonicalFileURL(p, false), path: p, size: info.Size(), w: 1200, h: 900})
		setBytes += uint64(info.Size())
	}
	if setBytes < 6<<20 {
		t.Fatalf("test fixture total = %d bytes, want >= 6 MiB", setBytes)
	}

	req := decodeRequest{view: driver.Size{Width: 40, Height: 40}, ratio: 2, mode: driver.Cover}

	// Warm glycin loaders once.
	if lf, ok, err := imageload.ResolveLocalFile(t.Context(), driver.ImageSource{URI: files[0].uri}); err != nil || !ok {
		t.Fatalf("ResolveLocalFile warm = %v, %v", ok, err)
	} else if pic, err := decodeImageFile(t.Context(), lf, req, nil); err != nil {
		t.Fatalf("decodeImageFile warm: %v", err)
	} else {
		pic.free()
	}

	samples := []metrics.Sample{{Name: "/gc/heap/allocs:bytes"}, {Name: "/gc/cycles/total:gc-cycles"}}
	readMetrics := func() (uint64, uint64) {
		metrics.Read(samples)
		return samples[0].Value.Uint64(), samples[1].Value.Uint64()
	}

	const rounds = 4
	totalFileBytes := setBytes * rounds
	var totalPixels uint64

	runtime.GC()
	allocs0, cycles0 := readMetrics()
	for range rounds {
		for _, f := range files {
			lf, ok, err := imageload.ResolveLocalFile(t.Context(), driver.ImageSource{URI: f.uri})
			if err != nil || !ok {
				t.Fatalf("ResolveLocalFile(%s) = %v, %v", f.uri, ok, err)
			}
			sz, err := imageSizeFile(lf)
			if err != nil || int(sz.Width) != f.w || int(sz.Height) != f.h {
				t.Fatalf("imageSizeFile(%s) = %+v, %v; want %dx%d", f.uri, sz, err, f.w, f.h)
			}
			pic, err := decodeImageFile(t.Context(), lf, req, nil)
			if err != nil {
				t.Fatalf("decodeImageFile(%s): %v", f.uri, err)
			}
			if pic.nat() == nil {
				pic.free()
				t.Fatalf("decodeImageFile(%s) did not decode with glycin GFile", f.uri)
			}
			sw, sh := pic.sourceSize()
			if sw != f.w || sh != f.h {
				pic.free()
				t.Fatalf("sourceSize(%s) = %dx%d, want %dx%d", f.uri, sw, sh, f.w, f.h)
			}
			totalPixels += uint64(len(pic.pix))
			pic.free()
		}
	}
	allocs1, cycles1 := readMetrics()
	allocated := allocs1 - allocs0
	cycles := cycles1 - cycles0

	t.Logf("glycin GFile: %d MiB files on disk (%d rounds), %d KiB pixels, %d KiB allocated on Go heap, %d GC cycles",
		totalFileBytes>>20, rounds, totalPixels>>10, allocated>>10, cycles)

	if got := imageload.CacheSize(); got != 0 {
		t.Fatalf("imageload.CacheSize() = %d after local file decodes, want 0", got)
	}
	if allocated > totalFileBytes/32 {
		t.Errorf("decoding %d MiB of local files via gly_loader_new allocated %d KiB on Go's heap, want under %d KiB",
			totalFileBytes>>20, allocated>>10, (totalFileBytes/32)>>10)
	}
}

func TestLocalFileFallbackForSVGAndAnimated(t *testing.T) {
	imageload.Trim()
	t.Cleanup(imageload.Trim)

	dir := t.TempDir()

	// 1. Long-preamble SVG (>4 KiB comment before <svg) decodes cleanly and reports size.
	svgPath := filepath.Join(dir, "icon.svg")
	svgDoc := "<!-- " + strings.Repeat("x", 5000) + ` --><svg xmlns="http://www.w3.org/2000/svg" width="32" height="16"><rect width="32" height="16" fill="#00ff00"/></svg>`
	if err := os.WriteFile(svgPath, []byte(svgDoc), 0o644); err != nil {
		t.Fatal(err)
	}
	svgURI := driver.CanonicalFileURL(svgPath, false)
	lf, ok, err := imageload.ResolveLocalFile(t.Context(), driver.ImageSource{URI: svgURI})
	if err != nil || !ok {
		t.Fatalf("ResolveLocalFile(svg) = %v, %v", ok, err)
	}
	pic, err := decodeImageFile(t.Context(), lf, decodeRequest{}, nil)
	if err != nil {
		t.Fatalf("decodeImageFile(svg): %v", err)
	}
	if !pic.vector || pic.size != (driver.Size{Width: 32, Height: 16}) {
		t.Fatalf("svg picture = vector=%v size=%+v, want vector 32x16", pic.vector, pic.size)
	}
	ev := imageload.InfoWithFile(&driver.MountItem{
		Kind:    driver.ItemImageInfo,
		Count:   1,
		Payload: &driver.ImageConfig{Source: driver.ImageSource{URI: svgURI}},
	}, imageSizeFile, imageSize)
	if ev.Text != "" || ev.Size != (driver.Size{Width: 32, Height: 16}) {
		t.Fatalf("InfoWithFile(svg) = %+v, want 32x16", ev)
	}

	// 2. Animated GIF preserves frame count and loop count via PlaysFile.
	pal := color.Palette{color.Black, color.White}
	g := &gif.GIF{LoopCount: 2}
	for i := range 3 {
		f := image.NewPaletted(image.Rect(0, 0, 4, 4), pal)
		f.Pix[0] = uint8(i % 2)
		g.Image = append(g.Image, f)
		g.Delay = append(g.Delay, 20)
	}
	var gb bytes.Buffer
	if err := gif.EncodeAll(&gb, g); err != nil {
		t.Fatal(err)
	}
	gifPath := filepath.Join(dir, "anim.gif")
	if err := os.WriteFile(gifPath, gb.Bytes(), 0o644); err != nil {
		t.Fatal(err)
	}
	gifURI := driver.CanonicalFileURL(gifPath, false)
	lfGif, ok, err := imageload.ResolveLocalFile(t.Context(), driver.ImageSource{URI: gifURI})
	if err != nil || !ok {
		t.Fatalf("ResolveLocalFile(gif) = %v, %v", ok, err)
	}
	gpic, err := decodeImageFile(t.Context(), lfGif, decodeRequest{}, nil)
	if err != nil {
		t.Fatalf("decodeImageFile(gif): %v", err)
	}
	defer gpic.free()
	if len(gpic.frames) != 3 || gpic.plays != 3 {
		t.Fatalf("gif frames=%d plays=%d, want 3 and 3", len(gpic.frames), gpic.plays)
	}
	if imageload.CacheSize() != 0 {
		t.Fatalf("imageload.CacheSize() = %d, want 0", imageload.CacheSize())
	}
}
