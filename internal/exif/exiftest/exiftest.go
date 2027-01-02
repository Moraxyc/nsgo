// Package exiftest makes images whose EXIF orientation turns them, for the tests of every decoder: each shows the same picture once upright.
package exiftest

import (
	"bytes"
	"embed"
	"encoding/binary"
	"fmt"
	"hash/crc32"
	"image"
	"image/color"
	"image/jpeg"
	"image/png"
)

// Width and Height are the upright size in pixels of the pictures Encode makes.
const Width, Height = 20, 30

// Formats are the formats Encode writes.
var Formats = []string{"jpeg", "png", "webp", PrefixedWebP}

// PrefixedWebP is the format of a WebP whose EXIF keeps a JPEG's prefix, as some writers leave it.
const PrefixedWebP = "prefixed-webp"

// Corners are the colors of the upright picture's quarters: top left, top right, bottom left and bottom right.
var Corners = [4]color.RGBA{{0xe0, 0x20, 0x20, 0xff}, {0x20, 0xc0, 0x20, 0xff}, {0x20, 0x20, 0xe0, 0xff}, {0xe0, 0xe0, 0x20, 0xff}}

// stored holds a camera's picture as it stores it for one orientation.
type stored struct{ w, h, turn int }

func (s stored) ColorModel() color.Model { return color.RGBAModel }

func (s stored) Bounds() image.Rectangle {
	if s.turn >= 5 {
		return image.Rect(0, 0, s.h, s.w)
	}
	return image.Rect(0, 0, s.w, s.h)
}

// At finds where the upright picture holds the stored pixel, by the EXIF specification's own words for each orientation.
func (s stored) At(x, y int) color.Color {
	right, bottom := s.w-1, s.h-1
	switch s.turn {
	case 2: // row 0 is the top, column 0 the right
		x = right - x
	case 3: // row 0 is the bottom, column 0 the right
		x, y = right-x, bottom-y
	case 4: // row 0 is the bottom, column 0 the left
		y = bottom - y
	case 5: // row 0 is the left, column 0 the top
		x, y = y, x
	case 6: // row 0 is the right, column 0 the top
		x, y = right-y, x
	case 7: // row 0 is the right, column 0 the bottom
		x, y = right-y, bottom-x
	case 8: // row 0 is the left, column 0 the bottom
		x, y = y, bottom-x
	}
	return Corners[2*y/s.h*2+2*x/s.w]
}

// Stored returns the picture, w by h upright, as it is stored for an orientation.
func Stored(w, h, turn int) image.Image { return stored{w, h, turn} }

//go:embed testdata/*.webp
var webps embed.FS

// Encode returns the picture in format with an orientation, 1 to 8.
func Encode(format string, turn int) []byte {
	if format == "webp" || format == PrefixedWebP {
		// Go has no encoder: these are Stored's pictures, losslessly.
		data, err := webps.ReadFile(fmt.Sprintf("testdata/%d.webp", turn))
		if err != nil {
			panic(err)
		}
		if format == PrefixedWebP {
			return WithEXIF(data, append([]byte("Exif\x00\x00"), TIFF(binary.BigEndian, turn)...))
		}
		return WithOrientation(data, turn)
	}
	return WithOrientation(EncodeStored(format, Width, Height, turn), turn)
}

// EncodeStored returns the picture, w by h upright, as a JPEG or PNG without its orientation.
func EncodeStored(format string, w, h, turn int) []byte {
	m := Stored(w, h, turn)
	// The encoders are fast only for the images they know.
	rgba := image.NewRGBA(m.Bounds())
	for y := range rgba.Rect.Dy() {
		for x := range rgba.Rect.Dx() {
			rgba.Set(x, y, m.At(x, y))
		}
	}
	var out bytes.Buffer
	var err error
	if format == "png" {
		err = png.Encode(&out, rgba)
	} else {
		err = jpeg.Encode(&out, rgba, &jpeg.Options{Quality: 95})
	}
	if err != nil {
		panic(err)
	}
	return out.Bytes()
}

