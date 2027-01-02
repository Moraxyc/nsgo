//go:build windows

package windows

import (
	"runtime"
	"slices"
	"sync"
	"syscall"
	"testing"
	"time"
	"unsafe"

	"github.com/nsgo-dev/nsgo/core"
)

const (
	uiaClientElementFromPoint  = 7
	uiaClientGetFocusedElement = 8
	uiaClientControlViewWalker = 14
	walkerParent               = 3
	walkerFirstChild           = 4
	walkerLastChild            = 5
	walkerNextSibling          = 6
	walkerPrevSibling          = 7
)

// webFocusHandler is an IUIAutomationFocusChangedEventHandler that records the
// names of every focused element (both NSGo views and WebView2 page elements).
type webFocusHandler struct {
	vtbl *[4]uintptr
	mu   sync.Mutex
	got  []string
}

var webFocusHandlerVtbl = [4]uintptr{
	syscall.NewCallback(func(this *webFocusHandler, iid *guid, out *uintptr) uintptr {
		if *iid == iidUnknown || *iid == iidUIAutomationFocusChangedHandler {
			*out = uintptr(unsafe.Pointer(this))
			return sOK
		}
		*out = 0
		return eNoInterface
	}),
	syscall.NewCallback(func(this *webFocusHandler) uintptr { return 1 }),
	syscall.NewCallback(func(this *webFocusHandler) uintptr { return 1 }),
	syscall.NewCallback(func(this *webFocusHandler, sender *comObject) uintptr {
		if sender == nil {
			return sOK
		}
		if name, _ := clientProperty(sender, propName); name != nil {
			if s, ok := name.(string); ok && s != "" {
				this.mu.Lock()
				this.got = append(this.got, s)
				this.mu.Unlock()
			}
		}
		return sOK
	}),
}

func (h *webFocusHandler) has(want string) bool {
	h.mu.Lock()
	defer h.mu.Unlock()
	return slices.Contains(h.got, want)
}

func (h *webFocusHandler) clear() {
	h.mu.Lock()
	h.got = nil
	h.mu.Unlock()
}

func (h *webFocusHandler) snapshot() []string {
	h.mu.Lock()
	defer h.mu.Unlock()
	return slices.Clone(h.got)
}

// uiaWalkFiltered walks the ControlViewWalker subtree under root in forward
// (reverse=false) or reverse (reverse=true) order, collecting element names
// that appear in wantSet.
func uiaWalkFiltered(walker, root *comObject, wantSet map[string]bool, reverse bool) []string {
	var out []string
	var visit func(el *comObject, depth int)
	visit = func(el *comObject, depth int) {
		if el == nil || depth > 16 {
			return
		}
		record := func() {
			if name, _ := clientProperty(el, propName); name != nil {
				if s, ok := name.(string); ok && wantSet[s] {
					out = append(out, s)
				}
			}
		}
		if !reverse {
			record()
		}
		firstMethod, stepMethod := walkerFirstChild, walkerNextSibling
		if reverse {
			firstMethod, stepMethod = walkerLastChild, walkerPrevSibling
		}
		var child *comObject
		if !failed(walker.call(firstMethod, el.ptr(), uintptr(unsafe.Pointer(&child)))) && child != nil {
			for child != nil {
				visit(child, depth+1)
				var next *comObject
				walker.call(stepMethod, child.ptr(), uintptr(unsafe.Pointer(&next)))
				child.release()
				child = next
			}
		}
		if reverse {
			record()
		}
	}
	visit(root, 0)
	return out
}

func runUIAClient(t *testing.T, fn func(auto *comObject)) {
	t.Helper()
	done := make(chan struct{})
	go func() {
		defer close(done)
		runtime.LockOSThread()
		defer runtime.UnlockOSThread()
		coInitializeEx.Call(0, 0) // COINIT_MULTITHREADED
		defer coUninitialize.Call()
		var auto *comObject
		if hr, _, _ := coCreateInstance.Call(uintptr(unsafe.Pointer(&clsidCUIAutomation)), 0, clsctxInprocServer,
			uintptr(unsafe.Pointer(&iidUIAutomation)), uintptr(unsafe.Pointer(&auto))); failed(hr) || auto == nil {
			t.Errorf("CoCreateInstance(CUIAutomation): %v", hresultError("CoCreateInstance", hr))
			return
		}
		defer auto.release()
		fn(auto)
	}()
	select {
	case <-done:
	case <-time.After(uiaClientSetup):
		t.Fatal("UIA client call timed out")
	}
}

