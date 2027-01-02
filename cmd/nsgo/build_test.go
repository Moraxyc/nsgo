package main

import (
	"context"
	"debug/pe"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/nsgo-dev/nsgo/internal/fullmatrix"
)

func TestExpandAllTargets(t *testing.T) {
	got, err := expandTargets([]string{"all"})
	if err != nil {
		t.Fatal(err)
	}
	want := goAndXcodeTargets()
	if !slices.Equal(got, want) {
		t.Fatalf("expandTargets(all) = %v, want %v", got, want)
	}
	if slices.Contains(got, "android_x64") {
		t.Error("all includes android_x64, which needs an NDK")
	}
	for _, mp := range miniProgramTargets() {
		if slices.Contains(got, mp) {
			t.Errorf("all includes %s, which only some apps fit", mp)
		}
	}
}

func TestAndroidTargetNotice(t *testing.T) {
	for _, c := range []struct {
		name    string
		target  int
		targets []string
		want    string
	}{
		{"default", 0, []string{"android_arm64"}, ""},
		{"current", androidPlayTargetSDK, []string{"android_arm64"}, ""},
		{"old", 35, []string{"android_arm64"}, "android.target_sdk 35 is below Google Play's required targetSdkVersion 36; set android.target_sdk to 36 or higher, or omit it to use NSGo's default"},
		{"universal", 35, []string{"android_universal"}, "android.target_sdk 35 is below Google Play's required targetSdkVersion 36; set android.target_sdk to 36 or higher, or omit it to use NSGo's default"},
		{"other target", 35, []string{"macos_arm64"}, ""},
	} {
		t.Run(c.name, func(t *testing.T) {
			p := project{}
			p.Android.TargetSDK = c.target
			if got := androidTargetNotice(&p, c.targets); got != c.want {
				t.Fatalf("androidTargetNotice = %q, want %q", got, c.want)
			}
		})
	}
}

func TestBuildStoreRejectsOutdatedAndroidTarget(t *testing.T) {
	p := project{}
	p.Updates.Channel = channelStore
	p.Build.Targets = []string{"android"}
	p.Android.TargetSDK = 35
	if err := buildAll(t.Context(), &p); err == nil ||
		!strings.Contains(err.Error(), "Google Play's required targetSdkVersion 36") ||
		!strings.Contains(err.Error(), "set android.target_sdk to 36 or higher") {
		t.Fatalf("buildAll = %v, want the Play requirement and how to fix it", err)
	}
}

func TestBuildStoreRejectsOutdatedUniversalAndroidTarget(t *testing.T) {
	p := project{}
	p.Updates.Channel = channelStore
	p.Build.Targets = []string{"android_arm64", "android_x64"}
	p.Android.TargetSDK = 35
	if err := buildAll(t.Context(), &p); err == nil ||
		!strings.Contains(err.Error(), "Google Play's required targetSdkVersion 36") {
		t.Fatalf("buildAll(universal android) = %v, want the Play requirement", err)
	}
}

func TestExpandTargetsDropsDuplicates(t *testing.T) {
	got, err := expandTargets([]string{"all", "web", "android_x64"})
	if err != nil {
		t.Fatal(err)
	}
	if want := len(goAndXcodeTargets()) + 1; len(got) != want {
		t.Fatalf("expandTargets = %v, want %d targets: all, web and android_x64", got, want)
	}
	if got[0] != "macos_arm64" || got[len(got)-1] != "android_x64" {
		t.Errorf("order: got %v, want macos_arm64 first and android_x64 last", got)
	}
	seen := make(map[string]bool, len(got))
	for _, target := range got {
		if seen[target] {
			t.Errorf("duplicate target %q", target)
		}
		seen[target] = true
	}
}

func TestExpandTargetsRejectsUnknown(t *testing.T) {
	if _, err := expandTargets([]string{"all", "plan9"}); err == nil || !strings.Contains(err.Error(), "all") {
		t.Fatalf("expandTargets = %v, want an error naming all", err)
	}
}

