package main

import (
	"encoding/json"
	"slices"
	"strings"
	"testing"
)

func capTargetsForTest(t *testing.T, names ...string) []capTargetEnv {
	t.Helper()
	expanded, err := expandTargets(names)
	if err != nil {
		t.Fatalf("expandTargets(%v): %v", names, err)
	}
	var out []capTargetEnv
	for _, bt := range expanded {
		te, ok := buildTargetToCapEnv(bt, nil)
		if !ok {
			t.Fatalf("buildTargetToCapEnv(%q) failed", bt)
		}
		out = append(out, te)
	}
	return out
}

func TestFindPlatformCapabilityIssues(t *testing.T) {
	dir := t.TempDir()
	writeFiles(t, dir, map[string]string{
		"go.mod": "module example.com/app\n\ngo 1.26\n",
		"state.go": `package main

import "github.com/nsgo-dev/nsgo/core"

type appState struct {
	cx  *core.Scope
	ref *core.Ref
}

type unrelated struct{}

func (*unrelated) Capture() {}
func (*unrelated) LockPointer() {}
`,
		"main.go": `package main

import (
	"github.com/nsgo-dev/nsgo/base"
	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/desktop"
	"github.com/nsgo-dev/nsgo/mobile"
	"github.com/nsgo-dev/nsgo/ui"
)

func app(cx *core.Scope, st *appState, u *unrelated) {
	_ = core.WebView{}
	_ = base.MenuButton{}
	_ = ui.ShortcutInput{}
	desktop.OpenWindow(cx, desktop.WindowOptions{}, nil)
	mobile.SavePhoto(cx, mobile.PhotoSaveOptions{}, nil)
	_ = core.AlertConfig{Input: &core.AlertInput{}}
	_ = core.AlertConfig{Input: nil}
	cfg := core.AlertConfig{}
	cfg.Input = &core.AlertInput{}
	cx.SignInWithApple(core.AppleSignInOptions{}, nil)
	st.ref.LockPointer()
	st.cx.RenderDrawing(nil, core.Size{}, 1, nil)
	// Unrelated receiver methods must not trigger false positives.
	u.Capture()
	u.LockPointer()
}
`,
		"main_test.go": `package main

import "github.com/nsgo-dev/nsgo/core"

func testOnly() {
	_ = core.WebView{}
}
`,
	})

	targets := capTargetsForTest(t, "macos_arm64", "tvos", "watchos", "web")
	findings := findPlatformCapabilityIssues(dir, targets)

	var got []string
	for _, f := range findings {
		got = append(got, f.File+":"+f.message())
	}
	want := []string{
		"main.go:core.WebView (webview): unsupported on tvos, watchos; partial on web",
		"main.go:base.MenuButton (desktop_windows_and_menus): unsupported on watchos; partial on tvos",
		"main.go:ui.ShortcutInput (gestures_and_input): unsupported on watchos; partial on tvos",
		"main.go:desktop.OpenWindow (desktop_windows_and_menus): unsupported on tvos, watchos, web",
		"main.go:mobile.SavePhoto (files_clipboard_and_drag): unsupported on macos, tvos, watchos, web",
		"main.go:core.Scope.SignInWithApple (system_services): unsupported on watchos, web",
		"main.go:core.Ref.LockPointer (gestures_and_input): unsupported on tvos, watchos",
		"main.go:core.Scope.RenderDrawing (canvas): unsupported on watchos", // wait: check canvas on watchos!
	}
	// RenderDrawing is supported on macos, tvos, watchos, web (canvas domain is supported on all 4!).
	want = want[:len(want)-1]
	if !slices.Equal(got, want) {
		t.Fatalf("findings =\n  %s\nwant\n  %s", strings.Join(got, "\n  "), strings.Join(want, "\n  "))
	}
	if findings[0].Line != 12 || findings[0].Column <= 1 {
		t.Errorf("first finding position = %s:%d:%d, want line 12 col > 1", findings[0].File, findings[0].Line, findings[0].Column)
	}

	// AlertConfig.Input is supported on watchos, partial on mini programs, and unsupported on harmonyos.
	alertDir := t.TempDir()
	writeFiles(t, alertDir, map[string]string{
		"go.mod": "module example.com/app\n\ngo 1.26\n",
		"main.go": `package main

import "github.com/nsgo-dev/nsgo/core"

func ask() {
	_ = core.AlertConfig{Input: &core.AlertInput{}}
	cfg := core.AlertConfig{}
	cfg.Input = &core.AlertInput{}
}
`,
	})
	alertTargets := capTargetsForTest(t, "watchos", "miniprogram_wechat", "harmonyos")
	alertFindings := findPlatformCapabilityIssues(alertDir, alertTargets)
	var gotAlert []string
	for _, f := range alertFindings {
		gotAlert = append(gotAlert, f.File+":"+f.message())
	}
	wantAlert := []string{
		"main.go:core.AlertConfig.Input (system_services): unsupported on harmonyos; partial on miniprogram",
		"main.go:core.AlertConfig.Input (system_services): unsupported on harmonyos; partial on miniprogram",
	}
	if !slices.Equal(gotAlert, wantAlert) {
		t.Fatalf("alert findings =\n  %s\nwant\n  %s", strings.Join(gotAlert, "\n  "), strings.Join(wantAlert, "\n  "))
	}
}

