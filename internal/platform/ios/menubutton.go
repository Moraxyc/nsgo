//go:build ios

package ios

import (
	"slices"
	"time"

	"github.com/ebitengine/purego/objc"

	"github.com/nsgo-dev/nsgo/internal/driver"
	"github.com/nsgo-dev/nsgo/internal/platform/apple"
	"github.com/nsgo-dev/nsgo/internal/platform/objcblock"
)

// The values of UIKit's enums a view's menu uses.
const (
	menuOptionsDisplayInline        uint = 1 << 0 // UIMenuOptionsDisplayInline
	menuElementAttributeDisabled    uint = 1 << 0 // UIMenuElementAttributesDisabled
	menuElementAttributeDestructive uint = 1 << 1 // UIMenuElementAttributesDestructive
	menuElementStateOn              int  = 1      // UIMenuElementStateOn
	// menuElementOrderFixed is UIContextMenuConfigurationElementOrderFixed: the elements top to bottom in their order wherever the menu opens, where .automatic puts the first next to the button, reversing a menu that opens upward.
	menuElementOrderFixed int  = 2
	autoresizeFill        uint = 1<<1 | 1<<4 // UIViewAutoresizingFlexibleWidth | FlexibleHeight
	controlTouchDown      uint = 1 << 0      // UIControlEventTouchDown
	controlTouchUpOutside uint = 1 << 7      // UIControlEventTouchUpOutside
	controlTouchCancel    uint = 1 << 8      // UIControlEventTouchCancel
	controlMenuPressEnd   uint = controlTouchUpInside | controlTouchUpOutside | controlTouchCancel
)

// menuReturn is how long a closing menu's glass takes to be back in its button's place.
const menuReturn = 300 * time.Millisecond

// menuGlass is what a menu button's glass is made of.
type menuGlass struct {
	kind   driver.GlassEffect
	radius float64 // of its corners
	inset  float64 // from the view's edges, inside its rim
}

var (
	classMenuButton objc.Class
	// menuButtons are the views of the menu buttons.
	menuButtons = map[objc.ID]*view{}
)

// registerMenuButton registers the UIButton that says when its menu shows and goes.
func registerMenuButton() {
	methods := []objc.MethodDef{
		{Cmd: sel("contextMenuInteraction:willDisplayMenuForConfiguration:animator:"), Fn: menuWillShow},
		{Cmd: sel("contextMenuInteraction:willEndForConfiguration:animator:"), Fn: menuWillEnd},
		{Cmd: sel("nsgoMenuTouchDown:forEvent:"), Fn: menuTouchDown},
		{Cmd: sel("nsgoMenuTouchUp:forEvent:"), Fn: menuTouchUp},
	}
	if onTV() {
		// The view under the button stays the focus engine's item, with its focus and press states; the remote's press on it opens the menu (pressMethods).
		methods = append(methods, objc.MethodDef{Cmd: sel("canBecomeFocused"), Fn: func(objc.ID, objc.SEL) bool { return false }})
	}
	classMenuButton = register("NsgoMenuButton", apple.Class("UIButton"), nil, methods)
}

func menuTouchDown(self objc.ID, _ objc.SEL, _, event objc.ID) {
	v := menuButtons[self]
	if v == nil || v.surface == nil || v.surface.closed || !iosInputAllowed(v.surface.window, event) {
		return
	}
	v.surface.keyMatcher.Reset()
	v.beginMenuPress(event)
}

func menuTouchUp(self objc.ID, _ objc.SEL, _, _ objc.ID) {
	v := menuButtons[self]
	if v == nil || v.surface == nil || v.surface.closed {
		return
	}
	v.endMenuPress()
}

func (v *view) beginMenuPress(event objc.ID) {
	if v.menuPressed {
		return
	}
	v.menuPressed = true
	ev := driver.Event{Kind: driver.EventPressDown, Index: -1, Count: 1}
	if event != 0 {
		if touches := event.Send(sel("allTouches")); touches != 0 {
			if touch := touches.Send(selAnyObject); touch != 0 {
				ev = v.pointer(driver.EventPressDown, touch, event)
				ev.Pointer = touchPointerKind(objc.Send[int](touch, selType))
				ev.Count = uint32(max(objc.Send[int](touch, sel("tapCount")), 1))
				ev.Index = -1
			}
		}
	}
	v.pressAt = &ev
	v.pressed(driver.EventPressDown)
}

func (v *view) endMenuPress() {
	if !v.menuPressed {
		return
	}
	v.menuPressed = false
	v.pressed(driver.EventPressUp)
	v.pressAt = nil
}

