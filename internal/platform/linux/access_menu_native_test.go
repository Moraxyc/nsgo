//go:build linux && !android

package linux

import (
	"fmt"
	"os"
	"os/exec"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/ebitengine/purego"
	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/internal/driver"
)

// atspiActions reads and runs the actions of AT-SPI nodes.
type atspiActions struct {
	iface func(uintptr) uintptr
	count func(uintptr, uintptr) int32
	name  func(uintptr, int32, uintptr) uintptr
	do    func(uintptr, int32, uintptr) int32
}

func loadATSPIActions(t *testing.T) (a atspiActions) {
	t.Helper()
	lib, err := purego.Dlopen("libatspi.so.0", purego.RTLD_NOW|purego.RTLD_GLOBAL)
	if err != nil {
		t.Skip("needs libatspi: ", err)
	}
	purego.RegisterLibFunc(&a.iface, lib, "atspi_accessible_get_action_iface")
	purego.RegisterLibFunc(&a.count, lib, "atspi_action_get_n_actions")
	purego.RegisterLibFunc(&a.name, lib, "atspi_action_get_action_name")
	purego.RegisterLibFunc(&a.do, lib, "atspi_action_do_action")
	return a
}

func (a atspiActions) names(node uintptr) (names []string) {
	actions := a.iface(node)
	if actions == 0 {
		return nil
	}
	defer gObjectUnref(actions)
	for i := range a.count(actions, 0) {
		s := a.name(actions, i, 0)
		names = append(names, goString(s))
		gFree(s)
	}
	return names
}

func (a atspiActions) run(t *testing.T, node uintptr, i int) {
	t.Helper()
	actions := a.iface(node)
	defer gObjectUnref(actions)
	if a.do(actions, int32(i), 0) == 0 {
		t.Fatal("AT-SPI could not run the action")
	}
}

// TestContextMenuReachesATSPI asks a view, as Orca does, for the context menu a view around it listens for, through the menu.popup action the view offers AT-SPI, and finds the action gone once none listens (#5752).
func TestContextMenuReachesATSPI(t *testing.T) {
	if want, ok := os.LookupEnv("NSGO_TEST_MENU_WANT"); ok {
		node, _, _, clear := findAccessTestNode(t)
		defer gObjectUnref(node)
		actions := loadATSPIActions(t)
		for deadline := time.Now().Add(5 * time.Second); ; time.Sleep(20 * time.Millisecond) {
			clear(node)
			names := actions.names(node)
			at := slices.Index(names, "menu.popup")
			if want == "offered" && at >= 0 {
				actions.run(t, node, at)
				return
			}
			if want == "gone" && at < 0 {
				return
			}
			if time.Now().After(deadline) {
				t.Fatalf("the view offers %q, want menu.popup %s", names, want)
			}
		}
	}
	if os.Getenv("NSGO_TEST_ACCESS_PROCESS") != t.Name() {
		bus, err := exec.LookPath("dbus-run-session")
		if err != nil {
			t.Skip("needs dbus-run-session")
		}
		cmd := exec.Command(bus, "--", os.Args[0], "-test.run=^"+t.Name()+"$", "-test.v", "-test.timeout=60s")
		cmd.Env = append(os.Environ(), "NSGO_TEST_ACCESS_PROCESS="+t.Name(), "GTK_A11Y=atspi")
		runAccessibilityProcess(t, cmd)
		return
	}
	var state *core.Signal[string]
	var scope *core.Scope
	w := startTestWindow(t, func(cx *core.Scope) core.Node {
		scope = cx
		state = core.NewSignal(cx, "none")
		opened := core.NewSignal(cx, "")
		cx.Effect(func() { cx.SetTitle("access-menu|" + state.Get() + opened.Get()) })
		return core.Dynamic(func(cx *core.Scope) core.Node {
			v := core.View{}
			if state.Get() == "listening" {
				v.OnContextMenu = func(e core.ContextMenuEvent) {
					opened.Set(fmt.Sprintf("|%v,%v %v", e.PagePosition.X, e.PagePosition.Y, e.Keyboard))
				}
			}
			v.Children = []core.Node{core.View{Role: core.RoleGroup, Label: accessTestLabel, Style: core.Style{Width: core.Pt(100), Height: core.Pt(40)}}}
			return v
		})
	}, Options{Title: "access-menu", Width: 150, Height: 150})
	waitForTitle(t, w, "access-menu|none")
	for _, step := range []struct{ state, want, title string }{{"none", "gone", "none"}, {"listening", "offered", "listening|1,39 true"}, {"over", "gone", "over|1,39 true"}} {
		scope.Post(func() { state.Set(step.state) })
		if step.state != "listening" {
			waitForTitle(t, w, "access-menu|"+step.title)
		}
		cmd := exec.Command(os.Args[0], "-test.run=^"+t.Name()+"$", "-test.v", "-test.timeout=20s")
		cmd.Env = append(os.Environ(), "NSGO_TEST_MENU_WANT="+step.want)
		runAccessibilityProcess(t, cmd)
		waitForTitle(t, w, "access-menu|"+step.title)
		offered := 0
		w.onLoop(t, func() {
			for _, v := range w.views {
				if v != nil && !v.deleted && v.menuAction {
					offered++
				}
			}
		})
		// The listening view only lays out: no screen reader stops on it.
		if want := map[bool]int{true: 1}[step.want == "offered"]; offered != want {
			t.Errorf("%s: %d views have the action, want %d", step.state, offered, want)
		}
	}
}

