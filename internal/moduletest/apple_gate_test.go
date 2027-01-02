package moduletest

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"go.yaml.in/yaml/v3"
)

// The required checks "Apple / apple" and "Apple / apple-native" are jobs of apple-tests.yml, which apple.yml calls for a pull request that touches Apple's own code only once its auto-merge is on. GitHub counts a skipped check as passed, so they must stay unreported until then: the condition belongs on the call, not on the jobs.
func TestAppleChecksWaitForAutoMerge(t *testing.T) {
	type workflow struct {
		On struct {
			PullRequest struct {
				Types []string `yaml:"types"`
			} `yaml:"pull_request"`
		} `yaml:"on"`
		Jobs map[string]struct {
			Name string            `yaml:"name"`
			If   string            `yaml:"if"`
			Uses string            `yaml:"uses"`
			With map[string]string `yaml:"with"`
		} `yaml:"jobs"`
	}
	read := func(name string) (wf workflow) {
		data, err := os.ReadFile(filepath.Join(moduleRoot, ".github", "workflows", name))
		if err != nil {
			t.Fatal(err)
		}
		if err := yaml.Unmarshal(data, &wf); err != nil {
			t.Fatal(err)
		}
		return wf
	}
	gate := read("apple.yml")
	if !slices.Contains(gate.On.PullRequest.Types, "auto_merge_enabled") {
		t.Error("turning auto-merge on does not start apple.yml, so its required checks would never report")
	}
	call := gate.Jobs["apple"]
	if call.Name != "Apple" || call.Uses != "./.github/workflows/apple-tests.yml" {
		t.Errorf("apple.yml's job apple is %q and uses %q, want Apple and apple-tests.yml: the required checks carry its name", call.Name, call.Uses)
	}
	if want := "(github.event_name != 'pull_request' || github.event.action == 'auto_merge_enabled' || github.event.pull_request.auto_merge || needs.changes.outputs.apple_own == 'false')"; !strings.Contains(call.If, want) {
		t.Errorf("apple.yml calls the tests if %q, want it to hold %q", call.If, want)
	}
	if want := "${{ needs.changes.outputs.apple_own != 'false' }}"; call.With["run"] != want {
		t.Errorf("apple.yml runs the tests for %q, want %q", call.With["run"], want)
	}
	tests := read("apple-tests.yml")
	for _, check := range []string{"apple", "apple-native"} {
		if job, ok := tests.Jobs[check]; !ok || job.Name != "" {
			t.Errorf("apple-tests.yml has no job whose check is named %s", check)
		}
	}
}

// A pull request that touches none of Apple's own code merges without a Mac's tests, so main must get them: renew-caches.yml starts apple.yml, which reports a failure in an issue.
func TestMainGetsTheAppleTests(t *testing.T) {
	read := func(name string) string {
		data, err := os.ReadFile(filepath.Join(moduleRoot, ".github", "workflows", name))
		if err != nil {
			t.Fatal(err)
		}
		return string(data)
	}
	if !strings.Contains(read("renew-caches.yml"), "\n          renew apple.yml\n") {
		t.Error("renew-caches.yml does not start apple.yml, so nothing tests on a Mac what shared code changed")
	}
	gate := read("apple.yml")
	for _, want := range []string{"\n  workflow_dispatch:\n", "gh issue create --title"} {
		if !strings.Contains(gate, want) {
			t.Errorf("apple.yml does not hold %q", want)
		}
	}
}
