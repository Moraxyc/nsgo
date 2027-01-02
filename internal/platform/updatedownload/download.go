package updatedownload

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/url"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/nsgo-dev/nsgo/internal/driver"
	"github.com/nsgo-dev/nsgo/internal/logging"
	"github.com/nsgo-dev/nsgo/internal/platform/imageload"
	"github.com/nsgo-dev/nsgo/internal/updatepatch"
)

// VerifyPackage, when set by the platform backend (Linux), inspects embedded
// package metadata from the digest-verified open file descriptor before the
// staged download is committed.
var VerifyPackage func(f *os.File, update driver.Update) error

// Verified holds the cryptographic digest and byte length of a package
// verified by Download in this process.
type Verified struct {
	SHA256 string
	Size   int64
}

var (
	verifiedMu    sync.Mutex
	verifiedFiles = map[string]Verified{}
)

// LookupVerified returns the verified digest and size recorded when Download
// committed path in this process.
func LookupVerified(path string) (Verified, bool) {
	verifiedMu.Lock()
	defer verifiedMu.Unlock()
	v, ok := verifiedFiles[filepath.Clean(path)]
	return v, ok
}

// ForgetVerified removes path from the in-process verified-package registry.
func ForgetVerified(path string) {
	verifiedMu.Lock()
	defer verifiedMu.Unlock()
	delete(verifiedFiles, filepath.Clean(path))
}

func recordVerified(path string, v Verified) {
	verifiedMu.Lock()
	defer verifiedMu.Unlock()
	verifiedFiles[filepath.Clean(path)] = v
}

// partMeta is what a partial download keeps of the answer it came from: the source that served it and that source's validators, which only a request to the same source sends.
type partMeta struct {
	Source       string `json:"source,omitempty"`
	ETag         string `json:"etag,omitempty"`
	LastModified string `json:"last_modified,omitempty"`
}

func metaFromHeader(source string, h imageload.Header) partMeta {
	if h == nil {
		return partMeta{Source: source}
	}
	return partMeta{
		Source:       source,
		ETag:         strings.TrimSpace(h.Get("ETag")),
		LastModified: strings.TrimSpace(h.Get("Last-Modified")),
	}
}

func isStrongETag(tag string) bool {
	return tag != "" && !strings.HasPrefix(tag, "W/") && !strings.HasPrefix(tag, "w/")
}

// ifRange returns the RFC 9110 §13.1.5 validator to send in If-Range: a strong
// ETag when available, else Last-Modified, else "".
func (m partMeta) ifRange() string {
	if isStrongETag(m.ETag) {
		return m.ETag
	}
	return m.LastModified
}

// compatibleWith reports whether a 206 response's validators agree with the
// validators recorded for the partial file.
func (m partMeta) compatibleWith(h imageload.Header) bool {
	if h == nil {
		return true
	}
	if isStrongETag(m.ETag) {
		if got := strings.TrimSpace(h.Get("ETag")); got != "" && got != m.ETag {
			return false
		}
	}
	if m.LastModified != "" {
		if got := strings.TrimSpace(h.Get("Last-Modified")); got != "" && got != m.LastModified {
			return false
		}
	}
	return true
}

// SourceStall is how long a source may take to send StallBytes before Download leaves it for the next one, or, the last one, reconnects to the first again, so that one sending a byte now and then is left as one sending nothing is. The last source, once it has answered a Range request with the whole file, which a reconnection would start again, needs to send only a byte in each.
var SourceStall = 30 * time.Second

// StallBytes is how many bytes a source must send in each SourceStall.
const StallBytes = 64 << 10

// Quiet is how long Download goes on trying the package's sources, or a patch's, once no byte has arrived: a patch's and then the package's take less than core's own stall timeout, 10 minutes, together.
var Quiet = 4 * time.Minute

var (
	// Retries is how many more rounds over the sources Download makes after one that failed transiently, as a reset connection, a stall or an answer of 408, 425, 429 or 5xx does; a round that adds to the partial download starts the count again.
	Retries = 4
	// RetryWait is the wait before the first retry, doubled before each next.
	RetryWait = 2 * time.Second
)

// PatchBase, set by the platform backend, is the file of the installed copy when it is an earlier version's package, which update's patches may make the new package from: the running AppImage, the portable executable or Android's installed APK; "" for none.
var PatchBase func(update driver.Update) string

// errTooLarge is the cause a fetch ends with once a source sends more bytes than the manifest says the package has.
var errTooLarge = errors.New("updater: the source sent more bytes than the package has")

// errStalled is what a source that sent less than it must in a SourceStall (StallBytes, or a byte) fails with.
var errStalled = errors.New("updater: the source stalled")

// statusError is an answer other than the one asked for.
type statusError int

func (s statusError) Error() string { return fmt.Sprintf("updater: download answered %d", int(s)) }

