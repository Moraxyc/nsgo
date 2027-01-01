package ui

import (
	"unicode"
	"unicode/utf8"

	"github.com/nsgo-dev/nsgo/base"
	"github.com/nsgo-dev/nsgo/core"
)

// AvatarStatus is the presence an avatar's corner dot shows.
type AvatarStatus uint8

const (
	// AvatarNoStatus shows no dot.
	AvatarNoStatus AvatarStatus = iota
	// AvatarOnline is a dot of the up tone.
	AvatarOnline
	// AvatarOffline is a faint dot.
	AvatarOffline
)

// Avatar is a round mark for a person or an account: its Image (or ImageFunc),
// or the initials of Name (or NameFunc) while the image loads, when it fails
// and without one. Assistive technology reads it as an image named Label, else
// Name: give Label the status when one shows. NameFunc, ImageFunc and
// StatusFunc update the avatar in place without remounting, for recycled rows.
type Avatar struct {
	Name       string
	NameFunc   func() string
	Image      core.ImageSource
	ImageFunc  func() core.ImageSource
	Status     AvatarStatus
	StatusFunc func() AvatarStatus
	// Size is the diameter, 32 points when 0. The initials and the dot
	// follow it.
	Size      core.Points
	Label     string
	LabelFunc func() string
	TestID    string
	Style     core.Style
}

// Render implements core.Node.
func (a Avatar) Render(cx *core.Scope) core.Node { return a.render(cx, 0, false) }

// avatarSize is the diameter of an avatar of size, the standard when 0.
func avatarSize(size core.Points) core.Points {
	if size > 0 {
		return size
	}
	return 32
}

var avatarLiftHoverStyle = core.Style{BorderColor: core.ColorAccent, Transform: core.Transform{TranslateY: -2}}

// render draws the avatar with a ring of the surface's color, as wide as
// ring, which overlapping avatars cut into the one before with; lift
// raises it in the accent's ring under the pointer.
func (a Avatar) render(_ *core.Scope, ring core.Points, lift bool) core.Node {
	d := avatarSize(a.Size)
	label, labelFunc := textBinding(a.Label, a.LabelFunc, a.Name, a.NameFunc)
	s := core.Style{Width: core.Pt(d), Height: core.Pt(d), FlexShrink: core.NoShrink, AlignItems: core.AlignCenter, JustifyContent: core.JustifyCenter,
		CornerRadius: d / 2, BorderWidth: ring, Background: core.ColorSurfaceHover, BorderColor: core.ColorSurface, Color: core.ColorText}
	if ring > 0 {
		s.Transition = quick
		s.Transition.Properties |= core.TransitionTransform
	}
	if lift {
		s.Hover = &avatarLiftHoverStyle
	}
	size := max(8, 6+d*0.16)
	var children []core.Node
	if a.StatusFunc != nil || a.Status != AvatarNoStatus {
		dot := min(14, max(8, 4+d/6))
		inset := max(0, (d-48)/10) - ring
		edge := core.Points(2)
		if d < 32 {
			edge = 1.5
		}
		dotBase := core.Style{Position: core.Absolute, Right: core.Pt(inset), Bottom: core.Pt(inset),
			Width: core.Pt(dot), Height: core.Pt(dot), CornerRadius: dot / 2, BorderWidth: edge,
			BorderColor: core.ColorSurface}
		if a.StatusFunc != nil {
			statusFn := a.StatusFunc
			children = []core.Node{core.View{Style: dotBase, StyleFunc: func() core.Style {
				switch statusFn() {
				case AvatarOnline:
					return core.Style{Background: core.ColorSuccess}
				case AvatarOffline:
					return core.Style{Background: ColorFaint}
				default:
					return core.Style{Display: core.DisplayNone}
				}
			}}}
		} else {
			dotBase.Background = core.ColorSuccess
			if a.Status == AvatarOffline {
				dotBase.Background = ColorFaint
			}
			children = []core.Node{core.View{Style: dotBase}}
		}
	}
	name := a.Name
	var fallback core.Node
	if a.NameFunc != nil {
		nameFn := a.NameFunc
		name = ""
		fallback = core.Text{ContentFunc: func() string { return avatarInitials(nameFn()) }}
	}
	return base.Avatar{TestID: a.TestID, Src: a.Image, SrcFunc: a.ImageFunc, Name: name, Fallback: fallback, Label: label, LabelFunc: labelFunc, Style: mergeStyle(s, a.Style), ImageResizeMode: core.Cover,
		ImageStyle: core.Style{CornerRadius: d/2 - ring},
		FallbackStyle: core.Style{AlignItems: core.AlignCenter, JustifyContent: core.JustifyCenter,
			FontSize: size, LineHeight: size + 2, FontWeight: Medium},
		Children: children}
}

// avatarInitials matches base.Avatar's initials derivation for reactive NameFunc.
func avatarInitials(name string) string {
	i := 0
	for i < len(name) {
		r, sz := utf8.DecodeRuneInString(name[i:])
		if !unicode.IsSpace(r) {
			break
		}
		i += sz
	}
	if i >= len(name) {
		return ""
	}
	r0, sz0 := utf8.DecodeRuneInString(name[i:])
	i += sz0
	var r1 rune
	hasSecondInWord := false
	for i < len(name) {
		r, sz := utf8.DecodeRuneInString(name[i:])
		if unicode.IsSpace(r) {
			i += sz
			break
		}
		if !hasSecondInWord {
			r1 = r
			hasSecondInWord = true
		}
		i += sz
	}
	for i < len(name) {
		r, sz := utf8.DecodeRuneInString(name[i:])
		if !unicode.IsSpace(r) {
			return upperInitialRunes(r0, r, 2)
		}
		i += sz
	}
	if (unicode.IsUpper(r0) || unicode.IsLower(r0)) && hasSecondInWord {
		return upperInitialRunes(r0, r1, 2)
	}
	return upperInitialRunes(r0, 0, 1)
}

func upperInitialRunes(r0, r1 rune, n int) string {
	if n == 1 {
		u0 := unicode.ToUpper(r0)
		var buf [utf8.UTFMax]byte
		k := utf8.EncodeRune(buf[:], u0)
		return string(buf[:k])
	}
	u0, u1 := unicode.ToUpper(r0), unicode.ToUpper(r1)
	var buf [2 * utf8.UTFMax]byte
	k := utf8.EncodeRune(buf[:], u0)
	k += utf8.EncodeRune(buf[k:], u1)
	return string(buf[:k])
}
