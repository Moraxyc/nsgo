package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
)

// packageOptions configures nsgo package, which packages an already-built
// application directory into a platform's package without rebuilding the app.
type packageOptions struct {
	app    *appFlags
	target string
	from   string
	out    string
	exe    string
}

func bindPackageFlags(fs *flag.FlagSet) *packageOptions {
	o := &packageOptions{app: bindAppFlags(fs)}
	fs.StringVar(&o.target, "target", "", "package for this `target` (supported: macos_arm64, macos_x64, macos_universal, windows_x64, windows_arm64, android_arm64, android_x64; default: the desktop target GOOS and GOARCH name)")
	fs.StringVar(&o.from, "from", "", "packaged application `directory` (for macOS, an existing .app bundle; for Windows and Android, the directory containing the built executable and files)")
	fs.StringVar(&o.out, "o", "", "write the package to this `file` (default: <slug>-<version>-macos-<arch>.dmg, <slug>-<version>-windows-<arch>-setup.exe or <slug>-<version>-android-<arch>.apk in the current directory)")
	fs.StringVar(&o.exe, "exe", "", "executable `file` inside -from on Windows or Android (default: <name>.exe, or <name> for Android)")
	return o
}

// packageCommand packages the prebuilt files in o.from into a macOS disk image,
// a Windows installer or an Android APK using the metadata in dir's nsgo.yaml (and any flag overrides).
func packageCommand(ctx context.Context, dir string, o *packageOptions) (string, error) {
	if strings.TrimSpace(o.from) == "" {
		return "", errors.New("package: -from is required")
	}
	fromDir, err := filepath.Abs(o.from)
	if err != nil {
		return "", err
	}
	info, err := os.Stat(fromDir)
	if err != nil {
		return "", fmt.Errorf("package: -from: %w", err)
	}
	if !info.IsDir() {
		return "", fmt.Errorf("package: -from %q is not a directory", o.from)
	}
	target, err := resolveDesktopTarget("package", o.target)
	if err != nil {
		return "", err
	}
	system, arch, _ := strings.Cut(target, "_")
	const supported = "macos_arm64, macos_x64, macos_universal, windows_x64, windows_arm64, android_arm64, android_x64"
	switch system {
	case "macos":
		if arch != "arm64" && arch != "x64" && arch != "universal" {
			return "", fmt.Errorf("package: target %s is not supported (supported: %s)", target, supported)
		}
		return packageMacDMG(ctx, dir, fromDir, arch, o)
	case "windows", "android":
		if arch != "x64" && arch != "arm64" {
			return "", fmt.Errorf("package: target %s is not supported (supported: %s)", target, supported)
		}
	default:
		return "", fmt.Errorf("package: target %s is not supported (supported: %s)", target, supported)
	}
	if o.exe == "." || o.exe == ".." || strings.ContainsAny(o.exe, "/\\\x00") {
		return "", fmt.Errorf("package: -exe %q must be a filename in -from", o.exe)
	}
	p, err := load(dir)
	if err != nil {
		return "", err
	}
	p.Release = true
	if o.app != nil {
		if err := o.app.apply(p); err != nil {
			return "", err
		}
	}
	if system == "android" {
		return packageAndroid(ctx, p, fromDir, arch, o.exe, o.out)
	}
	if err := p.checkSigningWindows([]string{target}); err != nil {
		return "", err
	}
	d, err := windowsInstallerPlan(ctx, p, fromDir, arch)
	if err != nil {
		return "", err
	}
	if o.exe != "" {
		if err := validateWindowsFileName(o.exe); err != nil {
			return "", fmt.Errorf("package: -exe: %w", err)
		}
		d.Exe = o.exe
	}
	if err := checkPackageWindowsCgoDeps(fromDir, target, d.Exe, p.commandFiles(fromDir, target)); err != nil {
		return "", fmt.Errorf("package: %w", err)
	}
	outPath := o.out
	if outPath == "" {
		outPath = windowsSetupName(p, arch)
	}
	outPath, err = filepath.Abs(outPath)
	if err != nil {
		return "", err
	}
	// An installer written into -from stays out of its payload, so packaging again does not bundle the previous setup.
	if rel, ok := pathInside(fromDir, outPath); ok {
		win := func(name string) string { return strings.ReplaceAll(name, "/", `\`) }
		d.Files = slices.DeleteFunc(d.Files, func(name string) bool { return strings.EqualFold(name, win(rel)) })
		// So do the directories that held only it.
		for dir := filepath.Dir(rel); dir != "."; dir = filepath.Dir(dir) {
			prefix := strings.ToLower(win(dir)) + `\`
			inside := func(name string) bool { return strings.HasPrefix(strings.ToLower(name), prefix) }
			if slices.ContainsFunc(d.Files, inside) || slices.ContainsFunc(d.Dirs, inside) {
				break
			}
			d.Dirs = slices.DeleteFunc(d.Dirs, func(name string) bool { return strings.EqualFold(name, win(dir)) })
		}
	}
	payloadDir := fromDir
	signer := windowsSignerOf(p)
	if signer != nil {
		// nsgo build signs the app's programs before the installer takes them; here they are signed in a staged copy, leaving -from as it was.
		staged, err := os.MkdirTemp("", "nsgo-package-")
		if err != nil {
			return "", err
		}
		defer os.RemoveAll(staged)
		sign := func() error { return signer.signWindowsPackage(ctx, p, staged) }
		if err := stagePackageFiles(fromDir, staged, d, sign); err != nil {
			return "", err
		}
		payloadDir = staged
	}
	setup, err := buildGoWindowsInstallerTo(ctx, p, payloadDir, arch, d, outPath)
	if err != nil {
		return "", err
	}
	if signer != nil {
		if err := signer.signFile(ctx, setup, true); err != nil {
			return "", err
		}
		detailIn(ctx, "signed %s", filepath.Base(setup))
	}
	return setup, nil
}

func packageMacDMG(ctx context.Context, dir, fromDir, arch string, o *packageOptions) (string, error) {
	if o.exe != "" {
		return "", errors.New("package: -exe applies only to Windows and Android targets")
	}
	if !strings.EqualFold(filepath.Ext(fromDir), ".app") {
		return "", fmt.Errorf("package: -from %q must be a macOS .app bundle directory", o.from)
	}
	plistPath := filepath.Join(fromDir, "Contents", "Info.plist")
	if info, err := os.Stat(plistPath); err != nil || info.IsDir() {
		return "", fmt.Errorf("package: -from %q is not a macOS .app bundle (missing Contents/Info.plist)", o.from)
	}
	p, err := load(dir)
	if err != nil {
		return "", err
	}
	p.Release = true
	if o.app != nil {
		if err := o.app.apply(p); err != nil {
			return "", err
		}
	}
	if err := checkPackageMacCgoDeps(fromDir, "macos_"+arch); err != nil {
		return "", fmt.Errorf("package: %w", err)
	}
	outPath := o.out
	if outPath == "" {
		outPath = dmgName(p, arch)
	}
	outPath, err = filepath.Abs(outPath)
	if err != nil {
		return "", err
	}
	if _, ok := pathInside(fromDir, outPath); ok {
		return "", fmt.Errorf("package: -o %q cannot be inside -from %q", o.out, o.from)
	}
	if err := buildDMGTo(ctx, p, fromDir, outPath); err != nil {
		return "", err
	}
	return outPath, nil
}

// pathInside returns path relative to root when path lies inside it. It compares directories as files rather than spellings, so a path that names root in another case on a case-insensitive file system, or through a link, still counts.
func pathInside(root, path string) (string, bool) {
	rootInfo, err := os.Stat(root)
	if err != nil {
		return "", false
	}
	for dir := filepath.Dir(path); ; dir = filepath.Dir(dir) {
		if info, err := os.Stat(dir); err == nil && os.SameFile(info, rootInfo) {
			rel, err := filepath.Rel(dir, path)
			return rel, err == nil && filepath.IsLocal(rel)
		}
		if filepath.Dir(dir) == dir {
			return "", false
		}
	}
}

// stagePackageFiles copies the directories and files the installer plan d lists from src to dst, runs sign on the copy while each file is writable, then gives each file its source's mode and modification time again, so the payload differs from an unsigned one only by the signatures.
func stagePackageFiles(src, dst string, d *windowsInstallerData, sign func() error) error {
	path := func(root, name string) string {
		return filepath.Join(root, filepath.FromSlash(strings.ReplaceAll(name, `\`, "/")))
	}
	for _, name := range d.Dirs {
		if err := os.MkdirAll(path(dst, name), 0o755); err != nil {
			return err
		}
	}
	infos := make([]os.FileInfo, len(d.Files))
	for i, name := range d.Files {
		from, to := path(src, name), path(dst, name)
		info, err := os.Stat(from)
		if err != nil {
			return err
		}
		if !info.Mode().IsRegular() {
			return fmt.Errorf("installer payload %s is not a regular file", name)
		}
		infos[i] = info
		if err := os.MkdirAll(filepath.Dir(to), 0o755); err != nil {
			return err
		}
		if err := copyFile(from, to, info.Mode().Perm()|0o200); err != nil {
			return err
		}
	}
	if err := sign(); err != nil {
		return err
	}
	for i, name := range d.Files {
		to := path(dst, name)
		if err := os.Chmod(to, infos[i].Mode().Perm()); err != nil {
			return err
		}
		if err := os.Chtimes(to, infos[i].ModTime(), infos[i].ModTime()); err != nil {
			return err
		}
	}
	return nil
}

// copyFile streams src into a new file dst created with perm.
func copyFile(src, dst string, perm os.FileMode) error {
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()
	out, err := os.OpenFile(dst, os.O_WRONLY|os.O_CREATE|os.O_EXCL, perm)
	if err != nil {
		return err
	}
	if _, err := io.Copy(out, in); err != nil {
		out.Close()
		return err
	}
	return out.Close()
}
