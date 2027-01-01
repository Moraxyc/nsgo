//go:build linux && !android

package linux

import (
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"syscall"

	"github.com/nsgo-dev/nsgo/internal/driver"
)

type linuxRemovableFS struct {
	mountInfoPath string
	sysBlockDir   string
	byLabelDir    string
	byUUIDDir     string
	evalSymlinks  func(string) (string, error)
	readlink      func(string) (string, error)
}

var defaultLinuxRemovableFS = linuxRemovableFS{
	mountInfoPath: "/proc/self/mountinfo",
	sysBlockDir:   "/sys/block",
	byLabelDir:    "/dev/disk/by-label",
	byUUIDDir:     "/dev/disk/by-uuid",
	evalSymlinks:  filepath.EvalSymlinks,
	readlink:      os.Readlink,
}

type removableStorageWatcher struct{}

// WatchRemovableStorage reads currently mounted removable/USB block volumes
// from /proc/self/mountinfo and /sys/block, and watches /proc/self/mountinfo
// via epoll (EPOLLPRI) for mount and unmount events.
func (removableStorageWatcher) WatchRemovableStorage(changed func(driver.RemovableStorage)) (driver.RemovableStorage, func()) {
	initial := defaultLinuxRemovableFS.read()
	mountFD, err := syscall.Open(defaultLinuxRemovableFS.mountInfoPath, syscall.O_RDONLY|syscall.O_CLOEXEC, 0)
	if err != nil {
		return initial, nil
	}
	var wake [2]int
	if err := syscall.Pipe2(wake[:], syscall.O_CLOEXEC|syscall.O_NONBLOCK); err != nil {
		syscall.Close(mountFD)
		return initial, nil
	}
	epfd, err := syscall.EpollCreate1(syscall.EPOLL_CLOEXEC)
	if err != nil {
		syscall.Close(mountFD)
		syscall.Close(wake[0])
		syscall.Close(wake[1])
		return initial, nil
	}
	if err := syscall.EpollCtl(epfd, syscall.EPOLL_CTL_ADD, mountFD, &syscall.EpollEvent{
		Events: syscall.EPOLLPRI | syscall.EPOLLERR,
		Fd:     int32(mountFD),
	}); err != nil {
		syscall.Close(epfd)
		syscall.Close(mountFD)
		syscall.Close(wake[0])
		syscall.Close(wake[1])
		return initial, nil
	}
	if err := syscall.EpollCtl(epfd, syscall.EPOLL_CTL_ADD, wake[0], &syscall.EpollEvent{
		Events: syscall.EPOLLIN,
		Fd:     int32(wake[0]),
	}); err != nil {
		syscall.Close(epfd)
		syscall.Close(mountFD)
		syscall.Close(wake[0])
		syscall.Close(wake[1])
		return initial, nil
	}

	done := make(chan struct{})
	go func() {
		defer func() {
			syscall.Close(epfd)
			syscall.Close(mountFD)
			syscall.Close(wake[0])
			close(done)
		}()
		last := initial
		var events [4]syscall.EpollEvent
		for {
			n, err := syscall.EpollWait(epfd, events[:], -1)
			if err != nil {
				if err == syscall.EINTR {
					continue
				}
				return
			}
			for i := range n {
				if int(events[i].Fd) == wake[0] {
					return
				}
			}
			next := defaultLinuxRemovableFS.read()
			if !next.Equal(last) {
				last = next
				if changed != nil {
					changed(next)
				}
			}
		}
	}()

	var stopOnce sync.Once
	stop := func() {
		stopOnce.Do(func() {
			_, _ = syscall.Write(wake[1], []byte{1})
			<-done
			syscall.Close(wake[1])
		})
	}
	return initial, stop
}

func (f linuxRemovableFS) read() driver.RemovableStorage {
	data, err := os.ReadFile(f.mountInfoPath)
	if err != nil {
		return driver.RemovableStorage{Supported: true}
	}
	labels := f.indexDiskLinks(f.byLabelDir, unescapeUdevLabel)
	uuids := f.indexDiskLinks(f.byUUIDDir, func(s string) string { return s })
	var volumes []driver.RemovableStorageVolume
	for line := range strings.SplitSeq(string(data), "\n") {
		mountPoint, fsType, source, readOnly, ok := parseMountInfoLine(line)
		if !ok || mountPoint == "" || mountPoint == "/" || !strings.HasPrefix(source, "/dev/") {
			continue
		}
		if isPseudoFSType(fsType) {
			continue
		}
		resolved := source
		if f.evalSymlinks != nil {
			if p, err := f.evalSymlinks(source); err == nil && p != "" {
				resolved = p
			}
		}
		base := baseBlockDevice(filepath.Base(resolved))
		if base == "" || !f.isRemovableOrUSB(base) {
			continue
		}
		name := labels[resolved]
		if name == "" {
			name = filepath.Base(mountPoint)
		}
		id := uuids[resolved]
		if id == "" {
			id = mountPoint
		}
		volumes = append(volumes, driver.RemovableStorageVolume{
			ID:       id,
			Name:     name,
			Path:     mountPoint,
			ReadOnly: readOnly,
		})
	}
	return (driver.RemovableStorage{Supported: true, Volumes: volumes}).Normalize()
}

