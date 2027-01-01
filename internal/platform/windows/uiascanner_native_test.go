//go:build windows

package windows

import (
	"testing"
	"time"
	"unsafe"

	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/desktop/locales"
	"github.com/nsgo-dev/nsgo/internal/driver"
)

// stubCamera stands a camera without frames in for the machine's until the test ends.
func stubCamera(t *testing.T) {
	origAvail, origPerm, origStart := scanCameraAvailable, scanPermissionState, scanStartCapture
	t.Cleanup(func() { scanCameraAvailable, scanPermissionState, scanStartCapture = origAvail, origPerm, origStart })
	scanCameraAvailable = func() bool { return true }
	scanPermissionState = func(string) (int, bool) { return driver.PermissionGranted, false }
	scanStartCapture = func(*shownScanner) {}
}

// showCameraFrame shows a gray frame in the camera's card, as onFrameArrived does.
func showCameraFrame(t *testing.T, hwnd uintptr) {
	t.Helper()
	onMain(t, hwnd, func(w *window) {
		sc := w.scanner
		pix := make([]byte, 64*48*4)
		for i := range pix {
			pix[i] = 0x80
		}
		sc.frameMu.Lock()
		sc.framePix, sc.frameW, sc.frameH = pix, 64, 48
		sc.frameSeq++
		sc.frameMu.Unlock()
		sc.showFrame()
	})
}

// TestUIACamera reads the code scanner and TakePhoto's camera as Narrator does, with a camera that is not there: while one shows, a dialog with its buttons is all the window has, the focus is on the button Return presses and moves with Tab and SetFocus, and Invoke cancels or takes the photo, which it does only once a frame shows. Once it closes, the views are back and the focus is on the one that had it, a button or a field.
func TestUIACamera(t *testing.T) {
	if testing.Short() {
		t.Skip("opens a window")
	}
	stubCamera(t)
	const title = "nsgo-uia-camera"
	hwnd := startApp(t, title, func(cx *core.Scope) core.Node {
		cx.OnKeyWith("mod+s", core.KeyOptions{When: core.KeyAlways}, func() {
			cx.ScanCode(core.ScanOptions{}, func(code *core.ScannedCode, err error) {
				if code == nil && err == nil {
					cx.SetTitle(title + "|cancelled")
				}
			})
		})
		cx.OnKeyWith("mod+p", core.KeyOptions{When: core.KeyAlways}, func() {
			cx.TakePhoto(core.PhotoOptions{}, func(photo *core.PickedFile, err error) {
				if photo != nil && err == nil {
					cx.SetTitle(title + "|photo")
				}
			})
		})
		box := core.Style{Width: core.Pt(120), Height: core.Pt(24)}
		return core.View{Style: core.Style{FlexGrow: 1}, Children: []core.Node{
			core.View{TestID: "under", Role: core.RoleButton, Style: box, Label: "Under", OnPress: func(core.PressEvent) {}},
			core.Input{TestID: "field", Style: box, Placeholder: "Field"},
		}}
	}, 600, 500)
	c := startTreeClient(t, hwnd)
	press := func(key string) {
		t.Helper()
		onMain(t, hwnd, func(w *window) {
			for _, b := range w.keys {
				if b.Key == key {
					w.engine.Dispatch(driver.Event{Kind: driver.EventKey, Count: b.ID})
				}
			}
		})
	}
	focus := func(id string) {
		t.Helper()
		onMain(t, hwnd, func(w *window) {
			for _, v := range w.views {
				if v != nil && !v.deleted && v.viewProps().TestID == id {
					w.focusView(v)
				}
			}
		})
	}
	gone := func(shown []clientElement) {
		t.Helper()
		c.do(func() {
			for _, e := range shown {
				if _, hr := clientProperty(e.el, propName); uint32(hr) != uiaElementGone {
					t.Errorf("the closed camera's %q answers %#x, want the element gone", e.text, uint32(hr))
				}
			}
		})
	}
	var cancel, scan, photo string
	onMain(t, hwnd, func(w *window) {
		msgs := locales.In(w.language)
		cancel, scan, photo = scanCancelLabel(w.language), msgs.ScanCode(), msgs.TakePhoto()
	})

	focus("under")
	views := []string{"50000 Under focused", "50004 Field"}
	c.waitForTree(views...)
	c.waitForFocus("Under")
	c.structure.take()
	press("mod+s")
	shown := c.waitForTree("50032 "+scan+" dialog", "50000 "+cancel+" focused")
	c.waitForStructureChange()
	c.waitForFocus(cancel)
	onMain(t, hwnd, func(w *window) {
		at := func(r rectF) *uiaElement {
			p := w.screenRect(driver.Bounds{Origin: driver.Point{X: driver.Points((r.left + r.right) / 2), Y: driver.Points((r.top + r.bottom) / 2)}})
			return w.fromPoint(p.left, p.top)
		}
		if e := at(w.scanner.cancelBtn); e == nil || e.dialogButton() != scanCancelButton {
			t.Errorf("the element at Cancel is %+v", e)
		}
		if e := at(w.scanner.preview); e == nil || e.part != 0 || e.dialog == nil {
			t.Errorf("the element at the preview is %+v, want the dialog", e)
		}
		if e := at(rectF{2, 2, 4, 4}); e != nil {
			t.Error("a view under the camera is at its point")
		}
	})
	if hr := c.invoke(shown[1]); failed(hr) {
		t.Fatal(hresultError("Invoke", hr))
	}
	waitForTitle(t, hwnd, title+"|cancelled", 5*time.Second)
	c.waitForTree(views...)
	c.waitForStructureChange()
	c.waitForFocus("Under")
	gone(shown)

	focus("field")
	views = []string{"50000 Under", "50004 Field focused"}
	c.waitForTree(views...)
	c.waitForFocus("Field")
	press("mod+p")
	shown = c.waitForTree("50032 "+photo+" dialog", "50000 "+cancel, "50000 "+photo+" focused disabled")
	c.waitForFocus(photo)
	c.invoke(shown[2]) // nothing to take yet
	onMain(t, hwnd, func(w *window) {
		if w.scanner == nil {
			t.Error("the shutter closed the camera before a frame showed")
		}
	})
	showCameraFrame(t, hwnd)
	showCameraFrame(t, hwnd)
	shown = c.waitForTree("50032 "+photo+" dialog", "50000 "+cancel, "50000 "+photo+" focused")
	for deadline := time.Now().Add(10 * time.Second); len(c.enabled.events()) == 0; time.Sleep(20 * time.Millisecond) {
		if time.Now().After(deadline) {
			t.Fatal("the client did not hear the shutter become enabled")
		}
	}
	if got := c.enabled.events(); got[0] != (propertyEvent{propIsEnabled, "-1"}) {
		t.Errorf("the client heard %v, want the shutter enabled", got)
	}
	postMessageW.Call(hwnd, wmKeyDown, vkTab, 1)
	c.waitForFocus(cancel)
	c.waitForTree("50032 "+photo+" dialog", "50000 "+cancel+" focused", "50000 "+photo)
	c.do(func() {
		if hr := shown[2].el.call(uiaElementSetFocus); failed(hr) {
			t.Error(hresultError("SetFocus", hr))
		}
	})
	c.waitForFocus(photo)
	c.waitForTree("50032 "+photo+" dialog", "50000 "+cancel, "50000 "+photo+" focused")
	if hr := c.invoke(shown[2]); failed(hr) {
		t.Fatal(hresultError("Invoke", hr))
	}
	waitForTitle(t, hwnd, title+"|photo", 5*time.Second)
	c.waitForTree(views...)
	c.waitForFocus("Field")
	gone(shown)

	// The window closes while the camera shows.
	press("mod+p")
	c.waitForTree("50032 "+photo+" dialog", "50000 "+cancel, "50000 "+photo+" focused disabled")
}

