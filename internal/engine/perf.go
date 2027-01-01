// Performance monitoring: what a surface's frames and commits cost while it
// runs, for an on-screen monitor (`nsgo dev`) or the app's own tooling.
//
// A PerfMonitor is shared by the two threads of a surface:
//
//   - the engine goroutine records every wake-up that produced a commit
//     (the app's code and the core's work, CommitTiming) and how long it
//     was busy at all;
//   - the main thread records the time it spends on the surface
//     (RecordWork: applying batches, ticking animations, handling input) and
//     closes a frame at every display refresh (Vsync): a refresh in which
//     something changed is a frame the screen showed, and its cost is the
//     main-thread work since the previous refresh. It also reports how long
//     a batch waited between the engine handing it over and the main thread
//     applying it (RecordLatency).
//
// Snapshot turns what was recorded into readings (PerfSnapshot); Readings
// formats them for a monitor panel.
//
// Nothing is measured while no monitor is installed (engine.Options.Perf is
// nil): the engine checks one pointer per wake-up, the platforms one per
// frame.
//
// The readings follow NSH's (`nsh_engine::perf`): the headline rate counts
// frames that reached the screen, MAX is derived from what a frame cost
// rather than counted (so the monitor never drives frames to find it), and
// the first frames, the cold ones, are not counted.
package engine

import (
	"fmt"
	"math"
	"runtime/debug"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/nsgo-dev/nsgo/internal/driver"
)

// Samples kept for the distributions (frames, commits).
const perfCapacity = 120

// The window over which rates (frames, commits per second) are counted.
const perfRateWindow = time.Second

// Frames and commits not counted after the monitor is installed: the first
// ones after a start are cold (caches, fonts, the first layout) and are not
// what the app costs to run.
const perfWarmup = 4

// CommitTiming is what one engine wake-up that committed cost.
type CommitTiming struct {
	// App is the app's code: event handlers, timers, effects and the other
	// work of the wake-up less Core.
	App time.Duration
	// Core is the core: applying what changed, rendering components,
	// typesetting text, layout and diffing into mount items.
	Core time.Duration
	// Items are the mount items the commit produced.
	Items int
	// Phases splits Core by commit phase when phase timing is enabled.
	Phases driver.CommitPhases
	// Work is the core's layout, text, class-style and list cache hit/miss
	// counts for the commit.
	Work driver.WorkCounts
}

// NamedPhaseStat pairs a commit phase name with its Stat distribution.
type NamedPhaseStat struct {
	Name string
	Stat Stat
}

// PhaseStats holds the Stat distribution of each commit phase over the
// retained commits.
type PhaseStats struct {
	Apply      Stat
	Components Stat
	Flush      Stat
	Layout     Stat
	Cull       Stat
	Lists      Stat
	Text       Stat
	Commands   Stat
	Mount      Stat
}

// Named returns the phase distributions with their names in commit order.
func (p PhaseStats) Named() [9]NamedPhaseStat {
	return [9]NamedPhaseStat{
		{Name: "apply", Stat: p.Apply},
		{Name: "components", Stat: p.Components},
		{Name: "flush", Stat: p.Flush},
		{Name: "layout", Stat: p.Layout},
		{Name: "cull", Stat: p.Cull},
		{Name: "lists", Stat: p.Lists},
		{Name: "text", Stat: p.Text},
		{Name: "commands", Stat: p.Commands},
		{Name: "mount", Stat: p.Mount},
	}
}

