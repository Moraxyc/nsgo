//go:build linux && !android

package linux

import (
	"bytes"
	"image"
	"image/png"
	"testing"
	"time"
	"unsafe"

	"github.com/ebitengine/purego"

	"github.com/nsgo-dev/nsgo/core"
)

// ownClipboard takes the X11 clipboard as another client until the test ends. It says it has target alone and, as xclip does, answers a request for anything else with the same data.
func ownClipboard(t *testing.T, target string, data []byte) {
	t.Helper()
	x11, err := purego.Dlopen("libX11.so.6", purego.RTLD_LAZY|purego.RTLD_GLOBAL)
	if err != nil {
		t.Skip("needs libX11")
	}
	var (
		open      func(*byte) uintptr
		closeDpy  func(uintptr) int32
		root      func(uintptr) uintptr
		window    func(dpy, parent uintptr, x, y int32, w, h, border uint32, borderColor, background uint) uintptr
		intern    func(dpy uintptr, name *byte, onlyIfExists int32) uintptr
		setOwner  func(dpy, selection, owner uintptr, time uint) int32
		change    func(dpy, w, property, kind uintptr, format, mode int32, data unsafe.Pointer, n int32) int32
		send      func(dpy, w uintptr, propagate int32, mask int, event *[24]uintptr) int32
		pending   func(uintptr) int32
		nextEvent func(uintptr, *[24]uintptr) int32
		flush     func(uintptr) int32
	)
	for name, fn := range map[string]any{"XOpenDisplay": &open, "XCloseDisplay": &closeDpy, "XDefaultRootWindow": &root, "XCreateSimpleWindow": &window, "XInternAtom": &intern,
		"XSetSelectionOwner": &setOwner, "XChangeProperty": &change, "XSendEvent": &send, "XPending": &pending, "XNextEvent": &nextEvent, "XFlush": &flush} {
		purego.RegisterLibFunc(fn, x11, name)
	}
	dpy := open(nil)
	if dpy == 0 {
		t.Skip("needs an X display")
	}
	clipboard, targets, offered := intern(dpy, cstr("CLIPBOARD"), 0), intern(dpy, cstr("TARGETS"), 0), intern(dpy, cstr(target), 0)
	setOwner(dpy, clipboard, window(dpy, root(dpy), 0, 0, 1, 1, 0, 0, 0), 0)
	flush(dpy)
	stop, stopped := make(chan struct{}), make(chan struct{})
	t.Cleanup(func() { close(stop); <-stopped })
	go func() {
		defer close(stopped)
		defer closeDpy(dpy)
		for {
			select {
			case <-stop:
				return
			case <-time.After(2 * time.Millisecond):
			}
			for pending(dpy) > 0 {
				var ev [24]uintptr
				nextEvent(dpy, &ev)
				if int32(ev[0]) != 30 { // SelectionRequest: serial, send_event, display, owner, requestor, selection, target, property, time
					continue
				}
				requestor, wanted, property := ev[5], ev[7], ev[8]
				if wanted == targets {
					list := []uintptr{targets, offered}
					change(dpy, requestor, property, 4, 32, 0, unsafe.Pointer(&list[0]), int32(len(list))) // XA_ATOM
				} else {
					change(dpy, requestor, property, wanted, 8, 0, unsafe.Pointer(&data[0]), int32(len(data)))
				}
				answer := [24]uintptr{31, 0, 0, dpy, requestor, ev[6], wanted, property, ev[9]} // SelectionNotify
				send(dpy, requestor, 0, 0, &answer)
				flush(dpy)
			}
		}
	}()
}

// A picture that another app copied without text, as `xclip -t image/png` does, is pasted as a picture and never as its bytes, into a field that hears pastes and one that does not, and is no text to read.
func TestAPictureCopiedAloneIsNoText(t *testing.T) {
	var picture bytes.Buffer
	if err := png.Encode(&picture, image.NewNRGBA(image.Rect(0, 0, 3, 2))); err != nil {
		t.Fatal(err)
	}
	var log *eventLog
	var scope *core.Scope
	runTextSteps(t, "input-picture", func(l *eventLog, cx *core.Scope) []core.Node {
		log, scope = l, cx
		hears := loggedInput(l, "hears", core.Input{Multiline: true})
		hears.OnPaste = func(p core.PasteEvent) { l.add("hears:paste(%d files, %q)", len(p.Files), p.Text) }
		plain := loggedInput(l, "plain", core.Input{})
		plain.OnPaste = nil
		nodes := []core.Node{hears, plain}
		for i, n := range nodes {
			in := n.(core.Input)
			in.OnSelectionChange, in.OnKeyPress, in.OnFocus, in.OnBlur = nil, nil, nil, nil
			nodes[i] = in
		}
		return nodes
	},
		textStep{"another app copies a picture", func(w *window, x *xtest) {
			ownClipboard(x.t, "image/png", picture.Bytes())
			waitFrameCondition(x.t, "GDK knows what the clipboard has", func() (known bool) {
				w.onLoop(x.t, func() {
					known = gdkContentFormatsContainGtype(gdkClipboardGetFormats(displayClipboard()), gdkTextureGetType())
				})
				return known
			})
		}, ""},
		textStep{"paste where pastes are heard", func(_ *window, x *xtest) { x.click(50, 15, 1); x.press('v', xkControl) }, `hears:paste(1 files, "")`},
		textStep{"paste where they are not", func(_ *window, x *xtest) { x.click(50, 45, 1); x.press('v', xkControl) }, ""},
		textStep{"read text", func(*window, *xtest) {
			scope.Post(func() { scope.ReadClipboard(func(s string) { log.add("read(%q)", s) }) })
		}, `read("")`},
	)
}
