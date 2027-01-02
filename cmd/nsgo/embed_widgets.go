package main

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

// An iOS framework's host signs the app's widget extension with its own bundle ID, team and app group, which the tool cannot know. Xcode signs and provisions only what a target of the host makes, so <name>Widgets holds what fills an empty extension target in: the compiled extension of each platform without an Info.plist, the Info.plist and entitlements of the target, which name the host's values as build settings, and the script of its one build phase. This is how the tool's own signing project (iosWidgetsScript) signs the extension for devices.

// widgetGroupSetting is the build setting in which the host names its app group.
const widgetGroupSetting = "NSGO_APP_GROUP"

// The files of <name>Widgets beside each platform's Widgets.appex and the framework of Swift.
const (
	widgetsHostScript       = "copy-extension.sh"
	widgetsHostInfo         = "Widgets-Info.plist"
	widgetsHostEntitlements = "Widgets.entitlements"
	widgetsHostAppInfo      = "App-Info.plist"
)

// embedWidgetsScript fills the host's extension target in, named by Xcode's environment. Xcode processes the Info.plist and signs the bundle itself. For the simulator Xcode puts entitlements into the executable as it links, which this target never does, unless ENTITLEMENTS_DESTINATION has it sign with them; it then adds an application-identifier, which macOS refuses to run in an ad hoc signature, unless CODE_SIGN_INJECT_BASE_ENTITLEMENTS is off. For Mac Catalyst (PLATFORM_NAME=macosx with EFFECTIVE_PLATFORM_NAME=-maccatalyst), the extension uses macOS's Contents/{MacOS,Resources} bundle layout.
const embedWidgetsScript = `#!/bin/sh
# Made by nsgo build -embed: the only build phase of the host's widget extension target.
set -e
platform="$PLATFORM_NAME"
exec_dir="$CODESIGNING_FOLDER_PATH"
res_dir="$CODESIGNING_FOLDER_PATH"
if [ "$PLATFORM_NAME" = macosx ] && [ "$EFFECTIVE_PLATFORM_NAME" = -maccatalyst ]; then
	platform="maccatalyst"
	exec_dir="$CODESIGNING_FOLDER_PATH/Contents/MacOS"
	res_dir="$CODESIGNING_FOLDER_PATH/Contents/Resources"
fi
from="$(dirname "$0")/$platform/` + widgetsAppex + `"
if [ ! -d "$from" ]; then
	echo "error: the NSGo widgets are not built for $platform" >&2
	exit 1
fi
case "$` + widgetGroupSetting + `" in
""|.*)
	echo "error: set the build setting ` + widgetGroupSetting + ` to the app group of the app and its widgets" >&2
	exit 1
	;;
esac
if [ "$PLATFORM_NAME" = iphonesimulator ] && [ "$ENTITLEMENTS_DESTINATION $CODE_SIGN_INJECT_BASE_ENTITLEMENTS" != "Signature NO" ]; then
	echo "error: for the simulator, set the build settings ENTITLEMENTS_DESTINATION to Signature and CODE_SIGN_INJECT_BASE_ENTITLEMENTS to NO, or the widgets do not start" >&2
	exit 1
fi
mkdir -p "$exec_dir" "$res_dir"
for file in "$from"/*; do
	case "${file##*/}" in
	` + widgetsExec + `) cp "$file" "$exec_dir/$EXECUTABLE_NAME" ;;
	*) rm -rf "$res_dir/${file##*/}" && cp -R "$file" "$res_dir/" ;;
	esac
done
chmod +x "$exec_dir/$EXECUTABLE_NAME"
`

// widgetDir is the platform directory inside <name>Widgets.
func (sl appleEmbedSlice) widgetDir() string {
	if sl.catalyst {
		return "maccatalyst"
	}
	return sl.sdk
}

