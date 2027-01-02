package moduletest

import (
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

var (
	iosPackageRun = regexp.MustCompile(`(?m)^\s*go tool nsgo test (.*)\./internal/platform/ios$`)
	iosTestFunc   = regexp.MustCompile(`(?m)^func (Test\w+)\(\w+ \*testing\.T\) \{$`)
	// iosNeedsIPad matches what a test calls or says as it skips on an iPhone: scene_test.go's openSecondScene, or a window as wide as an iPad's.
	iosNeedsIPad = regexp.MustCompile(`openSecondScene\(t|t\.Skip\("needs a window as wide as an iPad's"\)`)
)

// CI runs every test of the iOS package on a simulator: the iPhone job runs the package without -run, as a list of names leaves out the tests nobody adds to it, and the iPad job names those that skip on an iPhone.
func TestIOSNativeTestsRunInCI(t *testing.T) {
	t.Parallel()
	workflow, err := os.ReadFile(filepath.Join(moduleRoot, ".github", "workflows", "test.yml"))
	if err != nil {
		t.Fatal(err)
	}
	whole, onIPad := false, map[string]bool{}
	for _, run := range iosPackageRun.FindAllStringSubmatch(string(workflow), -1) {
		flags := run[1]
		if !strings.Contains(flags, "-target ios_simulator") {
			continue
		}
		_, names, named := strings.Cut(flags, "-run '^")
		if !named {
			whole = true
			continue
		}
		if !strings.Contains(flags, `-device "$ipad"`) {
			continue
		}
		names, _, _ = strings.Cut(names, "$'")
		for name := range strings.SplitSeq(strings.Trim(names, "()"), "|") {
			onIPad[name] = true
		}
	}
	if !whole {
		t.Error("no step of test.yml runs ./internal/platform/ios on a simulator without -run")
	}

	files, err := filepath.Glob(filepath.Join(moduleRoot, "internal", "platform", "ios", "*_test.go"))
	if err != nil {
		t.Fatal(err)
	}
	have, needIPad := map[string]bool{}, 0
	for _, file := range files {
		data, err := os.ReadFile(file)
		if err != nil {
			t.Fatal(err)
		}
		src := string(data)
		for _, at := range iosTestFunc.FindAllStringSubmatchIndex(src, -1) {
			name := src[at[2]:at[3]]
			have[name] = true
			body, _, _ := strings.Cut(src[at[1]:], "\n}\n")
			if !iosNeedsIPad.MatchString(body) {
				continue
			}
			needIPad++
			if !onIPad[name] {
				t.Errorf("%s: %s skips on an iPhone, and the iPad job of test.yml does not name it", filepath.Base(file), name)
			}
		}
	}
	if needIPad == 0 {
		t.Error("found no test that needs an iPad")
	}
	for name := range onIPad {
		if !have[name] {
			t.Errorf("the iPad job of test.yml names %s, which the package does not have", name)
		}
	}
}
