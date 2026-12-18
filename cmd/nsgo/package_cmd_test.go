package main

import (
	"bytes"
	"debug/pe"
	"encoding/binary"
	"flag"
	"image"
	"image/color"
	"image/png"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/nsgo-dev/nsgo/cmd/nsgo/windowsinstaller"
)

func writeTestICO(t *testing.T, path string) {
	t.Helper()
	img := image.NewNRGBA(image.Rect(0, 0, 32, 32))
	img.Set(0, 0, color.RGBA{R: 0x11, G: 0x22, B: 0x33, A: 0xff})
	var pngBuf bytes.Buffer
	if err := png.Encode(&pngBuf, img); err != nil {
		t.Fatal(err)
	}
	var ico bytes.Buffer
	binary.Write(&ico, binary.LittleEndian, [3]uint16{0, 1, 1})
	binary.Write(&ico, binary.LittleEndian, [4]uint8{32, 32, 0, 0})
	binary.Write(&ico, binary.LittleEndian, [2]uint16{1, 32})
	binary.Write(&ico, binary.LittleEndian, [2]uint32{uint32(pngBuf.Len()), 22})
	ico.Write(pngBuf.Bytes())
	if err := os.WriteFile(path, ico.Bytes(), 0o644); err != nil {
		t.Fatal(err)
	}
}

func writePackageFixture(t *testing.T) (appDir, fromDir, iconPath string) {
	t.Helper()
	root := t.TempDir()
	appDir = filepath.Join(root, "app")
	fromDir = filepath.Join(root, "payload")
	localesDir := filepath.Join(root, "locales")
	iconPath = filepath.Join(root, "app.ico")
	writeTestICO(t, iconPath)
	writeFiles(t, localesDir, map[string]string{
		"en.yaml":      "appName: Crychic\n",
		"zh-Hans.yaml": "appName: Crychic\n",
		"zh-Hant.yaml": "appName: Crychic\n",
	})
	writeFiles(t, appDir, map[string]string{
		"nsgo.yaml": "name: Crychic\nid: crychic.moe\ni18n:\n  dir: ../locales\n  source: en\n",
	})
	writeFiles(t, fromDir, map[string]string{
		"crychic.exe":             "synthetic windows executable",
		"LICENSE":                 "AGPL-3.0-or-later",
		"THIRD_PARTY_NOTICES.txt": "notices",
	})
	return appDir, fromDir, iconPath
}

func TestPackageCommandWindowsInstaller(t *testing.T) {
	appDir, fromDir, iconPath := writePackageFixture(t)
	// Packaging must work when outer Go tooling sets GOFLAGS=-mod=vendor and
	// when -from is read-only.
	t.Setenv("GOFLAGS", "-mod=vendor")
	if err := os.Chmod(fromDir, 0o555); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(fromDir, 0o755) })

	outPath := filepath.Join(t.TempDir(), "out", "crychic-setup.exe")
	fs := flag.NewFlagSet("package", flag.ContinueOnError)
	o := bindPackageFlags(fs)
	if err := fs.Parse([]string{
		"-target", "windows_x64",
		"-from", fromDir,
		"-exe", "crychic.exe",
		"-version", "canary-20261218.000000-abc1234",
		"-publisher", "Crychic Contributors",
		"-icon", iconPath,
		"-o", outPath,
	}); err != nil {
		t.Fatal(err)
	}
	got, err := packageCommand(t.Context(), appDir, o)
	if err != nil {
		t.Fatal(err)
	}
	if got != outPath {
		t.Fatalf("got path %q, want %q", got, outPath)
	}
	data, err := os.ReadFile(outPath)
	if err != nil {
		t.Fatal(err)
	}
	verifyInstallerPE(t, data)
	peFile, err := pe.NewFile(bytes.NewReader(data))
	if err != nil {
		t.Fatal(err)
	}
	defer peFile.Close()
	if peFile.Machine != pe.IMAGE_FILE_MACHINE_AMD64 {
		t.Fatalf("machine %#x, want AMD64", peFile.Machine)
	}
	_, res := decodeResources(t, peFile, peFile.Section(".rsrc").VirtualAddress)
	if len(res[resourceKey{rtGroupIcon, iconGroupID, langEnUS}]) == 0 {
		t.Fatal("installer missing group icon 1")
	}
	if len(res[resourceKey{rtVersion, 1, 0x0804}]) == 0 || len(res[resourceKey{rtVersion, 1, 0x0404}]) == 0 {
		t.Fatal("installer missing Chinese version tables from i18n catalogs")
	}

	zr, closer, err := windowsinstaller.OpenPayload(outPath)
	if err != nil {
		t.Fatal(err)
	}
	defer closer.Close()
	names := map[string]bool{}
	for _, f := range zr.File {
		names[f.Name] = true
		if f.Name == "Uninstall.exe" {
			rc, err := f.Open()
			if err != nil {
				t.Fatal(err)
			}
			uninstallData, err := io.ReadAll(rc)
			rc.Close()
			if err != nil {
				t.Fatal(err)
			}
			verifyInstallerPE(t, uninstallData)
		}
	}
	for _, want := range []string{"crychic.exe", "LICENSE", "THIRD_PARTY_NOTICES.txt", "Uninstall.exe"} {
		if !names[want] {
			t.Errorf("payload missing %q", want)
		}
	}
}

