package fullmatrix

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"maps"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"sync"
)

// Package is a package as go list describes it.
type Package struct {
	ImportPath, Dir string
	Standard        bool
	Imports         []string
	Module          *struct{ Dir, GoMod string }

	GoFiles, CgoFiles, CFiles, CXXFiles, MFiles, HFiles, SFiles, SysoFiles, EmbedFiles []string

	// The files this target or these tags leave out, which a changed build constraint brings in.
	IgnoredGoFiles, IgnoredOtherFiles []string
}

// Inputs makes the sources of packages, and of all they import, part of what go test caches the calling test's result by, and returns the packages. args are go list's: flags that choose files, such as -tags, or -test for the packages' tests too, and the packages, listed in dir with env (os.Environ for nil), as the test's own go command gets them.
//
// go test reuses a passing result while the test binary and the files and variables the test opened are the same. It does not see what a command the test starts reads, so a test that builds, runs or lists a package its binary does not import calls Inputs first, or it passes from the cache after that package changed. Files outside the test's module do not count, nor does one added to the module's own directory until something else changes.
//
// A process lists each args once.
func Inputs(dir string, env []string, args ...string) ([]Package, error) {
	if env == nil {
		env = os.Environ()
	}
	key := strings.Join(append(append([]string{dir}, env...), args...), "\x00")
	list, _ := inputs.LoadOrStore(key, sync.OnceValues(func() ([]Package, error) { return listInputs(dir, env, args) }))
	return list.(func() ([]Package, error))()
}

var inputs sync.Map // of func() ([]Package, error)

func listInputs(dir string, env, args []string) ([]Package, error) {
	cmd := exec.Command("go", append([]string{"list", "-deps", "-json=ImportPath,Dir,Standard,Imports,Module,GoFiles,CgoFiles,CFiles,CXXFiles,MFiles,HFiles,SFiles,SysoFiles,EmbedFiles,IgnoredGoFiles,IgnoredOtherFiles"}, args...)...)
	cmd.Dir, cmd.Env = dir, env
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	out, err := cmd.Output()
	if err != nil {
		return nil, fmt.Errorf("go list -deps %s: %v\n%s", strings.Join(args, " "), err, stderr.Bytes())
	}
	var packages []Package
	tests := slices.Contains(args, "-test")
	// A directory's own time changes with what is added to it and removed from it. The module's own directory is left out: nsgo writes .nsgo in it, which would make every result stale.
	stat := map[string]bool{}
	open := map[string]bool{}
	dec := json.NewDecoder(bytes.NewReader(out))
	for {
		var p Package
		if err := dec.Decode(&p); errors.Is(err, io.EOF) {
			break
		} else if err != nil {
			return nil, fmt.Errorf("go list -deps %s: %v", strings.Join(args, " "), err)
		}
		packages = append(packages, p)
		if p.Standard || p.Dir == "" {
			continue
		}
		if p.Module != nil && p.Module.GoMod != "" {
			open[p.Module.GoMod] = true
			open[strings.TrimSuffix(p.Module.GoMod, ".mod")+".sum"] = true
		}
		if p.Module == nil || p.Dir != p.Module.Dir {
			stat[p.Dir] = true
		}
		for _, files := range [][]string{p.GoFiles, p.CgoFiles, p.CFiles, p.CXXFiles, p.MFiles, p.HFiles, p.SFiles, p.SysoFiles, p.EmbedFiles, p.IgnoredGoFiles, p.IgnoredOtherFiles} {
			for _, name := range files {
				// Among the ignored files are tests, and -test's packages hold a generated main.
				if !tests && strings.HasSuffix(name, "_test.go") || filepath.IsAbs(name) {
					continue
				}
				path := filepath.Join(p.Dir, name)
				open[path] = true
				if dir := filepath.Dir(path); dir != p.Dir {
					stat[dir] = true
				}
			}
		}
	}
	if len(packages) == 0 {
		// go list only warns of a pattern that matches nothing.
		return nil, fmt.Errorf("go list -deps %s listed no packages\n%s", strings.Join(args, " "), stderr.Bytes())
	}
	for _, path := range slices.Sorted(maps.Keys(stat)) {
		os.Stat(path)
	}
	for _, path := range slices.Sorted(maps.Keys(open)) {
		if f, err := os.Open(path); err == nil {
			f.Close()
		}
	}
	return packages, nil
}
