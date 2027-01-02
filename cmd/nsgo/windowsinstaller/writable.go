package windowsinstaller

import (
	"crypto/rand"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"time"
)

// Windows' codes for the folders grantDirectory refuses.
const (
	errorGeneralFailure = syscall.Errno(31)
	errorDirNotEmpty    = syscall.Errno(145)
	errorDirectory      = syscall.Errno(267)
)

// folderError names the chosen folder and why it cannot be installed into, rather than the parent or the temporary file the failing call was about.
func folderError(dir string, err error) error {
	if path, ok := errors.AsType[*fs.PathError](err); ok {
		err = path.Err
	}
	return &fs.PathError{Op: "cannot install into", Path: dir, Err: err}
}

// checkWritable creates dir and reports why this account cannot add files to it, before anything of an installation changes. A folder it created and cannot use goes again.
func checkWritable(dir string) error {
	_, statErr := os.Lstat(dir)
	root, err := openDestination(dir)
	if err == nil {
		name := ".nsgo-write-" + rand.Text()
		var file *os.File
		if file, err = root.OpenFile(name, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600); err == nil {
			file.Close()
			err = waitWhileBusy(time.Now().Add(busyTimeout), func() error { return root.Remove(name) })
		}
		root.Close()
		if err != nil && os.IsNotExist(statErr) {
			os.Remove(dir)
		}
	}
	if err != nil {
		return folderError(dir, err)
	}
	return nil
}

// folderChoice is the user's answer when their account may not write to the folder they chose.
type folderChoice int

const (
	cancelFolder  folderChoice = iota
	anotherFolder              // back to the install dialog
	grantedFolder              // an administrator gave the account the folder
)

// chooseFolder asks where to install until the account can write there. Only missing permissions have a remedy to offer; any other failure, such as a missing drive, ends the setup with its reason.
func chooseFolder(confirm func() (dir string, ok bool, err error), check func(string) error, denied func(dir string, err error) (folderChoice, error)) (string, bool, error) {
	for {
		dir, ok, err := confirm()
		if err != nil || !ok {
			return "", false, err
		}
		err = check(dir)
		if err == nil {
			return dir, true, nil
		}
		if !errors.Is(err, fs.ErrPermission) {
			return "", false, err
		}
		choice, err := denied(dir, err)
		switch {
		case err != nil:
			return "", false, err
		case choice == cancelFolder:
			return "", false, nil
		case choice == grantedFolder:
			return dir, true, check(dir)
		}
	}
}

// grantDirectory is all the setup does with administrator rights: it creates dir and lets grant give the user's account the right to change what is in it, so that the installation, its updates and its uninstaller run as the user. It refuses a link and a folder that holds anything but this app, whose files the account must not gain.
func grantDirectory(dir, exe string, grant func(string) error) error {
	if !filepath.IsAbs(dir) || filepath.Clean(dir) != dir || filepath.Dir(dir) == dir {
		return errorDirectory
	}
	info, err := os.Lstat(dir)
	switch {
	case os.IsNotExist(err):
		if err := os.MkdirAll(dir, 0755); err != nil {
			return err
		}
	case err != nil:
		return err
	case info.Mode().Type() != fs.ModeDir:
		return errorDirectory
	default:
		entries, err := os.ReadDir(dir)
		if err != nil {
			return err
		}
		ours := len(entries) == 0
		for _, entry := range entries {
			ours = ours || strings.EqualFold(entry.Name(), exe)
		}
		if !ours {
			return errorDirNotEmpty
		}
	}
	return grant(dir)
}

// validSID reports whether sid is a security identifier, such as S-1-5-21-1-2-3-1001, and so nothing else icacls would read.
func validSID(sid string) bool {
	rest, ok := strings.CutPrefix(sid, "S-1-")
	return ok && rest != "" && strings.Trim(rest, "0123456789-") == ""
}
