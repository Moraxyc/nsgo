//go:build ios

package ios

import (
	"math"
	"sync"

	"github.com/ebitengine/purego/objc"

	"github.com/nsgo-dev/nsgo/internal/driver"
	"github.com/nsgo-dev/nsgo/internal/platform/apple"
	"github.com/nsgo-dev/nsgo/internal/platform/objcblock"
)

// uiControl is a component whose view is one of UIKit's own controls: assistive technology reads that view, under the element's label.
type uiControl interface{ control() objc.ID }

// propsApplier is a component that takes the props of a commit together, once SetProp has given it each.
type propsApplier interface{ applyProps() }

// The values of UIKit's enums the system controls use.
const (
	controlTouchUpInside uint = 1 << 6
	controlValueChanged  uint = 1 << 12

	contentAlignmentCenter  = 0
	contentAlignmentLeading = 4

	lineBreakTruncatingTail = 4

	buttonSizeMedium = 0
	buttonSizeSmall  = 1
	buttonSizeLarge  = 3

	buttonCornerCapsule = 4

	buttonIndicatorNone  = 1
	buttonIndicatorPopUp = 2

	activityIndicatorMedium = 100
	activityIndicatorLarge  = 101
)

// Sides of a button's icon in points, about an SF Symbol's in the type of that size.
const (
	buttonIconSmall  = 16
	buttonIconMedium = 18
	buttonIconLarge  = 20
)

var (
	// uiButtons and uiSegments are the components by their views, as their one target finds them.
	uiButtons     = map[objc.ID]*uiButton{}
	uiSegments    = map[objc.ID]*uiSegmented{}
	controlTarget objc.ID
)

func controlsTarget() objc.ID {
	if controlTarget == 0 {
		class := register("NsgoControlTarget", apple.Class("NSObject"), nil, []objc.MethodDef{
			{Cmd: sel("pressed:"), Fn: func(_ objc.ID, _ objc.SEL, sender objc.ID) {
				if b := uiButtons[sender]; b != nil && !b.busy {
					b.cx.Emit("press", nil)
				}
			}},
			{Cmd: sel("segmentChanged:"), Fn: func(_ objc.ID, _ objc.SEL, sender objc.ID) {
				if s := uiSegments[sender]; s != nil {
					s.cx.Emit("change", objc.Send[int](sender, sel("selectedSegmentIndex")))
				}
			}},
		})
		controlTarget = objc.ID(class).Send(selNew)
	}
	return controlTarget
}

// templateImage is icon as an image points across that takes the control's color, or keeps its own colors when it has more than one; 0 without an icon.
func templateImage(s *surface, icon driver.MenuIcon, points float64) objc.ID {
	if icon.SVG == nil {
		return 0
	}
	scale := objc.Send[float64](s.native.Send(sel("traitCollection")), sel("displayScale"))
	if scale <= 0 {
		scale = 1
	}
	mode := uiImageRenderingModeAlwaysOriginal
	if icon.IsTemplate() {
		mode = uiImageRenderingModeAlwaysTemplate
	}
	d := &driver.Drawing{}
	icon.SVG.Draw(d, driver.Size{Width: driver.Points(points), Height: driver.Points(points)}, driver.RGB(0x000000))
	return drawingImage(d, points, scale, mode)
}

// askSize has the element measure to the control's own size, asked being the one it asked for last.
func askSize(cx *driver.NativeContext, view objc.ID, asked *driver.Size) {
	fit := objc.Send[apple.CGSize](view, sel("intrinsicContentSize"))
	size := driver.Size{Width: driver.Points(math.Ceil(max(fit.Width, 0))), Height: driver.Points(math.Ceil(max(fit.Height, 0)))}
	if size != *asked {
		*asked = size
		cx.SetSize(size)
	}
}

// uiButton is core.SystemButton's component, a UIButton in one of UIKit's configurations, which draw its glass, its press, its activity indicator and its menu.
type uiButton struct {
	s            *surface
	cx           *driver.NativeContext
	view         objc.ID
	title        string
	icon         driver.MenuIcon
	symbol       string // an SF Symbol in icon's place, where the system has it
	variant      string
	size         string
	tint, onTint driver.Color
	busy         bool
	popUp        bool
	alignStart   bool
	flushEnd     bool    // no inset after the content
	barEdge      [2]bool // stands at the start of a bar without glass, or at its end (flushHeaders)
	semibold     bool
	asked        driver.Size
	entries      []driver.MenuEntry
}

