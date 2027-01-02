package engine

import (
	"errors"
	"fmt"
	"maps"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/internal/driver"
)

func TestAppDirs(t *testing.T) {
	env := map[string]string{"HOME": "/h", "APPDATA": `C:\r`, "LOCALAPPDATA": `C:\l`}
	get := func(k string) string { return env[k] }
	for _, c := range []struct{ goos, id, data, cache, logs string }{
		{"darwin", "dev.app", "/h/Library/Application Support/dev.app", "/h/Library/Caches/dev.app", "/h/Library/Logs/dev.app"},
		{"darwin", "a/b", "/h/Library/Application Support/default", "/h/Library/Caches/default", "/h/Library/Logs/default"},
		{"darwin", "C:", "/h/Library/Application Support/default", "/h/Library/Caches/default", "/h/Library/Logs/default"},
		{"ios", "", "/h/Library/Application Support/default", "/h/Library/Caches/default", "/h/Library/Application Support/default/logs"},
		{"linux", "../x", "/h/.local/share/default", "/h/.cache/default", "/h/.local/state/default"},
		{"linux", "a:stream", "/h/.local/share/default", "/h/.cache/default", "/h/.local/state/default"},
		{"windows", "dev.app", filepath.Join(`C:\r`, "dev.app"), filepath.Join(`C:\l`, "dev.app"), filepath.Join(`C:\l`, "dev.app", "Logs")},
		{"windows", "..", filepath.Join(`C:\r`, "default"), filepath.Join(`C:\l`, "default"), filepath.Join(`C:\l`, "default", "Logs")},
		{"windows", "C:x", filepath.Join(`C:\r`, "default"), filepath.Join(`C:\l`, "default"), filepath.Join(`C:\l`, "default", "Logs")},
		{"windows", "a:stream", filepath.Join(`C:\r`, "default"), filepath.Join(`C:\l`, "default"), filepath.Join(`C:\l`, "default", "Logs")},
		{"android", "dev.app", "", "", ""},
		{"js", "dev.app", "", "", ""},
		{"wasip1", "dev.app", "", "", ""},
	} {
		data, cache, logs := appDirs(c.goos, c.id, get)
		if data != filepath.FromSlash(c.data) && data != c.data || cache != filepath.FromSlash(c.cache) && cache != c.cache {
			t.Errorf("%s %q: %q, %q; want %q, %q", c.goos, c.id, data, cache, c.data, c.cache)
		}
		if logs != filepath.FromSlash(c.logs) && logs != c.logs {
			t.Errorf("%s %q: logs %q, want %q", c.goos, c.id, logs, c.logs)
		}
	}
	if data, cache, logs := appDirs("linux", "a", func(string) string { return "" }); data != "" || cache != "" || logs != "" {
		t.Errorf("without a home: %q, %q, %q", data, cache, logs)
	}
	if _, _, logs := appDirs("windows", "a", func(k string) string { return map[string]string{"APPDATA": `C:\r`}[k] }); logs != "" {
		t.Errorf("without LOCALAPPDATA: logs %q", logs)
	}
	env["NSGO_DATA_DIR"], env["NSGO_CACHE_DIR"] = "/app/files", "/app/cache"
	if data, cache, logs := appDirs("android", "dev.app", get); data != "/app/files" || cache != "/app/cache" || logs != filepath.Join(data, "logs") {
		t.Errorf("Android runtime paths: data %q, cache %q, logs %q", data, cache, logs)
	}
	// The XDG Base Directory specification ignores a relative path, which would follow the directory the app starts in, and so does a relative HOME.
	rel := map[string]string{"HOME": "/h", "XDG_DATA_HOME": "data", "XDG_CACHE_HOME": "./cache", "XDG_STATE_HOME": "../state"}
	if data, cache, logs := appDirs("linux", "dev.app", func(k string) string { return rel[k] }); data != filepath.FromSlash("/h/.local/share/dev.app") || cache != filepath.FromSlash("/h/.cache/dev.app") || logs != filepath.FromSlash("/h/.local/state/dev.app") {
		t.Errorf("relative XDG directories: %q, %q, %q", data, cache, logs)
	}
	if data, cache, logs := appDirs("linux", "dev.app", func(k string) string { return map[string]string{"HOME": "h"}[k] }); data != "" || cache != "" || logs != "" {
		t.Errorf("a relative home: %q, %q, %q", data, cache, logs)
	}
	// An absolute XDG directory still applies when HOME is relative; only those falling back to HOME are empty.
	absWithRelHome := map[string]string{"HOME": "h", "XDG_DATA_HOME": "/data", "XDG_CACHE_HOME": "../cache"}
	if data, cache, logs := appDirs("linux", "dev.app", func(k string) string { return absWithRelHome[k] }); data != filepath.FromSlash("/data/dev.app") || cache != "" || logs != "" {
		t.Errorf("relative home with absolute XDG_DATA_HOME: %q, %q, %q", data, cache, logs)
	}
	env["XDG_STATE_HOME"] = "/state"
	for id, want := range map[string]string{"dev.app": "/state/dev.app", "default": "/state/default", "": "/state/default"} {
		if _, _, logs := appDirs("linux", id, get); logs != filepath.FromSlash(want) {
			t.Errorf("XDG_STATE_HOME, %q: logs %q, want %q", id, logs, want)
		}
	}
}

// graphOn returns storage for a graph over store, disposing the root when t ends.
func graphOn(t testing.TB, store *core.Store) core.Storage {
	t.Helper()
	root := core.NewRoot(core.RootOptions{Post: func(func()) {}, Storage: store})
	t.Cleanup(root.Dispose)
	return root.Storage()
}

func TestFileStorage(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "app")
	store := OpenFileStorage(dir)
	if OpenFileStorage(dir) != store {
		t.Fatal("a second open made another store")
	}
	s := graphOn(t, store)
	s.SetItem("a", "1")
	s.SetItem("b", "2")
	s.RemoveItem("a")
	SyncStorage()
	data, err := os.ReadFile(filepath.Join(dir, "storage.json"))
	if err != nil || string(data) != `{"b":"2"}` {
		t.Fatalf("storage.json = %s, %v", data, err)
	}
	if _, err := os.Stat(filepath.Join(dir, "storage.log")); !os.IsNotExist(err) {
		t.Fatalf("SyncStorage left a log: %v", err)
	}

	// A file that does not parse is set aside, not overwritten.
	other := filepath.Join(t.TempDir(), "app")
	os.MkdirAll(other, 0o755)
	os.WriteFile(filepath.Join(other, "storage.json"), []byte("{oops"), 0o644)
	s = graphOn(t, OpenFileStorage(other))
	if keys := s.Keys(); len(keys) != 0 {
		t.Fatalf("keys = %v", keys)
	}
	s.SetItem("c", "3")
	SyncStorage()
	if data, _ := os.ReadFile(filepath.Join(other, "storage.json.corrupt")); string(data) != "{oops" {
		t.Fatalf("set aside: %s", data)
	}
	if data, _ := os.ReadFile(filepath.Join(other, "storage.json")); string(data) != `{"c":"3"}` {
		t.Fatalf("storage.json = %s", data)
	}
}

func TestFileStorageReadFailureBlocksWrites(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "storage.json")
	if err := os.Mkdir(path, 0o755); err != nil {
		t.Fatal(err)
	}
	s := graphOn(t, OpenFileStorage(dir))
	readErr := s.Err()
	if readErr == nil {
		t.Fatal("reading a directory as storage succeeded")
	}
	if err := s.SetItem("key", "value"); err != readErr {
		t.Fatalf("SetItem = %v, want %v", err, readErr)
	}
	SyncStorage()
	if stat, err := os.Stat(path); err != nil || !stat.IsDir() {
		t.Fatalf("unreadable storage was overwritten: %v, %v", stat, err)
	}
}

func TestAppGroupStorageHandoff(t *testing.T) {
	container := t.TempDir()
	clip, clipCache, clipLogs := AppGroupDirs("dev.example.cafe.Clip", container)
	app, appCache, appLogs := AppGroupDirs("dev.example.cafe", container)
	if clip != app || clipLogs != appLogs || clipCache == appCache {
		t.Fatalf("app and clip directories: %q, %q; cache %q, %q; logs %q, %q", app, clip, appCache, clipCache, appLogs, clipLogs)
	}
	if want := filepath.Join(container, "Library", "Application Support", "NSGo"); app != want {
		t.Fatalf("shared data = %q, want %q", app, want)
	}
	storage := graphOn(t, OpenFileStorage(clip))
	if err := storage.SetItem("order", "table 12: two coffees"); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(clip, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(clip, "receipt.txt"), []byte("paid"), 0o600); err != nil {
		t.Fatal(err)
	}
	SyncStorage()
	// A fresh backend loads the on-disk file, bypassing the process's
	// open-store cache, as the full app does after the clip has exited.
	loaded := graphOn(t, NewStorage(&fileStorage{path: filepath.Join(app, "storage.json")}))
	if got, ok := loaded.GetItem("order"); !ok || got != "table 12: two coffees" {
		t.Fatalf("full app's stored order = %q, %v", got, ok)
	}
	if got, err := os.ReadFile(filepath.Join(app, "receipt.txt")); err != nil || string(got) != "paid" {
		t.Fatalf("full app's receipt = %q, %v", got, err)
	}
}

