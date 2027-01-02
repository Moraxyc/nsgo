//go:build windows && !nsgo_steam && !nsgo_noupdates

package windows

import (
	"strings"
	"syscall"
	"unsafe"

	syswindows "golang.org/x/sys/windows"
	"golang.org/x/sys/windows/registry"

	"github.com/nsgo-dev/nsgo/internal/platform/updates"
)

const uninstallKey = `Software\Microsoft\Windows\CurrentVersion\Uninstall`

// windowsCopy gathers what Windows tells about the running copy of c's app, whose executable is exe: its package identity, and for a build that reads a release manifest the file's real path and the registry, never asking winget or Scoop.
func windowsCopy(c updates.Config, exe string) updates.WindowsCopy {
	found := updates.WindowsCopy{Exe: exe, MSIX: msixPackage(exe)}
	if c.ReadsManifest() {
		found.Real, found.Winget = finalPath(exe), wingetPortables
		found.Setup, found.SetupWinget = setupInstallation(c.ID)
	}
	return found
}

// setupInstallation is the directory NSGo's setup registered the app with id as installed in, for the current user, under the uninstall key it shares with the app's earlier NSIS installers, and the winget package it recorded it ran for (cmd/nsgo/windowsinstaller's wingetPackageValue); "" for none.
func setupInstallation(id string) (dir, winget string) {
	if id == "" {
		return "", ""
	}
	key, err := registry.OpenKey(registry.CURRENT_USER, uninstallKey+`\`+id, registry.QUERY_VALUE)
	if err != nil {
		return "", ""
	}
	defer key.Close()
	return registryText(key, "InstallLocation"), registryText(key, "NsgoWingetPackage")
}

func registryText(key registry.Key, name string) string {
	text, _, err := key.GetStringValue(name)
	if err != nil {
		return ""
	}
	return text
}

// wingetPortables reads the uninstall entries winget writes for the portable packages it installs, for the user and for every user of each architecture, telling them by the package identifier that only those hold: winget records nothing in the entry of an app whose own installer it ran.
func wingetPortables() []updates.WingetPortable {
	var found []updates.WingetPortable
	for _, root := range []struct {
		key  registry.Key
		view uint32
	}{{registry.CURRENT_USER, 0}, {registry.LOCAL_MACHINE, registry.WOW64_64KEY}, {registry.LOCAL_MACHINE, registry.WOW64_32KEY}} {
		list, err := registry.OpenKey(root.key, uninstallKey, registry.ENUMERATE_SUB_KEYS|root.view)
		if err != nil {
			continue
		}
		names, _ := list.ReadSubKeyNames(-1)
		for _, name := range names {
			entry, err := registry.OpenKey(list, name, registry.QUERY_VALUE|root.view)
			if err != nil {
				continue
			}
			if id := registryText(entry, "WinGetPackageIdentifier"); id != "" {
				created, _, _ := entry.GetIntegerValue("InstallDirectoryCreated")
				found = append(found, updates.WingetPortable{
					ID: id, Target: registryText(entry, "TargetFullPath"), Link: registryText(entry, "SymlinkFullPath"),
					Location: registryText(entry, "InstallLocation"), Created: created != 0,
				})
			}
			entry.Close()
		}
		list.Close()
	}
	return found
}

var getCurrentPackagePath = kernel32.NewProc("GetCurrentPackagePath")

// msixPackage is the family name of the MSIX package that installed the executable at exe, or "" when none did. The process having a package's identity is not enough: one started by a packaged app can inherit the identity, and a package with an external location lends it to an app a setup installed, so the executable has to lie in the package's own folder.
func msixPackage(exe string) string {
	if getCurrentPackagePath.Find() != nil {
		return ""
	}
	var n uint32
	getCurrentPackagePath.Call(uintptr(unsafe.Pointer(&n)), 0)
	if n == 0 {
		return ""
	}
	buf := make([]uint16, n)
	if r, _, _ := getCurrentPackagePath.Call(uintptr(unsafe.Pointer(&n)), uintptr(unsafe.Pointer(&buf[0]))); r != 0 {
		return ""
	}
	dir := syscall.UTF16ToString(buf)
	// Windows links the folder of a package moved to another drive.
	if updates.PathInside(dir, exe) || updates.PathInside(finalPath(dir), finalPath(exe)) {
		return packageFamilyName()
	}
	return ""
}

// finalPath is path with symbolic links and junctions resolved, or "" when it cannot be, as on a volume without a drive letter.
func finalPath(path string) string {
	name, err := syscall.UTF16PtrFromString(path)
	if err != nil || path == "" {
		return ""
	}
	// Backup semantics open folders too; asking for no access opens what the user may not read.
	h, err := syswindows.CreateFile(name, 0, syswindows.FILE_SHARE_READ|syswindows.FILE_SHARE_WRITE|syswindows.FILE_SHARE_DELETE, nil, syswindows.OPEN_EXISTING, syswindows.FILE_FLAG_BACKUP_SEMANTICS, 0)
	if err != nil {
		return ""
	}
	defer syswindows.CloseHandle(h)
	buf := make([]uint16, syswindows.MAX_LONG_PATH)
	n, err := syswindows.GetFinalPathNameByHandle(h, &buf[0], uint32(len(buf)), 0)
	if err != nil || n == 0 || int(n) > len(buf) {
		return ""
	}
	path = syscall.UTF16ToString(buf[:n])
	if share, ok := strings.CutPrefix(path, `\\?\UNC\`); ok {
		return `\\` + share
	}
	return strings.TrimPrefix(path, `\\?\`)
}
