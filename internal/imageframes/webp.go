package imageframes

import (
	"bytes"
	"encoding/binary"
	"errors"
	"fmt"
	"image"
	"io"
	"time"

	"golang.org/x/image/vp8"
	"golang.org/x/image/vp8l"

	"github.com/nsgo-dev/nsgo/internal/colorspace"
)

var errWebP = errors.New("invalid WebP")

// RIFFChunk is a chunk of a RIFF container.
type RIFFChunk struct {
	ID   string
	Data []byte
}

func riffChunkID(b []byte) string {
	switch binary.BigEndian.Uint32(b) {
	case 'V'<<24 | 'P'<<16 | '8'<<8 | ' ':
		return "VP8 "
	case 'V'<<24 | 'P'<<16 | '8'<<8 | 'L':
		return "VP8L"
	case 'V'<<24 | 'P'<<16 | '8'<<8 | 'X':
		return "VP8X"
	case 'A'<<24 | 'N'<<16 | 'I'<<8 | 'M':
		return "ANIM"
	case 'A'<<24 | 'N'<<16 | 'M'<<8 | 'F':
		return "ANMF"
	case 'A'<<24 | 'L'<<16 | 'P'<<8 | 'H':
		return "ALPH"
	case 'I'<<24 | 'C'<<16 | 'C'<<8 | 'P':
		return "ICCP"
	case 'E'<<24 | 'X'<<16 | 'I'<<8 | 'F':
		return "EXIF"
	case 'X'<<24 | 'M'<<16 | 'P'<<8 | ' ':
		return "XMP "
	default:
		return string(b[:4])
	}
}

// NextRIFFChunk reads the chunk at pos and returns where the next one starts; ok is false when the data ends first.
func NextRIFFChunk(data []byte, pos int) (c RIFFChunk, next int, ok bool) {
	b := data[pos:]
	if len(b) < 8 {
		return c, pos, false
	}
	n := binary.LittleEndian.Uint32(b[4:])
	if uint64(n) > uint64(len(b)-8) {
		return c, pos, false
	}
	end := 8 + int(n)
	c = RIFFChunk{ID: riffChunkID(b[:4]), Data: b[8:end]}
	// A chunk of odd length is padded, which some encoders leave out of the last one.
	return c, pos + min(end+int(n&1), len(b)), true
}

// WebPFrame is an ANMF chunk, or the picture of a still WebP: its place and its encoded picture, VP8L alone or VP8 with or without ALPH.
type WebPFrame struct {
	Rect            image.Rectangle
	Delay           time.Duration
	Replace         bool
	Dispose         Disposal
	ALPH, VP8, VP8L []byte
}

// ParseWebPFrame reads the data of an ANMF chunk.
func ParseWebPFrame(b []byte) (WebPFrame, error) {
	f, err := parseWebPFrameHeader(b)
	if err == nil {
		f.readPicture(b[16:])
	}
	return f, err
}

func parseWebPFrameHeader(b []byte) (WebPFrame, error) {
	if len(b) < 16 {
		return WebPFrame{}, errWebP
	}
	at := image.Pt(2*le24(b), 2*le24(b[3:]))
	f := WebPFrame{
		Rect:    image.Rectangle{Min: at, Max: at.Add(image.Pt(1+le24(b[6:]), 1+le24(b[9:])))},
		Delay:   time.Duration(le24(b[12:])) * time.Millisecond,
		Replace: b[15]&0x02 != 0,
	}
	if b[15]&0x01 != 0 {
		f.Dispose = Clear
	}
	return f, nil
}

func (f *WebPFrame) readPicture(b []byte) {
	for pos := 0; ; {
		c, next, ok := NextRIFFChunk(b, pos)
		if !ok {
			return
		}
		switch c.ID {
		case "ALPH":
			f.ALPH = c.Data
		case "VP8 ":
			f.VP8 = c.Data
		case "VP8L":
			f.VP8L = c.Data
		}
		pos = next
	}
}

func le24(b []byte) int { return int(b[0]) | int(b[1])<<8 | int(b[2])<<16 }

// WebPCanvas returns the size and flags of a VP8X chunk's data, at least 10 bytes.
func WebPCanvas(b []byte) (w, h int, animated bool) {
	return 1 + le24(b[4:]), 1 + le24(b[7:]), b[0]&0x02 != 0
}