func newUIButton(s *surface, v *view, cx *driver.NativeContext) driver.NativeComponent {
	b := &uiButton{s: s, cx: cx}
	b.view = objc.ID(classMenuButton).Send(sel("buttonWithConfiguration:primaryAction:"), buttonConfiguration("glass"), objc.ID(0))
	b.view.Send(sel("retain"))
	b.view.Send(sel("addTarget:action:forControlEvents:"), controlsTarget(), sel("pressed:"), controlTouchUpInside)
	uiButtons[b.view] = b
	if v.menuButton != 0 {
		// Its menu came first, and shows over it as over any view.
		entries := v.menuEntries
		v.dropMenu()
		b.setMenu(entries)
	}
	return b
}

// buttonConfiguration is UIKit's configuration for variant, its flat one where the system has no glass.
func buttonConfiguration(variant string) objc.ID {
	class := objc.ID(apple.Class("UIButtonConfiguration"))
	glass, flat := "glassButtonConfiguration", "grayButtonConfiguration"
	switch variant {
	case "prominent":
		glass, flat = "prominentGlassButtonConfiguration", "filledButtonConfiguration"
	case "plain":
		return class.Send(sel("plainButtonConfiguration"))
	}
	if objc.Send[bool](class, sel("respondsToSelector:"), sel(glass)) {
		return class.Send(sel(glass))
	}
	return class.Send(sel(flat))
}

func (b *uiButton) View() any { return b.view }

func (b *uiButton) control() objc.ID { return b.view }

func (b *uiButton) SetProp(name string, value any) {
	switch name {
	case "title":
		b.title, _ = value.(string)
	case "icon":
		b.icon, _ = value.(driver.MenuIcon)
	case "symbol":
		b.symbol, _ = value.(string)
	case "variant":
		b.variant, _ = value.(string)
	case "size":
		b.size, _ = value.(string)
	case "tint":
		b.tint, _ = value.(driver.Color)
	case "onTint":
		b.onTint, _ = value.(driver.Color)
	case "busy":
		b.busy, _ = value.(bool)
	case "popUp":
		b.popUp, _ = value.(bool)
	case "alignStart":
		b.alignStart, _ = value.(bool)
	case "flushEnd":
		b.flushEnd, _ = value.(bool)
	case "semibold":
		b.semibold, _ = value.(bool)
	case "disabled":
		off, _ := value.(bool)
		b.view.Send(sel("setEnabled:"), !off)
	}
}

// applyProps gives the button a configuration of its props, which UIKit animates to from the one before.
func (b *uiButton) applyProps() {
	config := buttonConfiguration(b.variant)
	size, icon := buttonSizeMedium, float64(buttonIconMedium)
	switch b.size {
	case "small":
		size, icon = buttonSizeSmall, buttonIconSmall
	case "large":
		size, icon = buttonSizeLarge, buttonIconLarge
	}
	config.Send(sel("setButtonSize:"), size)
	config.Send(sel("setCornerStyle:"), buttonCornerCapsule)
	config.Send(sel("setTitleLineBreakMode:"), lineBreakTruncatingTail)
	if b.title != "" {
		config.Send(sel("setTitle:"), apple.NSString(b.title))
	}
	if b.semibold {
		config.Send(sel("setTitleTextAttributesTransformer:"), headlineTitle())
	}
	img := objc.ID(0)
	if b.symbol != "" {
		img = objc.ID(apple.Class("UIImage")).Send(sel("systemImageNamed:"), apple.NSString(b.symbol))
	}
	if img != 0 && b.semibold {
		config.Send(sel("setPreferredSymbolConfigurationForImage:"),
			objc.ID(apple.Class("UIImageSymbolConfiguration")).Send(sel("configurationWithTextStyle:"), headlineStyle()))
	}
	if img == 0 {
		img = templateImage(b.s, b.icon, icon)
	}
	if img != 0 {
		config.Send(sel("setImage:"), img)
		config.Send(sel("setImagePadding:"), float64(6))
	}
	if b.variant == "prominent" {
		config.Send(sel("setBaseBackgroundColor:"), uiColor(b.tint))
		config.Send(sel("setBaseForegroundColor:"), uiColor(b.onTint))
	} else {
		config.Send(sel("setBaseForegroundColor:"), uiColor(b.tint))
	}
	config.Send(sel("setShowsActivityIndicator:"), b.busy)
	if objc.Send[bool](config, sel("respondsToSelector:"), sel("setIndicator:")) {
		indicator := buttonIndicatorNone
		if b.popUp {
			indicator = buttonIndicatorPopUp
		}
		config.Send(sel("setIndicator:"), indicator)
	}
	if text := b.variant == "plain" && b.title != ""; b.flushEnd || text && b.barEdge != [2]bool{} {
		insets := objc.Send[edgeInsets](config, sel("contentInsets"))
		if text && b.barEdge[0] {
			insets.Left = 0 // NSDirectionalEdgeInsets has the leading one here, and the trailing one at the right.
		}
		if b.flushEnd || text && b.barEdge[1] {
			insets.Right = 0
		}
		config.Send(sel("setContentInsets:"), insets)
	}
	align := contentAlignmentCenter
	if b.alignStart {
		align = contentAlignmentLeading
	}
	b.view.Send(sel("setContentHorizontalAlignment:"), align)
	b.view.Send(sel("setConfiguration:"), config)
	b.offerMenu()
	askSize(b.cx, b.view, &b.asked)
}

