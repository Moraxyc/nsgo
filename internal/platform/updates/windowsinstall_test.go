//go:build !nsgo_noupdates

package updates

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/nsgo-dev/nsgo/internal/driver"
)

func TestResolveWindowsTellsTheSetupsCopyFromAPortableOne(t *testing.T) {
	dir := filepath.Join("C:", "Users", "u", "AppData", "Local", "Programs", "Hello")
	exe := filepath.Join(dir, "Hello.exe")
	writable := func(ok bool) func(string) bool { return func(string) bool { return ok } }
	direct := Config{App: "Hello", ID: "dev.nsgo.hello", Version: "1.0", Channel: "direct", Manifest: "https://example.com/nsgo-update.yaml", ManifestKey: "k"}
	asked := 0
	defaultPolicy := func(in driver.UpdateOrigin) driver.UpdateAction {
		asked++
		switch {
		case in.Kind == driver.UpdateOriginPortable && in.Writable:
			return driver.UpdateActionReplace
		case in.Kind == driver.UpdateOriginPortable:
			return driver.UpdateActionPage
		}
		return driver.UpdateActionPackage
	}
	for _, tc := range []struct {
		name      string
		installed string
		writable  bool
		kind      driver.UpdateOriginKind
		action    driver.UpdateAction
		managed   driver.UpdateManaged
	}{
		{"the setup's", dir, true, driver.UpdateOriginPackage, driver.UpdateActionPackage, driver.UpdateManagedSelf},
		{"the setup's, another case", strings.ToUpper(dir) + string(filepath.Separator), true, driver.UpdateOriginPackage, driver.UpdateActionPackage, driver.UpdateManagedSelf},
		{"the setup's, read-only", dir, false, driver.UpdateOriginPackage, driver.UpdateActionPage, driver.UpdateManagedPage},
		{"portable", "", true, driver.UpdateOriginPortable, driver.UpdateActionReplace, driver.UpdateManagedSelf},
		{"portable, installed elsewhere", filepath.Join("D:", "Hello"), true, driver.UpdateOriginPortable, driver.UpdateActionReplace, driver.UpdateManagedSelf},
		{"portable, read-only", "", false, driver.UpdateOriginPortable, driver.UpdateActionPage, driver.UpdateManagedPage},
	} {
		c := ResolveWindows(direct, WindowsCopy{Exe: exe, Setup: tc.installed}, writable(tc.writable), defaultPolicy)
		if c.Origin.Kind != tc.kind || c.Origin.Path != exe || c.Origin.Writable != tc.writable || c.Action != tc.action || c.State(false).Managed != tc.managed {
			t.Errorf("%s: %+v", tc.name, c)
		}
		if tc.kind == driver.UpdateOriginPackage && (c.Origin.Manager != driver.SetupManager || c.Origin.Package != "dev.nsgo.hello" || !c.Origin.Direct) {
			t.Errorf("%s: origin %+v", tc.name, c.Origin)
		}
	}

	// The app's policy decides: one leaving the setup's copy alone reports the setup as what updates it.
	c := ResolveWindows(direct, WindowsCopy{Exe: exe, Setup: dir}, writable(true), func(driver.UpdateOrigin) driver.UpdateAction { return driver.UpdateActionNone })
	if s := c.State(false); s.Managed != driver.UpdateManagedStore || s.Store != driver.SetupManager || c.Checks(false) {
		t.Errorf("left alone: %+v", s)
	}

	// A build that checks nothing reports the facts and asks no policy.
	asked = 0
	for _, off := range []Config{{Channel: "none", ID: "x"}, {Channel: "store", ID: "x", Manifest: "m", ManifestKey: "k"}, {Development: true, ID: "x", Manifest: "m", ManifestKey: "k"}} {
		c := ResolveWindows(off, WindowsCopy{Exe: exe}, writable(true), defaultPolicy)
		if c.Origin.Kind != driver.UpdateOriginPortable || c.Action != driver.UpdateActionNone || c.PageOnly || c.Store != "" {
			t.Errorf("%+v: %+v", off, c)
		}
	}
	if asked != 0 {
		t.Errorf("a build that checks nothing asked the policy %d times", asked)
	}
}

func TestDirWritable(t *testing.T) {
	dir := t.TempDir()
	if !DirWritable(dir) {
		t.Fatal("a temporary directory is not writable")
	}
	if entries, _ := os.ReadDir(dir); len(entries) != 0 {
		t.Fatalf("the probe left %v", entries)
	}
	if DirWritable("") || DirWritable(filepath.Join(dir, "missing")) {
		t.Fatal("a missing directory is writable")
	}
	if runtime.GOOS == "windows" || os.Geteuid() == 0 {
		return
	}
	ro := filepath.Join(dir, "ro")
	if err := os.Mkdir(ro, 0o500); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.Chmod(ro, 0o700) })
	if DirWritable(ro) {
		t.Fatal("a read-only directory is writable")
	}
}

