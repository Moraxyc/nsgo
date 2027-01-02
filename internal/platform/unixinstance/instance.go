//go:build (linux && !android) || (darwin && !ios)

// Package unixinstance claims one running process per app ID (and optional InstanceKey) on Unix desktop targets using an exclusive flock and a Unix domain socket, handing later launches' files and links to the running instance before starting a second engine.
package unixinstance

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"sync"
	"syscall"
	"time"

	"github.com/nsgo-dev/nsgo/internal/driver"
	"github.com/nsgo-dev/nsgo/internal/engine"
	"github.com/nsgo-dev/nsgo/internal/logging"
)

type unixListener struct {
	file *os.File
}

func listenUnixSocket(path string) (*unixListener, error) {
	fd, err := openUnixSocket()
	if err != nil {
		return nil, err
	}
	if err := syscall.Bind(fd, &syscall.SockaddrUnix{Name: path}); err != nil {
		_ = syscall.Close(fd)
		return nil, err
	}
	if err := syscall.Listen(fd, 16); err != nil {
		_ = syscall.Close(fd)
		return nil, err
	}
	// Mark non-blocking before os.NewFile so Go registers the listener with the
	// runtime netpoller and reference-counts the FD across Accept and Close,
	// preventing a closing serve goroutine from accepting on a reused FD number.
	if err := syscall.SetNonblock(fd, true); err != nil {
		_ = syscall.Close(fd)
		return nil, err
	}
	return &unixListener{file: os.NewFile(uintptr(fd), path)}, nil
}

func openUnixSocket() (int, error) {
	syscall.ForkLock.RLock()
	fd, err := syscall.Socket(syscall.AF_UNIX, syscall.SOCK_STREAM, 0)
	if err == nil {
		syscall.CloseOnExec(fd)
	}
	syscall.ForkLock.RUnlock()
	return fd, err
}

func (l *unixListener) accept() (int, error) {
	rc, err := l.file.SyscallConn()
	if err != nil {
		return -1, err
	}
	var connFD int
	var acceptErr error
	readErr := rc.Read(func(fd uintptr) bool {
		for {
			syscall.ForkLock.RLock()
			nfd, _, err := syscall.Accept(int(fd))
			if err == nil {
				syscall.CloseOnExec(nfd)
			}
			syscall.ForkLock.RUnlock()
			if err == syscall.EINTR {
				continue
			}
			if err == syscall.EAGAIN || err == syscall.EWOULDBLOCK {
				return false
			}
			connFD, acceptErr = nfd, err
			return true
		}
	})
	if readErr != nil {
		return -1, readErr
	}
	if acceptErr != nil {
		return -1, acceptErr
	}
	// Darwin inherits O_NONBLOCK from the listening socket; accepted handoff
	// connections use blocking reads bounded by SO_RCVTIMEO.
	if err := syscall.SetNonblock(connFD, false); err != nil {
		_ = syscall.Close(connFD)
		return -1, err
	}
	return connFD, nil
}

func (l *unixListener) close() error {
	return l.file.Close()
}

// Instance is what the first copy of an app holds: an exclusive lock on its lock file (Path), which ends with the process however it ends, and the Unix socket later launches hand their files and links to. Messages received before the platform window or engine exists wait in pending until Run installs the delivery function.
type Instance struct {
	lock     *os.File
	listener *unixListener
	path     string
	done     chan struct{}
	once     sync.Once

	mu      sync.Mutex
	deliver func(engine.Launch)
	pending []engine.Launch
}

// Path returns the Unix socket path claimed by this instance.
func (i *Instance) Path() string {
	if i == nil {
		return ""
	}
	return i.path
}

// Listening reports whether the instance's handoff socket is open.
func (i *Instance) Listening() bool {
	return i != nil && i.listener != nil
}

// Claim makes this process the owner, or hands its launch to the owner and reports that the caller should exit. The lock decides, as Windows' mutex does: whoever holds it owns the app ID and key, so two launches at once never both start an engine, and a socket a dead process left behind is replaced without asking it.
func Claim(id, key string, args engine.Launch) (*Instance, bool) {
	i, running, err := claim(id, key, args, true)
	if err != nil {
		logging.Errorf("nsgo: %v", err)
	}
	return i, running
}

