package main

import (
	"bufio"
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"syscall"
	"testing"
)

func TestMacTestHostBundleInfoPlistIsIsolated(t *testing.T) {
	if runtime.GOOS != "darwin" {
		t.Skip("builds a macOS test host bundle with codesign")
	}
	dir := t.TempDir()
	writeFiles(t, dir, map[string]string{
		"go.mod":  "module example.com/machostiso\n\ngo 1.27.5\n",
		"main.go": "package main\nfunc main() {}\n",
		"main_test.go": `package main
import "testing"
func TestPass(t *testing.T) {}
`,
		"locales/en.yaml": "appName: ProdFixture\nNSCameraUsageDescription: Camera for fixture\n",
		"nsgo.yaml": `name: ProdFixture
id: dev.nsgo.test.prodfixture4691
version: 1.0.0
i18n:
  source: en
  dir: locales
file_types:
  - name: Fixture Document
    extensions: [nsgo4691unit]
    conforms: [public.data]
  - name: Fixture Folder
    folders: true
url_schemes: [nsgo4691unit]
apple:
  info:
    NSCameraUsageDescription: Camera for fixture
    CFBundleDisplayName: ProdFixture Display
    NSServices:
      - NSMenuItem:
          default: Fixture Service
`,
	})
	p, err := load(dir)
	if err != nil {
		t.Fatal(err)
	}
	p.testBinary = true

	for _, offscreen := range []bool{false, true} {
		name := "visible"
		if offscreen {
			name = "offscreen"
		}
		t.Run(name, func(t *testing.T) {
			outDir := t.TempDir()
			test := macTestProject(p, offscreen)
			app, err := buildMacApp(t.Context(), test, outDir, runtime.GOARCH)
			if err != nil {
				t.Fatalf("buildMacApp: %v", err)
			}
			if filepath.Base(app) != "ProdFixture Test.app" {
				t.Fatalf("bundle base = %q, want ProdFixture Test.app", filepath.Base(app))
			}
			raw, err := os.ReadFile(filepath.Join(app, "Contents", "Info.plist"))
			if err != nil {
				t.Fatal(err)
			}
			decoded, err := decodePlist(raw)
			if err != nil {
				t.Fatalf("decode Info.plist: %v", err)
			}
			info, ok := decoded.(map[string]any)
			if !ok {
				t.Fatalf("Info.plist root = %T, want dict", decoded)
			}
			if got := info["CFBundleIdentifier"]; got != "dev.nsgo.test.prodfixture4691.nsgotest" {
				t.Errorf("CFBundleIdentifier = %v, want dev.nsgo.test.prodfixture4691.nsgotest", got)
			}
			if got := info["CFBundleName"]; got != "ProdFixture Test" {
				t.Errorf("CFBundleName = %v, want ProdFixture Test", got)
			}
			if got := info["CFBundleExecutable"]; got != "ProdFixture Test" {
				t.Errorf("CFBundleExecutable = %v, want ProdFixture Test", got)
			}
			for _, forbidden := range []string{
				"CFBundleDisplayName",
				"CFBundleDocumentTypes",
				"UTExportedTypeDeclarations",
				"UTImportedTypeDeclarations",
				"CFBundleURLTypes",
				"NSServices",
			} {
				if v, exists := info[forbidden]; exists {
					t.Errorf("Info.plist unexpectedly contains %s = %v", forbidden, v)
				}
			}
			if got := info["NSCameraUsageDescription"]; got != "Camera for fixture" {
				t.Errorf("NSCameraUsageDescription = %v, want Camera for fixture", got)
			}
			if offscreen {
				if got := info["LSUIElement"]; got != true {
					t.Errorf("offscreen LSUIElement = %v, want true", got)
				}
			} else if _, exists := info["LSUIElement"]; exists {
				t.Errorf("visible Info.plist unexpectedly set LSUIElement = %v", info["LSUIElement"])
			}

			stringsPath := filepath.Join(app, "Contents", "Resources", "en.lproj", "InfoPlist.strings")
			stringsData, err := os.ReadFile(stringsPath)
			if err != nil {
				t.Fatalf("read InfoPlist.strings: %v", err)
			}
			if strings.Contains(string(stringsData), "CFBundleDisplayName") || strings.Contains(string(stringsData), "CFBundleName") {
				t.Errorf("InfoPlist.strings overrode bundle name:\n%s", stringsData)
			}
			if !strings.Contains(string(stringsData), `"NSCameraUsageDescription"`) {
				t.Errorf("InfoPlist.strings dropped localized usage description:\n%s", stringsData)
			}
		})
	}
}

