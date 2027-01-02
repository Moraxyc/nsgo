package windowsinstaller

import (
	"crypto/sha256"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"unsafe"
)

var errCancelled = errors.New("installation cancelled")

func lockInstallation(id string) (func(), error) {
	digest := sha256.Sum256([]byte(id))
	name := fmt.Sprintf(`Local\NSGoInstaller-%x`, digest[:16])
	handle, _, err := kernel32.NewProc("CreateMutexW").Call(0, 0, ptr(wide(name)))
	if handle == 0 {
		return nil, err
	}
	result, _, _ := kernel32.NewProc("WaitForSingleObject").Call(handle, 0)
	if result != 0 && result != 0x80 {
		syscall.CloseHandle(syscall.Handle(handle))
		return nil, errors.New("another installer for this app is running")
	}
	return func() { kernel32.NewProc("ReleaseMutex").Call(handle); syscall.CloseHandle(syscall.Handle(handle)) }, nil
}

// Run is the standalone program's entry point. Installation runs as the user and changes only HKCU, its selected file list and the user's app shortcuts/PATH. Only a folder the user chose and may not write to needs an administrator, for grantDirectory alone.
func Run(m Manifest) int {
	o, err := arguments(os.Args[1:], rawCommandLine())
	if err == nil {
		err = m.Validate()
	}
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		if !o.silent {
			showFailure(m.Name, err)
		}
		return 1
	}
	if o.grantFolder != "" && !m.Uninstall {
		return runGrant(m, o.grantFolder, o.grantUser)
	}
	code := 0
	err = withCOM(func() error {
		language, _, _ := kernel32.NewProc("GetUserDefaultUILanguage").Call()
		if o.language != 0 {
			language = uintptr(o.language)
		}
		w := installerWords(m, uint16(language))
		shown := m
		shown.Name = displayName(m, uint16(language)) // Presentation never changes the stable install/shortcut name.

		self, err := os.Executable()
		if err != nil {
			return err
		}
		if m.Uninstall && o.uninstallFrom == "" {
			if o.directory != "" || o.relaunch || o.winget != "" {
				return errors.New("the uninstaller does not take installation options")
			}
			err := temporaryUninstaller(self, filepath.Dir(self), o.silent, o.language)
			if exit, ok := errors.AsType[*exec.ExitError](err); ok {
				code = exit.ExitCode()
				return nil
			}
			return err
		}
		if !m.Uninstall && o.uninstallFrom != "" {
			return errors.New("this is an installer, not an uninstaller")
		}
		unlock, err := lockInstallation(m.ID)
		if err != nil {
			return err
		}
		defer unlock()
		dir := o.uninstallFrom
		if m.Uninstall {
			if !strings.HasPrefix(filepath.Base(filepath.Dir(self)), "nsgo-uninstall-") || dir == "" {
				return errors.New("the uninstaller runs from its temporary copy")
			}
			// An uninstaller left in a folder an upgrade moved from removes its own files alone: the registrations, shortcuts and Path belong to the installation InstallLocation names, by a later build or an explicit /D.
			registered := sameDirectory(readString(m.UninstallKey(), "InstallLocation"), dir)
			removeInstalled := false
			defer func() {
				installed := ""
				if removeInstalled {
					installed = retireUninstaller(dir)
				}
				removeTemporaryUninstaller(self, installed, m.ID)
			}()
			if !o.silent {
				ok, err := confirmUninstall(shown, dir, w)
				if err != nil {
					return err
				}
				if !ok {
					return nil
				}
			}
			operation := func(_ func(uint64, uint64)) error {
				if err := stopApp(shown, dir, w, o.silent); err != nil {
					return err
				}
				if registered {
					runBeforeUninstall(m, dir) // else the app lives on elsewhere, and what the command undoes is its
				}
				if err := removeLoginEntry(m, dir); err != nil {
					return err
				}
				if !registered {
					return RemoveFiles(dir, m, true)
				}
				if err := removeAppData(os.Getenv("APPDATA"), m); err != nil {
					return err
				}
				if err := removeCacheData(os.Getenv("LOCALAPPDATA"), m); err != nil {
					return err
				}
				if err := shortcuts(m, dir, false, true); err != nil {
					return err
				}
				if owned := readString(m.UninstallKey(), pathOwnedValue); owned != "" {
					if _, err := updatePath(owned, true); err != nil {
						return err
					}
				}
				if err := removeDeclarations(m); err != nil {
					return err
				}
				recorded := readInstalledRecord(m)
				if err := RemoveInstalled(dir, m, recorded, true); err != nil {
					return err
				}
				return deleteTree(m.UninstallKey())
			}
			if o.silent {
				err = operation(nil)
			} else {
				err = runProgress(shown, w, operation)
			}
			if err == nil {
				removeInstalled = true
			}
			return err
		}
		awaitUpdatingApp()
		payload, closer, err := OpenPayload(self)
		if err != nil {
			return err
		}
		defer closer.Close()
		dir, err = installationDirectory(m, o.directory)
		if err != nil {
			return err
		}
		desktop := false
		if o.silent {
			if err := checkWritable(dir); err != nil {
				return err
			}
		} else {
			chosen := dir
			confirm := func() (string, bool, error) {
				var ok bool
				var err error
				chosen, desktop, ok, err = confirmInstall(shown, m.Name, chosen, desktop, w)
				if err != nil || !ok {
					return "", false, err
				}
				chosen, err = installationDirectory(m, chosen)
				return chosen, true, err
			}
			var ok bool
			dir, ok, err = chooseFolder(confirm, checkWritable, func(dir string, reason error) (folderChoice, error) {
				return showDenied(shown, dir, reason, w)
			})
			if err != nil {
				return err
			}
			if !ok {
				return nil
			}
		}
		operation := func(progress func(uint64, uint64)) error {
			if err := stopApp(shown, dir, w, o.silent); err != nil {
				return err
			}
			previousLocation := readString(m.UninstallKey(), "InstallLocation")
			var previousRecord InstalledRecord
			if sameDirectory(previousLocation, dir) {
				previousRecord = readInstalledRecord(m)
			}
			if err := Extract(dir, m, payload, progress); err != nil {
				return err
			}
			if sameDirectory(previousLocation, dir) {
				if err := RemoveDroppedFiles(dir, previousRecord, m); err != nil {
					return err
				}
			}
			if err := RemoveLegacyUpdater(dir, m); err != nil {
				return err
			}
			if err := registerDeclarations(m, dir, openWithLabel(m, uint16(language))); err != nil {
				return err
			}
			if err := shortcuts(m, dir, desktop, false); err != nil {
				return err
			}
			// The folder an installer put on the user's Path, NSIS's installers included, comes off when this version puts none there or installs elsewhere; a folder the user had there stays theirs.
			owned := readString(m.UninstallKey(), pathOwnedValue)
			if owned != "" && (!m.Command || !sameDirectory(owned, dir)) {
				if _, err := updatePath(owned, true); err != nil {
					return err
				}
				owned = ""
			}
			if m.Command {
				changed, err := updatePath(dir, false)
				if err != nil {
					return err
				}
				if changed {
					owned = dir
				}
			}
			// An update over winget's installation, by the app or by the user, leaves it winget's.
			winget := o.winget
			if winget == "" && sameDirectory(previousLocation, dir) {
				winget = readString(m.UninstallKey(), wingetPackageValue)
			}
			return registerUninstall(m, dir, owned, winget)
		}
		if o.silent {
			err = operation(nil)
		} else {
			err = runProgress(shown, w, operation)
		}
		if err != nil {
			return err
		}
		return finishInstall(o.silent, o.relaunch,
			func(open func() error) error { return showFinished(shown, w, open) },
			func(allowForeground bool) error { return startInstalledApp(dir, m.Exe, allowForeground) },
		)
	})
	if errors.Is(err, errCancelled) {
		return 0
	}
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		if !o.silent {
			showFailure(m.Name, err)
		}
		return 1
	}
	return code
}
func startInstalledApp(dir, exe string, allowForeground bool) error {
	command := exec.Command(filepath.Join(dir, exe))
	command.Dir = dir
	if err := command.Start(); err != nil {
		return err
	}
	if allowForeground {
		allow := user32.NewProc("AllowSetForegroundWindow")
		allowSetForeground(command.Process.Pid, func(id uint32) bool {
			ok, _, _ := allow.Call(uintptr(id))
			return ok != 0
		})
	}
	command.Process.Release()
	return nil
}

