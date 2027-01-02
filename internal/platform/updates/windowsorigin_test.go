//go:build !nsgo_noupdates

package updates

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/nsgo-dev/nsgo/internal/driver"
)

// touch makes the empty files at paths and their folders.
func touch(t *testing.T, paths ...string) {
	t.Helper()
	for _, path := range paths {
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, nil, 0o644); err != nil {
			t.Fatal(err)
		}
	}
}

func TestResolveWindowsNamesThePackageManager(t *testing.T) {
	dir := t.TempDir()
	// A root of the user's choosing, with Scoop's records under their current and earlier names.
	scoop := filepath.Join(dir, "My Tools", "Apps", "hello", "current")
	older := filepath.Join(dir, "scoop", "apps", "hello-old", "1.0")
	// Folders that only look like Scoop's: a user's own, and one holding a single file of the two.
	mine, half := filepath.Join(dir, "apps", "hello", "1.0"), filepath.Join(dir, "half", "apps", "hello", "1.0")
	touch(t, filepath.Join(scoop, "scoop-manifest.json"), filepath.Join(scoop, "scoop-install.json"),
		filepath.Join(older, "manifest.json"), filepath.Join(older, "install.json"),
		filepath.Join(mine, "Hello.exe"), filepath.Join(half, "manifest.json"))
	setup := filepath.Join(dir, "Programs", "Hello")
	wingets := []WingetPortable{
		{ID: "Example.Own", Target: filepath.Join(dir, "WinGet", "Example.Own", "Hello.exe"), Link: filepath.Join(dir, "Links", "hello.exe"), Location: filepath.Join(dir, "WinGet", "Example.Own"), Created: true},
		{ID: "Example.Zip", Location: filepath.Join(dir, "WinGet", "Example.Zip"), Created: true},
		// winget install --location into a folder that was there: only the file it put in is winget's.
		{ID: "Example.Shared", Target: filepath.Join(dir, "Shared", "Hello.exe"), Location: filepath.Join(dir, "Shared")},
	}
	direct := Config{ID: "dev.nsgo.hello", Channel: "direct", Manifest: "https://example.com/nsgo-update.yaml", ManifestKey: "k"}
	for _, tc := range []struct {
		name             string
		copied           WindowsCopy
		manager, pkg     string
		direct, notOwned bool
	}{
		{name: "Scoop", copied: WindowsCopy{Exe: filepath.Join(scoop, "Hello.exe")}, manager: "Scoop", pkg: "hello"},
		{name: "Scoop, below the version's folder", copied: WindowsCopy{Exe: filepath.Join(scoop, "bin", "x64", "Hello.exe")}, manager: "Scoop", pkg: "hello"},
		{name: "Scoop, earlier records", copied: WindowsCopy{Exe: filepath.Join(older, "Hello.exe")}, manager: "Scoop", pkg: "hello-old"},
		{name: "Scoop, through a link", copied: WindowsCopy{Exe: filepath.Join(dir, "Hello.exe"), Real: filepath.Join(older, "Hello.exe")}, manager: "Scoop", pkg: "hello-old"},
		{name: "Scoop running the setup", copied: WindowsCopy{Exe: filepath.Join(older, "Hello.exe"), Setup: older}, manager: "Scoop", pkg: "hello-old"},
		{name: "the user's own apps folder", copied: WindowsCopy{Exe: filepath.Join(mine, "Hello.exe")}, notOwned: true},
		{name: "a manifest without an installation", copied: WindowsCopy{Exe: filepath.Join(half, "Hello.exe")}, notOwned: true},
		{name: "MSIX", copied: WindowsCopy{Exe: filepath.Join(dir, "WindowsApps", "Hello.exe"), MSIX: "Example.Hello_8wekyb3d8bbwe"}, manager: "MSIX", pkg: "Example.Hello_8wekyb3d8bbwe"},
		{name: "the setup", copied: WindowsCopy{Exe: filepath.Join(setup, "Hello.exe"), Setup: setup}, manager: "setup", pkg: "dev.nsgo.hello", direct: true},
		{name: "the setup, run by winget", copied: WindowsCopy{Exe: filepath.Join(setup, "Hello.exe"), Setup: setup, SetupWinget: "Example.Hello"}, manager: "winget", pkg: "Example.Hello", direct: true},
		{name: "portable beside the setup winget ran", copied: WindowsCopy{Exe: filepath.Join(dir, "Hello.exe"), Setup: setup, SetupWinget: "Example.Hello"}, notOwned: true},
		{name: "winget portable", copied: WindowsCopy{Exe: strings.ToUpper(wingets[0].Target)}, manager: "winget", pkg: "Example.Own"},
		{name: "winget portable, through its link", copied: WindowsCopy{Exe: wingets[0].Link}, manager: "winget", pkg: "Example.Own"},
		{name: "winget archive", copied: WindowsCopy{Exe: filepath.Join(wingets[1].Location, "bin", "Hello.exe")}, manager: "winget", pkg: "Example.Zip"},
		{name: "winget portable in a folder of the user's", copied: WindowsCopy{Exe: wingets[2].Target}, manager: "winget", pkg: "Example.Shared"},
		{name: "portable beside winget's", copied: WindowsCopy{Exe: filepath.Join(dir, "Shared", "Other.exe")}, notOwned: true},
		{name: "portable in a folder named alike", copied: WindowsCopy{Exe: filepath.Join(dir, "WinGet", "Example.Zip2", "Hello.exe")}, notOwned: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			tc.copied.Winget = func() []WingetPortable { return wingets }
			want := driver.UpdateOrigin{Kind: driver.UpdateOriginPackage, Manager: tc.manager, Package: tc.pkg, Direct: tc.direct, Writable: tc.manager != "MSIX", Path: tc.copied.Exe}
			if tc.notOwned {
				want.Kind = driver.UpdateOriginPortable
			}
			c := ResolveWindows(direct, tc.copied, func(string) bool { return true }, func(driver.UpdateOrigin) driver.UpdateAction { return driver.UpdateActionNone })
			if c.Origin != want {
				t.Errorf("origin %+v, want %+v", c.Origin, want)
			}
			if s := c.State(false); tc.manager != "" && (s.Managed != driver.UpdateManagedStore || s.Store != tc.manager || c.Checks(false)) {
				t.Errorf("left to its manager: %+v", s)
			}
			// Only NSGo's setup installs the release's package, and nothing replaces a file a manager keeps.
			c = ResolveWindows(direct, tc.copied, func(string) bool { return true }, func(driver.UpdateOrigin) driver.UpdateAction { return driver.UpdateActionPackage })
			if got := c.Action == driver.UpdateActionPackage; got != tc.direct {
				t.Errorf("running the setup: %v, want %v", got, tc.direct)
			}
			c = ResolveWindows(direct, tc.copied, func(string) bool { return true }, func(driver.UpdateOrigin) driver.UpdateAction { return driver.UpdateActionReplace })
			if got := c.Action == driver.UpdateActionReplace; got != tc.notOwned {
				t.Errorf("replacing the executable: %v, want %v", got, tc.notOwned)
			}
		})
	}
}

// TestResolveWindowsReportsAStoresPackage has a store build, which reads no manifest, name its MSIX package, probing no folder and asking no policy.
func TestResolveWindowsReportsAStoresPackage(t *testing.T) {
	store := Config{ID: "dev.nsgo.hello", Channel: "store"}
	writable := func(string) bool { t.Error("probed the folder"); return false }
	decide := func(driver.UpdateOrigin) driver.UpdateAction {
		t.Error("asked the policy")
		return driver.UpdateActionNone
	}
	c := ResolveWindows(store, WindowsCopy{Exe: "Hello.exe", MSIX: "Example.Hello_8wekyb3d8bbwe"}, writable, decide)
	if s := c.State(false); c.Origin.Manager != "MSIX" || s.Managed != driver.UpdateManagedStore || s.Store != "MSIX" {
		t.Errorf("a store's package: %+v, %+v", c.Origin, s)
	}
}
