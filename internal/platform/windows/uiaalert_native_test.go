//go:build windows

package windows

import (
	"fmt"
	"runtime"
	"slices"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"
	"unsafe"

	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/internal/driver"
)

var (
	iidUIAutomationInvokePattern           = parseGUID("fb377fbe-8ea6-46d5-9c73-6499642d3059")
	iidUIAutomationFocusChangedHandler     = parseGUID("c270f6b5-5c69-4290-9745-7a7f97169468")
	iidUIAutomationStructureChangedHandler = parseGUID("e81d1b4e-11c5-42f8-9754-e7036c79f054")
)

const (
	uiaAddStructureChangedEventHandler = 37
	uiaAddFocusChangedEventHandler     = 39
	uiaElementSetFocus                 = 3
	uiaElementGetCurrentPropertyValue  = 10
	uiaElementGetCurrentPattern        = 16
	uiaArrayGetElement                 = 4
	uiaInvokePatternInvoke             = 3
)

// clientProperty reads property of a client's element: a string, an integer or a boolean, nil for none.
func clientProperty(e *comObject, property uintptr) (any, uintptr) {
	var buf [3]uint64 // a whole VARIANT
	v := (*variant)(unsafe.Pointer(&buf))
	hr := e.call(uiaElementGetCurrentPropertyValue, property, uintptr(unsafe.Pointer(v)))
	defer variantClear.Call(uintptr(unsafe.Pointer(v)))
	if failed(hr) {
		return nil, hr
	}
	switch v.vt {
	case vtBSTR:
		return wideString(*(**uint16)(unsafe.Pointer(&v.val))), hr
	case vtI4:
		return int32(uint32(v.val)), hr
	case vtBool:
		return uint16(v.val) != 0, hr
	}
	return nil, hr
}

// focusHandler is an IUIAutomationFocusChangedEventHandler: its vtable first, as COM reads it. It keeps the names of the app's elements that took the focus.
type focusHandler struct {
	vtbl *[4]uintptr
	mu   sync.Mutex
	got  []string
}

var focusHandlerVtbl = [4]uintptr{
	syscall.NewCallback(func(this *focusHandler, iid *guid, out *uintptr) uintptr {
		if *iid == iidUnknown || *iid == iidUIAutomationFocusChangedHandler {
			*out = uintptr(unsafe.Pointer(this))
			return sOK
		}
		*out = 0
		return eNoInterface
	}),
	syscall.NewCallback(func(this *focusHandler) uintptr { return 1 }), // the test owns it
	syscall.NewCallback(func(this *focusHandler) uintptr { return 1 }),
	syscall.NewCallback(func(this *focusHandler, sender *comObject) uintptr {
		// The desktop's focus changes come here, other apps' too.
		if class, _ := clientProperty(sender, propClassName); class != "NsgoView" {
			return sOK
		}
		if name, _ := clientProperty(sender, propName); name != nil {
			this.mu.Lock()
			this.got = append(this.got, name.(string))
			this.mu.Unlock()
		}
		return sOK
	}),
}

// structureHandler is an IUIAutomationStructureChangedEventHandler, which counts the events.
type structureHandler struct {
	vtbl  *[4]uintptr
	mu    sync.Mutex
	count int
}

var structureHandlerVtbl = [4]uintptr{
	syscall.NewCallback(func(this *structureHandler, iid *guid, out *uintptr) uintptr {
		if *iid == iidUnknown || *iid == iidUIAutomationStructureChangedHandler {
			*out = uintptr(unsafe.Pointer(this))
			return sOK
		}
		*out = 0
		return eNoInterface
	}),
	syscall.NewCallback(func(this *structureHandler) uintptr { return 1 }),
	syscall.NewCallback(func(this *structureHandler) uintptr { return 1 }),
	syscall.NewCallback(func(this *structureHandler, sender, change, runtimeID uintptr) uintptr {
		this.mu.Lock()
		this.count++
		this.mu.Unlock()
		return sOK
	}),
}

// take returns the events since the last call.
func (h *structureHandler) take() int {
	h.mu.Lock()
	defer h.mu.Unlock()
	n := h.count
	h.count = 0
	return n
}

// treeClient is a UI Automation client on a window, as Narrator is one, on a thread of its own in the multithreaded apartment: the window's thread answers its calls.
type treeClient struct {
	t         *testing.T
	calls     chan func()
	window    *comObject
	condition *comObject
	focus     focusHandler
	structure structureHandler
	enabled   propertyHandler // IsEnabled's changes
}

