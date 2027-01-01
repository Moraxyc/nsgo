// Package exif turns pictures upright by the orientation cameras and image tools write in their EXIF metadata. It is the one place that decides a picture's turn for the decoders written in Go and for the system decoders that leave it to the app.
package exif

import (
	"bytes"
	"encoding/binary"
	"image"
	"image/draw"
	"io"
)

const pngSignature = "\x89PNG\r\n\x1a\n"

// Orientation reads the EXIF orientation, 1 to 8, an encoded image is shown upright by: a JPEG's APP1, a PNG's eXIf chunk before its pixels or a WebP's EXIF chunk. It is 1 for an image without one, for other formats, whose decoders turn them where they are turned at all, and for damaged metadata.
//
// It reads only the headers of the parts it skips, so src may be a file not read whole.
func Orientation(src io.ReaderAt) int {
	var b [30]byte
	n, _ := src.ReadAt(b[:], 0)
	switch h := b[:n]; {
	case len(h) >= 4 && h[0] == 0xff && h[1] == 0xd8:
		return jpegOrientation(src)
	case bytes.HasPrefix(h, []byte(pngSignature)):
		return pngOrientation(src)
	case hasWebPEXIF(h):
		if at, n := webpEXIF(src); n > 0 {
			if turn, ok := prefixedEXIF(src, at, n); ok {
				return turn
			}
			return tiffOrientation(io.NewSectionReader(src, at, n))
		}
	}
	return 1
}

// PrefixedWebP reports whether src is a WebP whose EXIF keeps the prefix a JPEG's has, as some writers leave it. ImageIO and Orientation read it all the same, while glycin and Android's ImageDecoder leave such a picture as it is stored.
func PrefixedWebP(src io.ReaderAt) bool {
	var h [30]byte
	n, _ := src.ReadAt(h[:], 0)
	if !hasWebPEXIF(h[:n]) {
		return false
	}
	at, size := webpEXIF(src)
	_, ok := prefixedEXIF(src, at, size)
	return ok
}

// hasWebPEXIF reports whether an image's first 30 bytes are a WebP's that declares EXIF.
func hasWebPEXIF(h []byte) bool {
	return len(h) == 30 && string(h[:4]) == "RIFF" && string(h[8:16]) == "WEBPVP8X" && h[20]&0x08 != 0
}

func jpegOrientation(src io.ReaderAt) int {
	var h [4]byte
	for at := int64(2); ; {
		if _, err := src.ReadAt(h[:], at); err != nil || h[0] != 0xff || h[1] == 0xda {
			return 1
		}
		n := int64(binary.BigEndian.Uint16(h[2:]))
		if n < 2 {
			return 1
		}
		if h[1] == 0xe1 {
			if turn, ok := prefixedEXIF(src, at+4, n-2); ok {
				return turn
			}
		}
		at += 2 + n
	}
}

func pngOrientation(src io.ReaderAt) int {
	var h [8]byte
	for at := int64(len(pngSignature)); ; {
		if _, err := src.ReadAt(h[:], at); err != nil {
			return 1
		}
		n := int64(binary.BigEndian.Uint32(h[:]))
		switch string(h[4:]) {
		case "eXIf":
			return tiffOrientation(io.NewSectionReader(src, at+8, n))
		case "IDAT", "IEND":
			return 1
		}
		at += 12 + n
	}
}

// webpEXIF finds where a WebP's EXIF is, of no size when it has none.
func webpEXIF(src io.ReaderAt) (at, size int64) {
	var h [8]byte
	for at := int64(12); ; {
		if _, err := src.ReadAt(h[:], at); err != nil {
			return 0, 0
		}
		n := int64(binary.LittleEndian.Uint32(h[4:]))
		if string(h[:4]) == "EXIF" {
			return at + 8, n
		}
		at += 8 + n + n&1
	}
}

const exifPrefix = "Exif\x00\x00"

// prefixedEXIF reads the orientation of the n bytes at at when they are EXIF as a JPEG holds it.
func prefixedEXIF(src io.ReaderAt, at, n int64) (turn int, ok bool) {
	var p [len(exifPrefix)]byte
	if n < int64(len(p)) {
		return 1, false
	}
	if _, err := src.ReadAt(p[:], at); err != nil || string(p[:]) != exifPrefix {
		return 1, false
	}
	return tiffOrientation(io.NewSectionReader(src, at+int64(len(p)), n-int64(len(p)))), true
}

// tiffOrientation reads the orientation from EXIF data starting at its TIFF header, 1 when absent.
func tiffOrientation(tiff io.ReaderAt) int {
	var b [12]byte
	if _, err := tiff.ReadAt(b[:8], 0); err != nil {
		return 1
	}
	var order binary.ByteOrder
	switch string(b[:2]) {
	case "II":
		order = binary.LittleEndian
	case "MM":
		order = binary.BigEndian
	default:
		return 1
	}
	ifd := int64(order.Uint32(b[4:]))
	if _, err := tiff.ReadAt(b[:2], ifd); err != nil {
		return 1
	}
	for i := range int64(order.Uint16(b[:])) {
		if _, err := tiff.ReadAt(b[:], ifd+2+12*i); err != nil {
			return 1
		}
		if order.Uint16(b[:]) == 0x0112 {
			if v := int(order.Uint16(b[8:])); v >= 1 && v <= 8 {
				return v
			}
			return 1
		}
	}
	return 1
}

