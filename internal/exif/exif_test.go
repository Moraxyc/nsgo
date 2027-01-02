package exif

import (
	"bytes"
	"encoding/binary"
	"image"
	"io"
	"testing"

	"github.com/nsgo-dev/nsgo/internal/exif/exiftest"
)

func TestOrientation(t *testing.T) {
	for _, format := range exiftest.Formats {
		for turn := 1; turn <= 8; turn++ {
			if got := Orientation(bytes.NewReader(exiftest.Encode(format, turn))); got != turn {
				t.Errorf("%s: Orientation = %d, want %d", format, got, turn)
			}
			if got := PrefixedWebP(bytes.NewReader(exiftest.Encode(format, turn))); got != (format == exiftest.PrefixedWebP) {
				t.Errorf("%s: PrefixedWebP = %v", format, got)
			}
		}
	}
	jpg := exiftest.EncodeStored("jpeg", 20, 30, 1)
	png := exiftest.EncodeStored("png", 20, 30, 1)
	webp := exiftest.Encode("webp", 6)
	little := exiftest.TIFF(binary.LittleEndian, 6)
	prefixed := append([]byte("Exif\x00\x00"), little...)
	xmp := []byte("\xff\xd8\xff\xe1\x00\x10http://ns.ado\x00")
	flagless := bytes.Clone(webp)
	flagless[20] = 0
	for _, c := range []struct {
		name string
		data []byte
		want int
	}{
		{"little endian", exiftest.WithEXIF(jpg, little), 6},
		{"after XMP in an APP1 of its own", append(xmp, exiftest.WithEXIF(jpg, little)[2:]...), 6},
		{"a WebP's with a JPEG's prefix", exiftest.WithEXIF(webpPlain(webp), prefixed), 6},
		{"a WebP whose header declares none", flagless, 1},
		// ImageIO and Chromium leave these as they are stored too.
		{"a PNG's after its pixels", bytes.Join([][]byte{png[:len(png)-12], exiftest.PNGChunk("eXIf", little), png[len(png)-12:]}, nil), 1},
		{"out of range", exiftest.WithEXIF(png, exiftest.TIFF(binary.BigEndian, 9)), 1},
		{"zero", exiftest.WithEXIF(png, exiftest.TIFF(binary.BigEndian, 0)), 1},
		{"cut", exiftest.WithEXIF(png, little[:20]), 1},
		{"a JPEG without", jpg, 1},
		{"no image", []byte("not an image, of any format at all"), 1},
		{"nothing", nil, 1},
	} {
		if got := Orientation(bytes.NewReader(c.data)); got != c.want {
			t.Errorf("%s: Orientation = %d, want %d", c.name, got, c.want)
		}
	}
	// Any cut of a file is read without panicking.
	for _, format := range exiftest.Formats {
		data := exiftest.Encode(format, 6)
		for n := range data {
			Orientation(bytes.NewReader(data[:n]))
		}
	}
}

// webpPlain returns the simple file inside an extended one of exiftest's.
func webpPlain(data []byte) []byte {
	chunk := data[30 : len(data)-8-26]
	b := append([]byte("RIFF\x00\x00\x00\x00WEBP"), chunk...)
	binary.LittleEndian.PutUint32(b[4:], uint32(len(b)-8))
	return b
}

type countingReader struct {
	io.ReaderAt
	n int
}

func (r *countingReader) ReadAt(p []byte, off int64) (int, error) {
	n, err := r.ReaderAt.ReadAt(p, off)
	r.n += n
	return n, err
}

// TestOrientationReadsHeaders holds the reader to the headers, whatever the pixels or a thumbnail in the EXIF take.
func TestOrientationReadsHeaders(t *testing.T) {
	thumbnail := append(exiftest.TIFF(binary.BigEndian, 6), make([]byte, 60000)...)
	for _, format := range exiftest.Formats[:2] {
		r := &countingReader{ReaderAt: bytes.NewReader(exiftest.WithEXIF(exiftest.EncodeStored(format, 400, 600, 6), thumbnail))}
		if got := Orientation(r); got != 6 || r.n > 200 {
			t.Errorf("%s: Orientation = %d after reading %d bytes, want 6 from the headers", format, got, r.n)
		}
	}
}

