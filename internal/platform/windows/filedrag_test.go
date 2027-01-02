//go:build windows

package windows

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"testing"
	"time"
	"unsafe"

	"github.com/nsgo-dev/nsgo/internal/driver"
)

// The DROPEFFECT a destination took, or the shell's Performed DropEffect after an optimized move, maps to the view's DragOperation.
func TestDropOperationMapsTheDragsEnd(t *testing.T) {
	for effect, want := range map[uint32]int{
		dropEffectNone:                  driver.DragOperationNone,
		dropEffectCopy:                  driver.DragOperationCopy,
		dropEffectMove:                  driver.DragOperationMove,
		dropEffectLink:                  driver.DragOperationLink,
		dropEffectCopy | dropEffectMove: driver.DragOperationMove,
		dropEffectCopy | dropEffectLink: driver.DragOperationCopy,
	} {
		if got := dropOperation(effect); got != want {
			t.Errorf("dropOperation(%b) = %d, want %d", effect, got, want)
		}
	}
}

// The dragged files lie under the first, whose center the pointer holds, and a file without a picture leaves no gap of its own.
func TestStackDragPictures(t *testing.T) {
	plain := func(width, height int, b, a byte) dragPicture {
		p := dragPicture{width: width, height: height}
		for range width * height {
			p.pix = append(p.pix, b, 0, 0, a)
		}
		return p
	}
	img := stackDragPictures([]dragPicture{plain(4, 2, 100, 128), {}, plain(4, 4, 200, 255)}, 1)
	if img == nil || img.width != 6 || img.height != 6 || img.hotX != 2 || img.hotY != 1 {
		t.Fatalf("stacked to %+v", img)
	}
	at := func(x, y int) [2]byte { i := (y*img.width + x) * 4; return [2]byte{img.pix[i], img.pix[i+3]} }
	for _, tc := range []struct {
		x, y int
		want [2]byte
	}{{0, 0, [2]byte{100, 128}}, {5, 5, [2]byte{200, 255}}, {5, 0, [2]byte{}}, {0, 5, [2]byte{}}} {
		if got := at(tc.x, tc.y); got != tc.want {
			t.Errorf("at %d,%d: %v, want %v", tc.x, tc.y, got, tc.want)
		}
	}
	// A translucent top lets what is under it through.
	img = stackDragPictures([]dragPicture{plain(2, 2, 100, 128), plain(2, 2, 200, 255)}, 0)
	if got := at(0, 0); got != [2]byte{200, 255} {
		t.Errorf("translucent over opaque: %v", got)
	}
	if stackDragPictures([]dragPicture{{}, plain(2, 2, 1, 255)}, 1) != nil || stackDragPictures(nil, 1) != nil {
		t.Error("a drag without its first file's picture has one")
	}
}

func TestFileGroupDescriptorWRoundTrip(t *testing.T) {
	if got := unsafe.Sizeof(fileDescriptorW{}); got != 592 {
		t.Fatalf("sizeof(fileDescriptorW) = %d, want 592", got)
	}
	dir := t.TempDir()
	existing := filepath.Join(dir, "there.txt")
	if err := os.WriteFile(existing, []byte("hello"), 0o600); err != nil {
		t.Fatal(err)
	}
	missing := filepath.Join(dir, "日本語 notes.pdf")
	raw := buildFileGroupDescriptorW([]string{existing, missing})
	descs := parseFileGroupDescriptorW(raw)
	if len(descs) != 2 {
		t.Fatalf("parsed %d descriptors, want 2", len(descs))
	}
	if descs[0].name != "there.txt" || descs[0].isDir {
		t.Errorf("desc 0 = %+v", descs[0])
	}
	if descs[1].name != "日本語 notes.pdf" || descs[1].isDir {
		t.Errorf("desc 1 = %+v", descs[1])
	}
	for _, bad := range []string{"", ".", "..", "../escape.txt", `C:\abs.txt`, `/abs.txt`, `sub\..\escape.txt`} {
		if got, ok := sanitizeVirtualFilePath(dir, bad); ok {
			t.Errorf("sanitizeVirtualFilePath(%q) = %q, want rejected", bad, got)
		}
	}
	if got, ok := sanitizeVirtualFilePath(dir, `sub\report.txt`); !ok || !strings.HasPrefix(got, dir) {
		t.Errorf("sanitizeVirtualFilePath(sub\\report.txt) = %q, %v", got, ok)
	}
}

