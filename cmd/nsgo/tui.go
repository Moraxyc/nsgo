package main

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"time"
)

// tuiTarget names a console binary separately from the same OS's GUI app.
func tuiTarget(goos, arch string) string {
	if goos == "darwin" {
		goos = "macos"
	}
	return "tui_" + goos + "_" + goArchName(arch)
}
func tuiEnv(target string) ([]string, error) {
	return tuiEnvFor(context.Background(), nil, target)
}

func tuiTargetSpec(target string) (canonical, goos, goarch string, err error) {
	if target == "tui" {
		target = tuiTarget(runtime.GOOS, runtime.GOARCH)
	}
	parts := strings.Split(target, "_")
	if len(parts) != 3 || parts[0] != "tui" {
		return "", "", "", fmt.Errorf("invalid terminal target %q", target)
	}
	osname := parts[1]
	if osname == "macos" {
		osname = "darwin"
	}
	if osname != "darwin" && osname != "linux" && osname != "windows" {
		return "", "", "", fmt.Errorf("invalid terminal OS %q", parts[1])
	}
	if parts[2] != "arm64" && parts[2] != "x64" {
		return "", "", "", fmt.Errorf("invalid terminal architecture %q", parts[2])
	}
	return target, osname, goArch(parts[2]), nil
}

func tuiEnvFor(ctx context.Context, p *project, target string) ([]string, error) {
	canonical, osname, arch, err := tuiTargetSpec(target)
	if err != nil {
		return nil, err
	}
	if osname == "darwin" {
		return macOSEnvForTarget(ctx, p, canonical, arch, "")
	}
	return []string{"GOOS=" + osname, "GOARCH=" + arch, cgoEnvValue(p.targetCgoEnabled(canonical))}, nil
}

func tuiListEnv(cgoEnabled func(string) bool, target string) ([]string, error) {
	canonical, osname, arch, err := tuiTargetSpec(target)
	if err != nil {
		return nil, err
	}
	enabled := false
	if cgoEnabled != nil {
		enabled = cgoEnabled(canonical)
	}
	return []string{"GOOS=" + osname, "GOARCH=" + arch, cgoEnvValue(enabled)}, nil
}
func tuiBinary(p *project, dir, target string) string {
	extension := ""
	if strings.Contains(target, "_windows_") {
		extension = ".exe"
	}
	return filepath.Join(dir, p.outputStem()+extension)
}

// buildTUI makes a console executable and its resources, with no GUI
// subsystem, platform toolkit, window metadata or installer.
func buildTUI(ctx context.Context, p *project, dir, target string) error {
	env, err := tuiEnvFor(ctx, p, target)
	if err != nil {
		return err
	}
	if err = goBuildWith(ctx, p, tuiBinary(p, dir, target), env, buildExtra{tags: []string{"nsgotui"}, target: target}); err != nil {
		return err
	}
	if err := copyResources(p, dir); err != nil {
		return err
	}
	if err := addTUILibraries(ctx, p, dir, target); err != nil {
		return err
	}
	return p.checkBuiltDesktopCgoDeps(target, dir, tuiBinary(p, dir, target))
}

// tuiDevStage builds each TUI dev iteration into a fresh staging directory so a
// failed rebuild leaves the running app's executable, resources and native
// libraries untouched, and removes retired directories after handoff.
type tuiDevStage struct {
	mu              sync.Mutex
	builtDir        string
	pendingBuildDir string
	pendingCleanup  []string
}

func (s *tuiDevStage) build(ctx context.Context, p *project, target string, builder func(context.Context, *project, string, string) error) (string, error) {
	s.prunePendingCleanup()
	base := p.cache("dev", "tui")
	if err := os.MkdirAll(base, 0o755); err != nil {
		return "", err
	}
	dir, err := os.MkdirTemp(base, "app-")
	if err != nil {
		return "", err
	}
	if err := builder(ctx, p, dir, target); err != nil {
		_ = removeStagedDir(dir)
		return "", err
	}
	s.mu.Lock()
	unstarted := s.pendingBuildDir
	s.builtDir = dir
	s.pendingBuildDir = dir
	s.mu.Unlock()
	if unstarted != "" && unstarted != dir {
		s.retireDir(unstarted)
	}
	return dir, nil
}

func (s *tuiDevStage) claimDir() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	dir := s.builtDir
	if s.pendingBuildDir == dir {
		s.pendingBuildDir = ""
	}
	return dir
}

func (s *tuiDevStage) retireDir(dir string) {
	if dir == "" {
		return
	}
	if err := removeStagedDir(dir); err != nil {
		s.mu.Lock()
		s.pendingCleanup = append(s.pendingCleanup, dir)
		s.mu.Unlock()
	}
}

