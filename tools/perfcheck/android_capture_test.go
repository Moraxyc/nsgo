package main

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func repoRoot(t *testing.T) string {
	t.Helper()
	return filepath.Join("..", "..")
}

// fakeCmdRunner mocks external adb / go / trace_processor_shell invocations
// using synthetic test fixtures so capture-android is verified without hardware.
type fakeCmdRunner struct {
	available map[string]bool
	handler   func(name string, args []string, stdin []byte) ([]byte, error)
	calls     []string
}

func (f *fakeCmdRunner) LookPath(name string) (string, error) {
	if f.available != nil && !f.available[name] {
		return "", errors.New("not found: " + name)
	}
	return "/usr/bin/" + name, nil
}

func (f *fakeCmdRunner) Run(_ context.Context, _ string, stdin []byte, name string, args ...string) ([]byte, error) {
	f.calls = append(f.calls, name+" "+strings.Join(args, " "))
	if f.handler == nil {
		return nil, nil
	}
	return f.handler(name, args, stdin)
}

// syntheticFrameTimelineCSV returns a synthetic FrameTimeline CSV fixture at
// refreshHz with deterministic frame intervals, Java UI, and GPU stage times.
// Test fixture only — never real hardware data.
func syntheticFrameTimelineCSV(count int, refreshHz float64) []byte {
	periodNs := int64(1e9 / refreshHz)
	var b strings.Builder
	b.WriteString("vsync_id,intended_vsync_ns,actual_start_ns,actual_end_ns,present_time_ns,deadline_ns,jank_type,phase,java_ui_ms,gpu_ms\n")
	phases := []string{"fling-down", "reversal", "fling-up"}
	base := int64(1_000_000_000)
	for i := range count {
		intended := base + int64(i)*periodNs
		// Keep synthetic fixture well within budget (3.1 ms at 120 Hz, 4.8 ms at 60 Hz).
		workNs := int64(2_800_000)
		javaMs, gpuMs := 1.7, 1.1
		if refreshHz <= 65 {
			workNs = int64(4_600_000)
			javaMs, gpuMs = 2.8, 1.8
		}
		end := intended + workNs
		deadline := intended + periodNs
		phase := phases[(i*len(phases))/count]
		fmt.Fprintf(&b, "%d,%d,%d,%d,%d,%d,None,%s,%.2f,%.2f\n",
			100+i, intended, intended, end, end, deadline, phase, javaMs, gpuMs)
	}
	return []byte(b.String())
}

// syntheticGfxInfoText returns a synthetic dumpsys gfxinfo framestats fixture.
// Test fixture only — never real hardware data.
func syntheticGfxInfoText(count int, refreshHz float64) []byte {
	periodNs := int64(1e9 / refreshHz)
	var b strings.Builder
	b.WriteString("Applications Graphics Acceleration Info:\n")
	b.WriteString("dev.nsgo.gallery.nsgotest/dev.oneo.nsgo.NsgoActivity/android.view.ViewRootImpl@1 (visibility=0)\n")
	b.WriteString("---PROFILEDATA---\n")
	b.WriteString("Flags,IntendedVsync,Vsync,OldestInputEvent,NewestInputEvent,HandleInputStart,AnimationStart,PerformTraversalsStart,DrawStart,SyncQueued,SyncStart,IssueDrawCommandsStart,SwapBuffers,FrameCompleted,DequeueBufferDuration,QueueBufferDuration,GpuCompleted,DisplayPresentTime\n")
	base := int64(5_000_000_000)
	for i := range count {
		intended := base + int64(i)*periodNs
		oldestIn := intended - 1_500_000
		handleIn := intended + 100_000
		syncQ := intended + 2_400_000
		issueStart := intended + 2_600_000
		completed := intended + 4_200_000
		gpuDone := intended + 4_500_000
		present := intended + periodNs
		fmt.Fprintf(&b, "0,%d,%d,%d,%d,%d,%d,%d,%d,%d,%d,%d,%d,%d,10000,10000,%d,%d\n",
			intended, intended, oldestIn, oldestIn, handleIn, handleIn+100_000, handleIn+500_000, handleIn+1_000_000,
			syncQ, syncQ+100_000, issueStart, completed-200_000, completed, gpuDone, present)
	}
	b.WriteString("---PROFILEDATA---\n")
	return []byte(b.String())
}

