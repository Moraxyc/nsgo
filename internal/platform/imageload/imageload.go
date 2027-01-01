// Package imageload fetches image bytes for the native backends: https
// and http, file paths and file: URIs, data: URIs, "asset:" paths under
// the app's resources and bytes the app holds. Requests for the same URI
// share one fetch, the bytes stay in a least-recently-used cache in
// memory, and downloads in a disk cache under HTTP's caching rules
// (UseDiskCache).
package imageload

import (
	"container/list"
	"context"
	"encoding/base64"
	"errors"
	"fmt"
	"io"
	"maps"
	"math"
	"net/url"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"sync"

	"github.com/nsgo-dev/nsgo/internal/driver"
)

// ResourceRoot is the directory "asset:" paths resolve against: the
// package's resource root, Contents/Resources in a macOS bundle, the main
// bundle's resources on iOS (set when the app starts), and the executable's
// directory elsewhere, where Windows and Linux packages put their resources.
// Android reads them from its APK instead.
var ResourceRoot = func() string {
	exe, err := os.Executable()
	if err != nil {
		return "."
	}
	if runtime.GOOS == "darwin" {
		return filepath.Join(filepath.Dir(exe), "..", "Resources")
	}
	return filepath.Dir(exe)
}()

// ReadResource reads one of the app's resources by its slash-separated
// path, as "asset:" sources do.
func ReadResource(path string) ([]byte, error) { return readResource(context.Background(), path, nil) }

// ReadAsset reads the app's bundled file from its native resource directory.
func ReadAsset(ctx context.Context, path string) ([]byte, error) {
	return readResource(ctx, path, nil)
}

// ReadAssetProgress reads the app's bundled file from its native resource
// directory, calling progress (when non-nil) as chunks are read.
func ReadAssetProgress(ctx context.Context, path string, progress func(loaded, total int64)) ([]byte, error) {
	return readResource(ctx, path, progress)
}

// OpenAsset opens the app's bundled file in its native resource directory for
// ranged reads. Android uses OpenAPKAsset instead.
func OpenAsset(ctx context.Context, path string) (driver.AssetFile, error) {
	return driver.OpenAssetFile(ctx, ResourceRoot, path)
}

// readResource reads one of the app's resources by its slash-separated
// path, confining reads to ResourceRoot (or the APK's assets on Android).
func readResource(ctx context.Context, path string, progress func(loaded, total int64)) ([]byte, error) {
	if !driver.ValidAssetPath(path) {
		return nil, fmt.Errorf("imageload: invalid asset path %q", path)
	}
	if runtime.GOOS == "android" {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		data, err := readAPKAsset(path)
		if err == nil && progress != nil && ctx.Err() == nil {
			n := int64(len(data))
			progress(n, n)
		}
		return data, err
	}
	return driver.ReadAssetFileProgress(ctx, ResourceRoot, path, progress)
}

// CacheBytes is the default byte budget of the in-memory encoded image cache.
const CacheBytes = int(driver.DefaultImageCacheLimit)

// Progress receives bytes loaded and the total, 0 when unknown.
type Progress func(loaded, total int64)

var (
	mu              sync.Mutex
	inflight        = map[string]*call{}
	checkedInflight = map[string]*checkedCall{}
	cache           = newLRU(driver.DefaultImageCacheLimit)
)

// SetCacheLimit sets the maximum number of unkept encoded image bytes kept in memory. Negative values are clamped to zero. Excess unkept entries are evicted immediately in least-recently-used order while kept entries remain pinned until released.
func SetCacheLimit(maxBytes int64) {
	mu.Lock()
	cache.setLimit(maxBytes)
	mu.Unlock()
}

// Trim evicts every unkept entry from the in-memory encoded image cache
// without changing the configured byte budget.
func Trim() {
	mu.Lock()
	cache.trim()
	mu.Unlock()
}

// CacheLimit returns the current in-memory encoded image byte budget.
func CacheLimit() int64 {
	mu.Lock()
	defer mu.Unlock()
	return cache.limit
}

