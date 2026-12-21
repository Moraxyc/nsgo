//go:build linux && !android

package linux

import (
	"slices"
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
	for _, test := range []struct {
		codecs []string
		want   string
	}{
		{[]string{"vorbis"}, "vorbisdec"},
		{[]string{"vorbis", "vorbis"}, "vorbisdec"},
		{[]string{"x-nsgo-test"}, ""},
		{nil, ""},
	} {
		media := driver.MediaType{Type: "audio/ogg", Codecs: test.codecs}
		got := host.MediaDecoders(media)
		if test.want == "" && len(got) != 0 || test.want != "" && !slices.Contains(got, test.want) {
			t.Errorf("MediaDecoders(%s) = %q, want %q", media, got, test.want)
		}
		if len(slices.Compact(slices.Sorted(slices.Values(got)))) != len(got) {
			t.Errorf("MediaDecoders(%s) = %q, want each once", media, got)
		}
	}
}
