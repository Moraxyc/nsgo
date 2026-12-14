package main

import (
	"runtime/debug"
	"testing"
)

func TestNSGoBuildVersionFollowsReplacement(t *testing.T) {
	fork := &debug.Module{Path: "github.com/fork/nsgo", Version: "v0.0.0-20261214000000-abcdefabcdef"}
	for name, info := range map[string]*debug.BuildInfo{
		"main":       {Main: debug.Module{Path: "github.com/nsgo-dev/nsgo", Version: "v0.6.0", Replace: fork}},
		"dependency": {Main: debug.Module{Path: "example.com/app"}, Deps: []*debug.Module{{Path: "github.com/nsgo-dev/nsgo", Version: "v0.6.0", Replace: fork}}},
	} {
		if got := nsgoBuildVersion(info); got != fork.Version {
			t.Errorf("%s: %q, want the replacement's %q", name, got, fork.Version)
		}
	}
	if got := nsgoBuildVersion(&debug.BuildInfo{Main: debug.Module{Path: "github.com/nsgo-dev/nsgo", Version: "(devel)"}}); got != "" {
		t.Errorf("checkout: %q, want none", got)
	}
}
