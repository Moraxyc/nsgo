//go:build windows

package windows

import (
	"testing"
	"time"

	"github.com/nsgo-dev/nsgo/internal/engine"
)

// TestSkipSingleInstanceForDevBuilds verifies that dev builds (SkipSingleInstance: true)
// neither claim the single-instance lock nor hand off to a running release or dev instance,
// while release builds keep single-instance handoff unchanged (#3991).
func TestSkipSingleInstanceForDevBuilds(t *testing.T) {
	id := "dev.nsgo.skip-instance-test-" + t.TempDir()

	// Two overlapping dev builds with the same ID both proceed without claiming the lock.
	dev1, already1, err1 := claimRunInstance(Options{ID: id, SkipSingleInstance: true}, launch{})
	if err1 != nil || already1 || dev1 != nil {
		dev1.close()
		t.Fatalf("first dev build claim = (%v, %v, %v), want (nil, false, nil)", dev1, already1, err1)
	}
	dev2, already2, err2 := claimRunInstance(Options{ID: id, SkipSingleInstance: true}, launch{})
	if err2 != nil || already2 || dev2 != nil {
		dev2.close()
		t.Fatalf("second dev build claim = (%v, %v, %v), want (nil, false, nil)", dev2, already2, err2)
	}

	// A release build can still become the owner even after dev builds ran.
	release, already, err := claimRunInstance(Options{ID: id}, launch{})
	if err != nil || already || release == nil {
		t.Fatalf("release claim = (%v, %v, %v), want owner", release, already, err)
	}
	defer release.close()

	got := make(chan launch, 1)
	release.setDelivery(func(l launch) { got <- l })

	// A dev build started while the release copy runs opens independently without handing off.
	devWhileRelease, already, err := claimRunInstance(Options{ID: id, SkipSingleInstance: true}, launch{Files: []string{`C:\dev.txt`}})
	if err != nil || already || devWhileRelease != nil {
		devWhileRelease.close()
		t.Fatalf("dev claim alongside release = (%v, %v, %v), want (nil, false, nil)", devWhileRelease, already, err)
	}

	// A second release build still hands off to the running release copy.
	secondRelease, already, err := claimRunInstance(Options{ID: id}, launch{Files: []string{`C:\release.txt`}})
	if err != nil || !already || secondRelease != nil {
		secondRelease.close()
		t.Fatalf("second release claim = (%v, %v, %v), want handoff", secondRelease, already, err)
	}
	select {
	case l := <-got:
		if len(l.Files) != 1 || l.Files[0] != `C:\release.txt` {
			t.Fatalf("release received %+v, want only C:\\release.txt", l)
		}
	case <-time.After(deliveryWait):
		t.Fatal("timed out waiting for release handoff")
	}
}

// TestStrictSingleInstanceForDevBuilds verifies that with StrictSingleInstance a dev build claims the lock too: it owns the app when no copy runs, quits beside a running copy without handing it the launch, and a release build started while it runs hands off to it.
func TestStrictSingleInstanceForDevBuilds(t *testing.T) {
	id := "dev.nsgo.strict-instance-test-" + t.TempDir()
	dev := Options{ID: id, SkipSingleInstance: true, StrictSingleInstance: true}

	owner, already, err := claimRunInstance(dev, launch{})
	if err != nil || already || owner == nil {
		t.Fatalf("first dev build claim = (%v, %v, %v), want owner", owner, already, err)
	}
	got := make(chan launch, 1)
	owner.setDelivery(func(l launch) { got <- l })

	second, already, err := claimRunInstance(dev, launch{Launch: engine.Launch{Files: []string{`C:\dev.txt`}}})
	if err == nil || !already || second != nil {
		second.close()
		t.Fatalf("second dev build claim = (%v, %v, %v), want already running with a reason", second, already, err)
	}
	select {
	case l := <-got:
		t.Fatalf("a dev build handed the running copy %+v", l)
	case <-time.After(200 * time.Millisecond):
	}

	release, already, err := claimRunInstance(Options{ID: id, StrictSingleInstance: true}, launch{Launch: engine.Launch{Files: []string{`C:\release.txt`}}})
	if err != nil || !already || release != nil {
		release.close()
		t.Fatalf("release claim beside a dev build = (%v, %v, %v), want handoff", release, already, err)
	}
	select {
	case l := <-got:
		if len(l.Files) != 1 || l.Files[0] != `C:\release.txt` {
			t.Fatalf("dev build received %+v, want only C:\\release.txt", l)
		}
	case <-time.After(time.Second):
		t.Fatal("timed out waiting for the release build's handoff")
	}
	owner.close()
}
