package core

import (
	"slices"
	"strings"

	"github.com/nsgo-dev/nsgo/internal/logging"
)

// A node's Tailwind classes (NSH's core/classes.rs): resolved for the
// environment when they are set and again when what they depend on
// changes, then merged under the node's own style.

// classSpacing holds the child-spacing margins resolved from space-x-* and space-y-*.
type classSpacing struct {
	spaceX, spaceY Points
	spaceImportant bool
	hasSpaceX      bool
	hasSpaceY      bool
	reverseX       bool
	reverseY       bool
}

func spacingOf(p classProps) classSpacing {
	return classSpacing{
		spaceX:         p.spaceX,
		spaceY:         p.spaceY,
		spaceImportant: p.spaceImportant,
		hasSpaceX:      p.hasSpaceX,
		hasSpaceY:      p.hasSpaceY,
		reverseX:       p.reverseX,
		reverseY:       p.reverseY,
	}
}

type resolvedClassKey struct {
	list     *classList
	dark     bool
	contrast bool
	rtl      bool
	reduce   bool
	os       OS
	pointer  Pointer
	window   Size
	palette  *Palette
	theme    *Theme
	tokens   uint64
}

func resolvedClassKeyOf(l *classList, env *classEnv) resolvedClassKey {
	return resolvedClassKey{
		list:     l,
		dark:     env.dark,
		contrast: env.contrast,
		rtl:      env.rtl,
		reduce:   env.reduce,
		os:       env.os,
		pointer:  env.pointer,
		window:   env.window,
		palette:  env.palette,
		theme:    env.theme,
		tokens:   env.hostColors.id,
	}
}

// nodeClasses are a node's classes and what they resolved to.
type nodeClasses struct {
	list              *classList
	env               classEnv // what they were resolved for
	normal, important *Style   // always non-nil (shared/interned, &zeroStyle when empty)
	spacing           classSpacing
	watch             uint16
	// position is the node's place among its parent's native children, from the parent's last child walk (classKids). Only positional classes keep it current.
	position uint8
	related  bool
}

// resolveSharedClasses returns an immutable, engine-cached *nodeClasses for a
// classList that depends only on env (not positional, peer or relational).
func (t *Tree) resolveSharedClasses(l *classList, env *classEnv) *nodeClasses {
	key := resolvedClassKeyOf(l, env)
	if cached, ok := t.rt.resolvedClasses.Get(key); ok {
		t.work.StyleCacheHits++
		return cached
	}
	t.work.StyleCacheMisses++
	e := *env
	e.position = 0
	e.peer = nil
	e.has = nil
	props, sc := l.resolveIntoPooled(&e, &t.cnormal, &t.cimportant, &t.cnprops, &t.ciprops, true)
	defer sc.release()
	if g := l.groups; len(g) > 0 {
		t.cnormal.Group = g[len(g)-1]
		if t.cnormal.Group == "" {
			t.cnormal.Group = "group"
		}
	}
	imp := &zeroStyle
	if l.hasImportant {
		imp = t.internStyle(&t.cimportant)
	}
	c := &nodeClasses{
		list:      l,
		env:       e,
		normal:    t.internStyle(&t.cnormal),
		important: imp,
		spacing:   spacingOf(props),
	}
	t.rt.resolvedClasses.Put(key, c)
	return c
}

// setClassesRTL updates n's resolved classes for a subtree layout-direction
// change without mutating a shared *nodeClasses entry.
func (t *Tree) setClassesRTL(n *node, rtl bool) {
	c := n.cls
	if c == nil {
		return
	}
	if n.hasFlag(flagClassShared) {
		env := c.env
		env.rtl = rtl
		n.cls = t.resolveSharedClasses(c.list, &env)
		return
	}
	c.env.rtl = rtl
	t.resolveClasses(n)
}