// restartAfter names the app's process that started this setup to update itself as it exits, which waits for it before closing the app's processes, as the app's own restart does (internal/restart).
const restartAfter = "NSGO_RESTART_AFTER"

// awaitUpdatingApp waits, at most 10 seconds, for the app that started this setup to update itself to exit, so it finishes quitting rather than being ended.
func awaitUpdatingApp() {
	pid, err := strconv.ParseUint(os.Getenv(restartAfter), 10, 32)
	os.Unsetenv(restartAfter)
	if err != nil {
		return
	}
	h, err := syscall.OpenProcess(syscall.SYNCHRONIZE, false, uint32(pid))
	if err != nil {
		return
	}
	defer syscall.CloseHandle(h)
	syscall.WaitForSingleObject(h, 10_000)
}

func stopApp(m Manifest, dir string, w dialogWords, silent bool) error {
	processes, err := installedProcesses(dir)
	if err != nil {
		return err
	}
	if len(processes) == 0 {
		return nil
	}
	if !silent && !confirmRunning(m, w) {
		return errCancelled
	}
	return closeInstalledProcesses(processes, dir)
}

func rawCommandLine() string {
	p := syscall.GetCommandLine()
	if p == nil {
		return ""
	}
	n, _, _ := kernel32.NewProc("lstrlenW").Call(ptr(p))
	return syscall.UTF16ToString(unsafe.Slice(p, int(n)))
}
