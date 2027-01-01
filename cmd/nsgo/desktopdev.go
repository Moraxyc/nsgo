package main

import (
	"bytes"
	"context"
	"crypto/sha256"
	"fmt"
	"io"
	"io/fs"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"time"
)

// desktopResourcesInputs fingerprints files under the project's resources
// directories so asset-only changes can be distinguished from Go or config edits.
func desktopResourcesInputs(p *project) string {
	var b strings.Builder
	for _, root := range p.resourceRoots() {
		filepath.WalkDir(root, func(p string, d fs.DirEntry, err error) error {
			if err != nil || d.IsDir() {
				return nil
			}
			if fi, err := os.Stat(p); err == nil {
				fmt.Fprintf(&b, "%q %o %d %d\n", p, fi.Mode(), fi.Size(), fi.ModTime().UnixNano())
			}
			return nil
		})
	}
	return b.String()
}

// desktopResourcesList returns the slash-separated relative paths of runtime
// resources copied from resources/ into a desktop package root.
func desktopResourcesList(p *project) []string {
	var files []string
	_ = walkResourcesFiltered(p, nil, func(rel string, _ []byte, _ fs.FileMode) error {
		if (p.channel() == channelSteam || p.steamDevelopment()) && strings.EqualFold(path.Base(rel), steamAppIDFile) {
			return nil
		}
		files = append(files, rel)
		return nil
	})
	return files
}

// syncCopiedResources copies the project's current runtime resources into root
// and removes any previously copied resource files that no longer exist.
func syncCopiedResources(p *project, root string, prevFiles []string) ([]string, error) {
	var nextFiles []string
	seen := make(map[string]bool, len(prevFiles))
	err := walkResourcesFiltered(p, nil, func(rel string, data []byte, mode fs.FileMode) error {
		if (p.channel() == channelSteam || p.steamDevelopment()) && strings.EqualFold(path.Base(rel), steamAppIDFile) {
			return nil
		}
		seen[rel] = true
		nextFiles = append(nextFiles, rel)
		return writeResource(root, rel, data, mode)
	})
	if err != nil {
		return nil, err
	}
	for _, old := range prevFiles {
		if !seen[old] {
			_ = os.Remove(filepath.Join(root, filepath.FromSlash(old)))
		}
	}
	return nextFiles, nil
}

// desktopConfigInputs fingerprints non-Go, non-resources inputs that affect a
// Windows or Linux desktop dev build (nsgo.yaml, icons, catalogs, metadata).
func desktopConfigInputs(p *project, system string) string {
	var b strings.Builder
	fmt.Fprintf(&b, "meta %q %q %q %q %t %t %d %t\n",
		system, p.Name, p.ID, p.Version, p.Release, p.devDebug, len(p.Commands), p.windowsCommandLine())
	if data, err := os.ReadFile(filepath.Join(p.Dir, manifestFileName)); err == nil {
		fmt.Fprintf(&b, "nsgo.yaml %x\n", sha256.Sum256(data))
	}
	var paths []string
	for _, name := range []string{"Icon.png", "Icon-dev.png", "Icon.svg", "Icon-dev.svg", "Icon.ico", "Icon-dev.ico"} {
		paths = append(paths, filepath.Join(p.Dir, assetsDir, name))
	}
	for _, iconPath := range []string{p.Icon.PNG, p.Icon.SVG, p.Icon.Windows, p.Icon.Linux} {
		if iconPath != "" {
			paths = append(paths, iconPath)
		}
	}
	if p.I18n.Dir != "" {
		paths = append(paths, p.I18n.Dir)
	}
	for _, root := range paths {
		filepath.WalkDir(root, func(fp string, d fs.DirEntry, err error) error {
			if err != nil || d.IsDir() {
				return nil
			}
			if fi, err := os.Stat(fp); err == nil {
				fmt.Fprintf(&b, "%q %o %d %d\n", fp, fi.Mode(), fi.Size(), fi.ModTime().UnixNano())
			}
			return nil
		})
	}
	return b.String()
}

func linuxWatchInputs(p *project) string {
	return desktopConfigInputs(p, "linux") + desktopResourcesInputs(p)
}