// startTreeClient starts a client on hwnd that listens to focus, structure and IsEnabled changes until the test ends.
func startTreeClient(t *testing.T, hwnd uintptr) *treeClient {
	t.Helper()
	c := &treeClient{t: t, calls: make(chan func()), focus: focusHandler{vtbl: &focusHandlerVtbl}, structure: structureHandler{vtbl: &structureHandlerVtbl}, enabled: propertyHandler{vtbl: &propertyHandlerVtbl}}
	ready, stopped := make(chan error, 1), make(chan struct{})
	go func() {
		defer close(stopped)
		runtime.LockOSThread()
		defer runtime.UnlockOSThread()
		coInitializeEx.Call(0, 0) // COINIT_MULTITHREADED
		defer coUninitialize.Call()
		var automation *comObject
		if hr, _, _ := coCreateInstance.Call(uintptr(unsafe.Pointer(&clsidCUIAutomation)), 0, clsctxInprocServer,
			uintptr(unsafe.Pointer(&iidUIAutomation)), uintptr(unsafe.Pointer(&automation))); failed(hr) {
			ready <- hresultError("CoCreateInstance(CUIAutomation)", hr)
			return
		}
		defer releaseAll(&c.condition, &c.window, &automation)
		if hr := automation.call(uiaElementFromHandle, hwnd, uintptr(unsafe.Pointer(&c.window))); failed(hr) || c.window == nil {
			ready <- hresultError("ElementFromHandle", hr)
			return
		}
		if hr := automation.call(uiaCreateTrueCondition, uintptr(unsafe.Pointer(&c.condition))); failed(hr) {
			ready <- hresultError("CreateTrueCondition", hr)
			return
		}
		if hr := automation.call(uiaAddFocusChangedEventHandler, 0, uintptr(unsafe.Pointer(&c.focus))); failed(hr) {
			ready <- hresultError("AddFocusChangedEventHandler", hr)
			return
		}
		if hr := automation.call(uiaAddStructureChangedEventHandler, c.window.ptr(), treeScopeSubtree, 0, uintptr(unsafe.Pointer(&c.structure))); failed(hr) {
			ready <- hresultError("AddStructureChangedEventHandler", hr)
			return
		}
		property := int32(propIsEnabled)
		if hr := automation.call(uiaAddPropertyChangedEventHandlerNativeArr, c.window.ptr(), treeScopeSubtree, 0,
			uintptr(unsafe.Pointer(&c.enabled)), uintptr(unsafe.Pointer(&property)), 1); failed(hr) {
			ready <- hresultError("AddPropertyChangedEventHandlerNativeArray", hr)
			return
		}
		ready <- nil
		for fn := range c.calls {
			fn()
		}
		automation.call(uiaRemoveAllEventHandlers)
	}()
	t.Cleanup(func() {
		close(c.calls)
		select {
		case <-stopped:
		case <-time.After(uiaClientSetup):
			t.Error("the client did not remove its handlers")
		}
	})
	select {
	case err := <-ready:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(uiaClientSetup):
		t.Fatal("the client did not start listening")
	}
	return c
}

// do runs fn on the client's thread and waits for it.
func (c *treeClient) do(fn func()) {
	c.t.Helper()
	done := make(chan struct{})
	c.calls <- func() { defer close(done); fn() }
	select {
	case <-done:
	case <-time.After(uiaClientSetup):
		c.t.Fatal("the client's call did not return")
	}
}

// clientElement is one of the app's elements as the client reads it: its control type, name and flags in text, and the element, released as the test ends.
type clientElement struct {
	text string
	el   *comObject
}

// read returns the app's elements in the window, in tree order. The title bar's, which are the system's, are not among them.
func (c *treeClient) read() (out []clientElement) {
	c.t.Helper()
	c.do(func() {
		var all *comObject
		if hr := c.window.call(uiaElementFindAll, treeScopeDescendants, c.condition.ptr(), uintptr(unsafe.Pointer(&all))); failed(hr) || all == nil {
			return // the tree changed as it was read
		}
		defer releaseAll(&all)
		var n int32
		all.call(uiaArrayLength, uintptr(unsafe.Pointer(&n)))
		for i := range n {
			var e *comObject
			if failed(all.call(uiaArrayGetElement, uintptr(i), uintptr(unsafe.Pointer(&e)))) || e == nil {
				continue
			}
			c.t.Cleanup(func() { e.release() })
			if class, _ := clientProperty(e, propClassName); class != "NsgoView" {
				continue
			}
			control, _ := clientProperty(e, propControlType)
			name, _ := clientProperty(e, propName)
			text := fmt.Sprintf("%v %v", control, name)
			for _, f := range []struct {
				property uintptr
				name     string
			}{{propIsDialog, "dialog"}, {propHasKeyboardFocus, "focused"}, {propIsOffscreen, "offscreen"}} {
				if set, _ := clientProperty(e, f.property); set == true {
					text += " " + f.name
				}
			}
			if enabled, _ := clientProperty(e, propIsEnabled); enabled == false {
				text += " disabled"
			}
			out = append(out, clientElement{text, e})
		}
	})
	return out
}

