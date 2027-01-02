//go:build ios

package ios

import (
	"maps"
	"math"
	"slices"

	"github.com/ebitengine/purego/objc"

	"github.com/nsgo-dev/nsgo/internal/driver"
	"github.com/nsgo-dev/nsgo/internal/platform/apple"
	"github.com/nsgo-dev/nsgo/internal/platform/objcblock"
	mobilelocales "github.com/nsgo-dev/nsgo/mobile/locales"
)

// Screens, sheets and the status bar, after NSH's navigation.rs. The
// stack stays the core's: a UINavigationController shows its screens
// (navstack.go), so the bar over them, its transitions and the swipe back
// are UIKit's, and a back button or a swipe reports EventBack with the
// screen's ID. A screen gives the bar a UINavigationItem with its title,
// buttons and appearance. Sheets are presented view controllers holding the
// modal's view; they report their size, and their swipes as close requests.

// navBar is a screen's system header.
type navBar struct {
	// controller is the screen's view controller, item its navigation item,
	// and hosted that its view holds the screen's native (navstack.go).
	controller, item objc.ID
	stack            *navStack
	hosted, titled   bool
	config           driver.ScreenConfig
	// follower carries the large title over the page from iOS 26, which followLargeTitle scrolls as the page scrolls, 0 for none.
	follower objc.ID
	// titleAt is how far the large title is scrolled in follower.
	titleAt driver.Points
	// backShown and backTitle are the back item the bar has, its screen's
	// own or a split's way back to a column (setSplitItems), and backLabel
	// the title the screen above gives its back button, empty for this
	// one's own.
	backShown            bool
	backTitle, backLabel string
	// left is the item of the header's Left view, button the split's
	// sidebar button the bar has beside it, and leftSet that the bar has
	// them.
	left, button    objc.ID
	edges           [2]*uiButton // the system's buttons at the bar's edges (flushHeaders)
	leftSet         bool
	styled          bool
	styledCollapsed bool
	styledScrolled  bool
	// refit: the bar's items or title view may have changed its height, so
	// layoutBar measures it again even at the same width.
	refit bool
	// collapsed: the large title went into the bar as the content
	// scrolled under it.
	collapsed bool
	// scrolledUnder: content has scrolled under a transparent header with
	// HeaderBackgroundOnScroll enabled.
	scrolledUnder bool
	// fit is the bar's height as UIKit sizes it, reported the one last told to the engine; titleWidth is the room between the bar's ends last reported for TitleView, barWidth the width the bar last laid out at, and titleWrap the NsgoTitleView currently attached to item.
	fit, reported, titleWidth driver.Points
	barWidth                  float64
	titleWrap                 objc.ID
	// reportedInsets is the last EventScreenInsets sent for this screen.
	reportedInsets driver.Edges
	insetsSet      bool
	// system is the UIKit bar button of the header's RightSystemItem,
	// systemKind, made once per kind: a new one at every change would
	// flash.
	system     objc.ID
	systemKind driver.HeaderSystemItem
	// runs are the bar buttons of RightItems, shown or not, kept so the bar keeps each in place as its views come and go.
	runs []*headerRun
	// symbols are the UIKit bar buttons of RightSymbols, shownSymbols, kept
	// in place across badge, label and symbol updates when the count matches.
	symbols          objc.ID
	symbolButtons    []objc.ID
	shownSymbols     []driver.HeaderSymbol
	shownSymbolsLang string
	// search is the screen's UISearchController when ScreenConfig.Search is set.
	searchController objc.ID
	searchBar        objc.ID
	searchHeight     driver.Points
	searchCollapsed  bool
	searchEditing    bool
	searchSyncing    bool
	searchScopes     []string
}

// headerRun is a bar button of RightItems: views side by side in one glass, or one that fills its own background and stands beside the glass.
type headerRun struct {
	surface    *surface
	item, wrap objc.ID
	views      []driver.NodeID // from the header's start
	fill       bool
}

// sheet is a modal presented as a UIKit sheet.
type sheet struct {
	controller objc.ID
	tracker    objc.ID // NsgoTouchTracker attached to the sheet modal's native view
	gone       bool    // dismissed or swiped away
	shown      bool    // EventModalShown was reported
	size       driver.Size
	insets     driver.Edges
}

// titleWrapState connects an NsgoTitleView wrapper to its header view and screen.
type titleWrapState struct {
	view   *view
	screen *view
	fills  bool
	size   driver.Size
}

var (
	classSearchDelegate, classSheet, classTitleView objc.Class
	classHeaderView, classHeaderRun                 objc.Class
	headerRuns                                      = map[objc.ID]*headerRun{} // by wrap
	searchDelegate                                  objc.ID                    // one delegate for every search bar
	defaultBarAppearance                            objc.ID                    // shared default UINavigationBarAppearance
	searchBars                                      = map[objc.ID]*view{}
	sheets                                          = map[objc.ID]*view{}
	titleWraps                                      = map[objc.ID]*titleWrapState{}
	stillScroll                                     objc.ID // stands in for every screen's scroll view
	selHeaderItem                                   = sel("nsgoHeaderItem:")
)

// UIInterfaceOrientationMask of each core orientation.
var orientationMasks = map[driver.Orientation]uint{
	driver.OrientationPortrait: 1 << 1, driver.OrientationPortraitUpsideDown: 1 << 2,
	driver.OrientationLandscapeLeft: 1 << 4, driver.OrientationLandscapeRight: 1 << 3,
}

func registerNav() {
	registerNavStack()
	classSearchDelegate = register("NsgoSearchDelegate", apple.Class("NSObject"),
		[]*objc.Protocol{objc.GetProtocol("UISearchBarDelegate")}, []objc.MethodDef{
			{Cmd: sel("searchBar:textDidChange:"), Fn: func(_ objc.ID, _ objc.SEL, bar, text objc.ID) {
				v := searchBars[bar]
				if v == nil || v.bar == nil || v.bar.searchSyncing {
					return
				}
				v.surface.engine.Dispatch(driver.Event{
					Kind:  driver.EventScreenSearch,
					ID:    v.id,
					Index: driver.ScreenSearchChange,
					Text:  apple.GoString(text),
				})
			}},
			{Cmd: sel("searchBarSearchButtonClicked:"), Fn: func(_ objc.ID, _ objc.SEL, bar objc.ID) {
				v := searchBars[bar]
				if v == nil || v.bar == nil {
					return
				}
				q := apple.GoString(bar.Send(sel("text")))
				bar.Send(sel("resignFirstResponder"))
				v.surface.engine.Dispatch(driver.Event{
					Kind:  driver.EventScreenSearch,
					ID:    v.id,
					Index: driver.ScreenSearchSubmit,
					Text:  q,
				})
			}},
			{Cmd: sel("searchBarCancelButtonClicked:"), Fn: func(_ objc.ID, _ objc.SEL, bar objc.ID) {
				v := searchBars[bar]
				if v == nil || v.bar == nil {
					return
				}
				b := v.bar
				b.searchSyncing = true
				bar.Send(sel("setText:"), apple.NSString(""))
				b.searchSyncing = false
				b.searchEditing = false
				bar.Send(sel("resignFirstResponder"))
				v.surface.engine.Dispatch(driver.Event{
					Kind:  driver.EventScreenSearch,
					ID:    v.id,
					Index: driver.ScreenSearchCancel,
				})
			}},
			{Cmd: sel("searchBar:selectedScopeButtonIndexDidChange:"), Fn: func(_ objc.ID, _ objc.SEL, bar objc.ID, idx int) {
				v := searchBars[bar]
				if v == nil || v.bar == nil || v.bar.searchSyncing {
					return
				}
				v.surface.engine.Dispatch(driver.Event{
					Kind:  driver.EventScreenSearch,
					ID:    v.id,
					Index: driver.ScreenSearchScope,
					Count: uint32(idx),
				})
			}},
			{Cmd: sel("searchBarTextDidBeginEditing:"), Fn: func(_ objc.ID, _ objc.SEL, bar objc.ID) {
				v := searchBars[bar]
				if v == nil || v.bar == nil {
					return
				}
				v.bar.searchEditing = true
			}},
			{Cmd: sel("searchBarTextDidEndEditing:"), Fn: func(_ objc.ID, _ objc.SEL, bar objc.ID) {
				v := searchBars[bar]
				if v == nil || v.bar == nil {
					return
				}
				v.bar.searchEditing = false
			}},
		})
	searchDelegate = objc.ID(classSearchDelegate).Send(selNew)
	classTitleView = register("NsgoTitleView", apple.Class("UIView"), nil, []objc.MethodDef{
		{Cmd: sel("intrinsicContentSize"), Fn: func(self objc.ID, _ objc.SEL) apple.CGSize {
			tw := titleWraps[self]
			if tw == nil || tw.view == nil {
				return apple.CGSize{}
			}
			var barWidth float64
			if tw.screen != nil && tw.screen.bar != nil {
				barWidth = tw.screen.bar.barWidth
			}
			w, h := titleWrapIntrinsicSize(tw.view.frame.Size, barWidth, tw.fills)
			return apple.CGSize{Width: w, Height: h}
		}},
		{Cmd: sel("sizeThatFits:"), Fn: func(self objc.ID, _ objc.SEL, size apple.CGSize) apple.CGSize {
			tw := titleWraps[self]
			if tw == nil || tw.view == nil {
				return apple.CGSize{}
			}
			var barWidth float64
			if tw.screen != nil && tw.screen.bar != nil {
				barWidth = tw.screen.bar.barWidth
			}
			w, h := titleWrapFitSize(tw.view.frame.Size, size.Width, barWidth, tw.fills)
			return apple.CGSize{Width: w, Height: h}
		}},
		{Cmd: sel("layoutSubviews"), Fn: func(self objc.ID, cmd objc.SEL) {
			apple.Super(self, cmd)
			tw := titleWraps[self]
			if tw == nil || tw.view == nil || tw.screen == nil || tw.screen.bar == nil {
				return
			}
			bw := objc.Send[apple.CGRect](self, selBounds).Size.Width
			if w, ok := reportedTitleWidth(bw, tw.view.frame.Size.Width, tw.screen.surface.env.PixelRatio, tw.fills); ok {
				tw.screen.surface.reportTitleWidth(tw.screen, w)
			}
		}},
	})
	classHeaderView = register("NsgoHeaderView", apple.Class("UIView"), nil, []objc.MethodDef{
		// The bar's glass leaves an item 36 of its 44 points, and centers a wrap cut to them. The core keeps the header view at its own height and at the wrap's origin, so the wrap moves its bounds until the middles meet.
		{Cmd: sel("layoutSubviews"), Fn: func(self objc.ID, cmd objc.SEL) {
			apple.Super(self, cmd)
			native := self.Send(sel("subviews")).Send(sel("firstObject"))
			if native == 0 {
				return
			}
			b := objc.Send[apple.CGRect](self, selBounds)
			y := (objc.Send[apple.CGRect](native, selBounds).Size.Height - b.Size.Height) / 2
			if y != b.Origin.Y {
				b.Origin.Y = y
				self.Send(sel("setBounds:"), b)
			}
		}},
	})
	classHeaderRun = register("NsgoHeaderRun", apple.Class("UIView"), nil, []objc.MethodDef{
		{Cmd: sel("layoutSubviews"), Fn: func(self objc.ID, cmd objc.SEL) {
			apple.Super(self, cmd)
			if r := headerRuns[self]; r != nil {
				r.layout()
			}
		}},
	})
	classSheet = register("NsgoSheetController", apple.Class("UIViewController"),
		[]*objc.Protocol{objc.GetProtocol("UIAdaptivePresentationControllerDelegate")}, append(keyCommandMethods(), []objc.MethodDef{
			{Cmd: sel("viewDidLayoutSubviews"), Fn: func(self objc.ID, cmd objc.SEL) {
				apple.Super(self, cmd)
				if v := sheets[self]; v != nil {
					v.surface.sheetLaidOut(v)
				}
			}},
			{Cmd: sel("supportedInterfaceOrientations"), Fn: func(self objc.ID, cmd objc.SEL) uint {
				if v := sheets[self]; v != nil {
					if m := v.surface.orientations(); m != 0 {
						return m
					}
				}
				return apple.SendSuper[uint](self, cmd)
			}},
			{Cmd: sel("preferredScreenEdgesDeferringSystemGestures"), Fn: func(self objc.ID, _ objc.SEL) uint {
				if v := sheets[self]; v != nil {
					return uint(v.surface.gestureEdges)
				}
				return 0
			}},
			{Cmd: sel("preferredStatusBarStyle"), Fn: func(self objc.ID, _ objc.SEL) int {
				if v := sheets[self]; v != nil {
					return v.surface.statusBar
				}
				return 0
			}},
			{Cmd: sel("prefersStatusBarHidden"), Fn: func(self objc.ID, _ objc.SEL) bool {
				v := sheets[self]
				return v != nil && v.surface.hideBar
			}},
			{Cmd: sel("prefersHomeIndicatorAutoHidden"), Fn: func(self objc.ID, _ objc.SEL) bool {
				v := sheets[self]
				return v != nil && v.surface.hideHome
			}},
			{Cmd: sel("preferredStatusBarUpdateAnimation"), Fn: func(self objc.ID, _ objc.SEL) int {
				if v := sheets[self]; v != nil {
					return v.surface.barAnimation()
				}
				return 0
			}},
			{Cmd: sel("presentationControllerDidDismiss:"), Fn: func(self objc.ID, _ objc.SEL, _ objc.ID) {
				if v := sheets[self]; v != nil && v.sheet != nil {
					v.sheet.gone = true
					v.modalDismissed = true
					s := v.surface
					s.sheetOrder = slices.DeleteFunc(s.sheetOrder, func(o *view) bool { return o == v })
					s.engine.Dispatch(driver.Event{Kind: driver.EventRequestClose, ID: v.id, Text: "swipe", Finished: true})
					s.engine.Dispatch(driver.Event{Kind: driver.EventModalDismissed, ID: v.id})
					s.updateOrientations()
					s.stepSheets()
				}
			}},
			{Cmd: sel("presentationControllerDidAttemptToDismiss:"), Fn: func(self objc.ID, _ objc.SEL, _ objc.ID) {
				if v := sheets[self]; v != nil && v.surface.fingers.blockedSheet != v {
					v.surface.engine.Dispatch(driver.Event{Kind: driver.EventRequestClose, ID: v.id, Text: "swipe"})
				}
			}},
		}...))
}

