//go:build windows

package windows

import (
	"cmp"
	"runtime"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"unsafe"

	"github.com/nsgo-dev/nsgo/desktop/locales"
	"github.com/nsgo-dev/nsgo/internal/driver"
	"github.com/nsgo-dev/nsgo/internal/platform/viewtree"
)

// Accessibility is a UI Automation provider tree over the views, as
// NSH's Windows backend has: Windows asks the window for it with
// WM_GETOBJECT, and the answer is the root of server-side providers, one
// per exposed view, made on demand and holding only the window and the
// node, so a node that is gone answers UIA_E_ELEMENTNOTAVAILABLE. With
// UseComThreading they are called on the window's thread.
//
// Which views are elements: texts, labelled images, fields, views that
// take presses, labelled views, every view with a Role and live web views;
// other views are flattened, their elements becoming children of the
// nearest element above. ElementsHidden and hidden views hide a subtree,
// Accessible No only the view. Buttons, links, checkboxes and other
// controls, and Accessible Yes views, group their content as iOS and
// Android do: texts and images inside them name them and are no elements
// of their own. A canvas's named parts are its children. A web view's
// WebView2 host window (found through ICoreWebView2CompositionController2's
// AutomationProvider) is reparented at its view through
// IRawElementProviderHwndOverride so assistive technology traverses into
// and out of the page in tree order.
//
// While an alert or the camera's card shows, which the window draws rather than a view, the root holds only that: a dialog with its message, an alert's text field and its buttons (uiadialog.go).
//
// Each element has a control type, its TestID as the automation id, its Hint as help text, its KeyShortcuts as the accelerator key, which Narrator and NVDA read and which is for shortcuts where the access key is for a label's Alt mnemonic, and the patterns its role and state call for: Invoke (presses), Toggle (Checked, except a radio's, which SelectionItem reports), ExpandCollapse, SelectionItem, RangeValue (a range Value) and Value (fields). An element clients were given raises a property-changed event when its name, description, shortcuts, toggle state, range value, expanded state, selection or field text changes, so a screen reader hears the change on the element it is on. Live regions raise LiveRegionChanged; Announce is a notification.

var (
	uiaCore                                = syscall.NewLazyDLL("uiautomationcore.dll")
	uiaReturnRawElementProvider            = uiaCore.NewProc("UiaReturnRawElementProvider")
	uiaHostProviderFromHwnd                = uiaCore.NewProc("UiaHostProviderFromHwnd")
	uiaRaiseAutomationEvent                = uiaCore.NewProc("UiaRaiseAutomationEvent")
	uiaRaiseAutomationPropertyChangedEvent = uiaCore.NewProc("UiaRaiseAutomationPropertyChangedEvent")
	uiaRaiseStructureChangedEvent          = uiaCore.NewProc("UiaRaiseStructureChangedEvent")
	uiaRaiseNotificationEvent              = uiaCore.NewProc("UiaRaiseNotificationEvent")
	uiaClientsAreListening                 = uiaCore.NewProc("UiaClientsAreListening")
	uiaDisconnectProvider                  = uiaCore.NewProc("UiaDisconnectProvider")
	safeArrayCreateVector                  = oleaut32.NewProc("SafeArrayCreateVector")
	safeArrayAccessData                    = oleaut32.NewProc("SafeArrayAccessData")
	safeArrayUnaccessData                  = oleaut32.NewProc("SafeArrayUnaccessData")
	safeArrayDestroy                       = oleaut32.NewProc("SafeArrayDestroy")
	iidRawElementProviderSimple            = parseGUID("d6dd68d1-86fd-4332-8666-9abedea2d24c")
	iidRawElementProviderSimple2           = parseGUID("a0a839a9-8da1-4a82-806a-8e0d44e79f56")
	iidRawElementProviderFragment          = parseGUID("f7063da8-8359-439c-9297-bbc5299a7d87")
	iidRawElementProviderFragRoot          = parseGUID("620ce2a5-ab8f-40a9-86cb-de3c75599b58")
	iidRawElementProviderHwndOverride      = parseGUID("1d5df27c-8947-4425-b8d9-79787bb460b8")
	iidInvokeProvider                      = parseGUID("54fcb24b-e18e-47a2-b4d3-eccbe77599a2")
	iidToggleProvider                      = parseGUID("56d00bd0-c4f4-433c-a836-1a52a57e0892")
	iidRangeValueProvider                  = parseGUID("36dc7aef-33e6-4691-afe1-2be7274b3d33")
	iidExpandCollapseProvider              = parseGUID("d847d3a5-cab0-4a98-8c32-ecb45c59ad24")
	iidSelectionItemProvider               = parseGUID("2acad808-b2d4-452d-a407-91ff1ad167b2")
	iidSelectionProvider                   = parseGUID("fb8b03af-3bdf-48d4-bd36-1a65793be168")
	iidValueProvider                       = parseGUID("c7935180-6fb3-4201-b174-7df73adbf64a")
	iidTextProvider                        = parseGUID("3589c92c-63f3-4367-99bb-ada653b77cf2")
	iidTextRangeProvider                   = parseGUID("5347ad7b-c355-46f8-aff5-909033582f63")
)

const (
	wmGetObject         = 0x003D
	uiaRootObjectID     = -25
	uiaElementGone      = 0x80040201 // UIA_E_ELEMENTNOTAVAILABLE
	uiaInvalidOperation = 0x80131509 // UIA_E_INVALIDOPERATION
	providerServer      = 0x2        // ProviderOptions_ServerSideProvider
	providerOverride    = 0x8        // ProviderOptions_OverrideProvider
	providerComThread   = 0x20       // ProviderOptions_UseComThreading

	vtEmpty   = 0
	vtI4      = 3
	vtR8      = 5
	vtBSTR    = 8
	vtBool    = 11
	vtUnknown = 13
	vtArray   = 0x2000

	patternInvoke             = 10000
	patternValue              = 10002
	patternRangeValue         = 10003
	patternExpandCollapse     = 10005
	patternSelectionItem      = 10010
	patternSelection          = 10001
	patternToggle             = 10015
	patternText               = 10014
	propTextPatternAvailable  = 30040
	eventTextSelectionChanged = 20014
	eventTextChanged          = 20015

	propRuntimeID             = 30000
	propBoundingRectangle     = 30001
	propProcessID             = 30002
	propControlType           = 30003
	propLocalizedType         = 30004
	propName                  = 30005
	propAcceleratorKey        = 30006
	propHasKeyboardFocus      = 30008
	propIsKeyboardFocusable   = 30009
	propIsEnabled             = 30010
	propAutomationID          = 30011
	propClassName             = 30012
	propHelpText              = 30013
	propIsControlElement      = 30016
	propIsContentElement      = 30017
	propIsOffscreen           = 30022
	propOrientation           = 30023
	propItemStatus            = 30026
	propIsPassword            = 30019
	propNativeWindowHandle    = 30020
	propLabeledBy             = 30018
	propLiveSetting           = 30135
	propPositionInSet         = 30152
	propSizeOfSet             = 30153
	propLevel                 = 30154
	propHeadingLevel          = 30173
	propIsDialog              = 30174
	propFullDescription       = 30159
	propAriaProperties        = 30102
	propIsDataValidForForm    = 30103
	propControllerFor         = 30104
	propValueValue            = 30045
	propRangeValueValue       = 30047
	propExpandCollapseState   = 30070
	propSelectionItemSelected = 30079
	propToggleState           = 30086

	ctButton      = 50000
	ctCheckBox    = 50002
	ctEdit        = 50004
	ctHyperlink   = 50005
	ctImage       = 50006
	ctMenu        = 50009
	ctMenuItem    = 50011
	ctProgressBar = 50012
	ctRadioButton = 50013
	ctSlider      = 50015
	ctSpinner     = 50016
	ctComboBox    = 50003
	ctToolBar     = 50021
	ctTab         = 50018
	ctTabItem     = 50019
	ctText        = 50020
	ctStatusBar   = 50017
	ctList        = 50008
	ctListItem    = 50007
	ctTree        = 50023
	ctTreeItem    = 50024
	ctGroup       = 50026
	ctDataGrid    = 50028
	ctDataItem    = 50029
	ctHeaderItem  = 50035
	ctTable       = 50036
	ctWindow      = 50032
	ctPane        = 50033

	eventFocusChanged     = 20005
	eventElementSelected  = 20012
	eventLiveRegionChange = 20024
	structureInvalidated  = 2 // StructureChangeType_ChildrenInvalidated
	uiaAppendRuntimeID    = 3
	headingLevel1         = 80051
)

// variant is the start of an OLE VARIANT: its type, then its value.
type variant struct {
	vt  uint16
	_   [3]uint16
	val uint64
}

func (v *variant) setInt(i int32) { v.vt, v.val = vtI4, uint64(uint32(i)) }
func (v *variant) setBool(b bool) {
	v.vt, v.val = vtBool, 0
	if b {
		v.val = 0xffff // VARIANT_TRUE
	}
}
func (v *variant) setString(s string) {
	if s == "" {
		return
	}
	b, _, _ := sysAllocString.Call(uintptr(unsafe.Pointer(wide(s))))
	v.vt, v.val = vtBSTR, uint64(b)
}
func (v *variant) setDouble(d float64) {
	v.vt, v.val = vtR8, *(*uint64)(unsafe.Pointer(&d))
}

// uiaRect is UiaRect: the bounds on the screen, in pixels.
type uiaRect struct{ left, top, width, height float64 }

// uiaIface is one interface of an element: its vtable and the element.
type uiaIface struct {
	vtbl *[16]uintptr
	el   *uiaElement
}

