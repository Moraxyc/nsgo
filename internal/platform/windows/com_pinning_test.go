//go:build windows

package windows

import (
	"runtime"
	"slices"
	"testing"
	"unsafe"
	"weak"

	"github.com/nsgo-dev/nsgo/internal/driver"
)

func churnAndGC() {
	for range 4 {
		junk := make([][]byte, 64)
		for i := range junk {
			junk[i] = make([]byte, 4096)
			junk[i][0] = byte(i)
		}
		runtime.KeepAlive(junk)
		runtime.GC()
	}
}

func uiaPinCount() int {
	uiaElementsMu.Lock()
	defer uiaElementsMu.Unlock()
	return len(uiaElements)
}

func dropTargetPinCount() int {
	dropTargetsMu.Lock()
	defer dropTargetsMu.Unlock()
	return len(dropTargets)
}

func toastFactoryPinCount() int {
	toastFactories.Lock()
	defer toastFactories.Unlock()
	return len(toastFactories.items)
}

func TestUIAElementPinnedAcrossForgetPartsAndGC(t *testing.T) {
	origDisconnect := disconnectUIAProvider
	var disconnected []*uiaElement
	disconnectUIAProvider = func(e *uiaElement) {
		disconnected = append(disconnected, e)
	}
	defer func() { disconnectUIAProvider = origDisconnect }()

	v := &view{
		id:      2,
		kind:    driver.KindCanvas,
		drawing: &driver.Drawing{Nodes: make([]driver.CanvasNode, 2)},
	}
	w := &window{hwnd: 1, views: []*view{nil, nil, v}}

	var wp weak.Pointer[uiaElement]
	func() {
		e := w.element(2, 1)
		if refs := uiaAddRef(&e.simple); refs != 1 {
			t.Fatalf("uiaAddRef = %d, want 1", refs)
		}
		wp = weak.Make(e)
		w.forgetParts(2, 0, 2)
		if w.uia[uiaKey(2, 1)] != nil {
			t.Fatal("forgetParts left provider in w.uia")
		}
		if !e.disconnected.Load() {
			t.Fatal("forgetParts did not mark provider disconnected")
		}
	}()

	if len(disconnected) != 1 {
		t.Fatalf("disconnected %d providers, want 1", len(disconnected))
	}
	// Clear slice holding the strong reference before GC.
	disconnected = nil

	churnAndGC()

	if got := uiaPinCount(); got != 1 {
		t.Fatalf("uiaElements pin count = %d while COM ref held, want 1", got)
	}

	func() {
		e := wp.Value()
		if e == nil {
			t.Fatal("uiaElement collected while COM refcount > 0")
		}
		var out unsafe.Pointer
		if hr := uiaQueryInterface(&e.simple, &iidRawElementProviderFragment, &out); hr != sOK || out == nil {
			t.Fatalf("QueryInterface(Fragment) = %#x, out=%v", hr, out)
		}
		frag := (*uiaIface)(out)
		if refs := uiaRelease(frag); refs != 1 {
			t.Fatalf("first Release = %d, want 1", refs)
		}
		if got := uiaPinCount(); got != 1 {
			t.Fatalf("uiaElements pin count = %d after intermediate Release, want 1", got)
		}
		if refs := uiaRelease(&e.simple); refs != 0 {
			t.Fatalf("final Release = %d, want 0", refs)
		}
	}()

	if got := uiaPinCount(); got != 0 {
		t.Fatalf("uiaElements leaked %d entries after final Release", got)
	}
	churnAndGC()
	if wp.Value() != nil {
		t.Fatal("uiaElement remained reachable after final Release")
	}
}