// navMethods are the views' methods for a screen's header buttons and safe area.
func navMethods() []objc.MethodDef {
	return []objc.MethodDef{
		{Cmd: selHeaderItem, Fn: headerItemPressed},
		{Cmd: sel("safeAreaInsetsDidChange"), Fn: func(self objc.ID, cmd objc.SEL) {
			apple.Super(self, cmd)
			if v := views[self]; v != nil && v.container != self {
				if v.bar != nil {
					v.surface.reportScreenInsets(v)
				}
				if self == v.surface.native {
					v.surface.layoutChanged()
				}
			}
		}},
	}
}

// headerHeights measures a navigation bar on this device, as NSH does: its height, and with a large title the 52-point row large titles add. An Apple TV's bar is measured at the screen's width, and as tvOS draws no large titles, a large title's header is as tall as the bar.
func headerHeights() [2]driver.Points {
	width := 390.0
	if onTV() {
		width = objc.Send[apple.CGRect](objc.ID(apple.Class("UIScreen")).Send(sel("mainScreen")), selBounds).Size.Width
	}
	bar := objc.ID(apple.Class("UINavigationBar")).Send(selNew)
	h := objc.Send[apple.CGSize](bar, sel("sizeThatFits:"), apple.CGSize{Width: width}).Height
	bar.Send(selRelease)
	if h <= 0 {
		h = 44
	}
	if onTV() {
		return [2]driver.Points{driver.Points(h), driver.Points(h)}
	}
	return [2]driver.Points{driver.Points(h), driver.Points(h + 52)}
}

// newNavBar makes screen v's controller and its navigation item.
func (s *surface) newNavBar(v *view) *navBar {
	b := &navBar{}
	b.controller = objc.ID(classScreenController).Send(selNew)
	screenControllers[b.controller] = v
	// The screen fills the stack, as the core lays it out clear of the bar.
	b.controller.Send(sel("setExtendedLayoutIncludesOpaqueBars:"), true)
	b.item = b.controller.Send(sel("navigationItem"))
	if !onTV() {
		b.item.Send(sel("setLeftItemsSupplementBackButton:"), true)
		// UIKit would find the page's scroll view and size a large title after
		// it, which followLargeTitle does by the core's insets: it gets one
		// that never scrolls.
		if stillScroll == 0 {
			stillScroll = objc.ID(apple.Class("UIScrollView")).Send(selNew)
		}
		const top = 1
		b.controller.Send(sel("setContentScrollView:forEdge:"), stillScroll, uint(top))
	}
	return b
}

// configureScreen applies screen v's header.
func (s *surface) configureScreen(v *view, c *driver.ScreenConfig) {
	b := v.bar
	if b == nil {
		b = s.newNavBar(v)
		v.bar = b
		if c.LargeTitle && hasGlass() && !onTV() {
			b.carryTitle()
		}
		// Core already lays out a new screen using s.headers[0]/[1]; only
		// dispatch EventScreenHeader if UIKit's measured bar height differs.
		if c.LargeTitle {
			b.reported = s.headers[1]
		} else {
			b.reported = s.headers[0]
		}
		if parent := views[v.native.Send(selSuperview)]; parent != nil {
			s.joinStack(v, parent, nil, 0)
		}
	}
	old := b.config
	b.config = *c
	if !b.titled || old.Title != c.Title {
		b.titled = true
		b.item.Send(sel("setTitle:"), apple.NSString(c.Title))
	}
	b.item.Send(sel("setHidesBackButton:"), c.BackHidden)
	if !c.LargeTitle {
		b.collapsed = false
	}
	if !c.HeaderTransparent || !c.HeaderBackgroundOnScroll {
		b.scrolledUnder = false
	}
	s.showLargeTitle(b)
	s.setLeftItem(v)
	switch {
	case len(c.RightSymbols) > 0:
		b.item.Send(sel("setRightBarButtonItems:"), s.symbolItems(v, c))
	case len(c.RightItems) > 0:
		s.setRunItems(v, false)
	default:
		b.item.Send(sel("setRightBarButtonItem:"), s.rightItem(v, c))
	}
	b.barWidth = objc.Send[apple.CGRect](v.native, selBounds).Size.Width
	wrap := s.titleWrap(v, c.TitleView, c.TitleFills)
	if b.titleWrap != wrap {
		if oldTw := titleWraps[b.titleWrap]; oldTw != nil && oldTw.screen == v {
			oldTw.screen = nil
		}
		b.titleWrap = wrap
		b.titleWidth = 0
		b.item.Send(sel("setTitleView:"), wrap)
	}
	s.setSplitItems(v, false)
	if st := b.stack; st != nil {
		st.titleBacks()
		if s.embedded {
			// The items and title view set above may have made views UIKit gives
			// no direction to, as an embedded surface sets no appearance proxy.
			s.directTree(st.bar)
		}
		if st.shown == v && !st.moving {
			st.dress(v, false)
		}
	}
	if !b.styled || b.styledCollapsed != b.collapsed || b.styledScrolled != b.scrolledUnder || barStyleChanged(old, *c) {
		s.styleBar(b, c)
	}
	s.configureSearch(v, c)
	b.refit = true
	s.layoutBar(v)
}

// setSplitItems sets screen v's back item and leading items: its own, or
// in a split's column the way back to the column before and the sidebar
// button (split.go), fading and morphing them in place if animated.
func (s *surface) setSplitItems(v *view, animated bool) {
	b := v.bar
	c := &b.config
	back, title := c.CanGoBack, c.BackTitle
	if !back {
		if t, ok := s.splitBack(v); ok {
			back, title = true, t
		}
	}
	if b.backShown != back || (back && b.backTitle != title) {
		b.backShown, b.backTitle = back, title
		if st := b.stack; st != nil && !c.CanGoBack && st.shown != nil {
			// The way back to a column is a controller under the first screen.
			st.titleBacks()
			if !s.inBatch {
				st.sync()
			} else {
				s.touchStack(st)
			}
		}
	}
	button := s.splitButton(v)
	if b.leftSet && b.button == button {
		return
	}
	b.leftSet, b.button = true, button
	array := objc.ID(apple.Class("NSMutableArray")).Send(selNew)
	for _, it := range []objc.ID{button, b.left} {
		if it != 0 {
			array.Send(sel("addObject:"), it)
		}
	}
	b.item.Send(sel("setLeftBarButtonItems:animated:"), array, animated)
	array.Send(selRelease)
}

// setLeftItem takes screen v's Left view for setSplitItems to show.
func (s *surface) setLeftItem(v *view) {
	b := v.bar
	b.left, b.leftSet = s.barItem(v, b.config.Left), false
}