func waitForUIAOrder(t *testing.T, win, walker *comObject, track, want []string, reverse bool, timeout time.Duration) []string {
	t.Helper()
	wantSet := make(map[string]bool, len(track))
	for _, s := range track {
		wantSet[s] = true
	}
	deadline := time.Now().Add(timeout)
	var got []string
	for {
		got = uiaWalkFiltered(walker, win, wantSet, reverse)
		if slices.Equal(got, want) {
			return got
		}
		if time.Now().After(deadline) {
			t.Fatalf("UIA order (reverse=%v) = %q, want %q", reverse, got, want)
		}
		time.Sleep(50 * time.Millisecond)
	}
}

func findUIAElementByName(auto, win *comObject, want string) *comObject {
	var cond, all *comObject
	if failed(auto.call(uiaCreateTrueCondition, uintptr(unsafe.Pointer(&cond)))) || cond == nil {
		return nil
	}
	defer releaseAll(&all, &cond)
	if failed(win.call(uiaElementFindAll, treeScopeDescendants, cond.ptr(), uintptr(unsafe.Pointer(&all)))) || all == nil {
		return nil
	}
	var n int32
	all.call(uiaArrayLength, uintptr(unsafe.Pointer(&n)))
	for i := range n {
		var e *comObject
		if failed(all.call(uiaArrayGetElement, uintptr(i), uintptr(unsafe.Pointer(&e)))) || e == nil {
			continue
		}
		if name, _ := clientProperty(e, propName); name == want {
			return e
		}
		e.release()
	}
	return nil
}

