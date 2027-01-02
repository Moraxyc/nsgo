package imageframes

import (
	"bytes"
	"compress/lzw"
	"encoding/binary"
	"errors"
	"fmt"
	"image"
	"image/color"
	"io"
	"time"
)

var (
	errGIF            = errors.New("invalid GIF")
	gif87aSignature   = []byte("GIF87a")
	gif89aSignature   = []byte("GIF89a")
	gifNetscapePrefix = []byte("\xff\x0bNETSCAPE2.0\x03\x01")
	gifAnimextsPrefix = []byte("\xff\x0bANIMEXTS1.0\x03\x01")
)

// GIFPlays converts a GIF's loop count, which counts repetitions after the first play, into plays; a negative one is a GIF without a count, which plays once.
func GIFPlays(loops int) int {
	switch {
	case loops == 0:
		return 0
	case loops < 0:
		return 1
	}
	return loops + 1
}

// SkipSubBlocks returns where the sub-blocks at pos end, or -1 when the data ends first.
func SkipSubBlocks(data []byte, pos int) int {
	for pos >= 0 && pos < len(data) {
		n := int(data[pos])
		pos++
		if n == 0 {
			return pos
		}
		pos += n
	}
	return -1
}

// colorTable returns the length in bytes of the color table a packed field declares, 0 for none.
func colorTable(packed byte) int {
	if packed&0x80 == 0 {
		return 0
	}
	return 3 << (packed&7 + 1)
}

func (a *Animation) parseGIF(maxPixels int64) error {
	data := a.data
	if len(data) < 13 {
		return ErrCut
	}
	if err := a.setSize(int(binary.LittleEndian.Uint16(data[6:])), int(binary.LittleEndian.Uint16(data[8:])), maxPixels); err != nil {
		return err
	}
	global := colorTable(data[10])
	pos := 13 + global
	if pos > len(data) {
		return ErrCut
	}
	loops := -1
	next := frame{transparent: -1}
scan:
	for {
		// Many writers leave out the trailer, which says nothing the end of the file does not, and browsers play such files.
		if pos == len(data) && len(a.frames) > 0 {
			break
		}
		if pos >= len(data) {
			return ErrCut
		}
		switch data[pos] {
		case 0x21:
			end := SkipSubBlocks(data, pos+2)
			if end < 0 {
				return ErrCut
			}
			switch b := data[pos+1 : end]; {
			case b[0] == 0xf9: // a graphic control, for the next frame
				if len(b) != 7 || b[1] != 4 {
					return fmt.Errorf("%w: a damaged graphic control", errGIF)
				}
				next.delay = time.Duration(binary.LittleEndian.Uint16(b[3:])) * 10 * time.Millisecond
				next.transparent = -1
				if b[2]&1 != 0 {
					next.transparent = int16(b[5])
				}
				switch b[2] >> 2 & 7 {
				case 2:
					next.dispose = Clear
				case 3:
					next.dispose = Restore
				default:
					next.dispose = Keep
				}
			case bytes.HasPrefix(b, gifNetscapePrefix), bytes.HasPrefix(b, gifAnimextsPrefix):
				loops = int(binary.LittleEndian.Uint16(b[15:]))
			}
			pos = end
		case 0x2c:
			if pos+10 > len(data) {
				return ErrCut
			}
			if r := gifRect(data[pos:]); r.Max.X > a.Width || r.Max.Y > a.Height {
				return fmt.Errorf("%w: frame %d leaves the canvas", errGIF, len(a.frames))
			}
			next.start = pos
			// A byte of code size comes between the color table and the pixels.
			next.end = SkipSubBlocks(data, pos+10+colorTable(data[pos+9])+1)
			if next.end < 0 {
				return ErrCut
			}
			pos = next.end
			a.frames = append(a.frames, next)
			next = frame{transparent: -1}
		case 0x3b:
			break scan
		default:
			return fmt.Errorf("%w: unknown block %#02x", errGIF, data[pos])
		}
	}
	if len(a.frames) == 0 {
		return fmt.Errorf("%w: no frames", errGIF)
	}
	if len(a.frames) > 1 {
		a.Plays = GIFPlays(loops)
	}
	colors := data[13 : 13+global]
	a.decode = func(_ *Player, f frame) (Picture, error) {
		return gifPicture(data[f.start:f.end], colors, f.transparent)
	}
	return nil
}