func (a *Animation) parseWebP(maxPixels int64) error {
	size := uint64(binary.LittleEndian.Uint32(a.data[4:])) + 8
	if size > uint64(len(a.data)) {
		return ErrCut
	}
	file := a.data[:max(size, 12)]
	var animated, extended bool
	pictureEnd := 12 // where a still image's picture, the first, ends
	for pos := 12; pos < len(file); {
		c, next, ok := NextRIFFChunk(file, pos)
		if !ok {
			return ErrCut
		}
		start := pos + 8
		switch {
		case c.ID == "VP8X" && pos == 12:
			if len(c.Data) < 10 {
				return errWebP
			}
			var w, h int
			w, h, animated = WebPCanvas(c.Data)
			if err := a.setSize(w, h, maxPixels); err != nil {
				return err
			}
			extended = true
		case (c.ID == "VP8 " || c.ID == "VP8L") && pictureEnd == 12:
			pictureEnd = next
		case c.ID == "ANIM" && animated && len(c.Data) >= 6:
			a.Plays = int(binary.LittleEndian.Uint16(c.Data[4:]))
		case c.ID == "ANMF" && animated:
			f, err := parseWebPFrameHeader(c.Data)
			if err != nil {
				return err
			}
			if !f.Rect.In(image.Rect(0, 0, a.Width, a.Height)) {
				return fmt.Errorf("%w: frame %d leaves the canvas", errWebP, len(a.frames))
			}
			a.frames = append(a.frames, frame{start: start, end: start + len(c.Data), delay: f.Delay, replace: f.Replace, dispose: f.Dispose})
		}
		pos = next
	}
	if animated {
		if len(a.frames) == 0 {
			return fmt.Errorf("%w: an animation without frames", errWebP)
		}
		a.decode = func(_ *Player, f frame) (Picture, error) {
			w, err := ParseWebPFrame(a.data[f.start:f.end])
			if err != nil {
				return Picture{}, err
			}
			m, err := w.decode()
			return Picture{Image: m, At: w.Rect.Min}, err
		}
		return nil
	}
	var still WebPFrame
	still.readPicture(file[12:pictureEnd])
	w, h, err := still.size()
	if err != nil {
		return err
	}
	if extended && (w != a.Width || h != a.Height) {
		return fmt.Errorf("%w: a %d×%d picture in a %d×%d canvas", errWebP, w, h, a.Width, a.Height)
	}
	if err := a.setSize(w, h, maxPixels); err != nil {
		return err
	}
	still.Rect = image.Rect(0, 0, w, h)
	a.frames = []frame{{replace: true}}
	a.decode = func(*Player, frame) (Picture, error) {
		m, err := still.decode()
		return Picture{Image: m}, err
	}
	return nil
}

// size reads the size of the frame's picture from its header.
func (f *WebPFrame) size() (w, h int, err error) {
	switch {
	case f.VP8L != nil:
		c, err := vp8l.DecodeConfig(bytes.NewReader(f.VP8L))
		return c.Width, c.Height, err
	case f.VP8 != nil:
		d := vp8.NewDecoder()
		d.Init(bytes.NewReader(f.VP8), len(f.VP8))
		h, err := d.DecodeFrameHeader()
		return h.Width, h.Height, err
	}
	return 0, 0, fmt.Errorf("%w: a frame without a picture", errWebP)
}

// decode decodes the frame's picture, checking that its size is Rect's before allocating its pixels. It expands lossy VP8's video-range planes for Go's full-range YCbCr conversion.
func (f *WebPFrame) decode() (image.Image, error) {
	if f.VP8L != nil {
		c, err := vp8l.DecodeConfig(bytes.NewReader(f.VP8L))
		if err != nil {
			return nil, err
		}
		if c.Width != f.Rect.Dx() || c.Height != f.Rect.Dy() {
			return nil, fmt.Errorf("%w: a %v frame holds a %d×%d picture", errWebP, f.Rect.Size(), c.Width, c.Height)
		}
		return vp8l.Decode(bytes.NewReader(f.VP8L))
	}
	if f.VP8 == nil {
		return nil, fmt.Errorf("%w: a frame without a picture", errWebP)
	}
	d := vp8.NewDecoder()
	d.Init(bytes.NewReader(f.VP8), len(f.VP8))
	hdr, err := d.DecodeFrameHeader()
	if err != nil {
		return nil, err
	}
	w, h := hdr.Width, hdr.Height
	if w != f.Rect.Dx() || h != f.Rect.Dy() {
		return nil, fmt.Errorf("%w: a %v frame holds a %d×%d picture", errWebP, f.Rect.Size(), w, h)
	}
	m, err := d.DecodeFrame()
	if err != nil {
		return nil, err
	}
	colorspace.ExpandVideoRange(m)
	if f.ALPH == nil {
		return m, nil
	}
	alpha, err := decodeAlpha(f.ALPH, w, h)
	if err != nil {
		return nil, err
	}
	return &image.NYCbCrA{YCbCr: *m, A: alpha, AStride: w}, nil
}

