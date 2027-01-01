//go:build windows

package windows

import (
	"slices"
	"testing"

	"github.com/nsgo-dev/nsgo/internal/driver"
)

type postedMsg struct {
	hwnd   uintptr
	msg    uintptr
	wParam uintptr
	lParam uintptr
}

type dispatchedModalEvent struct {
	w  *window
	ev driver.Event
}

type modalTestHarness struct {
	posted      []postedMsg
	dispatched  []dispatchedModalEvent
	endMenuHits int
	destroyed   []uintptr
	menusFreed  []uintptr
}

func setupModalTest(t *testing.T) *modalTestHarness {
	t.Helper()
	origWindows := windows
	origDestroy := destroyWindowFn
	origPostQuit := postQuitMessageFn
	origUIADisconnect := uiaDisconnectHwndFn
	origDisconnectProvider := disconnectUIAProvider
	origOleUninit := callOleUninitialize
	origModalPost := modalPostMessageFn
	origEndMenu := endMenuFn
	origCreatePopup := createPopupMenuFn
	origDestroyMenu := destroyMenuFn
	origClientToScreen := clientToScreenFn
	origSetForeground := setForegroundWindowFn
	origTrackPopup := trackPopupMenuExFn
	origAppendPopup := appendPopupMenuFn
	origDispatch := modalDispatchEventFn
	origThreadID := currentThreadIDFn
	origUpdateTrayItem := updateOpenTrayMenuItemFn
	origInvalidateMenus := invalidateMenuWindowsFn

	modalDialogs.mu.Lock()
	origQueues := modalDialogs.queues
	modalDialogs.queues = map[uint32]*modalDialogQueue[*window]{}
	modalDialogs.mu.Unlock()

	t.Cleanup(func() {
		windows = origWindows
		destroyWindowFn = origDestroy
		postQuitMessageFn = origPostQuit
		uiaDisconnectHwndFn = origUIADisconnect
		disconnectUIAProvider = origDisconnectProvider
		callOleUninitialize = origOleUninit
		modalPostMessageFn = origModalPost
		endMenuFn = origEndMenu
		createPopupMenuFn = origCreatePopup
		destroyMenuFn = origDestroyMenu
		clientToScreenFn = origClientToScreen
		setForegroundWindowFn = origSetForeground
		trackPopupMenuExFn = origTrackPopup
		appendPopupMenuFn = origAppendPopup
		modalDispatchEventFn = origDispatch
		currentThreadIDFn = origThreadID
		updateOpenTrayMenuItemFn = origUpdateTrayItem
		invalidateMenuWindowsFn = origInvalidateMenus

		modalDialogs.mu.Lock()
		modalDialogs.queues = origQueues
		modalDialogs.mu.Unlock()
	})

	windows = map[uintptr]*window{}
	h := &modalTestHarness{}

	currentThreadIDFn = func() uint32 { return 77 }
	destroyWindowFn = func(hwnd uintptr) {
		h.destroyed = append(h.destroyed, hwnd)
		if w := windows[hwnd]; w != nil {
			w.onDestroy(hwnd)
		}
	}
	postQuitMessageFn = func(uintptr) {}
	uiaDisconnectHwndFn = func(uintptr) {}
	disconnectUIAProvider = func(*uiaElement) {}
	callOleUninitialize = func() {}
	modalPostMessageFn = func(hwnd, msg, wParam, lParam uintptr) {
		h.posted = append(h.posted, postedMsg{hwnd: hwnd, msg: msg, wParam: wParam, lParam: lParam})
	}
	endMenuFn = func() { h.endMenuHits++ }
	createPopupMenuFn = func() uintptr { return 0xCAFE }
	destroyMenuFn = func(menu uintptr) { h.menusFreed = append(h.menusFreed, menu) }
	clientToScreenFn = func(uintptr, *point) {}
	setForegroundWindowFn = func(uintptr) {}
	appendPopupMenuFn = func(_ *window, _ uintptr, entries []driver.MenuEntry, refs *[]menuRef, _ *[]uintptr) int {
		for _, e := range entries {
			if e.Separator {
				continue
			}
			*refs = append(*refs, menuRef{id: e.ID, role: e.Role, notInText: e.NotInText})
		}
		return len(entries)
	}
	modalDispatchEventFn = func(w *window, ev driver.Event) {
		h.dispatched = append(h.dispatched, dispatchedModalEvent{w: w, ev: ev})
	}
	return h
}

