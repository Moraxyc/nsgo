//go:build darwin

package apple

import (
	"github.com/ebitengine/purego/objc"

	"github.com/nsgo-dev/nsgo/internal/driver"
)

// mediaSupportHost answers core.CanPlayMedia with AVFoundation, which AVPlayer plays with.
type mediaSupportHost struct{}

func init() { driver.MediaSupportHost = mediaSupportHost{} }

// CanPlayMedia asks AVURLAsset, which answers only yes or no: a yes is MediaProbably when the codecs are named and MediaMaybe when only the container is.
func (mediaSupportHost) CanPlayMedia(t driver.MediaType) driver.MediaSupport {
	if !avFoundationOffMain() {
		return driver.MediaUnsupported
	}
	var playable bool
	WithPool(func() {
		playable = objc.Send[bool](objc.ID(Class("AVURLAsset")), sel("isPlayableExtendedMIMEType:"), NSString(t.String()))
	})
	switch {
	case !playable:
		return driver.MediaUnsupported
	case len(t.Codecs) == 0:
		return driver.MediaMaybe
	}
	return driver.MediaProbably
}

// MediaDecoders names AVFoundation, which does not say which decoder it picks.
func (mediaSupportHost) MediaDecoders(driver.MediaType) []string {
	return []string{"avfoundation"}
}
