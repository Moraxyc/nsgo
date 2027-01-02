package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"regexp"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/nsgo-dev/nsgo/tools/internal/prebuiltrelease"
)

// Release-quality metrics estimate how many of a release's fixes repaired code written in the same release, so regressions are measured per release rather than guessed: for each fix commit on the first-parent history of base..tip, git blame attributes the pre-existing source lines the fix changed or deleted, at the fix's parent, to the commits that wrote them.
var (
	fixSubjectRE = regexp.MustCompile(`^fix(\(|:|!)`)
	// metricSourceRE is the source the blame counts; tests and test data are excluded, as a fix's test edits say nothing about where the bug came from.
	metricSourceRE = regexp.MustCompile(`\.(go|java|kt|swift|m|js|ts|tsx|wgsl)$`)
	hunkRE         = regexp.MustCompile(`^@@ -(\d+)(?:,(\d+))? `)
	blameLineRE    = regexp.MustCompile(`^([0-9a-f]{40,64}) \d+ \d+`)
)

// regressionLabel is the issue label triagers add to a bug that worked in an earlier release (.github/ISSUE_TEMPLATE/bug.yml).
const regressionLabel = "regression"

// regressionsOpened counts the issues labeled regression opened in [since, until); tests replace it so they never reach GitHub.
var regressionsOpened = ghRegressions

// fixBlame is what the blame of one fix commit found: changed lines written in the range by each commit (cycle), and lines written before it (old).
type fixBlame struct {
	sha, subject string
	origins      map[string]int
	cycle, old   int
}

// inCycle reports whether most of the pre-existing lines the fix changed were written in the range.
func (f fixBlame) inCycle() bool {
	return f.cycle*2 > f.cycle+f.old
}

// dominantOrigin is the in-range commit that wrote most of the fix's changed lines, the smallest hash on a tie.
func (f fixBlame) dominantOrigin() string {
	best, n := "", 0
	for sha, c := range f.origins {
		if c > n || c == n && sha < best {
			best, n = sha, c
		}
	}
	return best
}

// releaseMetrics summarizes the fixes of base..tip.
type releaseMetrics struct {
	base, tip string
	// commits counts the first-parent commits of the range, fixes those of them whose subject is a Conventional Commits fix.
	commits, fixes int
	// inCycle counts the fixes that mainly changed lines written in the range, fixOfFix those of them whose dominant origin is itself a fix.
	inCycle, fixOfFix int
	// regressions counts the issues labeled regression opened between base and tip, or is -1 with regressionsNote saying why it could not be counted.
	regressions     int
	regressionsNote string
}

func (m releaseMetrics) String() string {
	var b strings.Builder
	fmt.Fprintf(&b, "release metrics for %s..%s:\n", m.base, m.tip)
	fmt.Fprintf(&b, "  fix commits: %d of %d first-parent commits\n", m.fixes, m.commits)
	fmt.Fprintf(&b, "  in-cycle fixes: %d (%s of fixes), mainly changing lines written since %s\n", m.inCycle, percent(m.inCycle, m.fixes), m.base)
	fmt.Fprintf(&b, "  fixes of fixes: %d (%s of in-cycle fixes), mainly changing lines of a fix made since %s\n", m.fixOfFix, percent(m.fixOfFix, m.inCycle), m.base)
	if m.regressions < 0 {
		fmt.Fprintf(&b, "  regression issues: not counted (%s)\n", m.regressionsNote)
	} else {
		fmt.Fprintf(&b, "  regression issues: %d opened since %s with the %s label\n", m.regressions, m.base, regressionLabel)
	}
	return b.String()
}

func percent(n, of int) string {
	if of == 0 {
		return "0%"
	}
	return strconv.Itoa((n*100+of/2)/of) + "%"
}

// previousRelease is the newest X.Y.Z tag, pre-releases such as nightlies excluded, reachable from rev's parent, so a release tag on rev itself is never its own base.
func previousRelease(root, rev string) (string, error) {
	out, err := git(root, "describe", "--tags", "--abbrev=0", "--match", "v[0-9]*.[0-9]*.[0-9]*", "--exclude", "v*-*", rev+"^")
	if err != nil {
		return "", fmt.Errorf("no release tag before %s: %w", rev, err)
	}
	return strings.TrimSpace(out), nil
}