func assertNoZeroHWNDPost(t *testing.T, posted []postedMsg) {
	t.Helper()
	for i, m := range posted {
		if m.hwnd == 0 {
			t.Errorf("posted[%d] called PostMessageW with hwnd == 0 (msg=%#x)", i, m.msg)
		}
	}
}

func TestWindowsModalDialogsSerializeAcrossWindowsWithoutNesting(t *testing.T) {
	h := setupModalTest(t)

	primary := &window{hwnd: 100, primary: true, closed: make(chan struct{}), scale: 1}
	secondary := &window{hwnd: 200, hostWindow: primary, kind: driver.SurfaceWindow, closed: make(chan struct{}), scale: 1}
	windows[primary.hwnd] = primary
	windows[secondary.hwnd] = secondary

	var order []string
	active := 0
	maxActive := 0

	primary.queueDialog(func() {
		active++
		maxActive = max(maxActive, active)
		order = append(order, "primary:1")

		// While primary's IFileDialog::Show modal loop is active, secondary
		// queues a dialog and pumps wmDialog on secondary. It must NOT nest.
		secondary.queueDialog(func() {
			active++
			maxActive = max(maxActive, active)
			order = append(order, "secondary:1")
			secondary.dispatchModalEvent(driver.Event{Kind: driver.EventFiles, Count: 2})
			active--
		})
		secondary.showDialog()

		primary.dispatchModalEvent(driver.Event{Kind: driver.EventFiles, Count: 1})
		active--
	})

	// Process posted wmDialog messages in order as Win32 would.
	for i := 0; i < len(h.posted); i++ {
		msg := h.posted[i]
		if msg.msg != wmDialog {
			t.Fatalf("unexpected message %#x", msg.msg)
		}
		if w := windows[msg.hwnd]; w != nil {
			w.showDialog()
		}
	}

	assertNoZeroHWNDPost(t, h.posted)
	if maxActive != 1 {
		t.Fatalf("max concurrent modal dialogs = %d, want 1", maxActive)
	}
	if !slices.Equal(order, []string{"primary:1", "secondary:1"}) {
		t.Fatalf("dialog order = %v, want [primary:1 secondary:1]", order)
	}
	if len(h.posted) != 2 || h.posted[0].hwnd != primary.hwnd || h.posted[1].hwnd != secondary.hwnd {
		t.Fatalf("posted wakes = %+v, want [hwnd=100, hwnd=200]", h.posted)
	}
	if len(h.dispatched) != 2 || h.dispatched[0].w != primary || h.dispatched[1].w != secondary {
		t.Fatalf("dispatched events = %+v, want primary then secondary", h.dispatched)
	}
	if modalDialogs.get(77) != nil {
		t.Fatal("thread modal dialog queue was not pruned after draining")
	}
}

