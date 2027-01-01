//go:build linux

package filelock

import (
	"bytes"
	"encoding/binary"
	"errors"
	"os"
	"slices"
	"sync"
	"sync/atomic"
	"syscall"
)

const (
	inotifyTargetMask = syscall.IN_CLOSE_WRITE |
		syscall.IN_MOVED_TO |
		syscall.IN_DELETE |
		syscall.IN_MOVED_FROM |
		syscall.IN_DELETE_SELF |
		syscall.IN_MOVE_SELF

	inotifyAncestorMask = syscall.IN_CREATE |
		syscall.IN_MOVED_TO |
		syscall.IN_DELETE_SELF |
		syscall.IN_MOVE_SELF
)

type linuxWatcher struct {
	id       uint64
	dir      string
	names    []string
	onChange func()

	// Protected by linuxMux.mu.
	wd       int
	curDir   string
	isTarget bool
	nextComp string

	cbMu    sync.Mutex
	stopped atomic.Bool
}

type linuxInotifyMux struct {
	mu       sync.Mutex
	nextID   uint64
	f        *os.File
	raw      syscall.RawConn
	done     chan struct{}
	watchers map[uint64]*linuxWatcher
	byWD     map[int]map[uint64]*linuxWatcher
}

var linuxMux linuxInotifyMux

func watchFiles(dir string, names []string, onChange func()) (func(), error) {
	stop, err := linuxMux.add(dir, names, onChange)
	if err != nil {
		if errors.Is(err, syscall.EMFILE) || errors.Is(err, syscall.ENFILE) || errors.Is(err, syscall.ENOSPC) {
			return watchFilesPoll(dir, names, onChange), nil
		}
		return func() {}, err
	}
	return stop, nil
}

func (m *linuxInotifyMux) add(dir string, names []string, onChange func()) (func(), error) {
	m.mu.Lock()
	if m.f == nil {
		fd, err := syscall.InotifyInit1(syscall.IN_CLOEXEC | syscall.IN_NONBLOCK)
		if err != nil {
			m.mu.Unlock()
			return func() {}, err
		}
		f := os.NewFile(uintptr(fd), "filelock-inotify")
		raw, err := f.SyscallConn()
		if err != nil {
			_ = f.Close()
			m.mu.Unlock()
			return func() {}, err
		}
		m.f = f
		m.raw = raw
		m.done = make(chan struct{})
		m.watchers = map[uint64]*linuxWatcher{}
		m.byWD = map[int]map[uint64]*linuxWatcher{}
		go m.loop(f, m.done)
	}

	m.nextID++
	w := &linuxWatcher{
		id:       m.nextID,
		dir:      dir,
		names:    names,
		onChange: onChange,
		wd:       -1,
	}
	m.watchers[w.id] = w
	if err := m.attachLocked(w); err != nil {
		delete(m.watchers, w.id)
		var closeFile *os.File
		var waitDone chan struct{}
		if len(m.watchers) == 0 {
			closeFile, waitDone = m.resetLocked()
		}
		m.mu.Unlock()
		if closeFile != nil {
			_ = closeFile.Close()
			<-waitDone
		}
		return func() {}, err
	}
	m.mu.Unlock()

	return sync.OnceFunc(func() {
		m.remove(w.id)
	}), nil
}

func (m *linuxInotifyMux) resetLocked() (*os.File, chan struct{}) {
	f, done := m.f, m.done
	m.f = nil
	m.raw = nil
	m.done = nil
	m.watchers = nil
	m.byWD = nil
	return f, done
}

func (m *linuxInotifyMux) addWatchLocked(path string, mask uint32) (int, error) {
	var wd int
	var werr error
	if cerr := m.raw.Control(func(fd uintptr) {
		wd, werr = syscall.InotifyAddWatch(int(fd), path, mask)
	}); cerr != nil {
		return -1, cerr
	}
	return wd, werr
}

func (m *linuxInotifyMux) maskForDirLocked(dir string, extraTarget bool) uint32 {
	var mask uint32
	if extraTarget {
		mask |= inotifyTargetMask
	} else {
		mask |= inotifyAncestorMask
	}
	for _, other := range m.watchers {
		if other.wd >= 0 && other.curDir == dir {
			if other.isTarget {
				mask |= inotifyTargetMask
			} else {
				mask |= inotifyAncestorMask
			}
		}
	}
	return mask
}

func (m *linuxInotifyMux) rmWatchLocked(wd int) {
	if wd < 0 || m.raw == nil {
		return
	}
	_ = m.raw.Control(func(fd uintptr) {
		_, _ = syscall.InotifyRmWatch(int(fd), uint32(wd))
	})
}

func (m *linuxInotifyMux) detachWDLocked(w *linuxWatcher, removeFromKernel bool) {
	if w.wd < 0 {
		return
	}
	oldWD := w.wd
	w.wd = -1
	if set := m.byWD[oldWD]; set != nil {
		delete(set, w.id)
		if len(set) == 0 {
			delete(m.byWD, oldWD)
			if removeFromKernel {
				m.rmWatchLocked(oldWD)
			}
		}
	}
}

