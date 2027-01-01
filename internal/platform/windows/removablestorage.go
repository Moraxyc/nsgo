//go:build windows

package windows

import (
	"fmt"
	"runtime"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"time"
	"unsafe"

	"github.com/nsgo-dev/nsgo/internal/driver"
)

var windowsRemovableAPI struct {
	once                  sync.Once
	getLogicalDrives      *syscall.LazyProc
	getDriveTypeW         *syscall.LazyProc
	getVolumeInformationW *syscall.LazyProc
	setThreadErrorMode    *syscall.LazyProc
	getModuleHandleW      *syscall.LazyProc
	wndProc               uintptr
	className             *uint16
}

var (
	removableWatchers sync.Map // hwnd -> *winRemovableState
)

type winRemovableState struct {
	mu      sync.Mutex
	last    driver.RemovableStorage
	changed func(driver.RemovableStorage)
	stopped atomic.Bool
}

const (
	wmDeviceChange          = 0x0219
	dbtDeviceArrival        = 0x8000
	dbtDeviceRemoveComplete = 0x8004
	dbtDevNodesChanged      = 0x0007
	driveRemovable          = 2
	fileReadOnlyVolume      = 0x00080000
	semFailCriticalErrors   = 0x0001
	winWMClose              = 0x0010
	winWMDestroy            = 0x0002
)

func initWindowsRemovableAPI() {
	windowsRemovableAPI.once.Do(func() {
		windowsRemovableAPI.getLogicalDrives = kernel32.NewProc("GetLogicalDrives")
		windowsRemovableAPI.getDriveTypeW = kernel32.NewProc("GetDriveTypeW")
		windowsRemovableAPI.getVolumeInformationW = kernel32.NewProc("GetVolumeInformationW")
		windowsRemovableAPI.setThreadErrorMode = kernel32.NewProc("SetThreadErrorMode")
		windowsRemovableAPI.getModuleHandleW = kernel32.NewProc("GetModuleHandleW")
		windowsRemovableAPI.wndProc = syscall.NewCallback(removableStorageWndProc)
		windowsRemovableAPI.className, _ = syscall.UTF16PtrFromString("NSGoRemovableStorageWatcher")
		instance, _, _ := windowsRemovableAPI.getModuleHandleW.Call(0)
		wc := wndClassEx{
			Size:      uint32(unsafe.Sizeof(wndClassEx{})),
			WndProc:   windowsRemovableAPI.wndProc,
			Instance:  instance,
			ClassName: windowsRemovableAPI.className,
		}
		registerClassExW.Call(uintptr(unsafe.Pointer(&wc)))
	})
}

func removableStorageWndProc(hwnd, message, wParam, lParam uintptr) uintptr {
	switch message {
	case wmDeviceChange:
		if wParam == dbtDeviceArrival || wParam == dbtDeviceRemoveComplete || wParam == dbtDevNodesChanged {
			if raw, ok := removableWatchers.Load(hwnd); ok {
				st := raw.(*winRemovableState)
				if !st.stopped.Load() {
					next := readWindowsRemovableStorage()
					st.mu.Lock()
					same := next.Equal(st.last)
					if !same {
						st.last = next
					}
					cb := st.changed
					st.mu.Unlock()
					if !same && cb != nil && !st.stopped.Load() {
						cb(next)
					}
				}
			}
		}
		return 1
	case winWMClose:
		destroyWindow.Call(hwnd)
		return 0
	case winWMDestroy:
		postQuitMessage.Call(0)
		return 0
	}
	ret, _, _ := defWindowProcW.Call(hwnd, message, wParam, lParam)
	return ret
}

func readWindowsRemovableStorage() driver.RemovableStorage {
	initWindowsRemovableAPI()
	var oldMode uint32
	if windowsRemovableAPI.setThreadErrorMode.Find() == nil {
		r, _, _ := windowsRemovableAPI.setThreadErrorMode.Call(semFailCriticalErrors, uintptr(unsafe.Pointer(&oldMode)))
		if r != 0 {
			defer windowsRemovableAPI.setThreadErrorMode.Call(uintptr(oldMode), 0)
		}
	}
	mask, _, _ := windowsRemovableAPI.getLogicalDrives.Call()
	return collectWindowsRemovableDrives(uint32(mask), queryWindowsDrive)
}

