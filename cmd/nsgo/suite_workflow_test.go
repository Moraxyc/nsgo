package main

import (
	"os"
	"os/exec"
	"regexp"
	"slices"
	"strings"
	"testing"

	"go.yaml.in/yaml/v3"
)

// test.yml's test-packages job runs the suite as one nsgo test of the packages go list finds, and its test-native job the ones that leaves out. A package neither runs is never tested; the dev client's nsgodev variant runs only when the suite lists its package. So this checks the two against the module's own packages.
func TestSuiteStepTestsEveryPackage(t *testing.T) {
	t.Parallel()
	data, err := os.ReadFile("../../.github/workflows/test.yml")
	if err != nil {
		t.Fatal(err)
	}
	var workflow struct {
		Jobs map[string]struct {
			Steps []struct {
				Name string
				Run  string
			}
		}
	}
	if err := yaml.Unmarshal(data, &workflow); err != nil {
		t.Fatal(err)
	}
	var suite string
	for _, step := range workflow.Jobs["test-packages"].Steps {
		if step.Name == "Test every package" {
			suite = step.Run
		}
	}
	list := regexp.MustCompile(`(?m)^packages=\$\(go list \./\.\.\. \| grep -vFx ([^ )]+)\)$`).FindStringSubmatch(suite)
	args, ok := cutWorkflowNsgoTest(suite)
	if list == nil || !ok {
		t.Fatalf("the test-packages job has no step Test every package that runs nsgo test of what go list ./... finds: %q", suite)
	}
	// The packages are the arguments that are not flags, before -- hands the rest to go test.
	args, _, _ = strings.Cut(args, " -- ")
	if !slices.Contains(strings.Fields(args), "$packages") || strings.Contains(args, " -run") {
		t.Errorf("Test every package does not test every one of $packages: %q", args)
	}
	all := goList(t, "./...")
	left := list[1]
	if !slices.Contains(all, left) {
		t.Errorf("Test every package leaves out %s, which the module does not have", left)
	}
	if left == nsgoModule+"/internal/dev" {
		t.Errorf("Test every package leaves out the dev client, so its nsgodev variant never runs")
	}
	// Another step runs the whole package the suite leaves out.
	dir := "./" + strings.TrimPrefix(left, nsgoModule+"/")
	whole := slices.ContainsFunc(workflow.Jobs["test-native"].Steps, func(step struct {
		Name string
		Run  string
	}) bool {
		args, ok := cutWorkflowNsgoTest(step.Run)
		args, _, _ = strings.Cut(args, " -- ")
		return ok && !strings.Contains(strings.TrimSpace(step.Run), "\n") && slices.Equal(strings.Fields(args), []string{"-failfast", dir})
	})
	if !whole {
		t.Errorf("Test every package leaves out %s, and no step of the test-native job runs the whole of it", left)
	}
}

// goList expands the patterns as `go tool nsgo test` does: from the module
// root, where a directory names its own package and /... its tree.
func goList(t *testing.T, patterns ...string) []string {
	t.Helper()
	keyOnNSGo(t, "")
	cmd := exec.Command("go", append([]string{"list"}, patterns...)...)
	// The patterns are written from the module root, as test.yml has them.
	cmd.Dir = "../.."
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("go list %v: %v: %s", patterns, err, out)
	}
	return strings.Fields(string(out))
}
