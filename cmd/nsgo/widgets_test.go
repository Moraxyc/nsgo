package main

import (
	"archive/zip"
	"bytes"
	"encoding/xml"
	"fmt"
	"io"
	"maps"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"

	"github.com/nsgo-dev/nsgo/cmd/nsgo/apk"
)

func TestWidgetsConfig(t *testing.T) {
	for _, c := range []struct {
		yaml, err string
	}{
		{"widgets: [{kind: counter, families: [small, extra_large, inline]}]", ""},
		{"widgets: [{kind: a/b}]", "is not a kind"},
		{"widgets: [{kind: a}, {kind: a}]", "listed twice"},
		{"widgets: [{kind: a, families: [huge]}]", "is none of"},
		{"apple: {app_group: shared}\nwidgets: [{kind: a}]", "is not an app group"},
		{"widgets: [{kind: a, parameters: [{name: cluster, title: Cluster}, {name: view_2}]}]", ""},
		{"widgets: [{kind: a, parameters: [{name: 2nd}]}]", "is not a parameter name"},
		{"widgets: [{kind: a, parameters: [{name: x}, {name: x}]}]", "listed twice"},
	} {
		dir := t.TempDir()
		if err := os.WriteFile(filepath.Join(dir, "nsgo.yaml"), []byte("name: app\n"+c.yaml+"\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		_, err := load(dir)
		if c.err == "" && err != nil || c.err != "" && (err == nil || !strings.Contains(err.Error(), c.err)) {
			t.Errorf("%s: %v, want %q", c.yaml, err, c.err)
		}
	}
}

func TestKindsSwift(t *testing.T) {
	p := &project{ID: "dev.example.app", Widgets: []widgetKind{
		{Kind: "counter", Name: `The "count"`, Families: []string{"small", "circular"}},
		{Kind: "agenda"},
	}}
	src, err := kindsSwift(p, false)
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{
		`StaticConfiguration(kind: "counter", provider: NSGoProvider(kind: "counter"))`,
		`.configurationDisplayName(Text(verbatim: "The \"count\""))`,
		`.supportedFamilies(families(["small", "circular"]))`,
		`.supportedFamilies(families(["small", "medium", "large"]))`,
		"        NSGoWidget0()\n        NSGoWidget1()\n",
	} {
		if !strings.Contains(src, want) {
			t.Errorf("Kinds.swift lacks %s:\n%s", want, src)
		}
	}
	if got := p.widgetPlist(true); got != "<key>NSGoAppGroup</key><string>group.dev.example.app</string>" {
		t.Errorf("iOS plist = %s", got)
	}
	if got := p.widgetPlist(false); got != "<key>NSGoWidgetsPath</key><string>Library/Application Support/dev.example.app/Widgets</string>" {
		t.Errorf("macOS plist = %s", got)
	}
	p.Updates.Channel = channelStore
	p.Release = true
	if got := p.widgetPlist(false); got != "<key>NSGoAppGroup</key><string>group.dev.example.app</string>" {
		t.Errorf("store macOS plist = %s", got)
	}
	p.Release = false
	if got := p.widgetPlist(false); !strings.Contains(got, "NSGoWidgetsPath") || strings.Contains(got, "NSGoAppGroup") {
		t.Errorf("development macOS plist needs its unprovisioned path: %s", got)
	}
	if (&project{}).widgetPlist(true) != "" {
		t.Error("an app without widgets says where their timelines are")
	}
}

func TestKindsSwiftParameters(t *testing.T) {
	p := &project{ID: "dev.example.app", Widgets: []widgetKind{
		{Kind: "summary"},
		{Kind: "cluster", Name: "Cluster", Families: []string{"small"}, Parameters: []widgetParameter{{Name: "cluster", Title: "Which cluster"}, {Name: "view"}}},
	}, LiveActivities: liveActivities{Enabled: true}}
	src, err := kindsSwift(p, true)
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{
		`StaticConfiguration(kind: "summary", provider: NSGoProvider(kind: "summary"))`,
		`StaticConfiguration(kind: "cluster:static", provider: NSGoProvider(kind: "cluster"))`,
		`.supportedFamilies(legacyFamilies(["small"]))`,
		`AppIntentConfiguration(kind: "cluster", intent: NSGoIntent1.self, provider: NSGoIntentProvider<NSGoIntent1>(kind: "cluster"))`,
		"        NSGoWidget0()\n        NSGoWidget1()\n        if #available(iOS 17.0, macOS 14.0, *) {\n            NSGoConfiguredWidget1()\n        }\n        if #available(iOS 16.1, *) {",
	} {
		if !strings.Contains(src, want) {
			t.Errorf("Kinds.swift lacks %s:\n%s", want, src)
		}
	}
	src = kindIntentsSwift(p, true)
	for _, want := range []string{
		`@Parameter(title: "Which cluster") var p0: NSGoOption1_0?`,
		`@Parameter(title: "view") var p1: NSGoOption1_1?`,
		`if let p0 { values["cluster"] = p0.id }`,
		`widgetOptions(kind: "cluster", parameter: "view")`,
		`static var title: LocalizedStringResource = "Cluster"`,
		`case "cluster": return info.widgetConfigurationIntent(of: NSGoIntent1.self)`,
	} {
		if !strings.Contains(src, want) {
			t.Errorf("KindIntents.swift lacks %s:\n%s", want, src)
		}
	}
	if strings.Contains(src, `"summary"`) {
		t.Errorf("KindIntents.swift reads a kind without parameters:\n%s", src)
	}
	p.Name = "app"
	p.Widgets = make([]widgetKind, maxWidgets-2)
	for i := range p.Widgets {
		p.Widgets[i].Kind = fmt.Sprint("w", i)
	}
	p.Widgets[0].Parameters = []widgetParameter{{Name: "account"}}
	if err := p.Validate(); err != nil {
		t.Errorf("%d kinds, one configurable, and Live Activities do not fit a bundle: %v", len(p.Widgets), err)
	}
	p.Widgets = append(p.Widgets, widgetKind{Kind: "extra"})
	if err := p.Validate(); err == nil {
		t.Errorf("%d kinds, one configurable, and Live Activities fit a bundle", len(p.Widgets))
	}
}

func TestWidgetLocalizations(t *testing.T) {
	dir := t.TempDir()
	locales := filepath.Join(dir, "locales")
	writeFiles(t, locales, map[string]string{
		"en.yaml":      "widgetName: Now playing\nwidgetDescription: What is playing\nplain: Plain\nstationTitle: Station\n",
		"zh-Hans.yaml": "widgetName: 正在播放\nstationTitle: 电台\n",
	})
	p := &project{Dir: dir}
	p.I18n.Dir, p.I18n.Source = locales, "en"
	p.Widgets = []widgetKind{{Kind: "now", Name: "widgetName", Description: "widgetDescription", Parameters: []widgetParameter{{Name: "station", Title: "stationTitle"}}}, {Kind: "plain", Name: "Plain"}}
	src, err := kindsSwift(p, false)
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{
		"Text(LocalizedStringKey(\"widgetName\"))",
		"Text(LocalizedStringKey(\"widgetDescription\"))",
		"Text(verbatim: \"Plain\")",
	} {
		if !strings.Contains(src, want) {
			t.Errorf("Kinds.swift lacks %s:\n%s", want, src)
		}
	}
	resources := filepath.Join(dir, "Resources")
	if err := p.writeWidgetLocalizations(resources); err != nil {
		t.Fatal(err)
	}
	for lang, want := range map[string]string{
		"en":      `"widgetName" = "Now playing";`,
		"zh-Hans": `"stationTitle" = "电台";`,
	} {
		data, err := os.ReadFile(filepath.Join(resources, lang+".lproj", "Localizable.strings"))
		if err != nil || !strings.Contains(string(data), want) {
			t.Errorf("%s localization = %q, want %q, error %v", lang, data, want, err)
		}
	}
	data, err := os.ReadFile(filepath.Join(resources, "zh-Hans.lproj", "Localizable.strings"))
	if err != nil || !strings.Contains(string(data), `"widgetDescription" = "What is playing";`) {
		t.Errorf("zh-Hans missing source fallback = %q, error %v", data, err)
	}
	info, err := widgetsInfo(p, nil)
	if err != nil || !strings.Contains(string(info), "<key>CFBundleDevelopmentRegion</key>\n\t<string>en</string>") {
		t.Errorf("the extension's Info.plist = %s, error %v, want the source language as its development region", info, err)
	}
	writeFiles(t, locales, map[string]string{"en.yaml": "widgetName: Now playing\nwithArgs:\n  message: '{n}'\n  placeholders:\n    n: {type: int}\n", "zh-Hans.yaml": "widgetName: 正在播放\n"})
	p.Widgets = []widgetKind{{Kind: "bad", Name: "withArgs"}}
	if _, err := kindsSwift(p, false); err == nil || !strings.Contains(err.Error(), "takes no arguments") {
		t.Fatalf("parameterized widget key error = %v", err)
	}
}

func TestLiveActivitiesConfig(t *testing.T) {
	p := &project{ID: "dev.example.app", LiveActivities: liveActivities{Enabled: true, FrequentUpdates: true}}
	p.Android.Permissions = []string{"android.permission.CAMERA", "android.permission.POST_NOTIFICATIONS"}
	if !p.iosExtension() {
		t.Error("an app with Live Activities has no extension")
	}
	if got := p.widgetPlist(true); !strings.Contains(got, "<key>NSGoAppGroup</key>") || !strings.Contains(got, "<key>NSSupportsLiveActivities</key><true/>") ||
		!strings.Contains(got, "<key>NSSupportsLiveActivitiesFrequentUpdates</key><true/>") {
		t.Errorf("iOS plist = %s", got)
	}
	if got := p.widgetPlist(false); got != "" {
		t.Errorf("macOS plist of an app without widgets = %s", got)
	}
	if src, err := kindsSwift(p, true); err != nil || !strings.Contains(src, "NSGoActivityWidget()") {
		t.Errorf("Kinds.swift lacks the activities:\n%s", src)
	}
	if src, err := kindsSwift(p, false); err != nil || strings.Contains(src, "NSGoActivityWidget") {
		t.Errorf("macOS's Kinds.swift has the activities:\n%s", src)
	}
	want := []string{"android.permission.CAMERA", "android.permission.POST_NOTIFICATIONS", "android.permission.POST_PROMOTED_NOTIFICATIONS"}
	if got := p.androidPermissions(); !slices.Equal(got, want) {
		t.Errorf("Android permissions = %v, want %v", got, want)
	}
	if !slices.Equal(p.Android.Permissions, want[:2]) {
		t.Errorf("android.permissions changed to %v", p.Android.Permissions)
	}
	p.Widgets = make([]widgetKind, maxWidgets)
	for i := range p.Widgets {
		p.Widgets[i].Kind = fmt.Sprint("w", i)
	}
	if err := p.Validate(); err == nil {
		t.Errorf("%d kinds of widgets and Live Activities fit a bundle", maxWidgets)
	}
}

// TestWidgetsCompile compiles the extension and the library for this Mac,
// and for the iOS simulator with Live Activities and their intents' App
// Intents metadata, which the Swift sources need to keep doing.
func TestWidgetsCompile(t *testing.T) {
	if runtime.GOOS != "darwin" {
		t.Skip("needs Xcode")
	}
	if err := exec.Command("xcrun", "--find", "swiftc").Run(); err != nil {
		t.Skip("needs Xcode's swiftc")
	}
	t.Setenv("XDG_CACHE_HOME", t.TempDir())
	t.Setenv("HOME", t.TempDir()) // os.UserCacheDir reads it on macOS
	p := &project{ID: "dev.example.app", Widgets: []widgetKind{{Kind: "counter"}, {Kind: "cluster", Name: "Cluster", Parameters: []widgetParameter{{Name: "cluster", Title: "Cluster"}, {Name: "view"}}}}, LiveActivities: liveActivities{Enabled: true}}
	for _, c := range []struct {
		target     widgetTarget
		activities bool
		symbols    []string
	}{
		{macWidgetTarget(runtime.GOARCH), false, []string{"_nsgo_widgets_reload", "_nsgo_widgets_placed", "_nsgo_activity_listen"}},
		{iosWidgetTarget(true), false, []string{"_nsgo_widgets_reload", "_nsgo_widgets_placed", "_nsgo_activity_listen"}},
		{iosWidgetTarget(true), true, []string{"_nsgo_widgets_reload", "_nsgo_activity_start", "_nsgo_activity_listen"}},
		{widgetTarget{sdk: "macosx", triple: clangArch(runtime.GOARCH) + "-apple-ios" + macCatalystRuntimeMinimum + "-macabi", ios: true, catalyst: true, module: true}, true, []string{"_nsgo_widgets_reload", "_nsgo_widgets_placed", "_nsgo_activity_listen"}},
	} {
		p.LiveActivities.Enabled = c.activities
		w, err := compileWidgets(t.Context(), p, c.target)
		if err != nil {
			t.Fatal(err)
		}
		files := []string{w.exe, w.lib, filepath.Join(w.exeIntents, "extract.actionsdata"), filepath.Join(w.libIntents, "extract.actionsdata")}
		for _, f := range files {
			if _, err := os.Stat(f); err != nil {
				t.Error(err)
			}
		}
		out, err := exec.Command("nm", "-gU", w.lib).Output()
		for _, sym := range c.symbols {
			if err != nil || !strings.Contains(string(out), sym) {
				t.Errorf("the %s library exports no %s: %v", c.target.sdk, sym, err)
			}
		}
		for _, f := range []string{w.exeIntents, w.libIntents} {
			data, err := os.ReadFile(filepath.Join(f, "extract.actionsdata"))
			if err != nil || !strings.Contains(string(data), `"NSGoActionIntent"`) {
				t.Errorf("%s lacks NSGoActionIntent: %v", f, err)
			}
			if (!c.target.ios || c.target.catalyst) && f == w.libIntents && !strings.Contains(string(data), "com.apple.link.systemProtocol.ForegroundContinuable") {
				t.Error("macOS widget actions have no app-process protocol")
			}
		}
		// The extension configures widgets with the intent and its entities, and the library reads placed widgets' as the same types.
		for _, f := range []string{w.exeIntents, w.libIntents} {
			if data, err := os.ReadFile(filepath.Join(f, "extract.actionsdata")); err != nil || !strings.Contains(string(data), `"NSGoIntent1"`) || !strings.Contains(string(data), "NSGoOption1_1") {
				t.Errorf("%s lacks the configuration intent and its options: %v", f, err)
			}
		}
		if !c.target.ios {
			continue
		}
		// iOS 15 runs the widgets, without ActivityKit and App Intents.
		out, _ = exec.Command("otool", "-l", w.exe).Output()
		if !strings.Contains(string(out), "LC_LOAD_WEAK_DYLIB") {
			t.Error("the extension links ActivityKit and App Intents strongly")
		}
	}
}

// TestAndroidOverlayDeclarations checks that only an app listing SYSTEM_ALERT_WINDOW asks for the overlay's foreground service, in its APK's manifest and in its library's.
func TestAndroidOverlayDeclarations(t *testing.T) {
	p := &project{ID: "dev.example.app"}
	p.Android.Permissions = []string{"android.permission.CAMERA"}
	if p.androidOverlay() || slices.ContainsFunc(p.androidPermissions(), func(s string) bool { return strings.Contains(s, "FOREGROUND_SERVICE") }) {
		t.Errorf("an app without overlays asks for %v", p.androidPermissions())
	}
	if m := aarManifest(false, nil, false, false, false, false, false, false, apk.FCM{}, ""); strings.Contains(m, "FOREGROUND_SERVICE") || strings.Contains(m, "OverlayService") || strings.Contains(m, "SYSTEM_ALERT_WINDOW") {
		t.Errorf("a library without overlays declares them:\n%s", m)
	}
	p.Android.Permissions = append(p.Android.Permissions, "android.permission.SYSTEM_ALERT_WINDOW")
	want := []string{"android.permission.CAMERA", "android.permission.SYSTEM_ALERT_WINDOW", "android.permission.FOREGROUND_SERVICE", "android.permission.FOREGROUND_SERVICE_SPECIAL_USE"}
	if got := p.androidPermissions(); !p.androidOverlay() || !slices.Equal(got, want) {
		t.Errorf("an app with overlays asks for %v, want %v", got, want)
	}
	// An overlay only the direct builds have leaves its service out of the store's too.
	store := &project{ID: "dev.example.app"}
	store.Android.DirectPermissions, store.Updates.Channel = []string{"android.permission.SYSTEM_ALERT_WINDOW"}, channelStore
	if got := store.androidPermissions(); store.androidOverlay() || len(got) != 0 {
		t.Errorf("a store's build without its overlay asks for %v", got)
	}
	m := aarManifest(true, nil, false, false, false, false, false, false, apk.FCM{}, "")
	if err := xml.Unmarshal([]byte(m), new(struct{})); err != nil {
		t.Fatalf("the library's manifest is no XML: %v\n%s", err, m)
	}
	for _, s := range []string{"SYSTEM_ALERT_WINDOW", "FOREGROUND_SERVICE_SPECIAL_USE", `android:name="dev.oneo.nsgo.OverlayService"`, `android:foregroundServiceType="specialUse"`} {
		if !strings.Contains(m, s) {
			t.Errorf("a library with overlays lacks %s:\n%s", s, m)
		}
	}
}

func TestAndroidWidgetLocalizations(t *testing.T) {
	dir := t.TempDir()
	locales := filepath.Join(dir, "locales")
	writeFiles(t, locales, map[string]string{"en.yaml": "widgetName: Counter\nwidgetDescription: The current count\nplain: Translated kind\nstepTitle: Step\n", "zh.yaml": "widgetName: 计数\nstepTitle: 步长\n"})
	p := &project{Dir: dir, Widgets: []widgetKind{{Kind: "counter", Name: "widgetName", Description: "widgetDescription", Parameters: []widgetParameter{{Name: "step", Title: "stepTitle"}, {Name: "mode"}}}, {Kind: "plain"}}}
	p.I18n.Dir, p.I18n.Source = locales, "en"
	widgets, err := p.androidWidgets()
	if err != nil {
		t.Fatal(err)
	}
	if widgets[0].Names[""] != "Counter" || widgets[0].Names["zh"] != "计数" || widgets[0].Descriptions["zh"] != "The current count" {
		t.Fatalf("localizations %+v", widgets[0])
	}
	if widgets[1].Names[""] != "plain" || len(widgets[1].Names) != 1 {
		t.Fatalf("empty name translated its kind: %+v", widgets[1])
	}
	if !slices.Equal(widgets[1].Families, []string{"small", "medium", "large"}) {
		t.Fatalf("families %v", widgets[1].Families)
	}
	if params := widgets[0].Parameters; len(params) != 2 || params[0].Name != "step" || params[0].Titles[""] != "Step" || params[0].Titles["zh"] != "步长" || params[1].Titles[""] != "mode" {
		t.Fatalf("parameters %+v", params)
	}
	if err := p.androidWidgetRuntime([]byte("Ldev/oneo/nsgo/NsgoComponents;")); err == nil || !strings.Contains(err.Error(), "parameters") {
		t.Errorf("a runtime without WidgetConfigure packaged widgets with parameters: %v", err)
	}
	if err := p.androidWidgetRuntime([]byte("Ldev/oneo/nsgo/NsgoComponents; Ldev/oneo/nsgo/WidgetConfigure;")); err != nil {
		t.Error(err)
	}
}

// TestAndroidLibraryWidgets checks that an AAR carries the app's widgets only with a runtime whose AppWidgets the generated providers can extend, and with an older runtime warns and builds without them, as AARs did before.
func TestAndroidLibraryWidgets(t *testing.T) {
	jar := func(flags byte) []byte {
		var b bytes.Buffer
		w := zip.NewWriter(&b)
		f, _ := w.Create("dev/oneo/nsgo/AppWidgets.class")
		// A class file with an empty constant pool: magic, version 52, its count, then its access flags.
		f.Write([]byte{0xca, 0xfe, 0xba, 0xbe, 0, 0, 0, 52, 0, 1, 0, flags})
		w.Close()
		return b.Bytes()
	}
	p := &project{Name: "Counter", Dir: t.TempDir(), Widgets: []widgetKind{{Kind: "counter"}}}
	var old apk.LibraryWidgets
	var oldErr error
	warning := captureStderr(t, func() { old, oldErr = p.androidLibraryWidgets(jar(0x31)) })
	if oldErr != nil || old.Receivers != "" || old.Classes != nil || old.Resources != nil || old.Symbols != nil {
		t.Fatalf("a final AppWidgets gave %+v, %v", old, oldErr)
	}
	if !strings.Contains(warning, "widgets omitted from the AAR") || !strings.Contains(warning, "predates widgets in embedded hosts") {
		t.Fatalf("a final AppWidgets warned %q", warning)
	}
	widgets, err := p.androidLibraryWidgets(jar(0x21))
	if err != nil {
		t.Fatal(err)
	}
	if len(widgets.Classes) != 1 || len(widgets.Resources) == 0 {
		t.Fatalf("widgets %+v", widgets)
	}
	m := aarManifest(false, nil, false, false, false, false, false, false, apk.FCM{}, widgets.Receivers)
	if err := xml.Unmarshal([]byte(m), new(struct{})); err != nil {
		t.Fatalf("the library's manifest is no XML: %v\n%s", err, m)
	}
	if !strings.Contains(m, `android:name="dev.oneo.nsgo.widgets.K`) || strings.Contains(m, "appComponentFactory") {
		t.Fatalf("the library's manifest:\n%s", m)
	}
	// Presses of the widgets' buttons run in the background refresh service.
	for _, want := range []string{`android:name="dev.oneo.nsgo.BackgroundRefreshService"`, `android:name="dev.oneo.nsgo.background.widgets" android:value="true"`} {
		if !strings.Contains(m, want) {
			t.Errorf("the library's manifest lacks %s:\n%s", want, m)
		}
	}
	if none, err := (&project{}).androidLibraryWidgets(nil); err != nil || none.Receivers != "" {
		t.Fatalf("an app without widgets gave %+v, %v", none, err)
	}
	configured := &project{Dir: t.TempDir(), Widgets: []widgetKind{{Kind: "cluster", Parameters: []widgetParameter{{Name: "cluster"}}}}}
	if _, err := configured.androidLibraryWidgets(jar(0x21)); err == nil || !strings.Contains(err.Error(), "parameters") {
		t.Fatalf("a runtime without WidgetConfigure packaged configurable AAR widgets: %v", err)
	}
	var withConfigure bytes.Buffer
	zw := zip.NewWriter(&withConfigure)
	f1, _ := zw.Create("dev/oneo/nsgo/AppWidgets.class")
	f1.Write([]byte{0xca, 0xfe, 0xba, 0xbe, 0, 0, 0, 52, 0, 1, 0, 0x21})
	f2, _ := zw.Create("dev/oneo/nsgo/WidgetConfigure.class")
	f2.Write([]byte("class"))
	zw.Close()
	cfgWidgets, err := configured.androidLibraryWidgets(withConfigure.Bytes())
	if err != nil {
		t.Fatal(err)
	}
	if m := aarManifest(false, nil, false, false, false, false, false, false, apk.FCM{}, cfgWidgets.Receivers); !strings.Contains(m, `android:name="dev.oneo.nsgo.WidgetConfigure"`) || !strings.Contains(m, `dev.oneo.nsgo.widget.parameters`) {
		t.Fatalf("configurable library manifest:\n%s", m)
	}
}

// TestAndroidAARWidgets checks the AAR itself: with a runtime whose AppWidgets is not final it holds the widgets' receivers, res/ sources, R.txt and provider classes beside the runtime's own, and with a final one it builds as before widgets came to embedded hosts.
func TestAndroidAARWidgets(t *testing.T) {
	runtimeJar := func(flags byte) []byte {
		var b bytes.Buffer
		w := zip.NewWriter(&b)
		for _, name := range []string{"dev/oneo/nsgo/NsgoView.class", "dev/oneo/nsgo/AppWidgets.class"} {
			f, _ := w.Create(name)
			f.Write([]byte{0xca, 0xfe, 0xba, 0xbe, 0, 0, 0, 52, 0, 1, 0, flags})
		}
		w.Close()
		return b.Bytes()
	}
	entries := func(r *bytes.Reader) map[string][]byte {
		t.Helper()
		z, err := zip.NewReader(r, r.Size())
		if err != nil {
			t.Fatal(err)
		}
		out := map[string][]byte{}
		for _, f := range z.File {
			rc, err := f.Open()
			if err != nil {
				t.Fatal(err)
			}
			data, err := io.ReadAll(rc)
			rc.Close()
			if err != nil {
				t.Fatal(err)
			}
			out[f.Name] = data
		}
		return out
	}
	p := &project{Name: "Counter", Dir: t.TempDir(), Widgets: []widgetKind{{Kind: "counter", Name: "Counter"}}}
	build := func(jar []byte) map[string][]byte {
		t.Helper()
		var aar bytes.Buffer
		if err := writeAndroidAAR(&aar, p, jar, nil, "arm64-v8a", []byte("ELF"), apk.File{}); err != nil {
			t.Fatal(err)
		}
		return entries(bytes.NewReader(aar.Bytes()))
	}

	got := build(runtimeJar(0x21))
	for _, name := range []string{"AndroidManifest.xml", "classes.jar", "R.txt", "jni/arm64-v8a/libnsgo.so", "res/xml/nsgo_widget_0.xml", "res/layout/nsgo_widget.xml", "res/layout/nsgo_widget_timer.xml", "res/raw/nsgo_widgets_keep.xml", "res/values/nsgo_widgets.xml"} {
		if _, ok := got[name]; !ok {
			t.Errorf("the AAR lacks %s", name)
		}
	}
	component := "dev.oneo.nsgo.widgets.K"
	if m := string(got["AndroidManifest.xml"]); !strings.Contains(m, `<receiver android:name="`+component) || !strings.Contains(m, `android:resource="@xml/nsgo_widget_0"`) {
		t.Errorf("the AAR's manifest lacks the widget's receiver:\n%s", m)
	}
	if r := string(got["R.txt"]); !strings.Contains(r, "int xml nsgo_widget_0 ") || !strings.Contains(r, "int layout nsgo_widget_timer ") {
		t.Errorf("R.txt:\n%s", r)
	}
	classes := entries(bytes.NewReader(got["classes.jar"]))
	var providers int
	for name := range classes {
		if strings.HasPrefix(name, strings.ReplaceAll(component, ".", "/")) && strings.HasSuffix(name, ".class") {
			providers++
		}
	}
	if providers != 1 || classes["dev/oneo/nsgo/NsgoView.class"] == nil {
		t.Errorf("classes.jar holds %v", slices.Sorted(maps.Keys(classes)))
	}

	var old map[string][]byte
	captureStderr(t, func() { old = build(runtimeJar(0x31)) })
	for name := range old {
		if strings.HasPrefix(name, "res/") {
			t.Errorf("an AAR with an older runtime carries %s", name)
		}
	}
	if m := string(old["AndroidManifest.xml"]); strings.Contains(m, component) || len(old["R.txt"]) != 0 || len(entries(bytes.NewReader(old["classes.jar"]))) != 2 {
		t.Errorf("an AAR with an older runtime carries widgets:\n%s", m)
	}
}

// TestWidgetPlatforms holds each platform's packages to the kinds that name it.
func TestWidgetPlatforms(t *testing.T) {
	p := &project{ID: "dev.example.app", Widgets: []widgetKind{{Kind: "phone", Platforms: []string{"ios", "android"}}, {Kind: "desk", Platforms: []string{"macos"}}, {Kind: "all"}}}
	for _, tc := range []struct {
		ios       bool
		has, lack string
	}{{true, `"phone"`, `"desk"`}, {false, `"desk"`, `"phone"`}} {
		src, err := kindsSwift(p, tc.ios)
		if err != nil || !strings.Contains(src, tc.has) || strings.Contains(src, tc.lack) || !strings.Contains(src, `"all"`) {
			t.Errorf("ios=%v: Kinds.swift lacks %s or has %s: %v\n%s", tc.ios, tc.has, tc.lack, err, src)
		}
	}
	android, err := p.androidWidgets()
	if err != nil || len(android) != 2 || android[0].Kind != "phone" || android[1].Kind != "all" {
		t.Errorf("Android widgets = %+v, %v", android, err)
	}

	p.Widgets = p.Widgets[:1]
	app := t.TempDir()
	if err := addMacWidgets(t.Context(), p, app, "arm64"); err != nil {
		t.Fatal(err)
	}
	if entries, err := os.ReadDir(app); err != nil || len(entries) != 0 {
		t.Errorf("a phone's widget added %v to the macOS app: %v", entries, err)
	}
	if got := p.widgetPlist(false); got != "" {
		t.Errorf("macOS Info.plist has %s", got)
	}
	if !p.iosExtension() || !strings.Contains(p.widgetPlist(true), widgetGroupKey) {
		t.Error("the iOS app has no widget extension")
	}
	p.Widgets[0].Platforms = []string{"android"}
	if p.iosExtension() {
		t.Error("the iOS app has an extension for Android's widget")
	}
}
