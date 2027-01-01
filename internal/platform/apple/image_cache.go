//go:build darwin

package apple

import (
	"container/list"
	"math"
	"os"
	"sync"

	"github.com/nsgo-dev/nsgo/internal/driver"
	"github.com/nsgo-dev/nsgo/internal/platform/imageload"
	"github.com/nsgo-dev/nsgo/internal/sysdigest"
)

const decodedCacheMaxEntries = 256

type decodedCacheKey struct {
	uri      string
	headers  string
	dataHash [32]byte
	hasData  bool
	version  uint64
	mode     driver.ResizeMode
	sampling driver.ImageSampling
	still    bool
	limit    int
	viewW    int
	viewH    int
	ratio    int
	scale    int
	space    uintptr
}

type decodedCacheEntry struct {
	key      decodedCacheKey
	img      decoded
	bytes    int64
	elem     *list.Element
	filePath string
	fileSize int64
	modTime  int64
}

type decodedImageCache struct {
	mu      sync.Mutex
	entries map[decodedCacheKey]*decodedCacheEntry
	order   *list.List
	bytes   int64
	limit   int64
}

func newDecodedImageCache(limit int64) *decodedImageCache {
	if limit < 0 {
		limit = 0
	}
	return &decodedImageCache{
		entries: make(map[decodedCacheKey]*decodedCacheEntry, 64),
		order:   list.New(),
		limit:   limit,
	}
}

var decodedCache = newDecodedImageCache(driver.DefaultImageCacheLimit)

// bucketPixels rounds points*ratio up to a step that stays within redecode's [0.75, 1.25] tolerance band across all sizes, so views of different icon sizes (e.g. 14 pt vs 24 pt) neither share a blurry decode nor redecode-loop.
func bucketPixels(points, ratio float64) int {
	px := points * max(ratio, 1)
	if px <= 0 {
		return 0
	}
	var step float64
	switch {
	case px <= 16:
		return int(math.Ceil(px))
	case px <= 32:
		step = 4
	case px <= 64:
		step = 8
	case px <= 128:
		step = 16
	case px <= 256:
		step = 32
	default:
		step = 64
	}
	return int(math.Ceil(px/step)) * int(step)
}

func makeDecodedKey(src driver.ImageSource, r request) (decodedCacheKey, bool) {
	return makeDecodedKeyHashed(src, r, nil)
}

// makeDecodedKeyHashed is makeDecodedKey with the SHA-256 of src.Data already computed, or nil to hash it.
func makeDecodedKeyHashed(src driver.ImageSource, r request, sum *[32]byte) (decodedCacheKey, bool) {
	if (src.URI == "" && len(src.Data) == 0) || src.Compressed != nil || src.Pixels != nil || src.Offscreen != nil || driver.ImageSourceCheck(src) != nil {
		return decodedCacheKey{}, false
	}
	if r.blur > 0 {
		return decodedCacheKey{}, false
	}
	scale := r.scale
	if scale <= 0 {
		scale = 1
	}
	key := decodedCacheKey{
		version:  src.Version,
		sampling: r.sampling,
		still:    r.still,
		scale:    int(math.Round(scale * 100)),
		space:    r.space,
	}
	if len(src.Data) > 0 {
		key.hasData = true
		if sum != nil {
			key.dataHash = *sum
		} else {
			key.dataHash = sysdigest.Sum256(src.Data)
		}
	} else {
		key.uri = src.URI
		if driver.HasSchemePrefix(src.URI, "http") || driver.HasSchemePrefix(src.URI, "https") {
			key.headers = driver.ImageHeadersKey(src.Headers)
		}
	}
	if r.sampling == driver.ImageSamplingNearest {
		return key, true
	}
	ratio := max(r.ratio, 1)
	key.mode = r.mode
	key.limit = r.limit
	key.ratio = int(math.Round(ratio * 10))
	if r.mode != driver.Center && r.view.Width > 0 && r.view.Height > 0 {
		key.viewW = bucketPixels(r.view.Width, ratio)
		key.viewH = bucketPixels(r.view.Height, ratio)
	}
	return key, true
}

func (c *decodedImageCache) get(key decodedCacheKey) (decoded, bool) {
	c.mu.Lock()
	e, ok := c.entries[key]
	if !ok || e.img.image == 0 {
		c.mu.Unlock()
		return decoded{}, false
	}
	fp, fsize, fmtime := e.filePath, e.fileSize, e.modTime
	if fp == "" {
		c.order.MoveToFront(e.elem)
		out := e.img
		out.image = Retain(e.img.image)
		out.alpha = nil
		c.mu.Unlock()
		return out, true
	}
	c.mu.Unlock()

	info, err := os.Stat(fp)
	if err != nil || !info.Mode().IsRegular() || info.Size() != fsize || info.ModTime().UnixNano() != fmtime {
		c.mu.Lock()
		if cur, ok := c.entries[key]; ok && cur == e {
			c.removeLocked(cur)
		}
		c.mu.Unlock()
		return decoded{}, false
	}

	c.mu.Lock()
	defer c.mu.Unlock()
	cur, ok := c.entries[key]
	if !ok || cur != e || cur.img.image == 0 {
		return decoded{}, false
	}
	c.order.MoveToFront(cur.elem)
	out := cur.img
	out.image = Retain(cur.img.image)
	out.alpha = nil
	return out, true
}

func (c *decodedImageCache) put(key decodedCacheKey, d decoded) {
	c.putWithFile(key, d, "", 0, 0)
}

