//go:build linux && !android

package linux

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestWebKitSandboxProbe(t *testing.T) {
	if webKitPackagedSandbox() {
		t.Skip("WebKit uses a package or container sandbox")
	}
	dir := t.TempDir()
	restriction := filepath.Join(dir, "restriction")
	bwrap := filepath.Join(dir, "bwrap")
	if err := os.WriteFile(bwrap, []byte("#!/bin/sh\nprintf 'namespace denied\\n' >&2\nexit 1\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("WEBKIT_DISABLE_SANDBOX_THIS_IS_DANGEROUS", "0")
	for _, tc := range []struct {
		name    string
		setting string
		helper  string
		want    string
	}{
		{name: "no restriction file and denied", helper: bwrap, want: "allow unprivileged user namespaces"},
		{name: "no restriction file and allowed", helper: "/usr/bin/true"},
		{name: "restriction off and denied", setting: "0\n", helper: bwrap, want: "allow unprivileged user namespaces"},
		{name: "restriction on and allowed", setting: "1\n", helper: "/usr/bin/true"},
		{name: "restriction on and denied", setting: "1\n", helper: bwrap, want: "AppArmor profile that grants userns"},
		{name: "no system helper", setting: "1\n", helper: filepath.Join(dir, "missing")},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if tc.setting != "" {
				if err := os.WriteFile(restriction, []byte(tc.setting), 0o644); err != nil {
					t.Fatal(err)
				}
			}
			err := checkWebKitSandbox(restriction, tc.helper)
			if tc.want != "" {
				if err == nil || !strings.Contains(err.Error(), tc.want) || !strings.Contains(err.Error(), "namespace denied") {
					t.Fatalf("checkWebKitSandbox = %v, want %q and helper output", err, tc.want)
				}
			} else if err != nil {
				t.Fatal(err)
			}
		})
	}
}
