//go:build linux && !android

package linux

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

func encodeLinuxTestBMP32(w, h int, c color.RGBA) []byte {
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

func TestLinuxImageDecodeHostEndToEnd(t *testing.T) {
	if _, ok := driver.ImageDecodeHost.(driver.ImageByteDecoder); !ok {
		t.Fatal("linux init did not register driver.ImageDecodeHost")
	}

	// PNG decode + scale + probe + file decode.
	src := image.NewRGBA(image.Rect(0, 0, 120, 60))
	for y := range 60 {
		for x := range 120 {
			src.SetRGBA(x, y, color.RGBA{0x22, 0x66, 0xaa, 0xff})
		}
	}
	var pngBuf bytes.Buffer
	if err := png.Encode(&pngBuf, src); err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()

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
	if px := d.Image.RGBAAt(30, 15); px != (color.RGBA{0x22, 0x66, 0xaa, 0xff}) {
		t.Fatalf("DecodeImage(png) pixel = %v, want {34 102 170 255}", px)
	}

	// Oversized check rejects before decoding.
	if _, err := core.DecodeImage(ctx, pngBuf.Bytes(), core.DecodeImageOptions{MaxPixels: 100}); !errors.Is(err, core.ErrImageTooLarge) {
		t.Fatalf("DecodeImage(MaxPixels=100) err = %v, want ErrImageTooLarge", err)
	}

	// 32-bit Windows 3.x BMP (bytes and local file).
	bmpRaw := encodeLinuxTestBMP32(200, 100, color.RGBA{0x12, 0x34, 0x56, 0xff})
	bw, bh, err := core.ProbeImage(ctx, bmpRaw)
	if err != nil || bw != 200 || bh != 100 {
		t.Fatalf("ProbeImage(bmp) = (%d, %d, %v), want (200, 100, nil)", bw, bh, err)
	}
	bd, err := core.DecodeImage(ctx, bmpRaw, core.DecodeImageOptions{MaxEdge: 100})
	if err != nil {
		t.Fatalf("DecodeImage(bmp): %v", err)
	}
	if bd.Width != 200 || bd.Height != 100 || bd.Image.Rect.Dx() != 100 || bd.Image.Rect.Dy() != 50 {
		t.Fatalf("DecodeImage(bmp) = orig %dx%d scaled %v, want 200x100 -> 100x50", bd.Width, bd.Height, bd.Image.Rect)
	}
	if px := bd.Image.RGBAAt(50, 25); px != (color.RGBA{0x12, 0x34, 0x56, 0xff}) {
		t.Fatalf("DecodeImage(bmp) pixel = %v, want {18 52 86 255}", px)
	}

	bmpPath := filepath.Join(t.TempDir(), "pasted-image.bmp")
	if err := os.WriteFile(bmpPath, bmpRaw, 0o600); err != nil {
		t.Fatal(err)
	}
	fw, fh, err := core.ProbeImageFile(ctx, bmpPath)
	if err != nil || fw != 200 || fh != 100 {
		t.Fatalf("ProbeImageFile(bmp) = (%d, %d, %v), want (200, 100, nil)", fw, fh, err)
	}
	fd, err := core.DecodeImageFile(ctx, bmpPath, core.DecodeImageOptions{MaxEdge: 100})
	if err != nil || fd.Image.Rect.Dx() != 100 || fd.Image.Rect.Dy() != 50 {
		t.Fatalf("DecodeImageFile(bmp) = %+v, %v", fd, err)
	}

	// Corrupt input returns an error cleanly.
	if _, err := core.DecodeImage(ctx, []byte("not an image"), core.DecodeImageOptions{}); err == nil {
		t.Fatal("DecodeImage(corrupt) succeeded, want error")
	}
}

// A still image's one frame is DecodeImage's, turned by its EXIF orientation too, whichever decoder reads it; an animation's first frame is what DecodeImage gives of it.
func TestLinuxImageFramesMatchDecodeImage(t *testing.T) {
	pal := color.Palette{color.RGBA{}, color.RGBA{200, 10, 10, 255}, color.RGBA{10, 200, 10, 255}}
	frame := func(at int) *image.Paletted {
		m := image.NewPaletted(image.Rect(0, 0, 32, 16), pal)
		for i := range m.Pix {
			m.Pix[i] = uint8((i/32/4 + i%32/8 + at) % 3)
		}
		return m
	}
	encode := func(write func(*bytes.Buffer) error) []byte {
		var b bytes.Buffer
		if err := write(&b); err != nil {
			t.Fatal(err)
		}
		return b.Bytes()
	}
	jpg := encode(func(b *bytes.Buffer) error { return jpeg.Encode(b, frame(0), nil) })
	// Orientation 6 in an APP1 segment after the start marker.
	exif := "\xff\xe1\x00\x22Exif\x00\x00MM\x00\x2a\x00\x00\x00\x08\x00\x01\x01\x12\x00\x03\x00\x00\x00\x01\x00\x06\x00\x00\x00\x00\x00\x00"
	webp, err := os.ReadFile("../imagedecode/testdata/green-half-lossy-16x16.webp")
	if err != nil {
		t.Fatal(err)
	}
	for name, c := range map[string]struct {
		data         []byte
		w, h, frames int
	}{
		"png":         {encode(func(b *bytes.Buffer) error { return png.Encode(b, frame(0)) }), 32, 16, 1},
		"jpeg":        {jpg, 32, 16, 1},
		"turned jpeg": {append([]byte(string(jpg[:2])+exif), jpg[2:]...), 16, 32, 1},
		"still gif":   {encode(func(b *bytes.Buffer) error { return gif.Encode(b, frame(0), nil) }), 32, 16, 1},
		"still webp":  {webp, 16, 16, 1},
		"animated gif": {encode(func(b *bytes.Buffer) error {
			return gif.EncodeAll(b, &gif.GIF{Image: []*image.Paletted{frame(0), frame(1)}, Delay: []int{5, 5}})
		}), 32, 16, 2},
	} {
		for _, opts := range []core.DecodeImageOptions{{}, {MaxEdge: 8}} {
			want, err := core.DecodeImage(t.Context(), c.data, opts)
			if err != nil {
				t.Fatalf("%s: DecodeImage: %v", name, err)
			}
			d, err := core.DecodeImageFrames(t.Context(), c.data, opts)
			if err != nil {
				t.Fatalf("%s: %v", name, err)
			}
			if d.Width != c.w || d.Height != c.h || d.Width != want.Width || d.Height != want.Height || len(d.Delays) != c.frames {
				t.Errorf("%s: %dx%d with delays %v, DecodeImage gives %dx%d", name, d.Width, d.Height, d.Delays, want.Width, want.Height)
			}
			n := 0
			for m, err := range d.Frames {
				if err != nil {
					t.Fatalf("%s: frame %d: %v", name, n, err)
				}
				// The backend scales an animation's first frame with a filter of its own.
				if n == 0 && (opts.MaxEdge == 0 || c.frames == 1) && (m.Rect != want.Image.Rect || !bytes.Equal(m.Pix, want.Image.Pix)) {
					t.Errorf("%s with %+v: the first frame is not DecodeImage's image", name, opts)
				}
				n++
			}
			if n != c.frames {
				t.Errorf("%s: %d frames, want %d", name, n, c.frames)
			}
		}
	}
}
