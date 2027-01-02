package updatedownload

import (
	"bytes"
	"context"
	"fmt"
	"math/rand/v2"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/nsgo-dev/nsgo/internal/driver"
	"github.com/nsgo-dev/nsgo/internal/platform/imageload"
)

// rangeRequest is what a rangeServer was asked for: Range is its header, and Conn names the connection.
type rangeRequest struct{ Range, Conn string }

// rangeServer serves data as GitHub's release assets do, with ranges and validators, at most rate bytes a second over each connection (0 for no limit). answer, when set, may answer a request itself.
type rangeServer struct {
	*httptest.Server
	rate   int
	answer func(w http.ResponseWriter, r *http.Request, n int) bool

	mu        sync.Mutex
	data      []byte
	etag      string
	requests  []rangeRequest
	active    int
	maxActive int
	sent      int64
	transfers int // of the client, running
}

func serveRanges(t *testing.T, data []byte) *rangeServer {
	t.Helper()
	saveHTTPGlobals(t)
	t.Cleanup(imageload.AllowLoopbackHTTPForTest(true))
	s := &rangeServer{data: data, etag: `"1"`}
	s.Server = httptest.NewServer(s)
	t.Cleanup(s.Close)
	installHTTPTestToFileNoRedirect(t)
	get := imageload.HTTPToFileNoRedirect
	imageload.HTTPToFileNoRedirect = func(ctx context.Context, url string, header imageload.Header, dst string, progress imageload.Progress) (*imageload.Response, error) {
		s.mu.Lock()
		s.transfers++
		s.mu.Unlock()
		defer func() {
			s.mu.Lock()
			s.transfers--
			s.mu.Unlock()
		}()
		return get(ctx, url, header, dst, progress)
	}
	return s
}

func (s *rangeServer) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	s.mu.Lock()
	s.requests = append(s.requests, rangeRequest{r.Header.Get("Range"), r.RemoteAddr})
	n := len(s.requests)
	s.active++
	s.maxActive = max(s.maxActive, s.active)
	s.mu.Unlock()
	defer func() {
		s.mu.Lock()
		s.active--
		s.mu.Unlock()
	}()
	if s.answer != nil && s.answer(w, r, n) {
		return
	}
	s.serve(w, r)
}

func (s *rangeServer) serve(w http.ResponseWriter, r *http.Request) {
	s.mu.Lock()
	data, etag := s.data, s.etag
	s.mu.Unlock()
	w.Header().Set("ETag", etag)
	http.ServeContent(&slowWriter{w, r, s}, r, "", time.Time{}, bytes.NewReader(data))
}

// waitIdle waits until every request has been answered. A client that hangs up does not wait for that: the server may still be writing a piece, which it counts as sent afterwards.
func (s *rangeServer) waitIdle(t *testing.T) {
	t.Helper()
	for deadline := time.Now().Add(10 * time.Second); ; time.Sleep(time.Millisecond) {
		s.mu.Lock()
		active := s.active
		s.mu.Unlock()
		if active == 0 {
			return
		}
		if time.Now().After(deadline) {
			t.Fatalf("the server still answers %d requests", active)
		}
	}
}

// sentBytes is how much the server sent, once it has answered every request.
func (s *rangeServer) sentBytes(t *testing.T) int64 {
	t.Helper()
	s.waitIdle(t)
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.sent
}

func (s *rangeServer) ranges() []rangeRequest {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]rangeRequest(nil), s.requests...)
}

// askedForAll reports whether a request without a range came in.
func (s *rangeServer) askedForAll() bool {
	return slices.ContainsFunc(s.ranges(), func(r rangeRequest) bool { return r.Range == "" })
}

// slowWriter sends at the server's rate.
type slowWriter struct {
	http.ResponseWriter
	r *http.Request
	s *rangeServer
}

func (w *slowWriter) Write(p []byte) (int, error) {
	done := 0
	for len(p) > 0 {
		n := min(len(p), 16<<10)
		if w.s.rate > 0 {
			select {
			case <-w.r.Context().Done():
				return done, w.r.Context().Err()
			case <-time.After(time.Duration(n) * time.Second / time.Duration(w.s.rate)):
			}
		}
		n, err := w.ResponseWriter.Write(p[:n])
		done += n
		w.s.mu.Lock()
		w.s.sent += int64(n)
		w.s.mu.Unlock()
		if err != nil {
			return done, err
		}
		w.ResponseWriter.(http.Flusher).Flush()
		p = p[n:]
	}
	return done, nil
}

