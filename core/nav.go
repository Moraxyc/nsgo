package core

import (
	"maps"
	"slices"

	"github.com/nsgo-dev/nsgo/internal/driver"
	"github.com/nsgo-dev/nsgo/internal/layout"
	"github.com/nsgo-dev/nsgo/internal/logging"
)

// A stack shows its last screen that has not been popped. Back pops the
// top screen: it reports OnDismiss and stays hidden until the app removes
// it, and the last screen never pops.
//
// Where the platform reports header heights (iOS, Android), a screen has the system header, as NSH's do: the platform draws it over the top of the screen's view from ItemScreen, the core pads the content below it, and the header views are layout roots of their own that the platform puts in the bar. HeaderLeft and HeaderRight take their content's size; HeaderTitle fills the room between the bar's ends when its views grow or ask for a share of the width, and otherwise takes its content's size bounded by that room. Elsewhere the screen's Header is its first child.

// screenSpec holds Screen's fields without its Node methods so screenNode does not keep Screen.mountIn live when an app never uses Screen.
type screenSpec Screen

type screenNode struct {
	screen *screenSpec
	stack  *node // the stack it is in, if any
	popped bool
	hidden bool
	// peek lays the screen out under the top one while a back gesture
	// may uncover it (EventBackStarted, until it pops or is cancelled).
	peek bool
	// under keeps the screen shown under one pushed over it until that
	// one's slide or fade ends (pageMotion.under).
	under bool
	// leaving keeps a popped screen shown over the stack without input
	// until its exit motion ends (pageMotion.leaving), and discarded says
	// the app already removed it so endPageMotion deletes its nodes.
	leaving, discarded bool
	// A successful interactive pop already moved the pages.
	gesturePopped     bool
	transitionRequest uint32

	// focus is what had the keyboard focus as another page covered this one (turnPageFocus), or what the app asked to focus here since.
	focus *node

	// native is set where the platform draws the header.
	native                      bool
	title                       string
	headerStyle                 Style
	headerClass                 Style                 // HeaderClass's, under headerStyle
	symbols                     []driver.HeaderSymbol // HeaderRightSymbols's, as ScreenConfig has them
	left, right, view           *node                 // the header views, right the first of items
	items                       []headerItem          // HeaderRight's views where the platform puts them in the bar one by one
	bar                         *node                 // Header, unused under a native header
	titleStyle, largeTitleStyle Style
	// HeaderSearch state, tracked reactively from Screen.Search.
	searchActive      bool
	searchText        string
	searchPlaceholder string
	searchScopes      []string
	searchScope       int

	// header is the area the system header covers from the top; pad what
	// the content is laid out below.
	header, pad Points
	top         *Signal[Points] // header, for a transparent header's insets
	// reported are the insets the platform reported, nil before it does.
	reported *Signal[*Edges]
	// measured is the bar height the platform measured, 0 before it does.
	measured Points
	// titleWidth is the room between the bar's ends the platform measured for HeaderTitle, 0 before it does, and titleScreenWidth is the screen width when it was recorded.
	titleWidth       Points
	titleScreenWidth Points
	// titleLaidWidth and titleFills are the width and fill mode HeaderTitle was last laid out with.
	titleLaidWidth Points
	titleFills     bool
	sent           driver.ScreenConfig
	sentOK         bool
}

// headerItem is one of HeaderRight's views, and whether it paints a background of its own.
type headerItem struct {
	view *node
	fill bool
}

type navHooks struct {
	sizeHeaders       func(*Tree) bool
	emitHeaderViews   func(*Tree)
	layoutHeaderViews func(*Tree)
	headerInset       func(*Tree, *node) Points
	emitScreen        func(*Tree, *node)
	backFrom          func(*Tree, *node)
	innerStack        func(*Tree, *node) *node
}

var activeNavHooks = navHooks{
	sizeHeaders:       (*Tree).sizeHeaders,
	emitHeaderViews:   (*Tree).emitHeaderViews,
	layoutHeaderViews: (*Tree).layoutHeaderViews,
	headerInset:       (*Tree).headerInset,
	emitScreen:        (*Tree).emitScreen,
	backFrom:          (*Tree).backFrom,
	innerStack:        (*Tree).innerStack,
}

func (t *Tree) mountStack(cx *Scope, parent *node, s Stack) {
	t.nav = &activeNavHooks
	n := t.newNode(driver.KindView, parent, cx)
	t.bindStyle(cx, n, Style{Overflow: Hidden}.Merge(s.Style), nil)
	n.setProps(driver.ViewProps{TestID: s.TestID})
	n.isStack = true
	t.stacks = append(t.stacks, n)
	for _, c := range s.Children {
		t.mount(cx, n, c)
	}
}

var fill = Style{Position: Absolute, Top: Pt(0), Right: Pt(0), Bottom: Pt(0), Left: Pt(0)}