// uiaElement is one provider: the window and the view, or a canvas's
// part of it (part 1 is the first), a dialog the window draws or a part of it, or the root (no view and no dialog).
type uiaElement struct {
	simple, simple2, fragment, root, hwndOverride, invoke, toggle, rangeValue, expand, selection, selectionProvider, value, text uiaIface

	refs         atomic.Int32
	disconnected atomic.Bool
	w            *window
	id           driver.NodeID
	dialog       drawnDialog
	part         int
}

// isRoot reports whether e is the window's root.
func (e *uiaElement) isRoot() bool { return e.id == 0 && e.dialog == nil }

var (
	uiaElementsMu sync.Mutex
	uiaElements   = map[*uiaElement]struct{}{}

	disconnectUIAProvider = func(e *uiaElement) {
		if uiaDisconnectProvider.Find() == nil {
			uiaDisconnectProvider.Call(uintptr(unsafe.Pointer(&e.simple)))
		}
		runtime.KeepAlive(e)
	}
)

// addRef increments e's COM reference count and pins e on the 0 -> 1
// transition so GC cannot reclaim it after w.uia drops its lookup entry.
func (e *uiaElement) addRef() int32 {
	uiaElementsMu.Lock()
	n := e.refs.Add(1)
	if n == 1 {
		uiaElements[e] = struct{}{}
	}
	uiaElementsMu.Unlock()
	return n
}

// release decrements e's COM reference count and unpins e when it reaches 0.
func (e *uiaElement) release() int32 {
	uiaElementsMu.Lock()
	n := e.refs.Add(-1)
	if n <= 0 {
		delete(uiaElements, e)
	}
	uiaElementsMu.Unlock()
	return n
}

// uiaKey is an element's key among the window's.
func uiaKey(id driver.NodeID, part int) uint64 { return uint64(id)<<16 | uint64(part) }

// element returns the provider of view id's part, made once.
func (w *window) element(id driver.NodeID, part int) *uiaElement {
	if w.uia == nil {
		w.uia = map[uint64]*uiaElement{}
	}
	k := uiaKey(id, part)
	if e := w.uia[k]; e != nil {
		return e
	}
	e := &uiaElement{w: w, id: id, part: part}
	e.setVtbls()
	w.uia[k] = e
	return e
}

// setVtbls gives e's interfaces their vtables.
func (e *uiaElement) setVtbls() {
	for _, f := range []struct {
		i    *uiaIface
		vtbl *[16]uintptr
	}{{&e.simple, &uiaSimpleVtbl}, {&e.simple2, &uiaSimple2Vtbl}, {&e.fragment, &uiaFragmentVtbl}, {&e.root, &uiaRootVtbl}, {&e.hwndOverride, &uiaHwndOverrideVtbl},
		{&e.invoke, &uiaInvokeVtbl}, {&e.toggle, &uiaToggleVtbl}, {&e.rangeValue, &uiaRangeVtbl},
		{&e.expand, &uiaExpandVtbl}, {&e.selection, &uiaSelectionVtbl}, {&e.selectionProvider, &uiaSelectionProviderVtbl}, {&e.value, &uiaValueVtbl}, {&e.text, &uiaTextVtbl}} {
		f.i.vtbl, f.i.el = f.vtbl, e
	}
}

// getObject answers WM_GETOBJECT for UI Automation.
func (w *window) getObject(wParam, lParam uintptr) (uintptr, bool) {
	if int32(lParam) != uiaRootObjectID || uiaReturnRawElementProvider.Find() != nil {
		return 0, false
	}
	w.checkScreenReaderOnObject()
	root := w.element(0, 0)
	r, _, _ := uiaReturnRawElementProvider.Call(w.hwnd, wParam, lParam, uintptr(unsafe.Pointer(&root.simple)))
	runtime.KeepAlive(root)
	return r, true
}

// alive returns the element's view, nil for the root and a drawn dialog's, and whether the
// element still stands for something.
func (e *uiaElement) alive() (*view, bool) {
	if e.disconnected.Load() || e.w == nil {
		return nil, false
	}
	if e.dialog != nil {
		return nil, e.w.drawnDialog() == e.dialog
	}
	if e.id == 0 {
		return nil, e.w.hwnd != 0
	}
	v := e.w.view(e.id)
	if v == nil || v.deleted {
		return nil, false
	}
	if e.part > len(v.canvasNodes()) {
		return nil, false
	}
	return v, true
}

// IUnknown, shared by every interface: QueryInterface answers from the
// element's interfaces, with IUnknown its simple provider.

func uiaQueryInterface(i *uiaIface, iid *guid, out *unsafe.Pointer) uintptr {
	if out == nil {
		return ePointer
	}
	if iid == nil {
		*out = nil
		return ePointer
	}
	e := i.el
	var to *uiaIface
	switch *iid {
	case iidUnknown, iidRawElementProviderSimple:
		to = &e.simple
	case iidRawElementProviderSimple2:
		to = &e.simple2
	case iidRawElementProviderFragment:
		to = &e.fragment
	case iidRawElementProviderFragRoot:
		if e.isRoot() {
			to = &e.root
		}
	case iidRawElementProviderHwndOverride:
		if e.isRoot() {
			to = &e.hwndOverride
		}
	default:
		if p := e.pattern(*iid); p != nil {
			to = p
		}
	}
	if to == nil {
		*out = nil
		return eNoInterface
	}
	*out = unsafe.Pointer(to)
	e.addRef()
	return sOK
}

func uiaAddRef(i *uiaIface) uintptr { return uintptr(i.el.addRef()) }

// uiaRelease counts down and unpins the element once COM holds no references.
func uiaRelease(i *uiaIface) uintptr { return uintptr(i.el.release()) }

// pattern returns the interface of pattern iid when the element has it.
func (e *uiaElement) pattern(iid guid) *uiaIface {
	v, ok := e.alive()
	if ok && e.dialog != nil && iid == iidInvokeProvider && e.dialogButton() >= 0 {
		return &e.invoke
	}
	if in := e.field(); in != nil {
		switch {
		case iid == iidTextProvider && !in.masked():
			return &e.text
		case iid == iidValueProvider:
			return &e.value
		}
	}
	if !ok || v == nil {
		return nil
	}
	s := e.spec(v)
	switch {
	case iid == iidInvokeProvider && s.invoke:
		return &e.invoke
	case iid == iidToggleProvider && s.toggle >= 0:
		return &e.toggle
	case iid == iidRangeValueProvider && s.ranged:
		return &e.rangeValue
	case iid == iidExpandCollapseProvider && s.expandable:
		return &e.expand
	case iid == iidSelectionItemProvider && s.selectable:
		return &e.selection
	case iid == iidSelectionProvider && s.multiselectable:
		return &e.selectionProvider
	case iid == iidValueProvider && e.part > 0 && s.valueText != "":
		return &e.value
	}
	return nil
}

// field returns the text field e stands for, an input view's or an alert's, or nil.
func (e *uiaElement) field() *textInput {
	v, ok := e.alive()
	switch {
	case ok && e.dialog != nil && e.part == dialogFieldPart:
		return e.dialog.accessField()
	case ok && v != nil && e.part == 0:
		return v.field
	}
	return nil
}

// fieldElement returns the provider of field in, nil when no client asked for it.
func (w *window) fieldElement(in *textInput) *uiaElement {
	if in != w.alertField() {
		return w.uia[uiaKey(in.v.id, 0)]
	}
	if len(w.alert.uia) <= dialogFieldPart {
		return nil
	}
	return w.alert.uia[dialogFieldPart]
}

func patternIID(id uintptr) (guid, bool) {
	switch id {
	case patternText:
		return iidTextProvider, true
	case patternInvoke:
		return iidInvokeProvider, true
	case patternToggle:
		return iidToggleProvider, true
	case patternRangeValue:
		return iidRangeValueProvider, true
	case patternExpandCollapse:
		return iidExpandCollapseProvider, true
	case patternSelectionItem:
		return iidSelectionItemProvider, true
	case patternSelection:
		return iidSelectionProvider, true
	case patternValue:
		return iidValueProvider, true
	}
	return guid{}, false
}

// uiaSpec is what an element exposes.
type uiaSpec struct {
	control                                         int32
	name, help, automationID                        string
	localizedType                                   string
	description                                     string
	accelerator                                     string // the shortcuts, "Ctrl+Shift+K"
	valueText                                       string
	current                                         driver.AccessibilityCurrent
	invalid                                         bool
	busy                                            bool
	enabled, focusable, focused                     bool
	invoke, ranged, expandable                      bool
	selectable, selected, expanded, multiselectable bool
	toggle                                          int32 // ToggleState, -1 for none
	min, max, now, step                             float32
	live                                            driver.LiveRegion
	orientation                                     int32 // OrientationType: none 0, horizontal 1, vertical 2
	level                                           int
	posInSet, setSize                               int
	heading, dialog, password                       bool
}

// headingLevel returns UIA's HeadingLevel enum (HeadingLevel1..HeadingLevel9) for a heading, or 0 for other elements.
func (s uiaSpec) headingLevel() int32 {
	if !s.heading {
		return 0
	}
	if s.level <= 0 {
		return headingLevel1
	}
	return headingLevel1 + int32(min(s.level, 9)-1)
}

