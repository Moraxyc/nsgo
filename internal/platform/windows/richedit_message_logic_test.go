//go:build windows

package windows

import (
	"runtime"
	"syscall"
	"testing"
	"unsafe"
)

// TestRichEditScrollPointSurvivesCallback checks that RichEdit can still
// write the scroll position after a host callback grows the Go stack (#7595).
func TestRichEditScrollPointSurvivesCallback(t *testing.T) {
	var vtbl [128]uintptr
	vtbl[tsTxSendMessage] = syscall.NewCallback(func(_, _, _, lParam uintptr, result *uintptr) uintptr {
		// Grow the stack and return the address RichEdit would write to
		// without dereferencing a possibly stale pointer.
		var frame [64 << 10]byte
		runtime.KeepAlive(&frame)
		*result = lParam
		return sOK
	})
	h := richEditHost{ts2: &comObject{vtbl: &vtbl}}
	var cur point
	addr, ok := h.sendMessage(emGetScrollPos, 0, uintptr(unsafe.Pointer(&cur)))
	if !ok || addr != uintptr(unsafe.Pointer(&cur)) {
		t.Fatal("EM_GETSCROLLPOS lost its output point during the callback")
	}
}
