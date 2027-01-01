package engine

import (
	"strconv"
	"testing"
	"time"

	"github.com/nsgo-dev/nsgo/internal/driver"
)

var (
	benchPerfSnapSink PerfSnapshot
	benchPerfBarsSink []PerfBar
	benchBytesSink    []byte
	benchInt64Sink    int64
	benchLaunchSink   Launch
)

func filledPerfMonitor() (*PerfMonitor, time.Time) {
	m := NewPerfMonitor()
	base := time.Now().Add(-2 * time.Second)
	for i := range perfWarmup + perfCapacity {
		at := base.Add(time.Duration(i) * 16 * time.Millisecond)
		m.RecordWork(3*time.Millisecond+time.Duration(i%7)*200*time.Microsecond, true)
		m.Vsync(at, 16*time.Millisecond)
		m.RecordLatency(500 * time.Microsecond)
		m.RecordCommit(CommitTiming{
			App:   400 * time.Microsecond,
			Core:  1200 * time.Microsecond,
			Items: 42,
			Phases: driver.CommitPhases{
				Apply:      100 * time.Microsecond,
				Components: 200 * time.Microsecond,
				Flush:      50 * time.Microsecond,
				Layout:     350 * time.Microsecond,
				Cull:       40 * time.Microsecond,
				Lists:      80 * time.Microsecond,
				Text:       180 * time.Microsecond,
				Commands:   120 * time.Microsecond,
				Mount:      80 * time.Microsecond,
			},
		})
	}
	return m, base.Add(time.Duration(perfWarmup+perfCapacity) * 16 * time.Millisecond)
}

func BenchmarkPerfRecordCommit(b *testing.B) {
	m, _ := filledPerfMonitor()
	timing := CommitTiming{
		App:   500 * time.Microsecond,
		Core:  1500 * time.Microsecond,
		Items: 30,
	}
	b.ReportAllocs()
	for b.Loop() {
		m.RecordCommit(timing)
	}
}

func BenchmarkPerfRecordBusy(b *testing.B) {
	m := NewPerfMonitor()
	b.ReportAllocs()
	for b.Loop() {
		m.RecordBusy(2 * time.Millisecond)
	}
}

func BenchmarkPerfSnapshot(b *testing.B) {
	m, now := filledPerfMonitor()
	b.ReportAllocs()
	var sink PerfSnapshot
	for b.Loop() {
		sink = m.snapshotAt(now)
	}
	benchPerfSnapSink = sink
}

func BenchmarkPerfTrace(b *testing.B) {
	m, now := filledPerfMonitor()
	snap := m.snapshotAt(now)
	b.ReportAllocs()
	var sink []PerfBar
	for b.Loop() {
		sink = PerfTrace(snap, PerfWidth-2*PerfPadding, PerfGraphHeight)
	}
	benchPerfBarsSink = sink
}

func BenchmarkStorageEncodeStringMap(b *testing.B) {
	entries := make(map[string]string, 200)
	for i := range 200 {
		entries["settings.section."+strconv.Itoa(i)] = "value-payload-for-entry-" + strconv.Itoa(i)
	}
	b.ReportAllocs()
	var sink []byte
	for b.Loop() {
		sink = encodeStringMap(entries)
	}
	benchBytesSink = sink
}

func BenchmarkStorageReplayLog(b *testing.B) {
	var log []byte
	for i := range 200 {
		log = appendChange(log, driver.StorageChange{
			Op:    driver.StorageSet,
			Key:   "k." + strconv.Itoa(i%50),
			Value: "some-value-" + strconv.Itoa(i),
		})
	}
	entries := make(map[string]string, 64)
	b.ReportAllocs()
	var sink int64
	for b.Loop() {
		clear(entries)
		sink, _ = replayLog(entries, log)
	}
	benchInt64Sink = sink
}

func BenchmarkLaunchJSONRoundTrip(b *testing.B) {
	in := Launch{
		Files: []string{"/Users/example/Documents/project/main.go", "/Users/example/Documents/project/readme.md"},
		Links: []string{"myapp://open/workspace/42?tab=overview"},
		Data:  []byte("launch-payload-bytes-for-handoff"),
		Token: "xdg-activation-token-1234567890",
	}
	b.ReportAllocs()
	var sink Launch
	for b.Loop() {
		raw := MarshalLaunchJSON(in, "open-recent")
		l, _, err := UnmarshalLaunchJSON(raw)
		if err != nil {
			b.Fatal(err)
		}
		sink = l
	}
	benchLaunchSink = sink
}