func TestEngineMakesAppDirs(t *testing.T) {
	root := t.TempDir()
	opts := Options{Size: driver.Size{Width: 100, Height: 100}}
	opts.SetDirs(filepath.Join(root, "data"), filepath.Join(root, "cache"), filepath.Join(root, "logs"))
	if opts.ConfigDir != opts.DataDir {
		t.Fatalf("SetDirs left ConfigDir %q, want the data directory", opts.ConfigDir)
	}
	opts.ConfigDir = filepath.Join(root, "config")
	var data, logs, config string
	r := &recorder{mounted: make(chan struct{}, 8)}
	e := Start(r, func(cx *core.Scope) core.Node {
		data = cx.DataDir()
		logs = cx.LogsDir()
		config = cx.ConfigDir()
		return core.View{}
	}, opts)
	<-r.mounted
	e.Close()
	if data != opts.DataDir {
		t.Fatalf("DataDir = %q", data)
	}
	if logs != opts.LogsDir {
		t.Fatalf("LogsDir = %q", logs)
	}
	if config != opts.ConfigDir {
		t.Fatalf("ConfigDir = %q", config)
	}
	for _, d := range []string{opts.DataDir, opts.CacheDir, opts.LogsDir, opts.ConfigDir} {
		if fi, err := os.Stat(d); err != nil || !fi.IsDir() {
			t.Fatalf("%s: %v", d, err)
		}
	}
}

// A host's data directory (nsgo.DataDir, an embedding's) moves the logs and settings with the data, so an embedded app writes nothing in the system's directories for its ID.
func TestHostDataDirMovesLogs(t *testing.T) {
	root := t.TempDir()
	opts := Options{Size: driver.Size{Width: 100, Height: 100}}
	opts.SetDirs(filepath.Join(root, "system", "data"), filepath.Join(root, "system", "cache"), filepath.Join(root, "system", "logs"))
	opts.ConfigDir = filepath.Join(root, "system", "config")
	host := filepath.Join(root, "host")
	opts.Host.DataDir = host
	var data, logs, config string
	r := &recorder{mounted: make(chan struct{}, 8)}
	e := Start(r, func(cx *core.Scope) core.Node {
		data, logs, config = cx.DataDir(), cx.LogsDir(), cx.ConfigDir()
		return core.View{}
	}, opts)
	<-r.mounted
	e.Close()
	if want := filepath.Join(host, "logs"); data != host || logs != want {
		t.Fatalf("DataDir, LogsDir = %q, %q; want %q, %q", data, logs, host, want)
	}
	if config != host {
		t.Fatalf("ConfigDir = %q, want %q", config, host)
	}
	if fi, err := os.Stat(logs); err != nil || !fi.IsDir() {
		t.Fatalf("%s: %v", logs, err)
	}
	for _, d := range []string{"data", "logs", "config"} {
		if _, err := os.Stat(filepath.Join(root, "system", d)); !os.IsNotExist(err) {
			t.Fatalf("the system's %s directory was made: %v", d, err)
		}
	}
}

// platformStorageRecorder implements only the private platform contract.
type platformStorageRecorder struct {
	changes []driver.StorageChange
}

func (*platformStorageRecorder) Load() (map[string]string, error) {
	return map[string]string{"kept": "old"}, nil
}

func (b *platformStorageRecorder) Write(c driver.StorageChange) {
	b.changes = append(b.changes, c)
}

func TestStorageBackendAdaptsHostChanges(t *testing.T) {
	backend := &platformStorageRecorder{}
	s := graphOn(t, NewStorage(backend))
	if v, ok := s.GetItem("kept"); !ok || v != "old" {
		t.Fatalf("loaded value = %q, %v", v, ok)
	}
	if err := s.SetItem("new", "value"); err != nil {
		t.Fatal(err)
	}
	s.RemoveItem("kept")
	s.Clear()
	want := []driver.StorageChange{
		{Op: driver.StorageSet, Key: "new", Value: "value"},
		{Op: driver.StorageRemove, Key: "kept"},
		{Op: driver.StorageClear},
	}
	if !slices.Equal(backend.changes, want) {
		t.Fatalf("platform changes = %#v, want %#v", backend.changes, want)
	}

	// No adapter is installed for an in-memory store.
	memory := graphOn(t, NewStorage(nil))
	if err := memory.SetItem("key", "value"); err != nil {
		t.Fatal(err)
	}
	memory.Clear()
	if len(memory.Keys()) != 0 {
		t.Fatal("in-memory storage retained a cleared key")
	}
}

func TestSetDirsPersistsAcrossEngineRestart(t *testing.T) {
	root := t.TempDir()
	dataDir := filepath.Join(root, "data")
	cacheDir := filepath.Join(root, "cache")
	logsDir := filepath.Join(dataDir, "logs")

	firstOpts := Options{Size: driver.Size{Width: 100, Height: 100}}
	firstOpts.SetDirs(dataDir, cacheDir, logsDir)
	if firstOpts.Storage == nil {
		t.Fatal("SetDirs left Storage nil")
	}

	r1 := &recorder{mounted: make(chan struct{}, 8)}
	e1 := Start(r1, func(cx *core.Scope) core.Node {
		store := cx.Storage()
		if err := store.SetItem("theme", "light"); err != nil {
			t.Errorf("SetItem theme: %v", err)
		}
		if err := store.SetItem("draft", "temp"); err != nil {
			t.Errorf("SetItem draft: %v", err)
		}
		return core.View{}
	}, firstOpts)
	<-r1.mounted
	e1.Close()
	SyncStorage()

	// Write a second update through the same store before simulating a cold
	// restart, ensuring an existing storage.json is atomically replaced.
	r1b := &recorder{mounted: make(chan struct{}, 8)}
	e1b := Start(r1b, func(cx *core.Scope) core.Node {
		store := cx.Storage()
		if err := store.SetItem("theme", "dark"); err != nil {
			t.Errorf("overwrite theme: %v", err)
		}
		store.RemoveItem("draft")
		if err := store.SetItem("locale", "zh-Hans"); err != nil {
			t.Errorf("SetItem locale: %v", err)
		}
		return core.View{}
	}, firstOpts)
	<-r1b.mounted
	e1b.Close()
	SyncStorage()

	storagePath := filepath.Join(dataDir, "storage.json")
	if _, err := os.Stat(storagePath + ".tmp"); !os.IsNotExist(err) {
		t.Fatalf("leftover temp file: %v", err)
	}
	if temps, err := filepath.Glob(filepath.Join(dataDir, ".storage-*.tmp")); err != nil || len(temps) != 0 {
		t.Fatalf("leftover unique temp files = %v, %v", temps, err)
	}

	// Evict the process's open-store cache so the next engine.Start must reload
	// storage.json from disk, as a restarted process does.
	openMu.Lock()
	delete(open, storagePath)
	openMu.Unlock()

	secondOpts := Options{Size: driver.Size{Width: 100, Height: 100}}
	secondOpts.SetDirs(dataDir, cacheDir, logsDir)
	var gotTheme, gotLocale string
	var hasTheme, hasLocale, hasDraft bool
	r2 := &recorder{mounted: make(chan struct{}, 8)}
	e2 := Start(r2, func(cx *core.Scope) core.Node {
		store := cx.Storage()
		gotTheme, hasTheme = store.GetItem("theme")
		gotLocale, hasLocale = store.GetItem("locale")
		_, hasDraft = store.GetItem("draft")
		return core.View{}
	}, secondOpts)
	<-r2.mounted
	e2.Close()

	if !hasTheme || gotTheme != "dark" {
		t.Fatalf("restarted theme = %q (%v), want dark (true)", gotTheme, hasTheme)
	}
	if !hasLocale || gotLocale != "zh-Hans" {
		t.Fatalf("restarted locale = %q (%v), want zh-Hans (true)", gotLocale, hasLocale)
	}
	if hasDraft {
		t.Fatal("removed key draft reappeared after restart")
	}
}

