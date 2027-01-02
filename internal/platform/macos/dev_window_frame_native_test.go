//go:build darwin && !ios && nsgodev

package macos

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"

	"github.com/ebitengine/purego/objc"

	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/desktop"
	"github.com/nsgo-dev/nsgo/internal/driver"
	"github.com/nsgo-dev/nsgo/internal/platform/apple"
)

// TestDevWindowFrameRestoresFullScreenNative runs an app twice with one dev session's frame file, as nsgo dev's restarts do: the first stays in full screen until the second shows its window, which enters full screen unasked while the first's Space closes, and leaves it for the frame it had before.
func TestDevWindowFrameRestoresFullScreenNative(t *testing.T) {
	if testing.Short() {
		t.Skip("enters a native full screen Space")
	}
	// Run owns the AppKit loop of its process.
	const child, unseen = "NSGO_TEST_DEV_FULLSCREEN_RUN", "NSGO_TEST_DEV_FULLSCREEN_UNSEEN"
	if run := os.Getenv(child); run != "" {
		path := os.Getenv(devWindowFrameEnv)
		devReplacesProcess = func() bool { return run == "restore" && os.Getenv(unseen) == "" }
		opened := make(chan *core.Scope, 1)
		done := make(chan error, 1)
		go func() {
			done <- exerciseDevFullScreen(run, path, opened)
			apple.OnMain(finish)
		}()
		onMain(func() {
			Run(core.AppRoot(func(cx *core.Scope) {
				cx.SetMainView(func(cx *core.Scope) core.Node {
					opened <- cx
					return core.View{}
				})
			}), Options{Title: "NSGo dev full screen", Width: 420, Height: 260, ID: "dev.nsgo.test.dev-fullscreen", SkipSingleInstance: true})
		})
		select {
		case err := <-done:
			if err != nil {
				t.Fatal(err)
			}
		default:
			t.Fatal("the AppKit loop exited before the checks finished")
		}
		return
	}
	t.Run("waits for the Space to close", func(t *testing.T) { testDevFullScreenRestart(t, child) })
	// It asks too early, and again once AppKit refused.
	t.Run("asks again", func(t *testing.T) { testDevFullScreenRestart(t, child, unseen+"=1") })
}

func testDevFullScreenRestart(t *testing.T, child string, env ...string) {
	path, home := filepath.Join(t.TempDir(), "frame"), t.TempDir()
	ctx, cancel := context.WithTimeout(t.Context(), time.Minute)
	defer cancel()
	start := func(run string) (*exec.Cmd, *bytes.Buffer) {
		out := new(bytes.Buffer)
		cmd := exec.CommandContext(ctx, os.Args[0], "-test.run=^TestDevWindowFrameRestoresFullScreenNative$", "-test.v")
		cmd.Env = append(append(os.Environ(), env...), child+"="+run, devWindowFrameEnv+"="+path, "HOME="+home)
		cmd.Stdout, cmd.Stderr = out, out
		if err := cmd.Start(); err != nil {
			t.Fatal(err)
		}
		return cmd, out
	}
	first, firstOut := start("enter")
	exited := make(chan error, 1)
	go func() { exited <- first.Wait() }()
	for !devFileExists(path + ".entered") {
		select {
		case err := <-exited:
			t.Fatalf("enter: %v\n%s", err, firstOut)
		case <-time.After(20 * time.Millisecond):
		}
	}
	second, secondOut := start("restore")
	if err := second.Wait(); err != nil {
		t.Errorf("restore: %v\n%s", err, secondOut)
	}
	// A second run that failed before it showed left the first open.
	_ = os.WriteFile(path+".shown", nil, 0o600)
	if err := <-exited; err != nil {
		t.Errorf("enter: %v\n%s", err, firstOut)
	}
}

func devFileExists(path string) bool {
	_, err := os.Stat(path)
	return err == nil
}

func exerciseDevFullScreen(run, path string, opened <-chan *core.Scope) error {
	await := func(check func() bool) bool {
		for deadline := time.Now().Add(10 * time.Second); time.Now().Before(deadline); time.Sleep(20 * time.Millisecond) {
			result := make(chan bool, 1)
			apple.OnMain(func() { result <- check() })
			select {
			case ok := <-result:
				if ok {
					return true
				}
			case <-time.After(5 * time.Second):
				return false
			}
		}
		return false
	}
	saved := func() (state devWindowState) {
		if data, err := os.ReadFile(path); err == nil {
			_ = json.Unmarshal(data, &state)
		}
		return state
	}
	cx := <-opened
	var s *surface
	if !await(func() bool {
		for open := range surfaces {
			if open.ownWindow() && !open.showFirst && objc.Send[bool](open.window, sel("isVisible")) {
				s = open
			}
		}
		return s != nil
	}) {
		return errors.New("the app opened no window in a live AppKit session")
	}
	settled := func(on bool) func() bool {
		return func() bool {
			full := objc.Send[uint](s.window, selStyleMask)&maskFullScreen != 0
			return full == on && !s.fullScreenTransition.busy && s.fullScreenTransition.next == nil && s.env.FullScreen == on
		}
	}
	want := driver.WindowFrame{Move: true, X: 210, Y: 140, Width: 460, Height: 330}
	regular := func() bool { return s.windowFrame() == want && saved().Frame == want && !saved().FullScreen }

	if run == "enter" {
		cx.Post(func() { desktop.SetWindowFrame(cx, want) })
		if !await(regular) {
			return fmt.Errorf("the regular frame was not saved: %+v", saved())
		}
		cx.Post(func() { desktop.SetFullScreen(cx, true) })
		if !await(settled(true)) {
			return errors.New("the window did not enter full screen")
		}
		if !await(func() bool { return saved().FullScreen && saved().Frame == want }) {
			return fmt.Errorf("full screen was not saved with the regular frame: %+v", saved())
		}
		if err := os.WriteFile(path+".entered", nil, 0o600); err != nil {
			return err
		}
		for deadline := time.Now().Add(30 * time.Second); !devFileExists(path + ".shown"); time.Sleep(time.Millisecond) {
			if time.Now().After(deadline) {
				return errors.New("the second run showed no window")
			}
		}
		return nil
	}
	if state := saved(); !state.FullScreen || state.Frame != want {
		return fmt.Errorf("the first run left %+v", state)
	}
	if err := os.WriteFile(path+".shown", nil, 0o600); err != nil {
		return err
	}
	if !await(settled(true)) {
		return errors.New("the restarted window did not enter full screen")
	}
	if state := saved(); !state.FullScreen || state.Frame != want {
		return fmt.Errorf("restoring full screen saved %+v", state)
	}
	cx.Post(func() { desktop.SetFullScreen(cx, false) })
	if !await(settled(false)) {
		return errors.New("the restored window did not leave full screen")
	}
	if !await(regular) {
		return fmt.Errorf("the window left full screen for %+v, want %+v; saved %+v", s.windowFrame(), want, saved())
	}
	return nil
}
