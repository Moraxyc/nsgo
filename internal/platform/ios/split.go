//go:build ios

package ios

import (
	"math"
	"slices"

	"github.com/ebitengine/purego/objc"

	"github.com/nsgo-dev/nsgo/internal/driver"
	"github.com/nsgo-dev/nsgo/internal/platform/apple"
	"github.com/nsgo-dev/nsgo/internal/platform/objcblock"
)

// base.SplitView on iOS, after NSH's split.rs: a UISplitViewController
// (driver.SplitViewComponent) whose columns hold the views of the boxes
// base lays each column out in, which the core keeps where the split last
// reported the column. A box's view leaves its parent for its column's
// controller, and a container there whose bounds start at the box's
// frame keeps the box at the column's corner whatever the core thinks.
//
// Expanded, each column is a controller of this file's (the split wraps
// it in a navigation controller whose bar stays hidden, as the columns'
// pages draw their own headers): the split floats the sidebar in Liquid
// Glass on iPadOS 26, brings it in with a swipe from the edge, and shows
// its displayModeButtonItem, which the top page of the first column shown
// carries in its header. Which columns show is the app's visibility,
// applied as the preferred display mode; what the user or the system
// shows instead is reported ("visibility").
//
// Collapsed (the "compact" prop, as the app's CompactWidth says, applied
// as the split's horizontal size class), the split shows its compact
// column: a navigation controller, its bar hidden too, of a page per
// column up to the first the visibility shows, each holding its column's
// box. A column's first page gets a back button to the column before, and
// the swipe from the edge goes back to it; either reports the column
// ("compactColumn"). While columns slide, compactNav shows the arriving
// column's opaque background behind UIKit's rounded transition corners.

// splitView is one base.SplitView's split.
type splitView struct {
	s  *surface
	cx *driver.NativeContext
	// holder is the component's view, which the controller's fills.
	holder, controller, compactNav objc.ID
	// compactContentPop is compactNav's iOS 26+ interactiveContentPopGestureRecognizer,
	// and compactContentDeleg the delegate UIKit gave it before splitNavDelegate wrapped it.
	compactContentPop, compactContentDeleg objc.ID
	// hosts are the expanded columns' controllers and pages the collapsed
	// stack's, by column; containers the view in each that the column's
	// box goes in.
	hosts, pages [3]objc.ID
	containers   map[objc.ID]objc.ID
	// boxes are the views of the columns' boxes, by NodeID.
	boxes [3]driver.NodeID
	// triple: the split has a content column.
	triple bool
	// requested is the visibility the app asks for, revision what the
	// component bumps to show it again, applied the pair last applied.
	requested, revision int
	applied             [2]int
	appliedOK           bool
	// compact is the app's: the split collapses.
	compact, compactSet bool
	// widths are the sidebar's and content's {min, ideal, max}, applied
	// what the controller has.
	widths, appliedWidths [2][]float64
	// collapsed: the boxes are in pages; compactCount pages are in the
	// stack.
	collapsed    bool
	compactCount int
	// compactMoving: compactNav's slide transition runs, the compactGenth;
	// compactSwiping: a finger drives it; compactSyncing: setPages or
	// goBackColumn changes compactNav's controllers.
	compactMoving, compactSwiping, compactSyncing bool
	compactGen                                    int
	// compactArriving is the column a compact slide leaves on top, -1 at
	// rest, behind the color compactNav shows around sliding columns, and
	// ownBehind the UIColor UIKit gave it, retained while behind replaces it.
	compactArriving int
	behind          driver.Color
	ownBehind       objc.ID
	// shown is what the expanded split showed last, -1 before it shows.
	shown int
	// reported is the last "layout" event's frames.
	reported map[string][]float64
	// button is the screen whose header carries the sidebar button, item
	// that button, and labels what it says to show and to hide the
	// sidebar.
	button *view
	item   objc.ID
	labels [2]string
	// dirty: props changed since the split last took them. appeared: the
	// split has shown, so a change of what it shows is the user's or the
	// system's, not its first.
	dirty, appeared, closed bool
	// contained: the controller has its columns and is in a window, under the controller around it. The columns' stacks join their controllers only then: given columns that already have a navigation controller as a child, an iPad's split of three overflows the stack in -[UIViewController _popoverController], which calls itself for ever (#6741).
	contained bool
	// applying: NSGo changes what the split shows, not the user. displaced: the sidebar and content move the detail aside, as the split was displacedAt wide (fitColumns).
	applying, displaced bool
	displacedAt         float64
}

var (
	classSplitController, classSplitColumn, classSplitHolder, classSplitNavDelegate objc.Class
	splitNavDelegate                                                                objc.ID
	// splitsOf finds a split by its controller, a host or page, its
	// holder or its compact stack.
	splitsOf = map[objc.ID]*splitView{}
)

