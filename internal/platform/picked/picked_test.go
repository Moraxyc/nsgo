package picked

import (
	"bytes"
	"encoding/binary"
	"hash/crc32"
	"image"
	"image/color"
	"image/jpeg"
	"image/png"
	"math"
	"os"
	"path/filepath"
	"runtime"
	"testing"

	"github.com/nsgo-dev/nsgo/internal/driver"
)

// withOrientation returns a JPEG of m carrying EXIF orientation turn.
func withOrientation(t *testing.T, m image.Image, turn uint16) []byte {
	var b bytes.Buffer
	if err := jpeg.Encode(&b, m, nil); err != nil {
		t.Fatal(err)
	}
	tiff := []byte("MM\x00\x2a\x00\x00\x00\x08\x00\x01")
	entry := make([]byte, 12)
	binary.BigEndian.PutUint16(entry, 0x0112)
	binary.BigEndian.PutUint16(entry[2:], 3)
	binary.BigEndian.PutUint32(entry[4:], 1)
	binary.BigEndian.PutUint16(entry[8:], turn)
	seg := append([]byte("Exif\x00\x00"), append(append(tiff, entry...), 0, 0, 0, 0)...)
	app1 := []byte{0xFF, 0xE1, 0, 0}
	binary.BigEndian.PutUint16(app1[2:], uint16(len(seg)+2))
	out := append([]byte{0xFF, 0xD8}, append(app1, seg...)...)
	return append(out, b.Bytes()[2:]...)
}

func picture(w, h int) *image.RGBA {
	m := image.NewRGBA(image.Rect(0, 0, w, h))
	for y := range h {
		for x := range w {
			c := color.RGBA{0, 0, 255, 255}
			if x < w/2 {
				c = color.RGBA{255, 0, 0, 255}
			}
			m.Set(x, y, c)
		}
	}
	return m
}

// TestPhotoEncodesTheFrame encodes a BGRA camera frame whose rows are padded: the JPEG keeps its colors, in RGB, and is scaled to MaxDimension.
func TestPhotoEncodesTheFrame(t *testing.T) {
	const width, height, stride = 8, 4, 40
	pix := make([]byte, stride*height)
	for y := range height {
		for x := range width {
			// Blue in BGRA order, its alpha left 0 as some cameras do.
			pix[y*stride+x*4] = 255
		}
	}
	for _, c := range []struct {
		r    driver.PickRequest
		size driver.Size
	}{
		{driver.PickRequest{Limit: 1}, driver.Size{Width: 8, Height: 4}},
		{driver.PickRequest{Limit: 1, MaxDimension: 4, Quality: 0.5}, driver.Size{Width: 4, Height: 2}},
	} {
		f, err := Photo(c.r, pix, width, height, stride)
		if err != nil {
			t.Fatal(err)
		}
		if f.MIME != "image/jpeg" || f.Name != "photo.jpg" || f.Size != c.size {
			t.Errorf("%+v: the photo is %s %s %v", c.r, f.Name, f.MIME, f.Size)
		}
		m, err := jpeg.Decode(bytes.NewReader(f.Data))
		if err != nil {
			t.Fatal(err)
		}
		if b := m.Bounds(); b.Dx() != int(c.size.Width) || b.Dy() != int(c.size.Height) {
			t.Errorf("%+v: the JPEG is %v", c.r, b)
		}
		if r, g, b, _ := m.At(1, 1).RGBA(); r > 0x2000 || g > 0x2000 || b < 0xd000 {
			t.Errorf("%+v: a blue pixel reads %x %x %x", c.r, r, g, b)
		}
	}
	if _, err := Photo(driver.PickRequest{}, pix[:stride*3], width, height, stride); err == nil {
		t.Error("a short frame was encoded")
	}
}