// setClasses gives n the classes in class, resolved now.
func (t *Tree) setClasses(n *node, class string) {
	if !tailwindEnabled {
		return
	}
	t.queuePeerSiblings(n)
	if n.cls != nil && n.cls.list.spacing {
		t.queueClassKids(n)
	}
	if class == "" {
		// A node that follows the environment keeps following it, with
		// no classes, so classes set again do not follow it twice.
		if n.cls == nil || (!n.hasFlag(flagClassEnvBound) && !n.hasFlag(flagClassThemeBound)) {
			n.cls = nil
			n.flags &^= flagClassShared
			t.trackClassRelations(n)
			return
		}
		class = " "
	}
	env := t.classEnvUntracked(n)
	if n.cls != nil && n.cls.list.class == class && n.cls.list.parsedFor(&env) {
		return
	}
	l := t.rt.parseClasses(&env, class)
	if n.cls != nil && n.cls.list == l {
		return
	}
	t.rt.reportUnknown(l)
	t.trackContainers(n, l)
	old := n.cls
	wasRelated := old != nil && old.related
	if !l.positional && !l.peerDependent && !l.relational && !l.container && !wasRelated {
		n.cls = t.resolveSharedClasses(l, &env)
		n.flags |= flagClassShared
		if len(l.peers) > 0 {
			t.peerStyled = true
			if p := n.nativeParent(); p != nil {
				t.queuePeerParent(p)
			}
		}
		if l.spacing {
			t.queueClassKids(n)
		}
		t.trackClassRelations(n)
		if (l.env || len(l.unknown) > 0 || hasEnvSpans(n)) && !n.hasFlag(flagClassEnvBound) {
			n.flags |= flagClassEnvBound
			t.followEnv(n)
		} else if (l.stepTokens || hasStepSpans(n)) && !n.hasFlag(flagClassEnvBound) && !n.hasFlag(flagClassThemeBound) {
			n.flags |= flagClassThemeBound
			t.followTheme(n)
		}
		return
	}
	c := &nodeClasses{list: l, env: env, normal: &zeroStyle, important: &zeroStyle}
	if old != nil {
		c.position = old.position
	}
	n.cls = c
	n.flags &^= flagClassShared
	if l.spacing {
		t.queueClassKids(n)
	}
	inFlow := n.inFlow()
	deferPositional := false
	if l.positional && (old == nil || !old.list.positional) {
		// The node's place is not known yet: its parent's walk resolves it again before the tree resolves, so mounting N positional children never searches N siblings each.
		if p := n.nativeParent(); p != nil {
			t.queueClassKids(p)
			if inFlow && !n.created && !l.spacing {
				deferPositional = true
			}
		}
	}
	deferPeer := false
	if len(l.peers) > 0 || l.peerDependent {
		t.peerStyled = true
		if p := n.nativeParent(); p != nil {
			t.queuePeerParent(p)
			if inFlow && !t.refreshingPeers && l.peerDependent && !n.created && !l.spacing {
				deferPeer = true
			}
		}
	}
	t.trackClassRelations(n)
	if (!deferPositional && !deferPeer) || c.related {
		t.resolveClasses(n)
	}
	// A replacement theme may define a previously unknown color or step token.
	if (l.env || len(l.unknown) > 0 || hasEnvSpans(n)) && !n.hasFlag(flagClassEnvBound) {
		n.flags |= flagClassEnvBound
		t.followEnv(n)
	} else if (l.stepTokens || hasStepSpans(n)) && !n.hasFlag(flagClassEnvBound) && !n.hasFlag(flagClassThemeBound) {
		n.flags |= flagClassThemeBound
		t.followTheme(n)
	}
}

// bindClasses gives n class and fn's classes after them, again when what
// fn reads changes.
func (t *Tree) bindClasses(cx *Scope, n *node, class string, fn func() string) {
	if fn == nil {
		t.setClasses(n, class)
		return
	}
	first := true
	var (
		has0, has1    bool
		dyn0, joined0 string
		dyn1, joined1 string
	)
	cx.renderEffect(func() {
		dyn := fn()
		var combined string
		switch {
		case class == "":
			combined = dyn
		case dyn == "":
			combined = class
		case has0 && dyn == dyn0:
			combined = joined0
		case has1 && dyn == dyn1:
			combined = joined1
		default:
			combined = class + " " + dyn
			if !has0 {
				dyn0, joined0, has0 = dyn, combined, true
			} else if !has1 {
				dyn1, joined1, has1 = dyn, combined, true
			} else {
				dyn0, joined0 = dyn1, joined1
				dyn1, joined1 = dyn, combined
			}
		}
		t.setClasses(n, combined)
		if first {
			first = false
			return
		}
		if t.restyle(n) {
			t.markLayout(n)
		}
		t.restyleGroup(n)
	})
}

// joinClasses returns a's classes then b's.
func joinClasses(a, b string) string {
	if a == "" {
		return b
	}
	if b == "" {
		return a
	}
	return a + " " + b
}

