package main

import (
	"bytes"
	"encoding/json"
	"math"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/nsgo-dev/nsgo/internal/engine"
)

func TestRepositoryPerfBudgets(t *testing.T) {
	root := filepath.Join("..", "..")
	m, err := readBudgets(root, defaultBudgetsPath)
	if err != nil {
		t.Fatalf("committed %s is invalid: %v", defaultBudgetsPath, err)
	}
	for _, wantProfile := range []string{
		"linux-gtk-60hz",
		"windows-dwm-60hz",
		"windows-dwm-high-hz",
		"android-emulator-60hz",
		"android-device-60hz",
		"android-device-120hz",
	} {
		if _, ok := m.Profiles[wantProfile]; !ok {
			t.Errorf("missing required profile %q in %s", wantProfile, defaultBudgetsPath)
		}
	}
	for _, wantWorkload := range []string{
		"datatable-tick",
		"datatable-scroll",
		"stack-slides",
		"list-variable-fling",
		"animations",
	} {
		if _, ok := m.Workloads[wantWorkload]; !ok {
			t.Errorf("missing required workload %q in %s", wantWorkload, defaultBudgetsPath)
		}
	}
	// Ensure Android 60 Hz and 120 Hz real-device profiles both budget variable-height list flings (#3822).
	for _, prof := range []string{"android-device-60hz", "android-device-120hz"} {
		if _, ok := m.FindBudget(prof, "list-variable-fling"); !ok {
			t.Errorf("missing list-variable-fling budget for %s", prof)
		}
	}
}

func TestValidateBudgetsRejectsInvalidManifests(t *testing.T) {
	validData, err := os.ReadFile(filepath.Join("..", "..", defaultBudgetsPath))
	if err != nil {
		t.Fatal(err)
	}
	valid := string(validData)

	cases := []struct {
		name    string
		mutate  func(string) string
		wantErr string
	}{
		{
			name:    "unsupported version",
			mutate:  func(s string) string { return strings.Replace(s, "version: 1", "version: 2", 1) },
			wantErr: "version 2",
		},
		{
			name:    "unknown field",
			mutate:  func(s string) string { return s + "\nextra_field: true\n" },
			wantErr: "extra_field",
		},
		{
			name: "non-monotonic frame time percentiles",
			mutate: func(s string) string {
				return strings.Replace(s, "frame_time_ms: { p50: 4.5, p95: 8.5, p99: 14.0 }",
					"frame_time_ms: { p50: 9.0, p95: 8.5, p99: 14.0 }", 1)
			},
			wantErr: "p50 (9.00) > p95 (8.50)",
		},
		{
			name: "frame interval below nominal refresh period",
			mutate: func(s string) string {
				return strings.Replace(s, "frame_interval_ms: { p50: 17.5, p95: 19.0, p99: 22.0, jitter_p95: 2.5 }",
					"frame_interval_ms: { p50: 10.0, p95: 19.0, p99: 22.0, jitter_p95: 2.5 }", 1)
			},
			wantErr: "below nominal refresh period",
		},
		{
			name: "dropped frames over 100%",
			mutate: func(s string) string {
				return strings.Replace(s, "dropped_frames_pct: 1.0", "dropped_frames_pct: 120.0", 1)
			},
			wantErr: "in [0, 100]",
		},
		{
			name: "invalid baseline status",
			mutate: func(s string) string {
				return strings.Replace(s, "baseline_status: pending_hardware_capture", "baseline_status: guessed", 1)
			},
			wantErr: "baseline_status",
		},
		{
			name: "missing android 120hz real device",
			mutate: func(s string) string {
				return strings.Replace(s, "refresh_hz: 120", "refresh_hz: 90", 1)
			},
			wantErr: "Android 60 Hz and 120 Hz",
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			mutated := tc.mutate(valid)
			if mutated == valid {
				t.Fatalf("mutation did not change manifest")
			}
			_, err := parseBudgets([]byte(mutated))
			if err == nil {
				t.Fatalf("expected validation error containing %q, got nil", tc.wantErr)
			}
			if !strings.Contains(err.Error(), tc.wantErr) {
				t.Errorf("error = %q, want substring %q", err.Error(), tc.wantErr)
			}
		})
	}
}

func TestPercentilesAnd60vs120HzIntervalMath(t *testing.T) {
	samples := make([]float64, 100)
	for i := range samples {
		samples[i] = float64(i + 1)
	}
	p := computePercentiles(samples)
	if *p.P50 != 50 || *p.P95 != 95 || *p.P99 != 99 || *p.Max != 100 {
		t.Fatalf("percentiles = %+v, want 50/95/99/100", p)
	}

	// 120 Hz nominal period is 8.333 ms. 95 smooth frames + 5 double-vsync (16.667 ms) stalls.
	intervals120 := make([]float64, 100)
	for i := range 95 {
		intervals120[i] = 8.333
	}
	for i := 95; i < 100; i++ {
		intervals120[i] = 16.667
	}
	iv := computeIntervalMetrics(intervals120, 120)
	if math.Abs(*iv.P50-8.333) > 0.01 {
		t.Errorf("120Hz p50 = %.3f, want ~8.333", *iv.P50)
	}
	if math.Abs(*iv.P99-16.667) > 0.01 {
		t.Errorf("120Hz p99 = %.3f, want ~16.667", *iv.P99)
	}
	if *iv.JitterP95 > 0.02 {
		t.Errorf("120Hz jitter_p95 = %.3f, want <= 0.02", *iv.JitterP95)
	}
	if math.Abs(*iv.JitterP99-8.333) > 0.02 {
		t.Errorf("120Hz jitter_p99 = %.3f, want ~8.333", *iv.JitterP99)
	}
}