// openMenu opens v's menu button's UIMenu programmatically (as from a hardware keyboard's Space or Return, or the select button of an Apple TV's remote) and reports whether v had an enabled menu button to open. UIKit's performPrimaryAction came with iOS and tvOS 17.4, so on tvOS 17.0 to 17.3, where no touch opens the menu either, there is none.
func (v *view) openMenu() bool {
	b := v.menuButton
	if b == 0 {
		return false
	}
	menu := sel("performPrimaryAction")
	if !objc.Send[bool](b, sel("isEnabled")) || !objc.Send[bool](b, sel("showsMenuAsPrimaryAction")) || !objc.Send[bool](b, selRespondsTo, menu) {
		return false
	}
	b.Send(menu)
	return true
}

func (v *view) menuClosed() {
	if !v.menuShowing {
		return
	}
	v.menuShowing = false
	if v.surface != nil && !v.surface.closed {
		v.surface.engine.Dispatch(driver.Event{Kind: driver.EventMenuClosed, ID: v.id})
	}
}

func menuWillShow(self objc.ID, cmd objc.SEL, interaction, config, animator objc.ID) {
	apple.Super(self, cmd, interaction, config, animator)
	if b := uiButtons[self]; b != nil {
		b.s.shownContextMenu = &shownContextMenu{interaction: interaction, config: config, entries: b.entries}
		return
	}
	if v := menuButtons[self]; v != nil {
		v.menuShows++
		v.menuShowing = true
		v.setMenuOpen(true)
		if v.surface != nil {
			v.surface.shownContextMenu = &shownContextMenu{interaction: interaction, config: config, entries: v.menuEntries}
		}
	}
}

func menuWillEnd(self objc.ID, cmd objc.SEL, interaction, config, animator objc.ID) {
	apple.Super(self, cmd, interaction, config, animator)
	if b := uiButtons[self]; b != nil {
		if shown := b.s.shownContextMenu; shown != nil && shown.config == config {
			b.s.shownContextMenu = nil
		}
		return
	}
	v := menuButtons[self]
	if v == nil {
		return
	}
	if v.surface != nil && v.surface.shownContextMenu != nil && v.surface.shownContextMenu.config == config {
		v.surface.shownContextMenu = nil
	}
	v.endMenuPress()
	v.menuClosed()
	shows := v.menuShows
	// UIKit says when the animation has settled, long after the glass is back in place.
	time.AfterFunc(menuReturn, func() {
		apple.OnMain(func() {
			if menuButtons[self] == v && v.menuShows == shows {
				v.setMenuOpen(false)
			}
		})
	})
}

// setMenu gives v the system's menu of entries (ItemViewMenu), or takes it away when there are none: a UIButton over v's content whose primary action is a UIMenu, so UIKit answers the tap itself, draws and places the menu and reports the item chosen as EventMenu. The button is clear, or v's Liquid Glass with the content in it (backdropMenuGlass).
func (v *view) setMenu(entries []driver.MenuEntry) {
	if b, ok := v.component.(*uiButton); ok {
		b.setMenu(entries)
		return
	}
	if len(entries) == 0 {
		v.dropMenu()
		return
	}
	if v.menuButton == 0 {
		const buttonTypeCustom = 0
		b := objc.ID(classMenuButton).Send(sel("buttonWithType:"), buttonTypeCustom)
		b.Send(sel("retain"))
		b.Send(selSetFrame, objc.Send[apple.CGRect](v.native, selBounds))
		b.Send(sel("setAutoresizingMask:"), autoresizeFill)
		b.Send(sel("setShowsMenuAsPrimaryAction:"), true)
		b.Send(sel("addTarget:action:forControlEvents:"), b, sel("nsgoMenuTouchDown:forEvent:"), controlTouchDown)
		b.Send(sel("addTarget:action:forControlEvents:"), b, sel("nsgoMenuTouchUp:forEvent:"), controlMenuPressEnd)
		keepMenuOrder(b)
		// VoiceOver reads and activates v; its activation taps the button (accessibilityActivate).
		b.Send(selSetIsAccessibilityElement, false)
		v.native.Send(selAddSubview, b)
		v.menuButton = b
		menuButtons[b] = v
		v.placeGlass()
	}
	v.menuEntries = slices.Clone(entries)
	v.menuButton.Send(sel("setMenu:"), v.surface.menuOf(entries))
}

// dropMenu takes v's menu button away, giving v its own glass and content back.
func (v *view) dropMenu() {
	b := v.menuButton
	if b == 0 {
		return
	}
	v.forgetMenu()
	v.placeGlass()
	b.Send(selRemoveFromSuperview)
}