// permanentError is a failure retrying cannot mend: bytes that are not the package, or a redirect the updater refuses.
type permanentError struct{ error }

func (e permanentError) Unwrap() error { return e.error }

// transient reports whether retrying may mend err.
func transient(err error) bool {
	if _, ok := errors.AsType[permanentError](err); ok || errors.Is(err, errTooLarge) {
		return false
	}
	if s, ok := errors.AsType[statusError](err); ok {
		return s == 408 || s == 425 || s == 429 || s >= 500
	}
	return true
}

// Download streams an update package over HTTPS (rejecting HTTPS-to-HTTP redirects) to a partial file in dir from each of its sources in turn (update.Sources, else update.Download), until one serves it. A source that fails, answers with an error or stalls for SourceStall leaves what it sent for the next to resume with HTTP Range, and a source resumes its own bytes with If-Range too; a large file is read over several connections from a source that answers ranges (Connections). The final SHA-256 decides, so a mismatch discards the file and starts again from the same source. A round over the sources that failed transiently is retried Retries times, waiting RetryWait and twice as long each time, resuming what the partial file holds, until Quiet passes without a byte. When the installed copy is an earlier version's package (PatchBase) that one of update.Patches makes the new one from, it downloads that patch instead and applies it, falling back to the whole package on any failure. It verifies size, SHA-256 and any platform package metadata directly from the staged file before atomically renaming it to an unpredictable filename in dir. Unverified, rejected, or empty files are removed; non-empty partial files from interrupted transfers are retained in caller-supplied directories so retries resume instead of starting from zero.
func Download(ctx context.Context, update driver.Update, dir string, progress func(driver.UpdateDownloadProgress)) (string, error) {
	return download(ctx, update, dir, progress, true)
}

// DownloadUnregistered checks the signed length and digest of a file that is no update of the running app, such as a standalone executable or another app's installer. It neither reads its package metadata nor registers it for installation.
func DownloadUnregistered(ctx context.Context, update driver.Update, dir string, progress func(driver.UpdateDownloadProgress)) (string, error) {
	return download(ctx, update, dir, progress, false)
}

func download(ctx context.Context, update driver.Update, dir string, progress func(driver.UpdateDownloadProgress), installer bool) (string, error) {
	if update.Version == "" || update.Download == "" {
		return "", errors.New("updater: update has no downloadable package")
	}
	if update.Size <= 0 {
		return "", errors.New("updater: update package has no size")
	}
	if _, err := normalizeSHA256(update.SHA256); err != nil {
		return "", err
	}
	urls, err := sourceURLs(update.Sources, update.Download)
	if err != nil {
		return "", err
	}
	if driver.UpdateHTTP() == nil && imageload.HTTPToFileNoRedirect == nil && imageload.HTTPToFile == nil && imageload.HTTPNoRedirect == nil && imageload.HTTP == nil {
		return "", errors.New("updater: no platform HTTP client")
	}
	dir, createdTempDir, err := prepareStagingDir(dir)
	if err != nil {
		return "", err
	}
	committed := false
	defer func() {
		if !committed && createdTempDir {
			_ = os.RemoveAll(dir)
		}
	}()

	partBase, partName, metaName := partPaths(dir, update)
	unlock, err := lockPart(partName)
	if err != nil {
		return "", err
	}
	defer unlock()
	keep := []string{partBase}
	patch, basePath := choosePatch(update)
	var patchUpdate driver.Update
	if patch != nil {
		patchUpdate = driver.Update{Version: update.Version, Download: patch.URL, Sources: patch.Sources, SHA256: patch.SHA256, Size: patch.Size}
		pb, _, _ := partPaths(dir, patchUpdate)
		keep = append(keep, pb)
	}
	if installer {
		pruneOtherParts(dir, keep...)
	}

	report := func(loaded, total int64) {
		if total <= 0 {
			total = update.Size
		}
		if progress != nil {
			progress(driver.UpdateDownloadProgress{Loaded: loaded, Total: total})
		}
	}

	// A partial package left by an earlier download, which fell back to it or had no patch, is resumed rather than patched.
	if patch != nil && readPartSize(partName) == 0 {
		dst, err := downloadPatched(ctx, update, patchUpdate, basePath, dir, urls[0].Path, report)
		if err == nil {
			committed = true
			return dst, nil
		}
		if ctx.Err() != nil {
			return "", err
		}
		logging.Warnf("nsgo: updates: the patch from the installed copy failed, downloading the whole package: %v", err)
	}

	verified, err := fetch(ctx, update, urls, dir, partName, metaName, installer, report)
	if err != nil {
		if createdTempDir || readPartSize(partName) == 0 {
			removePart(partName, metaName)
		}
		return "", err
	}
	dst, err := commitVerified(dir, urls[0].Path, partName, metaName, verified, installer)
	if err != nil {
		removePart(partName, metaName)
		return "", err
	}
	committed = true
	return dst, nil
}

