//go:build windows

package windows

import (
	"fmt"
	"os"
	"runtime"
	"sync/atomic"
	"syscall"
	"testing"
	"time"
	"unsafe"

	"github.com/nsgo-dev/nsgo/core"
)

func createTempTestRegKey(t *testing.T, suffix string) (path string, writeDWORD func(name string, val uint32)) {
	t.Helper()
	path = fmt.Sprintf(`Software\NSGoTest\ScreenReader_%d_%s`, os.Getpid(), suffix)
	var key syscall.Handle
	const regOptionVolatile = 1
	if r, _, _ := regCreateKeyExW.Call(uintptr(syscall.HKEY_CURRENT_USER), uintptr(unsafe.Pointer(wide(path))),
		0, 0, regOptionVolatile, syscall.KEY_SET_VALUE|keyNotify, 0, uintptr(unsafe.Pointer(&key)), 0); r != 0 {
		t.Fatalf("RegCreateKeyExW(%q): error %d", path, r)
	}
	syscall.RegCloseKey(key)
	t.Cleanup(func() {
		regDeleteTreeW.Call(uintptr(syscall.HKEY_CURRENT_USER), uintptr(unsafe.Pointer(wide(path))))
	})
	return path, func(name string, val uint32) {
		t.Helper()
		var k syscall.Handle
		if err := syscall.RegOpenKeyEx(syscall.HKEY_CURRENT_USER, wide(path), 0, syscall.KEY_SET_VALUE, &k); err != nil {
			t.Fatalf("RegOpenKeyEx(%q): %v", path, err)
		}
		defer syscall.RegCloseKey(k)
		if r, _, _ := regSetValueExW.Call(uintptr(k), uintptr(unsafe.Pointer(wide(name))), 0, syscall.REG_DWORD,
			uintptr(unsafe.Pointer(&val)), unsafe.Sizeof(val)); r != 0 {
			t.Fatalf("RegSetValueExW(%q, %q): error %d", path, name, r)
		}
	}
}

func TestScreenReaderRunning(t *testing.T) {
	origFlag, origMutex := readScreenReaderFlag, readNarratorMutex
	t.Cleanup(func() {
		readScreenReaderFlag, readNarratorMutex = origFlag, origMutex
	})

	cases := []struct {
		spi, narrator, want bool
	}{
		{false, false, false},
		{true, false, true},
		{false, true, true},
		{true, true, true},
	}
	for _, tc := range cases {
		readScreenReaderFlag = func() bool { return tc.spi }
		readNarratorMutex = func() bool { return tc.narrator }
		if got := screenReaderRunning(); got != tc.want {
			t.Errorf("screenReaderRunning(spi=%v, narrator=%v) = %v, want %v", tc.spi, tc.narrator, got, tc.want)
		}
	}
}

func TestNamedMutexExists(t *testing.T) {
	name := fmt.Sprintf("Local\\NSGoScreenReaderTest_%d_%d", os.Getpid(), time.Now().UnixNano())
	if namedMutexExists(name) {
		t.Fatalf("namedMutexExists(%q) = true before creation", name)
	}
	h, _, err := createMutexW.Call(0, 0, uintptr(unsafe.Pointer(wide(name))))
	if h == 0 {
		t.Fatalf("CreateMutexW(%q): %v", name, err)
	}
	if !namedMutexExists(name) {
		closeHandle.Call(h)
		t.Fatalf("namedMutexExists(%q) = false while held", name)
	}
	// Closing the creator's handle must destroy the mutex immediately, proving
	// namedMutexExists did not leak a reference to it.
	closeHandle.Call(h)
	if namedMutexExists(name) {
		t.Fatalf("namedMutexExists(%q) = true after creator closed handle", name)
	}
}

func TestWatchNarratorKey(t *testing.T) {
	path, writeDWORD := createTempTestRegKey(t, "watch")
	var key syscall.Handle
	if err := syscall.RegOpenKeyEx(syscall.HKEY_CURRENT_USER, wide(path), 0, keyNotify, &key); err != nil {
		t.Fatalf("RegOpenKeyEx: %v", err)
	}

	var settling atomic.Bool
	notified := make(chan struct{}, 16)
	stop := watchNarratorKey(key, 0, regNotifyChangeLastSet, false, func() bool { return false }, settling.Load, func() {
		select {
		case notified <- struct{}{}:
		default:
		}
	})
	if stop == nil {
		t.Fatal("watchNarratorKey returned nil")
	}
	defer stop()

	// Registry change triggers notification immediately.
	writeDWORD(narratorRunningValue, 1)
	select {
	case <-notified:
	case <-time.After(3 * time.Second):
		t.Fatal("did not receive notification on registry write")
	}

	// When mutex lags behind RunningState, settling triggers bounded retries until settled.
	settling.Store(true)
	writeDWORD(narratorRunningValue, 0)
	// Expect at least two notifications: the immediate one plus at least one settle retry.
	for i := range 2 {
		select {
		case <-notified:
		case <-time.After(3 * time.Second):
			t.Fatalf("did not receive notification #%d while settling", i+1)
		}
	}
	settling.Store(false)

	done := make(chan struct{})
	go func() {
		stop()
		close(done)
	}()
	select {
	case <-done:
	case <-time.After(3 * time.Second):
		t.Fatal("stop did not return promptly")
	}
}