func registerSplit() {
	reported := func(self objc.ID) {
		if sp := splitsOf[self]; sp != nil {
			sp.settle()
		}
	}
	classSplitController = register("NsgoSplitController", apple.Class("UISplitViewController"),
		[]*objc.Protocol{objc.GetProtocol("UISplitViewControllerDelegate")}, []objc.MethodDef{
			{Cmd: sel("viewDidLayoutSubviews"), Fn: func(self objc.ID, cmd objc.SEL) {
				apple.Super(self, cmd)
				reported(self)
			}},
			{Cmd: sel("viewDidAppear:"), Fn: func(self objc.ID, cmd objc.SEL, animated bool) {
				apple.Super(self, cmd, animated)
				if sp := splitsOf[self]; sp != nil {
					sp.appeared = true
				}
			}},
			// The user (the sidebar button, a swipe from the edge, a press
			// beside an overlaid column) or the system changed what shows.
			{Cmd: sel("splitViewController:willChangeToDisplayMode:"), Fn: func(self objc.ID, _ objc.SEL, _ objc.ID, mode int) {
				if sp := splitsOf[self]; sp != nil {
					sp.displayModeChanged(mode)
				}
			}},
			// Expanding shows the app's visibility.
			{Cmd: sel("splitViewController:displayModeForExpandingToProposedDisplayMode:"), Fn: func(self objc.ID, _ objc.SEL, _ objc.ID, proposed int) int {
				if sp := splitsOf[self]; sp != nil && sp.controller != 0 {
					return splitDisplayMode(sp.requested, sp.triple, objc.Send[int](sp.controller, sel("splitBehavior")))
				}
				return proposed
			}},
			// The sidebar button shows or hides the sidebar.
			{Cmd: sel("nsgoToggleSidebar:"), Fn: func(self objc.ID, _ objc.SEL, _ objc.ID) {
				if sp := splitsOf[self]; sp != nil {
					sp.toggleSidebar()
				}
			}},
			{Cmd: sel("splitViewControllerDidCollapse:"), Fn: func(self objc.ID, _ objc.SEL, _ objc.ID) { reported(self) }},
			{Cmd: sel("splitViewControllerDidExpand:"), Fn: func(self objc.ID, _ objc.SEL, _ objc.ID) { reported(self) }},
		})
	classSplitColumn = register("NsgoSplitColumn", apple.Class("UIViewController"), nil, []objc.MethodDef{
		// The split wraps an expanded column's controller in a navigation
		// controller, whose bar stays hidden: the pages draw their own.
		{Cmd: sel("viewWillLayoutSubviews"), Fn: func(self objc.ID, cmd objc.SEL) {
			apple.Super(self, cmd)
			if nav := self.Send(sel("navigationController")); nav != 0 && !objc.Send[bool](nav, sel("isNavigationBarHidden")) {
				nav.Send(sel("setNavigationBarHidden:animated:"), true, false)
			}
		}},
		{Cmd: sel("viewDidLayoutSubviews"), Fn: func(self objc.ID, cmd objc.SEL) {
			apple.Super(self, cmd)
			if sp := splitsOf[self]; sp != nil {
				sp.fitContainer(self)
				sp.report()
			}
		}},
		{Cmd: sel("viewSafeAreaInsetsDidChange"), Fn: func(self objc.ID, cmd objc.SEL) {
			apple.Super(self, cmd)
			if sp := splitsOf[self]; sp != nil {
				sp.fitContainer(self)
				sp.report()
			}
		}},
	})
	classSplitHolder = register("NsgoSplitHolder", apple.Class("UIView"), nil, []objc.MethodDef{
		{Cmd: sel("layoutSubviews"), Fn: func(self objc.ID, cmd objc.SEL) {
			apple.Super(self, cmd)
			if sp := splitsOf[self]; sp != nil && sp.controller != 0 {
				if v := sp.controller.Send(sel("viewIfLoaded")); v != 0 {
					v.Send(selSetFrame, objc.Send[apple.CGRect](self, selBounds))
				}
			}
		}},
		{Cmd: sel("didMoveToWindow"), Fn: func(self objc.ID, cmd objc.SEL) {
			apple.Super(self, cmd)
			if sp := splitsOf[self]; sp != nil {
				sp.contain()
			}
		}},
	})
	classSplitNavDelegate = register("NsgoSplitNavDelegate", apple.Class("NSObject"),
		[]*objc.Protocol{objc.GetProtocol("UINavigationControllerDelegate"), objc.GetProtocol("UIGestureRecognizerDelegate")}, []objc.MethodDef{
			{Cmd: sel("navigationController:willShowViewController:animated:"), Fn: func(_ objc.ID, _ objc.SEL, nav, controller objc.ID, animated bool) {
				if sp := splitsOf[nav]; sp != nil {
					sp.compactWillShow(controller, animated)
				}
			}},
			// The user went back to a column's page (the back button or the
			// swipe).
			{Cmd: sel("navigationController:didShowViewController:animated:"), Fn: func(_ objc.ID, _ objc.SEL, nav, _ objc.ID, _ bool) {
				if sp := splitsOf[nav]; sp != nil {
					sp.compactShown()
				}
			}},
			// The swipe goes back a column only from its stack's first page:
			// further ones go back in the column's stack, by its own swipe.
			{Cmd: selShouldBegin, Fn: func(_ objc.ID, _ objc.SEL, g objc.ID) bool {
				sp := splitForGesture(g)
				if sp == nil {
					return false
				}
				if g == sp.compactContentPop {
					return contentPopShouldBegin(g, sp.compactContentDeleg, sp.canGoBackColumn(), sp.s)
				}
				return sp.canGoBackColumn()
			}},
			{Cmd: selShouldReceive, Fn: func(_ objc.ID, _ objc.SEL, g, touch objc.ID) bool {
				if sp := splitForGesture(g); sp != nil && g == sp.compactContentPop {
					return contentPopShouldReceiveTouch(g, touch, sp.compactContentDeleg)
				}
				return true
			}},
			{Cmd: selShouldRequireFail, Fn: func(_ objc.ID, _ objc.SEL, g, other objc.ID) bool {
				if sp := splitForGesture(g); sp != nil && g == sp.compactContentPop {
					return contentPopShouldRequireFailure(g, other, sp.compactContentDeleg)
				}
				return false
			}},
			{Cmd: selShouldBeRequired, Fn: func(_ objc.ID, _ objc.SEL, g, other objc.ID) bool {
				if sp := splitForGesture(g); sp != nil && g == sp.compactContentPop {
					return contentPopForwardPair(sp.compactContentDeleg, selShouldBeRequired, g, other)
				}
				return false
			}},
			{Cmd: selShouldSimul, Fn: func(_ objc.ID, _ objc.SEL, g, other objc.ID) bool {
				if sp := splitForGesture(g); sp != nil && g == sp.compactContentPop {
					return contentPopForwardPair(sp.compactContentDeleg, selShouldSimul, g, other)
				}
				return false
			}},
		})
	splitNavDelegate = objc.ID(classSplitNavDelegate).Send(selNew)
}

func splitForGesture(g objc.ID) *splitView {
	if sp := splitsOf[g]; sp != nil {
		return sp
	}
	for nav, sp := range splitsOf {
		if nav == sp.compactNav && (nav.Send(selPopGesture) == g || sp.compactContentPop == g) {
			return sp
		}
	}
	return nil
}

