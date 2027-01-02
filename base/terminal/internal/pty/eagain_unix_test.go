//go:build darwin || linux

package pty

import (
	"bytes"
	"errors"
	"io"
	"os"
	"strings"
	"syscall"
	"testing"
	"time"
)

// withNonPollableNonBlockingMaster wraps openMasterFunc so Start receives a
// real /dev/ptmx master whose fd is non-blocking (O_NONBLOCK set) yet not
// registered with Go's runtime netpoller, reproducing the macOS state where
// master.Read returns EAGAIN immediately (#7838).
func withNonPollableNonBlockingMaster(t *testing.T) {
	t.Helper()
	orig := openMasterFunc
	openMasterFunc = func() (*os.File, string, error) {
		m, slaveName, err := orig()
		if err != nil {
			return nil, "", err
		}
		// m.Fd() clears O_NONBLOCK on the open file description; duping into a
		// fresh blocking fd makes os.NewFile leave it non-pollable, and then
		// re-enabling O_NONBLOCK yields a non-pollable non-blocking master.
		dupFd, err := syscall.Dup(int(m.Fd()))
		_ = m.Close()
		if err != nil {
			return nil, "", err
		}
		syscall.CloseOnExec(dupFd)
		f := os.NewFile(uintptr(dupFd), "/dev/ptmx")
		if err := syscall.SetNonblock(dupFd, true); err != nil {
			_ = f.Close()
			return nil, "", err
		}
		if err := f.SetReadDeadline(time.Time{}); !errors.Is(err, os.ErrNoDeadline) {
			_ = f.Close()
			t.Fatalf("expected non-pollable master (ErrNoDeadline), got %v", err)
		}
		return f, slaveName, nil
	}
	t.Cleanup(func() { openMasterFunc = orig })
}

// TestReadHandlesEAGAINOnNonBlockingMaster reproduces #7838: when master.Read
// surfaces EAGAIN, a reader loop that closes the PTY on error (as Terminal.read
// does) must not receive EAGAIN and kill the child with SIGHUP (exit 129).
func TestReadHandlesEAGAINOnNonBlockingMaster(t *testing.T) {
	withNonPollableNonBlockingMaster(t)

	p, err := Start(Options{
		Path: "/bin/sh",
		Args: []string{"sh", "-c", "sleep 0.05; echo hello; exit 3"},
		Env:  []string{"TERM=dumb"},
	})
	if err != nil {
		t.Fatal(err)
	}
	cleanupProcess(t, p)

	var out bytes.Buffer
	readErr := make(chan error, 1)
	go func() {
		buf := make([]byte, 4096)
		for {
			n, err := p.Read(buf)
			if n > 0 {
				out.Write(buf[:n])
			}
			if err != nil {
				// Mirror Terminal.read: any non-nil error ends the reader and closes the PTY.
				_ = p.Close()
				readErr <- err
				return
			}
		}
	}()

	select {
	case err := <-readErr:
		if !errors.Is(err, io.EOF) {
			t.Fatalf("Read error = %v, want io.EOF (child output %q)", err, out.String())
		}
	case <-time.After(5 * time.Second):
		t.Fatal("reader did not finish")
	}
	if code, err := p.Wait(); code != 3 || err != nil {
		t.Fatalf("exit = %d, %v; want 3 (129 means EAGAIN triggered SIGHUP)", code, err)
	}
	if !strings.Contains(out.String(), "hello\r\n") {
		t.Fatalf("output = %q, want hello", out.String())
	}
}

