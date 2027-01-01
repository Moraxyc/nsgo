//go:build ios && nsgotest

package ios

import (
	"cmp"
	"slices"
	"strings"
	"time"

	"github.com/ebitengine/purego"
	"github.com/ebitengine/purego/objc"

	"github.com/nsgo-dev/nsgo/internal/driver"
	"github.com/nsgo-dev/nsgo/internal/platform/apple"
)

// MenuButtonForTest describes the menu button over the view testID names: its menu's titles in order, "-" between sections, whether a tap opens the menu, whether the menu keeps its order wherever it opens, and whether the button is frontmost over the view's content; ok is false when the view has no menu button.
func MenuButtonForTest(testID string) (titles []string, primary, fixed, front, ok bool) {
	onMainSync(func() {
		for _, v := range runner.views {
			if v == nil || v.menuButton == 0 || v.viewProps().TestID != testID {
				continue
			}
			b := v.menuButton
			ok = true
			primary = objc.Send[bool](b, sel("showsMenuAsPrimaryAction"))
			fixed = objc.Send[int](b, sel("preferredMenuElementOrder")) == menuElementOrderFixed
			subviews := b.Send(sel("superview")).Send(sel("subviews"))
			n := objc.Send[uint](subviews, sel("count"))
			front = n > 0 && subviews.Send(sel("objectAtIndex:"), n-1) == b
			var walk func(menu objc.ID)
			walk = func(menu objc.ID) {
				apple.ForEach(menu.Send(sel("children")), func(el objc.ID) {
					if objc.Send[bool](el, sel("isKindOfClass:"), apple.Class("UIMenu")) &&
						objc.Send[uint](el, sel("options"))&menuOptionsDisplayInline != 0 {
						if len(titles) > 0 {
							titles = append(titles, "-")
						}
						walk(el)
						return
					}
					titles = append(titles, apple.GoString(el.Send(sel("title"))))
				})
			}
			walk(b.Send(sel("menu")))
			return
		}
	})
	return
}

// MenuImage is an entry's image in a menu button's menu: its size in points and whether the menu tints it.
type MenuImage struct {
	Title         string
	Width, Height float64
	Template      bool
}

// MenuButtonImagesForTest returns the images of the menu of the view testID names, submenus' included, in order, each entry without one with no size.
func MenuButtonImagesForTest(testID string) (images []MenuImage) {
	onMainSync(func() {
		for _, v := range runner.views {
			if v == nil || v.menuButton == 0 || v.viewProps().TestID != testID {
				continue
			}
			var walk func(menu objc.ID)
			walk = func(menu objc.ID) {
				apple.ForEach(menu.Send(sel("children")), func(el objc.ID) {
					submenu := objc.Send[bool](el, sel("isKindOfClass:"), apple.Class("UIMenu"))
					if !submenu || objc.Send[uint](el, sel("options"))&menuOptionsDisplayInline == 0 {
						m := MenuImage{Title: apple.GoString(el.Send(sel("title")))}
						if img := el.Send(sel("image")); img != 0 {
							size := objc.Send[apple.CGSize](img, sel("size"))
							m.Width, m.Height = size.Width, size.Height
							m.Template = objc.Send[int](img, sel("renderingMode")) == uiImageRenderingModeAlwaysTemplate
						}
						images = append(images, m)
					}
					if submenu {
						walk(el)
					}
				})
			}
			walk(v.menuButton.Send(sel("menu")))
			return
		}
	})
	return
}

// HasLiquidGlassForTest reports whether UIKit has Liquid Glass (iOS 26 and later), loading UIKit, which a test's app has not done before it starts.
func HasLiquidGlassForTest() bool {
	if _, err := purego.Dlopen(uikitPath, purego.RTLD_NOW|purego.RTLD_GLOBAL); err != nil {
		panic(err)
	}
	return hasGlass()
}

// MenuGlass is how a view with a menu draws its glass and content.
type MenuGlass struct {
	Button bool // it has a menu button, in front of the rest
	// Morphs says the button draws the glass and holds the content as its background's custom view, Clear and Radius which glass and its corners.
	Morphs, Clear bool
	Radius        float64
	OwnGlass      bool    // it draws the glass itself
	Clips         bool    // its own layer clips
	Border        float64 // its own layer's border
	Open          bool    // its menu shows
	// Fits says its content covers it, and Touches that its content takes touches; TapsMenu that a tap at its center reaches the button, and Activates that VoiceOver's activation is answered by the view itself.
	Fits, Touches, TapsMenu, Activates bool
}