// newSplitView makes a split for the native view v of surface s.
func newSplitView(s *surface, cx *driver.NativeContext) driver.NativeComponent {
	if classSplitController == 0 {
		registerSplit()
	}
	sp := &splitView{s: s, cx: cx, shown: -1, compactArriving: -1, containers: map[objc.ID]objc.ID{}, compactCount: 1}
	if s.splits == nil {
		s.splits = map[*splitView]bool{}
	}
	s.splits[sp] = true
	sp.holder = objc.ID(classSplitHolder).Send(selNew)
	const flexibleSize = 2 | 16
	sp.holder.Send(sel("setAutoresizingMask:"), uint(flexibleSize))
	splitsOf[sp.holder] = sp
	host := func() objc.ID {
		c := objc.ID(classSplitColumn).Send(selNew)
		root := c.Send(sel("view"))
		container := objc.ID(apple.Class("UIView")).Send(selNew)
		root.Send(selAddSubview, container)
		container.Send(selRelease)
		sp.containers[c] = container
		splitsOf[c] = sp
		return c
	}
	for i := range sp.hosts {
		sp.hosts[i], sp.pages[i] = host(), host()
	}
	sp.compactNav = objc.ID(apple.Class("UINavigationController")).Send(selNew)
	sp.compactNav.Send(sel("setNavigationBarHidden:"), true)
	sp.compactNav.Send(sel("setDelegate:"), splitNavDelegate)
	s.direct(sp.compactNav.Send(sel("view")))
	if r := sp.compactNav.Send(selPopGesture); r != 0 {
		splitsOf[r] = sp
		r.Send(sel("setDelegate:"), splitNavDelegate)
	}
	if r := contentPopGesture(sp.compactNav); r != 0 {
		sp.compactContentPop = r
		if d := r.Send(selDelegate); d != 0 && d != splitNavDelegate {
			sp.compactContentDeleg = d.Send(sel("retain"))
		}
		splitsOf[r] = sp
		r.Send(sel("setDelegate:"), splitNavDelegate)
	}
	splitsOf[sp.compactNav] = sp
	return sp
}

// View implements driver.NativeComponent.
func (sp *splitView) View() any { return sp.holder }

// Command implements driver.NativeComponent.
func (sp *splitView) Command(string, any) {}

// SetProp implements driver.NativeComponent.
func (sp *splitView) SetProp(name string, value any) {
	switch name {
	case "visibility":
		sp.requested = max(slices.Index(splitNames, asString(value)), 0)
	case "showSidebarLabel":
		sp.labels[0] = asString(value)
	case "hideSidebarLabel":
		sp.labels[1] = asString(value)
	case "revision":
		sp.revision = asInt(value)
	case "compact":
		b, _ := value.(bool)
		sp.compact, sp.compactSet = b, true
	case "sidebarWidth", "contentWidth":
		w, _ := value.([]float64)
		sp.widths[min(slices.Index([]string{"sidebarWidth", "contentWidth"}, name), 1)] = w
	case "sidebar", "content", "detail":
		id, _ := value.(driver.NodeID)
		sp.adopt(slices.Index(splitColumnNames, name), id)
		if name == "content" {
			sp.triple = id != 0
		}
	}
	// The split takes the batch's props together, after it.
	sp.dirty = true
	if !sp.s.inBatch {
		sp.sync()
	}
}

func asString(v any) string { s, _ := v.(string); return s }

func asInt(v any) int {
	switch n := v.(type) {
	case int:
		return n
	case float64:
		return int(n)
	}
	return 0
}

// Close implements driver.NativeComponent. A split inside a view fading out or
// a leaving screen keeps its controller's view in holder until holder goes, as
// navStack.close does, so the columns fade out in place instead of vanishing.
func (sp *splitView) Close() {
	if sp.closed {
		return
	}
	sp.closed = true
	leaving := sp.s.inGhost(sp.holder) || sp.s.leaves(sp.holder)
	delete(sp.s.splits, sp)
	for i := range sp.boxes {
		if leaving {
			if old := sp.s.viewOf(sp.boxes[i]); old != nil && old.split == sp && (old.up == nil || sp.s.views[old.up.id] != old.up) {
				old.split = nil
				sp.boxes[i] = 0
				continue
			}
		}
		sp.adopt(i, 0)
	}
	sp.setButton(nil)
	if sp.item != 0 {
		sp.item.Send(selRelease)
		sp.item = 0
	}
	if c := sp.controller; c != 0 {
		c.Send(sel("setDelegate:"), objc.ID(0))
		if leaving {
			if c.Send(sel("parentViewController")) != 0 {
				c.Send(sel("willMoveToParentViewController:"), objc.ID(0))
				c.Send(sel("removeFromParentViewController"))
			}
			retainAssociated(sp.holder, uintptr(classSplitHolder), c)
		} else {
			removeChildController(c)
		}
		delete(splitsOf, c)
		c.Send(selRelease)
		sp.controller = 0
	}
	for c := range sp.containers {
		delete(splitsOf, c)
		c.Send(selRelease)
	}
	clear(sp.containers)
	delete(splitsOf, sp.compactNav)
	if r := sp.compactNav.Send(selPopGesture); r != 0 {
		delete(splitsOf, r)
		r.Send(sel("setDelegate:"), objc.ID(0))
	}
	if r := sp.compactContentPop; r != 0 {
		delete(splitsOf, r)
		r.Send(sel("setDelegate:"), sp.compactContentDeleg)
		sp.compactContentPop = 0
	}
	if sp.compactContentDeleg != 0 {
		sp.compactContentDeleg.Send(selRelease)
		sp.compactContentDeleg = 0
	}
	sp.compactNav.Send(sel("setDelegate:"), objc.ID(0))
	sp.compactNav.Send(selRelease)
	sp.releaseOwnBehind()
	delete(splitsOf, sp.holder)
	sp.holder.Send(selRelease)
}

// removeChildController takes c out of its parent and its view out of
// where it shows.
func removeChildController(c objc.ID) {
	c.Send(sel("willMoveToParentViewController:"), objc.ID(0))
	if v := c.Send(sel("viewIfLoaded")); v != 0 {
		v.Send(selRemoveFromSuperview)
	}
	c.Send(sel("removeFromParentViewController"))
}

// adopt makes box id column at's, taking its view into the column's
// controller, and gives the view of the box it held back to its parent.
func (sp *splitView) adopt(at int, id driver.NodeID) {
	if at < 0 || sp.boxes[at] == id {
		return
	}
	if old := sp.s.viewOf(sp.boxes[at]); old != nil && old.split == sp {
		old.split = nil
		sp.s.rehome(old.native, func() {
			old.native.Send(selRemoveFromSuperview)
			if up := old.up; up != nil && sp.s.views[up.id] == up {
				apple.Msg(up.children(), selAddSubview, uintptr(old.native))
			}
		})
	}
	sp.boxes[at] = id
	if v := sp.s.viewOf(id); v != nil {
		v.split = sp
		sp.place(at)
	}
}

// host is the controller column at shows its box in now: the page of
// the collapsed stack, or the expanded column.
func (sp *splitView) host(at int) objc.ID {
	if sp.collapsed {
		return sp.pages[at]
	}
	return sp.hosts[at]
}

// place puts column at's box in the controller that shows it.
func (sp *splitView) place(at int) {
	v := sp.s.viewOf(sp.boxes[at])
	if v == nil || v.split != sp {
		return
	}
	container := sp.containers[sp.host(at)]
	if v.native.Send(selSuperview) != container {
		sp.s.rehome(v.native, func() { container.Send(selAddSubview, v.native) })
	}
	sp.follow(v)
}

