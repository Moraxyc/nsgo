package driver

import (
	"bytes"
	"context"
	"io"
	"os"
)

// AssetBlock is how much of a bundled file core.AssetFile reads at a time for smaller reads, so that a host that answers each range with a round trip, as the web does, is asked seldom.
const AssetBlock = 128 << 10

// AssetFile is an open bundled file a host reads by ranges, for core.Scope.OpenAsset. Core makes one ReadRange call at a time, but may call Close during it, having cancelled its context. It is an alias of an unnamed interface, as core.RootOptions, which is public, names it.
type AssetFile = interface {
	// Size is the file's length in bytes.
	Size() int64
	// ReadRange fills p from off, which is within the file. It reads fewer bytes than p holds only with an error, io.EOF at the file's end. Cancelling ctx ends it.
	ReadRange(ctx context.Context, p []byte, off int64) (int, error)
	Close() error
}

// OpenAssetFile opens a regular resource file for ranged reads without following symlinks outside root, as ReadAssetFile does.
func OpenAssetFile(ctx context.Context, root, name string) (AssetFile, error) {
	f, size, err := openAssetFile(ctx, root, name)
	if err != nil {
		return nil, err
	}
	return &diskAsset{File: f, size: size}, nil
}

type diskAsset struct {
	*os.File
	size int64
}

func (f *diskAsset) Size() int64 { return f.size }

func (f *diskAsset) ReadRange(ctx context.Context, p []byte, off int64) (int, error) {
	return readRange(ctx, f.File, p, off)
}

// readRange reads p from r in chunks, looking at ctx between them, as a file read cannot be interrupted.
func readRange(ctx context.Context, r io.ReaderAt, p []byte, off int64) (int, error) {
	n := 0
	for n < len(p) {
		if err := ctx.Err(); err != nil {
			return n, err
		}
		m, err := r.ReadAt(p[n:min(n+assetReadChunk, len(p))], off+int64(n))
		n += m
		if err != nil {
			return n, err
		}
	}
	return n, nil
}

// AssetBytes serves a bundled file whose bytes are already in memory, for a host that cannot read a range.
func AssetBytes(data []byte) AssetFile { return assetBytes{bytes.NewReader(data)} }

type assetBytes struct{ r *bytes.Reader }

func (b assetBytes) Size() int64 { return b.r.Size() }

func (b assetBytes) ReadRange(ctx context.Context, p []byte, off int64) (int, error) {
	return readRange(ctx, b.r, p, off)
}

func (b assetBytes) Close() error { return nil }