func TestPlatformCapabilityBuildTagSuppression(t *testing.T) {
	dir := t.TempDir()
	writeFiles(t, dir, map[string]string{
		"go.mod": "module example.com/app\n\ngo 1.26\n",
		"mac_only.go": `//go:build darwin && !ios

package main

import (
	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/desktop"
)

func macOnly(cx *core.Scope) {
	desktop.SetDockVisible(cx, true)
	desktop.OpenWindow(cx, desktop.WindowOptions{}, nil)
}
`,
		"win_only_windows.go": `package main

import (
	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/desktop"
)

func winOnly(cx *core.Scope) {
	// Supported on windows -> no warning.
	desktop.OpenWindow(cx, desktop.WindowOptions{}, nil)
	// Unsupported on windows -> still warns on windows alone.
	desktop.SetDockVisible(cx, true)
}
`,
		"non_watch.go": `//go:build !nsgowatch && !nsgotui && !nsgominiprogram && !nsgoharmony

package main

import "github.com/nsgo-dev/nsgo/core"

func alertPrompt() {
	_ = core.AlertConfig{Input: &core.AlertInput{}}
}
`,
	})

	targets := capTargetsForTest(t, "macos_arm64", "windows_x64", "ios", "tvos", "watchos", "web")
	findings := findPlatformCapabilityIssues(dir, targets)
	if len(findings) != 1 {
		t.Fatalf("got %d findings (%+v), want exactly 1 (SetDockVisible on windows)", len(findings), findings)
	}
	f := findings[0]
	if f.File != "win_only_windows.go" || f.Symbol != "desktop.SetDockVisible" || !slices.Equal(f.Unsupported, []string{"windows"}) {
		t.Fatalf("finding = %+v", f)
	}
}

func TestPlatformCapabilityRuntimeGuardSuppression(t *testing.T) {
	dir := t.TempDir()
	writeFiles(t, dir, map[string]string{
		"go.mod": "module example.com/app\n\ngo 1.26\n",
		"guarded.go": `package main

import (
	"runtime"

	"github.com/nsgo-dev/nsgo/base"
	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/desktop"
	"github.com/nsgo-dev/nsgo/mobile"
)

func guardedIf(cx *core.Scope) core.Node {
	if cx.Env().HasWebView() {
		return core.WebView{}
	}
	if desktop.IsAvailable(cx) {
		desktop.OpenWindow(cx, desktop.WindowOptions{}, nil)
	}
	env := cx.Env()
	if env.CanPickScreenColor() {
		cx.PickScreenColor(nil)
		return base.ColorEyeDropper{}
	}
	if runtime.GOOS == "darwin" {
		desktop.SetDockVisible(cx, true)
	}
	if env.OS() == core.OSMacOS || env.OS() == core.OSWindows {
		desktop.SetAppIcon(cx, nil)
	}
	if env.OS() == core.OSIOS && env.Idiom() != core.IdiomTV && env.Idiom() != core.IdiomWatch {
		return core.WebView{}
	}
	if mobile.IsAvailable(cx) {
		mobile.SavePhoto(cx, mobile.PhotoSaveOptions{}, nil)
	}
	if cx.CanWatchPointer() {
		cx.WatchPointer(nil)
	}
	if cx.CanReadIdleTime() {
		cx.IdleTime(nil)
	}
	return nil
}

func guardedEarlyReturn(cx *core.Scope, disabled bool) core.Node {
	if !cx.Env().HasWebView() || disabled {
		return nil
	}
	return core.WebView{}
}

func guardedSwitch(cx *core.Scope) {
	switch cx.Env().OS() {
	case core.OSMacOS:
		desktop.SetDockVisible(cx, true)
	case core.OSWindows:
		desktop.SetAppIcon(cx, nil)
	default:
	}
	switch runtime.GOOS {
	case "darwin", "windows", "linux":
		desktop.OpenWindow(cx, desktop.WindowOptions{}, nil)
	}
}

func guardedShowAndClosure(cx *core.Scope) core.Node {
	return core.View{
		Children: []core.Node{
			core.Show{
				When: cx.Env().HasWebView,
				Then: func(cx *core.Scope) core.Node {
					return core.WebView{}
				},
			},
			core.Show{
				When: func() bool { return cx.Env().CanSignInWithApple() },
				Then: func(cx *core.Scope) core.Node {
					return core.View{
						OnPress: func() {
							cx.SignInWithApple(core.AppleSignInOptions{}, nil)
						},
					}
				},
			},
		},
	}
}

func guardedInlineComment(cx *core.Scope) {
	_ = core.WebView{} // nsgo:allow-capability core.WebView
	// nsgo:allow-capability
	desktop.NewTray(cx, desktop.TrayOptions{})
}
`,
	})

	targets := capTargetsForTest(t, "macos_arm64", "windows_x64", "linux_x64", "ios", "tvos", "watchos", "android_arm64", "web")
	findings := findPlatformCapabilityIssues(dir, targets)
	if len(findings) != 0 {
		t.Fatalf("guarded code triggered unexpected capability findings: %+v", findings)
	}
}

