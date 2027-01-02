//go:build darwin

package apple

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strconv"
	"sync"
	"testing"
	"time"

	"github.com/ebitengine/purego/objc"

	"github.com/nsgo-dev/nsgo/internal/platform/imageload"
	"github.com/nsgo-dev/nsgo/internal/platform/imageload/imageloadtest"
)

func TestHTTP(t *testing.T) {
	imageloadtest.CheckHTTP(t, httpGet)
	imageloadtest.CheckHTTPNoRedirect(t, httpGetNoRedirect)
}

func TestHTTPTimeouts(t *testing.T) {
	cfg := session().Send(sel("configuration"))
	if got := objc.Send[float64](cfg, sel("timeoutIntervalForRequest")); got != imageload.HTTPReadTimeout.Seconds() {
		t.Fatalf("timeoutIntervalForRequest = %v, want %v", got, imageload.HTTPReadTimeout.Seconds())
	}
	if got := objc.Send[float64](cfg, sel("timeoutIntervalForResource")); got != imageload.HTTPResourceTimeout.Seconds() {
		t.Fatalf("timeoutIntervalForResource = %v, want %v", got, imageload.HTTPResourceTimeout.Seconds())
	}
	if objc.Send[bool](cfg, sel("HTTPShouldSetCookies")) {
		t.Fatal("URLSession should not store cookies from image responses")
	}
}

func TestHTTPCookiesNotStoredOrReplayed(t *testing.T) {
	var secondCookie string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/set":
			w.Header().Set("Set-Cookie", "session=leak; Path=/")
			w.Write([]byte("ok"))
		case "/check":
			secondCookie = r.Header.Get("Cookie")
			w.Write([]byte("checked"))
		}
	}))
	defer srv.Close()

	if _, err := httpGetNoRedirect(context.Background(), srv.URL+"/set", imageload.Header{}, nil); err != nil {
		t.Fatal(err)
	}
	if _, err := httpGetNoRedirect(context.Background(), srv.URL+"/check", imageload.Header{}, nil); err != nil {
		t.Fatal(err)
	}
	if secondCookie != "" {
		t.Fatalf("URLSession replayed stored cookie %q on second request", secondCookie)
	}

	// Explicit Cookie header on a request must still be forwarded even with cookie storage disabled.
	if _, err := httpGetNoRedirect(context.Background(), srv.URL+"/check", imageload.Header{"Cookie": {"explicit=1"}}, nil); err != nil {
		t.Fatal(err)
	}
	if secondCookie != "explicit=1" {
		t.Fatalf("URLSession dropped explicit Cookie header: got %q, want %q", secondCookie, "explicit=1")
	}
}

// TestHTTPToFileConnections downloads over HTTP/2, which puts the requests of one URLSession on one connection: downloads to files at the same time still have a connection each, as some hosts limit the speed of each.
func TestHTTPToFileConnections(t *testing.T) {
	const n = 4
	var mu sync.Mutex
	conns := map[string]string{}
	arrived := make(chan struct{}, 2*n)
	release := make(chan struct{})
	srv := httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		conns[r.RemoteAddr] = r.Proto
		mu.Unlock()
		arrived <- struct{}{}
		<-release
		_, _ = io.WriteString(w, r.URL.Path)
	}))
	srv.EnableHTTP2 = true
	srv.StartTLS()
	defer srv.Close()

	session()
	// A delegate that also takes the server's certificate, which no one signed.
	trusting := RegisterClass("NsgoHTTPTrustingDelegate", objc.GetClass("NsgoHTTPDelegate"), nil, []objc.MethodDef{
		{Cmd: sel("URLSession:didReceiveChallenge:completionHandler:"), Fn: func(_ objc.ID, _ objc.SEL, _, challenge, handler objc.ID) {
			trust := challenge.Send(sel("protectionSpace")).Send(sel("serverTrust"))
			credential := objc.ID(Class("NSURLCredential")).Send(sel("credentialForTrust:"), trust)
			CallBlock(handler, 0, uintptr(credential)) // NSURLSessionAuthChallengeUseCredential
		}},
	})
	was := urlSession.delegate
	urlSession.delegate = objc.ID(trusting).Send(sel("new"))
	defer func() { urlSession.delegate = was }()

	dir := t.TempDir()
	var wg sync.WaitGroup
	for i := range n {
		wg.Go(func() {
			dst, path := filepath.Join(dir, strconv.Itoa(i)), "/"+strconv.Itoa(i)
			resp, err := httpGetToFileNoRedirect(t.Context(), srv.URL+path, imageload.Header{}, dst, nil)
			if err != nil || resp.Status != 200 {
				t.Errorf("download %d: %+v, %v", i, resp, err)
				arrived <- struct{}{}
				return
			}
			if got, err := os.ReadFile(dst); err != nil || string(got) != path {
				t.Errorf("download %d wrote %q, %v", i, got, err)
			}
		})
	}
	for range n {
		<-arrived
	}
	close(release)
	wg.Wait()
	if len(conns) != n {
		t.Errorf("%d downloads at once came over %d connections: %v", n, len(conns), conns)
	}
	for conn, proto := range conns {
		if proto != "HTTP/2.0" {
			t.Errorf("%s spoke %s, want HTTP/2.0, whose requests can share a connection", conn, proto)
		}
	}
}

// TestHTTPToFileKeepsTheAnswerOfABrokenDownload ends a download early, by the server and by its context: what arrived is in the file, and the answer says what it is, which a later request resumes.
func TestHTTPToFileKeepsTheAnswerOfABrokenDownload(t *testing.T) {
	hang := make(chan struct{})
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("ETag", `"1"`)
		w.Header().Set("Content-Length", "100000")
		_, _ = w.Write(make([]byte, 50000))
		w.(http.Flusher).Flush()
		if r.URL.Path == "/hang" {
			<-hang
		} else {
			// The bytes reach the client before the connection ends.
			time.Sleep(200 * time.Millisecond)
		}
		panic(http.ErrAbortHandler)
	}))
	defer srv.Close()
	defer close(hang)
	for _, path := range []string{"/abort", "/hang"} {
		dst := filepath.Join(t.TempDir(), "file")
		ctx, cancel := context.WithCancel(t.Context())
		defer cancel()
		resp, err := httpGetToFileNoRedirect(ctx, srv.URL+path, imageload.Header{}, dst, func(loaded, _ int64) {
			if path == "/hang" && loaded == 50000 {
				cancel()
			}
		})
		if err == nil || resp == nil || resp.Status != 200 || resp.Header.Get("ETag") != `"1"` {
			t.Errorf("%s: %+v, %v, want the answer and an error", path, resp, err)
		}
		if info, err := os.Stat(dst); err != nil || info.Size() != 50000 {
			t.Errorf("%s: wrote %+v, %v, want 50000 bytes", path, info, err)
		}
	}
}