// TestCameraFocusIsDrawn draws the photo camera over a white window and checks that the ring is around the button that has the keys, as an alert's is, and leaves the other as the focus moves.
func TestCameraFocusIsDrawn(t *testing.T) {
	if testing.Short() {
		t.Skip("opens a window")
	}
	stubCamera(t)
	hwnd := startApp(t, "nsgo-camera-focus", func(*core.Scope) core.Node {
		return core.View{Style: core.Style{FlexGrow: 1, Background: driver.RGB(0xffffff)}}
	}, 600, 500)
	var ring [2]point // on each button's ring, at the middle of its left side
	var card point    // on the band under the preview, away from the buttons
	band, focused := uint32(0xf3f3f3), uint32(0)
	onMain(t, hwnd, func(w *window) {
		w.EnableCamera()
		w.takePhoto(driver.PickRequest{Limit: 1}, 1)
		var client rect
		getClientRect.Call(hwnd, uintptr(unsafe.Pointer(&client)))
		size := w.point(client.Right, client.Bottom)
		w.scanner.layout(driver.Size{Width: size.X, Height: size.Y})
		for i, r := range []rectF{w.scanner.cancelBtn, w.scanner.shutterBtn} {
			ring[i] = point{int32(float64(r.left-3) * w.scale), int32(float64((r.top+r.bottom)/2) * w.scale)}
		}
		card = point{int32(float64(w.scanner.band.left+20) * w.scale), ring[0].Y}
		if w.env.Dark {
			band, focused = 0x202020, 0xffffff
		}
	})
	if c, ok := waitForPixel(t, hwnd, card.X, card.Y, band, 5*time.Second); !ok {
		t.Fatalf("the camera's card is %06x, want %06x", c, band)
	}
	check := func(on int) {
		t.Helper()
		if c, ok := waitForPixel(t, hwnd, ring[on].X, ring[on].Y, focused, 3*time.Second); !ok {
			t.Errorf("the ring around button %d is %06x, want %06x", on, c, focused)
		}
		if c, ok := waitForPixel(t, hwnd, ring[1-on].X, ring[1-on].Y, focused, 0); ok {
			t.Errorf("button %d, which has no focus, has a ring of %06x", 1-on, c)
		}
	}
	check(scanShutterButton)
	postMessageW.Call(hwnd, wmKeyDown, vkTab, 1)
	check(scanCancelButton)
}
