package harmony

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/nsgo-dev/nsgo/project"
)

func TestCommittedHostMatchesTemplates(t *testing.T) {
	stamp, err := os.ReadFile("host-templates.sha256")
	if err != nil {
		t.Fatal(err)
	}
	files, err := walk(templates, "templates")
	if err != nil {
		t.Fatal(err)
	}
	hash := sha256.New()
	for _, name := range files {
		// build.sh hashes the snapshot with find's exclusions: no file under a
		// hidden or underscore directory, which go:embed also leaves out.
		excluded := false
		for part := range strings.SplitSeq(name, "/") {
			if strings.HasPrefix(part, ".") || strings.HasPrefix(part, "_") {
				excluded = true
				break
			}
		}
		if excluded {
			continue
		}
		file := path.Join("templates", name)
		data, err := templates.ReadFile(file)
		if err != nil {
			t.Fatal(err)
		}
		io.WriteString(hash, file+"\x00")
		hash.Write(data)
		io.WriteString(hash, "\x00")
	}
	if got, want := strings.TrimSpace(string(stamp)), hex.EncodeToString(hash.Sum(nil)); got != want {
		t.Fatalf("HarmonyOS templates changed since the committed host was built. Run cmd/nsgo/harmony/host/build.sh with the API 26 SDK.")
	}
}

// sdkAvailable says the machine lacks the SDK when hvigorw is missing or no
// SDK path is set.
func TestSDKAvailableNeedsSDK(t *testing.T) {
	t.Setenv("PATH", t.TempDir())
	t.Setenv("OHOS_BASE_SDK_HOME", "")
	err := sdkAvailable()
	if !errors.Is(err, ErrNoSDK) {
		t.Fatalf("sdkAvailable() = %v, want ErrNoSDK", err)
	}
}

// hostKey names a host by its bundle, options and templates, so two ids or
// SDK/orientation overrides differ while default and floor settings repeat.
func TestHostKey(t *testing.T) {
	a, err := hostKey("com.example.one", Options{})
	if err != nil {
		t.Fatal(err)
	}
	b, err := hostKey("com.example.one", Options{MinSDK: 20, Permissions: []string{"ohos.permission.CAMERA"}})
	if err != nil {
		t.Fatal(err)
	}
	c, err := hostKey("com.example.two", Options{})
	if err != nil {
		t.Fatal(err)
	}
	minKey, err := hostKey("com.example.one", Options{MinSDK: 23})
	if err != nil {
		t.Fatal(err)
	}
	orientKey, err := hostKey("com.example.one", Options{Orientation: "landscape"})
	if err != nil {
		t.Fatal(err)
	}
	launchUpper, err := hostKey("com.example.one", Options{LaunchScreen: &LaunchScreen{
		Light: LaunchAppearance{Background: "#F5F1EA", Image: []byte("light")},
		Dark:  LaunchAppearance{Background: "#201C26", Image: []byte("dark")},
	}})
	if err != nil {
		t.Fatal(err)
	}
	launchLower, err := hostKey("com.example.one", Options{LaunchScreen: &LaunchScreen{
		Light: LaunchAppearance{Background: "#f5f1ea", Image: []byte("light")},
		Dark:  LaunchAppearance{Background: "#201c26", Image: []byte("dark")},
	}})
	if err != nil {
		t.Fatal(err)
	}
	launchDarkDiff, err := hostKey("com.example.one", Options{LaunchScreen: &LaunchScreen{
		Light: LaunchAppearance{Background: "#f5f1ea", Image: []byte("light")},
		Dark:  LaunchAppearance{Background: "#000000", Image: []byte("dark")},
	}})
	if err != nil {
		t.Fatal(err)
	}
	if a != b {
		t.Errorf("hostKey is not stable across floor defaults: %s != %s", a, b)
	}
	if a == c {
		t.Error("two bundles share a host key")
	}
	if a == minKey || a == orientKey || minKey == orientKey {
		t.Errorf("hostKey collided across options: base=%s min=%s orient=%s", a, minKey, orientKey)
	}
	if launchUpper != launchLower {
		t.Errorf("hostKey varied by hex color case: %s != %s", launchUpper, launchLower)
	}
	if a == launchUpper || launchUpper == launchDarkDiff {
		t.Errorf("hostKey did not vary across launch screen options: base=%s launch=%s darkDiff=%s", a, launchUpper, launchDarkDiff)
	}
	if len(a) != 32 {
		t.Errorf("hostKey length %d, want 32 hex digits", len(a))
	}
}

