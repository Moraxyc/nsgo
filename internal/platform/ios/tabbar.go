//go:build ios

package ios

import (
	"structs"
	"sync"

	"github.com/ebitengine/purego/objc"

	"github.com/nsgo-dev/nsgo/internal/driver"
	"github.com/nsgo-dev/nsgo/internal/platform/apple"
	"github.com/nsgo-dev/nsgo/mobile/locales"
)

// directionalEdgeInsets is NSDirectionalEdgeInsets.
type directionalEdgeInsets struct {
	_                              structs.HostLayout
	Top, Leading, Bottom, Trailing float64
}

const (
	uiImageOrientationUp               = 0
	uiImageRenderingModeAlwaysOriginal = 1
	uiImageRenderingModeAlwaysTemplate = 2
)

// tabBar is core.TabBar's component, which the backend registers itself
// as NSH's system_tab_bar.rs: a UITabBar on the bottom edge, or a vertical
// UIKit bar on the leading or trailing edge, their icons SF Symbols or SVG
// template images, or either in a tab's own color, reporting the user's choice
// as "change".
type tabBar struct {
	cx        *driver.NativeContext
	container objc.ID
	bar       objc.ID
	rail      objc.ID
	backdrop  objc.ID
	separator objc.ID
	stack     objc.ID
	buttons   []objc.ID
	items     []objc.ID
	specs     []tabBarItemSpec
	scale     float64
	label     string
	tint      driver.Color
	edge      tabBarEdge
	metrics   tabBarSizing
	badges    driver.TabBadges
	// marks are the rail buttons' badge labels, one per button.
	marks []objc.ID
	// selected is the selected tab's index, kept for props in any order.
	selected int
	// labelsHidden hides visible tab titles while keeping accessibility labels.
	labelsHidden bool
}

var (
	tabBars          = map[objc.ID]*tabBar{}
	tabBarContainers = map[objc.ID]*tabBar{}
	tabBarButtons    = map[objc.ID]*tabBar{}
	tabBarDelegate   objc.ID
	classTabBarHost  objc.Class
	tabBarClass      objc.Class
)

func registerTabBar() {
	recheck := func(self objc.ID) {
		if t := tabBars[self]; t != nil {
			t.placeItemImages()
			t.measure()
		}
	}
	tabBarClass = register("NsgoTabBar", apple.Class("UITabBar"), nil, []objc.MethodDef{
		{Cmd: sel("didMoveToWindow"), Fn: func(self objc.ID, cmd objc.SEL) {
			apple.Super(self, cmd)
			recheck(self)
		}},
		{Cmd: sel("safeAreaInsetsDidChange"), Fn: func(self objc.ID, cmd objc.SEL) {
			apple.Super(self, cmd)
			recheck(self)
		}},
		{Cmd: sel("layoutSubviews"), Fn: func(self objc.ID, cmd objc.SEL) {
			apple.Super(self, cmd)
			recheck(self)
		}},
		{Cmd: sel("traitCollectionDidChange:"), Fn: func(self objc.ID, cmd objc.SEL, previous objc.ID) {
			apple.Super(self, cmd, previous)
			recheck(self)
		}},
	})
	class := register("NsgoTabBarDelegate", apple.Class("NSObject"),
		[]*objc.Protocol{objc.GetProtocol("UITabBarDelegate")}, []objc.MethodDef{
			{Cmd: sel("tabBar:didSelectItem:"), Fn: func(_ objc.ID, _ objc.SEL, bar, item objc.ID) {
				t := tabBars[bar]
				if t == nil {
					return
				}
				for i, it := range t.items {
					if it == item && t.cx != nil {
						t.selected = i
						t.cx.Emit("change", float64(i))
					}
				}
			}},
			{Cmd: sel("nsgoTabBarButtonTapped:"), Fn: func(_ objc.ID, _ objc.SEL, sender objc.ID) {
				t := tabBarButtons[sender]
				if t == nil {
					return
				}
				for i, b := range t.buttons {
					if b == sender {
						t.selected = i
						t.showSelected()
						t.cx.Emit("change", float64(i))
						return
					}
				}
			}},
		})
	tabBarDelegate = objc.ID(class).Send(selNew)
	classTabBarHost = register("NsgoTabBarContainer", apple.Class("UIView"), nil, []objc.MethodDef{
		{Cmd: sel("layoutSubviews"), Fn: func(self objc.ID, cmd objc.SEL) {
			apple.Super(self, cmd)
			if t := tabBarContainers[self]; t != nil {
				t.layoutSubviews()
			}
		}},
		{Cmd: sel("safeAreaInsetsDidChange"), Fn: func(self objc.ID, cmd objc.SEL) {
			apple.Super(self, cmd)
			if t := tabBarContainers[self]; t != nil {
				t.measure()
				t.layoutSubviews()
			}
		}},
	})
}

