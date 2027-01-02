package core

import (
	"errors"
	"fmt"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"github.com/nsgo-dev/nsgo/internal/driver"
)

func TestGesturesReportAndMerge(t *testing.T) {
	var pans []PanEvent
	var scales []float32
	h := newHost(t, Size{Width: 100, Height: 100}, func(cx *Scope) Node {
		return View{TestID: "card", Style: Style{Width: Pt(50), Height: Pt(50)},
			OnPan:         func(e PanEvent) { pans = append(pans, e) },
			PanActivation: PanActivation{ActiveOffsetX: 20},
			OnPinch:       func(e GestureEvent) { scales = append(scales, e.Value) }}
	})
	b := h.commit()
	n := h.find("card")
	for _, it := range b.Items {
		if it.ID == n.id && it.Kind == driver.ItemEvents && (!it.Events.Has(driver.EventPan) || !it.Events.Has(driver.EventPinch) || it.Events.Has(driver.EventRotation)) {
			t.Fatalf("events = %b", it.Events)
		}
		if it.ID == n.id && it.Kind == driver.ItemViewProps && it.ViewProps.PanActivation.ActiveOffsetX != 20 {
			t.Fatalf("props = %+v", it.ViewProps)
		}
	}
	h.tree.Dispatch(driver.Event{Kind: driver.EventPan, ID: n.id, Phase: GestureBegan, Point: Point{X: 20, Y: 0}, Position: Point{X: 25, Y: 10}, PagePosition: Point{X: 35, Y: 20}, ScreenPosition: Point{X: 135, Y: 220}})
	h.tree.Dispatch(driver.Event{Kind: driver.EventPan, ID: n.id, Phase: GestureEnded, Point: Point{X: 30, Y: 5}, Position: Point{X: 35, Y: 15}, PagePosition: Point{X: 45, Y: 25}, ScreenPosition: Point{X: 145, Y: 225}, Velocity: Point{X: 100, Y: 0}})
	h.tree.Dispatch(driver.Event{Kind: driver.EventPinch, ID: n.id, Phase: GestureChanged, Value: 1.5})
	if len(pans) != 2 || pans[0].ScreenPosition != (Point{X: 135, Y: 220}) || pans[1].Translation != (Point{X: 30, Y: 5}) || pans[1].Position != (Point{X: 35, Y: 15}) || pans[1].PagePosition != (Point{X: 45, Y: 25}) || pans[1].ScreenPosition != (Point{X: 145, Y: 225}) || pans[1].Velocity.X != 100 || pans[1].Phase != GestureEnded {
		t.Fatalf("pans = %+v", pans)
	}
	if !slices.Equal(scales, []float32{1.5}) {
		t.Fatalf("scales = %v", scales)
	}
	if !(driver.Event{Kind: driver.EventPan, Phase: GestureChanged}).Mergeable() || (driver.Event{Kind: driver.EventPan, Phase: GestureEnded}).Mergeable() {
		t.Fatal("only a gesture's moves merge")
	}
}

func TestPanActivationDecides(t *testing.T) {
	horizontal := PanActivation{ActiveOffsetX: 10, FailOffsetY: 5}
	for _, c := range []struct {
		a    PanActivation
		d    Point
		want int
	}{
		{PanActivation{}, Point{X: 3, Y: 4}, 0},
		{PanActivation{}, Point{X: 0, Y: -12}, 1},
		{horizontal, Point{X: -12, Y: 2}, 1},
		{horizontal, Point{X: 4, Y: 6}, -1},
		{horizontal, Point{X: 6, Y: 2}, 0},
	} {
		if got := c.a.Decide(c.d); got != c.want {
			t.Errorf("%+v.Decide(%v) = %d, want %d", c.a, c.d, got, c.want)
		}
	}
}

func TestWheelActivationMountsOnViewProps(t *testing.T) {
	want := WheelActivation{Source: WheelTouchpad, MinHorizontalRatio: 2.5}
	h := newHost(t, Size{Width: 100, Height: 100}, func(cx *Scope) Node {
		return View{
			TestID:          "row",
			Style:           Style{Width: Pt(80), Height: Pt(30)},
			WheelActivation: want,
			OnWheel:         func(WheelEvent) bool { return true },
		}
	})
	b := h.commit()
	n := h.find("row")
	var got WheelActivation
	found := false
	for _, it := range b.Items {
		if it.ID == n.id && it.Kind == driver.ItemViewProps {
			got = it.ViewProps.WheelActivation
			found = true
		}
	}
	if !found || got != want {
		t.Fatalf("mounted WheelActivation = (%+v, found=%v), want %+v", got, found, want)
	}
}

func TestWindowCommands(t *testing.T) {
	lights := WindowControls{TrafficLights: Point{X: 20, Y: 18}}
	h := newHost(t, Size{Width: 200, Height: 100}, func(cx *Scope) Node {
		cx.SetTitleBar(TitleBarHidden, 40)
		cx.SetWindowControls(lights)
		cx.SetWindowMaterial(WindowMaterialSidebar)
		cx.SetFullScreen(true, "display-2")
		cx.SetFullScreen(false)
		return View{TestID: "bar", Desktop: DesktopViewProps{WindowDrag: WindowDragOn}}
	})
	b := h.commit()
	var cmds []driver.WindowCommand
	for _, it := range b.Items {
		if it.Kind == driver.ItemWindow {
			cmds = append(cmds, *it.Window())
		}
	}
	if want := []driver.WindowCommand{
		{Action: driver.WindowSetTitleBar, TitleBar: TitleBarHidden, Height: 40},
		{Action: driver.WindowSetControls, Controls: lights},
		{Action: driver.WindowSetMaterial, Material: WindowMaterialSidebar},
		{Action: driver.WindowSetFullScreen, On: true, DisplayID: "display-2"},
		{Action: driver.WindowSetFullScreen},
	}; !slices.Equal(cmds, want) {
		t.Fatalf("window commands = %+v, want %+v", cmds, want)
	}
	if p := h.find("bar").props; p.WindowDrag != WindowDragOn {
		t.Fatalf("props = %+v", p)
	}
}