func TestPrepare(t *testing.T) {
	photo := withOrientation(t, picture(40, 20), 6)
	if got := orientation(photo); got != 6 {
		t.Fatalf("orientation = %d", got)
	}
	var shot bytes.Buffer
	png.Encode(&shot, picture(400, 100))

	// Kept as they are, with their sizes as they show.
	files := Prepare(driver.PickRequest{Limit: 5}, []driver.PickedFile{{Name: "IMG_1.JPG", Data: photo}, {Name: "shot", Data: shot.Bytes()}})
	if len(files) != 2 || !bytes.Equal(files[0].Data, photo) || files[0].Size != (driver.Size{Width: 20, Height: 40}) ||
		files[1].Name != "shot.png" || files[1].Size != (driver.Size{Width: 400, Height: 100}) {
		t.Fatalf("kept = %+v", files)
	}

	// Scaled down: turned upright, a PNG stays a PNG.
	files = Prepare(driver.PickRequest{Limit: 1, MaxDimension: 10}, []driver.PickedFile{{Name: "IMG_1.JPG", Data: photo},
		{Name: "second.png", Data: shot.Bytes()}})
	if len(files) != 1 || files[0].MIME != "image/jpeg" || files[0].Size != (driver.Size{Width: 5, Height: 10}) {
		t.Fatalf("scaled = %+v", files)
	}
	m, err := jpeg.Decode(bytes.NewReader(files[0].Data))
	if err != nil || m.Bounds().Dx() != 5 || m.Bounds().Dy() != 10 {
		t.Fatalf("decoded %v, %v", m.Bounds(), err)
	}
	// Orientation 6 turns clockwise: the left half, red, ends on top.
	if r, _, b, _ := m.At(2, 1).RGBA(); r < b {
		t.Fatalf("the photo was not turned upright: %v", m.At(2, 1))
	}
	files = Prepare(driver.PickRequest{Limit: 1, MaxDimension: 100}, []driver.PickedFile{{Name: "s.png", Data: shot.Bytes()}})
	if files[0].MIME != "image/png" || files[0].Size != (driver.Size{Width: 100, Height: 25}) {
		t.Fatalf("png = %+v", files[0])
	}
	// A quality encodes JPEGs again.
	files = Prepare(driver.PickRequest{Limit: 1, Quality: 0.2}, []driver.PickedFile{{Name: "a.jpg", Data: photo}})
	if bytes.Equal(files[0].Data, photo) || files[0].Size != (driver.Size{Width: 20, Height: 40}) {
		t.Fatalf("requality = %+v", files[0].Size)
	}
}