// placeBox puts box v, which the batch inserts, where its split shows it
// rather than in its parent.
func (sp *splitView) placeBox(v *view) {
	for at, id := range sp.boxes {
		if id == v.id {
			sp.place(at)
		}
	}
}

// follow moves the bounds of box v's container to the box's frame, so the
// box shows at its column's corner.
func (sp *splitView) follow(v *view) {
	container := v.native.Send(selSuperview)
	if _, ok := sp.containers[sp.controllerOf(container)]; !ok || container == 0 {
		return
	}
	b := objc.Send[apple.CGRect](container, selBounds)
	b.Origin = apple.CGPoint{X: float64(v.frame.Origin.X), Y: float64(v.frame.Origin.Y)}
	container.Send(sel("setBounds:"), b)
}

// controllerOf is the host or page whose container is container.
func (sp *splitView) controllerOf(container objc.ID) objc.ID {
	for c, ct := range sp.containers {
		if ct == container {
			return c
		}
	}
	return 0
}

// fitContainer sizes host c's container to its view within its
// horizontal safe area, clear of a floating sidebar beside it.
func (sp *splitView) fitContainer(c objc.ID) {
	container := sp.containers[c]
	if container == 0 {
		return
	}
	view := c.Send(sel("view"))
	size := objc.Send[apple.CGRect](view, selBounds).Size
	in := objc.Send[edgeInsets](view, sel("safeAreaInsets"))
	size.Width = max(size.Width-in.Left-in.Right, 0)
	b := objc.Send[apple.CGRect](container, selBounds)
	container.Send(selSetFrame, apple.Rect(in.Left, 0, size.Width, size.Height))
	container.Send(sel("setBounds:"), apple.CGRect{Origin: b.Origin, Size: size})
}

// sync makes the controller for the columns there are, and applies what
// the app asks for.
func (sp *splitView) sync() {
	sp.dirty = false
	if sp.closed || sp.boxes[0] == 0 || sp.boxes[2] == 0 {
		return
	}
	sp.controllerForColumns()
	sp.applyCompact()
	sp.applyWidths()
	sp.settle()
}

// controllerForColumns makes the controller, again when the number of
// columns changes.
func (sp *splitView) controllerForColumns() {
	style := splitStyleDouble
	if sp.triple {
		style = splitStyleTriple
	}
	if sp.controller != 0 && objc.Send[int](sp.controller, sel("style")) == style {
		return
	}
	sp.setButton(nil)
	if sp.item != 0 {
		sp.item.Send(selRelease)
		sp.item = 0
	}
	if old := sp.controller; old != 0 {
		old.Send(sel("setDelegate:"), objc.ID(0))
		removeChildController(old)
		delete(splitsOf, old)
		old.Send(selRelease)
	}
	sp.contained = false
	for _, id := range sp.boxes {
		if v := sp.s.viewOf(id); v != nil {
			joinParents(sp.s.leaveParents(v.native))
		}
	}
	c := objc.ID(classSplitController).Send(selAlloc).Send(sel("initWithStyle:"), style)
	splitsOf[c] = sp
	sp.controller = c
	c.Send(sel("setDelegate:"), c)
	c.Send(sel("setPresentsWithGesture:"), true)
	// The pages' headers carry the sidebar button (buttonItem), and UIKit would add its own to them.
	c.Send(sel("setDisplayModeButtonVisibility:"), splitButtonNever)
	for at, host := range sp.hosts {
		if at == 1 && !sp.triple {
			continue
		}
		c.Send(sel("setViewController:forColumn:"), host, splitColumnFor(at))
		// The split wraps a column's controller in a navigation
		// controller: its bar stays hidden, as the pages draw their own.
		if nav := host.Send(sel("navigationController")); nav != 0 {
			nav.Send(sel("setNavigationBarHidden:"), true)
		}
	}
	c.Send(sel("setViewController:forColumn:"), sp.compactNav, splitColumnCompact)
	view := c.Send(sel("view"))
	const flexibleSize = 2 | 16
	view.Send(sel("setAutoresizingMask:"), uint(flexibleSize))
	view.Send(selSetFrame, objc.Send[apple.CGRect](sp.holder, selBounds))
	sp.holder.Send(selAddSubview, view)
	sp.appliedOK, sp.appliedWidths, sp.shown, sp.compactSet, sp.appeared = false, [2][]float64{}, -1, true, false
	sp.collapsed, sp.displaced = false, false
	sp.restCompact()
	for at := range sp.boxes {
		sp.place(at)
	}
	sp.contain()
}

// contain makes the controller a child of the controller showing the
// split, for its appearance, traits and turns, once it is in a window, and
// then the columns' stacks children of theirs.
func (sp *splitView) contain() {
	c := sp.controller
	if c == 0 || sp.holder.Send(sel("window")) == 0 {
		return
	}
	defer sp.joinStacks()
	if c.Send(sel("parentViewController")) != 0 {
		return
	}
	var parent objc.ID
	for r := sp.holder.Send(sel("nextResponder")); r != 0; r = r.Send(sel("nextResponder")) {
		if objc.Send[bool](r, sel("isKindOfClass:"), apple.Class("UIViewController")) {
			parent = r
			break
		}
	}
	if parent == 0 {
		return
	}
	parent.Send(sel("addChildViewController:"), c)
	c.Send(sel("didMoveToParentViewController:"), parent)
	sp.applyCompact()
}

// joinStacks has the columns' stacks join their controllers, which they
// waited for the split to do.
func (sp *splitView) joinStacks() {
	if sp.contained {
		return
	}
	sp.contained = true
	for _, st := range sp.s.navs {
		st.joinParent()
	}
}

// applyCompact collapses the split, or keeps it expanded, as the app's
// "compact" says, by the horizontal size class it gives the controller.
func (sp *splitView) applyCompact() {
	c := sp.controller
	if c == 0 || !sp.compactSet {
		return
	}
	class := sizeClassRegular
	if sp.compact {
		class = sizeClassCompact
	}
	if objc.Send[bool](c, sel("respondsToSelector:"), sel("traitOverrides")) {
		c.Send(sel("traitOverrides")).Send(sel("setHorizontalSizeClass:"), class)
		sp.compactSet = false
		return
	}
	if parent := c.Send(sel("parentViewController")); parent != 0 {
		traits := objc.ID(apple.Class("UITraitCollection")).Send(sel("traitCollectionWithHorizontalSizeClass:"), class)
		parent.Send(sel("setOverrideTraitCollection:forChildViewController:"), traits, c)
		sp.compactSet = false
	}
}