func windowsWatchInputs(p *project) string {
	return desktopConfigInputs(p, "windows") + desktopResourcesInputs(p)
}

func desktopBinaryReady(bin string) bool {
	if bin == "" {
		return false
	}
	fi, err := os.Lstat(bin)
	return err == nil && fi.Mode().IsRegular()
}

// desktopNativeInputs fingerprints the native shared libraries linked into a
// Linux or Windows desktop dev build (libghostty-vt and nsgo-natives.yaml).
func desktopNativeInputs(ctx context.Context, p *project, system, arch string) (string, error) {
	type pkgDir struct {
		imp, dir string
	}
	var list []pkgDir
	if len(p.devPackages) > 0 && runtime.GOOS == system && arch == runtime.GOARCH {
		list = make([]pkgDir, 0, len(p.devPackages))
		for _, g := range p.devPackages {
			if g.dir != "" && !g.standard {
				list = append(list, pkgDir{imp: g.importPath, dir: g.dir})
			}
		}
	} else {
		env := []string{"GOOS=" + system, "GOARCH=" + arch, cgoEnvValue(p.targetCgoEnabled(system + "_" + goArchName(arch)))}
		tags, err := goTags(ctx, p, env)
		if err != nil {
			return "", err
		}
		args := append([]string{"list", "-deps"}, tagsArgs(tags)...)
		args = append(args, "-f", "{{.ImportPath}}\t{{.Dir}}", ".")
		cmd := exec.CommandContext(ctx, "go", args...)
		cmd.Dir = p.Dir
		cmd.Env = append(os.Environ(), env...)
		var stderr bytes.Buffer
		cmd.Stderr = &stderr
		out, err := cmd.Output()
		if err != nil {
			return "", fmt.Errorf("go list: %w\n%s", err, stderr.Bytes())
		}
		for line := range strings.SplitSeq(strings.TrimSpace(string(out)), "\n") {
			imp, dir, ok := strings.Cut(line, "\t")
			if ok && dir != "" {
				list = append(list, pkgDir{imp: imp, dir: dir})
			}
		}
	}
	ghosttyName := "libghostty-vt.so"
	if system == "windows" {
		ghosttyName = "ghostty-vt.dll"
	}
	target := system + "_" + goArchName(arch)
	var b strings.Builder
	for _, entry := range list {
		imp, dir := entry.imp, entry.dir
		if imp == ghosttyPackage {
			lib := filepath.Join(dir, "lib", system+"-"+arch, ghosttyName)
			if fi, err := os.Stat(lib); err == nil {
				fmt.Fprintf(&b, "ghostty %q %d %d\n", lib, fi.Size(), fi.ModTime().UnixNano())
			} else {
				fmt.Fprintf(&b, "ghostty %q missing\n", lib)
			}
		}
		manifest := filepath.Join(dir, nativeManifestName)
		if data, err := os.ReadFile(manifest); err == nil {
			fmt.Fprintf(&b, "natives %q %x\n", imp, sha256.Sum256(data))
			if m, err := readNativeManifest(dir); err == nil && m != nil {
				for _, lib := range m.Libraries[target] {
					if lib.Path != "" {
						if fi, err := os.Stat(filepath.Join(dir, filepath.FromSlash(lib.Path))); err == nil {
							fmt.Fprintf(&b, "native-file %q %d %d\n", lib.Path, fi.Size(), fi.ModTime().UnixNano())
						}
					}
				}
			}
		}
	}
	return b.String(), nil
}

// copyOrHardlinkFile places src at dst using a hard link when supported, falling
// back to a regular byte copy across filesystems or locked files.
func copyOrHardlinkFile(src, dst string) error {
	if err := os.MkdirAll(filepath.Dir(dst), 0o755); err != nil {
		return err
	}
	if err := os.Link(src, dst); err == nil {
		return nil
	}
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()
	fi, err := in.Stat()
	if err != nil {
		return err
	}
	out, err := os.OpenFile(dst, os.O_WRONLY|os.O_CREATE|os.O_TRUNC, fi.Mode().Perm())
	if err != nil {
		return err
	}
	_, copyErr := io.Copy(out, in)
	closeErr := out.Close()
	if copyErr != nil {
		return copyErr
	}
	return closeErr
}