func TestOrient(t *testing.T) {
	// Sides around the tiles OrientPixels works in.
	for _, size := range []image.Point{{20, 30}, {1, 1}, {2, 64}, {33, 31}, {100, 65}} {
		want := Orient(exiftest.Stored(size.X, size.Y, 1), 1)
		for turn := 1; turn <= 8; turn++ {
			stored := exiftest.Stored(size.X, size.Y, turn)
			got := Orient(stored, turn)
			if got.Rect != want.Rect || !bytes.Equal(got.Pix, want.Pix) {
				t.Errorf("%v: orientation %d does not turn upright", size, turn)
			}
			// Part of a larger picture, whose rows are padded.
			padded := image.NewRGBA(image.Rect(-3, -2, stored.Bounds().Dx()+5, stored.Bounds().Dy()+1))
			sub := padded.SubImage(stored.Bounds()).(*image.RGBA)
			for y := range sub.Rect.Dy() {
				for x := range sub.Rect.Dx() {
					sub.Set(x, y, stored.At(x, y))
				}
			}
			if got := Orient(sub, turn); turn > 1 && !bytes.Equal(got.Pix, want.Pix) {
				t.Errorf("%v: orientation %d does not turn a padded picture upright", size, turn)
			}
		}
	}
}

func BenchmarkOrientPixels(b *testing.B) {
	const w, h = 4000, 3000
	src, dst := make([]byte, w*h*4), make([]byte, w*h*4)
	for _, turn := range []int{3, 6} {
		b.Run([]string{3: "half", 6: "quarter"}[turn], func(b *testing.B) {
			b.SetBytes(int64(len(src)))
			for b.Loop() {
				OrientPixels(dst, src, w, h, w*4, turn)
			}
		})
	}
}

func TestLargeOffsets(t *testing.T) {
	// Truncated TIFF headers must return 1 without panicking.
	for _, short := range [][]byte{nil, {}, []byte("MM"), []byte("II\x2a\x00\x00\x00")} {
		if got := tiffOrientation(bytes.NewReader(short)); got != 1 {
			t.Fatalf("tiffOrientation(%x) = %d, want 1", short, got)
		}
	}

	// Offsets at or above 0x80000000 become negative ints on 32-bit builds if
	// converted before bounds checking; both byte orders must return 1 safely.
	offsets := []uint32{0x80000000, 0x80000001, 0xFFFFFFF0, 0xFFFFFFFF}
	for _, endian := range []struct {
		magic string
		order binary.ByteOrder
	}{
		{"II", binary.LittleEndian},
		{"MM", binary.BigEndian},
	} {
		for _, off := range offsets {
			tiff := make([]byte, 24)
			copy(tiff[:2], endian.magic)
			endian.order.PutUint16(tiff[2:4], 0x002a)
			endian.order.PutUint32(tiff[4:8], off)
			if got := tiffOrientation(bytes.NewReader(tiff)); got != 1 {
				t.Fatalf("%s offset %#x: tiffOrientation = %d, want 1", endian.magic, off, got)
			}

			// Also exercise via JPEG APP1 parsing.
			seg := append([]byte("Exif\x00\x00"), tiff...)
			app1 := []byte{0xFF, 0xE1, 0, 0}
			binary.BigEndian.PutUint16(app1[2:], uint16(len(seg)+2))
			jpegBytes := append([]byte{0xFF, 0xD8}, append(app1, seg...)...)
			jpegBytes = append(jpegBytes, 0xFF, 0xD9)
			if got := Orientation(bytes.NewReader(jpegBytes)); got != 1 {
				t.Fatalf("%s offset %#x via JPEG: orientation = %d, want 1", endian.magic, off, got)
			}
		}
	}

	// Valid IFD0 offset with an entry count whose entry offset runs past len(t).
	tiff := make([]byte, 20)
	copy(tiff[:2], "MM")
	binary.BigEndian.PutUint16(tiff[2:4], 0x002a)
	binary.BigEndian.PutUint32(tiff[4:8], 8)
	binary.BigEndian.PutUint16(tiff[8:10], 0xFFFF)
	if got := tiffOrientation(bytes.NewReader(tiff)); got != 1 {
		t.Fatalf("huge IFD entry count: tiffOrientation = %d, want 1", got)
	}
}
