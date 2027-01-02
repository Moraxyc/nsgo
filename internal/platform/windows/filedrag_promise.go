//go:build windows

package windows

import (
	"context"
	"encoding/binary"
	"errors"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"time"
	"unicode/utf16"
	"unsafe"

	"github.com/nsgo-dev/nsgo/internal/driver"
	"github.com/nsgo-dev/nsgo/internal/logging"
)

// On-demand file drags on Windows: when a view sets Desktop.LoadDragFile,
// dragFilesOut hands SHDoDragDrop a promisedFileDataObject implementing
// IDataObject and IDataObjectAsyncCapability. It offers CFSTR_FILEDESCRIPTORW
// (names only, without touching disk) and CFSTR_FILECONTENTS (an IStream whose
// COM stub lives in the process MTA so Explorer's reads never block the UI
// thread). On the first Read/Stat/Seek, the stream runs LoadDragFile on a
// goroutine of its own; releasing the stream or failing EndOperation cancels
// its context. Incoming drops of virtual files onto an OnFileDrop view use the
// same formats and async capability so drops back into the app stay non-blocking.

var (
	coMarshalInterThreadInterfaceInStream = ole32.NewProc("CoMarshalInterThreadInterfaceInStream")
	coGetInterfaceAndReleaseStream        = ole32.NewProc("CoGetInterfaceAndReleaseStream")

	iidDataObjectAsyncCapability = parseGUID("3d8b0590-f691-11d2-8ea9-006097df5bd4")
	iidSequentialStream          = parseGUID("0c733a30-2a1c-11ce-ade5-00aa0044773d")
	iidIStream                   = parseGUID("0000000c-0000-0000-c000-000000000046")
)

const (
	oleDvELindex           = 0x80040068
	stgEAccessDenied       = 0x80030005
	stgEInvalidFunction    = 0x80030001
	stgtyStream            = 2
	statFlagNoName         = 1
	streamSeekSet          = 0
	streamSeekCur          = 1
	streamSeekEnd          = 2
	fdAttributes           = 0x00000004
	fdFileSize             = 0x00000040
	fdProgressUI           = 0x00004000
	fdUnicode              = 0x80000000
	fileAttributeDirectory = 0x00000010
	fileAttributeNormal    = 0x00000080
	maxPathUTF16           = 260

	// IDataObjectAsyncCapability vtable indices.
	asyncCapSetAsyncMode   = 3
	asyncCapGetAsyncMode   = 4
	asyncCapStartOperation = 5
	asyncCapInOperation    = 6
	asyncCapEndOperation   = 7

	// IStream vtable indices.
	iStreamRead  = 3
	iStreamWrite = 4
)

var (
	cachedFileDescriptorWFormat     atomic.Uint32
	cachedFileContentsFormat        atomic.Uint32
	cachedPerformedEffectFormat     atomic.Uint32
	cachedLogicalPerformedEffectFmt atomic.Uint32
)

func cachedClipboardFormat(slot *atomic.Uint32, name string) uint16 {
	if id := slot.Load(); id != 0 {
		return uint16(id)
	}
	id, err := clipboardFormatID(name)
	if err != nil || id == 0 {
		return 0
	}
	slot.Store(uint32(id))
	return uint16(id)
}

func fileDescriptorWFormat() uint16 {
	return cachedClipboardFormat(&cachedFileDescriptorWFormat, "FileGroupDescriptorW")
}

func fileContentsFormat() uint16 {
	return cachedClipboardFormat(&cachedFileContentsFormat, "FileContents")
}

func performedDropEffectFormat() uint16 {
	return cachedClipboardFormat(&cachedPerformedEffectFormat, "Performed DropEffect")
}

func logicalPerformedDropEffectFormat() uint16 {
	return cachedClipboardFormat(&cachedLogicalPerformedEffectFmt, "Logical Performed DropEffect")
}

// fileTimeWin matches Win32 FILETIME.
type fileTimeWin struct {
	LowDateTime  uint32
	HighDateTime uint32
}

// fileDescriptorW matches Win32 FILEDESCRIPTORW (592 bytes on 32-bit and 64-bit).
type fileDescriptorW struct {
	Flags          uint32
	CLSID          guid
	SizeL          size32
	PointL         point
	FileAttributes uint32
	CreationTime   fileTimeWin
	LastAccessTime fileTimeWin
	LastWriteTime  fileTimeWin
	FileSizeHigh   uint32
	FileSizeLow    uint32
	FileName       [maxPathUTF16]uint16
}

// statStg matches Win32 STATSTG (72 bytes on 386, 80 bytes on 64-bit).
type statStg struct {
	PwcsName          uintptr
	Type              uint32
	CbSize            uint64
	MTime             fileTimeWin
	CTime             fileTimeWin
	ATime             fileTimeWin
	GrfMode           uint32
	GrfLocksSupported uint32
	CLSID             guid
	GrfStateBits      uint32
	Reserved          uint32
}

func timeToFileTimeWin(t time.Time) fileTimeWin {
	if t.IsZero() {
		return fileTimeWin{}
	}
	ft := syscall.NsecToFiletime(t.UnixNano())
	return fileTimeWin{LowDateTime: ft.LowDateTime, HighDateTime: ft.HighDateTime}
}