func (t *Tree) mountScreen(cx *Scope, parent *node, s Screen) {
	t.nav = &activeNavHooks
	n := t.newNode(driver.KindView, parent, cx)
	// iOS and Android draw the header, not a watch or a web build that runs as them; elsewhere a platform does where it reports a header's height.
	env := t.root.Env()
	spec := screenSpec(s)
	sn := &screenNode{screen: &spec, title: s.Title, headerStyle: s.HeaderStyle,
		titleStyle: s.HeaderTitleStyle, largeTitleStyle: s.HeaderLargeTitleStyle,
		native: env.headers[0] > 0 || Untracked(cx, env.mobileBars), top: NewSignal(cx, Points(0)),
		reported: NewSignal[*Edges](cx, nil)}
	if p := n.nativeParent(); p != nil && p.isStack {
		sn.stack = p
	} else {
		logging.Warnf("core: a `NavPage` (node %d) is rendered outside a `NavStack`: it is not managed by a stack; render it from a `NavStack`'s route, or use a `View`", n.id)
		for p := parent; p != nil; p = p.parent {
			if p.isStack {
				sn.stack = p
				break
			}
		}
	}
	n.ownExtra().screen = sn
	t.setClasses(n, s.Class)
	t.bindStyle(cx, n, fill.Merge(s.Style), s.StyleFunc)
	// The screen is a named container, not a single accessibility element.
	n.setProps(driver.ViewProps{Role: driver.RoleGroup, Label: s.Title, TestID: s.TestID})
	if s.TitleFunc != nil || s.HeaderBackTitleFunc != nil {
		cx.renderEffect(func() {
			backTitle := sn.backTitle()
			if s.TitleFunc != nil {
				sn.title = s.TitleFunc()
				n.ownProps().Label = sn.title
			}
			if s.HeaderBackTitleFunc != nil {
				sn.screen.HeaderBackTitle = s.HeaderBackTitleFunc()
			}
			t.touch(n)
			if sn.native && sn.backTitle() != backTitle {
				t.markNextScreen(n)
			}
		})
	}
	if s.NoPopOnBackFunc != nil || s.NoPopOnSwipeFunc != nil {
		cx.renderEffect(func() {
			if s.NoPopOnBackFunc != nil {
				sn.screen.NoPopOnBack = s.NoPopOnBackFunc()
			}
			if s.NoPopOnSwipeFunc != nil {
				sn.screen.NoPopOnSwipe = s.NoPopOnSwipeFunc()
			}
			t.touch(n)
		})
	}
	if s.HeaderStyleFunc != nil {
		cx.renderEffect(func() {
			sn.headerStyle = s.HeaderStyle.Merge(s.HeaderStyleFunc())
			t.touch(n)
		})
	}
	if s.HeaderTitleStyleFunc != nil || s.HeaderLargeTitleStyleFunc != nil {
		cx.renderEffect(func() {
			if s.HeaderTitleStyleFunc != nil {
				sn.titleStyle = s.HeaderTitleStyle.Merge(s.HeaderTitleStyleFunc())
			}
			if s.HeaderLargeTitleStyleFunc != nil {
				sn.largeTitleStyle = s.HeaderLargeTitleStyle.Merge(s.HeaderLargeTitleStyleFunc())
			}
			t.touch(n)
		})
	}
	if f := s.IOS.HeaderRightSymbols; f != nil {
		cx.renderEffect(func() {
			raw := f()
			syms := make([]driver.HeaderSymbol, len(raw))
			for i, b := range raw {
				sym := driver.HeaderSymbol{Name: b.Name, Label: b.Label}
				if b.Badge != nil {
					sym.HasBadge = true
					sym.Badge = *b.Badge
				}
				syms[i] = sym
			}
			sn.symbols = syms
			t.touch(n)
		})
	}
	if tailwindEnabled && s.HeaderClass != "" {
		cx.renderEffect(func() {
			env := t.classEnv(n)
			l := t.rt.parseClasses(&env, s.HeaderClass)
			t.rt.reportClassesWithoutPeers(l, "HeaderClass")
			normal, important, _ := l.resolve(&env)
			sn.headerClass = mergeStyles(normal, important)
			t.touch(n)
		})
	}
	if s.Search != nil {
		hs := *s.Search
		hs.Scopes = slices.Clone(hs.Scopes)
		spec.Search = &hs
		sn.searchActive = true
		sn.searchText = hs.Text
		sn.searchPlaceholder = hs.Placeholder
		sn.searchScopes = slices.Clone(hs.Scopes)
		sn.searchScope = hs.SelectedScope
		if hs.TextFunc != nil || hs.PlaceholderFunc != nil || hs.ScopesFunc != nil || hs.SelectedScopeFunc != nil {
			cx.renderEffect(func() {
				if hs.TextFunc != nil {
					sn.searchText = hs.TextFunc()
				}
				if hs.PlaceholderFunc != nil {
					sn.searchPlaceholder = hs.PlaceholderFunc()
				}
				if hs.ScopesFunc != nil {
					sn.searchScopes = slices.Clone(hs.ScopesFunc())
				}
				if hs.SelectedScopeFunc != nil {
					sn.searchScope = hs.SelectedScopeFunc()
				}
				t.touch(n)
			})
		}
	}
	t.bindStatusBar(cx, n, s.StatusBar, s.StatusBarFunc)
	header := false
	if sn.native {
		sn.left = t.mountHeaderView(cx, n, s.HeaderLeft)
		t.mountHeaderRight(cx, n)
		sn.view = t.mountHeaderView(cx, n, s.HeaderTitle)
		// The header a platform without a native one shows, made as NSH
		// makes it, which the system header leaves unused.
		sn.bar = t.mountHeaderView(cx, n, s.Header)
	} else if s.Header != nil {
		header = true
		t.mount(cx, n, s.Header)
	}
	// Content below a header keeps clear of the sides and bottom of what the screen's place keeps clear of (Insets), such as a tab section's that leaves out the bottom; under a transparent header, of the header too.
	inner := cx.Child()
	outer := InsetsFunc(cx)
	insets := func() Edges {
		if r := sn.reported.Get(); r != nil {
			return subtractKeyboard(*r, env.KeyboardHeight())
		}
		in := outer()
		switch {
		case header:
			in.Top = 0
		case sn.native && !s.HeaderHidden:
			in.Top = 0
			if s.HeaderTransparent {
				in.Top = sn.top.Get()
			}
		}
		return in
	}
	// Provided while inner runs, so it is inner's own.
	t.within(inner, func() {
		insetsKey.Provide(inner, insets)
		for _, c := range s.Children {
			t.mount(inner, n, c)
		}
	})
}