// ClaimStrict is Claim for an app two of whose processes must never run at once (nsgo.yaml's single_instance: strict). A lock it cannot take reports the app as running, so the caller does not start without it, and with handoff false, as in a dev build, a later launch quits without sending its files and links to the running copy, which is another build.
func ClaimStrict(id, key string, args engine.Launch, handoff bool) (*Instance, bool) {
	i, running, err := claim(id, key, args, handoff)
	if err != nil {
		logging.Errorf("nsgo: not starting without the lock single_instance: strict asks for: %v", err)
		return nil, true
	}
	if running && !handoff {
		logging.Infof("nsgo: not starting, as another copy of the app is running (single_instance: strict)")
	}
	return i, running
}

func claim(id, key string, args engine.Launch, handoff bool) (*Instance, bool, error) {
	path, err := Path(id, key)
	if err != nil {
		return nil, false, fmt.Errorf("single-instance setup: %w", err)
	}
	lock, err := os.OpenFile(path+".lock", os.O_RDWR|os.O_CREATE, 0o600)
	if err != nil {
		return nil, false, fmt.Errorf("single-instance lock: %w", err)
	}
	if err := syscall.Flock(int(lock.Fd()), syscall.LOCK_EX|syscall.LOCK_NB); err != nil {
		lock.Close()
		if !errors.Is(err, syscall.EWOULDBLOCK) {
			return nil, false, fmt.Errorf("single-instance lock: %w", err)
		}
		if handoff {
			if err := sendInstance(path, args); err != nil {
				logging.Errorf("nsgo: could not hand the launch to the running instance: %v", err)
			}
		}
		return nil, true, nil
	}
	i := &Instance{lock: lock, path: path, done: make(chan struct{})}
	_ = os.Remove(path)
	listener, err := listenUnixSocket(path)
	if err != nil {
		// The lock stays held, so later launches still find this owner, which hears none of them.
		logging.Errorf("nsgo: single-instance listener: %v", err)
		return i, false, nil
	}
	_ = os.Chmod(path, 0o600)
	i.listener = listener
	go i.serve()
	return i, false, nil
}

// Path is the socket of app id and key, beside its lock (the path with ".lock"), in a directory only this user may write and only this host sees: $XDG_RUNTIME_DIR (or on macOS a private $TMPDIR such as /var/folders/.../T or the App Sandbox container's Data/tmp), or else a private directory of this user's in the temporary one. A directory another user could write would let them take the launches, and one on a network share, as a home directory can be, would let a copy on another host hold the lock. The name is a digest of both, as Unix sockets limit sun_path (108 bytes on Linux, 104 on macOS).
//
// In a Flatpak sandbox on Linux it is $XDG_RUNTIME_DIR/app/$FLATPAK_ID, the directory Flatpak shares between the app's instances: before Flatpak 1.11.1 each instance has an empty $XDG_RUNTIME_DIR of its own, so every launch there would own the app. Where that directory is missing, or too deep for the address, as a long app ID can make it, $XDG_RUNTIME_DIR is used, which Flatpak 1.11.1 and later share between the app's instances too.
func Path(id, key string) (string, error) {
	identity := id
	if key != "" {
		identity += "\x00" + key
	}
	digest := driver.Sum256([]byte(identity))
	name := fmt.Sprintf("nsgo-%x.sock", digest[:12])
	dir := os.Getenv("XDG_RUNTIME_DIR")
	if app := os.Getenv("FLATPAK_ID"); dir != "" && app != "" {
		if shared := filepath.Join(dir, "app", app); len(filepath.Join(shared, name)) < 100 && privateDir(shared) == nil {
			dir = shared
		}
	}
	if dir == "" || privateDir(dir) != nil {
		tmp := filepath.Clean(os.TempDir())
		if runtime.GOOS == "darwin" && privateDir(tmp) == nil {
			// macOS $TMPDIR (including an App Sandbox container's Data/tmp) is already a 0700 per-user directory; using it directly saves sun_path bytes.
			dir = tmp
		} else {
			dir = filepath.Join(tmp, fmt.Sprintf("nsgo-%d", os.Getuid()))
			if err := os.Mkdir(dir, 0o700); err != nil && !errors.Is(err, os.ErrExist) {
				return "", err
			}
			if err := privateDir(dir); err != nil {
				return "", err
			}
		}
	}
	path := filepath.Join(dir, name)
	if len(path) >= 100 && runtime.GOOS == "darwin" {
		// Long macOS sandbox container paths leave less room in the 104-byte sun_path; shorten the digest suffix before giving up.
		path = filepath.Join(dir, fmt.Sprintf("nsgo-%x.sock", digest[:8]))
	}
	if len(path) >= 100 {
		return "", fmt.Errorf("%s: too long for a socket address", path)
	}
	return path, nil
}