// automaticDimension is UISplitViewControllerAutomaticDimension.
var automaticDimension = func() float64 {
	return math.Float64frombits(uint64(apple.Global(uikitPath, "UISplitViewControllerAutomaticDimension")))
}

// applyWidths gives the controller the columns' widths that changed
// since it last had them; an unset bound is UIKit's own.
func (sp *splitView) applyWidths() {
	c := sp.controller
	if c == 0 {
		return
	}
	names := [2]string{"Primary", "Supplementary"}
	for i, w := range sp.widths {
		if i == 1 && !sp.triple || slices.Equal(w, sp.appliedWidths[i]) {
			continue
		}
		dim := func(at int) float64 {
			if len(w) == 3 && w[at] > 0 {
				return w[at]
			}
			return automaticDimension()
		}
		setMin := func() { c.Send(sel("setMinimum"+names[i]+"ColumnWidth:"), dim(0)) }
		setMax := func() { c.Send(sel("setMaximum"+names[i]+"ColumnWidth:"), dim(2)) }
		// Raising the minimum past the last maximum sets the maximum
		// first, so the bounds never cross.
		if prev := sp.appliedWidths[i]; len(prev) == 3 && len(w) == 3 && prev[2] > 0 && w[0] > prev[2] {
			setMax()
			setMin()
		} else {
			setMin()
			setMax()
		}
		c.Send(sel("setPreferred"+names[i]+"ColumnWidth:"), dim(1))
		sp.appliedWidths[i] = slices.Clone(w)
	}
}

// settle moves the boxes as the split collapsed or expanded, applies the
// app's visibility and reports where the columns are.
func (sp *splitView) settle() {
	c := sp.controller
	if c == 0 || sp.closed {
		return
	}
	request := [2]int{sp.requested, sp.revision}
	collapsed := objc.Send[bool](c, sel("isCollapsed"))
	if collapsed != sp.collapsed {
		sp.collapsed = collapsed
		if collapsed {
			sp.compactCount = splitCompactColumns(sp.requested, sp.triple)
			sp.applied, sp.appliedOK = request, true
			sp.setPages(false)
		} else {
			// The expanded split shows the app's visibility again.
			sp.appliedOK = false
		}
		for at := range sp.boxes {
			sp.place(at)
		}
	}
	if sp.collapsed {
		if !sp.appliedOK || sp.applied != request {
			sp.applied, sp.appliedOK = request, true
			sp.compactCount = splitCompactColumns(sp.requested, sp.triple)
			sp.setPages(true)
		}
	} else {
		if sp.compactMoving || sp.behind != 0 {
			sp.restCompact()
		}
		sp.applyVisibility()
		sp.fitColumns()
	}
	sp.updateButton()
	sp.report()
}

// columnsShown are the columns there are, in order.
func (sp *splitView) columnsShown() []int {
	return splitColumnsShown(sp.triple)
}

// setPages gives the collapsed stack the pages of its first compactCount
// columns.
func (sp *splitView) setPages(animated bool) {
	cols := sp.columnsShown()
	n := min(sp.compactCount, len(cols))
	want := make([]objc.ID, n)
	for i, at := range cols[:n] {
		want[i] = sp.pages[at]
	}
	current := sp.compactNav.Send(sel("viewControllers"))
	if int(objc.Send[uint](current, sel("count"))) == len(want) && startsWith(want, current) {
		if !sp.compactMoving {
			sp.restCompact()
		}
		return
	}
	pages := objc.ID(apple.Class("NSMutableArray")).Send(selNew)
	for _, p := range want {
		pages.Send(sel("addObject:"), p)
	}
	prevTop := sp.compactNav.Send(sel("topViewController"))
	slides := animated && n > 0 && prevTop != 0 && prevTop != want[n-1] &&
		sp.holder.Send(sel("window")) != 0 && !sp.s.motionReduced()
	if slides {
		sp.beginCompactSlide(cols[n-1])
	} else {
		sp.restCompact()
	}
	sp.compactNav.Send(sel("setViewControllers:animated:"), pages, slides)
	sp.compactSyncing = false
	pages.Send(selRelease)
	if slides && sp.compactNav.Send(sel("transitionCoordinator")) == 0 {
		sp.restCompact()
	}
}

// pageColumn returns the column index whose collapsed page controller is c,
// or -1 for none.
func (sp *splitView) pageColumn(c objc.ID) int {
	if c == 0 {
		return -1
	}
	return slices.Index(sp.pages[:], c)
}

// beginCompactSlide records a programmatic compactNav transition arriving at
// column at and sets the backdrop behind the sliding columns before UIKit
// begins animating.
func (sp *splitView) beginCompactSlide(at int) {
	sp.compactGen++
	sp.compactMoving, sp.compactSwiping, sp.compactSyncing = true, false, true
	sp.compactArriving = at
	sp.fillCompact()
}

// restCompact ends any compactNav slide and gives it back its own background
// once columns rest or expand.
func (sp *splitView) restCompact() {
	sp.compactGen++
	sp.compactMoving, sp.compactSwiping, sp.compactSyncing = false, false, false
	sp.compactArriving = -1
	sp.fillCompact()
}

// settleCompact ends the genth compactNav slide transition unless a newer
// transition replaced it.
func (sp *splitView) settleCompact(gen int) {
	if sp.closed || gen != sp.compactGen || !sp.compactMoving {
		return
	}
	sp.restCompact()
}

// compactWillShow tracks animated transitions in compactNav (programmatic and
// interactive edge-swipe pops) so compactNav's background matches the arriving
// column while UIKit rounds column corners, until the slide ends.
func (sp *splitView) compactWillShow(controller objc.ID, animated bool) {
	at := sp.pageColumn(controller)
	co := sp.compactNav.Send(sel("transitionCoordinator"))
	if !sp.collapsed || !animated || co == 0 || at < 0 {
		return
	}
	if sp.compactSwiping {
		// Returning to the top column after a cancelled interactive swipe.
		sp.compactArriving = at
		sp.fillCompact()
		return
	}
	if !sp.compactSyncing {
		sp.compactGen++
		sp.compactMoving = true
		sp.compactSwiping = objc.Send[bool](co, sel("isInteractive"))
		sp.compactArriving = at
		sp.fillCompact()
	}
	gen := sp.compactGen
	if sp.compactSwiping {
		from := sp.pageColumn(co.Send(sel("viewControllerForKey:"), apple.Global(uikitPath, "UITransitionContextFromViewControllerKey")))
		released := objcblock.New(func(_ objc.Block, context objc.ID) {
			if !sp.closed && gen == sp.compactGen && sp.compactSwiping && objc.Send[bool](context, sel("isCancelled")) && from >= 0 {
				sp.compactArriving = from
				sp.fillCompact()
			}
		})
		co.Send(sel("notifyWhenInteractionChangesUsingBlock:"), released)
		released.Release()
	}
	done := objcblock.New(func(objc.Block, objc.ID) {
		sp.settleCompact(gen)
	})
	if !objc.Send[bool](co, sel("animateAlongsideTransition:completion:"), objc.ID(0), done) {
		apple.OnMain(func() { sp.settleCompact(gen) })
	}
	done.Release()
}