// mountHeaderRight mounts screen n's HeaderRight: as one header view, and on an iPhone or iPad, whose bar has a button for each of its own, as one for each view of a row that gives them (ui.NavPage's Trailing). HeaderRightSystemItem and HeaderRightSymbols stand for the views of one.
func (t *Tree) mountHeaderRight(cx *Scope, n *node) {
	sn := n.screen
	s := sn.screen
	env := t.root.Env()
	if s.HeaderRight == nil || env.hostUntracked() != OSIOS || Untracked(cx, env.Idiom) == IdiomTV || s.IOS.HeaderRightSystemItem != 0 || s.IOS.HeaderRightSymbols != nil {
		sn.right = t.mountHeaderView(cx, n, s.HeaderRight)
		return
	}
	views := []Node{s.HeaderRight}
	if row, ok := s.HeaderRight.(interface{ HeaderItems() []Node }); ok {
		views = row.HeaderItems()
	}
	for _, el := range views {
		if v := t.mountHeaderView(cx, n, el); v != nil {
			sn.items = append(sn.items, headerItem{view: v})
		}
	}
	if len(sn.items) > 0 {
		sn.right = sn.items[0].view
	}
}

// fillHeaderItems follows which header items paint a background of their own, for the platform to leave its glass out from under them.
func (t *Tree) fillHeaderItems() {
	for _, n := range t.headerViews {
		if n.deleted || n.parent == nil || n.parent.screen == nil {
			continue
		}
		items := n.parent.screen.items
		for i := range items {
			if items[i].view != n {
				continue
			}
			if fill := t.paintsFill(n); fill != items[i].fill {
				items[i].fill = fill
				t.mark(n.parent)
			}
		}
	}
}

// paintsFill reports whether what n shows is one view with a background, or glass, of its own, such as a filled button. A row of several is not, whatever is in it, nor is one that only a state such as a press fills.
func (t *Tree) paintsFill(n *node) bool {
	for n != nil {
		if n.restingFill() {
			return true
		}
		var only *node
		for _, c := range n.flatChildren() {
			if c.hidden || c.style.Display == DisplayNone || c.frame.Size.Width <= 0 || c.frame.Size.Height <= 0 {
				continue
			}
			if only != nil {
				return false
			}
			only = c
		}
		n = only
	}
	return false
}

// restingFill reports whether n's style without its states' paints a background or glass, or n is one of the system's buttons that does.
func (n *node) restingFill() bool {
	if n.native != nil && n.native.paintsButton() {
		return true
	}
	var background Color
	var gradients, clipped, glass bool
	add := func(s *Style) {
		if s.Background != 0 || s.Gradients != nil {
			// A style's Background without Gradients replaces those under it.
			gradients = len(s.Gradients) > 0
		}
		background = cmpOr(s.Background, background)
		clipped = clipped || s.BackgroundClip == BackgroundClipText
		glass = glass || s.GlassEffect != GlassNone
	}
	if n.cls != nil {
		add(n.cls.normal)
	}
	add(n.base)
	if n.dyn != nil {
		add(n.dyn)
	}
	if n.cls != nil {
		add(n.cls.important)
	}
	return glass || !clipped && (gradients || driver.ResolveColor(background, n.color, n.palette())&0xff != 0)
}

