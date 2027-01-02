package viewtree

import (
	"testing"

	"github.com/nsgo-dev/nsgo/internal/driver"
)

func TestOffersContextMenu(t *testing.T) {
	children := map[string][]string{
		"root": {"card", "list", "plain", "field", "around", "other"}, "card": {"title"}, "list": {"row", "bare"}, "row": {"content"},
		"plain": {"menu"}, "menu": {"label"}, "field": {"option", "dull"}, "option": {"part"}, "around": {"menu2"}, "menu2": {"leaf"},
	}
	parents := map[string]string{}
	for p, kids := range children {
		for _, k := range kids {
			parents[k] = p
		}
	}
	roles := map[string]driver.Role{"list": driver.RoleListbox, "row": driver.RoleOption, "bare": driver.RoleOption}
	// Views of no role: field's active descendant holds the menu, around's is in one, and other's is not in it.
	active := map[string]string{"field": "option", "around": "leaf", "other": "option"}
	listening := map[string]bool{"card": true, "content": true, "menu": true, "part": true, "menu2": true}
	offers := func(v string) bool {
		return OffersContextMenu(v, func(v string) string { return parents[v] }, func(v string) []string { return children[v] },
			func(v string) driver.Role { return roles[v] }, func(v string) string { return active[v] }, func(v string) bool { return listening[v] })
	}
	for v, want := range map[string]bool{
		"card": true, "title": true, "content": true, "row": true, "list": true, "bare": false, "plain": false, "root": false, "label": true, "": false,
		"field": true, "option": false, "around": true, "other": false,
	} {
		if got := offers(v); got != want {
			t.Errorf("%q offers a menu: %v, want %v", v, got, want)
		}
	}
	active["field"] = "dull"
	if offers("field") {
		t.Error("a view offers a menu its active descendant does not hold")
	}
}
