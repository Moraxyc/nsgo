//go:build android || nsgoandroidhost

package android

import (
	"testing"

	"github.com/nsgo-dev/nsgo/internal/driver"
)

// TestFrameContinuesOnTheWire checks that a frame that goes on with its view's motion says so to a runtime that reads it, and carries no transition to an older one, which places the view.
func TestFrameContinuesOnTheWire(t *testing.T) {
	for _, reads := range []bool{false, true} {
		w := writer{layoutContinue: reads}
		encode(&w, &driver.MountBatch{Root: 1, Items: []driver.MountItem{{Kind: driver.ItemFrame, ID: 9, Payload: driver.LayoutContinue{}}}}, false, nil, nil, nil, nil)
		want := byte(0)
		if reads {
			want = frameContinues
		}
		if got := w.buf[len(w.buf)-1]; got != want {
			t.Errorf("reads %v: the frame's transition is %d, want %d", reads, got, want)
		}
	}
}