// mountHeaderView builds a header view where it is written, under screen
// n, as a layout root that no view holds.
func (t *Tree) mountHeaderView(cx *Scope, screen *node, el Node) *node {
	if el == nil {
		return nil
	}
	n := t.newNode(driver.KindView, screen, cx)
	n.headerView = true
	outOfFlow(n)
	t.headerViews = append(t.headerViews, n)
	t.mount(cx, n, el)
	return n
}

// layoutHeaderViews lays each header view out: HeaderLeft and HeaderRight at their content size, and HeaderTitle in the room between the bar's ends, filling it when its views grow or take a percentage width.
func (t *Tree) layoutHeaderViews() {
	live := t.headerViews[:0]
	for _, n := range t.headerViews {
		if n.deleted {
			continue
		}
		live = append(live, n)
		space := Size{Width: attachmentSpace, Height: attachmentSpace}
		if n.parent != nil && n.parent.screen != nil && n.parent.screen.view == n {
			sn := n.parent.screen
			fills := headerTitleFills(n)
			room := t.titleRoom(n.parent, fills)
			if fills != sn.titleFills {
				sn.titleFills = fills
				n.lstyle = nil
				t.markLayout(n)
				t.mark(n.parent)
			}
			if room != sn.titleLaidWidth {
				sn.titleLaidWidth = room
				n.lstyle = nil
				t.markLayout(n)
			}
			if room > 0 {
				space.Width = room
			}
		}
		if !n.layoutDirty {
			continue
		}
		t.layoutRoot(n, space, false)
		l := n.roundedLayout()
		t.setFrame(n, Bounds{Size: Size{Width: Points(l.Size.Width), Height: Points(l.Size.Height)}})
		t.syncFrames(n)
	}
	clear(t.headerViews[len(live):])
	t.headerViews = live
}

// titleRoom is the horizontal room available to screen's HeaderTitle: the width the platform measured between the bar's ends, or an estimate from the screen's width less HeaderLeft and HeaderRight before it reports.
func (t *Tree) titleRoom(screen *node, fills bool) Points {
	sn := screen.screen
	sw := screen.frame.Size.Width
	if !fills && sn.titleWidth > 0 && sn.titleScreenWidth > 0 && sw > 0 && sw != sn.titleScreenWidth {
		// Drop a prior compression clamp when the screen resized so a non-filling title can expand again on wider layouts.
		sn.titleWidth = 0
		sn.titleScreenWidth = 0
	}
	if sn.titleWidth > 0 {
		return sn.titleWidth
	}
	w := sw
	if w <= 0 {
		w = t.size.Width
	}
	if sn.left != nil && !sn.left.deleted {
		w -= sn.left.frame.Size.Width
	}
	if sn.right != nil && !sn.right.deleted {
		w -= sn.right.frame.Size.Width
	}
	for i := 1; i < len(sn.items); i++ {
		w -= sn.items[i].view.frame.Size.Width
	}
	return max(w, 0)
}

// headerTitleFills reports whether HeaderTitle root holds a view that expands across the room between the system header's ends: a direct child with FlexGrow, a horizontal flex container with growing children, auto horizontal margins or space distribution, a percentage width or min-width, or a grid with flexible or percentage columns, outside any ancestor with a fixed width of its own.
func headerTitleFills(root *node) bool {
	for _, c := range root.flatChildren() {
		if c.deleted || c.style.Display == DisplayNone || c.style.Position == Absolute || c.style.Position == Fixed {
			continue
		}
		if c.style.FlexGrow > 0 || nodeFillsWidth(c) {
			return true
		}
	}
	return false
}

func nodeFillsWidth(n *node) bool {
	s := n.style
	if s.Display == DisplayNone || s.Position == Absolute || s.Position == Fixed {
		return false
	}
	if _, ok := s.Width.Percent(); ok {
		return true
	}
	if _, ok := s.MinWidth.Percent(); ok {
		return true
	}
	if !s.Width.IsAuto() {
		return false
	}
	if s.Display == DisplayGrid && gridFillsWidth(n) {
		return true
	}
	isRow := s.Display != DisplayBlock && s.Display != DisplayGrid &&
		(s.Direction == Row || s.Direction == RowReverse || (s.Direction == 0 && s.RowByDefault))
	if isRow {
		switch s.JustifyContent {
		case JustifyEnd, JustifySpaceBetween, JustifySpaceAround, JustifySpaceEvenly, JustifyStretch:
			return true
		}
	}
	for _, c := range n.flatChildren() {
		if c.deleted || c.style.Display == DisplayNone || c.style.Position == Absolute || c.style.Position == Fixed {
			continue
		}
		if isRow {
			if c.style.FlexGrow > 0 || c.style.AutoMargin&(SideLeft|SideRight) != 0 {
				return true
			}
			if _, ok := c.style.FlexBasis.Percent(); ok {
				return true
			}
		}
		if nodeFillsWidth(c) {
			return true
		}
	}
	return false
}