func TestWindowsDestroySecondaryDuringActiveDialogSkipsUnwindDispatchAndZeroPost(t *testing.T) {
	h := setupModalTest(t)

	primary := &window{hwnd: 100, primary: true, closed: make(chan struct{}), scale: 1}
	secondary := &window{hwnd: 200, hostWindow: primary, kind: driver.SurfaceWindow, closed: make(chan struct{}), scale: 1}
	windows[primary.hwnd] = primary
	windows[secondary.hwnd] = secondary

	ranQueuedSecondary := false
	ranQueuedPrimary := false

	secondary.queueDialog(func() {
		// Queue a second dialog on secondary (must be cancelled) and one on
		// live primary (must be woken after unwind with primary.hwnd, never 0).
		secondary.queueDialog(func() { ranQueuedSecondary = true })
		primary.queueDialog(func() {
			ranQueuedPrimary = true
			primary.dispatchModalEvent(driver.Event{Kind: driver.EventFiles, Count: 99})
		})

		// Simulate WM_APPLY executing WindowDestroy on secondary mid-modal.
		secondary.windowCommand(&driver.WindowCommand{Action: driver.WindowDestroy})

		// Post-modal continuation on secondary must perform zero dispatches.
		secondary.dispatchModalEvent(driver.Event{Kind: driver.EventFiles, Count: 1})
	})

	// Clear the initial wake post (to secondary.hwnd=200) before running the modal,
	// so every post observed below comes from destruction/unwind.
	if len(h.posted) != 1 || h.posted[0].hwnd != secondary.hwnd || h.posted[0].msg != wmDialog {
		t.Fatalf("initial posted = %+v, want single wmDialog to secondary", h.posted)
	}
	h.posted = nil

	secondary.showDialog()

	assertNoZeroHWNDPost(t, h.posted)
	if !secondary.destroyed || secondary.hwnd != 0 {
		t.Fatalf("secondary not destroyed cleanly: destroyed=%v hwnd=%#x", secondary.destroyed, secondary.hwnd)
	}
	if ranQueuedSecondary {
		t.Fatal("queued dialog on destroyed secondary window ran")
	}
	if len(h.dispatched) != 0 {
		t.Fatalf("expected zero engine.Dispatch calls on secondary unwind, got %+v", h.dispatched)
	}
	// Live primary's queued dialog must be woken with primary.hwnd (non-zero).
	if len(h.posted) != 1 || h.posted[0].hwnd != primary.hwnd || h.posted[0].msg != wmDialog {
		t.Fatalf("unwind posted = %+v, want single wmDialog to live primary (%d)", h.posted, primary.hwnd)
	}

	primary.showDialog()
	if !ranQueuedPrimary {
		t.Fatal("live primary's queued dialog did not run after secondary destroyed")
	}
	if len(h.dispatched) != 1 || h.dispatched[0].w != primary || h.dispatched[0].ev.Count != 99 {
		t.Fatalf("dispatched after primary ran = %+v, want primary event 99", h.dispatched)
	}
	if modalDialogs.get(77) != nil {
		t.Fatal("thread modal dialog queue was not pruned after draining")
	}
}

func TestWindowsDestroySecondaryDuringActiveDialogWithNoLivePeersPostsNothing(t *testing.T) {
	h := setupModalTest(t)

	primary := &window{hwnd: 100, primary: true, closed: make(chan struct{}), scale: 1}
	secondary := &window{hwnd: 200, hostWindow: primary, kind: driver.SurfaceWindow, closed: make(chan struct{}), scale: 1}
	windows[primary.hwnd] = primary
	windows[secondary.hwnd] = secondary

	secondary.queueDialog(func() {
		secondary.queueDialog(func() { t.Error("queued dialog on destroyed secondary must not run") })
		secondary.onDestroy(secondary.hwnd)
		secondary.dispatchModalEvent(driver.Event{Kind: driver.EventFiles, Count: 7})
	})
	h.posted = nil

	secondary.showDialog()

	if len(h.posted) != 0 {
		t.Fatalf("expected zero PostMessageW calls on unwind when no live peers remain, got %+v", h.posted)
	}
	if len(h.dispatched) != 0 {
		t.Fatalf("expected zero engine.Dispatch calls on unwind, got %+v", h.dispatched)
	}
	if modalDialogs.get(77) != nil {
		t.Fatal("thread modal dialog queue was not pruned")
	}
}