func TestIngestNSGoFPSLog(t *testing.T) {
	logData := `
    perf mark list-variable-fling:fling-down
    perf fps 118 (max 120) frame 2.40ms p50 2.20ms p95 5.10ms p99 7.20ms max 8.10ms interval p50 8.35ms p95 9.10ms p99 16.40ms jitter p95 0.77ms dropped 1% commits 118/s app 0.40ms core 0.90ms items 54 latency 0.60ms p95 1.10ms engine 22% passes 118/s gc 1.00/s pause p95 0.60ms p99 1.10ms text round trip 0.30ms p95 0.80ms cpu 88% memory 142.5MB
    perf mark list-variable-fling:reversal
    perf fps 115 (max 120) frame 3.10ms p50 2.80ms p95 6.20ms p99 8.40ms max 9.20ms interval p50 8.40ms p95 9.40ms p99 16.60ms jitter p95 1.07ms dropped 2% commits 115/s app 0.50ms core 1.10ms items 72 latency 0.70ms p95 1.30ms engine 28% passes 115/s gc 1.50/s pause p95 0.80ms p99 1.50ms text round trip 0.40ms p95 0.90ms cpu 96% memory 148.0MB
    perf mark list-variable-fling:fling-up
    perf fps 119 (max 120) frame 2.30ms p50 2.10ms p95 4.80ms p99 6.80ms max 7.50ms interval p50 8.34ms p95 8.90ms p99 12.10ms jitter p95 0.57ms dropped 0% commits 119/s app 0.35ms core 0.85ms items 48 latency 0.55ms p95 1.00ms engine 20% passes 119/s gc 0.50/s pause p95 0.50ms p99 0.90ms text round trip 0.25ms p95 0.70ms cpu 84% memory 146.0MB
    perf mark -
    perf fps 10 (max 120) frame 50.00ms p50 50.00ms p95 50.00ms p99 50.00ms max 50.00ms dropped 90% commits 1/s app 1.00ms core 1.00ms items 1 latency 1.00ms engine 1% passes 1/s cpu 200% memory 999.0MB
`
	rep, err := ingestNSGoFPSLog([]byte(logData), "android-device-120hz", "list-variable-fling", "list-variable-fling", 120)
	if err != nil {
		t.Fatalf("ingestNSGoFPSLog: %v", err)
	}
	if rep.SampleCount != 3 {
		t.Fatalf("sample_count = %d, want 3 (unmarked tail must be ignored)", rep.SampleCount)
	}
	if !rep.WindowDerived {
		t.Errorf("expected WindowDerived=true for nsgo-fps report")
	}
	if len(rep.Phases) != 3 {
		t.Fatalf("phases = %d, want 3 (fling-down, reversal, fling-up)", len(rep.Phases))
	}
	// p50 is median across snapshots; p95/p99 are conservative worst-window max (#4005).
	if *rep.Metrics.FrameTimeMs.P50 != 2.2 || *rep.Metrics.FrameTimeMs.P95 != 6.2 || *rep.Metrics.FrameTimeMs.P99 != 8.4 {
		t.Errorf("frame time percentiles = %+v, want p50=2.2 p95=6.2 p99=8.4", rep.Metrics.FrameTimeMs)
	}
	if *rep.Metrics.FrameIntervalMs.P95 != 9.4 || *rep.Metrics.FrameIntervalMs.JitterP95 != 1.07 {
		t.Errorf("interval metrics = %+v, want p95=9.4 jitter_p95=1.07", rep.Metrics.FrameIntervalMs)
	}
	if rep.Metrics.JankPct != nil || rep.Metrics.StageTimeMs.NativeRender != nil || rep.Metrics.StageTimeMs.GoGC != nil {
		t.Errorf("proxy metrics must stay nil for nsgo-fps: jank=%v native=%v gogc=%v",
			rep.Metrics.JankPct, rep.Metrics.StageTimeMs.NativeRender, rep.Metrics.StageTimeMs.GoGC)
	}
	if *rep.Metrics.RSSMB != 148.0 {
		t.Errorf("rss_mb = %.1f, want peak 148.0", *rep.Metrics.RSSMB)
	}
	if *rep.Metrics.GC.PauseP95Ms != 0.8 || *rep.Metrics.GC.CyclesPerSec != 1.0 {
		t.Errorf("gc metrics = %+v, want pause_p95=0.8 cycles=1.0", rep.Metrics.GC)
	}
	if *rep.Metrics.StageTimeMs.IPC < 0.8 {
		t.Errorf("ipc stage should include batch latency + text round trip, got %v", *rep.Metrics.StageTimeMs.IPC)
	}
	if rev := rep.Phases["reversal"]; *rev.FrameTimeMs.P95 != 6.2 {
		t.Errorf("reversal phase p95 = %v, want 6.2", rev.FrameTimeMs.P95)
	}
}

func TestIngestAndroidGfxInfo60And120Hz(t *testing.T) {
	// Build a realistic Android API 33+ dumpsys gfxinfo framestats block with:
	// - 1 outlier row (Flags=1) that must be ignored
	// - 9 smooth frames (duration 5.0 ms, interval 8.333 ms at 120 Hz)
	// - 1 slow frame (duration 11.0 ms -> dropped at 120 Hz, NOT dropped at 60 Hz!)
	var b strings.Builder
	b.WriteString("Applications Graphics Acceleration Info:\n---PROFILEDATA---\n")
	b.WriteString("Flags,IntendedVsync,Vsync,OldestInputEvent,NewestInputEvent,HandleInputStart,AnimationStart,PerformTraversalsStart,DrawStart,SyncQueued,SyncStart,IssueDrawCommandsStart,SwapBuffers,FrameCompleted,DequeueBufferDuration,QueueBufferDuration,GpuCompleted,SwapBuffersCompleted,DisplayPresentTime,\n")
	// Outlier row (Flags=1)
	b.WriteString("1,1000000000,1000000000,999000000,999000000,1000100000,1000200000,1000300000,1000400000,1040000000,1040100000,1040200000,1045000000,1050000000,0,0,1055000000,1050000000,1060000000,\n")

	base := int64(2_000_000_000)
	step := int64(8_333_333) // 120 Hz
	for i := range 10 {
		intended := base + int64(i)*step
		oldestIn := intended - 2_000_000 // 2 ms before vsync
		handleIn := intended + 200_000
		syncQueued := intended + 3_000_000
		issueStart := intended + 3_200_000
		completed := intended + 4_500_000
		gpuDone := intended + 5_000_000
		present := intended + 8_333_333
		if i == 9 {
			// Slow frame: 11 ms total (exceeds 8.333 ms 120 Hz budget, within 16.667 ms 60 Hz budget)
			syncQueued = intended + 7_000_000
			completed = intended + 10_000_000
			gpuDone = intended + 11_000_000
			present = intended + 16_666_666
		}
		b.WriteString(strings.Join([]string{
			"0",
			i64(intended), i64(intended), i64(oldestIn), i64(oldestIn),
			i64(handleIn), i64(handleIn + 100_000), i64(handleIn + 200_000), i64(handleIn + 1_000_000),
			i64(syncQueued), i64(syncQueued + 100_000), i64(issueStart), i64(completed - 100_000),
			i64(completed), "0", "0", i64(gpuDone), i64(completed), i64(present),
		}, ",") + ",\n")
	}
	b.WriteString("---PROFILEDATA---\n")

	rep120, err := ingestAndroidGfxInfo([]byte(b.String()), "android-device-120hz", "list-variable-fling", 120, 0)
	if err != nil {
		t.Fatalf("ingestAndroidGfxInfo 120Hz: %v", err)
	}
	if rep120.Metrics.FrameCount != 10 {
		t.Fatalf("frame_count = %d, want 10 (outlier ignored)", rep120.Metrics.FrameCount)
	}
	if *rep120.Metrics.FrameTimeMs.P50 != 5.0 || *rep120.Metrics.FrameTimeMs.P99 != 11.0 {
		t.Errorf("120Hz frame time = %+v, want p50=5.0 p99=11.0", rep120.Metrics.FrameTimeMs)
	}
	if *rep120.Metrics.DroppedFramesPct != 10.0 || rep120.Metrics.JankFrames != 1 {
		t.Errorf("120Hz dropped=%.1f%% jank=%d, want 10%% / 1", *rep120.Metrics.DroppedFramesPct, rep120.Metrics.JankFrames)
	}
	if *rep120.Metrics.InputToDisplayMs.P50 < 10.0 {
		t.Errorf("input_to_display p50 = %v, want ~10.333 ms", *rep120.Metrics.InputToDisplayMs.P50)
	}
	if *rep120.Metrics.StageTimeMs.NativeRender <= 0 || *rep120.Metrics.StageTimeMs.GPU <= 0 {
		t.Errorf("expected positive native_render and gpu stages: %+v", rep120.Metrics.StageTimeMs)
	}

	// Same trace evaluated at 60 Hz (16.667 ms budget): 11 ms frame is NOT dropped.
	rep60, err := ingestAndroidGfxInfo([]byte(b.String()), "android-device-60hz", "list-variable-fling", 60, 0)
	if err != nil {
		t.Fatalf("ingestAndroidGfxInfo 60Hz: %v", err)
	}
	if *rep60.Metrics.DroppedFramesPct != 0 {
		t.Errorf("60Hz dropped = %.1f%%, want 0%%", *rep60.Metrics.DroppedFramesPct)
	}
}