// A bare OS name expands to its architectures, as nsgo test -target spells
// them, so check and build take the same names as test (#589).
func TestExpandTargetsBareOS(t *testing.T) {
	for _, tc := range []struct {
		name string
		want []string
	}{
		{"windows", []string{"windows_arm64", "windows_x64"}},
		{"linux", []string{"linux_arm64", "linux_x64"}},
		{"macos", []string{"macos_arm64", "macos_x64"}},
		{"macos_universal", []string{"macos_universal"}},
		// android_x64 stays out, as in "all": it needs an NDK.
		{"android", []string{"android_arm64"}},
	} {
		got, err := expandTargets([]string{tc.name})
		if err != nil {
			t.Fatal(err)
		}
		if !slices.Equal(got, tc.want) {
			t.Errorf("expandTargets(%q) = %v, want %v", tc.name, got, tc.want)
		}
	}
}

func TestExpandTargetsBareOSDropsDuplicates(t *testing.T) {
	got, err := expandTargets([]string{"windows", "windows_x64", "web"})
	if err != nil {
		t.Fatal(err)
	}
	if want := []string{"windows_arm64", "windows_x64", "web"}; !slices.Equal(got, want) {
		t.Fatalf("expandTargets = %v, want %v", got, want)
	}
}

func TestUniversalStoreTargets(t *testing.T) {
	for _, tc := range []struct {
		name     string
		in, want []string
	}{
		{"both", []string{"macos_x64", "ios", "android_arm64", "windows_arm64", "macos_arm64", "android_x64"},
			[]string{"macos_universal", "ios", "android_universal", "windows_arm64"}},
		{"single", []string{"macos_x64", "android_x64", "windows_arm64", "windows_x64"},
			[]string{"macos_x64", "android_x64", "windows_arm64", "windows_x64"}},
		{"explicit", []string{"macos_arm64", "macos_universal", "linux_arm64", "android_arm64"},
			[]string{"macos_universal", "linux_arm64", "android_arm64"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := universalStoreTargets(tc.in); !slices.Equal(got, tc.want) {
				t.Fatalf("store targets %v = %v, want %v", tc.in, got, tc.want)
			}
		})
	}
}

func TestLoadExpandsAllTargets(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "nsgo.yaml"), []byte("name: Test\nbuild:\n  targets: [all]\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	p, err := load(dir)
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(p.Build.Targets, goAndXcodeTargets()) {
		t.Errorf("build.targets: got %v, want every Go and Xcode target", p.Build.Targets)
	}
}

// A release keeps encoding/json/v2 for an app that imports it, or what it imports; the standard library's own imports do not count.
func TestListedPackagesUseJSONv2(t *testing.T) {
	for _, tc := range []struct {
		pkgs []licensePackage
		want bool
	}{
		{[]licensePackage{{ImportPath: "app", Imports: []string{"encoding/json"}}}, false},
		{[]licensePackage{{ImportPath: "app", Imports: []string{"encoding/json/v2"}}}, true},
		{[]licensePackage{{ImportPath: "app/lib", Imports: []string{"encoding/json/jsontext"}}}, true},
		{[]licensePackage{{ImportPath: "encoding/json", Standard: true, Imports: []string{"encoding/json/v2"}}}, false},
	} {
		if got := listedPackagesUseJSONv2(tc.pkgs); got != tc.want {
			t.Errorf("listedPackagesUseJSONv2(%+v) = %t, want %t", tc.pkgs, got, tc.want)
		}
	}
}

