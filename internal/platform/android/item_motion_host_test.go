//go:build android || nsgoandroidhost

package android

import (
	"bytes"
	"testing"
	"time"

	"github.com/nsgo-dev/nsgo/internal/driver"
)

// TestItemMotionOnTheWire checks that inserts, deletes and matches end with their transition for a runtime that reads it, and that an older one gets a layout animation for the whole batch in front instead, whose Update moves no frame the items move by themselves.
func TestItemMotionOnTheWire(t *testing.T) {
	transition := func(tr *driver.LayoutTransition) []byte {
		var w writer
		writeLayoutTransition(&w, tr)
		return w.buf
	}
	tr := &driver.LayoutTransition{Curve: driver.LayoutLinear, Duration: time.Second}
	keyboard := &driver.LayoutTransition{Curve: driver.LayoutKeyboard, Duration: 250 * time.Millisecond}
	for _, c := range []struct {
		name string
		item driver.MountItem
		old  *driver.LayoutAnimation
		ends bool // whether the item ends with its transition for an older runtime too
	}{
		{"insert", driver.MountItem{Kind: driver.ItemInsert, ID: 9, Parent: 1, Payload: tr}, &driver.LayoutAnimation{Create: tr}, false},
		{"delete", driver.MountItem{Kind: driver.ItemDelete, ID: 9, Payload: tr}, &driver.LayoutAnimation{Delete: tr}, false},
		{"match", driver.MountItem{Kind: driver.ItemMatch, ID: 9, Before: 8, Payload: tr}, &driver.LayoutAnimation{Update: tr}, false},
		{"frame", driver.MountItem{Kind: driver.ItemFrame, ID: 9, Payload: tr}, nil, true},
		{"frame with the keyboard", driver.MountItem{Kind: driver.ItemFrame, ID: 9, Payload: keyboard}, &driver.LayoutAnimation{Update: keyboard}, true},
		{"insert at once", driver.MountItem{Kind: driver.ItemInsert, ID: 9, Parent: 1}, nil, false},
	} {
		for _, reads := range []bool{false, true} {
			w := writer{itemMotion: reads}
			encode(&w, &driver.MountBatch{Root: 1, Items: []driver.MountItem{c.item}}, false, nil, nil, nil, nil)
			var head writer
			head.u32(1)
			if reads {
				writeLayoutAnimation(&head, nil)
			} else {
				writeLayoutAnimation(&head, c.old)
			}
			if !bytes.HasPrefix(w.buf, head.buf) {
				t.Errorf("%s, reads %v: the batch starts with % x, want % x", c.name, reads, w.buf[:min(len(w.buf), len(head.buf))], head.buf)
			}
			rest, end := w.buf[len(head.buf):], transition(c.item.Transition())
			if got := bytes.HasSuffix(rest, end); got != (reads || c.ends) && len(end) > 1 {
				t.Errorf("%s, reads %v: ends with its transition %v", c.name, reads, got)
			}
		}
	}
}
