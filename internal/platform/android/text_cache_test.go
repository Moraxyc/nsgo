package android

import (
	"testing"

	"github.com/nsgo-dev/nsgo/internal/driver"
)

func TestTextCacheKeepsSurfaceDensityAndLegacyLayouts(t *testing.T) {
	var input writer
	for i, text := range []string{"main", "甲😀", "legacy"} {
		a := driver.AttributedText{
			Text: text,
			Style: driver.TextStyle{Font: driver.Font{
				Family: "serif", Language: "ja-JP", Size: 16,
			}},
		}
		var request writer
		request.u64(uint64(i + 1))
		request.byte(textPrepare)
		switch i {
		case 0:
			request.u32(1)
			writeTextPrepare(&request, &a, 0)
		case 1:
			a.MaxLines = 2
			a.Shadow = driver.TextShadow{Color: 0x112233ff, Offset: driver.Point{X: 2}}
			// Span hidden/link flags precede the surface ID, which the cache must still find.
			a.Spans = []driver.TextSpan{
				{Start: 0, End: 3, Style: a.Style, Hidden: true},
				{Start: 3, End: 7, Style: a.Style, Link: true},
			}
			request.u32(1)
			writeTextPrepare(&request, &a, 7)
		case 2:
			writeLegacyPreparedText(&request, 2, &a)
		}
		input.u32(uint32(len(request.buf)))
		input.buf = append(input.buf, request.buf...)
	}
	runJavaAlgorithm(t, "pipe", "TextCacheCheck", input.buf, "Protocol", "NsgoBillingBridge", "NsgoGoogleSignInBridge", "NsgoEngine", "TextCache", "WordBreak", "NativeStateStore", "ViewAttachment", "PermissionPrompts", "Permissions", "ProcessServices")
}

// writeLegacyPreparedText removes the base style's surface flag and suffix from the supported packet. The JVM fixture feeds it to the current reader.
func writeLegacyPreparedText(w *writer, id uint32, text *driver.AttributedText) {
	start := len(w.buf)
	w.u32(id)
	writeTextPrepare(w, text, 0)
	r := reader{w.buf[start:]}
	r.u32()
	r.str()               // text
	r.str()               // family
	r.str()               // language
	const styleFlags = 19 // size, weight, color, line height, letter spacing and alignment
	w.buf[len(w.buf)-len(r.buf)+styleFlags] &^= 1 << 4
	w.buf = w.buf[:len(w.buf)-4]
}

func TestTextCacheLRUEvictionUnwrappedReuseAndInvalidation(t *testing.T) {
	c := newTextCache(2)

	// Prepare and cache entry 1 on surface 0.
	sg0, fg0 := c.snapshotGenerations(0)
	e1 := c.newPendingEntry(0, 101, sg0, fg0, "k1", true)
	if evicted := c.commitPrepared(e1); len(evicted) != 0 {
		t.Fatalf("unexpected eviction on first insert: %v", evicted)
	}
	// Cache hit increments refs and serves the same Java ID.
	hit := c.acquire(0, []byte("k1"))
	if hit != e1 {
		t.Fatalf("acquire(k1) = %v, want %v", hit, e1)
	}
	// Record Auto measurement (50 x 20) and verify exact + safe unwrapped-fit reuse.
	autoSz := driver.Size{Width: 50, Height: 20}
	c.recordMeasure(e1, driver.Auto, autoSz)
	if got, ok := c.lookupMeasure(e1, driver.Auto); !ok || got != autoSz {
		t.Fatalf("Auto lookup = (%+v, %t), want (%+v, true)", got, ok, autoSz)
	}
	if got, ok := c.lookupMeasure(e1, 120); !ok || got != autoSz {
		t.Fatalf("unwrapped-fit reuse at 120 = (%+v, %t), want (%+v, true)", got, ok, autoSz)
	}
	// Narrower width must NOT reuse Auto size.
	if _, ok := c.lookupMeasure(e1, 30); ok {
		t.Fatal("narrow width 30 incorrectly reused Auto measurement")
	}
	wrappedSz := driver.Size{Width: 28, Height: 40}
	c.recordMeasure(e1, 30, wrappedSz)
	if got, ok := c.lookupMeasure(e1, 30); !ok || got != wrappedSz {
		t.Fatalf("wrapped lookup = (%+v, %t), want (%+v, true)", got, ok, wrappedSz)
	}

	// Justified text must NOT do unwrapped-fit reuse.
	eJust := c.newPendingEntry(0, 102, sg0, fg0, "kJust", false)
	c.commitPrepared(eJust)
	c.recordMeasure(eJust, driver.Auto, autoSz)
	if _, ok := c.lookupMeasure(eJust, 120); ok {
		t.Fatal("justified text incorrectly reused Auto measurement at finite width")
	}

	// Release one handle of e1 (refs still 1) and release eJust (refs -> 0).
	if _, rel := c.release(e1); rel {
		t.Fatal("released e1 while still cached and referenced")
	}
	if _, rel := c.release(eJust); rel {
		t.Fatal("released eJust while still cached in LRU")
	}

	// Insert a 3rd entry exceeding maxEntries=2: unreferenced eJust should be evicted & returned for release.
	e3 := c.newPendingEntry(0, 103, sg0, fg0, "k3", true)
	evicted := c.commitPrepared(e3)
	if len(evicted) != 1 || evicted[0].id != 102 || evicted[0].owner != 0 {
		t.Fatalf("evicted = %+v, want [{id:102 owner:0}]", evicted)
	}

	// Surface invalidation (reattach/density change) clears surface 0 without touching surface 7.
	sg7, fg7 := c.snapshotGenerations(7)
	e7 := c.newPendingEntry(7, 201, sg7, fg7, "k7", true)
	c.commitPrepared(e7)
	// e3 still has refs=1 -> invalidated from map, not released until Release().
	// Release e3 first so it's unreferenced, keep e1 referenced (refs=1).
	c.release(e3)
	toRel := c.invalidateSurface(0)
	if len(toRel) != 1 || toRel[0].id != 103 {
		t.Fatalf("invalidateSurface(0) released %+v, want [{id:103}]", toRel)
	}
	if c.acquire(0, []byte("k1")) != nil {
		t.Fatal("stale entry k1 survived surface invalidation")
	}
	if c.acquire(7, []byte("k7")) == nil {
		t.Fatal("surface 0 invalidation cleared surface 7")
	}
	// Now releasing the last ref of invalidated e1 triggers its Java release.
	if target, ok := c.release(e1); !ok || target.id != 101 {
		t.Fatalf("release(invalidated e1) = (%+v, %t), want (101, true)", target, ok)
	}

	// In-flight prepare snapshotted before invalidateFonts must NOT enter the cache.
	sg0Before, fgBefore := c.snapshotGenerations(0)
	inFlight := c.newPendingEntry(0, 104, sg0Before, fgBefore, "staleFont", true)
	c.invalidateFonts()
	c.commitPrepared(inFlight)
	if c.acquire(0, []byte("staleFont")) != nil {
		t.Fatal("stale in-flight prepare entered cache after font invalidation")
	}
	if target, ok := c.release(inFlight); !ok || target.id != 104 {
		t.Fatalf("release(stale in-flight) = (%+v, %t), want (104, true)", target, ok)
	}

	// Verify counters are populated accurately (e3 evicted eJust, e7 evicted referenced e1).
	st := c.stats()
	if st.PrepareHits != 2 || st.UnwrappedReuses != 1 || st.Evictions != 2 || st.Invalidations < 2 {
		t.Fatalf("unexpected cache stats: %+v", st)
	}
}
