//go:build darwin

package apple

import (
	"context"
	"image"
	"image/color"
	"maps"
	"runtime"
	"slices"
	"testing"
	"unsafe"

	"github.com/ebitengine/purego"

	"github.com/nsgo-dev/nsgo/internal/driver"
	"github.com/nsgo-dev/nsgo/internal/platform/canvastest"
)

// tintAtlasDrawing draws one white image with tints A, B, A, B, then as an atlas sprite, so the render caches tints and an atlas crop.
func tintAtlasDrawing(px *image.RGBA, size driver.Size) *driver.Drawing {
	src := driver.ImageSource{Pixels: px, Size: size}
	d := driver.NewDrawing(nil)
	for i, c := range []driver.Color{driver.RGB(0xff0000), driver.RGB(0x00ff00), driver.RGB(0xff0000), driver.RGB(0x00ff00)} {
		d.DrawTintedImageIn(src, c, float32(i*8), 0, 8, 8)
	}
	d.DrawAtlas(src, []driver.AtlasSprite{{
		Rect:      driver.Bounds{Size: driver.Size{Width: 2, Height: 2}},
		Transform: driver.AtlasTransform{A: 1, D: 1, TX: 32, TY: 0},
	}})
	return d
}

func whitePixels() *image.RGBA {
	px := image.NewRGBA(image.Rect(0, 0, 8, 8))
	for i := range px.Pix {
		px.Pix[i] = 0xff
	}
	return px
}

// RenderDrawing draws an image with alternating tints correctly and gives back every atlas crop it cached (#2807).
func TestRenderDrawingAlternatingTintsAndCrops(t *testing.T) {
	prev := disableAtlasFast
	disableAtlasFast = true
	defer func() { disableAtlasFast = prev }()
	want := []color.RGBA{{255, 0, 0, 255}, {0, 255, 0, 255}, {255, 0, 0, 255}, {0, 255, 0, 255}}
	for _, size := range []driver.Size{{}, {Width: 4, Height: 4}} {
		before := cropPixels.Load()
		got, err := RenderDrawing(tintAtlasDrawing(whitePixels(), size), driver.Size{Width: 40, Height: 8}, 1)
		if err != nil {
			t.Fatalf("size %v: %v", size, err)
		}
		for i, w := range want {
			if px := got.RGBAAt(i*8+4, 4); px != w {
				t.Errorf("size %v: draw %d pixel = %v, want %v", size, i, px, w)
			}
		}
		if px := got.RGBAAt(33, 1); px != (color.RGBA{255, 255, 255, 255}) {
			t.Errorf("size %v: atlas pixel = %v, want white", size, px)
		}
		if after := cropPixels.Load(); after != before {
			t.Errorf("size %v: atlas crop pixels = %d after the render, want %d", size, after, before)
		}
	}
}

// A render's cleanup gives back each tint and atlas crop its images cached, once (#2807).
func TestDrawingRendererReleasesTintsAndCrops(t *testing.T) {
	var retainCount func(uintptr) int
	purego.RegisterLibFunc(&retainCount, load("/System/Library/Frameworks/CoreFoundation.framework/CoreFoundation"), "CFGetRetainCount")
	prev := disableAtlasFast
	disableAtlasFast = true
	defer func() { disableAtlasFast = prev }()
	before := cropPixels.Load()
	r := &drawingRenderer{ctx: context.Background(), images: map[renderImageKey]*loadedImage{}, visiting: map[*driver.OffscreenCanvas]bool{}}
	px := whitePixels()
	for _, size := range []driver.Size{{}, {Width: 4, Height: 4}} {
		bitmap, _, _, err := r.bitmap(tintAtlasDrawing(px, size), driver.Size{Width: 40, Height: 8}, 1)
		if err != nil {
			t.Fatal(err)
		}
		Release(bitmap)
	}
	if len(r.images) != 2 {
		t.Fatalf("images = %d, want one per size", len(r.images))
	}
	var held []uintptr
	for key, img := range r.images {
		if len(img.tints) != 2 || len(img.crops) != 1 {
			t.Errorf("size %v: tints = %d, crops = %d, want 2 and 1", key.size, len(img.tints), len(img.crops))
		}
		for _, tint := range img.tints {
			held = append(held, Retain(tint.image))
		}
		for _, crop := range img.crops {
			held = append(held, Retain(crop))
		}
	}
	r.release()
	for _, ref := range held {
		if n := retainCount(ref); n != 1 {
			t.Errorf("retain count after release = %d, want 1", n)
		}
		Release(ref)
	}
	if after := cropPixels.Load(); after != before {
		t.Errorf("atlas crop pixels = %d after release, want %d", after, before)
	}
}

