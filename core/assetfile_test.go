package core

import (
	"context"
	"errors"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	goruntime "runtime"
	"strings"
	"sync"
	"testing"
	"testing/iotest"
	"time"

	"github.com/nsgo-dev/nsgo/internal/driver"
)

// patternAsset is a bundled file of any size whose byte at i is patternByte(i). It counts what is read of it.
type patternAsset struct {
	size   int64
	read   int64
	calls  int
	closed int
	// block, when set, holds each read until its context ends, once it has been told.
	block chan struct{}
}

func patternByte(i int64) byte { return byte(i ^ i>>8 ^ i>>16) }

func (a *patternAsset) Size() int64 { return a.size }

func (a *patternAsset) ReadRange(ctx context.Context, p []byte, off int64) (int, error) {
	a.calls++
	if a.block != nil {
		a.block <- struct{}{}
		<-ctx.Done()
		return 0, ctx.Err()
	}
	n := 0
	for ; n < len(p) && off+int64(n) < a.size; n++ {
		p[n] = patternByte(off + int64(n))
	}
	a.read += int64(n)
	if n < len(p) {
		return n, io.EOF
	}
	return n, nil
}

func (a *patternAsset) Close() error { a.closed++; return nil }

func openPattern(t *testing.T, ctx context.Context, a *patternAsset) *AssetFile {
	t.Helper()
	root := testRoot(RootOptions{OpenAsset: func(context.Context, string) (driver.AssetFile, error) { return a, nil }})
	t.Cleanup(root.Dispose)
	f, err := root.OpenAsset(ctx, "asset:music/level1.ogg")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { f.Close() })
	return f
}

// A range near the end of a large file reads and holds only blocks around it.
func TestAssetFileReadsARangeInBoundedMemory(t *testing.T) {
	a := &patternAsset{size: 64 << 20}
	f := openPattern(t, t.Context(), a)
	if f.Size() != a.size {
		t.Fatalf("Size = %d, want %d", f.Size(), a.size)
	}
	at := a.size - 100_000
	got := make([]byte, 5000)
	var before, after goruntime.MemStats
	goruntime.ReadMemStats(&before)
	if pos, err := f.Seek(-100_000, io.SeekEnd); pos != at || err != nil {
		t.Fatalf("Seek = %d, %v; want %d", pos, err, at)
	}
	if _, err := io.ReadFull(f, got); err != nil {
		t.Fatal(err)
	}
	goruntime.ReadMemStats(&after)
	for i, b := range got {
		if want := patternByte(at + int64(i)); b != want {
			t.Fatalf("byte %d = %d, want %d", at+int64(i), b, want)
		}
	}
	if a.read > driver.AssetBlock {
		t.Errorf("read %d bytes of the file, want at most %d", a.read, driver.AssetBlock)
	}
	if used := after.TotalAlloc - before.TotalAlloc; used > 1<<20 {
		t.Errorf("allocated %d bytes, want under 1 MiB", used)
	}
}

func TestAssetFileReadsAndSeeksAsAFile(t *testing.T) {
	for _, size := range []int64{0, 1, 1000, driver.AssetBlock, 2*driver.AssetBlock + 77} {
		a := &patternAsset{size: size}
		want := make([]byte, size)
		for i := range want {
			want[i] = patternByte(int64(i))
		}
		if err := iotest.TestReader(openPattern(t, t.Context(), a), want); err != nil {
			t.Errorf("size %d: %v", size, err)
		}
	}

	// Small reads in sequence share a block; one larger than a block goes past it.
	a := &patternAsset{size: 4 << 20}
	f := openPattern(t, t.Context(), a)
	for range 1000 {
		if _, err := io.ReadFull(f, make([]byte, 100)); err != nil {
			t.Fatal(err)
		}
	}
	if a.calls != 1 {
		t.Errorf("1000 small reads asked the host %d times, want 1", a.calls)
	}
	if n, err := f.Read(make([]byte, 3<<20)); n == 0 || err != nil {
		t.Fatalf("Read = %d, %v", n, err)
	}
	if _, err := f.Seek(-1, io.SeekStart); err == nil {
		t.Error("a negative position was accepted")
	}
	if _, err := f.Seek(0, 3); err == nil {
		t.Error("an unknown whence was accepted")
	}
	if pos, err := f.Seek(10, io.SeekEnd); pos != a.size+10 || err != nil {
		t.Errorf("Seek past the end = %d, %v", pos, err)
	}
	if n, err := f.Read(make([]byte, 1)); n != 0 || err != io.EOF {
		t.Errorf("Read past the end = %d, %v; want EOF", n, err)
	}
}

