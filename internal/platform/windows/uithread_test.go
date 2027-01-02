package windows

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"runtime"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

// uiThreadStopTimeout is how long test cleanup waits for a UI thread of its
// own to exit before stopping the test run so no two UI threads can touch
// package state (windows, mainGfx) at once.
var uiThreadStopTimeout = 30 * time.Second

// waitUIThread waits for done to close within timeout. If the UI thread is
// still running when timeout expires, it dumps goroutine stacks and stops the
// test run with a panic so no later test can start a second UI thread beside it.
func waitUIThread(t testing.TB, what string, done <-chan struct{}, timeout time.Duration) {
	t.Helper()
	select {
	case <-done:
		return
	case <-time.After(timeout):
		abortHungUIThread(t, what, timeout)
	}
}

func abortHungUIThread(t testing.TB, what string, waited time.Duration) {
	t.Helper()
	buf := make([]byte, 1<<20)
	n := runtime.Stack(buf, true)
	fmt.Fprintf(os.Stderr, "\n=== goroutine stacks while %s hung ===\n%s\n", what, buf[:n])
	panic(fmt.Sprintf("%s: %s did not exit within %v; stopping test run so no second UI thread runs beside it", t.Name(), what, waited))
}

// stopUIThread asks a test's UI thread to exit and waits for done to close.
// If requestStop does not end the thread within grace and escalate is non-nil,
// it reports the stall (when requestStop was attempted) and repeats escalate
// until done closes or total elapses, stopping the test run with a clear
// message if the thread never exits.
func stopUIThread(t testing.TB, what string, done <-chan struct{}, requestStop, escalate func(), grace, total time.Duration) {
	t.Helper()
	select {
	case <-done:
		return
	default:
	}
	deadline := time.Now().Add(total)
	if requestStop != nil {
		requestStop()
		if grace > 0 {
			wait := min(grace, total)
			select {
			case <-done:
				return
			case <-time.After(wait):
			}
		}
	}
	if escalate != nil {
		if requestStop != nil && grace > 0 {
			t.Errorf("%s did not exit within %v; escalating shutdown", what, min(grace, total))
		}
		if requestStop == nil || grace > 0 {
			escalate()
		}
		ticker := time.NewTicker(100 * time.Millisecond)
		defer ticker.Stop()
		for {
			remaining := time.Until(deadline)
			if remaining <= 0 {
				break
			}
			select {
			case <-done:
				return
			case <-ticker.C:
				escalate()
			case <-time.After(remaining):
				break
			}
		}
	}
	remaining := time.Until(deadline)
	if remaining > 0 {
		select {
		case <-done:
			return
		case <-time.After(remaining):
		}
	}
	select {
	case <-done:
		return
	default:
		abortHungUIThread(t, what, total)
	}
}

func TestStopUIThreadWaitsForLateThreadAndStopsOnHang(t *testing.T) {
	executable, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	t.Run("late-answer", func(t *testing.T) {
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		cmd := exec.CommandContext(ctx, executable,
			"-test.run=^TestStopUIThread(Late|Survivor)Child$", "-test.v", "-test.timeout=8s")
		cmd.Env = append(os.Environ(), "NSGO_WIN_UITHREAD_CASE=late")
		out, err := cmd.CombinedOutput()
		text := string(out)
		if err == nil {
			t.Fatalf("expected first child to fail on task timeout, got pass:\n%s", text)
		}
		if !strings.Contains(text, "the host's thread did not answer") {
			t.Fatalf("missing timeout failure:\n%s", text)
		}
		if !strings.Contains(text, "PASS: TestStopUIThreadSurvivorChild") {
			t.Fatalf("survivor child did not pass after late thread exited:\n%s", text)
		}
		if strings.Contains(text, "concurrent UI threads detected") {
			t.Fatalf("threads overlapped:\n%s", text)
		}
	})

	t.Run("escalate", func(t *testing.T) {
		done := make(chan struct{})
		stopCh := make(chan struct{})
		var escalated atomic.Int32
		go func() {
			defer close(done)
			<-stopCh
		}()
		var once sync.Once
		stopUIThread(t, "test escalation thread", done,
			nil,
			func() {
				escalated.Add(1)
				once.Do(func() { close(stopCh) })
			},
			0, 2*time.Second,
		)
		if escalated.Load() == 0 {
			t.Fatal("escalate was not called")
		}
	})

	t.Run("never-exits", func(t *testing.T) {
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		cmd := exec.CommandContext(ctx, executable,
			"-test.run=^TestStopUIThread(Hung|Survivor)Child$", "-test.v", "-test.timeout=8s")
		cmd.Env = append(os.Environ(), "NSGO_WIN_UITHREAD_CASE=hung")
		out, err := cmd.CombinedOutput()
		text := string(out)
		if err == nil {
			t.Fatalf("expected hung thread to abort the test run, got pass:\n%s", text)
		}
		if !strings.Contains(text, "did not exit within 150ms; stopping test run so no second UI thread runs beside it") {
			t.Fatalf("missing clear stop message:\n%s", text)
		}
		if strings.Contains(text, "TestStopUIThreadSurvivorChild") {
			t.Fatalf("subsequent test ran beside a hung UI thread:\n%s", text)
		}
	})
}

var testUIThreadActive atomic.Int32

func TestStopUIThreadLateChild(t *testing.T) {
	if os.Getenv("NSGO_WIN_UITHREAD_CASE") != "late" {
		t.Skip("subprocess helper")
	}
	done := make(chan struct{})
	wake := make(chan struct{}, 1)
	var mu sync.Mutex
	var tasks []func()
	var closing bool

	if n := testUIThreadActive.Add(1); n != 1 {
		t.Fatalf("concurrent UI threads detected: %d active", n)
	}
	go func() {
		defer func() {
			testUIThreadActive.Add(-1)
			close(done)
		}()
		for {
			mu.Lock()
			if closing {
				tasks = nil
				mu.Unlock()
				return
			}
			if len(tasks) == 0 {
				mu.Unlock()
				<-wake
				continue
			}
			fn := tasks[0]
			tasks = tasks[1:]
			mu.Unlock()
			fn()
		}
	}()
	t.Cleanup(func() {
		stopUIThread(t, "the host's thread", done,
			func() {
				mu.Lock()
				closing = true
				tasks = nil
				mu.Unlock()
				select {
				case wake <- struct{}{}:
				default:
				}
			},
			nil,
			2*time.Second, 2*time.Second,
		)
	})

	ran := make(chan struct{})
	mu.Lock()
	tasks = append(tasks, func() {
		time.Sleep(200 * time.Millisecond)
		close(ran)
	})
	mu.Unlock()
	select {
	case wake <- struct{}{}:
	default:
	}
	select {
	case <-ran:
	case <-time.After(30 * time.Millisecond):
		t.Fatal("the host's thread did not answer")
	}
}

func TestStopUIThreadHungChild(t *testing.T) {
	if os.Getenv("NSGO_WIN_UITHREAD_CASE") != "hung" {
		t.Skip("subprocess helper")
	}
	done := make(chan struct{})
	t.Cleanup(func() {
		stopUIThread(t, "the hung thread", done, func() {}, func() {}, 50*time.Millisecond, 150*time.Millisecond)
	})
}

func TestStopUIThreadSurvivorChild(t *testing.T) {
	if os.Getenv("NSGO_WIN_UITHREAD_CASE") == "" {
		t.Skip("subprocess helper")
	}
	if n := testUIThreadActive.Load(); n != 0 {
		t.Fatalf("concurrent UI threads detected: %d still active", n)
	}
}