func TestUIAForgetUIADisconnectsRootLastAndKeepsPinned(t *testing.T) {
	origDisconnect := disconnectUIAProvider
	var keys []uint64
	disconnectUIAProvider = func(e *uiaElement) {
		keys = append(keys, uiaKey(e.id, e.part))
	}
	defer func() { disconnectUIAProvider = origDisconnect }()

	v := &view{
		id:      2,
		kind:    driver.KindCanvas,
		drawing: &driver.Drawing{Nodes: make([]driver.CanvasNode, 1)},
	}
	w := &window{hwnd: 1, views: []*view{nil, nil, v}}

	var wp weak.Pointer[uiaElement]
	func() {
		root := w.element(0, 0)
		_ = w.element(2, 0)
		_ = w.element(2, 1)
		uiaAddRef(&root.simple)
		wp = weak.Make(root)
		w.forgetUIA()
		if w.uia != nil {
			t.Fatal("forgetUIA did not clear w.uia")
		}
	}()

	if len(keys) != 3 {
		t.Fatalf("disconnected %d keys (%v), want 3", len(keys), keys)
	}
	if keys[len(keys)-1] != uiaKey(0, 0) {
		t.Fatalf("root provider was not disconnected last: order = %v", keys)
	}

	churnAndGC()

	func() {
		root := wp.Value()
		if root == nil {
			t.Fatal("root uiaElement collected while COM refcount > 0")
		}
		if _, alive := root.alive(); alive {
			t.Fatal("disconnected root uiaElement still reports alive")
		}
		var out unsafe.Pointer
		if hr := uiaQueryInterface(&root.simple, &iidRawElementProviderFragRoot, &out); hr != sOK || out == nil {
			t.Fatalf("QueryInterface(FragmentRoot) = %#x, out=%v", hr, out)
		}
		if refs := uiaRelease((*uiaIface)(out)); refs != 1 {
			t.Fatalf("first Release = %d, want 1", refs)
		}
		if refs := uiaRelease(&root.simple); refs != 0 {
			t.Fatalf("final Release = %d, want 0", refs)
		}
	}()

	if got := uiaPinCount(); got != 0 {
		t.Fatalf("uiaElements leaked %d entries after root final Release", got)
	}
	churnAndGC()
	if wp.Value() != nil {
		t.Fatal("root uiaElement remained reachable after final Release")
	}
}

func TestDropTargetPinnedAcrossRevokeDropAndGC(t *testing.T) {
	origOleInit := callOleInitialize
	origOleUninit := callOleUninitialize
	origReg := callRegisterDragDrop
	origRev := callRevokeDragDrop
	defer func() {
		callOleInitialize = origOleInit
		callOleUninitialize = origOleUninit
		callRegisterDragDrop = origReg
		callRevokeDragDrop = origRev
	}()

	var registered *dropTarget
	callOleInitialize = func() uintptr { return sOK }
	callOleUninitialize = func() {}
	callRegisterDragDrop = func(_, _ uintptr) uintptr {
		// Real RegisterDragDrop calls AddRef on the registered IDropTarget.
		if registered != nil {
			dropAddRef(registered)
		}
		return sOK
	}
	callRevokeDragDrop = func(_ uintptr) uintptr {
		// Real RevokeDragDrop releases the registration reference.
		if registered != nil {
			dropRelease(registered)
			registered = nil
		}
		return sOK
	}

	v := &view{id: 1, events: 1 << driver.EventFileDrop}
	w := &window{hwnd: 1, drops: map[*view]bool{v: true}}

	var wp weak.Pointer[dropTarget]
	func() {
		// Simulate RegisterDragDrop + an active DoDragDrop retaining an extra COM ref.
		tObj := newDropTarget(w)
		registered = tObj
		if hr := callRegisterDragDrop(w.hwnd, uintptr(unsafe.Pointer(tObj))); failed(hr) {
			t.Fatalf("registerDragDrop failed: %#x", hr)
		}
		w.drop = tObj
		dropAddRef(tObj) // active drag holds an extra ref (refs = 3)
		wp = weak.Make(tObj)

		w.revokeDrop() // RevokeDragDrop -> refs=2, Go release -> refs=1
		if w.drop != nil {
			t.Fatal("revokeDrop did not clear w.drop")
		}
	}()

	churnAndGC()

	if got := dropTargetPinCount(); got != 1 {
		t.Fatalf("dropTargets pin count = %d while COM ref held, want 1", got)
	}

	func() {
		tObj := wp.Value()
		if tObj == nil {
			t.Fatal("dropTarget collected while COM refcount > 0")
		}
		var out unsafe.Pointer
		if hr := dropQueryInterface(tObj, &iidDropTarget, &out); hr != sOK || out == nil {
			t.Fatalf("dropQueryInterface = %#x, out=%v", hr, out)
		}
		if refs := dropRelease((*dropTarget)(out)); refs != 1 {
			t.Fatalf("intermediate dropRelease = %d, want 1", refs)
		}
		if refs := dropRelease(tObj); refs != 0 {
			t.Fatalf("final dropRelease = %d, want 0", refs)
		}
	}()

	if got := dropTargetPinCount(); got != 0 {
		t.Fatalf("dropTargets leaked %d entries after final Release", got)
	}
	churnAndGC()
	if wp.Value() != nil {
		t.Fatal("dropTarget remained reachable after final Release")
	}
}

