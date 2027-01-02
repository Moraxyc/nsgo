//go:build android || nsgoandroidhost

package android

import (
	"encoding/binary"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/nsgo-dev/nsgo/internal/driver"
)

func TestEncodeSaveFileSourceURI(t *testing.T) {
	const uri = "content://com.android.externalstorage.documents/tree/primary%3ADashcam/document/primary%3ADashcam%2Fclip.mp4"
	for _, tc := range []struct {
		name      string
		preflight bool
		wantKind  driver.ItemKind
	}{
		{"save", false, driver.ItemSaveFile},
		{"preflight", true, driver.ItemSaveFilePreflight},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var w writer
			encode(&w, &driver.MountBatch{
				Root: 1,
				Items: []driver.MountItem{{
					Kind:  driver.ItemSaveFile,
					Count: 11,
					Payload: &driver.SaveRequest{
						SourceURI: uri,
						Preflight: tc.preflight,
						Name:      "clip.mp4",
						MIME:      "video/mp4",
					},
				}},
			}, false, nil, nil, nil, nil)
			r := reader{w.buf}
			if root := r.u32(); root != 1 {
				t.Fatalf("root = %d, want 1", root)
			}
			_ = r.byte() // layout animation
			_ = r.byte() // first
			if n := r.u32(); n != 1 {
				t.Fatalf("items = %d, want 1", n)
			}
			if kind := driver.ItemKind(r.byte()); kind != tc.wantKind {
				t.Fatalf("kind = %v, want %v", kind, tc.wantKind)
			}
			_ = r.u32() // id
			if count := r.u32(); count != 11 {
				t.Fatalf("count = %d, want 11", count)
			}
			if from := r.str(); from != uri {
				t.Fatalf("from = %q, want %q", from, uri)
			}
			if name := r.str(); name != "clip.mp4" {
				t.Fatalf("name = %q, want clip.mp4", name)
			}
			if mime := r.str(); mime != "video/mp4" {
				t.Fatalf("mime = %q, want video/mp4", mime)
			}
			if len(r.buf) != 0 {
				t.Fatalf("trailing bytes = %d, want 0", len(r.buf))
			}
		})
	}
}

func TestStageSkipsSourceURI(t *testing.T) {
	cache := t.TempDir()
	t.Setenv("NSGO_CACHE_DIR", cache)
	const uri = "content://com.android.externalstorage.documents/tree/primary%3ADashcam/document/primary%3ADashcam%2Fclip.mp4"

	s := &surface{}
	b := &driver.MountBatch{
		Items: []driver.MountItem{{
			Kind:  driver.ItemSaveFile,
			Count: 5,
			Payload: &driver.SaveRequest{
				SourceURI: uri,
				Name:      "clip.mp4",
				MIME:      "video/mp4",
			},
		}},
	}
	s.stage(0, b)
	entries, err := os.ReadDir(cache)
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 0 {
		t.Fatalf("cache dir has %d entries after staging SourceURI, want 0", len(entries))
	}
	if len(s.staged) != 0 {
		t.Fatalf("s.staged = %v, want empty", s.staged)
	}
	if got := b.Items[0].Save(); got.SourceURI != uri || got.Path != "" {
		t.Fatalf("staged item = %+v, want unchanged SourceURI and empty Path", got)
	}
}

func TestStageAsyncSaveOpener(t *testing.T) {
	cache := t.TempDir()
	t.Setenv("NSGO_CACHE_DIR", cache)

	pr, pw := io.Pipe()
	defer pr.Close()
	defer pw.Close()

	s := &surface{out: pw}
	gate := make(chan struct{})
	b := &driver.MountBatch{
		Items: []driver.MountItem{{
			Kind:  driver.ItemSaveFile,
			Count: 17,
			Payload: &driver.SaveRequest{
				Name: "stream.bin",
				MIME: "application/octet-stream",
				Opener: func() (io.ReadCloser, error) {
					<-gate
					return io.NopCloser(strings.NewReader("streamed-payload")), nil
				},
			},
		}},
	}

	// stage must return immediately without waiting for Opener.
	s.stage(0, b)
	if got := b.Items[0].Save(); got.Path != "" || got.Opener != nil {
		t.Fatalf("placeholder save item = %+v, want empty Path and nil Opener", got)
	}

	close(gate)

	// Read the follow-up msgBatch frame written by stageAsyncSave.
	var hdr [5]byte
	if _, err := io.ReadFull(pr, hdr[:]); err != nil {
		t.Fatalf("read frame header: %v", err)
	}
	if hdr[0] != msgBatch {
		t.Fatalf("msg kind = %d, want msgBatch (%d)", hdr[0], msgBatch)
	}
	size := binary.BigEndian.Uint32(hdr[1:])
	payload := make([]byte, size)
	if _, err := io.ReadFull(pr, payload); err != nil {
		t.Fatalf("read frame payload: %v", err)
	}
	r := reader{payload}
	if surfaceID := r.u32(); surfaceID != 0 {
		t.Fatalf("surface id = %d, want 0", surfaceID)
	}
	if root := r.u32(); root != 0 {
		t.Fatalf("root = %d, want 0", root)
	}
	_ = r.byte() // layout animation
	_ = r.byte() // first
	if n := r.u32(); n != 1 {
		t.Fatalf("item count = %d, want 1", n)
	}
	if kind := driver.ItemKind(r.byte()); kind != driver.ItemSaveFile {
		t.Fatalf("kind = %v, want ItemSaveFile", kind)
	}
	_ = r.u32() // node id
	if count := r.u32(); count != 17 {
		t.Fatalf("count = %d, want 17", count)
	}
	stagedPath := r.str()
	if !strings.HasPrefix(stagedPath, filepath.Join(cache, "nsgo-save")) {
		t.Fatalf("staged path = %q, want under %q", stagedPath, filepath.Join(cache, "nsgo-save"))
	}
	if got, err := os.ReadFile(stagedPath); err != nil || string(got) != "streamed-payload" {
		t.Fatalf("staged file = %q, %v; want streamed-payload", got, err)
	}
	if name := r.str(); name != "stream.bin" {
		t.Fatalf("name = %q, want stream.bin", name)
	}
	if mime := r.str(); mime != "application/octet-stream" {
		t.Fatalf("mime = %q, want application/octet-stream", mime)
	}

	s.unstage(answerKey(0, 17))
	if _, err := os.Stat(stagedPath); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("unstage left staged file behind: err=%v", err)
	}
}