// MenuGlassForTest describes the glass of the view testID names.
func MenuGlassForTest(testID string) (g MenuGlass) {
	onMainSync(func() {
		v := viewForTest(testID)
		if v == nil {
			return
		}
		v.native.Send(sel("layoutIfNeeded"))
		bounds := objc.Send[apple.CGRect](v.native, selBounds)
		if b := v.menuButton; b != 0 {
			subs := apple.Subviews(v.native)
			g.Button = subs[len(subs)-1] == b
			hit := v.native.Send(sel("hitTest:withEvent:"), apple.CGPoint{X: bounds.Size.Width / 2, Y: bounds.Size.Height / 2}, objc.ID(0))
			g.TapsMenu = hit == b
			if config := b.Send(sel("configuration")); config != 0 {
				background := config.Send(sel("background"))
				holder := background.Send(sel("customView"))
				g.Morphs = v.container != 0 && holder != 0 && objc.Send[bool](v.container, selIsDescendant, holder) && objc.Send[bool](holder, selIsDescendant, b)
				g.Clear = strings.Contains(apple.GoString(config.Send(sel("description"))), "clearGlass")
				g.Radius = objc.Send[float64](background, sel("cornerRadius"))
			}
		}
		g.OwnGlass = v.backdrop != 0 && v.backdropKind == backdropGlass
		layer := v.native.Send(selLayer)
		g.Clips = objc.Send[bool](layer, sel("masksToBounds"))
		g.Border = objc.Send[float64](layer, sel("borderWidth"))
		g.Open = v.menuOpen
		content := v.children()
		g.Fits = objc.Send[apple.CGRect](content, sel("convertRect:toView:"), objc.Send[apple.CGRect](content, selBounds), v.native) == bounds
		g.Touches = true
		for n := content; n != v.native; n = n.Send(selSuperview) {
			g.Touches = g.Touches && objc.Send[bool](n, sel("isUserInteractionEnabled"))
		}
		g.Activates = objc.Send[bool](v.native, sel("accessibilityActivate"))
	})
	return
}

// CloseMenuForTest closes the menu of the view testID names.
func CloseMenuForTest(testID string) {
	onMainSync(func() {
		if v := viewForTest(testID); v != nil && v.menuButton != 0 {
			v.menuButton.Send(sel("contextMenuInteraction")).Send(sel("dismissMenu"))
		}
	})
}

// Control event constants exported for native tests.
const (
	ControlTouchDownForTest      = controlTouchDown
	ControlTouchUpInsideForTest  = controlTouchUpInside
	ControlTouchUpOutsideForTest = controlTouchUpOutside
	ControlTouchCancelForTest    = controlTouchCancel
)

// SendMenuButtonControlEventForTest sends a UIControlEvent to the overlay UIButton of testID.
func SendMenuButtonControlEventForTest(testID string, event uint) bool {
	var ok bool
	onMainSync(func() {
		if v := viewForTest(testID); v != nil && v.menuButton != 0 {
			v.menuButton.Send(sel("sendActionsForControlEvents:"), event)
			ok = true
		}
	})
	return ok
}

// MenuButtonPressStateForTest returns whether testID's overlay menu button is currently pressed and its current drawn background color.
func MenuButtonPressStateForTest(testID string) (pressed bool, bg driver.Color, ok bool) {
	onMainSync(func() {
		if v := viewForTest(testID); v != nil && v.menuButton != 0 {
			pressed = v.menuPressed
			bg = v.viewStyle().Background
			ok = true
		}
	})
	return
}

