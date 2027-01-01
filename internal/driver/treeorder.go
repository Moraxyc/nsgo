package driver

// InTreeOrder returns children, a view's native children in stacking
// order, in the tree's order that ItemTreeOrder last gave as order, by
// each child's id. When order no longer names exactly those children, as
// after a change that a new order has yet to follow, it returns children.
func InTreeOrder[T any](children []T, order []NodeID, id func(T) NodeID) []T {
	if len(order) == 0 || len(order) != len(children) {
		return children
	}
	already := true
	for i, o := range order {
		if id(children[i]) != o {
			already = false
			break
		}
	}
	if already {
		return children
	}
	return inTreeOrderReordered(children, order, id)
}

func inTreeOrderReordered[T any](children []T, order []NodeID, id func(T) NodeID) []T {
	n := len(children)
	if n <= 16 {
		var used [16]bool
		out := make([]T, n)
		for oi, o := range order {
			found := false
			for ci := range children {
				if !used[ci] && id(children[ci]) == o {
					used[ci] = true
					out[oi] = children[ci]
					found = true
					break
				}
			}
			if !found {
				return children
			}
		}
		return out
	}

	minID, maxID := id(children[0]), id(children[0])
	for i := 1; i < n; i++ {
		cid := id(children[i])
		if cid < minID {
			minID = cid
		}
		if cid > maxID {
			maxID = cid
		}
	}
	span := uint64(maxID-minID) + 1
	if span <= uint64(max(256, n*4)) {
		var stackTable [256]int32
		var table []int32
		if span <= uint64(len(stackTable)) {
			table = stackTable[:span]
		} else {
			table = make([]int32, span)
		}
		for i, c := range children {
			slot := id(c) - minID
			if table[slot] != 0 {
				// Duplicate NodeID: fall back to the map path for exact semantics.
				goto mapPath
			}
			table[slot] = int32(i + 1)
		}
		out := make([]T, n)
		for oi, o := range order {
			if o < minID || o > maxID {
				return children
			}
			slot := o - minID
			idx := table[slot]
			if idx == 0 {
				return children
			}
			table[slot] = 0
			out[oi] = children[idx-1]
		}
		return out
	}

mapPath:
	at := make(map[NodeID]int, n)
	for i, c := range children {
		at[id(c)] = i
	}
	out := make([]T, 0, n)
	for _, o := range order {
		i, ok := at[o]
		if !ok {
			return children
		}
		delete(at, o)
		out = append(out, children[i])
	}
	return out
}