func TestPlatformCapabilityGuardDoesNotLeakOutsideBranch(t *testing.T) {
	dir := t.TempDir()
	writeFiles(t, dir, map[string]string{
		"go.mod": "module example.com/app\n\ngo 1.26\n",
		"leak.go": `package main

import "github.com/nsgo-dev/nsgo/core"

func leak(cx *core.Scope) {
	if cx.Env().HasWebView() {
		_ = core.WebView{}
	}
	// Unguarded after non-exiting if block: must still warn.
	_ = core.WebView{}
}
`,
	})

	targets := capTargetsForTest(t, "macos_arm64", "tvos")
	findings := findPlatformCapabilityIssues(dir, targets)
	if len(findings) != 1 || findings[0].Line != 10 {
		t.Fatalf("findings = %+v, want 1 finding on line 10", findings)
	}
}

func TestCheckPlatformCapabilitiesCLI(t *testing.T) {
	dir := t.TempDir()
	writeFiles(t, dir, map[string]string{
		"go.mod":          "module example.com/app\n\ngo 1.26\n\nrequire github.com/nsgo-dev/nsgo v0.0.0\n\nreplace github.com/nsgo-dev/nsgo => ./stubnsgo\n",
		"stubnsgo/go.mod": "module github.com/nsgo-dev/nsgo\n\ngo 1.26\n",
		"stubnsgo/core/core.go": `package core

type Scope struct{}
type Env struct{}
type WebView struct{}

func (*Scope) Env() *Env { return nil }
func (*Env) HasWebView() bool { return false }
`,
		"stubnsgo/desktop/desktop.go": `package desktop

import "github.com/nsgo-dev/nsgo/core"

type WindowOptions struct{}

func OpenWindow(cx *core.Scope, opts WindowOptions, content func(*core.Scope)) {}
func IsAvailable(cx *core.Scope) bool { return false }
`,
		"nsgo.yaml": "name: CapDemo\nid: dev.example.capdemo\nversion: 0.1.0\nbuild:\n  targets: [macos_arm64, tvos, web]\n",
		"main.go": `package main

import (
	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/desktop"
)

func main() {
	var cx *core.Scope
	_ = core.WebView{}
	desktop.OpenWindow(cx, desktop.WindowOptions{}, nil)
	if cx.Env().HasWebView() {
		_ = core.WebView{}
	}
	if desktop.IsAvailable(cx) {
		desktop.OpenWindow(cx, desktop.WindowOptions{}, nil)
	}
}
`,
	})

	stdout, stderr, err := runCheckCLI(t, dir, "check", "-format", "json")
	if err != nil {
		t.Fatalf("nsgo check -format json failed on capability warnings: %v\nstdout: %s\nstderr: %s", err, stdout, stderr)
	}
	var rep checkJSONReport
	if jerr := json.Unmarshal([]byte(stdout), &rep); jerr != nil {
		t.Fatalf("invalid JSON: %v\nstdout: %s", jerr, stdout)
	}
	if !rep.OK || rep.Errors != 0 || rep.Warnings != 2 || len(rep.Diagnostics) != 2 {
		t.Fatalf("report = %+v, want ok=true errors=0 warnings=2", rep)
	}
	if d := rep.Diagnostics[0]; d.Code != "nsgo-platform-capability" || d.Severity != "warning" || d.File != "main.go" || d.Line != 10 ||
		!strings.Contains(d.Message, "core.WebView") || !strings.Contains(d.Message, "unsupported on tvos") || !strings.Contains(d.Message, "partial on web") {
		t.Fatalf("diag[0] = %+v", d)
	}
	if d := rep.Diagnostics[1]; d.Code != "nsgo-platform-capability" || d.Severity != "warning" || d.File != "main.go" || d.Line != 11 ||
		!strings.Contains(d.Message, "desktop.OpenWindow") || !strings.Contains(d.Message, "unsupported on tvos, web") {
		t.Fatalf("diag[1] = %+v", d)
	}

	// Human output prints warnings on stderr with file:line:col and still exits 0.
	_, humanStderr, err := runCheckCLI(t, dir, "check")
	if err != nil {
		t.Fatalf("nsgo check failed on capability warnings: %v\nstderr: %s", err, humanStderr)
	}
	if !strings.Contains(humanStderr, "main.go:10:") || !strings.Contains(humanStderr, "core.WebView") || !strings.Contains(humanStderr, "unsupported on tvos") {
		t.Errorf("human stderr missing WebView capability warning:\n%s", humanStderr)
	}

	// Explicit -target overrides nsgo.yaml's targets (use the host target so the
	// default test matrix never triggers a cross-target go vet).
	if hostTarget := hostTargetName(); hostTarget != "" {
		stdout, stderr, err = runCheckCLI(t, dir, "check", "-target", hostTarget, "-format", "json")
		if err != nil {
			t.Fatalf("nsgo check -target %s failed: %v\nstdout: %s\nstderr: %s", hostTarget, err, stdout, stderr)
		}
		var hostRep checkJSONReport
		if jerr := json.Unmarshal([]byte(stdout), &hostRep); jerr != nil {
			t.Fatalf("invalid JSON: %v\nstdout: %s", jerr, stdout)
		}
		if !hostRep.OK || hostRep.Errors != 0 || hostRep.Warnings != 0 {
			t.Fatalf("%s report = %+v, want 0 warnings (both APIs supported on desktop host)", hostTarget, hostRep)
		}
	}
}

