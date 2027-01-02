// Package windowsinstaller is the Windows installer runtime embedded as source by the nsgo tool. It builds with Go alone, independently of the UI engine.
package windowsinstaller

import (
	"errors"
	"fmt"
	"io/fs"
	"path/filepath"
	"strings"
)

// Manifest describes one per-user installation. The tool embeds it in both programs, so uninstall removes an explicit file list rather than a directory.
type Manifest struct {
	ID, Name, Version, Exe, Publisher string
	ARM64, Command, Uninstall         bool
	Folders                           bool // Explorer's folder menu opens folders in the app (FolderVerbKey)
	Files, Dirs                       []string
	BeforeUninstall                   []string // arguments the uninstaller runs Exe with before removing anything
	RemoveOnUninstall                 []string // relative to the application's roaming data directory
	RemoveCacheOnUninstall            []string // relative to the application's local cache directory
	FileTypes                         []FileType
	URLSchemes                        []string
	Names                             []Name
}

// FileType is an application-specific ProgID and its Open With extensions.
type FileType struct {
	ProgID, Name string
	Extensions   []string
}

// Name is the app's display name in a Windows UI language.
type Name struct {
	Language uint16
	Text     string
}

// FolderVerbKey is the verb Explorer's menu of every folder shows for an app whose file types open folders, under HKCU.
func (m Manifest) FolderVerbKey() string {
	return `Software\Classes\Directory\shell\` + m.ID
}

// UninstallKey is compatible with earlier NSIS installations of this app.
func (m Manifest) UninstallKey() string {
	return `Software\Microsoft\Windows\CurrentVersion\Uninstall\` + m.ID
}

// isWindowsReservedDeviceName reports whether Windows treats name as a device
// name (CON, PRN, AUX, NUL, CONIN$, CONOUT$, COM1-COM9, LPT1-LPT9, and the
// superscript ports COM¹-COM³, LPT¹-LPT³).
func isWindowsReservedDeviceName(name string) bool {
	stem, _, _ := strings.Cut(name, ".")
	stem = strings.ToUpper(strings.TrimRight(stem, " "))
	switch stem {
	case "CON", "PRN", "AUX", "NUL", "CONIN$", "CONOUT$":
		return true
	}
	for _, prefix := range []string{"COM", "LPT"} {
		rest, ok := strings.CutPrefix(stem, prefix)
		if !ok {
			continue
		}
		switch rest {
		case "1", "2", "3", "4", "5", "6", "7", "8", "9", "\u00b9", "\u00b2", "\u00b3":
			return true
		}
	}
	return false
}

func validWindowsSegment(part string) bool {
	if part == "" || part == "." || part == ".." || strings.HasSuffix(part, ".") || strings.HasSuffix(part, " ") {
		return false
	}
	for _, r := range part {
		if r < 0x20 || strings.ContainsRune(`<>:"/\|?*`, r) {
			return false
		}
	}
	return !isWindowsReservedDeviceName(part)
}

// ValidPath accepts portable relative payload paths whose every segment is a
// valid Windows file or directory name, refusing reserved device names,
// trailing dots or spaces, and invalid Windows characters on every host.
func ValidPath(name string) bool {
	if !fs.ValidPath(name) || name == "." || strings.ContainsAny(name, "\\:\x00") {
		return false
	}
	for part := range strings.SplitSeq(name, "/") {
		if !validWindowsSegment(part) {
			return false
		}
	}
	return true
}

// Validate refuses a malformed embedded manifest before any filesystem or registry change. A directory chosen by the user never expands this file list.
func (m Manifest) Validate() error {
	if m.ID == "" || strings.ContainsAny(m.ID, "\\/\x00") || m.Name == "" || strings.ContainsRune(m.Name, 0) || !ValidPath(m.Exe) || strings.Contains(m.Exe, "/") {
		return errors.New("invalid installer identity or executable")
	}
	if err := m.validateUninstallPaths(m.RemoveOnUninstall, "data"); err != nil {
		return err
	}
	if err := m.validateUninstallPaths(m.RemoveCacheOnUninstall, "cache"); err != nil {
		return err
	}
	seen := map[string]bool{}
	for _, name := range m.Files {
		key := strings.ToLower(name)
		if !ValidPath(name) || seen[key] || key == "uninstall.exe" {
			return fmt.Errorf("invalid or duplicate installer file %q", name)
		}
		seen[key] = true
	}
	if !seen[strings.ToLower(m.Exe)] {
		return errors.New("installer payload has no application executable")
	}
	for _, name := range m.Dirs {
		if !ValidPath(name) {
			return fmt.Errorf("invalid installer directory %q", name)
		}
	}
	for _, typ := range m.FileTypes {
		if typ.ProgID == "" || strings.ContainsAny(typ.ProgID, "\\/\x00") {
			return errors.New("invalid installer ProgID")
		}
		for _, extension := range typ.Extensions {
			if extension == "" || strings.HasPrefix(extension, ".") || strings.ContainsAny(extension, "\\/\x00") {
				return errors.New("invalid installer extension")
			}
		}
	}
	for _, scheme := range m.URLSchemes {
		if scheme == "" || strings.ContainsAny(scheme, "\\/\x00") {
			return errors.New("invalid installer URL scheme")
		}
	}
	return nil
}

// validateUninstallPaths refuses paths under the app's own directory that could leave it or name an invalid Windows file.
func (m Manifest) validateUninstallPaths(paths []string, kind string) error {
	if len(paths) == 0 {
		return nil
	}
	for _, name := range append([]string{m.ID}, paths...) {
		if !ValidPath(name) || strings.ContainsAny(name, "*?\"<>|\r\n") {
			return fmt.Errorf("invalid uninstall %s path %q", kind, name)
		}
		if _, err := filepath.Localize(name); err != nil {
			return fmt.Errorf("invalid uninstall %s path %q: %w", kind, name, err)
		}
		for part := range strings.SplitSeq(name, "/") {
			if strings.HasSuffix(part, ".") || strings.HasSuffix(part, " ") {
				return fmt.Errorf("invalid uninstall %s path %q", kind, name)
			}
		}
	}
	return nil
}