// waitForTree waits until the app's elements are want and returns them.
func (c *treeClient) waitForTree(want ...string) []clientElement {
	c.t.Helper()
	deadline := time.Now().Add(10 * time.Second)
	for {
		got := c.read()
		var texts []string
		for _, e := range got {
			texts = append(texts, e.text)
		}
		if slices.Equal(texts, want) {
			return got
		}
		if time.Now().After(deadline) {
			c.t.Fatalf("the client reads %q, want %q", texts, want)
		}
		time.Sleep(50 * time.Millisecond)
	}
}

// invoke presses e through its Invoke pattern and returns the result.
func (c *treeClient) invoke(e clientElement) (hr uintptr) {
	c.t.Helper()
	c.do(func() {
		var unknown *comObject
		if hr = e.el.call(uiaElementGetCurrentPattern, patternInvoke, uintptr(unsafe.Pointer(&unknown))); failed(hr) {
			return
		}
		hr = eNoInterface
		if unknown == nil {
			return
		}
		defer releaseAll(&unknown)
		if invoke := unknown.query(&iidUIAutomationInvokePattern); invoke != nil {
			hr = invoke.call(uiaInvokePatternInvoke)
			invoke.release()
		}
	})
	return hr
}

// waitForFocus waits until the newest focus change the client heard since the last call is name's.
func (c *treeClient) waitForFocus(name string) {
	c.t.Helper()
	deadline := time.Now().Add(10 * time.Second)
	for {
		c.focus.mu.Lock()
		got := slices.Clone(c.focus.got)
		heard := len(got) > 0 && got[len(got)-1] == name
		if heard {
			c.focus.got = nil
		}
		c.focus.mu.Unlock()
		if heard {
			return
		}
		if time.Now().After(deadline) {
			c.t.Fatalf("the client heard the focus go to %q, want %q last", got, name)
		}
		time.Sleep(20 * time.Millisecond)
	}
}

// waitForStructureChange waits for a structure change since the last take.
func (c *treeClient) waitForStructureChange() {
	c.t.Helper()
	for deadline := time.Now().Add(10 * time.Second); c.structure.take() == 0; time.Sleep(20 * time.Millisecond) {
		if time.Now().After(deadline) {
			c.t.Fatal("the client heard no structure change")
		}
	}
}

// uiaAlertsApp shows alerts one after another on mod+n over a button and a field, and puts their answers in its title.
func uiaAlertsApp(title string, alerts ...core.AlertConfig) func(*core.Scope) core.Node {
	return func(cx *core.Scope) core.Node {
		var answers []string
		cx.OnKeyWith("mod+n", core.KeyOptions{When: core.KeyAlways}, func() {
			for _, a := range alerts {
				cx.ShowAlert(a, func(i int) {
					answers = append(answers, fmt.Sprint(i))
					cx.SetTitle(title + "|" + strings.Join(answers, ","))
				})
			}
		})
		box := core.Style{Width: core.Pt(120), Height: core.Pt(24)}
		return core.View{Style: core.Style{FlexGrow: 1}, Children: []core.Node{
			core.View{TestID: "under", Role: core.RoleButton, Style: box, Label: "Under", OnPress: func(core.PressEvent) {}},
			core.Input{TestID: "field", Style: box, Placeholder: "Field"},
		}}
	}
}

// showUIAAlerts presses the key that shows uiaAlertsApp's alerts.
func showUIAAlerts(t *testing.T, hwnd uintptr) {
	t.Helper()
	onMain(t, hwnd, func(w *window) {
		for _, b := range w.keys {
			if b.Key == "mod+n" {
				w.engine.Dispatch(driver.Event{Kind: driver.EventKey, Count: b.ID})
			}
		}
	})
}

