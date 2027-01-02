package viewtree

import "github.com/nsgo-dev/nsgo/internal/driver"

// TabOrder reorders views (given in tree order) into keyboard Tab order,
// splicing each overlay with a non-zero TabAfter (and its descendants) right
// after the view its TabAfter names, before that view's following siblings.
//
// Overlays sharing the same TabAfter keep their relative tree order, nested
// overlays triggered from inside another overlay follow their trigger inside
// the outer overlay, and overlays whose TabAfter target is absent or would
// form a cycle remain at the end in tree order.
func TabOrder[V comparable](views []V, id func(V) driver.NodeID, parent func(V) V, tabAfter func(V) driver.NodeID) []V {
	var zero V
	hasTabAfter := false
	for _, v := range views {
		if tabAfter(v) != 0 {
			hasTabAfter = true
			break
		}
	}
	if !hasTabAfter {
		return views
	}

	byID := make(map[driver.NodeID]V, len(views))
	overlaySet := map[V]bool{}
	for _, v := range views {
		if vid := id(v); vid != 0 {
			byID[vid] = v
		}
		if tabAfter(v) != 0 {
			overlaySet[v] = true
		}
	}

	owner := make(map[V]V, len(views))
	inside := make(map[V][]V, len(overlaySet))
	overlays := make([]V, 0, len(overlaySet))
	rest := make([]V, 0, len(views))
	for _, v := range views {
		var o V
		for p := v; p != zero; p = parent(p) {
			if overlaySet[p] {
				o = p
				break
			}
		}
		if o == zero {
			rest = append(rest, v)
			continue
		}
		owner[v] = o
		if _, seen := inside[o]; !seen {
			overlays = append(overlays, o)
		}
		inside[o] = append(inside[o], v)
	}

	detached := make(map[V]bool, len(overlays))
	for _, o := range overlays {
		detached[o] = true
	}
	after := make(map[driver.NodeID][]V, len(overlays))
	for _, o := range overlays {
		targetID := tabAfter(o)
		target, ok := byID[targetID]
		if ok {
			// Ensure splicing o after target does not form a cycle through other detached overlays.
			u := owner[target]
			for steps := 0; u != zero && detached[u]; steps++ {
				if u == o || steps > len(overlays) {
					ok = false
					break
				}
				nextTarget, exists := byID[tabAfter(u)]
				if !exists {
					break
				}
				u = owner[nextTarget]
			}
		}
		if ok {
			after[targetID] = append(after[targetID], o)
		} else {
			detached[o] = false
			rest = append(rest, inside[o]...)
		}
	}

	out := make([]V, 0, len(views))
	var emit func(v V)
	emit = func(v V) {
		out = append(out, v)
		for _, o := range after[id(v)] {
			for _, w := range inside[o] {
				emit(w)
			}
		}
	}
	for _, v := range rest {
		emit(v)
	}
	return out
}
