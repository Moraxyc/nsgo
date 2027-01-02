package imageload

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"net/url"
	"os"
	"path/filepath"
	"runtime"
	"strings"

	"github.com/nsgo-dev/nsgo/internal/driver"
	"github.com/nsgo-dev/nsgo/internal/exif"
)

// LocalFile describes a verified regular image file on local disk that a
// platform backend can hand directly to its native decoder without reading or
// caching the encoded bytes on Go's heap.
type LocalFile struct {
	Path    string // absolute filesystem path
	Size    int64
	ModTime int64 // UnixNano

	assetRel string // non-empty when resolved from an asset: URI under ResourceRoot
}

// ErrFallback is returned by InfoWithFile's fileSize callback when the native
// file path does not handle the file's format (such as SVG or KTX2) and
// InfoWithFile should fall back to reading the bytes for dataSize.
var ErrFallback = errors.New("imageload: fall back to byte decode")

// isLocalURI reports whether uri refers to a local on-disk file (a file: URL,
// a bare filesystem path, or an on-disk asset: URI outside Android and js).
func isLocalURI(uri string) bool {
	if uri == "" || runtime.GOOS == "js" {
		return false
	}
	switch {
	case strings.HasPrefix(uri, "data:"),
		driver.HasSchemePrefix(uri, "http"),
		driver.HasSchemePrefix(uri, "https"):
		return false
	case driver.HasSchemePrefix(uri, "asset"):
		return runtime.GOOS != "android"
	default:
		return true
	}
}

// ResolveLocalFile resolves src to a verified regular file on local disk when
// src names a file: URL, a bare local path, or an on-disk asset: resource.
//
// When ok is true and err is nil, callers may decode directly from lf.Path
// without reading the file into Go's heap. When ok is false and err is nil,
// src is not a regular local file (for example inline Data, http(s), data:,
// an Android APK asset, or a non-regular special file) and callers should use
// Load instead. When err is non-nil, src failed validation, access checks,
// cancellation, or stat and callers should report err directly.
func ResolveLocalFile(ctx context.Context, src driver.ImageSource) (LocalFile, bool, error) {
	if len(src.Data) > 0 {
		return LocalFile{}, false, nil
	}
	uri := src.URI
	if uri == "" {
		return LocalFile{}, false, errors.New("imageload: empty source")
	}
	if err := ctx.Err(); err != nil {
		return LocalFile{}, false, err
	}
	if !isLocalURI(uri) {
		return LocalFile{}, false, nil
	}
	if driver.HasSchemePrefix(uri, "asset") {
		rel, err := driver.ParseAssetURI(uri)
		if err != nil {
			return LocalFile{}, false, err
		}
		dir, err := os.OpenRoot(ResourceRoot)
		if err != nil {
			return LocalFile{}, false, err
		}
		defer dir.Close()
		info, err := dir.Stat(rel)
		if err != nil {
			return LocalFile{}, false, err
		}
		if !info.Mode().IsRegular() {
			return LocalFile{}, false, fmt.Errorf("imageload: asset %q is not a regular file", rel)
		}
		path := filepath.Join(ResourceRoot, filepath.FromSlash(rel))
		if abs, err := filepath.Abs(path); err == nil {
			path = abs
		}
		return LocalFile{
			Path:     path,
			Size:     info.Size(),
			ModTime:  info.ModTime().UnixNano(),
			assetRel: rel,
		}, true, nil
	}
	win := runtime.GOOS == "windows"
	if check := driver.ImageSourceCheck(src); check != nil {
		canonPath, err := driver.ResolveLocalMediaPath(uri, win)
		if err != nil {
			if cerr := check(uri); cerr != nil {
				return LocalFile{}, false, cerr
			}
			return LocalFile{}, false, err
		}
		canonURL := driver.CanonicalFileURL(canonPath, win)
		if err := check(canonURL); err != nil {
			return LocalFile{}, false, err
		}
		info, err := os.Stat(canonPath)
		if err != nil {
			return LocalFile{}, false, err
		}
		if !info.Mode().IsRegular() {
			return LocalFile{}, false, fmt.Errorf("imageload: %q is not a regular file", canonPath)
		}
		return LocalFile{
			Path:    canonPath,
			Size:    info.Size(),
			ModTime: info.ModTime().UnixNano(),
		}, true, nil
	}
	var path string
	if driver.HasSchemePrefix(uri, "file") {
		u, err := url.Parse(uri)
		if err != nil {
			return LocalFile{}, false, err
		}
		path, err = driver.FileURLPath(u, win)
		if err != nil {
			return LocalFile{}, false, fmt.Errorf("imageload: %s: %w", uri, err)
		}
	} else {
		path = uri
	}
	info, err := os.Stat(path)
	if err != nil {
		return LocalFile{}, false, err
	}
	if info.IsDir() {
		return LocalFile{}, false, fmt.Errorf("imageload: %q is a directory", path)
	}
	if !info.Mode().IsRegular() {
		return LocalFile{}, false, nil
	}
	if abs, err := filepath.Abs(path); err == nil {
		path = abs
	}
	return LocalFile{
		Path:    path,
		Size:    info.Size(),
		ModTime: info.ModTime().UnixNano(),
	}, true, nil
}

