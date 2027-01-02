//go:build windows

package windows

import (
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"
	"unsafe"

	"github.com/nsgo-dev/nsgo/internal/driver"
)

func TestWebEnvironmentOptionsRegisterSchemes(t *testing.T) {
	wantArgs := `--proxy-server=socks5://127.0.0.1:1080 --proxy-bypass-list="<-loopback>"`
	o := newWebEnvironmentOptions([]string{"app", "gallery"}, wantArgs)
	opts := (*comObject)(unsafe.Pointer(o))
	if got := opts.getString(3); got != wantArgs { // get_AdditionalBrowserArguments
		t.Errorf("additional args %q, want %q", got, wantArgs)
	}
	if v := opts.getString(7); v != webTargetCompatibleVersion { // get_TargetCompatibleBrowserVersion
		t.Errorf("target version %q", v)
	}
	if options5 := parseGUID("0ae35d64-c47f-4464-814e-259c345d1501"); opts.query(&options5) != nil {
		t.Error("options claim ICoreWebView2EnvironmentOptions5")
	}
	opts4 := opts.query(&iidEnvironmentOptions4)
	if opts4 == nil {
		t.Fatal("no ICoreWebView2EnvironmentOptions4")
	}
	var count uint32
	var list *[2]*comObject
	if hr := opts4.call(3, uintptr(unsafe.Pointer(&count)), uintptr(unsafe.Pointer(&list))); failed(hr) || count != 2 {
		t.Fatalf("GetCustomSchemeRegistrations = %#x, %d", hr, count)
	}
	for i, want := range []string{"app", "gallery"} {
		r := list[i]
		if name := r.getString(3); name != want {
			t.Errorf("scheme %d = %q, want %q", i, name, want)
		}
		if !r.getBool(4) || !r.getBool(8) {
			t.Errorf("scheme %q is not secure with an authority", want)
		}
		r.release()
	}
	coTaskMemFree.Call(uintptr(unsafe.Pointer(list)))
	opts4.release()
	o.release()
	webEnvironmentObjectsMu.Lock()
	defer webEnvironmentObjectsMu.Unlock()
	if len(webEnvironmentObjects) != 0 {
		t.Errorf("%d objects still held", len(webEnvironmentObjects))
	}
}

// TestWebReasonPhraseIsNeverEmpty holds every status a scheme handler can answer to a reason phrase, as CreateWebResourceResponse needs one.
func TestWebReasonPhraseIsNeverEmpty(t *testing.T) {
	for status := int64(100); status < 600; status++ {
		if webReasonPhrase(status) == "" {
			t.Errorf("status %d has no reason phrase", status)
		}
	}
	if got := webReasonPhrase(405); got != "Method Not Allowed" {
		t.Errorf("405 = %q", got)
	}
}

func TestWebRequestHeadersAreLines(t *testing.T) {
	got := webRequestHeaders(map[string]string{"X-B": "2", "X-A": "1", "Bad\r\nName": "x", "X-C": "a\r\nInjected: y", "": "z"})
	if want := "X-A: 1\r\nX-B: 2"; got != want {
		t.Errorf("webRequestHeaders = %q, want %q", got, want)
	}
	if got := webRequestHeaders(nil); got != "" {
		t.Errorf("webRequestHeaders(nil) = %q", got)
	}
}

