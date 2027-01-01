//go:build js && wasm

package imageload

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io/fs"
	"maps"
	"syscall/js"
	"testing"
	"time"

	"github.com/nsgo-dev/nsgo/internal/driver"
)

// rangeServer is a fetch that serves data, by ranges unless whole, and counts the bytes it sent.
type rangeServer struct {
	data     []byte
	whole    bool              // ignores Range
	headers  map[string]string // added to a 206, or replacing its own
	status   int               // answers a request with a Range, when set
	sent     int
	requests []string
}

func (s *rangeServer) install(t *testing.T) {
	installMockFetch(t, func(_ string, init js.Value) js.Value {
		asked := ""
		if h := init.Get("headers"); h.Type() == js.TypeObject {
			asked = h.Get("Range").String()
		}
		s.requests = append(s.requests, asked)
		status, body, headers := 200, s.data, map[string]string{}
		if asked != "" && s.status != 0 {
			status, body = s.status, nil
		} else if asked != "" && !s.whole {
			var first, last int
			if _, err := fmt.Sscanf(asked, "bytes=%d-%d", &first, &last); err != nil {
				t.Errorf("Range %q: %v", asked, err)
			}
			last = min(last, len(s.data)-1)
			status, body = 206, s.data[first:last+1]
			headers["content-range"] = fmt.Sprintf("bytes %d-%d/%d", first, last, len(s.data))
			maps.Copy(headers, s.headers)
		}
		s.sent += len(body)
		resp := js.Global().Get("Object").New()
		resp.Set("status", status)
		resp.Set("ok", status >= 200 && status < 300)
		resp.Set("headers", makeJSHeaders(t, headers))
		arrayBuffer := js.FuncOf(func(js.Value, []js.Value) any {
			arr := js.Global().Get("Uint8Array").New(len(body))
			js.CopyBytesToJS(arr, body)
			return js.Global().Get("Promise").Call("resolve", arr.Get("buffer"))
		})
		t.Cleanup(arrayBuffer.Release)
		resp.Set("arrayBuffer", arrayBuffer)
		return js.Global().Get("Promise").Call("resolve", resp)
	})
}

func patternBytes(n int) []byte {
	b := make([]byte, n)
	for i := range b {
		b[i] = byte(i ^ i>>8 ^ i>>16)
	}
	return b
}

func TestOpenWebAssetReadsRanges(t *testing.T) {
	s := &rangeServer{data: patternBytes(8 << 20)}
	s.install(t)
	f, err := OpenWebAsset(t.Context(), "https://example.test/app/", "music/a b.ogg")
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	if f.Size() != int64(len(s.data)) {
		t.Fatalf("Size = %d, want %d", f.Size(), len(s.data))
	}
	for _, off := range []int{len(s.data) - 5000, 10, driver.AssetBlock - 500, driver.AssetBlock} {
		got := make([]byte, 1000)
		if n, err := f.ReadRange(t.Context(), got, int64(off)); n != len(got) || err != nil || !bytes.Equal(got, s.data[off:off+1000]) {
			t.Errorf("ReadRange at %d = %d, %v", off, n, err)
		}
	}
	if s.sent > driver.AssetBlock+3000 {
		t.Errorf("the server sent %d bytes for 4000 and the first block", s.sent)
	}
}

func TestOpenWebAssetWithoutRanges(t *testing.T) {
	data := patternBytes(300_000)
	for name, s := range map[string]*rangeServer{
		"ignored":       {data: data, whole: true},
		"no size":       {data: data, headers: map[string]string{"content-range": "bytes 0-131071/*"}},
		"encoded":       {data: data, headers: map[string]string{"content-encoding": "gzip"}},
		"hidden header": {data: data, headers: map[string]string{"content-range": ""}},
		"refused":       {data: data, status: 416},
		"empty":         {data: nil, status: 416},
	} {
		t.Run(name, func(t *testing.T) {
			s.install(t)
			f, err := OpenWebAsset(t.Context(), "https://example.test/", "a.bin")
			if err != nil {
				t.Fatal(err)
			}
			if f.Size() != int64(len(s.data)) {
				t.Fatalf("Size = %d, want %d", f.Size(), len(s.data))
			}
			requests := len(s.requests)
			if len(s.data) > 0 {
				got := make([]byte, 100)
				if _, err := f.ReadRange(t.Context(), got, 299_900); err != nil || !bytes.Equal(got, s.data[299_900:]) {
					t.Errorf("ReadRange = %v", err)
				}
			}
			if len(s.requests) != requests {
				t.Errorf("a file read whole was requested again: %q", s.requests)
			}
		})
	}
}

func TestOpenWebAssetErrors(t *testing.T) {
	s := &rangeServer{data: patternBytes(300_000), status: 404}
	s.install(t)
	if _, err := OpenWebAsset(t.Context(), "https://example.test/", "none"); !errors.Is(err, fs.ErrNotExist) {
		t.Errorf("a missing file = %v, want fs.ErrNotExist", err)
	}
	s.status = 500
	if _, err := OpenWebAsset(t.Context(), "https://example.test/", "a.bin"); err == nil {
		t.Error("a server error opened a file")
	}
	s.status = 0
	f, err := OpenWebAsset(t.Context(), "https://example.test/", "a.bin")
	if err != nil {
		t.Fatal(err)
	}
	s.data = s.data[:200_000]
	if _, err := f.ReadRange(t.Context(), make([]byte, 10), 150_000); !errors.Is(err, errAssetChanged) {
		t.Errorf("a file replaced meanwhile = %v, want errAssetChanged", err)
	}
	s.whole = true
	if _, err := f.ReadRange(t.Context(), make([]byte, 10), 150_000); !errors.Is(err, errAssetChanged) {
		t.Errorf("a file replaced meanwhile, sent whole = %v, want errAssetChanged", err)
	}
}

func TestOpenWebAssetCancelled(t *testing.T) {
	s := &rangeServer{data: patternBytes(300_000)}
	s.install(t)
	f, err := OpenWebAsset(t.Context(), "https://example.test/", "a.bin")
	if err != nil {
		t.Fatal(err)
	}
	var signal js.Value
	installMockFetch(t, func(_ string, init js.Value) js.Value {
		signal = init.Get("signal")
		never := js.FuncOf(func(js.Value, []js.Value) any { return nil })
		t.Cleanup(never.Release)
		return js.Global().Get("Promise").New(never)
	})
	ctx, cancel := context.WithTimeout(t.Context(), 20*time.Millisecond)
	defer cancel()
	if _, err := f.ReadRange(ctx, make([]byte, 10), 200_000); !errors.Is(err, context.DeadlineExceeded) {
		t.Errorf("ReadRange = %v, want the context's error", err)
	}
	if !signal.Get("aborted").Bool() {
		t.Error("the request was not aborted")
	}
}
