package main

import (
	"archive/zip"
	"bytes"
	"io"
	"maps"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/nsgo-dev/nsgo/cmd/nsgo/apk"
	"github.com/nsgo-dev/nsgo/internal/fullmatrix"
)

// goExecutable builds an empty program as plain go build does for goos on arm64.
func goExecutable(t *testing.T, goos string) string {
	t.Helper()
	dir := t.TempDir()
	writeFiles(t, dir, map[string]string{
		"go.mod":  "module example.com/app\n\ngo 1.26\n",
		"main.go": "package main\n\nfunc main() {}\n",
	})
	out := filepath.Join(dir, "app")
	cmd := exec.CommandContext(t.Context(), "go", "build", "-ldflags=-s -w", "-o", out, ".")
	cmd.Dir = dir
	cmd.Env = append(os.Environ(), "GOOS="+goos, "GOARCH=arm64", "CGO_ENABLED=0", "GOFLAGS="+goFlagsWith(), "GOWORK=off")
	if output, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("go build for %s: %v\n%s", goos, err, output)
	}
	data, err := os.ReadFile(out)
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}

// androidPackageFixture is an app directory and a directory holding executable as its program hello.
func androidPackageFixture(t *testing.T, executable string) (appDir, fromDir string) {
	t.Helper()
	appDir, fromDir = t.TempDir(), t.TempDir()
	writeFiles(t, appDir, map[string]string{
		"nsgo.yaml":           "name: Hello\nid: dev.example.hello\nversion: 1.2.3\nandroid:\n  permissions: [CAMERA]\n  allow_backup: false\n",
		"resources/hello.txt": "resource",
	})
	writeFiles(t, fromDir, map[string]string{"hello": executable})
	return appDir, fromDir
}

func TestPackageCommandAndroid(t *testing.T) {
	fullmatrix.Needs(t, "android/arm64")
	executable := goExecutable(t, "android")
	appDir, fromDir := androidPackageFixture(t, executable)
	library := repoGhostty(t, "android-arm64")
	writeFiles(t, fromDir, map[string]string{"libghostty-vt.so": string(library), noticesName: "notices"})

	// The package written into -from stays out of the next one.
	out := filepath.Join(fromDir, "hello.apk")
	run := func() []byte {
		t.Helper()
		app := &appFlags{name: &override[string]{}, id: &override[string]{}, version: &override[string]{}, buildNumber: &override[int]{value: 30812345, set: true}}
		got, err := packageCommand(t.Context(), appDir, &packageOptions{app: app, target: "android_arm64", from: fromDir, exe: "hello", out: out})
		if err != nil {
			t.Fatal(err)
		}
		if got != out {
			t.Fatalf("wrote %s, want %s", got, out)
		}
		data, err := os.ReadFile(out)
		if err != nil {
			t.Fatal(err)
		}
		return data
	}
	data := run()
	if !bytes.Equal(data, run()) {
		t.Error("the same inputs wrote different packages")
	}
	if bytes.Contains(data, []byte("APK Sig Block 42")) {
		t.Error("the package is signed without sign.keystore")
	}
	if _, err := os.Stat(filepath.Join(appDir, ".nsgo", "android", "debug.pem")); !os.IsNotExist(err) {
		t.Errorf("packaging made a debug key: %v", err)
	}

	files := apkEntries(t, data)
	for name, want := range map[string]string{
		"lib/arm64-v8a/libnsgo.so":       executable,
		"lib/arm64-v8a/libghostty-vt.so": string(library),
		"assets/" + noticesName:          "notices",
		"assets/hello.txt":               "resource",
	} {
		if got, ok := files[name]; !ok || got != want {
			t.Errorf("%s is missing or differs; the package holds %v", name, slices.Sorted(maps.Keys(files)))
		}
	}
	if files["classes.dex"] == "" {
		t.Error("the package has no runtime")
	}
	identity, err := apk.ReadAPKIdentity(bytes.NewReader(data), int64(len(data)))
	if err != nil {
		t.Fatal(err)
	}
	if identity.Package != "dev.example.hello" || identity.VersionCode != 30812345 {
		t.Errorf("packaged as %+v", identity)
	}
}

// With sign.keystore, nsgo package signs the APK as nsgo build does.
func TestPackageCommandAndroidSigns(t *testing.T) {
	fullmatrix.Needs(t, "android/arm64")
	appDir, fromDir := androidPackageFixture(t, goExecutable(t, "android"))
	keystore := filepath.Join(t.TempDir(), "release.p12")
	writeTestCertificate(t, keystore, testWindowsKey(t))
	config := filepath.Join(appDir, "nsgo.yaml")
	data, err := os.ReadFile(config)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(config, append(data, []byte("sign:\n  keystore: "+keystore+"\n")...), 0o644); err != nil {
		t.Fatal(err)
	}
	t.Setenv("NSGO_KEYSTORE_PASSWORD", "secret")
	t.Chdir(t.TempDir())
	out, err := packageCommand(t.Context(), appDir, &packageOptions{target: "android_arm64", from: fromDir, exe: "hello"})
	if err != nil {
		t.Fatal(err)
	}
	if filepath.Base(out) != "hello-1.2.3-android-arm64.apk" {
		t.Errorf("wrote %s", out)
	}
	if data, err = os.ReadFile(out); err != nil {
		t.Fatal(err)
	}
	if !bytes.Contains(data, []byte("APK Sig Block 42")) {
		t.Error("the package is not signed")
	}
}

func TestPackageCommandAndroidRefuses(t *testing.T) {
	fullmatrix.Needs(t, "android/arm64", "linux/arm64")
	executable := goExecutable(t, "android")
	for _, tc := range []struct {
		name   string
		target string
		files  map[string]string
		want   string
	}{
		{"a Linux executable", "android_arm64", map[string]string{"hello": goExecutable(t, "linux")}, "GOOS=android"},
		{"another processor", "android_x64", nil, "EM_AARCH64"},
		{"no executable", "android_arm64", map[string]string{"hello": "#!/bin/sh"}, "not an executable"},
		{"Go's resolver alone", "android_arm64", map[string]string{"hello": executable + "net.(*Resolver).exchange"}, "nsgo_android_dns"},
		{"a file APKs have no place for", "android_arm64", map[string]string{"LICENSE": "text"}, "-from holds LICENSE"},
		{"a library for no Android", "android_arm64", map[string]string{"libother.so": "text"}, "not a shared library"},
		{"the executable's packaged name", "android_arm64", map[string]string{"libnsgo.so": "text"}, "-exe"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			appDir, fromDir := androidPackageFixture(t, executable)
			writeFiles(t, fromDir, tc.files)
			_, err := packageCommand(t.Context(), appDir, &packageOptions{target: tc.target, from: fromDir, exe: "hello", out: filepath.Join(t.TempDir(), "app.apk")})
			if err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("got err %v, want substring %q", err, tc.want)
			}
		})
	}

	// The resolver nsgo_android_dns points at the device's servers is what the check asks for.
	if err := checkAndroidExecutable([]byte(executable+"net.(*Resolver).exchange android.useDNS.func1"), "android_arm64"); err != nil {
		t.Error(err)
	}
}

func apkEntries(t *testing.T, data []byte) map[string]string {
	t.Helper()
	zr, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
	if err != nil {
		t.Fatal(err)
	}
	files := map[string]string{}
	for _, f := range zr.File {
		rc, err := f.Open()
		if err != nil {
			t.Fatal(err)
		}
		content, err := io.ReadAll(rc)
		rc.Close()
		if err != nil {
			t.Fatal(err)
		}
		files[f.Name] = string(content)
	}
	return files
}
