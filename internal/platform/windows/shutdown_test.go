//go:build windows

package windows

import (
	"slices"
	"testing"

	"github.com/nsgo-dev/nsgo/internal/driver"
)

func TestPrimaryOnDestroyTearsDownSecondaryAndPrimaryResources(t *testing.T) {
	origWindows := windows
	origDestroy := destroyWindowFn
	origPostQuit := postQuitMessageFn
	origUIADisconnect := uiaDisconnectHwndFn
	origDisconnectProvider := disconnectUIAProvider
	origOleUninit := callOleUninitialize
	origMainGfx := mainGfx
	origGen := gfxGeneration
	defer func() {
		windows = origWindows
		destroyWindowFn = origDestroy
		postQuitMessageFn = origPostQuit
		uiaDisconnectHwndFn = origUIADisconnect
		disconnectUIAProvider = origDisconnectProvider
		callOleUninitialize = origOleUninit
		mainGfx = origMainGfx
		gfxGeneration = origGen
	}()

	windows = map[uintptr]*window{}
	// Core enables the tray, its teardown included, before it adds an icon.
	(*window)(nil).EnableTrays()

	var destroyedOrder []uintptr
	var uiaDisconnected []uintptr
	var postQuitCalls int
	var oleUninits int
	var gfxReleased int

	destroyWindowFn = func(hwnd uintptr) {
		destroyedOrder = append(destroyedOrder, hwnd)
		if w := windows[hwnd]; w != nil {
			w.onDestroy(hwnd)
		}
	}
	postQuitMessageFn = func(code uintptr) {
		if code != 0 {
			t.Errorf("PostQuitMessage code = %d, want 0", code)
		}
		if windows[100] != nil || windows[200] != nil || windows[300] != nil || windows[400] != nil {
			t.Errorf("PostQuitMessage ran while app windows still remained in windows map: %v", windows)
		}
		postQuitCalls++
	}
	uiaDisconnectHwndFn = func(hwnd uintptr) {
		uiaDisconnected = append(uiaDisconnected, hwnd)
	}
	disconnectUIAProvider = func(*uiaElement) {}
	callOleUninitialize = func() { oleUninits++ }

	mainGfx = &gfx{releaseCanvasShade: func() { gfxReleased++ }}
	startGen := gfxGeneration

	makeView := func(id driver.NodeID) *view { return &view{id: id} }

	primaryHUD := make(chan struct{})
	primaryView := makeView(1)
	primary := &window{
		hwnd:           100,
		primary:        true,
		closed:         make(chan struct{}),
		views:          []*view{nil, primaryView},
		swap:           &swapChain{},
		hud:            &hud{done: primaryHUD},
		trays:          map[uint32]*trayIcon{1: {cfg: driver.TrayConfig{ID: 1}}},
		oleInitialized: true,
	}
	primary.composition = &composition{w: primary}
	_ = primary.element(0, 0)

	secView := makeView(1)
	secondary := &window{
		hwnd:           200,
		hostWindow:     primary,
		kind:           driver.SurfaceWindow,
		closed:         make(chan struct{}),
		views:          []*view{nil, secView},
		swap:           &swapChain{},
		trays:          map[uint32]*trayIcon{2: {cfg: driver.TrayConfig{ID: 2}}},
		oleInitialized: true,
	}
	secondary.composition = &composition{w: secondary}
	_ = secondary.element(0, 0)

	panelView := makeView(1)
	panel := &window{
		hwnd:       300,
		hostWindow: primary,
		kind:       driver.SurfacePanel,
		closed:     make(chan struct{}),
		views:      []*view{nil, panelView},
		swap:       &swapChain{},
	}

	trayView := makeView(1)
	traySurface := &window{
		hwnd:       400,
		hostWindow: primary,
		kind:       driver.SurfaceTrayIcon,
		trayID:     1,
		closed:     make(chan struct{}),
		views:      []*view{nil, trayView},
	}

	// Unrelated embedded view sharing the thread must not be destroyed by primary
	// and must keep mainGfx alive until it closes too.
	unrelated := &window{
		hwnd:     500,
		embedded: true,
		closed:   make(chan struct{}),
		views:    []*view{nil, makeView(1)},
		swap:     &swapChain{},
	}

	for _, w := range []*window{primary, secondary, panel, traySurface, unrelated} {
		windows[w.hwnd] = w
	}

	primary.onDestroy(primary.hwnd)

	wantDestroyed := []uintptr{200, 300, 400}
	if !slices.Equal(destroyedOrder, wantDestroyed) {
		t.Fatalf("secondary destroy order = %v, want %v", destroyedOrder, wantDestroyed)
	}
	wantUIA := []uintptr{200, 300, 400, 100}
	if !slices.Equal(uiaDisconnected, wantUIA) {
		t.Fatalf("UIA disconnect order = %v, want %v", uiaDisconnected, wantUIA)
	}
	if postQuitCalls != 1 {
		t.Fatalf("PostQuitMessage calls = %d, want 1", postQuitCalls)
	}
	if oleUninits != 2 {
		t.Fatalf("OleUninitialize calls = %d, want 2 (secondary + primary)", oleUninits)
	}
	select {
	case <-primaryHUD:
	default:
		t.Error("primary perf HUD was not stopped")
	}

	for name, w := range map[string]*window{
		"primary":     primary,
		"secondary":   secondary,
		"panel":       panel,
		"traySurface": traySurface,
	} {
		if !w.destroyed {
			t.Errorf("%s did not run onDestroy", name)
		}
		if w.hwnd != 0 {
			t.Errorf("%s hwnd = %d, want 0", name, w.hwnd)
		}
		if w.swap != nil {
			t.Errorf("%s swap chain was not released", name)
		}
		if w.composition != nil {
			t.Errorf("%s composition was not released", name)
		}
		if w.hud != nil {
			t.Errorf("%s hud was not cleared", name)
		}
		if w.uia != nil {
			t.Errorf("%s UIA map was not cleared", name)
		}
		if len(w.trays) != 0 {
			t.Errorf("%s trays = %d, want 0", name, len(w.trays))
		}
		if w.oleInitialized {
			t.Errorf("%s oleInitialized remained true", name)
		}
		select {
		case <-w.closed:
		default:
			t.Errorf("%s closed channel was not closed", name)
		}
	}
	for name, v := range map[string]*view{
		"primary":     primaryView,
		"secondary":   secView,
		"panel":       panelView,
		"traySurface": trayView,
	} {
		if !v.deleted {
			t.Errorf("%s view was not destroyed", name)
		}
	}

	if len(windows) != 1 || windows[500] != unrelated {
		t.Fatalf("windows after primary destroy = %v, want only unrelated embedded view", windows)
	}
	if unrelated.destroyed {
		t.Fatal("unrelated embedded view was destroyed by primary shutdown")
	}
	if mainGfx == nil || gfxReleased != 0 {
		t.Fatalf("mainGfx released prematurely while unrelated view remained open")
	}

	// Closing the last remaining window must release mainGfx and bump gfxGeneration.
	unrelated.onDestroy(unrelated.hwnd)
	if len(windows) != 0 {
		t.Fatalf("windows after last window closed = %d, want 0", len(windows))
	}
	if mainGfx != nil {
		t.Fatal("mainGfx remained non-nil after last window closed")
	}
	if gfxReleased != 1 {
		t.Fatalf("mainGfx release count = %d, want 1", gfxReleased)
	}
	if gfxGeneration != startGen+1 {
		t.Fatalf("gfxGeneration = %d, want %d", gfxGeneration, startGen+1)
	}
	if postQuitCalls != 1 {
		t.Fatalf("embedded close posted WM_QUIT: calls = %d, want 1", postQuitCalls)
	}
}

