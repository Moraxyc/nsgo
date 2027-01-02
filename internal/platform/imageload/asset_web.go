//go:build js && wasm

package imageload

import (
	"context"
	"fmt"
	"io/fs"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"syscall/js"
)

// FetchAsset reads the resource through the browser's fetch and TLS stack.
func FetchAsset(ctx context.Context, base, path string) ([]byte, error) {
	return FetchAssetProgress(ctx, base, path, nil)
}

// FetchAssetProgress reads the resource through the browser's fetch and TLS
// stack. When progress is non-nil and the response exposes a ReadableStream
// body, it streams chunks incrementally (reporting Content-Length when known,
// else 0) and ensures a final progress call at completion before returning.
func FetchAssetProgress(ctx context.Context, base, path string, progress func(loaded, total int64)) ([]byte, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	target, err := assetURL(base, path)
	if err != nil {
		return nil, err
	}
	abort := js.Global().Get("AbortController").New()
	response, err := awaitAsset(ctx, abort, js.Global().Call("fetch", target, map[string]any{"signal": abort.Get("signal")}))
	if err != nil {
		return nil, err
	}
	if err := assetStatus(response); err != nil {
		return nil, err
	}
	body := response.Get("body")
	if progress == nil || body.IsNull() || body.IsUndefined() || body.Get("getReader").Type() != js.TypeFunction {
		data, err := assetBody(ctx, abort, response)
		if err != nil {
			return nil, err
		}
		if progress != nil && ctx.Err() == nil {
			n := int64(len(data))
			progress(n, n)
		}
		return data, nil
	}
	return readAssetStream(ctx, abort, response, body, progress)
}

// assetURL resolves path against base. It escapes the already decoded path so
// literal percent signs, query markers and fragments remain part of the file
// name.
func assetURL(base, path string) (string, error) {
	root, err := url.Parse(base)
	if err != nil {
		return "", err
	}
	return root.ResolveReference(&url.URL{Path: path}).String(), nil
}

// assetStatus is the error a response's status stands for, or nil.
func assetStatus(response js.Value) error {
	status := response.Get("status").Int()
	if status == 404 || status == 410 {
		return fs.ErrNotExist
	}
	if !response.Get("ok").Bool() {
		return fmt.Errorf("reading bundled asset: HTTP %d", status)
	}
	return nil
}

// assetBody reads a response's body whole.
func assetBody(ctx context.Context, abort, response js.Value) ([]byte, error) {
	buffer, err := awaitAsset(ctx, abort, response.Call("arrayBuffer"))
	if err != nil {
		return nil, err
	}
	source := js.Global().Get("Uint8Array").New(buffer)
	data := make([]byte, source.Length())
	js.CopyBytesToGo(data, source)
	return data, nil
}

func readAssetStream(ctx context.Context, abort, response, body js.Value, progress func(loaded, total int64)) ([]byte, error) {
	const maxInitCap = 64 << 20
	g := js.Global()
	uint8Array := g.Get("Uint8Array")
	total := responseContentLength(response)
	reader := body.Call("getReader")

	var data []byte
	if total > 0 {
		data = make([]byte, 0, min(total, maxInitCap))
	}
	var (
		loaded     int64
		lastLoaded int64 = -1
		lastTotal  int64 = -1
	)
	for {
		if err := ctx.Err(); err != nil {
			abort.Call("abort")
			cancelAssetReader(reader)
			return nil, err
		}
		step, err := awaitAsset(ctx, abort, reader.Call("read"))
		if err != nil {
			if ctx.Err() != nil {
				cancelAssetReader(reader)
			}
			return nil, err
		}
		if step.Get("done").Bool() {
			if reader.Get("releaseLock").Type() == js.TypeFunction {
				reader.Call("releaseLock")
			}
			if err := ctx.Err(); err != nil {
				return nil, err
			}
			if lastLoaded != loaded || lastTotal != loaded {
				progress(loaded, loaded)
			}
			if data == nil {
				return []byte{}, nil
			}
			return data, nil
		}
		val := step.Get("value")
		if val.IsNull() || val.IsUndefined() {
			continue
		}
		var chunk js.Value
		if val.InstanceOf(uint8Array) {
			chunk = val
		} else {
			chunk = uint8Array.New(val)
		}
		n := chunk.Length()
		if n == 0 {
			continue
		}
		start := len(data)
		data = slices.Grow(data, n)[:start+n]
		js.CopyBytesToGo(data[start:], chunk)
		loaded += int64(n)
		if total > 0 && loaded > total {
			total = 0
		}
		if err := ctx.Err(); err != nil {
			abort.Call("abort")
			cancelAssetReader(reader)
			return nil, err
		}
		lastLoaded, lastTotal = loaded, total
		progress(loaded, total)
	}
}

func responseContentLength(response js.Value) int64 {
	headers := response.Get("headers")
	if headers.Type() != js.TypeObject || headers.Get("get").Type() != js.TypeFunction {
		return 0
	}
	if enc := headers.Call("get", "content-encoding"); enc.Type() == js.TypeString {
		if s := strings.TrimSpace(strings.ToLower(enc.String())); s != "" && s != "identity" {
			// Content-Length is the encoded wire size, not the decoded stream size.
			return 0
		}
	}
	cl := headers.Call("get", "content-length")
	if cl.Type() != js.TypeString {
		return 0
	}
	n, err := strconv.ParseInt(strings.TrimSpace(cl.String()), 10, 64)
	if err != nil || n <= 0 {
		return 0
	}
	return n
}

func cancelAssetReader(reader js.Value) {
	if reader.Get("cancel").Type() != js.TypeFunction {
		return
	}
	p := reader.Call("cancel")
	if p.Type() == js.TypeObject && p.Get("then").Type() == js.TypeFunction {
		var noop js.Func
		noop = js.FuncOf(func(js.Value, []js.Value) any {
			noop.Release()
			return nil
		})
		p.Call("then", noop, noop)
	}
}

func awaitAsset(ctx context.Context, abort, promise js.Value) (js.Value, error) {
	type result struct {
		value js.Value
		err   error
	}
	done := make(chan result, 1)
	var resolved, rejected js.Func
	release := func() {
		resolved.Release()
		rejected.Release()
	}
	resolved = js.FuncOf(func(_ js.Value, args []js.Value) any {
		release()
		done <- result{value: args[0]}
		return nil
	})
	rejected = js.FuncOf(func(_ js.Value, args []js.Value) any {
		release()
		done <- result{err: fmt.Errorf("reading bundled asset: %s", js.Global().Get("String").Invoke(args[0]).String())}
		return nil
	})
	promise.Call("then", resolved, rejected)
	select {
	case r := <-done:
		return r.value, r.err
	case <-ctx.Done():
		abort.Call("abort")
		return js.Undefined(), ctx.Err()
	}
}