// TestUIAAlert reads an alert as Narrator does: while it shows, its title, message and buttons are the window's only elements, the keys that move between its buttons raise focus changes, and Invoke answers it as a click does. Once it closes, the views are back and the focus is on the one that had it, a button or a field.
func TestUIAAlert(t *testing.T) {
	if testing.Short() {
		t.Skip("opens a window")
	}
	const title = "nsgo-uia-alert"
	hwnd := startApp(t, title, uiaAlertsApp(title, core.AlertConfig{Title: "Delete file?", Message: "It cannot be undone.",
		Actions: []core.AlertAction{{Label: "Cancel", Role: core.AlertCancel}, {Label: "Delete", Role: core.AlertDefault}}}), 400, 300)
	c := startTreeClient(t, hwnd)
	for _, tc := range []struct {
		name, id string
		views    []string
		title    string
	}{
		{"Under", "under", []string{"50000 Under focused", "50004 Field"}, title + "|1"},
		{"Field", "field", []string{"50000 Under", "50004 Field focused"}, title + "|1,1"},
	} {
		onMain(t, hwnd, func(w *window) {
			for _, v := range w.views {
				if v != nil && !v.deleted && v.viewProps().TestID == tc.id {
					w.focusView(v)
				}
			}
		})
		c.waitForTree(tc.views...)
		c.waitForFocus(tc.name)
		c.structure.take()

		showUIAAlerts(t, hwnd)
		shown := c.waitForTree("50032 Delete file? dialog", "50020 It cannot be undone.", "50000 Cancel", "50000 Delete focused")
		c.waitForStructureChange()
		c.waitForFocus("Delete")
		for _, key := range []struct {
			vk   uintptr
			name string
		}{{vkTab, "Cancel"}, {vkRight, "Delete"}, {vkLeft, "Cancel"}, {vkTab, "Delete"}} {
			postMessageW.Call(hwnd, wmKeyDown, key.vk, 1)
			c.waitForFocus(key.name)
		}
		onMain(t, hwnd, func(w *window) {
			s := w.alert
			for i, r := range s.buttons {
				at := w.screenRect(driver.Bounds{Origin: driver.Point{X: driver.Points((r.left + r.right) / 2), Y: driver.Points((r.top + r.bottom) / 2)}})
				e := w.fromPoint(at.left, at.top)
				if e == nil {
					t.Errorf("no element at the button %s", s.labels[i])
					continue
				}
				var name variant
				uiaGetPropertyValue(&e.simple, propName, &name)
				if got := wideString(*(**uint16)(unsafe.Pointer(&name.val))); got != s.labels[i] {
					t.Errorf("the element at the button %s is %q", s.labels[i], got)
				}
				sysFreeString.Call(uintptr(name.val))
				var box uiaRect
				uiaBoundingRectangle(&e.fragment, &box)
				if want := float64(r.right-r.left) * w.scale; at.left < box.left || at.left > box.left+box.width || box.width < want-1 || box.width > want+1 {
					t.Errorf("the button %s is at %v on the screen, want %v wide around %v", s.labels[i], box, want, at.left)
				}
			}
			corner := w.screenRect(driver.Bounds{Origin: driver.Point{X: 3, Y: 3}})
			if w.fromPoint(corner.left, corner.top) != nil {
				t.Error("a view under the alert is at its point")
			}
		})

		if hr := c.invoke(shown[3]); failed(hr) {
			t.Fatal(hresultError("Invoke", hr))
		}
		waitForTitle(t, hwnd, tc.title, 5*time.Second)
		c.waitForTree(tc.views...)
		c.waitForStructureChange()
		c.waitForFocus(tc.name)
		c.do(func() {
			for _, e := range shown {
				if _, hr := clientProperty(e.el, propName); uint32(hr) != uiaElementGone {
					t.Errorf("the closed alert's %q answers %#x, want the element gone", e.text, uint32(hr))
				}
			}
		})
	}
}

