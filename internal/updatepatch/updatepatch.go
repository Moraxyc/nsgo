// Package updatepatch makes and applies binary patches between two versions of an update package, so that an installed copy which is the previous version's package, such as a running AppImage, a portable Windows executable or Android's installed APK, downloads only what changed ([updates]).
//
// A patch is the magic "NSGOPAT1", the base's and the result's sizes as unsigned varints, then a DEFLATE stream of entries, as bsdiff writes them: each adds bytes to the base's at the current position (result = base + diff, byte by byte, so bytes that moved without changing are zeros that compress away), copies bytes the base lacks, and moves the position by a signed amount. It needs only the standard library, as every app that updates links it, and finds matches with a rolling hash rather than a suffix array, keeping the tool's memory near twice the base's size.
//
// [updates]: https://github.com/nsgo-dev/nsgo/blob/main/docs/architecture/updates.md
package updatepatch

import (
	"bufio"
	"bytes"
	"compress/flate"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"math/bits"
)

// magic opens every patch.
const magic = "NSGOPAT1"

// window is the length of the runs Make looks up in the base, and step how far apart the base's runs it indexes start.
const (
	window = 32
	step   = 8
)

// ErrCorrupt is what Apply fails with when the patch is not one Make wrote or does not fit the base.
var ErrCorrupt = errors.New("updatepatch: corrupt patch")

// Make writes to w the patch that makes result from base.
func Make(base, result []byte, w io.Writer) error {
	bw := bufio.NewWriter(w)
	header := binary.AppendUvarint([]byte(magic), uint64(len(base)))
	header = binary.AppendUvarint(header, uint64(len(result)))
	if _, err := bw.Write(header); err != nil {
		return err
	}
	zw, err := flate.NewWriter(bw, flate.BestCompression)
	if err != nil {
		return err
	}
	if err := diff(base, result, zw); err != nil {
		return err
	}
	if err := zw.Close(); err != nil {
		return err
	}
	return bw.Flush()
}

// hashMul is the rolling hash's multiplier.
const hashMul = 0x01000193

// hashPow is hashMul to the power window-1, which rolls the oldest byte out.
var hashPow = func() uint32 {
	p := uint32(1)
	for range window - 1 {
		p *= hashMul
	}
	return p
}()

func hashOf(b []byte) uint32 {
	var h uint32
	for _, c := range b[:window] {
		h = h*hashMul + uint32(c)
	}
	return h
}

func roll(h uint32, out, in byte) uint32 {
	return (h-uint32(out)*hashPow)*hashMul + uint32(in)
}

// index maps the hashes of the base's runs that start every step bytes to where they start, plus one, 0 for none; a later run replaces an earlier one with the same slot.
type index struct {
	slots []uint32
	shift uint
}

func newIndex(base []byte) *index {
	n := len(base) / step
	size := 1 << max(bits.Len(uint(n*2)), 4)
	ix := &index{slots: make([]uint32, size), shift: uint(32 - bits.Len(uint(size-1)))}
	if len(base) < window {
		return ix
	}
	slots := ix.slots
	shift := ix.shift
	h := hashOf(base)
	p := 0
	limit := len(base) - window
	for ; p+step <= limit; p += step {
		slots[(h*0x9E3779B1)>>shift] = uint32(p + 1)
		out := base[p : p+step : p+step]
		in := base[p+window : p+window+step : p+window+step]
		h = roll(h, out[0], in[0])
		h = roll(h, out[1], in[1])
		h = roll(h, out[2], in[2])
		h = roll(h, out[3], in[3])
		h = roll(h, out[4], in[4])
		h = roll(h, out[5], in[5])
		h = roll(h, out[6], in[6])
		h = roll(h, out[7], in[7])
	}
	for {
		if p%step == 0 {
			slots[(h*0x9E3779B1)>>shift] = uint32(p + 1)
		}
		if p >= limit {
			break
		}
		h = roll(h, base[p], base[p+window])
		p++
	}
	return ix
}

func (ix *index) slot(h uint32) uint32 { return (h * 0x9E3779B1) >> ix.shift }

func (ix *index) lookup(h uint32) (int, bool) {
	p := ix.slots[ix.slot(h)]
	return int(p) - 1, p != 0
}

