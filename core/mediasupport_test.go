package core

import (
	"testing"

	"github.com/nsgo-dev/nsgo/internal/driver"
)

type fakeMediaSupport struct{ asked *[]string }

func (f fakeMediaSupport) CanPlayMedia(t driver.MediaType) driver.MediaSupport {
	*f.asked = append(*f.asked, t.String())
	if len(t.Codecs) == 0 {
		return driver.MediaMaybe
	}
	return driver.MediaProbably
}

func TestCanPlayMedia(t *testing.T) {
	prev := driver.MediaSupportHost
	t.Cleanup(func() {
		driver.MediaSupportHost = prev
		mediaSupport.Clear()
	})
	mediaSupport.Clear()

	driver.MediaSupportHost = nil
	if got := CanPlayMedia("video/mp4"); got != MediaMaybe {
		t.Errorf("CanPlayMedia without a host = %v, want maybe", got)
	}

	var asked []string
	driver.MediaSupportHost = fakeMediaSupport{&asked}
	for _, test := range []struct {
		mime string
		want MediaSupport
	}{
		{"video/mp4", MediaMaybe},
		{"Video/WebM; codecs=\"vp9, opus\"", MediaProbably},
		{"video/webm; codecs=\"vp9,opus\"", MediaProbably},
		{"not a type", MediaUnsupported},
	} {
		if got := CanPlayMedia(test.mime); got != test.want {
			t.Errorf("CanPlayMedia(%q) = %v, want %v", test.mime, got, test.want)
		}
	}
	want := []string{"video/mp4", "video/webm; codecs=\"vp9,opus\""}
	if len(asked) != len(want) || asked[0] != want[0] || asked[1] != want[1] {
		t.Errorf("host asked %q, want %q once each", asked, want)
	}
}
