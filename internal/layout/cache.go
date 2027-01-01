package layout

import "math"

// cacheSize is the number of size measurements a node keeps.
const cacheSize = 9

var (
	infinityBits    = math.Float32bits(float32(math.Inf(1)))
	negInfinityBits = math.Float32bits(float32(math.Inf(-1)))
)

// A cacheKey packs two float32s per u64. The values are never negative, so
// the requested axis is packed into the sign bits of the parent size.
const (
	signBit1         uint64 = 1 << 63
	signBit2         uint64 = 1 << 31
	bothSignBitsMask        = signBit1 | signBit2
	nonSignBitsMask         = ^bothSignBitsMask
	xAxisValueMask   uint64 = uint64(math.MaxUint32) << 32
)

// Cache modes: a cache holds results of one sizing mode and margin
// collapsibility.
const (
	cacheInherentSize uint8 = 1 << iota
	cacheCollapsibleStart
	cacheCollapsibleEnd
)

const (
	keyDefiniteWidth uint8 = 1 << iota
	keyDefiniteHeight
	keyIgnoreSizeConstraints
	keyBaseline
)

type cacheKey struct {
	kdAvailableSpace uint64
	parentSize       uint64
	flags            uint8
}

func optionCacheKey(o Opt) uint32 {
	if o.Valid {
		return math.Float32bits(o.Value)
	}
	return infinityBits
}

func spaceCacheKey(a AvailableSpace) uint32 {
	switch a.Kind {
	case SpaceMinContent:
		return negInfinityBits
	case SpaceMaxContent:
		return infinityBits
	}
	return math.Float32bits(-a.Value)
}

func mixedCacheKey(kd Opt, a AvailableSpace) uint32 {
	if kd.Valid {
		return math.Float32bits(kd.Value)
	}
	return spaceCacheKey(a)
}

var axisBitsTable = [3]uint64{
	requestHorizontal: signBit1,
	requestVertical:   signBit2,
	requestBoth:       bothSignBitsMask,
}

func newCacheKey(in *layoutInput) cacheKey {
	axisBits := axisBitsTable[in.axis]
	kd, as := in.knownDimensions, in.availableSpace
	parent := uint64(optionCacheKey(in.parentSize.Width))<<32 | uint64(optionCacheKey(in.parentSize.Height))
	var flags uint8
	if in.knownDimensionsAreDefinite.Width || !kd.Width.Valid {
		flags |= keyDefiniteWidth
	}
	if in.knownDimensionsAreDefinite.Height || !kd.Height.Valid {
		flags |= keyDefiniteHeight
	}
	if in.ignoreSizeConstraints {
		flags |= keyIgnoreSizeConstraints
	}
	if in.baseline {
		flags |= keyBaseline
	}
	return cacheKey{
		kdAvailableSpace: uint64(mixedCacheKey(kd.Width, as.Width))<<32 | uint64(mixedCacheKey(kd.Height, as.Height)),
		parentSize:       parent&nonSignBitsMask | axisBits,
		flags:            flags,
	}
}

func (k cacheKey) parentSizeBits() uint64 { return k.parentSize & nonSignBitsMask }

func (k cacheKey) xAxisParentSize() uint64 { return k.parentSize & (xAxisValueMask & nonSignBitsMask) }

func (k cacheKey) requestedAxisBits() uint64 { return k.parentSize & bothSignBitsMask }

// sizeIsValidFor reports whether a size measured for k answers other: a
// measurement of both axes answers any request.
func (k cacheKey) sizeIsValidFor(other cacheKey) bool {
	axis := k.requestedAxisBits()
	return axis == bothSignBitsMask || axis == other.requestedAxisBits()
}

func cacheModeOf(in *layoutInput) uint8 {
	var mode uint8
	if in.sizingMode == inherentSize {
		mode |= cacheInherentSize
	}
	if in.verticalMarginsAreCollapsible.Start {
		mode |= cacheCollapsibleStart
	}
	if in.verticalMarginsAreCollapsible.End {
		mode |= cacheCollapsibleEnd
	}
	return mode
}

type measureEntry struct {
	kdAvailableSpace    uint64
	parentSize          uint64
	size                Size[float32]
	flags               uint8
	ignoresParentHeight bool
}

func (e *measureEntry) matchesStoreKey(key cacheKey, ignoresParentHeight bool) bool {
	if e.kdAvailableSpace != key.kdAvailableSpace || e.flags != key.flags {
		return false
	}
	if e.parentSize == key.parentSize {
		return true
	}
	return e.ignoresParentHeight && ignoresParentHeight &&
		e.parentSize&(xAxisValueMask|bothSignBitsMask) == key.parentSize&(xAxisValueMask|bothSignBitsMask)
}

// cache is Taffy's Cache: one final layout and a few size measurements, all
// computed with one sizing mode and margin collapsibility. Measurements are
// replaced in a second-chance clock order.
type cache struct {
	final            layoutOutput
	measure          []measureEntry
	measureBuf       [2]measureEntry
	finalKdAvailable uint64
	finalParentSize  uint64
	recentlyUsed     uint16
	finalFlags       uint8
	filled           bool
	next             uint8
	mode             uint8
}

const (
	finalPresent uint8 = 1 << iota
	finalIgnoresParentHeight
	finalDefiniteWidth
	finalDefiniteHeight
	finalBaseline
)

func (c *cache) setFinalKey(k cacheKey) {
	c.finalKdAvailable = k.kdAvailableSpace
	c.finalParentSize = k.parentSize
}