// buildFileGroupDescriptorW encodes paths into a FILEGROUPDESCRIPTORW buffer
// without requiring the files to exist on disk.
func buildFileGroupDescriptorW(paths []string) []byte {
	const descSize = int(unsafe.Sizeof(fileDescriptorW{}))
	out := make([]byte, 4+len(paths)*descSize)
	binary.LittleEndian.PutUint32(out[0:4], uint32(len(paths)))
	for i, path := range paths {
		var d fileDescriptorW
		d.Flags = fdAttributes | fdProgressUI | fdUnicode
		d.FileAttributes = fileAttributeNormal
		if info, err := os.Stat(path); err == nil {
			if info.IsDir() {
				d.FileAttributes = fileAttributeDirectory
			} else {
				sz := uint64(max(0, info.Size()))
				d.Flags |= fdFileSize
				d.FileSizeHigh = uint32(sz >> 32)
				d.FileSizeLow = uint32(sz)
			}
		}
		name := filepath.Base(path)
		u16 := utf16.Encode([]rune(name))
		if len(u16) >= maxPathUTF16 {
			u16 = u16[:maxPathUTF16-1]
		}
		copy(d.FileName[:], u16)
		raw := unsafe.Slice((*byte)(unsafe.Pointer(&d)), descSize)
		copy(out[4+i*descSize:], raw)
	}
	return out
}

type virtualFileDesc struct {
	name  string
	isDir bool
}

// parseFileGroupDescriptorW decodes a FILEGROUPDESCRIPTORW buffer.
func parseFileGroupDescriptorW(raw []byte) []virtualFileDesc {
	const descSize = int(unsafe.Sizeof(fileDescriptorW{}))
	if len(raw) < 4 {
		return nil
	}
	count := int(binary.LittleEndian.Uint32(raw[0:4]))
	if count <= 0 || len(raw) < 4+count*descSize {
		return nil
	}
	out := make([]virtualFileDesc, 0, count)
	for i := range count {
		var d fileDescriptorW
		dst := unsafe.Slice((*byte)(unsafe.Pointer(&d)), descSize)
		copy(dst, raw[4+i*descSize:4+(i+1)*descSize])
		end := 0
		for end < len(d.FileName) && d.FileName[end] != 0 {
			end++
		}
		name := string(utf16.Decode(d.FileName[:end]))
		isDir := d.Flags&fdAttributes != 0 && d.FileAttributes&fileAttributeDirectory != 0
		out = append(out, virtualFileDesc{name: name, isDir: isDir})
	}
	return out
}

// sanitizeVirtualFilePath turns a descriptor's file name into a path strictly
// inside destDir, rejecting empty names and path traversal.
func sanitizeVirtualFilePath(destDir, rawName string) (string, bool) {
	rawName = strings.ReplaceAll(rawName, "\\", "/")
	rawName = strings.TrimSpace(rawName)
	if rawName == "" || strings.HasPrefix(rawName, "/") {
		return "", false
	}
	parts := strings.Split(rawName, "/")
	cleanParts := make([]string, 0, len(parts))
	for _, p := range parts {
		if p == "" || p == "." {
			continue
		}
		if p == ".." || strings.ContainsRune(p, ':') {
			return "", false
		}
		cleanParts = append(cleanParts, p)
	}
	if len(cleanParts) == 0 {
		return "", false
	}
	target := filepath.Join(append([]string{destDir}, cleanParts...)...)
	rel, err := filepath.Rel(destDir, target)
	if err != nil || rel == "." || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
		return "", false
	}
	return target, true
}

// --- Process MTA worker for non-blocking IStream stubs ---

var (
	comTAOnce sync.Once
	comTAJobs chan func()
	comTAOK   bool
)

// runInCOMTA runs fn on a dedicated OS thread that has successfully joined the
// process COM MTA (COINIT_MULTITHREADED). If Go schedules the startup goroutine
// onto a reused OS thread that was already initialized as an STA
// (RPC_E_CHANGED_MODE), it holds that thread locked while spawning another
// goroutine so Go picks or creates a clean OS thread; marshaling into an STA
// thread that pumps no Win32 message loop would deadlock cross-apartment calls.
func runInCOMTA(fn func()) bool {
	comTAOnce.Do(func() {
		jobs := make(chan func())
		ready := make(chan struct{})
		var try func(depth int)
		try = func(depth int) {
			runtime.LockOSThread()
			hr, _, _ := coInitializeEx.Call(0, coinitMultithreaded)
			if !failed(hr) {
				comTAJobs = jobs
				comTAOK = true
				close(ready)
				for job := range jobs {
					job()
				}
				return
			}
			if uint32(hr) == rpcEChangedMode && depth < 16 {
				go try(depth + 1)
				<-ready
				runtime.UnlockOSThread()
				return
			}
			close(ready)
			runtime.UnlockOSThread()
		}
		go try(0)
		<-ready
	})
	if !comTAOK {
		return false
	}
	done := make(chan struct{})
	comTAJobs <- func() {
		defer close(done)
		fn()
	}
	<-done
	return true
}

// --- promisedFileDataObject (IDataObject + IDataObjectAsyncCapability) ---

type promisedFileAsync struct {
	vtbl *[8]uintptr
	data *promisedFileDataObject
}

type promisedFileDataObject struct {
	vtbl        *[12]uintptr
	async       promisedFileAsync
	refs        atomic.Int32
	mu          sync.Mutex
	paths       []string
	load        func(context.Context, string) error
	descFmt     uint16
	contentsFmt uint16
	extras      []valueDataEntry

	asyncMode   bool
	inOperation bool
	ctx         context.Context
	cancel      context.CancelFunc

	dragDone   bool
	dragHR     uintptr
	dragEffect uint32
	endCalled  bool
	endHR      uintptr
	endEffect  uint32
	onEnd      func(op int)
	ended      bool
}

var (
	promisedFileDataObjectsMu  sync.Mutex
	promisedFileDataObjects    = map[*promisedFileDataObject]struct{}{}
	promisedFileDataObjectOnce sync.Once
	promisedFileDataObjectVtbl [12]uintptr
	promisedFileAsyncOnce      sync.Once
	promisedFileAsyncVtbl      [8]uintptr
)