func TestMacTestRunnerUnregistersBundleBeforeRemoval(t *testing.T) {
	if runtime.GOOS != "darwin" {
		t.Skip("builds a macOS test host bundle")
	}
	dir := t.TempDir()
	writeFiles(t, dir, map[string]string{
		"go.mod":  "module example.com/macunreg\n\ngo 1.27.5\n",
		"main.go": "package main\nfunc main() {}\n",
		"main_test.go": `package main
import "testing"
func TestPass(t *testing.T) {}
`,
		"nsgo.yaml": "name: UnregFixture\nid: dev.nsgo.test.unreg4691\nversion: 1.0.0\n",
	})
	p, err := load(dir)
	if err != nil {
		t.Fatal(err)
	}
	p.testBinary = true

	var unregistered string
	var existedAtUnregister bool
	prev := unregisterMacTestBundle
	unregisterMacTestBundle = func(app string) {
		unregistered = app
		_, statErr := os.Stat(app)
		existedAtUnregister = statErr == nil
	}
	t.Cleanup(func() { unregisterMacTestBundle = prev })

	runner, err := targetFor(t.Context(), p, testOptions{target: "macos"})
	if err != nil {
		t.Fatalf("targetFor: %v", err)
	}
	runner.close()

	if unregistered == "" || filepath.Base(unregistered) != "UnregFixture Test.app" {
		t.Fatalf("unregistered = %q, want .../UnregFixture Test.app", unregistered)
	}
	if !existedAtUnregister {
		t.Fatalf("bundle %q was already removed before unregister ran", unregistered)
	}
	if _, err := os.Stat(filepath.Dir(unregistered)); !os.IsNotExist(err) {
		t.Fatalf("run directory %q still exists after close: %v", filepath.Dir(unregistered), err)
	}
}

