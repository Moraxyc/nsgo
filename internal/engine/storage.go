package engine

import (
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"sync"

	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/internal/appdirs"
	"github.com/nsgo-dev/nsgo/internal/driver"
	"github.com/nsgo-dev/nsgo/internal/filelock"
	"github.com/nsgo-dev/nsgo/internal/logging"
)

// AppDirs returns app id's data, cache and logs directories on this system: Application Support, Caches and, on macOS, Logs in Library on Apple platforms, %APPDATA%, %LOCALAPPDATA% and its Logs on Windows, XDG_DATA_HOME, XDG_CACHE_HOME and XDG_STATE_HOME on Linux, each ignored where it is relative, as the XDG Base Directory specification has it, each with a directory named by id, or "default" when id names no directory. Android's runtime supplies the app's data and cache directories. On iOS, watchOS and Android, logs go in the data directory. All are "" on the web.
func AppDirs(id string) (data, cache, logs string) {
	return appDirs(runtime.GOOS, id, os.Getenv)
}

// AppGroupDirs returns an iOS app's directories with persistent data and
// logs in the App Group container shared with its App Clip. The cache
// stays in the bundle's sandbox, so purging it cannot discard shared data.
func AppGroupDirs(id, container string) (data, cache, logs string) {
	_, cache, _ = AppDirs(id)
	data = filepath.Join(container, "Library", "Application Support", "NSGo")
	return data, cache, filepath.Join(data, "logs")
}

func appDirs(goos, id string, env func(string) string) (data, cache, logs string) {
	return appdirs.Base(goos, id, env)
}

// NewStorage returns a store kept by backend, for platforms that keep the
// app's entries themselves, such as in the browser's localStorage.
func NewStorage(backend driver.StorageBackend) *core.Store {
	return NewStorageWithQuota(backend, 0)
}

// NewStorageWithQuota is NewStorage with an app quota in bytes.
func NewStorageWithQuota(backend driver.StorageBackend, quota int) *core.Store {
	if backend == nil {
		return core.NewStoreWithQuota(nil, quota)
	}
	if shared, ok := backend.(driver.StorageBackendWithChanges); ok {
		sb := sharedStorageBackend{storageBackend{backend}, shared}
		if u, ok := backend.(interface{ Unwatch() }); ok {
			return core.NewStoreWithQuota(unwatchableStorageBackend{sb, u}, quota)
		}
		return core.NewStoreWithQuota(sb, quota)
	}
	return core.NewStoreWithQuota(storageBackend{backend}, quota)
}

// storageBackend adapts the platform's private persistence messages to the
// host-facing contract core owns.
type storageBackend struct {
	driver.StorageBackend
}

// sharedStorageBackend is storageBackend for entries others change too.
type sharedStorageBackend struct {
	storageBackend
	shared driver.StorageBackendWithChanges
}

func (b sharedStorageBackend) Watch(changed func(keys ...string)) { b.shared.Watch(changed) }

func (b sharedStorageBackend) Read(key string) (string, bool, error) { return b.shared.Read(key) }

// unwatchableStorageBackend forwards optional Unwatch lifecycle hooks so
// native file watchers stop cleanly when no graphs remain attached.
type unwatchableStorageBackend struct {
	sharedStorageBackend
	unwatchable interface{ Unwatch() }
}

func (b unwatchableStorageBackend) Unwatch() { b.unwatchable.Unwatch() }

func (b storageBackend) Write(c core.StorageChange) {
	_ = b.WriteErr(c)
}

func (b storageBackend) WriteErr(c core.StorageChange) error {
	var op driver.StorageOp
	switch c.Op {
	case core.StorageSet:
		op = driver.StorageSet
	case core.StorageRemove:
		op = driver.StorageRemove
	case core.StorageClear:
		op = driver.StorageClear
	default:
		return nil
	}
	change := driver.StorageChange{Op: op, Key: c.Key, Value: c.Value}
	if checked, ok := b.StorageBackend.(driver.StorageBackendWithErrors); ok {
		return checked.WriteErr(change)
	}
	b.StorageBackend.Write(change)
	return nil
}