func (lf LocalFile) open() (*os.File, error) {
	if lf.assetRel == "" {
		return os.Open(lf.Path)
	}
	dir, err := os.OpenRoot(ResourceRoot)
	if err != nil {
		return nil, err
	}
	defer dir.Close()
	return dir.Open(lf.assetRel)
}

// Orientation reads lf's EXIF orientation (exif.Orientation), opening the file
// only when it lies past head, the leading bytes PeekHeader read.
func (lf LocalFile) Orientation(head []byte) int {
	r := &pastHead{lf: lf, head: head}
	defer r.Close()
	return exif.Orientation(r)
}

// PrefixedWebP reports exif.PrefixedWebP of lf, reading as Orientation does.
func (lf LocalFile) PrefixedWebP(head []byte) bool {
	r := &pastHead{lf: lf, head: head}
	defer r.Close()
	return exif.PrefixedWebP(r)
}

// pastHead reads head from memory and only what follows it from the file.
type pastHead struct {
	lf   LocalFile
	head []byte
	f    *os.File
	err  error
}

func (r *pastHead) ReadAt(p []byte, off int64) (int, error) {
	if off >= 0 && off+int64(len(p)) <= int64(len(r.head)) {
		return copy(p, r.head[off:]), nil
	}
	if r.f == nil && r.err == nil {
		r.f, r.err = r.lf.open()
	}
	if r.err != nil {
		return 0, r.err
	}
	return r.f.ReadAt(p, off)
}

// Close closes the file, if ReadAt had to open it.
func (r *pastHead) Close() {
	if r.f != nil {
		r.f.Close()
	}
}

// PeekHeader reads up to len(buf) leading bytes from lf into buf without
// loading the whole file onto Go's heap, for format sniffing.
func (lf LocalFile) PeekHeader(buf []byte) ([]byte, error) {
	if len(buf) == 0 {
		return buf[:0], nil
	}
	f, err := lf.open()
	if err != nil {
		return nil, err
	}
	defer f.Close()
	n, err := io.ReadFull(f, buf)
	if err != nil && !errors.Is(err, io.EOF) && !errors.Is(err, io.ErrUnexpectedEOF) {
		return nil, err
	}
	return buf[:n], nil
}

// Read reads lf's full contents with cancellation and progress reporting,
// without storing the bytes in imageload's in-memory LRU cache.
func (lf LocalFile) Read(ctx context.Context, progress Progress) ([]byte, error) {
	if lf.assetRel != "" {
		data, err := readResource(ctx, lf.assetRel, nil)
		if err == nil && progress != nil && len(data) > 0 {
			progress(int64(len(data)), int64(len(data)))
		}
		return data, err
	}
	return readFile(ctx, lf.Path, progress)
}

// MaybeSVGHeader reports whether head could be the leading bytes of a plain or
// gzipped SVG document (for example one with a long XML comment preamble before
// <svg) so a native raster decoder can fall back to reading the full file.
func MaybeSVGHeader(head []byte) bool {
	if bytes.HasPrefix(head, []byte{0x1f, 0x8b}) {
		return true
	}
	b := bytes.TrimPrefix(head, []byte("\xef\xbb\xbf"))
	b = bytes.TrimLeft(b, " \t\r\n")
	return len(b) > 0 && b[0] == '<'
}

// InfoWithFile answers an ItemImageInfo, calling fileSize when the source is a
// verified regular local file instead of reading the file into Go's heap and
// imageload's LRU cache. If fileSize returns ErrFallback, the file is read
// without caching and passed to dataSize. Non-local sources use Load and
// dataSize as Info does.
func InfoWithFile(it *driver.MountItem, fileSize func(LocalFile) (driver.Size, error), dataSize func([]byte) (driver.Size, error)) driver.Event {
	ev := driver.Event{Kind: driver.EventImageInfo, Count: it.Count}
	var src driver.ImageSource
	if it.Image() != nil {
		src = it.Image().Source
	}
	lf, ok, err := ResolveLocalFile(context.Background(), src)
	if err == nil && ok && fileSize != nil {
		ev.Size, err = fileSize(lf)
		if errors.Is(err, ErrFallback) {
			var data []byte
			data, err = lf.Read(context.Background(), nil)
			if err == nil {
				ev.Size, err = dataSize(data)
			}
		}
	} else if err == nil {
		var data []byte
		data, err = Load(context.Background(), src, nil)
		if err == nil {
			ev.Size, err = dataSize(data)
		}
	}
	if err != nil {
		ev.Text = err.Error()
	}
	return ev
}
