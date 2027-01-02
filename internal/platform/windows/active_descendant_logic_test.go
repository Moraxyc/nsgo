//go:build windows

package windows

import (
	"testing"
	"unsafe"

	"github.com/nsgo-dev/nsgo/internal/driver"
)

func TestNativeControllerForAndActiveDescendant(t *testing.T) {
	listbox := &view{id: 1, props: &driver.ViewProps{Role: driver.RoleListbox, Label: "Suggestions"}}
	status := &view{id: 2, props: &driver.ViewProps{Role: driver.RoleStatus, Label: "2 results"}}
	opt0 := &view{id: 3, props: &driver.ViewProps{Role: driver.RoleOption, Label: "Alpha"}}
	opt1 := &view{id: 4, props: &driver.ViewProps{Role: driver.RoleOption, Label: "Alpine"}}
	controls := []driver.NodeID{listbox.id, status.id}
	field := &view{
		id:   5,
		kind: driver.KindInput,
		props: &driver.ViewProps{
			Role:             driver.RoleCombobox,
			Label:            "Search",
			ActiveDescendant: opt0.id,
			Controls:         &controls,
		},
	}
	w := &window{
		views:        []*view{nil, listbox, status, opt0, opt1, field},
		controlFocus: field,
	}
	provider := w.element(field.id, 0)

	// ControllerFor returns a SAFEARRAY of IRawElementProviderSimple* in declared order.
	var value variant
	if code := uiaGetPropertyValue(&provider.simple, propControllerFor, &value); code != sOK || value.vt != vtUnknown|vtArray {
		t.Fatalf("ControllerFor = %+v, code %x, want vtUnknown|vtArray", value, code)
	}
	arr := uintptr(value.val)
	var slotsPtr *uintptr
	if ret, _, _ := safeArrayAccessData.Call(arr, uintptr(unsafe.Pointer(&slotsPtr))); ret != 0 {
		t.Fatalf("SafeArrayAccessData failed: %x", ret)
	}
	slots := unsafe.Slice(slotsPtr, 2)
	want0 := uintptr(unsafe.Pointer(&w.element(listbox.id, 0).simple))
	want1 := uintptr(unsafe.Pointer(&w.element(status.id, 0).simple))
	if slots[0] != want0 || slots[1] != want1 {
		t.Fatalf("ControllerFor slots = [%x %x], want [%x %x]", slots[0], slots[1], want0, want1)
	}
	safeArrayUnaccessData.Call(arr)
	safeArrayDestroy.Call(arr)

	// Active-descendant announcement speaks the active option without moving focus or selection.
	var notified []struct {
		id       driver.NodeID
		text     string
		activity string
	}
	prevHook := uiaNotifyHook
	uiaNotifyHook = func(el *uiaElement, text, activity string) {
		notified = append(notified, struct {
			id       driver.NodeID
			text     string
			activity string
		}{el.id, text, activity})
	}
	defer func() { uiaNotifyHook = prevHook }()

	w.uiaAnnounceActiveDescendant(field, nil)
	if len(notified) != 1 || notified[0].id != opt0.id || notified[0].text != "Alpha" || notified[0].activity != "nsgo.activeDescendant" {
		t.Fatalf("first active notification = %+v", notified)
	}
	// Keyboard focus stays on the input, and option Selected stays false.
	var focused variant
	uiaGetPropertyValue(&provider.simple, propHasKeyboardFocus, &focused)
	if focused.vt != vtBool || focused.val == 0 {
		t.Fatalf("input HasKeyboardFocus = %+v, want true", focused)
	}
	if w.element(opt0.id, 0).spec(opt0).selected {
		t.Fatal("active option erroneously marked Selected")
	}

	// Switch active descendant to opt1.
	field.ownProps().ActiveDescendant = opt1.id
	w.uiaAnnounceActiveDescendant(field, nil)
	if len(notified) != 2 || notified[1].id != opt1.id || notified[1].text != "Alpine" {
		t.Fatalf("second active notification = %+v", notified)
	}

	// Batch deduplication skips repeating an explicit ItemAnnounce text.
	w.uiaAnnounceActiveDescendant(field, map[string]bool{"Alpine": true})
	if len(notified) != 2 {
		t.Fatalf("duplicate notification emitted: %+v", notified)
	}

	// Unmounting a controlled target omits it; clearing Controls returns vtEmpty.
	status.deleted = true
	value = variant{}
	if code := uiaGetPropertyValue(&provider.simple, propControllerFor, &value); code != sOK || value.vt != vtUnknown|vtArray {
		t.Fatalf("partial ControllerFor = %+v, code %x", value, code)
	}
	arr = uintptr(value.val)
	if ret, _, _ := safeArrayAccessData.Call(arr, uintptr(unsafe.Pointer(&slotsPtr))); ret != 0 {
		t.Fatalf("SafeArrayAccessData partial failed: %x", ret)
	}
	if unsafe.Slice(slotsPtr, 1)[0] != want0 {
		t.Fatal("partial ControllerFor did not keep remaining live target")
	}
	safeArrayUnaccessData.Call(arr)
	safeArrayDestroy.Call(arr)

	field.ownProps().Controls = nil
	field.ownProps().ActiveDescendant = 0
	value = variant{}
	uiaGetPropertyValue(&provider.simple, propControllerFor, &value)
	if value.vt != vtEmpty {
		t.Fatalf("cleared ControllerFor vt = %d, want vtEmpty", value.vt)
	}
	w.uiaAnnounceActiveDescendant(field, nil)
	if len(notified) != 2 {
		t.Fatalf("cleared ActiveDescendant emitted notification: %+v", notified)
	}
}