func (b storageBackend) Damaged() error {
	if d, ok := b.StorageBackend.(interface{ Damaged() error }); ok {
		return d.Damaged()
	}
	return nil
}

// OpenFileStorage returns the store kept in dir/storage.json and the
// storage.log beside it: the one already open in this process, so every
// engine of the app shares it, or a new one. The directory is made on the
// first write.
func OpenFileStorage(dir string) *core.Store {
	path := filepath.Join(dir, "storage.json")
	openMu.Lock()
	defer openMu.Unlock()
	if s := open[path]; s != nil {
		return s
	}
	f := &fileStorage{path: path}
	s := NewStorage(f)
	open[path] = s
	files = append(files, f)
	return s
}

var (
	openMu sync.Mutex
	open   = map[string]*core.Store{}
	files  []*fileStorage
)

// SyncStorage waits until every change made so far to the stores
// OpenFileStorage returned is written, then folds each one's log into its
// storage.json, so an app that stopped cleanly leaves one plain file.
// Platforms call it as the process ends, which would otherwise cut an
// in-flight write short.
func SyncStorage() {
	openMu.Lock()
	all := slices.Clone(files)
	openMu.Unlock()
	for _, f := range all {
		if err := f.compact(); err != nil {
			logging.Errorf("nsgo: the app's storage could not be compacted: %v", err)
		}
	}
}

// logMin is how many bytes of changes the log takes before storage.json is
// rewritten, however small that file is.
const logMin = 64 << 10

// fileStorage keeps the entries in storage.json, a JSON object, and the
// changes since it was last written in storage.log beside it, one JSON line
// each: ["set", key, value], ["remove", key] or ["clear"]. A change is
// appended to the log, and storage.json is rewritten, and the log removed,
// only once the log would grow past it and past logMin, so a change costs
// about twice its own bytes however much the other entries hold.
//
// Every read and write holds a cross-process advisory lock on
// storage.json.lock, and a write appends only its own change, so processes
// changing disjoint keys keep each other's changes. Replaying a log over
// the storage.json written from it gives the same entries, so a crash
// between writing that file and removing the log loses nothing, and a
// crash in an append loses only that change: a read replays the log's
// whole changes, skipping a damaged complete line and stopping at a final
// line without its line feed, and preserves a copy of a damaged log before
// rewriting it.
// fileStamp records a storage file's observed identity and length on disk so
// fileStorage can tell its own writes apart from another process's changes.
type fileStamp struct {
	exists bool
	info   fs.FileInfo
	size   int64
}

func (a fileStamp) matches(info fs.FileInfo, err error) bool {
	if errors.Is(err, fs.ErrNotExist) {
		return !a.exists
	}
	if err != nil || !a.exists || a.info == nil {
		return false
	}
	return os.SameFile(a.info, info) && info.Size() == a.size && info.ModTime().Equal(a.info.ModTime())
}

// errStorageClosed is returned when a fileStorage operation runs after Close.
var errStorageClosed = errors.New("engine: file storage is closed")

type fileStorage struct {
	path    string
	watchMu sync.Mutex // serializes Watch, Unwatch and Close; never held by onWatchEvent
	mu      sync.Mutex
	// log is storage.log as this process last read or wrote it, nil when
	// unknown, and logLen the bytes of its whole changes then.
	log    fs.FileInfo
	logLen int64
	// synced records storage.json and storage.log as last reflected in
	// core.Store's in-memory entries.
	loaded      bool
	syncedValid bool
	syncedJson  fileStamp
	syncedLog   fileStamp
	// damaged collects the files set aside as damaged over this storage's life.
	damaged error
	// changed is the store's external-change callback and stopWatch ends the
	// OS file watcher. closed is set permanently by Close.
	changed   func(keys ...string)
	stopWatch func()
	closed    bool
}

// Damaged reports files set aside as damaged, nil when none were.
func (f *fileStorage) Damaged() error {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.damaged
}

func (f *fileStorage) noteDamage(err error) {
	if err != nil {
		f.damaged = errors.Join(f.damaged, err)
	}
}

var (
	_ driver.StorageBackendWithErrors  = (*fileStorage)(nil)
	_ driver.StorageBackendWithChanges = (*fileStorage)(nil)
)