func phaseStatsOfRing(commits *perfRing[commit]) PhaseStats {
	n := commits.len()
	if n == 0 {
		return PhaseStats{}
	}
	var buf [perfCapacity]time.Duration
	s := buf[:n]
	var out PhaseStats
	for i := range n {
		s[i] = commits.at(i).timing.Phases.Apply
	}
	out.Apply = statOfInPlace(s)
	for i := range n {
		s[i] = commits.at(i).timing.Phases.Components
	}
	out.Components = statOfInPlace(s)
	for i := range n {
		s[i] = commits.at(i).timing.Phases.Flush
	}
	out.Flush = statOfInPlace(s)
	for i := range n {
		s[i] = commits.at(i).timing.Phases.Layout
	}
	out.Layout = statOfInPlace(s)
	for i := range n {
		s[i] = commits.at(i).timing.Phases.Cull
	}
	out.Cull = statOfInPlace(s)
	for i := range n {
		s[i] = commits.at(i).timing.Phases.Lists
	}
	out.Lists = statOfInPlace(s)
	for i := range n {
		s[i] = commits.at(i).timing.Phases.Text
	}
	out.Text = statOfInPlace(s)
	for i := range n {
		s[i] = commits.at(i).timing.Phases.Commands
	}
	out.Commands = statOfInPlace(s)
	for i := range n {
		s[i] = commits.at(i).timing.Phases.Mount
	}
	out.Mount = statOfInPlace(s)
	return out
}

// Stat is the mean, median, 95th percentile, 99th percentile and maximum of a
// set of durations.
type Stat struct {
	Mean time.Duration
	P50  time.Duration
	P95  time.Duration
	P99  time.Duration
	Max  time.Duration
}

// GCStats summarizes Go garbage collection pauses and cycle frequency.
type GCStats struct {
	// CyclesPerSec is GC cycles completed per second since the previous
	// snapshot (or monitor start on the first snapshot).
	CyclesPerSec float32
	// Pause summarizes recent GC stop-the-world pauses recorded since the
	// monitor started.
	Pause Stat
}

// statOf returns the statistics of samples without mutating samples.
func statOf(samples []time.Duration) Stat {
	if len(samples) == 0 {
		return Stat{}
	}
	var stackBuf [perfCapacity]time.Duration
	var sorted []time.Duration
	if len(samples) <= len(stackBuf) {
		sorted = stackBuf[:len(samples)]
		copy(sorted, samples)
	} else {
		sorted = append([]time.Duration(nil), samples...)
	}
	return statOfInPlace(sorted)
}

// statOfInPlace sorts samples in place and returns its statistics without allocating.
func statOfInPlace(sorted []time.Duration) Stat {
	n := len(sorted)
	if n == 0 {
		return Stat{}
	}
	first := sorted[0]
	if n == 1 {
		return Stat{Mean: first, P50: first, P95: first, P99: first, Max: first}
	}
	sum := first
	prev := first
	isSorted := true
	allEqual := true
	for i := 1; i < n; i++ {
		d := sorted[i]
		sum += d
		if d < prev {
			isSorted = false
		}
		if d != first {
			allEqual = false
		}
		prev = d
	}
	if allEqual {
		return Stat{Mean: first, P50: first, P95: first, P99: first, Max: first}
	}
	if !isSorted {
		slices.Sort(sorted)
	}
	at := func(q float64) int {
		i := max(int(math.Ceil(float64(n)*q))-1, 0)
		if i >= n {
			i = n - 1
		}
		return i
	}
	return Stat{
		Mean: sum / time.Duration(n),
		P50:  sorted[at(0.5)],
		P95:  sorted[at(0.95)],
		P99:  sorted[at(0.99)],
		Max:  sorted[n-1],
	}
}

func statOfDurationRing(r *perfRing[time.Duration]) Stat {
	n := r.len()
	if n == 0 {
		return Stat{}
	}
	var buf [perfCapacity]time.Duration
	s := buf[:n]
	for i := range n {
		s[i] = *r.at(i)
	}
	return statOfInPlace(s)
}

// ProcessSample is the process' resource use.
type ProcessSample struct {
	// CPU is CPU time over wall time since the previous sample, in percent
	// of one core (as top and Activity Monitor show it: 150 is one and a
	// half cores busy).
	CPU *float32
	// Memory is the memory the process owns, in bytes: the physical
	// footprint on Apple platforms (Activity Monitor's Memory column), the
	// resident set elsewhere.
	Memory *uint64
	// GPU is GPU time over wall time, in percent, where the platform tells
	// it per process (macOS).
	GPU *float32
}

