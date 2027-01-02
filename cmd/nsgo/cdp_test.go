package main

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"
)

const fakeCDPEnv = "NSGO_TEST_FAKE_CDP"

func init() {
	mode := os.Getenv(fakeCDPEnv)
	if mode == "" {
		return
	}
	if len(os.Args) >= 2 && (os.Args[1] == browserWatchdogCommand || os.Args[1] == serviceWatchdogCommand || os.Args[1] == testWatchdogCommand) {
		return
	}
	runFakeCDPBrowser(mode, os.Args[1:])
}

func runFakeCDPBrowser(mode string, args []string) {
	for _, arg := range args {
		if profile, ok := strings.CutPrefix(arg, "--user-data-dir="); ok {
			if target := os.Getenv("NSGO_TEST_BROWSER_PROFILE"); target != "" {
				_ = os.WriteFile(target, []byte(profile), 0o600)
			}
		}
	}
	in, out := openFakeCDPPipes(args)
	if in == nil || out == nil {
		fmt.Fprintln(os.Stderr, "missing CDP pipe handles")
		os.Exit(2)
	}
	defer in.Close()
	defer out.Close()

	if mode == "hang-handshake" {
		if terminated := os.Getenv("NSGO_TEST_BROWSER_TERMINATED"); terminated != "" {
			sig := make(chan os.Signal, 1)
			signal.Notify(sig, syscall.SIGTERM)
			go func() {
				<-sig
				_ = os.WriteFile(terminated, nil, 0o600)
				os.Exit(0)
			}()
		}
		if started := os.Getenv("NSGO_TEST_CDP_STARTED"); started != "" {
			_ = os.WriteFile(started, []byte("started"), 0o600)
		}
		select {}
	}

	br := bufio.NewReader(in)
	for {
		raw, err := br.ReadBytes(0)
		if err != nil {
			os.Exit(0)
		}
		raw = raw[:len(raw)-1]
		if len(raw) == 0 {
			continue
		}
		var msg cdpMessage
		if err := json.Unmarshal(raw, &msg); err != nil {
			os.Exit(1)
		}
		var res any = map[string]any{}
		switch msg.Method {
		case "Browser.getVersion":
			res = map[string]any{"product": "fake"}
		case "Target.createBrowserContext":
			res = map[string]any{"browserContextId": "ctx-1"}
		case "Target.createTarget":
			res = map[string]any{"targetId": "target-1"}
		case "Target.attachToTarget":
			res = map[string]any{"sessionId": "session-1"}
		case "Page.navigate":
			if logPath := os.Getenv("NSGO_TEST_CDP_NAV_LOG"); logPath != "" {
				var p struct{ URL string }
				_ = json.Unmarshal(msg.Params, &p)
				if f, err := os.OpenFile(logPath, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o600); err == nil {
					_, _ = fmt.Fprintln(f, p.URL)
					f.Close()
				}
			}
		case "Browser.close":
			resp, _ := json.Marshal(map[string]any{"id": msg.ID, "result": res})
			_, _ = out.Write(append(resp, 0))
			os.Exit(0)
		}
		resp, _ := json.Marshal(map[string]any{"id": msg.ID, "result": res})
		if _, err := out.Write(append(resp, 0)); err != nil {
			os.Exit(1)
		}
		if mode == "exit-after-nav" && msg.Method == "Page.navigate" {
			time.Sleep(150 * time.Millisecond)
			os.Exit(7)
		}
	}
}

func fakeCDPBrowser(t *testing.T, mode string) {
	t.Helper()
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	t.Setenv("NSGO_TEST_BROWSER_PROFILE", filepath.Join(dir, "profile"))
	t.Setenv(fakeCDPEnv, mode)
	t.Setenv("NSGO_BROWSER", exe)
}