func (f *fileStorage) lockPath() string {
	return f.path + ".lock"
}

func (f *fileStorage) logPath() string {
	return strings.TrimSuffix(f.path, ".json") + ".log"
}

// Watch starts watching the directory holding storage.json and storage.log
// for changes made by other processes.
func (f *fileStorage) Watch(changed func(keys ...string)) {
	f.watchMu.Lock()
	defer f.watchMu.Unlock()

	f.mu.Lock()
	if f.closed {
		f.mu.Unlock()
		return
	}
	oldStop := f.stopWatch
	f.stopWatch = nil
	f.changed = changed
	f.mu.Unlock()

	if oldStop != nil {
		oldStop()
	}
	if changed == nil {
		return
	}

	dir := filepath.Dir(f.path)
	names := []string{filepath.Base(f.path), filepath.Base(f.logPath())}
	stop, err := filelock.WatchFiles(dir, names, f.onWatchEvent)
	if err != nil {
		if !errors.Is(err, errors.ErrUnsupported) {
			logging.Errorf("nsgo: the app's storage could not be watched: %v", err)
		}
		return
	}

	f.mu.Lock()
	if f.closed || f.changed == nil {
		f.mu.Unlock()
		stop()
		return
	}
	f.stopWatch = stop
	f.mu.Unlock()
}

// Unwatch stops the OS file watcher and waits for its goroutine to exit.
// A later Watch call resumes watching.
func (f *fileStorage) Unwatch() {
	f.watchMu.Lock()
	defer f.watchMu.Unlock()

	f.mu.Lock()
	stop := f.stopWatch
	f.stopWatch = nil
	f.changed = nil
	f.mu.Unlock()
	if stop != nil {
		stop()
	}
}

// Close permanently stops watching storage files and waits for background
// resources to exit.
func (f *fileStorage) Close() {
	f.watchMu.Lock()
	defer f.watchMu.Unlock()

	f.mu.Lock()
	f.closed = true
	stop := f.stopWatch
	f.stopWatch = nil
	f.changed = nil
	f.mu.Unlock()
	if stop != nil {
		stop()
	}
}

func (f *fileStorage) onWatchEvent() {
	f.mu.Lock()
	changed := f.changed
	if f.closed || changed == nil || !f.loaded {
		f.mu.Unlock()
		return
	}
	needNotify := !f.syncedValid || !f.diskMatchesSyncedLocked()
	if needNotify {
		f.syncedValid = false
	}
	f.mu.Unlock()
	if needNotify {
		changed()
	}
}

// diskMatchesSyncedLocked reports whether storage.json and storage.log on disk
// still match what core.Store's entries last synced. The caller holds f.mu.
func (f *fileStorage) diskMatchesSyncedLocked() bool {
	jinfo, jerr := os.Stat(f.path)
	if !f.syncedJson.matches(jinfo, jerr) {
		return false
	}
	linfo, lerr := os.Stat(f.logPath())
	return f.syncedLog.matches(linfo, lerr)
}

func (f *fileStorage) Load() (map[string]string, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.closed {
		return nil, errStorageClosed
	}
	var (
		entries             map[string]string
		jsonStamp, logStamp fileStamp
	)
	err := filelock.WithLockIfWritable(f.lockPath(), func() error {
		var rerr error
		entries, jsonStamp, logStamp, rerr = f.readLocked()
		return rerr
	})
	if err != nil {
		return nil, err
	}
	f.loaded = true
	f.syncedValid = true
	f.syncedJson = jsonStamp
	f.syncedLog = logStamp
	return entries, nil
}

// Read returns the latest on-disk value of key under the cross-process lock.
func (f *fileStorage) Read(key string) (string, bool, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.closed {
		return "", false, errStorageClosed
	}
	var entries map[string]string
	err := filelock.WithLockIfWritable(f.lockPath(), func() error {
		var rerr error
		entries, _, _, rerr = f.readLocked()
		return rerr
	})
	if err != nil {
		return "", false, err
	}
	v, ok := entries[key]
	return v, ok, nil
}

