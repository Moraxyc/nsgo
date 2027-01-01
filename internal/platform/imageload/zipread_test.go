package imageload

import (
	"archive/zip"
	"bytes"
	"context"
	"errors"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"testing"
)

func TestOpenZipIndexAndEntry(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "test.apk")
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	zw.SetComment("apk-comment")

	// Stored entry
	h1 := &zip.FileHeader{Name: "assets/plain.txt", Method: zip.Store}
	w1, err := zw.CreateHeader(h1)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := w1.Write([]byte("hello stored")); err != nil {
		t.Fatal(err)
	}

	// Deflated entry
	h2 := &zip.FileHeader{Name: "assets/nsgo_asset_packs/pack1/data.bin", Method: zip.Deflate}
	w2, err := zw.CreateHeader(h2)
	if err != nil {
		t.Fatal(err)
	}
	big := bytes.Repeat([]byte("nsgo-deflate-payload-0123456789\n"), 200)
	if _, err := w2.Write(big); err != nil {
		t.Fatal(err)
	}
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, buf.Bytes(), 0o600); err != nil {
		t.Fatal(err)
	}

	idx, err := OpenZipIndex(path)
	if err != nil {
		t.Fatalf("OpenZipIndex: %v", err)
	}
	defer idx.Close()

	rc, err := idx.Open("assets/plain.txt")
	if err != nil {
		t.Fatalf("Open stored: %v", err)
	}
	got1, err := io.ReadAll(rc)
	rc.Close()
	if err != nil || string(got1) != "hello stored" {
		t.Fatalf("stored = %q, %v", got1, err)
	}

	rc2, err := OpenZipEntry(path, "assets/nsgo_asset_packs/pack1/data.bin")
	if err != nil {
		t.Fatalf("OpenZipEntry deflate: %v", err)
	}
	got2, err := io.ReadAll(rc2)
	rc2.Close()
	if err != nil || !bytes.Equal(got2, big) {
		t.Fatalf("deflate mismatch: len=%d err=%v", len(got2), err)
	}

	if _, err := idx.Open("assets/missing.txt"); !errors.Is(err, fs.ErrNotExist) {
		t.Fatalf("missing entry err = %v, want fs.ErrNotExist", err)
	}
}

// Ranges near the end of stored and compressed entries come back without the entry being held.
func TestZipOpenRanges(t *testing.T) {
	const size = 8<<20 + 5
	want := make([]byte, size)
	for i := range want {
		want[i] = byte(i ^ i>>8 ^ i>>16)
	}
	path := filepath.Join(t.TempDir(), "test.apk")
	out, err := os.Create(path)
	if err != nil {
		t.Fatal(err)
	}
	zw := zip.NewWriter(out)
	for name, method := range map[string]uint16{"assets/a.wav": zip.Store, "assets/a.bin": zip.Deflate} {
		w, err := zw.CreateHeader(&zip.FileHeader{Name: name, Method: method})
		if err != nil {
			t.Fatal(err)
		}
		if _, err := w.Write(want); err != nil {
			t.Fatal(err)
		}
	}
	if err := errors.Join(zw.Close(), out.Close()); err != nil {
		t.Fatal(err)
	}
	idx, err := OpenZipIndex(path)
	if err != nil {
		t.Fatal(err)
	}
	defer idx.Close()
	if _, err := idx.OpenRanges("assets/none"); !errors.Is(err, fs.ErrNotExist) {
		t.Errorf("a missing entry = %v, want fs.ErrNotExist", err)
	}
	for _, name := range []string{"assets/a.wav", "assets/a.bin"} {
		t.Run(name, func(t *testing.T) {
			f, err := idx.OpenRanges(name)
			if err != nil {
				t.Fatal(err)
			}
			defer f.Close()
			if f.Size() != size {
				t.Fatalf("Size = %d, want %d", f.Size(), size)
			}
			var before, after runtime.MemStats
			runtime.ReadMemStats(&before)
			got := make([]byte, 1000)
			for _, off := range []int64{size - 5000, size - 1000, 300, 0, 1300, size / 2} {
				if n, err := f.ReadRange(t.Context(), got, off); n != len(got) || err != nil || !bytes.Equal(got, want[off:off+1000]) {
					t.Fatalf("ReadRange at %d = %d, %v", off, n, err)
				}
			}
			runtime.ReadMemStats(&after)
			if used := after.TotalAlloc - before.TotalAlloc; used > 1<<20 {
				t.Errorf("allocated %d bytes, want under 1 MiB", used)
			}
			ctx, cancel := context.WithCancel(t.Context())
			cancel()
			if _, err := f.ReadRange(ctx, got, size-1000); !errors.Is(err, context.Canceled) {
				t.Errorf("ReadRange with an ended context = %v", err)
			}
		})
	}
}
