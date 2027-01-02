package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	androidruntime "github.com/nsgo-dev/nsgo/internal/platform/android/runtime"
	"github.com/nsgo-dev/nsgo/internal/prebuilt"
	"github.com/nsgo-dev/nsgo/tools/internal/prebuiltrelease"
)

// The Android runtime's files, which GitHub prereleases hold and its manifest pins, and what they are built from: build.sh compiles ../java with javac and d8 and records the Java's canonical SHA-256 in the jar, and the pinned version starts with that hash's first digits.
const (
	runtimeDir      = "internal/platform/android/runtime"
	runtimeJavaDir  = "internal/platform/android/java"
	runtimeManifest = runtimeDir + "/prebuilt.txt"
	runtimeScript   = runtimeDir + "/build.sh"
	runtimeWorkflow = "android-runtime.yml"
	runtimeArtifact = "android-runtime"
)

// runtimeFiles are the runtime's files, and how each starts: a dex's header, and a jar's first zip entry.
var runtimeFiles = []struct{ name, magic string }{{"classes.dex", "dex\n"}, {"classes.jar", "PK\x03\x04"}}

const manualRebuild = "rebuild it by hand instead: on main's tip, run " + runtimeScript + " with a JDK 21 and the Android SDK, then go run ./tools/changelog publish-runtime, merge " + runtimeManifest + " in a bot/android-runtime pull request, and release with -no-runtime"

// workflowRun is the part of a GitHub Actions run `gh run list` and `gh run view` report that the rebuild reads.
type workflowRun struct {
	ID         int64  `json:"databaseId"`
	HeadSHA    string `json:"headSha"`
	Status     string `json:"status"`
	Conclusion string `json:"conclusion"`
	URL        string `json:"url"`
}

// actions is the GitHub the rebuild talks to, through gh in a release and a fake in the tests.
type actions interface {
	// mainTip is the commit main's branch points at on GitHub.
	mainTip() (string, error)
	// dispatches lists the runtime workflow's recent workflow_dispatch runs.
	dispatches() ([]workflowRun, error)
	// dispatch starts the runtime workflow on main.
	dispatch() error
	run(id int64) (workflowRun, error)
	// download writes the run's runtime artifact's files into dir.
	download(id int64, dir string) error
}

// rebuild pins an Android runtime that the runtime workflow built and published on main in place of a stale one.
type rebuild struct {
	gh       actions
	releases prebuiltrelease.GitHub
	sleep    func(time.Duration)
	// poll is the wait between two looks at the runs; start bounds the wait for the dispatched run to appear, and finish the wait for it to complete.
	poll, start, finish time.Duration
}

func newRebuild() *rebuild {
	return &rebuild{gh: ghCLI{}, releases: prebuiltrelease.CLI{}, sleep: time.Sleep, poll: 10 * time.Second, start: 2 * time.Minute, finish: 30 * time.Minute}
}

// runtimeStale reports whether the pinned runtime is older than what it is built from, and why: its version does not start with the hash of the Java, or a commit changed build.sh after the last one that changed the manifest.
//
// Neither needs a JDK or the Android SDK; release.yml still rebuilds the runtime and compares it with the pinned one.
func runtimeStale(root string) (stale bool, why string, err error) {
	hash, err := androidruntime.SourceHash(filepath.Join(root, filepath.FromSlash(runtimeJavaDir)))
	if err != nil {
		return false, "", err
	}
	manifest, err := os.ReadFile(filepath.Join(root, filepath.FromSlash(runtimeManifest)))
	if errors.Is(err, os.ErrNotExist) {
		return true, runtimeManifest + " is missing", nil
	}
	if err != nil {
		return false, "", err
	}
	version, err := prebuilt.Version(string(manifest))
	if err != nil {
		return false, "", fmt.Errorf("%s: %w", runtimeManifest, err)
	}
	if built, _, _ := strings.Cut(version, "-"); built != androidruntime.ShortHash(hash) {
		return true, fmt.Sprintf("it was built from the Java %s, and %s is now %s", built, runtimeJavaDir, androidruntime.ShortHash(hash)), nil
	}
	last, err := git(root, "log", "-1", "--format=%H", "HEAD", "--", runtimeManifest)
	if err != nil {
		return false, "", err
	}
	last = strings.TrimSpace(last)
	if last == "" {
		return true, "no commit has pinned it", nil
	}
	changes, err := git(root, "log", "--format=%h %s", last+"..HEAD", "--", runtimeScript)
	if err != nil {
		return false, "", err
	}
	if changes = strings.TrimSpace(changes); changes != "" {
		return true, fmt.Sprintf("these commits changed %s after it was pinned in %.12s:\n%s", runtimeScript, last, changes), nil
	}
	return false, "", nil
}

