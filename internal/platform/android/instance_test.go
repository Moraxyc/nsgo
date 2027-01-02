package android

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/nsgo-dev/nsgo/internal/testhost"
)

// waitBriefly shortens how long a strict claim retries a held lock, so tests that expect a refusal do not wait out the default.
func waitBriefly(t *testing.T) {
	t.Helper()
	old := strictInstanceWait
	strictInstanceWait = 100 * time.Millisecond
	t.Cleanup(func() { strictInstanceWait = old })
}

func TestClaimStrictInstanceSingleOwner(t *testing.T) {
	waitBriefly(t)
	dir1 := t.TempDir()
	dir2 := t.TempDir()

	lock1, ok := claimStrictInstance(dir1)
	if !ok || lock1 == nil {
		t.Fatalf("first claimStrictInstance(%q) = (%v, %v), want owner", dir1, lock1, ok)
	}
	defer lock1.Close()

	// A second claim on the same data directory must be refused while the first holds it.
	if lockDup, ok := claimStrictInstance(dir1); ok || lockDup != nil {
		lockDup.Close()
		t.Fatalf("second claimStrictInstance(%q) = (%v, %v), want refused", dir1, lockDup, ok)
	}

	// A separate data directory (as an embedded host configures) can run concurrently.
	lock2, ok := claimStrictInstance(dir2)
	if !ok || lock2 == nil {
		t.Fatalf("claimStrictInstance(%q) = (%v, %v), want independent owner", dir2, lock2, ok)
	}
	lock2.Close()

	// Closing the owner releases the lock for the next process (and Close is idempotent).
	lock1.Close()
	lock1.Close()

	lockAgain, ok := claimStrictInstance(dir1)
	if !ok || lockAgain == nil {
		t.Fatalf("claimStrictInstance(%q) after release = (%v, %v), want owner", dir1, lockAgain, ok)
	}
	lockAgain.Close()
}

func TestClaimStrictInstanceRefusesWithoutLock(t *testing.T) {
	waitBriefly(t)
	if lock, ok := claimStrictInstance(""); ok || lock != nil {
		lock.Close()
		t.Fatalf("claimStrictInstance(empty) = (%v, %v), want refused", lock, ok)
	}

	dir := t.TempDir()
	// A directory at the lock file path cannot be opened for writing.
	if err := os.Mkdir(filepath.Join(dir, instanceLockFile), 0o700); err != nil {
		t.Fatal(err)
	}
	if lock, ok := claimStrictInstance(dir); ok || lock != nil {
		lock.Close()
		t.Fatalf("claimStrictInstance(blocked) = (%v, %v), want refused", lock, ok)
	}
}

// TestClaimStrictInstanceWaitsOutHandoff checks that a claim made while the previous process still holds the lock, as when NsgoEngine.startExclusive starts the next process before the system has reaped the forcibly killed one, takes the lock once it is released instead of refusing to start.
func TestClaimStrictInstanceWaitsOutHandoff(t *testing.T) {
	old := strictInstanceWait
	strictInstanceWait = 10 * time.Second
	t.Cleanup(func() { strictInstanceWait = old })
	dir := t.TempDir()
	previous, ok := claimStrictInstance(dir)
	if !ok {
		t.Fatalf("claimStrictInstance(%q) refused, want owner", dir)
	}
	released := make(chan struct{})
	go func() {
		time.Sleep(300 * time.Millisecond)
		previous.Close()
		close(released)
	}()
	start := time.Now()
	next, ok := claimStrictInstance(dir)
	if !ok {
		t.Fatalf("claimStrictInstance(%q) refused after %v while the previous owner released its lock", dir, time.Since(start))
	}
	next.Close()
	select {
	case <-released:
	default:
		t.Fatal("claimStrictInstance took the lock before the previous owner released it")
	}
}

func TestClaimStrictInstanceAcrossProcesses(t *testing.T) {
	waitBriefly(t)
	dir := t.TempDir()
	readyFile := filepath.Join(dir, "ready")

	cmd := exec.CommandContext(t.Context(), os.Args[0], "-test.run=^TestStrictInstanceHelperProcess$")
	cmd.Env = append(os.Environ(),
		"NSGO_STRICT_LOCK_HELPER=1",
		"NSGO_STRICT_LOCK_DIR="+dir,
		"NSGO_STRICT_LOCK_READY="+readyFile,
		// Without this the helper also starts the device's test host, which ends it with 1 when it finds its standard input closed first.
		"NSGO_TEST_TARGET=",
	)
	stdin, err := cmd.StdinPipe()
	if err != nil {
		t.Fatal(err)
	}
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	defer func() {
		_ = stdin.Close()
		_ = cmd.Process.Kill()
		_ = cmd.Wait()
	}()

	deadline := time.Now().Add(5 * time.Second)
	for {
		if _, err := os.Stat(readyFile); err == nil {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("timed out waiting for helper process to acquire lock")
		}
		time.Sleep(10 * time.Millisecond)
	}

	if lock, ok := claimStrictInstance(dir); ok || lock != nil {
		lock.Close()
		t.Fatalf("claimStrictInstance(%q) while child holds lock = (%v, %v), want refused", dir, lock, ok)
	}

	_ = stdin.Close()
	if err := cmd.Wait(); err != nil {
		t.Fatalf("helper process exited with %v", err)
	}

	lock, ok := claimStrictInstance(dir)
	if !ok || lock == nil {
		t.Fatalf("claimStrictInstance(%q) after child exit = (%v, %v), want owner", dir, lock, ok)
	}
	lock.Close()
}

func TestStrictInstanceHelperProcess(t *testing.T) {
	if os.Getenv("NSGO_STRICT_LOCK_HELPER") != "1" {
		return
	}
	dir := os.Getenv("NSGO_STRICT_LOCK_DIR")
	ready := os.Getenv("NSGO_STRICT_LOCK_READY")
	lock, ok := claimStrictInstance(dir)
	if !ok || lock == nil {
		t.Fatalf("helper failed to claim lock in %q", dir)
	}
	defer lock.Close()
	if err := os.WriteFile(ready, []byte("ok"), 0o600); err != nil {
		t.Fatal(err)
	}
	var buf [1]byte
	_, _ = os.Stdin.Read(buf[:])
}

func TestAndroidEngineLifecycleSerialization(t *testing.T) {
	runJavaEngineCheck(t, "EngineLifecycleCheck")
}

func TestStandaloneJavaEngineSerializationWiring(t *testing.T) {
	testhost.RequireSource(t)
	read := func(name string) string {
		data, err := os.ReadFile(filepath.Join("java", "dev", "oneo", "nsgo", name))
		if err != nil {
			t.Fatal(err)
		}
		return string(data)
	}
	activity := read("NsgoActivity.java")
	for _, want := range []string{"view.setStandalone(true)", "handOffForReplacement()", "stopForReplacement()"} {
		if !strings.Contains(activity, want) {
			t.Errorf("NsgoActivity.java missing %q", want)
		}
	}
	view := read("NsgoView.java")
	for _, want := range []string{"synchronized (NsgoEngine.startLock)", "engine.startExclusive(builder)", "engine.start(builder)"} {
		if !strings.Contains(view, want) {
			t.Errorf("NsgoView.java missing %q", want)
		}
	}
	bg := read("BackgroundRefreshService.java")
	for _, want := range []string{"synchronized (NsgoEngine.startLock)", "engine.startExclusive("} {
		if !strings.Contains(bg, want) {
			t.Errorf("BackgroundRefreshService.java missing %q", want)
		}
	}
}
