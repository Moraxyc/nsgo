package main

import (
	"context"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"
)

// TestAndroidBackgroundRefresh starts a packaged app once, then makes JobScheduler start and stop a new Go process without the activity.
func TestAndroidBackgroundRefresh(t *testing.T) {
	if os.Getenv("NSGO_ANDROID_E2E") != "1" {
		t.Skip("set NSGO_ANDROID_E2E=1 to run tests on an Android device")
	}
	ctx := t.Context()
	d, err := adbDevice(ctx, os.Getenv("NSGO_ANDROID_DEVICE"))
	if err != nil {
		t.Fatal(err)
	}
	sdk, err := d.output(ctx, "shell", "getprop", "ro.build.version.sdk")
	if err != nil {
		t.Fatal(err)
	}
	api, err := strconv.Atoi(strings.TrimSpace(sdk))
	if err != nil {
		t.Fatal(err)
	}
	if api < 33 {
		t.Skip("cmd activity stop-app requires Android 13")
	}
	arch, err := d.goarch(ctx)
	if err != nil {
		t.Fatal(err)
	}
	keyOnNSGo(t, "android/arm64", "testdata/androidbackground")
	p, err := load(filepath.Join("..", "..", "testdata", "androidbackground"))
	if err != nil {
		t.Fatal(err)
	}
	p = testProject(p)
	p.devAutomation = true // Make the fixture debuggable so run-as can read its private files.
	apk, err := buildAndroidAPK(ctx, p, t.TempDir(), arch)
	if err != nil {
		t.Fatal(err)
	}
	run := func(args ...string) {
		t.Helper()
		if err := d.run(ctx, args...); err != nil {
			t.Fatal(err)
		}
	}
	run("install", apk)
	t.Cleanup(func() {
		cleanup, cancel := context.WithTimeout(context.Background(), 15*time.Second)
		defer cancel()
		if err := d.run(cleanup, "uninstall", p.ID); err != nil {
			t.Error(err)
		}
	})
	if err := d.prepareTestScreen(ctx); err != nil {
		t.Fatal(err)
	}
	read := func(name string) string {
		t.Helper()
		wait, cancel := context.WithTimeout(ctx, 30*time.Second)
		defer cancel()
		var err error
		for wait.Err() == nil {
			var value string
			value, err = d.output(wait, "shell", "run-as", p.ID, "cat", "files/"+name)
			if err == nil && strings.TrimSpace(value) != "" {
				return strings.TrimSpace(value)
			}
			time.Sleep(200 * time.Millisecond)
		}
		t.Fatalf("no %s record from the app: %v", name, err)
		return ""
	}
	run("shell", "am", "start", "-W", "-n", p.ID+androidComponent)
	first := read("scheduled")
	if _, err := strconv.Atoi(first); err != nil {
		t.Fatalf("scheduling failed: %s", first)
	}
	hosts, err := d.output(ctx, "shell", "pidof", p.ID)
	if err != nil {
		t.Fatal(err)
	}
	old := append(strings.Fields(hosts), first)
	// Android's Task Manager stop removes the activity and its process but keeps scheduled jobs. A force-stop would cancel them too.
	run("shell", "cmd", "activity", "stop-app", p.ID)
	// Only the processes of the activity have to go: the scheduler may already have started the app again for the job's first period, which then is the run below.
	for deadline := time.Now().Add(30 * time.Second); ; time.Sleep(500 * time.Millisecond) {
		pids, err := d.output(ctx, "shell", "ps", "-A", "-o", "PID")
		if err != nil {
			t.Fatal(err)
		}
		left := slices.DeleteFunc(strings.Fields(pids), func(pid string) bool { return !slices.Contains(old, pid) })
		if len(left) == 0 {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("the foreground app did not exit: %v of its processes %v still run", left, old)
		}
	}
	job := []string{p.ID, "1853056882"}
	if api >= 34 {
		job = append([]string{"-n", "dev.oneo.nsgo"}, job...)
	}
	run(append([]string{"shell", "cmd", "jobscheduler", "run", "-f"}, job...)...)
	second := read("started")
	if _, err := strconv.Atoi(second); err != nil || second == first {
		t.Fatalf("refresh PID %q, want a new Go process after %s", second, first)
	}
	run(append([]string{"shell", "cmd", "jobscheduler", "timeout"}, job...)...)
	if got := read("stopped"); got != second+" "+context.Canceled.Error() {
		t.Fatalf("stopped refresh context: %q", got)
	}
	t.Logf("JobScheduler started Go PID %s after PID %s exited and cancelled its context", second, first)
}
