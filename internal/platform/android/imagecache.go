package android

import (
	"hash/maphash"
	"net/url"
	"os"
	"strconv"
	"strings"

	"github.com/nsgo-dev/nsgo/internal/driver"
)

var imageCacheSeed = maphash.MakeSeed()

// imageCacheKey returns the decoded-bitmap cache key Java uses to reuse
// static bitmaps across image mounts and cell recycling, or "" when src must
// not be cached (drawn pixels, offscreen drawings, compressed textures, or
// sources with a per-source access validator).
func imageCacheKey(src driver.ImageSource) string {
	if src.Pixels != nil || src.Offscreen != nil || src.Compressed != nil ||
		(len(src.Data) == 0 && src.URI == "") || driver.ImageSourceCheck(src) != nil {
		return ""
	}
	if len(src.Data) > 0 {
		sum := maphash.Bytes(imageCacheSeed, src.Data)
		return "d:" + strconv.Itoa(len(src.Data)) + ":" + strconv.FormatUint(sum, 16)
	}
	ver := strconv.FormatUint(src.Version, 10)
	if driver.HasSchemePrefix(src.URI, "http") || driver.HasSchemePrefix(src.URI, "https") {
		return "u:" + src.URI + "|" + driver.ImageHeadersKey(src.Headers) + "|" + ver
	}
	if strings.HasPrefix(src.URI, "asset:") || strings.HasPrefix(src.URI, "data:") {
		return "u:" + src.URI + "|" + ver
	}
	path := src.URI
	if strings.HasPrefix(path, "file://") {
		u, err := url.Parse(path)
		if err != nil || u.Path == "" {
			return ""
		}
		path = u.Path
	}
	info, err := os.Stat(path)
	if err != nil || !info.Mode().IsRegular() {
		return ""
	}
	return "f:" + path + "|" + strconv.FormatInt(info.Size(), 10) + "|" + strconv.FormatInt(info.ModTime().UnixNano(), 10) + "|" + ver
}
