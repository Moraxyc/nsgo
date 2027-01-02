//go:build linux && !android

package linux

import "testing"

func TestLocalAudio(t *testing.T) {
	for source, want := range map[string]string{
		"/tmp/a b.mp3":                  "/tmp/a b.mp3",
		"file:///tmp/a%20b.mp3":         "/tmp/a b.mp3",
		"file://localhost/tmp/a.mp3":    "/tmp/a.mp3",
		"file://server/tmp/a.mp3":       "",
		"https://example.com/tmp/a.mp3": "",
	} {
		if got := localAudio(source); got != want {
			t.Errorf("localAudio(%q) = %q, want %q", source, got, want)
		}
	}
}