// uiaControls are the control types of the roles.
var uiaControls = [...]int32{
	driver.RoleButton: ctButton, driver.RoleLink: ctHyperlink, driver.RoleHeader: ctText, driver.RoleImage: ctImage,
	driver.RoleCheckbox: ctCheckBox, driver.RoleSwitch: ctButton, driver.RoleRadio: ctRadioButton, driver.RoleTab: ctTabItem,
	driver.RoleText: ctText, driver.RoleTextField: ctEdit, driver.RoleRadioGroup: ctGroup, driver.RoleTabList: ctTab,
	driver.RoleMenu: ctMenu, driver.RoleMenuItem: ctMenuItem, driver.RoleDialog: ctWindow, driver.RoleAlert: ctText,
	driver.RoleAdjustable: ctSlider, driver.RoleSpinButton: ctSpinner, driver.RoleCombobox: ctComboBox, driver.RoleProgressBar: ctProgressBar, driver.RoleTable: ctTable,
	driver.RoleGrid: ctDataGrid, driver.RoleTreeGrid: ctDataGrid, driver.RoleRowGroup: ctGroup, driver.RoleRow: ctDataItem,
	driver.RoleColumnHeader: ctHeaderItem, driver.RoleRowHeader: ctHeaderItem, driver.RoleCell: ctText, driver.RoleListbox: ctList,
	driver.RoleOption: ctListItem, driver.RoleGroup: ctGroup, driver.RoleRegion: ctGroup,
	driver.RoleNavigation: ctGroup, driver.RoleTree: ctTree, driver.RoleTreeItem: ctTreeItem,
	driver.RoleToolbar: ctToolBar, driver.RoleMenuItemCheckbox: ctMenuItem, driver.RoleMenuItemRadio: ctMenuItem,
	driver.RoleAlertDialog: ctWindow, driver.RoleStatus: ctStatusBar, driver.RoleSearchField: ctEdit,
	// A tab panel is a pane, as browsers map ARIA's tabpanel.
	driver.RoleTabPanel: ctPane, driver.RoleList: ctList, driver.RoleListItem: ctListItem,
	// UIA has no timer: one is the text it shows.
	driver.RoleTimer: ctText,
}

// groups reports whether role groups the texts and images inside it.
func groups(p *driver.ViewProps, pressable bool) bool {
	switch p.Role {
	case driver.RoleButton, driver.RoleLink, driver.RoleCheckbox, driver.RoleSwitch, driver.RoleRadio, driver.RoleTab,
		driver.RoleMenuItem, driver.RoleHeader, driver.RoleCell, driver.RoleColumnHeader, driver.RoleRowHeader, driver.RoleOption,
		driver.RoleTreeItem, driver.RoleMenuItemCheckbox, driver.RoleMenuItemRadio:
		return true
	case driver.RoleStatus, driver.RoleTimer:
		// A status or timer is named by the texts inside it, as a live region reads them.
		return true
	}
	return p.Accessible == driver.AccessibleYes || p.Role == driver.RoleNone && pressable
}

func takesPresses(v *view) bool {
	return !v.viewProps().LabelPress && (v.events.Has(driver.EventPress) || v.events.Has(driver.EventLongPress))
}

// isElement reports whether v is an element of its own.
func isElement(v *view) bool {
	p := v.viewProps()
	switch {
	case p.Accessible == driver.AccessibleNo:
		return false
	case p.Role != driver.RoleNone, p.Label != "", p.Current != driver.AccessibilityCurrentNone, v.field != nil, takesPresses(v):
		return true
	case v.kind == driver.KindText:
		return v.plain != ""
	case v.kind == driver.KindCanvas:
		return len(v.canvasNodes()) > 0
	case v.kind == driver.KindWeb:
		return webUIAHWND(v) != 0
	}
	return false
}

func webUIAHWND(v *view) uintptr {
	if v == nil || v.kind != driver.KindWeb {
		return 0
	}
	if wh := webViews.Load(); wh != nil && wh.uiaHWND != nil {
		return wh.uiaHWND(v)
	}
	return 0
}

// hidesSubtree reports whether v and what is inside are no elements.
func hidesSubtree(v *view) bool {
	return v.viewProps().ElementsHidden || v.viewStyle().Hidden || v.deleted
}

// uiaOrientations are UI Automation's OrientationType of each orientation, OrientationType_None without one.
var uiaOrientations = [...]int32{driver.AccessibilityHorizontal: 1, driver.AccessibilityVertical: 2}

// spec returns what element e of view v, nil for a drawn dialog's, exposes.
func (e *uiaElement) spec(v *view) uiaSpec {
	if e.dialog != nil {
		return e.dialogSpec()
	}
	if e.part > 0 {
		n := v.canvasNodes()[e.part-1]
		c := int32(ctGroup)
		if int(n.Role) < len(uiaControls) && uiaControls[n.Role] != 0 {
			c = uiaControls[n.Role]
		}
		actions := n.EffectiveActions()
		s := uiaSpec{
			control:      c,
			name:         n.Label,
			help:         n.Hint,
			valueText:    n.ValueText,
			automationID: cmp.Or(n.TestID, n.ID),
			enabled:      !n.Disabled,
			busy:         n.Busy,
			live:         n.Live,
			orientation:  uiaOrientations[n.Orientation],
			toggle:       -1,
			expandable:   n.Expanded != driver.ExpandedUnset,
			expanded:     n.Expanded == driver.ExpandedTrue,
			selectable:   n.Selected || n.Role == driver.RoleTab || n.Role == driver.RoleOption || n.Role == driver.RoleRadio,
			selected:     n.Selected,
			focusable:    !n.Disabled && (actions != 0 || n.Role == driver.RoleButton || n.Role == driver.RoleLink),
			focused:      e.w != nil && e.w.axFocusView == v.id && e.w.axFocusPart == e.part,
		}
		if n.HasRange() {
			s.ranged, s.min, s.max, s.now, s.step = true, n.Min, n.Max, n.Value, n.RangeStep()
		}
		s.invoke = !n.Disabled && (actions.Has(driver.CanvasActionActivate) ||
			(!v.events.Has(driver.EventAccessibilityAction) && (n.Role == driver.RoleButton || n.Role == driver.RoleLink)))
		// UI Automation's RadioButton has SelectionItem and no Toggle.
		if n.IsCheckable() && n.Role != driver.RoleRadio {
			s.toggle = 0
			switch n.Checked {
			case driver.CheckedTrue:
				s.toggle = 1
			case driver.CheckedMixed:
				s.toggle = 2
			}
			s.invoke = s.invoke && n.Role != driver.RoleCheckbox && n.Role != driver.RoleSwitch
		}
		if n.Role == driver.RoleRadio && n.Checked == driver.CheckedTrue {
			s.selected = true
		}
		return s
	}
	p := v.viewProps()
	s := uiaSpec{name: p.Label, help: p.Hint, description: p.Description, accelerator: driver.SpellKeyShortcuts(p.KeyShortcuts, uiaKeyNames), current: p.Current, invalid: p.Invalid, automationID: p.TestID, enabled: !p.Disabled, toggle: -1, live: p.LiveRegion,
		orientation: uiaOrientations[p.Orientation]}
	if p.Role == driver.RoleSearchField {
		// UIA has no search control type: an edit says what it is, as browsers name ARIA's searchbox, in the language the app shows. A status bar's own type is the system's, in its language.
		s.localizedType = locales.In(e.language()).RoleSearchBox()
	}
	if p.Role == driver.RoleTabPanel {
		// A tab panel is a pane that says what it is, in the language the app shows, as a search field's edit does.
		s.localizedType = locales.In(e.language()).RoleTabPanel()
	}
	pressable := takesPresses(v)
	switch {
	case int(p.Role) < len(uiaControls) && uiaControls[p.Role] != 0:
		s.control = uiaControls[p.Role]
	case v.field != nil:
		s.control = ctEdit
	case v.kind == driver.KindText:
		s.control = ctText
	case pressable:
		s.control = ctButton
	case v.kind == driver.KindImage:
		s.control = ctImage
	case v.kind == driver.KindCanvas:
		s.control = ctImage
	case v.kind == driver.KindWeb:
		s.control = ctPane
	default:
		s.control = ctGroup
	}
	if s.name == "" {
		if v.kind == driver.KindText {
			s.name = v.plain
		} else if groups(p, pressable) {
			s.name = groupedText(v)
		}
	}
	s.level = max(p.Level, 0)
	s.posInSet, s.setSize = max(p.Position.PosInSet, 0), max(p.Position.SetSize, 0)
	s.heading, s.dialog = p.Role == driver.RoleHeader, p.Role == driver.RoleDialog || p.Role == driver.RoleAlertDialog
	if p.Role == driver.RoleAlert && s.live == driver.LiveRegionNone {
		s.live = driver.LiveRegionAssertive
	}
	s.invoke = pressable || p.HasAction(driver.ActionActivate)
	switch {
	case p.Role == driver.RoleRadio:
		// UI Automation's RadioButton has SelectionItem and no Toggle.
	case p.Role == driver.RoleCheckbox || p.Role == driver.RoleSwitch || p.Role == driver.RoleMenuItemCheckbox ||
		p.Role == driver.RoleMenuItemRadio || p.Checked || p.Indeterminate || p.Pressed:
		s.toggle = 0
		if p.Checked || p.Pressed {
			s.toggle = 1
		}
		if p.Indeterminate {
			s.toggle = 2
		}
		s.invoke = s.invoke && p.Role != driver.RoleCheckbox && p.Role != driver.RoleSwitch
	}
	// RangeValue has no range without a value: an indeterminate progress bar goes without the pattern, while an adjustable control keeps it for its steps.
	if p.Value.IsRange() && (!p.Value.NoNow || p.HasAction(driver.ActionIncrement)) {
		s.ranged, s.min, s.max, s.now = true, p.Value.Min, p.Value.Max, p.Value.Now
	}
	s.expandable, s.expanded = p.Expandable, p.Expanded
	s.multiselectable = p.MultiSelectable
	s.selectable = p.SelectionItem || p.Role == driver.RoleTab || p.Role == driver.RoleRadio || p.Role == driver.RoleOption || p.Selected
	s.selected = p.Selected || p.Role == driver.RoleRadio && p.Checked
	if e.w != nil {
		if active := e.w.activeRowFocus(); active != nil {
			s.focusable = e.w.focusableView(v) || v == active
			s.focused = v == active
		} else {
			s.focusable, s.focused = e.w.focusableView(v), e.w.focusedView() == v
		}
	}
	if in := v.field; in != nil {
		s.focusable, s.focused, s.password = true, in.focused, in.masked()
		if s.name == "" {
			s.name = in.config.Placeholder
		}
	}
	return s
}