// syntheticNSGoFPSLog returns a synthetic nsgo test -fps log covering all three
// list-variable-fling phases. Test fixture only — never real hardware data.
func syntheticNSGoFPSLog(refreshHz float64) []byte {
	period := refreshPeriodMs(refreshHz)
	return []byte(fmt.Sprintf(`=== RUN   TestPerfVariableHeightListFling
nsgo: perf mark list-variable-fling:fling-down
nsgo: perf fps %.1f frame 2.1ms p50 2.0ms p95 3.8ms p99 5.0ms max 5.8ms interval p50 %.2fms p95 %.2fms p99 %.2fms jitter p95 0.4ms dropped 0.0%% commits 58.0/s app 0.5ms core 1.0ms items 32 latency 0.4ms p95 0.7ms text round trip 0.3ms p95 0.6ms engine 22.0%% gc 1.2/s pause p95 0.8ms p99 1.4ms cpu 62.0%% memory 118.4MB
nsgo: perf mark list-variable-fling:reversal
nsgo: perf fps %.1f frame 2.4ms p50 2.3ms p95 4.2ms p99 5.5ms max 6.1ms interval p50 %.2fms p95 %.2fms p99 %.2fms jitter p95 0.6ms dropped 0.0%% commits 60.0/s app 0.6ms core 1.1ms items 44 latency 0.5ms p95 0.8ms text round trip 0.3ms p95 0.7ms engine 26.0%% gc 1.5/s pause p95 0.9ms p99 1.6ms cpu 68.0%% memory 122.1MB
nsgo: perf mark list-variable-fling:fling-up
nsgo: perf fps %.1f frame 2.0ms p50 1.9ms p95 3.6ms p99 4.8ms max 5.4ms interval p50 %.2fms p95 %.2fms p99 %.2fms jitter p95 0.4ms dropped 0.0%% commits 56.0/s app 0.5ms core 0.9ms items 30 latency 0.4ms p95 0.7ms text round trip 0.2ms p95 0.5ms engine 21.0%% gc 1.1/s pause p95 0.7ms p99 1.3ms cpu 60.0%% memory 120.0MB
nsgo: perf mark -
--- PASS: TestPerfVariableHeightListFling (10.12s)
`,
		refreshHz, period, period+0.4, period+0.8,
		refreshHz, period, period+0.6, period+1.1,
		refreshHz, period, period+0.4, period+0.7))
}

func TestParseADBDevicesAndRefreshRate(t *testing.T) {
	devs := parseADBDevices(`List of devices attached
* daemon not running; starting now at tcp:5037
* daemon started successfully
R5CX1234567	device usb:1-1 product:caiman model:Pixel_9_Pro
emulator-5554	offline
ABC999	unauthorized
ZYX7654321	device
`)
	if len(devs) != 2 || devs[0] != "R5CX1234567" || devs[1] != "ZYX7654321" {
		t.Fatalf("parseADBDevices = %v, want [R5CX1234567 ZYX7654321]", devs)
	}

	cases := []struct {
		name string
		in   string
		want float64
		ok   bool
	}{
		{"activeRenderFrameRate120", "  mActiveRenderFrameRate=120.00001\n", 120.00001, true},
		{"renderFrameRate60", "  renderFrameRate 60.0\n  fps=60.0\n", 60.0, true},
		{"activeModeFps120", "  activeMode={id=2, width=1280, height=2856, fps=120.00001}\n", 120.00001, true},
		{"missing", "no display info here", 0, false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got, ok := parseAndroidRefreshRate(tc.in)
			if ok != tc.ok {
				t.Fatalf("ok = %v, want %v (got=%v)", ok, tc.ok, got)
			}
			if ok && (got < tc.want-0.01 || got > tc.want+0.01) {
				t.Fatalf("got = %v, want %v", got, tc.want)
			}
		})
	}
}

