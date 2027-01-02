package main

import (
	"bytes"
	"context"
	"crypto/sha256"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
)

// macDevBundle tracks the last full macOS .app bundle built during a dev
// session so Go-only edits can replace Contents/MacOS/<name> and re-sign in
// place, asset-only edits can sync Contents/Resources and re-sign without
// recompiling Go, and full rebuilds stage into a sibling directory so a failed
// build never removes or modifies the running app's bundle.
type macDevBundle struct {
	baseDir, activeDir string
	name, id, arch     string
	configInputs       string
	resourcesInputs    string
	nativeInputs       string
	goInputs           string
	resourceFiles      []string

	mu      sync.Mutex
	refs    map[string]int
	retired []string
}

func (b *macDevBundle) currentDir() string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.activeDir
}

func (b *macDevBundle) retain(dir string) {
	if dir == "" {
		return
	}
	b.mu.Lock()
	if b.refs == nil {
		b.refs = map[string]int{}
	}
	b.refs[dir]++
	b.mu.Unlock()
}

func (b *macDevBundle) release(dir string) {
	if dir == "" {
		return
	}
	b.mu.Lock()
	if n := b.refs[dir]; n <= 1 {
		delete(b.refs, dir)
	} else {
		b.refs[dir] = n - 1
	}
	b.mu.Unlock()
	b.cleanupRetired()
}

func (b *macDevBundle) cleanupRetired() {
	b.mu.Lock()
	var remove, keep []string
	for _, d := range b.retired {
		if b.refs[d] > 0 || d == b.activeDir {
			keep = append(keep, d)
		} else {
			remove = append(remove, d)
		}
	}
	b.retired = keep
	b.mu.Unlock()
	var retry []string
	for _, d := range remove {
		if err := os.RemoveAll(d); err != nil && !os.IsNotExist(err) {
			retry = append(retry, d)
		}
	}
	if len(retry) > 0 {
		b.mu.Lock()
		b.retired = append(b.retired, retry...)
		b.mu.Unlock()
	}
}

func (b *macDevBundle) close() {
	b.cleanupRetired()
	b.mu.Lock()
	active := b.activeDir
	if active != "" && b.refs[active] == 0 {
		b.activeDir = ""
	} else {
		active = ""
	}
	b.mu.Unlock()
	if active != "" {
		_ = os.RemoveAll(active)
	}
}

// build updates the existing .app bundle in place when only Go code or runtime
// resources changed, falling back to a staged full buildMacApp rebuild when
// bundle metadata, icons, catalogs, native libraries, commands or bundle files
// changed.
func (b *macDevBundle) build(ctx context.Context, p *project, dir, arch string) (inPlace bool, err error) {
	b.cleanupRetired()
	configInputs := macConfigInputs(p)
	resourcesInputs := desktopResourcesInputs(p)
	activeDir := b.currentDir()
	app := filepath.Join(activeDir, p.Name+".app")
	if len(p.Commands) == 0 && len(p.quickLookExtensions()) == 0 &&
		b.baseDir == dir && activeDir != "" && b.name == p.Name && b.id == p.ID && b.arch == arch &&
		b.configInputs == configInputs &&
		macAppBundleReady(app, p.Name) {
		nativeInputs, nativeErr := macNativeInputs(ctx, p, arch)
		if nativeErr != nil || nativeInputs == b.nativeInputs {
			if p.devGoFingerprint != "" && p.devGoFingerprint == b.goInputs && resourcesInputs != b.resourcesInputs {
				stage(ctx, "syncing resources")
				nextFiles, err := syncCopiedResources(p, filepath.Join(app, "Contents", "Resources"), b.resourceFiles)
				if err != nil {
					return false, err
				}
				stage(ctx, "signing")
				if err := p.signMacAppBundleAdHoc(ctx, app); err != nil {
					return false, err
				}
				b.resourcesInputs = resourcesInputs
				b.resourceFiles = nextFiles
				p.devBuildMode = "assets-only"
				return true, nil
			}
			if resourcesInputs == b.resourcesInputs {
				if err := updateMacAppBinary(ctx, p, app, arch); err != nil {
					return true, err
				}
				b.goInputs = p.devGoFingerprint
				p.devBuildMode = "go-inplace"
				return true, nil
			}
		}
	}
	parent := filepath.Dir(dir)
	if err := os.MkdirAll(parent, 0o755); err != nil {
		return false, err
	}
	stageDir, err := os.MkdirTemp(parent, ".nsgo-macos-stage-*")
	if err != nil {
		return false, err
	}
	builtApp, err := buildMacApp(ctx, p, stageDir, arch)
	if err != nil {
		_ = os.RemoveAll(stageDir)
		return false, err
	}
	_, skippedProfile, skippedAdHoc := p.macEntitlements("-")
	warnSkippedMacEntitlements(ctx, skippedProfile, skippedAdHoc)
	if len(p.WidgetsOn("macos")) > 0 {
		// The app starts from its binary, which registers no extension
		// with the system: register its widgets.
		if err := run(ctx, "pluginkit", "-a", macWidgetsAppex(builtApp)); err != nil {
			_ = os.RemoveAll(stageDir)
			return false, err
		}
	}
	for _, ext := range p.quickLookExtensions() {
		if err := run(ctx, "pluginkit", "-a", ext.appex(builtApp)); err != nil {
			_ = os.RemoveAll(stageDir)
			return false, err
		}
	}
	nativeInputs, _ := macNativeInputs(ctx, p, arch)
	b.mu.Lock()
	prevDir := b.activeDir
	b.baseDir = dir
	b.activeDir = stageDir
	b.name = p.Name
	b.id = p.ID
	b.arch = arch
	b.configInputs = configInputs
	b.resourcesInputs = resourcesInputs
	b.nativeInputs = nativeInputs
	b.goInputs = p.devGoFingerprint
	b.resourceFiles = desktopResourcesList(p)
	if prevDir != "" && prevDir != stageDir {
		b.retired = append(b.retired, prevDir)
	}
	b.mu.Unlock()
	b.cleanupRetired()
	p.devBuildMode = "full"
	return false, nil
}