// copyDirExcept copies all regular files from srcDir into dstDir, skipping any
// slash-separated relative path present in skip.
func copyDirExcept(srcDir, dstDir string, skip map[string]bool) error {
	return filepath.WalkDir(srcDir, func(fp string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, err := filepath.Rel(srcDir, fp)
		if err != nil || rel == "." {
			return err
		}
		slashRel := filepath.ToSlash(rel)
		if skip[slashRel] {
			if d.IsDir() {
				return filepath.SkipDir
			}
			return nil
		}
		if d.IsDir() {
			return os.MkdirAll(filepath.Join(dstDir, rel), 0o755)
		}
		return copyOrHardlinkFile(fp, filepath.Join(dstDir, rel))
	})
}

// removeStagedDir removes dir with brief retries to tolerate transient file
// handle delays after terminating a Windows process.
func removeStagedDir(dir string) error {
	if dir == "" {
		return nil
	}
	var err error
	for attempt := range 5 {
		err = os.RemoveAll(dir)
		if err == nil || os.IsNotExist(err) {
			return nil
		}
		time.Sleep(time.Duration(attempt+1) * 15 * time.Millisecond)
	}
	return err
}

// linuxDevStage tracks the Linux dev build directory so Go-only edits swap the
// binary atomically in place (giving it a new inode for safe process overlap),
// asset-only edits sync resources without recompiling Go, and full rebuilds
// stage into a sibling directory so a failed build never breaks the running app.
type linuxDevStage struct {
	dir, name, id, arch string
	configInputs        string
	resourcesInputs     string
	nativeInputs        string
	goInputs            string
	resourceFiles       []string

	mu      sync.Mutex
	retired []string
}

func (s *linuxDevStage) build(ctx context.Context, p *project, dir, arch string) (mode string, err error) {
	s.cleanupRetired()
	configInputs := desktopConfigInputs(p, "linux")
	resourcesInputs := desktopResourcesInputs(p)
	bin := filepath.Join(dir, p.outputStem())
	sameMeta := s.dir == dir && s.name == p.Name && s.id == p.ID && s.arch == arch &&
		s.configInputs == configInputs && desktopBinaryReady(bin)

	if sameMeta {
		nativeInputs, nativeErr := desktopNativeInputs(ctx, p, "linux", arch)
		sameNative := nativeErr != nil || nativeInputs == s.nativeInputs
		if sameNative && p.devGoFingerprint != "" && p.devGoFingerprint == s.goInputs && resourcesInputs != s.resourcesInputs {
			stage(ctx, "syncing resources")
			nextFiles, err := syncCopiedResources(p, dir, s.resourceFiles)
			if err != nil {
				return "", err
			}
			s.resourcesInputs = resourcesInputs
			s.resourceFiles = nextFiles
			p.devBuildMode = "assets-only"
			return "assets-only", nil
		}
		if sameNative && len(p.Commands) == 0 && resourcesInputs == s.resourcesInputs {
			if err := updateLinuxDevBinary(ctx, p, dir, arch); err != nil {
				return "", err
			}
			s.goInputs = p.devGoFingerprint
			p.devBuildMode = "go-inplace"
			return "go-inplace", nil
		}
	}

	parent := filepath.Dir(dir)
	if err := os.MkdirAll(parent, 0o755); err != nil {
		return "", err
	}
	stageDir, err := os.MkdirTemp(parent, ".nsgo-linux-stage-*")
	if err != nil {
		return "", err
	}
	if err := buildLinux(ctx, p, stageDir, arch); err != nil {
		_ = os.RemoveAll(stageDir)
		return "", err
	}
	// Swap the completed staging directory into dir atomically while retiring
	// the old directory for deferred removal after any overlapping process exits.
	var retiredDir string
	if _, statErr := os.Stat(dir); statErr == nil {
		retiredDir = fmt.Sprintf("%s.retired-%d", dir, time.Now().UnixNano())
		if err := os.Rename(dir, retiredDir); err != nil {
			_ = os.RemoveAll(stageDir)
			return "", err
		}
	}
	if err := os.Rename(stageDir, dir); err != nil {
		if retiredDir != "" {
			_ = os.Rename(retiredDir, dir)
		}
		_ = os.RemoveAll(stageDir)
		return "", err
	}
	if retiredDir != "" {
		s.mu.Lock()
		s.retired = append(s.retired, retiredDir)
		s.mu.Unlock()
	}

	nativeInputs, _ := desktopNativeInputs(ctx, p, "linux", arch)
	s.dir = dir
	s.name = p.Name
	s.id = p.ID
	s.arch = arch
	s.configInputs = configInputs
	s.resourcesInputs = resourcesInputs
	s.nativeInputs = nativeInputs
	s.goInputs = p.devGoFingerprint
	s.resourceFiles = desktopResourcesList(p)
	p.devBuildMode = "full"
	return "full", nil
}