// PerfSnapshot is what a PerfMonitor read, as of one moment.
type PerfSnapshot struct {
	// FPS is frames shown per second over the last second: display
	// refreshes in which the surface changed. Low while the app is idle,
	// which is not slowness.
	FPS float32
	// MaxFPS is what the main thread could keep up with: one over the mean
	// frame cost, capped at the display's rate when it is known.
	MaxFPS float32
	// RefreshRate is the rate the display link asks for (Hz), once it ran.
	RefreshRate *float32
	// TickInterval is the gaps between refreshes as they were delivered,
	// over the last capacity: a mean above one period means refreshes came
	// late or were skipped (a main thread busy when they were due).
	TickInterval Stat
	// FrameInterval is the gaps between shown frames over the last
	// capacity (long while the app is idle, one period while it animates
	// smoothly).
	FrameInterval Stat
	// FrameIntervalJitter is the absolute deviation |interval - period|
	// of each shown-frame interval from the display's nominal refresh
	// period, matching perfcheck's jitter_p95 definition.
	FrameIntervalJitter Stat
	// Frame is main-thread time per shown frame (applying batches,
	// animations, input), over the last capacity frames.
	Frame Stat
	// Dropped is the share of those frames that took longer than one
	// refresh, in 0..=1.
	Dropped float32
	// Commits is commits per second over the last second.
	Commits float32
	// App is the app's code per commit.
	App Stat
	// Core is the core's work per commit.
	Core Stat
	// Phases splits Core by commit phase over the retained commits.
	Phases PhaseStats
	// Work sums the core's work and cache hits over the retained commits.
	Work driver.WorkCounts
	// TextRoundTrip is the cost of a request to the native text engine, where measured.
	TextRoundTrip *Stat
	// Items is the mean mount items per commit.
	Items float32
	// Latency is how long batches waited between the engine handing them
	// over and the main thread applying them.
	Latency Stat
	// EngineBusy is the engine goroutine's busy time over the last second,
	// in percent.
	EngineBusy float32
	// Passes is the engine's wake-ups per second over the last second: one
	// a frame for an app that only changes in its frames.
	Passes float32
	// Frames are the main-thread costs of the retained frames, oldest
	// first (for a trace).
	Frames []time.Duration
	// Process is the process' resource use, as last given to SetProcess.
	Process ProcessSample
	// GC is Go garbage collection pause distribution and cycle rate.
	GC GCStats
	// Phase is the monotonic phase ID incremented on each Mark boundary
	// (0 before any Mark).
	Phase uint64
	// Mark is the active mark name when this snapshot was taken ("" when unmarked).
	Mark string
}

// frame is one shown frame: when it was closed and what it cost.
type frame struct {
	at   time.Time
	cost time.Duration
}

// commit is one commit: when it finished and what it cost.
type commit struct {
	at     time.Time
	timing CommitTiming
}

// busy is one engine wake-up: when it ended and how long it was busy.
type busy struct {
	at time.Time
	d  time.Duration
}

// PerfMonitor collects a surface's frame and commit timings. It is shared by
// its engine goroutine and its main thread, and safe for both.
type PerfMonitor struct {
	mu    sync.Mutex
	inner perfInner
}

// perfRing is a fixed-capacity FIFO ring buffer holding up to perfCapacity samples.
type perfRing[T any] struct {
	buf   [perfCapacity]T
	head  int
	count int
}

func (r *perfRing[T]) push(value T) {
	if r.count < perfCapacity {
		idx := r.head + r.count
		if idx >= perfCapacity {
			idx -= perfCapacity
		}
		r.buf[idx] = value
		r.count++
		return
	}
	r.buf[r.head] = value
	r.head++
	if r.head == perfCapacity {
		r.head = 0
	}
}

func (r *perfRing[T]) len() int { return r.count }

func (r *perfRing[T]) reset() {
	r.head = 0
	r.count = 0
}

func (r *perfRing[T]) at(i int) *T {
	idx := r.head + i
	if idx >= perfCapacity {
		idx -= perfCapacity
	}
	return &r.buf[idx]
}