func getPromisedFileDataObjectVtbl() *[12]uintptr {
	promisedFileDataObjectOnce.Do(func() {
		promisedFileDataObjectVtbl = [12]uintptr{
			syscall.NewCallback(promisedFileDataQueryInterface),
			syscall.NewCallback(promisedFileDataAddRef),
			syscall.NewCallback(promisedFileDataRelease),
			syscall.NewCallback(promisedFileDataGetData),
			syscall.NewCallback(promisedFileDataGetDataHere),
			syscall.NewCallback(promisedFileDataQueryGetData),
			syscall.NewCallback(promisedFileDataGetCanonicalFormatEtc),
			syscall.NewCallback(promisedFileDataSetData),
			syscall.NewCallback(promisedFileDataEnumFormatEtc),
			syscall.NewCallback(promisedFileDataDAdvise),
			syscall.NewCallback(promisedFileDataDUnadvise),
			syscall.NewCallback(promisedFileDataEnumDAdvise),
		}
	})
	return &promisedFileDataObjectVtbl
}

func getPromisedFileAsyncVtbl() *[8]uintptr {
	promisedFileAsyncOnce.Do(func() {
		promisedFileAsyncVtbl = [8]uintptr{
			syscall.NewCallback(promisedFileAsyncQueryInterface),
			syscall.NewCallback(promisedFileAsyncAddRef),
			syscall.NewCallback(promisedFileAsyncRelease),
			syscall.NewCallback(promisedFileAsyncSetAsyncMode),
			syscall.NewCallback(promisedFileAsyncGetAsyncMode),
			syscall.NewCallback(promisedFileAsyncStartOperation),
			syscall.NewCallback(promisedFileAsyncInOperation),
			syscall.NewCallback(promisedFileAsyncEndOperation),
		}
	})
	return &promisedFileAsyncVtbl
}

func newPromisedFileDataObject(paths []string, load func(context.Context, string) error, onEnd func(int)) *promisedFileDataObject {
	ctx, cancel := context.WithCancel(context.Background())
	cp := make([]string, len(paths))
	copy(cp, paths)
	d := &promisedFileDataObject{
		vtbl:        getPromisedFileDataObjectVtbl(),
		paths:       cp,
		load:        load,
		descFmt:     fileDescriptorWFormat(),
		contentsFmt: fileContentsFormat(),
		asyncMode:   true,
		ctx:         ctx,
		cancel:      cancel,
		onEnd:       onEnd,
	}
	d.async = promisedFileAsync{vtbl: getPromisedFileAsyncVtbl(), data: d}
	d.refs.Store(1)
	promisedFileDataObjectsMu.Lock()
	promisedFileDataObjects[d] = struct{}{}
	promisedFileDataObjectsMu.Unlock()
	return d
}

func (d *promisedFileDataObject) ptr() uintptr { return uintptr(unsafe.Pointer(d)) }
func (d *promisedFileDataObject) release()     { promisedFileDataRelease(d) }

func (d *promisedFileDataObject) performedEffectLocked() uint32 {
	for _, fmtID := range []uint16{logicalPerformedDropEffectFormat(), performedDropEffectFormat()} {
		if fmtID == 0 {
			continue
		}
		for i := range d.extras {
			e := &d.extras[i]
			if e.format.format != fmtID || e.medium.tymed != tymedHGlobal || e.medium.handle == 0 {
				continue
			}
			p, _, _ := globalLock.Call(e.medium.handle)
			if p == 0 {
				continue
			}
			var eff uint32
			rtlMoveMemory.Call(uintptr(unsafe.Pointer(&eff)), p, unsafe.Sizeof(eff))
			globalUnlock.Call(e.medium.handle)
			if eff != dropEffectNone {
				return eff
			}
		}
	}
	return dropEffectNone
}

func (d *promisedFileDataObject) takeEndCallbackLocked(op int) (func(int), int) {
	if d.ended {
		return nil, driver.DragOperationNone
	}
	d.ended = true
	cb := d.onEnd
	d.onEnd = nil
	return cb, op
}

// finishDrag records the outcome of SHDoDragDrop. If the drop target did not
// start an async operation (or already called EndOperation), onEnd runs now;
// otherwise onEnd waits for IDataObjectAsyncCapability::EndOperation.
func (d *promisedFileDataObject) finishDrag(hr uintptr, effect uint32) {
	d.mu.Lock()
	d.dragDone = true
	d.dragHR = hr
	d.dragEffect = effect
	var cb func(int)
	op := driver.DragOperationNone
	switch {
	case d.endCalled:
		if !failed(d.endHR) {
			eff := d.endEffect
			if eff == dropEffectNone {
				eff = d.performedEffectLocked()
			}
			op = dropOperation(eff)
		}
		cb, op = d.takeEndCallbackLocked(op)
	case !d.inOperation:
		if hr == dragdropSDrop {
			eff := effect
			if eff == dropEffectNone {
				eff = d.performedEffectLocked()
			}
			op = dropOperation(eff)
		}
		cb, op = d.takeEndCallbackLocked(op)
	}
	d.mu.Unlock()
	if cb != nil {
		cb(op)
	}
}

func promisedFileDataQueryInterface(d *promisedFileDataObject, iid *guid, out *unsafe.Pointer) uintptr {
	if out == nil {
		return ePointer
	}
	if iid == nil {
		*out = nil
		return ePointer
	}
	switch *iid {
	case iidUnknown, iidDataObject:
		*out = unsafe.Pointer(d)
		promisedFileDataAddRef(d)
		return sOK
	case iidDataObjectAsyncCapability:
		*out = unsafe.Pointer(&d.async)
		promisedFileDataAddRef(d)
		return sOK
	}
	*out = nil
	return eNoInterface
}

func promisedFileDataAddRef(d *promisedFileDataObject) uintptr {
	promisedFileDataObjectsMu.Lock()
	n := d.refs.Add(1)
	if n == 1 {
		promisedFileDataObjects[d] = struct{}{}
	}
	promisedFileDataObjectsMu.Unlock()
	return uintptr(n)
}

