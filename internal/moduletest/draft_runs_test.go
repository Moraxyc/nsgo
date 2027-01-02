package moduletest

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"go.yaml.in/yaml/v3"
)

// A workflow whose jobs skip a draft still starts a run for a push to one, and a push followed at once by marking the draft ready starts two in the same second, in either order. The skipped run must not cancel the real one, so it takes a group of its own, while converting back to a draft keeps the real runs' group to cancel them.
func TestDraftRunsKeepTheirOwnGroup(t *testing.T) {
	t.Parallel()
	files, err := filepath.Glob("../../.github/workflows/*.yml")
	if err != nil {
		t.Fatal(err)
	}
	checked := 0
	for _, file := range files {
		data, err := os.ReadFile(file)
		if err != nil {
			t.Fatal(err)
		}
		var workflow struct {
			On          any `yaml:"on"`
			Concurrency struct {
				Group string
			}
		}
		if err := yaml.Unmarshal(data, &workflow); err != nil {
			t.Fatalf("%s: %v", file, err)
		}
		on, _ := workflow.On.(map[string]any)
		pull, _ := on["pull_request"].(map[string]any)
		types, _ := pull["types"].([]any)
		if workflow.Concurrency.Group == "" || !slices.Contains(types, any("converted_to_draft")) {
			continue
		}
		checked++
		if want := "${{ github.event.pull_request.draft && github.event.action != 'converted_to_draft' && '-draft' || '' }}"; !strings.HasSuffix(workflow.Concurrency.Group, want) {
			t.Errorf("%s: the concurrency group %q does not end in %s, so a push to a draft cancels the run that marking it ready started", filepath.Base(file), workflow.Concurrency.Group, want)
		}
	}
	if checked == 0 {
		t.Error("no workflow answers converted_to_draft")
	}
}
