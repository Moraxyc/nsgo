package windowsinstaller

import (
	"archive/zip"
	"bytes"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

func testManifest() Manifest {
	return Manifest{ID: "dev.nsgo.installer.test", Name: "Test App", Exe: "App.exe", Files: []string{"App.exe", "resources/日本語.txt"}, Dirs: []string{"resources"}}
}

func TestRemoveAppData(t *testing.T) {
	base := t.TempDir()
	m := testManifest()
	dir := filepath.Join(base, m.ID)
	for _, name := range []string{"engine/state.db", "cache/pages/index", "cache/preferences", "profile.json", "keep"} {
		file := filepath.Join(dir, name)
		if err := os.MkdirAll(filepath.Dir(file), 0700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(file, []byte("data"), 0600); err != nil {
			t.Fatal(err)
		}
	}
	if err := removeAppData("", m); err != nil {
		t.Fatal(err)
	}
	if err := removeAppData(base, m); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(dir, "profile.json")); err != nil {
		t.Fatal("default uninstall removed data", err)
	}
	m.RemoveOnUninstall = []string{"engine", "cache/pages", "profile.json", "missing/file"}
	if err := m.Validate(); err != nil {
		t.Fatal(err)
	}
	if err := removeAppData("", m); err == nil {
		t.Fatal("missing APPDATA fell back to the working directory")
	}
	for range 2 {
		if err := removeAppData(base, m); err != nil {
			t.Fatal(err)
		}
	}
	for _, name := range m.RemoveOnUninstall {
		if _, err := os.Stat(filepath.Join(dir, name)); !os.IsNotExist(err) {
			t.Errorf("%s still present: %v", name, err)
		}
	}
	for _, name := range []string{"cache/preferences", "keep"} {
		if got, err := os.ReadFile(filepath.Join(dir, name)); err != nil || string(got) != "data" {
			t.Errorf("%s changed: %q, %v", name, got, err)
		}
	}
}

func TestRemoveCacheData(t *testing.T) {
	base := t.TempDir()
	m := testManifest()
	dir := filepath.Join(base, m.ID)
	for _, name := range []string{"games/level.pak", "WebView2/EBWebView/Cookies", "models/x", "keep"} {
		file := filepath.Join(dir, name)
		if err := os.MkdirAll(filepath.Dir(file), 0700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(file, []byte("data"), 0600); err != nil {
			t.Fatal(err)
		}
	}
	if err := removeCacheData("", m); err != nil {
		t.Fatal(err)
	}
	if err := removeCacheData(base, m); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(dir, "models/x")); err != nil {
		t.Fatal("default uninstall removed cache", err)
	}
	m.RemoveCacheOnUninstall = []string{"games", "WebView2", "missing/file"}
	if err := m.Validate(); err != nil {
		t.Fatal(err)
	}
	if err := removeCacheData("", m); err == nil {
		t.Fatal("missing LOCALAPPDATA fell back to the working directory")
	}
	for range 2 {
		if err := removeCacheData(base, m); err != nil {
			t.Fatal(err)
		}
	}
	for _, name := range m.RemoveCacheOnUninstall {
		if _, err := os.Stat(filepath.Join(dir, name)); !os.IsNotExist(err) {
			t.Errorf("%s still present: %v", name, err)
		}
	}
	for _, name := range []string{"models/x", "keep"} {
		if got, err := os.ReadFile(filepath.Join(dir, name)); err != nil || string(got) != "data" {
			t.Errorf("%s changed: %q, %v", name, got, err)
		}
	}
}

func TestRemoveCacheDataLinks(t *testing.T) {
	base := t.TempDir()
	m := testManifest()
	dir := filepath.Join(base, m.ID)
	if err := os.Mkdir(dir, 0700); err != nil {
		t.Fatal(err)
	}
	victim := filepath.Join(dir, "keep")
	if err := os.WriteFile(victim, []byte("data"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(m.ID, filepath.Join(base, "other.app")); err != nil {
		t.Skipf("symlink not available: %v", err)
	}
	if err := os.Symlink(".", filepath.Join(dir, "alias")); err != nil {
		t.Fatal(err)
	}
	m.RemoveCacheOnUninstall = []string{"alias/keep"}
	if err := removeCacheData(base, m); err == nil {
		t.Fatal("followed an intermediate link")
	}
	m.ID = "other.app"
	m.RemoveCacheOnUninstall = []string{"keep"}
	if err := removeCacheData(base, m); err == nil {
		t.Fatal("followed the app directory link")
	}
	if _, err := os.Stat(victim); err != nil {
		t.Fatal(err)
	}
}

func TestRemoveAppDataLinks(t *testing.T) {
	base := t.TempDir()
	m := testManifest()
	dir := filepath.Join(base, m.ID)
	if err := os.Mkdir(dir, 0700); err != nil {
		t.Fatal(err)
	}
	victim := filepath.Join(dir, "keep")
	if err := os.WriteFile(victim, []byte("data"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(m.ID, filepath.Join(base, "other.app")); err != nil {
		t.Skipf("symlink not available: %v", err)
	}
	if err := os.Symlink(".", filepath.Join(dir, "alias")); err != nil {
		t.Fatal(err)
	}
	m.RemoveOnUninstall = []string{"alias/keep"}
	if err := removeAppData(base, m); err == nil {
		t.Fatal("followed an intermediate link")
	}
	m.ID = "other.app"
	m.RemoveOnUninstall = []string{"keep"}
	if err := removeAppData(base, m); err == nil {
		t.Fatal("followed the app directory link")
	}
	if _, err := os.Stat(victim); err != nil {
		t.Fatal(err)
	}
}

func TestInvalidUninstallDataPaths(t *testing.T) {
	for _, tc := range []struct {
		kind string
		set  func(*Manifest, []string)
	}{
		{"data", func(m *Manifest, paths []string) { m.RemoveOnUninstall, m.RemoveCacheOnUninstall = paths, nil }},
		{"cache", func(m *Manifest, paths []string) { m.RemoveCacheOnUninstall, m.RemoveOnUninstall = paths, nil }},
	} {
		m := testManifest()
		for _, name := range []string{".", "..", "../sibling", "/other", "a/../b", "C:/data", `a\b`, "a:b", "*", "a./b", "a /b", "CON", "NUL.txt", "a/com1", "CONIN$", "CONOUT$.log", "COM¹", "lpt³.dat"} {
			tc.set(&m, []string{name})
			if err := m.Validate(); err == nil {
				t.Errorf("accepted %s %q", tc.kind, name)
			}
		}
		m.ID = ".."
		tc.set(&m, []string{"keep"})
		if err := m.Validate(); err == nil {
			t.Errorf("accepted unsafe application ID for %s", tc.kind)
		}
	}
}

func testArchive(t *testing.T, names []string) (*zip.Reader, []byte) {
	t.Helper()
	var data bytes.Buffer
	writer := zip.NewWriter(&data)
	for _, name := range names {
		file, err := writer.CreateHeader(&zip.FileHeader{Name: name, Method: zip.Store})
		if err != nil {
			t.Fatal(err)
		}
		io.WriteString(file, "payload "+name)
	}
	if err := writer.Close(); err != nil {
		t.Fatal(err)
	}
	raw := data.Bytes()
	archive, err := zip.NewReader(bytes.NewReader(raw), int64(len(raw)))
	if err != nil {
		t.Fatal(err)
	}
	return archive, raw
}
func TestExtractAndUninstallKeepUnrelatedFiles(t *testing.T) {
	root := t.TempDir()
	m := testManifest()
	names := append(append([]string{}, m.Files...), "Uninstall.exe")
	archive, _ := testArchive(t, names)
	foreign := filepath.Join(root, "user settings.txt")
	if err := os.WriteFile(foreign, []byte("keep"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := Extract(root, m, archive, nil); err != nil {
		t.Fatal(err)
	}
	for _, name := range names {
		data, err := os.ReadFile(filepath.Join(root, filepath.FromSlash(name)))
		if err != nil || string(data) != "payload "+name {
			t.Fatalf("extracted %s: %q, %v", name, data, err)
		}
	}
	if err := RemoveFiles(root, m, false); err != nil {
		t.Fatal(err)
	}
	if data, err := os.ReadFile(foreign); err != nil || string(data) != "keep" {
		t.Fatalf("uninstall changed another file: %q, %v", data, err)
	}
	if _, err := os.Stat(filepath.Join(root, "resources")); !os.IsNotExist(err) {
		t.Fatalf("owned empty directory remains: %v", err)
	}
}

// TestExtractCreatesAFolderRemovedBeforeItOpens removes the empty folder between its creation and its opening, as the batch of an uninstaller that just finished can.
func TestExtractCreatesAFolderRemovedBeforeItOpens(t *testing.T) {
	defer func() { openRoot = os.OpenRoot }()
	m := testManifest()
	names := append(slices.Clone(m.Files), "Uninstall.exe")
	archive, _ := testArchive(t, names)

	destination := filepath.Join(t.TempDir(), "installed")
	opened := 0
	openRoot = func(name string) (*os.Root, error) {
		if opened++; opened <= 2 {
			if err := os.Remove(name); err != nil {
				t.Errorf("the folder was not created again: %v", err)
			}
		}
		return os.OpenRoot(name)
	}
	if err := Extract(destination, m, archive, nil); err != nil {
		t.Fatal(err)
	}
	for _, name := range names {
		if data, err := os.ReadFile(filepath.Join(destination, filepath.FromSlash(name))); err != nil || string(data) != "payload "+name {
			t.Errorf("extracted %s: %q, %v", name, data, err)
		}
	}

	// A folder that never stays ends the installation with the error.
	openRoot = func(name string) (*os.Root, error) {
		os.Remove(name)
		return os.OpenRoot(name)
	}
	if err := Extract(filepath.Join(t.TempDir(), "installed"), m, archive, nil); !os.IsNotExist(err) {
		t.Errorf("a folder removed every time gave %v", err)
	}
}

func TestExtractValidatesAllEntriesBeforeWriting(t *testing.T) {
	for _, bad := range []string{"../outside", "/outside", `dir\outside`, `C:/outside`, "App.exe"} {
		t.Run(bad, func(t *testing.T) {
			m := testManifest()
			archive, _ := testArchive(t, append(append(append([]string{}, m.Files...), "Uninstall.exe"), bad))
			destination := filepath.Join(t.TempDir(), "not-created")
			if err := Extract(destination, m, archive, nil); err == nil {
				t.Fatal("invalid archive was accepted")
			}
			if _, err := os.Stat(destination); !os.IsNotExist(err) {
				t.Fatal("archive validation wrote its destination")
			}
		})
	}
}
func TestFailedChecksumDoesNotReplaceAnExistingFile(t *testing.T) {
	m := testManifest()
	archive, data := testArchive(t, append(append([]string{}, m.Files...), "Uninstall.exe"))
	offset, err := archive.File[0].DataOffset()
	if err != nil {
		t.Fatal(err)
	}
	data[offset] ^= 1
	archive, err = zip.NewReader(bytes.NewReader(data), int64(len(data)))
	if err != nil {
		t.Fatal(err)
	}
	root := t.TempDir()
	original := filepath.Join(root, m.Exe)
	os.WriteFile(original, []byte("old version"), 0600)
	if err := Extract(root, m, archive, nil); err == nil {
		t.Fatal("corrupted payload was accepted")
	}
	got, err := os.ReadFile(original)
	if err != nil || string(got) != "old version" {
		t.Fatalf("failed extraction replaced the existing app: %q, %v", got, err)
	}
	entries, err := os.ReadDir(root)
	if err != nil {
		t.Fatal(err)
	}
	for _, entry := range entries {
		if strings.Contains(entry.Name(), ".nsgo-") {
			t.Error("failed extraction left a staging file")
		}
	}
}
func TestExtractDoesNotFollowADirectoryLinkOutsideTheRoot(t *testing.T) {
	root, outside := t.TempDir(), t.TempDir()
	if err := os.Symlink(outside, filepath.Join(root, "resources")); err != nil {
		t.Skipf("directory symlinks unavailable: %v", err)
	}
	m := testManifest()
	archive, _ := testArchive(t, append(append([]string{}, m.Files...), "Uninstall.exe"))
	if err := Extract(root, m, archive, nil); err == nil {
		t.Fatal("extraction escaped through a directory link")
	}
	entries, err := os.ReadDir(outside)
	if err != nil || len(entries) != 0 {
		t.Fatalf("extraction wrote outside the root: %v, %v", entries, err)
	}
}
func TestManifestRejectsAmbiguousAndReservedFiles(t *testing.T) {
	for _, name := range []string{"app.EXE", "Uninstall.exe", "../outside", `C:\outside`, "NUL.txt", "con", "dir/com1.dat", "lpt¹/file.txt", "CONIN$.log", "aux.v2", "dir./file.txt", "dir /file.txt", "file ", "bad?.txt"} {
		m := testManifest()
		m.Files = append(m.Files, name)
		if err := m.Validate(); err == nil {
			t.Errorf("accepted manifest file %q", name)
		}
	}
	for _, dir := range []string{"CON", "sub/NUL", "com²", "trailing."} {
		m := testManifest()
		m.Dirs = append(m.Dirs, dir)
		if err := m.Validate(); err == nil {
			t.Errorf("accepted manifest directory %q", dir)
		}
	}
	for _, exe := range []string{"NUL.exe", "con.exe", "aux.v2.exe", "COM1.exe", "lpt³.exe"} {
		m := testManifest()
		m.Exe = exe
		m.Files = []string{exe}
		if err := m.Validate(); err == nil {
			t.Errorf("accepted manifest executable %q", exe)
		}
	}
	m := testManifest()
	m.FileTypes = []FileType{{ProgID: m.ID + ".Document", Extensions: []string{"tar.gz"}}}
	if err := m.Validate(); err != nil {
		t.Fatalf("valid dotted extension: %v", err)
	}
}

func TestUpgradeRemovesDroppedFilesAndUninstallRemovesFolder(t *testing.T) {
	v1 := Manifest{
		ID:      "dev.nsgo.installer.upgrade",
		Name:    "Test App",
		Version: "1.0.0",
		Exe:     "App.exe",
		Files:   []string{"App.exe", "plugin.dll", "resources/old.png", "resources/sub/legacy.dat", "resources/keep.txt"},
		Dirs:    []string{"resources", "resources/sub"},
	}
	v2 := Manifest{
		ID:      v1.ID,
		Name:    v1.Name,
		Version: "1.1.0",
		Exe:     v1.Exe,
		Files:   []string{"App.exe", "resources/keep.txt"},
		Dirs:    []string{"resources"},
	}
	archiveV1, _ := testArchive(t, append(slices.Clone(v1.Files), "Uninstall.exe"))
	archiveV2, _ := testArchive(t, append(slices.Clone(v2.Files), "Uninstall.exe"))
	v1Record := InstalledRecord{Files: v1.Files, Dirs: v1.Dirs}
	v2Record := InstalledRecord{Files: v2.Files, Dirs: v2.Dirs}

	t.Run("upgrade drops removed files and uninstall removes empty folder", func(t *testing.T) {
		dir := filepath.Join(t.TempDir(), "Test App")
		if err := Extract(dir, v1, archiveV1, nil); err != nil {
			t.Fatal(err)
		}
		if err := Extract(dir, v2, archiveV2, nil); err != nil {
			t.Fatal(err)
		}
		if err := RemoveDroppedFiles(dir, v1Record, v2); err != nil {
			t.Fatal(err)
		}
		for _, gone := range []string{"plugin.dll", "resources/old.png", "resources/sub/legacy.dat", "resources/sub"} {
			if _, err := os.Stat(filepath.Join(dir, filepath.FromSlash(gone))); !os.IsNotExist(err) {
				t.Errorf("dropped entry %q still exists: %v", gone, err)
			}
		}
		for _, kept := range []string{"App.exe", "resources/keep.txt", "Uninstall.exe"} {
			if _, err := os.Stat(filepath.Join(dir, filepath.FromSlash(kept))); err != nil {
				t.Errorf("v2 entry %q missing after upgrade: %v", kept, err)
			}
		}
		if err := RemoveInstalled(dir, v2, v2Record, false); err != nil {
			t.Fatal(err)
		}
		if _, err := os.Stat(dir); !os.IsNotExist(err) {
			t.Fatalf("installation folder still exists after uninstall: %v", err)
		}
	})

	t.Run("unrelated files stay untouched through upgrade and uninstall", func(t *testing.T) {
		dir := filepath.Join(t.TempDir(), "Test App")
		if err := Extract(dir, v1, archiveV1, nil); err != nil {
			t.Fatal(err)
		}
		foreignRoot := filepath.Join(dir, "user-data.txt")
		foreignSub := filepath.Join(dir, "resources", "sub", "user-note.txt")
		if err := os.WriteFile(foreignRoot, []byte("keep-root"), 0o600); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(foreignSub, []byte("keep-sub"), 0o600); err != nil {
			t.Fatal(err)
		}
		if err := Extract(dir, v2, archiveV2, nil); err != nil {
			t.Fatal(err)
		}
		if err := RemoveDroppedFiles(dir, v1Record, v2); err != nil {
			t.Fatal(err)
		}
		if _, err := os.Stat(filepath.Join(dir, "plugin.dll")); !os.IsNotExist(err) {
			t.Fatalf("plugin.dll still exists: %v", err)
		}
		if _, err := os.Stat(filepath.Join(dir, "resources", "sub", "legacy.dat")); !os.IsNotExist(err) {
			t.Fatalf("legacy.dat still exists: %v", err)
		}
		if data, err := os.ReadFile(foreignRoot); err != nil || string(data) != "keep-root" {
			t.Fatalf("unrelated root file changed: %q, %v", data, err)
		}
		if data, err := os.ReadFile(foreignSub); err != nil || string(data) != "keep-sub" {
			t.Fatalf("unrelated nested file changed: %q, %v", data, err)
		}
		if err := RemoveInstalled(dir, v2, v2Record, false); err != nil {
			t.Fatal(err)
		}
		if data, err := os.ReadFile(foreignRoot); err != nil || string(data) != "keep-root" {
			t.Fatalf("uninstall removed unrelated root file: %q, %v", data, err)
		}
		if data, err := os.ReadFile(foreignSub); err != nil || string(data) != "keep-sub" {
			t.Fatalf("uninstall removed unrelated nested file: %q, %v", data, err)
		}
	})

	t.Run("upgrade without prior record succeeds and uninstall removes union", func(t *testing.T) {
		dir := filepath.Join(t.TempDir(), "Legacy App")
		if err := Extract(dir, v1, archiveV1, nil); err != nil {
			t.Fatal(err)
		}
		if err := Extract(dir, v2, archiveV2, nil); err != nil {
			t.Fatal(err)
		}
		// Earlier installer wrote no record: upgrade succeeds without error.
		if err := RemoveDroppedFiles(dir, InstalledRecord{}, v2); err != nil {
			t.Fatal(err)
		}
		// Uninstall with union of v2 manifest and v1 record (plus an invalid path ignored safely) removes everything and the folder.
		union := InstalledRecord{
			Files: append(slices.Clone(v1.Files), "../escape.txt"),
			Dirs:  append(slices.Clone(v1.Dirs), "../outside"),
		}
		if err := RemoveInstalled(dir, v2, union, false); err != nil {
			t.Fatal(err)
		}
		if _, err := os.Stat(dir); !os.IsNotExist(err) {
			t.Fatalf("installation folder still exists after union uninstall: %v", err)
		}
	})
}

func TestExtractLaterChecksumFailureKeepsPreviousVersion(t *testing.T) {
	m := testManifest()
	archive, data := testArchive(t, append(slices.Clone(m.Files), "Uninstall.exe"))
	// Corrupt the second entry (resources/日本語.txt) so the first entry (App.exe) has already been staged.
	offset, err := archive.File[1].DataOffset()
	if err != nil {
		t.Fatal(err)
	}
	data[offset] ^= 1
	archive, err = zip.NewReader(bytes.NewReader(data), int64(len(data)))
	if err != nil {
		t.Fatal(err)
	}
	root := t.TempDir()
	original := filepath.Join(root, m.Exe)
	if err := os.WriteFile(original, []byte("old app"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := Extract(root, m, archive, nil); err == nil {
		t.Fatal("corrupted second entry was accepted")
	}
	if got, err := os.ReadFile(original); err != nil || string(got) != "old app" {
		t.Fatalf("failed extraction replaced first file: %q, %v", got, err)
	}
	entries, err := os.ReadDir(root)
	if err != nil {
		t.Fatal(err)
	}
	for _, entry := range entries {
		if strings.Contains(entry.Name(), ".nsgo-") {
			t.Errorf("failed extraction left temporary file %q", entry.Name())
		}
	}
	if _, err := os.Stat(filepath.Join(root, "resources")); !os.IsNotExist(err) {
		t.Errorf("failed extraction left newly created directory: %v", err)
	}
}

func TestMultiStringRoundTrip(t *testing.T) {
	want := []string{"App.exe", "resources/日本語.txt", "resources/sub/file.dat"}
	encoded, err := encodeMultiString(want)
	if err != nil {
		t.Fatal(err)
	}
	if got := decodeMultiString(encoded); !slices.Equal(got, want) {
		t.Fatalf("decodeMultiString = %q, want %q", got, want)
	}
	empty, err := encodeMultiString(nil)
	if err != nil {
		t.Fatal(err)
	}
	if got := decodeMultiString(empty); len(got) != 0 {
		t.Fatalf("decodeMultiString(empty) = %q, want empty", got)
	}
	if _, err := encodeMultiString([]string{"bad\x00name"}); err == nil {
		t.Fatal("accepted NUL byte in multi-string")
	}
}

// An upgrade removes the WinSparkle.dll an earlier direct build left beside the app, even from an installation with no record of it, unless this version carries it still; the user's other files stay.
func TestUpgradeRemovesTheLegacyUpdater(t *testing.T) {
	dir := t.TempDir()
	for _, name := range []string{"App.exe", "WinSparkle.dll", "notes.txt"} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(name), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	carrying := testManifest()
	carrying.Files = append(carrying.Files, "winsparkle.dll")
	if err := RemoveLegacyUpdater(dir, carrying); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(dir, "WinSparkle.dll")); err != nil {
		t.Fatalf("a version carrying WinSparkle.dll lost it: %v", err)
	}
	for range 2 {
		if err := RemoveLegacyUpdater(dir, testManifest()); err != nil {
			t.Fatal(err)
		}
	}
	entries, _ := os.ReadDir(dir)
	var names []string
	for _, e := range entries {
		names = append(names, e.Name())
	}
	if !slices.Equal(names, []string{"App.exe", "notes.txt"}) {
		t.Fatalf("left %v", names)
	}
	if err := RemoveLegacyUpdater(filepath.Join(dir, "missing"), testManifest()); err != nil {
		t.Fatal(err)
	}
}
