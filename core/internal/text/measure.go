// Package text holds core's internal text measurement cache, per-commit shared
// prepared text cache, cross-commit shared layout cache, and layout-hash
// helpers. It belongs to core's text subsystem and depends only on
// internal/driver, with no package initializers.
package text

import (
	"encoding/binary"
	"hash/maphash"
	"math"
	"time"

	"github.com/nsgo-dev/nsgo/internal/driver"
)

const (
	// MeasureCacheSize is the maximum number of size entries kept in each
	// generation of a MeasureCache.
	MeasureCacheSize = 1024
	// SharedPreparedSize is the maximum number of per-commit shared prepared
	// texts kept in each generation of a MeasureCache.
	SharedPreparedSize = 128
	// LaidCacheSize is the maximum number of cross-commit final text layouts
	// kept in each generation of a MeasureCache.
	LaidCacheSize = 512
)

// PreparedLease ref-counts one driver.PreparedText shared across equal text
// nodes on the single engine goroutine.
type PreparedLease struct {
	p    driver.PreparedText
	pool *MeasureCache
	refs int
}

// NewPreparedLease wraps p with an initial reference count of 1.
func NewPreparedLease(p driver.PreparedText) *PreparedLease {
	if p == nil {
		return nil
	}
	return &PreparedLease{p: p, refs: 1}
}

// NewLease wraps p with an initial reference count of 1, reusing a pooled
// lease from c when available.
func (c *MeasureCache) NewLease(p driver.PreparedText) *PreparedLease {
	if p == nil {
		return nil
	}
	if n := len(c.freeLeases); n > 0 {
		l := c.freeLeases[n-1]
		c.freeLeases[n-1] = nil
		c.freeLeases = c.freeLeases[:n-1]
		l.p = p
		l.pool = c
		l.refs = 1
		return l
	}
	return &PreparedLease{p: p, pool: c, refs: 1}
}

// Prepared returns the underlying driver.PreparedText.
func (l *PreparedLease) Prepared() driver.PreparedText {
	if l == nil {
		return nil
	}
	return l.p
}

// Retain increments l's reference count and returns l.
func (l *PreparedLease) Retain() *PreparedLease {
	if l == nil {
		return nil
	}
	l.refs++
	return l
}

// Release decrements l's reference count and releases the underlying
// PreparedText once no owners remain.
func (l *PreparedLease) Release() {
	if l == nil {
		return
	}
	l.refs--
	if l.refs <= 0 {
		if l.p != nil {
			l.p.Release()
			l.p = nil
		}
		if pool := l.pool; pool != nil {
			l.pool = nil
			if len(pool.freeLeases) < 256 {
				pool.freeLeases = append(pool.freeLeases, l)
			}
		}
	}
}

type sharedPreparedEntry struct {
	text  driver.AttributedText
	lease *PreparedLease
}

type laidKey struct {
	hash   uint64
	width  uint32
	height uint32
}

type laidEntry struct {
	text   driver.AttributedText
	layout driver.SharedTextLayout
}

// MeasureCache is what texts measured, per engine, as NSH's MeasureCache:
// sizes keyed by a hash of what lays a text out (its colors left out) and
// the width it wraps at, per-commit shared PreparedTexts (two generations of
// SharedPreparedSize), and cross-commit final TextLayouts (two generations of
// LaidCacheSize).
type MeasureCache struct {
	// Batcher, when the engine is one, measures the words of a text together.
	Batcher driver.TextBatcher

	seed     maphash.Seed
	now, old map[measureKey]driver.Size
	// baselines are the first baselines of the texts that views align by, made with the first of them.
	baselines map[measureKey]Baseline

	// Map values stay <= 2 bytes (indices into dense slice slabs) so Go's
	// map runtime never heap-allocates >128-byte AttributedText entries.
	sharedNow, sharedOld           map[uint64]uint16
	sharedSlotsNow, sharedSlotsOld []sharedPreparedEntry
	laidNow, laidOld               map[laidKey]uint16
	laidSlotsNow, laidSlotsOld     []laidEntry
	freeLeases                     []*PreparedLease

	// Counters for core.WorkCounts (never reset by Clear).
	Measures     uint64
	Hits         uint64
	Prepares     uint64
	PreparedHits uint64
	LaidShared   uint64

	// Timing controls whether text engine calls accumulate into Typeset
	// for core.CommitPhases.Text.
	Timing  bool
	Typeset time.Duration
}

