package imageload

import (
	"bytes"
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"runtime/debug"
	"strings"
	"testing"
	"time"

	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/internal/driver"
	"github.com/nsgo-dev/nsgo/internal/exif/exiftest"
)

func TestResolveLocalFileAndNoLRURetention(t *testing.T) {
	if runtime.GOOS == "js" {
		t.Skip("no local filesystem on js")
	}
	isolatedCache(t)

	dir := t.TempDir()
	resDir := filepath.Join(dir, "resources")
	outsideDir := filepath.Join(dir, "outside")
	if err := os.MkdirAll(resDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(outsideDir, 0o755); err != nil {
		t.Fatal(err)
	}
	filePath := filepath.Join(dir, "pic.png")
	payload := []byte("\x89PNG\r\n\x1a\nhello-local-file")
	if err := os.WriteFile(filePath, payload, 0o644); err != nil {
		t.Fatal(err)
	}
	assetPath := filepath.Join(resDir, "icon.png")
	if err := os.WriteFile(assetPath, []byte("asset-v1"), 0o644); err != nil {
		t.Fatal(err)
	}
	secretPath := filepath.Join(outsideDir, "secret.png")
	if err := os.WriteFile(secretPath, []byte("secret"), 0o644); err != nil {
		t.Fatal(err)
	}

	savedRoot := ResourceRoot
	ResourceRoot = resDir
	t.Cleanup(func() { ResourceRoot = savedRoot })

	win := runtime.GOOS == "windows"
	fileURI := driver.CanonicalFileURL(filePath, win)

	// 1. Non-local sources return ok=false, err=nil.
	for _, src := range []driver.ImageSource{
		{Data: []byte("inline")},
		core.Src("https://example.invalid/a.png"),
		core.Src("http://example.invalid/a.png"),
		core.Src("data:image/png;base64,aGk="),
	} {
		if _, ok, err := ResolveLocalFile(context.Background(), src); ok || err != nil {
			t.Fatalf("ResolveLocalFile(%+v) = ok=%v err=%v, want false, nil", src, ok, err)
		}
	}

	// 2. file:// URL and bare path resolve to LocalFile with matching metadata.
	info, err := os.Stat(filePath)
	if err != nil {
		t.Fatal(err)
	}
	for _, uri := range []string{fileURI, filePath} {
		lf, ok, err := ResolveLocalFile(context.Background(), core.Src(uri))
		if err != nil || !ok {
			t.Fatalf("ResolveLocalFile(%q) = %+v, %v, %v; want ok", uri, lf, ok, err)
		}
		if lf.Size != info.Size() || lf.ModTime != info.ModTime().UnixNano() {
			t.Fatalf("ResolveLocalFile(%q) meta = (%d, %d), want (%d, %d)", uri, lf.Size, lf.ModTime, info.Size(), info.ModTime().UnixNano())
		}
		var hdr [8]byte
		head, err := lf.PeekHeader(hdr[:])
		if err != nil || !bytes.Equal(head, payload[:8]) {
			t.Fatalf("PeekHeader = %q, %v; want %q", head, err, payload[:8])
		}
		got, err := lf.Read(context.Background(), nil)
		if err != nil || !bytes.Equal(got, payload) {
			t.Fatalf("Read = %q, %v; want %q", got, err, payload)
		}
	}

	// 3. On-disk asset: resolves outside Android and stays confined to ResourceRoot.
	if runtime.GOOS != "android" {
		lf, ok, err := ResolveLocalFile(context.Background(), core.Src("asset:/icon.png"))
		if err != nil || !ok {
			t.Fatalf("ResolveLocalFile(asset:/icon.png) = %+v, %v, %v; want ok", lf, ok, err)
		}
		got, err := lf.Read(context.Background(), nil)
		if err != nil || string(got) != "asset-v1" {
			t.Fatalf("asset Read = %q, %v; want asset-v1", got, err)
		}
		if _, ok, err := ResolveLocalFile(context.Background(), core.Src("asset:../outside/secret.png")); err == nil || ok {
			t.Fatalf("escaping asset resolved: ok=%v err=%v", ok, err)
		}
		escapeLink := filepath.Join(resDir, "escape.png")
		if err := os.Symlink(secretPath, escapeLink); err == nil {
			if _, ok, err := ResolveLocalFile(context.Background(), core.Src("asset:escape.png")); err == nil || ok {
				t.Fatalf("symlink-escaping asset resolved: ok=%v err=%v", ok, err)
			}
		}
	}

	// 4. Directories and missing files return errors.
	if _, ok, err := ResolveLocalFile(context.Background(), core.Src(driver.CanonicalFileURL(dir, win))); err == nil || ok {
		t.Fatalf("directory resolved: ok=%v err=%v", ok, err)
	}
	if _, ok, err := ResolveLocalFile(context.Background(), core.Src(driver.CanonicalFileURL(filepath.Join(dir, "missing.png"), win))); err == nil || ok {
		t.Fatalf("missing file resolved: ok=%v err=%v", ok, err)
	}

	// 5. ImageSourceCheck is enforced, including symlink-swap TOCTOU protection.
	realDir, err := filepath.EvalSymlinks(dir)
	if err != nil {
		t.Fatal(err)
	}
	realOutside, err := filepath.EvalSymlinks(outsideDir)
	if err != nil {
		t.Fatal(err)
	}
	check := func(raw string) error {
		p, err := driver.ResolveLocalMediaPath(raw, win)
		if err != nil {
			return core.AccessDenied(core.AccessFS, raw)
		}
		if strings.HasPrefix(p, realOutside) {
			return core.AccessDenied(core.AccessFS, raw)
		}
		if !strings.HasPrefix(p, realDir) {
			return core.AccessDenied(core.AccessFS, raw)
		}
		return nil
	}
	checkedSrc := core.Src(fileURI)
	driver.SetImageSourceCheck(&checkedSrc, check)
	if _, ok, err := ResolveLocalFile(context.Background(), checkedSrc); err != nil || !ok {
		t.Fatalf("allowed checked local file failed: ok=%v err=%v", ok, err)
	}
	deniedSrc := core.Src(driver.CanonicalFileURL(secretPath, win))
	driver.SetImageSourceCheck(&deniedSrc, check)
	if _, ok, err := ResolveLocalFile(context.Background(), deniedSrc); err == nil || ok || core.ErrorCode(err) != core.CodeAccessDenied {
		t.Fatalf("denied checked local file = ok=%v err=%v, want ERR_ACCESS_DENIED", ok, err)
	}

	// 6. Local Load does not retain bytes in imageload's LRU cache and observes overwrites.
	if got, err := Load(context.Background(), core.Src(fileURI), nil); err != nil || !bytes.Equal(got, payload) {
		t.Fatalf("Load(file) = %q, %v", got, err)
	}
	if CacheSize() != 0 {
		t.Fatalf("CacheSize after local file Load = %d, want 0", CacheSize())
	}
	payload2 := []byte("\x89PNG\r\n\x1a\nupdated-on-disk")
	if err := os.WriteFile(filePath, payload2, 0o644); err != nil {
		t.Fatal(err)
	}
	future := time.Now().Add(2 * time.Second)
	_ = os.Chtimes(filePath, future, future)
	if got, err := Load(context.Background(), core.Src(fileURI), nil); err != nil || !bytes.Equal(got, payload2) {
		t.Fatalf("Load(overwritten file) = %q, %v; want %q", got, err, payload2)
	}
	if CacheSize() != 0 {
		t.Fatalf("CacheSize after second local file Load = %d, want 0", CacheSize())
	}
}

func TestInfoWithFileAndFallback(t *testing.T) {
	if runtime.GOOS == "js" {
		t.Skip("no local filesystem on js")
	}
	isolatedCache(t)

	dir := t.TempDir()
	win := runtime.GOOS == "windows"
	rasterPath := filepath.Join(dir, "a.png")
	if err := os.WriteFile(rasterPath, []byte("raster-bytes"), 0o644); err != nil {
		t.Fatal(err)
	}
	svgPath := filepath.Join(dir, "b.svg")
	if err := os.WriteFile(svgPath, []byte("<svg width=\"24\" height=\"12\"/>"), 0o644); err != nil {
		t.Fatal(err)
	}

	var fileCalls, dataCalls int
	fileSize := func(lf LocalFile) (driver.Size, error) {
		fileCalls++
		if strings.HasSuffix(lf.Path, ".svg") {
			return driver.Size{}, ErrFallback
		}
		return driver.Size{Width: 100, Height: 50}, nil
	}
	dataSize := func(data []byte) (driver.Size, error) {
		dataCalls++
		return driver.Size{Width: driver.Points(len(data)), Height: 12}, nil
	}

	// Local raster uses fileSize directly without touching dataSize or LRU.
	itRaster := &driver.MountItem{Kind: driver.ItemImageInfo, Count: 1, Payload: &driver.ImageConfig{Source: core.Src(driver.CanonicalFileURL(rasterPath, win))}}
	ev := InfoWithFile(itRaster, fileSize, dataSize)
	if ev.Text != "" || ev.Size != (driver.Size{Width: 100, Height: 50}) || fileCalls != 1 || dataCalls != 0 {
		t.Fatalf("raster InfoWithFile = %+v (fileCalls=%d dataCalls=%d)", ev, fileCalls, dataCalls)
	}
	if CacheSize() != 0 {
		t.Fatalf("CacheSize after raster InfoWithFile = %d, want 0", CacheSize())
	}

	// Local SVG returns ErrFallback and falls back to dataSize without polluting LRU.
	itSVG := &driver.MountItem{Kind: driver.ItemImageInfo, Count: 2, Payload: &driver.ImageConfig{Source: core.Src(driver.CanonicalFileURL(svgPath, win))}}
	ev = InfoWithFile(itSVG, fileSize, dataSize)
	if ev.Text != "" || ev.Size.Height != 12 || fileCalls != 2 || dataCalls != 1 {
		t.Fatalf("svg InfoWithFile = %+v (fileCalls=%d dataCalls=%d)", ev, fileCalls, dataCalls)
	}
	if CacheSize() != 0 {
		t.Fatalf("CacheSize after svg fallback InfoWithFile = %d, want 0", CacheSize())
	}

	// HTTP source still uses Load + dataSize and caches in LRU.
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte("http-img"))
	}))
	defer srv.Close()
	itHTTP := &driver.MountItem{Kind: driver.ItemImageInfo, Count: 3, Payload: &driver.ImageConfig{Source: core.Src(srv.URL + "/x.png")}}
	ev = InfoWithFile(itHTTP, fileSize, dataSize)
	if ev.Text != "" || ev.Size.Width != 8 || fileCalls != 2 || dataCalls != 2 {
		t.Fatalf("http InfoWithFile = %+v (fileCalls=%d dataCalls=%d)", ev, fileCalls, dataCalls)
	}
	if CacheSize() != 8 {
		t.Fatalf("CacheSize after http InfoWithFile = %d, want 8", CacheSize())
	}
}

