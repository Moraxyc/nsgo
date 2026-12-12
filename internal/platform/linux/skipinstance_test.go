//go:build linux && !android

package linux

import (
	"os"
	"testing"
	"time"

	"github.com/nsgo-dev/nsgo/internal/engine"
)

// TestSkipSingleInstanceForDevBuilds verifies that dev builds (SkipSingleInstance: true)
// neither claim the single-instance lock nor hand off to a running release or dev instance,
// while release builds keep single-instance handoff unchanged (#3991).
func TestSkipSingleInstanceForDevBuilds(t *testing.T) {
	t.Setenv("XDG_RUNTIME_DIR", privateTempDir(t))
	const id = "dev.nsgo.skip-instance-test"

	// Two overlapping dev builds with the same ID both proceed without claiming the lock.
	dev1, already1 := claimRunInstance(Options{ID: id, SkipSingleInstance: true}, engine.Launch{})
	if already1 || dev1 != nil {
		dev1.Close()
		t.Fatalf("first dev build claim = (%v, %v), want (nil, false)", dev1, already1)
	}
	dev2, already2 := claimRunInstance(Options{ID: id, SkipSingleInstance: true}, engine.Launch{})
	if already2 || dev2 != nil {
		dev2.Close()
		t.Fatalf("second dev build claim = (%v, %v), want (nil, false)", dev2, already2)
	}

	// A release build can still become the owner even after dev builds ran.
	release, already := claimRunInstance(Options{ID: id}, engine.Launch{})
	if already || release == nil {
		t.Fatalf("release claim = (%v, %v), want owner", release, already)
	}
	defer release.Close()

	got := make(chan engine.Launch, 1)
	release.SetDelivery(func(l engine.Launch) { got <- l })

	// A dev build started while the release copy runs opens independently without handing off.
	devWhileRelease, already := claimRunInstance(Options{ID: id, SkipSingleInstance: true}, engine.Launch{Files: []string{"/tmp/dev.txt"}})
	if already || devWhileRelease != nil {
		devWhileRelease.Close()
		t.Fatalf("dev claim alongside release = (%v, %v), want (nil, false)", devWhileRelease, already)
	}

	// A second release build still hands off to the running release copy.
	secondRelease, already := claimRunInstance(Options{ID: id}, engine.Launch{Files: []string{"/tmp/release.txt"}})
	if !already || secondRelease != nil {
		secondRelease.Close()
		t.Fatalf("second release claim = (%v, %v), want handoff", secondRelease, already)
	}
	select {
	case l := <-got:
		if len(l.Files) != 1 || l.Files[0] != "/tmp/release.txt" {
			t.Fatalf("release received %+v, want only /tmp/release.txt", l)
		}
	case <-time.After(time.Second):
		t.Fatal("timed out waiting for release handoff")
	}
}

// TestStrictSingleInstanceForDevBuilds verifies that with StrictSingleInstance a dev build claims the lock too: it owns the app when no copy runs, quits beside a running copy without handing it the launch, and a release build started while it runs hands off to it.
func TestStrictSingleInstanceForDevBuilds(t *testing.T) {
	t.Setenv("XDG_RUNTIME_DIR", privateTempDir(t))
	const id = "dev.nsgo.strict-instance-test"
	dev := Options{ID: id, SkipSingleInstance: true, StrictSingleInstance: true}

	owner, already := claimRunInstance(dev, engine.Launch{})
	if already || owner == nil {
		t.Fatalf("first dev build claim = (%v, %v), want owner", owner, already)
	}
	got := make(chan engine.Launch, 1)
	owner.SetDelivery(func(l engine.Launch) { got <- l })

	second, already := claimRunInstance(dev, engine.Launch{Files: []string{"/tmp/dev.txt"}})
	if !already || second != nil {
		second.Close()
		t.Fatalf("second dev build claim = (%v, %v), want already running", second, already)
	}
	select {
	case l := <-got:
		t.Fatalf("a dev build handed the running copy %+v", l)
	case <-time.After(200 * time.Millisecond):
	}

	release, already := claimRunInstance(Options{ID: id, StrictSingleInstance: true}, engine.Launch{Files: []string{"/tmp/release.txt"}})
	if !already || release != nil {
		release.Close()
		t.Fatalf("release claim beside a dev build = (%v, %v), want handoff", release, already)
	}
	select {
	case l := <-got:
		if len(l.Files) != 1 || l.Files[0] != "/tmp/release.txt" {
			t.Fatalf("dev build received %+v, want only /tmp/release.txt", l)
		}
	case <-time.After(time.Second):
		t.Fatal("timed out waiting for the release build's handoff")
	}

	owner.Close()
	again, already := claimRunInstance(dev, engine.Launch{})
	if already || again == nil {
		t.Fatalf("dev build claim after the owner closed = (%v, %v), want owner", again, already)
	}
	again.Close()
}

// TestStrictSingleInstanceRefusesWithoutLock verifies that with StrictSingleInstance a lock that cannot be taken keeps the app from starting, where the default starts it unlocked.
func TestStrictSingleInstanceRefusesWithoutLock(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("root opens the read-only lock directory")
	}
	dir := privateTempDir(t)
	t.Setenv("XDG_RUNTIME_DIR", dir)
	const id = "dev.nsgo.strict-nolock-test"
	path, err := instancePath(id, "")
	if err != nil {
		t.Fatal(err)
	}
	// A directory where the lock file goes cannot be opened for writing.
	if err := os.Mkdir(path+".lock", 0o700); err != nil {
		t.Fatal(err)
	}

	if i, already := claimRunInstance(Options{ID: id}, engine.Launch{}); already || i != nil {
		i.Close()
		t.Fatalf("default claim without a lock = (%v, %v), want (nil, false)", i, already)
	}
	if i, already := claimRunInstance(Options{ID: id, StrictSingleInstance: true}, engine.Launch{}); !already || i != nil {
		i.Close()
		t.Fatalf("strict claim without a lock = (%v, %v), want not to start", i, already)
	}
}