// CacheSize returns the total encoded image bytes currently cached in memory, including kept entries.
func CacheSize() int64 {
	mu.Lock()
	defer mu.Unlock()
	return cache.totalBytes
}

// UnkeptCacheSize returns the unkept encoded image bytes currently cached in memory.
func UnkeptCacheSize() int64 {
	mu.Lock()
	defer mu.Unlock()
	return cache.unkeptBytes
}

// Keep pins key in the in-memory encoded image cache on behalf of owner so it is not evicted while kept. Passing nil owner tracks an unowned pin.
func Keep(owner any, key string) {
	if key == "" {
		return
	}
	mu.Lock()
	cache.keep(owner, key)
	mu.Unlock()
}

// Release releases one pin of key held by owner, immediately trimming excess unkept entries once key is no longer pinned.
func Release(owner any, key string) {
	if key == "" {
		return
	}
	mu.Lock()
	cache.release(owner, key)
	mu.Unlock()
}

// ReleaseOwner releases every pin held by owner (for example when a surface closes) and trims any newly unkept excess entries.
func ReleaseOwner(owner any) {
	if owner == nil {
		return
	}
	mu.Lock()
	cache.releaseOwner(owner)
	mu.Unlock()
}

type call struct {
	done     chan struct{}
	data     []byte
	err      error
	waiters  int
	cancel   context.CancelFunc
	progress []Progress
}

// Load returns src's bytes. It blocks; call it on a goroutine of its own.
// Cancelling ctx stops waiting, and stops the fetch once nobody waits.
// When core attached a source check to src (for a restricted scope), every
// HTTP redirect hop is validated before it is followed, cached entries are
// served only after every recorded hop passes the check, and local files are
// re-verified right before reading.
// memCacheKey isolates memory cache and in-flight keys by normalized request
// headers on HTTP(S) URLs using the same "|hdr:<digest>" suffix as
// ImageSource.Key so KeepImage / Keep and Load share one key without putting raw
// header values into cache keys.
func memCacheKey(uri string, headers map[string]string) string {
	if len(headers) == 0 || (!driver.HasSchemePrefix(uri, "http") && !driver.HasSchemePrefix(uri, "https")) {
		return uri
	}
	if hk := driver.ImageHeadersKey(headers); hk != "" {
		return uri + "|hdr:" + hk
	}
	return uri
}

func hasSensitiveHeader(headers map[string]string) bool {
	for k := range headers {
		if isSensitiveHeaderName(k) {
			return true
		}
	}
	return false
}

func isSensitiveHeaderName(name string) bool {
	canon := driver.CanonicalHeaderKey(name)
	switch canon {
	case "Authorization", "Cookie", "Cookie2", "Proxy-Authorization", "Set-Cookie", "Set-Cookie2":
		return true
	}
	lower := strings.ToLower(canon)
	for _, token := range [...]string{
		"auth",
		"cookie",
		"token",
		"secret",
		"api-key",
		"api_key",
		"apikey",
		"session",
		"credential",
		"password",
		"passwd",
		"signature",
	} {
		if strings.Contains(lower, token) {
			return true
		}
	}
	return false
}

func shouldSkipDiskCache(headers map[string]string) bool {
	if hasSensitiveHeader(headers) {
		return true
	}
	for k := range headers {
		switch k {
		case "If-None-Match", "If-Modified-Since", "If-Match", "If-Unmodified-Since", "Cache-Control", "Pragma":
			return true
		}
	}
	return false
}

func sameHTTPOrigin(a, b string) bool {
	ua, errA := url.Parse(a)
	ub, errB := url.Parse(b)
	if errA != nil || errB != nil || ua.Scheme == "" || ub.Scheme == "" || ua.Hostname() == "" || ub.Hostname() == "" {
		return false
	}
	return strings.EqualFold(ua.Scheme, ub.Scheme) &&
		strings.EqualFold(ua.Hostname(), ub.Hostname()) &&
		effectivePort(ua) == effectivePort(ub)
}

