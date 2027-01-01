//go:build js && wasm

package imageload

import (
	"context"
	"errors"
	"fmt"
	"io"
	"strconv"
	"strings"
	"syscall/js"

	"github.com/nsgo-dev/nsgo/internal/driver"
)

// errAssetChanged ends a file that was replaced on the server between two of its ranges.
var errAssetChanged = errors.New("reading bundled asset: the file changed on the server")

// webAsset reads a file on the page's server by Range requests.
type webAsset struct {
	url  string
	size int64
	head []byte // the file's first block, which opening it read
	// whole serves the file from memory once the server answers a range with all of it.
	whole driver.AssetFile
}

// OpenWebAsset opens the resource for ranged reads through the browser's
// fetch. A server that ignores ranges, or says too little about them, has the
// file read into memory instead.
func OpenWebAsset(ctx context.Context, base, path string) (driver.AssetFile, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	target, err := assetURL(base, path)
	if err != nil {
		return nil, err
	}
	part, err := fetchAssetRange(ctx, target, 0, driver.AssetBlock)
	if err != nil {
		return nil, err
	}
	switch {
	case part.whole:
		return driver.AssetBytes(part.data), nil
	case part.unusable:
		data, err := FetchAsset(ctx, base, path)
		if err != nil {
			return nil, err
		}
		return driver.AssetBytes(data), nil
	}
	return &webAsset{url: target, size: part.total, head: part.data}, nil
}

func (f *webAsset) Size() int64 { return f.size }

// Close holds nothing open: each range is a request of its own, which its context ends.
func (f *webAsset) Close() error { return nil }

func (f *webAsset) ReadRange(ctx context.Context, p []byte, off int64) (int, error) {
	if f.whole != nil {
		return f.whole.ReadRange(ctx, p, off)
	}
	if off < int64(len(f.head)) {
		n := copy(p, f.head[off:])
		if n == len(p) {
			return n, nil
		}
		m, err := f.ReadRange(ctx, p[n:], off+int64(n))
		return n + m, err
	}
	want := min(int64(len(p)), f.size-off)
	if want <= 0 {
		return 0, io.EOF
	}
	part, err := fetchAssetRange(ctx, f.url, off, want)
	switch {
	case err != nil:
		return 0, err
	case part.whole:
		if int64(len(part.data)) != f.size {
			return 0, errAssetChanged
		}
		f.whole, f.head = driver.AssetBytes(part.data), nil
		return f.whole.ReadRange(ctx, p, off)
	case part.unusable:
		return 0, errors.New("reading bundled asset: the server refused a range")
	case part.total != f.size:
		return 0, errAssetChanged
	}
	n := copy(p, part.data)
	if n < len(p) {
		return n, io.EOF
	}
	return n, nil
}

type assetRange struct {
	data  []byte
	total int64 // the file's size
	whole bool  // data is all of the file, as the server ignored the range
	// unusable says the server knows ranges but this answer cannot be used, so only a request without one can read the file.
	unusable bool
}

// fetchAssetRange requests want bytes from off.
func fetchAssetRange(ctx context.Context, target string, off, want int64) (assetRange, error) {
	abort := js.Global().Get("AbortController").New()
	response, err := awaitAsset(ctx, abort, js.Global().Call("fetch", target, map[string]any{
		"signal":  abort.Get("signal"),
		"headers": map[string]any{"Range": fmt.Sprintf("bytes=%d-%d", off, off+want-1)},
	}))
	if err != nil {
		return assetRange{}, err
	}
	status := response.Get("status").Int()
	// 416 is also some servers' answer for an empty file.
	if status == 416 {
		abort.Call("abort")
		return assetRange{unusable: true}, nil
	}
	if err := assetStatus(response); err != nil {
		abort.Call("abort")
		return assetRange{}, err
	}
	if status != 206 {
		data, err := assetBody(ctx, abort, response)
		return assetRange{data: data, whole: true}, err
	}
	start, total, ok := parseContentRange(responseHeader(response, "content-range"))
	encoding := strings.ToLower(strings.TrimSpace(responseHeader(response, "content-encoding")))
	if !ok || start != off || encoding != "" && encoding != "identity" {
		abort.Call("abort")
		return assetRange{unusable: true}, nil
	}
	data, err := assetBody(ctx, abort, response)
	if err != nil {
		return assetRange{}, err
	}
	want = min(want, total-off)
	if int64(len(data)) < want {
		return assetRange{}, io.ErrUnexpectedEOF
	}
	return assetRange{data: data[:want], total: total}, nil
}

func responseHeader(response js.Value, name string) string {
	headers := response.Get("headers")
	if headers.Type() != js.TypeObject {
		return ""
	}
	if v := headers.Call("get", name); v.Type() == js.TypeString {
		return v.String()
	}
	return ""
}

// parseContentRange reads "bytes start-end/total", with total known.
func parseContentRange(s string) (start, total int64, ok bool) {
	s, found := strings.CutPrefix(strings.TrimSpace(s), "bytes ")
	if !found {
		return 0, 0, false
	}
	span, size, found := strings.Cut(s, "/")
	first, last, dash := strings.Cut(span, "-")
	if !found || !dash {
		return 0, 0, false
	}
	start, err := strconv.ParseInt(strings.TrimSpace(first), 10, 64)
	end, endErr := strconv.ParseInt(strings.TrimSpace(last), 10, 64)
	total, sizeErr := strconv.ParseInt(strings.TrimSpace(size), 10, 64)
	if err != nil || endErr != nil || sizeErr != nil || start < 0 || end < start || total <= end {
		return 0, 0, false
	}
	return start, total, true
}
