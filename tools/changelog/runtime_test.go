package main

import (
	"archive/zip"
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	androidruntime "github.com/nsgo-dev/nsgo/internal/platform/android/runtime"
	"github.com/nsgo-dev/nsgo/internal/prebuilt"
	"github.com/nsgo-dev/nsgo/tools/internal/prebuiltrelease"
)

const (
	mainJava    = runtimeJavaDir + "/dev/oneo/nsgo/Main.java"
	changedJava = "class Main { int x; }\n"
	builtDex    = "dex\n035 built"
)

// builtJar is a classes.jar built from the Java at root, holding extra.
func builtJar(t *testing.T, root, extra string) string {
	t.Helper()
	hash, err := androidruntime.SourceHash(filepath.Join(root, filepath.FromSlash(runtimeJavaDir)))
	if err != nil {
		t.Fatal(err)
	}
	var b bytes.Buffer
	w := zip.NewWriter(&b)
	for name, data := range map[string]string{androidruntime.JarSourceHashEntry: hash + "\n"} {
		f, err := w.Create(name)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := f.Write([]byte(data)); err != nil {
			t.Fatal(err)
		}
	}
	if err := w.SetComment(extra); err != nil {
		t.Fatal(err)
	}
	if err := w.Close(); err != nil {
		t.Fatal(err)
	}
	return b.String()
}

// pinnedManifest pins a runtime built from the Java whose hash is hash.
func pinnedManifest(hash string) string {
	return "# The runtime.\nversion " + androidruntime.ShortHash(hash) + "\nurl https://example.com\nfile classes.dex pinned-classes.dex 1 " + hash + "\n"
}

// fakeReleases is a GitHub's releases: the assets' SHA-256 by tag and name.
type fakeReleases struct {
	t       *testing.T
	tags    map[string]map[string]string
	targets []string
}

func (f *fakeReleases) Assets(tag string) (map[string]string, bool, error) {
	assets, ok := f.tags[tag]
	return assets, ok, nil
}

func (f *fakeReleases) Create(tag, _, _, target string, files []string) error {
	assets := map[string]string{}
	for _, path := range files {
		sum := sha256.Sum256([]byte(read(f.t, path)))
		assets[filepath.Base(path)] = hex.EncodeToString(sum[:])
	}
	f.tags[tag] = assets
	f.targets = append(f.targets, target)
	return nil
}

var (
	runtimeTemplateOnce sync.Once
	runtimeTemplateDir  string
	runtimeTemplateErr  error
)

func buildRuntimeTemplate() (string, error) {
	runtimeTemplateOnce.Do(func() {
		dir, err := os.MkdirTemp("", "nsgo-changelog-runtime-template-*")
		if err != nil {
			runtimeTemplateErr = err
			return
		}
		files := map[string]string{
			changelogFile:                        sample,
			filepath.FromSlash(delegateFile):     "package main\n\nvar commandReleases = map[string]string{}\n",
			filepath.Join(fragmentDir, readme):   "# Changelog fragments\n\n### Not a fragment\n",
			filepath.Join(fragmentDir, "new.md"): "### Added\n- Add new.\n",
			mainJava:                             "class Main {}\n",
			runtimeScript:                        "#!/bin/sh\n",
		}
		for name, data := range files {
			p := filepath.Join(dir, name)
			if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
				runtimeTemplateErr = err
				return
			}
			if err := os.WriteFile(p, []byte(data), 0o644); err != nil {
				runtimeTemplateErr = err
				return
			}
		}
		hash, err := androidruntime.SourceHash(filepath.Join(dir, filepath.FromSlash(runtimeJavaDir)))
		if err != nil {
			runtimeTemplateErr = err
			return
		}
		if err := os.WriteFile(filepath.Join(dir, filepath.FromSlash(runtimeManifest)), []byte(pinnedManifest(hash)), 0o644); err != nil {
			runtimeTemplateErr = err
			return
		}
		for _, args := range [][]string{
			{"init", "-q", "-b", "main"},
			{"add", "-A"},
			{"commit", "-q", "-m", "pin the runtime"},
		} {
			cmd := exec.Command("git", append([]string{"-c", "user.name=t", "-c", "user.email=t@example.com", "-c", "commit.gpgsign=false", "-c", "gc.auto=0", "-c", "maintenance.auto=false"}, args...)...)
			cmd.Dir = dir
			cmd.Env = append(os.Environ(), "GIT_CONFIG_NOSYSTEM=1", "GIT_CONFIG_GLOBAL="+os.DevNull, "XDG_CONFIG_HOME="+dir)
			if out, err := cmd.CombinedOutput(); err != nil {
				runtimeTemplateErr = errors.New("git " + strings.Join(args, " ") + ": " + err.Error() + "\n" + string(out))
				return
			}
		}
		runtimeTemplateDir = dir
	})
	return runtimeTemplateDir, runtimeTemplateErr
}