func TestWebDownloadFilenameStaysInDownloadDirectory(t *testing.T) {
	for _, test := range []struct {
		path, want string
	}{
		{`C:\Users\me\Downloads\report.pdf`, "report.pdf"},
		{`..\..\secret.txt`, "secret.txt"},
		{`..`, "download"},
		{`.`, "download"},
		{``, "download"},
		{`C:\`, "download"},
		{`C:`, "download"},
	} {
		if got := webDownloadFilename(test.path); got != test.want {
			t.Errorf("webDownloadFilename(%q) = %q, want %q", test.path, got, test.want)
		}
	}
}

type fakeDownloadOp struct {
	vtbl         *[19]uintptr
	refs         int32
	uri          string
	mimeType     string
	totalBytes   int64
	state        int32
	bytes        int64
	bytesFail    bool
	interrupt    int32
	cancelled    bool
	stateHandler *comObject
}

type fakeDeferral struct {
	vtbl      *[4]uintptr
	refs      int32
	completed bool
}

type fakeDownloadArgs struct {
	vtbl           *[11]uintptr
	refs           int32
	op             *fakeDownloadOp
	deferral       *fakeDeferral
	defaultPath    string
	resultPath     string
	putPathFail    bool
	putHandledFail bool
	cancelled      bool
	handled        bool
}

var (
	fakeDownloadOpVtbl = [19]uintptr{
		comQueryInterface:       syscall.NewCallback(func(*fakeDownloadOp, *guid, *unsafe.Pointer) uintptr { return eNoInterface }),
		comAddRef:               syscall.NewCallback(fakeDownloadOpAddRef),
		comRelease:              syscall.NewCallback(fakeDownloadOpRelease),
		downloadAddStateChanged: syscall.NewCallback(fakeDownloadOpAddStateChanged),
		downloadGetURI:          syscall.NewCallback(fakeDownloadOpGetURI),
		downloadGetMIMEType:     syscall.NewCallback(fakeDownloadOpGetMIMEType),
		downloadGetTotalBytes:   syscall.NewCallback(fakeDownloadOpGetTotalBytes),
		downloadGetBytes:        syscall.NewCallback(fakeDownloadOpGetBytes),
		downloadGetState:        syscall.NewCallback(fakeDownloadOpGetState),
		downloadGetInterrupt:    syscall.NewCallback(fakeDownloadOpGetInterrupt),
		downloadCancel:          syscall.NewCallback(fakeDownloadOpCancel),
	}
	fakeDeferralVtbl = [4]uintptr{
		comQueryInterface: syscall.NewCallback(func(*fakeDeferral, *guid, *unsafe.Pointer) uintptr { return eNoInterface }),
		comAddRef:         syscall.NewCallback(fakeDeferralAddRef),
		comRelease:        syscall.NewCallback(fakeDeferralRelease),
		deferralComplete:  syscall.NewCallback(fakeDeferralComplete),
	}
	fakeDownloadArgsVtbl = [11]uintptr{
		comQueryInterface:         syscall.NewCallback(func(*fakeDownloadArgs, *guid, *unsafe.Pointer) uintptr { return eNoInterface }),
		comAddRef:                 syscall.NewCallback(fakeDownloadArgsAddRef),
		comRelease:                syscall.NewCallback(fakeDownloadArgsRelease),
		downloadArgsGetOperation:  syscall.NewCallback(fakeDownloadArgsGetOperation),
		downloadArgsPutCancel:     syscall.NewCallback(fakeDownloadArgsPutCancel),
		downloadArgsGetResultPath: syscall.NewCallback(fakeDownloadArgsGetResultPath),
		downloadArgsPutResultPath: syscall.NewCallback(fakeDownloadArgsPutResultPath),
		downloadArgsPutHandled:    syscall.NewCallback(fakeDownloadArgsPutHandled),
		downloadArgsGetDeferral:   syscall.NewCallback(fakeDownloadArgsGetDeferral),
	}
)

func fakeDeferralAddRef(d *fakeDeferral) uintptr {
	d.refs++
	return uintptr(d.refs)
}

func fakeDeferralRelease(d *fakeDeferral) uintptr {
	d.refs--
	return uintptr(d.refs)
}

func fakeDeferralComplete(d *fakeDeferral) uintptr {
	d.completed = true
	return sOK
}

func fakeDownloadArgsAddRef(a *fakeDownloadArgs) uintptr {
	a.refs++
	return uintptr(a.refs)
}

func fakeDownloadArgsRelease(a *fakeDownloadArgs) uintptr {
	a.refs--
	return uintptr(a.refs)
}

func fakeDownloadOpGetMIMEType(op *fakeDownloadOp, out *uintptr) uintptr {
	return putString(out, op.mimeType)
}

func fakeDownloadOpGetTotalBytes(op *fakeDownloadOp, out *int64) uintptr {
	*out = op.totalBytes
	return sOK
}

func fakeDownloadArgsGetDeferral(a *fakeDownloadArgs, out **comObject) uintptr {
	if a.deferral == nil {
		*out = nil
		return eFail
	}
	a.deferral.refs++
	*out = (*comObject)(unsafe.Pointer(a.deferral))
	return sOK
}

func fakeDownloadOpAddRef(op *fakeDownloadOp) uintptr {
	op.refs++
	return uintptr(op.refs)
}

func fakeDownloadOpRelease(op *fakeDownloadOp) uintptr {
	op.refs--
	if op.refs == 0 && op.stateHandler != nil {
		op.stateHandler.release()
		op.stateHandler = nil
	}
	return uintptr(op.refs)
}

func fakeDownloadOpAddStateChanged(op *fakeDownloadOp, handler *comObject, token *eventToken) uintptr {
	if handler != nil {
		handler.addRef()
		op.stateHandler = handler
	}
	if token != nil {
		token.value = 1
	}
	return sOK
}

func fakeDownloadOpGetURI(op *fakeDownloadOp, out *uintptr) uintptr {
	return putString(out, op.uri)
}

func fakeDownloadOpGetBytes(op *fakeDownloadOp, out *int64) uintptr {
	if op.bytesFail {
		return eFail
	}
	*out = op.bytes
	return sOK
}

func fakeDownloadOpGetState(op *fakeDownloadOp, out *int32) uintptr {
	*out = op.state
	return sOK
}

func fakeDownloadOpGetInterrupt(op *fakeDownloadOp, out *int32) uintptr {
	*out = op.interrupt
	return sOK
}

func fakeDownloadOpCancel(op *fakeDownloadOp) uintptr {
	op.cancelled = true
	return sOK
}

func fakeDownloadArgsGetOperation(a *fakeDownloadArgs, out **comObject) uintptr {
	if a.op == nil {
		*out = nil
		return eFail
	}
	a.op.refs++
	*out = (*comObject)(unsafe.Pointer(a.op))
	return sOK
}

func fakeDownloadArgsPutCancel(a *fakeDownloadArgs, cancel int32) uintptr {
	a.cancelled = cancel != 0
	return sOK
}

func fakeDownloadArgsGetResultPath(a *fakeDownloadArgs, out *uintptr) uintptr {
	return putString(out, a.defaultPath)
}

func fakeDownloadArgsPutResultPath(a *fakeDownloadArgs, path *uint16) uintptr {
	if a.putPathFail {
		return eFail
	}
	a.resultPath = wideString(path)
	return sOK
}

func fakeDownloadArgsPutHandled(a *fakeDownloadArgs, handled int32) uintptr {
	if a.putHandledFail {
		return eFail
	}
	a.handled = handled != 0
	return sOK
}

func (op *fakeDownloadOp) fireStateChanged() {
	if op.stateHandler != nil {
		op.stateHandler.call(3, uintptr(unsafe.Pointer(op)), 0)
	}
}

func newTestDownloadWebView(downloadDir string, events *[]driver.WebDownload) *webView {
	w := &window{webs: map[*webView]bool{}}
	v := &view{id: 7, events: driver.EventMask(1 << driver.EventDownload)}
	wv := &webView{
		w:      w,
		v:      v,
		config: driver.WebConfig{DownloadDir: downloadDir},
		dispatch: func(e driver.Event) {
			if e.Kind == driver.EventDownload {
				if dl, ok := e.Data.(*driver.WebDownload); ok && dl != nil {
					*events = append(*events, *dl)
				}
			}
		},
	}
	w.webs[wv] = true
	return wv
}

func TestWebDownloadLifecycle(t *testing.T) {
	t.Run("cancels without DownloadDir", func(t *testing.T) {
		var events []driver.WebDownload
		wv := newTestDownloadWebView("", &events)
		op := &fakeDownloadOp{vtbl: &fakeDownloadOpVtbl, uri: "https://example.com/a.txt"}
		args := &fakeDownloadArgs{vtbl: &fakeDownloadArgsVtbl, op: op, defaultPath: `C:\Downloads\a.txt`}
		wv.downloadStarted((*comObject)(unsafe.Pointer(args)))
		if !args.cancelled || args.handled || len(events) != 0 || op.refs != 0 {
			t.Fatalf("cancelled=%v handled=%v events=%+v refs=%d", args.cancelled, args.handled, events, op.refs)
		}
	})

	t.Run("cancels when closed", func(t *testing.T) {
		var events []driver.WebDownload
		wv := newTestDownloadWebView(t.TempDir(), &events)
		wv.closed = true
		op := &fakeDownloadOp{vtbl: &fakeDownloadOpVtbl, uri: "https://example.com/a.txt"}
		args := &fakeDownloadArgs{vtbl: &fakeDownloadArgsVtbl, op: op, defaultPath: `C:\Downloads\a.txt`}
		wv.downloadStarted((*comObject)(unsafe.Pointer(args)))
		if !args.cancelled || len(events) != 0 {
			t.Fatalf("cancelled=%v events=%+v", args.cancelled, events)
		}
	})

	t.Run("completes and reports bytes", func(t *testing.T) {
		var events []driver.WebDownload
		dir := t.TempDir()
		wv := newTestDownloadWebView(dir, &events)
		wv.aborted = 42
		op := &fakeDownloadOp{vtbl: &fakeDownloadOpVtbl, uri: "https://example.com/report.pdf", bytes: 1234}
		args := &fakeDownloadArgs{vtbl: &fakeDownloadArgsVtbl, op: op, defaultPath: `C:\Users\me\Downloads\report.pdf`}
		wv.downloadStarted((*comObject)(unsafe.Pointer(args)))
		if wv.aborted != 0 {
			t.Errorf("aborted = %d, want 0", wv.aborted)
		}
		if args.cancelled || !args.handled {
			t.Fatalf("cancelled=%v handled=%v", args.cancelled, args.handled)
		}
		if len(events) != 1 || events[0].State != driver.WebDownloadStarted || events[0].Filename != "report.pdf" || events[0].URL != op.uri {
			t.Fatalf("started event = %+v", events)
		}
		if args.resultPath != events[0].Path || !strings.HasPrefix(args.resultPath, dir) {
			t.Fatalf("resultPath = %q, event Path = %q, dir = %q", args.resultPath, events[0].Path, dir)
		}
		if _, err := os.Stat(filepath.Dir(args.resultPath)); err != nil {
			t.Fatalf("download dir not created: %v", err)
		}
		op.state = 2 // COMPLETED
		op.fireStateChanged()
		if len(events) != 2 || events[1].State != driver.WebDownloadFinished || events[1].Bytes != 1234 || events[1].ID != events[0].ID {
			t.Fatalf("finished events = %+v", events)
		}
		if op.refs != 0 || len(wv.downloads) != 0 {
			t.Fatalf("refs=%d active=%d", op.refs, len(wv.downloads))
		}
	})

	t.Run("falls back to stat when get_BytesReceived fails", func(t *testing.T) {
		var events []driver.WebDownload
		dir := t.TempDir()
		wv := newTestDownloadWebView(dir, &events)
		op := &fakeDownloadOp{vtbl: &fakeDownloadOpVtbl, uri: "https://example.com/data.bin", bytesFail: true}
		args := &fakeDownloadArgs{vtbl: &fakeDownloadArgsVtbl, op: op, defaultPath: `C:\Downloads\data.bin`}
		wv.downloadStarted((*comObject)(unsafe.Pointer(args)))
		if err := os.WriteFile(args.resultPath, []byte("hello"), 0o644); err != nil {
			t.Fatal(err)
		}
		op.state = 2
		op.fireStateChanged()
		if len(events) != 2 || events[1].State != driver.WebDownloadFinished || events[1].Bytes != 5 {
			t.Fatalf("events = %+v", events)
		}
	})

	t.Run("interrupted reports failure", func(t *testing.T) {
		var events []driver.WebDownload
		wv := newTestDownloadWebView(t.TempDir(), &events)
		op := &fakeDownloadOp{vtbl: &fakeDownloadOpVtbl, uri: "https://example.com/big.zip"}
		args := &fakeDownloadArgs{vtbl: &fakeDownloadArgsVtbl, op: op, defaultPath: `C:\Downloads\big.zip`}
		wv.downloadStarted((*comObject)(unsafe.Pointer(args)))
		op.state = 1 // INTERRUPTED
		op.interrupt = 14
		op.fireStateChanged()
		if len(events) != 2 || events[1].State != driver.WebDownloadFailed || !strings.Contains(events[1].Message, "Reason 14") {
			t.Fatalf("events = %+v", events)
		}
		if op.refs != 0 || len(wv.downloads) != 0 {
			t.Fatalf("refs=%d active=%d", op.refs, len(wv.downloads))
		}
	})

	t.Run("mkdir failure reports failure and cancels", func(t *testing.T) {
		var events []driver.WebDownload
		blocker := filepath.Join(t.TempDir(), "file")
		if err := os.WriteFile(blocker, []byte("x"), 0o644); err != nil {
			t.Fatal(err)
		}
		wv := newTestDownloadWebView(blocker, &events)
		op := &fakeDownloadOp{vtbl: &fakeDownloadOpVtbl, uri: "https://example.com/a.txt"}
		args := &fakeDownloadArgs{vtbl: &fakeDownloadArgsVtbl, op: op, defaultPath: `C:\Downloads\a.txt`}
		wv.downloadStarted((*comObject)(unsafe.Pointer(args)))
		if !args.cancelled || op.refs != 0 || len(wv.downloads) != 0 {
			t.Fatalf("cancelled=%v refs=%d active=%d", args.cancelled, op.refs, len(wv.downloads))
		}
		if len(events) != 1 || events[0].State != driver.WebDownloadFailed || events[0].Message == "" || events[0].URL != op.uri {
			t.Fatalf("events = %+v", events)
		}
	})

	t.Run("put_ResultFilePath failure reports failure and cancels", func(t *testing.T) {
		var events []driver.WebDownload
		wv := newTestDownloadWebView(t.TempDir(), &events)
		op := &fakeDownloadOp{vtbl: &fakeDownloadOpVtbl, uri: "https://example.com/a.txt"}
		args := &fakeDownloadArgs{vtbl: &fakeDownloadArgsVtbl, op: op, defaultPath: `C:\Downloads\a.txt`, putPathFail: true}
		wv.downloadStarted((*comObject)(unsafe.Pointer(args)))
		if !args.cancelled || op.refs != 0 || len(wv.downloads) != 0 {
			t.Fatalf("cancelled=%v refs=%d active=%d", args.cancelled, op.refs, len(wv.downloads))
		}
		if len(events) != 1 || events[0].State != driver.WebDownloadFailed || events[0].Message == "" {
			t.Fatalf("events = %+v", events)
		}
	})

	t.Run("close cancels active download", func(t *testing.T) {
		var events []driver.WebDownload
		wv := newTestDownloadWebView(t.TempDir(), &events)
		op := &fakeDownloadOp{vtbl: &fakeDownloadOpVtbl, uri: "https://example.com/stream.bin"}
		args := &fakeDownloadArgs{vtbl: &fakeDownloadArgsVtbl, op: op, defaultPath: `C:\Downloads\stream.bin`}
		wv.downloadStarted((*comObject)(unsafe.Pointer(args)))
		handler := op.stateHandler
		if handler == nil {
			t.Fatal("StateChanged handler was not subscribed")
		}
		handler.addRef()
		defer handler.release()
		wv.close()
		if !op.cancelled || op.refs != 0 || len(wv.downloads) != 0 {
			t.Fatalf("cancelled=%v refs=%d active=%d", op.cancelled, op.refs, len(wv.downloads))
		}
		// A late state notification after close must report nothing.
		op.state = 1
		handler.call(3, uintptr(unsafe.Pointer(op)), 0)
		if len(events) != 1 {
			t.Fatalf("events after close = %+v", events)
		}
	})
}

func TestWebDownloadStartDeferral(t *testing.T) {
	newInterceptView := func(starts *[]driver.WebDownloadRequest, events *[]driver.WebDownload) *webView {
		w := &window{webs: map[*webView]bool{}}
		v := &view{id: 9, events: driver.EventMask(1 << driver.EventDownload)}
		wv := &webView{
			w:      w,
			v:      v,
			ready:  true,
			config: driver.WebConfig{DownloadStart: true},
			dispatch: func(e driver.Event) {
				switch e.Kind {
				case driver.EventWebDownloadStart:
					if req, ok := e.Data.(*driver.WebDownloadRequest); ok && req != nil {
						*starts = append(*starts, *req)
					}
				case driver.EventDownload:
					if dl, ok := e.Data.(*driver.WebDownload); ok && dl != nil {
						*events = append(*events, *dl)
					}
				}
			},
		}
		w.webs[wv] = true
		return wv
	}

	t.Run("accepts custom destination with staging and atomic rename", func(t *testing.T) {
		var starts []driver.WebDownloadRequest
		var events []driver.WebDownload
		wv := newInterceptView(&starts, &events)

		dir := t.TempDir()
		dest := filepath.Join(dir, "chosen.pdf")
		if err := os.WriteFile(dest, []byte("old"), 0o644); err != nil {
			t.Fatal(err)
		}

		op := &fakeDownloadOp{
			vtbl:       &fakeDownloadOpVtbl,
			uri:        "https://example.com/report.pdf",
			mimeType:   "application/pdf",
			totalBytes: 9,
			bytes:      9,
		}
		def := &fakeDeferral{vtbl: &fakeDeferralVtbl}
		args := &fakeDownloadArgs{
			vtbl:        &fakeDownloadArgsVtbl,
			op:          op,
			deferral:    def,
			defaultPath: `C:\Users\me\Downloads\report.pdf`,
		}
		wv.downloadStarted((*comObject)(unsafe.Pointer(args)))
		if len(starts) != 1 || starts[0].URL != op.uri || starts[0].SuggestedFilename != "report.pdf" ||
			starts[0].MIMEType != "application/pdf" || starts[0].TotalBytes != 9 {
			t.Fatalf("starts = %+v", starts)
		}
		if def.completed || args.cancelled || len(events) != 0 {
			t.Fatalf("expected deferred wait before decision: completed=%v cancelled=%v events=%+v", def.completed, args.cancelled, events)
		}

		wv.command(driver.WebDecideDownload, "", &driver.WebDownloadDecision{ID: starts[0].ID, Path: dest})
		if !def.completed || args.cancelled || !args.handled || def.refs != 0 || args.refs != 0 {
			t.Fatalf("after decision: completed=%v cancelled=%v handled=%v defRefs=%d argsRefs=%d", def.completed, args.cancelled, args.handled, def.refs, args.refs)
		}
		if args.resultPath == "" || args.resultPath == dest || filepath.Dir(args.resultPath) != dir {
			t.Fatalf("expected sibling stage path, got %q (dest %q)", args.resultPath, dest)
		}
		if len(events) != 1 || events[0].State != driver.WebDownloadStarted || events[0].Path != dest || events[0].Filename != "chosen.pdf" {
			t.Fatalf("started event = %+v", events)
		}

		// Simulate WebView2 writing to the staged file and completing.
		if err := os.WriteFile(args.resultPath, []byte("new-bytes"), 0o644); err != nil {
			t.Fatal(err)
		}
		op.state = 2 // COMPLETED
		op.fireStateChanged()
		if len(events) != 2 || events[1].State != driver.WebDownloadFinished || events[1].Path != dest || events[1].Bytes != 9 {
			t.Fatalf("finished events = %+v", events)
		}
		data, err := os.ReadFile(dest)
		if err != nil || string(data) != "new-bytes" {
			t.Fatalf("dest content = %q, err=%v", data, err)
		}
		if _, err := os.Stat(args.resultPath); !os.IsNotExist(err) {
			t.Fatalf("stage file still exists: err=%v", err)
		}
	})

	t.Run("cancel via empty path completes deferral without writing", func(t *testing.T) {
		var starts []driver.WebDownloadRequest
		var events []driver.WebDownload
		wv := newInterceptView(&starts, &events)

		op := &fakeDownloadOp{vtbl: &fakeDownloadOpVtbl, uri: "https://example.com/skip.bin"}
		def := &fakeDeferral{vtbl: &fakeDeferralVtbl}
		args := &fakeDownloadArgs{vtbl: &fakeDownloadArgsVtbl, op: op, deferral: def, defaultPath: `C:\Downloads\skip.bin`}
		wv.downloadStarted((*comObject)(unsafe.Pointer(args)))
		wv.command(driver.WebDecideDownload, "", &driver.WebDownloadDecision{ID: starts[0].ID, Path: ""})
		if !args.cancelled || !def.completed || op.refs != 0 || args.refs != 0 || def.refs != 0 || len(events) != 0 || len(wv.downloads) != 0 {
			t.Fatalf("cancelled=%v completed=%v opRefs=%d argsRefs=%d defRefs=%d events=%+v active=%d",
				args.cancelled, def.completed, op.refs, args.refs, def.refs, events, len(wv.downloads))
		}
	})

	t.Run("close completes pending deferral and cancels", func(t *testing.T) {
		var starts []driver.WebDownloadRequest
		var events []driver.WebDownload
		wv := newInterceptView(&starts, &events)

		op := &fakeDownloadOp{vtbl: &fakeDownloadOpVtbl, uri: "https://example.com/abandon.bin"}
		def := &fakeDeferral{vtbl: &fakeDeferralVtbl}
		args := &fakeDownloadArgs{vtbl: &fakeDownloadArgsVtbl, op: op, deferral: def, defaultPath: `C:\Downloads\abandon.bin`}
		wv.downloadStarted((*comObject)(unsafe.Pointer(args)))
		wv.close()
		if !args.cancelled || !def.completed || op.refs != 0 || args.refs != 0 || def.refs != 0 || len(wv.downloads) != 0 {
			t.Fatalf("after close: cancelled=%v completed=%v opRefs=%d argsRefs=%d defRefs=%d active=%d",
				args.cancelled, def.completed, op.refs, args.refs, def.refs, len(wv.downloads))
		}
	})
}

// profileDir is a directory for WebView2's profile, removed after the test. Unlike with t.TempDir, one that stays does not fail the test: WebView2's processes may hold its files a while after the test's process ends.
func profileDir(t *testing.T) string {
	t.Helper()
	dir, err := os.MkdirTemp("", "nsgo-webview2-")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		for deadline := time.Now().Add(5 * time.Second); ; time.Sleep(100 * time.Millisecond) {
			if err := os.RemoveAll(dir); err == nil {
				return
			} else if time.Now().After(deadline) {
				t.Logf("WebView2 profile cleanup: %v", err)
				return
			}
		}
	})
	return dir
}

type fakeWebController struct {
	vtbl        *[26]uintptr
	refs        int32
	reasons     []int32
	onMoveFocus func(reason int32)
}

type fakeMoveFocusArgs struct {
	vtbl    *[6]uintptr
	refs    int32
	reason  int32
	handled bool
}

var (
	fakeWebControllerVtbl = [26]uintptr{
		comQueryInterface:   syscall.NewCallback(func(*fakeWebController, *guid, *unsafe.Pointer) uintptr { return eNoInterface }),
		comAddRef:           syscall.NewCallback(func(c *fakeWebController) uintptr { c.refs++; return uintptr(c.refs) }),
		comRelease:          syscall.NewCallback(func(c *fakeWebController) uintptr { c.refs--; return uintptr(c.refs) }),
		controllerMoveFocus: syscall.NewCallback(fakeWebControllerMoveFocus),
	}
	fakeMoveFocusArgsVtbl = [6]uintptr{
		comQueryInterface:   syscall.NewCallback(func(*fakeMoveFocusArgs, *guid, *unsafe.Pointer) uintptr { return eNoInterface }),
		comAddRef:           syscall.NewCallback(func(a *fakeMoveFocusArgs) uintptr { a.refs++; return uintptr(a.refs) }),
		comRelease:          syscall.NewCallback(func(a *fakeMoveFocusArgs) uintptr { a.refs--; return uintptr(a.refs) }),
		moveFocusGetReason:  syscall.NewCallback(fakeMoveFocusArgsGetReason),
		moveFocusPutHandled: syscall.NewCallback(fakeMoveFocusArgsPutHandled),
	}
)

func fakeWebControllerMoveFocus(c *fakeWebController, reason uintptr) uintptr {
	r := int32(reason)
	c.reasons = append(c.reasons, r)
	if c.onMoveFocus != nil {
		c.onMoveFocus(r)
	}
	return sOK
}

func fakeMoveFocusArgsGetReason(a *fakeMoveFocusArgs, out *int32) uintptr {
	*out = a.reason
	return sOK
}

func fakeMoveFocusArgsPutHandled(a *fakeMoveFocusArgs, handled int32) uintptr {
	a.handled = handled != 0
	return sOK
}

func TestWebViewTabFocusFlow(t *testing.T) {
	w := &window{root: 1, webs: map[*webView]bool{}}
	w.EnableWebView()
	visible := driver.ViewStyle{Opacity: 1}
	mk := func(id driver.NodeID, kind driver.ViewKind, parent *view, props driver.ViewProps, events driver.EventMask) *view {
		v := &view{id: id, kind: kind, style: new(visible), parent: parent, props: new(props), events: events}
		if kind == driver.KindInput {
			v.field = newTextInput(w, v)
		}
		if parent != nil {
			parent.children = append(parent.children, v)
		}
		for len(w.views) <= int(id) {
			w.views = append(w.views, nil)
		}
		w.views[id] = v
		return v
	}
	root := mk(1, driver.KindView, nil, driver.ViewProps{}, 0)
	before := mk(2, driver.KindView, root, driver.ViewProps{TestID: "before"}, 1<<driver.EventPress)
	webV := mk(3, driver.KindWeb, root, driver.ViewProps{TestID: "web"}, 0)
	after := mk(4, driver.KindInput, root, driver.ViewProps{TestID: "after"}, 0)
	after.field.setValue("hello", 0)

	ctl := &fakeWebController{vtbl: &fakeWebControllerVtbl}
	wv := &webView{
		w:          w,
		v:          webV,
		controller: (*comObject)(unsafe.Pointer(ctl)),
		web:        &comObject{},
	}
	ctl.onMoveFocus = func(int32) { wv.focused = true }
	webV.web = wv
	w.webs[wv] = true

	// Tab to Before, then into WebView with COREWEBVIEW2_MOVE_FOCUS_REASON_NEXT.
	if !w.tab(false) || w.focusedView() != before {
		t.Fatalf("first Tab focused %v, want before", w.focusedView())
	}
	if !w.tab(false) {
		t.Fatal("Tab from before returned false")
	}
	if w.focusedView() != nil || !wv.focused {
		t.Fatalf("after Tab into web: focusedView=%v web.focused=%v", w.focusedView(), wv.focused)
	}
	if len(ctl.reasons) != 1 || ctl.reasons[0] != webMoveFocusNext {
		t.Fatalf("MoveFocus reasons = %v, want [%d]", ctl.reasons, webMoveFocusNext)
	}

	// MoveFocusRequested(NEXT) leaves WebView and tabs to the Input, selecting its text.
	nextArgs := &fakeMoveFocusArgs{vtbl: &fakeMoveFocusArgsVtbl, reason: webMoveFocusNext}
	wv.moveFocusRequested((*comObject)(unsafe.Pointer(nextArgs)))
	if !nextArgs.handled || wv.focused || w.focusedView() != after {
		t.Fatalf("after MoveFocusRequested(NEXT): handled=%v web.focused=%v focusedView=%v", nextArgs.handled, wv.focused, w.focusedView())
	}
	if s, e := after.field.model.selection(); s != 0 || e != len("hello") {
		t.Errorf("Input after WebView did not select all text: sel=(%d,%d)", s, e)
	}

	// Shift+Tab from Input enters WebView with COREWEBVIEW2_MOVE_FOCUS_REASON_PREVIOUS.
	if !w.tab(true) {
		t.Fatal("Shift+Tab from after returned false")
	}
	if w.focusedView() != nil || !wv.focused {
		t.Fatalf("after Shift+Tab into web: focusedView=%v web.focused=%v", w.focusedView(), wv.focused)
	}
	if len(ctl.reasons) != 2 || ctl.reasons[1] != webMoveFocusPrevious {
		t.Fatalf("MoveFocus reasons = %v, want [next, previous]", ctl.reasons)
	}

	// MoveFocusRequested(PREVIOUS) leaves WebView and moves focus back to Before.
	prevArgs := &fakeMoveFocusArgs{vtbl: &fakeMoveFocusArgsVtbl, reason: webMoveFocusPrevious}
	wv.moveFocusRequested((*comObject)(unsafe.Pointer(prevArgs)))
	if !prevArgs.handled || wv.focused || w.focusedView() != before {
		t.Fatalf("after MoveFocusRequested(PREVIOUS): handled=%v web.focused=%v focusedView=%v", prevArgs.handled, wv.focused, w.focusedView())
	}

	// Programmatic MoveFocusRequested blurs WebView without moving to another stop.
	w.focusView(webV)
	if !wv.focused || ctl.reasons[len(ctl.reasons)-1] != webMoveFocusProgrammatic {
		t.Fatalf("Ref.Focus on WebView: focused=%v reasons=%v", wv.focused, ctl.reasons)
	}
	progArgs := &fakeMoveFocusArgs{vtbl: &fakeMoveFocusArgsVtbl, reason: webMoveFocusProgrammatic}
	wv.moveFocusRequested((*comObject)(unsafe.Pointer(progArgs)))
	if !progArgs.handled || wv.focused || w.focusedView() != nil {
		t.Fatalf("after MoveFocusRequested(PROGRAMMATIC): handled=%v web.focused=%v focusedView=%v", progArgs.handled, wv.focused, w.focusedView())
	}

	// Disabled, failed, NoFocus or unready WebView is skipped by Tab.
	checkSkipped := func(name string, setup func(), restore func()) {
		t.Helper()
		setup()
		defer restore()
		w.focusView(before)
		if !w.tab(false) || w.focusedView() != after {
			t.Errorf("%s: Tab from before focused %v, want after", name, w.focusedView())
		}
	}
	checkSkipped("disabled", func() { webV.ownProps().Disabled = true }, func() { webV.ownProps().Disabled = false })
	checkSkipped("nofocus", func() { webV.ownProps().NoFocus = true }, func() { webV.ownProps().NoFocus = false })
	checkSkipped("failed", func() { wv.failed = true }, func() { wv.failed = false })
	checkSkipped("needsRemake", func() { wv.needsRemake = true }, func() { wv.needsRemake = false })
	checkSkipped("noController", func() { wv.controller = nil }, func() { wv.controller = (*comObject)(unsafe.Pointer(ctl)) })

	// Synchronous re-entrant MoveFocusRequested on a solo WebView does not recurse infinitely.
	before.ownProps().Disabled = true
	after.ownProps().Disabled = true
	reentrant := 0
	ctl.onMoveFocus = func(reason int32) {
		reentrant++
		if reentrant > 2 {
			t.Fatal("re-entrant MoveFocusRequested looped")
		}
		bounce := &fakeMoveFocusArgs{vtbl: &fakeMoveFocusArgsVtbl, reason: reason}
		wv.moveFocusRequested((*comObject)(unsafe.Pointer(bounce)))
	}
	w.tab(false)
	if reentrant != 1 {
		t.Errorf("re-entrant count = %d, want 1", reentrant)
	}
	before.ownProps().Disabled = false
	after.ownProps().Disabled = false

	// Modal covers a focused WebView and restores focus to it when dismissed.
	ctl.onMoveFocus = func(int32) { wv.focused = true }
	w.focusView(webV)
	if !wv.focused {
		t.Fatal("WebView did not focus before modal")
	}
	modal := mk(5, driver.KindModal, root, driver.ViewProps{TestID: "modal"}, 0)
	w.checkFocus()
	if wv.focused {
		t.Fatal("modal did not blur covered WebView")
	}
	modal.ownStyle().Hidden = true
	w.checkFocus()
	if !wv.focused {
		t.Fatal("closing modal did not restore focus to WebView")
	}
}