func TestWindowsDestroySecondaryDuringPopupMenuEndsMenuAndSkipsUnwind(t *testing.T) {
	cases := []struct {
		name    string
		destroy func(secondary *window)
	}{
		{
			name: "WindowDestroy",
			destroy: func(secondary *window) {
				secondary.windowCommand(&driver.WindowCommand{Action: driver.WindowDestroy})
			},
		},
		{
			name: "DirectWMDestroy",
			destroy: func(secondary *window) {
				secondary.onDestroy(secondary.hwnd)
			},
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			h := setupModalTest(t)

			primary := &window{hwnd: 100, primary: true, closed: make(chan struct{}), scale: 1}
			secondary := &window{hwnd: 200, hostWindow: primary, kind: driver.SurfaceWindow, closed: make(chan struct{}), scale: 1}
			windows[primary.hwnd] = primary
			windows[secondary.hwnd] = secondary

			choice := uint32(42)
			trackPopupMenuExFn = func(menu, flags, x, y, owner uintptr, params *tpmParams) uintptr {
				if !secondary.popupTracking {
					t.Error("expected popupTracking == true inside TrackPopupMenuEx")
				}
				// Queue another popup and set a pending test choice, then destroy secondary mid-modal.
				secondary.popups = append(secondary.popups, popupRequest{id: 2})
				secondary.popupChoice = &choice
				tc.destroy(secondary)
				// Return a chosen command index as if TrackPopupMenuEx returned one during unwind.
				return 1
			}

			secondary.popupMenu([]driver.MenuEntry{{Label: "Action", ID: 42}}, driver.Point{X: 10, Y: 20}, driver.Bounds{}, 1)
			if len(h.posted) != 1 || h.posted[0].hwnd != secondary.hwnd || h.posted[0].msg != wmPopup {
				t.Fatalf("initial popup post = %+v, want single wmPopup to secondary", h.posted)
			}
			h.posted = nil

			secondary.showPopup()

			if h.endMenuHits != 1 {
				t.Fatalf("EndMenu calls = %d, want 1", h.endMenuHits)
			}
			if secondary.popupTracking {
				t.Fatal("popupTracking remained true after unwind")
			}
			if len(secondary.popups) != 0 {
				t.Fatalf("popups queue not cleared on unwind: %d remaining", len(secondary.popups))
			}
			if secondary.popupChoice != nil {
				t.Fatal("popupChoice not cleared on unwind")
			}
			if !slices.Equal(h.menusFreed, []uintptr{0xCAFE}) {
				t.Fatalf("destroyed menus = %v, want [0xCAFE]", h.menusFreed)
			}
			if len(h.dispatched) != 0 {
				t.Fatalf("expected zero engine.Dispatch calls on popup unwind, got %+v", h.dispatched)
			}
			if len(h.posted) != 0 {
				t.Fatalf("expected zero PostMessageW calls on popup unwind, got %+v", h.posted)
			}
		})
	}
}

func TestWindowsDestroyDuringTrayScreenPopupSkipsWMNullPost(t *testing.T) {
	h := setupModalTest(t)

	primary := &window{
		hwnd:      100,
		primary:   true,
		closed:    make(chan struct{}),
		scale:     1,
		menuOwner: 900,
		trays:     map[uint32]*trayIcon{1: {}},
	}
	windows[primary.hwnd] = primary

	trackPopupMenuExFn = func(menu, flags, x, y, owner uintptr, params *tpmParams) uintptr {
		primary.onDestroy(primary.hwnd)
		return 0
	}

	primary.popups = append(primary.popups, popupRequest{
		entries: []driver.MenuEntry{{Label: "Open", ID: 10}},
		at:      driver.Point{X: 50, Y: 60},
		id:      5,
		screen:  true,
		tray:    1,
	})

	primary.showPopup()

	if h.endMenuHits != 1 {
		t.Fatalf("EndMenu calls = %d, want 1", h.endMenuHits)
	}
	if len(h.dispatched) != 0 {
		t.Fatalf("expected zero engine.Dispatch calls on unwind, got %+v", h.dispatched)
	}
	if len(h.posted) != 0 {
		t.Fatalf("expected zero PostMessageW calls (including wmNull) on unwind, got %+v", h.posted)
	}
}