func (f linuxRemovableFS) isRemovableOrUSB(base string) bool {
	if raw, err := os.ReadFile(filepath.Join(f.sysBlockDir, base, "removable")); err == nil {
		if strings.TrimSpace(string(raw)) == "1" {
			return true
		}
	}
	if f.readlink != nil {
		if target, err := f.readlink(filepath.Join(f.sysBlockDir, base)); err == nil {
			if strings.Contains(target, "/usb") {
				return true
			}
		}
	}
	return false
}

func (f linuxRemovableFS) indexDiskLinks(dir string, format func(string) string) map[string]string {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil
	}
	out := make(map[string]string, len(entries))
	for _, entry := range entries {
		full := filepath.Join(dir, entry.Name())
		resolved := full
		if f.evalSymlinks != nil {
			if p, err := f.evalSymlinks(full); err == nil && p != "" {
				resolved = p
			}
		}
		out[resolved] = format(entry.Name())
	}
	return out
}

// parseMountInfoLine parses one line of /proc/self/mountinfo.
func parseMountInfoLine(line string) (mountPoint, fsType, source string, readOnly, ok bool) {
	line = strings.TrimSpace(line)
	if line == "" {
		return "", "", "", false, false
	}
	fields := strings.Fields(line)
	sep := slices.Index(fields, "-")
	if sep < 6 || sep+3 >= len(fields) {
		return "", "", "", false, false
	}
	mountPoint = unescapeMountField(fields[4])
	mountOpts := fields[5]
	fsType = fields[sep+1]
	source = unescapeMountField(fields[sep+2])
	superOpts := fields[sep+3]
	readOnly = hasMountOption(mountOpts, "ro") || hasMountOption(superOpts, "ro")
	return mountPoint, fsType, source, readOnly, true
}

func hasMountOption(opts, target string) bool {
	for opt := range strings.SplitSeq(opts, ",") {
		if opt == target {
			return true
		}
	}
	return false
}

func isPseudoFSType(fsType string) bool {
	switch fsType {
	case "autofs", "cgroup", "cgroup2", "debugfs", "devpts", "devtmpfs",
		"efivarfs", "fuse.portal", "hugetlbfs", "mqueue", "overlay",
		"proc", "pstore", "securityfs", "squashfs", "sysfs", "tmpfs", "tracefs":
		return true
	}
	return false
}

// baseBlockDevice maps a Linux partition device basename ("sdb1", "mmcblk0p1",
// "nvme0n1p2") to its parent /sys/block directory name ("sdb", "mmcblk0",
// "nvme0n1").
func baseBlockDevice(dev string) string {
	if dev == "" {
		return ""
	}
	if strings.HasPrefix(dev, "mmcblk") || strings.HasPrefix(dev, "nvme") || strings.HasPrefix(dev, "loop") {
		if idx := strings.LastIndexByte(dev, 'p'); idx > 0 && isAllDigits(dev[idx+1:]) {
			return dev[:idx]
		}
		return dev
	}
	end := len(dev)
	for end > 0 && dev[end-1] >= '0' && dev[end-1] <= '9' {
		end--
	}
	if end == 0 {
		return dev
	}
	return dev[:end]
}

func isAllDigits(s string) bool {
	if s == "" {
		return false
	}
	for i := range len(s) {
		if s[i] < '0' || s[i] > '9' {
			return false
		}
	}
	return true
}

func unescapeMountField(s string) string {
	if !strings.ContainsRune(s, '\\') {
		return s
	}
	var b strings.Builder
	b.Grow(len(s))
	for i := 0; i < len(s); {
		if s[i] == '\\' && i+3 < len(s) {
			if v, err := strconv.ParseUint(s[i+1:i+4], 8, 8); err == nil {
				b.WriteByte(byte(v))
				i += 4
				continue
			}
		}
		b.WriteByte(s[i])
		i++
	}
	return b.String()
}

func unescapeUdevLabel(s string) string {
	if !strings.Contains(s, `\x`) {
		return s
	}
	var b strings.Builder
	b.Grow(len(s))
	for i := 0; i < len(s); {
		if s[i] == '\\' && i+3 < len(s) && s[i+1] == 'x' {
			if v, err := strconv.ParseUint(s[i+2:i+4], 16, 8); err == nil {
				b.WriteByte(byte(v))
				i += 4
				continue
			}
		}
		b.WriteByte(s[i])
		i++
	}
	return b.String()
}