func newTabBar(cx *driver.NativeContext) driver.NativeComponent {
	if tabBarDelegate == 0 {
		registerTabBar()
	}
	t := &tabBar{
		cx:        cx,
		container: objc.ID(classTabBarHost).Send(selNew),
		bar:       objc.ID(tabBarClass).Send(selNew),
	}
	t.bar.Send(selSetDeleg, tabBarDelegate)
	// The bar never has an empty size, here or in layoutSubviews: UIKit keeps the unselected titles it first lays out in one at no width.
	fit := objc.Send[apple.CGSize](t.bar, sel("sizeThatFits:"), apple.CGSize{Width: defaultTabBarWidth})
	t.bar.Send(selSetFrame, apple.Rect(0, 0, defaultTabBarWidth, max(fit.Height, defaultTabBarHeight)))
	t.container.Send(selAddSubview, t.bar)
	tabBars[t.bar] = t
	tabBarContainers[t.container] = t
	t.measure()
	return t
}

func (t *tabBar) rtl() bool {
	const rightToLeft = 1
	host := t.container
	if host == 0 {
		host = t.bar
	}
	if host == 0 || !objc.Send[bool](host, sel("respondsToSelector:"), sel("effectiveUserInterfaceLayoutDirection")) {
		return false
	}
	return objc.Send[int](host, sel("effectiveUserInterfaceLayoutDirection")) == rightToLeft
}

func (t *tabBar) safeInsets() edgeInsets {
	host := t.container
	if host == 0 {
		host = t.bar
	}
	if host != 0 && objc.Send[objc.ID](host, sel("window")) != 0 {
		return objc.Send[edgeInsets](host, sel("safeAreaInsets"))
	}
	app := objc.ID(apple.Class("UIApplication")).Send(sel("sharedApplication"))
	if window := objc.Send[objc.ID](app, sel("keyWindow")); window != 0 {
		return objc.Send[edgeInsets](window, sel("safeAreaInsets"))
	}
	return edgeInsets{}
}

// measure reports the vertical bar's width on a leading or trailing edge, or asks UIKit for the bottom bar's natural height at its current placement, width, safe area and traits, reporting only changed heights. Before attachment it reports the bar's own fitted height without guessing the key window's bottom safe area; once attached and laid out, UIKit's sizeThatFits: is the authority: a classic bar's adds the bottom safe area it overlaps, while iOS 26's floating bar answers one height at every placement (83 points on an iPhone, detached too), so there it changes only with width and traits.
func (t *tabBar) measure() {
	if t.cx == nil {
		return
	}
	if t.edge != tabBarEdgeBottom || t.bar == 0 {
		// A later bottom edge reports its height afresh.
		t.metrics = tabBarSizing{}
		in := t.safeInsets()
		t.cx.SetSize(tabBarNaturalSize(t.edge, 0, t.rtl(), in.Left, in.Right, 0))
		return
	}
	attached := objc.Send[objc.ID](t.bar, sel("window")) != 0
	bounds := objc.Send[apple.CGRect](t.bar, selBounds)
	if t.container != 0 && t.bar.Send(sel("superview")) == t.container {
		// The bar keeps its last size in a container without one.
		if c := objc.Send[apple.CGRect](t.container, selBounds); c.Size.Width <= 0 || c.Size.Height <= 0 {
			bounds = c
		}
	}
	width, ok := t.metrics.measureWidth(attached, bounds.Size.Width, bounds.Size.Height)
	if !ok && t.metrics.hasReported {
		return
	}
	if !ok {
		// Back from a vertical edge while collapsed, the bar has no bottom frame yet; report its detached height so layout gives it one.
		width = defaultTabBarWidth
	}
	fit := objc.Send[apple.CGSize](t.bar, sel("sizeThatFits:"), apple.CGSize{Width: width})
	if h, changed := t.metrics.update(fit.Height); changed {
		t.cx.SetSize(driver.Size{Height: h})
	}
}

