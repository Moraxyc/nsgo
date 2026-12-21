//go:build windows

package windows

import (
	"runtime"
	"unsafe"

	"github.com/nsgo-dev/nsgo/internal/driver"
)

// mediaSupportHost answers core.CanPlayMedia with a media engine's CanPlayType, which video and audio players are.
type mediaSupportHost struct{}

func init() { driver.MediaSupportHost = mediaSupportHost{} }

// CanPlayMedia asks a media engine of its own, on a thread of its own. Without Media Foundation, as on Windows N without its Media Feature Pack, nothing plays.
func (mediaSupportHost) CanPlayMedia(t driver.MediaType) driver.MediaSupport {
	if err := mfStarted(); err != nil {
		return driver.MediaUnsupported
	}
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	if hr, _, _ := coInitializeEx.Call(0, coinitMultithreaded); !failed(hr) {
		defer coUninitialize.Call()
	}
	notify := newNotify(&iidMediaEngineNotify, func(_, _, _ uintptr) {})
	defer notify.release()
	var attributes *comObject
	if hr, _, _ := mfCreateAttributes.Call(uintptr(unsafe.Pointer(&attributes)), 2); failed(hr) || attributes == nil {
		return driver.MediaMaybe
	}
	defer attributes.release()
	attributes.call(attributesSetUnknown, uintptr(unsafe.Pointer(&mfMediaEngineCallback)), notify.ptr())
	attributes.call(attributesSetUINT32, uintptr(unsafe.Pointer(&mfMediaEngineOutputFormat)), dxgiFormatBGRA)
	engine, err := createMediaEngine(0, attributes)
	if err != nil {
		return driver.MediaMaybe
	}
	defer func() {
		engine.call(meShutdown)
		engine.release()
	}()
	name, _, _ := sysAllocString.Call(uintptr(unsafe.Pointer(wide(t.String()))))
	if name == 0 {
		return driver.MediaMaybe
	}
	defer sysFreeString.Call(name)
	// MF_MEDIA_ENGINE_CANPLAY: not supported, maybe and probably, in driver.MediaSupport's order.
	var answer uint32
	if hr := engine.call(meCanPlayType, name, uintptr(unsafe.Pointer(&answer))); failed(hr) || answer > uint32(driver.MediaProbably) {
		return driver.MediaMaybe
	}
	return driver.MediaSupport(answer)
}

// MediaDecoders names Media Foundation, whose media engine does not say which decoder it picks.
func (mediaSupportHost) MediaDecoders(driver.MediaType) []string {
	return []string{"mediafoundation"}
}