func (s *linuxDevStage) cleanupRetired() {
	s.mu.Lock()
	dirs := s.retired
	s.retired = nil
	s.mu.Unlock()
	var keep []string
	for _, d := range dirs {
		if err := os.RemoveAll(d); err != nil && !os.IsNotExist(err) {
			keep = append(keep, d)
		}
	}
	if len(keep) > 0 {
		s.mu.Lock()
		s.retired = append(s.retired, keep...)
		s.mu.Unlock()
	}
}

// updateLinuxDevBinary compiles the Go executable to a sibling temporary file
// inside dir and atomically renames it over <dir>/<name> so a running process
// continues executing on its previous inode during overlap handoff.
func updateLinuxDevBinary(ctx context.Context, p *project, dir, arch string) error {
	bin := filepath.Join(dir, p.outputStem())
	tmp, err := os.CreateTemp(dir, ".nsgo-bin-*")
	if err != nil {
		return err
	}
	tmpPath := tmp.Name()
	tmp.Close()
	defer os.Remove(tmpPath)

	env, err := desktopEnv(ctx, p, "linux", arch)
	if err != nil {
		return err
	}
	if err := goBuildWith(ctx, p, tmpPath, env, buildExtra{target: "linux_" + goArchName(arch)}); err != nil {
		return err
	}
	if err := os.Chmod(tmpPath, 0o755); err != nil {
		return err
	}
	return os.Rename(tmpPath, bin)
}

// windowsDevStage manages versioned staging directories (<nativeDir>/app-*) on
// Windows so a running executable stays unlocked during rebuilds and overlap
// handoff, reuses unchanged DLLs/assets on Go-only edits, syncs resources
// without recompiling Go on asset-only edits, and retries cleanup of retired dirs.
type windowsDevStage struct {
	lastDir         string
	name, id, arch  string
	configInputs    string
	resourcesInputs string
	nativeInputs    string
	goInputs        string
	resourceFiles   []string
	pendingBuildDir string

	mu             sync.Mutex
	pendingCleanup []string
}