func gridFillsWidth(n *node) bool {
	trackFills := func(ts layout.TrackSizing) bool {
		return ts.Max.Unit == layout.UnitFr || ts.Max.Unit == layout.UnitPercent ||
			ts.Max.Unit == layout.UnitFitContentPercent || ts.Min.Unit == layout.UnitPercent
	}
	for _, comp := range n.Style().GridTemplateColumns {
		if comp.Repeat != nil {
			if comp.Repeat.Count == layout.AutoFill || comp.Repeat.Count == layout.AutoFit {
				return true
			}
			if slices.ContainsFunc(comp.Repeat.Tracks, trackFills) {
				return true
			}
			continue
		}
		if trackFills(comp.Track) {
			return true
		}
	}
	return false
}

// emitHeaderViews sends the header views before the tree's, so the
// screens naming them find them.
func (t *Tree) emitHeaderViews() {
	t.fillHeaderItems()
	for _, n := range t.headerViews {
		if !n.deleted {
			t.emit(n)
		}
	}
}

// sizeHeaders sets the area each screen's system header covers: the bar,
// and the part of the status bar the screen reaches under, as NSH's
// top_overlap. It reports whether a screen's content moved.
func (t *Tree) sizeHeaders() bool {
	changed := false
	heights := t.root.Env().headers
	for _, s := range t.stacks {
		for _, n := range s.flatChildren() {
			sn := n.screen
			if sn == nil || !sn.native || sn.discarded {
				continue
			}
			sc := sn.screen
			var header, pad Points
			if !sc.HeaderHidden {
				bar := heights[0]
				if sc.HeaderLargeTitle {
					bar = heights[1]
				}
				if sn.measured > 0 {
					bar = sn.measured
				}
				header = bar + t.topOverlap(n)
				// Content goes under a transparent header, and under a
				// large title that collapses as it scrolls; the scroll
				// views at the top are inset by it instead.
				if !sc.HeaderTransparent && !sc.HeaderLargeTitle {
					pad = header
				}
			}
			if header == sn.header && pad == sn.pad {
				continue
			}
			sn.header = header
			if pad != sn.pad {
				sn.pad = pad
				n.lstyle = nil
				t.markLayout(n)
				changed = true
			}
			t.within(n.owner, func() { sn.top.Set(header) })
			t.mark(n)
		}
	}
	return changed
}

// headerInset is how far the system header of the screen around scroll
// view n covers its top, where the header lays the content under it.
func (t *Tree) headerInset(n *node) Points {
	if n.scroll == nil || n.scroll.config.Horizontal {
		return 0
	}
	var screen *node
	for a := n.parent; a != nil && a.hoist == nil; a = a.parent {
		if a.screen != nil {
			screen = a
			break
		}
	}
	if screen == nil || !screen.screen.native || screen.screen.pad != 0 || screen.screen.header <= 0 {
		return 0
	}
	top := t.surfaceBounds(n).Origin.Y - t.surfaceBounds(screen).Origin.Y
	return max(screen.screen.header-top, 0)
}

// screenHeader records the bar height and available HeaderTitle width the platform measured for screen n.
func (t *Tree) screenHeader(n *node, h, titleWidth Points) {
	sn := n.screen
	if sn == nil {
		return
	}
	if h > 0 && sn.measured != h {
		sn.measured = h
		t.markLayout(t.view)
		t.mark(n)
	}
	if titleWidth > 0 && sn.titleWidth != titleWidth {
		sn.titleWidth = titleWidth
		sn.titleScreenWidth = n.frame.Size.Width
		if sn.view != nil && !sn.view.deleted {
			t.markLayout(sn.view)
			t.mark(sn.view)
		}
	}
}

// topOverlap is how far into n the top inset of its host reaches.
func (t *Tree) topOverlap(n *node) Points {
	host := t.modalHost(n.parent)
	top := t.root.Env().safe.GetUntracked().Top
	y := t.surfaceBounds(n).Origin.Y
	if host.kind == driver.KindModal {
		top = t.modalInsets(host).Top
		y -= t.surfaceBounds(host).Origin.Y
	}
	return max(top-y, 0)
}

func (s *screenNode) backTitle() string {
	return cmpOr(s.screen.HeaderBackTitle, s.title)
}