// followSpanClasses has text n follow the environment for its spans'
// classes, when they depend on it.
func (t *Tree) followSpanClasses(n *node) {
	if !tailwindEnabled {
		return
	}
	envSpans := hasEnvSpans(n)
	stepSpans := !envSpans && hasStepSpans(n)
	if !envSpans && !stepSpans {
		return
	}
	if n.cls == nil {
		env := t.classEnvUntracked(n)
		n.cls = t.resolveSharedClasses(t.rt.parseClasses(&env, " "), &env)
		n.flags |= flagClassShared
	}
	if envSpans && !n.hasFlag(flagClassEnvBound) {
		n.flags |= flagClassEnvBound
		t.followEnv(n)
	} else if stepSpans && !n.hasFlag(flagClassEnvBound) && !n.hasFlag(flagClassThemeBound) {
		n.flags |= flagClassThemeBound
		t.followTheme(n)
	}
}

type (
	themeClassKey struct{}
	envClassKey   struct{}
)

// classScopeBinding shares one owner-scoped renderEffect across all classed
// nodes under the same owner, avoiding per-node computations and signal
// subscriptions for Tailwind theme/env invalidation.
type classScopeBinding struct {
	nodes []any
}

// followTheme resolves n's classes again only when its subtree theme or host
// tokens change, so named radius/text steps follow SetTheme and SetTokens
// without subscribing to window resizes or appearance switches.
func (t *Tree) followTheme(n *node) {
	if !tailwindEnabled {
		return
	}
	o := n.owner
	if o.values != nil {
		if b, ok := o.values[themeClassKey{}].(*classScopeBinding); ok {
			b.nodes = append(b.nodes, n)
			return
		}
	} else {
		o.values = map[any]any{}
	}
	b := &classScopeBinding{nodes: []any{n}}
	o.values[themeClassKey{}] = b
	first := true
	t.within(o, func() {
		o.renderEffect(func() {
			_ = o.Theme()
			_ = o.Env().tokens.Get()
			if first {
				first = false
				return
			}
			env := t.classEnvUntracked(n)
			live := b.nodes[:0]
			for _, raw := range b.nodes {
				nd := raw.(*node)
				if nd.hasFlag(flagClassEnvBound) {
					continue
				}
				if t.reapplyEnvClasses(nd, env) {
					live = append(live, raw)
				}
			}
			clear(b.nodes[len(live):])
			b.nodes = live
		})
	})
}

// followEnv resolves n's classes again whenever the environment they
// were resolved for changes: the appearance, the window, the direction,
// the motion setting or the theme. The effect is the node's owner's, not
// that of a binding that set the classes, so it lasts as long as n.
func (t *Tree) followEnv(n *node) {
	if !tailwindEnabled {
		return
	}
	o := n.owner
	if o.values != nil {
		if b, ok := o.values[envClassKey{}].(*classScopeBinding); ok {
			b.nodes = append(b.nodes, n)
			return
		}
	} else {
		o.values = map[any]any{}
	}
	b := &classScopeBinding{nodes: []any{n}}
	o.values[envClassKey{}] = b
	first := true
	t.within(o, func() {
		o.renderEffect(func() {
			env := t.classEnv(n)
			if first {
				first = false
				return
			}
			live := b.nodes[:0]
			for _, raw := range b.nodes {
				nd := raw.(*node)
				if t.reapplyEnvClasses(nd, env) {
					live = append(live, raw)
				}
			}
			clear(b.nodes[len(live):])
			b.nodes = live
		})
	})
}

func (t *Tree) reapplyEnvClasses(n *node, env classEnv) bool {
	if n.deleted {
		return false
	}
	c := n.cls
	if c == nil {
		return true
	}
	if n.created {
		env.rtl = n.rtl
	}
	if n.hasFlag(flagClassShared) {
		l := c.list
		reparsed := false
		if !l.parsedFor(&env) {
			l = t.rt.parseClasses(&env, l.class)
			t.rt.reportUnknown(l)
			reparsed = true
		}
		n.cls = t.resolveSharedClasses(l, &env)
		if reparsed {
			t.trackClassRelations(n)
		}
		if l.spacing {
			t.queueClassKids(n)
		}
	} else {
		c.env = env
		if !c.list.parsedFor(&env) {
			c.list = t.rt.parseClasses(&env, c.list.class)
			t.rt.reportUnknown(c.list)
			t.trackClassRelations(n)
		}
		t.resolveClasses(n)
	}
	t.resolveSpanClasses(n)
	if t.restyle(n) {
		t.markLayout(n)
	}
	t.restyleGroup(n)
	return true
}