// TouchMenuButtonForTest sends a real HID touch down at the center of testID, invokes during once UIKit delivers it, and lifts the finger.
func TouchMenuButtonForTest(testID string, during func()) bool {
	var (
		w  objc.ID
		at driver.Point
		ok bool
	)
	onMainSync(func() {
		v := viewForTest(testID)
		if v == nil || v.menuButton == 0 || v.surface == nil {
			return
		}
		w = v.native.Send(sel("window"))
		if w == 0 {
			return
		}
		b := objc.Send[apple.CGRect](v.native, selBounds)
		mid := objc.Send[apple.CGPoint](v.native, sel("convertPoint:toView:"),
			apple.CGPoint{X: b.Size.Width / 2, Y: b.Size.Height / 2}, w)
		at = driver.Point{X: driver.Points(mid.X), Y: driver.Points(mid.Y)}
		ok = true
	})
	if !ok {
		return false
	}
	before := hidTouchDown.Load()
	touch(w, at, down)
	deadline := time.Now().Add(2 * time.Second)
	for hidTouchDown.Load() == before && time.Now().Before(deadline) {
		time.Sleep(time.Millisecond)
	}
	if during != nil {
		during()
	}
	touch(w, at, up)
	return true
}

// viewForTest returns the view testID names, nil without one. The main thread runs it.
func viewForTest(testID string) *view {
	for _, v := range runner.views {
		if v != nil && v.viewProps().TestID == testID {
			return v
		}
	}
	return nil
}

// ShownMenuLabelsForTest returns the labels of the context menu UIKit shows, top to bottom on the screen.
func ShownMenuLabelsForTest() []string {
	type label struct {
		text string
		y    float64
	}
	var found []label
	onMainSync(func() {
		var visit func(objc.ID, bool)
		visit = func(view objc.ID, menu bool) {
			if objc.Send[bool](view, sel("isHidden")) || objc.Send[float64](view, sel("alpha")) <= 0 {
				return
			}
			menu = menu || strings.Contains(apple.GoString(objc.ID(view.Class()).Send(sel("description"))), "ContextMenu")
			if menu && objc.Send[bool](view, sel("isKindOfClass:"), apple.Class("UILabel")) {
				if text := apple.GoString(view.Send(sel("text"))); text != "" {
					at := objc.Send[apple.CGRect](view, sel("convertRect:toView:"), objc.Send[apple.CGRect](view, selBounds), objc.ID(0))
					found = append(found, label{text, float64(at.Origin.Y)})
				}
			}
			apple.ForEach(view.Send(sel("subviews")), func(child objc.ID) { visit(child, menu) })
		}
		app := objc.ID(apple.Class("UIApplication")).Send(sel("sharedApplication"))
		apple.ForEach(app.Send(sel("windows")), func(window objc.ID) { visit(window, false) })
	})
	slices.SortStableFunc(found, func(a, b label) int { return cmp.Compare(a.y, b.y) })
	out := make([]string, len(found))
	for i, l := range found {
		out[i] = l.text
	}
	return out
}

// TapShownMenuItemForTest sends a real HID tap to the UILabel with text inside UIKit's open context menu, returning whether it was found and tapped.
func TapShownMenuItemForTest(text string) bool {
	var (
		w  objc.ID
		at driver.Point
		ok bool
	)
	onMainSync(func() {
		var visit func(objc.ID, objc.ID, bool)
		visit = func(win, view objc.ID, menu bool) {
			if ok || objc.Send[bool](view, sel("isHidden")) || objc.Send[float64](view, sel("alpha")) <= 0 {
				return
			}
			menu = menu || strings.Contains(apple.GoString(objc.ID(view.Class()).Send(sel("description"))), "ContextMenu")
			if menu && objc.Send[bool](view, sel("isKindOfClass:"), apple.Class("UILabel")) &&
				apple.GoString(view.Send(sel("text"))) == text {
				b := objc.Send[apple.CGRect](view, selBounds)
				mid := objc.Send[apple.CGPoint](view, sel("convertPoint:toView:"),
					apple.CGPoint{X: b.Size.Width / 2, Y: b.Size.Height / 2}, win)
				w, at, ok = win, driver.Point{X: driver.Points(mid.X), Y: driver.Points(mid.Y)}, true
				return
			}
			apple.ForEach(view.Send(sel("subviews")), func(child objc.ID) { visit(win, child, menu) })
		}
		app := objc.ID(apple.Class("UIApplication")).Send(sel("sharedApplication"))
		apple.ForEach(app.Send(sel("windows")), func(window objc.ID) { visit(window, window, false) })
	})
	if !ok {
		return false
	}
	touch(w, at, down)
	time.Sleep(50 * time.Millisecond)
	touch(w, at, up)
	return true
}
