package imageframes

import (
	"bytes"
	"encoding/binary"
	"errors"
	"fmt"
	"hash/crc32"
	"image"
	"math"
	"time"
)

var (
	pngSignature = []byte("\x89PNG\r\n\x1a\n")
	errAPNG      = errors.New("invalid APNG")
)

// PNGChunk is a chunk of a PNG.
type PNGChunk struct {
	Type string
	Data []byte
	// CRC is the checksum the file gives.
	CRC uint32
}

func (c PNGChunk) checksum() uint32 {
	if len(c.Type) == 4 {
		var tag [4]byte
		copy(tag[:], c.Type)
		return crc32.Update(crc32.ChecksumIEEE(tag[:]), crc32.IEEETable, c.Data)
	}
	return crc32.Update(crc32.ChecksumIEEE([]byte(c.Type)), crc32.IEEETable, c.Data)
}

func pngChunkType(b []byte) string {
	switch binary.BigEndian.Uint32(b) {
	case 'I'<<24 | 'H'<<16 | 'D'<<8 | 'R':
		return "IHDR"
	case 'I'<<24 | 'D'<<16 | 'A'<<8 | 'T':
		return "IDAT"
	case 'I'<<24 | 'E'<<16 | 'N'<<8 | 'D':
		return "IEND"
	case 'P'<<24 | 'L'<<16 | 'T'<<8 | 'E':
		return "PLTE"
	case 't'<<24 | 'R'<<16 | 'N'<<8 | 'S':
		return "tRNS"
	case 'a'<<24 | 'c'<<16 | 'T'<<8 | 'L':
		return "acTL"
	case 'f'<<24 | 'c'<<16 | 'T'<<8 | 'L':
		return "fcTL"
	case 'f'<<24 | 'd'<<16 | 'A'<<8 | 'T':
		return "fdAT"
	case 'g'<<24 | 'A'<<16 | 'M'<<8 | 'A':
		return "gAMA"
	case 'c'<<24 | 'H'<<16 | 'R'<<8 | 'M':
		return "cHRM"
	case 's'<<24 | 'R'<<16 | 'G'<<8 | 'B':
		return "sRGB"
	case 'i'<<24 | 'C'<<16 | 'C'<<8 | 'P':
		return "iCCP"
	case 't'<<24 | 'E'<<16 | 'X'<<8 | 't':
		return "tEXt"
	case 'z'<<24 | 'T'<<16 | 'X'<<8 | 't':
		return "zTXt"
	case 'i'<<24 | 'T'<<16 | 'X'<<8 | 't':
		return "iTXt"
	case 'p'<<24 | 'H'<<16 | 'Y'<<8 | 's':
		return "pHYs"
	case 'b'<<24 | 'K'<<16 | 'G'<<8 | 'D':
		return "bKGD"
	case 't'<<24 | 'I'<<16 | 'M'<<8 | 'E':
		return "tIME"
	default:
		return string(b[:4])
	}
}

// NextPNGChunk reads the chunk at pos and returns where the next one starts; ok is false when the data ends first.
func NextPNGChunk(data []byte, pos int) (c PNGChunk, next int, ok bool) {
	b := data[pos:]
	if len(b) < 12 {
		return c, pos, false
	}
	n := binary.BigEndian.Uint32(b)
	if uint64(n)+12 > uint64(len(b)) {
		return c, pos, false
	}
	end := 8 + int(n)
	return PNGChunk{Type: pngChunkType(b[4:8]), Data: b[8:end], CRC: binary.BigEndian.Uint32(b[end:])}, pos + end + 4, true
}

// FrameControl is an APNG frame's fcTL chunk.
type FrameControl struct {
	Seq        uint32
	W, H, X, Y uint32
	Delay      time.Duration
	Replace    bool
	Dispose    Disposal
}