func TestAssetFileCancelAndCloseEndARead(t *testing.T) {
	for name, tc := range map[string]struct {
		end  func(cancel context.CancelFunc, f *AssetFile)
		want error
	}{
		"cancel": {func(cancel context.CancelFunc, _ *AssetFile) { cancel() }, context.Canceled},
		"close":  {func(_ context.CancelFunc, f *AssetFile) { f.Close() }, fs.ErrClosed},
	} {
		t.Run(name, func(t *testing.T) {
			ctx, cancel := context.WithCancel(t.Context())
			defer cancel()
			a := &patternAsset{size: 1000, block: make(chan struct{})}
			f := openPattern(t, ctx, a)
			ended := make(chan error, 1)
			go func() {
				_, err := f.Read(make([]byte, 10))
				ended <- err
			}()
			<-a.block
			tc.end(cancel, f)
			select {
			case err := <-ended:
				if !errors.Is(err, tc.want) {
					t.Errorf("the read ended with %v, want %v", err, tc.want)
				}
			case <-time.After(5 * time.Second):
				t.Fatal("the read did not end")
			}
			if _, err := f.Read(make([]byte, 10)); !errors.Is(err, tc.want) {
				t.Errorf("a later read = %v, want %v", err, tc.want)
			}
			if err := errors.Join(f.Close(), f.Close()); err != nil || a.closed != 1 {
				t.Errorf("Close = %v, closed the host's file %d times, want once", err, a.closed)
			}
			if _, err := f.Seek(0, io.SeekStart); !errors.Is(err, fs.ErrClosed) {
				t.Errorf("Seek after Close = %v, want ErrClosed", err)
			}
		})
	}
}

// closingContext closes the file as its error is read, as a Close from another goroutine can.
type closingContext struct {
	context.Context
	close func() error
}

func (c closingContext) Err() error {
	c.close()
	return context.Canceled
}

// A Close that comes while a read looks at its context is still a Close.
func TestAssetFileCloseBeforeTheContextIsRead(t *testing.T) {
	f := &AssetFile{src: driver.AssetBytes(make([]byte, 10)), cancel: func() {}}
	f.ctx = closingContext{t.Context(), f.Close}
	if _, err := f.Read(make([]byte, 10)); !errors.Is(err, fs.ErrClosed) {
		t.Errorf("Read = %v, want ErrClosed", err)
	}
}

// Close races reads of a real file without harm.
func TestAssetFileCloseDuringDiskReads(t *testing.T) {
	if goruntime.GOOS == "js" {
		t.Skip("no local filesystem on js")
	}
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "a.bin"), make([]byte, 8<<20), 0o644); err != nil {
		t.Fatal(err)
	}
	root := testRoot(RootOptions{OpenAsset: func(ctx context.Context, path string) (driver.AssetFile, error) {
		return driver.OpenAssetFile(ctx, dir, path)
	}})
	defer root.Dispose()
	for range 20 {
		f, err := root.OpenAsset(t.Context(), "asset:a.bin")
		if err != nil {
			t.Fatal(err)
		}
		started := make(chan struct{})
		var wg sync.WaitGroup
		wg.Go(func() {
			buf := make([]byte, 1<<20)
			for i := 0; ; i++ {
				if i == 1 {
					close(started)
				}
				if _, err := f.Seek(0, io.SeekStart); err != nil {
					if !errors.Is(err, fs.ErrClosed) {
						t.Errorf("Seek = %v, want ErrClosed", err)
					}
					return
				}
				if _, err := f.Read(buf); err != nil {
					if !errors.Is(err, fs.ErrClosed) {
						t.Errorf("Read = %v, want ErrClosed", err)
					}
					return
				}
			}
		})
		<-started
		if err := f.Close(); err != nil {
			t.Error(err)
		}
		wg.Wait()
	}
}

