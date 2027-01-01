package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"

	projectcfg "github.com/nsgo-dev/nsgo/project"
)

// intentsProject has an intent that opens the app with a text, one that the app answers, and catalogs for the texts of the first.
func intentsProject(t *testing.T) *project {
	t.Helper()
	dir := t.TempDir()
	locales := filepath.Join(dir, "locales")
	writeFiles(t, locales, map[string]string{
		"en.yaml": "start: Start a task\nstartText: What should be done?\nstartPhrase: Start a task in {app}\n",
		"ja.yaml": "start: タスクを開始\nstartPhrase: \"{app}でタスクを開始\"\n",
	})
	p := &project{Dir: dir, Name: "Example", ID: "dev.example.app", Version: "1.0.0", Intents: []projectcfg.Intent{
		{ID: "start", Title: "start", Icon: "plus", Phrases: []string{"startPhrase", "New \"task\" in {app}"}, Link: "example://start?text={text}", Parameters: []projectcfg.IntentParameter{{Name: "text", Title: "startText"}}},
		{ID: "what-is-waiting", Title: "What is waiting", Description: "Says what waits for you.", Unlocked: true},
	}}
	p.I18n.Dir, p.I18n.Source = locales, "en"
	return p
}

func TestIntentsSwift(t *testing.T) {
	p := intentsProject(t)
	src, err := intentsSwift(p)
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{
		`static var title: LocalizedStringResource = "start"`,
		`@Parameter(title: "startText", requestValueDialog: "startText") var p_text: String`,
		`try await openIntentLink("example://start?text={text}", ["text": p_text])`,
		`try await answerIntent("what-is-waiting", [:])`,
		`static var authenticationPolicy: IntentAuthenticationPolicy = .requiresAuthentication`,
		`static var description = IntentDescription("Says what waits for you.")`,
		`AppShortcut(intent: NSGoAppIntent_start(), phrases: ["Start a task in \(.applicationName)", "New \"task\" in \(.applicationName)"], shortTitle: "start", systemImageName: "plus")`,
	} {
		if !strings.Contains(src, want) {
			t.Errorf("no %s in\n%s", want, src)
		}
	}
	if strings.Count(src, "AppShortcut(") != 1 {
		t.Errorf("an intent without phrases is an App Shortcut:\n%s", src)
	}
	for _, phrase := range []string{"start", "unknown", "startNothing: Say it", "startTwice: \"{app} {app}\"", "startOther: \"{app} {name}\""} {
		key, _, isNew := strings.Cut(phrase, ":")
		if isNew {
			writeFiles(t, p.I18n.Dir, map[string]string{"en.yaml": phrase + "\n"})
		}
		p.Intents[0].Phrases = []string{key}
		if _, err := intentsSwift(p); err == nil {
			t.Errorf("takes the phrase %q", phrase)
		}
	}
}

func TestIntentLocalizations(t *testing.T) {
	p, app := intentsProject(t), t.TempDir()
	if err := p.writeIntentLocalizations(app); err != nil {
		t.Fatal(err)
	}
	for file, want := range map[string]string{
		"en.lproj/Localizable.strings":  "\"start\" = \"Start a task\";\n\"startText\" = \"What should be done?\";\n",
		"ja.lproj/Localizable.strings":  "\"start\" = \"タスクを開始\";\n\"startText\" = \"What should be done?\";\n",
		"en.lproj/AppShortcuts.strings": "\"Start a task in ${applicationName}\" = \"Start a task in ${applicationName}\";\n",
		"ja.lproj/AppShortcuts.strings": "\"Start a task in ${applicationName}\" = \"${applicationName}でタスクを開始\";\n",
	} {
		if got, err := os.ReadFile(filepath.Join(app, filepath.FromSlash(file))); err != nil || string(got) != want {
			t.Errorf("%s = %q, %v, want %q", file, got, err, want)
		}
	}
}

// TestIntentsCompile compiles the library of an app with intents and no widgets, whose metadata names the intents and the phrases.
func TestIntentsCompile(t *testing.T) {
	if runtime.GOOS != "darwin" || exec.Command("xcrun", "--sdk", "iphonesimulator", "--find", "swiftc").Run() != nil {
		t.Skip("needs Xcode")
	}
	t.Setenv("XDG_CACHE_HOME", t.TempDir())
	t.Setenv("HOME", t.TempDir()) // os.UserCacheDir reads it on macOS
	p := intentsProject(t)
	w, err := compileWidgets(t.Context(), p, iosWidgetTarget(true))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(w.exe); err == nil {
		t.Error("an app with intents alone has a widget extension")
	}
	out, err := exec.Command("nm", "-gU", w.lib).Output()
	for _, sym := range []string{"_nsgo_intent_listen", "_nsgo_intent_answer"} {
		if err != nil || !strings.Contains(string(out), sym) {
			t.Errorf("the library exports no %s: %v", sym, err)
		}
	}
	app := t.TempDir()
	if err := addIOSWidgets(t.Context(), p, app, true); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(app, "Info.plist"), encodePlist(map[string]any{"CFBundleIdentifier": p.ID, "CFBundleName": p.Name, "CFBundleDisplayName": p.Name, "CFBundleDevelopmentRegion": "en"}), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := addIOSIntents(t.Context(), p, app); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(filepath.Join(app, appIntentsMetadata, "extract.actionsdata"))
	for _, want := range []string{"NSGoAppIntent_start", "NSGoAppIntent_what_his_hwaiting", "NSGoActionIntent", "Start a task in ${applicationName}"} {
		if err != nil || !strings.Contains(string(data), want) {
			t.Errorf("the app's metadata lacks %s: %v", want, err)
		}
	}
	entries, _ := os.ReadDir(filepath.Join(app, appIntentsMetadata))
	if !slices.ContainsFunc(entries, func(e os.DirEntry) bool {
		return strings.Contains(e.Name(), "nlu") || strings.Contains(e.Name(), "ssu")
	}) {
		t.Errorf("no phrases were prepared for Siri: %v", entries)
	}
	if _, err := os.Stat(iosWidgetsAppex(app)); err == nil {
		t.Error("the app got a widget extension")
	}
}
