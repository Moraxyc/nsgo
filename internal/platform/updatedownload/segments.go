package updatedownload

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/url"
	"os"
	"sync"
	"time"

	"github.com/nsgo-dev/nsgo/internal/driver"
	"github.com/nsgo-dev/nsgo/internal/platform/imageload"
)

// Connections is how many connections a file is read over at once from a source that answers Range requests, as hosts such as GitHub's release assets limit the speed of each connection. A backend whose HTTP client runs few downloads at once sets less.
var Connections = 8

const (
	// segmentedBytes is the least a download must still need to be worth more than one connection.
	segmentedBytes = 4 << 20
	// probeBytes is how much the first request asks for, whose answer says whether the source has ranges: little, as the other connections wait for it.
	probeBytes = 64 << 10
	// A piece has between minPieceBytes and maxPieceBytes: several for each connection of a large file, so a slow one holds up little at the end.
	minPieceBytes = 1 << 20
	maxPieceBytes = 8 << 20
)

// errPieces is what a source fails with whose pieces are not parts of one file of the package's size, as one that ignores Range for some requests or whose file changed sends. Its file is then read over one connection.
var errPieces = errors.New("updater: the source's ranges are not of one file")

// sourceState is what a download learned about one of its sources.
type sourceState struct {
	// wholeOnly says that it answered a Range request with the whole file.
	wholeOnly bool
	// single says that its file is read over one connection, as its pieces did not agree (errPieces) or it does not say how large the file is.
	single bool
	// connections is how many connections it is read over, fewer after it refused some.
	connections int
}

// segmented reports whether a file with missing bytes to read is read over several connections.
func (s *sourceState) segmented(missing int64) bool {
	return missing >= segmentedBytes && Connections > 1 && !s.wholeOnly && !s.single &&
		(driver.UpdateHTTP() != nil || imageload.HTTPToFileNoRedirect != nil || imageload.HTTPToFile != nil)
}

// piece is the bytes from start to end, exclusive, of a file. Its first have bytes are in file, and loading more are on their way.
type piece struct {
	start, end    int64
	file          string
	have, loading int64
	taken         bool
}

func (p *piece) complete() bool { return p.have == p.end-p.start }

func (p *piece) drop() {
	if p.file != "" {
		_ = os.Remove(p.file)
	}
	p.file, p.have, p.loading = "", 0, 0
}

// pieces is the part of a file after its partial file, which holds the bytes before it: list covers the rest without gaps. A piece moves to the partial file once every one before it has, so that file stays one run of bytes from the start and a download in another process resumes it. What the pieces hold when a source fails, the next source or the next round completes.
type pieces struct {
	dir  string
	mu   sync.Mutex
	list []*piece
}

// size is how many bytes the pieces hold.
func (h *pieces) size() int64 {
	h.mu.Lock()
	defer h.mu.Unlock()
	var n int64
	for _, p := range h.list {
		n += p.have
	}
	return n
}

// drop removes every piece.
func (h *pieces) drop() {
	h.mu.Lock()
	defer h.mu.Unlock()
	for _, p := range h.list {
		p.drop()
	}
	h.list = nil
}

// probeEnd is where the first request's range ends, exclusive, when the partial file holds existing bytes.
func (h *pieces) probeEnd(existing int64) int64 {
	h.mu.Lock()
	defer h.mu.Unlock()
	end := existing + probeBytes
	if len(h.list) > 0 && h.list[0].start <= existing && existing < h.list[0].end {
		end = min(end, h.list[0].end)
	}
	return end
}