type perfInner struct {
	// Main-thread work since the last refresh, and whether it changed
	// anything.
	pending time.Duration
	dirty   bool
	// Shown frames: when, and their main-thread cost.
	frames        perfRing[frame]
	frameWarmup   int
	refresh       float32
	refreshPeriod time.Duration
	hasRefresh    bool
	// The previous refresh, and the gaps between refreshes as they were
	// delivered (a late or skipped one shows as a long gap).
	lastVsync time.Time
	ticks     perfRing[time.Duration]
	commits   perfRing[commit]
	// Commits not counted after the monitor is installed.
	commitWarmup int
	latencies    perfRing[time.Duration]
	text         perfRing[time.Duration]
	// Engine wake-ups: when they ended, and how long they were busy.
	busy     []busy
	busyHead int
	process  ProcessSample
	// GC sampling state, read on Snapshot (never on the per-frame hot path).
	gcStartedAt time.Time
	gcLastAt    time.Time
	gcLastNum   int64
	gcPhaseNum  int64
	gcBuf       debug.GCStats
	gcPauses    []time.Duration
	// Phase isolation state, incremented and partitioned on Mark.
	phase         uint64
	mark          string
	sampleSeq     uint64
	lastLoggedSeq uint64
}

// NewPerfMonitor returns an empty monitor.
func NewPerfMonitor() *PerfMonitor {
	now := time.Now()
	var initGC debug.GCStats
	debug.ReadGCStats(&initGC)
	return &PerfMonitor{inner: perfInner{
		frameWarmup:  perfWarmup,
		commitWarmup: perfWarmup,
		gcStartedAt:  now,
		gcLastAt:     now,
		gcLastNum:    initGC.NumGC,
		gcPhaseNum:   initGC.NumGC,
		gcBuf: debug.GCStats{
			Pause:    make([]time.Duration, 0, perfCapacity),
			PauseEnd: make([]time.Time, 0, perfCapacity),
		},
		gcPauses: make([]time.Duration, 0, perfCapacity),
	}}
}

func (inner *perfInner) sampleGC(now time.Time) GCStats {
	if cap(inner.gcBuf.Pause) == 0 {
		inner.gcBuf.Pause = make([]time.Duration, 0, perfCapacity)
		inner.gcBuf.PauseEnd = make([]time.Time, 0, perfCapacity)
	}
	inner.gcBuf.Pause = inner.gcBuf.Pause[:cap(inner.gcBuf.Pause)]
	inner.gcBuf.PauseEnd = inner.gcBuf.PauseEnd[:cap(inner.gcBuf.PauseEnd)]
	debug.ReadGCStats(&inner.gcBuf)

	if inner.gcStartedAt.IsZero() {
		inner.gcStartedAt = now
		inner.gcLastAt = now
		inner.gcLastNum = inner.gcBuf.NumGC
		inner.gcPhaseNum = inner.gcBuf.NumGC
		return GCStats{}
	}

	var cyclesPerSec float32
	if dt := now.Sub(inner.gcLastAt); dt > 0 {
		if delta := inner.gcBuf.NumGC - inner.gcLastNum; delta > 0 {
			window := max(dt, perfRateWindow)
			cyclesPerSec = float32(float64(delta) / window.Seconds())
		}
		inner.gcLastAt = now
		inner.gcLastNum = inner.gcBuf.NumGC
	}

	inner.gcPauses = inner.gcPauses[:0]
	if inner.gcBuf.NumGC > inner.gcPhaseNum {
		n := min(len(inner.gcBuf.Pause), len(inner.gcBuf.PauseEnd))
		for i := range n {
			if !inner.gcBuf.PauseEnd[i].IsZero() && !inner.gcBuf.PauseEnd[i].Before(inner.gcStartedAt) {
				inner.gcPauses = append(inner.gcPauses, inner.gcBuf.Pause[i])
			}
		}
	}
	return GCStats{
		CyclesPerSec: cyclesPerSec,
		Pause:        statOf(inner.gcPauses),
	}
}

// RecordWork records main-thread work on the surface: cost was spent, and
// dirty reports whether it changed what the screen shows (a batch was
// applied, an animation stepped, a scroll view moved).
func (m *PerfMonitor) RecordWork(cost time.Duration, dirty bool) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.inner.pending += cost
	m.inner.dirty = m.inner.dirty || dirty
}