// An image keeps its last few tints, so alternating colors reuse them, and drops the least recently drawn beyond that.
func TestLoadedImageTintCache(t *testing.T) {
	px := image.NewRGBA(image.Rect(0, 0, 2, 2))
	img := &loadedImage{image: rgbaImage(px.Pix, 2, 2)}
	defer img.release()
	red, green := driver.RGB(0xff0000), driver.RGB(0x00ff00)
	a, b := img.tinted(red), img.tinted(green)
	if a == 0 || b == 0 || a == b {
		t.Fatalf("tints = %#x, %#x", a, b)
	}
	if img.tinted(red) != a || img.tinted(green) != b {
		t.Fatal("alternating tints made new images")
	}
	for i := range maxImageTints {
		img.tinted(driver.RGB(uint32(i + 1)))
	}
	if len(img.tints) != maxImageTints {
		t.Fatalf("tints kept = %d, want %d", len(img.tints), maxImageTints)
	}
	for _, tint := range img.tints {
		if tint.color == red || tint.color == green {
			t.Fatalf("tint %v kept past %d newer ones", tint.color, maxImageTints)
		}
	}
}

// countCrops counts the CGImages cut from other images until the returned func restores the count's seam.
func countCrops() (n *int, restore func()) {
	prev := cgImageCreateWithImageInRect
	n = new(int)
	cgImageCreateWithImageInRect = func(image uintptr, r CGRect) uintptr {
		*n++
		return prev(image, r)
	}
	return n, func() { cgImageCreateWithImageInRect = prev }
}

// spriteSheet is a 16 by 8 sheet of two frames: white on the left and green on the right.
func spriteSheet() driver.ImageSource {
	px := image.NewRGBA(image.Rect(0, 0, 16, 8))
	for y := range 8 {
		for x := range 16 {
			c := color.RGBA{255, 255, 255, 255}
			if x >= 8 {
				c = color.RGBA{0, 255, 0, 255}
			}
			px.SetRGBA(x, y, c)
		}
	}
	return driver.ImageSource{Pixels: px}
}

var spriteTints = []driver.Color{driver.RGB(0xff0000), driver.RGB(0x00ff00), driver.RGB(0x0000ff), driver.RGB(0xffff00), driver.RGB(0x00ffff), driver.RGB(0xff00ff), driver.RGB(0x000000), driver.Color(0xffffff80)}

// rgba is c as the opaque pixel it draws, or its premultiplied form when translucent.
func rgba(c driver.Color) color.RGBA {
	a := uint32(c & 0xff)
	ch := func(s uint) uint8 { return uint8((uint32(c>>s&0xff)*a + 127) / 255) }
	return color.RGBA{ch(24), ch(16), ch(8), uint8(a)}
}

func nearRGBA(a, b color.RGBA) bool {
	d := func(x, y uint8) bool { return x-y <= 2 || y-x <= 2 }
	return d(a.R, b.R) && d(a.G, b.G) && d(a.B, b.B) && d(a.A, b.A)
}