// markNextScreen updates the screen whose native back button points to n.
func (t *Tree) markNextScreen(n *node) {
	if n.screen.stack == nil || n.screen.popped {
		return
	}
	after := false
	for _, c := range n.screen.stack.flatChildren() {
		if after && c.screen != nil && !c.screen.popped && !c.deleted {
			t.mark(c)
			return
		}
		after = after || c == n
	}
}

// screenConfig is what screen n tells the platform of its system header.
func (t *Tree) screenConfig(n *node) driver.ScreenConfig {
	sn := n.screen
	s := sn.screen
	header := sn.headerClass.Merge(sn.headerStyle)
	pal := n.palette()
	titleColor := driver.ResolveColor(header.Color, n.color, pal)
	ink := cmpOr(titleColor, n.color)
	c := driver.ScreenConfig{
		Title:                    sn.title,
		HeaderHidden:             s.HeaderHidden,
		HeaderTransparent:        s.HeaderTransparent,
		HeaderBackgroundOnScroll: s.HeaderBackgroundOnScroll,
		LargeTitle:               s.HeaderLargeTitle,
		BackHidden:               s.HeaderBackHidden,
		OwnBackTitle:             s.HeaderBackTitle,
		NoPopOnSwipe:             s.NoPopOnSwipe,
		NoPopOnBack:              s.NoPopOnBack,
		Background:               driver.ResolveColor(header.Background, ink, pal),
		TitleColor:               titleColor,
		TintColor:                driver.ResolveColor(header.TintColor, ink, pal),
		Animation:                s.Animation,
		Left:                     headerID(sn.left),
		Right:                    headerID(sn.right),
		TitleView:                headerID(sn.view),
		TitleFills:               sn.titleFills,
		Header:                   headerID(sn.bar),
		HeaderHeight:             sn.header,

		TitleFont:           headerFont(sn.titleStyle),
		LargeTitleFont:      headerFont(sn.largeTitleStyle),
		RightWithLargeTitle: s.Android.HeaderRightWithLargeTitle,
	}
	for _, it := range sn.items {
		c.RightItems = append(c.RightItems, driver.HeaderItem{View: headerID(it.view), Fill: it.fill})
	}
	if sn.searchActive && !sn.popped && !sn.leaving && s.Search != nil {
		c.Search = &driver.ScreenSearchConfig{
			Text:              sn.searchText,
			Placeholder:       sn.searchPlaceholder,
			HideWhenScrolling: s.Search.HideWhenScrolling,
			Scopes:            slices.Clone(sn.searchScopes),
			SelectedScope:     sn.searchScope,
			TestID:            s.Search.TestID,
		}
	}
	if c.Right != 0 {
		c.RightSystemItem = s.IOS.HeaderRightSystemItem
		c.RightSymbols = slices.Clone(sn.symbols)
		if len(sn.symbols) == 0 && s.IOS.HeaderRightSymbols != nil {
			c.Right = 0
		}
	}
	if sn.stack != nil {
		var below *node
		for _, o := range sn.stack.screens() {
			if o == n {
				break
			}
			below = o
		}
		if below != nil {
			c.CanGoBack = true
			c.BackTitle = below.screen.backTitle()
		}
	}
	return c
}

// emitScreen sends screen n's header config when it changed.
func (t *Tree) emitScreen(n *node) {
	sn := n.screen
	c := sn.sent
	if !sn.discarded || !sn.sentOK {
		c = t.screenConfig(n)
	} else {
		c.Search = nil
	}
	if sn.sentOK && c.Equal(sn.sent) && sn.transitionRequest == 0 {
		return
	}
	sn.sent, sn.sentOK = c, true
	t.items = append(t.items, driver.MountItem{Kind: driver.ItemScreen, ID: n.id, Count: sn.transitionRequest, Payload: &c})
	sn.transitionRequest = 0
}

func headerID(n *node) NodeID {
	if n == nil || n.deleted {
		return 0
	}
	return n.id
}

// topScreen is stack n's top screen that has not been popped.
func (t *Tree) topScreen(n *node) *node {
	var top *node
	for _, c := range n.flatChildren() {
		if c.screen != nil && !c.screen.popped && !c.deleted {
			top = c
		}
	}
	return top
}

// showTop hides every screen of stack n but its top one.
func (t *Tree) showTop(n *node) {
	var top *node
	for _, c := range n.flatChildren() {
		if c.screen != nil && !c.screen.popped {
			top = c
		}
	}
	for _, c := range n.flatChildren() {
		if c.screen == nil {
			continue
		}
		if hidden := c != top && !c.screen.peek && !c.screen.under && !c.screen.leaving; hidden != c.screen.hidden {
			c.screen.hidden = hidden
			if t.restyle(c) {
				t.markLayout(c)
			}
		}
	}
}

