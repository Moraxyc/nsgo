//go:build !nsgo_release || nsgodev || nsgoautomation || nsgotest || nsgodevtools

package devtools

import (
	"testing"
	"time"

	idev "github.com/nsgo-dev/nsgo/internal/devtools"
)

type testSurface struct {
	id, graph int
}

func (s *testSurface) ID() int                               { return s.id }
func (s *testSurface) Graph() int                            { return s.graph }
func (s *testSurface) Post(fn func())                        { fn() }
func (s *testSurface) Locale() string                        { return "" }
func (s *testSurface) Elements() idev.Node                   { return idev.Node{} }
func (s *testSurface) Owners() idev.Owner                    { return idev.Owner{} }
func (s *testSurface) Inspect(uint32)                        {}
func (s *testSurface) Highlight(bool)                        {}
func (s *testSurface) Layout(bool)                           {}
func (s *testSurface) WatchLayout(func(bool))                {}
func (s *testSurface) Pick(bool, func(uint32), func(uint32)) {}
func (s *testSurface) Record(bool, func(idev.Step))          {}
func (s *testSurface) Set(uint64, string) error              { return nil }
func (s *testSurface) Hot(int) []idev.Computation            { return nil }
func (s *testSurface) Follow(idev.Follower)                  {}

func TestPanelStorePreservesCommitGraphIdentity(t *testing.T) {
	ps := &panelStore{
		cfg:       defaultConfig(),
		state:     map[string]any{},
		listeners: map[*panelListener]struct{}{},
	}

	ps.appendCommit(idev.CommitRecord{Graph: 1, Surface: 0, Items: 2, Took: time.Millisecond})
	ps.appendCommit(idev.CommitRecord{Graph: 2, Surface: 0, Items: 3, Took: 2 * time.Millisecond})
	ps.appendCommit(idev.CommitRecord{Graph: 3, Surface: 0, Items: 4, Took: 3 * time.Millisecond})

	got := ps.commitsSnapshot()
	if len(got) != 3 {
		t.Fatalf("len(commits) = %d, want 3", len(got))
	}
	for i, wantGraph := range []int{1, 2, 3} {
		if got[i].graph != wantGraph || got[i].surface != 0 {
			t.Fatalf("commit[%d] = (graph=%d, surface=%d), want (graph=%d, surface=0)", i, got[i].graph, got[i].surface, wantGraph)
		}
	}
}

func TestCommitOriginScopeAndSurfaceMatching(t *testing.T) {
	s1 := &testSurface{graph: 1, id: 0}
	s1w2 := &testSurface{graph: 1, id: 1}
	s2 := &testSurface{graph: 2, id: 0}

	cG1S0 := commitEntry{id: 1, graph: 1, surface: 0}
	cG1S1 := commitEntry{id: 2, graph: 1, surface: 1}
	cG2S0 := commitEntry{id: 3, graph: 2, surface: 0}

	// Single graph, single surface.
	sc := computeCommitOriginScope([]commitEntry{cG1S0}, []idev.Surface{s1}, s1)
	if sc.multiGraph || sc.multiSurface {
		t.Fatalf("single surface scope = %+v, want {false, false}", sc)
	}

	// Single graph, multiple surfaces.
	sc = computeCommitOriginScope([]commitEntry{cG1S0, cG1S1}, []idev.Surface{s1, s1w2}, s1)
	if sc.multiGraph || !sc.multiSurface {
		t.Fatalf("multi-window scope = %+v, want {false, true}", sc)
	}
	if got := formatCommitOrigin(cG1S1, sc); got != "s1" {
		t.Fatalf("formatCommitOrigin(multiSurface) = %q, want %q", got, "s1")
	}

	// Multiple concurrent graphs with identical local surface ID 0.
	sc = computeCommitOriginScope([]commitEntry{cG1S0, cG2S0}, []idev.Surface{s1, s2}, s1)
	if !sc.multiGraph {
		t.Fatalf("multi-graph scope = %+v, want multiGraph=true", sc)
	}
	if got := formatCommitOrigin(cG1S0, sc); got != "g1:s0" {
		t.Fatalf("formatCommitOrigin(g1:s0) = %q, want %q", got, "g1:s0")
	}
	if got := formatCommitOrigin(cG2S0, sc); got != "g2:s0" {
		t.Fatalf("formatCommitOrigin(g2:s0) = %q, want %q", got, "g2:s0")
	}

	// Graph 1 closed, graph 2 active with same local surface ID 0 (even before graph 2 commits).
	sc = computeCommitOriginScope([]commitEntry{cG1S0}, []idev.Surface{s2}, s2)
	if !sc.multiGraph {
		t.Fatalf("reopened graph scope = %+v, want multiGraph=true", sc)
	}
	if commitMatchesSurface(cG1S0, s2) {
		t.Fatal("closed graph 1 surface 0 must not match active graph 2 surface 0")
	}
	if !commitMatchesSurface(cG2S0, s2) {
		t.Fatal("graph 2 surface 0 must match active graph 2 surface 0")
	}
}