func TestIngestAndroidFrameTimelineAndFlingPhases(t *testing.T) {
	csvData := `vsync_id,intended_vsync_ns,actual_start_ns,actual_end_ns,present_time_ns,deadline_ns,jank_type,phase,input_to_display_ms,go_engine_ms,ipc_ms,java_ui_ms,gpu_ms,go_gc_ms,cpu_total_pct,cpu_engine_pct,cpu_ipc_pct,cpu_native_pct,cpu_gpu_pct,cpu_gc_pct,rss_mb,gc_pause_ms,gc_cycles_per_sec,commit_items,commit_bytes
100,1000000000,1000100000,1003000000,1008333333,1008333333,None,fling-down,11.0,1.2,0.5,2.0,1.4,0.2,85,28,10,40,14,3,165,0.4,1.2,48,24000
101,1008333333,1008433333,1011433333,1016666666,1016666666,None,fling-down,11.5,1.3,0.6,2.1,1.5,0.2,88,30,11,42,15,3,168,0.5,1.2,52,26000
102,1016666666,1016766666,1026166666,1033333333,1025000000,App Deadline Missed,reversal,19.0,1.9,0.9,4.2,2.4,0.6,105,36,13,50,18,4,174,1.1,2.0,96,42000
103,1033333333,1033433333,1036433333,1041666666,1041666666,None,fling-up,11.2,1.1,0.5,1.9,1.3,0.2,82,26,9,39,14,2,172,0.4,1.0,44,22000
`
	rep, err := ingestFrameTimeline([]byte(csvData), "android-device-120hz", "list-variable-fling", 120)
	if err != nil {
		t.Fatalf("ingestFrameTimeline csv: %v", err)
	}
	if rep.Metrics.FrameCount != 4 || rep.Metrics.JankFrames != 1 || *rep.Metrics.JankPct != 25.0 {
		t.Fatalf("unexpected frame/jank counts: count=%d jank=%d pct=%v",
			rep.Metrics.FrameCount, rep.Metrics.JankFrames, rep.Metrics.JankPct)
	}
	if len(rep.Phases) != 3 {
		t.Fatalf("expected 3 phases (fling-down, reversal, fling-up), got %d", len(rep.Phases))
	}
	if rev := rep.Phases["reversal"]; rev.JankFrames != 1 || *rev.JankPct != 100.0 {
		t.Errorf("reversal phase should capture the jank frame: %+v", rev)
	}
	if *rep.Metrics.StageTimeMs.Engine <= 0 || *rep.Metrics.StageTimeMs.IPC <= 0 ||
		*rep.Metrics.StageTimeMs.NativeRender <= 0 || *rep.Metrics.StageTimeMs.GPU <= 0 ||
		*rep.Metrics.StageTimeMs.GoGC <= 0 {
		t.Errorf("expected all 5 subsystem stages populated: %+v", rep.Metrics.StageTimeMs)
	}
	if *rep.Metrics.FrameIntervalMs.P99 < 16.5 {
		t.Errorf("expected 16.67ms double-vsync interval stall at p99, got %v", *rep.Metrics.FrameIntervalMs.P99)
	}

	// Verify JSON array format produces equivalent parsing.
	jsonData := `[{"vsync_id":1,"intended_vsync_ns":1000000000,"actual_end_ns":1003000000,"present_time_ns":1008333333,"deadline_ns":1008333333,"jank_type":"None","phase":"fling-down","go_engine_ms":1.1}]`
	jrep, err := ingestFrameTimeline([]byte(jsonData), "android-device-120hz", "list-variable-fling", 120)
	if err != nil {
		t.Fatalf("ingestFrameTimeline json: %v", err)
	}
	if jrep.Metrics.FrameCount != 1 || *jrep.Metrics.JankPct != 0 {
		t.Errorf("json frametimeline metrics = %+v", jrep.Metrics)
	}
}

func TestEvaluateBudgetsPassAndFail(t *testing.T) {
	root := filepath.Join("..", "..")
	m, err := readBudgets(root, defaultBudgetsPath)
	if err != nil {
		t.Fatal(err)
	}

	passing := &Report{
		Schema:    1,
		Profile:   "android-device-120hz",
		Workload:  "list-variable-fling",
		RefreshHz: 120,
		Metrics: ReportMetrics{
			FrameTimeMs:      PercentileMetrics{P50: ptr(2.8), P95: ptr(6.1), P99: ptr(8.9)},
			FrameIntervalMs:  IntervalMetrics{P50: ptr(8.35), P95: ptr(9.1), P99: ptr(16.6), JitterP95: ptr(0.8)},
			DroppedFramesPct: ptr(0.8),
			JankPct:          ptr(1.0),
			InputToDisplayMs: PercentileMetrics{P50: ptr(12.0), P95: ptr(17.0), P99: ptr(22.0)},
			CPUPct:           SubsystemCPUMetrics{Total: ptr(95.0), Engine: ptr(30.0), IPC: ptr(11.0), NativeRender: ptr(45.0), GPU: ptr(16.0), GoGC: ptr(3.5)},
			StageTimeMs:      SubsystemStageMs{Engine: ptr(1.4), IPC: ptr(0.7), NativeRender: ptr(2.8), GPU: ptr(1.9), GoGC: ptr(0.5)},
			RSSMB:            ptr(175.0),
			GC:               GCMetrics{PauseP95Ms: ptr(0.9), PauseP99Ms: ptr(2.1), CyclesPerSec: ptr(1.8)},
			Commit:           CommitMetrics{ItemsMean: ptr(60.0), ItemsP95: ptr(180.0), BytesMean: ptr(32000)},
		},
	}

	res, err := Evaluate(m, passing)
	if err != nil {
		t.Fatalf("Evaluate passing: %v", err)
	}
	if !res.Passed || res.FailedCount != 0 || res.CheckedCount < 20 {
		t.Fatalf("expected all checks to pass, got passed=%v checked=%d failed=%d", res.Passed, res.CheckedCount, res.FailedCount)
	}

	// Introduce regressions in frame_time_ms.p95, jank_pct, and cpu_pct.native_render.
	regressing := *passing
	regressing.Metrics.FrameTimeMs.P95 = ptr(9.4)
	regressing.Metrics.JankPct = ptr(4.2)
	regressing.Metrics.CPUPct.NativeRender = ptr(68.0)

	failRes, err := Evaluate(m, &regressing)
	if err != nil {
		t.Fatalf("Evaluate regressing: %v", err)
	}
	if failRes.Passed || failRes.FailedCount != 3 {
		t.Fatalf("expected 3 failures, got passed=%v failed=%d", failRes.Passed, failRes.FailedCount)
	}

	var md bytes.Buffer
	formatEvaluationMarkdown(&md, failRes)
	for _, want := range []string{"### FAIL", "`frame_time_ms.p95`", "`jank_pct`", "`cpu_pct.native_render`", "**FAIL**"} {
		if !strings.Contains(md.String(), want) {
			t.Errorf("markdown output missing %q:\n%s", want, md.String())
		}
	}
}

