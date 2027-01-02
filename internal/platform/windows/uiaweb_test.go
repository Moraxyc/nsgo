//go:build windows

package windows

import (
	"slices"
	"testing"
	"unsafe"

	"github.com/nsgo-dev/nsgo/internal/driver"
)

func TestWebViewUIAOverrideAndExposure(t *testing.T) {
	w := &window{root: 1, hwnd: 0x1001, webs: map[*webView]bool{}}
	w.EnableWebView()
	add := func(id driver.NodeID, kind driver.ViewKind, parent *view, props *driver.ViewProps) *view {
		v := &view{id: id, kind: kind, window: w, style: &driver.ViewStyle{Opacity: 1}, parent: parent, props: props}
		if parent != nil {
			parent.children = append(parent.children, v)
		}
		for len(w.views) <= int(id) {
			w.views = append(w.views, nil)
		}
		w.views[id] = v
		return v
	}

	rootView := add(1, driver.KindView, nil, &driver.ViewProps{})
	before := add(2, driver.KindView, rootView, &driver.ViewProps{Role: driver.RoleButton, Label: "Before"})
	webNode := add(3, driver.KindWeb, rootView, &driver.ViewProps{TestID: "page"})
	after := add(4, driver.KindView, rootView, &driver.ViewProps{Role: driver.RoleButton, Label: "After"})

	const fakeWebHWND = uintptr(0x2002)
	wv := &webView{w: w, v: webNode, uiaHWND: fakeWebHWND}
	webNode.web = wv
	w.webs[wv] = true

	rootEl := w.element(0, 0)
	webEl := w.element(webNode.id, 0)

	// Root exposes IRawElementProviderHwndOverride; non-root elements do not.
	var iface unsafe.Pointer
	if hr := uiaQueryInterface(&rootEl.simple, &iidRawElementProviderHwndOverride, &iface); hr != sOK || iface != unsafe.Pointer(&rootEl.hwndOverride) {
		t.Fatalf("root QI(IRawElementProviderHwndOverride) = (%#x, %p), want (0, %p)", hr, iface, &rootEl.hwndOverride)
	}
	uiaRelease(&rootEl.hwndOverride)

	iface = nil
	if hr := uiaQueryInterface(&webEl.simple, &iidRawElementProviderHwndOverride, &iface); hr != eNoInterface || iface != nil {
		t.Fatalf("web QI(IRawElementProviderHwndOverride) = (%#x, %p), want (E_NOINTERFACE, nil)", hr, iface)
	}

	// WebView sits between Before and After in tree order.
	var childIDs []driver.NodeID
	for _, c := range rootEl.children() {
		childIDs = append(childIDs, c.id)
	}
	if want := []driver.NodeID{before.id, webNode.id, after.id}; !slices.Equal(childIDs, want) {
		t.Fatalf("root children = %v, want %v", childIDs, want)
	}

	// GetOverrideProviderForHwnd maps fakeWebHWND to webEl and returns nil for unknown HWNDs.
	var overridden unsafe.Pointer
	if hr := uiaGetOverrideProviderForHwnd(&rootEl.hwndOverride, fakeWebHWND, &overridden); hr != sOK || overridden != unsafe.Pointer(&webEl.simple) {
		t.Fatalf("GetOverrideProviderForHwnd(web) = (%#x, %p), want (0, %p)", hr, overridden, &webEl.simple)
	}
	uiaRelease(&webEl.simple)

	overridden = nil
	if hr := uiaGetOverrideProviderForHwnd(&rootEl.hwndOverride, 0x9999, &overridden); hr != sOK || overridden != nil {
		t.Fatalf("GetOverrideProviderForHwnd(unknown) = (%#x, %p), want (0, nil)", hr, overridden)
	}

	// WebView provider advertises OverrideProvider and defers RuntimeId to its host HWND.
	var opts int32
	uiaProviderOptions(&webEl.simple, &opts)
	if opts != providerServer|providerOverride|providerComThread {
		t.Errorf("web ProviderOptions = %#x, want %#x", opts, providerServer|providerOverride|providerComThread)
	}
	var beforeOpts int32
	uiaProviderOptions(&w.element(before.id, 0).simple, &beforeOpts)
	if beforeOpts != providerServer|providerComThread {
		t.Errorf("button ProviderOptions = %#x, want %#x", beforeOpts, providerServer|providerComThread)
	}
	var runtimeID uintptr
	if hr := uiaRuntimeID(&webEl.fragment, &runtimeID); hr != sOK || runtimeID != 0 {
		t.Errorf("web RuntimeId = (%#x, %#x), want (0, 0)", hr, runtimeID)
	}

	// When a modal covers the WebView, it leaves rootEl.children() and reports non-control/offscreen,
	// while GetOverrideProviderForHwnd and Navigate(Parent) stay connected so UIA does not fall back
	// to exposing the raw child HWND directly under the window.
	modal := add(5, driver.KindModal, rootView, &driver.ViewProps{Role: driver.RoleDialog, Label: "Modal"})
	w.uiaChildren = nil
	if w.uiaViewExposed(webNode) {
		t.Error("uiaViewExposed(webNode) = true while covered by modal, want false")
	}
	childIDs = nil
	for _, c := range rootEl.children() {
		childIDs = append(childIDs, c.id)
	}
	if !slices.Equal(childIDs, []driver.NodeID{modal.id}) {
		t.Errorf("root children with modal = %v, want [%d]", childIDs, modal.id)
	}
	overridden = nil
	if hr := uiaGetOverrideProviderForHwnd(&rootEl.hwndOverride, fakeWebHWND, &overridden); hr != sOK || overridden != unsafe.Pointer(&webEl.simple) {
		t.Errorf("GetOverrideProviderForHwnd(web under modal) = (%#x, %p), want (0, %p)", hr, overridden, &webEl.simple)
	}
	if overridden != nil {
		uiaRelease(&webEl.simple)
	}
	var parentPtr unsafe.Pointer
	if hr := uiaNavigate(&webEl.fragment, navParent, &parentPtr); hr != sOK || parentPtr != unsafe.Pointer(&rootEl.fragment) {
		t.Errorf("web Navigate(Parent) under modal = (%#x, %p), want (0, %p)", hr, parentPtr, &rootEl.fragment)
	}
	if parentPtr != nil {
		uiaRelease(&rootEl.fragment)
	}
	var prop variant
	uiaGetPropertyValue(&webEl.simple, propIsControlElement, &prop)
	if prop.vt != vtBool || prop.val != 0 {
		t.Errorf("web IsControlElement under modal = (vt=%d val=%#x), want false", prop.vt, prop.val)
	}
	uiaGetPropertyValue(&webEl.simple, propIsContentElement, &prop)
	if prop.vt != vtBool || prop.val != 0 {
		t.Errorf("web IsContentElement under modal = (vt=%d val=%#x), want false", prop.vt, prop.val)
	}
	uiaGetPropertyValue(&webEl.simple, propIsOffscreen, &prop)
	if prop.vt != vtBool || prop.val == 0 {
		t.Errorf("web IsOffscreen under modal = (vt=%d val=%#x), want true", prop.vt, prop.val)
	}
}