// RecordTypeset adds d to the accumulated typesetting duration when Timing is enabled.
func (c *MeasureCache) RecordTypeset(d time.Duration) {
	if c.Timing {
		c.Typeset += d
	}
}

// TakeTypeset returns and resets the accumulated typesetting duration.
func (c *MeasureCache) TakeTypeset() time.Duration {
	d := c.Typeset
	c.Typeset = 0
	return d
}

// measureKey is a text's layout hash and a width; Auto is a NaN, which no
// map can key on, so it has a flag of its own.
type measureKey struct {
	text  uint64
	width float32
	auto  bool
}

func keyOf(text uint64, width driver.Points) measureKey {
	if width.IsAuto() {
		return measureKey{text: text, auto: true}
	}
	return measureKey{text: text, width: float32(width)}
}

// Baseline is how far a text's first baseline is below its top, where OK: not every engine tells.
type Baseline struct {
	Y  driver.Points
	OK bool
}

// Baseline returns the first baseline of the text of layout hash text laid out width points wide, calling measure when the cache has none.
func (c *MeasureCache) Baseline(text uint64, width driver.Points, measure func() Baseline) Baseline {
	k := keyOf(text, width)
	b, ok := c.baselines[k]
	if !ok {
		b = measure()
		if c.baselines == nil {
			c.baselines = map[measureKey]Baseline{}
		} else if len(c.baselines) >= MeasureCacheSize {
			clear(c.baselines)
		}
		c.baselines[k] = b
	}
	return b
}

// NewMeasureCache returns an empty MeasureCache with a fresh hash seed.
func NewMeasureCache() MeasureCache {
	return MeasureCache{
		seed:      maphash.MakeSeed(),
		now:       map[measureKey]driver.Size{},
		old:       map[measureKey]driver.Size{},
		sharedNow: map[uint64]uint16{},
		sharedOld: map[uint64]uint16{},
		laidNow:   map[laidKey]uint16{},
		laidOld:   map[laidKey]uint16{},
	}
}

// Len returns the total number of cached measurements across both generations.
func (c *MeasureCache) Len() int {
	return len(c.now) + len(c.old)
}

// SharedPreparedLen returns the total number of shared prepared texts currently held.
func (c *MeasureCache) SharedPreparedLen() int {
	return len(c.sharedNow) + len(c.sharedOld)
}

// LaidLen returns the total number of cached final text layouts currently held.
func (c *MeasureCache) LaidLen() int {
	return len(c.laidNow) + len(c.laidOld)
}

// Clear drops all cached sizes, shared prepared texts, and kept final layouts,
// releasing all retained references while keeping cumulative counters intact.
func (c *MeasureCache) Clear() {
	clear(c.now)
	clear(c.old)
	clear(c.baselines)
	c.ClearSharedPrepared()
	c.ClearLaid()
}

// ClearSharedPrepared releases all per-commit shared prepared texts.
func (c *MeasureCache) ClearSharedPrepared() {
	if len(c.sharedSlotsNow) == 0 && len(c.sharedSlotsOld) == 0 {
		return
	}
	if len(c.sharedSlotsNow) > 0 {
		for i := range c.sharedSlotsNow {
			if l := c.sharedSlotsNow[i].lease; l != nil {
				l.Release()
			}
		}
		clear(c.sharedSlotsNow)
		c.sharedSlotsNow = c.sharedSlotsNow[:0]
		clear(c.sharedNow)
	}
	if len(c.sharedSlotsOld) > 0 {
		for i := range c.sharedSlotsOld {
			if l := c.sharedSlotsOld[i].lease; l != nil {
				l.Release()
			}
		}
		clear(c.sharedSlotsOld)
		c.sharedSlotsOld = c.sharedSlotsOld[:0]
		clear(c.sharedOld)
	}
}