func promisedFileDataRelease(d *promisedFileDataObject) uintptr {
	promisedFileDataObjectsMu.Lock()
	n := d.refs.Add(-1)
	if n <= 0 {
		delete(promisedFileDataObjects, d)
	}
	promisedFileDataObjectsMu.Unlock()
	if n <= 0 {
		d.cancel()
		d.mu.Lock()
		extras := d.extras
		d.extras = nil
		var cb func(int)
		op := driver.DragOperationNone
		if d.dragDone && !d.ended {
			if d.dragHR == dragdropSDrop {
				eff := d.dragEffect
				if eff == dropEffectNone {
					eff = d.performedEffectLocked()
				}
				op = dropOperation(eff)
			}
			cb, op = d.takeEndCallbackLocked(op)
		}
		d.mu.Unlock()
		for i := range extras {
			releaseStgMedium.Call(uintptr(unsafe.Pointer(&extras[i].medium)))
		}
		if cb != nil {
			cb(op)
		}
	}
	return uintptr(n)
}

func matchesFileContentsFormat(f *formatEtc, fmtID uint16, count int) bool {
	if f == nil || fmtID == 0 || f.format != fmtID || count <= 0 {
		return false
	}
	if f.aspect != 0 && f.aspect&dvAspectContent == 0 {
		return false
	}
	if f.index != -1 && (f.index < 0 || int(f.index) >= count) {
		return false
	}
	return f.tymed == 0 || f.tymed&(oleTymedIStream|tymedHGlobal) != 0
}

func promisedFileDataQueryGetData(d *promisedFileDataObject, f *formatEtc) uintptr {
	if d == nil || f == nil {
		return oleEInvalidArg
	}
	if matchesHGlobalFormat(f, d.descFmt) && len(d.paths) > 0 {
		return sOK
	}
	if matchesFileContentsFormat(f, d.contentsFmt, len(d.paths)) {
		return sOK
	}
	d.mu.Lock()
	defer d.mu.Unlock()
	for i := range d.extras {
		if matchesStoredEntry(f, &d.extras[i]) {
			return sOK
		}
	}
	return oleDvEFormatEtc
}

func promisedFileDataGetData(d *promisedFileDataObject, f *formatEtc, m *stgMedium) uintptr {
	if d == nil || f == nil || m == nil {
		return oleEInvalidArg
	}
	*m = stgMedium{}
	if matchesHGlobalFormat(f, d.descFmt) && len(d.paths) > 0 {
		raw := buildFileGroupDescriptorW(d.paths)
		h := allocHGlobalBytes(raw)
		if h == 0 {
			return eOutOfMemory
		}
		*m = stgMedium{tymed: tymedHGlobal, handle: h}
		return sOK
	}
	if d.contentsFmt != 0 && f.format == d.contentsFmt {
		if f.aspect != 0 && f.aspect&dvAspectContent == 0 {
			return oleDvEFormatEtc
		}
		idx := int(f.index)
		if idx == -1 && len(d.paths) == 1 {
			idx = 0
		}
		if idx < 0 || idx >= len(d.paths) {
			return oleDvELindex
		}
		if f.tymed == 0 || f.tymed&oleTymedIStream != 0 {
			stm, hr := marshalPromisedFileStream(d.ctx, d.paths[idx], d.load)
			if hr != sOK {
				return hr
			}
			*m = stgMedium{tymed: oleTymedIStream, handle: stm}
			return sOK
		}
		if f.tymed&tymedHGlobal != 0 {
			data, err := readPromisedFileBytes(d.ctx, d.paths[idx], d.load)
			if err != nil {
				return streamErrHR(err)
			}
			h := allocHGlobalBytes(data)
			if h == 0 {
				return eOutOfMemory
			}
			*m = stgMedium{tymed: tymedHGlobal, handle: h}
			return sOK
		}
		return oleDvETymed
	}
	d.mu.Lock()
	defer d.mu.Unlock()
	for i := range d.extras {
		if matchesStoredEntry(f, &d.extras[i]) {
			cloned, hr := cloneStgMedium(&d.extras[i].medium, f.format)
			if hr != sOK {
				return hr
			}
			*m = cloned
			return sOK
		}
	}
	return oleDvEFormatEtc
}

func promisedFileDataGetDataHere(_ *promisedFileDataObject, _ *formatEtc, _ *stgMedium) uintptr {
	return eNotImpl
}

func promisedFileDataGetCanonicalFormatEtc(_ *promisedFileDataObject, in, out *formatEtc) uintptr {
	if out != nil {
		if in != nil {
			*out = *in
		} else {
			*out = formatEtc{}
		}
		out.device = 0
	}
	return oleDataSSameFormatEtc
}

func promisedFileDataSetData(d *promisedFileDataObject, f *formatEtc, m *stgMedium, fRelease uintptr) uintptr {
	if d == nil || f == nil || m == nil {
		return oleEInvalidArg
	}
	storedFmt := *f
	storedFmt.device = 0
	if storedFmt.aspect == 0 {
		storedFmt.aspect = dvAspectContent
	}
	var owned stgMedium
	if uint32(fRelease) != 0 {
		owned = *m
	} else {
		var hr uintptr
		owned, hr = cloneStgMedium(m, storedFmt.format)
		if hr != sOK {
			return hr
		}
	}
	d.mu.Lock()
	var prev *stgMedium
	for i := range d.extras {
		e := &d.extras[i]
		if e.format.format == storedFmt.format && e.format.aspect == storedFmt.aspect && e.format.index == storedFmt.index {
			old := e.medium
			prev = &old
			e.format = storedFmt
			e.medium = owned
			break
		}
	}
	if prev == nil {
		d.extras = append(d.extras, valueDataEntry{format: storedFmt, medium: owned})
	}
	d.mu.Unlock()
	if prev != nil {
		releaseStgMedium.Call(uintptr(unsafe.Pointer(prev)))
	}
	return sOK
}