// sourceURLs parses sources, else download alone, as https URLs.
func sourceURLs(sources []string, download string) ([]*url.URL, error) {
	if len(sources) == 0 {
		sources = []string{download}
	}
	urls := make([]*url.URL, 0, len(sources))
	for _, source := range sources {
		u, err := imageload.ParseHTTPSURL(source, false)
		if err != nil {
			return nil, fmt.Errorf("updater: %w", err)
		}
		urls = append(urls, u)
	}
	return urls, nil
}

// fetch reads update's file to partName from urls, resuming what it holds, and verifies it, as a package when pkg says so (VerifyPackage): a round over the sources that failed transiently is retried as Retries and RetryWait say.
func fetch(ctx context.Context, update driver.Update, urls []*url.URL, dir, partName, metaName string, pkg bool, report imageload.Progress) (Verified, error) {
	existing := readPartSize(partName)
	if existing > update.Size {
		removePart(partName, metaName)
		existing = 0
	}
	if existing == update.Size {
		if verified, err := verifyFile(partName, update, pkg); err == nil {
			report(existing, existing)
			return verified, nil
		}
		removePart(partName, metaName)
		existing = 0
	}
	// lastByte is when a byte last arrived, which Quiet counts from.
	var mu sync.Mutex
	lastByte, lastLoaded := time.Now(), int64(-1)
	heard := func(loaded, total int64) {
		mu.Lock()
		if loaded != lastLoaded {
			lastByte, lastLoaded = time.Now(), loaded
		}
		mu.Unlock()
		report(loaded, total)
	}
	quiet := func() time.Duration {
		mu.Lock()
		defer mu.Unlock()
		return time.Since(lastByte)
	}
	states := make([]sourceState, len(urls))
	held := &pieces{dir: dir}
	defer held.drop()
	best, left, wait := existing, Retries, RetryWait
	for {
		var errs []error
		retry := false
		for i, source := range urls {
			if len(errs) > 0 && quiet() >= Quiet {
				break
			}
			minBytes := int64(StallBytes)
			if i == len(urls)-1 && states[i].wholeOnly {
				minBytes = 1
			}
			verified, err := downloadFrom(ctx, source, partName, metaName, update, pkg, minBytes, &states[i], held, heard)
			if err == nil {
				return verified, nil
			}
			errs = append(errs, err)
			if ctx.Err() != nil {
				return Verified{}, errors.Join(errs...)
			}
			retry = retry || transient(err)
		}
		// A round that added to the partial download made progress, so the retries start again; one whose bytes a source sent again from the start did not.
		if n := readPartSize(partName) + held.size(); n > best {
			best, left, wait = n, Retries, RetryWait
		}
		if !retry || left <= 0 || quiet()+wait >= Quiet {
			if gone(errs, len(urls)) {
				errs = append([]error{driver.ErrUpdateGone}, errs...)
			}
			return Verified{}, errors.Join(errs...)
		}
		left--
		timer := time.NewTimer(wait)
		select {
		case <-ctx.Done():
			timer.Stop()
			return Verified{}, errors.Join(append(errs, context.Cause(ctx))...)
		case <-timer.C:
		}
		wait *= 2
	}
}

// gone reports whether errs are an answer of 404 or 410 from each of n sources.
func gone(errs []error, n int) bool {
	if len(errs) != n {
		return false
	}
	for _, err := range errs {
		if s, ok := errors.AsType[statusError](err); !ok || s != 404 && s != 410 {
			return false
		}
	}
	return true
}

// choosePatch is the patch of update that makes its package from the installed copy, which PatchBase names, and the copy's path: the one whose base has the copy's size and SHA-256; nil for none.
func choosePatch(update driver.Update) (*driver.UpdatePatch, string) {
	if len(update.Patches) == 0 || PatchBase == nil {
		return nil, ""
	}
	path := PatchBase(update)
	if path == "" {
		return nil, ""
	}
	info, err := os.Stat(path)
	if err != nil || !info.Mode().IsRegular() {
		return nil, ""
	}
	var sum string
	for i, p := range update.Patches {
		if p.BaseSize != info.Size() {
			continue
		}
		if sum == "" {
			if sum, err = fileSHA256(path); err != nil {
				return nil, ""
			}
		}
		if want, err := normalizeSHA256(p.BaseSHA256); err == nil && want == sum {
			return &update.Patches[i], path
		}
	}
	return nil, ""
}

