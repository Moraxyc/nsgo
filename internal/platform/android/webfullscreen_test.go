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

// TestWebFullScreenEventNumber holds the runtime's number for a page's full screen to the driver's, which is also its bit among a view's events.
func TestWebFullScreenEventNumber(t *testing.T) {
	testhost.RequireSource(t)
	protocol, err := os.ReadFile(filepath.Join("java", "dev", "oneo", "nsgo", "Protocol.java"))
	if err != nil {
		t.Fatal(err)
	}
	m := regexp.MustCompile(`EVENT_WEB_FULL_SCREEN = (\d+);`).FindSubmatch(protocol)
	if m == nil || string(m[1]) != strconv.Itoa(int(driver.EventWebFullScreen)) {
		t.Fatalf("Protocol.java's EVENT_WEB_FULL_SCREEN = %q, want %d", m, driver.EventWebFullScreen)
	}
}
