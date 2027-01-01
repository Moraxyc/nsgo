//go:build windows

package filelock

import (
	"runtime"
	"sync"
	"syscall"
	"unsafe"
)

var (
	procReadDirectoryChangesW  = kernel32.NewProc("ReadDirectoryChangesW")
	procCreateEventW           = kernel32.NewProc("CreateEventW")
	procSetEvent               = kernel32.NewProc("SetEvent")
	procResetEvent             = kernel32.NewProc("ResetEvent")
	procWaitForMultipleObjects = kernel32.NewProc("WaitForMultipleObjects")
	procWaitForSingleObject    = kernel32.NewProc("WaitForSingleObject")
	procCancelIoEx             = kernel32.NewProc("CancelIoEx")
	procGetOverlappedResult    = kernel32.NewProc("GetOverlappedResult")
)

const (
	fileListDirectory         = 0x0001
	fileFlagBackupSemantics   = 0x02000000
	fileFlagOverlapped        = 0x40000000
	fileNotifyChangeFileName  = 0x00000001
	fileNotifyChangeDirName   = 0x00000002
	fileNotifyChangeSize      = 0x00000008
	fileNotifyChangeLastWrite = 0x00000010
	winTargetNotifyFilter     = fileNotifyChangeFileName | fileNotifyChangeSize | fileNotifyChangeLastWrite
	winAncestorNotifyFilter   = fileNotifyChangeDirName
)

func createManualResetEvent() (syscall.Handle, error) {
	r, _, err := procCreateEventW.Call(0, 1, 0, 0)
	if r == 0 {
		if errno, ok := err.(syscall.Errno); ok && errno == 0 {
			return syscall.InvalidHandle, syscall.EINVAL
		}
		return syscall.InvalidHandle, err
	}
	return syscall.Handle(r), nil
}

func openWatchDir(path string) (syscall.Handle, error) {
	p, err := syscall.UTF16PtrFromString(path)
	if err != nil {
		return syscall.InvalidHandle, err
	}
	return syscall.CreateFile(
		p,
		fileListDirectory,
		syscall.FILE_SHARE_READ|syscall.FILE_SHARE_WRITE|syscall.FILE_SHARE_DELETE,
		nil,
		syscall.OPEN_EXISTING,
		fileFlagBackupSemantics|fileFlagOverlapped,
		0,
	)
}

func watchFiles(dir string, names []string, onChange func()) (func(), error) {
	stop, err := watchFilesWindows(dir, names, onChange)
	if err != nil {
		// Fall back to low-overhead stat polling if the filesystem or OS
		// refuses overlapped directory change notifications.
		return watchFilesPoll(dir, names, onChange), nil
	}
	return stop, nil
}

