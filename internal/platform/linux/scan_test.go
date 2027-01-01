//go:build linux && !android

package linux

import (
	"fmt"
	"runtime"
	"strings"
	"syscall"
	"testing"
	"time"
	"unsafe"

	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/internal/driver"
	"github.com/nsgo-dev/nsgo/internal/engine"
)

func TestScanPipelineDescription(t *testing.T) {
	desc := scanPipelineDescription(42)
	for _, want := range []string{"pipewiresrc fd=42", "videoconvert", "video/x-raw,format=BGRA", "appsink name=sink"} {
		if !strings.Contains(desc, want) {
			t.Errorf("pipeline %q missing %q", desc, want)
		}
	}
}

func TestScanPortalResponseMessage(t *testing.T) {
	if got := scanPortalResponseMessage(0); got != "" {
		t.Errorf("response 0 = %q, want empty", got)
	}
	if got := scanPortalResponseMessage(1); got != "camera access denied" {
		t.Errorf("response 1 = %q, want denied", got)
	}
	if got := scanPortalResponseMessage(2); got != "camera access failed" {
		t.Errorf("response 2 = %q, want failed", got)
	}
}

type scanStubPlatform struct{}

func (scanStubPlatform) Prepare(*driver.AttributedText) driver.PreparedText { return nil }
func (scanStubPlatform) Mount(*driver.MountBatch)                           {}
func (scanStubPlatform) RequestFrame()                                      {}
func (scanStubPlatform) SubmitGPU(driver.GPUFrame)                          {}

func TestScanCodeErrorsAndLifecycle(t *testing.T) {
	origGST := scanGSTAvailable
	t.Cleanup(func() { scanGSTAvailable = origGST })

	events := make(chan driver.Event, 4)
	eng := engine.Start(scanStubPlatform{}, func(*core.Scope) core.Node { return core.View{} }, engine.Options{
		Event: func(_ uint32, e driver.Event) {
			if e.Kind == driver.EventPick {
				events <- e
			}
		},
	})
	defer eng.Close()

	wait := func() driver.Event {
		t.Helper()
		select {
		case ev := <-events:
			return ev
		case <-time.After(2 * time.Second):
			t.Fatal("timed out waiting for EventPick")
			return driver.Event{}
		}
	}

	w := &window{engine: eng}

	// Unsupported kind alone (PDF417) fails immediately.
	scanGSTAvailable = func() bool { return true }
	w.scanCode(driver.ScanRequest{Kinds: []driver.CodeKind{driver.CodePDF417}}, 1)
	if ev := wait(); ev.Count != 1 || ev.Text != "the camera reads none of the codes asked for" {
		t.Fatalf("PDF417 event = %+v", ev)
	}

	// Missing GStreamer pipewiresrc fails cleanly.
	scanGSTAvailable = func() bool { return false }
	w.scanCode(driver.ScanRequest{}, 2)
	if ev := wait(); ev.Count != 2 || ev.Text != "GStreamer pipewiresrc is unavailable" {
		t.Fatalf("missing gst event = %+v", ev)
	}

	// closeScanner cancels an active scan once.
	sc := &codeScanner{w: w, id: 3, req: driver.ScanRequest{}}
	w.scanner = sc
	w.closeScanner()
	if w.scanner != nil {
		t.Fatal("w.scanner still set after closeScanner")
	}
	// Second finish is a no-op.
	w.finishScanner(sc, &driver.ScannedCode{Kind: driver.CodeQR, Text: "late"}, "")
	if ev := wait(); ev.Count != 3 || ev.Data != nil || ev.Text != "" {
		t.Fatalf("cancel event = %+v", ev)
	}

	// Decoded code is delivered via finishScanner.
	sc2 := &codeScanner{w: w, id: 4, req: driver.ScanRequest{}}
	w.scanner = sc2
	w.finishScanner(sc2, &driver.ScannedCode{Kind: driver.CodeCode128, Text: "NSGO-42"}, "")
	ev := wait()
	code, ok := ev.Data.(*driver.ScannedCode)
	if ev.Count != 4 || !ok || code.Kind != driver.CodeCode128 || code.Text != "NSGO-42" {
		t.Fatalf("decoded event = %+v", ev)
	}
}

