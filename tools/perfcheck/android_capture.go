package main

import (
	"bytes"
	"context"
	_ "embed"
	"errors"
	"fmt"
	"io"
	"math"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"
)

//go:embed frametimeline.sql
var frameTimelineSQLTemplate string

const defaultAndroidGalleryTestPkg = "dev.nsgo.gallery.nsgotest"

// cmdRunner executes external host commands (adb, go, trace_processor_shell)
// and is injected so Android capture orchestration is unit-tested deterministically.
type cmdRunner interface {
	Run(ctx context.Context, dir string, stdin []byte, name string, args ...string) ([]byte, error)
	LookPath(name string) (string, error)
}

type execCmdRunner struct{}

func (execCmdRunner) Run(ctx context.Context, dir string, stdin []byte, name string, args ...string) ([]byte, error) {
	cmd := exec.CommandContext(ctx, name, args...)
	if dir != "" {
		cmd.Dir = dir
	}
	if len(stdin) > 0 {
		cmd.Stdin = bytes.NewReader(stdin)
	}
	return cmd.CombinedOutput()
}

func (execCmdRunner) LookPath(name string) (string, error) {
	return exec.LookPath(name)
}

type androidCaptureOptions struct {
	BudgetsPath string
	Device      string
	Profile     string
	Workload    string
	Package     string
	OutDir      string
	Comparator  string
	DurationSec int
	UsePerfetto bool
	DryRun      bool
}

// renderPerfettoConfig returns a Perfetto textproto configuration capturing
// SurfaceFlinger FrameTimeline and Android gfx/view/sched/input ftrace events
// for the full workload duration.
func renderPerfettoConfig(durationMs int) string {
	if durationMs <= 0 {
		durationMs = 15000
	}
	return fmt.Sprintf(`duration_ms: %d
buffers {
  size_kb: 32768
  fill_policy: RING_BUFFER
}
data_sources {
  config {
    name: "android.surfaceflinger.frametimeline"
  }
}
data_sources {
  config {
    name: "linux.ftrace"
    ftrace_config {
      atrace_categories: "gfx"
      atrace_categories: "view"
      atrace_categories: "sched"
      atrace_categories: "input"
    }
  }
}
`, durationMs)
}

// renderFrameTimelineSQL populates the embedded Perfetto SQL query for pkg.
func renderFrameTimelineSQL(pkg string) string {
	escaped := strings.ReplaceAll(strings.TrimSpace(pkg), "'", "''")
	return strings.ReplaceAll(frameTimelineSQLTemplate, "{{PACKAGE}}", escaped)
}

// parseADBDevices extracts online device serials from `adb devices` output.
func parseADBDevices(out string) []string {
	var devices []string
	for line := range strings.SplitSeq(out, "\n") {
		line = strings.TrimSpace(line)
		if line == "" || strings.HasPrefix(line, "List of devices") || strings.HasPrefix(line, "*") {
			continue
		}
		fields := strings.Fields(line)
		if len(fields) >= 2 && fields[1] == "device" {
			devices = append(devices, fields[0])
		}
	}
	return devices
}

var (
	reRenderFrameRate = regexp.MustCompile(`(?i)(?:mActiveRenderFrameRate|renderFrameRate|activeRefreshRate)\s*[:=]\s*([0-9]+(?:\.[0-9]+)?)`)
	reModeFps         = regexp.MustCompile(`(?i)activeMode\s*=\s*\{[^}]*fps=([0-9]+(?:\.[0-9]+)?)`)
	reDisplayInfoFps  = regexp.MustCompile(`(?i)fps\s*=\s*([0-9]+(?:\.[0-9]+)?)`)
)

// parseAndroidRefreshRate reads the active display refresh rate (Hz) from
// `adb shell dumpsys display` output across Android 11-16 formats.
func parseAndroidRefreshRate(out string) (float64, bool) {
	for _, re := range []*regexp.Regexp{reRenderFrameRate, reModeFps, reDisplayInfoFps} {
		if m := re.FindStringSubmatch(out); len(m) == 2 {
			if v, err := strconv.ParseFloat(m[1], 64); err == nil && v >= 24 && v <= 480 {
				return v, true
			}
		}
	}
	return 0, false
}