func TestFullScreenAvailabilityAndScreenErrors(t *testing.T) {
	var (
		rootScope *Scope
		fsErrs    []error
		oriErrs   []error
		childErrs []error
	)
	h := newHost(t, Size{Width: 200, Height: 100}, func(cx *Scope) Node {
		rootScope = cx
		cx.OnFullScreenError(func(err error) { fsErrs = append(fsErrs, err) })
		cx.OnOrientationError(func(err error) { oriErrs = append(oriErrs, err) })
		return View{}
	})
	h.commit()

	if rootScope.Env().CanFullScreen() {
		t.Fatal("CanFullScreen() = true in zero env, want false")
	}
	h.tree.SetEnvironment(Environment{OS: OSWeb, CanFullScreen: true, HardwareConcurrency: 8, DeviceMemoryGB: 8})
	if !rootScope.Env().CanFullScreen() {
		t.Fatal("CanFullScreen() = false after SetEnvironment, want true")
	}
	if rootScope.Env().HardwareConcurrency() != 8 || rootScope.Env().DeviceMemoryGB() != 8 {
		t.Fatalf("device hints = (%d, %v), want (8, 8)", rootScope.Env().HardwareConcurrency(), rootScope.Env().DeviceMemoryGB())
	}

	child := rootScope.Child()
	child.Run(func() {
		child.OnFullScreenError(func(err error) { childErrs = append(childErrs, err) })
	})

	h.tree.Dispatch(driver.Event{Kind: driver.EventFullScreenError, Index: driver.ScreenErrorNotAllowed, Text: "permissions policy"})
	h.tree.Dispatch(driver.Event{Kind: driver.EventFullScreenError, Index: driver.ScreenErrorUnsupported, Text: "no fullscreen API"})
	child.Dispose()
	h.tree.Dispatch(driver.Event{Kind: driver.EventFullScreenError, Index: driver.ScreenErrorFailed, Text: "aborted"})

	if len(fsErrs) != 3 {
		t.Fatalf("fsErrs = %v, want 3", fsErrs)
	}
	if !errors.Is(fsErrs[0], ErrFullScreenNotAllowed) || ErrorCode(fsErrs[0]) != CodeDenied {
		t.Errorf("fsErrs[0] = %v (code %q), want ErrFullScreenNotAllowed / CodeDenied", fsErrs[0], ErrorCode(fsErrs[0]))
	}
	if !errors.Is(fsErrs[1], ErrFullScreenUnsupported) || !errors.Is(fsErrs[1], errors.ErrUnsupported) || ErrorCode(fsErrs[1]) != CodeUnavailable {
		t.Errorf("fsErrs[1] = %v (code %q), want ErrFullScreenUnsupported / ErrUnsupported / CodeUnavailable", fsErrs[1], ErrorCode(fsErrs[1]))
	}
	if fsErrs[2].Error() != "aborted" {
		t.Errorf("fsErrs[2] = %q, want aborted", fsErrs[2])
	}
	if len(childErrs) != 2 {
		t.Fatalf("childErrs = %d, want 2 (disposed scope must stop receiving errors)", len(childErrs))
	}

	h.tree.Dispatch(driver.Event{Kind: driver.EventOrientationError, Index: driver.ScreenErrorNotAllowed, Text: "requires fullscreen"})
	h.tree.Dispatch(driver.Event{Kind: driver.EventOrientationError, Index: driver.ScreenErrorUnsupported, Text: "unsupported"})
	if len(oriErrs) != 2 {
		t.Fatalf("oriErrs = %v, want 2", oriErrs)
	}
	if !errors.Is(oriErrs[0], ErrOrientationNotAllowed) || ErrorCode(oriErrs[0]) != CodeDenied {
		t.Errorf("oriErrs[0] = %v (code %q), want ErrOrientationNotAllowed / CodeDenied", oriErrs[0], ErrorCode(oriErrs[0]))
	}
	if !errors.Is(oriErrs[1], ErrOrientationUnsupported) || !errors.Is(oriErrs[1], errors.ErrUnsupported) || ErrorCode(oriErrs[1]) != CodeUnavailable {
		t.Errorf("oriErrs[1] = %v (code %q), want ErrOrientationUnsupported / ErrUnsupported / CodeUnavailable", oriErrs[1], ErrorCode(oriErrs[1]))
	}
}

// TestReopenOrdersTheOneSurfaceFront: where the platform opens no windows of the app's, as on Windows and Linux, a reopen no handler hears brings the app's one window to the front, and one a handler hears leaves it to the handler.
func TestReopenOrdersTheOneSurfaceFront(t *testing.T) {
	var cx0 *Scope
	h := newHost(t, Size{Width: 200, Height: 100}, func(cx *Scope) Node {
		cx0 = cx
		return Text{Content: "main"}
	})
	h.commit()
	orders := func() int {
		n := 0
		for _, it := range h.commit().Items {
			if it.Kind == driver.ItemWindow && it.Window().Action == driver.WindowOrderFront {
				n++
			}
		}
		return n
	}
	h.tree.Dispatch(driver.Event{Kind: driver.EventReopen})
	if n := orders(); n != 1 {
		t.Fatalf("a reopen without a handler ordered the window front %d times, want 1", n)
	}
	heard := 0
	cx0.OnReopen(func() { heard++ })
	h.tree.Dispatch(driver.Event{Kind: driver.EventReopen})
	if n := orders(); n != 0 || heard != 1 {
		t.Fatalf("a reopen with a handler: %d orders front, heard %d times", n, heard)
	}
}

func TestApplicationMenuFollowsItsOwner(t *testing.T) {
	var log []string
	var open *Signal[bool]
	h := newHost(t, Size{Width: 100, Height: 100}, func(cx *Scope) Node {
		open = NewSignal(cx, true)
		return Show{When: open.Get, Then: func(cx *Scope) Node {
			cx.SetApplicationMenu([]MenuItem{
				{Label: "App", Items: []MenuItem{{Role: MenuQuit}}},
				{Label: "File", Items: []MenuItem{
					{Label: "New", Shortcut: "Cmd+N", OnSelect: func() { log = append(log, "new") }},
					{Separator: true},
					{Label: "Wrap", Checked: true},
				}},
			})
			return View{}
		}}
	})
	var menu []driver.MenuEntry
	for _, it := range h.commit().Items {
		if it.Kind == driver.ItemMenu {
			menu = it.Menu()
		}
	}
	if len(menu) != 2 || menu[0].Items[0].Label != "Quit" || menu[0].Items[0].ID != 0 {
		t.Fatalf("menu = %+v", menu)
	}
	file := menu[1].Items
	if file[0].Shortcut != "meta+n" || file[0].ID == 0 || !file[1].Separator || !file[2].Checkable {
		t.Fatalf("file = %+v", file)
	}
	h.tree.Dispatch(driver.Event{Kind: driver.EventMenu, Count: file[0].ID})
	open.Set(false)
	restored := false
	for _, it := range h.commit().Items {
		restored = restored || it.Kind == driver.ItemMenu && it.Menu() == nil
	}
	h.tree.Dispatch(driver.Event{Kind: driver.EventMenu, Count: file[0].ID})
	if !restored || !slices.Equal(log, []string{"new"}) {
		t.Fatalf("restored = %v, log = %q", restored, log)
	}
}

func TestClosingApplicationMenuOwnerRestoresPreviousSurface(t *testing.T) {
	h := newHost(t, Size{Width: 100, Height: 100}, func(*Scope) Node { return View{} })
	rt := h.tree.rt
	previous := &Tree{rt: rt, root: h.tree.root, menuOrder: 1}
	owner := &Tree{rt: rt, root: h.tree.root, menuOrder: 2, closed: true}
	rt.surfaces = []*Tree{previous, owner}
	rt.menuBar = owner
	owner.menuClosed()
	if rt.menuBar != previous || !previous.keysChanged || !previous.changed {
		t.Fatalf("menu bar = %p, previous flags keys=%v changed=%v; want previous and both invalidated", rt.menuBar, previous.keysChanged, previous.changed)
	}
}