// TestTakePhotoTakesTheFrameShown runs TakePhoto with the portal's access to the camera stubbed out: the shutter answers with the frame shown last as a JPEG scaled to MaxDimension, and closing the camera answers with no photo. The app asks again as each answer comes.
func TestTakePhotoTakesTheFrameShown(t *testing.T) {
	if testing.Short() {
		t.Skip("opens a window")
	}
	origGST, origCamera, origAccess := scanGSTAvailable, scanCameraAvailable, scanAccessCamera
	t.Cleanup(func() { scanGSTAvailable, scanCameraAvailable, scanAccessCamera = origGST, origCamera, origAccess })
	scanGSTAvailable, scanCameraAvailable = func() bool { return true }, func() bool { return true }
	opened := make(chan *codeScanner, 4)
	scanAccessCamera = func(_ *window, sc *codeScanner) { opened <- sc }
	const title = "nsgo-take-photo"
	app := func(cx *core.Scope) core.Node {
		answers := core.NewSignal(cx, "")
		var take func()
		take = func() {
			cx.TakePhoto(core.PhotoOptions{MaxDimension: 4}, func(photo *core.PickedFile, err error) {
				answer := "none"
				switch {
				case err != nil:
					answer = "error:" + err.Error()
				case photo != nil:
					answer = fmt.Sprintf("%s:%vx%v", photo.MIME, photo.Size.Width, photo.Size.Height)
				}
				answers.Update(func(s string) string { return s + answer + ";" })
				take()
			})
		}
		cx.Post(take)
		cx.Effect(func() { cx.SetTitle(title + "|" + answers.Get()) })
		return core.View{Style: core.Style{Width: driver.Pt(100), Height: driver.Pt(100)}}
	}
	w := startTestWindow(t, app, Options{Title: title, Width: 100, Height: 100})
	camera := func() *codeScanner {
		t.Helper()
		select {
		case sc := <-opened:
			if sc.photo == nil {
				t.Fatal("TakePhoto opened a scanner")
			}
			return sc
		case <-time.After(5 * time.Second):
			t.Fatal("TakePhoto opened no camera")
			return nil
		}
	}
	sc := camera()
	w.onLoop(t, func() {
		// The shutter takes nothing before a frame shows.
		w.shootPhoto(sc)
		if w.scanner != sc {
			t.Error("the shutter closed the camera before a frame showed")
		}
		sc.frame, sc.frameW, sc.frameH = make([]byte, 8*4*4), 8, 4
		w.shootPhoto(sc)
	})
	waitForTitle(t, w, title+"|image/jpeg:4x2;")
	sc = camera()
	w.onLoop(t, func() { w.closeScanner() })
	waitForTitle(t, w, title+"|image/jpeg:4x2;none;")
	camera()
}

// TestCameraWindowsAreTitled opens the camera's window without a camera: its title, which a screen reader names it by, says whether it scans a code or takes a photo, in the app's language.
func TestCameraWindowsAreTitled(t *testing.T) {
	if testing.Short() {
		t.Skip("opens a window")
	}
	w := startTestWindow(t, func(*core.Scope) core.Node { return core.View{} }, Options{Title: "nsgo-camera-titles", Width: 100, Height: 100})
	var bound bool
	w.onLoop(t, func() { bound = bindScanCamera() })
	if !bound {
		t.Skip("GStreamer is unavailable")
	}
	w.onLoop(t, func() {
		bindScanCallbacks()
		language := w.language
		defer func() { w.language = language }()
		for _, tc := range []struct {
			language, want string
			photo          *driver.PickRequest
		}{{"en", "Scan Code", nil}, {"en", "Take Photo", &driver.PickRequest{Limit: 1}}, {"zh-Hans", "扫码", nil}, {"zh-Hans", "拍照", &driver.PickRequest{Limit: 1}}} {
			w.language = tc.language
			sc := &codeScanner{w: w, photo: tc.photo}
			w.scanner = sc
			sc.showDialog()
			if got := goString(gtkWindowGetTitle(sc.dialog)); got != tc.want {
				t.Errorf("in %s with photo %v the window's title is %q, want %q", tc.language, tc.photo != nil, got, tc.want)
			}
			w.endScanner(sc)
		}
	})
}