// TestUIAAlertQueue answers alerts that show one after another through UI Automation: a client holding an alert's button cannot press the next alert with it. An action sheet and an alert with no actions, which has the system's OK and no title, are read as an alert is, and the window closes while one shows.
func TestUIAAlertQueue(t *testing.T) {
	if testing.Short() {
		t.Skip("opens a window")
	}
	const title = "nsgo-uia-alerts"
	hwnd := startApp(t, title, uiaAlertsApp(title,
		core.AlertConfig{Title: "First", Actions: []core.AlertAction{{Label: "One"}, {Label: "Two"}}},
		core.AlertConfig{Title: "Second", Sheet: true, Actions: []core.AlertAction{{Label: "Red"}, {Label: "Green"}, {Label: "Blue"}, {Label: "Cancel", Role: core.AlertCancel}}},
		core.AlertConfig{Message: "Saved."},
	), 400, 400)
	c := startTreeClient(t, hwnd)
	views := []string{"50000 Under", "50004 Field"}
	c.waitForTree(views...)
	showUIAAlerts(t, hwnd)

	first := c.waitForTree("50032 First dialog", "50000 One focused", "50000 Two")
	if hr := c.invoke(first[1]); failed(hr) {
		t.Fatal(hresultError("Invoke", hr))
	}
	c.invoke(first[2]) // the alert was answered, or is about to be
	second := c.waitForTree("50032 Second dialog", "50000 Red focused", "50000 Green", "50000 Blue", "50000 Cancel")
	waitForTitle(t, hwnd, title+"|0", 5*time.Second)
	if hr := c.invoke(first[2]); !failed(hr) {
		t.Error("the first alert's button still takes Invoke while the second shows")
	}
	c.do(func() {
		if hr := second[3].el.call(uiaElementSetFocus); failed(hr) {
			t.Error(hresultError("SetFocus", hr))
		}
	})
	c.waitForFocus("Blue")
	second = c.waitForTree("50032 Second dialog", "50000 Red", "50000 Green", "50000 Blue focused", "50000 Cancel")
	if hr := c.invoke(second[2]); failed(hr) {
		t.Fatal(hresultError("Invoke", hr))
	}
	waitForTitle(t, hwnd, title+"|0,1", 5*time.Second)

	var ok string
	for deadline := time.Now().Add(5 * time.Second); ok == ""; time.Sleep(20 * time.Millisecond) {
		onMain(t, hwnd, func(w *window) {
			if w.alert != nil {
				ok = w.alert.labels[0]
			}
		})
		if time.Now().After(deadline) {
			t.Fatal("the third alert did not show")
		}
	}
	third := c.waitForTree("50032 Saved. dialog", "50020 Saved.", "50000 "+ok+" focused")
	if hr := c.invoke(third[2]); failed(hr) {
		t.Fatal(hresultError("Invoke", hr))
	}
	waitForTitle(t, hwnd, title+"|0,1,-1", 5*time.Second)
	c.waitForTree(views...)
	showUIAAlerts(t, hwnd)
	c.waitForTree("50032 First dialog", "50000 One focused", "50000 Two")
}

// alertFieldApp shows an alert with in as its field over a field with the focus, on mod+n, and puts its answer and what that field holds in its title.
func alertFieldApp(title string, in core.AlertInput) func(*core.Scope) core.Node {
	return func(cx *core.Scope) core.Node {
		behind := core.NewSignal(cx, "")
		cx.OnKeyWith("mod+n", core.KeyOptions{When: core.KeyAlways}, func() {
			input := in
			cx.ShowAlert(core.AlertConfig{Title: "Rename", Message: "Name the trip", Input: &input,
				Actions: []core.AlertAction{{Label: "Cancel", Role: core.AlertCancel}, {Label: "Copy"}, {Label: "Save"}}},
				func(i int) { cx.SetTitle(fmt.Sprintf("%s|%d %s", title, i, input.Value)) })
		})
		return core.View{Style: core.Style{FlexGrow: 1, Background: driver.RGB(0xffffff)}, Children: []core.Node{
			core.Input{TestID: "behind", AutoFocus: true, Style: core.Style{Width: core.Pt(120), Height: core.Pt(24)}, Value: behind.Get, OnChange: behind.Set},
		}}
	}
}

// startAlertField shows an alert with in as its field and waits until the field has the focus.
func startAlertField(t *testing.T, title string, in core.AlertInput) uintptr {
	t.Helper()
	if testing.Short() {
		t.Skip("opens a window")
	}
	hwnd := startApp(t, title, alertFieldApp(title, in), 480, 360)
	showUIAAlerts(t, hwnd)
	waitForAlert(t, hwnd, "the alert's field has no focus", func(w *window) bool {
		return w.alertField() != nil && w.focusedField() == w.alertField() && w.alert.focus < 0
	})
	return hwnd
}

