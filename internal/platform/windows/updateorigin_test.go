//go:build windows && !nsgo_steam && !nsgo_noupdates

package windows

import (
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"golang.org/x/sys/windows/registry"

	"github.com/nsgo-dev/nsgo/internal/platform/updates"
)

// TestWingetPortablesReadsItsUninstallEntries reads back an entry of the test's own, as winget writes one for a portable package.
func TestWingetPortablesReadsItsUninstallEntries(t *testing.T) {
	const id = "NSGo.Test.Portable5680"
	path := uninstallKey + `\` + id + "__DefaultSource"
	key, existing, err := registry.CreateKey(registry.CURRENT_USER, path, registry.SET_VALUE)
	if err != nil {
		t.Fatal(err)
	}
	if existing {
		t.Fatal("the test's entry already exists")
	}
	defer registry.DeleteKey(registry.CURRENT_USER, path)
	defer key.Close()
	want := updates.WingetPortable{ID: id, Target: `C:\WinGet\Hello\Hello.exe`, Link: `C:\WinGet\Links\hello.exe`, Location: `C:\WinGet\Hello`, Created: true}
	for name, value := range map[string]string{"WinGetPackageIdentifier": id, "TargetFullPath": want.Target, "SymlinkFullPath": want.Link, "InstallLocation": want.Location} {
		if err := key.SetStringValue(name, value); err != nil {
			t.Fatal(err)
		}
	}
	if err := key.SetDWordValue("InstallDirectoryCreated", 1); err != nil {
		t.Fatal(err)
	}
	if got := wingetPortables(); !slices.Contains(got, want) {
		t.Errorf("wingetPortables() = %+v, want %+v among them", got, want)
	}
}

func TestMSIXPackageOfAnUnpackagedProcess(t *testing.T) {
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	if got := msixPackage(exe); got != "" {
		t.Errorf("msixPackage(%q) = %q", exe, got)
	}
}

// TestFinalPathResolvesAJunction reads the folder Scoop's current junction names, which creating takes no rights, unlike a symbolic link.
func TestFinalPathResolvesAJunction(t *testing.T) {
	dir := finalPath(t.TempDir())
	if dir == "" {
		t.Fatal("no final path for the temporary folder")
	}
	version, current := filepath.Join(dir, "1.0"), filepath.Join(dir, "current")
	if err := os.Mkdir(version, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(version, "Hello.exe"), nil, 0o644); err != nil {
		t.Fatal(err)
	}
	if out, err := exec.Command("cmd", "/c", "mklink", "/J", current, version).CombinedOutput(); err != nil {
		t.Fatalf("mklink: %v %s", err, out)
	}
	if got, want := finalPath(filepath.Join(current, "Hello.exe")), filepath.Join(version, "Hello.exe"); !strings.EqualFold(got, want) {
		t.Errorf("finalPath through the junction = %q, want %q", got, want)
	}
	if got := finalPath(filepath.Join(dir, "missing.exe")); got != "" {
		t.Errorf("finalPath of a missing file = %q", got)
	}
}

// BenchmarkWindowsCopy is what finding a portable copy's origin, the longest search, adds to an app's start.
func BenchmarkWindowsCopy(b *testing.B) {
	exe, err := os.Executable()
	if err != nil {
		b.Fatal(err)
	}
	c := updates.Config{ID: "dev.nsgo.test.none", Channel: "direct", Manifest: "https://example.com/nsgo-update.yaml"}
	for b.Loop() {
		windowsCopy(c, exe).Winget()
	}
}
