//go:build darwin || freebsd || netbsd || openbsd || dragonfly

package filelock

import (
	"errors"
	"os"
	"path/filepath"
	"sync"
	"syscall"
)

const kqueueVnodeFlags = syscall.NOTE_WRITE |
	syscall.NOTE_EXTEND |
	syscall.NOTE_ATTRIB |
	syscall.NOTE_DELETE |
	syscall.NOTE_RENAME |
	syscall.NOTE_REVOKE

type kqueueFile struct {
	fd  int
	dev uint64
	ino uint64
}

func watchFiles(dir string, names []string, onChange func()) (func(), error) {
	stop, err := watchFilesKqueue(dir, names, onChange)
	if err != nil {
		if errors.Is(err, syscall.EMFILE) || errors.Is(err, syscall.ENFILE) || errors.Is(err, syscall.ENOMEM) {
			return watchFilesPoll(dir, names, onChange), nil
		}
		return func() {}, err
	}
	return stop, nil
}

func watchFilesKqueue(dir string, names []string, onChange func()) (func(), error) {
	kq, err := syscall.Kqueue()
	if err != nil {
		return func() {}, err
	}
	syscall.CloseOnExec(kq)

	pipeR, pipeW, err := os.Pipe()
	if err != nil {
		_ = syscall.Close(kq)
		return func() {}, err
	}

	var pipeEv [1]syscall.Kevent_t
	syscall.SetKevent(&pipeEv[0], int(pipeR.Fd()), syscall.EVFILT_READ, syscall.EV_ADD|syscall.EV_CLEAR)
	if _, err := syscall.Kevent(kq, pipeEv[:], nil, nil); err != nil {
		_ = pipeR.Close()
		_ = pipeW.Close()
		_ = syscall.Close(kq)
		return func() {}, err
	}

	dirFD := -1
	var dirDev, dirIno uint64
	isTarget := false
	fileFDs := make(map[string]kqueueFile, len(names))

	registerVnode := func(fd int) error {
		var ev [1]syscall.Kevent_t
		syscall.SetKevent(&ev[0], fd, syscall.EVFILT_VNODE, syscall.EV_ADD|syscall.EV_CLEAR)
		ev[0].Fflags = kqueueVnodeFlags
		_, err := syscall.Kevent(kq, ev[:], nil, nil)
		return err
	}

	closeFiles := func() {
		for k, wf := range fileFDs {
			_ = syscall.Close(wf.fd)
			delete(fileFDs, k)
		}
	}

	syncWatches := func() error {
		for {
			wdir, target, _, err := watchTarget(dir)
			if err != nil {
				if dirFD >= 0 {
					_ = syscall.Close(dirFD)
					dirFD = -1
				}
				closeFiles()
				isTarget = false
				return err
			}

			fd, err := syscall.Open(wdir, kqueueOpenFlags, 0)
			if err != nil {
				return err
			}
			var st syscall.Stat_t
			if err := syscall.Fstat(fd, &st); err != nil {
				_ = syscall.Close(fd)
				return err
			}
			dev, ino := uint64(st.Dev), uint64(st.Ino)
			if dirFD >= 0 && dirDev == dev && dirIno == ino {
				_ = syscall.Close(fd)
			} else {
				if err := registerVnode(fd); err != nil {
					_ = syscall.Close(fd)
					return err
				}
				if dirFD >= 0 {
					_ = syscall.Close(dirFD)
				}
				dirFD, dirDev, dirIno = fd, dev, ino
			}
			isTarget = target

			if !isTarget {
				closeFiles()
				// Re-check once after arming an ancestor watch so a child created
				// concurrently with registerVnode is never missed.
				wdir2, target2, _, err2 := watchTarget(dir)
				if err2 != nil || (wdir2 == wdir && target2 == target) {
					return nil
				}
				continue
			}
			break
		}
		for _, name := range names {
			p := filepath.Join(dir, name)
			ffd, err := syscall.Open(p, kqueueOpenFlags, 0)
			if err != nil {
				if prev, ok := fileFDs[name]; ok {
					_ = syscall.Close(prev.fd)
					delete(fileFDs, name)
				}
				continue
			}
			var fst syscall.Stat_t
			if err := syscall.Fstat(ffd, &fst); err != nil {
				_ = syscall.Close(ffd)
				continue
			}
			fdev, fino := uint64(fst.Dev), uint64(fst.Ino)
			if prev, ok := fileFDs[name]; ok && prev.dev == fdev && prev.ino == fino {
				_ = syscall.Close(ffd)
				continue
			}
			if err := registerVnode(ffd); err != nil {
				_ = syscall.Close(ffd)
				continue
			}
			if prev, ok := fileFDs[name]; ok {
				_ = syscall.Close(prev.fd)
			}
			fileFDs[name] = kqueueFile{fd: ffd, dev: fdev, ino: fino}
		}
		return nil
	}

	if err := syncWatches(); err != nil {
		if dirFD >= 0 {
			_ = syscall.Close(dirFD)
		}
		closeFiles()
		_ = pipeR.Close()
		_ = pipeW.Close()
		_ = syscall.Close(kq)
		return func() {}, err
	}

	done := make(chan struct{})
	go func() {
		defer func() {
			closeFiles()
			if dirFD >= 0 {
				_ = syscall.Close(dirFD)
			}
			_ = syscall.Close(kq)
			_ = pipeR.Close()
			close(done)
		}()

		var events [16]syscall.Kevent_t
		pipeFD := uintptr(pipeR.Fd())
		for {
			n, err := syscall.Kevent(kq, nil, events[:], nil)
			if err != nil {
				if errors.Is(err, syscall.EINTR) {
					continue
				}
				return
			}
			stopRequested := false
			changed := false
			for i := range n {
				if uintptr(events[i].Ident) == pipeFD {
					stopRequested = true
					break
				}
				changed = true
			}
			if stopRequested {
				return
			}
			if changed {
				wasTarget := isTarget
				_ = syncWatches()
				if isTarget || wasTarget {
					onChange()
				}
			}
		}
	}()

	return sync.OnceFunc(func() {
		_ = pipeW.Close()
		<-done
	}), nil
}
