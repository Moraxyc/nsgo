//go:build windows

package windows

import (
	"bufio"
	"fmt"
	"math"
	"os"
	"os/exec"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"
	"unsafe"

	"github.com/nsgo-dev/nsgo/base"
	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/internal/driver"
)

// A UI Automation client, as Narrator is one: UIAutomationClient.h's IUIAutomation, IUIAutomationElement and IUIAutomationElementArray, and a property-changed event handler made here. The handler's VARIANT comes by value, which x64 and arm64 pass as a pointer to a copy and 386 pushes, four words (propertyChangedSlot).
var (
	clsidCUIAutomation                    = parseGUID("ff48dba4-60ef-4201-aa87-54103eef594e")
	clsidCUIAutomation8                   = parseGUID("e22ad333-b25f-460c-83d0-0581107395c9")
	iidUIAutomation                       = parseGUID("30cbe57d-d9d0-452a-ab13-7ac5ac4825ee")
	iidUIAutomation5                      = parseGUID("25f700c8-d816-4057-a9dc-3cbdee77e256")
	iidUIAutomationPropertyChangedHandler = parseGUID("40cd37d4-c756-4b0c-8c6f-bddfeeb13b50")
	iidUIAutomationEventHandler           = parseGUID("146c3c17-f12e-4e22-8c27-f894b9b79c69")
	iidUIAutomationNotificationHandler    = parseGUID("c7cb2637-e6c2-4d0c-85de-4948c02175c7")
)

const (
	uiaGetRootElement                          = 5
	uiaElementFromHandle                       = 6
	uiaGetFocusedElement                       = 8
	uiaCreateTrueCondition                     = 21
	uiaAddAutomationEventHandler               = 32
	uiaAddPropertyChangedEventHandlerNativeArr = 34
	uiaRemoveAllEventHandlers                  = 41
	uiaAddNotificationEventHandler             = 68
	uiaElementFindAll                          = 6
	uiaArrayLength                             = 3
	treeScopeDescendants                       = 4
	treeScopeSubtree                           = 7
)

// uiaClientSetup bounds how long a test's UI Automation client takes to reach the window and register its handler, and to unregister it. On a hosted Windows runner IUIAutomation::ElementFromHandle has stalled for up to 4 seconds while the window's thread kept serving its messages, each time while Windows Defender was updating its signatures about ten minutes after the runner booted, and for over 20 seconds in a failed run; the stall is the system's, so the bound only has to catch a client that never gets there.
const uiaClientSetup = time.Minute

// propertyEvent is one property-changed event a client heard: the property and its new value.
type propertyEvent struct {
	property int32
	value    string // a BSTR's text, an integer's, a double's or a VARIANT_BOOL's in decimal
}

// propertyHandler is an IUIAutomationPropertyChangedEventHandler: its vtable first, as COM reads it.
type propertyHandler struct {
	vtbl *[4]uintptr
	mu   sync.Mutex
	got  []propertyEvent
}

var propertyHandlerVtbl = [4]uintptr{
	syscall.NewCallback(func(this *propertyHandler, iid *guid, out *uintptr) uintptr {
		if *iid == iidUnknown || *iid == iidUIAutomationPropertyChangedHandler {
			*out = uintptr(unsafe.Pointer(this))
			return sOK
		}
		*out = 0
		return eNoInterface
	}),
	syscall.NewCallback(func(this *propertyHandler) uintptr { return 1 }), // the test owns it
	syscall.NewCallback(func(this *propertyHandler) uintptr { return 1 }),
	propertyChangedSlot(),
}

// heard records the event of property with its new value.
func (h *propertyHandler) heard(property int32, value *variant) {
	e := propertyEvent{property: property}
	switch value.vt {
	case vtBSTR:
		e.value = wideString(*(**uint16)(unsafe.Pointer(&value.val)))
	case vtI4:
		e.value = fmt.Sprint(int32(uint32(value.val)))
	case vtR8:
		e.value = fmt.Sprint(math.Float64frombits(value.val))
	case vtBool:
		e.value = fmt.Sprint(int16(uint16(value.val)))
	default:
		e.value = fmt.Sprintf("vt %d", value.vt)
	}
	h.mu.Lock()
	h.got = append(h.got, e)
	h.mu.Unlock()
}