// Vsync records that the display refreshed at at, interval after the previous
// refresh (the display link's period). It closes the frame the work since the
// previous refresh belongs to.
func (m *PerfMonitor) Vsync(at time.Time, interval time.Duration) {
	m.mu.Lock()
	defer m.mu.Unlock()
	inner := &m.inner
	if interval > 0 {
		rate := float32(1 / interval.Seconds())
		// Smoothed: a link's period is exact, a measured one jitters.
		if inner.hasRefresh && abs32(inner.refresh-rate) < inner.refresh*0.1 {
			inner.refresh += (rate - inner.refresh) * 0.1
			inner.refreshPeriod += (interval - inner.refreshPeriod) / 10
		} else {
			inner.refresh = rate
			inner.refreshPeriod = interval
		}
		inner.hasRefresh = true
	}
	if !inner.lastVsync.IsZero() {
		gap := at.Sub(inner.lastVsync)
		// A pause (nothing wanted frames, the link stopped) is not a late
		// refresh.
		if gap < 100*time.Millisecond {
			inner.ticks.push(gap)
		}
	}
	inner.lastVsync = at
	cost := inner.pending
	inner.pending = 0
	dirty := inner.dirty
	inner.dirty = false
	if !dirty {
		return
	}
	if inner.frameWarmup > 0 {
		inner.frameWarmup--
		return
	}
	inner.frames.push(frame{at: at, cost: cost})
	inner.sampleSeq++
}

func abs32(v float32) float32 {
	if v < 0 {
		return -v
	}
	return v
}

// RecordLatency records that a batch was applied latency after the engine
// handed it over.
func (m *PerfMonitor) RecordLatency(latency time.Duration) {
	m.mu.Lock()
	defer m.mu.Unlock()
	// The first batches wait for the cold first frames.
	if m.inner.frameWarmup == 0 {
		m.inner.latencies.push(latency)
		m.inner.sampleSeq++
	}
}

// RecordTextRoundTrip measures a request to a text engine across a process boundary.
func (m *PerfMonitor) RecordTextRoundTrip(cost time.Duration) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.inner.text.push(cost)
	m.inner.sampleSeq++
}

// RecordCommit records an engine wake-up that committed.
func (m *PerfMonitor) RecordCommit(timing CommitTiming) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.inner.commitWarmup > 0 {
		m.inner.commitWarmup--
		return
	}
	m.inner.commits.push(commit{at: time.Now(), timing: timing})
	m.inner.sampleSeq++
}

// RecordBusy records that an engine wake-up was busy for d.
func (m *PerfMonitor) RecordBusy(d time.Duration) {
	now := time.Now()
	m.mu.Lock()
	defer m.mu.Unlock()
	inner := &m.inner
	inner.busy = append(inner.busy, busy{at: now, d: d})
	for inner.busyHead < len(inner.busy) && now.Sub(inner.busy[inner.busyHead].at) > perfRateWindow {
		inner.busyHead++
	}
	if inner.busyHead == len(inner.busy) {
		inner.busy = inner.busy[:0]
		inner.busyHead = 0
	} else if inner.busyHead >= 64 && inner.busyHead*2 >= len(inner.busy) {
		n := copy(inner.busy, inner.busy[inner.busyHead:])
		inner.busy = inner.busy[:n]
		inner.busyHead = 0
	}
	inner.sampleSeq++
}

// SetProcess stores the process' latest resource use, shown with the next
// snapshots.
func (m *PerfMonitor) SetProcess(sample ProcessSample) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.inner.process = sample
}

func normalizeMark(name string) string {
	trimmed := strings.TrimSpace(name)
	if trimmed == "-" {
		return ""
	}
	return trimmed
}

func (inner *perfInner) hasSamplesLocked() bool {
	return inner.frames.len() > 0 || inner.commits.len() > 0 || inner.busyHead < len(inner.busy) || inner.latencies.len() > 0 || inner.text.len() > 0
}