func (t *tabBar) View() any {
	if t.container != 0 {
		return t.container
	}
	return t.bar
}

func (t *tabBar) layoutSubviews() {
	if t.container == 0 {
		return
	}
	bounds := objc.Send[apple.CGRect](t.container, selBounds)
	vertical := t.edge == tabBarEdgeLeading || t.edge == tabBarEdgeTrailing
	if t.bar != 0 {
		t.bar.Send(selSetHidden, vertical)
		if !vertical && bounds.Size.Width > 0 && bounds.Size.Height > 0 {
			t.bar.Send(selSetFrame, bounds)
		}
	}
	if !vertical {
		if t.rail != 0 {
			t.rail.Send(selSetHidden, true)
		}
		return
	}
	t.ensureRail()
	t.rail.Send(selSetHidden, false)
	t.rail.Send(selSetFrame, bounds)
	t.backdrop.Send(selSetFrame, bounds)
	sepX := verticalBarSeparatorX(t.edge, t.rtl(), bounds.Size.Width)
	t.separator.Send(selSetFrame, apple.Rect(sepX, 0, 1, bounds.Size.Height))
	in := objc.Send[edgeInsets](t.container, sel("safeAreaInsets"))
	left := in.Left + 4
	right := in.Right + 4
	top := in.Top + 8
	bottom := in.Bottom + 8
	w := max(bounds.Size.Width-left-right, 0)
	h := max(bounds.Size.Height-top-bottom, 0)
	t.stack.Send(selSetFrame, apple.Rect(left, top, w, h))
	t.stack.Send(sel("layoutIfNeeded"))
	t.placeMarks()
}

// ensureRail lazily builds the vertical bar hierarchy (Liquid Glass or system
// chrome backdrop, hairline inner separator, and vertical UIStackView of tabs).
func (t *tabBar) ensureRail() {
	if t.rail != 0 || t.container == 0 {
		return
	}
	t.rail = objc.ID(apple.Class("UIView")).Send(selNew)
	t.rail.Send(selSetAccessibilityTraits, traits["TabBar"])
	t.rail.Send(sel("setAccessibilityLabel:"), nsOrNil(t.label))

	var effect objc.ID
	if hasGlass() {
		effect = objc.ID(apple.Class("UIGlassEffect")).Send(sel("effectWithStyle:"), 0)
	} else {
		const systemChromeMaterial = 10
		effect = objc.ID(apple.Class("UIBlurEffect")).Send(sel("effectWithStyle:"), systemChromeMaterial)
	}
	t.backdrop = objc.ID(apple.Class("UIVisualEffectView")).Send(selAlloc).Send(sel("initWithEffect:"), effect)
	t.rail.Send(selAddSubview, t.backdrop)

	t.separator = objc.ID(apple.Class("UIView")).Send(selNew)
	uiColorClass := objc.ID(apple.Class("UIColor"))
	var sepColor objc.ID
	if objc.Send[bool](uiColorClass, sel("respondsToSelector:"), sel("separatorColor")) {
		sepColor = uiColorClass.Send(sel("separatorColor"))
	} else {
		sepColor = uiColorClass.Send(sel("grayColor"))
	}
	t.separator.Send(sel("setBackgroundColor:"), sepColor)
	t.rail.Send(selAddSubview, t.separator)

	t.stack = objc.ID(apple.Class("UIStackView")).Send(selNew)
	const (
		axisVertical            = 1
		alignmentFill           = 0
		distributionFillEqually = 1
	)
	t.stack.Send(sel("setAxis:"), axisVertical)
	t.stack.Send(sel("setAlignment:"), alignmentFill)
	t.stack.Send(sel("setDistribution:"), distributionFillEqually)
	t.stack.Send(sel("setSpacing:"), float64(4))
	t.rail.Send(selAddSubview, t.stack)

	t.container.Send(selAddSubview, t.rail)
	t.rebuildRailButtons()
	t.showSelected()
}

func (t *tabBar) clearRailButtons() {
	for _, b := range t.buttons {
		delete(tabBarButtons, b)
		if t.stack != 0 {
			t.stack.Send(sel("removeArrangedSubview:"), b)
		}
		b.Send(selRemoveFromSuperview)
		b.Send(selRelease)
	}
	for _, m := range t.marks {
		m.Send(selRelease)
	}
	t.buttons, t.marks = t.buttons[:0], t.marks[:0]
}

