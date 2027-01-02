package driver

import (
	"bytes"
	"errors"
	"io"
	"os"
	"path/filepath"
	"sync/atomic"
	"testing"
)

type trackingReadCloser struct {
	r      io.Reader
	closed atomic.Bool
}

func (t *trackingReadCloser) Read(p []byte) (int, error) { return t.r.Read(p) }
func (t *trackingReadCloser) Close() error               { t.closed.Store(true); return nil }

type failingReader struct {
	data []byte
	sent bool
	err  error
}

func (f *failingReader) Read(p []byte) (int, error) {
	if !f.sent {
		f.sent = true
		n := copy(p, f.data)
		return n, nil
	}
	return 0, f.err
}

func TestSaveRequestOpenerStreamsAndCloses(t *testing.T) {
	payload := bytes.Repeat([]byte("dashcam-frame-"), 4096)
	var opened atomic.Int32
	var reader *trackingReadCloser

	r := SaveRequest{
		Name: "clip.mp4",
		MIME: "video/mp4",
		Opener: func() (io.ReadCloser, error) {
			opened.Add(1)
			reader = &trackingReadCloser{r: bytes.NewReader(payload)}
			return reader, nil
		},
	}

	dest := filepath.Join(t.TempDir(), "out.mp4")
	if err := r.SaveTo(dest); err != nil {
		t.Fatalf("SaveTo: %v", err)
	}
	if opened.Load() != 1 || reader == nil || !reader.closed.Load() {
		t.Fatalf("opened=%d closed=%v, want 1 and true", opened.Load(), reader != nil && reader.closed.Load())
	}
	got, err := os.ReadFile(dest)
	if err != nil || !bytes.Equal(got, payload) {
		t.Fatalf("saved len=%d err=%v, want %d bytes", len(got), err, len(payload))
	}

	staged, err := r.Stage(t.TempDir())
	if err != nil {
		t.Fatalf("Stage: %v", err)
	}
	defer os.RemoveAll(filepath.Dir(staged))
	if filepath.Base(staged) != "clip.mp4" {
		t.Fatalf("staged base = %q, want clip.mp4", filepath.Base(staged))
	}
	got, err = os.ReadFile(staged)
	if err != nil || !bytes.Equal(got, payload) {
		t.Fatalf("staged len=%d err=%v, want %d bytes", len(got), err, len(payload))
	}
}

func TestSaveRequestOpenerErrorsLeaveDestinationUntouched(t *testing.T) {
	dir := t.TempDir()
	dest := filepath.Join(dir, "existing.bin")
	if err := os.WriteFile(dest, []byte("original"), 0o644); err != nil {
		t.Fatal(err)
	}

	for _, tc := range []struct {
		name   string
		opener func() (io.ReadCloser, error)
	}{
		{"open error", func() (io.ReadCloser, error) { return nil, errors.New("boom") }},
		{"nil reader", func() (io.ReadCloser, error) { return nil, nil }},
		{"mid-stream read error", func() (io.ReadCloser, error) {
			return &trackingReadCloser{r: &failingReader{data: []byte("partial"), err: errors.New("usb unplugged")}}, nil
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			r := SaveRequest{Name: "existing.bin", Opener: tc.opener}
			if err := r.SaveTo(dest); err == nil {
				t.Fatal("SaveTo succeeded, want error")
			}
			got, err := os.ReadFile(dest)
			if err != nil || string(got) != "original" {
				t.Fatalf("dest = %q, %v; want untouched original", got, err)
			}
			entries, err := os.ReadDir(dir)
			if err != nil || len(entries) != 1 {
				t.Fatalf("dir entries = %v (err=%v), want only existing.bin", entries, err)
			}
		})
	}
}

func TestSaveRequestSourceURIOpenFails(t *testing.T) {
	r := SaveRequest{Name: "clip.mp4", SourceURI: "content://com.android.externalstorage.documents/tree/primary%3ADashcam/document/primary%3ADashcam%2Fclip.mp4"}
	if rc, err := r.Open(); err == nil {
		rc.Close()
		t.Fatal("Open succeeded for SourceURI, want error")
	}
}