func TestVerificationUsesTheGoCommandsJSON(t *testing.T) {
	if testing.Short() {
		t.Skip("vets and tests a real Go module")
	}
	t.Setenv("GOEXPERIMENT", "")
	t.Setenv("GOFLAGS", goFlagsWith())
	t.Setenv("GOWORK", "off")
	setGoEnv(t, "")

	dir := t.TempDir()
	writeFiles(t, dir, map[string]string{
		"go.mod":    "module example.com/jsonfixture\n\ngo 1.27\n",
		"nsgo.yaml": "name: JSON fixture\n",
		"main.go": `package main
import _ "example.com/jsonfixture/decode"
func main() {}
`,
		"decode/decode.go": `package decode
import "encoding/json"
func cause(err *json.UnmarshalTypeError) error { return err.Err }
`,
		"decode/decode_test.go": `package decode
import ("encoding/json"; "errors"; "testing")
func TestCause(t *testing.T) {
	want := errors.New("bad value")
	if got := cause(&json.UnmarshalTypeError{Err: want}); got != want {
		t.Fatalf("cause = %v, want %v", got, want)
	}
}
`,
	})
	p, err := load(dir)
	if err != nil {
		t.Fatal(err)
	}
	ctx := t.Context()
	// Checks and tests build as the go command does, with Go's default, and share its build cache.
	if err := check(ctx, p, "", 0); err != nil {
		t.Errorf("a host check vetted with the release's JSON: %v", err)
	}
	if err := runTests(ctx, p, testOptions{}); err != nil {
		t.Errorf("headless test built with the release's JSON: %v", err)
	}
	fullmatrix.Needs(t, "js/wasm")
	if err := check(ctx, p, "web", 0); err != nil {
		t.Errorf("a web check vetted with the release's JSON: %v", err)
	}
	// Mini programs build with the small encoding/json even in development.
	if err := check(ctx, p, "miniprogram_wechat", 0); err == nil || !strings.Contains(err.Error(), ".Err undefined") {
		t.Errorf("check should reject JSON v2-only APIs in mini programs: %v", err)
	}
}

func TestAndroidDNSTag(t *testing.T) {
	if _, err := exec.LookPath("go"); err != nil {
		t.Skip("needs the go command")
	}
	const plain = "package main\n\nfunc main() {}\n"
	const withNet = "package main\n\nimport \"net\"\n\nfunc main() { _, _ = net.LookupHost(\"example.com\") }\n"
	for _, c := range []struct {
		name string
		src  string
		env  []string
		tags []string
		want bool
	}{
		{"plain android", plain, []string{"GOOS=android", "GOARCH=arm64", "CGO_ENABLED=0"}, nil, false},
		{"net android", withNet, []string{"GOOS=android", "GOARCH=arm64", "CGO_ENABLED=0"}, nil, true},
		{"net non-android", withNet, []string{"GOOS=darwin", "GOARCH=arm64", "CGO_ENABLED=0"}, nil, false},
		{"nsgodev skips list", plain, []string{"GOOS=android", "GOARCH=arm64", "CGO_ENABLED=0"}, []string{"nsgodev"}, false},
	} {
		t.Run(c.name, func(t *testing.T) {
			dir := t.TempDir()
			os.WriteFile(filepath.Join(dir, "go.mod"), []byte("module app\n\ngo 1.26\n"), 0o644)
			os.WriteFile(filepath.Join(dir, "main.go"), []byte(c.src), 0o644)
			got, err := androidDNSTag(t.Context(), &project{Dir: dir}, c.env, c.tags)
			if err != nil {
				t.Fatal(err)
			}
			if slices.Contains(got, "nsgo_android_dns") != c.want {
				t.Fatalf("tags = %v, want nsgo_android_dns=%v", got, c.want)
			}
		})
	}
}

// setGoEnv points the go command at a go env file of its own, which sets GOEXPERIMENT to experiment, as go env -w does, unless it is empty.
func setGoEnv(t *testing.T, experiment string) {
	file := filepath.Join(t.TempDir(), "env")
	data := ""
	if experiment != "" {
		data = "GOEXPERIMENT=" + experiment + "\n"
	}
	if err := os.WriteFile(file, []byte(data), 0o644); err != nil {
		t.Fatal(err)
	}
	t.Setenv("GOENV", file)
}

