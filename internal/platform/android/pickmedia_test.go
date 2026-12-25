package android

import (
	"os"
	"strings"
	"testing"

	"github.com/nsgo-dev/nsgo/internal/testhost"
)

// TestPickFilesMediaMatchesJava keeps the bit that asks for the Photo Picker
// the same in Go and Java, clear of any limit a pick has.
func TestPickFilesMediaMatchesJava(t *testing.T) {
	testhost.RequireSource(t)
	protocol, err := os.ReadFile("java/dev/oneo/nsgo/Protocol.java")
	if err != nil {
		t.Fatal(err)
	}
	if pickFilesMedia != 1<<30 || !strings.Contains(string(protocol), "static final int PICK_FILES_MEDIA = 1 << 30;") {
		t.Fatal("Protocol.java does not define PICK_FILES_MEDIA = 1 << 30 as protocol.go does")
	}
	view, err := os.ReadFile("java/dev/oneo/nsgo/NsgoView.java")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(view), "flags & ~Protocol.PICK_FILES_MEDIA") {
		t.Fatal("NsgoView.java does not take PICK_FILES_MEDIA out of the limit")
	}
}