type winDriveInfo struct {
	driveType uint32
	name      string
	serial    uint32
	flags     uint32
	ready     bool
}

func queryWindowsDrive(root string) winDriveInfo {
	rootPtr, err := syscall.UTF16PtrFromString(root)
	if err != nil {
		return winDriveInfo{}
	}
	dtype, _, _ := windowsRemovableAPI.getDriveTypeW.Call(uintptr(unsafe.Pointer(rootPtr)))
	info := winDriveInfo{driveType: uint32(dtype)}
	if info.driveType != driveRemovable {
		return info
	}
	var nameBuf [261]uint16
	var serial, fsFlags uint32
	ok, _, _ := windowsRemovableAPI.getVolumeInformationW.Call(
		uintptr(unsafe.Pointer(rootPtr)),
		uintptr(unsafe.Pointer(&nameBuf[0])),
		uintptr(len(nameBuf)),
		uintptr(unsafe.Pointer(&serial)),
		0,
		uintptr(unsafe.Pointer(&fsFlags)),
		0,
		0,
	)
	if ok == 0 {
		// Empty card reader slots report DRIVE_REMOVABLE with ERROR_NOT_READY.
		return info
	}
	info.ready = true
	info.name = strings.TrimSpace(syscall.UTF16ToString(nameBuf[:]))
	info.serial = serial
	info.flags = fsFlags
	return info
}

func collectWindowsRemovableDrives(mask uint32, query func(root string) winDriveInfo) driver.RemovableStorage {
	var volumes []driver.RemovableStorageVolume
	for i := range 26 {
		if mask&(1<<uint(i)) == 0 {
			continue
		}
		root := fmt.Sprintf("%c:\\", 'A'+i)
		info := query(root)
		if info.driveType != driveRemovable || !info.ready {
			continue
		}
		name := info.name
		if name == "" {
			name = strings.TrimSuffix(root, "\\")
		}
		id := root
		if info.serial != 0 {
			id = fmt.Sprintf("win:%08x:%s", info.serial, root)
		}
		volumes = append(volumes, driver.RemovableStorageVolume{
			ID:       id,
			Name:     name,
			Path:     root,
			ReadOnly: info.flags&fileReadOnlyVolume != 0,
		})
	}
	return (driver.RemovableStorage{Supported: true, Volumes: volumes}).Normalize()
}

type removableStorageWatcher struct{}

func (removableStorageWatcher) WatchRemovableStorage(changed func(driver.RemovableStorage)) (driver.RemovableStorage, func()) {
	initWindowsRemovableAPI()
	initial := readWindowsRemovableStorage()
	st := &winRemovableState{last: initial, changed: changed}
	hwndCh := make(chan uintptr, 1)
	done := make(chan struct{})
	go func() {
		runtime.LockOSThread()
		defer runtime.UnlockOSThread()
		defer close(done)
		instance, _, _ := windowsRemovableAPI.getModuleHandleW.Call(0)
		// Top-level unshown window (parent 0) receives WM_DEVICECHANGE broadcasts.
		hwnd, _, _ := createWindowExW.Call(
			0,
			uintptr(unsafe.Pointer(windowsRemovableAPI.className)),
			0,
			0,
			0, 0, 0, 0,
			0, 0, instance, 0,
		)
		if hwnd == 0 {
			hwndCh <- 0
			return
		}
		removableWatchers.Store(hwnd, st)
		defer removableWatchers.Delete(hwnd)
		hwndCh <- hwnd

		var m msg
		for {
			ret, _, _ := getMessageW.Call(uintptr(unsafe.Pointer(&m)), 0, 0, 0)
			if int32(ret) <= 0 {
				break
			}
			translateMessage.Call(uintptr(unsafe.Pointer(&m)))
			dispatchMessageW.Call(uintptr(unsafe.Pointer(&m)))
		}
	}()

	var hwnd uintptr
	select {
	case hwnd = <-hwndCh:
	case <-time.After(250 * time.Millisecond):
	}
	if hwnd == 0 {
		return initial, nil
	}

	var stopOnce sync.Once
	stop := func() {
		stopOnce.Do(func() {
			st.stopped.Store(true)
			postMessageW.Call(hwnd, winWMClose, 0, 0)
			<-done
		})
	}
	return initial, stop
}