func fileSHA256(path string) (string, error) {
	f, err := os.Open(path)
	if err != nil {
		return "", err
	}
	defer f.Close()
	h := sha256.New()
	if _, err := io.Copy(h, f); err != nil {
		return "", err
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}

// downloadPatched downloads patch, which makes update's package from the file at basePath, reporting the patch's bytes, applies it, and commits the result as Download does once it verifies as the package.
func downloadPatched(ctx context.Context, update, patch driver.Update, basePath, dir, urlPath string, report imageload.Progress) (string, error) {
	if _, err := normalizeSHA256(patch.SHA256); err != nil || patch.Size <= 0 {
		return "", errors.New("updater: the patch has no size or SHA-256")
	}
	urls, err := sourceURLs(patch.Sources, patch.Download)
	if err != nil {
		return "", err
	}
	_, partName, metaName := partPaths(dir, patch)
	patchReport := func(loaded, total int64) {
		if total <= 0 {
			total = patch.Size
		}
		report(loaded, total)
	}
	if _, err := fetch(ctx, patch, urls, dir, partName, metaName, false, patchReport); err != nil {
		return "", err
	}
	defer removePart(partName, metaName)
	base, err := os.Open(basePath)
	if err != nil {
		return "", err
	}
	defer base.Close()
	info, err := base.Stat()
	if err != nil {
		return "", err
	}
	patchFile, err := os.Open(partName)
	if err != nil {
		return "", err
	}
	defer patchFile.Close()
	out, err := os.CreateTemp(dir, ".nsgo-update-patched-*.tmp")
	if err != nil {
		return "", err
	}
	outName := out.Name()
	_, err = updatepatch.Apply(base, info.Size(), patchFile, out)
	if cerr := out.Close(); err == nil {
		err = cerr
	}
	if err != nil {
		_ = os.Remove(outName)
		return "", fmt.Errorf("updater: apply the patch: %w", err)
	}
	// The installed copy is checked by what the patch makes of it: the package's size, SHA-256 and metadata.
	verified, err := verifyFile(outName, update, true)
	if err != nil {
		_ = os.Remove(outName)
		return "", err
	}
	dst, err := commitVerified(dir, urlPath, outName, "", verified, true)
	if err != nil {
		_ = os.Remove(outName)
		return "", err
	}
	return dst, nil
}

// downloadFrom reads the rest of the file at partName from source and verifies it, as a package when pkg says so, noting in st what it learns of source, and keeping in held what several connections read beyond the partial file. A source that sends less than minBytes in a SourceStall is left with errStalled, and one that sends more bytes than the file has is left at once, its bytes removed. Bytes that fail verification are removed; when they were resumed, source is asked once more for the whole file.
func downloadFrom(ctx context.Context, source *url.URL, partName, metaName string, update driver.Update, pkg bool, minBytes int64, st *sourceState, held *pieces, report imageload.Progress) (Verified, error) {
	parent := ctx
	ctx, report, stop := stallGuard(ctx, minBytes, report)
	defer stop()
	stalled := func(err error) error {
		if parent.Err() == nil && errors.Is(context.Cause(ctx), errStalled) {
			return fmt.Errorf("%w: %w", context.Cause(ctx), err)
		}
		return err
	}
	existing := readPartSize(partName)
	if existing >= update.Size {
		removePart(partName, metaName)
		existing = 0
	}
	resumed, err := fetchToFile(ctx, source, partName, metaName, update.Size, st, held, report)
	if errors.Is(err, errTooLarge) {
		removePart(partName, metaName)
	}
	if err != nil {
		return Verified{}, stalled(err)
	}
	verified, err := verifyFile(partName, update, pkg)
	if err == nil {
		return verified, nil
	}
	removePart(partName, metaName)
	if !resumed {
		return Verified{}, permanentError{err}
	}
	// Resumed bytes failed verification, as bytes another source or another version of the file sent would: read the whole file again.
	if _, err := fetchFullToFile(ctx, source, partName, metaName, update.Size, report); err != nil {
		return Verified{}, stalled(err)
	}
	verified, err = verifyFile(partName, update, pkg)
	if err != nil {
		removePart(partName, metaName)
		return Verified{}, permanentError{err}
	}
	return verified, nil
}

// stallGuard cancels ctx's child with errStalled once report has not counted minBytes more in a SourceStall.
func stallGuard(ctx context.Context, minBytes int64, report imageload.Progress) (context.Context, imageload.Progress, func()) {
	ctx, cancel := context.WithCancelCause(ctx)
	stalled := fmt.Errorf("%w: it sent less than %d bytes in %v", errStalled, minBytes, SourceStall)
	timer := time.AfterFunc(SourceStall, func() { cancel(stalled) })
	var mu sync.Mutex
	mark := int64(0)
	guarded := func(loaded, total int64) {
		mu.Lock()
		// A count that falls back is a new answer, which counts from its own start.
		if loaded < mark || loaded-mark >= minBytes {
			mark = loaded
			timer.Reset(SourceStall)
		}
		mu.Unlock()
		if report != nil {
			report(loaded, total)
		}
	}
	return ctx, guarded, func() { timer.Stop(); cancel(nil) }
}

func commitVerified(dir, urlPath, partName, metaName string, verified Verified, installer bool) (string, error) {
	dst, err := unpredictableStagedPath(dir, urlPath)
	if err != nil {
		return "", err
	}
	if err := os.Rename(partName, dst); err != nil {
		return "", fmt.Errorf("updater: commit download: %w", err)
	}
	_ = os.Remove(metaName)
	if installer {
		recordVerified(dst, verified)
	}
	return dst, nil
}

// partPaths names the partial download of update after its origin URL, version and digest, which every source it is read from shares.
func partPaths(dir string, update driver.Update) (base, partPath, metaPath string) {
	h := sha256.New()
	_, _ = io.WriteString(h, update.Download)
	_, _ = h.Write([]byte{0})
	_, _ = io.WriteString(h, update.Version)
	_, _ = h.Write([]byte{0})
	_, _ = io.WriteString(h, strings.ToLower(strings.TrimSpace(update.SHA256)))
	base = ".nsgo-update-" + hex.EncodeToString(h.Sum(nil)[:16])
	return base, filepath.Join(dir, base+".part"), filepath.Join(dir, base+".meta")
}

func pruneOtherParts(dir string, keepBases ...string) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return
	}
	active := map[string]bool{}
	for _, e := range entries {
		name := e.Name()
		if !strings.HasPrefix(name, ".nsgo-update-") {
			continue
		}
		if base, ok := strings.CutSuffix(name, ".part.lock"); ok {
			if slices.Contains(keepBases, base) {
				continue
			}
			if !tryRemoveStaleLock(filepath.Join(dir, name)) {
				active[base] = true
			}
		}
	}
	for _, e := range entries {
		name := e.Name()
		if !strings.HasPrefix(name, ".nsgo-update-") {
			continue
		}
		if base, ok := strings.CutSuffix(name, ".part.lock"); ok {
			_ = base
			continue
		}
		if base, ok := strings.CutSuffix(name, ".part"); ok && (slices.Contains(keepBases, base) || active[base]) {
			continue
		}
		if base, ok := strings.CutSuffix(name, ".meta"); ok && (slices.Contains(keepBases, base) || active[base]) {
			continue
		}
		if strings.HasSuffix(name, ".part") || strings.HasSuffix(name, ".meta") || strings.HasSuffix(name, ".tmp") {
			_ = os.Remove(filepath.Join(dir, name))
		}
	}
}