// flushHeaders has a text button of the system's at the bar's edge in each header view of s that changed leave out the room it keeps on that side, so that its text stands at the bar's margin as the system's own bar buttons and the large title do. The bar's glass needs the room. The batch's frames are set by then.
func (s *surface) flushHeaders() {
	for h := range s.headersMoved {
		delete(s.headersMoved, h)
		v := h.header
		if s.viewOf(h.id) != h || v == nil || v.bar == nil || s.viewOf(v.id) != v {
			continue
		}
		c, edge := &v.bar.config, 1
		switch n := len(c.RightItems); {
		case h.id == c.Left:
			edge = 0
		case n > 0 && h.id != c.RightItems[n-1].View || n == 0 && h.id != c.Right:
			continue
		}
		was, now := v.bar.edges[edge], s.buttonAtEdge(h, edge)
		if now == was {
			continue
		}
		v.bar.edges[edge] = now
		for _, b := range []*uiButton{was, now} {
			if b != nil && uiButtons[b.view] == b {
				b.barEdge[edge] = b == now
				b.applyProps()
			}
		}
	}
}

// headerMoved has flushHeaders look at header view h, which came or has a new size.
func (s *surface) headerMoved(h *view) {
	if onTV() || !classicTabBar() {
		return
	}
	if s.headersMoved == nil {
		s.headersMoved = map[*view]struct{}{}
	}
	s.headersMoved[h] = struct{}{}
}

// buttonAtEdge returns the system's button that starts where h does, or ends there for edge 1, nil when there is none.
func (s *surface) buttonAtEdge(h *view, edge int) *uiButton {
	left := (edge == 0) != s.rtl
	for native, b := range uiButtons {
		if b.s != s || !objc.Send[bool](native, selIsDescendant, h.native) {
			continue
		}
		at := objc.Send[apple.CGRect](native, sel("convertRect:toView:"), objc.Send[apple.CGRect](native, selBounds), h.native)
		if left && at.Origin.X < 1 || !left && at.Origin.X+at.Size.Width > float64(h.frame.Size.Width)-1 {
			return b
		}
	}
	return nil
}

// headerSized follows header view h, one of a screen's Left and Right, as it
// gets content or loses its last, with which its item comes and goes.
func (s *surface) headerSized(h *view) {
	v := h.header
	if v == nil || v.bar == nil || int(v.id) >= len(s.views) || s.views[v.id] != v {
		return
	}
	b := v.bar
	st := b.stack
	animated := st != nil && st.shown == v && !st.moving && st.holder.Send(sel("window")) != 0
	switch {
	case h.id == b.config.Left:
		s.setLeftItem(v)
		s.setSplitItems(v, animated)
	case slices.ContainsFunc(b.config.RightItems, func(it driver.HeaderItem) bool { return it.View == h.id }):
		s.setRunItems(v, animated)
	case h.id == b.config.Right:
		if len(b.config.RightSymbols) > 0 {
			return
		}
		b.item.Send(sel("setRightBarButtonItem:animated:"), s.rightItem(v, &b.config), animated)
	default:
		return
	}
	b.refit = true
	s.layoutBar(v)
}

// configureSearch attaches, updates, or tears down screen v's
// UISearchController, whose field the navigation bar shows under its title.
func (s *surface) configureSearch(v *view, c *driver.ScreenConfig) {
	b := v.bar
	if onTV() || c.Search == nil {
		s.clearSearch(v)
		return
	}
	sc := c.Search
	if b.searchController == 0 {
		ctrl := objc.ID(apple.Class("UISearchController")).Send(selAlloc).Send(sel("initWithSearchResultsController:"), objc.ID(0))
		ctrl.Send(sel("setObscuresBackgroundDuringPresentation:"), false)
		ctrl.Send(sel("setHidesNavigationBarDuringPresentation:"), false)
		bar := ctrl.Send(sel("searchBar"))
		bar.Send(sel("setDelegate:"), searchDelegate)
		const minimalStyle = 2
		bar.Send(sel("setSearchBarStyle:"), minimalStyle)
		// Under the title, where the core leaves it room: UIKit would place it
		// by device, such as at the bottom of an iPhone, or hide it as a
		// scroll view it follows scrolls.
		b.item.Send(sel("setHidesSearchBarWhenScrolling:"), false)
		if place := sel("setPreferredSearchBarPlacement:"); objc.Send[bool](b.item, sel("respondsToSelector:"), place) {
			const stacked = 2
			b.item.Send(place, stacked)
		}
		b.controller.Send(sel("setDefinesPresentationContext:"), true)
		s.directTree(bar)
		searchBars[bar] = v
		b.searchController = ctrl
		b.searchBar = bar
	}
	if !sc.HideWhenScrolling {
		b.searchCollapsed = false
	}
	bar := b.searchBar
	bar.Send(sel("setPlaceholder:"), apple.NSString(sc.Placeholder))
	bar.Send(sel("setAccessibilityIdentifier:"), apple.NSString(sc.TestID))
	tint := objc.ID(0)
	if c.TintColor != 0 {
		tint = uiColor(c.TintColor)
	}
	bar.Send(sel("setTintColor:"), tint)
	if apple.GoString(bar.Send(sel("text"))) != sc.Text {
		b.searchSyncing = true
		bar.Send(sel("setText:"), apple.NSString(sc.Text))
		b.searchSyncing = false
	}
	if !slices.Equal(b.searchScopes, sc.Scopes) {
		b.searchScopes = slices.Clone(sc.Scopes)
		if len(sc.Scopes) == 0 {
			bar.Send(sel("setShowsScopeBar:"), false)
			bar.Send(sel("setScopeButtonTitles:"), objc.ID(0))
		} else {
			arr := objc.ID(apple.Class("NSMutableArray")).Send(selNew)
			for _, title := range sc.Scopes {
				arr.Send(sel("addObject:"), apple.NSString(title))
			}
			bar.Send(sel("setScopeButtonTitles:"), arr)
			bar.Send(sel("setShowsScopeBar:"), true)
			arr.Send(selRelease)
		}
	}
	if idx := clampSearchScope(sc.SelectedScope, sc.Scopes); idx >= 0 {
		if objc.Send[int](bar, sel("selectedScopeButtonIndex")) != idx {
			b.searchSyncing = true
			bar.Send(sel("setSelectedScopeButtonIndex:"), idx)
			b.searchSyncing = false
		}
	}
	b.showSearch()
}

// showSearch has the item show the search field unless it collapsed.
func (b *navBar) showSearch() {
	want := b.searchController
	if b.searchCollapsed {
		want = 0
	}
	if !onTV() && b.item.Send(sel("searchController")) != want {
		b.item.Send(sel("setSearchController:"), want)
	}
}

// clearSearch detaches and releases screen v's UISearchController, if any.
func (s *surface) clearSearch(v *view) {
	b := v.bar
	if b == nil || b.searchController == 0 {
		return
	}
	if b.searchBar != 0 {
		delete(searchBars, b.searchBar)
		b.searchBar.Send(sel("setDelegate:"), objc.ID(0))
		if !s.leaves(v.native) {
			b.item.Send(sel("setSearchController:"), objc.ID(0))
		}
		b.searchBar = 0
	}
	b.searchController.Send(selRelease)
	b.searchController = 0
	b.searchHeight = 0
	b.searchCollapsed = false
	b.searchEditing = false
	b.searchScopes = nil
}

func fontEqual(a, b driver.Font) bool {
	return a.Family == b.Family &&
		a.Language == b.Language &&
		a.Size == b.Size &&
		a.Weight == b.Weight &&
		a.Italic == b.Italic &&
		a.Variant == b.Variant &&
		maps.Equal(a.Axes, b.Axes) &&
		maps.Equal(a.Features, b.Features)
}

func fontIsZero(f driver.Font) bool {
	return f.Family == "" &&
		f.Language == "" &&
		f.Size == 0 &&
		f.Weight == 0 &&
		!f.Italic &&
		f.Variant == 0 &&
		len(f.Axes) == 0 &&
		len(f.Features) == 0
}

func barStyleChanged(a, b driver.ScreenConfig) bool {
	return a.TintColor != b.TintColor ||
		a.HeaderTransparent != b.HeaderTransparent ||
		a.HeaderBackgroundOnScroll != b.HeaderBackgroundOnScroll ||
		a.LargeTitle != b.LargeTitle ||
		a.Background != b.Background ||
		a.TitleColor != b.TitleColor ||
		!fontEqual(a.TitleFont, b.TitleFont) ||
		!fontEqual(a.LargeTitleFont, b.LargeTitleFont)
}

// styleBar sets the item's appearance from the header's colors, UIKit's
// own where they are unset, as NSH's header_appearance. A large title has
// no background until it collapses, as under a navigation controller.
func (s *surface) styleBar(b *navBar, c *driver.ScreenConfig) {
	b.styled = true
	b.styledCollapsed = b.collapsed
	b.styledScrolled = b.scrolledUnder
	tint := objc.ID(0)
	if c.TintColor != 0 {
		tint = uiColor(c.TintColor)
	}
	if onTV() {
		// The bar's title attributes stand in for an appearance (dress).
		return
	}
	transparent := c.HeaderTransparent && !(c.HeaderBackgroundOnScroll && b.scrolledUnder)
	if !transparent && !(c.LargeTitle && !b.collapsed) && c.Background == 0 && c.TitleColor == 0 && fontIsZero(c.TitleFont) && fontIsZero(c.LargeTitleFont) && c.TintColor == 0 {
		if defaultBarAppearance == 0 {
			const systemChromeMaterial = 10
			defaultBarAppearance = objc.ID(apple.Class("UINavigationBarAppearance")).Send(selNew)
			defaultBarAppearance.Send(sel("configureWithDefaultBackground"))
			defaultBarAppearance.Send(sel("setBackgroundEffect:"), objc.ID(apple.Class("UIBlurEffect")).Send(sel("effectWithStyle:"), systemChromeMaterial))
		}
		b.item.Send(sel("setStandardAppearance:"), defaultBarAppearance)
		b.item.Send(sel("setScrollEdgeAppearance:"), defaultBarAppearance)
		b.item.Send(sel("setCompactAppearance:"), defaultBarAppearance)
		return
	}
	a := objc.ID(apple.Class("UINavigationBarAppearance")).Send(selNew)
	switch {
	case transparent, c.LargeTitle && !b.collapsed:
		a.Send(sel("configureWithTransparentBackground"))
	case c.Background != 0:
		a.Send(sel("configureWithOpaqueBackground"))
		a.Send(sel("setBackgroundColor:"), uiColor(c.Background))
	default:
		// From iOS 26 the default background has no blur of its own.
		const systemChromeMaterial = 10
		a.Send(sel("configureWithDefaultBackground"))
		a.Send(sel("setBackgroundEffect:"), objc.ID(apple.Class("UIBlurEffect")).Send(sel("effectWithStyle:"), systemChromeMaterial))
	}
	if attrs := headerTitleAttributes(c.TitleColor, c.TitleFont, false); attrs != 0 {
		a.Send(sel("setTitleTextAttributes:"), attrs)
	}
	if attrs := headerTitleAttributes(c.TitleColor, c.LargeTitleFont, true); attrs != 0 {
		a.Send(sel("setLargeTitleTextAttributes:"), attrs)
	}
	if c.TintColor != 0 {
		// The back button's title takes the tint only through the
		// appearance's button styles.
		key := apple.Global(uikitPath, "NSForegroundColorAttributeName")
		attrs := objc.ID(apple.Class("NSDictionary")).Send(sel("dictionaryWithObject:forKey:"), tint, key)
		for _, part := range []string{"buttonAppearance", "backButtonAppearance"} {
			a.Send(sel(part)).Send(sel("normal")).Send(sel("setTitleTextAttributes:"), attrs)
		}
	}
	b.item.Send(sel("setStandardAppearance:"), a)
	b.item.Send(sel("setScrollEdgeAppearance:"), a)
	b.item.Send(sel("setCompactAppearance:"), a)
	a.Send(selRelease)
}

