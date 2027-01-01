package filelock

import (
	"bytes"
	"encoding/binary"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"unicode/utf16"
)

// WatchFiles watches dir for changes to any of the named files (such as
// storage.json and storage.log), calling onChange whenever one may have been
// created, modified, replaced, or removed. If dir does not exist yet, it
// watches the nearest existing ancestor until dir appears and switches to dir.
// Calling the returned stop function stops watching and waits for background
// work to finish. On targets without OS file watching, WatchFiles returns a
// no-op stop function and errors.ErrUnsupported.
func WatchFiles(dir string, names []string, onChange func()) (stop func(), err error) {
	if dir == "" || onChange == nil {
		return func() {}, nil
	}
	dir = filepath.Clean(dir)
	return watchFiles(dir, slices.Clone(names), onChange)
}

// watchTarget resolves which directory to watch for target dir: dir itself
// when it exists as a directory, or otherwise the nearest existing ancestor
// directory along with the next path component below it.
func watchTarget(dir string) (watchDir string, isTarget bool, nextComponent string, err error) {
	if fi, statErr := os.Stat(dir); statErr == nil && fi.IsDir() {
		return dir, true, "", nil
	}
	cur := dir
	for {
		parent := filepath.Dir(cur)
		if parent == cur {
			return "", false, "", fs.ErrNotExist
		}
		if fi, statErr := os.Stat(parent); statErr == nil && fi.IsDir() {
			return parent, false, filepath.Base(cur), nil
		}
		cur = parent
	}
}

const (
	inotifyEventHeaderSize = 16
	inotifyDeleteSelf      = 0x0400
	inotifyMoveSelf        = 0x0800
	inotifyQOverflow       = 0x4000
	inotifyIgnored         = 0x8000
)

// parseInotifyEvents inspects raw Linux inotify_event records read from an
// inotify descriptor watching curWD. It reports whether any event for curWD
// matched one of names, whether the kernel event queue overflowed, or whether
// curWD itself was removed, moved, or ignored.
func parseInotifyEvents(buf []byte, curWD int, names ...string) (matched, overflow, selfGone bool) {
	for len(buf) >= inotifyEventHeaderSize {
		wd := int(int32(binary.NativeEndian.Uint32(buf[0:4])))
		mask := binary.NativeEndian.Uint32(buf[4:8])
		nameLen := int(binary.NativeEndian.Uint32(buf[12:16]))
		if nameLen < 0 || inotifyEventHeaderSize+nameLen > len(buf) {
			break
		}
		if mask&inotifyQOverflow != 0 {
			overflow = true
		}
		if wd == curWD {
			if mask&(inotifyDeleteSelf|inotifyMoveSelf|inotifyIgnored) != 0 {
				selfGone = true
			}
			raw := buf[inotifyEventHeaderSize : inotifyEventHeaderSize+nameLen]
			entry, _, _ := bytes.Cut(raw, []byte{0})
			if len(entry) > 0 && slices.Contains(names, string(entry)) {
				matched = true
			}
		}
		buf = buf[inotifyEventHeaderSize+nameLen:]
	}
	return matched, overflow, selfGone
}

const winNotifyHeaderSize = 12

// parseWinNotifyInfo inspects raw Windows FILE_NOTIFY_INFORMATION records and
// reports whether any record targets one of names (case-insensitively).
func parseWinNotifyInfo(buf []byte, names ...string) bool {
	for len(buf) >= winNotifyHeaderSize {
		nextOffset := int(binary.LittleEndian.Uint32(buf[0:4]))
		nameLen := int(binary.LittleEndian.Uint32(buf[8:12]))
		if nameLen < 0 || nameLen%2 != 0 || winNotifyHeaderSize+nameLen > len(buf) {
			break
		}
		if nameLen > 0 {
			u16 := make([]uint16, nameLen/2)
			raw := buf[winNotifyHeaderSize : winNotifyHeaderSize+nameLen]
			for i := range u16 {
				u16[i] = binary.LittleEndian.Uint16(raw[2*i : 2*i+2])
			}
			name := string(utf16.Decode(u16))
			for _, want := range names {
				if strings.EqualFold(name, want) {
					return true
				}
			}
		}
		if nextOffset <= 0 || nextOffset > len(buf) {
			break
		}
		buf = buf[nextOffset:]
	}
	return false
}