// readLocked returns storage.json's entries with the log's changes applied
// while the caller holds any cross-process lock, nil when neither file
// exists. A storage.json that reads but does not parse is set aside as
// storage.json.corrupt, with its log as storage.log.corrupt, rather than
// left for the next write to replace, and later damaged files are numbered
// beside them. Only a successfully quarantined file can start an empty
// store. A damaged complete line in the log is reported and a copy of the
// log preserved before its whole changes are kept in a repaired log.
func (f *fileStorage) readLocked() (map[string]string, fileStamp, fileStamp, error) {
	f.log = nil
	var (
		entries   map[string]string
		jsonStamp fileStamp
		logStamp  fileStamp
	)
	jfile, err := os.Open(f.path)
	switch {
	case errors.Is(err, fs.ErrNotExist):
	case err != nil:
		return nil, fileStamp{}, fileStamp{}, err
	default:
		jinfo, serr := jfile.Stat()
		var data []byte
		if serr == nil {
			data, serr = io.ReadAll(jfile)
		}
		cerr := jfile.Close()
		if serr != nil {
			return nil, fileStamp{}, fileStamp{}, serr
		}
		if cerr != nil {
			return nil, fileStamp{}, fileStamp{}, cerr
		}
		if entries, err = decodeStringMap(data); err != nil {
			return nil, fileStamp{}, fileStamp{}, f.setAside(err)
		}
		jsonStamp = fileStamp{exists: true, info: jinfo, size: jinfo.Size()}
	}
	file, err := os.Open(f.logPath())
	if errors.Is(err, fs.ErrNotExist) {
		return entries, jsonStamp, logStamp, nil
	}
	if err != nil {
		return nil, fileStamp{}, fileStamp{}, err
	}
	defer file.Close()
	info, err := file.Stat()
	if err != nil {
		return nil, fileStamp{}, fileStamp{}, err
	}
	log, err := io.ReadAll(file)
	if err != nil {
		return nil, fileStamp{}, fileStamp{}, err
	}
	if entries == nil {
		entries = map[string]string{}
	}
	end, damaged := replayLog(entries, log)
	f.log, f.logLen = info, end
	logStamp = fileStamp{exists: true, info: info, size: info.Size()}
	if damaged {
		f.log = nil
		if err := f.repairLogLocked(log); err != nil {
			// The load still succeeds from the whole changes replayed, and
			// the log left as it was keeps them for the next read.
			f.logLen = end
		} else if rinfo, rerr := os.Stat(f.logPath()); rerr == nil {
			f.log = rinfo
			logStamp = fileStamp{exists: true, info: rinfo, size: rinfo.Size()}
		} else if errors.Is(rerr, fs.ErrNotExist) {
			logStamp = fileStamp{}
		}
	}
	return entries, jsonStamp, logStamp, nil
}

// repairLogLocked preserves a copy of log, whose complete line was damaged,
// and rewrites storage.log with only its whole changes. The caller holds
// the lock.
func (f *fileStorage) repairLogLocked(log []byte) error {
	valid := wholeLogLines(log)
	copyPath, err := uniqueAside(f.logPath())
	if err != nil {
		f.noteDamage(&core.StorageDamagedError{Path: f.logPath()})
		return err
	}
	if err := writeFile(copyPath, log); err != nil {
		f.noteDamage(&core.StorageDamagedError{Path: f.logPath()})
		return err
	}
	if len(valid) == 0 {
		err = os.Remove(f.logPath())
		if errors.Is(err, fs.ErrNotExist) {
			err = nil
		}
	} else {
		err = writeFile(f.logPath(), valid)
	}
	if err != nil {
		f.noteDamage(&core.StorageDamagedError{Path: f.logPath(), Copy: copyPath})
		return err
	}
	_ = filelock.SyncDir(filepath.Dir(f.path))
	f.log, f.logLen = nil, int64(len(valid))
	f.noteDamage(&core.StorageDamagedError{Path: f.logPath(), Copy: copyPath})
	logging.Errorf("nsgo: the app's storage log was damaged; it was set aside as %s", copyPath)
	return nil
}