// Drawing the same frames of a sprite sheet again cuts no new CGImage, and the render's cleanup gives every cached crop back (#2814).
func TestDrawImageFromReusesCrops(t *testing.T) {
	var retainCount func(uintptr) int
	purego.RegisterLibFunc(&retainCount, load("/System/Library/Frameworks/CoreFoundation.framework/CoreFoundation"), "CFGetRetainCount")
	sheet := spriteSheet()
	d := driver.NewDrawing(nil)
	d.DrawImageFrom(sheet, 8, 0, 8, 8, 0, 0, 8, 8)
	d.DrawImageFrom(sheet, 0, 0, 8, 8, 8, 0, 8, 8)
	d.DrawTintedImageFrom(sheet, driver.RGB(0xff0000), 0, 0, 8, 8, 16, 0, 8, 8)
	n, restore := countCrops()
	defer restore()
	before := cropPixels.Load()
	r := &drawingRenderer{ctx: context.Background(), images: map[renderImageKey]*loadedImage{}, visiting: map[*driver.OffscreenCanvas]bool{}}
	for frame := range 3 {
		*n = 0
		bitmap, _, _, err := r.bitmap(d, driver.Size{Width: 24, Height: 8}, 1)
		if err != nil {
			t.Fatal(err)
		}
		got := image.NewRGBA(image.Rect(0, 0, 24, 8))
		copy(got.Pix, unsafe.Slice((*byte)(cgOffscreenBitmapData(bitmap)), len(got.Pix)))
		Release(bitmap)
		for i, want := range []color.RGBA{{0, 255, 0, 255}, {255, 255, 255, 255}, {255, 0, 0, 255}} {
			if px := got.RGBAAt(i*8+4, 4); px != want {
				t.Errorf("frame %d: draw %d pixel = %v, want %v", frame, i, px, want)
			}
		}
		if frame > 0 && *n != 0 {
			t.Errorf("frame %d cut %d new CGImages, want none", frame, *n)
		}
	}
	// Crops first: a crop of a tint holds the tint.
	var held []uintptr
	for _, img := range r.images {
		for _, crop := range img.crops {
			held = append(held, Retain(crop))
		}
	}
	for _, img := range r.images {
		for _, tint := range img.tints {
			held = append(held, Retain(tint.image))
		}
	}
	if len(held) != 4 {
		t.Errorf("crops and tints = %d, want 3 crops and 1 tint", len(held))
	}
	r.release()
	for _, ref := range held {
		if c := retainCount(ref); c != 1 {
			t.Errorf("retain count after release = %d, want 1", c)
		}
		Release(ref)
	}
	if after := cropPixels.Load(); after != before {
		t.Errorf("crop pixels = %d after release, want %d", after, before)
	}
}

// A sprite frame drawn in 8 colors at every frame neither re-tints its image nor cuts a new CGImage once warm (#2814).
func TestDrawImageFromManyTints(t *testing.T) {
	sheet := spriteSheet()
	d := driver.NewDrawing(nil)
	for i, c := range spriteTints {
		d.DrawTintedImageFrom(sheet, c, 0, 0, 8, 8, float32(i*8), 0, 8, 8)
	}
	n, restore := countCrops()
	defer restore()
	r := &drawingRenderer{ctx: context.Background(), images: map[renderImageKey]*loadedImage{}, visiting: map[*driver.OffscreenCanvas]bool{}}
	defer r.release()
	var tints map[driver.Color]uintptr
	for frame := range 3 {
		*n = 0
		bitmap, _, _, err := r.bitmap(d, driver.Size{Width: driver.Points(8 * len(spriteTints)), Height: 8}, 1)
		if err != nil {
			t.Fatal(err)
		}
		got := image.NewRGBA(image.Rect(0, 0, 8*len(spriteTints), 8))
		copy(got.Pix, unsafe.Slice((*byte)(cgOffscreenBitmapData(bitmap)), len(got.Pix)))
		Release(bitmap)
		for i, c := range spriteTints {
			if px, want := got.RGBAAt(i*8+4, 4), rgba(c); !nearRGBA(px, want) {
				t.Errorf("frame %d: tint %08x pixel = %v, want %v", frame, uint32(c), px, want)
			}
		}
		if len(r.images) != 1 {
			t.Fatalf("images = %d, want 1", len(r.images))
		}
		now := map[driver.Color]uintptr{}
		for _, img := range r.images {
			for _, tint := range img.tints {
				now[tint.color] = tint.image
			}
		}
		if frame > 0 {
			if *n != 0 {
				t.Errorf("frame %d cut %d new CGImages, want none", frame, *n)
			}
			if !maps.Equal(now, tints) {
				t.Errorf("frame %d re-tinted the image: tints %d, then %d", frame, len(tints), len(now))
			}
		}
		tints = now
	}
}