func TestDockMenuFollowsItsOwner(t *testing.T) {
	var log []string
	var open *Signal[bool]
	h := newHost(t, Size{Width: 100, Height: 100}, func(cx *Scope) Node {
		open = NewSignal(cx, true)
		return Show{When: open.Get, Then: func(cx *Scope) Node {
			cx.SetDockMenu([]MenuItem{
				{Label: "New Window", OnSelect: func() { log = append(log, "new") }},
				{Label: "More", Items: []MenuItem{{Label: "Open", OnSelect: func() { log = append(log, "open") }}}},
			})
			return View{}
		}}
	})
	var menu []driver.MenuEntry
	for _, it := range h.commit().Items {
		if it.Kind == driver.ItemDockMenu {
			menu = it.Menu()
		}
	}
	if len(menu) != 2 || menu[0].ID == 0 || menu[1].Items[0].ID == 0 {
		t.Fatalf("dock menu = %+v", menu)
	}
	h.tree.Dispatch(driver.Event{Kind: driver.EventDockMenu, Count: menu[1].Items[0].ID})
	open.Set(false)
	removed := false
	for _, it := range h.commit().Items {
		removed = removed || it.Kind == driver.ItemDockMenu && it.Menu() == nil
	}
	h.tree.Dispatch(driver.Event{Kind: driver.EventDockMenu, Count: menu[0].ID})
	if !removed || !slices.Equal(log, []string{"open"}) {
		t.Fatalf("removed = %v, log = %q", removed, log)
	}
}

// Pending app icon menus follow call order across surfaces, even though the app surface always commits before its child windows.
func TestDockMenuPendingReplacementAcrossSurfaces(t *testing.T) {
	cases := []struct {
		name           string
		appLast, clear bool
	}{
		{"window then app", true, false},
		{"app then window", false, false},
		{"app clears window", true, true},
		{"window clears app", false, true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			var app, child *Scope
			w := newWindows(t, func(cx *Scope) {
				app = cx
				cx.OpenWindow(WindowOptions{}, func(cx *Scope) Node { child = cx; return View{} })
			})
			first, last, latestSurface := app, child, uint32(1)
			if tc.appLast {
				first, last, latestSurface = child, app, 0
			}
			first.SetDockMenu([]MenuItem{{Label: "Old", OnSelect: func() {}}})
			var latest []MenuItem
			if !tc.clear {
				latest = []MenuItem{{Label: "Latest", OnSelect: func() {}}}
			}
			last.SetDockMenu(latest)
			w.commit()
			for _, surface := range []uint32{0, 1} {
				items := w.take(surface, driver.ItemDockMenu)
				if surface != latestSurface {
					if len(items) != 0 {
						t.Errorf("superseded surface %d sent %d menus", surface, len(items))
					}
				} else if len(items) != 1 {
					t.Errorf("latest surface sent %d menus", len(items))
				} else if tc.clear && items[0].Menu() != nil || !tc.clear && (len(items[0].Menu()) != 1 || items[0].Menu()[0].Label != "Latest") {
					t.Errorf("latest menu %+v", items[0].Menu())
				}
			}
		})
	}
}

// dockMenus are the app icon menus a batch sends, in order.
func dockMenus(b *driver.MountBatch) [][]driver.MenuEntry {
	var menus [][]driver.MenuEntry
	for _, it := range b.Items {
		if it.Kind == driver.ItemDockMenu {
			menus = append(menus, it.Menu())
		}
	}
	return menus
}

// TestDockMenuTasksByLabel runs a Windows Jump List's tasks, which name the item by its label, as the app starts with one before it set its menu and later: an enabled top-level action runs once, anything else does nothing.
func TestDockMenuTasksByLabel(t *testing.T) {
	var log []string
	var ready *Signal[bool]
	h := newHost(t, Size{Width: 100, Height: 100}, func(cx *Scope) Node {
		ready = NewSignal(cx, false)
		cx.Effect(func() {
			if !ready.Get() {
				return
			}
			cx.SetDockMenu([]MenuItem{
				{Label: "New Window", OnSelect: func() { log = append(log, "new") }},
				{Label: "Paused", Disabled: true, OnSelect: func() { log = append(log, "paused") }},
				{Label: "More", Items: []MenuItem{{Label: "Open", OnSelect: func() { log = append(log, "open") }}}},
			})
		})
		return View{}
	})
	h.commit()
	h.tree.Dispatch(driver.Event{Kind: driver.EventDockMenu, Text: "New Window"})
	h.tree.Dispatch(driver.Event{Kind: driver.EventDockMenu, Text: "Missing"})
	h.drain()
	if len(log) != 0 {
		t.Fatalf("before the menu: log = %q", log)
	}
	ready.Set(true)
	h.commit()
	h.drain()
	if !slices.Equal(log, []string{"new"}) {
		t.Fatalf("once the menu is set: log = %q", log)
	}
	for _, label := range []string{"New Window", "Paused", "More", "Open", "Missing"} {
		h.tree.Dispatch(driver.Event{Kind: driver.EventDockMenu, Text: label})
	}
	h.drain()
	if !slices.Equal(log, []string{"new", "new"}) {
		t.Fatalf("log = %q", log)
	}
}

// TestDockMenuTaskAfterItsMenuWent: a task chosen after the menu's owner went, as Windows keeps the Jump List, does nothing, and does not run when a menu with that label comes back.
func TestDockMenuTaskAfterItsMenuWent(t *testing.T) {
	var log []string
	var open *Signal[bool]
	h := newHost(t, Size{Width: 100, Height: 100}, func(cx *Scope) Node {
		open = NewSignal(cx, true)
		return Show{When: open.Get, Then: func(cx *Scope) Node {
			cx.SetDockMenu([]MenuItem{{Label: "New Window", OnSelect: func() { log = append(log, "new") }}})
			return View{}
		}}
	})
	h.commit()
	open.Set(false)
	h.commit()
	h.tree.Dispatch(driver.Event{Kind: driver.EventDockMenu, Text: "New Window"})
	h.drain()
	open.Set(true)
	h.commit()
	h.drain()
	if len(log) != 0 {
		t.Fatalf("log = %q", log)
	}
}

