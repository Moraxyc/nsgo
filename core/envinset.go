package core

// EnvInset is a value of the environment a padding or margin adds to its
// length, as CSS's env() in NSH's styles: the safe area's inset on the
// edge, or the software keyboard's height. The node follows it as it
// changes, the keyboard's moves animating with the keyboard natively.
type EnvInset uint8

const (
	EnvNone EnvInset = iota
	// EnvSafeArea is the inset on the edge of the root view the node renders in (Insets): the surface's safe area, a dialog's, a page's below its header, or a tab section's above a drawn tab bar, with the bottom edge reduced by any software keyboard covering it.
	EnvSafeArea
	// EnvKeyboard is the software keyboard's height over the surface, 0
	// while it is hidden or on a hardware keyboard. As a view's bottom
	// padding or margin it keeps the content above the keyboard.
	EnvKeyboard
)

// EnvEdges are the environment's terms on each edge of a padding or a
// margin. Right to left, a term follows its edge's swap and takes the
// inset of the edge it lands on.
type EnvEdges struct{ Top, Right, Bottom, Left EnvInset }

// EnvAll returns e on every edge.
func EnvAll(e EnvInset) EnvEdges { return EnvEdges{e, e, e, e} }

func (e EnvEdges) has(v EnvInset) bool {
	return e.Top == v || e.Right == v || e.Bottom == v || e.Left == v
}

// envValues are what a node's terms come to.
type envValues struct {
	insets   Edges
	keyboard Points // -1 before the first read
	floor    Points
}

// envUses reports which of the environment's values s and its state
// styles add to a padding or margin.
func (s *Style) envUses() (safe, safeBottom, keyboard bool) {
	check := func(s *Style) {
		if s != nil {
			safe = safe || s.PaddingEnv.has(EnvSafeArea) || s.MarginEnv.has(EnvSafeArea)
			safeBottom = safeBottom || s.PaddingEnv.Bottom == EnvSafeArea || s.MarginEnv.Bottom == EnvSafeArea
			keyboard = keyboard || s.PaddingEnv.has(EnvKeyboard) || s.MarginEnv.has(EnvKeyboard)
		}
	}
	states := func(h, f, fv, a, sel, c, i, d *Style) {
		for _, st := range [...]*Style{h, f, fv, a, sel, c, i, d} {
			check(st)
		}
	}
	check(s)
	states(s.Hover, s.Focus, s.FocusVisible, s.Active, s.Selected, s.Checked, s.Indeterminate, s.Disabled)
	if g := s.GroupStyle; g != nil {
		states(g.Hover, g.Focus, g.FocusVisible, g.Active, g.Selected, g.Checked, g.Indeterminate, g.Disabled)
	}
	return
}

// readEnv reads, tracked, the values n's styles add, and animates a move
// of the keyboard with it.
func (t *Tree) readEnv(cx *Scope, n *node, styles ...*Style) {
	var safe, safeBottom, keyboard bool
	for _, s := range styles {
		if s != nil {
			sa, sb, kb := s.envUses()
			safe, safeBottom, keyboard = safe || sa, safeBottom || sb, keyboard || kb
		}
	}
	if !safe && !keyboard {
		if n.nodeExtra != &zeroExtra {
			n.nodeExtra.env = nil
		}
		return
	}
	if n.env == nil {
		n.ownExtra().env = &envValues{keyboard: -1}
	}
	prevBottom := n.env.insets.Bottom
	if safe {
		n.env.insets = Insets(cx)
	}
	if keyboard || safeBottom {
		var k Points
		if keyboard {
			k = cx.Env().KeyboardHeight()
		} else {
			k = Untracked(cx, cx.Env().KeyboardHeight)
		}
		floor := Untracked(cx, cx.Env().KeyboardFloor)
		if was := n.env.keyboard; was >= 0 && was != k && (keyboard || n.env.insets.Bottom != prevBottom) && max(k, floor) != max(was, n.env.floor) {
			d := Untracked(cx, cx.Env().KeyboardDuration)
			t.animateLayout(n, LayoutAnimation{Update: &LayoutTransition{Curve: LayoutKeyboard, Duration: d}})
		}
		n.env.keyboard = k
		n.env.floor = floor
	}
}

// applyEnvStyle adds what n's env() terms come to to s's padding and margin. A
// padding with a term is not negative.
func (n *node) applyEnvStyle(s *Style) {
	if n.env == nil || s.PaddingEnv == (EnvEdges{}) && s.MarginEnv == (EnvEdges{}) {
		return
	}
	in := n.env.insets
	value := func(e EnvInset, own Points) Points {
		switch e {
		case EnvSafeArea:
			return own
		case EnvKeyboard:
			return max(n.env.keyboard, 0)
		}
		return 0
	}
	// Right to left, layout swaps left and right (layoutStyle), so a term
	// on the left takes the right edge's inset, unless the side is
	// physical.
	sides := func(keep Sides) (left, right Points) {
		left, right = in.Left, in.Right
		if n.rtl {
			if keep&SideLeft == 0 {
				left = in.Right
			}
			if keep&SideRight == 0 {
				right = in.Left
			}
		}
		return left, right
	}
	marginLeft, marginRight := sides(s.PhysicalEdges.Margin)
	padLeft, padRight := sides(s.PhysicalEdges.Padding)
	if n.scroll != nil && n.scroll.config.Horizontal {
		padLeft, padRight = in.Left, in.Right
	}
	pad := func(p *Points, e EnvInset, own Points) {
		if e != EnvNone {
			*p = max(*p+value(e, own), 0)
		}
	}
	pad(&s.Padding.Top, s.PaddingEnv.Top, in.Top)
	pad(&s.Padding.Right, s.PaddingEnv.Right, padRight)
	pad(&s.Padding.Bottom, s.PaddingEnv.Bottom, in.Bottom)
	pad(&s.Padding.Left, s.PaddingEnv.Left, padLeft)
	s.Margin.Top += value(s.MarginEnv.Top, in.Top)
	s.Margin.Right += value(s.MarginEnv.Right, marginRight)
	s.Margin.Bottom += value(s.MarginEnv.Bottom, in.Bottom)
	s.Margin.Left += value(s.MarginEnv.Left, marginLeft)
}