// classEnvUntracked reads classEnv without tracking signals or allocating a closure.
func (t *Tree) classEnvUntracked(n *node) classEnv {
	prev := t.rt.observer
	t.rt.observer = nil
	env := t.classEnv(n)
	t.rt.observer = prev
	return env
}

// classEnv reads the environment n's classes resolve for, tracked.
func (t *Tree) classEnv(n *node) classEnv {
	if !tailwindEnabled {
		return classEnv{}
	}
	o := n.owner
	e := o.Env()
	return classEnv{dark: o.Dark(), window: e.Window(), rtl: e.RTL(), reduce: e.ReduceMotion(), contrast: e.IncreaseContrast(), os: e.OS(),
		pointer: e.Pointer(), palette: o.palettePtr(), tw: o.Theme().tailwind(), theme: o.Theme(), hostColors: e.tokens.Get()}
}

// resolveClasses resolves n's classes for their environment and n's place among its siblings, as its parent's last child walk found it.
func (t *Tree) resolveClasses(n *node) {
	t.resolveClassesAt(n, n.cls.position)
}

// resolveClassesAt resolves n's classes at position, found by a walk of its parent's children.
func (t *Tree) resolveClassesAt(n *node, position uint8) {
	if !tailwindEnabled {
		return
	}
	c := n.ownClasses()
	if c.list != nil && (len(c.list.plain) > 0 || len(c.list.rules) > 0) {
		t.work.StyleCacheMisses++
	}
	c.position = position
	prevSpacing := c.spacing
	env := c.env
	if c.list.peerDependent {
		env.peer = func(p classPeer) bool { return t.matchesPeer(n, p) }
	}
	if c.list.container {
		env.container = func(name string) (Points, bool) { return t.containerWidth(n, name) }
	}
	if c.related {
		t.resolveRelationClasses(n)
		if c.spacing != prevSpacing {
			t.queueClassKids(n)
		}
		return
	}
	if len(c.list.rules) > 0 && c.list.relational {
		env.has = func(s *classSelector) bool { return s.has(t, n) }
	}
	env.position = position
	props, sc := c.list.resolveIntoPooled(&env, &t.cnormal, &t.cimportant, &t.cnprops, &t.ciprops, true)
	defer sc.release()
	if g := c.list.groups; len(g) > 0 {
		// An unnamed group takes a name, as only named groups are groups
		// to Style; GroupStyle's empty Name follows any.
		t.cnormal.Group = g[len(g)-1]
		if t.cnormal.Group == "" {
			t.cnormal.Group = "group"
		}
	}
	c.normal = t.internStyle(&t.cnormal)
	c.important = t.internStyle(&t.cimportant)
	c.spacing = spacingOf(props)
	if c.spacing != prevSpacing {
		t.queueClassKids(n)
	}
}

// position returns n's place among the native children of its parent, searched now. Relational selectors read it of the views they match; a node's own positional classes take theirs from its parent's child walk instead.
func (n *node) position() uint8 {
	p := n.nativeParent()
	if p == nil {
		return 0
	}
	kids := p.flatChildren()
	return childPosition(slices.Index(kids, n), len(kids))
}

// childPosition returns the positional variants of child i among count children.
func childPosition(i, count int) uint8 {
	if i < 0 {
		return 0
	}
	var pos uint8
	if i == 0 {
		pos |= positionFirst
	}
	if i == count-1 {
		pos |= positionLast
	}
	if count == 1 {
		pos |= positionOnly
	}
	// odd: and even: count from 1, as CSS's nth-child.
	if i%2 == 0 {
		pos |= positionOdd
	} else {
		pos |= positionEven
	}
	return pos
}

// queueClassKids defers sibling work until the tree has finished changing. A parent holds no lasting dependency after its positional children move away or lose their classes.
func (t *Tree) queueClassKids(p *node) {
	if t.classParents == nil {
		t.classParents = make(map[*node]bool)
	}
	t.classParents[p] = t.classParents[p] || p.cls != nil && p.cls.list.spacing
	p.flags |= flagClassKidsQueued
	t.changed = true
}

func (t *Tree) updateClassKids() {
	for len(t.classParents) > 0 {
		for p, spacing := range t.classParents {
			delete(t.classParents, p)
			p.flags &^= flagClassKidsQueued
			if !p.deleted {
				t.classKids(p, spacing)
			}
		}
	}
}

