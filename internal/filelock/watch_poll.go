package filelock

import (
	"io/fs"
	"os"
	"path/filepath"
	"sync"
	"time"
)

const pollWatchInterval = 100 * time.Millisecond

type pollFileSnap struct {
	exists  bool
	info    fs.FileInfo
	size    int64
	modTime time.Time
}

func statPollSnap(path string) pollFileSnap {
	info, err := os.Stat(path)
	if err != nil {
		return pollFileSnap{}
	}
	return pollFileSnap{
		exists:  true,
		info:    info,
		size:    info.Size(),
		modTime: info.ModTime(),
	}
}

func (a pollFileSnap) equal(b pollFileSnap) bool {
	if a.exists != b.exists {
		return false
	}
	if !a.exists {
		return true
	}
	return os.SameFile(a.info, b.info) && a.size == b.size && a.modTime.Equal(b.modTime)
}

// watchFilesPoll is a low-overhead os.Stat fallback used only when the OS
// directory watcher cannot be created (for example when Linux's per-user
// fs.inotify.max_user_instances limit is exhausted). It holds no open file
// descriptors and stops promptly when stop is called.
func watchFilesPoll(dir string, names []string, onChange func()) func() {
	paths := make([]string, len(names))
	snaps := make([]pollFileSnap, len(names))
	for i, name := range names {
		p := filepath.Join(dir, name)
		paths[i] = p
		snaps[i] = statPollSnap(p)
	}

	stopCh := make(chan struct{})
	done := make(chan struct{})
	go func() {
		defer close(done)
		ticker := time.NewTicker(pollWatchInterval)
		defer ticker.Stop()
		for {
			select {
			case <-stopCh:
				return
			case <-ticker.C:
				changed := false
				for i, p := range paths {
					cur := statPollSnap(p)
					if !snaps[i].equal(cur) {
						snaps[i] = cur
						changed = true
					}
				}
				if changed {
					onChange()
				}
			}
		}
	}()

	return sync.OnceFunc(func() {
		close(stopCh)
		<-done
	})
}
