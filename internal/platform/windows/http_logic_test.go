//go:build windows

package windows

import (
	"net"
	"net/http"
	"net/http/httptest"
	"strconv"
	"testing"
	"unsafe"

	"github.com/nsgo-dev/nsgo/internal/platform/imageload/imageloadtest"
)

func TestHTTP(t *testing.T) {
	imageloadtest.CheckHTTP(t, httpGet)
	imageloadtest.CheckHTTPNoRedirect(t, httpGetNoRedirect)
}

// TestFileDownloadsSpeakHTTP1 asks a server that offers HTTP/2, whose requests share a connection, in the session of downloads to a file: some hosts limit the speed of each connection, so updatedownload needs several.
func TestFileDownloadsSpeakHTTP1(t *testing.T) {
	protos := make(chan string, 1)
	srv := httptest.NewUnstartedServer(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) { protos <- r.Proto }))
	srv.EnableHTTP2 = true
	srv.StartTLS()
	defer srv.Close()
	host, port, err := net.SplitHostPort(srv.Listener.Addr().String())
	if err != nil {
		t.Fatal(err)
	}
	portNumber, _ := strconv.Atoi(port)
	ask := func(open func() (uintptr, error)) string {
		t.Helper()
		s, err := open()
		if err != nil {
			t.Fatal(err)
		}
		conn, _, err := winHTTPConnect.Call(s, uintptr(unsafe.Pointer(wide(host))), uintptr(portNumber), 0)
		if conn == 0 {
			t.Fatal(err)
		}
		defer winHTTPCloseHandle.Call(conn)
		req, _, err := winHTTPOpenRequest.Call(conn, uintptr(unsafe.Pointer(wide("GET"))), uintptr(unsafe.Pointer(wide("/"))), 0, 0, 0, winHTTPFlagSecure)
		if req == 0 {
			t.Fatal(err)
		}
		defer winHTTPCloseHandle.Call(req)
		const securityFlags = 31            // WINHTTP_OPTION_SECURITY_FLAGS
		ignoreCertificate := uint32(0x3300) // SECURITY_FLAG_IGNORE_ALL_CERT_ERRORS, as no one signed the server's
		if r, _, err := winHTTPSetOption.Call(req, securityFlags, uintptr(unsafe.Pointer(&ignoreCertificate)), 4); r == 0 {
			t.Fatal(err)
		}
		if r, _, err := winHTTPSendRequest.Call(req, 0, 0, 0, 0, 0, 0); r == 0 {
			t.Fatal(err)
		}
		if r, _, err := winHTTPReceiveResponse.Call(req, 0); r == 0 {
			t.Fatal(err)
		}
		return <-protos
	}
	if got := ask(fileSession); got != "HTTP/1.1" {
		t.Errorf("a download to a file spoke %s, want HTTP/1.1", got)
	}
	t.Logf("a fetch into memory spoke %s", ask(session))
}