func TestWindowsPrimaryShutdownCancelsSecondaryQueuedDialogsWithoutSpuriousPosts(t *testing.T) {
	h := setupModalTest(t)

	primary := &window{hwnd: 100, primary: true, closed: make(chan struct{}), scale: 1}
	sec1 := &window{hwnd: 200, hostWindow: primary, kind: driver.SurfaceWindow, closed: make(chan struct{}), scale: 1}
	sec2 := &window{hwnd: 300, hostWindow: primary, kind: driver.SurfaceWindow, closed: make(chan struct{}), scale: 1}
	windows[primary.hwnd] = primary
	windows[sec1.hwnd] = sec1
	windows[sec2.hwnd] = sec2

	sec1.queueDialog(func() { t.Error("sec1 dialog must not run after primary shutdown") })
	sec2.queueDialog(func() { t.Error("sec2 dialog must not run after primary shutdown") })
	sec1.popupTracking = true
	h.posted = nil

	primary.onDestroy(primary.hwnd)

	if h.endMenuHits != 1 {
		t.Fatalf("EndMenu calls during primary shutdown = %d, want 1", h.endMenuHits)
	}
	if len(h.posted) != 0 {
		t.Fatalf("expected zero PostMessageW calls during primary shutdown, got %+v", h.posted)
	}
	if modalDialogs.get(77) != nil {
		t.Fatal("thread modal dialog queue was not pruned after primary shutdown")
	}
}

