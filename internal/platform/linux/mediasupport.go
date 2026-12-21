//go:build linux && !android

package linux

import (
	"strings"

	"github.com/nsgo-dev/nsgo/internal/driver"
)

// mediaSupportHost answers core.CanPlayMedia from GStreamer's registry, which playbin and GTK's media backend decode with.
type mediaSupportHost struct{}

func init() { driver.MediaSupportHost = mediaSupportHost{} }

// GStreamer's element factory kinds (GstElementFactoryListType), its marginal rank and a sink pad's direction.
const (
	gstDecoder      = 1 << 0
	gstDemuxer      = 1 << 5
	gstParser       = 1 << 6
	gstRankMarginal = 64
	gstPadSink      = 2
)

// gstContainerCaps are the caps of the files of each media type, which a demuxer or parser reads.
var gstContainerCaps = map[string]string{
	"video/mp4":        "video/quicktime",
	"audio/mp4":        "audio/x-m4a",
	"audio/x-m4a":      "audio/x-m4a",
	"video/quicktime":  "video/quicktime",
	"video/3gpp":       "application/x-3gp",
	"video/webm":       "video/webm",
	"audio/webm":       "audio/webm",
	"video/x-matroska": "video/x-matroska",
	"audio/x-matroska": "audio/x-matroska",
	"video/ogg":        "application/ogg",
	"audio/ogg":        "application/ogg",
	"application/ogg":  "application/ogg",
	"audio/mpeg":       "audio/mpeg, mpegversion=(int)1",
	"audio/mp3":        "audio/mpeg, mpegversion=(int)1",
	"audio/aac":        "audio/mpeg, mpegversion=(int)4",
	"audio/flac":       "audio/x-flac",
	"audio/x-flac":     "audio/x-flac",
	"audio/wav":        "audio/x-wav",
	"audio/x-wav":      "audio/x-wav",
	"audio/wave":       "audio/x-wav",
	"video/mp2t":       "video/mpegts, systemstream=(boolean)true",
	"video/x-msvideo":  "video/x-msvideo",
}

// gstCodecCaps are the caps of the streams each codec of a codecs parameter names, by the codec's leading tag.
var gstCodecCaps = map[string]string{
	"avc1":   "video/x-h264",
	"avc3":   "video/x-h264",
	"hvc1":   "video/x-h265",
	"hev1":   "video/x-h265",
	"vp8":    "video/x-vp8",
	"vp9":    "video/x-vp9",
	"vp09":   "video/x-vp9",
	"av01":   "video/x-av1",
	"theora": "video/x-theora",
	"opus":   "audio/x-opus",
	"vorbis": "audio/x-vorbis",
	"flac":   "audio/x-flac",
	"mp3":    "audio/mpeg, mpegversion=(int)1",
	"mp4a":   "audio/mpeg, mpegversion=(int)4",
}

// CanPlayMedia needs the player element, a demuxer or parser for the container and a decoder for each codec. A type GStreamer has no caps for here is MediaMaybe, as its typefinders may still read it.
func (mediaSupportHost) CanPlayMedia(t driver.MediaType) driver.MediaSupport {
	if !gstFeature(gstPlayer(t.Type)) {
		return driver.MediaUnsupported
	}
	container, ok := gstContainerCaps[t.Type]
	if !ok {
		return driver.MediaMaybe
	}
	if !gstHasElement(gstDemuxer|gstParser, container) {
		return driver.MediaUnsupported
	}
	if len(t.Codecs) == 0 {
		return driver.MediaMaybe
	}
	for _, codec := range t.Codecs {
		tag, _, _ := strings.Cut(strings.ToLower(codec), ".")
		caps, ok := gstCodecCaps[tag]
		if !ok || !gstHasElement(gstDecoder, caps) {
			return driver.MediaUnsupported
		}
	}
	return driver.MediaProbably
}

// gstPlayer names the element that plays media of type t: playbin3 for video, which GTK's GstPlay and the video player build, and the classic playbin the audio player builds.
func gstPlayer(t string) string {
	if strings.HasPrefix(t, "video/") {
		return "playbin3"
	}
	return "playbin"
}

// gstHasElement reports whether GStreamer has an element of kinds, at marginal rank or above, whose sink takes caps.
func gstHasElement(kinds uint64, caps string) bool {
	c := gst.capsFromString(cstr(caps))
	if c == 0 {
		return false
	}
	defer gst.miniObjectUnref(c)
	all := gst.factoryList(kinds, gstRankMarginal)
	defer gst.featureListFree(all)
	found := gst.factoryFilter(all, c, gstPadSink, 0)
	defer gst.featureListFree(found)
	return found != 0
}
