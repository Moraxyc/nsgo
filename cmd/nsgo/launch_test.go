package main

import (
	"archive/zip"
	"bytes"
	"context"
	"encoding/json"
	"image"
	"image/color"
	"image/draw"
	"image/png"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestLaunchScreenConfig(t *testing.T) {
	dir := t.TempDir()
	config := filepath.Join(dir, "nsgo.yaml")
	writeLaunchPNG(t, filepath.Join(dir, "art", "logo.png"), 8, 8)
	writeLaunchPNG(t, filepath.Join(dir, "logo.png"), 8, 8)
	for _, tc := range []struct {
		yaml string
		err  string
	}{
		{"", ""},
		{`launch_screen: {background: "#14A7CD", image: art/logo.png, dark: {background: "#000000"}}`, ""},
		{`launch_screen: {background: "#14A7CD80"}`, "launch_screen.background"},
		{`launch_screen: {image: logo.png, dark: {background: "#FF00FF"}}`, "launch_screen.dark"},
		{`launch_screen: {background: "#FF00FF", dark: {background: xyz}}`, "launch_screen.dark.background"},
		{`launch_screen: {}`, "needs a background or image"},
	} {
		if err := os.WriteFile(config, []byte("name: App\n"+tc.yaml+"\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		p, err := load(dir)
		if tc.err != "" {
			if err == nil || !strings.Contains(err.Error(), tc.err) {
				t.Errorf("load %s = %v, want %s", tc.yaml, err, tc.err)
			}
			continue
		}
		if err != nil {
			t.Fatal(err)
		}
		if tc.yaml == "" {
			if p.LaunchScreen != nil {
				t.Fatal("an app without launch_screen configured a screen")
			}
			continue
		}
		s := p.LaunchScreen
		if s.Color() != 0xff14a7cd || s.Dark.Color() != 0xff000000 || s.Image != filepath.Join(dir, "art", "logo.png") || s.Dark.Image != "" {
			t.Errorf("launch screen = %+v", s)
		}
		var plist bytes.Buffer
		if err := iosPlist.Execute(&plist, p); err != nil {
			t.Fatal(err)
		}
		for _, key := range []string{"UILaunchScreen", "UIColorName", "NSGoLaunchBackground", "UIImageName", "NSGoLaunchImage"} {
			if !strings.Contains(plist.String(), key) {
				t.Errorf("iOS Info.plist is missing %s", key)
			}
		}
		plist.Reset()
		if err := tvosPlist.Execute(&plist, p); err != nil {
			t.Fatal(err)
		}
		if !strings.Contains(plist.String(), "<key>UILaunchScreen</key><dict/>") || strings.Contains(plist.String(), "NSGoLaunch") {
			t.Error("the phone launch configuration reached tvOS")
		}
	}
}

func TestLaunchScreenLeavesAppleInfoKey(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "nsgo.yaml"), []byte("name: App\napple:\n  info:\n    UILaunchScreen: {}\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	p, err := load(dir)
	if err != nil {
		t.Fatal(err)
	}
	var plist bytes.Buffer
	if err := iosPlist.Execute(&plist, p); err != nil {
		t.Fatal(err)
	}
	if n := strings.Count(plist.String(), "<key>UILaunchScreen</key>"); n != 1 {
		t.Errorf("iOS Info.plist has %d UILaunchScreen keys, want apple.info's only", n)
	}
}

func TestLaunchImagePreservesAspectRatio(t *testing.T) {
	source := image.NewNRGBA(image.Rect(0, 0, 4, 2))
	red := color.NRGBA{R: 255, A: 255}
	draw.Draw(source, source.Bounds(), image.NewUniform(red), image.Point{}, draw.Src)
	got, err := png.Decode(bytes.NewReader(launchPNG(source, 12, 8)))
	if err != nil {
		t.Fatal(err)
	}
	for _, pt := range []image.Point{{2, 4}, {9, 7}} {
		if pixel := color.NRGBAModel.Convert(got.At(pt.X, pt.Y)); pixel != red {
			t.Errorf("pixel at %v = %v, want %v", pt, pixel, red)
		}
	}
	for _, pt := range []image.Point{{1, 4}, {2, 3}, {10, 7}, {9, 8}} {
		if _, _, _, a := got.At(pt.X, pt.Y).RGBA(); a != 0 {
			t.Errorf("pixel at %v is opaque", pt)
		}
	}
}

func TestHarmonyLaunchScreen(t *testing.T) {
	dir := t.TempDir()
	lightPath := filepath.Join(dir, "light.png")
	darkPath := filepath.Join(dir, "dark.png")
	writeSolidPNG := func(path string, w, h int, c color.NRGBA) {
		t.Helper()
		img := image.NewNRGBA(image.Rect(0, 0, w, h))
		draw.Draw(img, img.Bounds(), image.NewUniform(c), image.Point{}, draw.Src)
		f, err := os.Create(path)
		if err != nil {
			t.Fatal(err)
		}
		if err := png.Encode(f, img); err != nil {
			f.Close()
			t.Fatal(err)
		}
		if err := f.Close(); err != nil {
			t.Fatal(err)
		}
	}
	red := color.NRGBA{R: 255, A: 255}
	blue := color.NRGBA{B: 255, A: 255}
	writeSolidPNG(lightPath, 400, 200, red)
	writeSolidPNG(darkPath, 200, 400, blue)

	t.Run("automatic appearance emits light and dark assets in HAP", func(t *testing.T) {
		if err := os.WriteFile(filepath.Join(dir, "nsgo.yaml"), []byte(
			"name: App\nid: dev.example.launch\nbuild:\n  harmonyos_bundles: padded\nlaunch_screen:\n  background: \"#F5F1EA\"\n  image: light.png\n  dark:\n    background: \"#201C26\"\n    image: dark.png\n",
		), 0o644); err != nil {
			t.Fatal(err)
		}
		p, err := load(dir)
		if err != nil {
			t.Fatal(err)
		}
		site := t.TempDir()
		if err := os.WriteFile(filepath.Join(site, "index.html"), []byte("<html>"), 0o644); err != nil {
			t.Fatal(err)
		}
		hap, err := buildHarmonyHAP(context.Background(), p, t.TempDir(), site, 1)
		if err != nil {
			t.Fatal(err)
		}
		zr, err := zip.OpenReader(hap)
		if err != nil {
			t.Fatal(err)
		}
		defer zr.Close()
		files := map[string][]byte{}
		for _, f := range zr.File {
			rc, err := f.Open()
			if err != nil {
				t.Fatal(err)
			}
			data, err := io.ReadAll(rc)
			rc.Close()
			if err != nil {
				t.Fatal(err)
			}
			files[f.Name] = data
		}
		var mod struct {
			Module struct {
				Abilities []struct {
					Name                  string `json:"name"`
					StartWindowIcon       string `json:"startWindowIcon"`
					StartWindowIconID     uint32 `json:"startWindowIconId"`
					StartWindowBackground string `json:"startWindowBackground"`
				} `json:"abilities"`
			} `json:"module"`
		}
		if err := json.Unmarshal(files["module.json"], &mod); err != nil {
			t.Fatal(err)
		}
		if len(mod.Module.Abilities) == 0 || mod.Module.Abilities[0].StartWindowIcon != "$media:nsgo_launch_image" ||
			mod.Module.Abilities[0].StartWindowIconID == 0 || mod.Module.Abilities[0].StartWindowBackground != "$color:start_window_background" {
			t.Fatalf("unexpected EntryAbility launch config: %+v", mod.Module.Abilities)
		}
		for _, tc := range []struct {
			entry string
			want  color.NRGBA
		}{
			{"resources/base/media/nsgo_launch_image.png", red},
			{"resources/dark/media/nsgo_launch_image.png", blue},
		} {
			img, err := png.Decode(bytes.NewReader(files[tc.entry]))
			if err != nil {
				t.Fatalf("%s: %v", tc.entry, err)
			}
			if b := img.Bounds(); b.Dx() != harmonyLaunchImageSize || b.Dy() != harmonyLaunchImageSize {
				t.Errorf("%s size = %v, want %dx%d", tc.entry, b.Size(), harmonyLaunchImageSize, harmonyLaunchImageSize)
			}
			if got := color.NRGBAModel.Convert(img.At(harmonyLaunchImageSize/2, harmonyLaunchImageSize/2)); got != tc.want {
				t.Errorf("%s center pixel = %v, want %v", tc.entry, got, tc.want)
			}
		}
		idx := string(files["resources.index"])
		if !strings.Contains(idx, "#f5f1ea") || !strings.Contains(idx, "#201c26") {
			t.Error("HAP resources.index missing light/dark launch backgrounds")
		}
	})

	t.Run("image only defaults dark background to black", func(t *testing.T) {
		if err := os.WriteFile(filepath.Join(dir, "nsgo.yaml"), []byte(
			"name: App\nid: dev.example.launch\nlaunch_screen:\n  image: light.png\n",
		), 0o644); err != nil {
			t.Fatal(err)
		}
		p, err := load(dir)
		if err != nil {
			t.Fatal(err)
		}
		ls, err := p.harmonyLaunchScreen()
		if err != nil {
			t.Fatal(err)
		}
		if ls.Light.Background != "" || ls.Dark.Background != "#000000" || len(ls.Light.Image) == 0 || len(ls.Dark.Image) != 0 {
			t.Fatalf("harmonyLaunchScreen(image only) = %+v", ls)
		}
	})

	t.Run("pinned appearance selects single launch variant", func(t *testing.T) {
		for _, tc := range []struct {
			appearance string
			wantBg     string
			wantCenter color.NRGBA
		}{
			{"dark", "#201c26", blue},
			{"light", "#f5f1ea", red},
		} {
			if err := os.WriteFile(filepath.Join(dir, "nsgo.yaml"), []byte(
				"name: App\nid: dev.example.launch\nappearance: "+tc.appearance+"\nlaunch_screen:\n  background: \"#F5F1EA\"\n  image: light.png\n  dark:\n    background: \"#201C26\"\n    image: dark.png\n",
			), 0o644); err != nil {
				t.Fatal(err)
			}
			p, err := load(dir)
			if err != nil {
				t.Fatal(err)
			}
			ls, err := p.harmonyLaunchScreen()
			if err != nil {
				t.Fatal(err)
			}
			if ls.Light.Background != tc.wantBg || ls.Dark.Background != "" || len(ls.Dark.Image) != 0 {
				t.Errorf("appearance %s: got light=%q dark=(%q, %d bytes)", tc.appearance, ls.Light.Background, ls.Dark.Background, len(ls.Dark.Image))
			}
			img, err := png.Decode(bytes.NewReader(ls.Light.Image))
			if err != nil {
				t.Fatal(err)
			}
			if got := color.NRGBAModel.Convert(img.At(harmonyLaunchImageSize/2, harmonyLaunchImageSize/2)); got != tc.wantCenter {
				t.Errorf("appearance %s center pixel = %v, want %v", tc.appearance, got, tc.wantCenter)
			}
		}
	})
}