func TestBuildJobs(t *testing.T) {
	p := &project{}
	for _, c := range []struct{ jobs, targets, want int }{
		{3, 5, 3},
		{8, 2, 2},
		{1, 4, 1},
	} {
		p.Build.Jobs = c.jobs
		// No more targets than CPUs build at once.
		want := min(c.want, runtime.GOMAXPROCS(0))
		if got, err := p.buildJobs(c.targets); err != nil || got != want {
			t.Errorf("build.jobs %d for %d targets: got %d, %v; want %d", c.jobs, c.targets, got, err, want)
		}
	}
	p.Build.Jobs = 0
	if got, _ := p.buildJobs(100); got != max(1, runtime.GOMAXPROCS(0)/2) {
		t.Errorf("by default: got %d, want half of %d CPUs", got, runtime.GOMAXPROCS(0))
	}
	p.Build.Jobs = -1
	if _, err := p.buildJobs(2); err == nil {
		t.Error("build.jobs -1: got no error")
	}
	p.Build.Jobs = runtime.GOMAXPROCS(0) * 2
	if got, _ := p.buildJobs(100); got != runtime.GOMAXPROCS(0) {
		t.Errorf("build.jobs %d: got %d, want the %d CPUs", p.Build.Jobs, got, runtime.GOMAXPROCS(0))
	}
}

func TestCompileWorkersStayWithinTheCPUs(t *testing.T) {
	if got := compileWorkers(1); got != runtime.GOMAXPROCS(0) {
		t.Errorf("one target: got -p %d, want every one of %d CPUs", got, runtime.GOMAXPROCS(0))
	}
	for _, jobs := range []int{2, 3, max(1, runtime.GOMAXPROCS(0)/2), runtime.GOMAXPROCS(0)} {
		if got := compileWorkers(jobs); got < 1 || jobs*got > max(jobs, runtime.GOMAXPROCS(0)) {
			t.Errorf("%d targets at once: got -p %d, want 1 or more and at most %d in all", jobs, got, runtime.GOMAXPROCS(0))
		}
	}
}

// A caller that leaves the tool a part of the CPUs, as a background build on a computer in use, gets no more compilers than that.
func TestBuildStaysWithinGOMAXPROCS(t *testing.T) {
	before := runtime.GOMAXPROCS(0)
	t.Cleanup(func() { runtime.GOMAXPROCS(before) })
	p := &project{}
	for _, limit := range []int{1, 2, 4} {
		runtime.GOMAXPROCS(limit)
		for _, targets := range []int{1, 3} {
			jobs, err := p.buildJobs(targets)
			if err != nil {
				t.Fatal(err)
			}
			if got := jobs * compileWorkers(jobs); got > limit {
				t.Errorf("GOMAXPROCS=%d, %d targets: %d at once with -p %d are %d compilers", limit, targets, jobs, compileWorkers(jobs), got)
			}
		}
	}
}

func TestBuildRefusesAPackageThatIsNotMain(t *testing.T) {
	p := checkFixture(t) // package fixture
	out := filepath.Join(t.TempDir(), "app")
	if err := goBuild(t.Context(), p, out, []string{"CGO_ENABLED=0"}); err == nil || !strings.Contains(err.Error(), "package main") {
		t.Errorf("building a library: %v, want an error that names package main", err)
	}
	if _, err := os.Stat(out); err == nil {
		t.Error("the library's archive stayed where the app would be")
	}
}

func TestGoBuildCommandUsesBuildParallel(t *testing.T) {
	p := checkFixture(t)
	p.buildParallel = 3
	cmd, done, err := goBuildCommand(t.Context(), p, filepath.Join(t.TempDir(), "app"), nil, buildExtra{})
	if err != nil {
		t.Fatal(err)
	}
	defer done()
	for i, arg := range cmd.Args {
		if arg == "-p" {
			if i+1 >= len(cmd.Args) || cmd.Args[i+1] != "3" {
				t.Fatalf("go build args %q, want -p 3", cmd.Args)
			}
			return
		}
	}
	t.Fatalf("go build args %q lack -p 3", cmd.Args)
}