// forgetMenu ends v's menu but leaves its button in place, drawing the glass and the content of a view that goes away.
func (v *view) forgetMenu() {
	b := v.menuButton
	if b == 0 {
		return
	}
	delete(menuButtons, b)
	v.menuButton = 0
	v.menuEntries = nil
	if i := b.Send(sel("contextMenuInteraction")); i != 0 {
		if v.surface != nil && v.surface.shownContextMenu != nil && v.surface.shownContextMenu.interaction == i {
			v.surface.shownContextMenu = nil
		}
		i.Send(sel("dismissMenu"))
	}
	v.endMenuPress()
	v.menuClosed()
	v.setMenuOpen(false)
	b.Send(sel("removeTarget:action:forControlEvents:"), b, sel("nsgoMenuTouchDown:forEvent:"), controlTouchDown)
	b.Send(sel("removeTarget:action:forControlEvents:"), b, sel("nsgoMenuTouchUp:forEvent:"), controlMenuPressEnd)
	b.Send(sel("setMenu:"), objc.ID(0))
	b.Send(sel("setUserInteractionEnabled:"), false)
	b.Send(selRelease)
}

// placeGlass moves v's glass to its menu button or back to v as menuTakesGlass now says, and with it what clips v's content (clipsInHolder).
func (v *view) placeGlass() {
	was := v.backdropKind
	v.setBackdrop(v.viewStyle())
	if v.backdropKind != was {
		v.restyle()
	}
}

// glassConfiguration is the selector of UIButtonConfiguration's glass of kind.
func glassConfiguration(kind driver.GlassEffect) objc.SEL {
	if kind == driver.GlassClear {
		return sel("clearGlassButtonConfiguration")
	}
	return sel("glassButtonConfiguration")
}

// menuTakesGlass reports whether v's Liquid Glass is its menu button's, which UIKit morphs into the menu and back with the content in it. UIKit clips that content to the glass, so a view whose content reaches outside it, such as a badge on its corner, keeps its own glass under a clear button, as does one on a TV, whose button never has the focus the glass would follow.
func (v *view) menuTakesGlass() bool {
	return v.menuButton != 0 && !onTV() && v.sc == nil && v.overflow == (driver.Bounds{}) &&
		objc.Send[bool](objc.ID(apple.Class("UIButtonConfiguration")), sel("respondsToSelector:"), glassConfiguration(v.viewStyle().Glass))
}

// fitMenuGlass has v's menu button draw the glass vs asks for with v's content in it. The content is the background's custom view, which UIKit moves, fades and hides with the glass; a plain subview would stay where it is. UIKit lays that view out itself, so v's container goes in a holder of its own. The button's glass answers presses whether vs's does or not, as UIKit's buttons do.
func (v *view) fitMenuGlass(vs *driver.ViewStyle) {
	inset, radius := apple.BackdropInset(vs), apple.BackdropRadius(vs)
	g := menuGlass{kind: vs.Glass, radius: radius, inset: inset}
	if v.menuHolder != 0 && g == v.menuGlass {
		return
	}
	v.menuGlass = g
	bounds := objc.Send[apple.CGRect](v.native, selBounds)
	holder := v.menuHolder
	fresh := holder == 0
	if fresh {
		c := v.surface.container(v)
		holder = objc.ID(apple.Class("UIView")).Send(selNew)
		holder.Send(sel("setUserInteractionEnabled:"), false)
		c.Send(sel("setAutoresizingMask:"), uint(0))
		holder.Send(selAddSubview, c)
		v.menuHolder = holder
	}
	holder.Send(selSetFrame, apple.Rect(inset, inset, max(float64(bounds.Size.Width)-2*inset, 0), max(float64(bounds.Size.Height)-2*inset, 0)))
	v.container.Send(selSetFrame, v.holderFrame(bounds))
	const cornerStyleFixed = -1
	config := objc.ID(apple.Class("UIButtonConfiguration")).Send(glassConfiguration(g.kind))
	config.Send(sel("setCornerStyle:"), cornerStyleFixed)
	background := config.Send(sel("background"))
	background.Send(sel("setCornerRadius:"), radius)
	background.Send(sel("setBackgroundInsets:"), edgeInsets{Top: inset, Left: inset, Bottom: inset, Right: inset})
	background.Send(sel("setCustomView:"), holder)
	v.menuButton.Send(sel("setConfiguration:"), config)
	if fresh {
		holder.Send(selRelease) // the configuration keeps it
	}
	v.native.Send(sel("bringSubviewToFront:"), v.menuButton)
}