func TestCompareNSGoVsNSHAndRecyclerViewAndCLI(t *testing.T) {
	root := filepath.Join("..", "..")
	tmp := t.TempDir()

	// 1. validate CLI
	var out bytes.Buffer
	if err := run(root, []string{"validate"}, &out); err != nil {
		t.Fatalf("CLI validate failed: %v", err)
	}
	if !strings.Contains(out.String(), "valid perf-budgets.yaml") {
		t.Errorf("validate output = %q", out.String())
	}

	// 2. ingest FrameTimeline CSV -> JSON report
	tracePath := filepath.Join(tmp, "trace.csv")
	traceCSV := `vsync_id,intended_vsync_ns,actual_start_ns,actual_end_ns,present_time_ns,deadline_ns,jank_type,phase,input_to_display_ms,go_engine_ms,ipc_ms,java_ui_ms,gpu_ms,go_gc_ms,cpu_total_pct,rss_mb
1,1000000000,1000050000,1002900000,1008333333,1008333333,None,fling-down,11.0,1.2,0.5,2.2,1.5,0.3,92,170
2,1008333333,1008383333,1011333333,1016666666,1016666666,None,reversal,12.0,1.4,0.6,2.5,1.6,0.3,96,172
`
	if err := os.WriteFile(tracePath, []byte(traceCSV), 0o644); err != nil {
		t.Fatal(err)
	}
	nsgoReportPath := filepath.Join(tmp, "nsgo.json")
	out.Reset()
	if err := run(root, []string{
		"ingest", "-profile", "android-device-120hz", "-workload", "list-variable-fling",
		"-input", tracePath, "-out", nsgoReportPath,
	}, &out); err != nil {
		t.Fatalf("CLI ingest failed: %v", err)
	}

	// 3. check CLI (passes)
	out.Reset()
	if err := run(root, []string{"check", "-report", nsgoReportPath, "-format", "json"}, &out); err != nil {
		t.Fatalf("CLI check failed on within-budget report: %v", err)
	}
	var evalOut EvaluationResult
	if err := json.Unmarshal(out.Bytes(), &evalOut); err != nil {
		t.Fatalf("parse check JSON output: %v", err)
	}
	if !evalOut.Passed {
		t.Fatalf("expected check pass, got %+v", evalOut)
	}

	// 4. check CLI fails non-zero when regressing
	badReportPath := filepath.Join(tmp, "bad.json")
	bad := &Report{
		Schema:    1,
		Profile:   "linux-gtk-60hz",
		Workload:  "datatable-scroll",
		RefreshHz: 60,
		Metrics: ReportMetrics{
			FrameTimeMs: PercentileMetrics{P50: ptr(6.5), P95: ptr(12.0), P99: ptr(19.0)},
			CPUPct:      SubsystemCPUMetrics{Total: ptr(75.0)},
		},
	}
	if err := writeReportJSON(badReportPath, bad); err != nil {
		t.Fatal(err)
	}
	out.Reset()
	if err := run(root, []string{"check", "-report", badReportPath}, &out); err == nil {
		t.Fatalf("expected non-zero error for regressing report, output:\n%s", out.String())
	} else if !strings.Contains(err.Error(), "perf budget regression") {
		t.Errorf("unexpected error: %v", err)
	}

	// 5. compare CLI against NSH & native RecyclerView
	nshPath := filepath.Join(tmp, "nsh.json")
	rvPath := filepath.Join(tmp, "recyclerview.json")
	nshRep := &Report{
		Schema: 1, Profile: "android-device-120hz", Workload: "list-variable-fling", RefreshHz: 120, Comparator: "nsh",
		Metrics: ReportMetrics{
			FrameTimeMs:     PercentileMetrics{P50: ptr(2.4), P95: ptr(4.8), P99: ptr(7.2)},
			FrameIntervalMs: IntervalMetrics{P50: ptr(8.33), P95: ptr(8.6), P99: ptr(9.5), JitterP95: ptr(0.3)},
			JankPct:         ptr(0.5),
			CPUPct:          SubsystemCPUMetrics{Total: ptr(78.0)},
		},
	}
	rvRep := &Report{
		Schema: 1, Profile: "android-device-120hz", Workload: "list-variable-fling", RefreshHz: 120, Comparator: "recyclerview",
		Metrics: ReportMetrics{
			FrameTimeMs:     PercentileMetrics{P50: ptr(2.1), P95: ptr(4.2), P99: ptr(6.5)},
			FrameIntervalMs: IntervalMetrics{P50: ptr(8.33), P95: ptr(8.5), P99: ptr(9.0), JitterP95: ptr(0.2)},
			JankPct:         ptr(0.2),
			CPUPct:          SubsystemCPUMetrics{Total: ptr(64.0)},
		},
	}
	if err := writeReportJSON(nshPath, nshRep); err != nil {
		t.Fatal(err)
	}
	if err := writeReportJSON(rvPath, rvRep); err != nil {
		t.Fatal(err)
	}

	out.Reset()
	if err := run(root, []string{
		"compare", "-nsgo", nsgoReportPath, "-nsh", nshPath, "-recyclerview", rvPath, "-format", "markdown", "-fail-on-budget",
	}, &out); err != nil {
		t.Fatalf("CLI compare failed: %v", err)
	}
	for _, want := range []string{"### Comparison", "| `frame_time_ms.p95` |", "nsh", "recyclerview", "Δ vs recyclerview"} {
		if !strings.Contains(out.String(), want) {
			t.Errorf("compare markdown missing %q:\n%s", want, out.String())
		}
	}
}

func i64(v int64) string { return strconv.FormatInt(v, 10) }

// Regression tests for #4004: missing budgeted metrics, refresh_hz mismatch, and manifest errors.
func TestEvaluateMissingBudgetedMetricsAndRefreshHz(t *testing.T) {
	root := filepath.Join("..", "..")
	m, err := readBudgets(root, defaultBudgetsPath)
	if err != nil {
		t.Fatal(err)
	}

	t.Run("only frame_time_ms.p50 fails and lists all unevaluated metrics", func(t *testing.T) {
		sparse := &Report{
			Schema:    1,
			Profile:   "linux-gtk-60hz",
			Workload:  "datatable-tick",
			RefreshHz: 60,
			Metrics: ReportMetrics{
				FrameTimeMs: PercentileMetrics{P50: ptr(1.5)},
			},
		}
		res, err := Evaluate(m, sparse)
		if err != nil {
			t.Fatalf("Evaluate sparse: %v", err)
		}
		if res.Passed {
			t.Fatalf("sparse report with only frame_time_ms.p50 must not PASS")
		}
		if res.CheckedCount != 1 || res.NotMeasuredCount != 29 || res.MissingExpectedCount != 29 {
			t.Fatalf("counts = checked:%d not_measured:%d missing_expected:%d, want 1/29/29",
				res.CheckedCount, res.NotMeasuredCount, res.MissingExpectedCount)
		}

		var txt, md bytes.Buffer
		formatEvaluationText(&txt, res)
		formatEvaluationMarkdown(&md, res)
		for _, want := range []string{"not_measured=29", "[MISSING]", "frame_time_ms.p95", "rss_mb", "commit.bytes_mean"} {
			if !strings.Contains(txt.String(), want) {
				t.Errorf("text output missing %q:\n%s", want, txt.String())
			}
		}
		for _, want := range []string{"**MISSING**", "`frame_time_ms.p95`", "`rss_mb`", "`commit.bytes_mean`"} {
			if !strings.Contains(md.String(), want) {
				t.Errorf("markdown output missing %q:\n%s", want, md.String())
			}
		}

		// Explicit -allow-missing permits PASS while still listing every unevaluated metric.
		allowed, err := EvaluateWithOptions(m, sparse, EvaluateOptions{AllowMissing: true})
		if err != nil {
			t.Fatalf("EvaluateWithOptions(AllowMissing): %v", err)
		}
		if !allowed.Passed || allowed.NotMeasuredCount != 29 {
			t.Fatalf("expected PASS with 29 not_measured when AllowMissing=true, got passed=%v not_measured=%d",
				allowed.Passed, allowed.NotMeasuredCount)
		}
	})

	t.Run("nsgo-fps missing expected metric fails check", func(t *testing.T) {
		rep := &Report{
			Schema:       1,
			Profile:      "linux-gtk-60hz",
			Workload:     "datatable-tick",
			RefreshHz:    60,
			SourceFormat: "nsgo-fps",
			Metrics: ReportMetrics{
				FrameTimeMs:      PercentileMetrics{P50: ptr(1.5), P99: ptr(4.0)}, // P95 missing!
				FrameIntervalMs:  IntervalMetrics{P50: ptr(16.7), P95: ptr(17.5), P99: ptr(19.0), JitterP95: ptr(0.8)},
				DroppedFramesPct: ptr(0.0),
				CPUPct:           SubsystemCPUMetrics{Total: ptr(15.0), Engine: ptr(4.0)},
				StageTimeMs:      SubsystemStageMs{Engine: ptr(0.5), IPC: ptr(0.1)},
				RSSMB:            ptr(120.0),
				GC:               GCMetrics{PauseP95Ms: ptr(0.5), PauseP99Ms: ptr(1.0), CyclesPerSec: ptr(0.5)},
				Commit:           CommitMetrics{ItemsMean: ptr(20.0), ItemsP95: ptr(40.0)},
			},
		}
		res, err := Evaluate(m, rep)
		if err != nil {
			t.Fatalf("Evaluate nsgo-fps: %v", err)
		}
		if res.Passed || res.MissingExpectedCount != 1 {
			t.Fatalf("expected failure with 1 missing expected metric, got passed=%v missing_expected=%d",
				res.Passed, res.MissingExpectedCount)
		}
		// Non-nsgo-fps ceilings (input_to_display, commit.bytes_mean, etc.) are reported in NotMeasured as non-expected.
		if res.NotMeasuredCount <= 1 {
			t.Fatalf("expected unmeasured non-nsgo-fps ceilings listed too, got %d", res.NotMeasuredCount)
		}
	})

	t.Run("60Hz report checked against android-device-120hz fails", func(t *testing.T) {
		wrongHz := &Report{
			Schema:       1,
			Profile:      "android-device-120hz",
			Workload:     "list-variable-fling",
			RefreshHz:    60,
			SourceFormat: "frametimeline",
			Metrics: ReportMetrics{
				FrameTimeMs:      PercentileMetrics{P50: ptr(2.0), P95: ptr(4.0), P99: ptr(6.0)},
				FrameIntervalMs:  IntervalMetrics{P50: ptr(8.33), P95: ptr(8.6), P99: ptr(10.0), JitterP95: ptr(0.3)},
				DroppedFramesPct: ptr(0.0),
				JankPct:          ptr(0.0),
			},
		}
		if _, err := Evaluate(m, wrongHz); err == nil {
			t.Fatal("expected refresh_hz mismatch error for 60Hz report on android-device-120hz")
		} else if !strings.Contains(err.Error(), "refresh_hz") {
			t.Errorf("error = %q, want refresh_hz mismatch", err.Error())
		}

		// Minor display refresh tolerance (e.g. 119.88 Hz for 120 Hz profile) is accepted.
		closeHz := *wrongHz
		closeHz.RefreshHz = 119.88
		res, err := Evaluate(m, &closeHz)
		if err != nil {
			t.Fatalf("expected 119.88 Hz to be accepted for 120 Hz profile, got %v", err)
		}
		if !res.Passed {
			t.Fatalf("expected close refresh_hz within budget to pass, got %+v", res)
		}
	})
}

