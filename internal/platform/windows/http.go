//go:build windows

package windows

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/url"
	"os"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"unsafe"

	"github.com/nsgo-dev/nsgo/internal/platform/imageload"
)

var (
	winCacheDir string
	httpOnce    sync.Once
)

// enableHTTP installs WinHTTP as imageload's HTTP transport and configures its
// disk cache on first use of images, audio, canvas images, custom cursors, menu
// icons, or now-playing artwork.
func enableHTTP() {
	httpOnce.Do(func() {
		if imageload.HTTP == nil {
			imageload.HTTP = httpGet
		}
		if imageload.HTTPNoRedirect == nil {
			imageload.HTTPNoRedirect = httpGetNoRedirect
		}
		if winCacheDir != "" {
			imageload.UseDiskCache(winCacheDir)
		}
	})
}

var (
	winhttp                = syscall.NewLazyDLL("winhttp.dll")
	winHTTPOpen            = winhttp.NewProc("WinHttpOpen")
	winHTTPSetTimeouts     = winhttp.NewProc("WinHttpSetTimeouts")
	winHTTPSetOption       = winhttp.NewProc("WinHttpSetOption")
	winHTTPConnect         = winhttp.NewProc("WinHttpConnect")
	winHTTPOpenRequest     = winhttp.NewProc("WinHttpOpenRequest")
	winHTTPSendRequest     = winhttp.NewProc("WinHttpSendRequest")
	winHTTPReceiveResponse = winhttp.NewProc("WinHttpReceiveResponse")
	winHTTPQueryHeaders    = winhttp.NewProc("WinHttpQueryHeaders")
	winHTTPReadData        = winhttp.NewProc("WinHttpReadData")
	winHTTPCloseHandle     = winhttp.NewProc("WinHttpCloseHandle")
)

const (
	winHTTPAutomaticProxy      = 4          // WINHTTP_ACCESS_TYPE_AUTOMATIC_PROXY
	winHTTPOptRedirectPolicy   = 88         // WINHTTP_OPTION_REDIRECT_POLICY
	winHTTPRedirectPolicyNever = 0          // WINHTTP_OPTION_REDIRECT_POLICY_NEVER
	winHTTPOptDecompression    = 118        // WINHTTP_OPTION_DECOMPRESSION
	winHTTPOptProtocols        = 133        // WINHTTP_OPTION_ENABLE_HTTP_PROTOCOL
	winHTTPProtocolHTTP2       = 1          // WINHTTP_PROTOCOL_FLAG_HTTP2
	winHTTPFlagSecure          = 0x00800000 // WINHTTP_FLAG_SECURE
	winHTTPStatusCode          = 19         // WINHTTP_QUERY_STATUS_CODE
	winHTTPRawHeaders          = 22         // WINHTTP_QUERY_RAW_HEADERS_CRLF
	winHTTPQueryFlagNumber     = 0x20000000 // WINHTTP_QUERY_FLAG_NUMBER
	winHTTPAllHeaders          = 0xffffffff // (DWORD)-1: the headers' length up to their NUL
	errInsufficientBuffer      = syscall.Errno(122)
)

// session is the WinHTTP session of fetches into memory, with HTTP/2 where Windows has it.
var session = sync.OnceValues(func() (uintptr, error) { return openSession(winHTTPProtocolHTTP2) })

// fileSession is the session of downloads to a file. It has no HTTP/2, whose requests would share a connection: updatedownload reads a file over several where a host limits the speed of each.
var fileSession = sync.OnceValues(func() (uintptr, error) { return openSession(0) })

// openSession opens a WinHTTP session: synchronous, with the system's proxies, timeouts, gzip and protocols, the versions of HTTP it may use beside 1.1.
func openSession(protocols uint32) (uintptr, error) {
	h, _, err := winHTTPOpen.Call(uintptr(unsafe.Pointer(wide("NSGo"))), winHTTPAutomaticProxy, 0, 0, 0)
	if h == 0 {
		return 0, fmt.Errorf("windows: WinHttpOpen: %w", err)
	}
	const resolveTimeoutMS = 15_000
	connectMS := uintptr(imageload.HTTPConnectTimeout.Milliseconds())
	readMS := uintptr(imageload.HTTPReadTimeout.Milliseconds())
	winHTTPSetTimeouts.Call(h, resolveTimeoutMS, connectMS, readMS, readMS)
	all := uint32(3) // WINHTTP_DECOMPRESSION_FLAG_ALL
	winHTTPSetOption.Call(h, winHTTPOptDecompression, uintptr(unsafe.Pointer(&all)), 4)
	winHTTPSetOption.Call(h, winHTTPOptProtocols, uintptr(unsafe.Pointer(&protocols)), 4)
	return h, nil
}

