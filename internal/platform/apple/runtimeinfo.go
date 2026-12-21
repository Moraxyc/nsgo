//go:build darwin

package apple

import (
	"maps"
	"slices"
	"strings"

	"github.com/ebitengine/purego/objc"

	"github.com/nsgo-dev/nsgo/internal/driver"
)

// RuntimeInfo reports the image decoders the backend uses (core.NativeRuntime).
func RuntimeInfo() driver.RuntimeInfo {
	var mimes []string
	WithPool(func() { mimes = imageIOMIMETypes() })
	return driver.RuntimeInfo{Images: []driver.ImageDecoder{
		{Name: "imageio", MIMETypes: mimes},
		{Name: "svgdecode", MIMETypes: []string{"image/svg+xml"}},
	}}
}

// imageIOMIMETypes returns the media types of the uniform types ImageIO
// reads, lowercased and sorted; a type with no media type, such as a
// camera's raw format, is left out.
func imageIOMIMETypes() []string {
	ensureImageIO()
	ids := cgImageSourceCopyTypeIdentifiers()
	if ids == 0 {
		return nil
	}
	defer Release(ids)
	list, class := objc.ID(ids), UTType()
	mimes := map[string]bool{}
	for i, n := 0, int(list.Send(sel("count"))); i < n; i++ {
		t := class.Send(sel("typeWithIdentifier:"), list.Send(sel("objectAtIndex:"), i))
		if t == 0 {
			continue
		}
		if mime := strings.ToLower(GoString(t.Send(sel("preferredMIMEType")))); mime != "" {
			mimes[mime] = true
		}
	}
	return slices.Sorted(maps.Keys(mimes))
}
