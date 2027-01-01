package core

// Carry returns node to be shown elsewhere than where cx is, as a page
// pushed on a stack of nodes or content a presenter above cx shows: it is
// made where it is placed, living and going with that place, and a
// [Key]'s Use under it finds what that place provides, then what cx does.
func (cx *Scope) Carry(node Node) Node { return carried{node: node, from: cx.current()} }

type carried struct {
	node Node
	from *Scope
}

// Render implements Node.
func (c carried) Render(*Scope) Node { return c }

func (c carried) mountIn(t *Tree, cx *Scope, parent *node) {
	s := cx.Child()
	s.values = map[any]any{carriedKey{}: c.from}
	s.rt.hasCarried = true
	t.within(s, func() { t.mount(s, parent, c.node) })
}
