//go:build !nsgo_noupdates

package updates

import (
	"crypto/subtle"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"

	"github.com/nsgo-dev/nsgo/internal/sysdigest"
)

// OldSuffix is what a portable Windows executable's name takes while the version replacing it waits at its own path (ReplaceExecutable); the next launch removes it (RemoveOldExecutable).
const OldSuffix = ".old"

// DirWritable reports whether this process may create files in dir, by creating and removing one, which on Windows also answers what its access control lists allow.
func DirWritable(dir string) bool {
	if dir == "" {
		return false
	}
	f, err := os.CreateTemp(dir, ".nsgo-updater-*")
	if err != nil {
		return false
	}
	name := f.Name()
	f.Close()
	os.Remove(name)
	return true
}

// ReplaceExecutable puts the verified package staged at staged in place of the running executable exe: it copies it beside exe, checking its SHA-256 against expectedSHA256 over the copied bytes, moves exe aside to exe+OldSuffix, which Windows allows of a running program, and moves the copy to exe. A failure removes the copy and leaves exe as it was. The process keeps running from the old file until it restarts the new one at exe's path (internal/restart), and the next launch removes the old one (RemoveOldExecutable).
func ReplaceExecutable(staged, exe, expectedSHA256 string) error {
	want, err := normalizeSHA256Hex(expectedSHA256)
	if err != nil {
		return err
	}
	if exe == "" {
		return errors.New("updater: the app's executable is unknown")
	}
	info, err := os.Stat(exe)
	if err != nil {
		return fmt.Errorf("updater: the running executable: %w", err)
	}
	stagedInfo, err := os.Lstat(staged)
	if err != nil {
		return fmt.Errorf("updater: the staged executable: %w", err)
	}
	if !stagedInfo.Mode().IsRegular() {
		return errors.New("updater: the staged executable is not a regular file")
	}
	src, err := os.Open(staged)
	if err != nil {
		return fmt.Errorf("updater: the staged executable: %w", err)
	}
	defer src.Close()
	tmp, err := os.CreateTemp(filepath.Dir(exe), "."+filepath.Base(exe)+".update-*")
	if err != nil {
		return fmt.Errorf("updater: stage the new executable: %w", err)
	}
	tmpName := tmp.Name()
	done := false
	defer func() {
		if !done {
			os.Remove(tmpName)
		}
	}()
	sum := sysdigest.New()
	_, err = io.Copy(tmp, io.TeeReader(src, sum))
	if err == nil {
		err = tmp.Chmod(info.Mode().Perm() | 0o100)
	}
	if err == nil {
		err = tmp.Sync()
	}
	if cerr := tmp.Close(); err == nil {
		err = cerr
	}
	if err != nil {
		return fmt.Errorf("updater: write the new executable: %w", err)
	}
	if subtle.ConstantTimeCompare(fmt.Appendf(nil, "%x", sum.Sum(nil)), []byte(want)) != 1 {
		return errors.New("updater: the staged executable's SHA-256 differs from the release's")
	}
	old := exe + OldSuffix
	if err := os.Remove(old); err != nil && !errors.Is(err, os.ErrNotExist) {
		return fmt.Errorf("updater: an earlier version still runs from %s: %w", old, err)
	}
	if err := renameFile(exe, old); err != nil {
		return fmt.Errorf("updater: move the running executable aside: %w", err)
	}
	if err := renameFile(tmpName, exe); err != nil {
		if rerr := renameFile(old, exe); rerr != nil {
			return fmt.Errorf("updater: put the new executable in place: %w; restore the old one: %v", err, rerr)
		}
		return fmt.Errorf("updater: put the new executable in place: %w", err)
	}
	done = true
	return nil
}

// RemoveOldExecutable removes the executable an update moved aside from exe (ReplaceExecutable), once the process that ran it has exited; nil when there is none.
func RemoveOldExecutable(exe string) error {
	if exe == "" {
		return nil
	}
	if err := os.Remove(exe + OldSuffix); err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	return nil
}
