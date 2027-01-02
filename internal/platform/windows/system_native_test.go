//go:build windows

package windows

import (
	"bytes"
	"encoding/binary"
	"fmt"
	"image"
	"image/png"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"syscall"
	"testing"
	"time"
	"unicode/utf16"
	"unsafe"

	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/internal/driver"
)

var (
	getMenu           = user32.NewProc("GetMenu")
	getWindowLongProc = user32.NewProc("GetWindowLongPtrW")
	getWindowProc     = user32.NewProc("GetWindow")
	getDlgItem        = user32.NewProc("GetDlgItem")
	getGUIThreadInfo  = user32.NewProc("GetGUIThreadInfo")

	sendMessage = user32.NewProc("SendMessageW")
)

// TestServicesReachTheSystem puts an image and files on the clipboard
// and reads them back, opens a URL no app handles, picks an image and a
// file and saves one through the system's dialogs, moves and floats the
// window, hides its menu bar until Alt, shows a context menu and quits,
// which returns from Run.
func TestServicesReachTheSystem(t *testing.T) {
	if testing.Short() {
		t.Skip("opens a window")
	}
	title := "nsgo-native-services"
	var cx *core.Scope
	started := make(chan struct{})
	status := make(chan string, 16)
	dialogAnswers = status
	app := func(c *core.Scope) core.Node {
		cx = c
		close(started)
		c.SetApplicationMenu([]core.MenuItem{{Label: "File", Items: []core.MenuItem{{Label: "New", OnSelect: func() {}}}}})
		return core.View{Style: core.Style{Background: driver.RGB(0xffffff)}}
	}
	rt := startRunThread(t, app, Options{Title: title, Width: 360, Height: 240})
	hwnd := waitForWindow(t, title, rt.done)
	if hwnd == 0 {
		return
	}
	rt.setHWND(hwnd)
	// The window shows before the app's function runs.
	select {
	case <-started:
	case <-rt.done:
		t.Fatal("the app exited before starting")
	case <-time.After(5 * time.Second):
		t.Fatal("the app did not start")
	}
	rt.setCloser(func() { cx.Post(cx.Quit) })
	ask := func(fn func(say func(string))) string {
		t.Helper()
		cx.Post(func() { fn(func(s string) { status <- s }) })
		select {
		case s := <-status:
			return s
		case <-time.After(5 * time.Second):
			t.Fatal("no answer")
		}
		return ""
	}

	// An image, PNG and bitmap alike.
	m := image.NewRGBA(image.Rect(0, 0, 3, 2))
	for i := range m.Pix {
		m.Pix[i] = 0xff
	}
	var b bytes.Buffer
	png.Encode(&b, m)
	cx.Post(func() { cx.SetClipboardImage(b.Bytes()) })
	got := ask(func(say func(string)) {
		cx.HasClipboardImage(func(has bool) {
			cx.ReadClipboardImage(func(img core.ClipboardImage, ok bool, _ error) {
				say(fmt.Sprintf("%v %v %v %d", has, ok, img.Size, len(img.PNG)))
			})
		})
	})
	if !strings.HasPrefix(got, "true true {3 2}") {
		t.Errorf("image = %s", got)
	}
	onMain(t, hwnd, func(w *window) {
		// Another app's bitmap without a PNG still reads as one.
		openClipboard.Call(w.hwnd)
		emptyClipboard.Call()
		closeClipboard.Call()
		dib := make([]byte, 40+4*4)
		binary.LittleEndian.PutUint32(dib, 40)
		binary.LittleEndian.PutUint32(dib[4:], 2)
		binary.LittleEndian.PutUint32(dib[8:], 2)
		binary.LittleEndian.PutUint16(dib[12:], 1)
		binary.LittleEndian.PutUint16(dib[14:], 32)
		putClipboard(w.hwnd, cfDIB, dib)
	})
	if got := ask(func(say func(string)) {
		cx.ReadClipboardImage(func(img core.ClipboardImage, ok bool, _ error) { say(fmt.Sprintf("%v %v", ok, img.Size)) })
	}); got != "true {2 2}" {
		t.Errorf("bitmap = %s", got)
	}

	// Files a file manager copied.
	file := filepath.Join(t.TempDir(), "a.txt")
	os.WriteFile(file, []byte("x"), 0o644)
	onMain(t, hwnd, func(w *window) {
		openClipboard.Call(w.hwnd)
		emptyClipboard.Call()
		closeClipboard.Call()
		units := utf16.Encode([]rune(file + "\x00\x00"))
		drop := make([]byte, 20+2*len(units))
		binary.LittleEndian.PutUint32(drop, 20) // DROPFILES.pFiles
		binary.LittleEndian.PutUint32(drop[16:], 1)
		for i, u := range units {
			binary.LittleEndian.PutUint16(drop[20+2*i:], u)
		}
		putClipboard(w.hwnd, cfHDrop, drop)
	})
	if got := ask(func(say func(string)) {
		cx.ReadClipboardFiles(func(uris []string) {
			cx.HasClipboardImage(func(has bool) { say(fmt.Sprintf("%v %v", uris, has)) })
		})
	}); !strings.HasSuffix(got, "/a.txt] false") || !strings.HasPrefix(got, "[file:///") {
		t.Errorf("files = %s", got)
	}
	cx.Post(func() { cx.SetClipboard("") })

	if got := ask(func(say func(string)) {
		cx.OpenURL("nsgo-unhandled-scheme-7f3:x", func(ok bool) { say(fmt.Sprint(ok)) })
	}); got != "false" {
		t.Errorf("an unhandled scheme opened: %s", got)
	}

	// The open dialog picks a PNG, scaled down as asked.
	shot := filepath.Join(t.TempDir(), "shot.png")
	big := image.NewRGBA(image.Rect(0, 0, 40, 20))
	var bb bytes.Buffer
	png.Encode(&bb, big)
	os.WriteFile(shot, bb.Bytes(), 0o644)
	cx.Post(func() {
		cx.PickImages(core.PickOptions{MaxDimension: 10}, func(files []core.PickedFile) {
			var parts []string
			for _, f := range files {
				parts = append(parts, fmt.Sprintf("%s %s %v", f.Name, f.MIME, f.Size))
			}
			status <- strings.Join(parts, ",")
		})
	})
	answerFileDialog(t, hwnd, shot)
	select {
	case s := <-status:
		if s != "shot.png image/png {10 5}" {
			t.Errorf("picked %q", s)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("the pick did not answer")
	}

	// The open dialog picks any file as it is; the save dialog copies it
	// where the name typed says.
	notes := filepath.Join(filepath.Dir(shot), "notes.txt")
	os.WriteFile(notes, []byte("notes"), 0o644)
	cx.Post(func() {
		cx.PickFiles(core.PickFilesOptions{Types: []string{".txt"}}, func(files []core.File, err error) {
			var parts []string
			for _, f := range files {
				parts = append(parts, fmt.Sprintf("%s %s %d %v", f.Name, f.MIME, f.Size, f.Path == notes))
			}
			status <- fmt.Sprint(strings.Join(parts, ","), " ", err)
		})
	})
	answerFileDialog(t, hwnd, notes)
	if s := dialogAnswer(t, hwnd, status); s != "notes.txt text/plain 5 true <nil>" {
		t.Errorf("picked %q", s)
	}
	folder := filepath.Join(filepath.Dir(shot), "photos")
	os.Mkdir(folder, 0o755)
	cx.Post(func() {
		cx.PickDirectories(core.PickDirectoriesOptions{}, func(dirs []core.Directory, err error) {
			var parts []string
			for _, d := range dirs {
				parts = append(parts, fmt.Sprintf("%s %v", d.Name, d.Path == folder))
			}
			status <- fmt.Sprint(strings.Join(parts, ","), " ", err)
		})
	})
	answerFolderDialog(t, hwnd, folder, folder)
	if s := dialogAnswer(t, hwnd, status); s != "photos true <nil>" {
		t.Errorf("picked %q", s)
	}
	// Windows 11's Home is not on the file system: it opens the profile, where the dialog must not be already.
	home, _ := os.UserHomeDir()
	cx.Post(func() {
		cx.PickDirectories(core.PickDirectoriesOptions{Start: folder}, func(dirs []core.Directory, err error) {
			var parts []string
			for _, d := range dirs {
				parts = append(parts, fmt.Sprint(strings.EqualFold(d.Path, home)))
			}
			status <- fmt.Sprint(strings.Join(parts, ","), " ", err)
		})
	})
	want := "true <nil>"
	if !answerFolderDialog(t, hwnd, "shell:::"+homeFolder, home) {
		want = " <nil>" // cancelled, as Windows 10 has no Home
	}
	if s := dialogAnswer(t, hwnd, status); s != want {
		t.Errorf("picked Home as %q, want %q", s, want)
	}
	copied := filepath.Join(filepath.Dir(shot), "copy.txt")
	cx.Post(func() {
		cx.SaveFile(core.SaveOptions{Path: notes}, func(saved bool, path string, err error) { status <- fmt.Sprintf("%v %q %v", saved, path, err) })
	})
	answerFileDialog(t, hwnd, copied)
	if s := dialogAnswer(t, hwnd, status); s != fmt.Sprintf("true %q <nil>", copied) {
		t.Errorf("saved %q", s)
	}
	if b, _ := os.ReadFile(copied); string(b) != "notes" {
		t.Errorf("the copy holds %q", b)
	}
	cx.Post(func() {
		cx.SaveFile(core.SaveOptions{Name: "cancelled.txt", Data: []byte("x")}, func(saved bool, path string, err error) { status <- fmt.Sprintf("%v %q %v", saved, path, err) })
	})
	cancelFileDialog(t, hwnd)
	if s := dialogAnswer(t, hwnd, status); s != `false "" <nil>` {
		t.Errorf("a cancelled save answered %q", s)
	}

	// The frame is from the main screen's top left, in the window's
	// pixels; a new height keeps the top edge.
	var scale float64
	onMain(t, hwnd, func(w *window) { scale = w.scale })
	px := func(p float64) int32 { return int32(p*scale + 0.5) }
	cx.Post(func() { cx.SetWindowFrame(core.WindowFrame{X: 100, Y: 120, Move: true, Width: 500, Height: 400}) })
	cx.Post(func() { cx.SetWindowFrame(core.WindowFrame{Height: 300}) })
	cx.Post(func() { cx.SetWindowLevel(core.WindowLevelFloating) })
	deadline := time.Now().Add(3 * time.Second)
	var r rect
	var ex uintptr
	for {
		getWindowRect.Call(hwnd, uintptr(unsafe.Pointer(&r)))
		const gwlExStyle, wsExTopmost = ^uintptr(19), 0x8
		ex, _, _ = getWindowLongProc.Call(hwnd, gwlExStyle)
		if r == (rect{px(100), px(120), px(600), px(420)}) && ex&wsExTopmost != 0 || time.Now().After(deadline) {
			break
		}
		time.Sleep(20 * time.Millisecond)
	}
	if r != (rect{px(100), px(120), px(600), px(420)}) || ex&0x8 == 0 {
		t.Errorf("frame = %+v, ex style %x", r, ex)
	}
	cx.Post(func() { cx.SetWindowLevel(core.WindowLevelNormal) })

	// A window that takes no pointer is layered and transparent to it, and taking it again leaves it neither.
	passing := func(want bool) {
		t.Helper()
		deadline := time.Now().Add(3 * time.Second)
		for {
			ex, _, _ := getWindowLongProc.Call(hwnd, gwlExStyle)
			got := ex&wsExTransparent != 0
			if got == want && (ex&wsExLayered != 0) == want {
				return
			}
			if time.Now().After(deadline) {
				t.Errorf("ex style %x; want the pointer let through %v", ex, want)
				return
			}
			time.Sleep(20 * time.Millisecond)
		}
	}
	cx.Post(func() { cx.SetWindowPointerEvents(core.WindowPointerNone) })
	passing(true)
	cx.Post(func() { cx.SetWindowPointerEvents(core.WindowPointerAuto) })
	passing(false)

	// The menu bar hides until Alt is pressed and released alone.
	menu := func() uintptr {
		var m uintptr
		onMain(t, hwnd, func(*window) { m, _, _ = getMenu.Call(hwnd) })
		return m
	}
	if menu() == 0 {
		t.Error("no menu bar")
	}
	cx.Post(func() { cx.SetMenuBar(core.MenuBarAutoHide) })
	time.Sleep(200 * time.Millisecond)
	if menu() != 0 {
		t.Error("an auto-hiding menu bar shows")
	}
	postMessageW.Call(hwnd, wmSysKeyDown, vkMenu, 1<<29)
	postMessageW.Call(hwnd, wmSysKeyUp, vkMenu, 1<<29|1<<30|1<<31)
	time.Sleep(200 * time.Millisecond)
	if menu() == 0 {
		t.Error("Alt did not show the menu bar")
	}
	postMessageW.Call(hwnd, wmSysKeyDown, vkMenu, 1<<29)
	postMessageW.Call(hwnd, wmSysKeyUp, vkMenu, 1<<29|1<<30|1<<31)
	time.Sleep(200 * time.Millisecond)
	if menu() != 0 {
		t.Error("Alt did not hide the menu bar again")
	}

	// A context menu tracks until it ends, then reports it closed.
	cx.Post(func() {
		cx.PopupMenu([]core.MenuItem{{Label: "Copy", OnSelect: func() {}}}, core.Point{X: 20, Y: 20},
			func() { status <- "closed" })
	})
	deadline = time.Now().Add(3 * time.Second)
	for {
		if m, _, _ := findWindowExW.Call(0, 0, uintptr(unsafe.Pointer(wide("#32768"))), 0); m != 0 {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("no context menu showed")
		}
		time.Sleep(20 * time.Millisecond)
	}
	onMain(t, hwnd, func(*window) { endMenu.Call() })
	select {
	case s := <-status:
		if s != "closed" {
			t.Errorf("status = %s", s)
		}
	case <-time.After(3 * time.Second):
		t.Error("the context menu did not report closing")
	}

	// A forced dark appearance darkens the title bar.
	darkBar := func() int32 {
		var on int32
		onMain(t, hwnd, func(*window) {
			dwmGetWindowAttribute.Call(hwnd, dwmwaUseImmersiveDarkMode, uintptr(unsafe.Pointer(&on)), 4)
		})
		return on
	}
	for _, a := range []core.Appearance{core.AppearanceDark, core.AppearanceLight} {
		cx.Post(func() { cx.SetAppearance(a) })
		time.Sleep(200 * time.Millisecond)
		if got, want := darkBar(), int32(boolArg(a == core.AppearanceDark)); got != want {
			t.Errorf("appearance %v: dark title bar = %d", a, got)
		}
	}
	cx.Post(func() { cx.SetAppearance(core.AppearanceSystem) })

	if got := ask(func(say func(string)) {
		v := cx.Env().OSVersion()
		say(fmt.Sprintf("%v", v.Major >= 10))
	}); got != "true" {
		t.Errorf("OS version = %s", got)
	}

	cx.Post(cx.Quit)
	select {
	case <-rt.done:
	case <-time.After(5 * time.Second):
		t.Fatal("Quit did not return from Run")
	}
}

// TestCaptionButtonsAndMaterialFollowTheApp hides the caption buttons of
// a hidden title bar and shows them again, and changes the backdrop of a
// window started with a material, where Windows draws one.
func TestCaptionButtonsAndMaterialFollowTheApp(t *testing.T) {
	if testing.Short() {
		t.Skip("opens a window")
	}
	title := "nsgo-native-chrome"
	var cx *core.Scope
	app := func(c *core.Scope) core.Node {
		cx = c
		c.SetTitleBar(core.TitleBarHidden, 40)
		return core.View{}
	}
	rt := startRunThread(t, app, Options{Title: title, Width: 360, Height: 240, Material: driver.WindowMaterialMica})
	hwnd := waitForWindow(t, title, rt.done)
	if hwnd == 0 {
		return
	}
	rt.setHWND(hwnd)
	// until polls the window's thread until check holds.
	until := func(what string, check func(w *window) bool) {
		t.Helper()
		for deadline := time.Now().Add(3 * time.Second); ; {
			ok := false
			onMain(t, hwnd, func(w *window) { ok = check(w) })
			if ok {
				return
			}
			if time.Now().After(deadline) {
				t.Fatalf("%s did not happen", what)
			}
			time.Sleep(20 * time.Millisecond)
		}
	}
	var width driver.Points
	onMain(t, hwnd, func(w *window) {
		var client rect
		getClientRect.Call(w.hwnd, uintptr(unsafe.Pointer(&client)))
		width = w.point(client.Right, 0).X
	})
	closeButton := driver.Point{X: width - captionMargin - captionButtonSize/2, Y: 20}
	until("the hidden title bar", func(w *window) bool {
		return w.titleBarArea() == driver.Edges{Top: 40, Right: captionRight} && w.captionAt(closeButton) == htClose
	})
	cx.Post(func() { cx.SetWindowControls(core.WindowControls{Hidden: true}) })
	until("hiding the caption buttons", func(w *window) bool {
		return w.titleBarArea() == driver.Edges{Top: 40} && w.captionAt(closeButton) == 0 && w.env.TitleBar.Right == 0
	})
	cx.Post(func() { cx.SetWindowControls(core.WindowControls{}) })
	until("showing them again", func(w *window) bool { return w.captionAt(closeButton) == htClose })
	// An offset moves them in from the right edge, and the area they keep with them.
	cx.Post(func() { cx.SetWindowControls(core.WindowControls{Offset: core.Point{X: 9, Y: 2}}) })
	until("moving the caption buttons", func(w *window) bool {
		return w.titleBarArea() == driver.Edges{Top: 40, Right: captionRight + 9} && w.env.TitleBar.Right == captionRight+9 &&
			w.captionAt(driver.Point{X: closeButton.X - 9, Y: 20}) == htClose && w.captionAt(driver.Point{X: width - captionMargin - 4, Y: 20}) == 0
	})
	cx.Post(func() {
		cx.SetWindowControls(core.WindowControls{Style: core.WindowControlsSystem, Offset: core.Point{X: 9, Y: 6}})
	})
	until("moving the system caption buttons", func(w *window) bool {
		movedClose := width - 9 - systemCaptionButtonWidth/2
		return w.titleBarArea() == driver.Edges{Top: 40, Right: 3*systemCaptionButtonWidth + 9} &&
			w.captionAt(driver.Point{X: movedClose, Y: 7}) == htClose && w.captionAt(driver.Point{X: movedClose, Y: 33}) == htClose &&
			w.captionAt(driver.Point{X: movedClose, Y: 5}) == 0 && w.captionAt(driver.Point{X: movedClose, Y: 35}) == 0 &&
			w.captionAt(driver.Point{X: width - 4, Y: 20}) == 0
	})
	cx.Post(func() { cx.SetWindowControls(core.WindowControls{Style: core.WindowControlsSystem}) })
	systemClose := driver.Point{X: width - systemCaptionButtonWidth/2, Y: 20}
	until("the Windows system caption buttons", func(w *window) bool {
		return w.titleBarArea() == driver.Edges{Top: 40, Right: 3 * systemCaptionButtonWidth} && w.captionAt(systemClose) == htClose
	})
	// A hovered system close button fills the bar's height and stops at its bottom. A session with no desktop copies the window black, which leaves the fill unchecked.
	var closeX, middle, inside, below int32
	onMain(t, hwnd, func(w *window) {
		closeX, middle, inside, below = w.px(width-systemCaptionButtonWidth/2), w.px(20), w.px(40)-2, w.px(40)+2
		w.setHover(htClose)
	})
	red := func(y int32) bool {
		r, g, b, ok := windowPixel(hwnd, closeX, y)
		return ok && r > 0xc0 && g < 0x60 && b < 0x60
	}
	shown := false
	for deadline := time.Now().Add(time.Second); !shown && time.Now().Before(deadline); time.Sleep(20 * time.Millisecond) {
		shown = red(middle)
	}
	switch {
	case !shown:
		t.Log("the window's copy shows no hovered close button: its fill is not checked")
	case !red(inside):
		t.Error("the hovered system close button does not fill the bottom of the title bar")
	case red(below):
		t.Error("the hovered system close button's fill reaches below the title bar")
	}
	onMain(t, hwnd, func(w *window) { w.setHover(0) })

	backdrops := false
	onMain(t, hwnd, func(w *window) { backdrops = w.material == driver.WindowMaterialMica })
	if !backdrops {
		t.Log("no system backdrop on this Windows: the material stays off")
	} else {
		cx.Post(func() { cx.SetWindowMaterial(core.WindowMaterialAcrylic) })
		until("Acrylic", func(w *window) bool {
			return w.backdrop == backdropAcrylic && w.env.WindowMaterial == driver.WindowMaterialAcrylic
		})
		cx.Post(func() { cx.SetWindowMaterial(core.WindowMaterialNone) })
		until("an opaque window", func(w *window) bool {
			return w.backdrop == backdropNone && w.env.WindowMaterial == driver.WindowMaterialNone
		})
		cx.Post(func() { cx.SetWindowMaterial(core.WindowMaterialTabbed) })
		until("Mica Alt", func(w *window) bool { return w.backdrop == backdropMicaAlt })
		var before rect
		onMain(t, hwnd, func(w *window) { getWindowRect.Call(w.hwnd, uintptr(unsafe.Pointer(&before))) })
		cx.Post(func() { cx.SetAppearance(core.AppearanceDark) })
		until("dark appearance on material", func(w *window) bool {
			return w.shownDark() && w.backdrop == backdropMicaAlt && w.material == driver.WindowMaterialTabbed
		})
		cx.Post(func() { cx.SetAppearance(core.AppearanceLight) })
		until("light appearance on material", func(w *window) bool {
			return !w.shownDark() && w.backdrop == backdropMicaAlt && w.material == driver.WindowMaterialTabbed
		})
		cx.Post(func() { cx.SetAppearance(core.AppearanceSystem) })
		until("system appearance on material", func(w *window) bool {
			return w.appearance == driver.AppearanceSystem && w.backdrop == backdropMicaAlt
		})
		onMain(t, hwnd, func(w *window) {
			var after rect
			getWindowRect.Call(w.hwnd, uintptr(unsafe.Pointer(&after)))
			if after != before {
				t.Errorf("material appearance refresh moved or resized window: got %+v, want %+v", after, before)
			}
		})
	}
	cx.Post(cx.Quit)
	select {
	case <-rt.done:
	case <-time.After(5 * time.Second):
		t.Fatal("Quit did not return from Run")
	}
}

// TestPickersAnswerEveryFileChosen names many files in the open dialog: the app gets them all, however long their names together, or the limit it asked for and how many there were (#7686).
func TestPickersAnswerEveryFileChosen(t *testing.T) {
	if testing.Short() {
		t.Skip("opens a window")
	}
	const title = "nsgo-pick-many"
	scopes := make(chan *core.Scope, 1)
	rt := startRunThread(t, func(cx *core.Scope) core.Node {
		scopes <- cx
		return core.View{}
	}, Options{Title: title, Width: 360, Height: 240})
	hwnd := waitForWindow(t, title, rt.done)
	if hwnd == 0 {
		return
	}
	rt.setHWND(hwnd)
	var cx *core.Scope
	select {
	case cx = <-scopes:
	case <-rt.done:
		t.Fatal("the app exited before starting")
	case <-time.After(5 * time.Second):
		t.Fatal("the app did not start")
	}
	rt.setCloser(func() { cx.Post(cx.Quit) })
	status := make(chan string, 1)
	previousAnswers := dialogAnswers
	dialogAnswers = status
	t.Cleanup(func() { dialogAnswers = previousAnswers })

	var shot bytes.Buffer
	png.Encode(&shot, image.NewRGBA(image.Rect(0, 0, 1, 1)))
	// folder makes a folder of count PNGs whose names have length characters, short enough for the shell, whose paths end at 260.
	folder := func(count, length int) string {
		dir := t.TempDir()
		for i := range count {
			name := fmt.Sprintf("%0*d.png", length-len(".png"), i)
			if err := os.WriteFile(filepath.Join(dir, name), shot.Bytes(), 0o644); err != nil {
				t.Fatal(err)
			}
		}
		return dir
	}
	for _, c := range []struct {
		name, dir, want string
		started         bool // the dialog starts in dir, which PickImages cannot ask for
		pick            func(start string, told *int)
	}{
		{"files", folder(150, 12), "150 0 <nil>", true, func(start string, told *int) {
			cx.PickFiles(core.PickFilesOptions{Multiple: true, Start: start, OnOverLimit: func(n int) { *told = n }}, func(files []core.File, err error) {
				status <- fmt.Sprintf("%d %d %v", len(files), *told, err)
			})
		}},
		{"files past a limit", folder(150, 12), "120 150 <nil>", true, func(start string, told *int) {
			cx.PickFiles(core.PickFilesOptions{Multiple: true, Limit: 120, Start: start, OnOverLimit: func(n int) { *told = n }}, func(files []core.File, err error) {
				status <- fmt.Sprintf("%d %d %v", len(files), *told, err)
			})
		}},
		// 500 names of 150 characters, more than 64Ki of them.
		{"images with long names", folder(500, 150), "100 500", false, func(_ string, told *int) {
			cx.PickImages(core.PickOptions{Multiple: true, OnOverLimit: func(n int) { *told = n }}, func(files []core.PickedFile) {
				status <- fmt.Sprintf("%d %d", len(files), *told)
			})
		}},
	} {
		cx.Post(func() { c.pick(c.dir, new(int)) })
		chooseAll(t, hwnd, c.dir, c.started)
		if got := dialogAnswer(t, hwnd, status); got != c.want {
			t.Errorf("%s answered %q, want %q", c.name, got, c.want)
		}
	}
}

// chooseAll types the name of every file in dir into the file dialog hwnd shows and presses Open. A dialog that did not start in dir opens it first, as names are looked up in the folder it shows.
func chooseAll(t *testing.T, hwnd uintptr, dir string, started bool) {
	t.Helper()
	const wmSetText, idOK = 0x000C, 1
	dlg, field := fileDialog(t, hwnd)
	if !started {
		sendMessage.Call(field, wmSetText, 0, uintptr(unsafe.Pointer(wide(dir))))
		postMessageW.Call(dlg, wmCommand, idOK, 0)
		// The dialog empties its name field once it has opened the folder.
		for deadline := time.Now().Add(dialogTimeout); windowText(field) != ""; dlg, field = fileDialog(t, hwnd) {
			if time.Now().After(deadline) {
				t.Fatalf("the dialog did not open %s\n%s", dir, dialogDiagnostics(hwnd))
			}
		}
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	var names strings.Builder
	for _, entry := range entries {
		fmt.Fprintf(&names, "%q ", entry.Name())
	}
	sendMessage.Call(field, wmSetText, 0, uintptr(unsafe.Pointer(wide(names.String()))))
	postMessageW.Call(dlg, wmCommand, idOK, 0)
}

func TestSaveDialogStartsInFolder(t *testing.T) {
	if testing.Short() {
		t.Skip("opens a window")
	}
	const title = "nsgo-save-start-folder"
	scopes := make(chan *core.Scope, 1)
	rt := startRunThread(t, func(cx *core.Scope) core.Node {
		scopes <- cx
		return core.View{}
	}, Options{Title: title, Width: 360, Height: 240})
	hwnd := waitForWindow(t, title, rt.done)
	if hwnd == 0 {
		return
	}
	rt.setHWND(hwnd)
	var cx *core.Scope
	select {
	case cx = <-scopes:
	case <-rt.done:
		t.Fatal("the app exited before starting")
	case <-time.After(5 * time.Second):
		t.Fatal("the app did not start")
	}
	rt.setCloser(func() { cx.Post(cx.Quit) })
	status := make(chan string, 1)
	previousAnswers := dialogAnswers
	dialogAnswers = status
	t.Cleanup(func() { dialogAnswers = previousAnswers })
	start := t.TempDir()
	dir, err := filepath.EvalSymlinks(start)
	if err != nil {
		t.Fatal(err)
	}
	// The shell returns the long path even when TEMP uses an 8.3 name.
	refused := filepath.Join(dir, "report.txt")
	path := filepath.Join(dir, "renamed.txt")
	var attempts int
	choices := make(chan string, 4)
	cx.Post(func() {
		cx.SaveFile(core.SaveOptions{Name: "report.txt", Data: []byte("notes"), Start: start, Accept: func(chosen string) error {
			attempts++
			choices <- chosen
			if attempts == 1 {
				if !strings.EqualFold(chosen, refused) {
					t.Errorf("first destination %q, want %q", chosen, refused)
				}
				return fmt.Errorf("the app keeps this name for its reports")
			}
			if !strings.EqualFold(chosen, path) {
				return fmt.Errorf("second destination %q, want %q", chosen, path)
			}
			return nil
		}}, func(saved bool, path string, err error) {
			status <- fmt.Sprintf("%v %q %v (%d attempts)", saved, path, err, attempts)
		})
	})
	dlg, field := fileDialog(t, hwnd)
	// submit presses OK until the dialog submits want for preflight. The shell drops a press that comes while the dialog still loads its folder, which takes seconds on a loaded runner, and the app ignores one that comes while it checks a name.
	submit := func(want string) {
		t.Helper()
		const idOK = 1
		press := time.NewTicker(500 * time.Millisecond)
		defer press.Stop()
		deadline := time.After(dialogTimeout)
		for {
			select {
			case chosen := <-choices:
				if !strings.EqualFold(chosen, want) {
					t.Fatalf("the dialog chose %q, want %q", chosen, want)
				}
				return
			default:
			}
			postMessageW.Call(dlg, wmCommand, idOK, 0)
			select {
			case chosen := <-choices:
				if !strings.EqualFold(chosen, want) {
					t.Fatalf("the dialog chose %q, want %q", chosen, want)
				}
				return
			case <-press.C:
			case <-deadline:
				t.Fatalf("the native dialog did not submit %q for preflight\n%s", want, dialogDiagnostics(hwnd))
			}
		}
	}
	submit(refused)
	if _, err := os.Stat(refused); !os.IsNotExist(err) {
		t.Fatalf("refusing %q touched the path: %v", refused, err)
	}
	select {
	case got := <-status:
		t.Fatalf("a refusal completed the save before the dialog closed: %s", got)
	default:
	}
	// Edit the filename after the first OnFileOk has returned. Typing
	// through the real edit control lets the shell observe the change.
	// On a loaded runner the dialog may still be setting up its name field,
	// and what is typed then is lost: find the field again and type once more.
	name := filepath.Base(path)
	for deadline := time.Now().Add(dialogTimeout); ; {
		if child, _, _ := findWindowExW.Call(field, 0, uintptr(unsafe.Pointer(wide("Edit"))), 0); child != 0 {
			field = child
		}
		onMain(t, hwnd, func(*window) {
			const emSetSel = 0x00B1
			setFocus.Call(field)
			sendMessage.Call(field, emSetSel, 0, ^uintptr(0))
			for _, character := range utf16.Encode([]rune(name)) {
				sendMessage.Call(field, wmChar, uintptr(character), 1)
			}
		})
		got := windowText(field)
		if got == name {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("the save dialog's name field now reads %q, want %q\n%s", got, name, dialogDiagnostics(hwnd))
		}
		t.Logf("the save dialog's name field reads %q after typing %q; typing again", got, name)
		dlg, field = fileDialog(t, hwnd)
	}
	submit(path)
	select {
	case got := <-status:
		if want := fmt.Sprintf("true %q <nil> (2 attempts)", path); !strings.EqualFold(got, want) {
			t.Fatalf("save = %s, want %s", got, want)
		}
	case <-time.After(dialogTimeout):
		t.Fatal("the save did not answer")
	}
	if text, err := os.ReadFile(path); err != nil || string(text) != "notes" {
		t.Fatalf("saved content = %q, %v", text, err)
	}
}

// putClipboard puts b on the open clipboard of hwnd as format.
func putClipboard(hwnd, format uintptr, b []byte) {
	openClipboard.Call(hwnd)
	defer closeClipboard.Call()
	h, _, _ := globalAlloc.Call(gmemMoveable, uintptr(len(b)))
	p, _, _ := globalLock.Call(h)
	rtlMoveMemory.Call(p, uintptr(unsafe.Pointer(&b[0])), uintptr(len(b)))
	globalUnlock.Call(h)
	setClipboardData.Call(format, h)
}

// dialogTimeout bounds each wait on a native file dialog: showing, taking a press of OK and answering. The shell builds the dialog on the window's thread, which takes half a second on an idle VM but several seconds on a loaded GitHub-hosted runner.
const dialogTimeout = 30 * time.Second

// dialogAnswers is the test's status channel, which an answer that
// comes before its dialog shows reaches.
var dialogAnswers chan string

// windowClass returns the Win32 class name of hwnd.
func windowClass(hwnd uintptr) string {
	if hwnd == 0 {
		return ""
	}
	class := make([]uint16, 128)
	n, _, _ := getClassNameW.Call(hwnd, uintptr(unsafe.Pointer(&class[0])), uintptr(len(class)))
	if n == 0 {
		return ""
	}
	return syscall.UTF16ToString(class[:n])
}

// dialogEditFrom resolves a Win32 control to its Edit handle if it is an Edit
// or a ComboBox containing an Edit child; otherwise it returns 0.
func dialogEditFrom(ctrl uintptr) uintptr {
	if ctrl == 0 {
		return 0
	}
	switch windowClass(ctrl) {
	case "Edit":
		return ctrl
	case "ComboBox":
		if edit, _, _ := findWindowExW.Call(ctrl, 0, uintptr(unsafe.Pointer(wide("Edit"))), 0); edit != 0 {
			return edit
		}
		return ctrl
	default:
		if edit, _, _ := findWindowExW.Call(ctrl, 0, uintptr(unsafe.Pointer(wide("Edit"))), 0); edit != 0 {
			return edit
		}
		return 0
	}
}

// findDialogNameEdit walks dlg's child hierarchy for the filename ComboBox's
// Edit control (Vista+ IFileSaveDialog hosts it under FloatNotifySink ->
// ComboBox -> Edit rather than direct child ID 0x47C).
func findDialogNameEdit(dlg uintptr) uintptr {
	queue := []uintptr{dlg}
	for len(queue) > 0 {
		parent := queue[0]
		queue = queue[1:]
		for child, _, _ := findWindowExW.Call(parent, 0, 0, 0); child != 0; child, _, _ = findWindowExW.Call(parent, child, 0, 0) {
			if windowClass(child) == "ComboBox" {
				if edit, _, _ := findWindowExW.Call(child, 0, uintptr(unsafe.Pointer(wide("Edit"))), 0); edit != 0 {
					return edit
				}
			}
			queue = append(queue, child)
		}
	}
	return 0
}

// fileDialog waits for a native file dialog owned by hwnd and returns it and
// its file name edit field once it shows: the open dialog's control 0x47C, the
// focused Edit/ComboBox, or the filename ComboBox's Edit child inside the save
// dialog (avoiding non-edit controls such as DirectUIHWND while the dialog is
// still loading its folder).
func fileDialog(t *testing.T, hwnd uintptr) (dlg, field uintptr) {
	t.Helper()
	deadline := time.Now().Add(dialogTimeout)
	for {
		dlg, _, _ = findWindowExW.Call(0, 0, uintptr(unsafe.Pointer(wide("#32770"))), 0)
		for dlg != 0 {
			const gwOwner = 4
			if owner, _, _ := getWindowProc.Call(dlg, gwOwner); owner == hwnd {
				break
			}
			dlg, _, _ = findWindowExW.Call(0, dlg, uintptr(unsafe.Pointer(wide("#32770"))), 0)
		}
		if dlg != 0 {
			time.Sleep(500 * time.Millisecond) // the dialog finishes loading its folder
			const fileName = 0x47C
			if ctrl, _, _ := getDlgItem.Call(dlg, fileName); ctrl != 0 {
				field = dialogEditFrom(ctrl)
			}
			if field == 0 {
				thread, _, _ := getWindowThreadProcessID.Call(dlg, 0)
				var info guiThreadInfo
				info.Size = uint32(unsafe.Sizeof(info))
				getGUIThreadInfo.Call(thread, uintptr(unsafe.Pointer(&info)))
				field = dialogEditFrom(info.Focus)
			}
			if field == 0 {
				field = findDialogNameEdit(dlg)
			}
			if field != 0 {
				return dlg, field
			}
		}
		if time.Now().After(deadline) {
			t.Fatalf("no file dialog showed\n%s", dialogDiagnostics(hwnd))
		}
		if len(dialogAnswers) > 0 {
			t.Fatalf("the dialog answered without showing: %s", <-dialogAnswers)
		}
		time.Sleep(50 * time.Millisecond)
	}
}

// guiThreadInfo is GUITHREADINFO.
type guiThreadInfo struct {
	Size, Flags                                 uint32
	Active, Focus, Capture, MenuOwner, MoveSize uintptr
	Caret                                       uintptr
	CaretRect                                   [4]int32
}

// answerFileDialog types path over the name in the dialog hwnd shows and presses OK. WM_SETTEXT only looks the same: the edit does not report it as it reports typing, and the save dialog answers with the name it had.
func answerFileDialog(t *testing.T, hwnd uintptr, path string) {
	t.Helper()
	const idOK = 1
	dlg, field := fileDialog(t, hwnd)
	sendMessage.Call(field, uintptr(emSetSel), 0, ^uintptr(0))
	sendMessage.Call(field, uintptr(emReplaceSel), 0, uintptr(unsafe.Pointer(wide(path))))
	postMessageW.Call(dlg, wmCommand, idOK, 0)
}

// answerFolderDialog opens item, a path or a shell name, in the folder dialog hwnd shows, as a click in its side bar does, waits until the dialog has settled on the folder at path and presses Select Folder. Typing the name instead depends on the Windows version: some refuse a shell name with a message box. It reports false when Windows has no such item.
func answerFolderDialog(t *testing.T, hwnd uintptr, item, path string) bool {
	t.Helper()
	const idOK = 1
	dlg, field := fileDialog(t, hwnd)
	known := true
	onMain(t, hwnd, func(w *window) {
		var folder *comObject
		if hr, _, _ := shCreateItemFromParsingName.Call(uintptr(unsafe.Pointer(wide(item))), 0,
			uintptr(unsafe.Pointer(&iidShellItem)), uintptr(unsafe.Pointer(&folder))); failed(hr) || folder == nil {
			known = false
			return
		}
		defer folder.release()
		if hr := w.folderPick.call(fileDialogSetFolder, folder.ptr()); failed(hr) {
			t.Error(hresultError("open "+item, hr))
		}
	})
	if !known {
		cancelFileDialog(t, hwnd)
		return false
	}
	// The dialog names the folder in its field a moment after opening it, and Home opens another folder in turn: a press before that gets a message box.
	const still = 300 * time.Millisecond
	var was string
	since, deadline := time.Now(), time.Now().Add(dialogTimeout)
	for {
		var open string
		onMain(t, hwnd, func(w *window) {
			var folder *comObject
			if failed(w.folderPick.call(fileDialogGetFolder, uintptr(unsafe.Pointer(&folder)))) || folder == nil {
				return
			}
			defer folder.release()
			open, _ = shellItemPath(folder)
		})
		if now := open + "|" + windowText(field); now != was {
			was, since = now, time.Now()
		}
		if strings.EqualFold(open, path) && time.Since(since) >= still {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("the folder dialog shows %q, want %q\n%s", was, path, dialogDiagnostics(hwnd))
		}
		time.Sleep(20 * time.Millisecond)
	}
	postMessageW.Call(dlg, wmCommand, idOK, 0)
	return true
}

// dialogAnswer is what the app heard from the dialog hwnd showed.
func dialogAnswer(t *testing.T, hwnd uintptr, status <-chan string) string {
	t.Helper()
	select {
	case s := <-status:
		return s
	case <-time.After(dialogTimeout):
		t.Fatalf("the dialog did not answer\n%s", dialogDiagnostics(hwnd))
		return ""
	}
}

// cancelFileDialog presses Cancel in the dialog hwnd shows.
func cancelFileDialog(t *testing.T, hwnd uintptr) {
	t.Helper()
	const idCancel = 2
	dlg, _ := fileDialog(t, hwnd)
	postMessageW.Call(dlg, wmCommand, idCancel, 0)
}

// dialogDiagnostics describes, for a dialog that did not show or answer, whether hwnd's thread answers messages, which window has the foreground, this process's top-level windows and the goroutines showing a dialog.
func dialogDiagnostics(hwnd uintptr) string {
	var b strings.Builder
	var result uintptr
	const smtoAbortIfHung = 0x2
	answered, _, _ := sendMessageTimeoutW.Call(hwnd, 0, 0, 0, smtoAbortIfHung, 2000, uintptr(unsafe.Pointer(&result)))
	fmt.Fprintf(&b, "the owner's thread answers: %v\n", answered != 0)
	foreground, _, _ := getForegroundWindow.Call()
	fmt.Fprintf(&b, "foreground window %#x %q, owner %#x\n", foreground, windowText(foreground), hwnd)
	pid := uint32(os.Getpid())
	for w, _, _ := findWindowExW.Call(0, 0, 0, 0); w != 0; w, _, _ = findWindowExW.Call(0, w, 0, 0) {
		var p uint32
		getWindowThreadProcessID.Call(w, uintptr(unsafe.Pointer(&p)))
		if p != pid {
			continue
		}
		class := make([]uint16, 128)
		getClassNameW.Call(w, uintptr(unsafe.Pointer(&class[0])), uintptr(len(class)))
		const gwOwner = 4
		owner, _, _ := getWindowProc.Call(w, gwOwner)
		visible, _, _ := isWindowVisible.Call(w)
		fmt.Fprintf(&b, "window %#x class %q title %q owner %#x visible %v\n", w, syscall.UTF16ToString(class), windowText(w), owner, visible != 0)
	}
	stacks := make([]byte, 1<<20)
	stacks = stacks[:runtime.Stack(stacks, true)]
	for g := range strings.SplitSeq(string(stacks), "\n\n") {
		if strings.Contains(g, "Dialog(") {
			b.WriteString(g)
			b.WriteString("\n\n")
		}
	}
	return b.String()
}
