//go:build ios && !tvos && nsgotest

package ios

import (
	"testing"
	"time"

	"github.com/ebitengine/purego/objc"

	"github.com/nsgo-dev/nsgo/internal/platform/apple"
)

// TestNativeSensitiveClipboard writes a sensitive, expiring text through setItems:options: and clears it on expiry only while the pasteboard still holds it.
func TestNativeSensitiveClipboard(t *testing.T) {
	if OnTVForTest() {
		t.Skip("tvOS has no UIPasteboard")
	}
	onMainSync(func() {
		pb := objc.ID(apple.Class("UIPasteboard")).Send(sel("pasteboardWithUniqueName"))
		if pb == 0 {
			t.Error("cannot create a named pasteboard")
			return
		}
		defer objc.ID(apple.Class("UIPasteboard")).Send(sel("removePasteboardWithName:"), pb.Send(sel("name")))
		text := func() string { return apple.GoString(pb.Send(sel("string"))) }

		var w pasteboardWrite
		w.setClipboard(pb, "s3cret", "", true, time.Hour)
		if got := text(); got != "s3cret" {
			t.Errorf("text = %q", got)
		}
		w.clearClipboard(pb, "s3cret")
		if got := text(); got != "" {
			t.Errorf("the expired secret stayed as %q", got)
		}

		w.setClipboard(pb, "s3cret", "", true, 0)
		pb.Send(sel("setString:"), apple.NSString("the user's copy"))
		w.clearClipboard(pb, "s3cret")
		if got := text(); got != "the user's copy" {
			t.Errorf("the expiry cleared a later copy: %q", got)
		}

		w.setClipboard(pb, "bold", "<b>bold</b>", false, 0)
		html := string(apple.Bytes(pb.Send(sel("dataForPasteboardType:"), apple.NSString("public.html"))))
		if got := text(); got != "bold" || html != "<b>bold</b>" {
			t.Errorf("text %q beside html %q", got, html)
		}
	})
}