// httpGet is imageload.HTTP: a synchronous request, which closing its
// handle cancels when ctx ends.
func httpGet(ctx context.Context, rawURL string, header imageload.Header, progress imageload.Progress) (*imageload.Response, error) {
	return httpGetWith(ctx, rawURL, header, progress, false)
}

// httpGetNoRedirect is imageload.HTTPNoRedirect: returns 3xx responses without
// following redirects.
func httpGetNoRedirect(ctx context.Context, rawURL string, header imageload.Header, progress imageload.Progress) (*imageload.Response, error) {
	return httpGetWith(ctx, rawURL, header, progress, true)
}

func httpGetWith(ctx context.Context, rawURL string, header imageload.Header, progress imageload.Progress, noRedirect bool) (*imageload.Response, error) {
	ctx, cancel := context.WithTimeout(ctx, imageload.HTTPResourceTimeout)
	defer cancel()
	return httpRequest(ctx, session, rawURL, header, noRedirect, func(resp *imageload.Response, body io.Reader, length int64) (err error) {
		resp.Body, err = imageload.ReadAll(body, length, progress)
		return err
	})
}

// enableHTTPToFile installs WinHTTP as imageload's transport that streams to a file, which update packages download with.
func enableHTTPToFile() {
	httpToFileOnce.Do(func() {
		if imageload.HTTPToFile == nil {
			imageload.HTTPToFile = httpGetToFile
		}
		if imageload.HTTPToFileNoRedirect == nil {
			imageload.HTTPToFileNoRedirect = httpGetToFileNoRedirect
		}
	})
}

var httpToFileOnce sync.Once

// httpGetToFile is imageload.HTTPToFile: it streams a 200 or 206 answer's body to dst, with no deadline but ctx's, as a package may be large, and returns the answer with Body empty.
func httpGetToFile(ctx context.Context, rawURL string, header imageload.Header, dst string, progress imageload.Progress) (*imageload.Response, error) {
	return httpGetToFileWith(ctx, rawURL, header, dst, progress, false)
}

// httpGetToFileNoRedirect is imageload.HTTPToFileNoRedirect: httpGetToFile, returning a 3xx answer without following it.
func httpGetToFileNoRedirect(ctx context.Context, rawURL string, header imageload.Header, dst string, progress imageload.Progress) (*imageload.Response, error) {
	return httpGetToFileWith(ctx, rawURL, header, dst, progress, true)
}

func httpGetToFileWith(ctx context.Context, rawURL string, header imageload.Header, dst string, progress imageload.Progress, noRedirect bool) (*imageload.Response, error) {
	var partial *imageload.Response
	resp, err := httpRequest(ctx, fileSession, rawURL, header, noRedirect, func(resp *imageload.Response, body io.Reader, length int64) error {
		if resp.Status != 200 && resp.Status != 206 {
			return nil
		}
		partial = resp
		f, err := os.OpenFile(dst, os.O_WRONLY|os.O_CREATE|os.O_TRUNC, 0o600)
		if err != nil {
			return err
		}
		_, err = imageload.Copy(f, body, length, progress)
		if cerr := f.Close(); err == nil {
			err = cerr
		}
		return err
	})
	if err != nil && partial != nil {
		return partial, err
	}
	return resp, err
}

// httpRequest sends a GET for rawURL in the session open returns and hands the answer's body to read, unless noRedirect leaves a 3xx answer unread. Closing the request's handle cancels it when ctx ends.
func httpRequest(ctx context.Context, open func() (uintptr, error), rawURL string, header imageload.Header, noRedirect bool, read func(resp *imageload.Response, body io.Reader, length int64) error) (*imageload.Response, error) {
	reqCtx := ctx
	u, err := url.Parse(rawURL)
	if err != nil {
		return nil, err
	}
	s, err := open()
	if err != nil {
		return nil, err
	}
	port, _ := strconv.Atoi(u.Port()) // 0: the scheme's
	conn, _, err := winHTTPConnect.Call(s, uintptr(unsafe.Pointer(wide(u.Hostname()))), uintptr(port), 0)
	if conn == 0 {
		return nil, fmt.Errorf("windows: WinHttpConnect: %w", err)
	}
	defer winHTTPCloseHandle.Call(conn)
	var flags uintptr
	if u.Scheme == "https" {
		flags = winHTTPFlagSecure
	}
	req, _, err := winHTTPOpenRequest.Call(conn, uintptr(unsafe.Pointer(wide("GET"))),
		uintptr(unsafe.Pointer(wide(u.RequestURI()))), 0, 0, 0, flags)
	if req == 0 {
		return nil, fmt.Errorf("windows: WinHttpOpenRequest: %w", err)
	}
	if noRedirect {
		never := uint32(winHTTPRedirectPolicyNever)
		winHTTPSetOption.Call(req, winHTTPOptRedirectPolicy, uintptr(unsafe.Pointer(&never)), 4)
	}
	var closeOnce sync.Once
	closeReq := func() { closeOnce.Do(func() { winHTTPCloseHandle.Call(req) }) }
	defer closeReq()
	defer context.AfterFunc(reqCtx, closeReq)()
	resp, err := receive(req, header, noRedirect, read)
	if reqCtx.Err() != nil {
		return nil, reqCtx.Err()
	}
	return resp, err
}