// openPopover returns the popover GTK shows for editor, its context menu, or 0.
func openPopover(editor uintptr) uintptr {
	bindMenuValidation()
	for c := gtkWidgetGetFirstChild(editor); c != 0; c = gtkWidgetGetNextSibling(c) {
		if gTypeIsA(c, gtkPopoverGetType()) != 0 && gtkWidgetGetMapped(c) != 0 {
			return c
		}
	}
	return 0
}

// TestFieldContextMenuReachesATSPI has a mounted field take up and leave off a context menu of its own, become read-only and a line, and has another process list and run its actions: while a multi-line field listens, context.menu reports what the menu key does; otherwise GTK's menu.popup opens GTK's menu; a line offers neither (#7136).
func TestFieldContextMenuReachesATSPI(t *testing.T) {
	if want, ok := os.LookupEnv("NSGO_TEST_FIELD_MENU"); ok {
		node, _, _, clear := findAccessTestNode(t)
		defer gObjectUnref(node)
		lib, err := purego.Dlopen("libatspi.so.0", purego.RTLD_NOW|purego.RTLD_GLOBAL)
		if err != nil {
			t.Skip("needs libatspi: ", err)
		}
		var count func(uintptr, uintptr) int32
		var child func(uintptr, int32, uintptr) uintptr
		purego.RegisterLibFunc(&count, lib, "atspi_accessible_get_child_count")
		purego.RegisterLibFunc(&child, lib, "atspi_accessible_get_child_at_index")
		actions := loadATSPIActions(t)
		// The labelled view holds the editor, which has actions of its own. The nodes on the way live as long as this process.
		var editor func(uintptr) (uintptr, []string)
		editor = func(n uintptr) (uintptr, []string) {
			clear(n)
			if names := actions.names(n); slices.Contains(names, "activate") || slices.Contains(names, "selection.select-all") || slices.Contains(names, "misc.insert-emoji") {
				return n, names
			}
			for i := range count(n, 0) {
				if c := child(n, i, 0); c != 0 {
					if e, names := editor(c); e != 0 {
						return e, names
					}
				}
			}
			return 0, nil
		}
		for deadline := time.Now().Add(5 * time.Second); ; time.Sleep(20 * time.Millisecond) {
			e, names := editor(node)
			menus := slices.DeleteFunc(slices.Clone(names), func(s string) bool { return s != "menu.popup" && s != "context.menu" })
			if e != 0 && strings.Join(menus, " ") == want {
				if want != "" {
					actions.run(t, e, slices.Index(names, want))
				}
				return
			}
			if time.Now().After(deadline) {
				t.Fatalf("the field offers %q, want the menu %q", names, want)
			}
		}
	}
	if os.Getenv("NSGO_TEST_ACCESS_PROCESS") != t.Name() {
		bus, err := exec.LookPath("dbus-run-session")
		if err != nil {
			t.Skip("needs dbus-run-session")
		}
		cmd := exec.Command(bus, "--", os.Args[0], "-test.run=^"+t.Name()+"$", "-test.v", "-test.timeout=120s")
		cmd.Env = append(os.Environ(), "NSGO_TEST_ACCESS_PROCESS="+t.Name(), "GTK_A11Y=atspi")
		runAccessibilityProcess(t, cmd)
		return
	}
	var mu sync.Mutex
	var heard []string
	var ref core.Ref
	take := func(n int) []string {
		for deadline := time.Now().Add(3 * time.Second); time.Now().Before(deadline); time.Sleep(10 * time.Millisecond) {
			mu.Lock()
			done := len(heard) >= n
			mu.Unlock()
			if done {
				break
			}
		}
		time.Sleep(80 * time.Millisecond) // what comes too much comes soon
		mu.Lock()
		defer mu.Unlock()
		got := heard
		heard = nil
		return got
	}
	menu := func(e core.ContextMenuEvent) {
		mu.Lock()
		defer mu.Unlock()
		heard = append(heard, fmt.Sprintf("page %v anchor %v key %v edits %b", e.PagePosition, e.Anchor, e.Keyboard, ref.EditActions()))
	}
	type field struct{ listens, readonly, masked, line, around bool }
	var state *core.Signal[field]
	var scope *core.Scope
	w := startTestWindow(t, func(cx *core.Scope) core.Node {
		scope = cx
		state = core.NewSignal(cx, field{})
		cx.SetTitle("field-menu mounted")
		return core.Dynamic(func(cx *core.Scope) core.Node {
			f := state.Get()
			in := core.Input{Ref: &ref, TestID: "field", Label: accessTestLabel, DefaultValue: "one two\nthree", Multiline: !f.line, Readonly: f.readonly, Masked: f.masked,
				Style: core.Style{Width: core.Pt(200), Height: core.Pt(80), FontSize: 14}}
			if f.listens {
				in.OnContextMenu = menu
			}
			if f.around {
				return core.Func(func(cx *core.Scope) core.Node {
					core.ProvideInputContextMenu(cx, menu)
					return in
				})
			}
			return in
		})
	}, Options{Title: "field-menu", Width: 260, Height: 200})
	waitForTitle(t, w, "field-menu mounted")
	var made uintptr
	for _, step := range []struct {
		name string
		field
		want string
		// same says the field keeps the editor of the step before.
		same bool
	}{
		{name: "plain", want: "menu.popup"},
		{name: "listening", listens: true, want: "context.menu", same: true},
		{name: "no longer", want: "menu.popup", same: true},
		{name: "listening again", listens: true, want: "context.menu", same: true},
		{name: "read-only", listens: true, readonly: true, want: "context.menu", same: true},
		{name: "masked", listens: true, masked: true, want: "context.menu"},
		{name: "a line", listens: true, line: true},
		{name: "a masked line", listens: true, line: true, masked: true},
		{name: "lines again", listens: true, want: "context.menu"},
		{name: "a plain line", line: true},
		{name: "plain lines", want: "menu.popup"},
		{name: "in a view that listens", around: true, want: "context.menu"},
	} {
		scope.Post(func() { state.Set(step.field) })
		var v *view
		var editor uintptr
		waitFrameCondition(t, step.name, func() (ok bool) {
			w.onLoop(t, func() {
				for _, c := range w.views {
					if c != nil && !c.deleted && c.entry != 0 && c.viewProps().TestID == "field" && gtkWidgetGetMapped(c.entry) != 0 {
						v, editor = c, editorWidget(c)
						in := c.inputConfig()
						ok = (c.textView == 0) == step.line && c.events.Has(driver.EventContextMenu) == (step.listens || step.around) && in.Readonly == step.readonly && in.Masked == step.masked
					}
				}
			})
			return ok
		})
		if step.same && editor != made {
			t.Errorf("%s: the field made its editor anew", step.name)
		}
		made = editor
		// What the menu key reports with a selection, for the action to report too; the field loses the focus in between.
		var key []string
		w.onLoop(t, func() {
			w.focusEntry(v)
			w.selectRange(v, driver.TextRange{Start: 4, End: 7})
		})
		// GTK lays a new editor's text out when idle.
		var bounds driver.Bounds
		waitFrameCondition(t, step.name+": the text's layout", func() bool {
			last := bounds
			time.Sleep(50 * time.Millisecond)
			w.onLoop(t, func() { bounds = w.inputSelectionBounds(v) })
			return bounds == last && bounds.Size.Height > 0
		})
		w.onLoop(t, func() {
			if step.want == "context.menu" && !w.contextMenuKey(gdkMenuKey, 0, false) {
				t.Errorf("%s: the menu key went to GTK", step.name)
			}
		})
		if step.want == "context.menu" {
			key = take(1)
			w.onLoop(t, func() { w.focusEntry(nil) })
		}
		cmd := exec.Command(os.Args[0], "-test.run=^"+t.Name()+"$", "-test.v", "-test.timeout=20s")
		cmd.Env = append(os.Environ(), "NSGO_TEST_FIELD_MENU="+step.want)
		runAccessibilityProcess(t, cmd)
		got := take(len(key))
		var popover uintptr
		if step.want == "menu.popup" {
			waitFrameCondition(t, step.name+": GTK's menu", func() bool {
				w.onLoop(t, func() { popover = openPopover(editor) })
				return popover != 0
			})
			w.onLoop(t, func() { gtkPopoverPopdown(popover) })
		} else {
			w.onLoop(t, func() { popover = openPopover(editor) })
			if popover != 0 {
				t.Errorf("%s: GTK's menu opened", step.name)
			}
		}
		if len(got) != len(key) || len(key) > 0 && got[0] != key[0] || step.want == "context.menu" && len(key) != 1 {
			t.Errorf("%s: the action reported %q, the menu key %q", step.name, got, key)
		}
		t.Logf("%s: %q", step.name, got)
	}
}