func TestPrimaryOnDestroyReentrancyAndOwnedCascade(t *testing.T) {
	origWindows := windows
	origDestroy := destroyWindowFn
	origPostQuit := postQuitMessageFn
	origUIADisconnect := uiaDisconnectHwndFn
	origMainGfx := mainGfx
	origGen := gfxGeneration
	defer func() {
		windows = origWindows
		destroyWindowFn = origDestroy
		postQuitMessageFn = origPostQuit
		uiaDisconnectHwndFn = origUIADisconnect
		mainGfx = origMainGfx
		gfxGeneration = origGen
	}()

	windows = map[uintptr]*window{}

	var destroyCalls []uintptr
	var postQuitCalls int
	var gfxReleased int

	mainGfx = &gfx{releaseCanvasShade: func() { gfxReleased++ }}

	primary := &window{hwnd: 100, primary: true, closed: make(chan struct{})}
	owner := &window{hwnd: 200, hostWindow: primary, kind: driver.SurfaceWindow, closed: make(chan struct{})}
	ownedChild := &window{hwnd: 201, hostWindow: primary, parentWindow: owner, kind: driver.SurfaceWindow, closed: make(chan struct{})}
	// asyncClosing is a secondary marked as closing before primary shutdown began
	// whose HWND is not destroyed yet.
	asyncClosing := &window{hwnd: 202, hostWindow: primary, kind: driver.SurfacePanel, destroying: true, closed: make(chan struct{})}
	alreadyDestroyed := &window{hwnd: 203, hostWindow: primary, kind: driver.SurfacePanel, destroying: true, destroyed: true}

	for _, w := range []*window{primary, owner, ownedChild, asyncClosing} {
		windows[w.hwnd] = w
	}

	destroyWindowFn = func(hwnd uintptr) {
		destroyCalls = append(destroyCalls, hwnd)
		if hwnd == owner.hwnd {
			// Simulate Win32 synchronously destroying owned children and attempting
			// re-entrant WM_DESTROY on both primary and owner.
			owner.onDestroy(owner.hwnd)
			ownedChild.onDestroy(ownedChild.hwnd)
			primary.onDestroy(primary.hwnd)
			owner.onDestroy(owner.hwnd)
			return
		}
		if w := windows[hwnd]; w != nil {
			w.onDestroy(hwnd)
		}
	}
	postQuitMessageFn = func(uintptr) { postQuitCalls++ }
	uiaDisconnectHwndFn = func(uintptr) {}

	primary.onDestroy(primary.hwnd)
	// A duplicate WM_DESTROY on primary must be a complete no-op.
	primary.onDestroy(100)

	// owner (200) cascade-destroyed ownedChild (201), so destroyWindowFn must only
	// be called for 200 and 202 (never 201 or already-destroyed 203).
	wantCalls := []uintptr{200, 202}
	if !slices.Equal(destroyCalls, wantCalls) {
		t.Fatalf("destroyWindowFn calls = %v, want %v", destroyCalls, wantCalls)
	}
	if !owner.destroyed || !ownedChild.destroyed || !asyncClosing.destroyed || !alreadyDestroyed.destroyed {
		t.Fatal("not all secondary windows reached destroyed state")
	}
	if len(windows) != 0 {
		t.Fatalf("windows remaining = %d, want 0", len(windows))
	}
	if mainGfx != nil || gfxReleased != 1 {
		t.Fatalf("mainGfx=%v released=%d, want nil and 1", mainGfx, gfxReleased)
	}
	if postQuitCalls != 1 {
		t.Fatalf("PostQuitMessage calls = %d, want 1", postQuitCalls)
	}
}

