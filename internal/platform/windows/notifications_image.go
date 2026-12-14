package windows

import (
	"context"
	"encoding/hex"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/nsgo-dev/nsgo/internal/driver"
	"github.com/nsgo-dev/nsgo/internal/platform/imagedecode"
	"github.com/nsgo-dev/nsgo/internal/platform/imageload"
)

const toastImageMaxFiles = 64

// toastImageFileURI formats a local file path (Windows drive, UNC, or POSIX in tests) as a file:// URI suitable for Windows Toast XML <image src="..."/>.
func toastImageFileURI(path string) string {
	if path == "" {
		return ""
	}
	slashed := strings.ReplaceAll(path, `\`, "/")
	if rest, ok := strings.CutPrefix(slashed, "//"); ok {
		host, p, _ := strings.Cut(rest, "/")
		if host == "" {
			return ""
		}
		u := url.URL{Scheme: "file", Host: host, Path: "/" + p}
		return u.String()
	}
	if !strings.HasPrefix(slashed, "/") {
		slashed = "/" + slashed
	}
	u := url.URL{Scheme: "file", Path: slashed}
	return u.String()
}

// toastXMLImageURI returns the file:// URI carried by a staged notification image, or "" when src has none.
func toastXMLImageURI(src driver.ImageSource) string {
	if strings.HasPrefix(src.URI, "file://") {
		return src.URI
	}
	return ""
}

// stagedToastImage is src staged in dir for a toast, as its file:// URI, or empty when src is or cannot be staged.
func stagedToastImage(ctx context.Context, dir string, src driver.ImageSource) driver.ImageSource {
	if src.Empty() {
		return driver.ImageSource{}
	}
	staged := stageToastImage(ctx, dir, src)
	if staged == "" {
		return driver.ImageSource{}
	}
	return driver.ImageSource{URI: toastImageFileURI(staged)}
}

// stageToastImage loads src into a PNG, JPEG or GIF file inside dir, content-addressed so repeated notifications reuse the same file and bounded to toastImageMaxFiles entries.
func stageToastImage(ctx context.Context, dir string, src driver.ImageSource) string {
	data, ext := imagedecode.NotificationEncoded(src, func(s driver.ImageSource) ([]byte, error) {
		return imageload.Load(ctx, s, nil)
	}, false)
	if len(data) == 0 || ext == "" {
		return ""
	}
	if dir == "" {
		dir = filepath.Join(os.TempDir(), "nsgo-notifications")
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return ""
	}
	sum := driver.Sum256(data)
	dst := filepath.Join(dir, hex.EncodeToString(sum[:12])+ext)
	if info, err := os.Stat(dst); err == nil && !info.IsDir() && info.Size() == int64(len(data)) {
		now := time.Now()
		_ = os.Chtimes(dst, now, now)
		return dst
	}
	tmp, err := os.CreateTemp(dir, "notif-*.tmp")
	if err != nil {
		return ""
	}
	tmpPath := tmp.Name()
	if _, err := tmp.Write(data); err != nil {
		_ = tmp.Close()
		_ = os.Remove(tmpPath)
		return ""
	}
	if err := tmp.Close(); err != nil {
		_ = os.Remove(tmpPath)
		return ""
	}
	if err := os.Rename(tmpPath, dst); err != nil {
		// Another goroutine may have staged the same content-addressed file on Windows where Rename does not overwrite.
		_ = os.Remove(tmpPath)
		if info, serr := os.Stat(dst); serr != nil || info.IsDir() || info.Size() != int64(len(data)) {
			return ""
		}
	}
	pruneToastImages(dir, toastImageMaxFiles)
	return dst
}

func pruneToastImages(dir string, keep int) {
	entries, err := os.ReadDir(dir)
	if err != nil || len(entries) <= keep {
		return
	}
	type item struct {
		path string
		mod  time.Time
	}
	var files []item
	for _, e := range entries {
		if e.IsDir() || strings.HasSuffix(e.Name(), ".tmp") {
			continue
		}
		if info, err := e.Info(); err == nil {
			files = append(files, item{path: filepath.Join(dir, e.Name()), mod: info.ModTime()})
		}
	}
	if len(files) <= keep {
		return
	}
	slices.SortFunc(files, func(a, b item) int { return a.mod.Compare(b.mod) })
	for _, f := range files[:len(files)-keep] {
		_ = os.Remove(f.path)
	}
}
