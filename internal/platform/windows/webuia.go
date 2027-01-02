//go:build windows

package windows

import "unsafe"

// initAutomation queries ICoreWebView2CompositionController2::get_AutomationProvider
// and reads the WebView2 host window handle behind it so the window's UI Automation
// tree can reparent the web page at this view's position.
func (wv *webView) initAutomation() {
	if wv.comp == nil || wv.closed {
		return
	}
	c2 := wv.comp.query(&iidCompositionController2)
	if c2 == nil {
		return
	}
	defer c2.release()
	var unk *comObject
	if failed(c2.call(comp2GetAutomationProvider, uintptr(unsafe.Pointer(&unk)))) || unk == nil {
		return
	}
	simple := unk.query(&iidRawElementProviderSimple)
	unk.release()
	if simple == nil {
		return
	}
	wv.uiaProvider = simple
	wv.uiaHWND = providerNativeHWND(simple)
	if wv.w != nil && wv.v != nil && !wv.w.destroying {
		wv.w.uiaChildren = nil
		// If a client already fetched this view's provider before WebView2 was
		// ready, disconnect the old unhosted provider so UIA picks up the
		// reparented one.
		wv.w.forgetParts(wv.v.id, 0, 0)
		if !wv.w.uiaMounting {
			wv.w.structureChanged()
		}
	}
}

// releaseAutomation drops the cached WebView2 automation provider on close or remake.
func (wv *webView) releaseAutomation() {
	had := wv.uiaProvider != nil || wv.uiaHWND != 0
	releaseAll(&wv.uiaProvider)
	wv.uiaHWND = 0
	if had && wv.w != nil && !wv.w.destroying {
		wv.w.uiaChildren = nil
		if wv.v != nil {
			wv.w.forgetParts(wv.v.id, 0, 0)
		}
		if !wv.w.uiaMounting {
			wv.w.structureChanged()
		}
	}
}

// providerNativeHWND reads NativeWindowHandle from provider or its HostRawElementProvider.
func providerNativeHWND(simple *comObject) uintptr {
	if simple == nil {
		return 0
	}
	if h := readProviderHWND(simple); h != 0 {
		return h
	}
	var host *comObject
	// IRawElementProviderSimple::get_HostRawElementProvider is vtable slot 6.
	if failed(simple.call(6, uintptr(unsafe.Pointer(&host)))) || host == nil {
		return 0
	}
	defer host.release()
	return readProviderHWND(host)
}

func readProviderHWND(simple *comObject) uintptr {
	var buf [3]uint64
	v := (*variant)(unsafe.Pointer(&buf))
	// IRawElementProviderSimple::GetPropertyValue is vtable slot 5.
	hr := simple.call(5, propNativeWindowHandle, uintptr(unsafe.Pointer(v)))
	defer variantClear.Call(uintptr(unsafe.Pointer(v)))
	if failed(hr) || v.vt != vtI4 {
		return 0
	}
	return uintptr(uint32(v.val))
}

func (v *view) webUIAHWND() uintptr {
	if v == nil || v.deleted || v.web == nil || v.web.closed || v.web.failed {
		return 0
	}
	return v.web.uiaHWND
}

func (w *window) webViewForUIAHWND(hwnd uintptr) *view {
	if w == nil || hwnd == 0 {
		return nil
	}
	for wv := range w.webs {
		if !wv.closed && !wv.failed && wv.uiaHWND == hwnd && wv.v != nil && !wv.v.deleted {
			return wv.v
		}
	}
	return nil
}

func (w *window) focusInWebView(hwnd uintptr) bool {
	if w == nil || hwnd == 0 || hwnd == w.hwnd {
		return false
	}
	for wv := range w.webs {
		if wv.closed || wv.failed || wv.uiaHWND == 0 {
			continue
		}
		if hwnd == wv.uiaHWND {
			return true
		}
		if child, _, _ := isChild.Call(wv.uiaHWND, hwnd); child != 0 {
			return true
		}
	}
	return false
}