func TestPanelStoreRingBuffersAndErrorCount(t *testing.T) {
	ps := &panelStore{
		cfg:       defaultConfig(),
		state:     map[string]any{},
		listeners: map[*panelListener]struct{}{},
	}

	// Fill past maxBufferedCommits and verify chronological order.
	totalCommits := maxBufferedCommits + 37
	for i := 1; i <= totalCommits; i++ {
		ps.appendCommit(idev.CommitRecord{Graph: 1, Surface: i, Items: i})
	}
	commits := ps.commitsSnapshot()
	if len(commits) != maxBufferedCommits {
		t.Fatalf("len(commits) = %d, want %d", len(commits), maxBufferedCommits)
	}
	wantFirst := totalCommits - maxBufferedCommits + 1
	for i, c := range commits {
		if c.surface != wantFirst+i {
			t.Fatalf("commits[%d].surface = %d, want %d", i, c.surface, wantFirst+i)
		}
	}

	// Fill past maxBufferedLogs with mixed error/info levels and verify order + errorCount.
	totalLogs := maxBufferedLogs + 73
	for i := 1; i <= totalLogs; i++ {
		lvl := LogInfo
		if i%5 == 0 {
			lvl = LogError
		}
		ps.appendLog(lvl, "msg")
	}
	logs := ps.logsSnapshot()
	if len(logs) != maxBufferedLogs {
		t.Fatalf("len(logs) = %d, want %d", len(logs), maxBufferedLogs)
	}
	wantErrs := 0
	wantFirstID := uint64(totalLogs - maxBufferedLogs + 1)
	for i, l := range logs {
		if l.id != wantFirstID+uint64(i) {
			t.Fatalf("logs[%d].id = %d, want %d", i, l.id, wantFirstID+uint64(i))
		}
		if l.level == LogError {
			wantErrs++
		}
	}
	if ps.errorCount != wantErrs {
		t.Fatalf("errorCount = %d, want %d", ps.errorCount, wantErrs)
	}
}

func BenchmarkPanelStoreAppendCommit(b *testing.B) {
	ps := &panelStore{
		cfg:       defaultConfig(),
		state:     map[string]any{},
		listeners: map[*panelListener]struct{}{},
	}
	for i := range maxBufferedCommits {
		ps.appendCommit(idev.CommitRecord{Graph: 1, Surface: 0, Items: i})
	}
	rec := idev.CommitRecord{Graph: 1, Surface: 0, Items: 3, Took: time.Millisecond}
	b.ReportAllocs()
	b.ResetTimer()
	for b.Loop() {
		ps.appendCommit(rec)
	}
}

func BenchmarkPanelStoreAppendLog(b *testing.B) {
	ps := &panelStore{
		cfg:       defaultConfig(),
		state:     map[string]any{},
		listeners: map[*panelListener]struct{}{},
	}
	for i := range maxBufferedLogs {
		lvl := LogInfo
		if i%10 == 0 {
			lvl = LogError
		}
		ps.appendLog(lvl, "log entry")
	}
	b.ReportAllocs()
	b.ResetTimer()
	for i := range b.N {
		lvl := LogInfo
		if i%10 == 0 {
			lvl = LogError
		}
		ps.appendLog(lvl, "log entry")
	}
}