// headlineStyle is UIKit's text style of the body's size in semibold, which follows the text size as the body does.
func headlineStyle() objc.ID { return apple.Global(uikitPath, "UIFontTextStyleHeadline") }

// headlineTitle gives a button's title the font of headlineStyle. UIKit calls the block for every title it draws, so the font follows the text size where one set with the title would keep the size it had.
var headlineTitle = sync.OnceValue(func() objc.Block {
	return objcblock.New(func(_ objc.Block, attributes objc.ID) objc.ID {
		out := attributes.Send(sel("mutableCopy")).Send(sel("autorelease"))
		out.Send(sel("setObject:forKey:"), objc.ID(apple.Class("UIFont")).Send(sel("preferredFontForTextStyle:compatibleWithTraitCollection:"), headlineStyle(), objc.ID(apple.Class("UITraitCollection")).Send(sel("currentTraitCollection"))), apple.Global(uikitPath, "NSFontAttributeName"))
		return out
	})
})

// setMenu gives the button the entries of its element's menu, or none.
func (b *uiButton) setMenu(entries []driver.MenuEntry) {
	b.entries = entries
	menu := objc.ID(0)
	if len(entries) > 0 {
		menu = b.s.menuOf(entries)
		keepMenuOrder(b.view)
	}
	b.view.Send(sel("setMenu:"), menu)
	b.offerMenu()
}

// offerMenu has a press open the menu, but not while the button is busy.
func (b *uiButton) offerMenu() {
	b.view.Send(sel("setShowsMenuAsPrimaryAction:"), b.opensMenu())
	b.s.symbolTargetsMoved = true
}

func (b *uiButton) opensMenu() bool { return len(b.entries) > 0 && !b.busy }

func (b *uiButton) Command(name string, _ any) {
	if name == "activate" && objc.Send[bool](b.view, sel("isEnabled")) {
		b.view.Send(sel("sendActionsForControlEvents:"), controlTouchUpInside)
	}
}

func (b *uiButton) Close() {
	delete(uiButtons, b.view)
	b.s.symbolTargetsMoved = true
	b.view.Send(sel("setMenu:"), objc.ID(0))
	b.view.Send(sel("removeTarget:action:forControlEvents:"), controlsTarget(), sel("pressed:"), controlTouchUpInside)
	b.view.Send(selRelease)
}

// uiSegmented is core.SystemSegmented's component, a UISegmentedControl.
type uiSegmented struct {
	s        *surface
	cx       *driver.NativeContext
	view     objc.ID
	items    []driver.SegmentItem
	selected int
	fresh    bool
	asked    driver.Size
}

func newUISegmented(s *surface, cx *driver.NativeContext) driver.NativeComponent {
	c := &uiSegmented{s: s, cx: cx, selected: -1, view: objc.ID(apple.Class("UISegmentedControl")).Send(selNew)}
	c.view.Send(sel("addTarget:action:forControlEvents:"), controlsTarget(), sel("segmentChanged:"), controlValueChanged)
	uiSegments[c.view] = c
	return c
}

func (c *uiSegmented) View() any { return c.view }

func (c *uiSegmented) control() objc.ID { return c.view }

func (c *uiSegmented) SetProp(name string, value any) {
	switch name {
	case "items":
		c.items, _ = value.([]driver.SegmentItem)
		c.fresh = true
	case "selectedIndex":
		c.selected = -1
		if i, ok := value.(int); ok {
			c.selected = i
		}
	case "disabled":
		off, _ := value.(bool)
		c.view.Send(sel("setEnabled:"), !off)
	}
}

