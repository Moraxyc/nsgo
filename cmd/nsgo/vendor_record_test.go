package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/google/licenseclassifier/v2/assets"
)

const fixtureVendorRecord = "version: 1\nmodule: go.example/upstream\nmodule_version: v1.2.3\nsource: go.example/fork\nbase: c6e34f5f\npaths:\n  lib: lib\nexcluded:\n  - lib/test\n"

func TestLicensesCommandVendoredCode(t *testing.T) {
	mit, err := assets.ReadLicenseFile("License/MIT/pristine.txt")
	if err != nil {
		t.Fatal(err)
	}
	mpl, err := assets.ReadLicenseFile("License/MPL-2.0/pristine.txt")
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv("GOWORK", "off")
	t.Setenv("GOFLAGS", "")
	dir := t.TempDir()
	app := filepath.Join(dir, "app")
	writeLicensesFixture(t, dir, filepath.Join(dir, "dep"), string(mit), map[string]string{
		filepath.Join(app, "main.go"):               "package main\n\nimport (\n\t_ \"go.example/app/lib\"\n\t_ \"go.example/dep\"\n)\n\nfunc main() {}\n",
		filepath.Join(app, "lib", "lib.go"):         "package lib\n\nimport _ \"go.example/app/lib/sub\"\n",
		filepath.Join(app, "lib", "sub", "sub.go"):  "package sub\n",
		filepath.Join(app, "lib", "LICENSE"):        string(mpl),
		filepath.Join(app, "lib", vendorRecordName): fixtureVendorRecord,
	})

	var out strings.Builder
	if err := licensesCommand(t.Context(), app, licensesOptions{}, &out); err != nil {
		t.Fatal(err)
	}
	notices := out.String()
	label := "go.example/app/lib, copied from go.example/upstream v1.2.3 via go.example/fork"
	if !strings.Contains(notices, label+"\n") {
		t.Fatalf("notices lack the vendored section %q:\n%s", label, notices)
	}
	if n := strings.Count(notices, string(mpl)); n != 1 {
		t.Fatalf("the vendored license appears %d times, want once", n)
	}

	// The license policy applies to vendored code, and licenses.allow admits its import path.
	if err := os.WriteFile(filepath.Join(app, "nsgo.yaml"), []byte("name: Fixture\nid: dev.example.fixture\nlicenses: { unknown: warn, copyleft: error }\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := licensesCommand(t.Context(), app, licensesOptions{}, &out); err == nil || !strings.Contains(err.Error(), "go.example/app/lib has copyleft license text") {
		t.Fatalf("copyleft vendored code with copyleft: error: %v", err)
	}
	if err := os.WriteFile(filepath.Join(app, "nsgo.yaml"), []byte("name: Fixture\nid: dev.example.fixture\nlicenses: { unknown: warn, copyleft: error, allow: [go.example/app/lib] }\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := licensesCommand(t.Context(), app, licensesOptions{}, &out); err != nil {
		t.Fatalf("allowed copyleft vendored code failed: %v", err)
	}

	// A record that does not parse fails collection.
	if err := os.WriteFile(filepath.Join(app, "lib", vendorRecordName), []byte("version: 1\nmodule: go.example/upstream\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := licensesCommand(t.Context(), app, licensesOptions{}, &out); err == nil || !strings.Contains(err.Error(), vendorRecordName) {
		t.Fatalf("broken record: %v", err)
	}
}

func TestParseVendorRecord(t *testing.T) {
	if _, err := parseVendorRecord([]byte(fixtureVendorRecord)); err != nil {
		t.Fatal(err)
	}
	if _, err := parseVendorRecord([]byte("version: 1\nmodule: go.example/upstream\nmodule_version: v1.2.3\npaths:\n  .: .\n")); err != nil {
		t.Fatalf("root path mapping failed: %v", err)
	}
	for name, data := range map[string]string{
		"no version":        "module: go.example/upstream\nmodule_version: v1.2.3\n",
		"no module":         "version: 1\nmodule_version: v1.2.3\n",
		"bad version":       "version: 1\nmodule: go.example/upstream\nmodule_version: latest\n",
		"unknown field":     "version: 1\nmodule: go.example/upstream\nmodule_version: v1.2.3\ncomponent: x\n",
		"bad base":          "version: 1\nmodule: go.example/upstream\nmodule_version: v1.2.3\nbase: main\n",
		"escaping path":     "version: 1\nmodule: go.example/upstream\nmodule_version: v1.2.3\npaths:\n  lib: ../x\n",
		"backslash path":    "version: 1\nmodule: go.example/upstream\nmodule_version: v1.2.3\npaths:\n  lib\\sub: lib\n",
		"backslash exclude": "version: 1\nmodule: go.example/upstream\nmodule_version: v1.2.3\nexcluded: [lib\\x]\n",
		"unclean exclude":   "version: 1\nmodule: go.example/upstream\nmodule_version: v1.2.3\nexcluded: [lib//x]\n",
		"duplicate key":     "version: 1\nmodule: go.example/upstream\nmodule: go.example/other\nmodule_version: v1.2.3\n",
		"yaml anchor":       "version: 1\nmodule: &m go.example/upstream\nmodule_version: v1.2.3\nsource: *m\n",
		"utf8 bom":          "\xEF\xBB\xBFversion: 1\nmodule: go.example/upstream\nmodule_version: v1.2.3\n",
	} {
		if _, err := parseVendorRecord([]byte(data)); err == nil {
			t.Errorf("%s: parsed", name)
		}
	}
}