func TestExifOrientationLargeOffsets(t *testing.T) {
	// Truncated TIFF headers must return 1 without panicking.
	for _, short := range [][]byte{nil, {}, []byte("MM"), []byte("II\x2a\x00\x00\x00")} {
		if got := exifOrientation(short); got != 1 {
			t.Fatalf("exifOrientation(%x) = %d, want 1", short, got)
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
			if got := exifOrientation(tiff); got != 1 {
				t.Fatalf("%s offset %#x: exifOrientation = %d, want 1", endian.magic, off, got)
			}

			// Also exercise via JPEG APP1 parsing.
			seg := append([]byte("Exif\x00\x00"), tiff...)
			app1 := []byte{0xFF, 0xE1, 0, 0}
			binary.BigEndian.PutUint16(app1[2:], uint16(len(seg)+2))
			jpegBytes := append([]byte{0xFF, 0xD8}, append(app1, seg...)...)
			jpegBytes = append(jpegBytes, 0xFF, 0xD9)
			if got := orientation(jpegBytes); got != 1 {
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
	if got := exifOrientation(tiff); got != 1 {
		t.Fatalf("huge IFD entry count: exifOrientation = %d, want 1", got)
	}
}

// pngHeaderOnly returns a tiny PNG carrying a valid IHDR declaring w×h pixels
// and an empty IEND, enough for png.DecodeConfig to report w×h while a full
// png.Decode would allocate w*h*4 bytes upfront.
func pngHeaderOnly(w, h uint32) []byte {
	var out bytes.Buffer
	out.WriteString("\x89PNG\r\n\x1a\n")
	writeChunk := func(kind string, data []byte) {
		var lenBuf [4]byte
		binary.BigEndian.PutUint32(lenBuf[:], uint32(len(data)))
		out.Write(lenBuf[:])
		out.WriteString(kind)
		out.Write(data)
		crc := crc32.NewIEEE()
		crc.Write([]byte(kind))
		crc.Write(data)
		var crcBuf [4]byte
		binary.BigEndian.PutUint32(crcBuf[:], crc.Sum32())
		out.Write(crcBuf[:])
	}
	ihdr := make([]byte, 13)
	binary.BigEndian.PutUint32(ihdr[0:4], w)
	binary.BigEndian.PutUint32(ihdr[4:8], h)
	ihdr[8] = 8 // bit depth
	ihdr[9] = 6 // RGBA
	writeChunk("IHDR", ihdr)
	writeChunk("IEND", nil)
	return out.Bytes()
}

func TestPrepareSkipsDecodeOverPixelBudget(t *testing.T) {
	if !withinPixelBudget(12032, 9024) {
		t.Fatal("12032x9024 should fit within maxBitmapPixels")
	}
	for _, bad := range [][2]int{
		{12033, 9024},
		{60000, 60000},
		{0, 100},
		{100, 0},
		{-10, 10},
		{math.MaxInt32, math.MaxInt32},
	} {
		if withinPixelBudget(bad[0], bad[1]) {
			t.Fatalf("withinPixelBudget(%d, %d) = true, want false", bad[0], bad[1])
		}
	}

	bomb := pngHeaderOnly(60000, 60000)
	var before, after runtime.MemStats
	runtime.ReadMemStats(&before)
	files := Prepare(driver.PickRequest{Limit: 1, MaxDimension: 2048}, []driver.PickedFile{
		{Name: "bomb.png", Data: bomb},
	})
	runtime.ReadMemStats(&after)

	if len(files) != 1 {
		t.Fatalf("len(files) = %d, want 1", len(files))
	}
	if !bytes.Equal(files[0].Data, bomb) {
		t.Fatal("over-budget PNG bytes were modified instead of kept unchanged")
	}
	if files[0].MIME != "image/png" || files[0].Size != (driver.Size{Width: 60000, Height: 60000}) {
		t.Fatalf("over-budget PNG metadata = %s %v, want image/png 60000x60000", files[0].MIME, files[0].Size)
	}
	if delta := after.TotalAlloc - before.TotalAlloc; delta > 10<<20 {
		t.Fatalf("Prepare allocated %d bytes for an over-budget PNG, want < 10 MiB", delta)
	}
}

func TestReadFilesTooLargeAnswersSizeOnly(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("sparse truncate is Unix-shaped here")
	}
	dir := t.TempDir()
	big := filepath.Join(dir, "big.png")
	f, err := os.Create(big)
	if err != nil {
		t.Fatal(err)
	}
	if err := f.Truncate(maxPickedFileBytes + 1); err != nil {
		t.Fatal(err)
	}
	if err := f.Close(); err != nil {
		t.Fatal(err)
	}
	small := filepath.Join(dir, "small.png")
	if err := os.WriteFile(small, []byte("hi"), 0o644); err != nil {
		t.Fatal(err)
	}
	files := ReadFiles(driver.PickRequest{Limit: 4}, []string{big, small, "/dev/zero"})
	if len(files) != 2 {
		t.Fatalf("len(files) = %d, want 2 (big answered size-only, /dev/zero left out)", len(files))
	}
	if files[0].Name != "big.png" || files[0].TooLarge != maxPickedFileBytes+1 || len(files[0].Data) != 0 {
		t.Fatalf("big file = %+v, want name with TooLarge %d and no Data", files[0], maxPickedFileBytes+1)
	}
	if string(files[1].Data) != "hi" {
		t.Fatalf("small file data = %q, want hi", files[1].Data)
	}
}
