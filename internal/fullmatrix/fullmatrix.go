// Package fullmatrix decides which targets and build tags a run of NSGo's tests and of nsgo check builds besides this machine's own.
//
// By default a run builds this machine's GOOS and GOARCH with the default tags alone, so it compiles core and its dependents once, in CI's platform jobs as on a laptop. A test that builds for another target, with other tags or in a module of its own says so with Needs, or asks Builds for each build, and runs only where NSGO_FULL_MATRIX names what it builds: 1 or all for everything, or a list such as js/wasm,android,tags. CI hands each to the job that covers it, which also sets NSGO_FULL_MATRIX_ONLY so its tests run there alone and nowhere twice.
//
// Inputs has go test's cache see the sources of what such a test builds.
package fullmatrix

import (
	"fmt"
	"os"
	"runtime"
	"slices"
	"strconv"
	"strings"
)

const (
	// Env names what a run builds beside this machine's target: 1 or all for every target and tag set, or a comma-separated list of GOOS/GOARCH pairs, GOOS names and Tags or Modules; unset or 0, nothing.
	Env = "NSGO_FULL_MATRIX"
	// OnlyEnv, set to 1 or to a list as Env takes, has a guarded test binary (Guard) run only the tests that build what Env adds, and of those only the ones whose first need it names; the run without it covers the rest.
	OnlyEnv = "NSGO_FULL_MATRIX_ONLY"
	// Tags names, in Env, the tag sets beyond the default and the dev client's nsgodev, such as nsgo_noupdates and the mini programs'.
	Tags = "tags"
	// Modules names, in Env, the builds of modules of their own, such as a template's app, which compile NSGo again outside this module.
	Modules = "modules"
)

// host is this machine's target.
var host = runtime.GOOS + "/" + runtime.GOARCH

// set is what Env or OnlyEnv names.
type set struct {
	all     bool
	entries []string
}

func parse(v string) set {
	v = strings.TrimSpace(v)
	if v == "all" {
		return set{all: true}
	}
	if on, err := strconv.ParseBool(v); err == nil {
		return set{all: on}
	}
	var s set
	for e := range strings.SplitSeq(v, ",") {
		if e = strings.TrimSpace(e); e != "" {
			s.entries = append(s.entries, e)
		}
	}
	return s
}

func (s set) empty() bool { return !s.all && len(s.entries) == 0 }

// has reports whether s names target: a GOOS/GOARCH pair, which a GOOS entry also names, or Tags or Modules.
func (s set) has(target string) bool {
	if s.all {
		return true
	}
	goos, _, pair := strings.Cut(target, "/")
	for _, e := range s.entries {
		if e == target || pair && e == goos {
			return true
		}
	}
	return false
}

func matrix() set { return parse(os.Getenv(Env)) }

// only returns what OnlyEnv names, and whether it is set.
func only() (set, bool) {
	s := parse(os.Getenv(OnlyEnv))
	return s, !s.empty()
}

// On reports whether this run builds anything beside this machine's target with the default tags.
func On() bool { return !matrix().empty() }

// Local reports whether a build for goos and goarch with tags, comma-separated, is one a default run makes: this machine's target, with no tags.
func Local(goos, goarch, tags string) bool {
	return goos+"/"+goarch == host && tags == ""
}

// Builds reports whether this run makes a build for goos and goarch with tags, comma-separated. A default run makes only the Local ones; Env adds the targets it names with the default tags or nsgodev, and with other tags when it names Tags. Under OnlyEnv a run makes only what Env adds and OnlyEnv names, as the default run makes the rest.
func Builds(goos, goarch, tags string) bool {
	local := Local(goos, goarch, tags)
	s := matrix()
	if s.empty() {
		return local
	}
	target := goos + "/" + goarch
	covered := local || (target == host || s.has(target)) && (tags == "" || tags == "nsgodev" || s.has(Tags))
	if o, ok := only(); ok {
		return covered && !local && o.has(target)
	}
	return covered
}

// T is the part of testing.TB that Needs takes, so this package does not link testing into nsgo.
type T interface {
	Helper()
	Skipf(format string, args ...any)
}

// Needs skips t unless this run builds every target it names, GOOS/GOARCH pairs, Tags or Modules, the first of which is the job's that covers t. This machine's target is always built; under OnlyEnv a test that needs nothing else is skipped, as the default run covers it, and so is one whose first target OnlyEnv does not name.
func Needs(t T, targets ...string) {
	t.Helper()
	if why := needs(targets); why != "" {
		t.Skipf("%s", why)
	}
}

func needs(targets []string) string {
	if o, ok := only(); ok {
		if !slices.ContainsFunc(targets, func(target string) bool { return target != host }) {
			return fmt.Sprintf("builds only %s, which the run without %s covers", host, OnlyEnv)
		}
		if !o.has(targets[0]) {
			return fmt.Sprintf("belongs to the run whose %s names %s", OnlyEnv, targets[0])
		}
	}
	s := matrix()
	for _, target := range targets {
		if target != host && !s.has(target) {
			return fmt.Sprintf("builds %s, which this run does not; set %s=1, or name it there, to run it", target, Env)
		}
	}
	return ""
}
