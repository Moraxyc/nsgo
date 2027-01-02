package viewtree

import "slices"

// Covered calls visit with each view modal m covers whose parent it does not: those before m, or before a view around it, in the same parent. They and all in them are what is neither in m nor around it nor Above it.
func Covered[V comparable](m V, parent func(V) V, children func(V) []V, visit func(V)) {
	var none V
	for n := m; n != none; {
		up := parent(n)
		if up == none {
			return
		}
		siblings := children(up)
		for _, c := range siblings[:max(slices.Index(siblings, n), 0)] {
			visit(c)
		}
		n = up
	}
}

// Topped reports whether a view shown holds shows Above modal m.
func Topped[V comparable](m V, parent func(V) V, children func(V) []V, shown func(V) bool) bool {
	var none V
	for n := m; n != none; {
		up := parent(n)
		if up == none {
			return false
		}
		siblings := children(up)
		if i := slices.Index(siblings, n); i >= 0 && slices.ContainsFunc(siblings[i+1:], shown) {
			return true
		}
		n = up
	}
	return false
}