func (inner *perfInner) markLocked(name string) {
	inner.phase++
	inner.mark = normalizeMark(name)
	inner.pending = 0
	inner.dirty = false
	inner.frames.reset()
	inner.frameWarmup = 0
	inner.lastVsync = time.Time{}
	inner.ticks.reset()
	inner.commits.reset()
	inner.commitWarmup = 0
	inner.latencies.reset()
	inner.text.reset()
	inner.busy = inner.busy[:0]
	inner.busyHead = 0
	var curGC debug.GCStats
	debug.ReadGCStats(&curGC)
	gcNow := time.Now()
	inner.gcStartedAt = gcNow
	inner.gcLastAt = gcNow
	inner.gcLastNum = curGC.NumGC
	inner.gcPhaseNum = curGC.NumGC
	inner.gcPauses = inner.gcPauses[:0]
	inner.lastLoggedSeq = inner.sampleSeq
}

// Mark starts a new performance phase named by name ("-" ends the active
// mark). It increments the phase ID and clears rolling frame, tick, commit,
// latency, text, busy and GC windows so subsequent snapshots contain only
// samples collected after the boundary while keeping the known display
// refresh rate and preserving legitimate slow frames immediately after the
// mark.
func (m *PerfMonitor) Mark(name string) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.inner.markLocked(name)
}

// markAndFlush atomically snapshots any unlogged samples of an active marked
// phase, then advances to the new phase and clears rolling windows.
func (m *PerfMonitor) markAndFlush(name string) (PerfSnapshot, bool) {
	now := time.Now()
	m.mu.Lock()
	defer m.mu.Unlock()
	var snap PerfSnapshot
	flushed := false
	if m.inner.mark != "" && m.inner.sampleSeq != m.inner.lastLoggedSeq && m.inner.hasSamplesLocked() {
		snap = m.inner.snapshotLocked(now)
		flushed = true
	}
	m.inner.markLocked(name)
	return snap, flushed
}

// flushMarked snapshots any unlogged samples of an active marked phase on shutdown.
func (m *PerfMonitor) flushMarked() (PerfSnapshot, bool) {
	now := time.Now()
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.inner.mark == "" || m.inner.sampleSeq == m.inner.lastLoggedSeq || !m.inner.hasSamplesLocked() {
		return PerfSnapshot{}, false
	}
	snap := m.inner.snapshotLocked(now)
	m.inner.lastLoggedSeq = m.inner.sampleSeq
	return snap, true
}

// snapshotForLog returns a snapshot and marks the current samples as logged.
func (m *PerfMonitor) snapshotForLog() PerfSnapshot {
	now := time.Now()
	m.mu.Lock()
	defer m.mu.Unlock()
	snap := m.inner.snapshotLocked(now)
	m.inner.lastLoggedSeq = m.inner.sampleSeq
	return snap
}

// Snapshot returns the readings as of now.
func (m *PerfMonitor) Snapshot() PerfSnapshot {
	return m.snapshotAt(time.Now())
}

// snapshotAt returns the readings as of now (used by Snapshot and deterministic tests).
func (m *PerfMonitor) snapshotAt(now time.Time) PerfSnapshot {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.inner.snapshotLocked(now)
}