func promisedFileDataEnumFormatEtc(d *promisedFileDataObject, dir uintptr, out *unsafe.Pointer) uintptr {
	if out == nil {
		return ePointer
	}
	*out = nil
	if d == nil || uint32(dir) != oleDataDirGet {
		return eNotImpl
	}
	var formats []formatEtc
	if d.descFmt != 0 && len(d.paths) > 0 {
		formats = append(formats, formatEtc{format: d.descFmt, aspect: dvAspectContent, index: -1, tymed: tymedHGlobal})
	}
	if d.contentsFmt != 0 && len(d.paths) > 0 {
		formats = append(formats, formatEtc{format: d.contentsFmt, aspect: dvAspectContent, index: -1, tymed: oleTymedIStream | tymedHGlobal})
	}
	d.mu.Lock()
	for i := range d.extras {
		formats = append(formats, d.extras[i].format)
	}
	d.mu.Unlock()
	enum := newFormatEnum(formats)
	*out = unsafe.Pointer(enum)
	return sOK
}

func promisedFileDataDAdvise(_ *promisedFileDataObject, _ *formatEtc, _, _ uintptr, _ *uint32) uintptr {
	return oleEAdviseNotSupported
}

func promisedFileDataDUnadvise(_ *promisedFileDataObject, _ uintptr) uintptr {
	return oleEAdviseNotSupported
}

func promisedFileDataEnumDAdvise(_ *promisedFileDataObject, out *unsafe.Pointer) uintptr {
	if out != nil {
		*out = nil
	}
	return oleEAdviseNotSupported
}

// --- IDataObjectAsyncCapability callbacks ---

func promisedFileAsyncQueryInterface(a *promisedFileAsync, iid *guid, out *unsafe.Pointer) uintptr {
	if a == nil || a.data == nil {
		if out != nil {
			*out = nil
		}
		return ePointer
	}
	return promisedFileDataQueryInterface(a.data, iid, out)
}

func promisedFileAsyncAddRef(a *promisedFileAsync) uintptr {
	if a == nil || a.data == nil {
		return 0
	}
	return promisedFileDataAddRef(a.data)
}

func promisedFileAsyncRelease(a *promisedFileAsync) uintptr {
	if a == nil || a.data == nil {
		return 0
	}
	return promisedFileDataRelease(a.data)
}

func promisedFileAsyncSetAsyncMode(a *promisedFileAsync, doAsync uintptr) uintptr {
	if a == nil || a.data == nil {
		return oleEInvalidArg
	}
	d := a.data
	d.mu.Lock()
	d.asyncMode = uint32(doAsync) != 0
	d.mu.Unlock()
	return sOK
}

func promisedFileAsyncGetAsyncMode(a *promisedFileAsync, isAsync *int32) uintptr {
	if isAsync == nil {
		return ePointer
	}
	if a == nil || a.data == nil {
		*isAsync = 0
		return oleEInvalidArg
	}
	d := a.data
	d.mu.Lock()
	mode := d.asyncMode
	d.mu.Unlock()
	if mode {
		*isAsync = 1
	} else {
		*isAsync = 0
	}
	return sOK
}

func promisedFileAsyncStartOperation(a *promisedFileAsync, _ uintptr) uintptr {
	if a == nil || a.data == nil {
		return oleEInvalidArg
	}
	d := a.data
	d.mu.Lock()
	d.inOperation = true
	d.mu.Unlock()
	return sOK
}

func promisedFileAsyncInOperation(a *promisedFileAsync, inOp *int32) uintptr {
	if inOp == nil {
		return ePointer
	}
	if a == nil || a.data == nil {
		*inOp = 0
		return oleEInvalidArg
	}
	d := a.data
	d.mu.Lock()
	active := d.inOperation
	d.mu.Unlock()
	if active {
		*inOp = 1
	} else {
		*inOp = 0
	}
	return sOK
}

func promisedFileAsyncEndOperation(a *promisedFileAsync, hr uintptr, _ uintptr, dwEffects uintptr) uintptr {
	if a == nil || a.data == nil {
		return oleEInvalidArg
	}
	d := a.data
	if failed(hr) {
		d.cancel()
	}
	d.mu.Lock()
	d.inOperation = false
	d.endCalled = true
	d.endHR = hr
	d.endEffect = uint32(dwEffects)
	var cb func(int)
	op := driver.DragOperationNone
	if d.dragDone {
		if !failed(hr) {
			eff := uint32(dwEffects)
			if eff == dropEffectNone {
				eff = d.performedEffectLocked()
			}
			op = dropOperation(eff)
		}
		cb, op = d.takeEndCallbackLocked(op)
	}
	d.mu.Unlock()
	if cb != nil {
		cb(op)
	}
	return sOK
}

// --- Lazy IStream backed by LoadDragFile ---

type promisedFileStream struct {
	vtbl    *[14]uintptr
	refs    atomic.Int32
	mu      sync.Mutex
	ctx     context.Context
	cancel  context.CancelFunc
	path    string
	load    func(context.Context, string) error
	loaded  bool
	loadErr error
	file    *os.File
	size    uint64
	mtime   time.Time
}

var (
	promisedFileStreamsMu sync.Mutex
	promisedFileStreams   = map[*promisedFileStream]struct{}{}
)

func newPromisedFileStream(parent context.Context, path string, load func(context.Context, string) error) *promisedFileStream {
	if parent == nil {
		parent = context.Background()
	}
	ctx, cancel := context.WithCancel(parent)
	s := &promisedFileStream{
		vtbl:   getPromisedFileStreamVtbl(),
		ctx:    ctx,
		cancel: cancel,
		path:   path,
		load:   load,
	}
	s.refs.Store(1)
	promisedFileStreamsMu.Lock()
	promisedFileStreams[s] = struct{}{}
	promisedFileStreamsMu.Unlock()
	return s
}

func (s *promisedFileStream) release() { promisedFileStreamRelease(s) }