// randomBytes are n bytes in which every piece differs, so one in the wrong place shows.
func randomBytes(n int, seed byte) []byte {
	data := make([]byte, n)
	_, _ = rand.NewChaCha8([32]byte{seed}).Read(data)
	return data
}

// downloadGrowing downloads u to dir and checks the package and that the loaded bytes only grew, up to all of them.
func downloadGrowing(t *testing.T, u driver.Update, dir string, want []byte) {
	t.Helper()
	var mu sync.Mutex
	var last int64
	path, err := Download(context.Background(), u, dir, func(p driver.UpdateDownloadProgress) {
		mu.Lock()
		defer mu.Unlock()
		if p.Loaded < last || p.Loaded > u.Size || p.Total != u.Size {
			t.Errorf("progress %d of %d after %d", p.Loaded, p.Total, last)
		}
		last = p.Loaded
	})
	if err != nil {
		t.Fatal(err)
	}
	ForgetVerified(path)
	if got, err := os.ReadFile(path); err != nil || !bytes.Equal(got, want) {
		t.Errorf("staged %d bytes that are not the package, %v", len(got), err)
	}
	if last != u.Size {
		t.Errorf("progress ended at %d of %d", last, u.Size)
	}
	_ = os.Remove(path)
	checkLeft(t, dir)
}

// checkLeft checks that a download left nothing but what a later one resumes.
func checkLeft(t *testing.T, dir string, suffixes ...string) {
	t.Helper()
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
next:
	for _, e := range entries {
		for _, suffix := range append(suffixes, ".lock") {
			if strings.HasSuffix(e.Name(), suffix) {
				continue next
			}
		}
		t.Errorf("the download left %s", e.Name())
	}
}

// A host that limits each connection serves a package several times faster than over one (#7684).
func TestDownloadReadsALargeFileOverSeveralConnections(t *testing.T) {
	data := randomBytes(8<<20, 1)
	s := serveRanges(t, data)
	s.rate = 1 << 20
	start := time.Now()
	downloadGrowing(t, updateFixture(t, s.URL+"/app.dmg", data), privateStagingDir(t), data)
	if took := time.Since(start); took > 4*time.Second {
		t.Errorf("took %v, where one connection takes 8s", took)
	}
	conns := map[string]bool{}
	for _, r := range s.ranges() {
		if !strings.HasPrefix(r.Range, "bytes=") || strings.HasSuffix(r.Range, "-") {
			t.Errorf("asked for %q, want a bounded range", r.Range)
		}
		conns[r.Conn] = true
	}
	if s.maxActive != Connections || len(conns) < Connections {
		t.Errorf("%d requests at once over %d connections, want %d", s.maxActive, len(conns), Connections)
	}
	if sent := s.sentBytes(t); sent != int64(len(data)) {
		t.Errorf("the server sent %d bytes of %d", sent, len(data))
	}
}

func TestDownloadUsesOneConnectionWithoutRanges(t *testing.T) {
	for name, c := range map[string]struct {
		size   int
		answer func(w http.ResponseWriter, r *http.Request, data []byte)
		want   []string
	}{
		"a small package": {size: segmentedBytes - 1, want: []string{""}},
		"Range ignored": {size: 6 << 20, want: []string{"bytes=0-65535"}, answer: func(w http.ResponseWriter, r *http.Request, data []byte) {
			_, _ = w.Write(data)
		}},
		"Range refused": {size: 6 << 20, want: []string{"bytes=0-65535", ""}, answer: func(w http.ResponseWriter, r *http.Request, data []byte) {
			if r.Header.Get("Range") != "" {
				w.WriteHeader(http.StatusForbidden)
				return
			}
			_, _ = w.Write(data)
		}},
		"unknown size": {size: 6 << 20, want: []string{"bytes=0-65535", "bytes=65536-"}, answer: func(w http.ResponseWriter, r *http.Request, data []byte) {
			from, to := 0, 65535
			if r.Header.Get("Range") != "bytes=0-65535" {
				from, to = 65536, len(data)-1
			}
			w.Header().Set("Content-Range", fmt.Sprintf("bytes %d-%d/*", from, to))
			w.WriteHeader(http.StatusPartialContent)
			_, _ = w.Write(data[from : to+1])
		}},
	} {
		t.Run(name, func(t *testing.T) {
			data := randomBytes(c.size, 2)
			s := serveRanges(t, data)
			if c.answer != nil {
				s.answer = func(w http.ResponseWriter, r *http.Request, _ int) bool { c.answer(w, r, data); return true }
			}
			downloadGrowing(t, updateFixture(t, s.URL+"/app.dmg", data), privateStagingDir(t), data)
			var got []string
			for _, r := range s.ranges() {
				got = append(got, r.Range)
			}
			if fmt.Sprintf("%q", got) != fmt.Sprintf("%q", c.want) {
				t.Errorf("asked for %q, want %q", got, c.want)
			}
		})
	}
}