// classKids restyles p's children that follow their place among their
// siblings or the spacing p gives them, as p's children changed.
func (t *Tree) classKids(p *node, spacing bool) {
	spacing = spacing || p.cls != nil && p.cls.list.spacing
	kids := p.flatChildren()
	var walk peerWalk
	if t.peerStyled {
		walk.reset(p)
		prevScan := t.peerScan
		t.peerScan = &walk
		defer func() { t.peerScan = prevScan }()
	}
	for i, c := range kids {
		positional := c.cls != nil && c.cls.list.positional
		if spacing || positional {
			if positional {
				t.resolveClassesAt(c, childPosition(i, len(kids)))
			}
			if t.restyle(c) {
				t.markLayout(c)
			}
		}
		if t.peerStyled && c.peerMarked() {
			walk.record(t, c)
		}
	}
}

// withClasses merges n's classes under style, and its important classes
// and the spacing its parent gives it over.
func (n *node) withClasses(style Style) Style {
	if c := n.cls; c != nil {
		if c.normal != &zeroStyle {
			if isZeroStyle(&style) {
				style = *c.normal
			} else {
				style = mergeStyles(*c.normal, style)
			}
		}
		if c.important != &zeroStyle {
			style = mergeStyles(style, *c.important)
		}
	}
	if p := n.nativeParent(); p != nil && p.cls != nil && (p.cls.spacing.hasSpaceX || p.cls.spacing.hasSpaceY) {
		sp := p.cls.spacing
		kids := p.flatChildren()
		if len(kids) > 0 && kids[len(kids)-1] != n {
			m := &style.Margin
			if sp.hasSpaceX {
				side := &m.Right
				if sp.reverseX {
					side = &m.Left
				}
				if *side == 0 || sp.spaceImportant {
					*side = sp.spaceX
				}
			}
			if sp.hasSpaceY {
				side := &m.Bottom
				if sp.reverseY {
					side = &m.Top
				}
				if *side == 0 || sp.spaceImportant {
					*side = sp.spaceY
				}
			}
		}
	}
	return style
}

// mergeStyles is a.Merge(b), where edges and corners merge side by side
// and the styles of the states and of the group merge too, rather than
// b's replacing a's, as CSS's properties do.
func mergeStyles(a, b Style) Style {
	out := a.Merge(b)
	out.Margin, out.Padding, out.Borders = sides(a.Margin, b.Margin), sides(a.Padding, b.Padding), sides(a.Borders, b.Borders)
	out.BorderColors.Top = cmpOr(b.BorderColors.Top, a.BorderColors.Top)
	out.BorderColors.Right = cmpOr(b.BorderColors.Right, a.BorderColors.Right)
	out.BorderColors.Bottom = cmpOr(b.BorderColors.Bottom, a.BorderColors.Bottom)
	out.BorderColors.Left = cmpOr(b.BorderColors.Left, a.BorderColors.Left)
	if b.CornerRadii != (Corners{}) && a.CornerRadii != (Corners{}) {
		out.CornerRadii = Corners{TopLeft: cmpOr(b.CornerRadii.TopLeft, a.CornerRadii.TopLeft),
			TopRight:    cmpOr(b.CornerRadii.TopRight, a.CornerRadii.TopRight),
			BottomRight: cmpOr(b.CornerRadii.BottomRight, a.CornerRadii.BottomRight),
			BottomLeft:  cmpOr(b.CornerRadii.BottomLeft, a.CornerRadii.BottomLeft)}
	}
	if a.hasStateStyles() && b.hasStateStyles() {
		mergeStates(out.states(), a.states(), b.states())
	}
	if a.GroupStyle != nil && b.GroupStyle != nil && a.GroupStyle.Name == b.GroupStyle.Name {
		g := *b.GroupStyle
		mergeStates(g.states(), a.GroupStyle.states(), b.GroupStyle.states())
		out.GroupStyle = &g
	}
	return out
}

// mergeStates sets out's states to b's over a's, merging those both have.
func mergeStates(out, a, b stateSet) {
	for i := range out.slots {
		x, y := *a.slots[i], *b.slots[i]
		switch {
		case y == nil:
			*out.slots[i] = x
		case x != nil:
			m := mergeStyles(*x, *y)
			*out.slots[i] = &m
		default:
			*out.slots[i] = y
		}
	}
	if len(*a.data) > 0 && len(*b.data) > 0 {
		merged := slices.Clone(*a.data)
		set := stateSet{data: &merged}
		for _, d := range *b.data {
			m := set.dataStyle(d.Name)
			*m = mergeStyles(*m, *d.Style)
		}
		*out.data = merged
	}
}