func (s *tuiDevStage) prunePendingCleanup() {
	s.mu.Lock()
	dirs := s.pendingCleanup
	s.pendingCleanup = nil
	s.mu.Unlock()
	var remaining []string
	for _, d := range dirs {
		if err := os.RemoveAll(d); err != nil && !os.IsNotExist(err) {
			remaining = append(remaining, d)
		}
	}
	if len(remaining) > 0 {
		s.mu.Lock()
		s.pendingCleanup = append(s.pendingCleanup, remaining...)
		s.mu.Unlock()
	}
}

func (s *tuiDevStage) close() {
	s.mu.Lock()
	pending := s.pendingBuildDir
	s.pendingBuildDir = ""
	s.mu.Unlock()
	if pending != "" {
		_ = removeStagedDir(pending)
	}
	s.prunePendingCleanup()
}

func tuiSession(opts devOptions) session {
	return tuiSessionWithBuilder(opts, buildTUI)
}

func tuiSessionWithBuilder(opts devOptions, builder func(context.Context, *project, string, string) error) session {
	target := tuiTarget(runtime.GOOS, runtime.GOARCH)
	var stage tuiDevStage
	return session{
		build: func(ctx context.Context, p *project) error {
			_, err := stage.build(ctx, p, target, builder)
			return err
		},
		start: func(ctx context.Context, p *project) (app, error) {
			if opts.debugger != nil {
				return app{}, fmt.Errorf("terminal development does not support -debug")
			}
			dir := stage.claimDir()
			if dir == "" {
				return app{}, fmt.Errorf("no built terminal app to start")
			}
			logPath := p.cache("tui.log")
			if err := os.MkdirAll(filepath.Dir(logPath), 0o755); err != nil {
				stage.retireDir(dir)
				return app{}, err
			}
			log, err := os.OpenFile(logPath, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o600)
			if err != nil {
				stage.retireDir(dir)
				return app{}, err
			}
			note("terminal diagnostics: %s; Ctrl+C exits", rel(logPath))
			out.Lock()
			out.clear()
			out.terminalLog = log
			out.Unlock()
			var once sync.Once
			restore := func() { once.Do(func() { out.Lock(); out.terminalLog = nil; out.Unlock(); log.Close() }) }
			cmd := exec.Command(tuiBinary(p, dir, target), opts.processArgs()...)
			cmd.Dir = p.Dir
			cmd.Env = append(os.Environ(), devEnv(opts)...)
			cmd.Stdin = os.Stdin
			cmd.Stdout, cmd.Stderr = log, log
			setupTUIProcess(cmd)
			if err := cmd.Start(); err != nil {
				restore()
				stage.retireDir(dir)
				return app{}, err
			}
			done := make(chan struct{})
			var waitErr error
			go func() { waitErr = cmd.Wait(); close(done) }()
			var retireOnce sync.Once
			stop := func() {
				select {
				case <-done:
				default:
					stopTUIProcess(cmd)
					select {
					case <-done:
					case <-time.After(3 * time.Second):
						cmd.Process.Kill()
						<-done
					}
				}
				restore()
				retireOnce.Do(func() { stage.retireDir(dir) })
			}
			wait := func(ctx context.Context) error {
				select {
				case <-done:
					restore()
					return waitErr
				case <-ctx.Done():
					return ctx.Err()
				}
			}
			return app{stop: stop, wait: wait}, nil
		},
		close: stage.close,
	}
}

func tuiTestRunner(ctx context.Context, p *project, dir string) (targetRunner, error) {
	target := tuiTarget(runtime.GOOS, runtime.GOARCH)
	if err := buildTUI(ctx, p, dir, target); err != nil {
		return targetRunner{}, err
	}
	return targetRunner{run: func(ctx context.Context, args, env []string, out io.Writer) (int, error) {
		// The backend draws on /dev/tty or CONOUT$, while the test protocol
		// is buffered until Fini has restored the caller's terminal.
		var output bytes.Buffer
		code, err := runLocal(ctx, tuiBinary(p, dir, target), p.Dir, args, env, &output)
		if _, writeErr := io.Copy(out, &output); err == nil {
			err = writeErr
		}
		return code, err
	}, close: func() {}}, nil
}

func runTUIExecutable(ctx context.Context, bin string) error {
	cmd := exec.Command(bin)
	cmd.Stdin, cmd.Stdout, cmd.Stderr = os.Stdin, os.Stdout, os.Stderr
	setupTUIProcess(cmd)
	if err := cmd.Start(); err != nil {
		return err
	}
	done := make(chan error, 1)
	go func() { done <- cmd.Wait() }()
	select {
	case err := <-done:
		return err
	case <-ctx.Done():
		stopTUIProcess(cmd)
		select {
		case <-done:
		case <-time.After(3 * time.Second):
			cmd.Process.Kill()
			<-done
		}
		return ctx.Err()
	}
}
