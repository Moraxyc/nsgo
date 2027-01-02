package harmony_test

import (
	"archive/zip"
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/nsgo-dev/nsgo/cmd/nsgo/harmony"
	"github.com/nsgo-dev/nsgo/project"
)

// Package names the HAP for the app, keeps the host's entries and adds the
// web build under rawfile, the app's resources included.
func TestPackage(t *testing.T) {
	dir := t.TempDir()
	site := filepath.Join(dir, "web")
	if err := os.MkdirAll(filepath.Join(site, "chunks"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(site, "index.html"), []byte("<html>"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(site, "chunks", "a.js"), []byte("1"), 0o644); err != nil {
		t.Fatal(err)
	}
	// An "asset:" image reads its bytes from here.
	if err := os.MkdirAll(filepath.Join(site, "resources"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(site, "resources", "logo.png"), []byte("png"), 0o644); err != nil {
		t.Fatal(err)
	}

	hap, err := harmony.Package(dir, site, "Hello", "dev.oneo.nsgo.hello", "2.3.4", 7, harmony.Options{})
	if err != nil {
		t.Fatal(err)
	}
	zr, err := zip.OpenReader(hap)
	if err != nil {
		t.Fatal(err)
	}
	defer zr.Close()
	names := make([]string, len(zr.File))
	files := map[string][]byte{}
	for i, f := range zr.File {
		names[i] = f.Name
		rc, err := f.Open()
		if err != nil {
			t.Fatal(err)
		}
		data, err := io.ReadAll(rc)
		if err != nil {
			t.Fatal(err)
		}
		rc.Close()
		files[f.Name] = data
	}

	if names[0] != "module.json" {
		t.Errorf("first entry %q, want module.json", names[0])
	}
	for _, want := range []string{
		"resources/rawfile/web/index.html",
		"resources/rawfile/web/chunks/a.js",
		"resources/rawfile/web/resources/logo.png",
		"ets/modules.abc",
		"resources.index",
	} {
		if _, ok := files[want]; !ok {
			t.Errorf("missing %s", want)
		}
	}
	module := string(files["module.json"])
	// The app's id is padded into an equally long bundle name so the
	// committed bytecode serves it without a rebuild.
	if !strings.Contains(module, "\"bundleName\":\"dev.oneo.nsgo.hello.nsgohost") {
		t.Errorf("module.json did not name the app: %s", module)
	}
	for _, want := range []string{
		"\"versionName\":\"2.3.4\"",
		"\"versionCode\":7",
		"\"label\":\"Hello\"",
	} {
		if !strings.Contains(module, want) {
			t.Errorf("module.json lacks %s", want)
		}
	}
	if strings.Contains(module, "{{") || strings.Contains(string(files["pack.info"]), "0.0.0") {
		t.Error("host values left unpatched")
	}
	if strings.Contains(string(files["ets/modules.abc"]), "com.nsgo.host.placeholder") {
		t.Error("the host's placeholder bundle survived in the bytecode")
	}
	if _, ok := files["build.sh"]; ok {
		t.Error("the host's build script shipped in the HAP")
	}
}

// Package serves a different app from the same committed host: its id is
// padded to the same length, so the bytecode's module names stay valid.
func TestPackageServesAnotherBundle(t *testing.T) {
	dir := t.TempDir()
	site := filepath.Join(dir, "web")
	if err := os.MkdirAll(site, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(site, "index.html"), []byte("<html>"), 0o644); err != nil {
		t.Fatal(err)
	}
	hap, err := harmony.Package(dir, site, "Other", "com.example.other", "1.0.0", 1, harmony.Options{})
	if err != nil {
		t.Fatal(err)
	}
	zr, err := zip.OpenReader(hap)
	if err != nil {
		t.Fatal(err)
	}
	defer zr.Close()
	for _, f := range zr.File {
		if f.Name != "module.json" {
			continue
		}
		rc, err := f.Open()
		if err != nil {
			t.Fatal(err)
		}
		data, err := io.ReadAll(rc)
		rc.Close()
		if err != nil {
			t.Fatal(err)
		}
		if !strings.Contains(string(data), "\"bundleName\":\"com.example.other.nsgohost") {
			t.Errorf("module.json did not name the app: %s", data)
		}
	}
}

// Package refuses an id too long to fit the bytecode's fixed-length name.
func TestPackageRefusesLongBundle(t *testing.T) {
	dir := t.TempDir()
	site := filepath.Join(dir, "web")
	if err := os.MkdirAll(site, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(site, "index.html"), []byte("<html>"), 0o644); err != nil {
		t.Fatal(err)
	}
	long := strings.Repeat("a", 200)
	if _, err := harmony.Package(dir, site, "Long", long, "1.0.0", 1, harmony.Options{}); err == nil {
		t.Fatal("Package accepted a bundle name too long for the host")
	}
}

// PackageWithHost keeps the app's own bundle: the host was built for it, so
// the bytecode is not touched and module.json and pack.info keep the id.
func TestPackageWithHost(t *testing.T) {
	dir := t.TempDir()
	hostDir := filepath.Join(dir, "host")
	if err := os.MkdirAll(filepath.Join(hostDir, "ets"), 0o755); err != nil {
		t.Fatal(err)
	}
	write := func(name, data string) {
		t.Helper()
		if err := os.WriteFile(filepath.Join(hostDir, name), []byte(data), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	write("module.json", `{"app":{"bundleName":"com.example.exact","versionName":"0.0.0","versionCode":1,"label":"$string:app_name"}}`)
	write("pack.info", `{"summary":{"app":{"bundleName":"com.example.exact","version":{"code":1,"name":"0.0.0"}}}}`)
	write("resources.index", "index")
	write(filepath.Join("ets", "modules.abc"), "abc:com.example.exact")
	site := filepath.Join(dir, "web")
	if err := os.MkdirAll(site, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(site, "index.html"), []byte("<html>"), 0o644); err != nil {
		t.Fatal(err)
	}

	hap, err := harmony.PackageWithHost(dir, site, hostDir, "Exact", "com.example.exact", "2.0.0", 5, harmony.Options{})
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
	module := string(files["module.json"])
	if !strings.Contains(module, `"bundleName":"com.example.exact"`) {
		t.Errorf("module.json changed the bundle: %s", module)
	}
	if !strings.Contains(module, `"versionName":"2.0.0"`) || !strings.Contains(module, `"versionCode":5`) {
		t.Errorf("module.json lacks the app's version: %s", module)
	}
	if !strings.Contains(module, `"label":"Exact"`) {
		t.Errorf("module.json lacks the app's label: %s", module)
	}
	if got := string(files["ets/modules.abc"]); got != "abc:com.example.exact" {
		t.Errorf("bytecode changed: %q", got)
	}
	if !strings.Contains(string(files["pack.info"]), `"code":5,"name":"2.0.0"`) {
		t.Errorf("pack.info lacks the app's version: %s", files["pack.info"])
	}
}

// BundleOf returns the bundle the HAP installs as, padded without the SDK.
func TestBundleOf(t *testing.T) {
	dir := t.TempDir()
	site := filepath.Join(dir, "web")
	if err := os.MkdirAll(site, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(site, "index.html"), []byte("<html>"), 0o644); err != nil {
		t.Fatal(err)
	}
	hap, err := harmony.Package(dir, site, "Hello", "dev.example.hello", "1.0.0", 1, harmony.Options{})
	if err != nil {
		t.Fatal(err)
	}
	want, err := harmony.BundleName("dev.example.hello")
	if err != nil {
		t.Fatal(err)
	}
	got, err := harmony.BundleOf(hap)
	if err != nil {
		t.Fatal(err)
	}
	if got != want {
		t.Errorf("BundleOf = %q, want %q", got, want)
	}
}

// TestPackageDeclaresPermissions checks that an app's harmonyos permissions
// reach module.json beside the runtime's INTERNET: a prompt asks only for a
// permission the module declares, so one missing here answers denied forever.
func TestPackageDeclaresPermissions(t *testing.T) {
	dir := t.TempDir()
	site := filepath.Join(dir, "web")
	if err := os.MkdirAll(site, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(site, "index.html"), []byte("<html>"), 0o644); err != nil {
		t.Fatal(err)
	}
	hap, err := harmony.Package(dir, site, "Perms", "dev.example.perms", "1.0.0", 1,
		harmony.Options{Permissions: []string{"ohos.permission.CAMERA", "ohos.permission.MICROPHONE"}})
	if err != nil {
		t.Fatal(err)
	}
	zr, err := zip.OpenReader(hap)
	if err != nil {
		t.Fatal(err)
	}
	defer zr.Close()
	for _, f := range zr.File {
		if f.Name != "module.json" {
			continue
		}
		rc, err := f.Open()
		if err != nil {
			t.Fatal(err)
		}
		data, err := io.ReadAll(rc)
		rc.Close()
		if err != nil {
			t.Fatal(err)
		}
		for _, want := range []string{`"ohos.permission.INTERNET"`, `"ohos.permission.CAMERA"`, `"ohos.permission.MICROPHONE"`,
			`"usedScene"`, `"reason":"$string:app_name"`} {
			if !strings.Contains(string(data), want) {
				t.Errorf("module.json has no %s: %s", want, data)
			}
		}
		return
	}
	t.Fatal("the HAP has no module.json")
}

// TestPackageEscapesAppText checks that an app name with JSON syntax makes a
// module.json and pack.info that still parse.
func TestPackageEscapesAppText(t *testing.T) {
	dir := t.TempDir()
	site := filepath.Join(dir, "web")
	if err := os.MkdirAll(site, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(site, "index.html"), []byte("<html>"), 0o644); err != nil {
		t.Fatal(err)
	}
	name := `My "App" $1`
	hap, err := harmony.Package(dir, site, name, "dev.example.quotes", "1.0.0", 1, harmony.Options{})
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
	var module struct {
		App struct {
			Label       string `json:"label"`
			VersionName string `json:"versionName"`
		} `json:"app"`
	}
	if err := json.Unmarshal(files["module.json"], &module); err != nil {
		t.Fatalf("module.json is not JSON: %v\n%s", err, files["module.json"])
	}
	if module.App.Label != name || module.App.VersionName != "1.0.0" {
		t.Errorf("module.json names %q %q, want %q 1.0.0", module.App.Label, module.App.VersionName, name)
	}
	var pack struct {
		Summary struct {
			App struct {
				Version struct {
					Name string `json:"name"`
				} `json:"version"`
			} `json:"app"`
		} `json:"summary"`
	}
	if err := json.Unmarshal(files["pack.info"], &pack); err != nil {
		t.Fatalf("pack.info is not JSON: %v\n%s", err, files["pack.info"])
	}
	if pack.Summary.App.Version.Name != "1.0.0" {
		t.Errorf("pack.info names version %q, want 1.0.0", pack.Summary.App.Version.Name)
	}
}

func readHAPConfigs(t *testing.T, hap string) (minAPI, compatible, target int, orientation string, extHasOrientation bool) {
	t.Helper()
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
	var module struct {
		App struct {
			MinAPIVersion int `json:"minAPIVersion"`
		} `json:"app"`
		Module struct {
			Abilities []struct {
				Name        string `json:"name"`
				Orientation string `json:"orientation"`
			} `json:"abilities"`
			ExtensionAbilities []map[string]any `json:"extensionAbilities"`
		} `json:"module"`
	}
	if err := json.Unmarshal(files["module.json"], &module); err != nil {
		t.Fatalf("module.json is not JSON: %v\n%s", err, files["module.json"])
	}
	for _, a := range module.Module.Abilities {
		if a.Name == "EntryAbility" {
			orientation = a.Orientation
		}
	}
	for _, ext := range module.Module.ExtensionAbilities {
		if _, ok := ext["orientation"]; ok {
			extHasOrientation = true
		}
	}
	var pack struct {
		Summary struct {
			Modules []struct {
				APIVersion struct {
					Compatible int `json:"compatible"`
					Target     int `json:"target"`
				} `json:"apiVersion"`
			} `json:"modules"`
		} `json:"summary"`
	}
	if err := json.Unmarshal(files["pack.info"], &pack); err != nil {
		t.Fatalf("pack.info is not JSON: %v\n%s", err, files["pack.info"])
	}
	if len(pack.Summary.Modules) == 0 {
		t.Fatalf("pack.info has no modules: %s", files["pack.info"])
	}
	return module.App.MinAPIVersion, pack.Summary.Modules[0].APIVersion.Compatible, pack.Summary.Modules[0].APIVersion.Target, orientation, extHasOrientation
}

func TestPackageMinSDKAndOrientation(t *testing.T) {
	dir := t.TempDir()
	site := filepath.Join(dir, "web")
	if err := os.MkdirAll(site, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(site, "index.html"), []byte("<html>"), 0o644); err != nil {
		t.Fatal(err)
	}

	// Default options preserve the committed host's API 20 floor and omit EntryAbility's orientation.
	defaultHAP, err := harmony.Package(t.TempDir(), site, "Default", "dev.example.def", "1.0.0", 1, harmony.Options{})
	if err != nil {
		t.Fatal(err)
	}
	minAPI, compat, target, orient, extOrient := readHAPConfigs(t, defaultHAP)
	if minAPI != 20 || compat != 20 || target != 26 || orient != "" || extOrient {
		t.Fatalf("default HAP: minAPI=%d compat=%d target=%d orient=%q extOrient=%v", minAPI, compat, target, orient, extOrient)
	}

	// Configured options raise minAPIVersion and apiVersion.compatible and set EntryAbility's orientation.
	customDir := t.TempDir()
	customHAP, err := harmony.Package(customDir, site, `My "Game" & More`, "dev.example.game", "1.2.0", 3, harmony.Options{
		Permissions: []string{"ohos.permission.MICROPHONE"},
		MinSDK:      23,
		Orientation: "landscape",
	})
	if err != nil {
		t.Fatal(err)
	}
	minAPI, compat, target, orient, extOrient = readHAPConfigs(t, customHAP)
	if minAPI != 23 || compat != 23 || target != 26 || orient != "landscape" || extOrient {
		t.Fatalf("custom HAP: minAPI=%d compat=%d target=%d orient=%q extOrient=%v", minAPI, compat, target, orient, extOrient)
	}
	wantBundle, err := harmony.BundleName("dev.example.game")
	if err != nil {
		t.Fatal(err)
	}
	if gotBundle, err := harmony.BundleOf(customHAP); err != nil || gotBundle != wantBundle {
		t.Fatalf("BundleOf = %q, %v; want %q", gotBundle, err, wantBundle)
	}

	// PackageWithHost updates both a host without orientation and a host that already declared one.
	hostDir := filepath.Join(dir, "host")
	if err := os.MkdirAll(filepath.Join(hostDir, "ets"), 0o755); err != nil {
		t.Fatal(err)
	}
	for _, prior := range []string{"", `"orientation":"portrait",`} {
		if err := os.WriteFile(filepath.Join(hostDir, "module.json"), []byte(
			`{"app":{"bundleName":"com.example.exact","minAPIVersion":20,"targetAPIVersion":26,"versionName":"0.0.0","versionCode":1,"label":"$string:app_name"},"module":{"abilities":[{`+prior+`"name":"EntryAbility","exported":true}],"extensionAbilities":[{"name":"EntryFormAbility","type":"form"}],"requestPermissions":[{"name":"ohos.permission.INTERNET"}]}}`,
		), 0o644); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(hostDir, "pack.info"), []byte(
			`{"summary":{"app":{"bundleName":"com.example.exact","version":{"code":1,"name":"0.0.0"}},"modules":[{"apiVersion":{"compatible":20,"releaseType":"Release","target":26}}]}}`,
		), 0o644); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(hostDir, "resources.index"), []byte("index"), 0o644); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(hostDir, "ets", "modules.abc"), []byte("abc"), 0o644); err != nil {
			t.Fatal(err)
		}
		exactHAP, err := harmony.PackageWithHost(t.TempDir(), site, hostDir, "Exact", "com.example.exact", "1.0.0", 1, harmony.Options{
			MinSDK:      24,
			Orientation: "auto_rotation_landscape",
		})
		if err != nil {
			t.Fatalf("prior %q: %v", prior, err)
		}
		minAPI, compat, target, orient, extOrient = readHAPConfigs(t, exactHAP)
		if minAPI != 24 || compat != 24 || target != 26 || orient != "auto_rotation_landscape" || extOrient {
			t.Fatalf("prior %q: minAPI=%d compat=%d target=%d orient=%q extOrient=%v", prior, minAPI, compat, target, orient, extOrient)
		}
	}

	for _, orientation := range project.HarmonyOrientations {
		hapPath, err := harmony.Package(t.TempDir(), site, "Orient", "dev.example.orient", "1.0.0", 1, harmony.Options{Orientation: orientation})
		if err != nil {
			t.Fatalf("orientation %s: %v", orientation, err)
		}
		if _, _, _, got, _ := readHAPConfigs(t, hapPath); got != orientation {
			t.Errorf("orientation %s packaged as %q", orientation, got)
		}
	}

	for _, bad := range []harmony.Options{
		{MinSDK: -1},
		{MinSDK: 19},
		{MinSDK: 27},
		{Orientation: "Landscape"},
		{Orientation: "sensorLandscape"},
		{LaunchScreen: &harmony.LaunchScreen{Light: harmony.LaunchAppearance{Background: "red"}}},
		{LaunchScreen: &harmony.LaunchScreen{Light: harmony.LaunchAppearance{Background: "#14A7CD80"}}},
		{LaunchScreen: &harmony.LaunchScreen{Light: harmony.LaunchAppearance{Background: "#14A7CD"}, Dark: harmony.LaunchAppearance{Background: "xyz"}}},
		{LaunchScreen: &harmony.LaunchScreen{Dark: harmony.LaunchAppearance{Image: []byte("dark")}}},
	} {
		if _, err := harmony.Package(t.TempDir(), site, "Bad", "dev.example.bad", "1.0.0", 1, bad); err == nil {
			t.Errorf("Package accepted %+v", bad)
		}
		if _, err := harmony.PackageWithHost(t.TempDir(), site, hostDir, "Bad", "dev.example.exact", "1.0.0", 1, bad); err == nil {
			t.Errorf("PackageWithHost accepted %+v", bad)
		}
	}
}

func TestPackageLaunchScreen(t *testing.T) {
	dir := t.TempDir()
	site := filepath.Join(dir, "web")
	if err := os.MkdirAll(site, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(site, "index.html"), []byte("<html>"), 0o644); err != nil {
		t.Fatal(err)
	}

	readHAP := func(t *testing.T, hap string) ([]string, map[string][]byte) {
		t.Helper()
		zr, err := zip.OpenReader(hap)
		if err != nil {
			t.Fatal(err)
		}
		defer zr.Close()
		names := make([]string, 0, len(zr.File))
		files := make(map[string][]byte, len(zr.File))
		for _, f := range zr.File {
			if _, dup := files[f.Name]; dup {
				t.Errorf("duplicate HAP entry %s", f.Name)
			}
			names = append(names, f.Name)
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
		return names, files
	}

	parseAbility := func(t *testing.T, data []byte) (appIcon, abilityIcon, startIcon string, startIconID uint32, startBg string, startBgID uint32) {
		t.Helper()
		var mod struct {
			App struct {
				Icon string `json:"icon"`
			} `json:"app"`
			Module struct {
				Abilities []struct {
					Name                    string `json:"name"`
					Icon                    string `json:"icon"`
					StartWindowIcon         string `json:"startWindowIcon"`
					StartWindowIconID       uint32 `json:"startWindowIconId"`
					StartWindowBackground   string `json:"startWindowBackground"`
					StartWindowBackgroundID uint32 `json:"startWindowBackgroundId"`
				} `json:"abilities"`
			} `json:"module"`
		}
		if err := json.Unmarshal(data, &mod); err != nil {
			t.Fatalf("module.json: %v\n%s", err, data)
		}
		for _, a := range mod.Module.Abilities {
			if a.Name == "EntryAbility" {
				return mod.App.Icon, a.Icon, a.StartWindowIcon, a.StartWindowIconID, a.StartWindowBackground, a.StartWindowBackgroundID
			}
		}
		t.Fatal("module.json has no EntryAbility")
		return "", "", "", 0, "", 0
	}

	t.Run("background and image with dark overrides", func(t *testing.T) {
		hap, err := harmony.Package(t.TempDir(), site, "Splash", "dev.example.splash", "1.0.0", 1, harmony.Options{
			LaunchScreen: &harmony.LaunchScreen{
				Light: harmony.LaunchAppearance{Background: "#F5F1EA", Image: []byte("light-png")},
				Dark:  harmony.LaunchAppearance{Background: "#201C26", Image: []byte("dark-png")},
			},
		})
		if err != nil {
			t.Fatal(err)
		}
		names, files := readHAP(t, hap)
		if names[0] != "module.json" || names[1] != "resources.index" {
			t.Errorf("HAP entry order starts with %v, want module.json then resources.index", names[:min(3, len(names))])
		}
		appIcon, abIcon, startIcon, startIconID, startBg, startBgID := parseAbility(t, files["module.json"])
		if appIcon != "$media:app_icon" || abIcon != "$media:app_icon" {
			t.Errorf("launcher icons changed: app=%q ability=%q", appIcon, abIcon)
		}
		if startIcon != "$media:nsgo_launch_image" || startIconID != 0x01000005 {
			t.Errorf("startWindowIcon = (%q, %#x), want ($media:nsgo_launch_image, 0x01000005)", startIcon, startIconID)
		}
		if startBg != "$color:start_window_background" || startBgID != 0x01000002 {
			t.Errorf("startWindowBackground = (%q, %#x), want ($color:start_window_background, 0x01000002)", startBg, startBgID)
		}
		if string(files["resources/base/media/nsgo_launch_image.png"]) != "light-png" {
			t.Errorf("base media = %q", files["resources/base/media/nsgo_launch_image.png"])
		}
		if string(files["resources/dark/media/nsgo_launch_image.png"]) != "dark-png" {
			t.Errorf("dark media = %q", files["resources/dark/media/nsgo_launch_image.png"])
		}
		idx := string(files["resources.index"])
		for _, want := range []string{"#f5f1ea", "#201c26", "entry/resources/base/media/nsgo_launch_image.png", "entry/resources/dark/media/nsgo_launch_image.png"} {
			if !strings.Contains(idx, want) {
				t.Errorf("resources.index missing %q", want)
			}
		}

		// Re-packaging an already-built host via PackageWithHost replaces existing launch assets without duplicating entries.
		hostDir := t.TempDir()
		for name, data := range files {
			if strings.HasPrefix(name, "resources/rawfile/") {
				continue
			}
			p := filepath.Join(hostDir, filepath.FromSlash(name))
			if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(p, data, 0o644); err != nil {
				t.Fatal(err)
			}
		}
		hap2, err := harmony.PackageWithHost(t.TempDir(), site, hostDir, "Splash", "dev.example.splash", "1.0.0", 1, harmony.Options{
			LaunchScreen: &harmony.LaunchScreen{
				Light: harmony.LaunchAppearance{Background: "#102030", Image: []byte("light-only")},
			},
		})
		if err != nil {
			t.Fatal(err)
		}
		_, files2 := readHAP(t, hap2)
		if string(files2["resources/base/media/nsgo_launch_image.png"]) != "light-only" {
			t.Errorf("repackaged base media = %q", files2["resources/base/media/nsgo_launch_image.png"])
		}
		if _, ok := files2["resources/dark/media/nsgo_launch_image.png"]; ok {
			t.Error("stale dark launch media survived repackaging")
		}
		idx2 := string(files2["resources.index"])
		if !strings.Contains(idx2, "#102030") || strings.Contains(idx2, "#201c26") {
			t.Error("repackaged resources.index did not update launch colors cleanly")
		}
	})

	t.Run("background only keeps default startWindowIcon", func(t *testing.T) {
		hap, err := harmony.Package(t.TempDir(), site, "ColorOnly", "dev.example.color", "1.0.0", 1, harmony.Options{
			LaunchScreen: &harmony.LaunchScreen{
				Light: harmony.LaunchAppearance{Background: "#14A7CD"},
				Dark:  harmony.LaunchAppearance{Background: "#0A1020"},
			},
		})
		if err != nil {
			t.Fatal(err)
		}
		_, files := readHAP(t, hap)
		_, _, startIcon, startIconID, startBg, startBgID := parseAbility(t, files["module.json"])
		if startIcon != "$media:app_icon" || startIconID != 0x01000001 {
			t.Errorf("background-only changed startWindowIcon to (%q, %#x)", startIcon, startIconID)
		}
		if startBg != "$color:start_window_background" || startBgID != 0x01000002 {
			t.Errorf("startWindowBackground = (%q, %#x)", startBg, startBgID)
		}
		if _, ok := files["resources/base/media/nsgo_launch_image.png"]; ok {
			t.Error("background-only wrote a launch image file")
		}
		idx := string(files["resources.index"])
		if !strings.Contains(idx, "#14a7cd") || !strings.Contains(idx, "#0a1020") {
			t.Error("resources.index missing configured light/dark backgrounds")
		}
	})
}
