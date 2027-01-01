//go:build windows

package windows

import (
	"fmt"
	"testing"
	"time"

	"github.com/nsgo-dev/nsgo/core"
)

// A mouse message's MK_CONTROL and MK_SHIFT bits reach move and press events
// when GetKeyState has not caught up with them.
func TestMouseMessageWParamModifiersReachEvents(t *testing.T) {
	if testing.Short() {
		t.Skip("opens a window")
	}
	title := "nsgo-mouse-modifiers"
	app := func(cx *core.Scope) core.Node {
		log := core.NewSignal(cx, "")
		cx.Effect(func() { cx.SetTitle(fmt.Sprintf("%s|%s|", title, log.Get())) })
		return core.View{Children: []core.Node{
			core.View{TestID: "target", Style: core.Style{Width: core.Pt(300), Height: core.Pt(120)},
				OnMouseMove: func(e core.MouseEvent) {
					log.Set(fmt.Sprintf("move c=%v s=%v", e.Modifiers.Control, e.Modifiers.Shift))
				},
				OnPressDown: func(e core.PressEvent) {
					log.Set(fmt.Sprintf("down c=%v s=%v", e.Modifiers.Control, e.Modifiers.Shift))
				}},
		}}
	}
	hwnd := startApp(t, title, app, 320, 140)
	waitForTitle(t, hwnd, title+"||", 5*time.Second)
	at := uintptr(uint32(40) | uint32(40)<<16)
	postMessageW.Call(hwnd, wmMouseMove, winMKControl|winMKShift, at)
	waitForTitle(t, hwnd, title+"|move c=true s=true|", 5*time.Second)
	postMessageW.Call(hwnd, wmLButtonDown, winMKLButton|winMKControl|winMKShift, at)
	waitForTitle(t, hwnd, title+"|down c=true s=true|", 5*time.Second)
	postMessageW.Call(hwnd, wmLButtonUp, winMKControl|winMKShift, at)
}

// Standalone modifier presses reach core.KeyHeld while a text field holds
// the keyboard focus.
func TestStandaloneModifiersReachHeldKeysWhileEditing(t *testing.T) {
	if testing.Short() {
		t.Skip("opens a window")
	}
	title := "nsgo-modifier-editing"
	app := func(cx *core.Scope) core.Node {
		cx.Effect(func() { cx.SetTitle(fmt.Sprintf("%s|%v|", title, core.KeyHeld(cx, "mod"))) })
		return core.View{Children: []core.Node{
			core.Input{TestID: "field", Style: core.Style{Width: core.Pt(200), Height: core.Pt(30)}},
		}}
	}
	hwnd := startApp(t, title, app, 320, 140)
	waitForTitle(t, hwnd, title+"|false|", 5*time.Second)
	onMain(t, hwnd, func(w *window) {
		if in := inputField(w, "field"); in != nil {
			w.setFocus(in)
		}
		if !w.editing() {
			t.Fatal("the field did not take the editing focus")
		}
	})
	const scanLeftControl = 0x1d
	postMessageW.Call(hwnd, wmKeyDown, vkControl, 1|scanLeftControl<<16)
	waitForTitle(t, hwnd, title+"|true|", 5*time.Second)
	postMessageW.Call(hwnd, wmKeyUp, vkControl, 1|scanLeftControl<<16|1<<30|1<<31)
	waitForTitle(t, hwnd, title+"|false|", 5*time.Second)
}
