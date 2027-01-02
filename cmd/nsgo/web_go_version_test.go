package main

import (
	"context"
	"slices"
	"strings"
	"testing"
)

func TestWebGoVersionWarning(t *testing.T) {
	for _, c := range []struct {
		name, version string
		want          []string
	}{
		{name: "upstream release", version: "go1.27.5"},
		{name: "release candidate", version: "go1.27.0-rc.1"},
		{name: "beta", version: "go1.28.0-beta.1"},
		{name: "vendor suffix in parentheses", version: "go1.27.5 (Red Hat 1.27.5-1.0.1.el9_9)",
			want: []string{"Go 1.27.5 (Red Hat 1.27.5-1.0.1.el9_9)", "GOTOOLCHAIN=go1.27.5"}},
		{name: "vendor suffix after a space", version: "go1.27.5 X:boringcrypto",
			want: []string{"Go 1.27.5 X:boringcrypto", "GOTOOLCHAIN=go1.27.5"}},
	} {
		t.Run(c.name, func(t *testing.T) {
			got := webGoVersionWarning(c.version)
			if len(c.want) == 0 {
				if got != "" {
					t.Fatalf("webGoVersionWarning(%q) = %q, want no warning", c.version, got)
				}
				return
			}
			for _, want := range c.want {
				if !strings.Contains(got, want) {
					t.Errorf("webGoVersionWarning(%q) = %q, want it to contain %q", c.version, got, want)
				}
			}
		})
	}
}

func TestWarnWebGoVersion(t *testing.T) {
	for _, c := range []struct {
		name, target, version string
		want                  bool
	}{
		{name: "web vendor Go", target: "web", version: "go1.27.5 (Red Hat 1.27.5-1.0.1.el9_9)", want: true},
		{name: "web upstream Go", target: "web", version: "go1.27.5"},
		{name: "web release candidate", target: "web", version: "go1.28.0-rc.1"},
		{name: "native vendor Go", target: "native", version: "go1.27.5 (Red Hat 1.27.5-1.0.1.el9_9)"},
	} {
		t.Run(c.name, func(t *testing.T) {
			ran := 0
			ctx := withProcessRunner(t, func(_ context.Context, cmd processCommand) ([]byte, error) {
				ran++
				if cmd.name != "go" || !slices.Equal(cmd.args, []string{"env", "GOVERSION"}) {
					t.Fatalf("ran %s %q, want go env GOVERSION", cmd.name, cmd.args)
				}
				return []byte(c.version + "\n"), nil
			})
			out := captureStderr(t, func() { warnWebGoVersion(ctx, []string{c.target}) })
			if c.target != "web" && ran != 0 {
				t.Fatalf("native target ran go env %d times", ran)
			}
			if got := strings.Contains(out, "GOTOOLCHAIN=go1.27.5"); got != c.want {
				t.Errorf("warning output = %q, want warning %v", out, c.want)
			}
			if !c.want && strings.TrimSpace(out) != "" {
				t.Errorf("output = %q, want nothing", out)
			}
		})
	}
}

func TestDoctorWarnsForWebBuiltWithVendorGo(t *testing.T) {
	upstream := &machine{goos: "darwin", goarch: "arm64", goVersion: "go1.27.5"}
	if why := upstream.run("web").why; why != "" {
		t.Errorf("upstream Go web verdict says %q, want none", why)
	}
	vendored := &machine{goos: "darwin", goarch: "arm64", goVersion: "go1.27.5 (Red Hat 1.27.5-1.0.1.el9_9)"}
	verdict := vendored.run("web")
	if !verdict.ok || !strings.Contains(verdict.why, "GOTOOLCHAIN=go1.27.5") {
		t.Errorf("vendor Go web run verdict = %+v, want ok with GOTOOLCHAIN=go1.27.5", verdict)
	}
	if verdict := vendored.build("web"); !verdict.ok || !strings.Contains(verdict.why, "GOTOOLCHAIN=go1.27.5") {
		t.Errorf("vendor Go web build verdict = %+v, want ok with GOTOOLCHAIN=go1.27.5", verdict)
	}
	if why := vendored.run("macos_arm64").why; why != "" {
		t.Errorf("native verdict says %q, want none", why)
	}
}