func TestFileStorageMultiProcessHelper(t *testing.T) {
	dir := os.Getenv("NSGO_STORAGE_HELPER_DIR")
	if dir == "" {
		return
	}
	prefix := os.Getenv("NSGO_STORAGE_HELPER_PREFIX")
	count, err := strconv.Atoi(os.Getenv("NSGO_STORAGE_HELPER_COUNT"))
	if err != nil || count <= 0 {
		t.Fatalf("invalid NSGO_STORAGE_HELPER_COUNT: %v", err)
	}
	store := NewStorage(&fileStorage{path: filepath.Join(dir, "storage.json")})
	s := graphOn(t, store)
	scratchKey := prefix + "_scratch"
	for i := range count {
		key := fmt.Sprintf("%s_k%02d", prefix, i)
		val := fmt.Sprintf("val-%s-%02d", prefix, i)
		if err := s.SetItem(key, val); err != nil {
			t.Fatalf("SetItem(%q): %v", key, err)
		}
		if err := s.SetItem(scratchKey, strconv.Itoa(i)); err != nil {
			t.Fatalf("SetItem(%q): %v", scratchKey, err)
		}
	}
	s.RemoveItem(scratchKey)
	if err := s.Err(); err != nil {
		t.Fatalf("RemoveItem(%q): %v", scratchKey, err)
	}
}

func TestFileStorageMultiProcessConcurrency(t *testing.T) {
	if runtime.GOOS == "js" {
		t.Skip("js/wasm cannot spawn child processes")
	}
	const (
		procs = 4
		keys  = 40
	)
	dir := filepath.Join(t.TempDir(), "shared")
	type procResult struct {
		prefix string
		out    []byte
		err    error
	}
	results := make([]procResult, procs)
	var wg sync.WaitGroup
	start := make(chan struct{})
	for i := range procs {
		prefix := fmt.Sprintf("p%d", i)
		wg.Go(func() {
			cmd := exec.Command(os.Args[0], "-test.run=^TestFileStorageMultiProcessHelper$")
			cmd.Env = append(os.Environ(),
				"NSGO_STORAGE_HELPER_DIR="+dir,
				"NSGO_STORAGE_HELPER_PREFIX="+prefix,
				"NSGO_STORAGE_HELPER_COUNT="+strconv.Itoa(keys),
			)
			<-start
			out, err := cmd.CombinedOutput()
			results[i] = procResult{prefix: prefix, out: out, err: err}
		})
	}
	close(start)
	wg.Wait()

	for _, res := range results {
		if res.err != nil {
			t.Fatalf("helper %s failed: %v\n%s", res.prefix, res.err, res.out)
		}
	}

	if _, err := os.Stat(filepath.Join(dir, "storage.json.corrupt")); !os.IsNotExist(err) {
		t.Fatalf("unexpected corrupt file: %v", err)
	}
	if temps, err := filepath.Glob(filepath.Join(dir, ".storage-*.tmp")); err != nil || len(temps) != 0 {
		t.Fatalf("leftover unique temp files = %v, %v", temps, err)
	}
	if _, err := os.Stat(filepath.Join(dir, "storage.json.tmp")); !os.IsNotExist(err) {
		t.Fatalf("unexpected legacy temp file: %v", err)
	}

	loaded := graphOn(t, NewStorage(&fileStorage{path: filepath.Join(dir, "storage.json")}))
	if err := loaded.Err(); err != nil {
		t.Fatalf("reload Err = %v", err)
	}
	gotKeys := loaded.Keys()
	if wantTotal := procs * keys; len(gotKeys) != wantTotal {
		t.Fatalf("loaded %d keys, want %d", len(gotKeys), wantTotal)
	}
	for i := range procs {
		pfx := fmt.Sprintf("p%d", i)
		if _, ok := loaded.GetItem(pfx + "_scratch"); ok {
			t.Fatalf("removed key %s_scratch reappeared", pfx)
		}
		for j := range keys {
			k := fmt.Sprintf("%s_k%02d", pfx, j)
			want := fmt.Sprintf("val-%s-%02d", pfx, j)
			if got, ok := loaded.GetItem(k); !ok || got != want {
				t.Fatalf("key %q = (%q, %v), want (%q, true)", k, got, ok, want)
			}
		}
	}
}

func TestFileStorageWriteErrorKeepsState(t *testing.T) {
	t.Run("readonly_dir", func(t *testing.T) {
		if runtime.GOOS == "windows" || runtime.GOOS == "js" {
			t.Skip("POSIX directory read-only mode test is Unix-only")
		}
		if os.Geteuid() == 0 {
			t.Skip("root bypasses POSIX directory read-only permissions")
		}
		dir := filepath.Join(t.TempDir(), "app")
		s := graphOn(t, NewStorage(&fileStorage{path: filepath.Join(dir, "storage.json")}))
		if err := s.SetItem("a", "old"); err != nil {
			t.Fatalf("initial SetItem: %v", err)
		}
		if err := os.Chmod(dir, 0o500); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = os.Chmod(dir, 0o700) })

		err := s.SetItem("a", "new")
		if err == nil {
			t.Fatal("SetItem on read-only directory returned nil error")
		}
		if got, ok := s.GetItem("a"); !ok || got != "old" {
			t.Fatalf("in-memory value after failed SetItem = (%q, %v), want (\"old\", true)", got, ok)
		}
		if s.Err() == nil {
			t.Fatal("Storage.Err() is nil after failed SetItem")
		}

		s.RemoveItem("a")
		if got, ok := s.GetItem("a"); !ok || got != "old" {
			t.Fatalf("in-memory value after failed RemoveItem = (%q, %v), want (\"old\", true)", got, ok)
		}
		if s.Err() == nil {
			t.Fatal("Storage.Err() is nil after failed RemoveItem")
		}

		s.Clear()
		if got, ok := s.GetItem("a"); !ok || got != "old" {
			t.Fatalf("in-memory value after failed Clear = (%q, %v), want (\"old\", true)", got, ok)
		}
		if s.Err() == nil {
			t.Fatal("Storage.Err() is nil after failed Clear")
		}

		raw, rerr := os.ReadFile(filepath.Join(dir, "storage.json"))
		if rerr != nil || string(raw) != `{"a":"old"}` {
			t.Fatalf("on-disk storage.json = %q, %v; want {\"a\":\"old\"}", raw, rerr)
		}

		// Restoring write permissions lets subsequent mutations succeed and clears Err.
		if err := os.Chmod(dir, 0o700); err != nil {
			t.Fatal(err)
		}
		if err := s.SetItem("a", "recovered"); err != nil {
			t.Fatalf("recovered SetItem: %v", err)
		}
		if s.Err() != nil {
			t.Fatalf("Storage.Err() = %v after successful write, want nil", s.Err())
		}
		if got, ok := s.GetItem("a"); !ok || got != "recovered" {
			t.Fatalf("recovered GetItem = (%q, %v), want (\"recovered\", true)", got, ok)
		}
	})

	t.Run("readonly_empty_dir_recovers", func(t *testing.T) {
		if runtime.GOOS == "windows" || runtime.GOOS == "js" {
			t.Skip("POSIX directory read-only mode test is Unix-only")
		}
		if os.Geteuid() == 0 {
			t.Skip("root bypasses POSIX directory read-only permissions")
		}
		dir := filepath.Join(t.TempDir(), "ro-empty")
		if err := os.Mkdir(dir, 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.Chmod(dir, 0o500); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = os.Chmod(dir, 0o700) })

		s := graphOn(t, NewStorage(&fileStorage{path: filepath.Join(dir, "storage.json")}))
		if err := s.SetItem("k", "v"); err == nil {
			t.Fatal("SetItem on read-only empty directory returned nil error")
		}
		if _, ok := s.GetItem("k"); ok {
			t.Fatal("failed SetItem mutated in-memory state")
		}
		if s.Err() == nil {
			t.Fatal("Storage.Err() is nil after failed SetItem")
		}

		if err := os.Chmod(dir, 0o700); err != nil {
			t.Fatal(err)
		}
		if err := s.SetItem("k", "v"); err != nil {
			t.Fatalf("SetItem after restoring permissions failed: %v", err)
		}
		if s.Err() != nil {
			t.Fatalf("Storage.Err() = %v after recovery, want nil", s.Err())
		}
	})

	t.Run("unwritable_parent", func(t *testing.T) {
		blocker := filepath.Join(t.TempDir(), "not-a-dir")
		if err := os.WriteFile(blocker, []byte("x"), 0o600); err != nil {
			t.Fatal(err)
		}
		s := graphOn(t, NewStorage(&fileStorage{path: filepath.Join(blocker, "sub", "storage.json")}))
		if err := s.SetItem("k", "v"); err == nil {
			t.Fatal("SetItem under file parent returned nil error")
		}
		if _, ok := s.GetItem("k"); ok {
			t.Fatal("failed SetItem mutated in-memory state")
		}
		if s.Err() == nil {
			t.Fatal("Storage.Err() is nil after failed SetItem")
		}
	})

	t.Run("blocked_lock_path", func(t *testing.T) {
		if runtime.GOOS == "js" {
			t.Skip("js/wasm does not open lock files")
		}
		dir := filepath.Join(t.TempDir(), "app")
		s := graphOn(t, NewStorage(&fileStorage{path: filepath.Join(dir, "storage.json")}))
		if err := s.SetItem("a", "old"); err != nil {
			t.Fatalf("initial SetItem: %v", err)
		}
		lockPath := filepath.Join(dir, "storage.json.lock")
		if err := os.Remove(lockPath); err != nil {
			t.Fatal(err)
		}
		if err := os.Mkdir(lockPath, 0o700); err != nil {
			t.Fatal(err)
		}
		if err := s.SetItem("a", "new"); err == nil {
			t.Fatal("SetItem with directory at lock path returned nil error")
		}
		if got, ok := s.GetItem("a"); !ok || got != "old" {
			t.Fatalf("in-memory value = (%q, %v), want (\"old\", true)", got, ok)
		}
		if s.Err() == nil {
			t.Fatal("Storage.Err() is nil after failed SetItem")
		}
	})
}

