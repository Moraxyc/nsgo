//go:build darwin && !ios

package syslocale

import (
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

const childMark = "syslocale child: "

// TestBundleChild prints what TestSystemFollowsTheAppsLanguage's app reads, from a goroutine off the main thread.
func TestBundleChild(t *testing.T) {
	if os.Getenv("SYSLOCALE_CHILD") == "" {
		t.Skip("runs in an app bundle, for TestSystemFollowsTheAppsLanguage")
	}
	fmt.Println(childMark + System())
}

// A process in an app's bundle, as one command line of the app is, reads the language System Settings keeps for that app.
func TestSystemFollowsTheAppsLanguage(t *testing.T) {
	id := fmt.Sprintf("dev.nsgo.syslocale-test-%d", os.Getpid())
	contents := filepath.Join(t.TempDir(), "Locale.app", "Contents")
	exe := filepath.Join(contents, "MacOS", "locale")
	if err := os.MkdirAll(filepath.Dir(exe), 0o755); err != nil {
		t.Fatal(err)
	}
	plist := `<?xml version="1.0" encoding="UTF-8"?><plist version="1.0"><dict><key>CFBundleIdentifier</key><string>` + id + `</string><key>CFBundleExecutable</key><string>locale</string><key>CFBundlePackageType</key><string>APPL</string></dict></plist>`
	if err := os.WriteFile(filepath.Join(contents, "Info.plist"), []byte(plist), 0o644); err != nil {
		t.Fatal(err)
	}
	copySelf(t, exe)

	read := func() string {
		t.Helper()
		cmd := exec.CommandContext(t.Context(), exe, "-test.run=^TestBundleChild$")
		cmd.Env = append(os.Environ(), "SYSLOCALE_CHILD=1")
		out, err := cmd.CombinedOutput()
		if err != nil {
			t.Fatalf("app: %v\n%s", err, out)
		}
		_, tag, ok := strings.Cut(string(out), childMark)
		if !ok {
			t.Fatalf("app printed no locale:\n%s", out)
		}
		tag, _, _ = strings.Cut(tag, "\n")
		return tag
	}

	if got, want := read(), System(); got == "" || language(got) == "fr" && language(want) != "fr" {
		t.Fatalf("locale without an app language = %q, want the user's as %q", got, want)
	}
	if out, err := exec.CommandContext(t.Context(), "/usr/bin/defaults", "write", id, "AppleLanguages", "-array", "fr").CombinedOutput(); err != nil {
		t.Fatalf("defaults write: %v\n%s", err, out)
	}
	t.Cleanup(func() { exec.Command("/usr/bin/defaults", "delete", id).Run() })
	if got := read(); language(got) != "fr" {
		t.Errorf("locale with French chosen for the app = %q, want fr", got)
	}
}

func language(tag string) string {
	lang, _, _ := strings.Cut(tag, "-")
	return lang
}

func copySelf(t *testing.T, to string) {
	t.Helper()
	self, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	src, err := os.Open(self)
	if err != nil {
		t.Fatal(err)
	}
	defer src.Close()
	dst, err := os.OpenFile(to, os.O_CREATE|os.O_WRONLY, 0o755)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := io.Copy(dst, src); err != nil {
		t.Fatal(err)
	}
	if err := dst.Close(); err != nil {
		t.Fatal(err)
	}
}