func TestEmbeddedViewOnDestroyDestroysOwnSecondariesAndKeepsPrimary(t *testing.T) {
	origWindows := windows
	origDestroy := destroyWindowFn
	origPostQuit := postQuitMessageFn
	origUIADisconnect := uiaDisconnectHwndFn
	origMainGfx := mainGfx
	origGen := gfxGeneration
	defer func() {
		windows = origWindows
		destroyWindowFn = origDestroy
		postQuitMessageFn = origPostQuit
		uiaDisconnectHwndFn = origUIADisconnect
		mainGfx = origMainGfx
		gfxGeneration = origGen
	}()

	windows = map[uintptr]*window{}
	mainGfx = &gfx{}

	var destroyed []uintptr
	var postQuitCalls int
	destroyWindowFn = func(hwnd uintptr) {
		destroyed = append(destroyed, hwnd)
		if w := windows[hwnd]; w != nil {
			w.onDestroy(hwnd)
		}
	}
	postQuitMessageFn = func(uintptr) { postQuitCalls++ }
	uiaDisconnectHwndFn = func(uintptr) {}

	primary := &window{hwnd: 100, primary: true}
	embedded := &window{hwnd: 200, embedded: true}
	embeddedPanel := &window{hwnd: 201, hostWindow: embedded, kind: driver.SurfacePanel}
	for _, w := range []*window{primary, embedded, embeddedPanel} {
		windows[w.hwnd] = w
	}

	embedded.onDestroy(embedded.hwnd)

	if !slices.Equal(destroyed, []uintptr{201}) {
		t.Fatalf("embedded destroy calls = %v, want [201]", destroyed)
	}
	if !embedded.destroyed || !embeddedPanel.destroyed {
		t.Fatal("embedded view or its panel did not complete teardown")
	}
	if primary.destroyed || windows[100] != primary {
		t.Fatal("embedded teardown touched unrelated primary window")
	}
	if mainGfx == nil {
		t.Fatal("mainGfx released while primary window remained open")
	}
	if postQuitCalls != 0 {
		t.Fatalf("embedded teardown posted WM_QUIT %d times", postQuitCalls)
	}
}