func readPartSize(partName string) int64 {
	info, err := os.Lstat(partName)
	if err != nil {
		return 0
	}
	if info.Mode()&os.ModeSymlink != 0 || !info.Mode().IsRegular() {
		_ = os.Remove(partName)
		return 0
	}
	return info.Size()
}

func removePart(partName, metaName string) {
	_ = os.Remove(partName)
	_ = os.Remove(metaName)
}

func readPartMeta(metaName string) partMeta {
	info, err := os.Lstat(metaName)
	if err != nil || info.Mode()&os.ModeSymlink != 0 || !info.Mode().IsRegular() {
		return partMeta{}
	}
	data, err := os.ReadFile(metaName)
	if err != nil {
		return partMeta{}
	}
	var m partMeta
	if err := json.Unmarshal(data, &m); err != nil {
		return partMeta{}
	}
	return m
}

func writePartMeta(metaName string, m partMeta) {
	if m.Source == "" && m.ETag == "" && m.LastModified == "" {
		return
	}
	data, err := json.Marshal(m)
	if err != nil {
		return
	}
	_ = os.WriteFile(metaName, data, 0o600)
}

// doFetch reads startURL, following https redirects, to dst when the transport streams to a file, failing with errTooLarge once an answer carries more than limit bytes.
func doFetch(ctx context.Context, startURL *url.URL, headers imageload.Header, dst string, limit int64, report imageload.Progress) (resp *imageload.Response, wroteToFile bool, err error) {
	ctx, cancel := context.WithCancelCause(ctx)
	defer cancel(nil)
	capped := func(loaded, total int64) {
		if limit > 0 && loaded > limit {
			cancel(errTooLarge)
			return
		}
		if report != nil {
			report(loaded, total)
		}
	}
	defer func() {
		if context.Cause(ctx) == errTooLarge || err == nil && resp != nil && !wroteToFile && limit > 0 && int64(len(resp.Body)) > limit {
			err = errTooLarge
		}
	}()
	var lastResp *imageload.Response
	transportFailed := false
	resp, _, err = imageload.FollowHTTPSRedirects(ctx, startURL, func(ctx context.Context, cur *url.URL) (*imageload.Response, error) {
		wroteToFile = false
		lastResp = nil
		var r *imageload.Response
		var e error
		switch {
		case driver.UpdateHTTP() != nil:
			wroteToFile = true
			r, e = getToFile(ctx, driver.UpdateHTTP(), cur.String(), headers, dst, capped)
		case imageload.HTTPToFileNoRedirect != nil:
			wroteToFile = true
			r, e = imageload.HTTPToFileNoRedirect(ctx, cur.String(), headers, dst, capped)
		case imageload.HTTPToFile != nil:
			wroteToFile = true
			r, e = imageload.HTTPToFile(ctx, cur.String(), headers, dst, capped)
		case imageload.HTTPNoRedirect != nil:
			r, e = imageload.HTTPNoRedirect(ctx, cur.String(), headers, capped)
		default:
			r, e = imageload.HTTP(ctx, cur.String(), headers, capped)
		}
		if r != nil {
			lastResp = r
		}
		transportFailed = e != nil
		return r, e
	})
	if err != nil {
		if !transportFailed && ctx.Err() == nil {
			// The transport answered, and the updater refused where it led, as a redirect to http.
			err = permanentError{err}
		}
		return lastResp, wroteToFile, err
	}
	return resp, wroteToFile, nil
}

