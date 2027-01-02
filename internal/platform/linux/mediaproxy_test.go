//go:build linux && !android

package linux

import (
	"bytes"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"time"

	"golang.org/x/net/http/httpproxy"

	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/internal/driver"
	"github.com/nsgo-dev/nsgo/internal/platform/mp3tag/mp3tagtest"
)

func TestSkipsProxy(t *testing.T) {
	env := &httpproxy.Config{HTTPProxy: "http://proxy.example:3128", NoProxy: "media.example,10.0.0.0/8"}
	for uri, want := range map[string]bool{
		"http://127.0.0.1:4000/clip.mp4":     true,
		"http://localhost:4000/clip.mp4":     true,
		"http://[::1]:4000/clip.mp4":         true,
		"https://media.example/clip.mp4":     true,
		"http://10.1.2.3/clip.mp4":           true,
		"http://video.example/clip.mp4":      false,
		"https://video.example:444/clip.mp4": false,
	} {
		if got := skipsProxy(env, uri); got != want {
			t.Errorf("skipsProxy(%q) = %v, want %v", uri, got, want)
		}
	}
	if !skipsProxy(&httpproxy.Config{}, "http://video.example/clip.mp4") {
		t.Error("a proxy is used that the environment does not name")
	}
}

// TestMediaSkipsTheProxy plays a video and a track from an address in no_proxy while the environment names a proxy that cannot reach them.
func TestMediaSkipsTheProxy(t *testing.T) {
	if testing.Short() {
		t.Skip("opens a window")
	}
	var proxied atomic.Int32
	proxy := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		proxied.Add(1)
		http.Error(w, "no route", http.StatusBadGateway)
	}))
	defer proxy.Close()
	clip := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.ServeContent(w, r, "video.webm", time.Time{}, bytes.NewReader(videoRateClip))
	}))
	defer clip.Close()
	t.Setenv("http_proxy", proxy.URL)
	t.Setenv("HTTP_PROXY", proxy.URL)
	t.Setenv("no_proxy", "localhost,127.0.0.1")
	t.Setenv("NO_PROXY", "localhost,127.0.0.1")

	var show func()
	loads := make(chan struct{}, 1)
	errors := make(chan error, 1)
	w := startTestWindow(t, func(cx *core.Scope) core.Node {
		source := core.NewSignal(cx, "")
		show = func() { cx.Post(func() { source.Set(clip.URL + "/video.webm") }) }
		return core.Video{
			SourceFunc: source.Get,
			Muted:      true,
			Style:      core.Style{Width: driver.Pt(200), Height: driver.Pt(100)},
			OnLoad:     func(core.VideoInfo) { loads <- struct{}{} },
			OnError:    func(err error) { errors <- err },
		}
	}, Options{Title: "nsgo-media-proxy", Width: 360, Height: 240})
	var video, hasHTTP bool
	w.onLoop(t, func() { hasHTTP = gstFeature("souphttpsrc"); video = hasHTTP && bindVideoGST() })
	if !hasHTTP || !loadSound() {
		t.Skip("GStreamer or its HTTP source is unavailable")
	}

	t.Run("video", func(t *testing.T) {
		if !video {
			t.Skip("requires GstPlay and scaletempo")
		}
		show()
		select {
		case <-loads:
		case err := <-errors:
			t.Fatal(err)
		case <-time.After(10 * time.Second):
			t.Fatal("the video never loaded")
		}
	})
	src := driver.ImageSource{URI: mp3tagtest.Serve(t, mp3tagtest.Files[0].Data, mp3tagtest.Ranges)}
	t.Run("track", func(t *testing.T) {
		d, message := openTrackDecoder(src.URI)
		if d == nil {
			t.Fatal(message)
		}
		d.close()
	})
	t.Run("player", func(t *testing.T) { loadMP3Player(t, w, "a track", src) })
	if n := proxied.Load(); n != 0 {
		t.Errorf("the proxy got %d requests", n)
	}

	t.Run("elsewhere", func(t *testing.T) {
		if d, _ := openTrackDecoder("http://media.invalid/track.mp3"); d != nil {
			d.close()
			t.Fatal("a track opened that nothing serves")
		}
		if proxied.Load() == 0 {
			t.Fatal("the proxy the environment names was not asked for another host's track")
		}
	})
}