func waitForAlert(t *testing.T, hwnd uintptr, what string, done func(w *window) bool) {
	t.Helper()
	for deadline := time.Now().Add(5 * time.Second); ; time.Sleep(20 * time.Millisecond) {
		ok := false
		onMain(t, hwnd, func(w *window) { ok = done(w) })
		if ok {
			return
		}
		if time.Now().After(deadline) {
			t.Fatal(what)
		}
	}
}

// postKey posts a key going down, whose character the window's loop makes.
func postKey(hwnd, vk uintptr) { postMessageW.Call(hwnd, wmKeyDown, vk, 1) }

func waitForAlertText(t *testing.T, hwnd uintptr, want string) {
	t.Helper()
	got := ""
	for deadline := time.Now().Add(5 * time.Second); ; time.Sleep(20 * time.Millisecond) {
		onMain(t, hwnd, func(w *window) { got = w.alert.text() })
		if got == want {
			return
		}
		if time.Now().After(deadline) {
			t.Fatalf("the field holds %q, want %q", got, want)
		}
	}
}

// TestAlertFieldTypesAndAnswers types into an alert's field without a click first, cuts and pastes, and answers with Return; the field behind it hears none of it and has the focus again after.
func TestAlertFieldTypesAndAnswers(t *testing.T) {
	const title = "nsgo-alert-field"
	hwnd := startAlertField(t, title, core.AlertInput{Value: "Trip"})
	for _, vk := range []uintptr{'1', '2', vkSpace} {
		postKey(hwnd, vk)
	}
	waitForAlertText(t, hwnd, "Trip12 ")
	onMain(t, hwnd, func(w *window) {
		w.alertKey('A', true, false, false)
		w.alertKey('X', true, false, false)
		if got := w.alert.text(); got != "" {
			t.Errorf("Ctrl+X left %q", got)
		}
		w.alertKey('V', true, false, false)
		w.alertKey('V', true, false, false)
		if got := w.alert.text(); got != "Trip12 Trip12 " {
			t.Errorf("Ctrl+V left %q", got)
		}
	})
	postKey(hwnd, vkReturn)
	waitForTitle(t, hwnd, title+"|2 Trip12 Trip12 ", 5*time.Second)
	onMain(t, hwnd, func(w *window) {
		in := w.focusedField()
		if in == nil || in.v.viewProps().TestID != "behind" || in.model.text != "" {
			t.Errorf("the field behind has focus %v, want it back with no text", in != nil)
		}
	})
}

// TestAlertFieldRequired keeps every action but the cancel one from the mouse, Return and Tab while a required field is empty.
func TestAlertFieldRequired(t *testing.T) {
	const title = "nsgo-alert-required"
	hwnd := startAlertField(t, title, core.AlertInput{Value: "Trip", SelectAll: true, Required: true})
	postKey(hwnd, vkBack) // the selected text goes
	waitForAlertText(t, hwnd, "")
	press := func(i int) {
		onMain(t, hwnd, func(w *window) {
			r := w.alert.buttons[i]
			at := uintptr(uint32(w.px(driver.Points(r.top+4)))<<16 | uint32(w.px(driver.Points(r.left+4))))
			postMessageW.Call(hwnd, wmLButtonDown, mkLButton, at)
			postMessageW.Call(hwnd, wmLButtonUp, 0, at)
		})
	}
	postKey(hwnd, vkReturn)
	press(2)
	var stops []int
	for range 3 {
		onMain(t, hwnd, func(w *window) {
			if w.alert == nil {
				t.Fatal("a disabled action answered the alert")
			}
			w.alertKey(vkTab, false, false, false)
			stops = append(stops, w.alert.focus)
		})
	}
	if want := []int{0, -1, 0}; !slices.Equal(stops, want) {
		t.Errorf("Tab went to %v, want Cancel and the field alone, %v", stops, want)
	}
	onMain(t, hwnd, func(w *window) { w.alertKey(vkTab, false, true, false) })
	postKey(hwnd, '7')
	waitForAlertText(t, hwnd, "7")
	press(1)
	waitForTitle(t, hwnd, title+"|1 7", 5*time.Second)
}