// runtimeRelease is the release of the runtime in dir, which must be built from the Java at root. target is the commit it was built at.
func runtimeRelease(root, dir, target string) (prebuiltrelease.Release, error) {
	hash, err := androidruntime.SourceHash(filepath.Join(root, filepath.FromSlash(runtimeJavaDir)))
	if err != nil {
		return prebuiltrelease.Release{}, err
	}
	r := prebuiltrelease.Release{
		Name:    "android",
		Title:   "Android runtime",
		Version: androidruntime.ShortHash(hash),
		Target:  target,
		Notes:   fmt.Sprintf("These are the Android runtime's `classes.dex` and `classes.jar`, built at %s by `%s` from the Java sources with SHA-256 `%s`.", target, runtimeScript, hash),
		Comment: "The Android runtime nsgo packages, built by build.sh from the Java whose SHA-256 starts with the version. Its release's files never change: a new build gets a new version.",
	}
	for _, f := range runtimeFiles {
		path := filepath.Join(dir, f.name)
		data, err := os.ReadFile(path)
		if err != nil {
			return prebuiltrelease.Release{}, err
		}
		if !bytes.HasPrefix(data, []byte(f.magic)) {
			return prebuiltrelease.Release{}, fmt.Errorf("holds a %s that is not one", f.name)
		}
		if f.name == "classes.jar" {
			built, err := androidruntime.JarSourceHash(data)
			if err != nil {
				return prebuiltrelease.Release{}, err
			}
			if built != hash {
				return prebuiltrelease.Release{}, fmt.Errorf("holds a classes.jar built from other Java (%s) than %s (%s)", androidruntime.ShortHash(built), runtimeJavaDir, androidruntime.ShortHash(hash))
			}
		}
		r.Files = append(r.Files, prebuiltrelease.File{Key: f.name, Path: path, Asset: func(version string) string {
			return "nsgo-android-runtime-" + version + "-" + f.name
		}})
	}
	return r, nil
}

// publishRuntime publishes the runtime build.sh left in the tree, unless a release holds it already, and pins it.
func publishRuntime(root string, releases prebuiltrelease.GitHub) error {
	head, err := git(root, "rev-parse", "HEAD")
	if err != nil {
		return err
	}
	r, err := runtimeRelease(root, filepath.Join(root, filepath.FromSlash(runtimeDir)), strings.TrimSpace(head))
	if err != nil {
		return fmt.Errorf("%s: %w; run %s first", runtimeDir, err, runtimeScript)
	}
	manifest, err := r.Publish(releases)
	if err != nil {
		return err
	}
	return pinRuntime(root, manifest)
}

func pinRuntime(root, manifest string) error {
	path := filepath.Join(root, filepath.FromSlash(runtimeManifest))
	if old, err := os.ReadFile(path); err == nil && string(old) == manifest {
		fmt.Printf("%s pins this Android runtime already; nothing changed\n", runtimeManifest)
		return nil
	}
	if err := os.WriteFile(path, []byte(manifest), 0o644); err != nil {
		return err
	}
	version, err := prebuilt.Version(manifest)
	if err != nil {
		return err
	}
	fmt.Printf("pinned the Android runtime %s in %s\n", version, runtimeManifest)
	return nil
}

// refresh leaves the manifest pinning a runtime built from HEAD's Java: it does nothing when the pinned one is, and otherwise dispatches the runtime workflow on main, which must be HEAD, waits for it to build and publish the runtime and pins what it published.
func (r *rebuild) refresh(root string) error {
	stale, why, err := runtimeStale(root)
	if err != nil {
		return err
	}
	if !stale {
		fmt.Println("the Android runtime is current with its Java; it is left as it is")
		return nil
	}
	fmt.Printf("the pinned Android runtime is stale: %s\n", why)
	if err := r.fetch(root); err != nil {
		return fmt.Errorf("rebuilding the Android runtime: %w; %s", err, manualRebuild)
	}
	return nil
}

