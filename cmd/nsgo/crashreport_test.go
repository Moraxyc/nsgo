package main

import (
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
)

// A crash report's summary says why the process ended and names the frames of the thread that crashed alone.
func TestCrashReportShowsTheCrashedThread(t *testing.T) {
	data, err := os.ReadFile("testdata/crashreport.ips")
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	started := time.Now().Add(-time.Second) // Linux dates a file by its last clock tick, which can come before now
	path := filepath.Join(dir, "Fixture-2026-12-28-100000.ips")
	if err := os.WriteFile(path, data, 0o600); err != nil {
		t.Fatal(err)
	}
	// One of another process, and one still being written.
	for name, body := range map[string]string{"A.ips": "{}\n{\"pid\": 1}\n", "B.ips": "{}\n{\"pid\": 4242,", "C.ips": "{}"} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	r := findCrashReport(dir, 4242, started)
	if r == nil {
		t.Fatal("the report was not found")
	}
	var out strings.Builder
	r.write(&out)
	want := "the crash report " + path + `:
    EXC_BAD_ACCESS (SIGILL) KERN_PROTECTION_FAILURE at 0x000000016b5fffe0
    SIGNAL Illegal instruction: 4
    libsystem_c.dylib: a fixture message
    thread 1 (com.apple.main-thread) crashed at:
      0 UIKitCore -[UIView layoutSubviews] + 12
      1 Fixture 0x5678
      2 Fixture main.main + 4 (main.go:7)
`
	if out.String() != want {
		t.Errorf("the report reads\n%s\nwant\n%s", out.String(), want)
	}

	// A process that had the ID before left its report earlier.
	old := started.Add(-time.Hour)
	if err := os.Chtimes(path, old, old); err != nil {
		t.Fatal(err)
	}
	if r := findCrashReport(dir, 4242, started); r != nil {
		t.Error("an earlier process's report was found")
	}
}

// An overflowed stack shows what repeats and what began it, and an uncaught exception where it was thrown.
func TestCrashReportCutsADeepStack(t *testing.T) {
	r := &crashReport{ExceptionFrames: []crashFrame{{Symbol: "objc_exception_throw"}}, Threads: []crashThread{{}}}
	const cut = 7
	for i := range crashFramesInner + cut + crashFramesOuter {
		r.Threads[0].Frames = append(r.Threads[0].Frames, crashFrame{Symbol: fmt.Sprintf("f%d", i)})
	}
	var out strings.Builder
	r.write(&out)
	got := out.String()
	for _, want := range []string{"the exception was thrown at:\n      0 ? objc_exception_throw + 0\n", " f99 + 0\n        … 7 more frames …\n", " f107 + 0\n", " f146 + 0\n"} {
		if !strings.Contains(got, want) {
			t.Errorf("the report lacks %q:\n%s", want, got)
		}
	}
	if strings.Contains(got, " f100 ") || strings.Contains(got, " f106 ") {
		t.Errorf("the report has frames it says it leaves out:\n%s", got)
	}
}

// A function that calls itself until the stack overflows shows once, with how often.
func TestCrashReportFoldsRecursion(t *testing.T) {
	frames := append([]crashFrame{{Symbol: "leaf"}}, slices.Repeat([]crashFrame{{Symbol: "itself", SymbolOffset: 88}}, 500)...)
	var out strings.Builder
	(&crashReport{}).writeFrames(&out, append(frames, crashFrame{Symbol: "main"}))
	if want := "      0 ? leaf + 0\n      1 ? itself + 88 … 500 times in a row\n    501 ? main + 0\n"; out.String() != want {
		t.Errorf("the frames read\n%s\nwant\n%s", out.String(), want)
	}
}

// A simulator app that ends by a signal has its crash report shown, which the system writes a moment later.
func TestSimulatorTestShowsTheCrashReport(t *testing.T) {
	reports := t.TempDir()
	simulatorXcrun(t, `printf 'nsgo-test-start %s\n=== RUN   TestCrash\n' "$SIMCTL_CHILD_NSGO_TEST_RUN"
(sleep 1; printf '{}\n{"pid": %s, "exception": {"signal": "SIGILL"}}' $$ > '`+reports+`/Fixture.ips') > /dev/null 2>&1 &
kill -ILL $$
`, "")
	var out strings.Builder
	s := simulatorTest{udid: "simulator", id: "dev.nsgo.test", timeout: 30 * time.Second, crashReports: reports, crashWait: 30 * time.Second}
	_, err := s.run(t.Context(), nil, nil, &out)
	if err == nil || !strings.Contains(err.Error(), "without its exit code") || !strings.Contains(out.String(), "    SIGILL\n") {
		t.Errorf("err=%v, output:\n%s", err, out.String())
	}
}
