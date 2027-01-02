package main

import (
	"bytes"
	"context"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"

	"github.com/nsgo-dev/nsgo/internal/fullmatrix"
)

// embedWidgetsProject has every kind of thing an extension carries: a kind with localized texts and parameters, and Live Activities.
func embedWidgetsProject(t *testing.T) *project {
	t.Helper()
	dir := t.TempDir()
	writeFiles(t, dir, map[string]string{"locales/en.yaml": "widgetName: Counter\n", "locales/de.yaml": "widgetName: Zähler\n"})
	p := &project{Name: "Counter", ID: "dev.example.counter", Version: "0.1.0", Dir: dir,
		Widgets:        []widgetKind{{Kind: "counter", Name: "widgetName"}, {Kind: "cluster", Parameters: []widgetParameter{{Name: "cluster"}}}},
		LiveActivities: liveActivities{Enabled: true}}
	p.I18n.Dir, p.I18n.Source = filepath.Join(dir, "locales"), "en"
	// os.UserCacheDir reads HOME on macOS.
	t.Setenv("XDG_CACHE_HOME", t.TempDir())
	t.Setenv("HOME", t.TempDir())
	return p
}

// fakeWidgetTools stands in for Xcode's tools, each writing the output it is asked for.
func fakeWidgetTools(t *testing.T, calls *[]string) context.Context {
	return withProcessRunner(t, func(_ context.Context, cmd processCommand) ([]byte, error) {
		*calls = append(*calls, cmd.name+" "+strings.Join(cmd.args, " "))
		file, data := "", "binary"
		switch {
		case cmd.name == "lipo":
			file = actoolArg(cmd.args, "-output")
		case cmd.name == "xcodebuild" && cmd.args[0] == "-create-xcframework":
			out := actoolArg(cmd.args, "-output")
			for i, arg := range cmd.args {
				if arg == "-framework" {
					if err := copyDirSymlinks(cmd.args[i+1], filepath.Join(out, filepath.Base(filepath.Dir(cmd.args[i+1])))); err != nil {
						return nil, err
					}
				}
			}
			file = filepath.Join(out, "Info.plist")
		case cmd.name == "xcrun" && slices.Contains(cmd.args, "appintentsmetadataprocessor"):
			file, data = filepath.Join(actoolArg(cmd.args, "--output"), appIntentsMetadata, "extract.actionsdata"), actoolArg(cmd.args, "--module-name")
		case cmd.name == "xcrun" && slices.Contains(cmd.args, "-o"):
			file = actoolArg(cmd.args, "-o")
			if interfaceFile := actoolArg(cmd.args, "-emit-module-interface-path"); interfaceFile != "" {
				if err := os.WriteFile(interfaceFile, []byte("interface"), 0o644); err != nil {
					return nil, err
				}
			}
		default:
			return []byte("/fake/usr/bin/tool 1\n"), nil
		}
		if err := os.MkdirAll(filepath.Dir(file), 0o755); err != nil {
			return nil, err
		}
		return nil, os.WriteFile(file, []byte(data), 0o755)
	})
}

// copyDirSymlinks copies src to dst, preserving symlinks as macOS versioned frameworks have.
func copyDirSymlinks(src, dst string) error {
	return filepath.WalkDir(src, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		target := filepath.Join(dst, strings.TrimPrefix(path, src))
		if d.Type()&os.ModeSymlink != 0 {
			link, err := os.Readlink(path)
			if err != nil {
				return err
			}
			if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
				return err
			}
			return os.Symlink(link, target)
		}
		if d.IsDir() {
			return os.MkdirAll(target, 0o755)
		}
		data, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		return os.WriteFile(target, data, 0o644)
	})
}