// carryTitle has UIKit draw the screen's large title in a scroll view over the page. From iOS 26 UIKit moves the large title from the bar into the scroll view it follows, where it scrolls as content does. The page's own cannot be that one: UIKit would lay it out by its safe area, and the core lays it out by the header's height. This one takes no touches and only holds the title.
func (b *navBar) carryTitle() {
	const top, never, flexibleSize = 1, 2, 2 | 16
	host := b.host()
	f := objc.ID(apple.Class("UIScrollView")).Send(selNew)
	f.Send(sel("setContentInsetAdjustmentBehavior:"), never)
	f.Send(sel("setUserInteractionEnabled:"), false)
	f.Send(sel("setShowsVerticalScrollIndicator:"), false)
	// A status bar's tap scrolls to the top only where one scroll view takes it.
	f.Send(sel("setScrollsToTop:"), false)
	f.Send(sel("setAutoresizingMask:"), uint(flexibleSize))
	f.Send(selSetFrame, objc.Send[apple.CGRect](host, selBounds))
	host.Send(selAddSubview, f)
	b.controller.Send(sel("setContentScrollView:forEdge:"), f, uint(top))
	f.Send(selRelease)
	b.follower = f
}

// titleRow is how far the page scrolls until the large title of bar b left with it, 0 when the title does not scroll with the page: before iOS 26, and with a search field, whose row under the title only the bar moves.
func (s *surface) titleRow(b *navBar) driver.Points {
	if b.follower == 0 || !b.config.LargeTitle || b.searchBar != 0 {
		return 0
	}
	return s.headers[1] - s.headers[0]
}

// moveTitle scrolls bar b's large title as far as the page around sv. A page that refreshes when pulled shows its indicator right under the title, which therefore stays.
func (s *surface) moveTitle(b *navBar, sv *view, scrolled, row driver.Points) {
	if sv.sc.config.Refreshable {
		scrolled = max(scrolled, 0)
	}
	// UIKit collapses the bar by itself once the whole row left, and then opens it again only past the top. followLargeTitle does both.
	b.titleAt = min(scrolled, row-1)
	b.placeTitle()
}

// placeTitle keeps the large title where the page has it, as UIKit scrolls it back to its start when its screen shows again.
func (b *navBar) placeTitle() {
	if b.follower == 0 {
		return
	}
	if at := (apple.CGPoint{Y: float64(b.titleAt)}); objc.Send[apple.CGPoint](b.follower, selContentOffset) != at {
		b.follower.Send(sel("setContentOffset:"), at)
	}
}

// openBar has bar b make room for its large title again while the title is still partly scrolled away. UIKit does so only for a page pulled past its top, which the title's scroll view is for as long as the bar lays out.
func (s *surface) openBar(b *navBar) {
	b.follower.Send(sel("setContentOffset:"), apple.CGPoint{Y: -1})
	s.showLargeTitle(b)
	b.stack.bar.Send(sel("sizeToFit"))
	b.stack.nav.Send(sel("view")).Send(sel("layoutIfNeeded"))
	b.placeTitle()
}

// settleTitle keeps a drag that ends at to from resting with half a large title: it goes on to the nearer end of the title's row, as UIKit's own do.
func (v *view) settleTitle(to *apple.CGPoint) {
	if v.sc.config.HeaderInset <= 0 || v.sc.config.Horizontal || v.sc.room > 0 {
		return
	}
	screen := v.screenAround()
	if screen == nil {
		return
	}
	row := v.surface.titleRow(screen.bar)
	start := -float64(v.sc.config.Behavior.ContentInset.Top)
	end := objc.Send[apple.CGSize](v.native, sel("contentSize")).Height + objc.Send[edgeInsets](v.native, sel("contentInset")).Bottom - objc.Send[apple.CGRect](v.native, selBounds).Size.Height
	to.Y = start + float64(settledTitle(driver.Points(to.Y-start), row, driver.Points(end-start)))
}

// showLargeTitle sets whether bar b shows its large title.
func (s *surface) showLargeTitle(b *navBar) {
	const always, never = 1, 2
	large := b.config.LargeTitle && !b.collapsed
	mode := never
	if large {
		mode = always
	}
	if !onTV() {
		b.item.Send(sel("setLargeTitleDisplayMode:"), mode)
	}
}

// layoutBar has the bar at the bottom of screen v's header area while v
// shows: the part above it is the status bar, which the bar's background
// reaches under. It tells the engine the bar's height as UIKit sizes it,
// with its items and title view.
func (s *surface) layoutBar(v *view) {
	b := v.bar
	w := objc.Send[apple.CGRect](v.native, selBounds).Size.Width
	widthChanged := w != b.barWidth
	if widthChanged {
		b.barWidth = w
		if tw := titleWraps[b.titleWrap]; tw != nil {
			if tw.fills {
				b.titleWrap.Send(sel("invalidateIntrinsicContentSize"))
			} else {
				b.titleWidth = 0
			}
		}
	}
	st := b.stack
	// The bar measures the items of the screen it shows.
	onBar := st != nil && w > 0 && st.bar.Send(sel("topItem")) == b.item
	searches := b.searchBar != 0 && !b.searchCollapsed
	if onBar && (searches || !b.config.LargeTitle) && !b.config.HeaderHidden && (b.fit == 0 || widthChanged || b.refit) {
		b.refit = false
		if fit := objc.Send[apple.CGSize](st.bar, sel("sizeThatFits:"), apple.CGSize{Width: w}); fit.Height > 0 {
			height := driver.Points(fit.Height)
			if searches {
				// The field's own row is the rest of the bar's height.
				st.bar.Send(sel("layoutIfNeeded"))
				if objc.Send[bool](b.searchBar, selIsDescendant, st.bar) {
					b.searchHeight = driver.Points(objc.Send[apple.CGRect](b.searchBar, selBounds).Size.Height)
				}
				height -= searchExpandedHeight(true, false, b.searchHeight)
			}
			b.fit = height
		}
	}
	b.placeTitle()
	top := s.barTop(v)
	if onBar {
		st.placeBar(v, float64(top), float64(s.shownBar(v)))
	}
	if bar := s.expandedBar(v); !b.config.HeaderHidden && bar != b.reported {
		b.reported = bar
		s.engine.Dispatch(driver.Event{Kind: driver.EventScreenHeader, ID: v.id, Value: float32(bar)})
	}
	s.reportScreenInsets(v)
}

// reportScreenInsets reports EventScreenInsets for screen v from UIKit's safeAreaInsets and the measured header bar when they change.
func (s *surface) reportScreenInsets(v *view) {
	b := v.bar
	if b == nil || v.viewStyle().Hidden || v.native.Send(sel("window")) == 0 {
		return
	}
	bounds := objc.Send[apple.CGRect](v.native, selBounds)
	if bounds.Size.Width <= 0 || bounds.Size.Height <= 0 {
		return
	}
	// The controller's own, as the bar is no part of the system's.
	in, extra := objc.Send[edgeInsets](v.native, sel("safeAreaInsets")), 0.0
	if st := b.stack; st != nil {
		in, extra = objc.Send[edgeInsets](st.nav.Send(sel("view")), sel("safeAreaInsets")), st.extraTop
	}
	in.Top -= extra
	got := driver.Edges{
		Top:    driver.Points(in.Top),
		Right:  driver.Points(in.Right),
		Bottom: driver.Points(in.Bottom),
		Left:   driver.Points(in.Left),
	}
	if !b.config.HeaderHidden {
		if b.config.HeaderTransparent {
			got.Top += s.expandedBar(v)
		} else {
			got.Top = 0
		}
	}
	if b.insetsSet && got == b.reportedInsets {
		return
	}
	b.insetsSet = true
	b.reportedInsets = got
	s.engine.Dispatch(driver.Event{Kind: driver.EventScreenInsets, ID: v.id, Insets: got})
}

// reportTitleWidth tells the engine the width UIKit left for screen v's TitleView between its bar's leading and trailing items.
func (s *surface) reportTitleWidth(v *view, width driver.Points) {
	b := v.bar
	if b == nil || b.config.HeaderHidden || width <= 0 || width == b.titleWidth {
		return
	}
	b.titleWidth = width
	s.engine.Dispatch(driver.Event{
		Kind:  driver.EventScreenHeader,
		ID:    v.id,
		Value: float32(s.expandedBar(v)),
		Size:  driver.Size{Width: width},
	})
}

// expandedBar is screen v's bar's height with its large title and search bar shown, and what UIKit leaves above it.
func (s *surface) expandedBar(v *view) driver.Points {
	var h driver.Points
	switch {
	case v.bar.config.LargeTitle:
		h = s.headers[1]
	case v.bar.fit > 0:
		h = v.bar.fit
	default:
		h = s.headers[0]
	}
	if v.bar.searchBar != 0 {
		h += searchExpandedHeight(true, v.bar.config.HeaderHidden, v.bar.searchHeight)
	}
	if st := v.bar.stack; st != nil {
		h += st.drop
		if v.bar.config.LargeTitle {
			h += st.taller
		}
	}
	return h
}

// screenAround is the screen with a header that v is in, or nil.
func (v *view) screenAround() *view {
	for n := v.native.Send(selSuperview); n != 0; n = n.Send(selSuperview) {
		if up := views[n]; up != nil && up.bar != nil {
			return up
		}
	}
	return nil
}

