package driver

import (
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"unicode"
)

const (
	assetReadChunk      = 256 << 10
	assetReadMaxInitCap = 64 << 20
)

// ValidAssetPath reports whether name is a clean slash-separated relative path
// within an app's resources: non-empty, not ".", no leading or trailing slash,
// no "." or ".." segments, no backslashes or colons, and no control characters.
func ValidAssetPath(name string) bool {
	return fs.ValidPath(name) && name != "." &&
		!strings.ContainsAny(name, `\:`) &&
		strings.IndexFunc(name, unicode.IsControl) < 0
}

// ParseAssetURI parses an asset: URI into a validated slash-separated relative
// path within the app's resources. Query and fragment components are ignored.
func ParseAssetURI(uri string) (string, error) {
	if !HasSchemePrefix(uri, "asset") || strings.HasPrefix(uri[len("asset:"):], "//") {
		return "", fmt.Errorf("invalid asset URL %q", uri)
	}
	u, err := url.Parse(uri)
	if err == nil && u.Scheme == "asset" && u.Host == "" && u.User == nil && !strings.HasPrefix(u.Path, "//") {
		name := strings.TrimPrefix(u.Path, "/")
		if u.Opaque != "" {
			name, err = url.PathUnescape(u.Opaque)
		}
		if err == nil && ValidAssetPath(name) {
			return name, nil
		}
	}
	return "", fmt.Errorf("invalid asset URL %q", uri)
}

// ResolveAssetPath resolves an asset: URI to a path under root, rejecting
// invalid asset paths and symlinks that escape root.
func ResolveAssetPath(root, uri string) (string, error) {
	if root == "" {
		return "", errors.New("empty asset root")
	}
	rel, err := ParseAssetURI(uri)
	if err != nil {
		return "", err
	}
	if dir, err := os.OpenRoot(root); err == nil {
		_, statErr := dir.Stat(rel)
		dir.Close()
		if statErr != nil && !errors.Is(statErr, fs.ErrNotExist) {
			return "", statErr
		}
	}
	return filepath.Join(root, filepath.FromSlash(rel)), nil
}

// ReadAssetFile reads a regular resource file without following symlinks outside root.
func ReadAssetFile(ctx context.Context, root, name string) ([]byte, error) {
	return ReadAssetFileProgress(ctx, root, name, nil)
}

// ReadAssetFileProgress reads a regular resource file without following symlinks
// outside root, calling progress (when non-nil) as chunks are read with the
// cumulative bytes loaded and the file's total size.
func ReadAssetFileProgress(ctx context.Context, root, name string, progress func(loaded, total int64)) ([]byte, error) {
	f, size, err := openAssetFile(ctx, root, name)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	return readAssetContext(ctx, f, size, progress)
}

func readAssetContext(ctx context.Context, r io.Reader, total int64, progress func(loaded, total int64)) ([]byte, error) {
	initCap := int64(32 << 10)
	if total > 0 {
		initCap = min(total, assetReadMaxInitCap-1) + 1
	}
	buf := make([]byte, 0, initCap)
	var reported bool
	for {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		if len(buf) == cap(buf) {
			buf = append(buf, 0)[:len(buf)]
		}
		end := min(len(buf)+assetReadChunk, cap(buf))
		n, err := r.Read(buf[len(buf):end])
		buf = buf[:len(buf)+n]
		if cerr := ctx.Err(); cerr != nil {
			return nil, cerr
		}
		if n > 0 && progress != nil {
			t := max(total, int64(0))
			if t > 0 && int64(len(buf)) > t {
				t = 0
			}
			progress(int64(len(buf)), t)
			reported = true
		}
		if errors.Is(err, io.EOF) {
			if progress != nil && (!reported || int64(len(buf)) != total) {
				progress(int64(len(buf)), int64(len(buf)))
			}
			if len(buf) == 0 {
				return []byte{}, nil
			}
			return buf, nil
		}
		if err != nil {
			return nil, err
		}
	}
}

// openAssetFile opens a regular resource file and returns its size, without
// following symlinks outside root.
func openAssetFile(ctx context.Context, root, name string) (*os.File, int64, error) {
	if err := ctx.Err(); err != nil {
		return nil, 0, err
	}
	if !ValidAssetPath(name) {
		return nil, 0, fmt.Errorf("invalid asset path %q", name)
	}
	dir, err := os.OpenRoot(root)
	if err != nil {
		return nil, 0, err
	}
	defer dir.Close()
	f, err := dir.Open(name)
	if err != nil {
		return nil, 0, err
	}
	info, err := f.Stat()
	if err == nil && !info.Mode().IsRegular() {
		err = fmt.Errorf("asset %q is not a regular file", name)
	}
	if err != nil {
		f.Close()
		return nil, 0, err
	}
	return f, info.Size(), nil
}