// plan makes the pieces cover a file of size bytes after the existing ones of its partial file, keeping those an earlier source left.
func (h *pieces) plan(existing, size int64, connections int) {
	h.mu.Lock()
	defer h.mu.Unlock()
	for len(h.list) > 0 && h.list[0].end <= existing {
		h.list[0].drop()
		h.list = h.list[1:]
	}
	if len(h.list) > 0 && h.list[0].start <= existing {
		if first := h.list[0]; first.start < existing {
			first.drop()
			first.start = existing
		}
		for _, p := range h.list {
			p.taken, p.loading = false, 0
		}
		return
	}
	for _, p := range h.list {
		p.drop()
	}
	h.list = nil
	step := min(max((size-existing+int64(connections)-1)/int64(connections), minPieceBytes), maxPieceBytes)
	for start := existing; start < size; start += step {
		h.list = append(h.list, &piece{start: start, end: min(start+step, size)})
	}
}

// take returns a piece that is not complete for a connection to read, nil when none is left.
func (h *pieces) take() *piece {
	h.mu.Lock()
	defer h.mu.Unlock()
	for _, p := range h.list {
		if !p.taken && !p.complete() {
			p.taken = true
			return p
		}
	}
	return nil
}

// commit appends the complete pieces at the start of the list to the partial file, and what the first of the others holds too once no connection reads it any more (partial).
func (h *pieces) commit(partName string, partial bool) error {
	h.mu.Lock()
	defer h.mu.Unlock()
	for len(h.list) > 0 {
		p := h.list[0]
		if p.have == 0 || !p.complete() && !partial {
			return nil
		}
		if err := appendFile(partName, p.file); err != nil {
			// Bytes of a failed append would be taken for those of the next piece.
			_ = os.Truncate(partName, p.start)
			return fmt.Errorf("updater: append download: %w", err)
		}
		start := p.start + p.have
		p.drop()
		if start < p.end {
			p.start = start
			return nil
		}
		h.list = h.list[1:]
	}
	return nil
}

// keep adds the n bytes in file to what p holds.
func (h *pieces) keep(p *piece, file string, n int64) error {
	h.mu.Lock()
	defer h.mu.Unlock()
	if p.file == "" {
		p.file = file
	} else {
		if err := appendFile(p.file, file); err != nil {
			p.drop()
			return fmt.Errorf("updater: append download: %w", err)
		}
		_ = os.Remove(file)
	}
	p.have, p.loading = p.have+n, 0
	return nil
}

// fetchPieces reads the rest of the file at partName from source over several connections, each asking for a piece at a time. meta is what the first answer said about the file, which each piece's must agree with (errPieces). A piece whose connection fails is asked for once more, and again while it gets further; then every connection ends, and the pieces keep what arrived.
func fetchPieces(ctx context.Context, source *url.URL, partName string, held *pieces, st *sourceState, meta partMeta, size int64, report imageload.Progress) error {
	existing := readPartSize(partName)
	if st.connections <= 0 {
		st.connections = Connections
	}
	held.plan(existing, size, Connections)
	before := existing + held.size()

	ctx, cancel := context.WithCancelCause(ctx)
	defer cancel(nil)
	// progress holds the lock while it reports, so that the counts of several connections arrive in order.
	progress := func(p *piece, loaded int64) {
		held.mu.Lock()
		defer held.mu.Unlock()
		p.loading = min(loaded, p.end-p.start-p.have)
		sum := size
		for _, p := range held.list {
			sum -= p.end - p.start - p.have - p.loading
		}
		if report != nil && ctx.Err() == nil {
			report(sum, size)
		}
	}
	var (
		wg     sync.WaitGroup
		failed sync.Once
		first  error
	)
	for range st.connections {
		wg.Go(func() {
			for ctx.Err() == nil {
				p := held.take()
				if p == nil {
					return
				}
				err := fetchPiece(ctx, source, held, p, meta, size, progress)
				if err == nil {
					err = held.commit(partName, false)
				}
				if err != nil {
					failed.Do(func() { first = err })
					cancel(err)
					return
				}
			}
		})
	}
	wg.Wait()
	if first == nil {
		if first = context.Cause(ctx); first == nil {
			if report != nil {
				report(size, size)
			}
			return nil
		}
	}
	if errors.Is(first, errPieces) {
		return first
	}
	if err := held.commit(partName, true); err != nil {
		return errors.Join(first, err)
	}
	// A source that answers an error to some of its requests, or takes no more connections, is asked over fewer.
	if _, refused := errors.AsType[statusError](first); refused || readPartSize(partName)+held.size() == before {
		st.connections = max(st.connections/2, 1)
	}
	return first
}