// TestEmbedWidgets checks what -embed gives an iOS host of the app's widgets: each platform's extension, and nothing that names the app in place of the host.
func TestEmbedWidgets(t *testing.T) {
	p := embedWidgetsProject(t)
	var calls []string
	ctx := fakeWidgetTools(t, &calls)
	dir := t.TempDir()
	selected := iosSlices
	if runtime.GOOS == "windows" {
		// Versioned Mac Catalyst framework symlinks require a Unix host.
		var err error
		selected, err = selectEmbedSlices(iosSlices, []string{"device", "simulator"})
		if err != nil {
			t.Fatal(err)
		}
	}
	if err := addEmbeddedWidgets(ctx, p, selected, dir, t.TempDir()); err != nil {
		t.Fatal(err)
	}
	out := filepath.Join(dir, "CounterWidgets")
	wantFiles := []string{
		"iphoneos/Widgets.appex/Widgets", "iphonesimulator/Widgets.appex/Widgets",
		"iphoneos/Widgets.appex/PrivacyInfo.xcprivacy", "iphoneos/Widgets.appex/de.lproj/Localizable.strings",
		"NSGoWidgetKit.xcframework/Info.plist",
		"NSGoWidgetKit.xcframework/iphoneos/Modules/NSGoWidgetKit.swiftmodule/arm64-apple-ios.swiftinterface",
		"NSGoWidgetKit.xcframework/iphonesimulator/Modules/NSGoWidgetKit.swiftmodule/x86_64-apple-ios-simulator.swiftinterface",
	}
	if runtime.GOOS != "windows" {
		wantFiles = append(wantFiles,
			"maccatalyst/Widgets.appex/Widgets",
			"maccatalyst/Widgets.appex/PrivacyInfo.xcprivacy",
			"maccatalyst/Widgets.appex/de.lproj/Localizable.strings",
			"NSGoWidgetKit.xcframework/maccatalyst/Versions/A/NSGoWidgetKit",
			"NSGoWidgetKit.xcframework/maccatalyst/Versions/A/Resources/Info.plist",
			"NSGoWidgetKit.xcframework/maccatalyst/Versions/A/Modules/NSGoWidgetKit.swiftmodule/arm64-apple-ios-macabi.swiftinterface",
			"NSGoWidgetKit.xcframework/maccatalyst/Versions/A/Modules/NSGoWidgetKit.swiftmodule/x86_64-apple-ios-macabi.swiftinterface",
		)
	}
	for _, f := range wantFiles {
		if _, err := os.Stat(filepath.Join(out, filepath.FromSlash(f))); err != nil {
			t.Error(err)
		}
	}
	if runtime.GOOS != "windows" {
		catalystFW := filepath.Join(out, "NSGoWidgetKit.xcframework", "maccatalyst")
		for link, want := range map[string]string{
			"Versions/Current": "A",
			widgetKit:          "Versions/Current/" + widgetKit,
			"Resources":        "Versions/Current/Resources",
			"Modules":          "Versions/Current/Modules",
		} {
			if got, err := os.Readlink(filepath.Join(catalystFW, filepath.FromSlash(link))); err != nil || got != want {
				t.Errorf("Mac Catalyst framework symlink %s = %q, %v, want %q", link, got, err, want)
			}
		}
	}
	// The extension's intents and those of the library, which run in the app, are of their own modules.
	wantIntents := map[string]string{
		"iphoneos/Widgets.appex":             "NSGoWidgets",
		"iphonesimulator/Widgets.appex":      "NSGoWidgets",
		"NSGoWidgetKit.xcframework/iphoneos": widgetKit,
	}
	if runtime.GOOS != "windows" {
		wantIntents["maccatalyst/Widgets.appex"] = "NSGoWidgets"
		wantIntents["NSGoWidgetKit.xcframework/maccatalyst/Versions/A/Resources"] = widgetKit
	}
	for path, module := range wantIntents {
		if data, err := os.ReadFile(filepath.Join(out, path, appIntentsMetadata, "extract.actionsdata")); err != nil || string(data) != module {
			t.Errorf("%s has the App Intents metadata of %q, %v, want %s", path, data, err, module)
		}
	}
	// An Info.plist beside the executable would bring the app's identity into the host's extension.
	if found, _ := filepath.Glob(filepath.Join(out, "*", widgetsAppex, "Info.plist")); len(found) > 0 {
		t.Errorf("the extensions carry an Info.plist of their own: %v", found)
	}
	all := strings.Join(calls, "\n")
	wantTriples := []string{"arm64-apple-ios15.0 ", "arm64-apple-ios15.0-simulator ", "x86_64-apple-ios15.0-simulator "}
	if runtime.GOOS != "windows" {
		wantTriples = append(wantTriples, "arm64-apple-ios16.0-macabi ", "x86_64-apple-ios16.0-macabi ")
	}
	for _, triple := range wantTriples {
		if !strings.Contains(all, "swiftc -target "+triple) {
			t.Errorf("compiled nothing for %s", triple)
		}
	}
	if runtime.GOOS != "windows" {
		if !strings.Contains(all, "-install_name -Xlinker @rpath/NSGoWidgetKit.framework/Versions/A/NSGoWidgetKit") {
			t.Error("Mac Catalyst NSGoWidgetKit lacks versioned install_name")
		}
		if !strings.Contains(all, "--platform-family macOS --deployment-target 13.0 --target-triple arm64-apple-ios16.0-macabi") {
			t.Error("Mac Catalyst App Intents extraction did not target macOS 13.0")
		}
	}

	group := "$(NSGO_APP_GROUP)"
	info := readPlist(t, filepath.Join(out, widgetsHostInfo))
	for key, want := range map[string]any{
		"CFBundleIdentifier": "$(PRODUCT_BUNDLE_IDENTIFIER)", "CFBundleExecutable": "$(EXECUTABLE_NAME)",
		"CFBundleVersion": "$(CURRENT_PROJECT_VERSION)", "CFBundleShortVersionString": "$(MARKETING_VERSION)",
		widgetGroupKey: group, "CFBundleDevelopmentRegion": "en",
	} {
		if info[key] != want {
			t.Errorf("the extension's %s = %v, want %v", key, info[key], want)
		}
	}
	if app := readPlist(t, filepath.Join(out, widgetsHostAppInfo)); app[widgetGroupKey] != group || app["NSSupportsLiveActivities"] != true || len(app) != 2 {
		t.Errorf("the app's entries = %v", app)
	}
	ents := readPlist(t, filepath.Join(out, widgetsHostEntitlements))
	if groups, _ := ents["com.apple.security.application-groups"].([]any); !slices.Equal(groups, []any{group}) {
		t.Errorf("the entitlements = %v", ents)
	}
	err := filepath.WalkDir(out, func(path string, d os.DirEntry, err error) error {
		if err != nil || d.IsDir() || d.Type()&os.ModeSymlink != 0 {
			return err
		}
		if data, err := os.ReadFile(path); err != nil || bytes.Contains(data, []byte(p.ID)) && !strings.Contains(path, widgetKit) {
			t.Errorf("%s names %s, which is not the host's: %v", path, p.ID, err)
		}
		return nil
	})
	if err != nil {
		t.Error(err)
	}

	// -slices leaves the others out, and an app without widgets what an earlier build wrote.
	device, err := selectEmbedSlices(iosSlices, []string{"device"})
	if err != nil {
		t.Fatal(err)
	}
	if err := addEmbeddedWidgets(ctx, p, device, dir, t.TempDir()); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(out, "iphonesimulator")); !os.IsNotExist(err) {
		t.Errorf("a device build kept the simulator's extension: %v", err)
	}
	if _, err := os.Stat(filepath.Join(out, "maccatalyst")); !os.IsNotExist(err) {
		t.Errorf("a device build kept Mac Catalyst's extension: %v", err)
	}
	p.Widgets, p.LiveActivities.Enabled = nil, false
	if err := addEmbeddedWidgets(ctx, p, selected, dir, t.TempDir()); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(out); !os.IsNotExist(err) {
		t.Errorf("an app without widgets left %s: %v", out, err)
	}
}