func TestNativeRowHolderActiveDescendantFocusAndSelection(t *testing.T) {
	for _, role := range []driver.Role{driver.RoleListbox, driver.RoleTree} {
		rowRole := driver.RoleOption
		if role == driver.RoleTree {
			rowRole = driver.RoleTreeItem
		}
		root := &view{id: 1, style: &driver.DefaultViewStyle, props: &driver.ZeroViewProps}
		holder := &view{
			id:     2,
			parent: root,
			style:  &driver.DefaultViewStyle,
			props:  &driver.ViewProps{Role: role, Label: "Rows", Focusable: true},
		}
		r0 := &view{
			id:     3,
			parent: holder,
			style:  &driver.DefaultViewStyle,
			props:  &driver.ViewProps{Role: rowRole, Label: "Row 1", NoFocus: true},
		}
		r1 := &view{
			id:     4,
			parent: holder,
			style:  &driver.DefaultViewStyle,
			props:  &driver.ViewProps{Role: rowRole, Label: "Row 2", NoFocus: true},
		}
		root.children = []*view{holder}
		holder.children = []*view{r0, r1}
		w := &window{
			root:         root.id,
			views:        []*view{nil, root, holder, r0, r1},
			controlFocus: holder,
		}
		root.window, holder.window, r0.window, r1.window = w, w, w, w

		var focusedIDs, selectedIDs []driver.NodeID
		var notified []string
		prevFocus, prevSel, prevNotify := uiaFocusHook, uiaSelectedHook, uiaNotifyHook
		uiaFocusHook = func(el *uiaElement) { focusedIDs = append(focusedIDs, el.id) }
		uiaSelectedHook = func(el *uiaElement) { selectedIDs = append(selectedIDs, el.id) }
		uiaNotifyHook = func(el *uiaElement, text, activity string) { notified = append(notified, text) }
		defer func() {
			uiaFocusHook, uiaSelectedHook, uiaNotifyHook = prevFocus, prevSel, prevNotify
		}()

		// Helper reading GetFocus provider ID.
		getFocusID := func() driver.NodeID {
			var ptr unsafe.Pointer
			if code := uiaGetFocus(&w.element(0, 0).root, &ptr); code != sOK || ptr == nil {
				t.Fatalf("role %v: uiaGetFocus code=%x ptr=%v", role, code, ptr)
			}
			iface := (*uiaIface)(ptr)
			id := iface.el.id
			iface.el.release()
			return id
		}

		// Initially no active descendant: UIA focus is on the container.
		if got := getFocusID(); got != holder.id {
			t.Fatalf("role %v: initial GetFocus = %d, want holder %d", role, got, holder.id)
		}

		// Moving active descendant to r0 moves UIA focus to r0 without changing controlFocus.
		holder.ownProps().ActiveDescendant = r0.id
		r0.ownProps().Selected = true
		w.uiaElementSelected(w.element(r0.id, 0))
		w.uiaAnnounceActiveDescendant(holder, nil)
		if got := getFocusID(); got != r0.id {
			t.Fatalf("role %v: active r0 GetFocus = %d, want %d", role, got, r0.id)
		}
		if w.controlFocus != holder {
			t.Fatalf("role %v: controlFocus moved off holder", role)
		}
		var hasFocus, isFocusable variant
		uiaGetPropertyValue(&w.element(r0.id, 0).simple, propHasKeyboardFocus, &hasFocus)
		uiaGetPropertyValue(&w.element(r0.id, 0).simple, propIsKeyboardFocusable, &isFocusable)
		if hasFocus.val == 0 || isFocusable.val == 0 {
			t.Fatalf("role %v: r0 focus props = focused:%v focusable:%v, want true/true", role, hasFocus.val != 0, isFocusable.val != 0)
		}
		var holderFocus variant
		uiaGetPropertyValue(&w.element(holder.id, 0).simple, propHasKeyboardFocus, &holderFocus)
		if holderFocus.val != 0 {
			t.Fatalf("role %v: holder HasKeyboardFocus = true while r0 is active", role)
		}
		if len(focusedIDs) != 1 || focusedIDs[0] != r0.id {
			t.Fatalf("role %v: focusedIDs = %v, want [%d]", role, focusedIDs, r0.id)
		}
		if len(selectedIDs) != 1 || selectedIDs[0] != r0.id {
			t.Fatalf("role %v: selectedIDs = %v, want [%d]", role, selectedIDs, r0.id)
		}
		if len(notified) != 0 {
			t.Fatalf("role %v: emitted notification alongside focus event: %v", role, notified)
		}

		// Moving active descendant to r1 moves UIA focus to r1.
		holder.ownProps().ActiveDescendant = r1.id
		r0.ownProps().Selected = false
		r1.ownProps().Selected = true
		w.uiaAnnounceActiveDescendant(holder, nil)
		if got := getFocusID(); got != r1.id {
			t.Fatalf("role %v: active r1 GetFocus = %d, want %d", role, got, r1.id)
		}
		if len(focusedIDs) != 2 || focusedIDs[1] != r1.id {
			t.Fatalf("role %v: focusedIDs = %v, want [r0 r1]", role, focusedIDs)
		}

		// Clearing active descendant returns UIA focus to the container.
		holder.ownProps().ActiveDescendant = 0
		w.uiaAnnounceActiveDescendant(holder, nil)
		if got := getFocusID(); got != holder.id {
			t.Fatalf("role %v: cleared GetFocus = %d, want holder %d", role, got, holder.id)
		}
		if len(focusedIDs) != 3 || focusedIDs[2] != holder.id {
			t.Fatalf("role %v: focusedIDs after clear = %v, want [r0 r1 holder]", role, focusedIDs)
		}

		// When the container does not hold keyboard focus, active-descendant updates fall back to UIA notification.
		w.controlFocus = nil
		holder.ownProps().ActiveDescendant = r1.id
		w.uiaAnnounceActiveDescendant(holder, nil)
		if len(notified) != 1 || notified[0] != "Row 2" {
			t.Fatalf("role %v: unfocused notification = %v, want [Row 2]", role, notified)
		}
	}
}