func matchLen(a, b []byte) int {
	n := min(len(a), len(b))
	i := 0
	for i+64 <= n && bytes.Equal(a[i:i+64], b[i:i+64]) {
		i += 64
	}
	for ; i < n; i++ {
		if a[i] != b[i] {
			return i
		}
	}
	return n
}

// diff writes the entries that make result from base to w.
func diff(base, result []byte, w io.Writer) error {
	if len(base) > 1<<32-2 {
		return errors.New("updatepatch: the base is larger than 4 GiB")
	}
	ix := newIndex(base)
	e := entryWriter{w: w, base: base, result: result}
	// The current alignment: result[t] pairs with base[t+off]. addStart is where the entry being built started adding, and matched where the last exact run in the alignment ended.
	off, addStart, matched := 0, 0, 0
	t := 0
	var h uint32
	hashed := -1
	for t+window <= len(result) {
		// A run the current alignment still matches continues the entry.
		if p := t + off; p >= 0 && p+window <= len(base) && bytes.Equal(base[p:p+window], result[t:t+window]) {
			t += matchLen(base[p:], result[t:])
			matched = t
			continue
		}
		if hashed != t {
			h, hashed = hashOf(result[t:]), t
		}
		if p, ok := ix.lookup(h); ok && p+window <= len(base) && bytes.Equal(base[p:p+window], result[t:t+window]) {
			n := matchLen(base[p:], result[t:])
			if err := e.cut(&addStart, &off, matched, t, p-t); err != nil {
				return err
			}
			t += n
			matched = t
			continue
		}
		if t+window < len(result) {
			h = roll(h, result[t], result[t+window])
			hashed = t + 1
		}
		t++
	}
	return e.finish(addStart, off, matched)
}

// entryWriter writes the entries diff decides on.
type entryWriter struct {
	w            io.Writer
	base, result []byte
	// pos is where in the base the next entry adds from.
	pos int
	buf []byte
}

// forward is how many of the bytes of result from `from` to `to` adding from the base at alignment off keeps, the prefix where adding beats copying them: matching bytes count twice what the others cost, as in bsdiff.
func (e *entryWriter) forward(from, to, off int) int {
	best, score, bestScore := 0, 0, 0
	for i := from; i < to; i++ {
		p := i + off
		if p < 0 || p >= len(e.base) {
			break
		}
		if e.base[p] == e.result[i] {
			score++
		} else {
			score--
		}
		if score > bestScore {
			best, bestScore = i-from+1, score
		}
	}
	return best
}

// backward is forward's counterpart for the suffix of from..to that adding at alignment off keeps.
func (e *entryWriter) backward(from, to, off int) int {
	best, score, bestScore := 0, 0, 0
	for i := to - 1; i >= from; i-- {
		p := i + off
		if p < 0 || p >= len(e.base) {
			break
		}
		if e.base[p] == e.result[i] {
			score++
		} else {
			score--
		}
		if score > bestScore {
			best, bestScore = to-i, score
		}
	}
	return best
}

// cut ends the entry adding at *off from *addStart before t, where a run at alignment next starts, and starts the next one there: the bytes after the last run the entry matched (matched) that its alignment still fits are added, those the new alignment fits before t are left to the next entry, and the rest are copied.
func (e *entryWriter) cut(addStart, off *int, matched, t, next int) error {
	f := e.forward(matched, t, *off)
	b := e.backward(matched+f, t, next)
	addEnd, extraEnd := matched+f, t-b
	if err := e.entry(*addStart, addEnd, extraEnd, *off); err != nil {
		return err
	}
	*addStart, *off = extraEnd, next
	return nil
}

func (e *entryWriter) finish(addStart, off, matched int) error {
	f := e.forward(matched, len(e.result), off)
	return e.entry(addStart, matched+f, len(e.result), off)
}