type vp8lAlphaReader struct {
	hdr  [5]byte
	pos  int
	rest []byte
}

func (r *vp8lAlphaReader) Read(p []byte) (int, error) {
	if r.pos < len(r.hdr) {
		n := copy(p, r.hdr[r.pos:])
		r.pos += n
		if n < len(p) && len(r.rest) > 0 {
			m := copy(p[n:], r.rest)
			r.rest = r.rest[m:]
			n += m
		}
		return n, nil
	}
	if len(r.rest) == 0 {
		return 0, io.EOF
	}
	n := copy(p, r.rest)
	r.rest = r.rest[n:]
	return n, nil
}

func (r *vp8lAlphaReader) ReadByte() (byte, error) {
	if r.pos < len(r.hdr) {
		b := r.hdr[r.pos]
		r.pos++
		return b, nil
	}
	if len(r.rest) == 0 {
		return 0, io.EOF
	}
	b := r.rest[0]
	r.rest = r.rest[1:]
	return b, nil
}

// decodeAlpha decodes the data of an ALPH chunk: a byte of flags, then the alpha of w by h pixels, raw or as the green of a VP8L picture without its header.
func decodeAlpha(b []byte, w, h int) ([]byte, error) {
	if len(b) == 0 {
		return nil, errWebP
	}
	flags, b := b[0], b[1:]
	var alpha []byte
	switch flags & 3 {
	case 0:
		if len(b) < w*h {
			return nil, fmt.Errorf("%w: not enough alpha", errWebP)
		}
		alpha = bytes.Clone(b[:w*h])
	case 1:
		// A VP8L header is a signature, 14 bits of width and of height, each less one, and four bits unused here. VP8's sizes fit them.
		r := vp8lAlphaReader{rest: b}
		r.hdr[0] = 0x2f
		binary.LittleEndian.PutUint32(r.hdr[1:], uint32(w-1)|uint32(h-1)<<14)
		m, err := vp8l.Decode(&r)
		if err != nil {
			return nil, err
		}
		pix := m.(*image.NRGBA).Pix
		alpha = make([]byte, w*h)
		for i, j := 0, 1; i < len(alpha); i, j = i+1, j+4 {
			alpha[i] = pix[j]
		}
	default:
		return nil, errWebP
	}
	unfilterAlpha(alpha, w, flags>>2&3)
	return alpha, nil
}

// unfilterAlpha adds to each byte its prediction from those left of it and above. Every filter predicts the first row from the left and the first column from above.
func unfilterAlpha(alpha []byte, w int, filter byte) {
	if filter == 0 || w <= 0 || len(alpha) == 0 {
		return
	}
	if w <= len(alpha) {
		first := alpha[:w]
		prev := first[0]
		for i := 1; i < len(first); i++ {
			prev += first[i]
			first[i] = prev
		}
	}
	switch filter {
	case 1:
		for y := w; y < len(alpha); y += w {
			row := alpha[y : y+w : y+w]
			prev := row[0] + alpha[y-w]
			row[0] = prev
			for x := 1; x < len(row); x++ {
				prev += row[x]
				row[x] = prev
			}
		}
	case 2:
		for y := w; y < len(alpha); y += w {
			row := alpha[y : y+w : y+w]
			above := alpha[y-w : y : y]
			x := 0
			for ; x+7 < len(row); x += 8 {
				r := row[x : x+8 : x+8]
				a := above[x : x+8 : x+8]
				r[0] += a[0]
				r[1] += a[1]
				r[2] += a[2]
				r[3] += a[3]
				r[4] += a[4]
				r[5] += a[5]
				r[6] += a[6]
				r[7] += a[7]
			}
			for ; x < len(row); x++ {
				row[x] += above[x]
			}
		}
	case 3:
		for y := w; y < len(alpha); y += w {
			row := alpha[y : y+w : y+w]
			above := alpha[y-w : y : y]
			prev := row[0] + above[0]
			row[0] = prev
			prevAbove := above[0]
			for x := 1; x < len(row); x++ {
				curAbove := above[x]
				pred := int(prev) + int(curAbove) - int(prevAbove)
				if pred < 0 {
					pred = 0
				} else if pred > 255 {
					pred = 255
				}
				prev = row[x] + byte(pred)
				row[x] = prev
				prevAbove = curAbove
			}
		}
	}
}