// headerOver is how far the system header covers the top of scroll view v
// now: less than its HeaderInset, which keeps the room of an expanded
// header, while the large title or the search bar is collapsed.
func (v *view) headerOver() driver.Points {
	over := v.sc.config.HeaderInset
	if over <= 0 {
		return 0
	}
	screen := v.screenAround()
	if screen == nil {
		return over
	}
	return max(over-max(v.surface.expandedBar(screen)-v.surface.shownBar(screen), 0), 0)
}

// shownBar is expandedBar with the large title and the search bar as they
// are now, collapsed or not.
func (s *surface) shownBar(v *view) driver.Points {
	b := v.bar
	h := s.barHeight(v)
	if b.searchBar != 0 && !b.searchCollapsed {
		h += searchExpandedHeight(true, b.config.HeaderHidden, b.searchHeight)
	}
	if b.stack != nil {
		h += b.stack.drop
		if b.config.LargeTitle {
			h += b.stack.taller
		}
	}
	return h
}

// barHeight is screen v's navigation bar's own height now (excluding the
// search bar placed beneath it), barTop how much of the status bar is above it.
func (s *surface) barHeight(v *view) driver.Points {
	if v.bar.collapsed {
		return s.headers[0]
	}
	switch {
	case v.bar.config.LargeTitle:
		return s.headers[1]
	case v.bar.fit > 0:
		return v.bar.fit
	}
	return s.headers[0]
}

func (s *surface) barTop(v *view) driver.Points {
	return max(v.bar.config.HeaderHeight-s.expandedBar(v), 0)
}

// followLargeTitle scrolls the large title of the screen around scroll view sv with it, and has the bar show its own once the large one left (titleRow). Where the title does not scroll with the page, it collapses into the bar once the content scrolled half the title's row under the header, and comes back nearer the top.
func (s *surface) followLargeTitle(sv *view, offset driver.Points) {
	if sv.sc == nil || sv.sc.config.HeaderInset <= 0 {
		return
	}
	screen := sv.screenAround()
	// An Apple TV has no large titles or header search bars to collapse.
	if screen == nil || onTV() {
		return
	}
	b := screen.bar
	hasLarge := b.config.LargeTitle
	hasBgOnScroll := b.config.HeaderTransparent && b.config.HeaderBackgroundOnScroll
	hasHideSearch := b.searchBar != 0 && b.config.Search != nil && b.config.Search.HideWhenScrolling
	if !hasLarge && !hasBgOnScroll && !hasHideSearch {
		return
	}
	scrolled := offset + sv.sc.config.Behavior.ContentInset.Top
	collapsed := b.collapsed
	if hasLarge {
		if row := s.titleRow(b); row > 0 {
			s.moveTitle(b, sv, scrolled, row)
			// Within half a point, as UIKit rounds offsets to pixels.
			collapsed = scrolled > row-0.5
		} else {
			// The title stands still, also where a search field came to a scrolled page.
			b.titleAt = 0
			b.placeTitle()
			collapsed = scrolled > (s.headers[1]-s.headers[0])/2
		}
	}
	scrolledUnder := b.scrolledUnder
	if hasBgOnScroll {
		scrolledUnder = scrolled > 0
	}
	searchCollapsed := b.searchCollapsed
	if hasHideSearch {
		text := apple.GoString(b.searchBar.Send(sel("text")))
		searchCollapsed = searchBarCollapsed(true, b.searchEditing, text, scrolled, b.searchHeight)
	}
	if collapsed == b.collapsed && scrolledUnder == b.scrolledUnder && searchCollapsed == b.searchCollapsed {
		return
	}
	opens := b.collapsed && !collapsed && s.titleRow(b) > 0
	b.collapsed = collapsed
	b.scrolledUnder = scrolledUnder
	b.searchCollapsed = searchCollapsed
	if opens && b.stack != nil {
		apple.WithoutAnimation(func() { s.openBar(b) })
	}
	animations := objcblock.New(func(objc.Block) {
		if hasLarge {
			s.showLargeTitle(b)
		}
		if hasLarge || hasBgOnScroll {
			s.styleBar(b, &b.config)
		}
		b.showSearch()
		s.layoutBar(screen)
		if st := b.stack; st != nil && st.shown == screen {
			st.bar.Send(sel("sizeToFit"))
			st.nav.Send(sel("view")).Send(sel("layoutIfNeeded"))
		}
		sv.setBarInset()
	})
	objc.ID(apple.Class("UIView")).Send(sel("animateWithDuration:animations:"), 0.25, animations)
	animations.Release()
}

// rightItem returns the bar button at the end of screen v's header:
// UIKit's own for c's RightSystemItem, else c's Right view, and none while
// that is empty.
func (s *surface) rightItem(v *view, c *driver.ScreenConfig) objc.ID {
	b := v.bar
	code, ok := systemItems[c.RightSystemItem]
	if !ok || c.Right == 0 {
		if b.system != 0 {
			b.system.Send(selRelease)
			b.system, b.systemKind = 0, 0
		}
		return s.barItem(v, c.Right)
	}
	if h := s.viewOf(c.Right); h != nil {
		h.header = v
		if first := 0; h.empty() && pressableAt(h.native, &first) == nil {
			return 0
		}
	}
	if b.systemKind != c.RightSystemItem {
		if b.system != 0 {
			b.system.Send(selRelease)
		}
		// The screen's view is the target, which UIKit holds weakly; it
		// outlives the button.
		b.system = objc.ID(apple.Class("UIBarButtonItem")).Send(selAlloc).
			Send(sel("initWithBarButtonSystemItem:target:action:"), code, v.native, selHeaderItem)
		b.systemKind = c.RightSystemItem
	}
	return b.system
}

// barButtonsHaveBadges reports whether UIKit draws badges on UIBarButtonItem
// natively (iOS 26's UIBarButtonItemBadge and UIBarButtonItem.badge).
func barButtonsHaveBadges() bool {
	return apple.Class("UIBarButtonItemBadge") != 0 &&
		objc.Send[bool](objc.ID(apple.Class("UIBarButtonItem")), sel("instancesRespondToSelector:"), sel("setBadge:"))
}

// headerSymbolImage returns the UIImage for a header bar symbol button. On iOS
// versions before iOS 26 (without UIBarButtonItemBadge), a badged symbol shows
// its SF Symbol badge variant (e.g. "bell.badge") with a red badge and tint
// foreground when SF Symbols provides one.
func headerSymbolImage(name string, hasBadge bool) objc.ID {
	uiImage := objc.ID(apple.Class("UIImage"))
	if hasBadge && !barButtonsHaveBadges() {
		if img := uiImage.Send(sel("systemImageNamed:"), apple.NSString(badgeSymbolName(name))); img != 0 {
			uiColorClass := objc.ID(apple.Class("UIColor"))
			red := uiColorClass.Send(sel("systemRedColor"))
			tint := objc.ID(0)
			if objc.Send[bool](uiColorClass, sel("respondsToSelector:"), sel("tintColor")) {
				tint = uiColorClass.Send(sel("tintColor"))
			} else {
				tint = uiColorClass.Send(sel("systemBlueColor"))
			}
			colors := objc.ID(apple.Class("NSMutableArray")).Send(selNew)
			colors.Send(sel("addObject:"), red)
			colors.Send(sel("addObject:"), tint)
			cfgClass := apple.Class("UIImageSymbolConfiguration")
			if cfgClass != 0 && objc.Send[bool](objc.ID(cfgClass), sel("respondsToSelector:"), sel("configurationWithPaletteColors:")) {
				palette := objc.ID(cfgClass).Send(sel("configurationWithPaletteColors:"), colors)
				if styled := img.Send(sel("imageByApplyingSymbolConfiguration:"), palette); styled != 0 {
					img = styled
				}
			}
			colors.Send(selRelease)
			const uiImageRenderingModeAlwaysOriginal = 1
			return img.Send(sel("imageWithRenderingMode:"), uiImageRenderingModeAlwaysOriginal)
		}
	}
	return uiImage.Send(sel("systemImageNamed:"), apple.NSString(name))
}

// applyHeaderButtonBadge sets or clears UIBarButtonItem.badge (iOS 26+) and
// VoiceOver's accessibilityValue for dot badges.
func applyHeaderButtonBadge(button objc.ID, sym driver.HeaderSymbol, lang string) {
	if !barButtonsHaveBadges() {
		return
	}
	switch classifyHeaderBadge(sym) {
	case headerBadgeNone:
		button.Send(sel("setBadge:"), objc.ID(0))
		button.Send(selSetAccessibilityValue, objc.ID(0))
	case headerBadgeDot:
		badge := objc.ID(apple.Class("UIBarButtonItemBadge")).Send(sel("badgeWithString:"), apple.NSString(headerBadgeDotGlyph))
		uiColorClass := objc.ID(apple.Class("UIColor"))
		badge.Send(sel("setBackgroundColor:"), uiColorClass.Send(sel("clearColor")))
		badge.Send(sel("setForegroundColor:"), uiColorClass.Send(sel("systemRedColor")))
		badge.Send(sel("setFont:"), objc.ID(apple.Class("UIFont")).Send(sel("systemFontOfSize:"), headerBadgeDotFontSize))
		button.Send(sel("setBadge:"), badge)
		spoken := headerDotAccessibilityValue(sym, mobilelocales.In(lang).HeaderBadgeNew())
		button.Send(selSetAccessibilityValue, nsOrNil(spoken))
	case headerBadgeText:
		badge := objc.ID(apple.Class("UIBarButtonItemBadge")).Send(sel("badgeWithString:"), apple.NSString(sym.Badge))
		button.Send(sel("setBadge:"), badge)
		button.Send(selSetAccessibilityValue, objc.ID(0))
	}
}