// fillCompact sets compactNav's view background to the arriving column's
// opaque background while columns slide, hiding the split's system background
// behind UIKit's rounded corners, and gives it back UIKit's own at rest.
func (sp *splitView) fillCompact() {
	color := compactSplitBackdrop(sp.collapsed, sp.compactMoving, sp.compactArriving, sp.columnBackground)
	if color == sp.behind {
		return
	}
	was := sp.behind
	sp.behind = color
	view := sp.compactNav.Send(sel("view"))
	if color == 0 {
		view.Send(sel("setBackgroundColor:"), sp.ownBehind)
		sp.releaseOwnBehind()
		return
	}
	if was == 0 {
		sp.ownBehind = view.Send(sel("backgroundColor")).Send(sel("retain"))
	}
	view.Send(sel("setBackgroundColor:"), uiColor(color))
}

func (sp *splitView) releaseOwnBehind() {
	if sp.ownBehind != 0 {
		sp.ownBehind.Send(selRelease)
		sp.ownBehind = 0
	}
}

// columnBackground returns the opaque background color column at shows, from
// its box, its stack, its top screen, or a covering child.
func (sp *splitView) columnBackground(at int) driver.Color {
	if at < 0 || at >= len(sp.boxes) {
		return 0
	}
	box := sp.s.viewOf(sp.boxes[at])
	if box == nil {
		return 0
	}
	return columnBackdropColor(sp.backdropNode(box, false))
}

func (sp *splitView) backdropNode(v *view, topScreen bool) columnBackdropNode {
	n := columnBackdropNode{
		Kind:      v.kind,
		Style:     v.viewStyle(),
		Frame:     v.frame,
		TopScreen: topScreen,
	}
	if v.kind != driver.KindView {
		return n
	}
	if st := sp.s.navs[v]; st != nil {
		if top := st.top(); top != nil {
			n.Children = []columnBackdropNode{sp.backdropNode(top, true)}
		}
		return n
	}
	inner := driver.Bounds{Size: v.frame.Size}
	for _, child := range v.kids {
		if child.split != nil || child.bar != nil || child.kind == driver.KindModal {
			continue
		}
		if coversBounds(child.frame, inner) {
			n.Children = append(n.Children, sp.backdropNode(child, false))
		}
	}
	return n
}

// applyVisibility shows the app's visibility while expanded, when it changed since it was last applied or the component asks to show it again: as the preferred display mode, animated in a window, and by showing and hiding the columns where that leaves others showing, over what the user showed or in a window too narrow for all of them beside each other.
func (sp *splitView) applyVisibility() {
	request := [2]int{sp.requested, sp.revision}
	if sp.appliedOK && sp.applied == request {
		return
	}
	sp.applied, sp.appliedOK = request, true
	c := sp.controller
	visibility, triple := sp.requested, sp.triple
	behavior := objc.Send[int](c, sel("splitBehavior"))
	restores := sp.displaced && visibility != splitAll
	if restores {
		behavior = splitBehaviorOverlay
	}
	mode := splitDisplayMode(visibility, triple, behavior)
	sp.shown = visibility
	sp.animate(func() {
		if restores {
			sp.displace(false)
		}
		c.Send(sel("setPreferredDisplayMode:"), mode)
		if !objc.Send[bool](c, sel("isCollapsed")) && splitVisibilityOf(objc.Send[int](c, sel("displayMode")), triple) != visibility {
			showSplitColumns(c, visibility, triple)
		}
		sp.fitColumns()
	})
}

// animate runs apply, which changes what the split shows, animated in a window.
func (sp *splitView) animate(apply func()) {
	c, change := sp.controller, apply
	apply = func() {
		was := sp.applying
		sp.applying = true
		change()
		sp.applying = was
	}
	if c.Send(sel("viewIfLoaded")) == 0 || sp.holder.Send(sel("window")) == 0 || sp.s.motionReduced() {
		apply()
		return
	}
	block := objcblock.New(func(objc.Block) { apply() })
	objc.ID(apple.Class("UIView")).Send(sel("animateWithDuration:animations:"), 0.3, block)
	block.Release()
}

// needsDisplacing reports whether the split does not show the sidebar it was asked for because it has no room for it over the detail beside the content. Before iOS 26 UIKit shows the content alone there, unless the two move the detail aside.
func (sp *splitView) needsDisplacing() bool {
	return !hasGlass() && sp.triple && !sp.displaced && sp.displayed() != splitAll &&
		!splitColumnsOverlay(objc.Send[apple.CGRect](sp.holder, selBounds).Size.Width, sp.widths)
}

// displaceDetail shows the sidebar and the content beside each other, the detail moved aside.
func (sp *splitView) displaceDetail() {
	sp.displace(true)
	sp.controller.Send(sel("setPreferredDisplayMode:"), splitModeTwoDisplace)
}

// displace has the sidebar and content move the detail aside, or has UIKit choose how the columns show again.
func (sp *splitView) displace(on bool) {
	behavior := splitBehaviorAutomatic
	if on {
		behavior = splitBehaviorDisplace
		sp.displacedAt = objc.Send[apple.CGRect](sp.holder, selBounds).Size.Width
	}
	sp.displaced = on
	sp.controller.Send(sel("setPreferredSplitBehavior:"), behavior)
}

// fitColumns keeps the sidebar the split was asked for showing at any width (needsDisplacing). A split that gets another width has UIKit choose how again.
func (sp *splitView) fitColumns() {
	c := sp.controller
	width := objc.Send[apple.CGRect](sp.holder, selBounds).Size.Width
	if width <= 0 || sp.collapsed || sp.shown != splitAll || sp.holder.Send(sel("window")) == 0 || sp.displaced && width == sp.displacedAt {
		return
	}
	was := sp.applying
	sp.applying = true
	defer func() { sp.applying = was }()
	if sp.displaced {
		sp.displace(false)
		c.Send(sel("setPreferredDisplayMode:"), splitDisplayMode(splitAll, true, objc.Send[int](c, sel("splitBehavior"))))
	}
	if sp.needsDisplacing() {
		sp.displaceDetail()
	}
}