func TestWindowsOpenTrayMenuUpdatesInPlaceAndClosesOnShapeChangeOrRemoval(t *testing.T) {
	t.Run("same_shape_updates_in_place_and_keeps_menu_open", func(t *testing.T) {
		h := setupModalTest(t)
		type itemUpdate struct {
			menu  uintptr
			cmdID uint32
			label string
			state uint32
		}
		var updates []itemUpdate
		invalidates := 0
		updateOpenTrayMenuItemFn = func(menu uintptr, cmdID uint32, item *winMenuItem) {
			updates = append(updates, itemUpdate{menu, cmdID, item.label, item.fState})
		}
		invalidateMenuWindowsFn = func() { invalidates++ }

		primary := &window{
			hwnd:      100,
			primary:   true,
			closed:    make(chan struct{}),
			scale:     1,
			menuOwner: 900,
			language:  "en",
			trays:     map[uint32]*trayIcon{1: {cfg: driver.TrayConfig{ID: 1}}},
		}
		windows[primary.hwnd] = primary

		var chosenIDs []uint32
		// Capture refs updated mid-tracking before TrackPopupMenuEx returns.
		var refsDuringTrack []menuRef
		trackPopupMenuExFn = func(menu, flags, x, y, owner uintptr, params *tpmParams) uintptr {
			primary.trayMenu(1, []driver.MenuEntry{
				{ID: 21, Label: "Tick 2", Checked: true},
				{Separator: true},
				{ID: 22, Label: "Settings", Disabled: true},
			}, 5, true)
			if primary.trayOpen != nil {
				refsDuringTrack = slices.Clone(primary.trayOpen.refs)
			}
			// Return 0 so chooseMenu does not touch nil engine; refsDuringTrack verifies
			// the updated action IDs that showPopup carries out on selection.
			return 0
		}

		primary.popups = append(primary.popups, popupRequest{
			entries: []driver.MenuEntry{
				{ID: 11, Label: "Tick 1"},
				{Separator: true},
				{ID: 12, Label: "Settings"},
			},
			at:     driver.Point{X: 50, Y: 60},
			id:     5,
			screen: true,
			tray:   1,
		})
		_ = chosenIDs
		primary.showPopup()

		if h.endMenuHits != 0 {
			t.Fatalf("same-shape update called EndMenu %d times, want 0", h.endMenuHits)
		}
		if invalidates != 1 {
			t.Fatalf("invalidateMenuWindows calls = %d, want 1", invalidates)
		}
		if len(updates) != 2 || updates[0].cmdID != 1 || updates[0].label != "Tick 2" || updates[0].state&mfsChecked == 0 ||
			updates[1].cmdID != 2 || updates[1].label != "Settings" || updates[1].state&mfsGrayed == 0 {
			t.Fatalf("unexpected in-place item updates: %+v", updates)
		}
		if len(refsDuringTrack) != 2 || refsDuringTrack[0].id != 21 || refsDuringTrack[1].id != 22 {
			t.Fatalf("open tray refs = %+v, want updated IDs [21, 22]", refsDuringTrack)
		}
		if primary.trayOpen != nil {
			t.Fatal("trayOpen was not cleared after TrackPopupMenuEx returned")
		}
	})

	t.Run("shape_change_closes_open_tray_menu", func(t *testing.T) {
		h := setupModalTest(t)
		updateOpenTrayMenuItemFn = func(uintptr, uint32, *winMenuItem) {
			t.Error("shape change must not update items in place")
		}
		invalidateMenuWindowsFn = func() {
			t.Error("shape change must not invalidate menu windows")
		}

		primary := &window{
			hwnd:      100,
			primary:   true,
			closed:    make(chan struct{}),
			scale:     1,
			menuOwner: 900,
			language:  "en",
			trays:     map[uint32]*trayIcon{1: {cfg: driver.TrayConfig{ID: 1}}},
		}
		windows[primary.hwnd] = primary

		trackPopupMenuExFn = func(menu, flags, x, y, owner uintptr, params *tpmParams) uintptr {
			primary.trayMenu(1, []driver.MenuEntry{
				{ID: 21, Label: "Tick 2"},
				{ID: 22, Label: "Settings"},
				{ID: 23, Label: "Quit"},
			}, 5, true)
			return 0
		}

		primary.popups = append(primary.popups, popupRequest{
			entries: []driver.MenuEntry{
				{ID: 11, Label: "Tick 1"},
				{ID: 12, Label: "Settings"},
			},
			at:     driver.Point{X: 50, Y: 60},
			id:     5,
			screen: true,
			tray:   1,
		})
		primary.showPopup()

		if h.endMenuHits != 1 {
			t.Fatalf("shape change EndMenu calls = %d, want 1", h.endMenuHits)
		}
	})

	t.Run("queued_update_and_tray_removal", func(t *testing.T) {
		h := setupModalTest(t)
		primary := &window{
			hwnd:      100,
			primary:   true,
			closed:    make(chan struct{}),
			scale:     1,
			menuOwner: 900,
			language:  "en",
			trays:     map[uint32]*trayIcon{1: {cfg: driver.TrayConfig{ID: 1}}},
		}
		windows[primary.hwnd] = primary

		// Updating while queued replaces the queued entries without opening a new menu.
		primary.popups = append(primary.popups, popupRequest{
			entries: []driver.MenuEntry{{ID: 11, Label: "Old"}},
			id:      5,
			screen:  true,
			tray:    1,
		})
		primary.trayMenu(1, []driver.MenuEntry{{ID: 21, Label: "Fresh"}}, 5, true)
		if len(primary.popups) != 1 || primary.popups[0].entries[0].ID != 21 || primary.popups[0].entries[0].Label != "Fresh" {
			t.Fatalf("queued popup after update = %+v", primary.popups)
		}
		if len(h.posted) != 0 {
			t.Fatalf("queued update should not post a second wmPopup: %+v", h.posted)
		}

		// Removing the tray while its menu is tracking closes it via EndMenu.
		trackPopupMenuExFn = func(menu, flags, x, y, owner uintptr, params *tpmParams) uintptr {
			primary.trayRemoved(1)
			return 0
		}
		primary.showPopup()
		if h.endMenuHits != 1 {
			t.Fatalf("tray removal EndMenu calls = %d, want 1", h.endMenuHits)
		}
	})
}
