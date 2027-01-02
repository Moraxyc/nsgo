//go:build android && nsgotest

package android

import (
	"bytes"
	"encoding/binary"
	"io"
	"net/http"
	"net/http/httptest"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/nsgo-dev/nsgo/core"
)

// stalledVideo is a test's playing video, with what changes it on the UI thread's side.
type stalledVideo struct {
	surface *testSurface
	post    func(func())
	ref     *core.Ref
	source  *core.Signal[string]
	paused  *core.Signal[bool]
	rate    *core.Signal[float32]
	height  *core.Signal[core.Points]
	loads   *atomic.Int32
	reports *atomic.Int32
	frames  *atomic.Int32 // first frames
	seek    *atomic.Int64 // where the video seeks as it loads, when over 0
}

// stallServer serves a clip whose last quarter waits for release, and says once it stalled.
func stallServer(t *testing.T) (url string, stalled *atomic.Bool, release func()) {
	clip := spreadFrames(pipClip, 32<<10)
	sent := int64(len(clip) / 4 * 3) // Six of its eight seconds: the player loads once it has about five.
	resume := make(chan struct{})
	release = sync.OnceFunc(func() { close(resume) })
	stalled = new(atomic.Bool)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.ServeContent(w, r, "clip.mp4", time.Time{}, &stallingReader{Reader: bytes.NewReader(clip), limit: sent, wait: func() {
			stalled.Store(true)
			select {
			case <-resume:
			case <-r.Context().Done():
			}
		}})
	}))
	t.Cleanup(server.Close)
	t.Cleanup(release)
	return server.URL + "/clip.mp4", stalled, release
}

// checkFirstFrame resizes a paused video that waits for the data it sought as it loaded: the texture updates without a frame, which is not the first one.
func (v stalledVideo) checkFirstFrame(t *testing.T, wait func(why string, done func() bool)) {
	t.Helper()
	url, stalled, release := stallServer(t)
	loads, frames := v.loads.Load(), v.frames.Load()
	v.seek.Store(int64(7 * time.Second))
	v.post(func() {
		v.paused.Set(true)
		v.source.Set(url)
	})
	wait("a paused clip that stalls loads", func() bool { return v.loads.Load() > loads && stalled.Load() })
	for i := range 5 {
		v.post(func() { v.height.Set(130 + 10*core.Points(i)) })
		v.surface.Sync()
		time.Sleep(200 * time.Millisecond)
	}
	if got := v.frames.Load() - frames; got != 0 {
		t.Errorf("resizing a video without a picture reported %d first frames", got)
	}
	release()
	wait("the sought frame shows", func() bool { return v.frames.Load() > frames })
	time.Sleep(300 * time.Millisecond)
	if got := v.frames.Load() - frames; got != 1 {
		t.Errorf("the source reported %d first frames, want 1", got)
	}
}

// check plays the video over a connection that stalls: the media service holds calls up until the data comes, and the UI thread keeps answering meanwhile (#7378).
func (v stalledVideo) check(t *testing.T, wait func(why string, done func() bool)) {
	t.Helper()
	url, stalled, release := stallServer(t)

	// Makes a change, then asks the UI thread, which answers once it has applied it.
	answers := func(what string, change func()) {
		t.Helper()
		start := time.Now()
		change()
		v.surface.Sync()
		time.Sleep(200 * time.Millisecond)
		if _, err := v.surface.ask(map[string]any{"op": "view-state"}); err != nil {
			t.Fatalf("%s: %v", what, err)
		}
		if took := time.Since(start); took > 2*time.Second {
			t.Errorf("%s held the UI thread up for %v", what, took)
		}
	}
	set := func(change func()) func() { return func() { v.post(change) } }
	loads := v.loads.Load()
	v.post(func() { v.source.Set(url) })
	wait("a clip that stalls loads", func() bool { return v.loads.Load() > loads && stalled.Load() })
	time.Sleep(time.Second)
	// The player runs into the stall seconds later, and need not report that it buffers.
	for i := range 10 {
		answers("a new rate", set(func() { v.rate.Set(2 - float32(i%2)) }))
		answers("a pause", set(func() { v.paused.Set(true) }))
		answers("a play", set(func() { v.paused.Set(false) }))
	}
	answers("a seek", set(func() { v.ref.Seek(7 * time.Second) }))
	answers("a rate during the seek", set(func() { v.rate.Set(1.5) }))
	answers("leaving the window and returning", func() {
		for _, op := range []map[string]any{
			{"op": "background-video-playback", "enabled": true},
			{"op": "remove-view-from-window"},
			{"op": "return-view-to-window"},
		} {
			if err := v.surface.do(op); err != nil {
				t.Error(err)
			}
		}
	})
	release()
	reports := v.reports.Load()
	wait("playback goes on with the data", func() bool { return v.reports.Load() >= reports+3 })
}

