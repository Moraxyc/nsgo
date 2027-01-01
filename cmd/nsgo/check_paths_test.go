package main

import (
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

// fakeGoVet records each go vet's working directory and arguments, and fails matching commands with a diagnostic.
func fakeGoVet(t *testing.T, failOn string) string {
	t.Helper()
	if runtime.GOOS == "windows" {
		t.Skip("the fake go command is a shell script")
	}
	dir := t.TempDir()
	log := filepath.Join(dir, "vet.log")
	fail := ""
	if failOn != "" {
		fail = fmt.Sprintf("\ncase \"$PWD $*\" in\n*%s*) echo \"fake diagnostic for %s\" >&2; exit 1;;\nesac\n", failOn, failOn)
	}
	script := `#!/bin/sh
if [ "$1" = env ]; then
	if [ "$2" = -json ]; then echo '{}'; fi
	exit 0
fi
[ "$1" = vet ] || exit 0
echo "$PWD $*" >> '` + log + `'
` + fail + `exit 0
`
	if err := os.WriteFile(filepath.Join(dir, "go"), []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", dir+string(os.PathListSeparator)+os.Getenv("PATH"))
	t.Setenv("GOENV", filepath.Join(dir, "goenv"))
	return log
}

func readVetLog(t *testing.T, path string) []string {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var lines []string
	for line := range strings.SplitSeq(strings.TrimSpace(string(data)), "\n") {
		if line != "" {
			lines = append(lines, line)
		}
	}
	return lines
}

// Paths in one module are checked in one pass with go vet given all their tree patterns.
func TestCheckPathsOneModuleOneVet(t *testing.T) {
	root := t.TempDir()
	writeFiles(t, root, map[string]string{
		"go.mod":     "module multipaths\n\ngo 1.26\n",
		"pkg/a/a.go": "package a\n\nvar A = 1\n",
		"pkg/b/b.go": "package b\n\nvar B = 1\n",
	})
	log := fakeGoVet(t, "")
	t.Chdir(root)
	if err := checkPaths(t.Context(), []string{"./pkg/a/...", "./pkg/b/..."}, "", 0); err != nil {
		t.Fatalf("checkPaths: %v", err)
	}
	vets := readVetLog(t, log)
	if len(vets) != 1 {
		t.Fatalf("ran %d vets, want one pass:\n%s", len(vets), strings.Join(vets, "\n"))
	}
	for _, want := range []string{" vet ", "./pkg/a/...", "./pkg/b/..."} {
		if !strings.Contains(vets[0], want) {
			t.Errorf("go vet call %q does not contain %q", vets[0], want)
		}
	}
	if !strings.Contains(vets[0], root) {
		t.Errorf("go vet ran outside the module root %s: %q", root, vets[0])
	}
}

// Paths in different modules are checked in turn under their own locks, and a failure in either fails the check.
func TestCheckPathsDifferentModulesInTurn(t *testing.T) {
	root := t.TempDir()
	writeFiles(t, root, map[string]string{
		"modA/go.mod":     "module moda\n\ngo 1.26\n",
		"modA/pkg/a/a.go": "package a\n\nvar A = 1\n",
		"modB/go.mod":     "module modb\n\ngo 1.26\n",
		"modB/pkg/b/b.go": "package b\n\nvar B = 1\n",
	})
	paths := []string{"./modA/pkg/a/...", "./modB/pkg/b/..."}
	t.Chdir(root)
	for _, failOn := range []string{"", "/modA/", "/modB/"} {
		name := "clean"
		if failOn != "" {
			name = "fail " + strings.Trim(failOn, "/")
		}
		t.Run(name, func(t *testing.T) {
			log := fakeGoVet(t, failOn)
			err := checkPaths(t.Context(), paths, "", 0)
			if failOn == "" {
				if err != nil {
					t.Fatalf("checkPaths: %v", err)
				}
			} else if err == nil || !strings.Contains(err.Error(), "fake diagnostic for "+failOn) {
				t.Fatalf("checkPaths returned %v, want the failing module's diagnostic", err)
			}
			vets := readVetLog(t, log)
			if len(vets) != 2 {
				t.Fatalf("ran %d vets, want one per module:\n%s", len(vets), strings.Join(vets, "\n"))
			}
			if !strings.Contains(vets[0], filepath.Join(root, "modA", "pkg", "a")) ||
				!strings.Contains(vets[1], filepath.Join(root, "modB", "pkg", "b")) {
				t.Errorf("vets are not in module order:\n%s", strings.Join(vets, "\n"))
			}
		})
	}
}

// The command line accepts several paths before its flags.
func TestCheckCommandAcceptsSeveralPaths(t *testing.T) {
	root := t.TempDir()
	writeFiles(t, root, map[string]string{
		"go.mod":     "module multipaths\n\ngo 1.26\n",
		"pkg/a/a.go": "package a\n\nvar A = 1\n",
		"pkg/b/b.go": "package b\n\nvar B = 1\n",
	})
	for _, tc := range []struct {
		name string
		args []string
	}{
		{name: "paths", args: []string{"check", "./pkg/a/...", "./pkg/b/..."}},
		{name: "double dash", args: []string{"check", "--", "./pkg/a/...", "./pkg/b/..."}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			log := fakeGoVet(t, "")
			_, stderr, err := runCheckCLI(t, root, tc.args...)
			if err != nil {
				t.Fatalf("nsgo %q: %v\n%s", tc.args, err, stderr)
			}
			vets := readVetLog(t, log)
			if len(vets) != 1 || !strings.Contains(vets[0], "./pkg/a/...") || !strings.Contains(vets[0], "./pkg/b/...") {
				t.Fatalf("go vet calls = %q, want one with both patterns", vets)
			}
		})
	}
}

// check -h names the positional argument.
func TestCheckHelpNamesPaths(t *testing.T) {
	_, stderr, err := runCheckCLI(t, t.TempDir(), "check", "-h")
	if err != nil {
		t.Fatalf("check -h: %v\n%s", err, stderr)
	}
	if !strings.Contains(stderr, "usage:") || !strings.Contains(stderr, "check") || !strings.Contains(stderr, "dir/...") {
		t.Fatalf("check -h output does not name the paths:\n%s", stderr)
	}
}