// materialize fills the host's placeholders, applies min_sdk and orientation
// overrides when set, and adds the page hvigor needs.
func TestMaterialize(t *testing.T) {
	dir := t.TempDir()
	if err := materialize(dir, "com.example.test", Options{}); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"build-profile.json5", "entry/src/main/module.json5", "AppScope/app.json5"} {
		data, err := os.ReadFile(filepath.Join(dir, filepath.FromSlash(name)))
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		if strings.Contains(string(data), "{{") {
			t.Errorf("%s keeps a placeholder: %s", name, data)
		}
	}
	app, err := os.ReadFile(filepath.Join(dir, "AppScope", "app.json5"))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(app), "com.example.test") {
		t.Errorf("app.json5 lacks the bundle: %s", app)
	}
	if _, err := os.Stat(filepath.Join(dir, "entry", "src", "main", "resources", "rawfile", "web", "index.html")); err != nil {
		t.Errorf("materialize did not write the page: %v", err)
	}
	readStaged := func(t *testing.T, root string) (compatible int, orientation string) {
		t.Helper()
		profileBytes, err := os.ReadFile(filepath.Join(root, "build-profile.json5"))
		if err != nil {
			t.Fatal(err)
		}
		var profile struct {
			App struct {
				Products []struct {
					CompatibleSDKVersion int `json:"compatibleSdkVersion"`
				} `json:"products"`
			} `json:"app"`
		}
		if err := json.Unmarshal(profileBytes, &profile); err != nil {
			t.Fatalf("build-profile.json5 is not JSON: %v\n%s", err, profileBytes)
		}
		moduleBytes, err := os.ReadFile(filepath.Join(root, "entry", "src", "main", "module.json5"))
		if err != nil {
			t.Fatal(err)
		}
		var mod struct {
			Module struct {
				Abilities []struct {
					Name        string `json:"name"`
					Orientation string `json:"orientation"`
				} `json:"abilities"`
			} `json:"module"`
		}
		if err := json.Unmarshal(moduleBytes, &mod); err != nil {
			t.Fatalf("module.json5 is not JSON: %v\n%s", err, moduleBytes)
		}
		for _, a := range mod.Module.Abilities {
			if a.Name == "EntryAbility" {
				orientation = a.Orientation
			}
		}
		return profile.App.Products[0].CompatibleSDKVersion, orientation
	}
	if compat, orient := readStaged(t, dir); compat != 20 || orient != "" {
		t.Fatalf("default materialize: compatibleSdkVersion=%d orientation=%q, want 20 and empty", compat, orient)
	}

	custom := t.TempDir()
	if err := materialize(custom, "com.example.custom", Options{MinSDK: 23, Orientation: "auto_rotation_landscape"}); err != nil {
		t.Fatal(err)
	}
	if compat, orient := readStaged(t, custom); compat != 23 || orient != "auto_rotation_landscape" {
		t.Fatalf("custom materialize: compatibleSdkVersion=%d orientation=%q, want 23 and auto_rotation_landscape", compat, orient)
	}

	for _, bad := range []Options{
		{MinSDK: 19},
		{MinSDK: 27},
		{Orientation: "Landscape"},
		{LaunchScreen: &LaunchScreen{Light: LaunchAppearance{Background: "red"}}},
		{LaunchScreen: &LaunchScreen{Dark: LaunchAppearance{Image: []byte("dark")}}},
	} {
		if err := materialize(t.TempDir(), "com.example.bad", bad); err == nil {
			t.Errorf("materialize accepted %+v", bad)
		}
	}

	launchDir := t.TempDir()
	if err := materialize(launchDir, "com.example.launch", Options{
		LaunchScreen: &LaunchScreen{
			Light: LaunchAppearance{Background: "#F5F1EA", Image: []byte("light-png")},
			Dark:  LaunchAppearance{Background: "#201C26", Image: []byte("dark-png")},
		},
	}); err != nil {
		t.Fatal(err)
	}
	readColor := func(rel string) string {
		t.Helper()
		data, err := os.ReadFile(filepath.Join(launchDir, "entry", "src", "main", filepath.FromSlash(rel)))
		if err != nil {
			t.Fatal(err)
		}
		var doc struct {
			Color []struct {
				Name  string `json:"name"`
				Value string `json:"value"`
			} `json:"color"`
		}
		if err := json.Unmarshal(data, &doc); err != nil {
			t.Fatalf("%s: %v\n%s", rel, err, data)
		}
		if len(doc.Color) != 1 || doc.Color[0].Name != launchBackgroundName {
			t.Fatalf("%s = %+v", rel, doc.Color)
		}
		return doc.Color[0].Value
	}
	if got := readColor("resources/base/element/color.json"); got != "#f5f1ea" {
		t.Errorf("base color = %q, want #f5f1ea", got)
	}
	if got := readColor("resources/dark/element/color.json"); got != "#201c26" {
		t.Errorf("dark color = %q, want #201c26", got)
	}
	for rel, want := range map[string]string{
		launchBaseImageFile: "light-png",
		launchDarkImageFile: "dark-png",
	} {
		got, err := os.ReadFile(filepath.Join(launchDir, "entry", "src", "main", filepath.FromSlash(rel)))
		if err != nil {
			t.Fatalf("%s: %v", rel, err)
		}
		if string(got) != want {
			t.Errorf("%s = %q, want %q", rel, got, want)
		}
	}
	modBytes, err := os.ReadFile(filepath.Join(launchDir, "entry", "src", "main", "module.json5"))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(modBytes), `"startWindowIcon": "$media:nsgo_launch_image"`) {
		t.Errorf("module.json5 did not update startWindowIcon:\n%s", modBytes)
	}
	if !strings.Contains(string(modBytes), `"icon": "$media:app_icon"`) {
		t.Errorf("module.json5 modified ability icon:\n%s", modBytes)
	}
	// Default materialize leaves dark resources and launch media out.
	for _, absent := range []string{
		"resources/dark/element/color.json",
		launchBaseImageFile,
		launchDarkImageFile,
	} {
		if _, err := os.Stat(filepath.Join(dir, "entry", "src", "main", filepath.FromSlash(absent))); !os.IsNotExist(err) {
			t.Errorf("default materialize unexpectedly created %s", absent)
		}
	}
}

