package filelock

import (
	"encoding/binary"
	"os"
	"path/filepath"
	"runtime"
	"testing"
	"time"
	"unicode/utf16"
)

func makeInotifyRecord(wd int32, mask uint32, name string) []byte {
	var raw []byte
	if name != "" {
		raw = append([]byte(name), 0)
		for len(raw)%4 != 0 {
			raw = append(raw, 0)
		}
	}
	rec := make([]byte, inotifyEventHeaderSize+len(raw))
	binary.NativeEndian.PutUint32(rec[0:4], uint32(wd))
	binary.NativeEndian.PutUint32(rec[4:8], mask)
	binary.NativeEndian.PutUint32(rec[12:16], uint32(len(raw)))
	copy(rec[inotifyEventHeaderSize:], raw)
	return rec
}

func TestParseInotifyEvents(t *testing.T) {
	unrelated := makeInotifyRecord(1, 0x08, "storage.json.lock")
	target := makeInotifyRecord(1, 0x08, "storage.log")
	staleWD := makeInotifyRecord(2, inotifyIgnored, "")
	curGone := makeInotifyRecord(1, inotifyDeleteSelf, "")
	overflow := makeInotifyRecord(-1, inotifyQOverflow, "")

	if matched, ov, gone := parseInotifyEvents(unrelated, 1, "storage.json", "storage.log"); matched || ov || gone {
		t.Fatalf("unrelated = (%v, %v, %v), want all false", matched, ov, gone)
	}
	if matched, ov, gone := parseInotifyEvents(append(append([]byte(nil), unrelated...), target...), 1, "storage.json", "storage.log"); !matched || ov || gone {
		t.Fatalf("unrelated+target = (%v, %v, %v), want (true, false, false)", matched, ov, gone)
	}
	// IN_IGNORED from a previously removed watch descriptor must not mark curWD gone.
	if matched, ov, gone := parseInotifyEvents(staleWD, 1, "storage.json"); matched || ov || gone {
		t.Fatalf("staleWD = (%v, %v, %v), want all false", matched, ov, gone)
	}
	if matched, ov, gone := parseInotifyEvents(curGone, 1, "storage.json"); matched || ov || !gone {
		t.Fatalf("curGone = (%v, %v, %v), want (false, false, true)", matched, ov, gone)
	}
	if matched, ov, gone := parseInotifyEvents(overflow, 1, "storage.json"); matched || !ov || gone {
		t.Fatalf("overflow = (%v, %v, %v), want (false, true, false)", matched, ov, gone)
	}
}

func makeWinNotifyRecords(names ...string) []byte {
	var out []byte
	for i, name := range names {
		u16 := utf16.Encode([]rune(name))
		nameBytes := len(u16) * 2
		recLen := winNotifyHeaderSize + nameBytes
		for recLen%4 != 0 {
			recLen++
		}
		rec := make([]byte, recLen)
		if i < len(names)-1 {
			binary.LittleEndian.PutUint32(rec[0:4], uint32(recLen))
		}
		binary.LittleEndian.PutUint32(rec[4:8], 3) // FILE_ACTION_MODIFIED
		binary.LittleEndian.PutUint32(rec[8:12], uint32(nameBytes))
		for j, c := range u16 {
			binary.LittleEndian.PutUint16(rec[winNotifyHeaderSize+2*j:], c)
		}
		out = append(out, rec...)
	}
	return out
}

func TestParseWinNotifyInfo(t *testing.T) {
	if parseWinNotifyInfo(makeWinNotifyRecords("storage.json.lock", ".storage-1.tmp"), "storage.json", "storage.log") {
		t.Fatal("matched unrelated files")
	}
	if !parseWinNotifyInfo(makeWinNotifyRecords("storage.json.lock", "STORAGE.LOG"), "storage.json", "storage.log") {
		t.Fatal("failed case-insensitive match for STORAGE.LOG")
	}
	if parseWinNotifyInfo([]byte{1, 2, 3}, "storage.json") {
		t.Fatal("matched truncated record")
	}
}

func waitNotify(t *testing.T, ch <-chan struct{}, desc string) {
	t.Helper()
	select {
	case <-ch:
	case <-time.After(5 * time.Second):
		t.Fatalf("timed out waiting for watch event: %s", desc)
	}
}

func drainNotify(ch <-chan struct{}) {
	for {
		select {
		case <-ch:
		default:
			return
		}
	}
}

func TestWatchFilesDetectsCreateAppendReplaceAndMissingDir(t *testing.T) {
	if runtime.GOOS == "js" || runtime.GOOS == "wasip1" {
		t.Skip("OS file watching is unavailable on wasm")
	}

	dir := filepath.Join(t.TempDir(), "nested", "app")
	events := make(chan struct{}, 16)
	stop, err := WatchFiles(dir, []string{"storage.json", "storage.log"}, func() {
		select {
		case events <- struct{}{}:
		default:
		}
	})
	if err != nil {
		t.Fatalf("WatchFiles: %v", err)
	}
	defer stop()

	// Create the missing directory hierarchy and write storage.json via atomic replace.
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	tmp := filepath.Join(dir, ".storage-1.tmp")
	if err := os.WriteFile(tmp, []byte(`{"a":"1"}`), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := ReplaceFile(tmp, filepath.Join(dir, "storage.json")); err != nil {
		t.Fatal(err)
	}
	waitNotify(t, events, "initial storage.json")

	// Create storage.log, then append to it in place (tests kqueue file-vnode tracking too).
	drainNotify(events)
	logPath := filepath.Join(dir, "storage.log")
	if err := os.WriteFile(logPath, []byte(`["set","b","2"]`+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	waitNotify(t, events, "create storage.log")

	drainNotify(events)
	f, err := os.OpenFile(logPath, os.O_WRONLY|os.O_APPEND, 0o600)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := f.WriteString(`["set","c","3"]` + "\n"); err != nil {
		f.Close()
		t.Fatal(err)
	}
	if err := f.Close(); err != nil {
		t.Fatal(err)
	}
	waitNotify(t, events, "append storage.log")

	// Stop must be idempotent and finish promptly.
	stop()
	stop()
}

func TestWatchFilesPollDetectsCreateAppendReplaceAndStopsCleanly(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "poll-app")
	events := make(chan struct{}, 16)
	stop := watchFilesPoll(dir, []string{"storage.json", "storage.log"}, func() {
		select {
		case events <- struct{}{}:
		default:
		}
	})
	defer stop()

	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "storage.json"), []byte(`{"a":"1"}`), 0o600); err != nil {
		t.Fatal(err)
	}
	waitNotify(t, events, "poll initial storage.json")

	drainNotify(events)
	logPath := filepath.Join(dir, "storage.log")
	if err := os.WriteFile(logPath, []byte(`["set","b","2"]`+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	waitNotify(t, events, "poll create storage.log")

	drainNotify(events)
	f, err := os.OpenFile(logPath, os.O_WRONLY|os.O_APPEND, 0o600)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := f.WriteString(`["set","c","3"]` + "\n"); err != nil {
		f.Close()
		t.Fatal(err)
	}
	if err := f.Close(); err != nil {
		t.Fatal(err)
	}
	waitNotify(t, events, "poll append storage.log")

	stop()
	stop()
}