// OpenAsset finds, misses and refuses exactly the files ReadAsset does, whatever Access the scope holds.
func TestOpenAssetAnswersAsReadAsset(t *testing.T) {
	if goruntime.GOOS == "js" {
		t.Skip("no local filesystem on js")
	}
	base := t.TempDir()
	res := filepath.Join(base, "resources")
	for name, text := range map[string]string{
		"resources/ok.txt":           "ok",
		"resources/sub/a b.txt":      "spaced",
		"resources/empty.bin":        "",
		"resources/credentials.json": "{}",
		"resources/.env":             "KEY=1",
		"secret":                     "outside",
		"outside/secret":             "outside",
	} {
		file := filepath.Join(base, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(file), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(file, []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	uris := []string{
		"asset:ok.txt", "ASSET:/ok.txt?v=1#x", "asset:sub/a%20b.txt", "asset:empty.bin",
		"asset:credentials.json", "asset:.env", "asset:missing", "asset:sub", "asset:ok.txt/x",
		"", "asset:", "asset:/", "ok.txt", "file:/ok.txt", "asset://host/ok.txt", "asset:///ok.txt",
		"asset:../secret", "asset:/../../secret", "asset:sub/../../secret", "asset:/sub/%2e%2e/%2e%2e/secret",
		`asset:..\secret`, "asset:C:%5Csecret", "asset:ok%00.txt",
	}
	if os.Symlink("ok.txt", filepath.Join(res, "inside.txt")) == nil {
		if err := errors.Join(os.Symlink(filepath.Join(base, "outside", "secret"), filepath.Join(res, "escape.txt")),
			os.Symlink(filepath.Join(base, "outside"), filepath.Join(res, "escape")),
			os.Symlink("../secret", filepath.Join(res, "up.txt"))); err != nil {
			t.Fatal(err)
		}
		uris = append(uris, "asset:inside.txt", "asset:escape.txt", "asset:escape/secret", "asset:up.txt")
	}

	posts := make(chan func(), 1)
	readAsset := func(ctx context.Context, path string) ([]byte, error) { return driver.ReadAssetFile(ctx, res, path) }
	for name, opts := range map[string]RootOptions{
		"ranged": {ReadAsset: readAsset, OpenAsset: func(ctx context.Context, path string) (driver.AssetFile, error) {
			return driver.OpenAssetFile(ctx, res, path)
		}},
		"whole": {ReadAsset: readAsset},
		"progress alone": {ReadAssetProgress: func(ctx context.Context, path string, progress func(loaded, total int64)) ([]byte, error) {
			return driver.ReadAssetFileProgress(ctx, res, path, progress)
		}},
		"unavailable": {},
	} {
		t.Run(name, func(t *testing.T) {
			opts.Post = func(fn func()) { posts <- fn }
			root := testRoot(opts)
			defer root.Dispose()
			confined := root.Child()
			confined.Run(func() { confined.ProvideAccess(allows(func(AccessRequest) bool { return false })) })
			for _, cx := range []*Scope{root, confined} {
				for _, uri := range uris {
					var want string
					var wantErr error
					cx.ReadAsset(uri, func(data []byte, err error) { want, wantErr = string(data), err })
					(<-posts)()

					var got []byte
					f, err := cx.OpenAsset(t.Context(), uri)
					if err == nil {
						if got, err = io.ReadAll(f); err != nil || f.Size() != int64(len(got)) {
							t.Errorf("%q: read %d of %d bytes, %v", uri, len(got), f.Size(), err)
						}
						f.Close()
					}
					if string(got) != want || errText(err) != errText(wantErr) {
						t.Errorf("%q: OpenAsset = %q, %v; ReadAsset = %q, %v", uri, got, err, want, wantErr)
					}
					for _, target := range []error{ErrAssetNotFound, ErrAssetsUnavailable} {
						if errors.Is(err, target) != errors.Is(wantErr, target) {
							t.Errorf("%q: OpenAsset = %v, ReadAsset = %v", uri, err, wantErr)
						}
					}
					if strings.Contains(string(got), "outside") {
						t.Errorf("%q read a file outside the resources", uri)
					}
				}
			}
			ctx, cancel := context.WithCancel(t.Context())
			cancel()
			if _, err := root.OpenAsset(ctx, "asset:ok.txt"); name != "unavailable" && !errors.Is(err, context.Canceled) {
				t.Errorf("OpenAsset with an ended context = %v", err)
			}
		})
	}
}

func errText(err error) string {
	if err == nil {
		return ""
	}
	return err.Error()
}