// macAppBundleReady reports whether app already holds an Info.plist and main
// executable suitable for an in-place binary swap.
func macAppBundleReady(app, name string) bool {
	if name == "" || name != filepath.Base(name) || name == "." || name == ".." {
		return false
	}
	for _, rel := range []string{
		filepath.Join("Contents", "Info.plist"),
		filepath.Join("Contents", "MacOS", name),
	} {
		fi, err := os.Lstat(filepath.Join(app, rel))
		if err != nil || !fi.Mode().IsRegular() {
			return false
		}
	}
	return true
}

// updateMacAppBinary compiles the Go executable to a temporary file inside
// Contents/MacOS, atomically renames it onto Contents/MacOS/<name> (giving it
// a new inode so a still-running previous process keeps executing safely), and
// re-signs the bundle ad hoc.
func updateMacAppBinary(ctx context.Context, p *project, app, arch string) error {
	minimum, err := p.appleMinimum(nil)
	if err != nil {
		return err
	}
	macosDir := filepath.Join(app, "Contents", "MacOS")
	bin := filepath.Join(macosDir, p.Name)
	tmp, err := os.CreateTemp(macosDir, ".nsgo-bin-*")
	if err != nil {
		return err
	}
	tmpPath := tmp.Name()
	tmp.Close()
	defer os.Remove(tmpPath)

	env, err := macOSEnv(ctx, p, arch, minimum)
	if err != nil {
		return err
	}
	if err := goBuildWith(ctx, p, tmpPath, env, buildExtra{target: "macos_" + goArchName(arch)}, "-macos="+minimum); err != nil {
		return err
	}
	if err := os.Chmod(tmpPath, 0o755); err != nil {
		return err
	}
	if err := os.Rename(tmpPath, bin); err != nil {
		return err
	}
	stage(ctx, "signing")
	return p.signMacAppBundleAdHoc(ctx, app)
}

// macBundleInputs fingerprints all non-Go inputs that affect a macOS .app
// bundle outside Contents/MacOS/<name>: nsgo.yaml, resources, icons, file-type
// icons, localization catalogs and project metadata.
func macBundleInputs(p *project) string {
	return macConfigInputs(p) + desktopResourcesInputs(p)
}

// macConfigInputs fingerprints non-Go, non-resources inputs for a macOS .app
// bundle (nsgo.yaml, icons, file-type icons, localization catalogs and metadata).
func macConfigInputs(p *project) string {
	var b strings.Builder
	fmt.Fprintf(&b, "meta %q %q %q %t %t %d\n", p.Name, p.ID, p.Version, p.Release, p.devDebug, len(p.Commands))
	if data, err := os.ReadFile(filepath.Join(p.Dir, manifestFileName)); err == nil {
		fmt.Fprintf(&b, "nsgo.yaml %x\n", sha256.Sum256(data))
	}
	var paths []string
	for _, name := range []string{"AppIcon.icon", "AppIcon-dev.icon", "Icon.icns", "Icon-dev.icns", "Icon.png", "Icon-dev.png", "Icon.svg", "Icon-dev.svg"} {
		paths = append(paths, filepath.Join(p.Dir, assetsDir, name))
	}
	for _, path := range []string{p.Icon.Apple, p.Icon.PNG, p.Icon.SVG} {
		if path != "" {
			paths = append(paths, path)
		}
	}
	for _, ft := range p.FileTypes {
		if ft.Icon != "" && ft.On("macos") {
			paths = append(paths, p.resolve(ft.Icon))
		}
	}
	if p.I18n.Dir != "" {
		paths = append(paths, p.I18n.Dir)
	}
	for _, root := range paths {
		filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
			if err != nil || d.IsDir() {
				return nil
			}
			if fi, err := os.Stat(path); err == nil {
				fmt.Fprintf(&b, "%q %o %d %d\n", path, fi.Mode(), fi.Size(), fi.ModTime().UnixNano())
			}
			return nil
		})
	}
	return b.String()
}

// macNativeInputs fingerprints the native libraries linked into a macOS build
// (libghostty-vt and any package's nsgo-natives.yaml) so adding or editing a
// native dependency triggers a full bundle rebuild.
func macNativeInputs(ctx context.Context, p *project, arch string) (string, error) {
	type pkgDir struct {
		imp, dir string
	}
	var list []pkgDir
	if len(p.devPackages) > 0 && runtime.GOOS == "darwin" && arch == runtime.GOARCH {
		list = make([]pkgDir, 0, len(p.devPackages))
		for _, g := range p.devPackages {
			if g.dir != "" && !g.standard {
				list = append(list, pkgDir{imp: g.importPath, dir: g.dir})
			}
		}
	} else {
		env := []string{"GOOS=darwin", "GOARCH=" + arch, cgoEnvValue(p.targetCgoEnabled("macos_" + goArchName(arch)))}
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
	var b strings.Builder
	for _, entry := range list {
		imp, dir := entry.imp, entry.dir
		if imp == ghosttyPackage {
			b.WriteString(ghosttyInput(dir, "darwin-"+arch))
		}
		manifest := filepath.Join(dir, nativeManifestName)
		if data, err := os.ReadFile(manifest); err == nil {
			fmt.Fprintf(&b, "natives %q %x\n", imp, sha256.Sum256(data))
			if m, err := readNativeManifest(dir); err == nil && m != nil {
				for _, lib := range m.Libraries["macos_"+goArchName(arch)] {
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