// symbolItems returns UIKit's bar buttons of c's RightSymbols, the last in
// the header first as UIKit takes them, each on glass of its own: a zero-width
// space keeps the system from joining them. When the button count is unchanged,
// existing UIBarButtonItem instances update in place so badge, label and symbol
// changes do not rebuild the bar.
func (s *surface) symbolItems(v *view, c *driver.ScreenConfig) objc.ID {
	b := v.bar
	if b.symbols != 0 && slices.Equal(b.shownSymbols, c.RightSymbols) && b.shownSymbolsLang == s.language {
		return b.symbols
	}
	if b.symbols != 0 && sameHeaderSymbolButtons(b.shownSymbols, c.RightSymbols) && len(b.symbolButtons) == len(c.RightSymbols) {
		for i, sym := range c.RightSymbols {
			item := b.symbolButtons[i]
			item.Send(sel("setImage:"), headerSymbolImage(sym.Name, sym.HasBadge))
			item.Send(sel("setAccessibilityLabel:"), apple.NSString(sym.Label))
			applyHeaderButtonBadge(item, sym, s.language)
		}
		b.shownSymbols = slices.Clone(c.RightSymbols)
		b.shownSymbolsLang = s.language
		return b.symbols
	}
	if b.symbols != 0 {
		b.symbols.Send(selRelease)
	}
	class := objc.ID(apple.Class("UIBarButtonItem"))
	array := objc.ID(apple.Class("NSMutableArray")).Send(selNew)
	buttons := make([]objc.ID, len(c.RightSymbols))
	for i, sym := range slices.Backward(c.RightSymbols) {
		image := headerSymbolImage(sym.Name, sym.HasBadge)
		const plain = 0
		item := class.Send(selAlloc).Send(sel("initWithImage:style:target:action:"), image, plain, v.native, selHeaderItem)
		item.Send(sel("setTag:"), i)
		item.Send(sel("setAccessibilityLabel:"), apple.NSString(sym.Label))
		applyHeaderButtonBadge(item, sym, s.language)
		buttons[i] = item
		array.Send(sel("addObject:"), item)
		item.Send(selRelease)
		if i > 0 {
			array.Send(sel("addObject:"), class.Send(sel("fixedSpaceItemOfWidth:"), 0.0))
		}
	}
	b.symbols = array
	b.symbolButtons = buttons
	if s.symbolScreens == nil {
		s.symbolScreens = map[*view]struct{}{}
	}
	s.symbolScreens[v] = struct{}{}
	s.symbolTargetsMoved = true
	b.shownSymbols = slices.Clone(c.RightSymbols)
	b.shownSymbolsLang = s.language
	return array
}

// refreshSymbolBadgeLanguage updates the localized VoiceOver value of any dot
// badges on screen v's header buttons after the app's language changes.
func (s *surface) refreshSymbolBadgeLanguage(v *view) {
	b := v.bar
	if b == nil || len(b.shownSymbols) == 0 || b.shownSymbolsLang == s.language {
		return
	}
	b.shownSymbolsLang = s.language
	for i, sym := range b.shownSymbols {
		if i < len(b.symbolButtons) {
			applyHeaderButtonBadge(b.symbolButtons[i], sym, s.language)
		}
	}
}

// systemItems are UIKit's UIBarButtonSystemItem of each header item.
var systemItems = map[driver.HeaderSystemItem]int{
	driver.HeaderItemDone: 0, driver.HeaderItemCancel: 1, driver.HeaderItemEdit: 2, driver.HeaderItemSave: 3,
	driver.HeaderItemAdd: 4, driver.HeaderItemCompose: 7, driver.HeaderItemShare: 9, driver.HeaderItemSearch: 12,
	driver.HeaderItemTrash: 16, driver.HeaderItemClose: 24,
}

// headerItemPressed presses the view of the header's Right that takes
// presses that the system bar button stands for, by its tag.
func headerItemPressed(self objc.ID, _ objc.SEL, sender objc.ID) {
	v := views[self]
	if v == nil || v.bar == nil {
		return
	}
	s, id := v.surface, v.bar.config.Right
	if int(id) >= len(s.views) || s.views[id] == nil {
		return
	}
	skip := objc.Send[int](sender, sel("tag"))
	if p := pressableAt(s.views[id].native, &skip); p != nil {
		if b, ok := p.component.(*uiButton); ok {
			b.Command("activate", nil)
			return
		}
		p.report(driver.Event{Kind: driver.EventPress, Index: -1})
	}
}

// settleSymbols has each bar button of RightSymbols that stands for one of the system's buttons open that button's menu and be disabled with it, once a batch that may have changed either is mounted.
func (s *surface) settleSymbols() {
	if !s.symbolTargetsMoved {
		return
	}
	s.symbolTargetsMoved = false
	for v := range s.symbolScreens {
		if v.bar == nil || int(v.id) >= len(s.views) || s.views[v.id] != v || len(v.bar.config.RightSymbols) == 0 {
			delete(s.symbolScreens, v)
			continue
		}
		right := s.viewOf(v.bar.config.Right)
		if right == nil {
			continue
		}
		for i, item := range v.bar.symbolButtons {
			menu, target, enabled := objc.ID(0), v.native, true
			if p := pressableAt(right.native, &i); p != nil {
				if b, ok := p.component.(*uiButton); ok {
					enabled = objc.Send[bool](b.view, sel("isEnabled"))
					if b.opensMenu() {
						// UIKit opens an item's menu at a tap only while it has no action.
						menu, target = b.view.Send(sel("menu")), 0
					}
				}
			}
			action := objc.SEL(0)
			if target != 0 {
				action = selHeaderItem
			}
			item.Send(sel("setTarget:"), target)
			item.Send(sel("setAction:"), action)
			item.Send(sel("setEnabled:"), enabled)
			if objc.Send[objc.ID](item, sel("menu")) != menu {
				item.Send(sel("setMenu:"), menu)
				if menu != 0 {
					keepMenuOrder(item)
				}
			}
		}
	}
}

// pressableAt returns the view under native, depth first, that takes presses, the system's buttons among them, after *skip others.
func pressableAt(native objc.ID, skip *int) *view {
	subs := native.Send(sel("subviews"))
	for i, n := 0, objc.Send[int](subs, sel("count")); i < n; i++ {
		sub := subs.Send(sel("objectAtIndex:"), i)
		if v := views[sub]; v != nil && v.native == sub && v.takesPress() {
			if *skip == 0 {
				return v
			}
			*skip--
			continue
		}
		if v := pressableAt(sub, skip); v != nil {
			return v
		}
	}
	return nil
}

// takesPress reports whether a header's bar button can stand for v.
func (v *view) takesPress() bool {
	_, button := v.component.(*uiButton)
	return button || v.events.Has(driver.EventPress)
}

// barItem returns the bar button item showing header view id of screen v,
// nil while the view is empty: the system draws its glass around any item.
func (s *surface) barItem(v *view, id driver.NodeID) objc.ID {
	wrap := s.headerWrap(id)
	if wrap == 0 {
		return 0
	}
	h := s.views[id]
	h.header = v
	if h.empty() {
		return 0
	}
	s.headerMoved(h)
	if h.headerItem == 0 {
		h.headerItem = objc.ID(apple.Class("UIBarButtonItem")).Send(selAlloc).Send(sel("initWithCustomView:"), wrap)
	}
	return h.headerItem
}

// setRunItems shows screen v's RightItems in the bar: neighbours in one bar button, whose glass holds them as a row, and each that fills its own background, where the bar has glass, in one without it.
func (s *surface) setRunItems(v *view, animated bool) {
	b := v.bar
	var want []*headerRun
	for _, it := range b.config.RightItems {
		if s.headerWrap(it.View) == 0 {
			continue
		}
		h := s.views[it.View]
		h.header = v
		if h.empty() {
			continue
		}
		s.headerMoved(h)
		fill := it.Fill && !onTV() && !classicTabBar()
		if n := len(want); n > 0 && !fill && !want[n-1].fill {
			want[n-1].views = append(want[n-1].views, it.View)
			continue
		}
		want = append(want, &headerRun{surface: s, views: []driver.NodeID{it.View}, fill: fill})
	}
	array := objc.ID(apple.Class("NSMutableArray")).Send(selNew)
	kept := slices.Clone(b.runs)
	shown := make([]*headerRun, len(want))
	for i, w := range want {
		// The button that last had one of the views stays theirs.
		at := slices.IndexFunc(kept, func(r *headerRun) bool {
			return r.fill == w.fill && slices.ContainsFunc(r.views, func(id driver.NodeID) bool { return slices.Contains(w.views, id) })
		})
		if at < 0 {
			w.wrap = objc.ID(classHeaderRun).Send(selNew)
			w.item = objc.ID(apple.Class("UIBarButtonItem")).Send(selAlloc).Send(sel("initWithCustomView:"), w.wrap)
			if w.fill {
				w.item.Send(sel("setHidesSharedBackground:"), true)
			}
			headerRuns[w.wrap] = w
			b.runs = append(b.runs, w)
			shown[i] = w
			continue
		}
		shown[i] = kept[at]
		shown[i].views = w.views
		kept = slices.Delete(kept, at, at+1)
	}
	for _, r := range slices.Backward(shown) {
		for _, id := range r.views {
			if wrap := s.views[id].headerWrap; wrap.Send(selSuperview) != r.wrap {
				r.wrap.Send(selAddSubview, wrap)
			}
		}
		r.size()
		array.Send(sel("addObject:"), r.item)
	}
	b.item.Send(sel("setRightBarButtonItems:animated:"), array, animated)
	array.Send(selRelease)
}

// size gives r's wrap the room of its views in a row.
func (r *headerRun) size() {
	var size driver.Size
	for _, id := range r.views {
		if v := r.surface.viewOf(id); v != nil {
			size.Width += v.frame.Size.Width
			size.Height = max(size.Height, v.frame.Size.Height)
		}
	}
	f := objc.Send[apple.CGRect](r.wrap, sel("frame"))
	r.wrap.Send(selSetFrame, apple.Rect(f.Origin.X, f.Origin.Y, float64(size.Width), float64(size.Height)))
	r.wrap.Send(selSetNeedsLayout)
	r.wrap.Send(sel("invalidateIntrinsicContentSize"))
	if up := r.wrap.Send(selSuperview); up != 0 {
		up.Send(selSetNeedsLayout)
	}
}

// layout puts r's views in a row in the app's direction, each in the middle of the height UIKit gave the wrap, which the bar's glass cuts below theirs.
func (r *headerRun) layout() {
	height := objc.Send[apple.CGRect](r.wrap, selBounds).Size.Height
	ratio := max(float64(r.surface.env.PixelRatio), 1)
	views := slices.Clone(r.views)
	if r.surface.rtl {
		slices.Reverse(views)
	}
	x := 0.0
	for _, id := range views {
		v := r.surface.viewOf(id)
		if v == nil || v.headerWrap == 0 || v.headerWrap.Send(selSuperview) != r.wrap {
			continue // gone, or in another bar button since
		}
		w, h := float64(v.frame.Size.Width), float64(v.frame.Size.Height)
		v.headerWrap.Send(selSetFrame, apple.Rect(x, math.Round((height-h)/2*ratio)/ratio, w, h))
		x += w
	}
}

// release lets go of r's bar button, which a screen sliding off still shows.
func (r *headerRun) release() {
	delete(headerRuns, r.wrap)
	r.item.Send(selRelease)
	r.wrap.Send(selRelease)
}

