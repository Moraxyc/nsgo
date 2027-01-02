//go:build darwin

package apple

import (
	"bytes"
	"context"
	"encoding/binary"
	"errors"
	"image"
	"image/color"
	"image/gif"
	"image/jpeg"
	"image/png"
	"os"
	"path/filepath"
	"testing"

	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/internal/driver"
)

func encodeAppleTestBMP32(w, h int, c color.RGBA) []byte {
	pix := w * h * 4
	b := make([]byte, 54+pix)
	b[0], b[1] = 'B', 'M'
	binary.LittleEndian.PutUint32(b[2:6], uint32(len(b)))
	binary.LittleEndian.PutUint32(b[10:14], 54)
	binary.LittleEndian.PutUint32(b[14:18], 40)
	binary.LittleEndian.PutUint32(b[18:22], uint32(w))
	binary.LittleEndian.PutUint32(b[22:26], uint32(h))
	binary.LittleEndian.PutUint16(b[26:28], 1)
	binary.LittleEndian.PutUint16(b[28:30], 32)
	binary.LittleEndian.PutUint32(b[34:38], uint32(pix))
	for off := 54; off < len(b); off += 4 {
		b[off+0] = c.B
		b[off+1] = c.G
		b[off+2] = c.R
		b[off+3] = 0
	}
	return b
}

func injectJPEGExifOrientation(t *testing.T, jpg []byte, orientation uint16) []byte {
	t.Helper()
	if len(jpg) < 2 || jpg[0] != 0xff || jpg[1] != 0xd8 {
		t.Fatal("not a JPEG")
	}
	// Minimal little-endian TIFF with 1 IFD entry (tag 0x0112 Orientation).
	var tiff bytes.Buffer
	tiff.WriteString("Exif\x00\x00")
	tiff.WriteString("II")
	_ = binary.Write(&tiff, binary.LittleEndian, uint16(42))
	_ = binary.Write(&tiff, binary.LittleEndian, uint32(8))
	_ = binary.Write(&tiff, binary.LittleEndian, uint16(1))
	_ = binary.Write(&tiff, binary.LittleEndian, uint16(0x0112))
	_ = binary.Write(&tiff, binary.LittleEndian, uint16(3)) // SHORT
	_ = binary.Write(&tiff, binary.LittleEndian, uint32(1))
	_ = binary.Write(&tiff, binary.LittleEndian, orientation)
	_ = binary.Write(&tiff, binary.LittleEndian, uint16(0))
	_ = binary.Write(&tiff, binary.LittleEndian, uint32(0))
	seg := tiff.Bytes()
	var out bytes.Buffer
	out.Write(jpg[:2])
	out.Write([]byte{0xff, 0xe1})
	_ = binary.Write(&out, binary.BigEndian, uint16(len(seg)+2))
	out.Write(seg)
	out.Write(jpg[2:])
	return out.Bytes()
}