func (inner *perfInner) snapshotLocked(now time.Time) PerfSnapshot {
	recent := func(at time.Time) bool {
		return now.Sub(at) <= perfRateWindow
	}
	// n frames span n - 1 intervals up to the last one. While frames keep
	// coming, the partial interval since the last frame is excluded so a steady
	// rate does not flicker downward late in a refresh. Once two refreshes pass
	// without a frame, the span runs to now so an idle app drops instead of
	// holding its last burst.
	nFrames := inner.frames.len()
	var firstShown, lastShown time.Time
	shownCount := 0
	budget := time.Second / 60
	if inner.hasRefresh && inner.refresh > 0 {
		budget = time.Duration(float64(time.Second) / float64(inner.refresh))
	}
	var scratch [perfCapacity]time.Duration
	frames := make([]time.Duration, nFrames)
	over := 0
	for i := range nFrames {
		f := inner.frames.at(i)
		if recent(f.at) {
			if shownCount == 0 {
				firstShown = f.at
			}
			lastShown = f.at
			shownCount++
		}
		scratch[i] = f.cost
		frames[i] = f.cost
		if f.cost > budget {
			over++
		}
	}
	refreshPeriod := time.Second / 60
	if inner.hasRefresh && inner.refreshPeriod > 0 {
		refreshPeriod = inner.refreshPeriod
	} else if inner.hasRefresh && inner.refresh > 0 {
		refreshPeriod = time.Duration(float64(time.Second) / float64(inner.refresh))
	}
	var fps float32
	if shownCount >= 2 && lastShown.After(firstShown) {
		end := lastShown
		if now.Sub(lastShown) > 2*refreshPeriod {
			end = now
		}
		if span := end.Sub(firstShown); span > 0 {
			fps = float32(shownCount-1) / float32(span.Seconds())
		}
	}
	frameStat := statOfInPlace(scratch[:nFrames])
	var dropped float32
	if nFrames > 0 {
		dropped = float32(over) / float32(nFrames)
	}
	var maxFPS float32
	if frameStat.Mean > 0 {
		maxFPS = float32(1 / frameStat.Mean.Seconds())
		if inner.hasRefresh {
			maxFPS = min(maxFPS, inner.refresh)
		}
	}
	nCommits := inner.commits.len()
	commits := 0
	totalItems := 0
	var workSum driver.WorkCounts
	var appBuf, coreBuf [perfCapacity]time.Duration
	for i := range nCommits {
		c := inner.commits.at(i)
		if recent(c.at) {
			commits++
		}
		totalItems += c.timing.Items
		appBuf[i] = c.timing.App
		coreBuf[i] = c.timing.Core
		workSum = workSum.Add(c.timing.Work)
	}
	var items float32
	if nCommits > 0 {
		items = float32(totalItems) / float32(nCommits)
	}
	appStat := statOfInPlace(appBuf[:nCommits])
	coreStat := statOfInPlace(coreBuf[:nCommits])
	phaseStats := phaseStatsOfRing(&inner.commits)
	var intervalStat, jitterStat Stat
	if nFrames > 1 {
		nIv := nFrames - 1
		var jitterBuf [perfCapacity]time.Duration
		prevAt := inner.frames.at(0).at
		for i := 1; i < nFrames; i++ {
			curAt := inner.frames.at(i).at
			iv := curAt.Sub(prevAt)
			prevAt = curAt
			scratch[i-1] = iv
			d := iv - budget
			if d < 0 {
				d = -d
			}
			jitterBuf[i-1] = d
		}
		intervalStat = statOfInPlace(scratch[:nIv])
		jitterStat = statOfInPlace(jitterBuf[:nIv])
	}
	var busyTime time.Duration
	passes := 0
	for _, b := range inner.busy[inner.busyHead:] {
		if recent(b.at) {
			busyTime += b.d
			passes++
		}
	}
	var refresh *float32
	if inner.hasRefresh {
		rate := inner.refresh
		refresh = &rate
	}
	var text *Stat
	if inner.text.len() > 0 {
		stat := statOfDurationRing(&inner.text)
		text = &stat
	}
	process := inner.process
	gcStats := inner.sampleGC(now)
	return PerfSnapshot{
		FPS:                 fps,
		MaxFPS:              maxFPS,
		RefreshRate:         refresh,
		TickInterval:        statOfDurationRing(&inner.ticks),
		FrameInterval:       intervalStat,
		FrameIntervalJitter: jitterStat,
		Frame:               frameStat,
		Dropped:             dropped,
		Commits:             float32(commits),
		App:                 appStat,
		Core:                coreStat,
		Phases:              phaseStats,
		Work:                workSum,
		TextRoundTrip:       text,
		Items:               items,
		Latency:             statOfDurationRing(&inner.latencies),
		EngineBusy:          float32(busyTime) / float32(perfRateWindow) * 100,
		Passes:              float32(passes),
		Frames:              frames,
		Process:             process,
		GC:                  gcStats,
		Phase:               inner.phase,
		Mark:                inner.mark,
	}
}