func TestMain(m *testing.M) {
	// No test reaches GitHub: the regressions a release reports are counted by a fake (metrics_test.go).
	regressionsOpened = func(time.Time, time.Time) (int, error) { return 0, errors.New("not counted in tests") }
	code := m.Run()
	if runtimeTemplateDir != "" {
		os.RemoveAll(runtimeTemplateDir)
	}
	os.Exit(code)
}

// runtimeCheckout makes a Git repository with a changelog ready to release and a runtime pinned in its first commit, and returns it with a function that commits files in it.
func runtimeCheckout(t *testing.T) (root string, commit func(msg string, files map[string]string)) {
	t.Helper()
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git unavailable")
	}
	isolateGit(t)
	tmpl, err := buildRuntimeTemplate()
	if err != nil {
		t.Fatal(err)
	}
	root = t.TempDir()
	if err := os.CopyFS(root, os.DirFS(tmpl)); err != nil {
		t.Fatal(err)
	}
	gitT := func(args ...string) {
		t.Helper()
		cmd := exec.Command("git", append([]string{"-c", "user.name=t", "-c", "user.email=t@example.com", "-c", "commit.gpgsign=false", "-c", "gc.auto=0", "-c", "maintenance.auto=false"}, args...)...)
		cmd.Dir = root
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v\n%s", args, err, out)
		}
	}
	commit = func(msg string, files map[string]string) {
		t.Helper()
		for name, data := range files {
			write(t, filepath.Join(root, name), data)
		}
		gitT("add", "-A")
		gitT("commit", "-q", "-m", msg)
	}
	return root, commit
}

func head(t *testing.T, root string) string {
	t.Helper()
	out, err := git(root, "rev-parse", "HEAD")
	if err != nil {
		t.Fatal(err)
	}
	return strings.TrimSpace(out)
}

// fakeActions is a GitHub whose runtime workflow, once dispatched, lists newRun after polls more looks at the runs, then reports it running for running more looks at it before it completes with conclusion.
type fakeActions struct {
	t          *testing.T
	tip        string
	before     []workflowRun
	newRun     workflowRun
	polls      int
	running    int
	conclusion string
	artifact   map[string]string

	dispatched bool
	downloaded int64
}

func (f *fakeActions) mainTip() (string, error) { return f.tip, nil }

func (f *fakeActions) dispatches() ([]workflowRun, error) {
	if !f.dispatched {
		return f.before, nil
	}
	if f.polls > 0 {
		f.polls--
		return f.before, nil
	}
	// An older run and a newer one at another commit are listed too, as when others dispatch the workflow at the same time.
	other := workflowRun{ID: f.newRun.ID + 1, HeadSHA: "0123456789abcdef", Status: "queued"}
	return append([]workflowRun{other, f.newRun}, f.before...), nil
}

func (f *fakeActions) dispatch() error {
	if f.dispatched {
		f.t.Error("dispatched twice")
	}
	f.dispatched = true
	return nil
}

func (f *fakeActions) run(id int64) (workflowRun, error) {
	if id != f.newRun.ID {
		f.t.Errorf("looked at run %d, want %d", id, f.newRun.ID)
	}
	r := f.newRun
	if f.running > 0 {
		f.running--
		r.Status = "in_progress"
		return r, nil
	}
	r.Status, r.Conclusion = "completed", f.conclusion
	return r, nil
}

func (f *fakeActions) download(id int64, dir string) error {
	f.downloaded = id
	for name, data := range f.artifact {
		write(f.t, filepath.Join(dir, name), data)
	}
	return nil
}