func digest(data []byte) string {
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:])
}

func TestReplaceExecutableMovesTheRunningOneAside(t *testing.T) {
	dir := t.TempDir()
	exe := filepath.Join(dir, "Hello.exe")
	staged := filepath.Join(t.TempDir(), "hello-1.0.1-windows-x64.exe")
	if err := os.WriteFile(exe, []byte("1.0.0"), 0o755); err != nil {
		t.Fatal(err)
	}
	// A leftover of an earlier update goes.
	if err := os.WriteFile(exe+OldSuffix, []byte("0.9.0"), 0o755); err != nil {
		t.Fatal(err)
	}
	next := []byte("1.0.1")
	if err := os.WriteFile(staged, next, 0o600); err != nil {
		t.Fatal(err)
	}
	if err := ReplaceExecutable(staged, exe, strings.ToUpper(digest(next))); err != nil {
		t.Fatal(err)
	}
	if got, _ := os.ReadFile(exe); string(got) != "1.0.1" {
		t.Fatalf("the executable holds %q", got)
	}
	if got, _ := os.ReadFile(exe + OldSuffix); string(got) != "1.0.0" {
		t.Fatalf("the old executable holds %q", got)
	}
	if info, _ := os.Stat(exe); runtime.GOOS != "windows" && info.Mode().Perm()&0o100 == 0 {
		t.Fatalf("the new executable is not executable: %v", info.Mode())
	}
	assertOnly(t, dir, "Hello.exe", "Hello.exe.old")

	// The next launch removes the old one, and finds none after.
	for range 2 {
		if err := RemoveOldExecutable(exe); err != nil {
			t.Fatal(err)
		}
	}
	assertOnly(t, dir, "Hello.exe")
	if err := RemoveOldExecutable(""); err != nil {
		t.Fatal(err)
	}
}

func TestReplaceExecutableRefusesABadHash(t *testing.T) {
	dir := t.TempDir()
	exe := filepath.Join(dir, "Hello.exe")
	staged := filepath.Join(t.TempDir(), "next.exe")
	os.WriteFile(exe, []byte("1.0.0"), 0o755)
	os.WriteFile(staged, []byte("tampered"), 0o600)
	err := ReplaceExecutable(staged, exe, digest([]byte("1.0.1")))
	if err == nil || !strings.Contains(err.Error(), "SHA-256") {
		t.Fatalf("a tampered executable: %v", err)
	}
	if got, _ := os.ReadFile(exe); string(got) != "1.0.0" {
		t.Fatalf("the executable holds %q", got)
	}
	assertOnly(t, dir, "Hello.exe")
	if err := ReplaceExecutable(staged, exe, "not a digest"); err == nil {
		t.Fatal("an invalid digest was accepted")
	}
	if err := ReplaceExecutable(staged, filepath.Join(dir, "missing.exe"), digest([]byte("tampered"))); err == nil {
		t.Fatal("a missing executable was replaced")
	}
}

func TestReplaceExecutableRestoresTheOldOneWhenItFails(t *testing.T) {
	dir := t.TempDir()
	exe := filepath.Join(dir, "Hello.exe")
	staged := filepath.Join(t.TempDir(), "next.exe")
	os.WriteFile(exe, []byte("1.0.0"), 0o755)
	os.WriteFile(staged, []byte("1.0.1"), 0o600)
	was := renameFile
	t.Cleanup(func() { renameFile = was })
	renameFile = func(from, to string) error {
		if to == exe && strings.Contains(filepath.Base(from), ".update-") {
			return errors.New("injected")
		}
		return was(from, to)
	}
	if err := ReplaceExecutable(staged, exe, digest([]byte("1.0.1"))); err == nil || !strings.Contains(err.Error(), "injected") {
		t.Fatalf("got %v", err)
	}
	if got, _ := os.ReadFile(exe); string(got) != "1.0.0" {
		t.Fatalf("the executable holds %q", got)
	}
	assertOnly(t, dir, "Hello.exe")
}

// assertOnly fails unless dir holds exactly names.
func assertOnly(t *testing.T, dir string, names ...string) {
	t.Helper()
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	var got []string
	for _, e := range entries {
		got = append(got, e.Name())
	}
	if strings.Join(got, ",") != strings.Join(names, ",") {
		t.Fatalf("%s holds %v, want %v", dir, got, names)
	}
}
