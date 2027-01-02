//go:build android || nsgoandroidhost

package android

import (
	"bytes"
	"math"
	"testing"

	"github.com/nsgo-dev/nsgo/internal/driver"
)

// The pickers hand Java the extensions with the types, which it cannot look up otherwise.
func TestPickersSendExtensions(t *testing.T) {
	w := &writer{}
	encode(w, &driver.MountBatch{Items: []driver.MountItem{driver.NewPickFilesItem(1, &driver.FilesRequest{Types: []string{".csv"}})}}, false, nil, nil, nil, nil)
	want := &writer{}
	want.u32(2)
	want.str("text/csv")
	want.str(".csv")
	if !bytes.Contains(w.buf, want.buf) {
		t.Error("the batch does not hold text/csv followed by .csv")
	}
}

// Java's limits start at 1, so no limit reaches it as the largest limit clear of pickFilesMedia, and a folder pick's limit leaves the flags in its word alone.
func TestPickersSendLimits(t *testing.T) {
	sent := func(items ...driver.MountItem) []byte {
		w := &writer{}
		encode(w, &driver.MountBatch{Items: items}, false, nil, nil, nil, nil)
		return w.buf
	}
	word := func(n uint32) []byte {
		w := &writer{}
		w.u32(7) // the pick's number
		w.u32(n)
		return w.buf
	}
	const maxLimit = pickFilesMedia - 1
	for limit, want := range map[int]uint32{0: maxLimit, 1: 1, 150: 150, math.MaxInt32: maxLimit} {
		if want&pickFilesMedia != 0 {
			t.Fatalf("limit %d encoded as %#x collides with pickFilesMedia", limit, want)
		}
		if !bytes.Contains(sent(driver.NewPickFilesItem(7, &driver.FilesRequest{Limit: limit})), word(want)) {
			t.Errorf("a file pick of %d does not send %#x", limit, want)
		}
		if !bytes.Contains(sent(driver.NewPickMediaItem(7, &driver.MediaRequest{Limit: limit})), word(want|pickFilesMedia)) {
			t.Errorf("a media pick of %d does not send %#x", limit, want|pickFilesMedia)
		}
		if !bytes.Contains(sent(driver.MountItem{Kind: driver.ItemPickDirectories, Count: 7, Payload: &driver.DirectoriesRequest{Limit: limit}}), word(1)) {
			t.Errorf("a folder pick of %d sends flags it did not ask for", limit)
		}
	}
}