// Readings formats a snapshot as the performance monitor's panel shows it:
// milliseconds as mean and 95th percentile, CPU and GPU as percent of one
// core, memory in megabytes.
func (s PerfSnapshot) Readings() string {
	rate := "-"
	if s.RefreshRate != nil {
		rate = fmt.Sprintf("%.0f Hz", *s.RefreshRate)
	}
	percent := func(v *float32) string {
		if v == nil {
			return "-"
		}
		return fmt.Sprintf("%.0f%%", *v)
	}
	memory := "-"
	if s.Process.Memory != nil {
		memory = fmt.Sprintf("%.0f MB", float64(*s.Process.Memory)/1e6)
	}
	line := fmt.Sprintf("%4.0f FPS   max %.0f · %s\n"+
		"TICK %s  gap %.1f\n"+
		"MAIN %s  drop %.0f%%\n"+
		"APP  %s  %.0f/s\n"+
		"CORE %s  %.0f items\n"+
		"HOP  %s  eng %.0f%%\n"+
		"CPU %s  GPU %s  MEM %s",
		s.FPS, s.MaxFPS, rate,
		statText(s.TickInterval), milliseconds(s.FrameInterval.P95),
		statText(s.Frame), s.Dropped*100,
		statText(s.App), s.Commits,
		statText(s.Core), s.Items,
		statText(s.Latency), s.EngineBusy,
		percent(s.Process.CPU), percent(s.Process.GPU), memory)
	if s.TextRoundTrip != nil {
		line += "\nTEXT " + statText(*s.TextRoundTrip)
	}
	return line
}

func statText(s Stat) string {
	return fmt.Sprintf("%6.2f  p95 %6.2f", milliseconds(s.Mean), milliseconds(s.P95))
}

func milliseconds(d time.Duration) float64 {
	return float64(d) / float64(time.Millisecond)
}

// String is the snapshot as one line, as nsgo test -fps logs it.
func (s PerfSnapshot) String() string {
	ms := func(d time.Duration) string { return fmt.Sprintf("%.2fms", float64(d.Microseconds())/1000) }
	line := fmt.Sprintf("fps %.0f (max %.0f) frame %s p50 %s p95 %s p99 %s max %s interval p50 %s p95 %s p99 %s jitter p95 %s dropped %.0f%% commits %.0f/s app %s core %s items %.0f latency %s p95 %s engine %.0f%% passes %.0f/s gc %.2f/s pause p95 %s p99 %s",
		s.FPS, s.MaxFPS,
		ms(s.Frame.Mean), ms(s.Frame.P50), ms(s.Frame.P95), ms(s.Frame.P99), ms(s.Frame.Max),
		ms(s.FrameInterval.P50), ms(s.FrameInterval.P95), ms(s.FrameInterval.P99), ms(s.FrameIntervalJitter.P95),
		s.Dropped*100, s.Commits, ms(s.App.Mean), ms(s.Core.Mean),
		s.Items, ms(s.Latency.Mean), ms(s.Latency.P95), s.EngineBusy, s.Passes,
		s.GC.CyclesPerSec, ms(s.GC.Pause.P95), ms(s.GC.Pause.P99))
	if s.TextRoundTrip != nil {
		line += fmt.Sprintf(" text round trip %s p95 %s", ms(s.TextRoundTrip.Mean), ms(s.TextRoundTrip.P95))
	}
	if phasesLine := formatPhaseStats(s.Phases); phasesLine != "" {
		line += " phases " + phasesLine
	}
	if workLine := s.Work.FormatLine(); workLine != "" {
		line += " work " + workLine
	}
	if c := s.Process.CPU; c != nil {
		line += fmt.Sprintf(" cpu %.0f%%", *c)
	}
	if g := s.Process.GPU; g != nil {
		line += fmt.Sprintf(" gpu %.0f%%", *g)
	}
	if m := s.Process.Memory; m != nil {
		line += fmt.Sprintf(" memory %.1fMB", float64(*m)/(1<<20))
	}
	if s.Phase > 0 {
		line += fmt.Sprintf(" phase %d", s.Phase)
	}
	return line
}

func formatPhaseStats(p PhaseStats) string {
	var parts []string
	for _, item := range p.Named() {
		if item.Stat.Mean == 0 && item.Stat.P95 == 0 {
			continue
		}
		parts = append(parts, fmt.Sprintf("%s %.2fms", item.Name, float64(item.Stat.Mean.Microseconds())/1000))
	}
	return strings.Join(parts, " ")
}