// ParseFrameControl reads the data of an fcTL chunk.
func ParseFrameControl(d []byte) (FrameControl, error) {
	if len(d) < 26 {
		return FrameControl{}, errAPNG
	}
	f := FrameControl{
		Seq: binary.BigEndian.Uint32(d),
		W:   binary.BigEndian.Uint32(d[4:]), H: binary.BigEndian.Uint32(d[8:]),
		X: binary.BigEndian.Uint32(d[12:]), Y: binary.BigEndian.Uint32(d[16:]),
		Dispose: Disposal(d[24]), // The operations are numbered as Disposal is.
		Replace: d[25] == 0,
	}
	if f.W == 0 || f.H == 0 || d[24] > 2 || d[25] > 1 {
		return FrameControl{}, errAPNG
	}
	num, den := binary.BigEndian.Uint16(d[20:]), binary.BigEndian.Uint16(d[22:])
	if den == 0 {
		den = 100
	}
	f.Delay = time.Duration(num) * time.Second / time.Duration(den)
	return f, nil
}

// Fits reports whether the frame lies within a canvas of w by h pixels.
func (f FrameControl) Fits(w, h uint32) bool {
	return uint64(f.X)+uint64(f.W) <= uint64(w) && uint64(f.Y)+uint64(f.H) <= uint64(h)
}

// PNGFrames decodes an APNG's frames, each as the PNG it would be on its own.
type PNGFrames struct {
	// Header is the IHDR chunk's data, whose size each frame replaces.
	Header []byte
	// Shared are the chunks every frame needs before its pixels, such as the palette.
	Shared []PNGChunk

	buf    bytes.Buffer
	reader bytes.Reader
}

// Decode decodes a frame of w by h pixels from its compressed data.
func (p *PNGFrames) Decode(w, h uint32, data [][]byte) (image.Image, error) {
	var hdrBuf [13]byte
	var header []byte
	if len(p.Header) == len(hdrBuf) {
		copy(hdrBuf[:], p.Header)
		header = hdrBuf[:]
	} else {
		header = bytes.Clone(p.Header)
	}
	binary.BigEndian.PutUint32(header, w)
	binary.BigEndian.PutUint32(header[4:], h)
	need := len(pngSignature) + 12 + len(header) + 12
	for _, c := range p.Shared {
		need += 12 + len(c.Data)
	}
	for _, d := range data {
		need += 12 + len(d)
	}
	p.buf.Reset()
	if p.buf.Cap() < need {
		p.buf.Grow(need)
	}
	p.buf.Write(pngSignature)
	p.write("IHDR", header)
	for _, c := range p.Shared {
		p.write(c.Type, c.Data)
	}
	for _, d := range data {
		p.write("IDAT", d)
	}
	p.write("IEND", nil)
	p.reader.Reset(p.buf.Bytes())
	return decodePNG(&p.reader)
}

func (p *PNGFrames) write(typ string, data []byte) {
	c := PNGChunk{Type: typ, Data: data}
	p.buf.Write(binary.BigEndian.AppendUint32(p.buf.AvailableBuffer(), uint32(len(data))))
	p.buf.WriteString(typ)
	p.buf.Write(data)
	p.buf.Write(binary.BigEndian.AppendUint32(p.buf.AvailableBuffer(), c.checksum()))
}

// PlayCount converts an acTL chunk's num_plays.
func PlayCount(n uint32) int { return int(min(uint64(n), math.MaxInt)) }