func effectivePort(u *url.URL) string {
	if p := u.Port(); p != "" {
		return p
	}
	switch strings.ToLower(u.Scheme) {
	case "http":
		return "80"
	case "https":
		return "443"
	default:
		return ""
	}
}

func Load(ctx context.Context, src driver.ImageSource, progress Progress) ([]byte, error) {
	if len(src.Data) > 0 {
		return src.Data, nil
	}
	uri := src.URI
	if uri == "" {
		return nil, errors.New("imageload: empty source")
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	normHeaders := driver.NormalizeImageHeaders(src.Headers)
	if check := driver.ImageSourceCheck(src); check != nil {
		return loadChecked(ctx, uri, normHeaders, check, driver.ImageSourceReread(src), progress)
	}
	if isLocalURI(uri) {
		return fetch(ctx, uri, nil, false, progress)
	}
	key, reread := memCacheKey(uri, normHeaders), driver.ImageSourceReread(src)
	mu.Lock()
	if ent, ok := cache.get(key); ok && !reread {
		mu.Unlock()
		return ent.data, nil
	}
	if reread {
		supersede(key)
	}
	c := inflight[key]
	if c == nil || c.waiters == 0 {
		// A call nobody waits for is cancelled, its fetch only not yet returned: joining it would fail with its cancellation.
		fetchCtx, cancel := context.WithCancel(context.Background())
		c = &call{done: make(chan struct{}), cancel: cancel}
		inflight[key] = c
		go c.fetch(fetchCtx, key, uri, normHeaders, reread)
	}
	c.waiters++
	if progress != nil {
		c.progress = append(c.progress, progress)
	}
	mu.Unlock()

	select {
	case <-c.done:
		return c.data, c.err
	case <-ctx.Done():
		mu.Lock()
		if c.waiters--; c.waiters == 0 {
			c.cancel()
		}
		mu.Unlock()
		return nil, ctx.Err()
	}
}

// supersede retires the calls under way for key as a reread begins: they may have read what it is to replace, so no load joins them and their bytes are not cached. The caller holds mu.
func supersede(key string) {
	delete(inflight, key)
	delete(checkedInflight, key)
}

type checkedWaiter struct {
	check    func(string) error
	progress Progress
}

type checkedCall struct {
	done         chan struct{}
	data         []byte
	hops         []string
	badLocation  string
	policyDenied bool
	err          error
	waiters      []*checkedWaiter
	cancel       context.CancelFunc
}

func (c *checkedCall) removeWaiter(w *checkedWaiter) {
	for i, cur := range c.waiters {
		if cur == w {
			c.waiters = slices.Delete(c.waiters, i, i+1)
			return
		}
	}
}

func (c *checkedCall) checkHop(next string) error {
	mu.Lock()
	checks := make([]func(string) error, len(c.waiters))
	for i, w := range c.waiters {
		checks[i] = w.check
	}
	mu.Unlock()
	var firstErr error
	for _, fn := range checks {
		if err := fn(next); err == nil {
			return nil
		} else if firstErr == nil {
			firstErr = err
		}
	}
	if firstErr != nil {
		return firstErr
	}
	return context.Canceled
}

func (c *checkedCall) report(loaded, total int64) {
	mu.Lock()
	var ps []Progress
	for _, w := range c.waiters {
		if w.progress != nil {
			ps = append(ps, w.progress)
		}
	}
	mu.Unlock()
	for _, p := range ps {
		p(loaded, total)
	}
}

func (c *checkedCall) fetch(ctx context.Context, key, canon string, headers map[string]string) {
	data, hops, badLoc, policyDenied, err := fetchCheckedHTTP(ctx, canon, headers, c.checkHop, c.report)
	mu.Lock()
	if checkedInflight[key] == c {
		delete(checkedInflight, key)
		if err == nil && ctx.Err() == nil {
			cache.put(key, data, hops, true)
		}
	}
	c.data, c.hops, c.badLocation, c.policyDenied, c.err = data, hops, badLoc, policyDenied, err
	mu.Unlock()
	close(c.done)
}

func loadChecked(ctx context.Context, uri string, headers map[string]string, check func(string) error, reread bool, progress Progress) ([]byte, error) {
	switch {
	case strings.HasPrefix(uri, "data:"):
		return decodeDataURI(uri)
	case driver.HasSchemePrefix(uri, "asset"):
		rel, err := driver.ParseAssetURI(uri)
		if err != nil {
			return nil, err
		}
		return readResource(ctx, rel, nil)
	case driver.HasSchemePrefix(uri, "http"), driver.HasSchemePrefix(uri, "https"):
		canon, err := driver.CanonicalHTTPURL(uri)
		if err != nil {
			return nil, err
		}
		if err := check(canon); err != nil {
			return nil, err
		}
		key := memCacheKey(canon, headers)
		for attempt := 0; ; attempt++ {
			mu.Lock()
			if ent, ok := cache.get(key); ok && ent.hopsVerified && !reread {
				mu.Unlock()
				for _, hop := range ent.hops {
					if err := check(hop); err != nil {
						return nil, err
					}
				}
				return ent.data, nil
			}
			if reread {
				supersede(key)
			}
			var c *checkedCall
			w := &checkedWaiter{check: check, progress: progress}
			if attempt == 0 {
				if existing := checkedInflight[key]; existing != nil && len(existing.waiters) > 0 {
					c = existing
					c.waiters = append(c.waiters, w)
				}
			}
			if c == nil {
				fetchCtx, cancel := context.WithCancel(context.Background())
				c = &checkedCall{done: make(chan struct{}), cancel: cancel, waiters: []*checkedWaiter{w}}
				if attempt == 0 || checkedInflight[key] == nil {
					checkedInflight[key] = c
				}
				go c.fetch(fetchCtx, key, canon, headers)
			}
			mu.Unlock()

			select {
			case <-c.done:
				if err := ctx.Err(); err != nil {
					return nil, err
				}
				for _, hop := range c.hops {
					if err := check(hop); err != nil {
						return nil, err
					}
				}
				if c.badLocation != "" {
					if checkErr := check(c.badLocation); checkErr != nil {
						return nil, checkErr
					}
					return nil, c.err
				}
				if c.err == nil {
					return c.data, nil
				}
				if c.policyDenied && attempt == 0 {
					continue
				}
				return nil, c.err
			case <-ctx.Done():
				mu.Lock()
				c.removeWaiter(w)
				if len(c.waiters) == 0 {
					c.cancel()
				}
				mu.Unlock()
				return nil, ctx.Err()
			}
		}
	default:
		// Local file (file: URL or bare path): re-resolve symlinks and verify
		// against fs.read right before reading to prevent symlink-swap TOCTOU.
		win := runtime.GOOS == "windows"
		canonPath, err := driver.ResolveLocalMediaPath(uri, win)
		if err != nil {
			return nil, check(uri)
		}
		canonURL := driver.CanonicalFileURL(canonPath, win)
		if err := check(canonURL); err != nil {
			return nil, err
		}
		return readFile(ctx, canonPath, progress)
	}
}

func fetchCheckedHTTP(ctx context.Context, startURL string, headers map[string]string, check func(string) error, progress Progress) ([]byte, []string, string, bool, error) {
	resp, hops, badLoc, policyDenied, err := getWithHeadersAndRedirects(ctx, startURL, headers, nil, check, progress)
	if err != nil {
		return nil, hops, badLoc, policyDenied, err
	}
	if resp.Status == 200 || resp.Status == 203 {
		return resp.Body, hops, "", false, nil
	}
	return nil, hops, "", false, fmt.Errorf("imageload: %s: status %d", hops[len(hops)-1], resp.Status)
}

func getWithHeadersAndRedirects(ctx context.Context, startURL string, headers map[string]string, condHeader Header, check func(string) error, progress Progress) (*Response, []string, string, bool, error) {
	cur := startURL
	hops := []string{cur}
	leftOrigin := false
	for hop := 0; hop <= MaxRedirects; hop++ {
		reqHeader := Header{}
		if hop == 0 {
			maps.Copy(reqHeader, condHeader)
		}
		if !leftOrigin {
			for k, v := range headers {
				reqHeader.Set(k, v)
			}
		}
		resp, err := getNoRedirect(ctx, cur, reqHeader, progress)
		if err != nil {
			return nil, hops, "", false, err
		}
		if IsRedirectStatus(resp.Status) {
			if len(hops) > MaxRedirects {
				return nil, hops, "", false, fmt.Errorf("imageload: %s: too many redirects", startURL)
			}
			loc := resp.Header.Get("Location")
			if strings.TrimSpace(loc) == "" {
				return nil, hops, "", false, fmt.Errorf("imageload: %s: redirect without Location", cur)
			}
			next, err := resolveCheckedRedirect(cur, loc)
			if err != nil {
				return nil, hops, loc, false, err
			}
			if check != nil {
				if err := check(next); err != nil {
					return nil, append(hops, next), "", true, err
				}
			}
			// Strip all custom headers permanently once any hop leaves startURL's origin.
			if !leftOrigin && !sameHTTPOrigin(startURL, next) {
				leftOrigin = true
			}
			hops = append(hops, next)
			cur = next
			continue
		}
		return resp, hops, "", false, nil
	}
	return nil, hops, "", false, fmt.Errorf("imageload: %s: too many redirects", startURL)
}

func resolveCheckedRedirect(baseRaw, loc string) (string, error) {
	base, err := url.Parse(baseRaw)
	if err != nil {
		return "", err
	}
	next, err := resolveRedirectLocation(base, loc)
	if err != nil {
		return "", fmt.Errorf("imageload: %w", err)
	}
	return next, nil
}

// Info answers an ItemImageInfo: it loads the item's source, which keeps
// its bytes in the cache for the views that show it next, and returns the
// EventImageInfo with the size read by size from the bytes, or the error.
// It blocks; call it on a goroutine of its own.
func Info(it *driver.MountItem, size func(data []byte) (driver.Size, error)) driver.Event {
	ev := driver.Event{Kind: driver.EventImageInfo, Count: it.Count}
	var src driver.ImageSource
	if it.Image() != nil {
		src = it.Image().Source
	}
	data, err := Load(context.Background(), src, nil)
	if err == nil {
		ev.Size, err = size(data)
	}
	if err != nil {
		ev.Text = err.Error()
	}
	return ev
}

func (c *call) fetch(ctx context.Context, key, uri string, headers map[string]string, reread bool) {
	data, err := fetch(ctx, uri, headers, reread, c.report)
	mu.Lock()
	if inflight[key] == c {
		delete(inflight, key)
		if err == nil && ctx.Err() == nil {
			cache.put(key, data, nil, false)
		}
	}
	c.data, c.err = data, err
	mu.Unlock()
	close(c.done)
}

func (c *call) report(loaded, total int64) {
	mu.Lock()
	ps := append([]Progress(nil), c.progress...)
	mu.Unlock()
	for _, p := range ps {
		p(loaded, total)
	}
}

// fetch reads uri; with reread its server confirms or replaces what the disk cache holds of it.
func fetch(ctx context.Context, uri string, headers map[string]string, reread bool, progress Progress) ([]byte, error) {
	switch {
	case strings.HasPrefix(uri, "data:"):
		return decodeDataURI(uri)
	case driver.HasSchemePrefix(uri, "asset"):
		rel, err := driver.ParseAssetURI(uri)
		if err != nil {
			return nil, err
		}
		return readResource(ctx, rel, nil)
	case driver.HasSchemePrefix(uri, "file"):
		u, err := url.Parse(uri)
		if err != nil {
			return nil, err
		}
		path, err := driver.FileURLPath(u, runtime.GOOS == "windows")
		if err != nil {
			return nil, fmt.Errorf("imageload: %s: %w", uri, err)
		}
		return readFile(ctx, path, progress)
	case strings.HasPrefix(uri, "http://"), strings.HasPrefix(uri, "https://"):
		if !shouldSkipDiskCache(headers) {
			if c := disk.Load(); c != nil {
				return c.fetchWithHeaders(ctx, uri, headers, reread, progress)
			}
		}
		if len(headers) > 0 {
			resp, hops, _, _, err := getWithHeadersAndRedirects(ctx, uri, headers, nil, nil, progress)
			if err != nil {
				return nil, err
			}
			if resp.Status != 200 && resp.Status != 203 {
				return nil, fmt.Errorf("imageload: %s: status %d", hops[len(hops)-1], resp.Status)
			}
			return resp.Body, nil
		}
		resp, err := get(ctx, uri, Header{}, progress)
		if err != nil {
			return nil, err
		}
		if resp.Status != 200 {
			return nil, fmt.Errorf("imageload: %s: status %d", uri, resp.Status)
		}
		return resp.Body, nil
	}
	return readFile(ctx, uri, progress)
}

const (
	// fileReadChunk bounds each Read during local file loads so cancelling ctx
	// stops large reads (e.g. from network-mounted volumes) promptly.
	fileReadChunk = 256 << 10
	// fileReadMaxInitCap caps the initial buffer preallocation for local file reads.
	fileReadMaxInitCap = 64 << 20
)

func fileReadInitCap(total int64) int64 {
	if total <= 0 {
		return 32 << 10
	}
	// +1 lets the final Read see io.EOF without reallocating the buffer.
	return min(total, fileReadMaxInitCap-1) + 1
}

func readFile(ctx context.Context, path string, progress Progress) ([]byte, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	limit := DownloadLimit()
	info, err := f.Stat()
	if err != nil {
		return nil, err
	}
	// Devices, pipes, sockets, and directories never end or never
	// hold an image. ModeIrregular (Windows reparse placeholders,
	// readable files of untyped kind) passes: the size gate here
	// and the read limit in readContext bound it like any file.
	if info.IsDir() || info.Mode()&(os.ModeDevice|os.ModeNamedPipe|os.ModeSocket|os.ModeCharDevice) != 0 {
		return nil, fmt.Errorf("imageload: %s is not a regular file", path)
	}
	if info.Size() > limit {
		return nil, fmt.Errorf("%w (limit %d bytes)", ErrResponseTooLarge, limit)
	}
	return readContext(ctx, f, info.Size(), limit, progress)
}

// readContext reads r to its end like ReadAllLimit, in fileReadChunk
// reads so cancelling ctx stops large reads promptly, and refuses more
// than limit bytes so a file growing past its stated size (or a stream
// whose size stat reported as 0) stays bounded too.
func readContext(ctx context.Context, r io.Reader, total, limit int64, progress Progress) ([]byte, error) {
	if limit <= 0 {
		limit = DownloadLimit()
	}
	maxRead := limit
	if maxRead < math.MaxInt64 {
		maxRead = limit + 1
	}
	initCap := min(fileReadInitCap(total), maxRead)
	buf := make([]byte, 0, int(initCap))
	for {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		if len(buf) == cap(buf) {
			nextCap := min(max(int64(cap(buf))*2, int64(fileReadChunk)), maxRead)
			if nextCap <= int64(len(buf)) {
				return nil, fmt.Errorf("%w (limit %d bytes)", ErrResponseTooLarge, limit)
			}
			grown := make([]byte, len(buf), int(nextCap))
			copy(grown, buf)
			buf = grown
		}
		end := int(min(int64(len(buf))+fileReadChunk, int64(cap(buf)), maxRead))
		n, err := r.Read(buf[len(buf):end])
		buf = buf[:len(buf)+n]
		if int64(len(buf)) > limit {
			return nil, fmt.Errorf("%w (limit %d bytes)", ErrResponseTooLarge, limit)
		}
		if cerr := ctx.Err(); cerr != nil {
			return nil, cerr
		}
		if n > 0 && progress != nil {
			progress(int64(len(buf)), max(total, 0))
		}
		if errors.Is(err, io.EOF) {
			if cerr := ctx.Err(); cerr != nil {
				return nil, cerr
			}
			if len(buf) == 0 {
				return []byte{}, nil
			}
			return buf, nil
		}
		if err != nil {
			return nil, err
		}
	}
}

const (
	readAllMinInitCap = 32 << 10
	readAllMaxInitCap = 4 << 20
)

func readAllInitCap(total, limit int64) int {
	c := min(max(total, int64(readAllMinInitCap)), int64(readAllMaxInitCap))
	if limit > 0 && limit < c {
		// +1 lets the read detect a body exceeding limit in one step.
		if limit < math.MaxInt64 {
			c = limit + 1
		} else {
			c = limit
		}
	}
	return int(c)
}

// ReadAll reads r to its end, total bytes long or 0 when unknown,
// calling progress as it goes: what an HTTP client reads a body with.
// It caps initial slice preallocation and enforces DownloadLimit.
func ReadAll(r io.Reader, total int64, progress Progress) ([]byte, error) {
	return ReadAllLimit(r, total, DownloadLimit(), progress)
}

// ReadAllLimit reads r to its end up to limit bytes (defaulting to
// DownloadLimit when limit <= 0), capping initial slice preallocation against
// untrusted Content-Length headers and returning ErrResponseTooLarge when the
// stream exceeds limit.
func ReadAllLimit(r io.Reader, total, limit int64, progress Progress) ([]byte, error) {
	if limit <= 0 {
		limit = DownloadLimit()
	}
	maxRead := limit
	if maxRead < math.MaxInt64 {
		maxRead = limit + 1
	}
	buf := make([]byte, 0, readAllInitCap(total, limit))
	for {
		if int64(len(buf)) > limit {
			return nil, fmt.Errorf("%w (limit %d bytes)", ErrResponseTooLarge, limit)
		}
		if len(buf) == cap(buf) {
			nextCap := min(max(int64(cap(buf))*2, int64(readAllMinInitCap)), maxRead)
			if nextCap <= int64(len(buf)) {
				return nil, fmt.Errorf("%w (limit %d bytes)", ErrResponseTooLarge, limit)
			}
			grown := make([]byte, len(buf), int(nextCap))
			copy(grown, buf)
			buf = grown
		}
		end := min(int64(cap(buf)), maxRead)
		n, err := r.Read(buf[len(buf):int(end)])
		buf = buf[:len(buf)+n]
		if int64(len(buf)) > limit {
			return nil, fmt.Errorf("%w (limit %d bytes)", ErrResponseTooLarge, limit)
		}
		if n > 0 && progress != nil {
			progress(int64(len(buf)), max(total, 0))
		}
		if err == io.EOF {
			return buf, nil
		}
		if err != nil {
			return nil, err
		}
	}
}

// Copy streams r into w to its end, total bytes long or 0 when unknown,
// calling progress as bytes are written: what a streaming HTTP client writes a
// body to disk with.
func Copy(w io.Writer, r io.Reader, total int64, progress Progress) (int64, error) {
	buf := make([]byte, 32<<10)
	var loaded int64
	for {
		n, err := r.Read(buf)
		if n > 0 {
			if _, werr := w.Write(buf[:n]); werr != nil {
				return loaded, werr
			}
			loaded += int64(n)
			if progress != nil {
				progress(loaded, max(total, 0))
			}
		}
		if err == io.EOF {
			return loaded, nil
		}
		if err != nil {
			return loaded, err
		}
	}
}

func decodeDataURI(uri string) ([]byte, error) {
	meta, payload, ok := strings.Cut(uri[len("data:"):], ",")
	if !ok {
		return nil, errors.New("imageload: malformed data URI")
	}
	if strings.HasSuffix(meta, ";base64") {
		return base64.StdEncoding.DecodeString(payload)
	}
	s, err := url.PathUnescape(payload)
	return []byte(s), err
}

// lru is a byte-bounded least-recently-used cache whose pinned (kept) entries stay out of eviction until released.
type lru struct {
	limit       int64
	totalBytes  int64
	unkeptBytes int64
	order       *list.List // front = most recently used, back = least recently used
	items       map[string]*list.Element
	kept        map[string]int
	keptByOwner map[any]map[string]int
}

type entry struct {
	key          string
	data         []byte
	hops         []string
	hopsVerified bool
}

func newLRU(limit int64) *lru {
	if limit < 0 {
		limit = 0
	}
	return &lru{limit: limit}
}

func (c *lru) get(key string) (*entry, bool) {
	if e, ok := c.items[key]; ok {
		c.order.MoveToFront(e)
		return e.Value.(*entry), true
	}
	return nil, false
}

func (c *lru) put(key string, data []byte, hops []string, hopsVerified bool) {
	n := int64(len(data))
	isKept := c.kept[key] > 0
	if e, ok := c.items[key]; ok {
		old := int64(len(e.Value.(*entry).data))
		c.totalBytes -= old
		if !isKept {
			c.unkeptBytes -= old
		}
		c.order.Remove(e)
		delete(c.items, key)
	}
	if !isKept && (c.limit == 0 || n > c.limit) {
		c.evict()
		return
	}
	if c.order == nil {
		c.order = list.New()
		c.items = map[string]*list.Element{}
	}
	c.items[key] = c.order.PushFront(&entry{key: key, data: data, hops: hops, hopsVerified: hopsVerified})
	c.totalBytes += n
	if !isKept {
		c.unkeptBytes += n
	}
	c.evict()
}

func (c *lru) setLimit(maxBytes int64) {
	if maxBytes < 0 {
		maxBytes = 0
	}
	c.limit = maxBytes
	c.evict()
}

func (c *lru) keep(owner any, key string) {
	if c.kept == nil {
		c.kept = map[string]int{}
	}
	wasKept := c.kept[key] > 0
	c.kept[key]++
	if owner != nil {
		if c.keptByOwner == nil {
			c.keptByOwner = map[any]map[string]int{}
		}
		m := c.keptByOwner[owner]
		if m == nil {
			m = map[string]int{}
			c.keptByOwner[owner] = m
		}
		m[key]++
	}
	if !wasKept {
		if e, ok := c.items[key]; ok {
			c.unkeptBytes -= int64(len(e.Value.(*entry).data))
		}
	}
}

func (c *lru) release(owner any, key string) {
	if owner != nil {
		m := c.keptByOwner[owner]
		if m == nil || m[key] == 0 {
			return
		}
		if m[key]--; m[key] == 0 {
			delete(m, key)
			if len(m) == 0 {
				delete(c.keptByOwner, owner)
			}
		}
	} else if c.kept[key] == 0 {
		return
	}
	if c.kept[key] <= 1 {
		delete(c.kept, key)
		if e, ok := c.items[key]; ok {
			c.unkeptBytes += int64(len(e.Value.(*entry).data))
		}
		c.evict()
	} else {
		c.kept[key]--
	}
}

func (c *lru) releaseOwner(owner any) {
	m := c.keptByOwner[owner]
	if len(m) == 0 {
		return
	}
	delete(c.keptByOwner, owner)
	for key, n := range m {
		if c.kept[key] <= n {
			delete(c.kept, key)
			if e, ok := c.items[key]; ok {
				c.unkeptBytes += int64(len(e.Value.(*entry).data))
			}
		} else {
			c.kept[key] -= n
		}
	}
	c.evict()
}

func (c *lru) evict() {
	if c.order == nil {
		return
	}
	for e := c.order.Back(); e != nil && (c.unkeptBytes > c.limit || c.limit == 0); {
		prev := e.Prev()
		ent := e.Value.(*entry)
		if c.kept[ent.key] == 0 {
			n := int64(len(ent.data))
			c.order.Remove(e)
			delete(c.items, ent.key)
			c.totalBytes -= n
			c.unkeptBytes -= n
		}
		e = prev
	}
}

func (c *lru) trim() {
	if c.order == nil {
		return
	}
	for e := c.order.Back(); e != nil; {
		prev := e.Prev()
		ent := e.Value.(*entry)
		if c.kept[ent.key] == 0 {
			n := int64(len(ent.data))
			c.order.Remove(e)
			delete(c.items, ent.key)
			c.totalBytes -= n
			c.unkeptBytes -= n
		}
		e = prev
	}
}
