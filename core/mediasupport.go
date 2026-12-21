package core

import (
	"mime"
	"strings"
	"sync"

	"github.com/nsgo-dev/nsgo/internal/driver"
)

// MediaSupport is how likely the platform's players are to play a type of media, as a browser's canPlayType answers.
type MediaSupport uint8

const (
	// MediaUnsupported is a type the platform cannot play.
	MediaUnsupported MediaSupport = iota
	// MediaMaybe is a type only trying tells: a container named without its codecs, or one the platform does not say.
	MediaMaybe
	// MediaProbably is a type whose container and every codec the platform plays.
	MediaProbably
)

func (s MediaSupport) String() string {
	switch s {
	case MediaUnsupported:
		return "unsupported"
	case MediaMaybe:
		return "maybe"
	case MediaProbably:
		return "probably"
	default:
		return "unknown"
	}
}

// mediaSupport caches CanPlayMedia's answers by the type's canonical spelling, as probing can start a player.
var mediaSupport sync.Map

// CanPlayMedia reports whether Video and audio's players can play media of mimeType, such as video/mp4 or video/webm; codecs="vp9,opus", as a browser's canPlayType does. GStreamer answers on Linux, Media Foundation on Windows, AVFoundation on Apple platforms and the browser on the web; elsewhere every well-formed type is MediaMaybe. A malformed type is MediaUnsupported. It may load libraries and start a player, so call it off the hot path; answers are kept for the process.
func CanPlayMedia(mimeType string) MediaSupport {
	t, ok := parseMediaType(mimeType)
	if !ok {
		return MediaUnsupported
	}
	host, ok := driver.MediaSupportHost.(driver.MediaSupporter)
	if !ok {
		return MediaMaybe
	}
	key := t.String()
	if s, ok := mediaSupport.Load(key); ok {
		return s.(MediaSupport)
	}
	s := MediaSupport(host.CanPlayMedia(t))
	mediaSupport.Store(key, s)
	return s
}

// MediaDecoders names what decodes media of mimeType for Video and audio's players, for an app's diagnostics. Linux names GStreamer's decoders of each codec in the type's codecs parameter, in the order it tries them, and none for a type without codecs. The other platforms do not say which decoder they pick, so they name their player: "mediafoundation" on Windows, "avfoundation" on Apple platforms and "browser" on the web. It is empty for a type CanPlayMedia answers MediaUnsupported, and on Android. Like CanPlayMedia, call it off the hot path.
func MediaDecoders(mimeType string) []string {
	if CanPlayMedia(mimeType) == MediaUnsupported {
		return nil
	}
	host, ok := driver.MediaSupportHost.(driver.MediaSupporter)
	if !ok {
		return nil
	}
	t, _ := parseMediaType(mimeType)
	return host.MediaDecoders(t)
}

// parseMediaType reads mimeType and its codecs parameter, false when it is malformed.
func parseMediaType(mimeType string) (driver.MediaType, bool) {
	base, params, err := mime.ParseMediaType(mimeType)
	if err != nil {
		return driver.MediaType{}, false
	}
	t := driver.MediaType{Type: base}
	for c := range strings.SplitSeq(params["codecs"], ",") {
		if c = strings.TrimSpace(c); c != "" {
			t.Codecs = append(t.Codecs, c)
		}
	}
	return t, true
}