// showSplitColumns shows the columns visibility shows and hides the
// others.
func showSplitColumns(c objc.ID, visibility int, triple bool) {
	switch {
	case visibility == splitDetailOnly:
		if triple {
			c.Send(sel("hideColumn:"), splitColumnSupplementary)
		}
		c.Send(sel("hideColumn:"), splitColumnPrimary)
	case visibility == splitDouble && triple:
		c.Send(sel("showColumn:"), splitColumnSupplementary)
		c.Send(sel("hideColumn:"), splitColumnPrimary)
	default:
		c.Send(sel("showColumn:"), splitColumnPrimary)
	}
}

// displayModeChanged reports what the expanded split is about to show,
// unless it is the app's visibility.
func (sp *splitView) displayModeChanged(mode int) {
	shown := splitVisibilityOf(mode, sp.triple)
	if shown < 0 || !sp.userMayShow(shown) {
		return
	}
	if hasGlass() {
		sp.userShows(shown)
		return
	}
	if sp.applying {
		return
	}
	// Before iOS 26 UIKit hides the sidebar as the window starts to turn, which is no column the user hid, and shows it again once it has turned.
	width := sp.windowWidth()
	apple.OnMain(func() {
		if !sp.closed && sp.controller != 0 && sp.userMayShow(shown) && sp.windowWidth() == width {
			sp.userShows(shown)
		}
	})
}

// userMayShow reports whether showing visibility shown can be the user's doing. Collapsing changes the mode too, which is no column the user showed.
func (sp *splitView) userMayShow(shown int) bool {
	return shown != sp.shown && !sp.collapsed && !objc.Send[bool](sp.controller, sel("isCollapsed")) && !sp.compact && sp.appeared
}

// windowWidth is the width of the window the split is in, 0 outside one.
func (sp *splitView) windowWidth() float64 {
	window := sp.holder.Send(sel("window"))
	if window == 0 {
		return 0
	}
	return objc.Send[apple.CGRect](window, selBounds).Size.Width
}

// userShows reports that the user or the system shows visibility shown.
func (sp *splitView) userShows(shown int) {
	sp.shown = shown
	sp.updateButtonAfter()
	if shown == sp.requested {
		return
	}
	sp.cx.Emit("visibility", splitNames[shown])
}

// compactShown follows the collapsed stack after the user went back: the
// column on top shows.
func (sp *splitView) compactShown() {
	n := int(objc.Send[uint](sp.compactNav.Send(sel("viewControllers")), sel("count")))
	sp.updateButton()
	sp.report()
	if !sp.collapsed || n <= 0 || n >= sp.compactCount {
		return
	}
	sp.compactCount = n
	sp.cx.Emit("compactColumn", sp.columnsShown()[n-1])
}

// canGoBackColumn reports whether the collapsed stack goes back a column:
// it shows more than one, and the top one's stack is at its first page.
func (sp *splitView) canGoBackColumn() bool {
	if !sp.collapsed || sp.compactCount < 2 {
		return false
	}
	top := sp.columnsShown()[sp.compactCount-1]
	screen := sp.topScreen(top)
	return screen == nil || (!screen.bar.config.CanGoBack && !screen.bar.config.NoPopOnSwipe && !screen.bar.config.NoPopOnBack)
}

// goBackColumn goes back from column at's first page to the column
// before, as the back button on it asks.
func (sp *splitView) goBackColumn() {
	if !sp.canGoBackColumn() {
		return
	}
	controllers := sp.compactNav.Send(sel("viewControllers"))
	count := int(objc.Send[uint](controllers, sel("count")))
	animated := count >= 2 && sp.holder.Send(sel("window")) != 0 && !sp.s.motionReduced()
	if animated {
		if at := sp.pageColumn(controllers.Send(sel("objectAtIndex:"), uint(count-2))); at >= 0 {
			sp.beginCompactSlide(at)
		} else {
			animated = false
		}
	}
	sp.compactNav.Send(sel("popViewControllerAnimated:"), animated)
	sp.compactSyncing = false
	if animated && sp.compactNav.Send(sel("transitionCoordinator")) == 0 {
		sp.restCompact()
	}
}

// columnOf is the column whose box holds screen v directly (no screen
// between them), -1 for none.
func (sp *splitView) columnOf(v *view) int {
	for p := v.up; p != nil; p = p.up {
		if p.split == sp {
			return slices.Index(sp.boxes[:], p.id)
		}
		if p.bar != nil {
			return -1
		}
	}
	return -1
}

// topScreen is the top page of column at's stack: the top screen of the
// first stack in its box.
func (sp *splitView) topScreen(at int) *view {
	box := sp.s.viewOf(sp.boxes[at])
	if box == nil {
		return nil
	}
	var find func(native objc.ID) *view
	find = func(native objc.ID) *view {
		for _, sub := range apple.Subviews(native) {
			if st := navStacks[sub]; st != nil {
				return st.top()
			}
			if found := find(sub); found != nil {
				return found
			}
		}
		return nil
	}
	return find(box.native)
}

// backTitle is the title of the back button screen v's header shows to
// the column before, in the collapsed split: v is its column's first page
// over another column's.
func (sp *splitView) backTitle(v *view) (string, bool) {
	if !sp.collapsed {
		return "", false
	}
	at := sp.columnOf(v)
	cols := sp.columnsShown()
	i := slices.Index(cols, at)
	if i <= 0 || i >= sp.compactCount {
		return "", false
	}
	if st := sp.s.stackOf(v); st != nil && st.first() != v {
		return "", false
	}
	if before := sp.topScreen(cols[i-1]); before != nil {
		return before.bar.config.Title, true
	}
	return "", true
}

// updateButtonAfter puts the sidebar button where the split shows it once
// UIKit has changed its display mode.
func (sp *splitView) updateButtonAfter() {
	apple.OnMain(func() {
		if !sp.closed {
			sp.updateButton()
		}
	})
}

// updateButton gives the sidebar button to the top page of the first
// column the expanded split shows, and the columns' first pages their way
// back while it is collapsed.
func (sp *splitView) updateButton() {
	for _, at := range sp.columnsShown() {
		if screen := sp.topScreen(at); screen != nil {
			sp.s.refreshSplitBack(screen)
		}
	}
	if sp.collapsed || sp.controller == 0 {
		sp.setButton(nil)
		return
	}
	first := splitDetailOnly + 1
	switch sp.visibility() {
	case splitAll:
		first = 0
	case splitDouble:
		first = 1
	}
	cols := sp.columnsShown()
	at := cols[len(cols)-1]
	if first == 0 {
		at = 0
	} else if first == 1 && sp.triple {
		at = 1
	}
	sp.setButton(sp.topScreen(at))
	sp.labelItem()
}