// addEmbeddedWidgets writes <dir>/<name>Widgets, the widget extension and the library of Swift for the host of an iOS framework of slices, or removes it for an app without them.
func addEmbeddedWidgets(ctx context.Context, p *project, selected []appleEmbedSlice, dir, tmp string) error {
	out := filepath.Join(dir, p.Name+"Widgets")
	if err := os.RemoveAll(out); err != nil {
		return err
	}
	if !p.iosExtension() || len(selected) == 0 {
		return nil
	}
	// The app's own App Intents are its bundle's, which is the host's here.
	app := *p
	app.Intents = nil
	p = &app
	kit := []string{"-create-xcframework"}
	for _, sl := range selected {
		minimum := frameworkMinimum(iOS.minimum, sl.catalyst)
		var exes, libs []string
		interfaces := map[string][]byte{}
		var first compiledWidgets
		for _, arch := range sl.archs {
			w, err := compileWidgets(ctx, p, widgetTarget{
				sdk:      sl.sdk,
				triple:   fmt.Sprintf(sl.target, clangArch(arch), minimum),
				ios:      true,
				catalyst: sl.catalyst,
				module:   true,
			})
			if err != nil {
				return err
			}
			if first.lib == "" {
				first = w
			}
			interfaces[clangArch(arch)+"-apple-ios"+strings.TrimPrefix(sl.target, "%s-apple-ios%s")+".swiftinterface"], err = os.ReadFile(w.swiftInterface)
			if err != nil {
				return err
			}
			if w.exe != "" {
				exes = append(exes, w.exe)
			}
			libs = append(libs, w.lib)
		}
		if len(exes) > 0 {
			appex := filepath.Join(out, sl.widgetDir(), widgetsAppex)
			// The metadata is the same for each architecture.
			if err := copyDir(first.exeIntents, filepath.Join(appex, appIntentsMetadata)); err != nil {
				return err
			}
			if err := run(ctx, "lipo", append([]string{"-create", "-output", filepath.Join(appex, widgetsExec)}, exes...)...); err != nil {
				return err
			}
			if err := p.writePrivacyManifest(appex); err != nil {
				return err
			}
			if err := p.writeWidgetLocalizations(appex); err != nil {
				return err
			}
		}
		fw, err := writeFrameworkBundle(filepath.Join(tmp, "widgets", sl.widgetDir()), widgetKit, p.ID+".widgetkit", "", minimum, sl.supportedPlatform, sl.catalyst)
		if err != nil {
			return err
		}
		fwRoot, fwResources := fw, fw
		if sl.catalyst {
			fwRoot = filepath.Join(fw, "Versions", "A")
			fwResources = filepath.Join(fwRoot, "Resources")
		}
		if err := run(ctx, "lipo", append([]string{"-create", "-output", filepath.Join(fwRoot, widgetKit)}, libs...)...); err != nil {
			return err
		}
		if err := copyDir(first.libIntents, filepath.Join(fwResources, appIntentsMetadata)); err != nil {
			return err
		}
		if err := writeDir(filepath.Join(fwRoot, "Modules", widgetKit+".swiftmodule"), interfaces); err != nil {
			return err
		}
		if sl.catalyst {
			if err := os.Symlink("Versions/Current/Modules", filepath.Join(fw, "Modules")); err != nil {
				return err
			}
		}
		if err := run(ctx, "codesign", "--force", "--sign", "-", fw); err != nil {
			return err
		}
		kit = append(kit, "-framework", fw)
	}
	if err := run(ctx, "xcodebuild", append(kit, "-output", filepath.Join(out, widgetKit+".xcframework"))...); err != nil {
		return err
	}
	return p.writeWidgetsHostFiles(out)
}

// writeWidgetsHostFiles writes what the host's targets read: every value of the host's own is a build setting.
func (p *project) writeWidgetsHostFiles(dir string) error {
	group := "$(" + widgetGroupSetting + ")"
	info, err := widgetsInfo(p, map[string]any{
		"CFBundleName":               "$(PRODUCT_NAME)",
		"CFBundleDisplayName":        "$(PRODUCT_NAME)",
		"CFBundleIdentifier":         "$(PRODUCT_BUNDLE_IDENTIFIER)",
		"CFBundleVersion":            "$(CURRENT_PROJECT_VERSION)",
		"CFBundleShortVersionString": "$(MARKETING_VERSION)",
		"CFBundleExecutable":         "$(EXECUTABLE_NAME)",
		widgetGroupKey:               group,
	})
	if err != nil {
		return err
	}
	// The app's entries are those of a package of its own (widgetPlist), with the host's group.
	host := map[string]any{widgetGroupKey: group}
	if p.LiveActivities.Enabled {
		host["NSSupportsLiveActivities"] = true
		if p.LiveActivities.FrequentUpdates {
			host["NSSupportsLiveActivitiesFrequentUpdates"] = true
		}
	}
	files := map[string][]byte{
		widgetsHostInfo:         info,
		widgetsHostAppInfo:      encodePlist(host),
		widgetsHostEntitlements: encodePlist(map[string]any{"com.apple.security.application-groups": []any{group}}),
	}
	if err := writeDir(dir, files); err != nil {
		return err
	}
	return os.WriteFile(filepath.Join(dir, widgetsHostScript), []byte(embedWidgetsScript), 0o755)
}