// privateDir reports why dir is not a directory, not a symbolic link, of this user's that no one else may enter.
func privateDir(dir string) error {
	info, err := os.Lstat(dir)
	if err != nil {
		return err
	}
	st, ok := info.Sys().(*syscall.Stat_t)
	switch {
	case !info.IsDir():
		return fmt.Errorf("%s: not a directory", dir)
	case !ok || int(st.Uid) != os.Getuid():
		return fmt.Errorf("%s: not owned by this user", dir)
	case info.Mode().Perm()&0o077 != 0:
		return fmt.Errorf("%s: open to other users (%v)", dir, info.Mode().Perm())
	}
	return nil
}

// sendInstance hands args to the owner, retrying while the owner, which already holds the lock, may not be listening yet.
func sendInstance(path string, args engine.Launch) error {
	payload := engine.MarshalLaunchJSON(args, "")
	if len(payload) > engine.MaxLaunchPayload {
		return fmt.Errorf("launch payload exceeds limit (%d bytes, max %d)", len(payload), engine.MaxLaunchPayload)
	}
	var lastErr error
	for range 20 {
		fd, err := openUnixSocket()
		if err != nil {
			return err
		}
		_ = syscall.SetsockoptTimeval(fd, syscall.SOL_SOCKET, syscall.SO_SNDTIMEO, &syscall.Timeval{Sec: 1})
		err = syscall.Connect(fd, &syscall.SockaddrUnix{Name: path})
		if err == nil {
			err = writeAllFD(fd, payload)
			_ = syscall.Close(fd)
			return err
		}
		lastErr = err
		_ = syscall.Close(fd)
		time.Sleep(25 * time.Millisecond)
	}
	return lastErr
}

func writeAllFD(fd int, data []byte) error {
	for len(data) > 0 {
		n, err := syscall.Write(fd, data)
		if err == syscall.EINTR {
			continue
		}
		if err != nil {
			return err
		}
		data = data[n:]
	}
	return nil
}

func readAllFD(fd int, limit int) ([]byte, bool) {
	var out []byte
	var buf [4096]byte
	for {
		n, err := syscall.Read(fd, buf[:])
		if n > 0 {
			if len(out)+n > limit {
				return nil, true
			}
			out = append(out, buf[:n]...)
		}
		if err == syscall.EINTR {
			continue
		}
		if err != nil || n == 0 {
			break
		}
	}
	return out, false
}

func (i *Instance) serve() {
	for {
		fd, err := i.listener.accept()
		if err != nil {
			if errors.Is(err, os.ErrClosed) {
				return
			}
			select {
			case <-i.done:
				return
			default:
			}
			continue
		}
		_ = syscall.SetsockoptTimeval(fd, syscall.SOL_SOCKET, syscall.SO_RCVTIMEO, &syscall.Timeval{Sec: 5})
		data, tooLarge := readAllFD(fd, engine.MaxLaunchPayload)
		_ = syscall.Close(fd)
		if tooLarge {
			logging.Warnf("nsgo: ignoring launch handoff: payload exceeds limit (%d bytes max)", engine.MaxLaunchPayload)
			continue
		}
		if args, _, err := engine.UnmarshalLaunchJSON(data); err == nil {
			i.enqueue(args)
		}
	}
}

func (i *Instance) enqueue(args engine.Launch) {
	if args.LoginOnly() {
		return
	}
	i.mu.Lock()
	if i.deliver == nil {
		i.pending = append(i.pending, args)
		i.mu.Unlock()
		return
	}
	deliver := i.deliver
	i.mu.Unlock()
	deliver(args)
}

// SetDelivery installs deliver for handed-off launches and replays any that arrived before it was set.
func (i *Instance) SetDelivery(deliver func(engine.Launch)) {
	if i == nil {
		return
	}
	i.mu.Lock()
	i.deliver = deliver
	pending := i.pending
	i.pending = nil
	i.mu.Unlock()
	for _, args := range pending {
		deliver(args)
	}
}

// Close stops the handoff listener, removes the socket file and releases the exclusive instance lock.
func (i *Instance) Close() {
	if i == nil {
		return
	}
	i.once.Do(func() {
		close(i.done)
		if i.listener != nil {
			_ = i.listener.close()
			_ = os.Remove(i.path)
		}
		_ = i.lock.Close()
	})
}