func TestOnDestroyOutOfOrderViewsReleasesAll(t *testing.T) {
	origWindows := windows
	origPostQuit := postQuitMessageFn
	origUIADisconnect := uiaDisconnectHwndFn
	origDisconnectProvider := disconnectUIAProvider
	origOleUninit := callOleUninitialize
	origMainGfx := mainGfx
	origGen := gfxGeneration
	t.Cleanup(func() {
		windows = origWindows
		postQuitMessageFn = origPostQuit
		uiaDisconnectHwndFn = origUIADisconnect
		disconnectUIAProvider = origDisconnectProvider
		callOleUninitialize = origOleUninit
		mainGfx = origMainGfx
		gfxGeneration = origGen
	})

	windows = map[uintptr]*window{}
	mainGfx = nil
	postQuitMessageFn = func(uintptr) {}
	uiaDisconnectHwndFn = func(uintptr) {}
	disconnectUIAProvider = func(*uiaElement) {}
	callOleUninitialize = func() {}

	// Place the parent at a higher NodeID (50) than its children (1..30) to
	// exercise out-of-order teardown (e.g. after NodeID reuse/reparenting),
	// plus a retired leaving child and its retired grandchild (not in w.views).
	w := &window{
		hwnd:    300,
		primary: true,
		views:   make([]*view, 62),
		damage:  damage{backdrops: map[*view][]backdropArea{}},
	}
	windows[w.hwnd] = w

	parent := &view{id: 50, kind: driver.KindView}
	w.views[50] = parent
	w.damage.backdrops[parent] = []backdropArea{{}}

	children := make([]*view, 30)
	for i := range children {
		c := &view{id: driver.NodeID(i + 1), kind: driver.KindView, parent: parent}
		children[i] = c
		w.views[c.id] = c
		parent.children = append(parent.children, c)
		w.damage.backdrops[c] = []backdropArea{{}}
	}

	retiredGrandchild := &view{id: 61, kind: driver.KindView, retired: true}
	retiredChild := &view{
		id:       60,
		kind:     driver.KindView,
		retired:  true,
		leftFrom: parent,
		children: []*view{retiredGrandchild},
	}
	retiredGrandchild.parent = retiredChild
	parent.leaving = []leaving{{v: retiredChild}}
	w.damage.backdrops[retiredChild] = []backdropArea{{}}
	w.damage.backdrops[retiredGrandchild] = []backdropArea{{}}

	w.onDestroy(w.hwnd)

	if !parent.deleted || len(parent.children) != 0 || len(parent.leaving) != 0 || w.views[50] != nil {
		t.Fatalf("parent not fully destroyed: deleted=%v children=%d leaving=%d slot=%v",
			parent.deleted, len(parent.children), len(parent.leaving), w.views[50])
	}
	for _, c := range children {
		if !c.deleted || c.parent != nil || w.views[c.id] != nil {
			t.Errorf("child %d not fully destroyed: deleted=%v parent=%v slot=%v", c.id, c.deleted, c.parent, w.views[c.id])
		}
	}
	if !retiredChild.deleted || retiredChild.retired || retiredChild.leftFrom != nil || len(retiredChild.children) != 0 {
		t.Fatalf("retired child not fully destroyed: %+v", retiredChild)
	}
	if !retiredGrandchild.deleted || retiredGrandchild.retired || retiredGrandchild.parent != nil {
		t.Fatalf("retired grandchild not fully destroyed: %+v", retiredGrandchild)
	}
	if len(w.damage.backdrops) != 0 {
		t.Fatalf("damage.backdrops still has %d entries after onDestroy", len(w.damage.backdrops))
	}
}
