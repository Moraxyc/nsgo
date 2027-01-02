//go:build ios && nsgotest

package watchos

import (
	"testing"
	"time"

	"github.com/ebitengine/purego/objc"

	"github.com/nsgo-dev/nsgo/internal/platform/apple"
)

func isMainThread() bool {
	return objc.Send[bool](objc.ID(apple.Class("NSThread")), objc.RegisterName("isMainThread"))
}

// TestNativeBackgroundTimeHolds exercises real NSProcessInfo expiring
// activities on watchOS: each hold runs its block off the main thread until
// released, duplicate IDs do not start another activity, close clears
// remaining holds, and a closed surface ignores new holds.
func TestNativeBackgroundTimeHolds(t *testing.T) {
	granted := make(chan bool, 4)
	returned := make(chan struct{}, 4)

	var surf surface
	surf.backgroundTime.grace = 50 * time.Millisecond
	surf.backgroundTime.start = func(reason string, fn func(bool)) {
		startNSProcessInfoExpiringActivity(reason, func(expired bool) {
			if !expired {
				granted <- !isMainThread()
			}
			fn(expired)
			if !expired {
				returned <- struct{}{}
			}
		})
	}

	onMainSync(func() {
		surf.holdBackgroundTime(1, "one")
		surf.holdBackgroundTime(1, "one again")
	})

	select {
	case offMain := <-granted:
		if !offMain {
			t.Fatal("performExpiringActivityWithReason:usingBlock: ran on the main thread")
		}
	case <-time.After(5 * time.Second):
		t.Fatal("NSProcessInfo did not invoke expiring activity block")
	}

	if got := surf.backgroundTime.activeCount(); got != 1 {
		t.Fatalf("active holds after duplicate ID = %d, want 1", got)
	}

	onMainSync(func() {
		surf.holdBackgroundTime(2, "two")
	})
	select {
	case offMain := <-granted:
		if !offMain {
			t.Fatal("second expiring activity ran on the main thread")
		}
	case <-time.After(5 * time.Second):
		t.Fatal("NSProcessInfo did not invoke second expiring activity block")
	}

	onMainSync(func() {
		surf.releaseBackgroundTime(1)
		surf.releaseBackgroundTime(1)
	})
	select {
	case <-returned:
	case <-time.After(5 * time.Second):
		t.Fatal("first expiring activity did not return after release")
	}
	if got := surf.backgroundTime.activeCount(); got != 1 {
		t.Fatalf("active holds after releasing first = %d, want 1", got)
	}

	onMainSync(func() {
		surf.close()
	})
	select {
	case <-returned:
	case <-time.After(5 * time.Second):
		t.Fatal("second expiring activity did not return on close")
	}
	if got := surf.backgroundTime.activeCount(); got != 0 {
		t.Fatalf("active holds after close = %d, want 0", got)
	}

	onMainSync(func() {
		surf.holdBackgroundTime(3, "three")
	})
	if got := surf.backgroundTime.activeCount(); got != 0 {
		t.Fatalf("closed surface took %d holds, want 0", got)
	}
}
