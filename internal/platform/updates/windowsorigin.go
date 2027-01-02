//go:build !nsgo_noupdates

package updates

import (
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/nsgo-dev/nsgo/internal/driver"
)

// WindowsCopy is what Windows tells about the running copy, which ResolveWindows reads its origin from.
type WindowsCopy struct {
	// Exe is the copy's executable as the process was started, "" when unknown, and Real the same file with links and junctions resolved, "" when it cannot be.
	Exe, Real string
	// MSIX is the family name of the MSIX package Exe was installed by, "" for none.
	MSIX string
	// Setup is the folder NSGo's setup registered the app's installation in for the current user, "" for none, and SetupWinget the identifier of the winget package the setup recorded it ran for, "" when the user ran it.
	Setup, SetupWinget string
	// Winget lists the portable packages winget installed. ResolveWindows asks only when nothing cheaper tells where the copy came from.
	Winget func() []WingetPortable
}

// WingetPortable is a portable package winget installed, from the uninstall entry it writes for one. It records the hash of what it installed and refuses to upgrade or remove a file that changed since.
type WingetPortable struct {
	// ID is the package's identifier.
	ID string
	// Target is the executable, "" for a package unpacked from an archive, and Link the command linked to it.
	Target, Link string
	// Location is the folder the package lies in, and Created whether winget made that folder, so that all in it is the package's.
	Location string
	Created  bool
}

func (p WingetPortable) owns(path string) bool {
	return samePath(path, p.Target) || samePath(path, p.Link) || p.Created && PathInside(p.Location, path)
}

// ResolveWindows finds out, once as the app starts and before the first view, where the running copy came from and how it updates: writable is whether the app may create files in a directory. A copy of an MSIX package, in one of Scoop's app folders, or a portable one winget installed is its manager's; one in the folder NSGo's setup registered is the setup's (driver.SetupInstalled), which the release's setup updates, whether the user or winget ran it; any other is a portable executable. A build that checks for updates then has decide, the app's update policy, choose how it updates (Config.Decide); any other reports only what it found, and names a manager other than the setup as Store.
func ResolveWindows(c Config, copied WindowsCopy, writable func(dir string) bool, decide func(driver.UpdateOrigin) driver.UpdateAction) Config {
	in := windowsOrigin(c.ID, copied)
	// An MSIX package's folder is read-only to everyone but Windows.
	in.Writable = copied.Exe != "" && in.Manager != driver.MSIXManager && writable(filepath.Dir(copied.Exe))
	if c.Checks(false) {
		return c.Decide(in, decide)
	}
	c.Origin = in
	if in.Kind == driver.UpdateOriginPackage && !driver.SetupInstalled(in) {
		c.Store = in.Manager
	}
	return c
}

func windowsOrigin(id string, copied WindowsCopy) driver.UpdateOrigin {
	in := driver.UpdateOrigin{Kind: driver.UpdateOriginPackage, Path: copied.Exe}
	if copied.Exe == "" {
		in.Kind = driver.UpdateOriginUnknown
		return in
	}
	if copied.MSIX != "" {
		in.Manager, in.Package = driver.MSIXManager, copied.MSIX
		return in
	}
	paths := []string{copied.Exe}
	if copied.Real != "" && !samePath(copied.Real, copied.Exe) {
		paths = append(paths, copied.Real)
	}
	for _, path := range paths {
		if app := scoopApp(path); app != "" {
			in.Manager, in.Package = driver.ScoopManager, app
			return in
		}
	}
	if id != "" && samePath(filepath.Dir(copied.Exe), copied.Setup) {
		in.Manager, in.Package, in.Direct = driver.SetupManager, id, true
		if copied.SetupWinget != "" {
			in.Manager, in.Package = driver.WingetManager, copied.SetupWinget
		}
		return in
	}
	if copied.Winget != nil {
		for _, p := range copied.Winget() {
			if slices.ContainsFunc(paths, p.owns) {
				in.Manager, in.Package = driver.WingetManager, p.ID
				return in
			}
		}
	}
	in.Kind = driver.UpdateOriginPortable
	return in
}

// scoopRecords are the files Scoop keeps in the folder of each version it installs, its manifest and how it was installed, under their names since and before it gave them a prefix.
var scoopRecords = [][2]string{{"scoop-manifest.json", "scoop-install.json"}, {"manifest.json", "install.json"}}

// scoopApp is the name of the app Scoop installed the executable exe of, or "" when it did not: exe lies under <root>\apps\<app>\<version>, or current, the junction to the version in use that its shims and shortcuts start the app through, and that folder holds Scoop's records. The root, of the user's or the global apps, is whatever Scoop is configured with, so only the layout below it counts.
func scoopApp(exe string) string {
	for version := filepath.Dir(exe); ; {
		app := filepath.Dir(version)
		apps := filepath.Dir(app)
		if apps == app {
			return ""
		}
		if strings.EqualFold(filepath.Base(apps), "apps") {
			for _, records := range scoopRecords {
				if isFile(filepath.Join(version, records[0])) && isFile(filepath.Join(version, records[1])) {
					return filepath.Base(app)
				}
			}
		}
		version = app
	}
}

func isFile(path string) bool {
	info, err := os.Stat(path)
	return err == nil && info.Mode().IsRegular()
}

// samePath reports whether a and b name the same path as Windows compares them, regardless of case, and neither is "".
func samePath(a, b string) bool {
	return a != "" && b != "" && strings.EqualFold(filepath.Clean(a), filepath.Clean(b))
}

// PathInside reports whether path lies below dir as Windows compares paths, regardless of case.
func PathInside(dir, path string) bool {
	if dir == "" {
		return false
	}
	dir = strings.TrimSuffix(filepath.Clean(dir), string(filepath.Separator)) + string(filepath.Separator)
	path = filepath.Clean(path)
	return len(path) > len(dir) && strings.EqualFold(path[:len(dir)], dir)
}