// groupedText joins the texts inside a view that groups them.
func groupedText(v *view) string {
	var parts []string
	var walk func(c *view)
	walk = func(c *view) {
		for _, k := range c.treeChildren() {
			if hidesSubtree(k) {
				continue
			}
			if k.kind == driver.KindText && k.plain != "" {
				parts = append(parts, k.plain)
			} else if k.viewProps().Label != "" && !takesPresses(k) {
				parts = append(parts, k.viewProps().Label)
			} else if !takesPresses(k) && k.viewProps().Role == driver.RoleNone {
				walk(k)
			}
		}
	}
	walk(v)
	return strings.Join(parts, " ")
}

// language is the language the app shows in e's window (driver.ItemDirection), "" before it says one or without a window.
func (e *uiaElement) language() string {
	if e.w == nil {
		return ""
	}
	return e.w.language
}

type uiaChildList struct {
	order []*uiaElement
	index map[*uiaElement]int
}

// navigationChildren indexes the flattened order once per parent between mount batches. UIA callbacks during a mount can observe intermediate trees, so never cache those.
func (e *uiaElement) navigationChildren() uiaChildList {
	w := e.w
	if list, ok := w.uiaChildren[e]; ok {
		return list
	}
	list := uiaChildList{order: e.children()}
	if len(list.order) == 0 {
		return list
	}
	list.index = make(map[*uiaElement]int, len(list.order))
	for i, child := range list.order {
		list.index[child] = i
	}
	if !w.uiaMounting && !w.destroying {
		if w.uiaChildren == nil {
			w.uiaChildren = make(map[*uiaElement]uiaChildList)
		}
		w.uiaChildren[e] = list
	}
	return list
}

// children returns the elements inside element e: its view's, flattened, and a canvas's parts.
func (e *uiaElement) children() []*uiaElement {
	v, ok := e.alive()
	if ok && e.dialog != nil {
		return e.dialogChildren()
	}
	if !ok || e.part > 0 {
		return nil
	}
	w := e.w
	if d := w.drawnDialog(); v == nil && d != nil {
		return []*uiaElement{w.dialogElement(d, 0)}
	}
	var out []*uiaElement
	if v == nil {
		root := w.view(w.root)
		if root == nil {
			return nil
		}
		v = root
		if isElement(root) && !hidesSubtree(root) {
			return []*uiaElement{w.element(root.id, 0)}
		}
	}
	for i := range v.canvasNodes() {
		out = append(out, w.element(v.id, i+1))
	}
	grouping := e.id != 0 && groups(v.viewProps(), takesPresses(v))
	covered := w.modalCovers()
	var walk func(c *view)
	walk = func(c *view) {
		for _, k := range c.treeChildren() {
			if hidesSubtree(k) || covered[k] {
				continue
			}
			plain := k.kind == driver.KindText || k.kind == driver.KindImage
			if isElement(k) && !(grouping && plain && k.viewProps().Role == driver.RoleNone && !takesPresses(k)) {
				out = append(out, w.element(k.id, 0))
				continue
			}
			walk(k)
		}
	}
	walk(v)
	return out
}

// modalCovers returns the outermost views the newest modal shown covers, whose subtrees are no elements while it shows, or nil without a modal. A dialog the window draws covers them all.
func (w *window) modalCovers() map[*view]bool {
	if w.drawnDialog() != nil {
		return map[*view]bool{w.view(w.root): true}
	}
	modal := w.focusScope()
	if modal == nil || modal.kind != driver.KindModal {
		return nil
	}
	covered := map[*view]bool{}
	viewtree.Covered(modal, func(v *view) *view { return v.parent }, func(v *view) []*view { return v.children }, func(v *view) { covered[v] = true })
	return covered
}

// parent returns the element around e.
func (e *uiaElement) parent() *uiaElement {
	v, ok := e.alive()
	if ok && e.dialog != nil && e.part > 0 {
		return e.w.dialogElement(e.dialog, 0)
	}
	if ok && e.dialog != nil {
		return e.w.element(0, 0)
	}
	if !ok || v == nil {
		return nil
	}
	if e.part > 0 {
		return e.w.element(v.id, 0)
	}
	for p := v.parent; p != nil; p = p.parent {
		if isElement(p) && !hidesSubtree(p) {
			return e.w.element(p.id, 0)
		}
	}
	return e.w.element(0, 0)
}

// viewBounds returns element e's box in the viewport of its view v.
func (e *uiaElement) viewBounds(v *view) driver.Bounds {
	if e.part > 0 {
		return v.canvasNodes()[e.part-1].Bounds
	}
	return driver.Bounds{Size: frameOf(v).Size}
}

// screenBounds returns e's bounds on the screen, in pixels.
func (e *uiaElement) screenBounds() uiaRect {
	w := e.w
	var b driver.Bounds
	if v, ok := e.alive(); ok && v != nil {
		b, _ = v.placed(e.viewBounds(v))
	} else if ok && e.dialog != nil {
		b = e.dialogBounds()
	} else {
		var r rect
		getClientRect.Call(w.hwnd, uintptr(unsafe.Pointer(&r)))
		size := w.point(r.Right-r.Left, r.Bottom-r.Top)
		b.Size = driver.Size{Width: size.X, Height: size.Y}
	}
	return w.screenRect(b)
}

// screenRect is b, in the surface's points, in screen pixels.
func (w *window) screenRect(b driver.Bounds) uiaRect {
	origin := point{}
	clientToScreen.Call(w.hwnd, uintptr(unsafe.Pointer(&origin)))
	s := w.scale
	return uiaRect{float64(origin.X) + float64(b.Origin.X)*s, float64(origin.Y) + float64(b.Origin.Y)*s,
		float64(b.Size.Width) * s, float64(b.Size.Height) * s}
}

// IRawElementProviderSimple.

func uiaProviderOptions(i *uiaIface, out *int32) uintptr {
	opts := int32(providerServer | providerComThread)
	if v, ok := i.el.alive(); ok && v != nil && i.el.part == 0 && webUIAHWND(v) != 0 {
		opts |= providerOverride
	}
	*out = opts
	return sOK
}

func uiaGetPatternProvider(i *uiaIface, id uintptr, out *unsafe.Pointer) uintptr {
	*out = nil
	if iid, ok := patternIID(id); ok {
		if p := i.el.pattern(iid); p != nil {
			p.el.addRef()
			*out = unsafe.Pointer(p)
		}
	}
	return sOK
}

func uiaGetPropertyValue(i *uiaIface, id uintptr, out *variant) uintptr {
	*out = variant{}
	e := i.el
	v, ok := e.alive()
	if !ok {
		return uiaElementGone
	}
	if e.isRoot() {
		return sOK // the root's are the host provider's: the window's
	}
	if v != nil && e.part == 0 && webUIAHWND(v) != 0 && !e.w.uiaViewExposed(v) {
		// Keep a hidden or modal-covered WebView2 host window out of the control
		// and content trees so UIA does not fall back to listing it raw under the window.
		switch id {
		case propIsControlElement, propIsContentElement:
			out.setBool(false)
		case propIsOffscreen:
			out.setBool(true)
		}
		return sOK
	}
	s := e.spec(v)
	switch id {
	case propTextPatternAvailable:
		in := e.field()
		out.setBool(in != nil && !in.masked())
	case propLabeledBy:
		if v != nil && e.part == 0 && v.viewProps().LabelledBy != nil {
			for _, id := range *v.viewProps().LabelledBy {
				if label := e.w.view(id); label != nil && !label.deleted {
					provider := &e.w.element(id, 0).simple
					uiaAddRef(provider)
					out.vt, out.val = vtUnknown, uint64(uintptr(unsafe.Pointer(provider)))
					break
				}
			}
		}
	case propControllerFor:
		if v != nil && e.part == 0 {
			var targets []*uiaElement
			for _, tid := range v.viewProps().ControlsList() {
				if target := e.w.view(tid); target != nil && !target.deleted {
					targets = append(targets, e.w.element(tid, 0))
				}
			}
			if len(targets) > 0 {
				arr, _, _ := safeArrayCreateVector.Call(vtUnknown, 0, uintptr(len(targets)))
				if arr == 0 {
					return 0x8007000E // E_OUTOFMEMORY
				}
				var slotsPtr *uintptr
				if ret, _, _ := safeArrayAccessData.Call(arr, uintptr(unsafe.Pointer(&slotsPtr))); ret != 0 {
					safeArrayDestroy.Call(arr)
					return 0x80004005 // E_FAIL
				}
				slots := unsafe.Slice(slotsPtr, len(targets))
				for n, target := range targets {
					target.addRef()
					slots[n] = uintptr(unsafe.Pointer(&target.simple))
				}
				safeArrayUnaccessData.Call(arr)
				out.vt, out.val = vtUnknown|vtArray, uint64(arr)
			}
		}
	case propControlType:
		out.setInt(s.control)
	case propLocalizedType:
		out.setString(s.localizedType)
	case propName:
		out.setString(s.name)
	case propHelpText:
		out.setString(s.help)
	case propFullDescription:
		out.setString(s.description)
	case propAcceleratorKey:
		out.setString(s.accelerator)
	case propAriaProperties:
		out.setString(uiaAriaProperties(s.current, s.invalid))
	case propIsDataValidForForm:
		out.setBool(!s.invalid)
	case propAutomationID:
		out.setString(s.automationID)
	case propClassName:
		out.setString("NsgoView")
	case propIsEnabled:
		out.setBool(s.enabled)
	case propIsKeyboardFocusable:
		out.setBool(s.focusable)
	case propHasKeyboardFocus:
		out.setBool(s.focused)
	case propIsControlElement, propIsContentElement:
		out.setBool(true)
	case propIsPassword:
		out.setBool(s.password)
	case propLiveSetting:
		out.setInt(int32(s.live))
	case propOrientation:
		out.setInt(s.orientation)
	case propLevel:
		if s.level > 0 {
			out.setInt(int32(s.level))
		}
	case propPositionInSet:
		if s.posInSet > 0 {
			out.setInt(int32(s.posInSet))
		}
	case propSizeOfSet:
		if s.setSize > 0 {
			out.setInt(int32(s.setSize))
		}
	case propHeadingLevel:
		if hl := s.headingLevel(); hl != 0 {
			out.setInt(hl)
		}
	case propIsDialog:
		out.setBool(s.dialog)
	case propItemStatus:
		if s.busy {
			out.setString("busy")
		}
	case propIsOffscreen:
		if v == nil {
			b := e.dialogBounds()
			out.setBool(b.Size.Width <= 0 || b.Size.Height <= 0)
			break
		}
		_, visible := v.placed(e.viewBounds(v))
		out.setBool(visible.Size.Width <= 0 || visible.Size.Height <= 0)
	}
	return sOK
}