// Pieces of two files never make a package: the file is read again over one connection, whether the server answers If-Range with the whole file or with the other file's range.
func TestDownloadStartsAgainWhenTheFileChanges(t *testing.T) {
	for _, ifRange := range []bool{true, false} {
		t.Run(fmt.Sprintf("If-Range %v", ifRange), func(t *testing.T) {
			data := randomBytes(8<<20, 3)
			s := serveRanges(t, randomBytes(8<<20, 4))
			s.answer = func(w http.ResponseWriter, r *http.Request, n int) bool {
				if n == 5 {
					s.mu.Lock()
					s.data, s.etag = data, `"2"`
					s.mu.Unlock()
				}
				if !ifRange {
					r.Header.Del("If-Range")
				}
				return false
			}
			dir := privateStagingDir(t)
			path, err := Download(context.Background(), updateFixture(t, s.URL+"/app.dmg", data), dir, nil)
			if err != nil {
				t.Fatal(err)
			}
			ForgetVerified(path)
			if got, _ := os.ReadFile(path); !bytes.Equal(got, data) {
				t.Error("the package is not the new file")
			}
			if !s.askedForAll() {
				t.Errorf("asked for %q, never the whole file", s.ranges())
			}
			_ = os.Remove(path)
			checkLeft(t, dir)
		})
	}
}

// Bytes that are not the package's, in an answer that looks right, are thrown away: nothing but the package is ever staged.
func TestDownloadRejectsAPieceOfAnotherFile(t *testing.T) {
	data := randomBytes(8<<20, 5)
	s := serveRanges(t, data)
	s.answer = func(w http.ResponseWriter, r *http.Request, n int) bool {
		if r.Header.Get("Range") == "" {
			w.WriteHeader(http.StatusNotFound)
			return true
		}
		if n == 4 {
			bad := bytes.Clone(data)
			for i := range bad {
				bad[i] ^= 1
			}
			w.Header().Set("ETag", `"1"`)
			http.ServeContent(w, r, "", time.Time{}, bytes.NewReader(bad))
			return true
		}
		return false
	}
	dir := privateStagingDir(t)
	if path, err := Download(context.Background(), updateFixture(t, s.URL+"/app.dmg", data), dir, nil); err == nil {
		t.Fatalf("staged %s from a wrong piece", path)
	}
	checkLeft(t, dir)
}

// A connection that ends early leaves its bytes, and only the rest of its piece is asked for again. An answer with another range than asked for is not taken for the piece.
func TestDownloadCompletesAShortPiece(t *testing.T) {
	data := randomBytes(8<<20, 6)
	t.Run("broken off", func(t *testing.T) {
		s := serveRanges(t, data)
		s.answer = func(w http.ResponseWriter, r *http.Request, n int) bool {
			if n != 4 {
				return false
			}
			var from, to int
			_, _ = fmt.Sscanf(r.Header.Get("Range"), "bytes=%d-%d", &from, &to)
			w.Header().Set("ETag", `"1"`)
			w.Header().Set("Content-Range", fmt.Sprintf("bytes %d-%d/%d", from, to, len(data)))
			w.Header().Set("Content-Length", fmt.Sprint(to-from+1))
			w.WriteHeader(http.StatusPartialContent)
			half := (to - from + 1) / 2
			_, _ = w.Write(data[from : from+half])
			w.(http.Flusher).Flush()
			s.mu.Lock()
			s.sent += int64(half)
			s.mu.Unlock()
			panic(http.ErrAbortHandler)
		}
		downloadGrowing(t, updateFixture(t, s.URL+"/app.dmg", data), privateStagingDir(t), data)
		if sent := s.sentBytes(t); sent != int64(len(data)) {
			t.Errorf("the server sent %d bytes of %d", sent, len(data))
		}
	})
	t.Run("another range", func(t *testing.T) {
		s := serveRanges(t, data)
		s.answer = func(w http.ResponseWriter, r *http.Request, n int) bool {
			if n == 4 {
				r.Header.Set("Range", "bytes=0-99999")
			}
			return false
		}
		dir := privateStagingDir(t)
		path, err := Download(context.Background(), updateFixture(t, s.URL+"/app.dmg", data), dir, nil)
		if err != nil {
			t.Fatal(err)
		}
		ForgetVerified(path)
		if !s.askedForAll() {
			t.Errorf("asked for %q, never the whole file", s.ranges())
		}
	})
}

