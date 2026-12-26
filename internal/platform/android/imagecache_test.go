package android

import (
	"image"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/nsgo-dev/nsgo/internal/driver"
	"github.com/nsgo-dev/nsgo/internal/testhost"
)

func TestImageCacheKey(t *testing.T) {
	if got := imageCacheKey(driver.ImageSource{}); got != "" {
		t.Fatalf("empty source key = %q, want empty", got)
	}
	if got := imageCacheKey(driver.ImageSource{Pixels: image.NewRGBA(image.Rect(0, 0, 2, 2))}); got != "" {
		t.Fatalf("Pixels source key = %q, want empty", got)
	}
	checked := driver.ImageSource{URI: "https://example.com/a.png"}
	driver.SetImageSourceCheck(&checked, func(string) error { return nil })
	if got := imageCacheKey(checked); got != "" {
		t.Fatalf("checked source key = %q, want empty", got)
	}

	k1 := imageCacheKey(driver.ImageSource{Data: []byte("avatar-bytes")})
	k2 := imageCacheKey(driver.ImageSource{Data: []byte("avatar-bytes")})
	k3 := imageCacheKey(driver.ImageSource{Data: []byte("avatar-other")})
	if k1 == "" || k1 != k2 || k1 == k3 {
		t.Fatalf("data keys: k1=%q k2=%q k3=%q", k1, k2, k3)
	}

	u1 := imageCacheKey(driver.ImageSource{URI: "https://example.com/a.png", Headers: map[string]string{"Authorization": "Bearer a"}})
	u2 := imageCacheKey(driver.ImageSource{URI: "https://example.com/a.png", Headers: map[string]string{"Authorization": "Bearer b"}})
	if u1 == "" || u2 == "" || u1 == u2 {
		t.Fatalf("http header keys should differ: u1=%q u2=%q", u1, u2)
	}

	dir := t.TempDir()
	p := filepath.Join(dir, "pic.png")
	if err := os.WriteFile(p, []byte("v1"), 0o644); err != nil {
		t.Fatal(err)
	}
	f1 := imageCacheKey(driver.ImageSource{URI: p})
	if f1 == "" {
		t.Fatal("local file key should be non-empty")
	}
	next := time.Now().Add(2 * time.Second)
	if err := os.Chtimes(p, next, next); err != nil {
		t.Fatal(err)
	}
	f2 := imageCacheKey(driver.ImageSource{URI: p})
	if f2 == "" || f2 == f1 {
		t.Fatalf("local file key should change with mtime: f1=%q f2=%q", f1, f2)
	}
}

func TestImageCacheJVM(t *testing.T) {
	testhost.RequireSource(t)
	src, err := os.ReadFile(filepath.Join("java", "dev", "oneo", "nsgo", "ImageCache.java"))
	if err != nil {
		t.Fatal(err)
	}
	// Strip the android.graphics.Bitmap import so the JVM stub compiles directly.
	body := strings.Replace(string(src), "import android.graphics.Bitmap;\n", "", 1)
	body = strings.Replace(body, "package dev.oneo.nsgo;\n", "", 1)

	runJava(t, "ImageCacheCheck", `package dev.oneo.nsgo;
`+body+`
class Bitmap {
    final int w, h, bytes;
    boolean recycled;
    Bitmap(int w, int h, int bytes) { this.w = w; this.h = h; this.bytes = bytes; }
    int getWidth() { return w; }
    int getHeight() { return h; }
    int getAllocationByteCount() { return bytes; }
    boolean isRecycled() { return recycled; }
}
class ImageCacheCheck {
    static void check(boolean cond, String msg) {
        if (!cond) throw new AssertionError(msg);
    }
    public static void main(String[] args) {
        ImageCache.clear();
        ImageCache.setLimit(1000);

        String k1 = ImageCache.key("d:10:abc", false, false);
        String k2 = ImageCache.key("d:10:def", false, false);
        String k3 = ImageCache.key("d:10:ghi", false, false);
        check(ImageCache.key("", false, false) == null, "empty key must be null");

        Bitmap b1 = new Bitmap(100, 100, 400);
        Bitmap b2 = new Bitmap(200, 200, 400);
        Bitmap b3 = new Bitmap(300, 300, 400);
        ImageCache.put(k1, new ImageCache.Entry(b1, 100, 100, 1, false));
        ImageCache.put(k2, new ImageCache.Entry(b2, 200, 200, 1, false));
        // Touch k1 so k2 becomes LRU.
        check(ImageCache.get(k1, 0, 0, false) != null, "full-res entry hits with unknown size");
        // Adding k3 exceeds 1000 bytes -> evicts k2 (LRU), keeps k1 and k3.
        ImageCache.put(k3, new ImageCache.Entry(b3, 300, 300, 1, false));
        check(ImageCache.get(k2, 200, 200, false) == null, "k2 should be evicted as LRU");
        check(ImageCache.get(k1, 100, 100, false) != null, "k1 should stay");
        check(ImageCache.get(k3, 300, 300, false) != null, "k3 should stay");
        // Evicted bitmap must not be recycled.
        check(!b2.recycled, "evicted bitmap must not be recycled");

        // Downsampled entry (sample=2) satisfies small view, misses large view and unknown size.
        String ks = ImageCache.key("d:10:sampled", false, false);
        ImageCache.setLimit(4000);
        Bitmap half = new Bitmap(500, 500, 400);
        ImageCache.put(ks, new ImageCache.Entry(half, 1000, 1000, 2, false));
        check(ImageCache.get(ks, 400, 400, false) != null, "sample=2 hits 400x400");
        check(ImageCache.get(ks, 800, 800, false) == null, "sample=2 misses 800x800");
        check(ImageCache.get(ks, 0, 0, false) == null, "sample=2 misses unknown size");

        // Replacing with full-res upgrades entry; smaller decode afterwards does not downgrade it.
        Bitmap full = new Bitmap(1000, 1000, 800);
        ImageCache.put(ks, new ImageCache.Entry(full, 1000, 1000, 1, false));
        check(ImageCache.get(ks, 800, 800, false).bitmap == full, "full-res replaces sampled");
        ImageCache.put(ks, new ImageCache.Entry(half, 1000, 1000, 2, false));
        check(ImageCache.get(ks, 800, 800, false).bitmap == full, "sampled must not overwrite full-res");

        // setLimit(0) clears all entries and disables caching.
        ImageCache.setLimit(0);
        check(ImageCache.get(ks, 400, 400, false) == null, "setLimit(0) must evict");
        ImageCache.put(ks, new ImageCache.Entry(full, 1000, 1000, 1, false));
        check(ImageCache.get(ks, 400, 400, false) == null, "limit=0 must not cache");

        System.out.println("ok");
    }
}`)
}
