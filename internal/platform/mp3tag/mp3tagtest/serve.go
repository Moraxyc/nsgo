package mp3tagtest

import (
	"bytes"
	"net/http"
	"net/http/httptest"
	"strconv"
	"testing"
	"time"
)

// Serving is how a test server answers for an MP3.
type Serving string

const (
	// Ranges answers byte ranges, NoRanges always sends the whole file, and Redirected redirects to another origin, which answers ranges.
	Ranges     Serving = "ranges"
	NoRanges   Serving = "no ranges"
	Redirected Serving = "a redirect"
	// Slowly answers ranges a few bytes at a time at first, so that they reach a client apart, within the header too.
	Slowly Serving = "a slow start"
	// Unnamed answers ranges at a URL and with a type that do not say it is an MP3.
	Unnamed Serving = "no name"
)

// Servings are the ways to serve an MP3.
var Servings = []Serving{Ranges, NoRanges, Redirected, Slowly, Unnamed}

// Serve gives the URL of an MP3 served until the test ends.
func Serve(t testing.TB, data []byte, how Serving) string {
	path := "/track.mp3"
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "audio/mpeg")
		switch how {
		case NoRanges:
			w.Header().Set("Content-Length", strconv.Itoa(len(data)))
			w.Write(data)
			return
		case Slowly:
			w = &slowWriter{ResponseWriter: w}
		case Unnamed:
			w.Header().Set("Content-Type", "binary/octet-stream")
		}
		http.ServeContent(w, r, "", time.Time{}, bytes.NewReader(data))
	}))
	t.Cleanup(func() {
		server.CloseClientConnections()
		server.Close()
	})
	switch how {
	case Redirected:
		redirect := httptest.NewServer(http.RedirectHandler(server.URL+path, http.StatusFound))
		t.Cleanup(redirect.Close)
		return redirect.URL + path
	case Unnamed:
		path = "/stream?id=1"
	}
	return server.URL + path
}

// slowWriter sends its first bytes in small pieces.
type slowWriter struct {
	http.ResponseWriter
	sent int
}

func (w *slowWriter) Write(b []byte) (int, error) {
	// slowWriter serves audio only; name its type where the body is written.
	w.ResponseWriter.Header().Set("Content-Type", "audio/mpeg")
	n := 0
	for ; w.sent < 600 && n < len(b); w.sent, n = w.sent+30, n+30 {
		if _, err := w.ResponseWriter.Write(b[n:min(n+30, len(b))]); err != nil {
			return n, err
		}
		w.ResponseWriter.(http.Flusher).Flush()
		time.Sleep(2 * time.Millisecond)
	}
	if n >= len(b) {
		return len(b), nil
	}
	m, err := w.ResponseWriter.Write(b[n:])
	return n + m, err
}

// ServeLive gives the URL of an endless stream of f's audio, without a length, served until the test ends. It starts with f's header, which counts too few frames for it.
func ServeLive(t testing.TB, f File) string {
	stop := make(chan struct{})
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "audio/mpeg")
		for {
			if _, err := w.Write(f.Data); err != nil {
				return
			}
			w.(http.Flusher).Flush()
			select {
			case <-stop:
				return
			case <-r.Context().Done():
				return
			case <-time.After(Length / 8):
			}
		}
	}))
	t.Cleanup(func() {
		close(stop)
		server.CloseClientConnections()
		server.Close()
	})
	return server.URL + "/live"
}