// setAside moves a storage.json that does not parse, and its log, out of
// the way, reporting an error only when they could not be moved. Each copy
// takes the next free .corrupt name, so a later damaged file never replaces
// an earlier copy.
func (f *fileStorage) setAside(parseErr error) error {
	jsonAside, logAside, err := f.asidePaths()
	if err != nil {
		return fmt.Errorf("%s: %w; it could not be set aside (%v)", f.path, parseErr, err)
	}
	// The log first: its changes were made to the entries set aside, and
	// one left without them would replay over none.
	err = filelock.ReplaceFile(f.logPath(), logAside)
	movedLog := err == nil
	if errors.Is(err, fs.ErrNotExist) {
		err = nil
	}
	if err == nil {
		err = filelock.ReplaceFile(f.path, jsonAside)
	}
	if err != nil {
		return fmt.Errorf("%s: %w; it could not be set aside (%v)", f.path, parseErr, err)
	}
	_ = filelock.SyncDir(filepath.Dir(f.path))
	f.noteDamage(&core.StorageDamagedError{Path: f.path, Copy: jsonAside, Err: parseErr})
	if movedLog {
		f.noteDamage(&core.StorageDamagedError{Path: f.logPath(), Copy: logAside})
	}
	logging.Errorf("nsgo: the app's storage could not be parsed: %v; it was set aside as %s", parseErr, jsonAside)
	return nil
}

// asidePaths returns the next free .corrupt paths for storage.json and its
// log together, the first choice being storage.json.corrupt and
// storage.log.corrupt.
func (f *fileStorage) asidePaths() (jsonAside, logAside string, err error) {
	for n := 1; ; n++ {
		suffix := ".corrupt"
		if n > 1 {
			suffix = fmt.Sprintf(".corrupt.%d", n)
		}
		jsonAside = f.path + suffix
		logAside = f.logPath() + suffix
		taken, err := pathTaken(jsonAside)
		if err != nil {
			return "", "", err
		}
		if taken {
			continue
		}
		if taken, err = pathTaken(logAside); err != nil {
			return "", "", err
		}
		if !taken {
			return jsonAside, logAside, nil
		}
	}
}

// uniqueAside returns the next free .corrupt path beside path.
func uniqueAside(path string) (string, error) {
	for n := 1; ; n++ {
		suffix := ".corrupt"
		if n > 1 {
			suffix = fmt.Sprintf(".corrupt.%d", n)
		}
		candidate := path + suffix
		taken, err := pathTaken(candidate)
		if err != nil {
			return "", err
		}
		if !taken {
			return candidate, nil
		}
	}
}

func pathTaken(path string) (bool, error) {
	_, err := os.Lstat(path)
	switch {
	case err == nil:
		return true, nil
	case errors.Is(err, fs.ErrNotExist):
		return false, nil
	default:
		return false, err
	}
}

func (f *fileStorage) Write(c driver.StorageChange) {
	if err := f.WriteErr(c); err != nil {
		logging.Errorf("nsgo: the app's storage could not be written: %v", err)
	}
}

// WriteErr keeps c under the cross-process lock: appended to the log, or,
// once the log has outgrown storage.json, in storage.json rewritten from
// the latest entries on disk.
func (f *fileStorage) WriteErr(c driver.StorageChange) error {
	if c.Op > driver.StorageClear {
		return nil
	}
	f.mu.Lock()
	var notify func(keys ...string)
	err := f.writeErrLocked(c, &notify)
	f.mu.Unlock()
	if notify != nil {
		notify()
	}
	return err
}