// BenchmarkPlaySpriteFrames draws 24 sprite-sheet frames per pass in 8 tints, as a busy fight draws its effects, and reports the CGImages cut and the tints made per pass (#2814).
func BenchmarkPlaySpriteFrames(b *testing.B) {
	sheet := spriteSheet()
	d := driver.NewDrawing(nil)
	for i := range 24 {
		d.DrawTintedImageFrom(sheet, spriteTints[i%len(spriteTints)], float32(i%2*8), 0, 8, 8, float32(i*8), 0, 16, 16)
	}
	ctx, img := bitmap(192, 16)
	defer runtime.KeepAlive(img)
	defer Release(ctx)
	host := CanvasHost{Ratio: canvastest.Scale}
	crops, restore := countCrops()
	defer restore()
	bitmapsLoaded.Do(loadBitmaps)
	prev := cgBitmapContextCreate
	defer func() { cgBitmapContextCreate = prev }()
	var tints int
	cgBitmapContextCreate = func(data uintptr, w, h, bits, row uintptr, space uintptr, info uint32) uintptr {
		if info == 1 { // premultipliedLast: a tinted copy
			tints++
		}
		return prev(data, w, h, bits, row, space, info)
	}
	Play(ctx, d, d.Ops, host)
	*crops, tints = 0, 0
	b.ReportAllocs()
	for b.Loop() {
		Play(ctx, d, d.Ops, host)
	}
	b.ReportMetric(float64(*crops)/float64(b.N), "crops/op")
	b.ReportMetric(float64(tints)/float64(b.N), "tints/op")
}

// A large image keeps fewer tints than a small one, and a tint it lets go takes its crops with it, giving their pixels back (#2814).
func TestLoadedImageTintLimitAndCrops(t *testing.T) {
	before := cropPixels.Load()
	for _, tc := range []struct{ side, keep int }{{8, maxImageTints}, {1024, minImageTints}} {
		px := image.NewRGBA(image.Rect(0, 0, tc.side, tc.side))
		side := driver.Points(tc.side)
		img := &loadedImage{image: rgbaImage(px.Pix, tc.side, tc.side), width: float64(tc.side), height: float64(tc.side), points: driver.Size{Width: side, Height: side}}
		frame := Rect(0, 0, 4, 4)
		for i := range maxImageTints + 1 {
			if tile, temporary := img.crop(frame, driver.RGB(uint32(i+1))); tile == 0 || temporary {
				t.Fatalf("side %d: crop %d = %#x, temporary %v", tc.side, i, tile, temporary)
			}
		}
		if len(img.tints) != tc.keep || len(img.crops) != tc.keep {
			t.Errorf("side %d: tints = %d, crops = %d, want %d", tc.side, len(img.tints), len(img.crops), tc.keep)
		}
		for key := range img.crops {
			if !slices.ContainsFunc(img.tints, func(t imageTint) bool { return t.color == key.tint }) {
				t.Errorf("side %d: crop kept for dropped tint %08x", tc.side, uint32(key.tint))
			}
		}
		if got := cropPixels.Load() - before; got != int64(16*tc.keep) || img.cropPixels != 16*tc.keep {
			t.Errorf("side %d: crop pixels = %d (image %d), want %d", tc.side, got, img.cropPixels, 16*tc.keep)
		}
		img.release()
		if after := cropPixels.Load(); after != before {
			t.Errorf("side %d: crop pixels = %d after release, want %d", tc.side, after, before)
		}
	}
}