func TestAppleImageDecodeHostEndToEnd(t *testing.T) {
	if _, ok := driver.ImageDecodeHost.(driver.ImageByteDecoder); !ok {
		t.Fatal("apple init did not register driver.ImageDecodeHost")
	}
	ctx := context.Background()

	// Premultiplied PNG decode, scaling, and probing.
	src := image.NewNRGBA(image.Rect(0, 0, 120, 60))
	for y := range 60 {
		for x := range 120 {
			src.SetNRGBA(x, y, color.NRGBA{0x80, 0x40, 0x20, 0x80})
		}
	}
	var pngBuf bytes.Buffer
	if err := png.Encode(&pngBuf, src); err != nil {
		t.Fatal(err)
	}
	w, h, err := core.ProbeImage(ctx, pngBuf.Bytes())
	if err != nil || w != 120 || h != 60 {
		t.Fatalf("ProbeImage(png) = (%d, %d, %v), want (120, 60, nil)", w, h, err)
	}
	d, err := core.DecodeImage(ctx, pngBuf.Bytes(), core.DecodeImageOptions{MaxEdge: 60})
	if err != nil {
		t.Fatalf("DecodeImage(png): %v", err)
	}
	if d.Width != 120 || d.Height != 60 || d.Image.Rect.Dx() != 60 || d.Image.Rect.Dy() != 30 {
		t.Fatalf("DecodeImage(png) = orig %dx%d scaled %v, want 120x60 -> 60x30", d.Width, d.Height, d.Image.Rect)
	}
	px := d.Image.RGBAAt(30, 15)
	if px.A < 0x7e || px.A > 0x82 || px.R > px.A || px.G > px.A || px.B > px.A {
		t.Fatalf("DecodeImage(png) pixel = %v, want premultiplied sRGB near {64 32 16 128}", px)
	}

	// Pixel budget rejects before decoding.
	if _, err := core.DecodeImage(ctx, pngBuf.Bytes(), core.DecodeImageOptions{MaxPixels: 100}); !errors.Is(err, core.ErrImageTooLarge) {
		t.Fatalf("DecodeImage(MaxPixels=100) err = %v, want ErrImageTooLarge", err)
	}

	// EXIF orientation 6 (90 deg CW): 16x8 raw becomes 8x16 upright.
	rectImg := image.NewRGBA(image.Rect(0, 0, 16, 8))
	for y := range 8 {
		for x := range 16 {
			if x < 8 {
				rectImg.SetRGBA(x, y, color.RGBA{0xff, 0, 0, 0xff})
			} else {
				rectImg.SetRGBA(x, y, color.RGBA{0, 0, 0xff, 0xff})
			}
		}
	}
	var jpgBuf bytes.Buffer
	if err := jpeg.Encode(&jpgBuf, rectImg, &jpeg.Options{Quality: 95}); err != nil {
		t.Fatal(err)
	}
	rotJPG := injectJPEGExifOrientation(t, jpgBuf.Bytes(), 6)
	jw, jh, err := core.ProbeImage(ctx, rotJPG)
	if err != nil || jw != 8 || jh != 16 {
		t.Fatalf("ProbeImage(exif=6) = (%d, %d, %v), want (8, 16, nil)", jw, jh, err)
	}
	jd, err := core.DecodeImage(ctx, rotJPG, core.DecodeImageOptions{})
	if err != nil {
		t.Fatalf("DecodeImage(exif=6): %v", err)
	}
	if jd.Width != 8 || jd.Height != 16 || jd.Image.Rect.Dx() != 8 || jd.Image.Rect.Dy() != 16 {
		t.Fatalf("DecodeImage(exif=6) = orig %dx%d img %v, want 8x16", jd.Width, jd.Height, jd.Image.Rect)
	}
	// Left red half rotated 90 deg CW lands on top half; right blue half lands on bottom half.
	topPx := jd.Image.RGBAAt(4, 2)
	botPx := jd.Image.RGBAAt(4, 13)
	if topPx.R < 200 || topPx.B > 50 || botPx.B < 200 || botPx.R > 50 {
		t.Fatalf("exif=6 top=%v bot=%v, want red top and blue bottom", topPx, botPx)
	}
	jf, err := core.DecodeImageFrames(ctx, rotJPG, core.DecodeImageOptions{})
	if err != nil || jf.Width != 8 || jf.Height != 16 || len(jf.Delays) != 1 {
		t.Fatalf("DecodeImageFrames(exif=6) = %+v, %v, want one frame of 8x16", jf, err)
	}
	for m, err := range jf.Frames {
		if err != nil || !bytes.Equal(m.Pix, jd.Image.Pix) {
			t.Fatalf("DecodeImageFrames(exif=6) gives another image than DecodeImage: %v", err)
		}
	}

	// Animated GIF with sub-rect frame 0 reports full logical canvas.
	pal := color.Palette{color.Transparent, color.RGBA{0, 0xff, 0, 0xff}}
	f0 := image.NewPaletted(image.Rect(4, 2, 12, 6), pal)
	for y := 2; y < 6; y++ {
		for x := 4; x < 12; x++ {
			f0.SetColorIndex(x, y, 1)
		}
	}
	var gifBuf bytes.Buffer
	if err := gif.EncodeAll(&gifBuf, &gif.GIF{
		Image: []*image.Paletted{f0, f0},
		Delay: []int{10, 10},
		Config: image.Config{
			ColorModel: pal,
			Width:      20,
			Height:     10,
		},
	}); err != nil {
		t.Fatal(err)
	}
	gw, gh, err := core.ProbeImage(ctx, gifBuf.Bytes())
	if err != nil || gw != 20 || gh != 10 {
		t.Fatalf("ProbeImage(gif) = (%d, %d, %v), want (20, 10, nil)", gw, gh, err)
	}

	// File probing and decoding for BMP.
	bmpRaw := encodeAppleTestBMP32(40, 20, color.RGBA{0x12, 0x34, 0x56, 0xff})
	bmpPath := filepath.Join(t.TempDir(), "pic.bmp")
	if err := os.WriteFile(bmpPath, bmpRaw, 0o600); err != nil {
		t.Fatal(err)
	}
	bw, bh, err := core.ProbeImageFile(ctx, bmpPath)
	if err != nil || bw != 40 || bh != 20 {
		t.Fatalf("ProbeImageFile(bmp) = (%d, %d, %v), want (40, 20, nil)", bw, bh, err)
	}
	bd, err := core.DecodeImageFile(ctx, bmpPath, core.DecodeImageOptions{MaxEdge: 20})
	if err != nil || bd.Width != 40 || bd.Height != 20 || bd.Image.Rect.Dx() != 20 || bd.Image.Rect.Dy() != 10 {
		t.Fatalf("DecodeImageFile(bmp) = %+v, %v", bd, err)
	}

	// SVG and corrupt input fail cleanly.
	if _, err := core.DecodeImage(ctx, []byte("<svg xmlns='http://www.w3.org/2000/svg'/>"), core.DecodeImageOptions{}); !errors.Is(err, image.ErrFormat) {
		t.Fatalf("DecodeImage(svg) err = %v, want image.ErrFormat", err)
	}
	if _, err := core.DecodeImage(ctx, []byte("not an image"), core.DecodeImageOptions{}); err == nil {
		t.Fatal("DecodeImage(corrupt) succeeded, want error")
	}
}
