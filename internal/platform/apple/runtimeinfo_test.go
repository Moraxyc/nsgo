//go:build darwin

package apple

import (
	"slices"
	"testing"
)

func TestImageIOMIMETypes(t *testing.T) {
	var mimes []string
	WithPool(func() { mimes = imageIOMIMETypes() })
	for _, want := range []string{"image/png", "image/jpeg", "image/gif", "image/heic", "image/tiff"} {
		if !slices.Contains(mimes, want) {
			t.Errorf("ImageIO MIME types %v lack %s", mimes, want)
		}
	}
	if !slices.IsSorted(mimes) {
		t.Errorf("ImageIO MIME types %v are not sorted", mimes)
	}
}