func (h *propertyHandler) events() []propertyEvent {
	h.mu.Lock()
	defer h.mu.Unlock()
	return slices.Clone(h.got)
}

func uiaPropertyEventsApp(title string) func(*core.Scope) core.Node {
	return func(cx *core.Scope) core.Node {
		changed := core.NewSignal(cx, false)
		cx.Effect(func() { cx.SetTitle(fmt.Sprintf("%s|%v", title, changed.Get())) })
		cx.OnKeyWith("mod+n", core.KeyOptions{When: core.KeyAlways}, func() { changed.Set(true) })
		pick := func(before, after string) func() string {
			return func() string {
				if changed.Get() {
					return after
				}
				return before
			}
		}
		box := core.Style{Width: core.Pt(120), Height: core.Pt(24)}
		return core.View{Style: core.Style{Width: core.Pt(240), Height: core.Pt(400)}, Children: []core.Node{
			core.View{TestID: "play", Role: core.RoleButton, Style: box, LabelFunc: pick("Play", "Pause"), OnPress: func(core.PressEvent) {}},
			core.View{TestID: "grouped", Role: core.RoleButton, Style: box, OnPress: func(core.PressEvent) {},
				Children: []core.Node{core.Text{ContentFunc: pick("Start", "Stop")}}},
			core.View{TestID: "described", Role: core.RoleButton, Style: box, Label: "Info", AccessibilityDescriptionFunc: pick("before", "after")},
			core.View{TestID: "shortcut", Role: core.RoleButton, Style: box, Label: "Search", KeyShortcutsFunc: pick("3", "mod+shift+k alt+left")},
			core.View{TestID: "switch", Role: core.RoleSwitch, Style: box, Label: "Wi-Fi", Checked: changed.Get},
			core.View{TestID: "disclosure", Role: core.RoleButton, Style: box, Label: "More", Expanded: changed.Get},
			core.View{TestID: "tab", Role: core.RoleTab, Style: box, Label: "Tab", Selected: changed.Get},
			core.View{TestID: "current", Role: core.RoleLink, Style: box, Label: "Page 1",
				AccessibilityCurrent: func() core.AccessibilityCurrent {
					if changed.Get() {
						return core.AccessibilityCurrentPage
					}
					return core.AccessibilityCurrentNone
				},
				Invalid: changed.Get},
			core.View{TestID: "slider", Role: core.RoleAdjustable, Style: box, Label: "Volume", AccessibilityValue: func() core.AccessibilityValue {
				if changed.Get() {
					return core.AccessibilityValue{Max: 100, Now: 60}
				}
				return core.AccessibilityValue{Max: 100, Now: 20}
			}},
			core.Input{TestID: "field", Style: box, Value: pick("", "set by the app")},
			core.Input{TestID: "typed", Style: box},
			core.Input{TestID: "secret", Style: box, Masked: true, Value: pick("", "hunter2")},
		}}
	}
}

