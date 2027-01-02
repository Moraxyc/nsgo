//go:build linux || darwin

package updates

import (
	"os"
	"path/filepath"
	"strings"
	"syscall"

	"github.com/nsgo-dev/nsgo/internal/driver"
)

// The direct-release marker nsgo build writes into the metadata of the direct channel's packages, which ProbeLinuxOrigin reads back: a Debian control field and an Arch .PKGINFO xdata entry. It lives in the package's metadata rather than in a file the package installs, so a package rebuilt from the release's files, as an AUR -bin PKGBUILD does, does not inherit it; the control field is the name dpkg-gencontrol gives a source package's XB-NSGo-Channel field, Debian's form for a binary package's own fields, and its value names nsgo build's distribution channel.
const (
	DebChannelField = "NSGo-Channel"
	ArchChannelKey  = "nsgo-channel"
	DirectChannel   = "direct"
)

// linuxOriginOf is what the path alone tells about the copy whose executable is exe: the Flatpak or Snap sandbox it runs in, the AppImage it runs from, or the read-only store of Nix or Guix or a Homebrew cellar it lies in. known is false when only a package manager can tell, and in then names exe alone.
func linuxOriginOf(exe, appImage, sandbox string) (in driver.UpdateOrigin, known bool) {
	in.Path = exe
	switch {
	case sandbox != "":
		in.Kind, in.Manager = driver.UpdateOriginPackage, sandbox
		switch sandbox {
		case "Flatpak":
			in.Package = os.Getenv("FLATPAK_ID")
		case "Snap":
			in.Package = os.Getenv("SNAP_NAME")
		}
		return in, true
	case appImage != "":
		in.Kind, in.Path, in.Writable = driver.UpdateOriginAppImage, appImage, dirWritable(appImage)
		return in, true
	}
	if in, ok := ownedOriginOf(exe); ok {
		return in, true
	}
	return in, false
}

// ownedOriginOf is the copy at path in the store of Nix or Guix (storeOriginOf) or in Homebrew's cellar, which holds what its formulae install, or ok false when path lies in none.
func ownedOriginOf(path string) (in driver.UpdateOrigin, ok bool) {
	if in, ok := storeOriginOf(path); ok {
		return in, true
	}
	prefix, rest, ok := strings.Cut(path, "/Cellar/")
	if !ok || prefix != "/opt/homebrew" && prefix != "/usr/local" && !strings.Contains(prefix, "linuxbrew") {
		return in, false
	}
	name, _, _ := strings.Cut(rest, "/")
	return driver.UpdateOrigin{Kind: driver.UpdateOriginPackage, Manager: "Homebrew", Package: name, Path: path, Writable: dirWritable(path)}, true
}

// storeOriginOf is the copy at path in the read-only store of Nix or Guix, or ok false when path lies in neither.
func storeOriginOf(path string) (in driver.UpdateOrigin, ok bool) {
	for _, store := range []struct{ prefix, manager string }{{"/nix/store/", "Nix"}, {"/gnu/store/", "Guix"}} {
		if rest, ok := strings.CutPrefix(path, store.prefix); ok {
			dir, _, _ := strings.Cut(rest, "/")
			_, name, _ := strings.Cut(dir, "-")
			return driver.UpdateOrigin{Kind: driver.UpdateOriginPackage, Manager: store.manager, Package: name, Path: path}, true
		}
	}
	return driver.UpdateOrigin{}, false
}

// dirWritable reports whether this process may create and rename files in the directory holding path (or its symlink target, which ReplaceAppImage replaces in place).
func dirWritable(path string) bool {
	if path == "" {
		return false
	}
	if real, err := filepath.EvalSymlinks(path); err == nil {
		path = real
	}
	const wxOK = 3 // W_OK | X_OK
	return syscall.Access(filepath.Dir(path), wxOK) == nil
}