// TestDockMenuSetAgainForgetsTheItemsBefore: an effect setting the menu again sends it in place of the one before, without removing it between, and an item of the menu before, chosen as its menu was replaced, does nothing.
func TestDockMenuSetAgainForgetsTheItemsBefore(t *testing.T) {
	var log []string
	var version *Signal[int]
	h := newHost(t, Size{Width: 100, Height: 100}, func(cx *Scope) Node {
		version = NewSignal(cx, 0)
		cx.Effect(func() {
			v := version.Get()
			cx.SetDockMenu([]MenuItem{{Label: "Library", OnSelect: func() { log = append(log, fmt.Sprint("library ", v)) }}})
		})
		return View{}
	})
	first := dockMenus(h.commit())
	if len(first) != 1 || len(first[0]) != 1 || first[0][0].ID == 0 {
		t.Fatalf("dock menus = %+v", first)
	}
	version.Set(1)
	second := dockMenus(h.commit())
	if len(second) != 1 || len(second[0]) != 1 || second[0][0].ID == first[0][0].ID {
		t.Fatalf("dock menus set again = %+v", second)
	}
	h.tree.Dispatch(driver.Event{Kind: driver.EventDockMenu, Count: first[0][0].ID})
	h.tree.Dispatch(driver.Event{Kind: driver.EventDockMenu, Count: second[0][0].ID})
	h.tree.Dispatch(driver.Event{Kind: driver.EventDockMenu, Text: "Library"})
	if !slices.Equal(log, []string{"library 1", "library 1"}) {
		t.Fatalf("log = %q", log)
	}
}

func TestRecentFilesCommands(t *testing.T) {
	h := newHost(t, Size{Width: 100, Height: 100}, func(cx *Scope) Node {
		cx.AddRecentFile("example.nsgo")
		cx.AddRecentFile("")
		cx.ClearRecentFiles()
		return View{}
	})
	var recent []driver.MountItem
	for _, item := range h.commit().Items {
		if item.Kind == driver.ItemRecentFile {
			recent = append(recent, item)
		}
	}
	abs, err := filepath.Abs("example.nsgo")
	if err != nil {
		t.Fatal(err)
	}
	if len(recent) != 2 || recent[0].Value != abs || recent[0].On || !recent[1].On {
		t.Fatalf("recent file commands = %+v", recent)
	}
}

// TestApplicationMenuSetAgainKeepsTheBar sends a menu an effect sets
// again in place of the one before, without the default between them,
// which a menu bar would show for a moment.
func TestApplicationMenuSetAgainKeepsTheBar(t *testing.T) {
	var checked *Signal[bool]
	h := newHost(t, Size{Width: 100, Height: 100}, func(cx *Scope) Node {
		checked = NewSignal(cx, true)
		cx.Effect(func() {
			cx.SetApplicationMenu([]MenuItem{{Label: "View", Items: []MenuItem{{Label: "Sidebar", Checked: checked.Get()}}}})
		})
		return View{}
	})
	h.commit()
	checked.Set(false)
	var menus [][]driver.MenuEntry
	for _, it := range h.commit().Items {
		if it.Kind == driver.ItemMenu {
			menus = append(menus, it.Menu())
		}
	}
	if len(menus) != 1 || menus[0] == nil || menus[0][0].Items[0].Checked {
		t.Fatalf("menus sent = %+v, want the new one alone", menus)
	}
}

// TestApplicationMenuSetAgainUnchangedSendsNothing keeps the menu the
// platform shows when an effect sets it again for a change it doesn't
// show: choosing an item by its shown ID runs the callback set last.
func TestApplicationMenuSetAgainUnchangedSendsNothing(t *testing.T) {
	var photo, checked *Signal[int]
	var chose []int
	h := newHost(t, Size{Width: 100, Height: 100}, func(cx *Scope) Node {
		photo, checked = NewSignal(cx, 1), NewSignal(cx, 0)
		cx.Effect(func() {
			p := photo.Get()
			cx.SetApplicationMenu([]MenuItem{
				{Label: "App", Items: []MenuItem{{Role: MenuQuit}}},
				{Label: "Photo", Items: []MenuItem{
					{Label: "Rotate", Shortcut: "]", OnSelect: func() { chose = append(chose, p) }},
					{Label: "Inspector", Checked: checked.Get() == 1, OnSelect: func() {}},
				}},
			})
		})
		return View{}
	})
	menus := func() (sent [][]driver.MenuEntry) {
		for _, it := range h.commit().Items {
			if it.Kind == driver.ItemMenu {
				sent = append(sent, it.Menu())
			}
		}
		return sent
	}
	first := menus()
	if len(first) != 1 {
		t.Fatalf("menus sent first = %d, want 1", len(first))
	}
	rotate := first[0][1].Items[0].ID
	photo.Set(2)
	if sent := menus(); len(sent) != 0 {
		t.Fatalf("menus sent again unchanged: %d, want none", len(sent))
	}
	h.tree.Dispatch(driver.Event{Kind: driver.EventMenu, Count: rotate})
	if !slices.Equal(chose, []int{2}) {
		t.Fatalf("chose %v by the shown ID, want the callback set last", chose)
	}
	checked.Set(1)
	sent := menus()
	if len(sent) != 1 || !sent[0][1].Items[1].Checked {
		t.Fatalf("menus sent with a check changed = %+v, want the new one", sent)
	}
	h.tree.Dispatch(driver.Event{Kind: driver.EventMenu, Count: sent[0][1].Items[0].ID})
	if !slices.Equal(chose, []int{2, 2}) {
		t.Fatalf("chose %v after the check, want [2 2]", chose)
	}
}

// TestApplicationMenuEmptyAfterNilSendsEmptyMenu distinguishes the platform's
// default menu (nil) from an explicit empty menu ([]MenuItem{}), and resends
// when an item's disabled, shortcut, or action presence changes.
func TestApplicationMenuEmptyAfterNilSendsEmptyMenu(t *testing.T) {
	var mode *Signal[int]
	h := newHost(t, Size{Width: 100, Height: 100}, func(cx *Scope) Node {
		mode = NewSignal(cx, 0)
		cx.Effect(func() {
			switch mode.Get() {
			case 0:
				cx.SetApplicationMenu(nil)
			case 1:
				cx.SetApplicationMenu([]MenuItem{})
			case 2:
				cx.SetApplicationMenu([]MenuItem{{Label: "File", Items: []MenuItem{{Label: "Open", Shortcut: "mod+o"}}}})
			case 3:
				cx.SetApplicationMenu([]MenuItem{{Label: "File", Items: []MenuItem{{Label: "Open", Shortcut: "mod+o", Disabled: true}}}})
			case 4:
				cx.SetApplicationMenu([]MenuItem{{Label: "File", Items: []MenuItem{{Label: "Open", Shortcut: "mod+shift+o", Disabled: true}}}})
			case 5:
				cx.SetApplicationMenu([]MenuItem{{Label: "File", Items: []MenuItem{{Label: "Open", Shortcut: "mod+shift+o", Disabled: true, OnSelect: func() {}}}}})
			}
		})
		return View{}
	})
	menus := func() (sent [][]driver.MenuEntry) {
		for _, it := range h.commit().Items {
			if it.Kind == driver.ItemMenu {
				sent = append(sent, it.Menu())
			}
		}
		return sent
	}
	if sent := menus(); len(sent) != 1 || sent[0] != nil {
		t.Fatalf("initial nil menu = %+v, want [nil]", sent)
	}
	mode.Set(1)
	if sent := menus(); len(sent) != 1 || sent[0] == nil || len(sent[0]) != 0 {
		t.Fatalf("empty menu after nil = %+v, want one non-nil empty menu", sent)
	}
	for _, next := range []int{2, 3, 4, 5} {
		mode.Set(next)
		if sent := menus(); len(sent) != 1 {
			t.Fatalf("mode %d sent %d menus, want 1", next, len(sent))
		}
	}
}