// TestAlertFieldMenuKey opens the edit menu of the alert's field with the menu key, and none while a button has the keys.
func TestAlertFieldMenuKey(t *testing.T) {
	const title = "nsgo-alert-menu-key"
	hwnd := startAlertField(t, title, core.AlertInput{Value: "Trip"})
	var pid uint32
	getWindowThreadProcessID.Call(hwnd, uintptr(unsafe.Pointer(&pid)))
	shows := func() bool {
		for m := uintptr(0); ; {
			m, _, _ = findWindowExW.Call(0, m, uintptr(unsafe.Pointer(wide("#32768"))), 0)
			if m == 0 {
				return false
			}
			var owner uint32
			if getWindowThreadProcessID.Call(m, uintptr(unsafe.Pointer(&owner))); owner == pid {
				return true
			}
		}
	}
	postMessageW.Call(hwnd, wmContextMenu, hwnd, contextFromKey)
	for deadline := time.Now().Add(3 * time.Second); !shows(); time.Sleep(20 * time.Millisecond) {
		if time.Now().After(deadline) {
			t.Fatal("the field's menu does not show")
		}
	}
	onMain(t, hwnd, func(*window) { endMenu.Call() })
	for deadline := time.Now().Add(3 * time.Second); shows(); time.Sleep(20 * time.Millisecond) {
		if time.Now().After(deadline) {
			t.Fatal("the field's menu does not close")
		}
	}
	onMain(t, hwnd, func(w *window) { w.alertKey(vkTab, false, false, false) })
	postMessageW.Call(hwnd, wmContextMenu, hwnd, contextFromKey)
	time.Sleep(200 * time.Millisecond)
	if shows() {
		onMain(t, hwnd, func(*window) { endMenu.Call() })
		t.Error("a menu shows while a button has the keys")
	}
}

// TestAlertFieldUnderTheCamera gives the alert's field its keys back once a camera that showed over it closes, and the field behind the alert its own once the alert does.
func TestAlertFieldUnderTheCamera(t *testing.T) {
	stubCamera(t)
	const title = "nsgo-alert-camera"
	hwnd := startAlertField(t, title, core.AlertInput{})
	postKey(hwnd, '1')
	waitForAlertText(t, hwnd, "1")
	onMain(t, hwnd, func(w *window) {
		behind, field := w.alertRestore, w.alertField()
		if behind == nil {
			t.Fatal("the field behind does not get the focus back")
		}
		w.openCamera(&shownScanner{w: w, id: 1, photo: &driver.PickRequest{}, focus: scanShutterButton})
		if w.focusedField() != nil {
			t.Error("a field has the keys under the camera")
		}
		w.endScanner(w.scanner)
		if w.focusedField() != field || w.alert.focus >= 0 {
			t.Error("the alert's field did not get the focus back from the camera")
		}
		if w.alertRestore != behind {
			t.Error("the field behind the alert no longer gets the focus back")
		}
		w.answerAlert(0)
		if w.focusedField() != behind {
			t.Error("the field behind did not get the focus back from the alert")
		}
	})
}

// TestAlertFieldKeepsTheFocus leaves the alert's field its focus while the app moves the focus and blurs behind it, which decides who gets it after.
func TestAlertFieldKeepsTheFocus(t *testing.T) {
	const title = "nsgo-alert-focus"
	hwnd := startAlertField(t, title, core.AlertInput{})
	onMain(t, hwnd, func(w *window) {
		behind := w.alertRestore
		if behind == nil {
			t.Fatal("the field behind does not get the focus back")
		}
		w.blurAll()
		w.checkFocus()
		if w.focusedField() != w.alertField() || w.alertRestore != nil {
			t.Error("a blur behind the alert took its field's focus")
		}
		w.focusView(behind.v)
		w.checkFocus()
		if w.focusedField() != w.alertField() || w.alertRestore != behind {
			t.Error("a focus behind the alert took its field's focus")
		}
	})
	postKey(hwnd, vkEscape)
	waitForTitle(t, hwnd, title+"|0 ", 5*time.Second)
	waitForAlert(t, hwnd, "the field behind did not get the focus back", func(w *window) bool {
		in := w.focusedField()
		return in != nil && in.v.viewProps().TestID == "behind"
	})
}

// TestSpaceOnAnAlertButtonTypesNothing answers an alert with Space, whose character must not reach the field that has the focus again.
func TestSpaceOnAnAlertButtonTypesNothing(t *testing.T) {
	const title = "nsgo-alert-space"
	hwnd := startAlertField(t, title, core.AlertInput{Value: "Trip"})
	postKey(hwnd, vkTab)
	waitForAlert(t, hwnd, "Tab left the field focused", func(w *window) bool { return w.alert.focus == 0 })
	postKey(hwnd, vkSpace)
	waitForTitle(t, hwnd, title+"|0 Trip", 5*time.Second)
	postKey(hwnd, '5')
	got := ""
	waitForAlert(t, hwnd, "the field behind took no text", func(w *window) bool {
		if in := w.focusedField(); in != nil {
			got = in.model.text
		}
		return got != ""
	})
	if got != "5" {
		t.Errorf("the field behind holds %q, want 5 alone", got)
	}
}