// ClearLaid releases all cached cross-commit final text layouts.
func (c *MeasureCache) ClearLaid() {
	if len(c.laidSlotsNow) == 0 && len(c.laidSlotsOld) == 0 {
		return
	}
	if len(c.laidSlotsNow) > 0 {
		for i := range c.laidSlotsNow {
			if l := c.laidSlotsNow[i].layout; l != nil {
				l.Release()
			}
		}
		clear(c.laidSlotsNow)
		c.laidSlotsNow = c.laidSlotsNow[:0]
		clear(c.laidNow)
	}
	if len(c.laidSlotsOld) > 0 {
		for i := range c.laidSlotsOld {
			if l := c.laidSlotsOld[i].layout; l != nil {
				l.Release()
			}
		}
		clear(c.laidSlotsOld)
		c.laidSlotsOld = c.laidSlotsOld[:0]
		clear(c.laidOld)
	}
}

func textsMatch(a, b *driver.AttributedText, colorsFromText bool) bool {
	if colorsFromText {
		return a.SameButColors(b)
	}
	return a.Equal(b)
}

// GetSharedPrepared returns a retained PreparedLease for an equal text cached
// during the current commit, or nil on a miss.
func (c *MeasureCache) GetSharedPrepared(hash uint64, at *driver.AttributedText, colorsFromText bool) *PreparedLease {
	if idx, ok := c.sharedNow[hash]; ok {
		e := &c.sharedSlotsNow[idx]
		if !textsMatch(&e.text, at, colorsFromText) {
			return nil
		}
		c.PreparedHits++
		return e.lease.Retain()
	}
	idx, ok := c.sharedOld[hash]
	if !ok {
		return nil
	}
	e := &c.sharedSlotsOld[idx]
	if !textsMatch(&e.text, at, colorsFromText) {
		return nil
	}
	entry := *e
	*e = sharedPreparedEntry{}
	delete(c.sharedOld, hash)
	c.PreparedHits++
	lease := entry.lease.Retain()
	c.insertSharedEntry(hash, entry)
	return lease
}

// PutSharedPrepared retains lease in the per-commit shared prepared cache.
func (c *MeasureCache) PutSharedPrepared(hash uint64, at *driver.AttributedText, lease *PreparedLease) {
	if lease == nil {
		return
	}
	c.insertSharedEntry(hash, sharedPreparedEntry{
		text:  *at,
		lease: lease.Retain(),
	})
}

func (c *MeasureCache) insertSharedEntry(hash uint64, entry sharedPreparedEntry) {
	if c.sharedNow == nil {
		c.sharedNow = map[uint64]uint16{}
		c.sharedOld = map[uint64]uint16{}
	}
	if idx, exists := c.sharedNow[hash]; exists {
		c.sharedSlotsNow[idx].lease.Release()
		c.sharedSlotsNow[idx] = entry
		return
	}
	if len(c.sharedSlotsNow) >= SharedPreparedSize {
		for i := range c.sharedSlotsOld {
			if l := c.sharedSlotsOld[i].lease; l != nil {
				l.Release()
			}
		}
		clear(c.sharedSlotsOld)
		c.sharedSlotsOld = c.sharedSlotsOld[:0]
		clear(c.sharedOld)
		c.sharedOld, c.sharedNow = c.sharedNow, c.sharedOld
		c.sharedSlotsOld, c.sharedSlotsNow = c.sharedSlotsNow, c.sharedSlotsOld
	}
	idx := uint16(len(c.sharedSlotsNow))
	c.sharedSlotsNow = append(c.sharedSlotsNow, entry)
	c.sharedNow[hash] = idx
}

func makeLaidKey(hash uint64, size driver.Size) laidKey {
	return laidKey{
		hash:   hash,
		width:  math.Float32bits(float32(size.Width)),
		height: math.Float32bits(float32(size.Height)),
	}
}