func TestApplicationMenuStandardRolesAndRadios(t *testing.T) {
	h := newHost(t, Size{Width: 100, Height: 100}, func(cx *Scope) Node {
		cx.SetApplicationMenu([]MenuItem{
			{Label: "App", Items: []MenuItem{{Role: MenuServices}}},
			{Role: MenuWindowMenu, Items: []MenuItem{{Role: MenuBringAllToFront}}},
			{Role: MenuHelpMenu},
			{Label: "Edit", Items: []MenuItem{
				{Role: MenuPasteAndMatchStyle, When: MenuAuto}, {Role: MenuDelete, Shortcut: "delete", When: MenuAuto},
				{Role: MenuStartSpeaking}, {Role: MenuStopSpeaking},
				{Label: "One", Radio: true, Checked: true, OnSelect: func() {}}, {Label: "Two", Radio: true, OnSelect: func() {}},
			}},
		})
		return View{}
	})
	var menu []driver.MenuEntry
	for _, it := range h.commit().Items {
		if it.Kind == driver.ItemMenu {
			menu = it.Menu()
		}
	}
	if len(menu) != 4 || menu[0].Items[0].Role != MenuServices || menu[0].Items[0].Label != "Services" ||
		menu[1].Role != MenuWindowMenu || menu[1].Label != "Window" || menu[1].Items[0].Role != MenuBringAllToFront ||
		menu[2].Role != MenuHelpMenu || menu[2].Label != "Help" || len(menu[2].Items) != 0 {
		t.Fatalf("menus = %+v", menu)
	}
	items := menu[3].Items
	// No text field handles Paste and Match Style's key, so its shortcut stays the menu's; Delete's key is the field's.
	if len(items) != 6 || items[0].Role != MenuPasteAndMatchStyle || items[0].NotInText || items[1].Role != MenuDelete || !items[1].NotInText {
		t.Fatalf("editing roles = %+v", items)
	}
	if !items[4].Radio || !items[4].Checkable || !items[4].Checked || items[4].ID == 0 || !items[5].Radio || !items[5].Checkable || items[5].Checked {
		t.Fatalf("radios = %+v", items[4:])
	}
}

func TestBordersPerSide(t *testing.T) {
	red, blue := RGB(0xff0000), RGB(0x0000ff)
	for _, c := range []struct {
		s    Style
		want driver.ViewStyle
	}{
		{Style{BorderWidth: 2, BorderColor: red}, driver.ViewStyle{BorderWidth: 2, BorderColor: red}},
		{Style{Borders: All(3), BorderColor: red}, driver.ViewStyle{BorderWidth: 3, BorderColor: red}},
		{Style{Borders: Edges{Bottom: 1}, BorderColor: red},
			driver.ViewStyle{Borders: Edges{Bottom: 1}, BorderColors: AllColors(red)}},
		{Style{BorderWidth: 2, BorderColor: red, BorderColors: EdgeColors{Left: blue}},
			driver.ViewStyle{Borders: All(2), BorderColors: EdgeColors{Top: red, Right: red, Bottom: red, Left: blue}}},
	} {
		got := c.s.viewStyle(Size{}, 0, false)
		got.Opacity = 0
		if got != c.want {
			t.Errorf("%+v: got %+v, want %+v", c.s, got, c.want)
		}
	}
}

func TestCursorStyleReachesTheView(t *testing.T) {
	s := Style{Cursor: CursorColResize}
	if got := s.viewStyle(Size{}, 0, false).Cursor; got != CursorColResize {
		t.Fatalf("view cursor = %v, want the style's", got)
	}
	if got := (Style{Cursor: CursorRowResize}).Merge(Style{Cursor: CursorPointer}).Cursor; got != CursorPointer {
		t.Fatalf("merged cursor = %v, want the later style's", got)
	}
	if got := CursorRowResize.Name(); got != "row-resize" {
		t.Fatalf("cursor name = %q, want its CSS name", got)
	}
}

func TestMenuWhenLeavesInputsTheirKeys(t *testing.T) {
	h := newHost(t, Size{Width: 100, Height: 100}, func(cx *Scope) Node {
		cx.SetApplicationMenu([]MenuItem{{Label: "Edit", Items: []MenuItem{
			{Label: "Find", Shortcut: "mod+f", When: MenuAuto},
			{Label: "Select line", Shortcut: "mod+a", When: MenuAuto},
			{Label: "Run", Shortcut: "mod+r", When: MenuNotEditing},
			{Label: "Save", Shortcut: "mod+s"},
		}}})
		return View{}
	})
	var menu []driver.MenuEntry
	for _, it := range h.commit().Items {
		if it.Kind == driver.ItemMenu {
			menu = it.Menu()
		}
	}
	var got []bool
	for _, e := range menu[0].Items {
		got = append(got, e.NotInText)
	}
	if !slices.Equal(got, []bool{false, true, true, false}) {
		t.Errorf("NotInText = %v: auto leaves select all, notEditing every key", got)
	}
}

func TestCursorPointAnswersOnceAndReportsUnsupported(t *testing.T) {
	h := newHost(t, Size{Width: 100, Height: 100}, func(*Scope) Node { return View{} })
	h.tree.SetEnvironment(Environment{OS: OSWindows})
	var got Point
	var available bool
	calls := 0
	done := func(p Point, ok bool) {
		got, available = p, ok
		calls++
	}
	h.root.CursorPoint(done)
	var id uint32
	for _, it := range h.commit().Items {
		if it.Kind == driver.ItemCursorPoint {
			id = it.Count
		}
	}
	if id == 0 || calls != 0 {
		t.Fatalf("request id = %d, calls = %d", id, calls)
	}
	want := Point{X: -240, Y: 125}
	answer := driver.Event{Kind: driver.EventCursorPoint, Count: id, Point: want, Finished: true}
	h.tree.Dispatch(answer)
	h.tree.Dispatch(answer)
	if got != want || !available || calls != 1 {
		t.Fatalf("got %v, available = %v, calls = %d", got, available, calls)
	}
	for _, env := range []Environment{{OS: OSIOS}, {OS: OSWindows, Simulated: true}} {
		before := calls
		h.tree.SetEnvironment(env)
		h.root.CursorPoint(done)
		if got != (Point{}) || available || calls != before+1 {
			t.Fatalf("unsupported environment %+v returned %v, available = %v, calls = %d", env, got, available, calls-before)
		}
	}
}