func (t *tabBar) rebuildRailButtons() {
	if t.stack == 0 {
		return
	}
	t.clearRailButtons()
	const touchUpInside = 1 << 6
	for range t.specs {
		btn := objc.ID(apple.Class("UIButton")).Send(selNew)
		btn.Send(sel("addTarget:action:forControlEvents:"), tabBarDelegate, sel("nsgoTabBarButtonTapped:"), uint(touchUpInside))
		t.buttons = append(t.buttons, btn)
		tabBarButtons[btn] = t
		t.stack.Send(sel("addArrangedSubview:"), btn)
		mark := objc.ID(apple.Class("UILabel")).Send(selNew)
		mark.Send(sel("setUserInteractionEnabled:"), false)
		mark.Send(selSetFont, objc.ID(apple.Class("UIFont")).Send(sel("systemFontOfSize:weight:"), 11.0, 0.23))
		mark.Send(selSetTextColor, objc.ID(apple.Class("UIColor")).Send(sel("whiteColor")))
		mark.Send(sel("setBackgroundColor:"), objc.ID(apple.Class("UIColor")).Send(sel("systemRedColor")))
		mark.Send(selSetTextAlignment, 1)
		mark.Send(sel("setClipsToBounds:"), true)
		mark.Send(selSetHidden, true)
		btn.Send(selAddSubview, mark)
		t.marks = append(t.marks, mark)
	}
	t.styleRailButtons()
	t.showBadges()
}

func (t *tabBar) railForeground(selected bool) objc.ID {
	uiColorClass := objc.ID(apple.Class("UIColor"))
	if selected {
		if t.tint != 0 {
			return uiColor(t.tint)
		}
		if objc.Send[bool](uiColorClass, sel("respondsToSelector:"), sel("tintColor")) {
			return uiColorClass.Send(sel("tintColor"))
		}
		return uiColorClass.Send(sel("systemBlueColor"))
	}
	if objc.Send[bool](uiColorClass, sel("respondsToSelector:"), sel("secondaryLabelColor")) {
		return uiColorClass.Send(sel("secondaryLabelColor"))
	}
	return uiColorClass.Send(sel("grayColor"))
}

func (t *tabBar) styleRailButtons() {
	cfgClass := apple.Class("UIButtonConfiguration")
	for i, btn := range t.buttons {
		selected := i == t.selected
		title := ""
		if i < len(t.specs) {
			title = t.specs[i].title
		}
		shownTitle := title
		if t.labelsHidden {
			shownTitle = ""
		}
		// The rail shows the image its UITabBarItem resolved, an SF Symbol or the SVG's image, which draws in fg unless the tab has an icon color of its own.
		var image objc.ID
		if i < len(t.items) {
			image = t.items[i].Send(sel("image"))
		}
		fg := t.railForeground(selected)
		if cfgClass != 0 && objc.Send[bool](btn, sel("respondsToSelector:"), sel("setConfiguration:")) {
			cfg := objc.ID(cfgClass).Send(sel("plainButtonConfiguration"))
			cfg.Send(sel("setTitle:"), nsOrNil(shownTitle))
			cfg.Send(sel("setImage:"), image)
			const (
				directionalEdgeTop = 1
				titleAlignCenter   = 2
			)
			cfg.Send(sel("setImagePlacement:"), uint(directionalEdgeTop))
			cfg.Send(sel("setImagePadding:"), float64(4))
			cfg.Send(sel("setTitleAlignment:"), titleAlignCenter)
			cfg.Send(sel("setContentInsets:"), directionalEdgeInsets{Top: 6, Leading: 4, Bottom: 6, Trailing: 4})
			cfg.Send(sel("setBaseForegroundColor:"), fg)
			btn.Send(sel("setConfiguration:"), cfg)
		} else {
			btn.Send(sel("setTitle:forState:"), nsOrNil(shownTitle), uint(0))
			btn.Send(sel("setImage:forState:"), image, uint(0))
			btn.Send(sel("setTitleColor:forState:"), fg, uint(0))
			btn.Send(sel("setTintColor:"), fg)
		}
		btn.Send(sel("setSelected:"), selected)
		btn.Send(sel("setAccessibilityLabel:"), nsOrNil(title))
		testID := ""
		if i < len(t.specs) {
			testID = t.specs[i].testID
		}
		btn.Send(selSetAccessibilityIdentifier, nsOrNil(testID))
		ax := traits["Button"]
		if selected {
			ax |= traits["Selected"]
		}
		btn.Send(selSetAccessibilityTraits, ax)
	}
}

