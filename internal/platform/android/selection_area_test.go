package android

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/nsgo-dev/nsgo/internal/testhost"
)

// TestNsgoViewAreaAtAllowsSelectableLinkPressDown verifies that NsgoView.areaAt
// only treats EVENT_PRESS_DOWN as blocking text selection when the view is not
// a selectable TextNode, so links with press-down handlers still allow
// long-press selection.
func TestNsgoViewAreaAtAllowsSelectableLinkPressDown(t *testing.T) {
	testhost.RequireSource(t)
	src, err := os.ReadFile(filepath.Join("java", "dev", "oneo", "nsgo", "NsgoView.java"))
	if err != nil {
		t.Fatal(err)
	}
	java := string(src)
	if !strings.Contains(java, "(!textCanSelect && (n.has(Protocol.EVENT_PRESS) || n.has(Protocol.EVENT_PRESS_DOWN)))") {
		t.Error("NsgoView.areaAt must gate EVENT_PRESS_DOWN on !textCanSelect so selectable link TextNodes allow long-press selection")
	}
}
