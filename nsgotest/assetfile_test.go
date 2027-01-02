package nsgotest_test

import (
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"math"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"testing"
	"time"

	"github.com/nsgo-dev/nsgo/audio/sequence"
	"github.com/nsgo-dev/nsgo/audio/stream"
	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/nsgotest"
)

const (
	trackRate   = 48000
	trackFrames = 3 << 20 // 12 MiB of 16-bit stereo
)

// trackSample is what trackWAV holds at a frame, the right channel its negative.
func trackSample(frame int64) int16 { return int16(frame%20011 - 10005) }

func trackWAV() []byte {
	const size = trackFrames * 4
	wav := make([]byte, 0, 44+size)
	wav = append(wav, "RIFF"...)
	wav = binary.LittleEndian.AppendUint32(wav, 36+size)
	wav = append(wav, "WAVEfmt "...)
	wav = binary.LittleEndian.AppendUint32(wav, 16)
	wav = binary.LittleEndian.AppendUint16(wav, 1) // PCM
	wav = binary.LittleEndian.AppendUint16(wav, 2)
	wav = binary.LittleEndian.AppendUint32(wav, trackRate)
	wav = binary.LittleEndian.AppendUint32(wav, trackRate*4)
	wav = binary.LittleEndian.AppendUint16(wav, 4)
	wav = binary.LittleEndian.AppendUint16(wav, 16)
	wav = append(wav, "data"...)
	wav = binary.LittleEndian.AppendUint32(wav, size)
	for i := range int64(trackFrames) {
		wav = binary.LittleEndian.AppendUint16(wav, uint16(trackSample(i)))
		wav = binary.LittleEndian.AppendUint16(wav, uint16(-trackSample(i)))
	}
	return wav
}

// startWithTrack starts an app whose resources hold a long track, and returns what opens it.
func startWithTrack(t *testing.T) (open func(context.Context) (io.ReadSeekCloser, error), size int64) {
	t.Helper()
	if runtime.GOOS == "js" || nsgotest.Target() != "" {
		t.Skip("uses NSGO_TEST_RESOURCES on local headless filesystem")
	}
	dir := t.TempDir()
	wav := trackWAV()
	if err := os.WriteFile(filepath.Join(dir, "track.wav"), wav, 0o644); err != nil {
		t.Fatal(err)
	}
	t.Setenv("NSGO_TEST_RESOURCES", dir)
	var cx *core.Scope
	nsgotest.Start(t, func(scope *core.Scope) core.Node {
		cx = scope
		return core.View{}
	})
	return func(ctx context.Context) (io.ReadSeekCloser, error) { return cx.OpenAsset(ctx, "asset:track.wav") }, int64(len(wav))
}

func allocated() uint64 {
	var m runtime.MemStats
	runtime.ReadMemStats(&m)
	return m.TotalAlloc
}

func TestOpenAssetFeedsSequenceWAV(t *testing.T) {
	open, size := startWithTrack(t)
	before := allocated()
	source, err := sequence.WAV(t.Context(), open, trackRate)
	if err != nil {
		t.Fatal(err)
	}
	if source.Frames != trackFrames {
		t.Fatalf("Frames = %d, want %d", source.Frames, trackFrames)
	}
	const start = trackFrames - 1000
	source.BufferFrames = 1024
	track, err := sequence.Prepare(t.Context(), source, start)
	if err != nil {
		t.Fatal(err)
	}
	defer track.Close()
	var mixer sequence.Mixer
	mixer.Set(track, nil, 0)
	out := make([]float32, 2)
	next := int64(start)
	for deadline := time.Now().Add(10 * time.Second); next < trackFrames; {
		if err := track.Err(); err != nil {
			t.Fatal(err)
		}
		if time.Now().After(deadline) {
			t.Fatalf("the track stopped at frame %d of %d", next, trackFrames)
		}
		if mixer.Render(out); out[0] == 0 && out[1] == 0 {
			time.Sleep(time.Millisecond) // not decoded yet, as no frame here is silent
			continue
		}
		if want := float64(trackSample(next)) / 32768; math.Abs(float64(out[0])-want) > 1e-4 || math.Abs(float64(out[1])+want) > 1e-4 {
			t.Fatalf("frame %d = %v, want ±%v", next, out, want)
		}
		next++
	}
	if used := allocated() - before; used > uint64(size)/4 {
		t.Errorf("playing the end of a %d-byte track allocated %d bytes", size, used)
	}
}

func TestOpenAssetFeedsAudioStream(t *testing.T) {
	open, size := startWithTrack(t)
	before := allocated()
	input, err := stream.Open(t.Context(), stream.Source{Name: "track.wav", OpenReader: open})
	if err != nil {
		t.Fatal(err)
	}
	defer input.Close()
	at := size - 40_000
	r, err := http.NewRequestWithContext(t.Context(), http.MethodGet, input.Source.URI, nil)
	if err != nil {
		t.Fatal(err)
	}
	r.Header.Set("Range", fmt.Sprintf("bytes=%d-%d", at, at+3999))
	res, err := http.DefaultClient.Do(r)
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	data, err := io.ReadAll(res.Body)
	if err != nil {
		t.Fatal(err)
	}
	if want := fmt.Sprintf("bytes %d-%d/%d", at, at+3999, size); res.StatusCode != http.StatusPartialContent || res.Header.Get("Content-Range") != want || len(data) != 4000 {
		t.Fatalf("%s, Content-Range %q, %d bytes; want %q", res.Status, res.Header.Get("Content-Range"), len(data), want)
	}
	first := (at - 44) / 4
	for i := range int64(1000) {
		if got, want := int16(binary.LittleEndian.Uint16(data[4*i:])), trackSample(first+i); got != want {
			t.Fatalf("frame %d = %d, want %d", first+i, got, want)
		}
	}
	if used := allocated() - before; used > uint64(size)/4 {
		t.Errorf("serving a range of a %d-byte track allocated %d bytes", size, used)
	}
}

// A test's own reader serves OpenAsset too, from any goroutine.
func TestAssetReaderServesOpenAsset(t *testing.T) {
	var cx *core.Scope
	nsgotest.Start(t, func(scope *core.Scope) core.Node {
		cx = scope
		return core.View{}
	}, nsgotest.AssetReader(func(_ context.Context, path string, _ func(loaded, total int64)) ([]byte, error) {
		if path != "level.bin" {
			return nil, os.ErrNotExist
		}
		return []byte("0123456789"), nil
	}))
	f, err := cx.OpenAsset(t.Context(), "asset:level.bin")
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	if _, err := f.Seek(-3, io.SeekEnd); err != nil {
		t.Fatal(err)
	}
	if got, err := io.ReadAll(f); string(got) != "789" || err != nil || f.Size() != 10 {
		t.Errorf("the end of the file = %q, %v, size %d", got, err, f.Size())
	}
	if _, err := cx.OpenAsset(t.Context(), "asset:none"); !errors.Is(err, core.ErrAssetNotFound) {
		t.Errorf("a missing asset = %v, want ErrAssetNotFound", err)
	}
}