// LaidOut returns a retained SharedTextLayout cached for (hash, size) when the
// stored text matches at (exact equality, or ignoring colors when
// colorsFromText is true; decorations are always compared).
func (c *MeasureCache) LaidOut(hash uint64, size driver.Size, at *driver.AttributedText, colorsFromText bool) driver.SharedTextLayout {
	k := makeLaidKey(hash, size)
	if idx, ok := c.laidNow[k]; ok {
		e := &c.laidSlotsNow[idx]
		if !textsMatch(&e.text, at, colorsFromText) {
			return nil
		}
		c.LaidShared++
		e.layout.Retain()
		return e.layout
	}
	idx, ok := c.laidOld[k]
	if !ok {
		return nil
	}
	e := &c.laidSlotsOld[idx]
	if !textsMatch(&e.text, at, colorsFromText) {
		return nil
	}
	entry := *e
	*e = laidEntry{}
	delete(c.laidOld, k)
	c.LaidShared++
	entry.layout.Retain()
	c.insertLaidEntry(k, entry)
	return entry.layout
}

// HasLaid reports whether the cross-commit final layout cache already holds a
// layout matching (hash, size, at), without retaining it or incrementing
// LaidShared.
func (c *MeasureCache) HasLaid(hash uint64, size driver.Size, at *driver.AttributedText, colorsFromText bool) bool {
	k := makeLaidKey(hash, size)
	if idx, ok := c.laidNow[k]; ok {
		return textsMatch(&c.laidSlotsNow[idx].text, at, colorsFromText)
	}
	if idx, ok := c.laidOld[k]; ok {
		return textsMatch(&c.laidSlotsOld[idx].text, at, colorsFromText)
	}
	return false
}

// PutLaid retains layout in the cross-commit final layout cache under (hash, size).
func (c *MeasureCache) PutLaid(hash uint64, size driver.Size, at *driver.AttributedText, layout driver.SharedTextLayout) {
	if layout == nil {
		return
	}
	layout.Retain()
	c.insertLaidEntry(makeLaidKey(hash, size), laidEntry{
		text:   *at,
		layout: layout,
	})
}

// PutLaidIfAbsent retains layout in the cross-commit final layout cache under
// (hash, size) only when neither generation holds that key yet, avoiding
// redundant copies and atomic refcount churn when an outgoing node's layout is
// still warm in the cache.
func (c *MeasureCache) PutLaidIfAbsent(hash uint64, size driver.Size, at *driver.AttributedText, layout driver.SharedTextLayout) {
	if layout == nil {
		return
	}
	k := makeLaidKey(hash, size)
	if _, ok := c.laidNow[k]; ok {
		return
	}
	if _, ok := c.laidOld[k]; ok {
		return
	}
	layout.Retain()
	c.insertLaidEntry(k, laidEntry{
		text:   *at,
		layout: layout,
	})
}

func (c *MeasureCache) insertLaidEntry(k laidKey, entry laidEntry) {
	if c.laidNow == nil {
		c.laidNow = map[laidKey]uint16{}
		c.laidOld = map[laidKey]uint16{}
	}
	// Overwriting an entry already in the current generation does not rotate
	// generations, so ticking tables updating the same keys keep warm entries.
	if idx, exists := c.laidNow[k]; exists {
		c.laidSlotsNow[idx].layout.Release()
		c.laidSlotsNow[idx] = entry
		return
	}
	if len(c.laidSlotsNow) >= LaidCacheSize {
		for i := range c.laidSlotsOld {
			if l := c.laidSlotsOld[i].layout; l != nil {
				l.Release()
			}
		}
		clear(c.laidSlotsOld)
		c.laidSlotsOld = c.laidSlotsOld[:0]
		clear(c.laidOld)
		c.laidOld, c.laidNow = c.laidNow, c.laidOld
		c.laidSlotsOld, c.laidSlotsNow = c.laidSlotsNow, c.laidSlotsOld
	}
	idx := uint16(len(c.laidSlotsNow))
	c.laidSlotsNow = append(c.laidSlotsNow, entry)
	c.laidNow[k] = idx
}

// Has reports whether the cache already holds a measurement for (text, width).
func (c *MeasureCache) Has(text uint64, width driver.Points) bool {
	k := measureKey{text: text}
	if width.IsAuto() {
		k.auto = true
	} else {
		k.width = float32(width)
	}
	if _, ok := c.now[k]; ok {
		return true
	}
	_, ok := c.old[k]
	return ok
}