// TestUIAAlertField reads and sets an alert's field as Narrator does: an edit named by its placeholder, else the alert's title, with the focus, beside buttons that are off while it is required and empty.
func TestUIAAlertField(t *testing.T) {
	if testing.Short() {
		t.Skip("opens a window")
	}
	for _, tc := range []struct{ placeholder, name string }{{"Trip's name", "Trip's name"}, {"", "Rename"}} {
		title := "nsgo-uia-alert-field-" + tc.name
		hwnd := startApp(t, title, alertFieldApp(title, core.AlertInput{Placeholder: tc.placeholder, Required: true}), 480, 360)
		c := startTreeClient(t, hwnd)
		c.waitForTree("50004  focused")
		showUIAAlerts(t, hwnd)
		shown := c.waitForTree("50032 Rename dialog", "50020 Name the trip", "50004 "+tc.name+" focused", "50000 Cancel", "50000 Copy disabled", "50000 Save disabled")
		c.waitForFocus(tc.name)
		on := func(i int) (enabled any) {
			c.do(func() { enabled, _ = clientProperty(shown[i].el, propIsEnabled) })
			return enabled
		}
		if on(3) != true || on(5) != false {
			t.Errorf("Cancel enabled %v and Save %v while the required field is empty", on(3), on(5))
		}
		onMain(t, hwnd, func(w *window) {
			e := w.dialogElement(w.alert, dialogFieldPart)
			if e.pattern(iidValueProvider) == nil || e.pattern(iidTextProvider) == nil {
				t.Error("the field has no Value or no Text pattern")
			}
			if hr := uiaSetFieldValue(&e.value, wide("Lisbon")); failed(hr) {
				t.Error(hresultError("SetValue", hr))
			}
			var text uintptr
			uiaFieldValue(&e.value, &text)
			if got := w.alert.text(); got != "Lisbon" || text == 0 {
				t.Errorf("the field holds %q", got)
			}
			sysFreeString.Call(text)
		})
		if on(5) != true {
			t.Error("Save is still off with text in the field")
		}
		if hr := c.invoke(shown[5]); failed(hr) {
			t.Fatal(hresultError("Invoke", hr))
		}
		waitForTitle(t, hwnd, title+"|2 Lisbon", 5*time.Second)
	}
}

// TestAlertFieldSecure shows bullets for a secure field's text, keeps it off the clipboard and from the input method, and tells assistive technology it is a password without reading it out.
func TestAlertFieldSecure(t *testing.T) {
	const title = "nsgo-alert-secure"
	hwnd := startAlertField(t, title, core.AlertInput{Value: "hunter", Placeholder: "Password", Secure: true})
	postKey(hwnd, '2')
	waitForAlertText(t, hwnd, "hunter2")
	onMain(t, hwnd, func(w *window) {
		in := w.alertField()
		if !in.masked() || w.imeState.enabled {
			t.Errorf("masked %v with the input method on %v", in.masked(), w.imeState.enabled)
		}
		w.setClipboard("keep")
		w.alertKey('A', true, false, false)
		w.alertKey('C', true, false, false)
		w.alertKey('X', true, false, false)
		if got := w.alert.text(); got != "hunter2" {
			t.Errorf("Ctrl+X left %q", got)
		}
		e := w.dialogElement(w.alert, dialogFieldPart)
		if e.pattern(iidTextProvider) != nil {
			t.Error("assistive technology gets the text through the Text pattern")
		}
		var text uintptr
		if uiaFieldValue(&e.value, &text); text != 0 {
			t.Error("assistive technology gets the text through the Value pattern")
			sysFreeString.Call(text)
		}
		if s := e.dialogSpec(); !s.password || s.name != "Password" {
			t.Errorf("the field is %q, a password %v", s.name, s.password)
		}
		w.alertKey(vkEnd, false, false, false)
		w.alertKey('V', true, false, false)
	})
	waitForAlertText(t, hwnd, "hunter2keep")
	postKey(hwnd, vkReturn)
	waitForTitle(t, hwnd, title+"|2 hunter2keep", 5*time.Second)
}