func TestBrowserLaunchArgs(t *testing.T) {
	const clone = "--disable-features=MacAppCodeSignClone"
	for _, goos := range []string{"darwin", "linux", "windows"} {
		args := browserArgs(goos, "test profile")
		if !slices.Contains(args, "--remote-debugging-pipe") {
			t.Errorf("%s arguments missing --remote-debugging-pipe: %v", goos, args)
		}
		for _, arg := range args {
			if strings.HasPrefix(arg, "--remote-debugging-port") {
				t.Errorf("%s arguments still pass %s", goos, arg)
			}
			if strings.HasPrefix(arg, "--remote-allow-origins") {
				t.Errorf("%s arguments still pass %s", goos, arg)
			}
		}
		if !slices.Contains(args, "--enable-unsafe-swiftshader") {
			t.Errorf("%s arguments missing --enable-unsafe-swiftshader: %v", goos, args)
		}
		for _, fake := range []string{"--use-fake-device-for-media-stream", "--use-fake-ui-for-media-stream"} {
			if !slices.Contains(args, fake) {
				t.Errorf("%s arguments missing %s: %v", goos, fake, args)
			}
		}
		if got := slices.Contains(args, clone); got != (goos == "darwin") {
			t.Errorf("%s arguments include %s: %v", goos, clone, got)
		}
	}
}

// TestWebGPUAdapterIsAskedFor checks that the browser starts with webGPUArgs only for tests that link gputest, and that they give it an adapter on any machine (#6701).
func TestWebGPUAdapterIsAskedFor(t *testing.T) {
	if args := browserArgs("linux", "profile", webGPUArgs...); !slices.Contains(args, "--use-webgpu-adapter=swiftshader") || args[len(args)-1] != "about:blank" {
		t.Errorf("arguments with webGPUArgs: %v", args)
	}
	if args := browserArgs("linux", "profile"); slices.Contains(args, "--use-webgpu-adapter=swiftshader") {
		t.Errorf("arguments of an ordinary run: %v", args)
	}
	if testing.Short() {
		t.Skip("lists dependencies and starts a browser")
	}
	keyOnNSGo(t, "js/wasm", "internal/platform/web", "internal/testhost/testdata/press")
	for dir, want := range map[string]bool{"../../internal/platform/web": true, "../../internal/testhost/testdata/press": false} {
		p, err := loadForTest(dir, nil)
		if err != nil {
			t.Fatal(err)
		}
		if links, err := testLinks(t.Context(), p, "web"); err != nil || links.gputest != want {
			t.Errorf("testLinks(%s).gputest = %v, %v; want %v", dir, links.gputest, err, want)
		}
	}
	if _, err := findBrowser(); err != nil {
		t.Skip(err)
	}
	srv := httptest.NewServer(http.NotFoundHandler())
	defer srv.Close()
	b, err := startBrowser(t.Context(), webGPUArgs...)
	if err != nil {
		t.Fatal(err)
	}
	defer b.close()
	if adapter, err := webGPUAdapter(b, srv.URL); err != nil || !strings.Contains(adapter, "swiftshader") {
		t.Errorf("adapter %q, %v; want SwiftShader", adapter, err)
	}
	// A page that is no secure context has no navigator.gpu.
	if adapter, err := webGPUAdapter(b, "about:blank"); err == nil || !strings.Contains(err.Error(), "navigator.gpu") {
		t.Errorf("adapter %q, %v on about:blank; want an error that names navigator.gpu", adapter, err)
	}
}