// setButton moves the sidebar button into screen v's header.
func (sp *splitView) setButton(v *view) {
	if sp.button == v {
		return
	}
	old := sp.button
	sp.button = v
	if old != nil && old.bar != nil {
		sp.s.setSplitItems(old, false)
	}
	if v != nil {
		sp.s.setSplitItems(v, false)
	}
}

// buttonItem is the sidebar button for screen v's header, 0 for none:
// the split's displayModeButtonItem stays blank outside its own
// navigation bars, so the button is the split's sidebar symbol, which
// shows or hides the sidebar as that one does.
func (sp *splitView) buttonItem(v *view) objc.ID {
	if sp.button != v || sp.controller == 0 {
		return 0
	}
	if sp.item == 0 {
		image := objc.ID(apple.Class("UIImage")).Send(sel("systemImageNamed:"), apple.NSString("sidebar.leading"))
		const plain = 0
		sp.item = objc.ID(apple.Class("UIBarButtonItem")).Send(selAlloc).Send(sel("initWithImage:style:target:action:"),
			image, plain, sp.controller, sel("nsgoToggleSidebar:"))
	}
	sp.labelItem()
	return sp.item
}

// sidebarShown reports whether the expanded split shows its sidebar.
func (sp *splitView) sidebarShown() bool {
	return sp.controller != 0 && sp.visibility() == splitAll
}

// displayed is the visibility UIKit's display mode shows now.
func (sp *splitView) displayed() int {
	return splitVisibilityOf(objc.Send[int](sp.controller, sel("displayMode")), sp.triple)
}

// visibility is displayed, or before iOS 26 the visibility the split is on its way to: the display mode follows only as the columns rest there, which UIKit tells nobody.
func (sp *splitView) visibility() int {
	switch {
	case hasGlass() || sp.shown < 0:
		return sp.displayed()
	case sp.shown == splitDouble && !sp.triple:
		return splitAll
	}
	return sp.shown
}

// labelItem says what the sidebar button does now.
func (sp *splitView) labelItem() {
	if sp.item == 0 {
		return
	}
	label := sp.labels[0]
	if sp.sidebarShown() {
		label = sp.labels[1]
	}
	sp.item.Send(sel("setAccessibilityLabel:"), apple.NSString(label))
}

// toggleSidebar shows the sidebar, or hides it, as the user's press on
// its button asks.
func (sp *splitView) toggleSidebar() {
	if sp.controller == 0 {
		return
	}
	switch {
	case sp.displaced:
		sp.animate(func() {
			sp.displace(false)
			sp.controller.Send(sel("setPreferredDisplayMode:"), splitModeOneOver)
		})
		sp.userShows(splitDouble)
	case sp.sidebarShown():
		sp.controller.Send(sel("hideColumn:"), splitColumnPrimary)
	default:
		sp.controller.Send(sel("showColumn:"), splitColumnPrimary)
		if sp.needsDisplacing() {
			sp.animate(sp.displaceDetail)
			sp.userShows(splitAll)
		}
	}
	sp.updateButtonAfter()
}

// report sends where each column's box shows, in the view, when it
// changed: its controller's view, within its horizontal safe area.
func (sp *splitView) report() {
	c := sp.controller
	if c == 0 || sp.closed {
		return
	}
	root := c.Send(sel("viewIfLoaded"))
	if root == 0 {
		return
	}
	whole := objc.Send[apple.CGRect](root, selBounds)
	frames := map[string][]float64{}
	for _, at := range sp.columnsShown() {
		host := sp.host(at)
		f := whole
		if view := host.Send(sel("viewIfLoaded")); view != 0 && view.Send(sel("window")) != 0 {
			// A column reaches under the floating sidebar beside it, which
			// its safe area keeps the box clear of; the pages' headers keep
			// clear of the top and bottom themselves.
			b := objc.Send[apple.CGRect](view, selBounds)
			in := objc.Send[edgeInsets](view, sel("safeAreaInsets"))
			b.Origin.X += in.Left
			b.Size.Width -= in.Left + in.Right
			f = objc.Send[apple.CGRect](view, sel("convertRect:toView:"), b, root)
		}
		if f.Size.Width <= 0 || f.Size.Height <= 0 {
			continue
		}
		frames[splitColumnNames[at]] = []float64{f.Origin.X, f.Origin.Y, f.Size.Width, f.Size.Height}
	}
	if len(frames) == 0 || splitFramesEqual(frames, sp.reported) {
		return
	}
	sp.reported = frames
	sp.cx.Emit("layout", frames)
}

// settleSplits moves each split's sidebar button and ways back to the
// columns' top pages after a batch, which may have pushed or popped them.
func (s *surface) settleSplits() {
	for sp := range s.splits {
		if sp.dirty {
			sp.sync()
		}
		if sp.compactMoving {
			// The batch may have changed the arriving column's color or page.
			sp.fillCompact()
		}
		sp.updateButton()
	}
	s.syncStacks(nil)
}

// splitOf is the split showing screen v as a column's page, nil for none.
func (s *surface) splitOf(v *view) *splitView {
	for p := v.up; p != nil; p = p.up {
		if p.split != nil {
			return p.split
		}
	}
	return nil
}

// refreshSplitBack sets screen v's header items again if its way back to
// a column or its sidebar button changed.
func (s *surface) refreshSplitBack(v *view) {
	if v.bar == nil {
		return
	}
	s.setSplitItems(v, false)
}

// splitBack is the way back screen v's header shows to the column before
// in a collapsed split.
func (s *surface) splitBack(v *view) (string, bool) {
	if sp := s.splitOf(v); sp != nil && !v.bar.config.CanGoBack {
		return sp.backTitle(v)
	}
	return "", false
}

// splitButton is the sidebar button screen v's header carries, 0 for
// none.
func (s *surface) splitButton(v *view) objc.ID {
	if sp := s.splitOf(v); sp != nil {
		return sp.buttonItem(v)
	}
	return 0
}

// splitGoBack goes back from screen v to the column before, reporting
// whether it did.
func (s *surface) splitGoBack(v *view) bool {
	sp := s.splitOf(v)
	if sp == nil || v.bar.config.CanGoBack {
		return false
	}
	if _, ok := sp.backTitle(v); !ok {
		return false
	}
	sp.goBackColumn()
	return true
}
