package moduletest

import (
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	androidruntime "github.com/nsgo-dev/nsgo/internal/platform/android/runtime"
	"github.com/nsgo-dev/nsgo/internal/prebuilt"
)

const (
	ghosttyLibraries = "base/terminal/internal/library/lib"
	androidRuntime   = "internal/platform/android/runtime"
)

// TestNoTrackedPrebuilts keeps the files GitHub releases hold out of Git (#5122): what tools/libghostty and build.sh write is ignored, and the go:embed patterns' .gitkeep files stay.
func TestNoTrackedPrebuilts(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git unavailable")
	}
	if _, err := os.Stat(filepath.Join(moduleRoot, ".git")); err != nil {
		t.Skip("not a checkout")
	}
	kept := map[string]bool{}
	for file := range strings.SplitSeq(strings.Trim(string(platformGit(t, "ls-files", "-z", "--", ghosttyLibraries, androidRuntime)), "\x00"), "\x00") {
		switch {
		case path.Base(file) == ".gitkeep":
			kept[path.Base(path.Dir(file))] = true
		case strings.HasPrefix(file, ghosttyLibraries), strings.HasPrefix(path.Base(file), "classes."):
			t.Errorf("Git tracks %s, which a prebuilt-* release holds: git rm --cached it", file)
		}
	}
	for _, platform := range []string{"darwin-amd64", "darwin-arm64", "js-wasm", "linux-amd64", "linux-arm64", "windows-amd64", "windows-arm64"} {
		if !kept[platform] {
			t.Errorf("%s/%s has no .gitkeep, without which the go command cannot compile base/terminal", ghosttyLibraries, platform)
		}
	}

	var built []string
	libraries, err := prebuilt.Parse(prebuilt.Ghostty)
	if err != nil {
		t.Fatal(err)
	}
	for _, f := range libraries {
		built = append(built, ghosttyLibraries+"/"+f.Key+"/libghostty-vt"+path.Ext(f.Name))
	}
	classes, err := prebuilt.Parse(androidruntime.Prebuilt)
	if err != nil {
		t.Fatal(err)
	}
	for _, f := range classes {
		built = append(built, androidRuntime+"/"+f.Key)
	}
	for _, file := range built {
		cmd := exec.Command("git", "check-ignore", "-q", "--no-index", file)
		cmd.Dir = moduleRoot
		if err := cmd.Run(); err != nil {
			t.Errorf("Git does not ignore %s: %v", file, err)
		}
	}
}

// TestDownloadsCacheFollowsThePins holds every key of CI's cache of pinned downloads to the same files, every one that pins a download among them, so a changed pin makes a new cache and the jobs that restore it ask for the one cache.yml saves.
func TestDownloadsCacheFollowsThePins(t *testing.T) {
	keys := regexp.MustCompile(`nsgo-downloads-\$\{\{ hashFiles\(([^)]*)\) \}\}`)
	seen := map[string][]string{}
	for _, file := range []string{".github/actions/setup-go/action.yml", ".github/workflows/cache.yml"} {
		data, err := os.ReadFile(filepath.Join(moduleRoot, filepath.FromSlash(file)))
		if err != nil {
			t.Fatal(err)
		}
		found := keys.FindAllStringSubmatch(string(data), -1)
		if len(found) == 0 {
			t.Errorf("%s names no cache of pinned downloads", file)
		}
		for _, m := range found {
			seen[m[1]] = append(seen[m[1]], file)
		}
	}
	workflow, err := os.ReadFile(filepath.Join(moduleRoot, ".github", "workflows", "cache.yml"))
	if err != nil {
		t.Fatal(err)
	}
	for _, pins := range []string{prebuilt.GhosttyPath, androidRuntime + "/prebuilt.txt"} {
		if !strings.Contains(string(workflow), "\n      - "+pins+"\n") {
			t.Errorf("cache.yml does not run when %s changes", pins)
		}
	}
	if len(seen) != 1 {
		t.Errorf("the keys differ: %v", seen)
	}
	for files := range seen {
		for _, pins := range []string{"cmd/nsgo/appimage.go", prebuilt.GhosttyPath, androidRuntime + "/prebuilt.txt"} {
			if !strings.Contains(files, "'"+pins+"'") {
				t.Errorf("a key does not follow %s: %s", pins, files)
			}
		}
	}
}
