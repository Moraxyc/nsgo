//go:build android

package android

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/nsgo-dev/nsgo/internal/driver"
)

func TestEncodeSaveVideoUsesItemSaveVideo(t *testing.T) {
	const contentURI = "content://com.android.externalstorage.documents/tree/primary%3AMovies/document/primary%3AMovies%2Ftake.mp4"
	for _, tc := range []struct {
		name     string
		req      driver.SaveRequest
		wantKind driver.ItemKind
		wantFrom string
	}{
		{
			name:     "file",
			req:      driver.SaveRequest{Path: "/tmp/a.mp4", Name: "a.mp4", MIME: "video/mp4"},
			wantKind: driver.ItemSaveFile,
			wantFrom: "/tmp/a.mp4",
		},
		{
			name:     "video path",
			req:      driver.SaveRequest{Video: true, Path: "/tmp/a.mp4", Name: "a.mp4", MIME: "video/mp4"},
			wantKind: driver.ItemSaveVideo,
			wantFrom: "/tmp/a.mp4",
		},
		{
			name:     "video source uri",
			req:      driver.SaveRequest{Video: true, Path: "/tmp/ignored.mp4", SourceURI: contentURI, Name: "take.mp4", MIME: "video/mp4"},
			wantKind: driver.ItemSaveVideo,
			wantFrom: contentURI,
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var w writer
			encode(&w, &driver.MountBatch{
				Root: 1,
				Items: []driver.MountItem{{
					Kind:    driver.ItemSaveFile,
					Count:   11,
					Payload: &tc.req,
				}},
			}, false, nil, nil, nil, nil)
			r := reader{w.buf}
			if root := r.u32(); root != 1 {
				t.Fatalf("root = %d, want 1", root)
			}
			_ = r.byte() // layout animation
			_ = r.byte() // first
			if n := r.u32(); n != 1 {
				t.Fatalf("item count = %d, want 1", n)
			}
			if kind := driver.ItemKind(r.byte()); kind != tc.wantKind {
				t.Fatalf("encoded kind = %v, want %v", kind, tc.wantKind)
			}
			_ = r.u32() // id
			if count := r.u32(); count != 11 {
				t.Fatalf("encoded count = %d, want 11", count)
			}
			if from := r.str(); from != tc.wantFrom {
				t.Fatalf("encoded from = %q, want %q", from, tc.wantFrom)
			}
			if name := r.str(); name != tc.req.Name {
				t.Fatalf("encoded name = %q, want %q", name, tc.req.Name)
			}
			if mime := r.str(); mime != tc.req.MIME {
				t.Fatalf("encoded mime = %q, want %q", mime, tc.req.MIME)
			}
			if len(r.buf) != 0 {
				t.Fatalf("trailing payload = %d bytes, want 0", len(r.buf))
			}
		})
	}
}

func TestStageSkipsSaveVideoSourceURI(t *testing.T) {
	t.Setenv("NSGO_CACHE_DIR", t.TempDir())
	s := &surface{}
	const contentURI = "content://provider/video/9"
	batch := &driver.MountBatch{
		Root: 1,
		Items: []driver.MountItem{
			{
				Kind:    driver.ItemSaveFile,
				Count:   1,
				Payload: &driver.SaveRequest{Video: true, SourceURI: contentURI, Name: "clip.mp4", MIME: "video/mp4"},
			},
			{
				Kind:    driver.ItemSaveFile,
				Count:   2,
				Payload: &driver.SaveRequest{Video: true, Name: "bytes.mp4", MIME: "video/mp4", Data: []byte("ftyp")},
			},
		},
	}
	s.stage(1, batch)
	if got := batch.Items[0].Save(); got.Path != "" || got.SourceURI != contentURI {
		t.Fatalf("source URI item staged unexpectedly: %+v", got)
	}
	bytesReq := batch.Items[1].Save()
	if bytesReq.Path == "" {
		t.Fatal("byte-backed video save was not staged")
	}
	if _, err := os.Stat(bytesReq.Path); err != nil {
		t.Fatalf("staged video file missing: %v", err)
	}
	if filepath.Base(bytesReq.Path) != "bytes.mp4" {
		t.Fatalf("staged filename = %q, want bytes.mp4", filepath.Base(bytesReq.Path))
	}
	s.unstage(answerKey(1, 2))
	if _, err := os.Stat(bytesReq.Path); !os.IsNotExist(err) {
		t.Fatalf("staged video file still exists after unstage: %v", err)
	}
}
