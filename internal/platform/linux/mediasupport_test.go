//go:build linux && !android

package linux

import (
	"testing"

	"github.com/nsgo-dev/nsgo/internal/driver"
)

func TestCanPlayMediaFromGStreamer(t *testing.T) {
	if !gstLoaded() {
		t.Skip("GStreamer is not installed")
	}
	if !gstFeature("playbin") || !gstFeature("oggdemux") || !gstFeature("vorbisdec") {
		t.Skip("GStreamer's base plug-ins are not installed")
	}
	host := mediaSupportHost{}
	for _, test := range []struct {
		t    driver.MediaType
		want driver.MediaSupport
	}{
		{driver.MediaType{Type: "audio/ogg"}, driver.MediaMaybe},
		{driver.MediaType{Type: "audio/ogg", Codecs: []string{"vorbis"}}, driver.MediaProbably},
		{driver.MediaType{Type: "audio/ogg", Codecs: []string{"x-nsgo-test"}}, driver.MediaUnsupported},
		{driver.MediaType{Type: "video/x-nsgo-test"}, driver.MediaMaybe},
	} {
		if got := host.CanPlayMedia(test.t); got != test.want {
			t.Errorf("CanPlayMedia(%s) = %d, want %d", test.t, got, test.want)
		}
	}
}