func uiaHostProvider(i *uiaIface, out *uintptr) uintptr {
	*out = 0
	if i.el.isRoot() {
		r, _, _ := uiaHostProviderFromHwnd.Call(i.el.w.hwnd, uintptr(unsafe.Pointer(out)))
		return r
	}
	if v, ok := i.el.alive(); ok && v != nil && i.el.part == 0 {
		if hwnd := webUIAHWND(v); hwnd != 0 {
			r, _, _ := uiaHostProviderFromHwnd.Call(hwnd, uintptr(unsafe.Pointer(out)))
			return r
		}
	}
	return sOK
}

// IRawElementProviderHwndOverride.

// uiaGetOverrideProviderForHwnd reparents a WebView2 host window under the view's
// position in the UI Automation tree so assistive technology traverses into and
// out of the web page in document order. When the view is hidden or covered by a
// modal or drawn dialog, it still returns the view's provider detached from the
// tree so UIA does not fall back to exposing the raw child HWND directly under
// the window.
func uiaGetOverrideProviderForHwnd(i *uiaIface, hwnd uintptr, out *unsafe.Pointer) uintptr {
	*out = nil
	e := i.el
	if !e.isRoot() || hwnd == 0 {
		return sOK
	}
	if _, ok := e.alive(); !ok {
		return uiaElementGone
	}
	wh := webViews.Load()
	if wh == nil || wh.uiaForHWND == nil {
		return sOK
	}
	v := wh.uiaForHWND(e.w, hwnd)
	if v == nil {
		return sOK
	}
	el := e.w.element(v.id, 0)
	el.addRef()
	*out = unsafe.Pointer(&el.simple)
	return sOK
}

// uiaViewExposed reports whether v is currently part of the window's UIA tree
// (not hidden, not under a drawn dialog, and not covered by a modal).
func (w *window) uiaViewExposed(v *view) bool {
	if v == nil || v.deleted || w.drawnDialog() != nil || !isElement(v) {
		return false
	}
	covered := w.modalCovers()
	for p := v; p != nil; p = p.parent {
		if hidesSubtree(p) || covered[p] {
			return false
		}
	}
	return true
}

// IRawElementProviderSimple2.

// uiaShowContextMenu opens the menu of the element or the nearest around it that has one. It is asked once the call returned, as a field's own menu runs until it closes.
func uiaShowContextMenu(i *uiaIface) uintptr {
	e := i.el
	v, ok := e.alive()
	if !ok {
		return uiaElementGone
	}
	if v == nil || !e.w.offersPartMenu(v, e.part) {
		return uiaInvalidOperation
	}
	postMessageW.Call(e.w.hwnd, wmAccessMenu, uintptr(v.id), uintptr(e.part))
	return sOK
}

// offersContextMenu reports whether assistive technology can ask v for a context menu: a field's own, or viewtree.OffersContextMenu.
func (w *window) offersContextMenu(v *view) bool {
	for p := v; p != nil; p = p.parent {
		if p.viewProps().Disabled {
			return false
		}
	}
	return v.field != nil || viewtree.OffersContextMenu(v, func(v *view) *view { return v.parent }, func(v *view) []*view { return v.children },
		func(v *view) driver.Role { return v.viewProps().Role }, func(v *view) *view { return w.view(v.viewProps().ActiveDescendant) },
		func(v *view) bool { return v.field == nil && v.events.Has(driver.EventContextMenu) })
}

// offersPartMenu is offersContextMenu for part, from 1, of v's canvas, or v itself for 0. A disabled part has none, nor has one that is gone.
func (w *window) offersPartMenu(v *view, part int) bool {
	if part > 0 {
		if nodes := v.canvasNodes(); part > len(nodes) || nodes[part-1].Disabled {
			return false
		}
	}
	return w.offersContextMenu(v)
}

// accessContextMenu opens the context menu assistive technology asked for on view id, or on part of its canvas.
func (w *window) accessContextMenu(id driver.NodeID, part int) {
	v := w.view(id)
	if v == nil || v.deleted || w.drawnDialog() != nil || !w.offersPartMenu(v, part) {
		return
	}
	if v.field != nil {
		if v.field.focusable() {
			w.setFocus(v.field)
			w.fieldContextMenu(nil)
		}
		return
	}
	ev := driver.Event{Kind: driver.EventContextMenu, ID: v.id, Keyboard: true}
	if part > 0 {
		ev.Bounds, _ = v.placed(v.canvasNodes()[part-1].Bounds)
	}
	w.engine.Dispatch(ev)
}

// IRawElementProviderFragment.

const (
	navParent = iota
	navNext
	navPrevious
	navFirst
	navLast
)

func uiaNavigate(i *uiaIface, dir uintptr, out *unsafe.Pointer) uintptr {
	if out == nil {
		return 0x80070057 // E_INVALIDARG
	}
	*out = nil
	e := i.el
	if _, ok := e.alive(); !ok {
		return uiaElementGone
	}
	var to *uiaElement
	switch dir {
	case navParent:
		to = e.parent()
	case navFirst, navLast:
		if kids := e.navigationChildren().order; len(kids) > 0 {
			to = kids[0]
			if dir == navLast {
				to = kids[len(kids)-1]
			}
		}
	case navNext, navPrevious:
		if p := e.parent(); p != nil {
			kids := p.navigationChildren()
			if k, ok := kids.index[e]; ok {
				if dir == navNext && k+1 < len(kids.order) {
					to = kids.order[k+1]
				} else if dir == navPrevious && k > 0 {
					to = kids.order[k-1]
				}
			}
		}
	}
	if to != nil {
		to.addRef()
		*out = unsafe.Pointer(&to.fragment)
	}
	return sOK
}

func uiaRuntimeID(i *uiaIface, out *uintptr) uintptr {
	*out = 0
	e := i.el
	if e.isRoot() {
		return sOK // the host provider's
	}
	if v, ok := e.alive(); ok && v != nil && e.part == 0 && webUIAHWND(v) != 0 {
		return sOK // the reparented WebView2 host provider's
	}
	ids := []int32{uiaAppendRuntimeID, int32(e.id), int32(e.part)}
	if e.dialog != nil {
		// No view has ID 0, and the engine numbers what opens the dialogs.
		id := e.dialog.accessID()
		ids = append(ids, id[:]...)
	}
	arr, _, _ := safeArrayCreateVector.Call(vtI4, 0, uintptr(len(ids)))
	if arr == 0 {
		return 0x8007000E // E_OUTOFMEMORY
	}
	var data *int32
	safeArrayAccessData.Call(arr, uintptr(unsafe.Pointer(&data)))
	copy(unsafe.Slice(data, len(ids)), ids)
	safeArrayUnaccessData.Call(arr)
	*out = arr
	return sOK
}

func uiaBoundingRectangle(i *uiaIface, out *uiaRect) uintptr {
	*out = uiaRect{}
	if v, ok := i.el.alive(); !ok {
		return uiaElementGone
	} else if i.el.isRoot() {
		return sOK // the host provider's
	} else if v != nil && v.field != nil && v.parent != nil && i.el.part == 0 && v.viewProps().Document != nil && !v.field.masked() {
		// A custom editor's field is as large as the editor it types into.
		*out = i.el.w.element(v.parent.id, 0).screenBounds()
		return sOK
	}
	*out = i.el.screenBounds()
	return sOK
}

func uiaEmbeddedRoots(i *uiaIface, out *uintptr) uintptr {
	*out = 0
	return sOK
}

func uiaSetFocus(i *uiaIface) uintptr {
	v, ok := i.el.alive()
	if !ok {
		return uiaElementGone
	}
	if d := i.el.dialog; d != nil {
		if i.el.part >= dialogFieldPart {
			d.focusButton(i.el.w, i.el.dialogButton())
		}
		return sOK
	}
	if v != nil && i.el.w.drawnDialog() == nil {
		if i.el.part > 0 {
			nodes := v.canvasNodes()
			if i.el.part > len(nodes) {
				return uiaElementGone
			}
			i.el.w.axFocusView = v.id
			i.el.w.axFocusPart = i.el.part
			i.el.w.axFocusNodeID = nodes[i.el.part-1].NodeID()
			if uiaListening() {
				uiaRaiseAutomationEvent.Call(uintptr(unsafe.Pointer(&i.el.simple)), eventFocusChanged)
			}
			return sOK
		}
		i.el.w.focusView(v)
	}
	return sOK
}

func uiaFragmentRoot(i *uiaIface, out *unsafe.Pointer) uintptr {
	root := i.el.w.element(0, 0)
	root.addRef()
	*out = unsafe.Pointer(&root.root)
	return sOK
}

// IRawElementProviderFragmentRoot.