// noActions fails a test that reaches GitHub.
type noActions struct{ t *testing.T }

func (n noActions) mainTip() (string, error) {
	n.t.Error("asked for main's tip")
	return "", errors.New("unexpected")
}
func (n noActions) dispatches() ([]workflowRun, error) {
	n.t.Error("listed runs")
	return nil, errors.New("unexpected")
}
func (n noActions) dispatch() error { n.t.Error("dispatched"); return errors.New("unexpected") }
func (n noActions) run(int64) (workflowRun, error) {
	n.t.Error("viewed a run")
	return workflowRun{}, errors.New("unexpected")
}
func (n noActions) download(int64, string) error {
	n.t.Error("downloaded")
	return errors.New("unexpected")
}

func testRebuild(gh actions, releases prebuiltrelease.GitHub, slept *time.Duration) *rebuild {
	return &rebuild{gh: gh, releases: releases, sleep: func(d time.Duration) { *slept += d }, poll: time.Second, start: 5 * time.Second, finish: 20 * time.Second}
}

func readManifest(t *testing.T, root string) string {
	t.Helper()
	return read(t, filepath.Join(root, filepath.FromSlash(runtimeManifest)))
}

func assertUnreleased(t *testing.T, root string) {
	t.Helper()
	if got := read(t, filepath.Join(root, changelogFile)); got != sample {
		t.Errorf("rewrote the changelog:\n%s", got)
	}
	if _, err := os.Stat(filepath.Join(root, fragmentDir, "new.md")); err != nil {
		t.Errorf("removed the fragment: %v", err)
	}
}

func TestRuntimeStale(t *testing.T) {
	root, commit := runtimeCheckout(t)
	check := func(want bool, wantWhy string) {
		t.Helper()
		stale, why, err := runtimeStale(root)
		if err != nil {
			t.Fatal(err)
		}
		if stale != want || !strings.Contains(why, wantWhy) {
			t.Errorf("stale %v (%q), want %v containing %q", stale, why, want, wantWhy)
		}
	}
	check(false, "")
	// Neither the Go side of the runtime, its manifest nor anything outside it is built into the files.
	commit("touch what the runtime is not built from", map[string]string{
		runtimeDir + "/runtime.go":          "package runtime\n",
		runtimeDir + "/AndroidManifest.xml": "<manifest/>\n",
		"internal/platform/android/a.go":    "package android\n",
	})
	check(false, "")
	commit("change the Java", map[string]string{mainJava: changedJava})
	check(true, "was built from the Java")
	hash, err := androidruntime.SourceHash(filepath.Join(root, filepath.FromSlash(runtimeJavaDir)))
	if err != nil {
		t.Fatal(err)
	}
	commit("pin a runtime", map[string]string{runtimeManifest: pinnedManifest(hash)})
	check(false, "")
	commit("change the script", map[string]string{runtimeScript: "changed\n"})
	check(true, "change the script")
	// A later build of the same Java has a suffix.
	commit("pin another build", map[string]string{runtimeManifest: strings.Replace(pinnedManifest(hash), "\nurl", "-2\nurl", 1)})
	check(false, "")
	if err := os.Remove(filepath.Join(root, filepath.FromSlash(runtimeManifest))); err != nil {
		t.Fatal(err)
	}
	check(true, "prebuilt.txt is missing")
}

func TestReleaseLeavesCurrentRuntime(t *testing.T) {
	root, _ := runtimeCheckout(t)
	pinned := readManifest(t, root)
	var slept time.Duration
	if err := release(root, "0.3.0", "2026-12-01", testRebuild(noActions{t}, nil, &slept)); err != nil {
		t.Fatal(err)
	}
	if got := readManifest(t, root); got != pinned {
		t.Errorf("pinned another runtime:\n%s", got)
	}
	if got := read(t, filepath.Join(root, changelogFile)); !strings.Contains(got, "\n### Added\n\n- Add new.\n") || strings.Contains(got, "## [0.2.0]") {
		t.Errorf("changelog:\n%s", got)
	}
}

