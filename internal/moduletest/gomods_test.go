package moduletest

import (
	"os"
	"path/filepath"
	"testing"

	"golang.org/x/mod/modfile"
	"golang.org/x/mod/semver"
)

// TestNestedModulesFollowTheRoot fails when a module built against this checkout requires a dependency below the root module's version, as an update of the root alone leaves it: go build then refuses its go.mod. go mod tidy never selects a lower version, and may need a higher one for the module's own dependencies. Reading the files needs no network, so a requirement that is missing or unused is left to go mod tidy.
func TestNestedModulesFollowTheRoot(t *testing.T) {
	t.Chdir(moduleRoot)
	read := func(name string) *modfile.File {
		t.Helper()
		data, err := os.ReadFile(name)
		if err != nil {
			t.Fatal(err)
		}
		file, err := modfile.Parse(name, data, nil)
		if err != nil {
			t.Fatal(err)
		}
		return file
	}
	root := read("go.mod")
	versions := map[string]string{}
	for _, r := range root.Require {
		versions[r.Mod.Path] = r.Mod.Version
	}
	mods, err := filepath.Glob("internal/testhost/testdata/*/go.mod")
	if err != nil || len(mods) == 0 {
		t.Fatalf("no fixture modules: %v", err)
	}
	for _, name := range append(mods, "benchmark/go.mod") {
		for _, r := range read(name).Require {
			if want := versions[r.Mod.Path]; semver.Compare(r.Mod.Version, want) < 0 {
				t.Errorf("%s requires %s, below the root module's %s: run go mod tidy in %s", name, r.Mod, want, filepath.Dir(name))
			}
		}
	}
}
