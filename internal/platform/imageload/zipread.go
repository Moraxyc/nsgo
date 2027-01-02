package imageload

import (
	"compress/flate"
	"context"
	"encoding/binary"
	"errors"
	"io"
	"io/fs"
	"os"

	"github.com/nsgo-dev/nsgo/internal/driver"
)

// ZipIndex indexes a read-only ZIP archive (such as an Android APK or split APK)
// without importing archive/zip, whose init() registers the flate compressor
// (~55 KB of unused encoder code in read-only APK readers).
type ZipIndex struct {
	f       *os.File
	entries map[string]zipEntry
}

type zipEntry struct {
	method     uint16
	compSize   int64
	uncompSize int64
	localOff   int64
}

// OpenZipIndex opens a ZIP archive at path and indexes its central directory.
func OpenZipIndex(path string) (*ZipIndex, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	info, err := f.Stat()
	if err != nil {
		f.Close()
		return nil, err
	}
	entries, err := parseZipCentralDir(f, info.Size())
	if err != nil {
		f.Close()
		return nil, err
	}
	return &ZipIndex{f: f, entries: entries}, nil
}

// Close closes the underlying archive file.
func (z *ZipIndex) Close() error {
	if z == nil || z.f == nil {
		return nil
	}
	return z.f.Close()
}

// Open returns a reader for the named entry, or fs.ErrNotExist if absent.
// Only Stored (0) and Deflate (8) entries are supported.
func (z *ZipIndex) Open(name string) (io.ReadCloser, error) {
	e, sr, err := z.entry(name)
	if err != nil {
		return nil, err
	}
	if e.method == 0 {
		return io.NopCloser(sr), nil
	}
	return flate.NewReader(sr), nil
}

// entry finds the named entry and its bytes as the archive holds them,
// Stored or Deflated.
func (z *ZipIndex) entry(name string) (zipEntry, *io.SectionReader, error) {
	e, ok := z.entries[name]
	if !ok {
		return e, nil, fs.ErrNotExist
	}
	if e.method != 0 && e.method != 8 {
		return e, nil, errors.New("imageload: unsupported zip compression method")
	}
	var lfh [30]byte
	if _, err := z.f.ReadAt(lfh[:], e.localOff); err != nil {
		return e, nil, err
	}
	if binary.LittleEndian.Uint32(lfh[0:4]) != 0x04034b50 {
		return e, nil, errors.New("imageload: invalid zip local header")
	}
	nameLen := int64(binary.LittleEndian.Uint16(lfh[26:28]))
	extraLen := int64(binary.LittleEndian.Uint16(lfh[28:30]))
	dataOff := e.localOff + 30 + nameLen + extraLen
	return e, io.NewSectionReader(z.f, dataOff, e.compSize), nil
}

// OpenRanges opens the named entry for ranged reads, or returns fs.ErrNotExist
// if absent. The archive must stay open. A Deflate entry is inflated only up
// to the end of each range, from the start again when a range is before the
// last one, so memory stays bounded whatever its size.
func (z *ZipIndex) OpenRanges(name string) (driver.AssetFile, error) {
	e, sr, err := z.entry(name)
	if err != nil {
		return nil, err
	}
	return &zipRanges{size: e.uncompSize, data: sr, deflated: e.method != 0}, nil
}

type zipRanges struct {
	size     int64
	data     *io.SectionReader
	deflated bool
	inflate  io.ReadCloser // a deflated entry's reader, at pos
	pos      int64
}

func (f *zipRanges) Size() int64 { return f.size }

// Close leaves the archive open, and what inflates to the garbage collector, as a read may still use it.
func (f *zipRanges) Close() error { return nil }

func (f *zipRanges) ReadRange(ctx context.Context, p []byte, off int64) (int, error) {
	if !f.deflated {
		if err := ctx.Err(); err != nil {
			return 0, err
		}
		return f.data.ReadAt(p, off)
	}
	if f.inflate == nil {
		f.inflate = flate.NewReader(io.NewSectionReader(f.data, 0, f.data.Size()))
	} else if off < f.pos {
		if err := f.inflate.(flate.Resetter).Reset(io.NewSectionReader(f.data, 0, f.data.Size()), nil); err != nil {
			return 0, err
		}
		f.pos = 0
	}
	for f.pos < off {
		if err := ctx.Err(); err != nil {
			return 0, err
		}
		n, err := io.CopyN(io.Discard, f.inflate, min(off-f.pos, 256<<10))
		f.pos += n
		if err != nil {
			return 0, err
		}
	}
	if err := ctx.Err(); err != nil {
		return 0, err
	}
	n, err := io.ReadFull(f.inflate, p)
	f.pos += int64(n)
	return n, err
}

// OpenZipEntry opens a single entry from the ZIP archive at zipPath and closes
// the archive when the returned ReadCloser is closed.
func OpenZipEntry(zipPath, entry string) (io.ReadCloser, error) {
	z, err := OpenZipIndex(zipPath)
	if err != nil {
		return nil, err
	}
	rc, err := z.Open(entry)
	if err != nil {
		z.Close()
		return nil, err
	}
	return &zipOwnedFile{ReadCloser: rc, z: z}, nil
}