func receive(req uintptr, header imageload.Header, noRedirect bool, read func(resp *imageload.Response, body io.Reader, length int64) error) (*imageload.Response, error) {
	var lines strings.Builder
	for k, vs := range header {
		for _, v := range vs {
			lines.WriteString(k + ": " + v + "\r\n")
		}
	}
	var headers, headersLen uintptr
	if lines.Len() > 0 {
		headers, headersLen = uintptr(unsafe.Pointer(wide(lines.String()))), winHTTPAllHeaders
	}
	if r, _, err := winHTTPSendRequest.Call(req, headers, headersLen, 0, 0, 0, 0); r == 0 {
		return nil, fmt.Errorf("windows: WinHttpSendRequest: %w", err)
	}
	if r, _, err := winHTTPReceiveResponse.Call(req, 0); r == 0 {
		return nil, fmt.Errorf("windows: WinHttpReceiveResponse: %w", err)
	}
	var status, size uint32 = 0, 4
	if r, _, err := winHTTPQueryHeaders.Call(req, winHTTPStatusCode|winHTTPQueryFlagNumber, 0,
		uintptr(unsafe.Pointer(&status)), uintptr(unsafe.Pointer(&size)), 0); r == 0 {
		return nil, fmt.Errorf("windows: WinHttpQueryHeaders: %w", err)
	}
	resp := &imageload.Response{Status: int(status), Header: imageload.Header{}}
	raw, err := rawHeaders(req)
	if err != nil {
		return nil, err
	}
	// The first line is the status line.
	for _, line := range strings.Split(raw, "\r\n")[1:] {
		if k, v, ok := strings.Cut(line, ":"); ok {
			resp.Header.Add(k, strings.TrimSpace(v))
		}
	}
	if noRedirect && imageload.IsRedirectStatus(resp.Status) {
		return resp, nil
	}
	length, _ := strconv.ParseInt(resp.Header.Get("Content-Length"), 10, 64)
	if err := read(resp, httpBody(req), length); err != nil {
		return nil, err
	}
	return resp, nil
}

// rawHeaders returns the response's headers as WinHTTP received them,
// a line each.
func rawHeaders(req uintptr) (string, error) {
	var size uint32
	r, _, err := winHTTPQueryHeaders.Call(req, winHTTPRawHeaders, 0, 0, uintptr(unsafe.Pointer(&size)), 0)
	if r == 0 && !errors.Is(err, errInsufficientBuffer) {
		return "", fmt.Errorf("windows: WinHttpQueryHeaders: %w", err)
	}
	buf := make([]uint16, size/2+1)
	if r, _, err := winHTTPQueryHeaders.Call(req, winHTTPRawHeaders, 0,
		uintptr(unsafe.Pointer(&buf[0])), uintptr(unsafe.Pointer(&size)), 0); r == 0 {
		return "", fmt.Errorf("windows: WinHttpQueryHeaders: %w", err)
	}
	return syscall.UTF16ToString(buf[:size/2]), nil
}

// httpBody reads a request's body with WinHttpReadData.
type httpBody uintptr

func (h httpBody) Read(p []byte) (int, error) {
	if len(p) == 0 {
		return 0, nil
	}
	var n uint32
	if r, _, err := winHTTPReadData.Call(uintptr(h), uintptr(unsafe.Pointer(&p[0])), uintptr(min(len(p), 1<<30)),
		uintptr(unsafe.Pointer(&n))); r == 0 {
		return 0, fmt.Errorf("windows: WinHttpReadData: %w", err)
	}
	if n == 0 {
		return 0, io.EOF
	}
	return int(n), nil
}