// TestUIAPropertyChangedEvents listens as Narrator does, with IUIAutomation::AddPropertyChangedEventHandler on the window's subtree once it has seen every element, and checks that changing the elements' labels, a text a button groups, a description, shortcuts, toggle, expanded and selected states, a range's value and fields' text raises the matching events, the user's typing too, and that a masked field's text is not sent.
func TestUIAPropertyChangedEvents(t *testing.T) {
	if testing.Short() {
		t.Skip("opens a window")
	}
	const title = "nsgo-uia-property-events"
	hwnd := startApp(t, title, uiaPropertyEventsApp(title), 240, 400)
	waitForTitle(t, hwnd, title+"|false", 5*time.Second)

	// The client runs on a thread of its own, in the multithreaded apartment: the window's thread answers its calls.
	handler := &propertyHandler{vtbl: &propertyHandlerVtbl}
	listening, stop, stopped := make(chan error, 1), make(chan struct{}), make(chan struct{})
	go func() {
		defer close(stopped)
		runtime.LockOSThread()
		defer runtime.UnlockOSThread()
		const coinitMultithreaded = 0
		coInitializeEx.Call(0, coinitMultithreaded)
		defer coUninitialize.Call()
		var automation, root, condition, all *comObject
		if hr, _, _ := coCreateInstance.Call(uintptr(unsafe.Pointer(&clsidCUIAutomation)), 0, clsctxInprocServer,
			uintptr(unsafe.Pointer(&iidUIAutomation)), uintptr(unsafe.Pointer(&automation))); failed(hr) {
			listening <- hresultError("CoCreateInstance(CUIAutomation)", hr)
			return
		}
		defer releaseAll(&all, &condition, &root, &automation)
		if hr := automation.call(uiaElementFromHandle, hwnd, uintptr(unsafe.Pointer(&root))); failed(hr) || root == nil {
			listening <- hresultError("ElementFromHandle", hr)
			return
		}
		// Reading the tree gives the client every element, as Narrator holds the ones it reads.
		if hr := automation.call(uiaCreateTrueCondition, uintptr(unsafe.Pointer(&condition))); failed(hr) {
			listening <- hresultError("CreateTrueCondition", hr)
			return
		}
		if hr := root.call(uiaElementFindAll, treeScopeDescendants, condition.ptr(), uintptr(unsafe.Pointer(&all))); failed(hr) || all == nil {
			listening <- hresultError("FindAll", hr)
			return
		}
		properties := []int32{propName, propFullDescription, propAcceleratorKey, propAriaProperties, propIsDataValidForForm, propToggleState, propExpandCollapseState,
			propSelectionItemSelected, propRangeValueValue, propValueValue}
		if hr := automation.call(uiaAddPropertyChangedEventHandlerNativeArr, root.ptr(), treeScopeSubtree, 0,
			uintptr(unsafe.Pointer(handler)), uintptr(unsafe.Pointer(&properties[0])), uintptr(len(properties))); failed(hr) {
			listening <- hresultError("AddPropertyChangedEventHandlerNativeArray", hr)
			return
		}
		listening <- nil
		<-stop
		automation.call(uiaRemoveAllEventHandlers)
	}()
	defer func() {
		close(stop)
		select {
		case <-stopped:
		case <-time.After(uiaClientSetup):
			t.Error("the client did not remove its handler")
		}
	}()
	select {
	case err := <-listening:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(uiaClientSetup):
		t.Fatal("the client did not start listening")
	}

	byTestID := func(w *window, id string) *view {
		for _, v := range w.views {
			if v != nil && !v.deleted && v.viewProps().TestID == id {
				return v
			}
		}
		return nil
	}
	onMain(t, hwnd, func(w *window) {
		if !uiaListening() {
			t.Error("UiaClientsAreListening is false with a handler registered")
		}
		for _, id := range []string{"play", "grouped", "switch", "slider", "field", "secret"} {
			if v := byTestID(w, id); v == nil || w.uia[uiaKey(v.id, 0)] == nil {
				t.Errorf("the client was not given %s's element", id)
			}
		}
		for _, b := range w.keys {
			if b.Key == "mod+n" {
				w.engine.Dispatch(driver.Event{Kind: driver.EventKey, Count: b.ID})
			}
		}
	})
	waitForTitle(t, hwnd, title+"|true", 5*time.Second)
	onMain(t, hwnd, func(w *window) {
		if v := byTestID(w, "typed"); v != nil && v.field != nil {
			v.field.insert("hi")
		} else {
			t.Error("no typed field")
		}
	})

	want := []propertyEvent{
		{propName, "Pause"},
		{propName, "Stop"},
		{propFullDescription, "after"},
		{propAcceleratorKey, "Ctrl+Shift+K Alt+Left"},
		{propAriaProperties, "current=page;invalid=true"},
		{propIsDataValidForForm, "0"},
		{propToggleState, "1"},
		{propExpandCollapseState, "1"},
		{propSelectionItemSelected, "-1"},
		{propRangeValueValue, "60"},
		{propValueValue, "set by the app"},
		{propValueValue, "hi"},
	}
	deadline := time.Now().Add(5 * time.Second)
	var got []propertyEvent
	for {
		got = handler.events()
		missing := slices.DeleteFunc(slices.Clone(want), func(e propertyEvent) bool { return slices.Contains(got, e) })
		if len(missing) == 0 {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("missing events %v; heard %v", missing, got)
		}
		time.Sleep(20 * time.Millisecond)
	}
	for _, e := range got {
		if e.property == propValueValue && e.value == "hunter2" {
			t.Error("the masked field's text was sent")
		}
	}
}

type notificationEvent struct {
	kind       int32
	processing int32
	display    string
	activity   string
}