func TestMenuIconsCarriedAndCloned(t *testing.T) {
	svg := MustParseSVG([]byte(`<svg viewBox="0 0 24 24"><rect width="24" height="24" fill="currentColor"/></svg>`))
	raw := []byte{0x89, 'P', 'N', 'G', 1, 2, 3}
	h := newHost(t, Size{Width: 100, Height: 100}, func(cx *Scope) Node {
		cx.SetApplicationMenu([]MenuItem{
			{Label: "File", Items: []MenuItem{
				{Label: "New", Icon: MenuIcon{Data: raw, Template: true}},
				{Label: "Folder", Icon: MenuIcon{SVG: svg}},
				{Label: "Asset", Icon: MenuIcon{Source: ImageSource{URI: "asset:/save.png"}}},
			}},
		})
		cx.SetDockMenu([]MenuItem{
			{Label: "Quick", Icon: MenuIcon{SVG: svg}},
		})
		return View{}
	})
	raw[0] = 0x00 // mutate after SetApplicationMenu
	var appMenu, dockMenu []driver.MenuEntry
	for _, it := range h.commit().Items {
		switch it.Kind {
		case driver.ItemMenu:
			appMenu = it.Menu()
		case driver.ItemDockMenu:
			dockMenu = it.Menu()
		}
	}
	if len(appMenu) != 1 || len(appMenu[0].Items) != 3 {
		t.Fatalf("appMenu = %+v", appMenu)
	}
	items := appMenu[0].Items
	if len(items[0].Icon.Data) != 7 || items[0].Icon.Data[0] != 0x89 || !items[0].Icon.Template {
		t.Fatalf("New icon = %+v, want cloned PNG bytes with Template", items[0].Icon)
	}
	if items[1].Icon.SVG != svg || !items[1].Icon.IsTemplate() {
		t.Fatalf("Folder icon = %+v, want SVG", items[1].Icon)
	}
	if items[2].Icon.Source.URI != "asset:/save.png" {
		t.Fatalf("Asset icon = %+v, want asset:/save.png", items[2].Icon)
	}
	if len(dockMenu) != 1 || dockMenu[0].Icon.SVG != svg {
		t.Fatalf("dockMenu = %+v", dockMenu)
	}
}

// The default title bar takes the opaque color along the top of the window's content: the topmost view spanning the root's top edge with a solid background, sent again only as it changes, and 0, the system's colors, when nothing opaque spans the edge (#2852).
func TestWindowBackgroundFollowsTopOfContent(t *testing.T) {
	var bg *Signal[Color]
	var half, faded *Signal[bool]
	h := newHost(t, Size{Width: 200, Height: 100}, func(cx *Scope) Node {
		bg, half, faded = NewSignal(cx, RGB(0x202020)), NewSignal(cx, false), NewSignal(cx, false)
		return View{Style: Style{FlexGrow: 1}, Children: []Node{
			View{StyleFunc: func() Style {
				s := Style{FlexGrow: 1, Background: bg.Get()}
				if half.Get() {
					s.Width = Pct(50)
				}
				if faded.Get() {
					s.Opacity = Alpha(0.5)
				}
				return s
			}, Children: []Node{View{Style: Style{Height: Pt(20), Background: RGB(0xff0000)}}}},
		}}
	})
	backgrounds := func(b *driver.MountBatch) []Color {
		var out []Color
		for _, it := range b.Items {
			if it.Kind == driver.ItemWindow && it.Window().Action == driver.WindowSetBackground {
				out = append(out, it.Window().Color)
			}
		}
		return out
	}
	step := func(name string, change func(), want ...Color) {
		t.Helper()
		if change != nil {
			change()
		}
		if got := backgrounds(h.commit()); !slices.Equal(got, want) {
			t.Fatalf("%s: backgrounds = %v, want %v", name, got, want)
		}
	}
	step("first", nil, RGB(0x202020))
	step("unchanged", func() { h.tree.markLayout(h.tree.view) })
	step("recolored", func() { bg.Set(RGB(0xfafafa)) }, RGB(0xfafafa))
	step("see-through, the child's red shows", func() { bg.Set(RGBA(0xfafafa, 0.5)) }, RGB(0xff0000))
	step("faded", func() { bg.Set(RGB(0x101010)); faded.Set(true) }, 0)
	step("opaque again", func() { faded.Set(false) }, RGB(0x101010))
	step("not spanning the edge", func() { half.Set(true) }, 0)
}

// Hoisted overlays and modals (such as toasts, dialogs and sheets) never override or clear the blended title bar color, and transparent pass-through siblings let the opaque color behind them show while translucent ones block it; a zero-width root reports 0 (#2852).
func TestWindowBackgroundSkipsOverlaysAndTransparentSiblings(t *testing.T) {
	var dialogOpen, modalOpen, absTint *Signal[bool]
	h := newHost(t, Size{Width: 200, Height: 100}, func(cx *Scope) Node {
		dialogOpen, modalOpen, absTint = NewSignal(cx, false), NewSignal(cx, false), NewSignal(cx, false)
		return View{Style: Style{FlexGrow: 1}, Children: []Node{
			View{Style: Style{FlexGrow: 1, Background: RGB(0x1e2030)}},
			// A transparent absolute sibling spanning the top edge passes through until tinted.
			View{StyleFunc: func() Style {
				s := Style{Position: Absolute, Left: Pt(0), Top: Pt(0), Width: Pct(100), Height: Pt(40)}
				if absTint.Get() {
					s.Background = RGBA(0x000000, 0.5)
				}
				return s
			}},
			// A permanently mounted transparent top overlay, as ui.Toasts mounts.
			Overlay{Style: Style{Position: Absolute, Left: Pt(0), Top: Pt(0), Width: Pct(100), Height: Pt(60)}},
			// A covering translucent overlay, as ui.Dialog or ui.Sheet mounts.
			Show{When: dialogOpen.Get, Then: func(*Scope) Node {
				return Overlay{Style: Style{Position: Absolute, Left: Pt(0), Top: Pt(0), Width: Pct(100), Height: Pct(100), Background: RGBA(0x000000, 0.4)}}
			}},
			// A modal layer hoisted onto the root view.
			Show{When: modalOpen.Get, Then: func(*Scope) Node {
				return Modal{Style: Style{FlexGrow: 1, Background: RGB(0xffffff)}}
			}},
		}}
	})
	backgrounds := func(b *driver.MountBatch) []Color {
		var out []Color
		for _, it := range b.Items {
			if it.Kind == driver.ItemWindow && it.Window().Action == driver.WindowSetBackground {
				out = append(out, it.Window().Color)
			}
		}
		return out
	}
	step := func(name string, change func(), want ...Color) {
		t.Helper()
		if change != nil {
			change()
		}
		if got := backgrounds(h.commit()); !slices.Equal(got, want) {
			t.Fatalf("%s: backgrounds = %v, want %v", name, got, want)
		}
	}
	step("with transparent overlay and absolute sibling", nil, RGB(0x1e2030))
	step("opening translucent dialog overlay keeps background", func() { dialogOpen.Set(true) })
	step("closing dialog overlay keeps background", func() { dialogOpen.Set(false) })
	step("opening modal keeps background", func() { modalOpen.Set(true) })
	step("closing modal keeps background", func() { modalOpen.Set(false) })
	step("tinting absolute sibling clears blended color", func() { absTint.Set(true) }, 0)
	step("clearing absolute sibling tint restores color", func() { absTint.Set(false) }, RGB(0x1e2030))

	zero := newHost(t, Size{Width: 0, Height: 100}, func(*Scope) Node {
		return View{Style: Style{FlexGrow: 1, Background: RGB(0x1e2030)}}
	})
	if got := backgrounds(zero.commit()); len(got) != 0 {
		t.Fatalf("zero-width root: backgrounds = %v, want none", got)
	}
}