func (m *linuxInotifyMux) attachLocked(w *linuxWatcher) error {
	for {
		wdir, target, next, err := watchTarget(w.dir)
		if err != nil {
			return err
		}
		if w.wd >= 0 && wdir == w.curDir && target == w.isTarget {
			w.nextComp = next
			return nil
		}
		newWD, err := m.addWatchLocked(wdir, m.maskForDirLocked(wdir, target))
		if err != nil {
			return err
		}
		oldWD := w.wd
		if oldWD != newWD {
			m.detachWDLocked(w, true)
			w.wd = newWD
			set := m.byWD[newWD]
			if set == nil {
				set = map[uint64]*linuxWatcher{}
				m.byWD[newWD] = set
			}
			set[w.id] = w
		}
		w.curDir = wdir
		w.isTarget = target
		w.nextComp = next
		if target {
			return nil
		}
		// Re-check once after arming an ancestor watch so a child created
		// concurrently with InotifyAddWatch is never missed.
		wdir2, target2, next2, err2 := watchTarget(w.dir)
		if err2 != nil || (wdir2 == w.curDir && target2 == w.isTarget) {
			if err2 == nil {
				w.nextComp = next2
			}
			return nil
		}
	}
}

func (m *linuxInotifyMux) remove(id uint64) {
	m.mu.Lock()
	w := m.watchers[id]
	if w == nil {
		m.mu.Unlock()
		return
	}
	w.stopped.Store(true)
	delete(m.watchers, id)
	m.detachWDLocked(w, true)
	var closeFile *os.File
	var waitDone chan struct{}
	if len(m.watchers) == 0 {
		closeFile, waitDone = m.resetLocked()
	}
	m.mu.Unlock()

	if closeFile != nil {
		_ = closeFile.Close()
		<-waitDone
	}
	// Wait for any in-flight onChange callback for this watcher to finish.
	w.cbMu.Lock()
	w.cbMu.Unlock()
}

func (m *linuxInotifyMux) loop(f *os.File, done chan struct{}) {
	defer close(done)
	buf := make([]byte, 4096)
	for {
		n, err := f.Read(buf)
		if n > 0 {
			m.dispatch(f, buf[:n])
		}
		if err != nil {
			return
		}
	}
}

func (m *linuxInotifyMux) dispatch(f *os.File, buf []byte) {
	m.mu.Lock()
	if m.f != f {
		m.mu.Unlock()
		return
	}
	notifySet := map[uint64]*linuxWatcher{}
	for len(buf) >= inotifyEventHeaderSize {
		wd := int(int32(binary.NativeEndian.Uint32(buf[0:4])))
		mask := binary.NativeEndian.Uint32(buf[4:8])
		nameLen := int(binary.NativeEndian.Uint32(buf[12:16]))
		if nameLen < 0 || inotifyEventHeaderSize+nameLen > len(buf) {
			break
		}
		raw := buf[inotifyEventHeaderSize : inotifyEventHeaderSize+nameLen]
		entry, _, _ := bytes.Cut(raw, []byte{0})
		name := string(entry)
		buf = buf[inotifyEventHeaderSize+nameLen:]

		if mask&inotifyQOverflow != 0 {
			for _, w := range m.watchers {
				if w.isTarget {
					notifySet[w.id] = w
					continue
				}
				if err := m.attachLocked(w); err == nil && w.isTarget {
					notifySet[w.id] = w
				}
			}
			continue
		}

		set := m.byWD[wd]
		if len(set) == 0 {
			continue
		}
		// Snapshot because attachLocked may move watchers to another wd.
		ws := make([]*linuxWatcher, 0, len(set))
		for _, w := range set {
			ws = append(ws, w)
		}
		selfGone := mask&(inotifyDeleteSelf|inotifyMoveSelf|inotifyIgnored) != 0
		for _, w := range ws {
			if w.wd != wd {
				continue
			}
			if w.isTarget {
				if selfGone {
					m.detachWDLocked(w, false)
					w.curDir = ""
					w.isTarget = false
					_ = m.attachLocked(w)
					notifySet[w.id] = w
				} else if name != "" && slices.Contains(w.names, name) {
					notifySet[w.id] = w
				}
			} else if selfGone || (name != "" && name == w.nextComp) {
				if selfGone {
					m.detachWDLocked(w, false)
					w.curDir = ""
				}
				if err := m.attachLocked(w); err == nil && w.isTarget {
					notifySet[w.id] = w
				}
			}
		}
	}
	var toNotify []*linuxWatcher
	for _, w := range notifySet {
		toNotify = append(toNotify, w)
	}
	m.mu.Unlock()

	for _, w := range toNotify {
		w.cbMu.Lock()
		if !w.stopped.Load() {
			w.onChange()
		}
		w.cbMu.Unlock()
	}
}
