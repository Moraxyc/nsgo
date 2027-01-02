package windowsinstaller

import (
	"archive/zip"
	"crypto/rand"
	"encoding/binary"
	"fmt"
	"io"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"
	"time"
	"unicode/utf16"
)

// InstalledRecord is the file and directory list recorded under the uninstall entry for an installation.
type InstalledRecord struct {
	Files []string
	Dirs  []string
}

// Extract validates the entire archive before touching destination, then writes only the manifest's files. Root confines junctions and symlinks as well as ..; an unrelated file in a user-selected installation directory stays untouched. Every entry is staged and verified before replacing existing files, and any replacement failure restores the previous files.
func Extract(destination string, m Manifest, archive *zip.Reader, progress func(uint64, uint64)) error {
	if err := m.Validate(); err != nil {
		return err
	}
	expected := map[string]bool{}
	for _, file := range m.Files {
		expected[file] = true
	}
	expected["Uninstall.exe"] = true
	var total uint64
	for _, file := range archive.File {
		if !ValidPath(file.Name) || !file.Mode().IsRegular() || !expected[file.Name] {
			return fmt.Errorf("unexpected installer payload %q", file.Name)
		}
		delete(expected, file.Name)
		total += file.UncompressedSize64
	}
	if len(expected) != 0 {
		return fmt.Errorf("installer payload is missing %d files", len(expected))
	}
	root, err := openDestination(destination)
	if err != nil {
		return err
	}
	defer root.Close()

	type stagedFile struct {
		target string
		staged string
		backup string
	}
	staged := make([]stagedFile, 0, len(archive.File))
	var createdDirs []string
	createdDirSeen := map[string]bool{}
	recordNewDirs := func(dir string) {
		var missing []string
		for d := dir; d != "." && d != ""; d = path.Dir(d) {
			if createdDirSeen[d] {
				break
			}
			if _, statErr := root.Lstat(d); os.IsNotExist(statErr) {
				missing = append(missing, d)
			} else {
				break
			}
		}
		for _, d := range missing {
			createdDirSeen[d] = true
			createdDirs = append(createdDirs, d)
		}
	}
	cleanupStaged := func() {
		for _, s := range staged {
			if s.staged != "" {
				_ = root.Remove(s.staged)
			}
		}
		slices.SortFunc(createdDirs, func(a, b string) int { return strings.Count(b, "/") - strings.Count(a, "/") })
		for _, d := range createdDirs {
			_ = root.Remove(d)
		}
	}

	var copied uint64
	for _, file := range archive.File {
		if dir := path.Dir(file.Name); dir != "." {
			recordNewDirs(dir)
			if err := root.MkdirAll(dir, 0755); err != nil {
				cleanupStaged()
				return err
			}
		}
		name := file.Name + ".nsgo-" + rand.Text()
		out, err := root.OpenFile(name, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
		if err != nil {
			cleanupStaged()
			return err
		}
		in, err := file.Open()
		if err == nil {
			_, err = io.Copy(out, in)
			closeErr := in.Close()
			if err == nil {
				err = closeErr
			}
		}
		closeErr := out.Close()
		if err == nil {
			err = closeErr
		}
		if err != nil {
			_ = root.Remove(name)
			cleanupStaged()
			return err
		}
		staged = append(staged, stagedFile{target: file.Name, staged: name})
		copied += file.UncompressedSize64
		if progress != nil {
			progress(copied, total)
		}
	}

	// Replace existing files with backup-and-restore so a midway failure never leaves a mixed installation.
	rollback := func(committed int) {
		for i := committed - 1; i >= 0; i-- {
			s := staged[i]
			_ = root.Remove(s.target)
			if s.backup != "" {
				_ = root.Rename(s.backup, s.target)
			}
		}
		cleanupStaged()
	}
	for i := range staged {
		s := &staged[i]
		backup := s.target + ".nsgo-bak-" + rand.Text()
		if err := root.Rename(s.target, backup); err == nil {
			s.backup = backup
		} else if !os.IsNotExist(err) {
			rollback(i)
			return err
		}
		if err := root.Rename(s.staged, s.target); err != nil {
			if s.backup != "" {
				_ = root.Rename(s.backup, s.target)
			}
			rollback(i)
			return err
		}
		s.staged = ""
	}
	for _, s := range staged {
		if s.backup != "" {
			_ = root.Remove(s.backup)
		}
	}
	return nil
}

var openRoot = os.OpenRoot

// openDestination creates the folder to install into and opens it. The batch an uninstaller leaves outlives the installation lock and tries once a second to remove the emptied folder, so the folder can go between the two steps, which then start again. Once open it stays: Windows removes no folder that is open without FILE_SHARE_DELETE, as os.OpenRoot opens it. A folder just being removed gives the busy errors, which missing permissions give too, so the attempts end after about a second.
func openDestination(destination string) (*os.Root, error) {
	for attempt := 1; ; attempt++ {
		err := os.MkdirAll(destination, 0755)
		if err == nil {
			var root *os.Root
			if root, err = openRoot(destination); err == nil {
				return root, nil
			}
		}
		if attempt == 20 || !os.IsNotExist(err) && !isBusy(err) {
			return nil, err
		}
		time.Sleep(50 * time.Millisecond)
	}
}

// removeAppData removes only the entries the registered installation opted into. Upgrades and stale uninstallers never call it.
func removeAppData(appData string, m Manifest) error {
	return removeUninstallPaths(appData, "APPDATA", "app data", m.ID, m.RemoveOnUninstall, false)
}

// removeCacheData removes only the cache entries the registered installation opted into, waiting for WebView2's browser processes to let go of their files as the app exits.
func removeCacheData(localAppData string, m Manifest) error {
	return removeUninstallPaths(localAppData, "LOCALAPPDATA", "app cache", m.ID, m.RemoveCacheOnUninstall, true)
}

func removeUninstallPaths(base, env, kind, id string, names []string, wait bool) error {
	if len(names) == 0 {
		return nil
	}
	if !filepath.IsAbs(base) {
		return fmt.Errorf("missing or relative %s", env)
	}
	root, err := os.OpenRoot(base)
	if os.IsNotExist(err) {
		return nil
	}
	if err != nil {
		return err
	}
	defer root.Close()
	deadline := time.Now().Add(busyTimeout)
	for _, name := range names {
		var err error
		if wait {
			err = waitWhileBusy(deadline, func() error { return removeDataPath(root, id+"/"+name) })
		} else {
			err = removeDataPath(root, id+"/"+name)
		}
		if err != nil {
			return fmt.Errorf("removing %s %q: %w", kind, name, err)
		}
	}
	return nil
}

// Open each parent as a new root. A link must never redirect a deletion into a sibling app or another part of the same app's data.
func removeDataPath(root *os.Root, name string) error {
	dir, rest, nested := strings.Cut(name, "/")
	if !nested {
		return root.RemoveAll(dir)
	}
	info, err := root.Lstat(dir)
	if os.IsNotExist(err) {
		return nil
	}
	if err != nil {
		return err
	}
	if !info.IsDir() || info.Mode()&os.ModeSymlink != 0 {
		return fmt.Errorf("%q is not a data directory", dir)
	}
	child, err := root.OpenRoot(dir)
	if err != nil {
		return err
	}
	defer child.Close()
	opened, err := child.Stat(".")
	if err != nil {
		return err
	}
	if !os.SameFile(info, opened) {
		return fmt.Errorf("data directory %q changed during uninstall", dir)
	}
	return removeDataPath(child, rest)
}

// RemoveDroppedFiles removes files recorded in previous that current does not list, and any directories left empty by them, never recursively and never touching unlisted files.
func RemoveDroppedFiles(destination string, previous InstalledRecord, current Manifest) error {
	if err := current.Validate(); err != nil {
		return err
	}
	if len(previous.Files) == 0 && len(previous.Dirs) == 0 {
		return nil
	}
	root, err := os.OpenRoot(destination)
	if os.IsNotExist(err) {
		return nil
	}
	if err != nil {
		return err
	}
	defer root.Close()

	keepFiles := map[string]bool{"uninstall.exe": true}
	keepDirs := map[string]bool{}
	for _, name := range current.Files {
		keepFiles[strings.ToLower(name)] = true
		addAncestorDirs(keepDirs, name)
	}
	for _, dir := range current.Dirs {
		keepDirs[strings.ToLower(dir)] = true
		addAncestorDirs(keepDirs, dir)
	}

	var first error
	seenFiles := map[string]bool{}
	candidateDirs := map[string]string{}
	for _, name := range previous.Files {
		if !ValidPath(name) {
			continue
		}
		key := strings.ToLower(name)
		if keepFiles[key] || seenFiles[key] {
			continue
		}
		seenFiles[key] = true
		if err := root.Remove(name); err != nil && !os.IsNotExist(err) && first == nil {
			first = err
		}
		collectAncestorDirs(candidateDirs, name)
	}
	for _, dir := range previous.Dirs {
		if !ValidPath(dir) {
			continue
		}
		key := strings.ToLower(dir)
		if _, ok := candidateDirs[key]; !ok {
			candidateDirs[key] = dir
		}
		collectAncestorDirs(candidateDirs, dir)
	}
	dirs := make([]string, 0, len(candidateDirs))
	for key, dir := range candidateDirs {
		if !keepDirs[key] {
			dirs = append(dirs, dir)
		}
	}
	slices.SortFunc(dirs, func(a, b string) int { return strings.Count(b, "/") - strings.Count(a, "/") })
	for _, dir := range dirs {
		_ = root.Remove(dir)
	}
	return first
}

// legacyUpdater is the updater DLL NSGo's earlier direct builds put beside the app, WinSparkle's, which the app now updates itself without.
const legacyUpdater = "WinSparkle.dll"

// RemoveLegacyUpdater removes WinSparkle.dll from destination, an installation this setup upgrades, unless current carries it still: an install whose record lists it loses it with RemoveDroppedFiles, and this removes it too from one with no record, as an NSIS installer or a copy moved here left.
func RemoveLegacyUpdater(destination string, current Manifest) error {
	for _, name := range current.Files {
		if strings.EqualFold(name, legacyUpdater) {
			return nil
		}
	}
	root, err := os.OpenRoot(destination)
	if os.IsNotExist(err) {
		return nil
	}
	if err != nil {
		return err
	}
	defer root.Close()
	if err := root.Remove(legacyUpdater); err != nil && !os.IsNotExist(err) {
		return err
	}
	return nil
}

// RemoveFiles removes manifest files and empty directories, never recursively. The uninstaller runs from a temporary copy, so its installed image can go too.
func RemoveFiles(destination string, m Manifest, keepUninstaller bool) error {
	return RemoveInstalled(destination, m, InstalledRecord{}, keepUninstaller)
}

// RemoveInstalled removes the union of m and recorded files and empty directories, never recursively. Unlisted files stay untouched.
func RemoveInstalled(destination string, m Manifest, recorded InstalledRecord, keepUninstaller bool) error {
	if err := m.Validate(); err != nil {
		return err
	}
	root, err := os.OpenRoot(destination)
	if os.IsNotExist(err) {
		return nil
	}
	if err != nil {
		return err
	}
	defer root.Close()

	seenFiles := map[string]bool{}
	var files []string
	addFile := func(name string) {
		if !ValidPath(name) {
			return
		}
		key := strings.ToLower(name)
		if keepUninstaller && key == "uninstall.exe" {
			return
		}
		if seenFiles[key] {
			return
		}
		seenFiles[key] = true
		files = append(files, name)
	}
	for _, name := range m.Files {
		addFile(name)
	}
	for _, name := range recorded.Files {
		addFile(name)
	}
	if !keepUninstaller {
		addFile("Uninstall.exe")
	}

	var first error
	candidateDirs := map[string]string{}
	deadline := time.Now().Add(busyTimeout)
	for _, name := range files {
		if err := waitWhileBusy(deadline, func() error { return root.Remove(name) }); err != nil && !os.IsNotExist(err) && first == nil {
			first = err
		}
		collectAncestorDirs(candidateDirs, name)
	}
	for _, dir := range m.Dirs {
		if ValidPath(dir) {
			key := strings.ToLower(dir)
			if _, ok := candidateDirs[key]; !ok {
				candidateDirs[key] = dir
			}
			collectAncestorDirs(candidateDirs, dir)
		}
	}
	for _, dir := range recorded.Dirs {
		if ValidPath(dir) {
			key := strings.ToLower(dir)
			if _, ok := candidateDirs[key]; !ok {
				candidateDirs[key] = dir
			}
			collectAncestorDirs(candidateDirs, dir)
		}
	}
	dirs := make([]string, 0, len(candidateDirs))
	for _, dir := range candidateDirs {
		dirs = append(dirs, dir)
	}
	slices.SortFunc(dirs, func(a, b string) int { return strings.Count(b, "/") - strings.Count(a, "/") })
	for _, name := range dirs {
		_ = root.Remove(name)
	}
	if first != nil {
		return first
	}
	// Windows removes no folder that is still open.
	root.Close()
	_ = os.Remove(destination) // succeeds only when the installation root is empty
	return nil
}

func addAncestorDirs(dst map[string]bool, rel string) {
	for dir := path.Dir(rel); dir != "." && dir != ""; dir = path.Dir(dir) {
		dst[strings.ToLower(dir)] = true
	}
}

func collectAncestorDirs(dst map[string]string, rel string) {
	for dir := path.Dir(rel); dir != "." && dir != ""; dir = path.Dir(dir) {
		key := strings.ToLower(dir)
		if _, ok := dst[key]; !ok {
			dst[key] = dir
		}
	}
}

// encodeMultiString encodes items as a Windows REG_MULTI_SZ UTF-16LE byte slice (NUL-separated strings ending with an extra NUL).
func encodeMultiString(items []string) ([]byte, error) {
	var units []uint16
	for _, item := range items {
		if item == "" || strings.ContainsRune(item, 0) {
			return nil, fmt.Errorf("invalid multi-string entry %q", item)
		}
		units = append(units, utf16.Encode([]rune(item))...)
		units = append(units, 0)
	}
	units = append(units, 0)
	data := make([]byte, len(units)*2)
	for i, u := range units {
		binary.LittleEndian.PutUint16(data[i*2:], u)
	}
	return data, nil
}

// decodeMultiString decodes a Windows REG_MULTI_SZ UTF-16LE byte slice into its non-empty strings.
func decodeMultiString(data []byte) []string {
	if len(data) < 2 || len(data)%2 != 0 {
		return nil
	}
	units := make([]uint16, len(data)/2)
	for i := range units {
		units[i] = binary.LittleEndian.Uint16(data[i*2:])
	}
	var out []string
	start := 0
	for i, u := range units {
		if u != 0 {
			continue
		}
		if i == start {
			break
		}
		out = append(out, string(utf16.Decode(units[start:i])))
		start = i + 1
	}
	return out
}
