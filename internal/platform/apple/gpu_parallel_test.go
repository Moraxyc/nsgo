//go:build darwin

package apple

import (
	"fmt"
	"sync/atomic"
	"testing"
	"time"

	"github.com/ebitengine/purego/objc"
)

// TestInParallelCallsEachOnce checks that every index is served exactly once, also with fewer calls than threads.
func TestInParallelCallsEachOnce(t *testing.T) {
	for _, n := range []int{0, 1, 3, 100} {
		calls := make([]atomic.Int32, n)
		inParallel(n, func(i int) { calls[i].Add(1) })
		for i := range calls {
			if got := calls[i].Load(); got != 1 {
				t.Errorf("of %d, call %d ran %d times", n, i, got)
			}
		}
	}
}

// TestLibraryAskedForAtOnceCompilesOnce checks that pipelines made at the same time from one source share one library, and that a source that does not compile fails for each of them instead of leaving one waiting.
func TestLibraryAskedForAtOnceCompilesOnce(t *testing.T) {
	dev, devGen := retainMetalDevice()
	if dev == 0 {
		t.Skip("no Metal device available")
	}
	defer dev.Send(selRelease)
	src := fmt.Sprintf("#include <metal_stdlib>\nusing namespace metal;\nkernel void noop(device ulong* out [[buffer(0)]]) { out[0] = %dul; }\n", time.Now().UnixNano())
	libs := make([]objc.ID, 8)
	errs := make([]error, 8)
	inParallel(len(libs), func(i int) { libs[i], errs[i] = gpuGetMetalLibrary(dev, devGen, src, false) })
	for i := range libs {
		if errs[i] != nil {
			t.Fatal(errs[i])
		}
		if libs[i] != libs[0] {
			t.Errorf("request %d got a library of its own", i)
		}
		libs[i].Send(selRelease)
	}
	inParallel(len(libs), func(i int) { _, errs[i] = gpuGetMetalLibrary(dev, devGen, src+"broken", false) })
	for i, err := range errs {
		if err == nil {
			t.Errorf("request %d got a library from a source that does not compile", i)
		}
	}
	mtlLibCacheMu.Lock()
	defer mtlLibCacheMu.Unlock()
	if len(mtlLibBusy) > 0 {
		t.Errorf("%d libraries are still marked as being compiled", len(mtlLibBusy))
	}
}
