package driver

// Shareable reports whether d is an immutable static drawing whose raster
// a platform may share by pointer across the views that show it and the
// views that show it again after a remount: not pooled, as a pooled
// drawing is reset in place once released, and with no bound slots, view
// paints or offscreen sources, which change what it draws.
func (d *Drawing) Shareable() bool {
	if d == nil || d.Pooled() || len(d.Slots) > 0 || len(d.ViewPaints) > 0 {
		return false
	}
	for i := range d.Images {
		if d.Images[i].Offscreen != nil {
			return false
		}
	}
	return true
}

// Bounds of the static canvas rasters a window keeps (RasterCache).
const (
	MaxCachedRasters      = 256
	MaxCachedRasterPixels = 16 * 1024 * 1024
	// MaxCachedRasterEntry is the most pixels one kept raster has.
	MaxCachedRasterEntry = MaxCachedRasterPixels / 4
)

// RasterCache keeps the rasters of shareable drawings (Drawing.Shareable)
// that a platform reuses across views and remounts instead of playing the
// drawing again, at most MaxCachedRasters of them and
// MaxCachedRasterPixels in all, the least recently used going first. It
// owns one reference to each raster it keeps and hands it to release when
// the raster goes. The zero value is empty and ready; it is not safe for
// concurrent use.
type RasterCache[K comparable, V any] struct {
	release    func(V)
	head, tail *rasterEntry[K, V]
	count      int
	entries    map[K]*rasterEntry[K, V]
	pixels     int
	// seen are keys looked up once and not kept (Seen).
	seen map[K]struct{}
}

type rasterEntry[K comparable, V any] struct {
	key        K
	raster     V
	pixels     int
	prev, next *rasterEntry[K, V]
}

// NewRasterCache returns an empty cache that hands the rasters it lets go
// to release, which may be nil.
func NewRasterCache[K comparable, V any](release func(V)) *RasterCache[K, V] {
	return &RasterCache[K, V]{release: release}
}

func (c *RasterCache[K, V]) moveToFront(ent *rasterEntry[K, V]) {
	if c.head == ent {
		return
	}
	if ent.prev != nil {
		ent.prev.next = ent.next
	}
	if ent.next != nil {
		ent.next.prev = ent.prev
	} else {
		c.tail = ent.prev
	}
	ent.prev = nil
	ent.next = c.head
	if c.head != nil {
		c.head.prev = ent
	} else {
		c.tail = ent
	}
	c.head = ent
}

func (c *RasterCache[K, V]) pushFront(ent *rasterEntry[K, V]) {
	ent.prev = nil
	ent.next = c.head
	if c.head != nil {
		c.head.prev = ent
	} else {
		c.tail = ent
	}
	c.head = ent
	c.count++
}

func (c *RasterCache[K, V]) popBack() *rasterEntry[K, V] {
	ent := c.tail
	if ent == nil {
		return nil
	}
	c.tail = ent.prev
	if c.tail != nil {
		c.tail.next = nil
	} else {
		c.head = nil
	}
	ent.prev = nil
	ent.next = nil
	c.count--
	return ent
}

// Get returns the raster kept for k, as the most recently used, without a
// reference of the caller's own.
func (c *RasterCache[K, V]) Get(k K) (V, bool) {
	if c != nil {
		if ent, ok := c.entries[k]; ok {
			c.moveToFront(ent)
			return ent.raster, true
		}
	}
	var zero V
	return zero, false
}

// Seen reports whether k was asked about before since it was last let go,
// and remembers it: a platform for which keeping a raster costs more than
// playing the drawing once keeps it only once a second view, or a
// remount, shows the drawing. c must not be nil.
func (c *RasterCache[K, V]) Seen(k K) bool {
	if _, ok := c.entries[k]; ok {
		return true
	}
	if _, ok := c.seen[k]; ok {
		return true
	}
	if c.seen == nil || len(c.seen) >= MaxCachedRasters {
		c.seen = make(map[K]struct{})
	}
	c.seen[k] = struct{}{}
	return false
}

// Put keeps raster, of pixels pixels, for k, taking the caller's
// reference to it, and lets the least recently used rasters go past the
// bounds. It reports false, keeping nothing, when the raster is larger
// than MaxCachedRasterEntry: the reference stays the caller's.
func (c *RasterCache[K, V]) Put(k K, raster V, pixels int) bool {
	if pixels <= 0 || pixels > MaxCachedRasterEntry {
		return false
	}
	if len(c.seen) > 0 {
		delete(c.seen, k)
	}
	if c.entries == nil {
		c.entries = make(map[K]*rasterEntry[K, V])
	}
	if ent, ok := c.entries[k]; ok {
		c.drop(ent.raster)
		c.pixels += pixels - ent.pixels
		ent.raster, ent.pixels = raster, pixels
		c.moveToFront(ent)
	} else {
		var ent *rasterEntry[K, V]
		// Reuse the tail entry when eviction is guaranteed, avoiding heap
		// allocation on steady-state LRU churn.
		if c.tail != nil && (c.count >= MaxCachedRasters || c.pixels+pixels > MaxCachedRasterPixels) {
			ent = c.popBack()
			delete(c.entries, ent.key)
			c.pixels -= ent.pixels
			oldRaster := ent.raster
			ent.key, ent.raster, ent.pixels = k, raster, pixels
			c.pushFront(ent)
			c.entries[k] = ent
			c.pixels += pixels
			c.drop(oldRaster)
		} else {
			ent = &rasterEntry[K, V]{key: k, raster: raster, pixels: pixels}
			c.pushFront(ent)
			c.entries[k] = ent
			c.pixels += pixels
		}
	}
	for c.count > MaxCachedRasters || c.pixels > MaxCachedRasterPixels {
		ent := c.popBack()
		delete(c.entries, ent.key)
		c.pixels -= ent.pixels
		c.drop(ent.raster)
	}
	return true
}

// Len is how many rasters c keeps.
func (c *RasterCache[K, V]) Len() int {
	if c == nil {
		return 0
	}
	return c.count
}

// Pixels is how many pixels the rasters c keeps have in all.
func (c *RasterCache[K, V]) Pixels() int {
	if c == nil {
		return 0
	}
	return c.pixels
}

// Clear lets every raster go.
func (c *RasterCache[K, V]) Clear() {
	if c == nil {
		return
	}
	for ent := c.head; ent != nil; ent = ent.next {
		c.drop(ent.raster)
	}
	c.head, c.tail, c.count = nil, nil, 0
	clear(c.entries)
	clear(c.seen)
	c.pixels = 0
}

func (c *RasterCache[K, V]) drop(raster V) {
	if c.release != nil {
		c.release(raster)
	}
}
