package moduletest

import (
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

// A pull request builds the targets and tag sets it can affect (.github/scripts/changes.sh and scoped.sh): code every platform shares builds everything, a docs-only change nothing, and a change to one platform's own code that platform alone.
func TestChangeScope(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("the scripts run under bash on Linux and macOS runners")
	}
	for _, tool := range []string{"bash", "git"} {
		if _, err := exec.LookPath(tool); err != nil {
			t.Skipf("no %s", tool)
		}
	}
	root, err := filepath.Abs(moduleRoot)
	if err != nil {
		t.Fatal(err)
	}
	changes := filepath.Join(root, ".github", "scripts", "changes.sh")
	scoped := filepath.Join(root, ".github", "scripts", "scoped.sh")
	all := "code=true apple=true apple_own=true windows=true windows_ime=true android=true web=true linux=true"
	// Every answer but apple_own, which shared code does not set, and windows_ime, which core/ alone of the shared code below does.
	shared := "code=true apple=true apple_own=false windows=true windows_ime=false android=true web=true linux=true"
	// Shared code that only Apple's targets run, or that runs under their backends.
	appleOwn := strings.Replace(shared, "apple_own=false", "apple_own=true", 1)
	const secondary = "macos_x64,windows_arm64,linux_arm64,tui_linux_arm64"
	for _, tc := range []struct {
		files                    []string
		answers, matrix, targets string
	}{
		{[]string{"core/view.go"}, strings.Replace(all, "apple_own=true", "apple_own=false", 1), "1", secondary},
		{[]string{"go.mod"}, all, "1", secondary},
		{[]string{"cmd/nsgo/build.go"}, shared, "1", secondary},
		// The tool runs on one system to build for all of them, and embeds the Swift it compiles for Apple's.
		{[]string{"cmd/nsgo/steam_linux_runtime.go"}, shared, "1", secondary},
		{[]string{"cmd/nsgo/publish_android_stores.go"}, shared, "1", secondary},
		{[]string{"cmd/nsgo/widgets/Widgets.swift"}, appleOwn, "1", secondary},
		// Headers several platforms include.
		{[]string{"internal/purego/abi_arm64.h"}, appleOwn, "1", secondary},
		{[]string{"internal/purego/internal/fakecgo/abi_arm64.h"}, appleOwn, "1", secondary},
		{[]string{"internal/purego/internal/fakecgo/abi_ppc64x.h"}, appleOwn, "1", secondary},
		{[]string{"nativeext/include/nsgo_nativeext.h"}, shared, "1", secondary},
		// A GOOS inside a file name constrains nothing, nor does one that ends another extension's.
		{[]string{"ble/ble_linux_classic.go"}, shared, "1", secondary},
		{[]string{"internal/purego/internal/fakecgo/trampolines_arm64_android_arm64.s"}, appleOwn, "1", secondary},
		{[]string{"internal/platform/android/runtime/runtime.go"}, "code=true apple=false apple_own=false windows=true windows_ime=false android=true web=true linux=true", "windows,android,js,linux,tags,modules", "windows_arm64,linux_arm64,tui_linux_arm64"},
		{[]string{"docs/public/en/testing.md", "changelog.d/x.md"}, "code=false apple=false apple_own=false windows=false windows_ime=false android=false web=false linux=false", "tags,modules", ""},
		// One platform's own directory, a header in it included.
		{[]string{"internal/platform/macos/window.go", "internal/platform/apple/bridge.h"}, "code=true apple=true apple_own=true windows=false windows_ime=false android=false web=false linux=false", "darwin,ios,tags,modules", "macos_x64"},
		{[]string{"core/view.go", "ble/ble_darwin.go"}, all, "1", secondary},
		{[]string{"cmd/nsgo/ios.go"}, appleOwn, "1", secondary},
		{[]string{"internal/platform/windows/window.go", "internal/platform/windows/com.h"}, "code=true apple=false apple_own=false windows=true windows_ime=true android=false web=false linux=false", "windows,tags,modules", "windows_arm64"},
		{[]string{"internal/platform/linux/window.go", "internal/platform/linux/gtk.h"}, "code=true apple=false apple_own=false windows=false windows_ime=false android=true web=false linux=true", "android,linux,tags,modules", "linux_arm64,tui_linux_arm64"},
		{[]string{"internal/platform/android/view.go", "internal/platform/android/jni.h"}, "code=true apple=false apple_own=false windows=false windows_ime=false android=true web=false linux=false", "android,tags,modules", ""},
		{[]string{"internal/platform/web/canvas.go", "internal/platform/miniprogram/app.go"}, "code=true apple=false apple_own=false windows=false windows_ime=false android=false web=true linux=false", "js,tags,modules", ""},
		// A file name the go command constrains; apple and windows answer true for any code outside a platform's directory.
		{[]string{"internal/restart/restart_windows.go", "internal/restart/restart_windows_test.go", "ble/ble_windows_arm64.go"}, "code=true apple=true apple_own=false windows=true windows_ime=false android=false web=false linux=false", "darwin,ios,windows,tags,modules", "macos_x64,windows_arm64"},
		{[]string{"ble/ble_linux.go"}, "code=true apple=true apple_own=false windows=true windows_ime=false android=true web=false linux=true", "darwin,ios,windows,android,linux,tags,modules", secondary},
	} {
		repo := t.TempDir()
		git := func(args ...string) {
			t.Helper()
			cmd := exec.Command("git", append([]string{"-c", "user.name=t", "-c", "user.email=t@example.com", "-c", "commit.gpgsign=false"}, args...)...)
			cmd.Dir = repo
			if out, err := cmd.CombinedOutput(); err != nil {
				t.Fatalf("git %v: %v\n%s", args, err, out)
			}
		}
		git("init", "-q")
		git("commit", "-q", "--allow-empty", "-m", "base")
		for _, f := range tc.files {
			path := filepath.Join(repo, filepath.FromSlash(f))
			os.MkdirAll(filepath.Dir(path), 0o755)
			os.WriteFile(path, []byte("x\n"), 0o644)
		}
		git("add", "-A")
		git("commit", "-q", "-m", "change")

		envFile := filepath.Join(t.TempDir(), "env")
		outFile := filepath.Join(t.TempDir(), "out")
		cmd := exec.Command("bash", changes)
		cmd.Dir = repo
		cmd.Env = append(os.Environ(), "EVENT=pull_request", "GITHUB_OUTPUT="+outFile, "GITHUB_ENV="+envFile)
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("%v: changes.sh: %v\n%s", tc.files, err, out)
		}
		out, _ := os.ReadFile(outFile)
		if got := strings.Join(strings.Fields(string(out)), " "); got != tc.answers {
			t.Errorf("%v: changes.sh answers %q, want %q", tc.files, got, tc.answers)
		}
		data, _ := os.ReadFile(envFile)
		env := append(os.Environ(), strings.Fields(string(data))...)
		run := func(args ...string) string {
			cmd := exec.Command("bash", append([]string{scoped}, args...)...)
			cmd.Env = env
			out, err := cmd.Output()
			if err != nil {
				t.Fatalf("%v: scoped.sh %v: %v", tc.files, args, err)
			}
			return strings.TrimSpace(string(out))
		}
		if got := run("matrix"); got != tc.matrix {
			t.Errorf("%v: scoped.sh matrix = %q, want %q", tc.files, got, tc.matrix)
		}
		if got := run("targets", secondary); got != tc.targets {
			t.Errorf("%v: scoped.sh targets = %q, want %q", tc.files, got, tc.targets)
		}
	}
	// Every other event builds everything.
	outFile := filepath.Join(t.TempDir(), "out")
	cmd := exec.Command("bash", changes)
	cmd.Env = append(os.Environ(), "EVENT=all", "GITHUB_OUTPUT="+outFile, "GITHUB_ENV=")
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("changes.sh for another event: %v\n%s", err, out)
	}
	if out, _ := os.ReadFile(outFile); strings.Join(strings.Fields(string(out)), " ") != all {
		t.Errorf("changes.sh for another event answers %q, want %q", out, all)
	}
}