// TestEmbedWidgetsScript runs the build phase as Xcode does, in a target named by the host.
func TestEmbedWidgetsScript(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("needs sh, as Xcode runs it")
	}
	dir := filepath.Join(t.TempDir(), "with space")
	writeFiles(t, dir, map[string]string{
		widgetsHostScript:                                        embedWidgetsScript,
		"iphoneos/Widgets.appex/Widgets":                         "binary",
		"iphonesimulator/Widgets.appex/Widgets":                  "binary",
		"maccatalyst/Widgets.appex/Widgets":                      "catalyst-binary",
		"iphoneos/Widgets.appex/de.lproj/Localizable.strings":    "strings",
		"maccatalyst/Widgets.appex/de.lproj/Localizable.strings": "catalyst-strings",
	})
	product := filepath.Join(t.TempDir(), "Host Widgets.appex")
	script := func(platform, group string, more ...string) (string, error) {
		cmd := exec.Command("/bin/sh", filepath.Join(dir, widgetsHostScript))
		cmd.Env = append(os.Environ(), "PLATFORM_NAME="+platform, widgetGroupSetting+"="+group, "CODESIGNING_FOLDER_PATH="+product, "EXECUTABLE_NAME=Host Widgets")
		cmd.Env = append(cmd.Env, more...)
		out, err := cmd.CombinedOutput()
		return string(out), err
	}
	if out, err := script("iphoneos", ""); err == nil || !strings.Contains(out, "error: set the build setting NSGO_APP_GROUP") {
		t.Errorf("without an app group: %v, %s", err, out)
	}
	if out, err := script("macosx", ".com.example.host", "EFFECTIVE_PLATFORM_NAME=-maccatalyst"); err == nil || !strings.Contains(out, "error: set the build setting NSGO_APP_GROUP") {
		t.Errorf("with an unset team prefix: %v, %s", err, out)
	}
	if out, err := script("macosx", "group.host"); err == nil || !strings.Contains(out, "error: the NSGo widgets are not built for macosx") {
		t.Errorf("for native macOS: %v, %s", err, out)
	}
	if out, err := script("iphonesimulator", "group.host", "ENTITLEMENTS_DESTINATION=Signature", "CODE_SIGN_INJECT_BASE_ENTITLEMENTS=YES"); err == nil || !strings.Contains(out, "error: for the simulator, set the build settings ENTITLEMENTS_DESTINATION") {
		t.Errorf("with entitlements the simulator refuses: %v, %s", err, out)
	}
	if out, err := script("iphonesimulator", "group.host", "ENTITLEMENTS_DESTINATION=Signature", "CODE_SIGN_INJECT_BASE_ENTITLEMENTS=NO"); err != nil {
		t.Errorf("for the simulator: %v, %s", err, out)
	}
	if out, err := script("iphoneos", "group.host"); err != nil {
		t.Fatalf("%v: %s", err, out)
	}
	if info, err := os.Stat(filepath.Join(product, "Host Widgets")); err != nil || info.Mode()&0o111 == 0 {
		t.Errorf("the executable has not the target's name: %v, %v", info, err)
	}
	if _, err := os.Stat(filepath.Join(product, "de.lproj", "Localizable.strings")); err != nil {
		t.Error(err)
	}
	if _, err := os.Stat(filepath.Join(product, widgetsExec)); !os.IsNotExist(err) {
		t.Errorf("the executable is there twice: %v", err)
	}

	catalystProduct := filepath.Join(t.TempDir(), "Host Widgets.appex")
	cmd := exec.Command("/bin/sh", filepath.Join(dir, widgetsHostScript))
	cmd.Env = append(os.Environ(), "PLATFORM_NAME=macosx", "EFFECTIVE_PLATFORM_NAME=-maccatalyst", widgetGroupSetting+"=ABCDE12345.com.example.host", "CODESIGNING_FOLDER_PATH="+catalystProduct, "EXECUTABLE_NAME=Host Widgets")
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("for Mac Catalyst: %v: %s", err, out)
	}
	if info, err := os.Stat(filepath.Join(catalystProduct, "Contents", "MacOS", "Host Widgets")); err != nil || info.Mode()&0o111 == 0 {
		t.Errorf("Mac Catalyst executable missing or not executable: %v, %v", info, err)
	}
	if data, err := os.ReadFile(filepath.Join(catalystProduct, "Contents", "Resources", "de.lproj", "Localizable.strings")); err != nil || string(data) != "catalyst-strings" {
		t.Errorf("Mac Catalyst resources = %q, %v", data, err)
	}
	if _, err := os.Stat(filepath.Join(catalystProduct, "Contents", "MacOS", widgetsExec)); !os.IsNotExist(err) {
		t.Errorf("Mac Catalyst executable is there twice: %v", err)
	}
}