func TestPromisedFileDataObjectAsyncLifecycle(t *testing.T) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	dir := t.TempDir()
	note := filepath.Join(dir, "note.txt")
	failFile := filepath.Join(dir, "gone.pdf")
	cancelFile := filepath.Join(dir, "slow.bin")

	var mu sync.Mutex
	var asked []string
	blockStarted := make(chan struct{})
	blockCancelled := make(chan struct{})
	load := func(ctx context.Context, path string) error {
		mu.Lock()
		asked = append(asked, filepath.Base(path))
		mu.Unlock()
		switch filepath.Base(path) {
		case "gone.pdf":
			return errors.New("offline")
		case "slow.bin":
			close(blockStarted)
			<-ctx.Done()
			close(blockCancelled)
			return ctx.Err()
		default:
			return os.WriteFile(path, []byte("on-demand-body"), 0o600)
		}
	}

	ended := make(chan int, 2)
	d := newPromisedFileDataObject([]string{note, failFile, cancelFile}, load, func(op int) { ended <- op })
	defer d.release()

	// QueryInterface for IDataObjectAsyncCapability.
	var asyncPtr unsafe.Pointer
	if hr := promisedFileDataQueryInterface(d, &iidDataObjectAsyncCapability, &asyncPtr); hr != sOK || asyncPtr == nil {
		t.Fatalf("QueryInterface(IDataObjectAsyncCapability) = %#x", hr)
	}
	asyncObj := (*comObject)(asyncPtr)
	defer asyncObj.release()

	var isAsync int32
	if hr := asyncObj.call(asyncCapGetAsyncMode, uintptr(unsafe.Pointer(&isAsync))); hr != sOK || isAsync == 0 {
		t.Fatalf("GetAsyncMode = %#x, %d; want S_OK, 1", hr, isAsync)
	}

	// QueryGetData and GetData(CFSTR_FILEDESCRIPTORW) must not invoke LoadDragFile.
	descFmt := formatEtc{format: d.descFmt, aspect: dvAspectContent, index: -1, tymed: tymedHGlobal}
	if hr := promisedFileDataQueryGetData(d, &descFmt); hr != sOK {
		t.Fatalf("QueryGetData(CFSTR_FILEDESCRIPTORW) = %#x", hr)
	}
	var descMed stgMedium
	if hr := promisedFileDataGetData(d, &descFmt, &descMed); hr != sOK {
		t.Fatalf("GetData(CFSTR_FILEDESCRIPTORW) = %#x", hr)
	}
	releaseStgMedium.Call(uintptr(unsafe.Pointer(&descMed)))

	contFmt := formatEtc{format: d.contentsFmt, aspect: dvAspectContent, index: 0, tymed: oleTymedIStream}
	if hr := promisedFileDataQueryGetData(d, &contFmt); hr != sOK {
		t.Fatalf("QueryGetData(CFSTR_FILECONTENTS) = %#x", hr)
	}
	var contMed stgMedium
	if hr := promisedFileDataGetData(d, &contFmt, &contMed); hr != sOK || contMed.tymed != oleTymedIStream {
		t.Fatalf("GetData(CFSTR_FILECONTENTS, 0) = %#x, tymed=%d", hr, contMed.tymed)
	}

	mu.Lock()
	if len(asked) != 0 {
		t.Fatalf("LoadDragFile called before reading stream: %v", asked)
	}
	mu.Unlock()

	// StartOperation defers onEnd past finishDrag until EndOperation.
	if hr := asyncObj.call(asyncCapStartOperation, 0); hr != sOK {
		t.Fatalf("StartOperation = %#x", hr)
	}
	d.finishDrag(dragdropSDrop, dropEffectCopy)
	select {
	case op := <-ended:
		t.Fatalf("onEnd fired early with %d before EndOperation", op)
	default:
	}

	// Reading stream 0 loads note.txt on demand.
	stm := comObjectFromField(&contMed.handle)
	var st statStg
	if hr := stm.call(12, uintptr(unsafe.Pointer(&st)), statFlagNoName); hr != sOK || st.CbSize != uint64(len("on-demand-body")) {
		t.Fatalf("IStream::Stat = %#x, size=%d", hr, st.CbSize)
	}
	buf := make([]byte, 64)
	var got uint32
	if hr := stm.call(iStreamRead, uintptr(unsafe.Pointer(&buf[0])), uintptr(len(buf)), uintptr(unsafe.Pointer(&got))); hr != sFalse || string(buf[:got]) != "on-demand-body" {
		t.Fatalf("IStream::Read = %#x, %q", hr, string(buf[:got]))
	}
	releaseStgMedium.Call(uintptr(unsafe.Pointer(&contMed)))

	// Stream 1 returns failure HRESULT when LoadDragFile fails.
	failFmt := formatEtc{format: d.contentsFmt, aspect: dvAspectContent, index: 1, tymed: oleTymedIStream}
	var failMed stgMedium
	if hr := promisedFileDataGetData(d, &failFmt, &failMed); hr != sOK {
		t.Fatalf("GetData(CFSTR_FILECONTENTS, 1) = %#x", hr)
	}
	failStm := comObjectFromField(&failMed.handle)
	if hr := failStm.call(iStreamRead, uintptr(unsafe.Pointer(&buf[0])), uintptr(len(buf)), uintptr(unsafe.Pointer(&got))); !failed(hr) {
		t.Fatalf("reading failed file returned %#x, want error", hr)
	}
	releaseStgMedium.Call(uintptr(unsafe.Pointer(&failMed)))

	// Releasing stream 2 while LoadDragFile is blocked cancels ctx.
	slowStm := newPromisedFileStream(d.ctx, cancelFile, load)
	readDone := make(chan uintptr, 1)
	go func() {
		var n uint32
		b := make([]byte, 16)
		readDone <- promisedFileStreamRead(slowStm, unsafe.Pointer(&b[0]), uintptr(len(b)), &n)
	}()
	select {
	case <-blockStarted:
	case <-time.After(5 * time.Second):
		t.Fatal("timed out waiting for slow LoadDragFile to start")
	}
	slowStm.release()
	select {
	case <-blockCancelled:
	case <-time.After(5 * time.Second):
		t.Fatal("releasing IStream did not cancel LoadDragFile context")
	}
	if hr := <-readDone; !failed(hr) {
		t.Fatalf("cancelled stream Read returned %#x, want error", hr)
	}

	// EndOperation delivers the final DragOperation once.
	if hr := asyncObj.call(asyncCapEndOperation, sOK, 0, dropEffectMove); hr != sOK {
		t.Fatalf("EndOperation = %#x", hr)
	}
	select {
	case op := <-ended:
		if op != driver.DragOperationMove {
			t.Fatalf("onEnd op = %d, want DragOperationMove (%d)", op, driver.DragOperationMove)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("onEnd did not fire after EndOperation")
	}
}