// fetchToFile reads the rest of a file of size bytes from startURL to partName, and reports whether it asked for a range, whose bytes the caller checks together with those already there. A large rest is read over several connections once the source answered a range of a few bytes with just those (fetchPieces). A source that answers it with the whole file has sent the download already, and one whose pieces do not agree sends it again over one connection.
func fetchToFile(ctx context.Context, startURL *url.URL, partName, metaName string, size int64, st *sourceState, held *pieces, report imageload.Progress) (bool, error) {
	existing := readPartSize(partName)
	if st.segmented(size - existing) {
		ranged, err := fetchRange(ctx, startURL, partName, metaName, existing, held.probeEnd(existing), size, st, held, report)
		if err != nil || !ranged {
			return ranged, err
		}
		if existing = readPartSize(partName); !st.single {
			err := fetchPieces(ctx, startURL, partName, held, st, readPartMeta(metaName), size, report)
			if !errors.Is(err, errPieces) {
				return true, err
			}
			logging.Warnf("nsgo: updates: downloading over one connection: %v", err)
			st.single = true
			held.drop()
			removePart(partName, metaName)
			existing = 0
		}
	}
	held.drop()
	if existing <= 0 {
		return fetchFullToFile(ctx, startURL, partName, metaName, size, report)
	}
	return fetchRange(ctx, startURL, partName, metaName, existing, 0, size, st, held, report)
}

