package moduletest

import (
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

var (
	backendTest    = regexp.MustCompile(`(?m)^func (Test\w+)\(t \*testing\.T\)`)
	backendTag     = regexp.MustCompile(`(?m)^//go:build .*[^!\w](nsgotest|nsgodev|nsgoautomation)\b`)
	backendCommand = regexp.MustCompile(`(?m)^.*-run '([^']*)'.*$`)
	leftOutTest    = regexp.MustCompile(`(?m)^  '(Test\w+)[^']*'$`)
)

// Each test of the Windows backend runs in CI. .github/scripts/windows-backend.sh runs all that need no build tag and counts them itself; those behind one run only when a step of test.yml names them with the tag, and what the script leaves out must still exist.
func TestTaggedWindowsTestsRunInCI(t *testing.T) {
	read := func(elem ...string) string {
		t.Helper()
		data, err := os.ReadFile(filepath.Join(append([]string{moduleRoot}, elem...)...))
		if err != nil {
			t.Fatal(err)
		}
		return strings.ReplaceAll(string(data), "\r\n", "\n")
	}
	workflow := read(".github", "workflows", "test.yml")
	script := read(".github", "scripts", "windows-backend.sh")
	if !strings.Contains(workflow, ".github/scripts/windows-backend.sh") {
		t.Error("no step of test.yml runs .github/scripts/windows-backend.sh")
	}
	named := map[string][]*regexp.Regexp{} // build tag to the -run patterns of the commands that set it
	for _, m := range backendCommand.FindAllStringSubmatch(workflow, -1) {
		_, tags, ok := strings.Cut(m[0], "-tags=")
		if ok && strings.Contains(m[0], "./internal/platform/windows ") {
			tag := strings.Fields(tags)[0]
			named[tag] = append(named[tag], regexp.MustCompile(m[1]))
		}
	}

	files, _ := filepath.Glob(filepath.Join(moduleRoot, "internal", "platform", "windows", "*_test.go"))
	exists := map[string]bool{}
	tagged := 0
	for _, path := range files {
		source := read("internal", "platform", "windows", filepath.Base(path))
		tag := ""
		if m := backendTag.FindStringSubmatch(source); m != nil {
			tag = m[1]
		}
		for _, m := range backendTest.FindAllStringSubmatch(source, -1) {
			exists[m[1]] = true
			if tag == "" {
				continue
			}
			tagged++
			runs := false
			for _, pattern := range named[tag] {
				runs = runs || pattern.MatchString(m[1])
			}
			if !runs {
				t.Errorf("no step of test.yml runs %s of %s: name it in one's -run with -tags=%s", m[1], filepath.Base(path), tag)
			}
		}
	}
	if tagged == 0 {
		t.Error("found no Windows test behind a build tag")
	}
	left := leftOutTest.FindAllStringSubmatch(script, -1)
	if len(left) == 0 {
		t.Error("read nothing of what the script leaves out")
	}
	for _, m := range left {
		if !exists[m[1]] {
			t.Errorf("windows-backend.sh leaves out %s, which does not exist", m[1])
		}
	}
}