func TestWindowScreenReaderFollowsNarrator(t *testing.T) {
	if testing.Short() {
		t.Skip("opens a window")
	}

	t.Run("RegistryWatch", func(t *testing.T) {
		path, writeDWORD := createTempTestRegKey(t, "win_reg")
		origFlag, origMutex, origState, origOpen := readScreenReaderFlag, readNarratorMutex, readNarratorRunningState, openNarratorWatchKey
		t.Cleanup(func() {
			readScreenReaderFlag, readNarratorMutex, readNarratorRunningState, openNarratorWatchKey = origFlag, origMutex, origState, origOpen
		})

		var narratorOn atomic.Bool
		readScreenReaderFlag = func() bool { return false }
		readNarratorMutex = narratorOn.Load
		readNarratorRunningState = func() bool { return regDWORD(path, narratorRunningValue, 0) != 0 }
		openNarratorWatchKey = func() (syscall.Handle, uintptr, uintptr, bool) {
			var k syscall.Handle
			if syscall.RegOpenKeyEx(syscall.HKEY_CURRENT_USER, wide(path), 0, keyNotify, &k) != nil {
				return 0, 0, 0, false
			}
			return k, 0, regNotifyChangeLastSet, true
		}

		const title = "nsgo-sr-narrator"
		hwnd := startApp(t, title, func(cx *core.Scope) core.Node {
			env := cx.Env()
			cx.Effect(func() { cx.SetTitle(fmt.Sprintf("%s|%v", title, env.ScreenReader())) })
			return core.View{Style: core.Style{Width: core.Pt(200), Height: core.Pt(100)}}
		}, 200, 100)
		waitForTitle(t, hwnd, title+"|false", 5*time.Second)

		// Narrator starts: SPI_GETSCREENREADER stays false, mutex appears and RunningState becomes 1.
		narratorOn.Store(true)
		writeDWORD(narratorRunningValue, 1)
		waitForTitle(t, hwnd, title+"|true", 5*time.Second)

		// Narrator stops: mutex disappears and RunningState becomes 0.
		narratorOn.Store(false)
		writeDWORD(narratorRunningValue, 0)
		waitForTitle(t, hwnd, title+"|false", 5*time.Second)
	})

	t.Run("WMGetObjectFallback", func(t *testing.T) {
		path, writeDWORD := createTempTestRegKey(t, "win_obj")
		origFlag, origMutex, origState, origOpen := readScreenReaderFlag, readNarratorMutex, readNarratorRunningState, openNarratorWatchKey
		t.Cleanup(func() {
			readScreenReaderFlag, readNarratorMutex, readNarratorRunningState, openNarratorWatchKey = origFlag, origMutex, origState, origOpen
		})

		var narratorOn, keyAvailable atomic.Bool
		readScreenReaderFlag = func() bool { return false }
		readNarratorMutex = narratorOn.Load
		readNarratorRunningState = func() bool { return regDWORD(path, narratorRunningValue, 0) != 0 }
		openNarratorWatchKey = func() (syscall.Handle, uintptr, uintptr, bool) {
			if !keyAvailable.Load() {
				return 0, 0, 0, false
			}
			var k syscall.Handle
			if syscall.RegOpenKeyEx(syscall.HKEY_CURRENT_USER, wide(path), 0, keyNotify, &k) != nil {
				return 0, 0, 0, false
			}
			return k, 0, regNotifyChangeLastSet, true
		}

		const title = "nsgo-sr-getobject"
		hwnd := startApp(t, title, func(cx *core.Scope) core.Node {
			env := cx.Env()
			cx.Effect(func() { cx.SetTitle(fmt.Sprintf("%s|%v", title, env.ScreenReader())) })
			return core.View{Style: core.Style{Width: core.Pt(200), Height: core.Pt(100)}}
		}, 200, 100)
		waitForTitle(t, hwnd, title+"|false", 5*time.Second)

		// Simulate first-ever Narrator launch: key appears, mutex appears, and a UIA client queries the window.
		keyAvailable.Store(true)
		narratorOn.Store(true)
		writeDWORD(narratorRunningValue, 1)
		errCh := make(chan error, 1)
		go func() {
			runtime.LockOSThread()
			defer runtime.UnlockOSThread()
			const coinitMultithreaded = 0
			coInitializeEx.Call(0, coinitMultithreaded)
			defer coUninitialize.Call()
			var automation, root *comObject
			if hr, _, _ := coCreateInstance.Call(uintptr(unsafe.Pointer(&clsidCUIAutomation)), 0, clsctxInprocServer,
				uintptr(unsafe.Pointer(&iidUIAutomation)), uintptr(unsafe.Pointer(&automation))); failed(hr) {
				errCh <- hresultError("CoCreateInstance(CUIAutomation)", hr)
				return
			}
			defer releaseAll(&root, &automation)
			if hr := automation.call(uiaElementFromHandle, hwnd, uintptr(unsafe.Pointer(&root))); failed(hr) || root == nil {
				errCh <- hresultError("ElementFromHandle", hr)
				return
			}
			errCh <- nil
		}()
		select {
		case err := <-errCh:
			if err != nil {
				t.Fatal(err)
			}
		case <-time.After(uiaClientSetup):
			t.Fatal("ElementFromHandle timed out")
		}
		waitForTitle(t, hwnd, title+"|true", 5*time.Second)

		// Because WM_GETOBJECT lazily attached the registry watcher, stopping Narrator updates live.
		narratorOn.Store(false)
		writeDWORD(narratorRunningValue, 0)
		waitForTitle(t, hwnd, title+"|false", 5*time.Second)
	})
}
