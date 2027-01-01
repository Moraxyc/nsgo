package viewtree

import "github.com/nsgo-dev/nsgo/internal/driver"

// OffersContextMenu reports whether v has a context menu for the keyboard or assistive technology to ask for, as core.Tree finds it: v or a view around it listens; or v's active descendant, or a view between them, listens or holds one listening; or v is a row, or a list, tree or table of rows, that holds one.
func OffersContextMenu[V comparable](v V, parent func(V) V, children func(V) []V, role func(V) driver.Role, active func(V) V, listens func(V) bool) bool {
	var none V
	if v == none {
		return false
	}
	for p := v; p != none; p = parent(p) {
		if listens(p) {
			return true
		}
	}
	if row := active(v); row != none {
		on := holdsMenu(row, children, listens)
		for p := row; p != none; p = parent(p) {
			if p == v && on {
				return true
			}
			on = on || listens(p)
		}
	}
	return (role(v).IsRow() || role(v).HoldsRows()) && holdsMenu(v, children, listens)
}

func holdsMenu[V comparable](v V, children func(V) []V, listens func(V) bool) bool {
	for _, c := range children(v) {
		if listens(c) || holdsMenu(c, children, listens) {
			return true
		}
	}
	return false
}
