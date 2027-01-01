//go:build !nsgo_noimagedecode

package imagedecode

import (
	"bytes"
	"encoding/binary"
	"errors"
	"io"
	"math"
	"os"

	"github.com/nsgo-dev/nsgo/internal/imageframes"
)

// Plays returns how many times an animated GIF, WebP or APNG plays, 0
// for ever, read from its header without decoding it, for a decoder that
// does not report it: as Decode reports it in Image.Plays.
func Plays(data []byte) int {
	switch Sniff(data) {
	case GIF:
		if n, ok := gifPlaysIn(data); ok {
			return n
		}
		return imageframes.GIFPlays(-1)
	case WebP:
		if len(data) < 12 {
			return 0
		}
		body := data[12:]
		for pos := 0; ; {
			c, next, ok := imageframes.NextRIFFChunk(body, pos)
			if !ok {
				break
			}
			if c.ID == "ANIM" && len(c.Data) >= 6 {
				return int(binary.LittleEndian.Uint16(c.Data[4:]))
			}
			pos = next
		}
	case PNG:
		if !bytes.HasPrefix(data, pngSig) {
			return 0
		}
		for pos := len(pngSig); ; {
			c, next, ok := imageframes.NextPNGChunk(data, pos)
			if !ok {
				break
			}
			if c.Type == "acTL" && len(c.Data) >= 8 {
				return int(min(uint64(binary.BigEndian.Uint32(c.Data[4:8])), uint64(math.MaxInt32)))
			}
			if c.Type == "IDAT" || c.Type == "IEND" {
				break
			}
			pos = next
		}
	}
	return 0
}

var (
	gifNetscapeExt = []byte("\x21\xff\x0bNETSCAPE2.0")
	gifAnimExtsExt = []byte("\x21\xff\x0bANIMEXTS1.0")
)

func gifPlaysIn(data []byte) (int, bool) {
	// The NETSCAPE2.0 application extension's loop count, its
	// sub-block 1, counts repetitions after the first play.
	for _, sig := range [...][]byte{gifNetscapeExt, gifAnimExtsExt} {
		_, after, ok := bytes.Cut(data, sig)
		if !ok {
			continue
		}
		b := after
		if len(b) >= 4 && b[0] >= 3 && b[1] == 1 {
			return imageframes.GIFPlays(int(binary.LittleEndian.Uint16(b[2:]))), true
		}
	}
	return 0, false
}

// PlaysFile reads the loop count of an animated GIF, WebP or APNG directly
// from path without loading the whole file onto Go's heap.
func PlaysFile(path string) int {
	f, err := os.Open(path)
	if err != nil {
		return 0
	}
	defer f.Close()
	var hdr [4096]byte
	n, err := io.ReadFull(f, hdr[:])
	if err != nil && !errors.Is(err, io.EOF) && !errors.Is(err, io.ErrUnexpectedEOF) {
		return 0
	}
	head := hdr[:n]
	switch Sniff(head) {
	case GIF:
		if plays, ok := gifPlaysIn(head); ok {
			return plays
		}
		if n == len(hdr) {
			// Scan up to 64 KiB in case a large comment precedes NETSCAPE2.0.
			buf := make([]byte, 64<<10)
			copy(buf, head)
			m, _ := io.ReadFull(f, buf[n:])
			if plays, ok := gifPlaysIn(buf[:n+m]); ok {
				return plays
			}
		}
		return imageframes.GIFPlays(-1)
	case WebP:
		if _, err := f.Seek(12, io.SeekStart); err != nil {
			return 0
		}
		var ch [8]byte
		for range 128 {
			if _, err := io.ReadFull(f, ch[:]); err != nil {
				return 0
			}
			sz := int64(binary.LittleEndian.Uint32(ch[4:8]))
			if string(ch[:4]) == "ANIM" && sz >= 6 {
				var anim [6]byte
				if _, err := io.ReadFull(f, anim[:]); err == nil {
					return int(binary.LittleEndian.Uint16(anim[4:6]))
				}
				return 0
			}
			skip := sz + (sz & 1)
			if _, err := f.Seek(skip, io.SeekCurrent); err != nil {
				return 0
			}
		}
	case PNG:
		_, numPlays, ok := scanPNGACTL(f)
		if ok {
			return int(min(uint64(numPlays), uint64(math.MaxInt32)))
		}
	}
	return 0
}

// IsAnimatedPNGFile reports whether path is an animated PNG (contains an acTL
// chunk with more than one frame before the first IDAT chunk) without reading
// the full file into memory.
func IsAnimatedPNGFile(path string) bool {
	f, err := os.Open(path)
	if err != nil {
		return false
	}
	defer f.Close()
	numFrames, _, ok := scanPNGACTL(f)
	return ok && numFrames > 1
}

// scanPNGACTL seeks through PNG chunk headers before IDAT looking for acTL.
func scanPNGACTL(f *os.File) (numFrames, numPlays uint32, ok bool) {
	if _, err := f.Seek(0, io.SeekStart); err != nil {
		return 0, 0, false
	}
	var sig [8]byte
	if _, err := io.ReadFull(f, sig[:]); err != nil || !bytes.Equal(sig[:], pngSig) {
		return 0, 0, false
	}
	var ch [8]byte
	for range 256 {
		if _, err := io.ReadFull(f, ch[:]); err != nil {
			return 0, 0, false
		}
		length := int64(binary.BigEndian.Uint32(ch[:4]))
		typ := string(ch[4:8])
		if typ == "acTL" && length >= 8 {
			var body [8]byte
			if _, err := io.ReadFull(f, body[:]); err != nil {
				return 0, 0, false
			}
			return binary.BigEndian.Uint32(body[0:4]), binary.BigEndian.Uint32(body[4:8]), true
		}
		if typ == "IDAT" || typ == "IEND" {
			return 0, 0, false
		}
		if _, err := f.Seek(length+4, io.SeekCurrent); err != nil {
			return 0, 0, false
		}
	}
	return 0, 0, false
}