// fromPoint returns the innermost element at a screen pixel.
func (w *window) fromPoint(x, y float64) *uiaElement {
	origin := point{}
	clientToScreen.Call(w.hwnd, uintptr(unsafe.Pointer(&origin)))
	p := w.point(int32(x)-origin.X, int32(y)-origin.Y)
	if d := w.drawnDialog(); d != nil {
		return w.dialogFromPoint(d, p)
	}
	root := w.view(w.root)
	if root == nil {
		return nil
	}
	for v := pick(root, p); v != nil; v = v.parent {
		if isElement(v) && !hidesSubtree(v) {
			el := w.element(v.id, 0)
			// Its own parts, then itself.
			at := v.surfacePoint(p)
			for k, n := range v.canvasNodes() {
				if n.Bounds.Contains(at) {
					return w.element(v.id, k+1)
				}
			}
			for p := el.parent(); p != nil && p.id != 0; p = p.parent() {
				// A grouped text names its group, which is the element.
				if pv, ok := p.alive(); ok && pv != nil && groups(pv.viewProps(), takesPresses(pv)) && (v.kind == driver.KindText || v.kind == driver.KindImage) {
					el = p
				}
				break
			}
			return el
		}
	}
	return nil
}

func uiaElementFromPoint(i *uiaIface, x, y float64, out *unsafe.Pointer) uintptr {
	*out = nil
	if e := i.el.w.fromPoint(x, y); e != nil {
		e.addRef()
		*out = unsafe.Pointer(&e.fragment)
	}
	return sOK
}

func uiaGetFocus(i *uiaIface, out *unsafe.Pointer) uintptr {
	*out = nil
	w := i.el.w
	if d := w.drawnDialog(); d != nil {
		e := w.dialogElement(d, d.accessParts().focusPart())
		e.addRef()
		*out = unsafe.Pointer(&e.fragment)
		return sOK
	}
	if w.axFocusView != 0 && w.axFocusPart > 0 {
		e := w.element(w.axFocusView, w.axFocusPart)
		if _, ok := e.alive(); ok {
			e.addRef()
			*out = unsafe.Pointer(&e.fragment)
			return sOK
		}
		w.clearCanvasFocus()
	}
	if active := w.activeRowFocus(); active != nil {
		e := w.element(active.id, 0)
		e.addRef()
		*out = unsafe.Pointer(&e.fragment)
		return sOK
	}
	if v := w.focusedView(); v != nil {
		e := w.element(v.id, 0)
		e.addRef()
		*out = unsafe.Pointer(&e.fragment)
	}
	return sOK
}

// Patterns.

// activate presses the element as a click would: the activate action, or
// a press.
func (e *uiaElement) activate() uintptr {
	v, ok := e.alive()
	if ok && e.dialog != nil {
		e.pressDialogButton()
		return sOK
	}
	if !ok || v == nil {
		return uiaElementGone
	}
	w := e.w
	if e.part > 0 {
		cn := v.canvasNodes()[e.part-1]
		if cn.Disabled {
			return sOK
		}
		if v.events.Has(driver.EventAccessibilityAction) && cn.HasAction(driver.ActionActivate) {
			w.engine.Dispatch(driver.Event{
				Kind:       driver.EventAccessibilityAction,
				ID:         v.id,
				Text:       driver.ActionActivate,
				CanvasNode: cn.NodeID(),
			})
			return sOK
		}
		b, _ := v.placed(cn.Bounds)
		w.engine.PressAt(driver.Event{Page: driver.Point{X: b.Origin.X + b.Size.Width/2, Y: b.Origin.Y + b.Size.Height/2}})
		return sOK
	}
	switch {
	case v.viewProps().HasAction(driver.ActionActivate) && v.events.Has(driver.EventAccessibilityAction):
		w.engine.Dispatch(driver.Event{Kind: driver.EventAccessibilityAction, ID: v.id, Text: driver.ActionActivate})
	case v.events.Has(driver.EventPress):
		w.engine.Dispatch(driver.Event{Kind: driver.EventPress, ID: v.id, Index: -1})
	}
	return sOK
}

func uiaInvoke(i *uiaIface) uintptr { return i.el.activate() }

func uiaToggleState(i *uiaIface, out *int32) uintptr {
	v, ok := i.el.alive()
	if !ok || v == nil {
		return uiaElementGone
	}
	*out = max(i.el.spec(v).toggle, 0)
	return sOK
}

func (e *uiaElement) number(read func(s uiaSpec) float32, out *float64) uintptr {
	v, ok := e.alive()
	if !ok || v == nil {
		return uiaElementGone
	}
	*out = float64(read(e.spec(v)))
	return sOK
}

func uiaRangeValue(i *uiaIface, out *float64) uintptr {
	return i.el.number(func(s uiaSpec) float32 { return s.now }, out)
}
func uiaRangeMax(i *uiaIface, out *float64) uintptr {
	return i.el.number(func(s uiaSpec) float32 { return s.max }, out)
}
func uiaRangeMin(i *uiaIface, out *float64) uintptr {
	return i.el.number(func(s uiaSpec) float32 { return s.min }, out)
}
func uiaRangeStep(i *uiaIface, out *float64) uintptr {
	return i.el.number(func(s uiaSpec) float32 {
		if s.step > 0 {
			return s.step
		}
		return (s.max - s.min) / 10
	}, out)
}

// setRange moves a range toward value by the increment and decrement
// actions, the only way the app adjusts one.
func (e *uiaElement) setRange(value float64) uintptr {
	v, ok := e.alive()
	if !ok || v == nil {
		return uiaElementGone
	}
	s := e.spec(v)
	action := driver.ActionIncrement
	if value < float64(s.now) {
		action = driver.ActionDecrement
	} else if value == float64(s.now) {
		return sOK
	}
	if e.part > 0 {
		cn := v.canvasNodes()[e.part-1]
		if !cn.Disabled && cn.HasAction(action) && v.events.Has(driver.EventAccessibilityAction) {
			e.w.engine.Dispatch(driver.Event{
				Kind:       driver.EventAccessibilityAction,
				ID:         v.id,
				Text:       action,
				CanvasNode: cn.NodeID(),
				Value:      float32(value),
				HasValue:   true,
			})
		}
		return sOK
	}
	if v.viewProps().HasAction(action) && v.events.Has(driver.EventAccessibilityAction) {
		e.w.engine.Dispatch(driver.Event{Kind: driver.EventAccessibilityAction, ID: v.id, Text: action})
	}
	return sOK
}

func uiaReadOnly(i *uiaIface, out *int32) uintptr {
	v, ok := i.el.alive()
	if in := i.el.field(); in != nil {
		*out = 0
		if in.config.Readonly {
			*out = 1
		}
		return sOK
	}
	if !ok || v == nil {
		return uiaElementGone
	}
	*out = 0
	if i.el.part > 0 {
		cn := v.canvasNodes()[i.el.part-1]
		if i == &i.el.value || cn.Disabled || !cn.HasAction(driver.ActionIncrement) {
			*out = 1
		}
		return sOK
	}
	if !v.viewProps().HasAction(driver.ActionIncrement) {
		*out = 1
	}
	return sOK
}

func uiaExpand(i *uiaIface) uintptr   { return i.el.expandAction(driver.ActionExpand) }
func uiaCollapse(i *uiaIface) uintptr { return i.el.expandAction(driver.ActionCollapse) }

func (e *uiaElement) expandAction(name string) uintptr {
	v, ok := e.alive()
	if !ok || v == nil {
		return uiaElementGone
	}
	if e.spec(v).expanded == (name == driver.ActionExpand) {
		return sOK // it is as asked: a press would undo it
	}
	if e.part == 0 && v.viewProps().HasAction(name) && v.events.Has(driver.EventAccessibilityAction) {
		e.w.engine.Dispatch(driver.Event{Kind: driver.EventAccessibilityAction, ID: v.id, Text: name})
		return sOK
	}
	return e.activate()
}

func uiaExpandState(i *uiaIface, out *int32) uintptr {
	v, ok := i.el.alive()
	if !ok || v == nil {
		return uiaElementGone
	}
	*out = 0
	if i.el.spec(v).expanded {
		*out = 1
	}
	return sOK
}

func uiaSelect(i *uiaIface) uintptr { return i.el.activate() }

func uiaIsSelected(i *uiaIface, out *int32) uintptr {
	v, ok := i.el.alive()
	if !ok || v == nil {
		return uiaElementGone
	}
	*out = 0
	if i.el.spec(v).selected {
		*out = 1
	}
	return sOK
}

func uiaSelectionContainer(i *uiaIface, out *unsafe.Pointer) uintptr {
	*out = nil
	if p := i.el.parent(); p != nil {
		p.addRef()
		*out = unsafe.Pointer(&p.simple)
	}
	return sOK
}

// uiaGetSelection returns the selected direct children of a multi-select container as UI Automation providers. The SafeArray owns the references until the client destroys it.
func uiaGetSelection(i *uiaIface, out *uintptr) uintptr {
	*out = 0
	v, ok := i.el.alive()
	if !ok || v == nil {
		return uiaElementGone
	}
	s := i.el.spec(v)
	if !s.multiselectable {
		return 0x80070057 // E_INVALIDARG
	}
	var selected []*uiaElement
	for _, child := range i.el.children() {
		cv, alive := child.alive()
		if alive && cv != nil && child.spec(cv).selected {
			selected = append(selected, child)
		}
	}
	arr, _, _ := safeArrayCreateVector.Call(vtUnknown, 0, uintptr(len(selected)))
	if arr == 0 {
		return 0x8007000E // E_OUTOFMEMORY
	}
	var slotsPtr *uintptr
	if ret, _, _ := safeArrayAccessData.Call(arr, uintptr(unsafe.Pointer(&slotsPtr))); ret != 0 {
		return 0x80004005 // E_FAIL
	}
	slots := unsafe.Slice(slotsPtr, len(selected))
	for n, child := range selected {
		child.addRef()
		slots[n] = uintptr(unsafe.Pointer(&child.simple))
	}
	safeArrayUnaccessData.Call(arr)
	*out = arr
	return sOK
}