// TIFF returns EXIF data holding only an orientation, from its TIFF header.
func TIFF(order binary.AppendByteOrder, turn int) []byte {
	b := []byte("II")
	if order.AppendUint16(nil, 1)[0] == 0 {
		b = []byte("MM")
	}
	b = order.AppendUint16(b, 42)
	b = order.AppendUint32(b, 8)
	b = order.AppendUint16(b, 1)
	b = order.AppendUint16(b, 0x0112)
	b = order.AppendUint16(b, 3) // SHORT
	b = order.AppendUint32(b, 1)
	b = order.AppendUint16(b, uint16(turn))
	return append(b, 0, 0, 0, 0, 0, 0)
}

// WithOrientation adds an orientation to a JPEG, a PNG or a plain WebP.
func WithOrientation(data []byte, turn int) []byte {
	return WithEXIF(data, TIFF(binary.BigEndian, turn))
}

// WithEXIF adds EXIF data to a JPEG, a PNG or a plain WebP, where cameras and encoders put it.
func WithEXIF(data, tiff []byte) []byte {
	switch {
	case bytes.HasPrefix(data, []byte{0xff, 0xd8}):
		seg := append([]byte("Exif\x00\x00"), tiff...)
		return bytes.Join([][]byte{data[:2], {0xff, 0xe1}, binary.BigEndian.AppendUint16(nil, uint16(len(seg)+2)), seg, data[2:]}, nil)
	case bytes.HasPrefix(data, []byte("\x89PNG")):
		const ihdrEnd = 33
		return bytes.Join([][]byte{data[:ihdrEnd], PNGChunk("eXIf", tiff), data[ihdrEnd:]}, nil)
	}
	cfg := binary.LittleEndian.Uint32(data[21:]) // VP8L's 14 bits of width and height, less one
	w, h := cfg&0x3fff, cfg>>14&0x3fff
	canvas := []byte{0x08, 0, 0, 0, byte(w), byte(w >> 8), 0, byte(h), byte(h >> 8), 0}
	body := bytes.Join([][]byte{[]byte("WEBP"), riffChunk("VP8X", canvas), data[12:], riffChunk("EXIF", tiff)}, nil)
	return riffChunk("RIFF", body)
}

// PNGChunk returns a chunk of a PNG.
func PNGChunk(kind string, data []byte) []byte {
	b := binary.BigEndian.AppendUint32(nil, uint32(len(data)))
	b = append(append(b, kind...), data...)
	return binary.BigEndian.AppendUint32(b, crc32.ChecksumIEEE(b[4:]))
}

func riffChunk(id string, data []byte) []byte {
	b := binary.LittleEndian.AppendUint32([]byte(id), uint32(len(data)))
	b = append(b, data...)
	if len(data)%2 == 1 {
		b = append(b, 0)
	}
	return b
}

// Check reports what is wrong with m as the upright picture at any scale, or "".
func Check(m image.Image) string {
	b := m.Bounds()
	if b.Dx()*Height != b.Dy()*Width {
		return fmt.Sprintf("it is %d×%d, not upright", b.Dx(), b.Dy())
	}
	return CheckIn(m, b)
}

// CheckIn reports what is wrong with the upright picture m shows in b, or "".
func CheckIn(m image.Image, b image.Rectangle) string {
	for i, want := range Corners {
		x, y := b.Min.X+b.Dx()*(1+2*(i%2))/4, b.Min.Y+b.Dy()*(1+2*(i/2))/4
		if got := m.At(x, y); !near(got, want) {
			return fmt.Sprintf("quarter %d is %v, want %v", i, got, want)
		}
	}
	return ""
}

// near leaves room for a JPEG's losses and a display's color space.
func near(got color.Color, want color.RGBA) bool {
	r, g, b, a := got.RGBA()
	for _, d := range []int{int(r>>8) - int(want.R), int(g>>8) - int(want.G), int(b>>8) - int(want.B), int(a>>8) - int(want.A)} {
		if d < -0x40 || d > 0x40 {
			return false
		}
	}
	return true
}