func (a *Animation) parsePNG(maxPixels int64) error {
	var (
		header   []byte
		shared   []PNGChunk
		count    uint32 // the frames acTL declares: compared, never trusted
		seq      uint32
		w, h     uint32
		seenIDAT bool
		usesIDAT bool // the last frame's pixels are the IDAT chunks
		hasData  bool // the last frame has pixels
	)
	pos := len(pngSignature)
	for ended := false; !ended; {
		start := pos
		c, next, ok := NextPNGChunk(a.data, pos)
		if !ok {
			return ErrCut
		}
		pos = next
		// The pixels carry a checksum of their own, which decoding checks.
		if c.Type != "IDAT" && c.Type != "fdAT" && c.checksum() != c.CRC {
			return fmt.Errorf("image frames: the PNG's %q chunk is damaged", c.Type)
		}
		if header == nil {
			if c.Type != "IHDR" || len(c.Data) != 13 {
				return errors.New("image frames: a PNG without a header")
			}
			header = c.Data
			w, h = binary.BigEndian.Uint32(header), binary.BigEndian.Uint32(header[4:])
			if w > math.MaxInt32 || h > math.MaxInt32 {
				return errors.New("image frames: invalid PNG size")
			}
			if err := a.setSize(int(w), int(h), maxPixels); err != nil {
				return err
			}
			continue
		}
		switch c.Type {
		case "acTL":
			if !seenIDAT && len(c.Data) >= 8 {
				count = binary.BigEndian.Uint32(c.Data)
				a.Plays = PlayCount(binary.BigEndian.Uint32(c.Data[4:]))
			}
		case "PLTE", "tRNS":
			if !seenIDAT && len(shared) < 2 {
				shared = append(shared, c)
			}
		case "fcTL":
			if count <= 1 {
				continue // a still image
			}
			f, err := ParseFrameControl(c.Data)
			if err != nil {
				return err
			}
			if len(a.frames) > 0 {
				if !hasData {
					return fmt.Errorf("%w: frame %d has no pixels", errAPNG, len(a.frames)-1)
				}
				a.frames[len(a.frames)-1].end = start
			}
			// A frame before the first IDAT is that IDAT's, so it covers the canvas.
			if f.Seq != seq || !f.Fits(w, h) || !seenIDAT && (len(a.frames) > 0 || f.W != w || f.H != h) {
				return errAPNG
			}
			seq++
			usesIDAT, hasData = !seenIDAT, false
			a.frames = append(a.frames, frame{start: start, delay: f.Delay, replace: f.Replace, dispose: f.Dispose})
		case "IDAT":
			if len(a.frames) > 0 && !usesIDAT {
				return errAPNG
			}
			seenIDAT, hasData = true, true
		case "fdAT":
			if count <= 1 {
				continue
			}
			if len(a.frames) == 0 || usesIDAT || len(c.Data) < 4 || binary.BigEndian.Uint32(c.Data) != seq {
				return errAPNG
			}
			seq++
			hasData = true
		case "IEND":
			if len(a.frames) > 0 {
				a.frames[len(a.frames)-1].end = start
			}
			ended = true
		}
	}
	if !seenIDAT {
		return errors.New("image frames: a PNG without pixels")
	}
	if count <= 1 {
		a.Plays = 0
		a.frames = []frame{{end: pos, replace: true}}
		a.decode = func(_ *Player, f frame) (Picture, error) {
			m, err := decodePNG(bytes.NewReader(a.data[:f.end]))
			return Picture{Image: m}, err
		}
		return nil
	}
	if uint64(len(a.frames)) != uint64(count) || !hasData {
		return fmt.Errorf("%w: it declares %d frames and holds %d", errAPNG, count, len(a.frames))
	}
	a.decode = func(pl *Player, f frame) (Picture, error) {
		if pl.pngFrames == nil {
			pl.pngFrames = &PNGFrames{Header: header, Shared: shared}
		}
		return a.pngPicture(pl, pl.pngFrames, f)
	}
	return nil
}

// pngPicture decodes the frame whose fcTL chunk starts at f.start, from the IDAT or fdAT chunks up to f.end.
func (a *Animation) pngPicture(pl *Player, frames *PNGFrames, f frame) (Picture, error) {
	c, pos, _ := NextPNGChunk(a.data, f.start)
	fc, err := ParseFrameControl(c.Data)
	if err != nil {
		return Picture{}, err
	}
	data := pl.pngData[:0]
	for pos < f.end {
		c, pos, _ = NextPNGChunk(a.data, pos)
		switch c.Type {
		case "IDAT":
			data = append(data, c.Data)
		case "fdAT":
			data = append(data, c.Data[4:])
		}
	}
	pl.pngData = data
	m, err := frames.Decode(fc.W, fc.H, data)
	return Picture{Image: m, At: image.Pt(int(fc.X), int(fc.Y))}, err
}
