package shaderir

import "slices"

// Decided reports the value of a bool expression whose constants alone settle it, and whether evaluating it still calls something, whose effects must stay.
func (e *Expr) Decided() (value, ok, calls bool) {
	switch e.Type {
	case NumberExpr:
		return e.Const.Bool(), e.Const.Kind() == ConstBool, false
	case Unary:
		if e.Op == NotOp {
			value, ok, calls = e.Exprs[0].Decided()
			return ok && !value, ok, calls
		}
	case Binary:
		switch e.Op {
		case AndAnd, OrOr:
			// The value of either side that settles the whole.
			settles := e.Op == OrOr
			l, lok, lcalls := e.Exprs[0].Decided()
			if lok && l == settles {
				return settles, true, lcalls
			}
			r, rok, rcalls := e.Exprs[1].Decided()
			if rok && (lok || r == settles) {
				return r, true, lcalls || rcalls
			}
		case EqualOp, NotEqualOp:
			// A switch on a constant compares it with every case.
			l, r := &e.Exprs[0], &e.Exprs[1]
			if l.Type == NumberExpr && r.Type == NumberExpr && l.Const.Kind() == ConstInt && r.Const.Kind() == ConstInt {
				return (l.Const == r.Const) == (e.Op == EqualOp), true, false
			}
		}
	}
	return false, false, e.hasCall()
}

func (e *Expr) hasCall() bool {
	return e.Type == Call || slices.ContainsFunc(e.Exprs, func(e Expr) bool { return e.hasCall() })
}

// WithoutDeadCode returns p without the code its constants rule out: the untaken side of an if with a constant condition, a constant side of && and ||, what follows a taken side that leaves the block, and the functions no entry point reaches then. Drivers would compile all of it, with every call inlined, before they drop it. It returns p itself when there is none, and never changes p, which pipelines share; a binding only dropped code names stays in Bindings.
func (p *Program) WithoutDeadCode() *Program {
	q := *p
	entries := [...]**Block{&q.VertexFunc.Block, &q.FragmentFunc.Block, &q.ComputeFunc.Block}
	changed := false
	for _, b := range entries {
		live := liveBlock(*b)
		changed = changed || live != *b
		*b = live
	}
	copied := false
	for i := range p.Funcs {
		live := liveBlock(p.Funcs[i].Block)
		if live == p.Funcs[i].Block {
			continue
		}
		if !copied {
			q.Funcs = slices.Clone(p.Funcs)
			copied, changed = true, true
		}
		q.Funcs[i].Block = live
	}

	// Without an entry point the functions are all there is.
	if len(p.Funcs) > 0 && (p.VertexFunc.Block != nil || p.FragmentFunc.Block != nil || p.ComputeFunc.Block != nil) {
		reached := map[int]bool{}
		for _, b := range entries {
			for _, f := range q.ReachableFuncsFromBlock(*b) {
				reached[f.Index] = true
			}
		}
		if len(reached) < len(q.Funcs) {
			funcs := make([]Func, 0, len(reached))
			for _, f := range q.Funcs {
				if reached[f.Index] {
					funcs = append(funcs, f)
				}
			}
			q.Funcs = funcs
			changed = true
		}
	}
	if !changed {
		return p
	}
	return &q
}

// liveBlock returns b without its dead code, which is b itself when it has none.
func liveBlock(b *Block) *Block {
	if b == nil {
		return nil
	}
	var stmts []Stmt // nil while nothing differs from b.Stmts
	for i := range b.Stmts {
		s, changed := liveStmt(b.Stmts[i])
		if changed && stmts == nil {
			stmts = make([]Stmt, i, len(b.Stmts))
			copy(stmts, b.Stmts[:i])
		}
		if stmts == nil {
			continue
		}
		if s.Type == BlockStmt && changed && (len(s.Blocks) == 0 || len(s.Blocks[0].LocalVars) == 0) {
			// Without variables of its own a taken side needs no block.
			for _, taken := range s.Blocks {
				stmts = append(stmts, taken.Stmts...)
			}
		} else {
			stmts = append(stmts, s)
		}
		if n := len(stmts); n > 0 && stmts[n-1].leaves() {
			break
		}
	}
	if stmts == nil {
		return b
	}
	live := *b
	live.Stmts = stmts
	return &live
}

