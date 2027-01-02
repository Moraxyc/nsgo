package harmony_test

import (
	"path/filepath"
	"strings"
	"testing"
)

// TestHostShowsPopupMenus checks the ArkTS host's wiring for ItemPopupMenu, which only the SDK's Previewer or a device runs: the page mounts PopupMenuView, answers the names surface.event reads, and the menu's builder is the component's own, as a global one has no this once a submenu builds from it, and the tap on the item then throws.
func TestHostShowsPopupMenus(t *testing.T) {
	pages := filepath.Join("templates", "entry", "src", "main", "ets", "pages")
	index := read(t, filepath.Join(pages, "Index.ets"))
	for _, want := range []string{
		"PopupMenuView({",
		"json: this.popupMenu,",
		"this.send('menu', id, 0, 0, '')",
		"this.send('menuclosed', id, 0, 0, '')",
	} {
		if !strings.Contains(index, want) {
			t.Errorf("Index.ets no longer has %q", want)
		}
	}
	menu := read(t, filepath.Join(pages, "PopupMenu.ets"))
	for _, want := range []string{
		"builder: () => { this.items(e.s ?? []) }",
		".bindMenu(this.shown, this.items(this.spec.s), {",
		"onDisappear: () => { this.gone(); }",
	} {
		if !strings.Contains(menu, want) {
			t.Errorf("PopupMenu.ets no longer has %q", want)
		}
	}
	if strings.Contains(menu, "@Builder\nfunction") {
		t.Error("PopupMenu.ets has a global @Builder: a submenu built from one has no this")
	}
}