// UprightSize returns the size a picture of w by h pixels has once turned upright.
func UprightSize(w, h, turn int) (int, int) {
	if turn >= 5 {
		return h, w
	}
	return w, h
}

// Upright returns m, decoded from data as it is stored, turned upright by data's EXIF orientation.
func Upright(m image.Image, data []byte) image.Image {
	if turn := Orientation(bytes.NewReader(data)); turn > 1 {
		return Orient(m, turn)
	}
	return m
}

// Orient returns m turned upright from EXIF orientation turn, as an image of its own unless turn is 1.
func Orient(m image.Image, turn int) *image.RGBA {
	b := m.Bounds()
	src, ok := m.(*image.RGBA)
	if !ok {
		src = image.NewRGBA(image.Rect(0, 0, b.Dx(), b.Dy()))
		draw.Draw(src, src.Rect, m, b.Min, draw.Src)
	}
	if turn <= 1 || turn > 8 || b.Empty() {
		return src
	}
	w, h := UprightSize(b.Dx(), b.Dy(), turn)
	dst := image.NewRGBA(image.Rect(0, 0, w, h))
	OrientPixels(dst.Pix, src.Pix[src.PixOffset(src.Rect.Min.X, src.Rect.Min.Y):], b.Dx(), b.Dy(), src.Stride, turn)
	return dst
}

// OrientPixels writes src, w by h pixels of 4 bytes in rows stride bytes apart, to dst turned upright from EXIF orientation turn, in rows without padding.
func OrientPixels(dst, src []byte, w, h, stride, turn int) {
	if w <= 0 || h <= 0 {
		return
	}
	rowBytes := w * 4
	switch turn {
	case 2: // flip horizontal
		for y := range h {
			sRow := src[y*stride : y*stride+rowBytes]
			dRow := dst[y*rowBytes : (y+1)*rowBytes]
			reversePixels(dRow, sRow)
		}
		return
	case 3: // rotate 180
		for y := range h {
			sRow := src[y*stride : y*stride+rowBytes]
			dy := h - 1 - y
			dRow := dst[dy*rowBytes : (dy+1)*rowBytes]
			reversePixels(dRow, sRow)
		}
		return
	case 4: // flip vertical
		for y := range h {
			dy := h - 1 - y
			copy(dst[dy*rowBytes:(dy+1)*rowBytes], src[y*stride:y*stride+rowBytes])
		}
		return
	case 5, 6, 7, 8:
		// Quarter turns read along rows and write along columns: small tiles keep both in cache.
		var origin, right, down int
		switch turn {
		case 5:
			origin, right, down = 0, h, 1
		case 6:
			origin, right, down = h-1, h, -1
		case 7:
			origin, right, down = w*h-1, -h, -1
		case 8:
			origin, right, down = (w-1)*h, -h, 1
		}
		const tile = 32
		for top := 0; top < h; top += tile {
			yEnd := min(top+tile, h)
			for left := 0; left < w; left += tile {
				n := min(tile, w-left)
				for y := top; y < yEnd; y++ {
					row := src[y*stride+left*4:][:n*4]
					at := origin + left*right + y*down
					for ; len(row) >= 4; row = row[4:] {
						binary.NativeEndian.PutUint32(dst[at*4:], binary.NativeEndian.Uint32(row))
						at += right
					}
				}
			}
		}
		return
	default: // identity (turn == 1)
		for y := range h {
			copy(dst[y*rowBytes:(y+1)*rowBytes], src[y*stride:y*stride+rowBytes])
		}
		return
	}
}

func reversePixels(dst, src []byte) {
	n := len(src)
	if n < 4 {
		return
	}
	_ = dst[n-1]
	_ = src[n-1]
	s := 0
	d := n - 4
	for ; s+16 <= n; s, d = s+16, d-16 {
		p0 := binary.NativeEndian.Uint32(src[s:])
		p1 := binary.NativeEndian.Uint32(src[s+4:])
		p2 := binary.NativeEndian.Uint32(src[s+8:])
		p3 := binary.NativeEndian.Uint32(src[s+12:])
		binary.NativeEndian.PutUint32(dst[d:], p0)
		binary.NativeEndian.PutUint32(dst[d-4:], p1)
		binary.NativeEndian.PutUint32(dst[d-8:], p2)
		binary.NativeEndian.PutUint32(dst[d-12:], p3)
	}
	for ; s < n; s, d = s+4, d-4 {
		binary.NativeEndian.PutUint32(dst[d:], binary.NativeEndian.Uint32(src[s:]))
	}
}