func TestCDPPipeFraming(t *testing.T) {
	toSrvR, toSrvW, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	fromSrvR, fromSrvW, err := os.Pipe()
	if err != nil {
		toSrvR.Close()
		toSrvW.Close()
		t.Fatal(err)
	}
	c := newPipeCDP(fromSrvR, toSrvW)
	t.Cleanup(func() {
		toSrvR.Close()
		fromSrvW.Close()
		c.close()
	})

	events := make(chan cdpMessage, 4)
	c.mu.Lock()
	c.on = func(m cdpMessage) { events <- m }
	c.mu.Unlock()

	large := strings.Repeat("x", 256*1024)
	var srvMu sync.Mutex
	writeFrame := func(v any) error {
		b, err := json.Marshal(v)
		if err != nil {
			return err
		}
		srvMu.Lock()
		defer srvMu.Unlock()
		_, err = fromSrvW.Write(append(b, 0))
		return err
	}

	srvDone := make(chan struct{})
	go func() {
		defer close(srvDone)
		br := bufio.NewReader(toSrvR)
		for {
			raw, err := br.ReadBytes(0)
			if err != nil {
				return
			}
			var req cdpMessage
			if err := json.Unmarshal(raw[:len(raw)-1], &req); err != nil {
				return
			}
			switch req.Method {
			case "Echo.large":
				_ = writeFrame(map[string]any{"id": req.ID, "result": map[string]any{"data": large}})
			case "Echo.fail":
				_ = writeFrame(map[string]any{"id": req.ID, "error": map[string]any{"message": "bad params"}})
			case "Browser.close":
				_ = writeFrame(map[string]any{"id": req.ID, "result": map[string]any{}})
				return
			}
		}
	}()

	// Verify request/response round-trip with a large NUL-delimited payload.
	res, err := c.call("", "Echo.large", map[string]any{"ok": true})
	if err != nil {
		t.Fatalf("Echo.large: %v", err)
	}
	var got struct{ Data string }
	if err := json.Unmarshal(res, &got); err != nil || got.Data != large {
		t.Fatalf("Echo.large length = %d, err = %v; want %d", len(got.Data), err, len(large))
	}

	// Verify error response handling.
	if _, err := c.call("", "Echo.fail", nil); err == nil || !strings.Contains(err.Error(), "bad params") {
		t.Fatalf("Echo.fail error = %v, want bad params", err)
	}

	// Verify out-of-band NUL-delimited event delivery.
	if err := writeFrame(map[string]any{"sessionId": "s1", "method": "Runtime.consoleAPICalled", "params": map[string]any{"type": "log"}}); err != nil {
		t.Fatal(err)
	}
	select {
	case ev := <-events:
		if ev.SessionID != "s1" || ev.Method != "Runtime.consoleAPICalled" {
			t.Fatalf("unexpected event: %+v", ev)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("timed out waiting for CDP event")
	}

	// Closing the server write pipe must fail in-flight and future calls immediately.
	fromSrvW.Close()
	if _, err := c.call("", "Echo.large", nil); err == nil || !strings.Contains(err.Error(), "closed") {
		t.Fatalf("call after EOF = %v, want closed error", err)
	}
	toSrvW.Close()
	<-srvDone
}

func TestBrowserStartupReportsExitAndCleansItsProfile(t *testing.T) {
	fakeBrowser(t, "echo 'browser startup rejected' >&2\nexit 23\n")
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	_, err := startBrowser(ctx)
	if err == nil || !strings.Contains(err.Error(), "exit status 23") || !strings.Contains(err.Error(), "browser startup rejected") {
		t.Fatalf("startup error = %v, want the exit status and browser stderr", err)
	}
	checkBrowserProfileRemoved(t)
}

func TestBrowserStartupHonorsCancellation(t *testing.T) {
	fakeBrowser(t, "exec sleep 60\n")
	ctx, cancel := context.WithCancel(t.Context())
	done := make(chan struct{})
	var err error
	go func() {
		_, err = startBrowser(ctx)
		close(done)
	}()
	t.Cleanup(func() { cancel(); <-done })
	// Cancel after the child has started and recorded its profile. Under load, a fixed deadline can expire before its shell ever runs.
	ready := time.NewTicker(10 * time.Millisecond)
	defer ready.Stop()
	timeout := time.NewTimer(10 * time.Second)
	defer timeout.Stop()
	waiting := true
	for waiting {
		select {
		case <-done:
			t.Fatalf("browser exited before cancellation: %v", err)
		case <-timeout.C:
			t.Fatal("fake browser did not record its profile")
		case <-ready.C:
			profile, readErr := os.ReadFile(os.Getenv("NSGO_TEST_BROWSER_PROFILE"))
			waiting = readErr != nil || len(profile) == 0
		}
	}
	start := time.Now()
	cancel()
	select {
	case <-done:
	case <-time.After(3 * time.Second):
		t.Fatal("canceled browser did not stop within 3s")
	}
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("startup error = %v, want context cancellation", err)
	}
	if elapsed := time.Since(start); elapsed > 3*time.Second {
		t.Fatalf("canceled browser took %s to stop", elapsed)
	}
	checkBrowserProfileRemoved(t)
}