type notificationHandler struct {
	vtbl *[4]uintptr
	mu   sync.Mutex
	got  []notificationEvent
}

var notificationHandlerVtbl = [4]uintptr{
	syscall.NewCallback(func(this *notificationHandler, iid *guid, out *uintptr) uintptr {
		if *iid == iidUnknown || *iid == iidUIAutomationNotificationHandler {
			*out = uintptr(unsafe.Pointer(this))
			return sOK
		}
		*out = 0
		return eNoInterface
	}),
	syscall.NewCallback(func(this *notificationHandler) uintptr { return 1 }),
	syscall.NewCallback(func(this *notificationHandler) uintptr { return 1 }),
	syscall.NewCallback(func(this *notificationHandler, sender uintptr, kind, processing uintptr, display, activity *uint16) uintptr {
		this.mu.Lock()
		this.got = append(this.got, notificationEvent{
			kind:       int32(kind),
			processing: int32(processing),
			display:    wideString(display),
			activity:   wideString(activity),
		})
		this.mu.Unlock()
		return sOK
	}),
}

func (h *notificationHandler) events() []notificationEvent {
	h.mu.Lock()
	defer h.mu.Unlock()
	return slices.Clone(h.got)
}

// TestUIANotificationEvent verifies that Scope.Announce delivers a UI Automation
// notification event to an IUIAutomation5::AddNotificationEventHandler client.
func TestUIANotificationEvent(t *testing.T) {
	if testing.Short() {
		t.Skip("opens a window")
	}
	const title = "nsgo-uia-notification"
	hwnd := startApp(t, title, func(cx *core.Scope) core.Node {
		n := core.NewSignal(cx, 0)
		cx.Effect(func() {
			if v := n.Get(); v > 0 {
				cx.SetTitle(fmt.Sprintf("%s|%d", title, v))
			}
		})
		cx.OnKeyWith("mod+n", core.KeyOptions{When: core.KeyAlways}, func() {
			n.Set(n.Get() + 1)
			cx.Announce("file uploaded")
		})
		return core.View{Style: core.Style{Width: core.Pt(240), Height: core.Pt(120)}, Children: []core.Node{
			core.Text{Content: "hello"},
		}}
	}, 240, 120)

	handler := &notificationHandler{vtbl: &notificationHandlerVtbl}
	listening, stop, stopped := make(chan error, 1), make(chan struct{}), make(chan struct{})
	go func() {
		defer close(stopped)
		runtime.LockOSThread()
		defer runtime.UnlockOSThread()
		const coinitMultithreaded = 0
		coInitializeEx.Call(0, coinitMultithreaded)
		defer coUninitialize.Call()
		var automation, root *comObject
		if hr, _, _ := coCreateInstance.Call(uintptr(unsafe.Pointer(&clsidCUIAutomation8)), 0, clsctxInprocServer,
			uintptr(unsafe.Pointer(&iidUIAutomation5)), uintptr(unsafe.Pointer(&automation))); failed(hr) {
			listening <- hresultError("CoCreateInstance(CUIAutomation8)", hr)
			return
		}
		defer releaseAll(&root, &automation)
		if hr := automation.call(uiaElementFromHandle, hwnd, uintptr(unsafe.Pointer(&root))); failed(hr) || root == nil {
			listening <- hresultError("ElementFromHandle", hr)
			return
		}
		if hr := automation.call(uiaAddNotificationEventHandler, root.ptr(), treeScopeSubtree, 0, uintptr(unsafe.Pointer(handler))); failed(hr) {
			listening <- hresultError("AddNotificationEventHandler", hr)
			return
		}
		listening <- nil
		<-stop
		automation.call(uiaRemoveAllEventHandlers)
	}()
	defer func() {
		close(stop)
		select {
		case <-stopped:
		case <-time.After(uiaClientSetup):
			t.Error("the client did not remove its handler")
		}
	}()
	select {
	case err := <-listening:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(uiaClientSetup):
		t.Fatal("the client did not start listening")
	}

	onMain(t, hwnd, func(w *window) {
		var opts int32
		uiaProviderOptions(&w.element(0, 0).simple, &opts)
		if opts&providerServer == 0 || opts&0x1 != 0 {
			t.Errorf("ProviderOptions = 0x%x, want ServerSideProvider (0x2) without ClientSideProvider (0x1)", opts)
		}
		for _, b := range w.keys {
			if b.Key == "mod+n" {
				w.engine.Dispatch(driver.Event{Kind: driver.EventKey, Count: b.ID})
			}
		}
	})
	waitForTitle(t, hwnd, title+"|1", 5*time.Second)

	deadline := time.Now().Add(5 * time.Second)
	for {
		got := handler.events()
		for _, e := range got {
			if e.display == "file uploaded" && e.activity == "nsgo.announce" {
				return
			}
		}
		if time.Now().After(deadline) {
			t.Fatalf("did not receive notification; got=%+v", got)
		}
		time.Sleep(20 * time.Millisecond)
	}
}