func TestRenderFrameTimelineSQLAndPerfettoConfig(t *testing.T) {
	sql := renderFrameTimelineSQL("dev.nsgo.gallery.nsgotest")
	if strings.Contains(sql, "{{PACKAGE}}") {
		t.Fatal("rendered SQL still contains {{PACKAGE}} placeholder")
	}
	for _, col := range []string{
		"vsync_id", "intended_vsync_ns", "actual_start_ns", "actual_end_ns",
		"present_time_ns", "deadline_ns", "jank_type", "java_ui_ms", "gpu_ms",
		"actual_frame_timeline_slice", "expected_frame_timeline_slice",
		"Choreographer#doFrame", "RenderThread",
	} {
		if !strings.Contains(sql, col) {
			t.Errorf("frametimeline.sql missing %q", col)
		}
	}

	// Single quotes in package names must be SQL-escaped.
	escaped := renderFrameTimelineSQL("bad'pkg")
	if !strings.Contains(escaped, "'bad''pkg'") {
		t.Errorf("single quote was not escaped in SQL: %s", escaped)
	}

	cfg := renderPerfettoConfig(16000)
	for _, want := range []string{
		"duration_ms: 16000",
		`name: "android.surfaceflinger.frametimeline"`,
		`name: "linux.ftrace"`,
		`atrace_categories: "gfx"`,
	} {
		if !strings.Contains(cfg, want) {
			t.Errorf("perfetto config missing %q", want)
		}
	}
}

func TestMergeAndroidReportsAndStrictBudgetCheck(t *testing.T) {
	manifest, err := readBudgets(repoRoot(t), defaultBudgetsPath)
	if err != nil {
		t.Fatal(err)
	}

	for _, tc := range []struct {
		profile string
		hz      float64
	}{
		{"android-device-60hz", 60},
		{"android-device-120hz", 120},
	} {
		t.Run(tc.profile, func(t *testing.T) {
			traceRep, err := ingestFrameTimeline(syntheticFrameTimelineCSV(300, tc.hz), tc.profile, "list-variable-fling", tc.hz)
			if err != nil {
				t.Fatalf("ingestFrameTimeline: %v", err)
			}
			nsgoRep, err := ingestNSGoFPSLog(syntheticNSGoFPSLog(tc.hz), tc.profile, "list-variable-fling", "list-variable-fling", tc.hz)
			if err != nil {
				t.Fatalf("ingestNSGoFPSLog: %v", err)
			}

			combined, err := MergeAndroidReports(traceRep, nsgoRep)
			if err != nil {
				t.Fatalf("MergeAndroidReports: %v", err)
			}
			if combined.SourceFormat != "android-combined" {
				t.Fatalf("source_format = %q, want android-combined", combined.SourceFormat)
			}
			// Must contain all 4 stages: Go engine, pipe IPC, Java UI, GPU.
			st := combined.Metrics.StageTimeMs
			if st.Engine == nil || st.IPC == nil || st.NativeRender == nil || st.GPU == nil {
				t.Fatalf("combined stage_time_ms incomplete: %+v", st)
			}
			for _, phase := range []string{"fling-down", "reversal", "fling-up"} {
				pm, ok := combined.Phases[phase]
				if !ok {
					t.Fatalf("missing merged phase %q", phase)
				}
				if pm.StageTimeMs.Engine == nil || pm.StageTimeMs.NativeRender == nil || pm.StageTimeMs.GPU == nil {
					t.Fatalf("phase %q missing merged stages: %+v", phase, pm.StageTimeMs)
				}
			}

			res, err := Evaluate(manifest, combined)
			if err != nil {
				t.Fatalf("Evaluate(combined): %v", err)
			}
			if !res.Passed {
				t.Fatalf("Evaluate(combined) failed: failed=%d missingExpected=%d checks=%+v notMeasured=%+v",
					res.FailedCount, res.MissingExpectedCount, res.Checks, res.NotMeasured)
			}
		})
	}

	// Mismatched profiles must be rejected.
	r60, _ := ingestFrameTimeline(syntheticFrameTimelineCSV(60, 60), "android-device-60hz", "list-variable-fling", 60)
	r120, _ := ingestNSGoFPSLog(syntheticNSGoFPSLog(120), "android-device-120hz", "list-variable-fling", "list-variable-fling", 120)
	if _, err := MergeAndroidReports(r60, r120); err == nil {
		t.Fatal("expected error merging mismatched profiles")
	}
}