// TestWebViewUIATreeTraversalAndFocus verifies issue #7842: a WebView2 page is
// reparented at its view's position in the window's UI Automation tree so
// assistive technology traverses into and out of it in forward and reverse
// order, focuses elements inside and outside the page, and hides the page
// when a modal covers it.
func TestWebViewUIATreeTraversalAndFocus(t *testing.T) {
	if !inWebHistoryProcess(t) {
		return
	}
	t.Setenv("WEBVIEW2_USER_DATA_FOLDER", webView2TestProfile(t))
	loaded := make(chan error, 1)
	painted := make(chan struct{}, 1)
	var setModal func(bool)
	hwnd := startApp(t, "NSGo web uia tree", func(cx *core.Scope) core.Node {
		showModal := core.NewSignal(cx, false)
		setModal = func(v bool) { cx.Post(func() { showModal.Set(v) }) }
		return core.VStack(core.Style{Width: core.Pct(100), Height: core.Pct(100), Padding: core.All(40), Gap: 12},
			core.View{Role: core.RoleButton, Label: "Before", Style: core.Style{Width: core.Pt(120), Height: core.Pt(32)}, OnPress: func(core.PressEvent) {}},
			core.WebView{
				Source: core.WebHTML(`<body style="margin:0"><h1 style="margin:0;font-size:18px">Heading in the page</h1><p style="margin:4px 0">Text in the page</p><button id="btn" style="width:200px;height:36px">Button in the page</button><script>
new PerformanceObserver(function (list) {
  if (list.getEntriesByName('first-contentful-paint').length) window.nsgo.postMessage('painted');
}).observe({ type: 'paint', buffered: true });
</script></body>`, ""),
				Style: core.Style{Width: core.Pct(100), Height: core.Pt(160)},
				OnLoad: func(core.WebNavigation) {
					select {
					case loaded <- nil:
					default:
					}
				},
				OnError: func(err error) {
					select {
					case loaded <- err:
					default:
					}
				},
				OnMessage: func(msg string) {
					if msg == "painted" {
						select {
						case painted <- struct{}{}:
						default:
						}
					}
				},
			},
			core.View{Role: core.RoleButton, Label: "After", Style: core.Style{Width: core.Pt(120), Height: core.Pt(32)}, OnPress: func(core.PressEvent) {}},
			core.Show{When: showModal.Get, Then: func(*core.Scope) core.Node {
				return core.Modal{
					Children: []core.Node{
						core.View{Role: core.RoleDialog, Label: "Cover", Style: core.Style{Width: core.Pt(200), Height: core.Pt(100)}, Children: []core.Node{
							core.View{Role: core.RoleButton, Label: "Close Modal", Style: core.Style{Width: core.Pt(120), Height: core.Pt(32)}, OnPress: func(core.PressEvent) {}},
						}},
					},
				}
			}},
		)
	}, 480, 360)
	select {
	case err := <-loaded:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(30 * time.Second):
		t.Fatal("web view did not load")
	}
	select {
	case <-painted:
	case <-time.After(10 * time.Second):
		t.Fatal("web view did not reach first-contentful-paint")
	}

	track := []string{"Before", "Heading in the page", "Text in the page", "Button in the page", "After", "Close Modal"}
	wantForward := []string{"Before", "Heading in the page", "Text in the page", "Button in the page", "After"}
	wantReverse := []string{"After", "Button in the page", "Text in the page", "Heading in the page", "Before"}

	runUIAClient(t, func(auto *comObject) {
		var win, cw *comObject
		if hr := auto.call(uiaElementFromHandle, hwnd, uintptr(unsafe.Pointer(&win))); failed(hr) || win == nil {
			t.Fatalf("ElementFromHandle: %v", hresultError("ElementFromHandle", hr))
		}
		if hr := auto.call(uiaClientControlViewWalker, uintptr(unsafe.Pointer(&cw))); failed(hr) || cw == nil {
			t.Fatalf("ControlViewWalker: %v", hresultError("ControlViewWalker", hr))
		}
		defer releaseAll(&cw, &win)

		focusEvents := &webFocusHandler{vtbl: &webFocusHandlerVtbl}
		if hr := auto.call(uiaAddFocusChangedEventHandler, 0, uintptr(unsafe.Pointer(focusEvents))); failed(hr) {
			t.Fatalf("AddFocusChangedEventHandler: %v", hresultError("AddFocusChangedEventHandler", hr))
		}
		defer auto.call(uiaRemoveAllEventHandlers)

		// 1. Forward and reverse traversal place the page strictly between Before and After.
		waitForUIAOrder(t, win, cw, track, wantForward, false, 15*time.Second)
		waitForUIAOrder(t, win, cw, track, wantReverse, true, 5*time.Second)

		// 2. Walking up from "Button in the page" reaches the reparented WebView host whose siblings are Before and After.
		btnEl := findUIAElementByName(auto, win, "Button in the page")
		if btnEl == nil {
			t.Fatal("Button in the page not found in descendants")
		}
		defer btnEl.release()

		foundWebHost := false
		cur := btnEl
		cur.addRef()
		for depth := 0; cur != nil && depth < 16; depth++ {
			cls, _ := clientProperty(cur, propClassName)
			if cls == "NsgoView" {
				var prev, next *comObject
				cw.call(walkerPrevSibling, cur.ptr(), uintptr(unsafe.Pointer(&prev)))
				cw.call(walkerNextSibling, cur.ptr(), uintptr(unsafe.Pointer(&next)))
				var prevName, nextName any
				if prev != nil {
					prevName, _ = clientProperty(prev, propName)
					prev.release()
				}
				if next != nil {
					nextName, _ = clientProperty(next, propName)
					next.release()
				}
				if prevName != "Before" || nextName != "After" {
					t.Errorf("WebView host siblings = (%q, %q), want (\"Before\", \"After\")", prevName, nextName)
				}
				foundWebHost = true
				cur.release()
				break
			}
			var parent *comObject
			cw.call(walkerParent, cur.ptr(), uintptr(unsafe.Pointer(&parent)))
			cur.release()
			cur = parent
		}
		if !foundWebHost {
			t.Error("walking Parent from Button in the page did not reach reparented NsgoView host")
		}

		// 3. Focus moves cleanly into the page and back out to NSGo views, and
		// clicking the page button notifies UIA focus listeners and never leaves
		// GetFocusedElement reporting the outer NsgoWindow.
		beforeEl := findUIAElementByName(auto, win, "Before")
		if beforeEl == nil {
			t.Fatal("Before button not found in descendants")
		}
		defer beforeEl.release()
		waitFocus := func(stage, want string) {
			t.Helper()
			deadline := time.Now().Add(5 * time.Second)
			var lastFocused, lastClass, lastCT any
			for {
				var foc *comObject
				if !failed(auto.call(uiaClientGetFocusedElement, uintptr(unsafe.Pointer(&foc)))) && foc != nil {
					lastFocused, _ = clientProperty(foc, propName)
					lastClass, _ = clientProperty(foc, propClassName)
					lastCT, _ = clientProperty(foc, propControlType)
					foc.release()
					if lastFocused == want {
						return
					}
				}
				if time.Now().After(deadline) {
					t.Errorf("%s: GetFocusedElement = (ct=%v name=%q class=%q), want %q", stage, lastCT, lastFocused, lastClass, want)
					return
				}
				time.Sleep(50 * time.Millisecond)
			}
		}

		btnEl.call(uiaElementSetFocus)
		waitFocus("btnEl.SetFocus", "Button in the page")

		var buf [3]uint64
		v := (*variant)(unsafe.Pointer(&buf))
		if hr := btnEl.call(uiaElementGetCurrentPropertyValue, propBoundingRectangle, uintptr(unsafe.Pointer(v))); failed(hr) || v.vt != (vtR8|vtArray) {
			variantClear.Call(uintptr(unsafe.Pointer(v)))
			t.Fatalf("BoundingRectangle of Button in the page failed: hr=%#x vt=%d", hr, v.vt)
		}
		var ptr *float64
		sa := uintptr(v.val)
		safeArrayAccessData.Call(sa, uintptr(unsafe.Pointer(&ptr)))
		r := unsafe.Slice(ptr, 4)
		cx, cy := int32(r[0]+r[2]/2), int32(r[1]+r[3]/2)
		safeArrayUnaccessData.Call(sa)
		variantClear.Call(uintptr(unsafe.Pointer(v)))

		beforeEl.call(uiaElementSetFocus)
		waitFocus("beforeEl.SetFocus", "Before")

		focusEvents.clear()
		onMain(t, hwnd, func(w *window) {
			pt := point{cx, cy}
			screenToClient.Call(w.hwnd, uintptr(unsafe.Pointer(&pt)))
			if wv, px, py := w.webAt(pt.X, pt.Y); wv != nil {
				wv.mouse(-1, false, px, py, 90)
				wv.mouse(0, true, px, py, 100)
			} else {
				t.Errorf("webAt(%d, %d) returned nil", pt.X, pt.Y)
			}
		})
		time.Sleep(80 * time.Millisecond)
		onMain(t, hwnd, func(w *window) {
			pt := point{cx, cy}
			screenToClient.Call(w.hwnd, uintptr(unsafe.Pointer(&pt)))
			if wv, px, py := w.webAt(pt.X, pt.Y); wv != nil {
				wv.mouse(0, false, px, py, 180)
			}
		})
		deadline := time.Now().Add(5 * time.Second)
		for !focusEvents.has("Button in the page") {
			if time.Now().After(deadline) {
				t.Errorf("FocusChanged events after clicking page button = %q, want \"Button in the page\"", focusEvents.snapshot())
				break
			}
			time.Sleep(50 * time.Millisecond)
		}
		var foc *comObject
		if !failed(auto.call(uiaClientGetFocusedElement, uintptr(unsafe.Pointer(&foc)))) && foc != nil {
			cls, _ := clientProperty(foc, propClassName)
			foc.release()
			if cls == "NsgoWindow" {
				t.Errorf("GetFocusedElement after clicking page button reported the outer NsgoWindow")
			}
		}

		// 4. Opening a modal hides the WebView page from UIA; closing it restores the page in order.
		setModal(true)
		waitForUIAOrder(t, win, cw, track, []string{"Close Modal"}, false, 5*time.Second)

		setModal(false)
		waitForUIAOrder(t, win, cw, track, wantForward, false, 5*time.Second)
	})
}