// historyDepth counts shown screens above each stack's first and modals.
func (t *Tree) historyDepth() int {
	depth := 0
	for _, s := range t.stacks {
		if !s.hidden {
			depth += max(len(s.screens())-1, 0)
		}
	}
	var modals func(host *node)
	modals = func(host *node) {
		for _, n := range host.hosted {
			if !n.deleted && n.kind == driver.KindModal && !n.hoist.dismissed && !n.hidden {
				depth++
				modals(n)
			}
		}
	}
	modals(t.view)
	return depth
}

func hoistAffectsBack(n *node) bool {
	if n.hoist == nil {
		return false
	}
	if n.kind == driver.KindModal || n.hoist.modal != nil || n.hoist.overlay == nil {
		return true
	}
	ov := n.hoist.overlay
	return ov.OnCancel != nil || ov.Topmost
}

// invalidateBackPlacesFor drops the back handlers' places when n, coming,
// going or moving, may be what shows one of them, including through a
// region whose visibility follows its children (keyPlacesOf).
func (t *Tree) invalidateBackPlacesFor(n *node) {
	if t.backPlaces == nil {
		return
	}
	if n == nil || hoistAffectsBack(n) || (n.owner != nil && n.owner.keyMark == t.backPlacesRound) {
		t.backPlaces = nil
		return
	}
	for p := n.parent; p != nil && p.kind == 0; p = p.parent {
		if p.owner != nil && p.owner.keyMark == t.backPlacesRound {
			t.backPlaces = nil
			return
		}
	}
}

// backTaken reports whether something besides the stacks' screens and the
// modals takes back now: an overlay hearing cancel, or a back handler shown
// whose BackOptions.Takes does not say no. It runs on every commit at the
// root, so it caches the back handlers' keyPlaces until a relevant scope,
// modal, hoist, Holder, or DisplayNone changes.
func (t *Tree) backTaken() bool {
	if t.topmostCancel(t.view) != nil || t.topOverlay(t.view) != nil || t.framedCancel(t.view) != nil {
		return true
	}
	if t.keysChanged {
		t.backPlaces = nil
	}
	for _, b := range t.backs {
		if b.owner.Disposed() || !t.focusWithin(b.within) || !t.backTakes(b) {
			continue
		}
		if t.backPlaces == nil {
			round, mark := t.markKeyPlaces()
			for _, h := range t.backs {
				if h.owner.Disposed() {
					continue
				}
				for s := h.owner; s != nil; s = s.parent {
					mark(s)
				}
			}
			t.backPlaces = t.keyPlacesOf(round)
			t.backPlacesRound = round
		}
		if t.backPlaces.shows(b.owner, true) {
			return true
		}
	}
	return false
}

// backTakes reports whether back handler b takes back now, as its
// BackOptions.Takes says, or always without it.
func (t *Tree) backTakes(b *backHandler) bool {
	if b.takes == nil {
		return true
	}
	takes := false
	t.within(b.owner, func() { takes = Untracked(b.owner, b.takes) })
	return takes
}

// emitHistory commits navigation depth and the application address together.
func (t *Tree) emitHistory() {
	depth := t.historyDepth()
	taken := depth > 0 || t.backTaken()
	a := t.rt.address
	addressed := a != nil && a.tree == t && a.page != ""
	if depth == t.history && taken == t.historyTaken && !t.historyAgain && (!addressed || a.pending == nil) {
		return
	}
	t.history, t.historyTaken, t.historyAgain = depth, taken, false
	item := driver.MountItem{Kind: driver.ItemHistory, Count: uint32(depth), BackTaken: taken}
	if addressed {
		item.Payload = a.pending
		if item.Address() == nil {
			item.Payload = &driver.PageAddress{URL: a.value.GetUntracked()}
		}
		a.pending = nil
	}
	t.items = append(t.items, item)
}

// markScreens marks the screens of stack n whose header config changed,
// which the stack and its other screens decide even where the screen did
// not change itself.
func (t *Tree) markScreens(n *node) {
	for _, c := range n.flatChildren() {
		sn := c.screen
		if sn == nil || (!sn.native && !sn.searchActive) || c.deleted {
			continue
		}
		if !sn.sentOK || !t.screenConfig(c).Equal(sn.sent) {
			t.mark(c)
		}
	}
}