// TestEmbedWidgetsXcodeBuild builds testdata/embedwidgets, a host's Xcode project, with the widgets of an app, for the simulator signed ad hoc, for devices unsigned (which takes an account's profiles), and for Mac Catalyst.
func TestEmbedWidgetsXcodeBuild(t *testing.T) {
	fullmatrix.Needs(t, "ios/arm64")
	if runtime.GOOS != "darwin" {
		t.Skip("needs Xcode")
	}
	for _, sdk := range []string{"iphoneos", "iphonesimulator", "macosx"} {
		if err := exec.Command("xcrun", "--sdk", sdk, "--show-sdk-path").Run(); err != nil {
			t.Skipf("needs the %s SDK", sdk)
		}
	}
	p := embedWidgetsProject(t)
	dir := t.TempDir()
	if err := copyDir(filepath.Join("testdata", "embedwidgets"), dir); err != nil {
		t.Fatal(err)
	}
	if err := addEmbeddedWidgets(t.Context(), p, iosSlices, dir, t.TempDir()); err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct {
		name     string
		sdk      string
		catalyst bool
		archs    string
		group    string
		minKey   string
		minVal   string
		args     []string
		verify   bool
	}{
		{
			name:   "iphonesimulator",
			sdk:    "iphonesimulator",
			archs:  "x86_64 arm64",
			group:  "group.com.example.host",
			minKey: "MinimumOSVersion",
			minVal: "16.0",
			args:   []string{"-target", "Host", "-sdk", "iphonesimulator"},
			verify: true,
		},
		{
			name:   "iphoneos",
			sdk:    "iphoneos",
			archs:  "arm64",
			group:  "group.com.example.host",
			minKey: "MinimumOSVersion",
			minVal: "16.0",
			args:   []string{"-target", "Host", "-sdk", "iphoneos", "CODE_SIGNING_ALLOWED=NO"},
		},
		{
			name:     "maccatalyst",
			sdk:      "macosx",
			catalyst: true,
			archs:    "x86_64 arm64",
			group:    "ABCDE12345.com.example.host",
			minKey:   "LSMinimumSystemVersion",
			minVal:   "13.0",
			args:     []string{"-scheme", "Host", "-destination", "generic/platform=macOS,variant=Mac Catalyst", "CODE_SIGNING_REQUIRED=NO", "CODE_SIGN_IDENTITY=-", "PROVISIONING_PROFILE_SPECIFIER="},
			verify:   true,
		},
	} {
		t.Run(c.name, func(t *testing.T) {
			build := t.TempDir()
			args := append([]string{"-project", filepath.Join(dir, "Host.xcodeproj"), "-configuration", "Release"}, c.args...)
			args = append(args, "ONLY_ACTIVE_ARCH=NO", "INFOPLIST_OUTPUT_FORMAT=xml", "SYMROOT="+filepath.Join(build, "products"), "OBJROOT="+filepath.Join(build, "obj"))
			if err := runXcodebuild(t.Context(), append(args, "build")...); err != nil {
				t.Fatal(err)
			}
			productDir := "Release-" + c.sdk
			if c.catalyst {
				productDir = "Release-maccatalyst"
			}
			app := filepath.Join(build, "products", productDir, "Host.app")
			appRoot, appResources := app, app
			if c.catalyst {
				appRoot = filepath.Join(app, "Contents")
				appResources = filepath.Join(appRoot, "Resources")
			}
			appex := filepath.Join(appRoot, "PlugIns", "HostWidgets.appex")
			appexExec, appexInfo, appexResources := filepath.Join(appex, "HostWidgets"), filepath.Join(appex, "Info.plist"), appex
			fw := filepath.Join(appRoot, "Frameworks", widgetKit+".framework")
			fwExec, fwResources := filepath.Join(fw, widgetKit), fw
			if c.catalyst {
				appexExec = filepath.Join(appex, "Contents", "MacOS", "HostWidgets")
				appexInfo = filepath.Join(appex, "Contents", "Info.plist")
				appexResources = filepath.Join(appex, "Contents", "Resources")
				fwExec = filepath.Join(fw, "Versions", "A", widgetKit)
				fwResources = filepath.Join(fw, "Versions", "A", "Resources")
			}
			info := readPlist(t, appexInfo)
			for key, want := range map[string]any{
				"CFBundleIdentifier": "com.example.host.widgets", "CFBundleExecutable": "HostWidgets", "CFBundleVersion": "7",
				"CFBundleShortVersionString": "3.2", c.minKey: c.minVal, "DTPlatformName": c.sdk, widgetGroupKey: c.group,
			} {
				if info[key] != want {
					t.Errorf("the extension's %s = %v, want %v", key, info[key], want)
				}
			}
			if got := readPlist(t, filepath.Join(appRoot, "Info.plist")); got[widgetGroupKey] != c.group || got["NSSupportsLiveActivities"] != true {
				t.Errorf("the app's Info.plist lacks its entries: %v", got)
			}
			for _, binary := range []string{appexExec, fwExec} {
				if got, err := output(t.Context(), "lipo", "-archs", binary); err != nil || got != c.archs {
					t.Errorf("%s is for %q, %v, want %q", binary, got, err, c.archs)
				}
			}
			for _, bundle := range []string{fwResources, appexResources} {
				data, err := os.ReadFile(filepath.Join(bundle, appIntentsMetadata, "extract.actionsdata"))
				if err != nil || !bytes.Contains(data, []byte("NSGoActionIntent")) {
					t.Errorf("%s lacks the buttons' intent: %v", bundle, err)
				}
			}
			// Without the host's package the system runs the buttons' intent in the extension, where it does nothing.
			if data, err := os.ReadFile(filepath.Join(appResources, appIntentsMetadata, "extract.packagedata")); err != nil || !bytes.Contains(data, []byte("NSGoWidgetKit")) {
				t.Errorf("the app includes no intents of the widgets' buttons: %s, %v", data, err)
			}
			if !c.verify {
				return
			}
			if err := run(t.Context(), "codesign", "--verify", "--deep", "--strict", app); err != nil {
				t.Error(err)
			}
			for _, bundle := range []string{app, appex} {
				if ents, err := entitlementsOf(t.Context(), bundle, c.catalyst); err != nil || !strings.Contains(ents, c.group) {
					t.Errorf("%s is signed without the app group %s: %s, %v", bundle, c.group, ents, err)
				}
			}
			if c.catalyst {
				if signed, err := output(t.Context(), "codesign", "-d", "--entitlements", "-", "--xml", appex); err != nil || !strings.Contains(signed, "com.apple.security.app-sandbox") {
					t.Errorf("Mac Catalyst extension lacks app sandbox entitlement: %s, %v", signed, err)
				}
				return
			}
			// macOS refuses to start an extension whose ad hoc signature claims one.
			if signed, err := output(t.Context(), "codesign", "-d", "--entitlements", "-", "--xml", appex); err != nil || strings.Contains(signed, "application-identifier") {
				t.Errorf("the simulator cannot start the extension signed with %s, %v", signed, err)
			}
		})
	}
}

// entitlementsOf reads a bundle's entitlements, from its signature or where Xcode links them for the simulator.
func entitlementsOf(ctx context.Context, bundle string, catalyst bool) (string, error) {
	signed, err := output(ctx, "codesign", "-d", "--entitlements", "-", "--xml", bundle)
	if err != nil {
		return "", err
	}
	if catalyst {
		return signed, nil
	}
	linked, err := os.ReadFile(filepath.Join(bundle, strings.TrimSuffix(filepath.Base(bundle), filepath.Ext(bundle))))
	if err != nil {
		return "", err
	}
	// The section __TEXT,__entitlements is a property list.
	if _, after, ok := bytes.Cut(linked, []byte("<key>com.apple.security.application-groups</key>")); ok {
		signed += string(after[:min(len(after), 200)])
	}
	return signed, nil
}
