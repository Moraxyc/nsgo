//go:build linux && !android

package library

import (
	"embed"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"testing"

	"github.com/nsgo-dev/nsgo/internal/prebuilt"
)

// Tests here replace systemLibrary and embedded, so they must not run in
// parallel with anything that reads them.
func TestSystemLibraryLinux(t *testing.T) {
	t.Setenv("NSGO_GHOSTTY_VT", "")

	if SystemSONAME != "libghostty-vt.so.1" {
		t.Fatalf("SystemSONAME = %q, want libghostty-vt.so.1", SystemSONAME)
	}
	if soname, ok := SystemLibrary(); !ok || soname != SystemSONAME {
		t.Fatalf("SystemLibrary() = (%q, %v), want (%q, true)", soname, ok, SystemSONAME)
	}

	orig := systemLibrary
	t.Cleanup(func() { systemLibrary = orig })
	systemLibrary = func() (string, bool) { return "", false }
	if soname, ok := SystemLibrary(); ok || soname != "" {
		t.Fatalf("SystemLibrary() with seam off = (%q, %v), want (\"\", false)", soname, ok)
	}

	// Find never returns the bare SONAME and its error is unchanged by
	// the seam: the fallback lives in terminal.Load, not in Find.
	origEmbedded := embedded
	t.Cleanup(func() { embedded = origEmbedded })
	embedded = embed.FS{}
	t.Setenv("NSGO_DOWNLOADS_DIR", t.TempDir())
	exe := filepath.Join(t.TempDir(), "host")
	want := fmt.Sprintf("terminal: libghostty-vt has no build for %s/%s", runtime.GOOS, runtime.GOARCH)
	if pin, ok, _ := prebuilt.Find(prebuilt.Ghostty, platform); ok && prefetched {
		want = fmt.Sprintf("terminal: this build carries no libghostty-vt, and there is none at %s: build with the nsgo tool, or run nsgo fetch -download", filepath.Join(os.Getenv("NSGO_DOWNLOADS_DIR"), pin.Name))
	} else if name != "" {
		want = fmt.Sprintf("terminal: the app has no %s beside its executable: build it with the nsgo tool", name)
	}
	if _, err := find(exe); err == nil || err.Error() != want {
		t.Fatalf("find with seam off = %v, want %q", err, want)
	}
	systemLibrary = orig
	if _, err := find(exe); err == nil || err.Error() != want {
		t.Fatalf("find with seam on = %v, want %q", err, want)
	}
}