func TestDropTargetFailureDoesNotLeakPinAndPairsOLE(t *testing.T) {
	origOleInit := callOleInitialize
	origOleUninit := callOleUninitialize
	origReg := callRegisterDragDrop
	origRev := callRevokeDragDrop
	defer func() {
		callOleInitialize = origOleInit
		callOleUninitialize = origOleUninit
		callRegisterDragDrop = origReg
		callRevokeDragDrop = origRev
	}()

	var oleInits, oleUninits int
	var regHR uintptr = sOK
	callOleInitialize = func() uintptr {
		oleInits++
		return sOK
	}
	callOleUninitialize = func() {
		oleUninits++
	}
	callRegisterDragDrop = func(_, _ uintptr) uintptr { return regHR }
	callRevokeDragDrop = func(_ uintptr) uintptr { return sOK }

	v := &view{id: 1, events: 1 << driver.EventFileDrop}
	w := &window{hwnd: 1, drops: map[*view]bool{}}

	// Multiple 0 -> 1 -> 0 transitions initialize OLE once for the window.
	for range 3 {
		w.drops[v] = true
		w.updateDrop()
		if w.drop == nil {
			t.Fatal("updateDrop did not register drop target")
		}
		delete(w.drops, v)
		w.updateDrop()
		if w.drop != nil {
			t.Fatal("updateDrop did not revoke drop target")
		}
	}
	if oleInits != 1 || oleUninits != 0 {
		t.Fatalf("OLE counts after 3 drop cycles = (%d init, %d uninit), want (1, 0)", oleInits, oleUninits)
	}
	if got := dropTargetPinCount(); got != 0 {
		t.Fatalf("dropTargets leaked %d entries after revoke cycles", got)
	}

	// RegisterDragDrop failure must release and unpin the newly created dropTarget.
	regHR = 0x80004005 // E_FAIL
	w.drops[v] = true
	w.updateDrop()
	if w.drop != nil {
		t.Fatal("failed RegisterDragDrop left w.drop set")
	}
	if got := dropTargetPinCount(); got != 0 {
		t.Fatalf("dropTargets leaked %d entries after RegisterDragDrop failure", got)
	}

	// Window destroy balances OleInitialize exactly once (and is idempotent).
	w.uninitOLE()
	w.uninitOLE()
	if oleInits != 1 || oleUninits != 1 {
		t.Fatalf("OLE counts after uninitOLE = (%d init, %d uninit), want (1, 1)", oleInits, oleUninits)
	}

	// Failed OleInitialize (RPC_E_CHANGED_MODE) must not pair with OleUninitialize.
	callOleInitialize = func() uintptr {
		oleInits++
		return 0x80010106 // RPC_E_CHANGED_MODE
	}
	w2 := &window{hwnd: 2, drops: map[*view]bool{v: true}}
	w2.updateDrop()
	if w2.oleInitialized || w2.drop != nil {
		t.Fatal("RPC_E_CHANGED_MODE must not mark OLE initialized or register drop target")
	}
	w2.uninitOLE()
	if oleUninits != 1 {
		t.Fatalf("OleUninitialize called on failed OleInitialize: uninits=%d, want 1", oleUninits)
	}
}

