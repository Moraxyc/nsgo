package main

import (
	"context"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"

	"go.yaml.in/yaml/v3"

	projectcfg "github.com/nsgo-dev/nsgo/project"
)

// iosDeviceCases are apple.devices' values with the UIDeviceFamily, the project's TARGETED_DEVICE_FAMILY and actool's idioms they stand for.
var iosDeviceCases = []struct {
	name, yaml string
	family     []any
	list       string
	idioms     []string
}{
	{"default", "", []any{int64(1), int64(2)}, "1,2", []string{"iphone", "ipad"}},
	{"iphone", "[iphone]", []any{int64(1)}, "1", []string{"iphone"}},
	{"ipad", "[ipad]", []any{int64(2)}, "2", []string{"ipad"}},
	{"both", "[ipad, iphone]", []any{int64(1), int64(2)}, "1,2", []string{"iphone", "ipad"}},
}

// iosDevicesProject is an app with every extension iOS packages carry, supporting devices.
func iosDevicesProject(t *testing.T, devices string) *project {
	t.Helper()
	var p project
	if err := yaml.Unmarshal([]byte("name: Sheet\nid: dev.example.sheet\nversion: 1.0.0\nlive_activities: {enabled: true}\napple:\n  share_types: [public.text]\n  requires_full_screen: false\n"), &p); err != nil {
		t.Fatal(err)
	}
	if devices != "" {
		if err := yaml.Unmarshal([]byte(devices), &p.Apple.Devices); err != nil {
			t.Fatal(err)
		}
	}
	if err := p.Validate(); err != nil {
		t.Fatal(err)
	}
	p.Dir = t.TempDir()
	p.AppClip = &appClip{Name: "Clip", ID: "dev.example.sheet.Clip", Main: "./clip", Minimum: "16.0"}
	p.Keyboard = &projectcfg.Keyboard{ID: "dev.example.sheet.keyboard", Name: "Keys", Main: "./keyboard"}
	return &p
}

// fakeXcode answers the commands that build an iOS bundle's parts, writing what they would, and hands each actool command to compile.
func fakeXcode(t *testing.T, compile func(args []string)) context.Context {
	return fakeXcodeVersion(t, "27.0", compile)
}

// fakeXcodeVersion is fakeXcode whose actool is of Xcode version.
func fakeXcodeVersion(t *testing.T, version string, compile func(args []string)) context.Context {
	return withProcessRunner(t, func(_ context.Context, cmd processCommand) ([]byte, error) {
		line := cmd.name + " " + strings.Join(cmd.args, " ")
		switch {
		case line == "xcrun actool --version":
			return actoolVersionPlist(version), nil
		case strings.HasPrefix(line, "xcrun actool --compile"):
			compile(cmd.args)
			if err := os.WriteFile(filepath.Join(actoolArg(cmd.args, "--compile"), "Assets.car"), []byte("car"), 0o644); err != nil {
				return nil, err
			}
			return nil, os.WriteFile(actoolArg(cmd.args, "--output-partial-info-plist"), encodePlist(map[string]any{"CFBundleIcons": map[string]any{}}), 0o644)
		case strings.HasSuffix(line, "--show-sdk-version"):
			return []byte("27.0"), nil
		case line == "xcodebuild -version":
			return []byte("Xcode 27.0\nBuild version 27A1"), nil
		}
		if strings.HasPrefix(line, "xcrun appintentsmetadataprocessor ") {
			return nil, os.Mkdir(filepath.Join(actoolArg(cmd.args, "--output"), appIntentsMetadata), 0o755)
		}
		if out := actoolArg(cmd.args, "-o"); out != "" {
			return nil, os.WriteFile(out, []byte("binary"), 0o755)
		}
		return []byte("/xcode/tool"), nil
	})
}

func readPlist(t *testing.T, path string) map[string]any {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	value, err := decodePlist(data)
	if err != nil {
		t.Fatal(err)
	}
	return value.(map[string]any)
}