// leaveMenuGlass puts v's content back in v, its menu button clear again.
func (v *view) leaveMenuGlass() {
	if v.menuHolder == 0 {
		return
	}
	v.native.Send(sel("insertSubview:atIndex:"), v.container, 0)
	v.container.Send(sel("setAutoresizingMask:"), autoresizeFill)
	v.container.Send(selSetFrame, objc.Send[apple.CGRect](v.native, selBounds))
	v.menuHolder, v.menuGlass = 0, menuGlass{}
	if v.menuButton != 0 {
		v.menuButton.Send(sel("setConfiguration:"), objc.ID(0))
	}
}

// holderFrame is the frame of v's container over bounds, v's own, in the view that holds it.
func (v *view) holderFrame(bounds apple.CGRect) apple.CGRect {
	if v.menuHolder != 0 {
		bounds.Origin.X -= v.menuGlass.inset
		bounds.Origin.Y -= v.menuGlass.inset
	}
	return bounds
}

// setMenuOpen follows v's menu showing and having gone: while it shows, morphed out of the button's glass, what v draws around its content goes too, rather than stay where the button was.
func (v *view) setMenuOpen(open bool) {
	open = open && v.backdropKind == backdropMenuGlass
	if open == v.menuOpen {
		return
	}
	v.menuOpen, v.decorFades = open, true
	v.restyle()
	v.decorFades = false
}

// keepMenuOrder lists a menu's elements in their order even when it opens upward, where UIKit has the setting (iOS 16 and later).
func keepMenuOrder(button objc.ID) {
	if objc.Send[bool](button, sel("respondsToSelector:"), sel("setPreferredMenuElementOrder:")) {
		button.Send(sel("setPreferredMenuElementOrder:"), menuElementOrderFixed)
	}
}

// menuOf makes the UIMenu of entries: a separator splits them into sections shown in place, a submenu is a UIMenu of its own, and an item with an ID reports it when chosen.
func (s *surface) menuOf(entries []driver.MenuEntry) objc.ID {
	return objc.ID(apple.Class("UIMenu")).Send(sel("menuWithTitle:image:identifier:options:children:"),
		apple.NSString(""), objc.ID(0), objc.ID(0), uint(0), s.menuElements(entries))
}

func (s *surface) menuElements(entries []driver.MenuEntry) objc.ID {
	sections := menuSections(entries)
	if len(sections) == 1 {
		return s.menuSection(sections[0])
	}
	out := objc.ID(apple.Class("NSMutableArray")).Send(sel("array"))
	for _, sec := range sections {
		out.Send(sel("addObject:"), objc.ID(apple.Class("UIMenu")).Send(sel("menuWithTitle:image:identifier:options:children:"),
			apple.NSString(""), objc.ID(0), objc.ID(0), menuOptionsDisplayInline, s.menuSection(sec)))
	}
	return out
}

// menuSections splits entries at their separators, leaving out empty sections.
func menuSections(entries []driver.MenuEntry) [][]driver.MenuEntry {
	var out [][]driver.MenuEntry
	start := 0
	for i := 0; i <= len(entries); i++ {
		if i < len(entries) && !entries[i].Separator {
			continue
		}
		if i > start {
			out = append(out, entries[start:i])
		}
		start = i + 1
	}
	return out
}

func (s *surface) menuSection(entries []driver.MenuEntry) objc.ID {
	out := objc.ID(apple.Class("NSMutableArray")).Send(sel("array"))
	for _, e := range entries {
		img := s.menuImage(&e)
		if len(e.Items) > 0 {
			sub := objc.ID(apple.Class("UIMenu")).Send(sel("menuWithTitle:image:identifier:options:children:"),
				apple.NSString(e.Label), img, objc.ID(0), uint(0), s.menuElements(e.Items))
			out.Send(sel("addObject:"), sub)
			continue
		}
		id := e.ID
		handler := objcblock.New(func(_ objc.Block, _ objc.ID) {
			if id != 0 && !s.closed {
				s.engine.Dispatch(driver.Event{Kind: driver.EventMenu, Count: id})
			}
		})
		action := objc.ID(apple.Class("UIAction")).Send(sel("actionWithTitle:image:identifier:handler:"),
			apple.NSString(e.Label), img, objc.ID(0), handler)
		handler.Release()
		if e.Subtitle != "" {
			action.Send(sel("setSubtitle:"), apple.NSString(e.Subtitle))
		}
		var attributes uint
		if e.Disabled || id == 0 {
			attributes |= menuElementAttributeDisabled
		}
		if e.Destructive {
			attributes |= menuElementAttributeDestructive
		}
		if attributes != 0 {
			action.Send(sel("setAttributes:"), attributes)
		}
		if e.Checked {
			action.Send(sel("setState:"), menuElementStateOn)
		}
		out.Send(sel("addObject:"), action)
	}
	return out
}