// TestMultipleWebViewsUIATreeOrder verifies that multiple WebViews in one window
// (including one nested inside a group container) each appear at their own place
// in the window's UI Automation tree.
func TestMultipleWebViewsUIATreeOrder(t *testing.T) {
	if !inWebHistoryProcess(t) {
		return
	}
	t.Setenv("WEBVIEW2_USER_DATA_FOLDER", webView2TestProfile(t))
	loaded1, loaded2 := make(chan error, 1), make(chan error, 1)
	hwnd := startApp(t, "NSGo multi web uia", func(*core.Scope) core.Node {
		return core.VStack(core.Style{Width: core.Pct(100), Height: core.Pct(100), Padding: core.All(16), Gap: 8},
			core.View{Role: core.RoleButton, Label: "Before", Style: core.Style{Width: core.Pt(100), Height: core.Pt(28)}, OnPress: func(core.PressEvent) {}},
			core.View{Role: core.RoleGroup, Label: "First Group", Style: core.Style{Width: core.Pct(100), Height: core.Pt(100)}, Children: []core.Node{
				core.WebView{
					Source: core.WebHTML(`<button>Page One</button>`, ""),
					Style:  core.Style{Width: core.Pct(100), Height: core.Pt(100)},
					OnLoad: func(core.WebNavigation) {
						select {
						case loaded1 <- nil:
						default:
						}
					},
					OnError: func(err error) {
						select {
						case loaded1 <- err:
						default:
						}
					},
				},
			}},
			core.View{Role: core.RoleButton, Label: "Middle", Style: core.Style{Width: core.Pt(100), Height: core.Pt(28)}, OnPress: func(core.PressEvent) {}},
			core.WebView{
				Label:  "Second Web",
				TestID: "web2",
				Source: core.WebHTML(`<button>Page Two</button>`, ""),
				Style:  core.Style{Width: core.Pct(100), Height: core.Pt(100)},
				OnLoad: func(core.WebNavigation) {
					select {
					case loaded2 <- nil:
					default:
					}
				},
				OnError: func(err error) {
					select {
					case loaded2 <- err:
					default:
					}
				},
			},
			core.View{Role: core.RoleButton, Label: "After", Style: core.Style{Width: core.Pt(100), Height: core.Pt(28)}, OnPress: func(core.PressEvent) {}},
		)
	}, 480, 420)
	for i, ch := range []chan error{loaded1, loaded2} {
		select {
		case err := <-ch:
			if err != nil {
				t.Fatalf("web view %d: %v", i+1, err)
			}
		case <-time.After(30 * time.Second):
			t.Fatalf("web view %d did not load", i+1)
		}
	}

	track := []string{"Before", "First Group", "Page One", "Middle", "Second Web", "Page Two", "After"}
	wantForward := []string{"Before", "First Group", "Page One", "Middle", "Second Web", "Page Two", "After"}
	wantReverse := []string{"After", "Page Two", "Second Web", "Middle", "Page One", "First Group", "Before"}

	runUIAClient(t, func(auto *comObject) {
		var win, cw *comObject
		if hr := auto.call(uiaElementFromHandle, hwnd, uintptr(unsafe.Pointer(&win))); failed(hr) || win == nil {
			t.Fatalf("ElementFromHandle: %v", hresultError("ElementFromHandle", hr))
		}
		if hr := auto.call(uiaClientControlViewWalker, uintptr(unsafe.Pointer(&cw))); failed(hr) || cw == nil {
			t.Fatalf("ControlViewWalker: %v", hresultError("ControlViewWalker", hr))
		}
		defer releaseAll(&cw, &win)

		waitForUIAOrder(t, win, cw, track, wantForward, false, 15*time.Second)
		waitForUIAOrder(t, win, cw, track, wantReverse, true, 5*time.Second)

		if web2 := findUIAElementByName(auto, win, "Second Web"); web2 == nil {
			t.Error("Second Web element not found")
		} else {
			if aid, _ := clientProperty(web2, propAutomationID); aid != "web2" {
				t.Errorf("Second Web AutomationId = %q, want \"web2\"", aid)
			}
			web2.release()
		}
	})
}
