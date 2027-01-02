//go:build android || nsgoandroidhost

package android

import (
	"slices"
	"testing"

	"github.com/nsgo-dev/nsgo/internal/driver"
)

// TestEncodePickMediaAsksForThePhotoPicker reads a media pick as Java does:
// a file pick of the media types whose limit carries pickFilesMedia, which a
// pick of files does not.
func TestEncodePickMediaAsksForThePhotoPicker(t *testing.T) {
	media := func(kind driver.MediaKind) driver.MountItem {
		return driver.NewPickMediaItem(9, &driver.MediaRequest{Limit: 20, Kind: kind})
	}
	for _, tc := range []struct {
		name  string
		item  driver.MountItem
		limit uint32
		types []string
	}{
		{"photos and videos", media(driver.MediaAll), 20 | pickFilesMedia, []string{"image/*", "video/*"}},
		{"photos", media(driver.MediaImages), 20 | pickFilesMedia, []string{"image/*"}},
		{"videos", media(driver.MediaVideos), 20 | pickFilesMedia, []string{"video/*"}},
		{"unlimited media", driver.NewPickMediaItem(9, &driver.MediaRequest{Kind: driver.MediaAll}), (pickFilesMedia - 1) | pickFilesMedia, []string{"image/*", "video/*"}},
		{"files", driver.NewPickFilesItem(9, &driver.FilesRequest{Limit: 20, Types: []string{"image/*"}}), 20, []string{"image/*"}},
		{"unlimited files", driver.NewPickFilesItem(9, &driver.FilesRequest{Types: []string{"application/pdf"}}), pickFilesMedia - 1, []string{"application/pdf", ".pdf"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var w writer
			encode(&w, &driver.MountBatch{Root: 1, Items: []driver.MountItem{tc.item}}, false, nil, nil, nil, nil)
			r := reader{w.buf}
			_ = r.u32()  // root
			_ = r.byte() // layout animation
			_ = r.byte() // first
			if n := r.u32(); n != 1 {
				t.Fatalf("item count = %d, want 1", n)
			}
			if kind := driver.ItemKind(r.byte()); kind != driver.ItemPickFiles {
				t.Fatalf("encoded kind = %v, want %v", kind, driver.ItemPickFiles)
			}
			_ = r.u32() // id
			if count := r.u32(); count != 9 {
				t.Fatalf("encoded count = %d, want 9", count)
			}
			if limit := r.u32(); limit != tc.limit {
				t.Fatalf("encoded limit = %#x, want %#x", limit, tc.limit)
			}
			types := make([]string, r.u32())
			for i := range types {
				types[i] = r.str()
			}
			if !slices.Equal(types, tc.types) {
				t.Fatalf("encoded types = %q, want %q", types, tc.types)
			}
			if len(r.buf) != 0 {
				t.Fatalf("trailing payload = %d bytes, want 0", len(r.buf))
			}
		})
	}
}