func (c *decodedImageCache) putFile(key decodedCacheKey, d decoded, lf imageload.LocalFile) {
	c.putWithFile(key, d, lf.Path, lf.Size, lf.ModTime)
}

func decodedBytes(img uintptr) int64 {
	w, h := cgImageGetWidth(img), cgImageGetHeight(img)
	if w <= 0 || h <= 0 {
		return 0
	}
	sz := int64(w) * int64(h) * 4
	if cgImageGetBytesPerRow != nil {
		if bpr := int64(cgImageGetBytesPerRow(img)); bpr > 0 {
			if actual := bpr * int64(h); actual > sz {
				sz = actual
			}
		}
	}
	return sz
}

// share caches d under key or, when a matching entry was already cached by a concurrent decode, releases d and returns a retained reference to the cached CGImage so views loading the same asset simultaneously share one backing store.
func (c *decodedImageCache) share(key decodedCacheKey, d decoded, lf imageload.LocalFile, isLocal bool) decoded {
	if d.image == 0 || len(d.frames) > 1 {
		return d
	}
	sz := decodedBytes(d.image)
	if sz <= 0 {
		return d
	}
	var filePath string
	var fileSize, modTime int64
	if isLocal {
		filePath, fileSize, modTime = lf.Path, lf.Size, lf.ModTime
	}
	c.mu.Lock()
	if c.limit == 0 || sz > c.limit/4 {
		c.mu.Unlock()
		return d
	}
	if old, ok := c.entries[key]; ok && old.img.image != 0 {
		if !isLocal || (old.filePath == filePath && old.fileSize == fileSize && old.modTime == modTime) {
			c.order.MoveToFront(old.elem)
			shared := old.img
			shared.image = Retain(old.img.image)
			shared.alpha = nil
			c.mu.Unlock()
			d.release()
			return shared
		}
		c.removeLocked(old)
	}
	stored := d
	stored.image = Retain(d.image)
	stored.frames = nil
	stored.delays = nil
	stored.alpha = nil
	e := &decodedCacheEntry{
		key:      key,
		img:      stored,
		bytes:    sz,
		filePath: filePath,
		fileSize: fileSize,
		modTime:  modTime,
	}
	e.elem = c.order.PushFront(e)
	c.entries[key] = e
	c.bytes += sz
	c.evictLocked()
	c.mu.Unlock()
	return d
}

func (c *decodedImageCache) putWithFile(key decodedCacheKey, d decoded, filePath string, fileSize, modTime int64) {
	if d.image == 0 || len(d.frames) > 1 {
		return
	}
	sz := decodedBytes(d.image)
	if sz <= 0 {
		return
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.limit == 0 || sz > c.limit/4 {
		return
	}
	if old, ok := c.entries[key]; ok {
		c.removeLocked(old)
	}
	stored := d
	stored.image = Retain(d.image)
	stored.frames = nil
	stored.delays = nil
	stored.alpha = nil
	e := &decodedCacheEntry{
		key:      key,
		img:      stored,
		bytes:    sz,
		filePath: filePath,
		fileSize: fileSize,
		modTime:  modTime,
	}
	e.elem = c.order.PushFront(e)
	c.entries[key] = e
	c.bytes += sz
	c.evictLocked()
}

func (c *decodedImageCache) setLimit(maxBytes int64) {
	if maxBytes < 0 {
		maxBytes = 0
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	c.limit = maxBytes
	c.evictLocked()
}

func (c *decodedImageCache) removeLocked(e *decodedCacheEntry) {
	delete(c.entries, e.key)
	c.order.Remove(e.elem)
	c.bytes -= e.bytes
	Release(e.img.image)
	e.img.image = 0
}

func (c *decodedImageCache) evictLocked() {
	for (c.bytes > c.limit || len(c.entries) > decodedCacheMaxEntries || (c.limit == 0 && len(c.entries) > 0)) && c.order.Len() > 0 {
		back := c.order.Back()
		if back == nil {
			break
		}
		c.removeLocked(back.Value.(*decodedCacheEntry))
	}
}

func (c *decodedImageCache) clear() {
	c.mu.Lock()
	defer c.mu.Unlock()
	for _, e := range c.entries {
		Release(e.img.image)
		e.img.image = 0
	}
	clear(c.entries)
	c.order.Init()
	c.bytes = 0
}

// TrimBackgroundCaches lets go of the shared caches kept only to draw faster
// as the app goes to the background, once its surfaces have let go of their
// own (Effects.Trim): the decoded CGImages and static drawings' rasters,
// then canvasImages' unkept images (nil when the app draws none).
// imageload's encoded bytes stay, as memory pressure alone drops them. Main
// thread only.
func TrimBackgroundCaches(canvasImages func()) {
	decodedCache.clear()
	TrimCanvasRasters()
	TrimCanvasShadows()
	if canvasImages != nil {
		canvasImages()
	}
}

// BackgroundTrim lets go of caches kept only to draw faster once the app
// goes to the background, and again only after it has shown since.
type BackgroundTrim struct{ trimmed bool }

// Sync records whether the app is in the background and calls trim as it
// gets there, reporting whether it did.
func (b *BackgroundTrim) Sync(background bool, trim func()) bool {
	if was := b.trimmed; was || !background {
		b.trimmed = background
		return false
	}
	b.trimmed = true
	trim()
	return true
}

// TrimImageCache drops unkept entries from imageload's encoded byte cache and
// clears Apple's decoded CGImage view cache without changing their budgets.
func TrimImageCache() {
	imageload.Trim()
	decodedCache.clear()
}