// liveStmt returns s without its dead code and whether that changed it: a BlockStmt with no block when nothing of it is left.
func liveStmt(s Stmt) (Stmt, bool) {
	changed := false
	for i := range s.Exprs {
		if e, ok := liveExpr(s.Exprs[i]); ok {
			if !changed {
				s.Exprs = slices.Clone(s.Exprs)
				changed = true
			}
			s.Exprs[i] = e
		}
	}
	if s.Type == If {
		if value, ok, calls := s.Exprs[0].Decided(); ok {
			taken, dead := 0, 1
			if !value {
				taken, dead = 1, 0
			}
			if !calls {
				if taken >= len(s.Blocks) {
					return Stmt{Type: BlockStmt}, true
				}
				return Stmt{Type: BlockStmt, Blocks: []*Block{liveBlock(s.Blocks[taken])}}, true
			}
			if dead < len(s.Blocks) && len(s.Blocks[dead].Stmts) > 0 {
				s.Blocks = slices.Clone(s.Blocks)
				s.Blocks[dead] = &Block{}
				changed = true
			}
		}
	}
	cloned := false
	for i, b := range s.Blocks {
		live := liveBlock(b)
		if live == b {
			continue
		}
		if s.IsForeverLoop() && !live.ends(true) && b.ends(true) {
			// WGSL takes no loop that nothing ends, so one that only dead code ended keeps an end.
			live.Stmts = append([]Stmt{{Type: If, Exprs: []Expr{{Type: NumberExpr, Const: MakeBool(false)}}, Blocks: []*Block{{Stmts: []Stmt{{Type: Break}}}}}}, live.Stmts...)
		}
		if !cloned {
			s.Blocks = slices.Clone(s.Blocks)
			cloned = true
		}
		s.Blocks[i] = live
	}
	return s, changed || cloned
}

// liveExpr returns e without the constant sides of && and ||, and whether that changed it.
func liveExpr(e Expr) (Expr, bool) {
	if e.Type == Binary && (e.Op == AndAnd || e.Op == OrOr) {
		if value, ok, calls := e.Decided(); ok && !calls {
			return Expr{Type: NumberExpr, Const: MakeBool(value)}, true
		}
		for i := range e.Exprs {
			// A constant side that does not settle the whole leaves it to the other.
			if value, ok, calls := e.Exprs[i].Decided(); ok && !calls && value == (e.Op == AndAnd) {
				other, _ := liveExpr(e.Exprs[1-i])
				return other, true
			}
		}
	}
	changed := false
	for i := range e.Exprs {
		if x, ok := liveExpr(e.Exprs[i]); ok {
			if !changed {
				e.Exprs = slices.Clone(e.Exprs)
				changed = true
			}
			e.Exprs[i] = x
		}
	}
	return e, changed
}

// leaves reports whether nothing after s in its block can run.
func (s *Stmt) leaves() bool {
	switch s.Type {
	case Return, Break, Continue:
		return true
	case BlockStmt:
		n := len(s.Blocks)
		return n > 0 && len(s.Blocks[0].Stmts) > 0 && s.Blocks[0].Stmts[len(s.Blocks[0].Stmts)-1].leaves()
	}
	return false
}

// ends reports whether b, a part of a loop's body, leaves the loop: with a return anywhere or, where own is set, with a break, which in a loop inside b ends only that one.
func (b *Block) ends(own bool) bool {
	for i := range b.Stmts {
		s := &b.Stmts[i]
		if s.Type == Return || own && s.Type == Break {
			return true
		}
		for _, sub := range s.Blocks {
			if sub.ends(own && s.Type != For) {
				return true
			}
		}
	}
	return false
}