func (f *fileStorage) writeErrLocked(c driver.StorageChange, notify *func(keys ...string)) error {
	if f.closed {
		return errStorageClosed
	}
	dir := filepath.Dir(f.path)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	filelock.TightenDir(dir)

	return filelock.WithLock(f.lockPath(), func() error {
		wasSynced := f.loaded && f.syncedValid && f.diskMatchesSyncedLocked()
		finish := func(jsonStamp, logStamp fileStamp) {
			if wasSynced {
				f.syncedJson = jsonStamp
				f.syncedLog = logStamp
				f.syncedValid = true
				return
			}
			f.syncedValid = false
			if f.loaded && f.changed != nil {
				*notify = f.changed
			}
		}

		cleanTempFiles(dir)
		line := appendChange(nil, c)
		logLen, err := f.logLength()
		if err != nil {
			f.syncedValid = false
			return err
		}
		var snapshot int64
		info, err := os.Stat(f.path)
		exists := err == nil
		switch {
		case exists:
			snapshot = info.Size()
			filelock.TightenFile(f.path)
		case !errors.Is(err, fs.ErrNotExist):
			f.syncedValid = false
			return err
		}
		// The first change makes storage.json, which costs no more than a
		// log of it.
		if exists && logLen+int64(len(line)) <= max(snapshot, logMin) {
			logStamp, err := f.appendLocked(line, logLen)
			if err != nil {
				f.syncedValid = false
				return err
			}
			finish(fileStamp{exists: true, info: info, size: info.Size()}, logStamp)
			return nil
		}
		entries, _, _, err := f.readLocked()
		if err != nil {
			f.syncedValid = false
			return err
		}
		if entries == nil {
			entries = map[string]string{}
		}
		if f.log != nil {
			// The log is folded in before the change is kept: a log left
			// beside a file holding a later change would undo it.
			var jsonStamp fileStamp
			if snapshot, jsonStamp, err = f.rewriteLocked(entries); err != nil {
				f.syncedValid = false
				return err
			}
			if int64(len(line)) <= max(snapshot, logMin) {
				logStamp, err := f.appendLocked(line, 0)
				if err != nil {
					f.syncedValid = false
					return err
				}
				finish(jsonStamp, logStamp)
				return nil
			}
		}
		applyChange(entries, c)
		_, jsonStamp, err := f.rewriteLocked(entries)
		if err != nil {
			f.syncedValid = false
			return err
		}
		finish(jsonStamp, fileStamp{})
		return nil
	})
}

// logLength returns the bytes of the log's whole changes, reading it again
// only when another process may have changed it since this one last did.
// The caller holds the lock.
func (f *fileStorage) logLength() (int64, error) {
	info, err := os.Stat(f.logPath())
	if errors.Is(err, fs.ErrNotExist) {
		f.log = nil
		return 0, nil
	}
	if err != nil {
		return 0, err
	}
	if f.log != nil && os.SameFile(f.log, info) && info.Size() == f.logLen && info.ModTime().Equal(f.log.ModTime()) {
		return f.logLen, nil
	}
	log, err := os.ReadFile(f.logPath())
	if err != nil {
		return 0, err
	}
	end, damaged := replayLog(nil, log)
	if damaged {
		f.log = nil
		if err := f.repairLogLocked(log); err != nil {
			return 0, err
		}
		return f.logLen, nil
	}
	return end, nil
}

// appendLocked writes line to the log at offset at, the end of its whole
// changes, cutting off what follows them. The caller holds the lock.
func (f *fileStorage) appendLocked(line []byte, at int64) (stamp fileStamp, err error) {
	f.log = nil
	file, err := os.OpenFile(f.logPath(), os.O_WRONLY|os.O_CREATE, 0o600)
	if err != nil {
		return fileStamp{}, err
	}
	defer func() {
		if err != nil {
			// What part of the line was written is cut off again.
			_ = file.Truncate(at)
		}
		if cerr := file.Close(); err == nil {
			err = cerr
		}
	}()
	if err := filelock.ChmodFile(file, 0o600); err != nil {
		return fileStamp{}, err
	}
	if err := file.Truncate(at); err != nil {
		return fileStamp{}, err
	}
	if _, err := file.WriteAt(line, at); err != nil {
		return fileStamp{}, err
	}
	if err := file.Sync(); err != nil {
		return fileStamp{}, err
	}
	if at == 0 {
		// The log just made lasts a power loss with the change in it.
		if err := filelock.SyncDir(filepath.Dir(f.path)); err != nil {
			return fileStamp{}, err
		}
	}
	info, err := file.Stat()
	if err != nil {
		return fileStamp{}, err
	}
	f.log, f.logLen = info, at+int64(len(line))
	return fileStamp{exists: true, info: info, size: f.logLen}, nil
}