// TestUIANotificationOutOfProcess verifies that Scope.Announce reaches a UIA
// client running in a separate process (as Narrator does), both when listening
// on the desktop root and on the app's window element.
func TestUIANotificationOutOfProcess(t *testing.T) {
	if mode := os.Getenv("NSGO_UIA_CLIENT_MODE"); mode != "" {
		runExternalUIAClient(mode)
		return
	}
	if testing.Short() {
		t.Skip("opens a window")
	}
	for _, mode := range []string{"desktop", "hwnd"} {
		t.Run(mode, func(t *testing.T) {
			if mode == "desktop" {
				var session uint32
				if r, _, _ := processIDToSession.Call(uintptr(os.Getpid()), uintptr(unsafe.Pointer(&session))); r != 0 && session == 0 {
					t.Skip("desktop-root UIA notifications require an interactive desktop session")
				}
			}
			title := "nsgo-uia-oop-" + mode
			hwnd := startApp(t, title, func(cx *core.Scope) core.Node {
				n := core.NewSignal(cx, 0)
				cx.Effect(func() {
					if v := n.Get(); v > 0 {
						cx.SetTitle(fmt.Sprintf("%s|%d", title, v))
					}
				})
				cx.OnKeyWith("mod+n", core.KeyOptions{When: core.KeyAlways}, func() {
					n.Set(n.Get() + 1)
					cx.Announce("oop-announced-" + mode)
				})
				return core.View{Style: core.Style{Width: core.Pt(240), Height: core.Pt(120)}, Children: []core.Node{
					core.Text{Content: "hello"},
				}}
			}, 240, 120)

			exe, err := os.Executable()
			if err != nil {
				t.Fatal(err)
			}
			cmd := exec.Command(exe, "-test.run=^TestUIANotificationOutOfProcess$")
			cmd.Env = append(os.Environ(),
				"NSGO_UIA_CLIENT_MODE="+mode,
				"NSGO_UIA_TARGET_HWND="+strconv.FormatUint(uint64(hwnd), 10),
			)
			stdout, err := cmd.StdoutPipe()
			if err != nil {
				t.Fatal(err)
			}
			cmd.Stderr = os.Stderr
			if err := cmd.Start(); err != nil {
				t.Fatal(err)
			}
			defer func() {
				_ = cmd.Process.Kill()
				_ = cmd.Wait()
			}()

			ready := make(chan string, 1)
			events := make(chan string, 16)
			go func() {
				sc := bufio.NewScanner(stdout)
				for sc.Scan() {
					line := sc.Text()
					if strings.HasPrefix(line, "UIA_READY") || strings.HasPrefix(line, "UIA_ERR ") {
						ready <- line
					} else if after, ok := strings.CutPrefix(line, "UIA_EVENT "); ok {
						events <- after
					}
				}
			}()

			select {
			case line := <-ready:
				if strings.HasPrefix(line, "UIA_ERR ") {
					t.Fatalf("external client failed: %s", line)
				}
			case <-time.After(uiaClientSetup):
				t.Fatal("external client did not become ready")
			}

			onMain(t, hwnd, func(w *window) {
				for _, b := range w.keys {
					if b.Key == "mod+n" {
						w.engine.Dispatch(driver.Event{Kind: driver.EventKey, Count: b.ID})
					}
				}
			})
			waitForTitle(t, hwnd, title+"|1", 5*time.Second)

			want := "oop-announced-" + mode
			deadline := time.After(5 * time.Second)
			var got []string
			for {
				select {
				case ev := <-events:
					got = append(got, ev)
					if strings.Contains(ev, want) {
						return
					}
				case <-deadline:
					t.Fatalf("mode=%s did not receive %q; got=%v", mode, want, got)
				}
			}
		})
	}
}