// gifRect returns the rectangle of the image descriptor at b.
func gifRect(b []byte) image.Rectangle {
	at := image.Pt(int(binary.LittleEndian.Uint16(b[1:])), int(binary.LittleEndian.Uint16(b[3:])))
	return image.Rectangle{Min: at, Max: at.Add(image.Pt(int(binary.LittleEndian.Uint16(b[5:])), int(binary.LittleEndian.Uint16(b[7:]))))}
}

// gifPicture decodes the image block b, which parseGIF followed to its end, with image/gif's tolerances.
func gifPicture(b, colors []byte, transparent int16) (Picture, error) {
	r, packed := gifRect(b), b[9]
	b = b[10:]
	if n := colorTable(packed); n > 0 {
		colors, b = b[:n], b[n:]
	}
	if len(colors) == 0 {
		return Picture{}, fmt.Errorf("%w: no color table", errGIF)
	}
	palette := make(color.Palette, max(len(colors)/3, int(transparent)+1))
	for i := range palette {
		palette[i] = color.RGBA{} // An index past the table is transparent, as in browsers.
		if 3*i < len(colors) && i != int(transparent) {
			palette[i] = color.RGBA{colors[3*i], colors[3*i+1], colors[3*i+2], 0xff}
		}
	}
	codeSize := int(b[0])
	if codeSize < 2 || codeSize > 8 {
		return Picture{}, fmt.Errorf("%w: a code size of %d", errGIF, codeSize)
	}
	src := &subBlocks{rest: b[1:]}
	codes := lzw.NewReader(src, lzw.LSB, codeSize)
	defer codes.Close()
	m := image.NewPaletted(r, palette)
	if _, err := io.ReadFull(codes, m.Pix); err != nil {
		return Picture{}, fmt.Errorf("%w: reading pixels: %w", errGIF, err)
	}
	// The end code may be missing, but more pixels or data mean damage.
	var one [1]byte
	if n, err := codes.Read(one[:]); n > 0 || err != io.EOF && err != io.ErrUnexpectedEOF || !src.ends() {
		return Picture{}, fmt.Errorf("%w: too much pixel data", errGIF)
	}
	if len(palette) < 256 {
		for _, i := range m.Pix {
			if int(i) >= len(palette) {
				return Picture{}, fmt.Errorf("%w: a pixel past the color table", errGIF)
			}
		}
	}
	if packed&0x40 != 0 {
		m.Pix = deinterlace(m.Pix, r.Dx(), r.Dy())
	}
	return Picture{Image: m, At: r.Min}, nil
}

func deinterlace(src []byte, w, h int) []byte {
	dst := make([]byte, len(src))
	for _, pass := range [4]struct{ start, step int }{{0, 8}, {4, 8}, {2, 4}, {1, 2}} {
		for y := pass.start; y < h; y += pass.step {
			copy(dst[y*w:(y+1)*w], src)
			src = src[w:]
		}
	}
	return dst
}

// subBlocks reads the bytes of a chain of sub-blocks, whose terminator parseGIF has found.
type subBlocks struct {
	block, rest []byte
}

func (s *subBlocks) ReadByte() (byte, error) {
	if len(s.block) == 0 {
		if s.rest[0] == 0 {
			return 0, io.EOF
		}
		s.next()
	}
	c := s.block[0]
	s.block = s.block[1:]
	return c, nil
}

func (s *subBlocks) next() {
	n := 1 + int(s.rest[0])
	s.block, s.rest = s.rest[1:n], s.rest[n:]
}

// Read is there for lzw.NewReader, which calls only ReadByte.
func (s *subBlocks) Read(p []byte) (int, error) {
	if len(p) == 0 {
		return 0, nil
	}
	c, err := s.ReadByte()
	if err != nil {
		return 0, err
	}
	p[0] = c
	return 1, nil
}

// ends reports whether the pixels used the data up, but for the rest of a sub-block or one more of a single byte, which some encoders leave (https://go.dev/issue/16146).
func (s *subBlocks) ends() bool {
	if len(s.block) == 0 && s.rest[0] == 1 {
		s.next()
	}
	return s.rest[0] == 0
}