// rewriteLocked writes entries to storage.json and removes the log,
// returning the file's bytes and its on-disk stamp. The caller holds the lock.
func (f *fileStorage) rewriteLocked(entries map[string]string) (int64, fileStamp, error) {
	data := encodeStringMap(entries)
	if err := writeFile(f.path, data); err != nil {
		return 0, fileStamp{}, err
	}
	f.log = nil
	if err := os.Remove(f.logPath()); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return 0, fileStamp{}, err
	}
	info, err := os.Stat(f.path)
	if err != nil {
		return int64(len(data)), fileStamp{}, nil
	}
	return int64(len(data)), fileStamp{exists: true, info: info, size: info.Size()}, nil
}

// compact folds the log, if any, into storage.json.
func (f *fileStorage) compact() error {
	f.mu.Lock()
	var notify func(keys ...string)
	err := f.compactLocked(&notify)
	f.mu.Unlock()
	if notify != nil {
		notify()
	}
	return err
}

func (f *fileStorage) compactLocked(notify *func(keys ...string)) error {
	if f.closed {
		return nil
	}
	if _, err := os.Lstat(f.logPath()); err != nil {
		return nil
	}
	return filelock.WithLock(f.lockPath(), func() error {
		wasSynced := f.loaded && f.syncedValid && f.diskMatchesSyncedLocked()
		cleanTempFiles(filepath.Dir(f.path))
		entries, _, _, err := f.readLocked()
		if err != nil || f.log == nil {
			return err
		}
		_, jsonStamp, err := f.rewriteLocked(entries)
		if err != nil {
			f.syncedValid = false
			return err
		}
		if wasSynced {
			f.syncedJson = jsonStamp
			f.syncedLog = fileStamp{}
			f.syncedValid = true
		} else {
			f.syncedValid = false
			if f.loaded && f.changed != nil {
				*notify = f.changed
			}
		}
		return nil
	})
}

// cleanTempFiles removes stale .storage-*.tmp files a crashed write left in
// dir. The caller holds the cross-process lock every write holds while its
// temp file exists.
func cleanTempFiles(dir string) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return
	}
	for _, entry := range entries {
		name := entry.Name()
		if !entry.Type().IsRegular() || !strings.HasPrefix(name, ".storage-") || !strings.HasSuffix(name, ".tmp") {
			continue
		}
		_ = os.Remove(filepath.Join(dir, name))
	}
}

func writeFile(path string, data []byte) error {
	dir := filepath.Dir(path)
	file, err := os.CreateTemp(dir, ".storage-*.tmp")
	if err != nil {
		return err
	}
	tmp := file.Name()
	keep := false
	defer func() {
		if !keep {
			_ = os.Remove(tmp)
		}
	}()
	if err := filelock.ChmodFile(file, 0o600); err != nil {
		_ = file.Close()
		return err
	}
	if _, err := file.Write(data); err != nil {
		_ = file.Close()
		return err
	}
	if err := file.Sync(); err != nil {
		_ = file.Close()
		return err
	}
	if err := file.Close(); err != nil {
		return err
	}
	if err := filelock.ReplaceFile(tmp, path); err != nil {
		return err
	}
	keep = true
	return filelock.SyncDir(dir)
}

// SetDirs sets the app's directories and keeps its storage in a file in
// data, unless data is "". Its configuration directory is data until the
// platform sets ConfigDir (AppConfigDir).
func (o *Options) SetDirs(data, cache, logs string) {
	o.DataDir, o.CacheDir, o.LogsDir, o.ConfigDir = data, cache, logs, data
	if data != "" {
		o.Storage = OpenFileStorage(data)
	}
}

// AppConfigDir returns app id's configuration directory: XDG_CONFIG_HOME, else ~/.config, with a directory named by id on Linux and other XDG systems, ignoring a relative path as AppDirs does, and data, the app's data directory, on the platforms that keep no configuration apart from data, macOS, iOS, Windows, Android and the web among them.
func AppConfigDir(id, data string) string {
	return appConfigDir(runtime.GOOS, id, data, os.Getenv)
}

func appConfigDir(goos, id, data string, env func(string) string) string {
	return appdirs.Config(goos, id, data, env)
}