// fetchPiece reads what p misses, again once after it failed transiently, and as often as it got further.
func fetchPiece(ctx context.Context, source *url.URL, held *pieces, p *piece, meta partMeta, size int64, progress func(*piece, int64)) error {
	for again := true; ; {
		had := p.have
		err := fetchPieceOnce(ctx, source, held, p, meta, size, progress)
		if err == nil || ctx.Err() != nil || errors.Is(err, errPieces) {
			return err
		}
		if !transient(err) {
			// The source answered the first request with a range, so it refuses this one for its connection.
			return fmt.Errorf("%w: %w", errPieces, err)
		}
		if !again && p.have == had {
			return err
		}
		again = false
		timer := time.NewTimer(RetryWait)
		select {
		case <-ctx.Done():
			timer.Stop()
			return err
		case <-timer.C:
		}
	}
}

// fetchPieceOnce asks source for what p misses, and keeps what arrives when the answer is that range of the file.
func fetchPieceOnce(ctx context.Context, source *url.URL, held *pieces, p *piece, meta partMeta, size int64, progress func(*piece, int64)) error {
	f, err := os.CreateTemp(held.dir, ".nsgo-update-chunk-*.tmp")
	if err != nil {
		return fmt.Errorf("updater: create piece: %w", err)
	}
	file := f.Name()
	kept := false
	defer func() {
		if !kept {
			_ = os.Remove(file)
		}
	}()
	if err := f.Close(); err != nil {
		return err
	}

	from, want := p.start+p.have, p.end-p.start-p.have
	headers := imageload.Header{"Cache-Control": {"no-cache"}}
	headers.Set("Range", fmt.Sprintf("bytes=%d-%d", from, p.end-1))
	if validator := meta.ifRange(); validator != "" {
		headers.Set("If-Range", validator)
	}
	parent := ctx
	// Connections share the line, so one is left only once it sends nothing. The source as a whole must send StallBytes, as over one connection (downloadFrom).
	ctx, guarded, stop := stallGuard(ctx, 1, func(loaded, _ int64) { progress(p, loaded) })
	defer stop()
	resp, _, err := doFetch(ctx, source, headers, file, want, guarded)
	if err != nil && parent.Err() == nil && errors.Is(context.Cause(ctx), errStalled) {
		err = fmt.Errorf("%w: %w", context.Cause(ctx), err)
	}
	if errors.Is(err, errTooLarge) {
		return fmt.Errorf("%w: it sent more than the range asked for", errPieces)
	}
	if resp != nil && resp.Status == 206 {
		start, end, total, ok := parseContentRange(resp.Header.Get("Content-Range"))
		if !ok || start != from || end != p.end-1 || total != size || !meta.compatibleWith(resp.Header) {
			return fmt.Errorf("%w: it answered with %q", errPieces, resp.Header.Get("Content-Range"))
		}
		n := readPartSize(file)
		if n > want {
			return fmt.Errorf("%w: it sent %d bytes of %d", errPieces, n, want)
		}
		if n > 0 {
			if kerr := held.keep(p, file, n); kerr != nil {
				return errors.Join(kerr, err)
			}
			kept = true
		}
		if err == nil && n < want {
			err = io.ErrUnexpectedEOF
		}
	}
	progress(p, 0)
	switch {
	case err != nil:
		return fmt.Errorf("updater: download: %w", err)
	case resp.Status == 200:
		return fmt.Errorf("%w: it answered with the whole file", errPieces)
	case resp.Status != 206:
		return statusError(resp.Status)
	}
	return nil
}