// entry writes one entry: it moves the position to addStart+off, adds result[addStart:addEnd] to the base from there and copies result[addEnd:extraEnd].
func (e *entryWriter) entry(addStart, addEnd, extraEnd, off int) error {
	if extraEnd == addStart {
		// An entry that writes nothing leaves its move to the next.
		return nil
	}
	from := addStart + off
	if addEnd == addStart {
		from = e.pos
	}
	b := e.buf[:0]
	addLen := addEnd - addStart
	extraLen := extraEnd - addEnd
	need := 30 + addLen + extraLen
	if cap(b) < need {
		b = make([]byte, 0, need)
	}
	b = binary.AppendUvarint(b, uint64(addLen))
	b = binary.AppendUvarint(b, uint64(extraLen))
	b = binary.AppendVarint(b, int64(from-e.pos))
	if addLen > 0 {
		start := len(b)
		b = b[:start+addLen]
		dst := b[start : start+addLen : start+addLen]
		res := e.result[addStart:addEnd:addEnd]
		bas := e.base[from : from+addLen : from+addLen]
		i := 0
		for ; i+7 < addLen; i += 8 {
			d := dst[i : i+8 : i+8]
			r := res[i : i+8 : i+8]
			s := bas[i : i+8 : i+8]
			d[0] = r[0] - s[0]
			d[1] = r[1] - s[1]
			d[2] = r[2] - s[2]
			d[3] = r[3] - s[3]
			d[4] = r[4] - s[4]
			d[5] = r[5] - s[5]
			d[6] = r[6] - s[6]
			d[7] = r[7] - s[7]
		}
		for ; i < addLen; i++ {
			dst[i] = res[i] - bas[i]
		}
	}
	b = append(b, e.result[addEnd:extraEnd]...)
	e.buf = b
	if _, err := e.w.Write(b); err != nil {
		return err
	}
	e.pos = from + (addEnd - addStart)
	return nil
}

// Header reads the base's and the result's sizes a patch names.
func Header(r io.ByteReader) (baseSize, resultSize int64, err error) {
	for i := range len(magic) {
		c, err := r.ReadByte()
		if err != nil || c != magic[i] {
			return 0, 0, ErrCorrupt
		}
	}
	b, err := binary.ReadUvarint(r)
	if err != nil || b > 1<<62 {
		return 0, 0, ErrCorrupt
	}
	n, err := binary.ReadUvarint(r)
	if err != nil || n > 1<<62 {
		return 0, 0, ErrCorrupt
	}
	return int64(b), int64(n), nil
}

// Apply writes to out what patch makes from base, whose size is baseSize, and returns how many bytes it wrote. It fails with ErrCorrupt when the patch names another size of base, reads outside the base or makes more or fewer bytes than it says; the caller checks what it made against the digest it expects.
func Apply(base io.ReaderAt, baseSize int64, patch io.Reader, out io.Writer) (int64, error) {
	br := bufio.NewReader(patch)
	wantBase, size, err := Header(br)
	if err != nil {
		return 0, err
	}
	if wantBase != baseSize {
		return 0, fmt.Errorf("%w: it patches a base of %d bytes, not %d", ErrCorrupt, wantBase, baseSize)
	}
	zr := bufio.NewReader(flate.NewReader(br))
	bw := bufio.NewWriter(out)
	var (
		written int64
		pos     int64
		chunk   = make([]byte, 32<<10)
		baseBuf = make([]byte, 32<<10)
	)
	for written < size {
		addLen, err1 := binary.ReadUvarint(zr)
		extraLen, err2 := binary.ReadUvarint(zr)
		seek, err3 := binary.ReadVarint(zr)
		if err := errors.Join(err1, err2, err3); err != nil {
			return written, ErrCorrupt
		}
		if addLen > uint64(size-written) || extraLen > uint64(size-written)-addLen {
			return written, ErrCorrupt
		}
		pos += seek
		if pos < 0 || pos > baseSize || int64(addLen) > baseSize-pos {
			return written, ErrCorrupt
		}
		for left := int64(addLen); left > 0; {
			n := min(left, int64(len(chunk)))
			if _, err := io.ReadFull(zr, chunk[:n]); err != nil {
				return written, ErrCorrupt
			}
			if _, err := base.ReadAt(baseBuf[:n], pos); err != nil {
				return written, fmt.Errorf("updatepatch: read the base: %w", err)
			}
			for i := range n {
				chunk[i] += baseBuf[i]
			}
			if _, err := bw.Write(chunk[:n]); err != nil {
				return written, err
			}
			pos += n
			left -= n
			written += n
		}
		for left := int64(extraLen); left > 0; {
			n := min(left, int64(len(chunk)))
			if _, err := io.ReadFull(zr, chunk[:n]); err != nil {
				return written, ErrCorrupt
			}
			if _, err := bw.Write(chunk[:n]); err != nil {
				return written, err
			}
			left -= n
			written += n
		}
	}
	if _, err := zr.ReadByte(); err != io.EOF {
		return written, ErrCorrupt
	}
	return written, bw.Flush()
}
