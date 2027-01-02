//go:build windows

package windows

import (
	"runtime"
	"sync"
	"syscall"
	"time"
	"unsafe"
)

var (
	openMutexW              = kernel32.NewProc("OpenMutexW")
	regNotifyChangeKeyValue = advapi32.NewProc("RegNotifyChangeKeyValue")
)

const (
	narratorMutexName     = "NarratorRunning"
	narratorRegPath       = `Software\Microsoft\Narrator\NoRoam`
	narratorParentRegPath = `Software\Microsoft\Narrator`
	narratorRunningValue  = "RunningState"

	mutexSynchronize       = 0x00100000
	keyNotify              = 0x0010
	regNotifyChangeName    = 0x00000001
	regNotifyChangeLastSet = 0x00000004

	narratorSettleWindow   = time.Second
	narratorSettleInterval = 100 * time.Millisecond
)

var (
	// readScreenReaderFlag reads Windows' SPI_GETSCREENREADER flag; tests replace it.
	readScreenReaderFlag = func() bool {
		return systemFlag(spiGetScreenReader, false)
	}
	// readNarratorMutex reports whether Narrator's session mutex exists; tests replace it.
	readNarratorMutex = func() bool {
		return namedMutexExists(narratorMutexName)
	}
	// readNarratorRunningState reads Narrator's RunningState registry value; tests replace it.
	readNarratorRunningState = func() bool {
		return regDWORD(narratorRegPath, narratorRunningValue, 0) != 0
	}
	// openNarratorWatchKey opens the registry key watched for Narrator start/stop; tests replace it.
	openNarratorWatchKey = defaultOpenNarratorWatchKey
)

// namedMutexExists reports whether a named mutex currently exists in the
// session without keeping a handle open to it.
func namedMutexExists(name string) bool {
	h, _, err := openMutexW.Call(mutexSynchronize, 0, uintptr(unsafe.Pointer(wide(name))))
	if h != 0 {
		closeHandle.Call(h)
		return true
	}
	return err == syscall.ERROR_ACCESS_DENIED
}

// screenReaderRunning reports whether a screen reader is running. Third-party
// screen readers such as NVDA and JAWS set SPI_SETSCREENREADER, while Windows
// Narrator leaves that flag false and holds the session mutex "NarratorRunning".
func screenReaderRunning() bool {
	return readScreenReaderFlag() || readNarratorMutex()
}

// narratorStateSettling reports whether Narrator's RunningState registry value
// and its session mutex temporarily disagree during startup or shutdown.
func narratorStateSettling() bool {
	return readNarratorMutex() != readNarratorRunningState()
}

func defaultOpenNarratorWatchKey() (key syscall.Handle, watchSubtree, filter uintptr, ok bool) {
	if syscall.RegOpenKeyEx(syscall.HKEY_CURRENT_USER, wide(narratorRegPath), 0, keyNotify, &key) == nil {
		return key, 0, regNotifyChangeLastSet, true
	}
	if syscall.RegOpenKeyEx(syscall.HKEY_CURRENT_USER, wide(narratorParentRegPath), 0, keyNotify, &key) == nil {
		return key, 1, regNotifyChangeName | regNotifyChangeLastSet, true
	}
	return 0, 0, 0, false
}