func TestMergeCLI(t *testing.T) {
	dir := t.TempDir()
	tracePath := filepath.Join(dir, "trace.json")
	nsgoPath := filepath.Join(dir, "nsgo.json")
	outPath := filepath.Join(dir, "combined.json")

	traceRep, err := ingestFrameTimeline(syntheticFrameTimelineCSV(180, 120), "android-device-120hz", "list-variable-fling", 120)
	if err != nil {
		t.Fatal(err)
	}
	nsgoRep, err := ingestNSGoFPSLog(syntheticNSGoFPSLog(120), "android-device-120hz", "list-variable-fling", "list-variable-fling", 120)
	if err != nil {
		t.Fatal(err)
	}
	if err := writeReportJSON(tracePath, traceRep); err != nil {
		t.Fatal(err)
	}
	if err := writeReportJSON(nsgoPath, nsgoRep); err != nil {
		t.Fatal(err)
	}

	var out bytes.Buffer
	if err := run(repoRoot(t), []string{"merge", "-trace", tracePath, "-nsgo", nsgoPath, "-out", outPath}, &out); err != nil {
		t.Fatalf("perfcheck merge: %v", err)
	}
	if !strings.Contains(out.String(), "android-combined") {
		t.Fatalf("unexpected merge output: %s", out.String())
	}

	out.Reset()
	if err := run(repoRoot(t), []string{"check", "-report", outPath, "-format", "markdown"}, &out); err != nil {
		t.Fatalf("perfcheck check on merged report failed: %v\n%s", err, out.String())
	}
}

func TestCaptureAndroidDryRun(t *testing.T) {
	for _, profile := range []string{"android-device-60hz", "android-device-120hz"} {
		t.Run(profile, func(t *testing.T) {
			var out bytes.Buffer
			err := run(repoRoot(t), []string{
				"capture-android",
				"-profile", profile,
				"-workload", "list-variable-fling",
				"-device", "TESTSERIAL",
				"-dry-run",
			}, &out)
			if err != nil {
				t.Fatalf("capture-android -dry-run: %v", err)
			}
			got := out.String()
			for _, want := range []string{
				"TestPerfVariableHeightListFling",
				"dumpsys gfxinfo dev.nsgo.gallery.nsgotest framestats",
				"android.surfaceflinger.frametimeline",
				"trace_processor_shell",
			} {
				if !strings.Contains(got, want) {
					t.Errorf("dry-run output missing %q:\n%s", want, got)
				}
			}
		})
	}
}