func watchFilesWindows(dir string, names []string, onChange func()) (func(), error) {
	ioEvent, err := createManualResetEvent()
	if err != nil {
		return func() {}, err
	}
	stopEvent, err := createManualResetEvent()
	if err != nil {
		_ = syscall.CloseHandle(ioEvent)
		return func() {}, err
	}

	buf := make([]byte, 16<<10)
	ov := &syscall.Overlapped{HEvent: ioEvent}

	dirHandle := syscall.InvalidHandle
	curDir := ""
	isTarget := false
	nextComp := ""
	armed := false

	cancelAndCloseDir := func() {
		if dirHandle == syscall.InvalidHandle {
			return
		}
		if armed {
			_, _, _ = procCancelIoEx.Call(uintptr(dirHandle), uintptr(unsafe.Pointer(ov)))
			var transferred uint32
			_, _, _ = procGetOverlappedResult.Call(uintptr(dirHandle), uintptr(unsafe.Pointer(ov)), uintptr(unsafe.Pointer(&transferred)), 1)
			armed = false
		}
		_ = syscall.CloseHandle(dirHandle)
		dirHandle = syscall.InvalidHandle
	}

	arm := func() error {
		_, _, _ = procResetEvent.Call(uintptr(ioEvent))
		*ov = syscall.Overlapped{HEvent: ioEvent}
		filter := uint32(winAncestorNotifyFilter)
		if isTarget {
			filter = winTargetNotifyFilter
		}
		r, _, err := procReadDirectoryChangesW.Call(
			uintptr(dirHandle),
			uintptr(unsafe.Pointer(&buf[0])),
			uintptr(len(buf)),
			0,
			uintptr(filter),
			0,
			uintptr(unsafe.Pointer(ov)),
			0,
		)
		if r == 0 {
			if errno, ok := err.(syscall.Errno); ok && errno == 0 {
				return syscall.EINVAL
			}
			return err
		}
		armed = true
		return nil
	}

	attach := func() error {
		for {
			wdir, target, next, err := watchTarget(dir)
			if err != nil {
				return err
			}
			if dirHandle != syscall.InvalidHandle && wdir == curDir && target == isTarget {
				nextComp = next
				if !armed {
					return arm()
				}
				return nil
			}
			cancelAndCloseDir()
			h, err := openWatchDir(wdir)
			if err != nil {
				return err
			}
			dirHandle = h
			curDir = wdir
			isTarget = target
			nextComp = next
			if err := arm(); err != nil {
				_ = syscall.CloseHandle(dirHandle)
				dirHandle = syscall.InvalidHandle
				curDir = ""
				isTarget = false
				return err
			}
			if isTarget {
				return nil
			}
			// Re-check once after arming an ancestor watch so a child created
			// concurrently with openWatchDir/arm is never missed.
			wdir2, target2, next2, err2 := watchTarget(dir)
			if err2 != nil || (wdir2 == curDir && target2 == isTarget) {
				if err2 == nil {
					nextComp = next2
				}
				return nil
			}
		}
	}

	if err := attach(); err != nil {
		_ = syscall.CloseHandle(ioEvent)
		_ = syscall.CloseHandle(stopEvent)
		return func() {}, err
	}

	done := make(chan struct{})
	go func() {
		defer func() {
			cancelAndCloseDir()
			_ = syscall.CloseHandle(ioEvent)
			runtime.KeepAlive(buf)
			runtime.KeepAlive(ov)
			close(done)
		}()

		handles := [2]syscall.Handle{stopEvent, ioEvent}
		for {
			r, _, _ := procWaitForMultipleObjects.Call(2, uintptr(unsafe.Pointer(&handles[0])), 0, syscall.INFINITE)
			if r != 1 {
				// stopEvent signaled (0) or unexpected wait error.
				return
			}
			var transferred uint32
			ok, _, _ := procGetOverlappedResult.Call(uintptr(dirHandle), uintptr(unsafe.Pointer(ov)), uintptr(unsafe.Pointer(&transferred)), 0)
			armed = false
			if ok == 0 {
				// The watched directory may have been deleted or invalidated.
				// Release the handle immediately so directory removal completes,
				// then wait briefly (interruptibly) before attempting to re-attach.
				wasTarget := isTarget
				_ = syscall.CloseHandle(dirHandle)
				dirHandle = syscall.InvalidHandle
				curDir = ""
				isTarget = false
				if wr, _, _ := procWaitForSingleObject.Call(uintptr(stopEvent), 50); wr == 0 {
					return
				}
				if err := attach(); err != nil {
					return
				}
				if isTarget || wasTarget {
					onChange()
				}
				continue
			}

			if isTarget {
				matched := transferred == 0 || parseWinNotifyInfo(buf[:transferred], names...)
				if err := arm(); err != nil {
					_ = syscall.CloseHandle(dirHandle)
					dirHandle = syscall.InvalidHandle
					curDir = ""
					isTarget = false
					if wr, _, _ := procWaitForSingleObject.Call(uintptr(stopEvent), 50); wr == 0 {
						return
					}
					if err := attach(); err != nil {
						return
					}
				}
				if matched {
					onChange()
				}
			} else {
				matched := transferred == 0 || parseWinNotifyInfo(buf[:transferred], nextComp)
				if matched {
					if err := attach(); err != nil {
						return
					}
					if isTarget {
						onChange()
					}
				} else if err := arm(); err != nil {
					if err := attach(); err != nil {
						return
					}
				}
			}
		}
	}()

	return sync.OnceFunc(func() {
		_, _, _ = procSetEvent.Call(uintptr(stopEvent))
		<-done
		_ = syscall.CloseHandle(stopEvent)
	}), nil
}