// empty reports whether v has no size to show anything at.
func (v *view) empty() bool { return v.frame.Size.Width <= 0 || v.frame.Size.Height <= 0 }

// headerWrap returns the view the bar holds for header view id: a plain
// view at its size, which UIKit may move while the core keeps the header
// view at its origin, or an NsgoHeaderView in a bar with glass.
func (s *surface) headerWrap(id driver.NodeID) objc.ID {
	if int(id) >= len(s.views) || s.views[id] == nil {
		return 0
	}
	v := s.views[id]
	if v.headerWrap == 0 {
		class := apple.Class("UIView")
		if !onTV() && !classicTabBar() {
			class = classHeaderView
		}
		v.headerWrap = objc.ID(class).Send(selNew)
		v.headerWrap.Send(selAddSubview, v.native)
	}
	s.sizeHeaderWrap(v)
	return v.headerWrap
}

// titleWrap returns the NsgoTitleView the navigation item holds for screen's TitleView id. Auto Layout sizes it from intrinsicContentSize: expanded across the room between the bar's ends when fills is set, or at its content's size otherwise.
func (s *surface) titleWrap(screen *view, id driver.NodeID, fills bool) objc.ID {
	if int(id) >= len(s.views) || s.views[id] == nil {
		return 0
	}
	v := s.views[id]
	var tw *titleWrapState
	if v.headerWrap == 0 {
		w := objc.ID(classTitleView).Send(selNew)
		w.Send(sel("setTranslatesAutoresizingMaskIntoConstraints:"), false)
		w.Send(selAddSubview, v.native)
		v.headerWrap = w
		tw = &titleWrapState{view: v, screen: screen, fills: fills, size: v.frame.Size}
		titleWraps[w] = tw
		s.applyTitleWrapPriorities(w, fills)
		w.Send(sel("invalidateIntrinsicContentSize"))
	} else {
		tw = titleWraps[v.headerWrap]
		if tw == nil {
			tw = &titleWrapState{view: v, screen: screen, fills: fills, size: v.frame.Size}
			titleWraps[v.headerWrap] = tw
		}
		changed := tw.fills != fills
		tw.screen = screen
		tw.fills = fills
		if changed {
			if screen.bar != nil {
				screen.bar.titleWidth = 0
			}
			s.applyTitleWrapPriorities(v.headerWrap, fills)
			v.headerWrap.Send(sel("invalidateIntrinsicContentSize"))
			if up := v.headerWrap.Send(selSuperview); up != 0 {
				up.Send(selSetNeedsLayout)
			}
		}
		s.sizeHeaderWrap(v)
	}
	return v.headerWrap
}

func (s *surface) applyTitleWrapPriorities(w objc.ID, fills bool) {
	const horizontal, vertical = 0, 1
	hug, comp := titleWrapPriorities(fills)
	w.Send(sel("setContentHuggingPriority:forAxis:"), hug, horizontal)
	w.Send(sel("setContentCompressionResistancePriority:forAxis:"), comp, horizontal)
	w.Send(sel("setContentHuggingPriority:forAxis:"), float32(750), vertical)
	w.Send(sel("setContentCompressionResistancePriority:forAxis:"), float32(750), vertical)
}

func (s *surface) sizeHeaderWrap(v *view) {
	w := v.headerWrap
	size := v.frame.Size
	if tw := titleWraps[w]; tw != nil {
		if !titleWrapNeedsRelayout(tw.size, size, tw.fills) {
			return
		}
		tw.size = size
		w.Send(sel("invalidateIntrinsicContentSize"))
		if up := w.Send(selSuperview); up != 0 {
			up.Send(selSetNeedsLayout)
		}
		return
	}
	f := objc.Send[apple.CGRect](w, sel("frame"))
	w.Send(selSetFrame, apple.Rect(f.Origin.X, f.Origin.Y, float64(size.Width), float64(size.Height)))
	w.Send(selSetNeedsLayout)
	w.Send(sel("invalidateIntrinsicContentSize"))
	up := w.Send(selSuperview)
	if r := headerRuns[up]; r != nil {
		r.size()
	} else if up != 0 {
		up.Send(selSetNeedsLayout)
	}
}

// isSheet reports whether modal v is presented as a UIKit sheet.
func (v *view) isSheet() bool { return v.modal.Presentation != driver.ModalFullScreen }

// newSheetController builds and configures a fresh NsgoSheetController hosting v.native.
func (s *surface) newSheetController(v *view) objc.ID {
	c := v.modal
	ctrl := objc.ID(classSheet).Send(selNew)
	container := ctrl.Send(sel("view"))
	container.Send(sel("setBackgroundColor:"), objc.ID(apple.Class("UIColor")).Send(sel("systemBackgroundColor")))
	s.rehome(v.native, func() { container.Send(selAddSubview, v.native) })
	const pageSheet, formSheet = 1, 2
	style := pageSheet
	if c.Presentation == driver.ModalFormSheet {
		style = formSheet
	}
	ctrl.Send(sel("setModalPresentationStyle:"), style)
	if c.Animation == driver.ModalFade {
		const crossDissolve = 2
		ctrl.Send(sel("setModalTransitionStyle:"), crossDissolve)
	}
	ctrl.Send(sel("setModalInPresentation:"),
		sheetModalInPresentation(c.NoCloseOnSwipe, s.fingers.blockedSheet == v))
	ctrl.Send(sel("setModalPresentationCapturesStatusBarAppearance:"), true)
	ctrl.Send(sel("presentationController")).Send(selSetDeleg, ctrl)
	return ctrl
}

// presentSheet queues modal v for presentation as a sheet over the top view controller.
func (s *surface) presentSheet(v *view) {
	ctrl := s.newSheetController(v)
	sh := &sheet{controller: ctrl, tracker: addTouchTracker(v.native)}
	v.sheet = sh
	v.modalDismissed = false
	sheets[ctrl] = v
	if !slices.Contains(s.sheetOrder, v) {
		s.sheetOrder = append(s.sheetOrder, v)
	}
	s.sheets.enqueuePresent(ctrl, v.id, v.modal.Animation != driver.ModalNone, s.engineGen)
	if !s.inBatch && !s.closed {
		s.stepSheets()
	}
}

// dismissSheet takes modal v's sheet away, unless the user did.
func (s *surface) dismissSheet(v *view) {
	sh := v.sheet
	if sh == nil {
		return
	}
	if s.fingers.blockedSheet == v {
		s.unblockSheet()
	}
	s.clearTouchRoot(v.native)
	if sh.tracker != 0 {
		v.native.Send(sel("removeGestureRecognizer:"), sh.tracker)
		sh.tracker = 0
	}
	v.sheet = nil
	s.sheetOrder = slices.DeleteFunc(s.sheetOrder, func(o *view) bool { return o == v })
	delete(sheets, sh.controller)
	if sh.gone {
		sh.controller.Send(selRelease)
		return
	}
	sh.gone = true
	v.modalDismissed = true
	animated := !s.closed && v.modal.Animation != driver.ModalNone
	if s.sheets.enqueueOrCancelDismiss(sh.controller, v.id, animated, s.engineGen) {
		container := sh.controller.Send(sel("viewIfLoaded"))
		if container != 0 && v.native != 0 && v.native.Send(selSuperview) == container {
			s.rehome(v.native, func() { v.native.Send(selRemoveFromSuperview) })
		}
		sh.controller.Send(selRelease)
		if !s.closed && s.engine != nil {
			s.engine.Dispatch(driver.Event{Kind: driver.EventModalDismissed, ID: v.id})
		}
		return
	}
	if !s.inBatch && !s.closed {
		s.stepSheets()
	}
}

// isDismissingController reports whether UIViewController c is being dismissed
// by UIKit or is an NsgoSheetController whose sheet has already been dismissed.
func (s *surface) isDismissingController(c objc.ID) bool {
	if c == 0 {
		return false
	}
	if objc.Send[bool](c, sel("isBeingDismissed")) {
		return true
	}
	if classSheet != 0 && objc.Send[bool](c, sel("isKindOfClass:"), objc.ID(classSheet)) {
		v := sheets[c]
		return v == nil || v.sheet == nil || v.sheet.gone
	}
	return false
}

// isControllerTransitionActive reports whether UIKit currently has an active
// presentation or dismissal transition on c that prevents starting another.
func (s *surface) isControllerTransitionActive(c objc.ID) bool {
	if c == 0 {
		return false
	}
	if objc.Send[bool](c, sel("isBeingPresented")) || objc.Send[bool](c, sel("isBeingDismissed")) {
		return true
	}
	if classSheet != 0 && objc.Send[bool](c, sel("isKindOfClass:"), objc.ID(classSheet)) {
		v := sheets[c]
		if (v == nil || v.sheet == nil || v.sheet.gone) && !s.sheets.hasPendingDismiss(c) {
			return true
		}
	}
	return false
}

// sheetPresenter is the controller that shows sheet controller ctrl over itself, or 0 when it does not show.
func (s *surface) sheetPresenter(ctrl objc.ID) objc.ID {
	return presenterOf(s.uiWindow().Send(sel("rootViewController")), ctrl, func(c objc.ID) objc.ID { return c.Send(sel("presentedViewController")) })
}

// requeueOrphanedSheets re-presents any still-open sheet whose underlying
// presenting sheet was dismissed beneath it.
func (s *surface) requeueOrphanedSheets() {
	if s.closed || s.uiWindow().Send(sel("rootViewController")) == 0 {
		return
	}
	var orphaned []sheetOp[objc.ID]
	live := s.sheetOrder[:0]
	for _, v := range s.sheetOrder {
		if v == nil || int(v.id) >= len(s.views) || s.views[v.id] != v || v.sheet == nil || v.sheet.gone || v.modalDismissed {
			continue
		}
		live = append(live, v)
		ctrl := v.sheet.controller
		if s.sheets.hasPendingPresent(ctrl) || s.sheets.hasPendingDismiss(ctrl) {
			continue
		}
		if s.sheetPresenter(ctrl) != 0 || objc.Send[bool](ctrl, sel("isBeingPresented")) {
			continue
		}
		delete(sheets, ctrl)
		next := s.newSheetController(v)
		ctrl.Send(selRelease)
		v.sheet.controller = next
		sheets[next] = v
		orphaned = append(orphaned, sheetOp[objc.ID]{
			kind:     sheetOpPresent,
			ctrl:     next,
			nodeID:   v.id,
			animated: v.modal.Animation != driver.ModalNone,
			gen:      s.engineGen,
		})
	}
	clear(s.sheetOrder[len(live):])
	s.sheetOrder = live
	s.sheets.prependPresents(orphaned)
}