// TestCloseWakesReadOnNonBlockingMaster verifies that closing a PTY whose
// master is non-pollable and non-blocking wakes a blocked Read promptly
// without waiting for a child that ignores SIGHUP (no goroutine leak).
func TestCloseWakesReadOnNonBlockingMaster(t *testing.T) {
	withNonPollableNonBlockingMaster(t)

	p := closeProcess(t, "trap '' HUP; printf 'ready\\n'; exec sleep 30")
	readDone := make(chan error, 1)
	go func() {
		buf := make([]byte, 64)
		_, err := p.Read(buf)
		readDone <- err
	}()
	// Give the reader goroutine time to hit EAGAIN and enter poll.
	time.Sleep(30 * time.Millisecond)

	start := time.Now()
	if err := p.Close(); err != nil {
		t.Fatal(err)
	}
	if elapsed := time.Since(start); elapsed >= 150*time.Millisecond {
		t.Fatalf("Close took %v, want immediate return", elapsed)
	}
	select {
	case err := <-readDone:
		if !errors.Is(err, io.EOF) {
			t.Fatalf("Read after Close = %v, want io.EOF", err)
		}
		if elapsed := time.Since(start); elapsed >= 150*time.Millisecond {
			t.Fatalf("Read woke after %v, want prompt wakeup before SIGTERM grace", elapsed)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("Read remained blocked after Close")
	}
	closedProcess(t, p, 128+int(syscall.SIGTERM))
}

// TestWriteHandlesEAGAINOnNonBlockingMaster verifies that Write retries via
// poll when a non-pollable non-blocking master fills its kernel buffer, and
// wakes promptly with ErrClosed if Close is called while blocked.
func TestWriteHandlesEAGAINOnNonBlockingMaster(t *testing.T) {
	withNonPollableNonBlockingMaster(t)

	// Child pauses briefly before reading so a large write fills the PTY input
	// buffer and exercises EAGAIN -> POLLOUT retry.
	p, err := Start(Options{
		Path: "/bin/sh",
		Args: []string{"sh", "-c", "stty raw -echo; printf 'ready\\n'; sleep 0.05; head -c 16384 | wc -c"},
		Env:  os.Environ(),
	})
	if err != nil {
		t.Fatal(err)
	}
	cleanupProcess(t, p)

	var out bytes.Buffer
	outDone := make(chan struct{})
	ready := make(chan struct{})
	go func() {
		defer close(outDone)
		buf := make([]byte, 4096)
		signaled := false
		for {
			n, err := p.Read(buf)
			if n > 0 {
				out.Write(buf[:n])
				if !signaled && strings.Contains(out.String(), "ready") {
					signaled = true
					close(ready)
				}
			}
			if err != nil {
				return
			}
		}
	}()

	select {
	case <-ready:
	case <-time.After(5 * time.Second):
		t.Fatal("child did not become ready")
	}

	payload := bytes.Repeat([]byte("a"), 16384)
	n, err := p.Write(payload)
	if err != nil || n != len(payload) {
		t.Fatalf("Write = %d, %v; want %d, nil", n, err, len(payload))
	}

	select {
	case <-p.Exited():
	case <-time.After(5 * time.Second):
		t.Fatal("child did not exit")
	}
	time.AfterFunc(200*time.Millisecond, func() { _ = p.Close() })
	<-outDone
	if !strings.Contains(out.String(), "16384") {
		t.Fatalf("output = %q, want 16384", out.String())
	}
}

// TestCloseWakesWriteOnNonBlockingMaster verifies that closing a PTY wakes a
// Write parked in poll on a full non-blocking buffer and returns ErrClosed.
func TestCloseWakesWriteOnNonBlockingMaster(t *testing.T) {
	withNonPollableNonBlockingMaster(t)

	p := closeProcess(t, "trap '' HUP; stty raw -echo; printf 'ready\\n'; exec sleep 30")
	writeDone := make(chan error, 1)
	go func() {
		_, err := p.Write(bytes.Repeat([]byte("x"), 256<<10))
		writeDone <- err
	}()
	time.Sleep(30 * time.Millisecond)

	start := time.Now()
	if err := p.Close(); err != nil {
		t.Fatal(err)
	}
	if elapsed := time.Since(start); elapsed >= 150*time.Millisecond {
		t.Fatalf("Close took %v, want immediate return", elapsed)
	}
	select {
	case err := <-writeDone:
		if !errors.Is(err, ErrClosed) {
			t.Fatalf("Write after Close = %v, want ErrClosed", err)
		}
		if elapsed := time.Since(start); elapsed >= 150*time.Millisecond {
			t.Fatalf("Write woke after %v, want prompt wakeup before SIGTERM grace", elapsed)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("Write remained blocked after Close")
	}
	closedProcess(t, p, 128+int(syscall.SIGTERM))
}