// TestTakePhotoWithoutPipeWire fails TakePhoto with driver.NoCamera, which core answers with ErrNoCamera, where GStreamer has no pipewiresrc.
func TestTakePhotoWithoutPipeWire(t *testing.T) {
	origGST := scanGSTAvailable
	t.Cleanup(func() { scanGSTAvailable = origGST })
	scanGSTAvailable = func() bool { return false }
	events := make(chan driver.Event, 1)
	eng := engine.Start(scanStubPlatform{}, func(*core.Scope) core.Node { return core.View{} }, engine.Options{
		Event: func(_ uint32, e driver.Event) {
			if e.Kind == driver.EventPick {
				events <- e
			}
		},
	})
	defer eng.Close()
	w := &window{engine: eng}
	w.takePhoto(driver.PickRequest{Limit: 1}, 1)
	select {
	case ev := <-events:
		if ev.Count != 1 || ev.Text != driver.NoCamera || w.scanner != nil {
			t.Fatalf("TakePhoto without pipewiresrc answers %+v", ev)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("TakePhoto did not answer")
	}
}

func TestScanPullFramesEOSBusMessageDoesNotParseError(t *testing.T) {
	origBusPop := gstBusPopFiltered
	origParseError := gstMessageParseError
	origMiniUnref := gstMiniObjectUnref
	origSetState := gstElementSetState
	origObjUnref := gstObjectUnref
	origIdleAdd := gIdleAdd
	t.Cleanup(func() {
		gstBusPopFiltered = origBusPop
		gstMessageParseError = origParseError
		gstMiniObjectUnref = origMiniUnref
		gstElementSetState = origSetState
		gstObjectUnref = origObjUnref
		gIdleAdd = origIdleAdd
	})

	eosMsg := gstMessageHeader{kind: gstMessageEOS}
	var parseErrCalled bool
	var unreffedMsg uintptr
	gstBusPopFiltered = func(uintptr, uint32) uintptr {
		return uintptr(unsafe.Pointer(&eosMsg))
	}
	gstMessageParseError = func(uintptr, *uintptr, uintptr) {
		parseErrCalled = true
	}
	gstMiniObjectUnref = func(m uintptr) { unreffedMsg = m }
	gstElementSetState = func(uintptr, int32) int32 { return 1 }
	gstObjectUnref = func(uintptr) {}
	gIdleAdd = func(uintptr, uintptr) uint32 { return 1 }

	events := make(chan driver.Event, 1)
	eng := engine.Start(scanStubPlatform{}, func(*core.Scope) core.Node { return core.View{} }, engine.Options{
		Event: func(_ uint32, e driver.Event) {
			if e.Kind == driver.EventPick {
				events <- e
			}
		},
	})
	defer eng.Close()

	var pipes [2]int
	if err := syscall.Pipe(pipes[:]); err != nil {
		t.Fatal(err)
	}
	defer syscall.Close(pipes[1])

	w := &window{engine: eng}
	sc := &codeScanner{w: w, id: 11}
	w.scanner = sc

	sc.pullFrames(0x1, 0x2, 0x3, int32(pipes[0]))
	runtime.KeepAlive(&eosMsg)
	w.runTasks()

	if parseErrCalled {
		t.Fatal("gstMessageParseError was called on GST_MESSAGE_EOS")
	}
	if unreffedMsg == 0 {
		t.Fatal("EOS message was not unreffed")
	}
	if err := syscall.Close(pipes[0]); err != syscall.EBADF {
		t.Fatalf("pipe fd not closed on pullFrames exit: %v", err)
	}
	select {
	case ev := <-events:
		if ev.Count != 11 || ev.Text != "the camera stream ended" {
			t.Fatalf("EOS event = %+v, want count=11 text=%q", ev, "the camera stream ended")
		}
	case <-time.After(2 * time.Second):
		t.Fatal("scanner did not finish on bus EOS")
	}
}

func TestScanPullFramesAppSinkEOSFinishesScanner(t *testing.T) {
	origBusPop := gstBusPopFiltered
	origPullSample := gstAppSinkTryPullSample
	origIsEOS := gstAppSinkIsEOS
	origSetState := gstElementSetState
	origObjUnref := gstObjectUnref
	origIdleAdd := gIdleAdd
	t.Cleanup(func() {
		gstBusPopFiltered = origBusPop
		gstAppSinkTryPullSample = origPullSample
		gstAppSinkIsEOS = origIsEOS
		gstElementSetState = origSetState
		gstObjectUnref = origObjUnref
		gIdleAdd = origIdleAdd
	})

	gstBusPopFiltered = func(uintptr, uint32) uintptr { return 0 }
	gstAppSinkTryPullSample = func(uintptr, uint64) uintptr { return 0 }
	gstAppSinkIsEOS = func(uintptr) int32 { return 1 }
	gstElementSetState = func(uintptr, int32) int32 { return 1 }
	gstObjectUnref = func(uintptr) {}
	gIdleAdd = func(uintptr, uintptr) uint32 { return 1 }

	events := make(chan driver.Event, 1)
	eng := engine.Start(scanStubPlatform{}, func(*core.Scope) core.Node { return core.View{} }, engine.Options{
		Event: func(_ uint32, e driver.Event) {
			if e.Kind == driver.EventPick {
				events <- e
			}
		},
	})
	defer eng.Close()

	var pipes [2]int
	if err := syscall.Pipe(pipes[:]); err != nil {
		t.Fatal(err)
	}
	defer syscall.Close(pipes[1])

	w := &window{engine: eng}
	sc := &codeScanner{w: w, id: 12}
	w.scanner = sc

	sc.pullFrames(0x1, 0x2, 0x3, int32(pipes[0]))
	w.runTasks()

	if !sc.done.Load() || w.scanner != nil {
		t.Fatalf("scanner remained active after appsink EOS: done=%v scanner=%v", sc.done.Load(), w.scanner)
	}
	select {
	case ev := <-events:
		if ev.Count != 12 || ev.Text != "the camera stream ended" {
			t.Fatalf("appsink EOS event = %+v, want count=12 text=%q", ev, "the camera stream ended")
		}
	case <-time.After(2 * time.Second):
		t.Fatal("scanner hung on appsink EOS")
	}
}