func runAndroidCapture(ctx context.Context, root string, opts androidCaptureOptions, runner cmdRunner, out io.Writer) error {
	if opts.BudgetsPath == "" {
		opts.BudgetsPath = defaultBudgetsPath
	}
	if opts.Profile == "" {
		opts.Profile = "android-device-120hz"
	}
	if opts.Workload == "" {
		opts.Workload = "list-variable-fling"
	}
	manifest, err := readBudgets(root, opts.BudgetsPath)
	if err != nil {
		return err
	}
	prof, okP := manifest.Profiles[opts.Profile]
	if !okP {
		return fmt.Errorf("unknown profile %q in %s", opts.Profile, opts.BudgetsPath)
	}
	if prof.OS != "android" {
		return fmt.Errorf("profile %q is for os=%q, not android", opts.Profile, prof.OS)
	}
	wk, okW := manifest.Workloads[opts.Workload]
	if !okW {
		return fmt.Errorf("unknown workload %q in %s", opts.Workload, opts.BudgetsPath)
	}
	durationSec := opts.DurationSec
	if durationSec <= 0 {
		durationSec = wk.DurationSeconds
		if durationSec <= 0 {
			durationSec = 10
		}
	}
	pkg := strings.TrimSpace(opts.Package)
	if pkg == "" {
		if opts.Comparator != "" {
			return fmt.Errorf("-package is required when capturing comparator %q", opts.Comparator)
		}
		pkg = defaultAndroidGalleryTestPkg
	}

	perfettoMs := (durationSec + wk.WarmupSeconds + 5) * 1000
	perfettoCfg := renderPerfettoConfig(perfettoMs)
	sqlText := renderFrameTimelineSQL(pkg)

	if opts.DryRun {
		serial := opts.Device
		if serial == "" {
			serial = "<serial>"
		}
		fmt.Fprintf(out, "# Android %.0f Hz capture plan (%s / %s)\n", prof.RefreshHz, opts.Profile, opts.Workload)
		fmt.Fprintf(out, "# Nominal frame budget: %.2f ms (1000 / %.0f Hz)\n", refreshPeriodMs(prof.RefreshHz), prof.RefreshHz)
		fmt.Fprintf(out, "# Target package: %s\n\n", pkg)
		fmt.Fprintf(out, "# 1. Verify connected device refresh rate matches %.0f Hz:\n", prof.RefreshHz)
		fmt.Fprintf(out, "adb -s %s shell dumpsys display | grep -E 'mActiveRenderFrameRate|renderFrameRate|activeMode'\n\n", serial)
		fmt.Fprintf(out, "# 2. Reset gfxinfo framestats buffer:\n")
		fmt.Fprintf(out, "adb -s %s shell dumpsys gfxinfo %s reset\n\n", serial, pkg)
		if opts.UsePerfetto {
			fmt.Fprintf(out, "# 3. Start Perfetto FrameTimeline trace (duration %d ms):\n", perfettoMs)
			fmt.Fprintf(out, "adb -s %s shell perfetto --txt -c - -o /data/misc/perfetto-traces/nsgo-%s.pftrace <<'EOF'\n%sEOF\n\n", serial, opts.Workload, perfettoCfg)
		}
		if opts.Comparator == "" {
			fmt.Fprintf(out, "# 4. Run NSGo fixed variable-height fling/reversal workload:\n")
			fmt.Fprintf(out, "go tool nsgo test -target android -device %s -fps -env NSGO_GALLERY_PERF=1 -run '^%s$' %s\n\n", serial, wk.Test, wk.Package)
		} else {
			fmt.Fprintf(out, "# 4. Run comparator %q fast fling + reversal gesture sequence via adb input swipe on %s\n\n", opts.Comparator, pkg)
		}
		fmt.Fprintf(out, "# 5. Collect dumpsys gfxinfo framestats:\n")
		fmt.Fprintf(out, "adb -s %s shell dumpsys gfxinfo %s framestats\n\n", serial, pkg)
		if opts.UsePerfetto {
			fmt.Fprintf(out, "# 6. Export Perfetto FrameTimeline CSV with tools/perfcheck/frametimeline.sql:\n")
			fmt.Fprintf(out, "trace_processor_shell nsgo-%s.pftrace -Q frametimeline.sql > frametimeline.csv\n", opts.Workload)
		}
		return nil
	}

	if _, err := runner.LookPath("adb"); err != nil {
		return fmt.Errorf("adb not found in PATH: %w", err)
	}
	serial := opts.Device
	if serial == "" {
		rawDevs, err := runner.Run(ctx, root, nil, "adb", "devices")
		if err != nil {
			return fmt.Errorf("adb devices: %w\n%s", err, strings.TrimSpace(string(rawDevs)))
		}
		devs := parseADBDevices(string(rawDevs))
		if len(devs) == 0 {
			return errors.New("no online Android device attached (adb devices returned none); connect a physical 60/120 Hz Android phone or pass -dry-run to inspect the capture commands")
		}
		if len(devs) > 1 {
			return fmt.Errorf("multiple Android devices attached (%s); pass -device <serial>", strings.Join(devs, ", "))
		}
		serial = devs[0]
	}

	// Verify active display refresh rate against the chosen profile before running.
	dispOut, err := runner.Run(ctx, root, nil, "adb", "-s", serial, "shell", "dumpsys", "display")
	if err != nil {
		return fmt.Errorf("read Android display refresh rate: %w\n%s", err, strings.TrimSpace(string(dispOut)))
	}
	if actualHz, ok := parseAndroidRefreshRate(string(dispOut)); ok {
		tol := math.Max(1.0, prof.RefreshHz*0.05)
		if math.Abs(actualHz-prof.RefreshHz) > tol {
			return fmt.Errorf("connected device %s active refresh rate is %.1f Hz, but profile %q requires %.0f Hz (lock display refresh rate on the device or choose the matching profile)",
				serial, actualHz, opts.Profile, prof.RefreshHz)
		}
	}

	modelOut, _ := runner.Run(ctx, root, nil, "adb", "-s", serial, "shell", "getprop", "ro.product.model")
	hardware := strings.TrimSpace(string(modelOut))
	if hardware == "" {
		hardware = serial
	}

	outDir := opts.OutDir
	if outDir == "" {
		outDir = filepath.Join(os.TempDir(), fmt.Sprintf("nsgo-android-perf-%s-%d", opts.Profile, time.Now().Unix()))
	}
	if err := os.MkdirAll(outDir, 0o755); err != nil {
		return fmt.Errorf("create output directory %s: %w", outDir, err)
	}
	if err := os.WriteFile(filepath.Join(outDir, "perfetto.pbtxt"), []byte(perfettoCfg), 0o644); err != nil {
		return err
	}
	if err := os.WriteFile(filepath.Join(outDir, "frametimeline.sql"), []byte(sqlText), 0o644); err != nil {
		return err
	}

	// Reset gfxinfo ring buffer before starting the workload.
	_, _ = runner.Run(ctx, root, nil, "adb", "-s", serial, "shell", "dumpsys", "gfxinfo", pkg, "reset")

	// Start Perfetto trace concurrently when requested.
	var (
		perfettoDone chan error
		remoteTrace  = fmt.Sprintf("/data/misc/perfetto-traces/nsgo-%s.pftrace", opts.Workload)
		localTrace   = filepath.Join(outDir, "perfetto.pftrace")
		perfettoErr  error
	)
	if opts.UsePerfetto {
		perfettoDone = make(chan error, 1)
		go func() {
			_, runErr := runner.Run(ctx, root, []byte(perfettoCfg),
				"adb", "-s", serial, "shell", "perfetto", "--txt", "-c", "-", "-o", remoteTrace)
			perfettoDone <- runErr
		}()
	}

	var nsgoLog []byte
	if opts.Comparator == "" {
		nsgoLog, err = runner.Run(ctx, root, nil,
			"go", "tool", "nsgo", "test",
			"-target", "android",
			"-device", serial,
			"-fps",
			"-env", "NSGO_GALLERY_PERF=1",
			"-run", "^"+wk.Test+"$",
			wk.Package,
		)
		if writeErr := os.WriteFile(filepath.Join(outDir, "nsgo-fps.log"), nsgoLog, 0o644); writeErr != nil {
			return writeErr
		}
		if err != nil {
			if perfettoDone != nil {
				<-perfettoDone
			}
			return fmt.Errorf("run %s on %s: %w\n%s", wk.Test, serial, err, strings.TrimSpace(string(nsgoLog)))
		}
	} else {
		// Drive fast downward flings, rapid direction reversals, and upward flings
		// on a comparator app (RecyclerView or NSH) installed on the device.
		gestures := [][]string{
			// fling-down
			{"540", "1600", "540", "400", "120"},
			{"540", "1600", "540", "400", "120"},
			{"540", "1600", "540", "400", "120"},
			// reversal
			{"540", "400", "540", "1600", "110"},
			{"540", "1600", "540", "400", "110"},
			{"540", "400", "540", "1600", "110"},
			{"540", "1600", "540", "400", "110"},
			// fling-up
			{"540", "400", "540", "1600", "120"},
			{"540", "400", "540", "1600", "120"},
			{"540", "400", "540", "1600", "120"},
		}
		for _, g := range gestures {
			args := append([]string{"-s", serial, "shell", "input", "swipe"}, g...)
			if swOut, swErr := runner.Run(ctx, root, nil, "adb", args...); swErr != nil {
				if perfettoDone != nil {
					<-perfettoDone
				}
				return fmt.Errorf("comparator swipe: %w\n%s", swErr, strings.TrimSpace(string(swOut)))
			}
		}
	}

	gfxRaw, err := runner.Run(ctx, root, nil, "adb", "-s", serial, "shell", "dumpsys", "gfxinfo", pkg, "framestats")
	if err != nil {
		if perfettoDone != nil {
			<-perfettoDone
		}
		return fmt.Errorf("collect dumpsys gfxinfo: %w\n%s", err, strings.TrimSpace(string(gfxRaw)))
	}
	if err := os.WriteFile(filepath.Join(outDir, "gfxinfo.txt"), gfxRaw, 0o644); err != nil {
		return err
	}

	var traceRep *Report
	if perfettoDone != nil {
		perfettoErr = <-perfettoDone
		if perfettoErr == nil {
			if _, pullErr := runner.Run(ctx, root, nil, "adb", "-s", serial, "pull", remoteTrace, localTrace); pullErr == nil {
				if _, tpErr := runner.LookPath("trace_processor_shell"); tpErr == nil {
					csvRaw, qErr := runner.Run(ctx, root, nil, "trace_processor_shell", localTrace, "-Q", filepath.Join(outDir, "frametimeline.sql"))
					if qErr == nil && len(bytes.TrimSpace(csvRaw)) > 0 {
						_ = os.WriteFile(filepath.Join(outDir, "frametimeline.csv"), csvRaw, 0o644)
						if rep, parseErr := ingestFrameTimeline(csvRaw, opts.Profile, opts.Workload, prof.RefreshHz); parseErr == nil {
							rep.Hardware = hardware
							rep.Comparator = opts.Comparator
							rep.GeneratedAt = time.Now().UTC().Format(time.RFC3339)
							traceRep = rep
							_ = writeReportJSON(filepath.Join(outDir, "frametimeline.json"), rep)
						}
					}
				}
			}
		}
	}

	gfxRep, gfxErr := ingestAndroidGfxInfo(gfxRaw, opts.Profile, opts.Workload, prof.RefreshHz, durationSec)
	if gfxErr == nil {
		gfxRep.Hardware = hardware
		gfxRep.Comparator = opts.Comparator
		gfxRep.GeneratedAt = time.Now().UTC().Format(time.RFC3339)
		_ = writeReportJSON(filepath.Join(outDir, "gfxinfo.json"), gfxRep)
		if traceRep == nil {
			traceRep = gfxRep
		}
	}

	var nsgoRep *Report
	if opts.Comparator == "" {
		nsgoRep, err = ingestNSGoFPSLog(nsgoLog, opts.Profile, opts.Workload, wk.Mark, prof.RefreshHz)
		if err != nil {
			return fmt.Errorf("ingest nsgo-fps log: %w", err)
		}
		nsgoRep.Hardware = hardware
		nsgoRep.GeneratedAt = time.Now().UTC().Format(time.RFC3339)
		if err := writeReportJSON(filepath.Join(outDir, "nsgo.json"), nsgoRep); err != nil {
			return err
		}
	}

	var primaryRep *Report
	switch {
	case traceRep != nil && nsgoRep != nil:
		combined, mergeErr := MergeAndroidReports(traceRep, nsgoRep)
		if mergeErr != nil {
			return fmt.Errorf("merge trace and nsgo-fps reports: %w", mergeErr)
		}
		if err := writeReportJSON(filepath.Join(outDir, "combined.json"), combined); err != nil {
			return err
		}
		primaryRep = combined
	case traceRep != nil:
		primaryRep = traceRep
	case nsgoRep != nil:
		primaryRep = nsgoRep
	default:
		return fmt.Errorf("failed to parse Android capture output (gfxinfo: %v)", gfxErr)
	}

	eval, err := EvaluateWithOptions(manifest, primaryRep, EvaluateOptions{AllowMissing: true, AllowPartial: true})
	if err != nil {
		return err
	}
	var md bytes.Buffer
	formatEvaluationMarkdown(&md, eval)
	_ = os.WriteFile(filepath.Join(outDir, "summary.md"), md.Bytes(), 0o644)

	fmt.Fprintf(out, "captured Android %s/%s on %s (%s) -> %s\n", opts.Profile, opts.Workload, hardware, primaryRep.SourceFormat, outDir)
	if perfettoErr != nil {
		fmt.Fprintf(out, "note: perfetto capture did not complete (%v); fell back to %s\n", perfettoErr, primaryRep.SourceFormat)
	}
	_, _ = io.Copy(out, &md)
	return nil
}
