//go:build android || nsgoandroidhost

package android

import (
	"bufio"
	"io"
	"os"
	"path/filepath"
	"testing"

	"github.com/nsgo-dev/nsgo/internal/driver"
)

func TestImageCacheWireEncodingAndLimit(t *testing.T) {
	cfg := driver.ImageConfig{Source: driver.ImageSource{Data: []byte("hello-img")}}
	batch := &driver.MountBatch{
		Root:  1,
		Items: []driver.MountItem{driver.NewImageItem(1, &cfg)},
	}

	var legacy, modern writer
	encodeBatchWithImageCache(&legacy, batch, false, false, false, false, false, false, false, false, false, false, false, false, false, false, false, false, false, false, false, false, false, false, nil, "", []uint32{1}, nil, nil, nil)
	encodeBatchWithImageCache(&modern, batch, false, false, false, false, false, false, false, false, false, false, false, false, false, false, false, false, false, false, false, false, false, true, nil, "", []uint32{1}, nil, nil, nil)

	wantKey := imageCacheKey(cfg.Source)
	if wantKey == "" {
		t.Fatal("expected non-empty cache key for Data source")
	}
	if len(modern.buf) <= len(legacy.buf) {
		t.Fatalf("modern ITEM_IMAGE (%d bytes) should be longer than legacy (%d bytes)", len(modern.buf), len(legacy.buf))
	}
	tail := reader{buf: modern.buf[len(legacy.buf):]}
	if got := tail.str(); got != wantKey {
		t.Fatalf("trailing cache key = %q, want %q", got, wantKey)
	}
	if len(tail.buf) != 0 {
		t.Fatalf("unexpected trailing bytes: %d", len(tail.buf))
	}

	// Verify ItemImageCacheLimit emits extImageCacheLimit when featImageCache is negotiated.
	pipe, err := os.Create(filepath.Join(t.TempDir(), "pipe"))
	if err != nil {
		t.Fatal(err)
	}
	defer pipe.Close()

	s := &surface{
		out:     pipe,
		started: make(chan struct{}),
		main:    treeView{defaultsSent: true, images: map[driver.NodeID]*imageView{}},
	}
	s.extendedMessages.Store(true)
	s.protocolFeatures.Store(featExtendedMessages | featImageCache)
	close(s.started)
	s.EnableImages()

	const wantLimit int64 = 16 * 1024 * 1024
	if err := s.mount(&s.main, &driver.MountBatch{
		Root:  1,
		Items: []driver.MountItem{{Kind: driver.ItemImageCacheLimit, Bytes: wantLimit}},
	}); err != nil {
		t.Fatalf("mount: %v", err)
	}

	if _, err := pipe.Seek(0, io.SeekStart); err != nil {
		t.Fatal(err)
	}
	wire := bufio.NewReader(pipe)
	var sawLimit bool
	for {
		kind, payload, err := readMessage(wire)
		if err == io.EOF {
			break
		}
		if err != nil {
			t.Fatalf("readMessage: %v", err)
		}
		if kind == msgExtended && len(payload) > 0 && payload[0] == extImageCacheLimit {
			r := reader{buf: payload[1:]}
			if got := int64(r.u64()); got != wantLimit {
				t.Fatalf("extImageCacheLimit = %d, want %d", got, wantLimit)
			}
			sawLimit = true
		}
	}
	if !sawLimit {
		t.Fatal("expected extImageCacheLimit message when featImageCache is negotiated")
	}
}