func TestIOSDevicesReachEveryBundle(t *testing.T) {
	isolateIconCache(t)
	for _, tc := range iosDeviceCases {
		t.Run(tc.name, func(t *testing.T) {
			p := iosDevicesProject(t, tc.yaml)
			ctx := fakeXcode(t, func([]string) {})
			app := t.TempDir()
			clip := filepath.Join(app, "Clip.plist")
			if err := writePlist(filepath.Join(app, "Info.plist"), p, iosPlist, ""); err != nil {
				t.Fatal(err)
			}
			if err := writePlist(clip, p.clipProject(), iosPlist, ""); err != nil {
				t.Fatal(err)
			}
			if err := addIOSWidgets(ctx, p, app, false); err != nil {
				t.Fatal(err)
			}
			if err := addIOSAssetDownloader(ctx, p, app, false); err != nil {
				t.Fatal(err)
			}
			for name, info := range map[string]map[string]any{
				"app":              readPlist(t, filepath.Join(app, "Info.plist")),
				"App Clip":         readPlist(t, clip),
				"widgets":          readPlist(t, filepath.Join(iosWidgetsAppex(app), "Info.plist")),
				"asset downloader": readPlist(t, filepath.Join(assetDownloaderAppex(app), "Info.plist")),
				"share extension":  shareInfo(p, nil),
				"keyboard":         iosKeyboardInfo(p, nil),
			} {
				if got := info["UIDeviceFamily"]; !reflect.DeepEqual(got, any(tc.family)) {
					t.Errorf("%s: UIDeviceFamily = %v, want %v", name, got, tc.family)
				}
			}
			// The iPad's orientations go with the iPad.
			_, orientations := readPlist(t, filepath.Join(app, "Info.plist"))["UISupportedInterfaceOrientations~ipad"]
			if want := slices.Contains(tc.idioms, "ipad"); orientations != want {
				t.Errorf("the app declares iPad orientations: %v, want %v", orientations, want)
			}

			// Xcode signs the app, its extensions and its clip as the targets of one project, which writes their families again.
			var b strings.Builder
			if err := iosProject.Execute(&b, iosProjectData(p, iOS, "TEAM123")); err != nil {
				t.Fatal(err)
			}
			all, want := strings.Count(b.String(), "TARGETED_DEVICE_FAMILY = "), strings.Count(b.String(), `TARGETED_DEVICE_FAMILY = "`+tc.list+`";`)
			if want < 6 || all != want {
				t.Errorf("%d of the project's %d TARGETED_DEVICE_FAMILY are %q", want, all, tc.list)
			}
			if got := iosProjectData(p, tvOS, "TEAM123")["Families"]; got != "3" {
				t.Errorf("tvOS's families = %v, want 3", got)
			}
		})
	}
}

func TestIOSDevicesChooseAssetIdioms(t *testing.T) {
	isolateIconCache(t)
	for _, tc := range iosDeviceCases {
		t.Run(tc.name, func(t *testing.T) {
			dir := t.TempDir()
			composer := filepath.Join(dir, "AppIcon.icon")
			if err := os.Mkdir(composer, 0o755); err != nil {
				t.Fatal(err)
			}
			pngPath := filepath.Join(dir, "Icon.png")
			writeTestIconPNG(t, pngPath)
			for _, source := range []struct {
				name   string
				set    func(*project)
				inputs int
			}{
				{"png", func(p *project) { p.Icon.PNG = pngPath }, 1},
				{"composer", func(p *project) { p.Icon.Apple = composer }, 1},
				{"launch screen", func(p *project) {
					p.Icon.Apple = composer
					p.LaunchScreen = &projectcfg.LaunchScreen{Background: "#102030"}
				}, 2},
			} {
				t.Run(source.name, func(t *testing.T) {
					// A cache of its own, as equal families share compiled assets.
					isolateIconCache(t)
					p := iosDevicesProject(t, tc.yaml)
					source.set(p)
					var idioms []string
					ctx := fakeXcode(t, func(args []string) {
						for i, arg := range args {
							if arg == "--target-device" {
								idioms = append(idioms, args[i+1])
							}
						}
					})
					if _, err := writeIOSAssets(ctx, p, iOS, t.TempDir(), false); err != nil {
						t.Fatal(err)
					}
					if !slices.Equal(idioms, tc.idioms) {
						t.Errorf("actool compiled for %v, want %v", idioms, tc.idioms)
					}
				})
			}
		})
	}
}

func TestIPadAppRunsInAnIPadSimulator(t *testing.T) {
	sims := []simulator{{UDID: "phone", Name: "iPhone 18", State: "Booted"}, {UDID: "pad", Name: "iPad Air", State: "Shutdown"}}
	for devices, want := range map[string]string{"": "phone", "[iphone]": "phone", "[ipad]": "pad"} {
		device := iosDevicesProject(t, devices).simulatorDevice(iOS)
		if s, err := pickSimulator(iOS, device, sims, ""); err != nil || s.UDID != want {
			t.Errorf("devices %q: picked %v, %v; want %s", devices, s, err, want)
		}
	}
	if _, err := pickSimulator(iOS, "iPad", sims[:1], ""); err == nil || !strings.Contains(err.Error(), "no iPad simulator") {
		t.Errorf("without an iPad: %v", err)
	}
	if s, err := pickSimulator(iOS, "iPad", sims, "iPhone 18"); err != nil || s.UDID != "phone" {
		t.Errorf("a named simulator: %v, %v", s, err)
	}
}

func TestWritePlistRefusesKeysThePackageWrites(t *testing.T) {
	p := &project{Name: "App", ID: "dev.oneo.app"}
	p.Apple.Info = map[string]any{"CFBundleIcons": map[string]any{}}
	path := filepath.Join(t.TempDir(), "Info.plist")
	if err := writePlist(path, p, iosPlist, "<key>CFBundleIcons</key><dict/>"); err == nil || !strings.Contains(err.Error(), "apple.info sets CFBundleIcons") {
		t.Errorf("error = %v, want CFBundleIcons refused", err)
	}
	if err := writePlist(path, p, iosPlist, "<key>CFBundleIconName</key><string>AppIcon</string>"); err != nil {
		t.Errorf("a key the package does not write: %v", err)
	}
	p.Apple.Info = map[string]any{"UILaunchScreen": map[string]any{}}
	if err := writePlist(path, p, tvosPlist, ""); err != nil {
		t.Fatal(err)
	}
	if data, _ := os.ReadFile(path); strings.Count(string(data), "<key>UILaunchScreen</key>") != 1 {
		t.Errorf("tvOS's Info.plist does not have one UILaunchScreen:\n%s", data)
	}
}
