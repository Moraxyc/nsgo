//go:build android || nsgoandroidhost

package android

import (
	"testing"

	"github.com/nsgo-dev/nsgo/internal/driver"
)

// TestSelectionCountNeedsItsRuntime checks that only a runtime that reads the count gets one.
func TestSelectionCountNeedsItsRuntime(t *testing.T) {
	size := func(counts bool) int {
		w := writer{selectionCount: counts}
		b := driver.MountBatch{Items: []driver.MountItem{{Kind: driver.ItemSelection, ID: 7, Selection: driver.TextRange{Start: 1, End: 2}, Count: 3}}}
		encode(&w, &b, false, nil, nil, nil, nil)
		return len(w.buf)
	}
	if with, without := size(true), size(false); with != without+4 {
		t.Errorf("%d bytes with the count and %d without", with, without)
	}
}
