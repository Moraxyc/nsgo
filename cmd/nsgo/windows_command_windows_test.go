package main

import (
	"bytes"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"syscall"
	"testing"
	"time"
)

// interruptedApp is a GUI program that writes "ready" beside itself, and "stopped" half a second after the console interrupts it. It joins the console of the shell with ATTACH=1, as a GUI app with a command line does.
const interruptedApp = `package main

import (
	"os"
	"path/filepath"
	"syscall"
	"time"
)

func main() {
	self, _ := os.Executable()
	dir := filepath.Dir(self)
	interrupted := make(chan struct{}, 1)
	if os.Getenv("ATTACH") == "1" {
		kernel32 := syscall.NewLazyDLL("kernel32.dll")
		if ok, _, err := kernel32.NewProc("AttachConsole").Call(^uintptr(0)); ok == 0 {
			os.WriteFile(filepath.Join(dir, "ready"), []byte(err.Error()), 0o644)
			os.Exit(1)
		}
		// Joining a console drops the handler the Go runtime set as the process started, so os/signal hears nothing.
		kernel32.NewProc("SetConsoleCtrlHandler").Call(syscall.NewCallback(func(uint32) uintptr {
			interrupted <- struct{}{}
			return 1
		}), 1)
	}
	os.WriteFile(filepath.Join(dir, "ready"), nil, 0o644)
	select {
	case <-interrupted:
	case <-time.After(20 * time.Second):
		os.Exit(3)
	}
	time.Sleep(500 * time.Millisecond)
	os.WriteFile(filepath.Join(dir, "stopped"), nil, 0o644)
	os.Exit(7)
}
`

// An app that joined the shell's console finishes its work after an interrupt and gives the companion its exit code; one that did not never hears of it and is ended.
func TestWindowsCommandInterrupted(t *testing.T) {
	kernel32 := syscall.NewLazyDLL("kernel32.dll")
	// Fails when the tests have a console already, which is as good.
	kernel32.NewProc("AllocConsole").Call()
	dir := t.TempDir()
	if err := buildWindowsCommand(t.Context(), &project{Name: "tool"}, dir, runtime.GOARCH, nil); err != nil {
		t.Fatal(err)
	}
	source := t.TempDir()
	for name, data := range map[string]string{"main.go": interruptedApp, "go.mod": "module app\n\ngo 1.26\n"} {
		if err := os.WriteFile(filepath.Join(source, name), []byte(data), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	build := exec.CommandContext(t.Context(), "go", "build", "-ldflags=-H=windowsgui", "-o", filepath.Join(dir, "tool.exe"), ".")
	build.Dir, build.Env = source, append(os.Environ(), "CGO_ENABLED=0", "GOWORK=off")
	if out, err := build.CombinedOutput(); err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	for _, c := range []struct {
		name, attach string
		code         uint32
		stopped      bool
	}{{"attached", "1", 7, true}, {"detached", "0", 0xC000013A, false}} {
		t.Run(c.name, func(t *testing.T) {
			ready, stopped := filepath.Join(dir, "ready"), filepath.Join(dir, "stopped")
			os.Remove(ready)
			os.Remove(stopped)
			var out bytes.Buffer
			cmd := exec.CommandContext(t.Context(), filepath.Join(dir, "tool.com"))
			cmd.Env = append(os.Environ(), "ATTACH="+c.attach)
			cmd.Stdout, cmd.Stderr = &out, &out
			// A group of its own takes Ctrl+Break without the tests, which share the console, getting it too.
			cmd.SysProcAttr = &syscall.SysProcAttr{CreationFlags: syscall.CREATE_NEW_PROCESS_GROUP}
			if err := cmd.Start(); err != nil {
				t.Fatal(err)
			}
			for end := time.Now().Add(15 * time.Second); ; time.Sleep(20 * time.Millisecond) {
				if data, err := os.ReadFile(ready); err == nil {
					if len(data) > 0 {
						t.Fatalf("the app could not join the console: %s", data)
					}
					break
				}
				if time.Now().After(end) {
					cmd.Process.Kill()
					t.Fatalf("the app did not start: %s", out.String())
				}
			}
			if ok, _, err := kernel32.NewProc("GenerateConsoleCtrlEvent").Call(syscall.CTRL_BREAK_EVENT, uintptr(cmd.Process.Pid)); ok == 0 {
				cmd.Process.Kill()
				t.Fatal(err)
			}
			cmd.Wait()
			if code := uint32(cmd.ProcessState.ExitCode()); code != c.code {
				t.Errorf("exit code %#x, want %#x\n%s", code, c.code, out.String())
			}
			if _, err := os.Stat(stopped); (err == nil) != c.stopped {
				t.Errorf("finished its work: %v, want %v", err == nil, c.stopped)
			}
		})
	}
}