func (s *windowsDevStage) build(ctx context.Context, p *project, opts devOptions, arch string) (dir string, mode string, err error) {
	s.prunePendingCleanup()
	if opts.debugger != nil {
		dir = opts.desktopBuildDir(p, "windows")
		os.RemoveAll(dir)
		if err := os.MkdirAll(dir, 0o755); err != nil {
			return "", "", err
		}
		if err := buildWindows(ctx, p, dir, arch); err != nil {
			os.RemoveAll(dir)
			return "", "", err
		}
		p.devBuildMode = "full"
		return dir, "full", nil
	}

	dir, err = os.MkdirTemp(opts.nativeDir, "app-")
	if err != nil {
		return "", "", err
	}

	configInputs := desktopConfigInputs(p, "windows")
	resourcesInputs := desktopResourcesInputs(p)
	prevBin := filepath.Join(s.lastDir, p.outputStem()+".exe")
	sameMeta := s.lastDir != "" && s.name == p.Name && s.id == p.ID && s.arch == arch &&
		s.configInputs == configInputs && desktopBinaryReady(prevBin)

	if sameMeta {
		nativeInputs, nativeErr := desktopNativeInputs(ctx, p, "windows", arch)
		sameNative := nativeErr != nil || nativeInputs == s.nativeInputs

		// Asset-only fast path: reuse compiled .exe, DLLs, and commands; copy updated resources.
		if sameNative && p.devGoFingerprint != "" && p.devGoFingerprint == s.goInputs && resourcesInputs != s.resourcesInputs {
			stage(ctx, "syncing resources")
			skip := make(map[string]bool, len(s.resourceFiles))
			for _, rel := range s.resourceFiles {
				skip[rel] = true
			}
			if err := copyDirExcept(s.lastDir, dir, skip); err == nil {
				if err := copyResources(p, dir); err == nil {
					s.lastDir = dir
					s.resourcesInputs = resourcesInputs
					s.resourceFiles = desktopResourcesList(p)
					s.pendingBuildDir = dir
					p.devBuildMode = "assets-only"
					return dir, "assets-only", nil
				}
			}
			// Fall back cleanly to a full staged build on copy failure.
			_ = os.RemoveAll(dir)
			if dir, err = os.MkdirTemp(opts.nativeDir, "app-"); err != nil {
				return "", "", err
			}
		}

		// Go-only fast path: reuse sibling DLLs/resources from previous stage and compile only the Go exe.
		if sameNative && len(p.Commands) == 0 && !p.windowsCommandLine() && resourcesInputs == s.resourcesInputs {
			skip := map[string]bool{p.outputStem() + ".exe": true}
			if err := copyDirExcept(s.lastDir, dir, skip); err == nil {
				if _, err := compileWindowsExe(ctx, p, dir, arch); err != nil {
					_ = removeStagedDir(dir)
					return "", "", err
				}
				s.lastDir = dir
				s.goInputs = p.devGoFingerprint
				s.pendingBuildDir = dir
				p.devBuildMode = "go-staged"
				return dir, "go-staged", nil
			}
			_ = os.RemoveAll(dir)
			if dir, err = os.MkdirTemp(opts.nativeDir, "app-"); err != nil {
				return "", "", err
			}
		}
	}

	if err := buildWindows(ctx, p, dir, arch); err != nil {
		_ = removeStagedDir(dir)
		return "", "", err
	}
	nativeInputs, _ := desktopNativeInputs(ctx, p, "windows", arch)
	s.lastDir = dir
	s.name = p.Name
	s.id = p.ID
	s.arch = arch
	s.configInputs = configInputs
	s.resourcesInputs = resourcesInputs
	s.nativeInputs = nativeInputs
	s.goInputs = p.devGoFingerprint
	s.resourceFiles = desktopResourcesList(p)
	s.pendingBuildDir = dir
	p.devBuildMode = "full"
	return dir, "full", nil
}

func (s *windowsDevStage) claimDir(dir string) {
	if s.pendingBuildDir == dir {
		s.pendingBuildDir = ""
	}
}

func (s *windowsDevStage) retireDir(dir string) {
	if dir == "" {
		return
	}
	if err := removeStagedDir(dir); err != nil {
		s.mu.Lock()
		s.pendingCleanup = append(s.pendingCleanup, dir)
		s.mu.Unlock()
	}
}

