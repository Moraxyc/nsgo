//go:build linux && !android

package linux

import (
	"image"
	"testing"

	"github.com/nsgo-dev/nsgo/internal/driver"
	"github.com/nsgo-dev/nsgo/internal/platform/imagedecode"
)

func TestPictureCacheSharesDecodesAndEvictsOnlyUnshownOnes(t *testing.T) {
	saved := pictures
	pictures = &pictureCache{entries: map[pictureKey]*pictureEntry{}}
	defer func() { pictures = saved }()

	data := []byte("encoded")
	r := decodeRequest{view: driver.Size{Width: 10, Height: 10}, ratio: 2}
	key, ok := pictureCacheKey(driver.ImageSource{Data: data}, r)
	if !ok {
		t.Fatal("bytes are not cached")
	}
	if _, ok := pictureCacheKey(driver.ImageSource{Pixels: image.NewRGBA(image.Rect(0, 0, 2, 2))}, r); ok {
		t.Fatal("an app's pixels are cached")
	}
	if other, _ := pictureCacheKey(driver.ImageSource{Data: data}, decodeRequest{view: driver.Size{Width: 20, Height: 10}, ratio: 2}); other == key {
		t.Fatal("decodes for different view sizes share a key")
	}
	// The same picture in another slice, as an app reading it again from
	// its own cache hands over, names the same decode; other bytes do not.
	if same, _ := pictureCacheKey(driver.ImageSource{Data: []byte("encoded")}, r); same != key {
		t.Fatal("the same bytes in another slice name another decode")
	}
	if other, _ := pictureCacheKey(driver.ImageSource{Data: []byte("encodee")}, r); other == key {
		t.Fatal("other bytes of the same length name the same decode")
	}

	native := &nativePixels{}
	decoded := &picture{width: 20, height: 20, pix: make([]byte, 20*20*4)}
	decoded.own(native)
	var a, b imageSlot
	a.setPicture(pictures.put(key, decoded))
	b.setPicture(pictures.get(key))
	if a.pic == b.pic || a.pic.data != b.pic.data || a.pic.data.refs != 2 {
		t.Fatalf("views share data %v with %d holders; want their own pictures over one decode held twice",
			a.pic.data == b.pic.data, a.pic.data.refs)
	}

	// Over its budget, the cache keeps a decode views show.
	pictures.evict(0)
	if pictures.get(key) == nil || native.freed.Load() {
		t.Fatal("eviction dropped a decode views show")
	}
	a.reset(driver.ImageSource{})
	b.reset(driver.ImageSource{})
	if native.freed.Load() {
		t.Fatal("a cached decode was freed once no view showed it")
	}
	pictures.evict(0)
	if pictures.get(key) != nil || !native.freed.Load() {
		t.Fatal("eviction kept, or did not free, a decode no view shows")
	}
}

// A decode larger than the cache's budget, or one put while views show
// decodes filling it, is still the decode its view is about to show:
// put must not free it before handing it over.
func TestPictureCachePutKeepsTheDecodeItHandsOver(t *testing.T) {
	saved := pictures
	pictures = &pictureCache{entries: map[pictureKey]*pictureEntry{}}
	defer func() { pictures = saved }()

	key, _ := pictureCacheKey(driver.ImageSource{Data: []byte("sticker")}, decodeRequest{})
	native := &nativePixels{}
	// An animation whose frames together take more than the budget.
	frames := int(driver.DefaultImageCacheLimit/(64*64*4)) + 1
	decoded := &picture{width: 64, height: 64, frames: make([]imagedecode.Frame, frames)}
	decoded.own(native)
	var s imageSlot
	s.setPicture(pictures.put(key, decoded))
	if native.freed.Load() {
		t.Fatal("put freed the pixels of the decode it handed to a view")
	}
	s.reset(driver.ImageSource{})
	if !native.freed.Load() || pictures.get(key) != nil {
		t.Fatal("an over-budget decode stayed once no view showed it")
	}
}

// Decodes views show do not count against the budget: a list whose
// shown rows alone take more than it, as one of animated stickers does,
// still keeps the rows it scrolled past, the most recently shown first.
func TestPictureCacheKeepsUnshownDecodesBesideShownOnes(t *testing.T) {
	saved := pictures
	pictures = &pictureCache{entries: map[pictureKey]*pictureEntry{}}
	defer func() { pictures = saved }()
	pictures.setLimit(3 << 20)

	// A 1 MiB sticker decode under key i.
	sticker := func(i int) (pictureKey, *nativePixels, *picture) {
		key, _ := pictureCacheKey(driver.ImageSource{Data: []byte{byte(i)}}, decodeRequest{})
		native := &nativePixels{}
		pic := &picture{width: 512, height: 512, frames: make([]imagedecode.Frame, 1)}
		pic.own(native)
		return key, native, pic
	}
	// Ten shown rows, ten times the budget.
	var keys []pictureKey
	var natives []*nativePixels
	slots := make([]imageSlot, 10)
	for i := range slots {
		key, native, pic := sticker(i)
		keys, natives = append(keys, key), append(natives, native)
		slots[i].setPicture(pictures.put(key, pic))
	}
	if pictures.unheld != 0 {
		t.Fatalf("shown decodes count %d bytes against the budget", pictures.unheld)
	}
	// The first five scroll off, in order: the budget keeps the last three.
	for i := range 5 {
		slots[i].reset(driver.ImageSource{})
	}
	for i := range 5 {
		kept := pictures.entries[keys[i]] != nil
		if want := i >= 2; kept != want || natives[i].freed.Load() == want {
			t.Fatalf("row %d scrolled past: kept %v, want %v", i, kept, want)
		}
	}
	// A row that mounts again shows the kept decode.
	pic := pictures.get(keys[4])
	if pic == nil {
		t.Fatal("a row scrolled past decodes again")
	}
	slots[4].setPicture(pic)
	if pictures.unheld != 2<<20 {
		t.Fatalf("unshown decodes take %d bytes, want 2 MiB", pictures.unheld)
	}
	// A smaller limit evicts down to it.
	pictures.setLimit(1 << 20)
	if pictures.entries[keys[2]] != nil || pictures.entries[keys[3]] == nil {
		t.Fatal("a smaller limit did not evict the least recent decode first")
	}
}