// sides is b's sides over a's, side by side.
func sides(a, b Edges) Edges {
	return Edges{Top: cmpOr(b.Top, a.Top), Right: cmpOr(b.Right, a.Right), Bottom: cmpOr(b.Bottom, a.Bottom),
		Left: cmpOr(b.Left, a.Left)}
}

// resizeMode is the fit of image or video n: its style's over its own.
func (n *node) resizeMode(own, def ResizeMode) ResizeMode {
	return resolveMode(cmpOr(n.style.ObjectFit, own), def)
}

// textLimits returns text n's line limit and how it ellipsizes: its
// style's, classes included, else its own.
func (n *node) textLimits() (int, EllipsizeMode) {
	tn := n.text
	lines := cmpOr(n.style.NumberOfLines, int(tn.maxLines))
	return max(lines, 0), cmpOr(n.style.TextOverflow, tn.ellipsize)
}

// spanClasses are the classes of a text's spans.
type spanClasses struct {
	list *classList
	base Style // the span's own style
}

// spanStyle returns a span's style: its classes' under its own, resolved
// for text n's environment.
func (t *Tree) spanStyle(n *node, class string, style Style) (Style, *spanClasses) {
	if !tailwindEnabled || class == "" {
		return style, nil
	}
	env := t.classEnvUntracked(n)
	l := t.rt.parseClasses(&env, class)
	t.rt.reportClassesWithoutPeers(l, "span classes")
	sc := &spanClasses{list: l, base: style}
	return sc.resolve(&env), sc
}

func (sc *spanClasses) resolve(env *classEnv) Style {
	normal, important, _ := sc.list.resolve(env)
	return mergeStyles(mergeStyles(normal, sc.base), important)
}

// hasEnvSpans reports whether text n has spans whose classes follow the
// environment.
func hasEnvSpans(n *node) bool {
	if n.text == nil {
		return false
	}
	for i := range n.text.spans {
		if sp := &n.text.spans[i]; sp.cls != nil && (sp.cls.list.env || len(sp.cls.list.unknown) > 0) {
			return true
		}
	}
	return false
}

func hasStepSpans(n *node) bool {
	if n.text == nil {
		return false
	}
	for i := range n.text.spans {
		if sp := &n.text.spans[i]; sp.cls != nil && sp.cls.list.stepTokens {
			return true
		}
	}
	return false
}

// resolveSpanClasses resolves the classes of text n's spans again.
func (t *Tree) resolveSpanClasses(n *node) {
	if !tailwindEnabled || n.text == nil || n.cls == nil {
		return
	}
	env := n.cls.env
	changed := false
	for i := range n.text.spans {
		sp := &n.text.spans[i]
		if sp.cls != nil && !sp.cls.list.parsedFor(&env) {
			sp.cls.list = t.rt.parseClasses(&env, sp.cls.list.class)
			t.rt.reportClassesWithoutPeers(sp.cls.list, "span classes")
			resolved := sp.cls.resolve(&env)
			sp.style = t.internStyle(&resolved)
			changed = true
		} else if sp.cls != nil && sp.cls.list.env {
			resolved := sp.cls.resolve(&env)
			sp.style = t.internStyle(&resolved)
			changed = true
		}
	}
	if changed {
		n.text.stale = true
		t.markResolve(n)
	}
}

// reportClassesWithoutPeers checks classes used without a view's sibling context. Keep the cached list intact: an ordinary view can use the same classes.
func (rt *runtime) reportClassesWithoutPeers(l *classList, where string) {
	rt.reportUnknown(l)
	if !l.peerDependent {
		return
	}
	for token := range strings.FieldsSeq(l.class) {
		if slices.Contains(l.unknown, token) {
			continue
		}
		parts := splitVariants(token)
		if !slices.ContainsFunc(parts[:len(parts)-1], func(v string) bool { return strings.HasPrefix(v, "peer-") }) {
			continue
		}
		key := where + "\x00" + token
		if _, seen := rt.reported.Get(key); !seen {
			rt.reported.Put(key, true)
			logging.Warnf("core: class %q is unsupported in %s: peer variants require sibling views", token, where)
		}
	}
}

// reportUnknown logs unknown classes once while this graph caches them.
func (rt *runtime) reportUnknown(l *classList) {
	for _, u := range l.unknown {
		if _, seen := rt.reported.Get(u); !seen {
			rt.reported.Put(u, true)
			logging.Warnf("core: unknown class %q", u)
		}
	}
}