// fetchRange appends the file's bytes from existing to end, exclusive, or to its end for 0, to partName, falling back to the whole file when the answer is not that range. It reports whether it was.
func fetchRange(ctx context.Context, startURL *url.URL, partName, metaName string, existing, end, expectedTotal int64, st *sourceState, held *pieces, report imageload.Progress) (bool, error) {
	source := startURL.String()
	meta := readPartMeta(metaName)
	if meta.Source != source {
		// Another source's validators say nothing of this one's file: the final SHA-256 decides instead.
		meta = partMeta{}
	}
	headers := imageload.Header{"Cache-Control": {"no-cache"}}
	if end > 0 {
		headers.Set("Range", fmt.Sprintf("bytes=%d-%d", existing, end-1))
	} else {
		headers.Set("Range", fmt.Sprintf("bytes=%d-", existing))
	}
	if validator := meta.ifRange(); validator != "" {
		headers.Set("If-Range", validator)
	}

	chunk, err := os.CreateTemp(held.dir, ".nsgo-update-chunk-*.tmp")
	if err != nil {
		return false, fmt.Errorf("updater: create resume file: %w", err)
	}
	chunkName := chunk.Name()
	if err := chunk.Close(); err != nil {
		_ = os.Remove(chunkName)
		return false, err
	}
	defer os.Remove(chunkName)

	// What the pieces hold counts until an answer with the whole file replaces them.
	ahead := held.size()
	resumeReport := func(loaded, total int64) {
		if report == nil {
			return
		}
		if expectedTotal > 0 {
			if total > 0 && total == expectedTotal {
				report(loaded, expectedTotal)
				return
			}
			report(min(existing+loaded+ahead, expectedTotal), expectedTotal)
			return
		}
		if total > 0 {
			report(existing+loaded, existing+total)
			return
		}
		report(existing+loaded, 0)
	}

	// A source that ignores Range answers with the whole package, so an answer may carry as many bytes as the package has, but no more.
	resp, wroteToFile, err := doFetch(ctx, startURL, headers, chunkName, expectedTotal, resumeReport)
	if resp != nil && resp.Status == 200 {
		st.wholeOnly = true
	}
	if err != nil {
		if errors.Is(err, errTooLarge) {
			return false, fmt.Errorf("updater: download: %w", err)
		}
		if wroteToFile && resp != nil {
			switch resp.Status {
			case 206:
				start, end, total, ok := parseContentRange(resp.Header.Get("Content-Range"))
				if ok && start == existing && (expectedTotal <= 0 || total <= 0 || total == expectedTotal) && meta.compatibleWith(resp.Header) {
					if n := readPartSize(chunkName); n > 0 && n <= end-start+1 {
						if appendErr := appendFile(partName, chunkName); appendErr == nil {
							writePartMeta(metaName, metaFromHeader(source, resp.Header))
						}
					}
				}
			case 200:
				if readPartSize(chunkName) > 0 {
					if renameErr := os.Rename(chunkName, partName); renameErr == nil {
						writePartMeta(metaName, metaFromHeader(source, resp.Header))
					}
				}
			}
		}
		return false, fmt.Errorf("updater: download: %w", err)
	}

	switch resp.Status {
	case 206:
		start, end, total, ok := parseContentRange(resp.Header.Get("Content-Range"))
		if !ok || start != existing || (expectedTotal > 0 && total > 0 && total != expectedTotal) || !meta.compatibleWith(resp.Header) {
			removePart(partName, metaName)
			return fetchFullToFile(ctx, startURL, partName, metaName, expectedTotal, report)
		}
		wantChunk := end - start + 1
		if wroteToFile {
			if readPartSize(chunkName) != wantChunk {
				removePart(partName, metaName)
				return fetchFullToFile(ctx, startURL, partName, metaName, expectedTotal, report)
			}
			if err := appendFile(partName, chunkName); err != nil {
				return false, fmt.Errorf("updater: append download: %w", err)
			}
		} else {
			if int64(len(resp.Body)) != wantChunk {
				removePart(partName, metaName)
				return fetchFullToFile(ctx, startURL, partName, metaName, expectedTotal, report)
			}
			if err := appendBytes(partName, resp.Body); err != nil {
				return false, fmt.Errorf("updater: append download: %w", err)
			}
		}
		writePartMeta(metaName, metaFromHeader(source, resp.Header))
		if total <= 0 {
			st.single = true
		}
		if report != nil {
			finalTotal := total
			if finalTotal <= 0 {
				finalTotal = expectedTotal
			}
			report(existing+wantChunk+ahead, finalTotal)
		}
		return true, nil

	case 200:
		if wroteToFile {
			if err := os.Rename(chunkName, partName); err != nil {
				return false, fmt.Errorf("updater: stage download: %w", err)
			}
		} else {
			if err := os.WriteFile(partName, resp.Body, 0o600); err != nil {
				return false, fmt.Errorf("updater: stage download: %w", err)
			}
		}
		writePartMeta(metaName, metaFromHeader(source, resp.Header))
		return false, nil

	case 416:
		removePart(partName, metaName)
		return fetchFullToFile(ctx, startURL, partName, metaName, expectedTotal, report)

	default:
		if resp.Status == 404 || resp.Status == 410 {
			removePart(partName, metaName)
		}
		if existing == 0 && resp.Status != 404 && resp.Status != 410 && !transient(statusError(resp.Status)) {
			// It may refuse only ranges.
			st.single = true
			return fetchFullToFile(ctx, startURL, partName, metaName, expectedTotal, report)
		}
		return false, statusError(resp.Status)
	}
}

// fetchFullToFile reads the whole package, of size bytes, from startURL to partName, keeping what a failed transfer sent for the next source to resume, unless it was more than size.
func fetchFullToFile(ctx context.Context, startURL *url.URL, partName, metaName string, size int64, report imageload.Progress) (bool, error) {
	source := startURL.String()
	headers := imageload.Header{"Cache-Control": {"no-cache"}}
	resp, wroteToFile, err := doFetch(ctx, startURL, headers, partName, size, report)
	if err != nil {
		if errors.Is(err, errTooLarge) {
			removePart(partName, metaName)
		} else if readPartSize(partName) > 0 {
			if resp != nil {
				writePartMeta(metaName, metaFromHeader(source, resp.Header))
			}
		} else {
			removePart(partName, metaName)
		}
		return false, fmt.Errorf("updater: download: %w", err)
	}
	if resp.Status != 200 {
		removePart(partName, metaName)
		return false, statusError(resp.Status)
	}
	if !wroteToFile {
		if err := os.WriteFile(partName, resp.Body, 0o600); err != nil {
			removePart(partName, metaName)
			return false, fmt.Errorf("updater: stage download: %w", err)
		}
	}
	writePartMeta(metaName, metaFromHeader(source, resp.Header))
	return false, nil
}

// parseContentRange parses RFC 9110 §14.4 byte Content-Range headers such as
// "bytes 100-199/200" or "bytes 100-199/*".
func parseContentRange(header string) (start, end, total int64, ok bool) {
	rest, found := strings.CutPrefix(strings.TrimSpace(header), "bytes ")
	if !found {
		return 0, 0, 0, false
	}
	rangePart, totalPart, found := strings.Cut(strings.TrimSpace(rest), "/")
	if !found {
		return 0, 0, 0, false
	}
	startStr, endStr, found := strings.Cut(rangePart, "-")
	if !found {
		return 0, 0, 0, false
	}
	start, err := strconv.ParseInt(startStr, 10, 64)
	if err != nil || start < 0 {
		return 0, 0, 0, false
	}
	end, err = strconv.ParseInt(endStr, 10, 64)
	if err != nil || end < start {
		return 0, 0, 0, false
	}
	if totalPart == "*" {
		return start, end, -1, true
	}
	total, err = strconv.ParseInt(totalPart, 10, 64)
	if err != nil || total <= end {
		return 0, 0, 0, false
	}
	return start, end, total, true
}