func TestToastClassFactoryPinnedAcrossUnregisterAndGC(t *testing.T) {
	toastActivation.Lock()
	origCLSID, origCookie, origFactory := toastActivation.clsid, toastActivation.cookie, toastActivation.factory
	toastActivation.clsid, toastActivation.cookie, toastActivation.factory = guid{}, 0, nil
	toastActivation.Unlock()
	defer func() {
		toastActivation.Lock()
		toastActivation.clsid, toastActivation.cookie, toastActivation.factory = origCLSID, origCookie, origFactory
		toastActivation.Unlock()
	}()

	var wp weak.Pointer[toastClassFactory]
	func() {
		f := newToastClassFactory()
		toastActivation.Lock()
		toastActivation.cookie = 0
		toastActivation.factory = f
		toastActivation.Unlock()

		// Simulate COM RPC activation holding a reference beyond Go's registration.
		if refs := toastClassFactoryAddRef(f); refs != 2 {
			t.Fatalf("toastClassFactoryAddRef = %d, want 2", refs)
		}
		wp = weak.Make(f)

		unregisterToastActivator()
		toastActivation.Lock()
		stillSet := toastActivation.factory != nil
		toastActivation.Unlock()
		if stillSet {
			t.Fatal("unregisterToastActivator did not clear toastActivation.factory")
		}
	}()

	churnAndGC()

	if got := toastFactoryPinCount(); got != 1 {
		t.Fatalf("toastFactories pin count = %d while COM ref held, want 1", got)
	}

	func() {
		f := wp.Value()
		if f == nil {
			t.Fatal("toastClassFactory collected while COM refcount > 0")
		}
		var out unsafe.Pointer
		if hr := toastClassFactoryQueryInterface(f, &iidClassFactory, &out); hr != sOK || out == nil {
			t.Fatalf("toastClassFactoryQueryInterface = %#x, out=%v", hr, out)
		}
		if refs := toastClassFactoryRelease((*toastClassFactory)(out)); refs != 1 {
			t.Fatalf("intermediate Release = %d, want 1", refs)
		}
		if refs := toastClassFactoryRelease(f); refs != 0 {
			t.Fatalf("final Release = %d, want 0", refs)
		}
	}()

	if got := toastFactoryPinCount(); got != 0 {
		t.Fatalf("toastFactories leaked %d entries after final Release", got)
	}
	churnAndGC()
	if wp.Value() != nil {
		t.Fatal("toastClassFactory remained reachable after final Release")
	}
}