type zipOwnedFile struct {
	io.ReadCloser
	z *ZipIndex
}

func (f *zipOwnedFile) Close() error {
	return errors.Join(f.ReadCloser.Close(), f.z.Close())
}

func parseZipCentralDir(r io.ReaderAt, size int64) (map[string]zipEntry, error) {
	if size < 22 {
		return nil, errors.New("imageload: truncated zip archive")
	}
	// End of central directory sits within the last 65535 + 22 bytes.
	tailLen := min(size, int64(65535+22))
	tailOff := size - tailLen
	tail := make([]byte, tailLen)
	if _, err := r.ReadAt(tail, tailOff); err != nil {
		return nil, err
	}
	eocdIdx := -1
	for i := len(tail) - 22; i >= 0; i-- {
		if binary.LittleEndian.Uint32(tail[i:i+4]) == 0x06054b50 {
			commentLen := int(binary.LittleEndian.Uint16(tail[i+20 : i+22]))
			if i+22+commentLen == len(tail) {
				eocdIdx = i
				break
			}
		}
	}
	if eocdIdx < 0 {
		return nil, errors.New("imageload: zip end of central directory not found")
	}
	cdCount := int64(binary.LittleEndian.Uint16(tail[eocdIdx+10 : eocdIdx+12]))
	cdSize := int64(binary.LittleEndian.Uint32(tail[eocdIdx+12 : eocdIdx+16]))
	cdOff := int64(binary.LittleEndian.Uint32(tail[eocdIdx+16 : eocdIdx+20]))
	// Handle ZIP64 EOCD if any field is saturated.
	if cdCount == 0xffff || cdSize == 0xffffffff || cdOff == 0xffffffff {
		locPos := tailOff + int64(eocdIdx) - 20
		if locPos >= 0 {
			var loc [20]byte
			if _, err := r.ReadAt(loc[:], locPos); err == nil && binary.LittleEndian.Uint32(loc[0:4]) == 0x07064b50 {
				eocd64Off := int64(binary.LittleEndian.Uint64(loc[8:16]))
				var eocd64 [56]byte
				if _, err := r.ReadAt(eocd64[:], eocd64Off); err == nil && binary.LittleEndian.Uint32(eocd64[0:4]) == 0x06064b50 {
					cdCount = int64(binary.LittleEndian.Uint64(eocd64[32:40]))
					cdSize = int64(binary.LittleEndian.Uint64(eocd64[40:48]))
					cdOff = int64(binary.LittleEndian.Uint64(eocd64[48:56]))
				}
			}
		}
	}
	if cdOff < 0 || cdSize < 0 || cdOff+cdSize > size {
		return nil, errors.New("imageload: invalid zip central directory bounds")
	}
	cd := make([]byte, cdSize)
	if _, err := r.ReadAt(cd, cdOff); err != nil {
		return nil, err
	}
	entries := make(map[string]zipEntry, cdCount)
	for pos := 0; pos+46 <= len(cd); {
		if binary.LittleEndian.Uint32(cd[pos:pos+4]) != 0x02014b50 {
			break
		}
		method := binary.LittleEndian.Uint16(cd[pos+10 : pos+12])
		compSize := int64(binary.LittleEndian.Uint32(cd[pos+20 : pos+24]))
		uncompSize := int64(binary.LittleEndian.Uint32(cd[pos+24 : pos+28]))
		nameLen := int(binary.LittleEndian.Uint16(cd[pos+28 : pos+30]))
		extraLen := int(binary.LittleEndian.Uint16(cd[pos+30 : pos+32]))
		commentLen := int(binary.LittleEndian.Uint16(cd[pos+32 : pos+34]))
		localOff := int64(binary.LittleEndian.Uint32(cd[pos+42 : pos+46]))
		end := pos + 46 + nameLen + extraLen + commentLen
		if end > len(cd) {
			break
		}
		name := string(cd[pos+46 : pos+46+nameLen])
		if compSize == 0xffffffff || uncompSize == 0xffffffff || localOff == 0xffffffff {
			extra := cd[pos+46+nameLen : pos+46+nameLen+extraLen]
			for ep := 0; ep+4 <= len(extra); {
				tag := binary.LittleEndian.Uint16(extra[ep : ep+2])
				sz := int(binary.LittleEndian.Uint16(extra[ep+2 : ep+4]))
				ep += 4
				if ep+sz > len(extra) {
					break
				}
				if tag == 0x0001 {
					fp := ep
					if uncompSize == 0xffffffff && fp+8 <= ep+sz {
						uncompSize = int64(binary.LittleEndian.Uint64(extra[fp : fp+8]))
						fp += 8
					}
					if compSize == 0xffffffff && fp+8 <= ep+sz {
						compSize = int64(binary.LittleEndian.Uint64(extra[fp : fp+8]))
						fp += 8
					}
					if localOff == 0xffffffff && fp+8 <= ep+sz {
						localOff = int64(binary.LittleEndian.Uint64(extra[fp : fp+8]))
					}
					break
				}
				ep += sz
			}
		}
		entries[name] = zipEntry{method: method, compSize: compSize, uncompSize: uncompSize, localOff: localOff}
		pos = end
	}
	return entries, nil
}
