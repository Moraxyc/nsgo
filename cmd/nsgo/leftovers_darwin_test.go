package main

import (
	"bufio"
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"
)

// altool starts a log stream in a process group of its own, which must not outlive the upload (#7807).
func TestPublishAppleEndsWhatAltoolLeaves(t *testing.T) {
	for _, tc := range []struct {
		name, rest string
		cancel     bool
	}{
		{name: "done", rest: "exit 0"},
		{name: "failed", rest: "exit 1"},
		{name: "cancelled", rest: "sleep 60", cancel: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			dir := t.TempDir()
			pidFile := filepath.Join(dir, "pid")
			// Job control gives the background job a process group of its own.
			script := "#!/bin/sh\nset -m\nsleep 60 >/dev/null 2>&1 &\necho $! > '" + pidFile + ".new'\nmv '" + pidFile + ".new' '" + pidFile + "'\n" + tc.rest + "\n"
			if err := os.WriteFile(filepath.Join(dir, "xcrun"), []byte(script), 0o755); err != nil {
				t.Fatal(err)
			}
			t.Setenv("PATH", dir+string(os.PathListSeparator)+os.Getenv("PATH"))
			ctx, cancel := context.WithCancel(t.Context())
			defer cancel()
			ended := make(chan error, 1)
			go func() { ended <- appleUploader{}.uploadPackage(ctx, "Example.ipa", appleUpload{}) }()
			var pid int
			for started := time.Now(); pid == 0; {
				if data, err := os.ReadFile(pidFile); err == nil {
					if pid, err = strconv.Atoi(strings.TrimSpace(string(data))); err != nil {
						t.Fatal(err)
					}
				} else if time.Since(started) > 20*time.Second {
					t.Fatal("the stub did not start")
				} else {
					time.Sleep(10 * time.Millisecond)
				}
			}
			defer syscall.Kill(pid, syscall.SIGKILL)
			if group, err := syscall.Getpgid(pid); err == nil && group != pid {
				t.Fatalf("the child is in group %d, want one of its own", group)
			}
			if tc.cancel {
				cancel()
			}
			select {
			case err := <-ended:
				if (err != nil) != (tc.name != "done") {
					t.Errorf("uploadPackage() = %v", err)
				}
			case <-time.After(20 * time.Second):
				t.Fatal("the upload waits for what altool started")
			}
			// The killed child stays until launchd reaps it.
			for deadline := time.Now().Add(10 * time.Second); !errors.Is(syscall.Kill(pid, 0), syscall.ESRCH); time.Sleep(10 * time.Millisecond) {
				if time.Now().After(deadline) {
					t.Fatal("what altool started outlived it")
				}
			}
		})
	}
}

// A process that starts while the session is ended is not in the list read before.
func TestEndSessionFindsWhatStartsMeanwhile(t *testing.T) {
	cmd := exec.Command("/bin/sh", "-c", "sleep 60 & echo $!; wait")
	cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
	out, err := cmd.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	line, err := bufio.NewReader(out).ReadString('\n')
	if err != nil {
		t.Fatal(err)
	}
	child, err := strconv.Atoi(strings.TrimSpace(line))
	if err != nil {
		t.Fatal(err)
	}
	defer syscall.Kill(child, syscall.SIGKILL)
	lists := 0
	endSession(cmd.Process.Pid, func() []int {
		lists++
		ids := processIDs()
		if lists == 1 {
			ids = slices.DeleteFunc(ids, func(id int) bool { return id == child })
		}
		return ids
	})
	cmd.Wait()
	for deadline := time.Now().Add(10 * time.Second); !errors.Is(syscall.Kill(child, 0), syscall.ESRCH); time.Sleep(10 * time.Millisecond) {
		if time.Now().After(deadline) {
			t.Fatal("the process that started meanwhile outlived the session")
		}
	}
}