// TestCameraCardIsTheOnlyUIADialog checks, without a window, that the camera's card is the root's only child while it shows, over an alert too, holding its buttons, that the shutter is enabled once a frame showed, and that the card's providers are gone once it closes, with the alert or the views back.
func TestCameraCardIsTheOnlyUIADialog(t *testing.T) {
	origDisconnect := disconnectUIAProvider
	disconnectUIAProvider = func(*uiaElement) {}
	defer func() { disconnectUIAProvider = origDisconnect }()

	w := &window{hwnd: 1, root: 1, language: "en"}
	root := &view{id: 1, kind: driver.KindView, window: w, style: &driver.ViewStyle{Opacity: 1}, props: &driver.ViewProps{}}
	under := &view{id: 2, kind: driver.KindView, window: w, style: &driver.ViewStyle{Opacity: 1}, parent: root, props: &driver.ViewProps{Role: driver.RoleButton, Label: "Under"}}
	root.children = []*view{under}
	w.views = []*view{nil, root, under}
	top := func() *uiaElement {
		t.Helper()
		got := w.element(0, 0).children()
		if len(got) != 1 {
			t.Fatalf("the root holds %d elements, want 1", len(got))
		}
		return got[0]
	}
	if e := top(); e.id != 2 {
		t.Fatalf("the root holds view %d, want 2", e.id)
	}
	cancel := scanCancelLabel("en")
	for _, tc := range []struct {
		sc    *shownScanner
		alert *shownAlert
		want  []string
	}{
		{&shownScanner{w: w, id: 1}, nil, []string{"Scan Code", cancel + " focused"}},
		{&shownScanner{w: w, id: 2, photo: &driver.PickRequest{}, focus: scanShutterButton}, &shownAlert{config: driver.AlertConfig{ID: 2, Title: "Alert"}, labels: []string{"OK"}},
			[]string{"Take Photo", cancel, "Take Photo focused disabled"}},
	} {
		w.scanner, w.alert = tc.sc, tc.alert
		dialog := top()
		if dialog.dialog == nil {
			t.Fatal("the root holds a view while the camera shows, want its card alone")
		}
		var got []string
		elements := append([]*uiaElement{dialog}, dialog.children()...)
		read := func() {
			got = nil
			for _, e := range elements {
				s := e.spec(nil)
				text := s.name
				if s.focused {
					text += " focused"
				}
				if !s.enabled {
					text += " disabled"
				}
				got = append(got, text)
			}
		}
		if read(); !slices.Equal(got, tc.want) || !dialog.spec(nil).dialog {
			t.Errorf("the camera's card reads %q, want %q in a dialog", got, tc.want)
		}
		if tc.sc.photo != nil {
			tc.sc.framePix = make([]byte, 4)
			tc.sc.showFrame()
			if read(); got[2] != "Take Photo focused" {
				t.Errorf("once a frame shows the shutter reads %q", got[2])
			}
		}
		if !w.endScanner(tc.sc) {
			t.Fatal("the camera had closed")
		}
		for _, e := range elements {
			if _, ok := e.alive(); ok {
				t.Errorf("%q is still there once the camera closed", got[e.part])
			}
		}
		if e := top(); tc.alert == nil && e.id != 2 || tc.alert != nil && e.spec(nil).name != "Alert" {
			t.Error("what was under the camera is not back")
		}
	}
}

// TestForgetUIADisconnectsAnAlert checks that a window closing with an alert disconnects the alert's providers, the dialog after what is in it, before the root, and that one a client still holds answers that its element is gone.
func TestForgetUIADisconnectsAnAlert(t *testing.T) {
	origDisconnect := disconnectUIAProvider
	var disconnected []*uiaElement
	disconnectUIAProvider = func(e *uiaElement) { disconnected = append(disconnected, e) }
	defer func() { disconnectUIAProvider = origDisconnect }()

	w := &window{hwnd: 1, alert: &shownAlert{config: driver.AlertConfig{ID: 1, Title: "Title", Message: "Message"}, labels: []string{"OK"}}}
	root := w.element(0, 0)
	dialog := root.children()[0]
	inside := dialog.children()
	if len(inside) != 2 {
		t.Fatalf("the alert holds %d elements, want its message and its button", len(inside))
	}
	message, button := inside[0], inside[1]
	uiaAddRef(&button.simple)
	w.forgetUIA()
	if want := []*uiaElement{button, message, dialog, root}; !slices.Equal(disconnected, want) {
		t.Errorf("disconnected %v, want %v", disconnected, want)
	}
	var name variant
	if hr := uiaGetPropertyValue(&button.simple, propName, &name); hr != uiaElementGone {
		t.Errorf("the closed window's button answers %#x, want %#x", hr, uintptr(uiaElementGone))
	}
	if hr := uiaInvoke(&button.invoke); hr != uiaElementGone {
		t.Errorf("Invoke on the closed window's button returns %#x, want %#x", hr, uintptr(uiaElementGone))
	}
	if refs := uiaRelease(&button.simple); refs != 0 {
		t.Errorf("final Release = %d, want 0", refs)
	}
}