func TestReleaseRebuildsStaleRuntime(t *testing.T) {
	root, commit := runtimeCheckout(t)
	commit("change the Java", map[string]string{mainJava: changedJava})
	tip := head(t, root)
	gh := &fakeActions{
		t:          t,
		tip:        tip,
		before:     []workflowRun{{ID: 40, HeadSHA: tip, Status: "completed", Conclusion: "success"}, {ID: 30, HeadSHA: "fedcba9876543210", Status: "completed", Conclusion: "success"}},
		newRun:     workflowRun{ID: 41, HeadSHA: tip, Status: "queued", URL: "https://github.com/nsgo-dev/nsgo/actions/runs/41"},
		polls:      2,
		running:    3,
		conclusion: "success",
		artifact:   map[string]string{"classes.dex": builtDex, "classes.jar": builtJar(t, root, "")},
	}
	releases := publishedRuntime(t, root, gh.artifact)
	var slept time.Duration
	if err := release(root, "0.3.0", "2026-12-01", testRebuild(gh, releases, &slept)); err != nil {
		t.Fatal(err)
	}
	if gh.downloaded != 41 {
		t.Errorf("downloaded run %d, want the dispatched run 41, not the earlier run at the same commit or the later one at another", gh.downloaded)
	}
	if slept != 6*time.Second {
		t.Errorf("slept %v, want 6s: two polls for the run to appear, one while it is queued and three while it runs", slept)
	}
	files, err := prebuilt.Parse(readManifest(t, root))
	if err != nil || len(files) != 2 || files[0].Key != "classes.dex" || files[1].Key != "classes.jar" {
		t.Fatalf("pinned %v, %v", files, err)
	}
	for _, f := range files {
		if sum := sha256.Sum256([]byte(gh.artifact[f.Key])); f.SHA256 != hex.EncodeToString(sum[:]) {
			t.Errorf("%s is not the run's", f.Key)
		}
	}
	if len(releases.targets) != 1 {
		t.Errorf("the release tool published a release itself")
	}
	if stale, why, err := runtimeStale(root); err != nil || stale {
		t.Errorf("still stale: %q, %v", why, err)
	}
	if got := read(t, filepath.Join(root, changelogFile)); !strings.Contains(got, "\n### Added\n\n- Add new.\n") || strings.Contains(got, "## [0.2.0]") {
		t.Errorf("changelog:\n%s", got)
	}
}

func TestReleaseRefusesWhatItCannotRebuild(t *testing.T) {
	staleBase, commit := runtimeCheckout(t)
	otherJar := builtJar(t, staleBase, "")
	commit("change the Java", map[string]string{mainJava: changedJava})
	tip := head(t, staleBase)
	pinned := readManifest(t, staleBase)
	jar := builtJar(t, staleBase, "")
	releases := publishedRuntime(t, staleBase, map[string]string{"classes.dex": builtDex, "classes.jar": jar})
	for _, tc := range []struct {
		name  string
		setup func(gh *fakeActions)
		want  string
	}{
		{"behind main", func(gh *fakeActions) { gh.tip = "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa" }, "main's tip on GitHub is aaaaaaaaaaaa"},
		{"failed run", func(gh *fakeActions) { gh.conclusion = "failure" }, "ended failure"},
		{"run never listed", func(gh *fakeActions) { gh.polls = 100 }, "appeared within 5s"},
		{"run never finished", func(gh *fakeActions) { gh.running = 100 }, "did not finish within 20s"},
		{"artifact without the jar", func(gh *fakeActions) { delete(gh.artifact, "classes.jar") }, "classes.jar"},
		{"artifact built from other Java", func(gh *fakeActions) { gh.artifact["classes.jar"] = otherJar }, "built from other Java"},
		{"runtime never published", func(gh *fakeActions) { gh.artifact["classes.dex"] += " again" }, "no release of prebuilt-android-"},
		{"artifact with something else", func(gh *fakeActions) { gh.artifact["classes.dex"] = "<html>" }, "holds a classes.dex that is not one"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			root := t.TempDir()
			if err := os.CopyFS(root, os.DirFS(staleBase)); err != nil {
				t.Fatal(err)
			}
			gh := &fakeActions{
				t:          t,
				tip:        tip,
				newRun:     workflowRun{ID: 1, HeadSHA: tip, Status: "queued", URL: "https://github.com/nsgo-dev/nsgo/actions/runs/1"},
				conclusion: "success",
				artifact:   map[string]string{"classes.dex": builtDex, "classes.jar": jar},
			}
			tc.setup(gh)
			var slept time.Duration
			err := release(root, "0.3.0", "2026-12-01", testRebuild(gh, releases, &slept))
			if err == nil || !strings.Contains(err.Error(), tc.want) || !strings.Contains(err.Error(), "bot/android-runtime") {
				t.Fatalf("%v, want an error containing %q that names the manual rebuild", err, tc.want)
			}
			if got := readManifest(t, root); got != pinned {
				t.Errorf("pinned another runtime:\n%s", got)
			}
			assertUnreleased(t, root)
		})
	}
}