func uiaCanSelectMultiple(i *uiaIface, out *int32) uintptr {
	v, ok := i.el.alive()
	if !ok || v == nil {
		return uiaElementGone
	}
	if i.el.spec(v).multiselectable {
		*out = 1
	} else {
		*out = 0
	}
	return sOK
}

func uiaSelectionRequired(i *uiaIface, out *int32) uintptr {
	if _, ok := i.el.alive(); !ok {
		return uiaElementGone
	}
	*out = 0
	return sOK
}

func uiaFieldValue(i *uiaIface, out *uintptr) uintptr {
	*out = 0
	var text string
	if in := i.el.field(); in != nil {
		if in.masked() {
			return sOK // assistive technology must not read it
		}
		text = in.uiaDocument().Text
	} else if v, ok := i.el.alive(); ok && v != nil && i.el.part > 0 {
		text = i.el.spec(v).valueText
	} else {
		return uiaElementGone
	}
	b, _, _ := sysAllocString.Call(uintptr(unsafe.Pointer(wide(text))))
	*out = b
	return sOK
}

func uiaSetFieldValue(i *uiaIface, text *uint16) uintptr {
	in := i.el.field()
	if in == nil {
		return uiaElementGone
	}
	if in.v.viewProps().Document != nil {
		return eNotImpl
	}
	in.selectAll()
	in.insert(syscall.UTF16ToString(unsafe.Slice(text, wcslen(text))))
	return sOK
}

func wcslen(p *uint16) int {
	n := 0
	for ; *(*uint16)(unsafe.Add(unsafe.Pointer(p), 2*n)) != 0; n++ {
	}
	return n
}

func uiaNotImplemented(i *uiaIface) uintptr { return 0x80004001 }

// Events.

// uiaListening reports whether a UI Automation client listens.
func uiaListening() bool {
	if uiaClientsAreListening.Find() != nil {
		return false
	}
	r, _, _ := uiaClientsAreListening.Call()
	return r != 0
}

// accessChanged follows a change of what v exposes: a changed label or
// text inside a live region raises LiveRegionChanged.
func (w *window) accessChanged(v *view, text bool) {
	if !uiaListening() || w.uia == nil {
		return
	}
	if text {
		for p := v; p != nil; p = p.parent {
			if p.viewProps().LiveRegion != driver.LiveRegionNone || p.viewProps().Role == driver.RoleAlert {
				e := w.element(p.id, 0)
				uiaRaiseAutomationEvent.Call(uintptr(unsafe.Pointer(&e.simple)), eventLiveRegionChange)
				return
			}
		}
	}
}

// uiaShown is what an element exposed before a change.
type uiaShown struct {
	e *uiaElement
	s uiaSpec
}

// uiaHeld returns what the elements clients were given for v expose: its own, its canvas's parts' and, as a name may join the texts and labels inside, those of the ancestors whose name may join v's. A view no client asked for has no element and no client to tell. It returns none while no client listens; uiaChanged compares them once the change is applied.
func (w *window) uiaHeld(v *view) []uiaShown {
	if w.uia == nil || !uiaListening() {
		return nil
	}
	var held []uiaShown
	for part := 0; part <= len(v.canvasNodes()); part++ {
		if e := w.uia[uiaKey(v.id, part)]; e != nil {
			held = append(held, uiaShown{e, e.spec(v)})
		}
	}
	for c := v; c.parent != nil; c = c.parent {
		// groupedText reads no deeper than a view that is a control or has a label of its own.
		if c != v && (c.viewProps().Role != driver.RoleNone || c.viewProps().Label != "" || takesPresses(c)) || hidesSubtree(c) {
			break
		}
		if e := w.uia[uiaKey(c.parent.id, 0)]; e != nil {
			held = append(held, uiaShown{e, e.spec(c.parent)})
		}
	}
	return held
}

// uiaChanged raises a property-changed event for each property clients hear change that changed on the elements held: the name, the description, the shortcuts, the toggle state, the range's value, the expanded state, whether it is selected and the orientation.
func (w *window) uiaChanged(held []uiaShown) {
	for _, h := range held {
		v, ok := h.e.alive()
		if !ok || v == nil {
			continue
		}
		was, now := h.s, h.e.spec(v)
		if was.name != now.name {
			h.e.raiseString(propName, was.name, now.name)
		}
		if was.description != now.description {
			h.e.raiseString(propFullDescription, was.description, now.description)
		}
		if was.accelerator != now.accelerator {
			h.e.raiseString(propAcceleratorKey, was.accelerator, now.accelerator)
		}
		if was.invalid != now.invalid {
			var a, b variant
			a.setBool(!was.invalid)
			b.setBool(!now.invalid)
			h.e.raise(propIsDataValidForForm, &a, &b)
		}
		if wasAria, nowAria := uiaAriaProperties(was.current, was.invalid), uiaAriaProperties(now.current, now.invalid); wasAria != nowAria {
			h.e.raiseString(propAriaProperties, wasAria, nowAria)
		}
		if h.e.part > 0 && was.valueText != now.valueText {
			h.e.raiseString(propValueValue, was.valueText, now.valueText)
		}
		if was.enabled != now.enabled {
			var a, b variant
			a.setBool(was.enabled)
			b.setBool(now.enabled)
			h.e.raise(propIsEnabled, &a, &b)
		}
		// Without the pattern the state reads as off, as uiaToggleState answers.
		if (was.toggle >= 0 || now.toggle >= 0) && max(was.toggle, 0) != max(now.toggle, 0) {
			var a, b variant
			a.setInt(max(was.toggle, 0))
			b.setInt(max(now.toggle, 0))
			h.e.raise(propToggleState, &a, &b)
		}
		if now.ranged && (!was.ranged || was.now != now.now) {
			var a, b variant
			if was.ranged {
				a.setDouble(float64(was.now))
			}
			b.setDouble(float64(now.now))
			h.e.raise(propRangeValueValue, &a, &b)
		}
		if (was.expandable || now.expandable) && was.expanded != now.expanded {
			var a, b variant
			a.setInt(expandState(was.expanded))
			b.setInt(expandState(now.expanded))
			h.e.raise(propExpandCollapseState, &a, &b)
		}
		if (was.selectable || now.selectable) && was.selected != now.selected {
			var a, b variant
			a.setBool(was.selected)
			b.setBool(now.selected)
			h.e.raise(propSelectionItemSelected, &a, &b)
			if h.e.part > 0 && now.selectable && now.selected {
				w.uiaElementSelected(h.e)
			}
		}
		if was.level != now.level {
			var a, b variant
			if was.level > 0 {
				a.setInt(int32(was.level))
			}
			if now.level > 0 {
				b.setInt(int32(now.level))
			}
			h.e.raise(propLevel, &a, &b)
		}
		if was.orientation != now.orientation {
			var a, b variant
			a.setInt(was.orientation)
			b.setInt(now.orientation)
			h.e.raise(propOrientation, &a, &b)
		}
		for _, c := range [...]struct {
			prop     int32
			was, now int
		}{{propPositionInSet, was.posInSet, now.posInSet}, {propSizeOfSet, was.setSize, now.setSize}} {
			if c.was != c.now {
				var a, b variant
				if c.was > 0 {
					a.setInt(int32(c.was))
				}
				if c.now > 0 {
					b.setInt(int32(c.now))
				}
				h.e.raise(c.prop, &a, &b)
			}
		}
		if wasHL, nowHL := was.headingLevel(), now.headingLevel(); wasHL != nowHL {
			var a, b variant
			if wasHL != 0 {
				a.setInt(wasHL)
			}
			if nowHL != 0 {
				b.setInt(nowHL)
			}
			h.e.raise(propHeadingLevel, &a, &b)
		}
	}
}

// uiaValueChanged tells clients field in's text changed, by the user or the app; a masked field's text is not read, and the text before is not kept.
func (w *window) uiaValueChanged(in *textInput) {
	if in.masked() || w.uia == nil || in.v == nil || in.v.viewProps().Document != nil || !uiaListening() {
		return
	}
	if e := w.fieldElement(in); e != nil {
		e.raiseString(propValueValue, "", in.model.text)
		uiaRaiseAutomationEvent.Call(uintptr(unsafe.Pointer(&e.simple)), eventTextChanged)
	}
}

// expandState is the ExpandCollapseState uiaExpandState answers.
func expandState(expanded bool) int32 {
	if expanded {
		return 1 // ExpandCollapseState_Expanded
	}
	return 0 // ExpandCollapseState_Collapsed
}

// raise raises the property-changed event of property on e.
func (e *uiaElement) raise(property int32, was, now *variant) {
	raisePropertyChanged(uintptr(unsafe.Pointer(&e.simple)), property, was, now)
}

// raiseString raises the change of a string property, both values strings, empty ones too.
func (e *uiaElement) raiseString(property int32, was, now string) {
	a, _, _ := sysAllocString.Call(uintptr(unsafe.Pointer(wide(was))))
	b, _, _ := sysAllocString.Call(uintptr(unsafe.Pointer(wide(now))))
	e.raise(property, &variant{vt: vtBSTR, val: uint64(a)}, &variant{vt: vtBSTR, val: uint64(b)})
	sysFreeString.Call(a)
	sysFreeString.Call(b)
}

// structureChanged tells clients the tree changed under the root.
func (w *window) structureChanged() {
	if !uiaListening() || w.uia == nil {
		return
	}
	root := w.element(0, 0)
	// Only a removed child's event names a runtime ID: UI Automation drops an invalidation that has one, without an error.
	uiaRaiseStructureChangedEvent.Call(uintptr(unsafe.Pointer(&root.simple)), structureInvalidated, 0, 0)
}