// showSelected selects the selected tab's item; one past them selects none.
func (t *tabBar) showSelected() {
	if t.bar != 0 {
		var item objc.ID
		if t.selected >= 0 && t.selected < len(t.items) {
			item = t.items[t.selected]
		}
		t.bar.Send(sel("setSelectedItem:"), item)
	}
	if len(t.buttons) > 0 {
		t.styleRailButtons()
	}
}

// selectIndex selects item index as tapping it would, for tests.
func (t *tabBar) selectIndex(index int) bool {
	if index < 0 || index >= len(t.items) {
		return false
	}
	if t.edge == tabBarEdgeBottom {
		item := t.items[index]
		t.bar.Send(sel("setSelectedItem:"), item)
		t.bar.Send(sel("delegate")).Send(sel("tabBar:didSelectItem:"), t.bar, item)
		return true
	}
	t.selected = index
	t.showSelected()
	if t.cx != nil {
		t.cx.Emit("change", float64(index))
	}
	return true
}

func (t *tabBar) SetProp(name string, value any) {
	switch name {
	case "items":
		list, _ := value.([]any)
		t.setItems(list)
		t.showBadges()
	case "label":
		label, _ := value.(string)
		t.label = label
		if t.bar != 0 {
			t.bar.Send(sel("setAccessibilityLabel:"), nsOrNil(label))
		}
		if t.rail != 0 {
			t.rail.Send(sel("setAccessibilityLabel:"), nsOrNil(label))
		}
	case "edge":
		edge := parseTabBarEdge(value)
		if edge == t.edge {
			return
		}
		t.edge = edge
		if edge == tabBarEdgeLeading || edge == tabBarEdgeTrailing {
			t.ensureRail()
		}
		t.measure()
		if t.container != 0 {
			t.container.Send(selSetNeedsLayout)
			t.layoutSubviews()
		}
	case "badges":
		t.badges, _ = value.(driver.TabBadges)
		t.showBadges()
	case "selectedIndex":
		i, _ := value.(float64)
		t.selected = int(i)
		t.showSelected()
	case "labelVisibility":
		hidden := value == "hidden"
		if hidden == t.labelsHidden {
			return
		}
		t.labelsHidden = hidden
		t.applyLabelVisibility()
	case "tint":
		// The bar draws its selected item in its tintColor; none restores
		// the inherited one.
		c, _ := value.(float64)
		t.tint = driver.Color(c)
		tint := objc.ID(0)
		if t.tint != 0 {
			tint = uiColor(t.tint)
		}
		if t.bar != 0 {
			t.bar.Send(sel("setTintColor:"), tint)
		}
		if len(t.buttons) > 0 {
			t.styleRailButtons()
		}
	}
}

// displayScale returns the bar's display scale, falling back to the main screen
// before attachment so SVG template images rasterize at retina resolution.
func (t *tabBar) displayScale() float64 {
	var scale float64
	if t.bar != 0 {
		if traits := t.bar.Send(sel("traitCollection")); traits != 0 {
			scale = objc.Send[float64](traits, sel("displayScale"))
		}
	}
	if scale <= 0 {
		if screen := objc.ID(apple.Class("UIScreen")).Send(sel("mainScreen")); screen != 0 {
			scale = objc.Send[float64](screen, sel("scale"))
		}
	}
	if scale <= 0 {
		scale = 1
	}
	return scale
}

// svgTabBarImage rasterizes d into a 24-point template UIImage at scale so
// UITabBar tints it for selected and idle states just like an SF Symbol.
func svgTabBarImage(d *driver.Drawing, scale float64) objc.ID {
	return drawingImage(d, tabBarIconPoints, scale, uiImageRenderingModeAlwaysTemplate)
}