func TestReleaseWithoutGH(t *testing.T) {
	root, commit := runtimeCheckout(t)
	commit("change the Java", map[string]string{mainJava: changedJava})
	pinned := readManifest(t, root)
	gitPath, err := exec.LookPath("git")
	if err != nil {
		t.Skip("git unavailable")
	}
	// A PATH holding git and nothing else, so gh is missing whatever the machine has.
	bin := t.TempDir()
	if err := os.Symlink(gitPath, filepath.Join(bin, "git")); err != nil {
		t.Skip(err)
	}
	t.Setenv("PATH", bin)
	err = run(root, []string{"release", "-date", "2026-12-01", "0.3.0"}, time.Time{})
	if err == nil || !strings.Contains(err.Error(), "gh command is not installed") || !strings.Contains(err.Error(), "-no-runtime") {
		t.Fatalf("%v, want an error naming the missing gh and the manual rebuild", err)
	}
	if got := readManifest(t, root); got != pinned {
		t.Errorf("pinned another runtime:\n%s", got)
	}
	assertUnreleased(t, root)
}

// publishedRuntime is a GitHub whose workflow published files, built from the Java at root.
func publishedRuntime(t *testing.T, root string, files map[string]string) *fakeReleases {
	t.Helper()
	dir := t.TempDir()
	for name, data := range files {
		write(t, filepath.Join(dir, name), data)
	}
	r, err := runtimeRelease(root, dir, head(t, root))
	if err != nil {
		t.Fatal(err)
	}
	releases := &fakeReleases{t: t, tags: map[string]map[string]string{}}
	if _, err := r.Publish(releases); err != nil {
		t.Fatal(err)
	}
	return releases
}

func TestPublishRuntime(t *testing.T) {
	root, commit := runtimeCheckout(t)
	commit("change the Java", map[string]string{mainJava: changedJava})
	releases := &fakeReleases{t: t, tags: map[string]map[string]string{}}
	if err := publishRuntime(root, releases); err == nil || !strings.Contains(err.Error(), "build.sh") {
		t.Fatalf("publishing a runtime never built: %v", err)
	}
	build := func(jar string) {
		write(t, filepath.Join(root, runtimeDir, "classes.dex"), builtDex)
		write(t, filepath.Join(root, runtimeDir, "classes.jar"), jar)
	}
	build(builtJar(t, root, ""))
	if err := publishRuntime(root, releases); err != nil {
		t.Fatal(err)
	}
	if len(releases.targets) != 1 || releases.targets[0] != head(t, root) {
		t.Errorf("tagged %v, want the commit it was built at", releases.targets)
	}
	if stale, why, err := runtimeStale(root); err != nil || stale {
		t.Errorf("stale after publishing: %q, %v", why, err)
	}
	first := readManifest(t, root)
	// Publishing it again changes nothing, and another build of the same Java gets a release of its own.
	if err := publishRuntime(root, releases); err != nil || len(releases.targets) != 1 || readManifest(t, root) != first {
		t.Errorf("published again: %v, %v", releases.targets, err)
	}
	build(builtJar(t, root, "another build"))
	if err := publishRuntime(root, releases); err != nil || len(releases.targets) != 2 {
		t.Errorf("another build: %v, %v", releases.targets, err)
	}
	if version, err := prebuilt.Version(readManifest(t, root)); err != nil || !strings.HasSuffix(version, "-2") {
		t.Errorf("another build's version is %q, %v", version, err)
	}
}
