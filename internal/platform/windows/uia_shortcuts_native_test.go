//go:build windows

package windows

import (
	"runtime"
	"testing"
	"time"
	"unsafe"

	"github.com/nsgo-dev/nsgo/core"
)

// TestUIAAcceleratorKey reads, as Narrator and NVDA do, the accelerator key of a view with KeyShortcuts, and that of one with none, which has neither it nor an access key.
func TestUIAAcceleratorKey(t *testing.T) {
	if testing.Short() {
		t.Skip("opens a window")
	}
	const title = "nsgo-uia-accelerator"
	box := core.Style{Width: core.Pt(100), Height: core.Pt(24)}
	hwnd := startApp(t, title, func(*core.Scope) core.Node {
		return core.View{Children: []core.Node{
			core.View{TestID: "digit", Role: core.RoleButton, Label: "Fountain square", Style: box, KeyShortcuts: "3"},
			core.View{TestID: "chord", Role: core.RoleButton, Label: "Search", Style: box, KeyShortcuts: "mod+k meta+up"},
			core.View{TestID: "none", Role: core.RoleButton, Label: "Plain", Style: box},
		}}
	}, 200, 150)
	type read struct{ accelerator, access string }
	got, failure := map[string]read{}, make(chan error, 1)
	go func() {
		runtime.LockOSThread()
		defer runtime.UnlockOSThread()
		coInitializeEx.Call(0, 0) // COINIT_MULTITHREADED
		defer coUninitialize.Call()
		var automation, root, condition, all *comObject
		defer releaseAll(&all, &condition, &root, &automation)
		if hr, _, _ := coCreateInstance.Call(uintptr(unsafe.Pointer(&clsidCUIAutomation)), 0, clsctxInprocServer,
			uintptr(unsafe.Pointer(&iidUIAutomation)), uintptr(unsafe.Pointer(&automation))); failed(hr) {
			failure <- hresultError("CoCreateInstance(CUIAutomation)", hr)
			return
		}
		if hr := automation.call(uiaElementFromHandle, hwnd, uintptr(unsafe.Pointer(&root))); failed(hr) || root == nil {
			failure <- hresultError("ElementFromHandle", hr)
			return
		}
		if hr := automation.call(uiaCreateTrueCondition, uintptr(unsafe.Pointer(&condition))); failed(hr) {
			failure <- hresultError("CreateTrueCondition", hr)
			return
		}
		if hr := root.call(uiaElementFindAll, treeScopeDescendants, condition.ptr(), uintptr(unsafe.Pointer(&all))); failed(hr) || all == nil {
			failure <- hresultError("FindAll", hr)
			return
		}
		var n int32
		all.call(uiaArrayLength, uintptr(unsafe.Pointer(&n)))
		const propAccessKey = 30007
		for i := range n {
			var e *comObject
			if hr := all.call(uiaArrayGetElement, uintptr(i), uintptr(unsafe.Pointer(&e))); failed(hr) || e == nil {
				continue
			}
			text := func(property uintptr) string {
				value, _ := clientProperty(e, property)
				s, _ := value.(string)
				return s
			}
			got[text(propAutomationID)] = read{text(propAcceleratorKey), text(propAccessKey)}
			releaseAll(&e)
		}
		failure <- nil
	}()
	select {
	case err := <-failure:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(uiaClientSetup):
		t.Fatal("the client did not read the window")
	}
	for id, want := range map[string]read{"digit": {accelerator: "3"}, "chord": {accelerator: "Ctrl+K Win+Up"}, "none": {}} {
		if r, ok := got[id]; !ok || r != want {
			t.Errorf("%s: %+v (found %v), want %+v", id, r, ok, want)
		}
	}
}
