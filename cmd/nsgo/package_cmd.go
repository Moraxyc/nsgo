package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

// packageOptions configures nsgo package, which packages an already-built
// application directory into a platform installer without rebuilding the app.
type packageOptions struct {
	app             *appFlags
	target          string
	from            string
	out             string
	exe             string
	publisher       string
	icon            string
	uninstallerIcon string
}

func bindPackageFlags(fs *flag.FlagSet) *packageOptions {
	o := &packageOptions{app: bindAppFlags(fs)}
	fs.StringVar(&o.target, "target", "", "package for this `target` (supported: windows_x64, windows_arm64; default: the desktop target GOOS and GOARCH name)")
	fs.StringVar(&o.from, "from", "", "packaged application `directory` containing the built executable and files")
	fs.StringVar(&o.out, "o", "", "write the installer to this `file` (default: <slug>-<version>-windows-<arch>-setup.exe in the current directory)")
	fs.StringVar(&o.exe, "exe", "", "executable `file` inside -from (default: <name>.exe)")
	fs.StringVar(&o.publisher, "publisher", "", "Windows `publisher` name (default: nsgo.yaml's windows.publisher)")
	fs.StringVar(&o.icon, "icon", "", "installer `icon`, an .ico or PNG (default: nsgo.yaml's windows.installer_icon or icon)")
	fs.StringVar(&o.uninstallerIcon, "uninstaller-icon", "", "uninstaller `icon`, an .ico or PNG (default: nsgo.yaml's windows.uninstaller_icon, else -icon)")
	return o
}

// packageCommand packages the prebuilt files in o.from into a platform
// installer using the metadata in dir's nsgo.yaml (and any flag overrides).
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
	if system != "windows" || (arch != "x64" && arch != "arm64") {
		return "", fmt.Errorf("package: target %s is not supported (supported: windows_x64, windows_arm64)", target)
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
	if o.publisher != "" {
		p.Windows.Publisher = o.publisher
	}
	if o.icon != "" {
		iconPath, err := filepath.Abs(o.icon)
		if err != nil {
			return "", err
		}
		p.Windows.InstallerIcon = iconPath
		if o.uninstallerIcon == "" && p.Windows.UninstallerIcon == "" {
			p.Windows.UninstallerIcon = iconPath
		}
	}
	if o.uninstallerIcon != "" {
		iconPath, err := filepath.Abs(o.uninstallerIcon)
		if err != nil {
			return "", err
		}
		p.Windows.UninstallerIcon = iconPath
	}
	d, err := windowsInstallerPlan(ctx, p, fromDir, arch)
	if err != nil {
		return "", err
	}
	if o.exe != "" {
		if o.exe == "." || o.exe == ".." || strings.ContainsAny(o.exe, "/\\\x00") {
			return "", fmt.Errorf("package: -exe %q must be a filename in -from", o.exe)
		}
		d.Exe = o.exe
	}
	outPath := o.out
	if outPath == "" {
		outPath = windowsSetupName(p, arch)
	}
	outPath, err = filepath.Abs(outPath)
	if err != nil {
		return "", err
	}
	setup, err := buildGoWindowsInstallerTo(ctx, p, fromDir, arch, d, outPath)
	if err != nil {
		return "", err
	}
	if signer := windowsSignerOf(p); signer != nil {
		if err := signer.load(p); err != nil {
			return "", err
		}
		if err := signer.signFile(ctx, setup, true); err != nil {
			return "", err
		}
	}
	return setup, nil
}
