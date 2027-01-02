package moduletest

import (
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"slices"
	"strings"
	"testing"

	"go.yaml.in/yaml/v3"
)

// test.yml's required checks test and windows each stand for jobs that run side by side, as check.yml's Build and vet does: each runs even when a part fails, as GitHub counts a skipped check as passed, and passes only when every part passed or was skipped for a change that cannot affect it.
func TestTestChecksRequireEveryPart(t *testing.T) {
	data, err := os.ReadFile(filepath.Join(moduleRoot, ".github", "workflows", "test.yml"))
	if err != nil {
		t.Fatal(err)
	}
	var wf struct {
		Jobs map[string]struct {
			Name  string `yaml:"name"`
			If    string `yaml:"if"`
			Needs any    `yaml:"needs"`
			Steps []struct {
				Env map[string]string `yaml:"env"`
				Run string            `yaml:"run"`
			} `yaml:"steps"`
		} `yaml:"jobs"`
	}
	if err := yaml.Unmarshal(data, &wf); err != nil {
		t.Fatal(err)
	}
	result := regexp.MustCompile(`^\$\{\{ needs\.([\w-]+)\.result \}\}$`)
	for _, check := range []string{"test", "windows"} {
		gate := wf.Jobs[check]
		// A draft's skipped check must not be the required one, which appears only once the parts end.
		if want := "${{ github.event.pull_request.draft && '" + check + " (draft)' || '" + check + "' }}"; gate.Name != want {
			t.Errorf("job %s is named %q, want %q", check, gate.Name, want)
		}
		if !strings.Contains(gate.If, "always()") {
			t.Errorf("%s runs if %q, want always(): a failed part would skip it, which counts as passed", check, gate.If)
		}
		if len(gate.Steps) != 1 {
			t.Fatalf("%s has %d steps, want one", check, len(gate.Steps))
		}
		needs, _ := gate.Needs.([]any)
		keys := map[string]string{} // the variable holding each part's result
		for key, value := range gate.Steps[0].Env {
			if m := result.FindStringSubmatch(value); m != nil {
				keys[m[1]] = key
			}
		}
		parts := []string{"changes"}
		for id := range wf.Jobs {
			if strings.HasPrefix(id, check+"-") {
				parts = append(parts, id)
			}
		}
		if len(parts) < 3 {
			t.Fatalf("%s stands for %v, want jobs named %s-", check, parts, check)
		}
		for _, id := range parts {
			if !slices.Contains(needs, any(id)) || keys[id] == "" {
				t.Errorf("%s does not check the result of job %s", check, id)
			}
		}

		if runtime.GOOS == "windows" {
			continue // the step runs under bash on Linux
		}
		if _, err := exec.LookPath("bash"); err != nil {
			continue
		}
		passes := func(part, ended string, unaffected bool) (bool, string) {
			cmd := exec.Command("bash", "-c", gate.Steps[0].Run)
			cmd.Env = os.Environ()
			for id, key := range keys {
				if id == part {
					cmd.Env = append(cmd.Env, key+"="+ended)
				} else {
					cmd.Env = append(cmd.Env, key+"=success")
				}
			}
			for key := range gate.Steps[0].Env {
				if strings.HasSuffix(key, "_UNAFFECTED") {
					value := "false"
					if unaffected && key == keys[part]+"_UNAFFECTED" {
						value = "true"
					}
					cmd.Env = append(cmd.Env, key+"="+value)
				}
			}
			out, err := cmd.CombinedOutput()
			return err == nil, string(out)
		}
		if ok, out := passes("", "", false); !ok {
			t.Errorf("%s fails when every part passed\n%s", check, out)
		}
		for _, part := range parts {
			for _, ended := range []string{"failure", "cancelled", "skipped"} {
				if ok, out := passes(part, ended, false); ok {
					t.Errorf("%s passes when %s ended as %s\n%s", check, part, ended, out)
				}
			}
			if _, skips := gate.Steps[0].Env[keys[part]+"_UNAFFECTED"]; !skips {
				continue
			}
			if ok, out := passes(part, "skipped", true); !ok {
				t.Errorf("%s fails when %s was skipped for a change that cannot affect it\n%s", check, part, out)
			}
			if ok, out := passes(part, "failure", true); ok {
				t.Errorf("%s passes when %s failed\n%s", check, part, out)
			}
		}
	}
}
