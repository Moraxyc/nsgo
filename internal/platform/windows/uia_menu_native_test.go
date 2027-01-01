//go:build windows

package windows

import (
	"fmt"
	"runtime"
	"testing"
	"time"
	"unsafe"

	"github.com/nsgo-dev/nsgo/core"
)

// TestUIAShowContextMenu asks elements for their context menus as a screen reader does, with IUIAutomationElement3::ShowContextMenu: the nearest view around one that listens hears it, a field its own, and an element without one or a disabled canvas node refuses (#5752).
func TestUIAShowContextMenu(t *testing.T) {
	if testing.Short() {
		t.Skip("opens a window")
	}
	const title = "nsgo-uia-menu"
	hwnd := startApp(t, title, func(cx *core.Scope) core.Node {
		log := core.NewSignal(cx, "")
		cx.Effect(func() { cx.SetTitle(title + log.Get()) })
		menu := func(name string) func(core.ContextMenuEvent) {
			return func(e core.ContextMenuEvent) {
				log.Update(func(s string) string {
					return s + fmt.Sprintf("|%s %v,%v %v", name, e.PagePosition.X, e.PagePosition.Y, e.Keyboard)
				})
			}
		}
		box := core.Style{Width: core.Pt(100), Height: core.Pt(30)}
		return core.View{Children: []core.Node{
			core.View{OnContextMenu: menu("card"), Children: []core.Node{
				core.Text{TestID: "text", Content: "Title", Style: box},
				core.Canvas{Style: box, Draw: func(d *core.Drawing, _ core.Size) {
					d.Node(core.CanvasNode{ID: "bar", TestID: "bar", Role: core.RoleImage, Label: "Bar", Bounds: core.Bounds{Origin: core.Point{X: 40, Y: 10}, Size: core.Size{Width: 20, Height: 10}}})
					d.Node(core.CanvasNode{ID: "off", TestID: "off", Role: core.RoleButton, Label: "Off", Disabled: true, Bounds: core.Bounds{Origin: core.Point{X: 70, Y: 10}, Size: core.Size{Width: 20, Height: 10}}})
				}},
			}},
			core.View{TestID: "bare", Role: core.RoleButton, Label: "Bare", Style: box, OnPress: func(core.PressEvent) {}},
			core.Input{TestID: "field", Style: box, OnContextMenu: func(core.ContextMenuEvent) { log.Update(func(s string) string { return s + "|field" }) }},
		}}
	}, 200, 200)
	waitForTitle(t, hwnd, title, 5*time.Second)
	want := title
	for _, step := range []struct{ id, hears string }{{"text", "card 1,29 true"}, {"bar", "card 41,49 true"}, {"off", ""}, {"bare", ""}, {"field", "field"}} {
		result := make(chan error, 1)
		go func() { result <- showContextMenu(hwnd, step.id) }()
		select {
		case err := <-result:
			if (err == nil) != (step.hears != "") {
				t.Errorf("%s: ShowContextMenu: %v", step.id, err)
			}
		case <-time.After(uiaClientSetup):
			t.Fatal("the client did not return")
		}
		if step.hears != "" {
			want += "|" + step.hears
		}
		waitForTitle(t, hwnd, want, 5*time.Second)
	}
}

// showContextMenu calls ShowContextMenu on the element of the window whose automation ID is id.
func showContextMenu(hwnd uintptr, id string) error {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	coInitializeEx.Call(0, 0) // COINIT_MULTITHREADED
	defer coUninitialize.Call()
	var automation, root, condition, all *comObject
	defer releaseAll(&all, &condition, &root, &automation)
	if hr, _, _ := coCreateInstance.Call(uintptr(unsafe.Pointer(&clsidCUIAutomation8)), 0, clsctxInprocServer,
		uintptr(unsafe.Pointer(&iidUIAutomation)), uintptr(unsafe.Pointer(&automation))); failed(hr) {
		return hresultError("CoCreateInstance(CUIAutomation8)", hr)
	}
	if hr := automation.call(uiaElementFromHandle, hwnd, uintptr(unsafe.Pointer(&root))); failed(hr) || root == nil {
		return hresultError("ElementFromHandle", hr)
	}
	if hr := automation.call(uiaCreateTrueCondition, uintptr(unsafe.Pointer(&condition))); failed(hr) {
		return hresultError("CreateTrueCondition", hr)
	}
	if hr := root.call(uiaElementFindAll, treeScopeDescendants, condition.ptr(), uintptr(unsafe.Pointer(&all))); failed(hr) || all == nil {
		return hresultError("FindAll", hr)
	}
	iid := parseGUID("8471df34-aee0-4a01-a7de-7db9af12c296") // IUIAutomationElement3
	const queryInterface, showContextMenu = 0, 91
	var n int32
	all.call(uiaArrayLength, uintptr(unsafe.Pointer(&n)))
	for i := range n {
		var e *comObject
		if hr := all.call(uiaArrayGetElement, uintptr(i), uintptr(unsafe.Pointer(&e))); failed(hr) || e == nil {
			continue
		}
		value, _ := clientProperty(e, propAutomationID)
		if s, _ := value.(string); s != id {
			releaseAll(&e)
			continue
		}
		var e3 *comObject
		hr := e.call(queryInterface, uintptr(unsafe.Pointer(&iid)), uintptr(unsafe.Pointer(&e3)))
		releaseAll(&e)
		if failed(hr) || e3 == nil {
			return hresultError("QueryInterface(IUIAutomationElement3)", hr)
		}
		defer releaseAll(&e3)
		if hr := e3.call(showContextMenu); failed(hr) {
			return hresultError("ShowContextMenu", hr)
		}
		return nil
	}
	return fmt.Errorf("no element %q among %d", id, n)
}