// Put stores a precomputed measurement for (text, width).
func (c *MeasureCache) Put(text uint64, width driver.Points, size driver.Size) {
	k := measureKey{text: text}
	if width.IsAuto() {
		k.auto = true
	} else {
		k.width = float32(width)
	}
	c.put(k, size)
}

// Size returns what p, prepared from a text of layout hash text, measures
// wrapped at width.
func (c *MeasureCache) Size(text uint64, p driver.PreparedText, width driver.Points) driver.Size {
	return c.SizeWith(text, width, func() driver.PreparedText { return p })
}

// SizeWith returns the cached measurement for (text, width), calling prepare
// only on a cache miss so texts whose measurement is already cached avoid
// preparing a fresh PreparedText.
func (c *MeasureCache) SizeWith(text uint64, width driver.Points, prepare func() driver.PreparedText) driver.Size {
	k := measureKey{text: text}
	if width.IsAuto() {
		k.auto = true
	} else {
		k.width = float32(width)
	}
	if s, ok := c.now[k]; ok {
		c.Hits++
		return s
	}
	s, ok := c.old[k]
	if ok {
		c.Hits++
	} else {
		p := prepare()
		if p == nil {
			return driver.Size{}
		}
		c.Measures++
		if c.Timing {
			started := time.Now()
			s = p.Measure(width)
			c.Typeset += time.Since(started)
		} else {
			s = p.Measure(width)
		}
	}
	c.put(k, s)
	return s
}

func (c *MeasureCache) put(k measureKey, s driver.Size) {
	if c.now == nil {
		c.now = map[measureKey]driver.Size{}
		c.old = map[measureKey]driver.Size{}
	}
	if len(c.now) >= MeasureCacheSize {
		if _, exists := c.now[k]; !exists {
			c.old, c.now = c.now, c.old
			clear(c.now)
		}
	}
	c.now[k] = s
}

func inlineExtent(s driver.Size, mode driver.WritingMode) driver.Points {
	if mode.IsVertical() {
		return s.Height
	}
	return s.Width
}

// Words returns how wide (or tall, for vertical text) each of words measures
// unwrapped, asking the Batcher for those not in the cache in one batch.
func (c *MeasureCache) Words(engine driver.TextEngine, words []driver.AttributedText) []driver.Points {
	widths := make([]driver.Points, len(words))
	var reqs []driver.TextMeasureRequest
	var asked []int // the word of each request
	hashes := make([]uint64, len(words))
	first := map[uint64]int{}
	for i := range words {
		h := c.Hash(&words[i])
		hashes[i] = h
		if _, ok := first[h]; ok {
			continue
		}
		first[h] = i
		if c.Has(h, driver.Auto) {
			widths[i] = inlineExtent(c.Size(h, nil, driver.Auto), words[i].Style.WritingMode)
			continue
		}
		reqs = append(reqs, driver.TextMeasureRequest{Prepared: engine.Prepare(&words[i]), MaxWidth: driver.Auto})
		asked = append(asked, i)
	}
	if len(reqs) > 0 {
		sizes, completed := c.Batcher.MeasureBatch(reqs)
		for k, r := range reqs {
			i := asked[k]
			if k < completed {
				c.Put(hashes[i], driver.Auto, sizes[k])
				widths[i] = inlineExtent(sizes[k], words[i].Style.WritingMode)
			} else {
				widths[i] = inlineExtent(c.Size(hashes[i], r.Prepared, driver.Auto), words[i].Style.WritingMode)
			}
			r.Prepared.Release()
		}
	}
	for i, h := range hashes {
		widths[i] = widths[first[h]]
	}
	return widths
}

// Word returns how wide (or tall, for vertical text) at measures unwrapped,
// preparing it only when the cache has not measured it. at is one word of a
// larger text, spans and attachments included, and the hash covers them.
func (c *MeasureCache) Word(engine driver.TextEngine, at *driver.AttributedText) driver.Points {
	h := c.Hash(at)
	k := measureKey{text: h, auto: true}
	if s, ok := c.now[k]; ok {
		c.Hits++
		return inlineExtent(s, at.Style.WritingMode)
	}
	s, ok := c.old[k]
	if ok {
		c.Hits++
	} else {
		c.Prepares++
		c.Measures++
		if c.Timing {
			started := time.Now()
			p := engine.Prepare(at)
			s = p.Measure(driver.Auto)
			p.Release()
			c.Typeset += time.Since(started)
		} else {
			p := engine.Prepare(at)
			s = p.Measure(driver.Auto)
			p.Release()
		}
	}
	c.put(k, s)
	return inlineExtent(s, at.Style.WritingMode)
}