// watchNarratorKey monitors key for changes and calls notify on each change.
// When settling reports that the mutex and registry value have not yet agreed,
// it re-notifies briefly until they agree or narratorSettleWindow elapses.
// Ownership of key transfers to watchNarratorKey; the returned stop function
// ends the watcher and waits for it to close key and its event handles.
func watchNarratorKey(key syscall.Handle, watchSubtree, filter uintptr, initial bool, readRunning, settling func() bool, notify func()) func() {
	stopEvt, _, _ := memCreateEventW.Call(0, 1, 0, 0)
	if stopEvt == 0 {
		syscall.RegCloseKey(key)
		return nil
	}
	regEvt, _, _ := memCreateEventW.Call(0, 0, 0, 0)
	if regEvt == 0 {
		closeHandle.Call(stopEvt)
		syscall.RegCloseKey(key)
		return nil
	}
	armed := make(chan bool, 1)
	done := make(chan struct{})
	go func() {
		defer close(done)
		runtime.LockOSThread()
		defer runtime.UnlockOSThread()
		defer syscall.RegCloseKey(key)
		defer closeHandle.Call(regEvt)
		defer closeHandle.Call(stopEvt)

		if rc, _, _ := regNotifyChangeKeyValue.Call(uintptr(key), watchSubtree, filter, regEvt, 1); rc != 0 {
			armed <- false
			return
		}
		armed <- true
		if readRunning != nil && readRunning() != initial {
			notify()
		}

		const (
			waitObject1 = 1
			waitTimeout = 0x00000102
			infinite    = 0xFFFFFFFF
		)
		handles := [2]uintptr{stopEvt, regEvt}
		var retryUntil time.Time
		for {
			timeout := uintptr(infinite)
			if !retryUntil.IsZero() {
				rem := time.Until(retryUntil)
				if rem <= 0 {
					retryUntil = time.Time{}
				} else {
					ms := max(min(rem, narratorSettleInterval)/time.Millisecond, 1)
					timeout = uintptr(ms)
				}
			}
			r, _, _ := memWaitForMultipleObjects.Call(2, uintptr(unsafe.Pointer(&handles[0])), 0, timeout)
			switch r {
			case waitObject1:
				if rc, _, _ := regNotifyChangeKeyValue.Call(uintptr(key), watchSubtree, filter, regEvt, 1); rc != 0 {
					notify()
					return
				}
				notify()
				if settling != nil && settling() {
					retryUntil = time.Now().Add(narratorSettleWindow)
				} else {
					retryUntil = time.Time{}
				}
			case waitTimeout:
				notify()
				if settling == nil || !settling() {
					retryUntil = time.Time{}
				}
			default:
				return
			}
		}
	}()
	if !<-armed {
		<-done
		return nil
	}
	return sync.OnceFunc(func() {
		memSetEvent.Call(stopEvt)
		<-done
	})
}

// watchScreenReader watches Narrator's registry key for live start/stop changes
// on the engine's owning window, since Narrator does not broadcast
// WM_SETTINGCHANGE when toggled.
func (w *window) watchScreenReader() {
	if w.surfaceID != 0 || w.screenReaderStop != nil || w.hwnd == 0 || w.destroying || w.destroyed {
		return
	}
	key, watchSubtree, filter, ok := openNarratorWatchKey()
	if !ok {
		return
	}
	initial := w.env.ScreenReader
	w.screenReaderStop = watchNarratorKey(key, watchSubtree, filter, initial, screenReaderRunning, narratorStateSettling, func() {
		w.post(w.refreshScreenReaderSurfaces)
	})
}

func (w *window) stopScreenReader() {
	if w.screenReaderStop != nil {
		w.screenReaderStop()
		w.screenReaderStop = nil
	}
}

func (w *window) refreshScreenReaderSurfaces() {
	if w.destroying || w.destroyed {
		return
	}
	for _, surface := range windows {
		if surface.engine != nil && !surface.destroying && !surface.destroyed && (surface == w || surface.hostWindow == w) {
			surface.updateEnvironment()
		}
	}
}

// checkScreenReaderOnObject re-checks screen-reader state when a UI Automation
// client queries the window, covering profiles where Narrator's registry key
// did not exist yet when the app started.
func (w *window) checkScreenReaderOnObject() {
	if w.engine == nil || w.destroying || w.destroyed {
		return
	}
	owner := w
	if w.hostWindow != nil {
		owner = w.hostWindow
	}
	if owner.screenReaderStop == nil {
		owner.watchScreenReader()
	}
	if w.env.ScreenReader != screenReaderRunning() {
		owner.post(owner.refreshScreenReaderSurfaces)
	}
}