func (r *rebuild) fetch(root string) error {
	head, err := git(root, "rev-parse", "HEAD")
	if err != nil {
		return err
	}
	head = strings.TrimSpace(head)
	tip, err := r.gh.mainTip()
	if err != nil {
		return err
	}
	// The workflow builds main's tip, so the runtime it gives is this release's only when the release is cut from that tip.
	if tip != head {
		return fmt.Errorf("main's tip on GitHub is %.12s but HEAD is %.12s; cut the release on an up-to-date main (git fetch, then a branch from origin/main)", tip, head)
	}
	// A run this dispatch starts is newer than every run listed before it, and run IDs grow, so a new ID at main's tip is ours whatever the clocks say.
	before, err := r.gh.dispatches()
	if err != nil {
		return err
	}
	var newest int64
	for _, run := range before {
		newest = max(newest, run.ID)
	}
	if err := r.gh.dispatch(); err != nil {
		return err
	}
	run, err := r.started(newest, tip)
	if err != nil {
		return err
	}
	fmt.Printf("building the Android runtime at %.12s in %s\n", tip, run.URL)
	if run, err = r.finished(run); err != nil {
		return err
	}
	if run.Conclusion != "success" {
		return fmt.Errorf("the run %s ended %s", run.URL, run.Conclusion)
	}
	return r.pin(root, run, tip)
}

// started waits for the run the dispatch started: the first one newer than after built at tip.
func (r *rebuild) started(after int64, tip string) (workflowRun, error) {
	for waited := time.Duration(0); ; waited += r.poll {
		runs, err := r.gh.dispatches()
		if err != nil {
			return workflowRun{}, err
		}
		var found *workflowRun
		for i := range runs {
			if runs[i].ID > after && runs[i].HeadSHA == tip && (found == nil || runs[i].ID < found.ID) {
				found = &runs[i]
			}
		}
		if found != nil {
			return *found, nil
		}
		if waited >= r.start {
			return workflowRun{}, fmt.Errorf("no %s run at %.12s appeared within %v of dispatching it", runtimeWorkflow, tip, r.start)
		}
		r.sleep(r.poll)
	}
}

func (r *rebuild) finished(run workflowRun) (workflowRun, error) {
	for waited := time.Duration(0); run.Status != "completed"; waited += r.poll {
		if waited >= r.finish {
			return run, fmt.Errorf("the run %s did not finish within %v", run.URL, r.finish)
		}
		r.sleep(r.poll)
		var err error
		if run, err = r.gh.run(run.ID); err != nil {
			return run, err
		}
	}
	return run, nil
}

// pin downloads the files the run built, checks they are what they claim to be and that a release holds the same, and only then pins that release.
func (r *rebuild) pin(root string, run workflowRun, tip string) error {
	tmp, err := os.MkdirTemp("", "nsgo-android-runtime-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(tmp)
	if err := r.gh.download(run.ID, tmp); err != nil {
		return err
	}
	built, err := runtimeRelease(root, tmp, tip)
	if err != nil {
		return fmt.Errorf("the %s artifact of %s: %w", runtimeArtifact, run.URL, err)
	}
	manifest, err := built.Published(r.releases)
	if err != nil {
		return fmt.Errorf("the runtime %s built: %w", run.URL, err)
	}
	return pinRuntime(root, manifest)
}

// ghCLI is actions through the gh command, which needs a gh logged in with the right to run workflows.
type ghCLI struct{}

func (ghCLI) mainTip() (string, error) {
	out, err := prebuiltrelease.Run("api", "repos/"+prebuiltrelease.Repo+"/commits/main", "--jq", ".sha")
	return strings.TrimSpace(string(out)), err
}

const runFields = "databaseId,headSha,status,conclusion,url"

func (ghCLI) dispatches() ([]workflowRun, error) {
	out, err := prebuiltrelease.Run("run", "list", "-R", prebuiltrelease.Repo, "--workflow", runtimeWorkflow, "--event", "workflow_dispatch", "--limit", "20", "--json", runFields)
	if err != nil {
		return nil, err
	}
	var runs []workflowRun
	if err := json.Unmarshal(out, &runs); err != nil {
		return nil, fmt.Errorf("gh run list: %w", err)
	}
	return runs, nil
}

func (ghCLI) dispatch() error {
	_, err := prebuiltrelease.Run("workflow", "run", runtimeWorkflow, "-R", prebuiltrelease.Repo, "--ref", "main")
	return err
}

func (ghCLI) run(id int64) (workflowRun, error) {
	var run workflowRun
	out, err := prebuiltrelease.Run("run", "view", strconv.FormatInt(id, 10), "-R", prebuiltrelease.Repo, "--json", runFields)
	if err != nil {
		return run, err
	}
	if err := json.Unmarshal(out, &run); err != nil {
		return run, fmt.Errorf("gh run view: %w", err)
	}
	return run, nil
}

func (ghCLI) download(id int64, dir string) error {
	_, err := prebuiltrelease.Run("run", "download", strconv.FormatInt(id, 10), "-R", prebuiltrelease.Repo, "-n", runtimeArtifact, "-D", dir)
	return err
}