// closeSheets cancels unpresented queued sheets and drains remaining dismissals
// without animation when s closes.
func (s *surface) closeSheets() {
	for _, op := range s.sheets.cancelPendingPresents() {
		if v := sheets[op.ctrl]; v != nil {
			container := op.ctrl.Send(sel("viewIfLoaded"))
			if container != 0 && v.native != 0 && v.native.Send(selSuperview) == container {
				s.rehome(v.native, func() { v.native.Send(selRemoveFromSuperview) })
			}
			delete(sheets, op.ctrl)
		}
		if op.ctrl != 0 {
			op.ctrl.Send(selRelease)
		}
	}
	s.sheetOrder = nil
	s.stepSheets()
}

// stepSheets runs the next queued sheet presentation or dismissal once any
// active UIKit transition on the surface's window has finished.
func (s *surface) stepSheets() {
	s.sheets.step(sheetHost[objc.ID]{
		closed: func() bool { return s.closed },
		inspectChain: func() (objc.ID, bool, objc.ID) {
			return inspectControllerChain(
				s.uiWindow().Send(sel("rootViewController")),
				func(c objc.ID) objc.ID { return c.Send(sel("presentedViewController")) },
				s.isDismissingController,
				s.isControllerTransitionActive,
				func(c objc.ID) objc.ID { return c.Send(sel("transitionCoordinator")) },
			)
		},
		presentingOf: s.sheetPresenter,
		controllerBusy: func(ctrl objc.ID) (bool, objc.ID) {
			if ctrl == 0 {
				return false, 0
			}
			co := ctrl.Send(sel("transitionCoordinator"))
			return co != 0 || s.isControllerTransitionActive(ctrl), co
		},
		waitCoordinator: func(coordinator objc.ID, resume func()) bool {
			if coordinator == 0 {
				return false
			}
			done := objcblock.New(func(objc.Block, objc.ID) { resume() })
			ok := objc.Send[bool](coordinator, sel("animateAlongsideTransition:completion:"), objc.ID(0), done)
			done.Release()
			return ok
		},
		waitNextTurn: func(resume func()) {
			apple.OnMain(resume)
		},
		present: func(top, ctrl objc.ID, animated bool, done func()) bool {
			v := sheets[ctrl]
			if v == nil || v.sheet == nil || v.sheet.controller != ctrl || v.sheet.gone || v.modalDismissed {
				done()
				return true
			}
			block := objcblock.New(func(objc.Block) { done() })
			top.Send(sel("presentViewController:animated:completion:"), ctrl, animated, block)
			block.Release()
			accepted := ctrl.Send(sel("presentingViewController")) != 0 || objc.Send[bool](ctrl, sel("isBeingPresented"))
			if accepted && (len(s.oriented) > 0 || s.requestedOrientation != 0 || s.previousOrientation != 0) {
				s.updateOrientations()
			}
			return accepted
		},
		dismiss: func(from objc.ID, _ []sheetOp[objc.ID], animated bool, done func()) bool {
			if from == 0 {
				return false
			}
			block := objcblock.New(func(objc.Block) { done() })
			from.Send(sel("dismissViewControllerAnimated:completion:"), animated, block)
			block.Release()
			return from.Send(sel("presentedViewController")) != 0 || from.Send(sel("transitionCoordinator")) != 0
		},
		releaseCtrl: func(ctrl objc.ID) {
			if ctrl != 0 {
				ctrl.Send(selRelease)
			}
		},
		cancelPresent: func(op sheetOp[objc.ID]) {
			if v := sheets[op.ctrl]; v != nil {
				if v.sheet != nil && v.sheet.controller == op.ctrl {
					if v.sheet.tracker != 0 && v.native != 0 {
						v.native.Send(sel("removeGestureRecognizer:"), v.sheet.tracker)
					}
					v.sheet.gone = true
					v.sheet = nil
				}
				container := op.ctrl.Send(sel("viewIfLoaded"))
				if container != 0 && v.native != 0 && v.native.Send(selSuperview) == container {
					s.rehome(v.native, func() { v.native.Send(selRemoveFromSuperview) })
				}
				delete(sheets, op.ctrl)
			}
			if op.ctrl != 0 {
				op.ctrl.Send(selRelease)
			}
		},
		requeueOrphaned: s.requeueOrphanedSheets,
		onShown: func(op sheetOp[objc.ID]) {
			v := sheets[op.ctrl]
			if s.engine == nil || s.engineGen != op.gen || v == nil || int(op.nodeID) >= len(s.views) || s.views[op.nodeID] != v {
				return
			}
			sh := v.sheet
			if sh == nil || sh.controller != op.ctrl || sh.gone || v.modalDismissed || sh.shown {
				return
			}
			sh.shown = true
			s.engine.Dispatch(driver.Event{Kind: driver.EventModalShown, ID: op.nodeID})
		},
		onDismissed: func(op sheetOp[objc.ID]) {
			if s.engine != nil && s.engineGen == op.gen {
				s.engine.Dispatch(driver.Event{Kind: driver.EventModalDismissed, ID: op.nodeID})
			}
			if len(s.oriented) > 0 || s.requestedOrientation != 0 || s.previousOrientation != 0 {
				s.updateOrientations()
			}
		},
	})
}

// sheetLaidOut reports the size UIKit gave sheet v and what of it the
// system covers.
func (s *surface) sheetLaidOut(v *view) {
	sh := v.sheet
	container := sh.controller.Send(sel("view"))
	size := objc.Send[apple.CGRect](container, selBounds).Size
	in := objc.Send[edgeInsets](container, sel("safeAreaInsets"))
	got := driver.Size{Width: driver.Points(size.Width), Height: driver.Points(size.Height)}
	insets := driver.Edges{Top: driver.Points(in.Top), Right: driver.Points(in.Right), Bottom: driver.Points(in.Bottom), Left: driver.Points(in.Left)}
	if got == sh.size && insets == sh.insets {
		return
	}
	sh.size, sh.insets = got, insets
	s.engine.Dispatch(driver.Event{Kind: driver.EventModalSize, ID: v.id, Size: got, Insets: insets})
}

// orientations is the mask the controllers report to UIKit. Presented
// modals retain precedence over the app's latest scope request.
func (s *surface) orientations() uint {
	if modal := s.modalOrientations(); modal != 0 {
		return modal
	}
	return interfaceOrientationMask(s.requestedOrientation)
}

func (s *surface) modalOrientations() uint {
	for _, v := range slices.Backward(s.oriented) {
		if s.views[v.id] != v || (v.sheet == nil && !v.presented) || (v.sheet != nil && v.sheet.gone) {
			continue
		}
		return interfaceOrientationMask(v.modal.Orientations)
	}
	return 0
}

func interfaceOrientationMask(orientations driver.Orientation) uint {
	var mask uint
	for o, bit := range orientationMasks {
		if orientations&o != 0 {
			mask |= bit
		}
	}
	return mask
}

// updateOrientations has UIKit ask the orientations again.
func (s *surface) updateOrientations() {
	live := s.oriented[:0]
	for _, v := range s.oriented {
		if s.views[v.id] == v {
			live = append(live, v)
		}
	}
	s.oriented = live
	for _, c := range []objc.ID{s.viewController(), s.topController()} {
		if objc.Send[bool](c, sel("respondsToSelector:"), sel("setNeedsUpdateOfSupportedInterfaceOrientations")) {
			c.Send(sel("setNeedsUpdateOfSupportedInterfaceOrientations"))
		}
	}
	if s.requestedOrientation != 0 || s.previousOrientation != 0 {
		apple.OnMain(s.updateSceneOrientation)
	}
}

// setStatusBar applies the status bar the core merged.
func (s *surface) setStatusBar(c *driver.StatusBarConfig) {
	const lightContent, darkContent = 1, 3
	s.statusBar = 0
	switch c.Style {
	case driver.StatusBarDark:
		s.statusBar = darkContent
	case driver.StatusBarLight:
		s.statusBar = lightContent
	}
	homeChanged := s.hideHome != c.Immersive
	s.hideBar, s.hideHome, s.barAnimated = c.Hidden || c.Immersive, c.Immersive, c.Animated
	update := func() {
		// An embedding host's controller asks the view (NSGoView's
		// preferredStatusBarStyle) if it forwards it.
		invalidate := func(controller objc.ID) {
			controller.Send(sel("setNeedsStatusBarAppearanceUpdate"))
			home := sel("setNeedsUpdateOfHomeIndicatorAutoHidden")
			if homeChanged && objc.Send[bool](controller, sel("respondsToSelector:"), home) {
				controller.Send(home)
			}
		}
		invalidate(s.viewController())
		for c, v := range sheets {
			if v.surface == s {
				invalidate(c)
			}
		}
	}
	if !c.Animated {
		update()
		return
	}
	block := objcblock.New(func(objc.Block) { update() })
	objc.ID(apple.Class("UIView")).Send(sel("animateWithDuration:animations:"), 0.25, block)
	block.Release()
}

// barAnimation is the UIStatusBarAnimation of the last change.
func (s *surface) barAnimation() int {
	if s.barAnimated {
		const fade = 1
		return fade
	}
	return 0
}

// headerTitleAttributes preserves UIKit's own font unless the app overrides it.
func headerTitleAttributes(color driver.Color, font driver.Font, large bool) objc.ID {
	if color == 0 && font.IsZero() {
		return 0
	}
	attrs := objc.ID(apple.Class("NSMutableDictionary")).Send(selNew)
	attrs.Send(sel("autorelease"))
	if color != 0 {
		attrs.Send(sel("setObject:forKey:"), uiColor(color), apple.Global(uikitPath, "NSForegroundColorAttributeName"))
	}
	if !font.IsZero() {
		style, size, weight := "UIFontTextStyleHeadline", float64(17), driver.FontWeightSemibold
		if large {
			style, size, weight = "UIFontTextStyleLargeTitle", 34, driver.FontWeightBold
		}
		preferred := objc.ID(apple.Class("UIFont")).Send(sel("preferredFontForTextStyle:"), apple.Global(uikitPath, style))
		scale := objc.Send[float64](preferred, sel("pointSize")) / size
		if font.Size <= 0 {
			font.Size = driver.Points(size)
		}
		font.Size *= driver.Points(scale)
		if font.Weight == 0 {
			font.Weight = weight
		}
		if ref := apple.Font(font); ref != 0 {
			attrs.Send(sel("setObject:forKey:"), objc.ID(ref), apple.Global(uikitPath, "NSFontAttributeName"))
			apple.Release(ref)
		}
	}
	return attrs
}