func TestIdleTimeAnswersOnceAndReportsUnsupported(t *testing.T) {
	h := newHost(t, Size{Width: 100, Height: 100}, func(*Scope) Node { return View{} })
	h.tree.SetEnvironment(Environment{OS: OSMacOS, CanReadIdleTime: true})
	if !Untracked(h.root, h.root.CanReadIdleTime) {
		t.Fatal("CanReadIdleTime is false where the platform answers")
	}
	var got time.Duration
	var available bool
	calls := 0
	done := func(d time.Duration, ok bool) {
		got, available = d, ok
		calls++
	}
	h.root.IdleTime(done)
	var id uint32
	for _, it := range h.commit().Items {
		if it.Kind == driver.ItemIdleTime {
			id = it.Count
		}
	}
	if id == 0 || calls != 0 {
		t.Fatalf("request id = %d, calls = %d", id, calls)
	}
	answer := driver.Event{Kind: driver.EventIdleTime, Count: id, Duration: 90 * time.Second, Finished: true}
	h.tree.Dispatch(answer)
	h.tree.Dispatch(answer)
	if got != 90*time.Second || !available || calls != 1 {
		t.Fatalf("got %v, available = %v, calls = %d", got, available, calls)
	}
	for _, env := range []Environment{{OS: OSLinux}, {OS: OSWindows, CanReadIdleTime: true, Simulated: true}} {
		before := calls
		h.tree.SetEnvironment(env)
		h.root.IdleTime(done)
		for _, it := range h.commit().Items {
			if it.Kind == driver.ItemIdleTime {
				t.Fatalf("environment %+v asked the platform", env)
			}
		}
		if got != 0 || available || calls != before+1 || Untracked(h.root, h.root.CanReadIdleTime) {
			t.Fatalf("unsupported environment %+v returned %v, available = %v, calls = %d", env, got, available, calls-before)
		}
	}
}

func TestWatchIdleHearsThePlatformUntilStopped(t *testing.T) {
	h := newHost(t, Size{Width: 100, Height: 100}, func(*Scope) Node { return View{} })
	watches := func() []driver.MountItem {
		var out []driver.MountItem
		for _, it := range h.commit().Items {
			if it.Kind == driver.ItemWatchIdle {
				out = append(out, it)
			}
		}
		return out
	}
	// A platform that gives the idle time has nothing of its own to say.
	for _, env := range []Environment{{OS: OSMacOS, CanReadIdleTime: true}, {OS: OSLinux}, {OS: OSLinux, CanWatchIdle: true, Simulated: true}} {
		h.tree.SetEnvironment(env)
		if _, ok := h.root.WatchIdle(time.Minute, func(bool) {}); ok || len(watches()) != 0 {
			t.Fatalf("environment %+v watched", env)
		}
		if got := Untracked(h.root, h.root.CanWatchIdle); got != env.CanReadIdleTime {
			t.Fatalf("environment %+v: CanWatchIdle = %v", env, got)
		}
	}
	h.tree.SetEnvironment(Environment{OS: OSLinux, CanWatchIdle: true})
	if !Untracked(h.root, h.root.CanWatchIdle) || Untracked(h.root, h.root.CanReadIdleTime) {
		t.Fatal("a platform that only watches does not say so")
	}
	restricted := h.root.Child()
	restricted.Run(func() {
		restricted.ProvideAccess(allows(func(req AccessRequest) bool { return req.Permission != AccessIdleTime }))
		if _, ok := restricted.WatchIdle(time.Minute, func(bool) {}); ok || Untracked(restricted, restricted.CanWatchIdle) {
			t.Fatal("a scope without AccessIdleTime watches")
		}
	})
	var changes []bool
	child := h.root.Child()
	child.Run(func() {
		if _, ok := child.WatchIdle(5*time.Minute, func(idle bool) { changes = append(changes, idle) }); !ok {
			t.Fatal("the platform's watch did not start")
		}
	})
	started := watches()
	if len(started) != 1 || !started[0].On || started[0].Time != 5*time.Minute {
		t.Fatalf("started %+v", started)
	}
	id := started[0].Count
	for _, idle := range []bool{true, false} {
		h.tree.Dispatch(driver.Event{Kind: driver.EventIdleWatch, Count: id, Finished: idle})
	}
	h.tree.Dispatch(driver.Event{Kind: driver.EventIdleWatch, Count: id + 1, Finished: true})
	if !slices.Equal(changes, []bool{true, false}) {
		t.Fatalf("changes = %v, want [true false]", changes)
	}
	child.Dispose()
	if ended := watches(); len(ended) != 1 || ended[0].On || ended[0].Count != id {
		t.Fatalf("disposal sent %+v", ended)
	}
	h.tree.Dispatch(driver.Event{Kind: driver.EventIdleWatch, Count: id, Finished: true})
	if len(changes) != 2 {
		t.Fatal("a disposed watch still hears the platform")
	}
}