// measure computes the metrics of base..tip, blaming the fixes in parallel.
func measure(root, base, tip string) (releaseMetrics, error) {
	m := releaseMetrics{base: base, tip: tip}
	// Every commit of the range, merged branches' included, so an origin's subject is known wherever blame finds it.
	all, err := git(root, "log", "--no-show-signature", "--format=%H %s", base+".."+tip)
	if err != nil {
		return m, err
	}
	subjects := map[string]string{}
	for line := range strings.Lines(all) {
		sha, subject, _ := strings.Cut(strings.TrimRight(line, "\n"), " ")
		subjects[sha] = subject
	}
	first, err := git(root, "log", "--no-show-signature", "--first-parent", "--reverse", "--format=%H %s", base+".."+tip)
	if err != nil {
		return m, err
	}
	var fixes []fixBlame
	for line := range strings.Lines(first) {
		sha, subject, _ := strings.Cut(strings.TrimRight(line, "\n"), " ")
		m.commits++
		if fixSubjectRE.MatchString(subject) {
			fixes = append(fixes, fixBlame{sha: sha, subject: subject})
		}
	}
	m.fixes = len(fixes)
	errs := make([]error, len(fixes))
	jobs := make(chan int)
	var wg sync.WaitGroup
	for range min(runtime.NumCPU(), max(len(fixes), 1)) {
		wg.Go(func() {
			for i := range jobs {
				errs[i] = blameFix(root, &fixes[i], subjects)
			}
		})
	}
	for i := range fixes {
		jobs <- i
	}
	close(jobs)
	wg.Wait()
	if err := errors.Join(errs...); err != nil {
		return m, err
	}
	for _, f := range fixes {
		if !f.inCycle() {
			continue
		}
		m.inCycle++
		if fixSubjectRE.MatchString(subjects[f.dominantOrigin()]) {
			m.fixOfFix++
		}
	}
	return m, nil
}

// blameFix blames, at the fix's parent, the source lines the fix changed or deleted, crediting each to the range when its commit is one of the range's.
// The diff pins its prefixes and color, as a maintainer's diff.noprefix, diff.srcPrefix or color.diff would otherwise hide every file from the parser and report no in-cycle fixes.
func blameFix(root string, f *fixBlame, inRange map[string]string) error {
	parent := f.sha + "^"
	diff, err := git(root, "-c", "core.quotePath=false", "diff", "-U0", "--no-renames", "--no-ext-diff", "--no-color", "--src-prefix=a/", "--dst-prefix=b/", parent, f.sha)
	if err != nil {
		return err
	}
	ranges := map[string][]string{}
	var files []string
	file := ""
	for line := range strings.Lines(diff) {
		line = strings.TrimRight(line, "\n")
		if path, ok := strings.CutPrefix(line, "--- "); ok {
			file, _ = strings.CutPrefix(path, "a/")
			if file == path || !countsAsSource(file) {
				file = ""
			}
			continue
		}
		if file == "" {
			continue
		}
		sm := hunkRE.FindStringSubmatch(line)
		if sm == nil {
			continue
		}
		count := 1
		if sm[2] != "" {
			count, _ = strconv.Atoi(sm[2])
		}
		if count == 0 {
			continue
		}
		if ranges[file] == nil {
			files = append(files, file)
		}
		ranges[file] = append(ranges[file], "-L", sm[1]+",+"+strconv.Itoa(count))
	}
	f.origins = map[string]int{}
	for _, path := range files {
		args := append([]string{"blame", "--porcelain"}, ranges[path]...)
		out, err := git(root, append(args, parent, "--", path)...)
		if err != nil {
			return err
		}
		for line := range strings.Lines(out) {
			sm := blameLineRE.FindStringSubmatch(line)
			if sm == nil {
				continue
			}
			if _, ok := inRange[sm[1]]; ok {
				f.cycle++
				f.origins[sm[1]]++
			} else {
				f.old++
			}
		}
	}
	return nil
}

func countsAsSource(path string) bool {
	return metricSourceRE.MatchString(path) && !strings.Contains(path, "_test.") && !slices.Contains(strings.Split(path, "/"), "testdata")
}

// commitTime is when rev was committed.
func commitTime(root, rev string) (time.Time, error) {
	out, err := git(root, "log", "--no-show-signature", "-1", "--format=%cI", rev)
	if err != nil {
		return time.Time{}, err
	}
	return time.Parse(time.RFC3339, strings.TrimSpace(out))
}

// metrics measures base..tip and counts the regression issues opened between their commits (until now for HEAD), writing the report to w; a regression count gh cannot give becomes a note, not an error.
func metrics(root, base, tip string, w io.Writer) error {
	m, err := measure(root, base, tip)
	if err != nil {
		return err
	}
	m.regressions = -1
	since, err := commitTime(root, base)
	if err != nil {
		return err
	}
	// HEAD is the release being cut, whose regressions run until now; another tip's end at its commit.
	until := time.Now()
	if tip != "HEAD" {
		if until, err = commitTime(root, tip); err != nil {
			return err
		}
	}
	if n, err := regressionsOpened(since, until); err != nil {
		m.regressionsNote = err.Error()
	} else {
		m.regressions = n
	}
	_, err = io.WriteString(w, m.String())
	return err
}

// ghRegressions counts through gh the issues labeled regression opened in [since, until].
func ghRegressions(since, until time.Time) (int, error) {
	const layout = "2006-01-02T15:04:05Z"
	out, err := prebuiltrelease.Run("issue", "list", "-R", prebuiltrelease.Repo, "--state", "all", "--label", regressionLabel, "--limit", "1000", "--json", "number",
		"--search", "created:"+since.UTC().Format(layout)+".."+until.UTC().Format(layout))
	if err != nil {
		return 0, err
	}
	var issues []struct{ Number int }
	if err := json.Unmarshal(out, &issues); err != nil {
		return 0, fmt.Errorf("gh issue list: %w", err)
	}
	return len(issues), nil
}
