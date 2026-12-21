//go:build windows

package windows

import (
	"testing"

	"github.com/nsgo-dev/nsgo/internal/driver"
)

func TestCanPlayMediaFromMediaFoundation(t *testing.T) {
	if err := mfStarted(); err != nil {
		t.Skip(err)
	}
	host := mediaSupportHost{}
	for _, test := range []struct {
		t    driver.MediaType
		want driver.MediaSupport
	}{
		{driver.MediaType{Type: "video/mp4", Codecs: []string{"avc1.42E01E", "mp4a.40.2"}}, driver.MediaProbably},
		{driver.MediaType{Type: "video/x-nsgo-test"}, driver.MediaUnsupported},
	} {
		if got := host.CanPlayMedia(test.t); got != test.want {
			t.Errorf("CanPlayMedia(%s) = %d, want %d", test.t, got, test.want)
		}
	}
}