// marshalPromisedFileStream creates a promisedFileStream inside the process
// MTA and returns a COM IStream pointer usable on the caller's thread so
// cross-process reads run on COM's MTA RPC threads rather than our UI STA.
func marshalPromisedFileStream(parent context.Context, path string, load func(context.Context, string) error) (uintptr, uintptr) {
	var marshaled uintptr
	var marshalHR uintptr
	if !runInCOMTA(func() {
		stm := newPromisedFileStream(parent, path, load)
		hr, _, _ := coMarshalInterThreadInterfaceInStream.Call(
			uintptr(unsafe.Pointer(&iidIStream)),
			uintptr(unsafe.Pointer(stm)),
			uintptr(unsafe.Pointer(&marshaled)),
		)
		marshalHR = hr
		// COM holds a reference to stm via the MTA stub manager while marshaled is live.
		stm.release()
	}) {
		return uintptr(unsafe.Pointer(newPromisedFileStream(parent, path, load))), sOK
	}
	if failed(marshalHR) || marshaled == 0 {
		// Fallback for callers without COM initialized on this thread (such as unit tests).
		return uintptr(unsafe.Pointer(newPromisedFileStream(parent, path, load))), sOK
	}
	var out uintptr
	hr, _, _ := coGetInterfaceAndReleaseStream.Call(
		marshaled,
		uintptr(unsafe.Pointer(&iidIStream)),
		uintptr(unsafe.Pointer(&out)),
	)
	if failed(hr) || out == 0 {
		return uintptr(unsafe.Pointer(newPromisedFileStream(parent, path, load))), sOK
	}
	return out, sOK
}

func loadDragFileOnGoroutine(ctx context.Context, path string, load func(context.Context, string) error) error {
	done := make(chan error, 1)
	go func() {
		if load != nil {
			if err := load(ctx, path); err != nil {
				done <- err
				return
			}
		}
		if err := ctx.Err(); err != nil {
			done <- err
			return
		}
		_, err := os.Stat(path)
		done <- err
	}()
	select {
	case err := <-done:
		return err
	case <-ctx.Done():
		return ctx.Err()
	}
}

func readPromisedFileBytes(ctx context.Context, path string, load func(context.Context, string) error) ([]byte, error) {
	if err := loadDragFileOnGoroutine(ctx, path, load); err != nil {
		return nil, err
	}
	return os.ReadFile(path)
}

func streamErrHR(err error) uintptr {
	if errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) {
		return eAbort
	}
	return eFail
}

func (s *promisedFileStream) ensureLoadedLocked() error {
	if s.loaded {
		return s.loadErr
	}
	ctx, path, load := s.ctx, s.path, s.load
	s.mu.Unlock()
	err := loadDragFileOnGoroutine(ctx, path, load)
	var f *os.File
	var size uint64
	var mtime time.Time
	if err == nil {
		f, err = os.Open(path)
		if err == nil {
			var info os.FileInfo
			info, err = f.Stat()
			if err != nil {
				_ = f.Close()
				f = nil
			} else if info.IsDir() {
				_ = f.Close()
				f = nil
				err = errors.New("dragged file is a directory")
			} else {
				size = uint64(max(0, info.Size()))
				mtime = info.ModTime()
			}
		}
	}
	s.mu.Lock()
	if s.loaded {
		if f != nil {
			_ = f.Close()
		}
		return s.loadErr
	}
	if s.refs.Load() <= 0 {
		if f != nil {
			_ = f.Close()
		}
		s.loaded = true
		s.loadErr = context.Canceled
		return s.loadErr
	}
	s.loaded = true
	s.loadErr = err
	s.file = f
	s.size = size
	s.mtime = mtime
	return s.loadErr
}

func promisedFileStreamQueryInterface(s *promisedFileStream, iid *guid, out *unsafe.Pointer) uintptr {
	if out == nil {
		return ePointer
	}
	if iid == nil {
		*out = nil
		return ePointer
	}
	if *iid == iidUnknown || *iid == iidSequentialStream || *iid == iidIStream {
		*out = unsafe.Pointer(s)
		promisedFileStreamAddRef(s)
		return sOK
	}
	*out = nil
	return eNoInterface
}

func promisedFileStreamAddRef(s *promisedFileStream) uintptr {
	promisedFileStreamsMu.Lock()
	n := s.refs.Add(1)
	if n == 1 {
		promisedFileStreams[s] = struct{}{}
	}
	promisedFileStreamsMu.Unlock()
	return uintptr(n)
}

func promisedFileStreamRelease(s *promisedFileStream) uintptr {
	promisedFileStreamsMu.Lock()
	n := s.refs.Add(-1)
	if n <= 0 {
		delete(promisedFileStreams, s)
	}
	promisedFileStreamsMu.Unlock()
	if n <= 0 {
		s.cancel()
		s.mu.Lock()
		f := s.file
		s.file = nil
		s.mu.Unlock()
		if f != nil {
			_ = f.Close()
		}
	}
	return uintptr(n)
}

