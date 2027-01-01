//go:build ios

package ios

import (
	"math"

	"github.com/ebitengine/purego/objc"

	"github.com/nsgo-dev/nsgo/internal/driver"
	"github.com/nsgo-dev/nsgo/internal/platform/apple"
	"github.com/nsgo-dev/nsgo/internal/platform/svgdecode"
)

// menuIconPoints is the side of the square a menu item's icon is fitted in, about what an SF Symbol takes there.
const menuIconPoints = 22

// menuImage returns the image of a menu's entry: its SF Symbol, or its icon without one the system has, or 0. The menu tints a template as it does a symbol, by its text, appearance and state, and shows any other icon in its own colors.
func (s *surface) menuImage(e *driver.MenuEntry) objc.ID {
	if e.Symbol != "" {
		if img := objc.ID(apple.Class("UIImage")).Send(sel("systemImageNamed:"), apple.NSString(e.Symbol)); img != 0 {
			return img
		}
	}
	if e.Icon.Empty() {
		return 0
	}
	scale := objc.Send[float64](s.native.Send(sel("traitCollection")), sel("displayScale"))
	if scale <= 0 {
		scale = 1
	}
	mode := uiImageRenderingModeAlwaysOriginal
	if e.Icon.IsTemplate() {
		mode = uiImageRenderingModeAlwaysTemplate
	}
	if e.Icon.SVG != nil {
		d := &driver.Drawing{}
		e.Icon.SVG.Draw(d, driver.Size{Width: menuIconPoints, Height: menuIconPoints}, driver.RGB(0x000000))
		return drawingImage(d, menuIconPoints, scale, mode)
	}
	if fn, ok := menuBitmaps.Get(); ok {
		return fn(e.Icon, scale, mode)
	}
	return 0
}

// menuBitmap is menuImage's for an icon that is not a parsed SVG, its aspect ratio kept.
func menuBitmap(icon driver.MenuIcon, scale float64, mode int) objc.ID {
	side := int(math.Round(menuIconPoints * scale))
	dec := apple.DecodeMenuIcon(icon, side)
	if dec == nil {
		return 0
	}
	cg := apple.RGBAImage(svgdecode.FitPremultiplied(dec.Pix, dec.Width, dec.Height, side, side), side, side)
	if cg == 0 {
		return 0
	}
	defer apple.Release(cg)
	return cgUIImage(cg, scale, mode)
}