// screenSearch handles an EventScreenSearch for screen n's native header search field.
func (t *Tree) screenSearch(n *node, ev driver.Event) {
	sn := n.screen
	if sn == nil || sn.popped || sn.leaving || !sn.searchActive || sn.screen.Search == nil {
		return
	}
	hs := sn.screen.Search
	switch ev.Index {
	case driver.ScreenSearchChange:
		if hs.TextFunc == nil {
			sn.searchText = ev.Text
			t.mark(n)
		}
		if hs.OnChange != nil {
			t.within(n.owner, func() { hs.OnChange(ev.Text) })
		}
	case driver.ScreenSearchSubmit:
		if hs.OnSubmit != nil {
			t.within(n.owner, func() { hs.OnSubmit(ev.Text) })
		}
	case driver.ScreenSearchCancel:
		hadText := sn.searchText != ""
		if hs.TextFunc == nil && hadText {
			sn.searchText = ""
			t.mark(n)
		}
		if hadText && hs.OnChange != nil {
			t.within(n.owner, func() { hs.OnChange("") })
		}
		if hs.OnCancel != nil {
			t.within(n.owner, hs.OnCancel)
		}
	case driver.ScreenSearchScope:
		idx := int(ev.Count)
		if idx < 0 || (len(sn.searchScopes) > 0 && idx >= len(sn.searchScopes)) {
			return
		}
		if hs.SelectedScopeFunc == nil {
			sn.searchScope = idx
			t.mark(n)
		}
		if hs.OnScopeChange != nil {
			t.within(n.owner, func() { hs.OnScopeChange(idx) })
		}
	}
}

// markHeaderScrolls marks the scroll views whose header inset changed:
// those near the top of a screen that lays its content under its system
// header.
func (t *Tree) markHeaderScrolls() {
	var limit Points
	// walk goes through n's children whose top, top being where n's
	// content starts below the screen's top, is above limit.
	var walk func(n *node, top Points)
	walk = func(n *node, top Points) {
		for _, c := range n.children {
			if c.deleted || c.hoist != nil || c.screen != nil {
				continue
			}
			inner := top
			if c.kind != 0 {
				if inner += c.frame.Origin.Y; inner >= limit {
					if c.scroll != nil && c.scroll.sent.HeaderInset > 0 {
						t.mark(c)
					}
					continue
				}
			}
			if sc := c.scroll; sc != nil {
				if !sc.config.Horizontal && c.created && t.headerInset(c) != c.scroll.sent.HeaderInset {
					t.mark(c)
				}
				inner -= sc.Offset.Y
			}
			walk(c, inner)
		}
	}
	for _, s := range t.stacks {
		for _, c := range s.flatChildren() {
			if sn := c.screen; sn != nil && sn.native && !sn.discarded && sn.pad == 0 {
				if limit = max(sn.header, sn.sent.HeaderHeight); limit > 0 {
					walk(c, 0)
				}
			}
		}
	}
}

// screens returns the screens of stack n still shown or showable.
func (n *node) screens() (out []*node) {
	for _, c := range n.flatChildren() {
		if c.screen != nil && !c.screen.popped {
			out = append(out, c)
		}
	}
	return out
}

// pop handles back on stack n's top screen, reporting whether the stack
// took it.
func (t *Tree) pop(n *node) bool {
	screens := n.screens()
	if len(screens) < 2 {
		return false
	}
	top := screens[len(screens)-1]
	s := top.screen.screen
	// Decide with the value at the press: OnBackPress may close the level that NoPopOnBackFunc reports.
	noPop := s.NoPopOnBack
	if s.OnBackPress != nil {
		t.within(top.owner, s.OnBackPress)
	}
	if noPop {
		return true
	}
	top.screen.popped = true
	if t.backPage == top {
		t.backPage = nil
		top.screen.gesturePopped = true
		if s.OnTransitionEnd != nil {
			t.within(top.owner, func() { s.OnTransitionEnd(ScreenTransitionEvent{Closing: true}) })
		}
	}
	t.showTop(n)
	if s.OnDismiss != nil {
		t.within(top.owner, s.OnDismiss)
	}
	return true
}

// backFrom handles the back button or swipe of screen n's header: its
// stack pops it while it is on top.
func (t *Tree) backFrom(n *node) {
	stack := n.screen.stack
	if stack == nil || n.screen.popped {
		return
	}
	if screens := stack.screens(); len(screens) > 0 && screens[len(screens)-1] == n {
		t.pop(stack)
	}
}

// innerStack returns the innermost stack under host, outside nested modals, that can pop: a confined owner's only while the focus is within it, as its OnBackPress handlers (Scope.Confine).
func (t *Tree) innerStack(host *node) *node {
	var found *node
	var walk func(n *node)
	walk = func(n *node) {
		if n.deleted || (n != host && n.kind == driver.KindModal) || n.style.Display == DisplayNone {
			return
		}
		if n.isStack && len(n.screens()) >= 2 && t.focusWithin(confinement(n.owner)) {
			found = n
		}
		for _, c := range n.children {
			if c.hoist == nil {
				walk(c)
			}
		}
	}
	walk(host)
	return found
}

// headerFont leaves defaults unresolved so each native bar keeps its own font.
func headerFont(s Style) driver.Font {
	return driver.Font{
		Family:   s.FontFamily,
		Size:     s.FontSize,
		Weight:   s.FontWeight,
		Italic:   s.FontStyle == FontStyleItalic,
		Variant:  s.FontVariant &^ FontVariantNormal,
		Axes:     maps.Clone(s.FontAxes),
		Features: maps.Clone(s.FontFeatures),
	}
}