// The companion is a console program, which the shell waits for and whose streams and exit code it keeps; the app stays a GUI one.
func TestBuildWindowsCommand(t *testing.T) {
	fullmatrix.Needs(t, "windows/amd64")
	t.Parallel()
	dir := t.TempDir()
	p := &project{Name: "tool"}
	if err := buildWindowsCommand(t.Context(), p, dir, "amd64", nil); err != nil {
		t.Fatal(err)
	}
	f, err := pe.Open(filepath.Join(dir, "tool.com"))
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	header, ok := f.OptionalHeader.(*pe.OptionalHeader64)
	if !ok {
		t.Fatalf("tool.com has no 64-bit optional header: %T", f.OptionalHeader)
	}
	if header.Subsystem != pe.IMAGE_SUBSYSTEM_WINDOWS_CUI {
		t.Fatalf("tool.com's subsystem is %d, want the console's, %d", header.Subsystem, pe.IMAGE_SUBSYSTEM_WINDOWS_CUI)
	}
}

// Without windows.command_line, and for the Microsoft Store, Windows builds write no companion.
func TestWindowsCommandLineBuilds(t *testing.T) {
	for _, c := range []struct {
		commandLine bool
		channel     string
		want        bool
	}{
		{false, "", false},
		{false, channelDirect, false},
		{true, "", true},
		{true, channelDirect, true},
		{true, channelNone, true},
		{true, channelStore, false},
	} {
		p := &project{}
		p.Windows.CommandLine = c.commandLine
		p.Updates.Channel = c.channel
		if got := p.windowsCommandLine(); got != c.want {
			t.Errorf("command_line %v on channel %q: companion %v, want %v", c.commandLine, c.channel, got, c.want)
		}
	}
}

func TestPageCSSOverscrollBehavior(t *testing.T) {
	for _, tc := range []struct {
		name       string
		appearance string
		wantBg     string
	}{
		{"default", "", ""},
		{"dark", "dark", "background: #000000;"},
		{"light", "light", "background: #ffffff;"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			p := &project{}
			p.Appearance = tc.appearance
			css := string(pageCSS(p, ""))
			if !strings.Contains(css, "* { touch-action: pan-x pan-y; }") {
				t.Errorf("pageCSS missing global touch-action rule:\n%s", css)
			}
			if !strings.Contains(css, "html, body { margin: 0; height: 100%; overscroll-behavior: none;") {
				t.Errorf("pageCSS missing overscroll-behavior: none on html, body:\n%s", css)
			}
			if tc.wantBg != "" && !strings.Contains(css, tc.wantBg) {
				t.Errorf("pageCSS missing %q:\n%s", tc.wantBg, css)
			}
		})
	}
}

// Whichever architecture of macos_universal fails first, the error reported
// is its failure, not the cancellation of the other build.
func TestBuildMacUniversalReportsTheFirstFailure(t *testing.T) {
	for _, tc := range []struct {
		name, failing, message string
	}{
		{"amd64 fails first", "amd64", "the asset catalog needs Xcode's actool"},
		{"arm64 fails first", "arm64", "undefined: broken"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			want := errors.New(tc.message)
			var both sync.WaitGroup
			both.Add(2)
			build := func(ctx context.Context, _ *project, _, arch string) (string, error) {
				both.Done()
				both.Wait()
				if arch == tc.failing {
					return "", want
				}
				<-ctx.Done()
				return "", fmt.Errorf("go build failed: %w", ctx.Err())
			}
			err := buildMacUniversalWith(t.Context(), &project{Name: "Demo"}, t.TempDir(), build)
			if !errors.Is(err, want) {
				t.Fatalf("error = %v, want the first failure %q", err, tc.message)
			}
		})
	}
}