func TestWatchPointerLifecycleAndSharedHook(t *testing.T) {
	h := newHost(t, Size{Width: 100, Height: 100}, func(*Scope) Node { return View{} })
	h.tree.SetEnvironment(Environment{OS: OSMacOS, CanWatchPointer: true})
	if !Untracked(h.root, h.root.CanWatchPointer) {
		t.Fatal("CanWatchPointer is false where platform supports it")
	}

	watchItems := func() []bool {
		var out []bool
		for _, it := range h.commit().Items {
			if it.Kind == driver.ItemWatchPointer {
				out = append(out, it.On)
			}
		}
		return out
	}

	var first, second []PointerEvent
	stop1 := h.root.WatchPointer(func(ev PointerEvent) { first = append(first, ev) })
	child := h.root.Child()
	var stop2 func()
	child.Run(func() {
		stop2 = child.WatchPointer(func(ev PointerEvent) { second = append(second, ev) })
	})
	// Two observers share a single ItemWatchPointer(On: true).
	if got := watchItems(); !slices.Equal(got, []bool{true}) {
		t.Fatalf("watch items = %v, want [true]", got)
	}

	ev1 := PointerEvent{Kind: PointerDown, Button: MouseButtonLeft, Clicks: 1, Point: Point{X: 300, Y: 400}, Time: 1234 * time.Millisecond}
	h.tree.Dispatch(driver.Event{Kind: driver.EventPointerWatch, Data: &driver.PointerEvent{Kind: driver.PointerDown, Button: MouseButtonLeft, Clicks: 1, Point: Point{X: 300, Y: 400}, Time: 1234 * time.Millisecond}})
	if len(first) != 1 || first[0] != ev1 || len(second) != 1 || second[0] != ev1 {
		t.Fatalf("first=%+v second=%+v, want %+v", first, second, ev1)
	}

	// Stopping the first leaves the platform hook active for the second.
	stop1()
	stop1() // idempotent
	if got := watchItems(); len(got) != 0 {
		t.Fatalf("watch items after first stop = %v, want none", got)
	}

	ev2 := PointerEvent{Kind: PointerUp, Button: MouseButtonLeft, Clicks: 1, Point: Point{X: 300, Y: 400}, Time: 1290 * time.Millisecond}
	h.tree.Dispatch(driver.Event{Kind: driver.EventPointerWatch, Data: &driver.PointerEvent{Kind: driver.PointerUp, Button: MouseButtonLeft, Clicks: 1, Point: Point{X: 300, Y: 400}, Time: 1290 * time.Millisecond}})
	if len(first) != 1 || len(second) != 2 || second[1] != ev2 {
		t.Fatalf("after stop1: first=%+v second=%+v", first, second)
	}

	// Disposing the second observer's scope removes the shared hook.
	child.Dispose()
	stop2() // safe after disposal
	if got := watchItems(); !slices.Equal(got, []bool{false}) {
		t.Fatalf("watch items after disposal = %v, want [false]", got)
	}

	// Starting and immediately stopping before commit emits no item.
	s := h.root.WatchPointer(func(PointerEvent) {})
	s()
	if got := watchItems(); len(got) != 0 {
		t.Fatalf("immediate start+stop emitted %v", got)
	}
}

func TestWatchPointerAccessAndUnsupported(t *testing.T) {
	h := newHost(t, Size{Width: 100, Height: 100}, func(*Scope) Node { return View{} })
	h.tree.SetEnvironment(Environment{OS: OSLinux, CanWatchPointer: false})
	if Untracked(h.root, h.root.CanWatchPointer) {
		t.Fatal("CanWatchPointer is true on unsupported platform")
	}
	stop := h.root.WatchPointer(func(PointerEvent) { t.Fatal("unexpected event on unsupported platform") })
	for _, it := range h.commit().Items {
		if it.Kind == driver.ItemWatchPointer {
			t.Fatal("unsupported platform emitted ItemWatchPointer")
		}
	}
	stop()

	// Simulated environment reports false even if CanWatchPointer is set.
	h.tree.SetEnvironment(Environment{OS: OSMacOS, CanWatchPointer: true, Simulated: true})
	if Untracked(h.root, h.root.CanWatchPointer) {
		t.Fatal("CanWatchPointer is true in simulated environment")
	}

	// Access refusal blocks CanWatchPointer and WatchPointer.
	h.tree.SetEnvironment(Environment{OS: OSMacOS, CanWatchPointer: true})
	restricted := h.root.Child()
	restricted.Run(func() {
		restricted.ProvideAccess(allows(func(req AccessRequest) bool { return req.Permission != AccessWatchPointer }))
		if Untracked(restricted, restricted.CanWatchPointer) {
			t.Fatal("CanWatchPointer is true despite Access refusal")
		}
		stopDenied := restricted.WatchPointer(func(PointerEvent) { t.Fatal("denied scope received event") })
		stopDenied()
	})
	for _, it := range h.commit().Items {
		if it.Kind == driver.ItemWatchPointer {
			t.Fatal("denied scope emitted ItemWatchPointer")
		}
	}
}

func TestMouseAsTouchMakesThePointerCoarse(t *testing.T) {
	var pointers []Pointer
	h := newHost(t, Size{Width: 100, Height: 100}, func(cx *Scope) Node {
		cx.Effect(func() { pointers = append(pointers, cx.Env().Pointer()) })
		return View{}
	})
	items := func() []bool {
		var out []bool
		for _, it := range h.commit().Items {
			if it.Kind == driver.ItemMouseAsTouch {
				out = append(out, it.On)
			}
		}
		return out
	}

	// Where the platform cannot, the mouse stays a mouse and nothing is sent.
	h.tree.SetEnvironment(Environment{OS: OSLinux, Idiom: IdiomDesktop})
	h.root.SetMouseAsTouch(true)
	if got := items(); len(got) != 0 {
		t.Fatalf("unsupported platform sent %v", got)
	}
	if p := Untracked(h.root, h.root.Env().Pointer); p != PointerFine {
		t.Fatalf("Pointer = %v where the platform cannot, want fine", p)
	}
	if !Untracked(h.root, h.root.MouseAsTouch) {
		t.Fatal("MouseAsTouch is false after SetMouseAsTouch(true)")
	}
	h.root.SetMouseAsTouch(false)

	h.tree.SetEnvironment(Environment{OS: OSLinux, Idiom: IdiomDesktop, CanUseMouseAsTouch: true})
	if !Untracked(h.root, h.root.CanUseMouseAsTouch) {
		t.Fatal("CanUseMouseAsTouch is false where the platform can")
	}
	pointers = nil
	h.root.SetMouseAsTouch(true)
	h.root.SetMouseAsTouch(true) // unchanged: sends nothing more
	if got := items(); !slices.Equal(got, []bool{true}) {
		t.Fatalf("items = %v, want [true]", got)
	}
	if !slices.Equal(pointers, []Pointer{PointerCoarse}) {
		t.Fatalf("pointers = %v, want [coarse]", pointers)
	}

	// A report of the environment keeps the touch.
	h.tree.SetEnvironment(Environment{OS: OSLinux, Idiom: IdiomDesktop, CanUseMouseAsTouch: true, FontScale: 1.2})
	if p := Untracked(h.root, h.root.Env().Pointer); p != PointerCoarse {
		t.Fatalf("Pointer = %v after a new environment, want coarse", p)
	}

	h.root.SetMouseAsTouch(false)
	if got := items(); !slices.Equal(got, []bool{false}) {
		t.Fatalf("items = %v, want [false]", got)
	}
	if p := Untracked(h.root, h.root.Env().Pointer); p != PointerFine {
		t.Fatalf("Pointer = %v after turning it off, want fine", p)
	}

	// A touch device's pointer is coarse either way.
	h.tree.SetEnvironment(Environment{OS: OSAndroid, Idiom: IdiomPhone, CanUseMouseAsTouch: true})
	if p := Untracked(h.root, h.root.Env().Pointer); p != PointerCoarse {
		t.Fatalf("Pointer = %v on a phone, want coarse", p)
	}
}