func (s *windowsDevStage) prunePendingCleanup() {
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

func (s *windowsDevStage) close() {
	if s.pendingBuildDir != "" {
		_ = removeStagedDir(s.pendingBuildDir)
		s.pendingBuildDir = ""
	}
	s.prunePendingCleanup()
}

// overlapResult describes how waitOverlapReady terminated.
type overlapResult uint8

const (
	overlapReady overlapResult = iota
	overlapEarlyExit
	overlapTimeout
	overlapCanceled
)

// devRunningProcess holds the currently active app process handles.
type devRunningProcess struct {
	stop   func()
	exited chan error
}

// handoffOutcome reports the result and phase durations of starting or
// overlapping a newly built dev process.
type handoffOutcome struct {
	proc       devRunningProcess
	started    bool
	outcome    string // "ready", "timeout", "started", "rollback", "start-error", "early-exit", "canceled"
	startDur   time.Duration
	readyDur   time.Duration
	err        error
	rolledBack bool
}

// handoffDevProcess executes the process start / overlap handoff / rollback state
// machine. When overlap is true, the previous process stays alive until the new
// process signals first-frame readiness (/_nsgo/ready) or readyTimeout expires;
// if the new process fails to start or crashes before signalling ready, the
// previous process is kept running cleanly.
func handoffDevProcess(
	ctx context.Context,
	prev devRunningProcess,
	overlap bool,
	readyTimeout time.Duration,
	beginReady func() (string, <-chan struct{}, func()),
	startFn func(context.Context) (app, error),
) handoffOutcome {
	if prev.stop == nil {
		prev.stop = func() {}
	}
	if !overlap {
		prev.stop()
		tStart := time.Now()
		next, err := startFn(ctx)
		startDur := time.Since(tStart)
		if err != nil {
			return handoffOutcome{
				proc:     devRunningProcess{stop: func() {}},
				outcome:  "start-error",
				startDur: startDur,
				err:      err,
			}
		}
		var exited chan error
		if next.wait != nil {
			exited = make(chan error, 1)
			go func(wait func(context.Context) error, done chan error) { done <- wait(ctx) }(next.wait, exited)
		}
		return handoffOutcome{
			proc:     devRunningProcess{stop: next.stop, exited: exited},
			started:  true,
			outcome:  "started",
			startDur: startDur,
		}
	}

	_, readyCh, endReady := beginReady()
	tStart := time.Now()
	next, err := startFn(ctx)
	startDur := time.Since(tStart)
	if err != nil {
		endReady()
		// Keep the previously running process alive on start failure.
		return handoffOutcome{
			proc:       prev,
			started:    true,
			outcome:    "start-error",
			startDur:   startDur,
			err:        err,
			rolledBack: true,
		}
	}

	var nextExited chan error
	if next.wait != nil {
		nextExited = make(chan error, 1)
		go func(wait func(context.Context) error, done chan error) { done <- wait(ctx) }(next.wait, nextExited)
	}

	tReady := time.Now()
	res := waitOverlapReady(ctx, readyCh, nextExited, readyTimeout)
	readyDur := time.Since(tReady)
	endReady()

	switch res {
	case overlapReady:
		prev.stop()
		return handoffOutcome{
			proc:     devRunningProcess{stop: next.stop, exited: nextExited},
			started:  true,
			outcome:  "ready",
			startDur: startDur,
			readyDur: readyDur,
		}
	case overlapTimeout:
		prev.stop()
		return handoffOutcome{
			proc:     devRunningProcess{stop: next.stop, exited: nextExited},
			started:  true,
			outcome:  "timeout",
			startDur: startDur,
			readyDur: readyDur,
		}
	case overlapCanceled:
		next.stop()
		prev.stop()
		return handoffOutcome{
			proc:     devRunningProcess{stop: func() {}},
			outcome:  "canceled",
			startDur: startDur,
			readyDur: readyDur,
		}
	case overlapEarlyExit:
		// Peek the exit error preserved by waitOverlapReady.
		var earlyErr error
		if nextExited != nil {
			earlyErr = <-nextExited
		}
		if earlyErr != nil {
			// New process crashed before first frame: clean up the failed run
			// and keep the previously running process alive.
			next.stop()
			return handoffOutcome{
				proc:       prev,
				started:    true,
				outcome:    "rollback",
				startDur:   startDur,
				readyDur:   readyDur,
				err:        earlyErr,
				rolledBack: true,
			}
		}
		// Clean exit (exit code 0) before ready: stop old process and forward exit.
		prev.stop()
		if nextExited != nil {
			nextExited <- nil
		}
		return handoffOutcome{
			proc:     devRunningProcess{stop: next.stop, exited: nextExited},
			started:  true,
			outcome:  "early-exit",
			startDur: startDur,
			readyDur: readyDur,
		}
	}
	prev.stop()
	return handoffOutcome{
		proc:     devRunningProcess{stop: next.stop, exited: nextExited},
		started:  true,
		outcome:  "ready",
		startDur: startDur,
		readyDur: readyDur,
	}
}
