package updatehttp_test

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/nsgo-dev/nsgo/internal/driver"
	"github.com/nsgo-dev/nsgo/internal/platform/imageload"
	"github.com/nsgo-dev/nsgo/internal/platform/updatedownload"
	"github.com/nsgo-dev/nsgo/internal/platform/updatefeed"
	"github.com/nsgo-dev/nsgo/internal/platform/updates"
	"github.com/nsgo-dev/nsgo/internal/updatemanifest"
	"github.com/nsgo-dev/nsgo/updater/updatehttp"
	"github.com/nsgo-dev/nsgo/updater/updatekey"
)

// proxy tunnels CONNECT requests to origin, wherever they ask to go, recording each.
type proxy struct {
	origin  string
	mu      sync.Mutex
	tunnels []string
}

func (p *proxy) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodConnect {
		http.Error(w, "CONNECT only", http.StatusMethodNotAllowed)
		return
	}
	p.mu.Lock()
	p.tunnels = append(p.tunnels, r.Host)
	p.mu.Unlock()
	upstream, err := net.Dial("tcp", p.origin)
	if err != nil {
		http.Error(w, err.Error(), http.StatusBadGateway)
		return
	}
	conn, buf, err := w.(http.Hijacker).Hijack()
	if err != nil {
		upstream.Close()
		return
	}
	_, _ = conn.Write([]byte("HTTP/1.1 200 Connection Established\r\n\r\n"))
	go func() {
		_, _ = io.Copy(upstream, buf)
		upstream.Close()
	}()
	_, _ = io.Copy(conn, upstream)
	conn.Close()
}

// An app's client carries the check and the download, through the proxy it names, and the platform's client is never asked.
func TestUseCarriesEveryRequestThroughTheAppsClient(t *testing.T) {
	key, err := updatekey.Generate(updatekey.Ed25519)
	if err != nil {
		t.Fatal(err)
	}
	pkg := []byte(strings.Repeat("an APK ", 1000))
	sum := sha256.Sum256(pkg)
	m := updatemanifest.Manifest{Name: "Hello", Releases: []updatemanifest.Release{{
		Version: "1.1", Build: "11", Published: time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC),
		Targets: map[string][]updatemanifest.Package{"android_arm64": {{URL: "hello-1.1.apk", Size: int64(len(pkg)), SHA256: hex.EncodeToString(sum[:]), Kind: updatemanifest.APK}}},
	}}}
	body, err := m.Marshal()
	if err != nil {
		t.Fatal(err)
	}
	manifest, err := updatemanifest.Sign(body, nil, key)
	if err != nil {
		t.Fatal(err)
	}

	var mu sync.Mutex
	var served []string
	origin := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		served = append(served, r.URL.Path)
		mu.Unlock()
		switch r.URL.Path {
		case "/releases/nsgo-update.yaml":
			_, _ = w.Write(manifest)
		case "/releases/hello-1.1.apk":
			http.ServeContent(w, r, "hello-1.1.apk", time.Time{}, strings.NewReader(string(pkg)))
		default:
			// The mirror has nothing.
			http.NotFound(w, r)
		}
	}))
	defer origin.Close()
	p := &proxy{origin: origin.Listener.Addr().String()}
	front := httptest.NewServer(p)
	defer front.Close()
	proxyURL, _ := url.Parse(front.URL)
	transport := origin.Client().Transport.(*http.Transport).Clone()
	transport.Proxy = http.ProxyURL(proxyURL)
	// The proxy is the only way to example.com, which the test's certificate names.
	transport.DialContext = func(ctx context.Context, network, addr string) (net.Conn, error) {
		if addr != proxyURL.Host {
			return nil, errors.New("dialled " + addr + " without the proxy")
		}
		return (&net.Dialer{}).DialContext(ctx, network, addr)
	}
	redirected := false
	updatehttp.Use(&http.Client{Transport: transport, CheckRedirect: func(*http.Request, []*http.Request) error {
		redirected = true
		return nil
	}})
	t.Cleanup(func() { updatehttp.Use(nil) })
	if driver.UpdateHTTP() == nil {
		t.Fatal("Use set no client")
	}

	fail := func(context.Context, string, imageload.Header, imageload.Progress) (*imageload.Response, error) {
		t.Error("the platform's client was asked")
		return nil, errors.New("unused")
	}
	failToFile := func(context.Context, string, imageload.Header, string, imageload.Progress) (*imageload.Response, error) {
		t.Error("the platform's client was asked")
		return nil, errors.New("unused")
	}
	http0, http1, file0, file1 := imageload.HTTP, imageload.HTTPNoRedirect, imageload.HTTPToFile, imageload.HTTPToFileNoRedirect
	imageload.HTTP, imageload.HTTPNoRedirect, imageload.HTTPToFile, imageload.HTTPToFileNoRedirect = fail, fail, failToFile, failToFile
	t.Cleanup(func() {
		imageload.HTTP, imageload.HTTPNoRedirect, imageload.HTTPToFile, imageload.HTTPToFileNoRedirect = http0, http1, file0, file1
	})

	const manifestURL = "https://example.com/releases/nsgo-update.yaml"
	c := updates.Config{App: "Hello", Version: "1.0", Build: "10", Channel: "direct", Manifest: manifestURL, ManifestKey: key.Public().String(),
		Target: "android_arm64", Mirrors: []string{"https://example.com/mirror/"}}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	found := updatefeed.Find(ctx, c, driver.UpdateRequest{}, updatefeed.Android)
	if found.Err != "" || found.Version != "1.1" || found.Download != "https://example.com/releases/hello-1.1.apk" {
		t.Fatalf("Find = %+v", found)
	}
	dir := t.TempDir()
	if err := os.Chmod(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	var progress int64
	path, err := updatedownload.Download(ctx, found, dir, func(p driver.UpdateDownloadProgress) { progress = p.Loaded })
	if err != nil {
		t.Fatal(err)
	}
	defer updatedownload.ForgetVerified(path)
	if got, _ := os.ReadFile(path); string(got) != string(pkg) || progress != int64(len(pkg)) {
		t.Errorf("staged %d bytes, progress %d", len(got), progress)
	}
	// The mirror has neither; the origin, which served the manifest, is asked first for the package.
	want := []string{"/mirror/https://example.com/releases/nsgo-update.yaml", "/releases/nsgo-update.yaml", "/releases/hello-1.1.apk"}
	if !slices.Equal(served, want) {
		t.Errorf("served %q, want %q", served, want)
	}
	if len(p.tunnels) == 0 || slices.ContainsFunc(p.tunnels, func(h string) bool { return h != "example.com:443" }) {
		t.Errorf("tunnels %q", p.tunnels)
	}
	if redirected {
		t.Error("the client followed a redirect itself")
	}

	updatehttp.Use(nil)
	if driver.UpdateHTTP() != nil {
		t.Error("Use(nil) kept the client")
	}
}

