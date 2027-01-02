package android

import (
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"testing"

	"github.com/nsgo-dev/nsgo/internal/driver"
	"github.com/nsgo-dev/nsgo/internal/testhost"
)

// TestWebNodeNavigationJava runs WebNode.java on the JVM: WebNavigationCheck asserts that the app hears a page's title and its history without a load (#5743), and its new-window requests, held to the view's hosts.
func TestWebNodeNavigationJava(t *testing.T) {
	runJavaAlgorithm(t, "weberror", "WebNavigationCheck", nil, "WebNode", "WebMedia", "WebDownload", "Protocol", "NativeStateStore")
}

// TestWebOpenWindowEventNumber holds the runtime's number for a page's new-window request to the driver's, which is also its bit among a view's events.
func TestWebOpenWindowEventNumber(t *testing.T) {
	testhost.RequireSource(t)
	protocol, err := os.ReadFile(filepath.Join("java", "dev", "oneo", "nsgo", "Protocol.java"))
	if err != nil {
		t.Fatal(err)
	}
	m := regexp.MustCompile(`EVENT_WEB_OPEN_WINDOW = (\d+);`).FindSubmatch(protocol)
	if m == nil || string(m[1]) != strconv.Itoa(int(driver.EventWebOpenWindow)) {
		t.Fatalf("Protocol.java's EVENT_WEB_OPEN_WINDOW = %q, want %d", m, driver.EventWebOpenWindow)
	}
}