type plainTextHashKey struct {
	text      string
	styleHash uint64
	maxLines  int
	ellipsize driver.EllipsizeMode
}

// StyleHash returns the layout hash of s (all of it except foreground and
// decoration colors) under c's seed, for reuse across content-only updates.
func (c *MeasureCache) StyleHash(s driver.TextStyle) uint64 {
	if c.seed == (maphash.Seed{}) {
		c.seed = maphash.MakeSeed()
	}
	return StyleHash(c.seed, s)
}

// StyleHash returns the layout hash of s (all of it except foreground and
// decoration colors) under seed.
func StyleHash(seed maphash.Seed, s driver.TextStyle) uint64 {
	k := driver.TextStyleKeyOf(s)
	k.Color, k.DecorationColor = 0, 0
	return maphash.Comparable(seed, k)
}

// Hash is the layout hash of at: what measuring it depends on, which is
// all of it but its colors and shadow.
func (c *MeasureCache) Hash(at *driver.AttributedText) uint64 {
	if c.seed == (maphash.Seed{}) {
		c.seed = maphash.MakeSeed()
	}
	return Hash(c.seed, at)
}

// HashWithStyle returns the layout hash of at given precomputed styleHash =
// c.StyleHash(at.Style).
func (c *MeasureCache) HashWithStyle(at *driver.AttributedText, styleHash uint64) uint64 {
	if c.seed == (maphash.Seed{}) {
		c.seed = maphash.MakeSeed()
	}
	return HashWithStyle(c.seed, at, styleHash)
}

// Hash is the layout hash of at under seed: what measuring it depends on,
// which is all of it but its colors and shadow.
func Hash(seed maphash.Seed, at *driver.AttributedText) uint64 {
	return HashWithStyle(seed, at, StyleHash(seed, at.Style))
}

// HashWithStyle is Hash using a precomputed StyleHash(seed, at.Style).
func HashWithStyle(seed maphash.Seed, at *driver.AttributedText, styleHash uint64) uint64 {
	if len(at.Spans) == 0 && len(at.Attachments) == 0 {
		return maphash.Comparable(seed, plainTextHashKey{
			text:      at.Text,
			styleHash: styleHash,
			maxLines:  at.MaxLines,
			ellipsize: at.Ellipsize,
		})
	}
	var h maphash.Hash
	h.SetSeed(seed)
	h.WriteByte(1)
	h.WriteString(at.Text)
	var b [32]byte
	binary.LittleEndian.PutUint64(b[0:8], styleHash)
	binary.LittleEndian.PutUint64(b[8:16], uint64(at.MaxLines))
	binary.LittleEndian.PutUint64(b[16:24], uint64(at.Ellipsize))
	binary.LittleEndian.PutUint64(b[24:32], uint64(len(at.Spans)))
	h.Write(b[:32])
	for _, sp := range at.Spans {
		binary.LittleEndian.PutUint64(b[0:8], uint64(sp.Start))
		binary.LittleEndian.PutUint64(b[8:16], uint64(sp.End))
		binary.LittleEndian.PutUint64(b[16:24], StyleHash(seed, sp.Style))
		h.Write(b[:24])
	}
	binary.LittleEndian.PutUint64(b[0:8], uint64(len(at.Attachments)))
	h.Write(b[:8])
	for _, a := range at.Attachments {
		binary.LittleEndian.PutUint64(b[0:8], uint64(a.Offset))
		binary.LittleEndian.PutUint64(b[8:16], uint64(math.Float32bits(float32(a.Size.Width)))<<32|uint64(math.Float32bits(float32(a.Size.Height))))
		binary.LittleEndian.PutUint64(b[16:24], uint64(a.Align)|uint64(math.Float32bits(float32(a.Descent)))<<32)
		h.Write(b[:24])
	}
	return h.Sum64()
}
