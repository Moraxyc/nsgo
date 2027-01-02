package windowsinstaller

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"syscall"
	"unsafe"
)

const errorCancelled = syscall.Errno(1223) // the user declined the UAC prompt

// shellExecuteInfo is SHELLEXECUTEINFOW.
type shellExecuteInfo struct {
	Size, Mask                        uint32
	Window                            uintptr
	Verb, File, Parameters, Directory *uint16
	Show                              int32
	Instance, IDList                  uintptr
	Class                             *uint16
	ClassKey                          uintptr
	HotKey                            uint32
	Icon, Process                     uintptr
}

// runGrant is the elevated setup: it answers with its exit code, the Windows error that stopped it.
func runGrant(m Manifest, dir, sid string) int {
	err := grantDirectory(dir, m.Exe, func(dir string) error { return grantModify(dir, sid) })
	if err == nil {
		return 0
	}
	if code, ok := errors.AsType[syscall.Errno](err); ok && code != 0 {
		return int(code)
	}
	return int(errorGeneralFailure)
}

// grantModify lets sid change dir and everything in it, and nothing above it.
func grantModify(dir, sid string) error {
	if !validSID(sid) {
		return errorGeneralFailure
	}
	system, err := systemDirectory()
	if err != nil {
		return err
	}
	command := exec.Command(filepath.Join(system, "icacls.exe"), dir, "/grant", "*"+sid+":(OI)(CI)M", "/Q")
	command.Dir = system
	command.SysProcAttr = &syscall.SysProcAttr{CreationFlags: 0x08000000}
	return command.Run()
}

// elevateGrant starts this setup as administrator to run runGrant for the current account, whose SID it passes as another account's password may answer the prompt. It returns errorCancelled when the user declines.
func elevateGrant(parent uintptr, dir string) error {
	self, err := os.Executable()
	if err != nil {
		return err
	}
	sid, err := currentSID()
	if err != nil {
		return err
	}
	info := shellExecuteInfo{
		Mask:       0x40 | 0x100, // SEE_MASK_NOCLOSEPROCESS | SEE_MASK_NOASYNC
		Window:     parent,
		Verb:       wide("runas"),
		File:       wide(self),
		Parameters: wide(syscall.EscapeArg(grantUserFlag+sid) + " " + syscall.EscapeArg(grantFolderFlag+dir)),
	}
	info.Size = uint32(unsafe.Sizeof(info))
	var pins runtime.Pinner
	defer pins.Unpin()
	for _, text := range []*uint16{info.Verb, info.File, info.Parameters} {
		pins.Pin(text)
	}
	if ok, _, err := shell32.NewProc("ShellExecuteExW").Call(ptr(&info)); ok == 0 {
		return err
	}
	if info.Process == 0 {
		return errorGeneralFailure
	}
	process := syscall.Handle(info.Process)
	defer syscall.CloseHandle(process)
	if _, err := syscall.WaitForSingleObject(process, syscall.INFINITE); err != nil {
		return err
	}
	var code uint32
	if err := syscall.GetExitCodeProcess(process, &code); err != nil {
		return err
	}
	if code != 0 {
		return syscall.Errno(code)
	}
	return nil
}

func currentSID() (string, error) {
	token, err := syscall.OpenCurrentProcessToken()
	if err != nil {
		return "", err
	}
	defer token.Close()
	user, err := token.GetTokenUser()
	if err != nil {
		return "", err
	}
	return user.User.Sid.String()
}

// showDenied says that the account may not write to dir, and why, and offers to get the folder from an administrator or to choose another. A declined UAC prompt leaves it open.
func showDenied(m Manifest, dir string, reason error, w dialogWords) (folderChoice, error) {
	cause := reason
	if inner := errors.Unwrap(reason); inner != nil {
		cause = inner
	}
	d := dialog(m.Name, w.Install+" "+m.Name, fmt.Sprintf(w.Denied, dir, cause), w)
	d.button(2, w.Cancel)
	d.button(100, w.Elevate)
	d.button(101, w.Browse)
	d.number(72, 100)
	var failed error
	d.callback(func(hwnd uintptr, notification uint32, wparam, lparam, data uintptr) uintptr {
		switch {
		case notification == 0: // TDN_CREATED: TDM_SET_BUTTON_ELEVATION_REQUIRED_STATE puts the shield on the button
			user32.NewProc("SendMessageW").Call(hwnd, 1024+115, 100, 1)
		case notification == tdnButtonClicked && wparam == 100:
			if failed = elevateGrant(hwnd, dir); failed == errorCancelled {
				failed = nil
				return 1
			}
		}
		return 0
	})
	selected, _, err := d.show()
	switch {
	case err != nil:
		return cancelFolder, err
	case failed != nil:
		return cancelFolder, folderError(dir, failed)
	case selected == 100:
		return grantedFolder, nil
	case selected == 101:
		return anotherFolder, nil
	}
	return cancelFolder, nil
}
