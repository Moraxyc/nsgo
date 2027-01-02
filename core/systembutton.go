package core

import "github.com/nsgo-dev/nsgo/internal/driver"

// SystemButtonVariant is a SystemButton's look, one of UIKit's button configurations.
type SystemButtonVariant uint8

const (
	// SystemButtonGlass is a button of Liquid Glass, gray before iOS 26. It is the default.
	SystemButtonGlass SystemButtonVariant = iota
	// SystemButtonProminent is glass filled with the Tint, a flat fill before iOS 26, for the main action.
	SystemButtonProminent
	// SystemButtonPlain is its text and icon alone.
	SystemButtonPlain
)

// SystemButton is the platform's own button: a UIButton on iOS, a native component the backend registers; ui.Button, ui.IconButton, ui.Menu and ui.Select show it there under ui.Adapt.System. Elsewhere it shows nothing, and SystemButtonAvailable says whether it shows. Its size is the system's where the style leaves it open.
type SystemButton struct {
	Ref        *Ref
	LabelledBy []*Ref
	Invalid    func() bool
	Text       string
	TextFunc   func() string
	// Icon leads the text, in the text's color when it has none of its own.
	Icon func() *SVG
	// Symbol is the SF Symbol shown in Icon's place, such as "square.and.arrow.up", in the size and weight of the text. A name the system does not know shows Icon.
	Symbol  string
	Variant SystemButtonVariant
	// Tint colors the text and icon, or a prominent button's fill, the theme's text and accent when nil.
	Tint func() Color
	// Size is the system's control size, "small" or "large", else the regular one. The text of a large prominent button is semibold.
	Size string
	// Disabled stops presses, and Busy too, with the system's activity indicator in the icon's place.
	Disabled, Busy func() bool
	OnPress        func()
	// Menu, when set, are the items of the system's menu a press opens in place of OnPress, tracked, so the menu follows what they read.
	Menu func() []MenuItem
	// PopUp marks a button whose menu picks what its text says, with the system's up and down chevrons after it.
	PopUp bool
	// AlignStart puts the content at the button's start rather than its middle.
	AlignStart bool
	// FlushEnd leaves out the room a plain button keeps after its content, so that the content ends where the button does, as at the end of a form's row.
	FlushEnd bool
	// Label is what assistive technology reads, Text when empty.
	Label     string
	LabelFunc func() string
	Style     Style
	TestID    string
	// TestIDFunc replaces TestID and follows the signals it reads.
	TestIDFunc func() string
}

// SystemButtonAvailable reports whether the platform has a SystemButton: iOS, not a watch or a TV.
func SystemButtonAvailable(cx *Scope) bool { return systemControlsOn(cx) }

// systemControlsOn reports whether the backend registers the system controls iOS alone has.
func systemControlsOn(cx *Scope) bool {
	env := cx.Env()
	return env.host() == OSIOS && env.Idiom() != IdiomWatch && env.Idiom() != IdiomTV
}

// systemOrNothing shows native where the system controls are, and an empty view with testID elsewhere.
func systemOrNothing(cx *Scope, testID string, native func(*Scope) Node) Node {
	return Show{When: func() bool { return systemControlsOn(cx) }, Then: native,
		Else: func(*Scope) Node { return View{Style: Style{Display: DisplayNone}, TestID: testID} }}
}

// Render implements Node.
func (b SystemButton) Render(cx *Scope) Node { return systemOrNothing(cx, b.TestID, b.native) }

func (b SystemButton) native(cx *Scope) Node {
	title := func() string {
		if b.TextFunc != nil {
			return b.TextFunc()
		}
		return b.Text
	}
	label := func() string {
		text := b.Label
		if b.LabelFunc != nil {
			text = b.LabelFunc()
		}
		if text == "" {
			text = title()
		}
		return text
	}
	env := cx.Env()
	return Native{Component: driver.ButtonComponent, Style: b.Style, LabelFunc: label, TestID: b.TestID, testIDFunc: b.TestIDFunc,
		Ref: b.Ref, LabelledBy: b.LabelledBy, Invalid: b.Invalid, role: RoleButton, control: true, menu: b.Menu,
		PropsFunc: func() map[string]any {
			props := map[string]any{"title": title(), "variant": systemButtonVariants[min(b.Variant, SystemButtonPlain)],
				"disabled": b.Disabled != nil && b.Disabled(), "busy": b.Busy != nil && b.Busy(), "popUp": b.PopUp, "alignStart": b.AlignStart, "flushEnd": b.FlushEnd,
				"semibold": b.Size == "large" && b.Variant == SystemButtonProminent,
				// The system's type scales with the text size, so the button is measured again as it changes.
				"fontScale": env.FontScale()}
			if b.Size != "" {
				props["size"] = b.Size
			}
			if b.Symbol != "" {
				props["symbol"] = b.Symbol
			}
			if b.Icon != nil {
				if svg := b.Icon(); svg != nil {
					props["icon"] = driver.MenuIcon{SVG: svg}
				}
			}
			tint := ColorText
			if b.Variant == SystemButtonProminent {
				tint = ColorAccent
				props["onTint"] = cx.ResolveColor(ColorAccentText)
			}
			if b.Tint != nil {
				tint = b.Tint()
			}
			props["tint"] = cx.ResolveColor(tint)
			return props
		},
		OnEvent: func(name string, _ any) {
			if name == "press" && b.OnPress != nil {
				b.OnPress()
			}
		}}
}

// paintsButton reports whether nn is a system button that paints a background or glass at rest.
func (nn *nativeNode) paintsButton() bool {
	return nn.component == driver.ButtonComponent && nn.props["variant"] != systemButtonVariants[SystemButtonPlain]
}

var systemButtonVariants = [...]string{SystemButtonGlass: "glass", SystemButtonProminent: "prominent", SystemButtonPlain: "plain"}