func TestIngestErrorsOnMissingManifest(t *testing.T) {
	tmp := t.TempDir()
	logPath := filepath.Join(tmp, "fps.log")
	logLine := "perf mark list-variable-fling\nperf fps 120 (max 120) frame 2.00ms p50 1.80ms p95 3.00ms p99 4.00ms max 5.00ms interval p50 8.33ms p95 8.50ms p99 9.00ms jitter p95 0.17ms dropped 0% commits 120/s app 0.30ms core 0.60ms items 40 latency 0.40ms p95 0.80ms engine 18% passes 120/s gc 0.50/s pause p95 0.40ms p99 0.80ms cpu 70% memory 140.0MB\n"
	if err := os.WriteFile(logPath, []byte(logLine), 0o644); err != nil {
		t.Fatal(err)
	}

	var out bytes.Buffer
	// Missing default manifest from a non-repo root without -refresh-hz and -mark must error.
	if err := run(tmp, []string{
		"ingest", "-profile", "android-device-120hz", "-workload", "list-variable-fling", "-input", logPath,
	}, &out); err == nil {
		t.Fatal("expected error when perf-budgets.yaml is missing and -refresh-hz/-mark are omitted")
	}

	// Explicit unreadable -budgets path must always error.
	if err := run(tmp, []string{
		"ingest", "-budgets", filepath.Join(tmp, "missing.yaml"),
		"-profile", "android-device-120hz", "-workload", "list-variable-fling",
		"-refresh-hz", "120", "-mark", "list-variable-fling", "-input", logPath,
	}, &out); err == nil {
		t.Fatal("expected error when explicit -budgets path is unreadable")
	}

	// Omitting -budgets when both -refresh-hz and -mark are explicit falls back cleanly.
	out.Reset()
	if err := run(tmp, []string{
		"ingest", "-profile", "android-device-120hz", "-workload", "list-variable-fling",
		"-refresh-hz", "120", "-mark", "list-variable-fling", "-input", logPath,
	}, &out); err != nil {
		t.Fatalf("expected ingest with explicit -refresh-hz and -mark to succeed without default manifest: %v", err)
	}
}

// Regression tests for #4005: tail preservation, consistent jitter_p95, no proxy metrics,
// pointer-optional tokens, and unparsable line accounting.
func TestIngestNSGoFPSTailAndTokenIntegrity(t *testing.T) {
	t.Run("4 of 10 stuttering snapshots surface in run p95 and p99", func(t *testing.T) {
		var b strings.Builder
		b.WriteString("perf mark datatable-scroll\n")
		for i := range 10 {
			p95, p99, iv95, iv99, j95 := 2.50, 3.50, 16.80, 17.20, 0.20
			if i >= 6 { // 4 of 10 seconds stutter badly
				p95, p99, iv95, iv99, j95 = 12.50, 18.00, 33.30, 50.00, 16.63
			}
			b.WriteString("perf fps 60 (max 60) frame 2.00ms p50 1.80ms ")
			b.WriteString("p95 " + strconv.FormatFloat(p95, 'f', 2, 64) + "ms ")
			b.WriteString("p99 " + strconv.FormatFloat(p99, 'f', 2, 64) + "ms ")
			b.WriteString("max 20.00ms interval p50 16.67ms ")
			b.WriteString("p95 " + strconv.FormatFloat(iv95, 'f', 2, 64) + "ms ")
			b.WriteString("p99 " + strconv.FormatFloat(iv99, 'f', 2, 64) + "ms ")
			b.WriteString("jitter p95 " + strconv.FormatFloat(j95, 'f', 2, 64) + "ms ")
			b.WriteString("dropped 1% commits 60/s app 0.40ms core 0.80ms items 50 latency 0.30ms p95 0.60ms engine 15% passes 60/s gc 0.50/s pause p95 0.40ms p99 0.80ms cpu 35% memory 150.0MB\n")
		}
		rep, err := ingestNSGoFPSLog([]byte(b.String()), "linux-gtk-60hz", "datatable-scroll", "datatable-scroll", 60)
		if err != nil {
			t.Fatalf("ingestNSGoFPSLog: %v", err)
		}
		if *rep.Metrics.FrameTimeMs.P95 < 12.5 {
			t.Errorf("frame_time_ms.p95 = %.2f, want >= 12.50 (4/10 stutter snapshots must not be hidden)", *rep.Metrics.FrameTimeMs.P95)
		}
		if *rep.Metrics.FrameTimeMs.P99 < 18.0 {
			t.Errorf("frame_time_ms.p99 = %.2f, want >= 18.00", *rep.Metrics.FrameTimeMs.P99)
		}
		if *rep.Metrics.FrameIntervalMs.P95 < 33.3 || *rep.Metrics.FrameIntervalMs.P99 < 50.0 {
			t.Errorf("frame_interval_ms tail = %+v, want p95>=33.3 p99>=50.0", rep.Metrics.FrameIntervalMs)
		}
		if *rep.Metrics.FrameIntervalMs.JitterP95 < 16.6 {
			t.Errorf("jitter_p95 = %.2f, want >= 16.60", *rep.Metrics.FrameIntervalMs.JitterP95)
		}
		if !rep.WindowDerived {
			t.Errorf("expected WindowDerived=true")
		}
	})

	t.Run("missing p95 token contributes nil instead of 0ms and unparsable lines are counted", func(t *testing.T) {
		logData := `
perf mark datatable-tick
perf fps 60 (max 60) frame 2.10ms p50 1.90ms max 4.00ms interval p50 16.67ms p95 17.50ms p99 18.00ms commits 60/s app 0.30ms core 0.50ms items 30 latency 0.20ms p95 0.40ms engine 10% passes 60/s cpu 18% memory 120.0MB
perf fps corrupted line
perf fps 60 completely unrecognized tokens with at least ten words here ok
`
		rep, err := ingestNSGoFPSLog([]byte(logData), "linux-gtk-60hz", "datatable-tick", "datatable-tick", 60)
		if err != nil {
			t.Fatalf("ingestNSGoFPSLog: %v", err)
		}
		if rep.SampleCount != 1 {
			t.Fatalf("sample_count = %d, want 1", rep.SampleCount)
		}
		if rep.Metrics.FrameTimeMs.P95 != nil {
			t.Errorf("missing p95 token produced %.2f ms instead of nil", *rep.Metrics.FrameTimeMs.P95)
		}
		if rep.Metrics.FrameTimeMs.P99 != nil {
			t.Errorf("missing p99 token produced %.2f ms instead of nil", *rep.Metrics.FrameTimeMs.P99)
		}
		if rep.Metrics.DroppedFramesPct != nil {
			t.Errorf("missing dropped token produced %.2f%% instead of nil", *rep.Metrics.DroppedFramesPct)
		}
		// Without per-frame jitter token, JitterP95 must stay nil (not |p95 - nominal|).
		if rep.Metrics.FrameIntervalMs.JitterP95 != nil {
			t.Errorf("jitter_p95 without per-frame jitter token = %.2f, want nil", *rep.Metrics.FrameIntervalMs.JitterP95)
		}
		if rep.Metrics.JankPct != nil || rep.Metrics.StageTimeMs.NativeRender != nil || rep.Metrics.StageTimeMs.GoGC != nil {
			t.Errorf("proxy metrics must stay nil: jank=%v native=%v gogc=%v",
				rep.Metrics.JankPct, rep.Metrics.StageTimeMs.NativeRender, rep.Metrics.StageTimeMs.GoGC)
		}
		if rep.UnparsedLines != 2 {
			t.Errorf("unparsed_lines = %d, want 2", rep.UnparsedLines)
		}
	})
}