// TestMacTestHostLaunchServicesIsolation verifies end-to-end on macOS that a
// normal native offscreen test run uses an isolated bundle identity, does not
// hijack a registered production app's document or URL scheme handlers, leaves
// an already-running production instance untouched, and removes its temporary
// Launch Services registration when the runner closes (#4691).
func TestMacTestHostLaunchServicesIsolation(t *testing.T) {
	if runtime.GOOS != "darwin" {
		t.Skip("macOS Launch Services regression test")
	}
	if testing.Short() {
		t.Skip("builds and runs a native macOS test host")
	}
	if _, err := os.Stat(macLSRegisterPath); err != nil {
		t.Skipf("lsregister unavailable: %v", err)
	}

	var rnd [4]byte
	if _, err := rand.Read(rnd[:]); err != nil {
		t.Fatal(err)
	}
	token := hex.EncodeToString(rnd[:])
	prodID := "dev.nsgo.test.iso4691." + token
	testID := prodID + ".nsgotest"
	ext := "nsgo4691" + token
	scheme := "nsgo4691" + token

	keyOnNSGo(t, "")
	root, err := filepath.Abs("../..")
	if err != nil {
		t.Fatal(err)
	}
	sum, err := os.ReadFile(filepath.Join(root, "go.sum"))
	if err != nil {
		t.Fatal(err)
	}
	mod, err := os.ReadFile(filepath.Join(root, "go.mod"))
	if err != nil {
		t.Fatal(err)
	}
	goMod := strings.Replace(string(mod), "module github.com/nsgo-dev/nsgo", "module example.com/iso4691", 1)
	goMod, _, _ = strings.Cut(goMod, "\ntool ")
	goMod += "\nrequire github.com/nsgo-dev/nsgo v0.0.0\n\nreplace github.com/nsgo-dev/nsgo => " + root + "\n"

	// Launch Services ignores bundles under /var/folders/.../T/ as default
	// handlers, so place both the fixture project (whose .nsgo/test/macos/run-*
	// test host lives beside it) and the registered production app under the
	// gitignored repository .nsgo directory and remove it in t.Cleanup.
	nsgoWorkBase := filepath.Join(root, ".nsgo")
	if err := os.MkdirAll(nsgoWorkBase, 0o755); err != nil {
		t.Fatal(err)
	}
	workRoot, err := os.MkdirTemp(nsgoWorkBase, "mac-host-iso-")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(workRoot) })

	dir := filepath.Join(workRoot, "project")
	writeFiles(t, dir, map[string]string{
		"go.mod": goMod,
		"go.sum": string(sum),
		"nsgo.yaml": fmt.Sprintf(`name: IsoFixture
id: %s
version: 1.0.0
file_types:
  - name: Iso4691 Document
    extensions: [%s]
    conforms: [public.data]
url_schemes: [%s]
`, prodID, ext, scheme),
		// Minimal production binary that signals readiness on stdout and stays
		// alive until stdin closes or a signal arrives, with no GUI window.
		"main.go": `package main

import (
	"fmt"
	"io"
	"os"
)

func main() {
	fmt.Println("ready")
	_, _ = io.Copy(io.Discard, os.Stdin)
}
`,
		"app_test.go": fmt.Sprintf(`package main

import (
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"

	_ "github.com/nsgo-dev/nsgo"
	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/nsgotest"
)

func TestMain(m *testing.M) { nsgotest.Main(m) }

func TestNativeHostIsIsolated(t *testing.T) {
	if got := core.App().ID; got != %q {
		t.Fatalf("core.App().ID = %%q, want %s", got)
	}
	if got := core.App().Name; got != "IsoFixture Test" {
		t.Fatalf("core.App().Name = %%q, want IsoFixture Test", got)
	}
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	plistPath := filepath.Join(filepath.Dir(exe), "..", "Info.plist")
	raw, err := os.ReadFile(plistPath)
	if err != nil {
		t.Fatal(err)
	}
	plist := string(raw)
	if !strings.Contains(plist, "<string>%s</string>") {
		t.Fatalf("live Info.plist missing isolated bundle ID:\n%%s", plist)
	}
	for _, forbidden := range []string{"CFBundleDocumentTypes", "CFBundleURLTypes", "UTExportedTypeDeclarations"} {
		if strings.Contains(plist, forbidden) {
			t.Fatalf("live Info.plist unexpectedly contains %%s:\n%%s", forbidden, plist)
		}
	}

	var pressed atomic.Bool
	app := nsgotest.Start(t, func(*core.Scope) core.Node {
		return core.View{
			TestID: "box",
			Style:  core.Style{Width: core.Pt(120), Height: core.Pt(80), Background: core.RGB(0x336699)},
			OnPress: func(core.PressEvent) {
				pressed.Store(true)
			},
		}
	}, nsgotest.Size(120, 80))
	app.Press("id:box")
	if !pressed.Load() {
		t.Fatal("offscreen native view did not receive press")
	}
}
`, testID, testID, testID),
	})

	p, err := load(dir)
	if err != nil {
		t.Fatal(err)
	}

	// Build and register a real "installed" production app bundle, then start a
	// running production process from it.
	prodDir := filepath.Join(workRoot, "installed")
	if err := os.MkdirAll(prodDir, 0o755); err != nil {
		t.Fatal(err)
	}
	prodApp, err := buildMacApp(t.Context(), p, prodDir, runtime.GOARCH)
	if err != nil {
		t.Fatalf("build production app: %v", err)
	}
	prodAppReal := prodApp
	if resolved, err := filepath.EvalSymlinks(prodApp); err == nil {
		prodAppReal = resolved
	}
	if out, err := exec.CommandContext(t.Context(), macLSRegisterPath, "-f", prodAppReal).CombinedOutput(); err != nil {
		t.Fatalf("lsregister -f production app: %v\n%s", err, out)
	}
	t.Cleanup(func() {
		_ = exec.Command(macLSRegisterPath, "-u", prodAppReal).Run()
	})

	prodBin := filepath.Join(prodAppReal, "Contents", "MacOS", p.Name)
	prodCmd := exec.Command(prodBin)
	prodIn, err := prodCmd.StdinPipe()
	if err != nil {
		t.Fatal(err)
	}
	prodOut, err := prodCmd.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	if err := prodCmd.Start(); err != nil {
		t.Fatalf("start production app: %v", err)
	}
	t.Cleanup(func() {
		_ = prodIn.Close()
		if prodCmd.Process != nil {
			_ = prodCmd.Process.Kill()
		}
		_ = prodCmd.Wait()
	})
	if line, err := bufio.NewReader(prodOut).ReadString('\n'); err != nil || strings.TrimSpace(line) != "ready" {
		t.Fatalf("production app ready line = %q, %v", line, err)
	}

	sampleFile := filepath.Join(t.TempDir(), "sample."+ext)
	if err := os.WriteFile(sampleFile, []byte("hello"), 0o644); err != nil {
		t.Fatal(err)
	}
	checkHandler := func(phase, kind, arg string) {
		t.Helper()
		got, err := macDefaultHandlerPath(t, kind, arg)
		if err != nil {
			t.Fatalf("%s: query %s handler: %v", phase, kind, err)
		}
		if got != prodAppReal {
			t.Fatalf("%s: %s handler = %q, want production app %q", phase, kind, got, prodAppReal)
		}
	}
	checkHandler("before test", "file", sampleFile)
	checkHandler("before test", "url", scheme+"://probe")

	// Run the fixture's native macOS test through nsgo test -target macos -offscreen.
	testProj, err := loadForTest(dir, nil)
	if err != nil {
		t.Fatal(err)
	}
	if err := runTests(t.Context(), testProj, testOptions{target: "macos", offscreen: true}); err != nil {
		t.Fatalf("runTests -target macos -offscreen: %v", err)
	}

	// Production process must still be alive and untouched.
	if err := prodCmd.Process.Signal(syscall.Signal(0)); err != nil {
		t.Fatalf("production process stopped during test run: %v", err)
	}

	// Production app must still be the default handler for both the synthetic
	// document extension and custom URL scheme.
	checkHandler("after test", "file", sampleFile)
	checkHandler("after test", "url", scheme+"://probe")

	// No stale Launch Services entry for the isolated test bundle or temporary
	// run directory should remain after runner teardown.
	dump, err := exec.CommandContext(t.Context(), macLSRegisterPath, "-dump").Output()
	if err != nil {
		t.Fatalf("lsregister -dump: %v", err)
	}
	dumpStr := string(dump)
	if strings.Contains(dumpStr, testID) {
		t.Errorf("Launch Services dump still contains isolated test bundle ID %s", testID)
	}
	testCacheDir := filepath.Join(dir, ".nsgo", "test", "macos")
	if resolved, err := filepath.EvalSymlinks(testCacheDir); err == nil {
		testCacheDir = resolved
	}
	if strings.Contains(dumpStr, testCacheDir) {
		t.Errorf("Launch Services dump still references temporary test bundle under %s", testCacheDir)
	}
}

func macDefaultHandlerPath(t *testing.T, kind, target string) (string, error) {
	t.Helper()
	var script string
	switch kind {
	case "file":
		script = `ObjC.import("AppKit");
function run(argv) {
	const u = $.NSURL.fileURLWithPath(argv[0]);
	const app = $.NSWorkspace.sharedWorkspace.URLForApplicationToOpenURL(u);
	return app.isNil() ? "" : app.path.js;
}`
	case "url":
		script = `ObjC.import("AppKit");
function run(argv) {
	const u = $.NSURL.URLWithString(argv[0]);
	const app = $.NSWorkspace.sharedWorkspace.URLForApplicationToOpenURL(u);
	return app.isNil() ? "" : app.path.js;
}`
	default:
		return "", fmt.Errorf("unknown handler query kind %q", kind)
	}
	out, err := exec.CommandContext(t.Context(), "osascript", "-l", "JavaScript", "-e", script, "--", target).CombinedOutput()
	if err != nil {
		return "", fmt.Errorf("osascript: %w\n%s", err, out)
	}
	p := strings.TrimSpace(string(out))
	if p == "" {
		return "", nil
	}
	if resolved, err := filepath.EvalSymlinks(p); err == nil {
		return resolved, nil
	}
	return p, nil
}