func (w *window) clearCanvasFocus() {
	w.axFocusView, w.axFocusPart, w.axFocusNodeID = 0, 0, ""
}

// reconcileCanvasFocus updates axFocusPart after a canvas redraw so UIA focus
// follows the focused node across reorders and clears cleanly if it was removed.
func (w *window) reconcileCanvasFocus(v *view, prevNodes []driver.CanvasNode) {
	if w.axFocusView != v.id || w.axFocusPart <= 0 {
		return
	}
	nextNodes := v.canvasNodes()
	idx := driver.ResolveCanvasFocusIndex(prevNodes, nextNodes, w.axFocusPart-1, w.axFocusNodeID)
	if idx < 0 {
		w.clearCanvasFocus()
		return
	}
	w.axFocusPart = idx + 1
	w.axFocusNodeID = nextNodes[idx].NodeID()
}

// focusCanvasNode moves UI Automation focus to the CanvasNode named nodeID.
func (w *window) focusCanvasNode(v *view, nodeID string) {
	nodes := v.canvasNodes()
	idx := driver.FindCanvasNode(nodes, nodeID)
	if idx < 0 {
		return
	}
	w.axFocusView, w.axFocusPart, w.axFocusNodeID = v.id, idx+1, nodes[idx].NodeID()
	if w.drawnDialog() == nil && uiaListening() {
		e := w.element(v.id, idx+1)
		uiaRaiseAutomationEvent.Call(uintptr(unsafe.Pointer(&e.simple)), eventFocusChanged)
	}
}

// canvasLiveChanged raises LiveRegionChanged on the canvas part whose live text changed.
func (w *window) canvasLiveChanged(v *view, a driver.CanvasLiveAnnouncement) {
	if uiaCanvasLiveHook != nil {
		uiaCanvasLiveHook(v, a)
		return
	}
	if !uiaListening() {
		return
	}
	e := w.element(v.id, a.Index+1)
	uiaRaiseAutomationEvent.Call(uintptr(unsafe.Pointer(&e.simple)), eventLiveRegionChange)
}

// uiaCanvasLiveHook, when set by tests, intercepts the canvas parts' LiveRegionChanged events.
var uiaCanvasLiveHook func(v *view, a driver.CanvasLiveAnnouncement)

// CanvasDrawing implements viewtree.LiveNode.
func (v *view) CanvasDrawing() *driver.Drawing { return v.drawing }

// AccessParent implements viewtree.LiveNode.
func (v *view) AccessParent() *view { return v.parent }

// HidesAccess implements viewtree.LiveNode.
func (v *view) HidesAccess() bool {
	return hidesSubtree(v) || v.window != nil && v.window.modalCovers()[v]
}

// activeRowFocus returns the live active descendant of the focused view when
// keyboard focus rests on a row-holding container (RoleListbox, RoleTree, etc.)
// so UIA focus and Narrator follow the active row while keys stay on the container.
func (w *window) activeRowFocus() *view {
	v := w.focusedView()
	if v == nil || v.deleted || v.field != nil || !v.viewProps().Role.HoldsRows() {
		return nil
	}
	if id := v.viewProps().ActiveDescendant; id != 0 {
		if target := w.view(id); target != nil && !target.deleted && !hidesSubtree(target) {
			return target
		}
	}
	return nil
}

// uiaFocusHook and uiaSelectedHook, when set by tests, intercept UIA focus and selection events.
var (
	uiaFocusHook    func(provider *uiaElement)
	uiaSelectedHook func(provider *uiaElement)
)

func (w *window) uiaRaiseFocus(e *uiaElement) {
	if e == nil || w.drawnDialog() != nil {
		return
	}
	if uiaFocusHook != nil {
		uiaFocusHook(e)
		return
	}
	if !uiaListening() {
		return
	}
	uiaRaiseAutomationEvent.Call(uintptr(unsafe.Pointer(&e.simple)), eventFocusChanged)
}

func (w *window) uiaElementSelected(e *uiaElement) {
	if e == nil || w.drawnDialog() != nil {
		return
	}
	if uiaSelectedHook != nil {
		uiaSelectedHook(e)
		return
	}
	if !uiaListening() {
		return
	}
	uiaRaiseAutomationEvent.Call(uintptr(unsafe.Pointer(&e.simple)), eventElementSelected)
}

// uiaFocusChanged tells clients field v took the keyboard focus. Under a dialog the window draws, whose buttons have the keys, they hear of it as the dialog closes (dialogFocusReturned).
func (w *window) uiaFocusChanged(v *view) {
	if v == nil || w.drawnDialog() != nil {
		return
	}
	target := v
	if active := w.activeRowFocus(); active != nil && v == w.focusedView() {
		target = active
	}
	w.uiaRaiseFocus(w.element(target.id, 0))
}

// uiaNotifyHook, when set by tests, intercepts active-descendant UIA notification events.
var uiaNotifyHook func(provider *uiaElement, text, activity string)

// uiaAnnounceActiveDescendant updates UIA clients when ViewProps.ActiveDescendant changes.
// A focused row-holding container (RoleListbox, RoleTree, etc.) moves UIA focus to the
// active row (or back to the container when cleared) so Narrator follows it while keyboard
// input stays on the container; other controls announce the newly active option from its
// provider with NotificationProcessing_MostRecent without moving focus.
func (w *window) uiaAnnounceActiveDescendant(v *view, batchAnnounced map[string]bool) {
	if v == nil || v.deleted {
		return
	}
	if v == w.focusedView() && v.field == nil && v.viewProps().Role.HoldsRows() {
		if active := w.activeRowFocus(); active != nil {
			w.uiaRaiseFocus(w.element(active.id, 0))
		} else {
			w.uiaRaiseFocus(w.element(v.id, 0))
		}
		return
	}
	if v.viewProps().ActiveDescendant == 0 {
		return
	}
	target := w.view(v.viewProps().ActiveDescendant)
	if target == nil || target.deleted {
		return
	}
	el := w.element(target.id, 0)
	text := el.spec(target).name
	if text == "" || batchAnnounced[text] {
		return
	}
	if uiaNotifyHook != nil {
		uiaNotifyHook(el, text, "nsgo.activeDescendant")
		return
	}
	if uiaRaiseNotificationEvent.Find() != nil || !uiaListening() {
		return
	}
	msg, _, _ := sysAllocString.Call(uintptr(unsafe.Pointer(wide(text))))
	activity, _, _ := sysAllocString.Call(uintptr(unsafe.Pointer(wide("nsgo.activeDescendant"))))
	const kindItemCompleted, processingMostRecent = 3, 3
	uiaRaiseNotificationEvent.Call(uintptr(unsafe.Pointer(&el.simple)), kindItemCompleted, processingMostRecent, msg, activity)
	sysFreeString.Call(msg)
	sysFreeString.Call(activity)
}

// uiaAnnounce has assistive technology read text, as a notification.
func (w *window) uiaAnnounce(text string) {
	if text == "" || uiaRaiseNotificationEvent.Find() != nil || !uiaListening() {
		return
	}
	root := w.element(0, 0)
	msg, _, _ := sysAllocString.Call(uintptr(unsafe.Pointer(wide(text))))
	activity, _, _ := sysAllocString.Call(uintptr(unsafe.Pointer(wide("nsgo.announce"))))
	const kindOther, processingAll = 4, 2
	uiaRaiseNotificationEvent.Call(uintptr(unsafe.Pointer(&root.simple)), kindOther, processingAll, msg, activity)
	sysFreeString.Call(msg)
	sysFreeString.Call(activity)
}

// canvasNodes returns a canvas's named parts.
func (v *view) canvasNodes() []driver.CanvasNode {
	if v.drawing == nil {
		return nil
	}
	return v.drawing.Nodes
}

// forgetElements disconnects the providers of a deleted view.
func (w *window) forgetElements(v *view) {
	if w.axFocusView == v.id {
		w.clearCanvasFocus()
	}
	w.forgetParts(v.id, 0, len(v.canvasNodes()))
}

// forgetParts disconnects the providers of view id's parts from through to: a deleted view's, or the canvas parts a new drawing no longer has. The last go first, as disconnecting a part asks for the view's element, which would come back once gone. Providers with outstanding COM references remain pinned in uiaElements until uiaRelease drops their count to 0.
func (w *window) forgetParts(id driver.NodeID, from, to int) {
	if w.uia == nil {
		return
	}
	for part := to; part >= from; part-- {
		k := uiaKey(id, part)
		if e := w.uia[k]; e != nil {
			e.disconnected.Store(true)
			disconnectUIAProvider(e)
			delete(w.uia, k)
		}
	}
}

// forgetUIA disconnects all providers still cached on the window, including
// the root provider (key 0), and clears w.uia. Providers with outstanding COM
// references remain pinned in uiaElements until uiaRelease drops their count to 0.
func (w *window) forgetUIA() {
	w.uiaChildren = nil
	if w.scanner != nil {
		forgetDialogElements(w.scanner)
	}
	if w.alert != nil {
		forgetDialogElements(w.alert)
	}
	if len(w.uia) == 0 {
		return
	}
	keys := make([]uint64, 0, len(w.uia))
	for k := range w.uia {
		if k != uiaKey(0, 0) {
			keys = append(keys, k)
		}
	}
	slices.SortFunc(keys, func(a, b uint64) int { return cmp.Compare(b, a) })
	for _, k := range keys {
		if e := w.uia[k]; e != nil {
			e.disconnected.Store(true)
			disconnectUIAProvider(e)
			delete(w.uia, k)
		}
	}
	if root := w.uia[uiaKey(0, 0)]; root != nil {
		root.disconnected.Store(true)
		disconnectUIAProvider(root)
		delete(w.uia, uiaKey(0, 0))
	}
	w.uia = nil
}