func runExternalUIAClient(mode string) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	coInitializeEx.Call(0, 0) // COINIT_MULTITHREADED
	defer coUninitialize.Call()
	var automation, target *comObject
	if hr, _, _ := coCreateInstance.Call(uintptr(unsafe.Pointer(&clsidCUIAutomation8)), 0, clsctxInprocServer,
		uintptr(unsafe.Pointer(&iidUIAutomation5)), uintptr(unsafe.Pointer(&automation))); failed(hr) {
		fmt.Printf("UIA_ERR CoCreateInstance 0x%08x\n", uint32(hr))
		return
	}
	defer releaseAll(&target, &automation)
	if mode == "desktop" {
		if hr := automation.call(uiaGetRootElement, uintptr(unsafe.Pointer(&target))); failed(hr) || target == nil {
			fmt.Printf("UIA_ERR GetRootElement 0x%08x\n", uint32(hr))
			return
		}
	} else {
		hwndVal, _ := strconv.ParseUint(os.Getenv("NSGO_UIA_TARGET_HWND"), 10, 64)
		if hr := automation.call(uiaElementFromHandle, uintptr(hwndVal), uintptr(unsafe.Pointer(&target))); failed(hr) || target == nil {
			fmt.Printf("UIA_ERR ElementFromHandle 0x%08x\n", uint32(hr))
			return
		}
	}
	handler := &notificationHandler{vtbl: &notificationHandlerVtbl}
	if hr := automation.call(uiaAddNotificationEventHandler, target.ptr(), treeScopeSubtree, 0, uintptr(unsafe.Pointer(handler))); failed(hr) {
		fmt.Printf("UIA_ERR AddNotificationEventHandler 0x%08x\n", uint32(hr))
		return
	}
	fmt.Printf("UIA_READY mode=%s\n", mode)
	seen := 0
	deadline := time.Now().Add(15 * time.Second)
	for time.Now().Before(deadline) {
		evs := handler.events()
		for seen < len(evs) {
			e := evs[seen]
			fmt.Printf("UIA_EVENT kind=%d proc=%d display=%q activity=%q\n", e.kind, e.processing, e.display, e.activity)
			seen++
		}
		time.Sleep(20 * time.Millisecond)
	}
	automation.call(uiaRemoveAllEventHandlers)
}

type automationEventHandler struct {
	vtbl *[4]uintptr
	mu   sync.Mutex
	got  []string
}