func (c *uiSegmented) applyProps() {
	if c.fresh {
		c.fresh = false
		// Segments that only change what they say keep their place, so the selection does not jump.
		for objc.Send[uint](c.view, sel("numberOfSegments")) > uint(len(c.items)) {
			c.view.Send(sel("removeSegmentAtIndex:animated:"), uint(len(c.items)), false)
		}
		for i, it := range c.items {
			at := uint(i)
			fresh := at >= objc.Send[uint](c.view, sel("numberOfSegments"))
			if img := templateImage(c.s, it.Icon, buttonIconMedium); it.Title == "" && img != 0 {
				if fresh {
					c.view.Send(sel("insertSegmentWithImage:atIndex:animated:"), img, at, false)
				} else {
					c.view.Send(sel("setImage:forSegmentAtIndex:"), img, at)
				}
			} else if fresh {
				c.view.Send(sel("insertSegmentWithTitle:atIndex:animated:"), apple.NSString(it.Title), at, false)
			} else {
				c.view.Send(sel("setTitle:forSegmentAtIndex:"), apple.NSString(it.Title), at)
			}
			c.view.Send(sel("setEnabled:forSegmentAtIndex:"), !it.Disabled, at)
		}
	}
	selected := -1 // UISegmentedControlNoSegment
	if c.selected >= 0 && c.selected < len(c.items) {
		selected = c.selected
	}
	if objc.Send[int](c.view, sel("selectedSegmentIndex")) != selected {
		c.view.Send(sel("setSelectedSegmentIndex:"), selected)
	}
	askSize(c.cx, c.view, &c.asked)
}

// selectIndex chooses the segment at index as a tap on it does, false when it has none.
func (c *uiSegmented) selectIndex(index int) bool {
	if index < 0 || index >= len(c.items) {
		return false
	}
	if objc.Send[int](c.view, sel("selectedSegmentIndex")) != index {
		c.view.Send(sel("setSelectedSegmentIndex:"), index)
		c.view.Send(sel("sendActionsForControlEvents:"), controlValueChanged)
	}
	return true
}

func (c *uiSegmented) Command(string, any) {}

func (c *uiSegmented) Close() {
	delete(uiSegments, c.view)
	c.view.Send(sel("removeTarget:action:forControlEvents:"), controlsTarget(), sel("segmentChanged:"), controlValueChanged)
	c.view.Send(selRelease)
}

// uiProgress is core.SystemProgress's component, a UIProgressView.
type uiProgress struct {
	cx    *driver.NativeContext
	view  objc.ID
	asked driver.Size
}

func newUIProgress(cx *driver.NativeContext) driver.NativeComponent {
	return &uiProgress{cx: cx, view: objc.ID(apple.Class("UIProgressView")).Send(selNew)}
}

func (p *uiProgress) View() any { return p.view }

func (p *uiProgress) control() objc.ID { return p.view }

func (p *uiProgress) SetProp(name string, value any) {
	switch name {
	case "value":
		f, _ := value.(float64)
		p.view.Send(sel("setProgress:animated:"), float32(f), objc.Send[objc.ID](p.view, sel("window")) != 0)
	case "tint":
		c, _ := value.(driver.Color)
		p.view.Send(sel("setProgressTintColor:"), uiColor(c))
	}
}

// applyProps asks for the bar's height alone: its width is the layout's.
func (p *uiProgress) applyProps() {
	fit := objc.Send[apple.CGSize](p.view, sel("intrinsicContentSize"))
	if size := (driver.Size{Height: driver.Points(math.Ceil(max(fit.Height, 0)))}); size != p.asked {
		p.asked = size
		p.cx.SetSize(size)
	}
}

func (p *uiProgress) Command(string, any) {}

func (p *uiProgress) Close() { p.view.Send(selRelease) }

// uiSpinner is core.SystemSpinner's component, a UIActivityIndicatorView that turns while it shows.
type uiSpinner struct {
	cx    *driver.NativeContext
	view  objc.ID
	asked driver.Size
}

func newUISpinner(cx *driver.NativeContext) driver.NativeComponent {
	s := &uiSpinner{cx: cx, view: objc.ID(apple.Class("UIActivityIndicatorView")).Send(selAlloc).Send(sel("initWithActivityIndicatorStyle:"), activityIndicatorMedium)}
	s.view.Send(sel("startAnimating"))
	return s
}

func (s *uiSpinner) View() any { return s.view }

func (s *uiSpinner) control() objc.ID { return s.view }

func (s *uiSpinner) SetProp(name string, value any) {
	switch name {
	case "size":
		style := activityIndicatorMedium
		if value == "large" {
			style = activityIndicatorLarge
		}
		s.view.Send(sel("setActivityIndicatorViewStyle:"), style)
	case "tint":
		// nil is the system's gray.
		color := objc.ID(0)
		if c, _ := value.(driver.Color); c != 0 {
			color = uiColor(c)
		}
		s.view.Send(sel("setColor:"), color)
	}
}

func (s *uiSpinner) applyProps() { askSize(s.cx, s.view, &s.asked) }

func (s *uiSpinner) Command(string, any) {}

func (s *uiSpinner) Close() { s.view.Send(selRelease) }
