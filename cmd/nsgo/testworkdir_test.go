package main

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/nsgo-dev/nsgo/internal/fullmatrix"
)

// The work directory is the same for each run in a workspace, apart for runs at once, emptied as a run releases it, and under the GOTMPDIR the user chose or, without one, the user's cache directory.
func TestTestWorkDirIsFixedPerWorkspace(t *testing.T) {
	gotmpdir := t.TempDir()
	module := t.TempDir()
	writeFiles(t, module, map[string]string{"go.mod": "module fixed\n", "sub/a.go": "package sub\n"})
	first, release, err := testWorkDir(gotmpdir, module)
	if err != nil {
		t.Fatal(err)
	}
	if filepath.Dir(first) != gotmpdir {
		t.Errorf("work directory %s is not under GOTMPDIR %s", first, gotmpdir)
	}
	if err := os.WriteFile(filepath.Join(first, "left"), nil, 0o600); err != nil {
		t.Fatal(err)
	}
	// A run at once in the same workspace, from a package below its root, takes another slot.
	second, releaseSecond, err := testWorkDir(gotmpdir, filepath.Join(module, "sub"))
	if err != nil {
		t.Fatal(err)
	}
	if second == first {
		t.Fatalf("two runs at once share %s", first)
	}
	releaseSecond()
	release()
	if entries, err := os.ReadDir(first); err != nil || len(entries) != 0 {
		t.Fatalf("released work directory holds %v (%v)", entries, err)
	}
	again, release, err := testWorkDir(gotmpdir, module)
	if err != nil {
		t.Fatal(err)
	}
	release()
	if again != first {
		t.Errorf("the next run works in %s, not %s", again, first)
	}
	other, release, err := testWorkDir(gotmpdir, t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	release()
	if other == first {
		t.Errorf("another workspace shares %s", first)
	}

	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("XDG_CACHE_HOME", filepath.Join(home, ".cache"))
	t.Setenv("LocalAppData", filepath.Join(home, "AppData"))
	cache, err := os.UserCacheDir()
	if err != nil {
		t.Skip(err)
	}
	dir, release, err := testWorkDir("", module)
	if err != nil {
		t.Fatal(err)
	}
	release()
	if !strings.HasPrefix(dir, cache+string(filepath.Separator)) {
		t.Errorf("without GOTMPDIR the work directory %s is not under the cache directory %s", dir, cache)
	}
}

// A second run of a package whose tests call t.TempDir comes from go test's cache, as nsgo test hands go test the same GOTMPDIR and environment each time.
func TestRunTestsCachesTempDirTests(t *testing.T) {
	if testing.Short() {
		t.Skip("runs go test")
	}
	dir := t.TempDir()
	writeFiles(t, dir, map[string]string{
		"go.mod": "module tempdircache\n\ngo 1.26\n",
		// The test reads every variable it gets, and so makes each an input of its cached result: one nsgo test changed from run to run, such as a fresh GOTMPDIR, would run it again.
		"temp_test.go": `package tempdircache

import (
	"os"
	"strings"
	"testing"
)

func TestTemp(t *testing.T) {
	_ = t.TempDir()
	for _, kv := range os.Environ() {
		name, _, _ := strings.Cut(kv, "=")
		_ = os.Getenv(name)
	}
}
`,
	})
	p, err := loadForTest(dir, nil)
	if err != nil {
		t.Fatal(err)
	}
	// The run's GOTMPDIR is this test's own, so the first run's cached result is from this test alone.
	t.Setenv("GOTMPDIR", t.TempDir())
	// One that stays the same changes nothing.
	t.Setenv(testTimeoutScaleEnv, "4")
	var outs []string
	for range 2 {
		out := captureStderr(t, func() { err = runTests(t.Context(), p, testOptions{env: []string{"GOWORK=off"}}) })
		if err != nil {
			t.Fatalf("runTests: %v\n%s", err, out)
		}
		outs = append(outs, out)
	}
	if strings.Contains(outs[0], "(cached)") {
		t.Fatalf("the first run came from the cache:\n%s", outs[0])
	}
	if !strings.Contains(outs[1], "1 passed, 0 failed, 0 skipped (cached)") {
		t.Fatalf("the second run did not come from the cache:\n%s", outs[1])
	}
}

// keyOnNSGo makes this checkout's packages, as target (a GOOS/GOARCH, or this machine for "") builds them, and those in apps, directories of the checkout, tests included, part of what go test caches the test's result by (fullmatrix.Inputs). A test that builds, runs or lists the checkout's packages, or an app that replaces NSGo with it, calls keyOnNSGo first.
func keyOnNSGo(t *testing.T, target string, apps ...string) {
	t.Helper()
	env := append(os.Environ(), "CGO_ENABLED=0", "GOFLAGS="+goFlagsWith("-mod=readonly"))
	if goos, goarch, ok := strings.Cut(target, "/"); ok {
		env = append(env, "GOOS="+goos, "GOARCH="+goarch)
	}
	lists := [][]string{{"-e", "./..."}}
	if len(apps) > 0 {
		list := []string{"-e", "-test"}
		for _, app := range apps {
			list = append(list, "./"+app)
		}
		lists = append(lists, list)
	}
	for _, list := range lists {
		if _, err := fullmatrix.Inputs("../..", env, list...); err != nil {
			t.Fatal(err)
		}
	}
}

// A test that builds an app calls fullmatrix.Inputs, so its cached result is no longer good once a package only the app imports changes, and is while nothing does (#7672).
func TestInputsKeyTheTestCache(t *testing.T) {
	if testing.Short() {
		t.Skip("runs go test")
	}
	inputs, err := os.ReadFile("../../internal/fullmatrix/inputs.go")
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	writeFiles(t, dir, map[string]string{
		"go.mod":               "module inputscache\n\ngo 1.26\n",
		"fullmatrix/inputs.go": string(inputs),
		"app/main.go":          "package main\n\nimport (\n\t_ \"inputscache\"\n\t_ \"inputscache/dep\"\n)\n\nfunc main() {}\n",
		"root.go":              "package inputscache\n",
		"dep/dep.go":           "package dep\n",
		"dep/dep_plan9.go":     "package dep\n",
		"dep/dep_test.go":      "package dep\n",
		"app_test.go": `package inputscache

import (
	"os"
	"os/exec"
	"testing"

	"inputscache/fullmatrix"
)

func TestApp(t *testing.T) {
	packages, err := fullmatrix.Inputs("", nil, "./app")
	if err != nil {
		t.Fatal(err)
	}
	if last := packages[len(packages)-1]; last.ImportPath != "inputscache/app" {
		t.Fatalf("the last package is %s", last.ImportPath)
	}
	if out, err := exec.Command("go", "build", "-o", os.DevNull, "./app").CombinedOutput(); err != nil {
		t.Fatalf("%v\\n%s", err, out)
	}
	if _, err := fullmatrix.Inputs("", nil, "./nothing/..."); err == nil {
		t.Fatal("no error for a pattern that matches no package")
	}
}
`,
	})
	// go test caches no result that read a file written in the last two seconds.
	age := func(name string, by time.Duration) {
		at := time.Now().Add(-by)
		if err := os.Chtimes(filepath.Join(dir, name), at, at); err != nil {
			t.Fatal(err)
		}
	}
	for _, name := range []string{"go.mod", "root.go", "app/main.go", "dep/dep.go", "dep/dep_plan9.go", "dep/dep_test.go"} {
		age(name, time.Hour)
	}
	p, err := loadForTest(dir, nil)
	if err != nil {
		t.Fatal(err)
	}
	// The run's GOTMPDIR is this test's own, so the first run's cached result is from this test alone.
	t.Setenv("GOTMPDIR", t.TempDir())
	cached := func() bool {
		t.Helper()
		var err error
		out := captureStderr(t, func() {
			err = runTests(t.Context(), p, testOptions{env: []string{"GOWORK=off"}, patterns: []string{"."}})
		})
		if err != nil {
			t.Fatalf("runTests: %v\n%s", err, out)
		}
		return strings.Contains(out, "(cached)")
	}
	if cached() {
		t.Fatal("the first run came from the cache")
	}
	for _, step := range []struct {
		name   string
		change func()
		cached bool
	}{
		{"no change", func() {}, true},
		{"a file only the app imports is edited", func() { age("dep/dep.go", time.Minute) }, false},
		{"no change since", func() {}, true},
		{"a file another system builds is edited", func() { age("dep/dep_plan9.go", time.Minute) }, false},
		{"a file is added", func() {
			writeFiles(t, dir, map[string]string{"dep/added.go": "package dep\n"})
			age("dep/added.go", time.Hour)
		}, false},
		{"the tool writes in the module's directory", func() { writeFiles(t, dir, map[string]string{".nsgo/test/out": ""}) }, true},
		{"a test the app does not build is edited", func() { age("dep/dep_test.go", time.Minute) }, true},
	} {
		step.change()
		if got := cached(); got != step.cached {
			t.Errorf("%s: the run came from the cache: %t, want %t", step.name, got, step.cached)
		}
	}
}

// The tally says which packages' results came from go test's cache.
func TestTallyCountsCachedPackages(t *testing.T) {
	for _, tc := range []struct {
		stream, want string
	}{
		{`{"Action":"output","Package":"a","Output":"ok  \ta\t(cached)\n"}
{"Action":"pass","Package":"a"}
`, "0 passed, 0 failed, 0 skipped (cached)\n"},
		{`{"Action":"output","Package":"a","Output":"ok  \ta\t(cached)\n"}
{"Action":"pass","Package":"a"}
{"Action":"output","Package":"b","Output":"ok  \tb\t0.1s\n"}
{"Action":"pass","Package":"b"}
`, "0 passed, 0 failed, 0 skipped (1 of 2 packages cached)\n"},
		{`{"Action":"output","Package":"a","Output":"ok  \ta\t0.1s\n"}
{"Action":"pass","Package":"a"}
`, "0 passed, 0 failed, 0 skipped\n"},
	} {
		var out bytes.Buffer
		r := &testRun{running: map[string]*testResult{}, packages: map[string]*testResult{}, out: &out}
		r.read(strings.NewReader(tc.stream))
		if err := r.finish(testOptions{}, nil); err != nil {
			t.Fatal(err)
		}
		if got := out.String(); got != margin+tc.want {
			t.Errorf("tally %q, want %q", got, margin+tc.want)
		}
	}
}

// A target's tests do not all see the shell's environment, so the tool hands them the scale, which -env overrides.
func TestTargetTestsGetTheTimeoutScale(t *testing.T) {
	t.Setenv(testTimeoutScaleEnv, "4")
	if got := envValues(targetTestEnv(testOptions{target: "web"}, true)); got[testTimeoutScaleEnv] != "4" || got["NSGO_TEST_TARGET"] != "web" {
		t.Errorf("the tests get %v", got)
	}
	opts := testOptions{target: "android", env: []string{testTimeoutScaleEnv + "=2"}}
	for name, got := range map[string]map[string]string{"HarmonyOS": envValues(targetTestEnv(opts, true)), "Android": androidTestEnv("run", targetTestEnv(opts, true))} {
		if got[testTimeoutScaleEnv] != "2" {
			t.Errorf("with -env, %s's tests get %v", name, got)
		}
	}
	t.Setenv(testTimeoutScaleEnv, "")
	if got := targetTestEnv(testOptions{target: "web"}, false); len(got) != 0 {
		t.Errorf("without a scale the tests get %q", got)
	}
}