// Regression tests for #4006: short gfxinfo dump marked partial and multi-section dumps not merged.
func TestIngestAndroidGfxInfoPartialAndMultipleSections(t *testing.T) {
	buildSection := func(header string, count int, baseNs, stepNs, durNs int64) string {
		var b strings.Builder
		b.WriteString(header + "\n---PROFILEDATA---\n")
		b.WriteString("Flags,IntendedVsync,Vsync,OldestInputEvent,NewestInputEvent,HandleInputStart,AnimationStart,PerformTraversalsStart,DrawStart,SyncQueued,SyncStart,IssueDrawCommandsStart,SwapBuffers,FrameCompleted,DequeueBufferDuration,QueueBufferDuration,GpuCompleted,SwapBuffersCompleted,DisplayPresentTime,\n")
		for i := range count {
			intended := baseNs + int64(i)*stepNs
			oldestIn := intended - 2_000_000
			handleIn := intended + 200_000
			syncQueued := intended + durNs/2
			issueStart := syncQueued + 100_000
			completed := intended + durNs - 200_000
			gpuDone := intended + durNs
			present := intended + stepNs
			b.WriteString(strings.Join([]string{
				"0",
				i64(intended), i64(intended), i64(oldestIn), i64(oldestIn),
				i64(handleIn), i64(handleIn + 50_000), i64(handleIn + 100_000), i64(handleIn + 200_000),
				i64(syncQueued), i64(syncQueued + 50_000), i64(issueStart), i64(completed - 50_000),
				i64(completed), "0", "0", i64(gpuDone), i64(completed), i64(present),
			}, ",") + ",\n")
		}
		b.WriteString("---PROFILEDATA---\n")
		return b.String()
	}

	t.Run("120-frame gfxinfo dump for 10s 120Hz list-variable-fling is marked partial and fails check", func(t *testing.T) {
		root := filepath.Join("..", "..")
		tmp := t.TempDir()
		dump := buildSection("dev.nsgo.gallery/dev.oneo.nsgo.NsgoActivity/ViewRootImpl@1 (visibility=0)",
			120, 2_000_000_000, 8_333_333, 3_000_000)
		inPath := filepath.Join(tmp, "gfxinfo.txt")
		repPath := filepath.Join(tmp, "report.json")
		if err := os.WriteFile(inPath, []byte(dump), 0o644); err != nil {
			t.Fatal(err)
		}

		var out bytes.Buffer
		if err := run(root, []string{
			"ingest", "-profile", "android-device-120hz", "-workload", "list-variable-fling",
			"-input", inPath, "-out", repPath,
		}, &out); err != nil {
			t.Fatalf("CLI ingest gfxinfo failed: %v", err)
		}
		rep, err := readReportJSON(repPath)
		if err != nil {
			t.Fatal(err)
		}
		if !rep.Partial || !strings.Contains(rep.PartialReason, "120 frames") {
			t.Fatalf("expected partial report for 120-frame 10s 120Hz dump, got partial=%v reason=%q", rep.Partial, rep.PartialReason)
		}

		// check must refuse to PASS silently and report PARTIAL.
		out.Reset()
		err = run(root, []string{"check", "-report", repPath, "-format", "text"}, &out)
		if err == nil {
			t.Fatalf("expected check to fail on partial 120-frame gfxinfo report, output:\n%s", out.String())
		}
		if !strings.Contains(out.String(), "[PARTIAL]") {
			t.Errorf("check output missing [PARTIAL] banner:\n%s", out.String())
		}

		// With -allow-partial, within-budget metrics pass while still printing [PARTIAL].
		out.Reset()
		if err := run(root, []string{"check", "-report", repPath, "-format", "markdown", "-allow-partial"}, &out); err != nil {
			t.Fatalf("expected check -allow-partial to succeed on within-budget spot check: %v\n%s", err, out.String())
		}
		if !strings.Contains(out.String(), "**PARTIAL**") {
			t.Errorf("markdown output missing **PARTIAL** notice:\n%s", out.String())
		}
	})

	t.Run("multiple PROFILEDATA sections are not merged into one interval series", func(t *testing.T) {
		secHidden := buildSection("PopupWindow:99/ViewRootImpl@2 (visibility=8)",
			5, 1_000_000_000, 33_333_333, 25_000_000)
		secMain := buildSection("dev.nsgo.gallery/dev.oneo.nsgo.NsgoActivity/ViewRootImpl@1 (visibility=0)",
			12, 5_000_000_000, 8_333_333, 4_000_000)
		combined := secHidden + "\n" + secMain

		rep, err := ingestAndroidGfxInfo([]byte(combined), "android-device-120hz", "list-variable-fling", 120, 0)
		if err != nil {
			t.Fatalf("ingestAndroidGfxInfo multi-section: %v", err)
		}
		if rep.Metrics.FrameCount != 12 {
			t.Fatalf("frame_count = %d, want 12 (sections must not be merged)", rep.Metrics.FrameCount)
		}
		if *rep.Metrics.FrameTimeMs.Max > 5.0 {
			t.Errorf("max frame time = %.2f ms, want 4.0 ms (25 ms secondary section leaked)", *rep.Metrics.FrameTimeMs.Max)
		}
		if *rep.Metrics.FrameIntervalMs.P99 > 9.0 {
			t.Errorf("interval p99 = %.2f ms, want ~8.33 ms (33.3 ms secondary section intervals leaked)", *rep.Metrics.FrameIntervalMs.P99)
		}
		foundNote := false
		for _, n := range rep.Notes {
			if strings.Contains(n, "2 ---PROFILEDATA--- sections") {
				foundNote = true
				break
			}
		}
		if !foundNote {
			t.Errorf("expected note documenting multiple PROFILEDATA sections, got %v", rep.Notes)
		}
	})
}