// drawingImage rasterizes d into a UIImage points square at scale, in a rendering mode of UIImage's, or returns 0 when it draws nothing.
func drawingImage(d *driver.Drawing, points, scale float64, mode int) objc.ID {
	cg := apple.RasterizeDrawing(d, points, points, scale)
	if cg == 0 {
		return 0
	}
	defer apple.Release(cg)
	return cgUIImage(cg, scale, mode)
}

// cgUIImage returns cg as a UIImage of scale pixels a point in a rendering mode of UIImage's, or 0.
func cgUIImage(cg uintptr, scale float64, mode int) objc.ID {
	img := objc.ID(apple.Class("UIImage")).Send(sel("imageWithCGImage:scale:orientation:"),
		cg, scale, uiImageOrientationUp)
	if img == 0 {
		return 0
	}
	return img.Send(sel("imageWithRenderingMode:"), mode)
}

// tabItemImage returns spec's icon: a template image the bar tints, or one drawn
// in spec.iconColor, which UIKit leaves alone, selected or not.
func tabItemImage(spec tabBarItemSpec, scale float64) objc.ID {
	img := objc.ID(resolveTabBarImage(spec, func(name string) uintptr {
		return uintptr(objc.ID(apple.Class("UIImage")).Send(sel("systemImageNamed:"), apple.NSString(name)))
	}, func(d *driver.Drawing) uintptr {
		return uintptr(svgTabBarImage(d, scale))
	}))
	if img == 0 || spec.iconColor == 0 {
		return img
	}
	return img.Send(sel("imageWithTintColor:renderingMode:"), uiColor(spec.iconColor), uiImageRenderingModeAlwaysOriginal)
}

// classicTabBar reports whether UIKit draws its classic tab bar: before iOS 26
// or with UIDesignRequiresCompatibility in Info.plist.
var classicTabBar = sync.OnceValue(func() bool {
	if !hasGlass() {
		return true
	}
	bundle := objc.ID(apple.Class("NSBundle")).Send(sel("mainBundle"))
	if bundle == 0 {
		return false
	}
	compat := bundle.Send(sel("objectForInfoDictionaryKey:"), apple.NSString("UIDesignRequiresCompatibility"))
	return compat != 0 && objc.Send[bool](compat, sel("boolValue"))
})

// applyTabItemTitle sets item's visible title (nil when hidden so UIKit centers
// the icon) while keeping title on accessibilityLabel for VoiceOver.
func applyTabItemTitle(item objc.ID, title string, hidden bool) {
	shown := title
	if hidden {
		shown = ""
	}
	if apple.GoString(item.Send(sel("title"))) != shown {
		item.Send(sel("setTitle:"), nsOrNil(shown))
	}
	if apple.GoString(item.Send(sel("accessibilityLabel"))) != title {
		item.Send(sel("setAccessibilityLabel:"), nsOrNil(title))
	}
}

func (t *tabBar) placeItemImages() {
	compact := false
	if t.bar != 0 {
		if tc := t.bar.Send(sel("traitCollection")); tc != 0 {
			const uiUserInterfaceSizeClassCompact = 1
			compact = objc.Send[int](tc, sel("horizontalSizeClass")) == uiUserInterfaceSizeClassCompact
		}
	}
	drop := tabBarClassicImageDrop(t.labelsHidden, classicTabBar(), compact)
	insets := edgeInsets{Top: drop, Bottom: -drop}
	for _, item := range t.items {
		if objc.Send[edgeInsets](item, sel("imageInsets")) != insets {
			item.Send(sel("setImageInsets:"), insets)
		}
	}
}

func (t *tabBar) applyLabelVisibility() {
	for i, item := range t.items {
		title := ""
		if i < len(t.specs) {
			title = t.specs[i].title
		}
		applyTabItemTitle(item, title, t.labelsHidden)
	}
	t.placeItemImages()
	if t.bar != 0 {
		t.bar.Send(selSetNeedsLayout)
	}
	if len(t.buttons) > 0 {
		t.styleRailButtons()
	}
}