// openPart opens the partial file at path to append to it, making it when there is none.
func openPart(path string) (*os.File, error) {
	info, err := os.Lstat(path)
	if errors.Is(err, os.ErrNotExist) {
		return os.OpenFile(path, os.O_WRONLY|os.O_APPEND|os.O_CREATE|os.O_EXCL, 0o600)
	}
	if err != nil {
		return nil, err
	}
	if info.Mode()&os.ModeSymlink != 0 || !info.Mode().IsRegular() {
		return nil, errors.New("updater: partial download is not a regular file")
	}
	return os.OpenFile(path, os.O_WRONLY|os.O_APPEND, 0o600)
}

func appendFile(dstPath, srcPath string) error {
	src, err := os.Open(srcPath)
	if err != nil {
		return err
	}
	defer src.Close()
	dst, err := openPart(dstPath)
	if err != nil {
		return err
	}
	_, copyErr := io.Copy(dst, src)
	closeErr := dst.Close()
	if copyErr != nil {
		return copyErr
	}
	return closeErr
}

func appendBytes(dstPath string, data []byte) error {
	dst, err := openPart(dstPath)
	if err != nil {
		return err
	}
	_, writeErr := dst.Write(data)
	closeErr := dst.Close()
	if writeErr != nil {
		return writeErr
	}
	return closeErr
}

// packageSuffix is the suffix of the package at urlPath that its installer tells its kind by, which the staged file keeps: Linux's packages, Android's APK, macOS's disk image or zip and Windows' setup.
func packageSuffix(urlPath string) string {
	base := path.Base(urlPath)
	for _, suffix := range []string{".pkg.tar.zst", ".pkg.tar.gz", ".deb", ".AppImage", ".apk", ".dmg", ".zip"} {
		if strings.HasSuffix(base, suffix) {
			return suffix
		}
	}
	// Windows runs a setup only by a name with its extension.
	if strings.HasSuffix(strings.ToLower(base), ".exe") {
		return ".exe"
	}
	return ""
}

func unpredictableStagedPath(dir, urlPath string) (string, error) {
	var rnd [16]byte
	if _, err := rand.Read(rnd[:]); err != nil {
		return "", fmt.Errorf("updater: generate staging filename: %w", err)
	}
	name := "nsgo-update-" + hex.EncodeToString(rnd[:]) + packageSuffix(urlPath)
	return filepath.Join(dir, name), nil
}

// normalizeSHA256 is digest in lowercase hex, or an error when it is no SHA-256.
func normalizeSHA256(digest string) (string, error) {
	digest = strings.ToLower(strings.TrimSpace(digest))
	if _, err := hex.DecodeString(digest); err != nil || len(digest) != sha256.Size*2 {
		return "", errors.New("updater: update package has no valid SHA-256 digest")
	}
	return digest, nil
}

// verifyFile checks the file at path against the size and SHA-256 the verified release manifest lists for update, then, for a package (pkg), the platform's package metadata (VerifyPackage).
func verifyFile(path string, update driver.Update, pkg bool) (Verified, error) {
	want, err := normalizeSHA256(update.SHA256)
	if err != nil {
		return Verified{}, err
	}
	f, err := os.Open(path)
	if err != nil {
		return Verified{}, fmt.Errorf("updater: open staged download: %w", err)
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil {
		return Verified{}, fmt.Errorf("updater: stat staged download: %w", err)
	}
	if !info.Mode().IsRegular() {
		return Verified{}, errors.New("updater: staged download is not a regular file")
	}
	size := info.Size()
	if size != update.Size {
		return Verified{}, fmt.Errorf("updater: download size %d, want %d", size, update.Size)
	}
	h := sha256.New()
	if _, err := io.Copy(h, f); err != nil {
		return Verified{}, fmt.Errorf("updater: hash download: %w", err)
	}
	got := hex.EncodeToString(h.Sum(nil))
	if subtle.ConstantTimeCompare([]byte(got), []byte(want)) != 1 {
		return Verified{}, fmt.Errorf("updater: SHA-256 mismatch: got %s, want %s", got, want)
	}
	if pkg && VerifyPackage != nil {
		if _, err := f.Seek(0, io.SeekStart); err != nil {
			return Verified{}, fmt.Errorf("updater: rewind verified download: %w", err)
		}
		if err := VerifyPackage(f, update); err != nil {
			return Verified{}, err
		}
	}
	return Verified{SHA256: got, Size: size}, nil
}