func TestCapabilityTargetsForProject(t *testing.T) {
	dir := t.TempDir()
	writeFiles(t, dir, map[string]string{
		"nsgo.yaml": "name: TargetDemo\nid: dev.example.targetdemo\nversion: 0.1.0\nbuild:\n  targets: [macos_arm64, tvos, web]\n",
	})
	p, err := load(dir)
	if err != nil {
		t.Fatal(err)
	}

	canonicalOf := func(envs []capTargetEnv) []string {
		var out []string
		for _, e := range envs {
			if !slices.Contains(out, e.canonical) {
				out = append(out, e.canonical)
			}
		}
		return out
	}

	if got, want := canonicalOf(capabilityTargetsForProject(p, "")), []string{"macos", "tvos", "web"}; !slices.Equal(got, want) {
		t.Errorf("default nsgo.yaml targets = %v, want %v", got, want)
	}
	if got, want := canonicalOf(capabilityTargetsForProject(p, "watchos,android_arm64")), []string{"watchos", "android"}; !slices.Equal(got, want) {
		t.Errorf("-target override = %v, want %v", got, want)
	}

	bareDir := t.TempDir()
	bare, err := loadOrDir(bareDir)
	if err != nil {
		t.Fatal(err)
	}
	if got := capabilityTargetsForProject(bare, ""); len(got) != 0 {
		t.Errorf("bare project without -target = %v, want none", got)
	}
	if got, want := canonicalOf(capabilityTargetsForProject(bare, "web,tvos")), []string{"web", "tvos"}; !slices.Equal(got, want) {
		t.Errorf("bare project with -target = %v, want %v", got, want)
	}
}
