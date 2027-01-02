//go:build !js || nsgominiprogram || nsgoharmony

// Package library finds libghostty-vt for the terminal: the file
// $NSGO_GHOSTTY_VT names, the one the nsgo tool put into the app, or on
// desktops the build for the platform the package embeds, written once
// into the user's cache, or else the one nsgo fetched. Android's package places its build beside libnsgo.so.
// On Linux terminal.Load falls back to the system libghostty-vt.so.1 when
// Find fails; Find itself never returns that bare SONAME.
//
// The nsgo tool takes a build from lib/, or fetches the one internal/prebuilt pins and, for a build that embeds it, overlays it there. The embedding patterns also match a .gitkeep, so that the plain go command compiles this package without the library.
//
// The builds come from Ghostty's sources at the commit the terminal binds, built by `go run ./tools/libghostty`. The nsgo tool signs them into iOS and tvOS apps as GhosttyVT.framework and into macOS apps' Frameworks, stages it beside Windows and Linux executables, and supplies an iOS or tvOS host's companion GhosttyVT.xcframework.
package library

import (
	"encoding/hex"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"

	"github.com/nsgo-dev/nsgo/internal/prebuilt"
	"github.com/nsgo-dev/nsgo/internal/sysdigest"
)

// Find returns the libghostty-vt to load, the first of:
//
//   - the file $NSGO_GHOSTTY_VT names;
//   - the one in the app: an iOS app's GhosttyVT.framework, a macOS app's
//     Frameworks, or beside the executable;
//   - on desktops, the build this package embeds for the platform,
//     written once into the user's cache
//     (<cache>/nsgo/libghostty-vt/<sha256>/);
//   - there, when the build embeds none, as one by the plain go command may
//     not, the pinned file in $NSGO_DOWNLOADS_DIR or <cache>/nsgo/downloads,
//     if its SHA-256 matches.
//
// On Linux, when this fails, terminal.Load falls back to the system
// libghostty-vt.so.1; Find itself never returns that bare SONAME.
func Find() (string, error) {
	exe, err := os.Executable()
	if err != nil {
		exe = ""
	}
	return find(exe)
}

// find is Find for a given executable ("" when none could be named), so
// tests can search a fixture app instead of the test binary's directory.
func find(exe string) (string, error) {
	if p := os.Getenv("NSGO_GHOSTTY_VT"); p != "" {
		return p, nil
	}
	if exe != "" {
		if path := findInApp(exe); path != "" {
			return path, nil
		}
	}
	if f, err := embedded.Open("lib/" + platform + "/" + name); err == nil {
		defer f.Close()
		return extract(f)
	}
	if prefetched {
		return findPrefetched()
	}
	if runtime.GOOS == "ios" {
		return "", fmt.Errorf("terminal: the app has no GhosttyVT.framework: build it with the nsgo tool")
	}
	if name != "" {
		return "", fmt.Errorf("terminal: the app has no %s beside its executable: build it with the nsgo tool", name)
	}
	return "", fmt.Errorf("terminal: libghostty-vt has no build for %s/%s", runtime.GOOS, runtime.GOARCH)
}

// platform is the build's directory in lib/ and its key in the manifest.
const platform = runtime.GOOS + "-" + runtime.GOARCH

// findPrefetched returns the pinned build in the folder nsgo fetches into. Its bytes are checked each time, as anything may have written there.
func findPrefetched() (string, error) {
	pin, ok, err := prebuilt.Find(prebuilt.Ghostty, platform)
	if err != nil {
		return "", err
	}
	if !ok {
		return "", fmt.Errorf("terminal: libghostty-vt has no build for %s/%s", runtime.GOOS, runtime.GOARCH)
	}
	dir, err := prebuilt.Dir()
	if err != nil {
		return "", err
	}
	path := filepath.Join(dir, pin.Name)
	f, err := os.Open(path)
	if err != nil {
		return "", fmt.Errorf("terminal: this build carries no libghostty-vt, and there is none at %s: build with the nsgo tool, or run nsgo fetch -download", path)
	}
	defer f.Close()
	h := sysdigest.New()
	if _, err := io.Copy(h, f); err != nil {
		return "", fmt.Errorf("terminal: reading libghostty-vt: %w", err)
	}
	if hex.EncodeToString(h.Sum(nil)) != pin.SHA256 {
		return "", fmt.Errorf("terminal: %s does not have the SHA-256 NSGo pins: delete it and run nsgo fetch -download", path)
	}
	return path, nil
}

// extract writes the embedded build into the user's cache, through a
// temporary file beside it so that no process loads a partial one, and
// returns its path.
func extract(embedded fs.File) (string, error) {
	cache, err := os.UserCacheDir()
	if err != nil {
		return "", err
	}
	// The library is read in pieces, as embed.FS's ReadFile copies it whole.
	h := sysdigest.New()
	size, err := io.Copy(h, embedded)
	if err != nil {
		return "", err
	}
	path := filepath.Join(cache, "nsgo", "libghostty-vt", hex.EncodeToString(h.Sum(nil)[:8]), name)
	if fi, err := os.Stat(path); err == nil && fi.Size() == size {
		return path, nil
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return "", err
	}
	tmp, err := os.CreateTemp(filepath.Dir(path), name+".*")
	if err != nil {
		return "", err
	}
	defer os.Remove(tmp.Name())
	_, err = embedded.(io.Seeker).Seek(0, io.SeekStart)
	if err == nil {
		_, err = io.Copy(tmp, embedded)
	}
	if cerr := tmp.Close(); err == nil {
		err = cerr
	}
	if err == nil {
		err = os.Chmod(tmp.Name(), 0o755)
	}
	if err == nil {
		err = os.Rename(tmp.Name(), path)
	}
	if err != nil {
		return "", fmt.Errorf("terminal: writing libghostty-vt: %w", err)
	}
	return path, nil
}

// findInApp searches the host bundle as well as a standalone executable's directory. Catalyst uses a macOS bundle layout even though its terminal takes the iOS path.
func findInApp(executable string) string {
	return findInAppWithName(executable, name)
}

func findInAppWithName(executable, libName string) string {
	dir := filepath.Dir(executable)
	paths := []string{
		filepath.Join(dir, "Frameworks", "GhosttyVT.framework", "GhosttyVT"),
		filepath.Join(dir, "..", "Frameworks", "GhosttyVT.framework", "GhosttyVT"),
	}
	if libName != "" {
		paths = append(paths, filepath.Join(dir, "..", "Frameworks", libName), filepath.Join(dir, libName))
	}
	for _, path := range paths {
		if info, err := os.Stat(path); err == nil && info.Mode().IsRegular() {
			return path
		}
	}
	return ""
}