func TestFileStorageUnixPermissions(t *testing.T) {
	if runtime.GOOS == "windows" || runtime.GOOS == "js" {
		t.Skip("POSIX permissions are Unix-only")
	}

	t.Run("fresh_dir", func(t *testing.T) {
		dir := filepath.Join(t.TempDir(), "nested", "app")
		s := graphOn(t, NewStorage(&fileStorage{path: filepath.Join(dir, "storage.json")}))
		if err := s.SetItem("secret", "token"); err != nil {
			t.Fatalf("SetItem: %v", err)
		}
		if fi, err := os.Stat(dir); err != nil || fi.Mode().Perm() != 0o700 {
			t.Fatalf("dir mode = %v, %v; want 0700", fiMode(fi), err)
		}
		if fi, err := os.Stat(filepath.Join(dir, "storage.json")); err != nil || fi.Mode().Perm() != 0o600 {
			t.Fatalf("storage.json mode = %v, %v; want 0600", fiMode(fi), err)
		}
		if fi, err := os.Stat(filepath.Join(dir, "storage.json.lock")); err != nil || fi.Mode().Perm() != 0o600 {
			t.Fatalf("storage.json.lock mode = %v, %v; want 0600", fiMode(fi), err)
		}
	})

	t.Run("tightens_existing_loose_modes", func(t *testing.T) {
		dir := filepath.Join(t.TempDir(), "legacy")
		if err := os.Mkdir(dir, 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.Chmod(dir, 0o755); err != nil {
			t.Fatal(err)
		}
		storagePath := filepath.Join(dir, "storage.json")
		if err := os.WriteFile(storagePath, []byte(`{"old":"1"}`), 0o644); err != nil {
			t.Fatal(err)
		}
		if err := os.Chmod(storagePath, 0o644); err != nil {
			t.Fatal(err)
		}
		lockPath := storagePath + ".lock"
		if err := os.WriteFile(lockPath, nil, 0o644); err != nil {
			t.Fatal(err)
		}
		if err := os.Chmod(lockPath, 0o644); err != nil {
			t.Fatal(err)
		}

		s := graphOn(t, NewStorage(&fileStorage{path: storagePath}))
		if err := s.SetItem("new", "2"); err != nil {
			t.Fatalf("SetItem: %v", err)
		}
		if fi, err := os.Stat(dir); err != nil || fi.Mode().Perm() != 0o700 {
			t.Fatalf("tightened dir mode = %v, %v; want 0700", fiMode(fi), err)
		}
		if fi, err := os.Stat(storagePath); err != nil || fi.Mode().Perm() != 0o600 {
			t.Fatalf("replaced storage.json mode = %v, %v; want 0600", fiMode(fi), err)
		}
		if fi, err := os.Stat(lockPath); err != nil || fi.Mode().Perm() != 0o600 {
			t.Fatalf("tightened storage.json.lock mode = %v, %v; want 0600", fiMode(fi), err)
		}
	})

	t.Run("engine_app_dirs", func(t *testing.T) {
		root := t.TempDir()
		opts := Options{Size: driver.Size{Width: 100, Height: 100}}
		opts.SetDirs(filepath.Join(root, "data"), filepath.Join(root, "cache"), filepath.Join(root, "logs"))
		opts.ConfigDir = filepath.Join(root, "config")
		r := &recorder{mounted: make(chan struct{}, 8)}
		e := Start(r, func(cx *core.Scope) core.Node { return core.View{} }, opts)
		<-r.mounted
		e.Close()
		for _, d := range []string{opts.DataDir, opts.CacheDir, opts.LogsDir, opts.ConfigDir} {
			if fi, err := os.Stat(d); err != nil || fi.Mode().Perm() != 0o700 {
				t.Fatalf("%s mode = %v, %v; want 0700", d, fiMode(fi), err)
			}
		}
	})
}

func fiMode(fi os.FileInfo) string {
	if fi == nil {
		return "<nil>"
	}
	return fmt.Sprintf("%#o", fi.Mode().Perm())
}

// The configuration directory is XDG_CONFIG_HOME's, else ~/.config's, on Linux, ignoring a relative path, and the data directory where the platform keeps no settings apart from data.
func TestAppConfigDir(t *testing.T) {
	for _, c := range []struct {
		goos string
		env  map[string]string
		want string
	}{
		{"linux", map[string]string{"HOME": "/h"}, "/h/.config/dev.app"},
		{"linux", map[string]string{"HOME": "/h", "XDG_CONFIG_HOME": "/c"}, "/c/dev.app"},
		{"linux", map[string]string{"HOME": "/h", "XDG_CONFIG_HOME": "c"}, "/h/.config/dev.app"},
		{"linux", map[string]string{"HOME": "h", "XDG_CONFIG_HOME": "/c"}, "/c/dev.app"},
		{"linux", nil, ""},
		{"freebsd", map[string]string{"HOME": "/h"}, "/h/.config/dev.app"},
		{"linux", map[string]string{"HOME": "h"}, ""},
		{"darwin", map[string]string{"HOME": "/h", "XDG_CONFIG_HOME": "/c"}, "/data"},
		{"windows", map[string]string{"XDG_CONFIG_HOME": "/c"}, "/data"},
		{"android", nil, "/data"},
		{"ios", nil, "/data"},
		{"js", nil, "/data"},
		{"wasip1", nil, "/data"},
	} {
		if got := appConfigDir(c.goos, "dev.app", "/data", func(k string) string { return c.env[k] }); got != filepath.FromSlash(c.want) && got != c.want {
			t.Errorf("%s %v: %q, want %q", c.goos, c.env, got, c.want)
		}
	}
	for _, bad := range []string{"", ".", "..", "../x", "a/b", `a\b`, "a\x00b", ":", "C:evil", "foo:bar"} {
		if got := appConfigDir("linux", bad, "/data", func(k string) string { return map[string]string{"HOME": "/h"}[k] }); got != filepath.FromSlash("/h/.config/default") {
			t.Errorf("an ID naming no directory (%q): %q", bad, got)
		}
	}
}

func TestCoreAppDirsMatchesEngine(t *testing.T) {
	for _, id := range []string{"dev.app", "io.github.everyx.xtty", "", "..", "C:evil"} {
		data, cache, logs := AppDirs(id)
		config := AppConfigDir(id, data)
		got := core.AppDirs(id)
		want := core.AppDirectories{Data: data, Cache: cache, Logs: logs, Config: config}
		if got != want {
			t.Errorf("core.AppDirs(%q) = %+v, want engine %+v", id, got, want)
		}
	}
}

// loadFile reads dir's storage as a process starting anew would.
func loadFile(t *testing.T, dir string) map[string]string {
	t.Helper()
	entries, err := (&fileStorage{path: filepath.Join(dir, "storage.json")}).Load()
	if err != nil {
		t.Fatal(err)
	}
	return entries
}

func TestFileStorageAppendsChangesToALog(t *testing.T) {
	dir := t.TempDir()
	path, logPath := filepath.Join(dir, "storage.json"), filepath.Join(dir, "storage.log")
	s := graphOn(t, NewStorage(&fileStorage{path: path}))
	large := strings.Repeat("x", 100<<10)
	if err := s.SetItem("large", large); err != nil {
		t.Fatal(err)
	}
	snapshot, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(logPath); !os.IsNotExist(err) {
		t.Fatalf("the first change made a log: %v", err)
	}

	// A small change appends only its own line, leaving the large value alone.
	s.SetItem("width", "240")
	s.SetItem("a\n\"b", "é\u2028")
	s.RemoveItem("width")
	if err := s.Err(); err != nil {
		t.Fatal(err)
	}
	if after, _ := os.ReadFile(path); string(after) != string(snapshot) {
		t.Fatal("a small change rewrote storage.json")
	}
	want := `["set","width","240"]` + "\n" + `["set","a\n\"b","é\u2028"]` + "\n" + `["remove","width"]` + "\n"
	if log, _ := os.ReadFile(logPath); string(log) != want {
		t.Fatalf("storage.log = %q, want %q", log, want)
	}
	if got := loadFile(t, dir); len(got) != 2 || got["large"] != large || got["a\n\"b"] != "é\u2028" {
		t.Fatalf("reloaded %d entries: %q", len(got), got["a\n\"b"])
	}

	// Once the log would outgrow storage.json, it is folded in first, so a
	// log left by a crash could not undo the change kept after it.
	value := strings.Repeat("v", 10<<10)
	rewrites := 0
	for i := range 20 {
		v := value + strconv.Itoa(i)
		if err := s.SetItem("k", v); err != nil {
			t.Fatal(err)
		}
		data, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		log, _ := os.ReadFile(logPath)
		if int64(len(log)) > max(int64(len(data)), logMin) {
			t.Fatalf("change %d: the log holds %d bytes beside %d", i, len(log), len(data))
		}
		if string(data) == string(snapshot) {
			continue
		}
		rewrites++
		snapshot = data
		entries, err := decodeStringMap(data)
		if err != nil {
			t.Fatal(err)
		}
		if entries["k"] == v || string(log) != string(appendChange(nil, driver.StorageChange{Op: driver.StorageSet, Key: "k", Value: v})) {
			t.Fatalf("change %d rewrote storage.json with itself in it, beside a log of %d bytes", i, len(log))
		}
	}
	if rewrites == 0 {
		t.Fatal("storage.json was never rewritten")
	}
	if got := loadFile(t, dir); got["k"] != value+"19" || got["large"] != large {
		t.Fatalf("reloaded k = %d bytes", len(got["k"]))
	}

	// A value larger than the file goes straight into it.
	huge := strings.Repeat("h", 300<<10)
	if err := s.SetItem("huge", huge); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(logPath); !os.IsNotExist(err) {
		t.Fatalf("a change larger than storage.json was logged: %v", err)
	}
	if got := loadFile(t, dir); got["huge"] != huge || got["k"] != value+"19" {
		t.Fatal("the rewritten file lost entries")
	}
}

func TestFileStorageLogReplaysWholeChanges(t *testing.T) {
	dir := t.TempDir()
	path, logPath := filepath.Join(dir, "storage.json"), filepath.Join(dir, "storage.log")
	os.WriteFile(path, []byte(`{"a":"1","b":"2"}`), 0o600)

	// A crash cut the last change short: it is dropped, and the next append
	// cuts it off.
	whole := `["set","a","3"]` + "\n" + `["clear"]` + "\n" + `["set","c","4"]` + "\n"
	os.WriteFile(logPath, []byte(whole+`["set","d","5`), 0o600)
	f := &fileStorage{path: path}
	root := core.NewRoot(core.RootOptions{Post: func(func()) {}, Storage: NewStorage(f)})
	s := root.Storage()
	if keys := s.Keys(); !slices.Equal(keys, []string{"c"}) {
		root.Dispose()
		t.Fatalf("keys = %v, want [c]", keys)
	}
	if err := s.SetItem("e", "6"); err != nil {
		root.Dispose()
		t.Fatal(err)
	}
	if log, _ := os.ReadFile(logPath); string(log) != whole+`["set","e","6"]`+"\n" {
		root.Dispose()
		t.Fatalf("storage.log = %q", log)
	}
	// Stop the first store before overwriting files directly on disk for the
	// cold-load checks below.
	root.Dispose()
	f.Close()

	// A damaged complete line is skipped, and whole changes after it apply.
	os.WriteFile(logPath, []byte(`["set","a","3"]`+"\n"+`["set","a"]`+"\n"+`["remove","b"]`+"\n"), 0o600)
	if got := loadFile(t, dir); len(got) != 1 || got["a"] != "3" {
		t.Fatalf("entries = %v", got)
	}

	// A log left beside the file written from it, as a crash before its
	// removal leaves it, replays to the same entries.
	os.WriteFile(logPath, []byte(`["set","a","3"]`+"\n"+`["remove","b"]`+"\n"+`["set","b","7"]`+"\n"), 0o600)
	before := loadFile(t, dir)
	os.WriteFile(path, encodeStringMap(before), 0o600)
	if after := loadFile(t, dir); !maps.Equal(before, after) {
		t.Fatalf("replayed over its own file: %v, want %v", after, before)
	}
}

func TestFileStorageKeepsAnotherProcessesAppends(t *testing.T) {
	dir := t.TempDir()
	path, logPath := filepath.Join(dir, "storage.json"), filepath.Join(dir, "storage.log")
	// Two backends of one file stand for two processes.
	one, two := &fileStorage{path: path}, &fileStorage{path: path}
	for _, w := range []struct {
		f    *fileStorage
		k, v string
	}{{one, "a", "1"}, {one, "b", "2"}, {two, "c", "3"}, {one, "d", "4"}, {two, "a", "5"}} {
		if err := w.f.WriteErr(driver.StorageChange{Op: driver.StorageSet, Key: w.k, Value: w.v}); err != nil {
			t.Fatal(err)
		}
	}
	// What a crash in the other process left of its change is cut off.
	file, _ := os.OpenFile(logPath, os.O_APPEND|os.O_WRONLY, 0)
	file.WriteString(`["set","z"`)
	file.Close()
	if err := one.WriteErr(driver.StorageChange{Op: driver.StorageRemove, Key: "b"}); err != nil {
		t.Fatal(err)
	}
	want := map[string]string{"a": "5", "c": "3", "d": "4"}
	if got := loadFile(t, dir); !maps.Equal(got, want) {
		t.Fatalf("entries = %v, want %v", got, want)
	}
	if log, _ := os.ReadFile(logPath); strings.Contains(string(log), `"z"`) {
		t.Fatalf("a torn change was kept: %q", log)
	}
}

func TestFileStorageKeepsEachDamagedCopy(t *testing.T) {
	dir := t.TempDir()
	path, logPath := filepath.Join(dir, "storage.json"), filepath.Join(dir, "storage.log")
	const first, second = "{first", "{second"
	for i, content := range []string{first, second} {
		if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(logPath, []byte(`["set","k","`+strconv.Itoa(i)+`"]`+"\n"), 0o600); err != nil {
			t.Fatal(err)
		}
		f := &fileStorage{path: path}
		root := core.NewRoot(core.RootOptions{Post: func(func()) {}, Storage: NewStorage(f)})
		keys := root.Storage().Keys()
		root.Dispose()
		f.Close()
		if len(keys) != 0 {
			t.Fatalf("run %d: keys = %v", i, keys)
		}
	}
	for _, c := range []struct{ path, want string }{
		{path + ".corrupt", first},
		{path + ".corrupt.2", second},
		{logPath + ".corrupt", `["set","k","0"]` + "\n"},
		{logPath + ".corrupt.2", `["set","k","1"]` + "\n"},
	} {
		if data, err := os.ReadFile(c.path); err != nil || string(data) != c.want {
			t.Fatalf("%s = %q, %v; want %q", c.path, data, err, c.want)
		}
	}
}

func TestFileStorageDamagedMiddleLogLineKeepsLaterChanges(t *testing.T) {
	dir := t.TempDir()
	path, logPath := filepath.Join(dir, "storage.json"), filepath.Join(dir, "storage.log")
	whole := `["set","a","one"]` + "\n" +
		`["set","b","two"]` + "\n" +
		`["set","c","three"]` + "\n" +
		`["set","d","four"]` + "\n"
	damaged := []byte(whole)
	line2 := len(`["set","a","one"]` + "\n")
	for i := line2; i < line2+16; i++ {
		damaged[i] = 0
	}
	if err := os.WriteFile(logPath, damaged, 0o600); err != nil {
		t.Fatal(err)
	}
	store := NewStorage(&fileStorage{path: path})
	s := graphOn(t, store)
	got := map[string]string{}
	for _, k := range s.Keys() {
		v, _ := s.GetItem(k)
		got[k] = v
	}
	want := map[string]string{"a": "one", "c": "three", "d": "four"}
	if !maps.Equal(got, want) {
		t.Fatalf("entries = %v, want %v", got, want)
	}
	var damagedErr *core.StorageDamagedError
	if !errors.As(s.Damaged(), &damagedErr) {
		t.Fatalf("Damaged() = %v, want *core.StorageDamagedError", s.Damaged())
	}
	if damagedErr.Path != logPath {
		t.Fatalf("Path = %q, want %q", damagedErr.Path, logPath)
	}
	if data, err := os.ReadFile(damagedErr.Copy); err != nil || string(data) != string(damaged) {
		t.Fatalf("copy at %s = %q, %v", damagedErr.Copy, data, err)
	}
	if err := s.SetItem("e", "five"); err != nil {
		t.Fatal(err)
	}
	want["e"] = "five"
	if reloaded := loadFile(t, dir); !maps.Equal(reloaded, want) {
		t.Fatalf("reloaded entries = %v, want %v", reloaded, want)
	}
}

func TestFileStorageReportsDamagedCopies(t *testing.T) {
	dir := t.TempDir()
	path, logPath := filepath.Join(dir, "storage.json"), filepath.Join(dir, "storage.log")
	if err := os.WriteFile(path, []byte("{oops"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(logPath, []byte(`["set","a","1"]`+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	store := NewStorage(&fileStorage{path: path})
	s := graphOn(t, store)
	if err := s.Err(); err != nil {
		t.Fatalf("Err() = %v after damaged storage was set aside, want nil", err)
	}
	var damagedErr *core.StorageDamagedError
	if !errors.As(s.Damaged(), &damagedErr) {
		t.Fatalf("Damaged() = %v, want *core.StorageDamagedError", s.Damaged())
	}
	if damagedErr.Path != path || damagedErr.Copy != path+".corrupt" {
		t.Fatalf("damage = %+v, want path %s and copy %s", damagedErr, path, path+".corrupt")
	}
	if data, err := os.ReadFile(damagedErr.Copy); err != nil || string(data) != "{oops" {
		t.Fatalf("copy at %s = %q, %v", damagedErr.Copy, data, err)
	}
	if !strings.Contains(s.Damaged().Error(), logPath+".corrupt") {
		t.Fatalf("Damaged() = %v, want the log copy path too", s.Damaged())
	}
	if !errors.As(store.Damaged(), &damagedErr) {
		t.Fatalf("Store.Damaged() = %v, want *core.StorageDamagedError", store.Damaged())
	}
}

func TestFileStorageCleansStaleTempFiles(t *testing.T) {
	dir := t.TempDir()
	stale := filepath.Join(dir, ".storage-123.tmp")
	if err := os.WriteFile(stale, []byte("stale"), 0o600); err != nil {
		t.Fatal(err)
	}
	s := graphOn(t, NewStorage(&fileStorage{path: filepath.Join(dir, "storage.json")}))
	if err := s.SetItem("a", "1"); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(stale); !os.IsNotExist(err) {
		t.Fatalf("stale temp file still exists: %v", err)
	}
}

func TestFileStorageSetsADamagedFileAsideWithItsLog(t *testing.T) {
	dir := t.TempDir()
	path, logPath := filepath.Join(dir, "storage.json"), filepath.Join(dir, "storage.log")
	os.WriteFile(path, []byte("{oops"), 0o600)
	os.WriteFile(logPath, []byte(`["set","a","1"]`+"\n"), 0o600)
	s := graphOn(t, NewStorage(&fileStorage{path: path}))
	if keys := s.Keys(); len(keys) != 0 {
		t.Fatalf("keys = %v", keys)
	}
	if data, _ := os.ReadFile(path + ".corrupt"); string(data) != "{oops" {
		t.Fatalf("storage.json.corrupt = %q", data)
	}
	if data, _ := os.ReadFile(logPath + ".corrupt"); string(data) != `["set","a","1"]`+"\n" {
		t.Fatalf("storage.log.corrupt = %q", data)
	}
	if err := s.SetItem("b", "2"); err != nil {
		t.Fatal(err)
	}
	if got := loadFile(t, dir); !maps.Equal(got, map[string]string{"b": "2"}) {
		t.Fatalf("entries = %v", got)
	}
}

// sharedPlatformStorage reports changes made elsewhere.
type sharedPlatformStorage struct {
	platformStorageRecorder
	changed func(keys ...string)
}

func (b *sharedPlatformStorage) Watch(changed func(keys ...string)) { b.changed = changed }

func (b *sharedPlatformStorage) Read(key string) (string, bool, error) { return "elsewhere", true, nil }

func TestStorageBackendAdaptsReports(t *testing.T) {
	backend := &sharedPlatformStorage{}
	s := graphOn(t, NewStorage(backend))
	if v, _ := s.GetItem("kept"); v != "old" || backend.changed == nil {
		t.Fatalf("loaded value = %q, watched = %v", v, backend.changed != nil)
	}
	backend.changed("kept")
	for deadline := time.Now().Add(5 * time.Second); ; time.Sleep(time.Millisecond) {
		if v, _ := s.GetItem("kept"); v == "elsewhere" {
			break
		} else if time.Now().After(deadline) {
			t.Fatalf("kept = %q after the report", v)
		}
	}

	// A platform without reports gets no hook.
	if _, ok := any(storageBackend{&platformStorageRecorder{}}).(core.StorageBackendWithChanges); ok {
		t.Fatal("a platform that reports nothing is watched")
	}
}

// reactiveStoreGraph runs a single-threaded reactive graph on store with an
// engine-like post queue so tests can wait for cross-process updates and
// reactive effect reruns cleanly.
type reactiveStoreGraph struct {
	root    *core.Scope
	storage core.Storage
	backend *fileStorage
	mu      sync.Mutex
	queue   []func()
	signal  chan struct{}
}

func newReactiveStoreGraph(t *testing.T, path string) *reactiveStoreGraph {
	t.Helper()
	f := &fileStorage{path: path}
	g := &reactiveStoreGraph{
		backend: f,
		signal:  make(chan struct{}, 64),
	}
	g.root = core.NewRoot(core.RootOptions{
		Storage: NewStorage(f),
		Post: func(fn func()) {
			g.mu.Lock()
			g.queue = append(g.queue, fn)
			g.mu.Unlock()
			select {
			case g.signal <- struct{}{}:
			default:
			}
		},
	})
	g.storage = g.root.Storage()
	t.Cleanup(func() {
		g.root.Dispose()
		f.Close()
	})
	return g
}

func (g *reactiveStoreGraph) drain() {
	for {
		g.mu.Lock()
		if len(g.queue) == 0 {
			g.mu.Unlock()
			return
		}
		fn := g.queue[0]
		g.queue = g.queue[1:]
		g.mu.Unlock()
		fn()
	}
}

func waitUntil(t *testing.T, timeout time.Duration, step func(), cond func() bool, desc string) {
	t.Helper()
	deadline := time.Now().Add(timeout)
	for {
		if step != nil {
			step()
		}
		if cond() {
			return
		}
		if time.Now().After(deadline) {
			t.Fatalf("timed out waiting for %s", desc)
		}
		time.Sleep(10 * time.Millisecond)
	}
}

func TestFileStorageCrossStoreSyncAndReactiveComputations(t *testing.T) {
	if runtime.GOOS == "js" || runtime.GOOS == "wasip1" {
		t.Skip("OS file watching is unavailable on wasm")
	}
	dir := filepath.Join(t.TempDir(), "shared")
	path := filepath.Join(dir, "storage.json")

	procA := newReactiveStoreGraph(t, path)
	procB := newReactiveStoreGraph(t, path)

	// Both stores start on an empty missing directory and track reactive reads.
	var seenB []string
	otherRunsB := 0
	keysRunsB := 0
	procB.root.Effect(func() {
		v, _ := procB.storage.GetItem("k")
		seenB = append(seenB, v)
	})
	procB.root.Effect(func() {
		procB.storage.GetItem("other")
		otherRunsB++
	})
	procB.root.Effect(func() {
		procB.storage.Keys()
		keysRunsB++
	})
	var seenA []string
	procA.root.Effect(func() {
		v, _ := procA.storage.GetItem("k")
		seenA = append(seenA, v)
	})

	// Process A sets "k" = "1": Process B observes "1" and reruns its computation.
	if err := procA.storage.SetItem("k", "1"); err != nil {
		t.Fatalf("procA SetItem: %v", err)
	}
	waitUntil(t, 5*time.Second, procB.drain, func() bool {
		v, ok := procB.storage.GetItem("k")
		return ok && v == "1" && len(seenB) >= 2 && seenB[len(seenB)-1] == "1"
	}, `procB to observe k="1"`)

	if otherRunsB != 1 {
		t.Fatalf("unrelated key reader ran %d times, want 1", otherRunsB)
	}

	// Read-merge-write in Process B preserves Process A's write and propagates back to A.
	cur, ok := procB.storage.GetItem("k")
	if !ok || cur != "1" {
		t.Fatalf("procB GetItem(k) = (%q, %v), want (1, true)", cur, ok)
	}
	if err := procB.storage.SetItem("k", cur+"+b"); err != nil {
		t.Fatalf("procB merged SetItem: %v", err)
	}
	waitUntil(t, 5*time.Second, procA.drain, func() bool {
		v, ok := procA.storage.GetItem("k")
		return ok && v == "1+b" && len(seenA) >= 3 && seenA[len(seenA)-1] == "1+b"
	}, `procA to observe merged k="1+b"`)

	// Removal in Process A propagates to Process B.
	procA.storage.RemoveItem("k")
	if err := procA.storage.Err(); err != nil {
		t.Fatalf("procA RemoveItem: %v", err)
	}
	waitUntil(t, 5*time.Second, procB.drain, func() bool {
		_, ok := procB.storage.GetItem("k")
		return !ok && seenB[len(seenB)-1] == ""
	}, `procB to observe removal of k`)

	// Clear in Process A propagates to Process B.
	if err := procA.storage.SetItem("x", "10"); err != nil {
		t.Fatal(err)
	}
	waitUntil(t, 5*time.Second, procB.drain, func() bool {
		v, ok := procB.storage.GetItem("x")
		return ok && v == "10"
	}, `procB to observe x="10"`)
	procA.storage.Clear()
	if err := procA.storage.Err(); err != nil {
		t.Fatalf("procA Clear: %v", err)
	}
	waitUntil(t, 5*time.Second, procB.drain, func() bool {
		return len(procB.storage.Keys()) == 0
	}, `procB to observe Clear`)
	if keysRunsB < 4 {
		t.Fatalf("keys reader ran %d times, want >= 4", keysRunsB)
	}
}

func TestFileStorageSyncPreservesLocalLaterWrite(t *testing.T) {
	if runtime.GOOS == "js" || runtime.GOOS == "wasip1" {
		t.Skip("OS file watching is unavailable on wasm")
	}
	dir := filepath.Join(t.TempDir(), "preserve")
	path := filepath.Join(dir, "storage.json")

	procA := newReactiveStoreGraph(t, path)
	procB := newReactiveStoreGraph(t, path)

	// Load both stores so both are initialized.
	procA.storage.Keys()
	procB.storage.Keys()

	// Process A writes "a" and "shared".
	if err := procA.storage.SetItem("a", "fromA"); err != nil {
		t.Fatal(err)
	}
	if err := procA.storage.SetItem("shared", "fromA"); err != nil {
		t.Fatal(err)
	}
	// Immediately write "shared" and "b" in Process B without waiting for the watch event first.
	if err := procB.storage.SetItem("shared", "fromB"); err != nil {
		t.Fatal(err)
	}
	if err := procB.storage.SetItem("b", "fromB"); err != nil {
		t.Fatal(err)
	}

	// Process B must keep its own later write for "shared" and "b", while picking up "a".
	waitUntil(t, 5*time.Second, procB.drain, func() bool {
		a, okA := procB.storage.GetItem("a")
		b, okB := procB.storage.GetItem("b")
		sh, okS := procB.storage.GetItem("shared")
		return okA && a == "fromA" && okB && b == "fromB" && okS && sh == "fromB"
	}, "procB to keep local writes and pick up procA's disjoint key")

	// Process A must converge to the exact same state.
	waitUntil(t, 5*time.Second, procA.drain, func() bool {
		a, okA := procA.storage.GetItem("a")
		b, okB := procA.storage.GetItem("b")
		sh, okS := procA.storage.GetItem("shared")
		return okA && a == "fromA" && okB && b == "fromB" && okS && sh == "fromB"
	}, "procA to converge to merged state")
}

func TestFileStorageSyncAcrossCompaction(t *testing.T) {
	if runtime.GOOS == "js" || runtime.GOOS == "wasip1" {
		t.Skip("OS file watching is unavailable on wasm")
	}
	dir := filepath.Join(t.TempDir(), "compact")
	path := filepath.Join(dir, "storage.json")

	procA := newReactiveStoreGraph(t, path)
	procB := newReactiveStoreGraph(t, path)

	// Seed a large entry so subsequent writes append to storage.log and then trigger compaction.
	large := strings.Repeat("L", 70<<10)
	if err := procA.storage.SetItem("large", large); err != nil {
		t.Fatal(err)
	}
	waitUntil(t, 5*time.Second, procB.drain, func() bool {
		v, ok := procB.storage.GetItem("large")
		return ok && v == large
	}, "procB to observe initial large snapshot")

	// Small append into storage.log.
	if err := procA.storage.SetItem("small", "v1"); err != nil {
		t.Fatal(err)
	}
	waitUntil(t, 5*time.Second, procB.drain, func() bool {
		v, ok := procB.storage.GetItem("small")
		return ok && v == "v1"
	}, "procB to observe log append")

	// Trigger storage.json compaction by writing enough data to exceed logMin / snapshot size.
	chunk := strings.Repeat("c", 12<<10)
	for i := range 10 {
		if err := procA.storage.SetItem("seq", fmt.Sprintf("%s-%d", chunk, i)); err != nil {
			t.Fatal(err)
		}
	}
	wantSeq := fmt.Sprintf("%s-9", chunk)
	waitUntil(t, 5*time.Second, procB.drain, func() bool {
		v, ok := procB.storage.GetItem("seq")
		return ok && v == wantSeq
	}, "procB to observe compacted storage.json rewrite")

	// Explicit compact (as SyncStorage does) followed by another append still propagates.
	if err := procA.backend.compact(); err != nil {
		t.Fatalf("compact: %v", err)
	}
	if err := procA.storage.SetItem("after_compact", "ok"); err != nil {
		t.Fatal(err)
	}
	waitUntil(t, 5*time.Second, procB.drain, func() bool {
		v, ok := procB.storage.GetItem("after_compact")
		return ok && v == "ok"
	}, "procB to observe post-compaction write")
}

func TestFileStorageSyncConcurrentInterleavedWrites(t *testing.T) {
	if runtime.GOOS == "js" || runtime.GOOS == "wasip1" {
		t.Skip("OS file watching is unavailable on wasm")
	}
	dir := filepath.Join(t.TempDir(), "interleaved")
	path := filepath.Join(dir, "storage.json")

	procA := newReactiveStoreGraph(t, path)
	procB := newReactiveStoreGraph(t, path)
	procA.storage.Keys()
	procB.storage.Keys()

	const n = 25
	var wg sync.WaitGroup
	errs := make(chan error, 2)
	wg.Go(func() {
		for i := range n {
			val := fmt.Sprintf("a-%d-%s", i, strings.Repeat("x", 4096))
			if err := procA.storage.SetItem(fmt.Sprintf("a_%02d", i), val); err != nil {
				errs <- err
				return
			}
		}
	})
	wg.Go(func() {
		for i := range n {
			val := fmt.Sprintf("b-%d-%s", i, strings.Repeat("y", 4096))
			if err := procB.storage.SetItem(fmt.Sprintf("b_%02d", i), val); err != nil {
				errs <- err
				return
			}
		}
	})
	wg.Wait()
	close(errs)
	for err := range errs {
		t.Fatalf("concurrent write error: %v", err)
	}

	wantTotal := 2 * n
	waitUntil(t, 5*time.Second, func() {
		procA.drain()
		procB.drain()
	}, func() bool {
		return len(procA.storage.Keys()) == wantTotal && len(procB.storage.Keys()) == wantTotal
	}, "both stores to converge on all interleaved keys")

	disk := loadFile(t, dir)
	if len(disk) != wantTotal {
		t.Fatalf("on-disk keys = %d, want %d", len(disk), wantTotal)
	}
	for k, want := range disk {
		if got, ok := procA.storage.GetItem(k); !ok || got != want {
			t.Fatalf("procA[%q] = (%q, %v), want %q", k, got, ok, want)
		}
		if got, ok := procB.storage.GetItem(k); !ok || got != want {
			t.Fatalf("procB[%q] = (%q, %v), want %q", k, got, ok, want)
		}
	}
}

func TestFileStorageSyncRealProcessHelper(t *testing.T) {
	dir := os.Getenv("NSGO_STORAGE_SYNC_HELPER_DIR")
	if dir == "" {
		return
	}
	f := &fileStorage{path: filepath.Join(dir, "storage.json")}
	defer f.Close()
	s := graphOn(t, NewStorage(f))
	if err := s.SetItem("k", "1"); err != nil {
		t.Fatalf("SetItem k=1: %v", err)
	}
	if err := s.SetItem("k", "2"); err != nil {
		t.Fatalf("SetItem k=2: %v", err)
	}
	s.RemoveItem("gone")
	if err := s.Err(); err != nil {
		t.Fatalf("RemoveItem gone: %v", err)
	}
	if err := f.compact(); err != nil {
		t.Fatalf("compact: %v", err)
	}
}

func TestFileStorageSyncAcrossRealProcesses(t *testing.T) {
	if runtime.GOOS == "js" || runtime.GOOS == "wasip1" {
		t.Skip("wasm cannot spawn child processes")
	}
	dir := filepath.Join(t.TempDir(), "realproc")
	path := filepath.Join(dir, "storage.json")

	parent := newReactiveStoreGraph(t, path)
	if err := parent.storage.SetItem("gone", "initial"); err != nil {
		t.Fatal(err)
	}
	var seen []string
	parent.root.Effect(func() {
		v, _ := parent.storage.GetItem("k")
		seen = append(seen, v)
	})

	cmd := exec.Command(os.Args[0], "-test.run=^TestFileStorageSyncRealProcessHelper$")
	cmd.Env = append(os.Environ(), "NSGO_STORAGE_SYNC_HELPER_DIR="+dir)
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("child process failed: %v\n%s", err, out)
	}

	waitUntil(t, 5*time.Second, parent.drain, func() bool {
		v, ok := parent.storage.GetItem("k")
		_, hasGone := parent.storage.GetItem("gone")
		return ok && v == "2" && !hasGone && len(seen) >= 2 && seen[len(seen)-1] == "2"
	}, "parent process to observe child process writes and removal")
}

func TestFileStorageCloseStopsWatcherCleanly(t *testing.T) {
	if runtime.GOOS == "js" || runtime.GOOS == "wasip1" {
		t.Skip("OS file watching is unavailable on wasm")
	}
	dir := filepath.Join(t.TempDir(), "close")
	path := filepath.Join(dir, "storage.json")

	f := &fileStorage{path: path}
	store := NewStorage(f)
	root := core.NewRoot(core.RootOptions{Post: func(func()) {}, Storage: store})
	s := root.Storage()
	if err := s.SetItem("a", "1"); err != nil {
		t.Fatal(err)
	}

	// Disposing the root unwatches cleanly without closing the backend permanently.
	root.Dispose()
	f.mu.Lock()
	stoppedAfterDispose := f.stopWatch == nil
	f.mu.Unlock()
	if !stoppedAfterDispose {
		t.Fatal("watcher remained active after last root disposed")
	}

	// Close is idempotent and prevents further watching.
	f.Close()
	f.Close()
	f.Watch(func(...string) { t.Error("closed fileStorage invoked Watch callback") })
	f.mu.Lock()
	stoppedAfterClose := f.stopWatch == nil && f.closed
	f.mu.Unlock()
	if !stoppedAfterClose {
		t.Fatal("closed fileStorage restarted watcher")
	}

	// External disk changes after Close do not panic or wake callbacks.
	other := &fileStorage{path: path}
	defer other.Close()
	if err := other.WriteErr(driver.StorageChange{Op: driver.StorageSet, Key: "a", Value: "2"}); err != nil {
		t.Fatal(err)
	}
}

func TestFileStorageCloseLeavesNothingTouchingDir(t *testing.T) {
	t.Run("remove_immediately_after_torn_log_write_and_close", func(t *testing.T) {
		whole := `["set","a","3"]` + "\n" + `["clear"]` + "\n" + `["set","c","4"]` + "\n"
		for i := range 50 {
			dir := filepath.Join(t.TempDir(), fmt.Sprintf("iter-%d", i))
			if err := os.MkdirAll(dir, 0o700); err != nil {
				t.Fatal(err)
			}
			path, logPath := filepath.Join(dir, "storage.json"), filepath.Join(dir, "storage.log")
			if err := os.WriteFile(path, []byte(`{"a":"1","b":"2"}`), 0o600); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(logPath, []byte(whole+`["set","d","5`), 0o600); err != nil {
				t.Fatal(err)
			}
			f := &fileStorage{path: path}
			root := core.NewRoot(core.RootOptions{Post: func(func()) {}, Storage: NewStorage(f)})
			s := root.Storage()
			if keys := s.Keys(); !slices.Equal(keys, []string{"c"}) {
				root.Dispose()
				f.Close()
				t.Fatalf("iter %d: keys = %v, want [c]", i, keys)
			}
			if err := s.SetItem("e", "6"); err != nil {
				root.Dispose()
				f.Close()
				t.Fatalf("iter %d: SetItem: %v", i, err)
			}
			root.Dispose()
			f.Close()

			if err := os.RemoveAll(dir); err != nil {
				t.Fatalf("iter %d: RemoveAll after Close: %v", i, err)
			}
			if _, err := os.Stat(dir); !os.IsNotExist(err) {
				t.Fatalf("iter %d: directory reappeared after RemoveAll: %v", i, err)
			}
		}
	})

	t.Run("remove_immediately_after_external_change_and_close", func(t *testing.T) {
		for i := range 50 {
			dir := filepath.Join(t.TempDir(), fmt.Sprintf("ext-%d", i))
			path := filepath.Join(dir, "storage.json")
			f := &fileStorage{path: path}
			root := core.NewRoot(core.RootOptions{Post: func(func()) {}, Storage: NewStorage(f)})
			s := root.Storage()
			if err := s.SetItem("a", "1"); err != nil {
				root.Dispose()
				f.Close()
				t.Fatalf("iter %d: initial SetItem: %v", i, err)
			}
			// Simulate another process updating disk right before a local write
			// so both the watcher and WriteErr's mismatch path notify Store.
			other := &fileStorage{path: path}
			if err := other.WriteErr(driver.StorageChange{Op: driver.StorageSet, Key: "b", Value: "2"}); err != nil {
				other.Close()
				root.Dispose()
				f.Close()
				t.Fatalf("iter %d: external WriteErr: %v", i, err)
			}
			other.Close()
			if err := s.SetItem("c", "3"); err != nil {
				root.Dispose()
				f.Close()
				t.Fatalf("iter %d: second SetItem: %v", i, err)
			}
			root.Dispose()
			f.Close()

			if err := os.RemoveAll(dir); err != nil {
				t.Fatalf("iter %d: RemoveAll after Close: %v", i, err)
			}
			if _, err := os.Stat(dir); !os.IsNotExist(err) {
				t.Fatalf("iter %d: directory reappeared after RemoveAll: %v", i, err)
			}
		}
	})

	t.Run("closed_backend_does_not_touch_dir", func(t *testing.T) {
		dir := t.TempDir()
		path := filepath.Join(dir, "storage.json")
		f := &fileStorage{path: path}
		root := core.NewRoot(core.RootOptions{Post: func(func()) {}, Storage: NewStorage(f)})
		s := root.Storage()
		if err := s.SetItem("a", "1"); err != nil {
			t.Fatal(err)
		}
		root.Dispose()
		f.Close()

		entries, err := os.ReadDir(dir)
		if err != nil {
			t.Fatal(err)
		}
		for _, e := range entries {
			if err := os.RemoveAll(filepath.Join(dir, e.Name())); err != nil {
				t.Fatal(err)
			}
		}

		if _, err := f.Load(); err == nil {
			t.Fatal("Load after Close returned nil error")
		}
		if _, _, err := f.Read("a"); err == nil {
			t.Fatal("Read after Close returned nil error")
		}
		if err := f.WriteErr(driver.StorageChange{Op: driver.StorageSet, Key: "b", Value: "2"}); err == nil {
			t.Fatal("WriteErr after Close returned nil error")
		}
		if err := f.compact(); err != nil {
			t.Fatalf("compact after Close = %v, want nil", err)
		}

		left, err := os.ReadDir(dir)
		if err != nil {
			t.Fatal(err)
		}
		if len(left) != 0 {
			var names []string
			for _, e := range left {
				names = append(names, e.Name())
			}
			t.Fatalf("closed fileStorage created files in dir: %v", names)
		}
	})
}
