//go:build linux && !android

package linux

import (
	"slices"
	"testing"

	"github.com/ebitengine/purego"

	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/internal/driver"
)

// shownLabels returns the texts of the GtkLabels under widget, submenus' included. It runs on the GTK thread.
func shownLabels(widget uintptr) (texts []string) {
	var text func(uintptr) uintptr
	var labelType func() uintptr
	purego.RegisterLibFunc(&text, gtkLib, "gtk_label_get_text")
	purego.RegisterLibFunc(&labelType, gtkLib, "gtk_label_get_type")
	var walk func(uintptr)
	walk = func(p uintptr) {
		if gTypeIsA(p, labelType()) != 0 {
			texts = append(texts, goString(text(p)))
		}
		for c := gtkWidgetGetFirstChild(p); c != 0; c = gtkWidgetGetNextSibling(c) {
			walk(c)
		}
	}
	walk(widget)
	return texts
}

// TestMenusShowLabelsAndShortcuts reads what GTK draws in the menu bar and in a context menu: labels keep their underscores, which are no access keys, and items show their shortcuts, as macOS and Windows show them. The bar follows a shortcut that changes.
func TestMenusShowLabelsAndShortcuts(t *testing.T) {
	if testing.Short() {
		t.Skip("opens a window")
	}
	menu := func(shortcut string) []driver.MenuEntry {
		return []driver.MenuEntry{{Label: "my_menu", Items: []driver.MenuEntry{
			{ID: 1, Label: "my_file_name.txt", Shortcut: shortcut},
			{Role: driver.MenuCopy},
			{Label: "sub_menu", Items: []driver.MenuEntry{{ID: 2, Label: "Plain"}}},
		}}}
	}
	w := startTestWindow(t, func(*core.Scope) core.Node { return core.View{} }, Options{Title: "nsgo-menu-rows", Width: 300, Height: 200})
	waitFrameCondition(t, "the window did not map", func() (ok bool) {
		w.onLoop(t, func() { ok = gtkWidgetGetMapped(w.surface) != 0 })
		return
	})
	check := func(where string, got []string, want ...string) {
		t.Helper()
		for _, label := range want {
			if !slices.Contains(got, label) {
				t.Errorf("%s shows %q, want %q among them", where, got, label)
			}
		}
	}
	w.onLoop(t, func() {
		w.setMenu(menu("mod+b"))
		check("the menu bar", shownLabels(w.menuBar), "my_menu", "my_file_name.txt", "sub_menu", "Ctrl+B", "Ctrl+C")
		w.setMenu(menu("shift+f5"))
		got := shownLabels(w.menuBar)
		check("the changed menu bar", got, "my_file_name.txt", "Shift+F5")
		if slices.Contains(got, "Ctrl+B") {
			t.Errorf("the changed menu bar shows %q, with the old shortcut", got)
		}
		w.showPopupMenu(menu("mod+b"), driver.Point{X: 10, Y: 10}, driver.Bounds{}, 0, false)
	})
	waitFrameCondition(t, "the menu did not open", func() (ok bool) {
		w.onLoop(t, func() { ok = w.popover != 0 && gtkWidgetGetMapped(w.popover) != 0 })
		return
	})
	w.onLoop(t, func() {
		check("the context menu", shownLabels(w.popover), "my_menu", "my_file_name.txt", "sub_menu", "Ctrl+B", "Ctrl+C")
		gtkPopoverPopdown(w.popover)
	})
}

// TestMenuAccel writes shortcuts as GTK parses them.
func TestMenuAccel(t *testing.T) {
	if testing.Short() {
		t.Skip("opens a window")
	}
	startTestWindow(t, func(*core.Scope) core.Node { return core.View{} }, Options{Title: "nsgo-menu-accel", Width: 100, Height: 100})
	var parse func(*byte, *uint32, *uint32) int32
	purego.RegisterLibFunc(&parse, gtkLib, "gtk_accelerator_parse")
	for shortcut, want := range map[string]string{
		"":               "",
		"mod+b":          "<Control>b",
		"mod+shift+n":    "<Control><Shift>n",
		"ctrl+alt+enter": "<Control><Alt>Return",
		"meta+f12":       "<Super>F12",
		"mod++":          "<Control>plus",
		"mod+,":          "<Control>comma",
		"mod+?":          "<Control>question",
		"mod+é":          "<Control>eacute",
		"mod+pagedown":   "<Control>Page_Down",
	} {
		got := menuAccel(shortcut)
		if got != want {
			t.Errorf("menuAccel(%q) = %q, want %q", shortcut, got, want)
		}
		var key, mods uint32
		if got != "" && (parse(cstr(got), &key, &mods) == 0 || key == 0) {
			t.Errorf("GTK does not take %q", got)
		}
	}
}