func TestPackageCommandWindowsArm64AndReproducible(t *testing.T) {
	appDir, fromDir, iconPath := writePackageFixture(t)
	t.Setenv("SOURCE_DATE_EPOCH", "1700000000")
	out1 := filepath.Join(t.TempDir(), "setup.exe")
	out2 := filepath.Join(t.TempDir(), "setup.exe")

	build := func(out string) []byte {
		fs := flag.NewFlagSet("package", flag.ContinueOnError)
		o := bindPackageFlags(fs)
		if err := fs.Parse([]string{
			"-target", "windows_arm64",
			"-from", fromDir,
			"-exe", "crychic.exe",
			"-version", "1.0.0",
			"-icon", iconPath,
			"-o", out,
		}); err != nil {
			t.Fatal(err)
		}
		if _, err := packageCommand(t.Context(), appDir, o); err != nil {
			t.Fatal(err)
		}
		data, err := os.ReadFile(out)
		if err != nil {
			t.Fatal(err)
		}
		return data
	}

	a := build(out1)
	// Change payload file mtime between runs; SOURCE_DATE_EPOCH must keep output identical.
	later := time.Unix(1800000000, 0)
	if err := os.Chtimes(filepath.Join(fromDir, "crychic.exe"), later, later); err != nil {
		t.Fatal(err)
	}
	b := build(out2)
	if !bytes.Equal(a, b) {
		t.Fatal("outputs with identical SOURCE_DATE_EPOCH and basename differ")
	}
	peFile, err := pe.NewFile(bytes.NewReader(a))
	if err != nil {
		t.Fatal(err)
	}
	defer peFile.Close()
	if peFile.Machine != pe.IMAGE_FILE_MACHINE_ARM64 {
		t.Fatalf("machine %#x, want ARM64", peFile.Machine)
	}
}

func TestPackageCommandValidation(t *testing.T) {
	appDir, fromDir, _ := writePackageFixture(t)
	regularFile := filepath.Join(t.TempDir(), "not-a-dir")
	if err := os.WriteFile(regularFile, []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}

	cases := []struct {
		name string
		opts packageOptions
		want string
	}{
		{name: "missing from", opts: packageOptions{target: "windows_x64"}, want: "-from is required"},
		{name: "from not dir", opts: packageOptions{target: "windows_x64", from: regularFile}, want: "not a directory"},
		{name: "unsupported target", opts: packageOptions{target: "linux_x64", from: fromDir}, want: "not supported"},
		{name: "exe with slash", opts: packageOptions{target: "windows_x64", from: fromDir, exe: "sub/app.exe"}, want: "must be a filename"},
		{name: "missing exe", opts: packageOptions{target: "windows_x64", from: fromDir, exe: "missing.exe"}, want: "no application executable"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			_, err := packageCommand(t.Context(), appDir, &tc.opts)
			if err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("got err %v, want substring %q", err, tc.want)
			}
		})
	}

	t.Run("invalid SOURCE_DATE_EPOCH", func(t *testing.T) {
		t.Setenv("SOURCE_DATE_EPOCH", "not-a-number")
		_, err := packageCommand(t.Context(), appDir, &packageOptions{
			target: "windows_x64",
			from:   fromDir,
			exe:    "crychic.exe",
			out:    filepath.Join(t.TempDir(), "setup.exe"),
		})
		if err == nil || !strings.Contains(err.Error(), "SOURCE_DATE_EPOCH") {
			t.Fatalf("got err %v, want SOURCE_DATE_EPOCH error", err)
		}
	})
}