func TestBrowserStartupOverPipeAndCleanClose(t *testing.T) {
	fakeCDPBrowser(t, "ready")
	ctx, cancel := context.WithTimeout(t.Context(), 20*time.Second)
	defer cancel()
	b, err := startBrowser(ctx)
	if err != nil {
		t.Fatal(err)
	}
	result, err := b.call("", "Browser.getVersion", nil)
	if err != nil || !strings.Contains(string(result), "fake") {
		t.Fatalf("Browser.getVersion = %s, %v", result, err)
	}
	start := time.Now()
	cancel()
	b.close()
	if elapsed := time.Since(start); elapsed > 5*time.Second {
		t.Errorf("closing took %s; the browser did not close promptly", elapsed)
	}
	if b.exitErr != nil {
		t.Errorf("the browser did not exit cleanly: %v", b.exitErr)
	}
	checkBrowserProfileRemoved(t)
}

func TestBrowserStartupCancelsTheHandshake(t *testing.T) {
	started := filepath.Join(t.TempDir(), "started")
	terminated := filepath.Join(t.TempDir(), "terminated")
	t.Setenv("NSGO_TEST_CDP_STARTED", started)
	t.Setenv("NSGO_TEST_BROWSER_TERMINATED", terminated)
	fakeCDPBrowser(t, "hang-handshake")

	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	result := make(chan error, 1)
	go func() { _, err := startBrowser(ctx); result <- err }()
	tick := time.NewTicker(10 * time.Millisecond)
	defer tick.Stop()
	deadline := time.NewTimer(10 * time.Second)
	defer deadline.Stop()
	for {
		if _, err := os.Stat(started); err == nil {
			break
		}
		select {
		case err := <-result:
			t.Fatalf("startup ended before its handshake: %v", err)
		case <-deadline.C:
			t.Fatal("the browser handshake did not start")
		case <-tick.C:
		}
	}
	cancel()
	select {
	case err := <-result:
		if !errors.Is(err, context.Canceled) {
			t.Errorf("startup error = %v, want context cancellation", err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("the browser handshake kept waiting after cancellation")
	}
	if runtime.GOOS == "darwin" || runtime.GOOS == "linux" {
		if _, err := os.Stat(terminated); err != nil {
			t.Fatalf("the browser did not receive SIGTERM: %v", err)
		}
	}
	checkBrowserProfileRemoved(t)
}

func TestBrowserOpensNoListeningTCPPort(t *testing.T) {
	if _, err := findBrowser(); err != nil {
		t.Skip(err)
	}
	ctx, cancel := context.WithTimeout(t.Context(), 30*time.Second)
	defer cancel()
	b, err := startBrowser(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer b.close()

	if _, err := os.Stat(filepath.Join(b.profile, "DevToolsActivePort")); !os.IsNotExist(err) {
		t.Fatalf("DevToolsActivePort unexpectedly exists: %v", err)
	}
	raw, err := b.call("", "SystemInfo.getProcessInfo", nil)
	if err != nil {
		t.Fatal(err)
	}
	var info struct {
		ProcessInfo []struct {
			ID int
		}
	}
	if err := json.Unmarshal(raw, &info); err != nil {
		t.Fatal(err)
	}
	if len(info.ProcessInfo) == 0 {
		t.Fatalf("SystemInfo.getProcessInfo returned no PIDs: %s", raw)
	}
	var pids []int
	for _, p := range info.ProcessInfo {
		if p.ID > 0 {
			pids = append(pids, p.ID)
		}
	}
	if listeners := listeningTCPSockets(t, pids); listeners != "" {
		t.Fatalf("headless browser opened listening TCP socket(s):\n%s", listeners)
	}
}

func listeningTCPSockets(t *testing.T, pids []int) string {
	t.Helper()
	switch runtime.GOOS {
	case "darwin":
		var pidStrs []string
		for _, pid := range pids {
			pidStrs = append(pidStrs, strconv.Itoa(pid))
		}
		ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
		defer cancel()
		cmd := exec.CommandContext(ctx, "/usr/sbin/lsof", "-nP", "-a", "-p", strings.Join(pidStrs, ","), "-iTCP", "-sTCP:LISTEN")
		out, err := cmd.Output()
		if err != nil {
			// lsof exits 1 when no matching files/sockets exist.
			if exit, ok := errors.AsType[*exec.ExitError](err); ok && exit.ExitCode() == 1 && len(bytes.TrimSpace(out)) == 0 {
				return ""
			}
			t.Fatalf("lsof failed: %v\n%s", err, out)
		}
		return strings.TrimSpace(string(out))
	case "linux":
		inodes := map[string]int{}
		for _, pid := range pids {
			entries, err := os.ReadDir("/proc/" + strconv.Itoa(pid) + "/fd")
			if err != nil {
				continue
			}
			for _, e := range entries {
				target, err := os.Readlink(filepath.Join("/proc", strconv.Itoa(pid), "fd", e.Name()))
				if err != nil {
					continue
				}
				if inner, ok := strings.CutPrefix(target, "socket:["); ok {
					inodes[strings.TrimSuffix(inner, "]")] = pid
				}
			}
		}
		var found []string
		for _, procNet := range []string{"/proc/net/tcp", "/proc/net/tcp6"} {
			data, err := os.ReadFile(procNet)
			if err != nil {
				continue
			}
			for i, line := range strings.Split(string(data), "\n") {
				if i == 0 {
					continue
				}
				fields := strings.Fields(line)
				// Column 3 is st ("0A" == TCP_LISTEN), column 9 is inode.
				if len(fields) >= 10 && fields[3] == "0A" {
					if pid, ok := inodes[fields[9]]; ok {
						found = append(found, fmt.Sprintf("pid=%d %s local=%s", pid, procNet, fields[1]))
					}
				}
			}
		}
		return strings.Join(found, "\n")
	default:
		return ""
	}
}

func fakeBrowser(t *testing.T, body string) {
	t.Helper()
	if runtime.GOOS == "windows" {
		t.Skip("the fake browser uses a POSIX shell")
	}
	dir := t.TempDir()
	t.Setenv("NSGO_TEST_BROWSER_PROFILE", filepath.Join(dir, "profile"))
	script := "#!/bin/sh\nfor arg do\ncase $arg in\n--user-data-dir=*) printf '%s' \"${arg#*=}\" > \"$NSGO_TEST_BROWSER_PROFILE\";;\nesac\ndone\n" + body
	path := filepath.Join(dir, "browser")
	if err := os.WriteFile(path, []byte(script), 0o700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("NSGO_BROWSER", path)
}

func checkBrowserProfileRemoved(t *testing.T) {
	t.Helper()
	profile, err := os.ReadFile(os.Getenv("NSGO_TEST_BROWSER_PROFILE"))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(string(profile)); !os.IsNotExist(err) {
		t.Fatalf("browser profile still exists: %v", err)
	}
}