func TestCaptureAndroidMockedEndToEnd120HzAnd60Hz(t *testing.T) {
	root := repoRoot(t)

	t.Run("120hz-perfetto-combined", func(t *testing.T) {
		outDir := t.TempDir()
		runner := &fakeCmdRunner{
			available: map[string]bool{"adb": true, "trace_processor_shell": true},
			handler: func(name string, args []string, _ []byte) ([]byte, error) {
				joined := strings.Join(args, " ")
				switch {
				case name == "adb" && joined == "devices":
					return []byte("List of devices attached\nPIXEL10\tdevice\n"), nil
				case name == "adb" && strings.Contains(joined, "dumpsys display"):
					return []byte("  mActiveRenderFrameRate=120.0\n"), nil
				case name == "adb" && strings.Contains(joined, "ro.product.model"):
					return []byte("Synthetic Fixture Phone\n"), nil
				case name == "adb" && strings.Contains(joined, "dumpsys gfxinfo") && strings.Contains(joined, "framestats"):
					return syntheticGfxInfoText(120, 120), nil
				case name == "adb" && strings.Contains(joined, "pull"):
					local := args[len(args)-1]
					_ = os.WriteFile(local, []byte("synthetic-pftrace"), 0o644)
					return []byte("1 file pulled"), nil
				case name == "go":
					return syntheticNSGoFPSLog(120), nil
				case name == "trace_processor_shell":
					return syntheticFrameTimelineCSV(600, 120), nil
				default:
					return nil, nil
				}
			},
		}

		var out bytes.Buffer
		err := runAndroidCapture(context.Background(), root, androidCaptureOptions{
			Profile:     "android-device-120hz",
			Workload:    "list-variable-fling",
			OutDir:      outDir,
			UsePerfetto: true,
		}, runner, &out)
		if err != nil {
			t.Fatalf("runAndroidCapture 120Hz: %v", err)
		}
		for _, file := range []string{"perfetto.pbtxt", "frametimeline.sql", "nsgo-fps.log", "gfxinfo.txt", "frametimeline.csv", "frametimeline.json", "nsgo.json", "combined.json", "summary.md"} {
			if _, err := os.Stat(filepath.Join(outDir, file)); err != nil {
				t.Errorf("expected capture artifact %s: %v", file, err)
			}
		}
		rep, err := readReportJSON(filepath.Join(outDir, "combined.json"))
		if err != nil {
			t.Fatalf("read combined.json: %v", err)
		}
		if rep.SourceFormat != "android-combined" || rep.Partial {
			t.Fatalf("combined report format=%q partial=%v, want android-combined partial=false", rep.SourceFormat, rep.Partial)
		}
		if rep.Metrics.StageTimeMs.Engine == nil || rep.Metrics.StageTimeMs.IPC == nil || rep.Metrics.StageTimeMs.NativeRender == nil || rep.Metrics.StageTimeMs.GPU == nil {
			t.Fatalf("combined report missing 4-stage breakdown: %+v", rep.Metrics.StageTimeMs)
		}
	})

	t.Run("60hz-gfxinfo-fallback-marks-partial", func(t *testing.T) {
		outDir := t.TempDir()
		runner := &fakeCmdRunner{
			available: map[string]bool{"adb": true, "trace_processor_shell": false},
			handler: func(name string, args []string, _ []byte) ([]byte, error) {
				joined := strings.Join(args, " ")
				switch {
				case name == "adb" && joined == "devices":
					return []byte("List of devices attached\nPIXEL60\tdevice\n"), nil
				case name == "adb" && strings.Contains(joined, "dumpsys display"):
					return []byte("  activeMode={id=1, fps=60.0}\n"), nil
				case name == "adb" && strings.Contains(joined, "perfetto"):
					return nil, errors.New("perfetto permission denied")
				case name == "adb" && strings.Contains(joined, "dumpsys gfxinfo") && strings.Contains(joined, "framestats"):
					return syntheticGfxInfoText(120, 60), nil
				case name == "go":
					return syntheticNSGoFPSLog(60), nil
				default:
					return nil, nil
				}
			},
		}

		var out bytes.Buffer
		err := runAndroidCapture(context.Background(), root, androidCaptureOptions{
			Profile:     "android-device-60hz",
			Workload:    "list-variable-fling",
			OutDir:      outDir,
			UsePerfetto: true,
		}, runner, &out)
		if err != nil {
			t.Fatalf("runAndroidCapture 60Hz fallback: %v", err)
		}
		rep, err := readReportJSON(filepath.Join(outDir, "combined.json"))
		if err != nil {
			t.Fatalf("read combined.json: %v", err)
		}
		// 120 frames vs 600 expected (10s @ 60Hz) must propagate partial=true honestly.
		if !rep.Partial {
			t.Fatal("expected gfxinfo fallback combined report to be marked partial=true")
		}
	})

	t.Run("refresh-rate-mismatch-fails", func(t *testing.T) {
		runner := &fakeCmdRunner{
			available: map[string]bool{"adb": true},
			handler: func(name string, args []string, _ []byte) ([]byte, error) {
				joined := strings.Join(args, " ")
				if name == "adb" && joined == "devices" {
					return []byte("List of devices attached\nDEV60\tdevice\n"), nil
				}
				if name == "adb" && strings.Contains(joined, "dumpsys display") {
					return []byte("  mActiveRenderFrameRate=60.0\n"), nil
				}
				return nil, nil
			},
		}
		var out bytes.Buffer
		err := runAndroidCapture(context.Background(), root, androidCaptureOptions{
			Profile:  "android-device-120hz",
			Workload: "list-variable-fling",
		}, runner, &out)
		if err == nil || !strings.Contains(err.Error(), "60.0 Hz") {
			t.Fatalf("expected refresh rate mismatch error, got %v", err)
		}
	})

	t.Run("no-device-fails-clearly", func(t *testing.T) {
		runner := &fakeCmdRunner{
			available: map[string]bool{"adb": true},
			handler: func(_ string, _ []string, _ []byte) ([]byte, error) {
				return []byte("List of devices attached\n\n"), nil
			},
		}
		var out bytes.Buffer
		err := runAndroidCapture(context.Background(), root, androidCaptureOptions{
			Profile:  "android-device-120hz",
			Workload: "list-variable-fling",
		}, runner, &out)
		if err == nil || !strings.Contains(err.Error(), "no online Android device attached") {
			t.Fatalf("expected no-device error, got %v", err)
		}
	})
}