// TestDisabledFieldRefusesItsMenuAction runs the menu action of a field that is disabled, or in a disabled view, past what GTK refuses of an insensitive widget: neither the menu nor the focus may come (#7136).
func TestDisabledFieldRefusesItsMenuAction(t *testing.T) {
	off := func() bool { return true }
	var mu sync.Mutex
	heard := map[string]int{}
	w := startTestWindow(t, func(cx *core.Scope) core.Node {
		cx.SetTitle("disabled-field-menu mounted")
		field := func(id string, disabled func() bool) core.Node {
			return core.Input{TestID: id, DefaultValue: "text", Multiline: true, Disabled: disabled, Style: core.Style{Width: core.Pt(200), Height: core.Pt(40)},
				OnContextMenu: func(core.ContextMenuEvent) { mu.Lock(); heard[id]++; mu.Unlock() }}
		}
		return core.View{Children: []core.Node{
			field("disabled", off), core.View{Disabled: off, Children: []core.Node{field("in a disabled view", nil)}}, field("enabled", nil),
		}}
	}, Options{Title: "disabled-field-menu", Width: 260, Height: 200})
	waitForTitle(t, w, "disabled-field-menu mounted")
	for _, id := range []string{"disabled", "in a disabled view", "enabled"} { // the last also waits for what the others report
		waitFrameCondition(t, id, func() (ok bool) {
			w.onLoop(t, func() {
				for _, v := range w.views {
					if v == nil || v.deleted || v.textView == 0 || v.viewProps().TestID != id || gtkWidgetGetMapped(v.textView) == 0 {
						continue
					}
					ok = true
					gtkWidgetActivateAction(v.textView, cstr("context.menu"), 0)
					if id != "enabled" && gtkWindowGetFocus(w.win) == v.textView {
						t.Errorf("the field %s took the focus", id)
					}
				}
			})
			return ok
		})
	}
	waitFrameCondition(t, "the enabled field's menu", func() bool { mu.Lock(); defer mu.Unlock(); return heard["enabled"] > 0 })
	mu.Lock()
	defer mu.Unlock()
	if len(heard) != 1 || heard["enabled"] != 1 {
		t.Errorf("the fields' menus opened %v, want the enabled one's once", heard)
	}
}