// setItems updates title and icon color changes on the current UIKit items,
// preserving selection, badges and VoiceOver's item identity.
func (t *tabBar) setItems(list []any) {
	specs := parseTabBarItems(list)
	scale := t.displayScale()
	if tabBarIconsEqual(t.specs, specs) && (!tabBarHasDrawings(specs) || t.scale == scale) {
		for i, item := range t.items {
			applyTabItemTitle(item, specs[i].title, t.labelsHidden)
			if specs[i].iconColor != t.specs[i].iconColor {
				item.Send(sel("setImage:"), tabItemImage(specs[i], scale))
			}
			if apple.GoString(item.Send(sel("accessibilityIdentifier"))) != specs[i].testID {
				item.Send(selSetAccessibilityIdentifier, nsOrNil(specs[i].testID))
			}
		}
		t.specs = specs
		t.placeItemImages()
		if len(t.buttons) > 0 {
			t.styleRailButtons()
		}
		return
	}
	t.specs = specs
	t.scale = scale
	array := objc.ID(apple.Class("NSMutableArray")).Send(selNew)
	t.items = t.items[:0]
	for i, spec := range specs {
		item := objc.ID(apple.Class("UITabBarItem")).Send(selAlloc).
			Send(sel("initWithTitle:image:tag:"), objc.ID(0), tabItemImage(spec, scale), i)
		applyTabItemTitle(item, spec.title, t.labelsHidden)
		if spec.testID != "" {
			item.Send(selSetAccessibilityIdentifier, nsOrNil(spec.testID))
		}
		t.items = append(t.items, item)
		array.Send(sel("addObject:"), item)
		item.Send(selRelease)
	}
	t.placeItemImages()
	if t.bar != 0 {
		t.bar.Send(sel("setItems:animated:"), array, false)
	}
	array.Send(selRelease)
	if t.rail != 0 {
		t.rebuildRailButtons()
	}
	t.showSelected()
	t.measure()
}

// showBadges updates the existing items. A space lets UIKit draw its native badge without visible text for a dot.
func (t *tabBar) showBadges() {
	messages := locales.In(t.badges.Language)
	for i, item := range t.items {
		var value, spoken string
		if i < len(t.badges.Items) {
			badge := t.badges.Items[i]
			value, spoken = badge.Text, badge.Text
			if value == "" && badge.Dot {
				value, spoken = " ", messages.TabBadgeNew()
			}
		}
		item.Send(sel("setBadgeValue:"), nsOrNil(value))
		item.Send(selSetAccessibilityValue, nsOrNil(spoken))
	}
	for i, btn := range t.buttons {
		var badge driver.TabBadge
		if i < len(t.badges.Items) {
			badge = t.badges.Items[i]
		}
		spoken := badge.Text
		if spoken == "" && badge.Dot {
			spoken = messages.TabBadgeNew()
		}
		btn.Send(selSetAccessibilityValue, nsOrNil(spoken))
		if i < len(t.marks) {
			t.marks[i].Send(selSetText, nsOrNil(badge.Text))
			t.marks[i].Send(selSetHidden, badge == (driver.TabBadge{}))
		}
	}
	t.placeMarks()
}

// placeMarks sizes each rail badge to its text, or to a dot, and pins it beside the top of the button's icon, as UITabBar places its badges.
func (t *tabBar) placeMarks() {
	for i, mark := range t.marks {
		if i >= len(t.buttons) || objc.Send[bool](mark, sel("isHidden")) {
			continue
		}
		bounds := objc.Send[apple.CGRect](t.buttons[i], selBounds)
		w, h := 8.0, 8.0
		if apple.GoString(mark.Send(selText)) != "" {
			text := objc.Send[apple.CGSize](mark, sel("intrinsicContentSize"))
			w, h = max(text.Width+8, 16), 16
		}
		mark.Send(selSetFrame, apple.Rect(bounds.Size.Width/2+6, 2, w, h))
		mark.Send(selLayer).Send(sel("setCornerRadius:"), h/2)
	}
}

func (t *tabBar) Command(string, any) {}

func (t *tabBar) Close() {
	t.clearRailButtons()
	delete(tabBars, t.bar)
	delete(tabBarContainers, t.container)
	if t.bar != 0 {
		t.bar.Send(selSetDeleg, objc.ID(0))
		t.bar.Send(selRelease)
	}
	if t.stack != 0 {
		t.stack.Send(selRelease)
	}
	if t.separator != 0 {
		t.separator.Send(selRelease)
	}
	if t.backdrop != 0 {
		t.backdrop.Send(selRelease)
	}
	if t.rail != 0 {
		t.rail.Send(selRelease)
	}
	if t.container != 0 {
		t.container.Send(selRelease)
	}
}