// Parts of a file asked for at the same time come over a connection each, where HTTP/2, which the app's client speaks otherwise, would send them over one: some hosts limit the speed of each connection.
func TestUseGivesPartsOfAFileConnectionsOfTheirOwn(t *testing.T) {
	const n = 4
	var mu sync.Mutex
	conns := map[string]int{}
	arrived := make(chan struct{}, 2*n)
	release := make(chan struct{})
	origin := httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Range") == "" {
			_, _ = io.WriteString(w, r.Proto)
			return
		}
		mu.Lock()
		conns[r.RemoteAddr]++
		mu.Unlock()
		arrived <- struct{}{}
		<-release
		w.WriteHeader(http.StatusPartialContent)
		_, _ = io.WriteString(w, r.Proto)
	}))
	origin.EnableHTTP2 = true
	origin.StartTLS()
	defer origin.Close()
	updatehttp.Use(origin.Client())
	t.Cleanup(func() { updatehttp.Use(nil) })
	get := driver.UpdateHTTP()

	var whole strings.Builder
	if _, _, err := get(t.Context(), origin.URL, nil, &whole, nil); err != nil || whole.String() != "HTTP/2.0" {
		t.Fatalf("a whole file came over %q, %v, want the client's HTTP/2.0", whole.String(), err)
	}
	var wg sync.WaitGroup
	for i := range n {
		wg.Go(func() {
			var part strings.Builder
			status, _, err := get(t.Context(), origin.URL, map[string][]string{"Range": {"bytes=0-1"}}, &part, nil)
			if err != nil || status != http.StatusPartialContent || part.String() != "HTTP/1.1" {
				t.Errorf("part %d: %d %q, %v", i, status, part.String(), err)
				arrived <- struct{}{}
			}
		})
	}
	for range n {
		<-arrived
	}
	close(release)
	wg.Wait()
	if len(conns) != n {
		t.Errorf("%d requests at once came over %d connections: %v", n, len(conns), conns)
	}
}