// A cancelled download has ended its connections when it returns, and leaves only its partial file, from which the next goes on.
func TestDownloadCancelEndsEveryConnection(t *testing.T) {
	data := randomBytes(8<<20, 7)
	s := serveRanges(t, data)
	s.rate = 2 << 20
	u := updateFixture(t, s.URL+"/app.dmg", data)
	dir := privateStagingDir(t)
	ctx, cancel := context.WithCancel(context.Background())
	path, err := Download(ctx, u, dir, func(p driver.UpdateDownloadProgress) {
		if p.Loaded > 2<<20 {
			cancel()
		}
	})
	if err == nil {
		t.Fatalf("a cancelled download staged %s", path)
	}
	s.mu.Lock()
	running := s.transfers
	s.mu.Unlock()
	if running != 0 {
		t.Errorf("%d transfers ran on", running)
	}
	checkLeft(t, dir, ".part", ".meta")
	parts, _ := filepath.Glob(filepath.Join(dir, "*.part"))
	if len(parts) != 1 {
		t.Fatalf("partial files %q, want one", parts)
	}
	part, err := os.ReadFile(parts[0])
	if err != nil || len(part) <= probeBytes || !bytes.HasPrefix(data, part) {
		t.Fatalf("the partial file has %d bytes, which are the package's start: %v, %v", len(part), bytes.HasPrefix(data, part), err)
	}

	s.waitIdle(t)
	s.mu.Lock()
	s.sent, s.rate = 0, 0
	s.mu.Unlock()
	downloadGrowing(t, u, dir, data)
	if sent, want := s.sentBytes(t), int64(len(data)-len(part)); sent != want {
		t.Errorf("the next download read %d bytes, want the %d missing", sent, want)
	}
}

// A host that refuses many connections is asked over fewer, and what arrived is kept.
func TestDownloadUsesFewerConnectionsWhenRefused(t *testing.T) {
	data := randomBytes(8<<20, 8)
	s := serveRanges(t, data)
	s.rate = 16 << 20
	s.answer = func(w http.ResponseWriter, _ *http.Request, _ int) bool {
		s.mu.Lock()
		refused := s.active > 2
		s.mu.Unlock()
		if refused {
			w.WriteHeader(http.StatusServiceUnavailable)
		}
		return refused
	}
	downloadGrowing(t, updateFixture(t, s.URL+"/app.dmg", data), privateStagingDir(t), data)
}

// What the connections to a source that fails have read is not read again from the next.
func TestDownloadCompletesPiecesFromTheNextSource(t *testing.T) {
	data := randomBytes(8<<20, 9)
	s := serveRanges(t, data)
	s.answer = func(w http.ResponseWriter, r *http.Request, n int) bool {
		if r.URL.Path == "/mirror" && n > 1 && strings.HasPrefix(r.Header.Get("Range"), "bytes=65536-") {
			w.WriteHeader(http.StatusBadGateway)
			return true
		}
		return false
	}
	u := updateFixture(t, s.URL+"/app.dmg", data)
	u.Sources = []string{s.URL + "/mirror", u.Download}
	RetryWait = 200 * time.Millisecond
	downloadGrowing(t, u, privateStagingDir(t), data)
	if sent := s.sentBytes(t); sent != int64(len(data)) {
		t.Errorf("the server sent %d bytes of %d", sent, len(data))
	}
}

// A connection that sends nothing more is replaced while the others go on.
func TestDownloadReplacesAStalledConnection(t *testing.T) {
	was := SourceStall
	SourceStall = 500 * time.Millisecond
	t.Cleanup(func() { SourceStall = was })
	data := randomBytes(8<<20, 10)
	s := serveRanges(t, data)
	s.rate = 1 << 20
	s.answer = func(w http.ResponseWriter, r *http.Request, n int) bool {
		if n != 3 {
			return false
		}
		<-r.Context().Done()
		return true
	}
	downloadGrowing(t, updateFixture(t, s.URL+"/app.dmg", data), privateStagingDir(t), data)
	if probes := strings.Count(fmt.Sprint(s.ranges()), "bytes=0-"); probes != 1 {
		t.Errorf("the download started %d times", probes)
	}
}
