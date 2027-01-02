//go:build darwin && !ios && !nsgo_steam && !nsgo_noupdates

package macos

import (
	"bytes"
	"encoding/binary"
	"image"
	"image/color"
	"image/draw"
	"image/png"
	"os"
	"path/filepath"
	"testing"
)

// An app bundle's own icon is read, and AppKit's generic one for a bundle without is not.
func TestBundleIconIsTheBundlesOwn(t *testing.T) {
	loadAppKit()
	side := image.Rect(0, 0, 256, 256)
	src := image.NewNRGBA(side)
	draw.Draw(src, side, image.NewUniform(color.NRGBA{R: 220, G: 30, B: 40, A: 255}), image.Point{}, draw.Src)
	var icon bytes.Buffer
	if err := png.Encode(&icon, src); err != nil {
		t.Fatal(err)
	}
	// An .icns of one PNG of 256 pixels.
	icns := []byte("icns")
	icns = binary.BigEndian.AppendUint32(icns, uint32(16+icon.Len()))
	icns = append(icns, "ic08"...)
	icns = binary.BigEndian.AppendUint32(icns, uint32(8+icon.Len()))
	icns = append(icns, icon.Bytes()...)

	bundle := func(name, iconKey string) string {
		path := filepath.Join(t.TempDir(), name+".app")
		for file, data := range map[string]string{
			"Contents/Info.plist":             `<?xml version="1.0" encoding="UTF-8"?><plist version="1.0"><dict><key>CFBundlePackageType</key><string>APPL</string><key>CFBundleIdentifier</key><string>dev.nsgo.icontest.` + name + `</string><key>CFBundleExecutable</key><string>app</string>` + iconKey + `</dict></plist>`,
			"Contents/MacOS/app":              "#!/bin/sh\n",
			"Contents/Resources/AppIcon.icns": string(icns),
		} {
			file = filepath.Join(path, file)
			if err := os.MkdirAll(filepath.Dir(file), 0o755); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(file, []byte(data), 0o755); err != nil {
				t.Fatal(err)
			}
		}
		return path
	}

	// bundleIcon goes to the main thread itself, as on the goroutine that reads it for the update window.
	read := func(path string) (data []byte) {
		onMain(func() { data = bundleIcon(path) })
		return data
	}
	data := read(bundle("with", "<key>CFBundleIconFile</key><string>AppIcon</string>"))
	img, err := png.Decode(bytes.NewReader(data))
	if err != nil {
		t.Fatalf("the bundle's icon is no PNG: %d bytes, %v", len(data), err)
	}
	if w, h := img.Bounds().Dx(), img.Bounds().Dy(); w < packagedIconSize || h != w {
		t.Errorf("the icon is %dx%d, want a square of at least %d", w, h, packagedIconSize)
	}
	r, g, b, _ := img.At(img.Bounds().Dx()/2, img.Bounds().Dy()/2).RGBA()
	if r>>8 < 150 || g>>8 > 110 || b>>8 > 110 {
		t.Errorf("the icon's middle is %d,%d,%d, want the bundle's red", r>>8, g>>8, b>>8)
	}
	if data := read(bundle("without", "")); data != nil {
		t.Errorf("a bundle without an icon gave %d bytes, want none", len(data))
	}
	if data := read(filepath.Join(t.TempDir(), "missing.app")); data != nil {
		t.Errorf("a missing bundle gave %d bytes, want none", len(data))
	}
}
