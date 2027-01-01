package core

import (
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"sync"
	"sync/atomic"

	"github.com/nsgo-dev/nsgo/internal/driver"
)

// assetReadMax bounds one read from the host, however large the caller's buffer.
const assetReadMax = 1 << 20

// AssetFile is an open file in the app's resources (Scope.OpenAsset). It is an
// io.ReadSeekCloser for one goroutine at a time, except that Close may be
// called from any goroutine, also during a Read, which then ends with
// fs.ErrClosed.
type AssetFile struct {
	ctx    context.Context
	cancel context.CancelFunc
	src    driver.AssetFile
	closed atomic.Bool

	mu    sync.Mutex
	off   int64
	block []byte // the bytes last read ahead, from at
	at    int64
}

// OpenAsset opens a file in the app's resources, named by an asset: URL such
// as asset:music/level1.ogg, to read parts of it without holding all of it in
// memory. Unlike Scope's other methods it may be called from any goroutine,
// and it can block: call it, and read the file, off the engine's goroutine.
//
// Cancelling ctx ends the opening and every later read, one in progress
// included. The file stays open past the scope's disposal: give it cx.Context
// to end with the scope, and Close it in any case.
//
// It fails as ReadAsset does: a missing file returns ErrAssetNotFound, which
// errors.Is matches, and a host that cannot read bundled files
// ErrAssetsUnavailable. Where the host cannot read part of a file, as on a web
// server that ignores ranges, HarmonyOS and mini programs, opening reads all
// of it into memory.
func (cx *Scope) OpenAsset(ctx context.Context, uri string) (*AssetFile, error) {
	path, err := assetPath(uri)
	if err != nil {
		return nil, err
	}
	// The host's readers are set when the graph is made and never change.
	open := cx.rt.openAsset
	if open == nil {
		if open = cx.rt.openWholeAsset(); open == nil {
			return nil, ErrAssetsUnavailable
		}
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	src, err := open(ctx, path)
	if err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			err = fmt.Errorf("%w: %s", ErrAssetNotFound, uri)
		}
		return nil, err
	}
	f := &AssetFile{src: src}
	f.ctx, f.cancel = context.WithCancel(ctx)
	return f, nil
}

// openWholeAsset serves OpenAsset from the host's reader of whole files, or is
// nil where the host has none.
func (rt *runtime) openWholeAsset() func(context.Context, string) (driver.AssetFile, error) {
	read := rt.readAsset
	if read == nil {
		progress := rt.readAssetProgress
		if progress == nil {
			return nil
		}
		read = func(ctx context.Context, path string) ([]byte, error) { return progress(ctx, path, nil) }
	}
	return func(ctx context.Context, path string) (driver.AssetFile, error) {
		data, err := read(ctx, path)
		if err != nil {
			return nil, err
		}
		return driver.AssetBytes(data), nil
	}
}

// Size returns the file's length in bytes.
func (f *AssetFile) Size() int64 { return f.src.Size() }

// Read implements io.Reader.
func (f *AssetFile) Read(p []byte) (int, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if err := f.ended(); err != nil {
		return 0, err
	}
	if len(p) == 0 {
		return 0, nil
	}
	left := f.src.Size() - f.off
	if left <= 0 {
		return 0, io.EOF
	}
	if i := f.off - f.at; i < 0 || i >= int64(len(f.block)) {
		if len(p) >= driver.AssetBlock {
			n, err := f.fill(p[:min(int64(len(p)), left, assetReadMax)])
			f.off += int64(n)
			return n, err
		}
		if f.block == nil {
			f.block = make([]byte, min(f.src.Size(), driver.AssetBlock))
		}
		n, err := f.fill(f.block[:min(int64(cap(f.block)), left)])
		f.block, f.at = f.block[:n], f.off
		if err != nil {
			return 0, err
		}
	}
	n := copy(p, f.block[f.off-f.at:])
	f.off += int64(n)
	return n, nil
}

// fill reads p from the file's position, which p does not pass the end of. It
// drops an error that came after some bytes: the next read meets it again.
func (f *AssetFile) fill(p []byte) (int, error) {
	n, err := f.src.ReadRange(f.ctx, p, f.off)
	if ended := f.ended(); ended != nil {
		return 0, ended
	}
	if n > 0 {
		return n, nil
	}
	if err == nil || errors.Is(err, io.EOF) {
		err = io.ErrUnexpectedEOF
	}
	return 0, err
}

// ended is why the file can no longer be read, or nil.
func (f *AssetFile) ended() error {
	// Close sets closed before it cancels the context, so closed is read last: a context Close ended then never passes for the caller's.
	err := f.ctx.Err()
	if f.closed.Load() {
		return fs.ErrClosed
	}
	return err
}

// Seek implements io.Seeker. It reads nothing, and may pass the file's end.
func (f *AssetFile) Seek(offset int64, whence int) (int64, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.closed.Load() {
		return 0, fs.ErrClosed
	}
	switch whence {
	case io.SeekStart:
	case io.SeekCurrent:
		offset += f.off
	case io.SeekEnd:
		offset += f.src.Size()
	default:
		return 0, errors.New("core: AssetFile.Seek: invalid whence")
	}
	if offset < 0 {
		return 0, errors.New("core: AssetFile.Seek: negative position")
	}
	f.off = offset
	return offset, nil
}

// Close ends a read in progress and releases the file. Calls after the first
// do nothing.
func (f *AssetFile) Close() error {
	if f.closed.Swap(true) {
		return nil
	}
	f.cancel()
	return f.src.Close()
}
