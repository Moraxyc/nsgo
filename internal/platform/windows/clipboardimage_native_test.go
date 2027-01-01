//go:build windows

package windows

import (
	"bytes"
	"image/png"
	"os"
	"os/exec"
	"runtime"
	"testing"
	"unsafe"

	"github.com/nsgo-dev/nsgo/internal/exif/exiftest"
)

// TestNativeClipboardImagePromise copies images on a private clipboard: a JPEG's PNG is rendered when it is read or as its owner closes, and its source let go of then or once something else is copied, and a PNG is offered as it is (#7125).
func TestNativeClipboardImagePromise(t *testing.T) {
	const child = "NSGO_TEST_PRIVATE_CLIPBOARD"
	if os.Getenv(child) != "1" {
		cmd := exec.CommandContext(t.Context(), os.Args[0], "-test.run=^TestNativeClipboardImagePromise$", "-test.v")
		cmd.Env = append(os.Environ(), child+"=1")
		out, err := cmd.CombinedOutput()
		if err != nil {
			t.Fatalf("private clipboard test: %v\n%s", err, out)
		}
		if bytes.Contains(out, []byte("--- SKIP:")) {
			t.Skipf("private clipboard test:\n%s", out)
		}
		return
	}
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	w := &window{hwnd: privateClipboardWindow(t)}
	defer destroyWindow.Call(w.hwnd)
	owner := &clipboardImageOwner

	read := func(format uintptr) []byte {
		t.Helper()
		if err := w.openClipboard(); err != nil {
			t.Fatal(err)
		}
		defer closeClipboard.Call()
		h, _, _ := getClipboardData.Call(format)
		if h == 0 {
			return nil
		}
		return bytes.Clone(globalBytes(h))
	}
	checkPNG := func(when string) {
		t.Helper()
		m, err := png.Decode(bytes.NewReader(read(pngFormat())))
		if err != nil {
			t.Fatalf("%s: %v", when, err)
		}
		if bad := exiftest.Check(m); bad != "" {
			t.Errorf("%s: the PNG: %s", when, bad)
		}
	}
	jpeg, picture := exiftest.Encode("jpeg", 6), exiftest.Encode("png", 1)

	w.setClipboardImage(jpeg)
	copied, _, _ := getClipboardSequence.Call()
	if owner.source == nil {
		t.Error("the PNG of a JPEG was not left for later")
	}
	if dib := read(cfDIB); len(dib) < 40+4*exiftest.Width*exiftest.Height || dib[4] != exiftest.Width || dib[8] != exiftest.Height {
		t.Errorf("the DIB has %d bytes", len(dib))
	}
	if owner.source == nil {
		t.Error("reading the DIB rendered the PNG")
	}
	checkPNG("read")
	if owner.source != nil {
		t.Error("the source is kept after its PNG was rendered")
	}
	checkPNG("read again")
	if count, _, _ := getClipboardSequence.Call(); copied == 0 || count != copied {
		t.Errorf("reading the image took the clipboard's count from %d to %d, as a new copy does", copied, count)
	}

	w.setClipboardImage(picture)
	if owner.source != nil || !bytes.HasPrefix(read(pngFormat()), picture) {
		t.Error("an upright PNG is not offered as it is")
	}
	w.setClipboardImage(exiftest.Encode("png", 6))
	if owner.source == nil {
		t.Error("a PNG to be turned is offered as it is")
	}
	checkPNG("a turned PNG")

	w.setClipboardImage(jpeg)
	w.setClipboardImage(jpeg)
	checkPNG("copied twice")
	w.setClipboardImage(jpeg)
	w.setClipboard("text")
	if owner.source != nil {
		t.Error("the source is kept after something else was copied")
	}
	closeClipboardImageOwner()
	if got := w.clipboard(); got != "text" || formatAvailable(pngFormat()) {
		t.Errorf("closing the owner of nothing left %q", got)
	}

	// The window that copied an image may close before the app does.
	other, _, _ := createWindowExW.Call(0, uintptr(unsafe.Pointer(wide("STATIC"))), 0, 0, 0, 0, 0, 0, 0, 0, 0, 0)
	(&window{hwnd: other}).setClipboardImage(jpeg)
	destroyWindow.Call(other)
	if owner.source == nil {
		t.Error("closing a window rendered or dropped the PNG")
	}
	checkPNG("after the window that copied it closed")

	w.setClipboardImage(jpeg)
	closeClipboardImageOwner()
	if owner.hwnd != 0 || owner.source != nil {
		t.Error("the owner is still there")
	}
	checkPNG("after its owner closed")
	if len(read(cfDIB)) == 0 {
		t.Error("the DIB went with its owner")
	}
}