// Regression tests for #4336: phase/mark isolation of rolling PerfMonitor
// snapshots across transitions, short phases, repeated marks, subphases,
// boundary-crossing intervals, cost/commit windows, and legacy log detection.
func TestIngestNSGoFPSPhaseIsolation(t *testing.T) {
	period60 := time.Second / 60

	t.Run("slow-to-fast transition reports 16.67ms without inheriting prior phase", func(t *testing.T) {
		m := engine.NewPerfMonitor()
		now := time.Now().Add(-10 * time.Second)
		step := func(n int, iv, cost time.Duration) {
			for range n {
				now = now.Add(iv)
				m.RecordWork(cost, true)
				m.Vsync(now, period60)
			}
		}

		// Prior slow phase fills the 120-frame buffer with 40ms intervals and 20ms frame costs.
		step(130, 40*time.Millisecond, 20*time.Millisecond)
		for range 30 {
			m.RecordCommit(engine.CommitTiming{App: 8 * time.Millisecond, Core: 12 * time.Millisecond, Items: 400})
			m.RecordLatency(9 * time.Millisecond)
		}

		// Transition into fast 60 Hz phase.
		m.Mark("DataTable scrolling")
		step(60, period60, time.Millisecond)
		for range 10 {
			m.RecordCommit(engine.CommitTiming{App: 400 * time.Microsecond, Core: 800 * time.Microsecond, Items: 25})
			m.RecordLatency(300 * time.Microsecond)
		}
		first := "perf " + m.Snapshot().String() + "\n"

		step(120, period60, time.Millisecond)
		last := "perf " + m.Snapshot().String() + "\n"

		ingest := func(body string) *Report {
			rep, err := ingestNSGoFPSLog([]byte("perf mark DataTable scrolling\n"+body+"perf mark -\n"),
				"linux-gtk-60hz", "datatable-scroll", "DataTable scrolling", 60)
			if err != nil {
				t.Fatalf("ingestNSGoFPSLog: %v", err)
			}
			return rep
		}

		all := ingest(first + last)
		steady := ingest(last)
		if *all.Metrics.FrameIntervalMs.P95 != *steady.Metrics.FrameIntervalMs.P95 {
			t.Errorf("all marked windows p95=%.2f ms, steady-only p95=%.2f ms",
				*all.Metrics.FrameIntervalMs.P95, *steady.Metrics.FrameIntervalMs.P95)
		}
		if math.Abs(*all.Metrics.FrameIntervalMs.P95-16.67) > 0.02 {
			t.Errorf("second phase interval p95 = %.2f ms, want 16.67 ms", *all.Metrics.FrameIntervalMs.P95)
		}
		if *all.Metrics.FrameTimeMs.P95 > 1.05 || *all.Metrics.FrameTimeMs.Max > 1.05 {
			t.Errorf("second phase frame cost leaked prior 20ms phase: %+v", all.Metrics.FrameTimeMs)
		}
		if *all.Metrics.StageTimeMs.Engine > 1.3 || *all.Metrics.Commit.ItemsMean > 26 {
			t.Errorf("second phase commit/engine window leaked prior phase: engine=%v items=%v",
				*all.Metrics.StageTimeMs.Engine, *all.Metrics.Commit.ItemsMean)
		}
		if *all.Metrics.StageTimeMs.IPC > 0.4 {
			t.Errorf("second phase IPC latency leaked prior 9ms phase: %v", *all.Metrics.StageTimeMs.IPC)
		}
		if all.PhaseIsolated == nil || !*all.PhaseIsolated {
			t.Errorf("PhaseIsolated = %v, want true", all.PhaseIsolated)
		}
	})

	t.Run("genuine slow interval immediately after mark is retained while boundary interval is excluded", func(t *testing.T) {
		m := engine.NewPerfMonitor()
		now := time.Now().Add(-10 * time.Second)
		for range 30 {
			now = now.Add(period60)
			m.RecordWork(time.Millisecond, true)
			m.Vsync(now, period60)
		}

		m.Mark("DataTable scrolling")
		// 180ms gap crossing the mark boundary must be excluded.
		now = now.Add(180 * time.Millisecond)
		m.RecordWork(22*time.Millisecond, true)
		m.Vsync(now, period60)
		// Genuine 50ms slow interval wholly inside the second phase (frame 1 -> frame 2).
		now = now.Add(50 * time.Millisecond)
		m.RecordWork(time.Millisecond, true)
		m.Vsync(now, period60)
		for range 8 {
			now = now.Add(period60)
			m.RecordWork(time.Millisecond, true)
			m.Vsync(now, period60)
		}
		first := "perf " + m.Snapshot().String() + "\n"

		for range 120 {
			now = now.Add(period60)
			m.RecordWork(time.Millisecond, true)
			m.Vsync(now, period60)
		}
		second := "perf " + m.Snapshot().String() + "\n"

		rep, err := ingestNSGoFPSLog([]byte("perf mark DataTable scrolling\n"+first+second+"perf mark -\n"),
			"linux-gtk-60hz", "datatable-scroll", "DataTable scrolling", 60)
		if err != nil {
			t.Fatalf("ingestNSGoFPSLog: %v", err)
		}
		if math.Abs(*rep.Metrics.FrameIntervalMs.P95-50.0) > 0.05 {
			t.Errorf("interval p95 = %.2f ms, want 50.00 ms (in-phase slow interval retained, 180ms boundary excluded)",
				*rep.Metrics.FrameIntervalMs.P95)
		}
		if math.Abs(*rep.Metrics.FrameTimeMs.Max-22.0) > 0.05 {
			t.Errorf("frame max = %.2f ms, want 22.00 ms (immediate slow frame retained)", *rep.Metrics.FrameTimeMs.Max)
		}
	})

	t.Run("short phase, repeated marks, and subphases preserve isolation and worst-window aggregation", func(t *testing.T) {
		m := engine.NewPerfMonitor()
		now := time.Now().Add(-20 * time.Second)
		step := func(n int, iv, cost time.Duration) {
			for range n {
				now = now.Add(iv)
				m.RecordWork(cost, true)
				m.Vsync(now, period60)
			}
		}

		var logBuf strings.Builder
		emit := func() {
			logBuf.WriteString("perf " + m.Snapshot().String() + "\n")
		}
		mark := func(name string) {
			m.Mark(name)
			logBuf.WriteString("perf mark " + name + "\n")
		}

		// Subphase 1: fling-down has slow 40ms frames.
		mark("list-variable-fling:fling-down")
		step(130, 40*time.Millisecond, 14*time.Millisecond)
		emit()

		// Subphase 2: short reversal phase (only 10 frames!) at steady 60 Hz.
		mark("list-variable-fling:reversal")
		step(10, period60, 2*time.Millisecond)
		emit()

		// Unmarked noisy gap must not contaminate repeated marks or next subphase.
		mark("-")
		step(130, 60*time.Millisecond, 30*time.Millisecond)
		emit()

		// Subphase 3: fling-up has two windows; second window has a 25ms stutter
		// so worst-window aggregation must preserve 25ms.
		mark("list-variable-fling:fling-up")
		step(60, period60, 2*time.Millisecond)
		emit()
		step(20, 25*time.Millisecond, 9*time.Millisecond)
		emit()

		// Repeated mark for reversal with a genuine 30ms spike in the second visit.
		mark("list-variable-fling:reversal")
		step(12, 30*time.Millisecond, 5*time.Millisecond)
		emit()
		mark("-")

		rep, err := ingestNSGoFPSLog([]byte(logBuf.String()), "android-device-60hz", "list-variable-fling", "list-variable-fling", 60)
		if err != nil {
			t.Fatalf("ingestNSGoFPSLog: %v", err)
		}
		if rep.PhaseIsolated == nil || !*rep.PhaseIsolated {
			t.Fatalf("PhaseIsolated = %v, want true", rep.PhaseIsolated)
		}
		if len(rep.Phases) != 3 {
			t.Fatalf("phases = %d, want 3", len(rep.Phases))
		}
		// Unmarked 60ms/30ms gap must never appear in workload or any subphase.
		if *rep.Metrics.FrameIntervalMs.P95 > 40.1 {
			t.Errorf("workload interval p95 = %.2f ms, want 40.00 ms (60ms unmarked noise leaked)", *rep.Metrics.FrameIntervalMs.P95)
		}
		if math.Abs(*rep.Metrics.FrameIntervalMs.P95-40.0) > 0.05 {
			t.Errorf("workload interval p95 = %.2f ms, want worst-window 40.00 ms", *rep.Metrics.FrameIntervalMs.P95)
		}
		if rev := rep.Phases["reversal"]; math.Abs(*rev.FrameIntervalMs.P95-30.0) > 0.05 || *rev.FrameTimeMs.Max > 5.1 {
			t.Errorf("repeated reversal phase = interval p95=%.2f frame max=%.2f, want 30.00ms / 5.00ms",
				*rev.FrameIntervalMs.P95, *rev.FrameTimeMs.Max)
		}
		if up := rep.Phases["fling-up"]; math.Abs(*up.FrameIntervalMs.P95-25.0) > 0.05 || *up.FrameTimeMs.Max > 9.1 {
			t.Errorf("fling-up phase = interval p95=%.2f frame max=%.2f, want worst-window 25.00ms / 9.00ms",
				*up.FrameIntervalMs.P95, *up.FrameTimeMs.Max)
		}
	})

	t.Run("stale pre-transition snapshot carrying previous phase ID is skipped", func(t *testing.T) {
		logData := `
perf mark DataTable ticking
perf fps 25 (max 60) frame 15.00ms p50 15.00ms p95 20.00ms p99 22.00ms max 25.00ms interval p50 40.00ms p95 40.00ms p99 40.00ms jitter p95 23.33ms dropped 80% commits 30/s app 5.00ms core 8.00ms items 200 latency 4.00ms p95 7.00ms engine 50% passes 30/s gc 0.00/s pause p95 0.00ms p99 0.00ms phase 1
perf mark DataTable scrolling
perf fps 25 (max 60) frame 15.00ms p50 15.00ms p95 20.00ms p99 22.00ms max 25.00ms interval p50 40.00ms p95 40.00ms p99 40.00ms jitter p95 23.33ms dropped 80% commits 30/s app 5.00ms core 8.00ms items 200 latency 4.00ms p95 7.00ms engine 50% passes 30/s gc 0.00/s pause p95 0.00ms p99 0.00ms phase 1
perf fps 60 (max 60) frame 1.00ms p50 1.00ms p95 1.50ms p99 2.00ms max 2.50ms interval p50 16.67ms p95 16.67ms p99 16.67ms jitter p95 0.00ms dropped 0% commits 60/s app 0.40ms core 0.80ms items 30 latency 0.30ms p95 0.50ms engine 12% passes 60/s gc 0.00/s pause p95 0.00ms p99 0.00ms phase 2
perf mark -
`
		rep, err := ingestNSGoFPSLog([]byte(logData), "linux-gtk-60hz", "datatable-scroll", "DataTable scrolling", 60)
		if err != nil {
			t.Fatalf("ingestNSGoFPSLog: %v", err)
		}
		if rep.SampleCount != 1 {
			t.Fatalf("sample_count = %d, want 1 (stale phase 1 snapshot skipped)", rep.SampleCount)
		}
		if math.Abs(*rep.Metrics.FrameIntervalMs.P95-16.67) > 0.02 {
			t.Errorf("interval p95 = %.2f ms, want 16.67 ms", *rep.Metrics.FrameIntervalMs.P95)
		}
		if rep.PhaseIsolated == nil || !*rep.PhaseIsolated {
			t.Errorf("PhaseIsolated = %v, want true", rep.PhaseIsolated)
		}
		foundStaleNote := false
		for _, n := range rep.Notes {
			if strings.Contains(n, "pre-transition") {
				foundStaleNote = true
				break
			}
		}
		if !foundStaleNote {
			t.Errorf("expected note recording skipped pre-transition snapshot, got %v", rep.Notes)
		}
	})

	t.Run("older logs without phase metadata indicate missing phase isolation", func(t *testing.T) {
		legacyLog := `
perf mark DataTable ticking
perf fps 25 (max 60) frame 15.00ms p50 15.00ms p95 20.00ms p99 22.00ms max 25.00ms interval p50 40.00ms p95 40.00ms p99 40.00ms jitter p95 23.33ms dropped 80% commits 30/s app 5.00ms core 8.00ms items 200 latency 4.00ms p95 7.00ms engine 50% passes 30/s gc 0.00/s pause p95 0.00ms p99 0.00ms cpu 60% memory 150.0MB
perf mark DataTable scrolling
perf fps 60 (max 60) frame 1.00ms p50 1.00ms p95 1.50ms p99 2.00ms max 2.50ms interval p50 16.67ms p95 16.67ms p99 16.67ms jitter p95 0.00ms dropped 0% commits 60/s app 0.40ms core 0.80ms items 30 latency 0.30ms p95 0.50ms engine 12% passes 60/s gc 0.00/s pause p95 0.00ms p99 0.00ms cpu 20% memory 150.0MB
perf mark -
`
		rep, err := ingestNSGoFPSLog([]byte(legacyLog), "linux-gtk-60hz", "datatable-scroll", "DataTable scrolling", 60)
		if err != nil {
			t.Fatalf("ingestNSGoFPSLog legacy: %v", err)
		}
		if rep.PhaseIsolated == nil || *rep.PhaseIsolated {
			t.Fatalf("PhaseIsolated = %v, want false for legacy log without phase token", rep.PhaseIsolated)
		}
		foundNote := false
		for _, n := range rep.Notes {
			if strings.Contains(n, "phase isolation") {
				foundNote = true
				break
			}
		}
		if !foundNote {
			t.Errorf("expected note indicating missing phase isolation metadata, got %v", rep.Notes)
		}

		// JSON round-trip preserves phase_isolated=false.
		rawJSON, err := json.Marshal(rep)
		if err != nil {
			t.Fatal(err)
		}
		if !strings.Contains(string(rawJSON), `"phase_isolated":false`) {
			t.Errorf("JSON missing explicit phase_isolated=false: %s", rawJSON)
		}
		roundTrip, err := parseReportJSON(rawJSON)
		if err != nil {
			t.Fatalf("parseReportJSON: %v", err)
		}
		if roundTrip.PhaseIsolated == nil || *roundTrip.PhaseIsolated {
			t.Errorf("roundTrip.PhaseIsolated = %v, want false", roundTrip.PhaseIsolated)
		}

		// Evaluate surfaces phase_isolated=false in text and markdown output.
		root := filepath.Join("..", "..")
		m, err := readBudgets(root, defaultBudgetsPath)
		if err != nil {
			t.Fatal(err)
		}
		res, err := Evaluate(m, rep)
		if err != nil {
			t.Fatalf("Evaluate legacy report: %v", err)
		}
		var txt, md bytes.Buffer
		formatEvaluationText(&txt, res)
		formatEvaluationMarkdown(&md, res)
		if !strings.Contains(txt.String(), "phase_isolated=false") || !strings.Contains(txt.String(), "[NOTE]") {
			t.Errorf("text output missing phase isolation indicator:\n%s", txt.String())
		}
		if !strings.Contains(md.String(), "**NOTE**") || !strings.Contains(md.String(), "phase isolation") {
			t.Errorf("markdown output missing phase isolation indicator:\n%s", md.String())
		}
	})

	t.Run("pty spinner bare carriage returns do not corrupt mark lines", func(t *testing.T) {
		ptyLog := "\r  ⠋ Running tests 1s\r      2026/12/27 03:02:50 nsgo: perf mark DataTable ticking\r  ⠙ Running tests 2s\n" +
			"      2026/12/27 03:02:51 nsgo: perf fps 60 (max 60) frame 0.35ms p50 0.35ms p95 0.64ms p99 0.88ms max 0.88ms interval p50 16.67ms p95 16.68ms p99 16.69ms jitter p95 0.02ms dropped 0% commits 30/s app 0.20ms core 1.80ms items 8 latency 0.02ms p95 0.04ms engine 8% passes 30/s gc 0.20/s pause p95 0.03ms p99 0.03ms text round trip 0.25ms p95 0.45ms phase 1\r  ⠹ Running tests 3s\n" +
			"      2026/12/27 03:02:52 nsgo: perf mark -\r\n"
		rep, err := ingestNSGoFPSLog([]byte(ptyLog), "android-emulator-60hz", "datatable-tick", "DataTable ticking", 60)
		if err != nil {
			t.Fatalf("ingestNSGoFPSLog with PTY spinner CRs: %v", err)
		}
		if rep.SampleCount != 1 {
			t.Fatalf("SampleCount = %d, want 1", rep.SampleCount)
		}
	})
}
