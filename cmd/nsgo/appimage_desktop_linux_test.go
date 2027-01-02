package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"golang.org/x/mod/semver"
)

// TestAppImageEntryLaunchesNative launches the desktop entries of one project's Debian package and AppImage with gio launch in a private session, whose bus knows no service of the app's, as a desktop that integrates an AppImage has it.
func TestAppImageEntryLaunchesNative(t *testing.T) {
	for _, name := range []string{"gio", "dbus-run-session"} {
		if _, err := exec.LookPath(name); err != nil {
			t.Skipf("needs %s", name)
		}
	}
	dir := t.TempDir()
	p := busActivatedProject(dir)
	writeFiles(t, dir, map[string]string{p.Name: "#!/bin/sh\necho launched > \"$NSGO_LAUNCH_OUTPUT\"\n"})
	if err := os.Chmod(filepath.Join(dir, p.Name), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := writeLinuxIcon(p, dir); err != nil {
		t.Fatal(err)
	}
	result := filepath.Join(dir, "launched")
	t.Setenv("PATH", dir+string(os.PathListSeparator)+os.Getenv("PATH"))
	t.Setenv("NSGO_LAUNCH_OUTPUT", result)
	launch := func(entry string) {
		t.Helper()
		path := filepath.Join(t.TempDir(), p.ID+".desktop")
		if err := os.WriteFile(path, []byte(entry), 0o644); err != nil {
			t.Fatal(err)
		}
		if out, err := exec.CommandContext(t.Context(), "dbus-run-session", "--", "gio", "launch", path).CombinedOutput(); err != nil {
			t.Fatalf("gio launch: %v\n%s", err, out)
		}
	}
	// launched waits for the app to have run.
	launched := func(limit time.Duration) bool {
		for deadline := time.Now().Add(limit); time.Now().Before(deadline); time.Sleep(20 * time.Millisecond) {
			if _, err := os.Stat(result); err == nil {
				return true
			}
		}
		return false
	}

	staged, err := os.ReadFile(filepath.Join(dir, p.ID+".desktop"))
	if err != nil {
		t.Fatal(err)
	}
	// GIO sends Activate to a name nobody owns, succeeds and starts nothing. Before GLib 2.85.2, gio launch, unlike a menu, reads an entry without its file's name, which is the name on the bus, and starts Exec.
	version, err := exec.CommandContext(t.Context(), "gio", "version").Output()
	if err != nil {
		t.Fatal(err)
	}
	if semver.Compare("v"+strings.TrimSpace(string(version)), "v2.85.2") >= 0 {
		if launch(string(staged)); launched(500 * time.Millisecond) {
			t.Error("GIO ran Exec of an entry that is D-Bus activatable, so AppImages need not leave that out")
		}
	}
	if launch(appImageDesktop(t, p, dir)); !launched(10 * time.Second) {
		t.Error("the AppImage's entry started nothing")
	}
}