// A cache directory counts as a host only when PackageWithHost can read it.
func TestHostComplete(t *testing.T) {
	dir := t.TempDir()
	if hostComplete(dir) {
		t.Fatal("an empty directory counts as a host")
	}
	for _, name := range []string{"module.json", "pack.info", "ets/modules.abc"} {
		p := filepath.Join(dir, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte("x"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	if !hostComplete(dir) {
		t.Fatal("a complete directory is not a host")
	}
}

// CompileHost reports ErrNoSDK before it builds anything when the machine has
// no SDK, and rejects invalid options first.
func TestCompileHostWithoutSDK(t *testing.T) {
	t.Setenv("PATH", t.TempDir())
	t.Setenv("OHOS_BASE_SDK_HOME", "")
	if _, err := CompileHost(context.Background(), "com.example.none", Options{}); !errors.Is(err, ErrNoSDK) {
		t.Fatalf("CompileHost() = %v, want ErrNoSDK", err)
	}
	if _, err := CompileHost(context.Background(), "com.example.none", Options{Orientation: "Landscape"}); err == nil || errors.Is(err, ErrNoSDK) {
		t.Fatalf("CompileHost(invalid orientation) = %v, want validation error", err)
	}
	if _, err := CompileHost(context.Background(), "com.example.none", Options{LaunchScreen: &LaunchScreen{Light: LaunchAppearance{Background: "invalid"}}}); err == nil || errors.Is(err, ErrNoSDK) {
		t.Fatalf("CompileHost(invalid launch_screen) = %v, want validation error", err)
	}
}

func TestOrientationsMatchSDKSchema(t *testing.T) {
	sdk := os.Getenv("OHOS_BASE_SDK_HOME")
	if sdk == "" {
		t.Skip("OHOS_BASE_SDK_HOME is not set")
	}
	matches, _ := filepath.Glob(filepath.Join(sdk, "*", "toolchains", "modulecheck", "module.json"))
	if len(matches) == 0 {
		t.Skip("no OpenHarmony modulecheck/module.json under OHOS_BASE_SDK_HOME")
	}
	data, err := os.ReadFile(matches[len(matches)-1])
	if err != nil {
		t.Fatal(err)
	}
	var schema struct {
		Properties struct {
			Module struct {
				Properties struct {
					Abilities struct {
						Items struct {
							Properties struct {
								Orientation struct {
									OneOf []struct {
										Enum []string `json:"enum"`
									} `json:"oneOf"`
								} `json:"orientation"`
							} `json:"properties"`
						} `json:"items"`
					} `json:"abilities"`
				} `json:"properties"`
			} `json:"module"`
		} `json:"properties"`
	}
	if err := json.Unmarshal(data, &schema); err != nil {
		t.Fatal(err)
	}
	var sdkEnum []string
	for _, branch := range schema.Properties.Module.Properties.Abilities.Items.Properties.Orientation.OneOf {
		if len(branch.Enum) > 0 {
			sdkEnum = branch.Enum
			break
		}
	}
	if len(sdkEnum) == 0 {
		t.Fatal("SDK module.json schema declared no abilities[].orientation enum")
	}
	got := slices.Sorted(slices.Values(project.HarmonyOrientations))
	want := slices.Sorted(slices.Values(sdkEnum))
	if !slices.Equal(got, want) {
		t.Fatalf("project.HarmonyOrientations = %v, SDK schema = %v", got, want)
	}
}