// TestLocalFileMetadataPastTheHeadIsClosed: reading EXIF that lies past the
// header in memory opens the file, and must not leave it open.
func TestLocalFileMetadataPastTheHeadIsClosed(t *testing.T) {
	if runtime.GOOS != "linux" && runtime.GOOS != "windows" {
		t.Skip("needs /proc/self/fd, or Windows' refusal to remove an open file")
	}
	defer debug.SetGCPercent(debug.SetGCPercent(-1)) // the collector would close it too
	for name, read := range map[string]func(LocalFile, []byte) bool{
		"orientation": func(lf LocalFile, head []byte) bool { return lf.Orientation(head) == 6 },
		"prefix":      LocalFile.PrefixedWebP,
	} {
		t.Run(name, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "photo.webp")
			data := exiftest.Encode(exiftest.PrefixedWebP, 6)
			if err := os.WriteFile(path, data, 0o644); err != nil {
				t.Fatal(err)
			}
			if !read(LocalFile{Path: path}, data[:30]) {
				t.Fatal("the metadata past the head was not read")
			}
			if fds, err := os.ReadDir("/proc/self/fd"); err == nil {
				for _, fd := range fds {
					if to, _ := os.Readlink("/proc/self/fd/" + fd.Name()); to == path {
						t.Fatalf("%s is still open", path)
					}
				}
			}
			if err := os.Remove(path); err != nil {
				t.Fatal(err)
			}
		})
	}
}