// stallingReader waits before it reads from limit on.
type stallingReader struct {
	*bytes.Reader
	limit int64
	wait  func()
}

// WriteTo hides bytes.Reader's, which would write everything at once.
func (r *stallingReader) WriteTo(w io.Writer) (int64, error) {
	return io.Copy(w, struct{ io.Reader }{r})
}

func (r *stallingReader) Read(p []byte) (int, error) {
	at := r.Size() - int64(r.Len())
	if at >= r.limit {
		r.wait()
	} else {
		p = p[:min(int64(len(p)), r.limit-at)]
	}
	return r.Reader.Read(p)
}

// spreadFrames puts gap bytes after each frame of pipClip, whose frames lie in one chunk after the index: the media service reads a connection in pages far larger than the small clip.
func spreadFrames(clip []byte, gap int) []byte {
	const header = 8
	split := func(boxes []byte, each func(name string, body []byte)) {
		for len(boxes) > 0 {
			size := binary.BigEndian.Uint32(boxes)
			each(string(boxes[4:header]), boxes[header:size])
			boxes = boxes[size:]
		}
	}
	box := func(name string, body []byte) []byte {
		out := binary.BigEndian.AppendUint32(nil, uint32(header+len(body)))
		return append(append(out, name...), body...)
	}
	var offsets []uint32
	var frames []byte
	var index func(boxes []byte, base int) []byte
	index = func(boxes []byte, base int) []byte {
		var out []byte
		split(boxes, func(name string, body []byte) {
			switch name {
			case "moov", "trak", "mdia", "minf", "stbl":
				body = index(body, base)
			case "stsz":
				at := bytes.Index(clip, []byte("mdat")) + 4
				offsets, frames = nil, nil
				for sizes := body[12:]; len(sizes) > 0; sizes = sizes[4:] {
					size := int(binary.BigEndian.Uint32(sizes))
					offsets = append(offsets, uint32(len(frames)))
					frames = append(append(frames, clip[at:at+size]...), make([]byte, gap)...)
					at += size
				}
			case "stsc": // One frame to a chunk.
				body = []byte{0, 0, 0, 0, 0, 0, 0, 1, 0, 0, 0, 1, 0, 0, 0, 1, 0, 0, 0, 1}
			case "stco":
				body = binary.BigEndian.AppendUint32(make([]byte, 4), uint32(len(offsets)))
				for _, offset := range offsets {
					body = binary.BigEndian.AppendUint32(body, uint32(base)+offset)
				}
			}
			out = append(out, box(name, body)...)
		})
		return out
	}
	var out []byte
	split(clip, func(name string, body []byte) {
		switch name {
		case "ftyp":
			out = box(name, body)
		case "moov":
			whole := box(name, body)
			base := len(out) + len(index(whole, 0)) + header
			out = append(out, index(whole, base)...)
		case "mdat":
			out = append(out, box(name, frames)...)
		}
	})
	return out
}