func promisedFileStreamRead(s *promisedFileStream, pv unsafe.Pointer, cbArg uintptr, pcbRead *uint32) uintptr {
	if pcbRead != nil {
		*pcbRead = 0
	}
	if s == nil {
		return oleEInvalidArg
	}
	cb := uint32(cbArg)
	if cb == 0 {
		return sOK
	}
	if pv == nil {
		return ePointer
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := s.ensureLoadedLocked(); err != nil {
		return streamErrHR(err)
	}
	dst := unsafe.Slice((*byte)(pv), cb)
	var total uint32
	for total < cb {
		if s.ctx.Err() != nil {
			return eAbort
		}
		n, err := s.file.Read(dst[total:])
		total += uint32(n)
		if err == io.EOF {
			break
		}
		if err != nil {
			if pcbRead != nil {
				*pcbRead = total
			}
			return eFail
		}
		if n == 0 {
			break
		}
	}
	if pcbRead != nil {
		*pcbRead = total
	}
	if total < cb {
		return sFalse
	}
	return sOK
}

func promisedFileStreamWrite(_ *promisedFileStream, _ unsafe.Pointer, _ uintptr, pcbWritten *uint32) uintptr {
	if pcbWritten != nil {
		*pcbWritten = 0
	}
	return stgEAccessDenied
}

func promisedFileStreamSeekImpl(s *promisedFileStream, move int64, origin uint32, newPos *uint64) uintptr {
	if s == nil {
		return oleEInvalidArg
	}
	var whence int
	switch origin {
	case streamSeekSet:
		whence = io.SeekStart
	case streamSeekCur:
		whence = io.SeekCurrent
	case streamSeekEnd:
		whence = io.SeekEnd
	default:
		return stgEInvalidFunction
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := s.ensureLoadedLocked(); err != nil {
		return streamErrHR(err)
	}
	pos, err := s.file.Seek(move, whence)
	if err != nil {
		return eFail
	}
	if newPos != nil {
		*newPos = uint64(pos)
	}
	return sOK
}

func promisedFileStreamCopyToImpl(s *promisedFileStream, dst *comObject, cb uint64, pcbRead, pcbWritten *uint64) uintptr {
	if pcbRead != nil {
		*pcbRead = 0
	}
	if pcbWritten != nil {
		*pcbWritten = 0
	}
	if s == nil || dst == nil {
		return ePointer
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := s.ensureLoadedLocked(); err != nil {
		return streamErrHR(err)
	}
	buf := make([]byte, 64*1024)
	var totalRead, totalWritten uint64
	for totalRead < cb {
		if s.ctx.Err() != nil {
			return eAbort
		}
		want := min(uint64(len(buf)), cb-totalRead)
		n, rerr := s.file.Read(buf[:want])
		if n > 0 {
			totalRead += uint64(n)
			var written uint32
			hr := dst.call(iStreamWrite, uintptr(unsafe.Pointer(&buf[0])), uintptr(n), uintptr(unsafe.Pointer(&written)))
			totalWritten += uint64(written)
			if failed(hr) {
				if pcbRead != nil {
					*pcbRead = totalRead
				}
				if pcbWritten != nil {
					*pcbWritten = totalWritten
				}
				return hr
			}
		}
		if rerr == io.EOF {
			break
		}
		if rerr != nil {
			if pcbRead != nil {
				*pcbRead = totalRead
			}
			if pcbWritten != nil {
				*pcbWritten = totalWritten
			}
			return eFail
		}
	}
	if pcbRead != nil {
		*pcbRead = totalRead
	}
	if pcbWritten != nil {
		*pcbWritten = totalWritten
	}
	return sOK
}

func promisedFileStreamCommit(_ *promisedFileStream, _ uintptr) uintptr { return sOK }
func promisedFileStreamRevert(_ *promisedFileStream) uintptr            { return eNotImpl }

func promisedFileStreamStat(s *promisedFileStream, out *statStg, flag uintptr) uintptr {
	if out == nil {
		return ePointer
	}
	*out = statStg{}
	if s == nil {
		return oleEInvalidArg
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := s.ensureLoadedLocked(); err != nil {
		return streamErrHR(err)
	}
	out.Type = stgtyStream
	out.CbSize = s.size
	out.MTime = timeToFileTimeWin(s.mtime)
	out.CTime = out.MTime
	out.ATime = out.MTime
	if uint32(flag)&statFlagNoName == 0 {
		u16 := utf16.Encode([]rune(filepath.Base(s.path)))
		u16 = append(u16, 0)
		mem, _, _ := coTaskMemAlloc.Call(uintptr(len(u16) * 2))
		if mem != 0 {
			rtlMoveMemory.Call(mem, uintptr(unsafe.Pointer(&u16[0])), uintptr(len(u16)*2))
			out.PwcsName = mem
		}
	}
	return sOK
}

func promisedFileStreamClone(_ *promisedFileStream, out *unsafe.Pointer) uintptr {
	if out != nil {
		*out = nil
	}
	return eNotImpl
}

// --- Incoming virtual file drops (CFSTR_FILEDESCRIPTORW + CFSTR_FILECONTENTS) ---

func hasFileDescriptorFormat(data *comObject) bool {
	if data == nil {
		return false
	}
	fmtID := fileDescriptorWFormat()
	if fmtID == 0 {
		return false
	}
	f := formatEtc{format: fmtID, aspect: dvAspectContent, index: -1, tymed: tymedHGlobal}
	return data.call(dataQueryGetData, uintptr(unsafe.Pointer(&f))) == sOK
}

func extractVirtualFiles(data *comObject) (destDir string, uris []string) {
	fmtID := fileDescriptorWFormat()
	contentsFmt := fileContentsFormat()
	if fmtID == 0 || contentsFmt == 0 {
		return "", nil
	}
	raw, ok := readDataObjectHGlobal(data, fmtID, 0)
	if !ok {
		return "", nil
	}
	descs := parseFileGroupDescriptorW(raw)
	if len(descs) == 0 {
		return "", nil
	}
	dir, err := os.MkdirTemp("", "nsgo-drop-*")
	if err != nil {
		return "", nil
	}
	for i, desc := range descs {
		target, ok := sanitizeVirtualFilePath(dir, desc.name)
		if !ok {
			continue
		}
		if desc.isDir {
			if err := os.MkdirAll(target, 0o700); err == nil {
				if u := fileURL(target); u != "" {
					uris = append(uris, u)
				}
			}
			continue
		}
		if err := os.MkdirAll(filepath.Dir(target), 0o700); err != nil {
			continue
		}
		if !writeVirtualFileContent(data, contentsFmt, int32(i), target) {
			_ = os.Remove(target)
			continue
		}
		if u := fileURL(target); u != "" {
			uris = append(uris, u)
		}
	}
	if len(uris) == 0 {
		_ = os.RemoveAll(dir)
		return "", nil
	}
	return dir, uris
}

func writeVirtualFileContent(data *comObject, contentsFmt uint16, index int32, target string) bool {
	f := formatEtc{format: contentsFmt, aspect: dvAspectContent, index: index, tymed: oleTymedIStream | tymedHGlobal}
	var m stgMedium
	if data.call(dataGetData, uintptr(unsafe.Pointer(&f)), uintptr(unsafe.Pointer(&m))) != sOK {
		return false
	}
	defer releaseStgMedium.Call(uintptr(unsafe.Pointer(&m)))
	switch m.tymed {
	case oleTymedIStream:
		stm := comObjectFromField(&m.handle)
		if stm == nil {
			return false
		}
		out, err := os.OpenFile(target, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o600)
		if err != nil {
			return false
		}
		buf := make([]byte, 64*1024)
		for {
			var got uint32
			hr := stm.call(iStreamRead, uintptr(unsafe.Pointer(&buf[0])), uintptr(len(buf)), uintptr(unsafe.Pointer(&got)))
			if failed(hr) {
				_ = out.Close()
				return false
			}
			if got > 0 {
				if _, werr := out.Write(buf[:got]); werr != nil {
					_ = out.Close()
					return false
				}
			}
			if hr == sFalse || got == 0 {
				break
			}
		}
		return out.Close() == nil
	case tymedHGlobal:
		if m.handle == 0 {
			return false
		}
		n, _, _ := globalSize.Call(m.handle)
		var content []byte
		if n > 0 {
			p, _, _ := globalLock.Call(m.handle)
			if p == 0 {
				return false
			}
			content = make([]byte, n)
			rtlMoveMemory.Call(uintptr(unsafe.Pointer(&content[0])), p, n)
			globalUnlock.Call(m.handle)
		}
		return os.WriteFile(target, content, 0o600) == nil
	default:
		return false
	}
}

// dropVirtualFiles receives virtual files from data for dest, using
// IDataObjectAsyncCapability when offered so the UI thread is not blocked.
func dropVirtualFiles(w *window, dest *view, data *comObject, effect *uint32) {
	var asyncCap *comObject
	if hr := data.call(0, uintptr(unsafe.Pointer(&iidDataObjectAsyncCapability)), uintptr(unsafe.Pointer(&asyncCap))); !failed(hr) && asyncCap != nil {
		var isAsync int32
		if asyncCap.call(asyncCapGetAsyncMode, uintptr(unsafe.Pointer(&isAsync))) == sOK && isAsync != 0 {
			if asyncCap.call(asyncCapStartOperation, 0) == sOK {
				var dataStream, asyncStream *comObject
				hr1, _, _ := coMarshalInterThreadInterfaceInStream.Call(
					uintptr(unsafe.Pointer(&iidDataObject)),
					data.ptr(),
					uintptr(unsafe.Pointer(&dataStream)),
				)
				hr2, _, _ := coMarshalInterThreadInterfaceInStream.Call(
					uintptr(unsafe.Pointer(&iidDataObjectAsyncCapability)),
					asyncCap.ptr(),
					uintptr(unsafe.Pointer(&asyncStream)),
				)
				asyncCap.release()
				if !failed(hr1) && dataStream != nil && !failed(hr2) && asyncStream != nil {
					if effect != nil {
						*effect = dropEffectCopy
					}
					go func() {
						runtime.LockOSThread()
						defer runtime.UnlockOSThread()
						if hr, _, _ := coInitializeEx.Call(0, coinitMultithreaded); failed(hr) {
							return
						}
						defer coUninitialize.Call()
						var bgData, bgAsync *comObject
						hrD, _, _ := coGetInterfaceAndReleaseStream.Call(dataStream.ptr(), uintptr(unsafe.Pointer(&iidDataObject)), uintptr(unsafe.Pointer(&bgData)))
						hrA, _, _ := coGetInterfaceAndReleaseStream.Call(asyncStream.ptr(), uintptr(unsafe.Pointer(&iidDataObjectAsyncCapability)), uintptr(unsafe.Pointer(&bgAsync)))
						if failed(hrD) || bgData == nil {
							if !failed(hrA) && bgAsync != nil {
								bgAsync.call(asyncCapEndOperation, eFail, 0, dropEffectNone)
								bgAsync.release()
							}
							return
						}
						defer bgData.release()
						_, uris := extractVirtualFiles(bgData)
						if len(uris) > 0 {
							w.post(func() {
								if !dest.deleted && w.engine != nil {
									w.engine.Dispatch(driver.Event{Kind: driver.EventFileDrop, ID: dest.id, URIs: uris})
								}
							})
							if !failed(hrA) && bgAsync != nil {
								bgAsync.call(asyncCapEndOperation, sOK, 0, dropEffectCopy)
								bgAsync.release()
							}
							return
						}
						if !failed(hrA) && bgAsync != nil {
							bgAsync.call(asyncCapEndOperation, eFail, 0, dropEffectNone)
							bgAsync.release()
						}
					}()
					return
				}
				// Marshaling failed: clean up streams and fall through to synchronous read.
				if dataStream != nil {
					dataStream.release()
				}
				if asyncStream != nil {
					asyncStream.release()
				}
				logging.Errorf("nsgo: could not marshal async virtual file drop; reading synchronously")
			} else {
				asyncCap.release()
			}
		} else {
			asyncCap.release()
		}
	}
	_, uris := extractVirtualFiles(data)
	if len(uris) > 0 {
		w.engine.Dispatch(driver.Event{Kind: driver.EventFileDrop, ID: dest.id, URIs: uris})
		if effect != nil {
			*effect = dropEffectCopy
		}
		return
	}
	if effect != nil {
		*effect = dropEffectNone
	}
}