var automationEventHandlerVtbl = [4]uintptr{
	syscall.NewCallback(func(this *automationEventHandler, iid *guid, out *uintptr) uintptr {
		if *iid == iidUnknown || *iid == iidUIAutomationEventHandler {
			*out = uintptr(unsafe.Pointer(this))
			return sOK
		}
		*out = 0
		return eNoInterface
	}),
	syscall.NewCallback(func(this *automationEventHandler) uintptr { return 1 }),
	syscall.NewCallback(func(this *automationEventHandler) uintptr { return 1 }),
	syscall.NewCallback(func(this *automationEventHandler, sender *comObject, eventID uintptr) uintptr {
		if sender == nil {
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

func (h *automationEventHandler) events() []string {
	h.mu.Lock()
	defer h.mu.Unlock()
	return slices.Clone(h.got)
}

// TestUIAListFocusAndSelectionEvents verifies that arrowing through a focused
// base.List moves UI Automation focus to each reached row (raising
// AutomationFocusChangedEvent and ElementSelectedEvent) while keyboard focus
// remains on the list container (#7844).
func TestUIAListFocusAndSelectionEvents(t *testing.T) {
	if testing.Short() {
		t.Skip("opens a window")
	}
	const title = "nsgo-uia-list-focus"
	var sel *base.Selection
	name := func(i int) string { return fmt.Sprintf("Row %d", i+1) }
	hwnd := startApp(t, title, func(cx *core.Scope) core.Node {
		sel = base.NewSelection(cx, false)
		cx.Effect(func() {
			cx.SetTitle(fmt.Sprintf("%s|%v", title, sel.Cursor()))
		})
		return base.List{
			TestID:        "rows",
			Label:         "Rows",
			Count:         func() int { return 6 },
			Selection:     sel,
			RowLabel:      name,
			EstimatedSize: 32,
			Row: func(cx *core.Scope, row core.ListRow) core.Node {
				return core.Text{ContentFunc: func() string { return name(row.Index()) }}
			},
			Style:     core.Style{Width: core.Pt(320), Height: core.Pt(240)},
			ItemStyle: core.Style{Height: core.Pt(32)},
		}
	}, 320, 240)
	waitForTitle(t, hwnd, title+"|<nil>", 5*time.Second)

	focus := &focusHandler{vtbl: &focusHandlerVtbl}
	selected := &automationEventHandler{vtbl: &automationEventHandlerVtbl}
	listening, stop, stopped := make(chan error, 1), make(chan struct{}), make(chan struct{})
	go func() {
		defer close(stopped)
		runtime.LockOSThread()
		defer runtime.UnlockOSThread()
		coInitializeEx.Call(0, 0)
		defer coUninitialize.Call()
		var automation, root *comObject
		if hr, _, _ := coCreateInstance.Call(uintptr(unsafe.Pointer(&clsidCUIAutomation)), 0, clsctxInprocServer,
			uintptr(unsafe.Pointer(&iidUIAutomation)), uintptr(unsafe.Pointer(&automation))); failed(hr) {
			listening <- hresultError("CoCreateInstance(CUIAutomation)", hr)
			return
		}
		defer releaseAll(&root, &automation)
		if hr := automation.call(uiaElementFromHandle, hwnd, uintptr(unsafe.Pointer(&root))); failed(hr) || root == nil {
			listening <- hresultError("ElementFromHandle", hr)
			return
		}
		if hr := automation.call(uiaAddFocusChangedEventHandler, 0, uintptr(unsafe.Pointer(focus))); failed(hr) {
			listening <- hresultError("AddFocusChangedEventHandler", hr)
			return
		}
		if hr := automation.call(uiaAddAutomationEventHandler, eventElementSelected, root.ptr(), treeScopeSubtree, 0, uintptr(unsafe.Pointer(selected))); failed(hr) {
			listening <- hresultError("AddAutomationEventHandler(ElementSelected)", hr)
			return
		}
		listening <- nil
		<-stop
		automation.call(uiaRemoveAllEventHandlers)
	}()
	defer func() {
		close(stop)
		select {
		case <-stopped:
		case <-time.After(uiaClientSetup):
			t.Error("the client did not remove its handlers")
		}
	}()
	select {
	case err := <-listening:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(uiaClientSetup):
		t.Fatal("the client did not start listening")
	}

	// Focus the list container and dispatch Down twice through its key bindings.
	onMain(t, hwnd, func(w *window) {
		for _, v := range w.views {
			if v != nil && !v.deleted && v.viewProps().TestID == "rows" {
				w.focusView(v)
				break
			}
		}
	})
	dispatchKey := func(key string) {
		t.Helper()
		deadline := time.Now().Add(5 * time.Second)
		for {
			sent := false
			onMain(t, hwnd, func(w *window) {
				for _, b := range w.keys {
					if b.Key == key {
						w.engine.Dispatch(driver.Event{Kind: driver.EventKey, Count: b.ID})
						sent = true
						return
					}
				}
			})
			if sent {
				return
			}
			if time.Now().After(deadline) {
				t.Fatalf("key binding %q never registered", key)
			}
			time.Sleep(15 * time.Millisecond)
		}
	}

	dispatchKey("down")
	waitForTitle(t, hwnd, title+"|0", 5*time.Second)
	dispatchKey("down")
	waitForTitle(t, hwnd, title+"|1", 5*time.Second)

	waitEvents := func(label string, read func() []string, want ...string) {
		t.Helper()
		deadline := time.Now().Add(5 * time.Second)
		for {
			got := read()
			ok := true
			for _, w := range want {
				if !slices.Contains(got, w) {
					ok = false
					break
				}
			}
			if ok {
				return
			}
			if time.Now().After(deadline) {
				t.Fatalf("%s = %v, want to contain %v", label, got, want)
			}
			time.Sleep(20 * time.Millisecond)
		}
	}
	waitEvents("UIA focus events", func() []string {
		focus.mu.Lock()
		defer focus.mu.Unlock()
		return slices.Clone(focus.got)
	}, "Row 1", "Row 2")
	waitEvents("UIA ElementSelected events", selected.events, "Row 1", "Row 2")
}
