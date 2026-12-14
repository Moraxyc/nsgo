//go:build linux && !android

package linux

import (
	"image"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/nsgo-dev/nsgo/internal/driver"
	"github.com/nsgo-dev/nsgo/internal/platform/imagedecode"
	"github.com/nsgo-dev/nsgo/internal/platform/imageload"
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

// Replacing a shown picture with a newly-put (still unheld) decode, or
// setting another picture sharing the same data, must hold the incoming
// decode before releasing the outgoing one so releasing cannot evict and
// free the incoming decode before the slot takes its hold.
func TestPictureCacheSetPictureHoldsBeforeReleasing(t *testing.T) {
	saved := pictures
	pictures = &pictureCache{entries: map[pictureKey]*pictureEntry{}}
	defer func() { pictures = saved }()
	pictures.setLimit(1 << 20)

	k1, _ := pictureCacheKey(driver.ImageSource{Data: []byte("one")}, decodeRequest{})
	k2, _ := pictureCacheKey(driver.ImageSource{Data: []byte("two")}, decodeRequest{})
	nat1, nat2 := &nativePixels{}, &nativePixels{}
	pic1 := &picture{width: 512, height: 512, frames: make([]imagedecode.Frame, 1)}
	pic1.own(nat1)
	pic2 := &picture{width: 512, height: 512, frames: make([]imagedecode.Frame, 1)}
	pic2.own(nat2)

	var s imageSlot
	s.setPicture(pictures.put(k1, pic1))
	// put(k2, pic2) leaves pic2 unheld while k1 is still held; replacing k1
	// with k2 must not let k1's release evict pic2.
	s.setPicture(pictures.put(k2, pic2))
	if nat2.freed.Load() {
		t.Fatal("replacing a shown picture freed the incoming decode before holding it")
	}
	if s.pic.data.refs != 1 || pictures.entries[k2] == nil {
		t.Fatalf("incoming decode refs=%d kept=%v; want refs=1 kept=true", s.pic.data.refs, pictures.entries[k2] != nil)
	}

	// Even with a zero budget, setting another picture over the same data
	// must keep the data alive instead of dropping refs to 0 and evicting it.
	pictures.setLimit(0)
	same := pictures.get(k2)
	if same == nil {
		t.Fatal("shown decode missing from cache")
	}
	s.setPicture(same)
	if nat2.freed.Load() || s.pic.data.refs != 1 {
		t.Fatalf("re-setting same data freed=%v refs=%d; want freed=false refs=1", nat2.freed.Load(), s.pic.data.refs)
	}
	s.reset(driver.ImageSource{})
	if !nat2.freed.Load() || pictures.entries[k2] != nil {
		t.Fatal("zero budget did not evict and free decode after final release")
	}
}

func TestPictureCacheSkipsRestrictedSourcesAndSubpixelCollisions(t *testing.T) {
	checked := driver.ImageSource{URI: "https://example.com/secret.png"}
	driver.SetImageSourceCheck(&checked, func(string) error { return nil })
	if _, ok := pictureCacheKey(checked, decodeRequest{}); ok {
		t.Fatal("source with ImageSourceCheck must not be cached")
	}

	src := driver.ImageSource{Data: []byte("same-bytes")}
	fullKey, ok := pictureCacheKey(src, decodeRequest{ratio: 1})
	if !ok {
		t.Fatal("full-size decode not cacheable")
	}
	subpixelKey, ok := pictureCacheKey(src, decodeRequest{view: driver.Size{Width: 0.2, Height: 0.2}, ratio: 1})
	if !ok {
		t.Fatal("subpixel view decode not cacheable")
	}
	if subpixelKey == fullKey {
		t.Fatal("subpixel view rounded to 0 and collided with full-size decode key")
	}
	d1, _ := pictureCacheKey(src, decodeRequest{mode: driver.Center, density: 1, ratio: 1})
	d2, _ := pictureCacheKey(src, decodeRequest{mode: driver.Center, density: 2, ratio: 1})
	if d1 == d2 {
		t.Fatal("different densities with Data source collided in pictureCacheKey")
	}
}

func TestPictureCacheInvalidatesModifiedLocalFile(t *testing.T) {
	saved := pictures
	pictures = &pictureCache{entries: map[pictureKey]*pictureEntry{}}
	defer func() { pictures = saved }()

	path := filepath.Join(t.TempDir(), "photo.png")
	if err := os.WriteFile(path, []byte("v1"), 0o644); err != nil {
		t.Fatal(err)
	}
	info, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	lf := imageload.LocalFile{Path: path, Size: info.Size(), ModTime: info.ModTime().UnixNano()}
	key, ok := pictureCacheKey(driver.ImageSource{URI: path}, decodeRequest{ratio: 1})
	if !ok {
		t.Fatal("local file source not cacheable")
	}

	nat1 := &nativePixels{}
	pic1 := &picture{width: 16, height: 16, pix: make([]byte, 16*16*4)}
	pic1.own(nat1)
	var holder imageSlot
	holder.setPicture(pictures.putFile(key, pic1, lf))
	if pictures.get(key) == nil {
		t.Fatal("expected cache hit before local file changed")
	}

	// Modify file content/mtime while holder still displays pic1: cache must
	// miss and detach pic1 without freeing pic1 while holder still shows it.
	if err := os.WriteFile(path, []byte("version-2"), 0o644); err != nil {
		t.Fatal(err)
	}
	later := info.ModTime().Add(2 * time.Second)
	if err := os.Chtimes(path, later, later); err != nil {
		t.Fatal(err)
	}
	if pictures.get(key) != nil {
		t.Fatal("cache returned stale decode after local file changed")
	}
	if nat1.freed.Load() {
		t.Fatal("invalidation freed pixels while a view still showed them")
	}
	holder.reset(driver.ImageSource{})
	if !nat1.freed.Load() {
		t.Fatal("detached stale decode was not freed once its last view released it")
	}

	// Also verify unheld stale entries are freed immediately on stat mismatch.
	info2, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	lf2 := imageload.LocalFile{Path: path, Size: info2.Size(), ModTime: info2.ModTime().UnixNano()}
	nat2 := &nativePixels{}
	pic2 := &picture{width: 16, height: 16, pix: make([]byte, 16*16*4)}
	pic2.own(nat2)
	holder.setPicture(pictures.putFile(key, pic2, lf2))
	holder.reset(driver.ImageSource{})
	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
	if pictures.get(key) != nil || !nat2.freed.Load() || pictures.unheld != 0 {
		t.Fatalf("removed local file: hit=%v freed=%v unheld=%d", pictures.get(key) != nil, nat2.freed.Load(), pictures.unheld)
	}
}
