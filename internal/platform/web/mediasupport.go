//go:build js && wasm

package web

import (
	"syscall/js"

	"github.com/nsgo-dev/nsgo/internal/driver"
)

// mediaSupportHost answers core.CanPlayMedia with the browser's canPlayType, as video plays in a <video> element.
type mediaSupportHost struct{}

func init() { driver.MediaSupportHost = mediaSupportHost{} }

func (mediaSupportHost) CanPlayMedia(t driver.MediaType) driver.MediaSupport {
	switch js.Global().Get("document").Call("createElement", "video").Call("canPlayType", t.String()).String() {
	case "probably":
		return driver.MediaProbably
	case "maybe":
		return driver.MediaMaybe
	}
	return driver.MediaUnsupported
}

// MediaDecoders names the browser, which does not say which decoder it picks.
func (mediaSupportHost) MediaDecoders(driver.MediaType) []string {
	return []string{"browser"}
}