func (c *cache) matchesFinal(key cacheKey) bool {
	// A layout with the baseline answers one without, not the reverse.
	if key.flags&keyBaseline != 0 && c.finalFlags&finalBaseline == 0 {
		return false
	}
	wantDef := uint8(0)
	if key.flags&keyDefiniteWidth != 0 {
		wantDef |= finalDefiniteWidth
	}
	if key.flags&keyDefiniteHeight != 0 {
		wantDef |= finalDefiniteHeight
	}
	return c.finalFlags&(finalPresent|finalDefiniteWidth|finalDefiniteHeight) == (finalPresent|wantDef) &&
		c.finalKdAvailable == key.kdAvailableSpace &&
		(c.finalParentSize == key.parentSize ||
			c.finalFlags&finalIgnoresParentHeight != 0 &&
				c.finalParentSize&(xAxisValueMask|bothSignBitsMask) == key.parentSize&(xAxisValueMask|bothSignBitsMask))
}

func (c *cache) get(in *layoutInput) (layoutOutput, bool) {
	return c.getKey(in.runMode, cacheModeOf(in), newCacheKey(in))
}

func (c *cache) getMeasure(cacheMode uint8, key cacheKey) (Size[float32], bool) {
	if c.mode != cacheMode || len(c.measure) == 0 {
		return Size[float32]{}, false
	}
	kd := key.kdAvailableSpace
	flags := key.flags
	keyAxis := key.parentSize & bothSignBitsMask
	keyParent := key.parentSize & nonSignBitsMask
	keyParentX := key.parentSize & (xAxisValueMask & nonSignBitsMask)
	for i := range c.measure {
		e := &c.measure[i]
		if e.kdAvailableSpace != kd || e.flags != flags {
			continue
		}
		axis := e.parentSize & bothSignBitsMask
		if axis != bothSignBitsMask && axis != keyAxis {
			continue
		}
		if e.parentSize&nonSignBitsMask == keyParent ||
			(e.ignoresParentHeight && e.parentSize&(xAxisValueMask&nonSignBitsMask) == keyParentX) {
			c.recentlyUsed |= 1 << i
			return e.size, true
		}
	}
	return Size[float32]{}, false
}

func (c *cache) getKey(mode runMode, cacheMode uint8, key cacheKey) (layoutOutput, bool) {
	if c.mode != cacheMode {
		return layoutOutput{}, false
	}
	switch mode {
	case performLayout:
		if c.matchesFinal(key) {
			return c.final.clone(), true
		}
	case computeSize:
		if sz, ok := c.getMeasure(cacheMode, key); ok {
			return outputFromOuterSize(sz), true
		}
	}
	return layoutOutput{}, false
}

func (c *cache) store(in *layoutInput, out *layoutOutput, ignoresParentHeight bool) {
	if in.runMode == performHiddenLayout {
		return
	}
	c.storeKey(in.runMode, cacheModeOf(in), newCacheKey(in), out, ignoresParentHeight)
}

func (c *cache) storeKey(mode runMode, cacheMode uint8, key cacheKey, out *layoutOutput, ignoresParentHeight bool) {
	if mode == performHiddenLayout {
		return
	}
	if c.mode != cacheMode {
		c.clear()
		c.mode = cacheMode
	}
	switch mode {
	case performLayout:
		c.filled = true
		c.setFinalKey(key)
		c.final = out.clone()
		f := finalPresent
		if ignoresParentHeight {
			f |= finalIgnoresParentHeight
		}
		if key.flags&keyDefiniteWidth != 0 {
			f |= finalDefiniteWidth
		}
		if key.flags&keyDefiniteHeight != 0 {
			f |= finalDefiniteHeight
		}
		if key.flags&keyBaseline != 0 {
			f |= finalBaseline
		}
		c.finalFlags = f
	case computeSize:
		// Measurements keep only the size, and a hit rebuilds the output from
		// it, losing margin-collapse metadata: outputs carrying some are not
		// cached.
		if out.marginsCanCollapseThrough || out.topMargin != (collapsibleMarginSet{}) ||
			out.bottomMargin != (collapsibleMarginSet{}) {
			return
		}
		c.filled = true
		for i := range c.measure {
			if c.measure[i].matchesStoreKey(key, ignoresParentHeight) {
				c.measure[i].parentSize = key.parentSize
				c.measure[i].size = out.size
				c.measure[i].ignoresParentHeight = ignoresParentHeight
				c.recentlyUsed |= 1 << i
				return
			}
		}
		entry := measureEntry{
			kdAvailableSpace:    key.kdAvailableSpace,
			parentSize:          key.parentSize,
			size:                out.size,
			flags:               key.flags,
			ignoresParentHeight: ignoresParentHeight,
		}
		if len(c.measure) < cacheSize {
			if c.measure == nil {
				c.measure = c.measureBuf[:0]
			} else if len(c.measure) == cap(c.measure) {
				// Grow directly from inline measureBuf (2) to cacheSize (9) in one step.
				grown := make([]measureEntry, len(c.measure), cacheSize)
				copy(grown, c.measure)
				c.measure = grown
			}
			i := len(c.measure)
			c.measure = append(c.measure, entry)
			c.recentlyUsed |= 1 << i
			c.next = uint8((i + 1) % cacheSize)
			return
		}
		for c.recentlyUsed&(1<<c.next) != 0 {
			c.recentlyUsed &^= 1 << c.next
			c.next++
			if c.next == cacheSize {
				c.next = 0
			}
		}
		i := c.next
		c.measure[i] = entry
		c.recentlyUsed |= 1 << i
		c.next++
		if c.next == cacheSize {
			c.next = 0
		}
	}
}

// clear empties the cache and reports whether it held anything.
// It leaves c.final intact so State can reuse it as Relayout's last output.
func (c *cache) clear() bool {
	if !c.filled {
		return false
	}
	c.finalFlags = 0
	c.measure = c.measure[:0]
	c.recentlyUsed = 0
	c.next = 0
	c.filled = false
	return true
}
